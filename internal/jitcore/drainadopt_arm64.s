#include "textflag.h"
#include "go_asm.h"

// func drainAdopt()
//
// drainJobs's step for a job off the queue whose derived promise (R6) is to be resolved with an
// object (R21, R22), R1 the arena, R20 the DrainState, R3 the job's reaction and R4 its address (R1,
// R3, R4, R6, R20, R21 and R22 kept): R0 is 0 when it is done, 2 when the object has no then and
// fulfills the promise, 1 when Go is to resolve it (nothing written). resolvePromise's adoption of a
// plain promise of the running realm while its protector holds, whose then is then the intrinsic
// (DrainState.Then): the job's reaction, rewritten, is the PromiseResolveThenableJob newReaction would
// make (the continuation data current), queued. A settled derived promise is left as it is; resolving
// one with itself (a TypeError), a reaction or queue tail a tenured cell outside the remembered set
// (mem.Barrier) go to Go.
//
// Any other object's then is looked up (Get(object, "then"), DrainState.ThenKey) along its prototype
// chain of plain objects and arrays, as handGetProp walks it: a level's summary of its names
// (value.ObjNamesShift) without the key's bit skips it, else its hash index is probed or its entries
// scanned. A then found and an exotic level other than an array go to Go; none found answers 2.
TEXT ·drainAdopt(SB), NOSPLIT|NOFRAME, $0-0
	CMP  $const_hkKindObject, R21
	BNE  gobail
	// R9: the object: no own property, the protected %Promise.prototype% (then known), a promise's cell.
	ADD  R22, R1, R9
	MOVD const_hkDrainThen(R20), R10
	CMP  $const_hkKindFunction, R10
	BNE  lookup
	MOVWU const_hkPromiseProto(R1), R10
	CBZW R10, lookup
	MOVWU const_hkObjProto(R9), R11
	CMPW R10, R11
	BNE  lookup
	MOVWU const_hkObjCount(R9), R11
	CBNZW R11, lookup
	MOVWU const_hkObjInt(R9), R11
	CBZW R11, lookup
	ADD  R11, R1, R11
	MOVBU (R11), R12
	CMP  $const_hkTagPromise, R12
	BNE  lookup
	// The derived promise: settled, nothing to do; resolved with itself, Go's TypeError.
	ADD  R6, R1, R7
	MOVWU const_hkPromState(R7), R12
	CBNZW R12, done
	MOVWU const_hkPromObj(R7), R12
	CMPW R22, R12
	BEQ  gobail
	// R14: the tenure boundary; the reaction young or remembered, R13 the queue's tail too.
	MOVWU const_hkSweepMirror(R1), R14
	CBZW R14, gobail
	ADD  R14, R1, R14
	MOVWU const_hkTenure(R14), R14
	CMP  R14, R3
	BHS  ryoung
	MOVBU const_hkGCFlags(R4), R12
	TBZ  $const_hkRememberedBit, R12, gobail
ryoung:
	MOVWU const_hkJobTail(R1), R13
	CBZW R13, commit
	CMP  R14, R13
	BHS  commit
	ADD  R13, R1, R12
	MOVBU const_hkGCFlags(R12), R12
	TBZ  $const_hkRememberedBit, R12, gobail
commit:
	MOVD $const_hkReactResolveThenable, R12
	MOVW R12, const_hkReactKind(R4)
	MOVW ZR, const_hkReactSource(R4)
	MOVW ZR, const_hkReactNext(R4)
	LDP  const_hkDrainThen(R20), (R9, R10)
	STP  (R9, R10), const_hkReactFulfill(R4)
	STP  (R21, R22), const_hkReactReject(R4)
	LDP  const_hkContinuation(R1), (R9, R10)
	STP  (R9, R10), const_hkReactCtx(R4)
	CBNZW R13, link
	MOVW R3, const_hkJobHead(R1)
	B    tail
link:
	ADD  R13, R1, R12
	MOVW R3, const_hkReactNext(R12)
tail:
	MOVW R3, const_hkJobTail(R1)
done:
	MOVD $0, R0
	RET
lookup:
	// R12: the key; R24 the level, an array or a plain object.
	MOVD const_hkDrainThenKey(R20), R12
	CBZ  R12, gobail
	MOVD R9, R24
level:
	MOVWU const_hkObjInt(R24), R13
	CBZW R13, plain
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $const_hkTagElements, R13
	BNE  gobail
plain:
	MOVWU const_hkObjNext(R24), R13
	CBZW R13, hashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZW R13, hash
hashless:
	// R5: the level's entries; its summary of its names, taken at that count, may rule the key out.
	MOVWU const_hkObjCount(R24), R5
	CBZ  R5, up
	CMP  $const_hkNamesMax, R5
	BHS  capacity
	MOVWU const_hkObjInt(R24), R13
	CBNZW R13, capacity
	MOVWU const_hkObjFlags(R24), R13
	UBFX $const_hkNamesShift, R13, $const_hkNamesStampBits, R14
	CMP  R5, R14
	BNE  capacity
	UBFX $3, R12, $4, R14
	ADD  $const_hkNamesBits, R14, R14
	LSR  R14, R13, R13
	TBZ  $0, R13, up
capacity:
	// R15: the direct block's capacity, from the cell's size.
	MOVWU const_hkCellSize(R24), R13
	MOVD $const_hkDirectProps, R15
	CMP  $const_hkObjTotal, R13
	BEQ  scan
	MOVD $const_hkFnDirect, R15
	CMP  $const_hkFnObjTotal, R13
	BEQ  scan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R15
	UDIV R15, R13, R15
scan:
	// R11: the block's cell, R10 its entry, R16 the cell's next-block word, R8 the entries seen.
	MOVD R24, R11
	ADD  $const_hkEntriesStart, R24, R10
	MOVD $const_hkObjNext, R16
	MOVD ZR, R8
block:
	SUB  R8, R5, R13
	CMP  R15, R13
	CSEL LO, R13, R15, R14
	ADD  R14, R8, R8
entry:
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  skip
	MOVWU 4(R10), R13
	TST  $const_hkPropHidden, R13
	BEQ  gobail
skip:
	ADD  $const_hkPropEntry, R10, R10
	SUBS $1, R14, R14
	BNE  entry
	CMP  R5, R8
	BHS  up
	MOVWU (R11)(R16), R11
	CBZW R11, up
	ADD  R11, R1, R11
	ADD  $const_hkExtEntries, R11, R10
	MOVD $const_hkExtProps, R15
	MOVD $const_hkExtNext, R16
	B    block
hash:
	// R13: the level's hash index; R5 its capacity, R15 the mask, R8 the start, R14 the probe.
	ADD  R13, R1, R13
	MOVWU const_hkPHCap(R13), R5
	SUB  $1, R5, R15
	MOVD $const_hkPHMul, R14
	MULW R12, R14, R8
	AND  R15, R8, R8
	MOVD ZR, R14
hprobe:
	CMP  R5, R14
	BHS  up
	ADD  R14, R8, R11
	AND  R15, R11, R11
	MOVD $const_hkPHBucket, R10
	MADD R10, R13, R11, R10
	ADD  $const_hkPHBuckets, R10, R10
	MOVWU (R10), R11
	CBZW R11, up
	CMP  R12, R11
	BNE  hbump
	MOVWU 4(R10), R11
	MOVWU 8(R10), R16
	ADD  R11, R1, R11
	ADD  R16, R11, R11
	ADD  $const_hkBody, R11, R11
	MOVWU (R11), R16
	CMP  R12, R16
	BNE  hbump
	MOVWU 4(R11), R16
	TST  $const_hkPropHidden, R16
	BEQ  gobail
hbump:
	ADD  $1, R14, R14
	B    hprobe
up:
	MOVWU const_hkObjProto(R24), R13
	CBZW R13, absent
	ADD  R13, R1, R24
	B    level
absent:
	MOVD $2, R0
	RET
gobail:
	MOVD $1, R0
	RET
