package bytecode

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

type kindOp struct {
	op      Op
	a, b, c uint16
}

func kindArtifact(ops []kindOp, target int) *Artifact {
	code := make([]byte, len(ops)*InstrSize)
	for i, o := range ops {
		EncodeInto(code[i*InstrSize:], o.op, o.a, o.b, o.c)
	}
	if target >= 0 {
		encodeTarget(code[1*InstrSize:], target)
	}
	return &Artifact{Lang: LangJS, Code: code, Constants: []value.Value{value.Number(1)},
		Funcs: []FuncProto{{NumRegs: 4, Length: uint32(len(code))}}}
}

func verifyKind(t *testing.T, name string, ops []kindOp, target int, wantErr bool) {
	t.Helper()
	err := Verify(kindArtifact(ops, target))
	switch {
	case wantErr && err == nil:
		t.Errorf("%s: Verify accepted a store through a register that holds no box", name)
	case wantErr && !strings.Contains(err.Error(), "not proven to hold a box"):
		t.Errorf("%s: refused for another reason: %v", name, err)
	case !wantErr && err != nil:
		t.Errorf("%s: %v", name, err)
	}
}

// TestKindHandlerBindsTwoRegisters: a finally handler binds B and B+1 although the operand row of
// PUSHHANDLER writes B only, so a box held in B+1 must not survive the edge into the handler.
func TestKindHandlerBindsTwoRegisters(t *testing.T) {
	prog := func(box uint16) []kindOp {
		return []kindOp{
			{OpBoxLocal, box, 0, 0},
			{OpPushHandler, 0, 0, 1},
			{OpLoadUndef, 2, 0, 0},
			{OpThrow, 2, 0, 0},
			{OpSetBox, box, 2, 0},
			{OpReturn, 0, 0, 0},
		}
	}
	verifyKind(t, "box in the second bound register", prog(1), 4, true)
	verifyKind(t, "box outside the bound registers", prog(3), 4, false)
}

// TestKindMultiRegisterWrite: an op that writes several registers kills the box fact of each.
func TestKindMultiRegisterWrite(t *testing.T) {
	prog := func(a uint16) []kindOp {
		return []kindOp{
			{OpBoxLocal, 0, 0, 0},
			{OpMapEntryKV, a, 1, 1},
			{OpSetBox, 0, 1, 0},
			{OpReturn, 0, 0, 0},
		}
	}
	verifyKind(t, "box overwritten by a two-register write", prog(0), -1, true)
	verifyKind(t, "box untouched by the write", prog(2), -1, false)
}
