package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
)

// TestNativeTruth branches on, and negates, values whose truth the JUMPIF and NOT templates answer
// without Go: functions, classes, methods, modules, iterators and generators (always true), dicts
// and sets (jitcore's PyTruth, by their sizes), and instances and exceptions of classes without
// __bool__ or __len__ (PyTruth's truth plan). A class that gains __bool__ during the loop, and one
// with __len__, still answer as the interpreter does.
func TestNativeTruth(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import sys

class P:
    pass

class Q(P):
    pass

class L:
    def __init__(self, n):
        self.n = n
    def __len__(self):
        return self.n

def f():
    pass

def gen():
    yield 1

def walk(n):
    p, q, e = P(), Q(), ValueError("x")
    it = iter([1])
    g = gen()
    vals = [f, P, p.__init__, sys, it, g, len, {}, {1: 2}, set(), {3}, frozenset(), frozenset([1]), p, q, e]
    acc = 0
    for i in range(n):
        for v in vals:
            if v:
                acc += 1
            if not v:
                acc += 100
        if i == n // 2:
            Q.__bool__ = lambda self: False
        if q:
            acc += 1000
        if L(i % 3):
            acc += 10000
    return acc

print(walk(3000))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if (strings.Contains(key, "JUMPIF") || strings.Contains(key, "PYNOT")) && !strings.Contains(key, " L") && !strings.Contains(key, " Q") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d JUMPIF and NOT handoffs for %d rounds: %v", left, n, st.OpHandoffs)
	}
}
