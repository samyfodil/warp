//go:build arm64

package runtime

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/codegen/arm64"
)

// runTemplate runs Python op's baseline template, which lets go of deaths, on window, in the arena: 0
// when it hands off, 1 when it goes on to the next instruction, 2 to its branch target. Placed out of
// its kernels' reach, the template enters them through the kernel table, as the linker does.
func runTemplate(t *testing.T, op bytecode.Op, a, b, c uint16, deaths []uint16, window, arena []byte) uint64 {
	fn, err := placeTemplate(t, op, a, b, c, deaths, false)
	if errors.Is(err, arm64.ErrFar) {
		fn, err = placeTemplate(t, op, a, b, c, deaths, true)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Free()
	if arena == nil {
		arena = pyHeader()
	}
	return arm64.RunAt(fn, 0, window, arena, -1)
}

func placeTemplate(t *testing.T, op bytecode.Op, a, b, c uint16, deaths []uint16, indirect bool) (*arm64.CompiledFn, error) {
	var tb arm64.TemplateBuf
	tb.SetIndirect(indirect)
	tm, ok := tb.PyTemplate(op, a, b, c, deaths)
	if !ok {
		t.Fatalf("%v: no template", op)
	}
	code := append([]byte(nil), tm.Code...)
	next := len(code)
	code = binary.LittleEndian.AppendUint32(code, 0xD2800020) // movz x0, #1
	code = binary.LittleEndian.AppendUint32(code, 0xD65F03C0) // ret
	target := len(code)
	code = binary.LittleEndian.AppendUint32(code, 0xD2800040) // movz x0, #2
	code = binary.LittleEndian.AppendUint32(code, 0xD65F03C0) // ret
	for _, e := range tm.Edges {
		to := next
		if e.Kind == arm64.EdgeToTarget {
			to = target
		}
		binary.LittleEndian.PutUint32(code[e.Off:], 0x14000000|uint32((to-e.Off)/4)&0x03FFFFFF)
	}
	for _, at := range tm.Owed {
		arm64.PatchChain(code, at, owedExit)
	}
	return arm64.NewBaselineFn(code, tb.Kernels(), nil, 0, 0)
}
