package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeSlotsBorn makes instances of slotted classes in a loop: the call template's new
// instance is born with its slot values, so the first store into each slot stays in machine code.
// Unset slots still raise, __class__ moves to a class of the same slots, and a subclass adds its own.
func TestNativeSlotsBorn(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
class P:
    __slots__ = ("x", "y", "z")
    def __init__(self, i):
        self.x = i
        self.y = i * 2.5
        self.z = str(i)

class Q(P):
    __slots__ = ("w",)
    def __init__(self, i):
        self.x = -i
        self.w = [i]

class R:
    __slots__ = ("a", "b")
    def __init__(self, a):
        self.a = a

def walk(n):
    acc = 0
    keep = []
    for i in range(n):
        p = P(i)
        q = Q(i)
        r = R(i)
        acc += p.x + int(p.y) + len(p.z) + q.x + q.w[0] + r.a
        if i % 1000 == 0:
            keep.append(p)
    return acc, [k.x for k in keep]

print(walk(5000))
r = R(1)
try:
    r.b
except AttributeError as e:
    print("AttributeError", e)
q = Q(3)
try:
    q.y
except AttributeError as e:
    print("AttributeError", e)
class P2(P):
    __slots__ = ()
p = P(4)
p.__class__ = P2
p.y = 9
print(p.x, p.y, type(p).__name__)
try:
    p.__class__ = Q
except TypeError as e:
    print("TypeError", e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for k, v := range st.OpHandoffs {
		if strings.Contains(k, "datadesc") {
			left += v
		}
	}
	if left > n/50 {
		t.Fatalf("%d slot stores handed off for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
