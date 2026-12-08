package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Generations (docs/65 §5.1): generation 0 is what the memory saw born since the last collection of
// it, generation 1 what survived collections of generation 0 since the last of generation 1, and the
// rest is generation 2. CPython's thresholds start their collections.

// youngTags are the cell tags a Python object can have: what generation 0 lists.
var youngTags = []uint8{value.TagObject, value.TagElements, value.TagValueBox, value.TagFinRegistry}

// gcDue says a collection is due at this safe point: the heap asks for one, the stress option is
// on, or, with automatic collection on, generation 0 outgrew its threshold. Generation 0 is listed
// whether or not it is (gc.get_objects); every sweep empties the list, so it stays bounded by what
// the heap holds between sweeps.
//
// The memory's attention word answers it with one load: AttnGC is the heap's pressure, always up
// with the stress option (mem.HeapPressure), AttnYoung says generation 0 reached its birth mark
// (armYoung). A raised young bit may be early, as deaths by count move the threshold, so it is
// checked and re-armed before it counts.
func (r *Runtime) gcDue() bool {
	if uint32(r.m.Attention()>>32)&(mem.AttnGC|mem.AttnYoung) == 0 {
		return false
	}
	return r.gcRaised()
}

// gcRaised is gcDue once a bit of the attention word is up.
func (r *Runtime) gcRaised() bool {
	if r.opts.GCStress {
		return true
	}
	if uint32(r.m.Attention()>>32)&mem.AttnGC != 0 || r.youngDue() {
		return true
	}
	r.armYoung()
	return false
}

// armYoung sets the birth mark at which generation 0 outgrows its threshold, and withdraws the
// young bit until then (CPython schedules the collection when it links the object that crosses it).
// Deaths by count only move the crossing later, so a mark taken now can only fire early.
func (r *Runtime) armYoung() {
	r.m.ClearAttention(mem.AttnYoung)
	if r.gcDisabled || r.gcs.threshold[0] <= 0 {
		r.m.SetBirthMark(-1)
		return
	}
	r.m.SetBirthMark(r.gcs.threshold[0] + r.youngDied() + 1)
}

// youngDied is how many of generation 0's objects died by count: those Go let go of and the cells
// inline code freed since Go last took them (mem.TakeInlineFreed), taken here and nowhere else but
// where generation 0 starts over.
func (r *Runtime) youngDied() int {
	r.gcs.died += r.m.TakeInlineFreed()
	return r.gcs.died
}

func (r *Runtime) youngDue() bool {
	return !r.gcDisabled && r.gcs.threshold[0] > 0 && r.youngCount() > r.gcs.threshold[0]
}

// youngCount is generation 0's count as CPython keeps it: objects made since its last collection
// less objects that died since, so a program whose objects die by count collects nothing.
func (r *Runtime) youngCount() int { return max(len(r.m.Births())-r.youngDied(), 0) }

// autoGC is a collection a safe point found due. The heap's pressure is a minor collection when one
// is due (minorDue), else a full one (which, with gc disabled, frees only what died by count);
// otherwise the oldest generation over its threshold is
// collected, generation 2 only once what would move there is a quarter of what is there
// (gc_collect_generations).
func (r *Runtime) autoGC() {
	if r.collecting || r.gcBusy {
		return
	}
	r.gcAuto = true
	defer func() { r.gcAuto = false }()
	if r.opts.GCStress || r.m.HeapPressure() {
		// An incremental mark (docs/83, incremental.go) begins where a full collection would, then the
		// pressure asks for its steps until its work is done or its collection's trigger comes. A lazy
		// sweep under way is stepped as the mark is. The stress option, which collects at every safe
		// point, collects generation 0 by counts between the mark's steps and between the sweep's.
		if r.m.Sweeping() {
			if !r.m.SweepStep() {
				if r.opts.GCStress {
					r.collectGen(0)
				}
				return
			}
			if !r.opts.GCStress && !r.m.HeapPressure() {
				return
			}
		}
		switch {
		case r.m.Marking():
			if !r.m.MarkEndDue() && !r.markStep() {
				if r.opts.GCStress {
					r.collectGen(0)
				}
				return
			}
			r.collectGen(2)
			return
		case !r.minorDue() && r.m.MarkDue():
			r.beginMarking()
			return
		}
		r.minorNext = r.minorDue()
		r.collectGen(2)
		r.minorNext = false
		return
	}
	if !r.youngDue() {
		r.armYoung()
		return
	}
	counts := [3]int{r.youngCount(), r.gcs.count[1], r.gcs.count[2]}
	for gen := 2; gen >= 0; gen-- {
		if counts[gen] > r.gcs.threshold[gen] {
			if gen == 2 && r.gcs.longPending < r.gcs.longTotal/4 {
				continue
			}
			r.collectGen(gen)
			return
		}
	}
}

// collectYoung collects generation gen, 0 or 1 (with 0): CPython's algorithm over the generation's
// objects alone. What no reference from outside the generation reaches is garbage and goes as a full
// collection's does; what survives moves a generation up. It marks and sweeps nothing: what dies
// waits for the next sweep.
func (r *Runtime) collectYoung(gen int) {
	if r.collecting {
		return
	}
	r.collecting = true
	defer func() { r.collecting = false }()
	r.gcFound = 0
	r.deaths()
	y := r.young(gen)
	if g := r.garbageOf(y, false); len(g) > 0 {
		in := make(map[mem.Ref]bool, len(g))
		for _, c := range g {
			in[c] = true
		}
		for _, c := range g {
			if *r.m.CellPrefixWord(c)&rcWeak != 0 {
				r.clearWeakFrom(c, in)
			}
		}
		r.collectGarbage(g)
	}
	var kept []mem.Ref
	for _, c := range y {
		if liveCounted(*r.m.CellPrefixWord(c)) {
			kept = append(kept, c)
		}
	}
	r.m.ResetBirths()
	r.m.TakeInlineFreed()
	r.gcs.died = 0
	r.armYoung()
	if gen == 0 {
		r.gcs.gen1 = append(r.gcs.gen1, kept...)
	} else {
		r.gcs.gen1 = nil
		r.gcs.longPending += len(kept)
	}
}

// minBirthsCap is the shortest generation 0 list compactBirths compacts.
const minBirthsCap = 1 << 15

// compactBirths drops from generation 0's list the cells that died or were freed since they were
// born, and the second listing of a cell freed and born again, keeping its count: a program whose
// objects die by count collects nothing, and the list would grow with every object it makes. It
// runs again once the list doubles.
func (r *Runtime) compactBirths() {
	bs := r.m.Births()
	kept := bs[:0]
	for _, c := range bs {
		if r.m.Cell(c).Tag == mem.TagFree {
			continue
		}
		if w := r.m.CellPrefixWord(c); *w&(rcDead|rcInSet) == 0 {
			*w |= rcInSet
			kept = append(kept, c)
		}
	}
	for _, c := range kept {
		*r.m.CellPrefixWord(c) &^= rcInSet
	}
	r.gcs.died = max(r.youngDied()-(len(bs)-len(kept)), 0)
	r.m.KeepBirths(len(kept))
	r.armYoung()
	r.gcs.birthsCap = max(2*len(kept), minBirthsCap)
}

// young is generation 0's objects that live, with generation 1's for gen 1.
func (r *Runtime) young(gen int) []mem.Ref {
	out, _ := r.listed(gen)
	return out
}

// listed is the objects that live of generation 0 and, for gen 1, then of generation 1, which
// start at out[n], each generation in the order its objects joined it, as CPython links them. A cell
// freed at count zero since the lists were made is left out, and one born again in its place is
// listed once, in generation 0, where it was born last.
func (r *Runtime) listed(gen int) (out []mem.Ref, n int) {
	pick := func(src []mem.Ref) {
		from := len(out)
		for i := len(src) - 1; i >= 0; i-- {
			c := src[i]
			if r.m.Cell(c).Tag == mem.TagFree {
				continue
			}
			if w := r.m.CellPrefixWord(c); liveCounted(*w) && *w&(rcFrozen|rcInSet) == 0 {
				*w |= rcInSet
				out = append(out, c)
			}
		}
		slices.Reverse(out[from:])
	}
	pick(r.m.Births())
	if gen == 1 {
		n = len(out)
		pick(r.gcs.gen1)
	}
	for _, c := range out {
		*r.m.CellPrefixWord(c) &^= rcInSet
	}
	return out, n
}

// sweptGenerations is what a sweep does to the generations: every survivor is in generation 2 now,
// and the lists, which may name freed cells, start over.
func (r *Runtime) sweptGenerations() {
	r.m.ResetBirths()
	r.m.TakeInlineFreed()
	r.gcs.died = 0
	r.armYoung()
	r.gcs.gen1 = nil
	r.gcs.longPending = 0
}
