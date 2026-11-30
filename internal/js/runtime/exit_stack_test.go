package runtime

import (
	shared "github.com/samyfodil/warp/internal/vm"
	"testing"

	"github.com/samyfodil/warp/internal/core"
	"github.com/samyfodil/warp/internal/mem"
)

// TestExitStack pins the registry cell protocol: LIFO push/pop with nesting,
// value-carrying emulator entries, poison-on-overflow, and the pop-restores-anything self-heal.
func TestExitStack(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<14))
	es := vm.nat.EnsureExitStack()
	if es == 0 {
		t.Fatal("exit stack alloc failed")
	}
	if got := vm.readU32(es, shared.ExitTopOff); got != shared.ExitHdrSize {
		t.Fatalf("fresh top = %d, want %d", got, shared.ExitHdrSize)
	}

	s1 := vm.nat.PushExit(0xa0, 3, 7, -1, nil)
	s2 := vm.nat.PushExit(0xb0, 0, 2, 9, [][2]uint64{{core.RawRefKind, 0x1234}, {5, 42}})
	if s1 != shared.ExitHdrSize || s2 != shared.ExitHdrSize+shared.ExitEntrySize {
		t.Fatalf("saved tops = %d,%d", s1, s2)
	}
	// entry 2: word0 sentinel frame, word1 site|nVals, word2 sourcePC+1, then the two carried values
	base := int(s2)
	if w0 := vm.mem.ReadU64(mem.Ref(es), base); w0 != uint64(0xb0) {
		t.Fatalf("word0 = %#x", w0)
	}
	if w1 := vm.mem.ReadU64(mem.Ref(es), base+8); w1 != 2|2<<32 {
		t.Fatalf("word1 = %#x", w1)
	}
	if w2 := vm.mem.ReadU64(mem.Ref(es), base+16); w2 != 9+1 {
		t.Fatalf("word2 (sourcePC+1) = %#x", w2)
	}
	if k := vm.mem.ReadU64(mem.Ref(es), base+shared.ExitEntrySize); k != core.RawRefKind {
		t.Fatalf("carried kind = %#x", k)
	}
	vm.nat.PopExit(s2)
	vm.nat.PopExit(s1)
	if got := vm.readU32(es, shared.ExitTopOff); got != shared.ExitHdrSize {
		t.Fatalf("top after pops = %d", got)
	}

	// overflow poisons; the poisoning pusher's pop un-poisons
	saved := make([]uint32, 0, 300)
	for i := 0; i < 300; i++ {
		saved = append(saved, vm.nat.PushExit(0xb0, 1, -1, -1, nil))
	}
	if vm.readU32(es, shared.ExitTopOff) != shared.PoisonTop {
		t.Fatal("expected poison after overflow")
	}
	if vm.nat.PushExit(0xc0, 1, 0, -1, nil) != shared.PoisonTop {
		t.Fatal("push under poison must hand back poison")
	}
	for i := len(saved) - 1; i >= 0; i-- {
		vm.nat.PopExit(saved[i])
	}
	if got := vm.readU32(es, shared.ExitTopOff); got != shared.ExitHdrSize {
		t.Fatalf("top after unwind = %d", got)
	}
}
