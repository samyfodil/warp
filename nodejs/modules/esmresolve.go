package modules

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

const resolveScript = "node:internal/modules/esm/resolve"

func init() { register("internal/modules/esm/resolve", (*mod).resolveExports) }

// segment is what a path segment of a package target or subpath may not be: . or .. or
// node_modules, plain or percent-encoded, in any case, as node's invalidSegmentRegEx spells it with
// its i flag (written out: Go's case folding would also take ſ for s, which JS's does not).
const segment = `(\.|%2[eE])(\.|%2[eE])?|(n|N|%6[eE]|%4[eE])(o|O|%6[fF]|%4[fF])(d|D|%64|%44)(e|E|%65|%45)` +
	`(_|%5[fF])(m|M|%6[dD]|%4[dD])(o|O|%6[fF]|%4[fF])(d|D|%64|%44)(u|U|%75|%55)(l|L|%6[cC]|%4[cC])` +
	`(e|E|%65|%45)(s|S|%73|%53)`

var (
	doubleSlashRe              = regexp.MustCompile(`[/\\][/\\]`)
	encodedSepRe               = regexp.MustCompile(`%2[fF]|%5[cC]`)
	invalidSegmentRe           = regexp.MustCompile(`(^|\\|/)(` + segment + `)?(\\|/|$)`)
	deprecatedInvalidSegmentRe = regexp.MustCompile(`(^|\\|/)(` + segment + `)(\\|/|$)`)
)

// legacyMainResolveExtensions are what the fs binding's legacyMainResolve found, by its index.
var legacyMainResolveExtensions = [...]string{"", ".js", ".json", ".node", "/index.js", "/index.json",
	"/index.node", "./index.js", "./index.json", "./index.node"}

// kResolvedByMainIndexNode is the last index of a file found from the package's main.
const kResolvedByMainIndexNode = 6

// esmResolve is node's esm/resolve: a specifier resolved to a URL as import resolves it.
type esmResolve struct {
	m *mod
	f *frames

	emitted                                           map[string]bool // emittedPackageWarnings
	realpathCache                                     js.Value
	preserveSymlinks, preserveSymlinksMain, inputType bool
	sep                                               string

	decorateFn, defaultResolveFn, legacyMainFn, exportsFn, importsFn, packageFn, throwIfFn js.Value

	process, assert, internalFS, builtinModule, realpathSync, pathResolve, relativePosix js.Value
	urlCtor, pathToFileURL, fileURLToPath, isURL, urlParse, getCWDURL, setOwnProperty    js.Value
	legacyMainResolve, internalModuleStat, cjsModule, getConditionsSet, pjsonReader      js.Value
	getFormat                                                                            js.Value // defaultGetFormatWithoutErrors, read the first time: the modules require each other
	jsonStringify, hasOwn, ownNames, encodeURIComponent                                  js.Value
	strStartsWith, strEndsWith, strIncludes, strIndexOf, strLastIndexOf, strSlice        js.Value
}

func (m *mod) resolveExports() (js.Value, error) {
	t := &esmResolve{m: m, f: newFrames(m.r, resolveScript), emitted: map[string]bool{}}
	if err := t.setup(); err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(m.r)
	if err != nil {
		return js.Value{}, err
	}
	regExp, err := prim.Get("RegExp")
	if err != nil {
		return js.Value{}, err
	}
	encodedSep, err := m.r.Construct(regExp, js.Value{}, m.str("%2F|%5C"), m.str("i"))
	if err != nil {
		return js.Value{}, err
	}
	return m.object(js.Value{}, "decorateErrorWithCommonJSHints", t.decorateFn, "defaultResolve", t.defaultResolveFn,
		"encodedSepRegEx", encodedSep, "legacyMainResolve", t.legacyMainFn, "packageExportsResolve", t.exportsFn,
		"packageImportsResolve", t.importsFn, "packageResolve", t.packageFn, "throwIfInvalidParentURL", t.throwIfFn)
}

func (t *esmResolve) setup() error {
	r := t.m.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/assert", "internal/fs/utils", "internal/bootstrap/realm", "fs", "path",
		"internal/util", "internal/modules/cjs/loader", "internal/modules/esm/utils",
		"internal/modules/package_json_reader"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	if t.process, err = require.Require(r, "process"); err != nil {
		return err
	}
	posix, err := mods["path"].Get("posix")
	if err != nil {
		return err
	}
	t.assert, t.internalFS, t.pjsonReader = mods["internal/assert"], mods["internal/fs/utils"], mods["internal/modules/package_json_reader"]
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&t.jsonStringify, prim, "JSONStringify"},
		{&t.hasOwn, prim, "ObjectPrototypeHasOwnProperty"},
		{&t.ownNames, prim, "ObjectGetOwnPropertyNames"},
		{&t.encodeURIComponent, prim, "encodeURIComponent"},
		{&t.strStartsWith, prim, "StringPrototypeStartsWith"},
		{&t.strEndsWith, prim, "StringPrototypeEndsWith"},
		{&t.strIncludes, prim, "StringPrototypeIncludes"},
		{&t.strIndexOf, prim, "StringPrototypeIndexOf"},
		{&t.strLastIndexOf, prim, "StringPrototypeLastIndexOf"},
		{&t.strSlice, prim, "StringPrototypeSlice"},
		{&t.builtinModule, mods["internal/bootstrap/realm"], "BuiltinModule"},
		{&t.realpathSync, mods["fs"], "realpathSync"},
		{&t.pathResolve, mods["path"], "resolve"},
		{&t.relativePosix, posix, "relative"},
		{&t.urlCtor, t.m.url, "URL"},
		{&t.pathToFileURL, t.m.url, "pathToFileURL"},
		{&t.fileURLToPath, t.m.url, "fileURLToPath"},
		{&t.isURL, t.m.url, "isURL"},
		{&t.urlParse, t.m.url, "URLParse"},
		{&t.getCWDURL, mods["internal/util"], "getCWDURL"},
		{&t.setOwnProperty, mods["internal/util"], "setOwnProperty"},
		{&t.legacyMainResolve, t.m.fsBinding, "legacyMainResolve"},
		{&t.internalModuleStat, t.m.fsBinding, "internalModuleStat"},
		{&t.cjsModule, mods["internal/modules/cjs/loader"], "Module"},
		{&t.getConditionsSet, mods["internal/modules/esm/utils"], "getConditionsSet"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return err
		}
	}
	sep, err := mods["path"].Get("sep")
	if err != nil {
		return err
	}
	t.sep = sep.String()
	t.preserveSymlinks, _ = builtin.OptionValue("--preserve-symlinks").(bool)
	t.preserveSymlinksMain, _ = builtin.OptionValue("--preserve-symlinks-main").(bool)
	inputType, _ := builtin.OptionValue("--input-type").(string)
	t.inputType = inputType != ""
	safeMap, err := prim.Get("SafeMap")
	if err != nil {
		return err
	}
	if t.realpathCache, err = r.Construct(safeMap, js.Value{}); err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&t.decorateFn, "decorateErrorWithCommonJSHints", 3, t.decorateCall},
		{&t.defaultResolveFn, "defaultResolve", 1, t.defaultResolveCall},
		{&t.legacyMainFn, "legacyMainResolve", 3, t.legacyMainCall},
		{&t.exportsFn, "packageExportsResolve", 5, t.exportsCall},
		{&t.importsFn, "packageImportsResolve", 3, t.importsCall},
		{&t.packageFn, "packageResolve", 3, t.packageCall},
		{&t.throwIfFn, "throwIfInvalidParentURL", 1, t.throwIfCall},
	} {
		if *f.dst, err = goutil.Function(r, f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	return nil
}

func (t *esmResolve) decorateCall(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, t.f.method("decorateErrorWithCommonJSHints", 1019, 17, c.This, t.decorateFn, func() error {
		return t.decorate(c.Argument(0), c.Argument(1), c.Argument(2))
	})
}

func (t *esmResolve) defaultResolveCall(c js.FunctionCall) (out js.Value, err error) {
	err = t.f.method("defaultResolve", 940, 9, c.This, t.defaultResolveFn, func() (err error) {
		out, err = t.defaultResolve(c.Argument(0), c.Argument(1))
		return err
	})
	return out, err
}

func (t *esmResolve) legacyMainCall(c js.FunctionCall) (out js.Value, err error) {
	err = t.f.method("legacyMainResolve", 199, 10, c.This, t.legacyMainFn, func() (err error) {
		out, err = t.legacyMain(c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return out, err
}

func (t *esmResolve) exportsCall(c js.FunctionCall) (out js.Value, err error) {
	err = t.f.method("packageExportsResolve", 589, 9, c.This, t.exportsFn, func() (err error) {
		out, err = t.packageExports(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
		return err
	})
	return out, err
}

func (t *esmResolve) importsCall(c js.FunctionCall) (out js.Value, err error) {
	err = t.f.method("packageImportsResolve", 695, 23, c.This, t.importsFn, func() (err error) {
		out, err = t.packageImports(c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return out, err
}

func (t *esmResolve) packageCall(c js.FunctionCall) (out js.Value, err error) {
	err = t.f.method("packageResolve", 764, 21, c.This, t.packageFn, func() (err error) {
		out, err = t.packageResolve(c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return out, err
}

func (t *esmResolve) throwIfCall(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, t.f.method("throwIfInvalidParentURL", 926, 41, c.This, t.throwIfFn, func() error {
		return t.throwIfInvalidParentURL(c.Argument(0))
	})
}

// value runs fn, a function of this file a plain call made, in its frame at line:col.
func (t *esmResolve) value(name string, line, col int, fn func() (js.Value, error)) (out js.Value, err error) {
	err = t.f.in(name, line, col, func() (err error) {
		out, err = fn()
		return err
	})
	return out, err
}

// call is f(...args), called plainly.
func (t *esmResolve) call(f js.Value, args ...js.Value) (js.Value, error) {
	return t.m.r.Call(f, js.Value{}, args...)
}

// invoke is o[key](...args), src naming o[key] in V8's TypeError when it is no function.
func (t *esmResolve) invoke(o js.Value, key, src string, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(t.m.r, o, t.m.str(key))
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, t.m.r.ThrowTypeError("%s is not a function", src)
	}
	return t.m.r.Call(f, o, args...)
}

func (t *esmResolve) get(o js.Value, key string) (js.Value, error) {
	return goutil.Get(t.m.r, o, t.m.str(key))
}

func (t *esmResolve) newURL(args ...js.Value) (js.Value, error) {
	return t.m.r.Construct(t.urlCtor, js.Value{}, args...)
}

func (t *esmResolve) toPath(v js.Value) (js.Value, error) { return t.call(t.fileURLToPath, v) }

// newError is new codes[code](...args) of internal/errors.
func (t *esmResolve) newError(code string, args ...js.Value) (js.Value, error) {
	return nerrors.New(t.m.r, "", code, args...)
}

// throwError throws new codes[code](...args).
func (t *esmResolve) throwError(code string, args ...js.Value) error {
	return nerrors.Throw(t.newError(code, args...))
}

// throwFrom throws the error fn returns, as `throw fn(...)` does.
func (t *esmResolve) throwFrom(name string, line, col int, fn func() (js.Value, error)) error {
	e, err := t.value(name, line, col, fn)
	if err != nil {
		return err
	}
	return t.m.r.Throw(e)
}

// text is `${v}`.
func text(v js.Value) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	return v.ToString()
}

// u16Index is s.indexOf(sub) in UTF-16 units.
func u16Index(s, sub string) int {
	if wtf8.IsASCII(s) && wtf8.IsASCII(sub) {
		return strings.Index(s, sub)
	}
	a, b := wtf8.Decode(s), wtf8.Decode(sub)
	for i := 0; i+len(b) <= len(a); i++ {
		if unitsEqual(a[i:i+len(b)], b) {
			return i
		}
	}
	return -1
}

// u16LastIndex is s.lastIndexOf(sub) in UTF-16 units.
func u16LastIndex(s, sub string) int {
	if wtf8.IsASCII(s) && wtf8.IsASCII(sub) {
		return strings.LastIndex(s, sub)
	}
	a, b := wtf8.Decode(s), wtf8.Decode(sub)
	for i := len(a) - len(b); i >= 0; i-- {
		if unitsEqual(a[i:i+len(b)], b) {
			return i
		}
	}
	return -1
}

func unitsEqual(a, b []uint16) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// u16Slice is s.slice(start, end) in UTF-16 units, end < 0 counting from the end as slice does
// and noEnd for slice(start).
func u16Slice(s string, start, end int, noEnd bool) string {
	ascii := wtf8.IsASCII(s)
	n := len(s)
	var units []uint16
	if !ascii {
		units = wtf8.Decode(s)
		n = len(units)
	}
	if noEnd {
		end = n
	}
	clamp := func(i int) int {
		if i < 0 {
			return max(n+i, 0)
		}
		return min(i, n)
	}
	start, end = clamp(start), clamp(end)
	if start >= end {
		return ""
	}
	if ascii {
		return s[start:end]
	}
	return wtf8.Encode(units[start:end])
}

func u16HasPrefix(s, p string) bool {
	if strings.HasPrefix(s, p) || wtf8.IsASCII(p) {
		return strings.HasPrefix(s, p)
	}
	a, b := wtf8.Decode(s), wtf8.Decode(p)
	return len(b) <= len(a) && unitsEqual(a[:len(b)], b)
}

func u16HasSuffix(s, p string) bool {
	if strings.HasSuffix(s, p) || wtf8.IsASCII(p) {
		return strings.HasSuffix(s, p)
	}
	a, b := wtf8.Decode(s), wtf8.Decode(p)
	return len(b) <= len(a) && unitsEqual(a[len(a)-len(b):], b)
}

// startsWith is StringPrototypeStartsWith(v, p): the primordial's for a v that is no string.
func (t *esmResolve) startsWith(v js.Value, p string) (bool, error) {
	if v.IsString() {
		return u16HasPrefix(v.String(), p), nil
	}
	res, err := t.call(t.strStartsWith, v, t.m.str(p))
	return res.ToBoolean(), err
}

func (t *esmResolve) endsWith(v js.Value, p string) (bool, error) {
	if v.IsString() {
		return u16HasSuffix(v.String(), p), nil
	}
	res, err := t.call(t.strEndsWith, v, t.m.str(p))
	return res.ToBoolean(), err
}

func (t *esmResolve) includes(v js.Value, p string) (bool, error) {
	if v.IsString() {
		return u16Index(v.String(), p) >= 0, nil
	}
	res, err := t.call(t.strIncludes, v, t.m.str(p))
	return res.ToBoolean(), err
}

func (t *esmResolve) index(f js.Value, last bool, v js.Value, p string) (int, error) {
	if v.IsString() {
		if last {
			return u16LastIndex(v.String(), p), nil
		}
		return u16Index(v.String(), p), nil
	}
	res, err := t.call(f, v, t.m.str(p))
	if err != nil {
		return 0, err
	}
	n, err := res.ToNumber()
	return int(n), err
}

// indexOf is StringPrototypeIndexOf(v, p).
func (t *esmResolve) indexOf(v js.Value, p string) (int, error) {
	return t.index(t.strIndexOf, false, v, p)
}

// lastIndexOf is StringPrototypeLastIndexOf(v, p).
func (t *esmResolve) lastIndexOf(v js.Value, p string) (int, error) {
	return t.index(t.strLastIndexOf, true, v, p)
}

// slice is StringPrototypeSlice(v, start, end), or StringPrototypeSlice(v, start) for noEnd.
func (t *esmResolve) slice(v js.Value, start, end float64, noEnd bool) (js.Value, error) {
	if v.IsString() && start == float64(int(start)) && (noEnd || end == float64(int(end))) {
		return t.m.str(u16Slice(v.String(), int(start), int(end), noEnd)), nil
	}
	args := []js.Value{v, t.m.r.Number(start)}
	if !noEnd {
		args = append(args, t.m.r.Number(end))
	}
	return t.call(t.strSlice, args...)
}

// length is v.length as a number, NaN for none.
func (t *esmResolve) length(v js.Value) (float64, error) {
	if v.IsString() {
		return float64(wtf8.CountUnits(v.String())), nil
	}
	n, err := t.get(v, "length")
	if err != nil {
		return 0, err
	}
	return n.ToNumber()
}

// ownNamesOf is ObjectGetOwnPropertyNames(o), its names as Go strings.
func (t *esmResolve) ownNamesOf(o js.Value) ([]string, error) {
	keys, err := t.call(t.ownNames, o)
	if err != nil {
		return nil, err
	}
	n, err := t.length(keys)
	if err != nil {
		return nil, err
	}
	out := make([]string, int(n))
	for i := range out {
		k, err := keys.GetIndex(int64(i))
		if err != nil {
			return nil, err
		}
		out[i] = k.String()
	}
	return out, nil
}

// at is specifier[i], with the frame at line:col for a specifier that is no string.
func (t *esmResolve) at(fn string, line, col int, v js.Value, i int) (js.Value, error) {
	if v.IsString() {
		s := v.String()
		if wtf8.IsASCII(s) {
			if i < len(s) {
				return t.m.str(s[i : i+1]), nil
			}
			return js.Value{}, nil
		}
		if u, ok := wtf8.UnitAt(s, i); ok {
			return t.m.str(wtf8.Encode([]uint16{u})), nil
		}
		return js.Value{}, nil
	}
	t.f.at(fn, line, col)
	return goutil.Get(t.m.r, v, t.m.str(strconv.Itoa(i)))
}

// isRelativeSpecifier is node's isRelativeSpecifier(specifier): ., .., or a path under either.
func (t *esmResolve) isRelativeSpecifier(spec js.Value) (bool, error) {
	if spec.IsString() {
		s := spec.String()
		return s == "." || s == ".." || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../"), nil
	}
	const fn = "isRelativeSpecifier"
	var out bool
	err := t.f.in(fn, 801, 16, func() error {
		c, err := t.at(fn, 801, 16, spec, 0)
		if err != nil || !is(c, ".") {
			return err
		}
		// if (specifier.length === n || specifier[n] === '/') return true, for n 1 then 2, the
		// second only after specifier[1] === '.'.
		for n, site := range [][4]int{1: {802, 19, 802, 44}, 2: {804, 21, 804, 46}} {
			if n == 0 {
				continue
			}
			if n == 2 {
				if c, err = t.at(fn, 803, 18, spec, 1); err != nil || !is(c, ".") {
					return err
				}
			}
			t.f.at(fn, site[0], site[1])
			length, err := t.get(spec, "length")
			if err != nil {
				return err
			}
			if length.StrictEquals(t.m.r.Number(float64(n))) {
				out = true
				return nil
			}
			if c, err = t.at(fn, site[2], site[3], spec, n); err != nil {
				return err
			}
			if is(c, "/") {
				out = true
				return nil
			}
		}
		return nil
	})
	return out, err
}

// isRelativeOrAbsolute is node's shouldBeTreatedAsRelativeOrAbsolutePath(specifier).
func (t *esmResolve) isRelativeOrAbsolute(spec js.Value) (bool, error) {
	if spec.IsString() {
		s := spec.String()
		if s == "" {
			return false, nil
		}
		if s[0] == '/' {
			return true, nil
		}
		return t.isRelativeSpecifier(spec)
	}
	const fn = "shouldBeTreatedAsRelativeOrAbsolutePath"
	var out bool
	err := t.f.in(fn, 816, 16, func() error {
		c, err := t.at(fn, 816, 16, spec, 0)
		if err != nil || is(c, "/") {
			out = err == nil
			return err
		}
		t.f.at(fn, 817, 10)
		out, err = t.isRelativeSpecifier(spec)
		return err
	})
	return out, err
}

// isBareSpecifier is node's isBareSpecifier(specifier).
func (t *esmResolve) isBareSpecifier(spec js.Value) (bool, error) {
	if spec.IsString() {
		s := spec.String()
		return s != "" && s[0] != '/' && s[0] != '.', nil
	}
	const fn = "isBareSpecifier"
	var out bool
	err := t.f.in(fn, 793, 19, func() error {
		for _, col := range []int{19, 35, 59} {
			c, err := t.at(fn, 793, col, spec, 0)
			if err != nil {
				return err
			}
			switch col {
			case 19:
				if !c.ToBoolean() {
					return nil
				}
			case 35:
				if is(c, "/") {
					return nil
				}
			case 59:
				out = !is(c, ".")
			}
		}
		return nil
	})
	return out, err
}

// warn is process.emitWarning(message, 'DeprecationWarning', code) at line:col of fn.
func (t *esmResolve) warn(fn string, line, col int, code string, message func() (string, error)) error {
	r := t.m.r
	t.f.at(fn, line, col)
	emit, err := goutil.Get(r, t.process, t.m.str("emitWarning"))
	if err != nil {
		return err
	}
	msg, err := message()
	if err != nil {
		return err
	}
	t.f.at(fn, line, col)
	if !emit.IsFunction() {
		return r.ThrowTypeError("process.emitWarning is not a function")
	}
	_, err = r.Call(emit, t.process, t.m.str(msg), t.m.str("DeprecationWarning"), t.m.str(code))
	return err
}

// deprecationsOff is process.noDeprecation, read at line:15 of fn.
func (t *esmResolve) deprecationsOff(fn string, line int) (bool, error) {
	t.f.at(fn, line, 15)
	v, err := t.get(t.process, "noDeprecation")
	return v.ToBoolean(), err
}

// importedFrom is the ` imported from ${fileURLToPath(base)}` of a truthy base, its call at
// line:col of fn.
func (t *esmResolve) importedFrom(fn string, line, col int, base js.Value) (string, error) {
	if !base.ToBoolean() {
		return "", nil
	}
	t.f.at(fn, line, col)
	p, err := t.toPath(base)
	if err != nil {
		return "", err
	}
	s, err := text(p)
	return " imported from " + s, err
}

// emitTrailingSlashPatternDeprecation warns once per package.json and match of a pattern matched
// by a subpath ending in "/".
func (t *esmResolve) emitTrailingSlashPatternDeprecation(match, pjsonURL, base js.Value) error {
	const fn = "emitTrailingSlashPatternDeprecation"
	r := t.m.r
	if off, err := t.deprecationsOff(fn, 72); err != nil || off {
		return err
	}
	t.f.at(fn, 75, 21)
	pjsonPath, err := t.toPath(pjsonURL)
	if err != nil {
		return err
	}
	key := func() (string, error) {
		k, err := goutil.Add(r, pjsonPath, t.m.str("|"))
		if err != nil {
			return "", err
		}
		if k, err = goutil.Add(r, k, match); err != nil {
			return "", err
		}
		return k.String(), nil
	}
	k, err := key()
	if err != nil || t.emitted[k] {
		return err
	}
	if k, err = key(); err != nil {
		return err
	}
	t.emitted[k] = true
	return t.warn(fn, 78, 11, "DEP0155", func() (string, error) {
		m, err := text(match)
		if err != nil {
			return "", err
		}
		p, err := text(pjsonPath)
		if err != nil {
			return "", err
		}
		from, err := t.importedFrom(fn, 81, 32, base)
		return `Use of deprecated trailing slash pattern mapping "` + m + `" in the "exports" field module resolution of the package at ` +
			p + from + `. Mapping specifiers ending in "/" is no longer supported.`, err
	})
}

// emitInvalidSegmentDeprecation warns of a target or subpath with an empty segment.
func (t *esmResolve) emitInvalidSegmentDeprecation(target string, request, match, pjsonURL js.Value, internal bool,
	base js.Value, isTarget bool) error {
	const fn = "emitInvalidSegmentDeprecation"
	if off, err := t.deprecationsOff(fn, 101); err != nil || off {
		return err
	}
	t.f.at(fn, 104, 21)
	pjsonPath, err := t.toPath(pjsonURL)
	if err != nil {
		return err
	}
	t.f.at(fn, 105, 18)
	subject := target
	if !isTarget {
		if subject, err = text(request); err != nil {
			return err
		}
	}
	double := doubleSlashRe.MatchString(subject)
	return t.warn(fn, 106, 11, "DEP0166", func() (string, error) {
		kind := "leading or trailing slash matching"
		if double {
			kind = "double slash"
		}
		req, err := text(request)
		if err != nil {
			return "", err
		}
		matched := ""
		if !request.StrictEquals(match) {
			m, err := text(match)
			if err != nil {
				return "", err
			}
			matched = `matched to "` + m + `" `
		}
		field := "exports"
		if internal {
			field = "imports"
		}
		p, err := text(pjsonPath)
		if err != nil {
			return "", err
		}
		from, err := t.importedFrom(fn, 111, 46, base)
		return "Use of deprecated " + kind + ` resolving "` + target + `" for module request "` + req + `" ` + matched +
			`in the "` + field + `" field module resolution of the package at ` + p + from + ".", err
	})
}

// emitLegacyIndexDeprecation warns of an ES module package main found by extension or index.
func (t *esmResolve) emitLegacyIndexDeprecation(url js.Value, path string, pkgPath, base, main js.Value) error {
	const fn = "emitLegacyIndexDeprecation"
	r := t.m.r
	if off, err := t.deprecationsOff(fn, 127); err != nil || off {
		return err
	}
	if t.getFormat.IsUndefined() {
		getFormat, err := builtin.Require(r, "internal/modules/esm/get_format")
		if err != nil {
			return err
		}
		g, err := getFormat.Get("defaultGetFormatWithoutErrors")
		if err != nil {
			return err
		}
		t.getFormat = g.Keep()
	}
	t.f.at(fn, 130, 18)
	format, err := t.call(t.getFormat, url)
	if err != nil || !is(format, "module") {
		return err
	}
	t.f.at(fn, 132, 20)
	basePath, err := t.toPath(base)
	if err != nil {
		return err
	}
	pkg, err := text(pkgPath)
	if err != nil {
		return err
	}
	entry := func(line int) (string, error) {
		t.f.at(fn, line, 9)
		return u16Slice(path, wtf8.CountUnits(pkg), 0, true), nil
	}
	if !main.ToBoolean() {
		return t.warn(fn, 134, 13, "DEP0151", func() (string, error) {
			e, err := entry(137)
			if err != nil {
				return "", err
			}
			b, err := text(basePath)
			return `No "main" or "exports" field defined in the package.json for ` + pkg +
				` resolving the main entry point "` + e + `", imported from ` + b +
				".\nDefault \"index\" lookups for the main are deprecated for ES modules.", err
		})
	}
	t.f.at(fn, 142, 14)
	var resolved string
	if main.IsString() {
		if resolved, err = t.m.path.Resolve(pkg, main.String()); err != nil {
			return err
		}
	} else {
		v, err := t.call(t.pathResolve, pkgPath, main)
		if err != nil {
			return err
		}
		resolved = v.String()
	}
	if resolved == path {
		return nil
	}
	return t.warn(fn, 143, 13, "DEP0151", func() (string, error) {
		m, err := text(main)
		if err != nil {
			return "", err
		}
		e, err := entry(146)
		if err != nil {
			return "", err
		}
		b, err := text(basePath)
		return "Package " + pkg + ` has a "main" field set to "` + m +
			`", excluding the full filename and extension to the resolved file at "` + e + `", imported from ` + b +
			".\n Automatic extension resolution of the \"main\" field is deprecated for ES modules.", err
	})
}

// legacyMain is node's legacyMainResolve(packageJSONUrl, packageConfig, base): the package's main
// as CommonJS finds it, by its main field, an extension or an index.
func (t *esmResolve) legacyMain(pjURL, config, base js.Value) (js.Value, error) {
	const fn = "legacyMainResolve"
	r := t.m.r
	t.f.at(fn, 199, 10)
	isURL, err := t.call(t.isURL, pjURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 199, 3)
	if _, err := t.call(t.assert, isURL); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 200, 33)
	dot, err := t.newURL(t.m.str("."), pjURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 200, 19)
	pkgPath, err := t.toPath(dot)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 202, 27)
	if isURL, err = t.call(t.isURL, base); err != nil {
		return js.Value{}, err
	}
	baseArg := base
	if isURL.ToBoolean() {
		t.f.at(fn, 202, 46)
		if baseArg, err = t.get(base, "href"); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 204, 69)
	main, err := t.get(config, "main")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 204, 26)
	option, err := t.call(t.legacyMainResolve, pkgPath, main, baseArg)
	if err != nil {
		return js.Value{}, err
	}
	n, err := option.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	maybeMain := t.m.str("")
	if n <= kResolvedByMainIndexNode {
		t.f.at(fn, 207, 19)
		if maybeMain, err = t.get(config, "main"); err != nil {
			return js.Value{}, err
		}
		if !maybeMain.ToBoolean() {
			maybeMain = t.m.str("./")
		}
	}
	var ext js.Value
	if i := int(n); float64(i) == n && i >= 0 && i < len(legacyMainResolveExtensions) {
		ext = t.m.str(legacyMainResolveExtensions[i])
	}
	joined, err := goutil.Add(r, maybeMain, ext)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 208, 24)
	resolvedPath, err := t.m.path.Resolve(pkgPath.String(), joined.String())
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 209, 23)
	resolvedURL, err := t.call(t.pathToFileURL, t.m.str(resolvedPath))
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 211, 86)
	if main, err = t.get(config, "main"); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 211, 3)
	if err := t.f.in("emitLegacyIndexDeprecation", 127, 15, func() error {
		return t.emitLegacyIndexDeprecation(resolvedURL, resolvedPath, pkgPath, base, main)
	}); err != nil {
		return js.Value{}, err
	}
	return resolvedURL, nil
}

// basePath is a finalizeResolution's try of fileURLToPath(base) at line:18, or base when it throws.
func (t *esmResolve) basePath(line int, base js.Value) (js.Value, error) {
	t.f.at("finalizeResolution", line, 18)
	p, err := t.toPath(base)
	if err == nil {
		return p, nil
	}
	if _, ok := goutil.Thrown(err); ok {
		return base, nil
	}
	return js.Value{}, err
}

// finalize is node's finalizeResolution(resolved, base, preserveSymlinks): the file URL resolved,
// a file's, made real unless symlinks are preserved.
func (t *esmResolve) finalize(resolved, base js.Value, preserve bool) (js.Value, error) {
	const fn = "finalizeResolution"
	r := t.m.r
	t.f.at(fn, 229, 53)
	pathname, err := t.get(resolved, "pathname")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 229, 7)
	ps, err := text(pathname)
	if err != nil {
		return js.Value{}, err
	}
	if encodedSepRe.MatchString(ps) {
		basePath, err := t.basePath(232, base)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 237, 16)
		if pathname, err = t.get(resolved, "pathname"); err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 236, 11)
		return js.Value{}, t.throwError("ERR_INVALID_MODULE_SPECIFIER", pathname,
			t.m.str(`must not include encoded "/" or "\" characters`), basePath)
	}
	t.f.at(fn, 243, 12)
	path, err := t.toPath(resolved)
	if err != nil {
		e, ok := goutil.Thrown(err)
		if !ok {
			return js.Value{}, err
		}
		for _, p := range []struct {
			key string
			v   js.Value
			col int
		}{{"input", resolved, 37}, {"module", base, 38}} {
			t.f.at(fn, 245+p.col-37, p.col)
			s, err := text(p.v)
			if err != nil {
				return js.Value{}, err
			}
			t.f.at(fn, 245+p.col-37, 5)
			if _, err := t.call(t.setOwnProperty, e, t.m.str(p.key), t.m.str(s)); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, r.Throw(e)
	}
	// resolve.js strips a trailing "/" when StringPrototypeEndsWith(internalFsBinding, path, '/'),
	// "[object Object]".endsWith(path): never for the absolute path fileURLToPath gives.
	t.f.at(fn, 250, 35)
	stats, err := r.Call(t.internalModuleStat, t.m.fsBinding, t.m.fsBinding, path)
	if err != nil {
		return js.Value{}, err
	}
	n, _ := stats.ToNumber()
	switch {
	case stats.IsNumber() && n == 1:
		basePath, err := t.basePath(259, base)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 263, 58)
		s, err := resolved.ToString()
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 263, 11)
		return js.Value{}, t.throwError("ERR_UNSUPPORTED_DIR_IMPORT", path, basePath, t.m.str(s))
	case !stats.IsNumber() || n != 0:
		if err := t.reportDependency(path, resolved); err != nil {
			return js.Value{}, err
		}
		basePath, err := t.basePath(271, base)
		if err != nil {
			return js.Value{}, err
		}
		missing := path
		if !path.ToBoolean() {
			t.f.at(fn, 276, 24)
			if missing, err = t.get(resolved, "pathname"); err != nil {
				return js.Value{}, err
			}
		}
		t.f.at(fn, 275, 11)
		return js.Value{}, t.throwError("ERR_MODULE_NOT_FOUND", missing, basePath, resolved)
	}
	if preserve {
		return resolved, nil
	}
	t.f.at(fn, 281, 19)
	key, err := t.get(t.internalFS, "realpathCacheKey")
	if err != nil {
		return js.Value{}, err
	}
	options, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.Set(r, options, key, t.realpathCache); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 280, 18)
	real, err := t.call(t.realpathSync, path, options)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 283, 11)
	search, err := goutil.Destructure(r, resolved, "search", "resolved")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 283, 19)
	hash, err := goutil.Destructure(r, resolved, "hash", "resolved")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 285, 31)
	slash := ""
	if u16HasSuffix(path.String(), t.sep) {
		slash = "/"
	}
	full, err := goutil.Add(r, real, t.m.str(slash))
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 285, 9)
	if resolved, err = t.call(t.pathToFileURL, full); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 286, 14)
	if err := goutil.Set(r, resolved, t.m.str("search"), search); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 287, 14)
	return resolved, goutil.Set(r, resolved, t.m.str("hash"), hash)
}

// reportDependency is finalizeResolution's process.send({ 'watch:require': [...] }) of a file that
// is not there, for a watch mode parent.
func (t *esmResolve) reportDependency(path, resolved js.Value) error {
	const fn = "finalizeResolution"
	r := t.m.r
	t.f.at(fn, 266, 17)
	env, err := t.get(t.process, "env")
	if err != nil {
		return err
	}
	t.f.at(fn, 266, 21)
	watch, err := t.get(env, "WATCH_REPORT_DEPENDENCIES")
	if err != nil || !watch.ToBoolean() {
		return err
	}
	t.f.at(fn, 266, 58)
	send, err := t.get(t.process, "send")
	if err != nil || !send.ToBoolean() {
		return err
	}
	file := path
	if !path.ToBoolean() {
		t.f.at(fn, 267, 57)
		if file, err = t.get(resolved, "pathname"); err != nil {
			return err
		}
	}
	list, err := r.NewArray(file)
	if err != nil {
		return err
	}
	msg, err := t.m.object(js.Value{}, "watch:require", list)
	if err != nil {
		return err
	}
	t.f.at(fn, 267, 15)
	_, err = t.invoke(t.process, "send", "process.send", msg)
	return err
}

// importNotDefined is node's importNotDefined(specifier, packageJSONUrl, base).
func (t *esmResolve) importNotDefined(specifier, pjURL, base js.Value) (js.Value, error) {
	const fn = "importNotDefined"
	pkg := pjURL
	if pjURL.ToBoolean() {
		t.f.at(fn, 302, 48)
		dot, err := t.newURL(t.m.str("."), pjURL)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 302, 34)
		if pkg, err = t.toPath(dot); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 303, 5)
	basePath, err := t.toPath(base)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 301, 10)
	return t.newError("ERR_PACKAGE_IMPORT_NOT_DEFINED", specifier, pkg, basePath)
}

// packageDir is fileURLToPath(new URL('.', packageJSONUrl)), new at line:col of fn and the call at
// line:pcol.
func (t *esmResolve) packageDir(fn string, line, col, pcol int, pjURL js.Value) (js.Value, error) {
	t.f.at(fn, line, col)
	dot, err := t.newURL(t.m.str("."), pjURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, line, pcol)
	return t.toPath(dot)
}

// basePathOf is base && fileURLToPath(base), the call at line:col of fn.
func (t *esmResolve) basePathOf(fn string, line, col int, base js.Value) (js.Value, error) {
	if !base.ToBoolean() {
		return base, nil
	}
	t.f.at(fn, line, col)
	return t.toPath(base)
}

// exportsNotFound is node's exportsNotFound(subpath, packageJSONUrl, base).
func (t *esmResolve) exportsNotFound(subpath, pjURL, base js.Value) (js.Value, error) {
	const fn = "exportsNotFound"
	pkg, err := t.packageDir(fn, 315, 19, 5, pjURL)
	if err != nil {
		return js.Value{}, err
	}
	basePath, err := t.basePathOf(fn, 316, 13, base)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 314, 10)
	return t.newError("ERR_PACKAGE_PATH_NOT_EXPORTED", pkg, subpath, basePath)
}

// throwExportsNotFound is `throw exportsNotFound(subpath, packageJSONUrl, base)` at line:col of fn.
func (t *esmResolve) throwExportsNotFound(fn string, line, col int, subpath, pjURL, base js.Value) error {
	t.f.at(fn, line, col)
	return t.throwFrom("exportsNotFound", 315, 19, func() (js.Value, error) {
		return t.exportsNotFound(subpath, pjURL, base)
	})
}

// throwInvalidSubpath is node's throwInvalidSubpath(request, match, packageJSONUrl, internal, base).
func (t *esmResolve) throwInvalidSubpath(request, match, pjURL js.Value, internal bool, base js.Value) error {
	const fn = "throwInvalidSubpath"
	m, err := text(match)
	if err != nil {
		return err
	}
	field := "exports"
	if internal {
		field = "imports"
	}
	t.f.at(fn, 331, 5)
	p, err := t.toPath(pjURL)
	if err != nil {
		return err
	}
	ps, err := text(p)
	if err != nil {
		return err
	}
	reason := `request is not a valid match in pattern "` + m + `" for the "` + field + `" resolution of ` + ps
	basePath, err := t.basePathOf(fn, 333, 50, base)
	if err != nil {
		return err
	}
	t.f.at(fn, 332, 9)
	return t.throwError("ERR_INVALID_MODULE_SPECIFIER", request, t.m.str(reason), basePath)
}

// invalidPackageTarget is node's invalidPackageTarget(subpath, target, packageJSONUrl, internal,
// base).
func (t *esmResolve) invalidPackageTarget(subpath, target, pjURL js.Value, internal bool, base js.Value) (js.Value, error) {
	const fn = "invalidPackageTarget"
	var err error
	if target.TypeOf() == "object" && !target.IsNull() {
		t.f.at(fn, 348, 14)
		if target, err = t.call(t.jsonStringify, target, t.m.null, t.m.str("")); err != nil {
			return js.Value{}, err
		}
	} else {
		t.f.at(fn, 350, 14)
		s, err := text(target)
		if err != nil {
			return js.Value{}, err
		}
		target = t.m.str(s)
	}
	pkg, err := t.packageDir(fn, 353, 19, 5, pjURL)
	if err != nil {
		return js.Value{}, err
	}
	basePath, err := t.basePathOf(fn, 354, 23, base)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 352, 10)
	return t.newError("ERR_INVALID_PACKAGE_TARGET", pkg, subpath, target, t.m.r.Bool(internal), basePath)
}

// throwInvalidTarget is `throw invalidPackageTarget(...)` at line:col of fn.
func (t *esmResolve) throwInvalidTarget(fn string, line, col int, subpath, target, pjURL js.Value, internal bool,
	base js.Value) error {
	t.f.at(fn, line, col)
	return t.throwFrom("invalidPackageTarget", 347, 3, func() (js.Value, error) {
		return t.invalidPackageTarget(subpath, target, pjURL, internal, base)
	})
}

// request is the module request a target's subpath was matched from: match with its * replaced
// by subpath for a pattern, else match + subpath.
func (t *esmResolve) request(fn string, line, col int, match js.Value, subpath string, pattern bool) (js.Value, error) {
	if pattern {
		t.f.at(fn, line, col)
		return t.m.str(strings.Replace(match.String(), "*", subpath, 1)), nil
	}
	return goutil.Add(t.m.r, match, t.m.str(subpath))
}

// resolveTargetString is node's resolvePackageTargetString: the URL of a target string of a
// package's exports or imports, its subpath appended or put for its pattern's *.
func (t *esmResolve) resolveTargetString(target, subpath string, match, pjURL, base js.Value, pattern, internal,
	isPathMap bool, conditions js.Value) (js.Value, error) {
	const fn = "resolvePackageTargetString"
	r := t.m.r
	targetV := t.m.str(target)
	invalid := func(line, col int) (js.Value, error) {
		return js.Value{}, t.throwInvalidTarget(fn, line, col, match, targetV, pjURL, internal, base)
	}
	if subpath != "" && !pattern && !strings.HasSuffix(target, "/") {
		return invalid(389, 11)
	}
	if !strings.HasPrefix(target, "./") {
		if internal && !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "../") {
			t.f.at(fn, 397, 12)
			can, err := t.call(t.m.urlCanParse, targetV)
			if err != nil {
				return js.Value{}, err
			}
			if !can.ToBoolean() {
				exportTarget := target + subpath
				if pattern {
					t.f.at(fn, 399, 11)
					exportTarget = strings.ReplaceAll(target, "*", subpath)
				}
				t.f.at(fn, 401, 16)
				return t.value("packageResolve", 764, 21, func() (js.Value, error) {
					return t.packageResolve(t.m.str(exportTarget), pjURL, conditions)
				})
			}
		}
		return invalid(405, 11)
	}
	if rest := target[2:]; invalidSegmentRe.MatchString(rest) {
		if deprecatedInvalidSegmentRe.MatchString(rest) {
			return invalid(420, 13)
		}
		if !isPathMap {
			req, err := t.request(fn, 412, 11, match, subpath, pattern)
			if err != nil {
				return js.Value{}, err
			}
			resolvedTarget := target
			if pattern {
				t.f.at(fn, 415, 11)
				resolvedTarget = strings.ReplaceAll(target, "*", subpath)
			}
			t.f.at(fn, 417, 9)
			if err := t.f.in("emitInvalidSegmentDeprecation", 101, 15, func() error {
				return t.emitInvalidSegmentDeprecation(resolvedTarget, req, match, pjURL, internal, base, true)
			}); err != nil {
				return js.Value{}, err
			}
		}
	}
	t.f.at(fn, 424, 20)
	resolved, err := t.newURL(targetV, pjURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 425, 33)
	resolvedPath, err := t.get(resolved, "pathname")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 426, 23)
	dot, err := t.newURL(t.m.str("."), pjURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 426, 52)
	packagePath, err := t.get(dot, "pathname")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 428, 8)
	var inside bool
	if resolvedPath.IsString() && packagePath.IsString() {
		inside = u16HasPrefix(resolvedPath.String(), packagePath.String())
	} else {
		v, err := t.call(t.strStartsWith, resolvedPath, packagePath)
		if err != nil {
			return js.Value{}, err
		}
		inside = v.ToBoolean()
	}
	if !inside {
		return invalid(429, 11)
	}
	if subpath == "" {
		return resolved, nil
	}
	if invalidSegmentRe.MatchString(subpath) {
		req, err := t.request(fn, 435, 31, match, subpath, pattern)
		if err != nil {
			return js.Value{}, err
		}
		if deprecatedInvalidSegmentRe.MatchString(subpath) {
			t.f.at(fn, 444, 7)
			return js.Value{}, t.f.in("throwInvalidSubpath", 331, 5, func() error {
				return t.throwInvalidSubpath(req, match, pjURL, internal, base)
			})
		}
		if !isPathMap {
			resolvedTarget := target
			if pattern {
				t.f.at(fn, 439, 11)
				resolvedTarget = strings.ReplaceAll(target, "*", subpath)
			}
			t.f.at(fn, 441, 9)
			if err := t.f.in("emitInvalidSegmentDeprecation", 101, 15, func() error {
				return t.emitInvalidSegmentDeprecation(resolvedTarget, req, match, pjURL, internal, base, false)
			}); err != nil {
				return js.Value{}, err
			}
		}
	}
	if pattern {
		t.f.at(fn, 450, 59)
		href, err := t.get(resolved, "href")
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 450, 7)
		h, err := text(href)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 449, 12)
		return t.newURL(t.m.str(strings.ReplaceAll(h, "*", subpath)))
	}
	t.f.at(fn, 454, 10)
	return r.Construct(t.urlCtor, js.Value{}, t.m.str(subpath), resolved)
}

// isArrayIndex is node's isArrayIndex(key).
func (t *esmResolve) isArrayIndex(key string) (bool, error) {
	n, err := t.m.str(key).ToNumber()
	if err != nil {
		return false, err
	}
	if t.m.r.Number(n).String() != key {
		return false, nil
	}
	return n >= 0 && n < 0xFFFF_FFFF, nil
}

// resolveTarget is node's resolvePackageTarget: the URL of a target of a package's exports or
// imports, a string, the first of an array that resolves, or the first condition of an object
// conditions has; null for an excluded target and undefined for no condition.
func (t *esmResolve) resolveTarget(pjURL, target js.Value, subpath string, packageSubpath, base js.Value, pattern,
	internal, isPathMap bool, conditions js.Value) (js.Value, error) {
	const fn = "resolvePackageTarget"
	r := t.m.r
	again := func(line, col int, target js.Value) (js.Value, error) {
		t.f.at(fn, line, col)
		return t.value(fn, 483, 7, func() (js.Value, error) {
			return t.resolveTarget(pjURL, target, subpath, packageSubpath, base, pattern, internal, isPathMap, conditions)
		})
	}
	switch {
	case target.IsString():
		t.f.at(fn, 484, 12)
		return t.value("resolvePackageTargetString", 388, 43, func() (js.Value, error) {
			return t.resolveTargetString(target.String(), subpath, packageSubpath, pjURL, base, pattern, internal,
				isPathMap, conditions)
		})
	case target.IsArray():
		t.f.at(fn, 488, 16)
		n, err := t.get(target, "length")
		if err != nil {
			return js.Value{}, err
		}
		if n.StrictEquals(r.Number(0)) {
			return t.m.null, nil
		}
		var last js.Value
		for i := 0; ; i++ {
			t.f.at(fn, 493, 32)
			more, err := less(i, target)
			if err != nil {
				return js.Value{}, err
			}
			if !more {
				break
			}
			t.f.at(fn, 494, 32)
			item, err := target.GetIndex(int64(i))
			if err != nil {
				return js.Value{}, err
			}
			res, err := again(497, 25, item)
			if err != nil {
				e, ok := goutil.Thrown(err)
				if !ok {
					return js.Value{}, err
				}
				last = e
				t.f.at(fn, 502, 15)
				code, err := goutil.Get(r, e, t.m.str("code"))
				if err != nil {
					return js.Value{}, err
				}
				if is(code, "ERR_INVALID_PACKAGE_TARGET") {
					continue
				}
				return js.Value{}, r.Throw(e)
			}
			switch {
			case res.IsUndefined():
			case res.IsNull():
				last = t.m.null
			default:
				return res, nil
			}
		}
		if last.IsNullish() {
			return last, nil
		}
		return js.Value{}, r.Throw(last)
	case target.TypeOf() == "object" && !target.IsNull():
		t.f.at(fn, 521, 18)
		keys, err := t.ownNamesOf(target)
		if err != nil {
			return js.Value{}, err
		}
		for _, key := range keys {
			index, err := t.isArrayIndex(key)
			if err != nil {
				return js.Value{}, err
			}
			if index {
				t.f.at(fn, 526, 11)
				p, err := t.toPath(pjURL)
				if err != nil {
					return js.Value{}, err
				}
				t.f.at(fn, 525, 15)
				return js.Value{}, t.throwError("ERR_INVALID_PACKAGE_CONFIG", p, base,
					t.m.str(`"exports" cannot contain numeric property keys.`))
			}
		}
		for _, key := range keys {
			if key != "default" {
				t.f.at(fn, 532, 43)
				has, err := t.invoke(conditions, "has", "conditions.has", t.m.str(key))
				if err != nil {
					return js.Value{}, err
				}
				if !has.ToBoolean() {
					continue
				}
			}
			t.f.at(fn, 533, 41)
			conditional, err := goutil.Get(r, target, t.m.str(key))
			if err != nil {
				return js.Value{}, err
			}
			res, err := again(534, 31, conditional)
			if err != nil {
				return js.Value{}, err
			}
			if !res.IsUndefined() {
				return res, nil
			}
		}
		return js.Value{}, nil
	case target.IsNull():
		return t.m.null, nil
	}
	return js.Value{}, t.throwInvalidTarget(fn, 545, 9, packageSubpath, target, pjURL, internal, base)
}

// isSugar is node's isConditionalExportsMainSugar(exports, packageJSONUrl, base): whether exports is
// the main's target alone, not a map of subpaths.
func (t *esmResolve) isSugar(exports, pjURL, base js.Value) (bool, error) {
	const fn = "isConditionalExportsMainSugar"
	if exports.IsString() {
		return true, nil
	}
	t.f.at(fn, 556, 38)
	if exports.IsArray() {
		return true, nil
	}
	if exports.TypeOf() != "object" || exports.IsNull() {
		return false, nil
	}
	t.f.at(fn, 559, 16)
	keys, err := t.ownNamesOf(exports)
	if err != nil {
		return false, err
	}
	sugar := false
	for i, key := range keys {
		cur := key == "" || key[0] != '.'
		if i == 0 {
			sugar = cur
		} else if sugar != cur {
			t.f.at(fn, 569, 9)
			p, err := t.toPath(pjURL)
			if err != nil {
				return false, err
			}
			t.f.at(fn, 568, 13)
			return false, t.throwError("ERR_INVALID_PACKAGE_CONFIG", p, base, t.m.str(`"exports" cannot contain some keys `+
				`starting with '.' and some not. The exports object must either be an object of package subpath keys `+
				`or an object of main entry condition name keys only.`))
		}
	}
	return sugar, nil
}

// patternKeyCompare is node's patternKeyCompare(a, b): which of two keys with a * matches more
// specifically, by the length before and after their *.
func patternKeyCompare(a, b string) int {
	ai, bi := u16Index(a, "*"), u16Index(b, "*")
	baseA, baseB := ai+1, bi+1
	if ai == -1 {
		baseA = wtf8.CountUnits(a)
	}
	if bi == -1 {
		baseB = wtf8.CountUnits(b)
	}
	switch {
	case baseA > baseB:
		return -1
	case baseB > baseA:
		return 1
	case ai == -1:
		return 1
	case bi == -1:
		return -1
	}
	la, lb := wtf8.CountUnits(a), wtf8.CountUnits(b)
	switch {
	case la > lb:
		return -1
	case lb > la:
		return 1
	}
	return 0
}

// matchSites are where an exports or imports pattern match's calls are.
type matchSites struct {
	keys, starts, ends, lengths, endsTrailer, slice, sliceLengths [2]int
	warnSlash, emit                                               [2]int // exports': a match of a subpath ending in "/"
}

var (
	exportsSites = matchSites{keys: [2]int{612, 16}, starts: [2]int{617, 9}, ends: [2]int{625, 11},
		lengths: [2]int{630, 26}, endsTrailer: [2]int{631, 11}, slice: [2]int{635, 28}, sliceLengths: [2]int{637, 26},
		warnSlash: [2]int{625, 11}, emit: [2]int{626, 9}}
	importsSites = matchSites{keys: [2]int{718, 22}, starts: [2]int{723, 15}, lengths: [2]int{727, 22},
		endsTrailer: [2]int{728, 17}, slice: [2]int{732, 34}, sliceLengths: [2]int{733, 42}}
)

// bestMatch is the key of a pattern of obj, an exports or imports map, that name matches most
// specifically, and the part of name its * stands for.
func (t *esmResolve) bestMatch(fn string, s matchSites, obj, name, pjURL, base js.Value) (best, sub string, err error) {
	t.f.at(fn, s.keys[0], s.keys[1])
	keys, err := t.ownNamesOf(obj)
	if err != nil {
		return "", "", err
	}
	for _, key := range keys {
		pi := u16Index(key, "*")
		if pi == -1 {
			continue
		}
		t.f.at(fn, s.starts[0], s.starts[1])
		ok, err := t.startsWith(name, u16Slice(key, 0, pi, false))
		if err != nil {
			return "", "", err
		}
		if !ok {
			continue
		}
		if s.warnSlash[0] != 0 {
			t.f.at(fn, s.warnSlash[0], s.warnSlash[1])
			slash, err := t.endsWith(name, "/")
			if err != nil {
				return "", "", err
			}
			if slash {
				t.f.at(fn, s.emit[0], s.emit[1])
				if err := t.f.in("emitTrailingSlashPatternDeprecation", 72, 15, func() error {
					return t.emitTrailingSlashPatternDeprecation(name, pjURL, base)
				}); err != nil {
					return "", "", err
				}
			}
		}
		trailer := u16Slice(key, pi+1, 0, true)
		t.f.at(fn, s.lengths[0], s.lengths[1])
		n, err := t.length(name)
		if err != nil {
			return "", "", err
		}
		if !(n >= float64(wtf8.CountUnits(key))) {
			continue
		}
		t.f.at(fn, s.endsTrailer[0], s.endsTrailer[1])
		if ok, err = t.endsWith(name, trailer); err != nil {
			return "", "", err
		}
		if !ok || patternKeyCompare(best, key) != 1 || u16LastIndex(key, "*") != pi {
			continue
		}
		best = key
		t.f.at(fn, s.sliceLengths[0], s.sliceLengths[1])
		if n, err = t.length(name); err != nil {
			return "", "", err
		}
		t.f.at(fn, s.slice[0], s.slice[1])
		v, err := t.slice(name, float64(pi), n-float64(wtf8.CountUnits(trailer)), false)
		if err != nil {
			return "", "", err
		}
		sub = v.String()
	}
	return best, sub, nil
}

// packageExports is node's packageExportsResolve(packageJSONUrl, packageSubpath, packageConfig,
// base, conditions): the URL a package's exports give its subpath.
func (t *esmResolve) packageExports(pjURL, packageSubpath, config, base, conditions js.Value) (js.Value, error) {
	const fn = "packageExportsResolve"
	r := t.m.r
	t.f.at(fn, 589, 9)
	exports, err := goutil.Destructure(r, config, "exports", "packageConfig")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 590, 7)
	var sugar bool
	if err := t.f.in("isConditionalExportsMainSugar", 556, 38, func() (err error) {
		sugar, err = t.isSugar(exports, pjURL, base)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if sugar {
		if exports, err = t.m.object(js.Value{}, ".", exports); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 594, 7)
	own, err := t.call(t.hasOwn, exports, packageSubpath)
	if err != nil {
		return js.Value{}, err
	}
	if own.ToBoolean() {
		t.f.at(fn, 595, 8)
		star, err := t.includes(packageSubpath, "*")
		if err != nil {
			return js.Value{}, err
		}
		slash := false
		if !star {
			t.f.at(fn, 596, 8)
			if slash, err = t.endsWith(packageSubpath, "/"); err != nil {
				return js.Value{}, err
			}
		}
		if !star && !slash {
			t.f.at(fn, 597, 27)
			target, err := goutil.Get(r, exports, packageSubpath)
			if err != nil {
				return js.Value{}, err
			}
			t.f.at(fn, 598, 27)
			res, err := t.value("resolvePackageTarget", 483, 7, func() (js.Value, error) {
				return t.resolveTarget(pjURL, target, "", packageSubpath, base, false, false, false, conditions)
			})
			if err != nil {
				return js.Value{}, err
			}
			if res.IsNullish() {
				return js.Value{}, t.throwExportsNotFound(fn, 604, 13, packageSubpath, pjURL, base)
			}
			return res, nil
		}
	}
	best, sub, err := t.bestMatch(fn, exportsSites, exports, packageSubpath, pjURL, base)
	if err != nil {
		return js.Value{}, err
	}
	if best != "" {
		t.f.at(fn, 643, 27)
		target, err := goutil.Get(r, exports, t.m.str(best))
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 652, 7)
		pathMap, err := t.endsWith(packageSubpath, "/")
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 644, 27)
		res, err := t.value("resolvePackageTarget", 483, 7, func() (js.Value, error) {
			return t.resolveTarget(pjURL, target, sub, t.m.str(best), base, true, false, pathMap, conditions)
		})
		if err != nil {
			return js.Value{}, err
		}
		if res.IsNullish() {
			return js.Value{}, t.throwExportsNotFound(fn, 656, 13, packageSubpath, pjURL, base)
		}
		return res, nil
	}
	return js.Value{}, t.throwExportsNotFound(fn, 661, 9, packageSubpath, pjURL, base)
}

// packageImports is node's packageImportsResolve(name, base, conditions): the URL the imports of
// base's package give a #name.
func (t *esmResolve) packageImports(name, base, conditions js.Value) (js.Value, error) {
	const fn = "packageImportsResolve"
	bad := is(name, "#")
	var err error
	if !bad {
		t.f.at(fn, 695, 23)
		if bad, err = t.startsWith(name, "#/"); err != nil {
			return js.Value{}, err
		}
	}
	if !bad {
		t.f.at(fn, 696, 7)
		if bad, err = t.endsWith(name, "/"); err != nil {
			return js.Value{}, err
		}
	}
	if bad {
		t.f.at(fn, 698, 58)
		basePath, err := t.toPath(base)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 698, 11)
		return js.Value{}, t.throwError("ERR_INVALID_MODULE_SPECIFIER", name,
			t.m.str("is not a valid internal imports specifier name"), basePath)
	}
	var pjURL js.Value
	t.f.at(fn, 701, 43)
	config, err := t.invoke(t.pjsonReader, "getPackageScopeConfig", "packageJsonReader.getPackageScopeConfig", base)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 702, 21)
	exists, err := t.get(config, "exists")
	if err != nil {
		return js.Value{}, err
	}
	if exists.ToBoolean() {
		if res, err := t.fromImports(config, name, base, conditions, &pjURL); err != nil || !res.IsNullish() {
			return res, err
		}
	}
	t.f.at(fn, 751, 9)
	return js.Value{}, t.throwFrom("importNotDefined", 302, 48, func() (js.Value, error) {
		return t.importNotDefined(name, pjURL, base)
	})
}

// fromImports is packageImportsResolve's look in the imports of an existing package config, the
// package.json's URL set in pjURL: the URL they give name, or nullish for none.
func (t *esmResolve) fromImports(config, name, base, conditions js.Value, pjURL *js.Value) (js.Value, error) {
	const fn = "packageImportsResolve"
	r := t.m.r
	t.f.at(fn, 703, 50)
	pjsonPath, err := t.get(config, "pjsonPath")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 703, 22)
	if *pjURL, err = t.call(t.pathToFileURL, pjsonPath); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 704, 35)
	imports, err := t.get(config, "imports")
	if err != nil || !imports.ToBoolean() {
		return js.Value{}, err
	}
	t.f.at(fn, 706, 11)
	own, err := t.call(t.hasOwn, imports, name)
	if err != nil {
		return js.Value{}, err
	}
	direct := own.ToBoolean()
	if direct {
		t.f.at(fn, 707, 12)
		star, err := t.includes(name, "*")
		if err != nil {
			return js.Value{}, err
		}
		direct = !star
	}
	if direct {
		t.f.at(fn, 709, 34)
		target, err := goutil.Get(r, imports, name)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 708, 31)
		return t.value("resolvePackageTarget", 483, 7, func() (js.Value, error) {
			return t.resolveTarget(*pjURL, target, "", name, base, false, true, false, conditions)
		})
	}
	best, sub, err := t.bestMatch(fn, importsSites, imports, name, *pjURL, base)
	if err != nil || best == "" {
		return js.Value{}, err
	}
	t.f.at(fn, 739, 33)
	target, err := goutil.Get(r, imports, t.m.str(best))
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 740, 33)
	return t.value("resolvePackageTarget", 483, 7, func() (js.Value, error) {
		return t.resolveTarget(*pjURL, target, sub, t.m.str(best), base, true, true, false, conditions)
	})
}

// packageResolve is node's packageResolve(specifier, base, conditions): a builtin's node: URL, or the
// file the package specifier names in node_modules, through its exports or its main.
func (t *esmResolve) packageResolve(specifier, base, conditions js.Value) (js.Value, error) {
	const fn = "packageResolve"
	r := t.m.r
	t.f.at(fn, 764, 21)
	builtinID, err := t.invoke(t.builtinModule, "canBeRequiredWithoutScheme", "BuiltinModule.canBeRequiredWithoutScheme",
		specifier)
	if err != nil {
		return js.Value{}, err
	}
	if builtinID.ToBoolean() {
		u, err := goutil.Add(r, t.m.str("node:"), specifier)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 765, 12)
		return t.newURL(u)
	}
	t.f.at(fn, 768, 81)
	res, err := t.invoke(t.pjsonReader, "getPackageJSONURL", "packageJsonReader.getPackageJSONURL", specifier, base)
	if err != nil {
		return js.Value{}, err
	}
	var parts [3]js.Value
	for i, d := range []struct {
		key string
		col int
	}{{"packageJSONUrl", 11}, {"packageJSONPath", 27}, {"packageSubpath", 44}} {
		t.f.at(fn, 768, d.col)
		if parts[i], err = goutil.Destructure(r, res, d.key, "packageJsonReader.getPackageJSONURL(...)"); err != nil {
			return js.Value{}, err
		}
	}
	pjURL, pjsonPath, subpath := parts[0], parts[1], parts[2]
	options, err := t.m.object(t.m.null, "specifier", specifier, "base", base, "isESM", true)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 770, 43)
	config, err := t.invoke(t.pjsonReader, "read", "packageJsonReader.read", pjsonPath, options)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 773, 21)
	exports, err := t.get(config, "exports")
	if err != nil {
		return js.Value{}, err
	}
	if !exports.IsNullish() {
		t.f.at(fn, 774, 12)
		return t.value("packageExportsResolve", 589, 9, func() (js.Value, error) {
			return t.packageExports(pjURL, subpath, config, base, conditions)
		})
	}
	if is(subpath, ".") {
		t.f.at(fn, 778, 12)
		return t.value("legacyMainResolve", 199, 10, func() (js.Value, error) {
			return t.legacyMain(pjURL, config, base)
		})
	}
	t.f.at(fn, 785, 10)
	return t.newURL(subpath, pjURL)
}

// unsupported throws ERR_UNSUPPORTED_RESOLVE_REQUEST(specifier, base), cause its cause, made at
// line:col of moduleResolve and its cause set on the next line.
func (t *esmResolve) unsupported(line, col int, specifier, base, cause js.Value) error {
	const fn = "moduleResolve"
	t.f.at(fn, line, col)
	e, err := t.newError("ERR_UNSUPPORTED_RESOLVE_REQUEST", specifier, base)
	if err != nil {
		return err
	}
	t.f.at(fn, line+1, col-14)
	if _, err := t.call(t.setOwnProperty, e, t.m.str("cause"), cause); err != nil {
		return err
	}
	return t.m.r.Throw(e)
}

// moduleResolve is node's moduleResolve(specifier, base, conditions, preserveSymlinks): the URL
// specifier names from base, a file's finalized.
func (t *esmResolve) moduleResolve(specifier, base, conditions js.Value, preserve bool) (js.Value, error) {
	const fn = "moduleResolve"
	var protocol js.Value
	var err error
	if base.IsString() {
		b := base.String()
		protocol = t.m.str(u16Slice(b, 0, u16Index(b, ":")+1, false))
	} else {
		t.f.at(fn, 830, 10)
		if protocol, err = t.get(base, "protocol"); err != nil {
			return js.Value{}, err
		}
	}
	isData := is(protocol, "data:")
	t.f.at(fn, 835, 7)
	rel, err := t.isRelativeOrAbsolute(specifier)
	if err != nil {
		return js.Value{}, err
	}
	var resolved js.Value
	switch {
	case rel:
		t.f.at(fn, 837, 18)
		if resolved, err = t.newURL(specifier, base); err != nil {
			cause, ok := goutil.Thrown(err)
			if !ok {
				return js.Value{}, err
			}
			return js.Value{}, t.unsupported(839, 21, specifier, base, cause)
		}
	default:
		hash := false
		if is(protocol, "file:") {
			c, err := t.at(fn, 843, 47, specifier, 0)
			if err != nil {
				return js.Value{}, err
			}
			hash = is(c, "#")
		}
		if hash {
			t.f.at(fn, 844, 16)
			if resolved, err = t.value("packageImportsResolve", 695, 23, func() (js.Value, error) {
				return t.packageImports(specifier, base, conditions)
			}); err != nil {
				return js.Value{}, err
			}
			break
		}
		t.f.at(fn, 847, 18)
		if resolved, err = t.newURL(specifier); err == nil {
			break
		}
		cause, ok := goutil.Thrown(err)
		if !ok {
			return js.Value{}, err
		}
		if isData {
			t.f.at(fn, 849, 36)
			builtinID, err := t.invoke(t.builtinModule, "canBeRequiredWithoutScheme",
				"BuiltinModule.canBeRequiredWithoutScheme", specifier)
			if err != nil {
				return js.Value{}, err
			}
			if !builtinID.ToBoolean() {
				return js.Value{}, t.unsupported(850, 23, specifier, base, cause)
			}
		}
		t.f.at(fn, 854, 18)
		if resolved, err = t.value("packageResolve", 764, 21, func() (js.Value, error) {
			return t.packageResolve(specifier, base, conditions)
		}); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 857, 16)
	p, err := t.get(resolved, "protocol")
	if err != nil {
		return js.Value{}, err
	}
	if !is(p, "file:") {
		return resolved, nil
	}
	t.f.at(fn, 860, 10)
	return t.value("finalizeResolution", 229, 53, func() (js.Value, error) {
		return t.finalize(resolved, base, preserve)
	})
}

// resolveAsCommonJS is node's resolveAsCommonJS(specifier, parentURL): what require would load
// for specifier from parentURL, as an import would spell it, or false.
func (t *esmResolve) resolveAsCommonJS(specifier, parentURL js.Value) (js.Value, error) {
	out, err := t.commonJSFound(specifier, parentURL)
	if err == nil {
		return out, nil
	}
	if _, ok := goutil.Thrown(err); ok {
		return t.m.r.Bool(false), nil
	}
	return js.Value{}, err
}

func (t *esmResolve) commonJSFound(specifier, parentURL js.Value) (js.Value, error) {
	const fn = "resolveAsCommonJS"
	r := t.m.r
	t.f.at(fn, 871, 20)
	parent, err := t.toPath(parentURL)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 872, 23)
	tmp, err := r.Construct(t.cjsModule, js.Value{}, parent, t.m.null)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 873, 33)
	paths, err := t.invoke(t.cjsModule, "_nodeModulePaths", "CJSModule._nodeModulePaths", parent)
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 873, 15)
	if err := goutil.Set(r, tmp, t.m.str("paths"), paths); err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 875, 27)
	found, err := t.invoke(t.cjsModule, "_resolveFilename", "CJSModule._resolveFilename", specifier, tmp, r.Bool(false))
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 879, 9)
	rel, err := t.isRelativeSpecifier(specifier)
	if err != nil {
		return js.Value{}, err
	}
	if rel {
		t.f.at(fn, 880, 24)
		u, err := t.call(t.pathToFileURL, found)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 880, 45)
		foundURL, err := t.get(u, "pathname")
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 882, 59)
		slash, err := t.lastIndexOf(parentURL, "/")
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 882, 9)
		dir, err := t.slice(parentURL, float64(len("file://")), float64(slash), false)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 881, 15)
		if found, err = t.call(t.relativePosix, dir, foundURL); err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 889, 12)
		up, err := t.startsWith(found, "../")
		if err != nil {
			return js.Value{}, err
		}
		if !up {
			s, err := text(found)
			if err != nil {
				return js.Value{}, err
			}
			found = t.m.str("./" + s)
		}
		return found, nil
	}
	t.f.at(fn, 892, 16)
	bare, err := t.isBareSpecifier(specifier)
	if err != nil || !bare {
		return found, err
	}
	t.f.at(fn, 895, 17)
	i, err := t.indexOf(specifier, "/")
	if err != nil {
		return js.Value{}, err
	}
	pkg := specifier
	if i != -1 {
		t.f.at(fn, 896, 42)
		if pkg, err = t.slice(specifier, 0, float64(i), false); err != nil {
			return js.Value{}, err
		}
	}
	ps, err := text(pkg)
	if err != nil {
		return js.Value{}, err
	}
	needle := t.sep + "node_modules" + t.sep + ps + t.sep
	t.f.at(fn, 898, 21)
	index, err := t.lastIndexOf(found, needle)
	if err != nil {
		return js.Value{}, err
	}
	if index == -1 {
		t.f.at(fn, 909, 20)
		u, err := t.call(t.pathToFileURL, found)
		if err != nil {
			return js.Value{}, err
		}
		s, err := text(u)
		return t.m.str(s), err
	}
	t.f.at(fn, 902, 34)
	rest, err := t.slice(found, float64(index+wtf8.CountUnits(needle)), 0, true)
	if err != nil {
		return js.Value{}, err
	}
	parts := strings.Split(rest.String(), t.sep)
	t.f.at(fn, 901, 11)
	for i, p := range parts {
		enc, err := t.call(t.encodeURIComponent, t.m.str(p), r.Number(float64(i)))
		if err != nil {
			return js.Value{}, err
		}
		parts[i] = enc.String()
	}
	head, err := goutil.Add(r, pkg, t.m.str("/"))
	if err != nil {
		return js.Value{}, err
	}
	return goutil.Add(r, head, t.m.str(strings.Join(parts, "/")))
}

// throwIfInvalidParentURL is node's throwIfInvalidParentURL(parentURL): a parent URL given must be
// a string or a URL.
func (t *esmResolve) throwIfInvalidParentURL(parentURL js.Value) error {
	const fn = "throwIfInvalidParentURL"
	if parentURL.IsUndefined() || parentURL.IsString() {
		return nil
	}
	t.f.at(fn, 926, 41)
	ok, err := t.call(t.isURL, parentURL)
	if err != nil || ok.ToBoolean() {
		return err
	}
	t.f.at(fn, 927, 11)
	return nerrors.ArgType(t.m.r, "parentURL", []string{"string", "URL"}, parentURL)
}

// defaultResolve is node's defaultResolve(specifier, context = {}): { url, format } of what
// specifier names from context's parentURL, under its conditions.
func (t *esmResolve) defaultResolve(specifier, context js.Value) (js.Value, error) {
	const fn = "defaultResolve"
	r := t.m.r
	var err error
	if context.IsUndefined() {
		if context, err = r.NewObject(); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 940, 9)
	parentURL, err := goutil.Destructure(r, context, "parentURL", "context")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 940, 20)
	conditions, err := goutil.Destructure(r, context, "conditions", "context")
	if err != nil {
		return js.Value{}, err
	}
	t.f.at(fn, 941, 3)
	if err := t.f.in("throwIfInvalidParentURL", 926, 41, func() error {
		return t.throwIfInvalidParentURL(parentURL)
	}); err != nil {
		return js.Value{}, err
	}
	var parsedParent js.Value
	if parentURL.ToBoolean() {
		t.f.at(fn, 945, 23)
		if parsedParent, err = t.call(t.urlParse, parentURL); err != nil {
			return js.Value{}, err
		}
	}
	t.f.at(fn, 949, 7)
	rel, err := t.isRelativeOrAbsolute(specifier)
	if err != nil {
		return js.Value{}, err
	}
	var parsed js.Value
	if rel {
		t.f.at(fn, 950, 14)
		parsed, err = t.call(t.urlParse, specifier, parsedParent)
	} else {
		t.f.at(fn, 952, 14)
		parsed, err = t.call(t.urlParse, specifier)
	}
	if err != nil {
		return js.Value{}, err
	}
	var protocol js.Value
	if !parsed.IsNullish() {
		t.f.at(fn, 957, 23)
		if protocol, err = t.get(parsed, "protocol"); err != nil {
			return js.Value{}, err
		}
		if is(protocol, "data:") {
			t.f.at(fn, 960, 45)
			href, err := t.get(parsed, "href")
			if err != nil {
				return js.Value{}, err
			}
			return t.m.object(t.m.null, "url", href)
		}
	}
	if protocol.IsNullish() && !parsed.IsNullish() {
		t.f.at(fn, 964, 24)
		if protocol, err = t.get(parsed, "protocol"); err != nil {
			return js.Value{}, err
		}
	}
	if is(protocol, "node:") {
		return t.m.object(t.m.null, "url", specifier)
	}
	isMain := parentURL.IsUndefined()
	if isMain {
		t.f.at(fn, 970, 17)
		cwd, err := t.call(t.getCWDURL)
		if err != nil {
			return js.Value{}, err
		}
		t.f.at(fn, 970, 29)
		if parentURL, err = t.get(cwd, "href"); err != nil {
			return js.Value{}, err
		}
		if t.inputType {
			t.f.at(fn, 978, 32)
			return js.Value{}, t.throwError("ERR_INPUT_TYPE_NOT_ALLOWED")
		}
	}
	t.f.at(fn, 981, 16)
	if conditions, err = t.call(t.getConditionsSet, conditions); err != nil {
		return js.Value{}, err
	}
	preserve := t.preserveSymlinks
	if isMain {
		preserve = t.preserveSymlinksMain
	}
	t.f.at(fn, 984, 11)
	url, err := t.value("moduleResolve", 829, 35, func() (js.Value, error) {
		return t.moduleResolve(specifier, parentURL, conditions, preserve)
	})
	if err != nil {
		e, ok := goutil.Thrown(err)
		if !ok {
			return js.Value{}, err
		}
		if err := t.hint(e, specifier, parentURL); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	}
	t.f.at(fn, 1007, 14)
	href, err := t.get(url, "href")
	if err != nil {
		return js.Value{}, err
	}
	if t.getFormat.IsUndefined() {
		getFormat, err := builtin.Require(r, "internal/modules/esm/get_format")
		if err != nil {
			return js.Value{}, err
		}
		g, err := getFormat.Get("defaultGetFormatWithoutErrors")
		if err != nil {
			return js.Value{}, err
		}
		t.getFormat = g.Keep()
	}
	t.f.at(fn, 1008, 13)
	format, err := t.call(t.getFormat, url, context)
	if err != nil {
		return js.Value{}, err
	}
	return t.m.object(t.m.null, "url", href, "format", format)
}

// hint is defaultResolve's catch: a module not found or a directory gets the hint of what require
// would have loaded.
func (t *esmResolve) hint(e, specifier, parentURL js.Value) error {
	const fn = "defaultResolve"
	r := t.m.r
	t.f.at(fn, 993, 15)
	code, err := goutil.Get(r, e, t.m.str("code"))
	if err != nil {
		return err
	}
	if !is(code, "ERR_MODULE_NOT_FOUND") {
		t.f.at(fn, 994, 15)
		if code, err = goutil.Get(r, e, t.m.str("code")); err != nil || !is(code, "ERR_UNSUPPORTED_DIR_IMPORT") {
			return err
		}
	}
	t.f.at(fn, 995, 11)
	file, err := t.startsWith(specifier, "file://")
	if err != nil {
		return err
	}
	if file {
		t.f.at(fn, 996, 21)
		if specifier, err = t.toPath(specifier); err != nil {
			return err
		}
	}
	t.f.at(fn, 998, 7)
	return t.f.in("decorateErrorWithCommonJSHints", 1019, 17, func() error {
		return t.decorate(e, specifier, parentURL)
	})
}

// decorate is node's decorateErrorWithCommonJSHints(error, specifier, parentURL): the error's
// message and stack given the hint of what require would load, when that differs.
func (t *esmResolve) decorate(e, specifier, parentURL js.Value) error {
	const fn = "decorateErrorWithCommonJSHints"
	r := t.m.r
	t.f.at(fn, 1019, 17)
	found, err := t.value("resolveAsCommonJS", 871, 20, func() (js.Value, error) {
		return t.resolveAsCommonJS(specifier, parentURL)
	})
	if err != nil || !found.ToBoolean() || found.StrictEquals(specifier) {
		return err
	}
	t.f.at(fn, 1022, 57)
	stack, err := t.get(e, "stack")
	if err != nil {
		return err
	}
	t.f.at(fn, 1022, 28)
	eol, err := t.indexOf(stack, "\n")
	if err != nil {
		return err
	}
	t.f.at(fn, 1023, 44)
	quoted, err := t.call(t.jsonStringify, found)
	if err != nil {
		return err
	}
	q, err := text(quoted)
	if err != nil {
		return err
	}
	hint := "Did you mean to import " + q + "?"
	var halves [2]string
	for i, at := range []struct {
		line       int
		start, end float64
		noEnd      bool
	}{{1025, 0, float64(eol), false}, {1027, float64(eol), 0, true}} {
		t.f.at(fn, at.line, 34)
		s, err := t.get(e, "stack")
		if err != nil {
			return err
		}
		t.f.at(fn, at.line, 7)
		v, err := t.slice(s, at.start, at.end, at.noEnd)
		if err != nil {
			return err
		}
		halves[i] = v.String()
	}
	t.f.at(fn, 1024, 11)
	if err := goutil.Set(r, e, t.m.str("stack"), t.m.str(halves[0]+"\n"+hint+halves[1])); err != nil {
		return err
	}
	t.f.at(fn, 1028, 11)
	msg, err := t.get(e, "message")
	if err != nil {
		return err
	}
	full, err := goutil.Add(r, msg, t.m.str("\n"+hint))
	if err != nil {
		return err
	}
	return goutil.Set(r, e, t.m.str("message"), full)
}
