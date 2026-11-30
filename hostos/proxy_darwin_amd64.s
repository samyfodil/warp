#include "textflag.h"

TEXT warp_sc_copyproxies_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_sc_copyproxies(SB)
GLOBL	·warpSCCopyProxiesAddr(SB), RODATA, $8
DATA	·warpSCCopyProxiesAddr(SB)/8, $warp_sc_copyproxies_trampoline<>(SB)

TEXT warp_cf_release_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_release(SB)
GLOBL	·warpCFReleaseAddr(SB), RODATA, $8
DATA	·warpCFReleaseAddr(SB)/8, $warp_cf_release_trampoline<>(SB)

TEXT warp_cf_dictgetvalue_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_dictgetvalue(SB)
GLOBL	·warpCFDictGetValueAddr(SB), RODATA, $8
DATA	·warpCFDictGetValueAddr(SB)/8, $warp_cf_dictgetvalue_trampoline<>(SB)

TEXT warp_cf_numbergetvalue_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_numbergetvalue(SB)
GLOBL	·warpCFNumberGetValueAddr(SB), RODATA, $8
DATA	·warpCFNumberGetValueAddr(SB)/8, $warp_cf_numbergetvalue_trampoline<>(SB)

TEXT warp_cf_stringcreate_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_stringcreate(SB)
GLOBL	·warpCFStringCreateAddr(SB), RODATA, $8
DATA	·warpCFStringCreateAddr(SB)/8, $warp_cf_stringcreate_trampoline<>(SB)

TEXT warp_cf_stringgetcstrptr_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_stringgetcstrptr(SB)
GLOBL	·warpCFStringGetCStrPtrAddr(SB), RODATA, $8
DATA	·warpCFStringGetCStrPtrAddr(SB)/8, $warp_cf_stringgetcstrptr_trampoline<>(SB)

TEXT warp_cf_stringgetlength_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_stringgetlength(SB)
GLOBL	·warpCFStringGetLengthAddr(SB), RODATA, $8
DATA	·warpCFStringGetLengthAddr(SB)/8, $warp_cf_stringgetlength_trampoline<>(SB)

TEXT warp_cf_stringgetcstring_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_stringgetcstring(SB)
GLOBL	·warpCFStringGetCStringAddr(SB), RODATA, $8
DATA	·warpCFStringGetCStringAddr(SB)/8, $warp_cf_stringgetcstring_trampoline<>(SB)

TEXT warp_cf_arraygetcount_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_arraygetcount(SB)
GLOBL	·warpCFArrayGetCountAddr(SB), RODATA, $8
DATA	·warpCFArrayGetCountAddr(SB)/8, $warp_cf_arraygetcount_trampoline<>(SB)

TEXT warp_cf_arraygetvalue_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_cf_arraygetvalue(SB)
GLOBL	·warpCFArrayGetValueAddr(SB), RODATA, $8
DATA	·warpCFArrayGetValueAddr(SB)/8, $warp_cf_arraygetvalue_trampoline<>(SB)
