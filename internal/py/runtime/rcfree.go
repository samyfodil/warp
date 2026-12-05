package runtime

import (
	"fmt"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	"strings"
)

// freedAtZero is the kinds whose cells deaths frees at count zero, as CPython's dealloc does: their
// layouts are an object cell with its storage, or one record, and no Go table is keyed by them.
// Other kinds (classes, functions, generators, exceptions, weak references, ...) keep their cells
// for the sweep.
func freedAtZero(k uint64) bool {
	switch k {
	case model.KTuple, model.KList, model.KDict, model.KSet, model.KFrozenSet, model.KIter,
		model.KRange, model.KMeth, model.KSuper, model.KSlice, model.KDictView, model.KObj:
		return true
	}
	return false
}

// zzFreeQuarantine, set by a test, keeps the cells deaths would free out of the free list and
// panics when the marking reaches one or a reference revives one: nothing may name a freed object.
var zzFreeQuarantine bool

// freeDead returns the cells of v's object, which just died by count and let go of what it held,
// to the arena's free list: the object's cell and the storage only it holds (extension cells, the
// property hash index, its elements or table). Nothing counted names it, and each of the
// runtime's Go tables counts what it holds (docs/65), so no sweep need find it. A layout this does
// not know keeps its cells for the sweep, as does a death while a collection runs: the collector's
// lists and marks name the cells that die then.
func (r *Runtime) freeDead(v Value) {
	c := mem.Ref(v.Payload)
	if r.m.IsTenured(c) || r.m.IsPinned(c) {
		return
	}
	cells := r.freeBuf[:0]
	switch r.m.Cell(c).Tag {
	case value.TagElements:
	case value.TagObject:
		var ok bool
		if cells, ok = r.objectStorage(c, cells); !ok {
			return
		}
	default:
		return
	}
	cells = append(cells, c)
	r.freeBuf = cells[:0]
	if r.heap.AppendTailOf(uint32(c)) {
		r.heap.ForgetAppendTail() // its tail block is freed: an object born in this cell starts over
	}
	if zzFreeQuarantine {
		if r.zzFreed == nil {
			r.zzFreed = map[mem.Ref]bool{}
		}
		for _, s := range cells {
			r.zzFreed[s] = true
			r.m.Unmark(s) // an old cell's mark is not the marking reaching it
		}
		return
	}
	for _, s := range cells {
		r.m.Free(s)
	}
}

// objectStorage appends to cells the storage the object cell at c holds alone: its extension cells,
// its property hash index and an internal cell that is elements or a hash table. It is false for an
// internal cell of another kind. A Python object's entries and elements are values: the runtime
// makes no accessor cell or promoted element.
func (r *Runtime) objectStorage(c mem.Ref, cells []mem.Ref) ([]mem.Ref, bool) {
	h := r.heap
	ref := uint32(c)
	if in := h.ObjInternal(ref); in != 0 {
		switch r.m.Cell(mem.Ref(in)).Tag {
		case value.TagObject:
		case value.TagElements, value.TagMapTable, value.TagSetTable, value.TagProbeTable:
			cells = append(cells, mem.Ref(in))
		default:
			return cells, false
		}
	}
	if next := h.ReadU32(ref, value.ObjNextOff); next != 0 {
		if hr := h.ReadU32(next, value.ExtHashOff); hr != 0 {
			cells = append(cells, mem.Ref(hr))
		}
		for ; next != 0; next = h.ReadU32(next, value.ExtNextOff) {
			cells = append(cells, mem.Ref(next))
		}
	}
	return cells, true
}

// zzCheckFreed panics when the marking reached a cell deaths freed (zzFreeQuarantine); the sweep
// that follows reclaims them.
func (r *Runtime) zzCheckFreed() {
	msg := ""
	for c := range r.zzFreed {
		if r.m.IsMarked(c) {
			if h := r.zzHolders(c); msg == "" || strings.Contains(h, "held") {
				msg = h
			}
		}
	}
	if msg != "" {
		panic("py: the marking reached an object freed at count zero: " + msg)
	}
	clear(r.zzFreed)
}

// zzHolders names the marked cells that hold a reference to c, for zzCheckFreed's report.
func (r *Runtime) zzHolders(c mem.Ref) string {
	out := fmt.Sprintf("cell %d tag %d prefix %#x;", c, r.m.Cell(c).Tag, *r.m.CellPrefixWord(c))
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree || !r.m.IsMarked(ref) || r.zzFreed[ref] {
			return true
		}
		switch h.Tag {
		case value.TagObject, value.TagElements, value.TagValueBox:
		default:
			return true
		}
		r.forChildren(ref, func(v Value) {
			if k, ok := counted(v); ok && k == c {
				out += fmt.Sprintf(" held as kind %#x by cell %d tag %d prefix %#x", v.Kind, ref, h.Tag, *r.m.CellPrefixWord(ref))
			}
		})
		return true
	})
	return out
}
