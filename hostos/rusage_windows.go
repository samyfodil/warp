package hostos

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procK32GetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	procGetProcessIoCounters    = kernel32.NewProc("GetProcessIoCounters")
)

// processMemoryCounters is PROCESS_MEMORY_COUNTERS.
type processMemoryCounters struct {
	cb, pageFaultCount                                 uint32
	peakWorkingSetSize, workingSetSize                 uintptr
	quotaPeakPagedPoolUsage, quotaPagedPoolUsage       uintptr
	quotaPeakNonPagedPoolUsage, quotaNonPagedPoolUsage uintptr
	pagefileUsage, peakPagefileUsage                   uintptr
}

func memoryCounters() (processMemoryCounters, error) {
	m := processMemoryCounters{cb: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	if r, _, err := procK32GetProcessMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); r == 0 {
		return m, err
	}
	return m, nil
}

// Getrusage is what Windows counts of the process, the only who it has (RUSAGE_SELF, 0): its CPU
// times, its peak working set as Maxrss in kilobytes, its page faults as Majflt, and its read and
// write operations as Inblock and Oublock, as libuv's uv_getrusage reads them.
func (realProc) Getrusage(who int) (Rusage, error) {
	if who != 0 {
		return Rusage{}, syscall.EINVAL
	}
	h := windows.CurrentProcess()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return Rusage{}, err
	}
	m, err := memoryCounters()
	if err != nil {
		return Rusage{}, err
	}
	var io struct{ reads, writes, others, readBytes, writeBytes, otherBytes uint64 } // IO_COUNTERS
	if r, _, err := procGetProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&io))); r == 0 {
		return Rusage{}, err
	}
	ticks := func(f windows.Filetime) time.Duration {
		return time.Duration(int64(f.HighDateTime)<<32|int64(f.LowDateTime)) * 100
	}
	return Rusage{
		Utime: ticks(user), Stime: ticks(kernel),
		Maxrss: int64(m.peakWorkingSetSize / 1024), Majflt: int64(m.pageFaultCount),
		Inblock: int64(io.reads), Oublock: int64(io.writes),
	}, nil
}

// ResidentMemory is the process's working set, as libuv's uv_resident_set_memory reads it.
func (realProc) ResidentMemory() (uint64, error) {
	m, err := memoryCounters()
	return uint64(m.workingSetSize), err
}
