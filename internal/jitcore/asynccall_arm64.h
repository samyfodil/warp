// handAsyncCall: handCall's arm for a callee whose native table entry flags FnTabFlagAsync, an
// async function of the running realm, called as makeAsync calls it with no Go (R3 the this slot,
// R5 the flat id, R6 the entry, R10 its flags, R14 the record's word1 handCall made): its heap frame
// (a zeroed window, the parameters, undefined for the missing ones, this as handCall binds it, the
// function, new.target undefined), its generator running, its handler stack made ahead when its code
// has a try (FnTabFlagAsyncTry), its result promise and the reaction its first await parks with, all
// bumped from the allocation buffer. The body is entered at its code's start as a direct callee is,
// R30 untouched: its activation charged to the call stack by a frame that keeps the call's state
// (jitcore.AsyncCall*), whose ref is its record's word1 next to the sentinel naming its generator.
// A body with a try runs on its own handler stack, any other on the caller's above its depth there.
// Its exits go to whatever entered the caller's activation, as a direct callee's do; its return and
// its awaits' parks end the call (handAsyncEnd). ITERSTEP's call (R9 bit 62), no promise protector,
// a primitive sloppy this, a full stack or buffer hand off.
TEXT ·handAsyncCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVD R14, const_hkScratch3(R1)
	MOVD $const_hkAsyncMask, R7
	AND  R7, R10, R7
	MOVD $const_hkAsyncFlags, R8
	CMP  R8, R7
	BNE  handoff
	TBNZ $62, R9, handoff
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  handoff
	MOVWU const_hkPromiseProto(R1), R7
	CBZ  R7, handoff
	// R12, R13: this.
	TBNZ $0, R10, thisraw
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BEQ  thisraw
	CMP  $const_hkKindFunction, R7
	BEQ  thisraw
	CMP  $const_hkKindUndef, R7
	BEQ  thisglob
	CMP  $const_hkKindNull, R7
	BNE  handoff
thisglob:
	MOVD $const_hkKindObject, R12
	MOVD const_hkGlobalVal(R1), R13
	B    room
thisraw:
	LDP  (R3), (R12, R13)
room:
	// R15: the heap frame's bytes, the code's frame; R14 every cell's; R8 the stack pointer, past
	// which the charge frame and the code's frame fit (chargeActivation's test).
	MOVWU const_hkFnTabFrame(R6), R15
	ADD  $const_hkAsyncCells, R15, R14
	TBZ  $const_hkAsyncTryBit, R10, notry
	ADD  $const_hkHandlersTotal, R14, R14
notry:
	MOVD const_hkStackSP(R1), R8
	ADD  $const_hkAsyncAcct, R8, R7
	ADD  R15, R7, R7
	MOVD const_hkStackLimit(R1), R11
	CMP  R11, R7
	BHI  handoff
	// R16: the heap frame, R19 its address.
	MOVD const_hkHeapNext(R1), R16
	ADD  R14, R16, R7
	MOVD const_hkHeapLimit(R1), R11
	CMP  R11, R7
	BHI  handoff
	MOVD R7, const_hkHeapNext(R1)
	ADD  R16, R1, R19
	MOVD $const_hkFrameTag, R7
	ORR  R15<<32, R7, R7
	MOVD R7, (R19)
	ADD  $const_hkCellHeader, R19, R11
	ADD  R15, R19, R14
	MOVD R11, R7
fzero:
	STP.P (ZR, ZR), 16(R7)
	CMP  R14, R7
	BLO  fzero
	// The supplied arguments up to the parameters, undefined for the missing ones.
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	CMP  R4, R7
	CSEL HI, R4, R7, R10
	ADD  $32, R3, R14
	MOVD R11, R7
	CBZ  R10, missing
args:
	LDP.P 16(R14), (R21, R22)
	STP.P (R21, R22), 16(R7)
	SUBS $1, R10, R10
	BNE  args
missing:
	MOVWU const_hkFnTabParams(R6), R10
	SUBS R4, R10, R10
	BLE  meta
	MOVD $const_hkKindUndef, R21
undef:
	STP.P (R21, ZR), 16(R7)
	SUBS $1, R10, R10
	BNE  undef
meta:
	// R10: the record, which the entry writes; this and the function past it.
	MOVWU const_hkFnTabMeta(R6), R10
	ADD  R10, R11, R10
	STP  (R12, R13), 16(R10)
	LDP  16(R3), (R21, R22)
	STP  (R21, R22), 32(R10)
	// new.target undefined, as suspendFrame writes it for a callee that reads it, where the frame
	// holds its slot.
	MOVWU const_hkFnTabMeta(R6), R7
	ADD  $(64+const_hkCellHeader), R7, R7
	CMP  R15, R7
	BHI  gen
	MOVD $const_hkKindUndef, R21
	STP  (R21, ZR), 48(R10)
gen:
	// R24: the generator, running the frame.
	ADD  R15, R16, R24
	ADD  R24, R1, R7
	MOVD $const_hkGenHeader, R21
	MOVD R21, (R7)
	MOVD $const_hkGenRunning, R21
	MOVD R21, 8(R7)
	LSL  $32, R5, R21
	MOVD R21, 16(R7)
	MOVD R16, 24(R7)
	MOVD ZR, 32(R7)
	ADD  $const_hkGenTotal, R24, R23
	// R25: the handler stack its first try pushes on, made ahead as enterGenHandlers makes it.
	MOVD ZR, R25
	MOVWU const_hkFnTabFlags(R6), R21
	TBZ  $const_hkAsyncTryBit, R21, prom
	MOVD R23, R25
	ADD  R25, R1, R7
	MOVD $const_hkHandlersHeader, R21
	MOVD R21, (R7)
	ADD  $const_hkCellHeader, R7, R7
	ADD  $(const_hkHandlersTotal-const_hkCellHeader), R7, R14
hzero:
	STP.P (ZR, ZR), 16(R7)
	CMP  R14, R7
	BLO  hzero
	ADD  $const_hkHandlersTotal, R23, R23
prom:
	// R13: the result promise's object, R14 its cell, as handPromiseThen makes a derived one.
	MOVD R23, R13
	ADD  $const_hkExoObjTotal, R13, R14
	ADD  R13, R1, R4
	MOVD $const_hkExoObjHeader, R7
	MOVD R7, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVWU const_hkPromiseProto(R1), R7
	MOVW R7, const_hkObjProto(R4)
	MOVW R14, const_hkObjInt(R4)
	ADD  R14, R1, R4
	MOVD $const_hkPromHeader, R7
	MOVD R7, (R4)
	LSL  $32, R13, R7
	STP  (ZR, R7), 8(R4)
	STP  (ZR, ZR), 24(R4)
	// R3: the reaction, of no source yet, settling the promise, resuming the generator, the
	// continuation data current.
	ADD  $const_hkPromTotal, R14, R3
	ADD  R3, R1, R4
	MOVD $const_hkReactHeader, R7
	MOVD R7, (R4)
	MOVD $const_hkReactAsync, R7
	LSL  $32, R14, R21
	STP  (R7, R21), 8(R4)
	MOVD R24, 24(R4)
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), const_hkReactFulfill(R4)
	STP  (R7, ZR), const_hkReactReject(R4)
	LDP  const_hkContinuation(R1), (R7, R21)
	STP  (R7, R21), const_hkReactCtx(R4)
	// The charge frame at R8, its slots numbers until written.
	ADD  R8, R1, R4
	MOVD $const_hkAsyncAcctHeader, R7
	ORR  R8, R7, R7
	MOVD R7, (R4)
	ADD  $const_hkFrameHeader, R4, R7
	ADD  $const_hkAsyncAcct, R4, R14
azero:
	STP.P (ZR, ZR), 16(R7)
	CMP  R14, R7
	BLO  azero
	ADD  $const_hkAsyncAcct, R8, R7
	MOVD R7, const_hkStackSP(R1)
	MOVD R17, const_hkACResume(R4)
	MOVD const_hkScratch3(R1), R7
	MOVD R7, const_hkACSite(R4)
	MOVD const_hkCurrent(R1), R7
	MOVD R7, const_hkACCaller(R4)
	MOVD R3, const_hkACReact(R4)
	// The handler stack: the caller's kept, with the realm; a body with a try runs on its own.
	MOVD const_hkHandlerSP(R1), R7
	MOVD R7, const_hkACHSP(R4)
	MOVWU const_hkHandlerStack(R1), R7
	MOVBU const_hkRealm(R1), R21
	ORR  R21<<32, R7, R7
	CBZ  R25, hkeep
	MOVD $1, R21
	ORR  R21<<63, R7, R7
	MOVW R25, const_hkHandlerStack(R1)
	MOVD $const_hkAsyncHandlerSP, R21
	MOVD R21, const_hkHandlerSP(R1)
hkeep:
	MOVD R7, const_hkACHStack(R4)
	// The record a sentinel naming the generator, the charge frame its word1; HdrCurrent the heap
	// frame and the function.
	MOVD $const_hkSentinelRec, R7
	ORR  R24, R7, R7
	STP  (R7, R8), (R10)
	ORR  R5<<32, R16, R7
	MOVD R7, const_hkCurrent(R1)
	MOVD R7, const_hkACEntry(R4)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	MOVD (R6), R9
	JMP  (R9)
handoff:
	HANDOFF

// handAsyncEnd: hand_amd64.s's, R0 the code, R6 the record's word1, R4 the charge frame's address
// from here.
TEXT ·handAsyncEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU R6, R7
	ADD  R7, R1, R4
	MOVD R0, const_hkACCode(R4)
	MOVD const_hkACEntry(R4), R9
	LSR  $32, R9, R10
	MOVWU const_hkFnTab(R1), R11
	ADD  R1, R11, R11
	ADD  R10<<const_hkFnTabShift, R11, R11
	MOVWU const_hkFnTabMeta(R11), R11
	MOVWU R9, R9
	ADD  R9, R1, R9
	ADD  $const_hkCellHeader, R9, R9
	ADD  R11, R9, R11
	MOVD ZR, 8(R11)
	// R21, R22: the operand (the park's scratch words) or the result (the window's slot 0).
	LDP  const_hkScratch2(R1), (R21, R22)
	CBNZ R0, value
	LDP  (R9), (R21, R22)
value:
	STP  (R21, R22), const_hkACResult(R4)
	// R3: the reaction, R5 its address, R6 the generator's.
	MOVD const_hkACReact(R4), R3
	ADD  R3, R1, R5
	MOVWU const_hkReactGen(R5), R6
	ADD  R6, R1, R6
	MOVD const_hkACHStack(R4), R7
	TBZ  $63, R7, state
	// Its own stack back in the generator (none when no handler is live: a spare), the caller's
	// restored.
	MOVWU const_hkHandlerStack(R1), R9
	CBZ  R9, hpark
	ADD  R9, R1, R10
	MOVBU const_hkGCFlags(R10), R7
	TBNZ $const_hkPinnedBit, R7, togo
	MOVWU const_hkHandlerSP(R1), R7
	CBNZ R7, hpark
	MOVWU const_hkSpareHandlers(R1), R7
	MOVW R7, const_hkCellHeader(R10)
	MOVW R9, const_hkSpareHandlers(R1)
	MOVD ZR, R9
hpark:
	MOVW R9, const_hkGenHandlers(R6)
	MOVWU const_hkHandlerSP(R1), R9
	MOVW R9, const_hkGenHandlerSP(R6)
	MOVD const_hkACHSP(R4), R9
	MOVD R9, const_hkHandlerSP(R1)
	MOVWU const_hkACHStack(R4), R9
	MOVW R9, const_hkHandlerStack(R1)
state:
	MOVD $const_hkGenSuspended, R7
	CBNZ R0, gstate
	MOVD $const_hkGenCompleted, R7
gstate:
	MOVW R7, const_hkGenState(R6)
	MOVBU const_hkGCFlags(R6), R9
	TBNZ $const_hkOldBit, R9, togo
	MOVBU const_hkRealm(R1), R9
	MOVBU const_hkACHStack+4(R4), R10
	CMP  R9, R10
	BNE  togo
	CBNZ R0, park
	// Returned: a primitive fulfills the promise, which nothing else names yet.
	CMP  $const_hkKindObject, R21
	BEQ  togo
	CMP  $const_hkKindFunction, R21
	BEQ  togo
	MOVWU const_hkReactDerived(R5), R7
	ADD  R7, R1, R8
	MOVD $const_hkPromFulfilled, R9
	MOVW R9, const_hkPromState(R8)
	STP  (R21, R22), const_hkPromResult(R8)
	B    deliver
park:
	// The drain's await park (drain_await_arm64.h): R13 the realm's
	// %Promise.prototype% while its protector holds; R7 the awaited promise's cell, R8 its address.
	MOVWU const_hkPromiseProto(R1), R13
	CBZ  R13, togo
	CMP  $const_hkKindObject, R21
	BEQ  awprom
	CMP  $const_hkKindFunction, R21
	BEQ  togo
	MOVD const_hkHeapNext(R1), R9
	ADD  $const_hkExoObjTotal, R9, R7
	ADD  $const_hkPromTotal, R7, R10
	MOVD const_hkHeapLimit(R1), R11
	CMP  R11, R10
	BHI  togo
	MOVD R10, const_hkHeapNext(R1)
	ADD  R9, R1, R10
	MOVD $const_hkExoObjHeader, R11
	MOVD R11, (R10)
	STP  (ZR, ZR), 8(R10)
	MOVD ZR, 24(R10)
	MOVD ZR, const_hkEntriesStart(R10)
	MOVW R13, const_hkObjProto(R10)
	MOVW R7, const_hkObjInt(R10)
	ADD  R7, R1, R8
	MOVD $const_hkPromHeader, R11
	MOVD $const_hkPromHandled, R10
	ORR  R10, R11, R11
	MOVD R11, (R8)
	MOVD $const_hkPromFulfilled, R11
	LSL  $32, R9, R10
	STP  (R11, R10), 8(R8)
	STP  (R21, R22), const_hkPromResult(R8)
	B    queue
awprom:
	MOVWU R22, R9
	ADD  R9, R1, R9
	MOVWU const_hkObjProto(R9), R10
	CMP  R13, R10
	BNE  togo
	MOVWU const_hkObjCount(R9), R10
	CBNZ R10, togo
	MOVWU const_hkObjInt(R9), R7
	CBZ  R7, togo
	ADD  R7, R1, R8
	MOVWU (R8), R10
	AND  $0xFF, R10, R9
	CMP  $const_hkTagPromise, R9
	BNE  togo
	MOVWU const_hkPromState(R8), R9
	CBNZ R9, settled
	ADD  $const_hkPromTail, R7, R11
	ADD  R7, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, tail
	MOVBU const_hkGCFlags(R8), R9
	TBZ  $const_hkRememberedBit, R9, togo
	B    tail
settled:
	MOVD $const_hkPromHandled, R12
	TST  R12, R10
	BNE  queue
	CMP  $const_hkPromRejected, R9
	BEQ  togo
queue:
	MOVD $const_hkJobTail, R11
tail:
	// R12: the tail, whose next word takes the reaction (young: no barrier for its own words).
	MOVWU (R1)(R11), R12
	CBZ  R12, join
	ADD  R12, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, join
	ADD  R12, R1, R9
	MOVBU const_hkGCFlags(R9), R9
	TBZ  $const_hkRememberedBit, R9, togo
join:
	MOVW R7, const_hkReactSource(R5)
	MOVW ZR, const_hkReactNext(R5)
	LDP  const_hkContinuation(R1), (R9, R10)
	STP  (R9, R10), const_hkReactCtx(R5)
	MOVWU (R8), R10
	MOVD $const_hkPromHandled, R9
	ORR  R9, R10, R10
	MOVW R10, (R8)
	MOVW R3, (R1)(R11)
	CBNZ R12, link
	SUB  $4, R11, R11
	MOVW R3, (R1)(R11)
	B    deliver
link:
	ADD  R12, R1, R9
	MOVW R3, const_hkReactNext(R9)
deliver:
	// The charge frame popped, the caller's activation back, the promise in the out slot.
	MOVWU const_hkReactDerived(R5), R7
	ADD  R7, R1, R7
	MOVWU const_hkPromObj(R7), R13
	SUB  R1, R4, R7
	MOVD R7, const_hkStackSP(R1)
	MOVD const_hkACResume(R4), R17
	MOVD const_hkACCaller(R4), R7
	MOVD R7, const_hkCurrent(R1)
	MOVWU R7, R9
	ADD  R9, R1, R0
	ADD  $const_hkFrameHeader, R0, R0
	LSR  $32, R7, R9
	MOVWU const_hkFnTab(R1), R10
	ADD  R1, R10, R10
	ADD  R9<<const_hkFnTabShift, R10, R10
	MOVWU const_hkFnTabConsts(R10), R2
	ADD  R1, R2, R2
	OUTSLOT(R9)
	MOVD $const_hkKindObject, R10
	STP  (R10, R13), (R9)
	JMP  (R17)
togo:
	// The instruction's handoff, which the driver answers with the call's end (asyncCallOp).
	MOVD $const_hkHostCallAsync, R7
	MOVB R7, const_hkHostCall(R1)
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVD const_hkACResume(R4), R17
	MOVD const_hkACCaller(R4), R7
	MOVD R7, const_hkCurrent(R1)
	MOVWU R7, R9
	ADD  R9, R1, R0
	ADD  $const_hkFrameHeader, R0, R0
	HANDOFF
