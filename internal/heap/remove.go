package heap

import "github.com/samyfodil/warp/internal/value"

// RemoveEntry deletes the own property entry at (tCell, tOff), whose flags are targetFlags: a
// hash-indexed object tombstones it (compacting when half its slots are dead), a small one shifts
// the later entries down to keep the order.
func (h *Heap) RemoveEntry(objRef, tCell uint32, tOff int, targetFlags uint32) {
	h.removals++
	if hashRef := h.HashRef(objRef); hashRef != 0 {
		// Indexed object: TOMBSTONE in place — O(1) instead of an O(count) shift + full index
		// rebuild per delete. The name stays (the lowered scans' content compare must still
		// terminate here; their found-arms route a deleted match to the value-service); the value
		// clears (drop the payload ref for the GC); the stale hash slot self-heals (objHashLookup
		// verifies, phPut reuses). The entry cursor (ObjCountOff) is unchanged — a tombstone still
		// occupies its slot — so appends stay past it until compaction reclaims.
		h.ShapeDemote(objRef)
		h.WriteU32(tCell, tOff+value.PropFlagsOff, targetFlags|value.PropDeleted)
		h.WriteCellValue(tCell, tOff+value.PropValueOff, value.Value{})
		tombs := h.ReadU32(hashRef, value.PHTombsOff) + 1
		h.WriteU32(hashRef, value.PHTombsOff, tombs)
		if cursor := h.ReadU32(objRef, value.ObjCountOff); tombs*2 >= cursor {
			h.CompactEntries(objRef) // half the slots are dead: rewrite densely + rebuild the index
		}
	} else {
		// Index-less (small) object: collect the live locators (bounded — sub-threshold) for the
		// order-preserving shift. Straggler tombstones (possible only after an OOM dropped the
		// index) make the locator shift unsound — a live entry could land past the shrunken
		// cursor — so that case compacts densely instead.
		type slot struct {
			cell uint32
			off  int
		}
		var slotBuf [32]slot
		slots := slotBuf[:0]
		target := -1
		// Locate the victim by LOCATOR, not by name: an object may carry both a private internal slot
		// and an ordinary property under one key ref (see ownEntry), and a name match would pick
		// whichever comes first — shifting the wrong entry out of the chain.
		h.ForEachEntry(objRef, func(cellRef uint32, eOff int, _ uint32) bool {
			if cellRef == tCell && eOff == tOff {
				target = len(slots)
			}
			slots = append(slots, slot{cellRef, eOff})
			return true
		})
		if uint32(len(slots)) != h.ReadU32(objRef, value.ObjCountOff) {
			h.ShapeDemote(objRef)
			h.WriteU32(tCell, tOff+value.PropFlagsOff, targetFlags|value.PropDeleted)
			h.WriteCellValue(tCell, tOff+value.PropValueOff, value.Value{})
			h.CompactEntries(objRef)
		} else {
			h.shapeRemoved(objRef, uint32(target), uint32(len(slots)))
			for i := target + 1; i < len(slots); i++ {
				dst, src := slots[i-1], slots[i]
				h.WriteU32(dst.cell, dst.off+value.PropNameOff, h.ReadU32(src.cell, src.off+value.PropNameOff))
				h.WriteU32(dst.cell, dst.off+value.PropFlagsOff, h.ReadU32(src.cell, src.off+value.PropFlagsOff))
				h.WriteCellValue(dst.cell, dst.off+value.PropValueOff, h.EntryRaw(src.cell, src.off))
			}
			last := slots[len(slots)-1]
			h.WriteU32(last.cell, last.off+value.PropNameOff, 0)
			h.WriteU32(last.cell, last.off+value.PropFlagsOff, 0)
			h.WriteCellValue(last.cell, last.off+value.PropValueOff, value.Value{})
			h.WriteU32(objRef, value.ObjCountOff, uint32(len(slots)-1))
			h.ForgetNames(objRef)
			h.ForgetAppendTail() // the cursor moved backward: a memoized tail block index is stale
		}
	}
}
