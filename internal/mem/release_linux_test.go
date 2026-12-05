package mem

import "testing"

// TestSweepReleasesLargeFreeRuns checks that a sweep gives the pages of a large dead cell back to the
// system, keeping the free cell's header and link, and that the run is allocated again as usual.
func TestSweepReleasesLargeFreeRuns(t *testing.T) {
	m := New(16<<20, 0)
	if m.reserve == nil {
		t.Skip("no reservation")
	}
	dead := mustAlloc(t, m, 1, 1<<20)
	for i := range m.Body(dead) {
		m.Body(dead)[i] = 0xff
	}
	anchor := mustAlloc(t, m, 2, 8)
	m.Mark(anchor)
	m.Sweep()
	if h := m.Cell(dead); h.Tag != TagFree {
		t.Fatalf("dead cell tag %d, want free", h.Tag)
	}
	body := m.mem[uintptr(dead)+FreeLinkOff+4 : uintptr(dead)+(1<<20)]
	zero := 0
	for _, b := range body {
		if b == 0 {
			zero++
		}
	}
	if zero < len(body)-2*int(sysPageSize) {
		t.Fatalf("%d of %d bytes released", zero, len(body))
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
