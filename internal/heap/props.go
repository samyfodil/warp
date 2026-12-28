package heap

import (
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Object property storage (the object heap layout in internal/value): entries, extension blocks,
// value boxes and the property-name hash index.

func (h *Heap) ReadCellValue(cellRef uint32, off int) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(cellRef) + mem.CellHeaderSize + mem.Ref(off)))
}

func (h *Heap) WriteCellValue(cellRef uint32, off int, v value.Value) {
	h.Mem.Barrier(mem.Ref(cellRef)) // a value stored into a tenured cell (entry/table slot) must re-trace it
	at := mem.Ref(cellRef) + mem.CellHeaderSize + mem.Ref(off)
	if h.Count != nil {
		h.Count(value.FromPair(h.Mem.ReadSlot(at)), v)
	}
	h.Mem.WriteSlot(at, v.Pair())
}

// WriteWeakValue stores v into a slot that holds it weakly (a weak reference's target): Count does
// not see it.
func (h *Heap) WriteWeakValue(cellRef uint32, off int, v value.Value) {
	h.Mem.Barrier(mem.Ref(cellRef))
	h.Mem.WriteSlot(mem.Ref(cellRef)+mem.CellHeaderSize+mem.Ref(off), v.Pair())
}

// readBox / writeBox read and write the tagged Value stored in a value-box cell. The box
// body is one slot at the cell body start (boxRef + CellHeaderSize).
func (h *Heap) ReadBox(boxRef uint32) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(boxRef) + mem.CellHeaderSize))
}

func (h *Heap) WriteBox(boxRef uint32, v value.Value) {
	// A ref of 0 is never a box (it is what .Ref() yields for a non-reference value, i.e. a compiler
	// slot bug). Writing anyway lands on arena offset HdrStackSP and silently corrupts the VM header.
	if boxRef == 0 {
		panic("writeBox: null box ref (compiler slot bug — see OpSetBox emit sites)")
	}
	h.Mem.Barrier(mem.Ref(boxRef)) // a tenured box (a pre-tenure declared global) may now hold a young value
	at := mem.Ref(boxRef) + mem.CellHeaderSize
	if h.Count != nil {
		h.Count(value.FromPair(h.Mem.ReadSlot(at)), v)
	}
	h.Mem.WriteSlot(at, v.Pair())
}

// FuncObjCellTotal is the mem.Alloc cell size of a function object, ExoObjCellTotal an exotic
// object's born with one direct slot, and PlainObjCellTotal a plain object's. DirectCap tells the
// common sizes apart with compares, with no division on the append/scan hot path.
const (
	FuncObjCellTotal = (mem.CellHeaderSize + value.FuncObjBodySize + 7) &^ 7
	// LazyFuncObjCellTotal is the cell size of a function born with its length and name deferred
	// (value.FuncFlagLazyMeta), the size of an exotic object's, of the same one direct entry.
	LazyFuncObjCellTotal = (mem.CellHeaderSize + value.LazyFuncObjBodySize + 7) &^ 7
	ExoObjCellTotal      = (mem.CellHeaderSize + value.ExoObjBodySize + 7) &^ 7
	PlainObjCellTotal    = (mem.CellHeaderSize + value.ObjBodySize + 7) &^ 7
)

// directCap returns the number of inline (direct-block) entry slots of an object cell, recovered
// from its header Size: a plain object cell reports DirectProps (8), a function object cell reports
// FuncDirectProps (3), an exotic object cell ExoDirectProps (1), and an exact-fit literal cell (a
// template range of 9..16 keys) the number of entries its body holds. Every direct-block reader uses this instead of the DirectProps constant so
// the cell sizes coexist. Ext cells are fixed ExtProps and never pass through here.
// mem.Alloc returns exactly the size asked for (a remainder below a header is never absorbed: sizes
// are multiples of 8), so the body is exactly ObjEntriesOff + cap entries.
func (h *Heap) DirectCap(objRef uint32) int {
	switch size := h.Mem.Cell(mem.Ref(objRef)).Size; size {
	case PlainObjCellTotal:
		return value.DirectProps
	case FuncObjCellTotal:
		return value.FuncDirectProps
	case ExoObjCellTotal:
		return value.ExoDirectProps
	default:
		return (int(size) - mem.CellHeaderSize - value.ObjEntriesOff) / value.PropEntrySize
	}
}

// entryRaw reads a property entry's stored value VERBATIM: a plain data value, the internal
// KindBox{boxRef} of a shared (aliased) slot, or {0, accessorCellRef} for a PropAccessor entry
// (interpretation of the latter is flag-driven).
func (h *Heap) EntryRaw(cellRef uint32, eOff int) value.Value {
	return h.ReadCellValue(cellRef, eOff+value.PropValueOff)
}

// entryValue reads a DATA entry's value, indirecting through a shared box. Callers gate accessor
// entries on PropAccessor first (an accessor's raw value is not a data value).
func (h *Heap) EntryValue(cellRef uint32, eOff int) value.Value {
	v := h.EntryRaw(cellRef, eOff)
	if v.IsBox() {
		return h.ReadBox(v.Ref())
	}
	return v
}

// entryPayload returns the entry value's payload word: the TagAccessor cell of a PropAccessor
// entry, or the box ref of a shared slot. Callers gate on flags / IsBox.
func (h *Heap) EntryPayload(cellRef uint32, eOff int) uint32 {
	return uint32(h.EntryRaw(cellRef, eOff).Payload)
}

// EntryIndex is the logical index of the entry at (cellRef, eOff) in objRef's chain, EntryAt's
// inverse.
func (h *Heap) EntryIndex(objRef, cellRef uint32, eOff int) uint32 {
	if cellRef == objRef {
		return uint32((eOff - value.ObjEntriesOff) / value.PropEntrySize)
	}
	i := uint32(h.DirectCap(objRef))
	for c := h.ReadU32(objRef, value.ObjNextOff); c != 0 && c != cellRef; c = h.ReadU32(c, value.ExtNextOff) {
		i += value.ExtProps
	}
	return i + uint32((eOff-value.ExtEntriesOff)/value.PropEntrySize)
}

// allocBox allocates a value-box cell holding v and returns its ref.
func (h *Heap) AllocBox(v value.Value) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagValueBox, value.BoxBodySize)
	if err != nil {
		return 0, err
	}
	h.WriteBox(ref, v)
	return ref, nil
}

// forEachEntry visits every live property entry of the object at objRef, walking the direct
// entries then the extension chain, stopping early if fn returns false. fn receives the entry's
// location (cellRef, body offset) — value/flags reads go through entryValue/entryRaw/readU32.
func (h *Heap) ForEachEntry(objRef uint32, fn func(cellRef uint32, eOff int, nameRef uint32) bool) {
	count := h.ReadU32(objRef, value.ObjCountOff)
	cellRef := objRef
	entriesOff := value.ObjEntriesOff
	// Direct-block capacity (8 plain, 3 function, 1 exotic); ext blocks are ExtProps. When count fits
	// the smallest capacity the value is immaterial (min(perBlock,count)==count either way), so skip
	// the Size probe.
	perBlock := value.DirectProps
	if count > uint32(value.MinDirectProps) {
		perBlock = h.DirectCap(objRef)
	}
	nextOff := value.ObjNextOff
	seen := uint32(0)
	for cellRef != 0 && seen < count {
		n := perBlock
		if rem := count - seen; rem < uint32(n) {
			n = int(rem)
		}
		for j := 0; j < n; j++ {
			eOff := entriesOff + j*value.PropEntrySize
			if h.ReadU32(cellRef, eOff+value.PropFlagsOff)&value.PropDeleted != 0 {
				continue // a tombstoned entry (deleteProp on an indexed object) is not a property
			}
			if !fn(cellRef, eOff, h.ReadU32(cellRef, eOff+value.PropNameOff)) {
				return
			}
		}
		seen += uint32(n)
		cellRef = h.ReadU32(cellRef, nextOff)
		entriesOff = value.ExtEntriesOff
		perBlock = value.ExtProps
		nextOff = value.ExtNextOff
	}
}

// EntryAt locates the entry at logical index i below the entry cursor (tombstones included, so an
// index is stable while nothing is appended or removed).
func (h *Heap) EntryAt(objRef, i uint32) (cellRef uint32, eOff int) {
	if d := uint32(h.DirectCap(objRef)); i < d {
		return objRef, value.ObjEntriesOff + int(i)*value.PropEntrySize
	} else {
		i -= d
	}
	cellRef = h.ReadU32(objRef, value.ObjNextOff)
	for ; i >= value.ExtProps; i -= value.ExtProps {
		cellRef = h.ReadU32(cellRef, value.ExtNextOff)
	}
	return cellRef, value.ExtEntriesOff + int(i)*value.PropEntrySize
}

// appendSlot returns the cell ref and body offset of the entry at logical index idx,
// allocating and linking extension cells as needed to reach it. Sequential appends grow
// the chain one block at a time; the object ref never changes.
func (h *Heap) AppendSlot(objRef, idx uint32) (cellRef uint32, eOff int, err error) {
	if h.ChainLinkAppended != nil && h.ReadU32(objRef, value.ObjFlagsOff)&value.ObjAppendProto != 0 {
		h.ChainLinkAppended(objRef)
	}
	// idx below the smallest capacity is a direct slot in every cell size: the first append skips
	// the Size probe.
	if idx < uint32(value.MinDirectProps) {
		return objRef, value.ObjEntriesOff + int(idx)*value.PropEntrySize, nil
	}
	directCap := uint32(h.DirectCap(objRef)) // 8 plain, 3 function, 1 exotic; the direct/ext boundary
	if idx < directCap {
		return objRef, value.ObjEntriesOff + int(idx)*value.PropEntrySize, nil
	}
	j := idx - directCap
	blockIdx := j / uint32(value.ExtProps)
	slot := j % uint32(value.ExtProps)

	// Append-tail memo: consecutive appends to one object hit the same block (or its successor),
	// so remembering the last block ref makes bulk construction O(1) per append instead of an
	// O(count/ExtProps) head walk per append (O(n²) for a large JSON.parse / Object.assign).
	if h.appendMemoObj == objRef && h.appendMemoGen == h.Mem.SweepGen() {
		if blockIdx == h.appendMemoIdx {
			return h.appendMemoRef, value.ExtEntriesOff + int(slot)*value.PropEntrySize, nil
		}
		if blockIdx == h.appendMemoIdx+1 {
			next := h.ReadU32(h.appendMemoRef, value.ExtNextOff)
			if next == 0 {
				ext, aerr := h.Mem.Alloc(value.TagPropExt, value.ExtBodySize)
				if aerr != nil {
					return 0, 0, aerr
				}
				h.WriteU32(h.appendMemoRef, value.ExtNextOff, ext)
				next = ext
			}
			h.appendMemoRef, h.appendMemoIdx = next, blockIdx
			h.appendMemoGen = h.Mem.SweepGen() // Alloc cannot Sweep, but keep the tag fresh
			return next, value.ExtEntriesOff + int(slot)*value.PropEntrySize, nil
		}
		// A non-adjacent block (interleaved objects, or an append after deletes): fall to the walk.
	}
	cellRef = objRef
	nextOff := value.ObjNextOff
	for b := uint32(0); b <= blockIdx; b++ {
		next := h.ReadU32(cellRef, nextOff)
		if next == 0 {
			ext, aerr := h.Mem.Alloc(value.TagPropExt, value.ExtBodySize)
			if aerr != nil {
				return 0, 0, aerr
			}
			h.WriteU32(cellRef, nextOff, ext)
			next = ext
		}
		cellRef = next
		nextOff = value.ExtNextOff
	}
	h.appendMemoObj, h.appendMemoRef, h.appendMemoIdx, h.appendMemoGen = objRef, cellRef, blockIdx, h.Mem.SweepGen()
	return cellRef, value.ExtEntriesOff + int(slot)*value.PropEntrySize, nil
}

// ForgetNames clears a plain object's summary of its own names (value.ObjNamesShift): what every path
// that lowers the object's count or renames its entries does, since a later append could bring the count
// back to the one the summary was taken at.
func (h *Heap) ForgetNames(objRef uint32) {
	if h.ReadU32(objRef, value.ObjInternalOff) != 0 {
		return
	}
	if f := h.ReadU32(objRef, value.ObjFlagsOff); f&value.ObjNamesMask != 0 {
		h.WriteU32(objRef, value.ObjFlagsOff, f&^value.ObjNamesMask)
	}
}

// compactEntries rewrites an object's LIVE entries densely from slot 0 (original order, tombstones
// dropped), sets the entry cursor to the live count, and rebuilds — or, below threshold, drops —
// the property index. O(count); runs when tombstones reach half the slots (or on a delete that
// cannot shift). The chain's blocks are reused in place; freed tail blocks stay linked for reuse.
func (h *Heap) CompactEntries(objRef uint32) {
	h.rewriteEntries(objRef, h.liveEntries(objRef))
	h.ShapeDemote(objRef)
}

// ReorderEntries rewrites objRef's live entries as CompactEntries does, with those named in order
// first, in its order, and the rest after them in the order they had. A shaped object takes the
// shape of its new order from its tree's root.
func (h *Heap) ReorderEntries(objRef uint32, order []uint32) {
	var root uint32
	if s := h.Shape(objRef); s != 0 {
		root = h.ReadU32(s, value.ShapeRootOff)
	}
	b := &h.reorder
	b.live = h.appendLiveEntries(b.live[:0], objRef)
	b.taken = slices.Grow(b.taken[:0], len(b.live))[:len(b.live)]
	clear(b.taken)
	sorted := b.sorted[:0]
	for _, name := range order {
		for i, e := range b.live {
			if e.name == name && !b.taken[i] {
				sorted, b.taken[i] = append(sorted, e), true
				break
			}
		}
	}
	for i, e := range b.live {
		if !b.taken[i] {
			sorted = append(sorted, e)
		}
	}
	b.sorted = sorted
	if slices.Equal(sorted, b.live) {
		return
	}
	h.rewriteEntries(objRef, sorted)
	h.ShapeDemote(objRef)
	if root == 0 {
		return
	}
	s := root
	h.ForEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		s = h.ShapeChild(s, nameRef, h.entryAttrs(cellRef, eOff))
		return s != 0
	})
	h.WriteU32(objRef, value.ObjShapeOff, s)
}

type liveEntry struct {
	name, flags uint32
	raw         value.Value
}

type reorderScratch struct {
	live, sorted []liveEntry
	taken        []bool
}

// liveEntries is objRef's entries in order, tombstones left out.
func (h *Heap) liveEntries(objRef uint32) []liveEntry { return h.appendLiveEntries(nil, objRef) }

func (h *Heap) appendLiveEntries(live []liveEntry, objRef uint32) []liveEntry {
	h.ForEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		live = append(live, liveEntry{nameRef, h.ReadU32(cellRef, eOff+value.PropFlagsOff), h.EntryRaw(cellRef, eOff)})
		return true
	})
	return live
}

// rewriteEntries makes live objRef's entries, from slot 0, and rebuilds its property index; the
// caller sets its shape.
func (h *Heap) rewriteEntries(objRef uint32, live []liveEntry) {
	oldCount := h.ReadU32(objRef, value.ObjCountOff)
	// Rewrite positions 0..live-1 walking the block chain directly (every position already exists),
	// then ZERO the vacated tail up to the old count. The zeroing upholds the standalone-block
	// invariant the GC's remembered-set walk relies on (markExtBlockChain): any slot with a non-zero
	// name is a live (or tombstoned) entry with valid refs — never stale bytes past the cursor.
	cellRef, entriesOff, perBlock, nextOff := objRef, value.ObjEntriesOff, h.DirectCap(objRef), value.ObjNextOff
	j := 0
	for i := uint32(0); i < oldCount; i++ {
		if j == perBlock {
			cellRef = h.ReadU32(cellRef, nextOff)
			entriesOff, perBlock, nextOff = value.ExtEntriesOff, value.ExtProps, value.ExtNextOff
			j = 0
		}
		eOff := entriesOff + j*value.PropEntrySize
		if int(i) < len(live) {
			e := live[i]
			h.WriteU32(cellRef, eOff+value.PropNameOff, e.name)
			h.WriteU32(cellRef, eOff+value.PropFlagsOff, e.flags)
			h.WriteCellValue(cellRef, eOff+value.PropValueOff, e.raw)
		} else {
			h.WriteU32(cellRef, eOff+value.PropNameOff, 0)
			h.WriteU32(cellRef, eOff+value.PropFlagsOff, 0)
			h.WriteCellValue(cellRef, eOff+value.PropValueOff, value.Value{})
		}
		j++
	}
	h.WriteU32(objRef, value.ObjCountOff, uint32(len(live)))
	h.ForgetNames(objRef)
	h.ForgetAppendTail() // the cursor moved backward: a memoized tail block index is stale
	h.SetHashRef(objRef, 0)
	if uint32(len(live)) >= PropHashThreshold {
		if h.ObjHashBuild(objRef) != nil { // fresh index (tombstone counter resets with it); OOM leaves it absent
			h.IndexDropped = true
		}
	}
}

const (
	phInitCap = 64 // initial bucket count when an index is first built (power of two); ≥ threshold/0.75
	// PropHashThreshold is the property count at which an object gets an index. Below it a linear scan
	// over the direct block (+ a short extension chain) is cheaper than a hash probe plus the cell.
	PropHashThreshold = 32
)

// phHash maps an interned name ref to its starting bucket (cap is a power of two → mask).
func phHash(nameRef, capn uint32) uint32 { return (nameRef * 2654435761) & (capn - 1) }

func PHBucketOff(i uint32) int { return value.PHBucketsOff + int(i)*value.PHBucketSize }

// objHashLookup probes hashRef for nameRef, returning the entry's (cell, body-offset) location. Only
// ever called with a non-zero hashRef. skipFlags names entry flags that make an otherwise-matching
// bucket invisible to this lookup — ownEntry passes PropPrivate so an ordinary property operation
// steps over an internal slot, ownEntryAny passes 0.
func (h *Heap) ObjHashLookup(hashRef, nameRef, skipFlags uint32) (cellRef uint32, eOff int, found bool) {
	capn := h.ReadU32(hashRef, value.PHCapOff)
	start := phHash(nameRef, capn)
	for i := uint32(0); i < capn; i++ {
		b := (start + i) & (capn - 1)
		bOff := PHBucketOff(b)
		name := h.ReadU32(hashRef, bOff+value.PHNameOff)
		if name == 0 {
			return 0, 0, false // empty bucket terminates the probe: absent
		}
		if name == nameRef {
			cell := h.ReadU32(hashRef, bOff+value.PHCellOff)
			off := int(h.ReadU32(hashRef, bOff+value.PHEOff))
			// Verify against the entry: a tombstoned (or re-added → moved) name leaves this slot
			// stale. A failed verify continues the probe — the re-added live entry sits in a later
			// slot (phPut reuses the stale one when it can, but an interleaved insert may not).
			// A skipFlags hit continues for the same reason: an object can carry BOTH a private
			// slot and an ordinary property under one name ref (script assigning the slot's name
			// creates the public one alongside), and linear probing keeps both in the same run.
			if h.ReadU32(cell, off+value.PropNameOff) == nameRef &&
				h.ReadU32(cell, off+value.PropFlagsOff)&(value.PropDeleted|skipFlags) == 0 {
				return cell, off, true
			}
			continue
		}
	}
	return 0, 0, false // table full of live entries (rehash keeps load < 3/4, so unreached in practice)
}

// phBucketLive reports whether bucket bOff still points at a live entry of the name it records — the
// same verify objHashLookup does on a name match. A bucket that fails it is STALE: deleteProp
// tombstoned its entry, or the name was re-added at a different location.
func (h *Heap) phBucketLive(hashRef uint32, bOff int) bool {
	name := h.ReadU32(hashRef, bOff+value.PHNameOff)
	cell := h.ReadU32(hashRef, bOff+value.PHCellOff)
	off := int(h.ReadU32(hashRef, bOff+value.PHEOff))
	return h.ReadU32(cell, off+value.PropNameOff) == name &&
		h.ReadU32(cell, off+value.PropFlagsOff)&value.PropDeleted == 0
}

// phPut writes nameRef → (cell, eOff) into hashRef, taking over this name's own STALE bucket when it
// has one and otherwise consuming a free bucket (the caller grows before the table fills). It does not
// increment PHUsedOff.
//
// One object CAN hold two live entries under one name ref: an internal slot (PropPrivate) plus the
// ordinary property script creates by assigning that slot's name — ownEntry steps over the slot and
// keeps scanning for exactly this reason. Both therefore need a bucket of their OWN: overwriting the
// first would leave whichever was indexed second unreachable. Linear probing keeps the two buckets in
// one run, so objHashLookup, which continues past a skipFlags hit, reaches the one it wants. The
// verify is why a re-add after delete still recycles rather than leaking a bucket.
func (h *Heap) phPut(hashRef, nameRef, cellRef uint32, eOff int) {
	capn := h.ReadU32(hashRef, value.PHCapOff)
	start := phHash(nameRef, capn)
	for i := uint32(0); i < capn; i++ {
		b := (start + i) & (capn - 1)
		bOff := PHBucketOff(b)
		// Occupied by another name, or by a LIVE entry of this one: keep probing.
		if slotName := h.ReadU32(hashRef, bOff+value.PHNameOff); slotName != 0 &&
			(slotName != nameRef || h.phBucketLive(hashRef, bOff)) {
			continue
		}
		h.WriteU32(hashRef, bOff+value.PHNameOff, nameRef)
		h.WriteU32(hashRef, bOff+value.PHCellOff, cellRef)
		h.WriteU32(hashRef, bOff+value.PHEOff, uint32(eOff))
		return
	}
}

// objHashInsert records a newly appended entry keyRef→(cell, eOff) in the object's index, growing it
// (×2 rehash) past a 3/4 load. Returns the (possibly reallocated) index ref; the caller repoints
// the object at it (SetHashRef). Only called when the object already has an index.
func (h *Heap) ObjHashInsert(hashRef, keyRef, cellRef uint32, eOff int) (uint32, error) {
	used, capn := h.ReadU32(hashRef, value.PHUsedOff), h.ReadU32(hashRef, value.PHCapOff)
	if (used+1)*4 >= capn*3 {
		var err error
		if hashRef, err = h.phRehash(hashRef, capn*2); err != nil {
			return 0, err
		}
	}
	h.phPut(hashRef, keyRef, cellRef, eOff)
	h.WriteU32(hashRef, value.PHUsedOff, h.ReadU32(hashRef, value.PHUsedOff)+1)
	return hashRef, nil
}

// phRehash allocates a newCap-bucket table and reinserts every live entry (rebuilding from scratch is
// simpler than copying — the caller passes the current index, whose live buckets are re-put).
func (h *Heap) phRehash(hashRef, newCap uint32) (uint32, error) {
	cell, err := h.Mem.Alloc(value.TagPropHash, value.PHBodySize(newCap))
	if err != nil {
		return 0, err
	}
	nc := uint32(cell)
	h.WriteU32(nc, value.PHCapOff, newCap)
	oldCap := h.ReadU32(hashRef, value.PHCapOff)
	var live uint32
	for i := uint32(0); i < oldCap; i++ {
		bOff := PHBucketOff(i)
		name := h.ReadU32(hashRef, bOff+value.PHNameOff)
		if name == 0 {
			continue
		}
		if !h.phBucketLive(hashRef, bOff) {
			continue // a stale slot (tombstoned / re-added name): drop it — the live slot re-puts it
		}
		cell := h.ReadU32(hashRef, bOff+value.PHCellOff)
		off := int(h.ReadU32(hashRef, bOff+value.PHEOff))
		h.phPut(nc, name, cell, off)
		live++
	}
	h.WriteU32(nc, value.PHUsedOff, live)
	h.WriteU32(nc, value.PHTombsOff, h.ReadU32(hashRef, value.PHTombsOff)) // entry-chain tombstones persist across a rehash
	return nc, nil
}

// objHashBuild (re)builds an object's property index from its current entries and points the object
// at it (SetHashRef). Used when an object first crosses PropHashThreshold and after a delete (which shifted offsets).
// The old index, if any, becomes unreachable and is swept.
func (h *Heap) ObjHashBuild(objRef uint32) error {
	count := h.ReadU32(objRef, value.ObjCountOff)
	capn := uint32(phInitCap)
	for capn*3 <= (count+1)*4 { // keep load < 3/4 for the full population
		capn *= 2
	}
	cell, err := h.Mem.Alloc(value.TagPropHash, value.PHBodySize(capn))
	if err != nil {
		return err
	}
	hashRef := uint32(cell)
	h.WriteU32(hashRef, value.PHCapOff, capn)
	var live uint32
	h.ForEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		h.phPut(hashRef, nameRef, cellRef, eOff)
		live++
		return true
	})
	h.WriteU32(hashRef, value.PHUsedOff, live)
	h.SetHashRef(objRef, hashRef)
	return nil
}

// HashRef is objRef's property hash index (0 = none), which its first extension cell holds.
func (h *Heap) HashRef(objRef uint32) uint32 {
	if ext := h.ReadU32(objRef, value.ObjNextOff); ext != 0 {
		return h.ReadU32(ext, value.ExtHashOff)
	}
	return 0
}

// SetHashRef points objRef's property hash index at hashRef (0 drops it). An index is only ever built
// past PropHashThreshold entries, so the first extension cell it lives in exists.
func (h *Heap) SetHashRef(objRef, hashRef uint32) {
	ext := h.ReadU32(objRef, value.ObjNextOff)
	if ext == 0 {
		if hashRef != 0 {
			panic("heap: a property hash index on an object with no extension cell")
		}
		return
	}
	h.WriteU32(ext, value.ExtHashOff, hashRef)
}

// ObjInternal is an object's internal-data cell ref (0 = a plain object): a FuncCell for a function,
// an elements cell for an array, and so on.
func (h *Heap) ObjInternal(objRef uint32) uint32 { return h.ReadU32(objRef, value.ObjInternalOff) }

// SetInternal links objRef's internal-data cell. One that is itself an object (a mapping whose
// storage is another object's entries) is a reference, which the tracer follows and Count sees.
func (h *Heap) SetInternal(objRef, internal uint32) {
	old := h.ObjInternal(objRef)
	h.SetInternalUncounted(objRef, internal)
	if h.Count != nil && old != internal {
		h.Count(h.internalValue(old), h.internalValue(internal))
	}
}

// SetInternalUncounted is SetInternal without Count: the owner does not count the object it links
// now, nor counted the one it linked before. The tracer still follows it.
func (h *Heap) SetInternalUncounted(objRef, internal uint32) {
	if h.ObjInternal(objRef) != internal {
		h.ShapeDemote(objRef)
	}
	h.WriteU32(objRef, value.ObjInternalOff, internal)
}

func (h *Heap) internalValue(c uint32) value.Value {
	if c != 0 && h.Mem.Cell(mem.Ref(c)).Tag == value.TagObject {
		return value.NewObject(c)
	}
	return value.Value{}
}

// WriteEntry appends entry count of objRef: its slot (an extension block when the direct ones are
// full), name, value and flags, and the new count. The property index is IndexAppended's.
func (h *Heap) WriteEntry(objRef, count, keyRef uint32, v value.Value, flags uint32) (cellRef uint32, eOff int, err error) {
	cellRef, eOff, err = h.AppendSlot(objRef, count)
	if err != nil {
		return 0, 0, err
	}
	h.WriteCellValue(cellRef, eOff+value.PropValueOff, v)
	h.Mem.WriteU32(mem.Ref(cellRef), eOff+value.PropNameOff, keyRef)
	h.Mem.WriteU32(mem.Ref(cellRef), eOff+value.PropFlagsOff, flags)
	h.WriteU32(objRef, value.ObjCountOff, count+1)
	return cellRef, eOff, nil
}

// IndexAppended keeps objRef's property index covering a just-appended entry: it builds the index
// once the object reaches PropHashThreshold, or inserts into the one it has. A failed insert drops the
// index, keeping the invariant that a present index covers every entry, and reports the failure.
func (h *Heap) IndexAppended(objRef, keyRef, cellRef uint32, eOff int, newCount uint32) error {
	hashRef := h.HashRef(objRef)
	if hashRef == 0 {
		if newCount >= PropHashThreshold {
			if err := h.ObjHashBuild(objRef); err != nil {
				h.IndexDropped = true
				return err
			}
		}
		return nil
	}
	nh, err := h.ObjHashInsert(hashRef, keyRef, cellRef, eOff)
	if err != nil {
		h.SetHashRef(objRef, 0)
		h.IndexDropped = true
		return err
	}
	if nh != hashRef {
		h.SetHashRef(objRef, nh)
	}
	return nil
}

// AppendProp appends a data property with no runtime hooks: the entry and its index.
func (h *Heap) AppendProp(objRef, keyRef uint32, v value.Value, flags uint32) error {
	count := h.ReadU32(objRef, value.ObjCountOff)
	cellRef, eOff, err := h.WriteEntry(objRef, count, keyRef, v, flags)
	if err != nil {
		return err
	}
	h.ShapeAppended(objRef, keyRef, cellRef, eOff, count+1, 0)
	return h.IndexAppended(objRef, keyRef, cellRef, eOff, count+1)
}

// AppendShaped is AppendProp for an object of a shape whose transition by keyRef (flags as the entry
// has them, a value that is no box) the caller knows to be to: the entry and the shape, without
// the transition's lookup.
func (h *Heap) AppendShaped(objRef, keyRef uint32, v value.Value, flags, to uint32) error {
	count := h.ReadU32(objRef, value.ObjCountOff)
	cellRef, eOff, err := h.WriteEntry(objRef, count, keyRef, v, flags)
	if err != nil {
		return err
	}
	h.WriteU32(objRef, value.ObjShapeOff, to)
	return h.IndexAppended(objRef, keyRef, cellRef, eOff, count+1)
}

// OwnEntryFind is OwnEntry for a caller that must not allocate (a heap snapshot's walk): a shaped
// object's shape answers with its lookup when it has one, and neither counts the scan nor builds it.
func (h *Heap) OwnEntryFind(objRef, keyRef, skipFlags uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	if h.HashRef(objRef) == 0 && h.ReadU32(objRef, value.ObjCountOff) >= ShapeLookupMin && h.ShapeMetaUsed() != 0 {
		if s := h.Shape(objRef); s != 0 {
			if cell, eOff, f, ok, known := h.ShapeLookupFind(objRef, s, keyRef, skipFlags); known {
				return cell, eOff, f, ok
			}
			return h.shapedScan(objRef, keyRef, skipFlags)
		}
	}
	return h.OwnEntry(objRef, keyRef, skipFlags)
}

// OwnEntry finds objRef's own entry named keyRef. skipFlags names entry flags that make an entry
// invisible (an ordinary lookup passes PropPrivate to step over an internal slot). A present
// property index is authoritative, misses included, and so is the shape's lookup of an object with no
// index (shapedOwnEntry), which only an object of ShapeLookupMin entries asks.
func (h *Heap) OwnEntry(objRef, keyRef, skipFlags uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	if hashRef := h.HashRef(objRef); hashRef != 0 {
		if cellRef, eOff, ok := h.ObjHashLookup(hashRef, keyRef, skipFlags); ok {
			return cellRef, eOff, h.ReadU32(cellRef, eOff+value.PropFlagsOff), true
		}
		return 0, 0, 0, false
	}
	// A shaped object returns from its own path: a call here that fell through to the scan would make
	// the scan reload what it has in registers. No shape metadata, no shaped object.
	count := h.ReadU32(objRef, value.ObjCountOff)
	if count >= ShapeLookupMin && h.ShapeMetaUsed() != 0 {
		if s := h.Shape(objRef); s != 0 {
			return h.shapedOwnEntry(objRef, s, keyRef, skipFlags)
		}
	}
	// ForEachEntry's walk, inline and name first: a tombstone or an invisible entry under the name is
	// skipped, and the scan goes on for a visible one.
	perBlock := uint32(value.DirectProps)
	if count > uint32(value.MinDirectProps) {
		perBlock = uint32(h.DirectCap(objRef))
	}
	// The names of a block are read past one bounds check of the whole block.
	arena := h.Mem.Bytes()
	base := unsafe.Pointer(unsafe.SliceData(arena))
	cellRef, entriesOff, nextOff := objRef, value.ObjEntriesOff, value.ObjNextOff
	for seen := uint32(0); cellRef != 0 && seen < count; {
		n := min(perBlock, count-seen)
		start := int(cellRef) + mem.CellHeaderSize + entriesOff
		end := start + int(n)*value.PropEntrySize
		_ = arena[start:end]
		for at := start; at < end; at += value.PropEntrySize {
			if *(*uint32)(unsafe.Add(base, at+value.PropNameOff)) != keyRef {
				continue
			}
			eOff := at - start + entriesOff
			f := h.ReadU32(cellRef, eOff+value.PropFlagsOff)
			if f&(value.PropDeleted|skipFlags) != 0 {
				continue
			}
			return cellRef, eOff, f, true
		}
		seen += n
		cellRef = h.ReadU32(cellRef, nextOff)
		entriesOff, perBlock, nextOff = value.ExtEntriesOff, value.ExtProps, value.ExtNextOff
	}
	return 0, 0, 0, false
}

// NewObject allocates an empty object cell of bodySize (ObjBodySize for a plain object,
// FuncObjBodySize for a function object) with the given prototype ref (0 = none).
func (h *Heap) NewObject(bodySize, proto uint32) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagObject, bodySize)
	if err != nil {
		return 0, err
	}
	if proto != 0 {
		h.WriteU32(uint32(ref), value.ObjProtoOff, proto)
		if h.Count != nil {
			h.Count(value.Value{}, value.NewObject(proto))
		}
	}
	return uint32(ref), nil
}

// NewObjectProps is NewObject with the data entries keys[i] = vals[i], each with flags, written in
// place: a new object's first entries need none of an append's bookkeeping (no shape or index to
// keep, no chain hook) while they fit its direct block.
func (h *Heap) NewObjectProps(bodySize, proto uint32, keys []uint32, vals []value.Value, flags uint32) (uint32, error) {
	ref, err := h.NewObject(bodySize, proto)
	if err != nil {
		return 0, err
	}
	if len(keys) > h.DirectCap(ref) {
		for i, k := range keys {
			if err := h.AppendProp(ref, k, vals[i], flags); err != nil {
				return 0, err
			}
		}
		return ref, nil
	}
	for i, k := range keys {
		eOff := value.ObjEntriesOff + i*value.PropEntrySize
		h.WriteU32(ref, eOff+value.PropNameOff, k)
		h.WriteCellValue(ref, eOff+value.PropValueOff, vals[i])
		h.WriteU32(ref, eOff+value.PropFlagsOff, flags)
	}
	h.WriteU32(ref, value.ObjCountOff, uint32(len(keys)))
	return ref, nil
}

// NewFuncCell allocates a function cell: kind FuncKindJS runs the artifact function target, kind
// FuncKindHost a runtime's host function.
func (h *Heap) NewFuncCell(kind, target uint32) (uint32, error) {
	ref, err := h.Mem.Alloc(value.TagFuncCell, value.FuncBodySize)
	if err != nil {
		return 0, err
	}
	h.WriteU32(uint32(ref), value.FuncKindOff, kind)
	h.WriteU32(uint32(ref), value.FuncTargetOff, target)
	return uint32(ref), nil
}
