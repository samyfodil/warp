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
	opts := Options{Out: &out, Host: hostos.Real(), GCStress: true}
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
	if err != nil || argv[0] != model.KList {
		t.Fatalf("sys.argv: %v %v", argv, err)
	}
	l := mem.Ref(argv[1])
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
			r.m.WriteSlot(r.listItems(l)+mem.CellHeaderSize+value.ElemSlotsOff, s)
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
		if got := r.m.ReadString(mem.Ref(s[1])); got != text {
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
		opts := Options{Out: &out, Host: hostos.Real(), GCStress: stress}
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
