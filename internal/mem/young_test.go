package mem

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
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
	roots   []Ref
	stamp   map[Ref]uint32
	slots   map[Ref]*[genSlots]Ref
	rc      map[Ref]int
	next    uint32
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
	if w.rc[ref]--; w.rc[ref] == 0 && w.rng.IntN(2) == 0 {
		kids := *w.slots[ref]
		delete(w.stamp, ref)
		delete(w.slots, ref)
		delete(w.rc, ref)
		w.m.Free(ref)
		for _, k := range kids {
			w.drop(k)
		}
	}
}

// reachable is what the shadow graph reaches from the roots.
func (w *genWorld) reachable() []Ref {
	seen := map[Ref]bool{}
	var out []Ref
	stack := append([]Ref(nil), w.roots...)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == 0 || seen[r] {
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

// collect marks from the roots (and, in a minor collection, through the remembered cells) and sweeps.
func (w *genWorld) collect(minor bool) {
	m := w.m
	var stack []Ref
	if minor {
		m.BeginMinor()
		for _, r := range m.Remembered() {
			for i := range genSlots {
				stack = append(stack, Ref(binary.LittleEndian.Uint32(m.Body(r)[4+4*i:])))
			}
		}
	} else {
		m.BeginCollection()
	}
	stack = append(stack, w.roots...)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == 0 || !m.TryMark(r) {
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

// check reports the first reachable cell the heap no longer holds as the shadow says, or a cell the
// collection should have freed: unreachable and, after a minor collection, young.
func (w *genWorld) check(minor bool) error {
	if c, bad := w.m.OldFlagMismatch(); bad {
		return fmt.Errorf("cell %d: FlagOld %v, marked %v", c, w.m.Cell(c).GCFlags&FlagOld != 0, w.m.IsMarked(c))
	}
	cells := map[Ref]bool{}
	w.m.Walk(func(ref Ref, h *CellHeader) bool {
		cells[ref] = h.Tag == 1
		return true
	})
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
	if len(cells) == 0 {
		return fmt.Errorf("the heap does not walk")
	}
	reach := map[Ref]bool{}
	for _, r := range w.reachable() {
		reach[r] = true
	}
	for r, live := range cells {
		if live && !reach[r] && !(minor && w.m.IsMarked(r)) {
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
	for s := range steps {
		live := w.reachable()
		holder := live[w.rng.IntN(len(live))]
		switch op := w.rng.IntN(10); {
		case op < 5:
			w.store(holder, w.rng.IntN(genSlots), w.alloc())
		case op < 8:
			w.store(holder, w.rng.IntN(genSlots), live[w.rng.IntN(len(live))])
		case op < 9:
			w.store(holder, w.rng.IntN(genSlots), 0)
		default:
			w.alloc() // garbage at once
		}
		if s%7 == 6 {
			minor := s%28 != 27
			w.collect(minor)
			if err := w.check(minor); err != nil {
				return fmt.Errorf("step %d: %w", s, err)
			}
		}
	}
	return nil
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

// A young cell a full collection keeps only by its pin stays young and in the young spans, so a
// later collection that marks it makes it old.
func TestGenerationalPinnedYoungAcrossFull(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		w := newGenWorld(t, prefix, 5)
		m := w.m
		w.roots = []Ref{w.alloc()}
		p := w.alloc()
		m.Pin(p)
		w.collect(false)
		if m.IsMarked(p) || m.Cell(p).GCFlags&FlagOld != 0 {
			t.Fatalf("prefix %v: a pinned young cell nothing reaches became old", prefix)
		}
		w.roots = append(w.roots, p)
		w.collect(true)
		if !m.IsMarked(p) || m.Cell(p).GCFlags&FlagOld == 0 {
			t.Fatalf("prefix %v: the pinned cell a minor collection marks is not old (flags %#x)", prefix, m.Cell(p).GCFlags)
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

func TestGenerationalPinnedStaysYoung(t *testing.T) {
	w := newGenWorld(t, true, 3)
	m := w.m
	w.roots = []Ref{w.alloc()}
	w.collect(false)
	p := w.alloc()
	m.Pin(p)
	w.collect(true)
	w.collect(true)
	if !w.live(p) || m.IsMarked(p) {
		t.Fatal("a pinned young cell must live through minor collections unmarked")
	}
	m.Unpin(p)
	w.collect(true)
	if w.live(p) {
		t.Fatal("an unpinned young cell nothing reaches outlived a minor collection")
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
