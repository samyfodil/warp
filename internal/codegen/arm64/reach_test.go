//go:build arm64

package arm64

import (
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestBranchReach: a branch patched past its offset's bits marks the code far.
func TestBranchReach(t *testing.T) {
	for _, c := range []struct {
		name  string
		patch func(a *asm, at, target int)
		reach int
	}{
		{"b.cond", (*asm).patchBCond, 1 << 20},
		{"cbz", (*asm).patchCbz, 1 << 20},
		{"tbz", (*asm).patchTbz, 1 << 15},
		{"adr", (*asm).patchAdr, 1 << 20},
	} {
		for _, target := range []int{c.reach - 4, c.reach} {
			a := asm{buf: make([]byte, target+4)}
			c.patch(&a, 0, target)
			if want := target >= c.reach; a.far != want {
				t.Errorf("%s over %d bytes: far %v, want %v", c.name, target, a.far, want)
			}
		}
	}
}

// TestPyTemplateManyDeaths: an instruction that lets go of hundreds of temporaries makes a template
// too long for its own branches, which is refused rather than encoded wrong, and a count bound past
// CMP's immediate for one that fits.
func TestPyTemplateManyDeaths(t *testing.T) {
	var b TemplateBuf
	deaths := func(n int) []uint16 {
		d := make([]uint16, n)
		for i := range d {
			d[i] = uint16(3 + i)
		}
		return d
	}
	if _, ok := b.PyTemplate(bytecode.OpLoadConst, 1, 2, 0, deaths(300)); ok {
		t.Error("a constant load letting go of 300 temporaries has a template")
	}
	if _, ok := b.PyTemplate(bytecode.OpLoadConst, 1, 2, 0, deaths(4)); !ok {
		t.Error("no template for a constant load letting go of 4 temporaries")
	}
	// A conditional jump checks its deaths before it branches: 255 of them need a bound of 256
	// references, one past what the immediate holds.
	tp, ok := b.PyTemplate(bytecode.OpPyJumpIfTrue, 0, 1, 0, deaths(255))
	if !ok {
		t.Fatal("no template for a conditional jump letting go of 255 temporaries")
	}
	for i := 0; i+4 <= len(tp.Code); i += 4 {
		if w := binary.LittleEndian.Uint32(tp.Code[i:]); w&0xFFC0001F == 0xF140001F && w>>10&0xFFF == 0 {
			t.Fatalf("cmp x, #0, lsl 12 at %d: a bound of 256 references lost in the immediate", i)
		}
	}
}
