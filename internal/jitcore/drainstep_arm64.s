#include "textflag.h"
#include "go_asm.h"

// func drainStep()
//
// drainMore's step for a react to whose handler for the outcome is a function, R1 the arena, R3 the
// job, R4 its address, R5 its source's and R8 the handler's slot's: R0 is 0 when the job is done and
// off the queue, 1 when Go is to run it (nothing written).
//
// A ReactBoundOne with no derived promise whose handler is a host function with a native kernel of
// hkStepFirst .. hkStepLast is a call of the kernel as runBoundReaction calls the function: this
// undefined, the bound object and the source's result its arguments, its slots past the out slot at
// the stack's top, the job's continuation data current. The kernel's answer is the job done (no
// derived promise reads it); its handoff leaves the job queued for Go. R21 keeps the job across the
// kernel, which keeps R16-R30.
TEXT ·drainStep(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkReactKind(R4), R6
	CMPW $const_hkReactBoundOne, R6
	BNE  gobail
	MOVWU const_hkReactDerived(R4), R6
	CBNZW R6, gobail
	// R10: the handler's function cell, R11 its kernel plus one.
	MOVWU 8(R8), R10
	ADD  R10, R1, R10
	MOVWU const_hkObjInt(R10), R10
	CBZW R10, gobail
	ADD  R10, R1, R10
	MOVBU (R10), R11
	CMP  $const_hkTagFuncCell, R11
	BNE  gobail
	MOVWU const_hkFuncKind(R10), R11
	CMP  $const_hkFuncKindHost, R11
	BNE  gobail
	MOVWU const_hkFuncFlags(R10), R11
	LSR  $const_hkNativeShift, R11, R11
	CMP  $const_hkStepPipeRead, R11
	BEQ  slots
	CMP  $const_hkStepSinkClosed, R11
	BEQ  slots
	CMP  $const_hkStepFirst, R11
	BLO  gobail
	CMP  $const_hkStepLast, R11
	BHI  gobail
slots:
	// R12: the call's slots.
	MOVD const_hkStackSP(R1), R12
	ADD  $(const_hkFrameHeader+16), R12, R12
	ADD  $64, R12, R13
	MOVD const_hkStackLimit(R1), R14
	CMP  R14, R13
	BHI  gobail
	ADD  R12, R1, R12
	MOVD $const_hkKindUndef, R13
	STP  (R13, ZR), (R12)
	LDP  (R8), (R13, R14)
	STP  (R13, R14), 16(R12)
	MOVWU const_hkReactGen(R4), R14
	MOVD $const_hkKindObject, R13
	STP  (R13, R14), 32(R12)
	LDP  const_hkPromResult(R5), (R13, R14)
	STP  (R13, R14), 48(R12)
	LDP  const_hkReactCtx(R4), (R13, R14)
	STP  (R13, R14), const_hkContinuation(R1)
	MOVD R3, R21
	MOVD R12, R0
	MOVD R12, R3
	MOVD $(2<<32), R9
	SUB  $1, R11, R11
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R11<<3), R16
	MOVD $·drainStepRet(SB), R17
	JMP  (R16)
gobail:
	MOVD $1, R0
	RET

// drainStepRet: the kernel drainStep entered answered (here) or handed off (4 bytes on), R21 the job.
TEXT ·drainStepRet(SB), NOSPLIT|NOFRAME, $0-0
	B    answered
	B    handoff
answered:
	MOVD R21, R3
	ADD  R3, R1, R4
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, done
	MOVW ZR, const_hkJobTail(R1)
done:
	MOVD $0, R0
	RET
handoff:
	MOVD R21, R3
	MOVD $1, R0
	RET
