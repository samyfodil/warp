package runtime

import (
	"fmt"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// callCf is flat function idx's baseline code for a call to it; false when the function has none
// (baselineOwns) or, under WithJIT, is not hot yet. Without WithJIT the first call into a unit links
// the whole unit.
func (vm *VM) callCf(idx int) (*load.CompiledFn, bool) {
	if f := vm.nativeFn(idx); f != nil {
		return f.Code, true
	}
	if !baselineOn {
		return nil, false
	}
	if vm.jit {
		if !vm.jitTick(idx) {
			return nil, false
		}
		vm.baselineLink(idx)
	} else {
		vm.aotLinkUnit(int(vm.fnRefMid(uint32(idx))))
	}
	if f := vm.nativeFn(idx); f != nil {
		return f.Code, true
	}
	return nil, false
}

// jitThreshold is the calls and loop back edges that make a function hot under WithJIT.
var jitThreshold uint32 = 1000

// SetJITThresholdForTest sets jitThreshold, returning the func that restores it.
func SetJITThresholdForTest(n uint32) (restore func()) {
	old := jitThreshold
	jitThreshold = n
	return func() { jitThreshold = old }
}

// jitTick counts a call or loop back edge of flat function idx and reports whether that made it hot,
// starting its count again.
func (vm *VM) jitTick(idx int) bool {
	c := vm.hot[idx] + 1
	if c < jitThreshold {
		vm.hot[idx] = c
		return false
	}
	vm.hot[idx] = 0
	return true
}

// aotLinkUnit links the baseline code of every function of module mid, once.
func (vm *VM) aotLinkUnit(mid int) {
	m := vm.modules[mid]
	if m.linked {
		return
	}
	m.linked = true
	for i := range m.art.Funcs {
		vm.baselineLink(int(m.fnBase) + i)
	}
}

// nativeFn is flat function idx's baseline code and frame, nil for none.
func (vm *VM) nativeFn(idx int) *shared.Fn {
	if idx < 0 || idx >= len(vm.nat.Fns) {
		return nil
	}
	return vm.nat.Fns[idx]
}

// driveNative runs baseline function funcIdx in frame from its entry until termFrame returns, parks
// or throws past it; hbase is the handler stack's depth at the Go entry.
func (vm *VM) driveNative(termFrame, frame mem.Ref, funcIdx int, hbase uint32) (value.Value, error) {
	return vm.driveNativeFrom(termFrame, frame, funcIdx, hbase, 0)
}

// driveNativeFrom is driveNative from code offset off.
func (vm *VM) driveNativeFrom(termFrame, frame mem.Ref, funcIdx int, hbase uint32, off int) (value.Value, error) {
	if FuncEntryHook != nil && off == 0 {
		FuncEntryHook(vm.fnRefMid(uint32(funcIdx)), vm.fnRefIdx(uint32(funcIdx)), true)
	}
	rid := vm.realmID
	v, err := vm.driveNativeSegment(termFrame, frame, funcIdx, hbase, off, false, 0, hostOut{})
	if vm.realmID != rid {
		vm.adoptRealmAt(rid) // a throw out of code the call kernel switched realms in
	}
	return v, err
}

// driveNativeResume is driveNative for termFrame running funcIdx, whose code Go already entered at
// its start and which took exit code.
func (vm *VM) driveNativeResume(termFrame mem.Ref, funcIdx int, hbase uint32, code uint64) (value.Value, error) {
	return vm.driveNativeSegment(termFrame, termFrame, funcIdx, hbase, 0, true, code, hostOut{})
}

// driveNativeSegment brackets driveNativeExits with the driver's state: a pending exit code is the one
// the code at frame already took, and out the host call HostExit stepped there and did not resume
// past, if it did.
func (vm *VM) driveNativeSegment(termFrame, frame mem.Ref, funcIdx int, hbase uint32, off int, pending bool, code uint64, out hostOut) (value.Value, error) {
	vm.flushHost()
	vm.loweredDepth++ // native frames on the stack, which the collector walks through the exit stack
	savedMid, savedDrv, savedRun := vm.curMid, vm.drvCur, vm.run
	vm.run = nativeRun{term: termFrame, out: out}
	defer func() {
		vm.loweredDepth--
		vm.drvCur, vm.run = savedDrv, savedRun
		if vm.curMid != savedMid {
			vm.useModule(savedMid)
		}
	}()
	return vm.driveNativeExits(termFrame, frame, funcIdx, hbase, off, pending, code)
}

// driveNativeExits runs baseline code from frame's function at code offset off, and every exit it
// takes: a return, to the native caller or out of termFrame; a handoff, which the bytecode tier steps
// in the frame (baselineOp); a loop's yield to Go; an interrupt. A throw a handler of a frame of this
// segment catches resumes there (loweredLocalCatch); any other unwinds out.
func (vm *VM) driveNativeExits(termFrame, frame mem.Ref, funcIdx int, hbase uint32, off int, pending bool, code uint64) (value.Value, error) {
	fn := vm.nat.Fns[funcIdx]
	// The goroutine cannot change while this driver runs: it is recorded once for every entry below.
	load.NoteGoroutine(vm.mem.Bytes())
	for {
		// HdrCurrent names the activation the code runs; the call kernel and the return stubs update it
		// as they switch frames, so an exit can come from a function other than the one entered.
		if !pending {
			// A function's newest code (a second-tier install, docs/74) holds its older code at the same
			// offsets, and the native table, which a call's record offset is taken against, names only
			// the newest: an activation runs that. Without a second tier nothing is installed.
			if vm.t2 != nil {
				if f := vm.nat.Fns[funcIdx]; f != nil {
					fn = f
				}
			}
			vm.mem.WriteUint64(mem.HdrCurrent, uint64(uint32(frame))|uint64(uint32(funcIdx))<<32)
			vm.useFnModule(funcIdx)
			code = vm.enterNativeCode(fn, frame, off)
			if !vm.run.out.set && vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
				vm.adoptKernelRealm()
			}
		}
		pending = false
		if vm.run.out.set {
			// A host call HostExit stepped and did not resume past: it threw, or parked termFrame.
			o := vm.run.out
			vm.run.out = hostOut{}
			if o.err == nil {
				vm.nat.PopExit(o.saved)
				return value.Value{}, nil
			}
			f, fi, landing, herr := vm.nativeCatch(o.err, termFrame, o.frame, o.funcIdx, hbase, int(o.pc))
			vm.nat.PopExit(o.saved)
			if herr != nil {
				return value.Undefined, herr
			}
			frame, funcIdx, off = f, fi, landing
			fn = vm.nat.Fns[funcIdx]
			continue
		}
		if cur := vm.mem.ReadUint64(mem.HdrCurrent); mem.Ref(uint32(cur)) != frame || int(uint32(cur>>32)) != funcIdx {
			frame, funcIdx = mem.Ref(uint32(cur)), int(uint32(cur>>32))
			fn = vm.nat.Fns[funcIdx]
			vm.useFnModule(funcIdx)
		}
		vm.drvCur = uint64(uint32(frame)) | uint64(uint32(funcIdx))<<32
		switch {
		case load.IsYieldExit(code):
			// A loop's back edge saw Go ask this goroutine to stop (docs/55): give Go its safe point.
			if ZZYieldExitHook != nil {
				ZZYieldExitHook()
			}
			if vm.mem.InterruptRequested() {
				return value.Undefined, vm.interruptErr()
			}
			if vm.t2 != nil {
				// The function's hotness counter ran out (docs/74): no stop request to give Go.
				if f, o, ok := vm.tier2Yield(funcIdx, fn, load.YieldExitIndex(code)); ok {
					fn, off = f, o
					break
				}
			}
			shared.YieldPoint()
			off = fn.Code.YieldResume(load.YieldExitIndex(code))
		case load.IsParkExit(code):
			// The template parked the generator or async function running this heap frame (docs/68): its
			// resume point is on the generator, the operand in the scratch words.
			if frame != termFrame {
				return value.Undefined, fmt.Errorf("%w: a park outside its generator's frame", ErrUnknownOpcode)
			}
			vm.suspendKind = suspendYield
			if load.IsAwaitPark(code) {
				vm.suspendKind = suspendAwait
			}
			return value.FromPair(vm.mem.ReadSlot(mem.HdrScratch2)), nil
		case load.IsInterruptExit(code):
			// The interrupt word is set (docs/08): the error unwinds every driver, past any handler.
			return value.Undefined, vm.interruptErr()
		case code == 0:
			// A return: its value is in the window's slot 0 (the return stub's contract).
			ret := value.FromPair(vm.mem.ReadSlot(frame + regBase))
			if frame == termFrame {
				return ret, nil
			}
			frame, funcIdx, off = vm.nativeReturn(frame, funcIdx, ret)
			fn = vm.nat.Fns[funcIdx]
		default:
			// A handoff: the bytecode tier steps the instruction its code names in the frame.
			pc := load.HandoffPC(code)
			if vm.census != nil {
				vm.countHandoff(frame, funcIdx, pc)
			}
			var saved, next uint32
			var v value.Value
			var err error
			if mark := vm.mem.ReadUint8(mem.HdrHostCall); mark != 0 && mark != mem.HostCallAsync && load.IsCallHandoff(code) {
				// A host function the call kernel did not finish: the common return goes straight back to
				// the code past the call. The step makes the handoff's exit only if the call needs it; the
				// catch below always does.
				vm.mem.WriteUint8(mem.HdrHostCall, 0)
				if p := vm.fastLeft; p != nil {
					// The fast variant declined the call panicking (fastGuarded): the call throws.
					vm.fastLeft = nil
					err = vm.fastPanic(p)
				} else if left := vm.goCallLeft; left != goCallMade {
					err = vm.hostCall(frame, funcIdx, pc, vm.mem.ReadUint32(mem.HdrScratch0), vm.mem.ReadUint64(mem.HdrScratch1), false)
				}
				vm.goCallLeft = goCallNone
				if err == nil && (vm.suspendKind == suspendNone || frame != termFrame) {
					off = load.HandoffNext(code)
					continue
				}
				saved = vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc))
			} else if saved = vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc)); mark == 0 || mark == mem.HostCallAsync {
				// The step allocates, as the bytecode tier does: collect first. Not at an async call's
				// handoff (acct): the frames its body's exit left above the call's charge frame are no
				// parked exit's until the driver takes that exit, where it collects.
				if acct := vm.takeAsyncCall(); acct != 0 {
					next, err = vm.asyncCallOp(frame, funcIdx, pc, acct)
				} else {
					vm.collectAtExit()
					next, v, err = vm.baselineOp(frame, funcIdx, pc)
				}
			} else {
				vm.mem.WriteUint8(mem.HdrHostCall, 0)
				vm.collectAtExit()
				next, v, err = vm.baselineOp(frame, funcIdx, pc)
			}
			switch {
			case err != nil:
				f, fi, o, herr := vm.nativeCatch(err, termFrame, frame, funcIdx, hbase, int(pc))
				vm.nat.PopExit(saved)
				if herr != nil {
					return value.Undefined, herr
				}
				frame, funcIdx, off = f, fi, o
				fn = vm.nat.Fns[funcIdx]
			case next == stepReturned:
				vm.nat.PopExit(saved)
				if frame == termFrame {
					return v, nil
				}
				frame, funcIdx, off = vm.nativeReturn(frame, funcIdx, v)
				fn = vm.nat.Fns[funcIdx]
			case vm.suspendKind != suspendNone && frame == termFrame:
				// The step parked the generator or async function running this heap frame (docs/68).
				vm.nat.PopExit(saved)
				return v, nil
			case next == pc+1:
				vm.nat.PopExit(saved)
				off = load.HandoffNext(code)
			default:
				vm.nat.PopExit(saved)
				off = int(fn.Offsets[next])
			}
		}
	}
}

// enterNativeCode runs fn's code in frame from code offset off, with the running module's constant
// pool, and returns the exit code it stops with; HostExit steps its host calls where it makes them.
func (vm *VM) enterNativeCode(fn *shared.Fn, frame mem.Ref, off int) uint64 {
	arena := vm.mem.Bytes()
	return vm.enterHookedCaught(fn.Code, off, (*uint64)(unsafe.Pointer(&arena[frame+mem.Ref(mem.FrameHeaderSize)])), &arena[0],
		(*uint64)(unsafe.Pointer(&arena[vm.constBodyRef()])))
}

// nativeRun is a native driver's state for HostExit: the frame it runs to, and the host call HostExit
// stepped and did not resume past. The activation the code resumed is HdrCurrent's at the code's exit.
type nativeRun struct {
	term mem.Ref
	out  hostOut
}

type hostOut struct {
	set     bool
	frame   mem.Ref
	funcIdx int
	pc      uint32
	saved   uint32
	err     error
}

// HostExit is the driver's step of a host call (the handoff branch of driveNativeExits) where the code
// makes it, in the trampoline (load.HostHook), which cleared the mark: a call that returns has the
// trampoline resume the code past it in the frame HdrCurrent names again, as the driver's next entry
// would; any other outcome goes to the driver (vm.run.out).
//
// It is hostCall and callHost in one for the call of the running realm and module whose step needs
// nothing else (no census, no collection due, no bookkeeping pending); any other takes hostExit.
func (vm *VM) HostExit(h *load.HostHook) {
	m := vm.mem
	// The header and the running frame's registers are in the arena by construction: read in place,
	// from its base before the call and again after (a call may move it).
	base := unsafe.Pointer(unsafe.SliceData(m.Bytes()))
	cur := *(*uint64)(unsafe.Add(base, mem.HdrCurrent))
	frame, funcIdx := mem.Ref(uint32(cur)), int(uint32(cur>>32))
	cell, ops := *(*uint32)(unsafe.Add(base, mem.HdrScratch0)), *(*uint64)(unsafe.Add(base, mem.HdrScratch1))
	hostIdx := *(*uint32)(unsafe.Add(base, uintptr(cell)+mem.CellHeaderSize+value.FuncTargetOff))
	if hostIdx < uint32(len(vm.hostFast)) && vm.hostFast[hostIdx] != nil {
		if vm.fastHostExit(h, vm.hostFast[hostIdx], base, cur, ops) {
			return
		}
		base = unsafe.Pointer(unsafe.SliceData(m.Bytes()))
	}
	mid := vm.curMid
	if *(*uint8)(unsafe.Add(base, mem.HdrRealmID)) != vm.realmID || vm.census != nil || vm.pendHost.set || ZZBaselineStepHook != nil ||
		vm.hostNewTarget.Kind != value.KindUndefined || vm.pendingNewTarget.Kind != value.KindUndefined ||
		int(vm.fnRefMid(uint32(funcIdx))) != mid || hostIdx >= uint32(len(vm.hostFuncs)) || vm.hostFuncs[hostIdx] == nil ||
		vm.realmsByGlobal != nil && !vm.sameRealmHostCell(cell) ||
		vm.hostCallDepth == vm.hostLifted && *(*uint64)(unsafe.Add(base, mem.HdrHeapNext)) != vm.pressureSeen && vm.pressureAt(base) {
		vm.hostExit(h)
		return
	}
	vm.drvCur = cur
	code := h.Code
	pc := load.HandoffPC(code)
	a, b, c := uintptr(uint16(ops)), uintptr(uint16(ops>>16)), uint16(ops>>32)
	sp := *(*uint64)(unsafe.Add(base, mem.HdrStackSP))
	realmMark, hostCell, saves := len(vm.realmSaves), vm.hostCell, len(vm.hostSaves)
	p := &vm.pendHost
	p.set, p.parked, p.frame, p.idx, p.ip = true, false, frame, funcIdx, pc
	vm.dropIdxMemo()
	// enterHostActivation's charge, made only for a host activation right above another.
	ha := hostActivation{mark: vm.hostFrameMark}
	var err error
	if used := uintptr(sp) - m.StackBase(); vm.hostCallDepth == 0 || used > ha.mark {
		vm.hostFrameMark = used
	} else {
		ha, err = vm.chargeHostActivation(ha)
	}
	if err == nil {
		depth := vm.hostCallDepth
		vm.hostCallDepth = depth + 1
		vm.hostCell = cell
		win := unsafe.Add(base, uintptr(frame)+mem.FrameHeaderSize)
		var args []value.Value
		if c != 0 {
			args = unsafe.Slice((*value.Value)(unsafe.Add(win, (b+2)*mem.SlotSize)), c)
		}
		var res value.Value
		res, err = vm.hostFuncs[hostIdx](vm, *(*value.Value)(unsafe.Add(win, b*mem.SlotSize)), args)
		vm.hostCallDepth = depth
		vm.leaveHostActivation(ha)
		if err == nil {
			base = unsafe.Pointer(unsafe.SliceData(m.Bytes()))
			*(*value.Value)(unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize+a*mem.SlotSize)) = res
		}
	}
	p.set = false
	if len(vm.hostSaves) > saves {
		vm.endHost(saves)
	}
	vm.hostCell = hostCell
	vm.realmSaveRelease(realmMark)
	base = unsafe.Pointer(unsafe.SliceData(m.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = sp
	if err != nil || vm.suspendKind != suspendNone && mem.Ref(uint32(cur)) == vm.run.term {
		vm.hostOut(h, mem.Ref(uint32(cur)), int(uint32(cur>>32)), pc, err)
		return
	}
	*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = cur
	if vm.curMid != mid {
		vm.useModule(mid)
	}
	vm.hostBack(h, cur, code)
}

// What fastCall did with a call: answered it, declined it (f did or a state the slow way is for
// holds), or answered it with the run to suspend, which the call's exit does, the answer in the
// call's destination.
const (
	fastAnswered uint8 = iota
	fastDeclined
	fastExitOwed
)

// fastCall makes by f, the callee's fast variant, the host call machine code made with cur and ops
// where its exit leaves them, code the exit's code. f runs with the pending host call recorded and
// collection held, which is all a call back into the VM from it needs; one that made the call's
// bookkeeping (makeHost) has it undone as HostExit does. A fast variant does not read new.target,
// which a call back into the VM hands over as any host call does. The caller places an answer.
func (vm *VM) fastCall(f FastHostFunc, base unsafe.Pointer, cur, ops, code uint64) (value.Value, uint8) {
	if *(*uint8)(unsafe.Add(base, mem.HdrRealmID)) != vm.realmID || vm.pendHost.set || vm.census != nil || ZZBaselineStepHook != nil {
		return value.Value{}, fastDeclined
	}
	frame := mem.Ref(uint32(cur))
	b := uintptr(uint16(ops >> 16))
	win := unsafe.Add(base, uintptr(frame)+mem.FrameHeaderSize)
	var args []value.Value
	if n := uint16(ops >> 32); n != 0 {
		args = unsafe.Slice((*value.Value)(unsafe.Add(win, (b+2)*mem.SlotSize)), n)
	}
	p := &vm.pendHost
	p.set, p.parked, p.frame, p.idx, p.ip = true, false, frame, int(uint32(cur>>32)), load.HandoffPC(code)
	// Under an entry that catches a panic out of the call (fastCatchAt), the call's record is the
	// entry's to read; under any other, the call catches its own (fastGuarded).
	l, armed := &vm.fast, vm.fastCatchAt == vm.loweredDepth+1
	l.live, l.cur, l.code, l.sp, l.depth = true, cur, code, *(*uint64)(unsafe.Add(base, mem.HdrStackSP)), vm.hostCallDepth
	l.saves, l.realmMark, l.mid = len(vm.hostSaves), len(vm.realmSaves), vm.curMid
	vm.drvCur = cur
	vm.hostCallDepth++
	var res value.Value
	var ok bool
	if this := *(*value.Value)(unsafe.Add(win, b*mem.SlotSize)); armed || vm.fastPanic == nil {
		res, ok = f(this, args)
	} else {
		res, ok = vm.fastGuarded(f, this, args)
	}
	vm.hostCallDepth--
	p.set, l.live = false, false
	if len(vm.hostSaves) == l.saves {
		if !ok {
			return value.Value{}, fastDeclined
		}
		return res, fastAnswered
	}
	vm.fastRestore(l)
	if !ok {
		return value.Value{}, fastDeclined
	}
	if vm.suspendKind != suspendNone && frame == vm.run.term {
		base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
		*(*value.Value)(unsafe.Add(base, uintptr(frame)+mem.FrameHeaderSize+uintptr(uint16(ops))*mem.SlotSize)) = res
		return value.Value{}, fastExitOwed
	}
	return res, fastAnswered
}

// fastHostExit makes the call HostExit steps of a function with a fast variant f where the call is
// made by f or was made in place (goCallLeft), and reports whether it did; where it did not, the call
// is the function's HostFunc's to make.
func (vm *VM) fastHostExit(h *load.HostHook, f FastHostFunc, base unsafe.Pointer, cur, ops uint64) bool {
	frame, funcIdx := mem.Ref(uint32(cur)), int(uint32(cur>>32))
	if left := vm.goCallLeft; left != goCallNone {
		vm.goCallLeft = goCallNone
		if left == goCallDeclined {
			return vm.fastLeftOut(h, frame, funcIdx)
		}
		vm.hostOut(h, frame, funcIdx, load.HandoffPC(h.Code), nil)
		return true
	}
	switch res, did := vm.fastCall(f, base, cur, ops, h.Code); did {
	case fastAnswered:
		base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
		*(*value.Value)(unsafe.Add(base, uintptr(frame)+mem.FrameHeaderSize+uintptr(uint16(ops))*mem.SlotSize)) = res
		vm.hostBack(h, cur, h.Code)
		return true
	case fastExitOwed:
		vm.hostOut(h, frame, funcIdx, load.HandoffPC(h.Code), nil)
		return true
	}
	return vm.fastLeftOut(h, frame, funcIdx)
}

// fastLeftOut has a declined call whose fast variant panicked (fastLeft) throw, and reports whether
// it did; any other declined call is the function's HostFunc's to make.
func (vm *VM) fastLeftOut(h *load.HostHook, frame mem.Ref, funcIdx int) bool {
	p := vm.fastLeft
	if p == nil {
		return false
	}
	vm.fastLeft = nil
	vm.hostOut(h, frame, funcIdx, load.HandoffPC(h.Code), vm.fastPanic(p))
	return true
}

// fastLive is a fast variant's call in flight (fastCall) and what its return restores, for the
// machine-code entry a panic out of the variant unwinds to (enterCaught).
type fastLive struct {
	live             bool
	depth            int
	cur, code, sp    uint64
	saves, realmMark int
	mid              int
}

// fastRestore undoes what a fast variant's call back into the VM left (fastCall's record l): its
// host call bookkeeping, the stack top, the running activation and its module.
func (vm *VM) fastRestore(l *fastLive) {
	if len(vm.hostSaves) > l.saves {
		vm.endHost(l.saves)
	}
	vm.realmSaveRelease(l.realmMark)
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = l.sp
	*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = l.cur
	if vm.curMid != l.mid {
		vm.useModule(l.mid)
	}
}

// enterCaught runs enter, a machine-code entry at the innermost lowered depth, catching a panic out
// of a fast variant's call the code makes (fastLive): the call is left made, throwing what
// SetFastPanic makes of the panic, as fastCall's return would have left it, and the code is the
// call's exit's. The record of a call in flight above it (a call the variant made back into the VM
// entered this one) is kept while this entry's code makes calls of its own.
//
// An entry catches where that is cheaper than each call catching its own (fastGuarded): an entry after
// an exit (the driver's) always, a call's entry from Go (callIn, enterNative) once its callee was seen
// to make such calls (fastArm), and a job drain's never, its state where a panic unwinds not the
// driver's to resume. The entry that catches is the innermost lowered one (fastCatchAt).
func (vm *VM) enterCaught(enter func() uint64) (code uint64) {
	at := vm.fastCatchAt
	vm.fastCatchAt = vm.loweredDepth + 1
	nested := vm.fastNest()
	defer func() {
		if vm.fast.live && vm.fastPanic != nil {
			if p := recover(); p != nil {
				code = vm.fastPanicked(p)
			}
		}
		if nested {
			vm.fastUnnest()
		}
		vm.fastCatchAt = at
	}()
	return enter()
}

// fastNest keeps the record of a fast variant's call in flight above a machine-code entry (a call the
// variant made back into the VM entered it), which the calls its code makes replace, and reports
// whether there was one; fastUnnest takes it back at the entry's end.
func (vm *VM) fastNest() bool {
	if !vm.fast.live {
		return false
	}
	vm.fastOuter = append(vm.fastOuter, vm.fast)
	vm.fast.live = false
	return true
}

func (vm *VM) fastUnnest() {
	n := len(vm.fastOuter) - 1
	vm.fast, vm.fastOuter = vm.fastOuter[n], vm.fastOuter[:n]
}

// enterHookedCaught is load.EnterHooked with the VM's hook, made by enterCaught.
func (vm *VM) enterHookedCaught(cf *load.CompiledFn, off int, w *uint64, arena *byte, consts *uint64) uint64 {
	return vm.enterCaught(func() uint64 { return load.EnterHooked(cf, off, w, arena, consts, &vm.hook) })
}

// callInCaught is load.CallIn with the VM's hook, made by enterCaught.
func (vm *VM) callInCaught(cf *load.CompiledFn, arena *byte) uint64 {
	return vm.enterCaught(func() uint64 { return load.CallIn(cf, arena, &vm.hook) })
}

// fastArmed reports whether target's entries from Go catch (enterCaught), and else names target as the
// entry fastGuarded arms.
func (vm *VM) fastArmed(target uint32) bool {
	if int(target) < len(vm.fastArm) && vm.fastArm[target] {
		return true
	}
	vm.fastEntryFn = target + 1
	return false
}

// armFast has the entries from Go of the function a call catching its own panic (fastGuarded) was
// made under catch from now on (fastArmed).
func (vm *VM) armFast() {
	t := int(vm.fastEntryFn) - 1
	if t < 0 {
		return
	}
	if t >= len(vm.fastArm) {
		vm.fastArm = append(vm.fastArm, make([]bool, t+1-len(vm.fastArm))...)
	}
	vm.fastArm[t] = true
}

// fastGuarded is f's call under an entry that catches no panic out of it: a panic declines the call,
// left for its exit to throw (fastLeft).
func (vm *VM) fastGuarded(f FastHostFunc, this value.Value, args []value.Value) (res value.Value, ok bool) {
	vm.armFast()
	defer func() {
		if p := recover(); p != nil {
			vm.fastLeft, res, ok = p, value.Value{}, false
		}
	}()
	return f(this, args)
}

// fastPanicked is enterCaught's catch of p: the fast variant's call is left made, throwing.
func (vm *VM) fastPanicked(p any) uint64 {
	l := &vm.fast
	l.live = false
	vm.hostCallDepth = l.depth
	vm.pendHost.set = false
	vm.fastRestore(l)
	vm.mem.WriteUint8(mem.HdrHostCall, 0)
	vm.goCallLeft = goCallNone
	vm.hostOut(&vm.hook, mem.Ref(uint32(l.cur)), int(uint32(l.cur>>32)), load.HandoffPC(l.code), vm.fastPanic(p))
	return l.code
}

// What a call jitcore's handGoCall made in place leaves its exit (goCallLeft), for a function with a
// fast variant: nothing (the variant was not run), the call to make by its HostFunc (the variant
// declined it), or the exit only (the call is made).
const (
	goCallNone uint8 = iota
	goCallDeclined
	goCallMade
)

// GoCall is jitcore.GoCallee's: the call machine code made in place of a host function with a fast
// variant (jitcore's handGoCall), its answer in the out slot, where a call's result comes back. One
// the variant did not answer is left to the call's exit, its function cell and operands where the
// exit reads them.
func (vm *VM) GoCall(base, at unsafe.Pointer) (unsafe.Pointer, bool) {
	cell, ops := *(*uint32)(unsafe.Add(base, mem.HdrScratch0)), *(*uint64)(unsafe.Add(base, mem.HdrScratch1))
	hostIdx := *(*uint32)(unsafe.Add(base, uintptr(cell)+mem.CellHeaderSize+value.FuncTargetOff))
	if hostIdx >= uint32(len(vm.hostFast)) || vm.hostFast[hostIdx] == nil {
		return base, false
	}
	res, did := vm.fastCall(vm.hostFast[hostIdx], base, *(*uint64)(unsafe.Add(base, mem.HdrCurrent)), ops, jitcore.HandoffCode(at))
	base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	if did == fastAnswered {
		*(*value.Value)(unsafe.Add(base, uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))+mem.FrameHeaderSize)) = res
		return base, true
	}
	vm.goCallLeft = goCallDeclined
	if did == fastExitOwed {
		vm.goCallLeft = goCallMade
	}
	*(*uint64)(unsafe.Add(base, mem.HdrScratch0)) = uint64(cell)
	*(*uint64)(unsafe.Add(base, mem.HdrScratch1)) = ops
	return base, false
}

// hostBack has the trampoline resume the code past a host call as the return stub resumes a caller:
// in the frame and function cur names, at the resume offset exit code names in the function's code,
// with its window and constant pool.
func (vm *VM) hostBack(h *load.HostHook, cur, code uint64) {
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	e := unsafe.Add(base, uintptr(*(*uint32)(unsafe.Add(base, mem.HdrFnTable)))+uintptr(uint32(cur>>32))<<mem.FnTabEntryShift)
	h.Resume = *(*uint64)(unsafe.Add(e, mem.FnTabAddrOff)) + uint64(uint32(code))
	h.Consts = uintptr(base) + uintptr(*(*uint32)(unsafe.Add(e, mem.FnTabConstsOff)))
	h.Window = uintptr(base) + uintptr(uint32(cur)) + mem.FrameHeaderSize
	h.Arena, h.Back = uintptr(base), 1
}

// pressureAt is HeapPressure for HostExit, which remembers the heap cursor of a check that found none:
// until machine code or Go bumps the cursor again, only a reuse of freed memory, which does not grow
// the heap, can raise its use.
func (vm *VM) pressureAt(base unsafe.Pointer) bool {
	if vm.mem.HeapPressure() {
		return true
	}
	vm.pressureSeen = *(*uint64)(unsafe.Add(base, mem.HdrHeapNext))
	return false
}

// hostOut leaves a host call's outcome that does not resume the code (a throw or a park) to the
// driver.
func (vm *VM) hostOut(h *load.HostHook, frame mem.Ref, funcIdx int, pc uint32, err error) {
	saved := vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc))
	vm.run.out = hostOut{set: true, frame: frame, funcIdx: funcIdx, pc: pc, saved: saved, err: err}
	// A host call that ran JS left the Back of the last host call it resumed past.
	h.Back = 0
}

// hostExit is HostExit's step of any host call.
func (vm *VM) hostExit(h *load.HostHook) {
	if vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
		vm.adoptKernelRealm()
	}
	cur := vm.mem.ReadUint64(mem.HdrCurrent)
	frame, funcIdx := mem.Ref(uint32(cur)), int(uint32(cur>>32))
	// The driver's module is its activation's (driveNativeExits switches it only where HdrCurrent
	// names another): a resume gives it back. A throw or a park leaves the call's for the driver.
	drvMid, mid := vm.curMid, int(vm.fnRefMid(uint32(funcIdx)))
	if mid != drvMid {
		vm.useModule(mid)
	}
	vm.drvCur = cur
	code := h.Code
	pc := load.HandoffPC(code)
	if vm.census != nil {
		vm.countHandoff(frame, funcIdx, pc)
	}
	err := vm.hostCall(frame, funcIdx, pc, vm.mem.ReadUint32(mem.HdrScratch0), vm.mem.ReadUint64(mem.HdrScratch1), false)
	if err != nil || (vm.suspendKind != suspendNone && frame == vm.run.term) {
		vm.hostOut(h, frame, funcIdx, pc, err)
		return
	}
	vm.mem.WriteUint64(mem.HdrCurrent, cur)
	if vm.curMid != drvMid {
		vm.useModule(drvMid)
	}
	vm.hostBack(h, cur, code)
}

// nativeReturn hands a completed activation's value to its native caller, whose resume reads the out
// slot, and returns the caller's frame, function and resume offset.
func (vm *VM) nativeReturn(retFrame mem.Ref, retFnIdx int, ret value.Value) (mem.Ref, int, int) {
	callerFrame, callerFunc, callerOff, _ := vm.readNativeCallRecord(retFrame, vm.nat.Fns[retFnIdx].NumRegs)
	vm.mem.PopFrame(retFrame)
	vm.adoptFnRealm(callerFunc)
	vm.mem.WriteSlot(vm.mem.OutSlot(0), ret.Pair())
	return callerFrame, callerFunc, callerOff
}

// nativeCatch is the driver-local catch of a throw at instruction pc of frame: a handler of a frame of
// the segment ending at termFrame resumes that frame's code (the frame, function and offset it
// returns); any other throw propagates out (the error).
func (vm *VM) nativeCatch(e error, termFrame, frame mem.Ref, funcIdx int, hbase uint32, pc int) (mem.Ref, int, int, error) {
	for {
		cf, cfi, landing, caught, rerr := vm.executorCatch(e, termFrame, frame, funcIdx, hbase, pc)
		if !caught {
			break
		}
		frame, funcIdx = cf, cfi
		vm.adoptFnRealm(funcIdx)
		if rerr == nil {
			return frame, funcIdx, landing, nil
		}
		e, pc = rerr, vm.nativePCAt(cfi, landing)
	}
	rf, rfi, resume, handled, herr := vm.loweredLocalCatch(e, termFrame, frame, funcIdx, hbase, pc,
		func(f mem.Ref, fi int) (mem.Ref, int, int) {
			caller, callerFn, callerOff, _ := vm.readNativeCallRecord(f, vm.nat.Fns[fi].NumRegs)
			return caller, callerFn, callerOff
		})
	if !handled {
		return frame, funcIdx, 0, herr
	}
	vm.adoptFnRealm(rfi)
	return rf, rfi, resume, nil
}

// hostCall steps a host call of instruction pc of frame, a call the call kernel handed Go with
// mem.HdrHostCall set or the bytecode tier steps (parked: the driver made the handoff's exit, collected
// and counted the step). cell is the callee's function cell and ops the instruction's operands
// (dst|base<<16|argc<<32): the call needs neither the instruction's decode nor the callee's
// classification. Its bookkeeping is made only when the call needs it (pendingHost) and undone after
// (endHost), and there is no defer, since a panic out of a host function does not come back to this VM
// (the embedding's fault handler marks it dead).
func (vm *VM) hostCall(frame mem.Ref, funcIdx int, pc, cell uint32, ops uint64, parked bool) error {
	if !parked {
		// A collection, once the heap reached the trigger, walks the handoff's exit.
		if vm.hostCallDepth == vm.hostLifted && vm.mem.HeapPressure() {
			vm.collectAtHostCall(frame, funcIdx, pc)
		}
		if ZZBaselineStepHook != nil {
			ZZBaselineStepHook(bytecode.OpCall)
		}
	}
	a, b, c := uint16(ops), uint16(ops>>16), uint16(ops>>32)
	sp, realmMark, hostCell := vm.mem.ReadUint64(mem.HdrStackSP), len(vm.realmSaves), vm.hostCell
	vm.flushHost()
	saves := len(vm.hostSaves)
	p := &vm.pendHost
	p.set, p.parked, p.frame, p.idx, p.ip = true, parked, frame, funcIdx, pc
	err := vm.callHost(frame, a, b, c, cell)
	p.set = false
	if len(vm.hostSaves) > saves {
		vm.endHost(saves)
	}
	vm.hostCell = hostCell
	vm.realmSaveRelease(realmMark)
	vm.mem.WriteUint64(mem.HdrStackSP, sp)
	return err
}

func (vm *VM) collectAtHostCall(frame mem.Ref, funcIdx int, pc uint32) {
	saved := vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc))
	vm.collect()
	vm.nat.PopExit(saved)
}

// installNativeTable publishes the native function table, and the global object the call kernel
// binds a sloppy callee's undefined this to.
func (vm *VM) installNativeTable() error {
	if len(vm.nat.Fns) > 0 {
		vm.mem.WriteUint64(mem.HdrGlobalThisPayload, uint64(vm.globalObj))
	}
	return vm.nat.InstallTable()
}

// fillNativeTabEntry writes flat function idx's native table entry: its code, frame, parameters,
// constant pool and flags. The call kernel enters a callee whose entry has no FnTabFlagNoDirect; the
// return stubs read every entry's address, so a function with code always publishes it.
//
// NoDirect: a mapped arguments object (whose indexes alias the parameters' boxes), a generator or
// async function (a call builds the generator or promise), a class constructor (no [[Call]]),
// new.target (the kernel does not write it), and a realm past the numbers (10.2.1 switches realms in
// Go). An arguments.length-only callee gets its count (FnTabFlagArgc), a rest parameter its array
// (FnTabFlagRest), and an unmapped arguments object, a strict callee's or one of a sloppy callee
// with no parameters, both (the call kernel's birth, buildArgsObject's). A function whose code only
// returns an upvalue (its first two instructions) names it in the flags' high half (FnTabUpvalShift).
// An async function whose call suspendFrame binds with no arguments object, rest parameter or
// environment, and whose code's frame holds the bytecode one, the call kernel calls itself
// (FnTabFlagAsync, FnTabFlagAsyncTry when its code has a try).
func (vm *VM) fillNativeTabEntry(idx int) {
	f := vm.nativeFn(idx)
	if vm.nat.Tab == 0 || f == nil || idx >= vm.nat.TabEntries() {
		return
	}
	owner := vm.modules[vm.fnRefMid(uint32(idx))]
	fn := owner.art.Funcs[uint32(idx)-owner.fnBase]
	flags := uint32(0)
	if fn.Strict {
		flags |= mem.FnTabFlagStrict
	}
	argcOnly := fn.UsesArguments && fn.ArgsLengthOnly
	argsObj := fn.UsesArguments && !argcOnly && !fn.HasRest && (fn.Strict || fn.SimpleParams && fn.NumParams == 0)
	rid := vm.realmIDOf(owner)
	entered := !(fn.HasRest && fn.UsesArguments) && !(fn.UsesArguments && !argcOnly && !argsObj) && !fn.IsGenerator && !fn.IsAsync &&
		rid != realmNoDirect && !f.NeedsNewTarget
	if !entered || fn.IsClassCtor {
		flags |= mem.FnTabFlagNoDirect
	}
	// A base constructor whose instance fields, if any, its body runs: construct's kernel allocates
	// this and calls it.
	if entered && !fn.NoPrototype && !fn.DerivedCtor && (fn.FieldInit == 0 || fn.FieldInitsInBody) {
		flags |= mem.FnTabFlagPlainCtor
	}
	flags |= uint32(rid) << mem.FnTabRealmShift
	switch {
	case fn.IsAsync && !fn.IsGenerator && !fn.UsesArguments && !fn.HasRest && fn.EnvRole == bytecode.EnvNone &&
		rid != realmNoDirect && f.Code.FrameSlots() >= frameSlots(&fn):
		flags |= mem.FnTabFlagAsync
		if vm.fnHasTry(uint32(idx)) {
			flags |= mem.FnTabFlagAsyncTry
		}
	case argcOnly:
		flags |= mem.FnTabFlagArgc | uint32(fn.ArgumentsReg)<<16
	case argsObj:
		flags |= mem.FnTabFlagArgc | mem.FnTabFlagRest | uint32(fn.ArgumentsReg)<<16
	case fn.HasRest:
		flags |= mem.FnTabFlagRest | uint32(fn.RestReg)<<16
	case fn.Length >= 2*bytecode.InstrSize:
		code := owner.art.Code[fn.Entry : fn.Entry+2*bytecode.InstrSize]
		op, a, b, _ := bytecode.DecodeAt(code, 0)
		ret, r, _, _ := bytecode.DecodeAt(code, bytecode.InstrSize)
		if op == bytecode.OpGetUpval && ret == bytecode.OpReturn && r == a && b < 0xFFFF {
			flags |= uint32(b+1) << mem.FnTabUpvalShift
		}
	}
	te := shared.TabEntry{NumParams: fn.NumParams, Flags: flags, Consts: mem.Ref(owner.constsRef)}
	// Every writer of a frame from this entry writes the record, this and the function before the
	// callee runs: with no metadata slot past those three, the zero stops at the registers.
	if f.Code.FrameSlots() == uint32(f.NumRegs)+3 {
		te.ZeroBytes = uint32(max(f.NumRegs, 1)) * mem.SlotSize
	}
	vm.nat.Fill(idx, te)
}

// payloadAt is the payload word of frame's slot r, and writeAt writes it.
func (vm *VM) payloadAt(frame mem.Ref, r uint16) uint64 {
	return vm.mem.ReadUint64(frame + regBase + mem.Ref(r)*mem.SlotSize + payloadOff)
}

func (vm *VM) writeAt(frame mem.Ref, r uint16, v uint64) {
	vm.mem.WriteUint64(frame+regBase+mem.Ref(r)*mem.SlotSize+payloadOff, v)
}

// A baseline frame's metadata follows its window of numRegs slots: the call record, this, the
// function object, new.target.

func (vm *VM) writeNativeThis(frame mem.Ref, numRegs uint16, thisPayload, thisKind uint64) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+1)*mem.SlotSize, [2]uint64{thisKind, thisPayload})
}

func (vm *VM) writeNativeFuncObj(frame mem.Ref, numRegs uint16, fnPayload, fnKind uint64) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+2)*mem.SlotSize, [2]uint64{fnKind, fnPayload})
}

func (vm *VM) writeNativeNewTarget(frame mem.Ref, numRegs uint16, nt value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+3)*mem.SlotSize, nt.Pair())
}

// writeNativeCallRecord records frame's native caller: the frame and function its return resumes, at
// code offset callerOff, the value going to slot dst.
func (vm *VM) writeNativeCallRecord(frame mem.Ref, numRegs uint16, callerFrame mem.Ref, callerFunc, callerOff int, dst uint16) {
	base := frame + regBase + mem.Ref(numRegs)*mem.SlotSize
	vm.mem.WriteUint64(base, uint64(uint32(callerFrame))|uint64(uint32(callerFunc))<<32)
	vm.mem.WriteUint64(base+payloadOff, uint64(uint32(callerOff))|uint64(dst)<<32)
}

// writeNativeSentinelRecord makes frame an activation Go entered: its return goes back to Go.
func (vm *VM) writeNativeSentinelRecord(frame mem.Ref, numRegs uint16) {
	base := frame + regBase + mem.Ref(numRegs)*mem.SlotSize
	vm.mem.WriteUint64(base, uint64(shared.SentinelFunc)<<32)
	vm.mem.WriteUint64(base+payloadOff, 0)
}

// readNativeCallRecord is frame's call record (writeNativeCallRecord).
func (vm *VM) readNativeCallRecord(frame mem.Ref, numRegs uint16) (callerFrame mem.Ref, callerFunc, callerOff int, dst uint16) {
	base := frame + regBase + mem.Ref(numRegs)*mem.SlotSize
	w0 := vm.mem.ReadUint64(base)
	w1 := vm.mem.ReadUint64(base + payloadOff)
	return mem.Ref(uint32(w0)), int(uint32(w0 >> 32)), int(uint32(w1)), uint16(w1 >> 32)
}

// nativePCAt is the instruction of flat function idx whose code holds code offset off, -1 when idx has
// no baseline code.
func (vm *VM) nativePCAt(idx, off int) int {
	f := vm.nativeFn(idx)
	if f == nil {
		return -1
	}
	if t := f.Tier2; t != nil && off >= t.Start {
		i, _ := slices.BinarySearch(t.PCOffs, int32(off)+1)
		if i == 0 {
			return -1
		}
		return int(t.PCs[i-1])
	}
	i, _ := slices.BinarySearch(f.Offsets, int32(off)+1)
	return i - 1
}
