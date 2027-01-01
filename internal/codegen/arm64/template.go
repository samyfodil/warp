//go:build arm64

package arm64

import (
	"math"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A Template is one bytecode instruction's machine code, written by hand (docs/71): nothing lies
// between the instruction and its code. The frame is the baseline frame (docs/67 §2): window slot r
// at [x0+16r], its kind then its payload; X2 the resolved constant pool, laid out the same; X1 the
// arena. The fast path runs inline; anything else exits to the bytecode tier, which steps the
// instruction in the frame (visa.SvcBaselineOp), and the code resumes where the step leaves the pc.
type Template struct {
	Code  []byte
	Edges []TemplateEdge // B words to another instruction's code
	Exits []int          // each handoff's movz/movk chain of the exit code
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

// A TemplateEdge is the B at Off, to what Kind names.
type TemplateEdge struct {
	Off  int
	Kind TemplateEdgeKind
}

// tmplMaxSlot bounds a slot a template addresses inline: an unsigned 12-bit offset, scaled by 8 for
// a word. A kernel's operands have no bound.
const tmplMaxSlot = 8 * 0xFFF / 16

// TemplateEdgeKind is where a template edge goes.
type TemplateEdgeKind uint8

const (
	EdgeToNext   TemplateEdgeKind = iota // the next instruction
	EdgeToTarget                         // the instruction's branch target
	EdgeToReturn                         // the function's return stub
	// EdgeSite is not a B but a call's record word1 into X14 (jitcore.HandCall's): its movz and
	// first movk take the offset in the function's code of the call's resume (Template.Resume),
	// which the linker writes (PatchSite).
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
	case bytecode.OpNop: // no code: the next instruction's follows
	case bytecode.OpMov:
		t.copyFwd(regWindow, t.slot(b), t.slot(a), t.fin&FwdB != 0)
	case bytecode.OpLoadConst:
		if uint32(b)*16 <= fwdReach {
			t.copyFwd(regConsts, uint32(b)*16, t.slot(a), false)
			break
		}
		t.loadConst(uint32(b)*16, t.slot(a))
	case bytecode.OpLoadWideConst:
		t.loadConst((u.WideConsts+(uint32(b)|uint32(c)<<16))*16, t.slot(a))
	case bytecode.OpLoadUndef:
		t.storeKind(t.slot(a), value.KindUndefined)
		t.strX(31, t.slot(a)+payloadOff)
	case bytecode.OpLoadSmallInt:
		t.strX(31, t.slot(a)) // kind Number is 0: str xzr
		t.a.movImm64(9, math.Float64bits(float64(int16(b))))
		t.strX(9, t.slot(a)+payloadOff)
	case bytecode.OpLoadTDZ, bytecode.OpLoadHole: // the TDZ sentinel is the hole
		t.storeKind(t.slot(a), value.KindMissing)
		t.strX(31, t.slot(a)+payloadOff)
	case bytecode.OpLoadThis:
		t.handoffIfKind(t.slot(this), value.KindMissing) // a derived constructor's before super()
		t.copy16(regWindow, t.slot(this), t.slot(a))
	case bytecode.OpLoadFuncObj:
		t.copyFwd(regWindow, t.slot(fnObj), t.slot(a), false)
	case bytecode.OpLoadNewTarget:
		// The frame's new.target metadata slot, which follows the function object's.
		if fnObj == math.MaxUint16 {
			t.handoff()
			break
		}
		t.copy16(regWindow, t.slot(fnObj+1), t.slot(a))
	case bytecode.OpCheckTDZ:
		t.handoffIfKind(t.slot(a), value.KindMissing)
	case bytecode.OpTypeof:
		// typeof is a function of the kind alone (value.TypeofNameForKind): R[a] is the interned name
		// at R[b]'s kind in the typeof table (TagTypeofTable), whose TypeofSlots cover every kind.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.markedKind(b, value.KindUndefined)
		t.a.emit32(0x92400C00 | 9<<5 | 9) // and x9, x9, #(TypeofSlots-1)
		t.ldrConstRef(10, u.TypeofTable)
		t.a.addX(10, 10, regArena)
		t.a.emit32(0x91000000 | mem.CellHeaderSize<<10 | 10<<5 | 10) // add x10, x10, #CellHeaderSize
		t.a.emit32(0xB8607800 | 9<<16 | 10<<5 | 10)                  // ldr w10, [x10, x9, lsl #2]
		t.storeKind(t.slot(a), value.KindString)
		t.strX(10, t.slot(a)+payloadOff)
	case bytecode.OpNullishTest:
		// R[a] = whether R[b]'s kind is one of mask c's.
		kind := uint32(regFwdKind)
		if t.fin&FwdB == 0 {
			t.ldrAbs(9, regWindow, t.slot(b))
			kind = 9
		}
		if value.UndetectableMatters(uint64(c)) {
			if kind != 9 {
				t.a.emit32(0xAA0003E0 | kind<<16 | 9) // mov x9, kind
				kind = 9
			}
			t.markedKind(b, value.KindBitUndetectable)
		}
		t.a.movz(regFwdPayload, c, 0)
		t.a.emit32(0x9AC02400 | kind<<16 | regFwdPayload<<5 | regFwdPayload) // lsr x6, x6, kind
		t.a.emit32(0x92400000 | regFwdPayload<<5 | regFwdPayload)            // and x6, x6, #1
		t.boolResult(a)
	case bytecode.OpIntrinsicIs:
		// R[a] = whether R[b] is the function slot c of the intrinsic ref table names (none for a zero slot).
		t.ldrConstRef(10, u.PushTable)
		t.a.addX(10, 10, regArena)
		t.a.ldrW(10, 10, mem.CellHeaderSize+4*uint32(c))
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.movz(regFwdPayload, 0, 0)
		t.a.cmpXImm(9, value.KindFunction)
		other := t.a.bCond(condNE)
		none := len(t.a.buf)
		t.a.emit32(0x3400000A) // cbz w10, past the compare
		t.ldrAbs(9, regWindow, t.slot(b)+payloadOff)
		t.a.emit32(0x6B0A013F)                 // cmp w9, w10
		t.a.emit32(0x9A9F17E0 | regFwdPayload) // cset x6, eq
		t.a.patchBCond(other, len(t.a.buf))
		t.a.patchCbz(none, len(t.a.buf))
		t.boolResult(a)
	case bytecode.OpCheckCoercible:
		// undefined and null are adjacent kinds: one unsigned compare of the kind less undefined's.
		t.ldrAbs(9, regWindow, t.slot(a))
		t.a.emit32(0xD1000000 | value.KindUndefined<<10 | 9<<5 | 9) // sub x9, x9, #KindUndefined
		t.a.cmpXImm(9, value.KindNull-value.KindUndefined)
		past := t.a.bCond(condHI)
		t.handoff()
		t.a.patchBCond(past, len(t.a.buf))
	case bytecode.OpToString:
		// A String is its own ToString; a Number, undefined, null or a Boolean goes through the kernel,
		// which answers in out slot 0.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.cmpXImm(9, value.KindString)
		other := t.a.bCond(condNE)
		t.copy16(regWindow, t.slot(b), t.slot(a))
		done := t.a.bUncond()
		t.a.patchBCond(other, len(t.a.buf))
		ok := t.enter(jitcore.HandToString, jitcore.Ops(a, b, 0, 0))
		t.handoff()
		t.a.patchBUncond(ok, len(t.a.buf))
		t.outSlotTo(a)
		t.a.patchBUncond(done, len(t.a.buf))
	case bytecode.OpToPropertyKey:
		// Only an object or a function, adjacent kinds, runs code to become a key.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.emit32(0xD1000000 | value.KindObject<<10 | 9<<5 | 9) // sub x9, x9, #KindObject
		t.a.cmpXImm(9, value.KindFunction-value.KindObject)
		past := t.a.bCond(condHI)
		t.handoff()
		t.a.patchBCond(past, len(t.a.buf))
		t.copy16(regWindow, t.slot(b), t.slot(a))
	case bytecode.OpToNum:
		// A Number is its own ToNumber.
		t.ldrAbs(9, regWindow, t.slot(b))
		number := len(t.a.buf)
		t.a.emit32(0xB4000000 | 9) // cbz x9 (KindNumber), past the handoff
		t.handoff()
		t.a.patchCbz(number, len(t.a.buf))
		t.copy16(regWindow, t.slot(b), t.slot(a))
	case bytecode.OpToNumeric:
		// A Number or a BigInt is its own ToNumeric.
		t.ldrAbs(9, regWindow, t.slot(b))
		number := len(t.a.buf)
		t.a.emit32(0xB4000000 | 9) // cbz x9 (KindNumber), past the handoff
		t.a.cmpXImm(9, value.KindBigInt)
		bigint := t.a.bCond(condEQ)
		t.handoff()
		t.a.patchCbz(number, len(t.a.buf))
		t.a.patchBCond(bigint, len(t.a.buf))
		t.copy16(regWindow, t.slot(b), t.slot(a))
	case bytecode.OpNeg:
		// A Number's negation inline (NaN past it, to be canonical); anything else hands off.
		kind := t.condKind(b)
		slow := len(t.a.buf)
		t.a.emit32(0xB5000000 | uint32(kind)) // cbnz kind: not a Number
		t.numberTo(0, b)
		t.a.emit32(0x1E614000) // fneg d0, d0
		t.numberResult(a, slow)
		t.handoff()
	case bytecode.OpInc: // ++ (selector 4) or -- (5)
		// A Number's ± 1 inline; anything else through the kernel.
		kind := t.condKind(b)
		slow := len(t.a.buf)
		t.a.emit32(0xB5000000 | uint32(kind)) // cbnz kind: not a Number
		t.numberTo(0, b)
		t.a.emit32(0x1E6E1001)   // fmov d1, #1.0
		t.a.emit32(fpArith[1&c]) // fadd or fsub d0, d0, d1
		t.numberResult(a, slow)
		t.call(jitcore.HandArith, jitcore.Ops(a, b, 0, 4+uint8(c)))
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv:
		// Two Numbers inline; anything else through the kernel.
		slow := t.numbers(b, c)
		t.a.emit32(fpArith[op-bytecode.OpAdd])
		t.numberResult(a, slow)
		t.call(jitcore.HandArith, jitcore.Ops(a, b, c, uint8(op-bytecode.OpAdd)))
	case bytecode.OpMod:
		t.call(jitcore.HandArith, jitcore.Ops(a, b, c, 6))
	case bytecode.OpPow:
		// The kernel answers in out slot 0.
		ok := t.enter(jitcore.HandPow, jitcore.Ops(a, b, c, 0))
		t.handoff()
		t.a.patchBUncond(ok, len(t.a.buf))
		t.outSlotTo(a)
	case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr:
		// Two Numbers whose truncations fit an int64, as the kernel takes them, inline; anything else
		// through the kernel.
		sel := op - bytecode.OpBitAnd
		number, slow := t.int32s(b, c)
		t.a.emit32(bitOps[sel])
		t.int32Result(a, op == bytecode.OpUShr, number, slow)
		t.call(jitcore.HandBitwise, jitcore.Ops(a, b, c, uint8(sel)))
	case bytecode.OpBitNot:
		number, slow := t.int32s(b, b)
		t.a.emit32(0x2A2903E9) // mvn w9, w9
		t.int32Result(a, false, number, slow)
		t.call(jitcore.HandBitwise, jitcore.Ops(a, b, b, 6))
	case bytecode.OpArrayPlainLen:
		t.call(jitcore.HandArrayPlainLen, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpForOfFastGuard:
		t.ldrConstRef(15, u.ForOfTable) // the for-of table cell's ref
		t.call(jitcore.HandForOfGuard, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpForOfFastClose:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandForOfClose, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetIterator:
		// A sync iterator (c bit 0 clear) of an array; with bit 1 its next, cached into a+1.
		if c&1 != 0 {
			t.handoff()
			break
		}
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandGetIter, jitcore.Ops(a, b, c, 0))
	case bytecode.OpIterNext:
		// A sync for-of's step (d 1: its result's test and done read follow), a built-in iterator's in
		// the kernel or next()'s call: the result comes back in the out slot.
		if d != 1 {
			t.handoff()
			break
		}
		t.ldrConstRef(15, u.ForOfTable)
		t.ldrConstRef(14, u.IterScratch) // the scratch result's mirror cell's ref
		t.call(jitcore.HandIterNext, jitcore.Ops(a, b, c, 0))
		t.outSlotTo(a)
	case bytecode.OpIterResultCheck:
		// An object or a function, adjacent kinds, passes; anything else is the bytecode tier's TypeError.
		t.ldrAbs(9, regWindow, t.slot(a))
		t.a.emit32(0xD1000000 | value.KindObject<<10 | 9<<5 | 9) // sub x9, x9, #KindObject
		t.a.cmpXImm(9, value.KindFunction-value.KindObject)
		past := t.a.bCond(condLS)
		t.handoff()
		t.a.patchBCond(past, len(t.a.buf))
	case bytecode.OpArrayMethodGuard:
		if c >= bytecode.NumArrayMethods {
			t.handoff()
			break
		}
		sel := uint8(0)
		if bytecode.ArrayMethodSpecies(c) {
			// map's and filter's species too (selector 1), read at the slice row of the fold table cell, its ref in X3.
			t.ldrConstRef(3, u.FoldTable)
			t.a.movImm64(4, uint64(4*bytecode.FoldRefSlot(bytecode.FoldArraySlice, 0)))
			t.a.addX(3, 3, 4)
			sel = 1
		}
		t.ldrConstRef(15, u.ForOfTable) // the for-of table cell's ref
		t.call(jitcore.HandArrayMethodGuard, jitcore.Ops(a, b, uint16(4*value.ArrayMethodSlot(int(c), 0)), sel))
	case bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte:
		// Two Numbers compared inline; anything else through the kernel, which takes b > c as c < b.
		slow := t.numbers(b, c)
		t.a.emit32(0x1E612000) // fcmp d0, d1
		t.a.emit32(csetCond(regFwdPayload, fpCond[op-bytecode.OpLt]))
		t.boolResult(a)
		t.edge(EdgeToNext)
		t.coldFrom([]int{slow}) // a CBZ keeps its offset as a B.cond does
		if op == bytecode.OpLt || op == bytecode.OpLte {
			t.call(jitcore.HandCompare, jitcore.Ops(a, b, c, uint8(op-bytecode.OpLt)))
		} else {
			t.call(jitcore.HandCompare, jitcore.Ops(a, c, b, uint8(op-bytecode.OpGt)))
		}
		t.fwdTail(a)
	case bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte:
		// Two Numbers compared inline, the jump taken when the comparison fails; anything else through
		// the kernel, its answer in X9.
		slow := t.numbers(b, c)
		t.a.emit32(0x1E612000) // fcmp d0, d1
		holds := t.a.bCond(fpCond[op-bytecode.OpJumpIfNotLt])
		t.edge(EdgeToTarget)
		t.a.patchBCond(holds, len(t.a.buf))
		t.edge(EdgeToNext)
		t.coldFrom([]int{slow}) // a CBZ keeps its offset as a B.cond does
		if op == bytecode.OpJumpIfNotLt || op == bytecode.OpJumpIfNotLte {
			t.call(jitcore.HandCompare, jitcore.Ops(0, b, c, 2|uint8(op-bytecode.OpJumpIfNotLt)))
		} else {
			t.call(jitcore.HandCompare, jitcore.Ops(0, c, b, 2|uint8(op-bytecode.OpJumpIfNotGt)))
		}
		t.jumpUnless(0xB5000000) // cbnz x9: the condition holds
	case bytecode.OpNot:
		// A Boolean flipped, and the kinds whose ToBoolean needs no call, inline; the rest through the
		// kernel.
		if t.fbool {
			t.a.emit32(0xD2400000 | regFwdPayload<<5 | regFwdPayload) // eor x6, x6, #1
			t.boolResult(a)
			break
		}
		kind := t.condKind(b)
		t.a.cmpXImm(kind, value.KindBool)
		other := t.a.bCond(condNE)
		if t.fin&FwdB == 0 {
			t.ldrAbs(regFwdPayload, regWindow, t.slot(b)+payloadOff)
		}
		t.a.emit32(0xD2400000 | regFwdPayload<<5 | regFwdPayload) // eor x6, x6, #1
		store := t.a.bUncond()
		t.a.patchBCond(other, len(t.a.buf))
		truthy, falsy, slow := t.truthKinds(b, kind)
		t.patchAll(truthy)
		t.a.movz(regFwdPayload, 0, 0)
		toStore := t.a.bUncond()
		t.patchAll(falsy)
		t.a.movz(regFwdPayload, 1, 0)
		t.a.patchBUncond(store, len(t.a.buf))
		t.a.patchBUncond(toStore, len(t.a.buf))
		t.boolResult(a)
		t.edge(EdgeToNext)
		t.coldFrom([]int{slow})
		t.call(jitcore.HandTruthy, jitcore.Ops(a, b, 0, 1))
		t.fwdTail(a)
	case bytecode.OpEq, bytecode.OpNeq:
		// Operands of one kind are of one type, which == compares as === does; any other pair hands off.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.ldrAbs(10, regWindow, t.slot(c))
		t.a.emit32(0xEB0A013F) // cmp x9, x10
		past := t.a.bCond(condEQ)
		t.handoff()
		t.a.patchBCond(past, len(t.a.buf))
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, b, c, uint8(op-bytecode.OpEq)))
	case bytecode.OpStrictEq, bytecode.OpStrictNeq:
		// The answer is the Boolean of the inline comparison, or the kernel's.
		neq := op == bytecode.OpStrictNeq
		differ, slow, kb, kc := t.strictEq(b, c)
		t.a.emit32(cset(regFwdPayload, neq))
		store := t.a.bUncond()
		t.a.patchBCond(differ, len(t.a.buf))
		t.plainKindsOrSlow(&slow, kb, kc)
		t.a.movz(regFwdPayload, boolBit(neq), 0)
		t.a.patchBUncond(store, len(t.a.buf))
		t.boolResult(a)
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.call(jitcore.HandStrictEq, jitcore.Ops(a, b, c, uint8(op-bytecode.OpStrictEq)))
		t.fwdTail(a)
	case bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		// The branch follows the inline comparison, or the kernel's answer in X9.
		neq := op == bytecode.OpJumpIfStrictNeq
		differ, slow, kb, kc := t.strictEq(b, c)
		cond := condNE
		if neq {
			cond = condEQ
		}
		skip := t.a.bCond(cond)
		t.edge(EdgeToTarget)
		t.a.patchBCond(skip, len(t.a.buf))
		t.edge(EdgeToNext)
		t.a.patchBCond(differ, len(t.a.buf))
		t.plainKindsOrSlow(&slow, kb, kc)
		if neq {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.coldFrom(slow) // a different kind, as warm as the same one, stays
		t.call(jitcore.HandStrictEq, jitcore.Ops(0, b, c, 2))
		cb := uint32(0xB4000000) // cbz x9: unequal
		if neq {
			cb = 0xB5000000 // cbnz x9: equal
		}
		t.jumpUnless(cb)
	case bytecode.OpGetBox:
		// The box's value, unless the binding is still in its TDZ (C bit 1 says it never is); anything
		// else through the kernel.
		var slow []int
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.cmpXImm(9, value.KindBox)
		slow = append(slow, t.a.bCond(condNE))
		t.ldrWAt(9, regWindow, t.slot(b)+payloadOff)
		t.boxValueOf(a, c&2 == 0, &slow)
		t.coldFrom(slow)
		t.call(jitcore.HandGetBox, jitcore.Ops(a, b, 0, 0))
		t.fwdTail(a)
	case bytecode.OpSetBox:
		// A store the collector's barrier needs nothing for (barrierFree) inline; anything else through
		// the kernel.
		var slow []int
		t.ldrAbs(9, regWindow, t.slot(a))
		t.a.cmpXImm(9, value.KindBox)
		slow = append(slow, t.a.bCond(condNE))
		t.ldrWAt(9, regWindow, t.slot(a)+payloadOff)
		t.barrierFree(b, &slow)
		t.a.addX(9, 9, regArena)
		t.a.emit32(0x3DC00000 | t.slot(b)/16<<10 | regWindow<<5)       // ldr q0, [x0, b]
		t.a.emit32(0x3C800000 | uint32(mem.CellHeaderSize)<<12 | 9<<5) // stur q0, [x9, body]
		t.edge(EdgeToNext)
		t.coldFrom(slow)
		t.call(jitcore.HandSetBox, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetUpval:
		// Upvalue b's box, through the array OpLoadUpvals keeps in slot d-1 or else the running
		// function's upvalue cell, read as OpGetBox reads one; C=1 says it never holds the hole.
		var slow []int
		if off := uint32(mem.CellHeaderSize) + 4*uint32(b); d != 0 && off < 1<<14 {
			t.keptUpvals(d-1, &slow)
			t.a.ldrW(9, 9, off)
			t.boxValueOf(a, c&1 == 0, &slow)
		} else if d := uint32(mem.CellHeaderSize) + 4*uint32(b); birthObjTotal+birthCellTotal+d < 1<<14 {
			t.ldrAbs(9, regWindow, t.slot(fnObj))
			t.a.cmpXImm(9, value.KindFunction)
			slow = append(slow, t.a.bCond(condNE))
			t.ldrWAt(9, regWindow, t.slot(fnObj)+payloadOff)
			// A closure a template bore (birth) keeps its FuncCell and upvalue array right after it:
			// each is checked where it should be, so the three loads go out at once, not one after
			// another.
			var general []int
			t.a.addX(10, 9, regArena)
			for _, w := range [2][2]uint32{{mem.CellHeaderSize + value.ObjInternalOff, birthObjTotal},
				{birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff, birthObjTotal + birthCellTotal}} {
				t.a.ldrW(11, 10, w[0])
				t.a.emit32(0x11000000 | w[1]<<10 | 9<<5 | 12) // add w12, w9, #where it should be
				t.a.emit32(0x6B0C017F)                        // cmp w11, w12
				general = append(general, t.a.bCond(condNE))
			}
			t.a.ldrW(9, 10, birthObjTotal+birthCellTotal+d)
			box := len(t.a.buf)
			t.boxValueOf(a, c&1 == 0, &slow)
			t.patchAll(general)
			for _, off := range []uint32{mem.CellHeaderSize + value.ObjInternalOff, mem.CellHeaderSize + value.FuncUpvalsOff} {
				t.a.addX(9, 9, regArena)
				t.a.ldrW(9, 9, off)
				slow = append(slow, len(t.a.buf))
				t.a.emit32(0x34000000 | 9) // cbz w9
			}
			t.a.addX(9, 9, regArena)
			t.a.ldrW(9, 9, d)
			t.a.patchBUncond(t.a.bUncond(), box)
		}
		t.coldFrom(slow) // none without a fast path: no cold part
		t.call(jitcore.HandGetUpval, jitcore.Ops(a, fnObj, b, 0))
		t.fwdTail(a)
	case bytecode.OpSetUpval:
		// A value holding no ref into the box of upvalue a of a closure a template bore (its cells
		// checked where its birth puts them, as GETUPVAL's are), out of its dead zone, inline; anything
		// else through the kernel; with the array OpLoadUpvals keeps in slot d-1, its box from there. C=1
		// says the box never holds the hole.
		var slow []int
		if off := uint32(mem.CellHeaderSize) + 4*uint32(a); d != 0 && off < 1<<14 {
			t.keptUpvals(d-1, &slow)
			t.a.ldrW(9, 9, off)
			t.barrierFree(b, &slow)
			t.storeBoxLive(b, c&1 == 0, &slow)
		} else if d := birthObjTotal + birthCellTotal + uint32(mem.CellHeaderSize) + 4*uint32(a); d < 1<<14 {
			t.ldrAbs(9, regWindow, t.slot(fnObj))
			t.a.cmpXImm(9, value.KindFunction)
			slow = append(slow, t.a.bCond(condNE))
			t.ldrWAt(9, regWindow, t.slot(fnObj)+payloadOff)
			t.a.addX(10, 9, regArena)
			for _, w := range [2][2]uint32{{mem.CellHeaderSize + value.ObjInternalOff, birthObjTotal},
				{birthObjTotal + mem.CellHeaderSize + value.FuncUpvalsOff, birthObjTotal + birthCellTotal}} {
				t.a.ldrW(11, 10, w[0])
				t.a.emit32(0x11000000 | w[1]<<10 | 9<<5 | 12) // add w12, w9, #where it should be
				t.a.emit32(0x6B0C017F)                        // cmp w11, w12
				slow = append(slow, t.a.bCond(condNE))
			}
			t.a.ldrW(9, 10, d)
			t.barrierFree(b, &slow)
			t.storeBoxLive(b, c&1 == 0, &slow)
		}
		if len(slow) > 0 {
			t.coldFrom(slow)
		}
		t.call(jitcore.HandSetUpval, jitcore.Ops(b, fnObj, a, 0))
	case bytecode.OpLoadUpvals:
		// The running closure's upvalue array, its ref the payload of a Number; 0 when it has none.
		t.ldrAbs(10, regWindow, t.slot(fnObj))
		t.a.movz(9, 0, 0)
		t.a.cmpXImm(10, value.KindFunction)
		none := []int{t.a.bCond(condNE)}
		t.ldrWAt(9, regWindow, t.slot(fnObj)+payloadOff)
		t.a.addX(9, 9, regArena)
		t.a.ldrW(9, 9, mem.CellHeaderSize+value.ObjInternalOff)
		none = append(none, len(t.a.buf))
		t.a.emit32(0x34000000 | 9) // cbz w9
		t.a.addX(9, 9, regArena)
		t.a.ldrW(9, 9, mem.CellHeaderSize+value.FuncUpvalsOff)
		t.patchAll(none)
		t.strX(31, t.slot(a))
		t.strX(9, t.slot(a)+payloadOff)
	case bytecode.OpBoxLocal:
		t.call(jitcore.HandBoxLocal, jitcore.Ops(a, 0, 0, 0))
	case bytecode.OpBoxLocals:
		t.call(jitcore.HandBoxLocals, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpGetCtx:
		// Slot c of the context in R[b], unless it holds the hole: the dead zone hands off.
		if off := uint32(mem.CellHeaderSize) + uint32(value.CtxSlotOff(c)); off < 1<<15 {
			var slow []int
			t.ctxRef(b, &slow)
			t.a.ldrX(10, 9, off)
			t.a.cmpXImm(10, value.KindMissing)
			slow = append(slow, t.a.bCond(condEQ))
			t.a.emit32(0x3DC00000 | off/16<<10 | 9<<5)               // ldr q0, [x9, off]
			t.a.emit32(0x3D800000 | t.slot(a)/16<<10 | regWindow<<5) // str q0, [x0, a]
			t.edge(EdgeToNext)
			t.coldFrom(slow)
		}
		t.handoff()
	case bytecode.OpSetCtx:
		t.call(jitcore.HandSetCtx, jitcore.Ops(a, b, c, 0))
	case bytecode.OpNewCtx:
		t.call(jitcore.HandNewCtx, jitcore.Ops(a, b, c, 0))
	case bytecode.OpCopyCtx:
		t.call(jitcore.HandCopyCtx, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpCtxParent:
		// The parent of the context in R[b]; the outermost context's (undefined) hands off.
		var slow []int
		t.ctxRef(b, &slow)
		t.a.ldrW(9, 9, mem.CellHeaderSize+value.CtxParentOff)
		slow = append(slow, len(t.a.buf))
		t.a.emit32(0x34000000 | 9) // cbz w9
		t.ctxResult(a)
		t.coldFrom(slow)
		t.handoff()
	case bytecode.OpLoadClosureCtx:
		// The running closure's context, through its function cell; none hands off.
		var slow []int
		t.ldrAbs(9, regWindow, t.slot(fnObj))
		t.a.cmpXImm(9, value.KindFunction)
		slow = append(slow, t.a.bCond(condNE))
		t.ldrWAt(9, regWindow, t.slot(fnObj)+payloadOff)
		for _, off := range []uint32{mem.CellHeaderSize + value.ObjInternalOff, mem.CellHeaderSize + value.FuncUpvalsOff} {
			t.a.addX(9, 9, regArena)
			t.a.ldrW(9, 9, off)
			slow = append(slow, len(t.a.buf))
			t.a.emit32(0x34000000 | 9) // cbz w9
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
		// chain makes it the trap-aware visit's (selector 1).
		t.ldrConstRef(15, u.FnMeta) // the function-meta cell's ref: its tail key names
		sel := uint8(0)
		if op == bytecode.OpForInAlive {
			sel = 1
		}
		t.call(jitcore.HandIn, jitcore.Ops(a, b, c, sel))
	case bytecode.OpMethodGuard:
		// The probe may always answer unproven; the property read after it runs in machine code.
		t.storeKind(t.slot(a), value.KindUndefined)
		t.strX(31, t.slot(a)+payloadOff)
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
		t.a.movImm64(11, uint64(t.slot(this)))
		t.call(jitcore.HandSuperCall, jitcore.Ops(a, b, c, 0))
		t.superBind(a, this)
	case bytecode.OpSuperCallSpread:
		// d as OpSuperCall's; the arguments copied from slot a+1 on, at most c of them.
		if d == 0 {
			t.handoff()
			break
		}
		t.a.movImm64(11, uint64(t.slot(this)))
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
		t.icRef(15, u.NameIC, c) // the inline cache entry's base
		t.getPropCall(a, b, c, d)
	case bytecode.OpSetProp:
		if t.shapes {
			t.shapeWrite(a, b, c, u.NameIC)
		}
		t.icRef(15, u.NameIC, b) // the inline cache entry's base
		t.call(jitcore.HandSetProp, jitcore.PropOps(a, b, c, d))
	case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
		t.ldrConstRef(15, u.GlobalCache) // the global box cache cell's ref
		// The kernel's read inline: an entry of the live generation names the binding's box; a stale
		// entry and the TDZ sentinel go on to the kernel, X15 still the cell's ref.
		var slow []int
		t.a.addX(13, 15, regArena)
		t.a.ldrW(14, 13, mem.CellHeaderSize+value.GCacheGenOff)
		entry := mem.CellHeaderSize + value.GCacheEntriesOff + 8*uint32(b)
		if entry+4 >= 1<<14 {
			t.a.movImm64(12, uint64(8*uint32(b)))
			t.a.addX(13, 13, 12)
			entry -= 8 * uint32(b)
		}
		t.a.ldrW(12, 13, entry+4)
		t.a.emit32(0x1200798C) // and w12, w12, #GCacheDataMask: an accessor entry keeps its bit and misses
		t.a.emit32(0x6B0E019F) // cmp w12, w14
		slow = append(slow, t.a.bCond(condNE))
		t.a.ldrW(9, 13, entry)
		t.boxValue(a, &slow)
		t.coldFrom(slow)
		// An accessor's getter returns to the landing.
		t.callLanding(jitcore.HandGetGlobal, jitcore.Ops(a, b, 0, 0), a)
		t.fwdTail(a)
	case bytecode.OpStrCall:
		t.ldrConstRef(15, u.GlobalCache) // the global box cache cell's ref
		ok := t.enter(jitcore.HandStrCall, jitcore.Ops(a, b, c, 0))
		t.handoff()
		t.a.patchBUncond(ok, len(t.a.buf))
		t.outSlotTo(a)
	case bytecode.OpSetGlobal, bytecode.OpSetGlobalLex:
		// An assignment (c 1); a define or a hoist hands off.
		if c != 1 {
			t.handoff()
			break
		}
		t.ldrConstRef(15, u.GlobalCache) // the global box cache cell's ref
		t.call(jitcore.HandSetGlobal, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpJumpIfNotNullish:
		// undefined and null are adjacent kinds: one unsigned compare of the kind less undefined's.
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.emit32(0xD1000000 | value.KindUndefined<<10 | 9<<5 | 9) // sub x9, x9, #KindUndefined
		t.a.cmpXImm(9, value.KindNull-value.KindUndefined)
		skip := t.a.bCond(condLS)
		t.edge(EdgeToTarget)
		t.a.patchBCond(skip, len(t.a.buf))
	case bytecode.OpJump:
		t.edge(EdgeToTarget)
	case bytecode.OpReturn:
		if b != 0 {
			// An async function's (the linker's word): the result, then the return's code offset (c
			// and d, jitcore.ParkOperands) on the running generator, as a park leaves its resume point.
			if t.fin&FwdA != 0 {
				t.stpFwd(0)
			} else {
				t.copy16(regWindow, t.slot(a), 0)
			}
			t.ldrWAt(9, regWindow, uint32(numRegs)*slotSize)
			none := len(t.a.buf)
			t.a.emit32(0x34000000 | 9) // cbz w9, past the store
			t.a.addX(9, 9, regArena)
			t.a.movImm64(10, uint64(jitcore.ParkResume(c, d)))
			t.strWAt(10, 9, mem.CellHeaderSize+value.GenPcOff)
			t.a.patchCbz(none, len(t.a.buf))
			t.edge(EdgeToReturn)
			break
		}
		if d != 0 {
			// A derived constructor's (the linker's word): an object is the result, undefined gives
			// the bound this; any other value and an unbound this hand off (derivedReturn throws).
			t.ldrAbs(9, regWindow, t.slot(a))
			t.a.emit32(0xD1000000 | value.KindObject<<10 | 9<<5 | 10) // sub x10, x9, #KindObject
			t.a.cmpXImm(10, value.KindFunction-value.KindObject)      // an object or a function, adjacent kinds
			obj := t.a.bCond(condLS)
			t.a.cmpXImm(9, value.KindUndefined)
			slow := []int{t.a.bCond(condNE)}
			t.ldrAbs(9, regWindow, t.slot(this))
			t.a.cmpXImm(9, value.KindMissing)
			slow = append(slow, t.a.bCond(condEQ))
			t.copy16(regWindow, t.slot(this), 0)
			t.edge(EdgeToReturn)
			t.a.patchBCond(obj, len(t.a.buf))
			t.copy16(regWindow, t.slot(a), 0)
			t.edge(EdgeToReturn)
			t.patchAll(slow)
			t.handoff()
			break
		}
		// The result in window slot 0, which the function's return stub boxes (docs/66 §3).
		if t.fin&FwdA != 0 {
			t.stpFwd(0)
		} else {
			t.copy16(regWindow, t.slot(a), 0)
		}
		t.edge(EdgeToReturn)
	case bytecode.OpGenStart:
		// An async function's start, or a generator's first resume, runs on into its body: the
		// generator running the frame (its sentinel record's low word, GenRecordGen) is GenRunning. An
		// entry segment run to park here hands off.
		t.ldrWAt(9, regWindow, uint32(numRegs)*slotSize)
		none := len(t.a.buf)
		t.a.emit32(0x34000000 | 9) // cbz w9, the handoff
		t.a.addX(9, 9, regArena)
		t.ldrWAt(10, 9, mem.CellHeaderSize+value.GenStateOff)
		t.a.cmpXImm(10, value.GenRunning)
		running := t.a.bCond(condEQ)
		t.a.patchCbz(none, len(t.a.buf))
		t.handoff()
		t.a.patchBCond(running, len(t.a.buf))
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
		t.ldrWAt(9, regWindow, uint32(numRegs)*slotSize)
		none := len(t.a.buf)
		t.a.emit32(0x34000000 | 9) // cbz w9, the handoff
		t.a.addX(9, 9, regArena)
		t.a.movImm64(10, uint64(jitcore.ParkResume(c, d)))
		t.strWAt(10, 9, mem.CellHeaderSize+value.GenPcOff)
		t.a.movImm64(10, uint64(yield))
		t.strWAt(10, 9, mem.CellHeaderSize+value.GenYieldOff)
		// The next instruction's code offset, the low word of the exit code the linker patches in.
		t.t.Exits = append(t.t.Exits, len(t.a.buf))
		t.a.movImm64Full(10, 0)
		t.strWAt(10, 9, mem.CellHeaderSize+value.GenNativeOff)
		t.ldrAbs(10, regWindow, t.slot(b))
		t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
		t.strAt(10, regArena, mem.HdrScratch2)
		t.strAt(11, regArena, mem.HdrScratch3)
		t.a.ldrXFar(6, regWindow, uint32(numRegs)*slotSize+8)
		t.a.movImm64(regWindow, ParkExit(c&1 != 0))
		plain := len(t.a.buf)
		t.a.emit32(0xB4000000 | 6) // cbz x6, the ret
		end := jitcore.HandGenEnd
		if c&1 != 0 {
			end = jitcore.HandAsyncEnd
		}
		t.a.handEnd(end)
		t.a.patchCbz(plain, len(t.a.buf))
		t.a.ret()
		t.a.patchCbz(none, len(t.a.buf))
		t.handoff()
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse:
		// A Boolean, the usual condition, is tested inline; any other value in the cold part.
		cb := uint32(0xB4000000) // cbz: falsy
		if op == bytecode.OpJumpIfFalse {
			cb = 0xB5000000 // cbnz: truthy
		}
		if t.fbool {
			// A Boolean the instruction before left in the forward registers.
			t.jumpUnlessX(cb, regFwdPayload)
			break
		}
		kind := t.condKind(b)
		t.a.cmpXImm(kind, value.KindBool)
		other := t.a.bCond(condNE)
		if t.fin&FwdB != 0 {
			t.jumpUnlessX(cb, regFwdPayload)
		} else {
			t.ldrAbs(9, regWindow, t.slot(b)+8)
			t.jumpUnless(cb)
		}
		t.edge(EdgeToNext)
		// Another kind, in the cold part: undefined, null, an object, a function and a Number need no
		// call either.
		t.coldFrom([]int{other})
		truthy, falsy, slow := t.truthKinds(b, kind)
		t.patchAll(truthy)
		if op == bytecode.OpJumpIfTrue {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.patchAll(falsy)
		if op == bytecode.OpJumpIfTrue {
			t.edge(EdgeToNext)
		} else {
			t.edge(EdgeToTarget)
		}
		t.a.patchBCond(slow, len(t.a.buf))
		t.call(jitcore.HandTruthy, jitcore.Ops(0, b, 0, 0))
		t.jumpUnless(cb)
	case bytecode.OpAppendSpread:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandAppendSpread, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpIterStep:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandIterStep, jitcore.Ops(a, b, c, 0))
	case bytecode.OpIterClose:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandIterClose, jitcore.Ops(a, b, c, 0))
	case bytecode.OpForOfMapGuard:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, 0, 0))
	case bytecode.OpMapIterNext:
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, c, 1))
	case bytecode.OpMapEntryKV:
		t.call(jitcore.HandMapFor, jitcore.Ops(a, b, c, 2))
	case bytecode.OpIterToArray:
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandIterToArray, jitcore.Ops(a, b, c, 0))
	case bytecode.OpYieldStarResume:
		// A sync generator's yield* step (the linker's word): an inner generator whose next is the
		// intrinsic resumed in machine code in mode next, its result back in the out slot.
		t.ldrConstRef(15, u.ForOfTable)
		t.call(jitcore.HandYieldStarResume, jitcore.Ops(a, b, c, 0))
		t.outSlotTo(a)
	default:
		if !t.py(op, a, b, c) {
			t.handoff()
		}
	}
	if t.a.far {
		return Template{}, false
	}
	if len(t.later) > 0 {
		t.edge(EdgeToNext) // the next instruction, from the end of the code before, cold or not
		t.coldTail()
	}
	t.t.Code = t.a.buf
	return t.t, true
}

type tmpl struct {
	a  asm
	t  Template
	sw []caseBranch
	// indirect is a kernel entered through the table at HdrJitCore, for code placed out of a B's
	// reach of the kernels; kernels is the kernel Bs of the function being linked, the template's
	// code at kbase in it (TemplateBuf.KernelsAt).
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
	// callSite is the arena offset of the next call template's cache of its callee (SetCallSite).
	callSite uint32
	// shapes is whether the property templates probe the inline cache's way 0 (TemplateBuf.SetShapes).
	shapes bool
	// fin is the operands the template reads from the forward registers, and fbool whether the one
	// there is a Boolean (ForwardTemplate).
	fin   uint8
	fbool bool
	// ftail is whether the next instruction reads the template's result in the forward registers, which its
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
	// run, and coldRefs the branches between it and the rest (coldFrom, TemplateBuf.Cold).
	cold     int
	coldRefs []int
	// later is the blocks outOfLine left for the cold part.
	later []coldBlock
	// done is whether the exits being written are a Python call's CALL-DONE (Template.Done).
	done bool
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
	// instruction, records; pySpecial is the slots such a call copies to its callee's parameters, the
	// method at pySpecialOff in its class's plan, pySpecialName, when not 0, the interned key of a str
	// it passes after them, and pyName the name of an attribute load's attribute (0: unknown).
	pyCalls   bool
	pyPC      uint32
	pySpecial []uint16
	// pyBound is a call template's call of a bound method of a Python function: self, from the method,
	// counted one more, is the first parameter and the function the record's.
	pyBound bool
	// pyGoEntry is a Go entry's way in (PyGoEntry), whose arguments Go still holds: a *args tuple
	// made of them would not be their last holder, as CPython's is, so such a callee is left to Go.
	pyGoEntry     bool
	pySpecialOff  uint32
	pySpecialName uint32
	pyName        uint32
	// pyHeld is the registers a call lets go of whose objects something else keeps (a keyword call's
	// names, which the constants hold): one count fewer each, with no check (pyCallDone).
	pyHeld []uint16
	// pyRest is the deaths a template still unbinds itself (pyClear, pyCallDeaths).
	pyRest []uint16
}

// strictEq compares slots b and c the way handStrictEq does where no call is needed: the same identity
// kind by payload and two Numbers as doubles (NaN unequal, ±0 equal) leave the flags EQ exactly when
// they are equal. It returns the B.NE taken for two different kinds, the branches to the kernel and
// the registers holding the two kinds there: an operand the instruction before left in the forward
// registers (fin) is read there.
func (t *tmpl) strictEq(b, c uint16) (differ int, slow []int, kb, kc byte) {
	kb, kc = t.fwdOr(9, b, FwdB, 0), t.fwdOr(10, c, FwdC, 0)
	t.a.emit32(0xEB00001F | uint32(kc)<<16 | uint32(kb)<<5) // cmp kb, kc
	differ = t.a.bCond(condNE)
	t.a.cmpXImm(kb, value.KindNumber)
	number := t.a.bCond(condEQ)
	t.a.cmpXImm(kb, 63)
	slow = append(slow, t.a.bCond(condHI))
	t.a.movImm64(11, jitcore.IdentityKinds)
	t.a.emit32(0x9AC02400 | uint32(kb)<<16 | 11<<5 | 11) // lsr x11, x11, kb
	t.a.emit32(0xF240017F)                               // tst x11, #1
	slow = append(slow, t.a.bCond(condEQ))
	pb, pc := t.fwdOr(9, b, FwdB, payloadOff), t.fwdOr(10, c, FwdC, payloadOff)
	t.a.emit32(0xEB00001F | uint32(pc)<<16 | uint32(pb)<<5) // cmp pb, pc
	decide := t.a.bUncond()
	t.a.patchBCond(number, len(t.a.buf))
	t.numberTo(0, b)
	t.numberTo(1, c)
	t.a.emit32(0x1E612000) // fcmp d0, d1
	t.a.patchBUncond(decide, len(t.a.buf))
	return differ, slow, kb, kc
}

// fwdOr is the register that holds the word at off of slot r, operand fwd of the instruction (its
// kind at 0, its payload at payloadOff): the forward register when the instruction before left it
// there, else X n, which it loads.
func (t *tmpl) fwdOr(n byte, r uint16, fwd uint8, off uint32) byte {
	if t.fin&fwd != 0 {
		if off == 0 {
			return regFwdKind
		}
		return regFwdPayload
	}
	t.ldrAbs(n, regWindow, t.slot(r)+off)
	return n
}

// plainKindsOrSlow follows strictEq's B.NE, the kinds in kb and kc: two different kinds the kernel
// would answer unequal for (handStrictEq's plain kinds) fall through, any other pair joins slow.
func (t *tmpl) plainKindsOrSlow(slow *[]int, kb, kc byte) {
	t.a.cmpXImm(kb, 63)
	*slow = append(*slow, t.a.bCond(condHI))
	t.a.cmpXImm(kc, 63)
	*slow = append(*slow, t.a.bCond(condHI))
	t.a.movImm64(11, jitcore.PlainKinds)
	t.a.emit32(0x9AC02400 | uint32(kb)<<16 | 11<<5 | 12) // lsr x12, x11, kb
	t.a.emit32(0xF240019F)                               // tst x12, #1
	*slow = append(*slow, t.a.bCond(condEQ))
	t.a.emit32(0x9AC02400 | uint32(kc)<<16 | 11<<5 | 12) // lsr x12, x11, kc
	t.a.emit32(0xF240019F)                               // tst x12, #1
	*slow = append(*slow, t.a.bCond(condEQ))
}

// truthKinds follows a kind in X kind (slot b's) other than Boolean to the branches taken for a truthy
// and a falsy value where ToBoolean needs no call: undefined and null falsy, an object and a function
// truthy, a Number falsy when ±0 or NaN. Any other kind takes slow.
func (t *tmpl) truthKinds(b uint16, kind byte) (truthy, falsy []int, slow int) {
	t.a.emit32(0xD1000000 | value.KindUndefined<<10 | uint32(kind)<<5 | 10) // sub x10, kind, #KindUndefined
	t.a.cmpXImm(10, value.KindNull-value.KindUndefined)
	falsy = append(falsy, t.a.bCond(condLS))
	t.a.emit32(0xD1000000 | value.KindObject<<10 | uint32(kind)<<5 | 10) // sub x10, kind, #KindObject
	t.a.cmpXImm(10, value.KindFunction-value.KindObject)
	notObject := t.a.bCond(condHI)
	t.markTest(b)
	truthy = append(truthy, t.a.bCond(condEQ))
	falsy = append(falsy, t.a.bCond(condAL)) // an undetectable object
	t.a.patchBCond(notObject, len(t.a.buf))
	t.a.cmpXImm(kind, value.KindNumber)
	slow = t.a.bCond(condNE)
	t.numberTo(0, b)
	t.a.emit32(0x1E602008) // fcmp d0, #0.0
	falsy = append(falsy, t.a.bCond(condEQ), t.a.bCond(condVS))
	truthy = append(truthy, t.a.bCond(condAL))
	return truthy, falsy, slow
}

// markTest sets Z clear when slot b's object or function is undetectable (docs/81). It uses X10.
func (t *tmpl) markTest(b uint16) {
	t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
	t.a.addX(10, 10, regArena)
	t.a.emit32(0x39400000 | value.ObjUndetectableByteOff<<10 | 10<<5 | 10) // ldrb w10, [x10, #mark byte]
	t.a.emit32(0x7200001F | 10<<5)                                         // tst w10, #ObjUndetectableAux
}

// markedKind leaves k in X9 in place of slot b's kind, which X9 holds, when slot b holds an
// undetectable object (docs/81). It uses X10.
func (t *tmpl) markedKind(b uint16, k uint16) {
	t.a.emit32(0xD1000000 | value.KindObject<<10 | 9<<5 | 10) // sub x10, x9, #KindObject
	t.a.cmpXImm(10, value.KindFunction-value.KindObject)
	notObject := t.a.bCond(condHI)
	t.markTest(b)
	unmarked := t.a.bCond(condEQ)
	t.a.movz(9, k, 0)
	t.a.patchBCond(notObject, len(t.a.buf))
	t.a.patchBCond(unmarked, len(t.a.buf))
}

// boxValue copies the value of the box whose ref is in W9 to slot a, through the forward registers
// (the template ends with fwdTail), and goes on to the next instruction; a binding still in its TDZ
// joins slow.
func (t *tmpl) boxValue(a uint16, slow *[]int) { t.boxValueOf(a, true, slow) }

// boxValueOf is boxValue, with the hole's test only when hole says the box can hold it.
func (t *tmpl) boxValueOf(a uint16, hole bool, slow *[]int) {
	t.a.addX(9, 9, regArena)
	t.ldpFwd(9, mem.CellHeaderSize)
	if hole {
		t.a.cmpXImm(regFwdKind, value.KindMissing)
		*slow = append(*slow, t.a.bCond(condEQ))
	}
	t.stpFwd(t.slot(a))
	t.fwdOut = true
	t.edge(EdgeToNext)
}

// keptUpvals leaves in x9 the address of the upvalue array OpLoadUpvals keeps in slot r; none kept
// (0) goes to slow.
func (t *tmpl) keptUpvals(r uint16, slow *[]int) {
	t.ldrWAt(9, regWindow, t.slot(r)+payloadOff)
	*slow = append(*slow, len(t.a.buf))
	t.a.emit32(0x34000000 | 9) // cbz w9
	t.a.addX(9, 9, regArena)
}

// barrierFree sends a store of slot b into the cell whose ref is in w9 to slow unless the collector's
// barrier needs nothing for it (mem.Barrier): a value holding no ref, or a young or remembered cell.
// It uses x10, x12-x14.
func (t *tmpl) barrierFree(b uint16, slow *[]int) {
	t.ldrAbs(10, regWindow, t.slot(b))
	t.a.cmpXImm(10, value.KindNull) // the kinds past it hold refs
	ref := t.a.bCond(condHI)
	t.a.cmpXImm(10, value.KindString)
	plain := t.a.bCond(condNE)
	t.a.patchBCond(ref, len(t.a.buf))
	t.a.addX(12, 9, regArena)
	t.a.emit32(0x3940058D) // ldrb w13, [x12, #1]: the cell's collector flags
	t.oldUnremembered(slow)
	t.a.patchBCond(plain, len(t.a.buf))
}

// oldUnremembered sends to slow the cell whose collector flags w13 holds when it is old and not yet
// remembered, where mem.Barrier has work to do. It uses x14.
func (t *tmpl) oldUnremembered(slow *[]int) {
	t.a.movz(14, uint16(mem.FlagOld|mem.FlagRemembered), 0)
	t.a.emit32(0x0A0E01AD) // and w13, w13, w14
	t.a.cmpXImm(13, uint32(mem.FlagOld))
	*slow = append(*slow, t.a.bCond(condEQ))
}

// storeBoxLive stores slot b into the box whose ref is in w9 and goes to the next instruction, unless
// the box holds the hole (its binding in the dead zone) when hole says it can, which goes to slow.
func (t *tmpl) storeBoxLive(b uint16, hole bool, slow *[]int) {
	t.a.addX(9, 9, regArena)
	if hole {
		t.a.ldrX(10, 9, mem.CellHeaderSize)
		t.a.cmpXImm(10, value.KindMissing)
		*slow = append(*slow, t.a.bCond(condEQ))
	}
	t.a.emit32(0x3DC00000 | t.slot(b)/16<<10 | regWindow<<5)       // ldr q0, [x0, b]
	t.a.emit32(0x3C800000 | uint32(mem.CellHeaderSize)<<12 | 9<<5) // stur q0, [x9, body]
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
	var slow []int
	if t.fin&FwdB != 0 {
		t.a.cmpXImm(regFwdKind, value.KindObject)
		slow = append(slow, t.a.bCond(condNE))
		t.a.emit32(0x8B204000 | regFwdPayload<<16 | regArena<<5 | 10) // add x10, x1, w6, uxtw
	} else {
		t.ldrAbs(9, regWindow, t.slot(b))
		t.a.cmpXImm(9, value.KindObject)
		slow = append(slow, t.a.bCond(condNE))
		t.ldrWAt(10, regWindow, t.slot(b)+payloadOff)
		t.a.addX(10, 10, regArena)
	}
	var past []int // the branches the IC kernel is tried from
	if shaped {
		// W12 the internal word, W11 the shape word after it.
		t.a.emit32(0x29400000 | (mem.CellHeaderSize+value.ObjInternalOff)/4<<15 | 11<<10 | 10<<5 | 12) // ldp w12, w11
		slow = append(slow, len(t.a.buf))
		t.a.emit32(0x35000000 | 12) // cbnz w12
		past = append(past, t.shapeRead(a, c, nameIC))
	} else {
		t.a.ldrW(11, 10, mem.CellHeaderSize+value.ObjInternalOff)
		slow = append(slow, len(t.a.buf))
		t.a.emit32(0x35000000 | 11) // cbnz w11
	}
	if e := t.siteIC(); e != 0 {
		t.a.movImm64(12, uint64(e)+mem.CellHeaderSize+value.ICIndexOff)
		t.a.ldrRegW(12, regArena, 12) // ldr w12, [x1, x12]
	} else {
		ic := uint32(mem.CellHeaderSize+value.ICIndexOff) + uint32(c)*value.ICEntrySize
		t.ldrConstRef(12, nameIC)
		t.a.addX(12, 12, regArena)
		if ic/4 <= 0xFFF {
			t.a.ldrW(12, 12, ic)
		} else {
			t.a.movImm64(14, uint64(ic))
			t.a.ldrRegW(12, 12, 14)
		}
	}
	// The entry's offset is the index times 24, three times it shifted by three.
	if value.PropEntrySize != 3<<3 {
		panic("arm64: a property entry is not 24 bytes")
	}
	t.a.emit32(0x8B000400 | 12<<16 | 12<<5 | 16)      // add x16, x12, x12, lsl #1
	t.a.ldrW(15, 10, 4)                               // the cell's size
	t.a.emit32(0xD1000000 | entries<<10 | 15<<5 | 15) // sub x15, x15, entries: the direct block's
	t.a.emit32(0xEB000C1F | 16<<16 | 15<<5)           // cmp x15, x16, lsl #3
	past = append(past, t.a.bCond(condLS))
	t.a.emit32(0x8B000C00 | 16<<16 | 10<<5 | 13) // add x13, x10, x16, lsl #3: the entry
	// The name and the flags in one word.
	if value.PropFlagsOff != value.PropNameOff+4 || (entries+value.PropNameOff)%8 != 0 {
		panic("arm64: a property's name and flags are not one word")
	}
	t.a.ldrX(14, 13, entries+value.PropNameOff)
	t.ldrConstRef(15, uint32(c))
	t.a.emit32(0x6B0F01DF) // cmp w14, w15
	past = append(past, t.a.bCond(condNE))
	t.a.emit32(0xF200001F | logImm64(uint64(value.PropAccessor|value.PropPrivate|value.PropDeleted)<<32) | 14<<5) // tst x14, flags<<32
	past = append(past, t.a.bCond(condNE))
	t.ldpFwd(13, entries+value.PropValueOff) // the value, through the forward registers (fwdTail ends the template)
	// A box or the hole, kinds one bit apart: with the bit set, either is a box.
	const bit = value.KindBox ^ value.KindMissing
	if bit&(bit-1) != 0 || value.KindMissing|bit != value.KindBox {
		panic("arm64: KindBox and KindMissing are not one bit apart")
	}
	t.a.emit32(0xB2000000 | logImm64(bit) | regFwdKind<<5 | 14) // orr x14, x5, #bit
	t.a.cmpXImm(14, value.KindBox)
	past = append(past, t.a.bCond(condEQ))
	t.stpFwd(t.slot(a))
	t.fwdOut = true
	t.edge(EdgeToNext)
	t.coldFrom(nil)
	if shaped {
		t.getIC(a, b, c, nameIC, past)
	} else {
		slow = append(slow, past...)
	}
	t.patchAll(slow) // the kernel's call
}

// way0 compares way 0 of the inline cache entry at address X(e), its shape and handler one doubleword,
// with W(shape), a receiver's shape, into X(t): equal, and a field way (value.ICLoadField, no flags),
// when bits 0-31 and 56-63 are zero, which the returned b.ne leaves for. X(t) is then the value's
// displacement in the cell shifted left 32 (docs/91). An unshaped receiver's shape word, 0, is no
// way's (an empty way's is value.ICWayEmpty).
func (t *tmpl) way0(e, shape, tr byte) int {
	if value.ICWayHandlerOff != value.ICWayShapeOff+4 || value.ICKindShift != 24 || (mem.CellHeaderSize+value.ICWayShapeOff)%8 != 0 {
		panic("arm64: an inline cache way's shape and handler are not one doubleword")
	}
	// Bits 0-31 and 56-63: 40 ones rotated right by 8.
	const mask = 1<<22 | 8<<16 | 39<<10
	t.a.ldrX(tr, e, mem.CellHeaderSize+value.ICWayShapeOff)
	t.a.emit32(0xCA000000 | uint32(shape)<<16 | uint32(tr)<<5 | uint32(tr)) // eor x(t), x(t), x(shape)
	t.a.emit32(0xF200001F | mask | uint32(tr)<<5)                           // tst x(t), #mask
	return t.a.bCond(condNE)
}

// shapeRead is the read of a plain receiver, X10 its cell's address, W11 its shape: when that is the
// shape of the inline cache entry's way 0, a field way, the way's displacement in the cell is that of
// name const c's direct entry's value, a data value (docs/45: the shape proves it), which goes to slot
// a and the next instruction. Anything else goes to the code after it, the cold part, where a way 0 of
// the receiver's shape that is past the receiver leaves by the branch whose offset it returns, which
// only the IC kernel reads.
func (t *tmpl) shapeRead(a, c uint16, nameIC uint32) int {
	t.icRef(12, nameIC, c)
	t.a.addX(12, 12, regArena)
	miss := t.way0(12, 11, 13)
	t.a.emit32(0x8B400000 | 13<<16 | 32<<10 | 10<<5 | 13) // add x13, x10, x13, lsr #32: the value
	t.ldpFwd(13, 0)
	t.stpFwd(t.slot(a))
	t.edge(EdgeToNext)
	t.coldFrom([]int{miss}) // the own probe, for another way or an unshaped receiver
	past := len(t.a.buf)
	t.a.emit32(0x34000000 | 13) // cbz w13: the shapes matched
	return past
}

// getIC is GETPROP's read through the IC kernel, of the ways the template does not probe: the branches
// at sites its way in. It reloads the receiver from slot b; name const c is the key. A hit stores the
// value to slot a and goes on to the next instruction; a miss falls past it.
func (t *tmpl) getIC(a, b, c uint16, nameIC uint32, sites []int) {
	t.patchAll(sites)
	t.ldrWAt(12, regWindow, t.slot(b)+payloadOff) // the receiver
	t.ldrConstRef(13, uint32(c))                  // the key
	t.icRef(15, nameIC, c)
	miss := t.jumpKernel(jitcore.HandGetIC)
	t.a.emit32(0xAA0003E0 | 14<<16 | regFwdKind)    // mov x5, x14
	t.a.emit32(0xAA0003E0 | 15<<16 | regFwdPayload) // mov x6, x15
	t.stpFwd(t.slot(a))
	t.edge(EdgeToNext)
	t.a.patchBUncond(miss, len(t.a.buf))
}

// shapeWrite is SETPROP's write of slot c into the shaped receiver in slot a: when the receiver's
// shape is that of the inline cache entry's way 0, a field way, the way's displacement in the cell is
// that of name const b's direct entry's value, a data value (docs/45), which, writable, takes slot
// c's value in place when it needs no barrier (no reference, or a young or remembered receiver, as
// mem.Barrier) and goes on to the next instruction. A receiver of another shape than way 0's tries the
// other ways in the IC kernel; anything else goes on past it. A shaped object carries no flag a write
// must stop at (value.ShapedObjFlags).
func (t *tmpl) shapeWrite(a, b, c uint16, nameIC uint32) {
	var miss, tbz []int
	t.ldrAbs(9, regWindow, t.slot(a))
	t.a.cmpXImm(9, value.KindObject)
	miss = append(miss, t.a.bCond(condNE))
	t.ldrWAt(10, regWindow, t.slot(a)+payloadOff)
	t.a.addX(11, 10, regArena)
	t.a.ldrW(12, 11, mem.CellHeaderSize+value.ObjShapeOff)
	t.icRef(13, nameIC, b)
	t.a.addX(13, 13, regArena)
	other := t.way0(13, 12, 14)
	t.a.emit32(0x8B400000 | 14<<16 | 32<<10 | 11<<5 | 14) // add x14, x11, x14, lsr #32: the value
	const flags = (value.PropFlagsOff - value.PropValueOff) & 0x1FF
	t.a.emit32(0xB8400000 | flags<<12 | 14<<5 | 15) // ldur w15, [x14, #flags]: the entry's flags
	tbz = append(tbz, len(t.a.buf))
	t.a.emit32(0x36000000 | 15) // tbz w15, #0 (PropWritable)
	tbz = append(tbz, t.barrier(c))
	t.ldrAbs(16, regWindow, t.slot(c)+payloadOff)
	t.a.emit32(0xA9000000 | 16<<10 | 14<<5 | 9) // stp x9, x16, [x14]
	t.edge(EdgeToNext)
	for _, at := range tbz {
		t.a.patchTbz(at, len(t.a.buf))
	}
	t.patchAll(miss)
	slow := t.a.bUncond() // to the kernel, past the IC kernel's part
	t.coldFrom([]int{other})
	way := len(t.a.buf)
	t.a.emit32(0x34000000 | 14)          // cbz w14: way 0 is the receiver's, and refused it
	t.a.emit32(0x2A0003E0 | 10<<16 | 12) // mov w12, w10: the receiver
	t.a.movImm64(13, uint64(t.slot(c)))
	t.icRef(15, nameIC, b)
	stubMiss := t.jumpKernel(jitcore.HandSetIC)
	t.edge(EdgeToNext)
	t.a.patchBUncond(stubMiss, len(t.a.buf))
	t.a.patchBUncond(slow, len(t.a.buf))
	t.a.patchCbz(way, len(t.a.buf))
}

// fpArith is FADD, FSUB, FMUL and FDIV D0, D0, D1, by the selector of + - * /.
var fpArith = [4]uint32{0x1E612800, 0x1E613800, 0x1E610800, 0x1E611800}

// fpCond is the condition after FCMP D0, D1 that b < c, b <= c, b > c and b >= c hold under: false
// for NaN (unordered).
var fpCond = [4]byte{condMI, condLS, condGT, condGE}

// numbers loads the values of slots b and c into D0 and D1 when both hold Numbers, and returns the
// CBNZ taken when either does not. An operand the instruction before left in the forward registers
// (fin) is read there.
func (t *tmpl) numbers(b, c uint16) int {
	kb, kc := uint32(regFwdKind), uint32(regFwdKind)
	if t.fin&FwdB == 0 {
		t.ldrAbs(9, regWindow, t.slot(b))
		kb = 9
	}
	if t.fin&FwdC == 0 {
		t.ldrAbs(10, regWindow, t.slot(c))
		kc = 10
	}
	t.a.emit32(0xAA000000 | kc<<16 | kb<<5 | 9) // orr x9, kb, kc: kind Number is 0
	slow := len(t.a.buf)
	t.a.emit32(0xB5000000 | 9) // cbnz x9
	t.numberTo(0, b)
	t.numberTo(1, c)
	return slow
}

// numberTo loads the payload of slot r into D d. A forwarded payload is loaded too: an FMOV from X6
// puts the move from the general registers on the compare's path, which measured slower (M4).
func (t *tmpl) numberTo(d byte, r uint16) {
	t.a.emit32(0xFD400000 | (t.slot(r)+payloadOff)/8<<10 | regWindow<<5 | uint32(d)) // ldr dd, [x0, r payload]
}

// bitOps is W9 = W9 & | ^ << >> >>> W10, by the selector: a shift takes its count mod 32.
var bitOps = [6]uint32{0x0A0A0129, 0x2A0A0129, 0x4A0A0129, 0x1ACA2129, 0x1ACA2929, 0x1ACA2529}

// int32s leaves ToInt32 of slots b and c in W9 and W10 when both hold Numbers whose truncations
// toward zero fit an int64 (NaN's is 0): the low words of FCVTZS's. It returns the CBNZ taken for
// another kind and the B.conds taken for a saturated truncation (±Infinity, and past the range).
func (t *tmpl) int32s(b, c uint16) (number int, slow []int) {
	number = t.numbers(b, c)
	t.a.emit32(0x9E780009) // fcvtzs x9, d0
	t.a.emit32(0x9E78002A) // fcvtzs x10, d1
	t.a.movImm64(12, math.MaxInt64)
	for _, eor := range []uint32{0xCA89FD2B, 0xCA8AFD4B} { // eor x11, xN, xN, asr #63: both saturations are MaxInt64
		t.a.emit32(eor)
		t.a.emit32(0xEB0C017F) // cmp x11, x12
		slow = append(slow, t.a.bCond(condEQ))
	}
	return number, slow
}

// int32Result stores W9 into slot a as a Number, an int32 (a uint32 when unsigned), and goes on to the
// next instruction; the branches int32s returned go past the code.
func (t *tmpl) int32Result(a uint16, unsigned bool, number int, slow []int) {
	if unsigned {
		t.a.emit32(0x1E630120) // ucvtf d0, w9
	} else {
		t.a.emit32(0x1E620120) // scvtf d0, w9
	}
	t.strX(31, t.slot(a))                                                // kind Number is 0
	t.a.emit32(0xFD000000 | (t.slot(a)+payloadOff)/8<<10 | regWindow<<5) // str d0, [x0, a payload]
	t.edge(EdgeToNext)
	t.coldFrom(append(slow, number)) // a CBZ keeps its offset as a B.cond does
}

// numberResult stores D0 into slot a as a Number and goes on to the next instruction; a NaN goes past
// the code, with the CBNZ at notNumber, to the kernel, which stores it canonical.
func (t *tmpl) numberResult(a uint16, notNumber int) {
	t.a.emit32(0x1E602000) // fcmp d0, d0
	nan := t.a.bCond(condVS)
	t.strX(31, t.slot(a))                                                // kind Number is 0
	t.a.emit32(0xFD000000 | (t.slot(a)+payloadOff)/8<<10 | regWindow<<5) // str d0, [x0, a payload]
	t.edge(EdgeToNext)
	t.coldFrom([]int{notNumber, nan}) // a CBNZ keeps its offset as a B.cond does
}

// ctxRef leaves in X9 the address of the context R[r] holds, branching to slow when it holds none.
func (t *tmpl) ctxRef(r uint16, slow *[]int) {
	t.ldrAbs(9, regWindow, t.slot(r))
	t.a.cmpXImm(9, value.KindContext)
	*slow = append(*slow, t.a.bCond(condNE))
	t.ldrWAt(9, regWindow, t.slot(r)+payloadOff)
	t.a.addX(9, 9, regArena)
}

// ctxResult stores the context ref in W9 into R[a] and goes to the next instruction.
func (t *tmpl) ctxResult(a uint16) {
	t.strX(9, t.slot(a)+payloadOff)
	t.storeKind(t.slot(a), value.KindContext)
	t.edge(EdgeToNext)
}

// patchAll points the B.conds at sites to here.
func (t *tmpl) patchAll(sites []int) {
	for _, at := range sites {
		t.a.patchBCond(at, len(t.a.buf))
	}
}

// coldFrom starts the template's cold part here, unless it has started, the B.conds at slow its way in,
// and points them to it (TemplateBuf.Cold). The code before it must end in an unconditional branch.
func (t *tmpl) coldFrom(slow []int) {
	if t.cold == 0 {
		t.cold = len(t.a.buf)
	}
	t.patchAll(slow)
}

// pyColdFrom is coldFrom of a Python template's slow branches.
func (t *tmpl) pyColdFrom(s *pySlow) {
	if t.cold == 0 {
		t.cold = len(t.a.buf)
	}
	t.pyLand(s)
}

// A coldBlock is code outOfLine leaves for the cold part, which the branches of sites enter, and the
// Python state it is written with.
type coldBlock struct {
	sites                pySlow
	emit                 func()
	deaths, loose, check []uint16
	done                 bool
}

// outOfLine leaves emit's code, which the branches of sites enter and which ends in a branch or an
// exit, for the template's cold part (coldTail): V8's deferred code.
func (t *tmpl) outOfLine(sites pySlow, emit func()) {
	sites = pySlow{slices.Clone(sites.conds), slices.Clone(sites.cbs), slices.Clone(sites.tbs)}
	t.later = append(t.later, coldBlock{sites, emit, t.deaths, slices.Clone(t.pyLoose), slices.Clone(t.pyCheck), t.done})
}

// coldTail starts the cold part here, unless it has started, past the unconditional branch the code
// before ends in, and places in it the blocks outOfLine left, those they leave included.
func (t *tmpl) coldTail() {
	if t.cold == 0 {
		t.cold = len(t.a.buf)
	}
	for i := 0; i < len(t.later); i++ {
		c := t.later[i]
		d, l, k, done := t.deaths, t.pyLoose, t.pyCheck, t.done
		t.deaths, t.pyLoose, t.pyCheck, t.done = c.deaths, c.loose, c.check, c.done
		t.pyLand(&c.sites)
		c.emit()
		t.deaths, t.pyLoose, t.pyCheck, t.done = d, l, k, done
	}
	t.later = t.later[:0]
}

// finish ends a Python template: the blocks outOfLine left go to its cold part, past a branch to the
// next instruction when the cold part has not started.
func (t *tmpl) finish() {
	if len(t.later) > 0 {
		if t.cold == 0 {
			t.edge(EdgeToNext)
		}
		t.coldTail()
	}
	t.t.Code = t.a.buf
}

// jmpTo branches to label, code the template has placed.
func (t *tmpl) jmpTo(label int) { t.a.patchBUncond(t.a.bUncond(), label) }

// patchTo points the branches of s to label.
func (t *tmpl) patchTo(s *pySlow, label int) {
	for _, at := range s.conds {
		t.a.patchBCond(at, label)
	}
	for _, at := range s.cbs {
		t.a.patchCbz(at, label)
	}
	for _, at := range s.tbs {
		t.a.patchTbz(at, label)
	}
}

// cset is CSET X r, NE when neq else EQ: the flags of a comparison as a Boolean payload.
func cset(r byte, neq bool) uint32 {
	if neq {
		return 0x9A9F07E0 | uint32(r) // csinc xr, xzr, xzr, eq
	}
	return 0x9A9F17E0 | uint32(r) // csinc xr, xzr, xzr, ne
}

// csetCond is CSET X r, cond.
func csetCond(r, cond byte) uint32 { return 0x9A9F07E0 | uint32(cond^1)<<12 | uint32(r) }

// boolBit is the Boolean payload of "unequal" under the operator: true for !==.
func boolBit(neq bool) uint16 {
	if neq {
		return 1
	}
	return 0
}

// slot is window register r's displacement from X0.
func (t *tmpl) slot(r uint16) uint32 {
	t.a.far = t.a.far || r >= tmplMaxSlot
	return uint32(r) * 16
}

// jumpUnless leaves the B to the instruction's branch target behind cb, a CBZ or CBNZ of X9 that
// skips it.
func (t *tmpl) jumpUnless(cb uint32) { t.jumpUnlessX(cb, 9) }

// jumpUnlessX is jumpUnless of X r.
func (t *tmpl) jumpUnlessX(cb uint32, r byte) {
	t.a.emit32(cb | 2<<5 | uint32(r))
	t.edge(EdgeToTarget)
}

// handoffUnlessKind hands the instruction off unless the slot at s holds kind.
func (t *tmpl) handoffUnlessKind(s uint32, kind uint16) {
	t.ldrAbs(9, regWindow, s)
	t.a.cmpXImm(9, uint32(kind))
	past := t.a.bCond(condEQ)
	t.handoff()
	t.a.patchBCond(past, len(t.a.buf))
}

// handoffIfKind hands the instruction off when the slot at s holds kind.
func (t *tmpl) handoffIfKind(s uint32, kind uint16) {
	t.ldrAbs(9, regWindow, s)
	t.a.cmpXImm(9, uint32(kind))
	past := t.a.bCond(condNE)
	t.handoff()
	t.a.patchBCond(past, len(t.a.buf))
}

// edge leaves a B to what k names, which the linker sets.
func (t *tmpl) edge(k TemplateEdgeKind) {
	t.t.Edges = append(t.t.Edges, TemplateEdge{Off: len(t.a.buf), Kind: k})
	t.a.emit32(0x14000000)
}

// HandoffTemplate is a template that hands its instruction to the bytecode tier.
func HandoffTemplate() Template {
	var t tmpl
	t.handoff()
	t.t.Code = t.a.buf
	return t.t
}

// handoff is the exit that steps the instruction on the bytecode tier.
func (t *tmpl) handoff() {
	t.t.Exits = append(t.t.Exits, len(t.a.buf))
	if t.done {
		t.t.Done = append(t.t.Done, len(t.a.buf))
	}
	t.a.movImm64Full(0, 0)
	t.a.ret()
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

// copy16 copies the 16-byte slot at [base+from] to the window slot at to.
func (t *tmpl) copy16(base byte, from, to uint32) {
	t.a.emit32(0x3DC00000 | from/16<<10 | uint32(base)<<5)    // ldr q0, [base, from]
	t.a.emit32(0x3D800000 | to/16<<10 | uint32(regWindow)<<5) // str q0, [x0, to]
}

// loadConst copies the constant at pool displacement from to window displacement to: past a load's
// scaled 12-bit offset, through its address.
func (t *tmpl) loadConst(from, to uint32) {
	if from/16 <= 0xFFF {
		t.copy16(regConsts, from, to)
		return
	}
	t.a.movImm64(9, uint64(from))
	t.a.addX(9, 9, regConsts)
	t.a.emit32(0x3DC00000 | 9<<5)                             // ldr q0, [x9]
	t.a.emit32(0x3D800000 | to/16<<10 | uint32(regWindow)<<5) // str q0, [x0, to]
}

// strX stores X r to window displacement d.
func (t *tmpl) strX(r byte, d uint32) { t.a.emit32(0xF9000000 | d/8<<10 | regWindow<<5 | uint32(r)) }

func (t *tmpl) storeKind(s uint32, kind uint16) {
	t.a.movz(9, kind, 0)
	t.strX(9, s)
}

// call calls hand-written kernel k with ops (jitcore.HandKernel) in X9, its return address in X17:
// the kernel returns to the B over the handoff when it has finished the instruction, and to the handoff
// otherwise. X30 is left alone: a kernel is a Go symbol, and Go's unwinder takes a leaf's caller from
// X30, which must still name the code that entered the native code.
func (t *tmpl) call(k jitcore.HandKernel, ops uint64) {
	ok := t.enter(k, ops)
	if k == jitcore.HandCall || k == jitcore.HandCallSpread || k == jitcore.HandConstruct || k == jitcore.HandSuperCall ||
		k == jitcore.HandSuperCallSpread {
		t.t.Resume = ok // the B the callee's return stub comes back to
	}
	t.handoff()
	t.a.patchBUncond(ok, len(t.a.buf))
}

// callLanding is call for a property read, whose kernel may call a getter: the getter returns to a
// landing past the handoff (jitcore.GetterLanding from where the kernel returns), which takes its
// result from the out slot into slot dst.
func (t *tmpl) callLanding(k jitcore.HandKernel, ops uint64, dst uint16) {
	ok := t.enter(k, ops)
	t.handoff()
	t.outSlotTo(dst)
	t.a.patchBUncond(ok, len(t.a.buf))
}

// getPropCall is callLanding and fwdTail for GETPROP, with jitcore.KeyX0: its kernel's data reads
// return to a store of R14 and R15 that skips the reload.
func (t *tmpl) getPropCall(a, b, c, d uint16) {
	t.callLanding(jitcore.GetPropKernel(d), jitcore.PropOps(a, b, c, d|jitcore.KeyX0), a)
	slow := t.a.bUncond()
	at := t.slot(a)
	if at <= 504 {
		t.a.emit32(0xA9000000 | at/8<<15 | 15<<10 | uint32(regWindow)<<5 | 14) // stp x14, x15, [x0, a]
	} else {
		t.a.emit32(0xF9000000 | at/8<<10 | uint32(regWindow)<<5 | 14)              // str x14, [x0, a kind]
		t.a.emit32(0xF9000000 | (at+payloadOff)/8<<10 | uint32(regWindow)<<5 | 15) // str x15, [x0, a payload]
	}
	if !t.ftail {
		t.a.patchBUncond(slow, len(t.a.buf))
		return
	}
	t.a.emit32(0xAA0003E0 | 14<<16 | regFwdKind)    // mov x5, x14
	t.a.emit32(0xAA0003E0 | 15<<16 | regFwdPayload) // mov x6, x15
	done := t.a.bUncond()
	t.a.patchBUncond(slow, len(t.a.buf))
	t.fwdTail(a)
	t.a.patchBUncond(done, len(t.a.buf))
}

// enter jumps to kernel k with ops, X17 the B it returns to, whose offset enter returns: a B its
// placement sets, or through the kernel table when t is indirect.
func (t *tmpl) enter(k jitcore.HandKernel, ops uint64) int {
	t.a.movImm64(9, ops)
	return t.jumpKernel(k)
}

// jumpKernel is enter with no ops.
func (t *tmpl) jumpKernel(k jitcore.HandKernel) int {
	if !t.indirect {
		t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
		t.kernels = append(t.kernels, KernelRef{At: t.kbase + int32(len(t.a.buf)), K: k})
		t.a.emit32(0x14000000) // b the kernel
		return t.a.bUncond()
	}
	t.ldrAbs(16, regArena, uint32(mem.HdrJitCore))
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(k)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	return t.a.bUncond()
}

// callFn calls the function in slot base+1 with this in slot base and the argc slots after it, its
// result into slot dst, which it leaves in the forward registers.
func (t *tmpl) callFn(dst, base, argc uint16) {
	t.callVia(jitcore.HandCall, dst, base, argc)
}

// callVia is callFn by kernel k: HandCall, or HandCallSpread, whose arguments are the elements of the
// array in slot base+2 and which has no cache. With a cache the callee's return comes back to the code
// after the jump to it, and the miss path, the kernel's call, is in the cold part.
func (t *tmpl) callVia(k jitcore.HandKernel, dst, base, argc uint16) {
	t.t.Edges = append(t.t.Edges, TemplateEdge{Off: len(t.a.buf), Kind: EdgeSite})
	t.a.movz(14, 0, 0)
	t.a.movk(14, 0, 1)
	t.a.movk(14, dst, 2)
	site := t.callSite
	if k != jitcore.HandCall {
		site = 0
	}
	t.a.movz(15, uint16(site), 0) // x15: the cache (0: none)
	if site == 0 {
		ok := t.enter(k, jitcore.Ops(dst, base, argc, 0))
		t.t.Resume = ok // the B the callee's return stub comes back to
		t.callStep(dst)
		t.a.patchBUncond(ok, len(t.a.buf))
		t.callResult(dst)
		return
	}
	t.a.movk(15, uint16(site>>16), 1)
	miss, adr := t.siteJump(base)
	// The callee's return comes back here, and so does the miss path's, in the cold part.
	resume := len(t.a.buf)
	t.t.Resume = resume
	t.callResult(dst)
	t.outOfLine(miss, func() {
		t.a.patchAdr(adr, len(t.a.buf))
		ok := t.enter(k, jitcore.Ops(dst, base, argc, 0))
		t.callStep(dst)
		t.a.patchBUncond(ok, len(t.a.buf))
		t.jmpTo(resume)
	})
}

// callStep is the handoff of a call.
func (t *tmpl) callStep(dst uint16) {
	t.handoff()
	if t.ftail {
		// The step of a handoff puts the result in slot dst: it comes back to the result's reload
		// into the forward registers, and on to the next instruction.
		t.fwdTail(dst)
		t.edge(EdgeToNext)
	}
}

// callResult is where a call's result comes back: the out slot to slot dst through the forward
// registers.
func (t *tmpl) callResult(dst uint16) {
	t.ldrAbs(9, regArena, uint32(mem.HdrStackSP))
	t.a.addX(9, 9, regArena)
	t.ldpFwd(9, mem.FrameHeaderSize)
	t.stpFwd(t.slot(dst))
	t.fwdOut = true
}

// siteJump enters a callee the call's cache (X15) names, a JavaScript function whose object's flags
// carry its flat id, at its site entry (codegen's SiteEntry), with X3 the this slot, X6 its table
// entry and X17 the miss path the call kernel takes. It returns the branches to that path and the ADR
// of X17, for the caller to point at it.
func (t *tmpl) siteJump(base uint16) (miss pySlow, adr int) {
	fn := t.slot(base + 1)
	t.ldrAbs(7, regWindow, fn)
	t.a.cmpXImm(7, value.KindFunction)
	miss.conds = []int{t.a.bCond(condNE)}
	t.ldrAbs(4, regWindow, fn+8)
	t.a.emit32(0x8B204000 | 4<<16 | regArena<<5 | 4)                      // add x4, x1, w4, uxtw: its object
	t.a.ldrW(5, 4, mem.CellHeaderSize+value.ObjFlagsOff)                  // ldr w5, [x4, flags]
	t.a.emit32(0x53000000 | value.ObjFuncIDShift<<16 | 31<<10 | 5<<5 | 5) // lsr w5, w5, the id's shift: the id plus one
	t.a.ldrRegW(7, regArena, 15)
	t.a.emit32(0x6B00001F | 7<<16 | 5<<5) // cmp w5, w7
	miss.conds = append(miss.conds, t.a.bCond(condNE))
	t.a.ldrW(6, regArena, mem.HdrFnTable)
	t.a.addX(6, regArena, 6)
	t.a.emit32(0x8B000000 | 5<<16 | mem.FnTabEntryShift<<10 | 6<<5 | 6) // add x6, x6, x5, lsl #FnTabEntryShift
	t.a.emit32(0xD1000000 | mem.FnTabEntrySize<<10 | 6<<5 | 6)          // sub x6, x6, #FnTabEntrySize: its entry
	if s := t.slot(base); s < 1<<12 {
		t.a.emit32(0x91000000 | s<<10 | regWindow<<5 | 3) // add x3, x0, the this slot
	} else {
		t.a.movImm64(3, uint64(s))
		t.a.addX(3, regWindow, 3)
	}
	adr = len(t.a.buf)
	t.a.emit32(0x10000000 | 17) // adr x17, the miss path
	t.a.ldrX(16, 6, mem.FnTabSiteOff)
	t.a.emit32(0xD61F0000 | 16<<5) // br x16
	return miss, adr
}

// outSlotTo copies the out slot (mem.OutSlot(0)), where a call's result comes back, to slot dst.
func (t *tmpl) outSlotTo(dst uint16) {
	t.ldrAbs(9, regArena, uint32(mem.HdrStackSP))
	t.a.addX(9, 9, regArena)
	t.a.emit32(0x3CC00000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // ldur q0, [x9, frameHeaderSize]
	t.a.emit32(0x3D800000 | t.slot(dst)/16<<10 | regWindow<<5)      // str q0, [x0, dst]
}

// construct constructs the function in slot base+1 with the argc slots after it, its result into slot
// dst: the object the constructor returned, else the instance in slot base (a JavaScript constructor's
// this, which its kernel put there; a builtin's kernel returns its object). A promise executor returns
// to the landing past the handoff (jitcore.ConstructLanding), which takes the instance whatever the
// executor returned.
func (t *tmpl) construct(dst, base, argc uint16) {
	ok := t.enter(jitcore.HandConstruct, jitcore.Ops(dst, base, argc, 0))
	t.t.Resume = ok
	t.handoff()
	t.copy16(regWindow, t.slot(base), t.slot(dst))
	landed := t.a.bUncond()
	t.a.patchBUncond(ok, len(t.a.buf))
	t.ldrAbs(9, regArena, uint32(mem.HdrStackSP))
	t.a.addX(9, 9, regArena)
	t.a.emit32(0xF8400000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5 | 10) // ldur x10, [x9, frameHeaderSize]
	t.a.emit32(0xD1000000 | value.KindObject<<10 | 10<<5 | 10)           // sub x10, x10, #KindObject
	t.a.cmpXImm(10, value.KindFunction-value.KindObject)                 // an object or a function, adjacent kinds
	instance := t.a.bCond(condHI)
	t.a.emit32(0x3CC00000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // ldur q0, [x9, frameHeaderSize]
	t.a.emit32(0x3D800000 | t.slot(dst)/16<<10 | regWindow<<5)      // str q0, [x0, dst]
	end := t.a.bUncond()
	t.a.patchBCond(instance, len(t.a.buf))
	t.copy16(regWindow, t.slot(base), t.slot(dst))
	t.a.patchBUncond(end, len(t.a.buf))
	t.a.patchBUncond(landed, len(t.a.buf))
}

// superBind is super()'s resume: an object the super-constructor returned is the instance, else the
// one in slot a; this is bound to it, and slot a holds it.
func (t *tmpl) superBind(a, this uint16) {
	t.ldrAbs(9, regArena, uint32(mem.HdrStackSP))
	t.a.addX(9, 9, regArena)
	t.a.emit32(0xF8400000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5 | 10) // ldur x10, [x9, frameHeaderSize]
	t.a.emit32(0xD1000000 | value.KindObject<<10 | 10<<5 | 10)           // sub x10, x10, #KindObject
	t.a.cmpXImm(10, value.KindFunction-value.KindObject)                 // an object or a function, adjacent kinds
	keep := t.a.bCond(condHI)
	t.a.emit32(0x3CC00000 | uint32(mem.FrameHeaderSize)<<12 | 9<<5) // ldur q0, [x9, frameHeaderSize]
	t.a.emit32(0x3D800000 | t.slot(a)/16<<10 | regWindow<<5)        // str q0, [x0, a]
	t.a.patchBCond(keep, len(t.a.buf))
	t.copy16(regWindow, t.slot(a), t.slot(this))
}

// ldrConstRef loads constant k's payload's low word, a cell's ref, into W r.
func (t *tmpl) ldrConstRef(r byte, k uint32) {
	d := k*16 + payloadOff
	if d/4 <= 0xFFF {
		t.a.emit32(0xB9400000 | d/4<<10 | regConsts<<5 | uint32(r)) // ldr wr, [x2, d]
		return
	}
	t.a.movImm64(r, uint64(d))
	t.a.ldrRegW(r, regConsts, r)
}

// ldrAbs loads the word at [X n + d] into X r.
func (t *tmpl) ldrAbs(r, n byte, d uint32) {
	t.a.emit32(0xF9400000 | d/8<<10 | uint32(n)<<5 | uint32(r))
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
// kernel (jitcore.HandConcatTemplate), the indices packed 16 bits each in X3 and X4. False past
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
	t.a.movImm64(3, packed[0])
	t.a.movImm64(4, packed[1])
	t.call(jitcore.HandConcatTemplate, jitcore.Ops(dst, 0, base, uint8(len(segs)-1)))
	t.t.Code = t.a.buf
	return t.t, !t.a.far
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
		t.handoffUnlessKind(t.slot(b.Context-1), value.KindContext)
	}
	word := uint64(total)
	if b.Lazy {
		word |= 1 << 31
	}
	t.a.movImm64(12, word)
	sel := uint8(0)
	if b.Async {
		sel = 1
	}
	t.call(jitcore.HandMakeFunc, jitcore.Ops(a, uint16(b.Flat), uint16(b.Flat>>16), sel))
	if b.Context != 0 {
		// X9: the birth. The FuncCell keeps the context.
		t.a.addX(10, 9, regArena)
		t.ldrWAt(11, regWindow, t.slot(b.Context-1)+payloadOff)
		t.strWAt(11, 10, birthObjTotal+mem.CellHeaderSize+value.FuncUpvalsOff)
	}
	if len(b.Captures) == 0 {
		t.t.Code = t.a.buf
		return t.t, !t.a.far
	}
	// X9: the birth; X10 its address. The upvalue array after the FuncCell, and the FuncCell's ref to it.
	up := uint32(birthObjTotal + birthCellTotal)
	t.a.addX(10, 9, regArena)
	t.a.movImm64(11, uint64(value.TagUpvals)|uint64(len(b.Captures))<<16|uint64(upTotal)<<32) // the box count in Aux
	t.strAt(11, 10, up)
	t.a.movImm64(12, uint64(up))
	t.a.addX(11, 9, 12)
	t.strWAt(11, 10, birthObjTotal+mem.CellHeaderSize+value.FuncUpvalsOff)
	box := up + upTotal
	parent := false
	for i, c := range b.Captures {
		switch {
		case c.ByValue:
			// A box of its own holding the register's value.
			t.a.movImm64(11, uint64(value.TagValueBox)|uint64(birthBoxTotal)<<32)
			t.strAt(11, 10, box)
			// X13 keeps the running function's upvalue array for a transitive capture after this one.
			t.ldrAbs(11, regWindow, t.slot(c.Index))
			t.ldrAbs(12, regWindow, t.slot(c.Index)+payloadOff)
			t.strAt(11, 10, box+mem.CellHeaderSize)
			t.strAt(12, 10, box+mem.CellHeaderSize+8)
			t.a.movImm64(12, uint64(box))
			t.a.addX(11, 9, 12)
			box += birthBoxTotal
		case c.FromParentLocal:
			t.ldrWAt(11, regWindow, t.slot(c.Index)+payloadOff) // the box in the register
		default:
			if !parent {
				// The running function's upvalue array: its object, its FuncCell, the array.
				t.ldrWAt(13, regWindow, t.slot(b.FnObj)+payloadOff)
				t.a.addX(13, 13, regArena)
				t.ldrWAt(13, 13, mem.CellHeaderSize+value.ObjInternalOff)
				t.a.addX(13, 13, regArena)
				t.ldrWAt(13, 13, mem.CellHeaderSize+value.FuncUpvalsOff)
				t.a.addX(13, 13, regArena)
				parent = true
			}
			t.ldrWAt(11, 13, mem.CellHeaderSize+4*uint32(c.Index))
		}
		if i%2 == 0 && i == len(b.Captures)-1 {
			// The last of an odd count: as a word, which zeroes the padding slot the collector reads.
			t.strAt(11, 10, up+mem.CellHeaderSize+4*uint32(i))
		} else {
			t.strWAt(11, 10, up+mem.CellHeaderSize+4*uint32(i))
		}
	}
	t.t.Code = t.a.buf
	return t.t, !t.a.far
}

// strAt stores X r at [X n + d], d a multiple of 8.
func (t *tmpl) strAt(r, n byte, d uint32) {
	t.a.far = t.a.far || d/8 > 0xFFF
	t.a.emit32(0xF9000000 | d/8<<10 | uint32(n)<<5 | uint32(r))
}

// strWAt stores W r at [X n + d], d a multiple of 4.
func (t *tmpl) strWAt(r, n byte, d uint32) {
	t.a.far = t.a.far || d/4 > 0xFFF
	t.a.emit32(0xB9000000 | d/4<<10 | uint32(n)<<5 | uint32(r))
}

// ldrWAt loads W r from [X n + d], d a multiple of 4.
func (t *tmpl) ldrWAt(r, n byte, d uint32) {
	t.a.far = t.a.far || d/4 > 0xFFF
	t.a.emit32(0xB9400000 | d/4<<10 | uint32(n)<<5 | uint32(r))
}

// EmitSwitch is the template of a chain of case tests: each small integer of values loaded into slot
// temp in turn and compared with slot disc by ===, the chain jumping where the first equal one's test
// jumps. A Number disc is turned to an int32 once, then compared with each value as an immediate, or
// looked up in a jump table when the values are dense; any other kind equals none of them. temp is
// left what the chain leaves it: the equal value, or the last one when none is equal. The edges are
// the one taken when none is equal, then one per value in order. False when a slot is past what it
// encodes.
func EmitSwitch(disc, temp uint16, values []int16) (Template, bool) {
	var t tmpl
	return t.switchChain(disc, temp, values)
}

// A caseBranch is a B.cond, a CBNZ or a B of a switch template at offset at, to case i's edge, or to
// the code for none equal when i is -1.
type caseBranch struct {
	at, i int
	form  byte // 'c' a B.cond, 'z' a CBNZ, 'b' a B
}

func (t *tmpl) caseBranch(at, i int, form byte) { t.sw = append(t.sw, caseBranch{at, i, form}) }

// patchCases points the branches to case i (-1 none equal) to here.
func (t *tmpl) patchCases(i int) {
	for _, b := range t.sw {
		if b.i != i {
			continue
		}
		switch b.form {
		case 'c':
			t.a.patchBCond(b.at, len(t.a.buf))
		case 'z':
			t.a.patchCbz(b.at, len(t.a.buf))
		default:
			t.a.patchBUncond(b.at, len(t.a.buf))
		}
	}
}

// switchChain is EmitSwitch into t, which is empty.
func (t *tmpl) switchChain(disc, temp uint16, values []int16) (Template, bool) {
	t.ldrAbs(9, regWindow, t.slot(disc))
	t.caseBranch(len(t.a.buf), -1, 'z')
	t.a.emit32(0xB5000000 | 9)                                              // cbnz x9: not a Number
	t.a.emit32(0xFD400000 | (t.slot(disc)+payloadOff)/8<<10 | regWindow<<5) // ldr d0, [x0, disc payload]
	t.a.emit32(0x1E78000A)                                                  // fcvtzs w10, d0
	t.a.emit32(0x1E620141)                                                  // scvtf d1, w10
	t.a.emit32(0x1E612000)                                                  // fcmp d0, d1
	t.caseBranch(t.a.bCond(condNE), -1, 'c')                                // not an int32, or NaN
	// From here W10 is disc's value, and the equal case's value when there is one.
	t.strX(31, t.slot(temp))                                                    // kind Number is 0
	t.a.emit32(0xFD000000 | (t.slot(temp)+payloadOff)/8<<10 | regWindow<<5 | 1) // str d1, [x0, temp payload]
	if lo, hi, ok := switchSpan(values); ok {
		t.a.movImm64(11, uint64(uint32(-lo)))
		t.a.emit32(0x0B0B014B)                     // add w11, w10, w11: the value less lo
		t.a.emit32(0x7100017F | uint32(hi-lo)<<10) // cmp w11, #(hi-lo)
		t.caseBranch(t.a.bCond(condHI), -1, 'c')
		t.a.emit32(0x1000006C) // adr x12, the table three instructions on
		t.a.emit32(0x8B0B098C) // add x12, x12, x11, lsl #2
		t.a.emit32(0xD61F0180) // br x12
		for v := lo; v <= hi; v++ {
			t.caseBranch(t.a.bUncond(), firstValue(values, v), 'b')
		}
	} else {
		for i, v := range values {
			switch {
			case v >= 0 && v <= 0xFFF:
				t.a.emit32(0x7100015F | uint32(v)<<10) // cmp w10, #v
			case v < 0 && v >= -0xFFF:
				t.a.emit32(0x3100015F | uint32(-v)<<10) // cmn w10, #-v
			default:
				t.a.movImm64(11, uint64(uint32(int32(v))))
				t.a.emit32(0x6B0B015F) // cmp w10, w11
			}
			t.caseBranch(t.a.bCond(condEQ), i, 'c')
		}
	}
	t.patchCases(-1)
	t.strX(31, t.slot(temp))
	t.a.movImm64(9, math.Float64bits(float64(values[len(values)-1])))
	t.strX(9, t.slot(temp)+payloadOff)
	t.edge(EdgeToNext)
	for i := range values {
		t.patchCases(i)
		t.edge(EdgeToTarget)
	}
	if t.a.far || len(t.a.buf) >= 1<<20 {
		return Template{}, false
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
	b.t.pyCalls, b.t.pySpecialName, b.t.pyName = false, 0, 0
	b.t.a.far = false
	b.t.sw = b.t.sw[:0]
	b.t.fin, b.t.fbool, b.t.ftail = 0, false, false
	b.t.fwdOut, b.t.fwdBool, b.t.reload = false, false, 0
	b.t.cold, b.t.coldRefs, b.t.later, b.t.done = 0, b.t.coldRefs[:0], b.t.later[:0], false
	return &b.t
}

// Cold is where the last template's cold part starts, 0 when it has none, and the B.conds that jump
// to it: the linker may place the part, the code from there to the template's end, apart from the
// rest, out of the way of the code the instructions run (docs/84). The code before the part ends in
// an unconditional branch, so nothing falls into it; the part's end goes on to the next instruction.
func (b *TemplateBuf) Cold() (int, []int) {
	t := &b.t
	if t.cold == 0 {
		return 0, nil
	}
	t.coldRefs = t.coldRefs[:0]
	for _, at := range t.a.rel {
		if target := BranchTarget(t.a.buf, at); (at < t.cold) != (target < t.cold) && !slices.Contains(t.coldRefs, at) {
			t.coldRefs = append(t.coldRefs, at)
		}
	}
	return t.cold, t.coldRefs
}

// SetIndirect has b's templates enter kernels through the kernel table (on) or by a B their
// placement sets (off, the default).
func (b *TemplateBuf) SetIndirect(on bool) { b.t.indirect = on }

// SetInline has b's Python templates count inline (on) or in the shared kernels (off, the default).
func (b *TemplateBuf) SetInline(on bool) { b.t.inline = on }

// shared reports whether t calls the shared Python kernels: entered directly and not inline.
func (t *tmpl) shared() bool { return !t.indirect && !t.inline }

// SetIC gives b's property templates (GETPROP, SETPROP) the inline cache entry whose base is entry, its
// fields past a cell header from there; 0, the default, is the name's entry in the per-name cell.
func (b *TemplateBuf) SetIC(entry uint32) { b.t.ic = entry }

// SetCallSite gives b's next CALL template the cache of its callee at arena offset site (amd64's).
func (b *TemplateBuf) SetCallSite(site uint32) { b.t.callSite = site }

// SetShapes has b's property templates read and write a shaped receiver's entry through the shape
// ways of their inline cache entry, ahead of the rest (on), or not at all (off, the default).
func (b *TemplateBuf) SetShapes(on bool) { b.t.shapes = on }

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
