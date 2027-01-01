//go:build amd64

package amd64

import (
	"encoding/binary"
	"math"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A Template is one bytecode instruction's machine code, written by hand (docs/71): nothing lies
// between the instruction and its code. The frame is the baseline frame (docs/67 §2): window slot r
// at [rdi+16r], its kind then its payload; RDX the resolved constant pool, laid out the same; RSI the
// arena. The fast path runs inline; anything else exits to the bytecode tier, which steps the
// instruction in the frame (visa.SvcBaselineOp), and the code resumes where the step leaves the pc.
type Template struct {
	Code  []byte
	Edges []TemplateEdge // rel32s to another instruction's code
	Exits []int          // each handoff's exit-code immediate
	// Owed is the exits of Exits past the instruction's writes: Go lets go of what it owes, the old
	// value at mem.HdrPyOwed and the instruction's deaths, and the code goes on at the next one.
	Owed []int
	// Returns is the exits of Exits that return from a frame Go entered (HandoffReturnFlag).
	Returns []int
	// HostCalls is the exits of Exits that are a host function's call (mem.HdrHostCall), whose exit
	// code names the call's continuation (Resume) for the trampoline's hook to go on at.
	HostCalls []int
	// Done is the exits of Exits past a Python call's return, its CALL-DONE: the callee returned.
	Done []int
	// Resume is where a call's or a construct's callee returns to, its call record's offset (0: no
	// call).
	Resume int
}

// A TemplateEdge is the rel32 at Off, to what Kind names.
type TemplateEdge struct {
	Off  int
	Kind TemplateEdgeKind
}

// TemplateEdgeKind is where a template edge goes.
type TemplateEdgeKind uint8

const (
	EdgeToNext   TemplateEdgeKind = iota // the next instruction
	EdgeToTarget                         // the instruction's branch target
	EdgeToReturn                         // the function's return stub
	// EdgeSite is not a rel32 but the low word of a call's record word1 (jitcore.HandCall's R10):
	// the offset in the function's code of the call's resume (Template.Resume), which the linker
	// writes.
	EdgeSite
)

// EmitTemplate is op's template for operands a, b and c in a function of numRegs registers of unit
// u, d what the linker knows of them that its kernel reads (GETPROP's key, jitcore.KeyLength and
// jitcore.KeyTail): a handoff for an op with no code of its own. It is false when the operands are
// past what it encodes.
func EmitTemplate(op bytecode.Op, a, b, c, d, numRegs uint16, u jitcore.Unit) (Template, bool) {
	var t tmpl
	return t.emit(op, a, b, c, d, numRegs, u)
}

// emit is EmitTemplate into t, which is empty.
func (t *tmpl) emit(op bytecode.Op, a, b, c, d, numRegs uint16, u jitcore.Unit) (Template, bool) {
	if numRegs > math.MaxUint16-2 {
		return Template{}, false
	}
	this, fnObj := numRegs+1, numRegs+2
	switch op {
	case bytecode.OpMov:
		t.copyFwd(0x87, slot(b), slot(a), t.fin&FwdB != 0)
	case bytecode.OpNop: // no code: the next instruction's follows
	case bytecode.OpLoadConst:
		t.copyFwd(0x82, slot(b), slot(a), false)
	case bytecode.OpLoadWideConst:
		t.copyFwd(0x82, (u.WideConsts+(uint32(b)|uint32(c)<<16))*slotSize, slot(a), false)
	case bytecode.OpLoadUndef:
		t.storeEmpty(a, value.KindUndefined)
	case bytecode.OpLoadSmallInt:
		t.a.emit(0x48, 0xB8) // mov rax, the Number's bits
		t.a.u64(math.Float64bits(float64(int16(b))))
		t.a.emit(0x66, 0x48, 0x0F, 0x6E, 0xC0) // movq xmm0, rax
		t.storeNumber(a)
	case bytecode.OpLoadTDZ, bytecode.OpLoadHole: // the TDZ sentinel is the hole
		t.storeEmpty(a, value.KindMissing)
	case bytecode.OpLoadThis:
		t.handoffIfKind(slot(this), value.KindMissing) // a derived constructor's before super()
		t.copy16(0x87, slot(this), slot(a))
	case bytecode.OpLoadFuncObj:
		t.copyFwd(0x87, slot(fnObj), slot(a), false)
	case bytecode.OpLoadNewTarget:
		// The frame's new.target metadata slot, which follows the function object's.
		if fnObj == math.MaxUint16 {
			t.handoff()
			break
		}
		t.copy16(0x87, slot(fnObj+1), slot(a))
	case bytecode.OpCheckTDZ:
		t.handoffIfKind(slot(a), value.KindMissing)
	case bytecode.OpTypeof:
		// typeof is a function of the kind alone (value.TypeofNameForKind): R[a] is the interned name
		// at R[b]'s kind in the typeof table (TagTypeofTable), whose TypeofSlots cover every kind.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(b))
		t.markedKind(b, value.KindUndefined)
		t.a.emit(0x83, 0xE0, value.TypeofSlots-1) // and eax, TypeofSlots-1
		t.a.emit(0x8B, 0x8A)                      // mov ecx, [rdx+d]: the typeof table's ref
		t.a.disp(u.TypeofTable*slotSize + payloadOff)
		t.a.emit(0x48, 0x8D, 0x0C, 0x81) // lea rcx, [rcx+rax*4]
		t.a.emit(0x8B, 0x8C, 0x0E)       // mov ecx, [rsi+rcx+CellHeaderSize]
		t.a.dispSIB(mem.CellHeaderSize)
		t.storeKind(slot(a), value.KindString)
		t.a.emit(0x48, 0x89, 0x8F) // mov [rdi+d+8], rcx
		t.a.disp(slot(a) + payloadOff)
	case bytecode.OpNullishTest:
		// R[a] = whether R[b]'s kind is one of mask c's.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(b))
		if value.UndetectableMatters(uint64(c)) {
			t.markedKind(b, value.KindBitUndetectable)
		}
		t.a.emit(0xB9) // mov ecx, mask
		t.a.u32(uint32(c))
		t.a.emit(0x0F, 0xA3, 0xC1) // bt ecx, eax
		t.a.emit(0x0F, 0x92, 0xC0) // setc al
		t.a.emit(0x0F, 0xB6, 0xC0) // movzx eax, al
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+d+8], rax
		t.a.disp(slot(a) + payloadOff)
		t.fwdBool = true
	case bytecode.OpIntrinsicIs:
		// R[a] = whether R[b] is the function slot c of the intrinsic ref table names (none for a zero slot).
		t.a.emit(0x8B, 0x8A) // mov ecx, [rdx+d]: the table's ref
		t.a.disp(u.PushTable*slotSize + payloadOff)
		t.a.emit(0x8B, 0x8C, 0x0E) // mov ecx, [rsi+rcx+d]: slot c
		t.a.dispSIB(mem.CellHeaderSize + 4*uint32(c))
		t.a.emit(0x31, 0xC0)       // xor eax, eax
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], KindFunction
		t.a.disp(slot(b))
		t.a.emit(value.KindFunction)
		other := t.a.label()
		t.a.emit(0x75, 0)    // jne past the setcc
		t.a.emit(0x85, 0xC9) // test ecx, ecx
		none := t.a.label()
		t.a.emit(0x74, 0)    // jz past the setcc
		t.a.emit(0x3B, 0x8F) // cmp ecx, [rdi+d+8]: its ref
		t.a.disp(slot(b) + payloadOff)
		t.a.emit(0x0F, 0x94, 0xC0) // sete al
		t.a.patchRel8(other, t.a.label())
		t.a.patchRel8(none, t.a.label())
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+d+8], rax
		t.a.disp(slot(a) + payloadOff)
		t.fwdBool = true
	case bytecode.OpCheckCoercible:
		// undefined and null are adjacent kinds: one unsigned compare of the kind less undefined's.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(a))
		t.a.emit(0x48, 0x83, 0xE8, value.KindUndefined) // sub rax, KindUndefined
		t.a.emit(0x48, 0x83, 0xF8, value.KindNull-value.KindUndefined)
		t.a.emit(0x77, jitcore.HandoffLen) // ja past the handoff
		t.handoff()
	case bytecode.OpToString:
		// A String is its own ToString; a Number, undefined, null or a Boolean goes through the kernel,
		// which answers in out slot 0.
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b], KindString
		t.a.disp(slot(b))
		t.a.emit(value.KindString)
		t.a.emit(0x75, 0) // jne the kernel
		other := len(t.a.buf)
		t.copy16(0x87, slot(b), slot(a))
		t.a.emit(0xEB, 0) // jmp past the kernel
		done := len(t.a.buf)
		t.a.buf[other-1] = byte(len(t.a.buf) - other)
		ok := t.enter(jitcore.HandToString, jitcore.Ops(a, b, 0, 0))
		t.handoff()
		t.a.patchRel32At(ok, len(t.a.buf))
		t.outSlotTo(a)
		t.a.buf[done-1] = byte(len(t.a.buf) - done)
	case bytecode.OpToPropertyKey:
		// Only an object or a function, adjacent kinds, runs code to become a key.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x83, 0xE8, value.KindObject) // sub rax, KindObject
		t.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject)
		t.a.emit(0x77, jitcore.HandoffLen) // ja past the handoff
		t.handoff()
		t.copy16(0x87, slot(b), slot(a))
	case bytecode.OpToNum:
		// A Number is its own ToNumber.
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], KindNumber
		t.a.disp(slot(b))
		t.a.emit(value.KindNumber)
		t.a.emit(0x74, jitcore.HandoffLen) // je past the handoff
		t.handoff()
		t.copy16(0x87, slot(b), slot(a))
	case bytecode.OpToNumeric:
		// A Number or a BigInt is its own ToNumeric.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x85, 0xC0)                   // test rax, rax (KindNumber)
		t.a.emit(0x74, 6+jitcore.HandoffLen)         // je past the compare and the handoff
		t.a.emit(0x48, 0x83, 0xF8, value.KindBigInt) // cmp rax, KindBigInt
		t.a.emit(0x74, jitcore.HandoffLen)           // je past the handoff
		t.handoff()
		t.copy16(0x87, slot(b), slot(a))
	case bytecode.OpNeg:
		// A Number's negation inline (NaN past it, to be canonical); anything else hands off.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
		slow := t.a.jLongCond(0x85)
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b payload]
		t.a.disp(slot(b) + payloadOff)
		t.a.emit(0x48, 0x0F, 0xBA, 0xF8, 63)   // btc rax, 63: the sign
		t.a.emit(0x66, 0x48, 0x0F, 0x6E, 0xC0) // movq xmm0, rax
		t.numberResult(a, slow)
		t.handoff()
	case bytecode.OpInc: // ++ (selector 4) or -- (5)
		// A Number's ± 1 inline; anything else through the kernel.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
		slow := t.a.jLongCond(0x85)
		t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+b payload]
		t.a.disp(slot(b) + payloadOff)
		t.a.emit(0x48, 0xB8) // mov rax, 1.0
		t.a.u64(math.Float64bits(1))
		t.a.emit(0x66, 0x48, 0x0F, 0x6E, 0xC8)   // movq xmm1, rax
		t.a.emit(0xF2, 0x0F, fpArith[1&c], 0xC1) // addsd or subsd xmm0, xmm1
		t.numberResult(a, slow)
		t.call(jitcore.HandArith, jitcore.Ops(a, b, 0, 4+uint8(c)))
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv:
		// Two Numbers inline; anything else through the kernel.
		slow := t.numbers(b, c)
		t.a.emit(0xF2, 0x0F, fpArith[op-bytecode.OpAdd], 0xC1) // addsd, subsd, mulsd or divsd xmm0, xmm1
		t.numberResult(a, slow)
		t.call(jitcore.HandArith, jitcore.Ops(a, b, c, uint8(op-bytecode.OpAdd)))
	case bytecode.OpMod:
		t.call(jitcore.HandArith, jitcore.Ops(a, b, c, 6))
	case bytecode.OpPow:
		// The kernel answers in out slot 0.
		ok := t.enter(jitcore.HandPow, jitcore.Ops(a, b, c, 0))
		t.handoff()
		t.a.patchRel32At(ok, len(t.a.buf))
		t.outSlotTo(a)
	case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr:
		// Two Numbers whose truncations fit an int64, as the kernel takes them, inline; anything else
		// through the kernel.
		sel := op - bytecode.OpBitAnd
		slow := t.int32s(b, c)
		t.a.emit(bitOps[sel][0], bitOps[sel][1])
		t.int32Result(a, op == bytecode.OpUShr, slow)
		t.call(jitcore.HandBitwise, jitcore.Ops(a, b, c, uint8(sel)))
	case bytecode.OpBitNot:
		slow := t.int32s(b, b)
		t.a.emit(0xF7, 0xD0) // not eax
		t.int32Result(a, false, slow)
		t.call(jitcore.HandBitwise, jitcore.Ops(a, b, b, 6))
	case bytecode.OpArrayPlainLen:
		t.call(jitcore.HandArrayPlainLen, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpForOfFastGuard:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandForOfGuard, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpForOfFastClose:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandForOfClose, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetIterator:
		// A sync iterator (c bit 0 clear) of an array; with bit 1 its next, cached into a+1.
		if c&1 != 0 {
			t.handoff()
			break
		}
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandGetIter, jitcore.Ops(a, b, c, 0))
	case bytecode.OpIterNext:
		// A sync for-of's step (d 1: its result's test and done read follow), a built-in iterator's in
		// the kernel or next()'s call: the result comes back in the out slot.
		if d != 1 {
			t.handoff()
			break
		}
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.a.emit(0x44, 0x8B, 0xA2) // mov r12d, [rdx+d]: the scratch result's mirror cell's ref
		t.a.disp(u.IterScratch*slotSize + payloadOff)
		t.call(jitcore.HandIterNext, jitcore.Ops(a, b, c, 0))
		t.outSlotTo(a)
	case bytecode.OpIterResultCheck:
		// An object or a function, adjacent kinds, passes; anything else is the bytecode tier's TypeError.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(a))
		t.a.emit(0x48, 0x83, 0xE8, value.KindObject) // sub rax, KindObject
		t.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject)
		t.a.emit(0x76, jitcore.HandoffLen) // jbe past the handoff
		t.handoff()
	case bytecode.OpArrayMethodGuard:
		if c >= bytecode.NumArrayMethods {
			t.handoff()
			break
		}
		sel := uint8(0)
		if bytecode.ArrayMethodSpecies(c) {
			// map's and filter's species too (selector 1), read at the slice row of the fold table cell, its ref in X2.
			t.a.emit(0x8B, 0x82) // mov eax, [rdx+d]: the fold table cell's ref
			t.a.disp(u.FoldTable*slotSize + payloadOff)
			t.a.emit(0x05) // add eax, the row's first slot
			t.a.u32(uint32(4 * bytecode.FoldRefSlot(bytecode.FoldArraySlice, 0)))
			t.a.emit(0x66, 0x0F, 0x6E, 0xD0) // movd xmm2, eax
			sel = 1
		}
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandArrayMethodGuard, jitcore.Ops(a, b, uint16(4*value.ArrayMethodSlot(int(c), 0)), sel))
	case bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte:
		// Two Numbers compared inline; anything else through the kernel, which takes b > c as c < b.
		slow := t.numbers(b, c)
		cc := t.fpCompare(int(op - bytecode.OpLt))
		t.a.emit(0x0F, cc+0x10, 0xC0) // seta or setae al
		t.a.emit(0x0F, 0xB6, 0xC0)    // movzx eax, al
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
		t.a.disp(slot(a) + payloadOff)
		t.fwdBool = true
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.coldFrom([]int{slow})
		if op == bytecode.OpLt || op == bytecode.OpLte {
			t.call(jitcore.HandCompare, jitcore.Ops(a, b, c, uint8(op-bytecode.OpLt)))
		} else {
			t.call(jitcore.HandCompare, jitcore.Ops(a, c, b, uint8(op-bytecode.OpGt)))
		}
		t.boolTail(a)
	case bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte:
		// Two Numbers compared inline, the jump taken when the comparison fails; anything else through
		// the kernel, its answer in EAX.
		slow := t.numbers(b, c)
		t.a.emit(0x0F, t.fpCompare(int(op-bytecode.OpJumpIfNotLt))) // the comparison holds: the next instruction
		t.edge(EdgeToNext)
		t.a.emit(0xE9) // jmp rel32: the target
		t.edge(EdgeToTarget)
		t.coldFrom([]int{slow})
		if op == bytecode.OpJumpIfNotLt || op == bytecode.OpJumpIfNotLte {
			t.call(jitcore.HandCompare, jitcore.Ops(0, b, c, 2|uint8(op-bytecode.OpJumpIfNotLt)))
		} else {
			t.call(jitcore.HandCompare, jitcore.Ops(0, c, b, 2|uint8(op-bytecode.OpJumpIfNotGt)))
		}
		t.a.emit(0x85, 0xC0) // test eax, eax
		t.jumpIf(0x84)       // jz
	case bytecode.OpNot:
		// A Boolean flipped, and the kinds whose ToBoolean needs no call, inline; the rest through the
		// kernel.
		if t.fbool {
			t.a.emit(0x83, 0xF0, 0x01) // xor eax, 1: the Boolean the instruction before left in EAX
			t.storeKind(slot(a), value.KindBool)
			t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
			t.a.disp(slot(a) + payloadOff)
			t.fwdBool = true
			break
		}
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b kind], KindBool
		t.a.disp(slot(b))
		t.a.emit(value.KindBool)
		other := t.a.jLongCond(0x85)
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b payload]
		t.a.disp(slot(b) + payloadOff)
		t.a.emit(0x83, 0xF0, 0x01) // xor eax, 1
		t.a.emit(0xE9)             // jmp rel32: the store
		store := t.a.label()
		t.a.u32(0)
		t.a.patchRel32At(other, t.a.label())
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
		t.a.disp(slot(b))
		truthy, falsy, slow := t.truthKinds(b)
		t.patchAll(truthy)
		t.a.emit(0x31, 0xC0) // xor eax, eax
		t.a.emit(0xE9)       // jmp rel32: the store
		toStore := t.a.label()
		t.a.u32(0)
		t.patchAll(falsy)
		t.a.emit(0xB8) // mov eax, 1
		t.a.u32(1)
		t.a.patchRel32At(store, t.a.label())
		t.a.patchRel32At(toStore, t.a.label())
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
		t.a.disp(slot(a) + payloadOff)
		t.fwdBool = true
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.coldFrom([]int{slow})
		t.call(jitcore.HandTruthy, jitcore.Ops(a, b, 0, 1))
		t.boolTail(a)
	case bytecode.OpEq, bytecode.OpNeq:
		// Operands of one kind are of one type, which == compares as === does; any other pair hands off.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x3B, 0x87) // cmp rax, [rdi+c kind]
		t.a.disp(slot(c))
		t.a.emit(0x74, jitcore.HandoffLen) // je past the handoff
		t.handoff()
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, b, c, uint8(op-bytecode.OpEq)))
	case bytecode.OpStrictEq, bytecode.OpStrictNeq:
		// The answer is the Boolean of the inline comparison, or the kernel's.
		neq := op == bytecode.OpStrictNeq
		differ, slow := t.strictEq(b, c)
		if neq {
			t.a.emit(0x34, 0x01) // xor al, 1
		}
		t.a.emit(0x0F, 0xB6, 0xC0) // movzx eax, al
		t.a.emit(0xE9)             // jmp rel32: the store
		store := t.a.label()
		t.a.u32(0)
		t.a.patchRel32At(differ, t.a.label())
		t.plainKindsOrSlow(&slow)
		t.a.emit(0xB8) // mov eax, the Boolean of "unequal"
		t.a.u32(uint32(boolBit(neq)))
		t.a.patchRel32At(store, t.a.label())
		t.storeKind(slot(a), value.KindBool)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+payload], rax
		t.a.disp(slot(a) + payloadOff)
		t.fwdBool = true
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, b, c, uint8(op-bytecode.OpStrictEq)))
		t.boolTail(a)
	case bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		// The branch follows the inline comparison, or the kernel's answer in EAX.
		neq := op == bytecode.OpJumpIfStrictNeq
		cc := byte(0x85) // jnz: equal
		if neq {
			cc = 0x84 // jz: unequal
		}
		differ, slow := t.strictEq(b, c)
		t.a.emit(0x84, 0xC0) // test al, al
		t.jumpIf(cc)
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.a.patchRel32At(differ, t.a.label())
		t.plainKindsOrSlow(&slow)
		t.a.emit(0xE9) // jmp rel32: unequal
		if neq {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.coldFrom(slow) // a different kind, as warm as the same one, stays
		t.call(jitcore.HandStrictEq, jitcore.Ops(0, b, c, 2))
		t.a.emit(0x85, 0xC0) // test eax, eax
		t.jumpIf(cc)
	case bytecode.OpGetBox:
		// The box's value, unless the binding is still in its TDZ (C bit 1 says it never is); anything
		// else through the kernel.
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b kind], KindBox
		t.a.disp(slot(b))
		t.a.emit(value.KindBox)
		slow := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+b payload]
		t.a.disp(slot(b) + payloadOff)
		t.boxValueOf(a, c&2 == 0, &slow)
		t.coldFrom(slow)
		t.call(jitcore.HandGetBox, jitcore.Ops(a, b, 0, 0))
		t.fwdTail(a)
	case bytecode.OpSetBox:
		// A store the collector's barrier needs nothing for (barrierFree) inline; anything else through
		// the kernel.
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a kind], KindBox
		t.a.disp(slot(a))
		t.a.emit(value.KindBox)
		slow := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]
		t.a.disp(slot(a) + payloadOff)
		t.barrierFree(b, &slow)
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+b]
		t.a.disp(slot(b))
		t.a.emit(0x0F, 0x11, 0x84, 0x06) // movups [rsi+rax+body], xmm0
		t.a.dispSIB(mem.CellHeaderSize)
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.call(jitcore.HandSetBox, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetUpval:
		// Upvalue b's box, through the array OpLoadUpvals keeps in slot d-1 or else the running
		// function's upvalue cell, read as OpGetBox reads one; C=1 says it never holds the hole.
		if d != 0 {
			slow := t.keptUpvals(d - 1)
			t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+box b]
			t.a.dispSIB(uint32(mem.CellHeaderSize) + 4*uint32(b))
			t.boxValueOf(a, c&1 == 0, &slow)
			t.coldFrom(slow)
			t.call(jitcore.HandGetUpval, jitcore.Ops(a, fnObj, b, 0))
			t.fwdTail(a)
			break
		}
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn kind], KindFunction
		t.a.disp(slot(fnObj))
		t.a.emit(value.KindFunction)
		slow := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
		t.a.disp(slot(fnObj) + payloadOff)
		// A closure a template bore (birth) keeps its FuncCell and upvalue array right after it: each
		// is checked where it should be, so the three loads go out at once, not one after another.
		var general []int
		for _, w := range [2][2]uint32{{mem.CellHeaderSize + value.ObjInternalOff, birthObjTotal},
			{birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff, birthObjTotal + birthCellTotal}} {
			t.a.emit(0x8D, 0x88) // lea ecx, [rax+where it should be]
			t.a.disp(w[1])
			t.a.emit(0x3B, 0x8C, 0x06) // cmp ecx, [rsi+rax+the ref's field]
			t.a.dispSIB(w[0])
			general = append(general, t.a.jLongCond(0x85))
		}
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+the array's box b]
		t.a.dispSIB(birthObjTotal + birthCellTotal + uint32(mem.CellHeaderSize) + 4*uint32(b))
		box := t.a.label()
		t.boxValueOf(a, c&1 == 0, &slow)
		t.patchAll(general)
		for _, off := range []uint32{mem.CellHeaderSize + value.ObjInternalOff, mem.CellHeaderSize + value.FuncUpvalsOff} {
			t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+off]
			t.a.dispSIB(off)
			t.a.emit(0x85, 0xC0) // test eax, eax
			slow = append(slow, t.a.jLongCond(0x84))
		}
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+box b]
		t.a.dispSIB(uint32(mem.CellHeaderSize) + 4*uint32(b))
		t.a.emit(0xE9) // jmp the box's read
		t.a.u32(uint32(int32(box - (t.a.label() + 4))))
		t.coldFrom(slow)
		t.call(jitcore.HandGetUpval, jitcore.Ops(a, fnObj, b, 0))
		t.fwdTail(a)
	case bytecode.OpSetUpval:
		// A value holding no ref into the box of upvalue a of a closure a template bore (its cells
		// checked where its birth puts them, as GETUPVAL's are), out of its dead zone, inline; anything
		// else through the kernel; with the array OpLoadUpvals keeps in slot d-1, its box from there. C=1
		// says the box never holds the hole.
		var slow []int
		if d != 0 {
			slow = append(slow, t.keptUpvals(d-1)...)
			t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+box a]
			t.a.dispSIB(uint32(mem.CellHeaderSize) + 4*uint32(a))
			t.barrierFree(b, &slow)
			t.storeBoxLive(b, c&1 == 0, &slow)
			t.coldFrom(slow)
			t.call(jitcore.HandSetUpval, jitcore.Ops(b, fnObj, a, 0))
			break
		}
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn kind], KindFunction
		t.a.disp(slot(fnObj))
		t.a.emit(value.KindFunction)
		slow = append(slow, t.a.jLongCond(0x85))
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
		t.a.disp(slot(fnObj) + payloadOff)
		for _, w := range [2][2]uint32{{mem.CellHeaderSize + value.ObjInternalOff, birthObjTotal},
			{birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff, birthObjTotal + birthCellTotal}} {
			t.a.emit(0x8D, 0x88) // lea ecx, [rax+where it should be]
			t.a.disp(w[1])
			t.a.emit(0x3B, 0x8C, 0x06) // cmp ecx, [rsi+rax+the ref's field]
			t.a.dispSIB(w[0])
			slow = append(slow, t.a.jLongCond(0x85))
		}
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+the array's box a]
		t.a.dispSIB(birthObjTotal + birthCellTotal + uint32(mem.CellHeaderSize) + 4*uint32(a))
		t.barrierFree(b, &slow)
		t.storeBoxLive(b, c&1 == 0, &slow)
		t.coldFrom(slow)
		t.call(jitcore.HandSetUpval, jitcore.Ops(b, fnObj, a, 0))
	case bytecode.OpLoadUpvals:
		// The running closure's upvalue array, its ref the payload of a Number; 0 when it has none.
		t.a.emit(0x31, 0xC0)       // xor eax, eax
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn kind], KindFunction
		t.a.disp(slot(fnObj))
		t.a.emit(value.KindFunction)
		none := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
		t.a.disp(slot(fnObj) + payloadOff)
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+the function's cell]
		t.a.dispSIB(mem.CellHeaderSize + value.ObjInternalOff)
		t.a.emit(0x85, 0xC0) // test eax, eax
		none = append(none, t.a.jLongCond(0x84))
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+the cell's upvalue array]
		t.a.dispSIB(mem.CellHeaderSize + value.FuncUpvalsOff)
		t.patchAll(none)
		t.storeKind(slot(a), value.KindNumber)
		t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
		t.a.disp(slot(a) + payloadOff)
	case bytecode.OpBoxLocal:
		t.call(jitcore.HandBoxLocal, jitcore.Ops(a, 0, 0, 0))
	case bytecode.OpBoxLocals:
		t.call(jitcore.HandBoxLocals, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetCtx:
		// Slot c of the context in R[b], unless it holds the hole: the dead zone hands off.
		off := uint32(mem.CellHeaderSize) + uint32(value.CtxSlotOff(c))
		slow := t.ctxRef(b)
		t.a.emit(0x48, 0x83, 0xBC, 0x06) // cmp qword [rsi+rax+off], KindMissing
		t.a.dispSIB(off)
		t.a.emit(value.KindMissing)
		slow = append(slow, t.a.jLongCond(0x84))
		t.a.emit(0x0F, 0x10, 0x84, 0x06) // movups xmm0, [rsi+rax+off]
		t.a.dispSIB(off)
		t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
		t.a.disp(slot(a))
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.handoff()
	case bytecode.OpSetCtx:
		t.call(jitcore.HandSetCtx, jitcore.Ops(a, b, c, 0))
	case bytecode.OpNewCtx:
		t.call(jitcore.HandNewCtx, jitcore.Ops(a, b, c, 0))
	case bytecode.OpCopyCtx:
		t.call(jitcore.HandCopyCtx, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpCtxParent:
		// The parent of the context in R[b]; the outermost context's (undefined) hands off.
		slow := t.ctxRef(b)
		t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+parent]
		t.a.dispSIB(mem.CellHeaderSize + value.CtxParentOff)
		t.a.emit(0x85, 0xC0) // test eax, eax
		slow = append(slow, t.a.jLongCond(0x84))
		t.ctxResult(a)
		t.coldFrom(slow)
		t.handoff()
	case bytecode.OpLoadClosureCtx:
		// The running closure's context, through its function cell; none hands off.
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn kind], KindFunction
		t.a.disp(slot(fnObj))
		t.a.emit(value.KindFunction)
		slow := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
		t.a.disp(slot(fnObj) + payloadOff)
		for _, off := range []uint32{mem.CellHeaderSize + value.ObjInternalOff, mem.CellHeaderSize + value.FuncUpvalsOff} {
			t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+off]
			t.a.dispSIB(off)
			t.a.emit(0x85, 0xC0) // test eax, eax
			slow = append(slow, t.a.jLongCond(0x84))
		}
		t.ctxResult(a)
		t.coldFrom(slow)
		t.handoff()
	case bytecode.OpCall:
		if t.site.Callee != 0 {
			t.recordCallee(b, t.site.Callee)
		}
		t.callFn(a, b, c)
	case bytecode.OpCallSpread:
		t.siteRecord(a)
		t.callVia(jitcore.HandCallSpread, a, b, c)
	case bytecode.OpStrCharCodeAt, bytecode.OpArrayPush, bytecode.OpIsArray, bytecode.OpIsInteger,
		bytecode.OpIsFinite, bytecode.OpIsNaN, bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc,
		bytecode.OpMathAbs, bytecode.OpMathSqrt, bytecode.OpMathRound:
		// The fold is the call it guards: the builtin's own code is its fast path.
		t.callFn(a, b, 1)
	case bytecode.OpMathMax, bytecode.OpMathMin:
		t.callFn(a, b, 2)
	case bytecode.OpBuiltinFold:
		t.callFn(a, b, uint16(bytecode.BuiltinFoldRowOf(int(c)).Argc))
	case bytecode.OpPushHandler:
		// The block's instruction index is d<<16|a.
		pc := (uint32(d)<<16 | uint32(a)) * bytecode.InstrSize
		t.call(jitcore.HandPushHandler, jitcore.Ops(uint16(pc), b, uint16(pc>>16), uint8(c)))
	case bytecode.OpPopHandler:
		t.call(jitcore.HandPopHandler, 0)
	case bytecode.OpInstanceof:
		t.call(jitcore.HandInstanceof, jitcore.Ops(a, b, c, 0))
	case bytecode.OpDeleteIndex:
		t.call(jitcore.HandDeleteIndex, jitcore.Ops(a, b, c, 0))
	case bytecode.OpDeleteProp:
		t.call(jitcore.HandDeleteIndex, jitcore.Ops(a, b, c, 1)) // the key the name constant c
	case bytecode.OpIn, bytecode.OpForInAlive:
		// A for-in key still a property of its object is `key in obj`, unless a proxy on the object's
		// chain makes it the trap-aware visit's (selector 1, arm64's template).
		t.a.emit(0x44, 0x8B, 0xAA) // mov r13d, [rdx+d]: the function-meta cell's ref, its tail key names
		t.a.disp(u.FnMeta*slotSize + payloadOff)
		sel := uint8(0)
		if op == bytecode.OpForInAlive {
			sel = 1
		}
		t.call(jitcore.HandIn, jitcore.Ops(a, b, c, sel))
	case bytecode.OpMethodGuard:
		// The probe may always answer unproven; the property read after it runs in machine code.
		t.storeEmpty(a, value.KindUndefined)
	case bytecode.OpFuncIs:
		// The linker hands the flat function in c and d.
		t.call(jitcore.HandFuncIs, jitcore.Ops(a, b, c, uint8(d)))
	case bytecode.OpConstruct:
		if t.site.Callee != 0 {
			t.recordCallee(b, t.site.Callee)
		}
		t.construct(a, b, c)
	case bytecode.OpSuperCall:
		// d: the linker's word that the running function is a derived constructor whose this only its
		// frame holds (no field initializers, no this box, no environment); slot a apart from the
		// arguments.
		if d == 0 || a >= b && a < b+c {
			t.handoff()
			break
		}
		t.a.emit(0x41, 0xBA) // mov r10d, this's displacement
		t.a.u32(slot(this))
		t.call(jitcore.HandSuperCall, jitcore.Ops(a, b, c, 0))
		t.superBind(a, this)
	case bytecode.OpSuperCallSpread:
		// d as OpSuperCall's; the arguments copied from slot a+1 on, at most c of them.
		if d == 0 {
			t.handoff()
			break
		}
		t.a.emit(0x41, 0xBA) // mov r10d, this's displacement
		t.a.u32(slot(this))
		t.call(jitcore.HandSuperCallSpread, jitcore.Ops(a, b, c, 0))
		t.superBind(a, this)
	case bytecode.OpSpread:
		t.call(jitcore.HandObjSpread, jitcore.Ops(a, b, c, 0))
	case bytecode.OpSetHome:
		t.call(jitcore.HandSetHome, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpSetProtoObj:
		if c != 0 {
			t.handoff()
			break
		}
		t.call(jitcore.HandSetProtoObj, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpClosureUpvalBox:
		t.call(jitcore.HandClosureUpvalBox, jitcore.Ops(a, b, c, 0))
	case bytecode.OpGetPrivate:
		t.call(jitcore.HandGetPrivate, jitcore.Ops(a, b, c, 0))
	case bytecode.OpSetPrivate:
		t.call(jitcore.HandSetPrivate, jitcore.Ops(a, b, c, 0))
	case bytecode.OpAddPrivate:
		t.call(jitcore.HandAddPrivate, jitcore.Ops(a, b, c, 0))
	case bytecode.OpHasPrivate, bytecode.OpHasPrivateMethod:
		t.call(jitcore.HandHasPrivate, jitcore.Ops(a, b, c, 0))
	case bytecode.OpGetPrivateMethod:
		t.callLanding(jitcore.HandGetPrivateMethod, jitcore.Ops(a, b, c, 0), a)
	case bytecode.OpAppendElem:
		t.call(jitcore.HandAppendElem, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpNewArrayRes:
		// The reservation is a hint the appends make good: an empty literal's birth.
		t.call(jitcore.HandNewArray, jitcore.Ops(a, a, 0, 0))
	case bytecode.OpNewArray:
		t.call(jitcore.HandNewArray, jitcore.Ops(a, b, c, 0))
	case bytecode.OpNewObject:
		t.call(jitcore.HandNewObject, jitcore.Ops(a, uint16(value.PlainCap(int(b))), 0, 0))
	case bytecode.OpNewRegExp:
		t.call(jitcore.HandNewRegExp, jitcore.Ops(a, b, c, 0))
	case bytecode.OpGetIndex:
		t.callLanding(jitcore.HandGetIndex, jitcore.Ops(a, b, c, 0), a)
	case bytecode.OpSetIndex:
		t.call(jitcore.HandSetIndex, jitcore.Ops(a, b, c, 0))
	case bytecode.OpEnumKeys:
		// for-in's keys of a plain object whose chain adds none (selector 2); the rest hands off.
		t.call(jitcore.HandNewArray, jitcore.Ops(a, b, 0, 2))
	case bytecode.OpArrayCreate:
		// ArrayCreate of a Number length (selector 1); the rest hands off.
		t.call(jitcore.HandNewArray, jitcore.Ops(a, b, 0, 1))
	case bytecode.OpArrayHas:
		// HasProperty of an array's element (selector 1); the rest hands off.
		t.call(jitcore.HandGetIndex, jitcore.Ops(a, b, c, 1))
	case bytecode.OpDefineIndex:
		// CreateDataPropertyOrThrow of an array's element (selector 1); the rest hands off.
		t.call(jitcore.HandSetIndex, jitcore.Ops(a, b, c, 1))
	case bytecode.OpDefineProp:
		t.call(jitcore.HandDefineProp, jitcore.Ops(a, b, c, 0))
	case bytecode.OpGetProp:
		t.ownEntryProbe(a, b, c, u.NameIC, t.shapes && d&jitcore.KeyExotic == 0)
		t.icRefR8(u.NameIC, c)
		t.getPropCall(a, b, c, d)
	case bytecode.OpSetProp:
		if t.shapes {
			t.shapeWrite(a, b, c, u.NameIC)
		}
		t.icRefR8(u.NameIC, b)
		t.call(jitcore.HandSetProp, jitcore.PropOps(a, b, c, d))
	case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the global box cache cell's ref
		t.a.disp(u.GlobalCache*slotSize + payloadOff)
		// The kernel's read inline: an entry of the live generation names the binding's box; a stale
		// entry and the TDZ sentinel go on to the kernel.
		entry := mem.CellHeaderSize + value.GCacheEntriesOff + 8*uint32(b)
		t.a.emit(0x42, 0x8B, 0x84, 0x06) // mov eax, [rsi+r8+the entry's generation]
		t.a.dispSIB(entry + 4)
		t.a.emit(0x25) // and eax, GCacheDataMask: an accessor entry keeps its bit and misses
		t.a.u32(value.GCacheDataMask)
		t.a.emit(0x42, 0x3B, 0x84, 0x06) // cmp eax, [rsi+r8+the live generation]
		t.a.dispSIB(mem.CellHeaderSize + value.GCacheGenOff)
		slow := []int{t.a.jLongCond(0x85)}
		t.a.emit(0x42, 0x8B, 0x84, 0x06) // mov eax, [rsi+r8+the entry's box]
		t.a.dispSIB(entry)
		t.boxValue(a, &slow)
		t.coldFrom(slow)
		// An accessor's getter returns to the landing.
		t.callLanding(jitcore.HandGetGlobal, jitcore.Ops(a, b, 0, 0), a)
		t.fwdTail(a)
	case bytecode.OpStrCall:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the global box cache cell's ref
		t.a.disp(u.GlobalCache*slotSize + payloadOff)
		ok := t.enter(jitcore.HandStrCall, jitcore.Ops(a, b, c, 0))
		t.handoff()
		t.a.patchRel32At(ok, len(t.a.buf))
		t.outSlotTo(a)
	case bytecode.OpSetGlobal, bytecode.OpSetGlobalLex:
		// An assignment (c 1); a define or a hoist hands off.
		if c != 1 {
			t.handoff()
			break
		}
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the global box cache cell's ref
		t.a.disp(u.GlobalCache*slotSize + payloadOff)
		t.call(jitcore.HandSetGlobal, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpJumpIfNotNullish:
		// undefined and null are adjacent kinds: one unsigned compare of the kind less undefined's.
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
		t.a.disp(slot(b))
		t.a.emit(0x48, 0x83, 0xE8, value.KindUndefined) // sub rax, KindUndefined
		t.a.emit(0x48, 0x83, 0xF8, value.KindNull-value.KindUndefined)
		t.jumpIf(0x87) // ja
	case bytecode.OpJump:
		t.a.emit(0xE9) // jmp rel32
		t.edge(EdgeToTarget)
	case bytecode.OpReturn:
		if b != 0 {
			// An async function's (the linker's word): the result, then the return's code offset (c
			// and d, jitcore.ParkOperands) on the running generator, as a park leaves its resume point.
			t.copyFwd(0x87, slot(a), 0, t.fin&FwdA != 0)
			t.a.emit(0x8B, 0x87) // mov eax, [rdi+record]
			t.a.disp(uint32(numRegs) * slotSize)
			t.a.emit(0x85, 0xC0, 0x74, 8)                                       // test eax, eax; jz past the store
			t.a.emit(0xC7, 0x44, 0x06, byte(mem.CellHeaderSize+value.GenPcOff)) // mov dword [rsi+rax+pc], at
			t.a.u32(jitcore.ParkResume(c, d))
			t.a.emit(0xE9) // jmp rel32
			t.edge(EdgeToReturn)
			break
		}
		if d != 0 {
			// A derived constructor's (the linker's word): an object is the result, undefined gives
			// the bound this; any other value and an unbound this hand off (derivedReturn throws).
			t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+a kind]
			t.a.disp(slot(a))
			t.a.emit(0x48, 0x83, 0xE8, value.KindObject)                    // sub rax, KindObject
			t.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject) // an object or a function, adjacent kinds
			obj := t.a.jLongCond(0x86)                                      // jbe the object's return
			t.a.emit(0x48, 0x83, 0xBF)                                      // cmp qword [rdi+a kind], KindUndefined
			t.a.disp(slot(a))
			t.a.emit(value.KindUndefined)
			slow := []int{t.a.jLongCond(0x85)}
			t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+this kind], KindMissing
			t.a.disp(slot(this))
			t.a.emit(value.KindMissing)
			slow = append(slow, t.a.jLongCond(0x84))
			t.copy16(0x87, slot(this), 0)
			t.a.emit(0xE9) // jmp rel32
			t.edge(EdgeToReturn)
			t.a.patchRel32At(obj, t.a.label())
			t.copy16(0x87, slot(a), 0)
			t.a.emit(0xE9) // jmp rel32
			t.edge(EdgeToReturn)
			t.patchAll(slow)
			t.handoff()
			break
		}
		// The result in window slot 0, which the function's return stub boxes (docs/66 §3).
		t.copyFwd(0x87, slot(a), 0, t.fin&FwdA != 0)
		t.a.emit(0xE9) // jmp rel32
		t.edge(EdgeToReturn)
	case bytecode.OpGenStart:
		// An async function's start, or a generator's first resume, runs on into its body: the
		// generator running the frame (its sentinel record's low word) is GenRunning. An entry segment
		// run to park here hands off.
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+record]
		t.a.disp(uint32(numRegs) * slotSize)
		t.a.emit(0x85, 0xC0, 0x74, 5+2)                                                                // test eax, eax; jz the handoff
		t.a.emit(0x83, 0x7C, 0x06, byte(mem.CellHeaderSize+value.GenStateOff), byte(value.GenRunning)) // cmp dword [rsi+rax+state], GenRunning
		t.a.emit(0x74, jitcore.HandoffLen)                                                             // je past the handoff
		t.handoff()
	case bytecode.OpYield, bytecode.OpYieldStar:
		// The park: the resume point (c and d, jitcore.ParkOperands), its code offset and the register
		// the resume value lands in on the running generator (a delegating park's marked
		// value.GenYieldStar), the operand in the scratch words, and a ParkExit to the driver; an await
		// of an async function's first segment the call kernel entered (the record's word1, its charge
		// frame) ends the call (jitcore.HandAsyncEnd), and a yield of a generator machine code resumed
		// ends the resume (jitcore.HandGenEnd).
		yield := uint32(a)
		if op == bytecode.OpYieldStar {
			yield |= value.GenYieldStar
		}
		t.a.emit(0x8B, 0x87) // mov eax, [rdi+record]
		t.a.disp(uint32(numRegs) * slotSize)
		t.a.emit(0x85, 0xC0, 0x74, 0) // test eax, eax; jz the handoff
		none := len(t.a.buf)
		t.a.emit(0xC7, 0x44, 0x06, byte(mem.CellHeaderSize+value.GenPcOff)) // mov dword [rsi+rax+pc], resume
		t.a.u32(jitcore.ParkResume(c, d))
		t.a.emit(0xC7, 0x44, 0x06, byte(mem.CellHeaderSize+value.GenYieldOff)) // mov dword [rsi+rax+yield], a
		t.a.u32(yield)
		// The next instruction's code offset, the low word of the exit code the linker patches in.
		t.a.emit(0x48, 0xB9) // mov rcx, the exit code
		t.t.Exits = append(t.t.Exits, len(t.a.buf))
		t.a.u64(0)
		t.a.emit(0x89, 0x4C, 0x06, byte(mem.CellHeaderSize+value.GenNativeOff)) // mov [rsi+rax+native], ecx
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87)                                        // movdqu xmm0, [rdi+b]
		t.a.disp(slot(b))
		t.a.emit(0xF3, 0x0F, 0x7F, 0x46, byte(mem.HdrScratch2)) // movdqu [rsi+HdrScratch2], xmm0
		t.a.emit(0xB8)                                          // mov eax, the park's exit code
		t.a.u32(uint32(ParkExit(c&1 != 0)))
		t.a.emit(0x4C, 0x8B, 0x97) // mov r10, [rdi+record+8]
		t.a.disp(uint32(numRegs)*slotSize + 8)
		t.a.emit(0x4D, 0x85, 0xD2) // test r10, r10
		plain := t.a.label()
		t.a.emit(0x74, 0) // jz the ret
		end := jitcore.HandGenEnd
		if c&1 != 0 {
			end = jitcore.HandAsyncEnd
		}
		t.a.handEnd(end)
		t.a.patchRel8(plain, t.a.label())
		t.a.emit(0xC3) // ret
		t.a.buf[none-1] = byte(len(t.a.buf) - none)
		t.handoff()
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse:
		// A Boolean, the usual condition, is tested inline; any other value in the cold part.
		cc := byte(0x84) // jz
		if op == bytecode.OpJumpIfTrue {
			cc = 0x85 // jnz
		}
		if t.fbool {
			t.a.emit(0x85, 0xC0) // test eax, eax: the Boolean the instruction before left in EAX
			t.jumpIf(cc)
			break
		}
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+kind], KindBool
		t.a.disp(slot(b))
		t.a.emit(value.KindBool)
		other := t.a.jLongCond(0x85) // jne: another kind
		t.a.emit(0x48, 0x83, 0xBF)   // cmp qword [rdi+payload], 0
		t.a.disp(slot(b) + payloadOff)
		t.a.emit(0)
		t.jumpIf(cc)
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		// Another kind, in the cold part: undefined, null, an object, a function and a Number need no
		// call either.
		t.coldFrom([]int{other})
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
		t.a.disp(slot(b))
		truthy, falsy, slow := t.truthKinds(b)
		t.patchAll(truthy)
		t.a.emit(0xE9) // jmp rel32
		if op == bytecode.OpJumpIfTrue {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.patchAll(falsy)
		t.a.emit(0xE9) // jmp rel32
		if op == bytecode.OpJumpIfTrue {
			t.edge(EdgeToNext)
		} else {
			t.edge(EdgeToTarget)
		}
		t.a.patchRel32At(slow, t.a.label())
		t.call(jitcore.HandTruthy, jitcore.Ops(0, b, 0, 0))
		t.a.emit(0x85, 0xC0) // test eax, eax
		t.jumpIf(cc)
	case bytecode.OpAppendSpread:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandAppendSpread, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpIterStep:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandIterStep, jitcore.Ops(a, b, c, 0))
	case bytecode.OpIterClose:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandIterClose, jitcore.Ops(a, b, c, 0))
	case bytecode.OpForOfMapGuard:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpMapIterNext:
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, c, 1))
	case bytecode.OpMapEntryKV:
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, c, 2))
	case bytecode.OpIterToArray:
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandIterToArray, jitcore.Ops(a, b, c, 0))
	case bytecode.OpYieldStarResume:
		// A sync generator's yield* step (the linker's word): an inner generator whose next is the
		// intrinsic resumed in machine code in mode next, its result back in the out slot.
		t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the for-of table cell's ref
		t.a.disp(u.ForOfTable*slotSize + payloadOff)
		t.call(jitcore.HandYieldStarResume, jitcore.Ops(a, b, c, 0))
		t.outSlotTo(a)
	default:
		if !t.py(op, a, b, c) {
			t.handoff()
		}
	}
	if len(t.later) > 0 {
		t.a.emit(0xE9) // jmp rel32: the next instruction, from the end of the code before, cold or not
		t.edge(EdgeToNext)
		t.coldTail()
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// identityKinds and plainKinds are jitcore's kind masks as u32 immediates: every kind they hold is
// below 32, which the conversions check.
const (
	identityKinds = uint32(jitcore.IdentityKinds)
	plainKinds    = uint32(jitcore.PlainKinds)
)

// strictEq compares slots b and c the way handStrictEq does where no call is needed, leaving AL 1
// exactly when they are equal: the same identity kind by payload and two Numbers as doubles (NaN
// unequal, ±0 equal). It returns the rel32 of the jump taken for two different kinds and those of the
// jumps to the kernel.
func (t *tmpl) strictEq(b, c uint16) (differ int, slow []int) {
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
	t.a.disp(slot(b))
	t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+c kind]
	t.a.disp(slot(c))
	t.a.emit(0x48, 0x39, 0xC8) // cmp rax, rcx
	differ = t.a.jLongCond(0x85)
	t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
	number := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x83, 0xF8, 31) // cmp rax, 31
	slow = append(slow, t.a.jLongCond(0x87))
	t.a.emit(0x41, 0xB8) // mov r8d, the identity kinds
	t.a.u32(identityKinds)
	t.a.emit(0x41, 0x0F, 0xA3, 0xC0) // bt r8d, eax
	slow = append(slow, t.a.jLongCond(0x83))
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0x48, 0x3B, 0x87) // cmp rax, [rdi+c payload]
	t.a.disp(slot(c) + payloadOff)
	t.a.emit(0x0F, 0x94, 0xC0) // sete al
	t.a.emit(0xE9)             // jmp rel32: past the Numbers
	done := t.a.label()
	t.a.u32(0)
	t.a.patchRel32At(number, t.a.label())
	t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0x66, 0x0F, 0x2E, 0x87) // ucomisd xmm0, [rdi+c payload]
	t.a.disp(slot(c) + payloadOff)
	t.a.emit(0x0F, 0x94, 0xC0) // sete al
	t.a.emit(0x0F, 0x9B, 0xC1) // setnp cl: unordered is unequal
	t.a.emit(0x20, 0xC8)       // and al, cl
	t.a.patchRel32At(done, t.a.label())
	return differ, slow
}

// plainKindsOrSlow follows strictEq's different-kinds jump (RAX and RCX the kinds): two kinds the kernel
// would answer unequal for (handStrictEq's plain kinds) fall through, any other pair joins slow.
func (t *tmpl) plainKindsOrSlow(slow *[]int) {
	t.a.emit(0x48, 0x83, 0xF8, 31) // cmp rax, 31
	*slow = append(*slow, t.a.jLongCond(0x87))
	t.a.emit(0x48, 0x83, 0xF9, 31) // cmp rcx, 31
	*slow = append(*slow, t.a.jLongCond(0x87))
	t.a.emit(0x41, 0xB8) // mov r8d, the plain kinds
	t.a.u32(plainKinds)
	t.a.emit(0x41, 0x0F, 0xA3, 0xC0) // bt r8d, eax
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.a.emit(0x41, 0x0F, 0xA3, 0xC8) // bt r8d, ecx
	*slow = append(*slow, t.a.jLongCond(0x83))
}

// truthKinds follows a kind in RAX (slot b's) other than Boolean to the jumps taken for a truthy and a
// falsy value where ToBoolean needs no call: undefined and null falsy, an object and a function truthy,
// a Number falsy when ±0 or NaN. Any other kind takes slow. A truthy Number falls through.
func (t *tmpl) truthKinds(b uint16) (truthy, falsy []int, slow int) {
	t.a.emit(0x48, 0x8D, 0x48, byte(0x100-value.KindUndefined))     // lea rcx, [rax-KindUndefined]
	t.a.emit(0x48, 0x83, 0xF9, value.KindNull-value.KindUndefined)  // cmp rcx, null less undefined
	falsy = append(falsy, t.a.jLongCond(0x86))                      // jbe
	t.a.emit(0x48, 0x8D, 0x48, byte(0x100-value.KindObject))        // lea rcx, [rax-KindObject]
	t.a.emit(0x48, 0x83, 0xF9, value.KindFunction-value.KindObject) // cmp rcx, function less object
	past := t.a.label()
	t.a.emit(0x77, 0) // ja past the object's test
	t.markTest(b)
	truthy = append(truthy, t.a.jLongCond(0x84)) // jz
	falsy = append(falsy, t.a.jLongCond(0x85))   // jnz: an undetectable object
	t.a.patchRel8(past, t.a.label())
	t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
	slow = t.a.jLongCond(0x85)
	t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0x66, 0x0F, 0x57, 0xC9)           // xorpd xmm1, xmm1
	t.a.emit(0x66, 0x0F, 0x2E, 0xC1)           // ucomisd xmm0, xmm1
	falsy = append(falsy, t.a.jLongCond(0x84)) // je: ±0, and NaN, whose unordered result sets ZF too
	return truthy, falsy, slow
}

// markTest sets ZF clear when slot b's object or function is undetectable (docs/81). It uses ECX.
func (t *tmpl) markTest(b uint16) {
	t.a.emit(0x8B, 0x8F) // mov ecx, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0xF6, 0x44, 0x0E, value.ObjUndetectableByteOff, value.ObjUndetectableAux) // test byte [rsi+rcx+mark], mark
}

// markedKind leaves k in EAX in place of slot b's kind, which RAX holds, when slot b holds an
// undetectable object (docs/81). It uses RCX.
func (t *tmpl) markedKind(b uint16, k byte) {
	t.a.emit(0x48, 0x8D, 0x48, byte(0x100-value.KindObject))        // lea rcx, [rax-KindObject]
	t.a.emit(0x48, 0x83, 0xF9, value.KindFunction-value.KindObject) // cmp rcx, function less object
	other := t.a.label()
	t.a.emit(0x77, 0) // ja past
	t.markTest(b)
	plain := t.a.label()
	t.a.emit(0x74, 0) // jz past
	t.a.emit(0xB8)    // mov eax, k
	t.a.u32(uint32(k))
	t.a.patchRel8(other, t.a.label())
	t.a.patchRel8(plain, t.a.label())
}

// boxValue copies the value of the box whose ref is in EAX to slot a and goes on to the next
// instruction; a binding still in its TDZ joins slow.
func (t *tmpl) boxValue(a uint16, slow *[]int) { t.boxValueOf(a, true, slow) }

// boxValueOf is boxValue, with the hole's test only when hole says the box can hold it.
func (t *tmpl) boxValueOf(a uint16, hole bool, slow *[]int) {
	if hole {
		t.a.emit(0x48, 0x83, 0xBC, 0x06) // cmp qword [rsi+rax+body], KindMissing
		t.a.dispSIB(mem.CellHeaderSize)
		t.a.emit(value.KindMissing)
		*slow = append(*slow, t.a.jLongCond(0x84))
	}
	t.a.emit(0x0F, 0x10, 0x84, 0x06) // movups xmm0, [rsi+rax+body]
	t.a.dispSIB(mem.CellHeaderSize)
	t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
	t.a.disp(slot(a))
	t.fwdOut = true
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
}

// keptUpvals leaves in eax the upvalue array OpLoadUpvals keeps in slot r and returns the jump none
// kept (0) takes.
func (t *tmpl) keptUpvals(r uint16) []int {
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+r payload]
	t.a.disp(slot(r) + payloadOff)
	t.a.emit(0x85, 0xC0) // test eax, eax
	return []int{t.a.jLongCond(0x84)}
}

// barrierFree sends a store of slot b into the cell whose ref is in eax to slow unless the collector's
// barrier needs nothing for it (mem.Barrier): a value holding no ref, or a young or remembered cell.
// It uses rcx.
func (t *tmpl) barrierFree(b uint16, slow *[]int) {
	t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+b kind]
	t.a.disp(slot(b))
	t.a.emit(0x48, 0x83, 0xF9, value.KindNull) // cmp rcx, KindNull: the kinds past it hold refs
	ref := t.a.jLongCond(0x87)
	t.a.emit(0x48, 0x83, 0xF9, value.KindString) // cmp rcx, KindString
	plain := t.a.jLongCond(0x85)
	t.a.patchRel32At(ref, t.a.label())
	t.a.emit(0xF6, 0x44, sibRAX, 1, mem.FlagOld) // test byte [rsi+rax+1], old
	young := t.a.jLongCond(0x84)
	t.a.emit(0xF6, 0x44, sibRAX, 1, mem.FlagRemembered) // test byte [rsi+rax+1], remembered
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.patchRel32At(plain, t.a.label())
	t.a.patchRel32At(young, t.a.label())
}

// storeBoxLive stores slot b into the box whose ref is in eax and goes to the next instruction,
// unless the box holds the hole (its binding in the dead zone) when hole says it can, which goes to
// slow.
func (t *tmpl) storeBoxLive(b uint16, hole bool, slow *[]int) {
	if hole {
		t.a.emit(0x48, 0x83, 0xBC, 0x06) // cmp qword [rsi+rax+body], KindMissing
		t.a.dispSIB(mem.CellHeaderSize)
		t.a.emit(value.KindMissing)
		*slow = append(*slow, t.a.jLongCond(0x84))
	}
	t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+b]
	t.a.disp(slot(b))
	t.a.emit(0x0F, 0x11, 0x84, 0x06) // movups [rsi+rax+body], xmm0
	t.a.dispSIB(mem.CellHeaderSize)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
}

// ownEntryProbe is the kernel's own probe of a property read, inline: when slot b holds a plain object
// whose direct entry at the index the site's inline cache entry holds (siteIC, else name const c's in
// cell nameIC) is name const c with a plain data value, it copies the value to slot a and goes on to
// the next instruction; anything else falls past it. The index is direct while its entry lies in the
// cell, whose size tells its capacity. With shaped, a shaped receiver is first read through way 0; what
// the index does not answer, and a way 0 that is past the receiver, goes to the other ways in the IC
// kernel (getIC).
func (t *tmpl) ownEntryProbe(a, b, c uint16, nameIC uint32, shaped bool) {
	const entries = mem.CellHeaderSize + value.ObjEntriesOff
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b kind], KindObject
	t.a.disp(slot(b))
	t.a.emit(value.KindObject)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+b payload]: the receiver
	t.a.disp(slot(b) + payloadOff)
	var past []int // the jumps the IC kernel is tried from
	if shaped {
		past = append(past, t.shapeRead(a, c, nameIC))
	}
	t.a.emit(0x83, 0xBC, 0x06) // cmp dword [rsi+rax+internal], 0
	t.a.dispSIB(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0)
	slow = append(slow, t.a.jLongCond(0x85))
	if e := t.siteIC(); e != 0 && e < 1<<31-mem.CellHeaderSize-value.ICIndexOff {
		t.a.emit(0x8B, 0x8E) // mov ecx, [rsi+the site's inline cache entry's index]: the cached index
		t.a.u32(e + mem.CellHeaderSize + value.ICIndexOff)
	} else {
		ic := uint32(mem.CellHeaderSize + value.ICIndexOff)
		if e != 0 {
			t.a.emit(0xB9) // mov ecx, the site's inline cache entry
			t.a.u32(e)
		} else {
			t.a.emit(0x8B, 0x8A) // mov ecx, [rdx+nameIC payload]: the per-name cell
			t.a.disp(nameIC*slotSize + payloadOff)
			ic += uint32(c) * value.ICEntrySize
		}
		t.a.emit(0x8B, 0x8C, 0x0E) // mov ecx, [rsi+rcx+ic]: the cached index
		t.a.dispSIB(ic)
	}
	t.a.emit(0x8D, 0x0C, 0x49) // lea ecx, [rcx+rcx*2]
	t.a.emit(0x8D, 0x0C, 0xCD) // lea ecx, [rcx*8+entries]: the entry's offset in the cell
	t.a.u32(entries)
	t.a.emit(0x3B, 0x4C, 0x06, 0x04) // cmp ecx, [rsi+rax+4]: the cell's size
	past = append(past, t.a.jLongCond(0x83))
	t.a.emit(0x48, 0x8D, 0x44, 0x08, byte(256-entries)) // lea rax, [rax+rcx-entries]: the entry, from the arena
	t.a.emit(0x8B, 0x8A)                                // mov ecx, [rdx+c payload]: the key
	t.a.disp(uint32(c)*slotSize + payloadOff)
	t.a.emit(0x39, 0x8C, 0x06) // cmp [rsi+rax+name], ecx
	t.a.dispSIB(entries + value.PropNameOff)
	past = append(past, t.a.jLongCond(0x85))
	t.a.emit(0xF6, 0x84, 0x06) // test byte [rsi+rax+flags], accessor|private|deleted
	t.a.dispSIB(entries + value.PropFlagsOff)
	t.a.emit(byte(value.PropAccessor | value.PropPrivate | value.PropDeleted))
	past = append(past, t.a.jLongCond(0x85))
	// A box or the hole, kinds one bit apart: with the bit set, either is a box.
	const bit = value.KindBox ^ value.KindMissing
	if bit&(bit-1) != 0 || value.KindMissing|bit != value.KindBox {
		panic("amd64: KindBox and KindMissing are not one bit apart")
	}
	t.a.emit(0x48, 0x8B, 0x8C, 0x06) // mov rcx, [rsi+rax+value kind]
	t.a.dispSIB(entries + value.PropValueOff)
	t.a.emit(0x48, 0x83, 0xC9, bit)           // or rcx, bit
	t.a.emit(0x48, 0x83, 0xF9, value.KindBox) // cmp rcx, KindBox
	past = append(past, t.a.jLongCond(0x84))
	t.a.emit(0x0F, 0x10, 0x84, 0x06) // movups xmm0, [rsi+rax+value]
	t.a.dispSIB(entries + value.PropValueOff)
	t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
	t.a.disp(slot(a))
	t.fwdOut = true
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(nil)
	if shaped {
		t.getIC(a, b, c, past)
	} else {
		slow = append(slow, past...)
	}
	t.patchAll(slow) // the kernel's call
}

// fpArith is the second opcode byte of ADDSD, SUBSD, MULSD and DIVSD, by the selector of + - * /.
var fpArith = [4]byte{0x58, 0x5C, 0x59, 0x5E}

// numbers loads the values of slots b and c into XMM0 and XMM1 when both hold Numbers, and returns
// the rel32 of the jump taken when either does not.
func (t *tmpl) numbers(b, c uint16) int {
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
	t.a.disp(slot(b))
	t.a.emit(0x48, 0x0B, 0x87) // or rax, [rdi+c kind]: kind Number is 0
	t.a.disp(slot(c))
	slow := t.a.jLongCond(0x85)
	t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0xF2, 0x0F, 0x10, 0x8F) // movsd xmm1, [rdi+c payload]
	t.a.disp(slot(c) + payloadOff)
	return slow
}

// fpCompare compares XMM0 (b) and XMM1 (c) for b < c, b <= c, b > c or b >= c by sel, and returns the
// Jcc's second opcode byte (JA or JAE) taken when it holds: never for NaN, which sets CF.
func (t *tmpl) fpCompare(sel int) byte {
	if sel < 2 {
		t.a.emit(0x66, 0x0F, 0x2E, 0xC8) // ucomisd xmm1, xmm0: b < c is c above b
	} else {
		t.a.emit(0x66, 0x0F, 0x2E, 0xC1) // ucomisd xmm0, xmm1
	}
	if sel%2 == 0 {
		return 0x87 // ja
	}
	return 0x83 // jae
}

// bitOps is EAX = EAX & | ^ << >> >>> ECX, by the selector: a shift takes its count (CL) mod 32.
var bitOps = [6][2]byte{{0x21, 0xC8}, {0x09, 0xC8}, {0x31, 0xC8}, {0xD3, 0xE0}, {0xD3, 0xF8}, {0xD3, 0xE8}}

// int32s leaves ToInt32 of slots b and c in EAX and ECX when both hold Numbers whose truncations
// toward zero fit an int64: the low words of CVTTSD2SI's. It returns the rel32s taken for another kind
// and for the integer indefinite (NaN, ±Infinity, past the range).
func (t *tmpl) int32s(b, c uint16) []int {
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+b kind]
	t.a.disp(slot(b))
	t.a.emit(0x48, 0x0B, 0x87) // or rax, [rdi+c kind]: kind Number is 0
	t.a.disp(slot(c))
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0xF2, 0x48, 0x0F, 0x2C, 0x87) // cvttsd2si rax, [rdi+b payload]
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0xF2, 0x48, 0x0F, 0x2C, 0x8F) // cvttsd2si rcx, [rdi+c payload]
	t.a.disp(slot(c) + payloadOff)
	t.a.emit(0x49, 0xB8) // mov r8, the integer indefinite
	t.a.u64(1 << 63)
	for _, r := range []byte{0xC0, 0xC1} {
		t.a.emit(0x4C, 0x39, r) // cmp rax or rcx, r8
		slow = append(slow, t.a.jLongCond(0x84))
	}
	return slow
}

// storeEmpty stores a value with no payload (undefined, the hole) into slot a in one 16-byte store.
func (t *tmpl) storeEmpty(a uint16, kind byte) {
	t.a.emit(0xB8, kind, 0, 0, 0)    // mov eax, kind
	t.a.emit(0x66, 0x0F, 0x6E, 0xC0) // movd xmm0, eax
	t.a.emit(0x0F, 0x11, 0x87)       // movups [rdi+a], xmm0
	t.a.disp(slot(a))
}

// storeNumber stores the Number whose bits are in XMM0 into slot a in one 16-byte store, so that a
// 16-byte load of the slot forwards from it; KindNumber is zero, which the shift leaves.
func (t *tmpl) storeNumber(a uint16) {
	t.a.emit(0x66, 0x0F, 0x73, 0xF8, 0x08) // pslldq xmm0, 8
	t.a.emit(0x0F, 0x11, 0x87)             // movups [rdi+a], xmm0
	t.a.disp(slot(a))
}

// int32Result stores EAX into slot a as a Number, an int32 (a uint32 when unsigned), and goes on to
// the next instruction; the rel32s int32s returned go past the code.
func (t *tmpl) int32Result(a uint16, unsigned bool, slow []int) {
	t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
	if unsigned {
		t.a.emit(0xF2, 0x48, 0x0F, 0x2A, 0xC0) // cvtsi2sd xmm0, rax: the op cleared its high word
	} else {
		t.a.emit(0xF2, 0x0F, 0x2A, 0xC0) // cvtsi2sd xmm0, eax
	}
	t.storeNumber(a)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(slow)
}

// numberResult stores XMM0 into slot a as a Number and goes on to the next instruction; a NaN goes
// past the code, with the jump whose rel32 is at notNumber, to the kernel, which stores it canonical.
func (t *tmpl) numberResult(a uint16, notNumber int) {
	t.a.emit(0x66, 0x0F, 0x2E, 0xC0) // ucomisd xmm0, xmm0
	nan := t.a.jLongCond(0x8A)       // jp
	t.storeNumber(a)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom([]int{notNumber, nan})
}

// ctxRef leaves in EAX the ref of the context R[r] holds, and returns the rel32 to patch to the slow
// path for when it holds none.
func (t *tmpl) ctxRef(r uint16) []int {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+r kind], KindContext
	t.a.disp(slot(r))
	t.a.emit(value.KindContext)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+r payload]
	t.a.disp(slot(r) + payloadOff)
	return slow
}

// ctxResult stores the context ref in EAX into R[a] and goes to the next instruction.
func (t *tmpl) ctxResult(a uint16) {
	t.storeKind(slot(a), value.KindContext)
	t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
	t.a.disp(slot(a) + payloadOff)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
}

// patchAll points the rel32s at sites to here.
func (t *tmpl) patchAll(sites []int) {
	for _, at := range sites {
		t.a.patchRel32At(at, t.a.label())
	}
}

// coldFrom starts the template's cold part here, the jumps at slow its way in, and points them to it
// (TemplateBuf.Cold). The code before it must end in an unconditional jump.
func (t *tmpl) coldFrom(slow []int) {
	if t.cold == 0 {
		t.cold = len(t.a.buf)
	}
	t.patchAll(slow)
}

// A coldBlock is code outOfLine leaves for the cold part, which the jumps at sites enter, and the
// Python deaths state it is written with.
type coldBlock struct {
	sites                []int
	emit                 func()
	deaths, loose, check []uint16
	done                 bool
}

// outOfLine leaves emit's code, which the rel32 jumps at sites enter and which ends in a jump or an
// exit, for the template's cold part (coldTail): V8's deferred code.
func (t *tmpl) outOfLine(sites []int, emit func()) {
	t.later = append(t.later, coldBlock{slices.Clone(sites), emit, t.deaths, slices.Clone(t.pyLoose), slices.Clone(t.pyCheck), t.done})
}

// coldTail starts the cold part here, unless it has started, past the unconditional jump the code
// before ends in, and places in it the blocks outOfLine left, those they leave included.
func (t *tmpl) coldTail() {
	if t.cold == 0 {
		t.cold = len(t.a.buf)
	}
	for i := 0; i < len(t.later); i++ {
		c := t.later[i]
		d, l, k, done := t.deaths, t.pyLoose, t.pyCheck, t.done
		t.deaths, t.pyLoose, t.pyCheck, t.done = c.deaths, c.loose, c.check, c.done
		t.patchAll(c.sites)
		c.emit()
		t.deaths, t.pyLoose, t.pyCheck, t.done = d, l, k, done
	}
	t.later = t.later[:0]
}

// finish ends a Python template: the blocks outOfLine left go to its cold part, past a jump to the
// next instruction when the cold part has not started.
func (t *tmpl) finish() {
	if len(t.later) > 0 {
		if t.cold == 0 {
			t.a.emit(0xE9) // jmp rel32: the next instruction
			t.edge(EdgeToNext)
		}
		t.coldTail()
	}
	t.t.Code = t.a.buf
}

// boolBit is the Boolean payload of "unequal" under the operator: true for !==.
func boolBit(neq bool) uint16 {
	if neq {
		return 1
	}
	return 0
}

// slot is window register r's displacement from RDI.
func slot(r uint16) uint32 { return uint32(r) * slotSize }

type tmpl struct {
	a  asm
	t  Template
	sw []caseBranch
	// indirect is a kernel entered through the table at HdrJitCore, for code placed out of a
	// rel32's reach of the kernels; kernels is the kernel jmps of the function being linked, the
	// template's code at kbase in it (TemplateBuf.KernelsAt).
	indirect bool
	// inline has the Python templates count inline in place of calling the shared kernels, for an
	// instruction in a loop, whose call and return would run every iteration (TemplateBuf.SetInline).
	inline  bool
	kernels []KernelRef
	kbase   int32
	// site is the recording site the next template is (TemplateBuf.SiteTemplate), zero for none.
	site Site
	// ic is the base of the next property template's own inline cache entry (TemplateBuf.SetIC), 0
	// for its name's in the per-name cell.
	ic uint32
	// callSite is the arena offset of the next call template's cache of its callee
	// (TemplateBuf.SetCallSite), 0 for none.
	callSite uint32
	// fin is the operands the template reads from XMM0, or from EAX with fbool, a Boolean's payload
	// (ForwardTemplate).
	fin   uint8
	fbool bool
	// ftail is whether the next instruction reads the template's result in XMM0, which its
	// slow paths and handoffs then reload (fwdTail).
	ftail bool
	// fwdOut is whether the code leaves its result in the forward registers for the next
	// instruction, fwdBool whether that result is always a Boolean, and reload, when it is not 0,
	// where its handoffs come back to: the code that loads them from the result's slot
	// (TemplateBuf.Forwards). They are not Template's: a larger Template, returned by value, slowed
	// every link.
	fwdOut, fwdBool bool
	reload          int
	// cold, when it is not 0, is where the template's cold part starts, the code only its slow paths
	// run, and coldRefs the rel32s of the jumps between it and the rest (coldFrom, TemplateBuf.Cold).
	// later is the blocks outOfLine left for the cold part.
	cold     int
	coldRefs []int
	// done is whether the exits being written are a Python call's CALL-DONE (Template.Done).
	done  bool
	later []coldBlock
	// deaths is the temporaries a Python template lets go of after its instruction (PyTemplate), and
	// pyLoose those of them it counts one fewer (pyDeathsCheck).
	deaths, pyLoose []uint16
	// owe is whether the template checks its deaths after its writes, leaving them to Go at an owed
	// exit when one may reach zero: pyCheck is the deaths it checks, each needing a count above the
	// releases of its object among them.
	owe     bool
	pyCheck []uint16
	// pySite is the cache entry of a subscript, a store to one or a membership test
	// (PySubscrTemplate), or of a keyword call (PyCallKwTemplate), 0 for none.
	pySite uint32
	// pyKw is a keyword call's count of keywords, the last arguments (PyCallKwTemplate).
	pyKw uint16
	// pyInPlace is whether the op is an in-place one (+= on a list extends it).
	pyInPlace bool
	// pyCalls is whether a subscript's template may call its container's __getitem__ (PySubscrTemplate),
	// or an attribute load's its receiver's __getattribute__ (PyAttrTemplate), a call pyPC, its
	// instruction, records; pySpecial is the slots such a call copies to its callee's parameters,
	// pySpecialName, when not 0, the interned key of a str it passes after them, and pyName the name of
	// an attribute load's attribute (0: unknown).
	pyCalls   bool
	pyPC      uint32
	pySpecial []uint16
	// pyBound is a call template's call of a bound method of a Python function: self, from the method,
	// counted one more, is the first parameter and the function the record's.
	pyBound bool
	// pyGoEntry is a Go entry's way in (PyGoEntry), whose arguments Go still holds: a *args tuple
	// made of them would not be their last holder, as CPython's is, so such a callee is left to Go.
	pyGoEntry     bool
	pySpecialName uint32
	pyName        uint32
	// pyHeld is the registers a call lets go of whose objects something else keeps (a keyword call's
	// names, which the constants hold): one count fewer each, with no check (pyCallDone).
	pyHeld []uint16
	// pyRest is the deaths a template still unbinds itself (pyClear, pyCallDeaths).
	pyRest []uint16
	// shapes has the property templates probe shapes first (TemplateBuf.SetShapes).
	shapes bool
}

// edge leaves a rel32 to what k names, which the linker sets.
func (t *tmpl) edge(k TemplateEdgeKind) {
	t.t.Edges = append(t.t.Edges, TemplateEdge{Off: len(t.a.buf), Kind: k})
	t.a.u32(0)
}

// jumpIf leaves a Jcc rel32, cc its second opcode byte, to the instruction's branch target.
func (t *tmpl) jumpIf(cc byte) {
	t.a.emit(0x0F, cc)
	t.edge(EdgeToTarget)
}

// handoffIfKind hands the instruction off when the slot at s holds kind.
func (t *tmpl) handoffIfKind(s uint32, kind uint8) {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+s], kind
	t.a.disp(s)
	t.a.emit(kind)
	t.a.emit(0x75, jitcore.HandoffLen) // jne past the handoff
	t.handoff()
}

// HandoffTemplate is a template that hands its instruction to the bytecode tier.
func HandoffTemplate() Template {
	var t tmpl
	t.handoff()
	t.t.Code = t.a.buf
	return t.t
}

// handoffUnlessKind hands the instruction off unless the slot at s holds kind.
func (t *tmpl) handoffUnlessKind(s uint32, kind uint8) {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+s], kind
	t.a.disp(s)
	t.a.emit(kind)
	t.a.emit(0x74, jitcore.HandoffLen) // je past the handoff
	t.handoff()
}

// handoff is the exit that steps the instruction on the bytecode tier.
func (t *tmpl) handoff() {
	t.a.emit(0x48, 0xB8) // mov rax, the exit code (HandoffExit)
	t.t.Exits = append(t.t.Exits, len(t.a.buf))
	if t.done {
		t.t.Done = append(t.t.Done, len(t.a.buf))
	}
	t.a.u64(0)
	t.a.emit(0xC3) // ret
}

// owed is the exit past the instruction's writes that leaves Go what it owes (Template.Owed).
func (t *tmpl) owed() {
	t.handoff()
	t.t.Owed = append(t.t.Owed, t.t.Exits[len(t.t.Exits)-1])
}

// returned is the exit of a return from a frame Go entered (Template.Returns): Go takes the result
// from the frame and lets go of its registers, as the interpreter's return does.
func (t *tmpl) returned() {
	t.handoff()
	t.t.Returns = append(t.t.Returns, t.t.Exits[len(t.t.Exits)-1])
}

// copy16 copies the 16-byte slot at [base+from] (0x87 RDI, 0x82 RDX) to the window slot at to.
func (t *tmpl) copy16(base byte, from, to uint32) {
	t.a.emit(0xF3, 0x0F, 0x6F, base) // movdqu xmm0, [base+from]
	t.a.disp(from)
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+to], xmm0
	t.a.disp(to)
}

func (t *tmpl) storeImm(disp uint32, imm uint32) {
	t.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+disp], imm32
	t.a.disp(disp)
	t.a.u32(imm)
}

func (t *tmpl) storeKind(s uint32, kind uint32) { t.storeImm(s, kind) }

// siteRecord moves the callee's record word1 to R10: the resume's offset in the code, and dst.
func (t *tmpl) siteRecord(dst uint16) {
	t.a.emit(0x49, 0xBA) // mov r10, imm64
	t.edge(EdgeSite)
	t.a.u32(uint32(dst))
}

// callVia calls by kernel k with no cache, R10 set (siteRecord): HandCall, or HandCallSpread, whose
// arguments are the elements of the array in slot base+2.
func (t *tmpl) callVia(k jitcore.HandKernel, dst, base, argc uint16) {
	t.a.emit(0x45, 0x31, 0xE4) // xor r12d, r12d: no cache
	t.call(k, jitcore.Ops(dst, base, argc, 0))
	t.outSlotTo(dst)
}

// callFn calls the function in slot base+1 with this in slot base and the argc slots after it, its
// result into slot dst.
func (t *tmpl) callFn(dst, base, argc uint16) {
	t.siteRecord(dst)
	if t.callSite == 0 {
		t.callVia(jitcore.HandCall, dst, base, argc)
		return
	}
	// A callee the cache names, a JavaScript function whose object's flags carry its flat id, is
	// entered at its site entry (codegen's SiteEntry) with R8 the this slot, R9 its table entry and R11
	// the miss path, which the call kernel takes with R12 the cache.
	fn := slot(base + 1)
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn], KindFunction
	t.a.disp(fn)
	t.a.emit(value.KindFunction)
	miss := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn+8]: its ref
	t.a.disp(fn + 8)
	t.a.emit(0x8B, 0x44, 0x06, mem.CellHeaderSize+value.ObjFlagsOff) // mov eax, [rsi+rax+flags]
	t.a.emit(0xC1, 0xE8, value.ObjFuncIDShift)                       // shr eax, the id's shift: the id plus one
	if t.callSite < 1<<31 {
		t.a.emit(0x3B, 0x86) // cmp eax, [rsi+the cache]
		t.a.u32(t.callSite)
	} else {
		t.a.emit(0xB9) // mov ecx, the cache
		t.a.u32(t.callSite)
		t.a.emit(0x3B, 0x04, 0x0E) // cmp eax, [rsi+rcx]
	}
	miss = append(miss, t.a.jLongCond(0x85))
	t.a.emit(0xC1, 0xE0, mem.FnTabEntryShift)                        // shl eax, FnTabEntryShift
	t.a.emit(0x03, 0x46, mem.HdrFnTable)                             // add eax, [rsi+HdrFnTable]
	t.a.emit(0x4C, 0x8D, 0x4C, 0x06, byte(0x100-mem.FnTabEntrySize)) // lea r9, [rsi+rax-FnTabEntrySize]
	t.a.emit(0x41, 0xB8)                                             // mov r8d, the this slot
	t.a.u32(slot(base))
	t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+miss]
	miss = append(miss, t.a.label())
	t.a.u32(0)
	t.a.emit(0x41, 0xFF, 0x61, mem.FnTabSiteOff) // jmp [r9+FnTabSiteOff]
	// The callee's return comes back here, and so does the miss path's, in the cold part.
	resume := t.a.label()
	t.t.Resume = resume
	t.outSlotTo(dst)
	site := t.callSite
	t.outOfLine(miss, func() {
		t.a.emit(0x41, 0xBC) // mov r12d, the cache
		t.a.u32(site)
		ok := t.enter(jitcore.HandCall, jitcore.Ops(dst, base, argc, 0))
		t.handoff()
		t.a.patchRel32At(ok, len(t.a.buf))
		t.jmpTo(resume)
	})
}

// outSlotTo copies the out slot (mem.OutSlot(0)), where a call's result comes back, to slot dst.
func (t *tmpl) outSlotTo(dst uint16) {
	t.outSlotLoad()
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+dst], xmm0
	t.a.disp(slot(dst))
}

// landingOutSlotTo is outSlotTo in its 18 bytes whatever dst, for a getter's landing, which the kernel
// finds by its size (jitcore.GetterLanding).
func (t *tmpl) landingOutSlotTo(dst uint16) {
	t.outSlotLoad()
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+dst], xmm0
	t.a.u32(slot(dst))
}

// outSlotLoad loads the out slot into XMM0, through RCX.
func (t *tmpl) outSlotLoad() {
	t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP))                  // mov rcx, [rsi+HdrStackSP]
	t.a.emit(0xF3, 0x0F, 0x6F, 0x44, 0x0E, byte(mem.FrameHeaderSize)) // movdqu xmm0, [rsi+rcx+frameHeaderSize]
}

// construct constructs the function in slot base+1 with the argc slots after it, its result into slot
// dst: the object the constructor returned, else the instance in slot base (a JavaScript constructor's
// this, which its kernel put there; a builtin's kernel returns its object). A promise executor returns
// to the landing before the handoff (jitcore.ConstructLanding), which takes the instance whatever
// the executor returned.
func (t *tmpl) construct(dst, base, argc uint16) {
	ok := t.enter(jitcore.HandConstruct, jitcore.Ops(dst, base, argc, 0))
	// The landing, which the kernel finds by its size: the copy in its 16 bytes whatever the slots.
	t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+base]
	t.a.u32(slot(base))
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87) // movdqu [rdi+dst], xmm0
	t.a.u32(slot(dst))
	t.a.emit(0xEB, 0) // jmp past the construct
	landed := len(t.a.buf)
	t.handoff()
	t.t.Resume = len(t.a.buf)
	t.a.patchRel32At(ok, len(t.a.buf))
	t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP))                // mov rcx, [rsi+HdrStackSP]
	t.a.emit(0x48, 0x8B, 0x44, 0x0E, byte(mem.FrameHeaderSize))     // mov rax, [rsi+rcx+frameHeaderSize]
	t.a.emit(0x48, 0x83, 0xE8, value.KindObject)                    // sub rax, KindObject
	t.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject) // an object or a function, adjacent kinds
	t.a.emit(0x77, 0)                                               // ja the instance
	instance := len(t.a.buf)
	t.a.emit(0xF3, 0x0F, 0x6F, 0x44, 0x0E, byte(mem.FrameHeaderSize)) // movdqu xmm0, [rsi+rcx+frameHeaderSize]
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87)                                  // movdqu [rdi+dst], xmm0
	t.a.disp(slot(dst))
	t.a.emit(0xEB, 0) // jmp past it
	end := len(t.a.buf)
	t.a.buf[instance-1] = byte(end - instance)
	t.copy16(0x87, slot(base), slot(dst))
	t.a.buf[end-1] = byte(len(t.a.buf) - end)
	t.a.buf[landed-1] = byte(len(t.a.buf) - landed)
}

// superBind is super()'s resume: an object the super-constructor returned is the instance, else the
// one in slot a; this is bound to it, and slot a holds it.
func (t *tmpl) superBind(a, this uint16) {
	t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP))                // mov rcx, [rsi+HdrStackSP]
	t.a.emit(0x48, 0x8B, 0x44, 0x0E, byte(mem.FrameHeaderSize))     // mov rax, [rsi+rcx+frameHeaderSize]
	t.a.emit(0x48, 0x83, 0xE8, value.KindObject)                    // sub rax, KindObject
	t.a.emit(0x48, 0x83, 0xF8, value.KindFunction-value.KindObject) // an object or a function, adjacent kinds
	t.a.emit(0x77, 0)                                               // ja past the copy
	keep := len(t.a.buf)
	t.a.emit(0xF3, 0x0F, 0x6F, 0x44, 0x0E, byte(mem.FrameHeaderSize)) // movdqu xmm0, [rsi+rcx+frameHeaderSize]
	t.a.emit(0xF3, 0x0F, 0x7F, 0x87)                                  // movdqu [rdi+a], xmm0
	t.a.disp(slot(a))
	t.a.buf[keep-1] = byte(len(t.a.buf) - keep)
	t.copy16(0x87, slot(a), slot(this))
}

// call calls hand-written kernel k with ops (jitcore.HandKernel): R11 holds where it returns when it
// has finished the instruction, and the jitcore.HandoffLen bytes before that are the handoff it
// returns to otherwise.
func (t *tmpl) call(k jitcore.HandKernel, ops uint64) {
	ok := t.enter(k, ops)
	t.handoff()
	if k == jitcore.HandCall || k == jitcore.HandCallSpread || k == jitcore.HandConstruct || k == jitcore.HandSuperCall ||
		k == jitcore.HandSuperCallSpread {
		t.t.Resume = len(t.a.buf) // where the callee's return stub comes back to
	}
	t.a.patchRel32At(ok, len(t.a.buf))
}

// callLanding is call for a property read, whose kernel may call a getter: the getter returns to a
// landing before the handoff (jitcore.GetterLanding from where the kernel returns), which takes its
// result from the out slot into slot dst.
func (t *tmpl) callLanding(k jitcore.HandKernel, ops uint64, dst uint16) {
	ok := t.enter(k, ops)
	t.landingOutSlotTo(dst)
	t.a.emit(0xEB, jitcore.HandoffLen) // jmp past the handoff
	t.handoff()
	t.a.patchRel32At(ok, len(t.a.buf))
}

// getPropCall is callLanding and fwdTail for GETPROP, with jitcore.KeyX0: its kernel's data reads
// return to a store of X0 that skips the reload.
func (t *tmpl) getPropCall(a, b, c, d uint16) {
	t.callLanding(jitcore.GetPropKernel(d), jitcore.PropOps(a, b, c, d|jitcore.KeyX0), a)
	slow := len(t.a.buf)
	t.a.emit(0xEB, 0)          // jmp past the store
	t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
	t.a.disp(slot(a))
	if !t.ftail {
		t.a.buf[slow+1] = byte(len(t.a.buf) - slow - jitcore.X0Return)
		return
	}
	done := len(t.a.buf)
	t.a.emit(0xEB, 0) // jmp past the reload
	t.a.buf[slow+1] = byte(len(t.a.buf) - slow - jitcore.X0Return)
	t.fwdTail(a)
	t.a.buf[done+1] = byte(len(t.a.buf) - done - 2)
}

// enter jumps to kernel k with ops, R11 the return the caller patches at the offset enter returns:
// a jmp rel32 its placement sets, or through the kernel table when t is indirect.
func (t *tmpl) enter(k jitcore.HandKernel, ops uint64) int {
	ok := t.lea11()
	if ops <= math.MaxUint32 {
		t.a.emit(0xB9) // mov ecx, ops
		t.a.u32(uint32(ops))
	} else {
		t.a.emit(0x48, 0xB9) // mov rcx, ops
		t.a.u64(ops)
	}
	t.jmpKernel(k)
	return ok
}

// jumpKernel is enter with no ops.
func (t *tmpl) jumpKernel(k jitcore.HandKernel) int {
	ok := t.lea11()
	t.jmpKernel(k)
	return ok
}

func (t *tmpl) lea11() int {
	t.a.emit(0x4C, 0x8D, 0x1D) // lea r11, [rip+ok]
	ok := len(t.a.buf)
	t.a.u32(0)
	return ok
}

func (t *tmpl) jmpKernel(k jitcore.HandKernel) {
	if !t.indirect {
		t.a.emit(0xE9) // jmp the kernel
		t.kernels = append(t.kernels, KernelRef{At: t.kbase + int32(len(t.a.buf)), K: k})
		t.a.u32(0)
		return
	}
	t.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+HdrJitCore]
	t.a.disp(uint32(mem.HdrJitCore))
	t.a.emit(0xFF, 0xA0) // jmp [rax+8*index]
	t.a.disp(uint32(8 * jitcore.HandIndex(k)))
}

// A Birth is a function birth a template makes: the child function's flat id, whether its
// own-property tail is lazy (an ordinary function's), and, for a closure, its captures and the slot
// of the running function, whose upvalues a transitive capture reads. Its length and name are lazy.
type Birth struct {
	Flat uint32
	Lazy bool
	// Async is an async function's birth, whose prototype is AsyncFunction.prototype.
	Async    bool
	Captures []bytecode.UpvalSource
	FnObj    uint16
	// Context is 1 + the register of the context a closure that UsesContext keeps (docs/72), 0 for none.
	Context uint16
}

const (
	birthObjTotal  = (mem.CellHeaderSize + value.LazyFuncObjBodySize + 7) &^ 7
	birthCellTotal = (mem.CellHeaderSize + value.FuncBodySize + 7) &^ 7
	birthBoxTotal  = (mem.CellHeaderSize + value.BoxBodySize + 7) &^ 7
)

// EmitConcat is CONCATTEMPLATE's template for the template literal whose constant segments are the
// pool entries segs, around the substitutions in the slots from base, into slot dst: the template
// kernel (jitcore.HandConcatTemplate), the indices packed 16 bits each in R12 and R13. False past
// seven substitutions.
func EmitConcat(dst, base uint16, segs []uint16) (Template, bool) {
	var t tmpl
	return t.concat(dst, base, segs)
}

// concat is EmitConcat into t, which is empty.
func (t *tmpl) concat(dst, base uint16, segs []uint16) (Template, bool) {
	if len(segs) < 2 || len(segs) > 8 {
		return Template{}, false
	}
	var packed [2]uint64
	for i, s := range segs {
		packed[i/4] |= uint64(s) << (16 * (i % 4))
	}
	t.a.emit(0x49, 0xBC) // mov r12, packed[0]
	t.a.u64(packed[0])
	t.a.emit(0x49, 0xBD) // mov r13, packed[1]
	t.a.u64(packed[1])
	t.call(jitcore.HandConcatTemplate, jitcore.Ops(dst, 0, base, uint8(len(segs)-1)))
	t.t.Code = t.a.buf
	return t.t, true
}

// EmitBirth is MAKEFUNC's or MAKECLOSURE's template for function birth b into slot a in a unit u:
// the birth kernel (jitcore.HandMakeFunc) writes the function and its FuncCell, and the site the
// closure's upvalue array, its boxes by value and its upvalues ref. False when the birth is past what
// it encodes.
func EmitBirth(a uint16, b Birth, u jitcore.Unit) (Template, bool) {
	var t tmpl
	return t.birth(a, b, u)
}

// birth is EmitBirth into t, which is empty.
func (t *tmpl) birth(a uint16, b Birth, u jitcore.Unit) (Template, bool) {
	var upTotal uint32
	if len(b.Captures) > 0 {
		upTotal = (mem.CellHeaderSize + 4*uint32(len(b.Captures)) + 7) &^ 7
	}
	total := birthObjTotal + birthCellTotal + upTotal
	for _, c := range b.Captures {
		if c.ByValue {
			total += birthBoxTotal
		}
	}
	if total > 0xFFFF {
		return Template{}, false
	}
	if b.Context != 0 {
		t.handoffUnlessKind(slot(b.Context-1), value.KindContext)
	}
	word := total
	if b.Lazy {
		word |= 1 << 31
	}
	t.a.emit(0x41, 0xB9) // mov r9d, total | lazy<<31
	t.a.u32(word)
	sel := uint8(0)
	if b.Async {
		sel = 1
	}
	t.call(jitcore.HandMakeFunc, jitcore.Ops(a, uint16(b.Flat), uint16(b.Flat>>16), sel))
	if b.Context != 0 {
		// RAX: the birth. The FuncCell keeps the context.
		t.a.emit(0x8B, 0x8F) // mov ecx, [rdi+ctx payload]
		t.a.disp(slot(b.Context-1) + payloadOff)
		t.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+the FuncCell's upvalues], ecx
		t.a.dispSIB(birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff)
	}
	if len(b.Captures) == 0 {
		t.t.Code = t.a.buf
		return t.t, true
	}
	// RAX: the birth. The upvalue array after the FuncCell, and the FuncCell's ref to it.
	up := uint32(birthObjTotal + birthCellTotal)
	t.a.emit(0x48, 0xB9) // mov rcx, the array's header: its box count in Aux
	t.a.u64(uint64(value.TagUpvals) | uint64(len(b.Captures))<<16 | uint64(upTotal)<<32)
	t.a.emit(0x48, 0x89, 0x8C, 0x06) // mov [rsi+rax+up], rcx
	t.a.dispSIB(up)
	t.a.emit(0x8D, 0x88) // lea ecx, [rax+up]
	t.a.disp(up)
	t.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+the FuncCell's upvalues], ecx
	t.a.dispSIB(birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff)
	box := up + upTotal
	parent := false
	for i, c := range b.Captures {
		switch {
		case c.ByValue:
			// A box of its own holding the register's value.
			t.a.emit(0x48, 0xB9) // mov rcx, the box's header
			t.a.u64(uint64(value.TagValueBox) | uint64(birthBoxTotal)<<32)
			t.a.emit(0x48, 0x89, 0x8C, 0x06) // mov [rsi+rax+box], rcx
			t.a.dispSIB(box)
			t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+index]
			t.a.disp(slot(c.Index))
			t.a.emit(0xF3, 0x0F, 0x7F, 0x84, 0x06) // movdqu [rsi+rax+box+8], xmm0
			t.a.dispSIB(box + mem.CellHeaderSize)
			t.a.emit(0x8D, 0x88) // lea ecx, [rax+box]
			t.a.disp(box)
			box += birthBoxTotal
		case c.FromParentLocal:
			t.a.emit(0x8B, 0x8F) // mov ecx, [rdi+index+8]: the box in the register
			t.a.disp(slot(c.Index) + payloadOff)
		default:
			if !parent {
				// The running function's upvalue array: its object, its FuncCell, the array.
				t.a.emit(0x44, 0x8B, 0x87) // mov r8d, [rdi+fnObj+8]
				t.a.disp(slot(b.FnObj) + payloadOff)
				t.a.emit(0x46, 0x8B, 0x44, 0x06, byte(mem.CellHeaderSize+value.ObjInternalOff)) // mov r8d, [rsi+r8+internal]
				t.a.emit(0x46, 0x8B, 0x44, 0x06, byte(mem.CellHeaderSize+value.FuncUpvalsOff))  // mov r8d, [rsi+r8+upvals]
				parent = true
			}
			t.a.emit(0x42, 0x8B, 0x8C, 0x06) // mov ecx, [rsi+r8+8+4*index]
			t.a.dispSIB(mem.CellHeaderSize + 4*uint32(c.Index))
		}
		if i%2 == 0 && i == len(b.Captures)-1 {
			// The last of an odd count: as a word, which zeroes the padding slot the collector reads.
			t.a.emit(0x48, 0x89, 0x8C, 0x06) // mov [rsi+rax+up+8+4i], rcx
		} else {
			t.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+up+8+4i], ecx
		}
		t.a.u32(up + mem.CellHeaderSize + 4*uint32(i))
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// EmitSwitch is the template of a chain of case tests: each small integer of values loaded into slot
// temp in turn and compared with slot disc by ===, the chain jumping where the first equal one's test
// jumps. A Number disc is turned to an int32 once, then compared with each value as an immediate, or
// looked up in a jump table when the values are dense; any other kind equals none of them. temp is
// left what the chain leaves it: the equal value, or the last one when none is equal. The edges are
// the one taken when none is equal, then one per value in order.
func EmitSwitch(disc, temp uint16, values []int16) (Template, bool) {
	var t tmpl
	return t.switchChain(disc, temp, values)
}

// A caseBranch is a Jcc's rel32 or a jump table's entry of a switch template at offset at, to case i's
// edge, or to the code for none equal when i is -1. An entry is relative to the table at base.
type caseBranch struct {
	at, i, base int
	entry       bool
}

func (t *tmpl) caseBranch(at, i int) { t.sw = append(t.sw, caseBranch{at: at, i: i}) }

// patchCases points the branches to case i (-1 none equal) to here.
func (t *tmpl) patchCases(i int) {
	for _, b := range t.sw {
		switch {
		case b.i != i:
		case b.entry:
			PatchImm32(t.a.buf, b.at, uint32(int32(t.a.label()-b.base)))
		default:
			t.a.patchRel32At(b.at, t.a.label())
		}
	}
}

// switchChain is EmitSwitch into t, which is empty.
func (t *tmpl) switchChain(disc, temp uint16, values []int16) (Template, bool) {
	t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+disc kind]
	t.a.disp(slot(disc))
	t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
	t.caseBranch(t.a.jLongCond(0x85), -1)
	t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+disc payload]
	t.a.disp(slot(disc) + payloadOff)
	t.a.emit(0xF2, 0x0F, 0x2C, 0xC0)      // cvttsd2si eax, xmm0
	t.a.emit(0x0F, 0x57, 0xC9)            // xorps xmm1, xmm1
	t.a.emit(0xF2, 0x0F, 0x2A, 0xC8)      // cvtsi2sd xmm1, eax
	t.a.emit(0x66, 0x0F, 0x2E, 0xC1)      // ucomisd xmm0, xmm1
	t.caseBranch(t.a.jLongCond(0x85), -1) // jne: not an int32
	t.caseBranch(t.a.jLongCond(0x8A), -1) // jp: NaN
	// From here EAX is disc's value, and the equal case's value when there is one.
	t.storeKind(slot(temp), value.KindNumber)
	t.a.emit(0xF2, 0x0F, 0x11, 0x8F) // movsd [rdi+temp payload], xmm1
	t.a.disp(slot(temp) + payloadOff)
	if lo, hi, ok := switchSpan(values); ok {
		t.a.emit(0x8D, 0x88) // lea ecx, [rax-lo]
		t.a.disp(uint32(-lo))
		t.a.emit(0x81, 0xF9) // cmp ecx, hi-lo
		t.a.u32(uint32(hi - lo))
		t.caseBranch(t.a.jLongCond(0x87), -1) // ja: past the table
		t.a.emit(0x4C, 0x8D, 0x05)            // lea r8, [rip+table]
		rel := t.a.label()
		t.a.u32(0)
		t.a.emit(0x49, 0x63, 0x0C, 0x88) // movsxd rcx, [r8+rcx*4]
		t.a.emit(0x4C, 0x01, 0xC1)       // add rcx, r8
		t.a.emit(0xFF, 0xE1)             // jmp rcx
		base := t.a.label()
		t.a.patchRel32At(rel, base)
		for v := lo; v <= hi; v++ {
			t.sw = append(t.sw, caseBranch{at: t.a.label(), i: firstValue(values, v), base: base, entry: true})
			t.a.u32(0)
		}
	} else {
		for i, v := range values {
			t.a.emit(0x3D) // cmp eax, v
			t.a.u32(uint32(int32(v)))
			t.caseBranch(t.a.jLongCond(0x84), i)
		}
	}
	t.patchCases(-1)
	t.storeKind(slot(temp), value.KindNumber)
	t.a.emit(0x48, 0xB8) // mov rax, the last value's bits
	t.a.u64(math.Float64bits(float64(values[len(values)-1])))
	t.a.emit(0x48, 0x89, 0x87) // mov [rdi+temp payload], rax
	t.a.disp(slot(temp) + payloadOff)
	t.a.emit(0xE9)
	t.edge(EdgeToNext)
	for i := range values {
		t.patchCases(i)
		t.a.emit(0xE9)
		t.edge(EdgeToTarget)
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// switchSpan is the range of values when a jump table over it pays: four values or more, filling a
// third of it, its span an immediate.
func switchSpan(values []int16) (lo, hi int32, ok bool) {
	lo, hi = math.MaxInt32, math.MinInt32
	for _, v := range values {
		lo, hi = min(lo, int32(v)), max(hi, int32(v))
	}
	return lo, hi, len(values) >= 4 && hi-lo <= 0xFFF && hi-lo < 3*int32(len(values))
}

// firstValue is the index of v's first occurrence in values, -1 when there is none.
func firstValue(values []int16, v int32) int {
	for i, x := range values {
		if int32(x) == v {
			return i
		}
	}
	return -1
}

// A TemplateBuf emits templates into buffers it keeps: what it returns is valid until its next call,
// so a linker emitting one instruction at a time allocates nothing once they have grown.
type TemplateBuf struct{ t tmpl }

func (b *TemplateBuf) reset() *tmpl {
	b.t.a.buf = b.t.a.buf[:0]
	b.t.a.rel = b.t.a.rel[:0]
	b.t.t = Template{Edges: b.t.t.Edges[:0], Exits: b.t.t.Exits[:0], Owed: b.t.t.Owed[:0], Returns: b.t.t.Returns[:0],
		HostCalls: b.t.t.HostCalls[:0], Done: b.t.t.Done[:0]}
	b.t.owe = false
	b.t.pySite = 0
	b.t.pyKw = 0
	b.t.pyCalls = false
	b.t.pyPC = 0
	b.t.pySpecial = b.t.pySpecial[:0]
	b.t.pySpecialName, b.t.pyName = 0, 0
	b.t.sw = b.t.sw[:0]
	b.t.fin, b.t.fbool, b.t.ftail = 0, false, false
	b.t.fwdOut, b.t.fwdBool, b.t.reload = false, false, 0
	b.t.cold, b.t.coldRefs, b.t.later, b.t.done = 0, b.t.coldRefs[:0], b.t.later[:0], false
	return &b.t
}

// Cold is where the last template's cold part starts, 0 when it has none, and the rel32s of the jumps
// to it: the linker may place the part, the code from there to the template's end, apart from the
// rest, out of the way of the code the instructions run (docs/84). The code before the part ends in
// an unconditional jump, so nothing falls into it; the part's end goes on to the next instruction.
func (b *TemplateBuf) Cold() (int, []int) {
	t := &b.t
	if t.cold == 0 {
		return 0, nil
	}
	t.coldRefs = t.coldRefs[:0]
	for _, at := range t.a.rel {
		target := at + 4 + int(int32(binary.LittleEndian.Uint32(t.a.buf[at:])))
		if (at < t.cold) != (target < t.cold) && !slices.Contains(t.coldRefs, at) {
			t.coldRefs = append(t.coldRefs, at)
		}
	}
	return t.cold, t.coldRefs
}

// SetIndirect has b's templates enter kernels through the kernel table (on) or by a jmp their
// placement sets (off, the default).
func (b *TemplateBuf) SetIndirect(on bool) { b.t.indirect = on }

// SetInline has b's Python templates count inline (on) or in the shared kernels (off, the default).
func (b *TemplateBuf) SetInline(on bool) { b.t.inline = on }

// shared reports whether t calls the shared Python kernels: entered directly and not inline.
func (t *tmpl) shared() bool { return !t.indirect && !t.inline }

// SetShapes has b's property templates probe the receiver's shape against their inline cache's shape
// ways first (on), or not at all (off, the default: the templates of a VM without shapes).
func (b *TemplateBuf) SetShapes(on bool) { b.t.shapes = on }

// SetIC gives b's property templates (GETPROP, SETPROP) the inline cache entry whose base is entry, its
// fields past a cell header from there; 0, the default, is the name's entry in the per-name cell.
func (b *TemplateBuf) SetIC(entry uint32) { b.t.ic = entry }

// SetCallSite gives b's next CALL template the cache of its callee at arena offset site, a u32 that
// holds the flat id plus one of the JavaScript function it last entered directly (the call kernel's
// R12), all ones for none; 0, the default, is no cache.
func (b *TemplateBuf) SetCallSite(site uint32) { b.t.callSite = site }

// KernelsAt records the kernel jumps of b's next templates at code offset base of the function being
// linked, and returns how many it holds.
func (b *TemplateBuf) KernelsAt(base int) int {
	b.t.kbase = int32(base)
	return len(b.t.kernels)
}

// Kernels is the kernel jumps b holds (KernelsAt).
func (b *TemplateBuf) Kernels() []KernelRef { return b.t.kernels }

// DropKernels forgets the kernel jumps b holds past the first n.
func (b *TemplateBuf) DropKernels(n int) { b.t.kernels = b.t.kernels[:n] }

// Template is EmitTemplate's template, in b's buffers.
func (b *TemplateBuf) Template(op bytecode.Op, x, y, z, w, numRegs uint16, u jitcore.Unit) (Template, bool) {
	return b.reset().emit(op, x, y, z, w, numRegs, u)
}

// Concat is EmitConcat's template, in b's buffers.
func (b *TemplateBuf) Concat(dst, base uint16, segs []uint16) (Template, bool) {
	return b.reset().concat(dst, base, segs)
}

// Birth is EmitBirth's template, in b's buffers.
func (b *TemplateBuf) Birth(a uint16, br Birth, u jitcore.Unit) (Template, bool) {
	return b.reset().birth(a, br, u)
}

// Switch is EmitSwitch's template, in b's buffers.
func (b *TemplateBuf) Switch(disc, temp uint16, values []int16) (Template, bool) {
	return b.reset().switchChain(disc, temp, values)
}

// Stubs is BaselineStubs' code, in b's buffers.
func (b *TemplateBuf) Stubs(metaBase uint16, end jitcore.HandKernel) (code []byte, retStub, intrStub int) {
	return b.reset().a.stubs(metaBase, end)
}

// jmpTo jumps to label, code the template has placed.
func (t *tmpl) jmpTo(label int) {
	t.a.emit(0xE9) // jmp rel32
	at := t.a.label()
	t.a.u32(0)
	t.a.patchRel32At(at, label)
}

// patchTo points the rel32s at sites to label.
func (t *tmpl) patchTo(sites []int, label int) {
	for _, at := range sites {
		t.a.patchRel32At(at, label)
	}
}
