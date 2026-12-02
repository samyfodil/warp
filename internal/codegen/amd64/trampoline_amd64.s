//go:build amd64

#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// HOSTBACK is where code continues past a host call Go stepped (HostHook.Back): RSI the arena, RDI
// the window, RDX the constant pool and RAX the code at the resume point, as h (RCX) holds them.
#define HOSTBACK \
	MOVQ HostHook_Arena(CX), SI; \
	MOVQ HostHook_Window(CX), DI; \
	MOVQ HostHook_Consts(CX), DX; \
	MOVQ HostHook_Resume(CX), AX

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

// func callNativeHooked(code *byte, regwin *uint64, membase *byte, consts *uint64, h *HostHook) uint64
//
// callNative, and at an exit with the host call mark set, a call of h's Handler
// (runHostHook), the mark cleared, instead of a return: with Back set the code continues past the call
// (HOSTBACK), the interrupt word checked again; without, the exit is returned. Each entry notes the
// running goroutine for RequestInterrupt (NoteGoroutine), a resume too: a host call that let go of
// the GIL may have run another goroutine's code. 16(SP) keeps the
// exit across the call, which a nested entry's exits overwrite h's Code with. The code exits with
// the arena's base in SI, where it moved if a call the code made in place (jitcore's handGoCall)
// grew it.
TEXT ·callNativeHooked(SB), $24-48
	NO_LOCAL_POINTERS
	MOVQ BX, 8(SP)
	MOVQ code+0(FP), AX
	MOVQ regwin+8(FP), DI
	MOVQ membase+16(FP), SI
	MOVQ consts+24(FP), DX
enter:
	MOVQ (TLS), R14
	LEAQ const_gStackguard0(R14), R10
	CMPQ R10, const_hdrGPreempt(SI)
	JEQ noted
	XCHGQ R10, const_hdrGPreempt(SI)
noted:
	CMPL const_hdrInterrupt(SI), $0
	JNE hintr
	CALL AX
	MOVQ SI, membase+16(FP)
	CMPB const_hdrHostCall(SI), $1
	JNE hdone
	MOVB $0, const_hdrHostCall(SI)
	MOVQ AX, 16(SP)
	MOVQ h+32(FP), CX
	MOVQ AX, HostHook_Code(CX)
	MOVQ CX, 0(SP)
	CALL ·runHostHook(SB)
	MOVQ h+32(FP), CX
	CMPQ HostHook_Back(CX), $0
	JEQ hback
	HOSTBACK
	MOVQ SI, membase+16(FP)
	JMP enter
hback:
	MOVQ 16(SP), AX
hdone:
	MOVQ AX, ret+40(FP)
	MOVQ 8(SP), BX
	RET
hintr:
	MOVQ $INTERRUPT_EXIT, ret+40(FP)
	MOVQ 8(SP), BX
	RET

// func callIn(membase *byte, h *HostHook) uint64
//
// The call entry's registers (TemplateBuf.CallEntry) for a Go caller, from h's In fields: RAX the
// frame, RCX the operands (the argument count), RDI+R8 the operand region, R9 the callee's table
// entry, X2 this; the record's word1 (0) and the flat id in HdrScratch3 and HdrScratch0, and
// HdrCurrent the Go caller's sentinel. The running goroutine is noted for RequestInterrupt
// (NoteGoroutine), at the entry and at each resume. Its exits are callNativeHooked's.
TEXT ·callIn(SB), $24-24
	NO_LOCAL_POINTERS
	MOVQ BX, 8(SP)
	MOVQ membase+0(FP), SI
	MOVQ h+8(FP), BX
	MOVQ (TLS), R14
	LEAQ const_gStackguard0(R14), R10
	CMPQ R10, const_hdrGPreempt(SI)
	JEQ inoted
	XCHGQ R10, const_hdrGPreempt(SI)
inoted:
	MOVQ HostHook_InID(BX), DX
	MOVQ DX, const_hdrScratch0(SI)
	MOVQ $0, const_hdrScratch3(SI)
	MOVQ $0xFFFFFFFF00000000, R10
	MOVQ R10, const_hdrCurrent(SI)
	MOVL const_hdrFnTable(SI), R9
	ADDQ SI, R9
	SHLQ $const_fnTabEntryShift, DX
	ADDQ DX, R9
	MOVQ const_fnTabCallOff(R9), R12
	MOVQ HostHook_InOps(BX), DI
	ADDQ SI, DI
	XORQ R8, R8
	MOVQ HostHook_InFrame(BX), AX
	MOVQ HostHook_InArgc(BX), CX
	SHLQ $32, CX
	MOVOU HostHook_InThis(BX), X2
	CALL R12
echeck:
	MOVQ SI, membase+0(FP)
	CMPB const_hdrHostCall(SI), $1
	JNE edone
	MOVB $0, const_hdrHostCall(SI)
	MOVQ AX, 16(SP)
	MOVQ h+8(FP), CX
	MOVQ AX, HostHook_Code(CX)
	MOVQ CX, 0(SP)
	CALL ·runHostHook(SB)
	MOVQ h+8(FP), CX
	CMPQ HostHook_Back(CX), $0
	JEQ eback
	HOSTBACK
	MOVQ SI, membase+0(FP)
	MOVQ (TLS), R14
	LEAQ const_gStackguard0(R14), R10
	CMPQ R10, const_hdrGPreempt(SI)
	JEQ enoted
	XCHGQ R10, const_hdrGPreempt(SI)
enoted:
	CMPL const_hdrInterrupt(SI), $0
	JNE eintr
	CALL AX
	JMP echeck
eback:
	MOVQ 16(SP), AX
edone:
	MOVQ AX, ret+16(FP)
	MOVQ 8(SP), BX
	RET
eintr:
	MOVQ $INTERRUPT_EXIT, ret+16(FP)
	MOVQ 8(SP), BX
	RET
