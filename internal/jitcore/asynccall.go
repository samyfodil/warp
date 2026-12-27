package jitcore

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An async function's call from machine code (handAsyncCall, handCall's arm for a callee whose native
// table entry flags mem.FnTabFlagAsync). The body is entered as a direct callee is, its exits served by
// whatever entered the caller's activation; its heap frame's call record is a sentinel naming its
// generator whose word1 is the ref of the frame that charges the activation to the call stack, which
// keeps, in slots of numbers (a collection walks them as such), what the call's end needs
// (handAsyncEnd, or Go's end of a body that throws); its last slot is a value, the body's await
// operand or result when Go settles the call. Each name is its slot's payload offset from the frame's
// ref.
const (
	// AsyncCallResume: the call site's resume address.
	AsyncCallResume = mem.FrameHeaderSize + 0*mem.SlotSize + 8
	// AsyncCallSite: the word1 a direct callee's record holds for the call (its resume's code offset,
	// dst in the high half), where Go continues the caller.
	AsyncCallSite = mem.FrameHeaderSize + 1*mem.SlotSize + 8
	// AsyncCallCaller: HdrCurrent at the call, the caller's activation.
	AsyncCallCaller = mem.FrameHeaderSize + 2*mem.SlotSize + 8
	// AsyncCallReact: the reaction the body's first await parks with (value.ReactAsync), which names
	// the generator and the result promise.
	AsyncCallReact = mem.FrameHeaderSize + 3*mem.SlotSize + 8
	// AsyncCallHSP and AsyncCallHStack: the caller's handler stack, HdrHandlerSP's word (the body's
	// handler floor when it runs on that stack) and HdrHandlerStack's ref, with the call's realm
	// number in bits 32-39 and AsyncCallSwapped when the body runs on a stack of its own.
	AsyncCallHSP    = mem.FrameHeaderSize + 4*mem.SlotSize + 8
	AsyncCallHStack = mem.FrameHeaderSize + 5*mem.SlotSize + 8
	// AsyncCallEntry: HdrCurrent at the body's entry, its heap frame and the function's flat id.
	AsyncCallEntry = mem.FrameHeaderSize + 6*mem.SlotSize + 8
	// AsyncCallCode: the end's code, 0 for a return, else the await's park.
	AsyncCallCode = mem.FrameHeaderSize + 7*mem.SlotSize + 8
	// AsyncCallResult: the operand of the await the body parked at, or its result (a value).
	AsyncCallResult = mem.FrameHeaderSize + 8*mem.SlotSize
	// AsyncCallSlots: the frame's slots.
	AsyncCallSlots = 9
	// AsyncCallSwapped marks AsyncCallHStack of a body that runs on its own handler stack (its code
	// has a try), made ahead by the call.
	AsyncCallSwapped = 1 << 63
)

// A generator's resume from machine code (handGenResume, docs/89) is an async call's twin: its
// charge frame keeps the same slots, with GenCallFlag in AsyncCallSite, the generator object in
// AsyncCallReact and, in a slot past them, the object the consumer reads the step from (GenCallOut).
// Its body always runs on its own handler stack (AsyncCallSwapped), and its yields and its return
// end the resume (handGenEnd).
const (
	// GenCallFlag marks AsyncCallSite of a generator's resume.
	GenCallFlag = 1 << 63
	// GenCallOut: the iterator result the end fills (the VM's scratch result of a for-of's step).
	GenCallOut = mem.FrameHeaderSize + 9*mem.SlotSize + 8
	// GenCallSlots: the frame's slots.
	GenCallSlots = 10
)

// handGenResume's and handGenEnd's constants: the charge frame, the native table entry's flag, the
// cells they read, the for-of table's word and the handoff's mark.
const (
	hkGenAcct         = mem.FrameHeaderSize + GenCallSlots*mem.SlotSize
	hkGenAcctHeader   = uint64(GenCallSlots) << 32
	hkGCOut           = GenCallOut
	hkFnTabFlagGen    = mem.FnTabFlagGen
	hkFnTabFlagGenBit = 29
	hkTagGenerator    = value.TagGenerator
	hkForOfGenNext    = mem.CellHeaderSize + 4*value.ForOfGenNextID
	hkHostCallGen     = mem.HostCallGen
	hkGenYieldStarBit = 31
	// A new iterator result object of the running realm (kbuild's newResult of value.ResultIter):
	// its size, header, and its shape's and keys' words in the realm block.
	hkResultIterTotal  = (mem.CellHeaderSize + value.ObjEntriesOff + 2*value.PropEntrySize + 7) &^ 7
	hkResultIterHeader = uint64(value.TagObject) | uint64(hkResultIterTotal)<<32
	hkResultIterShape  = mem.CellHeaderSize + 4*value.RealmResultSlot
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
	hkAsyncHandlerSP  = uint64(hkAsyncHandlers) << 32
	hkHandlersTotal   = mem.CellHeaderSize + hkAsyncHandlers*value.HandlerRecSize
	hkHandlersHeader  = uint64(value.TagHandlers) | uint64(hkHandlersTotal)<<32
	hkFrameTag        = value.TagFrame
	hkAsyncCells      = hkGenTotal + hkExoObjTotal + hkPromTotal + hkReactTotal
	hkHostCallAsync   = mem.HostCallAsync
	hkPinned          = mem.FlagPinned
	hkPinnedBit       = 1
	hkACResume        = AsyncCallResume
	hkACSite          = AsyncCallSite
	hkACCaller        = AsyncCallCaller
	hkACReact         = AsyncCallReact
	hkACHSP           = AsyncCallHSP
	hkACHStack        = AsyncCallHStack
	hkACEntry         = AsyncCallEntry
	hkACCode          = AsyncCallCode
	hkACResult        = AsyncCallResult
)

var (
	_ [mem.FnTabFlagAsyncTry - 1<<hkAsyncTryBit]struct{}
	_ [1<<hkAsyncTryBit - mem.FnTabFlagAsyncTry]struct{}
	_ [hkPinned - 1<<hkPinnedBit]struct{}
	_ [1<<hkPinnedBit - hkPinned]struct{}
	_ [hkFnTabFlagGen - 1<<hkFnTabFlagGenBit]struct{}
	_ [1<<hkFnTabFlagGenBit - hkFnTabFlagGen]struct{}
	// handGenStep zeroes the 80 bytes of the iterator result object it makes, the first layout's.
	_ [hkResultIterTotal - 80]struct{}
	_ [80 - hkResultIterTotal]struct{}
	_ [-value.ResultIter]struct{}
	_ [value.GenYieldStar - 1<<hkGenYieldStarBit]struct{}
	_ [1<<hkGenYieldStarBit - value.GenYieldStar]struct{}
)
