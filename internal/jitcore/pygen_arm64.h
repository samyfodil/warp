// handPyGenResume: pygen_amd64.h's, R4 the generator object, R6 the consumer's instruction, R17 the
// continuation (a decline returns 4 bytes past it), R0 the consumer's window and R2 its constants.
TEXT ·handPyGenResume(SB), NOSPLIT|NOFRAME, $0-0
	// R8: the generator's cell.
	ADD  R4, R1, R7
	MOVWU const_hkObjInt(R7), R3
	CBZ  R3, pghandoff
	ADD  R3, R1, R8
	MOVBU (R8), R7
	CMP  $const_hkTagGenerator, R7
	BNE  pghandoff
	MOVWU const_hkGenState(R8), R7
	CMP  $const_hkGenSuspended, R7
	BNE  pghandoff
	MOVWU const_hkGenNative(R8), R7
	CBZ  R7, pghandoff
	MOVBU const_hkGCFlags(R8), R7
	TBZ  $const_hkOldBit, R7, pgfn
	TBZ  $const_hkRememberedBit, R7, pghandoff
pgfn:
	// R9: the function's entry (R5 its flat id), with code.
	MOVWU const_hkGenFunc(R8), R5
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  pghandoff
	MOVWU const_hkFnTab(R1), R9
	ADD  R1, R9, R9
	ADD  R5<<const_hkFnTabShift, R9, R9
	MOVD (R9), R7
	CBZ  R7, pghandoff
	// R10: the parked window's registers, R11 their size; its frame object slot (n+1) empty and its
	// yield's register holding an uncounted value.
	MOVWU const_hkGenFrame(R8), R10
	ADD  R10, R1, R10
	ADD  $const_hkCellHeader, R10, R10
	MOVWU const_hkFnTabMeta(R9), R11
	ADD  R11, R10, R7
	MOVD 16(R7), R7
	CBNZ R7, pghandoff
	MOVWU const_hkGenYield(R8), R12
	CMP  $0xFFFF, R12
	BHI  pghandoff
	ADD  R12<<4, R10, R7
	MOVD (R7), R7
	CMP  $63, R7
	BHI  pghandoff
	MOVD $const_hkPyUncounted, R13
	LSR  R7, R13, R13
	TBZ  $0, R13, pghandoff
	// The depth limit, and room for the frame (R14 the stack pointer, R15 the frame's end).
	MOVWU const_hkPyDepth(R1), R7
	MOVWU const_hkPyDepth+4(R1), R13
	CMP  R13, R7
	BHS  pghandoff
	MOVD const_hkStackSP(R1), R14
	MOVWU const_hkFnTabFrame(R9), R15
	ADD  R14, R15, R15
	MOVD const_hkStackLimit(R1), R7
	CMP  R7, R15
	BHI  pghandoff

	// No way back: the frame, as mem.PushFrameNoZero writes it.
	MOVD R15, const_hkStackSP(R1)
	ADD  R14, R1, R13
	MOVWU const_hkPyTabSlots(R9), R7
	ORR  R7<<32, R14, R7
	MOVD R7, (R13)
	// R13: the window; the registers moved in.
	ADD  $8, R13, R13
	MOVD ZR, R7
pgmove:
	CMP  R11, R7
	BHS  pgmoved
	ADD  R7, R10, R12
	LDP  (R12), (R3, R15)
	STP  (ZR, ZR), (R12)
	ADD  R7, R13, R12
	STP  (R3, R15), (R12)
	ADD  $16, R7, R7
	B    pgmove
pgmoved:
	MOVWU const_hkGenYield(R8), R7
	ADD  R7<<4, R13, R7
	MOVD $const_hkPyKNone, R3
	STP  (R3, ZR), (R7)
	// R12: the call record, past the registers.
	ADD  R11, R13, R12
	MOVW R6, const_hkPyRecPC(R12)
	ADD  R11, R10, R7
	MOVWU 8(R7), R7
	MOVW R7, const_hkPyRecFunc(R12)
	MOVW R4, const_hkPyRecGen(R12)
	MOVD const_hkCurrent(R1), R7
	MOVD R7, const_hkPyRecCaller(R12)
	MOVD R17, const_hkPyRecResume(R12)
	SUB  R1, R2, R7
	MOVW R7, const_hkPyRecConsts(R12)
	// Running, entered at its park's code offset.
	MOVWU const_hkGenNative(R8), R7
	MOVD const_hkPyTabCode(R9), R3
	ADD  R3, R7, R7
	MOVW ZR, const_hkGenNative(R8)
	MOVD $const_hkGenRunning, R3
	MOVW R3, const_hkGenState(R8)
	ORR  R5<<32, R14, R3
	MOVD R3, const_hkCurrent(R1)
	MOVWU const_hkPyDepth(R1), R3
	ADD  $1, R3, R3
	MOVW R3, const_hkPyDepth(R1)
	MOVD R13, R0
	MOVWU const_hkFnTabConsts(R9), R2
	ADD  R1, R2, R2
	JMP  (R7)

pghandoff:
	HANDOFF
