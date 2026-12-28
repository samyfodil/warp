package heap

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func newShapeHeap(t *testing.T, capBytes int) (*Heap, *Tracer) {
	t.Helper()
	h := &Heap{Mem: mem.New(capBytes, 1<<12)}
	return h, &Tracer{H: h}
}

// collect runs a collection that reaches roots (and pinned cells), as the VM's does.
func collect(h *Heap, tr *Tracer, roots ...uint32) {
	h.Mem.BeginCollection()
	for _, r := range roots {
		if r != 0 {
			tr.MarkReachable(value.NewObject(r))
		}
	}
	tr.MarkEphemerons()
	tr.ClearDeadWeak()
	h.Mem.Sweep()
}

func mustObj(t *testing.T, h *Heap, entries int, proto uint32) uint32 {
	t.Helper()
	o, err := h.NewObject(uint32(value.ObjEntriesOff+entries*value.PropEntrySize), proto)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func mustKey(t *testing.T, h *Heap, name string) uint32 {
	t.Helper()
	k, err := h.InternPropKey(name)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

const dataAttrs = value.PropWritable | value.PropEnumerable | value.PropConfigurable

func TestShapeDirectValueDisp(t *testing.T) {
	if got, want := value.ShapeDirectValueDisp(3), uint32(mem.CellHeaderSize+value.ObjEntriesOff+3*value.PropEntrySize+value.PropValueOff); got != want {
		t.Fatalf("ShapeDirectValueDisp(3) = %d, want %d", got, want)
	}
	if value.ShapePlainLayout != value.ShapeLayout(value.ShapeKindPlain, value.DirectProps) {
		t.Fatal("ShapePlainLayout disagrees with ShapeLayout")
	}
}

// The root table grows past its 3/4 and keeps every root through it, a forgotten prototype's roots
// leave it and the others stay found, and a root only the table names, as a kernel puts it, is in
// the budget's accounting (ShapeMetaHeld) and gives its bytes back when it dies.
func TestShapeRootTable(t *testing.T) {
	h, tr := newShapeHeap(t, 1<<20)
	before := h.ShapeMetaUsed()
	var protos, roots []uint32
	for range 3 * value.ShapeRootsMinCap {
		p := mustObj(t, h, value.DirectProps, 0)
		protos, roots = append(protos, p), append(roots, h.ShapeRootFor(p, value.ShapePlainLayout))
	}
	if c := h.ReadU32(h.shapeRootsRef(), value.ShapeRootsCapOff); c != 4*value.ShapeRootsMinCap {
		t.Fatalf("table of %d ways for %d roots", c, len(roots))
	}
	for i, p := range protos {
		if roots[i] == 0 || h.ShapeRootOf(p, value.ShapePlainLayout) != roots[i] {
			t.Fatalf("root %d lost across the growth", i)
		}
	}
	for i := 0; i < len(protos); i += 2 {
		h.ForgetShapeRoots(protos[i])
	}
	for i, p := range protos {
		if got := h.ShapeRootOf(p, value.ShapePlainLayout); (i%2 == 0) != (got == 0) {
			t.Fatalf("root %d after forgetting the even ones: %d", i, got)
		}
	}

	p := mustObj(t, h, value.DirectProps, 0)
	r, err := h.Mem.Alloc(value.TagShape, value.ShapeBodySize)
	if err != nil {
		t.Fatal(err)
	}
	h.WriteU32(uint32(r), value.ShapeProtoOff, p)
	h.WriteU32(uint32(r), value.ShapeCountOff, 1)
	h.WriteU32(uint32(r), value.ShapeRootOff, uint32(r))
	h.WriteU32(uint32(r), value.ShapeLayoutOff, value.ShapePlainLayout)
	h.setShapeMetaUsed(h.ShapeMetaUsed() + h.shapeCellBytes())
	_, way := h.shapeRootWay(p, value.ShapePlainLayout)
	h.putShapeRoot(h.shapeRootsRef(), way, p, value.ShapePlainLayout, uint32(r))
	if h.ShapeRootFor(p, value.ShapePlainLayout) != uint32(r) || h.ShapeMetaHeld() != h.ShapeMetaUsed() {
		t.Fatalf("a table-only root: found %d, held %d of %d", h.ShapeRootOf(p, value.ShapePlainLayout), h.ShapeMetaHeld(), h.ShapeMetaUsed())
	}
	collect(h, tr)
	if h.ShapeMetaUsed() != before || h.ShapeRootOf(p, value.ShapePlainLayout) != 0 {
		t.Fatalf("after every prototype died: budget %d, want %d", h.ShapeMetaUsed(), before)
	}
}

// A root is interned per (prototype, layout), and its tree records the layout and the direct value
// displacement of each edge's entry up to the capacity.
func TestShapeRootsAndLayout(t *testing.T) {
	h, _ := newShapeHeap(t, 1<<20)
	proto := mustObj(t, h, value.DirectProps, 0)
	lit3 := value.ShapeLayout(value.ShapeKindPlain, 3)
	r := h.ShapeRootFor(proto, value.ShapePlainLayout)
	r3 := h.ShapeRootFor(proto, lit3)
	if r == 0 || r3 == 0 || r == r3 || h.ShapeRootFor(proto, value.ShapePlainLayout) != r {
		t.Fatalf("roots %d %d: want two distinct interned roots", r, r3)
	}
	if nr, err := h.NewShapeRoot(proto); err != nil || nr != r {
		t.Fatalf("NewShapeRoot = %d %v, want the interned %d", nr, err, r)
	}
	if h.ReadU32(r3, value.ShapeRootOff) != r3 || h.ReadU32(r3, value.ShapeLayoutOff) != lit3 {
		t.Fatal("a root names itself and its layout")
	}
	s := r3
	for i := uint32(0); i < 5; i++ {
		s = h.ShapeChild(s, mustKey(t, h, string(rune('a'+i))), dataAttrs)
		if s == 0 {
			t.Fatal("ShapeChild refused")
		}
		want := uint32(0)
		if i < 3 {
			want = value.ShapeDirectValueDisp(i)
		}
		if got := h.ReadU32(s, value.ShapeValueDispOff); got != want {
			t.Fatalf("edge %d: value displacement %d, want %d", i, got, want)
		}
		if h.ReadU32(s, value.ShapeRootOff) != r3 || h.ReadU32(s, value.ShapeLayoutOff) != lit3 {
			t.Fatalf("edge %d does not carry its tree's root and layout", i)
		}
	}

	plain := mustObj(t, h, value.DirectProps, proto)
	small := mustObj(t, h, 3, proto)
	other := mustObj(t, h, value.DirectProps, 0)
	if !h.Shapeable(plain, r) || h.Shapeable(plain, r3) || !h.Shapeable(small, r3) || h.Shapeable(small, r) || h.Shapeable(other, r) {
		t.Fatal("Shapeable must match the capacity and the prototype of the root")
	}
}

// A tree lives while its prototype does, whether or not any object has its shapes, and dies with it:
// the root is forgotten and its bytes return to the budget.
func TestShapeTreeLifetime(t *testing.T) {
	h, tr := newShapeHeap(t, 1<<20)
	proto := mustObj(t, h, value.DirectProps, 0)
	kx, ky, kz := mustKey(t, h, "x"), mustKey(t, h, "y"), mustKey(t, h, "z")
	before := h.ShapeMetaUsed()
	r := h.ShapeRootFor(proto, value.ShapePlainLayout)
	sx := h.ShapeChild(r, kx, dataAttrs)
	sy := h.ShapeChild(sx, ky, dataAttrs)
	h.ShapeChild(sx, kz, dataAttrs) // a second child: a transition table
	used := h.ShapeMetaUsed()
	if sy == 0 || used <= before {
		t.Fatalf("tree not made: %d bytes", used)
	}

	collect(h, tr, proto)
	if h.ShapeRootFor(proto, value.ShapePlainLayout) != r || h.ShapeChild(r, kx, dataAttrs) != sx || h.ShapeChild(sx, ky, dataAttrs) != sy {
		t.Fatal("a live prototype's tree changed across a collection")
	}
	if h.ShapeMetaUsed() != used {
		t.Fatalf("budget %d, want %d", h.ShapeMetaUsed(), used)
	}

	collect(h, tr)
	if h.ShapeMetaUsed() != before {
		t.Fatalf("a dead tree kept %d bytes of the budget", h.ShapeMetaUsed()-before)
	}
	n := 0
	h.eachShapeRoot(h.shapeRootsRef(), func(_, _, _ uint32) { n++ })
	if n != 0 || len(h.shapes.trees) != 0 {
		t.Fatal("a dead root is still interned")
	}

	// A prototype freed outside a sweep forgets its roots at once.
	p1 := mustObj(t, h, value.DirectProps, 0)
	r1 := h.ShapeRootFor(p1, value.ShapePlainLayout)
	h.ForgetShapeRoots(p1)
	if h.ShapeRootFor(p1, value.ShapePlainLayout) == r1 {
		t.Fatal("ForgetShapeRoots kept the root")
	}
	collect(h, tr)
	if h.ShapeMetaUsed() != before {
		t.Fatal("a forgotten root's tree kept its bytes after it died")
	}

	// An object of the tree keeps it, and its prototype, alive.
	p2 := mustObj(t, h, value.DirectProps, 0)
	r2 := h.ShapeRootFor(p2, value.ShapePlainLayout)
	o := mustObj(t, h, value.DirectProps, p2)
	h.WriteU32(o, value.ObjShapeOff, r2)
	if err := h.AppendProp(o, kx, value.Number(1), dataAttrs); err != nil {
		t.Fatal(err)
	}
	s := h.Shape(o)
	collect(h, tr, o)
	if h.ShapeRootFor(p2, value.ShapePlainLayout) != r2 || h.Shape(o) != s || h.ShapeChild(r2, kx, dataAttrs) != s {
		t.Fatal("an object's tree died under it")
	}
}

// Inline caches hold shapes weakly: a registered cell's way naming a dead shape is emptied with its handler,
// one naming a live shape is kept, and a shape IC way naming any dead cell is zeroed whole.
func TestShapeRefsWeak(t *testing.T) {
	h, tr := newShapeHeap(t, 1<<20)
	kx := mustKey(t, h, "x")
	live := mustObj(t, h, value.DirectProps, 0)
	dead := mustObj(t, h, value.DirectProps, 0)
	sl := h.ShapeChild(h.ShapeRootFor(live, value.ShapePlainLayout), kx, dataAttrs)
	sd := h.ShapeChild(h.ShapeRootFor(dead, value.ShapePlainLayout), kx, dataAttrs)

	ic, err := h.Mem.Alloc(value.TagInlineCache, 2*value.ICEntrySize)
	if err != nil {
		t.Fatal(err)
	}
	cell := uint32(ic)
	h.Mem.Pin(ic)
	const way1 = value.ICWayShapeOff + value.ICWaySize
	h.RegisterShapeRefs(cell, value.ICEntrySize, 2, value.ICWayShapeOff, way1)
	put := func(e, off int, s uint32) {
		h.WriteU32(cell, e*value.ICEntrySize+off, s)
		h.WriteU32(cell, e*value.ICEntrySize+off+4, 77)
	}
	put(0, value.ICWayShapeOff, sl)
	put(0, way1, sd)
	put(1, value.ICWayShapeOff, sd)
	h.WriteU32(cell, value.ICEntrySize+value.ICIndexOff, 5)

	ways, err := h.NewShapeICCell(3)
	if err != nil {
		t.Fatal(err)
	}
	h.Mem.Pin(mem.Ref(ways))
	way := func(i int, s, owner uint32) {
		w := i * value.ShapeICWaySize
		h.WriteU32(ways, w+value.ShapeICModeOff, value.ShapeICOwnRead)
		h.WriteU32(ways, w+value.ShapeICShapeOff, s)
		h.WriteU32(ways, w+value.ShapeICLocOff, value.ShapeDirectValueDisp(0))
		h.WriteU32(ways, w+value.ShapeICOwnerOff, owner)
	}
	way(0, sl, live)
	way(1, sd, 0)
	way(2, sl, dead)

	collect(h, tr, live)
	if h.ReadU32(cell, value.ICWayShapeOff) != sl || h.ReadU32(cell, value.ICWayHandlerOff) != 77 {
		t.Fatal("a live shape's way was cleared")
	}
	for _, off := range []int{way1, value.ICEntrySize + value.ICWayShapeOff} {
		if h.ReadU32(cell, off) != value.ICWayEmpty || h.ReadU32(cell, off+4) != 0 {
			t.Fatalf("a dead shape's way at +%d survived", off)
		}
	}
	if h.ReadU32(cell, value.ICEntrySize+value.ICIndexOff) != 5 {
		t.Fatal("a word that is not a shape ref was cleared")
	}
	if h.ReadU32(ways, value.ShapeICShapeOff) != sl || h.ReadU32(ways, value.ShapeICLocOff) == 0 {
		t.Fatal("a live way was cleared")
	}
	for i := 1; i < 3; i++ {
		for o := 0; o < value.ShapeICWaySize; o += 4 {
			if h.ReadU32(ways, i*value.ShapeICWaySize+o) != 0 {
				t.Fatalf("way %d naming a dead cell survived", i)
			}
		}
	}

	// A registered cell freed and its ref reused by another cell is forgotten, not cleared.
	h.Mem.Unpin(ic)
	collect(h, tr, live)
	if _, ok := h.shapes.regs[cell]; ok {
		t.Fatal("a dead registered cell is still registered")
	}
}

// Every metadata allocation falls back when the budget or the arena refuses, and works again once a
// collection frees room.
func TestShapeMetaRefusals(t *testing.T) {
	h, tr := newShapeHeap(t, 1<<20)
	proto := mustObj(t, h, value.DirectProps, 0)
	kx, ky := mustKey(t, h, "x"), mustKey(t, h, "y")
	h.SetShapeMetaLimit(h.ShapeMetaUsed() + 2*mem.CellTotal(value.ShapeBodySize))
	r := h.ShapeRootFor(proto, value.ShapePlainLayout)
	s := h.ShapeChild(r, kx, dataAttrs)
	if r == 0 || s == 0 {
		t.Fatal("the budget refused what it holds room for")
	}
	if h.ShapeChild(s, ky, dataAttrs) != 0 || h.ShapeRootFor(proto, value.ShapeLayout(value.ShapeKindPlain, 3)) != 0 || h.AllocShapeMeta(s, value.TagShapeLookup, 64) != 0 {
		t.Fatal("a spent budget made metadata")
	}
	collect(h, tr)
	if h.ShapeRootFor(mustObj(t, h, value.DirectProps, 0), value.ShapePlainLayout) == 0 {
		t.Fatal("a dead tree's bytes did not return to the budget")
	}
	h.SetShapeMetaLimit(0)

	// Fill the arena, pinning everything, then ask for metadata.
	var fill []mem.Ref
	for n := uint32(1 << 16); n >= 8; n /= 2 {
		for {
			c, err := h.Mem.Alloc(value.TagInlineCache, n)
			if err != nil {
				break
			}
			h.Mem.Pin(c)
			fill = append(fill, c)
		}
	}
	p2 := mustObjOrZero(h)
	if h.ShapeRootFor(proto, value.ShapeLayout(value.ShapeKindPlain, 5)) != 0 {
		t.Fatal("a full arena made a root")
	}
	if c, err := h.NewShapeICCell(4); err == nil || c != 0 {
		t.Fatal("a full arena made a shape IC cell")
	}
	for _, c := range fill {
		h.Mem.Unpin(c)
	}
	collect(h, tr, proto, p2)
	if h.ShapeRootFor(proto, value.ShapeLayout(value.ShapeKindPlain, 5)) == 0 {
		t.Fatal("no root after the arena freed room")
	}
}

func mustObjOrZero(h *Heap) uint32 {
	o, err := h.NewObject(value.ObjBodySize, 0)
	if err != nil {
		return 0
	}
	return o
}

func TestAppendShapedMatchesAppendProp(t *testing.T) {
	h, _ := newShapeHeap(t, 1<<20)
	proto := mustObj(t, h, value.DirectProps, 0)
	root := h.ShapeRootFor(proto, value.ShapePlainLayout)
	keys := make([]uint32, 6)
	for i := range keys {
		keys[i] = mustKey(t, h, string(rune('a'+i)))
	}
	build := func(n int, last func(o uint32, i int)) uint32 {
		o := mustObj(t, h, value.DirectProps, proto)
		h.WriteU32(o, value.ObjShapeOff, root)
		for i := range n {
			if i == n-1 && last != nil {
				last(o, i)
				continue
			}
			if err := h.AppendProp(o, keys[i], value.Bool(true), dataAttrs); err != nil {
				t.Fatal(err)
			}
		}
		return o
	}
	want := build(6, nil)
	got := build(6, func(o uint32, i int) {
		if err := h.AppendShaped(o, keys[i], value.Bool(true), dataAttrs, h.Shape(want)); err != nil {
			t.Fatal(err)
		}
	})
	if h.Shape(got) == 0 || h.Shape(got) != h.Shape(want) || h.ReadU32(got, value.ObjCountOff) != 6 {
		t.Fatalf("shape %d, count %d: want shape %d, count 6", h.Shape(got), h.ReadU32(got, value.ObjCountOff), h.Shape(want))
	}
	for i := range keys {
		cell, off := h.EntryAt(got, uint32(i))
		if h.ReadU32(cell, off+value.PropNameOff) != keys[i] {
			t.Fatalf("entry %d has the wrong key", i)
		}
	}
}
