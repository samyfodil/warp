package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const dropValues = `
class O: pass
o = O()
n = 1
x = (n,)
dies = [(n,), {"a": n, "b": [n], 3: (n,)}, [(n,), [n, (n, o)], {"k": (o,)}], (x, x), iter([(n,), (n,)]),
        enumerate([[n]]), {n: n}.items()]
cells = [1, 5, 9, 2, 5, 6, 3]
del x
declines = [(O(),), [(O(),)], {1: (n,), 2: [O()]}, ([n], (n, (n, O())))]
`

// TestDropKernel: the jitcore's PyDrop lets a tuple, a list, a dict, an iterator or a view of one
// reference die with every container of those kinds its death lets go of the last reference to, each
// cell on its free list, where Go's allocator finds it, and counted freed once (a tuple held twice by
// the one dying dies once), and leaves the counts of a tree in which some other object would die as
// it found them.
func TestDropKernel(t *testing.T) {
	r, list := kernelRuntime(t)
	if err := r.Exec("<kernels>", dropValues); err != nil {
		t.Fatal(err)
	}
	held := func(name string) []Value {
		xs := list(name)
		if err := r.Exec("<kernels>", name+".clear()"); err != nil {
			t.Fatal(err)
		}
		return xs
	}
	run := func(v Value) bool {
		r.m.Births()
		_, declined, err := kbuild.Run("PyDrop", r.m.Bytes(), []value.Value{{}, {}, v}, 1)
		if err != nil {
			t.Fatal(err)
		}
		return !declined
	}
	// tree is the counted cells v reaches, v's first.
	tree := func(v Value) []mem.Ref {
		c, _ := counted(v)
		cells := []mem.Ref{c}
		seen := map[mem.Ref]bool{c: true}
		for i := 0; i < len(cells); i++ {
			r.forChildren(cells[i], func(v Value) {
				if k, ok := counted(v); ok && !seen[k] {
					seen[k] = true
					cells = append(cells, k)
				}
			})
		}
		return cells
	}
	words := func(cells []mem.Ref) string {
		var ws []uint64
		for _, c := range cells {
			ws = append(ws, *r.m.CellPrefixWord(c))
		}
		return fmt.Sprint(ws)
	}
	want := list("cells")
	main, _ := r.Main()
	o, err := r.GetAttr(main, "o")
	if err != nil {
		t.Fatal(err)
	}
	r.m.SetInlineFree(true)
	r.m.TakeInlineFreed()
	oCount, _ := r.refCount(o)
	for i, v := range held("dies") {
		if !run(v) {
			t.Fatalf("dies[%d] (kind %#x) declined", i, v.Kind)
		}
		if tag := r.m.Cell(mem.Ref(v.Payload)).Tag; tag != mem.TagFree {
			t.Fatalf("dies[%d]: its cell has tag %d", i, tag)
		}
		if n := r.m.TakeInlineFreed(); uint64(n) != want[i].Payload {
			t.Fatalf("dies[%d]: %d cells counted freed, want %d", i, n, want[i].Payload)
		}
		if i == 0 {
			// Go's next tuple of the size takes the block the kernel put on its class's list.
			again, err := r.newTuple([]Value{Int(1)})
			if err != nil {
				t.Fatal(err)
			}
			if again.Payload != v.Payload {
				t.Fatalf("a tuple after the kernel freed one is at %#x, not in its block at %#x", again.Payload, v.Payload)
			}
		}
	}
	if c, _ := r.refCount(o); c != oCount-2 {
		t.Fatalf("o's count is %d after the deaths, %d before", c, oCount)
	}
	for i, v := range held("declines") {
		cells := tree(v)
		was := words(cells)
		if run(v) {
			t.Fatalf("declines[%d] died", i)
		}
		if got := words(cells); got != was {
			t.Fatalf("declines[%d]: the kernel declined and changed the counts %v to %v", i, was, got)
		}
	}
}
