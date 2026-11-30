package runtime

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestNativeSuperMethod: super().m(args) stays in machine code (OpPySuperMethod's template answers
// from its cache entry, no super object made): ten times the calls enter the code from Go no more
// often.
func TestNativeSuperMethod(t *testing.T) {
	const src = `
class A:
    def f(self, x):
        return x + self.k

class B(A):
    def __init__(self):
        self.k = 3
    def f(self, x):
        return super().f(x) * 2

def loop(n):
    b = B()
    t = 0
    i = 0
    while i < n:
        t = (t + b.f(i)) %% 1000003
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
		t.Fatalf("%d entries into machine code for 1000 super calls, %d for 10000: super().f exits to Go", runs[0], runs[1])
	}
}

// TestNativeSuperMethodMatch: super().name(...) in machine code does what OpPySuper and
// OpPyLoadMethod do: a function, a classmethod, a staticmethod, a property and a plain value found
// through super, receivers of several subclasses, the base's method replaced and deleted while the
// calls run, the class's bases changed, a super rebound in the globals, the error of a missing name,
// super().__init__ chains, and a class whose own method shadows nothing.
func TestNativeSuperMethodMatch(t *testing.T) {
	const src = `
class A:
    tag = "a"
    def f(self, x):
        return ("A.f", x)
    @classmethod
    def c(cls, x):
        return ("A.c", cls.__name__, x)
    @staticmethod
    def s(x):
        return ("A.s", x)
    @property
    def p(self):
        return lambda x: ("A.p", x)
    def __init__(self, v):
        self.v = v

class A2:
    def f(self, x):
        return ("A2.f", x)

class B(A):
    def f(self, x):
        return ("B", super().f(x))
    def g(self, x):
        return (super().c(x), super().s(x), super().p(x))
    def h(self):
        try:
            return super().missing(1)
        except AttributeError as e:
            return str(e)
    def __init__(self, v):
        super().__init__(v * 2)

class C(B):
    def f(self, x):
        return ("C", super().f(x))

class D(B):
    pass

def a_f2(self, x):
    return ("A.f2", x)

def run(n):
    out = []
    objs = [B(1), C(2), D(3)]
    for i in range(n):
        for o in objs:
            out.append(o.f(i))
            if i <= 2 * n // 3:
                out.append(o.g(i))
        if i == n // 3:
            A.f = a_f2
        if i == n // 2:
            del A.f
            try:
                objs[0].f(i)
            except AttributeError as e:
                out.append(str(e))
            A.f = a_f2
        if i == 2 * n // 3:
            B.__bases__ = (A2,)
    out.append(objs[0].h())
    out.append([o.v for o in objs])
    return out

r = run(60)
print(len(r))
print(r[:8])
print(r[-8:])

def shadowed():
    super = lambda: A2()
    class E(A):
        def f(self, x):
            return ("E", super().f(x))
    return E(0).f(5)

print(shadowed())

real = super
def fake():
    return A2()

class F(A):
    def f(self, x):
        return ("F", super().f(x))

out = []
for i in range(30):
    if i == 10:
        super = fake
    if i == 20:
        super = real
    out.append(F(0).f(i))
print(out[8:12], out[18:22])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}

// TestNativeSuperBuiltin: super().name of a builtin method (object.__getattribute__, a dict
// subclass's dict.__setitem__ and dict.__getitem__, object.__init__) is answered from the site's
// cache entry too: only the builtin's call is left to Go, not the super lookup before it.
func TestNativeSuperBuiltin(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	const src = `
class Lazy:
    def __init__(self, w):
        super().__init__()
        self._w = w
    def __getattribute__(self, name):
        return super().__getattribute__(name)

class D(dict):
    def __setitem__(self, k, v):
        super().__setitem__(k, v * 2)
    def __getitem__(self, k):
        return super().__getitem__(k) + 1

def loop(n):
    t = 0
    d = D()
    for i in range(n):
        o = Lazy(i)
        t += o._w
        d["k"] = i
        t += d["k"]
    return t

print(loop(500))
`
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if want := fmt.Sprintln(3*499*500/2 + 500); out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
	for k, n := range r.Stats.OpHandoffs {
		if strings.HasPrefix(k, "super") && n > 10 {
			t.Errorf("%d handoffs of %s: super().name of a builtin method leaves machine code", n, k)
		}
	}
}
