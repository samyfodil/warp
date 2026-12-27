//go:build amd64

package runtime

import (
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/codegen/amd64"
)

// runTemplate runs Python op's baseline template, which lets go of deaths, on window, in the arena: 0
// when it hands off, 1 when it goes on to the next instruction, 2 to its branch target.
func runTemplate(t *testing.T, op bytecode.Op, a, b, c uint16, deaths []uint16, window, arena []byte) uint64 {
	var tb amd64.TemplateBuf
	tm, ok := tb.PyTemplate(op, a, b, c, deaths)
	if !ok {
		t.Fatalf("%v: no template", op)
	}
	code := append([]byte(nil), tm.Code...)
	next := len(code)
	code = append(code, 0xB8, 1, 0, 0, 0, 0xC3) // mov eax, 1; ret
	target := len(code)
	code = append(code, 0xB8, 2, 0, 0, 0, 0xC3) // mov eax, 2; ret
	for _, e := range tm.Edges {
		to := next
		if e.Kind == amd64.EdgeToTarget {
			to = target
		}
		binary.LittleEndian.PutUint32(code[e.Off:], uint32(int32(to-(e.Off+4))))
	}
	for _, at := range tm.Owed {
		amd64.PatchImm64(code, at, owedExit)
	}
	fn, err := amd64.NewBaselineFn(code, tb.Kernels(), nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Free()
	if arena == nil {
		arena = pyHeader()
	}
	return amd64.RunAt(fn, 0, window, arena, -1)
}
