package main

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// hugeTextDelay is how long a process runs before its text moves to huge pages: a short-lived
// one never pays for the copy.
const hugeTextDelay = 2 * time.Second

// hugeTextLater moves the executable's text onto 2 MiB pages once the process has run for
// hugeTextDelay, off the main goroutine.
func hugeTextLater() { time.AfterFunc(hugeTextDelay, hugeText) }

// hugeText backs the executable's text with 2 MiB pages. The engine's Go code is tens of
// megabytes, and on 4 KiB pages a server waits on instruction TLB fills for a tenth of its cycles
// (Next on an Atom: 225K iTLB misses and 12.6M stalled cycles per request, half of each gone with
// huge pages). The kernel will not collapse a file's text without READ_ONLY_THP_FOR_FS, so the
// whole 2 MiB-aligned part is read into anonymous memory that asks for huge pages, made
// executable, and moved over the text with mremap, which swaps the mappings at once: every thread
// keeps running the same bytes at the same addresses. Text is never written, so the copy cannot go
// stale. A step that fails leaves the text as it was.
//
// perf then sees the text as anonymous code and looks for /tmp/perf-PID.map; one made from the
// binary restores its symbols:
//
//	go tool nm -size -sort address BIN | awk '$3 ~ /^[Tt]$/ && $2 > 0 {printf "%s %x %s\n", $1, $2, $4}' > /tmp/perf-PID.map
func hugeText() {
	if thp, err := os.ReadFile("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil || bytes.Contains(thp, []byte("[never]")) {
		return
	}
	start, end, ok := textRange()
	const huge = 2 << 20
	start = (start + huge - 1) &^ (huge - 1)
	end &^= huge - 1
	if !ok || end <= start {
		return
	}
	n := end - start
	self, err := os.Open("/proc/self/mem")
	if err != nil {
		return
	}
	defer self.Close()
	mem, err := unix.Mmap(-1, 0, int(n+huge), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		return
	}
	base := uintptr(unsafe.Pointer(&mem[0]))
	off := ((base + huge - 1) &^ (huge - 1)) - base
	to := mem[off : off+n]
	unmap := func(addr, size uintptr) { unix.Syscall(unix.SYS_MUNMAP, addr, size, 0) }
	if err := unix.Madvise(to, unix.MADV_HUGEPAGE); err != nil {
		unmap(base, n+huge)
		return
	}
	if k, err := self.ReadAt(to, int64(start)); k != len(to) || err != nil {
		unmap(base, n+huge)
		return
	}
	if err := unix.Mprotect(to, unix.PROT_READ|unix.PROT_EXEC); err != nil {
		unmap(base, n+huge)
		return
	}
	if _, _, e := unix.Syscall6(unix.SYS_MREMAP, base+off, n, n, unix.MREMAP_MAYMOVE|unix.MREMAP_FIXED, start, 0); e != 0 {
		unmap(base, n+huge)
		return
	}
	// What is left of the reservation around the part that moved.
	if off > 0 {
		unmap(base, off)
	}
	if tail := huge - off; tail > 0 {
		unmap(base+off+n, tail)
	}
}

// textRange is the executable's text mapping in /proc/self/maps.
func textRange() (start, end uintptr, ok bool) {
	exe, err := os.Executable()
	if err != nil {
		return 0, 0, false
	}
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 || fields[1] != "r-xp" || fields[5] != exe {
			continue
		}
		lo, hi, found := strings.Cut(fields[0], "-")
		s, err1 := strconv.ParseUint(lo, 16, 64)
		e, err2 := strconv.ParseUint(hi, 16, 64)
		return uintptr(s), uintptr(e), found && err1 == nil && err2 == nil
	}
	return 0, 0, false
}
