package require

import (
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

const NodePrefix = "node:"

func (r *RequireModule) resolvePath(base, name string) string {
	if r.r.pathResolver != nil {
		return r.r.pathResolver(base, name)
	}
	return r.hostResolve(base, name)
}

// resolve is require(modpath) from the module (or script) parentFile, whose directory is base: a
// native or core module, or else the file Module._resolveFilename names, loaded (once) as the
// format it has — CommonJS, JSON, or an ES module (require(esm)).
func (r *RequireModule) resolve(base, modpath, parentFile string) (js.Value, error) {
	if !isFileOrDirectoryPath(modpath) {
		module, err := r.loadNative(modpath)
		if err == nil {
			return module, nil
		}
		if err != InvalidModuleError {
			return js.Value{}, err
		}
	}
	p, err := r.resolveFile(base, modpath, parentFile)
	if err != nil {
		return js.Value{}, r.throwErr(err)
	}
	return r.loadModule(p, parentFile)
}

// resolveFilename is resolveFile for a require() from parentFile (the module's own directory as its
// base), with "node:<name>" for a native or core module.
func (r *RequireModule) resolveFilename(modpath, parentFile string) (string, error) {
	if !isFileOrDirectoryPath(modpath) {
		name := strings.TrimPrefix(modpath, NodePrefix)
		if r.r.native[modpath] != nil || native[modpath] != nil || builtin[name] != nil {
			return NodePrefix + name, nil
		}
	}
	return r.resolveFile(filepath.Dir(parentFile), modpath, parentFile)
}

// resolveFile is node's Module._resolveFilename for a request that is not a core module: a path
// relative to base (or absolute), a package "#import", the package itself through its "exports",
// or a package in the node_modules above base (through its "exports" when it has them).
func (r *RequireModule) resolveFile(base, modpath, parentFile string) (string, error) {
	var start string
	if !filepath.IsAbs(modpath) {
		start = base
	}
	if isFileOrDirectoryPath(modpath) {
		p, err := r.findAsFileOrDirectory(r.resolvePath(start, modpath))
		if err != nil || p != "" {
			return p, err
		}
		return "", r.notFound(modpath, parentFile)
	}
	if strings.HasPrefix(modpath, "#") && parentFile != "" {
		if pc := r.packageScope(parentFile); pc != nil && pc.imports != nil {
			p, err := r.packageImportsResolve(modpath, parentFile, requireConditions, parentFile)
			if err == nil {
				p, err = r.finalizeEsmResolution(p, parentFile, pc.path)
			}
			if ne, ok := err.(*nodeError); ok && ne.code == "ERR_MODULE_NOT_FOUND" {
				err = esmNotFound(modpath, "")
			}
			return p, err
		}
	}
	if p, ok, err := r.trySelf(parentFile, modpath); ok || err != nil {
		return p, err
	}
	p, err := r.findNodeModules(modpath, start)
	if err != nil || p != "" {
		return p, err
	}
	return "", r.notFound(modpath, parentFile)
}

// notFound is node's MODULE_NOT_FOUND, with the require stack: the requiring module, then the one
// that required it, and so on.
func (r *RequireModule) notFound(request, parentFile string) error {
	var stack []string
	seen := map[string]bool{}
	for p := parentFile; p != "" && !seen[p]; p = r.parents[p] {
		seen[p] = true
		stack = append(stack, p)
	}
	msg := "Cannot find module '" + request + "'"
	if len(stack) > 0 {
		msg += "\nRequire stack:\n- " + strings.Join(stack, "\n- ")
	}
	e := newNodeError("Error", "MODULE_NOT_FOUND", msg)
	e.requireStack = stack
	if e.requireStack == nil {
		e.requireStack = []string{}
	}
	return e
}

func esmNotFound(request, path string) *nodeError {
	e := newNodeError("Error", "MODULE_NOT_FOUND", "Cannot find module '"+request+"'")
	e.path = path
	return e
}

// finalizeEsmResolution is node's: what "exports" or "imports" resolved to must be a file.
func (r *RequireModule) finalizeEsmResolution(p, parentFile, pkgJSON string) (string, error) {
	if lp := strings.ToLower(p); strings.Contains(lp, "%2f") || strings.Contains(lp, "%5c") {
		return "", errInvalidModuleSpecifier(pathToFileURL(p), `must not include encoded "/" or "\" characters`, parentFile)
	}
	isFile, err := r.probe(p)
	if err != nil {
		return "", err
	}
	if !isFile {
		return "", esmNotFound(p, pkgJSON)
	}
	return r.resolvePath("", p), nil
}

// trySelf is node's: a request for the package the requiring module belongs to, through its
// "exports".
func (r *RequireModule) trySelf(parentFile, request string) (string, bool, error) {
	if parentFile == "" {
		return "", false, nil
	}
	pc := r.nearestPackage(parentFile)
	if pc == nil || pc.exports == nil || pc.name == "" {
		return "", false, nil
	}
	var expansion string
	switch {
	case request == pc.name:
		expansion = "."
	case strings.HasPrefix(request, pc.name+"/"):
		expansion = "." + request[len(pc.name):]
	default:
		return "", false, nil
	}
	p, err := r.packageExportsResolve(pc.path, expansion, pc.exports, requireConditions, parentFile)
	if err == nil {
		p, err = r.finalizeEsmResolution(p, parentFile, pc.path)
	}
	if ne, ok := err.(*nodeError); ok && ne.code == "ERR_MODULE_NOT_FOUND" {
		err = esmNotFound(request, pc.path)
	}
	return p, err == nil, err
}

// nearestPackage is node's getNearestParentPackageJSON: the closest package.json above file, a
// node_modules boundary notwithstanding.
func (r *RequireModule) nearestPackage(file string) *packageConfig {
	dir := filepath.Dir(file)
	for {
		if pc := r.readPackage(filepath.Join(dir, "package.json")); pc.exists {
			return pc
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

// exportsPattern is node's EXPORTS_PATTERN: the requests resolveExports applies to.
var exportsPattern = regexp.MustCompile(`^((?:@[^/\\%]+/)?[^./\\%][^/\\%]*)(/.*)?$`)

// resolveExports is node's: a request for a package in nmPath that has "exports" resolves through
// them (and only through them).
func (r *RequireModule) resolveExports(nmPath, request string) (string, bool, error) {
	m := exportsPattern.FindStringSubmatch(request)
	if m == nil {
		return "", false, nil
	}
	pkgDir := r.resolvePath(nmPath, m[1])
	pc := r.readPackage(filepath.Join(pkgDir, "package.json"))
	if !pc.exists || pc.exports == nil {
		return "", false, nil
	}
	p, err := r.packageExportsResolve(pc.path, "."+m[2], pc.exports, requireConditions, "")
	if err == nil {
		p, err = r.finalizeEsmResolution(p, "", pkgDir)
	}
	if ne, ok := err.(*nodeError); ok && ne.code == "ERR_MODULE_NOT_FOUND" {
		err = esmNotFound(request, pc.path)
	}
	return p, err == nil, err
}

// probe reports whether the source loader has a file at p. A loader error other than "does not
// exist" is the require's error.
func (r *RequireModule) probe(p string) (bool, error) {
	if r.r.srcLoader == nil {
		isFile, _ := r.stat(p)
		return isFile, nil
	}
	if _, err := r.source(p); err != nil {
		if errors.Is(err, ModuleFileDoesNotExistError) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *RequireModule) loadNative(path string) (js.Value, error) {
	module := r.modules[path]
	if module.IsObject() {
		return module, nil
	}

	var ldr ModuleLoader
	if ldr = r.r.native[path]; ldr == nil {
		ldr = native[path]
	}

	var isBuiltIn, withPrefix bool
	if ldr == nil {
		ldr = builtin[path]
		if ldr == nil && strings.HasPrefix(path, NodePrefix) {
			ldr = builtin[path[len(NodePrefix):]]
			if ldr == nil {
				return js.Value{}, r.throwErr(newNodeError("Error", "ERR_UNKNOWN_BUILTIN_MODULE", "No such built-in module: "+path))
			}
			withPrefix = true
		}
		isBuiltIn = true
	}

	if ldr != nil {
		var err error
		if module, err = r.createModuleObject(); err != nil {
			return js.Value{}, err
		}
		r.modules[path] = module
		if isBuiltIn {
			if withPrefix {
				r.modules[path[len(NodePrefix):]] = module
			} else {
				if !strings.HasPrefix(path, NodePrefix) {
					r.modules[NodePrefix+path] = module
				}
			}
		}
		if err := ldr(r.runtime, module); err != nil {
			return js.Value{}, err
		}
		return module, nil
	}

	return js.Value{}, InvalidModuleError
}

// findAsFileOrDirectory is LOAD_AS_FILE then LOAD_AS_DIRECTORY, without loading: the file path
// names, or "".
func (r *RequireModule) findAsFileOrDirectory(path string) (string, error) {
	if p, err := r.findAsFile(path); p != "" || err != nil {
		return p, err
	}
	return r.findAsDirectory(path)
}

func (r *RequireModule) findAsFile(path string) (string, error) {
	for _, p := range []string{path, path + ".js", path + ".json"} {
		ok, err := r.probe(p)
		if err != nil {
			return "", err
		}
		if ok {
			return p, nil
		}
	}
	return "", nil
}

func (r *RequireModule) findIndex(modpath string) (string, error) {
	for _, name := range []string{"index.js", "index.json"} {
		p := r.resolvePath(modpath, name)
		ok, err := r.probe(p)
		if err != nil {
			return "", err
		}
		if ok {
			return p, nil
		}
	}
	return "", nil
}

func (r *RequireModule) findAsDirectory(modpath string) (string, error) {
	pc := r.readPackage(r.resolvePath(modpath, "package.json"))
	if !pc.exists || pc.invalid != nil || pc.main == "" {
		return r.findIndex(modpath)
	}
	m := r.resolvePath(modpath, pc.main)
	if p, err := r.findAsFile(m); p != "" || err != nil {
		return p, err
	}
	if p, err := r.findIndex(m); p != "" || err != nil {
		return p, err
	}
	return r.findIndex(modpath)
}

// findNodeModules is LOAD_NODE_MODULES: the global folders, then each node_modules directory from
// start up to the root; a package with "exports" resolves through them.
func (r *RequireModule) findNodeModules(modpath, start string) (string, error) {
	try := func(dir string) (string, error) {
		if p, ok, err := r.resolveExports(dir, modpath); ok || err != nil {
			return p, err
		}
		return r.findAsFileOrDirectory(r.resolvePath(dir, modpath))
	}
	for _, dir := range r.r.globalFolders {
		if p, err := try(dir); p != "" || err != nil {
			return p, err
		}
	}
	for {
		var p string
		if filepath.Base(start) != "node_modules" {
			p = filepath.Join(start, "node_modules")
		} else {
			p = start
		}
		if found, err := try(p); found != "" || err != nil {
			return found, err
		}
		if start == ".." { // Dir('..') is '.'
			break
		}
		parent := filepath.Dir(start)
		if parent == start {
			break
		}
		start = parent
	}
	return "", nil
}

func (r *RequireModule) createModuleObject() (js.Value, error) {
	module, err := r.runtime.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	exports, err := r.runtime.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := module.Set("exports", exports); err != nil {
		return js.Value{}, err
	}
	return module, nil
}

// cjsFormat is the format require() loads the file at path as: an ES module for a .mjs file or a .js
// (or extensionless) file in a "type": "module" package scope; JSON for .json; CommonJS otherwise.
func (r *RequireModule) cjsFormat(path string) (string, error) {
	if r.r.compiled != nil {
		if f, ok := r.r.compiled.Format(path); ok {
			return f, nil
		}
	}
	switch filepath.Ext(path) {
	case ".mjs":
		return fmtModule, nil
	case ".json":
		return fmtJSON, nil
	case ".cjs":
		return fmtCommonJS, nil
	case ".js", "":
		if r.packageType(path) == "module" {
			return fmtModule, nil
		}
	}
	return fmtCommonJS, nil
}

// loadModule returns the module object of the file at path, loading it on the first require: a
// CommonJS module (or JSON) through the wrapper function, an ES module through the module loader.
// A module required again while it is still loading returns its exports so far, as node's cycles
// do — except an ES module mid-evaluation, which node refuses (ERR_REQUIRE_CYCLE_MODULE).
func (r *RequireModule) loadModule(path, parentFile string) (js.Value, error) {
	if r.sealedOut(path) {
		return js.Value{}, r.throwErr(r.notFound(path, parentFile))
	}
	if module := r.modules[path]; module.IsObject() {
		if parent, ok := r.esmLoading[path]; ok {
			msg := "Cannot require() ES Module " + path + " in a cycle."
			if parent != "" {
				msg += " (from " + parent + ")"
			}
			return js.Value{}, r.throwErr(newNodeError("Error", "ERR_REQUIRE_CYCLE_MODULE", msg))
		}
		return module, nil
	}
	module, err := r.createModuleObject()
	if err != nil {
		return js.Value{}, err
	}
	r.modules[path] = module
	if _, ok := r.parents[path]; !ok {
		r.parents[path] = parentFile
	}
	format, _ := r.cjsFormat(path)
	if format == fmtModule {
		r.esmLoading[path] = parentFile
		var exports js.Value
		exports, err = r.requireESM(path, parentFile, module)
		delete(r.esmLoading, path)
		if err == nil {
			err = module.Set("exports", exports)
		}
	} else {
		r.cjsExecuting[path] = true
		err = r.loadModuleFile(path, module)
		delete(r.cjsExecuting, path)
		if err != nil {
			typeless, terr := r.typelessModule(path, err)
			if terr != nil {
				err = terr
			} else if typeless { // node 23's module syntax detection
				r.esmLoading[path] = parentFile
				var exports js.Value
				exports, err = r.requireESM(path, parentFile, module)
				delete(r.esmLoading, path)
				if err == nil {
					err = module.Set("exports", exports)
				}
			}
		}
	}
	if err != nil {
		delete(r.modules, path)
		return js.Value{}, err
	}
	return module, nil
}

// typelessModule reports whether a .js (or extensionless) file that failed to compile as CommonJS
// (err is the SyntaxError) is an ES module by its syntax, in a package scope that says no "type".
func (r *RequireModule) typelessModule(path string, err error) (bool, error) {
	if ext := filepath.Ext(path); ext != ".js" && ext != "" || r.packageType(path) != "" {
		return false, nil
	}
	var ex *js.Exception
	if !errors.As(err, &ex) || !ex.Value().IsObject() {
		return false, nil
	}
	name, nerr := ex.Value().Get("name")
	if nerr != nil {
		return false, nerr
	}
	if !name.EqualsString("SyntaxError") {
		return false, nil
	}
	if _, ran := r.ran[path]; ran { // the SyntaxError came from running it (eval, say), not compiling
		return false, nil
	}
	src, serr := r.source(path)
	if serr != nil {
		return false, nil
	}
	return r.containsModuleSyntax(path, string(src), false)
}

func (r *RequireModule) loadModuleFile(path string, jsModule js.Value) error {
	var f js.Value
	p, err := r.compiledProgram(path)
	if err != nil {
		return err
	}
	if p != nil {
		if f, err = r.runtime.RunProgram(p); err != nil {
			return err
		}
	} else {
		src, err := r.r.getSource(path, r.source)
		if err != nil {
			return err
		}
		if err := r.noteSourceMap(path, src); err != nil { // before anything in it can throw
			return err
		}
		if f, err = r.runtime.CompileFunction(js.Value{}, src, js.ScriptOrigin{Name: path, CompileCache: nodehost.Of(r.runtime).CompileCache}, CJSParams, nil); err != nil {
			return err
		}
	}

	if !f.IsFunction() {
		return InvalidModuleError
	}
	r.ran[path] = struct{}{} // it compiled: an error from here on is its own
	jsExports, err := jsModule.Get("exports")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	jsRequire, err := r.newRequire(func() string { return dir }, func() string { return path })
	if err != nil {
		return err
	}
	jsPath, err := r.runtime.ToValue(path)
	if err != nil {
		return err
	}
	jsDir, err := r.runtime.ToValue(dir)
	if err != nil {
		return err
	}

	// Run the module source, with "jsExports" as "this",
	// "jsExports" as the "exports" variable, "jsRequire"
	// as the "require" variable and "jsModule" as the
	// "module" variable (Nodejs capable).
	_, err = f.Call(jsExports, jsExports, jsRequire, jsModule, jsPath, jsDir)
	return err
}

func isFileOrDirectoryPath(path string) bool {
	result := path == "." || path == ".." ||
		strings.HasPrefix(path, "/") ||
		strings.HasPrefix(path, "./") ||
		strings.HasPrefix(path, "../")

	if runtime.GOOS == "windows" {
		result = result ||
			strings.HasPrefix(path, `.\`) ||
			strings.HasPrefix(path, `..\`) ||
			filepath.IsAbs(path)
	}

	return result
}
