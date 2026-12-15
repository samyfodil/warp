package fs

import (
	"slices"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// fs.cpSync, fs.cp and fs.promises.cp: node's lib/internal/fs/cp, cp-sync.js (cpsync.go) over the
// binding's cpSyncCheckPaths for the sync form, cp.js (cpasync.go) for the others. They call the
// functions node's take from fs, fs/promises and path, in the frames of node's functions, so the
// paths stay the values node passes along (a Buffer one as it was given).

// cpState is what cp takes from path, internal/errors and primordials, and the arrows of its own
// that only settle.
type cpState struct {
	join, resolve, dirname, isAbsolute, parse js.Value // path's
	sep                                       string
	codes, promiseAll                         js.Value // internal/errors' codes; SafePromiseAll
	syncFns, asyncFns                         *cpFsFns
	statMissing, existsOK, existsErr          js.Value // getStats' and pathExists' reactions to a stat
	cbOK, cbErr, onRejected                   js.Value // callbackify's reactions; callbackifyOnRejected
}

// cpFsFns are the functions cp-sync.js takes from fs, or cp.js from fs/promises, as it loads.
type cpFsFns struct {
	chmod, copyFile, lstat, mkdir, opendir, readlink, stat, symlink, unlink, utimes js.Value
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
		if s.codes, err = errorCodes(a.r); err != nil {
			return err
		}
		prim, err := builtin.Primordials(a.r)
		if err != nil {
			return err
		}
		if s.promiseAll, err = prim.Get("SafePromiseAll"); err != nil {
			return err
		}
		return a.cpReactions(s)
	}); err != nil {
		return nil, err
	}
	a.cp = s
	return s, nil
}

// cpFsFns is cp-sync.js's functions of fs (sync) or cp.js's of fs/promises.
func (a *api) cpFsFns(sync bool) (*cpFsFns, error) {
	s, err := a.cpFns()
	if err != nil {
		return nil, err
	}
	dst, from, suffix := &s.asyncFns, a.promises, ""
	if sync {
		dst, from, suffix = &s.syncFns, a.exports, "Sync"
	}
	if *dst != nil {
		return *dst, nil
	}
	f := &cpFsFns{}
	if err := a.r.Unscoped(func() error {
		for _, e := range []struct {
			dst  *js.Value
			name string
		}{{&f.chmod, "chmod"}, {&f.copyFile, "copyFile"}, {&f.lstat, "lstat"}, {&f.mkdir, "mkdir"},
			{&f.opendir, "opendir"}, {&f.readlink, "readlink"}, {&f.stat, "stat"}, {&f.symlink, "symlink"},
			{&f.unlink, "unlink"}, {&f.utimes, "utimes"}} {
			var err error
			if *e.dst, err = from.Get(e.name + suffix); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	*dst = f
	return f, nil
}

// cpReactions makes cp's arrows that only settle: getStats' and pathExists' reactions to a stat,
// and util.callbackify's.
func (a *api) cpReactions(s *cpState) error {
	r := a.r
	for _, f := range []struct {
		dst *js.Value
		fn  js.Func
	}{
		{&s.statMissing, func(c js.FunctionCall) (js.Value, error) {
			e := c.Argument(0)
			code, err := a.codeOf(e)
			if err != nil {
				return js.Value{}, err
			}
			if code == "ENOENT" {
				return a.null(), nil
			}
			return js.Value{}, r.Throw(e)
		}},
		{&s.existsOK, func(js.FunctionCall) (js.Value, error) { return r.Bool(true), nil }},
		{&s.existsErr, func(c js.FunctionCall) (js.Value, error) {
			e := c.Argument(0)
			code, err := a.codeOf(e)
			if err != nil || code == "ENOENT" {
				return r.Bool(false), err
			}
			p, err := r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			return p, r.RejectPromise(p, e)
		}},
		{&s.cbOK, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.nextTick(c.Argument(0), a.null(), c.Argument(1))
		}},
		{&s.cbErr, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, a.nextTick(s.onRejected, c.Argument(1), c.Argument(0))
		}},
	} {
		v, err := r.NewFunction("", f.fn)
		if err != nil {
			return err
		}
		*f.dst = v
	}
	var err error
	s.onRejected, err = a.framedFn(a.function, "callbackifyOnRejected", 2, sCallbackifyOnRejected, func(c js.FunctionCall) (js.Value, error) {
		reason, cb := c.Argument(0), c.Argument(1)
		if !reason.ToBoolean() {
			ctor, err := s.codes.Get("ERR_FALSY_VALUE_REJECTION")
			if err == nil {
				ctor, err = ctor.Get("HideStackFramesError")
			}
			if err == nil {
				reason, err = r.New(ctor, reason)
			}
			if err == nil {
				err = a.recapture(reason, s.onRejected)
			}
			if err != nil {
				return js.Value{}, err
			}
		}
		return cb.Call(js.Value{}, reason)
	})
	return err
}

// codeOf is err.code, "" for one that is no string.
func (a *api) codeOf(err js.Value) (string, error) {
	c, e := a.member(err, "code")
	if e != nil || !c.IsString() {
		return "", e
	}
	return c.String(), nil
}

// cpOptions is validateCpOptions: the defaults with options spread over them, each checked in
// node's order.
func (a *api) cpOptions(options js.Value) (js.Value, error) {
	o, err := a.options("dereference", false, "errorOnExist", false, "filter", js.Value{}, "force", true,
		"preserveTimestamps", false, "recursive", false, "verbatimSymlinks", false)()
	if err != nil || options.IsUndefined() {
		return o, err
	}
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	if o, err = a.spread(o, options); err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"dereference", "errorOnExist", "force", "preserveTimestamps", "recursive", "verbatimSymlinks"} {
		v, err := o.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateBoolean(a.r, v, "options."+name); err != nil {
			return js.Value{}, err
		}
	}
	mode, err := o.Get("mode")
	if err != nil {
		return js.Value{}, err
	}
	m := 0
	if !mode.IsNullish() { // getValidMode(mode, 'copyFile'), 0 for none
		if err := errors.ValidateIntegerIn(a.r, mode, "mode", 0, kMaximumCopyMode); err != nil {
			return js.Value{}, err
		}
		f, _ := mode.ToNumber()
		m = int(f)
	}
	if err := o.Set("mode", m); err != nil {
		return js.Value{}, err
	}
	dereference, err := o.Get("dereference")
	if err != nil {
		return js.Value{}, err
	}
	verbatim, err := o.Get("verbatimSymlinks")
	if err != nil {
		return js.Value{}, err
	}
	if dereference.ToBoolean() && verbatim.ToBoolean() {
		return js.Value{}, errors.Coded(a.r, "TypeError", "ERR_INCOMPATIBLE_OPTION_PAIR",
			`Option "dereference" cannot be used in combination with option "verbatimSymlinks"`)
	}
	filter, err := o.Get("filter")
	if err != nil {
		return js.Value{}, err
	}
	if !filter.IsUndefined() {
		if err := errors.ValidateFunction(a.r, filter, "options.filter"); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// cpArgs is cp's arguments as node takes them, from the options at the frame's site: the options,
// then src at srcAt and dest at destAt as getValidatedPath leaves them (a file URL its path, a
// string or Buffer as it is).
func (a *api) cpArgs(src, dest, options js.Value, srcAt, destAt fsite) (opts, s, d js.Value, err error) {
	if opts, err = a.cpOptions(options); err != nil {
		return js.Value{}, js.Value{}, js.Value{}, err
	}
	a.at(srcAt)
	if s, err = a.validatedPathValue(src, "src"); err != nil {
		return js.Value{}, js.Value{}, js.Value{}, err
	}
	a.at(destAt)
	if d, err = a.validatedPathValue(dest, "dest"); err != nil {
		return js.Value{}, js.Value{}, js.Value{}, err
	}
	return opts, s, d, nil
}

func (a *api) validatedPathValue(v js.Value, name string) (js.Value, error) {
	pv, err := a.toPathIfFileURL(v)
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.validatedPath(pv, name)
	return pv, err
}

// cpSync is fs.cpSync(src, dest[, options]).
func (a *api) cpSync(c js.FunctionCall) (js.Value, error) {
	opts, src, dest, err := a.cpArgs(c.Argument(0), c.Argument(1), c.Argument(2), sCpSyncSrc, sCpSyncDest)
	if err != nil {
		return js.Value{}, err
	}
	w, err := a.cpWalk(opts, true)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCpSyncFn)
	return js.Value{}, w.cpSyncFn(src, dest)
}

// cpAPI is fs.cp(src, dest[, options], callback): callbackify(cpFn) called with makeCallback's
// arrow over callback.
func (a *api) cpAPI(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(2), c.Argument(3)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	made, err := a.madeCallback(cb)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCpOptions)
	opts, src, dest, err := a.cpArgs(c.Argument(0), c.Argument(1), options, sCpSrc, sCpDest)
	if err != nil {
		return js.Value{}, err
	}
	w, err := a.cpWalk(opts, false)
	if err != nil {
		return js.Value{}, err
	}
	a.at(sCpFn)
	return js.Value{}, a.in(sCallbackified, js.Value{}, func() error {
		p, err := w.cpFn(src, dest)
		if err != nil {
			return err
		}
		return a.r.React(p, w.s.cbOK, w.s.cbErr, made)
	})
}

// madeCallback is makeCallback's arrow over cb, which calls cb in its frame.
func (a *api) madeCallback(cb js.Value) (js.Value, error) {
	cb = cb.Keep()
	return a.r.NewFunction("", func(c js.FunctionCall) (js.Value, error) {
		return inV(a, sMadeCallback, js.Value{}, func() (js.Value, error) { return cb.Call(js.Value{}, c.Arguments...) })
	})
}

// pCp is fs.promises.cp(src, dest[, options]), an async function returning cpFn's promise.
func (a *api) pCp(c js.FunctionCall) (js.Value, error) {
	return a.asyncFn(func() (js.Value, error) {
		opts, src, dest, err := a.cpArgs(c.Argument(0), c.Argument(1), c.Argument(2), sPCpSrc, sPCpDest)
		if err != nil {
			return js.Value{}, err
		}
		w, err := a.cpWalk(opts, false)
		if err != nil {
			return js.Value{}, err
		}
		a.at(sPCpFn)
		inner, err := w.cpFn(src, dest)
		if err != nil {
			return js.Value{}, err
		}
		p, err := a.r.NewPendingPromise()
		if err != nil {
			return js.Value{}, err
		}
		return p, a.r.ResolvePromise(p, inner)
	})
}

// cpWalk is one copy: cp-sync.js's functions, or cp.js's, over opts, validateCpOptions' object
// (the filter's receiver), which they read as they go.
type cpWalk struct {
	a    *api
	s    *cpState
	fns  *cpFsFns
	opts js.Value
}

func (a *api) cpWalk(opts js.Value, sync bool) (*cpWalk, error) {
	fns, err := a.cpFsFns(sync)
	if err != nil {
		return nil, err
	}
	if !sync {
		opts = opts.Keep()
	}
	return &cpWalk{a: a, s: a.cp, fns: fns, opts: opts}, nil
}

// flag is opts[name] as a condition.
func (w *cpWalk) flag(name string) (bool, error) {
	v, err := w.opts.Get(name)
	return v.ToBoolean(), err
}

// is is st[method](), a Stats' test.
func (w *cpWalk) is(st js.Value, method string) (bool, error) {
	v, err := w.a.invoke(st, method)
	return v.ToBoolean(), err
}

// isFile is srcStat.isFile() || srcStat.isCharacterDevice() || srcStat.isBlockDevice().
func (w *cpWalk) isFile(st js.Value) (bool, error) {
	for _, m := range []string{"isFile", "isCharacterDevice", "isBlockDevice"} {
		if ok, err := w.is(st, m); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// apply is fn(...args), a function cp took, called plainly.
func apply(fn js.Value, args ...js.Value) (js.Value, error) { return fn.Call(js.Value{}, args...) }

// absolute is the link target of the link at p as onLink takes it: resolve(dirname(p), target)
// unless isAbsolute(target), each call at its site.
func (w *cpWalk) absolute(p, target js.Value, isAbs, dirname, resolve fsite) (js.Value, error) {
	w.a.at(isAbs)
	abs, err := apply(w.s.isAbsolute, target)
	if err != nil || abs.ToBoolean() {
		return target, err
	}
	w.a.at(dirname)
	dir, err := apply(w.s.dirname, p)
	if err != nil {
		return js.Value{}, err
	}
	w.a.at(resolve)
	return apply(w.s.resolve, dir, target)
}

// isSrcSubdir is cp.js's: dest's resolved path, split at sep, begins with all of src's.
func (w *cpWalk) isSrcSubdir(src, dest js.Value) (bool, error) {
	return inV(w.a, sCpSubdirSrc, js.Value{}, func() (bool, error) {
		sp, err := w.pathParts(src)
		if err != nil {
			return false, err
		}
		w.a.at(sCpSubdirDest)
		dp, err := w.pathParts(dest)
		if err != nil {
			return false, err
		}
		for i, p := range sp {
			if i >= len(dp) || dp[i] != p {
				return false, nil
			}
		}
		return true, nil
	})
}

// pathParts is normalizePathToArray: resolve(p).split(sep) without the empty strings.
func (w *cpWalk) pathParts(p js.Value) ([]string, error) {
	return inV(w.a, sCpNormalize, js.Value{}, func() ([]string, error) {
		r, err := apply(w.s.resolve, p)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(strings.Split(r.String(), w.s.sep), func(x string) bool { return x == "" }), nil
	})
}

// areIdentical is cp.js's: the same ino and dev, both set.
func areIdentical(srcStat, destStat js.Value) (bool, error) {
	for _, k := range []string{"ino", "dev"} {
		d, err := destStat.Get(k)
		if err != nil || !d.ToBoolean() {
			return false, err
		}
	}
	for _, k := range []string{"ino", "dev"} {
		d, err := destStat.Get(k)
		if err != nil {
			return false, err
		}
		s, err := srcStat.Get(k)
		if err != nil || !d.StrictEquals(s) {
			return false, err
		}
	}
	return true, nil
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

// cpThrow throws cp's SystemError, new codes[code]({ message, path, syscall: 'cp', errno, code: uv
// }), its message the template of parts.
func (a *api) cpThrow(code string, errno int, uv string, path js.Value, parts ...any) error {
	msg, err := tmpl(parts...)
	if err != nil {
		return err
	}
	return errors.Throw(jsError(a.r, &systemError{code: code, ctx: []prop{{"message", msg}, {"path", path},
		{"syscall", "cp"}, {"errno", errno}, {"code", uv}}}))
}

// caughtCode is the code of what a catch gets of err, false when err is Go's own.
func (a *api) caughtCode(err error) (string, bool, error) {
	v, ok := caught(err)
	if !ok {
		return "", false, nil
	}
	code, cerr := a.codeOf(v)
	return code, true, cerr
}
