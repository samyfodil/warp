#include "textflag.h"

TEXT warp_libc_getpwnam_r_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getpwnam_r(SB)
GLOBL	·warpLibcGetpwnamRAddr(SB), RODATA, $8
DATA	·warpLibcGetpwnamRAddr(SB)/8, $warp_libc_getpwnam_r_trampoline<>(SB)

TEXT warp_libc_getpwuid_r_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getpwuid_r(SB)
GLOBL	·warpLibcGetpwuidRAddr(SB), RODATA, $8
DATA	·warpLibcGetpwuidRAddr(SB)/8, $warp_libc_getpwuid_r_trampoline<>(SB)

TEXT warp_libc_setpwent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_setpwent(SB)
GLOBL	·warpLibcSetpwentAddr(SB), RODATA, $8
DATA	·warpLibcSetpwentAddr(SB)/8, $warp_libc_setpwent_trampoline<>(SB)

TEXT warp_libc_getpwent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getpwent(SB)
GLOBL	·warpLibcGetpwentAddr(SB), RODATA, $8
DATA	·warpLibcGetpwentAddr(SB)/8, $warp_libc_getpwent_trampoline<>(SB)

TEXT warp_libc_endpwent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_endpwent(SB)
GLOBL	·warpLibcEndpwentAddr(SB), RODATA, $8
DATA	·warpLibcEndpwentAddr(SB)/8, $warp_libc_endpwent_trampoline<>(SB)

TEXT warp_libc_getgrnam_r_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getgrnam_r(SB)
GLOBL	·warpLibcGetgrnamRAddr(SB), RODATA, $8
DATA	·warpLibcGetgrnamRAddr(SB)/8, $warp_libc_getgrnam_r_trampoline<>(SB)

TEXT warp_libc_getgrgid_r_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getgrgid_r(SB)
GLOBL	·warpLibcGetgrgidRAddr(SB), RODATA, $8
DATA	·warpLibcGetgrgidRAddr(SB)/8, $warp_libc_getgrgid_r_trampoline<>(SB)

TEXT warp_libc_setgrent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_setgrent(SB)
GLOBL	·warpLibcSetgrentAddr(SB), RODATA, $8
DATA	·warpLibcSetgrentAddr(SB)/8, $warp_libc_setgrent_trampoline<>(SB)

TEXT warp_libc_getgrent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_getgrent(SB)
GLOBL	·warpLibcGetgrentAddr(SB), RODATA, $8
DATA	·warpLibcGetgrentAddr(SB)/8, $warp_libc_getgrent_trampoline<>(SB)

TEXT warp_libc_endgrent_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_endgrent(SB)
GLOBL	·warpLibcEndgrentAddr(SB), RODATA, $8
DATA	·warpLibcEndgrentAddr(SB)/8, $warp_libc_endgrent_trampoline<>(SB)
