#include "textflag.h"
#include "go_asm.h"

// func drainFinallyEnter()
//
// drainResolver's step for a .then reaction whose handler is a bound function over the running
// realm's finally thunk target (thenFinally or catchFinally), R1 the arena, R20 the DrainState, R3
// the job, R4 its address, R10 the handler's bound cell and R11 DrainState.FinData's address (R1, R3,
// R4 and R20 kept): R0 is 3, R8 onFinally's address among the bound arguments and DrainState.Finally
// those arguments, when its bound arguments are (onFinally, C, isCatch) with onFinally a function
// with a flat id, C the data's %Promise% and isCatch a Boolean, while the running realm's promise
// protector holds: the loop enters onFinally with no arguments as it enters a handler (or leaves the
// job queued). 1 when Go is to run the job (nothing written).
TEXT ·drainFinallyEnter(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkPromiseProto(R1), R12
	CBZW R12, gobail
	// R9: the bound arguments, R12 their address.
	MOVWU const_hkBoundArgs(R10), R9
	CBZW R9, gobail
	ADD  R9, R1, R12
	MOVBU (R12), R13
	CMP  $const_hkTagElements, R13
	BNE  gobail
	MOVBU const_hkElemFmt(R12), R13
	TST  $const_hkElemStride8, R13
	BNE  gobail
	MOVWU const_hkElemLength(R12), R13
	CMP  $3, R13
	BNE  gobail
	MOVD (const_hkElemCellBase+16)(R12), R13
	CMP  $const_hkKindFunction, R13
	BNE  gobail
	MOVWU (const_hkElemCellBase+24)(R12), R13
	MOVWU (const_hkElemCellBase+56)(R11), R14
	CMPW R14, R13
	BNE  gobail
	MOVD (const_hkElemCellBase+32)(R12), R13
	CMP  $const_hkKindBool, R13
	BNE  gobail
	MOVD const_hkElemCellBase(R12), R13
	CMP  $const_hkKindFunction, R13
	BNE  gobail
	MOVWU (const_hkElemCellBase+8)(R12), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R13
	LSRW $const_hkFuncIDShift, R13, R13
	CBZW R13, gobail
	MOVD R9, const_hkDrainFinally(R20)
	ADD  $const_hkElemCellBase, R12, R8
	MOVD $3, R0
	RET
gobail:
	MOVD $1, R0
	RET

// PFSTCOPY copies the 16 bytes at o in the object at R9 to o in the value thunk's object of the
// block at R16 (drainFinally).
#define PFSTCOPY(o) \
	LDP  o(R9), (R14, R15); \
	STP  (R14, R15), (const_hkPfstThunk+o)(R16)

// func drainFinally()
//
// drainJobs's step past onFinally's return for the job drainFinallyEnter took (DrainState.Finally
// its thunk's bound arguments), R1 the arena, R20 the DrainState and (R21, R22) what onFinally
// returned (R1 and R20 kept): R0 is 0 with R3 the job, R4 its address, R6 its derived promise and
// (R21, R22) and DrainState.Result the thunk's result, when the result is a primitive, so that
// PromiseResolve(%Promise%, result) is p, a new promise fulfilled with it: p, the value thunk (a
// copy of the data's over its bound cell: the realm's value thunk target, the undefined this, the
// arguments the job's source's result and isCatch) and the then's derived promise and reaction on
// p (its handler the value thunk, the continuation data current) bumped as one block (hkPfst*), the
// reaction queued; the derived promise is the result, which the loop resolves the job's derived
// promise with. DrainState.Finally is then 0. 1 when Go is to finish the thunk (an object or
// function result, the protector tripped, a full buffer, a tenured queue tail outside the
// remembered set; nothing written).
TEXT ·drainFinally(SB), NOSPLIT|NOFRAME, $0-0
	CMP  $const_hkKindObject, R21
	BEQ  gobail
	CMP  $const_hkKindFunction, R21
	BEQ  gobail
	// R7: the realm's %Promise.prototype%; R8 the data's address.
	MOVWU const_hkPromiseProto(R1), R7
	CBZW R7, gobail
	MOVD const_hkDrainFinData(R20), R8
	CBZ  R8, gobail
	ADD  R8, R1, R8
	// R3: the job, R4 its address, R5 its source's address; R11 the thunk's arguments' address.
	MOVD const_hkDrainReact(R20), R3
	ADD  R3, R1, R4
	MOVWU const_hkReactSource(R4), R5
	ADD  R5, R1, R5
	MOVD const_hkDrainFinally(R20), R11
	ADD  R11, R1, R11
	// R12: the job queue's tail, whose next word takes the reaction.
	MOVWU const_hkJobTail(R1), R12
	CBZW R12, alloc
	MOVWU const_hkSweepMirror(R1), R14
	CBZW R14, gobail
	ADD  R14, R1, R14
	MOVWU const_hkTenure(R14), R14
	CMP  R14, R12
	BHS  alloc
	ADD  R12, R1, R13
	MOVBU const_hkGCFlags(R13), R13
	TBZ  $const_hkRememberedBit, R13, gobail
alloc:
	// R13: the block, R16 its address.
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkPfstTotal, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  gobail
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R16
	// p: fulfilled with the result, handled (the then's).
	MOVD $const_hkExoObjHeader, R14
	MOVD R14, (R16)
	STP  (ZR, ZR), 8(R16)
	MOVD ZR, 24(R16)
	MOVD ZR, const_hkEntriesStart(R16)
	MOVW R7, const_hkObjProto(R16)
	ADD  $const_hkPfstPCell, R13, R14
	MOVW R14, const_hkObjInt(R16)
	MOVD $(const_hkPromHeader|const_hkPromHandled), R14
	MOVD R14, const_hkPfstPCell(R16)
	MOVD $const_hkPromFulfilled, R14
	LSL  $32, R13, R15
	STP  (R14, R15), (const_hkPfstPCell+8)(R16)
	STP  (R21, R22), (const_hkPfstPCell+24)(R16)
	// The value thunk.
	MOVWU (const_hkElemCellBase+8)(R8), R9
	ADD  R9, R1, R9
	MOVD $const_hkFnObjHeader, R14
	MOVD R14, const_hkPfstThunk(R16)
	PFSTCOPY(8)
	PFSTCOPY(24)
	PFSTCOPY(40)
	PFSTCOPY(56)
	PFSTCOPY(72)
	PFSTCOPY(88)
	ADD  $const_hkPfstThunkBound, R13, R14
	MOVW R14, (const_hkPfstThunk+const_hkObjInt)(R16)
	MOVD $const_hkPctorBoundHeader, R14
	MOVD R14, const_hkPfstThunkBound(R16)
	MOVWU (const_hkElemCellBase+24)(R8), R14
	MOVWU (const_hkElemCellBase+40)(R8), R15
	ORR  R15<<32, R14, R14
	ADD  $const_hkPfstThunkArgs, R13, R15
	STP  (R14, R15), (const_hkPfstThunkBound+8)(R16)
	MOVD $const_hkPctorArgsHeader, R14
	MOVD R14, const_hkPfstThunkArgs(R16)
	MOVD $(2|2<<32), R14
	STP  (R14, ZR), (const_hkPfstThunkArgs+8)(R16)
	LDP  const_hkPromResult(R5), (R14, R15)
	STP  (R14, R15), (const_hkPfstThunkArgs+24)(R16)
	LDP  (const_hkElemCellBase+32)(R11), (R14, R15)
	STP  (R14, R15), (const_hkPfstThunkArgs+40)(R16)
	// The then's derived promise, pending.
	MOVD $const_hkExoObjHeader, R14
	MOVD R14, const_hkPfstD(R16)
	STP  (ZR, ZR), (const_hkPfstD+8)(R16)
	MOVD ZR, (const_hkPfstD+24)(R16)
	MOVD ZR, (const_hkPfstD+const_hkEntriesStart)(R16)
	MOVW R7, (const_hkPfstD+const_hkObjProto)(R16)
	ADD  $const_hkPfstDCell, R13, R14
	MOVW R14, (const_hkPfstD+const_hkObjInt)(R16)
	MOVD $const_hkPromHeader, R14
	MOVD R14, const_hkPfstDCell(R16)
	ADD  $const_hkPfstD, R13, R14
	LSL  $32, R14, R14
	STP  (ZR, R14), (const_hkPfstDCell+8)(R16)
	STP  (ZR, ZR), (const_hkPfstDCell+24)(R16)
	// Its reaction on p (kind ReactNormal, 0), the value thunk its fulfillment's handler.
	MOVD $const_hkReactHeader, R14
	MOVD R14, const_hkPfstReact(R16)
	ADD  $const_hkPfstPCell, R13, R14
	LSL  $32, R14, R14
	ADD  $const_hkPfstDCell, R13, R15
	LSL  $32, R15, R15
	STP  (R14, R15), (const_hkPfstReact+8)(R16)
	MOVD ZR, (const_hkPfstReact+24)(R16)
	MOVD $const_hkKindFunction, R14
	ADD  $const_hkPfstThunk, R13, R15
	STP  (R14, R15), (const_hkPfstReact+const_hkReactFulfill)(R16)
	MOVD $const_hkKindUndef, R14
	STP  (R14, ZR), (const_hkPfstReact+const_hkReactReject)(R16)
	LDP  const_hkContinuation(R1), (R14, R15)
	STP  (R14, R15), (const_hkPfstReact+const_hkReactCtx)(R16)
	// Queued: p is fulfilled.
	ADD  $const_hkPfstReact, R13, R14
	CBNZW R12, link
	MOVW R14, const_hkJobHead(R1)
	B    tail
link:
	ADD  R12, R1, R15
	MOVW R14, const_hkReactNext(R15)
tail:
	MOVW R14, const_hkJobTail(R1)
	MOVD ZR, const_hkDrainFinally(R20)
	MOVD $const_hkKindObject, R21
	ADD  $const_hkPfstD, R13, R22
	STP  (R21, R22), const_hkDrainResult(R20)
	MOVWU const_hkReactDerived(R4), R6
	MOVD $0, R0
	RET
gobail:
	MOVD $1, R0
	RET
