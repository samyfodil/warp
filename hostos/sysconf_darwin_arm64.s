#include "textflag.h"

TEXT warp_libc_sysconf_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_sysconf(SB)
GLOBL	·warpLibcSysconfAddr(SB), RODATA, $8
DATA	·warpLibcSysconfAddr(SB)/8, $warp_libc_sysconf_trampoline<>(SB)

TEXT warp_libc_confstr_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_confstr(SB)
GLOBL	·warpLibcConfstrAddr(SB), RODATA, $8
DATA	·warpLibcConfstrAddr(SB)/8, $warp_libc_confstr_trampoline<>(SB)

TEXT warp_libc_pathconf_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_pathconf(SB)
GLOBL	·warpLibcPathconfAddr(SB), RODATA, $8
DATA	·warpLibcPathconfAddr(SB)/8, $warp_libc_pathconf_trampoline<>(SB)

TEXT warp_libc_fpathconf_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_fpathconf(SB)
GLOBL	·warpLibcFpathconfAddr(SB), RODATA, $8
DATA	·warpLibcFpathconfAddr(SB)/8, $warp_libc_fpathconf_trampoline<>(SB)

TEXT warp_libc_error_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_error(SB)
GLOBL	·warpLibcErrorAddr(SB), RODATA, $8
DATA	·warpLibcErrorAddr(SB)/8, $warp_libc_error_trampoline<>(SB)
