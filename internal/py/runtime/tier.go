package runtime

import (
	"fmt"
	"sort"
	"strings"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// noNativeTier keeps every runtime's functions on the interpreter, as Options.NoNative does one's:
// the tests of a package set it (ZZ_PYNATIVE=0).
var noNativeTier = false

// SetNoNativeForTest sets noNativeTier for the runtimes made from now on, returning the func that
// restores it.
func SetNoNativeForTest(off bool) (restore func()) {
	old := noNativeTier
	noNativeTier = off
	return func() { noNativeTier = old }
}

// noShapesTier takes hidden classes from every runtime's instances, as Options.NoShapes does one's:
// the tests of a package set it (ZZ_PYSHAPES=0) to run the dictionary layout.
var noShapesTier = false

// SetNoShapesForTest sets noShapesTier for the runtimes made from now on, returning the func that
// restores it.
func SetNoShapesForTest(off bool) (restore func()) {
	old := noShapesTier
	noShapesTier = off
	return func() { noShapesTier = old }
}

// A nativeFn is a function's baseline code (docs/75): its machine code, each instruction's offset in
// it, and the instructions exec enters it at, those with a template whose code is not just a
// handoff's next.
type nativeFn struct {
	code  *load.CompiledFn
	addr  uint64 // code.EntryAddr()
	offs  []int32
	start []bool
	// native marks the instructions with a template (the others' code is their handoff alone);
	// quick the ones whose handoff quickStep may finish.
	native, quick []bool
	// entry is set when the code of the first instruction is a template's: the function keeps its
	// code for call templates (publishNative) when no island is worth entering from the interpreter.
	entry bool
	// callEntry is the offset of the call templates' entry (mem.FnTabAddrOff), which unbinds the
	// registers past the parameters and falls into the first instruction.
	callEntry int32
	// g and b are the globals and builtins dicts its global loads were linked for; 0 for none linked.
	// env is the frames' globals it was linked for: g, or 0 for code compiled at run time in __main__,
	// whose loads read the dict of the names the program never names (globalsExtra).
	g, b, env mem.Ref
	// prog is set when its global loads read the program's globals (Runtime.globals): code of the
	// program's unit linked from a frame with no globals dict.
	prog bool
	// hmap is the handler stack at each instruction when its push and pop run in machine code, which
	// leave no record: exec takes the stack from it at every exit.
	hmap *bytecode.HandlerMap
}

// nativeGlobals is what a function's global loads read in native code: the arena offsets of its
// globals and builtins dicts and of the watched-dict epoch's mirror, or of the program's globals'
// first slot (program); all 0 for no global loads.
type nativeGlobals struct{ dict, builtins, epoch, program uint32 }

// nativeThreshold is the runs and loop back edges that make a function hot, its code linked then
// (nativeOf): code that runs once, most of start-up, stays interpreted.
var nativeThreshold uint32 = 64

// SetNativeThresholdForTest sets nativeThreshold, returning the func that restores it.
func SetNativeThresholdForTest(n uint32) (restore func()) {
	old := nativeThreshold
	nativeThreshold = n
	return func() { nativeThreshold = old }
}

// maxNativeInstrs is the largest function that gets baseline code; a larger one stays interpreted,
// as with HotSpot's HugeMethodLimit. Python's templates take about 1.2 KiB an instruction, so a
// generated function of hundreds of thousands of instructions would map and buffer gigabytes.
const maxNativeInstrs = 1 << 16

// nativeIn is function fi's baseline code (nativeOf) for a frame whose globals are g, whose builtins
// are b (0: the runtime's) and which has a locals mapping or not (named): nil when the code's global
// loads were linked for other dicts, or a frame without a locals mapping.
func (r *Runtime) nativeIn(u *codeUnit, fi int, deaths [][]uint16, g, b mem.Ref, named bool) *nativeFn {
	if r.opts.NoNative {
		return nil
	}
	if b == 0 {
		b = r.builtinsDict
	}
	if named {
		g = 0
	}
	env := g
	if g == 0 && u.base != 0 && !named {
		if x, err := r.globalsExtra(); err == nil {
			g = x
		}
	}
	n := r.nativeOf(u, fi, deaths, env, g, b)
	if n != nil && (n.g != 0 && (n.g != g || n.b != b || n.env != env) || n.prog && (g != 0 || named)) {
		return nil
	}
	return n
}

// nativeOf is function fi's baseline code, counting a run or a loop back edge of it: linked once
// those reach nativeThreshold, nil before, when the runtime runs none (Options.NoNative), the function
// has no temporaries' deaths to keep (deaths) or no instruction to enter its code at. Its global loads
// read globals g and builtins b, none when either is 0, for frames whose globals are env.
func (r *Runtime) nativeOf(u *codeUnit, fi int, deaths [][]uint16, env, g, b mem.Ref) *nativeFn {
	if r.opts.NoNative || deaths == nil {
		return nil
	}
	k := fi - u.base
	if u.natDone == nil {
		n := len(u.art.Funcs)
		u.nats, u.natDone, u.hot = make([]*nativeFn, n), make([]bool, n), make([]uint32, n)
	}
	if !u.natDone[k] {
		if u.hot[k] < nativeThreshold && !r.opts.NativeEager {
			u.hot[k]++
			return nil
		}
		u.natDone[k] = true
		if f := &u.art.Funcs[k]; int(f.Length)/bytecode.InstrSize > maxNativeInstrs {
			if r.opts.CallStats {
				r.noteHandoff("link: too large")
			}
		} else if f.NumRegs > 0 {
			var glob nativeGlobals
			switch {
			case g != 0 && b != 0 && r.epochWord() != 0:
				glob = nativeGlobals{dict: uint32(g), builtins: uint32(b), epoch: uint32(r.epochCell) + mem.CellHeaderSize}
			case g == 0 && u.base == 0 && r.globals != 0:
				glob = nativeGlobals{program: uint32(heap.ElemAddr(uint32(r.globals), 0)), builtins: uint32(r.builtinsDict)}
			}
			n, err := r.linker.link(u.art, k, deaths, r.attrSites(u, fi).addrs(), r.attrNames(u.art, k), glob, u.defConsts())
			if r.opts.CallStats {
				switch {
				case err != nil:
					r.noteHandoff("link refused: " + linkWhy(err))
				case n == nil:
					r.noteHandoff("link: no entry")
				}
			}
			if n != nil {
				n.g, n.b, n.prog = mem.Ref(glob.dict), mem.Ref(glob.builtins), glob.program != 0
				if n.g != 0 {
					n.env = env
				}
				u.nats[k] = n
				r.Stats.Linked++
				r.publishNative(u, fi, n)
			}
		}
	}
	return u.nats[k]
}

// linkWhy is a link error's reason without what names one instruction of one function, so that
// refusals of a kind count together.
func linkWhy(err error) string {
	s := err.Error()
	if i := strings.IndexAny(s, "0123456789"); i >= 0 {
		s = s[:i]
	}
	return s
}

// noteInterpreted counts an activation of function fi of u that runs without baseline code, by why
// (Options.CallStats).
func (r *Runtime) noteInterpreted(u *codeUnit, fi int, deaths [][]uint16, named bool) {
	k := fi - u.base
	why := "linked for other dicts"
	switch {
	case r.opts.NoNative:
		return
	case deaths == nil:
		why = "no deaths"
	case u.natDone == nil || !u.natDone[k]:
		why = "cold"
	case u.nats[k] == nil:
		why = "unlinked"
	case named:
		why = "locals mapping"
	}
	r.noteHandoff("interpreted: " + why)
}

// epochWord is the cell whose first word mirrors the watched-dict epoch (bumpDictEpoch) for native
// code's builtin loads, made at the first link; 0 when it cannot be.
func (r *Runtime) epochWord() mem.Ref {
	if r.epochCell == 0 {
		c, err := r.m.Alloc(value.TagInlineCache, 8)
		if err != nil {
			return 0
		}
		r.m.Pin(c)
		r.m.WriteU32(c, 0, r.dictEpoch)
		r.epochCell = c
	}
	return r.epochCell
}

// bumpDictEpoch moves the watched-dict epoch on, in its arena mirror too.
func (r *Runtime) bumpDictEpoch() {
	r.dictEpoch = max(r.dictEpoch+1, 1)
	if r.epochCell != 0 {
		r.m.WriteU32(r.epochCell, 0, r.dictEpoch)
	}
}

// minIsland is the templates an island of machine code runs, at the least, to be worth a round trip
// from the interpreter; one with a back edge is worth it whatever its length.
var minIsland = 5

// SetMinIslandForTest sets minIsland, returning the func that restores it.
func SetMinIslandForTest(n int) (restore func()) {
	old := minIsland
	minIsland = n
	return func() { minIsland = old }
}

// newNativeFn is the nativeFn of code with offsets offs whose instructions with templates are
// native, words the function's instructions; nil when none is worth entering. The code is entered
// at an instruction that starts an island worth it: minIsland templates with code run in a row, an
// unconditional jump's target counted after it, or a loop's back edge among them.
func newNativeFn(code *load.CompiledFn, offs []int32, native []bool, words []uint64) *nativeFn {
	n := &nativeFn{hmap: bytecode.HandlerStacks(words), code: code, addr: code.EntryAddr(), offs: offs, start: make([]bool, len(native)), native: native, quick: make([]bool, len(native))}
	for pc := range native {
		switch bytecode.WordOp(words[pc]) {
		case bytecode.OpPyCall, bytecode.OpPyGetItem, bytecode.OpPySetItem, bytecode.OpPyContains, bytecode.OpPyIs:
			n.quick[pc] = pc+1 < len(native)
		}
	}
	// run[pc] is the templates with code the island from pc runs, an unconditional forward jump going
	// on at its target; loops[pc] whether it takes a back edge.
	run, loops := make([]int, len(native)+1), make([]bool, len(native)+1)
	some := false
	for pc := len(native) - 1; pc >= 0; pc-- {
		if !native[pc] {
			continue
		}
		w := words[pc]
		op, next := bytecode.WordOp(w), pc+1
		if t := bytecode.WordTarget(w); op == bytecode.OpJump && t > pc && t <= len(native) {
			next = t
		}
		run[pc], loops[pc] = run[next], loops[next]
		if offs[pc+1] > offs[pc] {
			run[pc]++
		}
		if op.HasTarget() && bytecode.WordTarget(w) <= pc {
			loops[pc] = true
		}
		n.start[pc] = run[pc] >= minIsland || loops[pc] && run[pc] > 0
		some = some || n.start[pc]
	}
	// A resume goes on after its yield.
	for pc := range native {
		if native[pc] && bytecode.WordOp(words[pc]) == bytecode.OpPyYield && pc+1 < len(native) && native[pc+1] {
			n.start[pc+1] = true
		}
	}
	n.entry = len(native) > 0 && native[0]
	if !some && !n.entry {
		return nil
	}
	return n
}

// A nativeExit is how exec goes on at the instruction runNative returns.
type nativeExit uint8

const (
	nativeNext     nativeExit = iota // the instruction is the next to run
	nativeStep                       // a handoff: exec steps the instruction
	nativeReturned                   // the instruction is a return the code left to Go
)

// inlineDeaths is whether the code may let a tuple die where its last reference goes (the jitcore's
// PyTupleDie): not while a collection runs, a test keeps freed cells, or something holds objects
// uncounted (eachUncountedRoot), which deaths would find holding it.
func (r *Runtime) inlineDeaths() bool {
	return !r.collecting && !zzFreeQuarantine && r.runErr == nil && len(r.flying) == 0 &&
		len(r.agDue) == 0 && len(r.delDue) == 0
}

// runNative runs n's code in frame, a frame of u's function and the top activation, from instruction
// pc to the exit that hands the activation back to the interpreter, and returns the instruction exec
// continues at: one it steps (a handoff, nativeStep), the one after a call the driver finished
// (docs/75 "Calls in machine code"), or the activation's return (nativeReturned). The code's call templates push frames and enter their callees'
// code, whose exits come here too (HdrCurrent names the frame that exits): a handoff in such a frame
// gives every pushed frame its record (materializeFrames) and runs them in Go (runChain). A loop's
// yield (Go's stop request) is taken here and the code resumed, or, when a thread or a signal asks
// for the GIL, the back edge handed to the interpreter; an interrupt raises ErrInterrupted, as the
// interpreter's back edge does. The caller enters the code only with no collection due (gcDue), which nothing in it
// changes: its back edges are the interpreter's safe points without one.
func (r *Runtime) runNative(n *nativeFn, u *codeUnit, frame mem.Ref, pc int) (int, nativeExit, error) {
	return r.runNativeFrom(n, u, frame, pc, 0)
}

// enterNative enters n's code, the code of u's function fi, at offset off in frame, the activation, and
// returns its exit: enterNative is runNative's entry, which notes the running goroutine (the
// trampoline's NoteGoroutine).
func (r *Runtime) enterNative(n *nativeFn, u *codeUnit, fi int, frame mem.Ref, off int, depth uint32) uint64 {
	arena := r.m.Bytes()
	base := unsafe.Pointer(unsafe.SliceData(arena))
	*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = uint64(uint32(frame)) | uint64(uint32(fi))<<32
	*(*uint64)(unsafe.Add(base, mem.HdrPyDepth)) = uint64(depth) | uint64(r.nativeDepthLimit())<<32
	r.Stats.Entries++
	r.m.SetInlineFree(r.inlineDeaths())
	return load.EnterHooked(n.code, off, (*uint64)(unsafe.Add(base, uintptr(frame)+mem.FrameHeaderSize)), (*byte)(base),
		(*uint64)(unsafe.Add(base, uintptr(u.consts)+mem.CellHeaderSize)), &r.hook)
}

// runNativeFrom is runNative whose first entry, when first is not 0, already exited with first.
func (r *Runtime) runNativeFrom(n *nativeFn, u *codeUnit, frame mem.Ref, pc int, first uint64) (int, nativeExit, error) {
	r.Stats.NativeRuns++
	root := len(r.frames) - 1
	rootMark, pendMark := len(r.roots), len(r.pend)
	cur, fi, depth := frame, r.frames[root].fi, uint32(0)
	off := int(n.offs[pc])
	for {
		code := first
		if first != 0 {
			first = 0
		} else {
			code = r.enterNative(n, u, fi, cur, off, depth)
		}
		if r.hostDone {
			// HostExit made the call of the activation's instruction the exit names: its result is
			// one reference in the out slot, as at a CALL-DONE, or it raised hostErr.
			r.hostDone = false
			at := int(load.HandoffPC(code))
			err := r.hostErr
			if err == nil {
				r.Stats.CallsDone++
				err = r.finishCall(r.frames[root].frame, r.frames[root].fi, at, value.FromPair(r.m.ReadSlot(r.m.OutSlot(0))), true)
			}
			if err != nil {
				r.hostErr = nil
				r.frames[root].pc = at
				return 0, nativeNext, err
			}
			return at + 1, nativeNext, nil
		}
		if w := r.m.ReadUint64(mem.HdrCurrent); mem.Ref(uint32(w)) != cur || int(w>>32) != fi {
			cur, fi = mem.Ref(uint32(w)), int(w>>32)
			u = r.unitOf(fi)
			n = u.nats[fi-u.base]
		}
		depth = uint32(r.m.ReadUint64(mem.HdrPyDepth))
		switch {
		case load.IsYieldExit(code):
			shared.YieldPoint()
			off = n.code.YieldResume(load.YieldExitIndex(code))
			if r.gil.drop.Load() {
				// A thread or a signal asks for the GIL: the interpreter steps the back edge, its
				// switch point.
				h := sort.Search(len(n.offs), func(i int) bool { return int(n.offs[i]) > off }) - 1
				if depth == 0 {
					return h, nativeStep, nil
				}
				r.materializeFrames(frame, cur, fi)
				return r.leaveChain(root, h, nil)
			}
		case load.IsInterruptExit(code):
			if depth == 0 {
				return 0, nativeNext, ErrInterrupted
			}
			r.materializeFrames(frame, cur, fi)
			return r.leaveChain(root, r.frames[len(r.frames)-1].pc, ErrInterrupted)
		case code == 0 || load.IsParkExit(code):
			return 0, nativeNext, fmt.Errorf("py: baseline code entered at instruction %d exited with %#x", pc, code)
		case load.IsCallHandoff(code):
			// A call template's callee returned to code that leaves the rest of the call to Go: its
			// result is one counted reference in the out slot.
			r.Stats.CallsDone++
			at := int(load.HandoffPC(code))
			v := value.FromPair(r.m.ReadSlot(r.m.OutSlot(0)))
			if depth != 0 {
				r.materializeFrames(frame, cur, fi)
			}
			// The frame is at the call while Go finishes it: what runs meanwhile, another thread's
			// collection too, reads the frame's live registers at its pc.
			r.frames[len(r.frames)-1].pc = at
			if err := r.finishCall(cur, fi, at, v, true); err != nil {
				if depth == 0 {
					return 0, nativeNext, err
				}
				return r.leaveChain(root, at, err)
			}
			if depth == 0 {
				return at + 1, nativeNext, nil
			}
			return r.leaveChain(root, at+1, nil)
		case load.IsReturnHandoff(code):
			// A frame Go entered returns: the interpreter's return, which the template leaves
			// whole to Go (only the activation exits so, a frame a call template pushed returning
			// to its caller's code).
			r.Stats.Returned++
			return int(load.HandoffPC(code)), nativeReturned, nil
		case load.IsOwedHandoff(code):
			// The instruction ran; Go lets go of what it owes, and the code goes on after it unless
			// what that ran leaves the interpreter something to do.
			r.Stats.Owed++
			h := int(load.HandoffPC(code))
			x := r.execOf(u, fi)
			if r.opts.CallStats {
				r.noteOwed(x, cur, h)
			}
			// A jump's code goes on at its target.
			next := h + 1
			if w := x.words[h]; bytecode.WordOp(w) == bytecode.OpJump {
				next = bytecode.WordTarget(w)
			}
			if depth != 0 {
				r.materializeFrames(frame, cur, fi)
				r.frames[len(r.frames)-1].pc = h
				r.payOwed(x, cur, h)
				return r.leaveChain(root, next, nil)
			}
			r.frames[root].pc = h
			r.payOwed(x, cur, h)
			r.deathPoint()
			if !n.native[next] || len(r.roots) != rootMark || len(r.pend) != pendMark || len(r.zero) > r.zeroKept ||
				r.zeroDue || r.tracers != 0 || r.gil.drop.Load() || r.gcDue() {
				return next, nativeNext, nil
			}
			off = load.HandoffNext(code)
			if next != h+1 {
				off = int(n.offs[next])
			}
		default:
			h := int(load.HandoffPC(code))
			// An instruction quickStep finishes goes on in machine code: in a frame a call template
			// pushed, where a handoff would give every pushed frame its record and run them in Go, and
			// at the activation when the instruction after it starts an island, where exec would enter
			// the code again after stepping it.
			if n.quick[h] && r.tracers == 0 && (depth != 0 || n.start[h+1]) {
				x := r.execOf(u, fi)
				if depth == 0 {
					r.frames[root].pc = h
				}
				if ran, owed := r.quickStep(x, cur, h); ran {
					if !owed && n.native[h+1] && !r.gcDue() && (depth != 0 || len(r.roots) == rootMark && len(r.pend) == pendMark &&
						len(r.zero) <= r.zeroKept && !r.zeroDue && !r.gil.drop.Load()) {
						off = int(n.offs[h+1])
						r.Stats.Resumed++
						continue
					}
					// Its deaths left to release, which may run code, or no code after it:
					// Go goes on after it, as after a finished call.
					r.Stats.QuickStepped++
					if depth == 0 {
						if owed {
							r.releaseDeaths(x, cur, h)
						}
						return h + 1, nativeNext, nil
					}
					r.materializeFrames(frame, cur, fi)
					r.frames[len(r.frames)-1].pc = h
					if owed {
						r.releaseDeaths(x, cur, h)
					}
					return r.leaveChain(root, h+1, nil)
				}
			}
			r.Stats.Handoffs++
			if r.opts.CallStats {
				r.noteCallHandoff(cur, fi, h, depth)
			}
			if depth == 0 {
				return h, nativeStep, nil
			}
			r.materializeFrames(frame, cur, fi)
			return r.leaveChain(root, h, nil)
		}
	}
}

// HostExit is the trampoline's step of a host function's call the code exits for at the activation
// (load.HostHook), the callee's slot and argument count in HdrScratch0, when nothing is due that the
// interpreter's step sees to first (a tracer, a thread or signal asking for the GIL, an interrupt, a
// collection): the call, its arguments let go of and its result, one reference, in the out slot, as a
// call template's callee leaves them, and the code going on at the call's continuation, which the exit
// code names. A call the code cannot go on past leaves runNative its CALL-DONE (hostDone); a call it
// does not make, the exit.
func (r *Runtime) HostExit(h *load.HostHook) {
	h.Back = 0
	if r.hostDone {
		// GoCall made the call in place.
		return
	}
	base := unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	resume, consts := *(*uint64)(unsafe.Add(base, mem.HdrScratch1)), *(*uint64)(unsafe.Add(base, mem.HdrScratch2))
	base, ok := r.goCall(base, h.Code)
	if !ok {
		return
	}
	h.Resume = resume
	h.Arena = uintptr(base)
	h.Window = uintptr(base) + uintptr(uint32(*(*uint64)(unsafe.Add(base, mem.HdrCurrent)))) + mem.FrameHeaderSize
	h.Consts = uintptr(base) + uintptr(consts)
	h.Back = 1
}

// GoCall is jitcore.GoCallee's: goCall made in place by the code (jitcore's handGoCall). Where the
// code cannot go on past it, the exit is the host call's (mem.HdrHostCall), its hook HostExit.
func (r *Runtime) GoCall(base unsafe.Pointer, code uint64, _ uintptr) (unsafe.Pointer, bool, uintptr) {
	base, ok := r.goCall(base, code)
	if !ok {
		*(*uint8)(unsafe.Add(base, mem.HdrHostCall)) = 1
	}
	return base, ok, 0
}

// goCall is GoCall's and HostExit's: the call of a host function the exit with code at the
// activation names, made in place by the code or at the exit, the arena at base. It reports the
// arena's base after it and whether the code goes on past it: the call made, its arguments let go of
// and its result, one reference, in the out slot, and nothing due that runNative sees to.
// It makes no call where the interpreter's step must see to something first (a tracer, a thread or
// signal asking for the GIL, an interrupt, a collection); one the code cannot go on past leaves
// runNative its CALL-DONE (hostDone), which the exit's hook finds made.
func (r *Runtime) goCall(base unsafe.Pointer, code uint64) (unsafe.Pointer, bool) {
	m := r.m
	// The header and the frame's registers are read in place, from the arena's base before the call
	// and again after (a call may move it).
	cur, dw := *(*uint64)(unsafe.Add(base, mem.HdrCurrent)), *(*uint64)(unsafe.Add(base, mem.HdrPyDepth))
	ops := *(*uint64)(unsafe.Add(base, mem.HdrScratch0))
	if uint32(dw) != 0 || r.tracers != 0 || m.Attention() != 0 && (m.InterruptRequested() || r.switchOrGCDue()) {
		return base, false
	}
	b, c := uintptr(uint16(ops)), uint16(ops>>16)
	at := uintptr(uint32(cur)) + mem.FrameHeaderSize + b*mem.SlotSize
	fn := r.hostFn(base, *(*Value)(unsafe.Add(base, at)))
	if fn == nil {
		return base, false
	}
	r.frames[len(r.frames)-1].pc = int(load.HandoffPC(code))
	pend, h := len(r.pend), r.markHost()
	v, err := fn((*[1 << 16]Value)(unsafe.Add(base, at+mem.SlotSize))[:c:c], nil, nil)
	r.hostReturned(h)
	base = unsafe.Pointer(unsafe.SliceData(m.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = cur
	*(*uint64)(unsafe.Add(base, mem.HdrPyDepth)) = dw
	if err == nil {
		if mayCount(v.Kind) {
			r.incRef(v)
		}
		*(*Value)(unsafe.Add(base, uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))+mem.FrameHeaderSize)) = v
		args := (*[1 << 16]Value)(unsafe.Add(base, at+mem.SlotSize))[:c:c]
		for i, old := range args {
			args[i] = Value{}
			if mayCount(old.Kind) {
				r.decRef(old)
			}
		}
	}
	if len(r.roots) != h.roots {
		r.dropRoots(h.roots)
	}
	if err != nil || len(r.pend) != pend || len(r.zero) > r.zeroKept || r.zeroDue || m.Attention()>>32 != 0 && r.switchOrGCDue() {
		r.hostDone, r.hostErr = true, err
		return base, false
	}
	m.SetInlineFree(r.inlineDeaths())
	return base, true
}

// noteOwed counts an owed exit at instruction h of frame by its op, the kind of the old value its
// write replaced, and the kinds of its deaths' values.
func (r *Runtime) noteOwed(x *fnExec, frame mem.Ref, h int) {
	old := Value{Kind: r.m.ReadUint64(mem.HdrPyOwed), Payload: r.m.ReadUint64(mem.HdrPyOwed + 8)}
	key := fmt.Sprintf("%s old %s", bytecode.WordOp(x.words[h]), r.typeName(old))
	if old.Kind == model.KIter {
		key += fmt.Sprintf("/%d", r.variant(mem.Ref(old.Payload)))
		if r.variant(mem.Ref(old.Payload)) == model.RecTool {
			key += fmt.Sprintf("/%d", r.toolKind(mem.Ref(old.Payload)))
		}
	}
	for _, d := range x.deaths[h] {
		key += fmt.Sprintf(" r%d:%#x", d, r.get(frame, int(d)).Kind)
	}
	if r.Stats.OwedExits == nil {
		r.Stats.OwedExits = map[string]int{}
	}
	r.Stats.OwedExits[key]++
}

// payOwed lets go of what an owed exit at instruction h of frame leaves Go: the old value its write
// replaced (mem.HdrPyOwed), then its deaths, as the interpreter's slot write and loop do.
func (r *Runtime) payOwed(x *fnExec, frame mem.Ref, h int) {
	if k := r.m.ReadUint64(mem.HdrPyOwed); k != 0 {
		old := Value{Kind: k, Payload: r.m.ReadUint64(mem.HdrPyOwed + 8)}
		r.m.WriteUint64(mem.HdrPyOwed, 0)
		r.m.WriteUint64(mem.HdrPyOwed+8, 0)
		if mayCount(old.Kind) {
			r.decRef(old)
		}
	}
	r.releaseDeaths(x, frame, h)
}

// switchOrGCDue is whether a thread or a signal asks for the GIL or a collection is due, which the
// attention word's bits (mem.AttnSwitch, AttnGC, AttnYoung) say first.
func (r *Runtime) switchOrGCDue() bool { return r.gil.drop.Load() || r.gcDue() }

// leaveChain is runChain for runNative: root's exec continues after its call, not stepping it.
func (r *Runtime) leaveChain(root, pc int, pending error) (int, nativeExit, error) {
	next, err := r.runChain(root, pc, pending)
	return next, nativeNext, err
}

// handlersAt is hs set to the handlers installed at instruction pc of n's function.
func (n *nativeFn) handlersAt(hs []handler, pc int) []handler {
	hs = hs[:0]
	var sites [8]bytecode.HandlerSite
	for _, s := range n.hmap.Stack(sites[:0], pc) {
		hs = append(hs, handler{s.PC, s.Reg})
	}
	return hs
}

// handlersOf is the handlers installed at instruction pc of function fi, whose code runs a frame's
// try blocks without keeping them (nativeFn.hmap), appended to hs; none for a function without.
func (r *Runtime) handlersOf(fi int, hs []handler, pc int) []handler {
	u := r.unitOf(fi)
	if u.nats == nil {
		return hs
	}
	if n := u.nats[fi-u.base]; n != nil && n.hmap != nil {
		return n.handlersAt(hs, pc)
	}
	return hs
}
