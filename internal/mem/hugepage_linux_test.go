package mem

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

// TestArenaAdvisedHuge checks that the arena's reservation asks for huge pages (its mapping's flags
// in /proc/self/smaps carry "hg", MADV_HUGEPAGE) once its heap has grown past hugeAfter, and not
// before: a small heap would commit 2 MiB at every first touch.
//
// Ablate: advise in reserve again; the fresh arena's mapping has "hg". Or make adviseHuge do
// nothing; the grown one has none.
func TestArenaAdvisedHuge(t *testing.T) {
	if _, err := os.Stat("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil {
		t.Skip("no transparent huge pages")
	}
	m := New(64<<20, 0)
	if m.reserve == nil {
		t.Skip("no reservation")
	}
	hg := func() bool {
		flags, ok := vmFlags(t, uintptr(unsafe.Pointer(unsafe.SliceData(m.reserve))))
		if !ok {
			t.Fatal("the reservation is in no mapping of /proc/self/smaps")
		}
		return strings.Contains(" "+flags+" ", " hg ")
	}
	if hg() {
		t.Fatal("a fresh arena's reservation asks for huge pages")
	}
	if !m.grow(m.heapBase + hugeAfter) {
		t.Fatal("grow failed")
	}
	if !hg() {
		t.Fatalf("the reservation asks for no huge pages after the heap grew past %d MiB", hugeAfter>>20)
	}
}

// vmFlags is the VmFlags line of the mapping of /proc/self/smaps that holds addr.
func vmFlags(t *testing.T, addr uintptr) (string, bool) {
	f, err := os.Open("/proc/self/smaps")
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	in := false
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		if lo, hi, ok := mapRange(line); ok {
			in = lo <= addr && addr < hi
			continue
		}
		if in && strings.HasPrefix(line, "VmFlags:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "VmFlags:")), true
		}
	}
	return "", false
}

// mapRange parses the address range that starts a mapping's lines in smaps ("lo-hi perms ...").
func mapRange(line string) (lo, hi uintptr, ok bool) {
	r, _, found := strings.Cut(line, " ")
	a, b, dash := strings.Cut(r, "-")
	if !found || !dash {
		return 0, 0, false
	}
	x, err1 := strconv.ParseUint(a, 16, 64)
	y, err2 := strconv.ParseUint(b, 16, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return uintptr(x), uintptr(y), true
}
