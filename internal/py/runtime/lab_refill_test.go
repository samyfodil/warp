//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
)

// TestNativeTupleAllocMovesOn: machine code whose allocation buffer runs out moves it on to the refill
// batch's next block itself (jitcore labRefill), so tuples built through the holes freed lists left
// hand off to Go once per batch, not once per hole, and the output is the interpreter's.
func TestNativeTupleAllocMovesOn(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const src = `
def churn(n):
    bigs = [[i] * 80 for i in range(n)]
    keep = bigs[9::10]
    del bigs
    return keep

def make(keep):
    for i in range(len(keep)):
        keep[i] = (i, i)
    return keep[-1]

held = churn(5000)
print(make([None] * 20000), len(held))
`
	want, _ := runNativeTier(t, src, false)
	handoffs := func(batch bool) (int, map[string]int) {
		defer mem.SetLABBatchForTest(batch)()
		got, st := runNativeTier(t, src, true)
		if got != want {
			t.Fatalf("batch=%v: native:\n%s\ninterpreter:\n%s", batch, got, want)
		}
		n := 0
		for key, c := range st.OpHandoffs {
			if strings.HasPrefix(key, "op PYBUILDTUPLE") {
				n += c
			}
		}
		return n, st.OpHandoffs
	}
	on, keys := handoffs(true)
	off, _ := handoffs(false)
	t.Logf("PYBUILDTUPLE handoffs: %d with the batch, %d without", on, off)
	if off < 100 || on*4 > off {
		t.Fatalf("PYBUILDTUPLE handoffs: %d with the batch, %d without; want under a quarter; with the batch: %v", on, off, keys)
	}
}
