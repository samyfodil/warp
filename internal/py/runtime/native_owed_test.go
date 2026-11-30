package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// An instruction whose write or deaths let go of a last reference runs in machine code, freeing a
// list in jitcore's PyDrop and leaving Go an instance's release at an owed exit, the code going on
// after it: the old value a constant load overwrites,
// a temporary that dies after an item read, and a deleted name's or a comprehension's variable. What
// dies does so before the next instruction, as in the interpreter: each __del__ runs ahead of the log
// line after it.
func TestNativeOwedExit(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
log = []
class D:
    def __init__(self, i):
        self.i = i
    def __del__(self):
        if self.i % 1000 == 0:
            log.append("del %d" % self.i)

def overwrite(n):
    acc = 0
    for i in range(n):
        x = [i, i]
        x = 0
        acc += i
    return acc

def temp(n):
    acc = 0
    for i in range(n):
        acc += [i, 1][1]
    return acc

def deleted(n):
    acc = 0
    for i in range(n):
        x = [i]
        acc += x[0]
        del x
        try:
            acc += 1
        except ValueError as e:
            acc += 2
        acc += len([y for y in (i, [i])])
    return acc

def ordered(n):
    for i in range(n):
        d = D(i)
        d = None
        if i % 1000 == 0:
            log.append("after %d" % i)

print(overwrite(3000), temp(3000), deleted(3000))
ordered(3000)
print(log)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "'del 1000', 'after 1000'") {
		t.Fatalf("the interpreter's order changed: %s", want)
	}
	// Only ordered's instances, whose __del__ is Go's, reach the owed exit: the lists the other
	// loops let go of die in jitcore's PyDrop.
	if st.Owed < n*9/10 || st.Owed > n+n/10 {
		t.Fatalf("owed exits %d for %d iterations of a loop whose writes let go of an instance with __del__ and of loops freeing lists in PyDrop (handoffs %d): %v", st.Owed, n, st.Handoffs, st.OwedExits)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "LOADCONST") || strings.Contains(key, "+zero") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of constant loads and of instructions whose deaths hold a last reference for %d iterations: %v", left, n, st.OpHandoffs)
	}
}
