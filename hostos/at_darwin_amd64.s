#include "textflag.h"

TEXT warp_libc_futimens_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_futimens(SB)
GLOBL	·warpLibcFutimensAddr(SB), RODATA, $8
DATA	·warpLibcFutimensAddr(SB)/8, $warp_libc_futimens_trampoline<>(SB)

TEXT warp_libc_lchflags_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_lchflags(SB)
GLOBL	·warpLibcLchflagsAddr(SB), RODATA, $8
DATA	·warpLibcLchflagsAddr(SB)/8, $warp_libc_lchflags_trampoline<>(SB)
