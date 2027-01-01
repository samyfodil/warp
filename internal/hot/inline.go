//go:build arm64 || amd64

package hot

import (
	"slices"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// unitFeedback is the feedback of the function compiled and of the functions it may inline
// (baseline.Tier2Request.Callees), asked by the function a site is in.
type unitFeedback struct {
	byFn    map[*bytecode.FuncProto]tier2.Feedback
	callees map[int]*baseline.Tier2Callee
	art     *bytecode.Artifact
	fnBase  int

	sites    map[*bytecode.FuncProto]*baseline.Feedback
	globals  map[int]bool
	builtins map[string]baseline.Tier2Builtin
}

func newUnitFeedback(src *tier2.Fn, req *baseline.Tier2Request) *unitFeedback {
	fnBase := req.Self - req.Fi
	u := &unitFeedback{byFn: map[*bytecode.FuncProto]tier2.Feedback{}, callees: req.Callees, art: req.Art, fnBase: fnBase,
		sites: map[*bytecode.FuncProto]*baseline.Feedback{}, globals: req.Globals, builtins: req.Builtins}
	for id, c := range req.Callees {
		fi := id - fnBase
		if fi < 0 || fi >= len(req.Art.Funcs) {
			continue
		}
		fn := &tier2.Fn{Art: req.Art, Idx: fi, Ref: uint32(id), Proto: &req.Art.Funcs[fi]}
		u.byFn[fn.Proto] = withProps(siteFeedback(fn, fnBase, c.Feedback), fn, c.Feedback)
		u.sites[fn.Proto] = c.Feedback
	}
	u.byFn[src.Proto] = withProps(siteFeedback(src, fnBase, req.Feedback), src, req.Feedback)
	u.sites[src.Proto] = req.Feedback
	return u
}

func (u *unitFeedback) Operands(fn *tier2.Fn, ip int) (tier2.KindSet, tier2.KindSet) {
	if f := u.byFn[fn.Proto]; f != nil {
		return f.Operands(fn, ip)
	}
	return 0, 0
}

// Callee is the site's one callee when the compile may inline it.
func (u *unitFeedback) Callee(fn *tier2.Fn, ip int) (*tier2.Fn, bool) {
	f := u.byFn[fn.Proto]
	if f == nil {
		return nil, false
	}
	callee, ok := f.Callee(fn, ip)
	if !ok {
		return nil, false
	}
	info := u.callees[int(callee.Ref)]
	if info == nil {
		return nil, false
	}
	c := *callee
	c.Forwards = info.Forwards
	return &c, true
}

// target is flat function id as the compile may inline it, nil when it may not.
func (u *unitFeedback) target(id int) *tier2.Fn {
	info, fi := u.callees[id], id-u.fnBase
	if info == nil || fi < 0 || fi >= len(u.art.Funcs) {
		return nil
	}
	return &tier2.Fn{Art: u.art, Idx: fi, Ref: uint32(id), Proto: &u.art.Funcs[fi], Forwards: info.Forwards}
}

func (u *unitFeedback) site(fn *tier2.Fn, ip int) *baseline.SiteFeedback {
	return u.sites[fn.Proto].Site(int32(ip))
}

// Targets is the site's two callees, or the one whose bound functions it called.
func (u *unitFeedback) Targets(fn *tier2.Fn, ip int) (tier2.CallTargets, bool) {
	s := u.site(fn, ip)
	if s == nil {
		return tier2.CallTargets{}, false
	}
	switch t := s.Targets(); {
	case len(t) == 1 && t[0].Bound:
		return tier2.CallTargets{A: u.target(t[0].Fn), Bound: true, BoundArgs: t[0].BoundArgs}, true
	case len(t) == 2 && !t[0].Bound && !t[1].Bound:
		return tier2.CallTargets{A: u.target(t[0].Fn), B: u.target(t[1].Fn)}, true
	}
	return tier2.CallTargets{}, false
}

// Constructor is the one function a construct site constructed, when the compile may inline it.
func (u *unitFeedback) Constructor(fn *tier2.Fn, ip int) (*tier2.Fn, bool) {
	s := u.site(fn, ip)
	if s == nil || s.Op != bytecode.OpConstruct {
		return nil, false
	}
	id, ok := s.Constructed()
	if !ok {
		return nil, false
	}
	c := u.target(id)
	return c, c != nil
}

// Accessor is the getter or setter of a site whose one way found an accessor of the prototype.
func (u *unitFeedback) Accessor(fn *tier2.Fn, ip int) (uint32, int, *tier2.Fn, bool) {
	s := u.site(fn, ip)
	if s == nil || s.Accessor == 0 || s.Op == bytecode.OpGetProp && s.Recv != baseline.RecvPlain {
		return 0, 0, nil, false
	}
	w, ok := oneWay(s)
	if !ok {
		return 0, 0, nil, false
	}
	at := s.At + uint32(value.ICWayShapeOff+w*value.ICWaySize)
	own := int(s.IC[(value.ICWayHandlerOff+w*value.ICWaySize)/4] & value.ICHandlerIndex)
	return at, own, u.target(int(s.Accessor) - 1), true
}

func (u *unitFeedback) props(fn *tier2.Fn) (tier2.PropFeedback, bool) {
	p, ok := u.byFn[fn.Proto].(tier2.PropFeedback)
	return p, ok
}

func (u *unitFeedback) Prop(fn *tier2.Fn, ip int) (int, int, bool) {
	if p, ok := u.props(fn); ok {
		return p.Prop(fn, ip)
	}
	return 0, 0, false
}

func (u *unitFeedback) Proto(fn *tier2.Fn, ip int) (uint32, int, bool) {
	if p, ok := u.props(fn); ok {
		return p.Proto(fn, ip)
	}
	return 0, 0, false
}

func (u *unitFeedback) Shaped(fn *tier2.Fn, ip int) (uint32, uint32, int, bool) {
	if p, ok := u.props(fn); ok {
		return p.Shaped(fn, ip)
	}
	return 0, 0, 0, false
}

func (u *unitFeedback) ShapeOwn(fn *tier2.Fn, ip int, shape uint32, write bool) (int, bool) {
	if p, ok := u.props(fn); ok {
		return p.ShapeOwn(fn, ip, shape, write)
	}
	return 0, false
}

// checkedCallee is the CheckCallee v is past its copies, nil for none.
func checkedCallee(v *tier2.Value) *tier2.Value {
	for v.Op == tier2.OpCopy {
		v = v.Args[0]
	}
	if v.Op == tier2.OpCheckCallee || v.Op == tier2.OpProvenCallee {
		return v
	}
	return nil
}

// frameChain is the states of the inlined frames of s, outermost first.
func frameChain(s *tier2.FrameState) []*tier2.FrameState {
	var chain []*tier2.FrameState
	for ; s.Outer != nil; s = s.Outer {
		chain = append(chain, s)
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// resumeAt is the code offset where resumes has the code go on after the call at instruction pc.
func resumeAt(resumes []baseline.PCRange, pc int) (int32, bool) {
	for i := len(resumes) - 1; i >= 0; i-- {
		if int(resumes[i].PC) == pc {
			return resumes[i].Off, true
		}
	}
	return 0, false
}

// exit is the frames Go pushes for a guard whose state is s, inside an inlined body, the stores
// sts holding what the code writes of them; false when the frames cannot be described.
func (e *emitter) exit(s *tier2.FrameState, sts []store) (baseline.Deopt, bool) {
	d := baseline.Deopt{PC: int32(s.Root().PC)}
	chain := frameChain(s)
	caller, resumes := s.Root(), e.resumes
	for k, f := range chain {
		c := e.callees[int(f.Fn.Ref)]
		op, a, b, _ := caller.Fn.Instr(caller.PC)
		if c == nil {
			return d, false
		}
		df := baseline.DeoptFrame{Fn: int(f.Fn.Ref), Slots: c.Slots, Dst: a, Base: b, Meta: f.Meta}
		switch {
		case op == bytecode.OpCall || op == bytecode.OpConstruct:
			ret, ok := resumeAt(resumes, caller.PC)
			if !ok {
				return d, false
			}
			df.Ret = ret
		case k == 0 && (op == bytecode.OpGetProp || op == bytecode.OpSetProp):
			// An accessor's frame: its resume is deoptExit's.
		default:
			return d, false
		}
		for _, st := range sts {
			if int(st.frame) == k+1 {
				df.Live = append(df.Live, st.r)
			}
		}
		d.Frames = append(d.Frames, df)
		caller, resumes = f, c.Resumes
	}
	c := e.callees[int(caller.Fn.Ref)] // the innermost function
	d.Off = e.entryAt(caller.Fn, c, caller.PC)
	return d, true
}

// entryAt is the offset in the baseline code of fn, whose record is c, where an activation goes on at
// instruction pc.
func (e *emitter) entryAt(fn *tier2.Fn, c *baseline.Tier2Callee, pc int) int32 {
	at := baselineAt(e.art, fn.Idx, c.Offsets, pc)
	for _, entry := range c.Entries {
		if int(entry.PC) == at {
			return entry.Off
		}
	}
	return c.Offsets[at]
}

// frameOffsets is where the windows of d's frames go, bytes past the stack top, and the bytes the
// frames take.
func frameOffsets(d baseline.Deopt) (offs []uint32, total uint32) {
	offs = make([]uint32, len(d.Frames))
	for k, f := range d.Frames {
		offs[k] = total + mem.FrameHeaderSize
		total += mem.FrameHeaderSize + uint32(f.Slots)*mem.SlotSize
	}
	return offs, total
}

// storeFrame writes the stores of inlined frame k+1 into its window, off bytes past the stack top.
func (e *emitter) storeFrame(k int, off uint32, sts []store) {
	// The values in root slots and the tests made again read the running frame's window.
	for _, st := range sts {
		switch {
		case int(st.frame) != k+1:
		case st.from >= 0:
			e.h.LoadVec(scratchFP, uint16(st.from))
			e.h.Frame(off)
			e.h.StoreVec(st.r, scratchFP)
			e.h.Current()
		case st.remat != nil:
			e.remat(st.remat, gpScratch, st.rslot)
			e.h.Frame(off)
			e.storeReg(st.r, gpScratch, heldBool)
			e.h.Current()
		}
	}
	e.h.Frame(off)
	for _, st := range sts {
		switch {
		case int(st.frame) != k+1 || st.from >= 0 || st.remat != nil:
		case st.pool >= 0:
			e.h.CopyConst(st.r, uint16(st.pool))
		case st.reg >= 0:
			e.storeReg(st.r, st.reg, st.held)
		default:
			e.h.StoreTagged(st.r, uint64(st.k.Kind), st.k.Payload)
		}
	}
	e.h.Current()
}

// A kept is a value a register holds across a template run on pushed frames, which only slot r of
// inlined frame k holds there: loaded from it after.
type kept struct {
	v    *tier2.Value
	reg  int
	k    int
	slot uint16
}

// keep is the values in registers that the code after v, an OpGeneric of block b, reads and no slot
// of the function's own frame holds, with the frame slot of chain that holds each; ok is false when
// one has none.
func (e *emitter) keep(b *tier2.Block, v *tier2.Value, chain []*tier2.FrameState) (out []kept, ok bool) {
	later := newBitset(e.nv)
	copy(later, e.liveOut[e.pos[b.ID]])
	use := func(a *tier2.Value) { later.add(int(a.ID)) }
	for _, x := range b.Values[slices.Index(b.Values, v)+1:] {
		uses(x, use)
	}
	blockUses(b, use)
	// A register the instruction writes no longer holds what it held before.
	last := len(chain) - 1
	written := make([]bool, len(chain[last].Regs))
	fn := chain[last].Fn
	op, ra, rb, rc := fn.Instr(int(v.Aux))
	if !liveness.Effects(fn.Art, fn.Proto, int(v.Aux), op, ra, rb, rc, func(uint16) {}, func(r uint16) {
		if int(r) < len(written) {
			written[r] = true
		}
	}) {
		return nil, false
	}
	at := func(u *tier2.Value) (int, uint16, bool) {
		for k, f := range chain {
			for r, x := range f.Regs {
				if x != nil && content(x) == u && !(k == last && written[r]) {
					return k, uint16(r), true
				}
			}
		}
		return 0, 0, false
	}
	for _, held := range [2][]*tier2.Value{e.gpv[:], e.fpv[:]} {
		for reg, u := range held {
			if u == nil || !later.has(int(u.ID)) || u.Op == tier2.OpConst || u.Op == tier2.OpUpvalBox ||
				e.slotOf(u) >= 0 || e.rematSlot(e.mem, u) >= 0 {
				continue
			}
			k, slot, found := at(u)
			if !found {
				switch u.Op { // a check of a value a frame holds, made again from it (remat)
				case tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool, tier2.OpCheckPlain, tier2.OpTruthy,
					tier2.OpKindIs, tier2.OpIsNullish:
					k, slot, found = at(content(u.Args[0]))
				}
			}
			if !found {
				return nil, false
			}
			out = append(out, kept{u, reg, k, slot})
		}
	}
	return out, true
}

// framed emits v, an OpGeneric of an inlined body, as its instruction's baseline template run on the
// frames of the bodies it is in: they are pushed as calls push them, the innermost made the running
// activation, and popped after. The running function stays the compiled one, which the template's
// calls resume in; what Go sees in the template goes on in the callee's own code (InlineFrame).
func (e *emitter) framed(b *tier2.Block, v *tier2.Value) {
	s := v.State
	sts := e.stores(s)
	d, ok := e.exit(s, sts)
	if !ok {
		e.fail("frames that cannot be pushed")
		return
	}
	offs, total := frameOffsets(d)
	chain := frameChain(s)
	last := len(chain) - 1
	e.stubs = append(e.stubs, stub{sites: []int{e.h.FrameFits(total)}, stores: sts, pc: s.PC, origin: -1, state: s})
	// The live slots first, from the registers and the function's own slots; then its own write-back,
	// which may overwrite those.
	for k, df := range d.Frames {
		e.storeFrame(k, offs[k], sts)
		written := make([]bool, df.Slots)
		for _, r := range df.Live {
			written[r] = true
		}
		nr := int(chain[k].Fn.Proto.NumRegs)
		for r := nr; r < nr+3; r++ {
			written[r] = true // the record, this and the function
		}
		e.h.Frame(offs[k])
		for r, w := range written {
			if !w {
				e.h.StoreTagged(uint16(r), 0, 0)
			}
		}
		e.h.Current()
	}
	e.writeBack(sts)
	for r, x := range s.Root().Regs {
		if x != nil {
			e.mem[r] = content(x)
		}
	}
	later, ok := e.keep(b, v, chain)
	if !ok {
		e.fail("a value live past a safe point that no slot holds")
		return
	}
	for k, df := range d.Frames {
		f := chain[k]
		nr := f.Fn.Proto.NumRegs
		for i := range uint16(2) { // this and the function, from the caller's slots of the call
			if k > 0 {
				e.h.Frame(offs[k-1])
			}
			e.h.LoadVec(scratchFP, df.Base+i)
			e.h.Frame(offs[k])
			e.h.StoreVec(nr+1+i, scratchFP)
			e.h.Current()
		}
		e.h.Frame(offs[k])
		if this := content(f.This); !f.Fn.Proto.Strict && this.Op == tier2.OpConst {
			e.h.StoreGlobalThis(nr + 1)
		}
		if k == 0 {
			e.h.Record(nr, uint32(df.Ret), df.Dst)
		} else {
			e.h.RecordOf(nr, offs[k-1], chain[k-1].Fn.Ref, uint32(df.Ret), df.Dst)
		}
		e.h.Header(uint32(df.Slots))
		e.h.Current()
	}
	framedTemplates.Add(1)
	e.h.Enter(offs[last], total)
	e.forget()

	fn, pc := chain[last].Fn, int(v.Aux)
	info := e.callees[int(fn.Ref)]
	op, _, _, _ := fn.Instr(pc)
	at := e.h.Len()
	e.k.SetSites(info.Sites)
	e.k.SetCallSites(info.CallSites)
	t, ok := e.k.InstrTemplate(e.art, fn.Idx, int(fn.Ref), pc, e.base+at, nil)
	e.k.SetSites(e.sites)
	e.k.SetCallSites(e.callSites)
	if !ok {
		e.fail("an inlined body's instruction with no template")
		return
	}
	e.h.Append(t.Code)
	after := e.h.Len()
	for _, x := range t.Exits {
		e.h.PatchHandoff(at+x, uint32(pc), int32(e.base+after), op == bytecode.OpCall)
	}
	for _, ed := range t.Edges {
		switch ed.Kind {
		case edgeToNext:
			e.h.PatchTemplateEdge(at+ed.Off, after)
		case edgeSite:
			e.h.PatchSite(at+ed.Off, uint32(e.base+at+t.Resume))
		default:
			e.fail("an inlined body's instruction that leaves it")
			return
		}
	}
	// What stands for the template where Go sees a record resuming in it: a call's resume.
	resume := info.Offsets[pc]
	if r, ok := resumeAt(info.Resumes, pc); ok && op == bytecode.OpCall {
		resume = r
	}
	e.frames = append(e.frames, baseline.InlineFrame{Lo: int32(e.base + at), Hi: int32(e.base + after), Fn: int32(fn.Ref),
		Redo: d.Off, Next: e.entryAt(fn, info, pc+1), Resume: resume, PC: d.PC})
	e.h.Leave(total, offs[0], chain[0].Fn.Proto.NumRegs)

	for _, x := range later {
		e.h.Frame(offs[x.k])
		if x.v.Op == tier2.OpCheckI32 || x.v.Op == tier2.OpCheckF64 || x.v.Op == tier2.OpCheckBool ||
			x.v.Op == tier2.OpCheckPlain || x.v.Op == tier2.OpTruthy || x.v.Op == tier2.OpKindIs || x.v.Op == tier2.OpIsNullish {
			e.remat(x.v, x.reg, x.slot)
		} else {
			e.loadSlot(held(x.v), x.reg, x.slot)
		}
		e.h.Current()
		e.set(x.v, x.reg)
	}
	for _, x := range b.Values {
		if x.Op != tier2.OpReload || x.Args[0] != v || x.Uses == 0 {
			continue
		}
		r := e.def(x)
		e.h.Frame(offs[last])
		e.h.LoadVec(r, uint16(x.Aux))
		e.h.Current()
	}
}

// deoptExit emits the end of a stub whose guard is inside an inlined body or whose state holds a
// virtual object: the objects' values spilled, the inlined frames' live values written past the
// stack top, where the frames go, then the root frame's, then the exit that has Go make the objects
// and push the frames. False when it cannot.
func (e *emitter) deoptExit(s *stub) bool {
	inlined := s.state.Outer != nil
	d, ok := baseline.Deopt{PC: int32(s.state.PC)}, true
	if inlined {
		d, ok = e.exit(s.state, s.stores)
	}
	id := e.deoptBase + len(e.exits)
	if !ok || id >= 1<<27 {
		return false
	}
	d.Poll = s.poll
	if objs, vals := e.virtuals(s.state); len(objs) > 0 {
		d.Objects, d.Spill = objs, 1+len(vals)
	}
	e.exits = append(e.exits, d)
	// Before anything overwrites a slot a value is in.
	e.writeSpills(s.stores)
	if inlined {
		offs, total := frameOffsets(d)
		// Past the limit nothing is written: Go throws the stack overflow the call would have.
		over := e.h.FrameFits(total)
		for k := range d.Frames {
			e.storeFrame(k, offs[k], s.stores)
		}
		if !e.h.Patch(over, e.h.Len()) {
			return false
		}
	}
	e.writeBack(s.stores)
	e.h.DeoptExit(id)
	root := s.state.Root()
	if !inlined {
		// Where the function goes on once Go made the objects.
		at := e.h.Len()
		e.exits[len(e.exits)-1].Off = int32(e.base + at)
		e.pcs = append(e.pcs, uint64(e.base+at)<<32|uint64(uint32(root.PC)))
		return e.toBaseline(root.PC)
	}
	op, a, _, _ := root.Fn.Instr(root.PC)
	if op != bytecode.OpGetProp && op != bytecode.OpSetProp {
		return true
	}
	// Where an accessor's frame returns to: a read takes the value from the out slot, then the
	// baseline code goes on past the access.
	at := e.h.Len()
	if op == bytecode.OpGetProp {
		e.h.Frame(mem.FrameHeaderSize) // the window at the out slot
		e.h.LoadVec(scratchFP, 0)
		e.h.Current()
		e.h.StoreVec(a, scratchFP)
	}
	d.Frames[0].Ret = int32(e.base + at) // d's frames are e.exits'
	e.pcs = append(e.pcs, uint64(e.base+at)<<32|uint64(uint32(root.PC)))
	return e.toBaseline(root.PC + 1)
}
