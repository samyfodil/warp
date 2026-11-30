//go:build linux || darwin

#include "textflag.h"

// func call(fn *byte) uint64
TEXT ·call(SB), NOSPLIT, $0-16
	MOVQ	fn+0(FP), CX
	CALL	CX
	MOVQ	AX, ret+8(FP)
	RET
