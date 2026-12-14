package runtime

import (
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// TestRCDeathTiming: an object dies when its last reference goes, as CPython's reference count frees
// it, and what its death runs (__del__, a weak reference's callback, a generator's close) runs then,
// before the next statement. Each program also runs with the counts oracle at every death point.
func TestRCDeathTiming(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"del", `
class A:
    def __del__(self):
        print("del")
a = A()
del a
print("after")
`, "del\nafter\n"},
		{"rebind", `
class A:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        print("del", self.n)
a = A(1)
a = A(2)
print("after")
`, "del 1\nafter\ndel 2\n"},
		{"weakref callback", `
import weakref
class A:
    pass
o = A()
r = weakref.ref(o, lambda w: print("callback"))
del o
print("after", r())
`, "callback\nafter None\n"},
		{"generator close", `
def g():
    try:
        yield 1
    finally:
        print("finally")
it = g()
next(it)
del it
print("after")
`, "finally\nafter\n"},
		{"temporary argument", `
class A:
    def __del__(self):
        print("del")
def f(x):
    print("in f")
f(A())
print("after")
`, "in f\ndel\nafter\n"},
		{"list pop", `
class A:
    def __del__(self):
        print("del")
l = [A()]
l.pop()
print("after")
`, "del\nafter\n"},
		{"dict clear", `
class A:
    def __del__(self):
        print("del")
d = {1: A()}
d.clear()
print("after")
`, "del\nafter\n"},
		{"resurrection", `
class A:
    def __del__(self):
        global saved
        saved = self
        print("del")
a = A()
del a
print("after", type(saved).__name__)
del saved
print("again")
`, "del\nafter A\nagain\n"},
		{"except clause ends", `
class A:
    def __del__(self):
        print("del")
def f():
    try:
        raise ValueError(A())
    except ValueError:
        print("caught")
    print("after")
f()
x = 1
try:
    1/0
except ZeroDivisionError:
    pass
y = A()
z = y.__class__()
del y, z
print("end")
`, "caught\ndel\nafter\ndel\ndel\nend\n"},
		{"weakref subclass", `
import weakref
class R(weakref.ref):
    def __del__(self):
        print("rdel")
class A:
    pass
o = A()
r = R(o, lambda w: print("callback"))
del r
print("after")
k = R(o, lambda w: print("callback", type(w).__name__))
print(len(weakref.getweakrefs(o)))
del o
print("end")
`, "rdel\nafter\n1\ncallback R\nend\nrdel\n"},
		{"cycle", `
import gc
class A:
    def __del__(self):
        print("del")
a = A()
a.me = a
del a
print("after")
gc.collect()
print("collected")
`, "after\ndel\ncollected\n"},
		// A materialized __dict__ does not hold its instance: the instance dies at its last
		// reference, and a dict held elsewhere keeps the attributes.
		{"dict read", `
class A:
    def __del__(self):
        print("del")
a = A()
a.x = 1
a.__dict__
vars(a)["y"] = 2
del a
print("after")
`, "del\nafter\n"},
		{"dict outlives instance", `
class B:
    def __del__(self):
        print("bdel")
class A:
    def __del__(self):
        print("del", self.x)
a = A()
a.x = 1
a.b = B()
d = a.__dict__
del a
print("after", d["x"])
d["y"] = 2
print(sorted(d))
del d
print("end")
`, "del 1\nafter 1\n['b', 'x', 'y']\nbdel\nend\n"},
		// An exception's __del__ is its class's, however it was made or whatever __class__ became.
		{"exception del", `
class E(Exception):
    def __del__(self):
        print("del", type(self).__name__)
e = E("x")
del e
print("after")
class F(Exception):
    pass
f = F()
f.__class__ = E
del f
print("swapped")
g = E()
g.__class__ = F
del g
print("end")
`, "del E\nafter\ndel E\nswapped\nend\n"},
		{"raised exception del", `
class E(Exception):
    def __del__(self):
        print("del")
try:
    raise E()
except E:
    print("caught")
print("after")
`, "caught\ndel\nafter\n"},
		{"exception made by __new__ del", `
class G(ExceptionGroup):
    def __del__(self):
        print("gdel")
class V(ValueError):
    def __new__(cls, *a):
        return super().__new__(cls, *a)
    def __del__(self):
        print("vdel")
g = G("m", [ValueError()])
del g
v = V(1)
del v
print("end")
`, "gdel\nvdel\nend\n"},
		{"exception dict", `
class E(Exception):
    def __del__(self):
        print("del")
e = E()
e.__dict__["k"] = 1
del e
print("after")
`, "del\nafter\n"},
		{"dict with a non-str key", `
class A:
    def __del__(self):
        print("del")
a = A()
a.x = 1
a.__dict__[1] = "one"
print(a.__dict__)
del a
print("after")
`, "{'x': 1, 1: 'one'}\ndel\nafter\n"},
		{"dict replaced", `
class A:
    def __del__(self):
        print("del")
a = A()
a.x = 1
d = a.__dict__
a.__dict__ = {"y": 2}
print(d, a.__dict__, a.y)
del a
print("after", d)
`, "{'x': 1} {'y': 2} 2\ndel\nafter {'x': 1}\n"},
		{"cycle with its dict outside", `
import gc
class L(list):
    def __del__(self):
        print("del")
a = L()
a.append(a)
a.x = "kept"
d = a.__dict__
del a
print("after")
gc.collect()
print(d)
`, "after\ndel\n{'x': 'kept'}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() { zzRCCheck = nil }()
			zzRCCheck = func(r *Runtime) {
				if bad := r.rcOracle(); len(bad) > 0 {
					t.Errorf("%d disagreements:\n%s", len(bad), strings.Join(bad[:min(len(bad), 8)], "\n"))
				}
			}
			out, err, _ := runThreaded(t, tc.src, Options{}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Fatalf("output %q, want %q (CPython's)", out, tc.want)
			}
		})
	}
}

// TestRCStoreOverRef: storing an int over an attribute that holds an object lets the object go then.
func TestRCStoreOverRef(t *testing.T) {
	src := `
class B:
    def __del__(self):
        print("del")
class A:
    pass
def f(a):
    for i in range(3):
        a.x = B()
        a.x = i
        print("after", i)
f(A())
`
	out, err, _ := runThreaded(t, src, Options{}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if want := "del\nafter 0\ndel\nafter 1\ndel\nafter 2\n"; out != want {
		t.Fatalf("output %q, want %q (CPython's)", out, want)
	}
}

// TestRCCycleCollector: the cycle collector runs CPython's sequence inside gc.collect(): finalizers,
// then what they resurrected stays, a function left in the garbage is cleared (its name and qualname
// empty), and the deaths that clearing causes run then, their finalizers too.
func TestRCCycleCollector(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"func_clear resurrection", `
import gc
import weakref
class LateFin:
    __slots__ = ('ref',)
    def __del__(self):
        global func
        func = self.ref()
class Cyclic(tuple):
    __slots__ = ()
    def __del__(self):
        self[1].ref = weakref.ref(self[0])
        global latefin
        del latefin
latefin = LateFin()
def func():
    pass
cyc = tuple.__new__(Cyclic, (func, latefin))
func.__module__ = cyc
del func, cyc
gc.collect()
print(repr(func.__qualname__), repr(func.__name__), func.__module__)
`, "'' '' None\n"},
		{"suicidal chain", `
import gc
calls = []
class S:
    def __del__(self):
        calls.append(self.n)
        self.left = None
nodes = [S() for _ in range(3)]
for i, s in enumerate(nodes):
    s.n = i
    s.left = nodes[i - 1]
del nodes, s
gc.collect()
print(sorted(calls))
`, "[0, 1, 2]\n"},
		{"resurrected is not collected", `
import gc
zs = []
class Z:
    def __init__(self):
        self.me = self
    def __del__(self):
        zs.append(self)
gc.collect()
Z()
print(gc.collect(), len(zs))
class A:
    def __init__(self):
        self.me = self
for i in range(5):
    A()
print(gc.collect())
`, "0 1\n5\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err, _ := runThreaded(t, tc.src, Options{}, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if out != tc.want {
				t.Fatalf("output %q, want %q (CPython's)", out, tc.want)
			}
		})
	}
}

// A count-zero exception the cycle collector kills as a group of its own (deaths kept it while an
// in-flight error named it) drops its lazy traceback, as its death by count does: forced when its
// frame returns, the traceback would otherwise be stored into the exception's reclaimed cell.
//
// Ablate: killGroup without zeroKinds; the entry still names the dead exception.
func TestKilledExceptionDropsLazyTraceback(t *testing.T) {
	r := allocsRuntime(t)
	mark := len(r.roots)
	exc, err := r.newExc(typeIDs["KeyError"], nil)
	if err != nil {
		t.Fatal(err)
	}
	r.incRef(exc)
	r.dropRoots(mark)
	c := mem.Ref(exc.Payload)
	w := r.m.CellPrefixWord(c)
	if *w/rcOne != 1 {
		t.Fatalf("count %d, want 1", *w/rcOne)
	}
	r.decRef(exc)
	if *w >= rcOne || *w&rcZero == 0 {
		t.Fatalf("prefix %#x: not queued at count zero", *w)
	}
	i := len(r.lazyTBs)
	r.lazyTBs = append(r.lazyTBs, lazyTB{exc: c})
	r.heap.WriteCellValue(uint32(c), leadOff(excTracebackF), Value{Kind: model.KInt, Payload: lazyTBMark | uint64(i)})

	r.killGroup([]mem.Ref{c})

	if *w&rcDead == 0 {
		t.Fatalf("prefix %#x: the group did not die", *w)
	}
	if got := r.lazyTBs[i].exc; got != 0 {
		t.Fatalf("lazy traceback %d still names exception %d, which died", i, got)
	}
}
