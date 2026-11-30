#include "textflag.h"
#include "go_asm.h"

// func drainRejected()
//
// drainJobs's step for a .then reaction with no handler for its source's rejection, SI the arena,
// R13 the DrainState, AX the job, R8 its address, R10 its source's address and R9 its derived promise
// (SI, R13, AX, R8 and R14 kept): CX is 0 when the rejection has passed through, 1 when Go is to run
// the job (nothing written); as drainrejected_arm64.s.
TEXT ·drainRejected(SB), NOSPLIT|NOFRAME, $0-0
	// R11: the derived promise's address.
	LEAQ (SI)(R9*1), R11
	TESTL $const_hkPromHandled, (R11)
	JEQ  gobail
	CMPL const_hkPromState(R11), $0
	JNE  pop
	// BX: the tenure boundary; the promise young or remembered; R12 its reactions' head, DX the
	// queue's tail once the job is off it, young or remembered when they join it.
	MOVL const_hkSweepMirror(SI), BX
	TESTL BX, BX
	JEQ  gobail
	MOVL const_hkTenure(SI)(BX*1), BX
	CMPL R9, BX
	JCC  pyoung
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  gobail
pyoung:
	MOVL const_hkPromHead(R11), R12
	MOVL const_hkJobTail(SI), DX
	CMPL DX, AX
	JNE  qtail
	XORL DX, DX
qtail:
	TESTL R12, R12
	JEQ  pop
	TESTL DX, DX
	JEQ  pop
	CMPL DX, BX
	JCC  pop
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(DX*1)
	JEQ  gobail
pop:
	// Off the queue, its continuation data current; a pending promise rejected.
	MOVL const_hkReactNext(R8), CX
	MOVL CX, const_hkJobHead(SI)
	TESTL CX, CX
	JNE  popped
	MOVL $0, const_hkJobTail(SI)
popped:
	MOVOU const_hkReactCtx(R8), X0
	MOVOU X0, const_hkContinuation(SI)
	MOVQ AX, const_hkDrainReact(R13)
	CMPL const_hkPromState(R11), $0
	JNE  done
	MOVL $const_hkPromRejected, const_hkPromState(R11)
	MOVOU const_hkPromResult(R10), X1
	MOVOU X1, const_hkPromResult(R11)
	TESTL R12, R12
	JEQ  done
	MOVL const_hkJobTail(SI), DX
	MOVL const_hkPromTail(R11), CX
	MOVL $0, const_hkPromHead(R11)
	MOVL $0, const_hkPromTail(R11)
	TESTL DX, DX
	JNE  link
	MOVL R12, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL R12, const_hkReactNext(SI)(DX*1)
tail:
	MOVL CX, const_hkJobTail(SI)
done:
	XORL CX, CX
	RET
gobail:
	MOVL $1, CX
	RET
