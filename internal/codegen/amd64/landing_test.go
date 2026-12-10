//go:build amd64

package amd64

import (
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"golang.org/x/arch/x86/x86asm"
)

// TestLandings: a property read's landing starts jitcore.GetterLanding from where its kernel returns,
// and a construct's jitcore.ConstructLanding: the copy into slot dst and a jump past the handoff, the
// jitcore.HandoffLen bytes before that return. The kernels find them by those sizes, so they hold for
// a dst whose slot takes one byte of displacement and one whose slot takes four.
func TestLandings(t *testing.T) {
	for _, dst := range []uint16{5, 50} {
		var g tmpl
		g.callLanding(jitcore.HandGetProp, jitcore.Ops(dst, 2, 3, 0), dst)
		checkLanding(t, "getter", g.a.buf, jitcore.GetterLanding, dst)
		var c tmpl
		c.construct(dst, 2, 1)
		checkLanding(t, "construct", c.a.buf, jitcore.ConstructLanding, dst)
	}
}

// checkLanding checks the landing at landing bytes from where code's kernel returns, the target of its
// first instruction, LEA R11, [RIP+ok].
func checkLanding(t *testing.T, name string, code []byte, landing int, dst uint16) {
	t.Helper()
	ok := 7 + int(int32(binary.LittleEndian.Uint32(code[3:])))
	h := ok - jitcore.HandoffLen
	if code[h] != 0x48 || code[h+1] != 0xB8 || code[ok-1] != 0xC3 {
		t.Fatalf("%s %d: no handoff before the return %d: % x", name, dst, ok, code)
	}
	// The code decodes from its start: the landing starts where an instruction does, right after the
	// jump to the kernel.
	var stored bool
	var last x86asm.Inst
	at, start := 0, ok+landing
	for at < h {
		in, err := x86asm.Decode(code[at:], 64)
		if err != nil {
			t.Fatalf("%s %d: decode at %d: %v: % x", name, dst, at, err, code)
		}
		if at < start && at+in.Len > start || at+in.Len == start && in.Op != x86asm.JMP {
			t.Fatalf("%s %d: the landing %d does not start right after the jump to the kernel: % x", name, dst, start, code)
		}
		if m, isMem := in.Args[0].(x86asm.Mem); at >= start && isMem && m.Base == x86asm.RDI && m.Disp == int64(slot(dst)) {
			stored = true
		}
		last = in
		at += in.Len
	}
	if at != h || last.Op != x86asm.JMP || !stored {
		t.Fatalf("%s %d: the landing at %d is not the copy into slot %d and a jump ending at the handoff %d: % x",
			name, dst, ok+landing, dst, h, code)
	}
}
