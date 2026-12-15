package fs

import (
	stderrors "errors"
	iofs "io/fs"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// fs.cpSync, fs.cp and fs.promises.cp: node's lib/internal/fs/cp, cp-sync.js over the binding's
// cpSyncCheckPaths for the sync form, cp.js for the others. The paths stay the values node passes
// along (a Buffer one as it was given) through path's own functions, which node takes on first use.

// cpOpts is validateCpOptions' result: the options object (the filter's this) and what it holds.
type cpOpts struct {
	obj, filter js.Value
	mode        int

	dereference, errorOnExist, force, preserveTimestamps, recursive, verbatimSymlinks bool
}

// cpState is what cp takes from path and internal/errors.
type cpState struct {
	join, resolve, dirname, isAbsolute, parse, codes js.Value
	sep                                              string
}

func (a *api) cpFns() (*cpState, error) {
	if a.cp != nil {
		return a.cp, nil
	}
	s := &cpState{}
	if err := a.r.Unscoped(func() error {
		path, err := a.require("path")
		if err != nil {
			return err
		}
		for _, f := range []struct {
			dst  *js.Value
			name string
		}{{&s.join, "join"}, {&s.resolve, "resolve"}, {&s.dirname, "dirname"}, {&s.isAbsolute, "isAbsolute"}, {&s.parse, "parse"}} {
			if *f.dst, err = path.Get(f.name); err != nil {
				return err
			}
		}
		sep, err := path.Get("sep")
		if err != nil {
			return err
		}
		s.sep = sep.String()
		s.codes, err = errorCodes(a.r)
		return err
	}); err != nil {
		return nil, err
	}
	a.cp = s
	return s, nil
}

// cpOptions is validateCpOptions: the defaults with options spread over them, each checked in
// node's order.
func (a *api) cpOptions(options js.Value) (*cpOpts, error) {
	o, err := a.options("dereference", false, "errorOnExist", false, "filter", js.Value{}, "force", true,
		"preserveTimestamps", false, "recursive", false, "verbatimSymlinks", false)()
	if err != nil {
		return nil, err
	}
	c := &cpOpts{obj: o, force: true}
	if options.IsUndefined() {
		return c, nil
	}
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return nil, err
	}
	if c.obj, err = a.spread(o, options); err != nil {
		return nil, err
	}
	for _, f := range []struct {
		name string
		dst  *bool
	}{{"dereference", &c.dereference}, {"errorOnExist", &c.errorOnExist}, {"force", &c.force},
		{"preserveTimestamps", &c.preserveTimestamps}, {"recursive", &c.recursive}, {"verbatimSymlinks", &c.verbatimSymlinks}} {
		v, err := c.obj.Get(f.name)
		if err != nil {
			return nil, err
		}
		if err := errors.ValidateBoolean(a.r, v, "options."+f.name); err != nil {
			return nil, err
		}
		*f.dst = v.ToBoolean()
	}
	mode, err := c.obj.Get("mode")
	if err != nil {
		return nil, err
	}
	if !mode.IsNullish() { // getValidMode(mode, 'copyFile'), 0 for none
		if err := errors.ValidateIntegerIn(a.r, mode, "mode", 0, kMaximumCopyMode); err != nil {
			return nil, err
		}
		f, _ := mode.ToNumber()
		c.mode = int(f)
	}
	if err := c.obj.Set("mode", c.mode); err != nil {
		return nil, err
	}
	if c.dereference && c.verbatimSymlinks {
		return nil, errors.Coded(a.r, "TypeError", "ERR_INCOMPATIBLE_OPTION_PAIR",
			`Option "dereference" cannot be used in combination with option "verbatimSymlinks"`)
	}
	if c.filter, err = c.obj.Get("filter"); err != nil {
		return nil, err
	}
	if !c.filter.IsUndefined() {
		if err := errors.ValidateFunction(a.r, c.filter, "options.filter"); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// cpArgs is the arguments in node's order: the options, then src and dest as getValidatedPath
// leaves them (a file URL its path, a string or Buffer as it is).
func (a *api) cpArgs(src, dest, options js.Value) (*cpOpts, js.Value, js.Value, error) {
	o, err := a.cpOptions(options)
	if err != nil {
		return nil, js.Value{}, js.Value{}, err
	}
	if src, err = a.validatedPathValue(src, "src"); err != nil {
		return nil, js.Value{}, js.Value{}, err
	}
	if dest, err = a.validatedPathValue(dest, "dest"); err != nil {
		return nil, js.Value{}, js.Value{}, err
	}
	return o, src, dest, nil
}

func (a *api) validatedPathValue(v js.Value, name string) (js.Value, error) {
	pv, err := a.toPathIfFileURL(v)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.validatedPath(pv, name)
	return pv, err
}

// isSrcSubdir is cp.js's: dest's resolved path, split at sep, begins with all of src's.
func (s *cpState) isSrcSubdir(src, dest js.Value) (bool, error) {
	sp, err := s.parts(src)
	if err != nil {
		return false, err
	}
	dp, err := s.parts(dest)
	if err != nil {
		return false, err
	}
	for i, p := range sp {
		if i >= len(dp) || dp[i] != p {
			return false, nil
		}
	}
	return true, nil
}

// parts is normalizePathToArray: resolve(p).split(sep) without the empty strings.
func (s *cpState) parts(p js.Value) ([]string, error) {
	r, err := s.resolve.Call(js.Value{}, p)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(r.String(), s.sep), func(x string) bool { return x == "" }), nil
}

// absolute is a link's target as cp takes it: an absolute one as it is, else resolved against the
// directory of p, the link.
func (s *cpState) absolute(p, target js.Value) (js.Value, error) {
	abs, err := s.isAbsolute.Call(js.Value{}, target)
	if err != nil || abs.ToBoolean() {
		return target, err
	}
	dir, err := s.dirname.Call(js.Value{}, p)
	if err != nil {
		return js.Value{}, err
	}
	return s.resolve.Call(js.Value{}, dir, target)
}

// resolveDir is resolve(dirname(p)).
func (s *cpState) resolveDir(p js.Value) (js.Value, error) {
	d, err := s.dirname.Call(js.Value{}, p)
	if err != nil {
		return js.Value{}, err
	}
	return s.resolve.Call(js.Value{}, d)
}

// tmpl is a template literal: strings as they are, values through ToString.
func tmpl(parts ...any) (string, error) {
	var sb strings.Builder
	for _, p := range parts {
		switch x := p.(type) {
		case string:
			sb.WriteString(x)
		case js.Value:
			s, err := x.ToString()
			if err != nil {
				return "", err
			}
			sb.WriteString(s)
		}
	}
	return sb.String(), nil
}

// cpError is cp.js's SystemError, new codes[code]({ message, path, syscall: 'cp', errno, code: uv }),
// its message the template of parts.
func cpError(code string, errno int, uv string, path js.Value, parts ...any) error {
	msg, err := tmpl(parts...)
	if err != nil {
		return err
	}
	return &systemError{code: code, ctx: []prop{{"message", msg}, {"path", path}, {"syscall", "cp"}, {"errno", errno}, {"code", uv}}}
}

func isDir(s statVals) bool { return s[1]&sIFMT == sIFDIR }

// areIdentical is cp.js's: the same ino and dev, both set.
func areIdentical(s, d statVals) bool { return d[7] != 0 && d[0] != 0 && d[7] == s[7] && d[0] == s[0] }

// statTimes is setDestTimestamps' utimes arguments: the atime and mtime Dates of s's Stats, in
// seconds.
func statTimes(s statVals) (atime, mtime float64) {
	date := func(i int) float64 { return math.Floor(s.num(i)*1000+s.num(i+1)/1e6+0.5) / 1000 }
	return date(10), date(12)
}

// thrown is err as a throw: an operation's failure made node's error, a JS throw as it was.
func (a *api) thrown(err error) error {
	var se *systemError
	var fe *fsError
	if stderrors.As(err, &se) || stderrors.As(err, &fe) {
		return errors.Throw(jsError(a.r, err))
	}
	return err
}

// thrownCode is a thrown error's code, as node's catch reads err.code.
func thrownCode(err error) string {
	v, ok := caught(err)
	if !ok || !v.IsObject() {
		return ""
	}
	c, gerr := v.Get("code")
	if gerr != nil {
		return ""
	}
	return c.String()
}

// uvCodeOf is the code of node's error for an operation's failure.
func uvCodeOf(err error) string {
	var fe *fsError
	if stderrors.As(err, &fe) {
		err = fe.err
	}
	code, _ := uvCode(err)
	return code
}

// fsPath is the std::filesystem path cpSyncCheckPaths makes of p: on Windows its namespaced form
// with backslashes (make_preferred).
func (b *binding) fsPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	return strings.ReplaceAll(b.st.NamespacedPath(p), "/", `\`)
}

// equivalent is std::filesystem::equivalent: the two paths, links followed, are one file.
func (b *binding) equivalent(p1, p2 string) bool {
	s1, err := b.statPath(p1, false)
	if err != nil {
		return false
	}
	s2, err := b.statPath(p2, false)
	return err == nil && s1[0] == s2[0] && s1[7] == s2[7]
}

func isFsSep(c byte) bool { return c == '/' || runtime.GOOS == "windows" && c == '\\' }

// fsRootLen is the length of p's root (root name, then root directory), std::filesystem's on this
// OS: MSVC's root names are a drive, \\?\ and its kin, and \\server.
func fsRootLen(p string) int {
	n := 0
	if runtime.GOOS == "windows" {
		switch {
		case len(p) < 2:
		case p[1] == ':' && ('A' <= p[0] && p[0] <= 'Z' || 'a' <= p[0] && p[0] <= 'z'):
			n = 2
		case !isFsSep(p[0]):
		case len(p) >= 4 && isFsSep(p[3]) && (len(p) == 4 || !isFsSep(p[4])) &&
			(isFsSep(p[1]) && (p[2] == '?' || p[2] == '.') || p[1] == '?' && p[2] == '?'):
			n = 3
		case len(p) >= 3 && isFsSep(p[1]) && !isFsSep(p[2]):
			n = 3
			for n < len(p) && !isFsSep(p[n]) {
				n++
			}
		}
	}
	for n < len(p) && isFsSep(p[n]) {
		n++
	}
	return n
}

// fsParent is std::filesystem::path::parent_path: p without its last element (the empty one after
// a trailing separator) and the separators before it; a root alone is its own parent.
func fsParent(p string) string {
	root := fsRootLen(p)
	i := len(p)
	for i > root && !isFsSep(p[i-1]) {
		i--
	}
	if i == len(p) && root == len(p) {
		return p
	}
	for i > root && isFsSep(p[i-1]) {
		i--
	}
	return p[:i]
}

// fsSame is std::filesystem::path's ==, which compares elements: separators in a row are one.
func fsSame(p, q string) bool {
	norm := func(s string) string {
		var sb strings.Builder
		for i := 0; i < len(s); i++ {
			if isFsSep(s[i]) && i > 0 && isFsSep(s[i-1]) {
				continue
			}
			sb.WriteByte(s[i])
		}
		return sb.String()
	}
	return norm(p) == norm(q)
}

func (a *api) nativeError(code, message string) error {
	return errors.Throw(errors.NewNativeError(a.r, "Error", code, message))
}

// cpSyncCheckPaths is the binding's: node's C++ refusals (a plain Error with a code) through its
// std::filesystem reading, which follows links without dereference and not with it; then dest's
// parent is made, whatever that meets.
func (a *api) cpSyncCheckPaths(srcV, destV js.Value, dereference, recursive bool) error {
	src, err := a.validatedPath(srcV, "src")
	if err != nil {
		return err
	}
	dest, err := a.validatedPath(destV, "dest")
	if err != nil {
		return err
	}
	b := a.b
	srcPath, destPath := b.fsPath(src), b.fsPath(dest)
	sst, err := b.statPath(srcPath, dereference)
	if err != nil {
		syscall := "lstat"
		if dereference {
			syscall = "stat"
		}
		return errors.Throw(jsError(a.r, wrap(err, syscall, src)))
	}
	dst, derr := b.statPath(destPath, dereference)
	srcType := sst[1] & sIFMT
	srcIsDir := srcType == sIFDIR || dereference && srcType == sIFLNK
	if derr == nil {
		destIsDir := isDir(dst)
		switch {
		case b.equivalent(srcPath, destPath):
			return a.nativeError("ERR_FS_CP_EINVAL", "src and dest cannot be the same "+destPath)
		case srcIsDir && !destIsDir:
			return a.nativeError("ERR_FS_CP_DIR_TO_NON_DIR", "Cannot overwrite non-directory "+srcPath+" with directory "+destPath)
		case !srcIsDir && destIsDir:
			return a.nativeError("ERR_FS_CP_NON_DIR_TO_DIR", "Cannot overwrite directory "+destPath+" with non-directory "+srcPath)
		}
	}
	srcDir := srcPath
	if sep := string(filepath.Separator); !strings.HasSuffix(srcDir, sep) {
		srcDir += sep
	}
	if srcIsDir && strings.HasPrefix(destPath, srcDir) {
		return a.nativeError("ERR_FS_CP_EINVAL", "Cannot copy "+srcDir+" to a subdirectory of self "+destPath)
	}
	// node's walk up dest's ancestors checks dest's own parent each time: once, unless that parent
	// is src's or a root.
	parent := fsParent(destPath)
	if !fsSame(fsParent(srcPath), parent) && fsParent(parent) != "" && !fsSame(fsParent(parent), parent) &&
		b.equivalent(srcPath, parent) {
		return a.nativeError("ERR_FS_CP_EINVAL", "Cannot copy "+srcDir+" to a subdirectory of self "+destPath)
	}
	if srcIsDir && !recursive {
		return a.nativeError("ERR_FS_EISDIR", "Recursive option not enabled, cannot copy a directory: "+srcDir)
	}
	switch srcType {
	case sIFSOCK:
		return a.nativeError("ERR_FS_CP_SOCKET", "Cannot copy a socket file: "+destPath)
	case sIFIFO:
		return a.nativeError("ERR_FS_CP_FIFO_PIPE", "Cannot copy a FIFO pipe: "+destPath)
	case sIFREG, sIFDIR, sIFLNK, sIFCHR, sIFBLK:
	default:
		return a.nativeError("ERR_FS_CP_UNKNOWN", "Cannot copy an unknown file type: "+destPath)
	}
	if _, err := b.statPath(parent, false); derr != nil || err != nil {
		b.mkdirp(parent, 0o777) // create_directories' error goes unread
	}
	return nil
}

// cpSync is fs.cpSync(src, dest[, options]).
func (a *api) cpSync(c js.FunctionCall) (js.Value, error) {
	o, src, dest, err := a.cpArgs(c.Argument(0), c.Argument(1), c.Argument(2))
	if err != nil {
		return js.Value{}, err
	}
	s, err := a.cpFns()
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, (&cpSyncWalk{a, s, o}).cp(src, dest)
}

// cpSyncWalk is cp-sync.js.
type cpSyncWalk struct {
	a *api
	s *cpState
	o *cpOpts
}

func (w *cpSyncWalk) cp(src, dest js.Value) error {
	if ok, err := w.filter(src, dest); err != nil || !ok {
		return err
	}
	if err := w.a.cpSyncCheckPaths(src, dest, w.o.dereference, w.o.recursive); err != nil {
		return err
	}
	return w.getStats(src, dest)
}

// filter is opts.filter(src, dest) as the sync form takes it, a promise refused; none copies all.
func (w *cpSyncWalk) filter(src, dest js.Value) (bool, error) {
	if w.o.filter.IsUndefined() {
		return true, nil
	}
	v, err := w.o.filter.Call(w.o.obj, src, dest)
	if err != nil {
		return false, err
	}
	if v.IsPromise() {
		return false, errors.InvalidReturnValue(w.a.r, "boolean", "filter", v)
	}
	return v.ToBoolean(), nil
}

// stat is statSync or lstatSync as dereference picks: p's stats, none for a missing p unless
// throw.
func (w *cpSyncWalk) stat(p js.Value, throw bool) (statVals, bool, error) {
	ps, err := w.a.path(p)
	if err != nil {
		return statVals{}, false, err
	}
	name := "lstat"
	if w.o.dereference {
		name = "stat"
	}
	res, err := w.a.run(name, nil, ps, throw)
	if err != nil {
		return statVals{}, false, err
	}
	s, ok := res.(statVals)
	return s, ok, nil
}

func (w *cpSyncWalk) getStats(src, dest js.Value) error {
	sst, _, err := w.stat(src, true)
	if err != nil {
		return err
	}
	_, destExists, err := w.stat(dest, false)
	if err != nil {
		return err
	}
	switch t := sst[1] & sIFMT; {
	case t == sIFDIR && w.o.recursive:
		return w.onDir(sst, destExists, src, dest)
	case t == sIFREG || t == sIFCHR || t == sIFBLK:
		return w.onFile(sst, destExists, src, dest)
	case t == sIFLNK:
		return w.onLink(destExists, src, dest)
	}
	return w.a.internalAssertion("Unreachable code")
}

func (w *cpSyncWalk) onFile(sst statVals, destExists bool, src, dest js.Value) error {
	if destExists {
		switch {
		case w.o.force:
			dp, err := w.a.path(dest)
			if err != nil {
				return err
			}
			if _, err := w.a.run("unlink", nil, dp); err != nil {
				return err
			}
		case w.o.errorOnExist:
			return w.a.thrown(cpError("ERR_FS_CP_EEXIST", eexist, "EEXIST", dest, dest, " already exists"))
		default:
			return nil
		}
	}
	return w.copyFile(sst, src, dest)
}

func (w *cpSyncWalk) copyFile(sst statVals, src, dest js.Value) error {
	a := w.a
	sp, err := a.path(src)
	if err != nil {
		return err
	}
	dp, err := a.path(dest)
	if err != nil {
		return err
	}
	if _, err := a.run("copyFile", nil, sp, dp, w.o.mode); err != nil {
		return err
	}
	mode := int(sst[1])
	if w.o.preserveTimestamps {
		if mode&0o200 == 0 {
			if _, err := a.run("chmod", nil, dp, mode|0o200); err != nil {
				return err
			}
		}
		res, err := a.run("stat", nil, sp, true)
		if err != nil {
			return err
		}
		at, mt := statTimes(res.(statVals))
		if _, err := a.run("utimes", nil, dp, at, mt); err != nil {
			return err
		}
	}
	_, err = a.run("chmod", nil, dp, mode)
	return err
}

func (w *cpSyncWalk) onDir(sst statVals, destExists bool, src, dest js.Value) error {
	if destExists {
		return w.copyDir(src, dest)
	}
	dp, err := w.a.path(dest)
	if err != nil {
		return err
	}
	if _, err := w.a.run("mkdir", nil, dp, 0o777, false); err != nil {
		return err
	}
	if err := w.copyDir(src, dest); err != nil {
		return err
	}
	_, err = w.a.run("chmod", nil, dp, int(sst[1]))
	return err
}

// copyDir walks opendirSync(src), each entry in a handle scope of its own.
func (w *cpSyncWalk) copyDir(src, dest js.Value) (err error) {
	a := w.a
	sp, err := a.path(src)
	if err != nil {
		return err
	}
	h, err := a.b.openDir(sp)
	if err != nil {
		return errors.Throw(jsError(a.r, wrap(err, "opendir", sp)))
	}
	defer func() {
		if cerr := h.close(); err == nil && cerr != nil {
			err = errors.Throw(jsError(a.r, wrap(cerr, "closedir", "")))
		}
	}()
	for {
		ents, err := h.read(32)
		if err != nil {
			return errors.Throw(jsError(a.r, wrap(err, "readdir", "")))
		}
		if len(ents) == 0 {
			return nil
		}
		for _, e := range ents {
			if err := a.r.HandleScope(func() error { return w.entry(e, src, dest) }); err != nil {
				return err
			}
		}
	}
}

func (w *cpSyncWalk) entry(e iofs.DirEntry, src, dest js.Value) error {
	name, err := w.a.r.ToValue(e.Name())
	if err != nil {
		return err
	}
	srcItem, err := w.s.join.Call(js.Value{}, src, name)
	if err != nil {
		return err
	}
	destItem, err := w.s.join.Call(js.Value{}, dest, name)
	if err != nil {
		return err
	}
	if ok, err := w.filter(srcItem, destItem); err != nil || !ok {
		return err
	}
	return w.getStats(srcItem, destItem)
}

func (w *cpSyncWalk) onLink(destExists bool, src, dest js.Value) error {
	a, s := w.a, w.s
	sp, err := a.path(src)
	if err != nil {
		return err
	}
	dp, err := a.path(dest)
	if err != nil {
		return err
	}
	res, err := a.run("readlink", nil, sp)
	if err != nil {
		return err
	}
	resolvedSrc, err := a.r.ToValue(res.(string))
	if err != nil {
		return err
	}
	if !w.o.verbatimSymlinks {
		if resolvedSrc, err = s.absolute(src, resolvedSrc); err != nil {
			return err
		}
	}
	if !destExists {
		return w.symlink(resolvedSrc, dp)
	}
	if res, err = a.run("readlink", nil, dp); err != nil {
		// dest is a file or a directory: the symlink throws EEXIST
		if code := thrownCode(err); code == "EINVAL" || code == "UNKNOWN" {
			return w.symlink(resolvedSrc, dp)
		}
		return err
	}
	resolvedDest, err := a.r.ToValue(res.(string))
	if err != nil {
		return err
	}
	if resolvedDest, err = s.absolute(dest, resolvedDest); err != nil {
		return err
	}
	if sub, err := s.isSrcSubdir(resolvedSrc, resolvedDest); err != nil || sub {
		if err == nil {
			err = a.thrown(cpError("ERR_FS_CP_EINVAL", einval, "EINVAL", dest,
				"cannot copy ", resolvedSrc, " to a subdirectory of self ", resolvedDest))
		}
		return err
	}
	st, err := a.run("stat", nil, dp, true)
	if err != nil {
		return err
	}
	if isDir(st.(statVals)) {
		if sub, err := s.isSrcSubdir(resolvedDest, resolvedSrc); err != nil || sub {
			if err == nil {
				err = a.thrown(cpError("ERR_FS_CP_SYMLINK_TO_SUBDIRECTORY", einval, "EINVAL", dest,
					"cannot overwrite ", resolvedDest, " with ", resolvedSrc))
			}
			return err
		}
	}
	if _, err := a.run("unlink", nil, dp); err != nil {
		return err
	}
	return w.symlink(resolvedSrc, dp)
}

// symlink is symlinkSync(target, path).
func (w *cpSyncWalk) symlink(target js.Value, path string) error {
	t, err := w.a.validatedPath(target, "target")
	if err != nil {
		return err
	}
	_, err = w.a.run("symlink", nil, t, path, js.Value{})
	return err
}

// cp is fs.cp(src, dest[, options], callback): callbackify(cpFn), the callback on a tick, a falsy
// rejection as ERR_FALSY_VALUE_REJECTION.
func (a *api) cpAPI(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(2), c.Argument(3)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	cb = cb.Keep()
	return js.Value{}, a.cpAsync(c.Argument(0), c.Argument(1), options, func(reason js.Value, failed bool) error {
		if !failed {
			return a.nextTick(cb, a.null(), js.Value{})
		}
		if !reason.ToBoolean() {
			falsy, err := a.cp.codes.Get("ERR_FALSY_VALUE_REJECTION")
			if err == nil {
				falsy, err = falsy.Get("HideStackFramesError")
			}
			if err == nil {
				reason, err = a.r.New(falsy, reason)
			}
			if err != nil {
				return err
			}
		}
		return a.nextTick(cb, reason)
	})
}

// pCp is fs.promises.cp(src, dest[, options]).
func (a *api) pCp(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		p, err := a.r.NewPendingPromise()
		if err != nil {
			return js.Value{}, err
		}
		kept := p.Keep()
		return p, a.cpAsync(c.Argument(0), c.Argument(1), c.Argument(2), func(reason js.Value, failed bool) error {
			if failed {
				return a.r.RejectPromise(kept, reason)
			}
			return a.r.ResolvePromise(kept, js.Value{})
		})
	})
}

func (a *api) cpAsync(src, dest, options js.Value, settle func(reason js.Value, failed bool) error) error {
	o, src, dest, err := a.cpArgs(src, dest, options)
	if err != nil {
		return err
	}
	s, err := a.cpFns()
	if err != nil {
		return err
	}
	o.obj, o.filter = o.obj.Keep(), o.filter.Keep()
	return (&cpJob{a: a, s: s, o: o, settle: settle}).cp(src, dest)
}

// cpJob is one fs.cp or fs.promises.cp: cp.js's async functions as continuations over the binding's
// operations, which run off the loop. settle ends it, once.
type cpJob struct {
	a       *api
	s       *cpState
	o       *cpOpts
	dirs    []*nativeDir // copyDir's open directories, closed when the copy fails
	settled bool
	settle  func(reason js.Value, failed bool) error
}

func (j *cpJob) end(reason js.Value, failed bool) error {
	if j.settled {
		return nil
	}
	j.settled = true
	for _, h := range j.dirs {
		h.close() // an iterator's return after a throw: its own failure is not seen
	}
	j.dirs = nil
	return j.settle(reason, failed)
}

// fail ends the job with err as JS has it: an operation's failure as node's error, what JS threw as
// it threw it. Any other error is Go's and goes on up.
func (j *cpJob) fail(err error) error {
	v, ok := caught(err)
	if !ok {
		var se *systemError
		var fe *fsError
		if !stderrors.As(err, &se) && !stderrors.As(err, &fe) {
			return err
		}
		var cerr error
		if v, cerr = jsError(j.a.r, err); cerr != nil {
			return cerr
		}
	}
	return j.end(v, true)
}

// opErr runs binding operation name off the loop, done getting its outcome.
func (j *cpJob) opErr(name string, done func(res any, werr error) error, args ...any) error {
	if _, err := j.a.run(name, done, args...); err != nil {
		return j.fail(err)
	}
	return nil
}

// op runs binding operation name off the loop: k gets its result, a failure ends the job.
func (j *cpJob) op(name string, k func(res any) error, args ...any) error {
	return j.opErr(name, func(res any, werr error) error {
		if werr != nil {
			return j.fail(werr)
		}
		return k(res)
	}, args...)
}

func then(k func() error) func(any) error { return func(any) error { return k() } }

// later runs work off the loop as op does an operation.
func (j *cpJob) later(work func() (any, error), k func(res any) error) error {
	if err := j.a.b.later(work, func(res any, werr error) error {
		if werr != nil {
			return j.fail(werr)
		}
		return k(res)
	}); err != nil {
		return j.fail(err)
	}
	return nil
}

// await is an await of v: what it settles to, a thenable adopted, on a later job.
func (j *cpJob) await(v js.Value, k func(res js.Value) error) error {
	r := j.a.r
	p, err := r.NewPendingPromise()
	if err == nil {
		err = r.ResolvePromise(p, v)
	}
	if err != nil {
		return j.fail(err)
	}
	onFulfilled, err := r.NewFunction("", func(c js.FunctionCall) (js.Value, error) { return js.Value{}, k(c.Argument(0)) })
	if err != nil {
		return err
	}
	onRejected, err := r.NewFunction("", func(c js.FunctionCall) (js.Value, error) { return js.Value{}, j.end(c.Argument(0), true) })
	if err != nil {
		return err
	}
	_, err = r.PromiseThen(p, onFulfilled, onRejected)
	return err
}

func (j *cpJob) statName() string {
	if j.o.dereference {
		return "stat"
	}
	return "lstat"
}

func (j *cpJob) paths(vs ...js.Value) ([]string, error) {
	out := make([]string, len(vs))
	for i, v := range vs {
		p, err := j.a.path(v)
		if err != nil {
			return nil, err
		}
		out[i] = p
	}
	return out, nil
}

// cp is cpFn.
func (j *cpJob) cp(src, dest js.Value) error {
	src, dest = src.Keep(), dest.Keep()
	done := func() error { return j.end(js.Value{}, false) }
	return j.checkPaths(src, dest, func(sst statVals, dst *statVals) error {
		return j.checkParentPaths(src, sst, dest, func() error { return j.checkParentDir(dst, src, dest, done) })
	}, done)
}

// checkPaths is cp.js's: the filter, then both stats and the refusals they make; skip when the
// filter says no.
func (j *cpJob) checkPaths(src, dest js.Value, k func(sst statVals, dst *statVals) error, skip func() error) error {
	if j.o.filter.IsUndefined() {
		return j.getStats(src, dest, k)
	}
	v, err := j.o.filter.Call(j.o.obj, src, dest)
	if err != nil {
		return j.fail(err)
	}
	return j.await(v, func(ok js.Value) error {
		if !ok.ToBoolean() {
			return skip()
		}
		return j.getStats(src, dest, k)
	})
}

func (j *cpJob) getStats(src, dest js.Value, k func(sst statVals, dst *statVals) error) error {
	ps, err := j.paths(src, dest)
	if err != nil {
		return j.fail(err)
	}
	name := j.statName()
	return j.op(name, func(res any) error {
		sst := res.(statVals)
		return j.opErr(name, func(res any, werr error) error {
			var dst *statVals
			switch {
			case werr == nil:
				d := res.(statVals)
				dst = &d
			case uvCodeOf(werr) != "ENOENT":
				return j.fail(werr)
			}
			if dst != nil {
				switch srcDir, destDir := isDir(sst), isDir(*dst); {
				case areIdentical(sst, *dst):
					return j.fail(cpError("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "src and dest cannot be the same"))
				case srcDir && !destDir:
					return j.fail(cpError("ERR_FS_CP_DIR_TO_NON_DIR", eisdir, "EISDIR", dest,
						"cannot overwrite non-directory ", dest, " with directory ", src))
				case !srcDir && destDir:
					return j.fail(cpError("ERR_FS_CP_NON_DIR_TO_DIR", enotdir, "ENOTDIR", dest,
						"cannot overwrite directory ", dest, " with non-directory ", src))
				}
			}
			if isDir(sst) {
				sub, err := j.s.isSrcSubdir(src, dest)
				if err == nil && sub {
					err = cpError("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "cannot copy ", src, " to a subdirectory of self ", dest)
				}
				if err != nil {
					return j.fail(err)
				}
			}
			return k(sst, dst)
		}, ps[1], true)
	}, ps[0], true)
}

// checkParentPaths is cp.js's: no ancestor of dest, up to src's parent or a root, is src.
func (j *cpJob) checkParentPaths(src js.Value, sst statVals, dest js.Value, k func() error) error {
	srcParent, err := j.s.resolveDir(src)
	if err != nil {
		return j.fail(err)
	}
	destParent, err := j.s.resolveDir(dest)
	if err != nil {
		return j.fail(err)
	}
	parsed, err := j.s.parse.Call(js.Value{}, destParent)
	if err != nil {
		return j.fail(err)
	}
	root, err := parsed.Get("root")
	if err != nil {
		return j.fail(err)
	}
	dp := destParent.String()
	if dp == srcParent.String() || root.IsString() && dp == root.String() {
		return k()
	}
	destParent = destParent.Keep()
	return j.opErr("stat", func(res any, werr error) error {
		switch {
		case werr != nil && uvCodeOf(werr) == "ENOENT":
			return k()
		case werr != nil:
			return j.fail(werr)
		case areIdentical(sst, res.(statVals)):
			return j.fail(cpError("ERR_FS_CP_EINVAL", einval, "EINVAL", dest, "cannot copy ", src, " to a subdirectory of self ", dest))
		}
		return j.checkParentPaths(src, sst, destParent, k)
	}, dp, true)
}

// checkParentDir makes dest's parent when it is missing.
func (j *cpJob) checkParentDir(dst *statVals, src, dest js.Value, k func() error) error {
	parent, err := j.s.dirname.Call(js.Value{}, dest)
	if err != nil {
		return j.fail(err)
	}
	pp, err := j.a.path(parent)
	if err != nil {
		return j.fail(err)
	}
	next := func(any) error { return j.getStatsForCopy(dst, src, dest, k) }
	return j.opErr("stat", func(_ any, werr error) error {
		switch {
		case werr == nil:
			return next(nil)
		case uvCodeOf(werr) != "ENOENT":
			return j.fail(werr)
		}
		return j.op("mkdir", next, pp, 0o777, true)
	}, pp, true)
}

func (j *cpJob) getStatsForCopy(dst *statVals, src, dest js.Value, k func() error) error {
	sp, err := j.a.path(src)
	if err != nil {
		return j.fail(err)
	}
	return j.op(j.statName(), func(res any) error {
		sst := res.(statVals)
		switch t := sst[1] & sIFMT; {
		case t == sIFDIR && j.o.recursive:
			return j.onDir(sst, dst, src, dest, k)
		case t == sIFDIR:
			return j.fail(cpError("ERR_FS_EISDIR", eisdir, "EISDIR", src, src, " is a directory (not copied)"))
		case t == sIFREG || t == sIFCHR || t == sIFBLK:
			return j.onFile(sst, dst, src, dest, k)
		case t == sIFLNK:
			return j.onLink(dst, src, dest, k)
		case t == sIFSOCK:
			return j.fail(cpError("ERR_FS_CP_SOCKET", einval, "EINVAL", dest, "cannot copy a socket file: ", dest))
		case t == sIFIFO:
			return j.fail(cpError("ERR_FS_CP_FIFO_PIPE", einval, "EINVAL", dest, "cannot copy a FIFO pipe: ", dest))
		}
		return j.fail(cpError("ERR_FS_CP_UNKNOWN", einval, "EINVAL", dest, "cannot copy an unknown file type: ", dest))
	}, sp, true)
}

func (j *cpJob) onFile(sst statVals, dst *statVals, src, dest js.Value, k func() error) error {
	switch {
	case dst == nil:
		return j.copyFile(sst, src, dest, k)
	case j.o.force:
		dp, err := j.a.path(dest)
		if err != nil {
			return j.fail(err)
		}
		return j.op("unlink", func(any) error { return j.copyFile(sst, src, dest, k) }, dp)
	case j.o.errorOnExist:
		return j.fail(cpError("ERR_FS_CP_EEXIST", eexist, "EEXIST", dest, dest, " already exists"))
	}
	return k()
}

// copyFile is _copyFile: the copy, then with preserveTimestamps src's times (dest made writable
// for them first), then src's mode.
func (j *cpJob) copyFile(sst statVals, src, dest js.Value, k func() error) error {
	ps, err := j.paths(src, dest)
	if err != nil {
		return j.fail(err)
	}
	sp, dp, mode := ps[0], ps[1], int(sst[1])
	setMode := func(any) error { return j.op("chmod", then(k), dp, mode) }
	return j.op("copyFile", func(any) error {
		if !j.o.preserveTimestamps {
			return setMode(nil)
		}
		times := func(any) error {
			return j.op("stat", func(res any) error {
				at, mt := statTimes(res.(statVals))
				return j.op("utimes", setMode, dp, at, mt)
			}, sp, true)
		}
		if mode&0o200 == 0 {
			return j.op("chmod", times, dp, mode|0o200)
		}
		return times(nil)
	}, sp, dp, j.o.mode)
}

func (j *cpJob) onDir(sst statVals, dst *statVals, src, dest js.Value, k func() error) error {
	if dst != nil {
		return j.copyDir(src, dest, k)
	}
	dp, err := j.a.path(dest)
	if err != nil {
		return j.fail(err)
	}
	mode := int(sst[1])
	return j.op("mkdir", func(any) error {
		return j.copyDir(src, dest, func() error { return j.op("chmod", then(k), dp, mode) })
	}, dp, 0o777, false)
}

// copyDir is a for await over opendir(src): its entries 32 at a time, the directory closed at
// the end.
func (j *cpJob) copyDir(src, dest js.Value, k func() error) error {
	sp, err := j.a.path(src)
	if err != nil {
		return j.fail(err)
	}
	b := j.a.b
	return j.later(func() (any, error) {
		h, err := b.openDir(sp)
		if err != nil {
			return nil, wrap(err, "opendir", sp)
		}
		return h, nil
	}, func(res any) error {
		h := res.(*nativeDir)
		j.dirs = append(j.dirs, h)
		return j.readDir(h, src, dest, k)
	})
}

func (j *cpJob) readDir(h *nativeDir, src, dest js.Value, k func() error) error {
	return j.later(func() (any, error) {
		ents, err := h.read(32)
		return ents, wrap(err, "readdir", "")
	}, func(res any) error {
		ents := res.([]iofs.DirEntry)
		if len(ents) > 0 {
			return j.entry(h, ents, src, dest, k)
		}
		j.dirs = slices.DeleteFunc(j.dirs, func(d *nativeDir) bool { return d == h })
		if err := h.close(); err != nil {
			return j.fail(wrap(err, "closedir", ""))
		}
		return k()
	})
}

func (j *cpJob) entry(h *nativeDir, ents []iofs.DirEntry, src, dest js.Value, k func() error) error {
	if len(ents) == 0 {
		return j.readDir(h, src, dest, k)
	}
	next := func() error { return j.entry(h, ents[1:], src, dest, k) }
	name, err := j.a.r.ToValue(ents[0].Name())
	if err != nil {
		return j.fail(err)
	}
	srcItem, err := j.s.join.Call(js.Value{}, src, name)
	if err != nil {
		return j.fail(err)
	}
	destItem, err := j.s.join.Call(js.Value{}, dest, name)
	if err != nil {
		return j.fail(err)
	}
	srcItem, destItem = srcItem.Keep(), destItem.Keep()
	return j.checkPaths(srcItem, destItem, func(_ statVals, dst *statVals) error {
		return j.getStatsForCopy(dst, srcItem, destItem, next)
	}, next)
}

func (j *cpJob) onLink(dst *statVals, src, dest js.Value, k func() error) error {
	a, s := j.a, j.s
	ps, err := j.paths(src, dest)
	if err != nil {
		return j.fail(err)
	}
	sp, dp := ps[0], ps[1]
	return j.op("readlink", func(res any) error {
		resolvedSrc, err := a.r.ToValue(res.(string))
		if err == nil && !j.o.verbatimSymlinks {
			resolvedSrc, err = s.absolute(src, resolvedSrc)
		}
		if err != nil {
			return j.fail(err)
		}
		target, err := a.validatedPath(resolvedSrc, "target")
		if err != nil {
			return j.fail(err)
		}
		link := func(any) error { return j.op("symlink", then(k), target, dp, js.Value{}) }
		if dst == nil {
			return link(nil)
		}
		resolvedSrc = resolvedSrc.Keep()
		return j.opErr("readlink", func(res any, werr error) error {
			if werr != nil {
				// dest is a file or a directory: the symlink rejects with EEXIST
				if code := uvCodeOf(werr); code == "EINVAL" || code == "UNKNOWN" {
					return link(nil)
				}
				return j.fail(werr)
			}
			resolvedDest, err := a.r.ToValue(res.(string))
			if err == nil {
				resolvedDest, err = s.absolute(dest, resolvedDest)
			}
			if err != nil {
				return j.fail(err)
			}
			sub, err := s.isSrcSubdir(resolvedSrc, resolvedDest)
			if err == nil && sub {
				err = cpError("ERR_FS_CP_EINVAL", einval, "EINVAL", dest,
					"cannot copy ", resolvedSrc, " to a subdirectory of self ", resolvedDest)
			}
			if err != nil {
				return j.fail(err)
			}
			resolvedDest = resolvedDest.Keep()
			return j.op("stat", func(res any) error {
				if isDir(res.(statVals)) {
					sub, err := s.isSrcSubdir(resolvedDest, resolvedSrc)
					if err == nil && sub {
						err = cpError("ERR_FS_CP_SYMLINK_TO_SUBDIRECTORY", einval, "EINVAL", dest,
							"cannot overwrite ", resolvedDest, " with ", resolvedSrc)
					}
					if err != nil {
						return j.fail(err)
					}
				}
				return j.op("unlink", link, dp)
			}, sp, true)
		}, dp)
	}, sp)
}
