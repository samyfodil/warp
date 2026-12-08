package mem

import (
	"bytes"
	"fmt"
	"slices"
)

// The header-walking sweep, kept as the differential oracle for the bitmap sweep (gc.go).
// With SetSweepOracleForTest on, every Sweep clones the heap, sweeps the clone with the header walk
// and the original with the bitmap scan, and panics unless the two agree byte for byte: the backing,
// the free-list (content AND order), the frontier, the allocation buffer and the pacing state.

// sweepOracle gates the differential check in Sweep. Test-only; never set in production.
var sweepOracle bool

// SetSweepOracleForTest turns on Sweep's differential check against the header-walking oracle.
func SetSweepOracleForTest(on bool) (restore func()) {
	old := sweepOracle
	sweepOracle = on
	return func() { sweepOracle = old }
}

// sweepHeaderWalk walks EVERY cell in [tenureBase, heapNext) by its
// header's Size and coalesces runs of TagFree and dead (unmarked, unpinned) cells. O(heap).
func (m *Memory) sweepHeaderWalk() {
	var runStart, runSize uintptr
	flush := func() {
		if runSize != 0 {
			m.freeRun(runStart, runStart+runSize)
		}
		runSize = 0
	}
	for off := m.tenureBase; off < m.heapNext(); {
		ref, h, next := m.blockAt(off)
		w, mask := m.markBit(uintptr(ref))
		if h.Tag != TagFree && (m.pinBits[w]&mask != 0 || m.markBits[w]&mask != 0) {
			flush() // a survivor closes the free run
		} else {
			if h.Tag == TagFree && m.generational {
				m.clearMark(ref)
			}
			if runSize == 0 {
				runStart = off
			}
			runSize += next - off
		}
		off = next
	}
	flush()
}

// cloneForOracle deep-copies everything a sweep reads or writes. The clone's backing is a plain Go
// slice (no reservation), which the header words and cells live in exactly as in the original.
func (m *Memory) cloneForOracle() *Memory {
	c := *m
	c.mem = bytes.Clone(m.mem)
	c.reserve = nil
	c.side = nil
	c.markBits = slices.Clone(m.markBits)
	c.pinBits = slices.Clone(m.pinBits)
	c.markSum = slices.Clone(m.markSum)
	c.pinSum = slices.Clone(m.pinSum)
	c.free = make([][]Ref, len(m.free))
	for g := range m.free {
		c.free[g] = slices.Clone(m.free[g])
	}
	for k := range m.freeLarge {
		c.freeLarge[k] = slices.Clone(m.freeLarge[k])
	}
	c.remembered = slices.Clone(m.remembered)
	c.young = slices.Clone(m.young)
	return &c
}

// diffSweep compares the state two sweeps left behind and describes the first difference ("" when
// they agree).
func (m *Memory) diffSweep(o *Memory) string {
	if !bytes.Equal(m.mem, o.mem) {
		i := firstDiff(m.mem, o.mem)
		return fmt.Sprintf("backing differs at offset %d (bitmap %#x, oracle %#x)", i, m.mem[i], o.mem[i])
	}
	switch {
	case m.labEnd() != o.labEnd() || m.top != o.top:
		return fmt.Sprintf("allocation buffer: bitmap end=%d top=%d, oracle end=%d top=%d", m.labEnd(), m.top, o.labEnd(), o.top)
	case m.freeBytes != o.freeBytes:
		return fmt.Sprintf("freeBytes: bitmap %d, oracle %d", m.freeBytes, o.freeBytes)
	case m.freeBits != o.freeBits:
		return "freeBits differ"
	case m.largeBits != o.largeBits:
		return "largeBits differ"
	case m.gcNextAt != o.gcNextAt || m.heapNextAtSweep != o.heapNextAtSweep:
		return "pacing state differs"
	case !slices.Equal(m.markBits, o.markBits) || !slices.Equal(m.pinBits, o.pinBits):
		return "bitmaps differ"
	}
	for c := range m.freeLarge {
		if !slices.Equal(m.freeLarge[c], o.freeLarge[c]) {
			return fmt.Sprintf("freeLarge class %d: bitmap %v, oracle %v", c, m.freeLarge[c], o.freeLarge[c])
		}
	}
	for g := range m.free {
		if !slices.Equal(m.free[g], o.free[g]) {
			return fmt.Sprintf("free[%d]: bitmap %v, oracle %v", g, m.free[g], o.free[g])
		}
	}
	return ""
}

func firstDiff(a, b []byte) int {
	if len(a) != len(b) {
		return min(len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			return i
		}
	}
	return 0
}
