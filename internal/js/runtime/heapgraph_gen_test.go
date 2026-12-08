package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// A heap walk while an incremental mark is under way leaves the mark as it was: its marks, and the
// cells it scheduled for its steps, which the walk's drain would take. The mark's final pause is
// checked (verifyMarking), and the sweep poisons what it frees.
//
// Ablate: drop HeapGraph's SetAside — the walk takes the mark's work, and the final pause finds cells
// the roots reach unmarked.
func TestHeapGraphDuringIncrementalMark(t *testing.T) {
	defer SetIncrementalForTest(true, true)()
	defer mem.SetMarkPacingForTest(2<<10, 512)()
	for _, gen := range []bool{false, true} {
		restore := SetGenerationalForTest(gen, gen)
		v := New(mem.New(64<<20, 1<<20))
		restore()
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.EvalScript(`class Tracked {}; var kept = []; for (let i = 0; i < 2000; i++) kept.push({t: new Tracked(), o: {i}});`); err != nil {
			t.Fatal(err)
		}
		proto, err := v.EvalScript(`Tracked.prototype`)
		if err != nil {
			t.Fatal(err)
		}
		if !v.beginMarking() || v.markStep() {
			t.Fatalf("gen %v: the mark left no work for the walk to take", gen)
		}
		found, err := v.QueryObjects(proto)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 2000 {
			t.Fatalf("gen %v: the walk found %d objects of Tracked, want 2000", gen, len(found))
		}
		if err := finishMark(v); err != nil {
			t.Fatalf("gen %v: %v", gen, err)
		}
		got, err := v.EvalScript(`kept.every((e, i) => e.t instanceof Tracked && e.o.i === i)`)
		if err != nil {
			t.Fatal(err)
		}
		if s := v.ToString(got); s != "true" {
			t.Fatalf("gen %v: the objects the mark kept read %s", gen, s)
		}
		v.Close()
	}
}

// finishMark steps the mark under way to its final pause, and returns what the pause's check found.
func finishMark(v *VM) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	v.mem.SetGCStress(true)
	defer v.mem.SetGCStress(false)
	for v.mem.Marking() {
		v.collect()
	}
	return nil
}

// A heap walk (HeapGraph, QueryObjects) marks what it visits with the collector's marks, which in
// generational mode are the old cells: it finds the objects a collection made old, and leaves them
// old.
//
// Ablate: drop the SaveMarks and RestoreMarks around HeapGraph's walk, ending it with ClearMarks —
// the object made old is not found, and its old bit no longer matches its mark.
func TestHeapGraphKeepsGenerations(t *testing.T) {
	v := New(mem.New(64<<20, 1<<20), WithGenerational())
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.EvalScript(`class Tracked {}; var kept = [new Tracked(), new Tracked()];`); err != nil {
		t.Fatal(err)
	}
	forceCollect(v)
	proto, err := v.EvalScript(`Tracked.prototype`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		found, err := v.QueryObjects(proto)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 2 {
			t.Fatalf("walk %d found %d objects of Tracked, want 2", i, len(found))
		}
		if c, bad := v.mem.OldFlagMismatch(); bad {
			t.Fatalf("after walk %d, cell %d's old bit is not its mark", i, c)
		}
	}
}
