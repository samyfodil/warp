package runtime

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/value"
)

// globalProgram meets the global-load template's hits and each of its guards in functions whose
// globals are a dict (a module's): a global rebound, deleted and bound again after its dict grew, a
// builtin read, shadowed by a global and uncovered again, a builtin rebound, the same code run with
// other globals, a value whose __del__ runs when a slot lets go of it, and counts. Then the module
// attribute loads (PyICModule) of the attribute and method templates: an attribute rebound, a module
// grown, other receivers at the same sites, a deleted attribute and one put back through __dict__.
const globalProgram = `import sys, builtins, types
SRC = '''
K = 5
def f(n):
    t = 0
    for i in range(n):
        t = t + K
    return t
def g(n):
    t = None
    for i in range(n):
        t = V
    return t
def h(n):
    t = 0
    for i in range(n):
        t = t + abs(-1) + len("ab")
    return t
'''
ns = {}
exec(SRC, ns)
f, g, h = ns['f'], ns['g'], ns['h']
print(f(100), h(100))
ns['K'] = 7
print(f(100))
v = object()
ns['V'] = v
before = sys.getrefcount(v)
print(g(100) is v, sys.getrefcount(v) - before)
ns['abs'] = lambda x: 2
print(h(100))
del ns['abs']
print(h(100))
del ns['K']
try:
    f(10)
except NameError as e:
    print(e)
for i in range(100):
    ns['x%d' % i] = i
ns['K'] = 1
print(f(100))
old = builtins.len
builtins.len = lambda s: 10
print(h(10))
builtins.len = old
print(h(10))
f2 = types.FunctionType(f.__code__, {'K': 100})
print(f2(10), f(10))
class D:
    def __init__(self, k):
        self.k = k
    def __del__(self):
        print("del", self.k)
ns['V'] = D(1)
print(g(10).k)
ns['V'] = D(2)
print(g(10).k)
ns['V'] = 3
print(g(10))
MSRC = '''
import math
m = types.ModuleType("m")
m.X = 1
m.f = lambda x: x + 1
def ga(o, n):
    t = 0
    for i in range(n):
        t = t + o.X
    return t
def gm(o, n):
    t = 0
    for i in range(n):
        t = t + o.f(i)
    return t
def gs(n):
    t = 0.0
    for i in range(n):
        t = t + math.sqrt(4)
    return t
'''
ms = {'types': types}
exec(MSRC, ms)
m, ga, gm, gs = ms['m'], ms['ga'], ms['gm'], ms['gs']
print(ga(m, 100), gm(m, 100), gs(100))
m.X = 5
print(ga(m, 100))
for i in range(40):
    setattr(m, 'y%d' % i, i)
m.f = lambda x: 2 * x
print(ga(m, 100), gm(m, 100))
class O:
    X = 3
    def f(self, x):
        return x
print(ga(O(), 100), gm(O(), 100), ga(m, 10), gm(m, 10))
m.math = ms["math"]
print(gm(types.SimpleNamespace(f=abs), 10))
w = object()
m.W = w
before = sys.getrefcount(w)
def gw(o, n):
    t = None
    for i in range(n):
        t = o.W
    return t
print(gw(m, 100) is w, sys.getrefcount(w) - before)
del m.X
try:
    ga(m, 10)
except AttributeError as e:
    print(e)
m.__dict__['X'] = 9
print(ga(m, 10))
`

// TestNativeGlobalTemplate runs globalProgram on the interpreter and on the baseline tier and checks
// the outputs match; and that a loop of global loads stays in machine code: more iterations enter the
// code no more often.
func TestNativeGlobalTemplate(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	run := func(src string, native bool) (string, Stats) {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Host: hostos.Real(), NoNative: !native})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("native=%v: %v\n%s", native, err, out.String())
		}
		return out.String(), r.Stats
	}
	if leadOff(1) != value.PyModDictOff {
		t.Fatalf("a module's dict is at %d, value.PyModDictOff says %d", leadOff(1), value.PyModDictOff)
	}
	defer SetNoNativeForTest(false)()
	want, _ := run(globalProgram, false)
	for _, threshold := range []uint32{0, 64} {
		restore := SetNativeThresholdForTest(threshold)
		got, _ := run(globalProgram, true)
		restore()
		if got != want {
			t.Errorf("threshold %d: native output:\n%s\ninterpreter output:\n%s", threshold, got, want)
		}
	}
	loops := func(n int) string {
		return fmt.Sprintf(`ns = {}
exec('''
V = 1
def g(n):
    t = 0
    for i in range(n):
        t = V
        t = len
    return i
''', ns)
for _ in range(5):
    ns['g'](%d)
print(ns['g'](%d))
`, n, n)
	}
	restore := SetNativeThresholdForTest(0)
	few, stFew := run(loops(10), true)
	many, stMany := run(loops(2000), true)
	restore()
	if few != "9\n" || many != "1999\n" {
		t.Errorf("loops printed %q and %q", few, many)
	}
	if d := stMany.NativeRuns - stFew.NativeRuns; d > 100 {
		t.Errorf("%d more entries into machine code for 6 loops of 2000 global loads than of 10: the template hands off", d)
	}
	// The program's own globals: a builtin the program has not bound answers from the site's builtins
	// entry, and one it binds, then deletes, mid-loop reads the program's value, then the builtin.
	progLoops := func(n int) string {
		return fmt.Sprintf(`V = 1
def g(n):
    global len
    out = 0
    for i in range(n):
        t = V
        out += len("abc")
        if int is int:
            out += 1
        if i == n // 3:
            len = lambda s: 10
        if i == 2 * n // 3:
            del len
    return i, out
for _ in range(5):
    g(%d)
print(g(%d))
`, n, n)
	}
	for _, n := range []int{10, 2000} {
		want, _ := run(progLoops(n), false)
		got, _ := run(progLoops(n), true)
		if got != want {
			t.Errorf("program globals, %d iterations: native output %q, interpreter output %q", n, got, want)
		}
	}
	restore = SetNativeThresholdForTest(0)
	_, stFew = run(progLoops(10), true)
	_, stMany = run(progLoops(2000), true)
	restore()
	if d := stMany.NativeRuns - stFew.NativeRuns; d > 100 {
		t.Errorf("%d more entries into machine code for 6 loops of 2000 builtin loads in the program than of 10: the template hands off", d)
	}
}
