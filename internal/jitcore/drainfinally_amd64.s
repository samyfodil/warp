#include "textflag.h"
#include "go_asm.h"

// func drainFinallyEnter()
//
// drainResolver's step for a thenFinally or catchFinally handler, SI the arena, R13 the DrainState,
// AX the job, R8 its address, CX the handler's bound cell and R11 DrainState.FinData (SI, R13, AX,
// R8 and R14 kept): CX is 3, R11 onFinally's address among the bound arguments and
// DrainState.Finally those arguments, or 1; as drainfinally_arm64.s.
TEXT ·drainFinallyEnter(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkPromiseProto(SI), $0
	JEQ  gobail
	// R9: the bound arguments, R12 their address.
	LEAQ (SI)(CX*1), R9
	MOVL const_hkBoundArgs(R9), R9
	TESTL R9, R9
	JEQ  gobail
	LEAQ (SI)(R9*1), R12
	CMPB (R12), $const_hkTagElements
	JNE  gobail
	TESTB $const_hkElemStride8, const_hkElemFmt(R12)
	JNE  gobail
	CMPL const_hkElemLength(R12), $3
	JNE  gobail
	CMPQ (const_hkElemCellBase+16)(R12), $const_hkKindFunction
	JNE  gobail
	MOVL (const_hkElemCellBase+24)(R12), DX
	CMPL DX, (const_hkElemCellBase+56)(SI)(R11*1)
	JNE  gobail
	CMPQ (const_hkElemCellBase+32)(R12), $const_hkKindBool
	JNE  gobail
	CMPQ const_hkElemCellBase(R12), $const_hkKindFunction
	JNE  gobail
	MOVL (const_hkElemCellBase+8)(R12), DX
	MOVL const_hkObjFlags(SI)(DX*1), DX
	SHRL $const_hkFuncIDShift, DX
	JEQ  gobail
	MOVQ R9, const_hkDrainFinally(R13)
	LEAQ const_hkElemCellBase(R12), R11
	MOVL $3, CX
	RET
gobail:
	MOVL $1, CX
	RET

// PFSTCOPY copies the 16 bytes at o in the object at DX to o in the value thunk's object of the
// block at BX (drainFinally).
#define PFSTCOPY(o) \
	MOVQ o(DX), X0; MOVHPS (o+8)(DX), X0; \
	MOVQ X0, (const_hkPfstThunk+o)(BX); MOVHPS X0, ((const_hkPfstThunk+o)+8)(BX)

// func drainFinally()
//
// drainJobs's step past onFinally's return, SI the arena, R13 the DrainState and DrainState.Result
// what onFinally returned (SI, R13 and R14 kept): CX is 0 with AX the job, R9 its derived promise and
// DrainState.Result the thunk's result, or 1; as drainfinally_arm64.s.
TEXT ·drainFinally(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkDrainResult(R13), CX
	CMPQ CX, $const_hkKindObject
	JEQ  gobail
	CMPQ CX, $const_hkKindFunction
	JEQ  gobail
	// DI: the realm's %Promise.prototype%; R8 the data's address.
	MOVL const_hkPromiseProto(SI), DI
	TESTL DI, DI
	JEQ  gobail
	MOVQ const_hkDrainFinData(R13), R8
	TESTQ R8, R8
	JEQ  gobail
	ADDQ SI, R8
	// AX: the job, R10 its source's address; R11 the thunk's arguments' address.
	MOVQ const_hkDrainReact(R13), AX
	MOVL const_hkReactSource(SI)(AX*1), R10
	ADDQ SI, R10
	MOVQ const_hkDrainFinally(R13), R11
	ADDQ SI, R11
	// R12: the job queue's tail, whose next word takes the reaction.
	MOVL const_hkJobTail(SI), R12
	TESTL R12, R12
	JEQ  alloc
	TESTB $const_hkOld, const_hkGCFlags(SI)(R12*1)
	JEQ  alloc
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R12*1)
	JEQ  gobail
alloc:
	// R9: the block, BX its address.
	MOVQ const_hkHeapNext(SI), R9
	LEAQ const_hkPfstTotal(R9), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  gobail
	MOVQ CX, const_hkHeapNext(SI)
	LEAQ (SI)(R9*1), BX
	// p: fulfilled with the result, handled (the then's).
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (BX)
	MOVQ $0, 8(BX)
	MOVQ $0, 16(BX)
	MOVQ $0, 24(BX)
	MOVQ $0, const_hkEntriesStart(BX)
	MOVL DI, const_hkObjProto(BX)
	LEAQ const_hkPfstPCell(R9), CX
	MOVL CX, const_hkObjInt(BX)
	MOVQ $(const_hkPromHeader|const_hkPromHandled), CX
	MOVQ CX, const_hkPfstPCell(BX)
	MOVQ $const_hkPromFulfilled, (const_hkPfstPCell+8)(BX)
	MOVQ R9, CX
	SHLQ $32, CX
	MOVQ CX, (const_hkPfstPCell+16)(BX)
	MOVQ const_hkDrainResult(R13), X0; MOVHPS (const_hkDrainResult+8)(R13), X0
	MOVQ X0, (const_hkPfstPCell+24)(BX); MOVHPS X0, ((const_hkPfstPCell+24)+8)(BX)
	// The value thunk.
	MOVL (const_hkElemCellBase+8)(R8), DX
	ADDQ SI, DX
	MOVQ $const_hkFnObjHeader, CX
	MOVQ CX, const_hkPfstThunk(BX)
	PFSTCOPY(8)
	PFSTCOPY(24)
	PFSTCOPY(40)
	PFSTCOPY(56)
	PFSTCOPY(72)
	PFSTCOPY(88)
	LEAQ const_hkPfstThunkBound(R9), CX
	MOVL CX, (const_hkPfstThunk+const_hkObjInt)(BX)
	MOVQ $const_hkPctorBoundHeader, CX
	MOVQ CX, const_hkPfstThunkBound(BX)
	MOVL (const_hkElemCellBase+40)(R8), CX
	SHLQ $32, CX
	MOVL (const_hkElemCellBase+24)(R8), DX
	ORQ  DX, CX
	MOVQ CX, (const_hkPfstThunkBound+8)(BX)
	LEAQ const_hkPfstThunkArgs(R9), CX
	MOVQ CX, (const_hkPfstThunkBound+16)(BX)
	MOVQ $const_hkPctorArgsHeader, CX
	MOVQ CX, const_hkPfstThunkArgs(BX)
	MOVQ $(2|2<<32), CX
	MOVQ CX, (const_hkPfstThunkArgs+8)(BX)
	MOVQ $0, (const_hkPfstThunkArgs+16)(BX)
	MOVQ const_hkPromResult(R10), X0; MOVHPS (const_hkPromResult+8)(R10), X0
	MOVQ X0, (const_hkPfstThunkArgs+24)(BX); MOVHPS X0, ((const_hkPfstThunkArgs+24)+8)(BX)
	MOVQ (const_hkElemCellBase+32)(R11), X0; MOVHPS ((const_hkElemCellBase+32)+8)(R11), X0
	MOVQ X0, (const_hkPfstThunkArgs+40)(BX); MOVHPS X0, ((const_hkPfstThunkArgs+40)+8)(BX)
	// The then's derived promise, pending.
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, const_hkPfstD(BX)
	MOVQ $0, (const_hkPfstD+8)(BX)
	MOVQ $0, (const_hkPfstD+16)(BX)
	MOVQ $0, (const_hkPfstD+24)(BX)
	MOVQ $0, (const_hkPfstD+const_hkEntriesStart)(BX)
	MOVL DI, (const_hkPfstD+const_hkObjProto)(BX)
	LEAQ const_hkPfstDCell(R9), CX
	MOVL CX, (const_hkPfstD+const_hkObjInt)(BX)
	MOVQ $const_hkPromHeader, CX
	MOVQ CX, const_hkPfstDCell(BX)
	MOVQ $0, (const_hkPfstDCell+8)(BX)
	LEAQ const_hkPfstD(R9), CX
	SHLQ $32, CX
	MOVQ CX, (const_hkPfstDCell+16)(BX)
	MOVQ $0, (const_hkPfstDCell+24)(BX)
	MOVQ $0, (const_hkPfstDCell+32)(BX)
	// Its reaction on p (kind ReactNormal, 0), the value thunk its fulfillment's handler.
	MOVQ $const_hkReactHeader, CX
	MOVQ CX, const_hkPfstReact(BX)
	LEAQ const_hkPfstPCell(R9), CX
	SHLQ $32, CX
	MOVQ CX, (const_hkPfstReact+8)(BX)
	LEAQ const_hkPfstDCell(R9), CX
	SHLQ $32, CX
	MOVQ CX, (const_hkPfstReact+16)(BX)
	MOVQ $0, (const_hkPfstReact+24)(BX)
	MOVQ $const_hkKindFunction, (const_hkPfstReact+const_hkReactFulfill)(BX)
	LEAQ const_hkPfstThunk(R9), CX
	MOVQ CX, (const_hkPfstReact+const_hkReactFulfill+8)(BX)
	MOVQ $const_hkKindUndef, (const_hkPfstReact+const_hkReactReject)(BX)
	MOVQ $0, (const_hkPfstReact+const_hkReactReject+8)(BX)
	MOVQ const_hkContinuation(SI), X0; MOVHPS (const_hkContinuation+8)(SI), X0
	MOVQ X0, (const_hkPfstReact+const_hkReactCtx)(BX); MOVHPS X0, ((const_hkPfstReact+const_hkReactCtx)+8)(BX)
	// Queued: p is fulfilled.
	LEAQ const_hkPfstReact(R9), CX
	TESTL R12, R12
	JNE  link
	MOVL CX, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL CX, const_hkReactNext(SI)(R12*1)
tail:
	MOVL CX, const_hkJobTail(SI)
	MOVQ $0, const_hkDrainFinally(R13)
	MOVQ $const_hkKindObject, const_hkDrainResult(R13)
	LEAQ const_hkPfstD(R9), CX
	MOVQ CX, const_hkDrainResult+8(R13)
	MOVL const_hkReactDerived(SI)(AX*1), R9
	XORL CX, CX
	RET
gobail:
	MOVL $1, CX
	RET
