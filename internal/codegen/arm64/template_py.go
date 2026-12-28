//go:build arm64

package arm64

import (
	"math/bits"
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

// PyForIterTemplate is amd64's: PyTemplate for for-loop step instruction pc, whose iterator may be a
// generator machine code resumes (pyForIterGen).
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
	if !ok || t.a.far {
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
		var s pySlow
		t.pyDeathsCheck(&s)
		t.ldrAbs(9, regWindow, t.slot(a))
		if len(t.deaths) == 0 {
			bound := len(t.a.buf)
			t.a.emit32(0xB5000000 | 9) // cbnz x9, past the handoff
			t.handoff()
			t.a.patchCbz(bound, len(t.a.buf))
			break
		}
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0xB4000000 | 9) // cbz x9
		t.pyRelease()
		t.edge(EdgeToNext)
		t.pyHandoff(&s)
	case bytecode.OpNop, bytecode.OpJump:
		// Only the deaths: JS's template does the rest when nothing dies.
		var s pySlow
		t.pyDeathsCheck(&s)
		t.pyRelease()
		if op == bytecode.OpJump {
			t.edge(EdgeToTarget)
		} else {
			t.edge(EdgeToNext)
		}
		t.pyHandoff(&s)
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

// pySlow is the branches of a Python template to its handoff: B.conds, CBZs or CBNZs, and TBZs or
// TBNZs.
type pySlow struct{ conds, cbs, tbs []int }

func (s *pySlow) empty() bool { return len(s.conds)+len(s.cbs)+len(s.tbs) == 0 }

// pyHandoff points the slow branches here and hands the instruction off.
func (t *tmpl) pyHandoff(s *pySlow) {
	t.pyLand(s)
	t.handoff()
}

// pyDeathsCheck joins slow unless letting go of each death leaves what it holds alive, as the
// interpreter's loop lets go of it. A death the template finds uncounted itself (tested), or one that
// holds an uncounted value or an immortal object, is just unbound; any other (pyLoose) is counted one
// fewer, which needs a count above the counted deaths, in case they are all one object. A template
// that lets go of a reference of its own checks it with pyDecRefCheck, whose bound counts the deaths
// too, so neither count reaches zero whichever of them are the same object.
//
// A template that owes (owe) checks them after its writes instead (pyRelease), each against the
// releases of its own object only.
func (t *tmpl) pyDeathsCheck(s *pySlow, tested ...uint16) {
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
		t.pyDeathAlive(r, 1+len(t.pyLoose), s)
	}
}

// pyDeathsCheckKept is pyDeathsCheck for a template that counts slot kept's value one more before the
// deaths are let go, a store: that death is not checked, any other needs a count above the others.
func (t *tmpl) pyDeathsCheckKept(s *pySlow, kept uint16) {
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
		t.pyDeathAlive(r, 1+len(t.pyCheck), s)
	}
}

// pyDeathAlive is pyAlive of death r with bound n, in the shared kernel jitcore.HandPyDeathAlive when t
// enters kernels directly. It uses X7, X8, X10 and X12, and X17 for the kernel.
func (t *tmpl) pyDeathAlive(r uint16, n int, s *pySlow) {
	if t.shared() {
		t.a.movImm64(12, uint64(t.slot(r)))
		t.a.movImm64(10, uint64(n)*pyRCOne)
		t.pyCallStub(jitcore.HandPyDeathAlive)
		s.conds = append(s.conds, t.a.bCond(condNE))
		return
	}
	t.ldrAbs(7, regWindow, t.slot(r))
	t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
	t.pyAlive(7, 8, n, s)
}

// pyAlive joins slow unless the value of kind X k and payload X p is uncounted, an immortal object or
// one counted at least n times. It uses X10 and X12.
func (t *tmpl) pyAlive(k, p byte, n int, s *pySlow) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
	none.conds = append(none.conds, t.a.bCond(condNE))
	t.pyCmpRefs(p, n)
	s.conds = append(s.conds, t.a.bCond(condLO))
	t.pyLand(&none)
}

// pyCmpRefs compares the prefix word pyCountWord left in X12 with n references. CMP's immediate,
// 12 bits shifted by 12, holds n*pyRCOne only below 256 references; a larger n, an instruction that
// lets go of that many temporaries, is compared through X10, which then names the prefix word of the
// object at X p again.
func (t *tmpl) pyCmpRefs(p byte, n int) {
	if imm := uint64(n) * pyRCOne >> 12; imm <= 0xFFF {
		t.a.emit32(0xF140001F | uint32(imm)<<10 | 12<<5) // cmp x12, #n*pyRCOne
		return
	}
	t.a.movImm64(10, uint64(n)*pyRCOne)
	t.a.emit32(0xEB00001F | 10<<16 | 12<<5)                             // cmp x12, x10
	t.a.emit32(0xD1000000 | mem.CellPrefixSize<<10 | uint32(p)<<5 | 10) // sub x10, p, #CellPrefixSize
}

// pyAliveDecRef is pyAlive and then pyDecRef of the value in one test of its kind: one reference
// fewer, unless the object is counted fewer than n times, which joins slow with nothing changed. It
// uses X10 and X12.
func (t *tmpl) pyAliveDecRef(k, p byte, n int, s *pySlow) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
	none.conds = append(none.conds, t.a.bCond(condNE))
	t.pyCmpRefs(p, n)
	s.conds = append(s.conds, t.a.bCond(condLO))
	t.a.emit32(0xD1400000 | pyRCOne>>12<<10 | 12<<5 | 12) // sub x12, x12, #pyRCOne
	t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
	t.pyLand(&none)
}

// pyAliveAmong is pyAlive for a value that is let go of along with the values of slots others: n is
// one more than the releases of its object, its own and those of the others that hold it (payload
// compares), so it stays alive through all of them. It uses X13 and X14 too.
func (t *tmpl) pyAliveAmong(k, p byte, others []uint16, s *pySlow) {
	if len(others) == 0 {
		t.pyAlive(k, p, 2, s)
		return
	}
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
	none.conds = append(none.conds, t.a.bCond(condNE))
	t.a.movImm64(13, 2*pyRCOne)
	for _, r := range others {
		t.ldrAbs(14, regWindow, t.slot(r)+payloadOff)
		t.a.emit32(0xEB00001F | 14<<16 | uint32(p)<<5) // cmp p, x14
		ne := t.a.bCond(condNE)
		t.a.emit32(0x91400000 | pyRCOne>>12<<10 | 13<<5 | 13) // add x13, x13, #pyRCOne
		t.a.patchBCond(ne, len(t.a.buf))
	}
	t.a.emit32(0xEB0D019F) // cmp x12, x13
	s.conds = append(s.conds, t.a.bCond(condLO))
	t.pyLand(&none)
}

// pyUncounted joins slow unless the kind in X10 is one of model.UncountedKinds; it uses X12.
func (t *tmpl) pyUncounted(s *pySlow) { t.pyUncountedReg(10, 12, s) }

// pyUncountedReg joins slow unless the kind in register r is one of model.UncountedKinds (the kind
// table's model.KindUncounted); it uses register tmp.
func (t *tmpl) pyUncountedReg(r, tmp byte, s *pySlow) {
	t.pyKindBits(r, tmp)
	s.tbs = append(s.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | 1<<19 | uint32(tmp)) // tbz tmp, #1 (KindUncounted)
}

// pyRelease lets go of the deaths as the interpreter's loop does: each slot unbound, a counted death's
// object counted one fewer (pyDeathsCheck found that leaves it alive). A template that owes checks
// them here, past its writes, and leaves them all to Go at an owed exit unless each stays alive
// through the releases of its object (pyAliveAmong). It uses X7, X8, X10 and X12 to X14.
func (t *tmpl) pyRelease() {
	var owed pySlow
	if t.owe {
		for i, r := range t.pyCheck {
			t.ldrAbs(7, regWindow, t.slot(r))
			t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
			t.pyAliveAmong(7, 8, slices.Delete(slices.Clone(t.pyCheck), i, i+1), &owed)
		}
	}
	for _, r := range t.deaths {
		if slices.Contains(t.pyLoose, r) && t.shared() {
			t.a.movImm64(12, uint64(t.slot(r)))
			t.pyCallStub(jitcore.HandPyDeathRelease)
			continue
		}
		if slices.Contains(t.pyLoose, r) {
			t.ldrAbs(7, regWindow, t.slot(r))
			t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
			t.pyDecRef(7, 8)
		}
		t.strX(31, t.slot(r))
		t.strX(31, t.slot(r)+payloadOff)
	}
	t.pyOwed(&owed)
}

// pyOwed places the owed exit the branches of s take in the cold part: the deaths let go of one by
// one, coming back here, when the template owes.
func (t *tmpl) pyOwed(s *pySlow) {
	if s.empty() {
		return
	}
	back := len(t.a.buf)
	if !t.owe {
		t.outOfLine(*s, t.owed)
		return
	}
	t.outOfLine(*s, func() {
		t.pyDeathsOneByOne()
		t.jmpTo(back)
	})
}

// pyDeathsOneByOne lets go of the deaths one at a time, each unbound as it goes, a counted one whose
// count would reach zero freed in jitcore's PyDrop: the deaths pyRelease's checks left to Go, each
// seeing what the ones before it did. Any other death that would die, and one the kernel declines,
// leave it and the rest to the owed exit that follows, which lets go of the slots still bound. It
// uses X3, X7 to X10, X12 and X13 to X17.
func (t *tmpl) pyDeathsOneByOne() {
	var owed pySlow
	var other []int
	for _, r := range t.deaths {
		if slices.Contains(t.pyLoose, r) {
			t.ldrAbs(7, regWindow, t.slot(r))
			t.ldrAbs(8, regWindow, t.slot(r)+payloadOff)
			var last pySlow
			t.pyAliveDecRef(7, 8, 2, &last)
			released := t.a.bUncond()
			t.pyLand(&last)
			var hit []int
			for _, kind := range pyDropKinds {
				t.a.cmpXImm(7, uint32(kind))
				hit = append(hit, t.a.bCond(condEQ))
			}
			other = append(other, t.a.bUncond())
			t.patchAll(hit)
			t.pyKernelCall(jitcore.GenPyDrop, &owed, [][2]byte{{7, 8}}, nil, t.owed)
			t.a.patchBUncond(released, len(t.a.buf))
		}
		t.strX(31, t.slot(r))
		t.strX(31, t.slot(r)+payloadOff)
	}
	done := t.a.bUncond()
	for _, at := range other {
		t.a.patchBUncond(at, len(t.a.buf))
	}
	t.pyLand(&owed)
	t.owed()
	t.a.patchBUncond(done, len(t.a.buf))
}

// pyLoad loads slot b's kind and payload into X9 and X11, slot c's into X10 and X12.
func (t *tmpl) pyLoad(b, c uint16) {
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(10, regWindow, t.slot(c))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.ldrAbs(12, regWindow, t.slot(c)+payloadOff)
}

// pyBoolAsInt takes a bool in X9 or X10 for the int of its payload, 0 or 1, as int's arithmetic
// does. It uses X17.
func (t *tmpl) pyBoolAsInt() {
	t.a.movz(17, uint16(model.KInt), 0)
	t.a.cmpXImm(9, uint32(model.KBool))
	t.a.emit32(0x9A800000 | 9<<16 | 17<<5 | 9) // csel x9, x17, x9, eq
	t.a.cmpXImm(10, uint32(model.KBool))
	t.a.emit32(0x9A800000 | 10<<16 | 17<<5 | 10) // csel x10, x17, x10, eq
}

// pyBothInt returns the B.NEs taken unless X9 and X10 are both small ints.
func (t *tmpl) pyBothInt() (notInt []int) {
	t.a.cmpXImm(9, uint32(model.KInt))
	notInt = append(notInt, t.a.bCond(condNE))
	t.a.cmpXImm(10, uint32(model.KInt))
	return append(notInt, t.a.bCond(condNE))
}

// pySmall joins slow unless X13 is a small int (model.MinSmall to model.MaxSmall): bits 63 and 62
// equal.
func (t *tmpl) pySmall(s *pySlow) {
	t.a.emit32(0xCA000000 | 13<<16 | 1<<10 | 13<<5 | 14) // eor x14, x13, x13, lsl #1
	s.tbs = append(s.tbs, len(t.a.buf))
	t.a.emit32(tbnzSign(14))
}

// tbnzSign is TBNZ X r, #63: a branch taken when X r is negative.
func tbnzSign(r byte) uint32 { return 0x37000000 | 1<<31 | 31<<19 | uint32(r) }

// cbzX is CBZ X r.
func cbzX(r byte) uint32 { return 0xB4000000 | uint32(r) }

// pyToDouble loads the number of kind X kind and payload X payload into D d: a float's bits, or an
// int as float(int) converts it; any other kind joins slow.
func (t *tmpl) pyToDouble(d, kind, payload byte, s *pySlow) {
	t.a.cmpXImm(kind, uint32(model.KFloat))
	notFloat := t.a.bCond(condNE)
	t.a.emit32(0x9E670000 | uint32(payload)<<5 | uint32(d)) // fmov dd, x payload
	done := t.a.bUncond()
	t.a.patchBCond(notFloat, len(t.a.buf))
	t.a.cmpXImm(kind, uint32(model.KInt))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.emit32(0x9E620000 | uint32(payload)<<5 | uint32(d)) // scvtf dd, x payload
	t.a.patchBUncond(done, len(t.a.buf))
}

// pyToDoubleExact is pyToDouble for an int a double holds exactly, from -(2**53-1) to 2**53: a
// comparison of the doubles is then the exact one float_richcompare makes. A larger int joins slow. It
// uses X14.
func (t *tmpl) pyToDoubleExact(d, kind, payload byte, s *pySlow) {
	t.a.cmpXImm(kind, uint32(model.KFloat))
	notFloat := t.a.bCond(condNE)
	t.a.emit32(0x9E670000 | uint32(payload)<<5 | uint32(d)) // fmov dd, x payload
	done := t.a.bUncond()
	t.a.patchBCond(notFloat, len(t.a.buf))
	t.a.cmpXImm(kind, uint32(model.KInt))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.movImm64(14, 1<<53-1)
	t.a.addX(14, payload, 14)
	t.a.emit32(0xD376FC00 | 14<<5 | 14) // lsr x14, x14, #54
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB5000000 | 14)                             // cbnz x14
	t.a.emit32(0x9E620000 | uint32(payload)<<5 | uint32(d)) // scvtf dd, x payload
	t.a.patchBUncond(done, len(t.a.buf))
}

// pyResult writes the result, kind X14 and payload X13, to slot a, and goes on to the next
// instruction; a counted value in the slot joins slow, and the slow branches hand off after it.
func (t *tmpl) pyResult(a uint16, s *pySlow) {
	t.ldrAbs(10, regWindow, t.slot(a))
	t.pyUncounted(s)
	t.strX(14, t.slot(a))
	t.strX(13, t.slot(a)+payloadOff)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyColdFrom(s)
	t.handoff()
}

// pyArith is +, -, * and / (OpPyAdd, OpPySub, OpPyMul, OpPyTrueDiv). Two small ints: +, - and * while
// the result stays small (a sum or difference of two never leaves int64), / of two below 2**53 in
// magnitude as the quotient of their floats, as the interpreter does. A float and an int or two floats:
// as floats. A zero divisor hands off for the ZeroDivisionError.
func (t *tmpl) pyArith(op bytecode.Op, a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b, c)
	t.pyLoad(b, c)
	if op == bytecode.OpPyAdd {
		t.pyOpKernel(jitcore.GenPyOpAdd, t.pySeqAddKinds(), a, b, c)
	}
	t.pyBoolAsInt()
	notInt := t.pyBothInt()
	switch op {
	case bytecode.OpPyAdd:
		t.a.emit32(0x8B000000 | 12<<16 | 11<<5 | 13) // add x13, x11, x12
	case bytecode.OpPySub:
		t.a.emit32(0xCB000000 | 12<<16 | 11<<5 | 13) // sub x13, x11, x12
	case bytecode.OpPyMul:
		t.a.emit32(0x9B007C00 | 12<<16 | 11<<5 | 13)     // mul x13, x11, x12
		t.a.emit32(0x9B407C00 | 12<<16 | 11<<5 | 14)     // smulh x14, x11, x12
		t.a.emit32(0xEB80001F | 13<<16 | 63<<10 | 14<<5) // cmp x14, x13, asr #63
		s.conds = append(s.conds, t.a.bCond(condNE))
	case bytecode.OpPyTrueDiv:
		s.cbs = append(s.cbs, len(t.a.buf))
		t.a.emit32(0xB4000000 | 12) // cbz x12
		// |x| < 2**53: x + 2**53-1 is below 2**54-1 unsigned.
		t.a.movImm64(13, 1<<53-1)
		t.a.movImm64(15, 1<<54-1)
		for _, r := range []uint32{11, 12} {
			t.a.emit32(0x8B000000 | 13<<16 | r<<5 | 14) // add x14, xr, x13
			t.a.emit32(0xEB0F01DF)                      // cmp x14, x15
			s.conds = append(s.conds, t.a.bCond(condHS))
		}
		t.a.emit32(0x9E620000 | 11<<5 | 0) // scvtf d0, x11
		t.a.emit32(0x9E620000 | 12<<5 | 1) // scvtf d1, x12
		t.a.emit32(0x1E611800)             // fdiv d0, d0, d1
		t.a.emit32(0x9E66000D)             // fmov x13, d0
		t.a.movz(14, uint16(model.KFloat), 0)
	}
	if op != bytecode.OpPyTrueDiv {
		t.pySmall(&s)
		t.a.movz(14, uint16(model.KInt), 0)
	}
	write := t.a.bUncond()
	t.patchAll(notInt)
	t.pyToDouble(0, 9, 11, &s)
	t.pyToDouble(1, 10, 12, &s)
	switch op {
	case bytecode.OpPyAdd:
		t.a.emit32(0x1E612800) // fadd d0, d0, d1
	case bytecode.OpPySub:
		t.a.emit32(0x1E613800) // fsub d0, d0, d1
	case bytecode.OpPyMul:
		t.a.emit32(0x1E610800) // fmul d0, d0, d1
	case bytecode.OpPyTrueDiv:
		t.a.emit32(0x1E602028) // fcmp d1, #0.0
		s.conds = append(s.conds, t.a.bCond(condEQ))
		t.a.emit32(0x1E611800) // fdiv d0, d0, d1
	}
	t.a.emit32(0x9E66000D) // fmov x13, d0
	t.a.movz(14, uint16(model.KFloat), 0)
	t.a.patchBUncond(write, len(t.a.buf))
	t.pyResult(a, &s)
}

// pyDivMod is // and % of two small ints (OpPyFloorDiv, OpPyMod): the quotient rounded toward minus
// infinity, the remainder with the divisor's sign. A zero divisor hands off for the ZeroDivisionError,
// and so does a quotient past the small ints (model.MinSmall // -1).
func (t *tmpl) pyDivMod(mod bool, a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b, c)
	t.pyLoad(b, c)
	if mod {
		t.pyOpKernel(jitcore.GenPyOpMod, []uint64{value.KindString}, a, b, c)
	}
	s.conds = append(s.conds, t.pyBothInt()...)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 12)                           // cbz x12
	t.a.emit32(0x9AC00C00 | 12<<16 | 11<<5 | 13)          // sdiv x13, x11, x12
	t.a.emit32(0x9B008000 | 12<<16 | 11<<10 | 13<<5 | 14) // msub x14, x13, x12, x11
	exact := len(t.a.buf)
	t.a.emit32(0xB4000000 | 14)                  // cbz x14
	t.a.emit32(0xCA000000 | 12<<16 | 14<<5 | 15) // eor x15, x14, x12
	t.a.cmpXImm(15, 0)
	same := t.a.bCond(condPL)
	t.a.emit32(0xD1000400 | 13<<5 | 13) // sub x13, x13, #1
	t.a.addX(14, 14, 12)
	t.a.patchCbz(exact, len(t.a.buf))
	t.a.patchBCond(same, len(t.a.buf))
	if mod {
		t.a.emit32(0xAA0E03ED) // mov x13, x14
	} else {
		t.pySmall(&s)
	}
	t.a.movz(14, uint16(model.KInt), 0)
	t.pyResult(a, &s)
}

// pyCompare is <, <=, >, >=, == and != of two small ints, or of floats and ints a double holds exactly
// (NaN unordered: only != is true), and == and != of two strs, a bool.
func (t *tmpl) pyCompare(op bytecode.Op, a, b, c uint16) {
	var intCond, floatCond byte
	switch op {
	case bytecode.OpPyLt:
		intCond, floatCond = 0xB, condMI
	case bytecode.OpPyLe:
		intCond, floatCond = 0xD, condLS
	case bytecode.OpPyGt:
		intCond, floatCond = condGT, condGT
	case bytecode.OpPyGe:
		intCond, floatCond = condGE, condGE
	case bytecode.OpPyEq:
		intCond, floatCond = condEQ, condEQ
	case bytecode.OpPyNe:
		intCond, floatCond = condNE, condNE
	}
	var s pySlow
	t.pyDeathsCheck(&s, a, b, c)
	t.pyLoad(b, c)
	notInt := t.pyBothInt()
	t.a.emit32(0xEB00001F | 12<<16 | 11<<5) // cmp x11, x12
	t.a.emit32(csetCond(13, intCond))
	write := []int{t.a.bUncond()}
	floats, written := 0, 0
	if op == bytecode.OpPyEq || op == bytecode.OpPyNe {
		// Strs and identity in the cold part; floats come back.
		t.outOfLine(pySlow{conds: notInt}, func() {
			var cs pySlow
			notStr := t.pyStrEq(&cs)
			if op == bytecode.OpPyNe {
				t.a.emit32(0xD24001AD) // eor x13, x13, #1
			}
			back := []int{t.a.bUncond()}
			t.patchAll(notStr)
			back = append(back, t.pyIdentityEq(op == bytecode.OpPyNe)...)
			t.a.patchBUncond(t.a.bUncond(), floats)
			for _, at := range back {
				t.a.patchBUncond(at, written)
			}
			t.pyHandoff(&cs)
		})
	} else {
		t.patchAll(notInt)
	}
	floats = len(t.a.buf)
	t.pyToDoubleExact(0, 9, 11, &s)
	t.pyToDoubleExact(1, 10, 12, &s)
	t.a.emit32(0x1E612000) // fcmp d0, d1
	t.a.emit32(csetCond(13, floatCond))
	for _, at := range write {
		t.a.patchBUncond(at, len(t.a.buf))
	}
	written = len(t.a.buf)
	t.a.movz(14, uint16(model.KBool), 0)
	t.pyResult(a, &s)
}

// pyStrEq compares two strs, kinds X9 and X10 and payloads X11 and X12, as equal does: the same cell,
// or the same length and bytes. It leaves X13 1 when they are equal and 0 when not, returns the
// branches taken unless both are strs, and joins slow for the null ref. It uses X9 to X12, X14 and X15.
func (t *tmpl) pyStrEq(s *pySlow) (notStr []int) {
	t.a.cmpXImm(9, value.KindString)
	notStr = append(notStr, t.a.bCond(condNE))
	t.a.cmpXImm(10, value.KindString)
	notStr = append(notStr, t.a.bCond(condNE))
	t.a.movz(13, 1, 0)
	t.a.emit32(0xEB00001F | 12<<16 | 11<<5) // cmp x11, x12
	equal := []int{t.a.bCond(condEQ)}
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(cbzX(11))
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(cbzX(12))
	t.a.addX(11, regArena, 11)
	t.a.addX(12, regArena, 12)
	t.a.ldrW(9, 11, mem.CellHeaderSize)
	t.a.ldrW(10, 12, mem.CellHeaderSize)
	t.a.emit32(0xEB00001F | 10<<16 | 9<<5) // cmp x9, x10
	unequal := []int{t.a.bCond(condNE)}
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 11<<5 | 11) // add x11, x11, #bytes
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 12<<5 | 12) // add x12, x12, #bytes
	words := len(t.a.buf)
	t.a.cmpXImm(9, 8)
	tail := t.a.bCond(condLO)
	t.a.emit32(0xF8408400 | 11<<5 | 14)     // ldr x14, [x11], #8
	t.a.emit32(0xF8408400 | 12<<5 | 15)     // ldr x15, [x12], #8
	t.a.emit32(0xEB00001F | 15<<16 | 14<<5) // cmp x14, x15
	unequal = append(unequal, t.a.bCond(condNE))
	t.a.emit32(0xD1000000 | 8<<10 | 9<<5 | 9) // sub x9, x9, #8
	t.a.patchBUncond(t.a.bUncond(), words)
	t.a.patchBCond(tail, len(t.a.buf))
	byteLoop := len(t.a.buf)
	equal = append(equal, len(t.a.buf))
	t.a.emit32(cbzX(9))
	t.a.emit32(0x38401400 | 11<<5 | 14)     // ldrb w14, [x11], #1
	t.a.emit32(0x38401400 | 12<<5 | 15)     // ldrb w15, [x12], #1
	t.a.emit32(0xEB00001F | 15<<16 | 14<<5) // cmp x14, x15
	unequal = append(unequal, t.a.bCond(condNE))
	t.a.emit32(0xD1000000 | 1<<10 | 9<<5 | 9) // sub x9, x9, #1
	t.a.patchBUncond(t.a.bUncond(), byteLoop)
	t.patchAll(unequal)
	t.a.movz(13, 0, 0)
	t.patchAll(equal)
	return notStr
}

// pyIdentityKinds are the kinds whose == between two of them, kinds unlike and not both numbers,
// falls back to identity (each __eq__ gives NotImplemented): False. pyNumberKinds compare by value.
const (
	pyIdentityKinds = 1<<model.KNone | 1<<model.KBool | 1<<model.KInt | 1<<model.KFloat | 1<<value.KindString
	pyNumberKinds   = 1<<model.KBool | 1<<model.KInt | 1<<model.KFloat
)

// pyIdentityEq answers == (!= when ne) of kinds X9 and X10 that equality decides by identity: unlike
// kinds of pyIdentityKinds not both numbers, and None with None. It leaves X13 the answer and returns
// the branches taken with it; any other pair falls through. It uses X15 and X16.
func (t *tmpl) pyIdentityEq(ne bool) (answered []int) {
	answer := func(eq bool) {
		v := uint16(0)
		if eq != ne {
			v = 1
		}
		t.a.movz(13, v, 0)
		answered = append(answered, t.a.bUncond())
	}
	has := func(r byte) {
		t.a.emit32(0x9AC02400 | uint32(r)<<16 | 15<<5 | 16) // lsr x16, x15, xr
		t.a.emit32(0xF240021F)                              // tst x16, #1
	}
	var other []int
	t.a.emit32(0xEB00001F | 10<<16 | 9<<5) // cmp x9, x10
	same := t.a.bCond(condEQ)
	t.a.cmpXImm(9, 63)
	other = append(other, t.a.bCond(condHI))
	t.a.cmpXImm(10, 63)
	other = append(other, t.a.bCond(condHI))
	t.a.movImm64(15, pyIdentityKinds)
	has(9)
	other = append(other, t.a.bCond(condEQ))
	has(10)
	other = append(other, t.a.bCond(condEQ))
	t.a.movImm64(15, pyNumberKinds)
	has(9)
	unlike := t.a.bCond(condEQ)
	has(10)
	other = append(other, t.a.bCond(condNE))
	t.a.patchBCond(unlike, len(t.a.buf))
	answer(false)
	t.a.patchBCond(same, len(t.a.buf))
	t.a.cmpXImm(9, uint32(model.KNone))
	other = append(other, t.a.bCond(condNE))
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
	var s pySlow
	t.pyDeathsCheck(&s, a, b)
	t.ldrAbs(9, regWindow, t.slot(c))
	t.a.cmpXImm(9, value.KindString)
	str := t.a.bCond(condEQ)
	t.pyLoad(c, b)
	t.pySubscrBase(&s, b)
	// The kernels hash a tuple, a function, a class or a module too: a key of those that dies here is
	// let go of as any death, or joins slow (as pyOpKernel's operands).
	restore := t.pyLooseOperands(b, c)
	if !t.owe && t.pyTestedDeath(b) {
		t.pyUncountedReg(10, 13, &s)
	}
	t.a.cmpXImm(9, uint32(model.KDict))
	notDict := t.a.bCond(condNE)
	hashed := t.pyDictHashed()
	var missing, nohash []int
	t.pyDictSlot(&s, &missing, &nohash, -1)
	t.a.movz(13, 1, 0)
	found := []int{t.a.bUncond()}
	answer := 0
	t.pyDictKernelCold(jitcore.GenPyDictHas, append(hashed, nohash...), &answer)
	t.a.patchBCond(notDict, len(t.a.buf))
	t.a.cmpXImm(9, uint32(model.KSet))
	set := t.a.bCond(condEQ)
	t.a.cmpXImm(9, uint32(model.KFrozenSet))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.patchBCond(set, len(t.a.buf))
	t.pyRunKernel(jitcore.GenPySetHas, &s, [2]byte{9, 11}, [2]byte{10, 12})
	answer = len(t.a.buf)
	t.a.emit32(0xAA0F03ED) // mov x13, x15: the kernel's answer
	found = append(found, t.a.bUncond())
	for _, m := range missing {
		t.a.patchBCond(m, len(t.a.buf))
	}
	t.a.movz(13, 0, 0)
	for _, at := range found {
		t.a.patchBUncond(at, len(t.a.buf))
	}
	t.a.movz(14, uint16(model.KBool), 0)
	t.pyResult(a, &s)
	t.a.patchBCond(str, len(t.a.buf))
	restore()
	t.pyContainsStr(a, b, c)
}

// pySubscrBase is, at a subscript's cache site, an instance (kind X9, ref X11) of the dict subclass
// the cache entry names taken for its base dict: X9 the dict's kind, X11 its ref, and the key, slot
// key, in X10 and X12 again. Any other instance joins slow. It uses X13 and X14.
func (t *tmpl) pySubscrBase(s *pySlow, key uint16) {
	if t.pySite == 0 {
		return
	}
	t.a.cmpXImm(9, uint32(model.KObj))
	back := 0
	t.outOfLine(pySlow{conds: []int{t.a.bCond(condEQ)}}, func() {
		var s pySlow
		t.a.addX(14, regArena, 11)
		t.a.movImm64(9, uint64(t.pySite))
		t.a.addX(9, regArena, 9)
		t.a.ldrW(12, 9, value.PyICKindOff)
		t.a.movImm64(13, uint64(value.PyICKindMask))
		t.a.emit32(0x0A000000 | 13<<16 | 12<<5 | 12) // and w12, w12, w13
		t.a.cmpXImm(12, value.PyICSubscrBase)
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.pyClassGuard(&s)
		t.a.ldrX(12, 14, mem.CellHeaderSize+value.PyInstBaseOff)
		t.a.cmpXImm(12, uint32(model.KDict))
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.ldrX(11, 14, mem.CellHeaderSize+value.PyInstBaseOff+payloadOff)
		t.a.movz(9, uint16(model.KDict), 0)
		t.ldrAbs(10, regWindow, t.slot(key))
		t.ldrAbs(12, regWindow, t.slot(key)+payloadOff)
		t.a.patchBUncond(t.a.bUncond(), back)
		t.pyHandoff(&s)
	})
	back = len(t.a.buf)
}

// pyContainsStr is OpPyContains of a str in a str, as strings.Contains finds it: whether slot c's
// bytes hold slot b's at some offset, the empty str in every str. Any other operands, and the null
// ref, hand off.
func (t *tmpl) pyContainsStr(a, b, c uint16) {
	var s pySlow
	t.pyLoad(b, c)
	t.a.cmpXImm(9, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.cmpXImm(10, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(cbzX(11))
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(cbzX(12))
	t.a.addX(11, regArena, 11)
	t.a.addX(12, regArena, 12)
	t.a.ldrW(9, 11, mem.CellHeaderSize)
	t.a.ldrW(10, 12, mem.CellHeaderSize)
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 11<<5 | 11) // add x11, x11, #bytes
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 12<<5 | 12) // add x12, x12, #bytes
	empty := len(t.a.buf)
	t.a.emit32(cbzX(9))
	// X10 counts the offsets past the one X12 is at where the needle still fits.
	t.a.emit32(0xEB000000 | 9<<16 | 10<<5 | 10) // subs x10, x10, x9
	missing := []int{t.a.bCond(condLO)}
	offset := len(t.a.buf)
	t.a.movz(15, 0, 0)
	match := len(t.a.buf)
	t.a.emit32(0x38606800 | 15<<16 | 12<<5 | 14) // ldrb w14, [x12, x15]
	t.a.emit32(0x38606800 | 15<<16 | 11<<5 | 13) // ldrb w13, [x11, x15]
	t.a.emit32(0xEB00001F | 13<<16 | 14<<5)      // cmp x14, x13
	next := t.a.bCond(condNE)
	t.a.emit32(0x91000000 | 1<<10 | 15<<5 | 15) // add x15, x15, #1
	t.a.emit32(0xEB00001F | 9<<16 | 15<<5)      // cmp x15, x9
	t.a.patchBCond(t.a.bCond(condLO), match)
	found := t.a.bUncond()
	t.a.patchBCond(next, len(t.a.buf))
	t.a.emit32(0x91000000 | 1<<10 | 12<<5 | 12) // add x12, x12, #1
	t.a.emit32(0xF1000000 | 1<<10 | 10<<5 | 10) // subs x10, x10, #1
	missing = append(missing, t.a.bCond(condLO))
	t.a.patchBUncond(t.a.bUncond(), offset)
	t.patchAll(missing)
	t.a.movz(13, 0, 0)
	done := t.a.bUncond()
	t.a.patchBCond(empty, len(t.a.buf))
	t.a.patchBUncond(found, len(t.a.buf))
	t.a.movz(13, 1, 0)
	t.a.patchBUncond(done, len(t.a.buf))
	t.a.movz(14, uint16(model.KBool), 0)
	t.pyResult(a, &s)
}

// pyTruthAt is where the kinds pyTruth tests in the cold part go on, labels its caller sets: the
// int-like test (X11 not 0 is true), the falsy and the truthy paths, and the handoff.
type pyTruthAt struct{ intLike, falsy, truthy, handoff int }

// pyTruth sorts slot b by its truth where it needs no call: it returns the branches taken for an int
// or a bool (true when X11, its payload, is not 0) and for None or unbound (falsy). Every other kind
// goes on in the cold part, to at's labels: a str, a list or a tuple to the int-like test with its
// length in X11, a zero float to falsy, any other float (NaN included) or a value of pyTrueKinds to
// truthy; it asks jitcore's PyTruth of pyTruthKernelKinds, and hands off for any other kind. A counted
// value that dies here takes only the int, str and falsy tests unless the caller lets go of its
// reference (held).
func (t *tmpl) pyTruth(b uint16, held bool, at *pyTruthAt) (intLike, falsy []int) {
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.a.cmpXImm(9, uint32(model.KBool))
	intLike = append(intLike, t.a.bCond(condEQ))
	t.a.cmpXImm(9, uint32(model.KInt))
	intLike = append(intLike, t.a.bCond(condEQ))
	t.a.cmpXImm(9, uint32(model.KNone))
	falsy = append(falsy, t.a.bCond(condEQ))
	t.a.cmpXImm(9, uint32(model.KUnbound))
	falsy = append(falsy, t.a.bCond(condEQ))
	containers := held || !slices.Contains(t.deaths, b)
	t.outOfLine(pySlow{conds: []int{t.a.bCond(condAL)}}, func() {
		// The B.conds and the CBZ (the same offset field) to at's labels.
		var intLike, falsy, truthy []int
		var s pySlow
		// A str is true when it has bytes (its length in X11); the null ref reads as "" (ReadString).
		t.a.cmpXImm(9, value.KindString)
		notStr := t.a.bCond(condNE)
		falsy = append(falsy, len(t.a.buf))
		t.a.emit32(cbzX(11))
		t.a.addX(14, regArena, 11)
		t.a.ldrW(11, 14, mem.CellHeaderSize)
		intLike = append(intLike, t.a.bCond(condAL))
		t.a.patchBCond(notStr, len(t.a.buf))
		if containers {
			// A list or a tuple is true when it has elements (its length in X11).
			t.a.cmpXImm(9, uint32(model.KList))
			notList := t.a.bCond(condNE)
			t.a.addX(14, regArena, 11)
			t.a.ldrW(11, 14, mem.CellHeaderSize+value.ObjInternalOff)
			elems := t.a.bUncond()
			t.a.patchBCond(notList, len(t.a.buf))
			t.a.cmpXImm(9, uint32(model.KTuple))
			notTuple := t.a.bCond(condNE)
			t.a.patchBUncond(elems, len(t.a.buf))
			t.a.addX(14, regArena, 11)
			t.a.ldrW(11, 14, mem.CellHeaderSize+value.ElemLengthOff)
			intLike = append(intLike, t.a.bCond(condAL))
			t.a.patchBCond(notTuple, len(t.a.buf))
			// The kinds that are always true are.
			for _, k := range pyTrueKinds {
				t.a.emit32(0xD1000000 | uint32(k[0])<<10 | 9<<5 | 14) // sub x14, x9, the range's first kind
				t.a.cmpXImm(14, uint32(k[1]-k[0]))
				truthy = append(truthy, t.a.bCond(condLS))
			}
			// A dict's, a set's and an instance's truth are jitcore's PyTruth's.
			var kern []int
			for _, k := range pyTruthKernelKinds {
				t.a.cmpXImm(9, uint32(k))
				kern = append(kern, t.a.bCond(condEQ))
			}
			other := t.a.bUncond()
			for _, at := range kern {
				t.a.patchBCond(at, len(t.a.buf))
			}
			t.pyKernelCall(jitcore.GenPyTruth, &s, nil, []uint16{b}, t.handoff)
			t.a.emit32(0xAA0F03EB) // mov x11, x15
			intLike = append(intLike, t.a.bCond(condAL))
			t.a.patchBUncond(other, len(t.a.buf))
		}
		t.a.cmpXImm(9, uint32(model.KFloat))
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.emit32(0x9E670000 | 11<<5 | 0) // fmov d0, x11
		t.a.emit32(0x1E602008)             // fcmp d0, #0.0
		falsy = append(falsy, t.a.bCond(condEQ))
		t.jmpTo(at.truthy)
		t.patchTo(&pySlow{conds: intLike}, at.intLike)
		t.patchTo(&pySlow{conds: falsy}, at.falsy)
		t.patchTo(&pySlow{conds: truthy}, at.truthy)
		t.patchTo(&s, at.handoff)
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
	var s pySlow
	t.pyDeathsCheck(&s, b)
	dies := slices.Contains(t.deaths, b)
	if dies {
		t.ldrAbs(7, regWindow, t.slot(b))
		t.ldrAbs(8, regWindow, t.slot(b)+payloadOff)
		t.pyDecRefCheck(7, 8, &s)
	}
	var at pyTruthAt
	intLike, falsy := t.pyTruth(b, dies, &at)
	truthy, untruthy := EdgeToNext, EdgeToTarget
	cb := uint32(0xB5000000) // cbnz: skip the B to the target when truthy
	if when {
		truthy, untruthy = EdgeToTarget, EdgeToNext
		cb = 0xB4000000 // cbz
	}
	release := func() {
		if dies {
			t.ldrAbs(7, regWindow, t.slot(b))
			t.ldrAbs(8, regWindow, t.slot(b)+payloadOff)
			t.pyDecRef(7, 8)
		}
		t.pyRelease()
	}
	at.intLike = len(t.a.buf)
	t.patchAll(intLike)
	release()
	t.jumpUnlessX(cb, 11)
	t.edge(EdgeToNext)
	at.falsy = len(t.a.buf)
	t.patchAll(falsy)
	release()
	t.edge(untruthy)
	at.truthy = len(t.a.buf)
	release()
	t.edge(truthy)
	t.pyColdFrom(&s)
	at.handoff = len(t.a.buf)
	t.handoff()
}

// pyNot is OpPyNot: a bool, not slot b's truth.
func (t *tmpl) pyNot(a, b uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b)
	var at pyTruthAt
	intLike, falsy := t.pyTruth(b, false, &at)
	at.intLike = len(t.a.buf)
	t.patchAll(intLike)
	t.a.cmpXImm(11, 0)
	t.a.emit32(csetCond(13, condEQ))
	write := t.a.bUncond()
	at.falsy = len(t.a.buf)
	t.patchAll(falsy)
	t.a.movz(13, 1, 0)
	one := t.a.bUncond()
	at.truthy = len(t.a.buf)
	t.a.movz(13, 0, 0)
	t.a.patchBUncond(write, len(t.a.buf))
	t.a.patchBUncond(one, len(t.a.buf))
	t.a.movz(14, uint16(model.KBool), 0)
	t.pyResult(a, &s)
	at.handoff = t.cold // pyResult's handoff starts the cold part
}

// Reference counts in a counted cell's prefix word (py/runtime rc.go, docs/65): the flags, then the
// count from bit 16.
const (
	pyRCImmortal = 1 << 8
	pyRCDead     = 1 << 9
	pyRCOne      = 1 << 16
	condLO       = 0x3 // unsigned <
)

// The element slots of an elements cell, from its address in the arena (heap.ElemAddr).
const pyElemKind = mem.CellHeaderSize + value.ElemSlotsOff

// pyLand points the branches of s here.
func (t *tmpl) pyLand(s *pySlow) {
	t.patchAll(s.conds)
	for _, at := range s.cbs {
		t.a.patchCbz(at, len(t.a.buf))
	}
	for _, at := range s.tbs {
		t.a.patchTbz(at, len(t.a.buf))
	}
}

// pyCounted falls through when the value of kind X k and payload X p holds a counted reference (a
// kind the kind table, mem.HdrPyCounted, marks model.KindCounted and a payload other than 0), and
// leaves the branches taken otherwise in none; it uses X10.
func (t *tmpl) pyCounted(k, p byte, none *pySlow) {
	t.pyKindBits(k, 10)
	none.tbs = append(none.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | 10) // tbz w10, #0 (KindCounted)
	none.cbs = append(none.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | uint32(p)) // cbz p
}

// pyKindBits loads kind X k's byte of the kind table (mem.HdrPyCounted) into W dst.
func (t *tmpl) pyKindBits(k, dst byte) {
	t.a.emit32(0x8B000000 | uint32(k)<<16 | regArena<<5 | uint32(dst))           // add dst, x1, k
	t.a.emit32(0x39400000 | mem.HdrPyCounted<<10 | uint32(dst)<<5 | uint32(dst)) // ldrb dst, [dst, #table]
}

// pyCountWord loads the prefix word of the cell X p names into X12, its arena offset into X10.
func (t *tmpl) pyCountWord(p byte) {
	t.a.emit32(0xD1000000 | mem.CellPrefixSize<<10 | uint32(p)<<5 | 10) // sub x10, p, #CellPrefixSize
	t.a.emit32(0xF8606800 | 10<<16 | regArena<<5 | 12)                  // ldr x12, [x1, x10]
}

// pyIncRef counts one more reference to the value of kind X k and payload X p, as incRef does: a
// mortal live object's count goes up, an immortal one's stays; a dead one, which incRef revives, joins
// slow. It uses X10 and X12.
func (t *tmpl) pyIncRef(k, p byte, s *pySlow) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0xF278059F) // tst x12, #(pyRCImmortal|pyRCDead)
	special := t.a.bCond(condNE)
	t.a.emit32(0x91400000 | pyRCOne>>12<<10 | 12<<5 | 12) // add x12, x12, #pyRCOne
	t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
	done := t.a.bUncond()
	t.a.patchBCond(special, len(t.a.buf))
	t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.a.patchBUncond(done, len(t.a.buf))
	t.pyLand(&none)
}

// tbBit is the bit field of a tbz or tbnz testing the one bit of mask m.
func tbBit(m uint64) uint32 { return uint32(bits.TrailingZeros64(m)) << 19 }

// pyStoreBarrier joins slow when a store of the value of kind X k and payload X p into the cell whose
// address is in X cell takes the write barrier in Go (py/runtime barrier): the cell is old and not
// remembered, and the value names a cell no count keeps (the kind table's model.KindBarrier) or an
// immortal object. It uses X w.
func (t *tmpl) pyStoreBarrier(cell, k, p, w byte, s *pySlow) {
	var free pySlow
	t.a.emit32(0x39400400 | uint32(cell)<<5 | uint32(w)) // ldrb w, [cell, #1]: the cell's collector flags
	free.tbs = append(free.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | tbBit(uint64(mem.FlagOld)) | uint32(w)) // tbz w, old
	free.tbs = append(free.tbs, len(t.a.buf))
	t.a.emit32(0x37000000 | tbBit(uint64(mem.FlagRemembered)) | uint32(w)) // tbnz w, remembered
	free.cbs = append(free.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | uint32(p)) // cbz p
	t.pyKindBits(k, w)
	s.tbs = append(s.tbs, len(t.a.buf))
	t.a.emit32(0x37000000 | tbBit(model.KindBarrier) | uint32(w)) // tbnz w, KindBarrier
	free.tbs = append(free.tbs, len(t.a.buf))
	t.a.emit32(0x36000000 | tbBit(model.KindCounted) | uint32(w))              // tbz w, KindCounted
	t.a.emit32(0xD1000000 | mem.CellPrefixSize<<10 | uint32(p)<<5 | uint32(w)) // sub xw, p, #CellPrefixSize
	t.a.emit32(0xF8606800 | uint32(w)<<16 | regArena<<5 | uint32(w))           // ldr xw, [x1, xw]: the count word
	s.tbs = append(s.tbs, len(t.a.buf))
	t.a.emit32(0x37000000 | tbBit(pyRCImmortal) | uint32(w)) // tbnz w, immortal
	t.pyLand(&free)
}

// pyDecRefCheck joins slow unless one reference fewer to the value of kind X k and payload X p leaves
// a counted object alive (decRef queues it in the zero table at zero): an uncounted value, an immortal
// object, or one counted more than the references the instruction lets go of, this one and the
// counted deaths'. It uses X10 and X12.
//
// A template that owes checks its deaths after this reference goes, so only this one counts.
func (t *tmpl) pyDecRefCheck(k, p byte, s *pySlow) {
	if t.owe {
		t.pyAlive(k, p, 2, s)
		return
	}
	t.pyAlive(k, p, 2+len(t.pyLoose), s)
}

// pyDecRef counts one reference fewer to the value of kind X k and payload X p, which pyDecRefCheck
// found leaves it alive. It uses X10 and X12.
func (t *tmpl) pyDecRef(k, p byte) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0xF278019F) // tst x12, #pyRCImmortal
	none.conds = append(none.conds, t.a.bCond(condNE))
	t.a.emit32(0xD1400000 | pyRCOne>>12<<10 | 12<<5 | 12) // sub x12, x12, #pyRCOne
	t.a.emit32(0xF8206800 | 10<<16 | regArena<<5 | 12)    // str x12, [x1, x10]
	t.pyLand(&none)
}

// pyElemSlot finds the element a small int index in X12 names in the list (or, with tuples, the tuple)
// of kind X9 and payload X11, the index's kind in X10: X14 is then the element slot's address less
// pyElemKind. A negative index counts from the end; any other container or index, or an index out of
// range, joins slow, and so does a store of slot val (val -1: no store) that takes the elements cell's
// barrier in Go (pyStoreBarrier). It uses X15, and X7 and X13 for a store.
func (t *tmpl) pyElemSlot(s *pySlow, tuples bool, val int) {
	t.a.cmpXImm(10, uint32(model.KInt))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.cmpXImm(9, uint32(model.KList))
	elems := -1
	if tuples {
		list := t.a.bCond(condEQ)
		t.a.cmpXImm(9, uint32(model.KTuple))
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.a.addX(14, regArena, 11)
		elems = t.a.bUncond()
		t.a.patchBCond(list, len(t.a.buf))
	} else {
		s.conds = append(s.conds, t.a.bCond(condNE))
	}
	// A list's elements are its object cell's internal cell.
	t.a.addX(14, regArena, 11)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	if val >= 0 {
		t.ldrAbs(13, regWindow, t.slot(uint16(val)))
		t.ldrAbs(15, regWindow, t.slot(uint16(val))+payloadOff)
		t.pyStoreBarrier(14, 13, 15, 7, s)
	}
	if elems >= 0 {
		t.a.patchBUncond(elems, len(t.a.buf))
	}
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.cmpXImm(12, 0)
	pos := t.a.bCond(condGE)
	t.a.addX(12, 12, 15)
	t.a.patchBCond(pos, len(t.a.buf))
	t.a.emit32(0xEB0F019F) // cmp x12, x15
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.emit32(0x8B000000 | 12<<16 | 4<<10 | 14<<5 | 14) // add x14, x14, x12, lsl #4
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
	var s pySlow
	t.pyDeathsCheck(&s, a, c)
	t.pyLoad(b, c)
	calls := t.pySpecialCallCold(mem.PyCtorGetItemOff, b, c)
	t.pyOpKernel(jitcore.GenPyStrSubscr, []uint64{value.KindString}, a, b, c)
	t.pySubscrBase(&s, c)
	// The dict kernel hashes a tuple too: one that dies here is let go of as any death, or joins slow.
	defer t.pyLooseOperands(b, c)()
	if !t.owe && t.pyTestedDeath(c) {
		t.pyUncountedReg(10, 13, &s)
	}
	hashed := t.pyDictHashed()
	var nohash []int
	t.pyElemOrDictSlot(&s, -1, nil, &nohash)
	t.a.ldrX(13, 14, pyElemKind)
	t.a.ldrX(15, 14, pyElemKind+payloadOff)
	answer := 0
	t.pyDictKernelCold(jitcore.GenPyDictSubscr, append(hashed, nohash...), &answer)
	answer = len(t.a.buf)
	t.pyWriteCounted(a, &s)
	if calls {
		// The continuation: __getitem__'s result, one reference, is in the out slot; slot a takes it
		// as the slot write does, and the operands that die are let go of as any death.
		t.t.Resume = len(t.a.buf)
		t.done = true
		defer t.pyLooseOperands(b, c)()
		t.ldrAbs(9, regWindow, t.slot(a))
		t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
		t.ldrAbs(10, regArena, mem.HdrStackSP)
		t.a.addX(10, regArena, 10)
		t.ldrAbs(14, 10, mem.FrameHeaderSize)
		t.ldrAbs(13, 10, mem.FrameHeaderSize+payloadOff)
		t.pyWriteOver(a)
	}
}

// pySpecialCallCold is pySpecialCall with the call in the cold part, an instance's branch to it the
// only code inline: true when the template makes calls, its continuation (Template.Resume) set by
// the time the cold part is placed.
func (t *tmpl) pySpecialCallCold(off uint32, obj uint16, args ...uint16) bool {
	if !t.pyCalls {
		return false
	}
	t.a.cmpXImm(9, uint32(model.KObj))
	inst := t.a.bCond(condEQ)
	back := len(t.a.buf)
	args = slices.Clone(args)
	t.outOfLine(pySlow{conds: []int{inst}}, func() {
		var x pyCallExits
		t.pySpecialCall(off, &x, obj, args...)
		t.a.patchBUncond(t.a.bUncond(), back)
		for _, at := range x.tbs {
			t.a.patchTbz(at, len(t.a.buf))
		}
		t.pyHandoff(&x.slow)
		for _, at := range x.continueAt {
			t.a.patchAdr(at, t.t.Resume)
		}
	})
	return true
}

// pySpecialCall calls the special method at offset off of the plan of the class of the instance in
// slot obj (kind X9, payload X11, after pyLoad) with the slots args, obj first, copied to its
// parameters, each counted one more, then the str pySpecialName names when it is set: a Python function the plan holds for the class's version tag
// that pyCallWith enters, its misses in x for pyCallResume. False when the template makes no calls.
// Any other value and a class without such a plan for its version fall through with X9 to X12 as
// pyLoad left them; a dead operand and a call pyCallWith would not enter go to x's misses.
func (t *tmpl) pySpecialCall(off uint32, x *pyCallExits, obj uint16, args ...uint16) bool {
	if !t.pyCalls {
		return false
	}
	var other pySlow
	t.a.cmpXImm(9, uint32(model.KObj))
	other.conds = append(other.conds, t.a.bCond(condNE))
	t.a.addX(16, regArena, 11)
	t.ldrAbs(17, 16, mem.CellHeaderSize+value.PyInstClassOff)
	t.a.cmpXImm(17, uint32(model.KClass))
	other.conds = append(other.conds, t.a.bCond(condNE))
	t.ldrWAt(17, 16, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.addX(17, regArena, 17)
	t.ldrWAt(16, 17, mem.CellHeaderSize+value.PyClsPlanOff+payloadOff)
	other.cbs = append(other.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 16) // cbz w16: no plan
	t.a.addX(16, regArena, 16)
	t.ldrWAt(14, 16, mem.PyCtorVersionOff)
	t.ldrWAt(15, 17, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.a.emit32(0x6B00001F | 15<<16 | 14<<5) // cmp w14, w15: the class's version tag
	other.conds = append(other.conds, t.a.bCond(condNE))
	t.ldrWAt(14, 16, off)
	other.cbs = append(other.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 14) // cbz w14: no such method
	for _, r := range args {
		t.ldrAbs(9, regWindow, t.slot(r))
		t.ldrAbs(11, regWindow, t.slot(r)+payloadOff)
		t.pyIncRefCheck(9, 11, &x.slow)
	}
	t.pySpecial = append(append(t.pySpecial[:0], obj), args...)
	t.pySpecialOff = off
	t.ldrWAt(14, 16, off)
	n := len(t.pySpecial)
	if t.pySpecialName != 0 {
		n++
	}
	t.pyCallWith(0, obj, 0, uint16(n), t.pyPC, 0, x, false)
	t.pySpecial = t.pySpecial[:0]
	t.pyLand(&other)
	return true
}

// pyDictHashed returns the branches taken for a dict (kind X9, ref X11) and a key of a kind its
// kernels hash (kind X10, payload X12) other than a str; any other operands fall through.
func (t *tmpl) pyDictHashed() (hashed []int) {
	t.a.cmpXImm(9, uint32(model.KDict))
	notDict := t.a.bCond(condNE)
	for _, kind := range []uint64{model.KTuple, model.KInt, model.KNone, model.KBool} {
		t.a.cmpXImm(10, uint32(kind))
		hashed = append(hashed, t.a.bCond(condEQ))
	}
	t.a.patchBCond(notDict, len(t.a.buf))
	return hashed
}

// pyDictKernelCold runs kernel k (jitcore.GenPyDictSubscr or GenPyDictHas), in the cold part which
// the branches of sites enter, on an operand region past the out slot: the dict (kind X9, ref X11)
// and the key (kind X10, payload X12) its arguments. Its answer, kind X13 and payload X15, goes on at
// *answer, set by the time the cold part is placed; a kernel that declines, and a missing key, hand
// off.
func (t *tmpl) pyDictKernelCold(k jitcore.HandKernel, sites []int, answer *int) {
	t.outOfLine(pySlow{conds: sites}, func() {
		var s pySlow
		t.pyRunKernel(k, &s, [2]byte{9, 11}, [2]byte{10, 12})
		t.a.cmpXImm(13, value.KindMissing)
		s.conds = append(s.conds, t.a.bCond(condEQ))
		t.a.patchBUncond(t.a.bUncond(), *answer)
		t.pyHandoff(&s)
	})
}

// pySeqAddKinds are the kinds of a left operand whose + PyOpAdd answers: strs, lists and tuples,
// but a list's += extends it.
func (t *tmpl) pySeqAddKinds() []uint64 {
	if t.pyInPlace {
		return []uint64{value.KindString, model.KTuple}
	}
	return []uint64{value.KindString, model.KList, model.KTuple}
}

// pyOpKernel runs kernel k, in the cold part, on slots b and c when slot b's value (kind X9, after
// pyLoad) is of one of kinds, and writes its answer to slot a as the slot write does (pyWriteCounted): an op its own path
// leaves to Go. A kernel that declines hands off; a kernel's answer is never a dead object, so the
// write's checks hold. A target among the deaths keeps the handoff; an operand among them that the
// template's own path takes for uncounted (pyDeathsCheck's tested) is let go of as any other death,
// which in a template that does not owe must be uncounted. Any other kind falls through with X9 to
// X12 as they were.
func (t *tmpl) pyOpKernel(k jitcore.HandKernel, kinds []uint64, a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		return
	}
	var hit []int
	for _, kind := range kinds {
		t.a.cmpXImm(9, uint32(kind))
		hit = append(hit, t.a.bCond(condEQ))
	}
	t.outOfLine(pySlow{conds: hit}, func() {
		var s pySlow
		t.pyLoad(b, c)
		defer t.pyLooseOperands(b, c)()
		if !t.owe {
			if t.pyTestedDeath(b) {
				t.pyUncountedReg(9, 13, &s)
			}
			if t.pyTestedDeath(c) {
				t.pyUncountedReg(10, 13, &s)
			}
		}
		t.pyRunKernel(k, &s, [2]byte{9, 11}, [2]byte{10, 12})
		t.pyWriteCounted(a, &s)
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
	var s pySlow
	t.pyDeathsCheck(&s)
	t.pyLoad(b, c)
	t.ldrAbs(4, regWindow, t.slot(c+1))
	t.ldrAbs(5, regWindow, t.slot(c+1)+payloadOff)
	t.ldrAbs(6, regWindow, t.slot(c+2))
	t.ldrAbs(7, regWindow, t.slot(c+2)+payloadOff)
	t.pyRunKernel(jitcore.GenPyGetSlice, &s, [2]byte{9, 11}, [2]byte{10, 12}, [2]byte{4, 5}, [2]byte{6, 7})
	t.pyWriteCounted(a, &s)
	t.pyHandoff(&s)
}

// pySetSlice is OpPySetSlice: slot a's slice by slots b to b+2 takes slot c's items, in jitcore's
// PySetSlice; a kernel that declines hands off.
func (t *tmpl) pySetSlice(a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s)
	t.pyKernelCall(jitcore.GenPySetSlice, &s, nil, []uint16{a, b, b + 1, b + 2, c}, t.handoff)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyHandoff(&s)
}

// pyExcMatch is OpPyExcMatch: slot a takes whether the exception in slot b matches the except
// clause's class or tuple of classes in slot c, in jitcore's PyExcMatch, as the slot write does; a
// kernel that declines hands off, as does a target that dies at once.
func (t *tmpl) pyExcMatch(a, b, c uint16) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s)
	t.pyKernelCall(jitcore.GenPyExcMatch, &s, nil, []uint16{b, c}, t.handoff)
	t.pyWriteCounted(a, &s)
}

// pyBuildDict is OpPyBuildDict: slot a takes the dict of slots b to b+2c-1's c pairs, built in
// jitcore's PyBuildDict, as the slot write does; a kernel that declines hands off, as does a target
// that dies at once.
func (t *tmpl) pyBuildDict(a, b, c uint16) {
	if slices.Contains(t.deaths, a) || c > pyMaxDisplay {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s)
	slots := make([]uint16, 2*c)
	for i := range slots {
		slots[i] = b + uint16(i)
	}
	t.pyKernelCall(jitcore.GenPyBuildDict, &s, nil, slots, t.handoff)
	t.pyWriteCounted(a, &s)
}

// pyMaxDisplay is the most pairs jitcore's PyBuildDict builds.
const pyMaxDisplay = 8

// pyRegion is the bytes of a kernel's operand region of n arguments past the out slot and the entry:
// the receiver, the callee and the arguments, two values' room at least.
func pyRegion(n int) uint32 { return uint32(32 + 16*max(n, 2)) }

// pyRunKernel runs kernel k on an operand region past the out slot: the receiver and the callee
// unbound, then the arguments, each the value of a kind and a payload register of args (not X15 to
// X17). A region past the stack's limit joins slow; a kernel that declines hands the instruction off
// with nothing changed. Its answer is then in X13 and X15. It uses X3, X9 and X13 to X17.
func (t *tmpl) pyRunKernel(k jitcore.HandKernel, s *pySlow, args ...[2]byte) {
	t.pyKernelCall(k, s, args, nil, t.handoff)
}

// pyKernelCall is pyRunKernel with the arguments of args and then window slots' values, whose
// decline runs decline's code, out of line.
func (t *tmpl) pyKernelCall(k jitcore.HandKernel, s *pySlow, args [][2]byte, slots []uint16, decline func()) {
	n := len(args) + len(slots)
	t.ldrAbs(16, regArena, mem.HdrStackSP)
	t.a.emit32(0x91000000 | (mem.FrameHeaderSize+32)<<10 | 16<<5 | 16) // add x16, x16, #past the out slot and the entry
	t.a.emit32(0x91000000 | pyRegion(n)<<10 | 16<<5 | 17)              // add x17, x16, #the region's size: its end
	t.ldrAbs(15, regArena, mem.HdrStackLimit)
	t.a.emit32(0xEB00001F | 15<<16 | 17<<5) // cmp x17, x15
	s.conds = append(s.conds, t.a.bCond(condHI))
	t.a.addX(16, regArena, 16)
	t.a.emit32(0xA9000000 | 31<<10 | 16<<5 | 31)         // stp xzr, xzr, [x16]: the receiver unbound
	t.a.emit32(0xA9000000 | 2<<15 | 31<<10 | 16<<5 | 31) // stp xzr, xzr, [x16, #16]: the callee
	for i, a := range args {
		t.a.emit32(0xA9000000 | uint32(4+2*i)<<15 | uint32(a[1])<<10 | 16<<5 | uint32(a[0])) // stp kind, payload, [x16, #32+16i]
	}
	for i, sl := range slots {
		t.ldrAbs(13, regWindow, t.slot(sl))
		t.ldrAbs(15, regWindow, t.slot(sl)+payloadOff)
		t.a.strX(13, 16, uint32(32+16*(len(args)+i)))
		t.a.strX(15, 16, uint32(40+16*(len(args)+i)))
	}
	t.a.emit32(0xAA1003E3) // mov x3, x16
	t.a.movImm64(9, uint64(n)<<32)
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.a.ldrX(16, 16, uint32(k)*8)      // the kernel
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	answer := t.a.bUncond()
	// The decline: a branch to its code in the cold part.
	d := t.a.bUncond()
	t.outOfLine(pySlow{}, func() {
		t.a.patchBUncond(d, len(t.a.buf))
		decline()
	})
	t.a.patchBUncond(answer, len(t.a.buf))
	t.ldrAbs(16, regArena, mem.HdrStackSP)
	t.a.addX(16, regArena, 16)
	t.ldrAbs(13, 16, mem.FrameHeaderSize)
	t.ldrAbs(15, 16, mem.FrameHeaderSize+payloadOff)
}

// pyOldCheck joins slow unless the slot write over the old value of kind X7 and payload X8 leaves it
// alive (pyDecRefCheck); with counted deaths it must be uncounted, so the deaths' checks hold. It uses
// X10 and X12.
func (t *tmpl) pyOldCheck(s *pySlow) {
	if len(t.pyLoose) == 0 || t.owe {
		t.pyDecRefCheck(7, 8, s)
		return
	}
	t.a.emit32(0xAA0703EA) // mov x10, x7
	t.pyUncounted(s)
}

// pyWriteCounted writes the value of kind X13 and payload X15 to slot a as the interpreter's slot
// write does: the value counted one reference more, the slot's old value one fewer. A dead new value
// joins slow, which hands off after it; an old value whose count would reach zero does too, but in a
// template that owes it goes to Go past the write, which lets go of it and then of the deaths. Then
// the deaths go and the code goes on to the next instruction. It uses X7, X8, X10 and X12.
func (t *tmpl) pyWriteCounted(a uint16, s *pySlow) {
	t.ldrAbs(7, regWindow, t.slot(a))
	t.ldrAbs(8, regWindow, t.slot(a)+payloadOff)
	switch {
	case !t.owe && len(t.pyLoose) == 0 && !t.inline:
		t.pyCallStub(jitcore.HandPyCountedSwap)
		s.conds = append(s.conds, t.a.bCond(condNE))
	case !t.owe:
		t.pyOldCheck(s)
		fallthrough
	default:
		t.pyIncRef(13, 15, s)
	}
	t.strX(13, t.slot(a))
	t.strX(15, t.slot(a)+payloadOff)
	var last pySlow
	if t.owe {
		t.pyAlive(7, 8, 2, &last)
	}
	if t.owe || len(t.pyLoose) > 0 || t.inline {
		t.pyDecRef(7, 8)
	}
	t.pyRelease()
	t.edge(EdgeToNext)
	if t.owe {
		t.outOfLine(last, func() {
			t.a.strX(7, regArena, mem.HdrPyOwed)
			t.a.strX(8, regArena, mem.HdrPyOwed+payloadOff)
			t.pyDropOwed(nil)
			t.owed()
		})
	}
	t.pyColdFrom(s)
	t.handoff()
}

// pyDropKinds are the kinds of the values jitcore's PyDrop frees.
var pyDropKinds = []uint64{model.KTuple, model.KList, model.KDict, model.KIter, model.KDictView, model.KRange}

// pyDropOwed frees the old value of kind X7 and payload X8 a write left at zero, owed to Go at
// mem.HdrPyOwed, in jitcore's PyDrop: then the deaths go and the code goes on to the next
// instruction, then running first when it is not nil. Any other kind, and a value the kernel
// declines, fall to the owed exit that follows.
func (t *tmpl) pyDropOwed(then func()) {
	var hit []int
	for _, kind := range pyDropKinds {
		t.a.cmpXImm(7, uint32(kind))
		hit = append(hit, t.a.bCond(condEQ))
	}
	skip := t.a.bUncond()
	t.patchAll(hit)
	var full pySlow
	t.pyKernelCall(jitcore.GenPyDrop, &full, [][2]byte{{7, 8}}, nil, t.owed)
	t.a.strX(31, regArena, mem.HdrPyOwed)
	t.a.strX(31, regArena, mem.HdrPyOwed+payloadOff)
	if then != nil {
		then()
	}
	t.pyRelease()
	t.edge(EdgeToNext)
	t.a.patchBUncond(skip, len(t.a.buf))
	t.pyLand(&full)
}

// pySetItem is OpPySetItem of a list and a small int index, or of a dict, not a class's, and a str
// key it holds (pyDictSlot): the element or value slot takes slot c's value, counted one reference
// more, and lets go of the old one, as setSlot and tableStore do; an old value whose count would
// reach zero hands off.
func (t *tmpl) pySetItem(a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, b)
	t.pyLoad(a, b)
	calls := t.pySpecialCallCold(mem.PyCtorSetItemOff, a, b, c)
	t.pySubscrBase(&s, b)
	var store []int
	t.pyElemOrDictSlot(&s, int(c), &store, &store)
	t.a.ldrX(9, 14, pyElemKind)
	t.a.ldrX(11, 14, pyElemKind+payloadOff)
	t.ldrAbs(13, regWindow, t.slot(c))
	t.ldrAbs(15, regWindow, t.slot(c)+payloadOff)
	t.pySwapCounts(9, 11, &s, func() {
		t.a.strX(13, 14, pyElemKind)
		t.a.strX(15, 14, pyElemKind+payloadOff)
	})
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyColdFrom(&s)
	t.handoff()
	t.patchAll(store)
	var ks pySlow
	t.pyLoad(a, b)
	t.pySubscrBase(&ks, b)
	// The store kernel takes any key it hashes, a tuple, a function, a class or a module too: one
	// that dies here is let go of as any death, or joins slow.
	restore := t.pyLooseOperands(b, c)
	if !t.owe && t.pyTestedDeath(b) {
		t.pyUncountedReg(10, 13, &ks)
	}
	t.pyKernelCall(jitcore.GenPyDictStore, &ks, [][2]byte{{9, 11}, {10, 12}}, []uint16{c}, t.handoff)
	t.pyRelease()
	t.edge(EdgeToNext)
	restore()
	t.pyHandoff(&ks)
	if calls {
		// The continuation: __setitem__ returned None, which the store drops, and the deaths go as
		// any store's; another result is Go's to let go of.
		t.t.Resume = len(t.a.buf)
		t.done = true
		defer t.pyLooseOperands(b, c)()
		t.ldrAbs(10, regArena, mem.HdrStackSP)
		t.a.addX(10, regArena, 10)
		t.ldrAbs(9, 10, mem.FrameHeaderSize)
		t.a.cmpXImm(9, uint32(model.KNone))
		other := t.a.bCond(condNE)
		t.pyRelease()
		t.edge(EdgeToNext)
		t.a.patchBCond(other, len(t.a.buf))
		t.handoff()
	}
}

// pyIs is OpPyIs: whether slots b and c hold the same value, kind and payload.
func (t *tmpl) pyIs(a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a)
	t.pyLoad(b, c)
	t.a.emit32(0xCA000000 | 10<<16 | 9<<5 | 13)  // eor x13, x9, x10
	t.a.emit32(0xCA000000 | 12<<16 | 11<<5 | 14) // eor x14, x11, x12
	t.a.emit32(0xAA000000 | 14<<16 | 13<<5 | 13) // orr x13, x13, x14
	t.a.cmpXImm(13, 0)
	t.a.emit32(csetCond(13, condEQ))
	t.a.movz(14, uint16(model.KBool), 0)
	t.pyResult(a, &s)
}

// The fields of an iterator record (records.go): an elements cell whose slot 0 holds the variant,
// slot 1 the sequence and slot 2 the position, model.RecIter's.
const (
	pyIterVariant = pyElemKind + payloadOff
	pyIterSeq     = pyElemKind + mem.SlotSize
	pyIterPos     = pyElemKind + 2*mem.SlotSize + payloadOff
	// pyChainCur is the field of an itertools.chain's record (model.RecTool) holding its current
	// iterator: slot 4, after the kind, the integer and the source.
	pyChainCur = pyElemKind + 4*mem.SlotSize
	pyIterDone = -1 // py/runtime iterDone
)

// The fields of a range (records.go), model.RecRange's: slots 1 to 3 hold start, stop and step.
const (
	pyRangeStart = pyElemKind + mem.SlotSize
	pyRangeStop  = pyRangeStart + mem.SlotSize
	pyRangeStep  = pyRangeStop + mem.SlotSize
)

// pyForIter is OpPyForIter of a forward iterator (model.RecIter) over a list, a tuple or a range of
// small ints, as next does: the next element into slot c, counted as the slot write counts it, and the
// position past it. Past a list's or a tuple's end the position becomes done, past a range's it stays,
// and the loop exits to the branch target. An itertools.chain steps its current iterator when that is
// one over a list or a tuple. Any other iterator steps in a kernel (pyIterKernel); one that declines,
// and a target that dies at once, hand off.
func (t *tmpl) pyForIter(b, c uint16) {
	if slices.Contains(t.deaths, c) {
		t.handoff()
		return
	}
	var s, k pySlow
	t.pyDeathsCheck(&s, c)
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.a.cmpXImm(9, uint32(model.KIter))
	notIter := t.a.bCond(condNE)
	t.a.addX(9, regArena, 11)                              // the record
	t.a.emit32(0x39400000 | pyIterVariant<<10 | 9<<5 | 10) // ldrb w10, [x9, #variant]
	t.a.cmpXImm(10, uint32(model.RecRevIter))
	reversed := t.a.bCond(condEQ)
	t.a.cmpXImm(10, uint32(model.RecIter))
	chain := t.a.bCond(condNE)
	t.a.ldrX(10, 9, pyIterSeq)
	t.a.ldrX(11, 9, pyIterSeq+payloadOff)
	t.a.ldrX(12, 9, pyIterPos)
	t.a.cmpXImm(10, uint32(model.KRange))
	isRange := t.a.bCond(condEQ)
	t.a.cmpXImm(10, uint32(model.KList))
	list := t.a.bCond(condEQ)
	t.a.cmpXImm(10, uint32(model.KTuple))
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.addX(14, regArena, 11)
	elems := t.a.bUncond()
	t.a.patchBCond(list, len(t.a.buf))
	t.a.addX(14, regArena, 11)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	t.a.patchBUncond(elems, len(t.a.buf))
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.emit32(0xEB0F019F) // cmp x12, x15: a done position is past every length, unsigned
	end := t.a.bCond(condHS)
	t.a.emit32(0x8B000000 | 12<<16 | 4<<10 | 14<<5 | 14) // add x14, x14, x12, lsl #4
	t.a.emit32(0x91000400 | 12<<5 | 11)                  // add x11, x12, #1
	t.a.ldrX(13, 14, pyElemKind)
	t.a.ldrX(15, 14, pyElemKind+payloadOff)
	write := t.a.bUncond()

	// A range of small ints yields start+pos*step while that is short of stop.
	t.a.patchBCond(isRange, len(t.a.buf))
	t.a.cmpXImm(12, 0)
	exhausted := []int{t.a.bCond(condMI)} // done
	t.a.addX(14, regArena, 11)
	for _, f := range []uint32{pyRangeStart, pyRangeStop, pyRangeStep} {
		t.a.ldrX(10, 14, f)
		t.a.cmpXImm(10, uint32(model.KInt))
		s.conds = append(s.conds, t.a.bCond(condNE)) // a range of big ints
	}
	t.a.ldrX(7, 14, pyRangeStart+payloadOff)
	t.a.ldrX(8, 14, pyRangeStop+payloadOff)
	t.a.ldrX(10, 14, pyRangeStep+payloadOff)
	t.a.emit32(0x9B007C00 | 10<<16 | 12<<5 | 15)     // mul x15, x12, x10
	t.a.emit32(0x9B407C00 | 10<<16 | 12<<5 | 14)     // smulh x14, x12, x10
	t.a.emit32(0xEB80001F | 15<<16 | 63<<10 | 14<<5) // cmp x14, x15, asr #63
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.emit32(0xAB0F00EF) // adds x15, x7, x15
	s.conds = append(s.conds, t.a.bCond(condVS))
	t.a.cmpXImm(10, 0)
	down := t.a.bCond(condMI)
	t.a.emit32(0xEB0801FF) // cmp x15, x8
	exhausted = append(exhausted, t.a.bCond(condGE))
	inRange := t.a.bUncond()
	t.a.patchBCond(down, len(t.a.buf))
	t.a.emit32(0xEB0801FF)                        // cmp x15, x8
	exhausted = append(exhausted, t.a.bCond(0xD)) // le
	t.a.patchBUncond(inRange, len(t.a.buf))
	t.a.emit32(0x91000400 | 12<<5 | 11) // add x11, x12, #1
	t.a.movz(13, uint16(model.KInt), 0)

	t.a.patchBUncond(write, len(t.a.buf))
	writeAt := len(t.a.buf)
	t.ldrAbs(7, regWindow, t.slot(c))
	t.ldrAbs(8, regWindow, t.slot(c)+payloadOff)
	store := func() {
		t.a.strX(11, 9, pyIterPos)
		t.strX(13, t.slot(c))
		t.strX(15, t.slot(c)+payloadOff)
	}
	if t.owe || len(t.pyLoose) == 0 {
		t.pySwapCounts(7, 8, &s, store)
	} else {
		t.pyOldCheck(&s)
		t.pyIncRef(13, 15, &s)
		store()
		t.pyDecRef(7, 8)
	}
	t.pyRelease()
	t.edge(EdgeToNext)

	// A reversed list's iterator (RecRevIter) counts its position down: the element before it, the
	// end at position 0 or past, a list that shrank below the position left to Go; a reversed tuple's
	// steps in the kernel. They, the other iterators and the end are in the cold part.
	t.coldFrom([]int{reversed})
	t.a.ldrW(12, 9, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.cmpXImm(12, 3)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(10, 9, pyIterSeq)
	t.a.cmpXImm(10, uint32(model.KList)) // another sequence's is the kernel's
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrX(11, 9, pyIterSeq+payloadOff)
	t.a.ldrX(12, 9, pyIterPos)
	t.a.cmpXImm(12, 0)
	revEnd := t.a.bCond(0xD) // le
	t.a.addX(14, regArena, 11)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.emit32(0xEB0F019F)                               // cmp x12, x15
	s.conds = append(s.conds, t.a.bCond(0x8))            // hi: the list shrank below the position
	t.a.emit32(0xD1000400 | 12<<5 | 11)                  // sub x11, x12, #1
	t.a.emit32(0x8B000000 | 11<<16 | 4<<10 | 14<<5 | 14) // add x14, x14, x11, lsl #4
	t.a.ldrX(13, 14, pyElemKind)
	t.a.ldrX(15, 14, pyElemKind+payloadOff)
	back := t.a.bUncond()
	t.a.patchBUncond(back, writeAt)

	// An itertools.chain whose current iterator is a forward one over a list or a tuple steps that
	// iterator; its end, where the chain takes its next iterable, and any other chain are the kernel's.
	t.a.patchBCond(chain, len(t.a.buf))
	t.a.cmpXImm(10, uint32(model.RecTool))
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrW(12, 9, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.cmpXImm(12, 5)
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrX(10, 9, pyIterSeq+payloadOff)
	t.a.cmpXImm(10, model.ToolChain)
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrX(10, 9, pyChainCur)
	t.a.cmpXImm(10, uint32(model.KIter))
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrX(11, 9, pyChainCur+payloadOff)
	t.a.addX(9, regArena, 11)                              // the current iterator
	t.a.emit32(0x39400000 | pyIterVariant<<10 | 9<<5 | 10) // ldrb w10, [x9, #variant]
	t.a.cmpXImm(10, uint32(model.RecIter))
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.ldrX(10, 9, pyIterSeq)
	t.a.ldrX(11, 9, pyIterSeq+payloadOff)
	t.a.ldrX(12, 9, pyIterPos)
	t.a.addX(14, regArena, 11)
	t.a.cmpXImm(10, uint32(model.KList))
	chainTuple := t.a.bCond(condNE)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	chainElems := t.a.bUncond()
	t.a.patchBCond(chainTuple, len(t.a.buf))
	t.a.cmpXImm(10, uint32(model.KTuple))
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.patchBUncond(chainElems, len(t.a.buf))
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.emit32(0xEB0F019F)                               // cmp x12, x15
	k.conds = append(k.conds, t.a.bCond(condHS))         // the kernel takes the next iterable
	t.a.emit32(0x8B000000 | 12<<16 | 4<<10 | 14<<5 | 14) // add x14, x14, x12, lsl #4
	t.a.emit32(0x91000400 | 12<<5 | 11)                  // add x11, x12, #1
	t.a.ldrX(13, 14, pyElemKind)
	t.a.ldrX(15, 14, pyElemKind+payloadOff)
	again := t.a.bUncond()
	t.a.patchBUncond(again, writeAt)
	t.a.patchBCond(revEnd, len(t.a.buf))
	t.a.patchBCond(end, len(t.a.buf))
	// The end of an iterator holding a list subclass's instance (ownedIter) lets go of it: Go's.
	t.a.ldrW(12, 9, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.cmpXImm(12, 3)
	k.conds = append(k.conds, t.a.bCond(condNE))
	t.a.movImm64(12, uint64(pyIterDone&(1<<64-1)))
	t.a.strX(12, 9, pyIterPos)
	t.patchAll(exhausted)
	t.pyRelease()
	t.edge(EdgeToTarget)
	t.pyIterKernel(b, c, &k, &s)
	t.pyHandoff(&s)
	t.pyForIterGen(c, notIter)
}

// pyIterKernel is pyForIter's step of an iterator its own path leaves (k's branches), jitcore's
// PyIterNext, past the check that slot c's old value outlives the write: the item into slot c, or at
// the end the branch to the target. The kernel answers no dead object and lets go of nothing an item
// leaves, so the write's checks past it hold.
func (t *tmpl) pyIterKernel(b, c uint16, k, s *pySlow) {
	t.patchAll(k.conds)
	t.ldrAbs(7, regWindow, t.slot(c))
	t.ldrAbs(8, regWindow, t.slot(c)+payloadOff)
	t.pyOldCheck(s)
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.pyRunKernel(jitcore.GenPyIterNext, s, [2]byte{9, 11})
	t.a.cmpXImm(13, value.KindMissing)
	item := t.a.bCond(condNE)
	t.pyRelease()
	t.edge(EdgeToTarget)
	t.a.patchBCond(item, len(t.a.buf))
	t.pyWriteCounted(c, s)
}

// pyBits is &, |, ^, << and >> of two small ints (smallBits): & | ^ always small; >> by a count past 63
// as by 63; << while the result stays small. A negative count hands off for the ValueError, a larger
// << for the big int.
func (t *tmpl) pyBits(op bytecode.Op, a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b, c)
	t.pyLoad(b, c)
	s.conds = append(s.conds, t.pyBothInt()...)
	switch op {
	case bytecode.OpPyAnd:
		t.a.emit32(0x8A000000 | 12<<16 | 11<<5 | 13) // and x13, x11, x12
	case bytecode.OpPyOr:
		t.a.emit32(0xAA000000 | 12<<16 | 11<<5 | 13) // orr x13, x11, x12
	case bytecode.OpPyXor:
		t.a.emit32(0xCA000000 | 12<<16 | 11<<5 | 13) // eor x13, x11, x12
	case bytecode.OpPyRShift:
		s.tbs = append(s.tbs, len(t.a.buf))
		t.a.emit32(tbnzSign(12))
		t.a.movz(14, 63, 0)
		t.a.cmpXImm(12, 63)
		t.a.emit32(0x9A800000 | 14<<16 | 0xB<<12 | 12<<5 | 14) // csel x14, x12, x14, lt
		t.a.emit32(0x9AC02800 | 14<<16 | 11<<5 | 13)           // asr x13, x11, x14
	case bytecode.OpPyLShift:
		t.a.cmpXImm(12, 62)
		s.conds = append(s.conds, t.a.bCond(condHI)) // a negative count is past 62 unsigned
		t.a.emit32(0x9AC02000 | 12<<16 | 11<<5 | 13) // lsl x13, x11, x12
		t.a.emit32(0x9AC02800 | 12<<16 | 13<<5 | 14) // asr x14, x13, x12
		t.a.emit32(0xEB0B01DF)                       // cmp x14, x11
		s.conds = append(s.conds, t.a.bCond(condNE))
		t.pySmall(&s)
	}
	t.a.movz(14, uint16(model.KInt), 0)
	t.pyResult(a, &s)
}

// pyBuildSet is OpPyBuildSet of the c slots from b, at most value.PTMaxNew (none for a
// comprehension's set), by its kernel (jitcore.GenPyBuildSet): the new set, counted, over slot
// a's old value. A constant display, a longer one and a set that dies at once hand off.
func (t *tmpl) pyBuildSet(a, b, c uint16) {
	if c > value.PTMaxNew || slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var s pySlow
	t.pyDeathsCheck(&s)
	items := make([]uint16, c)
	for i := range items {
		items[i] = b + uint16(i)
	}
	t.pyKernelCall(jitcore.GenPyBuildSet, &s, nil, items, t.handoff)
	t.pyWriteCounted(a, &s)
}

// pyKernelOp is an instruction of slots a and b that kernel k does whole, whose None it drops:
// OpPySetAdd (set.add), OpPyListExtend (list.extend) and OpPyDictMerge. A kernel that declines hands
// off.
func (t *tmpl) pyKernelOp(k jitcore.HandKernel, a, b uint16) {
	var s pySlow
	t.pyDeathsCheck(&s)
	t.pyKernelNext(k, &s, a, b)
	t.pyHandoff(&s)
}

// pyKernelNext runs kernel k on the slots' values, lets go of the deaths and goes on to the next
// instruction; a decline hands off.
func (t *tmpl) pyKernelNext(k jitcore.HandKernel, s *pySlow, slots ...uint16) {
	t.pyKernelCall(k, s, nil, slots, t.handoff)
	t.pyRelease()
	t.edge(EdgeToNext)
}

// pyListAppend is OpPyListAppend of slot b's value to the list in slot a while it has room, as
// listAppend does: the value counted one reference more over the hole past the end, the length one
// more. A full list grows in list.append's kernel; a store that takes the elements cell's barrier in
// Go (pyStoreBarrier) hands off.
func (t *tmpl) pyListAppend(a, b uint16) {
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(9, regWindow, t.slot(a))
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.a.cmpXImm(9, uint32(model.KList))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(14, regArena, 11)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.ldrW(12, 14, mem.CellHeaderSize+value.ElemCapOff)
	t.a.emit32(0xEB0C01FF) // cmp x15, x12
	full := t.a.bCond(condHS)
	t.ldrAbs(7, regWindow, t.slot(b))
	t.ldrAbs(8, regWindow, t.slot(b)+payloadOff)
	t.pyStoreBarrier(14, 7, 8, 12, &s)
	t.a.emit32(0x8B000000 | 15<<16 | 4<<10 | 14<<5 | 9) // add x9, x14, x15, lsl #4: the slot past the end
	t.a.ldrX(10, 9, pyElemKind)
	t.pyUncounted(&s) // the hole there
	t.pyIncRef(7, 8, &s)
	t.a.strX(7, 9, pyElemKind)
	t.a.strX(8, 9, pyElemKind+payloadOff)
	t.a.emit32(0x11000400 | 15<<5 | 15)                                                  // add w15, w15, #1
	t.a.emit32(0xB9000000 | (mem.CellHeaderSize+value.ElemLengthOff)/4<<10 | 14<<5 | 15) // str w15, [x14, #length]
	t.pyRelease()
	t.edge(EdgeToNext)
	t.a.patchBCond(full, len(t.a.buf))
	t.pyKernelNext(jitcore.GenPyListAppend, &s, a, b)
	t.pyHandoff(&s)
}

// pyIncRefCheck joins slow when one more reference to the value of kind X k and payload X p would
// revive a dead object (incRef), the only count change Go makes. It uses X10 and X12.
func (t *tmpl) pyIncRefCheck(k, p byte, s *pySlow) {
	var none pySlow
	t.pyCounted(k, p, &none)
	t.pyCountWord(p)
	t.a.emit32(0x92780000 | 1<<10 | 12<<5 | 12) // and x12, x12, #(pyRCImmortal|pyRCDead)
	t.a.cmpXImm(12, pyRCDead)
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.pyLand(&none)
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
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.a.cmpXImm(9, uint32(model.KList))
	list := t.a.bCond(condEQ)
	t.a.cmpXImm(9, uint32(model.KTuple))
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.addX(14, regArena, 11)
	elems := t.a.bUncond()
	t.a.patchBCond(list, len(t.a.buf))
	t.a.addX(14, regArena, 11)
	t.a.ldrW(14, 14, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.addX(14, regArena, 14)
	t.a.patchBUncond(elems, len(t.a.buf))
	t.a.ldrW(15, 14, mem.CellHeaderSize+value.ElemLengthOff)
	t.a.cmpXImm(15, uint32(c))
	s.conds = append(s.conds, t.a.bCond(condNE))
	for i := range c {
		t.ldrAbs(10, regWindow, t.slot(a+i))
		t.pyUncounted(&s)
	}
	// Every check before the first write; the elements are read again for the writes, which no code
	// between can change.
	for i := range uint32(c) {
		t.a.ldrX(7, 14, pyElemKind+i*mem.SlotSize)
		t.a.ldrX(8, 14, pyElemKind+i*mem.SlotSize+payloadOff)
		t.pyIncRefCheck(7, 8, &s)
	}
	for i := range c {
		t.a.ldrX(7, 14, pyElemKind+uint32(i)*mem.SlotSize)
		t.a.ldrX(8, 14, pyElemKind+uint32(i)*mem.SlotSize+payloadOff)
		t.pyIncRef(7, 8, &s)
		t.strX(7, t.slot(a+i))
		t.strX(8, t.slot(a+i)+payloadOff)
	}
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyHandoff(&s)
}

// pyUnary is -, + and ~ of a small int (- of model.MinSmall leaves the small ints and hands off) and
// - and + of a float (- flips the sign bit, NaN's included), as neg, unaryPos and invert do; a bool
// (whose + and ~ are ints) and anything else hand off.
func (t *tmpl) pyUnary(op bytecode.Op, a, b uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b)
	t.ldrAbs(9, regWindow, t.slot(b))
	t.ldrAbs(11, regWindow, t.slot(b)+payloadOff)
	t.a.cmpXImm(9, uint32(model.KInt))
	notInt := t.a.bCond(condNE)
	switch op {
	case bytecode.OpPyNeg:
		t.a.emit32(0xCB0B03ED) // neg x13, x11
		t.pySmall(&s)
	case bytecode.OpPyPos:
		t.a.emit32(0xAA0B03ED) // mov x13, x11
	case bytecode.OpPyInvert:
		t.a.emit32(0xAA2B03ED) // mvn x13, x11
	}
	t.a.movz(14, uint16(model.KInt), 0)
	write := t.a.bUncond()
	t.a.patchBCond(notInt, len(t.a.buf))
	if op == bytecode.OpPyInvert {
		s.conds = append(s.conds, t.a.bCond(condAL))
	} else {
		t.a.cmpXImm(9, uint32(model.KFloat))
		s.conds = append(s.conds, t.a.bCond(condNE))
		if op == bytecode.OpPyNeg {
			t.a.emit32(0xD241016D) // eor x13, x11, #(1<<63)
		} else {
			t.a.emit32(0xAA0B03ED) // mov x13, x11
		}
		t.a.movz(14, uint16(model.KFloat), 0)
	}
	t.a.patchBUncond(write, len(t.a.buf))
	t.pyResult(a, &s)
}

// pyCallStub calls shared kernel k (jitcore.HandPyCountedSwap) with its return in X17: a B its
// placement sets, or through the kernel table when t is indirect. It uses X16 and X17.
func (t *tmpl) pyCallStub(k jitcore.HandKernel) {
	if !t.indirect {
		t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, past the B
		t.kernels = append(t.kernels, KernelRef{At: t.kbase + int32(len(t.a.buf)), K: k})
		t.a.emit32(0x14000000) // b the kernel
		return
	}
	t.ldrAbs(16, regArena, uint32(mem.HdrJitCore))
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(k)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, past the BR
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
}

// pySwapCounts is a counted store's counts around store, which writes the value of kind X13 and
// payload X15 over the old value of kind X k and payload X p: pyDecRefCheck of the old value,
// pyIncRef of the new one, store, pyDecRef of the old one. When pyDecRefCheck asks for two references
// the shared kernel jitcore.HandPyCountedSwap counts both, the old value moved to X7 and X8. It uses
// X10 and X12, and then X7, X8, X16 and X17.
func (t *tmpl) pySwapCounts(k, p byte, s *pySlow, store func()) {
	if t.inline || !t.owe && len(t.pyLoose) > 0 {
		t.pyDecRefCheck(k, p, s)
		t.pyIncRef(13, 15, s)
		store()
		t.pyDecRef(k, p)
		return
	}
	if k != 7 {
		t.a.emit32(0xAA0003E0 | uint32(k)<<16 | 7) // mov x7, k
	}
	if p != 8 {
		t.a.emit32(0xAA0003E0 | uint32(p)<<16 | 8) // mov x8, p
	}
	t.pyCallStub(jitcore.HandPyCountedSwap)
	s.conds = append(s.conds, t.a.bCond(condNE))
	store()
}

// pyIncRefShared is pyIncRef of the value of kind X13 and payload X15 in the shared kernel
// jitcore.HandPyIncRef. It uses X10, X12, X16 and X17.
func (t *tmpl) pyIncRefShared(s *pySlow) {
	if t.inline {
		t.pyIncRef(13, 15, s)
		return
	}
	t.pyCallStub(jitcore.HandPyIncRef)
	s.conds = append(s.conds, t.a.bCond(condNE))
}

// pyForIterGen is amd64's: pyForIter's step of a generator (notIter's branch, the iterator's kind in
// X9 and its object in X11), resumed in machine code by jitcore's HandPyGenResume, whose return
// address is the B to the continuation (Template.Resume). The step's value, one reference in the out
// slot, goes into slot c, whose old value is let go of; the generator's end (the out slot unbound)
// goes to the target. A release that would reach zero exits past the step, Go writing the value
// (finishCall). A declined resume, a step with deaths and any other iterator hand off with nothing
// changed.
func (t *tmpl) pyForIterGen(c uint16, notIter int) {
	t.a.patchBCond(notIter, len(t.a.buf))
	if len(t.deaths) != 0 {
		t.handoff()
		return
	}
	t.a.cmpXImm(9, uint32(model.KGen))
	other := t.a.bCond(condNE)
	t.a.emit32(0xAA0B03E4) // mov x4, x11: the generator
	t.a.movImm64(6, uint64(t.pyPC))
	t.ldrAbs(16, regArena, mem.HdrJitCore)
	t.ldrAbs(16, 16, uint32(8*jitcore.HandIndex(jitcore.HandPyGenResume)))
	t.a.emit32(0x10000000 | 2<<5 | 17) // adr x17, the B two instructions on
	t.a.emit32(0xD61F0000 | 16<<5)     // br x16
	cont := t.a.bUncond()
	t.a.patchBCond(other, len(t.a.buf))
	t.handoff() // a decline comes back 4 bytes past the return address
	t.a.patchBUncond(cont, len(t.a.buf))
	t.t.Resume = len(t.a.buf)
	t.ldrAbs(9, regArena, mem.HdrStackSP)
	t.a.addX(9, regArena, 9)
	t.ldrAbs(14, 9, mem.FrameHeaderSize)
	t.ldrAbs(15, 9, mem.FrameHeaderSize+payloadOff)
	end := len(t.a.buf)
	t.a.emit32(0xB4000000 | 14) // cbz x14: the generator returned
	var done pySlow
	t.ldrAbs(9, regWindow, t.slot(c))
	t.ldrAbs(11, regWindow, t.slot(c)+payloadOff)
	t.pyAliveDecRef(9, 11, 2, &done)
	t.strX(14, t.slot(c))
	t.strX(15, t.slot(c)+payloadOff)
	t.edge(EdgeToNext)
	t.a.patchCbz(end, len(t.a.buf))
	t.edge(EdgeToTarget)
	t.pyHandoff(&done)
}

// pyPow is ** (OpPyPow) of two floats, the PyOpPow kernel's; anything else hands off.
func (t *tmpl) pyPow(a, b, c uint16) {
	var s pySlow
	t.pyDeathsCheck(&s, a, b, c)
	t.pyLoad(b, c)
	t.pyOpKernel(jitcore.GenPyOpPow, []uint64{model.KFloat}, a, b, c)
	t.pyHandoff(&s)
}
