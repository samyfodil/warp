//go:build arm64

package arm64

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestPyTemplatesFar: a Python template whose slots are past what an instruction addresses inline
// is refused (the linker hands the instruction off) rather than encoded wrong.
func TestPyTemplatesFar(t *testing.T) {
	var b TemplateBuf
	far := uint16(tmplMaxSlot + 10)
	if _, ok := b.PyProgGlobalTemplate(far, nil, 64, 0, 0); ok {
		t.Error("program global load into a far slot")
	}
	if _, ok := b.PyCallTemplate(bytecode.OpPyCall, 1, far, 2, 0, 0, nil); ok {
		t.Error("call from far slots")
	}
	if _, ok := b.PyCallTemplate(bytecode.OpPyCall, far+5, 2, 2, 0, 0, nil); ok {
		t.Error("call into a far slot")
	}
	if _, ok := b.PyReturnTemplate(far, far+1, false); ok {
		t.Error("return of a far slot")
	}
	if _, ok := b.PyProgGlobalTemplate(3, nil, 64, 0, 0); !ok {
		t.Error("no program global load into a near slot")
	}
	if _, ok := b.PyCallTemplate(bytecode.OpPyCall, 1, 2, 2, 0, 0, nil); !ok {
		t.Error("no call of near slots")
	}
}
