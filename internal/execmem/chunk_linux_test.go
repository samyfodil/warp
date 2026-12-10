//go:build linux && (amd64 || arm64)

package execmem

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestCodeOnHugePages: code the allocator has moved past runs from huge pages, where the kernel
// collapses a memory file's pages into one (a chunk's own span collapsed directly shows it can).
func TestCodeOnHugePages(t *testing.T) {
	if !collapses(t) {
		t.Skip("the kernel collapses no memory file's pages into a huge page")
	}
	var fns [][]byte
	defer func() {
		for _, f := range fns {
			Unmap(f)
		}
	}()
	for range 9 << 4 { // 9 MiB in 64 KiB functions: a chunk passes a whole span
		b, err := Map(ret(5, 64<<10))
		if err != nil {
			t.Fatal(err)
		}
		fns = append(fns, b)
	}
	if v := call(&fns[0][0]); v != 5 {
		t.Fatalf("the code returned %d, want 5", v)
	}
	seen := map[uintptr]bool{}
	kb := 0
	for _, f := range fns {
		start, n := pmdMapped(t, base(f))
		if !seen[start] {
			seen[start] = true
			kb += n
		}
	}
	if kb == 0 {
		t.Fatal("no code runs from a huge page")
	}
}

// collapses reports whether the kernel makes a span of a chunk's executable view a huge page.
func collapses(t *testing.T) bool {
	c, err := newChunk(4 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	for i := range c.rw {
		c.rw[i] = 0xCC
	}
	b := base(c.rx)
	s := int((b+hugeSpan-1)&^(hugeSpan-1) - b)
	if unix.Madvise(c.rx[s:s+hugeSpan], unix.MADV_COLLAPSE) != nil {
		return false
	}
	_, kb := pmdMapped(t, b)
	return kb > 0
}

// pmdMapped is the start of the mapping holding p and how much of it its page tables map with huge
// pages, in KiB (/proc/self/smaps).
func pmdMapped(t *testing.T, p uintptr) (uintptr, int) {
	f, err := os.Open("/proc/self/smaps")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	in := false
	var start uintptr
	for sc.Scan() {
		l := sc.Text()
		head, _, _ := strings.Cut(l, " ")
		if lo, hi, ok := strings.Cut(head, "-"); ok {
			a, errA := strconv.ParseUint(lo, 16, 64)
			z, errZ := strconv.ParseUint(hi, 16, 64)
			if errA == nil && errZ == nil {
				in = uintptr(a) <= p && p < uintptr(z)
				start = uintptr(a)
				continue
			}
		}
		if v, ok := strings.CutPrefix(l, "ShmemPmdMapped:"); in && ok {
			kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
			if err != nil {
				t.Fatal(err)
			}
			return start, kb
		}
	}
	t.Fatalf("no mapping holds %#x", p)
	return 0, 0
}

var imageData [1 << 20]*byte

// TestNearChunkOverImage: a chunk asked for just before the binary's own bss maps with pointer
// checking on (go test -race, or -gcflags=all=-d=checkptr), though its first hints fall in the image.
func TestNearChunkOverImage(t *testing.T) {
	text := uintptr(unsafe.Pointer(&imageData[0])) - 4<<20
	arena.Lock()
	saved := arena.near
	arena.Unlock()
	SetNear(text, text, 1<<30)
	defer func() {
		arena.Lock()
		arena.near = saved
		arena.Unlock()
	}()
	c, err := newChunk(chunkSize)
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	b, err := Map(ret(3, 64))
	if err != nil {
		t.Fatal(err)
	}
	defer Unmap(b)
	if v := call(&b[0]); v != 3 {
		t.Fatalf("the code returned %d, want 3", v)
	}
}
