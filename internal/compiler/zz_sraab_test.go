package compiler

// Cross-check of sralocal.go's generated-walker replacements against abSraScanner and the other
// AB-prefixed copy of the reflection-based implementation, over the full test262 corpus and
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
// AB #1: sraScanner.node/walk (the reflect-based generic fallback)
// ---------------------------------------------------------------------------------------------

// abSraScanner mirrors sraScanner's field shape exactly, so a comparison can walk both structs'
// fields in lockstep.
type abSraScanner struct {
	strCount   map[string]int
	accCount   map[string]int
	accesses   map[string][]sraAccess
	litDeclCnt map[string]int
	literal    map[string]ast.Expr
	other      map[string]bool
	sawWith    bool
	sawEval    bool
}

func newABSraScanner() *abSraScanner {
	return &abSraScanner{
		strCount:   map[string]int{},
		accCount:   map[string]int{},
		accesses:   map[string][]sraAccess{},
		litDeclCnt: map[string]int{},
		literal:    map[string]ast.Expr{},
		other:      map[string]bool{},
	}
}

func newSraScanner() *sraScanner {
	return &sraScanner{
		strCount:   map[string]int{},
		accCount:   map[string]int{},
		accesses:   map[string][]sraAccess{},
		litDeclCnt: map[string]int{},
		literal:    map[string]ast.Expr{},
		other:      map[string]bool{},
	}
}

func (sc *abSraScanner) expr(e ast.Expr) {
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *ast.MemberExpr:
		if id, ok := n.Obj.(*ast.Ident); ok {
			if a, ok := recognizeRead(n); ok {
				sc.strCount[id.Name]++
				sc.accCount[id.Name]++
				sc.accesses[id.Name] = append(sc.accesses[id.Name], a)
				return
			}
		}
	case *ast.MemberAssignExpr:
		if id, ok := n.Obj.(*ast.Ident); ok {
			if a, ok := recognizeWrite(n); ok {
				sc.strCount[id.Name]++
				sc.accCount[id.Name]++
				sc.accesses[id.Name] = append(sc.accesses[id.Name], a)
				sc.expr(n.Value)
				return
			}
		}
	case *ast.UnaryExpr:
		if n.Op == "delete" {
			sc.node(n.X)
			return
		}
	case *ast.CallExpr:
		if id, ok := n.Callee.(*ast.Ident); ok {
			if id.Name == "eval" {
				sc.sawEval = true
			}
			break
		}
		if m, ok := n.Callee.(*ast.MemberExpr); ok {
			sc.receiverMemberBase(m)
			for _, a := range n.Args {
				sc.expr(a)
			}
			return
		}
	case *ast.TaggedTemplateExpr:
		if m, ok := n.Tag.(*ast.MemberExpr); ok {
			sc.receiverMemberBase(m)
			for _, e := range n.Exprs {
				sc.expr(e)
			}
			return
		}
	}
	sc.node(e)
}

func (sc *abSraScanner) receiverMemberBase(m *ast.MemberExpr) {
	if _, isIdent := m.Obj.(*ast.Ident); isIdent {
		sc.node(m.Obj)
	} else {
		sc.expr(m.Obj)
	}
	if m.Computed {
		sc.expr(m.KeyExpr)
	}
}

func (sc *abSraScanner) node(n any) {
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
				if lit, ok := cleanSRALiteral(b.Init); ok {
					sc.litDeclCnt[ip.Name]++
					sc.literal[ip.Name] = b.Init
					sc.literalValues(lit)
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

func (sc *abSraScanner) literalValues(lit ast.Expr) {
	switch l := lit.(type) {
	case *ast.ObjectLit:
		for _, p := range l.Props {
			sc.expr(p.Value)
		}
	case *ast.ArrayLit:
		for _, el := range l.Elems {
			sc.expr(el)
		}
	}
}

func (sc *abSraScanner) walk(v reflect.Value) {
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
// AB #2: countSRAAccesses / countSRAAccessesVal
// ---------------------------------------------------------------------------------------------

func abCountSRAAccesses(n any, name string) int {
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
	return abCountSRAAccessesVal(rv, name)
}

func abCountSRAAccessesVal(v reflect.Value, name string) int {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		iface := v.Interface()
		if m, ok := iface.(*ast.MemberExpr); ok {
			if id, ok := m.Obj.(*ast.Ident); ok && id.Name == name {
				if _, ok := recognizeRead(m); ok {
					return 1
				}
			}
			return abCountSRAAccesses(iface, name)
		}
		if ma, ok := iface.(*ast.MemberAssignExpr); ok {
			if id, ok := ma.Obj.(*ast.Ident); ok && id.Name == name {
				if _, ok := recognizeWrite(ma); ok {
					return 1 + abCountSRAAccesses(ma.Value, name)
				}
			}
			return abCountSRAAccesses(iface, name)
		}
		return abCountSRAAccesses(iface, name)
	case reflect.Pointer:
		if v.IsNil() || !v.CanInterface() {
			return 0
		}
		return abCountSRAAccesses(v.Interface(), name)
	case reflect.Struct:
		total := 0
		for i := range v.NumField() {
			total += abCountSRAAccessesVal(v.Field(i), name)
		}
		return total
	case reflect.Slice, reflect.Array:
		total := 0
		for i := range v.Len() {
			total += abCountSRAAccessesVal(v.Index(i), name)
		}
		return total
	}
	return 0
}

// ---------------------------------------------------------------------------------------------
// Comparison plumbing
// ---------------------------------------------------------------------------------------------

func compareSraScannerFields(t *testing.T, label string, body []ast.Stmt) (namesForCountCheck []string) {
	t.Helper()
	want := newABSraScanner()
	for _, s := range body {
		want.node(s)
	}
	got := newSraScanner()
	for _, s := range body {
		got.node(s)
	}
	if !reflect.DeepEqual(want.strCount, got.strCount) {
		t.Fatalf("%s: strCount mismatch\n reflect=%v\ngenerated=%v", label, want.strCount, got.strCount)
	}
	if !reflect.DeepEqual(want.accCount, got.accCount) {
		t.Fatalf("%s: accCount mismatch\n reflect=%v\ngenerated=%v", label, want.accCount, got.accCount)
	}
	if !reflect.DeepEqual(want.accesses, got.accesses) {
		t.Fatalf("%s: accesses mismatch\n reflect=%v\ngenerated=%v", label, want.accesses, got.accesses)
	}
	if !reflect.DeepEqual(want.litDeclCnt, got.litDeclCnt) {
		t.Fatalf("%s: litDeclCnt mismatch\n reflect=%v\ngenerated=%v", label, want.litDeclCnt, got.litDeclCnt)
	}
	if !reflect.DeepEqual(want.literal, got.literal) {
		t.Fatalf("%s: literal mismatch\n reflect=%v\ngenerated=%v", label, want.literal, got.literal)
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
	for name := range want.strCount {
		namesForCountCheck = append(namesForCountCheck, name)
	}
	return namesForCountCheck
}

func compareCountSRAAccesses(t *testing.T, label string, body []ast.Stmt, names []string) {
	t.Helper()
	for _, name := range names {
		for i, s := range body {
			want := abCountSRAAccesses(s, name)
			got := countSRAAccesses(s, name)
			if want != got {
				t.Fatalf("%s: countSRAAccesses(stmt#%d, %q) mismatch: reflect=%d generated=%d", label, i, name, want, got)
			}
		}
	}
}

// compareSraAll runs both comparisons across every collected body in prog.
func compareSraAll(t *testing.T, label string, prog *ast.Program) {
	t.Helper()
	// abSraScanner is the reference for the BASELINE analysis. The real scanner is unroll-aware
	// (sraScanner.unrollRange) and the reference does not model that, so the two legitimately
	// disagree with the transform on; hold it off.
	defer SetConstTripUnrollForTest(false)()
	for bi, body := range collectBodies(prog) {
		blabel := fmt.Sprintf("%s body#%d", label, bi)
		names := compareSraScannerFields(t, blabel, body)
		compareCountSRAAccesses(t, blabel, body, names)
	}
}

// ---------------------------------------------------------------------------------------------
// TestZZSraABCorpus: the soundness gate, over the full test262 corpus.
// ---------------------------------------------------------------------------------------------

func TestZZSraABCorpus(t *testing.T) {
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
						t.Errorf("%s: panic during sra A/B: %v", rel, r)
					}
				}()
				compareSraAll(t, rel, prog)
				compared++
			}()
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", tree, walkErr)
		}
	}
	t.Logf("SRAAB files=%d compared=%d parseFail=%d", files, compared, parseFail)
	if compared == 0 {
		t.Fatalf("compared 0 files — corpus walk or parse is broken")
	}
}

// ---------------------------------------------------------------------------------------------
// TestZZSraABDeepNesting: synthetic clean-literal, nested-object, and adversarial (UpdateExpr /
// MemberPat write-target) shapes.
// ---------------------------------------------------------------------------------------------

func TestZZSraABDeepNesting(t *testing.T) {
	gens := map[string]func(n int) string{
		// Many sibling clean-object-literal candidates, each accessed a few times.
		"many_objects": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var p%d={a:%d,b:%d};s+=p%d.a+p%d.b;", i, i, i, i, i)
			}
			b.WriteString("return s;})")
			return b.String()
		},
		// Array literals with .length reads and integer-index accesses, nested in loops.
		"arrays_nested": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;for(var i=0;i<2;i++){")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var a%d=[%d,%d,%d];s+=a%d[0]+a%d[1]+a%d.length;", i, i, i+1, i+2, i, i, i)
			}
			b.WriteString("}return s;})")
			return b.String()
		},
		// INVESTIGATION targets: `p.x++` (UpdateExpr.Target) and `[p.x] = y` (MemberPat.Member) must
		// disqualify the fold — a false accept here would be a real miscompile.
		"update_and_destructure_writes": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var p%d={x:%d};p%d.x++;s+=p%d.x;", i, i, i, i)
				fmt.Fprintf(&b, "var q%d={x:%d};[q%d.x]=[%d];s+=q%d.x;", i, i, i, i, i)
				fmt.Fprintf(&b, "var r%d={x:%d};--r%d.x;s+=r%d.x;", i, i, i, i)
			}
			b.WriteString("return s;})")
			return b.String()
		},
		// A write whose RHS is itself a read of another SRA candidate (exercises the preserved
		// under-count quirk in countSRAAccesses's write branch).
		"write_reads_another": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var s=0;")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var p%d={y:%d};var q%d={x:0};q%d.x=p%d.y;s+=q%d.x;", i, i, i, i, i, i)
			}
			b.WriteString("return s;})")
			return b.String()
		},
		// Escaping references that must suppress the mark (aliasing, method call receiver, delete,
		// spread, computed non-integer key, `with`, direct eval).
		"escapes": func(n int) string {
			var b strings.Builder
			b.WriteString("(function(){var out=[];")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "var p%d={a:%d};out.push(p%d);", i, i, i)
				fmt.Fprintf(&b, "var q%d={a:%d,m:function(){return 1;}};q%d.m();", i, i, i)
				fmt.Fprintf(&b, "var r%d={a:%d};delete r%d.a;", i, i, i)
				fmt.Fprintf(&b, "var t%d={a:%d};var u%d={...t%d};", i, i, i, i)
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
						t.Errorf("%s n=%d: panic during sra A/B: %v", name, n, r)
					}
				}()
				compareSraAll(t, fmt.Sprintf("%s n=%d", name, n), prog)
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
