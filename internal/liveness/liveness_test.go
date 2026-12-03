package liveness

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestInstrEffectsCoversEveryOpcode keeps the register-effects model complete: every defined opcode
// (one with a mnemonic) has a case in instrEffects, or in fnInstrEffects when its reads depend on the
// function, or TempDeaths refuses every function using it. Reads are every register an op may read,
// writes only the registers it writes on every non-throwing completion.
func TestInstrEffectsCoversEveryOpcode(t *testing.T) {
	art := &bytecode.Artifact{
		Code:      make([]byte, bytecode.InstrSize),
		Funcs:     []bytecode.FuncProto{{NumRegs: 8}},
		Concats:   []bytecode.ConcatSite{{SegConsts: []uint16{0, 1}}},
		EnvShapes: []bytecode.EnvShape{{}},
	}
	none := func(uint16) {}
	defined := 0
	for i := 0; i < bytecode.NumOps; i++ {
		op := bytecode.Op(i)
		if strings.HasPrefix(op.String(), "Op(") {
			continue
		}
		defined++
		if !fnInstrEffects(art, art.Funcs[0], 0, op, 0, 0, 0, none, none) {
			t.Errorf("op %s (%d) has no register-effects model: add it to instrEffects", op, i)
		}
	}
	if defined < 200 {
		t.Fatalf("only %d defined opcodes: the mnemonic table changed shape, so this test no longer sees them all", defined)
	}
}
