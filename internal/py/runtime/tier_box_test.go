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

const boxProgram = `import sys
class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        print("del", self.k)

def outer(n):
    x = 1
    def inc():
        nonlocal x
        x = x + 1
        return x
    t = 0
    for i in range(n):
        t = t + inc()
    for i in range(n):
        t = t + x
    return t

def free(n):
    y = 2.5
    def f(m):
        s = 0.0
        for i in range(m):
            s = s + y
        return s
    return f(n)

def unbound(n):
    def f():
        return z
    try:
        f()
    except NameError as e:
        print(e)
    z = 1
    return f() + n

def unboxed(n):
    try:
        for i in range(n):
            t = w
            w = 1
    except UnboundLocalError as e:
        print(e)
    def g():
        return w
    w = 3
    return g()

def counts(n):
    o = object()
    before = sys.getrefcount(o)
    def f(m):
        r = None
        for i in range(m):
            r = o
        return r
    return f(n) is o, sys.getrefcount(o) - before

def finalizer(n):
    v = D(1)
    def f(m):
        nonlocal v
        for i in range(m):
            t = v
        v = D(2)
        for i in range(m):
            t = v
        return t.k
    r = f(n)
    return r

print(outer(100), free(100), unbound(5), unboxed(3), counts(100), finalizer(50))
print(outer(3000), free(3000), counts(3000), finalizer(3000))
`

func bigPoolProgram(consts, iters int) string {
	var b strings.Builder
	b.WriteString("def g(n):\n")
	for i := 0; i < consts; i++ {
		fmt.Fprintf(&b, "    a = %d.25\n", i)
	}
	b.WriteString("    t = 0.0\n    for i in range(n):\n        t = t + 4999.25 + 5000.25\n    return t\n")
	fmt.Fprintf(&b, "print(g(%d))\n", iters)
	return b.String()
}

func runNativeTier(t *testing.T, src string, native bool) (string, Stats) {
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoNative: !native, CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("native=%v: %v\n%s", native, err, out.String())
	}
	return out.String(), r.Stats
}

// TestNativeBoxTemplates: loops of closure reads (OpGetBox in the defining function, OpGetUpval in the
// closure) and of constants from a pool past the scaled offsets stay in machine code, and the output
// is the interpreter's: unbound free and cell variables, reference counts, a __del__ running when a
// cell lets go of its object.
func TestNativeBoxTemplates(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	for name, src := range map[string]string{"box": boxProgram, "pool": bigPoolProgram(4200, 100)} {
		want, _ := runNativeTier(t, src, false)
		for _, threshold := range []uint32{0, 64} {
			restore := SetNativeThresholdForTest(threshold)
			got, _ := runNativeTier(t, src, true)
			restore()
			if got != want {
				t.Errorf("%s threshold %d: native output:\n%s\ninterpreter output:\n%s", name, threshold, got, want)
			}
		}
	}
	loops := func(n int) string {
		return fmt.Sprintf(`def mk(n):
    x = 1
    def f(m):
        t = 0
        for i in range(m):
            t = t + x
        return t
    for i in range(n):
        t = x
        t = x
    return f
f = mk(5)
for _ in range(5):
    f(%d)
print(f(%d))
`, n, n)
	}
	restore := SetNativeThresholdForTest(0)
	few, stFew := runNativeTier(t, loops(10), true)
	many, stMany := runNativeTier(t, loops(3000), true)
	restore()
	if few != "10\n" || many != "3000\n" {
		t.Errorf("loops printed %q and %q", few, many)
	}
	if d := stMany.NativeRuns - stFew.NativeRuns; d > 100 {
		t.Errorf("%d more entries into machine code for 6 loops of 3000 upvalue reads than of 10: the template hands off", d)
	}
	restore = SetNativeThresholdForTest(0)
	_, stFewBig := runNativeTier(t, bigPoolProgram(4200, 10), true)
	_, stManyBig := runNativeTier(t, bigPoolProgram(4200, 3000), true)
	restore()
	if d := stManyBig.Handoffs - stFewBig.Handoffs; d > 100 {
		t.Errorf("%d more handoffs for a loop of 3000 pool constants past the scaled offsets than of 10", d)
	}
}

// jumpDeathsProgram breaks out of loops over iterators that stay alive and that die at the break, and
// ends except clauses whose exception lives on: the JUMPs there let go of temporaries. Its output is
// CPython 3.12's.
const jumpDeathsProgram = `import sys
class It:
    def __init__(self, k):
        self.k = k
        self.i = 0
    def __iter__(self):
        return self
    def __next__(self):
        self.i += 1
        return self.i
    def __del__(self):
        print("del", self.k)

def shared(n):
    lst = list(range(n + 10))
    it = iter(lst)
    c = 0
    for i in range(n):
        for x in it:
            c = c + x
            c = c + 1
            c = c + 1
            c = c + 1
            break
        c = c + 1
        c = c + 1
        c = c + 1
    return c, sys.getrefcount(it), next(it)

def fresh(n):
    c = 0
    for i in range(n):
        for x in It(i):
            c = c + x
            break
        if i < 2:
            print("after", i)
    return c

def kept(n):
    it = It("k")
    c = 0
    for i in range(n):
        for x in it:
            c = c + x
            break
    print("kept", c, sys.getrefcount(it))
    del it
    print("gone")

ex = ValueError("v")
def caught(n):
    c = 0
    for i in range(n):
        try:
            raise ex
        except ValueError:
            c = c + 1
            c = c + 1
            c = c + 1
    return c, sys.getrefcount(ex)

print(shared(100), fresh(3))
kept(100)
print(caught(100))
print(shared(3000))
kept(3000)
print(caught(3000))
`

const jumpDeathsWant = `del 0
after 0
del 1
after 1
del 2
(5550, 2, 100) 3
kept 5050 2
del k
gone
(300, 2)
(4516500, 2, 3000)
kept 4501500 2
del k
gone
(9000, 2)
`

// TestNativeJumpDeaths: a JUMP that lets go of temporaries which stay alive runs in machine code, and
// one whose temporary dies at it hands off so the __del__ runs where CPython's does.
func TestNativeJumpDeaths(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	if got, _ := runNativeTier(t, jumpDeathsProgram, false); got != jumpDeathsWant {
		t.Errorf("interpreter output:\n%s\nwant:\n%s", got, jumpDeathsWant)
	}
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, st := runNativeTier(t, jumpDeathsProgram, true)
		restore()
		if got != jumpDeathsWant {
			t.Errorf("threshold %d: native output:\n%s\nwant:\n%s", threshold, got, jumpDeathsWant)
		}
		jumps := 0
		for k, n := range st.OpHandoffs {
			if k == "op JUMP" || strings.HasPrefix(k, "op JUMP ") {
				jumps += n
			}
		}
		if jumps > 100 {
			t.Errorf("threshold %d: %d JUMP handoffs for 6000 breaks and except clauses whose temporaries stay alive", threshold, jumps)
		}
	}
}

// boxOracleProgram reads cells and free variables that del unbinds, that a closure rebinds while a
// read of them holds the old object, and that a generator yields: its output is CPython 3.12's.
const boxOracleProgram = `import sys, weakref
class D:
    def __init__(self, k): self.k = k
    def __del__(self): print("del", self.k)
def delcell(n):
    v = D("v")
    def g():
        return v
    s = 0
    for i in range(n):
        if g() is not None:
            s = s + 1
    for i in range(n):
        w = v
        w = v
    w = None
    del v
    try:
        g()
    except NameError as e:
        print(e)
    try:
        print(v)
    except NameError as e:
        print(type(e).__name__, e)
    return s
def swap(n):
    a = D("a")
    def g():
        nonlocal a
        r = a
        a = D("b")
        r = a
        return r.k
    out = g()
    r2 = weakref.ref(a)
    print(out, sys.getrefcount(a))
    def h():
        t = a
        for i in range(n):
            t = a
        return t
    return h().k, r2() is a
def gen(n):
    x = D("g")
    def it():
        for i in range(n):
            yield x
    c = 0
    for y in it():
        c = c + (y is x)
    del y
    return c
print(delcell(200)); print(swap(200)); print(gen(200))
print(delcell(3000)); print(swap(3000)); print(gen(3000))
print("end")
`

const boxOracleWant = `del v
cannot access free variable 'v' where it is not associated with a value in enclosing scope
UnboundLocalError cannot access local variable 'v' where it is not associated with a value
200
del a
b 2
del b
('b', True)
del g
200
del v
cannot access free variable 'v' where it is not associated with a value in enclosing scope
UnboundLocalError cannot access local variable 'v' where it is not associated with a value
3000
del a
b 2
del b
('b', True)
del g
3000
end
`

// TestNativeBoxOracle: cell and free variable reads give CPython's output, finalizers included, with
// the native tier off and on.
func TestNativeBoxOracle(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	if got, _ := runNativeTier(t, boxOracleProgram, false); got != boxOracleWant {
		t.Errorf("interpreter output:\n%s\nwant:\n%s", got, boxOracleWant)
	}
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, st := runNativeTier(t, boxOracleProgram, true)
		restore()
		if got != boxOracleWant {
			t.Errorf("threshold %d: native output:\n%s\nwant:\n%s", threshold, got, boxOracleWant)
		}
		for k, n := range st.OpHandoffs {
			if (strings.HasPrefix(k, "op GETBOX") || strings.HasPrefix(k, "op GETUPVAL")) && n > 100 {
				t.Errorf("threshold %d: %d handoffs %s", threshold, n, k)
			}
		}
	}
}
