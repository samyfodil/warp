package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeIntOfFloat calls int() on floats (chaos's grid index): the int kernel truncates a float
// as float.__trunc__ does, beyond 2**63 too, and raises for an infinity or a NaN as Go raises.
func TestNativeIntOfFloat(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def walk(n):
    acc = 0
    for i in range(n):
        acc += int(i / 7 * 3.3) - int(-i * 0.25) + int(1e19 + i) % 1000
    for bad in (float("inf"), float("nan")):
        try:
            int(bad)
        except (OverflowError, ValueError) as e:
            print(type(e).__name__, e)
    return acc

print(walk(5000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if left := st.CallHandoffs[CallKernel]; left > n/50 {
		t.Fatalf("%d int() calls handed off for %d rounds: %v", left, n, st.CallHandoffs)
	}
}
