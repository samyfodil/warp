// DrainJobs's await resume (value.ReactAsync), part of drainJobs's TEXT (drain_amd64.s), entered with
// the job at the head in AX (R8 its address). The async function's heap frame runs on its baseline
// code from the await machine code parked (GenNativeOff), as stepFrame runs it: the generator running,
// its handler stack swapped in, its activation charged to the call stack, the source's result in the
// await's register; a park at the next await comes back here, which PromiseResolve of the operand (a
// promise of the running realm's %Promise.prototype% with no own property, or a primitive in a new
// fulfilled promise) and the reaction, reused, on its list or the job queue end; a return settles the
// result promise as a .then handler's result settles its derived promise. A rejection, a
// generator neither parked so nor remembered when old, before the body runs or after, a function
// with no code or of another realm, a full stack, any other exit, any other operand and a cell
// outside the remembered set go to Go (finishDrainedAwait).
awstart:
	// An async function's first step (DrainState.Start, the reaction Go made for its first await, with
	// bit 63 set once it ran, which ends the loop): no job to take off the queue, the generator at its
	// start, no value to deliver (R10 0).
	JLT  awstarted
	LEAQ (SI)(AX*1), R8
	XORL R10, R10
	MOVL const_hkReactGen(R8), R9
	LEAQ (SI)(R9*1), R11
	CMPL const_hkGenState(R11), $0
	JNE  skipped
	MOVL const_hkGenNative(R11), R12
	JMP  awgen
awstarted:
	MOVQ $0, ret+16(FP)
	MOVQ 0(SP), BX
	RET
await:
	MOVL const_hkReactSource(R8), CX
	LEAQ (SI)(CX*1), R10
	CMPL const_hkPromState(R10), $const_hkPromFulfilled
	JNE  awrejected
	// R9: the generator, R11 its address, R12 the code offset it resumes at.
	MOVL const_hkReactGen(R8), R9
	TESTL R9, R9
	JEQ  skipped
	LEAQ (SI)(R9*1), R11
	CMPL const_hkGenState(R11), $const_hkGenSuspended
	JNE  skipped
	MOVL const_hkGenNative(R11), R12
	TESTL R12, R12
	JEQ  skipped
awgen:
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JEQ  awyoung
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  skipped
awyoung:
	// BX: the native table entry of the function (DX its flat id): code, the running realm.
	MOVL const_hkGenFunc(R11), DX
	CMPL DX, const_hkFnTab+4(SI)
	JCC  skipped
	MOVL DX, CX
	SHLQ $const_hkFnTabShift, CX
	MOVL const_hkFnTab(SI), BX
	ADDQ CX, BX
	ADDQ SI, BX
	CMPQ (BX), $0
	JEQ  skipped
	MOVBLZX const_hkFnTabFlags+1(BX), CX
	CMPB CL, const_hkRealm(SI)
	JNE  skipped
	// The heap frame (CX), as large as the code's frame (DI); the activation (DrainState.Entry).
	MOVL const_hkGenFrame(R11), CX
	MOVL const_hkFnTabFrame(BX), DI
	CMPL 4(SI)(CX*1), DI
	JCS  skipped
	SHLQ $32, DX
	ORQ  CX, DX
	MOVQ DX, const_hkDrainEntry(R13)
	// CX: the stack pointer, with room for the code's frame (DI) past it (chargeActivation's test).
	MOVQ const_hkStackSP(SI), CX
	ADDQ CX, DI
	CMPQ DI, const_hkStackLimit(SI)
	JHI  skipped
	// Taken: off the queue, the continuation data the reaction's.
	TESTQ R10, R10
	JEQ  awtaken
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  awpopped
	MOVL $0, const_hkJobTail(SI)
awpopped:
	MOVOU const_hkReactCtx(R8), X0
	MOVOU X0, const_hkContinuation(SI)
awtaken:
	MOVQ AX, const_hkDrainReact(R13)
	MOVBLZX const_hkRealm(SI), DX
	MOVQ DX, const_hkDrainRealm(R13)
	// The charge frame, as mem.PushFrame writes it, with no slots: a collection in Go walks the stack's
	// frames, and this one's window would hold whatever the stack last held.
	LEAQ const_hkFrameHeader(CX), DI
	MOVQ DI, const_hkStackSP(SI)
	MOVQ CX, const_hkDrainAcct(R13)
	MOVL CX, (SI)(CX*1)
	MOVL $0, 4(SI)(CX*1)
	// Running, with its handler stack: the cell's word cleared, the running stack's words kept.
	MOVL $const_hkGenRunning, const_hkGenState(R11)
	MOVL $0, const_hkGenNative(R11)
	MOVQ const_hkHandlerSP(SI), DX
	MOVQ DX, const_hkDrainHSP(R13)
	MOVL const_hkHandlerStack(SI), DX
	MOVQ DX, const_hkDrainHStack(R13)
	MOVL const_hkGenHandlers(R11), DX
	TESTL DX, DX
	JNE  awhave
	MOVL const_hkSpareHandlers(SI), DX
	TESTL DX, DX
	JEQ  awhave
	MOVL const_hkCellHeader(SI)(DX*1), CX
	MOVL CX, const_hkSpareHandlers(SI)
awhave:
	MOVL DX, const_hkHandlerStack(SI)
	XORL CX, CX
	TESTL DX, DX
	JEQ  awcap
	MOVL 4(SI)(DX*1), CX
	SUBL $const_hkCellHeader, CX
	SHRL $const_hkHandlerRecShift, CX
awcap:
	SHLQ $32, CX
	MOVL const_hkGenHandlerSP(R11), DX
	ORQ  DX, CX
	MOVQ CX, const_hkHandlerSP(SI)
	MOVL $0, const_hkGenHandlers(R11)
	// DI: the window. The record a sentinel naming the generator, the source's result in the await's
	// register.
	MOVL const_hkDrainEntry(R13), DI
	LEAQ const_hkCellHeader(SI)(DI*1), DI
	MOVL const_hkFnTabMeta(BX), CX
	ADDQ DI, CX
	MOVQ $const_hkSentinelRec, DX
	ORQ  R9, DX
	MOVQ DX, (CX)
	MOVQ $0, 8(CX)
	TESTQ R10, R10
	JEQ  awnoval
	MOVL const_hkGenYield(R11), CX
	SHLQ $4, CX
	MOVOU const_hkPromResult(R10), X1
	MOVOU X1, (DI)(CX*1)
	JMP  awentry
awnoval:
	BTSQ $63, const_hkDrainStart(R13)
awentry:
	MOVQ const_hkDrainEntry(R13), DX
	MOVQ DX, const_hkCurrent(SI)
	MOVL const_hkFnTabConsts(BX), DX
	ADDQ SI, DX
	MOVQ (BX), AX
	ADDQ R12, AX
	CALL AX
	MOVQ arena+0(FP), SI
	MOVQ st+8(FP), R13
	MOVQ AX, const_hkDrainCode(R13)
	MOVQ const_hkDrainEntry(R13), DX
	CMPQ DX, const_hkCurrent(SI)
	JNE  exited
	TESTQ AX, AX
	JEQ  awdone
	CMPQ AX, $const_hkParkAwait
	JNE  exited
awdone:
	// Parked at an await (DrainState.Code the park's code) or returned (0): suspended or completed,
	// its handler stack back in its cell (as stepFrame's end leaves it), the running one's restored,
	// the charge frame popped; DrainState.Result the operand or the result (the window's slot 0).
	MOVQ const_hkDrainReact(R13), AX
	LEAQ (SI)(AX*1), R8
	MOVL const_hkReactGen(R8), R11
	ADDQ SI, R11
	MOVL $const_hkGenSuspended, CX
	CMPQ const_hkDrainCode(R13), $0
	JNE  awstate
	MOVL $const_hkGenCompleted, CX
awstate:
	MOVL CX, const_hkGenState(R11)
	MOVL const_hkHandlerStack(SI), DX
	MOVL const_hkHandlerSP(SI), CX
	TESTL CX, CX
	JNE  awgive
	TESTL DX, DX
	JEQ  awgive
	MOVL const_hkSpareHandlers(SI), CX
	MOVL CX, const_hkCellHeader(SI)(DX*1)
	MOVL DX, const_hkSpareHandlers(SI)
	XORL DX, DX
awgive:
	MOVL DX, const_hkGenHandlers(R11)
	MOVL const_hkHandlerSP(SI), DX
	MOVL DX, const_hkGenHandlerSP(R11)
	MOVQ const_hkDrainHSP(R13), DX
	MOVQ DX, const_hkHandlerSP(SI)
	MOVQ const_hkDrainHStack(R13), DX
	MOVL DX, const_hkHandlerStack(SI)
	MOVQ $0, const_hkDrainHStack(R13)
	MOVQ const_hkDrainAcct(R13), DX
	MOVQ DX, const_hkStackSP(SI)
	MOVOU const_hkScratch2(SI), X1
	CMPQ const_hkDrainCode(R13), $0
	JNE  awresult
	MOVL const_hkDrainEntry(R13), DX
	MOVOU const_hkCellHeader(SI)(DX*1), X1
awresult:
	MOVOU X1, const_hkDrainResult(R13)
	MOVBLZX const_hkRealm(SI), CX
	CMPQ CX, const_hkDrainRealm(R13)
	JNE  returned
	// A collection while the body ran (an in-place host call's) made the generator old: Go finishes
	// the await, and remembers it, whose frame and stack word took stores since.
	TESTB $const_hkOld, const_hkGCFlags(R11)
	JEQ  awkept
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  returned
awkept:
	CMPQ const_hkDrainCode(R13), $0
	JNE  awpark
	// Returned: the result fulfills the result promise.
	MOVL const_hkReactDerived(R8), R9
	JMP  settle
awpark:
	// R9 the realm's %Promise.prototype% while its protector holds.
	MOVL const_hkPromiseProto(SI), R9
	TESTL R9, R9
	JEQ  returned
	MOVQ const_hkDrainResult(R13), CX
	CMPQ CX, $const_hkKindObject
	JEQ  awprom
	CMPQ CX, $const_hkKindFunction
	JEQ  returned
	// A primitive: R10 a new promise's cell fulfilled with it, handled, R11 its address; DI its object.
	MOVQ const_hkHeapNext(SI), DI
	LEAQ const_hkExoObjTotal(DI), R10
	LEAQ const_hkPromTotal(R10), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  returned
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, DX
	MOVQ DX, (SI)(DI*1)
	MOVQ $0, 8(SI)(DI*1)
	MOVQ $0, 16(SI)(DI*1)
	MOVQ $0, 24(SI)(DI*1)
	MOVQ $0, const_hkEntriesStart(SI)(DI*1)
	MOVL R9, const_hkObjProto(SI)(DI*1)
	MOVL R10, const_hkObjInt(SI)(DI*1)
	LEAQ (SI)(R10*1), R11
	MOVQ $const_hkPromHeader, DX
	ORQ  $const_hkPromHandled, DX
	MOVQ DX, (R11)
	MOVQ $const_hkPromFulfilled, 8(R11)
	SHLQ $32, DI
	MOVQ DI, 16(R11)
	MOVOU const_hkDrainResult(R13), X1
	MOVOU X1, const_hkPromResult(R11)
	JMP  awqueue
awprom:
	// A promise: itself (PromiseResolve's), handPromiseThen's test; R10 its cell, R11 the address.
	MOVL const_hkDrainResult+8(R13), CX
	CMPL const_hkObjProto(SI)(CX*1), R9
	JNE  returned
	CMPL const_hkObjCount(SI)(CX*1), $0
	JNE  returned
	MOVL const_hkObjInt(SI)(CX*1), R10
	TESTL R10, R10
	JEQ  returned
	LEAQ (SI)(R10*1), R11
	CMPB (R11), $const_hkTagPromise
	JNE  returned
	MOVL const_hkPromState(R11), CX
	TESTL CX, CX
	JNE  awsettled
	// Pending: DX its list's tail word, written with its head word before it.
	LEAQ const_hkPromTail(R10), DX
	TESTB $const_hkOld, const_hkGCFlags(SI)(R10*1)
	JEQ  awtail
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  returned
	JMP  awtail
awsettled:
	// Settled: the job queue's tail word; a rejection not yet handled is the host's to track.
	TESTL $const_hkPromHandled, (R11)
	JNE  awqueue
	CMPL CX, $const_hkPromRejected
	JEQ  returned
awqueue:
	MOVQ $const_hkJobTail, DX
awtail:
	// DI: the tail, whose next word takes the reaction; the reaction's source word takes the promise.
	MOVL (SI)(DX*1), DI
	TESTL DI, DI
	JEQ  awreact
	TESTB $const_hkOld, const_hkGCFlags(SI)(DI*1)
	JEQ  awreact
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(DI*1)
	JEQ  returned
awreact:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  awjoin
	TESTB $const_hkRemembered, const_hkGCFlags(R8)
	JEQ  returned
awjoin:
	MOVL R10, const_hkReactSource(R8)
	MOVL $0, const_hkReactNext(R8)
	// The continuation data current at the park, which the resume restores (awaitOperand's).
	MOVOU const_hkContinuation(SI), X1
	MOVOU X1, const_hkReactCtx(R8)
	// No throwaway promise: an await parks with one only while promise hooks are on (parkAwait).
	MOVQ $const_hkKindUndef, const_hkReactFulfill(R8)
	MOVQ $0, const_hkReactFulfill+8(R8)
	ORL  $const_hkPromHandled, (R11)
	MOVL AX, (SI)(DX*1)
	TESTL DI, DI
	JNE  awlink
	MOVL AX, -4(SI)(DX*1)
	JMP  loop
awlink:
	MOVL AX, const_hkReactNext(SI)(DI*1)
	JMP  loop
awrejected:
	// A rejection no handler of the body catches (none active at the park) while no elided for-of
	// iterator can need a close (DrainState.Rejects): the throw at the await ends the body, which
	// rejects the result promise as a .then reaction with no handler passes a rejection through
	// (drainRejected, R10 the source's address, R9 the promise), and the generator completes.
	CMPL const_hkPromState(R10), $const_hkPromRejected
	JNE  skipped
	CMPQ const_hkDrainRejects(R13), $0
	JEQ  skipped
	MOVL const_hkReactGen(R8), R9
	TESTL R9, R9
	JEQ  skipped
	CMPL const_hkGenState(SI)(R9*1), $const_hkGenSuspended
	JNE  skipped
	CMPL const_hkGenHandlerSP(SI)(R9*1), $0
	JNE  skipped
	MOVL const_hkReactDerived(R8), R9
	CALL ·drainRejected(SB)
	TESTL CX, CX
	JNE  skipped
	MOVL const_hkReactGen(R8), R9
	MOVL $const_hkGenCompleted, const_hkGenState(SI)(R9*1)
	JMP  loop
