package runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestHostClosuresCaptureNoJSValues holds the line boundhost.go draws: a host function (a func
// literal with HostFunc's signature, in this package or in engine) must not capture JS state, because a
// Go closure is invisible to the collector. It parses the source, finds every such literal, and lists
// the variables each one captures from its enclosing function:
//
//   - declared value.Value / []value.Value / mem.Ref — always an error (use newBoundHost);
//   - declared string, bool, a signed int or a float — fine, it cannot be a cell ref;
//   - anything else (uint32, which is what a cell ref looks like, a local whose type the parser cannot
//     see, a Go func that could itself capture a value) — must be listed in hostClosureCaptures below
//     with the reason it is safe. A capture that is no longer there must be removed from the list.
//
// The check is syntactic (go/parser's identifier resolution), so it needs no type-checker and no
// build; what it cannot classify it refuses to guess about.
func TestHostClosuresCaptureNoJSValues(t *testing.T) {
	seen := map[string]bool{}
	for _, dir := range []string{".", filepath.Join("..", "..", "..", "js")} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, 0) // 0: keep identifier resolution
			if err != nil {
				t.Fatal(err)
			}
			pkgFile := filepath.Base(filepath.Dir(mustAbs(t, path))) + "/" + filepath.Base(path)
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					lit, ok := n.(*ast.FuncLit)
					if !ok || !isHostFuncSig(lit.Type) {
						return true
					}
					for name, typ := range hostLitCaptures(fd, lit) {
						key := pkgFile + ":" + fd.Name.Name + ":" + name
						pos := fset.Position(lit.Pos())
						switch {
						case typ == "value.Value" || typ == "[]value.Value" || typ == "mem.Ref":
							t.Errorf("%s: host function in %s captures %s %s — a Go closure is not a GC root; bind it with newBoundHost (boundhost.go)", pos, fd.Name.Name, name, typ)
						case scalarCaptureTypes[typ]:
						default:
							if _, ok := hostClosureCaptures[key]; !ok {
								t.Errorf("%s: host function in %s captures %s (type %q) — if it is not JS state, add %q to hostClosureCaptures with the reason; if it is, bind it with newBoundHost (boundhost.go)", pos, fd.Name.Name, name, typ, key)
							}
							seen[key] = true
						}
					}
					return true
				})
			}
		}
	}
	var stale []string
	for key := range hostClosureCaptures {
		if !seen[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	for _, key := range stale {
		t.Errorf("hostClosureCaptures lists %q, which no host function captures any more: remove it", key)
	}
}

// hostClosureCaptures: the host-function captures that are not JS state, and why. Keyed
// "<dir>/<file>:<enclosing func>:<variable>".
var hostClosureCaptures = map[string]string{
	"runtime/builtins.go:installError:kind":              "the error name, a Go string",
	"runtime/callsite.go:callSitePrototype:f":            "a CallSite method, a package-level func",
	"runtime/callsite.go:callSitePrototype:name":         "the CallSite method's name, a Go string",
	"runtime/console.go:installConsole:name":             "the console method's name, a Go string",
	"runtime/date.go:dateGetter:f":                       "a func(time.Time) float64; every caller passes a literal that captures nothing",
	"runtime/date.go:dateStringFn:f":                     "a func(*VM, float64) string; callers pass named funcs or capture-free literals",
	"runtime/date.go:dateToLocaleFn:fallback":            "a func(*VM, float64) string; callers pass named funcs",
	"runtime/import.go:deferModuleLoad:attrs":            "Go import attributes (strings)",
	"runtime/import.go:deferModuleLoad:load":             "a VM method value",
	"runtime/import.go:deferModuleLoad:promCell":         "a promise cell, but rooted: the kickoff promise is settled with it, so the queued reaction reaches it",
	"runtime/regexp.go:regExpFlagGetter:i":               "a flag index, not a ref",
	"runtime/stdlib_methods.go:math1:f":                  "a func(float64) float64",
	"runtime/temporal_partials.go:ymGetter:f":            "a calGetter; callers pass named funcs",
	"runtime/temporal_partials.go:mdGetter:f":            "a calGetter; callers pass named funcs",
	"runtime/temporal_plaindate.go:dateFieldGetter:f":    "a calGetter; callers pass named funcs",
	"runtime/temporal_plaindatetime.go:dtGetter:f":       "a calGetter; callers pass named funcs",
	"runtime/temporal_plaindatetime.go:dtTimeGetter:f":   "a func(isoDateTime) value.Value; callers pass capture-free literals",
	"runtime/temporal_zoneddatetime.go:zdtCalGetter:f":   "a calGetter; callers pass named funcs",
	"runtime/temporal_zoneddatetime.go:zdtLocalGetter:f": "a func(isoDateTime) value.Value; callers pass capture-free literals",
	"runtime/typedarray.go:taConcreteCtor:kind":          "a TypedArray element kind, not a ref",
	"runtime/typedarray.go:taGuard:inner":                "the wrapped builtin, a named HostFunc",
	"js/convert.go:hostFunc:f":                           "the embedder's typed Go function a fnN wrapper adapts, no JS state",
	"js/convert.go:hostFunc:r":                           "the *Runtime (Go)",
	"js/runtime.go:New:r":                                "the *Runtime (Go)",
	"js/runtime.go:hostFunc:r":                           "the *Runtime (Go)",
	"js/runtime.go:hostFunc:fn":                          "the embedder's Func: js.Values it captures hold pins, which root them",
	"js/runtime.go:localHostFunc:r":                      "the *Runtime (Go)",
	"js/runtime.go:localHostFunc:fn":                     "the embedder's scoped or lent Func: js.Values it captures from outside a call hold pins, which root them",
	"js/runtime.go:localHostFunc:kind":                   "the body kind, scoped or lent (Go)",
	"js/raw.go:rawHostFunc:r":                            "the *Runtime (Go)",
	"js/raw.go:rawHostFunc:fn":                           "the embedder's RawFunc: js.Values it captures hold pins, which root them",
	"js/raw.go:NewFastFunction:r":                        "the *Runtime (Go)",
	"js/raw.go:NewFastFunction:slowHost":                 "the RawFunc's host function (rawHostFunc), whose own captures this test checks",
	"js/raw.go:NewFastFunction:p":                        "the panic the fast variant declined with, a Go value the embedder's fast variant raised",
}

// scalarCaptureTypes are the declared types a capture can have without being a cell ref.
var scalarCaptureTypes = map[string]bool{
	"string": true, "bool": true, "int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"float32": true, "float64": true, "byte": true, "rune": true,
}

func mustAbs(t *testing.T, p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// isHostFuncSig reports whether ft is func(*VM | *vm.VM, value.Value, []value.Value) — HostFunc's shape.
func isHostFuncSig(ft *ast.FuncType) bool {
	var ps []string
	for _, f := range ft.Params.List {
		n := max(len(f.Names), 1)
		for range n {
			ps = append(ps, exprString(f.Type))
		}
	}
	return len(ps) == 3 && (ps[0] == "*VM" || ps[0] == "*jsruntime.VM") && ps[1] == "value.Value" && ps[2] == "[]value.Value"
}

// hostLitCaptures maps each variable lit uses that is declared in fd outside lit to its declared type
// as written ("" when the declaration does not spell it, e.g. :=).
func hostLitCaptures(fd *ast.FuncDecl, lit *ast.FuncLit) map[string]string {
	out := map[string]string{}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || id.Obj == nil || id.Obj.Kind != ast.Var {
			return true
		}
		decl, ok := id.Obj.Decl.(ast.Node)
		if !ok {
			return true
		}
		if p := decl.Pos(); (p >= lit.Pos() && p < lit.End()) || p < fd.Pos() || p >= fd.End() {
			return true // declared inside the literal, or at package level
		}
		typ := ""
		switch d := decl.(type) {
		case *ast.Field:
			typ = exprString(d.Type)
		case *ast.ValueSpec:
			if d.Type != nil {
				typ = exprString(d.Type)
			}
		}
		out[id.Name] = typ
		return true
	})
	return out
}

func exprString(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + exprString(t.X)
	case *ast.SelectorExpr:
		return exprString(t.X) + "." + t.Sel.Name
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]" + exprString(t.Elt)
		}
		return "[n]" + exprString(t.Elt)
	case *ast.FuncType:
		return "func"
	}
	return "?"
}
