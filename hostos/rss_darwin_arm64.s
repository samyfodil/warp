#include "textflag.h"

TEXT warp_libc_proc_pid_rusage_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_proc_pid_rusage(SB)
GLOBL	·warpLibcProcPidRusageAddr(SB), RODATA, $8
DATA	·warpLibcProcPidRusageAddr(SB)/8, $warp_libc_proc_pid_rusage_trampoline<>(SB)
