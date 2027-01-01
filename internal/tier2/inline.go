package tier2

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// inlinable reports whether callee's body can be built into a call: a small plain function whose
// frame holds nothing but its registers.
func inlinable(callee *Fn, opt Options) bool { return unfit(callee, opt) == "" }

// unfit is why callee is not inlinable, "" when it is.
func unfit(callee *Fn, opt Options) string {
	p := callee.Proto
	if why := declineFn(callee, opt.MaxInlineInstrs); why != "" {
		return "callee: " + why
	}
	if p.UsesArguments || p.HasRest || p.UsesSuper || p.UsesNewTarget || p.IsClassCtor || p.DerivedCtor ||
		p.HasEnvSlots() || p.UsesContext {
		return "callee: arguments, rest, super, new.target, a class constructor, env slots or a context"
	}
	if !p.Strict {
		// A sloppy callee's this is the caller's bound by the call's rules: only one that never
		// reads it.
		for ip := 0; ip < callee.Len(); ip++ {
			if op, _, _, _ := callee.Instr(ip); op == bytecode.OpLoadThis {
				return "callee: a sloppy function reading this"
			}
		}
	}
	return ""
}

// fits reports whether bodies of callees, nil ones none, may be built in here: the depth and the
// growth budgets.
func (fr *frame) fits(callees ...*Fn) bool {
	b := fr.b
	if !b.opt.Inline || fr.depth+1 > b.opt.MaxInlineDepth {
		b.why = "over the depth budget"
		return false
	}
	n := b.inlined
	for _, c := range callees {
		if c != nil {
			n += c.Len()
		}
	}
	if n > (b.opt.MaxGrowth-1)*b.f.Fn.Len() {
		b.why = "over the growth budget"
		return false
	}
	return true
}

// attempt runs build from the current block, and takes back what it built when it reports false or
// an inlined body aborts. Every register build reads from the current block must be read before.
func (fr *frame) attempt(build func() bool) (ok bool) {
	b := fr.b
	at := fr.cur
	nVals, kind, control := len(at.Values), at.Kind, at.Control
	nBlocks, inlined, callees := len(b.f.Blocks), b.inlined, len(b.f.Inlined)
	fresh := at.bst().fresh
	appends := make([]int, len(b.f.Births))
	for i := range appends {
		appends[i] = len(b.f.Births[i].Appends)
	}
	defer func() {
		if r := recover(); r != nil {
			a, is := r.(abortInline)
			if !is {
				panic(r)
			}
			ok, b.why = false, a.why
		}
		if !ok {
			at.Values, at.Succs, at.Kind, at.Control = at.Values[:nVals], nil, kind, control
			b.f.Blocks = b.f.Blocks[:nBlocks]
			b.inlined = inlined
			b.f.Inlined = b.f.Inlined[:callees]
			b.f.Births = b.f.Births[:len(appends)]
			for i, n := range appends {
				b.f.Births[i].Appends = b.f.Births[i].Appends[:n]
			}
			at.bst().fresh = fresh
			fr.cur, fr.stIP = at, -1
		}
	}()
	return build()
}

// body builds callee into the function from the current block: its parameters from args, its this
// thisV and function object fv, its guards deoptimizing into frames under st (meta: one whose this
// and function object no slot of the caller's holds, FrameState.Meta). The current block becomes the
// one the body returns to, and the result is the body's value, merged into register dst's when the
// body returns in more than one place. With instance, the body is a construct's: thisV is the
// instance, and the result. It aborts (abortInline) when the body cannot be built.
func (fr *frame) body(callee *Fn, ip int, st *FrameState, meta bool, thisV, fv *Value, args []*Value, dst uint16, result, instance bool) *Value {
	b := fr.b
	call := fr.cur
	nVals, nBlocks := len(call.Values), len(b.f.Blocks)
	cfr, why := b.newFrame(callee, fr.depth+1)
	if why != "" {
		panic(abortInline{why})
	}
	cfr.outer, cfr.meta, cfr.this, cfr.callee = st, meta, thisV, fv
	// A body's frame is pushed as a call's: only a call's, whose this a pushed frame holds as is (a
	// sloppy callee's only when it is undefined or null, which the push makes the global object).
	op, _, _, _ := fr.fn.Instr(ip)
	t := resolve(thisV)
	cfr.frames = b.opt.Frames && (fr.depth == 0 || fr.frames) && op == bytecode.OpCall && !meta &&
		(callee.Proto.Strict || t.Op == OpConst && (t.AuxV.Kind == value.KindUndefined || t.AuxV.Kind == value.KindNull))
	entry := b.f.NewBlock(BlockPlain, 0)
	entry.Depth = uint8(cfr.depth)
	undef := b.f.NewValue(entry, OpConst, RepTagged, 0)
	undef.AuxV = value.Undefined
	zero := b.f.NewValue(entry, OpConst, RepTagged, 0)
	defs := make([]*Value, cfr.nregs)
	for r := range defs {
		switch {
		case r < int(callee.Proto.NumParams) && r < len(args):
			defs[r] = args[r]
		case r < int(callee.Proto.NumParams):
			defs[r] = undef
		default:
			defs[r] = zero // a fresh window's slot: Number(+0)
		}
	}
	entry.bst().defs, entry.bst().fresh = defs, call.bst().fresh
	AddEdge(call, entry)
	if w := cfr.run(entry); w != "" {
		panic(abortInline{w})
	}
	if len(cfr.rets) == 0 {
		panic(abortInline{"a callee that never returns"})
	}
	b.inlined += callee.Len()
	cont := b.f.NewBlock(BlockPlain, ip+1)
	cont.Depth = uint8(fr.depth)
	for _, r := range cfr.rets {
		AddEdge(r.from, cont)
	}
	inheritFresh(cont)
	res := cfr.rets[0].v
	if instance {
		for _, r := range cfr.rets {
			if !instanceReturn(r.v, thisV) {
				panic(abortInline{"a constructor returning another value"})
			}
		}
		res = thisV
	} else if len(cfr.rets) > 1 && result {
		res = b.f.newValue(cont, OpPhi, RepTagged, ip, nil)
		res.Aux = int64(dst)
		for _, r := range cfr.rets {
			arg := fr.taggedAt(r.from, r.v)
			res.Args = append(res.Args, arg)
			arg.Uses++
		}
		cont.Values = append(cont.Values, res)
	}
	cs := cont.bst()
	cs.defs, cs.sealed, cs.filled, cs.varPred = make([]*Value, fr.nregs), true, true, call
	fr.cur, fr.stIP = cont, -1
	// A nested inline marked its own callee's values already.
	for _, blk := range b.f.Blocks[nBlocks:] {
		for _, v := range blk.Values {
			if blk != cont && v.In == nil {
				v.In = callee
			}
			if fr.depth == 0 && blk != cont {
				v.Call = int32(ip) + 1
			}
		}
	}
	if fr.depth == 0 {
		for _, v := range call.Values[nVals:] {
			v.Call = int32(ip) + 1
		}
	}
	b.f.Inlined = append(b.f.Inlined, callee)
	return res
}

// callOperands is call instruction ip's callee, this and arguments.
func (fr *frame) callOperands(ip int, base, argc uint16) (fv, thisV *Value, args []*Value) {
	fv = fr.tagged(fr.use(base+1, ip))
	thisV = fr.tagged(fr.use(base, ip))
	args = make([]*Value, argc)
	for i := range args {
		args[i] = fr.use(base+2+uint16(i), ip)
	}
	return fv, thisV, args
}

// checkCallee guards that fv is a function running callee's code.
func (fr *frame) checkCallee(ip int, st *FrameState, callee *Fn, fv *Value) *Value {
	chk := fr.val(OpCheckCallee, RepTagged, ip, fv)
	chk.Aux, chk.State = int64(callee.Ref), st
	return chk
}

// provenCallee is fv, which a test before it proved runs callee's code.
func (fr *frame) provenCallee(ip int, callee *Fn, fv *Value) *Value {
	v := fr.val(OpProvenCallee, RepTagged, ip, fv)
	v.Aux = int64(callee.Ref)
	return v
}

// inlineCall builds call instruction ip's callee into the function when feedback names one small
// JS callee, and reports whether it did. The callee's guards deopt through frame states whose Outer
// is the call's; an inlined body has no safe point, so the attempt is abandoned at the first one.
func (fr *frame) inlineCall(ip int, a, base, argc uint16) bool {
	b := fr.b
	if b.fb == nil {
		return false
	}
	callee, ok := b.fb.Callee(fr.fn, ip)
	if !ok {
		return false
	}
	if why := unfit(callee, b.opt); why != "" {
		b.why = why
		return false
	}
	if !fr.fits(callee) {
		return false
	}
	st := fr.state(ip)
	fv, thisV, args := fr.callOperands(ip, base, argc)
	return fr.attempt(func() bool {
		chk := fr.checkCallee(ip, st, callee, fv)
		fr.write(a, fr.body(callee, ip, st, false, thisV, chk, args, a, true, false))
		return true
	})
}

// targetCall builds call instruction ip of the function's own frame when its site called two
// functions, or bound functions of one, and reports whether it did.
func (fr *frame) targetCall(ip int, a, base, argc uint16) bool {
	cf, ok := fr.b.fb.(CallFeedback)
	if !ok || fr.depth > 0 {
		return false
	}
	t, ok := cf.Targets(fr.fn, ip)
	if !ok {
		return false
	}
	if t.Bound {
		return fr.boundCall(ip, a, base, argc, t.A, t.BoundArgs)
	}
	return fr.polyCall(ip, a, base, argc, t.A, t.B)
}

// polyCall builds call instruction ip, whose site called x and y, as a branch on which the callee
// is: each arm that callee's body, a callee that cannot be inlined the generic call (which the other
// arm then is, taking any third callee too; with both inlined a third deoptimizes).
func (fr *frame) polyCall(ip int, a, base, argc uint16, x, y *Fn) bool {
	can := func(c *Fn) bool { return c != nil && inlinable(c, fr.b.opt) }
	if !can(x) {
		x, y = y, x
	}
	if !can(x) {
		return false
	}
	if !can(y) || !fr.fits(x, y) {
		y = nil
	}
	if !fr.fits(x, y) {
		return false
	}
	st := fr.state(ip)
	fv, thisV, args := fr.callOperands(ip, base, argc)
	arms := func(x, y *Fn) bool {
		return fr.attempt(func() bool { return fr.callArms(ip, a, base, argc, st, x, y, fv, thisV, args) })
	}
	// A body may still abort, at its first safe point: then that callee is the generic arm's.
	return arms(x, y) || y != nil && (arms(x, nil) || arms(y, nil))
}

// callArms is polyCall's branch, y nil for the generic call's arm.
func (fr *frame) callArms(ip int, a, base, argc uint16, st *FrameState, x, y *Fn, fv, thisV *Value, args []*Value) bool {
	call := fr.cur
	test := fr.val(OpIsCallee, RepBool, ip, fv)
	test.Aux = int64(x.Ref)
	call.Kind, call.Control = BlockIf, test
	yes, no := fr.arm(call, ip), fr.arm(call, ip)

	fr.cur, fr.stIP = yes, -1
	fr.write(a, fr.body(x, ip, st, false, thisV, fr.provenCallee(ip, x, fv), args, a, true, false))
	endX := fr.cur

	fr.cur, fr.stIP = no, -1
	if y != nil {
		fr.write(a, fr.body(y, ip, st, false, thisV, fr.checkCallee(ip, st, y, fv), args, a, true, false))
	} else {
		fr.generic(ip, bytecode.OpCall, a, base, argc)
	}
	endY := fr.cur

	join := fr.arm(endX, ip+1)
	endY.Kind = BlockPlain
	AddEdge(endY, join)
	inheritFresh(join)
	fr.cur, fr.stIP = join, -1
	polyCalls.Add(1)
	return true
}

// arm is a new block of the current frame reached from from, its registers those from's are.
func (fr *frame) arm(from *Block, pc int) *Block {
	blk := fr.b.f.NewBlock(BlockPlain, pc)
	blk.Depth = uint8(fr.depth)
	bs := blk.bst()
	bs.defs, bs.sealed, bs.filled, bs.fresh = make([]*Value, fr.nregs), true, true, from.bst().fresh
	AddEdge(from, blk)
	return blk
}

// boundCall builds call instruction ip, whose site called bound functions of callee with n bound
// arguments, as the bound function's check and callee's body with the bound this and arguments.
func (fr *frame) boundCall(ip int, a, base, argc uint16, callee *Fn, n int) bool {
	// A sloppy target's this and legacy caller are what [[Call]] of the bound function makes them.
	if callee == nil || !callee.Proto.Strict || !inlinable(callee, fr.b.opt) || !fr.fits(callee) {
		return false
	}
	st := fr.state(ip)
	fv, _, args := fr.callOperands(ip, base, argc)
	return fr.attempt(func() bool {
		target := fr.val(OpCheckBound, RepTagged, ip, fv)
		target.Aux, target.State = int64(uint64(callee.Ref)|uint64(n)<<32), st
		thisV := fr.val(OpBoundThis, RepTagged, ip, fv)
		all := make([]*Value, n, n+len(args))
		for i := range all {
			all[i] = fr.val(OpBoundArg, RepTagged, ip, fv)
			all[i].Aux = int64(i)
		}
		all = append(all, args...)
		fr.write(a, fr.body(callee, ip, st, true, thisV, fr.provenCallee(ip, callee, target), all, a, true, false))
		boundCalls.Add(1)
		return true
	})
}

// accessor is what access ip's feedback says when it found an accessor of the receiver's prototype.
func (fr *frame) accessor(ip int) (at uint32, own int, target *Fn, ok bool) {
	af, ok := fr.b.fb.(AccessorFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return 0, 0, nil, false
	}
	return af.Accessor(fr.fn, ip)
}

// inlineAccessor inlines target, the getter or setter of name const key the prototype of the plain
// object recv holds at entry own, behind the checks of the shape (at) and of the accessor, with args.
// Only into the function's own frame: the backend makes a resume past the access there alone.
func (fr *frame) inlineAccessor(ip int, at uint32, own int, key uint16, setter bool, target *Fn, recv *Value, args []*Value, dst uint16, result bool) bool {
	if fr.depth > 0 || target == nil || recv.Rep != RepTagged || !inlinable(target, fr.b.opt) || !fr.fits(target) {
		return false
	}
	st := fr.state(ip)
	return fr.attempt(func() bool {
		obj := fr.val(OpCheckPlain, RepTagged, ip, recv)
		obj.State = st
		acc := fr.val(OpLoadAccessor, RepTagged, ip, obj)
		acc.Aux, acc.AuxV, acc.State = PropAux(key, own, -1), value.Value{Payload: uint64(at)}, st
		if setter {
			acc.Aux |= PropSetter
		}
		res := fr.body(target, ip, st, true, recv, fr.checkCallee(ip, st, target, acc), args, dst, result, false)
		if result {
			fr.write(dst, res)
		}
		accessorCalls.Add(1)
		return true
	})
}

// getAccessor builds property read ip (a = b.<constant c>) when its feedback found an accessor: the
// getter inlined, else the generic read, a data read's guards would fail there. It reports whether
// it built the instruction.
func (fr *frame) getAccessor(ip int, a, b, c uint16) bool {
	at, own, target, ok := fr.accessor(ip)
	if !ok {
		return false
	}
	if !fr.inlineAccessor(ip, at, own, c, false, target, fr.use(b, ip), nil, a, true) {
		fr.generic(ip, bytecode.OpGetProp, a, b, c)
	}
	return true
}

// setAccessor is getAccessor for property write ip (a.<constant b> = c).
func (fr *frame) setAccessor(ip int, a, b, c uint16) bool {
	at, own, target, ok := fr.accessor(ip)
	if !ok {
		return false
	}
	if !fr.inlineAccessor(ip, at, own, b, true, target, fr.use(a, ip), []*Value{fr.use(c, ip)}, c, false) {
		fr.generic(ip, bytecode.OpSetProp, a, b, c)
	}
	return true
}

// polyCalls, boundCalls and accessorCalls count the two-callee calls, bound calls and accessors
// builds inlined.
var polyCalls, boundCalls, accessorCalls atomic.Uint64

// PolyCallsForTest is how many calls of two callees builds have inlined so far.
func PolyCallsForTest() uint64 { return polyCalls.Load() }

// BoundCallsForTest is how many calls of bound functions builds have inlined so far.
func BoundCallsForTest() uint64 { return boundCalls.Load() }

// AccessorCallsForTest is how many getters and setters builds have inlined so far.
func AccessorCallsForTest() uint64 { return accessorCalls.Load() }
