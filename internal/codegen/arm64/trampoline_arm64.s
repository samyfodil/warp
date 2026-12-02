//go:build arm64

#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// HOSTBACK is where code continues past a host call Go stepped (HostHook.Back): R1 the arena, R0 the
// window, R2 the constant pool and R9 the code at the resume point, as h (R3) holds them.
#define HOSTBACK \
	MOVD HostHook_Arena(R3), R1; \
	MOVD HostHook_Window(R3), R0; \
	MOVD HostHook_Consts(R3), R2; \
	MOVD HostHook_Resume(R3), R9

// func callNative(code *byte, regwin *uint64, membase *byte, consts *uint64) uint64
//
// Args (Go ABI0): code at FP+0, regwin at FP+8, membase at FP+16, consts at
// FP+24; result at FP+32. Frame $0-40. Load the context into the AAPCS64
// argument registers the generated code reads through — regwin->X0,
// membase->X1, consts->X2 — and the entry into X9, BLR it, and stash the bits
// it returns in X0. The generated body preserves X18/X26-X29/SP and uses no
// stack, so a plain BLR is safe here.
//
// It does NOT preserve X19-X25, and does not need to: Go's arm64 ABI defines
// those as "permanent scratch registers" and states outright that "there are
// no callee-save registers, so a call may overwrite any" -- so no ABIInternal
// caller of this function holds a value in them across the CALL. They are in
// the register-promotion pool (regalloc.go, gpPoolGoScratch). A C caller above
// a cgo boundary is unaffected: crosscall preserves the C ABI's callee-saved
// set before any Go code runs.
//
// NOSPLIT, but deliberately NOT NOFRAME: this is a non-leaf function (it
// performs a nested BLR), so it needs the compiler-inserted prologue/epilogue
// that saves/restores the caller's X30 across that inner call. NOFRAME would
// suppress that save and produce an infinite loop between this function's
// post-call instruction and its own RET (see doc.go).
//
// Before the call, the interrupt word: mem.RequestInterrupt stores it before it stores the preemption
// value into g.stackguard0, which the body's loop check reads through X28 (docs/55), and this assembly
// cannot be preempted, so an interrupt either shows here or arrives while the body runs, when no Go
// code can reset the value. Every native entry, a resume included, comes through here. HDR_INTERRUPT
// and INTERRUPT_EXIT are pinned to mem.HdrInterrupt and InterruptExitFlag by TestTrampolineConstants.
#define HDR_INTERRUPT 160
#define INTERRUPT_EXIT 0x20000000
TEXT ·callNative(SB), NOSPLIT, $0-40
	MOVD code+0(FP), R9
	MOVD regwin+8(FP), R0
	MOVD membase+16(FP), R1
	MOVD consts+24(FP), R2
	MOVWU HDR_INTERRUPT(R1), R10
	CBNZ R10, intr
	CALL (R9)
	MOVD R0, ret+32(FP)
	RET
intr:
	MOVD $INTERRUPT_EXIT, R0
	MOVD R0, ret+32(FP)
	RET

TEXT ·getg(SB), NOSPLIT, $0-8
	MOVD g, R0
	MOVD R0, ret+0(FP)
	RET

// func callNativeHooked(code *byte, regwin *uint64, membase *byte, consts *uint64, h *HostHook) uint64
//
// callNative, and at an exit with the host call mark set, a call of h's Handler
// (runHostHook), the mark cleared, instead of a return: with Back set the code continues past the call
// (HOSTBACK), the interrupt word checked again; without, the exit is returned. Each entry notes the
// running goroutine for RequestInterrupt (NoteGoroutine), a resume too: a host call that let go of
// the GIL may have run another goroutine's code. 16(RSP) keeps the
// exit across the call, which a nested entry's exits overwrite h's Code with. The code exits with
// the arena's base in R1, where it moved if a call the code made in place (jitcore's handGoCall)
// grew it.
TEXT ·callNativeHooked(SB), $16-48
	NO_LOCAL_POINTERS
	MOVD code+0(FP), R9
	MOVD regwin+8(FP), R0
	MOVD membase+16(FP), R1
	MOVD consts+24(FP), R2
enter:
	ADD $const_gStackguard0, g, R10
	MOVD const_hdrGPreempt(R1), R11
	CMP R10, R11
	BEQ noted
	ADD $const_hdrGPreempt, R1, R11
	STLR R10, (R11)
noted:
	MOVWU const_hdrInterrupt(R1), R10
	CBNZ R10, hintr
	CALL (R9)
	MOVD R1, membase+16(FP)
	MOVBU const_hdrHostCall(R1), R10
	CMP $1, R10
	BNE hdone
	MOVB ZR, const_hdrHostCall(R1)
	MOVD R0, 16(RSP)
	MOVD h+32(FP), R3
	MOVD R0, HostHook_Code(R3)
	MOVD R3, 8(RSP)
	CALL ·runHostHook(SB)
	MOVD h+32(FP), R3
	MOVD HostHook_Back(R3), R9
	CBZ R9, hback
	HOSTBACK
	MOVD R1, membase+16(FP)
	JMP enter
hback:
	MOVD 16(RSP), R0
hdone:
	MOVD R0, ret+40(FP)
	RET
hintr:
	MOVD $INTERRUPT_EXIT, R0
	MOVD R0, ret+40(FP)
	RET

// func callIn(membase *byte, h *HostHook) uint64
//
// The call entry's registers (TemplateBuf.CallEntry) for a Go caller, from h's In fields: X8 the
// frame, X9 the operands (the argument count), X3 the operand region, X6 the callee's table entry,
// X12/X13 this, X14 the record's word1 (0), X5 the flat id, and HdrCurrent the Go caller's
// sentinel. The running goroutine is noted for RequestInterrupt (NoteGoroutine), at the entry and at
// each resume. Its exits are callNativeHooked's.
TEXT ·callIn(SB), $16-24
	NO_LOCAL_POINTERS
	MOVD membase+0(FP), R1
	MOVD h+8(FP), R7
	ADD $const_gStackguard0, g, R10
	MOVD const_hdrGPreempt(R1), R11
	CMP R10, R11
	BEQ inoted
	ADD $const_hdrGPreempt, R1, R11
	STLR R10, (R11)
inoted:
	MOVD HostHook_InID(R7), R5
	MOVD $0xFFFFFFFF00000000, R10
	MOVD R10, const_hdrCurrent(R1)
	MOVWU const_hdrFnTable(R1), R6
	ADD R1, R6, R6
	LSL $const_fnTabEntryShift, R5, R10
	ADD R10, R6, R6
	MOVD const_fnTabCallOff(R6), R19
	MOVD HostHook_InOps(R7), R3
	ADD R1, R3, R3
	MOVD HostHook_InFrame(R7), R8
	MOVD HostHook_InArgc(R7), R9
	LSL $32, R9, R9
	MOVD HostHook_InThis(R7), R12
	MOVD (HostHook_InThis+8)(R7), R13
	MOVD ZR, R14
	CALL (R19)
echeck:
	MOVD R1, membase+0(FP)
	MOVBU const_hdrHostCall(R1), R10
	CMP $1, R10
	BNE edone
	MOVB ZR, const_hdrHostCall(R1)
	MOVD R0, 16(RSP)
	MOVD h+8(FP), R3
	MOVD R0, HostHook_Code(R3)
	MOVD R3, 8(RSP)
	CALL ·runHostHook(SB)
	MOVD h+8(FP), R3
	MOVD HostHook_Back(R3), R9
	CBZ R9, eback
	HOSTBACK
	MOVD R1, membase+0(FP)
	ADD $const_gStackguard0, g, R10
	MOVD const_hdrGPreempt(R1), R11
	CMP R10, R11
	BEQ enoted
	ADD $const_hdrGPreempt, R1, R11
	STLR R10, (R11)
enoted:
	MOVWU const_hdrInterrupt(R1), R10
	CBNZ R10, eintr
	CALL (R9)
	JMP echeck
eback:
	MOVD 16(RSP), R0
edone:
	MOVD R0, ret+16(FP)
	RET
eintr:
	MOVD $INTERRUPT_EXIT, R0
	MOVD R0, ret+16(FP)
	RET
