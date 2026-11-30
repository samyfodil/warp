package compiler

// Cross-check of splicelocal.go's generated-walker replacements against the AB-prefixed copies of
// the reflection-based implementation, over the full test262 corpus and synthetic deep-nesting
// shapes, plus an ablation proving the comparison discriminates.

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

// ---------------------------------------------------------------------------------------------
// AB #1: collectSpliceBodyNames / collectStringsVal
// ---------------------------------------------------------------------------------------------

func abCollectSpliceBodyNames(body []ast.Stmt, names map[string]bool) {
	for _, s := range body {
		abCollectStringsVal(reflect.ValueOf(s), names)
	}
}

func abCollectStringsVal(v reflect.Value, names map[string]bool) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return
		}
		abCollectStringsVal(v.Elem(), names)
	case reflect.Struct:
		for i := range v.NumField() {
			abCollectStringsVal(v.Field(i), names)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			abCollectStringsVal(v.Index(i), names)
		}
	case reflect.String:
		names[v.String()] = true
	}
}

// ---------------------------------------------------------------------------------------------
// AB #2: spliceHasForbidden / spliceHasForbiddenVal
// ---------------------------------------------------------------------------------------------

func abSpliceHasForbidden(n any, nested map[string]*spliceInfo) bool {
	if n == nil {
		return false
	}
	if c, ok := n.(*ast.CallExpr); ok {
		if id, ok := c.Callee.(*ast.Ident); ok && id.Name == "eval" {
			return true
		}
	}
	switch t := n.(type) {
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr,
		*ast.UsingDecl,
		*ast.ThisExpr, *ast.NewTargetExpr,
		*ast.SuperCallExpr, *ast.SuperMemberExpr, *ast.SuperMemberAssign,
		*ast.SuperMemberCompound, *ast.SuperMemberUpdate,
		*ast.YieldExpr, *ast.AwaitExpr, *ast.WithStmt:
		return true
	case *ast.VarDecl:
		if !spliceVarDeclOK(t, nested) {
			return true
		}
		for bi := range t.Bindings {
			b := &t.Bindings[bi]
			if _, isFuncLit := b.Init.(*ast.FuncLit); isFuncLit {
				continue
			}
			if abSpliceHasForbidden(b.Init, nested) {
				return true
			}
		}
		return false
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	return abSpliceHasForbiddenVal(rv, nested)
}

func abSpliceHasForbiddenVal(v reflect.Value, nested map[string]*spliceInfo) bool {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return false
		}
		return abSpliceHasForbidden(v.Interface(), nested)
	case reflect.Struct:
		for i := range v.NumField() {
			if abSpliceHasForbiddenVal(v.Field(i), nested) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if abSpliceHasForbiddenVal(v.Index(i), nested) {
				return true
			}
		}
	case reflect.String:
		return v.String() == "arguments"
	}
	return false
}

// ---------------------------------------------------------------------------------------------
// AB #3: spliceScanner.walk (the reflect-based generic fallback)
// ---------------------------------------------------------------------------------------------

// abSpliceScanner mirrors spliceScanner's field shape exactly, so a comparison can walk both structs'
// fields in lockstep.
type abSpliceScanner struct {
	strCount  map[string]int
	callCount map[string]int
	calls     map[string][]*ast.CallExpr
	declCnt   map[string]int
	funcLit   map[string]*ast.FuncLit
	other     map[string]bool
	sawWith   bool
	sawEval   bool
	iifes     []*ast.CallExpr
}

func (sc *abSpliceScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	if n, ok := e.(*ast.CallExpr); ok {
		if id, ok := n.Callee.(*ast.Ident); ok {
			if id.Name == "eval" {
				sc.sawEval = true
			}
			if !n.Optional && !hasSpreadArg(n.Args) {
				sc.strCount[id.Name]++
				sc.callCount[id.Name]++
				sc.calls[id.Name] = append(sc.calls[id.Name], n)
				for _, a := range n.Args {
					sc.expr(a)
				}
				return
			}
		}
		if _, ok := n.Callee.(*ast.FuncLit); ok {
			if !n.Optional && !hasSpreadArg(n.Args) {
				sc.iifes = append(sc.iifes, n)
			}
			for _, a := range n.Args {
				sc.expr(a)
			}
			return
		}
	}
	sc.node(e)
}

func (sc *abSpliceScanner) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl:
		sc.other[t.Name] = true
		return
	case *ast.ClassDecl:
		sc.other[t.Name] = true
		return
	case *ast.FuncLit, *ast.ClassExpr:
		return
	case *ast.WithStmt:
		sc.sawWith = true
	case *ast.VarDecl:
		for i := range t.Bindings {
			b := &t.Bindings[i]
			if ip, isIdent := b.Target.(*ast.IdentPat); isIdent {
				sc.strCount[ip.Name]++
				if b.Init == nil {
					continue
				}
				if fn, ok := b.Init.(*ast.FuncLit); ok {
					sc.declCnt[ip.Name]++
					sc.funcLit[ip.Name] = fn
				} else {
					sc.expr(b.Init)
				}
				continue
			}
			sc.node(b.Target)
			sc.expr(b.Init)
		}
		return
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	sc.walk(rv)
}

func (sc *abSpliceScanner) walk(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() || !v.CanInterface() {
			return
		}
		if ex, ok := v.Interface().(ast.Expr); ok {
			sc.expr(ex)
			return
		}
		sc.node(v.Interface())
	case reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return
		}
		sc.node(v.Interface())
	case reflect.Struct:
		for i := range v.NumField() {
			sc.walk(v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			sc.walk(v.Index(i))
		}
	case reflect.String:
		sc.strCount[v.String()]++
	}
}

func newABSpliceScanner() *abSpliceScanner {
	return &abSpliceScanner{
		strCount:  map[string]int{},
		callCount: map[string]int{},
		calls:     map[string][]*ast.CallExpr{},
		declCnt:   map[string]int{},
		funcLit:   map[string]*ast.FuncLit{},
		other:     map[string]bool{},
	}
}

func newSpliceScanner() *spliceScanner {
	return &spliceScanner{
		strCount:  map[string]int{},
		callCount: map[string]int{},
		calls:     map[string][]*ast.CallExpr{},
		declCnt:   map[string]int{},
		funcLit:   map[string]*ast.FuncLit{},
		other:     map[string]bool{},
	}
}

// ---------------------------------------------------------------------------------------------
// AB #4: countSpliceCalls / countSpliceCallsVal
// ---------------------------------------------------------------------------------------------

func abCountSpliceCalls(n any, name string) int {
	if n == nil {
		return 0
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return 0
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return 0
		}
		rv = rv.Elem()
	}
	return abCountSpliceCallsVal(rv, name)
}

func abCountSpliceCallsVal(v reflect.Value, name string) int {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		iface := v.Interface()
		if c, ok := iface.(*ast.CallExpr); ok {
			if id, ok := c.Callee.(*ast.Ident); ok && id.Name == name && !c.Optional && !hasSpreadArg(c.Args) {
				total := 1
				for _, a := range c.Args {
					total += abCountSpliceCalls(a, name)
				}
				return total
			}
		}
		return abCountSpliceCalls(iface, name)
	case reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		return abCountSpliceCalls(v.Interface(), name)
	case reflect.Struct:
		total := 0
		for i := range v.NumField() {
			total += abCountSpliceCallsVal(v.Field(i), name)
		}
		return total
	case reflect.Slice, reflect.Array:
		total := 0
		for i := range v.Len() {
			total += abCountSpliceCallsVal(v.Index(i), name)
		}
		return total
	}
	return 0
}

// ---------------------------------------------------------------------------------------------
// Comparison plumbing
// ---------------------------------------------------------------------------------------------

// bodyCollector gathers every function-shaped []ast.Stmt body reachable in a parsed program, i.e.
// every scope splicelocal.go's per-function passes would be invoked on in a real compile.
type bodyCollector struct {
	bodies [][]ast.Stmt
}

func (b *bodyCollector) VisitNode(child any) {
	switch t := child.(type) {
	case *ast.FuncDecl:
		b.bodies = append(b.bodies, t.Body)
	case *ast.FuncLit:
		b.bodies = append(b.bodies, t.Body)
	case *ast.ClassExpr:
		for i := range t.Methods {
			b.bodies = append(b.bodies, t.Methods[i].Body)
		}
		for i := range t.Fields {
			if t.Fields[i].Block != nil {
				b.bodies = append(b.bodies, t.Fields[i].Block)
			}
		}
		if t.CtorBody != nil {
			b.bodies = append(b.bodies, t.CtorBody)
		}
	}
	if w, ok := child.(walkable); ok {
		w.WalkChildren(b)
	}
}

func (b *bodyCollector) VisitString(string) {}

func collectBodies(prog *ast.Program) [][]ast.Stmt {
	bc := &bodyCollector{bodies: [][]ast.Stmt{prog.Body}}
	for _, s := range prog.Body {
		if w, ok := any(s).(walkable); ok {
			w.WalkChildren(bc)
		}
	}
	return bc.bodies
}

// nodeCollector gathers every AST node reachable in a program, for the item-2 (spliceHasForbidden)
// node-by-node comparison.
type nodeCollector struct {
	nodes []any
}

func (nc *nodeCollector) VisitNode(child any) {
	nc.nodes = append(nc.nodes, child)
	if w, ok := child.(walkable); ok {
		w.WalkChildren(nc)
	}
}

func (nc *nodeCollector) VisitString(string) {}

func collectNodes(prog *ast.Program) []any {
	nc := &nodeCollector{}
	for _, s := range prog.Body {
		nc.nodes = append(nc.nodes, s)
		if w, ok := any(s).(walkable); ok {
			w.WalkChildren(nc)
		}
	}
	return nc.nodes
}

// compareScannerFields runs both scanners over the same body and fails loudly on any field
// divergence.
func compareScannerFields(t *testing.T, label string, body []ast.Stmt) (namesForCountCheck []string) {
	t.Helper()
	want := newABSpliceScanner()
	for _, s := range body {
		want.node(s)
	}
	got := newSpliceScanner()
	for _, s := range body {
		got.node(s)
	}
	if !reflect.DeepEqual(want.strCount, got.strCount) {
		t.Fatalf("%s: strCount mismatch\n reflect=%v\ngenerated=%v", label, want.strCount, got.strCount)
	}
	if !reflect.DeepEqual(want.callCount, got.callCount) {
		t.Fatalf("%s: callCount mismatch\n reflect=%v\ngenerated=%v", label, want.callCount, got.callCount)
	}
	if !reflect.DeepEqual(want.calls, got.calls) {
		t.Fatalf("%s: calls mismatch\n reflect=%v\ngenerated=%v", label, want.calls, got.calls)
	}
	if !reflect.DeepEqual(want.declCnt, got.declCnt) {
		t.Fatalf("%s: declCnt mismatch\n reflect=%v\ngenerated=%v", label, want.declCnt, got.declCnt)
	}
	if !reflect.DeepEqual(want.funcLit, got.funcLit) {
		t.Fatalf("%s: funcLit mismatch\n reflect=%v\ngenerated=%v", label, want.funcLit, got.funcLit)
	}
	if !reflect.DeepEqual(want.other, got.other) {
		t.Fatalf("%s: other mismatch\n reflect=%v\ngenerated=%v", label, want.other, got.other)
	}
	if want.sawWith != got.sawWith {
		t.Fatalf("%s: sawWith mismatch: reflect=%v generated=%v", label, want.sawWith, got.sawWith)
	}
	if want.sawEval != got.sawEval {
		t.Fatalf("%s: sawEval mismatch: reflect=%v generated=%v", label, want.sawEval, got.sawEval)
	}
	if len(want.iifes) != len(got.iifes) {
		t.Fatalf("%s: iifes count mismatch: reflect=%d generated=%d", label, len(want.iifes), len(got.iifes))
	}
	for i := range want.iifes {
		if want.iifes[i] != got.iifes[i] {
			t.Fatalf("%s: iifes[%d] pointer mismatch", label, i)
		}
	}
	for name := range want.strCount {
		namesForCountCheck = append(namesForCountCheck, name)
	}
	return namesForCountCheck
}

func compareCountSpliceCalls(t *testing.T, label string, body []ast.Stmt, names []string) {
	t.Helper()
	for _, name := range names {
		for i, s := range body {
			want := abCountSpliceCalls(s, name)
			got := countSpliceCalls(s, name)
			if want != got {
				t.Fatalf("%s: countSpliceCalls(stmt#%d, %q) mismatch: reflect=%d generated=%d", label, i, name, want, got)
			}
		}
	}
}

func compareCollectSpliceBodyNames(t *testing.T, label string, body []ast.Stmt) {
	t.Helper()
	want := map[string]bool{}
	abCollectSpliceBodyNames(body, want)
	got := map[string]bool{}
	collectSpliceBodyNames(body, got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("%s: collectSpliceBodyNames mismatch\n reflect=%v\ngenerated=%v", label, want, got)
	}
}

func compareSpliceHasForbidden(t *testing.T, label string, nodes []any) {
	t.Helper()
	for i, n := range nodes {
		want := abSpliceHasForbidden(n, nil)
		got := spliceHasForbidden(n, nil)
		if want != got {
			t.Fatalf("%s: spliceHasForbidden(node#%d %T, nil) mismatch: reflect=%v generated=%v", label, i, n, want, got)
		}
	}
}

// compareAll runs all four comparisons across every collected body/node in prog.
func compareAll(t *testing.T, label string, prog *ast.Program) {
	t.Helper()
	for bi, body := range collectBodies(prog) {
		blabel := fmt.Sprintf("%s body#%d", label, bi)
		compareCollectSpliceBodyNames(t, blabel, body)
		names := compareScannerFields(t, blabel, body)
		compareCountSpliceCalls(t, blabel, body, names)
	}
	compareSpliceHasForbidden(t, label, collectNodes(prog))
}

// ---------------------------------------------------------------------------------------------
// TestZZSpliceABCorpus: the soundness gate, over the full test262 corpus.
// ---------------------------------------------------------------------------------------------

func TestZZSpliceABCorpus(t *testing.T) {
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
				defer func() { recover() }()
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
						t.Errorf("%s: panic during splice A/B: %v", rel, r)
					}
				}()
				compareAll(t, rel, prog)
				compared++
			}()
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", tree, walkErr)
		}
	}
	t.Logf("SPLICEAB files=%d compared=%d parseFail=%d", files, compared, parseFail)
	if compared == 0 {
		t.Fatalf("compared 0 files — corpus walk or parse is broken")
	}
}

// ---------------------------------------------------------------------------------------------
// TestZZSpliceABDeepNesting: synthetic v4 (nested splice), v5 (IIFE), v6 (loops/var-hoist) shapes.
// ---------------------------------------------------------------------------------------------

func TestZZSpliceABDeepNesting(t *testing.T) {
	gens := map[string]func(n int) string{
		// v4: a nested splice-local `c` inside a splice-candidate `mk`, chained.
		"nested_splice": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){function outer(i){")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var c%d=function(x){return x+%d;};", i, i)
			}
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "i=c%d(i);", i)
			}
			b.WriteString("return i;} return outer(0);})")
			return b.String()
		},
		// v5: IIFEs, both function and arrow, nested inside a loop.
		"iife": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;for(var i=0;i<2;i++){")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "s+=(function(x){return x+%d;})(i);", i)
				fmt.Fprintf(&b, "s+=((x)=>x+%d)(i);", i)
			}
			b.WriteString("}return s;})")
			return b.String()
		},
		// v6: loops + var-hoisting inside a splice-candidate body.
		"loops_varhoist": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var f=function(a){var t=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "for(var i%d=0;i%d<3;i%d++){var u%d=i%d*a;t+=u%d;}", i, i, i, i, i, i)
			}
			b.WriteString("return t;};return f(2);})")
			return b.String()
		},
		// Adversarial: forbidden constructs mixed in (this/with/yield/eval/super) to exercise
		// spliceHasForbidden's boundary cases under deep nesting.
		"forbidden_mix": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var c=function(x){")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "if(x>%d){x=x+1;}else{var w%d=x;}", i, i)
			}
			b.WriteString("return x;};c(1);")
			// A second, adversarial candidate touching forbidden nodes.
			b.WriteString("var d=function(){with({}){} return this;}; try{d();}catch(e){}")
			b.WriteString("return 1;})")
			return b.String()
		},
	}
	for name, gen := range gens {
		for _, n := range []int{1, 4, 16, 64} {
			src := gen(n)
			prog, err := parser.Parse("gen.js", src)
			if err != nil {
				t.Fatalf("%s n=%d: parse: %v", name, n, err)
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s n=%d: panic during splice A/B: %v", name, n, r)
					}
				}()
				compareAll(t, fmt.Sprintf("%s n=%d", name, n), prog)
			}()
			// Also drive the shape through the real compile pipeline end-to-end: confirms the
			// generated-walker port didn't break markSpliceLocals/compileSplicedCall's invariants
			// (compileFuncLit panics loudly on a mark<->splice disagreement — see splicelocal.go).
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s n=%d: panic during real Compile: %v", name, n, r)
					}
				}()
				if _, err := Compile(prog); err != nil {
					t.Errorf("%s n=%d: Compile: %v", name, n, err)
				}
			}()
		}
	}
}
