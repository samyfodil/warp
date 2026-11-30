package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// Fused `a.map(f).reduce(h, init)`: one loop, no intermediate array, when a runtime check proves it is
// the same program.
//
// The chain's cost is the array map builds only for reduce to walk once, plus the collector's sweep
// of it. Folding the two loops into one is a
// REORDER: every f(x_i) no longer runs before every h(...). That reorder is unobservable exactly when
// neither callback runs user code, and that is what this path guarantees:
//
//   - f and h are function literals whose bodies are a single `return` of an arithmetic / bitwise /
//     comparison / conditional expression over NUMBER literals and their own first parameters (f:
//     x, i; h: acc, cur, idx) — no closure variable, no `this`, no `arguments`, no call, and h
//     declares no fourth parameter, so the mapped array is never observable;
//   - OpArrayLen, once per chain, answers the length only for a store in a packed number format
//     (every slot in [0, length) a present plain Number; 0 otherwise, and 0 takes the ordinary path),
//     so each element read is OpArrayNumGet, a raw payload load that runs no user code;
//   - init is a number literal, so every value the expressions see is a Number, and Number arithmetic
//     and comparison run no user code and cannot throw.
//
// Nothing observable can happen before a bail — no callback has run user code, no allocation is
// visible — so the ordinary chain simply runs from the start. The receiver is a LOCAL variable, so
// re-reading it there reads the same value and evaluates nothing twice. The method guards stand for
// Get(a, "map") and Get(A, "reduce") (A is a fresh Array with a's prototype chain; the reduce guard
// on a is the stricter question).
var enableMapReduceFuse = true

// SetMapReduceFuseForTest is the ablation knob for the fused map/reduce chain.
func SetMapReduceFuseForTest(v bool) (restore func()) {
	old := enableMapReduceFuse
	enableMapReduceFuse = v
	return func() { enableMapReduceFuse = old }
}

// pureNumBody returns the single returned expression of fl when fl is a plain (non-async,
// non-generator) function literal with at most maxParams simple parameters and a body that is exactly
// `return <expr>` whose expression pureNumExpr accepts over those parameters.
func pureNumBody(fl *ast.FuncLit, maxParams int) (ast.Expr, []string, bool) {
	if fl.IsAsync || fl.IsGenerator || fl.Rest != "" || len(fl.Params) > maxParams || len(fl.Body) != 1 {
		return nil, nil, false
	}
	var names []string
	for _, p := range fl.Params {
		if p.Pat != nil || p.Default != nil || p.Rest || p.Name == "" || p.Name == "arguments" || p.Name == "eval" {
			return nil, nil, false
		}
		for _, n := range names {
			if n == p.Name {
				return nil, nil, false
			}
		}
		names = append(names, p.Name)
	}
	ret, ok := fl.Body[0].(*ast.ReturnStmt)
	if !ok || ret.Value == nil || !pureNumExpr(ret.Value, names) {
		return nil, nil, false
	}
	return ret.Value, names, true
}

// pureNumExpr: e runs no user code and cannot throw when every name in params holds a Number.
func pureNumExpr(e ast.Expr, params []string) bool {
	switch x := e.(type) {
	case *ast.NumberLit:
		return true
	case *ast.Ident:
		for _, p := range params {
			if p == x.Name {
				return true
			}
		}
		return false
	case *ast.UnaryExpr:
		switch x.Op {
		case "-", "+", "~", "!":
			return pureNumExpr(x.X, params)
		}
		return false
	case *ast.BinaryExpr:
		switch x.Op {
		case "+", "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>",
			"<", "<=", ">", ">=", "===", "!==", "==", "!=":
			return pureNumExpr(x.Left, params) && pureNumExpr(x.Right, params)
		}
		return false
	case *ast.CondExpr:
		return pureNumExpr(x.Cond, params) && pureNumExpr(x.Then, params) && pureNumExpr(x.Else, params)
	}
	return false
}

// pureNumOperand returns a register holding e (pureNumExpr accepted it, each parameter name bound to a
// register): a parameter is read where it lives, anything else lands in a fresh temp.
func (fc *funcCompiler) pureNumOperand(e ast.Expr, env map[string]uint16) uint16 {
	if id, ok := e.(*ast.Ident); ok {
		return env[id.Name]
	}
	dst := fc.pushTemp()
	fc.compilePureNumInto(dst, e, env)
	return dst
}

// compilePureNumInto compiles e into dst. dst is written only after every operand has been read, so it
// may be a register e itself reads (the accumulator).
func (fc *funcCompiler) compilePureNumInto(dst uint16, e ast.Expr, env map[string]uint16) {
	top := fc.top
	switch x := e.(type) {
	case *ast.NumberLit:
		fc.emitLoadNumber(dst, x.Value)
	case *ast.Ident:
		if env[x.Name] != dst {
			fc.e.Emit(bytecode.OpMov, dst, env[x.Name], 0)
		}
	case *ast.UnaryExpr:
		op, _ := unaryOp(x.Op)
		fc.e.Emit(op, dst, fc.pureNumOperand(x.X, env), 0)
	case *ast.BinaryExpr:
		op, _ := binOp(x.Op)
		l := fc.pureNumOperand(x.Left, env)
		r := fc.pureNumOperand(x.Right, env)
		fc.e.Emit(op, dst, l, r)
	case *ast.CondExpr:
		jElse := fc.e.Emit(bytecode.OpJumpIfFalse, 0, fc.pureNumOperand(x.Cond, env), 0)
		fc.popTo(top)
		fc.compilePureNumInto(dst, x.Then, env)
		jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(jElse, fc.here())
		fc.compilePureNumInto(dst, x.Else, env)
		fc.e.PatchTarget(jEnd, fc.here())
	default:
		panic("compilePureNumInto: unaccepted expression")
	}
	fc.popTo(top)
}

// tryFusedMapReduce compiles n = `a.map(f).reduce(h, init)` as the fused loop behind its runtime proof,
// with the ordinary chain as the bail path. ok=false leaves n to the ordinary compile untouched.
func (fc *funcCompiler) tryFusedMapReduce(n *ast.CallExpr) (uint16, bool) {
	if !enableMapReduceFuse || !enableArrayMapInline || len(fc.withScopes) > 0 || fc.envMode() {
		return 0, false
	}
	red, ok := n.Callee.(*ast.MemberExpr)
	if !ok || n.Optional || len(n.Args) != 2 || red.Computed || red.Optional || red.Key != "reduce" {
		return 0, false
	}
	mapCall, ok := red.Obj.(*ast.CallExpr)
	if !ok || mapCall.Optional || len(mapCall.Args) != 1 {
		return 0, false
	}
	mp, ok := mapCall.Callee.(*ast.MemberExpr)
	if !ok || mp.Computed || mp.Optional || mp.Key != "map" {
		return 0, false
	}
	recv, ok := mp.Obj.(*ast.Ident)
	if !ok || fc.resolveVar(recv.Name).kind != varLocal {
		return 0, false
	}
	init, ok := n.Args[1].(*ast.NumberLit)
	if !ok {
		return 0, false
	}
	fl, ok1 := mapCall.Args[0].(*ast.FuncLit)
	hl, ok2 := n.Args[0].(*ast.FuncLit)
	if !ok1 || !ok2 {
		return 0, false
	}
	fBody, fNames, ok1 := pureNumBody(fl, 2)
	hBody, hNames, ok2 := pureNumBody(hl, 3)
	if !ok1 || !ok2 {
		return 0, false
	}

	res := fc.pushTemp()
	arr := fc.pushTemp()
	fc.emitLoadVar(arr, recv.Name)
	g := fc.pushTemp()
	fc.e.Emit(bytecode.OpArrayMethodGuard, g, arr, bytecode.ArrayMethodMap)
	jBail1 := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.e.Emit(bytecode.OpArrayMethodGuard, g, arr, bytecode.ArrayMethodReduce)
	jBail2 := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	// The length as OpArrayLen reads it: a dense elements store's own count, a proven u32 the int spine
	// bounds k by. 0 -- not such a store (the guard's service arm can pass a sparse array), or an empty
	// array -- takes the ordinary chain.
	ln := fc.pushTemp()
	fc.e.Emit(bytecode.OpArrayLen, ln, arr, 0)
	jBail0 := fc.e.Emit(bytecode.OpJumpIfFalse, 0, ln, 0)
	k := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	acc := fc.pushTemp()
	fc.emitLoadNumber(acc, init.Value)
	x := fc.pushTemp()
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, ln)
	fc.e.Emit(bytecode.OpArrayNumGet, x, arr, k) // a present Number: OpArrayLen proved the format
	fEnv := map[string]uint16{}
	for i, name := range fNames {
		fEnv[name] = []uint16{x, k}[i]
	}
	t := fc.pureNumOperand(fBody, fEnv)
	hEnv := map[string]uint16{}
	for i, name := range hNames {
		hEnv[name] = []uint16{acc, t, k}[i]
	}
	fc.compilePureNumInto(acc, hBody, hEnv)
	fc.popTo(x + 1)
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, res, acc, 0)
	jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	for _, j := range []int{jBail0, jBail1, jBail2} {
		fc.e.PatchTarget(j, fc.here())
	}
	// The bail is cold (a hole, a non-Number element, a patched method): OpMapReduce, one op with its
	// own guard chain and the real chain behind it, rather than the two inlined loops, whose size would
	// cost the fused loop its registers and the int spine (mapReduceStable holds: literals only). Its
	// frame goes ABOVE the fused loop's registers, not over them: a bytecode register that is an f64
	// accumulator here and a closure there carries both classes, and the allocator promotes neither.
	slow := fc.compileMapReduce(mp, mapCall.Args[0], n.Args[0], n.Args[1])
	fc.e.Emit(bytecode.OpMov, res, slow, 0)
	fc.e.PatchTarget(jDone, fc.here())
	fc.popTo(res + 1)
	return res, true
}
