package mem

import "testing"

// ── Heap allocation ───────────────────────────────────────────────────────────

// BenchmarkAllocBump measures the bump-allocator fast path (no free-list hit).
// A fresh Memory is used each iteration so the free-list is always empty.
func BenchmarkAllocBump(b *testing.B) {
	for _, body := range []uint32{0, 8, 32, 128} {
		b.Run(byteSuffix(body), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := New(1<<28, 0) // 256 MiB cap; no stack
				for {
					if _, err := m.Alloc(1, body); err != nil {
						break
					}
				}
			}
		})
	}
}

// BenchmarkAllocFreelistReuse measures the free-list reuse path: alloc one cell,
// free it, then repeatedly alloc+free the same size so every alloc hits the list.
func BenchmarkAllocFreelistReuse(b *testing.B) {
	for _, body := range []uint32{0, 8, 32, 128} {
		b.Run(byteSuffix(body), func(b *testing.B) {
			m := New(1<<20, 0)
			ref, _ := m.Alloc(1, body)
			m.Free(ref)
			b.ResetTimer()
			b.ReportAllocs()
			for b.Loop() {
				r, _ := m.Alloc(1, body)
				m.Free(r)
			}
		})
	}
}

// BenchmarkAllocN allocates N cells in a single timing window to amortise loop
// overhead; useful for measuring sustained throughput.
func BenchmarkAllocN(b *testing.B) {
	const body = 16
	b.ReportAllocs()
	for b.Loop() {
		m := New(64<<20, 0) // 64 MiB
		for {
			if _, err := m.Alloc(1, body); err != nil {
				break
			}
		}
	}
}

// ── Stack push / pop ──────────────────────────────────────────────────────────

// BenchmarkPushPop measures a push+pop pair for different window sizes.
func BenchmarkPushPop(b *testing.B) {
	for _, slots := range []uint32{0, 4, 16, 64} {
		b.Run(slotSuffix(slots), func(b *testing.B) {
			m := New(2<<20, 1<<20)
			b.ResetTimer()
			b.ReportAllocs()
			for b.Loop() {
				ref, _ := m.PushFrame(slots)
				m.PopFrame(ref)
			}
		})
	}
}

// BenchmarkPushDepth measures the cost of pushing a deep call stack.
func BenchmarkPushDepth(b *testing.B) {
	const depth = 1000
	const slots = 8
	b.ReportAllocs()
	for b.Loop() {
		m := New(1<<24, 1<<20)
		frames := make([]Ref, 0, depth)
		for range depth {
			ref, _ := m.PushFrame(slots)
			frames = append(frames, ref)
		}
		for i := depth - 1; i >= 0; i-- {
			m.PopFrame(frames[i])
		}
	}
}

// ── Value access ──────────────────────────────────────────────────────────────

// BenchmarkReadUint64 measures zero-copy 8-byte reads from memory.
func BenchmarkReadUint64(b *testing.B) {
	m := New(1<<20, 0)
	ref, _ := m.Alloc(1, 8)
	off := Ref(int(ref) + cellHeaderSize)
	m.WriteUint64(off, 0xdeadbeef)
	b.ResetTimer()
	b.ReportAllocs()
	var sink uint64
	for b.Loop() {
		sink = m.ReadUint64(off)
	}
	_ = sink
}

// BenchmarkWriteUint64 measures zero-copy 8-byte writes into memory.
func BenchmarkWriteUint64(b *testing.B) {
	m := New(1<<20, 0)
	ref, _ := m.Alloc(1, 8)
	off := Ref(int(ref) + cellHeaderSize)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.WriteUint64(off, 0xdeadbeef)
	}
}

// ── GC: Mark + Sweep ─────────────────────────────────────────────────────────

// BenchmarkMarkSweep measures a full GC cycle (mark all + sweep) over N live cells.
func BenchmarkMarkSweep(b *testing.B) {
	for _, n := range []int{100, 1_000, 10_000} {
		b.Run(countSuffix(n), func(b *testing.B) {
			m := New(64<<20, 0)
			refs := make([]Ref, n)
			for i := range refs {
				refs[i], _ = m.Alloc(1, 16)
			}
			b.ResetTimer()
			b.ReportAllocs()
			for b.Loop() {
				for _, r := range refs {
					m.Mark(r)
				}
				m.Sweep()
			}
		})
	}
}

// BenchmarkSweepAllDead measures sweep performance when every cell is unmarked
// (maximum reclaim work: every cell is freed to the free-list).
func BenchmarkSweepAllDead(b *testing.B) {
	for _, n := range []int{100, 1_000, 10_000} {
		b.Run(countSuffix(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := New(64<<20, 0)
				for range n {
					m.Alloc(1, 16) //nolint:errcheck
				}
				m.Sweep() // no marks → everything freed
			}
		})
	}
}

// ── Walk ──────────────────────────────────────────────────────────────────────

// BenchmarkWalk measures heap traversal throughput for different cell counts.
func BenchmarkWalk(b *testing.B) {
	for _, n := range []int{100, 1_000, 10_000} {
		b.Run(countSuffix(n), func(b *testing.B) {
			m := New(64<<20, 0)
			for range n {
				m.Alloc(1, 16) //nolint:errcheck
			}
			b.ResetTimer()
			b.ReportAllocs()
			for b.Loop() {
				m.Walk(func(_ Ref, _ *CellHeader) bool { return true })
			}
		})
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func byteSuffix(n uint32) string {
	switch n {
	case 0:
		return "body0"
	case 8:
		return "body8"
	case 32:
		return "body32"
	case 128:
		return "body128"
	}
	return "bodyN"
}

func slotSuffix(n uint32) string {
	switch n {
	case 0:
		return "slots0"
	case 4:
		return "slots4"
	case 16:
		return "slots16"
	case 64:
		return "slots64"
	}
	return "slotsN"
}

func countSuffix(n int) string {
	switch n {
	case 100:
		return "n100"
	case 1_000:
		return "n1k"
	case 10_000:
		return "n10k"
	}
	return "nN"
}
