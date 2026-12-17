package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// statCall is the JS function stat(filename), _stat's first value.
func (l *cjsMod) statCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("stat", 251, 3, c.This, l.statFn, func() (err error) {
		out, err = l.statOf(c.Argument(0))
		return err
	})
	return out, err
}

// statOf is node's stat(filename): 0 for a file, 1 for a directory, else a negative errno, through
// statCache inside a top-level require.
func (l *cjsMod) statOf(filename js.Value) (js.Value, error) {
	if !filename.IsString() {
		return js.Value{}, l.assertion()
	}
	name := filename
	if isWindows {
		l.f.at("stat", 253, 19)
		var err error
		if name, err = l.m.path.ToNamespacedPath(filename); err != nil {
			return js.Value{}, err
		}
	}
	key := name.String()
	if l.statCache != nil {
		if rc, ok := l.statCache[key]; ok {
			return l.num(rc), nil
		}
	}
	l.f.at("stat", 258, 36)
	result, err := l.r.Call(l.internalModuleStat, l.fsBinding, l.fsBinding, name)
	if err != nil {
		return js.Value{}, err
	}
	if l.statCache != nil {
		if rc, err := result.ToNumber(); err == nil && rc >= 0 {
			l.statCache[key] = rc
		}
	}
	return result, nil
}

// callStat is _stat(p): stat in its frame, or what a program set Module._stat to.
func (l *cjsMod) callStat(p js.Value) (js.Value, error) {
	if l.stat.SameAs(l.statFn) {
		var out js.Value
		err := l.f.in("stat", 251, 3, func() (err error) {
			out, err = l.statOf(p)
			return err
		})
		return out, err
	}
	return l.r.Call(l.stat, js.Value{}, p)
}

// isNumber reports whether v is the number n (v === n).
func isNumber(v js.Value, n float64) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f == n
}

// tryFile is node's tryFile(requestPath, isMain): the real path of the file at requestPath (resolved
// only, with --preserve-symlinks[-main]), or undefined.
func (l *cjsMod) tryFile(requestPath js.Value, isMain bool) (js.Value, error) {
	const fn = "tryFile"
	return l.in(fn, 543, 14, func() (js.Value, error) {
		rc, err := l.callStat(requestPath)
		if err != nil || !isNumber(rc, 0) {
			return js.Value{}, err
		}
		flag := "--preserve-symlinks"
		if isMain {
			flag = "--preserve-symlinks-main"
		}
		if on, _ := builtin.OptionValue(flag).(bool); on {
			l.f.at(fn, 546, 17)
			p, err := l.m.path.ResolveValue(l.path, requestPath)
			return l.str(p), err
		}
		l.f.at(fn, 548, 10)
		return l.r.Call(l.toRealPath, js.Value{}, requestPath)
	})
}

// tryExtensions is node's tryExtensions(basePath, exts, isMain): the first file basePath with one of
// exts names, or false.
func (l *cjsMod) tryExtensions(basePath string, exts js.Value, isMain bool) (js.Value, error) {
	const fn = "tryExtensions"
	return l.in(fn, 558, 28, func() (js.Value, error) {
		base := l.str(basePath)
		for i := int64(0); ; i++ {
			l.f.at(fn, 558, 28)
			n, err := goutil.Get(l.r, exts, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			if f, err := n.ToNumber(); err != nil || !(float64(i) < f) {
				return l.bool(false), err
			}
			ext, err := goutil.Get(l.r, exts, l.num(float64(i)))
			if err != nil {
				return js.Value{}, err
			}
			p, err := goutil.Add(l.r, base, ext)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 559, 22)
			filename, err := l.tryFile(p, isMain)
			if err != nil {
				return js.Value{}, err
			}
			if filename.ToBoolean() {
				return filename, nil
			}
		}
	})
}

// findLongestRegisteredExtensionCall is the exported findLongestRegisteredExtension(filename).
func (l *cjsMod) findLongestRegisteredExtensionCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("findLongestRegisteredExtension", 573, 21, c.This, l.findExtFn, func() (err error) {
		out, err = l.findLongestExtension(c.Argument(0))
		return err
	})
	return out, err
}

// findLongestExtension is findLongestRegisteredExtension's body: the longest of filename's
// (possibly multi-dot) extensions Module._extensions has, else '.js'.
func (l *cjsMod) findLongestExtension(filename js.Value) (js.Value, error) {
	const fn = "findLongestRegisteredExtension"
	var name string
	if filename.IsString() {
		name = l.m.path.Basename(filename.String())
	} else {
		v, err := l.method(l.path, "basename", filename)
		if err != nil {
			return js.Value{}, err
		}
		name = v.String()
	}
	for start := 0; ; {
		i := strings.IndexByte(name[start:], '.')
		if i < 0 {
			break
		}
		index := start + i
		start = index + 1
		if index == 0 {
			continue
		}
		ext := l.str(name[index:])
		l.f.at(fn, 581, 16)
		exts, err := l.module.GetProp(l.kExtensions)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 581, 27)
		handler, err := goutil.Get(l.r, exts, ext)
		if err != nil {
			return js.Value{}, err
		}
		if handler.ToBoolean() {
			return ext, nil
		}
	}
	return l.str(".js"), nil
}

// trySelfParentPath is node's trySelfParentPath(parent): parent's filename, or the working directory
// for the REPL and --require, else false or undefined.
func (l *cjsMod) trySelfParentPath(parent js.Value) (js.Value, error) {
	const fn = "trySelfParentPath"
	return l.in(fn, 593, 14, func() (js.Value, error) {
		if !parent.ToBoolean() {
			return l.bool(false), nil
		}
		filename, err := l.get(parent, l.kFilename)
		if err != nil || filename.ToBoolean() {
			return filename, err
		}
		l.f.at(fn, 595, 21)
		id, err := l.get(parent, l.kID)
		if err != nil {
			return js.Value{}, err
		}
		if !isString(id, "<repl>") {
			l.f.at(fn, 595, 45)
			if id, err = l.get(parent, l.kID); err != nil {
				return js.Value{}, err
			}
			if !isString(id, "internal/preload") {
				return js.Value{}, nil
			}
		}
		l.f.at(fn, 597, 22)
		cwd, err := l.method(l.process, "cwd")
		if err != nil {
			if _, ok := thrown(err); ok {
				return l.bool(false), nil
			}
			return js.Value{}, err
		}
		l.f.at(fn, 597, 35)
		sep, err := l.path.Get("sep")
		if err != nil {
			if _, ok := thrown(err); ok {
				return l.bool(false), nil
			}
			return js.Value{}, err
		}
		return goutil.Add(l.r, cwd, sep)
	})
}

// isString reports whether v is the string s (v === s).
func isString(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// esmResolve is internal/modules/esm/resolve's export name.
func (l *cjsMod) esmResolve(name string) (js.Value, error) {
	resolve, err := builtin.Require(l.r, "internal/modules/esm/resolve")
	if err != nil {
		return js.Value{}, err
	}
	return resolve.Get(name)
}

// pkgField is pkg.data[name] of a package.json reader's result, strict.
func (l *cjsMod) pkgField(pkg js.Value, name string, dataCol, col int, fn string, line int) (js.Value, error) {
	l.f.at(fn, line, dataCol)
	data, err := goutil.Get(l.r, pkg, l.str("data"))
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, line, col)
	return goutil.Get(l.r, data, l.str(name))
}

// trySelf is node's trySelf(parentPath, request, conditions): request resolved through the exports
// of the package parentPath is in, when it names that package, else false.
func (l *cjsMod) trySelf(parentPath, request, conditions js.Value) (js.Value, error) {
	const fn = "trySelf"
	return l.in(fn, 612, 33, func() (js.Value, error) {
		r := l.r
		if !parentPath.ToBoolean() {
			return l.bool(false), nil
		}
		pkg, err := l.method(l.pjson, "getNearestParentPackageJSON", parentPath)
		if err != nil {
			return js.Value{}, err
		}
		if pkg.IsNullish() {
			return l.bool(false), nil
		}
		exports, err := l.pkgField(pkg, "exports", 10, 16, fn, 613)
		if err != nil || exports.IsUndefined() {
			return l.bool(false), err
		}
		name, err := l.pkgField(pkg, "name", 46, 51, fn, 613)
		if err != nil || name.IsUndefined() {
			return l.bool(false), err
		}
		if name, err = l.pkgField(pkg, "name", 23, 28, fn, 618); err != nil {
			return js.Value{}, err
		}
		var expansion js.Value
		if request.StrictEquals(name) {
			expansion = l.str(".")
		} else {
			if name, err = l.pkgField(pkg, "name", 56, 61, fn, 620); err != nil {
				return js.Value{}, err
			}
			prefix, err := goutil.Add(r, l.str(""), name)
			if err != nil {
				return js.Value{}, err
			}
			if prefix, err = goutil.Add(r, prefix, l.str("/")); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 620, 14)
			starts, err := l.primordial("StringPrototypeStartsWith", request, prefix)
			if err != nil {
				return js.Value{}, err
			}
			if !starts.ToBoolean() {
				return l.bool(false), nil
			}
			if name, err = l.pkgField(pkg, "name", 57, 62, fn, 621); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 621, 67)
			n, err := goutil.Get(r, name, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 621, 23)
			rest, err := l.primordial("StringPrototypeSlice", request, n)
			if err != nil {
				return js.Value{}, err
			}
			if expansion, err = goutil.Add(r, l.str("."), rest); err != nil {
				return js.Value{}, err
			}
		}
		out, err := l.selfExports(pkg, expansion, parentPath, conditions)
		if err == nil {
			return out, nil
		}
		e, ok := thrown(err)
		if !ok {
			return js.Value{}, err
		}
		l.f.at(fn, 632, 11)
		code, cerr := goutil.Get(r, e, l.str("code"))
		if cerr != nil {
			return js.Value{}, cerr
		}
		if !isString(code, "ERR_MODULE_NOT_FOUND") {
			return js.Value{}, err
		}
		l.f.at(fn, 633, 47)
		pkgPath, perr := goutil.Get(r, pkg, l.str("path"))
		if perr != nil {
			return js.Value{}, perr
		}
		l.f.at(fn, 633, 13)
		return js.Value{}, l.throwEsmNotFound(request, pkgPath)
	})
}

// selfExports is trySelf's try: finalizeEsmResolution(packageExportsResolve(...)).
func (l *cjsMod) selfExports(pkg, expansion, parentPath, conditions js.Value) (js.Value, error) {
	const fn = "trySelf"
	r := l.r
	l.f.at(fn, 627, 39)
	resolve, err := builtin.Require(r, "internal/modules/esm/resolve")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 627, 11)
	exportsResolve, err := resolve.Get("packageExportsResolve")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 629, 25)
	pkgPath, err := goutil.Get(r, pkg, l.str("path"))
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 629, 7)
	pkgURL, err := r.Call(l.pathToFileURL, js.Value{}, pkgPath)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 629, 47)
	data, err := goutil.Get(r, pkg, l.str("data"))
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 630, 7)
	parentURL, err := r.Call(l.pathToFileURL, js.Value{}, parentPath)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 628, 34)
	resolved, err := r.Call(exportsResolve, js.Value{}, pkgURL, expansion, data, parentURL, conditions)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 630, 63)
	if pkgPath, err = goutil.Get(r, pkg, l.str("path")); err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 628, 12)
	return l.finalizeEsmResolution(resolved, parentPath, pkgPath)
}

// exportsPattern is node's EXPORTS_PATTERN, /^((?:@[^/\\%]+\/)?[^./\\%][^/\\%]*)(\/.*)?$/, on s: the
// package name a request names, and the subpath after it.
func exportsPattern(s string) (name, expansion string, ok bool) {
	stop := func(b byte) bool { return b == '/' || b == '\\' || b == '%' }
	rest := func(i int) (string, string, bool) {
		if i == len(s) {
			return s, "", true
		}
		if s[i] != '/' {
			return "", "", false
		}
		for j := i; j < len(s); j++ {
			switch {
			case s[j] == '\n' || s[j] == '\r':
				return "", "", false
			case s[j] == 0xE2 && j+2 < len(s) && s[j+1] == 0x80 && (s[j+2] == 0xA8 || s[j+2] == 0xA9):
				return "", "", false
			}
		}
		return s[:i], s[i:], true
	}
	unscoped := func(i int) (string, string, bool) {
		if i >= len(s) || s[i] == '.' || stop(s[i]) {
			return "", "", false
		}
		j := i + 1
		for j < len(s) && !stop(s[j]) {
			j++
		}
		return rest(j)
	}
	if len(s) > 0 && s[0] == '@' {
		j := 1
		for j < len(s) && !stop(s[j]) {
			j++
		}
		if j > 1 && j < len(s) && s[j] == '/' {
			if name, expansion, ok := unscoped(j + 1); ok {
				return name, expansion, true
			}
		}
	}
	return unscoped(0)
}

// resolveExports is node's resolveExports(nmPath, request, conditions): request, a package name and
// subpath, resolved through the exports of that package in nmPath, else undefined.
func (l *cjsMod) resolveExports(nmPath, request, conditions js.Value) (js.Value, error) {
	const fn = "resolveExports"
	return l.in(fn, 654, 5, func() (js.Value, error) {
		r := l.r
		s, err := request.ToString()
		if err != nil {
			return js.Value{}, err
		}
		name, expansion, ok := exportsPattern(s)
		if !ok || name == "" {
			return js.Value{}, nil
		}
		l.f.at(fn, 656, 24)
		pkgPath, err := l.m.path.ResolveValue(l.path, nmPath, name)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 657, 15)
		pkg, err := r.Call(l.readPackage, js.Value{}, l.str(pkgPath))
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 658, 11)
		exists, err := goutil.Get(r, pkg, l.str("exists"))
		if err != nil || !exists.ToBoolean() {
			return js.Value{}, err
		}
		l.f.at(fn, 658, 25)
		exports, err := goutil.Get(r, pkg, l.str("exports"))
		if err != nil || exports.IsNullish() {
			return js.Value{}, err
		}
		jsonPath := l.str(pkgPath + "/package.json")
		out, err := l.packageExports(jsonPath, expansion, pkg, conditions, l.str(pkgPath))
		if err == nil {
			return out, nil
		}
		e, ok := thrown(err)
		if !ok {
			return js.Value{}, err
		}
		l.f.at(fn, 665, 13)
		code, cerr := goutil.Get(r, e, l.str("code"))
		if cerr != nil {
			return js.Value{}, cerr
		}
		if !isString(code, "ERR_MODULE_NOT_FOUND") {
			return js.Value{}, err
		}
		l.f.at(fn, 666, 15)
		return js.Value{}, l.throwEsmNotFound(request, jsonPath)
	})
}

// packageExports is resolveExports' try: finalizeEsmResolution(packageExportsResolve(...)).
func (l *cjsMod) packageExports(jsonPath js.Value, expansion string, pkg, conditions, pkgPath js.Value) (js.Value, error) {
	const fn = "resolveExports"
	r := l.r
	l.f.at(fn, 660, 41)
	exportsResolve, err := l.esmResolve("packageExportsResolve")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 662, 9)
	url, err := r.Call(l.pathToFileURL, js.Value{}, jsonPath)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 661, 36)
	resolved, err := r.Call(exportsResolve, js.Value{}, url, l.str("."+expansion), pkg, l.m.null, conditions)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 661, 14)
	return l.finalizeEsmResolution(resolved, l.m.null, pkgPath)
}

// getDefaultExtensions is node's getDefaultExtensions(): Module._extensions' keys, but for the
// built-in TypeScript loaders, which an extensionless request does not try.
func (l *cjsMod) getDefaultExtensions() (js.Value, error) {
	const fn = "getDefaultExtensions"
	return l.in(fn, 675, 38, func() (js.Value, error) {
		r := l.r
		exts, err := l.module.GetProp(l.kExtensions)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 675, 20)
		keys, err := l.primordial("ObjectKeys", exts)
		if err != nil {
			return js.Value{}, err
		}
		ts, _ := builtin.OptionValue("--experimental-strip-types").(bool)
		requireModule, _ := builtin.OptionValue("--experimental-require-module").(bool)
		drop := map[string]js.Value{}
		if ts {
			drop[".ts"], drop[".cts"] = l.loadTSFn, l.loadCTSFn
			if requireModule {
				drop[".mts"] = l.loadMTSFn
			}
		}
		if len(drop) == 0 {
			return keys, nil
		}
		n, err := keys.Length()
		if err != nil {
			return js.Value{}, err
		}
		kept := make([]js.Value, 0, n)
		for i := int64(0); i < n; i++ {
			ext, err := keys.GetIndex(i)
			if err != nil {
				return js.Value{}, err
			}
			if builtinLoader, ok := drop[ext.String()]; ok && ext.IsString() {
				exts, err := l.module.GetProp(l.kExtensions)
				if err != nil {
					return js.Value{}, err
				}
				handler, err := goutil.Get(r, exts, ext)
				if err != nil {
					return js.Value{}, err
				}
				if handler.SameAs(builtinLoader) {
					continue
				}
			}
			kept = append(kept, ext)
		}
		return r.NewArray(kept...)
	})
}

// trailingSlash is _findPath's: request ends in a slash, or is or ends in a . or .. segment.
func trailingSlash(request string) bool {
	n := len(request)
	if n == 0 {
		return false
	}
	switch request[n-1] {
	case '/':
		return true
	case '.':
		if n == 1 || request[n-2] == '/' {
			return true
		}
		return request[n-2] == '.' && (n == 2 || request[n-3] == '/')
	}
	return false
}

// isRelative is node's isRelative(path): ., .., or a path starting ./ or ../ (or .\ on Windows,
// ..\ everywhere).
func isRelative(p string) bool {
	if len(p) == 0 || p[0] != '.' {
		return false
	}
	return len(p) == 1 || p == ".." || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") ||
		isWindows && strings.HasPrefix(p, ".\\") || strings.HasPrefix(p, "..\\")
}

// findPath is Module._findPath(request, paths, isMain, conditions = getCjsConditions()): the file
// request names in one of paths, or false.
func (l *cjsMod) findPath(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._findPath, anonymous
	return l.call(fn, 705, 66, c, l.findPathFn, func() (js.Value, error) {
		r := l.r
		request, paths, isMain, conditions := c.Argument(0), c.Argument(1), c.Argument(2).ToBoolean(), c.Argument(3)
		if conditions.IsUndefined() {
			var err error
			if conditions, err = r.Call(l.getCjsConditions, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 706, 32)
		var absolute bool
		if request.IsString() {
			absolute = l.m.path.IsAbsolute(request.String())
		} else {
			v, err := l.method(l.path, "isAbsolute", request)
			if err != nil {
				return js.Value{}, err
			}
			absolute = v.ToBoolean()
		}
		if absolute {
			var err error
			if paths, err = r.NewArray(l.str("")); err != nil {
				return js.Value{}, err
			}
		} else {
			if !paths.ToBoolean() {
				return l.bool(false), nil
			}
			l.f.at(fn, 709, 30)
			n, err := goutil.Get(r, paths, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			if isNumber(n, 0) {
				return l.bool(false), nil
			}
		}
		key, err := goutil.Add(r, request, l.str("\x00"))
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 713, 39)
		joined, err := l.primordial("ArrayPrototypeJoin", paths, l.str("\x00"))
		if err != nil {
			return js.Value{}, err
		}
		if key, err = goutil.Add(r, key, joined); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 714, 24)
		pathCache, err := l.module.GetProp(l.kPathCache)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 714, 34)
		entry, err := goutil.Get(r, pathCache, key)
		if err != nil || entry.ToBoolean() {
			return entry, err
		}
		req := request.String()
		slash := trailingSlash(req)
		insidePath := true
		if isRelative(req) {
			if strings.HasPrefix(l.m.path.Normalize(req), "..") {
				insidePath = false
			}
		}
		var exts js.Value
		defaults := func(line, col int) error {
			if exts.IsUndefined() {
				l.f.at(fn, line, col)
				var err error
				exts, err = l.getDefaultExtensions()
				return err
			}
			return nil
		}
		for i := int64(0); ; i++ {
			l.f.at(fn, 742, 29)
			n, err := goutil.Get(r, paths, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			if f, err := n.ToNumber(); err != nil || !(float64(i) < f) {
				return l.bool(false), err
			}
			l.f.at(fn, 744, 26)
			curPath, err := goutil.Get(r, paths, l.num(float64(i)))
			if err != nil {
				return js.Value{}, err
			}
			if !curPath.IsString() {
				l.f.at(fn, 746, 13)
				return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_TYPE", "paths", "array of strings", paths)
			}
			if insidePath && curPath.String() != "" {
				l.f.at(fn, 748, 34)
				rc, err := l.callStat(curPath)
				if err != nil {
					return js.Value{}, err
				}
				if f, err := rc.ToNumber(); err != nil {
					return js.Value{}, err
				} else if f < 1 {
					continue
				}
			}
			if !absolute {
				l.f.at(fn, 753, 31)
				resolved, err := l.resolveExports(curPath, request, conditions)
				if err != nil {
					return js.Value{}, err
				}
				if resolved.ToBoolean() {
					return resolved, nil
				}
			}
			l.f.at(fn, 759, 27)
			basePath, err := l.m.path.Resolve(curPath.String(), req)
			if err != nil {
				return js.Value{}, err
			}
			base := l.str(basePath)
			l.f.at(fn, 762, 16)
			rc, err := l.callStat(base)
			if err != nil {
				return js.Value{}, err
			}
			var filename js.Value
			if !slash {
				if isNumber(rc, 0) {
					flag, resolveLine, resolveCol, realLine, realCol := "--preserve-symlinks", 767, 29, 769, 24
					if isMain {
						flag, resolveLine, resolveCol, realLine, realCol = "--preserve-symlinks-main", 780, 27, 782, 22
					}
					if on, _ := builtin.OptionValue(flag).(bool); on {
						l.f.at(fn, resolveLine, resolveCol)
						p, err := l.m.path.Resolve(basePath)
						if err != nil {
							return js.Value{}, err
						}
						filename = l.str(p)
					} else {
						l.f.at(fn, realLine, realCol)
						if filename, err = r.Call(l.toRealPath, js.Value{}, base); err != nil {
							return js.Value{}, err
						}
					}
				}
				if !filename.ToBoolean() {
					if err := defaults(789, 18); err != nil {
						return js.Value{}, err
					}
					l.f.at(fn, 791, 20)
					if filename, err = l.tryExtensions(basePath, exts, isMain); err != nil {
						return js.Value{}, err
					}
				}
			}
			if !filename.ToBoolean() && isNumber(rc, 1) {
				if err := defaults(798, 16); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 800, 18)
				if filename, err = l.tryPackage(basePath, exts, isMain, request); err != nil {
					return js.Value{}, err
				}
			}
			if filename.ToBoolean() {
				l.f.at(fn, 804, 14)
				pathCache, err := l.module.GetProp(l.kPathCache)
				if err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 804, 35)
				if err := goutil.Set(r, pathCache, key, filename); err != nil {
					return js.Value{}, err
				}
				return filename, nil
			}
			if l.shouldReport() {
				extensions := []js.Value{l.str("")}
				if !exts.IsUndefined() {
					n, err := exts.Length()
					if err != nil {
						return js.Value{}, err
					}
					for j := int64(0); j < n; j++ {
						e, err := exts.GetIndex(j)
						if err != nil {
							return js.Value{}, err
						}
						extensions = append(extensions, e)
					}
				}
				l.f.at(fn, 812, 5)
				if err := l.reportNotFound(basePath, extensions); err != nil {
					return js.Value{}, err
				}
			}
		}
	})
}

// tryPackage is node's tryPackage(requestPath, exts, isMain, originalPath): the file of the package
// at requestPath, its main or its index.
func (l *cjsMod) tryPackage(requestPath string, exts js.Value, isMain bool, originalPath js.Value) (js.Value, error) {
	const fn = "tryPackage"
	return l.in(fn, 501, 36, func() (js.Value, error) {
		r := l.r
		res, err := r.Call(l.readPackage, js.Value{}, l.str(requestPath))
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 501, 9)
		pkg, err := goutil.Destructure(r, res, "main", "_readPackage(...)")
		if err != nil {
			return js.Value{}, err
		}
		pjsonPath, err := res.Get("pjsonPath")
		if err != nil {
			return js.Value{}, err
		}
		index := func(dir string, line, resolveCol, tryCol int) (js.Value, error) {
			l.f.at(fn, line, resolveCol)
			p, err := l.m.path.Resolve(dir, "index")
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, line, tryCol)
			return l.tryExtensions(p, exts, isMain)
		}
		if !pkg.ToBoolean() {
			return index(requestPath, 504, 31, 12)
		}
		l.f.at(fn, 507, 25)
		filename, err := l.m.path.ResolveValue(l.path, l.str(requestPath), pkg.String())
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 508, 16)
		actual, err := l.tryFile(l.str(filename), isMain)
		if err != nil {
			return js.Value{}, err
		}
		if !actual.ToBoolean() {
			l.f.at(fn, 509, 5)
			if actual, err = l.tryExtensions(filename, exts, isMain); err != nil {
				return js.Value{}, err
			}
		}
		if !actual.ToBoolean() {
			if actual, err = index(filename, 510, 24, 5); err != nil {
				return js.Value{}, err
			}
		}
		if !(actual.IsBool() && !actual.ToBoolean()) {
			return actual, nil
		}
		if actual, err = index(requestPath, 512, 33, 14); err != nil {
			return js.Value{}, err
		}
		if !actual.ToBoolean() {
			l.f.at(fn, 515, 19)
			msg := "Cannot find module '" + filename + "'. Please verify that the package.json has a valid \"main\" entry"
			e, err := r.NewError("Error", msg)
			if err != nil {
				return js.Value{}, err
			}
			for _, p := range []struct {
				name string
				col  int
				v    js.Value
			}{{"code", 16, l.str("MODULE_NOT_FOUND")}, {"path", 16, pjsonPath}, {"requestPath", 23, originalPath}} {
				if err := e.Set(p.name, p.v); err != nil {
					return js.Value{}, err
				}
			}
			l.f.at(fn, 523, 7)
			return js.Value{}, r.Throw(e)
		}
		pkgText, err := pkg.ToString()
		if err != nil {
			return js.Value{}, err
		}
		pjsonText, err := pjsonPath.ToString()
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 525, 15)
		msg := "Invalid 'main' field in '" + pjsonText + "' of '" + pkgText + "'. Please either fix that or report it to the module author"
		if _, err := l.method(l.process, "emitWarning", l.str(msg), l.str("DeprecationWarning"), l.str("DEP0128")); err != nil {
			return js.Value{}, err
		}
		return actual, nil
	})
}

// nodeModulePaths is Module._nodeModulePaths(from): the node_modules directories from looks in,
// from its own up to the root's.
func (l *cjsMod) nodeModulePaths(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._nodeModulePaths, anonymous
	line := 880
	if isWindows {
		line = 828
	}
	return l.call(fn, line, 17, c, l.nodeModulePathsFn, func() (js.Value, error) {
		from, err := l.m.path.ResolveValue(l.path, c.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		var paths []string
		if isWindows {
			paths = windowsNodeModulePaths(from)
		} else {
			paths = posixNodeModulePaths(from)
		}
		vs := make([]js.Value, len(paths))
		for i, p := range paths {
			vs[i] = l.str(p)
		}
		return l.r.NewArray(vs...)
	})
}

// nmChars is node_modules, reversed.
const nmChars = "seludom_edon"

// nodeModulePathsOf is the walk of _nodeModulePaths up from, an absolute path: at each separator
// (isSep), what precedes it + suffix, unless the segment after it is node_modules.
func nodeModulePathsOf(from string, isSep func(byte) bool, suffix string) []string {
	var paths []string
	for i, p, last := len(from)-1, 0, len(from); i >= 0; i-- {
		code := from[i]
		if isSep(code) {
			if p != len(nmChars) {
				paths = append(paths, from[:last]+suffix)
			}
			last, p = i, 0
		} else if p != -1 {
			if p < len(nmChars) && nmChars[p] == code {
				p++
			} else {
				p = -1
			}
		}
	}
	return paths
}

func posixNodeModulePaths(from string) []string {
	if from == "/" {
		return []string{"/node_modules"}
	}
	return append(nodeModulePathsOf(from, func(b byte) bool { return b == '/' }, "/node_modules"), "/node_modules")
}

func windowsNodeModulePaths(from string) []string {
	if n := len(from); n >= 2 && from[n-1] == '\\' && from[n-2] == ':' {
		return []string{from + "node_modules"}
	}
	return nodeModulePathsOf(from, func(b byte) bool { return b == '\\' || b == '/' || b == ':' }, "\\node_modules")
}

// charAt is String(v).charAt(i) for a string in Go, else the primordial's.
func (l *cjsMod) charAt(v js.Value, i int) (string, error) {
	if v.IsString() {
		s := v.String()
		if i < len(s) && s[i] < 0x80 {
			return s[i : i+1], nil
		}
		if i >= len(s) {
			return "", nil
		}
	}
	c, err := l.primordial("StringPrototypeCharAt", v, l.num(float64(i)))
	if err != nil {
		return "", err
	}
	return c.String(), nil
}

// resolveLookupPaths is Module._resolveLookupPaths(request, parent): null for a builtin, the
// node_modules paths for a package request, else parent's directory (or '.').
func (l *cjsMod) resolveLookupPaths(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._resolveLookupPaths, anonymous
	return l.call(fn, 925, 21, c, l.resolveLookupPathsFn, func() (js.Value, error) {
		r := l.r
		request, parent := c.Argument(0), c.Argument(1)
		builtinID, err := l.method(l.builtinModule, "normalizeRequirableId", request)
		if err != nil {
			return js.Value{}, err
		}
		if builtinID.ToBoolean() {
			if l.debug.On() {
				l.f.at(fn, 926, 5)
				if err := l.debug.Log(l.str("looking for %j in []"), request); err != nil {
					return js.Value{}, err
				}
			}
			return l.m.null, nil
		}
		l.f.at(fn, 931, 7)
		first, err := l.charAt(request, 0)
		if err != nil {
			return js.Value{}, err
		}
		bare := first != "."
		if !bare {
			n, err := request.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			if f, _ := n.ToNumber(); f > 1 {
				second, err := l.charAt(request, 1)
				if err != nil {
					return js.Value{}, err
				}
				bare = second != "." && second != "/" && (!isWindows || second != "\\")
			}
		}
		if bare {
			l.f.at(fn, 939, 15)
			own, err := parent.Get("paths")
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 939, 22)
			n, err := own.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			paths := l.modulePaths
			if n.ToBoolean() {
				l.f.at(fn, 940, 15)
				if paths, err = l.primordial("ArrayPrototypeSlice", l.modulePaths); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 941, 41)
				if own, err = goutil.Get(r, parent, l.str("paths")); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 941, 7)
				if _, err := l.primordial("ArrayPrototypeUnshiftApply", paths, own); err != nil {
					return js.Value{}, err
				}
			}
			if l.debug.On() {
				l.f.at(fn, 946, 5)
				if err := l.debug.Log(l.str("looking for %j in %j"), request, paths); err != nil {
					return js.Value{}, err
				}
			}
			l.f.at(fn, 947, 18)
			length, err := paths.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			if f, _ := length.ToNumber(); f > 0 {
				return paths, nil
			}
			return l.m.null, nil
		}
		main := !parent.ToBoolean()
		if !main {
			l.f.at(fn, 951, 26)
			id, err := l.get(parent, l.kID)
			if err != nil {
				return js.Value{}, err
			}
			main = !id.ToBoolean()
			if !main {
				l.f.at(fn, 951, 40)
				filename, err := l.get(parent, l.kFilename)
				if err != nil {
					return js.Value{}, err
				}
				main = !filename.ToBoolean()
			}
		}
		if main {
			mainPaths, err := r.NewArray(l.str("."))
			if err != nil {
				return js.Value{}, err
			}
			if l.debug.On() {
				l.f.at(fn, 956, 5)
				if err := l.debug.Log(l.str("looking for %j in %j"), request, mainPaths); err != nil {
					return js.Value{}, err
				}
			}
			return mainPaths, nil
		}
		l.f.at(fn, 960, 46)
		id, err := l.get(parent, l.kID)
		if err != nil {
			return js.Value{}, err
		}
		if l.debug.On() {
			l.f.at(fn, 960, 3)
			if err := l.debug.Log(l.str("RELATIVE: requested: %s from parent.id %s"), request, id); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 962, 42)
		filename, err := l.get(parent, l.kFilename)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 962, 27)
		dir, err := l.dirname(filename)
		if err != nil {
			return js.Value{}, err
		}
		parentDir, err := r.NewArray(dir)
		if err != nil {
			return js.Value{}, err
		}
		if l.debug.On() {
			l.f.at(fn, 963, 3)
			if err := l.debug.Log(l.str("looking for %j"), parentDir); err != nil {
				return js.Value{}, err
			}
		}
		return parentDir, nil
	})
}

// resolveFilename is Module._resolveFilename(request, parent, isMain, options): the file (or
// builtin id) request names for parent, through its imports, its own package's exports, then the
// lookup paths; else MODULE_NOT_FOUND with the require stack.
func (l *cjsMod) resolveFilename(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._resolveFilename, anonymous
	return l.call(fn, 1323, 21, c, l.resolveFilenameFn, func() (js.Value, error) {
		r := l.r
		request, parent, isMain, options := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
		builtinID, err := l.method(l.builtinModule, "normalizeRequirableId", request)
		if err != nil {
			return js.Value{}, err
		}
		if builtinID.ToBoolean() {
			return request, nil
		}
		l.f.at(fn, 1326, 30)
		conditions, err := options.Get("conditions")
		if err != nil {
			return js.Value{}, err
		}
		if !conditions.ToBoolean() {
			l.f.at(fn, 1326, 47)
			if conditions, err = r.Call(l.getCjsConditions, js.Value{}); err != nil {
				return js.Value{}, err
			}
		}
		lookup := func(line, col int, parent js.Value) (js.Value, error) {
			l.f.at(fn, line, col)
			return l.method(l.module, "_resolveLookupPaths", request, parent)
		}
		var paths js.Value
		if options.IsObject() && !options.IsFunction() {
			l.f.at(fn, 1331, 30)
			optPaths, err := options.Get("paths")
			if err != nil {
				return js.Value{}, err
			}
			switch {
			case optPaths.IsArray():
				rel := request.IsString() && isRelative(request.String())
				if !request.IsString() {
					s, err := request.ToString()
					if err != nil {
						return js.Value{}, err
					}
					rel = isRelative(s)
				}
				if rel {
					l.f.at(fn, 1333, 25)
					if paths, err = options.Get("paths"); err != nil {
						return js.Value{}, err
					}
					break
				}
				if paths, err = l.pathsFromOptions(request, options); err != nil {
					return js.Value{}, err
				}
			case optPaths.IsUndefined():
				if paths, err = lookup(1352, 22, parent); err != nil {
					return js.Value{}, err
				}
			default:
				l.f.at(fn, 1354, 48)
				if optPaths, err = options.Get("paths"); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1354, 13)
				return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "options.paths", optPaths)
			}
		} else if paths, err = lookup(1357, 20, parent); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1360, 14)
		first, err := goutil.Get(r, request, l.str("0"))
		if err != nil {
			return js.Value{}, err
		}
		if isString(first, "#") {
			out, done, err := l.resolveImports(request, parent, conditions)
			if err != nil || done {
				return out, err
			}
		}
		l.f.at(fn, 1381, 22)
		parentPath, err := l.trySelfParentPath(parent)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1382, 24)
		self, err := l.trySelf(parentPath, request, conditions)
		if err != nil {
			return js.Value{}, err
		}
		if self.ToBoolean() {
			key, err := goutil.Add(r, request, l.str("\x00"))
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1385, 17)
			n, err := goutil.Get(r, paths, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			var tail js.Value
			if isNumber(n, 1) {
				l.f.at(fn, 1385, 37)
				tail, err = goutil.Get(r, paths, l.num(0))
			} else {
				l.f.at(fn, 1385, 43)
				tail, err = l.primordial("ArrayPrototypeJoin", paths, l.str("\x00"))
			}
			if err != nil {
				return js.Value{}, err
			}
			if key, err = goutil.Add(r, key, tail); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1386, 12)
			pathCache, err := l.module.GetProp(l.kPathCache)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1386, 33)
			if err := goutil.Set(r, pathCache, key, self); err != nil {
				return js.Value{}, err
			}
			return self, nil
		}
		l.f.at(fn, 1391, 27)
		filename, err := l.method(l.module, "_findPath", request, paths, isMain, conditions)
		if err != nil || filename.ToBoolean() {
			return filename, err
		}
		var stack []js.Value
		var lines []string
		for cursor := parent; cursor.ToBoolean(); {
			l.f.at(fn, 1397, 45)
			name, err := l.get(cursor, l.kFilename)
			if err != nil {
				return js.Value{}, err
			}
			if !name.ToBoolean() {
				l.f.at(fn, 1397, 64)
				if name, err = l.get(cursor, l.kID); err != nil {
					return js.Value{}, err
				}
			}
			stack = append(stack, name)
			s := ""
			if !name.IsNullish() {
				if s, err = name.ToString(); err != nil {
					return js.Value{}, err
				}
			}
			lines = append(lines, s)
			l.f.at(fn, 1396, 20)
			if cursor, err = goutil.Get(r, cursor, l.kModuleParent); err != nil {
				return js.Value{}, err
			}
		}
		req, err := request.ToString()
		if err != nil {
			return js.Value{}, err
		}
		message := "Cannot find module '" + req + "'"
		if len(lines) > 0 {
			message += "\nRequire stack:\n- " + strings.Join(lines, "\n- ")
		}
		l.f.at(fn, 1405, 15)
		e, err := r.NewError("Error", message)
		if err != nil {
			return js.Value{}, err
		}
		requireStack, err := r.NewArray(stack...)
		if err != nil {
			return js.Value{}, err
		}
		if err := e.Set("code", "MODULE_NOT_FOUND"); err != nil {
			return js.Value{}, err
		}
		if err := e.Set("requireStack", requireStack); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1408, 3)
		return js.Value{}, r.Throw(e)
	})
}

// pathsFromOptions is _resolveFilename's lookup paths for options.paths and a request that is not
// relative: each one's lookup paths, as a module there would have them, without repeats.
func (l *cjsMod) pathsFromOptions(request, options js.Value) (js.Value, error) {
	const fn = "" // Module._resolveFilename, anonymous
	r := l.r
	l.f.at(fn, 1335, 28)
	fake, err := l.newModule(l.str(""), l.m.null)
	if err != nil {
		return js.Value{}, err
	}
	paths, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for i := int64(0); ; i++ {
		l.f.at(fn, 1339, 37)
		optPaths, err := options.Get("paths")
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1339, 43)
		n, err := goutil.Get(r, optPaths, l.str("length"))
		if err != nil {
			return js.Value{}, err
		}
		if f, err := n.ToNumber(); err != nil || !(float64(i) < f) {
			return paths, err
		}
		l.f.at(fn, 1340, 32)
		if optPaths, err = options.Get("paths"); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1340, 37)
		p, err := goutil.Get(r, optPaths, l.num(float64(i)))
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1341, 37)
		nm, err := l.method(l.module, "_nodeModulePaths", p)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1341, 28)
		if err := fake.SetProp(l.kPaths, nm); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1342, 38)
		lookupPaths, err := l.method(l.module, "_resolveLookupPaths", request, fake)
		if err != nil {
			return js.Value{}, err
		}
		for j := int64(0); ; j++ {
			l.f.at(fn, 1344, 43)
			m, err := goutil.Get(r, lookupPaths, l.str("length"))
			if err != nil {
				return js.Value{}, err
			}
			if f, err := m.ToNumber(); err != nil || !(float64(j) < f) {
				if err != nil {
					return js.Value{}, err
				}
				break
			}
			l.f.at(fn, 1345, 59)
			lp, err := goutil.Get(r, lookupPaths, l.num(float64(j)))
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1345, 18)
			has, err := l.primordial("ArrayPrototypeIncludes", paths, lp)
			if err != nil {
				return js.Value{}, err
			}
			if !has.ToBoolean() {
				l.f.at(fn, 1346, 52)
				if lp, err = goutil.Get(r, lookupPaths, l.num(float64(j))); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1346, 15)
				if err := paths.Push(lp); err != nil {
					return js.Value{}, err
				}
			}
		}
	}
}

// resolveImports is _resolveFilename's resolution of a #-request through the imports of parent's
// package; done is false when that package has none.
func (l *cjsMod) resolveImports(request, parent, conditions js.Value) (out js.Value, done bool, err error) {
	const fn = "" // Module._resolveFilename, anonymous
	r := l.r
	l.f.at(fn, 1360, 36)
	parentPath, err := parent.Get("filename")
	if err != nil {
		return js.Value{}, false, err
	}
	if !parentPath.ToBoolean() {
		l.f.at(fn, 1360, 56)
		id, err := parent.Get("id")
		if err != nil || !isString(id, "<repl>") {
			return js.Value{}, false, err
		}
	}
	l.f.at(fn, 1361, 30)
	if parentPath, err = parent.Get("filename"); err != nil {
		return js.Value{}, false, err
	}
	if parentPath.IsNullish() {
		l.f.at(fn, 1361, 52)
		cwd, err := l.method(l.process, "cwd")
		if err != nil {
			return js.Value{}, false, err
		}
		l.f.at(fn, 1361, 65)
		sep, err := l.path.Get("sep")
		if err != nil {
			return js.Value{}, false, err
		}
		if parentPath, err = goutil.Add(r, cwd, sep); err != nil {
			return js.Value{}, false, err
		}
	}
	l.f.at(fn, 1362, 35)
	pkg, err := l.method(l.pjson, "getNearestParentPackageJSON", parentPath)
	if err != nil || pkg.IsNullish() {
		return js.Value{}, false, err
	}
	imports, err := l.pkgField(pkg, "imports", 12, 18, fn, 1363)
	if err != nil || imports.IsNullish() {
		return js.Value{}, false, err
	}
	out, err = l.importsTry(request, parentPath, conditions, pkg)
	if err == nil {
		return out, true, nil
	}
	e, ok := thrown(err)
	if !ok {
		return js.Value{}, true, err
	}
	l.f.at(fn, 1372, 15)
	code, cerr := goutil.Get(r, e, l.str("code"))
	if cerr != nil {
		return js.Value{}, true, cerr
	}
	if !isString(code, "ERR_MODULE_NOT_FOUND") {
		return js.Value{}, true, err
	}
	l.f.at(fn, 1373, 17)
	return js.Value{}, true, l.throwEsmNotFound(request, js.Value{})
}

// importsTry is resolveImports' try: finalizeEsmResolution(packageImportsResolve(...)).
func (l *cjsMod) importsTry(request, parentPath, conditions, pkg js.Value) (js.Value, error) {
	const fn = "" // Module._resolveFilename, anonymous
	r := l.r
	l.f.at(fn, 1365, 43)
	importsResolve, err := l.esmResolve("packageImportsResolve")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1367, 42)
	url, err := r.Call(l.pathToFileURL, js.Value{}, parentPath)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1367, 11)
	resolved, err := r.Call(importsResolve, js.Value{}, request, url, conditions)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1369, 15)
	pkgPath, err := goutil.Get(r, pkg, l.str("path"))
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1366, 16)
	return l.finalizeEsmResolution(resolved, parentPath, pkgPath)
}

// finalizeEsmResolution is node's finalizeEsmResolution(resolved, parentPath, pkgPath): the file of
// resolved, a file URL that encodes no separator, when it exists.
func (l *cjsMod) finalizeEsmResolution(resolved, parentPath, pkgPath js.Value) (js.Value, error) {
	const fn = "finalizeEsmResolution"
	return l.in(fn, 1420, 31, func() (js.Value, error) {
		r := l.r
		re, err := l.esmResolve("encodedSepRegEx")
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1421, 7)
		match, err := l.primordial("RegExpPrototypeExec", re, resolved)
		if err != nil {
			return js.Value{}, err
		}
		if !match.IsNull() {
			l.f.at(fn, 1422, 11)
			return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_MODULE_SPECIFIER", resolved,
				`must not include encoded "/" or "\" characters`, parentPath)
		}
		l.f.at(fn, 1425, 20)
		filename, err := r.Call(l.fileURLToPath, js.Value{}, resolved)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1426, 18)
		actual, err := l.tryFile(filename, false)
		if err != nil || actual.ToBoolean() {
			return actual, err
		}
		l.f.at(fn, 1430, 15)
		e, err := l.createEsmNotFoundErr(filename, pkgPath)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1431, 3)
		return js.Value{}, r.Throw(e)
	})
}

// throwEsmNotFound throws createEsmNotFoundErr(request, path).
func (l *cjsMod) throwEsmNotFound(request, path js.Value) error {
	e, err := l.createEsmNotFoundErr(request, path)
	if err != nil {
		return err
	}
	return l.r.Throw(e)
}

// createEsmNotFoundErr is node's createEsmNotFoundErr(request, path): MODULE_NOT_FOUND for request,
// with path when given.
func (l *cjsMod) createEsmNotFoundErr(request, path js.Value) (js.Value, error) {
	var e js.Value
	err := l.f.in("createEsmNotFoundErr", 1441, 15, func() error {
		req, err := request.ToString()
		if err != nil {
			return err
		}
		if e, err = l.r.NewError("Error", "Cannot find module '"+req+"'"); err != nil {
			return err
		}
		if err := e.Set("code", "MODULE_NOT_FOUND"); err != nil {
			return err
		}
		if path.ToBoolean() {
			return e.Set("path", path)
		}
		return nil
	})
	return e, err
}
