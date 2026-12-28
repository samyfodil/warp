package compiler

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// enableArrayMapInline gates the `recv.map(cb[, t])` desugar (and mapReduceSplices, which hands a chain
// to the two loops only when map is one of them). Off, map is the ordinary call and the chain is OpMapReduce.
var enableArrayMapInline = true

// SetArrayMapInlineForTest is the ablation knob for the map desugar.
func SetArrayMapInlineForTest(v bool) (restore func()) {
	old := enableArrayMapInline
	enableArrayMapInline = v
	return func() { enableArrayMapInline = old }
}

// arrayMethodCall reports whether n is an inlinable Array.prototype method call -- `recv.forEach(cb[, t])`,
// `recv.reduce(cb[, init])`, or map, find, filter, some, every or findIndex with (cb[, t]): not optional, a
// non-computed member callee, one or two non-spread args.
func arrayMethodCall(n *ast.CallExpr) (*ast.MemberExpr, uint16, bool) {
	m, ok := n.Callee.(*ast.MemberExpr)
	if !ok || n.Optional || m.Computed || m.Optional || len(n.Args) < 1 || len(n.Args) > 2 {
		return nil, 0, false
	}
	for _, a := range n.Args {
		if _, spread := a.(*ast.SpreadExpr); spread {
			return nil, 0, false
		}
	}
	switch m.Key {
	case "forEach":
		return m, bytecode.ArrayMethodForEach, true
	case "reduce":
		return m, bytecode.ArrayMethodReduce, true
	case "map":
		if enableArrayMapInline {
			return m, bytecode.ArrayMethodMap, true
		}
	case "find":
		return m, bytecode.ArrayMethodFind, true
	case "filter":
		return m, bytecode.ArrayMethodFilter, true
	case "some":
		return m, bytecode.ArrayMethodSome, true
	case "every":
		return m, bytecode.ArrayMethodEvery, true
	case "findIndex":
		return m, bytecode.ArrayMethodFindIndex, true
	}
	return nil, 0, false
}

// arrayMethodSplices reports whether method id has a loop that splices a callback's body (forEach, reduce,
// map); the others always call it.
func arrayMethodSplices(id uint16) bool {
	return id == bytecode.ArrayMethodForEach || id == bytecode.ArrayMethodReduce || id == bytecode.ArrayMethodMap
}

// compileArrayMethodCall compiles `recv.forEach(cb[, t])` / `recv.reduce(cb[, init])` / `recv.map(cb[, t])`.
// When OpArrayMethodGuard proves the resolved method is the pristine intrinsic, the call IS the spec
// algorithm, emitted as an indexed loop whose per-element callback call is an ordinary OpCall (a native
// direct call on the lowered tiers, not a host re-entry). Otherwise it is the ordinary call.
//
// Spec order on both paths: the receiver, then the method (the guard stands in for the [[Get]], which has
// no observable effect on a receiver it passes; a failed guard does the real [[Get]]), then the arguments,
// evaluated once. The guard register g sits BELOW the call frame [this, fn, args...] so the frame stays
// contiguous for the ordinary call. The result lands in g.
//
// The loops build their call window over those same registers: every extra register costs recursion
// depth through forEach (TestHostChargeKeepsTheRecursionCeiling). On the fast path g, the receiver slot
// and fn are dead once copied, so the window starts at g+1 and the length lives in g; loop-invariant
// slots are written once, and a call result never lands on a slot the next call reads unchanged.
func (fc *funcCompiler) compileArrayMethodCall(n *ast.CallExpr, m *ast.MemberExpr, id uint16) uint16 {
	g := fc.pushTemp()
	this := fc.compileExpr(m.Obj) // g+1
	fn := fc.pushTemp()           // g+2
	fc.e.Emit(bytecode.OpArrayMethodGuard, g, this, id)
	if arrayMethodSplices(id) {
		if si := fc.loopSpliceable(n.Args[0]); si != nil {
			return fc.compileArrayMethodSpliced(n, m, id, g, si)
		}
		if si, fnIdx := fc.namedSpliceable(n.Args[0]); si != nil {
			return fc.compileArrayMethodNamedSplice(n, m, id, g, si, fnIdx)
		}
	}
	jFast := fc.e.Emit(bytecode.OpJumpIfTrue, 0, g, 0)
	fc.emitMethodGet(fn, this, m) // the real [[Get]]
	fc.e.PatchTarget(jFast, fc.here())
	for _, a := range n.Args {
		fc.compileExpr(a) // g+3 (cb), g+4 (thisArg / initialValue)
	}
	jSlow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)

	fc.inlineRun(id, false, "", func() {
		fc.emitCallableCheck(fn+1, m.Key)
		switch id {
		case bytecode.ArrayMethodForEach:
			fc.emitArrayForEach(g, len(n.Args) == 2)
		case bytecode.ArrayMethodReduce:
			fc.emitArrayReduce(g, len(n.Args) == 2)
		case bytecode.ArrayMethodMap:
			fc.emitArrayMap(g, len(n.Args) == 2)
		case bytecode.ArrayMethodFind, bytecode.ArrayMethodFindIndex:
			fc.emitArrayFind(g, len(n.Args) == 2, id == bytecode.ArrayMethodFindIndex)
		case bytecode.ArrayMethodFilter:
			fc.emitArrayFilter(g, len(n.Args) == 2)
		case bytecode.ArrayMethodSome, bytecode.ArrayMethodEvery:
			fc.emitArraySomeEvery(g, len(n.Args) == 2, id == bytecode.ArrayMethodEvery)
		}
	})
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	fc.e.PatchTarget(jSlow, fc.here())
	fc.e.Emit(bytecode.OpCall, this, this, uint16(len(n.Args)))
	fc.e.Emit(bytecode.OpMov, g, this, 0)
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(g + 1)
	return g
}

// reserveTo makes sure registers up to r are allocated temps (the loop windows reach past the args).
func (fc *funcCompiler) reserveTo(r uint16) {
	for fc.top <= r {
		fc.pushTemp()
	}
}

// emitPresent emits `if !HasProperty(o, k) goto <returned patch point>`, with scratch as the flag.
func (fc *funcCompiler) emitPresent(scratch, o, k uint16) int {
	fc.e.Emit(bytecode.OpArrayHas, scratch, o, k)
	return fc.e.Emit(bytecode.OpJumpIfFalse, 0, scratch, 0)
}

// emitArrayForEach is Array.prototype.forEach's loop, Call(cb, thisArg, «O[k], k, O») for each present k
// below the initial length (read once, as LengthOfArrayLike does: an element deleted, or past a length
// the callback shrank, reads absent and is skipped). Registers: g the length, then the window w = g+1:
// [thisArg, cb, O[k], k, O] (cb copied down from g+3). The element slot doubles as the presence flag and
// takes the discarded call result. The result, in g, is undefined.
func (fc *funcCompiler) emitArrayForEach(g uint16, hasThis bool) {
	w := g + 1
	thisArg, cbSlot, v, k, o := w, w+1, w+2, w+3, w+4
	fc.reserveTo(o)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)      // the receiver, before its slot becomes thisArg
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0) // cb, before its slot becomes the element
	if hasThis {
		fc.e.Emit(bytecode.OpMov, thisArg, g+4, 0) // before its slot becomes k
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, thisArg, 0, 0)
	}
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(v, o, k)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, v, w, 3)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpLoadUndef, g, 0, 0)
}

// emitArrayFind is Array.prototype.find's loop: the first O[k] below the initial length, a hole read
// through [[Get]] as find reads every index, for which Call(predicate, thisArg, «O[k], k, O») is truthy,
// else undefined; findIndex's (index) answers that k, else -1. Registers: g the length, then the window
// w = g+1: [thisArg, cb, O[k], k, O] (cb copied down from g+3) and the test past it, so the element
// outlives the call. The result, in g, is the element or index found.
func (fc *funcCompiler) emitArrayFind(g uint16, hasThis, index bool) {
	w := g + 1
	thisArg, cbSlot, v, k, o, test := w, w+1, w+2, w+3, w+4, w+5
	fc.reserveTo(test)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)      // the receiver, before its slot becomes thisArg
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0) // cb, before its slot becomes the element
	if hasThis {
		fc.e.Emit(bytecode.OpMov, thisArg, g+4, 0) // before its slot becomes k
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, thisArg, 0, 0)
	}
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, test, w, 3)
	jFound := fc.e.Emit(bytecode.OpJumpIfTrue, 0, test, 0)
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	found := v
	if index {
		fc.e.Emit(bytecode.OpLoadSmallInt, g, 0xFFFF, 0) // int16 -1
		found = k
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, g, 0, 0)
	}
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jFound, fc.here())
	fc.e.Emit(bytecode.OpMov, g, found, 0)
	fc.e.PatchTarget(jEnd, fc.here())
}

// emitArraySomeEvery is Array.prototype.some's loop: true at the first present k below the initial length
// for which Call(cb, thisArg, «O[k], k, O») is truthy, else false; every's (every) false at the first
// falsy one, else true. Registers: emitArrayFind's, the element slot doubling as the presence flag. The
// result, in g, is the Boolean.
func (fc *funcCompiler) emitArraySomeEvery(g uint16, hasThis, every bool) {
	w := g + 1
	thisArg, cbSlot, v, k, o, test := w, w+1, w+2, w+3, w+4, w+5
	fc.reserveTo(test)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0)
	if hasThis {
		fc.e.Emit(bytecode.OpMov, thisArg, g+4, 0)
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, thisArg, 0, 0)
	}
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(v, o, k)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, test, w, 3)
	decide := bytecode.OpJumpIfTrue
	if every {
		decide = bytecode.OpJumpIfFalse
	}
	jDecided := fc.e.Emit(decide, 0, test, 0)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.loadConst(g, value.Bool(every))
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jDecided, fc.here())
	fc.loadConst(g, value.Bool(!every))
	fc.e.PatchTarget(jEnd, fc.here())
}

// emitArrayFilter is Array.prototype.filter's loop: A = ArraySpeciesCreate(O, 0) -- ArrayCreate(0), the
// guard having proved the species default -- then, for each present k below the initial length whose
// Call(cb, thisArg, «O[k], k, O») is truthy, CreateDataPropertyOrThrow(A, to, O[k]) and to + 1. A is
// unreachable from user code until it is returned, so its define never meets an own or frozen property.
// Registers: emitArrayFind's (the element slot doubling as the presence flag), then A and to. The
// result, in g, is A.
func (fc *funcCompiler) emitArrayFilter(g uint16, hasThis bool) {
	w := g + 1
	thisArg, cbSlot, v, k, o, test, a, to := w, w+1, w+2, w+3, w+4, w+5, w+6, w+7
	fc.reserveTo(to)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0)
	if hasThis {
		fc.e.Emit(bytecode.OpMov, thisArg, g+4, 0)
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, thisArg, 0, 0)
	}
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, to, 0, 0)
	fc.e.Emit(bytecode.OpArrayCreate, a, to, 0)
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(v, o, k)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, test, w, 3)
	jOut := fc.e.Emit(bytecode.OpJumpIfFalse, 0, test, 0)
	fc.e.Emit(bytecode.OpDefineIndex, a, to, v)
	fc.e.Emit(bytecode.OpInc, to, to, 0)
	fc.e.PatchTarget(jOut, fc.here())
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, g, a, 0)
}

// emitArrayReduce is Array.prototype.reduce's loop: the accumulator starts at initialValue, or else at
// the first present element (TypeError when there is none), then acc = Call(cb, undefined, «acc, O[k], k,
// O») for each later present k below the initial length. Registers: g the length, then the window
// w = g+1: [undefined, cb, acc, O[k], k, O] (cb copied down from g+3, initialValue down from g+4); the
// call writes its result straight into acc, and the element slot doubles as the presence flag. The
// result, in g, is acc.
func (fc *funcCompiler) emitArrayReduce(g uint16, hasInit bool) {
	w := g + 1
	cbSlot, acc, v, k, o := w+1, w+2, w+3, w+4, w+5
	fc.reserveTo(o)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0)
	if hasInit {
		fc.e.Emit(bytecode.OpMov, acc, g+4, 0)
	}
	fc.e.Emit(bytecode.OpLoadUndef, w, 0, 0)
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	if !hasInit {
		// kPresent search: the first present element seeds the accumulator.
		find := fc.here()
		jEmpty := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
		jAbsent := fc.emitPresent(v, o, k)
		fc.e.Emit(bytecode.OpGetIndex, acc, o, k)
		fc.e.Emit(bytecode.OpInc, k, k, 0)
		jSeeded := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(jAbsent, fc.here())
		fc.e.Emit(bytecode.OpInc, k, k, 0)
		fc.e.EmitJump(bytecode.OpJump, find, 0, 0)
		fc.e.PatchTarget(jEmpty, fc.here())
		fc.e.Emit(bytecode.OpThrowTypeError, fc.c.propNameConst("Reduce of empty array with no initial value"), 0, 0)
		fc.e.PatchTarget(jSeeded, fc.here())
	}
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(v, o, k)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, acc, w, 4)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, g, acc, 0)
}

// emitArrayMap is Array.prototype.map's loop: A = ArraySpeciesCreate(O, len) -- ArrayCreate(len), since
// the guard proved the species default -- then, for each present k below the initial length,
// CreateDataPropertyOrThrow(A, k, Call(cb, thisArg, «O[k], k, O»)). An absent k stays absent in A, so a
// hole in O is a hole in A and A's length is len. A is unreachable from user code until the call
// returns it, so its define never meets an own or frozen property. Registers: emitArrayForEach's (g the
// length, the window w = g+1: [thisArg, cb, O[k], k, O]) plus A in g+6, the one extra slot map pays over
// forEach; the call result lands in the element slot, which the define then reads. The result, in g,
// is A.
func (fc *funcCompiler) emitArrayMap(g uint16, hasThis bool) {
	w := g + 1
	thisArg, cbSlot, v, k, o, a := w, w+1, w+2, w+3, w+4, w+5
	fc.reserveTo(a)
	fc.e.Emit(bytecode.OpMov, o, g+1, 0)
	fc.e.Emit(bytecode.OpMov, cbSlot, g+3, 0)
	if hasThis {
		fc.e.Emit(bytecode.OpMov, thisArg, g+4, 0)
	} else {
		fc.e.Emit(bytecode.OpLoadUndef, thisArg, 0, 0)
	}
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpArrayCreate, a, g, 0)
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(v, o, k)
	fc.e.Emit(bytecode.OpGetIndex, v, o, k)
	fc.e.Emit(bytecode.OpCall, v, w, 3)
	fc.e.Emit(bytecode.OpDefineIndex, a, k, v)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, g, a, 0)
}

// emitArrayMapSpliced is emitArrayMap with the callback's body spliced into the loop: the receiver
// stays in g+1, k counts in g+2, the dead callback slot g+3 is the presence flag, and A lives in g+4 --
// where a thisArg arrived, when there is one; a spliced body cannot read it. Each present element's
// body result is defined at A[k]. The result, in g, is A.
func (fc *funcCompiler) emitArrayMapSpliced(g uint16, si *spliceInfo) {
	o, k, flag, a := g+1, g+2, g+3, g+4
	fc.reserveTo(a)
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpArrayCreate, a, g, 0)
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(flag, o, k)
	res := fc.emitLoopSplice(si, o, k, nil)
	fc.e.Emit(bytecode.OpDefineIndex, a, k, res)
	fc.popTo(res)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, g, a, 0)
}

// compileArrayMethodSpliced finishes compileArrayMethodCall (the receiver in g+1, the guard in g) for a
// callback literal the loop splices. The fast path never needs the function object, and creating one is
// unobservable, so the literal is evaluated on the ordinary-call path only; a second argument keeps its
// place in the order on both paths (it follows the literal, whose evaluation has no effect to order
// against). Both paths leave the temp stack at g+1.
func (fc *funcCompiler) compileArrayMethodSpliced(n *ast.CallExpr, m *ast.MemberExpr, id, g uint16, si *spliceInfo) uint16 {
	this := g + 1
	jSlow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.reserveTo(g + 3) // the method and callback slots, dead here: k and the presence flag
	if len(n.Args) == 2 {
		fc.compileExpr(n.Args[1]) // g+4: thisArg (unused by a spliced body) / initialValue
	}
	fc.inlineRun(id, false, "", func() {
		switch id {
		case bytecode.ArrayMethodForEach:
			fc.emitArrayForEachSpliced(g, si)
		case bytecode.ArrayMethodReduce:
			fc.emitArrayReduceSpliced(g, len(n.Args) == 2, si)
		case bytecode.ArrayMethodMap:
			fc.emitArrayMapSpliced(g, si)
		}
	})
	fc.popTo(g + 1)
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	fc.e.PatchTarget(jSlow, fc.here())
	// The receiver is live again on this path; the method, then the arguments, go above it.
	fc.reserveTo(this)
	fn := fc.pushTemp()
	fc.emitMethodGet(fn, this, m)
	for _, a := range n.Args {
		fc.compileExpr(a)
	}
	fc.e.Emit(bytecode.OpCall, this, this, uint16(len(n.Args)))
	fc.e.Emit(bytecode.OpMov, g, this, 0)
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(g + 1)
	return g
}

// loopSpliceable returns the splice plan for a callback the inlined loop can splice instead of calling:
// a function or arrow literal that spliceableFuncLit admits. Its refusals are exactly what a per-element
// splice needs: no nested function or class that could capture a parameter (the parameters live in
// registers every iteration reuses, not in a fresh per-call binding; the nested functions it does admit
// are spliced too), and no this / arguments / super / new.target / yield / await, so the callback's
// thisArg and argument count are unobservable. The literal is still evaluated as an argument -- the
// ordinary call needs the function -- so its free variables are captured exactly as before and the
// spliced body reaches them the same way.
func (fc *funcCompiler) loopSpliceable(arg ast.Expr) *spliceInfo {
	fl, ok := arg.(*ast.FuncLit)
	if !ok || len(fc.withScopes) > 0 {
		return nil
	}
	params, nested, iifes, ok := spliceableFuncLit(fc, fl, 0)
	if !ok {
		return nil
	}
	return &spliceInfo{fn: fl, params: params, nested: nested, iifes: iifes}
}

// emitLoopSplice splices si's body for element k of o: the parameters take, in order, the accumulator
// (acc != nil, reduce), O[k], k and O, then undefined past those; a rest parameter takes the ones past
// the named parameters. O[k] is read even when no parameter takes it, as the spec's Get does. Returns
// the body's result slot, the lowest register it allocated (the caller pops it).
func (fc *funcCompiler) emitLoopSplice(si *spliceInfo, o, k uint16, acc *uint16) uint16 {
	res := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, res, 0, 0)
	var srcs []func(dst uint16)
	if acc != nil {
		a := *acc
		srcs = append(srcs, func(dst uint16) { fc.e.Emit(bytecode.OpMov, dst, a, 0) })
	}
	elemPos := len(srcs)
	srcs = append(srcs,
		func(dst uint16) { fc.e.Emit(bytecode.OpGetIndex, dst, o, k) },
		func(dst uint16) { fc.e.Emit(bytecode.OpMov, dst, k, 0) },
		func(dst uint16) { fc.e.Emit(bytecode.OpMov, dst, o, 0) })
	nargs := len(si.params)
	if si.fn.Rest != "" && nargs < len(srcs) {
		nargs = len(srcs)
	}
	if elemPos >= nargs {
		srcs[elemPos](fc.pushTemp()) // Get(O, Pk) runs whether or not a parameter receives it
	}
	argBase := fc.top
	for i := 0; i < nargs; i++ {
		dst := fc.pushTemp()
		if i < len(srcs) {
			srcs[i](dst)
		} else {
			fc.e.Emit(bytecode.OpLoadUndef, dst, 0, 0)
		}
	}
	fc.spliceBody(si, res, argBase, nargs)
	return res
}

// emitArrayForEachSpliced is emitArrayForEach with the callback's body spliced into the loop instead of
// called: no call window, so the receiver stays in its slot g+1, k counts in the dead method slot g+2,
// the length lives in g, and the dead callback slot g+3 is the presence flag. The result, in g, is
// undefined; a `return` in the body ends that element's pass.
func (fc *funcCompiler) emitArrayForEachSpliced(g uint16, si *spliceInfo) {
	o, k, flag := g+1, g+2, g+3
	fc.reserveTo(flag)
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(flag, o, k)
	res := fc.emitLoopSplice(si, o, k, nil)
	fc.popTo(res)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpLoadUndef, g, 0, 0)
}

// emitArrayReduceSpliced is emitArrayReduce with the callback's body spliced into the loop: the receiver
// stays in g+1, k counts in g+2, the dead callback slot g+3 is the presence flag, and the accumulator
// lives in g+4 -- where initialValue arrived, when there is one. Each element's body result becomes the
// accumulator. The result, in g, is acc.
func (fc *funcCompiler) emitArrayReduceSpliced(g uint16, hasInit bool, si *spliceInfo) {
	o, k, flag, acc := g+1, g+2, g+3, g+4
	fc.reserveTo(acc)
	fc.e.Emit(bytecode.OpGetProp, g, o, fc.c.propNameConst("length"))
	fc.e.Emit(bytecode.OpLoadSmallInt, k, 0, 0)
	if !hasInit {
		find := fc.here()
		jEmpty := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
		jAbsent := fc.emitPresent(flag, o, k)
		fc.e.Emit(bytecode.OpGetIndex, acc, o, k)
		fc.e.Emit(bytecode.OpInc, k, k, 0)
		jSeeded := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(jAbsent, fc.here())
		fc.e.Emit(bytecode.OpInc, k, k, 0)
		fc.e.EmitJump(bytecode.OpJump, find, 0, 0)
		fc.e.PatchTarget(jEmpty, fc.here())
		fc.e.Emit(bytecode.OpThrowTypeError, fc.c.propNameConst("Reduce of empty array with no initial value"), 0, 0)
		fc.e.PatchTarget(jSeeded, fc.here())
	}
	head := fc.here()
	jExit := fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, g)
	jSkip := fc.emitPresent(flag, o, k)
	a := acc
	res := fc.emitLoopSplice(si, o, k, &a)
	fc.e.Emit(bytecode.OpMov, acc, res, 0)
	fc.popTo(res)
	fc.e.PatchTarget(jSkip, fc.here())
	fc.e.Emit(bytecode.OpInc, k, k, 0)
	fc.e.EmitJump(bytecode.OpJump, head, 0, 0)
	fc.e.PatchTarget(jExit, fc.here())
	fc.e.Emit(bytecode.OpMov, g, acc, 0)
}

// emitCallableCheck is IsCallable(callbackfn) -- step 3 of forEach, reduce and map -- for the callback in cb.
func (fc *funcCompiler) emitCallableCheck(cb uint16, method string) {
	ok := fc.pushTemp()
	fc.c.internTypeNames() // parity with compileTypeofIs
	fc.e.Emit(bytecode.OpTypeofIs, ok, cb, fc.c.typeName("function"))
	jCallable := fc.e.Emit(bytecode.OpJumpIfTrue, 0, ok, 0)
	fc.e.Emit(bytecode.OpThrowTypeError, fc.c.propNameConst("Array.prototype."+method+": callback is not a function"), 0, 0)
	fc.e.PatchTarget(jCallable, fc.here())
	fc.popTo(ok)
}

// declFunc is a function declared at a function's top level: see funcCompiler.declFuncs.
type declFunc struct {
	decl *ast.FuncDecl
	idx  int    // its FuncProto index
	slot uint16 // its hoisted local slot
}

// noteDeclFunc records a top-level function declaration for namedSpliceable; a second declaration of
// the same name makes the name ambiguous (the last one wins at run time), so it records nothing usable.
func (fc *funcCompiler) noteDeclFunc(n *ast.FuncDecl, idx int) {
	if fc.declFuncs == nil {
		fc.declFuncs = map[string]*declFunc{}
	}
	if _, dup := fc.declFuncs[n.Name]; dup {
		fc.declFuncs[n.Name] = nil
		return
	}
	fc.declFuncs[n.Name] = &declFunc{decl: n, idx: idx, slot: fc.locals[n.Name]}
}

// resolvesGlobal reports whether name, read here, reaches the global scope: no local or upvalue of this
// function or any enclosing one binds it, and no `with` or eval-resolved scope could intercept it. Pure
// -- unlike resolveVar it registers no upvalue.
func (fc *funcCompiler) resolvesGlobal(name string) bool {
	for f := fc; f != nil; f = f.parent {
		if _, ok := f.locals[name]; ok {
			return false
		}
		if _, ok := f.upvalIndex[name]; ok {
			return false
		}
		if len(f.withScopes) > 0 || f.envRole == bytecode.EnvResolved {
			return false
		}
	}
	return true
}

// namedSpliceable returns the splice plan and FuncProto index for a callback that is the NAME of a
// function declared at this function's top level -- `a.reduce(add, 0)` -- when its body is spliceable
// and every free name in it resolves to a global. The last condition is what makes a runtime code-
// identity check (OpFuncIs) enough: any closure of that FuncProto then behaves exactly like the spliced
// body, whichever activation created it. The name must still denote the declaration at the call site
// (not a block binding shadowing it); a reassignment is caught at run time by OpFuncIs.
func (fc *funcCompiler) namedSpliceable(arg ast.Expr) (*spliceInfo, uint16) {
	id, ok := arg.(*ast.Ident)
	if !ok || len(fc.withScopes) > 0 || fc.envRole == bytecode.EnvResolved {
		return nil, 0
	}
	d := fc.declFuncs[id.Name]
	if d == nil || d.idx > maxOperand { // OpFuncIs names the FuncProto by an operand
		return nil, 0
	}
	if slot, ok := fc.locals[id.Name]; !ok || slot != d.slot {
		return nil, 0
	}
	fl := &ast.FuncLit{Params: d.decl.Params, Rest: d.decl.Rest, Body: d.decl.Body, IsGenerator: d.decl.IsGenerator, IsAsync: d.decl.IsAsync}
	params, nested, iifes, ok := spliceableFuncLit(fc, fl, 0)
	if !ok {
		return nil, 0
	}
	own := map[string]bool{fl.Rest: true}
	for _, p := range params {
		own[p] = true
	}
	for _, v := range spliceAllVarDecls(fl.Body, nested) {
		own[v.name] = true
	}
	names := map[string]bool{}
	collectSpliceBodyNames(fl.Body, names)
	for name := range names {
		if !own[name] && !fc.resolvesGlobal(name) {
			return nil, 0 // the body reads a local of some activation: only that activation's closure matches it
		}
	}
	return &spliceInfo{fn: fl, params: params, nested: nested, iifes: iifes, name: id.Name, proto: int(d.idx) + 1}, uint16(d.idx)
}

// compileArrayMethodNamedSplice finishes compileArrayMethodCall for a declared-function callback. On the
// fast path the arguments are evaluated once, then OpFuncIs checks the callback is still that
// declaration's code: the spliced loop if so, the calling loop (emitArrayForEach / emitArrayReduce, with
// the callable check) if the name was reassigned. The guard-failed path is the ordinary call.
func (fc *funcCompiler) compileArrayMethodNamedSplice(n *ast.CallExpr, m *ast.MemberExpr, id, g uint16, si *spliceInfo, fnIdx uint16) uint16 {
	this, cb := g+1, g+3
	jSlow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.reserveTo(g + 2) // the method slot: dead on this path
	for _, a := range n.Args {
		fc.compileExpr(a) // g+3 (cb), g+4 (thisArg / initialValue)
	}
	argTop := fc.top
	same := fc.pushTemp()
	fc.e.Emit(bytecode.OpFuncIs, same, cb, fnIdx)
	jCalled := fc.e.Emit(bytecode.OpJumpIfFalse, 0, same, 0)
	fc.popTo(argTop)
	fc.inlineRun(id, false, "", func() {
		switch id {
		case bytecode.ArrayMethodForEach:
			fc.emitArrayForEachSpliced(g, si)
		case bytecode.ArrayMethodReduce:
			fc.emitArrayReduceSpliced(g, len(n.Args) == 2, si)
		case bytecode.ArrayMethodMap:
			fc.emitArrayMapSpliced(g, si)
		}
	})
	fc.popTo(argTop)
	jEnd1 := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	fc.e.PatchTarget(jCalled, fc.here())
	fc.inlineRun(id, false, "", func() {
		fc.emitCallableCheck(cb, m.Key)
		switch id {
		case bytecode.ArrayMethodForEach:
			fc.emitArrayForEach(g, len(n.Args) == 2)
		case bytecode.ArrayMethodReduce:
			fc.emitArrayReduce(g, len(n.Args) == 2)
		case bytecode.ArrayMethodMap:
			fc.emitArrayMap(g, len(n.Args) == 2)
		}
	})
	fc.popTo(g + 1)
	jEnd2 := fc.e.Emit(bytecode.OpJump, 0, 0, 0)

	fc.e.PatchTarget(jSlow, fc.here())
	// The receiver is live again on this path; the method, then the arguments, go above it.
	fc.reserveTo(this)
	fn := fc.pushTemp()
	fc.emitMethodGet(fn, this, m)
	for _, a := range n.Args {
		fc.compileExpr(a)
	}
	fc.e.Emit(bytecode.OpCall, this, this, uint16(len(n.Args)))
	fc.e.Emit(bytecode.OpMov, g, this, 0)
	fc.e.PatchTarget(jEnd1, fc.here())
	fc.e.PatchTarget(jEnd2, fc.here())
	fc.popTo(g + 1)
	return g
}

// spreadRoom is the argument count up to which OpCallSpread's machine code copies the arguments into
// the frame (jitcore.HandCallSpread), its C: this, the function and the arguments from slot base+3 on,
// slots the frame keeps for it.
const spreadRoom = 16

// defaultCtorArgs names the default derived constructor's rest parameter.
const defaultCtorArgs = "%args"

// emitSuperCallSpread emits OpSuperCallSpread of the array in slot src into slot dst, its arguments
// copied from slot dst+1 on (jitcore.HandSuperCallSpread); src is below dst.
func (fc *funcCompiler) emitSuperCallSpread(dst, src uint16) {
	mark := fc.top
	fc.reserveTo(dst + 1 + spreadRoom)
	fc.popTo(mark)
	fc.e.Emit(bytecode.OpSuperCallSpread, dst, src, spreadRoom)
}

// emitCallSpread emits OpCallSpread over the call frame at base.
func (fc *funcCompiler) emitCallSpread(base uint16) {
	mark := fc.top
	fc.reserveTo(base + 4 + spreadRoom)
	fc.popTo(mark)
	fc.e.Emit(bytecode.OpCallSpread, base, base, spreadRoom)
}

// maxSpreadArity is the largest spread length compileTrailingSpreadCall dispatches to a fixed-arity call.
const maxSpreadArity = 4

// trailingOnlySpread reports whether args has exactly one spread element, and it is the last.
func trailingOnlySpread(args []ast.Expr) bool {
	for i, a := range args {
		if _, spread := a.(*ast.SpreadExpr); spread != (i == len(args)-1) {
			return false
		}
	}
	return len(args) > 0
}

// compileTrailingSpreadCall compiles `f(a0, …, an-1, ...x)` with the frame [this, fn] already at base.
// When x passes the for-of entry guard (a genuine Array, a pristine iteration protocol) and
// OpArrayPlainLen says reading its elements runs no code, spreading x yields exactly x[0..len) and the
// count is fixed before the first read -- so a length up to maxSpreadArity dispatches to an ordinary
// fixed-arity OpCall with those elements in the frame: a native direct call, where the general path
// builds a fresh argument array in Go (OpAppendElem / OpAppendSpread) and unpacks it again at
// OpCallSpread. Anything else takes that general path. Spec order is kept: every argument is evaluated
// before the spread is iterated, and the spread is last.
func (fc *funcCompiler) compileTrailingSpreadCall(n *ast.CallExpr, base uint16) uint16 {
	nfix := len(n.Args) - 1
	for _, a := range n.Args[:nfix] {
		fc.compileExpr(a) // base+2 …
	}
	src := fc.compileExpr(n.Args[nfix].(*ast.SpreadExpr).X) // base+2+nfix: also element 0's slot
	fc.markPos(fc.e.Len(), n.Pos)                           // V8 iterates the spread in the call, at its position
	g := fc.pushTemp()
	fc.e.Emit(bytecode.OpForOfFastGuard, g, src, 0)
	jGeneral := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.e.Emit(bytecode.OpArrayPlainLen, g, src, 0)
	var jEnds []int
	if si, fnIdx := fc.namedSpliceable(n.Callee); si != nil { // a declared g: spliced at its own arity (callsplice.go)
		if j := fc.emitCallSplicePreArm(si, fnIdx, base+1, g, base, len(si.params)-nfix, func(i int, dst uint16) {
			if i < nfix {
				fc.e.Emit(bytecode.OpMov, dst, base+2+uint16(i), 0)
				return
			}
			fc.e.Emit(bytecode.OpLoadSmallInt, dst, uint16(i-nfix), 0)
			fc.e.Emit(bytecode.OpGetIndex, dst, src, dst)
		}); j >= 0 {
			jEnds = append(jEnds, j)
		}
	}
	for k := 0; k <= maxSpreadArity; k++ {
		mark := fc.top
		kr := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadSmallInt, kr, uint16(k), 0)
		fc.e.Emit(bytecode.OpStrictEq, kr, g, kr)
		jNext := fc.e.Emit(bytecode.OpJumpIfFalse, 0, kr, 0)
		fc.popTo(mark)
		// Elements into src+j from the LAST down: src itself (element 0's slot) is read from until the
		// end, and g (src+1) is dead once this arm is taken.
		fc.reserveTo(src + uint16(k))
		idx := fc.pushTemp()
		for j := k - 1; j >= 0; j-- {
			fc.e.Emit(bytecode.OpLoadSmallInt, idx, uint16(j), 0)
			fc.e.Emit(bytecode.OpGetIndex, src+uint16(j), src, idx)
		}
		fc.popTo(mark)
		fc.e.Emit(bytecode.OpCall, base, base, uint16(nfix+k))
		jEnds = append(jEnds, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jNext, fc.here())
	}
	if nfix == 0 {
		// A lone `f(...x)` past the guard but not dispatched (longer, or not plain): x itself is the
		// argument array -- OpCallSpread's unpacking (vm.spreadArgs) is the iterator's semantics,
		// re-reading the length each step and reading each index through [[Get]] -- so no copy.
		fc.emitCallSpread(base)
		jEnds = append(jEnds, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
	}
	// The general path: a fresh argument array [a0, …, an-1, ...x] at base+2 for OpCallSpread.
	// With fixed arguments, a guard-passing x that no arm took falls through to here too.
	fc.e.PatchTarget(jGeneral, fc.here())
	arr := fc.pushTemp()
	fc.e.Emit(bytecode.OpNewArray, arr, arr, 0)
	for i := 0; i < nfix; i++ {
		fc.e.Emit(bytecode.OpAppendElem, arr, base+2+uint16(i), 0)
	}
	fc.e.Emit(bytecode.OpAppendSpread, arr, src, 0)
	fc.e.Emit(bytecode.OpMov, base+2, arr, 0)
	fc.emitCallSpread(base)
	for _, j := range jEnds {
		fc.e.PatchTarget(j, fc.here())
	}
	fc.popTo(base + 1)
	return base
}

// applyCall reports whether n is `f.apply(t, arr)`: not optional, a non-computed member callee named
// apply, exactly two non-spread args.
func applyCall(n *ast.CallExpr) (*ast.MemberExpr, bool) {
	m, ok := n.Callee.(*ast.MemberExpr)
	if !ok || n.Optional || m.Computed || m.Optional || m.Key != "apply" || len(n.Args) != 2 {
		return nil, false
	}
	for _, a := range n.Args {
		if _, spread := a.(*ast.SpreadExpr); spread {
			return nil, false
		}
	}
	return m, true
}

// maxApplyArity is the largest argument-array length compileApplyCall dispatches to a fixed-arity
// call. Two, not maxSpreadArity: every register the fold adds to the CALLER's frame costs recursion
// depth, and at 2 the arms reuse the argument-array's own slot and the guard temp (one register in
// total). A third would put `function f(n){ return n ? f.apply(null,[n-1])+1 : 0 }` under the ceiling
// TestHostChargeKeepsTheRecursionCeiling pins.
const maxApplyArity = 2

// compileApplyCall compiles `f.apply(t, arr)` over the ordinary method-call frame [f, f.apply, t, arr].
// When the method is the intrinsic %Function.prototype.apply% (OpIntrinsicIs) and arr passes the checks
// a trailing spread does (the for-of entry guard, then OpArrayPlainLen), CreateListFromArrayLike(arr) is
// exactly arr[0..len) and runs no code, so a length up to maxApplyArity is an ordinary fixed-arity call
// of f with this=t: the frame becomes [t, f, arr[0], ...] in place, a native direct call where apply's
// host frame builds the argument list in Go. A non-callable f throws apply's TypeError from that call
// too. Anything else is the real call of the method, on the untouched frame.
//
// The dispatch decrements the length and tests it FALSY (OpInc C=1, then OpJumpIfFalse) rather than
// comparing it against each k in a temp: -1 (not a plain array) walks away from zero, never into an arm.
func (fc *funcCompiler) compileApplyCall(m *ast.MemberExpr, args []ast.Expr) uint16 {
	base := fc.top
	if fc.compileExpr(m.Obj) != base {
		fc.c.bail("apply fold: receiver register mismatch")
	}
	fn := fc.pushTemp() // base+1
	// The method GET through the method-guard probe: a function receiver's `apply` is inherited from
	// %Function.prototype%, which the object IC does not cover.
	fc.emitMethodResolve(fn, base, m, bytecode.MGFunctionApply, true)
	t, arr := fc.compileExpr(args[0]), fc.compileExpr(args[1])
	if t != base+2 || arr != base+3 {
		fc.c.bail("apply fold: argument register mismatch")
	}
	g := fc.pushTemp() // base+4 — the only register the fold adds
	fc.e.Emit(bytecode.OpIntrinsicIs, g, fn, value.ApplyMethodID)
	jNotApply := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.e.Emit(bytecode.OpForOfFastGuard, g, arr, 0)
	jNotPlain := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.e.Emit(bytecode.OpArrayPlainLen, g, arr, 0)
	var jEnds []int
	if si, fnIdx := fc.namedSpliceable(m.Obj); si != nil { // a declared g: spliced at its own arity (callsplice.go)
		if j := fc.emitCallSplicePreArm(si, fnIdx, base, g, base, len(si.params), func(i int, dst uint16) {
			fc.e.Emit(bytecode.OpLoadSmallInt, dst, uint16(i), 0)
			fc.e.Emit(bytecode.OpGetIndex, dst, arr, dst)
		}); j >= 0 {
			jEnds = append(jEnds, j)
		}
	}
	arms := make([]int, 0, maxApplyArity+1)
	for k := 0; k <= maxApplyArity; k++ {
		if k > 0 {
			fc.e.Emit(bytecode.OpInc, g, g, 1) // length-k; only the k-th arm sees zero
		}
		arms = append(arms, fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0))
	}
	jSlow := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	for k, jArm := range arms {
		fc.e.PatchTarget(jArm, fc.here())
		mark := fc.top
		// [f, apply, t, arr] -> [t, f, arr]: arr lands in element 0's slot, and each element is read
		// into place from the last down -- the slot being written doubles as the index register, and
		// element 0 (which must read arr from its own slot LAST) uses g, dead once the arm is taken.
		fc.e.Emit(bytecode.OpMov, fn, base, 0)
		fc.e.Emit(bytecode.OpMov, base, t, 0)
		fc.e.Emit(bytecode.OpMov, t, arr, 0)
		fc.reserveTo(t + uint16(k))
		for j := k - 1; j >= 1; j-- {
			fc.e.Emit(bytecode.OpLoadSmallInt, t+uint16(j), uint16(j), 0)
			fc.e.Emit(bytecode.OpGetIndex, t+uint16(j), t, t+uint16(j))
		}
		if k > 0 {
			fc.e.Emit(bytecode.OpLoadSmallInt, g, 0, 0)
			fc.e.Emit(bytecode.OpGetIndex, t, t, g)
		}
		fc.popTo(mark)
		fc.e.Emit(bytecode.OpCall, base, base, uint16(k))
		jEnds = append(jEnds, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
	}
	fc.e.PatchTarget(jNotApply, fc.here())
	fc.e.PatchTarget(jNotPlain, fc.here())
	fc.e.PatchTarget(jSlow, fc.here())
	fc.e.Emit(bytecode.OpCall, base, base, 2)
	for _, j := range jEnds {
		fc.e.PatchTarget(j, fc.here())
	}
	fc.popTo(base + 1)
	return base
}
