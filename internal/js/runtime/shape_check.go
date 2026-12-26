package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The object layout checker (docs/45 §5.3.1). Under a test-only knob it walks the whole heap at every
// collection and panics on the first object whose layout breaks a clause, naming the object and the
// clause:
//
//	H1  a property index is only ever found through the first extension cell, is a TagPropHash, and
//	    exists only at count ≥ heap.PropHashThreshold.
//	H2  count ≥ heap.PropHashThreshold ⇒ an index exists, unless an allocation failure dropped one
//	    (heap.IndexDropped).
//	H3  no extension cell but the first carries ExtHashOff.
//	H4  the index covers every live entry by its exact locator (name, cell, offset), which ownEntry's
//	    "a present index is authoritative for misses" rests on, and every bucket points into the
//	    object's own chain.
//	S1  a shape word names a TagShape cell whose edges run, one per entry, up to a root, each naming
//	    that root and its layout, and each a direct entry's value displacement (0 past the capacity).
//	S2  a shaped object's count is its shape's entries, and none of them is a tombstone.
//	S3  entry i is the key and attributes of edge i (from the root), a shared slot exactly where
//	    the edge says so.
//	S4  a shaped object's prototype is its shape's.
//	S5  a shaped object is a plain object of its tree's capacity, with only the flags ShapedObjFlags
//	    allows.
//	S6  a shape's lookup holds each of its entries once, by its edge's key and index, in a table at
//	    most half full, and a probe for an entry's key finds the first entry of that key.
//	S7  an edge's flags are its parent's and its own entry's (heap.Heap.ShapeEdgeFlags) but for the
//	    closed bit, which an edge of MaxShapedProps entries has.
//	S8  (heap-wide) the shape budget counts the bytes its trees hold, by their roots.

// layoutCheckOn gates the collection hook; only SetLayoutCheckForTest sets it.
var layoutCheckOn bool

// SetLayoutCheckForTest turns the heap-wide layout checker on or off and returns the restore func.
func SetLayoutCheckForTest(on bool) (restore func()) {
	old := layoutCheckOn
	layoutCheckOn = on
	return func() { layoutCheckOn = old }
}

// layoutChecks counts completed heap checks (test-only observability: a test proves the hook fires).
var layoutChecks uint64

// layoutFault is what the checker panics with.
type layoutFault struct {
	Obj            uint32
	Clause, Detail string
}

func (f layoutFault) Error() string {
	return fmt.Sprintf("layout check: object %#x violates %s: %s", f.Obj, f.Clause, f.Detail)
}

// checkLayouts walks every heap cell and verifies the clauses above for each object.
func (vm *VM) checkLayouts() {
	vm.mem.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == value.TagObject {
			vm.checkObjectLayout(uint32(ref))
		}
		return true
	})
	if u, h := vm.heap.ShapeMetaUsed(), vm.heap.ShapeMetaHeld(); u != h {
		panic(layoutFault{0, "S8", fmt.Sprintf("the shape budget counts %d bytes, its trees hold %d", u, h)})
	}
	layoutChecks++
}

// checkObjectLayout runs every per-object clause.
func (vm *VM) checkObjectLayout(obj uint32) {
	fail := func(clause, format string, args ...any) {
		panic(layoutFault{obj, clause, fmt.Sprintf(format, args...)})
	}
	count := vm.readU32(obj, value.ObjCountOff)
	if s := vm.readU32(obj, value.ObjShapeOff); s != 0 {
		vm.checkObjectShape(obj, s, count, fail)
	}
	first := vm.readU32(obj, value.ObjNextOff)
	chain := map[uint32]bool{obj: true}
	for ext := first; ext != 0; ext = vm.readU32(ext, value.ExtNextOff) {
		if chain[ext] {
			fail("H3", "extension chain cycles at %#x", ext)
		}
		chain[ext] = true
		if ext != first && vm.readU32(ext, value.ExtHashOff) != 0 {
			fail("H3", "extension cell %#x (not the first) carries an index %#x", ext, vm.readU32(ext, value.ExtHashOff))
		}
	}
	hashRef := vm.heap.HashRef(obj)
	if hashRef == 0 {
		if count >= heap.PropHashThreshold && !vm.heap.IndexDropped {
			fail("H2", "count %d ≥ %d but no index", count, heap.PropHashThreshold)
		}
		return
	}
	if tag := vm.mem.Cell(mem.Ref(hashRef)).Tag; tag != value.TagPropHash {
		fail("H1", "the index word %#x is a tag-%d cell", hashRef, tag)
	}
	if count < heap.PropHashThreshold {
		fail("H1", "an index at count %d < %d", count, heap.PropHashThreshold)
	}
	capn := vm.readU32(hashRef, value.PHCapOff)
	type loc struct{ cell, off uint32 }
	buckets := make(map[loc]uint32, capn)
	for i := uint32(0); i < capn; i++ {
		bOff := heap.PHBucketOff(i)
		name := vm.readU32(hashRef, bOff+value.PHNameOff)
		if name == 0 {
			continue
		}
		cell := vm.readU32(hashRef, bOff+value.PHCellOff)
		if !chain[cell] {
			fail("H4", "bucket %d (name %#x) points at cell %#x outside the object's chain", i, name, cell)
		}
		buckets[loc{cell, vm.readU32(hashRef, bOff+value.PHEOff)}] = name
	}
	vm.forEachEntry(obj, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if got, ok := buckets[loc{cellRef, uint32(eOff)}]; !ok || got != nameRef {
			fail("H4", "live entry %#x+%d (name %#x) has no bucket (found name %#x)", cellRef, eOff, nameRef, got)
		}
		return true
	})
}

// checkObjectShape runs the shape clauses for obj, whose shape word is s.
func (vm *VM) checkObjectShape(obj, s, count uint32, fail func(clause, format string, args ...any)) {
	var edges []uint32
	for e := s; e != 0; e = vm.readU32(e, value.ShapeParentOff) {
		if uintptr(e)+mem.CellHeaderSize > vm.mem.Cap() || vm.mem.Cell(mem.Ref(e)).Tag != value.TagShape {
			fail("S1", "shape chain reaches %#x, not a shape", e)
		}
		if len(edges) > value.MaxShapedProps {
			fail("S1", "shape chain of %#x is longer than %d", s, value.MaxShapedProps)
		}
		edges = append(edges, e)
	}
	root := edges[len(edges)-1]
	if vm.readU32(root, value.ShapeNPropsOff) != 0 || vm.readU32(root, value.ShapeKeyOff) != 0 {
		fail("S1", "root %#x has %d entries, key %#x", root, vm.readU32(root, value.ShapeNPropsOff), vm.readU32(root, value.ShapeKeyOff))
	}
	n := uint32(len(edges) - 1)
	if vm.readU32(s, value.ShapeNPropsOff) != n {
		fail("S1", "shape %#x claims %d entries over %d edges", s, vm.readU32(s, value.ShapeNPropsOff), n)
	}
	layout := vm.readU32(root, value.ShapeLayoutOff)
	for _, e := range edges {
		disp, i := uint32(0), vm.readU32(e, value.ShapeNPropsOff)
		if i > 0 && i-1 < value.ShapeLayoutCap(layout) {
			disp = value.ShapeDirectValueDisp(i - 1)
		}
		if vm.readU32(e, value.ShapeRootOff) != root || vm.readU32(e, value.ShapeLayoutOff) != layout || vm.readU32(e, value.ShapeValueDispOff) != disp {
			fail("S1", "edge %#x names root %#x, layout %#x, displacement %d; the chain's root is %#x of layout %#x, displacement %d",
				e, vm.readU32(e, value.ShapeRootOff), vm.readU32(e, value.ShapeLayoutOff), vm.readU32(e, value.ShapeValueDispOff), root, layout, disp)
		}
	}
	if count != n {
		fail("S2", "count %d, shape %#x has %d entries", count, s, n)
	}
	for i := uint32(0); i < n; i++ {
		e := edges[n-1-i]
		cell, off := vm.heap.EntryAt(obj, i)
		flags := vm.readU32(cell, off+value.PropFlagsOff)
		if flags&value.PropDeleted != 0 {
			fail("S2", "entry %d is a tombstone", i)
		}
		name, key := vm.readU32(cell, off+value.PropNameOff), vm.readU32(e, value.ShapeKeyOff)
		attrs := flags & value.ShapeAttrMask
		if flags&value.PropAccessor == 0 && vm.entryRaw(cell, off).IsBox() {
			attrs |= value.ShapeAttrShared
		}
		if name != key || attrs != vm.readU32(e, value.ShapeAttrsOff) {
			fail("S3", "entry %d is (%#x, %#x), edge %#x says (%#x, %#x)", i, name, attrs, e, key, vm.readU32(e, value.ShapeAttrsOff))
		}
	}
	for i, e := range edges[:n] {
		f, pf := vm.readU32(e, value.ShapeFlagsOff), vm.readU32(edges[i+1], value.ShapeFlagsOff)
		want := pf&^value.ShapeClosed | vm.heap.ShapeEdgeFlags(vm.readU32(e, value.ShapeKeyOff), vm.readU32(e, value.ShapeAttrsOff))
		if f&^value.ShapeClosed != want || vm.readU32(e, value.ShapeNPropsOff) == value.MaxShapedProps && f&value.ShapeClosed == 0 {
			fail("S7", "edge %#x has flags %#x, its parent %#x and its entry give %#x", e, f, pf, want)
		}
	}
	vm.checkShapeLookup(obj, s, edges, fail)
	if p, sp := vm.readU32(obj, value.ObjProtoOff), vm.readU32(s, value.ShapeProtoOff); p != sp {
		fail("S4", "prototype %#x, shape %#x says %#x", p, s, sp)
	}
	if f := vm.readU32(obj, value.ObjFlagsOff); f&^value.ShapedObjFlags != 0 || vm.objInternal(obj) != 0 ||
		layout>>value.ShapeLayoutKindShift != value.ShapeKindPlain || uint32(vm.heap.DirectCap(obj)) != value.ShapeLayoutCap(layout) {
		fail("S5", "flags %#x, internal %#x, %d direct entries, tree layout %#x", f, vm.objInternal(obj), vm.heap.DirectCap(obj), layout)
	}
}

// checkShapeLookup runs S6 for obj, whose shape s has edges (s first, the root last).
func (vm *VM) checkShapeLookup(obj, s uint32, edges []uint32, fail func(clause, format string, args ...any)) {
	capn, n, way := vm.heap.ShapeLookupOf(s)
	if capn == 0 {
		return
	}
	np := uint32(len(edges) - 1)
	if n != np || capn&(capn-1) != 0 || capn < 2*n {
		fail("S6", "shape %#x's lookup holds %d of %d entries in %d ways", s, n, np, capn)
	}
	seen := make([]bool, n)
	used := uint32(0)
	for i := uint32(0); i < capn; i++ {
		key, idx := way(i)
		if key == 0 {
			continue
		}
		used++
		if idx >= n || seen[idx] || vm.readU32(edges[np-1-idx], value.ShapeKeyOff) != key {
			fail("S6", "shape %#x's lookup way %d names entry %d under key %#x", s, i, idx, key)
		}
		seen[idx] = true
	}
	if used != n {
		fail("S6", "shape %#x's lookup holds %d ways for %d entries", s, used, n)
	}
	for i := uint32(0); i < n; i++ {
		key := vm.readU32(edges[np-1-i], value.ShapeKeyOff)
		first := i
		for j := uint32(0); j < i; j++ {
			if vm.readU32(edges[np-1-j], value.ShapeKeyOff) == key {
				first = j
				break
			}
		}
		wc, wo := vm.heap.EntryAt(obj, first)
		cell, off, _, found, known := vm.heap.ShapeLookupFind(obj, s, key, 0)
		if !known || !found || cell != wc || off != wo {
			fail("S6", "shape %#x's lookup of entry %d's key %#x finds %#x+%d (found %v), not entry %d", s, i, key, cell, off, found, first)
		}
	}
}
