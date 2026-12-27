package mem

import (
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// genSlots is how many child refs a test cell holds, after its stamp.
const genSlots = 3

// genWorld is a heap graph over a generational memory with a Go-side shadow of it: every cell's
// stamp and what each slot holds, which is what the heap must still say after any collection.
type genWorld struct {
	t       *testing.T
	m       *Memory
	rng     *rand.Rand
	barrier bool
	big     bool // some cells are larger than the arena's lists' classes, up to 2 KB
	tenure  int  // the step at which a full collection seals the heap (Tenure), or 0
	roots   []Ref
	stamp   map[Ref]uint32
	slots   map[Ref]*[genSlots]Ref
	rc      map[Ref]int
	next    uint32

	// incremental marks a full collection in steps between the mutator's (docs/83), work holding the
	// marked cells not yet scanned and floating those marked this cycle, which may die after their
	// mark and outlive it.
	incremental bool
	work        []Ref
	floating    map[Ref]bool

	// dead holds the cells that died by count in generational mode but keep their blocks, as a
	// runtime's forgetDead leaves them: a store may bring one back (revive) until a collection frees
	// it.
	dead []Ref

	// lazy sweeps full collections lazily (lazysweep.go), in chunks and steps between the mutator's,
	// which also pins cells and unpins them once a live cell holds them. doomed is what the sweep
	// under way must free, by stamp: a cell born in a freed block has another.
	lazy   bool
	pinned []Ref
	doomed map[Ref]uint32

	// pinAfterTenure is the body size of a cell outside the graph that is allocated and pinned right
	// after Tenure, as a runtime's own buffer is, or 0.
	pinAfterTenure uint32
}

func newGenWorld(t *testing.T, prefix bool, seed uint64) *genWorld {
	m := New(8<<20, 1<<12)
	if prefix {
		m.SetCellPrefix()
	}
	m.SetGenerational(true)
	return &genWorld{t: t, m: m, rng: rand.New(rand.NewPCG(seed, 7)), barrier: true,
		stamp: map[Ref]uint32{}, slots: map[Ref]*[genSlots]Ref{}, rc: map[Ref]int{}}
}

func (w *genWorld) alloc() Ref {
	extra := uint32(w.rng.IntN(6)) * 8
	if w.big && w.rng.IntN(8) == 0 {
		extra = uint32(w.rng.IntN(256)) * 8
	}
	ref, err := w.m.Alloc(1, 4+4*genSlots+extra)
	if err != nil {
		w.t.Fatal(err)
	}
	w.next++
	binary.LittleEndian.PutUint32(w.m.Body(ref), w.next)
	w.stamp[ref], w.slots[ref], w.rc[ref] = w.next, &[genSlots]Ref{}, 0
	return ref
}

// store writes child into slot i of holder, as a runtime does: the barrier on the holder, then the
// count moves; a child whose count drops to zero may be freed at once, as a count's death frees.
func (w *genWorld) store(holder Ref, i int, child Ref) {
	binary.LittleEndian.PutUint32(w.m.Body(holder)[4+4*i:], uint32(child))
	if w.barrier {
		w.m.Barrier(holder)
	}
	old := w.slots[holder][i]
	w.slots[holder][i] = child
	if child != 0 {
		w.rc[child]++
	}
	w.drop(old)
}

func (w *genWorld) drop(ref Ref) {
	if ref == 0 {
		return
	}
	if w.rc[ref]--; w.rc[ref] != 0 {
		return
	}
	switch w.rng.IntN(4) {
	case 0, 1:
		kids := *w.slots[ref]
		delete(w.stamp, ref)
		delete(w.slots, ref)
		delete(w.rc, ref)
		delete(w.floating, ref)
		w.m.Free(ref)
		for _, k := range kids {
			w.drop(k)
		}
	case 2:
		if w.m.generational && !w.m.IsTenured(ref) {
			w.m.Forget(ref)
			w.m.Unmark(ref)
			delete(w.floating, ref)
			w.dead = append(w.dead, ref)
		}
	}
}

// revive stores a cell that died but kept its block into slot i of holder, as a runtime brings an
// object back: old again (MakeOld) and remembered.
func (w *genWorld) revive(holder Ref, i int) {
	if len(w.dead) == 0 {
		return
	}
	k := w.rng.IntN(len(w.dead))
	r := w.dead[k]
	w.dead[k] = w.dead[len(w.dead)-1]
	w.dead = w.dead[:len(w.dead)-1]
	w.m.MakeOld(r)
	w.m.Barrier(r)
	w.store(holder, i, r)
}

// reachable is what the shadow graph reaches from the roots and the pinned cells.
func (w *genWorld) reachable() []Ref { return w.reach(append(slices.Clone(w.roots), w.pinned...)) }

// kept is what the shadow graph reaches from the roots, the pinned cells and the live cells of the
// sealed prefix, which no collection frees.
func (w *genWorld) kept(cells map[Ref]bool) []Ref {
	from := append(slices.Clone(w.roots), w.pinned...)
	for r := range w.stamp {
		if w.m.IsTenured(r) && cells[r] {
			from = append(from, r)
		}
	}
	return w.reach(from)
}

func (w *genWorld) reach(from []Ref) []Ref {
	seen := map[Ref]bool{}
	var out []Ref
	stack := append([]Ref(nil), from...)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		// A cell garbage holds may have died by count since: it is no cell of the shadow.
		if r == 0 || seen[r] || w.slots[r] == nil {
			continue
		}
		seen[r] = true
		out = append(out, r)
		for _, c := range w.slots[r] {
			stack = append(stack, c)
		}
	}
	return out
}

// collect marks from the roots and through the remembered cells, as a runtime's marker does: it
// skips the sealed prefix, whose cells a full collection keeps in the set. Then it sweeps.
func (w *genWorld) collect(minor bool) {
	m := w.m
	w.floating, w.dead = nil, nil
	var stack []Ref
	if minor {
		m.BeginMinor()
	} else {
		m.BeginCollection()
	}
	for _, r := range m.Remembered() {
		for i := range genSlots {
			stack = append(stack, Ref(binary.LittleEndian.Uint32(m.Body(r)[4+4*i:])))
		}
	}
	stack = append(stack, w.roots...)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == 0 || m.IsTenured(r) || !m.TryMark(r) {
			continue
		}
		for i := range genSlots {
			stack = append(stack, Ref(binary.LittleEndian.Uint32(m.Body(r)[4+4*i:])))
		}
	}
	if minor {
		m.SweepMinor()
	} else {
		m.Sweep()
	}
}

// check reports the first reachable cell the heap no longer holds as the shadow says, a free list
// that is not what the memory counts, or a cell the
// collection should have freed: unreachable and, after a minor collection, young in the young memory
// (a demoted cell lies outside it and waits for a full collection).
func (w *genWorld) check(minor bool) error {
	cells := map[Ref]bool{}
	w.m.Walk(func(ref Ref, h *CellHeader) bool {
		cells[ref] = h.Tag == 1
		return true
	})
	if err := w.intact(cells); err != nil {
		return err
	}
	if err := checkFreeLists(w.m); err != nil {
		return err
	}
	if len(cells) == 0 {
		return fmt.Errorf("the heap does not walk")
	}
	reach := map[Ref]bool{}
	for _, r := range w.kept(cells) {
		reach[r] = true
	}
	for r, live := range cells {
		kept := minor && (w.m.IsMarked(r) || w.m.Cell(r).GCFlags&FlagDemoted != 0)
		if live && !reach[r] && !kept && !w.floating[r] {
			return fmt.Errorf("cell %d outlived the collection: unreachable and not old (minor %v)", r, minor)
		}
	}
	return nil
}

// run mutates the graph for steps steps, collecting every few: mostly minor collections, a full one
// every fourth. It returns the first check that failed.
func (w *genWorld) run(steps int) error {
	for range 4 {
		r := w.alloc()
		w.rc[r]++ // a root is held: a count never frees it
		w.roots = append(w.roots, r)
	}
	w.m.lazySweep = w.lazy
	for s := range steps {
		if err := w.sweepSome(); err != nil {
			return fmt.Errorf("step %d, lazy sweep: %w", s, err)
		}
		live := w.reachable()
		holder := live[w.rng.IntN(len(live))]
		for slices.Contains(w.pinned, holder) { // a pin keeps a cell, not what it holds: no marking traces it
			holder = live[w.rng.IntN(len(live))]
		}
		switch op := w.rng.IntN(11); {
		case op < 5:
			w.store(holder, w.rng.IntN(genSlots), w.alloc())
		case op < 8:
			w.store(holder, w.rng.IntN(genSlots), live[w.rng.IntN(len(live))])
		case op < 9:
			w.store(holder, w.rng.IntN(genSlots), 0)
		case op < 10:
			w.alloc() // garbage at once
		default:
			w.revive(holder, w.rng.IntN(genSlots))
		}
		if w.lazy {
			w.pinOrUnpin(holder)
		}
		if (s == w.tenure && s != 0 || s%7 == 6) && w.doomed != nil {
			w.m.FinishSweep()
			if err := w.sweepSome(); err != nil {
				return fmt.Errorf("step %d, lazy sweep: %w", s, err)
			}
		}
		if w.m.Marking() {
			w.m.BeginStep()
			w.step(1 + w.rng.IntN(3))
			w.m.EndStep()
			if w.m.generational {
				if c, bad := w.m.OldFlagMismatch(); bad {
					return fmt.Errorf("step %d, marking: cell %d: FlagOld %v, old %v", s, c, w.m.Cell(c).GCFlags&FlagOld != 0, w.m.IsOld(c))
				}
			}
		}
		if s == w.tenure && s != 0 {
			if w.m.Marking() {
				w.finishMarking()
			} else {
				w.collect(false)
			}
			w.m.Tenure()
			if w.pinAfterTenure != 0 {
				r, err := w.m.Alloc(2, w.pinAfterTenure)
				if err != nil {
					return err
				}
				w.m.Pin(r)
			}
			if err := w.check(false); err != nil {
				return fmt.Errorf("step %d, tenure: %w", s, err)
			}
		}
		if s%7 == 6 {
			minor := s%28 != 27 && w.m.generational
			switch {
			case w.incremental && s%28 == 13:
				w.m.BeginMarking()
				w.floating = map[Ref]bool{}
				w.m.BeginStep()
				w.rescan()
				w.m.EndStep()
				continue
			case w.m.Marking() && s%28 != 27:
				continue // no minor collection while marking
			case w.m.Marking():
				w.finishMarking()
			default:
				w.collect(minor)
			}
			if w.m.Sweeping() {
				w.doom()
				continue
			}
			if err := w.check(minor); err != nil {
				return fmt.Errorf("step %d: %w", s, err)
			}
		}
	}
	return nil
}

// doom notes what the lazy sweep that just began must free: every cell past the sealed prefix the
// shadow reaches neither from the roots and pins nor from the prefix's cells, but those the mark
// marked as it went (floating).
func (w *genWorld) doom() {
	tenured := map[Ref]bool{}
	for r := range w.stamp {
		tenured[r] = w.m.IsTenured(r)
	}
	reach := map[Ref]bool{}
	for _, r := range w.kept(tenured) {
		reach[r] = true
	}
	w.doomed = map[Ref]uint32{}
	for r, st := range w.stamp {
		if !reach[r] && !w.m.IsTenured(r) && !w.floating[r] {
			w.doomed[r] = st
		}
	}
}

// sweepSome sweeps a little of a lazy sweep under way, a step's or a chunk's, now and then, and
// checks the heap once it ends: what the shadow reaches is as it says, and no doomed cell lives.
func (w *genWorld) sweepSome() error {
	if w.m.Sweeping() {
		switch w.rng.IntN(6) {
		case 0:
			w.m.SweepStep()
		case 1:
			if w.m.sweepLazy(w.m.sw.at + uintptr(1+w.rng.IntN(512))*8) {
				w.m.endLazySweep()
			}
		}
	}
	if w.doomed == nil || w.m.Sweeping() {
		return nil
	}
	doomed := w.doomed
	w.doomed = nil
	cells := map[Ref]bool{}
	w.m.Walk(func(ref Ref, h *CellHeader) bool {
		cells[ref] = h.Tag == 1
		return true
	})
	for r, st := range doomed {
		if cells[r] && binary.LittleEndian.Uint32(w.m.Body(r)) == st {
			return fmt.Errorf("cell %d (stamp %d) outlived the lazy sweep", r, st)
		}
	}
	if err := checkFreeLists(w.m); err != nil {
		return err
	}
	return w.intact(cells)
}

// intact reports the first reachable cell the heap no longer holds as the shadow says.
func (w *genWorld) intact(cells map[Ref]bool) error {
	if c, bad := w.m.OldFlagMismatch(); bad {
		return fmt.Errorf("cell %d: FlagOld %v, marked %v", c, w.m.Cell(c).GCFlags&FlagOld != 0, w.m.IsMarked(c))
	}
	for _, r := range w.reachable() {
		if !cells[r] {
			return fmt.Errorf("reachable cell %d is not a live block of the heap", r)
		}
		body := w.m.Body(r)
		if got := binary.LittleEndian.Uint32(body); got != w.stamp[r] {
			return fmt.Errorf("reachable cell %d has stamp %d, want %d", r, got, w.stamp[r])
		}
		for i, c := range w.slots[r] {
			if got := Ref(binary.LittleEndian.Uint32(body[4+4*i:])); got != c {
				return fmt.Errorf("cell %d slot %d holds %d, want %d", r, i, got, c)
			}
		}
	}
	return nil
}

// pinOrUnpin now and then pins a new cell nothing holds, or stores a pinned one into holder and
// unpins it, as a runtime hands a cell it kept by a pin over to the graph.
func (w *genWorld) pinOrUnpin(holder Ref) {
	switch w.rng.IntN(10) {
	case 0:
		r := w.alloc()
		w.m.Pin(r)
		w.rc[r]++ // the pin's hold
		w.pinned = append(w.pinned, r)
	case 1:
		if len(w.pinned) == 0 || holder == w.pinned[len(w.pinned)-1] {
			return
		}
		r := w.pinned[len(w.pinned)-1]
		w.pinned = w.pinned[:len(w.pinned)-1]
		w.store(holder, w.rng.IntN(genSlots), r)
		w.m.Unpin(r)
		w.drop(r)
	}
}

// checkFreeLists reports a free list that is not what the memory's count says: a block listed
// twice, one that is no free block of its list's size, or listed bytes other than freeBytes.
func checkFreeLists(m *Memory) error {
	m.syncFree()
	seen := map[Ref]bool{}
	var sum uintptr
	add := func(ref Ref, sz uint32) error {
		h := m.cellAt(uintptr(ref))
		switch {
		case seen[ref]:
			return fmt.Errorf("free block %d is listed twice", ref)
		case h.Tag != TagFree || h.Size != sz:
			return fmt.Errorf("listed block %d (size %d) has tag %d, size %d", ref, sz, h.Tag, h.Size)
		}
		seen[ref] = true
		sum += uintptr(sz)
		return nil
	}
	for g, lst := range m.free {
		for _, ref := range lst {
			if err := add(ref, uint32(g)<<3); err != nil {
				return err
			}
		}
		if h := m.arenaHead(g); h != 0 {
			for ref := *m.u32At(h); ref != 0; ref = *m.u32At(uintptr(ref) + FreeLinkOff) {
				if err := add(Ref(ref), uint32(g)<<3); err != nil {
					return err
				}
			}
		}
	}
	for _, lst := range m.freeLarge {
		for _, b := range lst {
			if err := add(b.ref, b.size); err != nil {
				return err
			}
		}
	}
	if sum != m.freeBytes {
		return fmt.Errorf("the free lists hold %d bytes, freeBytes says %d", sum, m.freeBytes)
	}
	refs := slices.Sorted(maps.Keys(seen))
	for i := 1; i < len(refs); i++ {
		if end := uintptr(refs[i-1]) + uintptr(m.cellAt(uintptr(refs[i-1])).Size); end > uintptr(refs[i]) {
			return fmt.Errorf("listed blocks %d and %d overlap", refs[i-1], refs[i])
		}
	}
	return nil
}

func (w *genWorld) slot(r Ref, i int) Ref {
	return Ref(binary.LittleEndian.Uint32(w.m.Body(r)[4+4*i:]))
}

// push marks the cell at r and schedules its scan, as the shared tracer's MarkPush does while marking
// incrementally.
func (w *genWorld) push(r Ref) {
	if r != 0 && !w.m.IsTenured(r) && w.m.TryMarkOld(r) {
		w.work = append(w.work, r)
		w.floating[r] = true
	}
}

// step scans up to n scheduled cells. A cell freed since its push lost its mark and is skipped.
func (w *genWorld) step(n int) {
	for ; n > 0 && len(w.work) > 0; n-- {
		r := w.work[len(w.work)-1]
		w.work = w.work[:len(w.work)-1]
		if !w.m.IsMarked(r) || w.m.Cell(r).Tag != 1 {
			continue
		}
		for i := range genSlots {
			w.push(w.slot(r, i))
		}
	}
}

// rescan schedules the roots and what the remembered cells that are marked or sealed hold: at the
// start of an incremental mark, and again at its final pause, for the stores since.
func (w *genWorld) rescan() {
	for _, r := range w.m.Remembered() {
		if w.m.IsTenured(r) || w.m.IsMarked(r) {
			for i := range genSlots {
				w.push(w.slot(r, i))
			}
		}
	}
	for _, r := range w.roots {
		w.push(r)
	}
}

// finishMarking is an incremental mark's final pause: the rescan, the rest of the work, the sweep.
func (w *genWorld) finishMarking() {
	w.dead = nil
	w.m.BeginCollection()
	w.rescan()
	w.step(math.MaxInt)
	w.m.Sweep()
}

func TestGenerationalRandom(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		for seed := range uint64(20) {
			w := newGenWorld(t, prefix, seed)
			if err := w.run(3000); err != nil {
				t.Fatalf("prefix %v seed %d: %v", prefix, seed, err)
			}
		}
	}
}

// A prefix sealed in generational mode stays old, and what its cells come to hold stays reachable
// through the remembered set across minor and full collections.
func TestGenerationalRandomTenured(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		for seed := range uint64(20) {
			w := newGenWorld(t, prefix, seed)
			w.tenure = 400
			if err := w.run(3000); err != nil {
				t.Fatalf("prefix %v seed %d: %v", prefix, seed, err)
			}
		}
	}
}

// Without the barrier, a young cell stored only into an old one dies in a minor collection: the
// random test must see it.
func TestGenerationalRandomNeedsBarrier(t *testing.T) {
	for seed := range uint64(20) {
		w := newGenWorld(t, true, seed)
		w.barrier = false
		if w.run(3000) != nil {
			return
		}
	}
	t.Fatal("no seed lost a cell without the barrier: the random test cannot see a missing barrier")
}

// A young cell a runtime brings back from death (Unmark, then MakeOld, as Python's revive does) is
// old inside the young memory. Freed then, it goes on Go's lists, and the minor sweep after, which
// sweeps the young memory, must leave its block there: freed again with the dead cells around it,
// the block was listed twice, and two live cells were born in it.
//
// Ablate: push the block of an old cell Free frees with freePushGo, which notes no youngGo.
func TestFreeRevivedYoungCell(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		m := New(8<<20, 1<<12)
		if prefix {
			m.SetCellPrefix()
		}
		m.SetGenerational(true)
		root := mustAlloc(t, m, 1, 48)
		m.BeginCollection()
		m.Mark(root)
		m.Sweep()
		revived, after := mustAlloc(t, m, 1, 40), mustAlloc(t, m, 1, 40)
		m.Unmark(revived)
		m.MakeOld(revived)
		m.Free(revived)
		m.BeginMinor()
		m.Mark(after)
		m.SweepMinor()
		if err := checkFreeLists(m); err != nil {
			t.Fatalf("prefix %v: %v", prefix, err)
		}
	}
}

// live reports whether ref is a live block of the heap, not just a header left past the frontier
// or inside a free run.
func (w *genWorld) live(ref Ref) bool {
	found := false
	w.m.Walk(func(r Ref, h *CellHeader) bool {
		found = r == ref && h.Tag == 1
		return r < ref
	})
	return found
}

func TestGenerationalMarksStick(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		w := newGenWorld(t, prefix, 1)
		m := w.m
		old, gone := w.alloc(), w.alloc()
		w.roots = []Ref{old}
		w.collect(false)
		if !m.IsMarked(old) || m.IsMarked(gone) || w.live(gone) {
			t.Fatalf("prefix %v: a full collection keeps the survivor's mark and frees the rest", prefix)
		}
		young, dead := w.alloc(), w.alloc()
		w.roots = []Ref{young} // old is no longer reachable: only a full collection finds that
		w.collect(true)
		switch {
		case !m.IsMarked(old) || !w.live(old):
			t.Fatalf("prefix %v: a minor collection freed or unmarked an old cell", prefix)
		case !m.IsMarked(young):
			t.Fatalf("prefix %v: a minor collection's survivor is not old", prefix)
		case w.live(dead):
			t.Fatalf("prefix %v: a minor collection kept a dead young cell", prefix)
		}
		w.collect(false)
		if w.live(old) {
			t.Fatalf("prefix %v: a full collection kept an old cell nothing reaches", prefix)
		}
	}
}

func TestGenerationalBarrier(t *testing.T) {
	w := newGenWorld(t, true, 2)
	m := w.m
	old := w.alloc()
	w.roots = []Ref{old}
	w.collect(false)
	young := w.alloc()
	m.Barrier(young)
	if len(m.Remembered()) != 0 {
		t.Fatal("a store into a young cell was remembered")
	}
	m.Barrier(old)
	m.Barrier(old)
	if len(m.Remembered()) != 1 || m.Cell(old).GCFlags&FlagRemembered == 0 {
		t.Fatalf("an old cell stored into twice is remembered once: %v", m.Remembered())
	}
	w.collect(true)
	if len(m.Remembered()) != 0 || m.Cell(old).GCFlags&FlagRemembered != 0 {
		t.Fatal("the remembered set outlived the collection")
	}
	m.Barrier(old)
	m.Free(old)
	if len(m.Remembered()) != 0 || m.IsMarked(old) {
		t.Fatal("a freed cell stays remembered or marked")
	}
	again := w.alloc()
	if again != old || m.IsMarked(again) {
		t.Fatalf("the freed block's new cell %d (old %d) is not young", again, old)
	}
}

// The barrier reads FlagOld: a minor and a full collection set it on what they mark, Unmark and
// Free clear it, MakeOld sets it, and an old cell a full collection keeps only by its pin keeps it,
// so a store into that cell is still remembered.
func TestGenerationalOldFlag(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		w := newGenWorld(t, prefix, 4)
		m := w.m
		a, b := w.alloc(), w.alloc()
		w.roots = []Ref{a}
		w.collect(true)
		if m.Cell(a).GCFlags&FlagOld == 0 || m.Cell(b).GCFlags&FlagOld != 0 {
			t.Fatalf("prefix %v: a minor collection's survivor is not old, or a fresh cell is", prefix)
		}
		c := w.alloc()
		w.roots = append(w.roots, c)
		w.collect(false)
		if m.Cell(c).GCFlags&FlagOld == 0 {
			t.Fatalf("prefix %v: a full collection's young survivor is not old", prefix)
		}
		m.Unmark(c)
		if m.Cell(c).GCFlags&FlagOld != 0 {
			t.Fatalf("prefix %v: Unmark left FlagOld", prefix)
		}
		w.collect(true)
		if !m.IsMarked(c) || m.Cell(c).GCFlags&FlagOld == 0 {
			t.Fatalf("prefix %v: a demoted cell a minor collection marks again is not old", prefix)
		}
		m.Unmark(c)
		m.MakeOld(c)
		if !m.IsMarked(c) || m.Cell(c).GCFlags&FlagOld == 0 {
			t.Fatalf("prefix %v: MakeOld did not make the cell old", prefix)
		}
		m.Pin(a)
		w.roots = []Ref{c}
		w.collect(false)
		if !m.IsMarked(a) || m.Cell(a).GCFlags&FlagOld == 0 {
			t.Fatalf("prefix %v: an old cell kept by its pin alone did not stay old (flags %#x)", prefix, m.Cell(a).GCFlags)
		}
		m.Barrier(a)
		if len(m.Remembered()) != 1 || m.Remembered()[0] != a {
			t.Fatalf("prefix %v: a store into an old pinned cell was not remembered: %v", prefix, m.Remembered())
		}
		m.Unpin(a)
		if bad, ok := m.OldFlagMismatch(); ok {
			t.Fatalf("prefix %v: cell %d's FlagOld disagrees with its mark once its pin went", prefix, bad)
		}
		m.Free(c)
		if m.Cell(c).GCFlags != 0 {
			t.Fatalf("prefix %v: Free left flags %#x", prefix, m.Cell(c).GCFlags)
		}
	}
}

// A young cell a collection keeps by its pin alone is old from then on, as a marked one, in a minor
// collection and in a full one: it leaves the young memory, which every collection walks (a Next.js
// server kept 50000 such cells young), a store into it is remembered, and once the pin goes the
// next full collection frees it.
//
// Ablate: keep such a cell young in sweepYoungSpan, or drop markPinned from Sweep — it stays unmarked
// and young.
func TestGenerationalPinnedBecomesOld(t *testing.T) {
	for _, minor := range []bool{true, false} {
		for _, prefix := range []bool{false, true} {
			w := newGenWorld(t, prefix, 5)
			m := w.m
			w.roots = []Ref{w.alloc()}
			w.collect(false)
			p := w.alloc()
			m.Pin(p)
			w.collect(minor)
			if !m.IsMarked(p) || m.Cell(p).GCFlags&FlagOld == 0 {
				t.Fatalf("minor %v prefix %v: the cell kept by its pin is not old (flags %#x)", minor, prefix, m.Cell(p).GCFlags)
			}
			if slices.ContainsFunc(m.youngSpans(), func(s span) bool { return s.lo <= uintptr(p) && uintptr(p) < s.hi }) {
				t.Fatalf("minor %v prefix %v: the cell kept by its pin is still young memory", minor, prefix)
			}
			if bad, ok := m.OldFlagMismatch(); ok {
				t.Fatalf("minor %v prefix %v: cell %d's FlagOld disagrees with its mark", minor, prefix, bad)
			}
			m.Barrier(p)
			if !slices.Contains(m.Remembered(), p) {
				t.Fatalf("minor %v prefix %v: a store into the promoted cell was not remembered", minor, prefix)
			}
			m.Unpin(p)
			w.collect(true)
			if !w.live(p) {
				t.Fatalf("minor %v prefix %v: a minor collection freed an old cell", minor, prefix)
			}
			w.collect(false)
			if w.live(p) {
				t.Fatalf("minor %v prefix %v: the full collection after the unpin kept the cell", minor, prefix)
			}
		}
	}
}

// Tenure makes every cell of the sealed prefix old for the barrier, and nothing past it.
func TestTenureSetsOldFlag(t *testing.T) {
	m := New(1<<20, 0)
	var sealed []Ref
	for i := range 5 {
		ref, err := m.Alloc(1, uint32(8+8*i))
		if err != nil {
			t.Fatal(err)
		}
		sealed = append(sealed, ref)
	}
	m.Tenure()
	young, err := m.Alloc(1, 16)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range sealed {
		if m.Cell(r).GCFlags&FlagOld == 0 {
			t.Fatalf("sealed cell %d has no FlagOld", r)
		}
	}
	if m.Cell(young).GCFlags&FlagOld != 0 {
		t.Fatal("a cell born after Tenure has FlagOld")
	}
	m.Barrier(young)
	m.Barrier(sealed[2])
	if len(m.Remembered()) != 1 || m.Remembered()[0] != sealed[2] {
		t.Fatalf("remembered %v, want only the sealed cell %d", m.Remembered(), sealed[2])
	}
}

func TestGenerationalRandomSweepOracle(t *testing.T) {
	defer SetSweepOracleForTest(true)()
	for seed := range uint64(4) {
		if err := newGenWorld(t, true, seed).run(1500); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

// A stale ref may mark a free block during a collection; the cell later born in that block must be
// young, in a minor collection's sweep as in a full one's.
func TestGenerationalStaleMarkOnFreeBlock(t *testing.T) {
	for _, minor := range []bool{false, true} {
		w := newGenWorld(t, true, 4)
		m := w.m
		w.roots = []Ref{w.alloc()}
		w.collect(false)
		x := w.alloc()
		w.alloc() // keeps x's block off the frontier
		m.Free(x)
		if minor {
			m.BeginMinor()
		} else {
			m.BeginCollection()
		}
		m.Mark(w.roots[0])
		m.Mark(x)
		if minor {
			m.SweepMinor()
		} else {
			m.Sweep()
		}
		reused := false
		for range 64 {
			if y := w.alloc(); y == x {
				if m.IsMarked(y) {
					t.Fatalf("minor %v: the cell born where a stale ref marked a free block is old", minor)
				}
				reused = true
				break
			}
		}
		if !reused {
			t.Fatalf("minor %v: the free block was never taken again", minor)
		}
	}
}

func TestGenerationalCountPrefixedYoungOnly(t *testing.T) {
	w := newGenWorld(t, true, 5)
	m := w.m
	old := []Ref{w.alloc(), w.alloc(), w.alloc()}
	w.roots = old
	w.collect(false)
	young := w.alloc()
	m.BeginMinor()
	u, _, total := m.CountPrefixed(0, 0, 0, nil, nil)
	if total != 1 || len(u) != 1 || u[0] != young {
		t.Fatalf("a minor collection's count saw %d cells, unmarked %v; want only the young %d", total, u, young)
	}
	n := 0
	m.WalkCollected(func(ref Ref, h *CellHeader) bool {
		if h.Tag != TagFree {
			n++
		}
		return true
	})
	if n != 1 {
		t.Fatalf("WalkCollected in a minor collection visited %d cells, want the young one", n)
	}
	m.Mark(young)
	m.SweepMinor()
	m.BeginCollection()
	if _, _, total := m.CountPrefixed(0, 0, 0, nil, nil); total != 4 {
		t.Fatalf("a full collection's count saw %d cells, want 4", total)
	}
	m.Sweep()
}

func TestGenerationalForgetAndUnkept(t *testing.T) {
	w := newGenWorld(t, true, 6)
	m := w.m
	old := w.alloc()
	w.roots = []Ref{old}
	w.collect(false)
	m.Barrier(old)
	m.Forget(old)
	m.Forget(old)
	if len(m.Remembered()) != 0 || m.Cell(old).GCFlags&FlagRemembered != 0 {
		t.Fatal("Forget left the cell remembered")
	}
	a, p := w.alloc(), w.alloc()
	m.Pin(p)
	m.Mark(a)
	m.Mark(p)
	reached := m.SaveMarks()
	m.Unmark(a)
	m.Unmark(p)
	if m.IsMarked(a) || m.IsMarked(p) {
		t.Fatal("Unmark left a mark")
	}
	if c, ok := m.Unkept(reached); !ok || c != a {
		t.Fatalf("Unkept = %d %v, want the unmarked, unpinned %d", c, ok, a)
	}
	m.Mark(a)
	if c, ok := m.Unkept(reached); ok {
		t.Fatalf("Unkept = %d with every reached cell marked or pinned", c)
	}
}

// paceWorld is a generational memory of 1 KB cells whose collections mark the cells it keeps.
type paceWorld struct {
	t    *testing.T
	m    *Memory
	keep []Ref
}

func newPaceWorld(t *testing.T) *paceWorld {
	m := New(64<<20, 1<<12)
	m.SetGenerational(true)
	return &paceWorld{t: t, m: m}
}

func (w *paceWorld) alloc(bytes int) []Ref {
	var refs []Ref
	for range bytes / 1024 {
		ref, err := w.m.Alloc(1, 1024-CellHeaderSize)
		if err != nil {
			w.t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	return refs
}

// collect runs a collection, minor or full, that marks the kept cells and extra, and returns what it
// left live.
func (w *paceWorld) collect(minor bool, extra ...Ref) uintptr {
	if minor {
		w.m.BeginMinor()
	} else {
		w.m.BeginCollection()
	}
	for _, ref := range append(w.keep, extra...) {
		w.m.Mark(ref)
	}
	if minor {
		w.m.SweepMinor()
	} else {
		w.m.Sweep()
	}
	return w.m.liveHeap()
}

// After a full collection the next one comes a young budget later and is minor; minor collections
// follow each young budget until the old cells grew past what the full one left by their allowance,
// half of it, and then a full one is due. Its old cells had all lived, so the next allowance is
// twice as large.
func TestGenerationalPacing(t *testing.T) {
	defer SetYoungBudgetForTest(64 << 10)()
	defer SetGrowingFactorForTest(2)()
	w := newPaceWorld(t)
	m := w.m
	w.keep = w.alloc(1 << 20)
	live := w.collect(false)
	fullAt := m.fullAt
	if fullAt != live+live>>1+64<<10 || m.gcNextAt != live+64<<10 || m.FullDue() {
		t.Fatalf("after a full collection that left %d live: next %d, full at %d, full due %v", live, m.gcNextAt, fullAt, m.FullDue())
	}
	minors := 0
	for !m.FullDue() {
		if minors++; minors > 64 {
			t.Fatalf("no full collection due after %d minor ones (live %d, full at %d)", minors, live, fullAt)
		}
		w.keep = append(w.keep, w.alloc(64<<10)...)
		live = w.collect(true)
		if want := min(live+64<<10, fullAt); m.gcNextAt != want {
			t.Fatalf("minor collection %d left %d live: next %d, want %d", minors, live, m.gcNextAt, want)
		}
	}
	if live+64<<10 <= fullAt || minors < 4 {
		t.Fatalf("a full collection due after %d minor ones, which left %d live of the %d the full one allows", minors, live, fullAt)
	}
	live = w.collect(false)
	if m.FullDue() || m.oldShift != 1 || m.fullAt != live+live>>1<<1+64<<10 || m.gcNextAt != live+64<<10 {
		t.Fatalf("after the second full collection (%d live): next %d, full at %d (was %d), shift %d, full due %v", live, m.gcNextAt, m.fullAt, fullAt, m.oldShift, m.FullDue())
	}
}

// Cells a minor collection finds live and that die old soon after (a request's working set) are
// freed by a full collection once the old cells grew by half what the last full one left, not when
// the heap controller's factor is reached.
//
// Ablate: pace sets fullAt to the controller's trigger alone (m.fullAt = m.gcNextAt).
func TestOldGarbageBounded(t *testing.T) {
	defer SetYoungBudgetForTest(64 << 10)()
	defer SetGrowingFactorForTest(4)()
	w := newPaceWorld(t)
	m := w.m
	w.keep = w.alloc(1 << 20)
	base := w.collect(false)
	fulls := 0
	for i := 0; fulls < 3; i++ {
		if i > 1000 {
			t.Fatalf("%d full collections in %d", fulls, i)
		}
		young := w.alloc(64 << 10)
		minor := !m.FullDue()
		live := w.collect(minor, young[:16]...)
		if live > base+base>>1+2*64<<10 {
			t.Fatalf("collection %d (minor %v) left %d live of %d kept: old garbage past its allowance", i, minor, live, base)
		}
		if !minor {
			fulls++
			if live > base+16<<10 {
				t.Fatalf("full collection %d left %d live, want the %d kept", fulls, live, base)
			}
		}
	}
	if m.oldShift != 0 {
		t.Fatalf("allowance doubled %d times though the old cells died", m.oldShift)
	}
}

// A program whose old cells all live (one building its data) pays few full collections: each one
// that finds its old cells lived doubles the next allowance, so their marking adds to under one and a
// half times the final heap (1.3 measured), not a geometric sum of halves (2.1).
//
// Ablate: gradeOld never doubles the allowance.
func TestLoadPhaseFulls(t *testing.T) {
	defer SetYoungBudgetForTest(256 << 10)()
	defer SetGrowingFactorForTest(4)()
	w := newPaceWorld(t)
	m := w.m
	w.keep = w.alloc(1 << 20)
	w.collect(false)
	var marked uintptr
	fulls := 0
	for m.liveHeap() < 16<<20 {
		w.keep = append(w.keep, w.alloc(256<<10)...)
		minor := !m.FullDue()
		if !minor {
			fulls++
			marked += m.liveHeap()
		}
		w.collect(minor)
	}
	if live := m.liveHeap(); 2*marked > 3*live {
		t.Fatalf("%d full collections marked %d bytes to grow the heap to %d", fulls, marked, live)
	}
}

// TestGenerationalArenaFreeLists: in generational mode the arena's free lists, which inline code pops
// without recording a span, hold only blocks of the young memory: a young cell's free goes there, and
// so does a run a minor sweep frees of a list's class, and a minor collection keeps what they hold
// young; a free of an old or demoted cell goes there too and makes its block young memory. A full
// sweep's runs go to Go's lists, and Go's allocation that takes one moves more of its class to the
// arena's list, as young memory. Inline frees turn on as without generations.
func TestGenerationalArenaFreeLists(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	m.SetGenerational(true)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	m.SetInlineFree(true)
	if *m.birthLogWord(BirthLogFreeFloor) != uint64(m.tenureBase) {
		t.Fatal("inline frees stayed off in generational mode")
	}
	const total = 8 + 32 // a body of 24 bytes: its header and prefix
	g := total / 8
	head := m.arenaHead(g)
	onGo := func(r Ref) bool { return slices.Contains(m.free[g], r-CellPrefixSize) }
	a, b, c, d, e := mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24)
	z := mustAlloc(t, m, 7, 8)
	m.Free(b)
	if *m.u32At(head) != uint32(b)-CellPrefixSize {
		t.Fatalf("head %d after a young cell's free, want its block", *m.u32At(head))
	}
	m.BeginMinor()
	for _, r := range []Ref{a, c, d, z} {
		m.TryMark(r)
	}
	m.SweepMinor()
	block := func(r Ref) uint32 { return uint32(r) - CellPrefixSize }
	if h := *m.u32At(head); h != block(e) || *m.u32At(uintptr(h) + FreeLinkOff) != block(b) || onGo(b) || onGo(e) {
		t.Fatalf("after a minor collection: head %d, Go's list %v, want the dead cell's block, then the freed one's", h, m.free[g])
	}
	young := func(rs ...Ref) {
		t.Helper()
		spans := m.youngSpans()
		for _, r := range rs {
			lo := uintptr(block(r))
			if !slices.ContainsFunc(spans, func(s span) bool { return s.lo <= lo && lo+total <= s.hi }) {
				t.Fatalf("listed block %d is not young memory (%v)", lo, spans)
			}
		}
	}
	young(b, e)
	if m.Cell(a).GCFlags&FlagOld == 0 {
		t.Fatal("the survivor is not old")
	}
	m.Free(a)
	if *m.u32At(head) != block(a) || onGo(a) {
		t.Fatalf("an old cell's free: head %d, Go's list %v, want it on the arena's", *m.u32At(head), m.free[g])
	}
	m.Unmark(c)
	if m.Cell(c).GCFlags != FlagDemoted {
		t.Fatalf("Unmark of an old cell left flags %#x, want FlagDemoted", m.Cell(c).GCFlags)
	}
	m.Free(c)
	if *m.u32At(head) != block(c) || onGo(c) {
		t.Fatalf("a demoted cell's free: head %d, Go's list %v, want it on the arena's", *m.u32At(head), m.free[g])
	}
	young(a, c)
	m.Unmark(d)
	m.MakeOld(d)
	if m.Cell(d).GCFlags != FlagOld {
		t.Fatalf("MakeOld of a demoted cell left flags %#x", m.Cell(d).GCFlags)
	}
	for _, want := range []Ref{c, a, e, b} {
		if r := mustAlloc(t, m, 7, 24); r != want {
			t.Fatalf("alloc got %d, want %d: the arena's list, last freed first", r, want)
		}
	}
	if *m.u32At(head) != 0 || len(m.free[g]) != 0 {
		t.Fatalf("head %d, Go's list %v after taking their blocks", *m.u32At(head), m.free[g])
	}
	var dead, kept []Ref
	for range 3 {
		dead = append(dead, mustAlloc(t, m, 7, 24))
		kept = append(kept, mustAlloc(t, m, 7, 24))
	}
	m.BeginCollection()
	for _, r := range append(kept, a, b, c, d, e, z) {
		m.Mark(r)
	}
	m.Sweep()
	if *m.u32At(head) != 0 || len(m.free[g]) != len(dead) {
		t.Fatalf("after a full collection: head %d, Go's list %v, want the dead cells' blocks there", *m.u32At(head), m.free[g])
	}
	r := mustAlloc(t, m, 7, 24)
	if !slices.Contains(dead, r) || len(m.free[g]) != 0 || *m.u32At(head) == 0 {
		t.Fatalf("alloc got %d (dead %v): Go's list %v, head %d, want the rest moved to the arena's", r, dead, m.free[g], *m.u32At(head))
	}
	var rest []Ref
	for _, x := range dead {
		if x != r {
			rest = append(rest, x)
		}
	}
	young(rest...)
}

// A minor sweep joins a free block of an arena list's class to the dead cells beside it, lists the run
// on its own class's list as young memory, and counts its bytes once.
func TestMinorSweepJoinsFreeBlocks(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	m.SetGenerational(true)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	const total = 8 + 32
	a, b := mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24)
	mustAlloc(t, m, 7, 24) // dies
	d := mustAlloc(t, m, 7, 24)
	m.Free(b)
	free := m.freeBytes
	m.BeginMinor()
	m.TryMark(a)
	m.TryMark(d)
	m.SweepMinor()
	block := uint32(b) - CellPrefixSize
	if h := *m.u32At(m.arenaHead(total / 8)); h != 0 {
		t.Fatalf("class %d's list holds %d after the sweep joined its block", total/8, h)
	}
	if h := *m.u32At(m.arenaHead(2 * total / 8)); h != block {
		t.Fatalf("class %d's list head %d, want the joined run at %d", 2*total/8, h, block)
	}
	if h := m.cellAt(uintptr(block)); h.Tag != TagFree || h.Size != 2*total {
		t.Fatalf("the run's header %+v, want a free block of %d bytes", *h, 2*total)
	}
	if m.freeBytes != free+total {
		t.Fatalf("free bytes %d after the sweep, want %d", m.freeBytes, free+total)
	}
	if !slices.ContainsFunc(m.youngSpans(), func(s span) bool { return s.lo <= uintptr(block) && uintptr(block)+2*total <= s.hi }) {
		t.Fatal("the listed run is not young memory")
	}
}

// A minor sweep lists refillBlocks runs of a class on the arena's list, as young memory, and the rest
// on Go's, outside it: the next minor sweep walks only those it listed, and allocation still takes
// every run, Go's list refilling the arena's.
//
// Ablate: freeRun lists every run of an arena list's class (its m.listed bound).
func TestMinorSweepListsRunsBounded(t *testing.T) {
	m := New(1<<22, 1<<12)
	m.SetCellPrefix()
	m.SetGenerational(true)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	const total, runs = 8 + 32, 3 * refillBlocks
	g := total / 8
	var live, dead []Ref
	for range runs {
		live = append(live, mustAlloc(t, m, 7, 24))
		dead = append(dead, mustAlloc(t, m, 7, 24))
	}
	live = append(live, mustAlloc(t, m, 7, 24))
	m.BeginMinor()
	for _, r := range live {
		m.TryMark(r)
	}
	m.SweepMinor()
	var arena []Ref
	for b := *m.u32At(m.arenaHead(g)); b != 0; b = *m.u32At(uintptr(b) + FreeLinkOff) {
		arena = append(arena, Ref(b))
	}
	if len(arena) != refillBlocks || len(m.free[g]) != runs-refillBlocks {
		t.Fatalf("the arena's list holds %d runs and Go's %d, want %d and %d", len(arena), len(m.free[g]), refillBlocks, runs-refillBlocks)
	}
	spans := m.youngSpans()
	young := func(b Ref) bool {
		return slices.ContainsFunc(spans, func(s span) bool { return s.lo <= uintptr(b) && uintptr(b)+total <= s.hi })
	}
	for _, b := range arena {
		if !young(b) {
			t.Fatalf("run %d on the arena's list is not young memory", b)
		}
	}
	for _, b := range m.free[g] {
		if young(b) {
			t.Fatalf("run %d on Go's list is young memory", b)
		}
	}
	frontier := m.heapNext()
	for range runs {
		if r := mustAlloc(t, m, 7, 24); !slices.Contains(dead, r) {
			t.Fatalf("alloc got %d, not a dead cell's run", r)
		}
	}
	if m.heapNext() != frontier || len(m.free[g]) != 0 {
		t.Fatalf("frontier %d (was %d), Go's list %d runs: the runs were not all taken", m.heapNext(), frontier, len(m.free[g]))
	}
}

// The minor sweep reads the bitmaps and the free blocks Go's lists hold of the young memory, never a
// dead cell; the header walk it replaced checks it at every minor collection (sweepYoungWalk), with
// the arena's free lists and without, cells of their classes and larger, with cell prefixes and
// without.
//
// Ablate: pushYoung does not note the block (youngGo).
func TestMinorSweepBitmapOracle(t *testing.T) {
	defer SetSweepOracleForTest(true)()
	for seed := range uint64(6) {
		w := newGenWorld(t, seed%3 != 2, seed)
		w.big = true
		if seed%3 == 0 {
			if err := w.m.SetBirthLog(5); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.run(2000); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

// A free block of the young memory too large for the arena's lists stays on Go's list through a
// minor sweep, which reads no dead cell: the dead cells on each side of it become runs of their own.
//
// Ablate: pushYoung does not note the block (youngGo).
func TestMinorSweepLeavesGoListedBlock(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	m.SetGenerational(true)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	const small, large = 8 + 32, 8 + 2056
	a := mustAlloc(t, m, 7, 24)
	before := mustAlloc(t, m, 7, 24) - CellPrefixSize
	big := mustAlloc(t, m, 7, 2048)
	after := mustAlloc(t, m, 7, 24) - CellPrefixSize
	d := mustAlloc(t, m, 7, 24)
	m.Free(big)
	block := big - CellPrefixSize
	m.BeginMinor()
	m.TryMark(a)
	m.TryMark(d)
	m.SweepMinor()
	for _, run := range []Ref{before, after} {
		if h := m.cellAt(uintptr(run)); h.Tag != TagFree || h.Size != small {
			t.Fatalf("the dead cell at %d is a block %+v, want a run of its own of %d bytes", run, *h, small)
		}
	}
	// The sweep's end may take the block for the allocation buffer at once (finishSweep).
	lab := m.heapNext() == uintptr(block) && m.labEnd() == uintptr(block)+large
	if h := m.cellAt(uintptr(block)); h.Tag != TagFree || h.Size != large || !lab && !slices.Contains(m.free[large/8], block) {
		t.Fatalf("the freed block %+v is neither on Go's list %v nor the allocation buffer", *h, m.free[large/8])
	}
}

// sortSpans orders packed spans by their starts, small lists and large, starts that share bytes and
// starts that do not.
func TestSortSpans(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 9))
	var tmp []uint64
	for _, n := range []int{0, 1, 200, 300, 5000} {
		for _, top := range []uint64{1 << 16, 1 << 24, 1 << 32} {
			s := make([]uint64, n)
			for i := range s {
				s[i] = packSpan(uintptr(rng.Uint64N(top)), 0) | rng.Uint64N(1<<20)
			}
			want := slices.Clone(s)
			slices.Sort(want)
			tmp = sortSpans(s, tmp)
			for i := 1; i < n; i++ {
				if s[i-1]>>32 > s[i]>>32 {
					t.Fatalf("n %d top %#x: start %#x before %#x", n, top, s[i-1]>>32, s[i]>>32)
				}
			}
			slices.Sort(s)
			if !slices.Equal(s, want) {
				t.Fatalf("n %d top %#x: the spans changed", n, top)
			}
		}
	}
}

// TestYoungBudgetGrowsAtHalfTheShare: minor collections taking 2% of the time, under the 3% the heap
// controller lets collections take but over half of it, grow the young budget.
//
// Ablate: youngShare = 1 - gcTargetMutatorUtilization -- the budget stays.
func TestYoungBudgetGrowsAtHalfTheShare(t *testing.T) {
	m := New(1<<30, 1<<12)
	m.SetGenerational(true)
	for range gcSpeedSamples {
		m.adaptYoung(0.02e6, 1e6)
	}
	if got := m.youngRoom(); got != 2*youngBudget {
		t.Fatalf("minor collections taking 2%% of the time left the budget at %d, want %d", got, 2*youngBudget)
	}
}

// TestYoungBudgetAdapts: minor collections that take over youngShare of the time double the young
// budget, up to youngMax or a quarter of the cap; under a quarter of it halves it, down to
// youngBudget; a pinned budget stays; and a minor collection paces by the budget it has.
func TestYoungBudgetAdapts(t *testing.T) {
	minors := func(m *Memory, share float64) {
		for range gcSpeedSamples {
			m.adaptYoung(share*1e6, 1e6)
		}
	}
	m := New(1<<30, 1<<12)
	m.SetGenerational(true)
	if got := m.youngRoom(); got != youngBudget {
		t.Fatalf("a fresh heap's young budget is %d, want %d", got, youngBudget)
	}
	for want := 2 * youngBudget; want <= youngMax; want *= 2 {
		minors(m, 0.2)
		if got := m.youngRoom(); got != want {
			t.Fatalf("after costly minor collections the budget is %d, want %d", got, want)
		}
	}
	minors(m, 0.2)
	if got := m.youngRoom(); got != youngMax {
		t.Fatalf("the budget grew past youngMax to %d", got)
	}
	minors(m, youngShare/2)
	if got := m.youngRoom(); got != youngMax {
		t.Fatalf("minor collections within the share moved the budget to %d", got)
	}
	minors(m, youngShare/8)
	if got := m.youngRoom(); got != youngMax/2 {
		t.Fatalf("after cheap minor collections the budget is %d, want %d", got, youngMax/2)
	}
	m.gcNextAt, m.fullAt = 1<<29, 1<<29
	m.pace(1<<20, true)
	if want := uintptr(1<<20) + youngMax/2; m.gcNextAt != want || m.fullDue {
		t.Fatalf("a minor collection paced the next at %d (full due %v), want %d", m.gcNextAt, m.fullDue, want)
	}

	small := New(64<<20, 1<<12)
	small.SetGenerational(true)
	for range 4 {
		minors(small, 0.2)
	}
	if got, want := small.youngRoom(), uintptr(64<<20)/4; got != want {
		t.Fatalf("a 64 MB heap's budget grew to %d, want %d", got, want)
	}

	defer SetYoungBudgetForTest(1 << 20)()
	pinned := New(1<<30, 1<<12)
	pinned.SetGenerational(true)
	minors(pinned, 0.5)
	if got := pinned.youngRoom(); got != 1<<20 {
		t.Fatalf("a pinned budget moved to %d", got)
	}
}
