package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A heap walk allocates nothing: the constructor lookups that name its objects neither count toward
// nor build the lookup of a shape that has none. A build allocated in the walk, which could grow the
// arena between HeapGraph's SaveMarks and RestoreMarks (a panic), or leave the new cell with the mark
// of the free block it took.
//
// Ablate: have graphBuilder.ownData call vm.ownEntry — the walk builds W's lookup.
func TestHeapGraphBuildsNoShapeLookup(t *testing.T) {
	defer SetShapesForTest(true)()
	v := New(mem.New(1<<24, 1<<18))
	defer v.Close()
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	w, err := v.EvalScript(`function W() { this.a = 1; this.b = 2; this.c = 3; this.d = 4; this.e = 5; this.f = 6; this.g = 7; this.h = 8 }
		var ws = []; for (let i = 0; i < 40; i++) ws.push(new W()); ws[0]`)
	if err != nil {
		t.Fatal(err)
	}
	s := v.heap.Shape(w.Ref())
	if s == 0 {
		t.Fatal("W's instances are not shaped")
	}
	if v.readU32(s, value.ShapeLookupOff) != 0 {
		t.Fatal("the program built W's lookup before the walk")
	}
	if _, err := v.HeapGraph(false); err != nil {
		t.Fatal(err)
	}
	if v.readU32(s, value.ShapeLookupOff) != 0 {
		t.Fatal("the walk built W's lookup")
	}
	if got := v.ToString(v.memberForTest(t, w.Ref(), "h")); got != "8" {
		t.Fatalf("ws[0].h = %s", got)
	}
}
