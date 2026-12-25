// Package heap is the arena code both language runtimes share (docs/56 §7.44): the routines that
// allocate, read, grow and trace the cell layouts internal/value defines. A runtime owns its Memory and
// its roots; everything that touches a shared layout goes through here.
package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Heap is one runtime's view of its arena: the Memory and the arena-resident tables shared layouts
// need (the property-name intern table and its index).
type Heap struct {
	Mem *mem.Memory

	// IndexDropped records that an allocation failure left an object past PropHashThreshold with no
	// property index (lookups fall back to the linear scan), which the layout checker then excuses.
	IndexDropped bool

	// InternRef is the property-name intern table (a pinned TagInternTable cell, a linear-scan array
	// of pinned heap-string refs), or 0 until the first name is interned. It is the single source of
	// one canonical ref per name text: a property lookup compares names by u32 ref-equality, and one
	// heap string is shared by every object using that name. A const pool's string entries are
	// interned through it too, so a const ref and an interned ref for the same text are identical.
	InternRef uint32
	// InternHashRef is the intern table's content-hash→ref index (a pinned TagInternHash cell), or 0
	// until it is first built. InternRef stays authoritative (the index is rebuilt from it on grow).
	InternHashRef uint32

	shapes shapeTable // the interned shape roots, the metadata budget, the weak shape-ref cells (shape.go)

	reorder reorderScratch // ReorderEntries' buffers, kept across the objects it reorders

	// Count, when set, sees every value stored into a slot through WriteCellValue and WriteBox, with
	// the value it replaced, and every prototype an object is born with: a runtime that counts
	// references keeps its counts there (docs/65). A slot that holds its value weakly is written
	// with WriteWeakValue, which Count does not see.
	Count func(old, v value.Value)

	// ChainLinkAppended, when set, is told that objRef, an object marked value.ObjAppendProto (a link
	// some [[Get]] chain arm recorded), is about to gain an entry (AppendSlot): the VM bumps its chain
	// epoch.
	ChainLinkAppended func(objRef uint32)

	// The append-tail memo (AppendSlot): the last object appended to, its tail block and that block's
	// index, valid while appendMemoGen is the arena's sweep generation. Scratch, not state.
	appendMemoObj, appendMemoRef, appendMemoIdx uint32
	appendMemoGen                               uint64

	// removals counts RemoveEntry's calls: with an object's entry count, it tells that the object has
	// gained no name since a lookup found none (Removals).
	removals uint32
}

// Removals is how many own property entries have been removed from any object. An object's names
// change only by an append, which raises its entry count, or by a removal, which raises this, so an
// object with the count it had while this was unchanged has no name it had not then.
func (h *Heap) Removals() uint32 { return h.removals }

// ForgetAppendTail drops the append-tail memo: an object's entry cursor moved backward.
func (h *Heap) ForgetAppendTail() { h.appendMemoObj = 0 }

// AppendTailOf reports whether the append-tail memo names objRef.
func (h *Heap) AppendTailOf(objRef uint32) bool { return h.appendMemoObj == objRef }

func (h *Heap) ReadU32(ref uint32, bodyOff int) uint32 { return h.Mem.ReadU32(mem.Ref(ref), bodyOff) }

// WriteU32 is a structural write: into a tenured cell it re-traces the cell (mem.Barrier).
func (h *Heap) WriteU32(ref uint32, bodyOff int, v uint32) {
	h.Mem.Barrier(mem.Ref(ref))
	h.Mem.WriteU32(mem.Ref(ref), bodyOff, v)
}
