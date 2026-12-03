//go:build (linux || darwin) && (amd64 || arm64)

package execmem

import (
	"encoding/binary"
	"runtime"
	"slices"
	"sync"
	"testing"
	"unsafe"
)

// ret is code that returns k, padded with traps to n bytes.
func ret(k uint16, n int) []byte {
	var b []byte
	switch runtime.GOARCH {
	case "amd64":
		b = []byte{0xB8, byte(k), byte(k >> 8), 0, 0, 0xC3} // mov eax, k; ret
		for len(b) < n {
			b = append(b, 0xCC)
		}
	case "arm64":
		b = binary.LittleEndian.AppendUint32(b, 0xD2800000|uint32(k)<<5) // movz x0, #k
		b = binary.LittleEndian.AppendUint32(b, 0xD65F03C0)              // ret
		for len(b) < n {
			b = binary.LittleEndian.AppendUint32(b, 0xD4200000) // brk #0
		}
	}
	return b
}

func addr(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

// needChunks skips a test of the shared chunks where the platform has none (Intel macOS).
func needChunks(t *testing.T) {
	c, err := newChunk(pageSize)
	if err != nil {
		t.Skipf("no shared code chunks here: %v", err)
	}
	c.release()
}

func chunks() int {
	arena.Lock()
	defer arena.Unlock()
	return len(arena.chunks)
}

// TestMapPacks: functions share chunks, each at a multiple of 64, none overlapping, and run where
// they were put.
func TestMapPacks(t *testing.T) {
	needChunks(t)
	before := chunks()
	var got [][]byte
	for i := range 2000 {
		b, err := Map(ret(uint16(i), 40+i%300))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b)
	}
	defer func() {
		for _, b := range got {
			Unmap(b)
		}
	}()
	if n := chunks() - before; n > 1 {
		t.Fatalf("2,000 small functions took %d new chunks, want at most one", n)
	}
	seen := map[uintptr]bool{}
	for i, b := range got {
		p := addr(b)
		if p%align != 0 || seen[p] {
			t.Fatalf("function %d at %#x: misaligned or shared", i, p)
		}
		seen[p] = true
		if i > 0 && addr(got[i-1]) < p && addr(got[i-1])+uintptr(len(got[i-1])) > p {
			t.Fatalf("function %d overlaps the one before", i)
		}
		if v := call(&b[0]); v != uint64(i) {
			t.Fatalf("function %d returned %d", i, v)
		}
	}
}

// TestMapReusesFreedCode: a freed block takes new code, which is what then runs there (the
// instruction cache forgets the old), and freed neighbours merge into one block.
func TestMapReusesFreedCode(t *testing.T) {
	needChunks(t)
	a, err := Map(ret(1, 64))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Map(ret(2, 64))
	if err != nil {
		t.Fatal(err)
	}
	keep, err := Map(ret(3, 64))
	if err != nil {
		t.Fatal(err)
	}
	defer Unmap(keep)
	if call(&a[0]) != 1 || call(&b[0]) != 2 {
		t.Fatal("the first two do not run")
	}
	pa := addr(a)
	Unmap(a)
	Unmap(b)
	c, err := Map(ret(7, 128))
	if err != nil {
		t.Fatal(err)
	}
	defer Unmap(c)
	if addr(c) != pa {
		t.Fatalf("128 bytes went to %#x, want the merged block at %#x", addr(c), pa)
	}
	if v := call(&c[0]); v != 7 {
		t.Fatalf("the reused block ran %d, want the new code's 7", v)
	}
}

// TestUnmapReleasesEmptyChunks: a chunk no function holds is unmapped, as long as another remains.
func TestUnmapReleasesEmptyChunks(t *testing.T) {
	needChunks(t)
	keep, err := Map(ret(1, 64))
	if err != nil {
		t.Fatal(err)
	}
	defer Unmap(keep)
	before := chunks()
	big, err := Map(ret(2, chunkSize))
	if err != nil {
		t.Fatal(err)
	}
	if chunks() != before+1 {
		t.Fatalf("a chunk-sized function took %d chunks, want a new one", chunks()-before)
	}
	if call(&big[0]) != 2 {
		t.Fatal("the big function does not run")
	}
	Unmap(big)
	if chunks() != before {
		t.Fatalf("%d chunks after the big function went, want %d", chunks(), before)
	}
}

// TestMapConcurrent: compiles on several goroutines map and free at once.
func TestMapConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var held [][]byte
			for i := range 500 {
				k := uint16(g*1000 + i)
				b, err := Map(ret(k, 64+i%200))
				if err != nil {
					t.Error(err)
					return
				}
				if v := call(&b[0]); v != uint64(k) {
					t.Errorf("ran %d, want %d", v, k)
					return
				}
				held = append(held, b)
				if i%3 == 0 {
					Unmap(held[0])
					held = held[1:]
				}
			}
			for _, b := range held {
				Unmap(b)
			}
		}()
	}
	wg.Wait()
}

func BenchmarkMap(b *testing.B) {
	code := ret(1, 1500)
	b.Run("arena", func(b *testing.B) {
		for b.Loop() {
			m, err := Map(code)
			if err != nil {
				b.Fatal(err)
			}
			Unmap(m)
		}
	})
	b.Run("own", func(b *testing.B) {
		for b.Loop() {
			m, err := mapOwn(code, nil)
			if err != nil {
				b.Fatal(err)
			}
			unmapOwn(m)
		}
	})
}

// TestMapCarriesPastChunkSize: code larger than a chunk gets a chunk of its own that still holds the
// carried code, intact, ahead of it.
func TestMapCarriesPastChunkSize(t *testing.T) {
	needChunks(t)
	carried := ret(7, 64<<10)
	arena.Lock()
	saved := arena.carry
	arena.carry.text, arena.carry.at = carried, 0x10040
	arena.Unlock()
	defer func() {
		arena.Lock()
		arena.carry = saved
		arena.Unlock()
	}()
	b, err := Map(ret(1, chunkSize+pageSize))
	if err != nil {
		t.Fatal(err)
	}
	arena.Lock()
	i, ok := find(addr(b))
	if !ok {
		arena.Unlock()
		t.Fatal("the code is in no chunk")
	}
	c := arena.chunks[i]
	arena.Unlock()
	defer func() {
		Unmap(b)
		// Unmap keeps a last chunk; this one is too large to keep for the tests after.
		arena.Lock()
		if i, ok := find(addr(b)); ok && arena.chunks[i] == c {
			arena.chunks = slices.Delete(arena.chunks, i, i+1)
			c.release()
		}
		arena.Unlock()
	}()
	if c.carried == 0 {
		t.Fatal("the code's chunk carries nothing")
	}
	if addr(b) < c.carried+uintptr(len(carried)) {
		t.Fatalf("code at %#x overlaps the carried code at %#x", addr(b), c.carried)
	}
	if v := call(&b[0]); v != 1 {
		t.Fatalf("the code returned %d, want 1", v)
	}
	if v := call(&c.rx[c.carried-base(c.rx)]); v != 7 {
		t.Fatalf("the carried code returned %d, want 7", v)
	}
}
