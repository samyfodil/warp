package hostos

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procQueryPerformanceCounter   = kernel32.NewProc("QueryPerformanceCounter")
	procQueryPerformanceFrequency = kernel32.NewProc("QueryPerformanceFrequency")
	procGetSystemTimeAdjustment   = kernel32.NewProc("GetSystemTimeAdjustment")
)

// perfFrequency is fixed at boot; QueryPerformanceFrequency cannot fail on Windows XP or later.
var perfFrequency = sync.OnceValue(func() int64 {
	var f int64
	procQueryPerformanceFrequency.Call(uintptr(unsafe.Pointer(&f)))
	return f
})

func (realProc) PerformanceCounter() (ticks, perSecond int64) {
	procQueryPerformanceCounter.Call(uintptr(unsafe.Pointer(&ticks)))
	return ticks, perfFrequency()
}

func (realProc) TickCount() uint64 { return uint64(windows.DurationSinceBoot().Milliseconds()) }

func (realProc) SystemTime() int64 {
	var ft windows.Filetime
	windows.GetSystemTimeAsFileTime(&ft)
	return ft.Nanoseconds()
}

func (realProc) ClockIncrement() (uint32, error) {
	var adjustment, increment uint32
	var disabled int32
	if r, _, err := procGetSystemTimeAdjustment.Call(uintptr(unsafe.Pointer(&adjustment)), uintptr(unsafe.Pointer(&increment)), uintptr(unsafe.Pointer(&disabled))); r == 0 {
		return 0, err
	}
	return increment, nil
}

// Monotonic is the process's monotonic clock in nanoseconds from an arbitrary start, for the
// engine's own measurements, which no host answers for. It reads the performance counter: Go's
// monotonic clock on Windows moves in steps of up to milliseconds, which a short collection can fall
// between.
func Monotonic() int64 {
	t, f := realProc{}.PerformanceCounter()
	return t/f*1e9 + t%f*1e9/f
}
