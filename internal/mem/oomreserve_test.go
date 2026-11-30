package mem

import (
	"errors"
	"testing"
)

// The OOM reserve: allocation stops short of the cap by the reserve until one fails, which opens it so
// a cell still fits at the frontier however fragmented the rest is; a sweep that frees the frontier
// below it closes it again, the backing included.
func TestOOMReserve(t *testing.T) {
	m := New(1<<20, 1<<12)
	r := m.oomReserve
	if r == 0 || r > oomReserveMax {
		t.Fatalf("reserve %d", r)
	}
	fill := func() {
		t.Helper()
		for {
			if _, err := m.Alloc(1, 4000); err != nil {
				if !errors.Is(err, ErrOutOfMemory) {
					t.Fatal(err)
				}
				break
			}
		}
	}
	fill()
	if next := m.heapNext(); next > m.cap-r || uintptr(len(m.mem)) > m.cap-r {
		t.Fatalf("frontier %d, backing %d: past the reserve at %d", next, len(m.mem), m.cap-r)
	}
	if !m.reserveOpen {
		t.Fatal("a failed allocation left the reserve closed")
	}
	for range r / 2048 {
		if _, err := m.Alloc(1, 1000); err != nil {
			t.Fatalf("the open reserve refused a cell: %v", err)
		}
	}

	m.Sweep()
	if m.reserveOpen || uintptr(len(m.mem)) > m.cap-r {
		t.Fatalf("a sweep that freed everything left the reserve open (backing %d)", len(m.mem))
	}
	fill()
	if m.heapNext() > m.cap-r {
		t.Fatal("the closed reserve was allocated from")
	}

	// A heap still past the reserve after the sweep keeps it open: pinned cells fill it.
	for fails := 0; fails < 2; {
		ref, err := m.Alloc(1, 1000)
		if err != nil {
			fails++
			continue
		}
		m.Pin(ref)
	}
	m.Sweep()
	if !m.reserveOpen {
		t.Fatal("the reserve closed under a frontier past it")
	}
}

// An arena too small to spare a reserve has none.
func TestOOMReserveTinyArena(t *testing.T) {
	m := New(pageSize+nullZone+64, 0)
	if m.oomReserve != 0 && uintptr(len(m.mem))+m.oomReserve > m.cap {
		t.Fatalf("reserve %d does not fit beside the initial backing %d of %d", m.oomReserve, len(m.mem), m.cap)
	}
}
