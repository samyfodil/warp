package runtime

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// runNativeSrc runs src with the native tier on (functions linked once hot) or off, and
// returns its output and the runtime's entries into machine code.
func runNativeSrc(t *testing.T, src string, native bool) (string, int) {
	t.Helper()
	art, err := compiler.Compile(src, "calls.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NoNative: !native})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String(), r.Stats.NativeRuns
}

// TestNativeCallsStay: calls between linked functions stay in machine code (the call and return
// templates): ten times the calls of a function in a local enter the code from Go no more often, and
// print what the interpreter prints.
func TestNativeCallsStay(t *testing.T) {
	const src = `
def add(a, b):
    return a + b

def loop(n):
    f = add
    t = 0
    i = 0
    while i < n:
        t = f(t, i)
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{500, 5000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+5 {
		t.Fatalf("%d entries into machine code for 500 calls, %d for 5000: the calls exit to Go", runs[0], runs[1])
	}
}

// TestNativeCallsMatch: what natively called functions do prints what the interpreter prints: method
// calls with and without self, closures, recursion past the depth the templates take, a callee that
// raises into a caller's handler, a local destination whose old value a call replaces, calls whose
// temporaries die after them, and returns that let go of a callee's last reference (its __del__ runs
// at the return) or of one object in two registers.
func TestNativeCallsMatch(t *testing.T) {
	const src = `
class C:
    def __init__(self, k):
        self.k = k
    def m(self, x):
        return x * self.k
    @staticmethod
    def s(x):
        return x - 1

def meth(n):
    c = C(3)
    t = 0
    i = 0
    while i < n:
        t = t + c.m(i) + C.s(i)
        i += 1
    return t

def outer(k):
    def inner(x):
        return x + k
    t = 0
    i = 0
    while i < 200:
        t = inner(t)
        i += 1
    return t

def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)

def deep(n):
    if n == 0:
        return 0
    return 1 + deep(n - 1)

def boom(x):
    if x == 7:
        raise ValueError(x)
    return [x]

def catch(n):
    got = []
    i = 0
    while i < n:
        try:
            got = boom(i)
        except ValueError as e:
            got = ["caught", e.args[0]]
        i += 1
    return got

def objs(n):
    keep = []
    i = 0
    while i < n:
        o = [i]
        keep = list(keep[-2:]) + [len(boom(i if i != 7 else 0)) + len(o)]
        i += 1
    return keep

log = []

class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        log.append(self.n)

def alias(o, n):
    p = o
    return n

def share(l, n):
    x = l
    return n + n

def dies(n):
    t = 0
    i = 0
    l = [1, 2]
    fa, fs, cd = alias, share, D
    while i < n:
        t = t + fa(cd(i), i) + fs(l, i)
        if len(log) != i + 1:
            print("late", i, log[-3:])
        i += 1
    return t

print(dies(300), len(log), log[-1])
print(meth(3000))
print(outer(5))
print(fib(18))
print(deep(900))
try:
    deep(100000)
except RecursionError:
    print("recursion")
print(catch(8), catch(5))
print(objs(300))
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
}
