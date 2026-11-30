#include "textflag.h"
#include "go_asm.h"

// func drainRejected()
//
// drainJobs's step for a .then reaction with no handler for its source's rejection, R1 the arena, R20
// the DrainState, R3 the job, R4 its address, R5 its source's address and R6 its derived promise (R1,
// R3, R4 and R20 kept): R0 is 0 when the rejection has passed through, the job off the queue, its
// continuation data current, its reaction in DrainState.React; 1 when Go is to run it (nothing
// written). The derived promise is rejected with the reason as rejectPromise rejects it, its
// reactions joining the queue, when it is handled (no rejection to report to the host); a settled
// one is left as it is. An unhandled one, and the promise or the queue's tail a tenured cell outside
// the remembered set (mem.Barrier), go to Go.
TEXT ·drainRejected(SB), NOSPLIT|NOFRAME, $0-0
	// R9: the derived promise's address.
	ADD  R6, R1, R9
	MOVWU (R9), R10
	MOVD $const_hkPromHandled, R11
	TST  R11, R10
	BEQ  gobail
	MOVWU const_hkPromState(R9), R10
	CBNZW R10, pop
	// R14: the tenure boundary; the promise young or remembered; R12 its reactions' head, R13 the
	// queue's tail once the job is off it, young or remembered when they join it.
	MOVWU const_hkSweepMirror(R1), R14
	CBZW R14, gobail
	ADD  R14, R1, R14
	MOVWU const_hkTenure(R14), R14
	CMP  R14, R6
	BHS  pyoung
	MOVBU const_hkGCFlags(R9), R10
	TBZ  $const_hkRememberedBit, R10, gobail
pyoung:
	MOVWU const_hkPromHead(R9), R12
	MOVWU const_hkJobTail(R1), R13
	CMPW R3, R13
	BNE  qtail
	MOVD ZR, R13
qtail:
	CBZW R12, pop
	CBZW R13, pop
	CMP  R14, R13
	BHS  pop
	ADD  R13, R1, R10
	MOVBU const_hkGCFlags(R10), R10
	TBZ  $const_hkRememberedBit, R10, gobail
pop:
	// Off the queue, its continuation data current; a pending promise rejected.
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, popped
	MOVW ZR, const_hkJobTail(R1)
popped:
	LDP  const_hkReactCtx(R4), (R16, R17)
	STP  (R16, R17), const_hkContinuation(R1)
	MOVD R3, const_hkDrainReact(R20)
	MOVWU const_hkPromState(R9), R10
	CBNZW R10, done
	MOVD $const_hkPromRejected, R10
	MOVW R10, const_hkPromState(R9)
	LDP  const_hkPromResult(R5), (R16, R17)
	STP  (R16, R17), const_hkPromResult(R9)
	CBZW R12, done
	MOVWU const_hkJobTail(R1), R13
	MOVWU const_hkPromTail(R9), R17
	MOVW ZR, const_hkPromHead(R9)
	MOVW ZR, const_hkPromTail(R9)
	CBNZW R13, link
	MOVW R12, const_hkJobHead(R1)
	B    tail
link:
	ADD  R13, R1, R16
	MOVW R12, const_hkReactNext(R16)
tail:
	MOVW R17, const_hkJobTail(R1)
done:
	MOVD $0, R0
	RET
gobail:
	MOVD $1, R0
	RET
