#include "textflag.h"

TEXT warp_libc_dyld_image_count_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_dyld_image_count(SB)
GLOBL	·warpLibcDyldImageCountAddr(SB), RODATA, $8
DATA	·warpLibcDyldImageCountAddr(SB)/8, $warp_libc_dyld_image_count_trampoline<>(SB)

TEXT warp_libc_dyld_get_image_name_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_libc_dyld_get_image_name(SB)
GLOBL	·warpLibcDyldGetImageNameAddr(SB), RODATA, $8
DATA	·warpLibcDyldGetImageNameAddr(SB)/8, $warp_libc_dyld_get_image_name_trampoline<>(SB)
