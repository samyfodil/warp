//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// PyTemplate is a Python op's template for operands x, y and z that also lets go of deaths, the
// temporaries the interpreter releases after the instruction (rc.go tempDeaths), as the interpreter's
// loop does; false for an op with no Python template, which the linker hands off.
func (b *TemplateBuf) PyTemplate(op bytecode.Op, x, y, z uint16, deaths []uint16) (Template, bool) {
	return b.pyTemplate(op, x, y, z, deaths, 0, 0, false)
}

// PySubscrTemplate is PyTemplate for subscript, store or membership test instruction pc whose cache
// entry (value.PyICSubscrBase) sits at site, 0 for none: an instance of the dict subclass the entry
// names is answered through its base dict, and one whose class's plan names a __getitem__ or a
// __setitem__ calls it in machine code.
func (b *TemplateBuf) PySubscrTemplate(op bytecode.Op, x, y, z uint16, deaths []uint16, site, pc uint32) (Template, bool) {
	return b.pyTemplate(op, x, y, z, deaths, site, pc, op == bytecode.OpPyGetItem || op == bytecode.OpPySetItem)
}

// PyForIterTemplate is PyTemplate for for-loop step instruction pc, whose iterator may be a generator
// machine code resumes (pyForIterGen).
func (b *TemplateBuf) PyForIterTemplate(x, y, z uint16, deaths []uint16, pc uint32) (Template, bool) {
	return b.pyTemplate(bytecode.OpPyForIter, x, y, z, deaths, 0, pc, false)
}

func (b *TemplateBuf) pyTemplate(op bytecode.Op, x, y, z uint16, deaths []uint16, site, pc uint32, calls bool) (Template, bool) {
	t := b.reset()
	t.pySite = site
	t.pyCalls, t.pyPC = calls, pc
	t.deaths = deaths
	t.owe = pyOwes(op)
	ok := t.py(op, x, y, z)
	t.deaths = nil
	if !ok {
		return Template{}, false
	}
	t.finish()
	return t.t, true
}

// py is a Python op's template, false for an op with none. A template runs what the interpreter's
// step does (vm.go) for the operands it covers: small ints, floats, and the kinds whose truth needs no
// call; anything else hands off. It writes a result only over an uncounted value
// (model.UncountedKinds), and lets go of its deaths only when they hold uncounted values, so its
// writes keep the reference counts as the interpreter's slot writes do; every handoff comes before
// its first write.
func (t *tmpl) py(op bytecode.Op, a, b, c uint16) bool {
	_, t.pyInPlace = bytecode.PyInPlaceBinary[op]
	switch op {
	case bytecode.OpPyInPlaceAdd, bytecode.OpPyInPlaceSub, bytecode.OpPyInPlaceMul, bytecode.OpPyInPlaceTrueDiv,
		bytecode.OpPyInPlaceFloorDiv, bytecode.OpPyInPlaceMod, bytecode.OpPyInPlaceAnd, bytecode.OpPyInPlaceOr,
		bytecode.OpPyInPlaceXor, bytecode.OpPyInPlaceLShift, bytecode.OpPyInPlaceRShift, bytecode.OpPyInPlacePow:
		// An int or a float has no in-place method: += is + (inPlace), &= is &.
		op = bytecode.PyInPlaceBinary[op]
	}
	switch op {
	case bytecode.OpPyAdd, bytecode.OpPySub, bytecode.OpPyMul, bytecode.OpPyTrueDiv:
		t.pyArith(op, a, b, c)
	case bytecode.OpPyFloorDiv, bytecode.OpPyMod:
		t.pyDivMod(op == bytecode.OpPyMod, a, b, c)
	case bytecode.OpPyPow:
		t.pyPow(a, b, c)
	case bytecode.OpPyAnd, bytecode.OpPyOr, bytecode.OpPyXor, bytecode.OpPyLShift, bytecode.OpPyRShift:
		t.pyBits(op, a, b, c)
	case bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt, bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe:
		t.pyCompare(op, a, b, c)
	case bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse:
		t.pyJumpIf(op == bytecode.OpPyJumpIfTrue, b)
	case bytecode.OpPyNot:
		t.pyNot(a, b)
	case bytecode.OpPyNeg, bytecode.OpPyPos, bytecode.OpPyInvert:
		t.pyUnary(op, a, b)
	case bytecode.OpPyGetItem:
		t.pyGetItem(a, b, c)
	case bytecode.OpPySetItem:
		t.pySetItem(a, b, c)
	case bytecode.OpPyIs:
		t.pyIs(a, b, c)
	case bytecode.OpPyContains:
		t.pyContains(a, b, c)
	case bytecode.OpPyListAppend:
		t.pyListAppend(a, b)
	case bytecode.OpPySetAdd:
		t.pyKernelOp(jitcore.GenPySetAdd, a, b)
	case bytecode.OpPyListExtend:
		t.pyKernelOp(jitcore.GenPyListExtend, a, b)
	case bytecode.OpPyDictMerge:
		t.pyKernelOp(jitcore.GenPyDictMerge, a, b)
	case bytecode.OpPyBuildSet:
		t.pyBuildSet(a, b, c)
	case bytecode.OpPyUnpack:
		if c < 2 || c > 6 {
			return false
		}
		t.pyUnpack(a, b, c)
	case bytecode.OpPyGetIter:
		return t.pyGetIter(a, b)
	case bytecode.OpPyBuildTuple:
		return t.pyBuildTuple(a, b, c)
	case bytecode.OpPyBuildList:
		return t.pyBuildList(a, b, c)
	case bytecode.OpPyForIter:
		t.pyForIter(b, c)
	case bytecode.OpSetBox:
		t.pySetBox(a, b)
	case bytecode.OpPyBuildDict:
		t.pyBuildDict(a, b, c)
	case bytecode.OpPyExcMatch:
		t.pyExcMatch(a, b, c)
	case bytecode.OpPySetSlice:
		t.pySetSlice(a, b, c)
	case bytecode.OpPyGetSlice:
		t.pyGetSlice(a, b, c)
	case bytecode.OpPyCheckBound:
		// An unbound local is kind 0: the handoff raises the UnboundLocalError.
		var slow []int
		t.pyDeathsCheck(&slow)
		t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a], 0
		t.a.u32(slot(a))
		t.a.emit(0)
		if len(t.deaths) == 0 {
			t.a.emit(0x75, jitcore.HandoffLen) // jne past the handoff
			t.handoff()
			break
		}
		slow = append(slow, t.a.jLongCond(0x84))
		t.pyRelease()
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.patchAll(slow)
		t.handoff()
	case bytecode.OpNop, bytecode.OpJump:
		// Only the deaths: JS's template does the rest when nothing dies.
		var slow []int
		t.pyDeathsCheck(&slow)
		t.pyRelease()
		t.a.emit(0xE9) // jmp rel32
		if op == bytecode.OpJump {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.patchAll(slow)
		t.handoff()
	case bytecode.OpMov, bytecode.OpLoadConst:
		return t.pyMove(a, b, op == bytecode.OpLoadConst)
	default:
		return false
	}
	return true
}

// pyOwes reports whether op's template may leave its deaths to Go past its writes (tmpl.owe): not a
// branch's or a loop step's, past whose writes the code goes on at one of two instructions. A jump's
// owed exit goes on at its target.
func pyOwes(op bytecode.Op) bool {
	switch op {
	case bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse, bytecode.OpPyForIter:
		return false
	}
	return true
}

// pyDeathsCheck joins slow unless letting go of each death leaves what it holds alive, as the
// interpreter's loop lets go of it. A death the template finds uncounted itself (tested), or one that
// holds an uncounted value or an immortal object, is just unbound; any other (pyLoose) is counted one
// fewer, which needs a count above the counted deaths, in case they are all one object. A template
// that lets go of a reference of its own checks it with pyDecRefCheck, whose bound counts the deaths
// too, so neither count reaches zero whichever of them are the same object.
func (t *tmpl) pyDeathsCheck(slow *[]int, tested ...uint16) {
	t.pyLoose = t.pyLoose[:0]
	for _, r := range t.deaths {
		if !slices.Contains(tested, r) {
			t.pyLoose = append(t.pyLoose, r)
		}
	}
	if t.owe {
		t.pyCheck = append(t.pyCheck[:0], t.pyLoose...)
		return
	}
	for _, r := range t.pyLoose {
		t.pyDeathAlive(r, 1+len(t.pyLoose), slow)
	}
}

// pyDeathsCheckKept is pyDeathsCheck for a template that counts slot kept's value one more before the
// deaths are let go, a store: that death is not checked, any other needs a count above the others.
func (t *tmpl) pyDeathsCheckKept(slow *[]int, kept uint16) {
	t.pyLoose = append(t.pyLoose[:0], t.deaths...)
	t.pyCheck = t.pyCheck[:0]
	for _, r := range t.pyLoose {
		if r != kept {
			t.pyCheck = append(t.pyCheck, r)
		}
	}
	if t.owe {
		return
	}
	for _, r := range t.pyCheck {
		t.pyDeathAlive(r, 1+len(t.pyCheck), slow)
	}
}

// pyDeathAlive is pyAlive of death r with bound n, in the shared kernel jitcore.HandPyDeathAlive when t
// enters kernels directly. It uses R11 to R13.
func (t *tmpl) pyDeathAlive(r uint16, n int, slow *[]int) {
	if t.shared() {
		t.a.emit(0x41, 0xBC) // mov r12d, slot r
		t.a.u32(slot(r))
		t.a.emit(0x41, 0xBD) // mov r13d, n*pyRCOne
		t.a.u32(uint32(n) * pyRCOne)
		t.pyCallStub(jitcore.HandPyDeathAlive)
		*slow = append(*slow, t.a.jLongCond(0x85))
		return
	}
	t.pyLoadReg(12, slot(r))
	t.pyLoadReg(13, slot(r)+payloadOff)
	t.pyAlive(12, 13, 11, n, slow)
}

// pyUncounted joins slow unless the kind in RAX is one of model.UncountedKinds.
func (t *tmpl) pyUncounted(slow *[]int) {
	t.pyUncountedReg(pcRAX, slow)
}

// pyUncountedReg joins slow unless the kind in register r is one of model.UncountedKinds (the kind
// table's model.KindUncounted).
func (t *tmpl) pyUncountedReg(r byte, slow *[]int) {
	t.pyArenaMem(false, []byte{0xF6}, 0, pcRSI, r, mem.HdrPyCounted) // test byte [rsi+r+table], KindUncounted
	t.a.emit(model.KindUncounted)
	*slow = append(*slow, t.a.jLongCond(0x84))
}

// pyRelease lets go of the deaths as the interpreter's loop does: each slot unbound, a counted death's
// object counted one fewer (pyDeathsCheck found that leaves it alive). A template that owes checks
// them here, past its writes, and leaves them all to Go at an owed exit unless each stays alive
// through the releases of its object (pyAliveAmong). It uses RAX, RCX and R10 to R13.
func (t *tmpl) pyRelease() {
	if len(t.deaths) == 0 {
		return
	}
	var owed []int
	if t.owe {
		for i, r := range t.pyCheck {
			t.pyLoadReg(12, slot(r))
			t.pyLoadReg(13, slot(r)+payloadOff)
			t.pyAliveAmong(12, 13, 11, slices.Delete(slices.Clone(t.pyCheck), i, i+1), &owed)
		}
	}
	if len(t.pyLoose) == 0 {
		t.a.emit(0x31, 0xC0) // xor eax, eax
		for _, r := range t.deaths {
			t.pyStoreReg(0, slot(r))
			t.pyStoreReg(0, slot(r)+payloadOff)
		}
	} else {
		for _, r := range t.deaths {
			if slices.Contains(t.pyLoose, r) && t.shared() {
				t.a.emit(0x41, 0xBC) // mov r12d, slot r
				t.a.u32(slot(r))
				t.pyCallStub(jitcore.HandPyDeathRelease)
				continue
			}
			if slices.Contains(t.pyLoose, r) {
				t.pyLoadReg(12, slot(r))
				t.pyLoadReg(13, slot(r)+payloadOff)
				t.pyDecRef(12, 13, 11)
			}
			t.storeImm(slot(r), 0)
			t.storeImm(slot(r)+payloadOff, 0)
		}
	}
	t.pyOwed(owed)
}

// pyOwed places the owed exit the rel32s at sites take in the cold part: the deaths let go of one by
// one, coming back here, when the template owes.
func (t *tmpl) pyOwed(sites []int) {
	if len(sites) == 0 {
		return
	}
	back := t.a.label()
	if !t.owe {
		t.outOfLine(sites, t.owed)
		return
	}
	t.outOfLine(sites, func() {
		t.pyDeathsOneByOne()
		t.jmpTo(back)
	})
}

// pyDeathsOneByOne lets go of the deaths one at a time, each unbound as it goes, a counted one whose
// count would reach zero freed in jitcore's PyDrop: the deaths pyRelease's checks left to Go, each
// seeing what the ones before it did. Any other death that would die, and one the kernel declines,
// leave it and the rest to the owed exit that follows, which lets go of the slots still bound. It
// uses RAX, RBX, RCX, R8 and R10 to R13.
func (t *tmpl) pyDeathsOneByOne() {
	var owed []int
	for _, r := range t.deaths {
		if slices.Contains(t.pyLoose, r) {
			t.pyLoadReg(3, slot(r))
			t.pyLoadReg(8, slot(r)+payloadOff)
			var last []int
			t.pyAliveDecRef(3, 8, 11, 2, &last)
			released := t.pyJmp()
			t.patchAll(last)
			t.a.emit(0x48, 0x89, 0xD8) // mov rax, rbx
			var hit []int
			for _, kind := range pyDropKinds {
				t.a.emit(0x48, 0x3D) // cmp rax, kind
				t.a.u32(uint32(kind))
				hit = append(hit, t.a.jLongCond(0x84))
			}
			owed = append(owed, t.pyJmp())
			t.patchAll(hit)
			t.pyKernelCall(jitcore.GenPyDrop, &owed, [][2]byte{{pcRBX, pcR8}}, nil, t.owed)
			t.a.patchRel32At(released, t.a.label())
		}
		t.storeImm(slot(r), 0)
		t.storeImm(slot(r)+payloadOff, 0)
	}
	t.a.emit(0xE9) // jmp rel32: past the owed exits
	done := t.a.label()
	t.a.u32(0)
	t.patchAll(owed)
	t.owed()
	t.a.patchRel32At(done, t.a.label())
}

// Python templates' registers: slot b's kind and payload in RAX and R8, slot c's in RCX and R9, the
// result's payload in R10 and its kind in R11.
const (
	pyKindB    = 0
	pyKindC    = 1
	pyPayloadB = 8
	pyPayloadC = 9
	pyResult   = 10
	pyResKind  = 11
)

// pyLoadReg loads the word at [rdi+d] into register r.
func (t *tmpl) pyLoadReg(r byte, d uint32) {
	t.a.emit(0x48|r>>3<<2, 0x8B, 0x87|r&7<<3) // mov r, [rdi+d]
	t.a.u32(d)
}

// pyStoreReg stores register r at [rdi+d].
func (t *tmpl) pyStoreReg(r byte, d uint32) {
	t.a.emit(0x48|r>>3<<2, 0x89, 0x87|r&7<<3) // mov [rdi+d], r
	t.a.u32(d)
}

// pyCmpImm compares register r, below R8, with the kind k, below 128.
func (t *tmpl) pyCmpImm(r byte, k uint64) { t.a.emit(0x48, 0x83, 0xF8|r, byte(k)) }

// pyJmp leaves a jmp rel32 to be patched (patchRel32At) and returns its rel32's offset.
func (t *tmpl) pyJmp() int {
	t.a.emit(0xE9)
	at := t.a.label()
	t.a.u32(0)
	return at
}

// pyLoad loads slot b's kind and payload into RAX and R8, slot c's into RCX and R9.
func (t *tmpl) pyLoad(b, c uint16) {
	t.pyLoadReg(pyKindB, slot(b))
	t.pyLoadReg(pyKindC, slot(c))
	t.pyLoadReg(pyPayloadB, slot(b)+payloadOff)
	t.pyLoadReg(pyPayloadC, slot(c)+payloadOff)
}

// pyBoolAsInt takes a bool in RAX or RCX for the int of its payload, 0 or 1, as int's arithmetic
// does. It uses R11.
func (t *tmpl) pyBoolAsInt() {
	t.a.emit(0x41, 0xBB) // mov r11d, KInt
	t.a.u32(uint32(model.KInt))
	t.a.emit(0x48, 0x3D) // cmp rax, KBool
	t.a.u32(uint32(model.KBool))
	t.a.emit(0x49, 0x0F, 0x44, 0xC3) // cmove rax, r11
	t.a.emit(0x48, 0x81, 0xF9)       // cmp rcx, KBool
	t.a.u32(uint32(model.KBool))
	t.a.emit(0x49, 0x0F, 0x44, 0xCB) // cmove rcx, r11
}

// pyBothInt returns the jnes taken unless RAX and RCX are both small ints.
func (t *tmpl) pyBothInt() (notInt []int) {
	t.pyCmpImm(pyKindB, model.KInt)
	notInt = append(notInt, t.a.jLongCond(0x85))
	t.pyCmpImm(pyKindC, model.KInt)
	return append(notInt, t.a.jLongCond(0x85))
}

// pySmall joins slow unless R10 is a small int (model.MinSmall to model.MaxSmall): doubling it does not
// overflow.
func (t *tmpl) pySmall(slow *[]int) {
	t.a.emit(0x4D, 0x89, 0xD3) // mov r11, r10
	t.a.emit(0x4D, 0x01, 0xD3) // add r11, r10
	*slow = append(*slow, t.a.jLongCond(0x80))
}

// pyKind sets R11 to kind k.
func (t *tmpl) pyKind(k uint64) {
	t.a.emit(0x41, 0xBB) // mov r11d, k
	t.a.u32(uint32(k))
}

// pyToDouble loads the number of kind register kind and payload register payload (R8 or R9) into XMM
// x: a float's bits, or an int as float(int) converts it; any other kind joins slow.
func (t *tmpl) pyToDouble(x, kind, payload byte, slow *[]int) {
	t.pyCmpImm(kind, model.KFloat)
	notFloat := t.a.jLongCond(0x85)
	t.a.emit(0x66, 0x49, 0x0F, 0x6E, 0xC0|x<<3|payload&7) // movq xmm x, payload
	done := t.pyJmp()
	t.a.patchRel32At(notFloat, t.a.label())
	t.pyCmpImm(kind, model.KInt)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0xF2, 0x49, 0x0F, 0x2A, 0xC0|x<<3|payload&7) // cvtsi2sd xmm x, payload
	t.a.patchRel32At(done, t.a.label())
}

// pyToDoubleExact is pyToDouble for an int a double holds exactly, from -(2**53-1) to 2**53: a
// comparison of the doubles is then the exact one float_richcompare makes. A larger int joins slow. It
// uses R11.
func (t *tmpl) pyToDoubleExact(x, kind, payload byte, slow *[]int) {
	t.pyCmpImm(kind, model.KFloat)
	notFloat := t.a.jLongCond(0x85)
	t.a.emit(0x66, 0x49, 0x0F, 0x6E, 0xC0|x<<3|payload&7) // movq xmm x, payload
	done := t.pyJmp()
	t.a.patchRel32At(notFloat, t.a.label())
	t.pyCmpImm(kind, model.KInt)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0x49, 0xBB) // mov r11, 2**53-1
	t.a.u64(1<<53 - 1)
	t.a.emit(0x4D, 0x01, 0xC3|payload&7<<3) // add r11, payload
	t.a.emit(0x49, 0xC1, 0xEB, 54)          // shr r11, 54
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0xF2, 0x49, 0x0F, 0x2A, 0xC0|x<<3|payload&7) // cvtsi2sd xmm x, payload
	t.a.patchRel32At(done, t.a.label())
}

// pyWrite writes the result, kind R11 and payload R10, to slot a, and goes on to the next instruction;
// a counted value in the slot joins slow, and the slow jumps hand off after it.
func (t *tmpl) pyWrite(a uint16, slow []int) {
	t.pyLoadReg(0, slot(a))
	t.pyUncounted(&slow)
	t.pyStoreReg(pyResKind, slot(a))
	t.pyStoreReg(pyResult, slot(a)+payloadOff)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(slow)
	t.handoff()
}

// pyArith is +, -, * and / (OpPyAdd, OpPySub, OpPyMul, OpPyTrueDiv). Two small ints: +, - and * while
// the result stays small (a sum or difference of two never leaves int64), / of two below 2**53 in
// magnitude as the quotient of their floats, as the interpreter does. A float and an int or two floats:
// as floats. A zero divisor hands off for the ZeroDivisionError.
func (t *tmpl) pyArith(op bytecode.Op, a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b, c)
	t.pyLoad(b, c)
	if op == bytecode.OpPyAdd {
		t.pyOpKernel(jitcore.GenPyOpAdd, t.pySeqAddKinds(), a, b, c)
	}
	t.pyBoolAsInt()
	notInt := t.pyBothInt()
	t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8
	switch op {
	case bytecode.OpPyAdd:
		t.a.emit(0x4D, 0x01, 0xCA) // add r10, r9
	case bytecode.OpPySub:
		t.a.emit(0x4D, 0x29, 0xCA) // sub r10, r9
	case bytecode.OpPyMul:
		t.a.emit(0x4D, 0x0F, 0xAF, 0xD1) // imul r10, r9
		slow = append(slow, t.a.jLongCond(0x80))
	case bytecode.OpPyTrueDiv:
		t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
		slow = append(slow, t.a.jLongCond(0x84))
		// |x| < 2**53: x + 2**53-1 is below 2**54-1 unsigned.
		t.a.emit(0x49, 0xBB) // mov r11, 2**53-1
		t.a.u64(1<<53 - 1)
		t.a.emit(0x48, 0xB8) // mov rax, 2**54-1
		t.a.u64(1<<54 - 1)
		t.a.emit(0x4B, 0x8D, 0x0C, 0x18) // lea rcx, [r8+r11]
		t.a.emit(0x48, 0x39, 0xC1)       // cmp rcx, rax
		slow = append(slow, t.a.jLongCond(0x83))
		t.a.emit(0x4B, 0x8D, 0x0C, 0x19) // lea rcx, [r9+r11]
		t.a.emit(0x48, 0x39, 0xC1)       // cmp rcx, rax
		slow = append(slow, t.a.jLongCond(0x83))
		t.a.emit(0xF2, 0x49, 0x0F, 0x2A, 0xC0) // cvtsi2sd xmm0, r8
		t.a.emit(0xF2, 0x49, 0x0F, 0x2A, 0xC9) // cvtsi2sd xmm1, r9
		t.a.emit(0xF2, 0x0F, 0x5E, 0xC1)       // divsd xmm0, xmm1
		t.a.emit(0x66, 0x49, 0x0F, 0x7E, 0xC2) // movq r10, xmm0
		t.pyKind(model.KFloat)
	}
	if op != bytecode.OpPyTrueDiv {
		t.pySmall(&slow)
		t.pyKind(model.KInt)
	}
	write := t.pyJmp()
	t.patchAll(notInt)
	t.pyToDouble(0, pyKindB, pyPayloadB, &slow)
	t.pyToDouble(1, pyKindC, pyPayloadC, &slow)
	switch op {
	case bytecode.OpPyAdd:
		t.a.emit(0xF2, 0x0F, 0x58, 0xC1) // addsd xmm0, xmm1
	case bytecode.OpPySub:
		t.a.emit(0xF2, 0x0F, 0x5C, 0xC1) // subsd xmm0, xmm1
	case bytecode.OpPyMul:
		t.a.emit(0xF2, 0x0F, 0x59, 0xC1) // mulsd xmm0, xmm1
	case bytecode.OpPyTrueDiv:
		t.a.emit(0x66, 0x0F, 0x57, 0xD2) // xorpd xmm2, xmm2
		t.a.emit(0x66, 0x0F, 0x2E, 0xCA) // ucomisd xmm1, xmm2
		notZero := t.a.jLongCond(0x8A)   // jp: a NaN divisor
		slow = append(slow, t.a.jLongCond(0x84))
		t.a.patchRel32At(notZero, t.a.label())
		t.a.emit(0xF2, 0x0F, 0x5E, 0xC1) // divsd xmm0, xmm1
	}
	t.a.emit(0x66, 0x49, 0x0F, 0x7E, 0xC2) // movq r10, xmm0
	t.pyKind(model.KFloat)
	t.a.patchRel32At(write, t.a.label())
	t.pyWrite(a, slow)
}

// pyDivMod is // and % of two small ints (OpPyFloorDiv, OpPyMod): the quotient rounded toward minus
// infinity, the remainder with the divisor's sign. A zero divisor hands off for the ZeroDivisionError,
// and so does a quotient past the small ints (model.MinSmall // -1). IDIV's RDX, the constant pool's
// register, is kept in R11 around it.
func (t *tmpl) pyDivMod(mod bool, a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b, c)
	t.pyLoad(b, c)
	if mod {
		t.pyOpKernel(jitcore.GenPyOpMod, []uint64{value.KindString}, a, b, c)
	}
	slow = append(slow, t.pyBothInt()...)
	t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.emit(0x49, 0x89, 0xD3) // mov r11, rdx
	t.a.emit(0x4C, 0x89, 0xC0) // mov rax, r8
	t.a.emit(0x48, 0x99)       // cqo
	t.a.emit(0x49, 0xF7, 0xF9) // idiv r9
	t.a.emit(0x48, 0x85, 0xD2) // test rdx, rdx
	exact := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x89, 0xD1) // mov rcx, rdx
	t.a.emit(0x4C, 0x31, 0xC9) // xor rcx, r9
	same := t.a.jLongCond(0x89)
	t.a.emit(0x48, 0xFF, 0xC8) // dec rax
	t.a.emit(0x4C, 0x01, 0xCA) // add rdx, r9
	t.a.patchRel32At(exact, t.a.label())
	t.a.patchRel32At(same, t.a.label())
	if mod {
		t.a.emit(0x49, 0x89, 0xD2) // mov r10, rdx
	} else {
		t.a.emit(0x49, 0x89, 0xC2) // mov r10, rax
	}
	t.a.emit(0x4C, 0x89, 0xDA) // mov rdx, r11
	if !mod {
		t.pySmall(&slow)
	}
	t.pyKind(model.KInt)
	t.pyWrite(a, slow)
}

// pyCompare is <, <=, >, >=, == and != of two small ints, or of floats and ints a double holds exactly
// (NaN unordered: only != is true), and == and != of two strs, a bool.
func (t *tmpl) pyCompare(op bytecode.Op, a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b, c)
	t.pyLoad(b, c)
	notInt := t.pyBothInt()
	t.a.emit(0x4D, 0x39, 0xC8) // cmp r8, r9
	var setInt byte
	switch op {
	case bytecode.OpPyLt:
		setInt = 0x9C // setl
	case bytecode.OpPyLe:
		setInt = 0x9E // setle
	case bytecode.OpPyGt:
		setInt = 0x9F // setg
	case bytecode.OpPyGe:
		setInt = 0x9D // setge
	case bytecode.OpPyEq:
		setInt = 0x94 // sete
	case bytecode.OpPyNe:
		setInt = 0x95 // setne
	}
	t.a.emit(0x41, 0x0F, setInt, 0xC2) // setcc r10b
	write := []int{t.pyJmp()}
	floats, written := 0, 0
	if op == bytecode.OpPyEq || op == bytecode.OpPyNe {
		// Strs and identity in the cold part; floats come back.
		t.outOfLine(notInt, func() {
			var slow []int
			notStr := t.pyStrEq(&slow)
			if op == bytecode.OpPyNe {
				t.a.emit(0x41, 0x83, 0xF2, 0x01) // xor r10d, 1
			}
			back := []int{t.pyJmp()}
			t.patchAll(notStr)
			back = append(back, t.pyIdentityEq(op == bytecode.OpPyNe)...)
			t.a.patchRel32At(t.pyJmp(), floats)
			for _, at := range back {
				t.a.patchRel32At(at, written)
			}
			t.patchAll(slow)
			t.handoff()
		})
	} else {
		t.patchAll(notInt)
	}
	floats = t.a.label()
	t.pyToDoubleExact(0, pyKindB, pyPayloadB, &slow)
	t.pyToDoubleExact(1, pyKindC, pyPayloadC, &slow)
	// Unordered sets ZF, PF and CF: a (above) and ae are false for it, = and != test PF too.
	switch op {
	case bytecode.OpPyLt, bytecode.OpPyLe:
		t.a.emit(0x66, 0x0F, 0x2E, 0xC8) // ucomisd xmm1, xmm0
	default:
		t.a.emit(0x66, 0x0F, 0x2E, 0xC1) // ucomisd xmm0, xmm1
	}
	switch op {
	case bytecode.OpPyLt, bytecode.OpPyGt:
		t.a.emit(0x41, 0x0F, 0x97, 0xC2) // seta r10b
	case bytecode.OpPyLe, bytecode.OpPyGe:
		t.a.emit(0x41, 0x0F, 0x93, 0xC2) // setae r10b
	case bytecode.OpPyEq:
		t.a.emit(0x41, 0x0F, 0x94, 0xC2) // sete r10b
		t.a.emit(0x41, 0x0F, 0x9B, 0xC3) // setnp r11b
		t.a.emit(0x45, 0x20, 0xDA)       // and r10b, r11b
	case bytecode.OpPyNe:
		t.a.emit(0x41, 0x0F, 0x95, 0xC2) // setne r10b
		t.a.emit(0x41, 0x0F, 0x9A, 0xC3) // setp r11b
		t.a.emit(0x45, 0x08, 0xDA)       // or r10b, r11b
	}
	t.patchAll(write)
	written = t.a.label()
	t.a.emit(0x4D, 0x0F, 0xB6, 0xD2) // movzx r10, r10b
	t.pyKind(model.KBool)
	t.pyWrite(a, slow)
}

// pyStrEq compares two strs, kinds RAX and RCX and payloads R8 and R9, as equal does: the same cell,
// or the same length and bytes. It leaves R10 1 when they are equal and 0 when not, returns the jumps
// taken unless both are strs, and joins slow for the null ref. It uses RAX, R8, R9 and R11.
func (t *tmpl) pyStrEq(slow *[]int) (notStr []int) {
	t.pyCmpImm(pyKindB, value.KindString)
	notStr = append(notStr, t.a.jLongCond(0x85))
	t.pyCmpImm(pyKindC, value.KindString)
	notStr = append(notStr, t.a.jLongCond(0x85))
	t.a.emit(0x41, 0xBA, 1, 0, 0, 0) // mov r10d, 1
	t.a.emit(0x4D, 0x39, 0xC8)       // cmp r8, r9
	equal := []int{t.a.jLongCond(0x84)}
	t.a.emit(0x4D, 0x85, 0xC0) // test r8, r8
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.emit(0x42, 0x8B, 0x44, 0x06, mem.CellHeaderSize) // mov eax, [rsi+r8+length]
	t.a.emit(0x42, 0x3B, 0x44, 0x0E, mem.CellHeaderSize) // cmp eax, [rsi+r9+length]
	unequal := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x4E, 0x8D, 0x44, 0x06, mem.CellHeaderSize+mem.StringHeaderSize) // lea r8, [rsi+r8+bytes]
	t.a.emit(0x4E, 0x8D, 0x4C, 0x0E, mem.CellHeaderSize+mem.StringHeaderSize) // lea r9, [rsi+r9+bytes]
	words := t.a.label()
	t.pyCmpImm(0, 8)
	tail := t.a.jLongCond(0x82) // jb
	t.a.emit(0x4D, 0x8B, 0x18)  // mov r11, [r8]
	t.a.emit(0x4D, 0x3B, 0x19)  // cmp r11, [r9]
	unequal = append(unequal, t.a.jLongCond(0x85))
	t.a.emit(0x49, 0x83, 0xC0, 8) // add r8, 8
	t.a.emit(0x49, 0x83, 0xC1, 8) // add r9, 8
	t.a.emit(0x48, 0x83, 0xE8, 8) // sub rax, 8
	t.a.patchRel32At(t.pyJmp(), words)
	t.a.patchRel32At(tail, t.a.label())
	byteLoop := t.a.label()
	t.a.emit(0x48, 0x85, 0xC0) // test rax, rax
	equal = append(equal, t.a.jLongCond(0x84))
	t.a.emit(0x45, 0x0F, 0xB6, 0x18) // movzx r11d, byte [r8]
	t.a.emit(0x45, 0x3A, 0x19)       // cmp r11b, [r9]
	unequal = append(unequal, t.a.jLongCond(0x85))
	t.a.emit(0x49, 0xFF, 0xC0) // inc r8
	t.a.emit(0x49, 0xFF, 0xC1) // inc r9
	t.a.emit(0x48, 0xFF, 0xC8) // dec rax
	t.a.patchRel32At(t.pyJmp(), byteLoop)
	t.patchAll(unequal)
	t.a.emit(0x45, 0x31, 0xD2) // xor r10d, r10d
	t.patchAll(equal)
	return notStr
}

// pyIdentityKinds are the kinds whose == between two of them, kinds unlike and not both numbers,
// falls back to identity (each __eq__ gives NotImplemented): False. pyNumberKinds compare by value.
const (
	pyIdentityKinds = 1<<model.KNone | 1<<model.KBool | 1<<model.KInt | 1<<model.KFloat | 1<<value.KindString
	pyNumberKinds   = 1<<model.KBool | 1<<model.KInt | 1<<model.KFloat
)

// pyIdentityEq answers == (!= when ne) of kinds RAX and RCX that equality decides by identity: unlike
// kinds of pyIdentityKinds not both numbers, and None with None. It leaves R10 the answer and returns
// the jumps taken with it; any other pair falls through. It uses R11.
func (t *tmpl) pyIdentityEq(ne bool) (answered []int) {
	answer := func(eq bool) {
		v := uint32(0)
		if eq != ne {
			v = 1
		}
		t.a.emit(0x41, 0xBA) // mov r10d, the answer
		t.a.u32(v)
		answered = append(answered, t.pyJmp())
	}
	var other []int
	t.a.emit(0x48, 0x39, 0xC8) // cmp rax, rcx
	same := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x83, 0xF8, 63) // cmp rax, 63
	other = append(other, t.a.jLongCond(0x87))
	t.a.emit(0x48, 0x83, 0xF9, 63) // cmp rcx, 63
	other = append(other, t.a.jLongCond(0x87))
	t.a.emit(0x49, 0xBB) // mov r11, pyIdentityKinds
	t.a.u64(pyIdentityKinds)
	t.a.emit(0x49, 0x0F, 0xA3, 0xC3) // bt r11, rax
	other = append(other, t.a.jLongCond(0x83))
	t.a.emit(0x49, 0x0F, 0xA3, 0xCB) // bt r11, rcx
	other = append(other, t.a.jLongCond(0x83))
	t.a.emit(0x49, 0xBB) // mov r11, pyNumberKinds
	t.a.u64(pyNumberKinds)
	t.a.emit(0x49, 0x0F, 0xA3, 0xC3) // bt r11, rax
	unlike := t.a.jLongCond(0x83)
	t.a.emit(0x49, 0x0F, 0xA3, 0xCB) // bt r11, rcx
	other = append(other, t.a.jLongCond(0x82))
	t.a.patchRel32At(unlike, t.a.label())
	answer(false)
	t.a.patchRel32At(same, t.a.label())
	t.pyCmpImm(pyKindB, model.KNone)
	other = append(other, t.a.jLongCond(0x85))
	answer(true)
	t.patchAll(other)
	return answered
}

// pyContains is OpPyContains of a str in a str (pyContainsStr), or of a key in a dict, or in an
// instance of the dict subclass the cache entry names (pySubscrBase): whether the dict's table
// holds it, a str key's found by pyDictSlot (an empty bucket reached past no other str of its hash
// saying it does not) and another hashed by the dict kernel (pyDictKernel). The container is counted
// but in a str, so its death is let go of as any other.
func (t *tmpl) pyContains(a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b)
	t.pyLoadReg(pyKindB, slot(c))
	t.pyCmpImm(pyKindB, value.KindString)
	str := t.a.jLongCond(0x84)
	t.pyLoad(c, b)
	t.pySubscrBase(&slow)
	// The kernels hash a tuple, a function, a class or a module too: a key of those that dies here is
	// let go of as any death, or joins slow (as pyOpKernel's operands).
	restore := t.pyLooseOperands(b, c)
	if !t.owe && t.pyTestedDeath(b) {
		t.pyUncountedReg(pcRCX, &slow)
	}
	t.a.emit(0x48, 0x3D) // cmp rax, KDict
	t.a.u32(uint32(model.KDict))
	notDict := t.a.jLongCond(0x85)
	hashed := t.pyDictHashed()
	var missing, nohash []int
	t.pyDictSlot(&slow, &missing, &nohash, -1)
	t.a.emit(0x41, 0xBA) // mov r10d, 1
	t.a.u32(1)
	found := []int{t.pyJmp()}
	answer := 0
	t.pyDictKernelCold(jitcore.GenPyDictHas, append(hashed, nohash...), &answer)
	t.a.patchRel32At(notDict, t.a.label())
	t.a.emit(0x48, 0x3D) // cmp rax, KSet
	t.a.u32(uint32(model.KSet))
	set := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KFrozenSet
	t.a.u32(uint32(model.KFrozenSet))
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.patchRel32At(set, t.a.label())
	t.pyRunKernel(jitcore.GenPySetHas, &slow, [2]byte{pcRAX, pcR8}, [2]byte{pcRCX, pcR9})
	answer = t.a.label()
	t.a.emit(0x4D, 0x89, 0xEA) // mov r10, r13: the kernel's answer
	found = append(found, t.pyJmp())
	t.patchAll(missing)
	t.a.emit(0x45, 0x31, 0xD2) // xor r10d, r10d
	t.patchAll(found)
	t.pyKind(model.KBool)
	t.pyWrite(a, slow)
	t.a.patchRel32At(str, t.a.label())
	restore()
	t.pyContainsStr(a, b, c)
}

// pySubscrBase is, at a subscript's cache site, an instance (kind RAX, ref R8) of the dict subclass
// the cache entry names taken for its base dict: RAX the dict's kind, R8 its ref. Any other instance
// joins slow. It uses R10 and R11.
func (t *tmpl) pySubscrBase(slow *[]int) {
	if t.pySite == 0 {
		return
	}
	t.a.emit(0x48, 0x3D) // cmp rax, KObj
	t.a.u32(uint32(model.KObj))
	back := 0
	t.outOfLine([]int{t.a.jLongCond(0x84)}, func() {
		var slow []int
		t.a.emit(0x49, 0xBA) // mov r10, the entry
		t.a.u64(uint64(t.pySite))
		t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICKindOff)
		t.a.emit(0x25) // and eax, the kind
		t.a.u32(value.PyICKindMask)
		t.a.emit(0x83, 0xF8, value.PyICSubscrBase) // cmp eax, PyICSubscrBase
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyClassGuard(&slow)
		t.pyArenaMem(true, []byte{0x81}, 7, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstBaseOff) // cmp qword [base kind], KDict
		t.a.u32(uint32(model.KDict))
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x8B}, pyaR8, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstBaseOff+payloadOff)
		t.a.emit(0xB8) // mov eax, KDict
		t.a.u32(uint32(model.KDict))
		t.a.patchRel32At(t.pyJmp(), back)
		t.patchAll(slow)
		t.handoff()
	})
	back = t.a.label()
}

// pyContainsStr is OpPyContains of a str in a str, as strings.Contains finds it: whether slot c's
// bytes hold slot b's at some offset, the empty str in every str. Any other operands, and the null
// ref, hand off.
func (t *tmpl) pyContainsStr(a, b, c uint16) {
	var slow []int
	t.pyLoad(b, c)
	t.pyCmpImm(pyKindB, value.KindString)
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyCmpImm(pyKindC, value.KindString)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x85, 0xC0) // test r8, r8
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.emit(0x42, 0x8B, 0x44, 0x06, mem.CellHeaderSize)                      // mov eax, [rsi+r8+length]
	t.a.emit(0x42, 0x8B, 0x4C, 0x0E, mem.CellHeaderSize)                      // mov ecx, [rsi+r9+length]
	t.a.emit(0x4E, 0x8D, 0x44, 0x06, mem.CellHeaderSize+mem.StringHeaderSize) // lea r8, [rsi+r8+bytes]
	t.a.emit(0x4E, 0x8D, 0x4C, 0x0E, mem.CellHeaderSize+mem.StringHeaderSize) // lea r9, [rsi+r9+bytes]
	t.a.emit(0x41, 0xBA, 1, 0, 0, 0)                                          // mov r10d, 1
	t.a.emit(0x48, 0x85, 0xC0)                                                // test rax, rax
	found := []int{t.a.jLongCond(0x84)}
	// RCX counts the offsets past the one R9 is at where the needle still fits.
	t.a.emit(0x48, 0x29, 0xC1) // sub rcx, rax
	missing := []int{t.a.jLongCond(0x82)}
	offset := t.a.label()
	t.a.emit(0x45, 0x31, 0xDB) // xor r11d, r11d
	match := t.a.label()
	t.a.emit(0x43, 0x0F, 0xB6, 0x1C, 0x19) // movzx ebx, byte [r9+r11]
	t.a.emit(0x43, 0x3A, 0x1C, 0x18)       // cmp bl, [r8+r11]
	next := t.a.jLongCond(0x85)
	t.a.emit(0x49, 0xFF, 0xC3) // inc r11
	t.a.emit(0x49, 0x39, 0xC3) // cmp r11, rax
	t.a.patchRel32At(t.a.jLongCond(0x82), match)
	found = append(found, t.pyJmp())
	t.a.patchRel32At(next, t.a.label())
	t.a.emit(0x49, 0xFF, 0xC1)       // inc r9
	t.a.emit(0x48, 0x83, 0xE9, 0x01) // sub rcx, 1
	missing = append(missing, t.a.jLongCond(0x82))
	t.a.patchRel32At(t.pyJmp(), offset)
	t.patchAll(missing)
	t.a.emit(0x45, 0x31, 0xD2) // xor r10d, r10d
	t.patchAll(found)
	t.pyKind(model.KBool)
	t.pyWrite(a, slow)
}

// pyTruthAt is where the kinds pyTruth tests in the cold part go on, labels its caller sets: the
// int-like test (R8 not 0 is true), the falsy and the truthy paths, and the handoff.
type pyTruthAt struct{ intLike, falsy, truthy, handoff int }

// pyTruth sorts slot b by its truth where it needs no call: it returns the jumps taken for an int or a
// bool (true when R8, its payload, is not 0) and for None or unbound (falsy). Every other kind goes on
// in the cold part, to at's labels: a str, a list or a tuple to the int-like test with its length in
// R8, a zero float to falsy, any other float (NaN included) or a value of pyTrueKinds to truthy; it
// asks jitcore's PyTruth of pyTruthKernelKinds, and hands off for any other kind. A counted value that
// dies here takes only the int, str and falsy tests unless the caller lets go of its reference (held).
func (t *tmpl) pyTruth(b uint16, held bool, at *pyTruthAt) (intLike, falsy []int) {
	t.pyLoadReg(pyKindB, slot(b))
	t.pyLoadReg(pyPayloadB, slot(b)+payloadOff)
	t.pyCmpImm(pyKindB, model.KBool)
	intLike = append(intLike, t.a.jLongCond(0x84))
	t.pyCmpImm(pyKindB, model.KInt)
	intLike = append(intLike, t.a.jLongCond(0x84))
	t.pyCmpImm(pyKindB, model.KNone)
	falsy = append(falsy, t.a.jLongCond(0x84))
	t.a.emit(0x48, 0x85, 0xC0) // test rax, rax: unbound
	falsy = append(falsy, t.a.jLongCond(0x84))
	containers := held || !slices.Contains(t.deaths, b)
	t.outOfLine([]int{t.pyJmp()}, func() {
		var intLike, falsy, truthy, slow []int
		// A str is true when it has bytes (its length in R8); the null ref reads as "" (ReadString).
		t.pyCmpImm(pyKindB, value.KindString)
		notStr := t.a.jLongCond(0x85)
		t.a.emit(0x4D, 0x85, 0xC0) // test r8, r8
		falsy = append(falsy, t.a.jLongCond(0x84))
		t.a.emit(0x46, 0x8B, 0x44, 0x06, mem.CellHeaderSize) // mov r8d, [rsi+r8+length]
		intLike = append(intLike, t.pyJmp())
		t.a.patchRel32At(notStr, t.a.label())
		if containers {
			// A list or a tuple is true when it has elements (its length in R8).
			t.a.emit(0x48, 0x3D) // cmp rax, KList
			t.a.u32(uint32(model.KList))
			notList := t.a.jLongCond(0x85)
			t.a.emit(0x46, 0x8B, 0x44, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r8d, [rsi+r8+internal]
			elems := t.pyJmp()
			t.a.patchRel32At(notList, t.a.label())
			t.a.emit(0x48, 0x3D) // cmp rax, KTuple
			t.a.u32(uint32(model.KTuple))
			notTuple := t.a.jLongCond(0x85)
			t.a.patchRel32At(elems, t.a.label())
			t.a.emit(0x46, 0x8B, 0x44, 0x06, mem.CellHeaderSize+value.ElemLengthOff) // mov r8d, [rsi+r8+length]
			intLike = append(intLike, t.pyJmp())
			t.a.patchRel32At(notTuple, t.a.label())
			// The kinds that are always true are.
			for _, k := range pyTrueKinds {
				t.a.emit(0x48, 0x89, 0xC1) // mov rcx, rax
				t.a.emit(0x48, 0x81, 0xE9) // sub rcx, the range's first kind
				t.a.u32(uint32(k[0]))
				t.a.emit(0x48, 0x83, 0xF9, byte(k[1]-k[0])) // cmp rcx, the range's width
				truthy = append(truthy, t.a.jLongCond(0x86))
			}
			// A dict's, a set's and an instance's truth are jitcore's PyTruth's.
			var kern []int
			for _, k := range pyTruthKernelKinds {
				t.a.emit(0x48, 0x3D) // cmp rax, k
				t.a.u32(uint32(k))
				kern = append(kern, t.a.jLongCond(0x84))
			}
			other := t.pyJmp()
			t.patchAll(kern)
			t.pyKernelCall(jitcore.GenPyTruth, &slow, nil, []uint16{b}, t.handoff)
			t.a.emit(0x4D, 0x89, 0xE8) // mov r8, r13
			intLike = append(intLike, t.pyJmp())
			t.a.patchRel32At(other, t.a.label())
		}
		t.pyCmpImm(pyKindB, model.KFloat)
		slow = append(slow, t.a.jLongCond(0x85))
		t.a.emit(0x66, 0x49, 0x0F, 0x6E, 0xC0) // movq xmm0, r8
		t.a.emit(0x66, 0x0F, 0x57, 0xC9)       // xorpd xmm1, xmm1
		t.a.emit(0x66, 0x0F, 0x2E, 0xC1)       // ucomisd xmm0, xmm1
		nan := t.a.jLongCond(0x8A)             // jp: NaN is true
		falsy = append(falsy, t.a.jLongCond(0x84))
		t.a.patchRel32At(nan, t.a.label())
		t.jmpTo(at.truthy)
		t.patchTo(intLike, at.intLike)
		t.patchTo(falsy, at.falsy)
		t.patchTo(truthy, at.truthy)
		t.patchTo(slow, at.handoff)
	})
	return intLike, falsy
}

// pyTrueKinds are the ranges of the kinds whose values are always true (py/runtime truth): functions,
// classes, methods, modules, iterators, generators and the other objects without a length.
var pyTrueKinds = [][2]uint64{
	{value.KindFunction, value.KindFunction}, {model.KFunc, model.KBuiltin}, {model.KIter, model.KIter},
	{model.KType, model.KType},
	{model.KClass, model.KClass}, {model.KMeth, model.KSuper}, {model.KDesc, model.KSlice},
	{model.KCoro, model.KGlobals}, {model.KAlias, model.KUnion}, {model.KWeakRef, model.KAGenAwait},
}

// pyTruthKernelKinds are the kinds whose truth jitcore's PyTruth answers.
var pyTruthKernelKinds = []uint64{model.KDict, model.KSet, model.KFrozenSet, model.KObj, model.KExc}

// pyJumpIf is OpPyJumpIfTrue (when) or OpPyJumpIfFalse on slot b. A b that dies here is counted one
// fewer on the edge taken, after every test that could hand off, when that leaves it alive; one it
// would leave at zero hands off.
func (t *tmpl) pyJumpIf(when bool, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, b)
	dies := slices.Contains(t.deaths, b)
	if dies {
		t.pyLoadReg(12, slot(b))
		t.pyLoadReg(13, slot(b)+payloadOff)
		t.pyDecRefCheck(12, 13, 11, &slow)
	}
	var at pyTruthAt
	intLike, falsy := t.pyTruth(b, dies, &at)
	truthy, untruthy := EdgeToNext, EdgeToTarget
	if when {
		truthy, untruthy = EdgeToTarget, EdgeToNext
	}
	release := func() {
		if dies {
			t.pyLoadReg(12, slot(b))
			t.pyLoadReg(13, slot(b)+payloadOff)
			t.pyDecRef(12, 13, 11)
		}
		t.pyRelease()
	}
	at.intLike = t.a.label()
	t.patchAll(intLike)
	release()
	t.a.emit(0x4D, 0x85, 0xC0) // test r8, r8
	if when {
		t.jumpIf(0x85) // jne: the target
	} else {
		t.jumpIf(0x84) // je: the target
	}
	t.a.emit(0xE9)
	t.edge(EdgeToNext)
	at.falsy = t.a.label()
	t.patchAll(falsy)
	release()
	t.a.emit(0xE9)
	t.edge(untruthy)
	at.truthy = t.a.label()
	release()
	t.a.emit(0xE9)
	t.edge(truthy)
	t.coldFrom(slow)
	at.handoff = t.a.label()
	t.handoff()
}

// pyNot is OpPyNot: a bool, not slot b's truth.
func (t *tmpl) pyNot(a, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b)
	var at pyTruthAt
	intLike, falsy := t.pyTruth(b, false, &at)
	at.intLike = t.a.label()
	t.patchAll(intLike)
	t.a.emit(0x45, 0x31, 0xD2)       // xor r10d, r10d
	t.a.emit(0x4D, 0x85, 0xC0)       // test r8, r8
	t.a.emit(0x41, 0x0F, 0x94, 0xC2) // sete r10b
	write := t.pyJmp()
	at.falsy = t.a.label()
	t.patchAll(falsy)
	t.a.emit(0x41, 0xBA) // mov r10d, 1
	t.a.u32(1)
	one := t.pyJmp()
	at.truthy = t.a.label()
	t.a.emit(0x45, 0x31, 0xD2) // xor r10d, r10d
	t.a.patchRel32At(write, t.a.label())
	t.a.patchRel32At(one, t.a.label())
	t.pyKind(model.KBool)
	t.pyWrite(a, slow)
	at.handoff = t.cold // pyWrite's handoff starts the cold part
}

// Reference counts in a counted cell's prefix word (py/runtime rc.go, docs/65): the flags, then the
// count from bit 16.
const (
	pyRCImmortal = 1 << 8
	pyRCDead     = 1 << 9
	pyRCOne      = 1 << 16
)

// The element slots of an elements cell, from its arena offset (heap.ElemAddr).
const pyElemKind = mem.CellHeaderSize + value.ElemSlotsOff

// pyMem is op (0x8B a load, 0x89 a store) of the word at [rsi+idx+d] and register r.
func (t *tmpl) pyMem(op, r, idx byte, d int8) {
	t.a.emit(0x48|r>>3<<2|idx>>3<<1, op, 0x44|r&7<<3, idx&7<<3|6, byte(d))
}

// pyRegImm is the group-1 op /ext (0 add, 5 sub, 7 cmp) of register r and imm, or test with ext 8.
func (t *tmpl) pyRegImm(ext, r byte, imm uint32) {
	if ext == 8 {
		t.a.emit(0x48|r>>3, 0xF7, 0xC0|r&7) // test r, imm
	} else {
		t.a.emit(0x48|r>>3, 0x81, 0xC0|ext<<3|r&7)
	}
	t.a.u32(imm)
}

// pyCounted falls through when the value of kind register k and payload register p holds a counted
// reference (a kind the kind table, mem.HdrPyCounted, marks model.KindCounted and a payload other
// than 0), and leaves the jumps taken otherwise in none.
func (t *tmpl) pyCounted(k, p byte, none *[]int) {
	t.pyArenaMem(false, []byte{0xF6}, 0, pcRSI, k, mem.HdrPyCounted) // test byte [rsi+k+table], KindCounted
	t.a.emit(model.KindCounted)
	*none = append(*none, t.a.jLongCond(0x84))
	t.a.emit(0x48|p>>3<<2|p>>3, 0x85, 0xC0|p&7<<3|p&7) // test p, p
	*none = append(*none, t.a.jLongCond(0x84))
}

// pyIncRef counts one more reference to the value of kind register k and payload register p, as
// incRef does: a mortal live object's count goes up, an immortal one's stays; a dead one, which incRef
// revives, joins slow. It uses w; the value of R12 and R13 is counted in the shared kernel
// jitcore.HandPyIncRef when t enters kernels directly, using no register.
func (t *tmpl) pyIncRef(k, p, w byte, slow *[]int) {
	if k == pcR12 && p == pcR13 && t.shared() {
		t.pyCallStub(jitcore.HandPyIncRef)
		*slow = append(*slow, t.a.jLongCond(0x85))
		return
	}
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal|pyRCDead)
	special := t.a.jLongCond(0x85)
	t.pyRegImm(0, w, pyRCOne)
	t.pyMem(0x89, w, p, -mem.CellPrefixSize)
	done := t.pyJmp()
	t.a.patchRel32At(special, t.a.label())
	t.pyRegImm(8, w, pyRCImmortal)
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.patchRel32At(done, t.a.label())
	t.patchAll(none)
}

// pyStoreBarrier joins slow when a store of the value of kind register k and payload register p into
// the cell whose ref is in register c takes the write barrier in Go (py/runtime barrier): the cell is
// old and not remembered, and the value names a cell no count keeps (the kind table's
// model.KindBarrier) or an immortal object. It uses w.
func (t *tmpl) pyStoreBarrier(c, k, p, w byte, slow *[]int) {
	var free []int
	t.pyArenaMem(false, []byte{0x0F, 0xB6}, w, pcRSI, c, 1)             // movzx w, byte [rsi+c+1]: the cell's collector flags
	t.a.emit(0x40|w>>3, 0x83, 0xE0|w&7, mem.FlagOld|mem.FlagRemembered) // and w, old|remembered
	t.a.emit(0x40|w>>3, 0x83, 0xF8|w&7, mem.FlagOld)                    // cmp w, old
	free = append(free, t.a.jLongCond(0x85))
	t.a.emit(0x48|p>>3<<2|p>>3, 0x85, 0xC0|p&7<<3|p&7) // test p, p
	free = append(free, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0xF6}, 0, pcRSI, k, mem.HdrPyCounted) // test byte [rsi+k+table], KindBarrier
	t.a.emit(model.KindBarrier)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0xF6}, 0, pcRSI, k, mem.HdrPyCounted) // test byte [rsi+k+table], KindCounted
	t.a.emit(model.KindCounted)
	free = append(free, t.a.jLongCond(0x84))
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.patchAll(free)
}

// pyIncRefLive counts one more reference to the value of kind register k and payload register p, a
// live one: a mortal object's count goes up. It uses w.
func (t *tmpl) pyIncRefLive(k, p, w byte) {
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	immortal := t.a.jLongCond(0x85)
	t.pyRegImm(0, w, pyRCOne)
	t.pyMem(0x89, w, p, -mem.CellPrefixSize)
	t.a.patchRel32At(immortal, t.a.label())
	t.patchAll(none)
}

// pyDecRefCheck joins slow unless one reference fewer to the value of kind register k and payload
// register p leaves a counted object alive (decRef queues it in the zero table at zero): an uncounted
// value, an immortal object, or one counted more than the references the instruction lets go of, this
// one and the counted deaths'. It uses w.
//
// A template that owes checks its deaths after this reference goes, so only this one counts.
func (t *tmpl) pyDecRefCheck(k, p, w byte, slow *[]int) {
	if t.owe {
		t.pyAlive(k, p, w, 2, slow)
		return
	}
	t.pyAlive(k, p, w, 2+len(t.pyLoose), slow)
}

// pyAlive joins slow unless the value of kind register k and payload register p is uncounted, an
// immortal object or one counted at least n times. It uses w.
func (t *tmpl) pyAlive(k, p, w byte, n int, slow *[]int) {
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	none = append(none, t.a.jLongCond(0x85))
	t.pyRegImm(7, w, uint32(n)*pyRCOne)
	*slow = append(*slow, t.a.jLongCond(0x82)) // jb
	t.patchAll(none)
}

// pyAliveDecRef is pyAlive and then pyDecRef of the value in one test of its kind: one reference
// fewer, unless the object is counted fewer than n times, which joins slow with nothing changed. It
// uses w.
func (t *tmpl) pyAliveDecRef(k, p, w byte, n int, slow *[]int) {
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	none = append(none, t.a.jLongCond(0x85))
	t.pyRegImm(7, w, uint32(n)*pyRCOne)
	*slow = append(*slow, t.a.jLongCond(0x82)) // jb
	t.pyRegImm(5, w, pyRCOne)
	t.pyMem(0x89, w, p, -mem.CellPrefixSize)
	t.patchAll(none)
}

// pyAliveAmong is pyAlive for a value that is let go of along with the values of slots others: n is
// one more than the releases of its object, its own and those of the others that hold it (payload
// compares), so it stays alive through all of them. It uses R10 too.
func (t *tmpl) pyAliveAmong(k, p, w byte, others []uint16, slow *[]int) {
	if len(others) == 0 {
		t.pyAlive(k, p, w, 2, slow)
		return
	}
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	none = append(none, t.a.jLongCond(0x85))
	t.a.emit(0x41, 0xBA) // mov r10d, 2*pyRCOne
	t.a.u32(2 * pyRCOne)
	for _, r := range others {
		t.pcMem(true, []byte{0x3B}, p, pcRDI, slot(r)+payloadOff) // cmp p, the slot's payload
		t.a.emit(0x75, 7)                                         // jne past the add
		t.pyRegImm(0, 10, pyRCOne)                                // add r10, pyRCOne
	}
	t.a.emit(0x4C|w>>3, 0x39, 0xD0|w&7) // cmp w, r10
	*slow = append(*slow, t.a.jLongCond(0x82))
	t.patchAll(none)
}

// pyOldCheck joins slow unless the slot write over the old value of kind RBX and payload R8 leaves it
// alive (pyDecRefCheck); with counted deaths it must be uncounted, so the deaths' checks hold. It uses
// RAX, RCX and R11.
func (t *tmpl) pyOldCheck(slow *[]int) {
	if len(t.pyLoose) == 0 || t.owe {
		t.pyDecRefCheck(3, 8, 11, slow)
		return
	}
	t.a.emit(0x48, 0x89, 0xD8) // mov rax, rbx
	t.pyUncounted(slow)
}

// pyDecRef counts one reference fewer to the value of kind register k and payload register p, which
// pyDecRefCheck found leaves it alive. It uses w.
func (t *tmpl) pyDecRef(k, p, w byte) {
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.pyRegImm(8, w, pyRCImmortal)
	none = append(none, t.a.jLongCond(0x85))
	t.pyRegImm(5, w, pyRCOne)
	t.pyMem(0x89, w, p, -mem.CellPrefixSize)
	t.patchAll(none)
}

// pyElemSlot finds the element a small int index in R9 names in the list (or, with tuples, the tuple)
// of kind RAX and payload R8, the index's kind in RCX: R10 is then the element slot's arena offset less
// pyElemKind. A negative index counts from the end; any other container or index, or an index out of
// range, joins slow, and so does a store of slot val (val -1: no store) that takes the elements cell's
// barrier in Go (pyStoreBarrier). It uses R11, and R12 and R13 for a store.
func (t *tmpl) pyElemSlot(slow *[]int, tuples bool, val int) {
	t.pyCmpImm(pyKindC, model.KInt)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0x48, 0x81, 0xF8) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	elems := -1
	if tuples {
		list := t.a.jLongCond(0x84)
		t.a.emit(0x48, 0x81, 0xF8) // cmp rax, KTuple
		t.a.u32(uint32(model.KTuple))
		*slow = append(*slow, t.a.jLongCond(0x85))
		t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8
		elems = t.pyJmp()
		t.a.patchRel32At(list, t.a.label())
	} else {
		*slow = append(*slow, t.a.jLongCond(0x85))
	}
	// A list's elements are its object cell's internal cell.
	t.a.emit(0x46, 0x8B, 0x54, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r10d, [rsi+r8+internal]
	if val >= 0 {
		t.pyLoadReg(12, slot(uint16(val)))
		t.pyLoadReg(13, slot(uint16(val))+payloadOff)
		t.pyStoreBarrier(10, 12, 13, 11, slow)
	}
	if elems >= 0 {
		t.a.patchRel32At(elems, t.a.label())
	}
	t.a.emit(0x46, 0x8B, 0x5C, 0x16, mem.CellHeaderSize+value.ElemLengthOff) // mov r11d, [rsi+r10+length]
	t.a.emit(0x4D, 0x85, 0xC9)                                               // test r9, r9
	pos := t.a.jLongCond(0x89)
	t.a.emit(0x4D, 0x01, 0xD9) // add r9, r11
	t.a.patchRel32At(pos, t.a.label())
	t.a.emit(0x4D, 0x39, 0xD9) // cmp r9, r11
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.a.emit(0x49, 0xC1, 0xE1, 0x04) // shl r9, 4
	t.a.emit(0x4D, 0x01, 0xCA)       // add r10, r9
}

// pyElemOrDictSlot is pyElemSlot, or pyDictSlot when RAX holds a dict's kind, for a store of slot val
// or, with val -1, a get (which takes tuples too); a store to a dict also takes pyDictClassFree. A
// dict's key not a str, and a missing one, take missing when it is given.
func (t *tmpl) pyElemOrDictSlot(slow *[]int, val int, missing, nohash *[]int) {
	t.a.emit(0x48, 0x3D) // cmp rax, KDict
	t.a.u32(uint32(model.KDict))
	dict := t.a.jLongCond(0x84)
	t.pyElemSlot(slow, val < 0, val)
	done := t.pyJmp()
	t.a.patchRel32At(dict, t.a.label())
	if val >= 0 {
		t.pyDictClassFree(slow)
	}
	if missing != nil {
		t.pyCmpImm(pyKindC, value.KindString)
		*missing = append(*missing, t.a.jLongCond(0x85))
	}
	t.pyDictSlot(slow, missing, nohash, val)
	t.a.patchRel32At(done, t.a.label())
}

// pyGetItem is OpPyGetItem of a list or a tuple and a small int index, or of a dict and a str key
// (pyDictSlot) or another hashed key (pyDictKernel): the element or the value, counted one reference more, over slot a's old value,
// counted one fewer, as the slot write does. A result that dies at once hands off: the interpreter
// counts it up and down again.
func (t *tmpl) pyGetItem(a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow, a, c)
	t.pyLoad(b, c)
	calls := t.pySpecialCallCold(mem.PyCtorGetItemOff, b, c)
	t.pyOpKernel(jitcore.GenPyStrSubscr, []uint64{value.KindString}, a, b, c)
	t.pySubscrBase(&slow)
	// The dict kernel hashes a tuple too: one that dies here is let go of as any death, or joins slow.
	defer t.pyLooseOperands(b, c)()
	if !t.owe && t.pyTestedDeath(c) {
		t.pyUncountedReg(pcRCX, &slow)
	}
	hashed := t.pyDictHashed()
	var nohash []int
	t.pyElemOrDictSlot(&slow, -1, nil, &nohash)
	t.pyMem(0x8B, 12, 10, pyElemKind)
	t.pyMem(0x8B, 13, 10, pyElemKind+payloadOff)
	answer := 0
	t.pyDictKernelCold(jitcore.GenPyDictSubscr, append(hashed, nohash...), &answer)
	answer = t.a.label()
	t.pyWriteCounted(a, slow)
	if calls {
		// The continuation: __getitem__'s result, one reference, is in the out slot; slot a takes it
		// as the slot write does, and the operands that die are let go of as any death.
		t.t.Resume = t.a.label()
		t.done = true
		defer t.pyLooseOperands(b, c)()
		t.pyLoadReg(11, slot(a))
		t.pyLoadReg(8, slot(a)+payloadOff)
		t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP)) // mov rcx, [rsi+HdrStackSP]
		t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
		t.pyArenaMem(true, []byte{0x8B}, pcR10, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
		t.pyWriteOver(a)
	}
}

// pySpecialCall calls the special method at offset off of the plan of the class of the instance in
// slot obj (kind RAX, payload R8, after pyLoad) with the slots args, obj first, copied to its
// parameters, each counted one more, then the str pySpecialName names when it is set: a Python
// function the plan holds for the class's version tag that the call template's pyEnter enters. It returns the offset of the continuation's address in the
// call record, for the caller to patch, or -1 when the template makes no calls (an instruction
// without one). Any other value and a class without such a plan for its version fall through with RAX,
// R8, RCX and R9 as pyLoad left them; a dead operand and a call pyEnter would not enter join slow.
func (t *tmpl) pySpecialCall(off uint32, slow *[]int, obj uint16, args ...uint16) int {
	if !t.pyCalls {
		return -1
	}
	var other []int
	t.a.emit(0x48, 0x3D) // cmp rax, KObj
	t.a.u32(uint32(model.KObj))
	other = append(other, t.a.jLongCond(0x85))
	cont := t.pySpecialEnter(off, slow, &other, obj, args...)
	t.patchAll(other)
	return cont
}

// pySpecialCallCold is pySpecialCall with the call in the cold part, an instance's jump to it the
// only code inline, for a template whose handoff starts its cold part: true when the template makes
// calls, its continuation (Template.Resume) set by the time the cold part is placed.
func (t *tmpl) pySpecialCallCold(off uint32, obj uint16, args ...uint16) bool {
	if !t.pyCalls {
		return false
	}
	t.a.emit(0x48, 0x3D) // cmp rax, KObj
	t.a.u32(uint32(model.KObj))
	inst := t.a.jLongCond(0x84)
	back := t.a.label()
	args = slices.Clone(args)
	t.outOfLine([]int{inst}, func() {
		var slow, other []int
		cont := t.pySpecialEnter(off, &slow, &other, obj, args...)
		t.a.patchRel32At(cont, t.t.Resume)
		t.patchTo(other, back)
		t.patchTo(slow, t.cold)
	})
	return true
}

// pySpecialEnter is pySpecialCall's call of an instance's special method, the jumps of anything
// else in other.
func (t *tmpl) pySpecialEnter(off uint32, slow, other *[]int, obj uint16, args ...uint16) int {
	t.pyArenaMem(true, []byte{0x8B}, pcR10, pcRSI, pcR8, mem.CellHeaderSize+value.PyInstClassOff) // mov r10, the class's kind
	t.a.emit(0x49, 0x81, 0xFA)                                                                    // cmp r10, KClass
	t.a.u32(uint32(model.KClass))
	*other = append(*other, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR8, mem.CellHeaderSize+value.PyInstClassOff+payloadOff) // mov r10d, the class
	t.pyArenaMem(false, []byte{0x8B}, pcR11, pcRSI, pcR10, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)  // mov r11d, its plan
	t.a.emit(0x45, 0x85, 0xDB)                                                                                // test r11d, r11d
	*other = append(*other, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x8B}, pcR13, pcRSI, pcR11, mem.PyCtorVersionOff)                                // mov r13d, its version tag
	t.pyArenaMem(false, []byte{0x3B}, pcR13, pcRSI, pcR10, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff) // cmp r13d, the class's
	*other = append(*other, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pcR10, pcRSI, pcR11, off) // mov r10d, the method
	t.a.emit(0x45, 0x85, 0xD2)                                  // test r10d, r10d
	*other = append(*other, t.a.jLongCond(0x84))
	for _, s := range args {
		t.pyLoadReg(pcR12, slot(s))
		t.pyLoadReg(pcR13, slot(s)+payloadOff)
		t.pyIncRefCheck(pcR12, pcR13, pcRCX, slow)
	}
	t.pySpecial = append(append(t.pySpecial[:0], obj), args...)
	n := len(t.pySpecial)
	if t.pySpecialName != 0 {
		n++
	}
	cont := t.pyEnter(false, false, 0, obj, uint16(n), t.pyPC, false, slow)
	t.pySpecial = t.pySpecial[:0]
	return cont
}

// pySeqAddKinds are the kinds of a left operand whose + PyOpAdd answers: strs, lists and tuples,
// but a list's += extends it.
func (t *tmpl) pySeqAddKinds() []uint64 {
	if t.pyInPlace {
		return []uint64{value.KindString, model.KTuple}
	}
	return []uint64{value.KindString, model.KList, model.KTuple}
}

// pyOpKernel runs kernel k, in the cold part, on slots b and c when slot b's value (kind RAX, after
// pyLoad) is of one of kinds, and writes its answer to slot a as the slot write does (pyWriteCountedNext): an op its own
// path leaves to Go. A kernel that declines hands off; a kernel's answer is never a dead object, so
// the write's checks hold. A target among the deaths keeps the handoff; an operand among them that
// the template's own path takes for uncounted (pyDeathsCheck's tested) is let go of as any other
// death, which in a template that does not owe must be uncounted. Any other kind falls through with
// the operands' registers as they were.
func (t *tmpl) pyOpKernel(k jitcore.HandKernel, kinds []uint64, a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		return
	}
	var hit []int
	for _, kind := range kinds {
		t.a.emit(0x48, 0x3D) // cmp rax, kind
		t.a.u32(uint32(kind))
		hit = append(hit, t.a.jLongCond(0x84))
	}
	t.outOfLine(hit, func() {
		var slow []int
		t.pyLoad(b, c)
		defer t.pyLooseOperands(b, c)()
		if !t.owe {
			if t.pyTestedDeath(b) {
				t.pyUncountedReg(pyKindB, &slow)
			}
			if t.pyTestedDeath(c) {
				t.pyUncountedReg(pyKindC, &slow)
			}
		}
		t.pyRunKernel(k, &slow, [2]byte{pcRAX, pcR8}, [2]byte{pcRCX, pcR9})
		t.pyWriteCountedNext(a, &slow)
		t.patchAll(slow)
		t.handoff()
	})
}

// pyTestedDeath is whether slot r dies at the instruction and pyDeathsCheck took it for uncounted.
func (t *tmpl) pyTestedDeath(r uint16) bool {
	return slices.Contains(t.deaths, r) && !slices.Contains(t.pyLoose, r)
}

// pyLooseOperands makes slots b and c, where a template that owes finds them among its deaths, loose
// ones (pyDeathsCheck), checked and let go of past the writes: what it returns puts the deaths' plan
// back.
func (t *tmpl) pyLooseOperands(b, c uint16) func() {
	if !t.owe {
		return func() {}
	}
	loose, check := slices.Clone(t.pyLoose), slices.Clone(t.pyCheck)
	for _, r := range []uint16{b, c} {
		if t.pyTestedDeath(r) {
			t.pyLoose = append(t.pyLoose, r)
			t.pyCheck = append(t.pyCheck, r)
		}
	}
	return func() { t.pyLoose, t.pyCheck = loose, check }
}

// pyGetSlice is OpPyGetSlice: slot b's slice by slots c to c+2 (start, stop and step) into slot a, in
// jitcore's PyGetSlice, past the check that slot a's old value outlives the write; a kernel that
// declines hands off, as does a target that dies at once.
func (t *tmpl) pyGetSlice(a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyLoad(b, c)
	t.pyRunKernelFrom(jitcore.GenPyGetSlice, &slow, [][2]byte{{pcRAX, pcR8}, {pcRCX, pcR9}}, c+1, c+2)
	t.pyWriteCounted(a, slow)
}

// pySetSlice is OpPySetSlice: slot a's slice by slots b to b+2 takes slot c's items, in jitcore's
// PySetSlice; a kernel that declines hands off.
func (t *tmpl) pySetSlice(a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyRunKernelFrom(jitcore.GenPySetSlice, &slow, nil, a, b, b+1, b+2, c)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
	t.handoff()
}

// pyExcMatch is OpPyExcMatch: slot a takes whether the exception in slot b matches the except
// clause's class or tuple of classes in slot c, in jitcore's PyExcMatch, as the slot write does; a
// kernel that declines hands off, as does a target that dies at once.
func (t *tmpl) pyExcMatch(a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyRunKernelFrom(jitcore.GenPyExcMatch, &slow, nil, b, c)
	t.pyWriteCounted(a, slow)
}

// pyBuildDict is OpPyBuildDict: slot a takes the dict of slots b to b+2c-1's c pairs, built in
// jitcore's PyBuildDict, as the slot write does; a kernel that declines hands off, as does a target
// that dies at once.
func (t *tmpl) pyBuildDict(a, b, c uint16) {
	if slices.Contains(t.deaths, a) || c > pyMaxDisplay {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow)
	slots := make([]uint16, 2*c)
	for i := range slots {
		slots[i] = b + uint16(i)
	}
	t.pyRunKernelFrom(jitcore.GenPyBuildDict, &slow, nil, slots...)
	t.pyWriteCounted(a, slow)
}

// pyMaxDisplay is the most pairs jitcore's PyBuildDict builds.
const pyMaxDisplay = 8

// pyRegion is the bytes of a kernel's operand region of n arguments past the out slot and the entry:
// the receiver, the callee and the arguments, two values' room at least.
func pyRegion(n int) uint32 { return uint32(32 + 16*max(n, 2)) }

// pyRunKernel runs kernel k on an operand region past the out slot: the receiver and the callee
// unbound, then the arguments, each the value of a kind and a payload register of args (not R10 or
// R11). A region past the stack's limit joins slow; a kernel that declines hands the instruction off
// with nothing changed. Its answer is then in R12 and R13. It uses RAX, RCX, R8 and R10 to R13.
func (t *tmpl) pyRunKernel(k jitcore.HandKernel, slow *[]int, args ...[2]byte) {
	t.pyRunKernelFrom(k, slow, args)
}

// pyRunKernelFrom is pyRunKernel with the arguments of regs and then window slots' values: RDX holds
// the constant pool, so a kernel's third and later arguments come from their slots.
func (t *tmpl) pyRunKernelFrom(k jitcore.HandKernel, slow *[]int, args [][2]byte, slots ...uint16) {
	t.pyKernelCall(k, slow, args, slots, t.handoff)
}

// pyKernelCall is pyRunKernelFrom whose decline runs decline's code, out of line.
func (t *tmpl) pyKernelCall(k jitcore.HandKernel, slow *[]int, args [][2]byte, slots []uint16, decline func()) {
	n := len(args) + len(slots)
	t.pcMem(true, []byte{0x8B}, pcR10, pcRSI, mem.HdrStackSP) // mov r10, sp
	t.a.emit(0x49, 0x83, 0xC2, byte(mem.FrameHeaderSize+32))  // add r10, past the out slot and the entry
	t.a.emit(0x4D, 0x8D, 0x9A)                                // lea r11, [r10+the region's size]: its end
	t.a.u32(pyRegion(n))
	t.pcMem(true, []byte{0x3B}, pcR11, pcRSI, mem.HdrStackLimit)
	*slow = append(*slow, t.a.jLongCond(0x87))
	t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
	for _, at := range []uint32{0, 16} {
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, at) // the receiver and the callee unbound
	}
	for i, a := range args {
		t.pyArenaMem(true, []byte{0x89}, a[0], pcRSI, pcR10, uint32(32+16*i))
		t.pyArenaMem(true, []byte{0x89}, a[1], pcRSI, pcR10, uint32(40+16*i))
	}
	for i, sl := range slots {
		t.a.emit(0xF3, 0x0F, 0x6F, 0x87) // movdqu xmm0, [rdi+the slot]
		t.a.u32(slot(sl))
		t.a.emit(0xF3)
		t.pyArenaMem(false, []byte{0x0F, 0x7F}, 0, pcRSI, pcR10, uint32(32+16*(len(args)+i)))
	}
	t.pyArenaMem(true, []byte{0x8D}, pcR8, pcRSI, pcR10, 0) // lea r8, [rsi+r10]
	t.a.emit(0x49, 0x29, 0xF8)                              // sub r8, rdi: the region's offset from the window
	t.a.emit(0x48, 0xB9)                                    // mov rcx, the arguments
	t.a.u64(uint64(n) << 32)
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRSI, mem.HdrJitCore)
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRAX, uint32(k)*8) // mov rax, the kernel
	t.a.emit(0x4C, 0x8D, 0x1D)                             // lea r11, [rip+answer]
	answer := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	// The decline, HandoffLen bytes before the answer: a jump to its code in the cold part.
	t.outOfLine([]int{t.pyJmp()}, decline)
	t.a.emit(0x66, 0x0F, 0x1F, 0x44, 0x00, 0x00) // nop word [rax+rax]
	t.a.patchRel32At(answer, t.a.label())
	t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
	t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR13, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
}

// pyDictHashed returns the jumps taken for a dict (kind RAX, ref R8) and a key of a kind its kernels
// hash (kind RCX, payload R9) other than a str; any other operands fall through.
func (t *tmpl) pyDictHashed() (hashed []int) {
	t.a.emit(0x48, 0x3D) // cmp rax, KDict
	t.a.u32(uint32(model.KDict))
	other := t.a.jLongCond(0x85)
	for _, kind := range []uint64{model.KTuple, model.KInt, model.KNone, model.KBool} {
		t.a.emit(0x48, 0x81, 0xF9) // cmp rcx, kind
		t.a.u32(uint32(kind))
		hashed = append(hashed, t.a.jLongCond(0x84))
	}
	t.a.patchRel32At(other, t.a.label())
	return hashed
}

// pyDictKernelCold runs kernel k (jitcore.GenPyDictSubscr or GenPyDictHas), in the cold part which
// the jumps at sites enter, on an operand region past the out slot: the dict of ref R8 and the key of
// kind RCX and payload R9 its arguments. Its answer, kind R12 and payload R13, goes on at *answer, set
// by the time the cold part is placed; a kernel that declines, and a missing key, hand off.
func (t *tmpl) pyDictKernelCold(k jitcore.HandKernel, sites []int, answer *int) {
	t.outOfLine(sites, func() {
		var slow []int
		t.a.emit(0xB8) // mov eax, KDict
		t.a.u32(uint32(model.KDict))
		t.pyRunKernel(k, &slow, [2]byte{pcRAX, pcR8}, [2]byte{pcRCX, pcR9})
		t.a.emit(0x49, 0x83, 0xFC, byte(value.KindMissing)) // cmp r12, KindMissing
		slow = append(slow, t.a.jLongCond(0x84))
		t.a.patchRel32At(t.pyJmp(), *answer)
		t.patchAll(slow)
		t.handoff()
	})
}

// pyWriteCounted writes the value of kind R12 and payload R13 to slot a as the interpreter's slot
// write does: the value counted one reference more, the slot's old value one fewer. An old value whose
// count would reach zero or a dead new one joins slow, which hands off after it; then the deaths go
// and the code goes on to the next instruction. It uses RAX, RCX, RBX, R8 and R11.
func (t *tmpl) pyWriteCounted(a uint16, slow []int) {
	t.pyWriteCountedNext(a, &slow)
	t.coldFrom(slow)
	t.handoff()
}

// pyWriteCountedNext is pyWriteCounted's write and its jump to the next instruction, the branches
// that join slow left to the caller.
func (t *tmpl) pyWriteCountedNext(a uint16, slow *[]int) {
	t.pyLoadReg(3, slot(a))
	t.pyLoadReg(8, slot(a)+payloadOff)
	switch {
	case !t.owe && len(t.pyLoose) == 0 && !t.inline:
		t.pyCallStub(jitcore.HandPyCountedSwap)
		*slow = append(*slow, t.a.jLongCond(0x85))
	case !t.owe:
		t.pyOldCheck(slow)
		fallthrough
	default:
		t.pyIncRef(12, 13, 11, slow)
	}
	t.pyStoreReg(12, slot(a))
	t.pyStoreReg(13, slot(a)+payloadOff)
	var last []int
	if t.owe {
		t.pyAlive(3, 8, 11, 2, &last)
	}
	if t.owe || len(t.pyLoose) > 0 || t.inline {
		t.pyDecRef(3, 8, 11)
	}
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	if t.owe {
		t.outOfLine(last, func() {
			t.pyStoreArena(3, mem.HdrPyOwed)
			t.pyStoreArena(8, mem.HdrPyOwed+payloadOff)
			t.pyDropOwed(nil)
			t.owed()
		})
	}
}

// pyDropKinds are the kinds of the values jitcore's PyDrop frees.
var pyDropKinds = []uint64{model.KTuple, model.KList, model.KDict, model.KIter, model.KDictView, model.KRange}

// pyDropOwed frees the old value of kind RBX and payload R8 a write left at zero, owed to Go at
// mem.HdrPyOwed, in jitcore's PyDrop: then the deaths go and the code goes on to the next
// instruction, then running first when it is not nil. Any other kind, and a value the kernel
// declines, fall to the owed exit that follows.
func (t *tmpl) pyDropOwed(then func()) {
	var other []int
	t.a.emit(0x48, 0x89, 0xD8) // mov rax, rbx
	var hit []int
	for _, kind := range pyDropKinds {
		t.a.emit(0x48, 0x3D) // cmp rax, kind
		t.a.u32(uint32(kind))
		hit = append(hit, t.a.jLongCond(0x84))
	}
	other = append(other, t.pyJmp())
	t.patchAll(hit)
	t.pyKernelCall(jitcore.GenPyDrop, &other, [][2]byte{{pcRBX, pcR8}}, nil, t.owed)
	t.a.emit(0x31, 0xC0) // xor eax, eax
	t.pyStoreArena(0, mem.HdrPyOwed)
	t.pyStoreArena(0, mem.HdrPyOwed+payloadOff)
	if then != nil {
		then()
	}
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(other)
}

// pySetItem is OpPySetItem of a list and a small int index, or of a dict, not a class's, and a str
// key it holds (pyDictSlot): the element or value slot takes slot c's value, counted one reference
// more, and lets go of the old one, as setSlot and tableStore do; an old value whose count would
// reach zero hands off.
func (t *tmpl) pySetItem(a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, b)
	t.pyLoad(a, b)
	calls := t.pySpecialCallCold(mem.PyCtorSetItemOff, a, b, c)
	t.pySubscrBase(&slow)
	var store []int
	t.pyElemOrDictSlot(&slow, int(c), &store, &store)
	t.pyMem(0x8B, 11, 10, pyElemKind)
	t.pyMem(0x8B, 8, 10, pyElemKind+payloadOff)
	t.pyLoadReg(12, slot(c))
	t.pyLoadReg(13, slot(c)+payloadOff)
	t.pySwapCounts(11, 8, 9, &slow, func() {
		t.pyMem(0x89, 12, 10, pyElemKind)
		t.pyMem(0x89, 13, 10, pyElemKind+payloadOff)
	})
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(slow)
	t.handoff()
	t.patchAll(store)
	var kslow []int
	t.pyLoad(a, b)
	t.pySubscrBase(&kslow)
	// The store kernel takes any key it hashes, a tuple, a function, a class or a module too: one
	// that dies here is let go of as any death, or joins slow.
	restore := t.pyLooseOperands(b, c)
	if !t.owe && t.pyTestedDeath(b) {
		t.pyUncountedReg(pcRCX, &kslow)
	}
	t.pyRunKernelFrom(jitcore.GenPyDictStore, &kslow, [][2]byte{{pcRAX, pcR8}, {pcRCX, pcR9}}, c)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	restore()
	t.patchAll(kslow)
	t.handoff()
	if calls {
		// The continuation: __setitem__ returned None, which the store drops, and the deaths go as
		// any store's; another result is Go's to let go of.
		t.t.Resume = t.a.label()
		t.done = true
		defer t.pyLooseOperands(b, c)()
		t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP)) // mov rcx, [rsi+HdrStackSP]
		t.pyArenaMem(true, []byte{0x8B}, pcRAX, pcRSI, pcRCX, mem.FrameHeaderSize)
		t.a.emit(0x48, 0x3D) // cmp rax, KNone
		t.a.u32(uint32(model.KNone))
		other := t.a.jLongCond(0x85)
		t.pyRelease()
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
		t.a.patchRel32At(other, t.a.label())
		t.handoff()
	}
}

// pyIs is OpPyIs: whether slots b and c hold the same value, kind and payload.
func (t *tmpl) pyIs(a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a)
	t.pyLoad(b, c)
	t.a.emit(0x48, 0x31, 0xC8)       // xor rax, rcx
	t.a.emit(0x4D, 0x31, 0xC8)       // xor r8, r9
	t.a.emit(0x4C, 0x09, 0xC0)       // or rax, r8
	t.a.emit(0x45, 0x31, 0xD2)       // xor r10d, r10d
	t.a.emit(0x48, 0x85, 0xC0)       // test rax, rax
	t.a.emit(0x41, 0x0F, 0x94, 0xC2) // sete r10b
	t.pyKind(model.KBool)
	t.pyWrite(a, slow)
}

// The fields of an iterator record (records.go): an elements cell whose slot 0 holds the variant,
// slot 1 the sequence and slot 2 the position, model.RecIter's.
const (
	pyIterVariant = pyElemKind + payloadOff
	pyIterSeq     = pyElemKind + mem.SlotSize
	pyIterPos     = pyElemKind + 2*mem.SlotSize + payloadOff
)

// pyChainCur is the field of an itertools.chain's record (model.RecTool) holding its current
// iterator: slot 4, after the kind, the integer and the source.
const pyChainCur = pyElemKind + 4*mem.SlotSize

// The fields of a range (records.go), model.RecRange's: slots 1 to 3 hold start, stop and step.
const (
	pyRangeStart = pyElemKind + mem.SlotSize
	pyRangeStop  = pyRangeStart + mem.SlotSize
	pyRangeStep  = pyRangeStop + mem.SlotSize
)

// pyForIter is OpPyForIter of a forward iterator (model.RecIter) over a list, a tuple or a range of
// small ints, as next does: the next element into slot c, counted as the slot write counts it, and the
// position past it. Past a list's or a tuple's end the position becomes done (py/runtime iterDone,
// -1), past a range's it stays, and the loop exits to the branch target. An itertools.chain steps its
// current iterator when that is one over a list or a tuple. Any other iterator steps in a kernel
// (pyIterKernel); one that declines, and a target that dies at once, hand off.
func (t *tmpl) pyForIter(b, c uint16) {
	if slices.Contains(t.deaths, c) {
		t.handoff()
		return
	}
	var slow, kslow, exhausted []int
	t.pyDeathsCheck(&slow, c)
	t.pyLoadReg(0, slot(b))
	t.pyLoadReg(8, slot(b)+payloadOff)
	t.a.emit(0x48, 0x3D) // cmp rax, KIter
	t.a.u32(uint32(model.KIter))
	notIter := t.a.jLongCond(0x85)
	t.a.emit(0x42, 0x0F, 0xB6, 0x4C, 0x06, pyIterVariant) // movzx ecx, byte [rsi+r8+variant]
	t.a.emit(0x48, 0x81, 0xF9)                            // cmp rcx, RecRevIter
	t.a.u32(uint32(model.RecRevIter))
	reversed := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x81, 0xF9) // cmp rcx, RecIter
	t.a.u32(uint32(model.RecIter))
	chain := t.a.jLongCond(0x85)
	t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8: the record
	t.pyMem(0x8B, 0, 10, pyIterSeq)
	t.pyMem(0x8B, 8, 10, pyIterSeq+payloadOff)
	t.pyMem(0x8B, 9, 10, pyIterPos)
	t.a.emit(0x48, 0x3D) // cmp rax, KRange
	t.a.u32(uint32(model.KRange))
	isRange := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	list := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KTuple
	t.a.u32(uint32(model.KTuple))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x89, 0xC3) // mov r11, r8
	elems := t.pyJmp()
	t.a.patchRel32At(list, t.a.label())
	t.a.emit(0x46, 0x8B, 0x5C, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r11d, [rsi+r8+internal]
	t.a.patchRel32At(elems, t.a.label())
	t.a.emit(0x42, 0x8B, 0x4C, 0x1E, mem.CellHeaderSize+value.ElemLengthOff) // mov ecx, [rsi+r11+length]
	t.a.emit(0x49, 0x39, 0xC9)                                               // cmp r9, rcx: a done position is past every length, unsigned
	end := t.a.jLongCond(0x83)
	t.a.emit(0x4C, 0x89, 0xC8)       // mov rax, r9
	t.a.emit(0x48, 0xC1, 0xE0, 0x04) // shl rax, 4
	t.a.emit(0x49, 0x01, 0xC3)       // add r11, rax
	t.a.emit(0x49, 0xFF, 0xC1)       // inc r9
	t.pyMem(0x8B, 12, 11, pyElemKind)
	t.pyMem(0x8B, 13, 11, pyElemKind+payloadOff)
	write := t.pyJmp()

	// A range of small ints yields start+pos*step while that is short of stop.
	t.a.patchRel32At(isRange, t.a.label())
	t.a.emit(0x4D, 0x85, 0xC9)                         // test r9, r9
	exhausted = append(exhausted, t.a.jLongCond(0x88)) // done
	t.a.emit(0x4D, 0x89, 0xC3)                         // mov r11, r8: the range
	for _, f := range []byte{pyRangeStart, pyRangeStop, pyRangeStep} {
		t.a.emit(0x4A, 0x83, 0x7C, 0x1E, f, byte(model.KInt)) // cmp qword [rsi+r11+f], KInt
		slow = append(slow, t.a.jLongCond(0x85))              // a range of big ints
	}
	t.pyMem(0x8B, 12, 11, pyRangeStart+payloadOff)
	t.pyMem(0x8B, 3, 11, pyRangeStop+payloadOff)
	t.pyMem(0x8B, 1, 11, pyRangeStep+payloadOff)
	t.a.emit(0x4D, 0x89, 0xCD)       // mov r13, r9
	t.a.emit(0x4C, 0x0F, 0xAF, 0xE9) // imul r13, rcx
	slow = append(slow, t.a.jLongCond(0x80))
	t.a.emit(0x4D, 0x01, 0xE5) // add r13, r12
	slow = append(slow, t.a.jLongCond(0x80))
	t.a.emit(0x48, 0x85, 0xC9) // test rcx, rcx
	down := t.a.jLongCond(0x88)
	t.a.emit(0x49, 0x39, 0xDD)                         // cmp r13, rbx
	exhausted = append(exhausted, t.a.jLongCond(0x8D)) // jge
	inRange := t.pyJmp()
	t.a.patchRel32At(down, t.a.label())
	t.a.emit(0x49, 0x39, 0xDD)                         // cmp r13, rbx
	exhausted = append(exhausted, t.a.jLongCond(0x8E)) // jle
	t.a.patchRel32At(inRange, t.a.label())
	t.a.emit(0x49, 0xFF, 0xC1) // inc r9
	t.a.emit(0x41, 0xBC)       // mov r12d, KInt
	t.a.u32(uint32(model.KInt))

	t.a.patchRel32At(write, t.a.label())
	writeAt := t.a.label()
	toWrite := func() {
		t.a.emit(0xE9) // jmp rel32: the write
		at := t.a.label()
		t.a.u32(0)
		t.a.patchRel32At(at, writeAt)
	}
	t.pyLoadReg(3, slot(c))
	t.pyLoadReg(8, slot(c)+payloadOff)
	store := func() {
		t.pyMem(0x89, 9, 10, pyIterPos)
		t.pyStoreReg(12, slot(c))
		t.pyStoreReg(13, slot(c)+payloadOff)
	}
	if t.owe || len(t.pyLoose) == 0 {
		t.pySwapCounts(3, 8, 11, &slow, store)
	} else {
		t.pyOldCheck(&slow)
		t.pyIncRef(12, 13, 11, &slow)
		store()
		t.pyDecRef(3, 8, 11)
	}
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)

	// A reversed list's iterator (RecRevIter) counts its position down: the element before it, the
	// end at position 0 or past, a list that shrank below the position left to Go; a reversed tuple's
	// steps in the kernel. They, the other iterators and the end are in the cold part.
	t.coldFrom([]int{reversed})
	t.a.emit(0x4D, 0x89, 0xC2)                                                  // mov r10, r8: the record
	t.a.emit(0x42, 0x83, 0x7C, 0x16, mem.CellHeaderSize+value.ElemLengthOff, 3) // cmp dword [rsi+r10+length], 3
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyMem(0x8B, 0, 10, pyIterSeq)
	t.pyMem(0x8B, 8, 10, pyIterSeq+payloadOff)
	t.pyMem(0x8B, 9, 10, pyIterPos)
	t.a.emit(0x48, 0x3D) // cmp rax, KList: another sequence's is the kernel's
	t.a.u32(uint32(model.KList))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
	revEnd := t.a.jLongCond(0x8E)
	t.a.emit(0x46, 0x8B, 0x5C, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r11d, [rsi+r8+internal]
	t.a.emit(0x42, 0x8B, 0x4C, 0x1E, mem.CellHeaderSize+value.ElemLengthOff)  // mov ecx, [rsi+r11+length]
	t.a.emit(0x49, 0x39, 0xC9)                                                // cmp r9, rcx
	slow = append(slow, t.a.jLongCond(0x87))
	t.a.emit(0x49, 0xFF, 0xC9)       // dec r9
	t.a.emit(0x4C, 0x89, 0xC8)       // mov rax, r9
	t.a.emit(0x48, 0xC1, 0xE0, 0x04) // shl rax, 4
	t.a.emit(0x49, 0x01, 0xC3)       // add r11, rax
	t.pyMem(0x8B, 12, 11, pyElemKind)
	t.pyMem(0x8B, 13, 11, pyElemKind+payloadOff)
	toWrite()

	// An itertools.chain whose current iterator is a forward one over a list or a tuple steps that
	// iterator; its end, where the chain takes its next iterable, and any other chain are the kernel's.
	t.a.patchRel32At(chain, t.a.label())
	t.a.emit(0x48, 0x81, 0xF9) // cmp rcx, RecTool
	t.a.u32(uint32(model.RecTool))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x42, 0x83, 0x7C, 0x06, mem.CellHeaderSize+value.ElemLengthOff, 5) // cmp dword [rsi+r8+length], 5
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4A, 0x83, 0x7C, 0x06, pyIterSeq+payloadOff, model.ToolChain) // cmp qword [rsi+r8+kind], ToolChain
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4A, 0x81, 0x7C, 0x06, pyChainCur) // cmp qword [rsi+r8+current], KIter
	t.a.u32(uint32(model.KIter))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.pyMem(0x8B, 8, 8, pyChainCur+payloadOff)
	t.a.emit(0x42, 0x0F, 0xB6, 0x4C, 0x06, pyIterVariant) // movzx ecx, byte [rsi+r8+variant]
	t.a.emit(0x48, 0x81, 0xF9)                            // cmp rcx, RecIter
	t.a.u32(uint32(model.RecIter))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8: the current iterator
	t.pyMem(0x8B, 0, 10, pyIterSeq)
	t.pyMem(0x8B, 8, 10, pyIterSeq+payloadOff)
	t.pyMem(0x8B, 9, 10, pyIterPos)
	t.a.emit(0x48, 0x3D) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	chainList := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KTuple
	t.a.u32(uint32(model.KTuple))
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x89, 0xC3) // mov r11, r8
	chainElems := t.pyJmp()
	t.a.patchRel32At(chainList, t.a.label())
	t.a.emit(0x46, 0x8B, 0x5C, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r11d, [rsi+r8+internal]
	t.a.patchRel32At(chainElems, t.a.label())
	t.a.emit(0x42, 0x8B, 0x4C, 0x1E, mem.CellHeaderSize+value.ElemLengthOff) // mov ecx, [rsi+r11+length]
	t.a.emit(0x49, 0x39, 0xC9)                                               // cmp r9, rcx
	kslow = append(kslow, t.a.jLongCond(0x83))                               // jae: the kernel takes the next iterable
	t.a.emit(0x4C, 0x89, 0xC8)                                               // mov rax, r9
	t.a.emit(0x48, 0xC1, 0xE0, 0x04)                                         // shl rax, 4
	t.a.emit(0x49, 0x01, 0xC3)                                               // add r11, rax
	t.a.emit(0x49, 0xFF, 0xC1)                                               // inc r9
	t.pyMem(0x8B, 12, 11, pyElemKind)
	t.pyMem(0x8B, 13, 11, pyElemKind+payloadOff)
	toWrite()
	t.a.patchRel32At(revEnd, t.a.label())
	t.a.patchRel32At(end, t.a.label())
	// The end of an iterator holding a list subclass's instance (ownedIter) lets go of it: Go's.
	t.a.emit(0x42, 0x83, 0x7C, 0x16, mem.CellHeaderSize+value.ElemLengthOff, 3) // cmp dword [rsi+r10+length], 3
	kslow = append(kslow, t.a.jLongCond(0x85))
	t.a.emit(0x4A, 0xC7, 0x44, 0x16, pyIterPos, 0xFF, 0xFF, 0xFF, 0xFF) // mov qword [rsi+r10+pos], -1
	t.patchAll(exhausted)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the target
	t.edge(EdgeToTarget)
	t.pyIterKernel(b, c, kslow, slow)
	t.pyForIterGen(c, notIter)
}

// pyIterKernel is pyForIter's step of an iterator its own path leaves (kslow's branches), jitcore's
// PyIterNext, past the check that slot c's old value outlives the write: the item into slot c, or at
// the end the branch to the target. The kernel answers no dead object and lets go of nothing an item
// leaves, so the write's checks past it hold. Slow's branches hand off.
func (t *tmpl) pyIterKernel(b, c uint16, kslow, slow []int) {
	t.patchAll(kslow)
	t.pyLoadReg(3, slot(c))
	t.pyLoadReg(8, slot(c)+payloadOff)
	t.pyOldCheck(&slow)
	t.pyLoadReg(0, slot(b))
	t.pyLoadReg(8, slot(b)+payloadOff)
	t.pyRunKernel(jitcore.GenPyIterNext, &slow, [2]byte{pcRAX, pcR8})
	t.a.emit(0x49, 0x83, 0xFC, byte(value.KindMissing)) // cmp r12, KindMissing
	item := t.a.jLongCond(0x85)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the target
	t.edge(EdgeToTarget)
	t.a.patchRel32At(item, t.a.label())
	t.pyWriteCounted(c, slow)
}

// pyBits is &, |, ^, << and >> of two small ints (smallBits): & | ^ always small; >> by a count past 63
// as by 63; << while the result stays small. A negative count hands off for the ValueError, a larger
// << for the big int. A shift's count is in CL.
func (t *tmpl) pyBits(op bytecode.Op, a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b, c)
	t.pyLoad(b, c)
	slow = append(slow, t.pyBothInt()...)
	t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8
	switch op {
	case bytecode.OpPyAnd:
		t.a.emit(0x4D, 0x21, 0xCA) // and r10, r9
	case bytecode.OpPyOr:
		t.a.emit(0x4D, 0x09, 0xCA) // or r10, r9
	case bytecode.OpPyXor:
		t.a.emit(0x4D, 0x31, 0xCA) // xor r10, r9
	case bytecode.OpPyRShift:
		t.a.emit(0x4D, 0x85, 0xC9) // test r9, r9
		slow = append(slow, t.a.jLongCond(0x88))
		t.a.emit(0x4C, 0x89, 0xC9)     // mov rcx, r9
		t.a.emit(0x48, 0x83, 0xF9, 63) // cmp rcx, 63
		le := t.a.jLongCond(0x86)      // jbe
		t.a.emit(0xB9, 63, 0, 0, 0)    // mov ecx, 63
		t.a.patchRel32At(le, t.a.label())
		t.a.emit(0x49, 0xD3, 0xFA) // sar r10, cl
	case bytecode.OpPyLShift:
		t.a.emit(0x49, 0x83, 0xF9, 62)           // cmp r9, 62
		slow = append(slow, t.a.jLongCond(0x87)) // ja: a negative count is past 62 unsigned
		t.a.emit(0x4C, 0x89, 0xC9)               // mov rcx, r9
		t.a.emit(0x49, 0xD3, 0xE2)               // shl r10, cl
		t.a.emit(0x4D, 0x89, 0xD3)               // mov r11, r10
		t.a.emit(0x49, 0xD3, 0xFB)               // sar r11, cl
		t.a.emit(0x4D, 0x39, 0xC3)               // cmp r11, r8
		slow = append(slow, t.a.jLongCond(0x85))
		t.pySmall(&slow)
	}
	t.pyKind(model.KInt)
	t.pyWrite(a, slow)
}

// pyBuildSet is OpPyBuildSet of the c slots from b, at most value.PTMaxNew (none for a
// comprehension's set), by its kernel (jitcore.GenPyBuildSet): the new set, counted, over slot
// a's old value. A constant display, a longer one and a set that dies at once hand off.
func (t *tmpl) pyBuildSet(a, b, c uint16) {
	if c > value.PTMaxNew || slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow)
	items := make([]uint16, c)
	for i := range items {
		items[i] = b + uint16(i)
	}
	t.pyRunKernelFrom(jitcore.GenPyBuildSet, &slow, nil, items...)
	t.pyWriteCounted(a, slow)
}

// pyKernelOp is an instruction of slots a and b that kernel k does whole, whose None it drops:
// OpPySetAdd (set.add), OpPyListExtend (list.extend) and OpPyDictMerge. A kernel that declines hands
// off.
func (t *tmpl) pyKernelOp(k jitcore.HandKernel, a, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyKernelNext(k, &slow, a, b)
	t.patchAll(slow)
	t.handoff()
}

// pyKernelNext runs kernel k on the slots' values, lets go of the deaths and goes on to the next
// instruction; a decline joins slow.
func (t *tmpl) pyKernelNext(k jitcore.HandKernel, slow *[]int, slots ...uint16) {
	t.pyRunKernelFrom(k, slow, nil, slots...)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
}

// pyListAppend is OpPyListAppend of slot b's value to the list in slot a while it has room, as
// listAppend does: the value counted one reference more over the hole past the end, the length one
// more. A full list grows in list.append's kernel; a store that takes the elements cell's barrier in
// Go (pyStoreBarrier) hands off.
func (t *tmpl) pyListAppend(a, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyLoadReg(0, slot(a))
	t.pyLoadReg(8, slot(a)+payloadOff)
	t.a.emit(0x48, 0x3D) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x46, 0x8B, 0x54, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r10d, [rsi+r8+internal]
	t.a.emit(0x46, 0x8B, 0x5C, 0x16, mem.CellHeaderSize+value.ElemLengthOff)  // mov r11d, [rsi+r10+length]
	t.a.emit(0x42, 0x8B, 0x4C, 0x16, mem.CellHeaderSize+value.ElemCapOff)     // mov ecx, [rsi+r10+capacity]
	t.a.emit(0x49, 0x39, 0xCB)                                                // cmp r11, rcx
	full := t.a.jLongCond(0x83)
	t.pyLoadReg(12, slot(b))
	t.pyLoadReg(13, slot(b)+payloadOff)
	t.pyStoreBarrier(10, 12, 13, 1, &slow)
	t.a.emit(0x4D, 0x89, 0xD9)       // mov r9, r11
	t.a.emit(0x49, 0xC1, 0xE1, 0x04) // shl r9, 4
	t.a.emit(0x4D, 0x01, 0xD1)       // add r9, r10: the slot past the end
	t.pyMem(0x8B, 0, 9, pyElemKind)
	t.pyUncounted(&slow) // the hole there
	t.pyIncRef(12, 13, 8, &slow)
	t.pyMem(0x89, 12, 9, pyElemKind)
	t.pyMem(0x89, 13, 9, pyElemKind+payloadOff)
	t.a.emit(0x49, 0xFF, 0xC3)                                               // inc r11
	t.a.emit(0x46, 0x89, 0x5C, 0x16, mem.CellHeaderSize+value.ElemLengthOff) // mov [rsi+r10+length], r11d
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.a.patchRel32At(full, t.a.label())
	t.pyKernelNext(jitcore.GenPyListAppend, &slow, a, b)
	t.patchAll(slow)
	t.handoff()
}

// pyIncRefCheck joins slow when one more reference to the value of kind register k and payload
// register p would revive a dead object (incRef), the only count change Go makes. It uses w.
func (t *tmpl) pyIncRefCheck(k, p, w byte, slow *[]int) {
	var none []int
	t.pyCounted(k, p, &none)
	t.pyMem(0x8B, w, p, -mem.CellPrefixSize)
	t.a.emit(0x48|w>>3, 0x81, 0xE0|w&7) // and w, pyRCImmortal|pyRCDead
	t.a.u32(pyRCImmortal | pyRCDead)
	t.pyRegImm(7, w, pyRCDead)
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.patchAll(none)
}

// pyUnpack is OpPyUnpack of a list or a tuple of exactly c (2 to 6) elements into slots a to a+c-1,
// as unpackExact and the slot writes do: each element counted one reference more. The targets must
// hold uncounted values (a counted one is let go of by the interpreter), the source must not die
// (its death is the interpreter's), and a wrong length hands off for the ValueError.
func (t *tmpl) pyUnpack(a, b, c uint16) {
	for i := range c {
		if slices.Contains(t.deaths, a+i) {
			t.handoff()
			return
		}
	}
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyLoadReg(0, slot(b))
	t.pyLoadReg(8, slot(b)+payloadOff)
	t.a.emit(0x48, 0x3D) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	list := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KTuple
	t.a.u32(uint32(model.KTuple))
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x4D, 0x89, 0xC3) // mov r11, r8
	elems := t.pyJmp()
	t.a.patchRel32At(list, t.a.label())
	t.a.emit(0x46, 0x8B, 0x5C, 0x06, mem.CellHeaderSize+value.ObjInternalOff) // mov r11d, [rsi+r8+internal]
	t.a.patchRel32At(elems, t.a.label())
	t.a.emit(0x42, 0x83, 0x7C, 0x1E, mem.CellHeaderSize+value.ElemLengthOff, byte(c)) // cmp dword [rsi+r11+length], c
	slow = append(slow, t.a.jLongCond(0x85))
	for i := range c {
		t.pyLoadReg(0, slot(a+i))
		t.pyUncounted(&slow)
	}
	// Every check before the first write; the elements are read again for the writes, which no code
	// between can change.
	for i := range int(c) {
		t.pyMem(0x8B, 12, 11, int8(pyElemKind+i*mem.SlotSize))
		t.pyMem(0x8B, 13, 11, int8(pyElemKind+i*mem.SlotSize+payloadOff))
		t.pyIncRefCheck(12, 13, 9, &slow)
	}
	for i := range c {
		t.pyMem(0x8B, 12, 11, int8(pyElemKind+int(i)*mem.SlotSize))
		t.pyMem(0x8B, 13, 11, int8(pyElemKind+int(i)*mem.SlotSize+payloadOff))
		t.pyIncRef(12, 13, 9, &slow)
		t.pyStoreReg(12, slot(a+i))
		t.pyStoreReg(13, slot(a+i)+payloadOff)
	}
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
	t.handoff()
}

// pyUnary is -, + and ~ of a small int (- of model.MinSmall leaves the small ints and hands off) and
// - and + of a float (- flips the sign bit, NaN's included), as neg, unaryPos and invert do; a bool
// (whose + and ~ are ints) and anything else hand off.
func (t *tmpl) pyUnary(op bytecode.Op, a, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b)
	t.pyLoadReg(0, slot(b))
	t.pyLoadReg(8, slot(b)+payloadOff)
	t.pyCmpImm(0, model.KInt)
	notInt := t.a.jLongCond(0x85)
	t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8
	switch op {
	case bytecode.OpPyNeg:
		t.a.emit(0x49, 0xF7, 0xDA) // neg r10
		t.pySmall(&slow)
	case bytecode.OpPyInvert:
		t.a.emit(0x49, 0xF7, 0xD2) // not r10
	}
	t.pyKind(model.KInt)
	write := t.pyJmp()
	t.a.patchRel32At(notInt, t.a.label())
	if op == bytecode.OpPyInvert {
		slow = append(slow, t.pyJmp())
	} else {
		t.pyCmpImm(0, model.KFloat)
		slow = append(slow, t.a.jLongCond(0x85))
		t.a.emit(0x4D, 0x89, 0xC2) // mov r10, r8
		if op == bytecode.OpPyNeg {
			t.a.emit(0x49, 0x0F, 0xBA, 0xFA, 63) // btc r10, 63
		}
		t.pyKind(model.KFloat)
	}
	t.a.patchRel32At(write, t.a.label())
	t.pyWrite(a, slow)
}

// pyCallStub calls shared kernel k (jitcore.HandPyCountedSwap), which returns by RET: a call rel32
// its placement sets, or through the kernel table when t is indirect. It uses R11.
func (t *tmpl) pyCallStub(k jitcore.HandKernel) {
	if !t.indirect {
		t.a.emit(0xE8) // call the kernel
		t.kernels = append(t.kernels, KernelRef{At: t.kbase + int32(len(t.a.buf)), K: k})
		t.a.u32(0)
		return
	}
	t.a.emit(0x4C, 0x8B, 0x9E) // mov r11, [rsi+HdrJitCore]
	t.a.disp(uint32(mem.HdrJitCore))
	t.a.emit(0x41, 0xFF, 0x93) // call [r11+8*index]
	t.a.disp(uint32(8 * jitcore.HandIndex(k)))
}

// pySwapCounts is a counted store's counts around store, which writes the value of kind R12 and
// payload R13 over the old value of kind register k and payload register p: pyDecRefCheck of the
// old value, pyIncRef of the new one, store, pyDecRef of the old one. When pyDecRefCheck asks for two
// references the shared kernel jitcore.HandPyCountedSwap counts both, the old value moved to RBX and
// R8. It uses w, or RBX, R8 and R11.
func (t *tmpl) pySwapCounts(k, p, w byte, slow *[]int, store func()) {
	if t.inline || !t.owe && len(t.pyLoose) > 0 {
		t.pyDecRefCheck(k, p, w, slow)
		t.pyIncRef(12, 13, w, slow)
		store()
		t.pyDecRef(k, p, w)
		return
	}
	if k != pcRBX {
		t.a.emit(0x48|k>>3<<2, 0x89, 0xC3|k&7<<3) // mov rbx, k
	}
	if p != pcR8 {
		t.a.emit(0x49|p>>3<<2, 0x89, 0xC0|p&7<<3) // mov r8, p
	}
	t.pyCallStub(jitcore.HandPyCountedSwap)
	*slow = append(*slow, t.a.jLongCond(0x85))
	store()
}

// pyForIterGen is pyForIter's step of a generator (notIter's branch, the iterator's kind in RAX and
// its object in R8): jitcore's HandPyGenResume resumes it in machine code, its continuation the
// template's (Template.Resume). The step's value, one reference in the out slot, goes into slot c,
// whose old value is let go of; the generator's end (the out slot unbound) goes to the target. A
// release that would reach zero exits past the step, Go writing the value (finishCall). A declined
// resume, a step with deaths and any other iterator hand off with nothing changed.
func (t *tmpl) pyForIterGen(c uint16, notIter int) {
	t.a.patchRel32At(notIter, t.a.label())
	if len(t.deaths) != 0 {
		t.handoff()
		return
	}
	t.a.emit(0x48, 0x3D) // cmp rax, KGen
	t.a.u32(uint32(model.KGen))
	other := t.a.jLongCond(0x85)
	t.a.emit(0x4D, 0x89, 0xC5) // mov r13, r8: the generator
	t.a.emit(0x41, 0xBA)       // mov r10d, pc
	t.a.u32(t.pyPC)
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRSI, mem.HdrJitCore)
	t.pcMem(true, []byte{0x8B}, pcRAX, pcRAX, uint32(jitcore.HandPyGenResume)*8) // mov rax, the kernel
	t.a.emit(0x4C, 0x8D, 0x1D)                                                   // lea r11, [rip+continuation]
	cont := t.a.label()
	t.a.u32(0)
	t.a.emit(0xFF, 0xE0) // jmp rax
	t.a.patchRel32At(other, t.a.label())
	t.handoff() // a decline comes back HandoffLen bytes before the continuation
	t.a.patchRel32At(cont, t.a.label())
	t.t.Resume = t.a.label()
	t.pcMem(true, []byte{0x8B}, pcRCX, pcRSI, mem.HdrStackSP)
	t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR13, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
	t.a.emit(0x4D, 0x85, 0xE4) // test r12, r12
	end := t.a.jLongCond(0x84)
	var done []int
	t.pyLoadReg(pcRAX, slot(c))
	t.pyLoadReg(pcR8, slot(c)+payloadOff)
	t.pyAliveDecRef(pcRAX, pcR8, pcR11, 2, &done)
	t.pyStoreReg(12, slot(c))
	t.pyStoreReg(13, slot(c)+payloadOff)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.a.patchRel32At(end, t.a.label())
	t.a.emit(0xE9) // jmp rel32: the target
	t.edge(EdgeToTarget)
	t.patchAll(done)
	t.handoff()
}

// pyPow is ** (OpPyPow) of two floats, the PyOpPow kernel's; anything else hands off.
func (t *tmpl) pyPow(a, b, c uint16) {
	var slow []int
	t.pyDeathsCheck(&slow, a, b, c)
	t.pyLoad(b, c)
	t.pyOpKernel(jitcore.GenPyOpPow, []uint64{model.KFloat}, a, b, c)
	t.patchAll(slow)
	t.handoff()
}
