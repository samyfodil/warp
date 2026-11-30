package kernels

import (
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// TestZFReuse is a zero test of the value an and just made: the branch reads the and's ZF, with
// no compare against 0.
func TestZFReuse(t *testing.T) {
	f := buildKernel(t, "ZF", func(b *kbuild.B) {
		x := b.And(b.Arg(0).Payload, b.Const(3))
		b.If(b.Zero(x), func() { b.AnswerKind(value.KindNumber, b.Const(1)) })
		b.AnswerKind(value.KindNumber, x)
	})
	code, err := Compile(f, AMD64)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+6 <= len(code); i++ {
		if code[i] == 0x81 && code[i+1]&0xF8 == 0xF8 && binary.LittleEndian.Uint32(code[i+2:]) == 0 {
			t.Fatalf("cmp with 0 at %d: % x", i, code)
		}
	}
}
