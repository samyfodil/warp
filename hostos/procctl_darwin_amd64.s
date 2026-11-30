#include "textflag.h"

TEXT warp_libc_sched_yield_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_sched_yield(SB)
GLOBL	·warpLibcSchedYieldAddr(SB), RODATA, $8
DATA	·warpLibcSchedYieldAddr(SB)/8, $warp_libc_sched_yield_trampoline<>(SB)
