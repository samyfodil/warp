//go:build unix || windows

package mem

import (
	"runtime"
	"testing"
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
	runtime.KeepAlive(m)
}
