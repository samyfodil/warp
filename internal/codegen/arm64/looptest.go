//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
)

// A LoopLoad is a load a loop's test reads, which its rotated back edge repeats: LOADSMALLINT,
// LOADCONST or MOV of slots A and B.
type LoopLoad struct {
	Op   bytecode.Op
	A, B uint16
}

// EmitLoopTest is the template of a loop's back edge rotated: a JUMP to the loop's test, a
// JUMPIFNOTLT, JUMPIFNOTLTE, JUMPIFNOTGT or JUMPIFNOTGTE op of slots b and c whose target is the
// instruction past the JUMP, after loads, runs the loads and the test itself. Two Numbers are
// compared inline: EdgeToTarget, the instruction past the test (the loop's body), is taken while the
// comparison holds, and EdgeToNext when it fails. Any other kind hands the JUMP off, and the test
// runs at its own instruction. An iteration so takes one branch where it took three.
func EmitLoopTest(loads []LoopLoad, op bytecode.Op, b, c, numRegs uint16) (Template, bool) {
	var t tmpl
	return t.loopTest(loads, op, b, c, numRegs)
}

// LoopTest is EmitLoopTest's template, in b's buffers.
func (b *TemplateBuf) LoopTest(loads []LoopLoad, op bytecode.Op, x, y, numRegs uint16) (Template, bool) {
	return b.reset().loopTest(loads, op, x, y, numRegs)
}

func (t *tmpl) loopTest(loads []LoopLoad, op bytecode.Op, b, c, numRegs uint16) (Template, bool) {
	if op < bytecode.OpJumpIfNotLt || op > bytecode.OpJumpIfNotGte {
		return Template{}, false
	}
	for _, l := range loads {
		switch l.Op {
		case bytecode.OpLoadSmallInt, bytecode.OpLoadConst, bytecode.OpMov:
		default:
			return Template{}, false
		}
		if _, ok := t.emit(l.Op, l.A, l.B, 0, 0, numRegs, jitcore.Unit{}); !ok {
			return Template{}, false
		}
	}
	t.fwdOut, t.fwdBool = false, false // nothing forwarded past the JUMP
	slow := t.numbers(b, c)
	t.a.emit32(0x1E612000)                                    // fcmp d0, d1
	fails := t.a.bCond(fpCond[op-bytecode.OpJumpIfNotLt] ^ 1) // the inverse condition, NaN's
	t.edge(EdgeToTarget)
	t.a.patchBCond(fails, len(t.a.buf))
	t.edge(EdgeToNext)
	t.a.patchCbz(slow, len(t.a.buf))
	t.handoff()
	if t.a.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}
