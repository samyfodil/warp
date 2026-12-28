package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A shape's descriptor lookup (docs/45 §4): its entries by key, built once ShapeLookupBuildAfter own
// lookups of objects of the shape have scanned, so later lookups of every object of it answer found
// or absent with a probe instead of a scan of the object's entries. A shape only passed through (a
// one-off layout: a JSON document, a namespace object installed once, each misses once per key it
// gains) never builds one, where building on the first lookup would make every prefix of every such
// layout a table. Until it has one, the shape cell's header Aux counts the scans.
//
// It is a TagShapeLookup leaf, {cap, n, cap × {key, loc}}, open addressing with linear probing and at
// most half full, filled in entry order: a key two entries share (an internal slot and an ordinary
// property) probes to the first first, as a scan finds it. loc is a direct entry's body offset with
// shapeLookupDirect set, else the entry's index. Its keys are the shape's edge keys, which the shape's
// tree keeps alive, so it holds no reference.
const (
	shapeLookupCapOff  = 0
	shapeLookupNOff    = 4
	shapeLookupWaysOff = 8
	shapeLookupWaySize = 8
	shapeLookupDirect  = 1 << 31

	// ShapeLookupMin is the fewest entries an object's shape answers its lookups for: below it the scan
	// costs no more than the probe.
	ShapeLookupMin = 6
	// ShapeLookupBuildAfter is the scans of a shape's objects after which the next lookup builds the
	// shape's table; a refused build starts the count again.
	ShapeLookupBuildAfter = 8
)

func shapeLookupHash(key uint32) uint32 { return key * 0x9E3779B1 >> 9 }

// ShapeOwnEntry is OwnEntry for objRef, whose shape is s, answered by s's lookup, which it builds after
// ShapeLookupBuildAfter scans. known is false while s has none (fewer than ShapeLookupMin entries,
// too few scans yet, or no room in the budget or the arena): the caller scans.
func (h *Heap) ShapeOwnEntry(objRef, s, keyRef, skipFlags uint32) (cell uint32, eOff int, flags uint32, found, known bool) {
	t := h.ReadU32(s, value.ShapeLookupOff)
	if t == 0 {
		c := h.Mem.Cell(mem.Ref(s))
		if c.Aux < ShapeLookupBuildAfter {
			c.Aux++
			return 0, 0, 0, false, false
		}
		c.Aux = 0
		if t = h.buildShapeLookup(s); t == 0 {
			return 0, 0, 0, false, false
		}
	}
	mask := h.ReadU32(t, shapeLookupCapOff) - 1
	for i := shapeLookupHash(keyRef) & mask; ; i = (i + 1) & mask {
		w := shapeLookupWaysOff + int(i)*shapeLookupWaySize
		switch h.ReadU32(t, w) {
		case 0:
			return 0, 0, 0, false, true
		case keyRef:
			if loc := h.ReadU32(t, w+4); loc&shapeLookupDirect != 0 {
				cell, eOff = objRef, int(loc&^shapeLookupDirect)
			} else {
				cell, eOff = h.EntryAt(objRef, loc)
			}
			if f := h.ReadU32(cell, eOff+value.PropFlagsOff); f&(value.PropDeleted|skipFlags) == 0 {
				return cell, eOff, f, true, true
			}
		}
	}
}

// shapedOwnEntry is OwnEntry for objRef, of shape s and no property index: s's lookup when it has
// one, else a walk of the entries (the scans that come before the lookup is built, or every one while
// the budget refuses it).
func (h *Heap) shapedOwnEntry(objRef, s, keyRef, skipFlags uint32) (cell uint32, eOff int, flags uint32, found bool) {
	if cell, eOff, flags, found, known := h.ShapeOwnEntry(objRef, s, keyRef, skipFlags); known {
		return cell, eOff, flags, found
	}
	return h.shapedScan(objRef, keyRef, skipFlags)
}

// shapedScan is a walk of a shaped object's entries for keyRef.
func (h *Heap) shapedScan(objRef, keyRef, skipFlags uint32) (cell uint32, eOff int, flags uint32, found bool) {
	for i, n := uint32(0), h.ReadU32(objRef, value.ObjCountOff); i < n; i++ {
		cell, eOff = h.EntryAt(objRef, i)
		if h.ReadU32(cell, eOff+value.PropNameOff) != keyRef {
			continue
		}
		if f := h.ReadU32(cell, eOff+value.PropFlagsOff); f&(value.PropDeleted|skipFlags) == 0 {
			return cell, eOff, f, true
		}
	}
	return 0, 0, 0, false
}

// ShapeLookupFind is ShapeOwnEntry without the build, for a caller that must not allocate (the
// layout checker): known is false when s has no lookup.
func (h *Heap) ShapeLookupFind(objRef, s, keyRef, skipFlags uint32) (cell uint32, eOff int, flags uint32, found, known bool) {
	if h.ReadU32(s, value.ShapeLookupOff) == 0 {
		return 0, 0, 0, false, false
	}
	return h.ShapeOwnEntry(objRef, s, keyRef, skipFlags)
}

// buildShapeLookup makes s's lookup and links it, 0 when s is below ShapeLookupMin or the metadata
// budget or the arena refuses the cell.
func (h *Heap) buildShapeLookup(s uint32) uint32 {
	n := h.ReadU32(s, value.ShapeNPropsOff)
	if n < ShapeLookupMin || n > value.MaxShapedProps {
		return 0
	}
	var keys [value.MaxShapedProps]uint32
	for e := s; ; e = h.ReadU32(e, value.ShapeParentOff) {
		np := h.ReadU32(e, value.ShapeNPropsOff)
		if np == 0 {
			break
		}
		keys[np-1] = h.ReadU32(e, value.ShapeKeyOff)
	}
	capn := uint32(16)
	for capn < 2*n {
		capn *= 2
	}
	t := h.AllocShapeMeta(s, value.TagShapeLookup, uint32(shapeLookupWaysOff)+capn*shapeLookupWaySize)
	if t == 0 {
		return 0
	}
	direct := value.ShapeLayoutCap(h.ReadU32(s, value.ShapeLayoutOff))
	ref := mem.Ref(t)
	h.Mem.WriteU32(ref, shapeLookupCapOff, capn)
	h.Mem.WriteU32(ref, shapeLookupNOff, n)
	for idx, key := range keys[:n] {
		i := shapeLookupHash(key) & (capn - 1)
		for h.ReadU32(t, shapeLookupWaysOff+int(i)*shapeLookupWaySize) != 0 {
			i = (i + 1) & (capn - 1)
		}
		loc := uint32(idx)
		if loc < direct {
			loc = uint32(value.ObjEntriesOff+idx*value.PropEntrySize) | shapeLookupDirect
		}
		w := shapeLookupWaysOff + int(i)*shapeLookupWaySize
		h.Mem.WriteU32(ref, w, key)
		h.Mem.WriteU32(ref, w+4, loc)
	}
	h.WriteU32(s, value.ShapeLookupOff, t)
	return t
}

// ShapeLookupOf is s's lookup for the layout checker: its entry count and, way by way, the key (0 =
// empty) and the entry index it names; capn is 0 when s has none.
func (h *Heap) ShapeLookupOf(s uint32) (capn, n uint32, way func(i uint32) (key, index uint32)) {
	t := h.ReadU32(s, value.ShapeLookupOff)
	if t == 0 {
		return 0, 0, nil
	}
	return h.ReadU32(t, shapeLookupCapOff), h.ReadU32(t, shapeLookupNOff), func(i uint32) (uint32, uint32) {
		w := shapeLookupWaysOff + int(i)*shapeLookupWaySize
		loc := h.ReadU32(t, w+4)
		if loc&shapeLookupDirect != 0 {
			loc = (loc&^shapeLookupDirect - value.ObjEntriesOff) / value.PropEntrySize
		}
		return h.ReadU32(t, w), loc
	}
}
