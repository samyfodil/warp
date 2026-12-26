package main

import (
	"bufio"
	"bytes"
	"debug/elf"
	"debug/gosym"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/samyfodil/warp/hostos"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// hugeTextDelay is how long a process runs before its text moves to huge pages: a short-lived
// one never pays for the copy.
const hugeTextDelay = 2 * time.Second

// hugeTextLater moves the executable's text onto 2 MiB pages once the process has run for
// hugeTextDelay, off the main goroutine. When the process writes a perf map then (perfNamed), the
// map names the Go functions that moved (nameText).
func hugeTextLater() {
	time.AfterFunc(hugeTextDelay, func() {
		if lo, hi := hugeText(); lo < hi && perfNamed.Load() {
			nameText(lo, hi)
		}
	})
}

// hugeText backs the executable's text with 2 MiB pages and returns the range that moved, empty
// when none did. The engine's Go code is tens of megabytes, and on 4 KiB pages a server waits on
// instruction TLB fills for a tenth of its cycles (Next on an Atom: 225K iTLB misses and 12.6M
// stalled cycles per request, half of each gone with huge pages). The kernel will not collapse a
// file's text without READ_ONLY_THP_FOR_FS, so the whole 2 MiB-aligned part is read into anonymous
// memory that asks for huge pages, made executable, and moved over the text with mremap, which
// swaps the mappings at once: every thread keeps running the same bytes at the same addresses.
// Text is never written, so the copy cannot go stale. A step that fails leaves the text as it was.
//
// perf then sees the moved text as anonymous code and looks for /tmp/perf-PID.map, which -perf-map
// gives (nameText); without it, one made from the binary restores its symbols:
//
//	go tool nm -size -sort address BIN | awk '$3 ~ /^[Tt]$/ && $2 > 0 {printf "%s %x %s\n", $1, $2, $4}' > /tmp/perf-PID.map
func hugeText() (lo, hi uintptr) {
	if thp, err := os.ReadFile("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil || bytes.Contains(thp, []byte("[never]")) {
		return 0, 0
	}
	exe, mapStart, end, fileOff, ok := textRange()
	const huge = 2 << 20
	start := (mapStart + huge - 1) &^ (huge - 1)
	end &^= huge - 1
	if !ok || end <= start {
		return 0, 0
	}
	n := end - start
	// The copy is read from the executable, not through /proc/self/mem: the file's pages then stay
	// in the page cache instead of all faulting into this process while the copy fills, which
	// held the text twice at the peak.
	self, err := os.Open(exe)
	if err != nil {
		return 0, 0
	}
	defer self.Close()
	mem, err := unix.Mmap(-1, 0, int(n+huge), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		return 0, 0
	}
	base := uintptr(unsafe.Pointer(&mem[0]))
	off := ((base + huge - 1) &^ (huge - 1)) - base
	to := mem[off : off+n]
	unmap := func(addr, size uintptr) { unix.Syscall(unix.SYS_MUNMAP, addr, size, 0) }
	if err := unix.Madvise(to, unix.MADV_HUGEPAGE); err != nil {
		unmap(base, n+huge)
		return 0, 0
	}
	// One huge page at a time, each moved over the text as soon as it is filled, so the process
	// holds at most one page of the text twice.
	at := fileOff + start - mapStart
	var moved uintptr
	for ; moved < n; moved += huge {
		page := to[moved : moved+huge]
		if k, err := self.ReadAt(page, int64(at+moved)); k != len(page) || err != nil {
			break
		}
		if err := unix.Mprotect(page, unix.PROT_READ|unix.PROT_EXEC); err != nil {
			break
		}
		if _, _, e := unix.Syscall6(unix.SYS_MREMAP, base+off+moved, huge, huge, unix.MREMAP_MAYMOVE|unix.MREMAP_FIXED, start+moved, 0); e != 0 {
			break
		}
	}
	// What is left of the reservation around the part that moved.
	if off > 0 {
		unmap(base, off)
	}
	unmap(base+off+moved, n-moved+huge-off)
	return start, start + moved
}

// nameText adds the executable's Go functions in [lo, hi) to the process's perf map, from its
// pclntab, which a stripped binary (-ldflags="-s -w", as releases are) keeps for the runtime. None
// when the executable is position-independent: the table's addresses are then not where it runs.
func nameText(lo, hi uintptr) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	f, err := elf.Open(exe)
	if err != nil {
		return
	}
	defer f.Close()
	text, tab := f.Section(".text"), f.Section(".gopclntab")
	if f.Type != elf.ET_EXEC || text == nil || tab == nil {
		return
	}
	data, err := tab.Data()
	if err != nil {
		return
	}
	t, err := gosym.NewTable(nil, gosym.NewLineTable(data, text.Addr))
	if err != nil {
		return
	}
	var b []byte
	for _, fn := range t.Funcs {
		if fn.Entry < uint64(lo) || fn.Entry >= uint64(hi) || fn.End <= fn.Entry {
			continue
		}
		b = strconv.AppendUint(b, fn.Entry, 16)
		b = append(b, ' ')
		b = strconv.AppendUint(b, fn.End-fn.Entry, 16)
		b = append(b, ' ')
		b = append(b, fn.Name...)
		b = append(b, '\n')
	}
	jsruntime.PerfMapName(hostos.Real(), b)
}

// textRange is the executable's path and its text mapping in /proc/self/maps: the mapping's
// addresses and the file offset it starts at.
func textRange() (exe string, start, end, off uintptr, ok bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", 0, 0, 0, false
	}
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		return "", 0, 0, 0, false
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
		o, err3 := strconv.ParseUint(fields[2], 16, 64)
		return exe, uintptr(s), uintptr(e), uintptr(o), found && err1 == nil && err2 == nil && err3 == nil
	}
	return "", 0, 0, 0, false
}
