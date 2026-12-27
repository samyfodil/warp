package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeListSlices runs list slices of any step and slice stores of the same length in loops:
// their output matches the interpreter's and the loops stay in machine code (jitcore's PyGetSlice
// and PySetSlice).
func TestNativeListSlices(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def walk(n):
    acc = 0
    p = list(range(9))
    for i in range(n):
        k = i % 9
        a = p[k::-1]
        b = p[::2] + p[-2::-3] + p[1:7:2] + p[7:1:-2]
        p[:k + 1] = a
        p[2:4] = (i, i + 1)
        acc += len(a) + len(b) + p[0] + p[3]
    return acc, p

print(walk(5000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "SLICE") {
			left += c
		}
	}
	if left > n/50 {
		t.Fatalf("%d slice handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
