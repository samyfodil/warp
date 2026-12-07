//go:build unix || windows

package mem

import (
	"runtime"
	"sync/atomic"
	"testing"
	"unsafe"
)

// TestArenaCapBoundsProcessRSS pins the point of the arena cap: a hostile program that fills the
// arena must cost the PROCESS about the cap, not a multiple of it. Growing by make+copy holds the
// old and new backings at once, so a capped process could be OOM-killed instead of handing the JS
// program a clean ErrOutOfMemory. Ablate by forcing m.reserve = nil in New.
func TestArenaCapBoundsProcessRSS(t *testing.T) {
	const capBytes = 256 << 20
	runtime.GC()
	before := vmRSS(t)

	m := New(capBytes, 1<<20)
	for {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			break
		}
	}
	delta := vmRSS(t) - before
	ratio := float64(delta) / float64(capBytes)
	t.Logf("cap=%d MiB  RSS delta=%d MiB  ratio=%.2fx", capBytes>>20, delta>>20, ratio)
	if ratio > 1.3 {
		t.Fatalf("arena cap does not bound process RSS: %.2fx the cap (%d MiB for a %d MiB cap)",
			ratio, delta>>20, capBytes>>20)
	}
	runtime.KeepAlive(m)
}

// TestArenaGrowthDoesNotMoveTheBacking pins the other half: on the reserved path the arena is a
// prefix of one mapping, so growing must not relocate it. Cells hold raw offsets and the lowered
// tiers cache the base, so a moving backing is a correctness hazard, not just a copy cost.
func TestArenaGrowthDoesNotMoveTheBacking(t *testing.T) {
	m := New(64<<20, 1<<20)
	base := &m.mem[0]
	start := len(m.mem)
	for len(m.mem) == start {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			t.Fatalf("arena never grew: %v", err)
		}
	}
	if &m.mem[0] != base {
		t.Fatal("grow relocated the backing on the reserved path")
	}
}

// TestReleaseGivesTheArenaBack: Release hands what the arena wrote back to the system at once, not
// when the Memory becomes unreachable, and an interrupt after it still lands in the header. Ablate by
// making decommit a no-op.
func TestReleaseGivesTheArenaBack(t *testing.T) {
	const capBytes = 256 << 20
	m := New(capBytes, 1<<20)
	for {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			break
		}
	}
	before := vmRSS(t)
	m.Release()
	after := vmRSS(t)
	t.Logf("RSS %d MiB -> %d MiB", before>>20, after>>20)
	if after+capBytes/2 > before {
		t.Fatalf("Release gave back %d MiB of a full %d MiB arena", (before-min(before, after))>>20, capBytes>>20)
	}
	m.RequestInterrupt()
	if !m.InterruptRequested() {
		t.Fatal("an interrupt after Release was lost")
	}
	m.Release()
	if m.markBits != nil || len(m.mem) > HeaderSize+65536 {
		t.Fatalf("a second Release left %d bytes and %d mark words", len(m.mem), len(m.markBits))
	}
	runtime.KeepAlive(m)
}

var staleRunner uintptr

// TestReleaseForgetsTheRunner: after Release, an interrupt from another goroutine no longer writes
// the preemption word of the goroutine that last ran the arena's code, which may run something else
// by then. Ablate by dropping Release's ForgetRunner.
func TestReleaseForgetsTheRunner(t *testing.T) {
	old := atomic.LoadUintptr(&preemptValue)
	SetPreemptValue(0xdead)
	defer SetPreemptValue(old)
	m := New(16<<20, 1<<20)
	atomic.StorePointer((*unsafe.Pointer)(unsafe.Add(atomic.LoadPointer(&m.intrPtr), HdrGPreempt-HdrInterrupt)), unsafe.Pointer(&staleRunner))
	m.RequestInterrupt()
	if atomic.LoadUintptr(&staleRunner) != 0xdead {
		t.Fatal("the probe's runner word was not written before Release")
	}
	atomic.StoreUintptr(&staleRunner, 0)
	m.Release()
	m.RequestInterrupt()
	m.PreemptRunner()
	if v := atomic.LoadUintptr(&staleRunner); v != 0 {
		t.Fatalf("an interrupt after Release wrote the old runner's word: %#x", v)
	}
}

// TestSweepTrimsTheTail: a full sweep after a peak gives the backing past the frontier back, less
// its slack, and the arena grows into the reservation again after. Ablate by dropping Sweep's
// trimTail.
func TestSweepTrimsTheTail(t *testing.T) {
	const capBytes = 512 << 20
	m := New(capBytes, 1<<20)
	base := vmRSS(t)
	for len(m.mem) < 256<<20 {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			t.Fatal(err)
		}
	}
	peak := len(m.mem)
	before := vmRSS(t)
	m.Sweep() // nothing is marked: every cell dies, and the frontier falls to the heap's base
	after := vmRSS(t)
	t.Logf("backing %d MiB -> %d MiB, RSS %d MiB -> %d MiB over %d MiB", peak>>20, len(m.mem)>>20, before>>20, after>>20, base>>20)
	if len(m.mem) > peak/4 {
		t.Fatalf("the sweep kept %d MiB of a %d MiB backing over an empty heap", len(m.mem)>>20, peak>>20)
	}
	// Against what the process held before the fill, since arenas earlier tests dropped stay mapped
	// until a Go collection runs their cleanups.
	if after-min(after, base) > (before-min(before, base))/2 {
		t.Fatalf("the trimmed tail is still resident: RSS %d MiB -> %d MiB over %d MiB", before>>20, after>>20, base>>20)
	}
	for len(m.mem) < 64<<20 {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			t.Fatalf("the arena did not grow again after the trim: %v", err)
		}
	}
	runtime.KeepAlive(m)
}

// TestBitmapsGrowInPlace pins that on the reserved path the mark and pin bitmaps are prefixes of their
// own reservation, as the backing is of its: a grow lengthens them without a copy, and they are not
// Go heap that the Go collector paces by.
func TestBitmapsGrowInPlace(t *testing.T) {
	m := New(64<<20, 1<<20)
	first, err := m.Alloc(1, 64)
	if err != nil {
		t.Fatal(err)
	}
	m.Mark(first)
	m.Pin(first)
	marks, pins := &m.markBits[0], &m.pinBits[0]
	start := len(m.markBits)
	for len(m.markBits) == start {
		if _, err := m.Alloc(1, 4096-cellHeaderSize); err != nil {
			t.Fatalf("bitmaps never grew: %v", err)
		}
	}
	if &m.markBits[0] != marks || &m.pinBits[0] != pins {
		t.Fatal("grow copied the bitmaps on the reserved path")
	}
	if !m.IsMarked(first) || !m.IsPinned(first) {
		t.Fatal("grow lost a mark or a pin")
	}
}

// TestOutsideIsNotGoHeap pins that Outside's bytes are zeroed, writable and not Go heap: the Go
// collector neither counts them nor paces itself by them.
func TestOutsideIsNotGoHeap(t *testing.T) {
	const n = 64 << 20
	owner := new(int)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	b := Outside(owner, n)
	runtime.ReadMemStats(&after)
	if len(b) != n {
		t.Fatalf("Outside gave %d bytes, want %d", len(b), n)
	}
	if d := int64(after.HeapAlloc) - int64(before.HeapAlloc); d > n/4 {
		t.Fatalf("the Go heap grew %d bytes for %d outside it", d, n)
	}
	if b[0] != 0 || b[n-1] != 0 {
		t.Fatal("Outside's bytes are not zero")
	}
	b[0], b[n-1] = 1, 2
	runtime.KeepAlive(owner)
}
