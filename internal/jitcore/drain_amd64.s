#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// func drainJobs(arena *byte, st *DrainState) uint64
//
// DrainJobs's loop. The handler's code is entered as callNative enters code (DI its window, SI the
// arena, DX its constant pool, R14 g) with a CALL, and comes back here at its return or exit; the
// arena and st are reloaded from the arguments after it. BX is the table entry's register and saved
// in the frame's slot, as callNative saves it.
TEXT ·drainJobs(SB), NOSPLIT, $8-24
	NO_LOCAL_POINTERS
	MOVQ BX, 0(SP)
	MOVQ (TLS), R14
loop:
	MOVQ arena+0(FP), SI
	MOVQ st+8(FP), R13
	MOVQ $0, const_hkDrainFinally(R13)
	MOVQ const_hkDrainStart(R13), AX
	TESTQ AX, AX
	JNE  awstart
	// AX: the reaction at the head, R8 its address.
	MOVL const_hkJobHead(SI), AX
	TESTL AX, AX
	JEQ  empty
	LEAQ (SI)(AX*1), R8
	CMPL const_hkReactKind(R8), $const_hkReactAsync
	JEQ  await
	CMPL const_hkReactKind(R8), $const_hkReactNormal
	JNE  kinds
	CMPL const_hkReactCap(R8), $0
	JNE  skipped
	MOVL const_hkReactDerived(R8), R9
	TESTL R9, R9
	JEQ  skipped
	// R10: the source's address, DX its state; R11 the outcome's handler.
	MOVL const_hkReactSource(R8), CX
	LEAQ (SI)(CX*1), R10
	MOVL const_hkPromState(R10), DX
	LEAQ const_hkReactFulfill(R8), R11
	CMPL DX, $const_hkPromFulfilled
	JEQ  handler
	CMPL DX, $const_hkPromRejected
	JNE  skipped
	LEAQ const_hkReactReject(R8), R11
handler:
	CMPQ (R11), $const_hkKindFunction
	JNE  pass
	// R12: the handler's flat id, as handCall finds it.
	MOVL 8(R11), CX
	MOVL const_hkObjFlags(SI)(CX*1), R12
	SHRL $const_hkFuncIDShift, R12
	JEQ  fcell
	DECL R12
fnid:
	// BX: its native table entry.
	CMPL R12, const_hkFnTab+4(SI)
	JCC  skipped
	MOVL R12, CX
	SHLQ $const_hkFnTabShift, CX
	MOVL const_hkFnTab(SI), BX
	ADDQ CX, BX
	ADDQ SI, BX
	CMPQ (BX), $0
	JEQ  skipped
	TESTL $const_hkDrainArgsBad, const_hkFnTabFlags(BX)
	JNE  skipped
	MOVBLZX const_hkFnTabFlags+1(BX), CX
	CMPB CL, const_hkRealm(SI)
	JNE  skipped
	// DI: the stack pointer, CX past the frame.
	MOVQ const_hkStackSP(SI), DI
	MOVL const_hkFnTabFrame(BX), CX
	ADDQ DI, CX
	CMPQ CX, const_hkStackLimit(SI)
	JHI  skipped
	// Taken: off the queue, the continuation data the reaction's.
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  popped
	MOVL $0, const_hkJobTail(SI)
popped:
	MOVQ AX, const_hkDrainReact(R13)
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVBLZX const_hkRealm(SI), DX
	MOVQ DX, const_hkDrainRealm(R13)
	MOVQ R12, DX
	SHLQ $32, DX
	ORQ  DI, DX
	MOVQ DX, const_hkDrainEntry(R13)
	// The frame, as mem.PushFrame writes it; R12 its window.
	MOVQ CX, const_hkStackSP(SI)
	MOVL DI, (SI)(DI*1)
	MOVL const_hkFnTabFrame(BX), CX
	SUBL $const_hkFrameHeader, CX
	SHRL $4, CX
	MOVL CX, 4(SI)(DI*1)
	LEAQ const_hkFrameHeader(SI)(DI*1), R12
	// The source's result the first parameter (onFinally's: undefined), undefined the others.
	CMPQ const_hkDrainFinally(R13), $0
	JNE  noarg
	TESTQ R10, R10
	JEQ  noarg
	MOVQ const_hkPromResult(R10), X1; MOVHPS (const_hkPromResult+8)(R10), X1
	JMP  arg
noarg:
	MOVQ $const_hkKindUndef, CX
	MOVQ CX, X1
arg:
	MOVL const_hkFnTabParams(BX), CX
	MOVQ R12, R9
	TESTL CX, CX
	JEQ  zero
	MOVQ X1, (R9); MOVHPS X1, 8(R9)
	ADDQ $16, R9
	DECL CX
undef:
	TESTL CX, CX
	JEQ  zero
	MOVQ $const_hkKindUndef, (R9)
	MOVQ $0, 8(R9)
	ADDQ $16, R9
	DECL CX
	JMP  undef
zero:
	TESTL $const_hkFnNoZero, const_hkFnTabFlags(BX)
	JNE  meta
	MOVL const_hkFnTabParams(BX), CX
	SHLQ $4, CX
	LEAQ (R12)(CX*1), R9
	NEGQ CX
	ADDL const_hkFnTabZero(BX), CX
	JLE  meta
	XORPS X0, X0
zloop:
	MOVQ X0, (R9); MOVHPS X0, 8(R9)
	ADDQ $16, R9
	SUBQ $16, CX
	JNE  zloop
meta:
	// The sentinel record, this (a sloppy callee's the global object), the function.
	MOVL const_hkFnTabMeta(BX), CX
	ADDQ R12, CX
	MOVQ $const_hkSentinelRec, DX
	MOVQ DX, (CX)
	MOVQ $0, 8(CX)
	TESTL $const_hkFnStrict, const_hkFnTabFlags(BX)
	JEQ  sloppy
	MOVQ $const_hkKindUndef, 16(CX)
	MOVQ $0, 24(CX)
	JMP  fn
sloppy:
	MOVQ $const_hkKindObject, 16(CX)
	MOVQ const_hkGlobalVal(SI), DX
	MOVQ DX, 24(CX)
fn:
	MOVQ (R11), X0; MOVHPS 8(R11), X0
	MOVQ X0, 32(CX); MOVHPS X0, (32+8)(CX)
	MOVQ const_hkDrainEntry(R13), DX
	MOVQ DX, const_hkCurrent(SI)
	MOVQ const_hkHandlerSP(SI), DX
	MOVQ DX, const_hkDrainHSP(R13)
	MOVQ R12, DI
	MOVL const_hkFnTabConsts(BX), DX
	ADDQ SI, DX
	MOVQ (BX), AX
	CALL AX
	MOVQ arena+0(FP), SI
	MOVQ st+8(FP), R13
	MOVQ AX, const_hkDrainCode(R13)
	TESTQ AX, AX
	JNE  exited
	MOVQ const_hkDrainEntry(R13), DX
	CMPQ DX, const_hkCurrent(SI)
	JNE  exited
	// Returned: the result from the window's slot 0, the frame popped, the handler stack's depth back.
	MOVL DX, DX
	MOVQ const_hkFrameHeader(SI)(DX*1), X1; MOVHPS (const_hkFrameHeader+8)(SI)(DX*1), X1
	MOVL (SI)(DX*1), CX
	MOVQ CX, const_hkStackSP(SI)
	MOVQ const_hkDrainHSP(R13), CX
	MOVL CX, const_hkHandlerSP(SI)
	MOVQ X1, const_hkDrainResult(R13); MOVHPS X1, (const_hkDrainResult+8)(R13)
	MOVBLZX const_hkRealm(SI), CX
	CMPQ CX, const_hkDrainRealm(R13)
	JNE  returned
	CMPQ const_hkDrainFinally(R13), $0
	JNE  finstep
	MOVQ const_hkDrainReact(R13), AX
	MOVL const_hkReactDerived(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  loop
	JMP  settle
finstep:
	// onFinally returned: the rest of its thunk.
	CALL ·drainFinally(SB)
	TESTL CX, CX
	JEQ  settle
	JMP  returned
pass:
	// No handler: a fulfillment passes through (the loop's settle resolves with an object), a
	// rejection through drainRejected.
	CMPL DX, $const_hkPromFulfilled
	JNE  rejected
	MOVQ const_hkPromResult(R10), CX
	CMPQ CX, $const_hkKindFunction
	JEQ  skipped
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  ppopped
	MOVL $0, const_hkJobTail(SI)
ppopped:
	MOVQ AX, const_hkDrainReact(R13)
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVQ const_hkPromResult(R10), X1; MOVHPS (const_hkPromResult+8)(R10), X1
	MOVQ X1, const_hkDrainResult(R13); MOVHPS X1, (const_hkDrainResult+8)(R13)
settle:
	// Fulfill the derived promise R9 with the result, a value no then is read of, unless settled; an
	// old promise or job-queue tail outside the remembered set goes to Go (mem.Barrier).
	MOVQ const_hkDrainResult(R13), CX
	CMPQ CX, $const_hkKindObject
	JEQ  adopt
	CMPQ CX, $const_hkKindFunction
	JEQ  returned
fulfill:
	LEAQ (SI)(R9*1), R10
	CMPL const_hkPromState(R10), $0
	JNE  loop
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JEQ  dok
	TESTB $const_hkRemembered, const_hkGCFlags(R10)
	JEQ  returned
dok:
	MOVL const_hkPromHead(R10), DX
	MOVL const_hkJobTail(SI), R11
	TESTL DX, DX
	JEQ  write
	TESTL R11, R11
	JEQ  write
	TESTB $const_hkOld, const_hkGCFlags(SI)(R11*1)
	JEQ  write
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R11*1)
	JEQ  returned
write:
	MOVL $const_hkPromFulfilled, const_hkPromState(R10)
	MOVQ const_hkDrainResult(R13), X1; MOVHPS (const_hkDrainResult+8)(R13), X1
	MOVQ X1, const_hkPromResult(R10); MOVHPS X1, (const_hkPromResult+8)(R10)
	TESTL DX, DX
	JEQ  loop
	MOVL const_hkPromTail(R10), R12
	MOVL $0, const_hkPromHead(R10)
	MOVL $0, const_hkPromTail(R10)
	TESTL R11, R11
	JNE  link
	MOVL DX, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL DX, const_hkReactNext(SI)(R11*1)
tail:
	MOVL R12, const_hkJobTail(SI)
	JMP  loop
fcell:
	MOVL const_hkObjInt(SI)(CX*1), CX
	CMPB (SI)(CX*1), $const_hkTagFuncCell
	JNE  resolver
	CMPL const_hkFuncKind(SI)(CX*1), $const_hkFuncKindJS
	JNE  skipped
	MOVL const_hkFuncTarget(SI)(CX*1), R12
	JMP  fnid
rejected:
	CALL ·drainRejected(SB)
	TESTL CX, CX
	JEQ  loop
	JMP  skipped
adopt:
	CALL ·drainAdopt(SB)
	TESTL CX, CX
	JEQ  loop
	CMPL CX, $2
	JEQ  fulfill
	JMP  returned
resolver:
	TESTQ R10, R10
	JEQ  skipped
	CALL ·drainResolver(SB)
	TESTL CX, CX
	JEQ  rdone
	CMPL CX, $3
	JEQ  handler
	CMPL CX, $2
	JNE  skipped
	MOVL const_hkReactDerived(R8), R9
	JMP  settle
rdone:
	MOVQ $const_hkKindUndef, const_hkDrainResult(R13)
	MOVQ $0, const_hkDrainResult+8(R13)
	MOVL const_hkReactDerived(R8), R9
	JMP  settle
kinds:
	// A callable job (value.ReactCallback): its function the handler, of no source (R10 0), called
	// with no argument; its result goes nowhere (no derived promise).
	CMPL const_hkReactKind(R8), $const_hkReactCallback
	JNE  more
	LEAQ const_hkReactFulfill(R8), R11
	XORL R10, R10
	JMP  handler
more:
	CALL ·drainMore(SB)
	TESTL CX, CX
	JEQ  loop
	CMPL CX, $2
	JNE  skipped
	JMP  settle
empty:
	MOVQ $0, ret+16(FP)
	MOVQ 0(SP), BX
	RET
skipped:
	MOVQ $const_hkDrainSkipped, CX
	ORQ  AX, CX
	MOVQ CX, ret+16(FP)
	MOVQ 0(SP), BX
	RET
exited:
	MOVQ const_hkDrainReact(R13), AX
	MOVQ $const_hkDrainExited, CX
	ORQ  AX, CX
	MOVQ CX, ret+16(FP)
	MOVQ 0(SP), BX
	RET
returned:
	MOVQ const_hkDrainReact(R13), AX
	MOVQ $const_hkDrainReturned, CX
	ORQ  AX, CX
	MOVQ CX, ret+16(FP)
	MOVQ 0(SP), BX
	RET

#include "drain_await_amd64.h"
