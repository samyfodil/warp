package compiler

import (
	"fmt"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Scalar replacement of `var a = new Array(n)`, behind a runtime guard.
//
// A literal array is scalar-replaced unconditionally (sralocal.go): building it is unobservable. A
// `new Array(n)` is not a literal — `Array` may not be %Array%, and its n slots start as HOLES, so a
// read of one consults the prototype chain and a store into one looks the chain up for a setter.
// Both questions have a runtime answer that holds for the whole region below, and the region is
// compiled twice: once with a scalar-replaced (OpIntrinsicIs(callee, %Array%) and OpArrayChainInert
// both true), once as written.
//
// Why the guard is enough on the scalar copy, given the region rules sraArrayRegionOK checks:
//   - every STORE is in a pure prefix of the region: nothing between the guard and the last store
//     can run user code, so the chain the guard saw inert is the chain each store looks at, and a
//     store into a hole of an extensible fresh array with nothing inherited at that index is exactly
//     the creation of an own data property — a register write;
//   - every READ is of a slot some earlier prefix statement wrote: an own data property, whose read
//     consults nothing else however the chain changes later;
//   - `a.length` is n throughout (stores stay below n);
//   - a is referenced nowhere else (the counting invariant), so the array itself is unobservable.
//
// The callee is evaluated once, before the guard, and the ordinary copy constructs from that value:
// a getter on the global `Array` runs exactly as often as in the source.
var enableSRANewArray = true

// SetSRANewArrayForTest is the ablation knob for the guarded `new Array(n)` scalar replacement.
func SetSRANewArrayForTest(v bool) (restore func()) {
	old := enableSRANewArray
	enableSRANewArray = v
	return func() { enableSRANewArray = old }
}

// sraNewArrayMax bounds n: each slot is a frame register.
const sraNewArrayMax = 16

// sraArrayCand is one guarded scalar-replacement candidate, keyed by its declaration.
type sraArrayCand struct {
	name   string
	n      int
	layout *sraObject
}

// newArrayLenInit reports n for an initializer `new <Ident>(<integer literal 1..sraNewArrayMax>)`.
func newArrayLenInit(e ast.Expr) (int, bool) {
	ne, ok := e.(*ast.NewExpr)
	if !ok || len(ne.Args) != 1 {
		return 0, false
	}
	if _, ok := ne.Callee.(*ast.Ident); !ok {
		return 0, false
	}
	n, ok := intIndex(ne.Args[0])
	if !ok || n < 1 || n > sraNewArrayMax {
		return 0, false
	}
	return n, true
}

// sraArrayRegionOK checks the region rules (see the file comment) over rest, the statements after
// the declaration in its own list: a pure prefix of stores, then statements that only read slots the
// prefix wrote, with no nested function or class and no label anywhere (the region is compiled twice).
func sraArrayRegionOK(rest []ast.Stmt, name string, n int, local func(string) bool) bool {
	written := make([]bool, n)
	prefix := true
	for _, s := range rest {
		if prefix {
			if idx, ok := sraPureFillStmt(s, name, n, local); ok {
				for _, i := range idx {
					written[i] = true
				}
				continue
			}
			prefix = false
		}
		c := &sraRegionCheck{name: name, written: written}
		c.VisitNode(s)
		if c.bad {
			return false
		}
	}
	return true
}

// sraPureFillStmt: s is `a[K] = v;` or a constant-trip unrolled loop whose body is only such stores,
// with v a number expression over literals (and the loop counter), or a bare read of one of this
// function's own locals (local reports which names are): reading a local register runs no user code,
// and the value, whatever its kind, becomes an own data property of the fresh array. Returns the
// indices stored.
func sraPureFillStmt(s ast.Stmt, name string, n int, local func(string) bool) ([]int, bool) {
	store := func(st ast.Stmt, loopVar string) (key string, idx int, ok bool) {
		es, isExpr := st.(*ast.ExprStmt)
		if !isExpr {
			return "", 0, false
		}
		m, isM := es.X.(*ast.MemberAssignExpr)
		if !isM || m.Define || !m.Computed {
			return "", 0, false
		}
		if id, isId := m.Obj.(*ast.Ident); !isId || id.Name != name {
			return "", 0, false
		}
		var params []string
		if loopVar != "" {
			params = []string{loopVar}
		}
		if id, isId := m.Value.(*ast.Ident); isId && id.Name != name && local != nil && local(id.Name) {
			// a local read: no user code (see the head comment)
		} else if !pureNumExpr(m.Value, params) {
			return "", 0, false
		}
		if k, isLit := intIndex(m.KeyExpr); isLit && k < n {
			return "", k, true
		}
		if id, isId := m.KeyExpr.(*ast.Ident); isId && loopVar != "" && id.Name == loopVar {
			return loopVar, 0, true
		}
		return "", 0, false
	}
	if _, idx, ok := store(s, ""); ok {
		return []int{idx}, true
	}
	f, ok := s.(*ast.ForStmt)
	if !ok {
		return nil, false
	}
	v, lo, hi, ok := unrollTakes(f)
	if !ok || hi > float64(n) {
		return nil, false
	}
	body := []ast.Stmt{f.Body}
	if b, isBlock := f.Body.(*ast.BlockStmt); isBlock {
		body = b.Body
	}
	var out []int
	for _, st := range body {
		key, idx, ok := store(st, v)
		if !ok {
			return nil, false
		}
		if key == "" {
			out = append(out, idx)
			continue
		}
		for i := int(lo); i < int(hi); i++ {
			out = append(out, i)
		}
	}
	return out, true
}

// sraRegionCheck walks a post-prefix statement: any store to a, any read of an index the prefix did
// not write (or of a non-literal index), a delete, a nested function/class, or a label is bad.
type sraRegionCheck struct {
	name    string
	written []bool
	bad     bool
}

func (c *sraRegionCheck) VisitString(string) {}

func (c *sraRegionCheck) VisitNode(child any) {
	if c.bad || child == nil {
		return
	}
	isA := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == c.name
	}
	switch t := child.(type) {
	case *ast.FuncLit, *ast.FuncDecl, *ast.ClassDecl, *ast.ClassExpr, *ast.LabeledStmt:
		c.bad = true
		return
	case *ast.MemberAssignExpr:
		if isA(t.Obj) {
			c.bad = true
			return
		}
	case *ast.UnaryExpr:
		if m, ok := t.X.(*ast.MemberExpr); ok && t.Op == "delete" && isA(m.Obj) {
			c.bad = true
			return
		}
	case *ast.MemberExpr:
		if isA(t.Obj) {
			if !t.Computed {
				if t.Key != "length" {
					c.bad = true
				}
				return
			}
			k, ok := intIndex(t.KeyExpr)
			if !ok || k >= len(c.written) || !c.written[k] {
				c.bad = true
			}
			return
		}
	}
	if w, ok := child.(walkable); ok {
		w.WalkChildren(c)
	}
}

// markSRANewArrays runs after the literal pass over the same scan: every `var name = new X(n)`
// declaration that passes the literal checks and the region rules becomes a candidate, bound only
// when its declaration is compiled (compileSRAArrayRegion).
func (fc *funcCompiler) markSRANewArrays(body []ast.Stmt, sc *sraScanner, blocked map[string]bool) {
	if !enableSRANewArray {
		return
	}
	bail := func(name, why string) {
		if ZZSRABailHook != nil {
			ZZSRABailHook(name, "new-array: "+why)
		}
	}
	for name, n := range sc.arrLen {
		decl := sc.arrDecl[name]
		if blocked[name] || name == "" || fc.spliceBodyNames[name] || sc.arrDeclCnt[name] != 1 ||
			sc.litDeclCnt[name] != 0 || decl == nil || decl.Kind != "var" || len(decl.Bindings) != 1 {
			bail(name, "blocked/decl")
			continue
		}
		if sc.strCount[name] != 1+sc.accCount[name] || fc.nameCaptured(name) {
			bail(name, fmt.Sprintf("string-count str=%d acc=%d / captured", sc.strCount[name], sc.accCount[name]))
			continue
		}
		layout, ok := sraLayoutCheck(&ast.ArrayLit{Elems: make([]ast.Expr, n)}, sc.accesses[name])
		if !ok || !sraDeclDominatesAccesses(body, name, sc.accCount[name], sc.sinks, nil) {
			bail(name, "layout/dominance")
			continue
		}
		var rest []ast.Stmt
		found := false
		for _, L := range collectStmtSlices(body) {
			for k, s := range L {
				if s == ast.Stmt(decl) {
					rest, found = L[k+1:], true
				}
			}
		}
		local := func(nm string) bool {
			_, ok := fc.locals[nm]
			return ok && len(fc.withScopes) == 0 && !fc.envMode()
		}
		if !found || !sraArrayRegionOK(rest, name, n, local) {
			bail(name, "region")
			continue
		}
		bail(name, "SCALAR-REPLACED")
		if fc.sraArrays == nil {
			fc.sraArrays = map[*ast.VarDecl]*sraArrayCand{}
		}
		fc.sraArrays[decl] = &sraArrayCand{name: name, n: n, layout: layout}
	}
}

// compileStmtList compiles a statement list, turning a guarded `new Array(n)` candidate's declaration
// and the rest of its list into the two-copy region.
func (fc *funcCompiler) compileStmtList(stmts []ast.Stmt) {
	fc.markArrayReserves(stmts)
	unreachable := false
	for k, st := range stmts {
		if unreachable && skippableStmt(st) {
			continue
		}
		if vd, ok := st.(*ast.VarDecl); ok {
			if cand := fc.sraArrays[vd]; cand != nil {
				fc.compileSRAArrayRegion(vd, cand, stmts[k+1:])
				return
			}
		}
		fc.compileStmt(st)
		unreachable = unreachable || endsBlock(st)
	}
}

// compileSRAArrayRegion emits the guard, the scalar-replaced copy of rest, and the ordinary copy,
// which constructs from the callee value the guard already evaluated.
func (fc *funcCompiler) compileSRAArrayRegion(vd *ast.VarDecl, cand *sraArrayCand, rest []ast.Stmt) {
	ne := vd.Bindings[0].Init.(*ast.NewExpr)
	t0 := fc.top
	callee := fc.compileExpr(ne.Callee)
	g := fc.pushTemp()
	fc.e.Emit(bytecode.OpIntrinsicIs, g, callee, value.ArrayCtorID)
	jSlow1 := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.e.Emit(bytecode.OpArrayChainInert, g, 0, 0)
	jSlow2 := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.popTo(t0)

	// The slots go ABOVE everything live here: sraAllocSlot takes them from tempBase, which at a
	// declaration inside a try block sits below the handler's completion registers (a literal is bound
	// at function entry, where tempBase is the whole story).
	saveBase := fc.tempBase
	if fc.tempBase < fc.top {
		fc.tempBase = fc.top
	}
	fc.sraBind(cand.name, cand.layout)
	if cand.layout.hasLen {
		fc.emitLoadNumber(cand.layout.lenSlot, float64(cand.n))
	}
	for _, s := range rest {
		fc.compileStmt(s)
	}
	delete(fc.sraLocals, cand.name)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	fc.e.PatchTarget(jSlow1, fc.here())
	fc.e.PatchTarget(jSlow2, fc.here())
	base := fc.pushTemp()
	fn := fc.pushTemp()
	fc.e.Emit(bytecode.OpMov, fn, callee, 0)
	arg := fc.pushTemp()
	fc.emitLoadNumber(arg, float64(cand.n))
	fc.e.Emit(bytecode.OpConstruct, base, base, 1)
	if !fc.emitStoreVar(cand.name, base) {
		fc.c.bail("sra new Array: %q not bound", cand.name)
	}
	fc.popTo(base)
	for _, s := range rest {
		fc.compileStmt(s)
	}
	fc.e.PatchTarget(jEnd, fc.here())
	fc.tempBase = saveBase // the slots are dead past the region
}

// sraNewArrayWouldFold is markSRANewArrays' question for sraWouldFold, which has no funcCompiler: a
// candidate the pass would scalar-replace must keep its IIFE unspliced, or the pass never sees it.
// The binding-scope gates (blocked, spliced, captured) are the pass's own; this asks the rest.
func sraNewArrayWouldFold(body []ast.Stmt, sc *sraScanner) bool {
	if !enableSRANewArray {
		return false
	}
	for name, n := range sc.arrLen {
		decl := sc.arrDecl[name]
		if name == "" || sc.other[name] || sc.arrDeclCnt[name] != 1 || sc.litDeclCnt[name] != 0 ||
			decl == nil || decl.Kind != "var" || len(decl.Bindings) != 1 || sc.strCount[name] != 1+sc.accCount[name] {
			continue
		}
		if _, ok := sraLayoutCheck(&ast.ArrayLit{Elems: make([]ast.Expr, n)}, sc.accesses[name]); !ok {
			continue
		}
		if !sraDeclDominatesAccesses(body, name, sc.accCount[name], sc.sinks, nil) {
			continue
		}
		for _, L := range collectStmtSlices(body) {
			for k, s := range L {
				if s == ast.Stmt(decl) && sraArrayRegionOK(L[k+1:], name, n, func(nm string) bool { return sc.declared[nm] }) {
					return true
				}
			}
		}
	}
	return false
}
