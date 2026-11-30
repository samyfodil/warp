package runtime

import (
	"fmt"
	"testing"
)

// TestNativeCallKw: keyword calls whose keywords name the parameters after the positionals, in
// order, of a function and a bound method, with defaults for the parameters past them, stay in
// machine code: ten times the calls enter the code from Go no more often.
func TestNativeCallKw(t *testing.T) {
	const src = `
def f(a, b, c=3):
    return a + b + c

class C:
    def m(self, x, y=0):
        return x * 2 + y

def loop(n):
    o = C()
    t = 0
    i = 0
    while i < n:
        t += f(i, b=1) + f(i, b=2, c=i) + o.m(i, y=1) + o.m(x=i)
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{1000, 10000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 4000 keyword calls, %d for 40000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeCallKwMatch: keyword calls bind as Go binds them while the template takes some: keywords
// out of order, a positional-only parameter named, one site calling functions (with code) of other
// parameter names, keyword-only and *args functions, a method called bound and from its class at one site, a
// function's code replaced, missing and duplicate arguments (TypeError), a callee that raises, a
// generator, and reference counts.
func TestNativeCallKwMatch(t *testing.T) {
	const src = `
import sys

def f(a, b, c=3):
    return (a, b, c)

def g(a, z, c=4):
    return ("g", a, z, c)

def p(a, /, b):
    return ("p", a, b)

def kwo(a, *, b):
    return ("kwo", a, b)

def star(a, b, *rest):
    return ("star", a, b, rest)

def boom(a, b):
    raise ValueError(b)

def gen(a, b):
    yield a
    yield b

class C:
    def m(self, x, y=0):
        return ("m", x, y)

    def m2(self, x=0, y=0):
        return ("m2", x, y)

def h(a, b):
    return ("h", a, b)

def run(n):
    out = []
    keep = object()
    o = C()
    fns = [f, g, p, kwo, star, f]
    for i in range(1000):
        g(i, i)
    for i in range(n):
        try:
            out.append(f(i, b=keep)[1] is keep)
            out.append(f(i, c=5, b=6))
            out.append(f(a=i, b=7))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        fn = fns[i % len(fns)] if i > n // 2 else f
        try:
            out.append(fn(i, b=8))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        meth = o.m if i % 3 else C.m
        try:
            out.append(meth(o, x=i) if meth is C.m else meth(x=i))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        try:
            out.append(f(i, a=1))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        tgt2 = C if i % 4 == 3 else o
        try:
            out.append(tgt2.m2(x=i))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        tgt = C if i % 2 else o
        try:
            out.append(tgt.m(o, x=i))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        try:
            out.append(f(c=i))
        except TypeError as e:
            out.append(("TypeError", str(e)))
        try:
            out.append(boom(i, b=i))
        except ValueError as e:
            out.append(("ValueError", e.args))
        out.append([x is keep for x in gen(i, b=keep)])
        if i == 2 * n // 3:
            f.__code__ = h.__code__
    out.append(sys.getrefcount(keep))
    return out

r = run(120)
print(len(r))
print(r[:40])
print(r[-60:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
