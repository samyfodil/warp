package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeCtorKernels calls reversed on lists and tuples and itertools.chain on one to four
// iterables in machine code (jitcore's PyReversed and PyChain) and steps what they make: reversed
// tuples in PyIterNext, a list shrunk under its reverse iterator ending it, a chain of tuples, lists,
// dicts and empties. The calls stay in machine code, as do the breaks out of the loops, whose
// iterators die in jitcore's PyDrop; one holding objects with __del__ dies at an owed exit, which
// goes on at the jump's target. The calls the kernels leave to Go (a range, a str, five iterables)
// answer as Go does.
func TestNativeCtorKernels(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import itertools

def walk(n):
    dicts = [{"a": 1}, {"b": 2}, {"c": 3}]
    acc = 0
    for i in range(n):
        for d in reversed(dicts):
            if "b" in d:
                acc += d["b"]
                break
        for x in reversed((i, 1, 2)):
            acc += x
        for x in itertools.chain((i,), [1, 2], {}, dicts[0]):
            acc += 1
        for x in itertools.chain(dicts):
            acc += len(x)
        acc += sum(itertools.chain([i], (1,)))
    return acc

print(walk(3000))
l = [1, 2, 3, 4]
it = reversed(l)
print(next(it), next(it))
del l[:]
print(list(it), list(it), type(it).__name__, type(reversed((1,))).__name__)
print(list(reversed(range(3))), list(reversed("ab")), list(itertools.chain([1], [2], [3], [4], [5])))
c = itertools.chain((1, 2), [3])
print(type(c).__name__, list(c), list(c))
class O:
    dels = 0
    def __del__(self):
        O.dels += 1

def owed(n):
    seen = 0
    for i in range(n):
        for x in reversed([O(), O()]):
            break
        seen += 1
    return seen, O.dels

print(owed(1000))
bad = itertools.chain(1, [2])
try:
    list(bad)
except TypeError as e:
    print("TypeError", e)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "list_reverseiterator") {
		t.Fatalf("the interpreter's output changed: %s", want)
	}
	left := 0
	for key, c := range st.BuiltinHandoffs {
		if name, _, _ := strings.Cut(strings.TrimPrefix(key, "class "), " "); name == "reversed" || name == "chain" {
			left += c
		}
	}
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "FORITER") || strings.HasPrefix(key, "op JUMP ") {
			left += c
		}
	}
	if left > n/50 {
		t.Fatalf("%d reversed, chain and loop handoffs for %d rounds: %v %v", left, n, st.BuiltinHandoffs, st.OpHandoffs)
	}
}
