// handAsyncCall: handCall's arm for a callee whose native table entry flags FnTabFlagAsync, an
// async function of the running realm, called as makeAsync calls it with no Go (R8 the this slot's
// offset, R9 the entry, the flat id in hkScratch0): its heap frame (a zeroed window, the
// parameters, undefined for the missing ones, this as handCall binds it, the function, new.target
// undefined), its generator running, its handler stack made ahead when its code has a try
// (FnTabFlagAsyncTry), its result promise and the reaction its first await parks with, all bumped
// from the allocation buffer. The body runs from its code's start as DrainJobs runs an await's
// resume: its activation charged to the call stack by a frame that keeps the kernel's state
// (jitcore.AsyncCall*, its ref in R15, which the body preserves, and the return address the call
// replaces, so a call nested in the body takes no machine stack), its handler stack swapped in, a
// sentinel record naming its generator. An await of a primitive or of a promise of
// %Promise.prototype% with no own property parks as the drain parks it, a return of a primitive
// fulfills the promise, and the promise is the call's result. A park or return machine code does
// not finish and a body that exits hand the call to Go through the instruction's handoff
// (mem.HostCallAsync, the frame's ref in HdrScratch0; asyncCallOp). ITERSTEP's call (CX bit 62), no
// promise protector, a primitive sloppy this, a full stack or buffer hand off.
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
	CMPW const_hkAsyncBodies(SI), $-1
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
	MOVOU X0, 152(SI)(AX*1)
	MOVOU X0, 168(SI)(AX*1)
	MOVOU X0, 184(SI)(AX*1)
	MOVOU X0, 200(SI)(AX*1)
	MOVOU X0, 216(SI)(AX*1)
	LEAQ const_hkAsyncAcct(AX), BX
	MOVQ BX, const_hkStackSP(SI)
	MOVQ R11, const_hkACResume(SI)(AX*1)
	MOVQ const_hkCurrent(SI), BX
	MOVQ BX, const_hkACCaller(SI)(AX*1)
	MOVQ R15, const_hkACPrev(SI)(AX*1)
	MOVQ AX, R15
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
	JCC  spare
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
	JMP  prom
spare:
	// No try of its own: a spare stack, if any, for the pushes of the functions it calls.
	MOVL const_hkSpareHandlers(SI), R13
	TESTL R13, R13
	JEQ  prom
	MOVL const_hkCellHeader(SI)(R13*1), AX
	MOVL AX, const_hkSpareHandlers(SI)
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
	// The handler stack: the caller's kept, the generator's in (the cell's word cleared while it runs).
	MOVQ const_hkHandlerSP(SI), AX
	MOVQ AX, const_hkACHSP(SI)(R15*1)
	MOVL const_hkHandlerStack(SI), AX
	MOVBLZX const_hkRealm(SI), R12
	SHLQ $32, R12
	ORQ  R12, AX
	MOVQ AX, const_hkACHStack(SI)(R15*1)
	MOVL R13, const_hkHandlerStack(SI)
	XORL AX, AX
	TESTL R13, R13
	JEQ  hsp
	MOVL 4(SI)(R13*1), AX
	SUBL $const_hkCellHeader, AX
	SHRL $const_hkHandlerRecShift, AX
	SHLQ $32, AX
hsp:
	MOVQ AX, const_hkHandlerSP(SI)
	// The record a sentinel naming the generator; HdrCurrent the heap frame and the function.
	MOVL const_hkFnTabMeta(R9), AX
	LEAQ const_hkCellHeader(SI)(DX*1), DI
	MOVQ $const_hkSentinelRec, R12
	ORQ  BX, R12
	MOVQ R12, (DI)(AX*1)
	MOVQ $0, 8(DI)(AX*1)
	MOVL const_hkScratch0(SI), AX
	SHLQ $32, AX
	ORQ  DX, AX
	MOVQ AX, const_hkCurrent(SI)
	MOVQ AX, const_hkACEntry(SI)(R15*1)
	POPQ AX
	MOVQ AX, const_hkACLink(SI)(R15*1)
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	MOVQ (R9), AX
	INCW const_hkAsyncBodies(SI)
	CALL AX
	DECW const_hkAsyncBodies(SI)
	// A park at an await or a return at the entry frame ends the call here.
	MOVQ AX, const_hkACCode(SI)(R15*1)
	MOVQ const_hkACEntry(SI)(R15*1), DX
	MOVQ const_hkCurrent(SI), R10
	CMPQ DX, R10
	JNE  exited
	TESTQ AX, AX
	JEQ  ended
	CMPQ AX, $const_hkParkAwait
	JNE  exited
ended:
	// Suspended or completed, its handler stack back in it, the caller's restored. CX: the reaction,
	// R8 its address, R11 the generator's.
	MOVQ const_hkACReact(SI)(R15*1), CX
	LEAQ (SI)(CX*1), R8
	MOVL const_hkReactGen(R8), R11
	ADDQ SI, R11
	MOVL $const_hkGenSuspended, BX
	TESTQ AX, AX
	JNE  state
	MOVL $const_hkGenCompleted, BX
state:
	MOVL BX, const_hkGenState(R11)
	MOVL const_hkHandlerStack(SI), BX
	MOVL const_hkHandlerSP(SI), R10
	TESTL R10, R10
	JNE  hpark
	TESTL BX, BX
	JEQ  hpark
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
	// X1: the operand (the park's scratch words) or the result (the window's slot 0).
	MOVOU const_hkScratch2(SI), X1
	TESTQ AX, AX
	JNE  value
	MOVL DX, BX
	MOVOU const_hkCellHeader(SI)(BX*1), X1
value:
	MOVOU X1, const_hkACResult(SI)(R15*1)
	MOVBLZX const_hkRealm(SI), BX
	CMPL BX, const_hkACHStack+4(SI)(R15*1)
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
	// The drain's await park (drain_await_amd64.h): R12 the tenure boundary, R9 the realm's
	// %Promise.prototype% while its protector holds; R10 the awaited promise's cell, R11 its address.
	MOVL const_hkSweepMirror(SI), BX
	TESTL BX, BX
	JEQ  togo
	MOVL const_hkTenure(SI)(BX*1), R12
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
	CMPL R10, R12
	JCC  tail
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
	CMPL DI, R12
	JCC  join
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
	MOVQ const_hkACLink(SI)(R15*1), AX
	PUSHQ AX
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVQ const_hkACPrev(SI)(R15*1), R15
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
exited:
	// The body exited: its exit's activation, mark and scratch words kept, its handler stack parked
	// in its generator, the caller's back; the frame stays for Go to finish the body.
	MOVQ R10, const_hkACCurrent(SI)(R15*1)
	MOVBLZX const_hkHostCall(SI), BX
	MOVQ BX, const_hkACHostCall(SI)(R15*1)
	MOVQ const_hkScratch0(SI), BX
	MOVQ BX, const_hkACScratch0(SI)(R15*1)
	MOVQ const_hkScratch1(SI), BX
	MOVQ BX, const_hkACScratch1(SI)(R15*1)
	MOVQ const_hkACReact(SI)(R15*1), CX
	MOVL const_hkReactGen(SI)(CX*1), R11
	ADDQ SI, R11
	MOVL const_hkHandlerStack(SI), BX
	MOVL BX, const_hkGenHandlers(R11)
	MOVL const_hkHandlerSP(SI), BX
	MOVL BX, const_hkGenHandlerSP(R11)
	MOVQ const_hkACHSP(SI)(R15*1), BX
	MOVQ BX, const_hkHandlerSP(SI)
	MOVL const_hkACHStack(SI)(R15*1), BX
	MOVL BX, const_hkHandlerStack(SI)
	JMP  hand
togo:
	MOVQ $0, const_hkACCurrent(SI)(R15*1)
hand:
	// The instruction's handoff, which the driver answers with the call's end (asyncCallOp).
	MOVB $const_hkHostCallAsync, const_hkHostCall(SI)
	MOVQ R15, const_hkScratch0(SI)
	MOVQ const_hkACLink(SI)(R15*1), AX
	PUSHQ AX
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVQ const_hkACPrev(SI)(R15*1), R15
	MOVL AX, DI
	LEAQ const_hkFrameHeader(SI)(DI*1), DI
handoff:
	HANDOFF
