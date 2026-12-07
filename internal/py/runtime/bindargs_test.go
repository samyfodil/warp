package runtime

import "testing"

// The defaults still fill what a call leaves unbound, as __defaults__ and __kwdefaults__ hold them
// at the call, and a call with too many or too few arguments reports them.
func TestBindArgsDefaultsSemantics(t *testing.T) {
	const src = `
def f(a, b=1, c=2, *, k=3, j="j"):
    return (a, b, c, k, j)

print(f(0))
print(f(0, 9))
print(f(0, 9, 8, k=7))
print(f(0, j="z"))
f.__defaults__ = (10, 20)
f.__kwdefaults__ = {"k": 30, "j": "jj"}
print(f(0), f(0, 1))
f.__defaults__ = (5,)
print(f(0, 1))
for args, kw in [((), {}), ((0, 1, 2, 3), {}), ((0,), {"k": 1, "x": 2})]:
    try:
        f(*args, **kw)
    except TypeError as e:
        print(e)
f.__kwdefaults__ = None
try:
    f(0, 1, 2)
except TypeError as e:
    print(e)

def g(a, b, c=3):
    return a + b + c
try:
    g(1)
except TypeError as e:
    print(e)
try:
    g(1, 2, 3, 4)
except TypeError as e:
    print(e)
`
	const want = `(0, 1, 2, 3, 'j')
(0, 9, 2, 3, 'j')
(0, 9, 8, 7, 'j')
(0, 1, 2, 3, 'z')
(0, 10, 20, 30, 'jj') (0, 1, 20, 30, 'jj')
(0, 1, 5, 30, 'jj')
f() missing 2 required positional arguments: 'a' and 'b'
f() takes from 2 to 3 positional arguments but 4 were given
f() got an unexpected keyword argument 'x'
f() missing 2 required keyword-only arguments: 'k' and 'j'
g() missing 1 required positional argument: 'b'
g() takes from 2 to 3 positional arguments but 4 were given
`
	for _, native := range []bool{false, true} {
		if got, _ := runNativeSrc(t, src, native); got != want {
			t.Errorf("native=%v:\n%s\nwant:\n%s", native, got, want)
		}
	}
}

// TestKwOnlyDefaultsLinear: filling a call's keyword-only defaults costs time linear in their number,
// whether they are the code's constants or the function's own __kwdefaults__. A call of a function
// with twenty times the defaults costs well under twenty times twenty. Each measurement runs for
// at least 50ms: with no host, perf_counter is the engine's monotonic clock, which on Windows moves
// only at the clock interrupt. The two sizes are timed in turn, so a stretch of a busy machine
// slows both rather than one.
func TestKwOnlyDefaultsLinear(t *testing.T) {
	const src = `
import time

def make(n, const):
    names = ", ".join(f"k{i}={0 if const else 'd'}" for i in range(n))
    ns = {"d": object()}
    exec(f"def f(*, {names}):\n    return k0", ns)
    return ns["f"]

def run(f, reps):
    t = time.perf_counter()
    for _ in range(reps):
        f()
    return time.perf_counter() - t

def reps_for(f):
    reps = 1
    while run(f, reps) < 0.05:
        reps *= 2
    return reps

for const in (True, False):
    big, small = make(2000, const), make(100, const)
    nb, ns = reps_for(big), reps_for(small)
    tb = ts = float("inf")
    for _ in range(5):
        tb = min(tb, run(big, nb) / nb)
        ts = min(ts, run(small, ns) / ns)
    ratio = tb / ts
    print(const, ratio < 80 or ratio)
`
	const want = "True True\nFalse True\n"
	for _, native := range []bool{false, true} {
		if got, _ := runNativeSrc(t, src, native); got != want {
			t.Errorf("native=%v:\n%s\nwant:\n%s", native, got, want)
		}
	}
}
