#include "textflag.h"

// func cpuid(eax, ecx uint32) (a, b, c, d uint32)
TEXT ·cpuid(SB), NOSPLIT, $0-24
	MOVL eax+0(FP), AX
	MOVL ecx+4(FP), CX
	CPUID
	MOVL AX, a+8(FP)
	MOVL BX, b+12(FP)
	MOVL CX, c+16(FP)
	MOVL DX, d+20(FP)
	RET

// func xgetbv(xcr uint32) (lo, hi uint32)
TEXT ·xgetbv(SB), NOSPLIT, $0-16
	MOVL xcr+0(FP), CX
	XGETBV
	MOVL AX, lo+8(FP)
	MOVL DX, hi+12(FP)
	RET
