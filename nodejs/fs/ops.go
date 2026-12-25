package fs

import (
	"errors"
	"io"
	iofs "io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

var isWindows = runtime.GOOS == "windows"

// The mode bits Node's Stats tests against (the same numbers on every platform Node supports).
const (
	sIFMT   = 0o170000
	sIFREG  = 0o100000
	sIFDIR  = 0o040000
	sIFCHR  = 0o020000
	sIFBLK  = 0o060000
	sIFIFO  = 0o010000
	sIFLNK  = 0o120000
	sIFSOCK = 0o140000
)

// libuv's dirent types, which Dirent tests against.
const (
	direntUnknown = iota
	direntFile
	direntDir
	direntLink
	direntFIFO
	direntSocket
	direntChar
	direntBlock
)

const copyfileExcl = 1

// fsConstant is one of node's fs constants.
type fsConstant struct {
	name  string
	value int
}

// constants is fs.constants, in src/node_constants.cc's order. The open flags are the C library's,
// which hostFlags turns into the os package's for the host's OpenFile.
func constants() []fsConstant {
	c := []fsConstant{{"UV_FS_SYMLINK_DIR", 1}, {"UV_FS_SYMLINK_JUNCTION", 2},
		{"O_RDONLY", os.O_RDONLY}, {"O_WRONLY", os.O_WRONLY}, {"O_RDWR", os.O_RDWR},
		{"UV_DIRENT_UNKNOWN", direntUnknown}, {"UV_DIRENT_FILE", direntFile}, {"UV_DIRENT_DIR", direntDir},
		{"UV_DIRENT_LINK", direntLink}, {"UV_DIRENT_FIFO", direntFIFO}, {"UV_DIRENT_SOCKET", direntSocket},
		{"UV_DIRENT_CHAR", direntChar}, {"UV_DIRENT_BLOCK", direntBlock},
		{"EXTENSIONLESS_FORMAT_JAVASCRIPT", 0}, {"EXTENSIONLESS_FORMAT_WASM", 1},
		{"S_IFMT", sIFMT}, {"S_IFREG", sIFREG}, {"S_IFDIR", sIFDIR}, {"S_IFCHR", sIFCHR}}
	if !isWindows {
		c = append(c, fsConstant{"S_IFBLK", sIFBLK})
	}
	c = append(c, fsConstant{"S_IFIFO", sIFIFO}, fsConstant{"S_IFLNK", sIFLNK})
	if !isWindows {
		c = append(c, fsConstant{"S_IFSOCK", sIFSOCK})
	}
	c = append(c, fsConstant{"O_CREAT", oCreat}, fsConstant{"O_EXCL", oExcl}, fsConstant{"UV_FS_O_FILEMAP", uvFSOFilemap})
	c = append(c, openFlags...)
	if isWindows {
		c = append(c, fsConstant{"S_IRUSR", 0o400}, fsConstant{"S_IWUSR", 0o200})
	} else {
		c = append(c, fsConstant{"S_IRWXU", 0o700}, fsConstant{"S_IRUSR", 0o400}, fsConstant{"S_IWUSR", 0o200},
			fsConstant{"S_IXUSR", 0o100}, fsConstant{"S_IRWXG", 0o70}, fsConstant{"S_IRGRP", 0o40},
			fsConstant{"S_IWGRP", 0o20}, fsConstant{"S_IXGRP", 0o10}, fsConstant{"S_IRWXO", 0o7},
			fsConstant{"S_IROTH", 0o4}, fsConstant{"S_IWOTH", 0o2}, fsConstant{"S_IXOTH", 0o1})
	}
	return append(c, fsConstant{"F_OK", 0}, fsConstant{"R_OK", 4}, fsConstant{"W_OK", 2}, fsConstant{"X_OK", 1},
		fsConstant{"UV_FS_COPYFILE_EXCL", copyfileExcl}, fsConstant{"COPYFILE_EXCL", copyfileExcl},
		fsConstant{"UV_FS_COPYFILE_FICLONE", 2}, fsConstant{"COPYFILE_FICLONE", 2},
		fsConstant{"UV_FS_COPYFILE_FICLONE_FORCE", 4}, fsConstant{"COPYFILE_FICLONE_FORCE", 4})
}

func constantsObject(r *js.Runtime) (js.Value, error) {
	o, err := builtin.ConstantsObject(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range constants() {
		if err := builtin.DefineConstant(r, o, c.name, c.value); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// statVals is a stat as node's binding fills its stats arrays (FillStatsArray): uv_stat_t's fields,
// then each time's seconds and nanoseconds. Kept exact: Stats read them as a Float64Array holds
// them, BigIntStats as the int64s of a BigInt64Array.
type statVals [statLen]int64

// num is field i as a Float64Array holds it: uv_stat_t's own fields unsigned, the times signed.
func (s statVals) num(i int) float64 {
	if i < 10 {
		return float64(uint64(s[i]))
	}
	return float64(s[i])
}

// genericStat fills statFields' layout from an os.FileInfo alone.
func genericStat(fi os.FileInfo) statVals {
	m := fi.Mode()
	mode := uint32(m.Perm())
	switch {
	case m&os.ModeSymlink != 0:
		mode |= sIFLNK
	case m.IsDir():
		mode |= sIFDIR
	case m&os.ModeNamedPipe != 0:
		mode |= sIFIFO
	case m&os.ModeSocket != 0:
		mode |= sIFSOCK
	case m&os.ModeCharDevice != 0:
		mode |= sIFCHR
	case m&os.ModeDevice != 0:
		mode |= sIFBLK
	default:
		mode |= sIFREG
	}
	t := fi.ModTime()
	s, ns := t.Unix(), int64(t.Nanosecond())
	return statVals{0, int64(mode), 1, 0, 0, 0, 4096, 0, fi.Size(), (fi.Size() + 511) / 512,
		s, ns, s, ns, s, ns, s, ns}
}

// fileMode converts a Node mode number (permission bits plus setuid, setgid, sticky) to Go's.
func fileMode(m int64) os.FileMode {
	mode := os.FileMode(m & 0o777)
	if m&0o4000 != 0 {
		mode |= os.ModeSetuid
	}
	if m&0o2000 != 0 {
		mode |= os.ModeSetgid
	}
	if m&0o1000 != 0 {
		mode |= os.ModeSticky
	}
	return mode
}

func direntType(m iofs.FileMode) int {
	switch {
	case m&os.ModeSymlink != 0:
		return direntLink
	case m.IsDir():
		return direntDir
	case m&os.ModeNamedPipe != 0:
		return direntFIFO
	case m&os.ModeSocket != 0:
		return direntSocket
	case m&os.ModeCharDevice != 0:
		return direntChar
	case m&os.ModeDevice != 0:
		return direntBlock
	case m.IsRegular():
		return direntFile
	}
	return direntUnknown
}

// callArgs reads a call's arguments. The API has validated and normalized every one before it reaches
// the binding, so these only convert; a conversion that throws is kept in err, which the caller
// checks once the operation has its arguments.
type callArgs struct {
	js.FunctionCall
	err   error
	trace func(call error) // runRaw's, for an op of callsEach
}

// sys is node's PrintSyncTrace as it makes its call syscall, for an op making several of node's
// calls; c is nil for one that is not the binding's call.
func (c *callArgs) sys(syscall string) {
	if c.tracing() {
		c.trace(syncCall(syscall))
	}
}

// tracing is whether c's calls are traced.
func (c *callArgs) tracing() bool { return c != nil && c.trace != nil }

// How many of node's synchronous calls of the binding (SyncCall's, which --trace-sync-io traces) an
// op makes: one, the default; none; or each it makes, as it makes it (callArgs.sys).
const (
	callsOnce = iota
	callsNone
	callsEach
)

var opCalls = map[string]int{
	"exists": callsNone, "readFile": callsEach, "writeFile": callsEach, "readdir": callsEach, "rm": callsEach,
	"rmdir": callsEach, "realpath": callsEach,
}

// errSyncCall is what a syncCall failed with.
var errSyncCall = errors.New("synchronous call")

// syncCall is node's call syscall, a trace is made for, as the failure of that call would name it
// for the frames it is made in.
func syncCall(syscall string) error { return wrap(errSyncCall, syscall, "") }

// isSyncCall is whether err is a syncCall, or a sized read's.
func isSyncCall(err error) bool {
	if s, ok := err.(sizedReadError); ok {
		err = s.error
	}
	e, ok := err.(*fsError)
	return ok && e.err == errSyncCall
}

func (c *callArgs) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

func (c *callArgs) str(i int) string { return c.Argument(i).String() }

func (c *callArgs) num(i int) int64 {
	n, err := c.Argument(i).ToInteger()
	c.fail(err)
	return n
}

// offset is node's GetOffset: a safe integer, else -1 (the current position).
func (c *callArgs) offset(i int) int64 {
	f, err := c.Argument(i).ToNumber()
	c.fail(err)
	if f != math.Trunc(f) || math.Abs(f) > 1<<53-1 {
		return -1
	}
	return int64(f)
}

func (c *callArgs) flt(i int) float64 {
	f, err := c.Argument(i).ToNumber()
	c.fail(err)
	return f
}

func (c *callArgs) boolean(i int) bool { return c.Argument(i).ToBoolean() }

// data returns the bytes of a Buffer argument: aliased for a sync call, copied for an async one,
// whose worker must not read the JS heap.
func (c *callArgs) data(b *binding, i int, async bool) []byte {
	p, _ := b.r.Bytes(c.Argument(i))
	if async {
		p = append([]byte(nil), p...)
	}
	return p
}

// pathOrFd is readFile / writeFile's first argument: a number is an fd, anything else a path.
type pathOrFd struct {
	path string
	fd   int
	isFd bool
}

func (c *callArgs) pathOrFd(i int) pathOrFd {
	if a := c.Argument(i); a.IsNumber() {
		return pathOrFd{fd: int(c.num(i)), isFd: true}
	}
	return pathOrFd{path: c.str(i)}
}

// readResult finishes an async read on the JS goroutine: it copies what the worker read into the
// caller's buffer.
type readResult struct {
	buf  js.Value
	off  int
	data []byte
}

func (rr readResult) toJS(r *js.Runtime) (js.Value, error) {
	if p, ok := r.Bytes(rr.buf); ok && rr.off <= len(p) {
		copy(p[rr.off:], rr.data)
	}
	return r.ToValue(len(rr.data))
}

// readvResult finishes a readv on the JS goroutine: what was read fills the views in turn.
type readvResult struct {
	views []js.Value
	data  []byte
}

func (rr readvResult) toJS(r *js.Runtime) (js.Value, error) {
	rest := rr.data
	for _, v := range rr.views {
		if len(rest) == 0 {
			break
		}
		if p, ok := r.Bytes(v); ok {
			rest = rest[copy(p, rest):]
		}
	}
	return r.ToValue(len(rr.data))
}

// viewsOf is an array of ArrayBufferViews' elements and their total length; kept for an async
// call, whose result fills them later.
func viewsOf(r *js.Runtime, arr js.Value, keep bool) ([]js.Value, int) {
	n, _ := arr.Length()
	views := make([]js.Value, 0, n)
	total := 0
	for i := int64(0); i < n; i++ {
		v, _ := arr.GetIndex(i)
		p, _ := r.Bytes(v)
		total += len(p)
		if keep {
			v = v.Keep()
		}
		views = append(views, v)
	}
	return views, total
}

// dirents is readdir's withFileTypes result: [name, type, parentPath] triples.
type dirents [][3]any

func (d dirents) toJS(r *js.Runtime) (js.Value, error) {
	items := make([]js.Value, len(d))
	for i, e := range d {
		var err error
		if items[i], err = r.ToValue([]any{e[0], e[1], e[2]}); err != nil {
			return js.Value{}, err
		}
	}
	return r.NewArray(items...)
}

// readAll reads with read until EOF; size is a hint (a regular file's size, else 0).
func readAll(read func([]byte) (int, error), size int64) ([]byte, error) {
	buf := make([]byte, 0, size+512)
	for {
		n, err := read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err == io.EOF {
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}
	}
}

// mkdirp is node's MKDirpSync, or with async its MKDirpAsync (builtin.MKDirp), of path.
func (b *binding) mkdirp(path string, mode os.FileMode, async bool) (first, at string, err error) {
	return builtin.MKDirp(b.st, path, mode, async, func(err error) string {
		code, _ := uvCode(err)
		return code
	})
}

// The host's file system calls on a path resolved against the working directory.

func (b *binding) mkdir(path string, mode os.FileMode) error {
	p, err := b.st.Abs(path)
	if err != nil {
		return err
	}
	return b.st.Host.FS.Mkdir(p, mode)
}

func (b *binding) stat(path string) (os.FileInfo, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	return b.st.Host.FS.Stat(p)
}

func (b *binding) openFile(path string, flags int, perm os.FileMode) (hostos.File, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	return hostos.OpenUV(b.st.Host.FS, p, flags, perm)
}

// symlinker is the host's file system with links; ENOSYS without them.
func (b *binding) symlinker() (hostos.Symlinker, error) {
	s, ok := b.st.Host.FS.(hostos.Symlinker)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return s, nil
}

// realpathEnd is where node's realpath in JS ended: the path, whether at a pipe or socket (LOOP's
// return for one) rather than at the path's end, and the call of that last LOOP: a tick's, or that of
// the lstat callback of a Windows root (rootFirst for the path's own, rootLink for a link's).
type realpathEnd struct {
	path string
	fifo bool
	root int
}

const (
	rootFirst = iota + 1
	rootLink
)

// rootMissing is realpath's failed lstat of a Windows root, the path's own (first) or a link's.
type rootMissing struct {
	error
	first bool
}

func (e rootMissing) Unwrap() error { return e.error }

// realpathCache is the cache realpathSync takes as options[realpathCacheKey]: a path known real
// maps to itself, a link to the path it resolves to. A Map is read and written as V8's Map::Get and
// Map::Set do (node's own cache is a SafeMap, whose get and set are Map's), another object through
// its get and set methods, as node's cache?.get and cache?.set call them.
type realpathCache struct {
	r *js.Runtime
	v js.Value
}

// cacheFailure is a walk stopped by what its cache's get or set threw.
type cacheFailure struct{ err error }

func (e cacheFailure) Error() string { return e.err.Error() }
func (e cacheFailure) Unwrap() error { return e.err }

// get is cache.get(p).
func (c *realpathCache) get(p string) (js.Value, error) {
	k, err := c.r.ToValue(p)
	if err != nil {
		return js.Value{}, err
	}
	if c.v.IsMap() {
		return c.v.MapGet(k)
	}
	return c.call("get", k)
}

// set is cache.set(k, v).
func (c *realpathCache) set(k, v string) error {
	kv, err := c.r.ToValue(k)
	if err != nil {
		return err
	}
	vv, err := c.r.ToValue(v)
	if err != nil {
		return err
	}
	if c.v.IsMap() {
		return c.v.MapSet(kv, vv)
	}
	_, err = c.call("set", kv, vv)
	return err
}

func (c *realpathCache) call(name string, args ...js.Value) (js.Value, error) {
	fn, err := c.v.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return c.r.Call(fn, c.v, args...)
}

// realpathWalk is node's realpathSync and realpath in JS, of absolute path p: each prefix lstat'ed
// (and each Windows root), a link stat'ed and read once (by dev and ino, but on Windows) and the
// path resolved again from its root through the link. A failure is that call's, of that prefix.
// With a cache (realpathSync's), a prefix it maps to itself is real and a link it maps is resolved
// without a call; the walk adds each prefix it finds real, each link it reads, and p's real path.
func (b *binding) realpathWalk(p string, cache *realpathCache, call *callArgs) (realpathEnd, error) {
	win := runtime.GOOS == "windows"
	type linkID struct{ dev, ino int64 }
	seen := map[linkID]string{}
	known := map[string]bool{}
	var end realpathEnd
	var mode int64 // the last link's stat mode, node's statValues
	original := p
	current := splitRoot(p)
	base, pos := current, len(current)
	if win {
		if call.tracing() {
			call.trace(rootMissing{syncCall("lstat"), true})
		}
		if _, err := b.statPath(base, true); err != nil {
			return end, rootMissing{wrap(err, "lstat", base), true}
		}
		known[base] = true
		end.root = rootFirst
	}
	for pos < len(p) {
		previous := current
		if i := nextPart(p, pos); i < 0 {
			current += p[pos:]
			base = previous + p[pos:]
			pos = len(p)
		} else {
			current += p[pos : i+1]
			base = previous + p[pos:i]
			pos = i + 1
		}
		hard := known[base]
		if !hard && cache != nil {
			v, err := cache.get(base)
			if err != nil {
				return end, cacheFailure{err}
			}
			hard = v.EqualsString(base)
		}
		if hard {
			if t := mode & sIFMT; t == sIFIFO || t == sIFSOCK {
				end.fifo = true
				break
			}
			end.root = 0
			continue
		}
		var resolved string
		if cache != nil {
			v, err := cache.get(base)
			if err != nil {
				return end, cacheFailure{err}
			}
			if v.ToBoolean() {
				resolved = v.String()
			}
		}
		if resolved == "" {
			call.sys("lstat")
			st, err := b.statPath(base, true)
			if err != nil {
				return end, wrap(err, "lstat", base)
			}
			if st[1]&sIFMT != sIFLNK {
				known[base] = true
				if cache != nil {
					if err := cache.set(base, base); err != nil {
						return end, cacheFailure{err}
					}
				}
				end.root = 0
				continue
			}
			id := linkID{st[0], st[7]}
			target, ok := seen[id]
			if win || !ok {
				call.sys("stat")
				lst, err := b.statPath(base, false)
				if err != nil {
					return end, wrap(err, "stat", base)
				}
				mode = lst[1]
				call.sys("readlink")
				if target, err = b.readlinkPath(base); err != nil {
					return end, wrap(err, "readlink", base)
				}
			}
			if resolved, err = b.resolveLink(previous, target); err != nil {
				return end, wrap(err, "lstat", base)
			}
			if cache != nil {
				if err := cache.set(base, resolved); err != nil {
					return end, cacheFailure{err}
				}
			}
			if !win {
				seen[id] = target
			}
		}
		p = filepath.Join(resolved, p[pos:])
		current = splitRoot(p)
		base, pos = current, len(current)
		end.root = 0
		if win && !known[base] {
			if call.tracing() {
				call.trace(rootMissing{syncCall("lstat"), false})
			}
			if _, err := b.statPath(base, true); err != nil {
				return end, rootMissing{wrap(err, "lstat", base), false}
			}
			known[base] = true
			end.root = rootLink
		}
	}
	if cache != nil {
		if err := cache.set(original, p); err != nil {
			return end, cacheFailure{err}
		}
	}
	end.path = p
	return end, nil
}

// splitRoot is node's splitRoot: p's root with the separators after it.
func splitRoot(p string) string {
	if runtime.GOOS != "windows" {
		return p[:len(p)-len(strings.TrimLeft(p, "/"))]
	}
	i := 0
	switch {
	case len(p) >= 2 && p[1] == ':' && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z'):
		i = 2
	case len(p) >= 2 && isSep(p[0]) && isSep(p[1]):
		// \\server\share: two separators, a name, a separator and a name
		j := 2
		for j < len(p) && !isSep(p[j]) {
			j++
		}
		if j > 2 && j < len(p) {
			k := j + 1
			for k < len(p) && !isSep(p[k]) {
				k++
			}
			if k > j+1 {
				i = k
			}
		}
	}
	for i < len(p) && isSep(p[i]) {
		i++
	}
	return p[:i]
}

func isSep(c byte) bool { return c == '/' || runtime.GOOS == "windows" && c == '\\' }

// nextPart is node's nextPart: the index of the next separator in p from i, else -1.
func nextPart(p string, i int) int {
	for ; i < len(p); i++ {
		if isSep(p[i]) {
			return i
		}
	}
	return -1
}

// resolveLink is path.resolve(dir, target) for the absolute directory of a link: target needs the
// working directory only when it names another drive with no root ("D:x").
func (b *binding) resolveLink(dir, target string) (string, error) {
	if filepath.IsAbs(target) {
		return filepath.Clean(target), nil
	}
	if runtime.GOOS == "windows" {
		switch vol := filepath.VolumeName(target); {
		case vol != "" && !strings.EqualFold(vol, filepath.VolumeName(dir)):
			return b.st.Abs(target)
		case vol != "":
			target = target[len(vol):]
		case target != "" && isSep(target[0]):
			return filepath.Clean(filepath.VolumeName(dir) + target), nil
		}
	}
	return filepath.Join(dir, target), nil
}

// readlinkPath is readlink(2) of absolute path p.
func (b *binding) readlinkPath(p string) (string, error) {
	sl, err := b.symlinker()
	if err != nil {
		return "", err
	}
	return sl.Readlink(p)
}

// abs2 is two paths resolved against the working directory.
func (b *binding) abs2(x, y string) (string, string, error) {
	px, err := b.st.Abs(x)
	if err != nil {
		return "", "", err
	}
	py, err := b.st.Abs(y)
	return px, py, err
}

const tempChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func (b *binding) mkdtemp(prefix string) (string, error) {
	e, ok := b.st.Host.Proc.(hostos.Entropy)
	if !ok {
		return "", wrap(syscall.ENOSYS, "mkdtemp", prefix+"XXXXXX")
	}
	for range 100 {
		var rnd [6]byte
		if err := e.ReadEntropy(rnd[:]); err != nil {
			return "", wrap(err, "mkdtemp", prefix+"XXXXXX")
		}
		name := []byte(prefix)
		for _, c := range rnd {
			name = append(name, tempChars[int(c)%len(tempChars)])
		}
		err := b.mkdir(string(name), 0o700)
		if err == nil {
			return string(name), nil
		}
		if !errors.Is(err, iofs.ErrExist) {
			return "", wrap(err, "mkdtemp", prefix+"XXXXXX")
		}
	}
	return "", wrap(syscall.EEXIST, "mkdtemp", prefix+"XXXXXX")
}

func (b *binding) copyFile(src, dest string, mode int64) error {
	in, err := b.openFile(src, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if fi.IsDir() {
		// libuv on macOS copies with copyfile(3), which refuses a directory without
		// COPYFILE_RECURSIVE; elsewhere the copy fails on reading it.
		// On Windows it copies with CopyFileW, which refuses one with ERROR_ACCESS_DENIED.
		switch runtime.GOOS {
		case "darwin":
			return syscall.ENOTSUP
		case "windows":
			return syscall.EPERM
		}
		return syscall.EISDIR
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if mode&copyfileExcl != 0 {
		flags |= os.O_EXCL
	}
	out, err := b.openFile(dest, flags, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	c, ok := out.(interface{ Chmod(os.FileMode) error })
	if !ok {
		out.Close()
		return syscall.ENOSYS
	}
	if err = c.Chmod(fi.Mode().Perm()); err != nil && !isWindows {
		out.Close()
		return err
	}
	return out.Close()
}

// readDir is the entries of directory path on the host.
func (b *binding) readDir(path string) ([]os.DirEntry, error) {
	p, err := b.st.Abs(path)
	if err != nil {
		return nil, err
	}
	d, err := b.st.Host.FS.Open(p)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	ents, err := d.ReadDir(-1)
	if err != nil {
		// uv_fs_scandir of a file is ENOTDIR, which Windows' own error does not say.
		if fi, serr := d.Stat(); serr == nil && !fi.IsDir() {
			return nil, hostos.ErrNotDir
		}
	}
	slices.SortFunc(ents, func(x, y os.DirEntry) int { return strings.Compare(x.Name(), y.Name()) })
	return ents, err
}

// readdir lists path, recursive as node's readdirSyncRecursive, which reads each directory with a
// call of the binding (traced for call).
func (b *binding) readdir(path string, withTypes, recursive bool, call *callArgs) (any, error) {
	var names []string
	var typed dirents
	queue := []string{path}
	for i := 0; i < len(queue); i++ {
		dir := queue[i]
		call.sys("scandir")
		entries, err := b.readDir(dir)
		if err != nil {
			if i > 0 {
				continue // a subdirectory that vanished or cannot be read, as Node skips it
			}
			return nil, wrap(err, "scandir", path)
		}
		for _, e := range entries {
			t := direntType(e.Type())
			if withTypes {
				typed = append(typed, [3]any{e.Name(), t, dir})
			} else if i == 0 {
				names = append(names, e.Name())
			} else {
				rel, _ := filepath.Rel(path, filepath.Join(dir, e.Name()))
				names = append(names, rel)
			}
			if recursive && b.descends(dir, e.Name(), t, withTypes) {
				queue = append(queue, filepath.Join(dir, e.Name()))
			}
		}
	}
	if withTypes {
		return typed, nil
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

// descends is whether a recursive listing reads entry name of dir, of dirent type t: Node descends
// into what stat (not lstat) calls a directory when listing names, and into what the dirent calls
// one when listing Dirents.
func (b *binding) descends(dir, name string, t int, withTypes bool) bool {
	if t == direntDir {
		return true
	}
	if withTypes || t != direntLink {
		return false
	}
	fi, err := b.stat(filepath.Join(dir, name))
	return err == nil && fi.IsDir()
}

// readdirStack is fs/promises' readdirRecursive: a directory is read as the listing finds it, the
// last one read is listed next, and one that cannot be read fails the listing.
func (b *binding) readdirStack(path string, withTypes bool) (any, error) {
	type listing struct {
		dir     string
		entries []os.DirEntry
	}
	read := func(dir string) (listing, error) {
		entries, err := b.readDir(dir)
		return listing{dir, entries}, wrap(err, "scandir", dir)
	}
	first, err := read(path)
	if err != nil {
		return nil, err
	}
	names := []string{}
	var typed dirents
	stack := []listing{first}
	for len(stack) > 0 {
		l := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range l.entries {
			t := direntType(e.Type())
			full := filepath.Join(l.dir, e.Name())
			if withTypes {
				typed = append(typed, [3]any{e.Name(), t, l.dir})
			} else {
				rel, _ := filepath.Rel(path, full)
				names = append(names, rel)
			}
			if b.descends(l.dir, e.Name(), t, withTypes) {
				sub, err := read(full)
				if err != nil {
					return nil, err
				}
				stack = append(stack, sub)
			}
		}
	}
	if withTypes {
		return typed, nil
	}
	return names, nil
}

func statResult(fields statVals, err error, syscallName, path string, throwIfNoEntry bool) (any, error) {
	if err != nil {
		if !throwIfNoEntry && (errors.Is(err, iofs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)) {
			return nil, nil
		}
		return nil, wrap(err, syscallName, path)
	}
	return fields, nil
}

func seconds(f float64) time.Time {
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e9))
}

var ops = map[string]op{
	"open": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, flags, mode := call.str(0), hostFlags(int(call.num(1))), call.num(2)
		return func() (any, error) {
			fd, err := b.openFD(path, flags, mode)
			if err != nil {
				return nil, wrap(err, "open", path)
			}
			return fd, nil
		}
	}},
	"close": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd := int(call.num(0))
		return func() (any, error) { return nil, wrap(b.closeFD(fd), "close", "") }
	}},
	// read(fd, buffer, offset, length, position): position < 0 reads at the current position.
	"read": {5, func(b *binding, call *callArgs, async bool) func() (any, error) {
		fd, off, length, pos := int(call.num(0)), int(call.num(2)), int(call.num(3)), call.num(4)
		buf := call.Argument(1)
		var dst []byte
		if !async {
			p, _ := b.r.Bytes(buf)
			dst = p[off : off+length]
		} else {
			buf = buf.Keep()
			dst = make([]byte, length)
		}
		return func() (any, error) {
			n, err := b.readFD(fd, dst, pos)
			if err != nil {
				return nil, wrap(err, "read", "")
			}
			if async {
				return readResult{buf: buf, off: off, data: dst[:n]}, nil
			}
			return n, nil
		}
	}},
	// write(fd, buffer, offset, length, position): position < 0 writes at the current position.
	"write": {5, func(b *binding, call *callArgs, async bool) func() (any, error) {
		fd, off, length, pos := int(call.num(0)), int(call.num(2)), int(call.num(3)), call.offset(4)
		p, _ := b.r.Bytes(call.Argument(1))
		src := p[off : off+length]
		if async {
			src = append([]byte(nil), src...)
		}
		return func() (any, error) {
			n, err := b.writeFD(fd, src, pos)
			if err != nil {
				return nil, wrap(err, "write", "")
			}
			return n, nil
		}
	}},
	// readFile(pathOrFd, flags, utf8): utf8 is node's readFileUtf8, which reads an fd without the
	// fstat its other readers start with, so a bad fd fails its read.
	"readFile": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		target, flags, utf8 := call.pathOrFd(0), hostFlags(int(call.num(1))), call.boolean(2)
		if utf8 {
			call = nil // readFileUtf8, none of whose calls is traced
		}
		return func() (any, error) {
			var f hostos.File
			if target.isFd {
				call.sys("fstat")
				d, err := b.st.Get(target.fd)
				if err != nil {
					if utf8 {
						return nil, wrap(err, "read", "")
					}
					return nil, wrap(err, "fstat", "")
				}
				f = d.File
			} else {
				call.sys("open")
				var err error
				if f, err = b.openFile(target.path, flags, 0o666); err != nil {
					return nil, wrap(err, "open", target.path)
				}
				call.sys("fstat")
			}
			data, inSize, err := readAllFile(f, !utf8, call)
			if !target.isFd {
				// node closes it where it failed: tryCreateBuffer, tryReadSync, or readFileSync
				var ce *codedError
				switch {
				case !call.tracing():
				case errors.As(err, &ce):
					call.sys("closeBuffer")
				case inSize:
					call.trace(sizedReadError{syncCall("closeRead")})
				case err != nil:
					call.sys("closeRead")
				default:
					call.sys("close")
				}
				f.Close()
			}
			var ce *codedError
			switch {
			case errors.As(err, &ce):
				return nil, err
			case inSize:
				return nil, sizedReadError{wrap(err, "read", "")}
			case err != nil:
				return nil, wrap(err, "read", "")
			}
			return data, nil
		}
	}},
	"writeFile": {5, func(b *binding, call *callArgs, async bool) func() (any, error) {
		target, content := call.pathOrFd(0), call.data(b, 1, async)
		flags, mode, flush := hostFlags(int(call.num(2))), fileMode(call.num(3)), call.boolean(4)
		return func() (any, error) {
			// writeFileSync writes while there is data left; writeFile writes it once, even empty
			write := async || len(content) > 0
			if target.isFd {
				if write {
					call.sys("write")
					if err := b.writeAllFD(target.fd, content); err != nil {
						return nil, wrap(err, "write", "")
					}
				}
				if flush {
					call.sys("fsync")
					return nil, wrap(b.fsyncFD(target.fd), "fsync", "")
				}
				return nil, nil
			}
			call.sys("open")
			f, err := b.openFile(target.path, flags, mode)
			if err != nil {
				return nil, wrap(err, "open", target.path)
			}
			defer func() {
				call.sys("close")
				f.Close()
			}()
			if write {
				call.sys("write")
				if _, err := f.Write(content); err != nil {
					return nil, wrap(err, "write", "")
				}
			}
			if flush {
				call.sys("fsync")
				return nil, wrap(f.Sync(), "fsync", "")
			}
			return nil, nil
		}
	}},
	"stat": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, throw := call.str(0), call.boolean(1)
		return func() (any, error) {
			fields, err := b.statPath(path, false)
			return statResult(fields, err, "stat", path, throw)
		}
	}},
	"lstat": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, throw := call.str(0), call.boolean(1)
		return func() (any, error) {
			fields, err := b.statPath(path, true)
			return statResult(fields, err, "lstat", path, throw)
		}
	}},
	"fstat": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd := int(call.num(0))
		return func() (any, error) {
			fields, err := b.fstatFD(fd)
			return statResult(fields, err, "fstat", "", true)
		}
	}},
	// readdir(path, withFileTypes, recursive, promises): a recursive listing in fs/promises' order
	// when promises.
	"readdir": {4, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, withTypes, recursive, promises := call.str(0), call.boolean(1), call.boolean(2), call.boolean(3)
		return func() (any, error) {
			if recursive && promises {
				return b.readdirStack(path, withTypes)
			}
			return b.readdir(path, withTypes, recursive, call)
		}
	}},
	"mkdir": {3, func(b *binding, call *callArgs, async bool) func() (any, error) {
		path, mode, recursive := call.str(0), fileMode(call.num(1)), call.boolean(2)
		return func() (any, error) {
			if !recursive {
				return nil, wrap(b.mkdir(path, mode), "mkdir", path)
			}
			first, at, err := b.mkdirp(path, mode, async)
			if err != nil {
				if !async {
					at = path
				}
				return nil, wrap(err, "mkdir", at)
			}
			if first == "" {
				return nil, nil
			}
			return b.st.NamespacedPath(first), nil
		}
	}},
	// rm(path, recursive, force, maxRetries, retryDelay) is Node's rmSync, and async its rm: a
	// missing path is an lstat ENOENT (ignored with force), a directory needs recursive (else
	// ERR_FS_EISDIR), anything else is removed, by RmSync (sync) or rimraf (async, its result
	// rimraf's end).
	"rm": {5, func(b *binding, call *callArgs, async bool) func() (any, error) {
		path, recursive, force := call.str(0), call.boolean(1), call.boolean(2)
		retry := rmRetries{max: int(call.num(3)), delay: int(call.num(4))}
		return func() (any, error) {
			if !force || !recursive {
				call.sys("lstat") // validateRmOptionsSync's; the removal is no SyncCall
			}
			p, err := b.st.Abs(path)
			if err != nil {
				return nil, wrap(err, "lstat", path)
			}
			fi, err := b.lstat(p)
			switch {
			case err != nil && (!force || !errors.Is(err, iofs.ErrNotExist)):
				return nil, wrap(err, "lstat", path)
			case err == nil && fi.IsDir() && !recursive:
				return nil, &systemError{code: "ERR_FS_EISDIR", ctx: []prop{{"code", "EISDIR"},
					{"message", "is a directory"}, {"path", path}, {"syscall", "rm"}, {"errno", eisdir}}}
			case async:
				return b.rimraf(path, retry)
			case err != nil:
				return nil, nil
			}
			return nil, retry.removeSync(path, func() error { return b.st.Host.RemoveAll(p) })
		}
	}},
	// rmdir(path, recursive, maxRetries, retryDelay): recursive rmdirLstat removes a directory's tree
	// once lstat finds a directory (node's validateRmOptions), rmdirStat once stat does
	// (fs.promises.rmdir), as rm does (an async removal's result rimraf's end); what is not a
	// directory, and every path for rmdirPlain, is rmdir(2)'s.
	"rmdir": {4, func(b *binding, call *callArgs, async bool) func() (any, error) {
		path, recursive := call.str(0), int(call.num(1))
		retry := rmRetries{max: int(call.num(2)), delay: int(call.num(3))}
		return func() (any, error) {
			if recursive != rmdirPlain {
				call.sys("lstat")
				p, err := b.st.Abs(path)
				var fi iofs.FileInfo
				if err == nil {
					if recursive == rmdirStat {
						fi, err = b.st.Host.FS.Stat(p)
					} else {
						fi, err = b.lstat(p)
					}
				}
				if err != nil {
					if recursive == rmdirStat {
						return nil, wrap(err, "stat", path)
					}
					return nil, wrap(err, "lstat", path)
				}
				if fi.IsDir() {
					if async {
						return b.rimraf(path, retry)
					}
					return nil, retry.removeSync(path, func() error { return b.st.Host.RemoveAll(p) })
				}
			}
			call.sys("rmdir")
			return nil, wrap(rmdirErr(b.rmdir(path)), "rmdir", path)
		}
	}},
	"unlink": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path := call.str(0)
		return func() (any, error) { return nil, wrap(b.unlink(path), "unlink", path) }
	}},
	"rename": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		from, to := call.str(0), call.str(1)
		return func() (any, error) {
			pf, pt, err := b.abs2(from, to)
			if err == nil {
				err = b.st.Host.FS.Rename(pf, pt)
			}
			return nil, wrap2(err, "rename", from, to)
		}
	}},
	"copyFile": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		src, dest, mode := call.str(0), call.str(1), call.num(2)
		return func() (any, error) { return nil, wrap2(b.copyFile(src, dest, mode), "copyfile", src, dest) }
	}},
	// realpath(path, native[, cache]): the native one is realpath(3) of the whole path, a string; the
	// other is the walk of node's realpath in JS (realpathWalk), with realpathSync's cache when run in
	// place.
	"realpath": {2, func(b *binding, call *callArgs, async bool) func() (any, error) {
		path, native := call.str(0), call.boolean(1)
		var cache *realpathCache
		if c := call.Argument(2); !async && !c.IsNullish() {
			cache = &realpathCache{r: b.r, v: c}
		}
		return func() (any, error) {
			abs, err := b.st.Abs(path)
			if !native {
				if err != nil {
					return nil, wrap(err, "lstat", path)
				}
				return b.realpathWalk(abs, cache, call)
			}
			call.sys("realpath")
			if err == nil {
				abs, err = b.st.Host.Realpath(abs)
			}
			if err != nil {
				return nil, wrap(err, "realpath", path)
			}
			return abs, nil
		}
	}},
	"access": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, mode := call.str(0), int(call.num(1))
		return func() (any, error) { return nil, wrap(b.access(path, mode), "access", path) }
	}},
	"exists": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path := call.str(0)
		return func() (any, error) {
			_, err := b.stat(path)
			return err == nil, nil
		}
	}},
	"readlink": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path := call.str(0)
		return func() (any, error) {
			sl, err := b.symlinker()
			if err != nil {
				return nil, wrap(err, "readlink", path)
			}
			p, err := b.st.Abs(path)
			if err != nil {
				return nil, wrap(err, "readlink", path)
			}
			target, err := sl.Readlink(p)
			if err != nil {
				return nil, wrap(err, "readlink", path)
			}
			return target, nil
		}
	}},
	"symlink": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		target, path := call.str(0), call.str(1)
		return func() (any, error) {
			sl, err := b.symlinker()
			if err == nil {
				var p string
				if p, err = b.st.Abs(path); err == nil {
					err = sl.Symlink(target, p)
				}
			}
			return nil, wrap2(err, "symlink", target, path)
		}
	}},
	"link": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		existing, path := call.str(0), call.str(1)
		return func() (any, error) {
			sl, err := b.symlinker()
			if err == nil {
				var pe, pp string
				if pe, pp, err = b.abs2(existing, path); err == nil {
					err = sl.Link(pe, pp)
				}
			}
			return nil, wrap2(err, "link", existing, path)
		}
	}},
	"chmod": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, mode := call.str(0), fileMode(call.num(1))
		return func() (any, error) {
			p, err := b.st.Abs(path)
			if err == nil {
				err = b.st.Host.FS.Chmod(p, mode)
			}
			return nil, wrap(err, "chmod", path)
		}
	}},
	"fchmod": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd, mode := int(call.num(0)), call.num(1)
		return func() (any, error) { return nil, wrap(b.fchmodFD(fd, mode), "fchmod", "") }
	}},
	"chown": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, uid, gid := call.str(0), int(call.num(1)), int(call.num(2))
		return func() (any, error) { return nil, wrap(b.chown(path, uid, gid, true), "chown", path) }
	}},
	"lchown": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, uid, gid := call.str(0), int(call.num(1)), int(call.num(2))
		return func() (any, error) { return nil, wrap(b.chown(path, uid, gid, false), "lchown", path) }
	}},
	"truncate": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, size := call.str(0), call.num(1)
		return func() (any, error) {
			f, err := b.openFile(path, os.O_RDWR, 0)
			if err != nil {
				return nil, wrap(err, "open", path)
			}
			defer f.Close()
			return nil, wrap(f.Truncate(size), "ftruncate", "")
		}
	}},
	"ftruncate": {2, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd, size := int(call.num(0)), call.num(1)
		return func() (any, error) { return nil, wrap(b.ftruncateFD(fd, size), "ftruncate", "") }
	}},
	// utimes(path, atime, mtime), in seconds.
	"utimes": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, atime, mtime := call.str(0), seconds(call.flt(1)), seconds(call.flt(2))
		return func() (any, error) {
			p, err := b.st.Abs(path)
			if err == nil {
				err = b.st.Host.FS.Chtimes(p, atime, mtime)
			}
			return nil, wrap(err, "utime", path)
		}
	}},
	"futimes": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd, atime, mtime := int(call.num(0)), seconds(call.flt(1)), seconds(call.flt(2))
		return func() (any, error) { return nil, wrap(b.futimesFD(fd, atime, mtime), "futime", "") }
	}},
	// lutimes(path, atime, mtime), in seconds: a symbolic link's own times.
	"lutimes": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, atime, mtime := call.str(0), seconds(call.flt(1)), seconds(call.flt(2))
		return func() (any, error) { return nil, wrap(b.lutimes(path, atime, mtime), "lutime", path) }
	}},
	"fchown": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd, uid, gid := int(call.num(0)), int(call.num(1)), int(call.num(2))
		return func() (any, error) { return nil, wrap(b.fchownFD(fd, uid, gid), "fchown", "") }
	}},
	// lchmod(path, symlinkFlag, mode): fchmod of the link itself, opened O_WRONLY|O_SYMLINK
	// (macOS); the chmod's error first, as node's lchmod.
	"lchmod": {3, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path, flags, mode := call.str(0), hostFlags(os.O_WRONLY|int(call.num(1))), call.num(2)
		return func() (any, error) {
			fd, err := b.openFD(path, flags, 0o666)
			if err != nil {
				return nil, wrap(err, "open", path)
			}
			err = wrap(b.fchmodFD(fd, mode), "fchmod", "")
			if cerr := wrap(b.closeFD(fd), "close", ""); err == nil {
				err = cerr
			}
			return nil, err
		}
	}},
	"fdatasync": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd := int(call.num(0))
		return func() (any, error) { return nil, wrap(b.fdatasyncFD(fd), "fdatasync", "") }
	}},
	// statfs(path): libuv's uv_statfs_t, type to ffree.
	"statfs": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		path := call.str(0)
		return func() (any, error) {
			s, err := b.statfs(path)
			if err != nil {
				return nil, wrap(err, "statfs", path)
			}
			return s, nil
		}
	}},
	// readv(fd, buffers, position): one read filling the buffers in turn; position < 0 reads at the
	// current position.
	"readv": {3, func(b *binding, call *callArgs, async bool) func() (any, error) {
		fd, pos := int(call.num(0)), call.offset(2)
		views, total := viewsOf(b.r, call.Argument(1), async)
		dst := make([]byte, total)
		return func() (any, error) {
			n, err := b.readFD(fd, dst, pos)
			if err != nil {
				return nil, wrap(err, "read", "")
			}
			return readvResult{views: views, data: dst[:n]}, nil
		}
	}},
	"fsync": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		fd := int(call.num(0))
		return func() (any, error) { return nil, wrap(b.fsyncFD(fd), "fsync", "") }
	}},
	"mkdtemp": {1, func(b *binding, call *callArgs, _ bool) func() (any, error) {
		prefix := call.str(0)
		return func() (any, error) { return b.mkdtemp(prefix) }
	}},
}
