package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// sealedRuntime is a stress-mode runtime whose start-up heap is sealed, and sys.argv, a sealed list
// with an item.
func sealedRuntime(t *testing.T) (*Runtime, mem.Ref) {
	t.Helper()
	art, err := compiler.Compile("pass\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	opts := Options{Out: &out, Host: hostos.Real(), GCStress: true, GCStressFull: true}
	opts.Config.Flags.NoSite = 1
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.startUp(); err != nil {
		t.Fatal(err)
	}
	if !r.m.Tenured() {
		t.Fatal("start-up did not seal the heap")
	}
	sys, err := r.importModule("sys")
	if err != nil {
		t.Fatal(err)
	}
	argv, err := r.getAttr(sys, "argv")
	if err != nil || argv.Kind != model.KList {
		t.Fatalf("sys.argv: %v %v", argv, err)
	}
	l := mem.Ref(argv.Payload)
	if !r.m.IsTenured(l) || !r.m.IsTenured(r.listItems(l)) {
		t.Fatal("sys.argv is not sealed")
	}
	if r.listLen(l) == 0 {
		if err := r.listAppend(l, None); err != nil {
			t.Fatal(err)
		}
	}
	return r, l
}

// A young string only a sealed list holds survives a collection when it was stored through the
// barrier, and the stress option's full collection reports it when it was not.
func TestSealedStoreBarrier(t *testing.T) {
	const text = "a young string only a sealed list holds"
	store := func(r *Runtime, l mem.Ref, barrier bool) Value {
		s, err := r.newStr(text)
		if err != nil {
			t.Fatal(err)
		}
		if barrier {
			r.listSet(l, 0, s)
		} else {
			r.m.WriteSlot(r.listItems(l)+mem.CellHeaderSize+value.ElemSlotsOff, s.Pair())
		}
		r.dropRoots(0)
		return s
	}
	t.Run("barrier", func(t *testing.T) {
		r, l := sealedRuntime(t)
		s := store(r, l, true)
		r.Stats.Collections = 0
		for range 2 * stressFullEvery {
			r.collect(true)
		}
		if got := r.m.ReadString(mem.Ref(s.Payload)); got != text {
			t.Fatalf("the string became %q", got)
		}
	})
	t.Run("skipped", func(t *testing.T) {
		r, l := sealedRuntime(t)
		store(r, l, false)
		r.Stats.Collections = 0
		defer func() {
			if v := recover(); v == nil || !strings.Contains(v.(string), "skipped the write barrier") {
				t.Fatalf("a store without the barrier was not reported: %v", v)
			}
		}()
		for range 2 * stressFullEvery {
			r.collect(true)
		}
	})
	t.Run("verified", func(t *testing.T) {
		r, l := sealedRuntime(t)
		r.opts.GCStressVerify = true
		store(r, l, false)
		r.Stats.Collections = 1
		defer func() {
			if v := recover(); v == nil || !strings.Contains(v.(string), "skipped the write barrier") {
				t.Fatalf("the first collection checked did not report a store without the barrier: %v", v)
			}
		}()
		r.collect(true)
	})
}

// Objects the start-up made die by count, with their weak references cleared, as any object's do.
func TestSealedObjectsDie(t *testing.T) {
	const src = "import sys, gc, weakref\nw = weakref.ref(sys.stderr)\nsys.stderr = None\nsys.__stderr__ = None\n" +
		"gc.collect()\nprint(w() is None)\n"
	run := func(stress bool) string {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out progOut
		opts := Options{Out: &out, Host: hostos.Real(), GCStress: stress, GCStressFull: true}
		opts.Config.Flags.NoSite = 1
		r, err := New(art, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		if stress && !r.m.Tenured() {
			t.Fatal("start-up did not seal the heap")
		}
		return out.String()
	}
	if plain, stress := run(false), run(true); plain != stress {
		t.Fatalf("a sealed heap changes what dies: %q, with the heap sealed %q", plain, stress)
	}
}

// A builtin that mutates a sealed container stores into it through the write barrier: a list sealed
// at start-up grows, from machine code and from the interpreter, and keeps what it was given.
func TestSealedKernelStore(t *testing.T) {
	const src = "import sys\ndef grow(p):\n    for i in range(200):\n        p.append(str(i) * 9)\n" +
		"grow(sys.argv)\nprint(''.join(sys.argv[-200:]) == ''.join(str(i) * 9 for i in range(200)))\n"
	for _, noNative := range []bool{false, true} {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out progOut
		opts := Options{Out: &out, Host: hostos.Real(), GCStress: true, GCStressFull: true, NoNative: noNative}
		opts.Config.Flags.NoSite = 1
		r, err := New(art, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("NoNative=%v: %v", noNative, err)
		}
		if got := out.String(); got != "True\n" {
			t.Fatalf("NoNative=%v: %q", noNative, got)
		}
	}
}

// What a sealed list's storage held before it grew is not traced again: the items it named may have
// died, and their cells been freed, since.
func TestSealedStorageReplaced(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	r, l := sealedRuntime(t)
	young, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	r.listSet(l, 0, young)
	r.dropRoots(0)
	old := r.listItems(l)
	for r.listItems(l) == old {
		if err := r.listAppend(l, None); err != nil {
			t.Fatal(err)
		}
	}
	r.listSet(l, 0, None)
	r.deaths()
	for range 2 * stressFullEvery {
		r.collect(true)
	}
}

// A sealed container that dies by count lets go of what it holds: the young list only it held dies
// with it, and a walk of its children sees them.
func TestSealedContainerReleases(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	r, l := sealedRuntime(t)
	young, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	r.listSet(l, 0, young)
	r.dropRoots(0)
	seen := 0
	r.forChildren(l, func(Value) { seen++ })
	if seen != r.listLen(l) {
		t.Fatalf("a walk of the sealed list's children saw %d of its %d items", seen, r.listLen(l))
	}
	for *r.m.CellPrefixWord(l)>>16 != 0 {
		r.decRef(Value{Kind: model.KList, Payload: uint64(l)})
	}
	r.deaths()
	if !r.zzFreed[mem.Ref(young.Payload)] {
		t.Fatal("the young list the dead sealed list held was not let go")
	}
}

// The finalizer list start-up sealed holds the objects added to it later weakly: a young cycle with
// a finalizer still dies, its finalizers run, and the dead entries it leaves are never marked.
func TestSealedWeakListHoldsWeakly(t *testing.T) {
	src := `import gc
class Node:
    count = 0
    def __init__(self):
        self.me = self
        Node.count += 1
    def __del__(self):
        Node.count -= 1
for _ in range(10):
    Node()
gc.collect()
print(Node.count)
for _ in range(3):
    Node()
    gc.collect()
print(Node.count)
`
	got, r := runOptsProgram(t, "weaklist.py", src, Options{GCStress: true, GCStressFull: true}, nil)
	if len(r.sealedWeak) == 0 {
		t.Fatal("start-up sealed no weak list: the test does not reach the sealed one")
	}
	if got != "0\n0\n" {
		t.Fatalf("got %q, want the cycles finalized and collected", got)
	}
}
