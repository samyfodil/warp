#include "textflag.h"

TEXT jitWriteProtectTrampoline<>(SB), NOSPLIT, $0-0
	JMP	execmem_pthread_jit_write_protect_np(SB)

GLOBL	·jitWriteProtectAddr(SB), RODATA, $8
DATA	·jitWriteProtectAddr(SB)/8, $jitWriteProtectTrampoline<>(SB)

TEXT icacheInvalidateTrampoline<>(SB), NOSPLIT, $0-0
	JMP	execmem_sys_icache_invalidate(SB)

GLOBL	·icacheInvalidateAddr(SB), RODATA, $8
DATA	·icacheInvalidateAddr(SB)/8, $icacheInvalidateTrampoline<>(SB)
