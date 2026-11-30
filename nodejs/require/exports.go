package require

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// The package.json "exports" and "imports" resolution both loaders share: node's
// packageExportsResolve / packageImportsResolve / resolvePackageTarget
// (lib/internal/modules/esm/resolve.js), over file paths instead of URLs. A package is named by its
// package.json path; a subpath is "." or "./x".

// Conditions: what an ES module import matches, and what a CommonJS require matches (node 23's
// defaults, "module-sync" included since require(esm) is on).
var (
	importConditions  = []string{"node", "import", "module-sync"}
	requireConditions = []string{"node", "require", "module-sync"}
)

// nodeError is a Node.js error the resolvers raise, made into its JS form (toJS) where it is thrown.
type nodeError struct {
	ctor         string // "Error" or "TypeError"
	code         string
	msg          string
	url          string // the "url" property node puts on a not-found / directory error ("" for none)
	path         string // the "path" property of a CommonJS MODULE_NOT_FOUND
	requireStack []string
}

func (e *nodeError) Error() string { return e.code + ": " + e.msg }

func (e *nodeError) toJS(vm *js.Runtime) (js.Value, error) {
	var v js.Value
	var err error
	if e.code == "MODULE_NOT_FOUND" {
		// The CommonJS loader's own error: a plain Error with a code, not one of node's ERR_* errors
		// (whose name and stack carry the code).
		if v, err = vm.NewError(e.ctor, e.msg); err != nil {
			return js.Value{}, err
		}
		if err = v.Set("code", e.code); err != nil {
			return js.Value{}, err
		}
	} else {
		ctor, err := vm.Get(e.ctor)
		if err != nil {
			return js.Value{}, err
		}
		if v, err = nerrors.NewError(vm, ctor, e.code, "%s", e.msg); err != nil {
			return js.Value{}, err
		}
	}
	if e.url != "" {
		if err := v.Set("url", e.url); err != nil {
			return js.Value{}, err
		}
	}
	if e.path != "" {
		if err := v.Set("path", e.path); err != nil {
			return js.Value{}, err
		}
	}
	if e.requireStack != nil {
		if err := v.Set("requireStack", e.requireStack); err != nil {
			return js.Value{}, err
		}
	}
	return v, nil
}

func newNodeError(ctor, code, msg string) *nodeError {
	return &nodeError{ctor: ctor, code: code, msg: msg}
}

func importedFrom(base string) string {
	if base == "" {
		return ""
	}
	return " imported from " + base
}

// pkgPathOf is the package directory as node's messages print it: with a trailing separator.
func pkgPathOf(pkgJSON string) string { return filepath.Dir(pkgJSON) + string(filepath.Separator) }

func errPackagePathNotExported(pkgJSON, subpath, base string) *nodeError {
	if subpath == "." {
		return newNodeError("Error", "ERR_PACKAGE_PATH_NOT_EXPORTED",
			`No "exports" main defined in `+pkgPathOf(pkgJSON)+"package.json"+importedFrom(base))
	}
	return newNodeError("Error", "ERR_PACKAGE_PATH_NOT_EXPORTED",
		"Package subpath '"+subpath+`' is not defined by "exports" in `+pkgPathOf(pkgJSON)+"package.json"+importedFrom(base))
}

func errInvalidPackageConfig(pkgJSON, base, msg string) *nodeError {
	s := "Invalid package config " + pkgJSON
	if base != "" {
		s += " while importing " + base
	}
	return newNodeError("Error", "ERR_INVALID_PACKAGE_CONFIG", s+". "+msg)
}

// errInvalidPackageTarget is node's invalidPackageTarget: the target stringified (an object as
// compact JSON), then quoted as JSON in the message.
func errInvalidPackageTarget(pkgJSON, key string, target *jsonValue, isImports bool, base string) *nodeError {
	var t string
	switch target.kind {
	case jsonObject, jsonArray:
		t = target.compactJSON()
	default:
		t = target.str
	}
	q, _ := json.Marshal(t)
	related := target.kind == jsonString && !isImports && t != "" && !strings.HasPrefix(t, "./")
	var msg string
	if key == "." {
		msg = `Invalid "exports" main target ` + string(q) + " defined in the package config " + pkgPathOf(pkgJSON) + "package.json" + importedFrom(base)
	} else {
		kind := "exports"
		if isImports {
			kind = "imports"
		}
		msg = `Invalid "` + kind + `" target ` + string(q) + " defined for '" + key + "' in the package config " + pkgPathOf(pkgJSON) + "package.json" + importedFrom(base)
	}
	if related {
		msg += `; targets must start with "./"`
	}
	return newNodeError("Error", "ERR_INVALID_PACKAGE_TARGET", msg)
}

func errInvalidModuleSpecifier(request, reason, base string) *nodeError {
	return newNodeError("TypeError", "ERR_INVALID_MODULE_SPECIFIER", `Invalid module "`+request+`" `+reason+importedFrom(base))
}

// compactJSON is JSON.stringify(v, null, ”).
func (v *jsonValue) compactJSON() string {
	var b strings.Builder
	v.writeJSON(&b)
	return b.String()
}

func (v *jsonValue) writeJSON(b *strings.Builder) {
	switch v.kind {
	case jsonNull:
		b.WriteString("null")
	case jsonBool, jsonNumber:
		b.WriteString(v.str)
	case jsonString:
		q, _ := json.Marshal(v.str)
		b.Write(q)
	case jsonArray:
		b.WriteByte('[')
		for i, it := range v.items {
			if i > 0 {
				b.WriteByte(',')
			}
			it.writeJSON(b)
		}
		b.WriteByte(']')
	case jsonObject:
		b.WriteByte('{')
		for i, k := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			q, _ := json.Marshal(k)
			b.Write(q)
			b.WriteByte(':')
			v.obj[k].writeJSON(b)
		}
		b.WriteByte('}')
	}
}

var (
	// invalidSegmentRegEx also matches an empty segment, which node only warns about (deprecated);
	// what it throws for is deprecatedInvalidSegmentRegEx: ".", "..", "node_modules", encoded or not.
	deprecatedInvalidSegmentRegEx = regexp.MustCompile(`(?i)(^|\\|/)((\.|%2e)(\.|%2e)?|(n|%6e|%4e)(o|%6f|%4f)(d|%64|%44)(e|%65|%45)(_|%5f)(m|%6d|%4d)(o|%6f|%4f)(d|%64|%44)(u|%75|%55)(l|%6c|%4c)(e|%65|%45)(s|%73|%53))(\\|/|$)`)
)

// exportsResolver carries one exports/imports resolution: the package, the conditions, and the base
// (the importing file, as node's messages print it; "" for a require).
type exportsResolver struct {
	r          *RequireModule
	pkgJSON    string
	conditions []string
	base       string
}

// packageExportsResolve resolves subpath of the package whose package.json is pkgJSON through its
// "exports". The result is a file path, not yet checked to exist.
func (r *RequireModule) packageExportsResolve(pkgJSON, subpath string, exports *jsonValue, conditions []string, base string) (string, error) {
	sugar, err := isConditionalExportsMainSugar(exports, pkgJSON, base)
	if err != nil {
		return "", err
	}
	if sugar {
		exports = &jsonValue{kind: jsonObject, keys: []string{"."}, obj: map[string]*jsonValue{".": exports}}
	}
	x := exportsResolver{r: r, pkgJSON: pkgJSON, conditions: conditions, base: base}
	if t, ok := exports.obj[subpath]; ok && exports.kind == jsonObject && !strings.Contains(subpath, "*") && !strings.HasSuffix(subpath, "/") {
		res, found, err := x.target(t, "", subpath, false, false)
		if err != nil {
			return "", err
		}
		if !found {
			return "", errPackagePathNotExported(pkgJSON, subpath, base)
		}
		return res, nil
	}
	best, bestSub := bestPattern(subpath, exports)
	if best != "" {
		res, found, err := x.target(exports.obj[best], bestSub, best, true, false)
		if err != nil {
			return "", err
		}
		if found {
			return res, nil
		}
	}
	return "", errPackagePathNotExported(pkgJSON, subpath, base)
}

// bestPattern is the pattern match loop packageExportsResolve and packageImportsResolve share: the
// "*" key that matches key with the longest prefix (patternKeyCompare), and what its "*" stands for.
func bestPattern(key string, obj *jsonValue) (best, sub string) {
	if obj.kind != jsonObject {
		return "", ""
	}
	for _, k := range obj.keys {
		star := strings.IndexByte(k, '*')
		if star < 0 || !strings.HasPrefix(key, k[:star]) {
			continue
		}
		trailer := k[star+1:]
		if len(key) >= len(k) && strings.HasSuffix(key, trailer) && patternKeyCompare(best, k) == 1 &&
			strings.LastIndexByte(k, '*') == star {
			best, sub = k, key[star:len(key)-len(trailer)]
		}
	}
	return best, sub
}

func patternKeyCompare(a, b string) int {
	ai, bi := strings.IndexByte(a, '*'), strings.IndexByte(b, '*')
	baseA, baseB := len(a), len(b)
	if ai >= 0 {
		baseA = ai + 1
	}
	if bi >= 0 {
		baseB = bi + 1
	}
	switch {
	case baseA > baseB:
		return -1
	case baseB > baseA:
		return 1
	case ai < 0:
		return 1
	case bi < 0:
		return -1
	case len(a) > len(b):
		return -1
	case len(b) > len(a):
		return 1
	}
	return 0
}

// isConditionalExportsMainSugar: "exports" is a string, an array, or an object of condition keys
// only — each of which means { ".": exports }. Mixing the two kinds of key is a config error.
func isConditionalExportsMainSugar(exports *jsonValue, pkgJSON, base string) (bool, error) {
	if exports.kind == jsonString || exports.kind == jsonArray {
		return true, nil
	}
	if exports.kind != jsonObject {
		return false, nil
	}
	sugar := false
	for i, k := range exports.keys {
		cur := k == "" || k[0] != '.'
		if i == 0 {
			sugar = cur
		} else if sugar != cur {
			return false, errInvalidPackageConfig(pkgJSON, base, `"exports" cannot contain some keys starting with '.' and some not. The exports object must either be an object of package subpath keys or an object of main entry condition name keys only.`)
		}
	}
	return sugar, nil
}

// packageImportsResolve resolves a "#name" specifier through the "imports" of the package scope of
// the importing file (node's packageImportsResolve).
func (r *RequireModule) packageImportsResolve(name, parentFile string, conditions []string, base string) (string, error) {
	if name == "#" || strings.HasPrefix(name, "#/") || strings.HasSuffix(name, "/") {
		return "", errInvalidModuleSpecifier(name, "is not a valid internal imports specifier name", base)
	}
	pc := r.packageScope(parentFile)
	if pc != nil && pc.imports != nil {
		x := exportsResolver{r: r, pkgJSON: pc.path, conditions: conditions, base: base}
		if t, ok := pc.imports.obj[name]; ok && !strings.Contains(name, "*") {
			res, found, err := x.target(t, "", name, false, true)
			if err != nil {
				return "", err
			}
			if found {
				return res, nil
			}
		} else if best, sub := bestPattern(name, pc.imports); best != "" {
			res, found, err := x.target(pc.imports.obj[best], sub, best, true, true)
			if err != nil {
				return "", err
			}
			if found {
				return res, nil
			}
		}
	}
	msg := `Package import specifier "` + name + `" is not defined`
	if pc != nil {
		msg += " in package " + pkgPathOf(pc.path) + "package.json"
	}
	return "", newNodeError("TypeError", "ERR_PACKAGE_IMPORT_NOT_DEFINED", msg+" imported from "+base)
}

// target is node's resolvePackageTarget. found is false for null / undefined (a null target, or no
// condition that applies), which the caller turns into its not-exported / not-defined error.
func (x exportsResolver) target(t *jsonValue, subpath, key string, pattern, isImports bool) (string, bool, error) {
	switch t.kind {
	case jsonString:
		return x.targetString(t, subpath, key, pattern, isImports)
	case jsonArray:
		if len(t.items) == 0 {
			return "", false, nil
		}
		var last error
		for _, item := range t.items {
			res, found, err := x.target(item, subpath, key, pattern, isImports)
			if err != nil {
				last = err
				if ne, ok := err.(*nodeError); ok && ne.code == "ERR_INVALID_PACKAGE_TARGET" {
					continue
				}
				return "", false, err
			}
			if found {
				return res, true, nil
			}
			last = nil
		}
		return "", false, last
	case jsonObject:
		for _, k := range t.keys {
			if isArrayIndex(k) {
				return "", false, errInvalidPackageConfig(x.pkgJSON, x.base, `"exports" cannot contain numeric property keys.`)
			}
		}
		for _, k := range t.keys {
			if k == "default" || contains(x.conditions, k) {
				res, found, err := x.target(t.obj[k], subpath, key, pattern, isImports)
				if err != nil {
					return "", false, err
				}
				if found {
					return res, true, nil
				}
			}
		}
		return "", false, nil
	case jsonNull:
		return "", false, nil
	}
	return "", false, errInvalidPackageTarget(x.pkgJSON, key, t, isImports, x.base)
}

// targetString is node's resolvePackageTargetString.
func (x exportsResolver) targetString(t *jsonValue, subpath, key string, pattern, isImports bool) (string, bool, error) {
	target := t.str
	if subpath != "" && !pattern && !strings.HasSuffix(target, "/") {
		return "", false, errInvalidPackageTarget(x.pkgJSON, key, t, isImports, x.base)
	}
	if !strings.HasPrefix(target, "./") {
		if isImports && !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "../") && !canParseURL(target) {
			spec := target + subpath
			if pattern {
				spec = strings.ReplaceAll(target, "*", subpath)
			}
			res, err := x.r.packageResolve(spec, x.pkgJSON, x.conditions, x.pkgJSON)
			if err != nil {
				return "", false, err
			}
			return res, true, nil
		}
		return "", false, errInvalidPackageTarget(x.pkgJSON, key, t, isImports, x.base)
	}
	if deprecatedInvalidSegmentRegEx.MatchString(target[2:]) {
		return "", false, errInvalidPackageTarget(x.pkgJSON, key, t, isImports, x.base)
	}
	pkgDir := filepath.Dir(x.pkgJSON)
	resolved := filepath.Join(pkgDir, filepath.FromSlash(target))
	if resolved != pkgDir && !strings.HasPrefix(resolved, pkgDir+string(filepath.Separator)) {
		return "", false, errInvalidPackageTarget(x.pkgJSON, key, t, isImports, x.base)
	}
	if subpath == "" {
		return resolved, true, nil
	}
	if deprecatedInvalidSegmentRegEx.MatchString(subpath) {
		request := key + subpath
		if pattern {
			request = strings.Replace(key, "*", subpath, 1)
		}
		kind := "exports"
		if isImports {
			kind = "imports"
		}
		return "", false, errInvalidModuleSpecifier(request,
			`request is not a valid match in pattern "`+key+`" for the "`+kind+`" resolution of `+x.pkgJSON, x.base)
	}
	if pattern {
		return filepath.Join(pkgDir, filepath.FromSlash(strings.ReplaceAll(target, "*", subpath))), true, nil
	}
	return filepath.Join(resolved, filepath.FromSlash(subpath)), true, nil
}

// canParseURL is URL.canParse for an absolute URL: a scheme, then ":".
func canParseURL(s string) bool {
	i := strings.IndexByte(s, ':')
	if i < 1 {
		return false
	}
	for k, c := range s[:i] {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case k > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

// isArrayIndex is node's: the key is the canonical string of an integer in [0, 2^32-1).
func isArrayIndex(k string) bool {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return false
	}
	var n uint64
	for _, c := range k {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + uint64(c-'0')
	}
	return n < 0xFFFFFFFF
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func init() {
	nerrors.RequireFunc = Func // for the lazy util.inspect of coded-error messages
}
