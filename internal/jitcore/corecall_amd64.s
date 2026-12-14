#include "go_asm.h"
#include "textflag.h"

// func callCore(entry uintptr, arena *byte, region unsafe.Pointer, ops uint64) uint64
//
// Enters the kernel at entry as a call site does (docs/76 §4): SI the arena, DI and R8 the operand
// region, ops in CX (a builtin's argument count in bits 32..47, a hand kernel's slots), the return
// address in R11, coreLanding's answer point. Neither function moves SP, so the landing returns to
// callCore's caller.
TEXT ·callCore(SB), NOSPLIT|NOFRAME, $0-40
	MOVQ arena+8(FP), SI
	MOVQ region+16(FP), DI
	XORL R8, R8
	MOVQ ops+24(FP), CX
	MOVQ entry+0(FP), AX
	LEAQ ·coreLanding(SB), R11
	ADDQ $const_hkHandoffLen, R11
	JMP  AX

// coreLanding: a decline jumps to its first HandoffLen bytes, which store 1 in callCore's result
// (40(SP) with neither frame) and return; an answer returns past them, storing 0. The bytes are
// spelled out so the decline stays exactly HandoffLen long.
TEXT ·coreLanding(SB), NOSPLIT|NOFRAME, $0-0
	BYTE $0x48; BYTE $0xc7; BYTE $0x44; BYTE $0x24; BYTE $0x28; BYTE $0x01; BYTE $0x00; BYTE $0x00; BYTE $0x00
	BYTE $0xc3
	BYTE $0x90
	BYTE $0x48; BYTE $0xc7; BYTE $0x44; BYTE $0x24; BYTE $0x28; BYTE $0x00; BYTE $0x00; BYTE $0x00; BYTE $0x00
	BYTE $0xc3
