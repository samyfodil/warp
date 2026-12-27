package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeBoundPyMethods calls bound methods of Python functions held in locals (calls's bump):
// the call template enters the function with the method's self, counted one more, as its first
// parameter, defaults and closures included; a call with the wrong arguments still raises as Go
// raises, and the method's last reference still lets its self die.
func TestNativeBoundPyMethods(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
class Counter:
    def __init__(self):
        self.n = 0
    def bump(self, by=1):
        self.n += by
        return self.n
    def pair(self, a, b):
        return (self.n, a, b)

def outer(k):
    class K:
        def get(self, x):
            return x + k
    return K()

class D:
    def __del__(self):
        print("del D")
    def m(self):
        return 7

def walk(n):
    c = Counter()
    bump, pair, get = c.bump, c.pair, outer(10).get
    acc = 0
    for i in range(n):
        acc += bump() + bump(2)
        t = pair(i, "s")
        acc += t[0] + t[1] + get(i)
    try:
        pair(1)
    except TypeError as e:
        print("TypeError", e)
    f = D().m
    print(f())
    f = None
    print("after")
    return acc, c.n

print(walk(5000))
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
