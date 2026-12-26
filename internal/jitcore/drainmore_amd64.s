#include "textflag.h"
#include "go_asm.h"

// func drainMore()
//
// drainJobs's step for a job at the head that is not a .then reaction, SI the arena, AX the job and
// R8 its address (kept, as R13 and R14 are): CX is 0 when the job is done and off the queue, 2 when
// the loop is to resolve the derived promise R9 with DrainState.Result, 1 when Go is to run it
// (nothing written). The jobs it does are drainmore_arm64.s's.
TEXT ·drainMore(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkReactKind(R8), CX
	CMPL CX, $const_hkReactResolveThenable
	JEQ  thenable
	CMPL CX, $const_hkReactBound
	JEQ  bound
	CMPL CX, $const_hkReactBoundOne
	JNE  gobail
bound:
	MOVL const_hkReactSource(R8), CX
	MOVL const_hkPromState(SI)(CX*1), DX
	LEAQ const_hkReactFulfill(R8), R11
	CMPL DX, $const_hkPromFulfilled
	JEQ  bhandler
	CMPL DX, $const_hkPromRejected
	JNE  gobail
	LEAQ const_hkReactReject(R8), R11
bhandler:
	CMPQ (R11), $const_hkKindFunction
	JEQ  step
	CMPL const_hkReactDerived(R8), $0
	JNE  bderived
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  done
	MOVL $0, const_hkJobTail(SI)
done:
	XORL CX, CX
	RET
bderived:
	// The derived promise promise hooks had made, to take a fulfillment: R9 the promise, the value in
	// DrainState.Result; the loop resolves it (2).
	CMPL DX, $const_hkPromFulfilled
	JNE  gobail
	MOVL const_hkReactDerived(R8), R9
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  bpopped
	MOVL $0, const_hkJobTail(SI)
bpopped:
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVQ AX, const_hkDrainReact(R13)
	MOVL const_hkReactSource(R8), CX
	MOVQ const_hkPromResult(SI)(CX*1), X1; MOVHPS (const_hkPromResult+8)(SI)(CX*1), X1
	MOVQ X1, const_hkDrainResult(R13); MOVHPS X1, (const_hkDrainResult+8)(R13)
	MOVL $2, CX
	RET
thenable:
	// then: the function whose kernel is HandPromiseThen.
	CMPQ const_hkReactFulfill(R8), $const_hkKindFunction
	JNE  gobail
	MOVL const_hkReactFulfill+8(R8), CX
	MOVL const_hkObjInt(SI)(CX*1), CX
	TESTL CX, CX
	JEQ  gobail
	CMPB (SI)(CX*1), $const_hkTagFuncCell
	JNE  gobail
	CMPL const_hkFuncKind(SI)(CX*1), $const_hkFuncKindHost
	JNE  gobail
	MOVL const_hkFuncFlags(SI)(CX*1), DX
	SHRL $const_hkNativeShift, DX
	CMPL DX, $(const_hkHandPromiseThen+1)
	JNE  gobail
	// The thenable: no own property, the protected %Promise.prototype%; R9 its cell, R10 the cell's
	// address, R12 its tag word.
	CMPQ const_hkReactReject(R8), $const_hkKindObject
	JNE  gobail
	MOVL const_hkReactReject+8(R8), CX
	MOVL const_hkPromiseProto(SI), DX
	TESTL DX, DX
	JEQ  gobail
	CMPL const_hkObjProto(SI)(CX*1), DX
	JNE  gobail
	CMPL const_hkObjCount(SI)(CX*1), $0
	JNE  gobail
	MOVL const_hkObjInt(SI)(CX*1), R9
	TESTL R9, R9
	JEQ  gobail
	LEAQ (SI)(R9*1), R10
	MOVL (R10), R12
	CMPB (R10), $const_hkTagPromise
	JNE  gobail
	// The reaction, written below, young or remembered.
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  ryoung
	TESTB $const_hkRemembered, const_hkGCFlags(R8)
	JEQ  gobail
ryoung:
	MOVL const_hkPromState(R10), DX
	TESTL DX, DX
	JNE  tsettled
	// Pending: R11 the offset of the thenable's tail word, written with its head word.
	LEAQ const_hkPromTail(R9), R11
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JEQ  ttail
	TESTB $const_hkRemembered, const_hkGCFlags(R10)
	JEQ  gobail
	JMP  ttail
tsettled:
	// Settled: R11 the job queue's tail word.
	TESTL $const_hkPromHandled, R12
	JNE  tqueued
	CMPL DX, $const_hkPromRejected
	JEQ  gobail
tqueued:
	MOVQ $const_hkJobTail, R11
ttail:
	// DX: the tail whose next word takes the reaction, none when it is the reaction itself (alone
	// on the queue, which it leaves).
	MOVL (SI)(R11*1), DX
	CMPL DX, AX
	JNE  tbarrier
	XORL DX, DX
tbarrier:
	TESTL DX, DX
	JEQ  tcommit
	TESTB $const_hkOld, const_hkGCFlags(SI)(DX*1)
	JEQ  tcommit
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(DX*1)
	JEQ  gobail
tcommit:
	MOVL const_hkReactNext(R8), CX
	MOVL CX, const_hkJobHead(SI)
	TESTL CX, CX
	JNE  tpopped
	MOVL $0, const_hkJobTail(SI)
tpopped:
	ORL  $const_hkPromHandled, R12
	MOVL R12, (R10)
	MOVL $const_hkReactNormal, const_hkReactKind(R8)
	MOVL R9, const_hkReactSource(R8)
	MOVL $0, const_hkReactNext(R8)
	MOVQ $const_hkKindUndef, const_hkReactFulfill(R8)
	MOVQ $0, const_hkReactFulfill+8(R8)
	MOVQ $const_hkKindUndef, const_hkReactReject(R8)
	MOVQ $0, const_hkReactReject+8(R8)
	MOVL AX, (SI)(R11*1)
	TESTL DX, DX
	JNE  tlink
	MOVL AX, -4(SI)(R11*1)
	JMP  done
tlink:
	MOVL AX, const_hkReactNext(SI)(DX*1)
	JMP  done
gobail:
	MOVL $1, CX
	RET
step:
	JMP  ·drainStep(SB)
