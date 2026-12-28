package mem

import (
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"testing"
)

// remSetCells counts the remembered set's buffers the heap holds.
func remSetCells(m *Memory) (n int) {
	m.Walk(func(ref Ref, h *CellHeader) bool {
		if h.Tag == TagRemSet {
			n++
		}
		return true
	})
	return n
}

// TestRememberedSetGrows: the set outgrows its first buffer and keeps its cells in order, Forget takes
// one out, a collection empties it, and a full one frees the buffers it outgrew.
func TestRememberedSetGrows(t *testing.T) {
	defer SetSweepOracleForTest(true)()
	for _, prefix := range []bool{false, true} {
		w := newGenWorld(t, prefix, 3)
		m := w.m
		var old []Ref
		for range 3 * remSetMin {
			old = append(old, w.alloc())
		}
		w.roots = old
		w.collect(false)
		for _, r := range old {
			m.Barrier(r)
		}
		if !slices.Equal(m.Remembered(), old) {
			t.Fatalf("prefix %v: the set holds %d cells, not the %d stored into in order", prefix, len(m.Remembered()), len(old))
		}
		m.Forget(old[5])
		if set := m.Remembered(); len(set) != len(old)-1 || slices.Contains(set, old[5]) || m.Cell(old[5]).GCFlags&FlagRemembered != 0 {
			t.Fatalf("prefix %v: Forget left the cell in the set", prefix)
		}
		w.collect(true)
		if len(m.Remembered()) != 0 || m.Cell(old[0]).GCFlags&FlagRemembered != 0 {
			t.Fatalf("prefix %v: the set outlived the collection", prefix)
		}
		w.collect(false)
		if n := remSetCells(m); n != 1 {
			t.Fatalf("prefix %v: %d buffers outlived a full collection, want 1", prefix, n)
		}
		if err := w.check(false); err != nil {
			t.Fatalf("prefix %v: %v", prefix, err)
		}
	}
}

// TestRememberedSetMachinePush: a cell pushed as machine code pushes it (the ref at the cursor of
// HdrRemSet, the cursor moved on, FlagRemembered set) is in the set, and a minor collection keeps
// the young cell it was given.
func TestRememberedSetMachinePush(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		w := newGenWorld(t, prefix, 4)
		m := w.m
		holders := []Ref{w.alloc(), w.alloc()}
		w.roots = holders
		w.collect(false)
		m.Barrier(holders[0]) // the set's first buffer
		w.barrier = false
		w.store(holders[1], 0, w.alloc())
		word := m.ReadUint64(HdrRemSet)
		if cur, end := uint32(word), uint32(word>>32); cur >= end || cur < uint32(m.ReadUint64(HdrRemBase)) {
			t.Fatalf("prefix %v: cursor %d, end %d: no room after the first push", prefix, cur, end)
		}
		binary.LittleEndian.PutUint32(m.Bytes()[uint32(word):], holders[1])
		m.WriteUint64(HdrRemSet, word+4)
		m.Cell(holders[1]).GCFlags |= FlagRemembered
		if !slices.Equal(m.Remembered(), holders) {
			t.Fatalf("prefix %v: the set holds %v, want %v", prefix, m.Remembered(), holders)
		}
		w.collect(true)
		if err := w.check(true); err != nil {
			t.Fatalf("prefix %v: %v", prefix, err)
		}
	}
}

// TestRememberedSetSpills: with the arena at its cap, the set has no room to grow, and the cells
// stored into past its buffer wait on the spill list, which the collection traces as the buffer; the
// next growth takes them in.
func TestRememberedSetSpills(t *testing.T) {
	m := New(256<<10, 1<<12)
	m.SetGenerational(true)
	w := &genWorld{t: t, m: m, rng: rand.New(rand.NewPCG(5, 7)), barrier: true,
		stamp: map[Ref]uint32{}, slots: map[Ref]*[genSlots]Ref{}, rc: map[Ref]int{}}
	var holders []Ref
	for range remSetMin + 100 {
		holders = append(holders, w.alloc())
	}
	w.roots = holders
	w.collect(false)
	m.Barrier(holders[0])
	var kids []Ref
	for range holders {
		kids = append(kids, w.alloc())
	}
	for range 2 { // the first failure opens the OOM reserve
		for {
			if _, err := m.Alloc(2, 64); err != nil {
				break
			}
		}
	}
	for i, h := range holders {
		w.store(h, 0, kids[i])
	}
	if len(m.remSpill) == 0 {
		t.Fatal("the arena at its cap grew the set")
	}
	if !slices.Equal(m.Remembered(), holders) {
		t.Fatalf("the set and its spill hold %d cells, want %d", len(m.Remembered()), len(holders))
	}
	w.collect(true)
	if err := w.check(true); err != nil {
		t.Fatal(err)
	}
	if len(m.Remembered()) != 0 || len(m.remSpill) != 0 {
		t.Fatal("the spill outlived the collection")
	}
	w.collect(false)
	for _, h := range holders {
		m.Barrier(h)
	}
	if len(m.remSpill) != 0 || !slices.Equal(m.Remembered(), holders) {
		t.Fatalf("the set did not grow once the arena had room: %d spilled", len(m.remSpill))
	}
}
