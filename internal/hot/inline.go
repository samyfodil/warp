//go:build arm64 || amd64

package hot

import (
	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
)

// unitFeedback is the feedback of the function compiled and of the functions it may inline
// (baseline.Tier2Request.Callees), asked by the function a site is in.
type unitFeedback struct {
	byFn    map[*bytecode.FuncProto]tier2.Feedback
	callees map[int]*baseline.Tier2Callee

	sites    map[*bytecode.FuncProto]*baseline.Feedback
	globals  map[int]bool
	builtins map[string]baseline.Tier2Builtin
}

func newUnitFeedback(src *tier2.Fn, req *baseline.Tier2Request) *unitFeedback {
	fnBase := req.Self - req.Fi
	u := &unitFeedback{byFn: map[*bytecode.FuncProto]tier2.Feedback{}, callees: req.Callees,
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
	if v.Op == tier2.OpCheckCallee {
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
		ret, ok := resumeAt(resumes, caller.PC)
		op, a, b, _ := caller.Fn.Instr(caller.PC)
		if c == nil || !ok || op != bytecode.OpCall {
			return d, false
		}
		df := baseline.DeoptFrame{Fn: int(f.Fn.Ref), Slots: c.Slots, Ret: ret, Dst: a, Base: b}
		for _, st := range sts {
			if int(st.frame) == k+1 {
				df.Live = append(df.Live, st.r)
			}
		}
		d.Frames = append(d.Frames, df)
		caller, resumes = f, c.Resumes
	}
	c := e.callees[int(caller.Fn.Ref)] // the innermost function
	at := baselineAt(e.art, caller.Fn.Idx, c.Offsets, caller.PC)
	d.Off = c.Offsets[at]
	for _, entry := range c.Entries {
		if int(entry.PC) == at {
			d.Off = entry.Off
		}
	}
	return d, true
}

// deoptExit emits the end of a stub whose guard is inside an inlined body: the inlined frames'
// live values written past the stack top, where the frames go, then the root frame's, then the
// exit that has Go push them. False when it cannot.
func (e *emitter) deoptExit(s *stub) bool {
	d, ok := e.exit(s.state, s.stores)
	id := e.deoptBase + len(e.exits)
	if !ok || id >= 1<<27 {
		return false
	}
	e.exits = append(e.exits, d)
	offs := make([]uint32, len(d.Frames))
	total := uint32(0)
	for k, f := range d.Frames {
		offs[k] = total + mem.FrameHeaderSize
		total += mem.FrameHeaderSize + uint32(f.Slots)*mem.SlotSize
	}
	// Past the limit nothing is written: Go throws the stack overflow the call would have.
	over := e.h.FrameFits(total)
	for k := range d.Frames {
		// The values in root slots and the tests made again read the running frame's window.
		for _, st := range s.stores {
			switch {
			case int(st.frame) != k+1:
			case st.from >= 0:
				e.h.LoadVec(scratchFP, uint16(st.from))
				e.h.Frame(offs[k])
				e.h.StoreVec(st.r, scratchFP)
				e.h.Current()
			case st.remat != nil:
				e.remat(st.remat, gpScratch, st.rslot)
				e.h.Frame(offs[k])
				e.storeReg(st.r, gpScratch, heldBool)
				e.h.Current()
			}
		}
		e.h.Frame(offs[k])
		for _, st := range s.stores {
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
	if !e.h.Patch(over, e.h.Len()) {
		return false
	}
	e.writeBack(s.stores)
	e.h.DeoptExit(id)
	return true
}
