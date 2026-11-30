package hostos

import (
	"encoding/binary"
	"time"

	"golang.org/x/sys/unix"
)

// What libuv's src/unix/darwin.c reads, through sysctl.

func (realProc) OSInfo() (OSInfo, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return OSInfo{}, err
	}
	return OSInfo{unix.ByteSliceToString(u.Sysname[:]), unix.ByteSliceToString(u.Version[:]),
		unix.ByteSliceToString(u.Release[:]), unix.ByteSliceToString(u.Machine[:])}, nil
}

// uptime is the time since kern.boottime, in whole seconds as uv_uptime reports it on macOS.
func (realProc) Uptime() (float64, error) {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0, err
	}
	return float64(time.Now().Unix() - tv.Sec), nil
}

func (realProc) TotalMem() uint64 {
	n, _ := unix.SysctlUint64("hw.memsize")
	return n
}

// freeMem is the free page count times the page size (host_statistics' free_count, which
// uv_get_free_memory reports).
func (realProc) FreeMem() uint64 {
	free, err := unix.SysctlUint32("vm.page_free_count")
	if err != nil {
		return 0
	}
	return uint64(free) * uint64(unix.Getpagesize())
}

// cpuInfos: the model and speed come from sysctl. The per-CPU times come from the Mach call
// host_processor_info, which needs cgo; without it they are reported as 0.
func (realProc) CPUs() ([]CPU, error) {
	n, err := unix.SysctlUint32("hw.logicalcpu")
	if err != nil {
		return nil, err
	}
	model, err := unix.Sysctl("machdep.cpu.brand_string")
	if err != nil {
		model = "unknown"
	}
	speed := 0
	if hz, err := unix.SysctlUint64("hw.cpufrequency"); err == nil {
		speed = int(hz / 1000000)
	}
	ticks, err := cpuTicks()
	if err != nil {
		return nil, err
	}
	const msPerTick = 1000 / 100 // sysconf(_SC_CLK_TCK)
	cpus := make([]CPU, n)
	for i := range cpus {
		cpus[i] = CPU{Model: model, Speed: speed}
		if i < len(ticks) {
			t := ticks[i]
			cpus[i].User, cpus[i].Sys = float64(t[0])*msPerTick, float64(t[1])*msPerTick
			cpus[i].Idle, cpus[i].Nice = float64(t[2])*msPerTick, float64(t[3])*msPerTick
		}
	}
	return cpus, nil
}

// loadAvg is vm.loadavg: three fixed-point averages and their scale.
func (realProc) LoadAvg() [3]float64 {
	var avg [3]float64
	b, err := unix.SysctlRaw("vm.loadavg")
	if err != nil || len(b) < 24 {
		return avg
	}
	scale := float64(binary.LittleEndian.Uint64(b[16:24]))
	if scale == 0 {
		return avg
	}
	for i := range avg {
		avg[i] = float64(binary.LittleEndian.Uint32(b[i*4:])) / scale
	}
	return avg
}

// getpriority answers the nice value on macOS.
func (realProc) ProcessPriority(pid int) (int, error) {
	return unix.Getpriority(unix.PRIO_PROCESS, pid)
}
