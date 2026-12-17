// Package path is Node.js's "path" core module: path.posix, path.win32, and the default export,
// which is win32 on Windows and posix everywhere else, as in Node. It is node's lib/path.js
// (v23.11.1) in Go, over the UTF-16 code units node's string operations see.
package path

import (
	"bytes"
	"errors"
	"runtime"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/minimatch"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
)

const ModuleName = "path"

const (
	charUpperA       = 'A'
	charLowerA       = 'a'
	charUpperZ       = 'Z'
	charLowerZ       = 'z'
	charDot          = '.'
	charForwardSlash = '/'
	charBackSlash    = '\\'
	charColon        = ':'
	charQuestionMark = '?'
)

type units = []uint16

func isPathSeparator(c uint16) bool      { return c == charForwardSlash || c == charBackSlash }
func isPosixPathSeparator(c uint16) bool { return c == charForwardSlash }

func isWindowsDeviceRoot(c uint16) bool {
	return c >= charUpperA && c <= charUpperZ || c >= charLowerA && c <= charLowerZ
}

// at is path.charCodeAt(i), with NaN (out of range) as a value no comparison matches.
func at(p units, i int) uint16 {
	if i < 0 || i >= len(p) {
		return 0xffff
	}
	return p[i]
}

func cat(parts ...units) units {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make(units, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func u(s string) units { return wtf8.Decode(s) }

func equal(a, b units) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func lastIndex[T byte | uint16](p []T, c T) int {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == c {
			return i
		}
	}
	return -1
}

func indexFrom(p units, c uint16, from int) int {
	for i := from; i < len(p); i++ {
		if p[i] == c {
			return i
		}
	}
	return -1
}

// normalizeString resolves . and .. elements in a path with directory names: over code units, or over
// the bytes of an all-ASCII path, where each byte is one.
func normalizeString[T byte | uint16](path []T, allowAboveRoot bool, separator T, isSep func(uint16) bool) []T {
	var res []T
	lastSegmentLength := 0
	lastSlash := -1
	dots := 0
	var code T
	for i := 0; i <= len(path); i++ {
		if i < len(path) {
			code = path[i]
		} else if isSep(uint16(code)) {
			break
		} else {
			code = charForwardSlash
		}
		if isSep(uint16(code)) {
			if lastSlash == i-1 || dots == 1 {
				// nothing
			} else if dots == 2 {
				if len(res) < 2 || lastSegmentLength != 2 || res[len(res)-1] != charDot || res[len(res)-2] != charDot {
					if len(res) > 2 {
						if lastSlashIndex := lastIndex(res, separator); lastSlashIndex == -1 {
							res = nil
							lastSegmentLength = 0
						} else {
							res = res[:lastSlashIndex]
							lastSegmentLength = len(res) - 1 - lastIndex(res, separator)
						}
						lastSlash = i
						dots = 0
						continue
					} else if len(res) != 0 {
						res = nil
						lastSegmentLength = 0
						lastSlash = i
						dots = 0
						continue
					}
				}
				if allowAboveRoot {
					if len(res) > 0 {
						res = append(res, separator, '.', '.')
					} else {
						res = []T{'.', '.'}
					}
					lastSegmentLength = 2
				}
			} else {
				if len(res) > 0 {
					res = append(append(res, separator), path[lastSlash+1:i]...)
				} else {
					res = append([]T(nil), path[lastSlash+1:i]...)
				}
				lastSegmentLength = i - lastSlash - 1
			}
			lastSlash = i
			dots = 0
		} else if code == charDot && dots != -1 {
			dots++
		} else {
			dots = -1
		}
	}
	return res
}

// mod is the module's state for one runtime: what node's path.js reaches outside itself.
type mod struct {
	r *js.Runtime
	// lower is String.prototype.toLowerCase as path found it, as node's primordials hold it.
	lower js.Value
	args  []js.Value
	// fns are path.win32's ([1]) and path.posix's ([0]) functions, by name, and ns the namespaces.
	fns [2]map[string]js.Value
	ns  [2]js.Value
}

func (m *mod) str(p units) (js.Value, error) { return m.r.StringFromUnits(p) }

func (m *mod) toLower(p units) (units, error) {
	s, err := m.str(p)
	if err != nil {
		return nil, err
	}
	l, err := m.lower.Call(s)
	if err != nil {
		return nil, err
	}
	if l.IsString() {
		return l.AppendUnits(nil)
	}
	return u(l.String()), nil
}

// argTypeErr is an argument of path's that is not of its type. The JS function that took it throws
// its ERR_INVALID_ARG_TYPE in that function's node frame (define); throwArg throws it as is.
type argTypeErr struct {
	name, want string
	v          js.Value
}

func (e *argTypeErr) Error() string { return "path: invalid argument " + e.name }

func (m *mod) validateString(v js.Value, name string) (units, error) {
	if !v.IsString() {
		return nil, &argTypeErr{name: name, want: "of type string", v: v}
	}
	return v.AppendUnits(nil)
}

// throwArg throws err's ERR_INVALID_ARG_TYPE when it is an argTypeErr, and returns any other error.
func (m *mod) throwArg(err error) error {
	var ae *argTypeErr
	if errors.As(err, &ae) {
		return webidl.InvalidArgType(m.r, ae.name, ae.want, ae.v)
	}
	return err
}

// argSites are the frames node's lib/path.js (v23.11.1) throws an argument's ERR_INVALID_ARG_TYPE
// in: the line and column of the validate call, by win32, function and argument ("" for any).
var argSites = map[bool]map[string]map[string][2]int{
	true: {
		"resolve": {"": {182, 9}}, "normalize": {"path": {326, 5}}, "isAbsolute": {"path": {446, 5}},
		"join": {"path": {472, 7}}, "relative": {"from": {540, 5}, "to": {541, 5}},
		"dirname": {"path": {733, 5}}, "basename": {"suffix": {830, 7}, "path": {831, 5}},
		"extname": {"path": {916, 5}}, "parse": {"path": {992, 5}}, "_format": {"pathObject": {157, 3}},
	},
	false: {
		"resolve": {"": {1181, 7}}, "normalize": {"path": {1218, 5}}, "isAbsolute": {"path": {1247, 5}},
		"join": {"path": {1263, 7}}, "relative": {"from": {1281, 5}, "to": {1282, 5}},
		"dirname": {"path": {1366, 5}}, "basename": {"suffix": {1398, 7}, "path": {1399, 5}},
		"extname": {"path": {1476, 5}}, "parse": {"path": {1540, 5}}, "_format": {"pathObject": {157, 3}},
	},
}

// throwIn throws err, from the call of path's function name (callee) on this, in that function's
// node frame when err is an argument's ERR_INVALID_ARG_TYPE.
func (m *mod) throwIn(err error, win bool, name string, this, callee js.Value) error {
	var ae *argTypeErr
	if !errors.As(err, &ae) {
		return err
	}
	sites := argSites[win][name]
	at, ok := sites[ae.name]
	if !ok {
		at, ok = sites[""]
	}
	if !ok {
		return m.throwArg(err)
	}
	site := m.r.FrameSite(name, "node:path", at[0], at[1])
	return m.r.InFrameOf(site, this, callee, func() error { return m.throwArg(err) })
}

func (m *mod) process() (js.Value, error) { return require.Require(m.r, "process") }

// cwd is process.cwd(), called as node's path.js calls it.
func (m *mod) cwd() (units, error) {
	p, err := m.process()
	if err != nil {
		return nil, err
	}
	f, err := p.Get("cwd")
	if err != nil {
		return nil, err
	}
	wd, err := f.Call(p)
	if err != nil {
		return nil, err
	}
	s, err := wd.ToString()
	return u(s), err
}

// posixCwd is the working directory as posix.resolve takes it: on Windows, with forward slashes and
// without the drive.
func (m *mod) posixCwd() (units, error) {
	wd, err := m.cwd()
	if err != nil || runtime.GOOS != "windows" {
		return wd, err
	}
	out := make(units, len(wd))
	for i, c := range wd {
		if c == charBackSlash {
			c = charForwardSlash
		}
		out[i] = c
	}
	if i := indexFrom(out, charForwardSlash, 0); i >= 0 {
		return out[i:], nil
	}
	return out[len(out):], nil
}

// resolveArg is resolve's argument i, validated as resolve validates it: as its loop reaches it.
func (m *mod) resolveArg(args []js.Value) func(int) (units, error) {
	return func(i int) (units, error) { return m.validateString(args[i], "paths["+itoa(i)+"]") }
}

func (m *mod) win32Resolve(args []js.Value) (units, error) {
	return m.win32ResolveOf(len(args), m.resolveArg(args))
}

// win32ResolveOf is win32.resolve of n arguments, arg giving each.
func (m *mod) win32ResolveOf(n int, arg func(int) (units, error)) (units, error) {
	var resolvedDevice, resolvedTail units
	resolvedAbsolute := false
	for i := n - 1; i >= -1; i-- {
		var path units
		if i >= 0 {
			p, err := arg(i)
			if err != nil {
				return nil, err
			}
			if len(p) == 0 {
				continue
			}
			path = p
		} else if len(resolvedDevice) == 0 {
			p, err := m.cwd()
			if err != nil {
				return nil, err
			}
			path = p
		} else {
			// Windows has a working directory per drive: the environment's "=C:", else the process's.
			proc, err := m.process()
			if err != nil {
				return nil, err
			}
			env, err := proc.Get("env")
			if err != nil {
				return nil, err
			}
			v, err := env.Get("=" + wtf8.Encode(resolvedDevice))
			if err != nil {
				return nil, err
			}
			if v.ToBoolean() {
				s, err := v.ToString()
				if err != nil {
					return nil, err
				}
				path = u(s)
			} else if path, err = m.cwd(); err != nil {
				return nil, err
			}
			head := path
			if len(head) > 2 {
				head = head[:2]
			}
			lh, err := m.toLower(head)
			if err != nil {
				return nil, err
			}
			ld, err := m.toLower(resolvedDevice)
			if err != nil {
				return nil, err
			}
			if !equal(lh, ld) && at(path, 2) == charBackSlash {
				path = cat(resolvedDevice, units{charBackSlash})
			}
		}

		length := len(path)
		rootEnd := 0
		var device units
		isAbsolute := false
		code := at(path, 0)
		if length == 1 {
			if isPathSeparator(code) {
				rootEnd = 1
				isAbsolute = true
			}
		} else if isPathSeparator(code) {
			isAbsolute = true
			if isPathSeparator(at(path, 1)) {
				j := 2
				last := j
				for j < length && !isPathSeparator(path[j]) {
					j++
				}
				if j < length && j != last {
					firstPart := path[last:j]
					last = j
					for j < length && isPathSeparator(path[j]) {
						j++
					}
					if j < length && j != last {
						last = j
						for j < length && !isPathSeparator(path[j]) {
							j++
						}
						if j == length || j != last {
							if !equal(firstPart, units{'.'}) && !equal(firstPart, units{'?'}) {
								device = cat(units{'\\', '\\'}, firstPart, units{'\\'}, path[last:j])
								rootEnd = j
							} else {
								device = cat(units{'\\', '\\'}, firstPart)
								rootEnd = 4
							}
						}
					}
				}
			} else {
				rootEnd = 1
			}
		} else if isWindowsDeviceRoot(code) && at(path, 1) == charColon {
			device = path[:2]
			rootEnd = 2
			if length > 2 && isPathSeparator(path[2]) {
				isAbsolute = true
				rootEnd = 3
			}
		}

		if len(device) > 0 {
			if len(resolvedDevice) > 0 {
				ld, err := m.toLower(device)
				if err != nil {
					return nil, err
				}
				lr, err := m.toLower(resolvedDevice)
				if err != nil {
					return nil, err
				}
				if !equal(ld, lr) {
					continue
				}
			} else {
				resolvedDevice = device
			}
		}

		if resolvedAbsolute {
			if len(resolvedDevice) > 0 {
				break
			}
		} else {
			resolvedTail = cat(path[min(rootEnd, len(path)):], units{'\\'}, resolvedTail)
			resolvedAbsolute = isAbsolute
			if isAbsolute && len(resolvedDevice) > 0 {
				break
			}
		}
	}

	resolvedTail = normalizeString(resolvedTail, !resolvedAbsolute, '\\', isPathSeparator)
	if resolvedAbsolute {
		return cat(resolvedDevice, units{'\\'}, resolvedTail), nil
	}
	if out := cat(resolvedDevice, resolvedTail); len(out) > 0 {
		return out, nil
	}
	return units{'.'}, nil
}

func win32Normalize(path units) units {
	length := len(path)
	if length == 0 {
		return units{'.'}
	}
	rootEnd := 0
	var device units
	hasDevice := false
	isAbsolute := false
	code := path[0]
	if length == 1 {
		if isPosixPathSeparator(code) {
			return units{'\\'}
		}
		return path
	}
	if isPathSeparator(code) {
		isAbsolute = true
		if isPathSeparator(path[1]) {
			j := 2
			last := j
			for j < length && !isPathSeparator(path[j]) {
				j++
			}
			if j < length && j != last {
				firstPart := path[last:j]
				last = j
				for j < length && isPathSeparator(path[j]) {
					j++
				}
				if j < length && j != last {
					last = j
					for j < length && !isPathSeparator(path[j]) {
						j++
					}
					if j == length || j != last {
						switch {
						case equal(firstPart, units{'.'}) || equal(firstPart, units{'?'}):
							device, hasDevice = cat(units{'\\', '\\'}, firstPart), true
							rootEnd = 4
						case j == length:
							return cat(units{'\\', '\\'}, firstPart, units{'\\'}, path[last:], units{'\\'})
						default:
							device, hasDevice = cat(units{'\\', '\\'}, firstPart, units{'\\'}, path[last:j]), true
							rootEnd = j
						}
					}
				}
			}
		} else {
			rootEnd = 1
		}
	} else if isWindowsDeviceRoot(code) && path[1] == charColon {
		device, hasDevice = path[:2], true
		rootEnd = 2
		if length > 2 && isPathSeparator(path[2]) {
			isAbsolute = true
			rootEnd = 3
		}
	}

	var tail units
	if rootEnd < length {
		tail = normalizeString(path[rootEnd:], !isAbsolute, '\\', isPathSeparator)
	}
	if len(tail) == 0 && !isAbsolute {
		tail = units{'.'}
	}
	if len(tail) > 0 && isPathSeparator(path[length-1]) {
		tail = append(tail, '\\')
	}
	if !isAbsolute && !hasDevice && indexFrom(path, ':', 0) >= 0 {
		// A relative path whose tail could read as absolute to Windows (CVE-2024-36139).
		if len(tail) >= 2 && isWindowsDeviceRoot(tail[0]) && tail[1] == charColon {
			return cat(units{'.', '\\'}, tail)
		}
		for index := indexFrom(path, ':', 0); index != -1; index = indexFrom(path, ':', index+1) {
			if index == length-1 || isPathSeparator(path[index+1]) {
				return cat(units{'.', '\\'}, tail)
			}
		}
	}
	if !hasDevice {
		if isAbsolute {
			return cat(units{'\\'}, tail)
		}
		return tail
	}
	if isAbsolute {
		return cat(device, units{'\\'}, tail)
	}
	return cat(device, tail)
}

func win32IsAbsolute(path units) bool {
	if len(path) == 0 {
		return false
	}
	code := path[0]
	return isPathSeparator(code) || len(path) > 2 && isWindowsDeviceRoot(code) && path[1] == charColon && isPathSeparator(path[2])
}

func (m *mod) win32Join(args []js.Value) (units, error) {
	parts, err := m.joinArgs(args)
	if err != nil {
		return nil, err
	}
	return win32JoinOf(parts), nil
}

// joinArgs is join's arguments, each validated.
func (m *mod) joinArgs(args []js.Value) ([]units, error) {
	parts := make([]units, len(args))
	for i, a := range args {
		p, err := m.validateString(a, "path")
		if err != nil {
			return nil, err
		}
		parts[i] = p
	}
	return parts, nil
}

func win32JoinOf(args []units) units {
	if len(args) == 0 {
		return units{'.'}
	}
	var joined, firstPart units
	have := false
	for _, arg := range args {
		if len(arg) > 0 {
			if !have {
				joined, firstPart, have = arg, arg, true
			} else {
				joined = cat(joined, units{'\\'}, arg)
			}
		}
	}
	if !have {
		return units{'.'}
	}
	// Keep a joined path from starting with two separators normalize would take for a UNC root,
	// unless the first part plainly is one.
	needsReplace := true
	slashCount := 0
	if isPathSeparator(at(firstPart, 0)) {
		slashCount++
		if firstLen := len(firstPart); firstLen > 1 && isPathSeparator(firstPart[1]) {
			slashCount++
			if firstLen > 2 {
				if isPathSeparator(firstPart[2]) {
					slashCount++
				} else {
					needsReplace = false
				}
			}
		}
	}
	if needsReplace {
		for slashCount < len(joined) && isPathSeparator(joined[slashCount]) {
			slashCount++
		}
		if slashCount >= 2 {
			joined = cat(units{'\\'}, joined[slashCount:])
		}
	}
	return win32Normalize(joined)
}

func split(p units, sep uint16) []units {
	var out []units
	start := 0
	for i, c := range p {
		if c == sep {
			out = append(out, p[start:i])
			start = i + 1
		}
	}
	return append(out, p[start:])
}

func join(parts []units, sep units) units {
	var out units
	for i, p := range parts {
		if i > 0 {
			out = append(out, sep...)
		}
		out = append(out, p...)
	}
	return out
}

func repeat(p units, n int) units {
	var out units
	for ; n > 0; n-- {
		out = append(out, p...)
	}
	return out
}

func (m *mod) win32Relative(fromV, toV js.Value) (units, error) {
	from, err := m.validateString(fromV, "from")
	if err != nil {
		return nil, err
	}
	to, err := m.validateString(toV, "to")
	if err != nil {
		return nil, err
	}
	if equal(from, to) {
		return units{}, nil
	}
	fromOrig, err := m.win32ResolveOne(fromV)
	if err != nil {
		return nil, err
	}
	toOrig, err := m.win32ResolveOne(toV)
	if err != nil {
		return nil, err
	}
	if equal(fromOrig, toOrig) {
		return units{}, nil
	}
	if from, err = m.toLower(fromOrig); err != nil {
		return nil, err
	}
	if to, err = m.toLower(toOrig); err != nil {
		return nil, err
	}
	if equal(from, to) {
		return units{}, nil
	}

	if len(fromOrig) != len(from) || len(toOrig) != len(to) {
		fromSplit := split(fromOrig, '\\')
		toSplit := split(toOrig, '\\')
		if len(fromSplit[len(fromSplit)-1]) == 0 {
			fromSplit = fromSplit[:len(fromSplit)-1]
		}
		if len(toSplit[len(toSplit)-1]) == 0 {
			toSplit = toSplit[:len(toSplit)-1]
		}
		fromLen, toLen := len(fromSplit), len(toSplit)
		length := min(fromLen, toLen)
		i := 0
		for ; i < length; i++ {
			a, err := m.toLower(fromSplit[i])
			if err != nil {
				return nil, err
			}
			b, err := m.toLower(toSplit[i])
			if err != nil {
				return nil, err
			}
			if !equal(a, b) {
				break
			}
		}
		if i == 0 {
			return toOrig, nil
		} else if i == length {
			if toLen > length {
				return join(toSplit[i:], units{'\\'}), nil
			}
			if fromLen > length {
				return cat(repeat(units{'.', '.', '\\'}, fromLen-1-i), units{'.', '.'}), nil
			}
			return units{}, nil
		}
		return cat(repeat(units{'.', '.', '\\'}, fromLen-i), join(toSplit[i:], units{'\\'})), nil
	}

	fromStart := 0
	for fromStart < len(from) && from[fromStart] == charBackSlash {
		fromStart++
	}
	fromEnd := len(from)
	for fromEnd-1 > fromStart && from[fromEnd-1] == charBackSlash {
		fromEnd--
	}
	fromLen := fromEnd - fromStart

	toStart := 0
	for toStart < len(to) && to[toStart] == charBackSlash {
		toStart++
	}
	toEnd := len(to)
	for toEnd-1 > toStart && to[toEnd-1] == charBackSlash {
		toEnd--
	}
	toLen := toEnd - toStart

	length := min(fromLen, toLen)
	lastCommonSep := -1
	i := 0
	for ; i < length; i++ {
		fromCode := from[fromStart+i]
		if fromCode != to[toStart+i] {
			break
		} else if fromCode == charBackSlash {
			lastCommonSep = i
		}
	}
	if i != length {
		if lastCommonSep == -1 {
			return toOrig, nil
		}
	} else {
		if toLen > length {
			if at(to, toStart+i) == charBackSlash {
				return toOrig[toStart+i+1:], nil
			}
			if i == 2 {
				return toOrig[toStart+i:], nil
			}
		}
		if fromLen > length {
			if at(from, fromStart+i) == charBackSlash {
				lastCommonSep = i
			} else if i == 2 {
				lastCommonSep = 3
			}
		}
		if lastCommonSep == -1 {
			lastCommonSep = 0
		}
	}

	var out units
	for i = fromStart + lastCommonSep + 1; i <= fromEnd; i++ {
		if i == fromEnd || from[i] == charBackSlash {
			if len(out) == 0 {
				out = units{'.', '.'}
			} else {
				out = append(out, '\\', '.', '.')
			}
		}
	}
	toStart += lastCommonSep
	if len(out) > 0 {
		return cat(out, slice(toOrig, toStart, toEnd)), nil
	}
	if at(toOrig, toStart) == charBackSlash {
		toStart++
	}
	return slice(toOrig, toStart, toEnd), nil
}

// slice is String.prototype.slice(start, end) for non-negative bounds.
func slice(p units, start, end int) units {
	end = min(end, len(p))
	if start >= end {
		return units{}
	}
	return p[start:end]
}

func (m *mod) win32ResolveOne(v js.Value) (units, error) { return m.win32Resolve([]js.Value{v}) }

func win32Dirname(path units) units {
	length := len(path)
	if length == 0 {
		return units{'.'}
	}
	rootEnd := -1
	offset := 0
	code := path[0]
	if length == 1 {
		if isPathSeparator(code) {
			return path
		}
		return units{'.'}
	}
	if isPathSeparator(code) {
		rootEnd, offset = 1, 1
		if isPathSeparator(path[1]) {
			j := 2
			last := j
			for j < length && !isPathSeparator(path[j]) {
				j++
			}
			if j < length && j != last {
				last = j
				for j < length && isPathSeparator(path[j]) {
					j++
				}
				if j < length && j != last {
					last = j
					for j < length && !isPathSeparator(path[j]) {
						j++
					}
					if j == length {
						return path
					}
					if j != last {
						rootEnd, offset = j+1, j+1
					}
				}
			}
		}
	} else if isWindowsDeviceRoot(code) && path[1] == charColon {
		rootEnd = 2
		if length > 2 && isPathSeparator(path[2]) {
			rootEnd = 3
		}
		offset = rootEnd
	}

	end := -1
	matchedSlash := true
	for i := length - 1; i >= offset; i-- {
		if isPathSeparator(path[i]) {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if rootEnd == -1 {
			return units{'.'}
		}
		end = rootEnd
	}
	return slice(path, 0, end)
}

// basename is both flavors' basename: start is where the scan stops (after a drive on win32).
func basename(path, suffix units, hasSuffix bool, start int, isSep func(uint16) bool) units {
	end := -1
	matchedSlash := true
	if hasSuffix && len(suffix) > 0 && len(suffix) <= len(path) {
		if equal(suffix, path) {
			return units{}
		}
		extIdx := len(suffix) - 1
		firstNonSlashEnd := -1
		for i := len(path) - 1; i >= start; i-- {
			code := path[i]
			if isSep(code) {
				if !matchedSlash {
					start = i + 1
					break
				}
			} else {
				if firstNonSlashEnd == -1 {
					matchedSlash = false
					firstNonSlashEnd = i + 1
				}
				if extIdx >= 0 {
					if code == suffix[extIdx] {
						if extIdx--; extIdx == -1 {
							end = i
						}
					} else {
						extIdx = -1
						end = firstNonSlashEnd
					}
				}
			}
		}
		if start == end {
			end = firstNonSlashEnd
		} else if end == -1 {
			end = len(path)
		}
		return slice(path, start, end)
	}
	for i := len(path) - 1; i >= start; i-- {
		if isSep(path[i]) {
			if !matchedSlash {
				start = i + 1
				break
			}
		} else if end == -1 {
			matchedSlash = false
			end = i + 1
		}
	}
	if end == -1 {
		return units{}
	}
	return slice(path, start, end)
}

func driveStart(path units) int {
	if len(path) >= 2 && isWindowsDeviceRoot(path[0]) && path[1] == charColon {
		return 2
	}
	return 0
}

// extname is both flavors' extname: start is where the scan stops (after a drive on win32).
func extname(path units, start int, isSep func(uint16) bool) units {
	startDot := -1
	startPart := start
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(path) - 1; i >= start; i-- {
		code := path[i]
		if isSep(code) {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if code == charDot {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if startDot == -1 || end == -1 || preDotState == 0 || preDotState == 1 && startDot == end-1 && startDot == startPart+1 {
		return units{}
	}
	return slice(path, startDot, end)
}

type parsed struct{ root, dir, base, ext, name units }

func win32Parse(path units) parsed {
	var ret parsed
	if len(path) == 0 {
		return ret
	}
	length := len(path)
	rootEnd := 0
	code := path[0]
	if length == 1 {
		if isPathSeparator(code) {
			ret.root, ret.dir = path, path
			return ret
		}
		ret.base, ret.name = path, path
		return ret
	}
	if isPathSeparator(code) {
		rootEnd = 1
		if isPathSeparator(path[1]) {
			j := 2
			last := j
			for j < length && !isPathSeparator(path[j]) {
				j++
			}
			if j < length && j != last {
				last = j
				for j < length && isPathSeparator(path[j]) {
					j++
				}
				if j < length && j != last {
					last = j
					for j < length && !isPathSeparator(path[j]) {
						j++
					}
					if j == length {
						rootEnd = j
					} else if j != last {
						rootEnd = j + 1
					}
				}
			}
		}
	} else if isWindowsDeviceRoot(code) && path[1] == charColon {
		if length <= 2 {
			ret.root, ret.dir = path, path
			return ret
		}
		rootEnd = 2
		if isPathSeparator(path[2]) {
			if length == 3 {
				ret.root, ret.dir = path, path
				return ret
			}
			rootEnd = 3
		}
	}
	if rootEnd > 0 {
		ret.root = path[:rootEnd]
	}

	startDot := -1
	startPart := rootEnd
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(path) - 1; i >= rootEnd; i-- {
		code = path[i]
		if isPathSeparator(code) {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if code == charDot {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if end != -1 {
		if startDot == -1 || preDotState == 0 || preDotState == 1 && startDot == end-1 && startDot == startPart+1 {
			ret.base = slice(path, startPart, end)
			ret.name = ret.base
		} else {
			ret.name = slice(path, startPart, startDot)
			ret.base = slice(path, startPart, end)
			ret.ext = slice(path, startDot, end)
		}
	}
	if startPart > 0 && startPart != rootEnd {
		ret.dir = slice(path, 0, startPart-1)
	} else {
		ret.dir = ret.root
	}
	return ret
}

func (m *mod) win32ToNamespacedPath(v js.Value) (js.Value, error) {
	if !v.IsString() {
		return v, nil
	}
	path, err := v.AppendUnits(nil)
	if err != nil {
		return js.Value{}, err
	}
	if len(path) == 0 {
		return v, nil
	}
	resolved, err := m.win32ResolveOne(v)
	if err != nil {
		return js.Value{}, err
	}
	if len(resolved) <= 2 {
		return v, nil
	}
	if resolved[0] == charBackSlash {
		if resolved[1] == charBackSlash {
			if code := resolved[2]; code != charQuestionMark && code != charDot {
				return m.str(cat(u(`\\?\UNC\`), resolved[2:]))
			}
		}
	} else if isWindowsDeviceRoot(resolved[0]) && resolved[1] == charColon && resolved[2] == charBackSlash {
		return m.str(cat(u(`\\?\`), resolved))
	}
	return m.str(resolved)
}

func (m *mod) posixResolve(args []js.Value) (units, error) {
	return m.posixResolveOf(len(args), m.resolveArg(args))
}

// posixResolveOf is posix.resolve of n arguments, arg giving each.
func (m *mod) posixResolveOf(n int, arg func(int) (units, error)) (units, error) {
	var resolvedPath units
	resolvedAbsolute := false
	for i := n - 1; i >= 0 && !resolvedAbsolute; i-- {
		path, err := arg(i)
		if err != nil {
			return nil, err
		}
		if len(path) == 0 {
			continue
		}
		resolvedPath = cat(path, units{'/'}, resolvedPath)
		resolvedAbsolute = path[0] == charForwardSlash
	}
	if !resolvedAbsolute {
		wd, err := m.posixCwd()
		if err != nil {
			return nil, err
		}
		resolvedPath = cat(wd, units{'/'}, resolvedPath)
		resolvedAbsolute = at(wd, 0) == charForwardSlash
	}
	resolvedPath = normalizeString(resolvedPath, !resolvedAbsolute, '/', isPosixPathSeparator)
	if resolvedAbsolute {
		return cat(units{'/'}, resolvedPath), nil
	}
	if len(resolvedPath) > 0 {
		return resolvedPath, nil
	}
	return units{'.'}, nil
}

func posixNormalize[T byte | uint16](path []T) []T {
	if len(path) == 0 {
		return []T{'.'}
	}
	isAbsolute := path[0] == charForwardSlash
	trailingSeparator := path[len(path)-1] == charForwardSlash
	path = normalizeString(path, !isAbsolute, '/', isPosixPathSeparator)
	if len(path) == 0 {
		if isAbsolute {
			return []T{'/'}
		}
		if trailingSeparator {
			return []T{'.', '/'}
		}
		return []T{'.'}
	}
	if trailingSeparator {
		path = append(path, '/')
	}
	if isAbsolute {
		return append([]T{'/'}, path...)
	}
	return path
}

// posixJoinASCII is posixJoin over the bytes of arguments that are all ASCII strings, where a byte is
// a code unit: ok false otherwise, and posixJoin takes them.
func posixJoinASCII(args []js.Value) (string, bool) {
	var joinBuf, outBuf [256]byte
	b := joinBuf[:0]
	for _, a := range args {
		if !a.IsString() {
			return "", false
		}
		s := a.String()
		for i := 0; i < len(s); i++ {
			if s[i] >= 0x80 {
				return "", false
			}
		}
		if len(s) == 0 {
			continue
		}
		if len(b) > 0 {
			b = append(b, '/')
		}
		b = append(b, s...)
	}
	if len(b) == 0 {
		return ".", true
	}
	return string(appendNormalizedASCII(outBuf[:0], b)), true
}

// appendNormalizedASCII appends posixNormalize(p) to dst for a non-empty ASCII p, building the result
// segment by segment so that only dst grows.
func appendNormalizedASCII(dst, p []byte) []byte {
	isAbsolute := p[0] == '/'
	trailingSeparator := p[len(p)-1] == '/'
	if isAbsolute {
		dst = append(dst, '/')
	}
	base := len(dst)
	for len(p) > 0 {
		seg := p
		if i := bytes.IndexByte(p, '/'); i >= 0 {
			seg, p = p[:i], p[i+1:]
		} else {
			p = nil
		}
		switch {
		case len(seg) == 0 || string(seg) == ".":
		case string(seg) == "..":
			cur := dst[base:]
			last := cur
			cut := -1
			if i := bytes.LastIndexByte(cur, '/'); i >= 0 {
				last, cut = cur[i+1:], i
			}
			switch {
			case len(cur) > 0 && string(last) != "..":
				dst = dst[:base+max(cut, 0)]
			case !isAbsolute:
				if len(cur) > 0 {
					dst = append(dst, '/')
				}
				dst = append(dst, '.', '.')
			}
		default:
			if len(dst) > base {
				dst = append(dst, '/')
			}
			dst = append(dst, seg...)
		}
	}
	if len(dst) == base {
		if isAbsolute {
			return dst
		}
		dst = append(dst, '.')
		if trailingSeparator {
			dst = append(dst, '/')
		}
		return dst
	}
	if trailingSeparator {
		dst = append(dst, '/')
	}
	return dst
}

func (m *mod) posixJoin(args []js.Value) (units, error) {
	parts, err := m.joinArgs(args)
	if err != nil {
		return nil, err
	}
	return posixJoinOf(parts), nil
}

func posixJoinOf(args []units) units {
	var parts []units
	for _, arg := range args {
		if len(arg) > 0 {
			parts = append(parts, arg)
		}
	}
	if len(parts) == 0 {
		return units{'.'}
	}
	return posixNormalize(join(parts, units{'/'}))
}

func (m *mod) posixRelative(fromV, toV js.Value) (units, error) {
	from, err := m.validateString(fromV, "from")
	if err != nil {
		return nil, err
	}
	to, err := m.validateString(toV, "to")
	if err != nil {
		return nil, err
	}
	if equal(from, to) {
		return units{}, nil
	}
	if from, err = m.posixResolve([]js.Value{fromV}); err != nil {
		return nil, err
	}
	if to, err = m.posixResolve([]js.Value{toV}); err != nil {
		return nil, err
	}
	if equal(from, to) {
		return units{}, nil
	}
	const fromStart = 1
	fromEnd := len(from)
	fromLen := fromEnd - fromStart
	const toStart = 1
	toLen := len(to) - toStart

	length := min(fromLen, toLen)
	lastCommonSep := -1
	i := 0
	for ; i < length; i++ {
		fromCode := from[fromStart+i]
		if fromCode != to[toStart+i] {
			break
		} else if fromCode == charForwardSlash {
			lastCommonSep = i
		}
	}
	if i == length {
		if toLen > length {
			if to[toStart+i] == charForwardSlash {
				return to[toStart+i+1:], nil
			}
			if i == 0 {
				return to[toStart+i:], nil
			}
		} else if fromLen > length {
			if from[fromStart+i] == charForwardSlash {
				lastCommonSep = i
			} else if i == 0 {
				lastCommonSep = 0
			}
		}
	}
	var out units
	for i = fromStart + lastCommonSep + 1; i <= fromEnd; i++ {
		if i == fromEnd || from[i] == charForwardSlash {
			if len(out) == 0 {
				out = units{'.', '.'}
			} else {
				out = append(out, '/', '.', '.')
			}
		}
	}
	return cat(out, slice(to, toStart+lastCommonSep, len(to))), nil
}

func posixDirname(path units) units {
	if len(path) == 0 {
		return units{'.'}
	}
	hasRoot := path[0] == charForwardSlash
	end := -1
	matchedSlash := true
	for i := len(path) - 1; i >= 1; i-- {
		if path[i] == charForwardSlash {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if hasRoot {
			return units{'/'}
		}
		return units{'.'}
	}
	if hasRoot && end == 1 {
		return units{'/', '/'}
	}
	return path[:end]
}

func posixParse(path units) parsed {
	var ret parsed
	if len(path) == 0 {
		return ret
	}
	isAbsolute := path[0] == charForwardSlash
	start := 0
	if isAbsolute {
		ret.root = units{'/'}
		start = 1
	}
	startDot := -1
	startPart := 0
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(path) - 1; i >= start; i-- {
		code := path[i]
		if code == charForwardSlash {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if code == charDot {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if end != -1 {
		start := startPart
		if startPart == 0 && isAbsolute {
			start = 1
		}
		if startDot == -1 || preDotState == 0 || preDotState == 1 && startDot == end-1 && startDot == startPart+1 {
			ret.base = slice(path, start, end)
			ret.name = ret.base
		} else {
			ret.name = slice(path, start, startDot)
			ret.base = slice(path, start, end)
			ret.ext = slice(path, startDot, end)
		}
	}
	if startPart > 0 {
		ret.dir = slice(path, 0, startPart-1)
	} else if isAbsolute {
		ret.dir = units{'/'}
	}
	return ret
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for ; i > 0; i /= 10 {
		n--
		b[n] = byte('0' + i%10)
	}
	return string(b[n:])
}

// matchesGlob is node's internal/fs/glob matchGlobPattern: minimatch with the options node passes.
func (m *mod) matchesGlob(pathV, patternV js.Value, windows bool) (bool, error) {
	if err := warning.Experimental(m.r, "glob"); err != nil {
		return false, err
	}
	path, err := m.validateString(pathV, "path")
	if err != nil {
		return false, err
	}
	pattern, err := m.validateString(patternV, "pattern")
	if err != nil {
		return false, err
	}
	platform := "posix"
	if windows {
		platform = "win32"
	}
	ok, err := minimatch.Match(m.r, path, pattern, minimatch.Options{
		NoCase:               runtime.GOOS == "darwin" || runtime.GOOS == "windows",
		WindowsPathsNoEscape: true,
		NoNegate:             true,
		NoComment:            true,
		OptimizationLevel:    2,
		Platform:             platform,
		NoCaseMagicOnly:      true,
	})
	return ok, err
}
