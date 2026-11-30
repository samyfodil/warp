package runtime

import (
	"fmt"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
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
	v, err := vm.driveNativeSegment(termFrame, frame, funcIdx, hbase, off, false, 0)
	if vm.realmID != rid {
		vm.adoptRealmAt(rid) // a throw out of code the call kernel switched realms in
	}
	return v, err
}

// driveNativeResume is driveNative for termFrame running funcIdx, whose code Go already entered at
// its start and which took exit code.
func (vm *VM) driveNativeResume(termFrame mem.Ref, funcIdx int, hbase uint32, code uint64) (value.Value, error) {
	return vm.driveNativeSegment(termFrame, termFrame, funcIdx, hbase, 0, true, code)
}

// driveNativeSegment brackets driveNativeExits with the driver's state: a pending exit code is the one
// the code at frame already took.
func (vm *VM) driveNativeSegment(termFrame, frame mem.Ref, funcIdx int, hbase uint32, off int, pending bool, code uint64) (value.Value, error) {
	vm.loweredDepth++ // native frames on the stack, which the collector walks through the exit stack
	savedMid, savedDrv := vm.curMid, vm.drvCur
	defer func() {
		vm.loweredDepth--
		vm.drvCur = savedDrv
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
			if vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
				vm.adoptKernelRealm()
			}
		}
		pending = false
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
			saved := vm.nat.PushHandoffExit(uint32(frame), funcIdx, int32(pc))
			var next uint32
			var v value.Value
			var err error
			if mark := vm.mem.ReadUint8(mem.HdrHostCall); mark == 0 || mark == mem.HostCallAsync {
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
				vm.collectAtExit()
				if vm.hostCallMark(code) {
					// A host function the call kernel did not finish: the common return goes straight back
					// to the code past the call.
					if err = vm.hostCallOp(frame, funcIdx, pc); err == nil && (vm.suspendKind == suspendNone || frame != termFrame) {
						vm.nat.PopExit(saved)
						off = load.HandoffNext(code)
						continue
					}
				} else {
					next, v, err = vm.baselineOp(frame, funcIdx, pc)
				}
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
// pool, and returns the exit code it stops with.
func (vm *VM) enterNativeCode(fn *shared.Fn, frame mem.Ref, off int) uint64 {
	arena := vm.mem.Bytes()
	return load.Enter(fn.Code, off, (*uint64)(unsafe.Pointer(&arena[frame+mem.Ref(mem.FrameHeaderSize)])), &arena[0],
		(*uint64)(unsafe.Pointer(&arena[vm.constBodyRef()])))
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

// hostCallMark clears the call kernel's host-call mark (mem.HdrHostCall), which a handoff of any
// instruction whose kernel enters the call kernel may carry, and reports whether this handoff, the
// one it marks, is a call instruction's, whose step hostCallOp may take.
func (vm *VM) hostCallMark(code uint64) bool {
	vm.mem.WriteUint8(mem.HdrHostCall, 0)
	return load.IsCallHandoff(code)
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
