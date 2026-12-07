package heap

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// VerifyMinor is a stress check of a minor collection, after its marking and before its sweep: what
// a full marking from the roots reaches must be marked or pinned, else the sweep frees a cell an old
// one still names, because a store into the old cell skipped the write barrier. roots marks the
// roots as the collection does, through t. The marks and the weak tables are left as they were. It
// returns the first cell the sweep would free although the roots reach it.
func (t *Tracer) VerifyMinor(roots func()) (mem.Ref, bool) {
	m := t.H.Mem
	pre, preWeak := m.SaveMarks(), slices.Clone(t.Weak)
	m.ClearMarks()
	roots()
	t.Drain()
	post := m.SaveMarks()
	m.RestoreMarks(pre)
	t.Weak = append(t.Weak[:0], preWeak...)
	return m.Unkept(post)
}

// Holders is up to n marked cells that hold c, for a failed VerifyMinor's report: the cells a store
// of c into skipped the barrier.
func (t *Tracer) Holders(c mem.Ref, n int) []mem.Ref {
	var out []mem.Ref
	m := t.H.Mem
	m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree || !m.IsMarked(ref) {
			return true
		}
		held := false
		see := func(v value.Value) {
			if v.Payload == uint64(c) && v.Kind != value.KindMissing {
				held = true
			}
		}
		switch h.Tag {
		case value.TagElements:
			t.EachElement(uint32(ref), see)
		case value.TagObject:
			t.ObjectChildren(uint32(ref), see)
			held = held || mem.Ref(t.H.ObjInternal(uint32(ref))) == c
		case value.TagValueBox:
			t.Children(value.Value{Kind: value.KindBox, Payload: uint64(ref)}, see)
		default:
			t.CellChildren(uint32(ref), see)
		}
		if held {
			out = append(out, ref)
		}
		return len(out) < n
	})
	return out
}
