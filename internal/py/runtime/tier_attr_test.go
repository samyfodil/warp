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

// attrProgram meets the attribute templates' hits and each of their guards: instances of one class
// and of another at the same site, a class whose version changes under a running loop, a deleted
// and a re-added entry, an instance with a builtin base, a shadowed class attribute, an overwritten
// value whose __del__ runs, builtin type methods of receivers of several kinds, an instance's own
// entry under a method's name, deleted after, an instance with an extension cell, class constants
// read through instances, and counts.
const attrProgram = `import sys
class P:
    def __init__(self, a):
        self.a = a
        self.b = "s"
    def m(self):
        return self.a
class Q:
    def __init__(self):
        self.b = 0
        self.a = 2
    def m(self):
        return -1
class L(list):
    pass
class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        print("del", self.k)
def get(o, n):
    t = 0
    for i in range(n):
        t = o.a
    return t
def put(o, n):
    for i in range(n):
        o.a = i
def meth(o, n):
    t = 0
    for i in range(n):
        t += o.m()
    return t
def mixed(os, n):
    t = 0
    for i in range(n):
        for o in os:
            t += o.a
            o.b = i
    return t
def tm(n):
    l, s, d = [], "ab", {}
    for i in range(n):
        l.append(i)
        s.upper()
        d.get(i)
    return len(l)
p, q = P(1), Q()
print(get(p, 1000), get(q, 1000), mixed([p, q, p], 100))
put(p, 1000)
print(p.a, meth(p, 100), meth(q, 100))
v = object()
before = sys.getrefcount(v)
put(p, 10)
p.a = v
print(get(p, 100) is v, sys.getrefcount(v) - before)
put(p, 10)
print(sys.getrefcount(v) - before)
P.m = lambda self: 7
print(meth(p, 10))
del p.a
try:
    get(p, 3)
except AttributeError as e:
    print("AttributeError", e)
p.a = 5
print(get(p, 3))
P.a = lambda self: 99
print(get(P(3), 3))
del P.a
l = L()
l.a = 4
print(get(l, 5), meth(P(6), 5))
p.a = D(1)
put(p, 3)
print("after put")
p.a = D(2)
print(get(p, 3).k)
p.a = 0
print("after overwrite")
print(tm(100), tm(50))
p2 = P(8)
print(meth(p2, 3))
p2.m = lambda: 50
print(meth(p2, 3))
del p2.m
print(meth(p2, 3))
for i in range(12):
    setattr(p2, "x%d" % i, i)
print(meth(p2, 3), get(p2, 3))
class C:
    K = 5
    S = "str"
    F = 1.5
    L = [1]
    def f(self):
        return 1
def getk(o, n):
    t = None
    for i in range(n):
        t = (o.K, o.S, o.F, o.L, o.f())
    return t
c = C()
print(getk(c, 100))
C.K = 6
print(getk(c, 10))
c.K = "own"
print(getk(c, 10))
del c.K
print(getk(c, 10), sys.getrefcount(C.L))
`

// TestNativeAttrTemplates runs attrProgram on the interpreter and on the baseline tier, with and
// without hidden classes, and checks the outputs match; and that loops of attribute loads and stores
// stay in machine code: more iterations enter the code no more often.
func TestNativeAttrTemplates(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	run := func(src string, native, shapes bool) (string, Stats) {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoNative: !native, NoShapes: !shapes})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("native=%v shapes=%v: %v\n%s", native, shapes, err, out.String())
		}
		return out.String(), r.Stats
	}
	defer SetNoNativeForTest(false)()
	defer SetNoShapesForTest(false)()
	for _, shapes := range []bool{false, true} {
		want, _ := run(attrProgram, false, shapes)
		for _, threshold := range []uint32{0, 64} {
			restore := SetNativeThresholdForTest(threshold)
			got, _ := run(attrProgram, true, shapes)
			restore()
			if got != want {
				t.Errorf("shapes %v threshold %d: native output:\n%s\ninterpreter output:\n%s", shapes, threshold, got, want)
			}
		}
		loops := func(n int) string {
			return fmt.Sprintf(`class P:
    K = 3
    def __init__(self):
        self.a = 1
def getk(o, n):
    t = 0
    for i in range(n):
        t = o.K
    return t
def get(o, n):
    t = 0
    for i in range(n):
        t = o.a
    return t
def put(o, n):
    for i in range(n):
        o.a = i
p = P()
for _ in range(5):
    get(p, %d)
    put(p, %d)
    getk(p, %d)
print(p.a)
`, n, n, n)
		}
		restore := SetNativeThresholdForTest(0)
		few, stFew := run(loops(10), true, shapes)
		many, stMany := run(loops(2000), true, shapes)
		restore()
		if few != "9\n" || many != "1999\n" {
			t.Errorf("shapes %v: loops printed %q and %q", shapes, few, many)
		}
		if d := stMany.NativeRuns - stFew.NativeRuns; d > 100 {
			t.Errorf("shapes %v: %d more entries into machine code for 15 loops of 2000 attribute loads or stores than of 10: the templates hand off", shapes, d)
		}
	}
}

// TestNativeShadowAttr checks that loads of an instance attribute shadowing a non-data descriptor of
// its class (functools.cached_property's case) stay in machine code, with and without hidden classes,
// and that the descriptor's class turning it into a data descriptor reaches the loop.
func TestNativeShadowAttr(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	prog := func(n int) string {
		return fmt.Sprintf(`class ND:
    def __get__(self, obj, owner=None):
        return -1
class P:
    x = ND()
    def __init__(self):
        self.x = 1
def get(o, n):
    t = 0
    for i in range(n):
        t += o.x
    return t
p = P()
for _ in range(5):
    get(p, %d)
print(get(p, 3))
ND.__set__ = lambda self, obj, v: None
print(get(p, 3))
`, n)
	}
	defer SetNoNativeForTest(false)()
	defer SetNoShapesForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	for _, shapes := range []bool{false, true} {
		run := func(src string) (string, Stats) {
			art, err := compiler.Compile(src, "t.py")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoShapes: !shapes})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Run(); err != nil {
				t.Fatalf("shapes=%v: %v\n%s", shapes, err, out.String())
			}
			return out.String(), r.Stats
		}
		few, stFew := run(prog(10))
		many, stMany := run(prog(2000))
		if few != "3\n-3\n" || many != few {
			t.Errorf("shapes %v: printed %q and %q", shapes, few, many)
		}
		if d := stMany.Handoffs - stFew.Handoffs; d > 50 {
			t.Errorf("shapes %v: %d more handoffs for 5 loops of 2000 shadowing attribute loads than of 10: the template hands off", shapes, d)
		}
	}
}

// TestNativeModuleMethod checks that method loads of a module's function, the module in the slot
// after the method's (where calls put the receiver), stay in machine code and leave the module's count
// as it was.
func TestNativeModuleMethod(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	prog := func(n int) string {
		return fmt.Sprintf(`import sys, types
m = types.ModuleType("m")
exec("def g(x):\n    return x + 1\n", m.__dict__)
def run(mod, n):
    t = 0
    for i in range(n):
        t = mod.g(t)
    return t
before = sys.getrefcount(m)
for _ in range(5):
    run(m, %d)
print(run(m, 3), sys.getrefcount(m) - before)
`, n)
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	run := func(src string) (string, Stats) {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r.Stats
	}
	few, stFew := run(prog(10))
	many, stMany := run(prog(2000))
	if few != "3 0\n" || many != few {
		t.Errorf("printed %q and %q", few, many)
	}
	if d := stMany.Handoffs - stFew.Handoffs; d > 50 {
		t.Errorf("%d more handoffs for 5 loops of 2000 module method loads than of 10: the template hands off", d)
	}
}

// TestNativeAttrAppend checks that stores appending attributes to instances in the order earlier
// instances got them (a shaped entry's transition) stay in machine code.
func TestNativeAttrAppend(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	if noShapesTier {
		t.Skip("appending stores need hidden classes")
	}
	prog := func(n int) string {
		return fmt.Sprintf(`import sys
class P:
    pass
def fill(objs, v):
    for o in objs:
        o.a = 1
        o.b = v
        o.c = "s"
v = [0]
before = sys.getrefcount(v)
objs = [P() for _ in range(2000)][:%d]
fill(objs, v)
print(sys.getrefcount(v) - before - len(objs), objs[-1].b is v, list(vars(objs[-1])))
`, n)
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	run := func(src string) (string, Stats) {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r.Stats
	}
	few, stFew := run(prog(10))
	many, stMany := run(prog(2000))
	if few != "0 True ['a', 'b', 'c']\n" || many != few {
		t.Errorf("printed %q and %q", few, many)
	}
	if d := stMany.Handoffs - stFew.Handoffs; d > 50 {
		t.Errorf("%d more handoffs for 2000 instances' appending stores than for 10: the template hands off", d)
	}
	// Ten attributes past an instance's two leading entries fill its direct block and go on in an
	// extension cell, whose making alone is Go's.
	wide := func(n int) string {
		return fmt.Sprintf(`class P:
    pass
def fill(objs):
    for o in objs:
        o.a0 = 0
        o.a1 = 1
        o.a2 = 2
        o.a3 = 3
        o.a4 = 4
        o.a5 = 5
        o.a6 = 6
        o.a7 = 7
        o.a8 = 8
        o.a9 = 9
objs = [P() for _ in range(2000)][:%d]
fill(objs)
print(list(vars(objs[-1]).values()))
`, n)
	}
	few, stFew = run(wide(10))
	many, stMany = run(wide(2000))
	if few != "[0, 1, 2, 3, 4, 5, 6, 7, 8, 9]\n" || many != few {
		t.Errorf("wide: printed %q and %q", few, many)
	}
	if d := stMany.Handoffs - stFew.Handoffs; d > 1990+50 {
		t.Errorf("wide: %d more handoffs for 2000 instances' appending stores than for 10: the template hands off past the direct block", d)
	}
}

// TestNativeStoreTemp checks that a store of a value the instruction's slot holds the only reference
// to, which the store counts one more before the slot lets go of it, stays in machine code: the
// temporary's death leaves the object alive.
func TestNativeStoreTemp(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	if noShapesTier {
		t.Skip("appending stores need hidden classes")
	}
	prog := func(n int) string {
		return fmt.Sprintf(`import sys
class P:
    pass
class D:
    n = 0
    def __del__(self):
        D.n += 1
def fill(objs, v):
    for o in objs:
        o.a = [v, v]
v = (1, 2)
before = sys.getrefcount(v)
objs = [P() for _ in range(2000)][:%d]
fill(objs, v)
print(sys.getrefcount(v) - before - 2 * len(objs), len(objs[-1].a), D.n)
objs[0].a = D()
objs[0].a = None
print(D.n)
`, n)
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	run := func(src string) (string, Stats) {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, CallStats: true, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r.Stats
	}
	few, _ := run(prog(10))
	many, stMany := run(prog(2000))
	if few != "0 2 0\n1\n" || many != few {
		t.Errorf("printed %q and %q", few, many)
	}
	appends := 0
	for k, n := range stMany.OpHandoffs {
		if strings.HasPrefix(k, "set store+shaped append") {
			appends += n
		}
	}
	if appends > 200 {
		t.Errorf("%d handoffs of 2000 instances' appending stores of a temporary: the store hands off", appends)
	}
}

// TestNativeBuiltinMethod checks that method loads of a class attribute that is a builtin method (a
// compiled pattern's search) stay in machine code, where the call they feed hands off.
func TestNativeBuiltinMethod(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	art, err := compiler.Compile(`import re
def scan(p, items):
    t = 0
    for s in items:
        if p.search(s):
            t += 1
    return t
print(scan(re.compile("a"), ["a", "b"] * 500))
`, "t.py")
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
	if out.String() != "500\n" {
		t.Errorf("printed %q", out.String())
	}
	for k, n := range r.Stats.OpHandoffs {
		if strings.HasPrefix(k, "method") && strings.Contains(k, ".search") && n > 10 {
			t.Errorf("%d handoffs of %s: the method template hands off", n, k)
		}
	}
}

// TestNativeSlotRead checks that reads of __slots__ members stay in machine code.
func TestNativeSlotRead(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	restore := SetNativeThresholdForTest(0)
	defer restore()
	art, err := compiler.Compile(`class V:
    __slots__ = ("var", "lookups")
    def __init__(self, var):
        self.var = var
        self.lookups = (var,)
def read(objs, n):
    t = 0
    for i in range(n):
        for o in objs:
            t += len(o.lookups)
    return t
print(read([V(1), V(2)], 500))
`, "t.py")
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
	if out.String() != "1000\n" {
		t.Errorf("printed %q", out.String())
	}
	for k, n := range r.Stats.OpHandoffs {
		if strings.HasPrefix(k, "get") && strings.Contains(k, ".lookups") && n > 10 {
			t.Errorf("%d handoffs of %s: the getattr template hands off", n, k)
		}
	}
}
