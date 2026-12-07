#include "textflag.h"
#include "go_asm.h"

// func drainMore()
//
// drainJobs's step for a job at the head that is not a .then reaction, R1 the arena, R3 the job and
// R4 its address (kept, as R20 is): R0 is 0 when the job is done and off the queue, 1 when Go is to
// run it (nothing written).
//
// A PromiseResolveThenableJob whose then is %Promise.prototype.then% and whose thenable a plain
// promise of the running realm while its protector holds does what runResolveThenable does there,
// V8's shortcut: the job's reaction, rewritten, passes the thenable's outcome to the promise it
// resolves (no handler, no capability), joining the thenable's list while it is pending and the job
// queue once it is settled, the thenable handled from then on. A rejected thenable not yet handled
// (the host's rejection tracking), the reaction, the thenable or the tail it joins an old cell
// outside the remembered set (mem.Barrier) go to Go.
//
// WebIDL's react to (ReactBound, ReactBoundOne) with a handler for the outcome is drainStep's; one
// with none and no derived promise does nothing; one whose derived promise (made while promise hooks were on) takes a
// fulfillment answers 2, the loop resolving it (R6, the value in R21, R22) as runBoundReaction does.
TEXT ·drainMore(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkReactKind(R4), R5
	CMPW $const_hkReactResolveThenable, R5
	BEQ  thenable
	CMPW $const_hkReactBound, R5
	BEQ  bound
	CMPW $const_hkReactBoundOne, R5
	BNE  gobail
bound:
	MOVWU const_hkReactSource(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkPromState(R5), R7
	ADD  $const_hkReactFulfill, R4, R8
	CMPW $const_hkPromFulfilled, R7
	BEQ  bhandler
	CMPW $const_hkPromRejected, R7
	BNE  gobail
	ADD  $const_hkReactReject, R4, R8
bhandler:
	MOVD (R8), R9
	CMP  $const_hkKindFunction, R9
	BEQ  step
	MOVWU const_hkReactDerived(R4), R6
	CBNZW R6, bderived
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, done
	MOVW ZR, const_hkJobTail(R1)
done:
	MOVD $0, R0
	RET
bderived:
	// The derived promise promise hooks had made, to take a fulfillment: off the queue, its
	// continuation data current, the value in R21, R22, R6 the promise; the loop resolves it (2).
	CMPW $const_hkPromFulfilled, R7
	BNE  gobail
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, bpopped
	MOVW ZR, const_hkJobTail(R1)
bpopped:
	LDP  const_hkReactCtx(R4), (R17, R14)
	STP  (R17, R14), const_hkContinuation(R1)
	MOVD R3, const_hkDrainReact(R20)
	LDP  const_hkPromResult(R5), (R21, R22)
	MOVD $2, R0
	RET
thenable:
	// then: the function whose kernel is HandPromiseThen.
	MOVD const_hkReactFulfill(R4), R9
	CMP  $const_hkKindFunction, R9
	BNE  gobail
	MOVWU const_hkReactFulfill+8(R4), R9
	ADD  R9, R1, R9
	MOVWU const_hkObjInt(R9), R9
	CBZW R9, gobail
	ADD  R9, R1, R9
	MOVBU (R9), R10
	CMP  $const_hkTagFuncCell, R10
	BNE  gobail
	MOVWU const_hkFuncKind(R9), R10
	CMP  $const_hkFuncKindHost, R10
	BNE  gobail
	MOVWU const_hkFuncFlags(R9), R10
	LSR  $const_hkNativeShift, R10, R10
	CMP  $(const_hkHandPromiseThen+1), R10
	BNE  gobail
	// The thenable: no own property, the protected %Promise.prototype%; R7 its cell, R8 the cell's
	// address, R10 its tag word.
	MOVD const_hkReactReject(R4), R9
	CMP  $const_hkKindObject, R9
	BNE  gobail
	MOVWU const_hkReactReject+8(R4), R9
	ADD  R9, R1, R9
	MOVWU const_hkPromiseProto(R1), R10
	CBZW R10, gobail
	MOVWU const_hkObjProto(R9), R11
	CMPW R10, R11
	BNE  gobail
	MOVWU const_hkObjCount(R9), R11
	CBNZW R11, gobail
	MOVWU const_hkObjInt(R9), R7
	CBZW R7, gobail
	ADD  R7, R1, R8
	MOVWU (R8), R10
	AND  $0xFF, R10, R11
	CMP  $const_hkTagPromise, R11
	BNE  gobail
	// The reaction, written below, young or remembered.
	ADD  R3, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, ryoung
	MOVBU const_hkGCFlags(R4), R11
	TBZ  $const_hkRememberedBit, R11, gobail
ryoung:
	MOVWU const_hkPromState(R8), R11
	CBNZW R11, tsettled
	// Pending: R12 the offset of the thenable's tail word, written with its head word.
	ADD  $const_hkPromTail, R7, R12
	ADD  R7, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, ttail
	MOVBU const_hkGCFlags(R8), R11
	TBZ  $const_hkRememberedBit, R11, gobail
	B    ttail
tsettled:
	// Settled: R12 the job queue's tail word.
	MOVD $const_hkPromHandled, R13
	TST  R13, R10
	BNE  tqueued
	CMPW $const_hkPromRejected, R11
	BEQ  gobail
tqueued:
	MOVD $const_hkJobTail, R12
ttail:
	// R13: the tail whose next word takes the reaction, none when it is the reaction itself (alone
	// on the queue, which it leaves).
	MOVWU (R1)(R12), R13
	CMPW R3, R13
	BNE  tbarrier
	MOVD ZR, R13
tbarrier:
	CBZW R13, tcommit
	ADD  R13, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, tcommit
	ADD  R13, R1, R11
	MOVBU const_hkGCFlags(R11), R11
	TBZ  $const_hkRememberedBit, R11, gobail
tcommit:
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, tpopped
	MOVW ZR, const_hkJobTail(R1)
tpopped:
	MOVD $const_hkPromHandled, R11
	ORR  R11, R10, R10
	MOVW R10, (R8)
	MOVD $const_hkReactNormal, R11
	MOVW R11, const_hkReactKind(R4)
	MOVW R7, const_hkReactSource(R4)
	MOVW ZR, const_hkReactNext(R4)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkReactFulfill(R4)
	STP  (R11, ZR), const_hkReactReject(R4)
	MOVW R3, (R1)(R12)
	CBNZW R13, tlink
	SUB  $4, R12, R12
	MOVW R3, (R1)(R12)
	B    done
tlink:
	ADD  R13, R1, R11
	MOVW R3, const_hkReactNext(R11)
	B    done
gobail:
	MOVD $1, R0
	RET
step:
	B    ·drainStep(SB)
