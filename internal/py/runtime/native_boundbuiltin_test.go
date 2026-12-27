package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeBoundBuiltins calls bound builtin methods held in locals (fannkuch's perm1.insert):
// the call template runs the builtin's kernel on the method's self, as the first argument or the
// receiver as its entry takes it, so the loop stays in machine code; what a kernel declines still
// raises as Go raises.
func TestNativeBoundBuiltins(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def walk(n):
    l = [0, 1, 2]
    d = {"a": 1}
    s = set()
    push, pop, ins = l.append, l.pop, l.insert
    get, add, join = d.get, s.add, ", ".join
    acc = 0
    for i in range(n):
        push(i)
        ins(1, pop(0))
        acc += pop() + get("a", 0) + get("b", 2)
        add(i % 7)
        acc += len(join(("x", "y")))
    return acc, l, sorted(s)

print(walk(5000))
pop = [].pop
try:
    pop()
except IndexError as e:
    print("IndexError", e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if left := st.CallHandoffs[CallMethod]; left > n/50 {
		t.Fatalf("%d bound method calls handed off for %d rounds: %v", left, n, st.CallHandoffs)
	}
}
