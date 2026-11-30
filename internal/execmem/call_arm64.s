//go:build linux || darwin

#include "textflag.h"

// func call(fn *byte) uint64
TEXT ·call(SB), NOSPLIT, $16-16
	MOVD	fn+0(FP), R1
	CALL	(R1)
	MOVD	R0, ret+8(FP)
	RET
