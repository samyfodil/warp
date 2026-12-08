package mem

import "testing"

// A minor collection makes no Go garbage once its buffers have grown: the young spans it walks and
// the runs it lists on the arena's free lists, which stay young, go in buffers the arena keeps
// (youngOut, keepBuf). Each round allocates cells of mixed sizes into the holes the last round left,
// keeps some marked and some pinned, and collects.
//
// Ablate: make youngSpans' answer or SweepMinor's keep list a new slice again; each round allocates.
func TestMinorCollectionNoGoAlloc(t *testing.T) {
	m := New(64<<20, 1<<12)
	m.SetCellPrefix()
	m.SetGenerational(true)
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	live := make([]Ref, 0, 4096)
	pinned := make([]Ref, 0, 256)
	round := func() {
		for _, ref := range pinned {
			m.Unpin(ref)
		}
		live, pinned = live[:0], pinned[:0]
		for i := range 3000 {
			ref, err := m.Alloc(1, uint32(16+8*(i%7)))
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case i%5 == 0:
				live = append(live, ref)
			case i%23 == 1:
				m.Pin(ref)
				pinned = append(pinned, ref)
			}
		}
		m.BeginMinor()
		for _, ref := range live {
			m.Mark(ref)
		}
		m.SweepMinor()
	}
	for range 5 {
		round()
	}
	if len(m.youngOut) < 2 || len(m.keepBuf) == 0 {
		t.Fatalf("a round walked %d young spans and listed %d runs: want several and some", len(m.youngOut), len(m.keepBuf))
	}
	if n := testing.AllocsPerRun(20, round); n != 0 {
		t.Fatalf("a round allocated %v times in Go, want 0", n)
	}
}
