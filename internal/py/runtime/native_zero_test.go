package runtime

import (
	"bytes"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

func runZeroProgram(t *testing.T, src string) (string, Stats) {
	t.Helper()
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

const zeroOrderProgram = `import weakref, gc
log = []
class D:
    def __init__(self, n):
        self.n = n
    def __del__(self):
        log.append("del %d" % self.n)
class W:
    pass
def cb(r):
    log.append("cb")
def one(i):
    d = D(i)
    x = i
    y = x + 1
    d = 0
    log.append("after %d" % y)
def two(i):
    holder = [D(i), D(i + 100)]
    k = 0
    for j in holder:
        k += 1
    holder = None
    log.append("two %d" % k)
def three(i):
    w = W()
    r = weakref.ref(w, cb)
    z = 1
    w = 0
    log.append("three %s" % (r() is None))
def four(i):
    t = (D(i), 5)
    a, b = t
    t = 0
    q = b + 1
    a = 0
    log.append("four %d" % q)
def five(i):
    for x in (D(i),):
        pass
    y = i + 1
    log.append("five %d" % y)
for i in range(300):
    one(i); two(i); three(i); four(i); five(i)
    if i % 100 == 99:
        gc.collect()
print(len(log))
print("\n".join(log))
`

// TestZeroSlotKeepsDeathOrder: objects with finalizers or weak references, and containers of them,
// die where CPython runs their deaths, with the code on and off.
func TestZeroSlotKeepsDeathOrder(t *testing.T) {
	defer SetNativeThresholdForTest(0)()
	defer SetMinIslandForTest(1)()
	var outs [2]string
	for i, off := range []bool{true, false} {
		restore := SetNoNativeForTest(off)
		outs[i], _ = runZeroProgram(t, zeroOrderProgram)
		restore()
	}
	if outs[0] != outs[1] {
		t.Fatalf("native off:\n%s\nnative on:\n%s", outs[0], outs[1])
	}
	if !strings.Contains(outs[0], "del 0") {
		t.Fatalf("no finalizer ran:\n%s", outs[0])
	}
}

const zeroLateProgram = `import weakref
log = []
class D:
    def __init__(self, box):
        self.box = box
    def __del__(self):
        log.append("del sees %r" % (self.box,))
class O:
    pass
class W:
    pass
def items(box):
    h = [D(box)]
    h = None
    box[0] = 1
    box[1] = 2
    log.append("items %r" % (box,))
def attrs(o):
    h = [D(o.__dict__)]
    h = None
    o.a = 1
    o.b = 2
    log.append("attrs")
def weak(box):
    w = W()
    r = weakref.ref(w, lambda r: log.append("cb sees %r" % (box,)))
    h = [w]
    w = None
    h = None
    box[0] = 3
    log.append("weak %r" % (box,))
    return r
def loop(box):
    for x in [D(box)]:
        pass
    box[0] = 4
    box[1] = 5
    log.append("loop %r" % (box,))
for i in range(60):
    items([0, 0])
    attrs(O())
    weak([0])
    loop([0, 0])
print(len(log))
print("\n".join(log[-12:]))
`

// TestZeroSlotDeathBeforeLaterWrites: the death of an object machine code queued runs before the
// instructions after the one that let go of it, so a finalizer or weakref callback of what it held
// sees none of their writes, as CPython's dealloc runs at the decref.
func TestZeroSlotDeathBeforeLaterWrites(t *testing.T) {
	defer SetNativeThresholdForTest(0)()
	defer SetMinIslandForTest(1)()
	var outs [2]string
	for i, off := range []bool{true, false} {
		restore := SetNoNativeForTest(off)
		outs[i], _ = runZeroProgram(t, zeroLateProgram)
		restore()
	}
	if outs[0] != outs[1] {
		t.Fatalf("native off:\n%s\nnative on:\n%s", outs[0], outs[1])
	}
	for _, want := range []string{"del sees [0, 0]", "cb sees [0]"} {
		if !strings.Contains(outs[0], want) {
			t.Fatalf("missing %q:\n%s", want, outs[0])
		}
	}
}
