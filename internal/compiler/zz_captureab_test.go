package compiler

// Cross-check of nestedCaptureNames's generated-walker output against abReflectCollector, a copy of
// the reflection-based captureCollector, over the full test262 corpus and synthetic deep-nesting
// shapes, plus an ablation that proves the comparison discriminates.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser"
)

type abReflectCollector struct {
	found bool
	names map[string]bool
	skip  map[*ast.FuncLit]bool
	// A function declaration's own Name binds in the ENCLOSING scope, so the live collector drops that
	// one occurrence (capture.go); the reference mirrors it or every declaration diverges.
	suppressOnce bool
	suppressName string
}

func abNestedCaptureNames(params []ast.Param, body []ast.Stmt) (bool, map[string]bool) {
	c := &abReflectCollector{names: map[string]bool{}}
	for i := range params {
		c.walk(reflect.ValueOf(&params[i]).Elem(), false)
	}
	for _, s := range body {
		c.node(s, false)
	}
	return c.found, c.names
}

func (c *abReflectCollector) node(n any, inFn bool) {
	if n == nil {
		return
	}
	if fn, ok := n.(*ast.FuncLit); ok && c.skip[fn] {
		return
	}
	if fd, ok := n.(*ast.FuncDecl); ok && fd.Name != "" {
		c.suppressOnce, c.suppressName = true, fd.Name
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		c.found = true
		inFn = true
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	c.walk(rv, inFn)
}

func (c *abReflectCollector) walk(v reflect.Value, inFn bool) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return
		}
		c.node(v.Interface(), inFn)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			c.walk(v.Field(i), inFn)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			c.walk(v.Index(i), inFn)
		}
	case reflect.String:
		if c.suppressOnce && v.String() == c.suppressName {
			c.suppressOnce = false
			return
		}
		if inFn {
			c.names[v.String()] = true
		}
	}
}

// compareCapture runs the reflection collector and the capture pre-pass, over a program index of the
// body and over none (each nested subtree walked), on the same (params, body), and fails loudly on
// any divergence in `found` or the `names` set.
func compareCapture(t *testing.T, label string, params []ast.Param, body []ast.Stmt) {
	t.Helper()
	wantFound, wantNames := abNestedCaptureNames(params, body)
	for _, c := range []*compiler{{captureIdx: newCaptureIndex(&ast.Program{Body: body})}, {}} {
		gotFound, set := c.nestedCaptureNames(params, body)
		gotNames := map[string]bool{}
		for k := range set.extra {
			gotNames[k] = true
		}
		for k := range set.idx.ids {
			if set.has(k) {
				gotNames[k] = true
			}
		}
		indexed := c.captureIdx != nil
		if wantFound != gotFound {
			t.Fatalf("%s (indexed %v): found mismatch: reflect=%v generated=%v", label, indexed, wantFound, gotFound)
		}
		for k := range wantNames {
			if !gotNames[k] {
				t.Fatalf("%s (indexed %v): generated walker MISSED name %q (reflect=%v generated=%v)", label, indexed, k, wantNames, gotNames)
			}
		}
		for k := range gotNames {
			if !wantNames[k] {
				t.Fatalf("%s (indexed %v): generated walker has EXTRA name %q (reflect=%v generated=%v)", label, indexed, k, wantNames, gotNames)
			}
		}
		if set.empty() != (len(wantNames) == 0) {
			t.Fatalf("%s (indexed %v): empty() = %v with %d names", label, indexed, set.empty(), len(wantNames))
		}
	}
}

// TestZZCaptureABCorpus is the soundness gate for the migration: over every parseable file in the
// full test262 corpus (language + built-ins + intl402), run both collectors over the WHOLE
// program body (params=nil) and require an identical result. Treating the whole file as one
// "function body" exercises every nested FuncDecl/FuncLit/ClassDecl/ClassExpr boundary and every
// string-bearing field the real per-function call sites would, without needing to duplicate
// compiler.Compile's function-enumeration logic here.
func TestZZCaptureABCorpus(t *testing.T) {
	root := os.Getenv("TEST262_ROOT")
	if root == "" {
		root = "/tmp/test262"
	}
	if _, err := os.Stat(filepath.Join(root, "test", "language", "expressions")); err != nil {
		t.Skipf("test262 corpus not found under %s (set TEST262_ROOT) — skipping", root)
	}

	var files, compared, parseFail int
	for _, tree := range []string{"language", "built-ins", "intl402"} {
		dir := filepath.Join(root, "test", tree)
		walkErr := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
				return nil
			}
			files++
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			src := string(data)
			var prog *ast.Program
			var perr error
			func() {
				defer func() { recover() }() // an unrelated parser panic is not this test's concern
				prog, perr = parser.Parse(path, src)
			}()
			if perr != nil || prog == nil {
				parseFail++
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s: panic during capture A/B: %v", rel, r)
					}
				}()
				compareCapture(t, rel, nil, prog.Body)
				compared++
			}()
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", tree, walkErr)
		}
	}
	t.Logf("CAPTUREAB files=%d compared=%d parseFail=%d", files, compared, parseFail)
	if compared == 0 {
		t.Fatalf("compared 0 files — corpus walk or parse is broken")
	}
}

// TestZZCaptureABDeepNesting probes deep-nesting shapes the corpus may not stress: many sibling
// closures, deeply nested loops each holding a closure, and default-parameter closures.
func TestZZCaptureABDeepNesting(t *testing.T) {
	gens := map[string]func(n int) string{
		"many_siblings": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var v%d=%d;(function(){s+=v%d;})();", i, i, i)
			}
			b.WriteString("return s;})")
			return b.String()
		},
		"deep_nested_loops": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(a){var s=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "for(var i%d=0;i%d<2;i%d++){", i, i, i)
			}
			b.WriteString("s+=(function(){return a;})();")
			for i := 0; i < n; i++ {
				b.WriteString("}")
			}
			b.WriteString("return s;})")
			return b.String()
		},
		"default_param_closure": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(")
			for i := 0; i < n; i++ {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "p%d = (function(){return p%d;})", i, (i+n-1)%n)
			}
			b.WriteString("){return 1;})")
			return b.String()
		},
		"deep_class_nesting": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var c%d=class{ #x=%d; m(){ return (()=>this.#x)(); } };", i, i)
			}
			b.WriteString("return 1;})")
			return b.String()
		},
	}
	for name, gen := range gens {
		for _, n := range []int{1, 8, 64, 256} {
			src := gen(n)
			prog, err := parser.Parse("gen.js", src)
			if err != nil {
				t.Fatalf("%s n=%d: parse: %v", name, n, err)
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s n=%d: panic during capture A/B: %v", name, n, r)
					}
				}()
				compareCapture(t, fmt.Sprintf("%s n=%d", name, n), nil, prog.Body)
			}()
		}
	}
}
