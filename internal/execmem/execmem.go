//go:build (linux || darwin) && (amd64 || arm64)

// Package execmem holds the machine code the native tiers run. Functions are packed into shared
// chunks, written through a view that never executes and run from one that is never writable (a
// second mapping of the same pages on Linux, the thread's MAP_JIT mode on macOS), so a function costs
// a copy instead of a mapping of its own, and page rounding no longer doubles the mapped size (docs/67
// §7). Where the platform gives neither, each function gets its own pages, written and then made
// executable.
package execmem

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"sync"
	"unsafe"
)

const (
	// align is where a function starts: the encoders align loops and branches to at most 64 bytes
	// of the code's start.
	align = 64
	// chunkSize is the address space one chunk reserves; only the pages code is written to cost
	// memory.
	chunkSize = 16 << 20
)

var pageSize = os.Getpagesize()

type span struct{ off, n int }

// A chunk is pages functions are packed into: rx is where they run, rw where they are written (the
// same slice where the platform switches a thread between the two).
type chunk struct {
	rx, rw  []byte
	holes   []span // free, by offset
	live    int
	carried uintptr // where the chunk's copy of the carried code runs (Carry), 0 when it has none
	huge    int     // on Linux, where the spans asked to be huge pages end (collapseBefore)
}

var arena struct {
	sync.Mutex
	chunks []*chunk // by address
	full   bool     // the platform refused a chunk: functions past the free space map their own pages
	// near is the code the chunks' functions jump to directly, [lo, hi], within reach of a jump
	// (SetNear); reach 0 asks for none.
	near struct{ lo, hi, reach uintptr }
	// carry is the code every new chunk starts with a copy of (Carry), and where it was.
	carry struct {
		text []byte
		at   uintptr
	}
}

// ErrFar is MapAt's error when place refuses the address the code would run at.
var ErrFar = errors.New("execmem: code out of reach of what it jumps to")

// SetNear asks that chunks be mapped where every byte of them reaches [lo, hi] with a jump of reach
// bytes either way, where the platform allows: the code a function jumps to directly. A chunk that
// cannot be is mapped anywhere.
func SetNear(lo, hi, reach uintptr) {
	arena.Lock()
	arena.near.lo, arena.near.hi, arena.near.reach = lo, hi, reach
	arena.Unlock()
}

// Carry asks that every new chunk start with a copy of text, code that refers to nothing past
// itself but by PC-relative references, placed at the same offset in a 4 KiB page as text is, so
// that each reference in the copy reaches the copy of what it reached: the functions a chunk holds
// jump to the copy, in reach wherever the chunk is mapped. MapAt tells place where it is.
func Carry(text []byte) {
	arena.Lock()
	arena.carry.text = slices.Clone(text)
	arena.carry.at = uintptr(unsafe.Pointer(unsafe.SliceData(text)))
	arena.Unlock()
}

// Carrying reports whether new chunks carry code (Carry).
func Carrying() bool {
	arena.Lock()
	defer arena.Unlock()
	return len(arena.carry.text) > 0
}

// carryEnd is where the carried code ends in a chunk it is copied into (0: none is carried).
func carryEnd() int {
	t := arena.carry.text
	if len(t) == 0 {
		return 0
	}
	return roundUp(int(arena.carry.at%4096)+len(t), align)
}

// carryIn copies the carried code into the start of new chunk c, its first hole.
func (c *chunk) carryIn() {
	t := arena.carry.text
	if len(t) == 0 {
		return
	}
	off := int(arena.carry.at % 4096)
	end := carryEnd()
	if len(c.holes) != 1 || c.holes[0] != (span{0, len(c.rx)}) || end > len(c.rx) {
		return
	}
	c.write(off, t)
	c.holes[0] = span{end, len(c.rx) - end}
	c.carried = base(c.rx) + uintptr(off)
}

// nearHints is where newChunk tries a chunk of size bytes, in order: past hi first, then below lo,
// at 2 MiB steps.
func nearHints(size uintptr) []uintptr {
	const step = 2 << 20
	nr := arena.near
	if nr.reach == 0 || nr.hi < nr.lo || nr.hi-nr.lo+size >= nr.reach {
		return nil
	}
	var hints []uintptr
	for at := (nr.hi + step) &^ (step - 1); at+size-nr.lo <= nr.reach; at += step {
		hints = append(hints, at)
	}
	for at := nr.lo&^(step-1) - step; at >= step && at+size <= nr.lo && nr.hi-at <= nr.reach; at -= step {
		hints = append(hints, at)
	}
	return hints
}

// Map copies code into executable memory and returns it there, len(code) bytes starting at a
// multiple of 64.
func Map(code []byte) ([]byte, error) { return MapAt(code, nil) }

// MapAt is Map with place, when not nil, told the address the code will run at, and where its
// chunk's copy of the carried code runs (0: none), before it is copied in: it may rewrite code for
// them, or refuse them, which leaves the code unmapped (ErrFar).
func MapAt(code []byte, place func(at, carried uintptr) bool) ([]byte, error) {
	n := roundUp(len(code), align)
	arena.Lock()
	c, off, ok := take(n)
	if ok {
		if place != nil && !place(base(c.rx)+uintptr(off), c.carried) {
			c.give(off, n)
			arena.Unlock()
			return nil, ErrFar
		}
		c.write(off, code)
		arena.Unlock()
		return c.rx[off : off+len(code) : off+len(code)], nil
	}
	arena.Unlock()
	return mapOwn(code, place)
}

// Unmap releases code Map returned. Nothing may run it after.
func Unmap(code []byte) {
	if len(code) == 0 {
		return
	}
	p := uintptr(unsafe.Pointer(&code[0]))
	arena.Lock()
	i, ok := find(p)
	if !ok {
		arena.Unlock()
		unmapOwn(code)
		return
	}
	c := arena.chunks[i]
	c.give(int(p-base(c.rx)), roundUp(len(code), align))
	if c.live == 0 && len(arena.chunks) > 1 {
		arena.chunks = slices.Delete(arena.chunks, i, i+1)
		c.release()
	}
	arena.Unlock()
}

// take is n bytes of the first chunk with room, in a new chunk when none has it.
func take(n int) (*chunk, int, bool) {
	for _, c := range arena.chunks {
		if off, ok := c.take(n); ok {
			return c, off, true
		}
	}
	if arena.full {
		return nil, 0, false
	}
	// A chunk for code larger than chunkSize holds the carried code ahead of it too.
	c, err := newChunk(max(chunkSize, roundUp(carryEnd()+n, pageSize)))
	if err != nil {
		arena.full = true
		return nil, 0, false
	}
	c.carryIn()
	off, ok := c.take(n)
	if !ok {
		c.release()
		return nil, 0, false
	}
	i, _ := slices.BinarySearchFunc(arena.chunks, base(c.rx), func(c *chunk, p uintptr) int {
		return cmp.Compare(base(c.rx), p)
	})
	arena.chunks = slices.Insert(arena.chunks, i, c)
	return c, off, true
}

// find is the index of the chunk holding address p.
func find(p uintptr) (int, bool) {
	i, found := slices.BinarySearchFunc(arena.chunks, p, func(c *chunk, p uintptr) int {
		return cmp.Compare(base(c.rx), p)
	})
	if found {
		return i, true
	}
	if i == 0 {
		return 0, false
	}
	c := arena.chunks[i-1]
	return i - 1, p < base(c.rx)+uintptr(len(c.rx))
}

func (c *chunk) take(n int) (int, bool) {
	for i, h := range c.holes {
		if h.n < n {
			continue
		}
		if h.n == n {
			c.holes = slices.Delete(c.holes, i, i+1)
		} else {
			c.holes[i] = span{h.off + n, h.n - n}
		}
		c.live += n
		return h.off, true
	}
	return 0, false
}

// give frees [off, off+n), merged with the free spans on either side.
func (c *chunk) give(off, n int) {
	c.live -= n
	i, _ := slices.BinarySearchFunc(c.holes, off, func(h span, off int) int { return h.off - off })
	if i > 0 && c.holes[i-1].off+c.holes[i-1].n == off {
		i--
		c.holes[i].n += n
	} else {
		c.holes = slices.Insert(c.holes, i, span{off, n})
	}
	if i+1 < len(c.holes) && c.holes[i].off+c.holes[i].n == c.holes[i+1].off {
		c.holes[i].n += c.holes[i+1].n
		c.holes = slices.Delete(c.holes, i+1, i+2)
	}
}

func base(b []byte) uintptr { return uintptr(unsafe.Pointer(unsafe.SliceData(b))) }

func roundUp(n, to int) int { return (n + to - 1) &^ (to - 1) }
