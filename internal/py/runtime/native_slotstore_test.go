package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeSlotStores stores __slots__ members from machine code (float's Point): the set template
// writes the member's slot in the instance's slot values, counting the new value and letting go of
// the old, the barrier taking an old cell's store; an unset member, a subclass's member and a
// finalizer the old value runs still behave as Go's memberSet.
func TestNativeSlotStores(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
class P:
    __slots__ = ("x", "y", "z")
    def __init__(self, i):
        self.x = i * 0.5
        self.y = i
        self.z = "s"
    def norm(self, k):
        self.x /= k
        self.y = self.y + k
        self.z = None

class Q(P):
    __slots__ = ("w",)

class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        print("del", self.k)

class H:
    __slots__ = ("v",)

def walk(n):
    ps = [P(i) for i in range(100)]
    acc = 0.0
    for i in range(n):
        p = ps[i % len(ps)]
        p.norm(2.0)
        acc += p.x + p.y
        if p.y > 40:
            p.y = i % 7
    q = Q(3)
    q.norm(3.0)
    q.w = q.x
    print(q.x, q.y, q.z, q.w)
    h = H()
    for k in range(3):
        h.v = D(k)
    try:
        H().v
    except AttributeError as e:
        print("AttributeError", e)
    return round(acc, 6)

print(walk(5000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	for k, v := range st.OpHandoffs {
		if strings.HasPrefix(k, "set ") && v > n/10 {
			t.Fatalf("%d handoffs %q for %d rounds", v, k, n)
		}
	}
}
