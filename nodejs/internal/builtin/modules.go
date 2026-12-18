package builtin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// internalBinding('modules') (src/node_modules.cc): node's package.json reader for its module
// loaders, and the compile cache's entry points.

// packageConfig is node's PackageConfig: the fields the loaders read, "imports" and "exports" as
// their raw JSON (or a string's value), type "none" unless "commonjs" or "module".
type packageConfig struct {
	name, main, imports, exports, scripts *string
	typ                                   string
	path                                  string
}

type modulesState struct {
	configs map[string]*packageConfig // by path; a missing file is not remembered
}

func init() {
	RegisterBinding("modules", modulesBinding)
}

// errInvalidPackageConfig marks a package.json node refuses (ERR_INVALID_PACKAGE_CONFIG).
type errInvalidPackageConfig struct{}

func (errInvalidPackageConfig) Error() string { return "invalid package config" }

// parsePackageConfig reads data as node's GetPackageJSON does: an object whose "name" must be a
// string and "type" a string, if present.
func parsePackageConfig(data []byte, path string) (*packageConfig, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errInvalidPackageConfig{}
	}
	pc := &packageConfig{typ: "none", path: path}
	str := func(raw json.RawMessage) (string, bool) {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "", false
		}
		return s, true
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, errInvalidPackageConfig{}
		}
		key, _ := k.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, errInvalidPackageConfig{}
		}
		first := byte(0)
		if t := bytes.TrimLeft(raw, " \t\r\n"); len(t) > 0 {
			first = t[0]
		}
		switch key {
		case "name":
			s, ok := str(raw)
			if !ok {
				return nil, errInvalidPackageConfig{}
			}
			pc.name = &s
		case "main":
			if s, ok := str(raw); ok {
				pc.main = &s
			}
		case "exports", "imports":
			var v string
			switch first {
			case '{', '[':
				v = string(raw)
			case '"':
				v, _ = str(raw)
			default:
				continue
			}
			if key == "exports" {
				pc.exports = &v
			} else {
				pc.imports = &v
			}
		case "type":
			s, ok := str(raw)
			if !ok {
				return nil, errInvalidPackageConfig{}
			}
			if s == "commonjs" || s == "module" {
				pc.typ = s
			}
		case "scripts":
			if first == '{' {
				v := string(raw)
				pc.scripts = &v
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, errInvalidPackageConfig{}
	}
	return pc, nil
}

func modulesBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	st := &modulesState{configs: map[string]*packageConfig{}}
	host := nodehost.Of(r)
	cc := &compileCache{r: r, host: host}
	if dir, ok := host.Host.LookupEnv("NODE_COMPILE_CACHE"); ok && dir != "" {
		cc.enable(dir)
	}
	readFile := func(path string) ([]byte, error) {
		p, err := host.Abs(path)
		if err != nil {
			return nil, err
		}
		f, err := host.Host.FS.OpenFile(p, os.O_RDONLY, 0)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(f)
	}
	invalid := func(path, specifier, base string) error {
		msg := "Invalid package config " + path + "."
		if base != "" {
			if u, ok := whatwgurl.Parse(base, nil); ok {
				if from, _, ok := whatwgurl.FileURLToPath(u, filepath.Separator == '\\'); ok {
					msg = "Invalid package config " + path + " while importing \"" + specifier + "\" from " + from + "."
				}
			}
		}
		return nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_INVALID_PACKAGE_CONFIG", msg))
	}
	// get is GetPackageJSON: nil for a file that cannot be read.
	get := func(path, specifier, base string) (*packageConfig, error) {
		if pc, ok := st.configs[path]; ok {
			return pc, nil
		}
		data, err := readFile(path)
		if err != nil {
			return nil, nil
		}
		pc, err := parsePackageConfig(data, path)
		if err != nil {
			return nil, invalid(path, specifier, base)
		}
		st.configs[path] = pc
		return pc, nil
	}
	serialize := func(pc *packageConfig) (js.Value, error) {
		opt := func(s *string) any {
			if s == nil {
				return js.Value{}
			}
			return *s
		}
		return r.ToValue([]any{opt(pc.name), opt(pc.main), pc.typ, opt(pc.imports), opt(pc.exports), pc.path})
	}
	// traverseParent is TraverseParent: the nearest package.json above checkPath, stopping at a
	// node_modules directory.
	traverseParent := func(checkPath string) (*packageConfig, error) {
		cur := checkPath
		for {
			cur = filepath.Dir(cur)
			if filepath.Dir(cur) == cur {
				return nil, nil // the root's package.json is not looked at, as in node
			}
			if strings.HasSuffix(filepath.ToSlash(cur), "/node_modules") {
				return nil, nil
			}
			pc, err := get(filepath.Join(cur, "package.json"), "", "")
			if err != nil || pc != nil {
				return pc, err
			}
		}
	}
	// nearestPath is the namespaced path getNearestParentPackageJSON(Type) start from, as node's.
	nearestPath := func(v js.Value) string {
		p := v.String()
		trailing := strings.HasSuffix(p, string(filepath.Separator))
		p = host.NamespacedPath(p)
		if trailing {
			// A trailing separator names the directory itself, which TraverseParent starts above.
			return strings.TrimSuffix(p, string(filepath.Separator)) + string(filepath.Separator) + "."
		}
		return p
	}
	fns := map[string]js.Func{
		// readPackageJSON(path, isESM, base, specifier): the config's path is the namespaced one.
		"readPackageJSON": func(call js.FunctionCall) (js.Value, error) {
			path := host.NamespacedPath(call.Argument(0).String())
			var specifier, base string
			if call.Argument(1).ToBoolean() {
				if b := call.Argument(2); b.IsString() {
					base = b.String()
				}
				specifier = call.Argument(3).String()
			}
			pc, err := get(path, specifier, base)
			if err != nil || pc == nil {
				return js.Value{}, err
			}
			return serialize(pc)
		},
		"getNearestParentPackageJSON": func(call js.FunctionCall) (js.Value, error) {
			pc, err := traverseParent(nearestPath(call.Argument(0)))
			if err != nil || pc == nil {
				return js.Value{}, err
			}
			return serialize(pc)
		},
		"getNearestParentPackageJSONType": func(call js.FunctionCall) (js.Value, error) {
			pc, err := traverseParent(nearestPath(call.Argument(0)))
			if err != nil || pc == nil {
				return js.Value{}, err
			}
			return r.ToValue(pc.typ)
		},
		// getPackageScopeConfig(resolvedURL): the package.json at or above it (up to a node_modules
		// directory), or the path of the last one looked for.
		"getPackageScopeConfig": func(call js.FunctionCall) (js.Value, error) {
			resolved := call.Argument(0).String()
			invalidURL := func(input string) error {
				e, err := nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_URL", "Invalid URL")
				if err != nil {
					return err
				}
				if err := e.Set("input", input); err != nil {
					return err
				}
				return r.Throw(e)
			}
			baseURL, ok := whatwgurl.Parse(resolved, nil)
			if !ok {
				return js.Value{}, invalidURL(resolved)
			}
			pkgURL, ok := whatwgurl.Parse("./package.json", baseURL)
			if !ok {
				return js.Value{}, invalidURL("./package.json")
			}
			windows := filepath.Separator == '\\'
			for {
				pathname := pkgURL.Pathname()
				if strings.HasSuffix(pathname, "/node_modules/package.json") {
					break
				}
				path, _, ok := whatwgurl.FileURLToPath(pkgURL, windows)
				if !ok {
					return js.Value{}, invalidURL(resolved)
				}
				pc, err := get(path, resolved, "")
				if err != nil {
					return js.Value{}, err
				}
				if pc != nil {
					return serialize(pc)
				}
				next, ok := whatwgurl.Parse("../package.json", pkgURL)
				if !ok {
					return js.Value{}, invalidURL("../package.json")
				}
				if next.Pathname() == pathname {
					break
				}
				pkgURL = next
			}
			path, _, _ := whatwgurl.FileURLToPath(pkgURL, windows)
			return r.ToValue(path)
		},
		// The compile cache (module.enableCompileCache, node's CompileCacheHandler): the units of
		// the modules compiled once it is enabled are kept in <dir>/<build> and read back.
		"enableCompileCache": func(call js.FunctionCall) (js.Value, error) {
			dir := call.Argument(0)
			if !dir.IsString() {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "cacheDir should be a string"))
			}
			return r.ToValue(cc.enable(dir.String()))
		},
		"getCompileCacheDir": func(js.FunctionCall) (js.Value, error) { return r.ToValue(cc.root) },
		"flushCompileCache": func(call js.FunctionCall) (js.Value, error) {
			if keep := call.Argument(0); !keep.IsUndefined() && !keep.IsBool() {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "keepDeserializedCache should be a boolean"))
			}
			r.FlushCompileCache()
			return js.Value{}, nil
		},
		// TypeScript's transpiled sources are not kept: each run strips types again.
		"getCompileCacheEntry":  func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
		"saveCompileCacheEntry": func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
	}
	if err := goutil.SetFuncs(r, o, fns, "readPackageJSON", "getNearestParentPackageJSONType",
		"getNearestParentPackageJSON", "getPackageScopeConfig", "enableCompileCache", "getCompileCacheDir",
		"flushCompileCache", "getCompileCacheEntry", "saveCompileCacheEntry"); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("compileCacheStatus", []any{"FAILED", "ENABLED", "ALREADY_ENABLED", "DISABLED"}); err != nil {
		return js.Value{}, err
	}
	types, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i, k := range []string{"kCommonJS", "kESM", "kStrippedTypeScript", "kTransformedTypeScript", "kTransformedTypeScriptWithSourceMaps"} {
		if err := types.Set(k, i); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("cachedCodeTypes", types)
}

// CompileCacheEnableStatus.
const (
	compileCacheFailed = iota
	compileCacheEnabled
	compileCacheAlreadyEnabled
	compileCacheDisabled
)

// compileCache is node's compile cache handler of one environment: root is the directory with the
// build's tag once enabled.
type compileCache struct {
	r    *js.Runtime
	host *nodehost.State
	root string
}

// enable is Environment::EnableCompileCache: [status, message, directory].
func (c *compileCache) enable(dir string) []any {
	if _, ok := c.host.Host.LookupEnv("NODE_DISABLE_COMPILE_CACHE"); ok {
		return []any{compileCacheDisabled, "Disabled by NODE_DISABLE_COMPILE_CACHE", ""}
	}
	if c.root != "" {
		return []any{compileCacheAlreadyEnabled, "", c.root}
	}
	abs, err := c.host.Abs(dir)
	if err != nil {
		return []any{compileCacheFailed, "Cannot create cache directory: " + err.Error(), ""}
	}
	cache, err := c.r.OpenCompileCache(abs)
	if err != nil {
		return []any{compileCacheFailed, "Cannot create cache directory: " + errText(err), ""}
	}
	c.host.CompileCache = cache
	c.root = cache.Dir()
	return []any{compileCacheEnabled, "", abs}
}

// errText is err's message without the operation and path an *fs.PathError adds, as uv_strerror
// gives it.
func errText(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}
