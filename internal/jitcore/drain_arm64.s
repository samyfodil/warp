#include "textflag.h"
#include "go_asm.h"

// func drainJobs(arena *byte, st *DrainState) uint64
//
// DrainJobs's loop. The handler's code is entered as callNative enters code (X0 its window, X1 the
// arena, X2 its constant pool) with a BLR, and comes back here at its return or exit; it preserves
// X18/X26-X29/SP only, so the arena and st are reloaded from the arguments after it. NOSPLIT but
// not NOFRAME: the nested call needs the prologue's save of X30 (callNative's reason).
TEXT ·drainJobs(SB), NOSPLIT, $0-24
loop:
	MOVD arena+0(FP), R1
	MOVD st+8(FP), R20
	MOVD ZR, const_hkDrainFinally(R20)
	MOVD const_hkDrainStart(R20), R3
	CBNZ R3, awstart
	// R3: the reaction at the head, R4 its address.
	MOVWU const_hkJobHead(R1), R3
	CBZW R3, empty
	ADD  R3, R1, R4
	MOVWU const_hkReactKind(R4), R5
	CMPW $const_hkReactAsync, R5
	BEQ  await
	CMPW $const_hkReactNormal, R5
	BNE  kinds
	MOVWU const_hkReactCap(R4), R5
	CBNZW R5, skipped
	MOVWU const_hkReactDerived(R4), R6
	CBZW R6, skipped
	// R5: the source's address, R7 its state; R8 the outcome's handler.
	MOVWU const_hkReactSource(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkPromState(R5), R7
	ADD  $const_hkReactFulfill, R4, R8
	CMPW $const_hkPromFulfilled, R7
	BEQ  handler
	CMPW $const_hkPromRejected, R7
	BNE  skipped
	ADD  $const_hkReactReject, R4, R8
handler:
	MOVD (R8), R9
	CMP  $const_hkKindFunction, R9
	BNE  pass
	// R12: the handler's flat id, as handCall finds it.
	MOVWU 8(R8), R10
	ADD  R10, R1, R10
	MOVWU const_hkObjFlags(R10), R12
	LSRW $const_hkFuncIDShift, R12, R12
	CBZW R12, fcell
	SUBW $1, R12, R12
fnid:
	// R14: its native table entry, R15 the entry's flags.
	MOVWU const_hkFnTab+4(R1), R13
	CMP  R13, R12
	BHS  skipped
	MOVWU const_hkFnTab(R1), R14
	ADD  R1, R14, R14
	ADD  R12<<const_hkFnTabShift, R14, R14
	MOVD (R14), R13
	CBZ  R13, skipped
	MOVWU const_hkFnTabFlags(R14), R15
	MOVD $const_hkDrainArgsBad, R13
	TST  R13, R15
	BNE  skipped
	MOVBU const_hkFnTabFlags+1(R14), R13
	MOVBU const_hkRealm(R1), R16
	CMP  R16, R13
	BNE  skipped
	// R11: the stack pointer, R13 past the frame.
	MOVD const_hkStackSP(R1), R11
	MOVWU const_hkFnTabFrame(R14), R13
	ADD  R11, R13, R13
	MOVD const_hkStackLimit(R1), R17
	CMP  R17, R13
	BHI  skipped
	// Taken: off the queue, the continuation data the reaction's.
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, popped
	MOVW ZR, const_hkJobTail(R1)
popped:
	MOVD R3, const_hkDrainReact(R20)
	LDP  const_hkReactCtx(R4), (R21, R22)
	STP  (R21, R22), const_hkContinuation(R1)
	MOVD R16, const_hkDrainRealm(R20)
	// The frame, as mem.PushFrame writes it; R23 its ref, R11 its window.
	MOVD R13, const_hkStackSP(R1)
	MOVD R11, R23
	ADD  R11, R1, R11
	MOVW R23, (R11)
	MOVWU const_hkFnTabFrame(R14), R13
	SUB  $const_hkFrameHeader, R13, R13
	LSR  $4, R13, R13
	MOVW R13, 4(R11)
	ADD  $const_hkFrameHeader, R11, R11
	// The source's result the first parameter (onFinally's: undefined), undefined the others.
	MOVD const_hkDrainFinally(R20), R9
	CBNZ R9, noarg
	CBZ  R5, noarg
	LDP  const_hkPromResult(R5), (R21, R22)
	B    arg
noarg:
	MOVD $const_hkKindUndef, R21
	MOVD ZR, R22
arg:
	MOVWU const_hkFnTabParams(R14), R13
	MOVD R11, R7
	CBZ  R13, zero
	STP.P (R21, R22), 16(R7)
	SUB  $1, R13, R13
	MOVD $const_hkKindUndef, R9
undef:
	CBZ  R13, zero
	STP.P (R9, ZR), 16(R7)
	SUB  $1, R13, R13
	B    undef
zero:
	TBNZ $1, R15, meta
	MOVWU const_hkFnTabParams(R14), R13
	LSL  $4, R13, R13
	ADD  R13, R11, R7
	MOVWU const_hkFnTabZero(R14), R9
	SUBS R13, R9, R13
	BLE  meta
zloop:
	STP.P (ZR, ZR), 16(R7)
	SUBS $16, R13, R13
	BNE  zloop
meta:
	// The sentinel record, this (a sloppy callee's the global object), the function.
	MOVWU const_hkFnTabMeta(R14), R13
	ADD  R13, R11, R13
	MOVD $const_hkSentinelRec, R9
	STP  (R9, ZR), (R13)
	MOVD $const_hkKindUndef, R9
	MOVD ZR, R10
	TBNZ $0, R15, this
	MOVD $const_hkKindObject, R9
	MOVD const_hkGlobalVal(R1), R10
this:
	STP  (R9, R10), 16(R13)
	LDP  (R8), (R9, R10)
	STP  (R9, R10), 32(R13)
	ORR  R12<<32, R23, R9
	MOVD R9, const_hkCurrent(R1)
	MOVD R9, const_hkDrainEntry(R20)
	MOVD const_hkHandlerSP(R1), R9
	MOVD R9, const_hkDrainHSP(R20)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R14), R2
	ADD  R1, R2, R2
	MOVD (R14), R9
	CALL (R9)
	MOVD arena+0(FP), R1
	MOVD st+8(FP), R20
	MOVD R0, const_hkDrainCode(R20)
	CBNZ R0, exited
	MOVD const_hkDrainEntry(R20), R9
	MOVD const_hkCurrent(R1), R10
	CMP  R9, R10
	BNE  exited
	// Returned: the result from the window's slot 0, the frame popped, the handler stack's depth back.
	MOVWU R9, R9
	ADD  R9, R1, R10
	LDP  const_hkFrameHeader(R10), (R21, R22)
	MOVWU (R10), R11
	MOVD R11, const_hkStackSP(R1)
	MOVD const_hkDrainHSP(R20), R11
	MOVW R11, const_hkHandlerSP(R1)
	STP  (R21, R22), const_hkDrainResult(R20)
	MOVBU const_hkRealm(R1), R9
	MOVD const_hkDrainRealm(R20), R10
	CMP  R9, R10
	BNE  returned
	MOVD const_hkDrainFinally(R20), R9
	CBNZ R9, finstep
	MOVD const_hkDrainReact(R20), R3
	ADD  R3, R1, R4
	MOVWU const_hkReactDerived(R4), R6
	CBZW R6, loop
	B    settle
finstep:
	// onFinally returned: the rest of its thunk.
	CALL ·drainFinally(SB)
	CBZ  R0, settle
	B    returned
pass:
	// No handler: a fulfillment passes through (the loop's settle resolves with an object), a
	// rejection through drainRejected.
	CMPW $const_hkPromFulfilled, R7
	BNE  rejected
	LDP  const_hkPromResult(R5), (R21, R22)
	CMP  $const_hkKindFunction, R21
	BEQ  skipped
	MOVWU const_hkReactNext(R4), R17
	MOVW R17, const_hkJobHead(R1)
	CBNZW R17, ppopped
	MOVW ZR, const_hkJobTail(R1)
ppopped:
	MOVD R3, const_hkDrainReact(R20)
	LDP  const_hkReactCtx(R4), (R9, R10)
	STP  (R9, R10), const_hkContinuation(R1)
	STP  (R21, R22), const_hkDrainResult(R20)
settle:
	// Fulfill the derived promise R6 with (R21, R22), a value no then is read of, unless settled; an
	// old promise or job-queue tail outside the remembered set goes to Go (mem.Barrier).
	CMP  $const_hkKindObject, R21
	BEQ  adopt
	CMP  $const_hkKindFunction, R21
	BEQ  returned
fulfill:
	ADD  R6, R1, R7
	MOVWU const_hkPromState(R7), R9
	CBNZW R9, loop
	ADD  R6, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, dok
	MOVBU const_hkGCFlags(R7), R9
	TBZ  $const_hkRememberedBit, R9, returned
dok:
	MOVWU const_hkPromHead(R7), R9
	MOVWU const_hkJobTail(R1), R10
	CBZ  R9, write
	CBZ  R10, write
	ADD  R10, R1, R14
	MOVBU const_hkGCFlags(R14), R14
	TBZ  $const_hkOldBit, R14, write
	ADD  R10, R1, R11
	MOVBU const_hkGCFlags(R11), R11
	TBZ  $const_hkRememberedBit, R11, returned
write:
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R7)
	STP  (R21, R22), const_hkPromResult(R7)
	CBZ  R9, loop
	MOVWU const_hkPromTail(R7), R11
	MOVW ZR, const_hkPromHead(R7)
	MOVW ZR, const_hkPromTail(R7)
	CBNZ R10, link
	MOVW R9, const_hkJobHead(R1)
	B    tail
link:
	ADD  R10, R1, R12
	MOVW R9, const_hkReactNext(R12)
tail:
	MOVW R11, const_hkJobTail(R1)
	B    loop
fcell:
	MOVWU const_hkObjInt(R10), R10
	ADD  R10, R1, R10
	MOVBU (R10), R13
	CMP  $const_hkTagFuncCell, R13
	BNE  resolver
	MOVWU const_hkFuncKind(R10), R13
	CMP  $const_hkFuncKindJS, R13
	BNE  skipped
	MOVWU const_hkFuncTarget(R10), R12
	B    fnid
rejected:
	CALL ·drainRejected(SB)
	CBZ  R0, loop
	B    skipped
adopt:
	CALL ·drainAdopt(SB)
	CBZ  R0, loop
	CMP  $2, R0
	BEQ  fulfill
	B    returned
resolver:
	CBZ  R5, skipped
	CALL ·drainResolver(SB)
	CBZ  R0, rdone
	CMP  $3, R0
	BEQ  handler
	CMP  $2, R0
	BNE  skipped
	MOVWU const_hkReactDerived(R4), R6
	STP  (R21, R22), const_hkDrainResult(R20)
	B    settle
rdone:
	MOVD $const_hkKindUndef, R21
	MOVD ZR, R22
	STP  (R21, R22), const_hkDrainResult(R20)
	MOVWU const_hkReactDerived(R4), R6
	B    settle
kinds:
	// A callable job (value.ReactCallback): its function the handler, of no source (R5 0), called
	// with no argument; its result goes nowhere (no derived promise).
	CMPW $const_hkReactCallback, R5
	BNE  more
	ADD  $const_hkReactFulfill, R4, R8
	MOVD ZR, R5
	B    handler
more:
	CALL ·drainMore(SB)
	CBZ  R0, loop
	CMP  $2, R0
	BNE  skipped
	STP  (R21, R22), const_hkDrainResult(R20)
	B    settle
empty:
	MOVD $0, R0
	MOVD R0, ret+16(FP)
	RET
skipped:
	MOVD $const_hkDrainSkipped, R0
	ORR  R3, R0, R0
	MOVD R0, ret+16(FP)
	RET
exited:
	MOVD const_hkDrainReact(R20), R3
	MOVD $const_hkDrainExited, R0
	ORR  R3, R0, R0
	MOVD R0, ret+16(FP)
	RET
returned:
	MOVD const_hkDrainReact(R20), R3
	MOVD $const_hkDrainReturned, R0
	ORR  R3, R0, R0
	MOVD R0, ret+16(FP)
	RET

#include "drain_await_arm64.h"
