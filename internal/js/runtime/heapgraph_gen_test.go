package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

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
