package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The start-up heap is sealed as the arena's tenured prefix (mem.Tenure), as the JS runtime seals
// its builtins: a collection marks and sweeps what is made after it. What is stored into a sealed
// cell goes through mem.Barrier, which puts the cell in the remembered set; the marking re-traces
// those cells, so a young string, byte string or big int that only a sealed container holds is
// kept. Counted objects need no barrier to be found (the count walk marks them), but every store
// is barriered alike. The sealed objects still die by count: their finalizers run and their weak
// references clear as any object's do; only their cells are never reused, and a cycle made of
// nothing but sealed objects is not collected.

// stressFullEvery is how many collections of a tenured heap under the stress option pass before
// one checks the whole sealed prefix for a store the barrier missed (verifyBarriers).
const stressFullEvery = 8

// tenureStartup collects and seals the heap start-up made, when the runtime may: no code is
// running and no thread but the main one exists.
func (r *Runtime) tenureStartup() {
	if !r.opts.GCStress || r.m.Tenured() || len(r.frames) != 0 || len(r.threads) > 1 || r.collecting {
		return
	}
	r.collect(true)
	for _, u := range r.units {
		u.tenured = true
	}
	r.m.Tenure()
}

// marked says cell ref survives the collection in progress: it is marked or pinned, or sealed.
func (r *Runtime) marked(ref mem.Ref) bool {
	return r.m.IsMarked(ref) || r.m.IsPinned(ref) || r.m.IsTenured(ref)
}

// traceSealed pushes what the sealed cell c holds, as the marking of an object reaches it.
func (r *Runtime) traceSealed(c mem.Ref) {
	t := &r.tracer
	switch r.m.Cell(c).Tag {
	case mem.TagFree:
	case value.TagObject:
		t.MarkObjectBody(uint32(c))
	case value.TagPropExt:
		t.MarkExtBlockChain(uint32(c))
	case value.TagValueBox:
		t.MarkPush(r.heap.ReadBox(uint32(c)))
	default:
		t.MarkInternalCell(uint32(c))
	}
}

// markRemembered marks what the sealed cells stored into since the seal reach.
func (r *Runtime) markRemembered() {
	for _, c := range r.m.Remembered() {
		r.traceSealed(c)
	}
}

// verifyBarriers is the check behind the stress option's full collections: after the marking, what
// the sealed cells outside the remembered set reach must be marked already. It panics when marking
// from them adds a young cell, which is a store that skipped mem.Barrier.
func (r *Runtime) verifyBarriers() {
	pre, preWeak := r.m.SaveMarks(), slices.Clone(r.tracer.Weak)
	r.m.WalkTenured(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.GCFlags&mem.FlagRemembered == 0 {
			r.traceSealed(ref)
		}
		return true
	})
	r.tracer.Drain()
	post := r.m.SaveMarks()
	r.m.RestoreMarks(pre)
	r.tracer.Weak = append(r.tracer.Weak[:0], preWeak...)
	if d := pre.DiffAbove(post, r.m.TenureBase()); d != "" {
		panic("py: a sealed cell reaches a cell the marking missed (" + d + "): a store skipped the write barrier")
	}
}
