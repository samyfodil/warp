package bytecode_test

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/value"
)

// TestLivenessReadsCoverOperandTable checks liveness reads every register the operand table says a
// Python op reads: a temporary liveness thinks dead after its last read is cleared there
// (TempDeaths), so a read it missed would find the register empty where Verify proved it holds a
// box, a list or a dict.
func TestLivenessReadsCoverOperandTable(t *testing.T) {
	const regs = 64
	art := &bytecode.Artifact{Lang: bytecode.LangPy, Code: make([]byte, bytecode.InstrSize)}
	for range 8 {
		art.Funcs = append(art.Funcs, bytecode.FuncProto{Length: bytecode.InstrSize, NumRegs: regs})
		art.PyFuncs = append(art.PyFuncs, bytecode.PyFunc{})
		art.Constants = append(art.Constants, value.Value{Kind: value.KindStringConst})
		art.Strings = append(art.Strings, "s")
	}
	missed := map[string]bool{}
	for o := range bytecode.OpMask + 1 {
		op := bytecode.Op(o)
		if _, ok := bytecode.OperandKinds(bytecode.LangPy, op); !ok {
			continue
		}
		for a := range 4 {
			for b := range 4 {
				for c := range 4 {
					reads, _, _ := bytecode.RegSpans(bytecode.LangPy, op, a, b, c)
					fits := true
					for _, sp := range reads {
						fits = fits && sp[0]+sp[1] <= regs
					}
					if !fits {
						continue
					}
					got := map[uint16]bool{}
					modeled := func() (ok bool) {
						defer func() {
							if recover() != nil {
								ok = false
							}
						}()
						return liveness.Effects(art, &art.Funcs[0], 0, op, uint16(a), uint16(b), uint16(c), func(r uint16) { got[r] = true }, func(uint16) {})
					}()
					if !modeled {
						continue
					}
					for _, sp := range reads {
						for r := sp[0]; r < sp[0]+sp[1]; r++ {
							if !got[uint16(r)] {
								missed[fmt.Sprintf("%v (%d %d %d) register %d", op, a, b, c, r)] = true
							}
						}
					}
				}
			}
		}
	}
	n := 0
	for m := range missed {
		if n++; n <= 40 {
			t.Errorf("liveness does not read what the operand table says %s reads", m)
		}
	}
	if n > 40 {
		t.Errorf("and %d more", n-40)
	}
}
