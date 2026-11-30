package mem

import "testing"

// FuzzMemory exercises random interleaved Alloc/Free/PushFrame/PopFrame sequences and
// checks structural invariants after every operation:
//
//   - No cell or frame header extends past len(mem) or cap.
//   - TagFree cells are on the free-list (freeBytes > 0 when a free was performed).
//   - stackSP stays within [stackBase, stackBase+stackMax].
//   - Every live heap cell has non-zero Size.
//   - Used() is non-negative.
func FuzzMemory(f *testing.F) {
	// Seed corpus: a small fixed sequence.
	f.Add([]byte{
		0, 1, 8, // Alloc tag=1 body=8
		0, 2, 16, // Alloc tag=2 body=16
		1, 0, 0, // Free ref[0]
		2, 3, 0, // PushFrame slots=3
		3, 0, 0, // PopFrame
	})

	f.Fuzz(func(t *testing.T, data []byte) {
		const (
			capBytes = 1 << 20 // 1 MiB
			maxStack = 1 << 16 // 64 KiB
		)
		m := New(capBytes, maxStack)

		var liveRefs []Ref   // heap refs available for Free
		var liveFrames []Ref // stack frames available for PopFrame (LIFO order)

		i := 0
		for i+2 < len(data) {
			op := data[i] % 4
			a := data[i+1]
			b := data[i+2]
			i += 3

			switch op {
			case 0: // Alloc
				tag := a | 1 // avoid TagFree (0)
				body := uint32(b) * 8
				ref, err := m.Alloc(tag, body)
				if err == nil {
					liveRefs = append(liveRefs, ref)
				} else if err != ErrOutOfMemory {
					t.Fatalf("Alloc: unexpected error: %v", err)
				}

			case 1: // Free a random live ref
				if len(liveRefs) == 0 {
					continue
				}
				idx := int(a) % len(liveRefs)
				ref := liveRefs[idx]
				liveRefs[idx] = liveRefs[len(liveRefs)-1]
				liveRefs = liveRefs[:len(liveRefs)-1]
				m.Free(ref)

			case 2: // PushFrame
				slots := uint32(a) % 32
				ref, err := m.PushFrame(slots)
				if err == nil {
					liveFrames = append(liveFrames, ref)
				} else if err != ErrStackOverflow {
					t.Fatalf("PushFrame: unexpected error: %v", err)
				}

			case 3: // PopFrame (LIFO: pop the topmost frame)
				if len(liveFrames) == 0 {
					continue
				}
				top := liveFrames[len(liveFrames)-1]
				liveFrames = liveFrames[:len(liveFrames)-1]
				m.PopFrame(top)
				// All frames pushed after top are gone too — clear them.
				// (PopFrame reclaims everything above, so liveFrames above top
				// are no longer valid. We already popped the topmost, but if
				// there were nested frames from prior pushes between pops this
				// simplified model already removed them individually.)
			}

			checkInvariants(t, m)
		}
	})
}

// FuzzGrowStability verifies that after a backing grow all previously-allocated Refs
// still read back their sentinel values.
func FuzzGrowStability(f *testing.F) {
	f.Add([]byte{8, 16, 24, 32, 8, 16})

	f.Fuzz(func(t *testing.T, sizes []byte) {
		m := New(4<<20, 0)
		type entry struct {
			ref  Ref
			want uint64
		}
		var live []entry

		for _, raw := range sizes {
			body := uint32((raw%16)+1) * 8 // 8..128 bytes
			ref, err := m.Alloc(1, body)
			if err != nil {
				break
			}
			v := uint64(ref)*0x9e3779b97f4a7c15 ^ 0xdeadbeef
			m.WriteUint64(Ref(int(ref)+cellHeaderSize), v)
			live = append(live, entry{ref, v})
		}

		for _, e := range live {
			got := m.ReadUint64(Ref(int(e.ref) + cellHeaderSize))
			if got != e.want {
				t.Fatalf("ref %d: after grow got %x, want %x", e.ref, got, e.want)
			}
		}
	})
}

// FuzzString round-trips arbitrary byte content through AllocString/ReadString at
// arbitrary capacities, checking the live bytes survive regardless of spare room.
func FuzzString(f *testing.F) {
	f.Add([]byte("foobar"), uint32(0))
	f.Add([]byte(""), uint32(256))
	f.Add([]byte("héllo"), uint32(4))

	f.Fuzz(func(t *testing.T, content []byte, capBytes uint32) {
		if len(content) > 1<<16 {
			content = content[:1<<16]
		}
		if capBytes > 1<<17 {
			capBytes = 1 << 17
		}
		m := New(1<<20, 0)
		want := string(content)
		ref, err := m.AllocString(1, want, capBytes)
		if err != nil {
			return // OOM at a large cap is fine; nothing to check.
		}
		if got := m.ReadString(ref); got != want {
			t.Fatalf("ReadString = %q, want %q (cap=%d)", got, want, capBytes)
		}
		checkInvariants(t, m)
	})
}

// checkInvariants asserts structural correctness of m after every operation.
func checkInvariants(t *testing.T, m *Memory) {
	t.Helper()

	// Stack pointer is within bounds.
	if m.sp() < m.stackBase || m.sp() > m.stackBase+m.stackMax {
		t.Fatalf("stackSP %d out of [%d,%d]", m.sp(), m.stackBase, m.stackBase+m.stackMax)
	}

	// Heap pointer is within backing and cap.
	if m.heapNext() > uintptr(len(m.mem)) {
		t.Fatalf("heapNext %d > len(mem) %d", m.heapNext(), len(m.mem))
	}
	if m.heapNext() > m.cap {
		t.Fatalf("heapNext %d > cap %d", m.heapNext(), m.cap)
	}

	// Used() is non-negative.
	if m.Used() > m.cap {
		t.Fatalf("Used() %d > cap %d", m.Used(), m.cap)
	}

	// Walk every heap cell: Size must be non-zero.
	m.Walk(func(ref Ref, h *CellHeader) bool {
		if h.Size == 0 {
			t.Fatalf("cell at ref %d has zero Size", ref)
		}
		end := uintptr(ref) + uintptr(h.Size)
		if end > uintptr(len(m.mem)) {
			t.Fatalf("cell at ref %d (size %d) extends past len(mem) %d",
				ref, h.Size, len(m.mem))
		}
		return true
	})

	// Free-list entries must point to TagFree cells within the heap.
	for sz, lst := range m.free {
		for _, ref := range lst {
			if uintptr(ref) < m.heapBase || uintptr(ref)+uintptr(sz) > m.heapNext() {
				t.Fatalf("free-list ref %d (sz %d) out of heap [%d,%d)",
					ref, sz, m.heapBase, m.heapNext())
			}
			if m.Cell(ref).Tag != TagFree {
				t.Fatalf("free-list ref %d has Tag %d, want TagFree", ref, m.Cell(ref).Tag)
			}
		}
	}
}
