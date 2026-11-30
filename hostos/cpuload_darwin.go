package hostos

import (
	"syscall"
	"unsafe"
)

// The processors' tick counts, which macOS gives only through the Mach call host_processor_info
// (what libuv's uv_cpu_info reads), called through trampolines as sysconf is.

//go:cgo_import_dynamic warp_mach_host_self mach_host_self "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_task_self_trap task_self_trap "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_host_processor_info host_processor_info "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic warp_vm_deallocate vm_deallocate "/usr/lib/libSystem.B.dylib"

var (
	warpMachHostSelfAddr      uintptr
	warpTaskSelfTrapAddr      uintptr
	warpHostProcessorInfoAddr uintptr
	warpVMDeallocateAddr      uintptr
)

const (
	processorCPULoadInfo = 2 // PROCESSOR_CPU_LOAD_INFO
	cpuStateMax          = 4 // user, system, idle, nice
)

// cpuTicks is each processor's user, system, idle and nice ticks.
func cpuTicks() ([][cpuStateMax]uint32, error) {
	host, _, _ := syscall_syscall6(warpMachHostSelfAddr, 0, 0, 0, 0, 0, 0)
	var count, infoCount uint32
	// The kernel's buffer, outside the Go heap.
	var info *[cpuStateMax]uint32
	kr, _, _ := syscall_syscall6(warpHostProcessorInfoAddr, host, processorCPULoadInfo,
		uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&infoCount)), 0)
	if kr != 0 {
		return nil, syscall.EINVAL
	}
	ticks := make([][cpuStateMax]uint32, count)
	copy(ticks, unsafe.Slice(info, count))
	task, _, _ := syscall_syscall6(warpTaskSelfTrapAddr, 0, 0, 0, 0, 0, 0)
	syscall_syscall6(warpVMDeallocateAddr, task, uintptr(unsafe.Pointer(info)), uintptr(infoCount)*4, 0, 0, 0)
	return ticks, nil
}
