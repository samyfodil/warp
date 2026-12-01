package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeGoEntry: Go's calls of Python functions (a key, map's function) enter their machine code
// through the Go entry, and what happens inside the callee is the interpreter's: a return, a raise, a
// host call that leaves the rest to Go, a call back into Go that calls Python again, recursion through
// Go to the recursion limit, and the callees the entry declines (a generator, other globals).
func TestNativeGoEntry(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const src = `
import types

def key(x):
    return -x

def raises(x):
    if x == 7:
        raise ValueError("seven %d" % x)
    return x

def nested(x):
    return sorted([x, x + 1, x - 1], key=key)[0]

def deep(n):
    if n == 0:
        return 0
    return deep(n - 1) + 1

def viago(n):
    if n == 0:
        return 0
    return sum(map(viago, [n - 1])) + 1

def gen(x):
    yield x

def dflt(a, b=10):
    return a + b

def bad(x):
    return x.nope

def host(x):
    return len(str(x)) + isinstance(x, int)

g2 = types.FunctionType(key.__code__, {"__builtins__": __builtins__})

print(sorted(range(20), key=key)[:3])
try:
    sorted(range(20), key=raises)
except ValueError as e:
    print("caught", e)
print(list(map(nested, range(5))))
print(list(map(deep, [10, 100])))
try:
    print(viago(5000))
except RecursionError:
    print("recursion")
print(viago(50))
print([next(x) for x in map(gen, range(3))])
print(list(map(dflt, range(4))))
print(sorted(range(5), key=g2))
for i in range(3):
    try:
        list(map(bad, [1]))
    except AttributeError as e:
        print("attr", e)
print(sum(map(host, range(200))))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "caught seven 7") || !strings.Contains(want, "recursion") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	if st.GoEntered < 200 {
		t.Fatalf("%d calls from Go through the Go entry, want at least 200", st.GoEntered)
	}
}
