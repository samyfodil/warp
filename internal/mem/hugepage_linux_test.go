package mem

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

// TestArenaAdvisedHuge checks that the arena's reservation asks for huge pages: its mapping's flags
// in /proc/self/smaps carry "hg" (MADV_HUGEPAGE).
//
// Ablate: make adviseHuge do nothing; the mapping has no "hg".
func TestArenaAdvisedHuge(t *testing.T) {
	if _, err := os.Stat("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil {
		t.Skip("no transparent huge pages")
	}
	m := New(64<<20, 0)
	if m.reserve == nil {
		t.Skip("no reservation")
	}
	flags, ok := vmFlags(t, uintptr(unsafe.Pointer(unsafe.SliceData(m.reserve))))
	if !ok {
		t.Fatal("the reservation is in no mapping of /proc/self/smaps")
	}
	if !strings.Contains(" "+flags+" ", " hg ") {
		t.Fatalf("the reservation's flags %q have no hg", flags)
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
