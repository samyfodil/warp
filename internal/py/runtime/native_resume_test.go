package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// A handoff at the activation that quickStep finishes, a store to a dict's item by an int key too
// large to be its own hash here (which the templates leave to Go), goes on in
// machine code at the next instruction when that starts an island, instead of returning to exec and
// entering the code again: one entry runs the whole loop. Exits from a try block whose handler stack
// is the one the code was entered with leave exec's stack as it is.
func TestNativeResumeAtActivation(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 4000
	const items = `
def items(d, n):
    acc = 0
    for i in range(n):
        d[B + (i & 3)] = acc
        acc = acc + i
        acc = acc - 1
    return acc

B = 1 << 61
d = {B: 1, B + 1: 2, B + 2: 3, B + 3: 4, 0: 1, 1: 2, 2: 3, 3: 4}
print(items(d, %d))
`
	const guarded = `
def guarded(d, n):
    acc = 0
    for i in range(n):
        d[B + (i & 3)] = i
        acc = acc + 1
        try:
            acc = acc + d[i %% 5]
        except KeyError:
            acc = acc - 1
        acc = acc + 1
    return acc

B = 1 << 61
d = {B: 1, B + 1: 2, B + 2: 3, B + 3: 4, 0: 1, 1: 2, 2: 3, 3: 4}
print(guarded(d, %d))
`
	// The loop's own entries and resumes: those of the program run with no iterations, its startup
	// (which differs between hosts), taken off.
	loop := func(src string) Stats {
		want, _ := runNativeTier(t, fmt.Sprintf(src, n), false)
		got, st := runNativeTier(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
		}
		_, st0 := runNativeTier(t, fmt.Sprintf(src, 0), true)
		st.NativeRuns -= st0.NativeRuns
		st.Resumed -= st0.Resumed
		st.QuickStepped -= st0.QuickStepped
		return st
	}
	st := loop(items)
	if st.Resumed < 9*n/10 || st.NativeRuns > n/20 {
		t.Fatalf("%d handoffs finished in the driver and %d runs of code for %d dict items (handoffs %d: %v)", st.Resumed, st.NativeRuns, n, st.Handoffs, st.OpHandoffs)
	}
	// A dict display dies at a store to its item holding the last reference to its cell: Go goes on
	// after that step, and the other store resumes in code.
	const dying = `
def dying(d, n):
    acc = 0
    for i in range(n):
        d[B + (i & 3)] = i
        acc = acc + i
        {B: i, B + 1: i}[B + (i & 1)] = i
        acc = acc - 1
    return acc

B = 1 << 61
d = {B: 1, B + 1: 2, B + 2: 3, B + 3: 4, 0: 1, 1: 2, 2: 3, 3: 4}
print(dying(d, %d))
`
	st = loop(dying)
	if st.QuickStepped < 9*n/10 || st.QuickStepped > n || st.Resumed < 9*n/10 || st.Resumed > n {
		t.Fatalf("%d handoffs stepped in the driver and went on in Go, %d resumed in code, for %d iterations of 2 items (handoffs %d: %v)", st.QuickStepped, st.Resumed, n, st.Handoffs, st.OpHandoffs)
	}
	// A KeyError, every fifth item, leaves the code twice: at the raise and at the handler's jump; the
	// store resumes in code.
	st = loop(guarded)
	if st.Resumed < n/2 || st.NativeRuns > 2*n/5+n/20 {
		t.Fatalf("%d handoffs finished in the driver and %d runs of code for %d items, %d missing (handoffs %d: %v)", st.Resumed, st.NativeRuns, n, n/5, st.Handoffs, st.OpHandoffs)
	}
	// A str repeated (which the templates leave to Go) in a try block: the handoffs there keep the
	// handler stack the code entered with.
	const calls = `
def guarded(n):
    s = "abc"
    acc = 0
    for i in range(n):
        try:
            acc = acc + len(s * (i % 3))
        except KeyError:
            acc = acc - 1
        acc = acc + 1
    return acc

print(guarded(4000))
`
	want, _ := runNativeTier(t, calls, false)
	got, st := runNativeTier(t, calls, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if st.Handoffs < n/2 || st.HandlerSyncs > n/10 {
		t.Fatalf("%d handler stacks rebuilt for %d handoffs in a try block (%v)", st.HandlerSyncs, st.Handoffs, st.OpHandoffs)
	}
}
