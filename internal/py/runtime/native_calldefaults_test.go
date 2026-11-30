package runtime

import (
	"fmt"
	"testing"
)

// TestNativeCallDefaults: a call that leaves parameters to constant defaults stays in machine code
// (the call template fills them): ten times the calls enter the code from Go no more often.
func TestNativeCallDefaults(t *testing.T) {
	const src = `
class V:
    def resolve(self, x, scale=2, off=None):
        return x * scale + (0 if off is None else off)

def add(a, b=1, c="c"):
    return a + b + (1 if c == "c" else 2)

def loop(n):
    v = V()
    t = 0
    i = 0
    while i < n:
        t = add(t, i) + v.resolve(i) + add(t)
        t %%= 1000003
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

// TestNativeCallDefaultsMatch: the defaults a natively called function gets are the ones the
// interpreter binds: a method with and without self, __defaults__ assigned (also while the calls
// run), defaults a def evaluates, a mutable default, too few arguments and every argument passed.
func TestNativeCallDefaultsMatch(t *testing.T) {
	const src = `
class C:
    def m(self, x, y=10, z="z"):
        return (x, y, z)
    @staticmethod
    def s(x, y=5):
        return x + y

def f(a, b=1, c=2):
    return a * 100 + b * 10 + c

def g(a, acc=[]):
    acc.append(a)
    return len(acc)

def make(k):
    def h(a, b=k):
        return a + b
    return h

def run(n):
    c = C()
    m = c.m
    out = []
    for i in range(n):
        out.append(f(i))
        out.append(f(i, 3))
        out.append(f(i, 3, 4))
        out.append(c.m(i))
        out.append(m(i, 2))
        out.append(C.s(i))
        out.append(g(i))
        if i == n // 2:
            f.__defaults__ = (7, 8)
        if i == n - 3:
            f.__defaults__ = None
            try:
                f(i)
            except TypeError as e:
                out.append(str(e))
            f.__defaults__ = (1, 2)
    h1, h2 = make(1), make(2)
    for i in range(n):
        out.append(h1(i) + h2(i))
    try:
        f()
    except TypeError as e:
        out.append(str(e))
    return out

r = run(300)
print(len(r), sum(x for x in r if isinstance(x, int)), [x for x in r if isinstance(x, str)][:3], r[:12], r[-6:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
