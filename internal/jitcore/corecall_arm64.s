#include "textflag.h"

// func callCore(entry uintptr, arena *byte, region unsafe.Pointer, ops uint64) uint64
//
// Enters the kernel at entry as a call site does (docs/76 §4): R1 the arena, R0 and R3 the operand
// region, ops in R9 (a builtin's argument count in bits 32..47, a hand kernel's slots), the return
// address in R17, coreLanding's answer point. Neither function moves RSP or touches LR, so the
// landing returns to callCore's caller.
TEXT ·callCore(SB), NOSPLIT|NOFRAME, $0-40
	MOVD arena+8(FP), R1
	MOVD region+16(FP), R0
	MOVD R0, R3
	MOVD ops+24(FP), R9
	MOVD entry+0(FP), R16
	MOVD $·coreLanding(SB), R17
	JMP  (R16)

// coreLanding: an answer returns to its first instruction, a decline 4 bytes past it; each stores
// its outcome (0, 1) in callCore's result and returns.
TEXT ·coreLanding(SB), NOSPLIT|NOFRAME, $0-0
	JMP  answered
	MOVD $1, R16
	MOVD R16, 40(RSP)
	RET
answered:
	MOVD ZR, 40(RSP)
	RET
