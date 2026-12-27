// handPyGenResume: a Python for loop's step of a generator resumed in machine code (docs/89 §4.1),
// R13 the generator object, R10 the consumer's instruction, R11 the continuation, DI the consumer's
// window and DX its constants. A generator parked at a plain yield that left its code offset
// (GenNativeOff), young or remembered, whose function has code, no frame object and an uncounted
// value in the yield's register, is entered at its park as a call template enters a callee: its frame
// pushed, its registers moved in from the parked window (emptied), None in the yield's register,
// GenRunning, its call record naming the caller, the continuation, the instruction, the caller's
// constants, the function and the generator (mem.PyRecGenOff). Its yield's and return's templates
// pop it back to the continuation; its exits go to whatever entered the consumer's activation.
// Anything else, the depth limit and a full stack hand off.
TEXT ·handPyGenResume(SB), NOSPLIT|NOFRAME, $0-0
	// R8: the generator's cell.
	MOVL const_hkObjInt(SI)(R13*1), R8
	TESTL R8, R8
	JEQ  pghandoff
	CMPB (SI)(R8*1), $const_hkTagGenerator
	JNE  pghandoff
	CMPL const_hkGenState(SI)(R8*1), $const_hkGenSuspended
	JNE  pghandoff
	CMPL const_hkGenNative(SI)(R8*1), $0
	JEQ  pghandoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(R8*1)
	JEQ  pgfn
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R8*1)
	JEQ  pghandoff
pgfn:
	// R9: the function's entry, with code.
	MOVL const_hkGenFunc(SI)(R8*1), R9
	CMPL R9, (const_hkFnTab+4)(SI)
	JCC  pghandoff
	SHLQ $const_hkFnTabShift, R9
	MOVL const_hkFnTab(SI), AX
	ADDQ AX, R9
	CMPQ (SI)(R9*1), $0
	JEQ  pghandoff
	// CX: the parked window, whose frame object slot (n+1) is empty and whose yield's register holds
	// an uncounted value.
	MOVL const_hkGenFrame(SI)(R8*1), CX
	ADDQ SI, CX
	MOVL const_hkFnTabMeta(SI)(R9*1), BX
	CMPQ (const_hkCellHeader+16)(CX)(BX*1), $0
	JNE  pghandoff
	MOVL const_hkGenYield(SI)(R8*1), BX
	CMPL BX, $0xFFFF
	JHI  pghandoff
	SHLQ $4, BX
	MOVQ const_hkCellHeader(CX)(BX*1), BX
	CMPQ BX, $64
	JCC  pghandoff
	MOVQ $const_hkPyUncounted, AX
	BTQ  BX, AX
	JCC  pghandoff
	// The depth limit, and room for the frame (R12, AX its end).
	MOVL const_hkPyDepth(SI), AX
	CMPL AX, (const_hkPyDepth+4)(SI)
	JCC  pghandoff
	MOVQ const_hkStackSP(SI), R12
	MOVL const_hkFnTabFrame(SI)(R9*1), AX
	ADDQ R12, AX
	CMPQ AX, const_hkStackLimit(SI)
	JHI  pghandoff

	// No way back: the frame, as mem.PushFrameNoZero writes it.
	MOVQ AX, const_hkStackSP(SI)
	MOVL R12, (SI)(R12*1)
	MOVL const_hkPyTabSlots(SI)(R9*1), AX
	MOVL AX, 4(SI)(R12*1)
	// AX: the window; the registers moved in.
	LEAQ 8(SI)(R12*1), AX
	XORL BX, BX
	XORPS X1, X1
pgmove:
	CMPL BX, const_hkFnTabMeta(SI)(R9*1)
	JCC  pgmoved
	MOVOU const_hkCellHeader(CX)(BX*1), X0
	MOVOU X0, (AX)(BX*1)
	MOVOU X1, const_hkCellHeader(CX)(BX*1)
	ADDQ $16, BX
	JMP  pgmove
pgmoved:
	MOVL const_hkGenYield(SI)(R8*1), BX
	SHLQ $4, BX
	MOVQ $const_hkPyKNone, (AX)(BX*1)
	MOVQ $0, 8(AX)(BX*1)
	// BX: the call record, past the registers.
	MOVL const_hkFnTabMeta(SI)(R9*1), BX
	ADDQ AX, BX
	MOVL R10, const_hkPyRecPC(BX)
	MOVL const_hkFnTabMeta(SI)(R9*1), R10
	MOVQ (const_hkCellHeader+8)(CX)(R10*1), R10
	MOVL R10, const_hkPyRecFunc(BX)
	MOVL R13, const_hkPyRecGen(BX)
	MOVQ const_hkCurrent(SI), CX
	MOVQ CX, const_hkPyRecCaller(BX)
	MOVQ R11, const_hkPyRecResume(BX)
	MOVQ DX, CX
	SUBQ SI, CX
	MOVL CX, const_hkPyRecConsts(BX)
	// Running, entered at its park's code offset.
	MOVL const_hkGenNative(SI)(R8*1), R11
	ADDQ const_hkPyTabCode(SI)(R9*1), R11
	MOVL $0, const_hkGenNative(SI)(R8*1)
	MOVL $const_hkGenRunning, const_hkGenState(SI)(R8*1)
	MOVL const_hkGenFunc(SI)(R8*1), CX
	SHLQ $32, CX
	ORQ  R12, CX
	MOVQ CX, const_hkCurrent(SI)
	ADDL $1, const_hkPyDepth(SI)
	MOVQ AX, DI
	MOVL const_hkFnTabConsts(SI)(R9*1), DX
	ADDQ SI, DX
	JMP  R11

pghandoff:
	HANDOFF
