//go:build arm64 || amd64

package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// tier2Link is what inlining a function reads of its baseline link besides its installed code: its
// call resumes, the entries to its instructions that read forwarded registers, and those of them
// with none (baseline.Linked).
type tier2Link struct {
	resumes, entries []baseline.PCRange
	forwards         []int32
}

// linked keeps l, flat function idx's baseline link, for compiles that may inline it.
func (t *tier2State) linked(idx int, l *baseline.Linked) {
	k := &tier2Link{resumes: slices.Clone(l.CallResumes), entries: slices.Clone(l.FwdEntries)}
	for _, f := range l.FwdIns {
		if !slices.ContainsFunc(l.FwdEntries, func(e baseline.PCRange) bool { return e.PC == f.PC }) {
			k.forwards = append(k.forwards, f.PC)
		}
	}
	t.links[idx] = k
}

// siteTargets is the flat ids of the functions fb's call sites called and its property accesses
// found as accessors.
func siteTargets(fb *baseline.Feedback) []int {
	var out []int
	for i := range fb.Sites {
		s := &fb.Sites[i]
		for _, t := range s.Targets() {
			out = append(out, t.Fn)
		}
		if s.Accessor != 0 {
			out = append(out, int(s.Accessor)-1)
		}
		if id, ok := s.Constructed(); ok {
			out = append(out, id)
		}
	}
	return out
}

// tier2Callees is the functions a compile of flat function root, whose sites recorded fb, may
// inline: those its call sites called, one or two, and its accessors, and theirs to the inlining
// depth, of its module, that a call needs no more than a frame for. The compile decides which of
// them it builds in (tier2.inlinable).
func (vm *VM) tier2Callees(root int, fb *baseline.Feedback) map[int]*baseline.Tier2Callee {
	t := vm.t2
	m := vm.modules[vm.fnMid[root]]
	// A function entry hook sees every activation, and an inlined body has none.
	if fb == nil || FuncEntryHook != nil || vm.realmIDOf(m) == realmNoDirect {
		return nil
	}
	opt := tier2.DefaultOptions()
	out := map[int]*baseline.Tier2Callee{}
	level := []*baseline.Feedback{fb}
	for depth := 1; depth <= opt.MaxInlineDepth; depth++ {
		var next []*baseline.Feedback
		for _, fb := range level {
			for _, c := range siteTargets(fb) {
				if _, seen := out[c]; seen || c >= len(vm.fnMid) || vm.fnMid[c] != vm.fnMid[root] {
					continue
				}
				f, l := vm.nativeFn(c), t.links[c]
				if f == nil || l == nil || f.NeedsNewTarget {
					continue
				}
				p := &m.art.Funcs[c-int(m.fnBase)]
				if p.IsGenerator || p.IsAsync || p.UsesArguments || p.HasRest ||
					int(p.Length)/bytecode.InstrSize > opt.MaxInlineInstrs {
					continue
				}
				info := &baseline.Tier2Callee{Offsets: f.Offsets, Resumes: l.resumes, Forwards: l.forwards, Entries: l.entries,
					Slots: int(f.Code.FrameSlots()), Sites: f.Sites, CallSites: f.CallSites}
				if cell, ok := t.cells[c]; ok {
					info.Feedback = vm.tier2Feedback(root, p, m, cell)
					next = append(next, info.Feedback)
				}
				out[c] = info
			}
		}
		level = next
	}
	return out
}

// tier2BindFault, set by a test, fails a deopt's this binding as an allocation failure would.
var tier2BindFault func(*VM) error

// tier2Deopt pushes the frames of deoptimization id of the tier-2 code of flat function idx, running
// in frame: the bodies inlined where a guard failed, whose live registers the code wrote where the
// frames go (baseline.Deopt), with the call records, this, functions and dead registers a call would
// have left. It returns the innermost frame, its function and the code offset it goes on at; past
// the stack limit, the error the call would have thrown, at the function's call instruction pc.
func (vm *VM) tier2Deopt(frame mem.Ref, idx, id int) (mem.Ref, int, int, int, error) {
	t := vm.t2
	d := &t.exits[idx][id]
	if d.Poll {
		// Go preempting, not the code leaving the body: the ticks that move the activations back,
		// the function's and that of the callee whose loop goes on in baseline code, are none to
		// judge a body by (tier2Tick).
		t.returns[idx]--
		t.returns[d.Frames[len(d.Frames)-1].Fn]--
	} else if len(d.Frames) > 0 {
		t.stats.FrameExits++
	}
	total := 0
	for _, f := range d.Frames {
		total += mem.FrameHeaderSize + f.Slots*mem.SlotSize
	}
	if vm.mem.ReadUint64(mem.HdrStackSP)+uint64(total) > vm.mem.ReadUint64(mem.HdrStackLimit) {
		t.stats.Overflows++
		return frame, idx, 0, int(d.PC), vm.throwStackOverflow(mem.ErrStackOverflow)
	}
	caller, callerFn := frame, idx
	top, current := vm.mem.ReadUint64(mem.HdrStackSP), vm.mem.ReadUint64(mem.HdrCurrent)
	// The frames pushed go again: the error unwinds from the state the deopt began with.
	undo := func(err error) (mem.Ref, int, int, int, error) {
		vm.mem.WriteUint64(mem.HdrStackSP, top)
		vm.mem.WriteUint64(mem.HdrCurrent, current)
		return frame, idx, 0, int(d.PC), err
	}
	type sloppy struct {
		frame mem.Ref
		regs  uint16
		this  value.Value
		fn    value.Value
	}
	var binds []sloppy
	frames := append(make([]mem.Ref, 0, 1+len(d.Frames)), frame)
	for _, df := range d.Frames {
		ref, err := vm.mem.PushFrameNoZero(uint32(df.Slots))
		if err != nil {
			return undo(vm.throwStackOverflow(err))
		}
		win := vm.mem.WindowSlots(ref, df.Slots)
		live := df.Live
		for r := range df.Slots {
			if len(live) > 0 && int(live[0]) == r {
				live = live[1:]
				continue
			}
			clear(win[r*mem.SlotSize : (r+1)*mem.SlotSize])
		}
		frames = append(frames, ref)
	}
	// With every frame's slots whole: the objects the code never made, which a frame's this or
	// funcObj may be.
	if err := vm.materialize(d, idx, frames); err != nil {
		return undo(err)
	}
	for k, df := range d.Frames {
		f, ref := vm.nat.Fns[df.Fn], frames[k+1]
		from, at := caller, mem.Ref(df.Base)
		if df.Meta {
			from, at = ref, mem.Ref(f.NumRegs)+1
		}
		this := value.FromPair(vm.mem.ReadSlot(from + regBase + at*mem.SlotSize))
		fnv := value.FromPair(vm.mem.ReadSlot(from + regBase + (at+1)*mem.SlotSize))
		vm.writeNativeCallRecord(ref, f.NumRegs, caller, callerFn, int(df.Ret), df.Dst)
		vm.writeNativeThis(ref, f.NumRegs, this.Payload, uint64(this.Kind))
		vm.writeNativeFuncObj(ref, f.NumRegs, fnv.Payload, uint64(fnv.Kind))
		if !f.Strict && !this.IsObjectLike() {
			binds = append(binds, sloppy{ref, f.NumRegs, this, fnv})
		}
		caller, callerFn = ref, df.Fn
	}
	// Binding a sloppy this may allocate: after every frame is whole.
	vm.mem.WriteUint64(mem.HdrCurrent, uint64(uint32(caller))|uint64(uint32(callerFn))<<32)
	for _, b := range binds {
		this, err := vm.bindThisArg(false, b.this, b.fn)
		if tier2BindFault != nil {
			err = tier2BindFault(vm)
		}
		if err != nil {
			return undo(err)
		}
		vm.writeNativeThis(b.frame, b.regs, this.Payload, uint64(this.Kind))
	}
	// The stubs count their deopts in Go's way out too: a loop with no counting check of its own
	// would leave the call that keeps failing inlined.
	vm.tier2Deopts()
	return caller, callerFn, int(d.Off), int(d.PC), nil
}
