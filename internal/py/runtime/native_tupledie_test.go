package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const tupleDieValues = `
class O: pass
o = O()
s = "".join(["s", "t"])
inner = (o, 1)
lone = lambda: (O(),)
twice = lambda v: (v, v)
dies = [(o, 1, s, None, inner, 2.5, len, O) for _ in range(2)]
shared = (o,)
declines = [lone(), twice(O()), ((O(),), 1), tuple([o] * 70)]
`

// TestTupleDropKernel: the jitcore's PyDrop lets a tuple of one reference die as Go's deaths
// does (its items' counts as Go leaves them, its cell on its class's free list, counted as freed),
// counts a shared one one reference fewer, and leaves every tuple whose death would cause one it
// does not free, a pinned one, one past the arena's classes and any while inline frees are off as
// it found them.
func TestTupleDropKernel(t *testing.T) {
	r, list := kernelRuntime(t)
	if err := r.Exec("<kernels>", tupleDieValues); err != nil {
		t.Fatal(err)
	}
	// Each tuple is the test's alone: the reference list gave it, the lists' let go of.
	held := func(name string) []Value {
		xs := list(name)
		if err := r.Exec("<kernels>", name+".clear()"); err != nil {
			t.Fatal(err)
		}
		return xs
	}
	twins := held("dies")
	items, err := r.Items(twins[0])
	if err != nil {
		t.Fatal(err)
	}
	o, inner := items[0], items[4]
	counts := func() [2]uint64 {
		a, _ := r.refCount(o)
		b, _ := r.refCount(inner)
		return [2]uint64{a, b}
	}
	run := func(tup Value) bool {
		r.m.Births()
		_, declined, err := kbuild.Run("PyDrop", r.m.Bytes(), []value.Value{{}, {}, tup}, 1)
		if err != nil {
			t.Fatal(err)
		}
		return !declined
	}

	r.m.SetInlineFree(false)
	if run(twins[1]) {
		t.Fatal("a tuple died while inline frees are off")
	}
	r.m.SetInlineFree(true)
	before := value.FromPair(counts())
	r.decRef(twins[0])
	r.deathPoint()
	byGo := value.FromPair(counts())
	if byGo == before {
		t.Fatalf("Go's death left the items' counts at %v", before)
	}
	r.m.Pin(mem.Ref(twins[1].Payload))
	if run(twins[1]) {
		t.Fatal("a pinned tuple died")
	}
	r.m.Unpin(mem.Ref(twins[1].Payload))
	r.m.TakeInlineFreed()
	if !run(twins[1]) {
		t.Fatal("PyDrop declined a tuple Go let die")
	}
	if got := value.FromPair(counts()); got != (value.Value{Kind: byGo.Kind - (before.Kind - byGo.Kind), Payload: byGo.Payload - (before.Payload - byGo.Payload)}) {
		t.Fatalf("items' counts %v after the kernel, %v before it and %v after Go's", got, byGo, before)
	}
	c := mem.Ref(twins[1].Payload)
	if r.m.Cell(c).Tag != mem.TagFree {
		t.Fatalf("the tuple's cell has tag %d", r.m.Cell(c).Tag)
	}
	if n := r.m.TakeInlineFreed(); n != 1 {
		t.Fatalf("%d cells counted freed", n)
	}
	ref, err := r.m.Alloc(value.TagElements, r.m.Cell(c).Size-mem.CellHeaderSize)
	if err != nil || ref != c {
		t.Fatalf("an allocation of the tuple's size is cell %d (%v), not the tuple's %d off its free list", ref, err, c)
	}

	main, _ := r.Main()
	shared, err := r.GetAttr(main, "shared")
	if err != nil {
		t.Fatal(err)
	}
	r.incRef(shared)
	n, _ := r.refCount(shared)
	if !run(shared) {
		t.Fatal("PyDrop declined a shared tuple")
	}
	if got, _ := r.refCount(shared); got != n-1 || r.m.Cell(mem.Ref(shared.Payload)).Tag == mem.TagFree {
		t.Fatalf("a shared tuple of %d references is at %d after the kernel, its cell tag %d", n, got, r.m.Cell(mem.Ref(shared.Payload)).Tag)
	}

	for i, tup := range held("declines") {
		cells := []mem.Ref{mem.Ref(tup.Payload)}
		r.tracer.EachElement(uint32(tup.Payload), func(v value.Value) {
			if k, ok := counted(v); ok {
				cells = append(cells, k)
			}
		})
		words := func() []uint64 {
			var ws []uint64
			for _, c := range cells {
				ws = append(ws, *r.m.CellPrefixWord(c))
			}
			return ws
		}
		was := words()
		if run(tup) {
			t.Fatalf("declines[%d] died", i)
		}
		if got := words(); fmt.Sprint(got) != fmt.Sprint(was) {
			t.Fatalf("declines[%d]: the kernel declined and changed the counts %v to %v", i, was, got)
		}
	}
}

// TestNativeTupleDeaths: functions that return while a tuple they made dies, its items kept by
// others, stay in machine code (the return template's kernel death): ten times the calls enter the
// code from Go no more often.
func TestNativeTupleDeaths(t *testing.T) {
	const src = `
class O: pass

def pair(i, o):
    t = (i, o, "x")
    return t[0]

def unpack(i, o):
    t = (o, i)
    a, b = t
    return b

def loop(n):
    o = O()
    t = 0
    i = 0
    while i < n:
        t += pair(i, o) + unpack(i, o)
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
		t.Fatalf("%d entries into machine code for 2000 calls, %d for 20000: their returns exit to Go", runs[0], runs[1])
	}
}

// TestNativeTupleDeathsMatch: returns where tuples die, in machine code or handed off, keep
// CPython's deaths: an item a tuple holds alone dies with it (its __del__ and weak reference's
// callback in order with the frame's other locals), an item held twice, a nested tuple, a tuple
// past the arena's classes, a tuple a local holds twice, counts and collections.
func TestNativeTupleDeathsMatch(t *testing.T) {
	const src = `
import gc, sys, weakref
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

def alone(i):
    t = (D(i), i)
    x = i + 1
    return x

def before(i):
    d = D(i)
    t = (d, i)
    return i

def after(i):
    t = (i, "x")
    d = D(i)
    u = (d,)
    return i

def twice(i, o):
    t = (o, o, i)
    return i

def nested(i, o):
    t = ((o, i), o)
    return i

def big(i, o):
    t = tuple([o] * 20)
    return len(t)

def held(i, o):
    t = (o, i)
    u = t
    return i

def weak(i):
    w = W()
    r = weakref.ref(w, cb)
    t = (w, i)
    w = None
    return r

def run(n):
    o = W()
    out = []
    for i in range(n):
        out.append(alone(i))
        out.append(before(i))
        log.append("b %d" % i)
        out.append(after(i))
        log.append("a %d" % i)
        out.append(twice(i, o) + nested(i, o) + big(i, o) + held(i, o))
        out.append(weak(i)() is None)
        if i % 40 == 39:
            out.append(gc.collect())
    out.append(sys.getrefcount(o))
    return out

r = run(200)
print(len(r), r[:12], r[-12:])
print(len(log))
print("\n".join(log[:30]))
print("\n".join(log[-30:]))
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
