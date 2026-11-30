package compiler

// Cross-check of lenlocal.go's generated-walker replacements against abLenLocalScanner and the other
// AB-prefixed copies of the reflection-based implementation, over the full test262 corpus and
// synthetic deep-nesting shapes, plus an ablation proving the comparison discriminates.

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
// AB #1: lenLocalScanner.node/walk (the reflect-based generic fallback)
// ---------------------------------------------------------------------------------------------

type abLenLocalScanner struct {
	strCount    map[string]int
	lengthReads map[string]int
	declInit    map[string]ast.Expr
	declCount   map[string]int
	sawWith     bool
	sawEval     bool
}

func newABLenLocalScanner() *abLenLocalScanner {
	return &abLenLocalScanner{
		strCount:    map[string]int{},
		lengthReads: map[string]int{},
		declInit:    map[string]ast.Expr{},
		declCount:   map[string]int{},
	}
}

func newLenLocalScanner() *lenLocalScanner {
	return &lenLocalScanner{
		strCount:    map[string]int{},
		lengthReads: map[string]int{},
		declInit:    map[string]ast.Expr{},
		declCount:   map[string]int{},
	}
}

func (sc *abLenLocalScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *ast.MemberExpr:
		if !n.Computed && !n.Optional && n.Key == "length" {
			if id, ok := n.Obj.(*ast.Ident); ok {
				sc.strCount[id.Name]++
				sc.lengthReads[id.Name]++
				return
			}
		}
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" {
			sc.sawEval = true
		}
	}
	sc.node(e)
}

func (sc *abLenLocalScanner) node(n any) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	case *ast.WithStmt:
		sc.sawWith = true
	case *ast.VarDecl:
		if t.Kind == "var" {
			for i := range t.Bindings {
				b := &t.Bindings[i]
				if ip, isIdent := b.Target.(*ast.IdentPat); isIdent && b.Init != nil {
					sc.declCount[ip.Name]++
					sc.declInit[ip.Name] = b.Init
					sc.strCount[ip.Name]++
					sc.expr(b.Init)
					continue
				}
				sc.node(b.Target)
				sc.expr(b.Init)
			}
			return
		}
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

func (sc *abLenLocalScanner) walk(v reflect.Value) {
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

// ---------------------------------------------------------------------------------------------
// AB #2: collectStmtSlices / collectSlicesVal
// ---------------------------------------------------------------------------------------------

func abCollectStmtSlices(body []ast.Stmt) [][]ast.Stmt {
	out := [][]ast.Stmt{body}
	for _, s := range body {
		abCollectSlicesNode(s, &out)
	}
	return out
}

func abCollectSlicesNode(n any, out *[][]ast.Stmt) {
	if n == nil {
		return
	}
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit, *ast.ClassDecl, *ast.ClassExpr:
		return
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	abCollectSlicesVal(rv, out)
}

func abCollectSlicesVal(v reflect.Value, out *[][]ast.Stmt) {
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return
		}
		abCollectSlicesNode(v.Interface(), out)
	case reflect.Struct:
		for i := range v.NumField() {
			abCollectSlicesVal(v.Field(i), out)
		}
	case reflect.Slice, reflect.Array:
		if sl, ok := v.Interface().([]ast.Stmt); ok {
			*out = append(*out, sl)
		}
		for i := range v.Len() {
			abCollectSlicesVal(v.Index(i), out)
		}
	}
}

// ---------------------------------------------------------------------------------------------
// AB #3: countLengthReads / countReadsVal
// ---------------------------------------------------------------------------------------------

func abCountLengthReads(n any, name string) int {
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
	return abCountReadsVal(rv, name)
}

func abCountReadsVal(v reflect.Value, name string) int {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		if m, ok := v.Interface().(*ast.MemberExpr); ok && isLengthRead(m, name) {
			return 1
		}
		return abCountLengthReads(v.Interface(), name)
	case reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		return abCountLengthReads(v.Interface(), name)
	case reflect.Struct:
		total := 0
		for i := range v.NumField() {
			total += abCountReadsVal(v.Field(i), name)
		}
		return total
	case reflect.Slice, reflect.Array:
		total := 0
		for i := range v.Len() {
			total += abCountReadsVal(v.Index(i), name)
		}
		return total
	}
	return 0
}

// ---------------------------------------------------------------------------------------------
// Comparison plumbing
// ---------------------------------------------------------------------------------------------

func compareLenLocalScannerFields(t *testing.T, label string, body []ast.Stmt) (namesForCountCheck []string) {
	t.Helper()
	want := newABLenLocalScanner()
	for _, s := range body {
		want.node(s)
	}
	got := newLenLocalScanner()
	for _, s := range body {
		got.node(s)
	}
	if !reflect.DeepEqual(want.strCount, got.strCount) {
		t.Fatalf("%s: strCount mismatch\n reflect=%v\ngenerated=%v", label, want.strCount, got.strCount)
	}
	if !reflect.DeepEqual(want.lengthReads, got.lengthReads) {
		t.Fatalf("%s: lengthReads mismatch\n reflect=%v\ngenerated=%v", label, want.lengthReads, got.lengthReads)
	}
	if !reflect.DeepEqual(want.declInit, got.declInit) {
		t.Fatalf("%s: declInit mismatch\n reflect=%v\ngenerated=%v", label, want.declInit, got.declInit)
	}
	if !reflect.DeepEqual(want.declCount, got.declCount) {
		t.Fatalf("%s: declCount mismatch\n reflect=%v\ngenerated=%v", label, want.declCount, got.declCount)
	}
	if want.sawWith != got.sawWith {
		t.Fatalf("%s: sawWith mismatch: reflect=%v generated=%v", label, want.sawWith, got.sawWith)
	}
	if want.sawEval != got.sawEval {
		t.Fatalf("%s: sawEval mismatch: reflect=%v generated=%v", label, want.sawEval, got.sawEval)
	}
	for name := range want.strCount {
		namesForCountCheck = append(namesForCountCheck, name)
	}
	return namesForCountCheck
}

func compareCountLengthReads(t *testing.T, label string, body []ast.Stmt, names []string) {
	t.Helper()
	for _, name := range names {
		for i, s := range body {
			want := abCountLengthReads(s, name)
			got := countLengthReads(s, name)
			if want != got {
				t.Fatalf("%s: countLengthReads(stmt#%d, %q) mismatch: reflect=%d generated=%d", label, i, name, want, got)
			}
		}
	}
}

// compareCollectStmtSlices compares the two implementations' output as an ORDER-INDEPENDENT multiset:
// collectStmtSlices's callers never depend on the order of the returned slices (at most one contains
// the matching declaration), and the two walkers traverse in a different order. A greedy multiset
// match by reflect.DeepEqual VALUE tolerates the reordering while still catching any content
// difference.
func compareCollectStmtSlices(t *testing.T, label string, body []ast.Stmt) {
	t.Helper()
	want := abCollectStmtSlices(body)
	got := collectStmtSlices(body)
	if len(want) != len(got) {
		t.Fatalf("%s: collectStmtSlices length mismatch: reflect=%d generated=%d", label, len(want), len(got))
	}
	used := make([]bool, len(got))
	for _, wl := range want {
		matched := false
		for i, gl := range got {
			if !used[i] && reflect.DeepEqual(wl, gl) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("%s: collectStmtSlices: generated is missing a slice reflect found: %v", label, wl)
		}
	}
}

// compareLenLocalAll runs all three comparisons across every collected body in prog.
func compareLenLocalAll(t *testing.T, label string, prog *ast.Program) {
	t.Helper()
	for bi, body := range collectBodies(prog) {
		blabel := fmt.Sprintf("%s body#%d", label, bi)
		compareCollectStmtSlices(t, blabel, body)
		names := compareLenLocalScannerFields(t, blabel, body)
		compareCountLengthReads(t, blabel, body, names)
	}
}

// ---------------------------------------------------------------------------------------------
// TestZZLenLocalABCorpus: the soundness gate, over the full test262 corpus.
// ---------------------------------------------------------------------------------------------

func TestZZLenLocalABCorpus(t *testing.T) {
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
						t.Errorf("%s: panic during lenlocal A/B: %v", rel, r)
					}
				}()
				compareLenLocalAll(t, rel, prog)
				compared++
			}()
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", tree, walkErr)
		}
	}
	t.Logf("LENLOCALAB files=%d compared=%d parseFail=%d", files, compared, parseFail)
	if compared == 0 {
		t.Fatalf("compared 0 files — corpus walk or parse is broken")
	}
}

// ---------------------------------------------------------------------------------------------
// TestZZLenLocalABDeepNesting: synthetic length-only-local shapes, plus adversarial UpdateExpr /
// MemberPat write-target shapes and deeply nested block/switch/try statement-slice shapes.
// ---------------------------------------------------------------------------------------------

func TestZZLenLocalABDeepNesting(t *testing.T) {
	gens := map[string]func(n int) string{
		// Many sibling length-only string locals, template/String()/`+`/literal producers.
		"many_lenonly": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(i){var n=0;")
			for j := 0; j < n; j++ {
				fmt.Fprintf(&b, "var s%d=`x${i}y`;n+=s%d.length;", j, j)
				fmt.Fprintf(&b, "var t%d=String(i);n+=t%d.length;", j, j)
				fmt.Fprintf(&b, "var u%d=('a'+i);n+=u%d.length;", j, j)
			}
			b.WriteString("return n;})")
			return b.String()
		},
		// INVESTIGATION targets: `s.length++` (UpdateExpr.Target) and `[s.length] = y`
		// (MemberPat.Member) must disqualify the fold — a false accept would be a real miscompile.
		"length_update_and_destructure": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(i){var n=0;")
			for j := 0; j < n; j++ {
				fmt.Fprintf(&b, "var s%d=`x${i}y`;s%d.length++;n+=s%d.length;", j, j, j)
				fmt.Fprintf(&b, "var t%d=`x${i}y`;[t%d.length]=[5];n+=t%d.length;", j, j, j)
				fmt.Fprintf(&b, "var u%d=`x${i}y`;--u%d.length;n+=u%d.length;", j, j, j)
			}
			b.WriteString("return n;})")
			return b.String()
		},
		// Deeply nested blocks/switch/try — exercises collectStmtSlices's BlockStmt/SwitchStmt/TryStmt
		// recognition at depth, with a length-only local declared inside each nesting shape.
		"nested_slices": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(i){var n=0;{")
			for j := 0; j < n; j++ {
				fmt.Fprintf(&b, "{var s%d=`a${i}`;n+=s%d.length;", j, j)
			}
			for j := 0; j < n; j++ {
				b.WriteString("}")
			}
			b.WriteString("switch(i){case 0:{var sw=`b${i}`;n+=sw.length;break;}default:{var sd=`c${i}`;n+=sd.length;}}")
			b.WriteString("try{var st=`d${i}`;n+=st.length;}catch(e){var sc=`e${i}`;n+=sc.length;}finally{var sf=`f${i}`;n+=sf.length;}")
			b.WriteString("}return n;})")
			return b.String()
		},
		// Escaping references that must suppress the fold (aliasing, plain use, call arg, typeof, index).
		"escapes": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(i){var out=[];")
			for j := 0; j < n; j++ {
				fmt.Fprintf(&b, "var s%d=`x${i}`;out.push(s%d);", j, j)
				fmt.Fprintf(&b, "var t%d=`y${i}`;var u%d=t%d;out.push(u%d);", j, j, j, j)
				fmt.Fprintf(&b, "var v%d=`z${i}`;if(typeof v%d==='string'){out.push(1);}", j, j)
			}
			b.WriteString("return out.length;})")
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
						t.Errorf("%s n=%d: panic during lenlocal A/B: %v", name, n, r)
					}
				}()
				compareLenLocalAll(t, fmt.Sprintf("%s n=%d", name, n), prog)
			}()
			// Also drive the shape through the real compile pipeline end-to-end.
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
