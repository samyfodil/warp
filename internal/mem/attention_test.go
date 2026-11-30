package mem

import (
	"math/rand"
	"testing"
)

func attnGC(m *Memory) bool { return m.Attention()>>32&uint64(AttnGC) != 0 }

// TestAttentionGCEqualsHeapPressure: across random allocation, freeing, sweeping and stress, the
// AttnGC bit is HeapPressure() at every point a safe point could look.
func TestAttentionGCEqualsHeapPressure(t *testing.T) {
	defer SetYoungBudgetForTest(1 << 14)()
	m := New(1<<22, 1<<16)
	m.SetCellPrefix()
	rng := rand.New(rand.NewSource(1))
	var live []Ref
	pressed := 0
	for i := range 40000 {
		switch rng.Intn(100) {
		case 0:
			m.SetGCStress(rng.Intn(2) == 0)
		case 1, 2:
			for _, r := range live {
				if rng.Intn(4) != 0 {
					m.Mark(r)
				}
			}
			m.Sweep()
			live = live[:0]
		case 3, 4, 5, 6:
			if n := len(live); n > 0 {
				k := rng.Intn(n)
				m.Free(live[k])
				live[k] = live[n-1]
				live = live[:n-1]
			}
		default:
			r, err := m.Alloc(uint8(1+rng.Intn(3)), uint32(rng.Intn(400)))
			if err != nil {
				m.SetGCStress(false)
				m.Sweep()
				live = live[:0]
				continue
			}
			live = append(live, r)
		}
		hp := m.HeapPressure()
		if hp {
			pressed++
		}
		if got := attnGC(m); got != hp {
			t.Fatalf("step %d: AttnGC %v, HeapPressure %v", i, got, hp)
		}
	}
	if pressed == 0 {
		t.Fatal("the run never reached heap pressure")
	}
}

// TestAttentionGCNeedsCellPrefix: a memory that also allocates inline keeps no AttnGC, so its births
// do not compute the live heap.
func TestAttentionGCNeedsCellPrefix(t *testing.T) {
	defer SetYoungBudgetForTest(4096)()
	m := New(1<<22, 1<<16)
	for !m.HeapPressure() {
		if _, err := m.Alloc(1, 56); err != nil {
			t.Fatal(err)
		}
	}
	m.SetGCStress(true)
	if attnGC(m) {
		t.Fatal("AttnGC raised on a memory without a cell prefix")
	}
}

func TestAttentionBirthMark(t *testing.T) {
	m := New(1<<20, 1<<16)
	m.SetBirthTags([]uint8{1})
	m.SetBirthMark(3)
	for i := range 3 {
		if m.AttentionRequested(AttnYoung) {
			t.Fatalf("raised after %d births", i)
		}
		if _, err := m.Alloc(1, 8); err != nil {
			t.Fatal(err)
		}
	}
	if !m.AttentionRequested(AttnYoung) {
		t.Fatal("not raised at the mark")
	}
	m.ClearAttention(AttnYoung)
	m.SetBirthMark(-1)
	if _, err := m.Alloc(1, 8); err != nil {
		t.Fatal(err)
	}
	if m.AttentionRequested(AttnYoung) {
		t.Fatal("raised with no mark")
	}
	m.SetBirthMark(2) // the list is already past it
	if !m.AttentionRequested(AttnYoung) {
		t.Fatal("a mark below the list does not raise")
	}
}

// TestAttentionSurvivesGrowAndKeepsInterrupt: the word follows a backing that moves, and the
// interrupt half is independent of the attention half.
func TestAttentionSurvivesGrowAndKeepsInterrupt(t *testing.T) {
	m := New(1<<24, 1<<12)
	m.SetAttention(AttnSwitch)
	m.RequestInterrupt()
	for m.reserve == nil && len(m.mem) < 1<<16 {
		if _, err := m.Alloc(1, 4000); err != nil {
			t.Fatal(err)
		}
	}
	if w := m.Attention(); uint32(w) != 1 || uint32(w>>32)&AttnSwitch == 0 {
		t.Fatalf("word %#x after a grow", w)
	}
	m.ClearInterrupt()
	m.ClearAttention(AttnSwitch)
	if w := m.Attention(); uint32(w) != 0 || uint32(w>>32)&AttnSwitch != 0 {
		t.Fatalf("word %#x after clears", w)
	}
}
