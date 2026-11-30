#include "textflag.h"

// func flushICache(rw, rx *byte, n int)
TEXT ·flushICache(SB), NOSPLIT, $0-24
	MOVD	rw+0(FP), R0
	MOVD	rx+8(FP), R1
	MOVD	n+16(FP), R2
	CBZ	R2, done
	WORD	$0xd53b0023 // mrs x3, ctr_el0
	UBFX	$16, R3, $4, R4
	MOVD	$4, R5
	LSL	R4, R5, R4 // the data cache's line: 4 << DminLine
	AND	$15, R3, R6
	LSL	R6, R5, R6 // the instruction cache's line: 4 << IminLine
	SUB	$1, R4, R7
	BIC	R7, R0, R8
	ADD	R0, R2, R9
dline:
	WORD	$0xd50b7b28 // dc cvau, x8
	ADD	R4, R8, R8
	CMP	R9, R8
	BLO	dline
	DSB	$11 // ish
	SUB	$1, R6, R7
	BIC	R7, R1, R8
	ADD	R1, R2, R9
iline:
	WORD	$0xd50b7528 // ic ivau, x8
	ADD	R6, R8, R8
	CMP	R9, R8
	BLO	iline
	DSB	$11
	ISB	$15
done:
	RET
