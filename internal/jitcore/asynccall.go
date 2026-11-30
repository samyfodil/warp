package jitcore

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An async function's call from machine code (handAsyncCall, handCall's arm for a callee whose native
// table entry flags mem.FnTabFlagAsync). The frame that charges the body's activation to the call stack
// keeps, in slots of numbers (a collection walks them as such), what the kernel needs once the body
// parks, returns or exits, and what the driver needs when the call ends in Go; its last slot is a value,
// the body's await operand or result when Go settles the call. Each name is its slot's payload offset
// from the frame's ref.
const (
	// AsyncCallLink: the return address the code that entered the caller's activation left, which
	// the kernel's own call into the body replaces until the call ends.
	AsyncCallLink = mem.FrameHeaderSize + 0*mem.SlotSize + 8
	// AsyncCallResume: the call site's resume address.
	AsyncCallResume = mem.FrameHeaderSize + 1*mem.SlotSize + 8
	// AsyncCallCaller: HdrCurrent at the call, the caller's activation.
	AsyncCallCaller = mem.FrameHeaderSize + 2*mem.SlotSize + 8
	// AsyncCallReact: the reaction the body's first await parks with (value.ReactAsync), which names
	// the generator and the result promise.
	AsyncCallReact = mem.FrameHeaderSize + 3*mem.SlotSize + 8
	// AsyncCallHSP and AsyncCallHStack: the caller's handler stack, HdrHandlerSP's word and
	// HdrHandlerStack's ref, with the running realm's number in the high half.
	AsyncCallHSP    = mem.FrameHeaderSize + 4*mem.SlotSize + 8
	AsyncCallHStack = mem.FrameHeaderSize + 5*mem.SlotSize + 8
	// AsyncCallPrev: the frame register the kernel replaces (arm64 R26, amd64 R15), the ref of the
	// frame of the call the body runs in when it is one.
	AsyncCallPrev = mem.FrameHeaderSize + 6*mem.SlotSize + 8
	// AsyncCallEntry: HdrCurrent at the body's entry, its heap frame and the function's flat id.
	AsyncCallEntry = mem.FrameHeaderSize + 7*mem.SlotSize + 8
	// AsyncCallCode: the exit code the body's code left with.
	AsyncCallCode = mem.FrameHeaderSize + 8*mem.SlotSize + 8
	// AsyncCallCurrent: HdrCurrent at the body's exit when it exited (the exit's activation), else 0:
	// it parked at an await or returned, which the generator's state says, at its entry frame.
	AsyncCallCurrent = mem.FrameHeaderSize + 9*mem.SlotSize + 8
	// AsyncCallHostCall, AsyncCallScratch0 and AsyncCallScratch1: the exit's host-call mark and the
	// scratch words it leaves with it.
	AsyncCallHostCall = mem.FrameHeaderSize + 10*mem.SlotSize + 8
	AsyncCallScratch0 = mem.FrameHeaderSize + 11*mem.SlotSize + 8
	AsyncCallScratch1 = mem.FrameHeaderSize + 12*mem.SlotSize + 8
	// AsyncCallResult: the operand of the await the body parked at, or its result (a value).
	AsyncCallResult = mem.FrameHeaderSize + 13*mem.SlotSize
	// AsyncCallSlots: the frame's slots.
	AsyncCallSlots = 14
)

// handAsyncCall's constants: the flags that name its callee, the cells it makes and their headers.
const (
	hkAsyncMask       = mem.FnTabFlagNoDirect | mem.FnTabFlagPy | mem.FnTabFlagArgc | mem.FnTabFlagRest | mem.FnTabFlagAsync
	hkAsyncFlags      = mem.FnTabFlagNoDirect | mem.FnTabFlagAsync
	hkAsyncTryBit     = 31
	hkAsyncAcct       = mem.FrameHeaderSize + AsyncCallSlots*mem.SlotSize
	hkAsyncAcctHeader = uint64(AsyncCallSlots) << 32
	hkGenTotal        = (mem.CellHeaderSize + value.GenBodySize + 7) &^ 7
	hkGenHeader       = uint64(value.TagGenerator) | hkGenTotal<<32
	hkAsyncHandlers   = 8
	hkHandlersTotal   = mem.CellHeaderSize + hkAsyncHandlers*value.HandlerRecSize
	hkHandlersHeader  = uint64(value.TagHandlers) | uint64(hkHandlersTotal)<<32
	hkFrameTag        = value.TagFrame
	hkAsyncCells      = hkGenTotal + hkExoObjTotal + hkPromTotal + hkReactTotal
	hkHostCallAsync   = mem.HostCallAsync
	hkACLink          = AsyncCallLink
	hkACResume        = AsyncCallResume
	hkACCaller        = AsyncCallCaller
	hkACReact         = AsyncCallReact
	hkACHSP           = AsyncCallHSP
	hkACHStack        = AsyncCallHStack
	hkACPrev          = AsyncCallPrev
	hkACEntry         = AsyncCallEntry
	hkACCode          = AsyncCallCode
	hkACCurrent       = AsyncCallCurrent
	hkACHostCall      = AsyncCallHostCall
	hkACScratch0      = AsyncCallScratch0
	hkACScratch1      = AsyncCallScratch1
	hkACResult        = AsyncCallResult
)

var (
	_ [mem.FnTabFlagAsyncTry - 1<<hkAsyncTryBit]struct{}
	_ [1<<hkAsyncTryBit - mem.FnTabFlagAsyncTry]struct{}
)
