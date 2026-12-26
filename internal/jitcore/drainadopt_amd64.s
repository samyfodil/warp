#include "textflag.h"
#include "go_asm.h"

// func drainAdopt()
//
// drainJobs's step for a job off the queue whose derived promise (R9) is to be resolved with the
// object in DrainState.Result, SI the arena, R13 the DrainState and AX the job's reaction (SI, R13,
// R9 and R14 kept): CX is 0 when it is done, 2 when the object has no then and fulfills the promise,
// 1 when Go is to resolve it (nothing written); as drainadopt_arm64.s.
TEXT ·drainAdopt(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ const_hkDrainResult(R13), $const_hkKindObject
	JNE  gobail
	CMPQ const_hkDrainThen(R13), $const_hkKindFunction
	JNE  lookup
	// DX: the object: no own property, the protected %Promise.prototype%, a promise's cell.
	MOVQ const_hkDrainResult+8(R13), DX
	MOVL const_hkPromiseProto(SI), CX
	TESTL CX, CX
	JEQ  lookup
	CMPL const_hkObjProto(SI)(DX*1), CX
	JNE  lookup
	CMPL const_hkObjCount(SI)(DX*1), $0
	JNE  lookup
	MOVL const_hkObjInt(SI)(DX*1), CX
	TESTL CX, CX
	JEQ  lookup
	CMPB (SI)(CX*1), $const_hkTagPromise
	JNE  lookup
	// The derived promise: settled, nothing to do; resolved with itself, Go's TypeError.
	LEAQ (SI)(R9*1), R10
	CMPL const_hkPromState(R10), $0
	JNE  done
	CMPL const_hkPromObj(R10), DX
	JEQ  gobail
	// The reaction (R8) young or remembered, R11 the queue's tail too.
	LEAQ (SI)(AX*1), R8
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  ryoung
	TESTB $const_hkRemembered, const_hkGCFlags(R8)
	JEQ  gobail
ryoung:
	MOVL const_hkJobTail(SI), R11
	TESTL R11, R11
	JEQ  commit
	TESTB $const_hkOld, const_hkGCFlags(SI)(R11*1)
	JEQ  commit
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R11*1)
	JEQ  gobail
commit:
	MOVL $const_hkReactResolveThenable, const_hkReactKind(R8)
	MOVL $0, const_hkReactSource(R8)
	MOVL $0, const_hkReactNext(R8)
	MOVQ const_hkDrainThen(R13), X0; MOVHPS (const_hkDrainThen+8)(R13), X0
	MOVQ X0, const_hkReactFulfill(R8); MOVHPS X0, (const_hkReactFulfill+8)(R8)
	MOVQ const_hkDrainResult(R13), X0; MOVHPS (const_hkDrainResult+8)(R13), X0
	MOVQ X0, const_hkReactReject(R8); MOVHPS X0, (const_hkReactReject+8)(R8)
	MOVQ const_hkContinuation(SI), X0; MOVHPS (const_hkContinuation+8)(SI), X0
	MOVQ X0, const_hkReactCtx(R8); MOVHPS X0, (const_hkReactCtx+8)(R8)
	TESTL R11, R11
	JNE  link
	MOVL AX, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL AX, const_hkReactNext(SI)(R11*1)
tail:
	MOVL AX, const_hkJobTail(SI)
done:
	XORL CX, CX
	RET
lookup:
	// DX: the key; DI the level, an array or a plain object.
	MOVQ const_hkDrainResult+8(R13), DI
	ADDQ SI, DI
	MOVL const_hkDrainThenKey(R13), DX
	TESTL DX, DX
	JEQ  gobail
level:
	MOVL const_hkObjInt(DI), CX
	TESTL CX, CX
	JEQ  plain
	CMPB (SI)(CX*1), $const_hkTagElements
	JNE  gobail
plain:
	MOVL const_hkObjNext(DI), CX
	TESTL CX, CX
	JEQ  hashless
	MOVL const_hkExtHash(SI)(CX*1), CX
	TESTL CX, CX
	JNE  hash
hashless:
	// R12: the level's entries left; its summary of its names, taken at that count, may rule the
	// key out.
	MOVL const_hkObjCount(DI), R12
	TESTL R12, R12
	JEQ  up
	CMPL R12, $const_hkNamesMax
	JCC  capacity
	CMPL const_hkObjInt(DI), $0
	JNE  capacity
	MOVL const_hkObjFlags(DI), BX
	MOVL BX, CX
	SHRL $const_hkNamesShift, CX
	ANDL $(const_hkNamesMax-1), CX
	CMPL CX, R12
	JNE  capacity
	MOVL DX, CX
	SHRL $3, CX
	ANDL $15, CX
	ADDL $const_hkNamesBits, CX
	SHRL CX, BX
	TESTL $1, BX
	JEQ  up
capacity:
	// CX: the direct block's capacity, from the cell's size.
	MOVL const_hkCellSize(DI), BX
	MOVL $const_hkDirectProps, CX
	CMPL BX, $const_hkObjTotal
	JEQ  scan
	MOVL $const_hkFnDirect, CX
	CMPL BX, $const_hkFnObjTotal
	JEQ  scan
	SUBL $const_hkEntriesStart, BX
	MOVL BX, AX
	XORL DX, DX
	MOVL $const_hkPropEntry, CX
	DIVL CX
	MOVL AX, CX
	MOVL const_hkDrainThenKey(R13), DX
scan:
	// R8: the block's cell, R10 its entry, R11 the cell's next-block word, CX the block's end.
	MOVQ DI, R8
	LEAQ const_hkEntriesStart(DI), R10
	MOVQ $const_hkObjNext, R11
block:
	CMPQ R12, CX
	CMOVQCS R12, CX
	SUBQ CX, R12
	IMULQ $const_hkPropEntry, CX
	ADDQ R10, CX
entry:
	CMPL DX, (R10)
	JNE  skip
	TESTL $const_hkPropHidden, 4(R10)
	JEQ  gobail
skip:
	ADDQ $const_hkPropEntry, R10
	CMPQ R10, CX
	JCS  entry
	TESTQ R12, R12
	JEQ  up
	MOVL (R8)(R11*1), R8
	TESTL R8, R8
	JEQ  up
	ADDQ SI, R8
	LEAQ const_hkExtEntries(R8), R10
	MOVQ $const_hkExtProps, CX
	MOVQ $const_hkExtNext, R11
	JMP  block
hash:
	// CX: the level's hash index; R12 the buckets left, R11 the mask, R8 the bucket.
	MOVL const_hkPHCap(SI)(CX*1), R12
	LEAL -1(R12), R11
	MOVL $const_hkPHMul, R8
	IMULL DX, R8
	ANDL R11, R8
hprobe:
	TESTL R12, R12
	JEQ  up
	IMUL3L $const_hkPHBucket, R8, R10
	ADDL CX, R10
	MOVL const_hkPHBuckets(SI)(R10*1), BX
	TESTL BX, BX
	JEQ  up
	CMPL BX, DX
	JNE  hbump
	MOVL const_hkPHBuckets+4(SI)(R10*1), BX
	ADDL const_hkPHBuckets+8(SI)(R10*1), BX
	ADDL $const_hkBody, BX
	CMPL (SI)(BX*1), DX
	JNE  hbump
	TESTL $const_hkPropHidden, 4(SI)(BX*1)
	JEQ  gobail
hbump:
	INCL R8
	ANDL R11, R8
	DECL R12
	JMP  hprobe
up:
	MOVL const_hkObjProto(DI), CX
	TESTL CX, CX
	JEQ  absent
	LEAQ (SI)(CX*1), DI
	JMP  level
absent:
	MOVL $2, CX
	RET
gobail:
	MOVL $1, CX
	RET
