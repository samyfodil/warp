#include "textflag.h"

TEXT warp_mach_host_self_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_mach_host_self(SB)
GLOBL	·warpMachHostSelfAddr(SB), RODATA, $8
DATA	·warpMachHostSelfAddr(SB)/8, $warp_mach_host_self_trampoline<>(SB)

TEXT warp_task_self_trap_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_task_self_trap(SB)
GLOBL	·warpTaskSelfTrapAddr(SB), RODATA, $8
DATA	·warpTaskSelfTrapAddr(SB)/8, $warp_task_self_trap_trampoline<>(SB)

TEXT warp_host_processor_info_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_host_processor_info(SB)
GLOBL	·warpHostProcessorInfoAddr(SB), RODATA, $8
DATA	·warpHostProcessorInfoAddr(SB)/8, $warp_host_processor_info_trampoline<>(SB)

TEXT warp_vm_deallocate_trampoline<>(SB),NOSPLIT,$0-0
	JMP	warp_vm_deallocate(SB)
GLOBL	·warpVMDeallocateAddr(SB), RODATA, $8
DATA	·warpVMDeallocateAddr(SB)/8, $warp_vm_deallocate_trampoline<>(SB)
