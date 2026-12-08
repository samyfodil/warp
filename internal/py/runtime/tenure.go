package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The start-up heap is sealed as the arena's tenured prefix (mem.Tenure), as the JS runtime seals
// its builtins: a collection marks and sweeps what is made after it. What is stored into a sealed
// cell goes through mem.Barrier, which puts the cell in the remembered set; the marking re-traces
// those cells, so a young string, byte string or big int that only a sealed container holds is
// kept. Counted objects need no barrier to be found (the count walk marks them), but every store
// is barriered alike. The kernels that mutate a container (kbuild.Def.Mutates) decline a sealed one
// from machine code, and their Go entry remembers it before the run. A remembered storage cell is
// traced through the sealed object that holds it, the one it was sealed with (sealedOwner), so that
// a cell its holder has since left behind for a larger one is never traced again, and what a dead
// sealed object held is not traced either. The sealed objects still die by count: their finalizers
// run, what they hold is let go and their weak references clear as any object's do; only their
// cells are never reused, and a cycle made of nothing but sealed objects is not collected.

// stressFullEvery is how many collections of a tenured heap under the stress option pass before
// one checks the whole sealed prefix for a store the barrier missed (verifyBarriers). With
// generations, stressGenFullEvery is how many pass from one full collection to the next, and
// stressVerifyEvery from one minor collection checked (verifyMinor) to the next: each costs a full
// marking, which on a large heap is the work of tens of minor collections. Options.GCStressVerify
// checks every collection.
const (
	stressFullEvery    = 8
	stressGenFullEvery = 64
	stressVerifyEvery  = 64
)

// tenureStartup collects and seals the heap start-up made, when the runtime may: no code is
// running and no thread but the main one exists.
func (r *Runtime) tenureStartup() {
	if !r.opts.GCStress || r.m.Generational() || r.m.Tenured() || len(r.frames) != 0 || len(r.threads) > 1 || r.collecting {
		return
	}
	r.collect(true)
	for _, u := range r.units {
		u.tenured = true
	}
	r.m.Tenure()
	r.sealedOwner = map[mem.Ref]mem.Ref{}
	r.sealedWeak = map[mem.Ref]bool{}
	for _, c := range []mem.Ref{r.delFinList.cell, r.agFinList.cell, r.viewList} {
		if c != 0 {
			r.sealedWeak[c] = true
		}
	}
	var cells []mem.Ref
	r.m.WalkTenured(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag != value.TagObject {
			return true
		}
		var ok bool
		if cells, ok = r.objectStorage(ref, cells[:0]); ok {
			for _, c := range cells {
				r.sealedOwner[c] = ref
			}
		}
		return true
	})
}

// rememberReceiver is the write barrier of a builtin that mutates the container it is called on,
// before its machine code runs.
func (r *Runtime) rememberReceiver(v Value) {
	switch v.Kind {
	case model.KList, model.KDict, model.KSet, model.KByteArray:
		r.m.Barrier(mem.Ref(v.Payload))
	}
}

// sealedDead says the sealed cell c died by count, which let go of what it held.
func (r *Runtime) sealedDead(c mem.Ref) bool {
	return *r.m.CellPrefixWord(c)&rcDead != 0
}

// sealedHome is the sealed cell that holds c's contents: the object c's storage belongs to, else c.
func (r *Runtime) sealedHome(c mem.Ref) mem.Ref {
	if o, ok := r.sealedOwner[c]; ok {
		return o
	}
	return c
}

// marked says cell ref survives the collection in progress: it is marked or pinned, or sealed.
func (r *Runtime) marked(ref mem.Ref) bool {
	return r.m.IsMarked(ref) || r.m.IsPinned(ref) || r.m.IsTenured(ref)
}

// traceSealed pushes what the sealed cell c holds, as the marking of an object reaches it. A list that
// holds its objects weakly (sealedWeak) keeps none of them.
func (r *Runtime) traceSealed(c mem.Ref) {
	t := &r.tracer
	if r.sealedDead(c) || r.sealedWeak[c] {
		return
	}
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

// markRemembered marks what the sealed cells stored into since the seal reach, or in generational
// mode what the old cells stored into since the last collection reach (markYoungRemembered).
func (r *Runtime) markRemembered() {
	if r.m.Generational() {
		// An incremental mark traces again the remembered cells it marked (docs/83 §4); another old
		// cell is traced if the mark reaches it.
		if r.m.Minor() || r.m.Marking() {
			r.markYoungRemembered(r.m.Marking())
		}
		return
	}
	for _, c := range r.m.Remembered() {
		r.traceSealed(r.sealedHome(c))
	}
}

// verifyBarriers is the check behind the stress option's full collections: after the marking, what
// the sealed cells outside the remembered set reach must be marked already. It panics when marking
// from them adds a young cell, which is a store that skipped mem.Barrier.
func (r *Runtime) verifyBarriers() {
	pre, preWeak := r.m.SaveMarks(), slices.Clone(r.tracer.Weak)
	r.m.WalkTenured(func(ref mem.Ref, h *mem.CellHeader) bool {
		if _, held := r.sealedOwner[ref]; !held && h.GCFlags&mem.FlagRemembered == 0 {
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
