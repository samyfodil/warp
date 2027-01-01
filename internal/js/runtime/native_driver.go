package runtime

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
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
	savedMid, savedRun := vm.curMid, vm.run
	vm.run = nativeRun{term: termFrame, out: out}
	defer func() {
		vm.loweredDepth--
		vm.run = savedRun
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
		} else if vm.t2 != nil {
			// The same frame and function can run newer code than fn: an activation that returned and was
			// called again at that frame after a call nested in it installed the function's newer code.
			// The newest code holds every older one's exits at their offsets.
			fn = vm.nat.Fns[funcIdx]
		}
		switch {
		case load.IsDeoptExit(code):
			// A guard of a body inlined into the running tier-2 code failed (baseline.Deopt).
			f, fi, o, pc, err := vm.tier2Deopt(frame, funcIdx, load.DeoptExitID(code))
			if err != nil {
				if f, fi, o, err = vm.nativeCatch(err, termFrame, frame, funcIdx, hbase, pc); err != nil {
					return value.Undefined, err
				}
			}
			frame, funcIdx, off = f, fi, o
			fn = vm.nat.Fns[funcIdx]
		case load.IsYieldExit(code):
			if load.IsBirthExit(code) {
				// An inline birth of the tier-2 code takes Go (baseline.Birth).
				off = vm.tier2Birth(frame, funcIdx, load.BirthExitID(code))
				break
			}
			// A loop's back edge saw Go ask this goroutine to stop (docs/55): give Go its safe point.
			if ZZYieldExitHook != nil {
				ZZYieldExitHook()
			}
			if vm.mem.InterruptRequested() {
				vm.abandonAsync(termFrame, frame, funcIdx)
				return value.Undefined, vm.interruptErr()
			}
			if vm.mem.AttentionRequested(mem.AttnHost) {
				ip := vm.nativePCAt(funcIdx, fn.Code.YieldResume(load.YieldExitIndex(code)))
				vm.runInterruptsAt(frame, traceFrame{fn: uint32(funcIdx), ip: int32(ip)})
			}
			if vm.profiling {
				// The frame runs in place, no exit parked for it: the walk starts at it.
				ip := vm.nativePCAt(funcIdx, fn.Code.YieldResume(load.YieldExitIndex(code)))
				vm.profSample(&traceFrame{fn: uint32(funcIdx), ip: int32(ip)}, frame, false)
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
				vm.abandonAsync(termFrame, frame, funcIdx)
				return value.Undefined, fmt.Errorf("%w: a park outside its generator's frame", ErrUnknownOpcode)
			}
			vm.suspendKind = suspendYield
			if load.IsAwaitPark(code) {
				vm.suspendKind = suspendAwait
			}
			return value.FromPair(vm.mem.ReadSlot(mem.HdrScratch2)), nil
		case load.IsInterruptExit(code):
			// The interrupt word is set (docs/08): the error unwinds every driver, past any handler.
			vm.abandonAsync(termFrame, frame, funcIdx)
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
			if vm.t2 != nil {
				if x, ok := vm.inlineAt(funcIdx, int(load.HandoffNext(code))); ok {
					// One from a template run on the frames of an inlined body: the callee's own code
					// goes on from here, redoing the instruction, which has done nothing; past its
					// effect (a call's end Go is handed), Go ends it as the callee's and goes on past it.
					root := funcIdx
					funcIdx, _, _ = vm.enterInline(frame, root, int(load.HandoffNext(code)))
					mark := vm.mem.ReadUint8(mem.HdrHostCall)
					done := vm.goCallLeft == goCallMade || mark == mem.HostCallAsync || mark == mem.HostCallGen
					code = code&^uint64(0xFFFFFFFF) | uint64(uint32(x.Next))
					vm.countBail(root, int(x.PC))
					fn = vm.nat.Fns[funcIdx]
					if !done {
						vm.mem.WriteUint8(mem.HdrHostCall, 0)
						off = int(x.Redo)
						continue
					}
				}
			}
			if vm.census != nil {
				vm.countHandoff(frame, funcIdx, pc)
			}
			if vm.t2 != nil {
				vm.tier2RecordSetter(frame, funcIdx, pc)
			}
			var saved, next uint32
			var v value.Value
			var err error
			if mark := vm.mem.ReadUint8(mem.HdrHostCall); mark != 0 && mark != mem.HostCallAsync && mark != mem.HostCallGen && load.IsCallHandoff(code) {
				// A host function the call kernel did not finish: the common return goes straight back to
				// the code past the call. The step makes the handoff's exit only if the call needs it; the
				// catch below always does.
				vm.mem.WriteUint8(mem.HdrHostCall, 0)
				if vm.goCallLeft == goCallMade {
					// Made in place (GoCall): the call throws or suspends the run.
					err, vm.goCallLeft, vm.goCallErr = vm.goCallErr, goCallNone, nil
				} else {
					err = vm.hostCall(frame, funcIdx, pc, vm.mem.ReadUint32(mem.HdrScratch0), vm.mem.ReadUint64(mem.HdrScratch1), false)
				}
				if err == nil && (vm.suspendKind == suspendNone || frame != termFrame) {
					off = load.HandoffNext(code)
					continue
				}
				saved = vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc))
			} else if saved = vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc)); mark == 0 || mark == mem.HostCallAsync || mark == mem.HostCallGen {
				if vm.profiling {
					vm.profSample(nil, 0, false)
				}
				// The step allocates, as the bytecode tier does: collect first. Not at an async call's
				// or a generator resume's end handed to Go (acct), whose value its charge frame holds
				// until Go takes it.
				if acct := vm.takeAsyncCall(); acct != 0 {
					if vm.mem.HeapPressure() {
						vm.mem.DeferPacing()
					}
					next, err = vm.asyncCallOp(frame, funcIdx, pc, acct)
				} else if acct := vm.takeGenCall(); acct != 0 {
					if vm.mem.HeapPressure() {
						vm.mem.DeferPacing()
					}
					next, err = vm.genCallOp(frame, funcIdx, pc, acct)
				} else {
					vm.collectAtExit()
					next, v, err = vm.genBodyOp(frame, funcIdx, pc)
				}
			} else {
				vm.mem.WriteUint8(mem.HdrHostCall, 0)
				vm.collectAtExit()
				next, v, err = vm.genBodyOp(frame, funcIdx, pc)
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
				if frame == termFrame {
					vm.nat.PopExit(saved)
					return v, nil
				}
				if acct := vm.asyncCharge(frame, funcIdx); acct != 0 {
					// A return Go stepped in an async call's first segment ends the call here.
					f, fi, o, herr := vm.asyncEnd(frame, frame, funcIdx, acct, v, false)
					vm.nat.PopExit(saved)
					if herr != nil {
						vm.abandonAsync(termFrame, f, fi)
						return value.Undefined, herr
					}
					frame, funcIdx, off = f, fi, o
				} else {
					vm.nat.PopExit(saved)
					frame, funcIdx, off = vm.nativeReturn(frame, funcIdx, v)
				}
				fn = vm.nat.Fns[funcIdx]
			case next == stepParked:
				// A park Go stepped in a generator's body machine code resumed ends the resume here.
				f, fi, o, herr := vm.genCallEnd(frame, vm.asyncCharge(frame, funcIdx), v, false)
				vm.nat.PopExit(saved)
				if herr != nil {
					vm.abandonAsync(termFrame, f, fi)
					return value.Undefined, herr
				}
				frame, funcIdx, off = f, fi, o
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
// makes it, in the trampoline (load.HostHook), which cleared the mark. Machine code made the call in
// place (GoCall) unless a state the slow way is for held: a call made there whose outcome does not
// resume the code (a throw or a park) goes to the driver (vm.run.out); any other is hostExit's.
func (vm *VM) HostExit(h *load.HostHook) {
	if vm.goCallLeft == goCallNone {
		vm.hostExit(h)
		return
	}
	vm.goCallLeft = goCallNone
	err := vm.goCallErr
	vm.goCallErr = nil
	cur := vm.mem.ReadUint64(mem.HdrCurrent)
	frame := mem.Ref(uint32(cur))
	funcIdx := int(uint32(cur >> 32))
	if vm.t2 != nil {
		funcIdx, _, _ = vm.enterInline(frame, funcIdx, int(load.HandoffNext(h.Code)))
	}
	vm.hostOut(h, frame, funcIdx, load.HandoffPC(h.Code), err)
}

// What a fast variant's call did (GoCall): answered it, declined it (the variant did or a state the
// slow way is for holds), or answered it with the run to suspend, which the call's exit does, the
// answer in the call's destination.
const (
	fastAnswered uint8 = iota
	fastDeclined
	fastExitOwed
)

// fastLive is a fast variant's call in flight (GoCall), for the machine-code entry a panic out of the
// variant unwinds to (enterCaught): its activation, its exit's code, the collection hold it found
// (depth, lifted) and what its return restores, with the host call bookkeeping past saves once a call
// back into the VM made it (flushed, makeHost).
type fastLive struct {
	live, flushed    bool
	depth, lifted    int
	cur, code, sp    uint64
	saves, realmMark int
	mid              int
}

// fastRestore undoes what a fast variant's call back into the VM left (record l): its host call
// bookkeeping, the stack top, the running activation and its module.
func (vm *VM) fastRestore(l *fastLive) {
	if l.flushed && len(vm.hostSaves) > l.saves {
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

// fastFlushed is GoCall's end of a call that made its bookkeeping (flushed), which it undoes, and what
// the call did, did: an answer with the run to suspend is left to the call's exit, the answer in the
// call's destination.
func (vm *VM) fastFlushed(l *fastLive, did uint8, res value.Value, ops uint64) uint8 {
	vm.fastRestore(l)
	if did == fastAnswered && vm.suspendKind != suspendNone && mem.Ref(uint32(l.cur)) == vm.run.term {
		base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
		*(*value.Value)(unsafe.Add(base, uintptr(uint32(l.cur))+mem.FrameHeaderSize+uintptr(uint16(ops))*mem.SlotSize)) = res
		return fastExitOwed
	}
	return did
}

// enterCaught runs enter, a machine-code entry at the innermost lowered depth, catching a panic out
// of a fast variant's call the code makes (fastLive): the call is left made, throwing what
// SetFastPanic makes of the panic, as GoCall's return would have left it, and the code is the call's
// exit's. The record of a call in flight above it (a call the variant made back into the VM
// entered this one) is kept while this entry's code makes calls of its own.
//
// An entry catches where that is cheaper than each call catching its own (fastGuarded): an entry after
// an exit (the driver's) always, a call's entry from Go (callIn, enterNative) once its callee was seen
// to make such calls (fastArm), and a job drain's never, its state where a panic unwinds not the
// driver's to resume. The entry that catches is the innermost lowered one (fastCatchAt).
func (vm *VM) enterCaught(enter func() uint64) (code uint64) {
	at, args := vm.fastCatchAt, len(vm.goArgs)
	vm.fastCatchAt = vm.loweredDepth + 1
	nested := vm.fastNest()
	defer func() {
		if vm.fast.live && vm.fastPanic != nil {
			if p := recover(); p != nil {
				vm.goArgs = vm.goArgs[:args]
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
// variant made back into the VM entered it), which the calls its code makes replace, its bookkeeping
// made first (flushHost), and reports whether there was one; fastUnnest takes it back at the entry's
// end.
func (vm *VM) fastNest() bool {
	if !vm.fast.live {
		return false
	}
	vm.fastStash()
	return true
}

// fastStash is fastNest's keeping of a record in flight. Not inlined, fastNest is, into every entry.
//
//go:noinline
func (vm *VM) fastStash() {
	vm.flushHost()
	vm.fastOuter = append(vm.fastOuter, vm.fast)
	vm.fast.live = false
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
// and is p.
func (vm *VM) fastGuarded(f FastHostFunc, this value.Value, args []value.Value) (res value.Value, ok bool, p any) {
	vm.armFast()
	defer func() {
		if p = recover(); p != nil {
			res, ok = value.Value{}, false
		}
	}()
	res, ok = f(this, args)
	return
}

// endFast ends the hold on collection fast variant call l took, and what a panic the variant
// recovered left begun past it once it called back into the VM.
func (vm *VM) endFast(l *fastLive) {
	if l.flushed && vm.hostCallDepth != l.depth+1 {
		vm.unwindFast(l)
	}
	vm.hostCallDepth = l.depth
}

//go:noinline
func (vm *VM) unwindFast(l *fastLive) {
	vm.unwindHost(&hostEntry{l.depth, l.lifted, vm.foundSince(l.saves)})
}

// fastPanicked is enterCaught's catch of p: the fast variant's call is left made, throwing.
func (vm *VM) fastPanicked(p any) uint64 {
	l := &vm.fast
	l.live = false
	vm.endFast(l)
	vm.pendHost.set = false
	vm.fastRestore(l)
	vm.mem.WriteUint8(mem.HdrHostCall, 0)
	vm.goCallLeft = goCallNone
	vm.hostOut(&vm.hook, mem.Ref(uint32(l.cur)), int(uint32(l.cur>>32)), load.HandoffPC(l.code), vm.fastPanic(p))
	return l.code
}

// What a call jitcore's handGoCall made in place leaves its exit (goCallLeft): nothing (it made no
// call, for a state the exit's slow way is for), or the exit of the call made, which throws goCallErr
// or, with none, suspends the run.
const (
	goCallNone uint8 = iota
	goCallMade
)

// GoCall is jitcore.GoCallee's: a host function's call machine code makes in place (jitcore's
// handGoCall), code the exit's code, the answer where the code reads it (goCallAnswer). Where it makes
// none, a call instruction's call is left to the call's exit, its function cell and operands where
// the exit reads them, and any other instruction (jitcore.GoCallLayouts) hands off.
// A call made that throws or suspends the run is the exit's to end. Either way it sets the host call
// mark. The call has no new.target of a host constructor it runs under, as callHost's.
func (vm *VM) GoCall(base unsafe.Pointer, code uint64, at uintptr) (unsafe.Pointer, bool, uintptr) {
	ops, top, nt := *(*uint64)(unsafe.Add(base, mem.HdrScratch1)), len(vm.goArgs), vm.hostNewTarget
	idx := int(*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) >> 32)
	var fn *shared.Fn
	if vm.t2 != nil && idx < len(vm.nat.Fns) {
		fn = vm.nat.Fns[idx]
	}
	vm.hostNewTarget = value.Undefined
	// A call from a template run on the frames of an inlined body is the callee's.
	var root uint64
	var inlined bool
	if vm.t2 != nil {
		frame := mem.Ref(uint32(*(*uint64)(unsafe.Add(base, mem.HdrCurrent))))
		_, root, inlined = vm.enterInline(frame, idx, int(load.HandoffNext(code)))
	}
	base, ok := vm.goCall(base, code, ops)
	if inlined {
		*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = root
	}
	vm.goArgs, vm.hostNewTarget = vm.goArgs[:top], nt
	if !ok && (ops&jitcore.GoCallLayouts == 0 || vm.goCallLeft == goCallMade) {
		*(*uint8)(unsafe.Add(base, mem.HdrHostCall)) = 1
	}
	// A call back into the VM may have installed newer code for the running function, which holds
	// this code at the same offsets. The code goes on in it: a kernel's call takes its record's
	// resume offset against the code the native table names, so none may run on in older code.
	var moved uintptr
	if fn != nil && vm.nat.Fns[idx] != fn && at-uintptr(fn.Code.EntryAddr()) < uintptr(fn.Code.MappedBytes()) {
		moved = uintptr(vm.nat.Fns[idx].Code.EntryAddr() - fn.Code.EntryAddr())
	}
	return base, ok, moved
}

// goCall is GoCall's call. A function with a fast variant has it make a call, and its HostFunc where
// it declines (goHost); a construct is the HostFunc's (goConstruct). A read's [[Get]] of a Proxy or
// an intercepted object is goProxyGet's.
func (vm *VM) goCall(base unsafe.Pointer, code, ops uint64) (unsafe.Pointer, bool) {
	if ops&jitcore.GoCallProxy != 0 {
		return vm.goProxyGet(base, code, ops)
	}
	cell := *(*uint32)(unsafe.Add(base, mem.HdrScratch0))
	hostIdx := *(*uint32)(unsafe.Add(base, uintptr(cell)+mem.CellHeaderSize+value.FuncTargetOff))
	if hostIdx >= uint32(len(vm.hostFuncs)) || *(*uint8)(unsafe.Add(base, mem.HdrRealmID)) != vm.realmID || vm.pendHost.set ||
		vm.profiling || ZZBaselineStepHook != nil {
		if vm.census != nil {
			vm.censusWhy = "pending"
		}
		return base, false
	}
	cur := *(*uint64)(unsafe.Add(base, mem.HdrCurrent))
	var censusKey string
	if vm.census != nil {
		censusKey = "GOCALL " + vm.censusKey(mem.Ref(uint32(cur)), int(cur>>32), load.HandoffPC(code))
	}
	b, c := uintptr(uint16(ops>>16)), uint16(ops>>32)
	construct, forward := ops&jitcore.GoCallConstruct != 0, ops&jitcore.GoCallForward != 0
	win := unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize)
	var this value.Value
	var args []value.Value
	switch {
	case forward:
		// The arguments may lie in the list's elements or past the stack top, which the call may
		// change: the call reads a copy, as CreateListFromArrayLike's.
		this = *(*value.Value)(unsafe.Add(base, uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))+mem.FrameHeaderSize))
		if c != 0 {
			n := len(vm.goArgs)
			from := unsafe.Add(base, uintptr(*(*uint64)(unsafe.Add(base, mem.HdrScratch2))))
			vm.goArgs = append(vm.goArgs, unsafe.Slice((*value.Value)(from), c)...)
			args = vm.goArgs[n:len(vm.goArgs):len(vm.goArgs)]
		}
	case c != 0:
		args = (*[1 << 16]value.Value)(unsafe.Add(win, (b+2)*mem.SlotSize))[:c:c]
	}
	if !forward && !construct {
		this = *(*value.Value)(unsafe.Add(win, b*mem.SlotSize))
	}
	p := &vm.pendHost
	if f := vm.hostFast[hostIdx]; f != nil && !construct {
		p.set, p.how = true, pendFast
		// Under an entry that catches a panic out of the call (fastCatchAt), the call's record is the
		// entry's to read; under any other, the call catches its own (fastGuarded).
		l, armed := &vm.fast, vm.fastCatchAt == vm.loweredDepth+1
		l.live, l.flushed, l.cur, l.code, l.depth = true, false, cur, code, vm.hostCallDepth
		l.lifted = vm.hostLifted
		l.sp, l.realmMark, l.mid = *(*uint64)(unsafe.Add(base, mem.HdrStackSP)), len(vm.realmSaves), vm.curMid
		outer := len(vm.fastOuter)
		vm.hostCallDepth++
		var res value.Value
		var ok bool
		var panicked any
		if armed || vm.fastPanic == nil {
			res, ok = f(this, args)
		} else {
			res, ok, panicked = vm.fastGuarded(f, this, args)
		}
		if len(vm.fastOuter) > outer {
			// A panic the variant recovered skipped the fastUnnest of an entry it made, whose stash is
			// this call's record.
			vm.fast, vm.fastOuter = vm.fastOuter[outer], vm.fastOuter[:outer]
		}
		vm.endFast(l)
		p.set, l.live = false, false
		did := fastDeclined
		if ok {
			did = fastAnswered
		}
		if l.flushed {
			did = vm.fastFlushed(l, did, res, ops)
		}
		base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
		switch {
		case did == fastAnswered:
			vm.countGoCall(censusKey)
			goCallAnswer(base, ops, res)
			return base, true
		case did == fastExitOwed:
			vm.countGoCall(censusKey)
			vm.goCallLeft = goCallMade
			return base, false
		case panicked != nil:
			vm.countGoCall(censusKey)
			vm.goCallLeft, vm.goCallErr = goCallMade, vm.fastPanic(panicked)
			return base, false
		}
		// Declined: the HostFunc makes the call, its arguments where they were.
		win = unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize)
		if c != 0 && !forward {
			args = (*[1 << 16]value.Value)(unsafe.Add(win, (b+2)*mem.SlotSize))[:c:c]
		}
	}
	fn := vm.hostFuncs[hostIdx]
	if fn == nil || construct && !vm.hostConstructable(cell) || vm.realmsByGlobal != nil && !vm.sameRealmHostCell(cell) {
		if vm.census != nil {
			vm.censusWhy = vm.goCallRefusal(cell, construct)
		}
		return base, false
	}
	return vm.goHost(base, code, ops, cur, censusKey, fn, cell, this, args)
}

// goProxyGet is GoCall's [[Get]] for a read whose prototype walk reached a Proxy or an intercepted
// object (jitcore.GoCallProxy), the level's ref and the key's in mem.HdrScratch2: that level's
// [[Get]] with the receiver in slot b, as readMember's at the level. It is made as a host call of no
// function (goHost): V8 shows no frame of its own for a trap's call, nor for an interceptor's.
func (vm *VM) goProxyGet(base unsafe.Pointer, code, ops uint64) (unsafe.Pointer, bool) {
	if *(*uint8)(unsafe.Add(base, mem.HdrRealmID)) != vm.realmID || vm.pendHost.set || vm.profiling || ZZBaselineStepHook != nil {
		if vm.census != nil {
			vm.censusWhy = "pending"
		}
		return base, false
	}
	cur := *(*uint64)(unsafe.Add(base, mem.HdrCurrent))
	var censusKey string
	if vm.census != nil {
		censusKey = "GOCALL " + vm.censusKey(mem.Ref(uint32(cur)), int(cur>>32), load.HandoffPC(code))
	}
	parts := *(*uint64)(unsafe.Add(base, mem.HdrScratch2))
	recv := *(*value.Value)(unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize+uintptr(uint16(ops>>16))*mem.SlotSize))
	n := len(vm.goArgs)
	vm.goArgs = append(vm.goArgs, vm.refValue(uint32(parts)), vm.keyValue(uint32(parts>>32)))
	return vm.goHost(base, code, ops, cur, censusKey, proxyLevelGet, 0, recv, vm.goArgs[n:len(vm.goArgs):len(vm.goArgs)])
}

// proxyLevelGet is the HostFunc goProxyGet makes: [[Get]] of the key args[1] on the Proxy or
// intercepted object args[0], receiver recv.
func proxyLevelGet(vm *VM, recv value.Value, args []value.Value) (value.Value, error) {
	t, h, _ := vm.proxyParts(args[0].Ref())
	return vm.proxyGet(t, h, args[1].Ref(), recv)
}

// goHost makes in place GoCall's call of fn, the host function of cell (0 for none), with this and
// args, a construct's when ops says so. It is made as the exit's slow way (hostExit) would make it, in
// its caller's module, where the step needs nothing else: no new.target staged, no collection due, no
// host activation right above another (enterHostActivation's charge); for any other it makes no call.
// Its bookkeeping waits until something reads it (pendingHost).
func (vm *VM) goHost(base unsafe.Pointer, code, ops, cur uint64, censusKey string, fn HostFunc, cell uint32, this value.Value, args []value.Value) (unsafe.Pointer, bool) {
	construct := ops&jitcore.GoCallConstruct != 0
	funcIdx, mid := uint32(cur>>32), vm.curMid
	sp, depth := *(*uint64)(unsafe.Add(base, mem.HdrStackSP)), vm.hostCallDepth
	if vm.pendingNewTarget.Kind != value.KindUndefined || depth != 0 && uintptr(sp)-vm.mem.StackBase() <= vm.hostFrameMark ||
		depth == vm.hostLifted && *(*uint64)(unsafe.Add(base, mem.HdrHeapNext)) != vm.pressureSeen && vm.pressureAt(base) {
		if vm.census != nil {
			vm.censusWhy = vm.goHostRefusal(sp, depth)
		}
		return base, false
	}
	p := &vm.pendHost
	p.set, p.how, p.frame, p.idx, p.ip, p.cell, p.mid, p.realm, p.sp = true, pendLazy, mem.Ref(uint32(cur)), int(funcIdx), load.HandoffPC(code), cell, mid, len(vm.realmSaves), sp
	p.this, p.ctor = this, construct
	vm.idxMemoOK = false
	*(*uint64)(unsafe.Add(base, mem.HdrIdxFreeProto)) = 0
	saves := len(vm.hostSaves)
	if fmid := int(vm.fnRefMid(funcIdx)); fmid != mid {
		vm.useModule(fmid)
	}
	lifted := vm.hostLifted
	vm.hostCallDepth = depth + 1
	var res value.Value
	var err error
	if construct {
		ctor := *(*value.Value)(unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize+(uintptr(uint16(ops>>16))+1)*mem.SlotSize))
		res, err = vm.goConstruct(fn, ctor, cell, args)
	} else {
		res, err = fn(vm, this, args)
	}
	if vm.hostCallDepth != depth+1 {
		vm.unwindGoHost(depth, lifted, saves)
	}
	vm.hostCallDepth = depth
	if len(vm.hostSaves) > saves {
		base = vm.goCallFlushed(saves)
	} else {
		if p.how == pendLazyAwake {
			vm.hostFrameMark, vm.hostCell, vm.hostActs = p.markOld, p.cellOld, vm.hostActs[:p.actsOld]
			vm.mem.WriteUint64(mem.HdrStackSP, p.sp)
		}
		base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
		if vm.curMid != mid {
			vm.useModule(mid)
		}
	}
	p.set = false
	vm.countGoCall(censusKey)
	cur = *(*uint64)(unsafe.Add(base, mem.HdrCurrent))
	if err != nil || vm.suspendKind != suspendNone && mem.Ref(uint32(cur)) == vm.run.term {
		if err == nil {
			*(*value.Value)(unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize+uintptr(uint16(ops))*mem.SlotSize)) = res
		}
		vm.goCallLeft, vm.goCallErr = goCallMade, err
		return base, false
	}
	goCallAnswer(base, ops, res)
	if construct && !res.IsObjectLike() {
		// The construct's code takes a primitive's instance from slot b.
		*(*value.Value)(unsafe.Add(base, uintptr(uint32(cur))+mem.FrameHeaderSize+uintptr(uint16(ops>>16))*mem.SlotSize)) = res
	}
	return base, true
}

// unwindGoHost is unwindHost for goHost's call at depth, which found the hold lifted and saves host
// saves.
//
//go:noinline
func (vm *VM) unwindGoHost(depth, lifted, saves int) {
	vm.unwindHost(&hostEntry{depth, lifted, vm.foundSince(saves)})
}

// foundSince is what a pending host call that found saves host saves found of what only JS changes:
// what its bookkeeping, which its first entry into JS makes, found (makeHost); with none made, it ran
// no JS.
func (vm *VM) foundSince(saves int) hostFound {
	if len(vm.hostSaves) > saves {
		return vm.hostSaves[saves].found
	}
	return vm.hostFound()
}

// goCallAnswer leaves the answer of a call GoCall made where the code reads it: a read's (a getter's,
// a proxy's [[Get]]) in its destination, slot a, any other's in the out slot.
func goCallAnswer(base unsafe.Pointer, ops uint64, res value.Value) {
	at := uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))
	if ops&(jitcore.GoCallGetter|jitcore.GoCallProxy) != 0 {
		at = uintptr(uint32(*(*uint64)(unsafe.Add(base, mem.HdrCurrent)))) + uintptr(uint16(ops))*mem.SlotSize
	}
	*(*value.Value)(unsafe.Add(base, at+mem.FrameHeaderSize)) = res
}

// goConstruct is construct's for the host constructor fn of cell, which GoCall makes in place: this
// made of ctor's prototype unless the constructor makes its own, ctor new.target, and the object
// the call returns in place of this.
func (vm *VM) goConstruct(fn HostFunc, ctor value.Value, cell uint32, args []value.Value) (value.Value, error) {
	var this value.Value
	if !vm.hostSelfCreatesThis(cell) {
		var err error
		if this, err = vm.ordinaryCreateFromConstructor(ctor, ctor); err != nil {
			return value.Undefined, err
		}
	}
	locals := vm.PushHostLocal(this)
	vm.hostNewTarget = ctor
	res, err := fn(vm, this, args)
	vm.hostNewTarget = value.Undefined
	vm.TruncateHostLocals(locals)
	if err != nil || res.IsObjectLike() {
		return res, err
	}
	return this, nil
}

// goCallFlushed ends what a lazy call GoCall made left once its bookkeeping was flushed (makeHost):
// the call's own save, the first past n, and every one above it that a panic or a throw left behind go,
// and what it replaced comes back: the stack top, the running activation and module, the realm
// switches, the frame mark and the function cell. It returns the arena's base, which the call may have
// moved.
func (vm *VM) goCallFlushed(n int) unsafe.Pointer {
	s := vm.hostSaves[n]
	vm.endHost(n)
	vm.realmSaveRelease(s.realmMark)
	vm.hostFrameMark, vm.hostCell, vm.hostActs = s.markOld, s.cellOld, vm.hostActs[:s.actsOld]
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = s.sp
	*(*uint64)(unsafe.Add(base, mem.HdrCurrent)) = s.cur
	if vm.curMid != s.mid {
		vm.useModule(s.mid)
	}
	return base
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
	code := h.Code
	// A call from a template run on the frames of an inlined body is the callee's.
	if vm.t2 != nil {
		funcIdx, _, _ = vm.enterInline(frame, funcIdx, int(load.HandoffNext(code)))
	}
	// The driver's module is its activation's (driveNativeExits switches it only where HdrCurrent
	// names another): a resume gives it back. A throw or a park leaves the call's for the driver.
	drvMid, mid := vm.curMid, int(vm.fnRefMid(uint32(funcIdx)))
	if mid != drvMid {
		vm.useModule(mid)
	}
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
// returns); any other throw propagates out (the error). The first segment of an async call machine
// code made (asyncBoundaryOf) is a segment of its own, over the handlers above its floor: a throw
// nothing there catches rejects the call's promise, and its caller resumes (asyncCatch).
func (vm *VM) nativeCatch(e error, termFrame, frame mem.Ref, funcIdx int, hbase uint32, pc int) (mem.Ref, int, int, error) {
	var te *ThrownError
	if errors.As(e, &te) {
		vm.noteThrow(te, uint32(funcIdx), int32(pc))
	}
	h, hi, acct := vm.asyncBoundaryOf(termFrame, frame, funcIdx)
	segTerm, segBase := termFrame, hbase
	if acct != 0 {
		segTerm, segBase = h, vm.asyncFloor(acct)
	}
	for {
		cf, cfi, landing, caught, rerr := vm.executorCatch(e, segTerm, frame, funcIdx, segBase, pc)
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
	rf, rfi, resume, handled, herr := vm.loweredLocalCatch(e, segTerm, frame, funcIdx, segBase, pc,
		func(f mem.Ref, fi int) (mem.Ref, int, int) { return vm.walkCallRecord(f, vm.nat.Fns[fi].NumRegs) })
	if !handled {
		if acct != 0 && vm.genCall(acct) && errors.As(herr, &te) {
			return vm.genCatch(herr, termFrame, frame, hbase, acct)
		}
		if acct != 0 {
			return vm.asyncCatch(herr, termFrame, frame, funcIdx, h, hi, acct)
		}
		if vm.promiseHooksOn && vm.curGen != 0 {
			vm.noteGenThrow(termFrame, frame, uint32(funcIdx), int32(pc), func(f mem.Ref, fn uint32) (mem.Ref, uint32, int32) {
				c, cf, off := vm.walkCallRecord(f, vm.nat.Fns[fn].NumRegs)
				return c, uint32(cf), int32(vm.nativePCAt(cf, off))
			})
		}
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
		switch {
		case !vm.mem.HeapPressure():
		case vm.hostCallDepth == vm.hostLifted:
			vm.collectAtHostCall(frame, funcIdx, pc)
		default:
			vm.mem.DeferPacing()
		}
		if ZZBaselineStepHook != nil {
			if ZZPacingHandoffHook != nil && coreout.Out(uint32(vm.mem.ReadUint64(mem.HdrCoreOut))) == coreout.OutRoom {
				ZZPacingHandoffHook()
			}
			ZZBaselineStepHook(bytecode.OpCall)
		}
	}
	a, b, c := uint16(ops), uint16(ops>>16), uint16(ops>>32)
	sp, realmMark := vm.mem.ReadUint64(mem.HdrStackSP), len(vm.realmSaves)
	vm.flushHost()
	saves := len(vm.hostSaves)
	p := &vm.pendHost
	p.set, p.how, p.frame, p.idx, p.ip = true, pendEager, frame, funcIdx, pc
	if parked {
		p.how = pendParked
	}
	err := vm.callHost(frame, a, b, c, cell)
	p.set = false
	if len(vm.hostSaves) > saves {
		vm.endHost(saves)
	}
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
	case fn.IsGenerator && !fn.IsAsync:
		if fn.EnvRole == bytecode.EnvNone && rid != realmNoDirect {
			flags |= mem.FnTabFlagGen
		}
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
	if c := f.ColdOffs; len(c) > 0 && int32(off) >= c[0] {
		i, _ := slices.BinarySearch(c, int32(off)+1)
		if pc := f.ColdPCs[i-1]; pc >= 0 {
			return int(pc) // a cold part, in an island
		}
	}
	i, _ := slices.BinarySearch(f.Offsets, int32(off)+1)
	return i - 1
}
