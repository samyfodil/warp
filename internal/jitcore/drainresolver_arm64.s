#include "textflag.h"
#include "go_asm.h"

// func drainResolver()
//
// drainJobs's step for a .then reaction whose handler for the outcome is not a JavaScript function,
// R1 the arena, R20 the DrainState, R3 the job, R4 its address, R5 its source's address, R7 the
// source's state, R10 the handler's internal cell and R13 that cell's tag (R1, R3, R4 and R20 kept):
// R0 is 0 when the handler, a promise resolving function (a bound function over the promise and
// its [[AlreadyResolved]] box, its target a host function value.FuncFlagPromiseResolve or
// FuncFlagPromiseReject marks, of any realm), has run as hostResolveCapability or hostRejectCapability runs it, the job off the queue, its
// continuation data current, its reaction in DrainState.React: the derived promise is then to be
// fulfilled with undefined. 1 when Go is to run the job (nothing written).
//
// A resolve function settles only with a value no then is read of; a reject function only a promise
// already handled (the host's rejection tracking). The promise, an old cell outside the remembered
// set, or the job queue's tail its reactions join, goes to Go (mem.Barrier).
//
// A resolve function called with an object (not the promise itself, Go's TypeError) answers 2 when
// the then's derived promise has no reactions: that promise is fulfilled with undefined first (no
// job is queued, so the order is resolvePromise's), the job's reaction names the promise as its
// derived one, and the loop resolves it with the object (drainAdopt, or Go from the reaction).
TEXT ·drainResolver(SB), NOSPLIT|NOFRAME, $0-0
	CMP  $const_hkTagBound, R13
	BNE  gobail
	// Promise.prototype.finally's thenFinally or catchFinally (the running realm's thunk target,
	// DrainState.FinData's last): drainFinallyEnter's.
	MOVD const_hkDrainFinData(R20), R11
	CBZ  R11, resolving
	ADD  R11, R1, R11
	MOVWU const_hkBoundTarget(R10), R9
	MOVWU (const_hkElemCellBase+72)(R11), R12
	CMPW R12, R9
	BNE  resolving
	B    ·drainFinallyEnter(SB)
resolving:
	// R9: the bound target's function cell, a realm's promise resolve or reject host function (its
	// flag); R15 the state it settles with.
	MOVWU const_hkBoundTarget(R10), R9
	ADD  R9, R1, R9
	MOVWU const_hkObjInt(R9), R9
	CBZW R9, gobail
	ADD  R9, R1, R9
	MOVBU (R9), R11
	CMP  $const_hkTagFuncCell, R11
	BNE  gobail
	MOVWU const_hkFuncKind(R9), R11
	CMP  $const_hkFuncKindHost, R11
	BNE  gobail
	MOVWU const_hkFuncFlags(R9), R11
	TST  $const_hkFuncFinallyValue, R11
	BNE  finally
	MOVD $const_hkPromFulfilled, R15
	TST  $const_hkFuncPromiseResolve, R11
	BNE  args
	MOVD $const_hkPromRejected, R15
	TST  $const_hkFuncPromiseReject, R11
	BEQ  gobail
args:
	// R11: the bound arguments' elements: the promise, the box.
	MOVWU const_hkBoundArgs(R10), R11
	CBZW R11, gobail
	ADD  R11, R1, R11
	MOVBU (R11), R12
	CMP  $const_hkTagElements, R12
	BNE  gobail
	MOVBU const_hkElemFmt(R11), R12
	TST  $const_hkElemStride8, R12
	BNE  gobail
	MOVWU const_hkElemLength(R11), R12
	CMP  $2, R12
	BNE  gobail
	MOVD const_hkElemCellBase(R11), R12
	CMP  $const_hkKindObject, R12
	BNE  gobail
	// R12: the promise's cell, R16 its address, R17 its tag word.
	MOVWU const_hkElemCellBase+8(R11), R12
	ADD  R12, R1, R12
	MOVWU const_hkObjInt(R12), R12
	CBZW R12, gobail
	ADD  R12, R1, R16
	MOVWU (R16), R17
	AND  $0xFF, R17, R9
	CMP  $const_hkTagPromise, R9
	BNE  gobail
	// R13: the box's address.
	MOVD const_hkElemCellBase+16(R11), R9
	CMP  $const_hkKindBox, R9
	BNE  gobail
	MOVWU const_hkElemCellBase+24(R11), R13
	ADD  R13, R1, R13
	// R21, R22: the value, the source's result.
	LDP  const_hkPromResult(R5), (R21, R22)
	MOVD const_hkBody(R13), R9
	CMP  $const_hkKindBool, R9
	BNE  gobail
	MOVD const_hkBody+8(R13), R9
	CBZ  R9, unresolved
	// Called after its promise was resolved: a promise reject callback hears of that in Go.
	MOVBU const_hkRejectCallback(R1), R9
	CBNZW R9, gobail
	B    taken
unresolved:
	MOVWU const_hkPromState(R16), R9
	CBNZW R9, flip
	CMP  $const_hkPromFulfilled, R15
	BNE  rejecting
	CMP  $const_hkKindObject, R21
	BEQ  object
	CMP  $const_hkKindFunction, R21
	BEQ  gobail
	B    barrier
rejecting:
	MOVD $const_hkPromHandled, R9
	TST  R9, R17
	BEQ  gobail
barrier:
	// The promise young or remembered; R9 its reactions' head, R11 the job
	// queue's tail once the job is off it, young or remembered when they join it.
	ADD  R12, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, pyoung
	MOVBU const_hkGCFlags(R16), R9
	TBZ  $const_hkRememberedBit, R9, gobail
pyoung:
	MOVWU const_hkPromHead(R16), R9
	MOVWU const_hkJobTail(R1), R11
	CMPW R3, R11
	BNE  qtail
	MOVD ZR, R11
qtail:
	CBZW R9, commit
	CBZW R11, commit
	ADD  R11, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, commit
	ADD  R11, R1, R17
	MOVBU const_hkGCFlags(R17), R17
	TBZ  $const_hkRememberedBit, R17, gobail
commit:
	MOVD $2, R19
	B    popjob
flip:
	// Not pending: the box set, nothing else.
	MOVD $1, R19
	B    popjob
taken:
	MOVD ZR, R19
popjob:
	// Off the queue, its continuation data current; R19: 1 the box to set, 2 the promise to settle too.
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, popped
	MOVW ZR, const_hkJobTail(R1)
popped:
	LDP  const_hkReactCtx(R4), (R17, R14)
	STP  (R17, R14), const_hkContinuation(R1)
	MOVD R3, const_hkDrainReact(R20)
	CBZ  R19, done
	MOVD $const_hkKindBool, R17
	MOVD $1, R14
	STP  (R17, R14), const_hkBody(R13)
	CMP  $1, R19
	BEQ  done
	// The promise settled; its reactions, R9 on, join the queue (R11 its tail).
	MOVW R15, const_hkPromState(R16)
	STP  (R21, R22), const_hkPromResult(R16)
	CBZW R9, done
	MOVWU const_hkJobTail(R1), R11
	MOVWU const_hkPromTail(R16), R17
	MOVW ZR, const_hkPromHead(R16)
	MOVW ZR, const_hkPromTail(R16)
	CBNZW R11, link
	MOVW R9, const_hkJobHead(R1)
	B    tail
link:
	ADD  R11, R1, R14
	MOVW R9, const_hkReactNext(R14)
tail:
	MOVW R17, const_hkJobTail(R1)
done:
	MOVD $0, R0
	RET
object:
	// R9: the then's derived promise, pending with no reactions or settled; the reaction young or
	// remembered, as it takes the promise's ref.
	MOVWU const_hkPromObj(R16), R9
	CMPW R22, R9
	BEQ  gobail
	MOVWU const_hkReactDerived(R4), R9
	ADD  R9, R1, R9
	MOVWU const_hkPromState(R9), R11
	CBNZW R11, onode
	MOVWU const_hkPromHead(R9), R11
	CBNZW R11, gobail
onode:
	ADD  R3, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, oyoung
	MOVBU const_hkGCFlags(R4), R11
	TBZ  $const_hkRememberedBit, R11, gobail
oyoung:
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, opopped
	MOVW ZR, const_hkJobTail(R1)
opopped:
	LDP  const_hkReactCtx(R4), (R17, R14)
	STP  (R17, R14), const_hkContinuation(R1)
	MOVD R3, const_hkDrainReact(R20)
	MOVD $const_hkKindBool, R17
	MOVD $1, R14
	STP  (R17, R14), const_hkBody(R13)
	MOVWU const_hkPromState(R9), R11
	CBNZW R11, retarget
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R9)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkPromResult(R9)
retarget:
	MOVW R12, const_hkReactDerived(R4)
	MOVD $2, R0
	RET
finally:
	// Promise.prototype.finally's value thunk (value.FuncFlagFinallyValue), bound over the value and
	// whether to throw it: returning it, it is the then's result (R21, R22), which the loop settles
	// (answer 2); a thrower goes to Go.
	MOVWU const_hkBoundArgs(R10), R11
	CBZW R11, gobail
	ADD  R11, R1, R11
	MOVBU (R11), R12
	CMP  $const_hkTagElements, R12
	BNE  gobail
	MOVBU const_hkElemFmt(R11), R12
	TST  $const_hkElemStride8, R12
	BNE  gobail
	MOVWU const_hkElemLength(R11), R12
	CMP  $2, R12
	BNE  gobail
	MOVD const_hkElemCellBase+16(R11), R12
	CMP  $const_hkKindBool, R12
	BNE  gobail
	MOVD const_hkElemCellBase+24(R11), R12
	CBNZ R12, gobail
	LDP  const_hkElemCellBase(R11), (R21, R22)
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, fpopped
	MOVW ZR, const_hkJobTail(R1)
fpopped:
	LDP  const_hkReactCtx(R4), (R17, R14)
	STP  (R17, R14), const_hkContinuation(R1)
	MOVD R3, const_hkDrainReact(R20)
	MOVD $2, R0
	RET
gobail:
	MOVD $1, R0
	RET
