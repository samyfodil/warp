package mem

import (
	"fmt"
	"math/bits"
	"slices"
)

// Marks is a copy of the mark bitmap and its summary, for a test that marks the same heap twice.
type Marks struct {
	base       uintptr
	words, sum []uint64
}

// SaveMarks copies the mark bitmap.
func (m *Memory) SaveMarks() Marks {
	return Marks{m.heapBase, slices.Clone(m.markBits), slices.Clone(m.markSum)}
}

// RestoreMarks puts back a bitmap SaveMarks copied while the heap had its present size.
func (m *Memory) RestoreMarks(s Marks) {
	if len(s.words) != len(m.markBits) || len(s.sum) != len(m.markSum) {
		panic("mem: RestoreMarks of a bitmap of another size")
	}
	copy(m.markBits, s.words)
	copy(m.markSum, s.sum)
}

// Diff describes the first difference between two copies of a bitmap, or is empty.
func (s Marks) Diff(o Marks) string {
	if len(s.words) != len(o.words) {
		return fmt.Sprintf("bitmaps of %d and %d words", len(s.words), len(o.words))
	}
	for w := range s.words {
		if d := s.words[w] ^ o.words[w]; d != 0 {
			g := uintptr(w)*64 + uintptr(bits.TrailingZeros64(d))
			return fmt.Sprintf("cell %#x marked %v, %v", s.base+g*8, s.words[w]&(d&-d) != 0, o.words[w]&(d&-d) != 0)
		}
	}
	for w := range s.sum {
		if s.sum[w] != o.sum[w] {
			return fmt.Sprintf("summary word %d: %#x, %#x", w, s.sum[w], o.sum[w])
		}
	}
	return ""
}

// DiffAbove is Diff for the cells at or above from, and ignores the summary.
func (s Marks) DiffAbove(o Marks, from Ref) string {
	if len(s.words) != len(o.words) {
		return fmt.Sprintf("bitmaps of %d and %d words", len(s.words), len(o.words))
	}
	first := (uintptr(from) - s.base) / 8
	for w := first / 64; w < uintptr(len(s.words)); w++ {
		d := s.words[w] ^ o.words[w]
		if w == first/64 {
			d &^= 1<<(first%64) - 1
		}
		if d != 0 {
			g := w*64 + uintptr(bits.TrailingZeros64(d))
			return fmt.Sprintf("cell %#x marked %v, %v", s.base+g*8, s.words[w]&(d&-d) != 0, o.words[w]&(d&-d) != 0)
		}
	}
	return ""
}

// Unkept is the first cell o marks that the memory neither marks nor pins: one a sweep would free
// now although the marking o saved reached it.
func (m *Memory) Unkept(o Marks) (Ref, bool) {
	for w, x := range o.words[:min(len(o.words), len(m.markBits))] {
		if d := x &^ (m.markBits[w] | m.pinBits[w]); d != 0 {
			return Ref(m.heapBase + uintptr(w*64+bits.TrailingZeros64(d))*8), true
		}
	}
	return 0, false
}
