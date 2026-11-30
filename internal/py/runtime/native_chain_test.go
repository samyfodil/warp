package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/py/model"
)

// TestNativeChain: a for loop over an itertools.chain of lists and tuples steps the current one's
// iterator in machine code: ten times the elements, the same iterables, enter the code from Go no
// more often (Go takes only each next iterable).
func TestNativeChain(t *testing.T) {
	if toolChain != model.ToolChain {
		t.Fatalf("model.ToolChain is %d, chain's kind %d", model.ToolChain, toolChain)
	}
	const src = `
import itertools

def loop(n):
    a = list(range(n))
    b = tuple(range(n))
    t = 0
    for _ in range(20):
        for x in itertools.chain(a, b, a):
            t = (t + x) %% 1000003
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{100, 1000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 6000 chained elements, %d for 60000: the loop exits to Go", runs[0], runs[1])
	}
}

// TestNativeChainMatch: a chain stepped in machine code yields what Go's chain yields: lists, tuples,
// empty ones, ranges, strs, generators and dicts among them, a list that grows while it is chained,
// chain.from_iterable, nested chains, a chain left half way and resumed with next, a subclass of
// chain, and the elements' reference counts.
func TestNativeChainMatch(t *testing.T) {
	const src = `
import itertools, sys

class Chain(itertools.chain):
    pass

def gen(n):
    for i in range(n):
        yield i * 10

def run(n):
    out = []
    keep = object()
    for i in range(n):
        grow = [1, 2]
        for x in itertools.chain([], (3, 4), grow, range(2), "ab", gen(2), {"k": 1}, (), [keep]):
            if x == 2 and len(grow) < 4:
                grow.append(len(grow) + 10)
            out.append(x if x is not keep else ("keep", sys.getrefcount(keep)))
        for x in itertools.chain.from_iterable([[i], (i + 1,), [[i]]]):
            out.append(x)
        inner = itertools.chain([5, 6], [7])
        for x in itertools.chain(inner, [8]):
            out.append(x)
        c = itertools.chain([1, 2, 3], [4, 5])
        for x in c:
            if x == 2:
                break
        out.append(next(c))
        for x in c:
            out.append(-x)
        for x in Chain([9], (10,)):
            out.append(x)
    out.append(sys.getrefcount(keep))
    return out

r = run(50)
print(len(r))
print(r[:40])
print(r[-20:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
