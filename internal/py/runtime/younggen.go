package runtime

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Under the stress option the arena keeps generations (mem.SetGenerational): a cell a collection
// marked stays marked, and a marked cell is old. A minor collection marks from the roots and the old
// cells stored into since the last collection (the remembered set), stops at old cells, and sweeps
// only what was allocated since; the cycle collector runs over the young objects alone. Every
// stressGenFullEvery-th collection is a full one, which finds what died among the old.
//
// A young counted object needs no barrier: an old cell that holds it counts it, and the cycle
// collector keeps a young object whose count shows a reference from outside the young ones
// (collectCycles). What has no count does: a string, a byte string or a big int stored into an old
// cell, and a cell an old one comes to own (storage that grew, a generator's parked registers), go
// through mem.Barrier. The kernels that mutate a container are run from Go alone (machine code
// declines every container, mem.HdrPyTenureBase), and their Go entry remembers the receiver after a
// run that may have stored such a value (rememberRun).

// zzVerifyMinors, set by a test, checks every minor collection (verifyMinor), not one in
// stressVerifyEvery.
var zzVerifyMinors bool

// stressMinorDue says whether the stress option's next collection is a minor one: with generations,
// all but every stressGenFullEvery-th.
func (r *Runtime) stressMinorDue() bool {
	return r.m.Generational() && r.Stats.Collections%stressGenFullEvery != stressGenFullEvery-1
}

// stressGC is the stress option's collection at a call, as gc, a minor one when stressMinorDue.
func (r *Runtime) stressGC() {
	r.stressMinor = r.stressMinorDue()
	r.gc()
	r.stressMinor = false
}

// needsBarrier says whether a store of v into an old cell must remember the cell in generational
// mode: v names a cell no count keeps, an uncounted one or an immortal object.
func (r *Runtime) needsBarrier(v Value) bool {
	switch v.Kind {
	case value.KindString, value.KindBigInt, model.KBytes:
		return v.Payload != 0
	}
	c, ok := counted(v)
	return ok && *r.m.CellPrefixWord(c)&rcImmortal != 0
}

// barrier is the write barrier of a counted store of v into the cell at ref: mem.Barrier, which in
// generational mode only what needsBarrier needs.
func (r *Runtime) barrier(ref mem.Ref, v Value) {
	if !r.m.Generational() || r.needsBarrier(v) {
		r.m.Barrier(ref)
	}
}

// rememberRun is the write barrier of kernel k's run on args in generational mode, after the run and
// before anything that may collect: a mutating kernel's receiver is remembered when the run may have
// stored into it what the count of no old cell keeps (needsBarrier), or given it young storage; an
// iterator's, whose record a run may store a new value into, always.
func (r *Runtime) rememberRun(k jitcore.HandKernel, args []Value) {
	if len(args) == 0 {
		return
	}
	recv := args[0]
	if recv.Kind == model.KIter {
		r.m.Barrier(mem.Ref(recv.Payload))
		return
	}
	if k < jitcore.NumHand || !jitcore.GenBuiltins[k-jitcore.NumHand].Mutates {
		return
	}
	switch recv.Kind {
	case model.KList, model.KDict, model.KSet, model.KByteArray:
	default:
		return
	}
	c := mem.Ref(recv.Payload)
	if !r.m.IsMarked(c) {
		return
	}
	if in := mem.Ref(r.heap.ObjInternal(uint32(c))); in != 0 && !r.m.IsMarked(in) {
		r.m.Barrier(c)
		return
	}
	switch jitcore.GenBuiltins[k-jitcore.NumHand].Name {
	case "PyListExtend", "PyListSort", "PyListSortKw":
		// They store what they read elsewhere, or what they keep while comparing.
		r.m.Barrier(c)
		return
	}
	for _, a := range args[1:] {
		if r.needsBarrier(a) {
			r.m.Barrier(c)
			return
		}
	}
}

// forgetDead takes the cells of c, an object that just died by count, out of the remembered set: it
// let go of what it held, and its cells wait for the sweep or a free with what they named, which
// may die and be freed before the next collection. Its cell is unmarked too: the passes after a
// minor marking take a marked cell for live, and a dead weak reference left old would call its
// callback when its referent dies. A dead object that comes back is old and remembered again
// (revive).
func (r *Runtime) forgetDead(c mem.Ref) {
	r.m.Forget(c)
	r.m.Unmark(c)
	if r.m.Cell(c).Tag != value.TagObject {
		return
	}
	h := &r.heap
	if in := h.ObjInternal(uint32(c)); in != 0 && r.m.Cell(mem.Ref(in)).Tag != value.TagObject {
		r.m.Forget(mem.Ref(in))
	}
	if next := h.ReadU32(uint32(c), value.ObjNextOff); next != 0 {
		if hr := h.ReadU32(next, value.ExtHashOff); hr != 0 {
			r.m.Forget(mem.Ref(hr))
		}
		for ; next != 0; next = h.ReadU32(next, value.ExtNextOff) {
			r.m.Forget(mem.Ref(next))
		}
	}
}

// markYoungRemembered marks what the old cells stored into since the last collection reach. An
// object is traced whole. A storage cell is traced for what it holds without a count alone: it may
// be one its object has since left behind for a larger one (listReserve), whose counted values may
// have died and been freed, and the counted values of a live one are kept by their counts.
func (r *Runtime) markYoungRemembered() {
	t := &r.tracer
	for _, c := range r.m.Remembered() {
		w := *r.m.CellPrefixWord(c)
		if w&rcDead != 0 {
			continue
		}
		switch tag := r.m.Cell(c).Tag; {
		case tag == mem.TagFree:
		case tag == value.TagObject:
			t.MarkObjectBody(uint32(c))
		case tag == value.TagValueBox:
			t.MarkPush(r.heap.ReadBox(uint32(c)))
		case tag == value.TagPropExt:
			t.MarkExtBlockChain(uint32(c))
		case liveCounted(w) || w&rcImmortal != 0:
			t.MarkInternalCell(uint32(c))
		case tag == value.TagElements, tag == value.TagMapTable, tag == value.TagSetTable, tag == value.TagProbeTable:
			r.markUncounted(c)
		default:
			t.MarkInternalCell(uint32(c))
		}
	}
}

// markUncounted marks what storage cell c holds that no count keeps: its strings, byte strings and
// big ints, and its immortal objects with what they reach.
func (r *Runtime) markUncounted(c mem.Ref) {
	vals := r.uncounted[:0]
	r.forChildrenV(c, func(v value.Value) {
		if r.needsBarrier(v) {
			vals = append(vals, v)
		}
	})
	for _, v := range vals {
		r.tracer.MarkPush(v)
	}
	r.uncounted = vals[:0]
}

// verifyMinor is the stress option's check of a minor collection, before its sweep: what a full
// marking from the roots reaches must be marked or pinned, else the sweep frees a cell an old one
// still names. It panics naming the cells that hold the first such cell.
func (r *Runtime) verifyMinor(roots func()) {
	pre, preWeak := r.m.SaveMarks(), slices.Clone(r.tracer.Weak)
	r.m.ClearMarks()
	roots()
	r.tracer.Drain()
	post := r.m.SaveMarks()
	r.m.RestoreMarks(pre)
	r.tracer.Weak = append(r.tracer.Weak[:0], preWeak...)
	if c, ok := r.m.Unkept(post); ok {
		panic(fmt.Sprintf("py: a minor collection would free cell %d (tag %d) the roots reach, held by%s: a store into an old cell skipped the write barrier",
			c, r.m.Cell(c).Tag, r.youngHolders(c)))
	}
}

// youngHolders describes the marked cells that hold c, for verifyMinor's report.
func (r *Runtime) youngHolders(c mem.Ref) string {
	var b strings.Builder
	n := 0
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree || !r.m.IsMarked(ref) {
			return true
		}
		held := false
		r.forChildrenV(ref, func(v value.Value) {
			if v.Payload == uint64(c) && v.Kind != value.KindMissing {
				held = true
			}
		})
		if h.Tag == value.TagObject {
			if in := mem.Ref(r.heap.ObjInternal(uint32(ref))); in == c {
				held = true
			}
		}
		if held {
			fmt.Fprintf(&b, " cell %d (tag %d, prefix %#x, remembered %v)", ref, h.Tag, *r.m.CellPrefixWord(ref), h.GCFlags&mem.FlagRemembered != 0)
			n++
		}
		return n < 4
	})
	if n == 0 {
		return " no marked cell"
	}
	return b.String()
}
