//go:build arm64

package arm64

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// Result forwarding (Sparkplug's accumulator, without an IR): an instruction that can at no cost
// leaves its result's kind in X5 and its payload in X6 as well as in its slot (TemplateBuf.Forwards), and
// the next one, linked to read them there when it reads the result, skips the slot's loads. The linker links the pair only when the
// second is no branch's or handler's target and nothing runs between the two. The slot is still
// written: handoffs, kernels, the collector and the bytecode tier read slots.
const (
	regFwdKind    = 5
	regFwdPayload = 6
)

// The operands, by bit, an instruction reads from the forward registers (ForwardIn).
const (
	FwdA uint8 = 1 << iota
	FwdB
	FwdC
)

// fwdReach bounds a window displacement an LDP or STP of the forward registers addresses: a signed
// 7-bit offset, scaled by 8.
const fwdReach = 504

// ForwardIn is the operands of op its template reads from the forward registers when the instruction
// before left them there.
func ForwardIn(op bytecode.Op) uint8 {
	switch op {
	case bytecode.OpMov, bytecode.OpGetProp, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpNot,
		bytecode.OpNullishTest, bytecode.OpTypeofIs:
		return FwdB
	case bytecode.OpReturn:
		return FwdA
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
		bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		return FwdB | FwdC
	case bytecode.OpInc, bytecode.OpBitNot:
		return FwdB
	}
	return 0
}

// ForwardBoolIn is the operands of op its template reads from the forward registers more cheaply
// when the instruction before left a Boolean there (TemplateBuf.Forwards).
func ForwardBoolIn(op bytecode.Op) uint8 {
	switch op {
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpNot:
		return FwdB
	}
	return 0
}

// ForwardTemplate is Template for an instruction that reads operands in from the forward registers,
// those of ForwardIn the instruction before left there, a Boolean with isBool (ForwardBoolIn), and,
// with tail, whose next instruction reads its result there: its slow paths and handoffs reload it.
func (b *TemplateBuf) ForwardTemplate(op bytecode.Op, x, y, z, w, numRegs uint16, u jitcore.Unit, in uint8, isBool, tail bool) (Template, bool) {
	t := b.reset()
	t.fin, t.fbool, t.ftail = in, isBool, tail
	return t.emit(op, x, y, z, w, numRegs, u)
}

// Forwards is what the template b made last leaves for the next instruction: its result in the
// forward registers (value), a Boolean there (boolean), and the offset of the reload its handoffs come
// back to (0 for none).
func (b *TemplateBuf) Forwards() (value, boolean bool, reload int) {
	return b.t.fwdOut, b.t.fwdBool, b.t.reload
}

// ldpFwd loads the slot at [X n + d], d within fwdReach, into the forward registers.
func (t *tmpl) ldpFwd(n byte, d uint32) {
	t.a.emit32(0xA9400000 | d/8<<15 | regFwdPayload<<10 | uint32(n)<<5 | regFwdKind)
}

// stpFwd stores the forward registers to window displacement d: one STP in its reach, two STRs past it.
func (t *tmpl) stpFwd(d uint32) {
	w := uint64(0xA9000000 | d/8<<15 | regFwdPayload<<10 | regWindow<<5 | regFwdKind) // stp x5, x6, [x0, d]
	if d > fwdReach {
		// str x5, [x0, d]; str x6, [x0, d+8]
		w = uint64(0xF9000000|d/8<<10|regWindow<<5|regFwdKind) | uint64(0xF9000000|(d+payloadOff)/8<<10|regWindow<<5|regFwdPayload)<<32
		t.a.buf = binary.LittleEndian.AppendUint64(t.a.buf, w)
		return
	}
	t.a.emit32(uint32(w))
}

// copyFwd is copy16 from window or pool displacement from to window displacement to through the
// forward registers, leaving the value there for the next instruction, when both displacements are in
// an LDP's and an STP's reach, which costs no more; with in, the instruction before left the value
// there, and the copy only stores it.
func (t *tmpl) copyFwd(base byte, from, to uint32, in bool) {
	switch {
	case in:
		t.stpFwd(to)
	case from <= fwdReach && to <= fwdReach:
		t.ldpFwd(base, from)
		t.stpFwd(to)
	default:
		t.copy16(base, from, to)
		return
	}
	t.fwdOut = true
}

// fwdTail ends a template that forwards its result (slot a) from its fast paths, which go on to the
// next instruction past it and say so (TemplateBuf.Forwards), when the next instruction reads it (ftail): its
// slow paths, which reach the end, and its handoffs, which come back to it (TemplateBuf.Forwards), load
// the result into the forward registers from the slot. Without one, the linker forwards nothing.
func (t *tmpl) fwdTail(a uint16) {
	if !t.ftail {
		return
	}
	t.reload = len(t.a.buf)
	// Two loads, not an LDP: a kernel or a step has just stored the slot's words one by one, and a load
	// spanning two stores waits for them to retire instead of taking their data (M-series cores).
	t.ldrAbs(regFwdKind, regWindow, t.slot(a))
	t.ldrAbs(regFwdPayload, regWindow, t.slot(a)+payloadOff)
}

// FwdReload is code that loads slot r into the forward registers, as the instruction before one linked
// to read them (a Boolean with isBool) leaves it there: for code that enters that instruction from
// elsewhere, a tier-2 body's deoptimization.
func (b *TemplateBuf) FwdReload(r uint16, isBool bool) (Template, bool) {
	t := b.reset()
	t.ftail = true
	t.fwdTail(r)
	t.t.Code = t.a.buf
	return t.t, !t.a.far
}

// boolResult stores the Boolean whose payload is in X6 to slot a, its kind through X5, which leaves
// it in the forward registers.
func (t *tmpl) boolResult(a uint16) {
	t.a.movz(regFwdKind, value.KindBool, 0)
	t.stpFwd(t.slot(a))
	t.fwdOut, t.fwdBool = true, true
}

// condKind is the register that holds slot b's kind: X5 when the instruction before left it there
// (fin), else X9, which it loads.
func (t *tmpl) condKind(b uint16) byte {
	if t.fin&FwdB != 0 {
		return regFwdKind
	}
	t.ldrAbs(9, regWindow, t.slot(b))
	return 9
}
