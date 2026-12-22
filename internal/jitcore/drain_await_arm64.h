// DrainJobs's await resume (value.ReactAsync), part of drainJobs's TEXT (drain_arm64.s), entered with
// the job at the head in R3 (R4 its address). The async function's heap frame runs on its baseline
// code from the await machine code parked (GenNativeOff), as stepFrame runs it: the generator running,
// its handler stack swapped in, its activation charged to the call stack, the source's result in the
// await's register; a park at the next await comes back here, which PromiseResolve of the operand (a
// promise of the running realm's %Promise.prototype% with no own property, or a primitive in a new
// fulfilled promise) and the reaction, reused, on its list or the job queue end; a return settles the
// result promise as a .then handler's result settles its derived promise. A rejection, a
// generator neither parked so nor remembered when old, a function with no code or of another
// realm, a full stack, any other exit, any other operand and a cell outside the remembered set go to
// Go (finishDrainedAwait).
awstart:
	// An async function's first step (DrainState.Start, the reaction Go made for its first await, with
	// bit 63 set once it ran, which ends the loop): no job to take off the queue, the generator at its
	// start, no value to deliver (R5 0).
	TBNZ $63, R3, awstarted
	ADD  R3, R1, R4
	MOVD ZR, R5
	MOVWU const_hkReactGen(R4), R24
	ADD  R24, R1, R6
	MOVWU const_hkGenState(R6), R7
	CBNZW R7, skipped
	MOVWU const_hkGenNative(R6), R19
	B    awgen
awstarted:
	MOVD $0, R0
	MOVD R0, ret+16(FP)
	RET
await:
	MOVWU const_hkReactSource(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkPromState(R5), R7
	CMPW $const_hkPromFulfilled, R7
	BNE  awrejected
	// R24: the generator, R6 its address, R19 the code offset it resumes at.
	MOVWU const_hkReactGen(R4), R24
	CBZW R24, skipped
	ADD  R24, R1, R6
	MOVWU const_hkGenState(R6), R7
	CMPW $const_hkGenSuspended, R7
	BNE  skipped
	MOVWU const_hkGenNative(R6), R19
	CBZW R19, skipped
awgen:
	ADD  R24, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, awyoung
	MOVBU const_hkGCFlags(R6), R7
	TBZ  $const_hkRememberedBit, R7, skipped
awyoung:
	// R12: the function's flat id, R14 its native table entry: code, the running realm (R16).
	MOVWU const_hkGenFunc(R6), R12
	MOVWU const_hkFnTab+4(R1), R13
	CMP  R13, R12
	BHS  skipped
	MOVWU const_hkFnTab(R1), R14
	ADD  R1, R14, R14
	ADD  R12<<const_hkFnTabShift, R14, R14
	MOVD (R14), R13
	CBZ  R13, skipped
	MOVBU const_hkFnTabFlags+1(R14), R13
	MOVBU const_hkRealm(R1), R16
	CMP  R16, R13
	BNE  skipped
	// R23: the heap frame, R10 its address, as large as the code's frame (R15).
	MOVWU const_hkGenFrame(R6), R23
	ADD  R23, R1, R10
	MOVWU 4(R10), R13
	MOVWU const_hkFnTabFrame(R14), R15
	CMP  R15, R13
	BLO  skipped
	// R11: the stack pointer, with room for the code's frame past it (chargeActivation's test).
	MOVD const_hkStackSP(R1), R11
	ADD  R11, R15, R13
	MOVD const_hkStackLimit(R1), R17
	CMP  R17, R13
	BHI  skipped
	// Taken: off the queue, the continuation data the reaction's.
	CBZ  R5, awtaken
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, awpopped
	MOVW ZR, const_hkJobTail(R1)
awpopped:
	LDP  const_hkReactCtx(R4), (R21, R22)
	STP  (R21, R22), const_hkContinuation(R1)
awtaken:
	MOVD R3, const_hkDrainReact(R20)
	MOVD R16, const_hkDrainRealm(R20)
	// The charge frame, as mem.PushFrame writes it, with no slots: a collection in Go walks the stack's
	// frames, and this one's window would hold whatever the stack last held.
	ADD  $const_hkFrameHeader, R11, R13
	MOVD R13, const_hkStackSP(R1)
	MOVD R11, const_hkDrainAcct(R20)
	ADD  R11, R1, R9
	MOVW R11, (R9)
	MOVW ZR, 4(R9)
	// Running, with its handler stack: the cell's word cleared, the running stack's words kept.
	MOVD $const_hkGenRunning, R7
	MOVW R7, const_hkGenState(R6)
	MOVW ZR, const_hkGenNative(R6)
	MOVD const_hkHandlerSP(R1), R9
	MOVD R9, const_hkDrainHSP(R20)
	MOVWU const_hkHandlerStack(R1), R9
	MOVD R9, const_hkDrainHStack(R20)
	MOVWU const_hkGenHandlers(R6), R9
	CBNZ R9, awhave
	MOVWU const_hkSpareHandlers(R1), R9
	CBZ  R9, awhave
	ADD  R9, R1, R13
	MOVWU const_hkCellHeader(R13), R7
	MOVW R7, const_hkSpareHandlers(R1)
awhave:
	MOVW R9, const_hkHandlerStack(R1)
	MOVWU const_hkGenHandlerSP(R6), R7
	MOVD ZR, R13
	CBZW R9, awcap
	ADD  R9, R1, R13
	MOVWU 4(R13), R13
	SUB  $const_hkCellHeader, R13, R13
	LSR  $const_hkHandlerRecShift, R13, R13
awcap:
	ORR  R13<<32, R7, R7
	MOVD R7, const_hkHandlerSP(R1)
	MOVW ZR, const_hkGenHandlers(R6)
	// R11: the window. The record a sentinel naming the generator, the source's result in the await's
	// register.
	ADD  $const_hkCellHeader, R10, R11
	MOVWU const_hkFnTabMeta(R14), R13
	ADD  R13, R11, R13
	MOVD $const_hkSentinelRec, R9
	ORR  R24, R9, R9
	STP  (R9, ZR), (R13)
	CBZ  R5, awnoval
	MOVWU const_hkGenYield(R6), R7
	ADD  R7<<4, R11, R7
	LDP  const_hkPromResult(R5), (R21, R22)
	STP  (R21, R22), (R7)
	B    awentry
awnoval:
	MOVD const_hkDrainStart(R20), R9
	ORR  $(1<<63), R9, R9
	MOVD R9, const_hkDrainStart(R20)
awentry:
	ORR  R12<<32, R23, R9
	MOVD R9, const_hkCurrent(R1)
	MOVD R9, const_hkDrainEntry(R20)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R14), R2
	ADD  R1, R2, R2
	MOVD (R14), R9
	ADD  R19, R9, R9
	CALL (R9)
	MOVD arena+0(FP), R1
	MOVD st+8(FP), R20
	MOVD R0, const_hkDrainCode(R20)
	MOVD const_hkDrainEntry(R20), R9
	MOVD const_hkCurrent(R1), R10
	CMP  R9, R10
	BNE  exited
	CBZ  R0, awdone
	MOVD $const_hkParkAwait, R9
	CMP  R9, R0
	BNE  exited
awdone:
	// Parked at an await (R0 the park's code) or returned (0): suspended or completed, its handler
	// stack back in its cell (as stepFrame's end leaves it), the running one's restored, the charge
	// frame popped; DrainState.Result the operand or the result (the window's slot 0).
	MOVD const_hkDrainReact(R20), R3
	ADD  R3, R1, R4
	MOVWU const_hkReactGen(R4), R6
	ADD  R6, R1, R6
	MOVD $const_hkGenSuspended, R7
	CBNZ R0, awstate
	MOVD $const_hkGenCompleted, R7
awstate:
	MOVW R7, const_hkGenState(R6)
	MOVWU const_hkHandlerStack(R1), R9
	MOVWU const_hkHandlerSP(R1), R7
	CBNZ R7, awgive
	CBZ  R9, awgive
	MOVWU const_hkSpareHandlers(R1), R7
	ADD  R9, R1, R13
	MOVW R7, const_hkCellHeader(R13)
	MOVW R9, const_hkSpareHandlers(R1)
	MOVD ZR, R9
awgive:
	MOVW R9, const_hkGenHandlers(R6)
	MOVWU const_hkHandlerSP(R1), R9
	MOVW R9, const_hkGenHandlerSP(R6)
	MOVD const_hkDrainHSP(R20), R9
	MOVD R9, const_hkHandlerSP(R1)
	MOVD const_hkDrainHStack(R20), R9
	MOVW R9, const_hkHandlerStack(R1)
	MOVD ZR, const_hkDrainHStack(R20)
	MOVD const_hkDrainAcct(R20), R9
	MOVD R9, const_hkStackSP(R1)
	LDP  const_hkScratch2(R1), (R21, R22)
	CBNZ R0, awresult
	MOVWU const_hkDrainEntry(R20), R9
	ADD  R9, R1, R9
	LDP  const_hkCellHeader(R9), (R21, R22)
awresult:
	STP  (R21, R22), const_hkDrainResult(R20)
	MOVBU const_hkRealm(R1), R9
	MOVD const_hkDrainRealm(R20), R10
	CMP  R9, R10
	BNE  returned
	MOVBU const_hkGCFlags(R6), R9
	TBZ  $const_hkOldBit, R9, awkept
	TBZ  $const_hkRememberedBit, R9, returned
awkept:
	CBNZ R0, awpark
	// Returned: the result fulfills the result promise.
	MOVWU const_hkReactDerived(R4), R6
	B    settle
awpark:
	// R13 the realm's %Promise.prototype% while its protector holds.
	MOVWU const_hkPromiseProto(R1), R13
	CBZ  R13, returned
	CMP  $const_hkKindObject, R21
	BEQ  awprom
	CMP  $const_hkKindFunction, R21
	BEQ  returned
	// A primitive: R7 a new promise's cell fulfilled with it, handled, R8 its address.
	MOVD const_hkHeapNext(R1), R9
	ADD  $const_hkExoObjTotal, R9, R7
	ADD  $const_hkPromTotal, R7, R10
	MOVD const_hkHeapLimit(R1), R11
	CMP  R11, R10
	BHI  returned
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
	B    awqueue
awprom:
	// A promise: itself (PromiseResolve's), handPromiseThen's test; R10 its cell's tag word.
	MOVWU R22, R9
	ADD  R9, R1, R9
	MOVWU const_hkObjProto(R9), R10
	CMP  R13, R10
	BNE  returned
	MOVWU const_hkObjCount(R9), R10
	CBNZ R10, returned
	MOVWU const_hkObjInt(R9), R7
	CBZ  R7, returned
	ADD  R7, R1, R8
	MOVWU (R8), R10
	AND  $0xFF, R10, R9
	CMP  $const_hkTagPromise, R9
	BNE  returned
	MOVWU const_hkPromState(R8), R9
	CBNZ R9, awsettled
	// Pending: R11 its list's tail word, written with its head word before it.
	ADD  $const_hkPromTail, R7, R11
	ADD  R7, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, awtail
	MOVBU const_hkGCFlags(R8), R9
	TBZ  $const_hkRememberedBit, R9, returned
	B    awtail
awsettled:
	// Settled: the job queue's tail word; a rejection not yet handled is the host's to track.
	MOVD $const_hkPromHandled, R12
	TST  R12, R10
	BNE  awqueue
	CMP  $const_hkPromRejected, R9
	BEQ  returned
awqueue:
	MOVD $const_hkJobTail, R11
awtail:
	// R12: the tail, whose next word takes the reaction; the reaction's source word takes the promise.
	MOVWU (R1)(R11), R12
	CBZ  R12, awreact
	ADD  R12, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, awreact
	ADD  R12, R1, R9
	MOVBU const_hkGCFlags(R9), R9
	TBZ  $const_hkRememberedBit, R9, returned
awreact:
	ADD  R3, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, awjoin
	MOVBU const_hkGCFlags(R4), R9
	TBZ  $const_hkRememberedBit, R9, returned
awjoin:
	MOVW R7, const_hkReactSource(R4)
	MOVW ZR, const_hkReactNext(R4)
	// The continuation data current at the park, which the resume restores (awaitOperand's).
	LDP  const_hkContinuation(R1), (R9, R10)
	STP  (R9, R10), const_hkReactCtx(R4)
	// No throwaway promise: an await parks with one only while promise hooks are on (parkAwait).
	MOVD $const_hkKindUndef, R9
	STP  (R9, ZR), const_hkReactFulfill(R4)
	MOVWU (R8), R10
	MOVD $const_hkPromHandled, R9
	ORR  R9, R10, R10
	MOVW R10, (R8)
	MOVW R3, (R1)(R11)
	CBNZ R12, awlink
	SUB  $4, R11, R11
	MOVW R3, (R1)(R11)
	B    loop
awlink:
	ADD  R12, R1, R9
	MOVW R3, const_hkReactNext(R9)
	B    loop
awrejected:
	// A rejection no handler of the body catches (none active at the park) while no elided for-of
	// iterator can need a close (DrainState.Rejects): the throw at the await ends the body, which
	// rejects the result promise as a .then reaction with no handler passes a rejection through
	// (drainRejected, R5 the source's address, R6 the promise), and the generator completes.
	CMPW $const_hkPromRejected, R7
	BNE  skipped
	MOVD const_hkDrainRejects(R20), R6
	CBZ  R6, skipped
	MOVWU const_hkReactGen(R4), R6
	CBZW R6, skipped
	ADD  R6, R1, R6
	MOVWU const_hkGenState(R6), R7
	CMPW $const_hkGenSuspended, R7
	BNE  skipped
	MOVWU const_hkGenHandlerSP(R6), R7
	CBNZW R7, skipped
	MOVWU const_hkReactDerived(R4), R6
	CALL ·drainRejected(SB)
	CBNZ R0, skipped
	MOVWU const_hkReactGen(R4), R6
	ADD  R6, R1, R6
	MOVD $const_hkGenCompleted, R7
	MOVW R7, const_hkGenState(R6)
	B    loop
