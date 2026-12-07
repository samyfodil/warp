// handAsyncCall: handCall's arm for a callee whose native table entry flags FnTabFlagAsync, an
// async function of the running realm, called as makeAsync calls it with no Go (R8 the this slot's
// offset, R9 the entry, the flat id in hkScratch0, the record's word1 handCall's R10 in hkScratch3):
// its heap frame (a zeroed window, the parameters, undefined for the missing ones, this as handCall
// binds it, the function, new.target undefined), its generator running, its handler stack made ahead
// when its code has a try (FnTabFlagAsyncTry), its result promise and the reaction its first await
// parks with, all bumped from the allocation buffer. The body is entered at its code's start as a
// direct callee is: its activation charged to the call stack by a frame that keeps the call's state
// (jitcore.AsyncCall*), whose ref is its record's word1 next to the sentinel naming its generator.
// A body with a try runs on its own handler stack, any other on the caller's above its depth there.
// Its exits go to whatever entered the caller's activation, as a direct callee's do; its return and
// its awaits' parks end the call (handAsyncEnd). ITERSTEP's call (CX bit 62), no promise protector,
// a primitive sloppy this, a full stack or buffer hand off.
TEXT ·handAsyncCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkFnTabFlags(R9), AX
	ANDL $const_hkAsyncMask, AX
	CMPL AX, $const_hkAsyncFlags
	JNE  handoff
	BTQ  $62, CX
	JCS  handoff
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  handoff
	CMPL const_hkPromiseProto(SI), $0
	JEQ  handoff
	// R12, R13: this.
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JNE  thisraw
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  thisraw
	CMPQ AX, $const_hkKindFunction
	JEQ  thisraw
	CMPQ AX, $const_hkKindUndef
	JEQ  thisglob
	CMPQ AX, $const_hkKindNull
	JNE  handoff
thisglob:
	MOVQ $const_hkKindObject, R12
	MOVQ const_hkGlobalVal(SI), R13
	JMP  room
thisraw:
	MOVQ (DI)(R8*1), R12
	MOVQ 8(DI)(R8*1), R13
room:
	// R10: the heap frame's bytes, the code's frame; AX the stack pointer, past which the charge frame
	// and the code's frame fit (chargeActivation's test); BX the cells' end.
	MOVL const_hkFnTabFrame(R9), R10
	MOVQ const_hkStackSP(SI), AX
	LEAQ const_hkAsyncAcct(AX)(R10*1), BX
	CMPQ BX, const_hkStackLimit(SI)
	JHI  handoff
	LEAQ const_hkAsyncCells(R10), BX
	BTL  $const_hkAsyncTryBit, const_hkFnTabFlags(R9)
	JCC  notry
	ADDQ $const_hkHandlersTotal, BX
notry:
	ADDQ const_hkHeapNext(SI), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  handoff
	// DX: the heap frame.
	MOVQ const_hkHeapNext(SI), DX
	MOVQ BX, const_hkHeapNext(SI)
	// The charge frame at AX, its slots numbers until written; R15 its ref from here.
	MOVQ $const_hkAsyncAcctHeader, BX
	ORQ  AX, BX
	MOVQ BX, (SI)(AX*1)
	XORPS X0, X0
	MOVOU X0, 8(SI)(AX*1)
	MOVOU X0, 24(SI)(AX*1)
	MOVOU X0, 40(SI)(AX*1)
	MOVOU X0, 56(SI)(AX*1)
	MOVOU X0, 72(SI)(AX*1)
	MOVOU X0, 88(SI)(AX*1)
	MOVOU X0, 104(SI)(AX*1)
	MOVOU X0, 120(SI)(AX*1)
	MOVOU X0, 136(SI)(AX*1)
	LEAQ const_hkAsyncAcct(AX), BX
	MOVQ BX, const_hkStackSP(SI)
	MOVQ AX, R15
	MOVQ R11, const_hkACResume(SI)(R15*1)
	MOVQ const_hkScratch3(SI), BX
	MOVQ BX, const_hkACSite(SI)(R15*1)
	MOVQ const_hkCurrent(SI), BX
	MOVQ BX, const_hkACCaller(SI)(R15*1)
	// The heap frame: its window zeroed, as Alloc leaves it.
	MOVQ R10, BX
	SHLQ $32, BX
	ORQ  $const_hkFrameTag, BX
	MOVQ BX, (SI)(DX*1)
	LEAQ const_hkCellHeader(SI)(DX*1), BX
	LEAQ (SI)(DX*1), AX
	ADDQ R10, AX
fzero:
	MOVOU X0, (BX)
	ADDQ $16, BX
	CMPQ BX, AX
	JCS  fzero
	// this and the function past the record, which the entry writes.
	MOVL const_hkFnTabMeta(R9), AX
	LEAQ const_hkCellHeader(DX)(AX*1), AX
	MOVQ R12, 16(SI)(AX*1)
	MOVQ R13, 24(SI)(AX*1)
	MOVOU 16(DI)(R8*1), X1
	MOVOU X1, 32(SI)(AX*1)
	// new.target undefined, as suspendFrame writes it for a callee that reads it, where the frame
	// holds its slot.
	MOVL const_hkFnTabMeta(R9), BX
	ADDQ $(64+const_hkCellHeader), BX
	CMPQ BX, R10
	JHI  args0
	MOVQ $const_hkKindUndef, 48(SI)(AX*1)
	MOVQ $0, 56(SI)(AX*1)
args0:
	// The supplied arguments up to the parameters, undefined for the missing ones.
	LEAQ 32(DI)(R8*1), R12
	LEAQ const_hkCellHeader(SI)(DX*1), R13
	SHRQ $32, CX
	ANDQ $0xFFFF, CX
	MOVL const_hkFnTabParams(R9), BX
	CMPQ BX, CX
	CMOVQHI CX, BX
	TESTQ BX, BX
	JEQ  missing
args:
	MOVOU (R12), X1
	MOVOU X1, (R13)
	ADDQ $16, R12
	ADDQ $16, R13
	DECQ BX
	JNE  args
missing:
	MOVL const_hkFnTabParams(R9), BX
	SUBQ CX, BX
	JLE  gen
undef:
	MOVQ $const_hkKindUndef, (R13)
	MOVQ $0, 8(R13)
	ADDQ $16, R13
	DECQ BX
	JNE  undef
gen:
	// BX: the generator, running the frame; R12 the next cell.
	LEAQ (DX)(R10*1), BX
	MOVQ $const_hkGenHeader, AX
	MOVQ AX, (SI)(BX*1)
	MOVQ $const_hkGenRunning, 8(SI)(BX*1)
	MOVL const_hkScratch0(SI), AX
	SHLQ $32, AX
	MOVQ AX, 16(SI)(BX*1)
	MOVQ DX, 24(SI)(BX*1)
	MOVQ $0, 32(SI)(BX*1)
	LEAQ const_hkGenTotal(BX), R12
	// R13: the handler stack its first try pushes on, made ahead as enterGenHandlers makes it.
	XORL R13, R13
	BTL  $const_hkAsyncTryBit, const_hkFnTabFlags(R9)
	JCC  prom
	MOVQ R12, R13
	MOVQ $const_hkHandlersHeader, AX
	MOVQ AX, (SI)(R13*1)
	MOVOU X0, 8(SI)(R13*1)
	MOVOU X0, 24(SI)(R13*1)
	MOVOU X0, 40(SI)(R13*1)
	MOVOU X0, 56(SI)(R13*1)
	MOVOU X0, 72(SI)(R13*1)
	MOVOU X0, 88(SI)(R13*1)
	MOVOU X0, 104(SI)(R13*1)
	MOVOU X0, 120(SI)(R13*1)
	ADDQ $const_hkHandlersTotal, R12
prom:
	// R12: the result promise's object, R10 its cell, as handPromiseThen makes a derived one.
	LEAQ const_hkExoObjTotal(R12), R10
	MOVQ $const_hkExoObjHeader, AX
	MOVQ AX, (SI)(R12*1)
	MOVQ $0, 8(SI)(R12*1)
	MOVQ $0, 16(SI)(R12*1)
	MOVQ $0, 24(SI)(R12*1)
	MOVQ $0, const_hkEntriesStart(SI)(R12*1)
	MOVL const_hkPromiseProto(SI), AX
	MOVL AX, const_hkObjProto(SI)(R12*1)
	MOVL R10, const_hkObjInt(SI)(R12*1)
	MOVQ $const_hkPromHeader, AX
	MOVQ AX, (SI)(R10*1)
	MOVQ $0, 8(SI)(R10*1)
	MOVQ R12, AX
	SHLQ $32, AX
	MOVQ AX, 16(SI)(R10*1)
	MOVOU X0, 24(SI)(R10*1)
	// CX: the reaction, of no source yet, settling the promise, resuming the generator, the
	// continuation data current.
	LEAQ const_hkPromTotal(R10), CX
	MOVQ $const_hkReactHeader, AX
	MOVQ AX, (SI)(CX*1)
	MOVQ $const_hkReactAsync, 8(SI)(CX*1)
	MOVQ R10, AX
	SHLQ $32, AX
	MOVQ AX, 16(SI)(CX*1)
	MOVQ BX, 24(SI)(CX*1)
	MOVQ $const_hkKindUndef, const_hkReactFulfill(SI)(CX*1)
	MOVQ $0, const_hkReactFulfill+8(SI)(CX*1)
	MOVQ $const_hkKindUndef, const_hkReactReject(SI)(CX*1)
	MOVQ $0, const_hkReactReject+8(SI)(CX*1)
	MOVOU const_hkContinuation(SI), X1
	MOVOU X1, const_hkReactCtx(SI)(CX*1)
	MOVQ CX, const_hkACReact(SI)(R15*1)
	// The handler stack: the caller's kept, with the realm; a body with a try runs on its own.
	MOVQ const_hkHandlerSP(SI), AX
	MOVQ AX, const_hkACHSP(SI)(R15*1)
	MOVL const_hkHandlerStack(SI), AX
	MOVBLZX const_hkRealm(SI), R12
	SHLQ $32, R12
	ORQ  R12, AX
	TESTL R13, R13
	JEQ  hkeep
	BTSQ $63, AX
	MOVL R13, const_hkHandlerStack(SI)
	MOVQ $const_hkAsyncHandlerSP, R12
	MOVQ R12, const_hkHandlerSP(SI)
hkeep:
	MOVQ AX, const_hkACHStack(SI)(R15*1)
	// The record a sentinel naming the generator, the charge frame its word1; HdrCurrent the heap
	// frame and the function.
	MOVL const_hkFnTabMeta(R9), AX
	LEAQ const_hkCellHeader(SI)(DX*1), DI
	MOVQ $const_hkSentinelRec, R12
	ORQ  BX, R12
	MOVQ R12, (DI)(AX*1)
	MOVQ R15, 8(DI)(AX*1)
	MOVL const_hkScratch0(SI), AX
	SHLQ $32, AX
	ORQ  DX, AX
	MOVQ AX, const_hkCurrent(SI)
	MOVQ AX, const_hkACEntry(SI)(R15*1)
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	MOVQ (R9), AX
	JMP  AX
handoff:
	HANDOFF

// handAsyncEnd: the end of the first segment of an async function's body that handAsyncCall entered,
// from its return stub (AX 0, the result in the window's slot 0) or an await's park (AX the park's
// code, the operand in the scratch words), R10 the record's word1, the charge frame (R15 from here).
// The record goes back to a plain sentinel. A body with a stack of its own parks it in its generator
// and gives the caller's back; the generator is suspended or completed. A return of a primitive
// fulfills the promise; an await of a primitive or of a promise of %Promise.prototype% with no own
// property parks as the drain parks it. The charge frame popped, the caller resumes with the promise
// as the call's result. Any other end, a generator a collection made old, a stack Go made (pinned,
// which only Go parks) and a realm switched by the body hand the call to Go through the instruction's handoff (mem.HostCallAsync, the
// charge frame's ref in HdrScratch0; asyncCallOp), the end's code and value in the charge frame.
TEXT ·handAsyncEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R10, R15
	MOVQ AX, const_hkACCode(SI)(R15*1)
	MOVQ const_hkACEntry(SI)(R15*1), DX
	MOVQ DX, BX
	SHRQ $32, BX
	SHLQ $const_hkFnTabShift, BX
	ADDL const_hkFnTab(SI), BX
	MOVL const_hkFnTabMeta(SI)(BX*1), R9
	MOVL DX, DI
	LEAQ const_hkCellHeader(SI)(DI*1), DI
	MOVQ $0, 8(DI)(R9*1)
	// X1: the operand (the park's scratch words) or the result (the window's slot 0).
	MOVOU const_hkScratch2(SI), X1
	TESTQ AX, AX
	JNE  value
	MOVOU (DI), X1
value:
	MOVOU X1, const_hkACResult(SI)(R15*1)
	// CX: the reaction, R8 its address, R11 the generator's.
	MOVQ const_hkACReact(SI)(R15*1), CX
	LEAQ (SI)(CX*1), R8
	MOVL const_hkReactGen(R8), R11
	ADDQ SI, R11
	BTQ  $63, const_hkACHStack(SI)(R15*1)
	JCC  state
	// Its own stack back in the generator (none when no handler is live: a spare), the caller's
	// restored.
	MOVL const_hkHandlerStack(SI), BX
	TESTL BX, BX
	JEQ  hpark
	TESTB $const_hkPinned, const_hkGCFlags(SI)(BX*1)
	JNE  togo
	MOVL const_hkHandlerSP(SI), R10
	TESTL R10, R10
	JNE  hpark
	MOVL const_hkSpareHandlers(SI), R10
	MOVL R10, const_hkCellHeader(SI)(BX*1)
	MOVL BX, const_hkSpareHandlers(SI)
	XORL BX, BX
hpark:
	MOVL BX, const_hkGenHandlers(R11)
	MOVL const_hkHandlerSP(SI), BX
	MOVL BX, const_hkGenHandlerSP(R11)
	MOVQ const_hkACHSP(SI)(R15*1), BX
	MOVQ BX, const_hkHandlerSP(SI)
	MOVL const_hkACHStack(SI)(R15*1), BX
	MOVL BX, const_hkHandlerStack(SI)
state:
	MOVL $const_hkGenSuspended, BX
	TESTQ AX, AX
	JNE  gstate
	MOVL $const_hkGenCompleted, BX
gstate:
	MOVL BX, const_hkGenState(R11)
	// A collection while the body ran made the call's cells old: Go ends the call, and remembers the
	// generator, whose stack word was just written.
	TESTB $const_hkOld, const_hkGCFlags(R11)
	JNE  togo
	MOVBLZX const_hkRealm(SI), BX
	CMPB BL, const_hkACHStack+4(SI)(R15*1)
	JNE  togo
	TESTQ AX, AX
	JNE  park
	// Returned: a primitive fulfills the promise, which nothing else names yet.
	MOVQ const_hkACResult(SI)(R15*1), BX
	CMPQ BX, $const_hkKindObject
	JEQ  togo
	CMPQ BX, $const_hkKindFunction
	JEQ  togo
	MOVL const_hkReactDerived(R8), BX
	MOVL $const_hkPromFulfilled, const_hkPromState(SI)(BX*1)
	MOVOU X1, const_hkPromResult(SI)(BX*1)
	JMP  deliver
park:
	// The drain's await park (drain_await_amd64.h): R9 the realm's
	// %Promise.prototype% while its protector holds; R10 the awaited promise's cell, R11 its address.
	MOVL const_hkPromiseProto(SI), R9
	TESTL R9, R9
	JEQ  togo
	MOVQ const_hkACResult(SI)(R15*1), BX
	CMPQ BX, $const_hkKindObject
	JEQ  awprom
	CMPQ BX, $const_hkKindFunction
	JEQ  togo
	MOVQ const_hkHeapNext(SI), DI
	LEAQ const_hkExoObjTotal(DI), R10
	LEAQ const_hkPromTotal(R10), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  togo
	MOVQ BX, const_hkHeapNext(SI)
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
	MOVOU X1, const_hkPromResult(R11)
	JMP  queue
awprom:
	MOVL const_hkACResult+8(SI)(R15*1), BX
	CMPL const_hkObjProto(SI)(BX*1), R9
	JNE  togo
	CMPL const_hkObjCount(SI)(BX*1), $0
	JNE  togo
	MOVL const_hkObjInt(SI)(BX*1), R10
	TESTL R10, R10
	JEQ  togo
	LEAQ (SI)(R10*1), R11
	CMPB (R11), $const_hkTagPromise
	JNE  togo
	MOVL const_hkPromState(R11), BX
	TESTL BX, BX
	JNE  settled
	LEAQ const_hkPromTail(R10), DX
	TESTB $const_hkOld, const_hkGCFlags(SI)(R10*1)
	JEQ  tail
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  togo
	JMP  tail
settled:
	TESTL $const_hkPromHandled, (R11)
	JNE  queue
	CMPL BX, $const_hkPromRejected
	JEQ  togo
queue:
	MOVQ $const_hkJobTail, DX
tail:
	// DI: the tail, whose next word takes the reaction (young: no barrier for its own words).
	MOVL (SI)(DX*1), DI
	TESTL DI, DI
	JEQ  join
	TESTB $const_hkOld, const_hkGCFlags(SI)(DI*1)
	JEQ  join
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(DI*1)
	JEQ  togo
join:
	MOVL R10, const_hkReactSource(R8)
	MOVL $0, const_hkReactNext(R8)
	MOVOU const_hkContinuation(SI), X1
	MOVOU X1, const_hkReactCtx(R8)
	ORL  $const_hkPromHandled, (R11)
	MOVL CX, (SI)(DX*1)
	TESTL DI, DI
	JNE  link
	MOVL CX, -4(SI)(DX*1)
	JMP  deliver
link:
	MOVL CX, const_hkReactNext(SI)(DI*1)
deliver:
	// The charge frame popped, the caller's activation back, the promise in the out slot.
	MOVL const_hkReactDerived(R8), BX
	MOVL const_hkPromObj(SI)(BX*1), R12
	MOVQ R15, const_hkStackSP(SI)
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVL AX, DI
	LEAQ const_hkFrameHeader(SI)(DI*1), DI
	SHRQ $32, AX
	SHLQ $const_hkFnTabShift, AX
	ADDL const_hkFnTab(SI), AX
	MOVL const_hkFnTabConsts(SI)(AX*1), DX
	ADDQ SI, DX
	OUTSLOT(BX)
	MOVQ $const_hkKindObject, (BX)
	MOVQ R12, 8(BX)
	JMP  R11
togo:
	// The instruction's handoff, which the driver answers with the call's end (asyncCallOp).
	MOVB $const_hkHostCallAsync, const_hkHostCall(SI)
	MOVQ R15, const_hkScratch0(SI)
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVL AX, DI
	LEAQ const_hkFrameHeader(SI)(DI*1), DI
	HANDOFF
