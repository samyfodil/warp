package require

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/samyfodil/warp/js"
)

// newRequire makes a require function for the module (or script) parent(), resolving relative
// requests against base(), with node's require.resolve.
func (r *RequireModule) newRequire(base, parent func() string) (js.Value, error) {
	fn, err := r.runtime.NewFunction("require", r.requireFrom(base, parent))
	if err != nil {
		return js.Value{}, err
	}
	resolve, err := r.runtime.NewFunction("resolve", func(call js.FunctionCall) (js.Value, error) {
		req := call.Argument(0).String()
		if !isFileOrDirectoryPath(req) {
			name := strings.TrimPrefix(req, NodePrefix)
			if r.r.native[req] != nil || native[req] != nil || builtin[name] != nil {
				return r.runtime.ToValue(req) // a core module resolves to its own name
			}
		}
		p, err := r.resolveFile(base(), req, parent())
		if err != nil {
			return js.Value{}, r.throwErr(err)
		}
		return r.runtime.ToValue(p)
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := fn.Set("resolve", resolve); err != nil {
		return js.Value{}, err
	}
	return fn, nil
}

// The "module" core module: createRequire, isBuiltin and builtinModules, what ES modules use to
// reach CommonJS.
func init() {
	RegisterCoreModule("module", func(vm *js.Runtime, module js.Value) error {
		rm, _ := vm.Data(requireKey{}).(*RequireModule)
		exports, err := module.Get("exports")
		if err != nil {
			return err
		}
		createRequire, err := vm.NewFunction("createRequire", func(call js.FunctionCall) (js.Value, error) {
			arg := call.Argument(0)
			s := arg.String()
			if arg.IsObject() { // a URL object
				href, err := arg.Get("href")
				if err != nil {
					return js.Value{}, err
				}
				s = href.String()
			}
			file := s
			if strings.HasPrefix(s, "file:") {
				p, err := fileURLToPath(s)
				if err != nil {
					return js.Value{}, rm.throwErr(newNodeError("TypeError", "ERR_INVALID_ARG_VALUE",
						"The argument 'filename' must be a file URL object, file URL string, or absolute path string. Received '"+s+"'"))
				}
				file = p
			} else if !filepath.IsAbs(s) {
				return js.Value{}, rm.throwErr(newNodeError("TypeError", "ERR_INVALID_ARG_VALUE",
					"The argument 'filename' must be a file URL object, file URL string, or absolute path string. Received '"+s+"'"))
			}
			dir := filepath.Dir(file)
			if strings.HasSuffix(s, "/") { // a directory: requests resolve inside it
				dir = strings.TrimSuffix(file, "/")
				if dir == "" {
					dir = "/"
				}
			}
			return rm.newRequire(func() string { return dir }, func() string { return file })
		})
		if err != nil {
			return err
		}
		if err := exports.Set("createRequire", createRequire); err != nil {
			return err
		}
		isBuiltin, err := vm.NewFunction("isBuiltin", func(call js.FunctionCall) (js.Value, error) {
			name := call.Argument(0).String()
			_, ok := builtin[strings.TrimPrefix(name, NodePrefix)]
			return vm.ToValue(ok)
		})
		if err != nil {
			return err
		}
		if err := exports.Set("isBuiltin", isBuiltin); err != nil {
			return err
		}
		names := make([]string, 0, len(builtin))
		for n := range builtin {
			if !strings.HasPrefix(n, NodePrefix) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		return exports.Set("builtinModules", names)
	})
}

// requireKey is where Enable leaves the RequireModule on its Runtime, for the core modules that
// need it.
type requireKey struct{}
