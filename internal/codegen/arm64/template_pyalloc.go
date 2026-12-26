//go:build arm64

package arm64

import (
	"slices"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyBuildMax is the most items a tuple template builds, as amd64's.
const pyBuildMax = 6

// pyAllocCells joins slow unless the births log has room for one more cell (mem.BirthLogRoom) and allocation is on
// (mem.HdrPrefixLimit is not 0), then takes a block of each of totals' bytes into the register of
// regs alongside: off its class's free list in the arena when that is not empty (mem.FreeArenaMin to
// mem.FreeArenaMax), as Go's allocator takes an exact fit first, else from the allocation buffer,
// whose room under the ceiling it checks for those blocks before any write. It leaves the births
// log's word in X9 and the cells logged in X11, and uses X12, X15, X16 and X17.
func (t *tmpl) pyAllocCells(totals []uint32, regs []byte, s *pySlow) {
	t.a.ldrX(9, regArena, mem.HdrBirthLog)
	t.a.emit32(0xD360FD2B)     // lsr x11, x9, #32
	t.a.emit32(0x2A0903F0)     // mov w16, w9: the births log's body
	t.a.addX(16, regArena, 16) // its address
	t.a.ldrW(17, 16, mem.BirthLogRoom)
	t.a.emit32(0x6B11017F) // cmp w11, w17
	s.conds = append(s.conds, t.a.bCond(condHS))
	t.a.ldrX(15, regArena, mem.HdrPrefixLimit)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(cbzX(15))
	for i, total := range totals {
		if h, ok := pyFreeHead(total); ok {
			t.a.ldrW(regs[i], 16, h)
		} else {
			t.a.emit32(0xAA1F03E0 | uint32(regs[i])) // mov x, xzr: from the buffer
		}
	}
	// The buffer's room for the blocks no free list has.
	rebump := len(t.a.buf)
	t.a.emit32(0xAA1F03EC) // mov x12, xzr
	for i, total := range totals {
		popped := t.pyCbnz(regs[i])
		t.a.emit32(0x91000000 | total<<10 | 12<<5 | 12) // add x12, x12, #total
		t.a.patchCbz(popped, len(t.a.buf))
	}
	t.a.ldrX(17, regArena, mem.HdrHeapNext)
	t.a.addX(12, 12, 17)
	t.a.emit32(0xEB0F019F) // cmp x12, x15
	// A full buffer moves on to its refill batch's next block and checks again under the block's
	// ceiling (jitcore labRefill), X30 kept where the kernels keep it around their calls.
	fits := t.a.bCond(condLS)
	t.a.strX(30, regArena, uint32(mem.HdrLabSave))
	t.a.ldrX(15, regArena, mem.HdrLabCall)
	t.a.emit32(0xD63F01E0) // blr x15
	t.a.ldrX(30, regArena, uint32(mem.HdrLabSave))
	t.a.ldrX(15, regArena, mem.HdrPrefixLimit)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.patchBUncond(t.a.bUncond(), rebump)
	t.a.patchBCond(fits, len(t.a.buf))
	for i, total := range totals {
		r := uint32(regs[i])
		pop := t.pyCbnz(regs[i])
		t.a.emit32(0xAA1103E0 | r)                      // mov x, x17
		t.a.emit32(0x91000000 | total<<10 | 17<<5 | 17) // add x17, x17, #total
		done := t.a.bUncond()
		t.a.patchCbz(pop, len(t.a.buf))
		if h, ok := pyFreeHead(total); ok {
			t.a.addX(12, regArena, regs[i])
			t.a.ldrW(12, 12, mem.FreeLinkOff)
			t.a.emit32(0xB9000000 | h/4<<10 | 16<<5 | 12) // str w12, [x16, #head]
			t.a.ldrX(12, 16, mem.BirthLogFreePopped)
			t.a.emit32(0x91000000 | total<<10 | 12<<5 | 12) // add x12, x12, #total
			t.a.strX(12, 16, mem.BirthLogFreePopped)
		}
		t.a.patchBUncond(done, len(t.a.buf))
	}
	t.a.strX(17, regArena, mem.HdrHeapNext)
}

// pyCbnz emits a CBNZ of W r to be patched (patchCbz) and returns its offset.
func (t *tmpl) pyCbnz(r byte) int {
	at := len(t.a.buf)
	t.a.emit32(0x35000000 | uint32(r))
	return at
}

// pyFreeHead is the offset from the births log's body of the head of the free list of blocks of
// total bytes, when the arena keeps that list.
func pyFreeHead(total uint32) (uint32, bool) {
	g := total >> 3
	if g < mem.FreeArenaMin || g > mem.FreeArenaMax {
		return 0, false
	}
	return mem.BirthLogFreeHeads + 4*(g-mem.FreeArenaMin), true
}

// pyElemsCheck is pyAllocCells of an elements cell of n slots, into X13.
func (t *tmpl) pyElemsCheck(n int, s *pySlow) {
	t.pyAllocCells([]uint32{pyElemsTotal(n)}, []byte{13}, s)
}

// pyElemsTotal is the bytes an elements cell of n slots takes, its prefix word included.
func pyElemsTotal(n int) uint32 {
	return mem.CellPrefixSize + mem.CellHeaderSize + value.ElemSlotsOff + uint32(n)*mem.SlotSize
}

// pyElemsBirth makes a cell in the block pyElemsCheck took, as mem's birth does with a prefix: the
// prefix word holding one reference (the slot the template writes it to), the header of a holey
// elements cell of n slots, the length and capacity n, and its birth logged. Its slots are the
// caller's to write, at X15 plus pyElemAt. It leaves the cell's ref in X13 and uses X9 and X10.
func (t *tmpl) pyElemsBirth(n int) {
	t.a.addX(15, regArena, 13)
	t.a.movImm64(10, uint64(mem.TagPrefix)|pyRCOne)
	t.a.strX(10, 15, 0)
	t.a.movImm64(10, uint64(value.TagElements)|uint64(value.ElemAux(value.ElemFmtHoley))<<16|uint64(pyElemsTotal(n)-mem.CellPrefixSize)<<32)
	t.a.strX(10, 15, mem.CellPrefixSize)
	t.a.movImm64(10, uint64(n)|uint64(n)<<32)
	t.a.strX(10, 15, mem.CellPrefixSize+mem.CellHeaderSize+value.ElemLengthOff)
	t.a.strX(31, 15, mem.CellPrefixSize+mem.CellHeaderSize+value.ElemFlagsOff)
	t.a.emit32(0x91000000 | mem.CellPrefixSize<<10 | 13<<5 | 13) // add x13, x13, #CellPrefixSize
	t.pyLogBirth()
}

// pyLogBirth logs the birth of the cell X13 names: its ref at the births log's body address (in X9)
// plus 4 times the cells logged (in X11). It uses X10.
func (t *tmpl) pyLogBirth() {
	t.a.emit32(0x2A0903EA)                             // mov w10, w9
	t.a.emit32(0x8B0B094A)                             // add x10, x10, x11, lsl #2
	t.a.emit32(0xB8206800 | 10<<16 | regArena<<5 | 13) // str w13, [x1, x10]
	t.a.movImm64(10, 1<<32)
	t.a.addX(9, 9, 10)
	t.a.strX(9, regArena, mem.HdrBirthLog)
}

// pyElemAt is slot i's offset from X15 in the cell pyElemsBirth made.
func pyElemAt(i int) uint32 { return mem.CellPrefixSize + pyElemKind + uint32(i)*mem.SlotSize }

// pyElemStoreImm stores the value of kind k and payload p in slot i of the cell pyElemsBirth made; it
// uses X10.
func (t *tmpl) pyElemStoreImm(i int, k, p uint64) {
	t.a.movImm64(10, k)
	t.a.strX(10, 15, pyElemAt(i))
	if p == 0 {
		t.a.strX(31, 15, pyElemAt(i)+payloadOff)
		return
	}
	t.a.movImm64(10, p)
	t.a.strX(10, 15, pyElemAt(i)+payloadOff)
}

// pyNewWrite writes the value of kind k whose payload is in X13 over slot a, letting go of the old
// value as the slot write does, freeing it in PyDrop or leaving it to Go at an owed exit when it held
// the last reference, then of the deaths, and goes on at the next instruction.
func (t *tmpl) pyNewWrite(a uint16, k uint64) {
	t.ldrAbs(9, regWindow, t.slot(a))
	t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
	t.a.movImm64(14, k)
	t.pyWriteOver(a)
}

// pyWriteOver is pyNewWrite of the value of kind X14 and payload X13 over slot a, whose old value is
// in X9 and X11.
func (t *tmpl) pyWriteOver(a uint16) {
	t.strX(14, t.slot(a))
	t.strX(13, t.slot(a)+payloadOff)
	var last pySlow
	t.pyAliveDecRef(9, 11, 2, &last)
	t.pyRelease()
	t.edge(EdgeToNext)
	t.pyLand(&last)
	t.pyOwedOld()
	t.pyDropOwed(nil)
	t.owed()
}

// pyOwedOld owes Go the old value of kind X9 and payload X11, in X7 and X8 for pyDropOwed.
func (t *tmpl) pyOwedOld() {
	t.a.emit32(0xAA0903E7) // mov x7, x9
	t.a.emit32(0xAA0B03E8) // mov x8, x11
	t.a.strX(7, regArena, mem.HdrPyOwed)
	t.a.strX(8, regArena, mem.HdrPyOwed+payloadOff)
}

// pyMoves takes from the deaths the sources in [first, first+n) for the template to move: such a
// source's reference passes to what the template makes, its slot emptied, as the interpreter's count
// one more and its death one fewer leave it. moved reports which; the deaths are restored by the
// returned func.
func (t *tmpl) pyMoves(first uint16, n int) (moved func(uint16) bool, restore func()) {
	deaths := t.deaths
	t.pyRest = t.pyRest[:0]
	for _, r := range deaths {
		if r < first || r >= first+uint16(n) {
			t.pyRest = append(t.pyRest, r)
		}
	}
	t.deaths = t.pyRest
	return func(r uint16) bool { return slices.Contains(deaths, r) }, func() { t.deaths = deaths }
}

// pyBuildTuple is OpPyBuildTuple of the c (1 to pyBuildMax) values in slots b on into slot a, as
// buildSeq and the slot write do: a tuple born in the allocation buffer holding each value counted
// one more, a dying source's reference moved into it. A dead value (which incRef revives), a full
// allocation buffer or births log, and a dying a hand off before any write.
func (t *tmpl) pyBuildTuple(a, b, c uint16) bool {
	if c == 0 || c > pyBuildMax || slices.Contains(t.deaths, a) {
		return false
	}
	moved, restore := t.pyMoves(b, int(c))
	defer restore()
	var s pySlow
	t.pyDeathsCheck(&s)
	for i := range c {
		t.ldrAbs(7, regWindow, t.slot(b+i))
		t.ldrAbs(8, regWindow, t.slot(b+i)+payloadOff)
		t.pyIncRefCheck(7, 8, &s)
	}
	t.pyElemsCheck(int(c), &s)
	t.pyElemsBirth(int(c))
	for i := range c {
		t.ldrAbs(7, regWindow, t.slot(b+i))
		t.ldrAbs(8, regWindow, t.slot(b+i)+payloadOff)
		if moved(b + i) {
			t.strX(31, t.slot(b+i))
			t.strX(31, t.slot(b+i)+payloadOff)
		} else {
			t.pyIncRef(7, 8, &s)
		}
		t.a.strX(7, 15, pyElemAt(int(i)))
		t.a.strX(8, 15, pyElemAt(int(i))+payloadOff)
	}
	t.pyNewWrite(a, model.KTuple)
	t.pyHandoff(&s)
	return true
}

// pyListObjTotal is a list's object cell's bytes, its prefix included: an object with no direct
// entries.
const pyListObjTotal = mem.CellPrefixSize + mem.CellHeaderSize + value.ObjEntriesOff

// pyBuildList is OpPyBuildList of the c (0 to pyBuildMax) values in slots b on into slot a, as
// buildSeq and the slot write do: a list, its object counted once for slot a and its birth logged, its
// storage (an elements cell of capacity max(c, 4) as newList's, no object of its own, unlogged and
// uncounted) holding each value counted one more, a dying source's reference moved in, and holes to
// its capacity. A dead value, no room for either cell, a full births log, and a dying a hand off
// before any write.
func (t *tmpl) pyBuildList(a, b, c uint16) bool {
	if c > pyBuildMax || slices.Contains(t.deaths, a) {
		return false
	}
	capacity := max(int(c), 4)
	moved, restore := t.pyMoves(b, int(c))
	defer restore()
	var s pySlow
	t.pyDeathsCheck(&s)
	for i := range c {
		t.ldrAbs(7, regWindow, t.slot(b+i))
		t.ldrAbs(8, regWindow, t.slot(b+i)+payloadOff)
		t.pyIncRefCheck(7, 8, &s)
	}
	t.pyAllocCells([]uint32{pyListObjTotal, pyElemsTotal(capacity)}, []byte{13, 14}, &s)
	t.a.addX(15, regArena, 13)
	t.a.addX(16, regArena, 14)
	t.a.movImm64(10, uint64(mem.TagPrefix)|pyRCOne)
	t.a.strX(10, 15, 0)
	t.a.movImm64(10, uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32)
	t.a.strX(10, 15, mem.CellPrefixSize)
	t.a.strX(31, 15, mem.CellPrefixSize+mem.CellHeaderSize)
	t.a.strX(31, 15, mem.CellPrefixSize+mem.CellHeaderSize+value.ObjNextOff)
	t.a.emit32(0x91000000 | mem.CellPrefixSize<<10 | 14<<5 | 14) // add x14, x14, #CellPrefixSize: the storage's ref
	t.a.strX(14, 15, mem.CellPrefixSize+mem.CellHeaderSize+value.ObjInternalOff)
	t.a.movImm64(10, uint64(mem.TagPrefix))
	t.a.strX(10, 16, 0)
	t.a.movImm64(10, uint64(value.TagElements)|uint64(value.ElemAux(value.ElemFmtHoley))<<16|uint64(pyElemsTotal(capacity)-mem.CellPrefixSize)<<32)
	t.a.strX(10, 16, mem.CellPrefixSize)
	t.a.movImm64(10, uint64(c)|uint64(capacity)<<32)
	t.a.strX(10, 16, mem.CellPrefixSize+mem.CellHeaderSize+value.ElemLengthOff)
	t.a.strX(31, 16, mem.CellPrefixSize+mem.CellHeaderSize+value.ElemFlagsOff)
	if int(c) < capacity {
		t.a.movImm64(10, uint64(value.KindMissing))
	}
	for i := int(c); i < capacity; i++ {
		t.a.strX(10, 16, pyElemAt(i))
		t.a.strX(31, 16, pyElemAt(i)+payloadOff)
	}
	t.a.emit32(0x91000000 | mem.CellPrefixSize<<10 | 13<<5 | 13) // add x13, x13, #CellPrefixSize
	t.pyLogBirth()
	for i := range c {
		t.ldrAbs(7, regWindow, t.slot(b+i))
		t.ldrAbs(8, regWindow, t.slot(b+i)+payloadOff)
		if moved(b + i) {
			t.strX(31, t.slot(b+i))
			t.strX(31, t.slot(b+i)+payloadOff)
		} else {
			t.pyIncRef(7, 8, &s)
		}
		t.a.strX(7, 16, pyElemAt(int(i)))
		t.a.strX(8, 16, pyElemAt(int(i))+payloadOff)
	}
	t.pyNewWrite(a, model.KList)
	t.pyHandoff(&s)
	return true
}

// pyGetIter is OpPyGetIter. Of an iterator or a generator, iter(it) is it: held in the register it
// writes, the register keeps its value and the counts stay; in another, the write is a move's (a dying
// source's reference moves). Of a list, a tuple or a range it is a new forward iterator (model.RecIter
// at position 0, newIter) holding the sequence counted one more, a dying source's reference moved into
// it, written over slot a. Of another source, iter is jitcore's PyIter's (a dict, a view of one, a
// str), its iterator counted as a slot write does. A tee's data object (the interpreter raises for
// it), a source the kernel declines, a dead sequence, a full allocation buffer or births log and a
// dying a hand off before any write.
func (t *tmpl) pyGetIter(a, b uint16) bool {
	if slices.Contains(t.deaths, a) {
		return false
	}
	n := 1
	if a == b {
		n = 0 // a source that is a dies with its slot's write: it is the old value
	}
	moved, restore := t.pyMoves(b, n)
	defer restore()
	var s pySlow
	t.pyDeathsCheck(&s)
	t.ldrAbs(7, regWindow, t.slot(b))
	t.ldrAbs(8, regWindow, t.slot(b)+payloadOff)
	t.a.cmpXImm(7, uint32(model.KList))
	seq := t.a.bCond(condEQ)
	t.a.cmpXImm(7, uint32(model.KRange))
	seq3 := t.a.bCond(condEQ)
	t.a.cmpXImm(7, uint32(model.KTuple))
	seq2 := t.a.bCond(condEQ)
	t.a.cmpXImm(7, uint32(model.KGen))
	same := t.a.bCond(condEQ)
	t.a.cmpXImm(7, uint32(model.KIter))
	other := t.a.bCond(condNE)
	t.a.addX(9, regArena, 8)
	t.a.emit32(0x39400000 | pyIterVariant<<10 | 9<<5 | 10) // ldrb w10, [x9, #variant]
	t.a.cmpXImm(10, uint32(model.RecTool))
	same2 := t.a.bCond(condNE)
	t.a.ldrX(10, 9, pyIterSeq+payloadOff)
	t.a.cmpXImm(10, model.ToolTeeData)
	s.conds = append(s.conds, t.a.bCond(condEQ))
	t.a.patchBCond(same, len(t.a.buf))
	t.a.patchBCond(same2, len(t.a.buf))
	if a == b {
		t.pyRelease()
		t.edge(EdgeToNext)
	} else {
		t.pyIncRefCheck(7, 8, &s)
		if moved(b) {
			t.strX(31, t.slot(b))
			t.strX(31, t.slot(b)+payloadOff)
		} else {
			t.pyIncRef(7, 8, &s)
		}
		t.a.emit32(0xAA0003E0 | 8<<16 | 13) // mov x13, x8
		t.a.emit32(0xAA0003E0 | 7<<16 | 14) // mov x14, x7
		t.ldrAbs(9, regWindow, t.slot(a))
		t.ldrAbs(11, regWindow, t.slot(a)+payloadOff)
		t.pyWriteOver(a)
	}
	t.a.patchBCond(seq2, len(t.a.buf))
	t.a.patchBCond(seq, len(t.a.buf))
	t.a.patchBCond(seq3, len(t.a.buf))
	t.pyIncRefCheck(7, 8, &s)
	t.pyElemsCheck(3, &s)
	t.pyElemsBirth(3)
	t.ldrAbs(7, regWindow, t.slot(b))
	t.ldrAbs(8, regWindow, t.slot(b)+payloadOff)
	if moved(b) {
		t.strX(31, t.slot(b))
		t.strX(31, t.slot(b)+payloadOff)
	} else {
		t.pyIncRef(7, 8, &s)
	}
	t.pyElemStoreImm(0, model.KInt, uint64(model.RecIter))
	t.a.strX(7, 15, pyElemAt(1))
	t.a.strX(8, 15, pyElemAt(1)+payloadOff)
	t.pyElemStoreImm(2, model.KInt, 0)
	t.pyNewWrite(a, model.KIter)
	restore()
	t.outOfLine(pySlow{conds: []int{other}}, func() {
		var ks pySlow
		t.pyKernelCall(jitcore.GenPyIter, &ks, nil, []uint16{b}, t.handoff)
		t.pyWriteCounted(a, &ks)
	})
	t.pyColdFrom(&s)
	t.handoff()
	return true
}
