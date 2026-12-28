package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Hidden classes (docs/45): the transition trees and the object's shape word. A shaped object changes
// its layout in one way that keeps a shape, an append, which takes the transition (ShapeAppended).
// Removing the last-added entry rolls back to the parent, and an attribute change of the last-added
// entry re-takes its edge; every other layout change demotes the object to unshaped (ShapeDemote),
// which is always sound: 0 claims nothing.

// Shape is objRef's shape, 0 = unshaped.
func (h *Heap) Shape(objRef uint32) uint32 { return h.ReadU32(objRef, value.ObjShapeOff) }

// ShapeDemote makes objRef unshaped.
func (h *Heap) ShapeDemote(objRef uint32) {
	if h.Shape(objRef) != 0 {
		h.WriteU32(objRef, value.ObjShapeOff, 0)
	}
}

// shapeTable is a heap's shape bookkeeping: its trees, the metadata budget, and the cells that hold
// shape refs weakly; its interned roots are the arena's root table (mem.HdrShapeRoots). The bytes
// across every tree and the limit in force are the machine header's (mem.HdrShapeMeta), where a
// kernel that makes a shape or a table counts it; a tree's shapes are its root's count
// (value.ShapeCountOff) of shapeCellBytes each and its tables the bytes in its root's
// value.ShapeTableBytesOff, which a kernel adds to as well.
type shapeTable struct {
	trees map[uint32]struct{}  // every live root, the ones kernels made once adopted (adoptShapeRoots)
	kept  [][3]uint32          // dropShapeRoots's scratch
	limit uint32               // the budget, 0 = the default (shapeMetaLimit)
	regs  map[uint32]shapeRefs // registered cell -> where its shape refs are
}

// shapeRefs is a registered cell's: its tag and size, checked before every clearing so a freed and
// reused ref is never mistaken for it, and its entries' shape-ref words (none for a TagShapeIC cell,
// whose ways are cleared whole).
type shapeRefs struct {
	tag    uint8
	size   uint32
	stride uint32
	n      uint32
	offs   []uint32
}

// SetShapeMetaLimit sets the VM-wide shape metadata budget in bytes, 0 = the default.
func (h *Heap) SetShapeMetaLimit(n uint32) {
	h.shapes.limit = n
	h.Mem.WriteUint32(mem.HdrShapeMeta+4, h.shapeMetaLimit())
}

// shapeMetaLimit is the budget: value.ShapeMetaBudget, at most an eighth of the arena.
func (h *Heap) shapeMetaLimit() uint32 {
	if h.shapes.limit != 0 {
		return h.shapes.limit
	}
	return uint32(min(uintptr(value.ShapeMetaBudget), h.Mem.Cap()/8))
}

// ShapeMetaUsed is the shape metadata bytes live trees hold.
func (h *Heap) ShapeMetaUsed() uint32 { return h.Mem.ReadUint32(mem.HdrShapeMeta) }

func (h *Heap) setShapeMetaUsed(n uint32) { h.Mem.WriteUint32(mem.HdrShapeMeta, n) }

// ShapeMetaHeld is the bytes the trees in the budget hold by their roots, their tables' and their
// counts' shapes, which ShapeMetaUsed equals.
func (h *Heap) ShapeMetaHeld() uint32 {
	h.adoptShapeRoots()
	var n uint32
	for r := range h.shapes.trees {
		n += h.ReadU32(r, value.ShapeTableBytesOff) + h.ReadU32(r, value.ShapeCountOff)*h.shapeCellBytes()
	}
	return n
}

// shapeCellBytes is what one shape takes of the budget.
func (h *Heap) shapeCellBytes() uint32 {
	return mem.CellTotal(value.ShapeBodySize) + uint32(h.Mem.CellPrefix())
}

// AllocShapeMeta allocates a zeroed metadata cell of tag for shape s's tree (a lookup table, a
// transition table): 0 when the budget is spent or the arena refuses. It never collects and never
// fails a program: the caller does without the metadata.
func (h *Heap) AllocShapeMeta(s uint32, tag uint8, size uint32) uint32 {
	return h.allocShapeMeta(h.ReadU32(s, value.ShapeRootOff), tag, size)
}

// allocShapeMeta allocates for root's tree, or a new root when root is 0. A shape's bytes are its
// root's count's: the caller counts it there.
func (h *Heap) allocShapeMeta(root uint32, tag uint8, size uint32) uint32 {
	total := mem.CellTotal(size) + uint32(h.Mem.CellPrefix())
	limit := h.shapeMetaLimit()
	h.Mem.WriteUint32(mem.HdrShapeMeta+4, limit)
	used := h.ShapeMetaUsed()
	if used+total > limit {
		return 0
	}
	c, err := h.Mem.Alloc(tag, size)
	if err != nil {
		return 0
	}
	if h.shapes.trees == nil {
		h.shapes.trees = map[uint32]struct{}{}
	}
	h.setShapeMetaUsed(used + total)
	switch {
	case root == 0:
		h.shapes.trees[uint32(c)] = struct{}{}
	case tag != value.TagShape:
		h.WriteU32(root, value.ShapeTableBytesOff, h.ReadU32(root, value.ShapeTableBytesOff)+total)
	}
	return uint32(c)
}

// ShapeRootFor is the root of the tree for objects of layout whose prototype is proto, made on the
// first ask and the same while it lives: 0 when the budget is spent or the arena refuses, and the
// object stays unshaped. A root lives while its prototype does (Tracer.MarkShapeRoots), a
// prototype-less one for the VM's life. The roots are the root table's (mem.HdrShapeRoots), where a
// kernel finds them and puts the ones it makes.
func (h *Heap) ShapeRootFor(proto, layout uint32) uint32 {
	r, way := h.shapeRootWay(proto, layout)
	if r != 0 {
		return r
	}
	t := h.shapeRootsRef()
	if way == 0 || (h.ReadU32(t, value.ShapeRootsUsedOff)+1)*4 > h.ReadU32(t, value.ShapeRootsCapOff)*3 {
		if !h.growShapeRoots() {
			return 0
		}
		t = h.shapeRootsRef()
		_, way = h.shapeRootWay(proto, layout)
	}
	r = h.allocShapeMeta(0, value.TagShape, value.ShapeBodySize)
	if r == 0 {
		return 0
	}
	h.WriteU32(r, value.ShapeProtoOff, proto)
	h.WriteU32(r, value.ShapeCountOff, 1)
	h.WriteU32(r, value.ShapeRootOff, r)
	h.WriteU32(r, value.ShapeLayoutOff, layout)
	h.putShapeRoot(t, way, proto, layout, r)
	return r
}

// ShapeRootOf is the root ShapeRootFor made for (proto, layout), 0 for none; it makes none.
func (h *Heap) ShapeRootOf(proto, layout uint32) uint32 {
	r, _ := h.shapeRootWay(proto, layout)
	return r
}

func (h *Heap) shapeRootsRef() uint32 { return h.Mem.ReadUint32(mem.HdrShapeRoots) }

// shapeRootWay is (proto, layout)'s root in the root table, or 0 and the body offset of the way it
// would take; 0 and 0 without a table.
func (h *Heap) shapeRootWay(proto, layout uint32) (root uint32, way int) {
	t := h.shapeRootsRef()
	if t == 0 {
		return 0, 0
	}
	capn := h.ReadU32(t, value.ShapeRootsCapOff)
	for i, n := value.ShapeTransHash(proto, layout, capn), capn; n > 0; i, n = (i+1)&(capn-1), n-1 {
		w := value.ShapeRootsEntriesOff + int(i)*value.ShapeRootsEntrySize
		r := h.ReadU32(t, w+value.ShapeRootsRootOff)
		if r == 0 {
			return 0, w
		}
		if h.ReadU32(t, w) == proto && h.ReadU32(t, w+4) == layout {
			return r, 0
		}
	}
	return 0, 0
}

func (h *Heap) putShapeRoot(t uint32, way int, proto, layout, root uint32) {
	h.WriteU32(t, way, proto)
	h.WriteU32(t, way+4, layout)
	h.WriteU32(t, way+value.ShapeRootsRootOff, root)
	h.WriteU32(t, value.ShapeRootsUsedOff, h.ReadU32(t, value.ShapeRootsUsedOff)+1)
}

// growShapeRoots replaces the root table with a pinned one of twice its ways
// (value.ShapeRootsMinCap for the first) holding its roots; false when the arena refuses.
func (h *Heap) growShapeRoots() bool {
	old := h.shapeRootsRef()
	capn := uint32(value.ShapeRootsMinCap)
	if old != 0 {
		capn = 2 * h.ReadU32(old, value.ShapeRootsCapOff)
	}
	c, err := h.Mem.Alloc(value.TagShapeRoots, value.ShapeRootsEntriesOff+capn*value.ShapeRootsEntrySize)
	if err != nil {
		return false
	}
	h.Mem.Pin(c)
	h.WriteU32(uint32(c), value.ShapeRootsCapOff, capn)
	h.Mem.WriteUint32(mem.HdrShapeRoots, uint32(c))
	if old != 0 {
		h.eachShapeRoot(old, func(proto, layout, root uint32) {
			_, way := h.shapeRootWay(proto, layout)
			h.putShapeRoot(uint32(c), way, proto, layout, root)
		})
		h.Mem.Unpin(mem.Ref(old))
	}
	return true
}

// eachShapeRoot calls f with every way of root table t that holds a root.
func (h *Heap) eachShapeRoot(t uint32, f func(proto, layout, root uint32)) {
	capn := h.ReadU32(t, value.ShapeRootsCapOff)
	for i := range capn {
		w := value.ShapeRootsEntriesOff + int(i)*value.ShapeRootsEntrySize
		if r := h.ReadU32(t, w+value.ShapeRootsRootOff); r != 0 {
			f(h.ReadU32(t, w), h.ReadU32(t, w+4), r)
		}
	}
}

// dropShapeRoots empties the root table of the roots drop names and puts the others back, in place.
func (h *Heap) dropShapeRoots(drop func(proto, root uint32) bool) {
	t := h.shapeRootsRef()
	if t == 0 {
		return
	}
	st := &h.shapes
	st.kept = st.kept[:0]
	h.eachShapeRoot(t, func(proto, layout, root uint32) {
		if !drop(proto, root) {
			st.kept = append(st.kept, [3]uint32{proto, layout, root})
		}
	})
	capn := h.ReadU32(t, value.ShapeRootsCapOff)
	if int(h.ReadU32(t, value.ShapeRootsUsedOff)) == len(st.kept) {
		return
	}
	for off := value.ShapeRootsUsedOff; off < value.ShapeRootsEntriesOff+int(capn)*value.ShapeRootsEntrySize; off += 4 {
		h.WriteU32(t, off, 0)
	}
	for _, k := range st.kept {
		_, way := h.shapeRootWay(k[0], k[1])
		h.putShapeRoot(t, way, k[0], k[1], k[2])
	}
}

// adoptShapeRoots puts in the trees every root a kernel made, which only the root table names.
func (h *Heap) adoptShapeRoots() {
	t := h.shapeRootsRef()
	if t == 0 {
		return
	}
	if h.shapes.trees == nil {
		h.shapes.trees = map[uint32]struct{}{}
	}
	h.eachShapeRoot(t, func(_, _, root uint32) { h.shapes.trees[root] = struct{}{} })
}

// ForgetShapeRoots drops the roots for prototype proto, which is about to be freed outside a sweep (a
// Python class whose count reached zero): a root must never outlive its prototype's ref, which a new
// cell may take. The trees die at the next sweep that does not reach them.
func (h *Heap) ForgetShapeRoots(proto uint32) {
	h.adoptShapeRoots()
	h.dropShapeRoots(func(p, _ uint32) bool { return p == proto })
}

// NewShapeRoot is the root for plain objects whose prototype is proto (ShapeRootFor).
func (h *Heap) NewShapeRoot(proto uint32) (uint32, error) {
	if r := h.ShapeRootFor(proto, value.ShapePlainLayout); r != 0 {
		return r, nil
	}
	return 0, mem.ErrOutOfMemory
}

// Shapeable reports whether the empty object objRef may take root: an object with no internal cell,
// root's direct capacity and prototype, and only the flags a shaped object may carry. A plain root
// takes plain cells only.
func (h *Heap) Shapeable(objRef, root uint32) bool {
	layout := h.ReadU32(root, value.ShapeLayoutOff)
	if layout>>value.ShapeLayoutKindShift == value.ShapeKindPlain && h.ObjInternal(objRef) != 0 {
		return false
	}
	return uint32(h.DirectCap(objRef)) == value.ShapeLayoutCap(layout) &&
		h.ReadU32(objRef, value.ObjFlagsOff)&^value.ShapedObjFlags == 0 &&
		h.ReadU32(objRef, value.ObjProtoOff) == h.ReadU32(root, value.ShapeProtoOff)
}

// ShapeAppended takes objRef's transition for the entry just appended at (cellRef, eOff), which made
// its count newCount. root is the shape an empty object like objRef may take (0 = none): an
// unshaped object takes it with its first entry when Shapeable allows.
func (h *Heap) ShapeAppended(objRef, keyRef, cellRef uint32, eOff int, newCount, root uint32) {
	s := h.Shape(objRef)
	if s == 0 {
		if newCount != 1 || root == 0 || !h.Shapeable(objRef, root) {
			return
		}
		s = root
	} else if h.ReadU32(s, value.ShapeNPropsOff) != newCount-1 {
		h.WriteU32(objRef, value.ObjShapeOff, 0)
		return
	}
	if newCount > value.MaxShapedProps {
		h.WriteU32(objRef, value.ObjShapeOff, 0)
		return
	}
	h.WriteU32(objRef, value.ObjShapeOff, h.ShapeChild(s, keyRef, h.entryAttrs(cellRef, eOff)))
}

// entryAttrs is what an edge records of the entry at (cellRef, eOff).
func (h *Heap) entryAttrs(cellRef uint32, eOff int) uint32 {
	attrs := h.ReadU32(cellRef, eOff+value.PropFlagsOff) & value.ShapeAttrMask
	if attrs&value.PropAccessor == 0 && h.EntryRaw(cellRef, eOff).IsBox() {
		attrs |= value.ShapeAttrShared
	}
	return attrs
}

// shapeRemoved is RemoveEntry's: removing entry index i of an object of count entries rolls back to
// the parent when it is the last-added one, and demotes otherwise.
func (h *Heap) shapeRemoved(objRef, i, count uint32) {
	s := h.Shape(objRef)
	if s == 0 {
		return
	}
	if i+1 == count {
		h.WriteU32(objRef, value.ObjShapeOff, h.ReadU32(s, value.ShapeParentOff))
		return
	}
	h.WriteU32(objRef, value.ObjShapeOff, 0)
}

// ShapeReattr follows an attribute or slot-kind change of objRef's entry at (cellRef, eOff), compared
// with the entry's own edge: unchanged keeps the shape, the last-added entry re-takes its edge from the
// parent, any other demotes.
func (h *Heap) ShapeReattr(objRef, cellRef uint32, eOff int) {
	s := h.Shape(objRef)
	if s == 0 {
		return
	}
	attrs := h.entryAttrs(cellRef, eOff)
	for e := s; e != 0; e = h.ReadU32(e, value.ShapeParentOff) {
		n := h.ReadU32(e, value.ShapeNPropsOff)
		if n == 0 {
			break
		}
		if lc, lo := h.EntryAt(objRef, n-1); lc != cellRef || lo != eOff {
			continue
		}
		switch {
		case h.ReadU32(e, value.ShapeAttrsOff) == attrs:
		case e == s:
			h.WriteU32(objRef, value.ObjShapeOff, h.ShapeChild(h.ReadU32(s, value.ShapeParentOff), h.ReadU32(s, value.ShapeKeyOff), attrs))
		default:
			h.WriteU32(objRef, value.ObjShapeOff, 0)
		}
		return
	}
	h.WriteU32(objRef, value.ObjShapeOff, 0)
}

// ShapeChild is the shape reached from s by appending (key, attrs), made on a miss. 0 when the tree's
// budget is spent, which closes s, or the arena refuses a cell: the caller's object demotes.
func (h *Heap) ShapeChild(s, key, attrs uint32) uint32 {
	t := h.ReadU32(s, value.ShapeTransOff)
	if t != 0 {
		if h.Mem.Cell(mem.Ref(t)).Tag == value.TagShape {
			if h.ReadU32(t, value.ShapeKeyOff) == key && h.ReadU32(t, value.ShapeAttrsOff) == attrs {
				return t
			}
		} else if c := h.shapeTransFind(t, key, attrs); c != 0 {
			return c
		}
	}
	root := h.ReadU32(s, value.ShapeRootOff)
	n := h.ReadU32(root, value.ShapeCountOff)
	if n >= value.ShapeTreeBudget {
		h.WriteU32(s, value.ShapeFlagsOff, h.ReadU32(s, value.ShapeFlagsOff)|value.ShapeClosed)
		return 0
	}
	c := h.allocShapeMeta(root, value.TagShape, value.ShapeBodySize)
	if c == 0 {
		return 0
	}
	layout := h.ReadU32(s, value.ShapeLayoutOff)
	np := h.ReadU32(s, value.ShapeNPropsOff) + 1
	flags := h.ReadU32(s, value.ShapeFlagsOff)&^value.ShapeClosed | h.ShapeEdgeFlags(key, attrs)
	if np == value.MaxShapedProps {
		flags |= value.ShapeClosed
	}
	h.WriteU32(c, value.ShapeParentOff, s)
	h.WriteU32(c, value.ShapeKeyOff, key)
	h.WriteU32(c, value.ShapeAttrsOff, attrs)
	h.WriteU32(c, value.ShapeNPropsOff, np)
	h.WriteU32(c, value.ShapeFlagsOff, flags)
	h.WriteU32(c, value.ShapeProtoOff, h.ReadU32(s, value.ShapeProtoOff))
	h.WriteU32(c, value.ShapeRootOff, root)
	h.WriteU32(c, value.ShapeLayoutOff, layout)
	if np <= value.ShapeLayoutCap(layout) {
		h.WriteU32(c, value.ShapeValueDispOff, value.ShapeDirectValueDisp(np-1))
	}
	if !h.shapeTransAdd(s, t, key, attrs, c) {
		h.setShapeMetaUsed(h.ShapeMetaUsed() - h.shapeCellBytes())
		return 0 // c is unreachable and the next sweep frees it
	}
	h.WriteU32(root, value.ShapeCountOff, n+1)
	return c
}

// ShapeEdgeFlags is the ShapeFlag bits one edge contributes.
func (h *Heap) ShapeEdgeFlags(key, attrs uint32) uint32 {
	var f uint32
	if attrs&value.PropAccessor != 0 {
		f |= value.ShapeHasAccessor
	}
	if attrs&value.PropPrivate != 0 {
		f |= value.ShapeHasPrivate
	}
	if attrs&value.ShapeAttrShared != 0 {
		f |= value.ShapeHasShared
	}
	if h.IsSymbolKey(key) {
		return f | value.ShapeHasSymbol
	}
	if attrs&(value.PropEnumerable|value.PropPrivate) == 0 {
		f |= value.ShapeHasNonEnum
	}
	return f
}

func shapeTransWay(i uint32) int {
	return value.ShapeTransEntriesOff + int(i)*value.ShapeTransEntrySize
}

// shapeTransFind probes table t for (key, attrs); 0 when absent.
func (h *Heap) shapeTransFind(t, key, attrs uint32) uint32 {
	capn := h.ReadU32(t, value.ShapeTransCapOff)
	for i, n := value.ShapeTransHash(key, attrs, capn), uint32(0); n < capn; i, n = (i+1)&(capn-1), n+1 {
		w := shapeTransWay(i)
		k := h.ReadU32(t, w)
		if k == 0 {
			return 0
		}
		if k == key && h.ReadU32(t, w+4) == attrs {
			return h.ReadU32(t, w+8)
		}
	}
	return 0
}

// shapeTransAdd records child c of s under (key, attrs); t is s's trans word. The first child sits in
// the word itself; the second makes a table, which doubles at 3/4 full. False when the arena refused
// the table.
func (h *Heap) shapeTransAdd(s, t, key, attrs, c uint32) bool {
	if t == 0 {
		h.WriteU32(s, value.ShapeTransOff, c)
		return true
	}
	if h.Mem.Cell(mem.Ref(t)).Tag == value.TagShape {
		nt := h.shapeTransNew(s, 4)
		if nt == 0 {
			return false
		}
		h.shapeTransPut(nt, h.ReadU32(t, value.ShapeKeyOff), h.ReadU32(t, value.ShapeAttrsOff), t)
		h.shapeTransPut(nt, key, attrs, c)
		h.WriteU32(s, value.ShapeTransOff, nt)
		return true
	}
	capn, used := h.ReadU32(t, value.ShapeTransCapOff), h.ReadU32(t, value.ShapeTransUsedOff)
	if (used+1)*4 > capn*3 {
		nt := h.shapeTransNew(s, capn*2)
		if nt == 0 {
			return false
		}
		for i := uint32(0); i < capn; i++ {
			w := shapeTransWay(i)
			if k := h.ReadU32(t, w); k != 0 {
				h.shapeTransPut(nt, k, h.ReadU32(t, w+4), h.ReadU32(t, w+8))
			}
		}
		h.WriteU32(s, value.ShapeTransOff, nt)
		t = nt
	}
	h.shapeTransPut(t, key, attrs, c)
	return true
}

// shapeTransNew makes a transition table of capn ways for s's tree.
func (h *Heap) shapeTransNew(s, capn uint32) uint32 {
	t := h.AllocShapeMeta(s, value.TagShapeTrans, uint32(value.ShapeTransEntriesOff)+capn*value.ShapeTransEntrySize)
	if t != 0 {
		h.WriteU32(t, value.ShapeTransCapOff, capn)
	}
	return t
}

// shapeTransPut inserts into a table known to have room.
func (h *Heap) shapeTransPut(t, key, attrs, c uint32) {
	capn := h.ReadU32(t, value.ShapeTransCapOff)
	i := value.ShapeTransHash(key, attrs, capn)
	for h.ReadU32(t, shapeTransWay(i)) != 0 {
		i = (i + 1) & (capn - 1)
	}
	w := shapeTransWay(i)
	h.WriteU32(t, w, key)
	h.WriteU32(t, w+4, attrs)
	h.WriteU32(t, w+8, c)
	h.WriteU32(t, value.ShapeTransUsedOff, h.ReadU32(t, value.ShapeTransUsedOff)+1)
}

// MarkShape marks shape s and, transitions being strong (docs/45 D5), its whole tree: parents up to
// the root and every child down, each edge's key, lookup table and the tree's prototype. A tree lives
// or dies whole. A tenured shape is
// skipped like any tenured cell; one mutated after tenure is re-traced through the remembered set
// (MarkInternalCell).
func (t *Tracer) MarkShape(s uint32) {
	if s == 0 || t.noMark {
		return
	}
	t.shapeBuf = append(t.shapeBuf[:0], s)
	t.drainShapes()
}

func (t *Tracer) drainShapes() {
	for n := len(t.shapeBuf); n > 0; n = len(t.shapeBuf) {
		s := t.shapeBuf[n-1]
		t.shapeBuf = t.shapeBuf[:n-1]
		if t.H.Mem.IsTenured(mem.Ref(s)) || t.Marked(mem.Ref(s)) {
			continue
		}
		t.Mark(mem.Ref(s))
		t.pushShapeRefs(s)
	}
}

func (t *Tracer) pushShapeRefs(s uint32) {
	if p := t.H.ReadU32(s, value.ShapeParentOff); p != 0 {
		t.shapeBuf = append(t.shapeBuf, p)
	}
	if k := t.H.ReadU32(s, value.ShapeKeyOff); t.H.IsSymbolKey(k) {
		t.MarkSymbolRef(k)
	} else if k != 0 {
		t.Mark(mem.Ref(k)) // a private name's key, made by its class's evaluation, is not interned
	}
	if p := t.H.ReadU32(s, value.ShapeProtoOff); p != 0 {
		t.MarkPush(value.NewObject(p))
	}
	if l := t.H.ReadU32(s, value.ShapeLookupOff); l != 0 {
		t.Mark(mem.Ref(l))
	}
	if tr := t.H.ReadU32(s, value.ShapeTransOff); tr != 0 {
		if t.H.Mem.Cell(mem.Ref(tr)).Tag == value.TagShape {
			t.shapeBuf = append(t.shapeBuf, tr)
		} else {
			t.Mark(mem.Ref(tr))
			t.pushTransChildren(tr)
		}
	}
}

func (t *Tracer) pushTransChildren(tr uint32) {
	capn := t.H.ReadU32(tr, value.ShapeTransCapOff)
	for i := uint32(0); i < capn; i++ {
		if c := t.H.ReadU32(tr, shapeTransWay(i)+8); c != 0 {
			t.shapeBuf = append(t.shapeBuf, c)
		}
	}
}

// RegisterShapeRefs records that cell holds shape refs weakly: in each of its n entries of stride
// bytes, the u32 at each of offs (body offsets in the entry) is an inline cache way's shape word (a
// shape, an object's ref or value.ICWayEmpty), and the u32 after it the way's handler. After a mark a
// way naming a dead cell is emptied before the sweep (Tracer.ClearDeadShapes), so a ref a freed shape
// left behind never matches a shape born there later. A cell dying in a sweep is forgotten then; one freed otherwise is unregistered first.
func (h *Heap) RegisterShapeRefs(cell, stride, n uint32, offs ...uint32) {
	if h.shapes.regs == nil {
		h.shapes.regs = map[uint32]shapeRefs{}
	}
	c := h.Mem.Cell(mem.Ref(cell))
	h.shapes.regs[cell] = shapeRefs{tag: c.Tag, size: c.Size, stride: stride, n: n, offs: offs}
}

// UnregisterShapeRefs forgets cell, which is about to be freed outside a sweep.
func (h *Heap) UnregisterShapeRefs(cell uint32) { delete(h.shapes.regs, cell) }

// NewShapeICCell allocates a zeroed, registered TagShapeIC cell of nways ways (value.ShapeICWaySize):
// after a mark, a way naming a dead cell is zeroed whole.
func (h *Heap) NewShapeICCell(nways uint32) (uint32, error) {
	c, err := h.Mem.Alloc(value.TagShapeIC, nways*value.ShapeICWaySize)
	if err != nil {
		return 0, err
	}
	h.RegisterShapeRefs(uint32(c), value.ShapeICWaySize, nways)
	return uint32(c), nil
}

// live reports whether the cell at ref survives the sweep: tenured (immortal), marked or pinned. A word
// past the arena names no cell and counts as live: clearing leaves it alone.
func (t *Tracer) live(ref uint32) bool {
	m := t.H.Mem
	return uintptr(ref) >= m.Cap() || m.IsTenured(mem.Ref(ref)) || m.IsMarked(mem.Ref(ref)) || m.IsPinned(mem.Ref(ref))
}

// markShapeRoots marks the tree of every interned root whose prototype the mark reached, or that has
// none (an ephemeron: a root lives while its prototype does), and reports how many roots are held.
func (t *Tracer) markShapeRoots() int {
	n := 0
	if rt := t.H.shapeRootsRef(); rt != 0 {
		t.H.eachShapeRoot(rt, func(p, _, r uint32) {
			if p != 0 && !t.live(p) {
				return
			}
			n++
			if !t.live(r) {
				t.MarkShape(r)
			}
		})
	}
	return n
}

// MarkShapeRoots runs markShapeRoots to a fixpoint, draining after each round, for a collector that
// does not run MarkEphemerons (which includes it): after the roots are drained, before
// ClearDeadShapes.
func (t *Tracer) MarkShapeRoots() {
	if t.noMark {
		return
	}
	for found := -1; ; {
		n := t.markShapeRoots()
		t.Drain()
		if n == found {
			return
		}
		found = n
	}
}

// ClearDeadShapes runs after the mark, before the sweep: it forgets the roots whose trees died,
// returning their metadata bytes to the budget, and zeroes every registered cell's refs to dead
// shapes, and every shape IC way naming a dead cell, so no inline cache matches a shape born later at
// a freed one's ref. A registered cell that died, or whose ref now holds another cell, is forgotten.
// Every shape is in a tree whose root holds budget bytes and a tree dies whole, so a collection in
// which no tree died has no dead shape, and only drops dead cells. It allocates nothing.
func (t *Tracer) ClearDeadShapes() {
	if t.noMark {
		return
	}
	st := &t.H.shapes
	t.H.adoptShapeRoots()
	died := false
	for r := range st.trees {
		if !t.live(r) {
			t.H.setShapeMetaUsed(t.H.ShapeMetaUsed() - t.H.ReadU32(r, value.ShapeTableBytesOff) - t.H.ReadU32(r, value.ShapeCountOff)*t.H.shapeCellBytes())
			delete(st.trees, r)
			died = true
		}
	}
	if died {
		t.H.dropShapeRoots(func(_, r uint32) bool { return !t.live(r) })
	}
	m := t.H.Mem
	for cell, g := range st.regs {
		if c := m.Cell(mem.Ref(cell)); !t.live(cell) || c.Tag != g.tag || c.Size != g.size {
			delete(st.regs, cell)
			continue
		}
		if !died && g.tag != value.TagShapeIC {
			continue
		}
		if g.tag == value.TagShapeIC {
			t.clearShapeWays(cell, g.n)
			continue
		}
		for i := range g.n {
			for _, off := range g.offs {
				o := int(i*g.stride + off)
				if s := m.ReadU32(mem.Ref(cell), o); s != 0 && s != value.ICWayEmpty && !t.live(s) {
					m.WriteU32(mem.Ref(cell), o, value.ICWayEmpty)
					m.WriteU32(mem.Ref(cell), o+4, 0)
				}
			}
		}
	}
}

// clearShapeWays zeroes each of cell's n ways that names a dead cell: its shape, holder, next shape,
// guard owner, a Python way's aux, or its cached value's cell.
func (t *Tracer) clearShapeWays(cell, n uint32) {
	m := t.H.Mem
	for i := range n {
		w := int(i * value.ShapeICWaySize)
		dead := false
		for _, off := range [...]int{value.ShapeICShapeOff, value.ShapeICHolderOff, value.ShapeICNextOff, value.ShapeICOwnerOff, value.ShapeICAuxOff} {
			if off == value.ShapeICAuxOff && m.ReadU32(mem.Ref(cell), w)&value.ShapeICModeMask < value.ShapeICPyInstRead {
				continue
			}
			if r := m.ReadU32(mem.Ref(cell), w+off); r != 0 && !t.live(r) {
				dead = true
				break
			}
		}
		if !dead {
			v := t.H.ReadCellValue(cell, w+value.ShapeICCachedOff)
			dead = shapeICCachedRef(v) && !t.live(v.Ref())
		}
		if dead {
			for o := 0; o < value.ShapeICWaySize; o += 8 {
				m.WriteU64(mem.Ref(cell), w+o, 0)
			}
		}
	}
}

// shapeICCachedRef reports whether a way's cached value names a cell.
func shapeICCachedRef(v value.Value) bool {
	return v.Ref() != 0 && (v.IsObjectLike() || v.IsString() || v.IsSymbol() || v.IsBigInt() || v.IsBox())
}
