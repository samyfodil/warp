package mem

import "testing"

func newIncrementalWorld(t *testing.T, gen, prefix bool, seed uint64) *genWorld {
	w := newGenWorld(t, prefix, seed)
	if !gen {
		w.m.SetGenerational(false)
	}
	w.incremental = true
	return w
}

// Marking in steps between the mutator's keeps what the roots reach, with and without generational
// mode, a cell prefix and a sealed prefix: the barrier remembers the marked cells stored into, a freed
// cell's mark goes with it, and the sweep leaves the default mode's survivors young.
func TestIncrementalRandom(t *testing.T) {
	for _, gen := range []bool{false, true} {
		for _, prefix := range []bool{false, true} {
			for _, tenure := range []int{0, 400} {
				for seed := range uint64(10) {
					w := newIncrementalWorld(t, gen, prefix, seed)
					w.tenure = tenure
					if err := w.run(3000); err != nil {
						t.Fatalf("gen %v prefix %v tenure %d seed %d: %v", gen, prefix, tenure, seed, err)
					}
				}
			}
		}
	}
}

func TestIncrementalRandomSweepOracle(t *testing.T) {
	defer SetSweepOracleForTest(true)()
	for _, gen := range []bool{false, true} {
		for seed := range uint64(3) {
			if err := newIncrementalWorld(t, gen, true, seed).run(1500); err != nil {
				t.Fatalf("gen %v seed %d: %v", gen, seed, err)
			}
		}
	}
}

// Without the barrier, a cell stored only into one already scanned is lost: the random test must see
// it.
func TestIncrementalRandomNeedsBarrier(t *testing.T) {
	for _, gen := range []bool{false, true} {
		failed := false
		for seed := range uint64(20) {
			w := newIncrementalWorld(t, gen, false, seed)
			w.barrier = false
			if w.run(3000) != nil {
				failed = true
				break
			}
		}
		if !failed {
			t.Fatalf("gen %v: no seed lost a cell without the barrier", gen)
		}
	}
}

// A mark sets FlagOld while marking, a free block is never marked, and a freed cell loses its mark.
// In generational mode a cell the mark marked is old between its steps, a young one stays young,
// and an old one the mark has not reached stays old.
func TestIncrementalMarkAndFree(t *testing.T) {
	for _, gen := range []bool{false, true} {
		m := New(1<<20, 1<<12)
		m.SetGenerational(gen)
		alloc := func() Ref {
			ref, err := m.Alloc(1, 16)
			if err != nil {
				t.Fatal(err)
			}
			return ref
		}
		a, b, dead, old, young := alloc(), alloc(), alloc(), alloc(), alloc()
		m.Free(dead)
		if gen {
			m.MakeOld(old)
		}
		m.BeginMarking()
		m.BeginStep()
		if !m.TryMarkOld(a) || m.Cell(a).GCFlags&FlagOld == 0 {
			t.Fatalf("gen %v: a mark while marking left FlagOld off", gen)
		}
		if m.TryMarkOld(dead) || m.IsMarked(dead) {
			t.Fatalf("gen %v: a free block was marked", gen)
		}
		m.MarkOld(dead)
		if m.IsMarked(dead) {
			t.Fatalf("gen %v: Mark marked a free block", gen)
		}
		if gen && m.IsMarked(old) {
			t.Fatalf("gen %v: an old cell is marked before the mark reached it", gen)
		}
		m.EndStep()
		if gen && (!m.IsOld(a) || !m.IsOld(old) || m.IsOld(young)) {
			t.Fatalf("gen %v: between steps a marked cell old %v, an old one %v, a young one %v", gen, m.IsOld(a), m.IsOld(old), m.IsOld(young))
		}
		m.Barrier(a)
		if len(m.Remembered()) != 1 {
			t.Fatalf("gen %v: a store into a marked cell was not remembered", gen)
		}
		m.BeginStep()
		m.MarkOld(b)
		m.EndStep()
		m.Free(b)
		m.BeginStep()
		if m.IsMarked(b) {
			t.Fatalf("gen %v: a cell freed while marking kept its mark", gen)
		}
		m.EndStep()
		if m.IsMarked(b) {
			t.Fatalf("gen %v: a cell freed while marking stayed old", gen)
		}
		m.BeginCollection()
		m.Sweep()
		if m.Marking() || len(m.Remembered()) != 0 {
			t.Fatalf("gen %v: the sweep left marking %v, %d remembered", gen, m.Marking(), len(m.Remembered()))
		}
		if old := m.Cell(a).GCFlags&FlagOld != 0; old != gen {
			t.Fatalf("gen %v: a survivor's FlagOld is %v", gen, old)
		}
	}
}

// A mark begins early enough that its steps, a step's budget every markStepAlloc, scan the live heap
// in half the room before the trigger, and at least a quarter of the way to it; a heap one step scans
// is marked in one pause; and the steps grow to scan what is left before the mark's end (docs/83 §6).
func TestMarkPacing(t *testing.T) {
	m := New(64<<20, 1<<20)
	m.SetIncremental(true)
	m.markSpeed.add(2<<20, 1e6) // a step scans 1 MB
	pace := func(live, trigger uintptr) (begin, end uintptr) {
		m.gcNextAt = trigger
		m.paceMarking(live)
		return m.gcNextAt, m.markEndAt
	}
	if b, e := pace(8<<20, 40<<20); e != 40<<20 || b != 40<<20-2*9*markStepAlloc {
		t.Errorf("8 MB live, trigger at 40 MB: mark from %d to %d, want 9 steps' room twice", b, e)
	}
	if b, e := pace(8<<20, 12<<20); e != 12<<20 || b != 9<<20 {
		t.Errorf("8 MB live, trigger at 12 MB: mark from %d to %d, want a quarter of the way", b, e)
	}
	if b, e := pace(1<<20, 40<<20); e != 0 || b != 40<<20 {
		t.Errorf("1 MB live: mark from %d to %d, want one pause", b, e)
	}

	m.markEndAt = m.liveHeap() + 4*markStepAlloc
	m.markWork, m.markScanned = 16<<20, 0
	if b := m.StepBudget(); b != 4<<20 {
		t.Errorf("16 MB left, 4 steps to the end: step budget %d, want 4 MB", b)
	}
	m.markScanned = 15 << 20
	if b := m.StepBudget(); b != 1<<20 {
		t.Errorf("1 MB left: step budget %d, want the measured 1 MB", b)
	}
}

// A collection that ends an incremental mark is futile or not by the heap the mark began with: what
// the program allocated while it marked was born marked, and no collection could have freed it. A
// Python program whose collection freed an eighth of the heap its mark began with, the program
// having allocated more meanwhile, backed off by cap/16, and its old generation never reached the
// trigger of another full collection.
//
// Ablate: judge futility by liveBefore in setTrigger (basis := liveBefore alone).
func TestIncrementalFutilityFromMarkBegin(t *testing.T) {
	defer SetGrowingFactorForTest(1.1)()
	defer SetYoungBudgetForTest(256 << 10)()
	for _, gen := range []bool{false, true} {
		m := New(64<<20, 1<<12)
		m.SetGenerational(gen)
		m.SetIncremental(true)
		alloc := func(bytes int) (refs []Ref) {
			for range bytes / 1024 {
				refs = append(refs, mustAlloc(t, m, 1, 1024-CellHeaderSize))
			}
			return refs
		}
		live := alloc(6 << 20)
		alloc(1 << 20)
		m.BeginMarking()
		m.BeginStep()
		for _, r := range live {
			m.MarkOld(r)
		}
		m.EndStep()
		live = append(live, alloc(2<<20)...)
		m.BeginCollection()
		for _, r := range live {
			m.Mark(r)
		}
		m.Sweep()
		m.FinishSweep()
		trigger := m.gcNextAt
		if gen {
			trigger = m.fullAt
		}
		if after := m.liveHeap(); trigger >= after+m.cap/16 {
			t.Errorf("gen %v: a collection that freed an eighth of the heap its mark began with backed off: full trigger %d, %d live", gen, trigger, after)
		}
	}
}
