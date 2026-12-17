package require

import (
	"strings"

	"github.com/samyfodil/warp/js"
)

// Compiled is the compiled form of the files a Registry loads (a warp archive, docs/61), consulted
// before any file's source: a file it has runs its compiled program, and its format and CommonJS
// export names are the ones found when it was compiled.
type Compiled interface {
	// Program is the module at path compiled ahead of time: a Module for an ES module, the module's
	// function (CompileFunctionProgram of its source with CJSParams) for a CommonJS one, or nil.
	Program(path string) (*js.Program, error)
	// Format is "module" or "commonjs" for a path it has a program for.
	Format(path string) (format string, ok bool)
	// CJSExports is what cjs-module-lexer found in a CommonJS module's source.
	CJSExports(path string) (exports, reexports []string, ok bool)
	// Contains reports whether path is one of its files, units and resources alike.
	Contains(path string) bool
}

// WithCompiled makes c the Registry's compiled files. Sealed, a module request that resolves to a
// file c does not contain fails as a missing module would; otherwise it loads from the host.
func WithCompiled(c Compiled, sealed bool) Option {
	return func(r *Registry) {
		r.compiled, r.sealed = c, sealed
	}
}

// CJSParams are a CommonJS module's parameters: its source is the body of a function of them.
var CJSParams = []string{"exports", "require", "module", "__filename", "__dirname"}

// LexCommonJS is cjs-module-lexer over a CommonJS module's source: the names it exports, and the
// specifiers it re-exports, as an ES module importing it sees them.
func LexCommonJS(src string) (exports, reexports []string, err error) {
	res, err := parseCJS(src, false)
	return res.exports, res.reexports, err
}

// CompiledFor is the compiled program of the file at path (or its file: URL), when the Registry of runtime has one
// and source is the source it was compiled from: what a compile of that file runs instead, as V8
// consumes the code cache an embedder hands it (node's loaders compile what they read; a warp
// archive is the code cache of its files). nil otherwise.
func CompiledFor(runtime *js.Runtime, path, source string) (*js.Program, error) {
	rrt, ok := runtime.Data(requireKey{}).(*RequireModule)
	if !ok || rrt.r.compiled == nil {
		return nil, nil
	}
	if strings.HasPrefix(path, "file:") {
		var err error
		if path, err = fileURLToPath(path); err != nil {
			return nil, nil
		}
	}
	p, err := rrt.r.compiled.Program(path)
	if err != nil || p == nil || p.Source() != source {
		return nil, err
	}
	return p, nil
}

// Sealed is the error a compile of the file at path (or its file: URL) throws when the Registry of
// runtime is sealed and the file is not its archive's: a module the archive does not carry is
// missing. module says whether it is an ES module's compile. nil when the file may load.
func Sealed(runtime *js.Runtime, path string, module bool) error {
	rrt, ok := runtime.Data(requireKey{}).(*RequireModule)
	if !ok {
		return nil
	}
	if strings.HasPrefix(path, "file:") {
		var err error
		if path, err = fileURLToPath(path); err != nil {
			return nil
		}
	}
	if !rrt.sealedOut(path) {
		return nil
	}
	if module {
		return rrt.throwErr(newNodeError("Error", "ERR_MODULE_NOT_FOUND", "Cannot find module '"+path+"' in the sealed archive"))
	}
	return rrt.throwErr(rrt.notFound(path, ""))
}

// compiledProgram is c's program for path, nil without one.
func (r *RequireModule) compiledProgram(path string) (*js.Program, error) {
	if r.r.compiled == nil {
		return nil, nil
	}
	return r.r.compiled.Program(path)
}

// sealedOut reports whether a sealed Registry refuses path.
func (r *RequireModule) sealedOut(path string) bool {
	return r.r.compiled != nil && r.r.sealed && !r.r.compiled.Contains(path)
}

// loadProgram is the ModuleHost's LoadProgram: an ES module's compiled program.
func (r *RequireModule) loadProgram(key string) (*js.Program, error) {
	if r.formats[key] != fmtModule {
		return nil, nil
	}
	path, err := fileURLToPath(key)
	if err != nil {
		return nil, nil
	}
	return r.compiledProgram(path)
}

// compiledExports is c's lexer result for path.
func (r *RequireModule) compiledExports(path string) (exports, reexports []string, ok bool) {
	if r.r.compiled == nil {
		return nil, nil, false
	}
	return r.r.compiled.CJSExports(path)
}

// Resolve is how a module request spec from parentFile resolves, for a build that must find the
// same files the module host and require() will: the file's path and its format ("module",
// "commonjs", "json", or "builtin" with path ""). module says whether the request is an import
// (an ES module's, or import()) or a require().
func (r *RequireModule) Resolve(spec, parentFile string, module bool) (path, format string, err error) {
	if module {
		key, f, err := r.esmResolve(spec, pathToFileURL(parentFile))
		if err != nil {
			return "", "", err
		}
		if !strings.HasPrefix(key, "file:") {
			return "", fmtBuiltin, nil
		}
		p, err := fileURLToPath(key)
		return p, f, err
	}
	p, err := r.resolveFilename(spec, parentFile)
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(p, NodePrefix) {
		return "", fmtBuiltin, nil
	}
	f, err := r.cjsFormat(p)
	return p, f, err
}

// Format is the format a file loads as: what an import of it, or the main module, would take it
// for ("module", "commonjs" or "json").
func (r *RequireModule) Format(path string) (string, error) {
	return r.fileFormat(pathToFileURL(path))
}
