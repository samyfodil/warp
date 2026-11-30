package arenastr

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The string cursor answers a long string's units read in order, backwards and at random, and Free
// and Sweep, which may give its cell to another string, take it off the cell.
func TestStringCursor(t *testing.T) {
	m := mem.New(8<<20, 1<<12)
	s := strings.Repeat("aé"+smile+hiSur+"x中", 20)
	units := wtf8.Decode(s)
	r := flat(t, m, s)
	read := func(i int) {
		t.Helper()
		u, ok, err := UnitAt(m, r, i)
		if err != nil || !ok || u != units[i] {
			t.Fatalf("UnitAt(%d) = %x %v %v, want %x", i, u, ok, err, units[i])
		}
	}
	for i := range units {
		read(i)
	}
	for i := len(units) - 1; i >= 0; i-- {
		read(i)
	}
	for k, i := 0, 7; k < 500; k++ {
		i = (i*1103515245 + 12345) & 0x7fffffff
		read(i % len(units))
	}
	if n, err := UnitLen(m, r); err != nil || n != len(units) {
		t.Fatalf("UnitLen = %d %v, want %d", n, err, len(units))
	}
	if _, ok, _ := UnitAt(m, r, len(units)); ok {
		t.Fatal("a unit past the end")
	}
	if uint32(m.StrCursor()[0]) != r {
		t.Fatal("the cursor is not on the string")
	}
	m.Free(mem.Ref(r))
	if *m.StrCursor() != [3]uint64{} {
		t.Fatal("Free left the cursor on the cell")
	}
	read2 := flat(t, m, s+"!")
	UnitAt(m, read2, 3)
	m.Sweep()
	if *m.StrCursor() != [3]uint64{} {
		t.Fatal("Sweep left the cursor on the cell")
	}
}
