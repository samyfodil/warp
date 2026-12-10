//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
)

// Result forwarding (Sparkplug's accumulator, without an IR): an instruction that can at no cost
// leaves its result's slot, kind then payload, in XMM0 as well as in the slot (TemplateBuf.Forwards), or a
// Boolean result's payload in EAX (TemplateBuf.Forwards), and the next one, linked to read it there when
// it reads the result, skips the slot's loads. The linker links the pair only when the second
// is no branch's or handler's target and nothing runs between the two. The slot is still written:
// handoffs, kernels, the collector and the bytecode tier read slots. The producers are the copies
// that move the slot through XMM0 anyway and the Booleans computed in EAX; a consumer whose memory
// operands fold its loads into its compares gains nothing from a register, so the consumers are the
// copies and the tests of a known Boolean.

// The operands, by bit, an instruction reads from XMM0 (ForwardIn).
const (
	FwdA uint8 = 1 << iota
	FwdB
	FwdC
)

// ForwardIn is the operands of op its template reads from XMM0 when the instruction before left the
// slot there.
func ForwardIn(op bytecode.Op) uint8 {
	switch op {
	case bytecode.OpMov:
		return FwdB
	case bytecode.OpReturn:
		return FwdA
	}
	return 0
}

// ForwardBoolIn is the operands of op its template reads from EAX when the instruction before left a
// Boolean's payload there (TemplateBuf.Forwards).
func ForwardBoolIn(op bytecode.Op) uint8 {
	switch op {
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpNot:
		return FwdB
	}
	return 0
}

// ForwardTemplate is Template for an instruction that reads operands in from XMM0, those of
// ForwardIn the instruction before left there, or from EAX with isBool (ForwardBoolIn), and, with
// tail, whose next instruction reads its result there: its slow paths and handoffs reload it.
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

// copyFwd is copy16 from [base+from] (0x87 RDI, 0x82 RDX) to window displacement to, which leaves
// the slot in XMM0, that only stores it when the instruction before left it there (in).
func (t *tmpl) copyFwd(base byte, from, to uint32, in bool) {
	if in {
		t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+to], xmm0
		t.a.disp(to)
	} else {
		t.copy16(base, from, to)
	}
	t.fwdOut = true
}

// fwdTail ends a template that forwards its result (slot a) from its fast paths, which go on to the
// next instruction past it and say so (TemplateBuf.Forwards), when the next instruction reads it (ftail): its
// slow paths, which reach the end, and its handoffs, which come back to it (TemplateBuf.Forwards), load the
// slot into XMM0. Without one, the linker forwards nothing.
func (t *tmpl) fwdTail(a uint16) {
	if !t.ftail {
		return
	}
	t.reload = len(t.a.buf)
	// Two loads, not a MOVDQU: a kernel or a step has just stored the slot's words one by one, and a
	// load spanning two stores waits for them to retire instead of taking their data.
	t.a.emit(0xF3, 0x0F, 0x7E, 0x87) // movq xmm0, [rdi+a kind]
	t.a.disp(slot(a))
	t.a.emit(0x0F, 0x16, 0x87) // movhps xmm0, [rdi+a payload]
	t.a.disp(slot(a) + payloadOff)
}

// FwdReload is code that loads slot r into XMM0, or a Boolean's payload into EAX with isBool, as the
// instruction before one linked to read it there leaves it: for code that enters that instruction from
// elsewhere, a tier-2 body's deoptimization.
func (b *TemplateBuf) FwdReload(r uint16, isBool bool) (Template, bool) {
	t := b.reset()
	t.ftail = true
	if isBool {
		t.boolTail(r)
	} else {
		t.fwdTail(r)
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// boolTail ends a template whose result, always a Boolean, its fast paths leave the payload of in EAX
// on their way to the next instruction past it, saying so: its slow paths, which reach
// the end, and its handoffs, which come back to it (TemplateBuf.Forwards), load the payload from slot a.
func (t *tmpl) boolTail(a uint16) {
	if !t.ftail {
		return
	}
	t.reload = len(t.a.buf)
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]
	t.a.disp(slot(a) + payloadOff)
}
