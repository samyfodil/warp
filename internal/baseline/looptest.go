//go:build arm64 || amd64

package baseline

import "github.com/samyfodil/warp/internal/bytecode"

// maxloopLoads bounds the loads before a loop's test that its rotated back edge repeats.
const maxloopLoads = 2

// loopTest is the loop test the JUMP at instruction pc of body links rotated (EmitLoopTest): at the
// instruction the JUMP goes back to, up to maxloopLoads loads (LOADSMALLINT, LOADCONST, MOV), left in
// loads, then a JUMPIFNOTLT, JUMPIFNOTLTE, JUMPIFNOTGT or JUMPIFNOTGTE whose target is the
// instruction past the JUMP: the test's instruction, -1 for none, its op and operands.
func loopTest(body []byte, pc int, loads []loopLoad) (test int, op bytecode.Op, b, c uint16, _ []loopLoad) {
	loads = loads[:0]
	for i := bytecode.TargetAt(body, pc*bytecode.InstrSize) / bytecode.InstrSize; i < pc; i++ {
		var a uint16
		op, a, b, c = bytecode.DecodeAt(body, i*bytecode.InstrSize)
		switch op {
		case bytecode.OpLoadSmallInt, bytecode.OpLoadConst, bytecode.OpMov:
			if len(loads) == maxloopLoads {
				return -1, 0, 0, 0, loads
			}
			loads = append(loads, loopLoad{Op: op, A: a, B: b})
			continue
		case bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte:
			if bytecode.TargetAt(body, i*bytecode.InstrSize)/bytecode.InstrSize == pc+1 {
				return i, op, b, c, loads
			}
		}
		break
	}
	return -1, 0, 0, 0, loads
}
