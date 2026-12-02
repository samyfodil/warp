package hostos

import (
	"testing"
	"time"
)

// TestWinClocks: the performance counter resolves well under a millisecond, which the clock
// interrupt behind Go's monotonic time on Windows does not; the system time is the wall clock; and
// the tick count and the clock increment are the system's.
func TestWinClocks(t *testing.T) {
	var c WinClocks = realProc{}
	_, perSecond := c.PerformanceCounter()
	if perSecond <= 0 {
		t.Fatalf("QueryPerformanceFrequency gave %d", perSecond)
	}
	step := int64(1) << 62
	for range 50 {
		t0, _ := c.PerformanceCounter()
		t1 := t0
		for t1 == t0 {
			t1, _ = c.PerformanceCounter()
		}
		step = min(step, t1-t0)
	}
	if d := time.Duration(step * int64(time.Second) / perSecond); d > 100*time.Microsecond {
		t.Errorf("the performance counter's smallest step is %v, want under 100µs", d)
	}
	if d := time.Duration(c.SystemTime() - time.Now().UnixNano()); d < -time.Second || d > time.Second {
		t.Errorf("SystemTime is %v from time.Now", d)
	}
	if c.TickCount() == 0 {
		t.Error("TickCount gave 0")
	}
	inc, err := c.ClockIncrement()
	if err != nil || inc == 0 || inc > 1_000_000 {
		t.Errorf("ClockIncrement() = %d, %v, want a period under 100ms", inc, err)
	}
}
