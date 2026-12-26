#include "textflag.h"
#include "go_asm.h"

// func drainStep()
//
// drainMore's step for a react to whose handler for the outcome is a function, SI the arena, AX the
// job, R8 its address, CX its source and R11 the handler's slot's address: CX is 0 when the job is
// done and off the queue, 1 when Go is to run it (nothing written). The jobs it runs are
// drainstep_arm64.s's; DX keeps the job across the kernel, which writes neither DX nor SI.
TEXT ·drainStep(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkReactKind(R8), $const_hkReactBoundOne
	JNE  gobail
	CMPL const_hkReactDerived(R8), $0
	JNE  gobail
	// R9: the handler's function cell, then its kernel plus one.
	MOVL 8(R11), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  gobail
	CMPB (SI)(R9*1), $const_hkTagFuncCell
	JNE  gobail
	CMPL const_hkFuncKind(SI)(R9*1), $const_hkFuncKindHost
	JNE  gobail
	MOVL const_hkFuncFlags(SI)(R9*1), R9
	SHRL $const_hkNativeShift, R9
	CMPL R9, $const_hkStepPipeRead
	JEQ  slots
	CMPL R9, $const_hkStepSinkClosed
	JEQ  slots
	CMPL R9, $const_hkStepFirst
	JCS  gobail
	CMPL R9, $const_hkStepLast
	JHI  gobail
slots:
	// DI: the call's slots.
	MOVQ const_hkStackSP(SI), DI
	LEAQ (const_hkFrameHeader+16+64)(DI), R10
	CMPQ R10, const_hkStackLimit(SI)
	JHI  gobail
	LEAQ (const_hkFrameHeader+16)(SI)(DI*1), DI
	MOVQ $const_hkKindUndef, 0(DI)
	MOVQ $0, 8(DI)
	MOVQ (R11), X0; MOVHPS 8(R11), X0
	MOVQ X0, 16(DI); MOVHPS X0, (16+8)(DI)
	MOVL const_hkReactGen(R8), R10
	MOVQ $const_hkKindObject, 32(DI)
	MOVQ R10, 40(DI)
	MOVQ const_hkPromResult(SI)(CX*1), X0; MOVHPS (const_hkPromResult+8)(SI)(CX*1), X0
	MOVQ X0, 48(DI); MOVHPS X0, (48+8)(DI)
	MOVQ const_hkReactCtx(R8), X0; MOVHPS (const_hkReactCtx+8)(R8), X0
	MOVQ X0, const_hkContinuation(SI); MOVHPS X0, (const_hkContinuation+8)(SI)
	MOVL AX, DX
	XORL R8, R8
	MOVQ $(2<<32), CX
	MOVQ const_hkJitCore(SI), R10
	MOVQ -8(R10)(R9*8), R10
	MOVQ $·drainStepRet+const_hkHandoffLen(SB), R11
	JMP  R10
gobail:
	MOVL $1, CX
	RET

// drainStepRet: the kernel drainStep entered handed off (its first HandoffLen bytes, the job left
// queued: MOVL DX, AX; MOVL $1, CX; RET) or answered (past them), DX the job.
TEXT ·drainStepRet(SB), NOSPLIT|NOFRAME, $0-0
	BYTE $0x89; BYTE $0xD0
	BYTE $0xB9; BYTE $0x01; BYTE $0x00; BYTE $0x00; BYTE $0x00
	BYTE $0xC3
	BYTE $0x90; BYTE $0x90; BYTE $0x90
	MOVL const_hkReactNext(SI)(DX*1), CX
	MOVL CX, const_hkJobHead(SI)
	TESTL CX, CX
	JNE  done
	MOVL $0, const_hkJobTail(SI)
done:
	XORL CX, CX
	RET
