// Package require implements Node.js's CommonJS require() over warp. Ported from
// goja_nodejs/require: the same Registry / RequireModule API, module search algorithm, source loader
// and path resolver hooks, and native/core module registration.
//
// One deliberate difference: goja found the directory a relative require() resolves against by
// walking the JS call stack to the caller's source file. warp gives each module its own require
// function bound to that module's directory, which is what Node itself does; the global require
// resolves against the script the Runtime is running (js.Runtime.CurrentScript), or "." when none.
package require

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"text/template"

	"github.com/go-sourcemap/sourcemap"

	"github.com/samyfodil/warp/hostmod"
	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

type ModuleLoader func(*js.Runtime, js.Value) error

// SourceLoader represents a function that returns a file data at a given path.
// The function should return ModuleFileDoesNotExistError if the file either doesn't exist or is a directory.
// This error will be ignored by the resolver and the search will continue. Any other errors will be propagated.
type SourceLoader func(path string) ([]byte, error)

// PathResolver is a function that should return a canonical path of the path parameter relative to the base. The base
// is expected to be already canonical as it would be a result of a previous call to the PathResolver for all cases
// except for the initial evaluation, but it's a responsibility of the caller to ensure that the name of the script
// is a canonical path. To match Node JS behaviour, it should resolve symlinks.
// The path parameter is the argument of the require() call. The returned value will be supplied to the SourceLoader.
type PathResolver func(base, path string) string

var (
	InvalidModuleError          = errors.New("Invalid module")
	IllegalModuleNameError      = errors.New("Illegal module name")
	NoSuchBuiltInModuleError    = errors.New("No such built-in module")
	ModuleFileDoesNotExistError = errors.New("module file does not exist")
)

var native, builtin map[string]ModuleLoader

// Registry contains a cache of module sources which can be used by multiple Runtimes. The compiled
// unit is cached per source text in the engine's eval cache.
type Registry struct {
	sync.Mutex
	native     map[string]ModuleLoader
	sources    map[string]string
	sourceMaps map[string]*sourcemap.Consumer // per module path; nil = the module has none (sourcemap.go)

	srcLoader     SourceLoader
	pathResolver  PathResolver
	globalFolders []string
	hostmods      *hostmod.Registry // RegisterHostModules
	compiled      Compiled          // WithCompiled
	sealed        bool
}

type RequireModule struct {
	r       *Registry
	runtime *js.Runtime
	modules map[string]js.Value // the module objects: by file path, and by core / native module name
	parents map[string]string   // the file that first required each module (the require stack)
	global  js.Value

	pkgCache     map[string]*packageConfig // package.json files read, by path
	formats      map[string]string         // the ES module loader's modules: format by key (esm.go)
	cjsNames     map[string][]string       // the named exports of a CommonJS module, by path
	esmLoading   map[string]string         // ES modules being require()d: the requiring file, by path
	jobs         map[string]bool           // the (key, type attribute) pairs loaded: node's module jobs
	cjsExecuting map[string]bool           // CommonJS modules whose body is running, by path

	errorToString js.Value            // Error.prototype.toString, as Enable found it
	stackMapped   bool                // the stack formatting callback for source maps is installed
	ran           map[string]struct{} // CommonJS files whose wrapper compiled
	detected      map[string]bool     // module syntax detection's verdict, by path
	typeless      map[string]bool     // package.json files warned about (MODULE_TYPELESS_PACKAGE_JSON)
}

func NewRegistry(opts ...Option) *Registry {
	r := &Registry{}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

func NewRegistryWithLoader(srcLoader SourceLoader) *Registry {
	return NewRegistry(WithLoader(srcLoader))
}

type Option func(*Registry)

// WithLoader sets a function which will be called by the require() function in order to get a source code for a
// module at the given path.
func WithLoader(srcLoader SourceLoader) Option {
	return func(r *Registry) {
		r.srcLoader = srcLoader
	}
}

// WithPathResolver sets a function which will be used to resolve paths (see PathResolver). If not specified, the
// hostResolve is used.
func WithPathResolver(pathResolver PathResolver) Option {
	return func(r *Registry) {
		r.pathResolver = pathResolver
	}
}

// WithGlobalFolders appends the given paths to the registry's list of
// global folders to search if the requested module is not found
// elsewhere.  By default, a registry's global folders list is empty.
func WithGlobalFolders(globalFolders ...string) Option {
	return func(r *Registry) {
		r.globalFolders = globalFolders
	}
}

// Enable adds the require() function to the specified runtime.
func (r *Registry) Enable(runtime *js.Runtime) (*RequireModule, error) {
	rrt := &RequireModule{
		r:            r,
		runtime:      runtime,
		modules:      make(map[string]js.Value),
		parents:      make(map[string]string),
		pkgCache:     make(map[string]*packageConfig),
		formats:      make(map[string]string),
		cjsNames:     make(map[string][]string),
		esmLoading:   make(map[string]string),
		jobs:         make(map[string]bool),
		cjsExecuting: make(map[string]bool),
		ran:          make(map[string]struct{}),
		detected:     make(map[string]bool),
		typeless:     make(map[string]bool),
	}
	g, err := runtime.GlobalObject()
	if err != nil {
		return nil, err
	}
	errCtor, err := g.Get("Error")
	if err != nil {
		return nil, err
	}
	errProto, err := errCtor.Get("prototype")
	if err != nil {
		return nil, err
	}
	if rrt.errorToString, err = errProto.Get("toString"); err != nil {
		return nil, err
	}
	runtime.SetData(requireKey{}, rrt)
	if rrt.global, err = rrt.newRequire(rrt.scriptDir, runtime.CurrentScript); err != nil {
		return nil, err
	}
	if err := runtime.Set("require", rrt.global); err != nil {
		return nil, err
	}
	host := js.ModuleHost{Resolve: rrt.resolveRequest, Load: rrt.loadSource, ImportMeta: rrt.importMeta}
	if r.compiled != nil {
		host.LoadProgram = rrt.loadProgram
	}
	runtime.SetModuleHost(host)
	if r.hostmods != nil {
		if err := runtime.SetHostModules(r.hostmods); err != nil {
			return nil, err
		}
	}
	return rrt, nil
}

func (r *Registry) RegisterNativeModule(name string, loader ModuleLoader) {
	r.Lock()
	defer r.Unlock()

	if r.native == nil {
		r.native = make(map[string]ModuleLoader)
	}
	name = filepathClean(name)
	r.native[name] = loader
}

// source is the file p: the registry's loader's (WithLoader), else the file on the runtime's host
// (docs/57).
func (r *RequireModule) source(p string) ([]byte, error) {
	if r.r.srcLoader != nil {
		return r.r.srcLoader(p)
	}
	st := nodehost.Of(r.runtime)
	ap, err := st.Abs(p)
	if err != nil {
		return nil, err
	}
	f, err := st.Host.FS.Open(ap)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = ModuleFileDoesNotExistError
		} else if runtime.GOOS == "windows" {
			if errors.Is(err, syscall.Errno(0x7b)) { // ERROR_INVALID_NAME, The filename, directory name, or volume label syntax is incorrect.
				err = ModuleFileDoesNotExistError
			}
		}
		return nil, err
	}
	defer f.Close()
	// On some systems (e.g. plan9 and FreeBSD) it is possible to use the standard read() call on directories
	// which means we cannot rely on read() returning an error, we have to do stat() instead.
	if fi, err := f.Stat(); err == nil {
		if fi.IsDir() {
			return nil, ModuleFileDoesNotExistError
		}
	} else {
		return nil, err
	}
	return io.ReadAll(f)
}

// hostResolve is the default path resolver (see WithPathResolver): path converted with
// filepath.FromSlash, joined with base, made absolute against the working directory, and its
// symbolic links resolved on the runtime's host.
func (r *RequireModule) hostResolve(base, path string) string {
	p := filepath.Join(base, filepath.FromSlash(path))
	st := nodehost.Of(r.runtime)
	if ap, err := st.Abs(p); err == nil {
		if resolved, err := st.Host.Realpath(ap); err == nil {
			p = resolved
		}
	}
	return p
}

// getSource returns the module's source: a JSON file's is a CommonJS body exporting its value.
func (r *Registry) getSource(p string, load func(string) ([]byte, error)) (string, error) {
	r.Lock()
	defer r.Unlock()

	if src, ok := r.sources[p]; ok {
		return src, nil
	}
	buf, err := load(p)
	if err != nil {
		return "", err
	}
	s := string(buf)
	if filepath.Ext(p) == ".json" {
		s = "module.exports = JSON.parse('" + template.JSEscapeString(s) + "')"
	}
	if r.sources == nil {
		r.sources = make(map[string]string)
	}
	r.sources[p] = s
	return s, nil
}

// requireFrom makes a require function resolving relative paths against base(), for the module (or
// script) parent().
func (r *RequireModule) requireFrom(base, parent func() string) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		return r.requireAt(base(), call.Argument(0).String(), parent())
	}
}

func filepathClean(p string) string {
	return path.Clean(p)
}

// scriptDir is the directory of the script the runtime is running ("." when none): the base the
// global require() and a Go-side Require resolve relative paths against.
func (r *RequireModule) scriptDir() string {
	return filepath.Dir(r.runtime.CurrentScript())
}

// Require can be used to import modules from Go source (similar to JS require() function).
func (r *RequireModule) Require(p string) (ret js.Value, err error) {
	return r.requireAt(r.scriptDir(), p, r.runtime.CurrentScript())
}

func (r *RequireModule) requireAt(base, p, parentFile string) (js.Value, error) {
	module, err := r.resolve(base, p, parentFile)
	if err != nil {
		return js.Value{}, err
	}
	return module.Get("exports")
}

// Func is the require function Enable made for runtime — what the global require is, whether or not
// the global binding is still there (node has none: a host may delete it) — or undefined.
func Func(runtime *js.Runtime) (js.Value, error) {
	if rm, ok := runtime.Data(requireKey{}).(*RequireModule); ok {
		return rm.global, nil
	}
	return runtime.Get("require")
}

// Require calls the runtime's require(name) (Func), returning the error it throws.
func Require(runtime *js.Runtime, name string) (js.Value, error) {
	r, err := Func(runtime)
	if err != nil {
		return js.Value{}, err
	}
	if !r.IsFunction() {
		return js.Value{}, runtime.ThrowTypeError("Please enable require for this runtime using new(require.Registry).Enable(runtime)")
	}
	n, err := runtime.ToValue(name)
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(js.Value{}, n)
}

// RegisterNativeModule registers a module that isn't loaded through a SourceLoader, but rather through
// a provided ModuleLoader. Typically, this will be a module implemented in Go (although theoretically
// it can be anything, depending on the ModuleLoader implementation).
// Such modules take precedence over modules loaded through a SourceLoader, i.e. if a module name resolves as
// native, the native module is loaded, and the SourceLoader is not consulted.
// The binding is global and affects all instances of Registry.
// It should be called from a package init() function as it may not be used concurrently with require() calls.
// For registry-specific bindings see Registry.RegisterNativeModule.
func RegisterNativeModule(name string, loader ModuleLoader) {
	if native == nil {
		native = make(map[string]ModuleLoader)
	}
	name = filepathClean(name)
	native[name] = loader
}

// RegisterCoreModule registers a nodejs core module. If the name does not start with "node:", the module
// will also be loadable as "node:<name>". Hence, for "builtin" modules (such as buffer, console, etc.)
// the name should not include the "node:" prefix, but for prefix-only core modules (such as "node:test")
// it should include the prefix.
func RegisterCoreModule(name string, loader ModuleLoader) {
	if builtin == nil {
		builtin = make(map[string]ModuleLoader)
	}
	name = filepathClean(name)
	builtin[name] = loader
}

// CoreModuleNames are the registered core modules' names.
func CoreModuleNames() []string {
	names := make([]string, 0, len(builtin))
	for name := range builtin {
		names = append(names, name)
	}
	return names
}

// IsCoreModule reports whether name (without the "node:" prefix) is a registered core module.
func IsCoreModule(name string) bool {
	_, ok := builtin[filepathClean(name)]
	return ok
}
