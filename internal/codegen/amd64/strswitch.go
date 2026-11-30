//go:build amd64

package amd64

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
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+disc kind]
	t.a.u32(slot(disc))
	t.a.emit(0x48, 0x83, 0xF8, value.KindString) // cmp rax, KindString
	t.caseBranch(t.a.jLongCond(0x85), -1)
	t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+disc payload]
	t.a.u32(slot(disc) + payloadOff)
	t.a.emit(0x48, 0x89, 0x87) // mov [rdi+temp kind], rax: an equal constant is the same cell
	t.a.u32(slot(temp))
	t.a.emit(0x48, 0x89, 0x8F) // mov [rdi+temp payload], rcx
	t.a.u32(slot(temp) + payloadOff)
	for i, k := range consts {
		t.a.emit(0x3B, 0x8A) // cmp ecx, [rdx+k payload]
		t.a.u32(uint32(k)*slotSize + payloadOff)
		t.caseBranch(t.a.jLongCond(0x84), i)
	}
	t.a.emit(0x89, 0xC8)                   // mov eax, ecx
	t.a.emit(0x44, 0x0F, 0xB6, 0x04, 0x06) // movzx r8d, byte [rsi+rax]: the cell's tag
	t.a.emit(0x41, 0x83, 0xF8, value.TagString)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x44, 0x0F, 0xB7, 0x44, 0x06, 0x02) // movzx r8d, word [rsi+rax+2]: the string's flags
	t.a.emit(0x41, 0xF7, 0xC0)                   // test r8d, StrInterned
	t.a.u32(uint32(value.StrInterned))
	slow = append(slow, t.a.jLongCond(0x84))
	t.patchCases(-1)
	t.copy16(0x82, uint32(consts[len(consts)-1])*slotSize, slot(temp))
	t.a.emit(0xE9)
	t.edge(EdgeToNext)
	for i := range consts {
		t.patchCases(i)
		t.a.emit(0xE9)
		t.edge(EdgeToTarget)
	}
	t.patchAll(slow)
	t.t.Code = t.a.buf
	return t.t, true
}

// BoolBranch is the template of JUMPIFTRUE or JUMPIFFALSE (op) of slot r when the linker knows r holds
// a Boolean: its payload is the condition.
func (b *TemplateBuf) BoolBranch(op bytecode.Op, r uint16) (Template, bool) {
	t := b.reset()
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+r payload], 0
	t.a.u32(slot(r) + payloadOff)
	t.a.emit(0)
	if op == bytecode.OpJumpIfFalse {
		t.jumpIf(0x84) // jz
	} else {
		t.jumpIf(0x85) // jnz
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// ReturnUndef is the template of RETURN of a slot the instruction before it set to undefined: the
// result, in window slot 0, is undefined, with no copy of the slot.
func (b *TemplateBuf) ReturnUndef() (Template, bool) {
	t := b.reset()
	t.storeKind(0, value.KindUndefined)
	t.storeImm(payloadOff, 0)
	t.a.emit(0xE9) // jmp rel32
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
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+v kind]
	t.a.u32(slot(v))
	var other int
	if kc.Kind == value.KindNumber {
		t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
		other = t.a.jLongCond(0x85)
		f := math.Float64frombits(kc.Payload)
		switch {
		case f != f:
			t.a.emit(0xE9) // jmp rel32: unequal
			unequal = append(unequal, t.a.label())
			t.a.u32(0)
		case f == 0:
			t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+v payload]
			t.a.u32(slot(v) + payloadOff)
			t.a.emit(0x48, 0xD1, 0xE1) // shl rcx, 1: ±0 is 0
		default:
			t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+v payload]
			t.a.u32(slot(v) + payloadOff)
			t.a.emit(0x49, 0xB8) // mov r8, the constant's bits
			t.a.u64(kc.Payload)
			t.a.emit(0x4C, 0x39, 0xC1) // cmp rcx, r8
		}
	} else {
		t.a.emit(0x48, 0x83, 0xF8, byte(kc.Kind)) // cmp rax, kind
		other = t.a.jLongCond(0x85)
		if kc.Kind == value.KindBool {
			t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+v payload], the Boolean
			t.a.u32(slot(v) + payloadOff)
			t.a.emit(byte(kc.Payload))
		}
	}
	// ZF is set exactly when v equals kc.
	neq := op == bytecode.OpStrictNeq || op == bytecode.OpJumpIfStrictNeq
	jump := op == bytecode.OpJumpIfStrictEq || op == bytecode.OpJumpIfStrictNeq
	var store int
	if jump {
		cc := byte(0x84) // je: equal
		if neq {
			cc = 0x85 // jne: unequal
		}
		t.jumpIf(cc)
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
	} else {
		if neq {
			t.a.emit(0x0F, 0x95, 0xC0) // setne al
		} else {
			t.a.emit(0x0F, 0x94, 0xC0) // sete al
		}
		t.a.emit(0x0F, 0xB6, 0xC0) // movzx eax, al
		t.a.emit(0xE9)             // jmp rel32: the store
		store = t.a.label()
		t.a.u32(0)
	}
	// v holds another kind: unequal when it is a plain kind.
	t.a.patchRel32At(other, t.a.label())
	t.a.emit(0x48, 0x83, 0xF8, 63) // cmp rax, 63
	slow = append(slow, t.a.jLongCond(0x87))
	t.a.emit(0x49, 0xB8) // mov r8, the plain kinds
	t.a.u64(jitcore.PlainKinds)
	t.a.emit(0x49, 0x0F, 0xA3, 0xC0) // bt r8, rax
	slow = append(slow, t.a.jLongCond(0x83))
	t.patchAll(unequal)
	if jump {
		t.a.emit(0xE9) // jmp rel32: unequal
		if neq {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		cc := byte(0x85) // jnz: equal
		if neq {
			cc = 0x84 // jz: unequal
		}
		t.patchAll(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(0, x, y, 2))
		t.a.emit(0x85, 0xC0) // test eax, eax
		t.jumpIf(cc)
	} else {
		t.a.emit(0xB8) // mov eax, the Boolean of "unequal"
		t.a.u32(uint32(boolBit(neq)))
		t.a.patchRel32At(store, t.a.label())
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+payload], rax
		t.a.u32(slot(a) + payloadOff)
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.patchAll(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, x, y, uint8(op-bytecode.OpStrictEq)))
	}
	t.t.Code = t.a.buf
	return t.t, true
}
