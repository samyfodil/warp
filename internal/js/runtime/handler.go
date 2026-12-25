package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The handler stack's control words live in the machine-visible mem header: HdrHandlerSP packs
// {sp u32, cap u32}, HdrHandlerStack holds the records cell ref. Generated native code pushes/pops
// through them directly; these accessors are the Go-side door (single-threaded VM).
func (vm *VM) handlerSP() uint32 { return uint32(vm.mem.ReadUint64(mem.HdrHandlerSP)) }
func (vm *VM) setHandlerSP(sp uint32) {
	w := vm.mem.ReadUint64(mem.HdrHandlerSP)
	vm.mem.WriteUint64(mem.HdrHandlerSP, w&^uint64(0xFFFFFFFF)|uint64(sp))
}
func (vm *VM) handlerCap() uint32 { return uint32(vm.mem.ReadUint64(mem.HdrHandlerSP) >> 32) }
func (vm *VM) setHandlerCap(c uint32) {
	w := vm.mem.ReadUint64(mem.HdrHandlerSP)
	vm.mem.WriteUint64(mem.HdrHandlerSP, w&uint64(0xFFFFFFFF)|uint64(c)<<32)
}
func (vm *VM) handlerStack() uint32     { return uint32(vm.mem.ReadUint64(mem.HdrHandlerStack)) }
func (vm *VM) setHandlerStack(r uint32) { vm.mem.WriteUint64(mem.HdrHandlerStack, uint64(r)) }

// try/catch exception handlers. A try block installs a handler; handlers nest (within a function
// and across calls), so they form a stack. The stack lives entirely in mem — a TagHandlers cell
// of fixed-size records, grown by realloc — with the VM tracking only the depth (handlerSP), the
// way mem tracks stackSP. A throw is then a synchronous control transfer inside the single
// dispatch loop: it pops the innermost handler and unwinds the (also in-mem) call stack to it.
// A handler record locates the catch block to resume on a throw:
// The record format is exported from the value package (the inline push writes records with plain
// stores); these aliases keep the local names. handlerFinallyBit marks a FINALLY handler in the
// catch-reg field's high bit: it binds the completion kind into R[reg] (1=throw, 2=return) and the
// value into R[reg+1], and resumes the finally block (which re-raises the pending completion).
const (
	hdlrFrameOff    = value.HdlrFrameOff
	hdlrFuncOff     = value.HdlrFuncOff
	hdlrCatchPCOff  = value.HdlrCatchPCOff
	hdlrCatchRegOff = value.HdlrCatchRegOff
	handlerRecSize  = value.HandlerRecSize

	handlerFinallyBit = value.HandlerFinallyBit
)

// ensureHandlerCap makes room for at least n handler records, allocating the handler-stack cell
// on first use and reallocating (copying the live records) when it must grow. The cell is pinned
// — VM control state, not reachable from any JS value — and holds no heap refs, so the collector
// never traces it.
func (vm *VM) ensureHandlerCap(n uint32) error {
	if n <= vm.handlerCap() {
		return nil
	}
	newCap := max(vm.handlerCap()*2, n, 8)
	cell, err := vm.mem.Alloc(value.TagHandlers, newCap*handlerRecSize)
	if err != nil {
		return err
	}
	vm.mem.Pin(cell)
	if vm.handlerStack() != 0 {
		for j := uint32(0); j < vm.handlerSP()*4; j++ { // 4 u32 fields per live record
			vm.writeU32(cell, int(j)*4, vm.readU32(vm.handlerStack(), int(j)*4))
		}
		vm.mem.Unpin(vm.handlerStack())
		vm.heapProfFreed(mem.Ref(vm.handlerStack()))
		vm.mem.Free(vm.handlerStack())
	}
	vm.setHandlerStack(uint32(cell))
	vm.setHandlerCap(newCap)
	return nil
}

// pushHandler installs a handler for a try in frame/fn whose catch/finally block is at blockPC
// (entry-relative), binding into register reg. finally marks a FINALLY handler (see handlerFinallyBit).
func (vm *VM) pushHandler(frame mem.Ref, fn, blockPC, reg uint32, finally bool) error {
	if err := vm.ensureHandlerCap(vm.handlerSP() + 1); err != nil {
		return err
	}
	if finally {
		reg |= handlerFinallyBit
	}
	base := int(vm.handlerSP()) * handlerRecSize
	vm.writeU32(vm.handlerStack(), base+hdlrFrameOff, uint32(frame))
	vm.writeU32(vm.handlerStack(), base+hdlrFuncOff, fn)
	vm.writeU32(vm.handlerStack(), base+hdlrCatchPCOff, blockPC)
	vm.writeU32(vm.handlerStack(), base+hdlrCatchRegOff, reg)
	vm.setHandlerSP(vm.handlerSP() + 1)
	return nil
}

func (vm *VM) popHandler() {
	if vm.handlerSP() > 0 {
		vm.setHandlerSP(vm.handlerSP() - 1)
	}
}

// handlerFrameAt returns the frame a handler record was installed in (for the OpReturn cleanup
// that discards handlers a non-local exit — a return inside try — left behind).
func (vm *VM) handlerFrameAt(i uint32) uint32 {
	return vm.readU32(vm.handlerStack(), int(i)*handlerRecSize+hdlrFrameOff)
}

// handlerIsFinally reports whether handler record i is a finally handler.
func (vm *VM) handlerIsFinally(i uint32) bool {
	return vm.readU32(vm.handlerStack(), int(i)*handlerRecSize+hdlrCatchRegOff)&handlerFinallyBit != 0
}

// returnThroughFinally routes a `return v` out of frame through any finally that covers it: it pops
// the frame's handlers as it leaves them, and on the innermost finally records a return completion
// (kind 2, value v) and resumes that finally block — returning its (func, pc, true). With no finally
// in the frame it returns ok=false and the caller performs the actual return. This is the shared core
// of OpReturn and stepFrame's resume-return (gen.return running a generator's finally).
func (vm *VM) returnThroughFinally(frame mem.Ref, v value.Value) (hFunc, pc int, ok bool) {
	for vm.handlerSP() > 0 && vm.handlerFrameAt(vm.handlerSP()-1) == uint32(frame) {
		if vm.handlerIsFinally(vm.handlerSP() - 1) {
			rec := int(vm.handlerSP()-1) * handlerRecSize
			fn := vm.readU32(vm.handlerStack(), rec+hdlrFuncOff)
			finPC := vm.readU32(vm.handlerStack(), rec+hdlrCatchPCOff)
			reg := uint16(vm.readU32(vm.handlerStack(), rec+hdlrCatchRegOff) &^ handlerFinallyBit)
			vm.setHandlerSP(vm.handlerSP() - 1) // pop the finally handler; the finally block is not under it
			vm.setReg(frame, reg, value.Number(2))
			vm.setReg(frame, reg+1, v)
			hf := vm.protoRef(fn) // fn is a packed (module, index) ref; resolve in its own module
			return int(fn), int(hf.Entry) + int(finPC), true
		}
		vm.setHandlerSP(vm.handlerSP() - 1)
	}
	return 0, 0, false
}

// catchThrow delivers thrownVal to the innermost active handler at or above handlerBase. It pops
// that handler, unwinds the in-mem call stack from frame/fn down to the handler's frame (popping
// each callee frame via its call record), binds the value into the catch register, and returns the
// new execution state plus true. With no such handler it returns ok=false and the caller propagates
// the throw. handlerBase (a host→JS dispatch's starting handler depth) keeps a throw inside that
// dispatch from unwinding into handlers across the Go boundary; the top-level run passes 0.
//
// fn and the returned newFunc are PACKED (module, index) refs, and the unwound call records carry
// packed caller refs, so a throw unwinds correctly across an eval boundary (a main-program try
// catching an eval'd unit's throw). funcProtoOf resolves each in its own module; catchThrow does not
// switch the VM's current module — the caller does that from the returned ref.
// throwIP is the index (relative to the function's entry) of the instruction that threw in `frame`, or -1
// when the caller does not know it; it lets the unwinder close for-of fast-path regions the throw leaves.
func (vm *VM) catchThrow(thrownVal value.Value, frame mem.Ref, fn int, handlerBase uint32, throwIP int) (newFrame mem.Ref, newFunc, pc, entry, end int, ok bool) {
	if vm.handlerSP() <= handlerBase {
		return 0, 0, 0, 0, 0, false
	}
	vm.setHandlerSP(vm.handlerSP() - 1)
	base := int(vm.handlerSP()) * handlerRecSize
	hFrame := vm.readU32(vm.handlerStack(), base+hdlrFrameOff)
	hFunc := vm.readU32(vm.handlerStack(), base+hdlrFuncOff)
	catchPC := vm.readU32(vm.handlerStack(), base+hdlrCatchPCOff)
	reg := vm.readU32(vm.handlerStack(), base+hdlrCatchRegOff)
	ip := throwIP
	for frame != mem.Ref(hFrame) {
		// This frame is left entirely: close any for-of fast path it was inside, BEFORE it is popped
		// (the close reads its registers) and while its realm is still the running one.
		vm.closeFastForOfOnThrow(frame, uint32(fn), ip, -1, thrownVal)
		caller, retFunc, retPC, _ := vm.readCallRecord(frame, vm.protoRef(uint32(fn)).NumRegs)
		vm.popCalleeRealm(frame) // an unwound cross-realm activation restores its caller's realm too (10.2.1)
		vm.mem.PopFrame(frame)
		frame = caller
		fn = int(retFunc)
		ip = vm.callerCallIP(retFunc, retPC)
	}
	// The handler's own frame: the throw leaves a fast region there only if the catch lands OUTSIDE it.
	// A handler INSIDE one (a destructuring pattern's close, say) catches without leaving the loop.
	vm.closeFastForOfOnThrow(frame, uint32(fn), ip, int(catchPC)/bytecode.InstrSize, thrownVal)
	hf := vm.protoRef(hFunc)
	entry = int(hf.Entry)
	pc = entry + int(catchPC)
	end = entry + int(hf.Length)
	if reg&handlerFinallyBit != 0 {
		// A finally handler: record a throw completion (kind 1, value) and resume the finally block,
		// which re-raises it at its end (unless the finally itself completes abruptly).
		kindReg := uint16(reg &^ handlerFinallyBit)
		vm.setReg(frame, kindReg, value.Number(1))
		vm.setReg(frame, kindReg+1, thrownVal)
	} else {
		vm.setReg(frame, uint16(reg), thrownVal)
		vm.caughtThrow(thrownVal)
	}
	return frame, int(hFunc), pc, entry, end, true
}

// callerCallIP maps a call record's ABSOLUTE return pc to the index of the call instruction that made it,
// relative to the caller's entry -- the instruction the caller was executing when the callee threw.
func (vm *VM) callerCallIP(retFunc, retPC uint32) int {
	return (int(retPC)-int(vm.protoRef(retFunc).Entry))/bytecode.InstrSize - 1
}

// closeFastForOfOnThrow runs IteratorClose, with a THROW completion, for every for-of fast-path region
// (FuncProto.FastForOf) that a throw at instruction ip in frame f leaves.
//
// The fast path elides the array iterator and has no runtime handler, so an OpForOfFastClose covers the
// exits the compiler can see and this covers the one it cannot. Free until the sticky iterReturnDefined
// latch is set -- a `return` became reachable from an Array iterator after some loop's entry guard
// passed -- which essentially no real program does.
//
// catchIP >= 0 is the handler's own frame: a catch that lands inside the region does not leave the loop.
// A hole is a range where a static close already ran. A throw completion discards return()'s outcome, so
// only an engine fault (OOM) can come back from the close; it is dropped rather than replacing the
// throw already in flight, which the dispatch loop's catch sites have no way to carry.
//
// thrown stays rooted while return() runs JS, since a Go local is all that holds it.
func (vm *VM) closeFastForOfOnThrow(f mem.Ref, fnRef uint32, ip, catchIP int, thrown value.Value) {
	if !vm.iterReturnDefined || ip < 0 {
		return
	}
	for _, r := range vm.protoRef(fnRef).FastForOf() {
		if !r.Covers(uint32(ip)) {
			continue
		}
		if catchIP >= 0 && uint32(catchIP) >= r.Start && uint32(catchIP) < r.End {
			continue
		}
		idxSlot, srcSlot := r.Idx, r.Src
		vm.flushHost()
		savedFrame, savedFunc := vm.activeFrame, vm.activeFunc
		vm.activeFrame, vm.activeFunc = f, fnRef // return() runs as if called from the loop's frame
		vm.closeRoots = append(vm.closeRoots, thrown)
		vm.closeElidedForOfIterator(vm.getReg(f, srcSlot), vm.getReg(f, idxSlot).Number(), true)
		vm.closeRoots = vm.closeRoots[:len(vm.closeRoots)-1]
		vm.activeFrame, vm.activeFunc = savedFrame, savedFunc
	}
}

// closeNativeFastForOf is catchThrow's close walk for a native segment, run BEFORE its frames are
// popped: from the throwing frame (at bytecode instruction ip) down to stop, the handler's frame,
// whose catch at catchIP may land inside a region, or through termFrame when none catches.
func (vm *VM) closeNativeFastForOf(thrown value.Value, termFrame, frame mem.Ref, fnIdx, ip int, stop mem.Ref, catchIP int,
	callRecordOf func(mem.Ref, int) (mem.Ref, int, int)) {
	for vm.iterReturnDefined {
		c := -1
		if frame == stop {
			c = catchIP
		}
		vm.closeFastForOfOnThrow(frame, uint32(fnIdx), ip, c, thrown)
		if frame == stop || frame == termFrame {
			return
		}
		caller, callerFn, callerOff := callRecordOf(frame, fnIdx)
		frame, fnIdx, ip = caller, callerFn, vm.nativePCAt(callerFn, callerOff)
	}
}
