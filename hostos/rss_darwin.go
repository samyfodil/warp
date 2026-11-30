package hostos

import (
	"encoding/binary"
	"os"
	"unsafe"
)

// ResidentMemory is the process's resident size from libproc's proc_pid_rusage (RUSAGE_INFO_V0's
// ri_resident_size), the figure libuv's task_info reads.
func (realProc) ResidentMemory() (uint64, error) {
	var info [96]byte // struct rusage_info_v0
	r, e := libcCall(warpLibcProcPidRusageAddr, uintptr(os.Getpid()), 0, uintptr(unsafe.Pointer(&info[0])))
	if int32(r) != 0 {
		return 0, e
	}
	return binary.NativeEndian.Uint64(info[64:]), nil // after the uuid and six counters
}

var warpLibcProcPidRusageAddr uintptr

//go:cgo_import_dynamic warp_libc_proc_pid_rusage proc_pid_rusage "/usr/lib/libSystem.B.dylib"
