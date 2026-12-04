//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestPyBuildTupleTemplate: a BUILDTUPLE's template makes the tuple buildSeq makes, in the allocation
// buffer: each item counted one more, or moved in from a dying source whose slot it empties, the tuple
// counted once for slot a and its birth listed after every cell born before it, in a freed block of its
// size when there is one. Over an old value
// whose count would reach zero it leaves the old one to Go at an owed exit. A full births log, no room
// under the inline ceiling and a dead item hand off with nothing changed.
func TestPyBuildTupleTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	shared, _ := r.newList([]Value{Int(1)})
	r.incRef(shared)
	str, _ := r.newStr("s")
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	for _, deaths := range [][]uint16{nil, {2}, {1, 2}} {
		for _, items := range [][2]Value{{Int(7), str}, {shared, None}, {shared, shared}} {
			name := fmt.Sprintf("deaths=%v items=%#x", deaths, items)
			lonely, _ := r.newList(nil)
			before := []int{countOf(r, items[0]), countOf(r, items[1])}
			for _, d := range deaths {
				r.incRef(items[d-1]) // a dying slot holds a reference of its own
			}
			slotBytes(window, 0, Int(0))
			slotBytes(window, 1, items[0])
			slotBytes(window, 2, items[1])
			born := len(r.m.Births())
			next := r.m.ReadUint64(mem.HdrHeapNext)
			got := runTemplate(t, bytecode.OpPyBuildTuple, 0, 1, 2, deaths, window, arena)
			tup := slotOf(window, 0)
			if got != 1 || tup.Kind != model.KTuple {
				t.Fatalf("%s: exit %d, slot %#x", name, got, tup)
			}
			ref := mem.Ref(tup.Payload)
			if r.tupleLen(ref) != 2 || r.tupleAt(ref, 0) != items[0] || r.tupleAt(ref, 1) != items[1] || countOf(r, tup) != 1 {
				t.Errorf("%s: tuple of %d items %#x %#x, count %d", name, r.tupleLen(ref), r.tupleAt(ref, 0), r.tupleAt(ref, 1), countOf(r, tup))
			}
			if bs := r.m.Births(); len(bs) != born+1 || bs[born] != ref || r.m.ReadUint64(mem.HdrHeapNext) != next+uint64(pyTupleTotal(2)) {
				t.Errorf("%s: births %d (was %d), heap next %d (was %d)", name, len(bs), born, r.m.ReadUint64(mem.HdrHeapNext), next)
			}
			for i, v := range items {
				want := before[i] + 1
				if before[i] < 0 {
					want = -1
				} else if same := items[0] == items[1]; same {
					want = before[i] + 2
				}
				if countOf(r, v) != want {
					t.Errorf("%s: item %d count %d, want %d", name, i, countOf(r, v), want)
				}
				if slices.Contains(deaths, uint16(i+1)) != (slotOf(window, i+1) == Value{}) {
					t.Errorf("%s: source %d is %#x", name, i+1, slotOf(window, i+1))
				}
			}
			// Over a list whose last reference the slot holds: the tuple is written, the list left at
			// the owed exit with its count.
			slotBytes(window, 0, lonely)
			slotBytes(window, 1, Int(1))
			slotBytes(window, 2, Int(2))
			if got := runTemplate(t, bytecode.OpPyBuildTuple, 0, 1, 2, nil, window, arena); got != owedExit || slotOf(window, 0).Kind != model.KTuple || countOf(r, lonely) != 1 {
				t.Errorf("%s: over a last reference: exit %d, slot %#x, count %d", name, got, slotOf(window, 0), countOf(r, lonely))
			}
			if owed := (Value{Kind: r.m.ReadUint64(mem.HdrPyOwed), Payload: r.m.ReadUint64(mem.HdrPyOwed + 8)}); owed != lonely {
				t.Errorf("%s: owed %#x, want the list", name, owed)
			}
			r.m.WriteUint64(mem.HdrPyOwed, 0)
			r.m.WriteUint64(mem.HdrPyOwed+8, 0)
		}
	}
	// A freed block of the tuple's size comes before the allocation buffer, as in Go's alloc.
	freed, _ := r.newTuple([]Value{Int(1), Int(2)})
	r.m.Free(mem.Ref(freed.Payload))
	next, used := r.m.ReadUint64(mem.HdrHeapNext), r.m.Used()
	slotBytes(window, 0, Int(0))
	slotBytes(window, 1, Int(3))
	slotBytes(window, 2, Int(4))
	got := runTemplate(t, bytecode.OpPyBuildTuple, 0, 1, 2, nil, window, arena)
	if tup := slotOf(window, 0); got != 1 || tup != (Value{Kind: model.KTuple, Payload: freed.Payload}) || r.tupleAt(mem.Ref(tup.Payload), 1) != Int(4) {
		t.Errorf("over a freed block: exit %d, slot %#x, want the tuple at %#x", got, tup, freed.Payload)
	}
	if r.m.ReadUint64(mem.HdrHeapNext) != next || r.m.Used() != used+uintptr(pyTupleTotal(2)) {
		t.Errorf("over a freed block: heap next %d (was %d), used %d (was %d)", r.m.ReadUint64(mem.HdrHeapNext), next, r.m.Used(), used)
	}
	// Each miss hands off before any write.
	dead, _ := r.newList(nil)
	*r.m.CellPrefixWord(mem.Ref(dead.Payload)) |= rcDead
	r.m.Births()
	logWord := r.m.ReadUint64(mem.HdrBirthLog)
	limit := r.m.ReadUint64(mem.HdrPrefixLimit)
	for _, c := range []struct {
		name  string
		items [2]Value
		set   func()
	}{
		{"births log full", [2]Value{Int(1), Int(2)}, func() { r.m.WriteUint64(mem.HdrBirthLog, logWord&(1<<32-1)|mem.BirthLogCap<<32) }},
		{"no room", [2]Value{Int(1), Int(2)}, func() { r.m.WriteUint64(mem.HdrPrefixLimit, r.m.ReadUint64(mem.HdrHeapNext)) }},
		{"dead item", [2]Value{Int(1), dead}, func() {}},
	} {
		c.set()
		next := r.m.ReadUint64(mem.HdrHeapNext)
		slotBytes(window, 0, Int(0))
		slotBytes(window, 1, c.items[0])
		slotBytes(window, 2, c.items[1])
		got := runTemplate(t, bytecode.OpPyBuildTuple, 0, 1, 2, nil, window, arena)
		if got != 0 || slotOf(window, 0) != Int(0) || r.m.ReadUint64(mem.HdrHeapNext) != next {
			t.Errorf("%s: exit %d, slot %#x: want a handoff, nothing changed", c.name, got, slotOf(window, 0))
		}
		r.m.WriteUint64(mem.HdrBirthLog, logWord&(1<<32-1))
		r.m.WriteUint64(mem.HdrPrefixLimit, limit)
	}
}

// TestPyBuildListTemplate: a BUILDLIST's template makes the list buildSeq makes: an object counted once
// for slot a, its birth logged and not its storage's, the storage of capacity max(n, 4) holding each
// item counted one more (or moved in from a dying source) and holes past them, which appends as any
// list does.
func TestPyBuildListTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	shared, _ := r.newList([]Value{Int(1)})
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	for _, c := range []struct {
		n      uint16
		deaths []uint16
	}{{0, nil}, {2, nil}, {2, []uint16{1}}, {3, []uint16{2, 3}}} {
		name := fmt.Sprintf("n=%d deaths=%v", c.n, c.deaths)
		items := []Value{shared, Int(5), None}[:c.n]
		before := countOf(r, shared)
		for _, d := range c.deaths {
			r.incRef(items[d-1])
		}
		slotBytes(window, 0, Int(0))
		for i, v := range items {
			slotBytes(window, i+1, v)
		}
		born := len(r.m.Births())
		got := runTemplate(t, bytecode.OpPyBuildList, 0, 1, c.n, c.deaths, window, arena)
		l := slotOf(window, 0)
		if got != 1 || l.Kind != model.KList {
			t.Fatalf("%s: exit %d, slot %#x", name, got, l)
		}
		ref := mem.Ref(l.Payload)
		e := r.listItems(ref)
		if r.listLen(ref) != int(c.n) || int(r.m.ReadU32(e, 4)) != max(int(c.n), 4) || countOf(r, l) != 1 {
			t.Errorf("%s: length %d, capacity %d, count %d", name, r.listLen(ref), r.m.ReadU32(e, 4), countOf(r, l))
		}
		for i := range max(int(c.n), 4) {
			want := holeValue
			if i < int(c.n) {
				want = items[i]
			}
			if r.elemAt(e, i) != want {
				t.Errorf("%s: slot %d %#x, want %#x", name, i, r.elemAt(e, i), want)
			}
		}
		if bs := r.m.Births(); len(bs) != born+1 || bs[born] != ref {
			t.Errorf("%s: births %v from %d, want the object alone", name, bs[born:], born)
		}
		if c.n > 0 && countOf(r, shared) != before+1 {
			t.Errorf("%s: item count %d, want %d", name, countOf(r, shared), before+1)
		}
		if err := r.listReserve(ref, 5); err != nil {
			t.Fatal(err)
		}
	}
}

// holeValue is a list's empty slot past its length.
var holeValue = value.FromPair(value.Hole.Pair())

// pyTupleTotal is the bytes a tuple of n items takes in the allocation buffer, its prefix included.
func pyTupleTotal(n int) int { return int(mem.CellPrefixSize+mem.CellHeaderSize) + 16 + 16*n }

// TestPyGetIterTemplate: a GETITER's template makes newIter's forward iterator over a list, a tuple or
// a range (the sequence counted one more, or moved in from a dying source), which iterates as the
// interpreter's does; of an iterator in its own register it changes nothing, into another it is a move
// (a dying source's reference moved, its slot emptied); a tee's data object and anything else hand off.
func TestPyGetIterTemplate(t *testing.T) {
	if toolTeeData != model.ToolTeeData {
		t.Fatalf("model.ToolTeeData is %d, the tee's data kind %d", model.ToolTeeData, toolTeeData)
	}
	r := newOpsRuntime(t)
	list, _ := r.newList([]Value{Int(1), Int(2)})
	tup, _ := r.newTuple([]Value{Int(3)})
	rng, _ := r.newRange(5, 0, -2)
	it, _ := r.getIter(list)
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	for _, c := range []struct {
		src    Value
		a      uint16
		deaths []uint16
		want   []Value
	}{
		{list, 0, nil, []Value{Int(1), Int(2)}},
		{list, 0, []uint16{1}, []Value{Int(1), Int(2)}},
		{tup, 0, nil, []Value{Int(3)}},
		{tup, 1, nil, []Value{Int(3)}},
		{rng, 0, nil, []Value{Int(5), Int(3), Int(1)}},
		{rng, 0, []uint16{1}, []Value{Int(5), Int(3), Int(1)}},
	} {
		name := fmt.Sprintf("src=%#x a=%d deaths=%v", c.src, c.a, c.deaths)
		for range c.deaths {
			r.incRef(c.src)
		}
		before := countOf(r, c.src)
		slotBytes(window, 0, Int(0))
		slotBytes(window, 1, c.src)
		got := runTemplate(t, bytecode.OpPyGetIter, c.a, 1, 0, c.deaths, window, arena)
		v := slotOf(window, int(c.a))
		if got != 1 || v.Kind != model.KIter {
			t.Fatalf("%s: exit %d, slot %#x", name, got, v)
		}
		ref := mem.Ref(v.Payload)
		if r.variant(ref) != model.RecIter || r.field(ref, 0) != c.src || r.intField(ref, 1) != 0 || countOf(r, v) != 1 {
			t.Errorf("%s: iterator variant %#x over %#x at %d, count %d", name, r.variant(ref), r.field(ref, 0), r.intField(ref, 1), countOf(r, v))
		}
		want := before + 1
		if len(c.deaths) != 0 || c.a == 1 {
			want = before // moved in, or the source was the slot's old value
		}
		if countOf(r, c.src) != want {
			t.Errorf("%s: sequence count %d, want %d", name, countOf(r, c.src), want)
		}
		var items []Value
		for {
			x, ok, err := r.next(v)
			if err != nil || !ok {
				break
			}
			items = append(items, x)
		}
		if !slices.Equal(items, c.want) {
			t.Errorf("%s: iterates %#x", name, items)
		}
	}
	chain, _ := r.newTool(toolChain, 0, list, None)
	tee, _ := r.newTool(toolTeeData, 0, it, None, list, Int(0))
	for _, src := range []Value{it, chain} {
		slotBytes(window, 1, src)
		if got := runTemplate(t, bytecode.OpPyGetIter, 1, 1, 0, nil, window, arena); got != 1 || slotOf(window, 1) != src {
			t.Errorf("iterator %#x in its register: exit %d, slot %#x", src, got, slotOf(window, 1))
		}
		for _, deaths := range [][]uint16{nil, {1}} {
			before := countOf(r, src)
			slotBytes(window, 0, Int(0))
			slotBytes(window, 1, src)
			got := runTemplate(t, bytecode.OpPyGetIter, 0, 1, 0, deaths, window, arena)
			want, wantB := before+1, src
			if deaths != nil {
				want, wantB = before, Value{}
			}
			if got != 1 || slotOf(window, 0) != src || slotOf(window, 1) != wantB || countOf(r, src) != want {
				t.Errorf("iterator %#x deaths=%v into another register: exit %d, slots %#x %#x, count %d, want %d",
					src, deaths, got, slotOf(window, 0), slotOf(window, 1), countOf(r, src), want)
			}
			if deaths == nil {
				r.decRef(src)
			}
		}
	}
	slotBytes(window, 1, tee)
	if got := runTemplate(t, bytecode.OpPyGetIter, 1, 1, 0, nil, window, arena); got != 0 {
		t.Errorf("a tee's data object in its register: exit %d: want a handoff", got)
	}
	for _, src := range []Value{tee, Int(1), None} {
		slotBytes(window, 0, Int(0))
		slotBytes(window, 1, src)
		if got := runTemplate(t, bytecode.OpPyGetIter, 0, 1, 0, nil, window, arena); got != 0 || slotOf(window, 0) != Int(0) {
			t.Errorf("src=%#x into another register: exit %d, slot %#x: want a handoff", src, got, slotOf(window, 0))
		}
	}
}

// TestNativeAllocation: tuples, lists and iterators machine code makes are the interpreter's: the same
// output, the young generation's objects in the same order and number, cycles through them collected,
// and no BUILDTUPLE, BUILDLIST or GETITER of a list, a tuple, a range or an iterator handed off.
func TestNativeAllocation(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
import gc
import itertools

def build(n):
    acc = 0
    for i in range(n):
        t = (i, [i], "x")
        acc += t[0] + len(t[1])
    return acc

def walk(n):
    acc = 0
    for i in range(n):
        for x in [i, 1]:
            acc += x
        for y in (i, 2):
            acc += y
        r = range(i % 4)
        for z in r:
            acc += z
        for w in itertools.chain((i,), [3]):
            acc += w
    return acc

def lists(n):
    acc = 0
    for i in range(n):
        e = []
        e.append(i)
        p = [i, [i], "y"]
        acc += len(e) + p[0] + len(p[1])
    return acc

def cycles(n):
    before = sum(s["collected"] for s in gc.get_stats())
    for i in range(n):
        l = []
        t = (l, i)
        l.append(t)
    gc.collect()
    return sum(s["collected"] for s in gc.get_stats()) - before

def young(n):
    gc.collect()
    keep = []
    for i in range(n):
        keep.append((i, i + 1))
    objs = gc.get_objects(0)
    return len(keep), [o for o in objs if type(o) is tuple and len(o) == 2 and type(o[0]) is int][-3:]

print(build(3000), walk(3000), lists(3000))
print(cycles(3000) >= 3000)
print(young(50))
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "BUILDTUPLE") || strings.Contains(key, "BUILDLIST") || strings.Contains(key, "GETITER") {
			left += c
		}
	}
	if left > n/100 {
		t.Fatalf("%d handoffs of tuple builds and iterators of lists, tuples, ranges and iterators for %d iterations: %v", left, n, st.OpHandoffs)
	}
}

// TestNativeOwnedIterEnd: the end of an iteration over a list subclass's instance lets go of the
// instance, as the interpreter's iterator does, so its __del__ runs before the line after the loop
// while the iterator lives on; the steps before the end stay in machine code.
func TestNativeOwnedIterEnd(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	const n = 3000
	const src = `
log = []
class L(list):
    def __del__(self):
        if self[0] % 1000 == 0:
            log.append("del %d" % self[0])

def walk(n):
    acc = 0
    for i in range(n):
        it = iter(L([i] * 20))
        for x in it:
            acc += x
        if i % 1000 == 0:
            log.append("after %d" % i)
    return acc

print(walk(3000))
print(log)
`
	want, _ := runNativeTier(t, src, false)
	got, st := runNativeTier(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\ninterpreter:\n%s", got, want)
	}
	if !strings.Contains(want, "'del 1000', 'after 1000'") {
		t.Fatalf("the interpreter's order changed: %s", want)
	}
	left := 0
	for key, c := range st.OpHandoffs {
		if strings.Contains(key, "FORITER") {
			left += c
		}
	}
	if left > n+n/100 {
		t.Fatalf("%d FORITER handoffs for %d loops of 20 steps: %v", left, n, st.OpHandoffs)
	}
}
