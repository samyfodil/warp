// handGenResume: a generator's step resumed in machine code (docs/89), from ITERNEXT's kernel and
// handGenStep for a generator whose next is %GeneratorPrototype%.next: R13 the generator object,
// R12 the object the step's result goes in (0: none yet), R10 the record word1 of the consumer's call
// (the resume's offset in its code and dst), R11 the resume address, X1 the value the resume
// delivers. A sync generator of the running realm, with code its heap frame holds, parked at a yield (or at its start with the
// code offset known), young or remembered, is entered at its park's code offset as a direct callee
// is: its activation charged to the call stack by a frame that keeps the resume's state
// (jitcore.AsyncCall* with GenCallFlag, GenCallOut), whose ref is its record's word1 next to the
// sentinel naming its generator; running on its own handler stack (a spare when it has none), as
// drain_await swaps it in; the value in the yield's register (a delegating park's, with mode next in
// the register after it). Its exits go to whatever entered the consumer's activation; its yields and
// its return end the resume (handGenEnd). Anything else, and a full stack, hand off.
TEXT ·handGenResume(SB), NOSPLIT|NOFRAME, $0-0
	// R15: the generator's cell, R8 its address; BX the code offset of its park.
	MOVL const_hkObjInt(SI)(R13*1), R15
	TESTL R15, R15
	JEQ  handoff
	CMPB (SI)(R15*1), $const_hkTagGenerator
	JNE  handoff
	LEAQ (SI)(R15*1), R8
	MOVL const_hkGenNative(R8), BX
	TESTL BX, BX
	JEQ  handoff
	MOVL const_hkGenState(R8), AX
	CMPL AX, $const_hkGenSuspended
	JEQ  young
	TESTL AX, AX
	JNE  handoff
young:
	TESTB $const_hkOld, const_hkGCFlags(R8)
	JEQ  fn
	TESTB $const_hkRemembered, const_hkGCFlags(R8)
	JEQ  handoff
fn:
	// R9: the native table entry of the function (DX its flat id), a sync generator of the running
	// realm with code.
	MOVL const_hkGenFunc(R8), DX
	CMPL DX, const_hkFnTab+4(SI)
	JCC  handoff
	MOVQ DX, R9
	SHLQ $const_hkFnTabShift, R9
	MOVL const_hkFnTab(SI), AX
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	TESTL $const_hkFnTabFlagGen, const_hkFnTabFlags(R9)
	JEQ  handoff
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  handoff
	// CX: the heap frame, as large as the code's frame (AX), which with the charge frame fits past the
	// stack pointer (chargeActivation's test).
	MOVL const_hkGenFrame(R8), CX
	MOVL const_hkFnTabFrame(R9), AX
	CMPL 4(SI)(CX*1), AX
	JCS  handoff
	ADDQ const_hkStackSP(SI), AX
	ADDQ $const_hkGenAcct, AX
	CMPQ AX, const_hkStackLimit(SI)
	JHI  handoff
	// Taken: the value in the yield's register (none at the start), and a delegating park's mode
	// next (Number 0) in the register after it.
	CMPL const_hkGenState(R8), $const_hkGenSuspended
	JNE  charge
	MOVL const_hkGenYield(R8), AX
	MOVL AX, DI
	BTRL $const_hkGenYieldStarBit, AX
	SHLQ $4, AX
	ADDQ CX, AX
	MOVOU X1, const_hkCellHeader(SI)(AX*1)
	TESTL DI, DI
	JNS  charge
	MOVQ $0, (const_hkCellHeader+16)(SI)(AX*1)
	MOVQ $0, (const_hkCellHeader+24)(SI)(AX*1)
charge:
	// AX: the charge frame, its slots numbers until written.
	MOVQ const_hkStackSP(SI), AX
	MOVQ $const_hkGenAcctHeader, DI
	ORQ  AX, DI
	MOVQ DI, (SI)(AX*1)
	XORPS X0, X0
	MOVOU X0, 8(SI)(AX*1)
	MOVOU X0, 24(SI)(AX*1)
	MOVOU X0, 40(SI)(AX*1)
	MOVOU X0, 56(SI)(AX*1)
	MOVOU X0, 72(SI)(AX*1)
	MOVOU X0, 88(SI)(AX*1)
	MOVOU X0, 104(SI)(AX*1)
	MOVOU X0, 120(SI)(AX*1)
	MOVOU X0, 136(SI)(AX*1)
	MOVOU X0, 152(SI)(AX*1)
	LEAQ const_hkGenAcct(AX), DI
	MOVQ DI, const_hkStackSP(SI)
	MOVQ R11, const_hkACResume(SI)(AX*1)
	BTSQ $63, R10
	MOVQ R10, const_hkACSite(SI)(AX*1)
	MOVQ const_hkCurrent(SI), DI
	MOVQ DI, const_hkACCaller(SI)(AX*1)
	MOVQ R13, const_hkACReact(SI)(AX*1)
	MOVQ R12, const_hkGCOut(SI)(AX*1)
	// The consumer's handler stack kept, with the realm; the body runs on its own.
	MOVQ const_hkHandlerSP(SI), DI
	MOVQ DI, const_hkACHSP(SI)(AX*1)
	MOVL const_hkHandlerStack(SI), DI
	MOVBLZX const_hkRealm(SI), R10
	SHLQ $32, R10
	ORQ  R10, DI
	BTSQ $63, DI
	MOVQ DI, const_hkACHStack(SI)(AX*1)
	MOVQ AX, R12
	// Running, with its handler stack: the cell's word cleared.
	MOVL $const_hkGenRunning, const_hkGenState(R8)
	MOVL $0, const_hkGenNative(R8)
	MOVL const_hkGenHandlers(R8), DI
	TESTL DI, DI
	JNE  have
	MOVL const_hkSpareHandlers(SI), DI
	TESTL DI, DI
	JEQ  have
	MOVL const_hkCellHeader(SI)(DI*1), AX
	MOVL AX, const_hkSpareHandlers(SI)
have:
	MOVL DI, const_hkHandlerStack(SI)
	XORL AX, AX
	TESTL DI, DI
	JEQ  hcap
	MOVL 4(SI)(DI*1), AX
	SUBL $const_hkCellHeader, AX
	SHRL $const_hkHandlerRecShift, AX
hcap:
	SHLQ $32, AX
	MOVL const_hkGenHandlerSP(R8), DI
	ORQ  DI, AX
	MOVQ AX, const_hkHandlerSP(SI)
	MOVL $0, const_hkGenHandlers(R8)
	// The record a sentinel naming the generator, the charge frame its word1; HdrCurrent the heap
	// frame and the function.
	LEAQ const_hkCellHeader(SI)(CX*1), DI
	MOVL const_hkFnTabMeta(R9), AX
	MOVQ $const_hkSentinelRec, R13
	ORQ  R15, R13
	MOVQ R13, (DI)(AX*1)
	MOVQ R12, 8(DI)(AX*1)
	SHLQ $32, DX
	ORQ  CX, DX
	MOVQ DX, const_hkCurrent(SI)
	MOVQ DX, const_hkACEntry(SI)(R12*1)
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	MOVQ (R9), AX
	ADDQ BX, AX
	JMP  AX
handoff:
	HANDOFF

// handGenEnd: the end of a generator's step handGenResume entered, from its return stub (AX 0, the
// result in the window's slot 0) or a yield's park (AX the park's code, the operand in the scratch
// words), R10 the record's word1, the charge frame (R15 from here). The record goes back to a plain
// sentinel; the body's stack goes back in its generator (a spare when no handler is live) and the
// consumer's is restored; the generator is suspended or completed. The step's value and done go in
// the consumer's result object, which is the out slot's as the charge frame is popped and the consumer
// resumes. A stack Go made (pinned, which only Go parks), a generator a collection made old and
// nothing remembered since, a realm the body left switched and a result object neither young nor
// remembered hand the end to Go through the instruction's handoff (mem.HostCallGen, the charge frame's
// ref in HdrScratch0; genCallOp), the end's code and value in the charge frame.
TEXT ·handGenEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R10, R15
	MOVQ AX, const_hkACCode(SI)(R15*1)
	MOVQ const_hkACEntry(SI)(R15*1), DX
	MOVQ DX, BX
	SHRQ $32, BX
	SHLQ $const_hkFnTabShift, BX
	ADDL const_hkFnTab(SI), BX
	MOVL const_hkFnTabMeta(SI)(BX*1), R9
	MOVL DX, DI
	LEAQ const_hkCellHeader(SI)(DI*1), DI
	MOVQ $0, 8(DI)(R9*1)
	// X1: the operand (the park's scratch words) or the result (the window's slot 0).
	MOVOU const_hkScratch2(SI), X1
	TESTQ AX, AX
	JNE  value
	MOVOU (DI), X1
value:
	MOVOU X1, const_hkACResult(SI)(R15*1)
	// R11: the generator's address.
	MOVL const_hkACReact(SI)(R15*1), R11
	MOVL const_hkObjInt(SI)(R11*1), R11
	ADDQ SI, R11
	MOVL const_hkHandlerStack(SI), BX
	TESTL BX, BX
	JEQ  hpark
	TESTB $const_hkPinned, const_hkGCFlags(SI)(BX*1)
	JNE  togo
	MOVL const_hkHandlerSP(SI), R10
	TESTL R10, R10
	JNE  hpark
	MOVL const_hkSpareHandlers(SI), R10
	MOVL R10, const_hkCellHeader(SI)(BX*1)
	MOVL BX, const_hkSpareHandlers(SI)
	XORL BX, BX
hpark:
	MOVL BX, const_hkGenHandlers(R11)
	MOVL const_hkHandlerSP(SI), BX
	MOVL BX, const_hkGenHandlerSP(R11)
	MOVQ const_hkACHSP(SI)(R15*1), BX
	MOVQ BX, const_hkHandlerSP(SI)
	MOVL const_hkACHStack(SI)(R15*1), BX
	MOVL BX, const_hkHandlerStack(SI)
	MOVL $const_hkGenSuspended, BX
	TESTQ AX, AX
	JNE  state
	MOVL $const_hkGenCompleted, BX
state:
	MOVL BX, const_hkGenState(R11)
	TESTB $const_hkOld, const_hkGCFlags(R11)
	JEQ  realm
	TESTB $const_hkRemembered, const_hkGCFlags(R11)
	JEQ  togo
realm:
	MOVBLZX const_hkRealm(SI), BX
	CMPB BL, const_hkACHStack+4(SI)(R15*1)
	JNE  togo
	// A delegating park's operand, an object (its inner step's result), is the step's result itself.
	TESTQ AX, AX
	JEQ  result
	BTL  $const_hkGenYieldStarBit, const_hkGenYield(R11)
	JCC  result
	MOVQ X1, BX
	CMPQ BX, $const_hkKindObject
	JNE  togo
	MOVHLPS X1, X0
	MOVQ X0, R8
	JMP  pop
result:
	// R8: the result object, which takes a reference while young or remembered.
	MOVL const_hkGCOut(SI)(R15*1), R8
	TESTL R8, R8
	JEQ  togo
	TESTB $const_hkOld, const_hkGCFlags(SI)(R8*1)
	JEQ  out
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R8*1)
	JEQ  togo
out:
	MOVOU X1, const_hkEntValue(SI)(R8*1)
	MOVL $1, BX
	TESTQ AX, AX
	JEQ  done
	XORL BX, BX
done:
	MOVQ $const_hkKindBool, (const_hkEntValue+const_hkPropEntry)(SI)(R8*1)
	MOVQ BX, (const_hkEntValue+const_hkPropEntry+8)(SI)(R8*1)
pop:
	// The charge frame popped, the consumer's activation back, the result object in the out slot.
	MOVQ R15, const_hkStackSP(SI)
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVL AX, DI
	LEAQ const_hkFrameHeader(SI)(DI*1), DI
	SHRQ $32, AX
	SHLQ $const_hkFnTabShift, AX
	ADDL const_hkFnTab(SI), AX
	MOVL const_hkFnTabConsts(SI)(AX*1), DX
	ADDQ SI, DX
	OUTSLOT(BX)
	MOVQ $const_hkKindObject, (BX)
	MOVQ R8, 8(BX)
	JMP  R11
togo:
	// The instruction's handoff, which the driver answers with the resume's end (genCallOp).
	MOVB $const_hkHostCallGen, const_hkHostCall(SI)
	MOVQ R15, const_hkScratch0(SI)
	MOVQ const_hkACResume(SI)(R15*1), R11
	MOVQ const_hkACCaller(SI)(R15*1), AX
	MOVQ AX, const_hkCurrent(SI)
	MOVL AX, DI
	LEAQ const_hkFrameHeader(SI)(DI*1), DI
	HANDOFF

// handGenNextHost: handGenNext from handCall's host arm, the function cell and the operands in
// hkScratch0 and hkScratch1, as hostexit leaves them: a generator whose function has no machine-code
// body (FnTabFlagGen clear, as a direct eval's environment leaves it) is stepped by Go in place
// (handGoCall) instead of handing off, as for any host function.
TEXT ·handGenNextHost(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  gocall
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  gocall
	CMPB (SI)(AX*1), $const_hkTagGenerator
	JNE  gocall
	MOVL const_hkGenFunc(SI)(AX*1), AX
	CMPL AX, const_hkFnTab+4(SI)
	JCC  gocall
	SHLQ $const_hkFnTabShift, AX
	ADDL const_hkFnTab(SI), AX
	CMPQ (SI)(AX*1), $0
	JEQ  gocall
	TESTL $const_hkFnTabFlagGen, const_hkFnTabFlags(SI)(AX*1)
	JEQ  gocall
	JMP  ·handGenNext(SB)
gocall:
	JMP  ·handGoCall(SB)

// handGenNext: %GeneratorPrototype%.next(v) called (HandGenNext, handCall's host arm), this R[b] at
// displacement R8 and v the call's first argument: the generator's step resumed in machine code
// (handGenStep), its result the call's.
TEXT ·handGenNext(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	MOVQ $const_hkKindUndef, AX
	MOVQ AX, X1
	MOVQ CX, AX
	SHRQ $32, AX
	TESTW AX, AX
	JEQ  word
	MOVOU 32(DI)(R8*1), X1
word:
	// R10: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  AX, R10
	JMP  ·handGenStep(SB)
handoff:
	HANDOFF

// handYieldStarResume: R[a] = the next step of a yield*'s inner generator R[b] whose cached next
// R[b+1] is %GeneratorPrototype%.next, its body resumed in machine code (handGenStep) with R[c] when
// the mode R[c+1] is next (Number 0), and R[a+1] = 0, R8 the module's for-of table cell's ref. Any
// other iterator, method or mode hands off.
TEXT ·handYieldStarResume(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R8, BX
	SLOTS
	CMPQ 16(DI)(R9*1), $const_hkKindNumber
	JNE  handoff
	CMPQ 24(DI)(R9*1), $0
	JNE  handoff
	CMPQ 16(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 24(DI)(R8*1), AX
	CMPL AX, const_hkForOfGenNext(SI)(BX*1)
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	MOVOU (DI)(R9*1), X1
	XORPS X0, X0
	MOVOU X0, 16(DI)(R10*1)
	// R10: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  AX, R10
	JMP  ·handGenStep(SB)
handoff:
	HANDOFF

// handGenStep: handGenResume with the step's result a new iterator result object of the running realm
// in R12 (value undefined and done false until the end writes them), bumped from the allocation
// buffer as kbuild's newResult makes it. A realm block not yet published and a buffer that cannot
// refill hand off.
TEXT ·handGenStep(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkRealmProtos(SI), BX
	TESTL BX, BX
	JEQ  handoff
bump:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ const_hkResultIterTotal(R12), AX
	CMPQ AX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ AX, const_hkHeapNext(SI)
	MOVQ $const_hkResultIterHeader, AX
	MOVQ AX, (SI)(R12*1)
	XORPS X0, X0
	MOVOU X0, 8(SI)(R12*1)
	MOVOU X0, 24(SI)(R12*1)
	MOVOU X0, 40(SI)(R12*1)
	MOVOU X0, 56(SI)(R12*1)
	MOVQ $0, 72(SI)(R12*1)
	MOVL $2, const_hkObjCount(SI)(R12*1)
	MOVL const_hkObjectProto(SI), AX
	MOVL AX, const_hkObjProto(SI)(R12*1)
	MOVL const_hkResultIterShape(SI)(BX*1), AX
	MOVL AX, const_hkObjShape(SI)(R12*1)
	MOVL (const_hkResultIterShape+4)(SI)(BX*1), AX
	MOVL AX, const_hkEntName(SI)(R12*1)
	MOVL $const_hkDataAttrs, const_hkEntFlags(SI)(R12*1)
	MOVQ $const_hkKindUndef, const_hkEntValue(SI)(R12*1)
	MOVL (const_hkResultIterShape+8)(SI)(BX*1), AX
	MOVL AX, (const_hkEntName+const_hkPropEntry)(SI)(R12*1)
	MOVL $const_hkDataAttrs, (const_hkEntFlags+const_hkPropEntry)(SI)(R12*1)
	MOVQ $const_hkKindBool, (const_hkEntValue+const_hkPropEntry)(SI)(R12*1)
	JMP  ·handGenResume(SB)
refill:
	REFILL(bump)
handoff:
	HANDOFF
