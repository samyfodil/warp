package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeIterKernel steps the iterators FORITER's own path leaves in jitcore's PyIterNext: a
// dict's keys, values and items with deleted entries among them, enumerate over a list subclass's
// instance and over a dict, the end of an iterator owning an instance something else holds, and an
// itertools.chain across tuples, lists, dicts and views, empty ones among them, to its end. The loops
// stay in machine code; a dict changed during its iteration still raises.
func TestNativeIterKernel(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 2000
	const src = `
import itertools

class L(list):
    pass

def walk(n):
    d = {"a%d" % i: i for i in range(20)}
    for k in ("a3", "a7", "a11"):
        del d[k]
    keep = L(range(20))
    acc = 0
    for i in range(n):
        for k in d:
            acc += len(k)
        for v in d.values():
            acc += v
        for k, v in d.items():
            acc += v * len(k)
        for j, x in enumerate(keep):
            acc += j * x
        for j, k in enumerate(d):
            acc += j
        for x in keep:
            acc += x
        for x in itertools.chain((i, 1), d.values(), [], {}, d.items(), [i], {i: 0}, d.keys()):
            acc += 1
        acc += any(isinstance(a, str) for a in itertools.chain((i, i), {}.values()))
        acc += any(isinstance(a, str) for a in itertools.chain((i,), {"k": "v"}.values()))
    return acc

print(walk(2000))
d = {1: 1, 2: 2}
try:
    for k in d:
        d[k + 10] = 0
except RuntimeError as e:
    print("RuntimeError", e)
print(list(itertools.chain(d, [1, (2, 3)], d.values(), {}.items(), d.items())))
print(list(enumerate(d.items())), list(enumerate(L("ab"), 5)))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "RuntimeError dictionary changed size during iteration") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	forIters := func(st Stats) int {
		k := 0
		for key, c := range st.OpHandoffs {
			if strings.Contains(key, "FORITER") {
				k += c
			}
		}
		return k
	}
	// The start's imports iterate too, on Windows over map (importlib's _path_join).
	_, start := runNativeTier(t, "import itertools\n", true)
	if left := forIters(st) - forIters(start); left > n/100 {
		t.Fatalf("%d FORITER handoffs for %d rounds of 9 loops: %v", left, n, st.OpHandoffs)
	}
}
