// handGenResume: gencall_amd64.h's, R13 the generator object, R15 the object the step's result goes
// in (0: none yet), R14 the record word1 of the consumer's call, R17 the resume address, R21 and R22
// the value the resume delivers. R30 untouched.
TEXT ·handGenResume(SB), NOSPLIT|NOFRAME, $0-0
	// R19: the generator's cell, R8 its address; R20 the code offset of its park.
	ADD  R13, R1, R7
	MOVWU const_hkObjInt(R7), R19
	CBZ  R19, handoff
	ADD  R19, R1, R8
	MOVBU (R8), R7
	CMP  $const_hkTagGenerator, R7
	BNE  handoff
	MOVWU const_hkGenNative(R8), R20
	CBZ  R20, handoff
	MOVWU const_hkGenState(R8), R7
	CMP  $const_hkGenSuspended, R7
	BEQ  young
	CBNZ R7, handoff
young:
	MOVBU const_hkGCFlags(R8), R7
	TBZ  $const_hkOldBit, R7, fn
	TBZ  $const_hkRememberedBit, R7, handoff
fn:
	// R6: the native table entry of the function (R5 its flat id), a sync generator of the running
	// realm with code.
	MOVWU const_hkGenFunc(R8), R5
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  handoff
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, handoff
	MOVWU const_hkFnTabFlags(R6), R7
	TBZ  $const_hkFnTabFlagGenBit, R7, handoff
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R4
	CMP  R4, R7
	BNE  handoff
	// R16: the heap frame, as large as the code's frame (R7), which with the charge frame fits past
	// the stack pointer (chargeActivation's test).
	MOVWU const_hkGenFrame(R8), R16
	MOVWU const_hkFnTabFrame(R6), R7
	ADD  R16, R1, R4
	MOVWU 4(R4), R4
	CMP  R7, R4
	BLO  handoff
	MOVD const_hkStackSP(R1), R4
	ADD  R4, R7, R7
	ADD  $const_hkGenAcct, R7, R7
	MOVD const_hkStackLimit(R1), R4
	CMP  R4, R7
	BHI  handoff
	// Taken: the value in the yield's register (none at the start), and a delegating park's mode
	// next (Number 0) in the register after it.
	MOVWU const_hkGenState(R8), R7
	CMP  $const_hkGenSuspended, R7
	BNE  charge
	MOVWU const_hkGenYield(R8), R7
	AND  $0x7FFFFFFF, R7, R11
	ADD  R16, R1, R4
	ADD  $const_hkCellHeader, R4, R4
	ADD  R11<<4, R4, R4
	STP  (R21, R22), (R4)
	TBZ  $const_hkGenYieldStarBit, R7, charge
	STP  (ZR, ZR), 16(R4)
charge:
	// R4: the charge frame's address, R7 its ref, its slots numbers until written.
	MOVD const_hkStackSP(R1), R7
	ADD  R7, R1, R4
	MOVD $const_hkGenAcctHeader, R11
	ORR  R7, R11, R11
	MOVD R11, (R4)
	ADD  $const_hkFrameHeader, R4, R11
	ADD  $const_hkGenAcct, R4, R12
czero:
	STP.P (ZR, ZR), 16(R11)
	CMP  R12, R11
	BLO  czero
	ADD  $const_hkGenAcct, R7, R11
	MOVD R11, const_hkStackSP(R1)
	MOVD R17, const_hkACResume(R4)
	MOVD $1, R11
	ORR  R11<<63, R14, R14
	MOVD R14, const_hkACSite(R4)
	MOVD const_hkCurrent(R1), R11
	MOVD R11, const_hkACCaller(R4)
	MOVD R13, const_hkACReact(R4)
	MOVD R15, const_hkGCOut(R4)
	// The consumer's handler stack kept, with the realm; the body runs on its own.
	MOVD const_hkHandlerSP(R1), R11
	MOVD R11, const_hkACHSP(R4)
	MOVWU const_hkHandlerStack(R1), R11
	MOVBU const_hkRealm(R1), R12
	ORR  R12<<32, R11, R11
	MOVD $1, R12
	ORR  R12<<63, R11, R11
	MOVD R11, const_hkACHStack(R4)
	// Running, with its handler stack: the cell's word cleared.
	MOVD $const_hkGenRunning, R11
	MOVW R11, const_hkGenState(R8)
	MOVW ZR, const_hkGenNative(R8)
	MOVWU const_hkGenHandlers(R8), R11
	CBNZ R11, have
	MOVWU const_hkSpareHandlers(R1), R11
	CBZ  R11, have
	ADD  R11, R1, R12
	MOVWU const_hkCellHeader(R12), R12
	MOVW R12, const_hkSpareHandlers(R1)
have:
	MOVW R11, const_hkHandlerStack(R1)
	MOVD ZR, R12
	CBZ  R11, hcap
	ADD  R11, R1, R12
	MOVWU 4(R12), R12
	SUB  $const_hkCellHeader, R12, R12
	LSR  $const_hkHandlerRecShift, R12, R12
hcap:
	MOVWU const_hkGenHandlerSP(R8), R11
	ORR  R12<<32, R11, R11
	MOVD R11, const_hkHandlerSP(R1)
	MOVW ZR, const_hkGenHandlers(R8)
	// The record a sentinel naming the generator, the charge frame its word1; HdrCurrent the heap
	// frame and the function.
	ADD  R16, R1, R0
	ADD  $const_hkCellHeader, R0, R0
	MOVWU const_hkFnTabMeta(R6), R11
	ADD  R11, R0, R11
	MOVD $const_hkSentinelRec, R12
	ORR  R19, R12, R12
	STP  (R12, R7), (R11)
	ORR  R5<<32, R16, R11
	MOVD R11, const_hkCurrent(R1)
	MOVD R11, const_hkACEntry(R4)
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	MOVD (R6), R9
	ADD  R20, R9, R9
	JMP  (R9)
handoff:
	HANDOFF

// handGenEnd: gencall_amd64.h's, R0 the code, R6 the record's word1, R4 the charge frame's address
// from here.
TEXT ·handGenEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU R6, R7
	ADD  R7, R1, R4
	MOVD R0, const_hkACCode(R4)
	MOVD const_hkACEntry(R4), R9
	LSR  $32, R9, R10
	MOVWU const_hkFnTab(R1), R11
	ADD  R1, R11, R11
	ADD  R10<<const_hkFnTabShift, R11, R11
	MOVWU const_hkFnTabMeta(R11), R11
	MOVWU R9, R9
	ADD  R9, R1, R9
	ADD  $const_hkCellHeader, R9, R9
	ADD  R11, R9, R11
	MOVD ZR, 8(R11)
	// R21, R22: the operand (the park's scratch words) or the result (the window's slot 0).
	LDP  const_hkScratch2(R1), (R21, R22)
	CBNZ R0, value
	LDP  (R9), (R21, R22)
value:
	STP  (R21, R22), const_hkACResult(R4)
	// R6: the generator's address.
	MOVWU const_hkACReact(R4), R6
	ADD  R6, R1, R6
	MOVWU const_hkObjInt(R6), R6
	ADD  R6, R1, R6
	MOVWU const_hkHandlerStack(R1), R9
	CBZ  R9, hpark
	ADD  R9, R1, R10
	MOVBU const_hkGCFlags(R10), R7
	TBNZ $const_hkPinnedBit, R7, togo
	MOVWU const_hkHandlerSP(R1), R7
	CBNZ R7, hpark
	MOVWU const_hkSpareHandlers(R1), R7
	MOVW R7, const_hkCellHeader(R10)
	MOVW R9, const_hkSpareHandlers(R1)
	MOVD ZR, R9
hpark:
	MOVW R9, const_hkGenHandlers(R6)
	MOVWU const_hkHandlerSP(R1), R9
	MOVW R9, const_hkGenHandlerSP(R6)
	MOVD const_hkACHSP(R4), R9
	MOVD R9, const_hkHandlerSP(R1)
	MOVWU const_hkACHStack(R4), R9
	MOVW R9, const_hkHandlerStack(R1)
	MOVD $const_hkGenSuspended, R7
	CBNZ R0, state
	MOVD $const_hkGenCompleted, R7
state:
	MOVW R7, const_hkGenState(R6)
	MOVBU const_hkGCFlags(R6), R9
	TBZ  $const_hkOldBit, R9, realm
	TBZ  $const_hkRememberedBit, R9, togo
realm:
	MOVBU const_hkRealm(R1), R9
	MOVBU const_hkACHStack+4(R4), R10
	CMP  R9, R10
	BNE  togo
	// A delegating park's operand, an object (its inner step's result), is the step's result itself.
	CBZ  R0, result
	MOVWU const_hkGenYield(R6), R9
	TBZ  $const_hkGenYieldStarBit, R9, result
	CMP  $const_hkKindObject, R21
	BNE  togo
	MOVD R22, R13
	B    pop
result:
	// R13: the result object, R8 its address, which takes a reference while young or remembered.
	MOVWU const_hkGCOut(R4), R13
	CBZ  R13, togo
	ADD  R13, R1, R8
	MOVBU const_hkGCFlags(R8), R9
	TBZ  $const_hkOldBit, R9, out
	TBZ  $const_hkRememberedBit, R9, togo
out:
	STP  (R21, R22), const_hkEntValue(R8)
	MOVD $1, R9
	CBZ  R0, done
	MOVD ZR, R9
done:
	MOVD $const_hkKindBool, R7
	STP  (R7, R9), (const_hkEntValue+const_hkPropEntry)(R8)
pop:
	// The charge frame popped, the consumer's activation back, the result object in the out slot.
	SUB  R1, R4, R7
	MOVD R7, const_hkStackSP(R1)
	MOVD const_hkACResume(R4), R17
	MOVD const_hkACCaller(R4), R7
	MOVD R7, const_hkCurrent(R1)
	MOVWU R7, R9
	ADD  R9, R1, R0
	ADD  $const_hkFrameHeader, R0, R0
	LSR  $32, R7, R9
	MOVWU const_hkFnTab(R1), R10
	ADD  R1, R10, R10
	ADD  R9<<const_hkFnTabShift, R10, R10
	MOVWU const_hkFnTabConsts(R10), R2
	ADD  R1, R2, R2
	OUTSLOT(R9)
	MOVD $const_hkKindObject, R10
	STP  (R10, R13), (R9)
	JMP  (R17)
togo:
	// The instruction's handoff, which the driver answers with the resume's end (genCallOp).
	MOVD $const_hkHostCallGen, R7
	MOVB R7, const_hkHostCall(R1)
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVD const_hkACResume(R4), R17
	MOVD const_hkACCaller(R4), R7
	MOVD R7, const_hkCurrent(R1)
	MOVWU R7, R9
	ADD  R9, R1, R0
	ADD  $const_hkFrameHeader, R0, R0
	HANDOFF

// handGenNextHost: gencall_amd64.h's, this R[b] at R3.
TEXT ·handGenNextHost(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BNE  gocall
	MOVWU 8(R3), R5
	ADD  R5, R1, R7
	MOVWU const_hkObjInt(R7), R5
	CBZ  R5, gocall
	ADD  R5, R1, R8
	MOVBU (R8), R7
	CMP  $const_hkTagGenerator, R7
	BNE  gocall
	MOVWU const_hkGenFunc(R8), R5
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  gocall
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, gocall
	MOVWU const_hkFnTabFlags(R6), R7
	TBZ  $const_hkFnTabFlagGenBit, R7, gocall
	B    ·handGenNext(SB)
gocall:
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)

// handGenNext: gencall_amd64.h's, this R[b] at R3, the call's operands in R9.
TEXT ·handGenNext(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R3), R13
	MOVD $const_hkKindUndef, R21
	MOVD ZR, R22
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CBZ  R4, word
	LDP  32(R3), (R21, R22)
word:
	// R14: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	B    ·handGenStep(SB)
handoff:
	HANDOFF

// handYieldStarResume: gencall_amd64.h's, R15 the module's for-of table cell's ref.
TEXT ·handYieldStarResume(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	ADD  R15, R1, R15
	LDP  16(R12), (R4, R5)
	CMP  $const_hkKindNumber, R4
	BNE  handoff
	CBNZ R5, handoff
	MOVD 16(R11), R4
	CMP  $const_hkKindFunction, R4
	BNE  handoff
	MOVWU 24(R11), R4
	MOVWU const_hkForOfGenNext(R15), R5
	CMP  R5, R4
	BNE  handoff
	MOVD (R11), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R11), R13
	LDP  (R12), (R21, R22)
	STP  (ZR, ZR), 16(R10)
	// R14: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	B    ·handGenStep(SB)
handoff:
	HANDOFF

// handGenStep: gencall_amd64.h's, the result object's ref in R15.
TEXT ·handGenStep(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkRealmProtos(R1), R5
	CBZW R5, handoff
	ADD  R5, R1, R5
bump:
	MOVD const_hkHeapNext(R1), R15
	ADD  $const_hkResultIterTotal, R15, R4
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R4
	BHI  refill
	MOVD R4, const_hkHeapNext(R1)
	ADD  R15, R1, R4
	MOVD $const_hkResultIterHeader, R6
	MOVD R6, (R4)
	STP  (ZR, ZR), 8(R4)
	STP  (ZR, ZR), 24(R4)
	STP  (ZR, ZR), 40(R4)
	STP  (ZR, ZR), 56(R4)
	MOVD ZR, 72(R4)
	MOVD $2, R6
	MOVW R6, const_hkObjCount(R4)
	MOVWU const_hkObjectProto(R1), R6
	MOVW R6, const_hkObjProto(R4)
	MOVWU const_hkResultIterShape(R5), R6
	MOVW R6, const_hkObjShape(R4)
	MOVWU (const_hkResultIterShape+4)(R5), R6
	MOVW R6, const_hkEntName(R4)
	MOVWU (const_hkResultIterShape+8)(R5), R6
	MOVW R6, (const_hkEntName+const_hkPropEntry)(R4)
	MOVD $const_hkDataAttrs, R6
	MOVW R6, const_hkEntFlags(R4)
	MOVW R6, (const_hkEntFlags+const_hkPropEntry)(R4)
	MOVD $const_hkKindUndef, R6
	MOVD R6, const_hkEntValue(R4)
	MOVD $const_hkKindBool, R6
	MOVD R6, (const_hkEntValue+const_hkPropEntry)(R4)
	B    ·handGenResume(SB)
refill:
	REFILL(bump)
handoff:
	HANDOFF
