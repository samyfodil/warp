package mem

import "testing"

// releaseRun makes a free run of 1 MiB at dead, its bytes 0xff, below a live anchor, and returns the
// run's bytes past its header and link: what releasePages gives back.
func releaseRun(t *testing.T) (m *Memory, dead, anchor Ref, body []byte) {
	t.Helper()
	m = New(16<<20, 0)
	if m.reserve == nil {
		t.Skip("no reservation")
	}
	dead = mustAlloc(t, m, 1, 1<<20)
	for i := range m.Body(dead) {
		m.Body(dead)[i] = 0xff
	}
	anchor = mustAlloc(t, m, 2, 8)
	return m, dead, anchor, m.mem[uintptr(dead)+FreeLinkOff+4 : uintptr(dead)+(1<<20)]
}

func zeros(b []byte) int {
	n := 0
	for _, c := range b {
		if c == 0 {
			n++
		}
	}
	return n
}

// TestSweepReleasesLargeFreeRuns checks that a sweep gives the pages of a large free run back to the
// system once a whole cycle left it free, not when the sweep that made it runs, keeping the free
// cell's header and link, and that the run is allocated again as usual.
func TestSweepReleasesLargeFreeRuns(t *testing.T) {
	m, dead, anchor, body := releaseRun(t)
	m.Mark(anchor)
	m.Sweep()
	if h := m.Cell(dead); h.Tag != TagFree {
		t.Fatalf("dead cell tag %d, want free", h.Tag)
	}
	if n := zeros(body); n != 0 {
		t.Fatalf("the sweep that made the run gave back %d bytes", n)
	}
	m.Mark(anchor)
	m.Sweep()
	if n := zeros(body); n < len(body)-2*int(sysPageSize) {
		t.Fatalf("%d of %d bytes released", n, len(body))
	}
	again := mustAlloc(t, m, 3, 1<<20)
	if again != dead {
		t.Fatalf("free run not reused: %d, want %d", again, dead)
	}
	for i, b := range m.Body(again) {
		if b != 0 {
			t.Fatalf("reused body byte %d = %#x", i, b)
		}
	}
}

// A lazy sweep gives back the pages of a run a whole cycle left free before the program can allocate
// there: a cell made in the run while the sweep is under way keeps its bytes when the sweep ends.
//
// Ablate: leave the pages to the sweep's end (drop flushReleases from sweepLazy) — the cell reads
// zero.
func TestLazySweepReleasesBeforeReuse(t *testing.T) {
	defer smallSweepChunks()()
	m, dead, anchor, body := releaseRun(t)
	live := []Ref{anchor}
	for range 64 {
		mustAlloc(t, m, 1, 64)
		live = append(live, mustAlloc(t, m, 2, 64))
	}
	mark := func() {
		for _, r := range live {
			m.Mark(r)
		}
	}
	mark()
	m.Sweep()
	m.lazySweep = true
	mark()
	m.Sweep()
	if !m.Sweeping() {
		t.Fatal("the sweep was not lazy")
	}
	c := mustAlloc(t, m, 3, 4096)
	if c < dead || uintptr(c) >= uintptr(dead)+1<<20 {
		t.Fatalf("allocated at %d, outside the run at %d", c, dead)
	}
	for i := range m.Body(c) {
		m.Body(c)[i] = 0x5a
	}
	m.FinishSweep()
	for i, b := range m.Body(c) {
		if b != 0x5a {
			t.Fatalf("byte %d of a cell allocated during the sweep = %#x after it", i, b)
		}
	}
	if n := zeros(body); n < len(body)-2*int(sysPageSize)-4096 {
		t.Fatalf("the run's pages were not given back: %d of %d bytes zero", n, len(body))
	}
}

// TestSweepKeepsReusedRuns checks that a run the program allocates from before the next sweep keeps
// its pages, and that a whole cycle with nothing allocated there then gives them back. A page given
// back reads as zeros, more of them than the cell allocated there zeroed.
func TestSweepKeepsReusedRuns(t *testing.T) {
	m, dead, anchor, body := releaseRun(t)
	m.Mark(anchor)
	m.Sweep()
	if got := mustAlloc(t, m, 3, 64); got != dead {
		t.Fatalf("allocated at %d, want the run's start %d", got, dead)
	}
	m.Mark(anchor)
	m.Sweep()
	if n := zeros(body); n >= int(sysPageSize) {
		t.Fatalf("a run reused in the cycle gave back %d bytes", n)
	}
	m.Mark(anchor)
	m.Sweep()
	if n := zeros(body); n < len(body)-2*int(sysPageSize) {
		t.Fatalf("a run a whole cycle left free: %d of %d bytes released", n, len(body))
	}
}

// TestSweepReleasesBufferRemainder checks that the part of an allocation buffer nothing was bumped
// into keeps the free-block flags of the run it was taken from: a cycle that allocated a live cell at
// the run's start leaves the rest free since the sweep that made it, and the next sweep gives it back.
func TestSweepReleasesBufferRemainder(t *testing.T) {
	m, dead, anchor, body := releaseRun(t)
	m.Mark(anchor)
	m.Sweep()
	if m.labEnd() == 0 {
		t.Skip("the run is not the allocation buffer")
	}
	small := mustAlloc(t, m, 3, 64)
	if small != dead {
		t.Fatalf("allocated at %d, want the run's start %d", small, dead)
	}
	m.Mark(anchor)
	m.Mark(small)
	m.Sweep()
	if n := zeros(body); n < len(body)-3*int(sysPageSize) {
		t.Fatalf("%d of %d bytes released", n, len(body))
	}
}

// TestReduceMemorySweepReleasesSmallFreeRuns checks that a sweep keeps the pages of a free run under
// releaseMin, and that one reducing memory gives back its whole pages.
func TestReduceMemorySweepReleasesSmallFreeRuns(t *testing.T) {
	m := New(16<<20, 0)
	if m.reserve == nil {
		t.Skip("no reservation")
	}
	a := mustAlloc(t, m, 1, 8)
	dead := mustAlloc(t, m, 1, 16<<10)
	for i := range m.Body(dead) {
		m.Body(dead)[i] = 0xff
	}
	b := mustAlloc(t, m, 2, 8)
	body := m.mem[uintptr(dead)+FreeLinkOff+4 : uintptr(dead)+(16<<10)]
	m.Mark(a)
	m.Mark(b)
	m.Sweep()
	if h := m.Cell(dead); h.Tag != TagFree {
		t.Fatalf("dead cell tag %d, want free", h.Tag)
	}
	if n := zeros(body); n != 0 {
		t.Fatalf("a sweep released %d bytes of a %d-byte run", n, len(body))
	}
	m.SetReduceMemory(true)
	m.Mark(a)
	m.Mark(b)
	m.Sweep()
	if n := zeros(body); n < len(body)-2*int(sysPageSize) {
		t.Fatalf("a sweep reducing memory released %d of %d bytes", n, len(body))
	}
}
