package runtime

import (
	"fmt"
	"strings"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The arena keeps generations (mem.SetGenerational), unless the stress option seals a start-up heap
// instead (Options.GCStressFull): a cell a collection marked stays marked, and a marked cell is old. A
// minor collection marks from the roots and the old cells stored into since the last collection (the
// remembered set), stops at old cells, and sweeps only what was allocated since; the cycle collector
// runs over the young objects alone. The heap's pressure starts minor collections until the old cells
// outgrow what the last full collection left (mem.FullDue), and gc.collect() and generation 2's
// threshold collect in full, which finds what died among the old. Under the stress option every
// stressGenFullEvery-th collection is a full one.
//
// A young counted object needs no barrier: an old cell that holds it counts it, and the cycle
// collector keeps a young object whose count shows a reference from outside the young ones
// (collectCycles). What has no count does: a string, a byte string or a big int stored into an old
// cell, and a cell an old one comes to own (storage that grew, a generator's parked registers), go
// through mem.Barrier. A kernel that mutates a container declines an old one from machine code until
// the remembered set holds it, and its Go entry remembers the receiver after a run that may have
// stored such a value (rememberRun).

// minorDue says whether the next collection the heap's pressure starts is a minor one: with
// generations, all but every stressGenFullEvery-th under the stress option, and otherwise until the
// memory says a full one is due.
func (r *Runtime) minorDue() bool {
	if !r.m.Generational() {
		return false
	}
	if r.opts.GCStress {
		return r.Stats.Collections%stressGenFullEvery != stressGenFullEvery-1
	}
	return !r.m.FullDue()
}

// stressGC is the stress option's collection at a call, as gc, a minor one when minorDue.
func (r *Runtime) stressGC() {
	r.minorNext = r.minorDue()
	r.gc()
	r.minorNext = false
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
	if !r.m.Generational() || r.m.NeedsBarrier(ref) && r.needsBarrier(v) {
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
	if !r.m.NeedsBarrier(c) {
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

// leftBehind takes storage st, which its object just left for another, out of the remembered set:
// its slots are stale copies, whose counted values may die and their cells be reused before the next
// collection. Machine code clears the cell's flag instead (jitcore's pyLeftBehind).
func (r *Runtime) leftBehind(st mem.Ref) { r.m.Forget(st) }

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
// object is traced whole, a storage cell for what it holds without a count: the counted values of a
// live one are kept by their counts. A cell whose flag machine code cleared holds nothing live: its
// object left it behind (leftBehind), or it was freed. With markedOnly only the marked cells are.
func (r *Runtime) markYoungRemembered(markedOnly bool) {
	t := &r.tracer
	for _, c := range r.m.Remembered() {
		w := *r.m.CellPrefixWord(c)
		if w&rcDead != 0 || r.m.Cell(c).GCFlags&mem.FlagRemembered == 0 || markedOnly && !r.m.IsMarked(c) {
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

// minorVerifyDue says whether this minor collection is one to check: every one with GCStressVerify,
// a sample under the stress option, none otherwise.
func (r *Runtime) minorVerifyDue() bool {
	return r.opts.GCStressVerify || r.opts.GCStress && r.Stats.Collections%stressVerifyEvery == stressVerifyEvery/2
}

// verifyMinor is the stress option's check of a minor collection, before its sweep: what a full
// marking from the roots reaches must be marked or pinned, else the sweep frees a cell an old one
// still names. It panics naming the cells that hold the first such cell.
func (r *Runtime) verifyMinor(roots func()) {
	if c, ok := r.tracer.VerifyMinor(roots); ok {
		panic(fmt.Sprintf("py: a minor collection would free cell %d (tag %d) the roots reach, held by%s: a store into an old cell skipped the write barrier",
			c, r.m.Cell(c).Tag, r.youngHolders(c)))
	}
}

// youngHolders describes the marked cells that hold c, for verifyMinor's report.
func (r *Runtime) youngHolders(c mem.Ref) string {
	holders := r.tracer.Holders(c, 4)
	if len(holders) == 0 {
		return " no marked cell"
	}
	var b strings.Builder
	for _, ref := range holders {
		h := r.m.Cell(ref)
		fmt.Fprintf(&b, " cell %d (tag %d, prefix %#x, remembered %v)", ref, h.Tag, *r.m.CellPrefixWord(ref), h.GCFlags&mem.FlagRemembered != 0)
	}
	return b.String()
}
