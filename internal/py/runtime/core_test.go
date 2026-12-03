//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreListAppend runs list.append's Go entry, its machine code (docs/80), past many growths of
// the list's storage, each of which asks Go for room, then with a wrong argument count.
func TestCoreListAppend(t *testing.T) {
	r, _ := kernelRuntime(t)
	l, err := r.newList(nil)
	if err != nil {
		t.Fatal(err)
	}
	r.hold(l)
	ref := mem.Ref(l.Payload)
	const n = 200_000
	for i := range n {
		if v, err := listAppendFn(r, []Value{l, Int(int64(i))}); err != nil || v != None {
			t.Fatalf("append %d: %v, %v", i, v, err)
		}
	}
	if got := r.listLen(ref); got != n {
		t.Fatalf("len %d, want %d", got, n)
	}
	for i := range n {
		if got := r.listAt(ref, i); got != Int(int64(i)) {
			t.Fatalf("item %d: %v", i, got)
		}
	}
	for _, args := range [][]Value{{l}, {l, None, None}} {
		_, err := listAppendFn(r, args)
		want := "list.append() takes exactly one argument (0 given)"
		if len(args) == 3 {
			want = "list.append() takes exactly one argument (2 given)"
		}
		if pe, ok := err.(*PyError); !ok || pe.Type != "TypeError" || pe.Msg != want {
			t.Fatalf("append%v: %v, want TypeError %q", args[1:], err, want)
		}
	}
}

// TestCoreRoomBlack grows a list through list.append's machine code while allocation is black: the
// storage it makes, out of the room Go opens for it, is marked, as a cell Go makes then is.
func TestCoreRoomBlack(t *testing.T) {
	r, _ := kernelRuntime(t)
	l, err := r.newList(nil)
	if err != nil {
		t.Fatal(err)
	}
	r.hold(l)
	ref := mem.Ref(l.Payload)
	r.m.SetAllocBlack(true)
	before := r.listItems(ref)
	for i := range 40 {
		if _, err := listAppendFn(r, []Value{l, Int(int64(i))}); err != nil {
			t.Fatal(err)
		}
	}
	after := r.listItems(ref)
	r.m.SetAllocBlack(false)
	if after == before {
		t.Fatal("the storage never grew")
	}
	if !r.m.IsMarked(after) {
		t.Fatal("storage made while allocation is black is not marked")
	}
	if lim := r.m.ReadUint64(mem.HdrPrefixLimit); lim == 0 {
		t.Fatal("the inline allocators stayed closed after allocation stopped being black")
	}
}

// TestCoreListClearDeaths clears lists through list.clear's machine code whose items it holds the
// last references to: they die at once and from the last, as in CPython, through the owed log the
// Go entry lets go of, their finalizers run before the next statement; an item held twice dies once.
func TestCoreListClearDeaths(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): log.append(self.n)
xs = [D(i) for i in range(600)]
xs.clear()
assert log == list(range(599, -1, -1)), log
d = D(-1)
ys = [d, d, D(-2)]
del d
ys.clear()
assert log[600:] == [-2, -1], log[600:]
ys.clear()
`
	if err := r.Exec("<clear>", src); err != nil {
		t.Fatal(err)
	}
	l, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := listClearFn(r, []Value{l}); err != nil || v != None || r.listLen(mem.Ref(l.Payload)) != 0 {
		t.Fatalf("clear: %v, %v", v, err)
	}
}

// TestCoreSeqCallbacks runs list and tuple index, count and remove, whose machine code asks Go for
// each __eq__ it cannot decide and resumes after it (coreout.OutCall): the calls in CPython's order,
// a list an __eq__ shortens or lengthens read again on every round, an __eq__'s exception raised,
// and a removed item dead before the argument it matched.
func TestCoreSeqCallbacks(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
class E:
    def __init__(self, n): self.n = n
    def __eq__(self, o):
        log.append(self.n)
        return isinstance(o, E) and o.n == self.n
xs = [E(i) for i in range(5)]
assert xs.index(E(3)) == 3
assert log == [0, 1, 2, 3], log
assert [E(1), E(1), 1, E(1)].count(E(1)) == 3
assert (E(0), E(1)).index(E(1)) == 1
assert (E(0), E(1), E(1)).count(E(1)) == 2
xs.remove(E(1))
assert [e.n for e in xs] == [0, 2, 3, 4]
ys = [1, 2, 3]
class Shrink:
    def __eq__(self, o):
        ys.clear()
        return False
try:
    ys.index(Shrink())
    assert False
except ValueError:
    pass
assert ys == []
zs = [1, 2]
class Grow:
    def __eq__(self, o):
        if len(zs) < 5:
            zs.append(o + 10)
        return o == 12
assert zs.index(Grow(), 0, 100) == 3, zs
ws = [1, 2, 3]
class Cut:
    def __eq__(self, o):
        if o == 3:
            del ws[:]
            return True
        return False
assert ws.remove(Cut()) is None and ws == []
class Boom:
    def __eq__(self, o): raise KeyError(o)
try:
    [1, 2].count(Boom())
    assert False
except KeyError as e:
    assert e.args == (1,)
dl = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): dl.append(self.n)
    def __eq__(self, o): return isinstance(o, D) and o.n % 10 == self.n % 10
vs = [D(0), D(1)]
vs.remove(D(11))
assert dl == [1, 11], dl
`
	if err := r.Exec("<seq>", src); err != nil {
		t.Fatal(err)
	}
}

// TestCoreManyArgs calls a core builtin with more arguments than a kernel's ops register counts: the
// machine code reads the whole count from the header (mem.HdrCoreArgc).
func TestCoreManyArgs(t *testing.T) {
	r, _ := kernelRuntime(t)
	l, err := r.newList([]Value{Int(1)})
	if err != nil {
		t.Fatal(err)
	}
	r.hold(l)
	for _, n := range []int{1<<16 - 2, 1<<16 - 1, 1 << 16, 70_000} {
		args := make([]Value, n+1)
		args[0] = l
		for i := range n {
			args[1+i] = Int(1)
		}
		_, err := listIndexFn(r, args)
		want := fmt.Sprintf("index expected at most 3 arguments, got %d", n)
		if pe, ok := err.(*PyError); !ok || pe.Type != "TypeError" || pe.Msg != want {
			t.Fatalf("%d arguments: %v, want TypeError %q", n, err, want)
		}
	}
}

// TestCoreListExtend runs list.extend's machine code over iterables it takes through iter() and
// next() callbacks: a generator sees the list grow item by item, as CPython's list_extend appends;
// a list extended by itself, every kind of iterable, errors from iter() and next(), many fresh
// items; and list.reverse.
func TestCoreListExtend(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
def gen(l):
    for i in range(5):
        log.append(len(l))
        yield [i]
l = [0]
assert l.extend(gen(l)) is None
assert log == [1, 2, 3, 4, 5], log
assert l == [0, [0], [1], [2], [3], [4]], l
l.extend(l)
assert len(l) == 12 and l[6:] == l[:6]
t = []
t.extend((1, 2)); t.extend(range(3)); t.extend("ab"); t.extend({1: 2}); t.extend(x for x in [9])
assert t == [1, 2, 0, 1, 2, 'a', 'b', 1, 9], t
try:
    t.extend(5)
    assert False
except TypeError as e:
    assert str(e) == "'int' object is not iterable", e
class Bad:
    def __iter__(self): return self
    def __next__(self): raise KeyError('k')
try:
    t.extend(Bad())
    assert False
except KeyError:
    pass
big = []
big.extend(range(100000))
assert big == list(range(100000))
fresh = []
fresh.extend((x,) for x in range(3000))
assert all(type(x) is tuple and x[0] == i for i, x in enumerate(fresh))
rv = [1, 'a', None, 2]
rv.reverse()
assert rv == [2, None, 'a', 1]
e = []
e.reverse()
assert e == []
`
	if err := r.Exec("<extend>", src); err != nil {
		t.Fatal(err)
	}
}
