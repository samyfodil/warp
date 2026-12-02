package runtime

import (
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestWindowsHostClocks: on a Windows host the time module's clocks are CPython's there:
// perf_counter is the performance counter, which steps well under 100µs where Go's monotonic time
// moves only at the clock interrupt, and get_clock_info names each clock and its resolution as
// CPython 3.12.3 on Windows does.
func TestWindowsHostClocks(t *testing.T) {
	const src = `
import time

def step():
    t0 = time.perf_counter_ns()
    t1 = t0
    while t1 == t0:
        t1 = time.perf_counter_ns()
    return t1 - t0

print(min(step() for _ in range(50)) < 100_000)
for name in ("time", "monotonic", "perf_counter", "process_time"):
    i = time.get_clock_info(name)
    print(name, i.implementation, i.monotonic, i.adjustable, 0 < i.resolution < 0.1)
print(time.get_clock_info("perf_counter").resolution < 1e-6)
print(abs(time.time() - time.time_ns() / 1e9) < 1, abs(time.monotonic() - time.monotonic_ns() / 1e9) < 1)
`
	const want = `True
time GetSystemTimeAsFileTime() False True True
monotonic GetTickCount64() True False True
perf_counter QueryPerformanceCounter() True False True
process_time GetProcessTimes() True False True
True
True True
`
	art, err := compiler.Compile(src, "clocks.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	r, err := New(art, Options{Out: &out, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := out.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
