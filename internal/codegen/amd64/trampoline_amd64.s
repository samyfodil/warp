//go:build amd64

#include "textflag.h"
#include "funcdata.h"

// func callNative(code *byte, regwin *uint64, membase *byte, consts *uint64) uint64
//
// Args (stack/ABI0): code at FP+0, regwin at FP+8, membase at FP+16, consts at
// FP+24; result at FP+32. Load the context into the System V argument
// registers the generated code reads through — regwin→DI, membase→SI, consts→DX —
// and the entry into AX, CALL it, and stash the bits it returns in AX.
//
// BX IS SAVED HERE, NOT IN THE GENERATED BODY. RBX is callee-saved under the contract this
// trampoline owes Go, and the body used to discharge that itself with a prologue push and an
// epilogue pop — which confined RBX to LEAF functions, because "a ResumeOff is entered with two
// different RSP states" (regalloc.go) and a body-level push makes RSP depend on how the block was
// reached. Saving it HERE removes that entirely: the body performs no pushes, RSP is identical on
// every path through it, and RBX becomes available to exit-bearing functions — every real loop —
// which is where the GP pool is saturated.
//
// R14/R15 are deliberately NOT taken the same way. Go's amd64 register ABI pins R14 to the current
// goroutine, and the generated body calls back into Go for services, so a body that clobbered R14
// would hand the runtime a bad g at exactly those calls.
//
// The frame is $8 rather than NOFRAME because storing BX needs a local slot; NOSPLIT still holds
// (no stack growth check, no Go calls from here), and NO_LOCAL_POINTERS declares the slot
// pointer-free so the GC does not scan it.
//
// R14 is loaded with g here, since ABI0 code does not promise it: the body's loop check reads
// g.stackguard0 through R14 (docs/55). Then the interrupt word: mem.RequestInterrupt stores it before
// it stores the preemption value into g.stackguard0, and this assembly cannot be preempted, so an
// interrupt either shows here or arrives while the body runs, when no Go code can reset the value.
// Every native entry, a resume included, comes through here. HDR_INTERRUPT and INTERRUPT_EXIT are
// pinned to mem.HdrInterrupt and InterruptExitFlag by TestTrampolineConstants.
#define HDR_INTERRUPT 160
#define INTERRUPT_EXIT 0x20000000
TEXT ·callNative(SB), NOSPLIT, $8-40
	NO_LOCAL_POINTERS
	MOVQ BX, 0(SP)
	MOVQ (TLS), R14
	MOVQ code+0(FP), AX
	MOVQ regwin+8(FP), DI
	MOVQ membase+16(FP), SI
	MOVQ consts+24(FP), DX
	CMPL HDR_INTERRUPT(SI), $0
	JNE intr
	CALL AX
	MOVQ AX, ret+32(FP)
	MOVQ 0(SP), BX
	RET
intr:
	MOVQ $INTERRUPT_EXIT, ret+32(FP)
	MOVQ 0(SP), BX
	RET

TEXT ·getg(SB), NOSPLIT, $0-8
	MOVQ (TLS), AX
	MOVQ AX, ret+0(FP)
	RET
