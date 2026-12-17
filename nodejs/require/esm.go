package require

// Node's ES module loader, on the engine's module host (js.ModuleHost): resolution by node's
// ESM_RESOLVE (relative and absolute specifiers, file: URLs, node: and bare core modules, packages in
// node_modules with "exports", "imports" and self-reference, "main" as the fallback), formats by
// node's rules (.mjs, .cjs, .json, and .js by the package scope's "type"), and the translators that
// make a module out of each format:
//
//	module    the file's source, compiled as a Module
//	commonjs  a module over the CommonJS loader: evaluating it runs the file through require's
//	          loader (once; a module already required is not run again), and its exports are
//	          module.exports as "default" and "module.exports", plus the names cjs-module-lexer finds
//	json      `with { type: "json" }` only: the parsed file as "default"
//	builtin   a core module: its exports object as "default", and each of its keys
//
// A module's key is its URL (file:///..., node:fs), as node's module map is keyed. import.meta
// carries node's dirname, filename, resolve and url.
//
// The other direction, require() of an ES module, is node 23's: the graph is evaluated
// synchronously and the namespace returned, ERR_REQUIRE_ASYNC_MODULE when the graph has top-level
// await, ERR_REQUIRE_CYCLE_MODULE when the module is still being evaluated.

import (
	"encoding/base64"
	"errors"
	"net/url"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
)

// internalReferrer is the referrer of the requests this package makes itself (a require of an ES
// module, the main entry point, a facade): its specifier is already a module key. No module or
// script is named with a NUL, so no JS request can carry it.
const internalReferrer = "\x00node:internal"

// The formats of the modules the loader has resolved, by key.
const (
	fmtModule   = "module"
	fmtCommonJS = "commonjs"
	fmtJSON     = "json"
	fmtBuiltin  = "builtin"
	fmtFacade   = "facade" // the namespace a require() of an ES module with a default export returns
)

// facadePrefix keys a facade: facadePrefix + the key of the module it wraps.
const facadePrefix = "node:internal/require-facade?"

// metaHost is the import.meta property through which a synthetic module (a commonjs or builtin
// translation, which this package writes) reaches back into the loader. Only those modules' own
// import.meta objects carry it, and no other code can reach another module's import.meta.
const metaHost = "\x00warp"

// pathToFileURL is node's url.pathToFileURL for an absolute path.
func pathToFileURL(p string) string {
	if runtime.GOOS == "windows" {
		p = "/" + filepath.ToSlash(p)
	}
	u := url.URL{Scheme: "file", Path: p}
	s := u.String()
	if !strings.HasPrefix(s, "file://") { // url.URL writes "file:" + path when there is no host
		s = "file://" + strings.TrimPrefix(s, "file:")
	}
	return s
}

// fileURLToPath is node's url.fileURLToPath: the path of a file: URL, its query and fragment dropped.
func fileURLToPath(u string) (string, error) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "file" {
		return "", errors.New("not a file URL: " + u)
	}
	p := pu.Path
	if runtime.GOOS == "windows" {
		p = filepath.FromSlash(strings.TrimPrefix(p, "/"))
	}
	return p, nil
}

// referrerURL maps an engine request's referrer to the URL node would resolve against: a module's
// key, the file URL of a script (a CommonJS module, or the main script, named by its path), or the
// working directory for none.
func (r *RequireModule) referrerURL(referrer string) string {
	switch {
	case strings.HasPrefix(referrer, facadePrefix):
		return strings.TrimPrefix(referrer, facadePrefix)
	case strings.HasPrefix(referrer, "file:"), strings.HasPrefix(referrer, "node:"), strings.HasPrefix(referrer, "data:"):
		return referrer
	case filepath.IsAbs(referrer):
		return pathToFileURL(referrer)
	}
	wd, err := nodehost.Of(r.runtime).Cwd()
	if err != nil {
		wd = "/"
	}
	return pathToFileURL(wd) + "/"
}

// resolveRequest is the host's Resolve: node's defaultResolve, then validateAttributes.
func (r *RequireModule) resolveRequest(req js.ModuleRequest) (string, error) {
	if req.Referrer == internalReferrer {
		return req.Specifier, nil // the caller registered its format
	}
	key, format, err := r.esmResolve(req.Specifier, r.referrerURL(req.Referrer))
	// node validates the attributes when it creates a module job; a module already loaded with the
	// same "type" reuses its job, and nothing is validated again.
	if job := key + "\x00" + req.Attributes["type"]; err == nil && !r.jobs[job] {
		if err = validateAttributes(key, format, req.Attributes); err == nil {
			r.jobs[job] = true
		}
	}
	if err == nil && strings.HasPrefix(key, "file:") {
		if path, perr := fileURLToPath(key); perr == nil && r.sealedOut(path) {
			err = newNodeError("Error", "ERR_MODULE_NOT_FOUND", "Cannot find module '"+path+"' in the sealed archive")
		}
	}
	if err != nil {
		return "", r.throwErr(err)
	}
	r.formats[key] = format
	return key, nil
}

// throwErr makes a resolver error what the engine throws.
func (r *RequireModule) throwErr(err error) error {
	var ne *nodeError
	if errors.As(err, &ne) {
		return nerrors.Throw(ne.toJS(r.runtime))
	}
	return err
}

var formatType = map[string]string{fmtBuiltin: "", fmtCommonJS: "", fmtModule: "", fmtJSON: "json"}

// validateAttributes is node's (lib/internal/modules/esm/assert.js).
func validateAttributes(key, format string, attrs map[string]string) error {
	names := make([]string, 0, len(attrs))
	for k := range attrs {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if k != "type" {
			return newNodeError("TypeError", "ERR_IMPORT_ATTRIBUTE_UNSUPPORTED", `Import attribute "`+k+`" with value "`+attrs[k]+`" is not supported`)
		}
	}
	want, known := formatType[format]
	if !known {
		return nil
	}
	typ, has := attrs["type"]
	switch {
	case want == "" && !has, has && typ == want:
		return nil
	case !has:
		return newNodeError("TypeError", "ERR_IMPORT_ATTRIBUTE_MISSING", `Module "`+key+`" needs an import attribute of "type: `+want+`"`)
	case typ != "json":
		return newNodeError("TypeError", "ERR_IMPORT_ATTRIBUTE_UNSUPPORTED", `Import attribute "type" with value "`+typ+`" is not supported`)
	}
	return newNodeError("TypeError", "ERR_IMPORT_ATTRIBUTE_TYPE_INCOMPATIBLE", `Module "`+key+`" is not of type "`+typ+`"`)
}

// isRelOrAbs is node's shouldBeTreatedAsRelativeOrAbsolutePath.
func isRelOrAbs(spec string) bool {
	if spec == "" {
		return false
	}
	if spec[0] == '/' {
		return true
	}
	if spec[0] == '.' {
		if len(spec) == 1 || spec[1] == '/' {
			return true
		}
		if spec[1] == '.' && (len(spec) == 2 || spec[2] == '/') {
			return true
		}
	}
	return false
}

// esmResolve is node's defaultResolve / moduleResolve: the key of the module spec names from
// parentURL, and its format.
func (r *RequireModule) esmResolve(spec, parentURL string) (key, format string, err error) {
	base := parentURL
	parentFile := ""
	if p, perr := fileURLToPath(parentURL); perr == nil {
		base, parentFile = p, p
		if strings.HasSuffix(parentURL, "/") {
			parentFile = filepath.Join(p, "_") // a directory base: resolve inside it
		}
	}
	var resolved string // a file: URL
	switch {
	case isRelOrAbs(spec):
		bu, perr := url.Parse(parentURL)
		ru, rerr := url.Parse(spec)
		if perr != nil || rerr != nil || bu.Scheme != "file" {
			return "", "", newNodeError("TypeError", "ERR_UNSUPPORTED_RESOLVE_REQUEST",
				`Failed to resolve module specifier "`+spec+`" from "`+parentURL+`": Invalid relative URL or base scheme is not hierarchical.`)
		}
		resolved = bu.ResolveReference(ru).String()
	case spec[0] == '#' && parentFile != "":
		p, err := r.packageImportsResolve(spec, parentFile, importConditions, base)
		if err != nil {
			return "", "", err
		}
		if strings.HasPrefix(p, "node:") {
			return p, fmtBuiltin, nil
		}
		resolved = pathToFileURL(p)
	case canParseURL(spec):
		scheme := strings.ToLower(spec[:strings.IndexByte(spec, ':')])
		switch scheme {
		case "node":
			name := spec[len("node:"):]
			if !isBuiltinName(name) {
				return "", "", newNodeError("Error", "ERR_UNKNOWN_BUILTIN_MODULE", "No such built-in module: "+spec)
			}
			return "node:" + name, fmtBuiltin, nil
		case "file":
			resolved = spec
		case "data":
			return dataURLModule(spec)
		default:
			return "", "", newNodeError("Error", "ERR_UNSUPPORTED_ESM_URL_SCHEME",
				"Only URLs with a scheme in: file and data are supported by the default ESM loader. Received protocol '"+scheme+":'")
		}
	default:
		if strings.HasPrefix(parentURL, "data:") && !isBuiltinName(spec) { // no packages from a data: module
			return "", "", newNodeError("TypeError", "ERR_UNSUPPORTED_RESOLVE_REQUEST",
				`Failed to resolve module specifier "`+spec+`" from "`+parentURL+`": Invalid relative URL or base scheme is not hierarchical.`)
		}
		if parentFile == "" {
			parentFile = filepath.Join(r.cwd(), "_")
		}
		p, err := r.packageResolve(spec, parentFile, importConditions, base)
		if err != nil {
			return "", "", r.withCJSHint(err, spec, parentFile)
		}
		if strings.HasPrefix(p, "node:") {
			return p, fmtBuiltin, nil
		}
		resolved = pathToFileURL(p)
	}
	key, err = r.finalizeResolution(resolved, base)
	if err != nil {
		if isRelOrAbs(spec) || strings.HasPrefix(spec, "file:") {
			hintSpec := spec
			if strings.HasPrefix(spec, "file:") {
				hintSpec, _ = fileURLToPath(spec)
			}
			err = r.withCJSHint(err, hintSpec, parentFile)
		}
		return "", "", err
	}
	format, err = r.fileFormat(key)
	return key, format, err
}

func (r *RequireModule) cwd() string {
	wd, err := nodehost.Of(r.runtime).Cwd()
	if err != nil {
		return "/"
	}
	return wd
}

// finalizeResolution is node's: no encoded separators, not a directory, a file that exists, and its
// real path (symlinks resolved).
func (r *RequireModule) finalizeResolution(resolved, base string) (string, error) {
	u, err := url.Parse(resolved)
	if err != nil {
		return "", err
	}
	if lp := strings.ToLower(u.EscapedPath()); strings.Contains(lp, "%2f") || strings.Contains(lp, "%5c") {
		return "", errInvalidModuleSpecifier(u.EscapedPath(), `must not include encoded "/" or "\" characters`, base)
	}
	path, err := fileURLToPath(resolved)
	if err != nil {
		return "", err
	}
	isFile, isDir := r.stat(strings.TrimSuffix(path, "/"))
	if isDir {
		e := newNodeError("Error", "ERR_UNSUPPORTED_DIR_IMPORT", "Directory import '"+path+"' is not supported resolving ES modules imported from "+base)
		e.url = resolved
		return "", e
	}
	if !isFile {
		e := newNodeError("Error", "ERR_MODULE_NOT_FOUND", "Cannot find module '"+path+"' imported from "+base)
		e.url = resolved
		return "", e
	}
	real := r.resolvePath("", path)
	out := pathToFileURL(real)
	if u.RawQuery != "" || u.ForceQuery {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out, nil
}

// stat reports whether path is a file or a directory. With a custom source loader there is no file
// system to ask: a path is a file when the loader has it, and nothing is a directory.
func (r *RequireModule) stat(path string) (isFile, isDir bool) {
	if r.r.srcLoader != nil {
		_, err := r.source(path)
		return err == nil, false
	}
	st := nodehost.Of(r.runtime)
	ap, err := st.Abs(path)
	if err != nil {
		return false, false
	}
	fi, err := st.Host.FS.Stat(ap)
	if err != nil {
		return false, false
	}
	return fi.Mode().IsRegular(), fi.IsDir()
}

// withCJSHint is node's decorateErrorWithCommonJSHints: to a not-found error it adds what the
// CommonJS resolver would have found ("Did you mean to import "./x.js"?").
func (r *RequireModule) withCJSHint(err error, spec, parentFile string) error {
	ne, ok := err.(*nodeError)
	if !ok || (ne.code != "ERR_MODULE_NOT_FOUND" && ne.code != "ERR_UNSUPPORTED_DIR_IMPORT") || parentFile == "" {
		return err
	}
	found, ferr := r.resolveFilename(spec, parentFile)
	if ferr != nil || found == "" || strings.HasPrefix(found, "node:") {
		return err
	}
	if isRelOrAbs(spec) && spec[0] == '.' {
		rel, rerr := filepath.Rel(filepath.Dir(parentFile), found)
		if rerr != nil {
			return err
		}
		found = filepath.ToSlash(rel)
		if !strings.HasPrefix(found, "../") {
			found = "./" + found
		}
	} else if spec[0] != '/' && spec[0] != '.' {
		pkg := spec
		if i := strings.IndexByte(spec, '/'); i >= 0 {
			pkg = spec[:i]
		}
		needle := string(filepath.Separator) + "node_modules" + string(filepath.Separator) + pkg + string(filepath.Separator)
		if i := strings.LastIndex(found, needle); i >= 0 {
			parts := strings.Split(found[i+len(needle):], string(filepath.Separator))
			for k, p := range parts {
				parts[k] = url.PathEscape(p)
			}
			found = pkg + "/" + strings.Join(parts, "/")
		} else {
			found = pathToFileURL(found)
		}
	}
	if found == spec {
		return err
	}
	q := strconv.Quote(found)
	cp := *ne
	cp.msg += "\nDid you mean to import " + q + "?"
	return &cp
}

// packageResolve is node's: a core module, the package itself (self-reference through "exports"),
// or the nearest node_modules/<name> above parentFile; through its "exports" when it has them, else
// its "main" (legacyMainResolve) or the subpath as a file. The result is a path or "node:<name>".
func (r *RequireModule) packageResolve(spec, parentFile string, conditions []string, base string) (string, error) {
	if isBuiltinName(spec) {
		return "node:" + spec, nil
	}
	name, sub, ok := parsePackageName(spec)
	if !ok {
		return "", errInvalidModuleSpecifier(spec, "is not a valid package name", base)
	}
	if pc := r.packageScope(parentFile); pc != nil && pc.exports != nil && pc.name == name {
		return r.packageExportsResolve(pc.path, sub, pc.exports, conditions, base)
	}
	dir := filepath.Dir(parentFile)
	for {
		if filepath.Base(dir) != "node_modules" {
			pkgDir := filepath.Join(dir, "node_modules", name)
			if _, isDir := r.stat(pkgDir); isDir || r.r.srcLoader != nil {
				pc := r.readPackage(filepath.Join(pkgDir, "package.json"))
				if pc.exists || r.r.srcLoader == nil {
					if pc.exports != nil {
						return r.packageExportsResolve(pc.path, sub, pc.exports, conditions, base)
					}
					if sub == "." {
						return r.legacyMainResolve(pkgDir, pc, base)
					}
					return filepath.Join(pkgDir, filepath.FromSlash(sub)), nil
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", newNodeError("Error", "ERR_MODULE_NOT_FOUND", "Cannot find package '"+name+"' imported from "+base)
}

// legacyMainResolve is node's: "main", with the CommonJS extensions and index files tried, then
// the package's index files.
func (r *RequireModule) legacyMainResolve(pkgDir string, pc *packageConfig, base string) (string, error) {
	var tries []string
	if pc.main != "" {
		m := filepath.Join(pkgDir, filepath.FromSlash(pc.main))
		tries = append(tries, m, m+".js", m+".json", m+".node",
			filepath.Join(m, "index.js"), filepath.Join(m, "index.json"), filepath.Join(m, "index.node"))
	}
	tries = append(tries, filepath.Join(pkgDir, "index.js"), filepath.Join(pkgDir, "index.json"), filepath.Join(pkgDir, "index.node"))
	for _, p := range tries {
		if isFile, _ := r.stat(p); isFile {
			return p, nil
		}
	}
	return "", newNodeError("Error", "ERR_MODULE_NOT_FOUND", "Cannot find package '"+pkgDir+string(filepath.Separator)+"' imported from "+base)
}

// fileFormat is node's getFileProtocolModuleFormat: by extension, and for a .js (or extensionless)
// file by its package scope's "type" — or, when no package.json says, by its syntax (node 23's
// module syntax detection).
func (r *RequireModule) fileFormat(key string) (string, error) {
	path, err := fileURLToPath(key)
	if err != nil {
		return "", err
	}
	if r.r.compiled != nil {
		if f, ok := r.r.compiled.Format(path); ok {
			return f, nil
		}
	}
	ext := filepath.Ext(path)
	if strings.HasPrefix(filepath.Base(path), ".") && strings.Count(filepath.Base(path), ".") == 1 {
		ext = ""
	}
	switch ext {
	case ".mjs":
		return fmtModule, nil
	case ".cjs":
		return fmtCommonJS, nil
	case ".json":
		return fmtJSON, nil
	case ".js", "":
		switch r.packageType(path) {
		case "module":
			return fmtModule, nil
		case "commonjs":
			return fmtCommonJS, nil
		}
		if src, err := r.source(path); err == nil {
			isModule, err := r.containsModuleSyntax(path, string(src), true)
			if err != nil {
				return "", err
			}
			if isModule {
				return fmtModule, nil
			}
		}
		return fmtCommonJS, nil
	}
	return "", newNodeError("TypeError", "ERR_UNKNOWN_FILE_EXTENSION", `Unknown file extension "`+ext+`" for `+path)
}

// containsModuleSyntax is node's detection of ES module syntax in a file no package.json types: it
// is an ES module when it does not compile as CommonJS and does as a Module (import/export
// declarations, import.meta, top-level await). checkCJS false is for a caller that already saw it
// fail as CommonJS. Node warns, once per package.json, when one exists without a "type".
func (r *RequireModule) containsModuleSyntax(path, src string, checkCJS bool) (bool, error) {
	if isModule, ok := r.detected[path]; ok {
		return isModule, nil
	}
	isModule := !checkCJS
	if checkCJS {
		_, err := r.runtime.CompileFunction(js.Value{}, src, js.ScriptOrigin{Name: path}, CJSParams, nil)
		isModule = err != nil
	}
	isModule = isModule && r.runtime.CheckSyntax(src, true) == nil
	r.detected[path] = isModule
	if isModule {
		if pc := r.packageScope(path); pc != nil && !r.typeless[pc.path] &&
			!strings.Contains(filepath.ToSlash(path), "/node_modules/") {
			r.typeless[pc.path] = true
			return isModule, r.emitWarning("Module type of "+pathToFileURL(path)+" is not specified and it doesn't parse as CommonJS.\n"+
				"Reparsing as ES module because module syntax was detected. This incurs a performance overhead.\n"+
				"To eliminate this warning, add \"type\": \"module\" to "+pc.path+".", "MODULE_TYPELESS_PACKAGE_JSON")
		}
	}
	return isModule, nil
}

// emitWarning is process.emitWarning(msg, { code }), when the process module is loaded. A warning
// is best effort: what the call throws in JS does not fail the load that triggered it.
func (r *RequireModule) emitWarning(msg, code string) error {
	proc, err := r.runtime.Get("process")
	if err != nil {
		return err
	}
	if !proc.IsObject() {
		return nil
	}
	emit, err := proc.Get("emitWarning")
	if err != nil {
		return err
	}
	if !emit.IsFunction() {
		return nil
	}
	opts, err := r.runtime.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("code", code); err != nil {
		return err
	}
	text, err := r.runtime.ToValue(msg)
	if err != nil {
		return err
	}
	_, err = emit.Call(proc, text, opts)
	var ex *js.Exception
	if errors.As(err, &ex) {
		return nil
	}
	return err
}

// isBuiltinName reports a core module that may be named without the node: scheme.
func isBuiltinName(name string) bool {
	_, ok := builtin[name]
	return ok
}

// ── load: the translators ───────────────────────────────────────────────────────────────────────

// loadSource is the host's Load: the source of the module key names, by its format.
func (r *RequireModule) loadSource(key string) (string, error) {
	switch r.formats[key] {
	case fmtModule:
		buf, err := r.moduleBytes(key)
		if err != nil {
			return "", err
		}
		return string(buf), nil
	case fmtJSON:
		buf, err := r.moduleBytes(key)
		if err != nil {
			return "", err
		}
		return "export default JSON.parse('" + template.JSEscapeString(string(buf)) + "');\n", nil
	case fmtCommonJS:
		path, err := fileURLToPath(key)
		if err != nil {
			return "", err
		}
		return syntheticSource(r.cjsExportNames(path, map[string]bool{})), nil
	case fmtBuiltin:
		mod, err := r.loadNative(strings.TrimPrefix(key, "node:"))
		if err != nil {
			return "", err
		}
		exports, err := mod.Get("exports")
		if err != nil {
			return "", err
		}
		names, err := exports.Keys()
		if err != nil {
			return "", err
		}
		return syntheticSource(names), nil
	case fmtFacade:
		target := strconv.Quote(strings.TrimPrefix(key, facadePrefix))
		return "export * from " + target + ";\nexport { default } from " + target + ";\nexport const __esModule = true;\n", nil
	}
	return "", errors.New("module " + key + " was never resolved")
}

// moduleBytes is the source of a file: or data: module.
func (r *RequireModule) moduleBytes(key string) ([]byte, error) {
	if strings.HasPrefix(key, "data:") {
		_, body, err := parseDataURL(key)
		return body, err
	}
	path, err := fileURLToPath(key)
	if err != nil {
		return nil, err
	}
	return r.source(path)
}

// parseDataURL splits a data: URL into its MIME type and its (percent- or base64-decoded) body.
func parseDataURL(u string) (mime string, body []byte, err error) {
	rest := strings.TrimPrefix(u, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return "", nil, newNodeError("TypeError", "ERR_INVALID_URL", "Invalid URL")
	}
	meta, data := rest[:comma], rest[comma+1:]
	mime = meta
	if i := strings.IndexByte(meta, ';'); i >= 0 {
		mime = meta[:i]
	}
	if strings.HasSuffix(meta, ";base64") {
		body, err = base64.StdEncoding.DecodeString(strings.TrimRight(data, "="))
		if err != nil {
			body, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(data, "="))
		}
		return mime, body, err
	}
	s, err := url.PathUnescape(data)
	return mime, []byte(s), err
}

// dataURLModule is a data: URL's module: its key is the URL, its format its MIME type's (node's
// mimeToFormat: JavaScript, or JSON).
func dataURLModule(spec string) (string, string, error) {
	mime, _, err := parseDataURL(spec)
	if err != nil {
		return "", "", err
	}
	switch strings.ToLower(mime) {
	case "text/javascript", "application/javascript":
		return spec, fmtModule, nil
	case "application/json":
		return spec, fmtJSON, nil
	}
	return "", "", newNodeError("RangeError", "ERR_UNKNOWN_MODULE_FORMAT", "Unknown module format: "+mime+" for URL "+spec)
}

// syntheticSource is the module a commonjs or builtin translation evaluates: the loader hands it
// the exports object and the value of each name (undefined for one the object does not have), which
// it exports as "default", "module.exports" and those names. Every name is bound by its string form
// (`export { v as "name" }`), so any string can be one.
func syntheticSource(names []string) string {
	var b strings.Builder
	b.WriteString("const $ = import.meta[\"\\u0000warp\"]();\n")
	b.WriteString("export { $0 as default, $0 as \"module.exports\" };\nconst $0 = $[0];\n")
	n := 0
	for _, name := range names {
		if name == "default" || name == "module.exports" {
			continue
		}
		n++
		v := "$" + strconv.Itoa(n)
		b.WriteString("const " + v + " = $[" + strconv.Itoa(n) + "];\nexport { " + v + " as " + jsQuote(name) + " };\n")
	}
	return b.String()
}

// jsQuote renders s as a JS string literal.
func jsQuote(s string) string {
	return "\"" + template.JSEscapeString(s) + "\""
}

// syntheticNames are the names syntheticSource(names) binds, in the order it binds them.
func syntheticNames(names []string) []string {
	var out []string
	for _, name := range names {
		if name != "default" && name != "module.exports" {
			out = append(out, name)
		}
	}
	return out
}

// cjsExportNames is node's cjsPreparseModuleExports: the names cjs-module-lexer finds in the file,
// plus those of the modules it reexports (module.exports = require(...), __exportStar), which are
// resolved as require() would resolve them.
func (r *RequireModule) cjsExportNames(path string, seen map[string]bool) []string {
	if names, ok := r.cjsNames[path]; ok {
		return names
	}
	if seen[path] {
		return nil
	}
	seen[path] = true
	var res cjsExports
	if ex, re, ok := r.compiledExports(path); ok {
		res = cjsExports{exports: ex, reexports: re}
	} else {
		buf, err := r.source(path)
		if err == nil {
			res, err = parseCJS(string(buf), false)
		}
		if err != nil {
			res = cjsExports{}
		}
	}
	names := append([]string(nil), res.exports...)
	has := map[string]bool{}
	for _, n := range names {
		has[n] = true
	}
	for _, re := range res.reexports {
		dep, rerr := r.resolveFilename(re, path)
		if rerr != nil || strings.HasPrefix(dep, "node:") {
			continue
		}
		if f, _ := r.cjsFormat(dep); f != fmtCommonJS {
			continue
		}
		for _, n := range r.cjsExportNames(dep, seen) {
			if n != "default" && !has[n] {
				has[n] = true
				names = append(names, n)
			}
		}
	}
	r.cjsNames[path] = names
	return names
}

// ── import.meta ─────────────────────────────────────────────────────────────────────────────────

// importMeta is node's initializeImportMeta (dirname, filename, resolve, url), and for a
// synthetic module the function that evaluates it.
func (r *RequireModule) importMeta(key string, meta js.Value) error {
	vm := r.runtime
	switch r.formats[key] {
	case fmtCommonJS, fmtBuiltin:
		evaluate, err := vm.NewFunction("", func(js.FunctionCall) (js.Value, error) {
			return r.evaluateSynthetic(key)
		})
		if err != nil {
			return err
		}
		return meta.Set(metaHost, evaluate)
	}
	if strings.HasPrefix(key, "file:") {
		if p, err := fileURLToPath(key); err == nil {
			if err := meta.Set("dirname", filepath.Dir(p)); err != nil {
				return err
			}
			if err := meta.Set("filename", p); err != nil {
				return err
			}
		}
	}
	resolve, err := vm.NewFunction("resolve", func(call js.FunctionCall) (js.Value, error) {
		spec := call.Argument(0).String()
		k, _, err := r.esmResolve(spec, key)
		if err != nil {
			if ne, ok := err.(*nodeError); ok && ne.url != "" && (ne.code == "ERR_MODULE_NOT_FOUND" || ne.code == "ERR_UNSUPPORTED_DIR_IMPORT") {
				return vm.ToValue(ne.url)
			}
			return js.Value{}, r.throwErr(err)
		}
		return vm.ToValue(k)
	})
	if err != nil {
		return err
	}
	if err := meta.Set("resolve", resolve); err != nil {
		return err
	}
	return meta.Set("url", key)
}

// evaluateSynthetic is the evaluation of a commonjs or builtin translation: [exports, the value of
// each name].
func (r *RequireModule) evaluateSynthetic(key string) (js.Value, error) {
	vm := r.runtime
	var exports js.Value
	var names []string
	if r.formats[key] == fmtBuiltin {
		mod, err := r.loadNative(strings.TrimPrefix(key, "node:"))
		if err != nil {
			return js.Value{}, err
		}
		if exports, err = mod.Get("exports"); err != nil {
			return js.Value{}, err
		}
		if names, err = exports.Keys(); err != nil {
			return js.Value{}, err
		}
	} else {
		path, err := fileURLToPath(key)
		if err != nil {
			return js.Value{}, err
		}
		mod := r.modules[path]
		if !mod.IsObject() {
			if mod, err = r.loadModule(path, r.parents[path]); err != nil {
				return js.Value{}, err
			}
		}
		if exports, err = mod.Get("exports"); err != nil {
			return js.Value{}, err
		}
		names = r.cjsExportNames(path, map[string]bool{})
	}
	vals := []js.Value{exports}
	for _, n := range syntheticNames(names) {
		var v js.Value
		if exports.IsObject() {
			own, err := r.hasOwn(exports, n)
			if err != nil {
				return js.Value{}, err
			}
			if own {
				if v, err = r.getNoThrow(exports, n); err != nil {
					return js.Value{}, err
				}
			}
		}
		vals = append(vals, v)
	}
	return vm.NewArray(vals...)
}

// getNoThrow reads o[k], undefined when a getter throws (node's `try { value = exports[name] }`).
func (r *RequireModule) getNoThrow(o js.Value, k string) (js.Value, error) {
	v, err := o.Get(k)
	var ex *js.Exception
	if errors.As(err, &ex) {
		return js.Value{}, nil
	}
	return v, err
}

// hasOwn is Object.prototype.hasOwnProperty.call(o, k): o's [[GetOwnProperty]] of k (a proxy's
// trap answering) for an object; a string's own length and indices; false for any other value, and
// when the lookup throws in JS.
func (r *RequireModule) hasOwn(o js.Value, k string) (bool, error) {
	if !o.IsObject() {
		if !o.IsString() {
			return false, nil
		}
		if k == "length" {
			return true, nil
		}
		i, err := strconv.Atoi(k)
		return err == nil && i >= 0 && strconv.Itoa(i) == k && i < utf16Len(o.String()), nil
	}
	key, err := r.runtime.ToValue(k)
	if err != nil {
		return false, err
	}
	_, _, found, err := o.OwnDataProperty(key)
	var ex *js.Exception
	if errors.As(err, &ex) {
		return false, nil
	}
	return found, err
}

// utf16Len is the length of s in UTF-16 code units, a JS string's length.
func utf16Len(s string) int {
	n := 0
	for _, c := range s {
		n++
		if c > 0xFFFF {
			n++
		}
	}
	return n
}

// ── require() of an ES module ───────────────────────────────────────────────────────────────────

// requireESM runs the ES module at path for require() (node 23's loadESMFromCJS): its graph is
// evaluated synchronously and the result is its namespace — or its "module.exports" export when it
// has one, or, when it has a default export and no __esModule, a namespace that adds
// __esModule: true.
func (r *RequireModule) requireESM(path, parentFile string, module js.Value) (js.Value, error) {
	key := pathToFileURL(path)
	r.formats[key] = fmtModule
	vm := r.runtime
	ns, _, err := vm.EvaluateModule(internalReferrer, key, nil, r.requireCheck)
	if err != nil {
		var ge *js.ModuleGraphError
		if !errors.As(err, &ge) {
			return js.Value{}, err
		}
		if errors.Is(err, js.ErrAsyncModule) {
			msg := "require() cannot be used on an ESM graph with top-level await. Use import() instead. To see where the top-level await comes from, use --experimental-print-required-tla."
			if parentFile != "" {
				msg += "\n  From " + parentFile + " "
			}
			msg += "\n  Requiring " + path + " "
			return js.Value{}, r.throwErr(newNodeError("Error", "ERR_REQUIRE_ASYNC_MODULE", msg))
		}
		if ge.Request.Specifier != "" { // a module of the graph (node's getModuleJobForRequire)
			return js.Value{}, r.throwErr(cycleError("Module", ge.Request))
		}
		msg := "Cannot require() ES Module " + path + " in a cycle."
		if parentFile != "" {
			msg += " (from " + parentFile + ")"
		}
		msg += "A cycle involving require(esm) is disallowed to maintain invariants madated by the ECMAScript specificationTry making at least part of the dependency in the graph lazily loaded."
		return js.Value{}, r.throwErr(newNodeError("Error", "ERR_REQUIRE_CYCLE_MODULE", msg))
	}
	hasExports, err := r.hasOwn(ns, "module.exports")
	if err != nil {
		return js.Value{}, err
	}
	if hasExports {
		return ns.Get("module.exports")
	}
	hasDefault, err := r.hasOwn(ns, "default")
	if err != nil {
		return js.Value{}, err
	}
	hasESModule, err := r.hasOwn(ns, "__esModule")
	if err != nil {
		return js.Value{}, err
	}
	if !hasDefault || hasESModule {
		return ns, nil
	}
	fkey := facadePrefix + key
	r.formats[fkey] = fmtFacade
	facade, _, err := vm.EvaluateModule(internalReferrer, fkey, nil, nil)
	if err != nil {
		return js.Value{}, err
	}
	return facade, nil
}

// requireCheck is what node's getModuleJobForRequire refuses while it links a graph for require():
// an import of a CommonJS module whose body is running (the one whose require() started this, say).
func (r *RequireModule) requireCheck(req js.ModuleRequest, key string) error {
	if r.formats[key] != fmtCommonJS {
		return nil
	}
	path, err := fileURLToPath(key)
	if err != nil {
		return nil
	}
	if r.cjsExecuting[path] {
		return r.throwErr(cycleError("CommonJS Module", req))
	}
	return nil
}

// cycleError is ERR_REQUIRE_CYCLE_MODULE for an import inside a graph being require()d.
func cycleError(kind string, req js.ModuleRequest) *nodeError {
	msg := "Cannot import " + kind + " " + req.Specifier + " in a cycle."
	if p, err := fileURLToPath(req.Referrer); err == nil {
		msg += " (from " + p + ")"
	}
	return newNodeError("Error", "ERR_REQUIRE_CYCLE_MODULE", msg)
}

// ── the main entry point ────────────────────────────────────────────────────────────────────────

// IsESMEntry reports whether node runs file (an absolute path) as an ES module when it is the main
// entry point: a .mjs file, or a .js (or extensionless) file whose package scope has
// "type": "module".
func (r *RequireModule) IsESMEntry(file string) bool {
	f, err := r.fileFormat(pathToFileURL(file))
	return err == nil && f == fmtModule
}

// RunMain runs file (an absolute path) as node's main entry point: an ES module through the module
// loader, anything else as the CommonJS main module. For an ES module it returns the promise of the
// module's evaluation (it settles once top-level await does); for CommonJS, undefined.
func (r *RequireModule) RunMain(file string) (js.Value, error) {
	if !r.IsESMEntry(file) {
		_, err := r.requireAt(filepath.Dir(file), file, "")
		return js.Value{}, err
	}
	key := pathToFileURL(r.resolvePath("", file))
	r.formats[key] = fmtModule
	return r.runtime.ImportModule(internalReferrer, key, nil)
}
