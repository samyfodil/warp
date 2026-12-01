package runtime

import (
	"fmt"
	"testing"
)

// TestNativeCallDoneUndo: a call whose destination's old value has its last reference there (x =
// g(x), the old list held by x alone once g's frame lets go of it) leaves the call's end to Go after
// the template counted the callee one fewer, so the callee gets its reference back first: each such
// call ends in Go, and the callee's count and the output are the interpreter's.
func TestNativeCallDoneUndo(t *testing.T) {
	const n = 400
	src := fmt.Sprintf(`
import sys

def g(d):
    return [d[0] + 1]

def run(n):
    before = sys.getrefcount(g)
    x = [0]
    i = 0
    while i < n:
        x = g(x)
        i += 1
    return x, sys.getrefcount(g) - before

print(run(%d))
`, n)
	want, _, _ := runKernelProgram(t, src, false)
	got, _, st := runKernelProgram(t, src, true)
	if got != want {
		t.Fatalf("native output %q, want %q", got, want)
	}
	if st.CallsDone < n/2 {
		t.Fatalf("%d calls ended in Go, want about %d: the old value's death did not reach Go", st.CallsDone, n)
	}
}

// TestNativeReturnAfterHostCall: a function the call templates entered, with few enough registers
// that its return lets go of them in straight code, returns to its caller's code after a host call of
// its own (isinstance, len), which leaves the machine registers Go's.
func TestNativeReturnAfterHostCall(t *testing.T) {
	src := `
def h(x):
    if not isinstance(x, int):
        return False
    return len(str(x)) > 1

def run(n):
    c = 0
    i = 0
    while i < n:
        if h(i):
            c += 1
        if h(None):
            c += 1000
        i += 1
    return c

print(run(400))
`
	want, _, _ := runKernelProgram(t, src, false)
	got, _, _ := runKernelProgram(t, src, true)
	if got != want {
		t.Fatalf("native output %q, want %q", got, want)
	}
}
