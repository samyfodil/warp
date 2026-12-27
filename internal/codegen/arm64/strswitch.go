//go:build arm64

package arm64

import (
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// StrSwitch is the fast path ahead of a chain of case tests on string constants: each constant of
// consts (pool indexes) loaded into slot temp in turn and compared with slot disc by ===, the chain
// jumping where the first equal one's test jumps. The loader interns every string constant, so a disc
// that is an interned flat string equals a constant exactly when it is the same cell, and a disc of
// another kind equals none. temp is left what the chain leaves it: the equal constant, or the last one
// when none is equal. The edges are the one for none equal, then each constant's; a string the refs do
// not decide (not interned, or a rope) goes past the code, to the chain's own instructions.
func (b *TemplateBuf) StrSwitch(disc, temp uint16, consts []uint16) (Template, bool) {
	t := b.reset()
	t.ldrAbs(9, regWindow, t.slot(disc))
	t.a.cmpXImm(9, value.KindString)
	t.caseBranch(t.a.bCond(condNE), -1, 'c')
	t.ldrAbs(10, regWindow, t.slot(disc)+payloadOff)
	t.strX(9, t.slot(temp)) // an equal constant is the same cell
	t.strX(10, t.slot(temp)+payloadOff)
	for i, k := range consts {
		t.ldrConstRef(11, uint32(k))
		t.a.emit32(0x6B0B015F) // cmp w10, w11
		t.caseBranch(t.a.bCond(condEQ), i, 'c')
	}
	t.a.addX(12, regArena, 10)
	t.a.emit32(0x3940018D) // ldrb w13, [x12]: the cell's tag
	t.a.cmpXImm(13, uint32(value.TagString))
	slow := []int{t.a.bCond(condNE)}
	t.a.emit32(0x79400000 | 1<<10 | 12<<5 | 13) // ldrh w13, [x12, #2]: the string's flags
	t.a.movz(14, value.StrInterned, 0)
	t.a.emit32(0x6A0E01BF) // tst w13, w14
	slow = append(slow, t.a.bCond(condEQ))
	t.patchCases(-1)
	t.loadConst(uint32(consts[len(consts)-1])*16, t.slot(temp))
	t.edge(EdgeToNext)
	for i := range consts {
		t.patchCases(i)
		t.edge(EdgeToTarget)
	}
	t.patchAll(slow)
	if t.a.far || len(t.a.buf) >= 1<<20 {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// BoolBranch is the template of JUMPIFTRUE or JUMPIFFALSE (op) of slot r when the linker knows r holds
// a Boolean: its payload is the condition.
func (b *TemplateBuf) BoolBranch(op bytecode.Op, r uint16) (Template, bool) {
	t := b.reset()
	t.ldrAbs(9, regWindow, t.slot(r)+payloadOff)
	if op == bytecode.OpJumpIfFalse {
		t.jumpUnless(0xB5000000) // cbnz x9: true
	} else {
		t.jumpUnless(0xB4000000) // cbz x9: false
	}
	if t.a.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// ReturnUndef is the template of RETURN of a slot the instruction before it set to undefined: the
// result, in window slot 0, is undefined, with no copy of the slot.
func (b *TemplateBuf) ReturnUndef() (Template, bool) {
	t := b.reset()
	t.storeKind(0, value.KindUndefined)
	t.strX(31, payloadOff)
	t.edge(EdgeToReturn)
	t.t.Code = t.a.buf
	return t.t, true
}

// A Const is a constant the linker knows a slot holds: a Number (its bits in Payload), undefined, null
// or a Boolean.
type Const struct {
	Kind    uint16
	Payload uint64
}

// ConstEq is the template of op (STRICTEQ or STRICTNEQ into slot a, JUMPIFSTRICTEQ or JUMPIFSTRICTNEQ)
// of slots x and y, one of which holds kc, the other v: v's kind against kc's, and a Number's bits
// against kc's (±0 by magnitude, NaN equal to none). A kind handStrictEq's plain kinds do not hold goes
// through the kernel, as in the template of op.
func (b *TemplateBuf) ConstEq(op bytecode.Op, a, x, y, v uint16, kc Const) (Template, bool) {
	t := b.reset()
	var unequal, slow []int
	t.ldrAbs(9, regWindow, t.slot(v))
	other := len(t.a.buf)
	if kc.Kind == value.KindNumber {
		t.a.emit32(0xB5000000 | 9) // cbnz x9: not a Number
		f := math.Float64frombits(kc.Payload)
		switch {
		case f != f:
			unequal = append(unequal, t.a.bUncond())
		case f == 0:
			t.ldrAbs(10, regWindow, t.slot(v)+payloadOff)
			t.a.emit32(0xD37FF94A) // lsl x10, x10, #1: ±0 is 0
			t.a.cmpXImm(10, 0)
		default:
			t.ldrAbs(10, regWindow, t.slot(v)+payloadOff)
			t.a.movImm64(11, kc.Payload)
			t.a.emit32(0xEB0B015F) // cmp x10, x11
		}
	} else {
		t.a.cmpXImm(9, uint32(kc.Kind))
		other = t.a.bCond(condNE)
		if kc.Kind == value.KindBool {
			t.ldrAbs(10, regWindow, t.slot(v)+payloadOff)
			t.a.cmpXImm(10, uint32(kc.Payload))
		}
	}
	// The flags are EQ exactly when v equals kc.
	neq := op == bytecode.OpStrictNeq || op == bytecode.OpJumpIfStrictNeq
	jump := op == bytecode.OpJumpIfStrictEq || op == bytecode.OpJumpIfStrictNeq
	var store int
	if jump {
		cond := condNE
		if neq {
			cond = condEQ
		}
		skip := t.a.bCond(cond)
		t.edge(EdgeToTarget)
		t.a.patchBCond(skip, len(t.a.buf))
		t.edge(EdgeToNext)
	} else {
		t.a.emit32(cset(13, neq))
		store = t.a.bUncond()
	}
	// v holds another kind: unequal when it is a plain kind.
	if kc.Kind == value.KindNumber {
		t.a.patchCbz(other, len(t.a.buf))
	} else {
		t.a.patchBCond(other, len(t.a.buf))
	}
	t.a.cmpXImm(9, 63)
	slow = append(slow, t.a.bCond(condHI))
	t.a.movImm64(11, jitcore.PlainKinds)
	t.a.emit32(0x9AC9256B) // lsr x11, x11, x9
	t.a.emit32(0xF240017F) // tst x11, #1
	slow = append(slow, t.a.bCond(condEQ))
	for _, at := range unequal {
		t.a.patchBUncond(at, len(t.a.buf))
	}
	if jump {
		if neq {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.coldFrom(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(0, x, y, 2))
		cb := uint32(0xB4000000) // cbz x9: unequal
		if neq {
			cb = 0xB5000000 // cbnz x9: equal
		}
		t.jumpUnless(cb)
	} else {
		t.a.movz(13, boolBit(neq), 0)
		t.a.patchBUncond(store, len(t.a.buf))
		t.storeKind(t.slot(a), value.KindBool)
		t.strX(13, t.slot(a)+payloadOff)
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, x, y, uint8(op-bytecode.OpStrictEq)))
	}
	if t.a.far {
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}
