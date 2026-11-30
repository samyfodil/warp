//go:build arm64

#include "textflag.h"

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
