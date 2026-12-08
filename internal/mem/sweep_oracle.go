package mem

import (
	"bytes"
	"fmt"
	"slices"
)

// The header-walking sweeps, kept as the differential oracles for the bitmap sweeps (gc.go, young.go).
// With SetSweepOracleForTest on, every Sweep clones the heap, sweeps the clone with the header walk
// and the original with the bitmap scan, and panics unless the two agree byte for byte: the backing,
// the free-list (content AND order), the frontier and the allocation buffer. Every SweepMinor does the
// same with its young memory, and what it keeps young. They are compared as the sweeps end, before
// the pacing, which times the collection: with cell prefixes, the attention word it sets is in the
// backing, and the clone's, timed later, could differ.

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
	young := m.youngAgain()
	for off := m.tenureBase; off < m.heapNext(); {
		ref, h, next := m.blockAt(off)
		w, mask := m.markBit(uintptr(ref))
		if h.Tag != TagFree && (m.pinBits[w]&mask != 0 || m.markBits[w]&mask != 0) {
			flush() // a survivor closes the free run
			if young {
				h.GCFlags &^= FlagOld
			}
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
	c.youngGo = slices.Clone(m.youngGo)
	c.demoted = slices.Clone(m.demoted)
	c.youngTmp, c.youngOut, c.keepBuf = nil, nil, nil
	return &c
}

// promoteYoungWalk is promoteYoung by a walk of every block of the young memory, kept as its oracle.
func (m *Memory) promoteYoungWalk() []span {
	var keep []span
	for _, s := range m.youngSpans() {
		for off := s.lo; off < s.hi; {
			ref, h, next := m.blockAt(off)
			switch {
			case h.Tag == TagFree:
			case m.IsMarked(ref):
				h.GCFlags |= FlagOld
			case m.IsPinned(ref):
				keep = append(keep, span{off, next})
			}
			off = next
		}
	}
	m.promoteDemoted()
	return keep
}

// sweepYoungWalk is sweepYoung by a walk of every block of the young memory, kept as its oracle.
func (m *Memory) sweepYoungWalk(keep []span) []span {
	for _, s := range m.youngSpans() {
		keep = m.sweepSpan(s.lo, s.hi, keep)
	}
	return keep
}

// sweepSpan is sweepYoungWalk over the young span [lo, hi). A free block of a class the arena keeps
// a list of is on that list, and joins the run around it; one of another class is on Go's list,
// where it stays.
func (m *Memory) sweepSpan(lo, hi uintptr, keep []span) []span {
	run := uintptr(0) // the block start of the run of dead cells being gathered, or 0
	end := func(at uintptr) {
		if run != 0 && m.freeRun(run, at) {
			keep = append(keep, span{run, at})
		}
		run = 0
	}
	for off := lo; off < hi; {
		ref, h, next := m.blockAt(off)
		if next <= off || next > m.frontier() {
			panic("mem: a young span does not walk by blocks")
		}
		switch {
		case h.Tag == TagFree:
			m.clearMarks(off, next)
			if m.arenaHead(int((next-off)>>3)) == 0 {
				end(off)
				break
			}
			m.freeBytes -= next - off // freeRun counts it again with its run
			if run == 0 {
				run = off
			}
		case m.IsMarked(ref):
			end(off)
			h.GCFlags |= FlagOld
		case m.IsPinned(ref):
			end(off)
			keep = append(keep, span{off, next})
		default:
			if run == 0 {
				run = off
			}
		}
		off = next
	}
	end(hi)
	return keep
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
