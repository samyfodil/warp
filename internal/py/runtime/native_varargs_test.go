package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeVarArgsCalls calls functions with *args, more arguments than their parameters: the call
// template packs the rest into the tuple in the jitcore (HandPyPackArgs), so the loop's calls stay in
// machine code, a method's and a closure's too. The tuple holds the arguments' references: one that
// dies with the call dies at its return (__del__), in the interpreter's order. Calls of no extra
// argument, of too few, with keywords and from Go (a Go entry's, whose caller still holds the
// arguments) go to Go and still bind as CPython does.
func TestNativeVarArgsCalls(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 5000
	const src = `
def star(*args):
    return len(args)

def pos(a, *rest):
    return a * 10 + sum(rest)

def two(a, b, *rest):
    return a - b + len(rest) * 100 + (rest[-1] if rest else 0)

def make(k):
    def inner(x, *more):
        return x + k + len(more)
    return inner

class K:
    def m(self, *xs):
        return len(xs) + self.base
    base = 7

class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        print("del", self.n)

def drop(a, b, *rest):
    return 0

def keep(*args):
    return args

def walk(n):
    acc = 0
    f = make(3)
    k = K()
    for i in range(n):
        acc += star(i, i, i) + star(i) + pos(i, 1, 2) + two(i, 1, 2, 3, 4)
        acc += f(i, i) + k.m(i, i) + K.m(k, i)
    return acc

def order(n):
    for i in range(n):
        star(i, i)
        if i == n - 1:
            star(D(10), D(20))
            drop(D(30), D(40), D(50), D(60))
            print("returned")

print(walk(5000))
order(3000)
t = keep(1, "a", None)
print(type(t).__name__, t, keep(2) == (2,))
star(D(1), D(2))
print("after")
print(pos(5), two(1, 2), star(), f"{keep():}")
for bad in ["pos()", "two(1)", "star(x=1)", "pos(1, a=2)"]:
    try:
        eval(bad)
    except TypeError as e:
        print("TypeError", e)
print(list(map(star, [1, 2], [3, 4])), sorted([3, 1, 2], key=lambda *a: -a[0]))
`
	want, _ := runNativeTier(t, src, false)
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, st := runNativeTier(t, src, true)
		restore()
		if got != want {
			t.Fatalf("threshold %d: native:\n%s\ninterpreter:\n%s", threshold, got, want)
		}
		if left := st.CallHandoffs[CallNoDirect] + st.CallHandoffs[CallArgs]; left > n/50 {
			t.Fatalf("threshold %d: %d *args calls handed off for %d rounds: %v", threshold, left, n, st.CallHandoffs)
		}
	}
}
