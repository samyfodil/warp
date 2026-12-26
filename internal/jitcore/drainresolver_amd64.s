#include "textflag.h"
#include "go_asm.h"

// func drainResolver()
//
// drainJobs's step for a .then reaction whose handler for the outcome is not a JavaScript function,
// SI the arena, R13 the DrainState, AX the job, R8 its address, R10 its source's address and CX the
// handler's internal cell (SI, R13, AX, R8, R10 and R14 kept): CX is 0 when the handler, a promise
// resolving function, has run, 2 when the promise is the loop's to resolve with the object, 1 when
// Go is to run the job (nothing written); as drainresolver_arm64.s.
TEXT ·drainResolver(SB), NOSPLIT|NOFRAME, $0-0
	CMPB (SI)(CX*1), $const_hkTagBound
	JNE  gobail
	// Promise.prototype.finally's thenFinally or catchFinally (the running realm's thunk target,
	// DrainState.FinData's last): drainFinallyEnter's.
	MOVQ const_hkDrainFinData(R13), R11
	TESTQ R11, R11
	JEQ  resolving
	LEAQ (SI)(CX*1), R9
	MOVL const_hkBoundTarget(R9), DX
	CMPL DX, (const_hkElemCellBase+72)(SI)(R11*1)
	JNE  resolving
	JMP  ·drainFinallyEnter(SB)
resolving:
	// DX: the bound target's function cell, a realm's promise resolve or reject host function (its
	// flag); BX the state it settles with.
	LEAQ (SI)(CX*1), R9
	MOVL const_hkBoundTarget(R9), DX
	MOVL const_hkObjInt(SI)(DX*1), DX
	TESTL DX, DX
	JEQ  gobail
	CMPB (SI)(DX*1), $const_hkTagFuncCell
	JNE  gobail
	CMPL const_hkFuncKind(SI)(DX*1), $const_hkFuncKindHost
	JNE  gobail
	TESTL $const_hkFuncFinallyValue, const_hkFuncFlags(SI)(DX*1)
	JNE  finally
	MOVL $const_hkPromFulfilled, BX
	TESTL $const_hkFuncPromiseResolve, const_hkFuncFlags(SI)(DX*1)
	JNE  args
	MOVL $const_hkPromRejected, BX
	TESTL $const_hkFuncPromiseReject, const_hkFuncFlags(SI)(DX*1)
	JEQ  gobail
args:
	// R11: the bound arguments' elements: the promise, the box.
	MOVL const_hkBoundArgs(R9), R11
	TESTL R11, R11
	JEQ  gobail
	ADDQ SI, R11
	CMPB (R11), $const_hkTagElements
	JNE  gobail
	TESTB $const_hkElemStride8, const_hkElemFmt(R11)
	JNE  gobail
	CMPL const_hkElemLength(R11), $2
	JNE  gobail
	CMPQ const_hkElemCellBase(R11), $const_hkKindObject
	JNE  gobail
	// R12: the promise's cell, R9 its address.
	MOVL const_hkElemCellBase+8(R11), R12
	MOVL const_hkObjInt(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  gobail
	LEAQ (SI)(R12*1), R9
	CMPB (R9), $const_hkTagPromise
	JNE  gobail
	// DI: the box's address.
	CMPQ const_hkElemCellBase+16(R11), $const_hkKindBox
	JNE  gobail
	MOVL const_hkElemCellBase+24(R11), DI
	ADDQ SI, DI
	CMPQ const_hkBody(DI), $const_hkKindBool
	JNE  gobail
	CMPQ const_hkBody+8(DI), $0
	JEQ  unresolved
	// Called after its promise was resolved: a promise reject callback hears of that in Go.
	CMPB const_hkRejectCallback(SI), $0
	JNE  gobail
	JMP  taken
unresolved:
	CMPL const_hkPromState(R9), $0
	JNE  flip
	CMPL BX, $const_hkPromFulfilled
	JNE  rejecting
	MOVQ const_hkPromResult(R10), DX
	CMPQ DX, $const_hkKindObject
	JEQ  object
	CMPQ DX, $const_hkKindFunction
	JEQ  gobail
	JMP  barrier
rejecting:
	TESTL $const_hkPromHandled, (R9)
	JEQ  gobail
barrier:
	// The promise young or remembered; DX its reactions' head, R11 the job
	// queue's tail once the job is off it, young or remembered when they join it.
	TESTB $const_hkOld, const_hkGCFlags(SI)(R12*1)
	JEQ  pyoung
	TESTB $const_hkRemembered, const_hkGCFlags(R9)
	JEQ  gobail
pyoung:
	MOVL const_hkPromHead(R9), DX
	MOVL const_hkJobTail(SI), R11
	CMPL R11, AX
	JNE  qtail
	XORL R11, R11
qtail:
	TESTL DX, DX
	JEQ  commit
	TESTL R11, R11
	JEQ  commit
	TESTB $const_hkOld, const_hkGCFlags(SI)(R11*1)
	JEQ  commit
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R11*1)
	JEQ  gobail
commit:
	MOVL $2, R12
	JMP  popjob
flip:
	// Not pending: the box set, nothing else.
	MOVL $1, R12
	JMP  popjob
taken:
	XORL R12, R12
popjob:
	// Off the queue, its continuation data current; R12: 1 the box to set, 2 the promise to settle too.
	MOVL const_hkReactNext(R8), CX
	MOVL CX, const_hkJobHead(SI)
	TESTL CX, CX
	JNE  popped
	MOVL $0, const_hkJobTail(SI)
popped:
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVQ AX, const_hkDrainReact(R13)
	TESTL R12, R12
	JEQ  done
	MOVQ $const_hkKindBool, const_hkBody(DI)
	MOVQ $1, const_hkBody+8(DI)
	CMPL R12, $1
	JEQ  done
	// The promise settled; its reactions, DX on, join the queue (R11 its tail).
	MOVL BX, const_hkPromState(R9)
	MOVQ const_hkPromResult(R10), X1; MOVHPS (const_hkPromResult+8)(R10), X1
	MOVQ X1, const_hkPromResult(R9); MOVHPS X1, (const_hkPromResult+8)(R9)
	TESTL DX, DX
	JEQ  done
	MOVL const_hkJobTail(SI), R11
	MOVL const_hkPromTail(R9), CX
	MOVL $0, const_hkPromHead(R9)
	MOVL $0, const_hkPromTail(R9)
	TESTL R11, R11
	JNE  link
	MOVL DX, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL DX, const_hkReactNext(SI)(R11*1)
tail:
	MOVL CX, const_hkJobTail(SI)
done:
	XORL CX, CX
	RET
object:
	// CX: the then's derived promise, pending with no reactions or settled; the reaction young or
	// remembered, as it takes the promise's ref.
	MOVQ const_hkPromResult+8(R10), DX
	CMPL const_hkPromObj(R9), DX
	JEQ  gobail
	MOVL const_hkReactDerived(R8), CX
	CMPL const_hkPromState(SI)(CX*1), $0
	JNE  onode
	CMPL const_hkPromHead(SI)(CX*1), $0
	JNE  gobail
onode:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  oyoung
	TESTB $const_hkRemembered, const_hkGCFlags(R8)
	JEQ  gobail
oyoung:
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  opopped
	MOVL $0, const_hkJobTail(SI)
opopped:
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVQ AX, const_hkDrainReact(R13)
	MOVQ $const_hkKindBool, const_hkBody(DI)
	MOVQ $1, const_hkBody+8(DI)
	CMPL const_hkPromState(SI)(CX*1), $0
	JNE  retarget
	MOVL $const_hkPromFulfilled, const_hkPromState(SI)(CX*1)
	MOVQ $const_hkKindUndef, const_hkPromResult(SI)(CX*1)
	MOVQ $0, const_hkPromResult+8(SI)(CX*1)
retarget:
	MOVL R12, const_hkReactDerived(R8)
	MOVQ const_hkPromResult(R10), X1; MOVHPS (const_hkPromResult+8)(R10), X1
	MOVQ X1, const_hkDrainResult(R13); MOVHPS X1, (const_hkDrainResult+8)(R13)
	MOVL $2, CX
	RET
finally:
	// Promise.prototype.finally's value thunk returning its value: DrainState.Result (answer 2); a
	// thrower goes to Go.
	LEAQ (SI)(CX*1), R9
	MOVL const_hkBoundArgs(R9), R11
	TESTL R11, R11
	JEQ  gobail
	ADDQ SI, R11
	CMPB (R11), $const_hkTagElements
	JNE  gobail
	TESTB $const_hkElemStride8, const_hkElemFmt(R11)
	JNE  gobail
	CMPL const_hkElemLength(R11), $2
	JNE  gobail
	CMPQ const_hkElemCellBase+16(R11), $const_hkKindBool
	JNE  gobail
	CMPQ const_hkElemCellBase+24(R11), $0
	JNE  gobail
	MOVL const_hkReactNext(R8), DX
	MOVL DX, const_hkJobHead(SI)
	TESTL DX, DX
	JNE  fpopped
	MOVL $0, const_hkJobTail(SI)
fpopped:
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVQ AX, const_hkDrainReact(R13)
	MOVQ const_hkElemCellBase(R11), X1; MOVHPS (const_hkElemCellBase+8)(R11), X1
	MOVQ X1, const_hkDrainResult(R13); MOVHPS X1, (const_hkDrainResult+8)(R13)
	MOVL $2, CX
	RET
gobail:
	MOVL $1, CX
	RET
