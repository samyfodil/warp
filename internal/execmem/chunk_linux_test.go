//go:build linux && (amd64 || arm64)

package execmem

import (
	"testing"
	"unsafe"
)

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
