package mem

import "testing"

// TestRoom: Room lifts an inline ceiling below the bytes asked for and moves past a buffer too small
// for them, so that an inline allocation of them fits.
func TestRoom(t *testing.T) {
	m := New(1<<22, 1<<12)
	m.SetCellPrefix()
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	for _, need := range []uintptr{64, 4096, 1 << 20} {
		m.setHeapLimit(m.heapNext())
		if err := m.Room(need); err != nil {
			t.Fatal(err)
		}
		if next, lim := m.ReadUint64(HdrHeapNext), m.ReadUint64(HdrPrefixLimit); next+uint64(need) > lim {
			t.Fatalf("room for %d: next %d, ceiling %d", need, next, lim)
		}
	}
	if err := m.Room(1 << 30); err != ErrOutOfMemory {
		t.Fatalf("room past the cap: %v", err)
	}
}

// TestRoomBlack: while allocation is black, Room opens the inline allocators to the bump region
// alone, and CloseRoom marks every cell bumped since, puts back the free lists behind what was freed
// onto them meanwhile, and closes the allocators again.
func TestRoomBlack(t *testing.T) {
	m := New(1<<20, 1<<12)
	m.SetCellPrefix()
	if err := m.SetBirthLog(5); err != nil {
		t.Fatal(err)
	}
	const total = 8 + 32 // a body of 24 bytes: its header and prefix
	head := m.freeArena + 4*(total/8-FreeArenaMin)
	a, b, c := mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24), mustAlloc(t, m, 7, 24)
	mustAlloc(t, m, 7, 8)
	m.Free(a)
	m.Free(b)
	saved := *m.u32At(head)
	m.SetAllocBlack(true)
	if m.ReadUint64(HdrPrefixLimit) != 0 {
		t.Fatal("inline allocators open while allocation is black")
	}
	if err := m.Room(2 * total); err != nil {
		t.Fatal(err)
	}
	if m.ReadUint64(HdrPrefixLimit) == 0 || *m.u32At(head) != 0 {
		t.Fatalf("room while black: ceiling %d, free head %d", m.ReadUint64(HdrPrefixLimit), *m.u32At(head))
	}
	// What an inline allocator does: two cells bumped, then one freed onto its class's list.
	var born []Ref
	for range 2 {
		next := uintptr(m.ReadUint64(HdrHeapNext))
		*m.hdrU64(next) = uint64(TagPrefix)
		*m.cellAt(next + m.prefix) = CellHeader{Tag: 7, Size: total - uint32(m.prefix)}
		m.WriteUint64(HdrHeapNext, uint64(next+total))
		born = append(born, Ref(next+m.prefix))
	}
	m.Free(c)
	m.CloseRoom()
	for _, r := range born {
		if !m.IsMarked(r) {
			t.Fatalf("cell %d bumped while black is not marked", r)
		}
	}
	if m.ReadUint64(HdrPrefixLimit) != 0 {
		t.Fatal("CloseRoom left the inline allocators open while allocation is black")
	}
	if h := *m.u32At(head); h != uint32(c)-CellPrefixSize || *m.u32At(uintptr(h) + FreeLinkOff) != saved {
		t.Fatalf("free list %d -> %d, want the cell freed while open then the list before (%d)", h, *m.u32At(uintptr(h) + FreeLinkOff), saved)
	}
	m.SetAllocBlack(false)
}
