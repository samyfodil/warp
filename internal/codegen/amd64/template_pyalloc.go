//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyBuildMax is the most items a tuple template builds: their slots stay within a byte's
// displacement of the cell.
const pyBuildMax = 6

// pyAllocCells (the shared kernel jitcore.HandPyAlloc when t enters kernels directly, which also
// zeroes r11 for one block) joins slow unless the births log has room for one more cell (mem.BirthLogRoom) and allocation is on
// (mem.HdrPrefixLimit is not 0), then takes a block of each of totals' bytes into the register of
// regs alongside (r10 or r11): off its class's free list in the arena when that is not empty
// (mem.FreeArenaMin to mem.FreeArenaMax), as Go's allocator takes an exact fit first, else from the
// allocation buffer, whose room under the ceiling it checks for those blocks before any write. It
// leaves the births log's word in rax and the cells logged in rcx, and uses r9, r12 and r13.
func (t *tmpl) pyAllocCells(totals []uint32, regs []byte, slow *[]int) {
	if !t.indirect {
		t.a.emit(0x41, 0xBA) // mov r10d, totals[0]
		t.a.u32(totals[0])
		if len(totals) > 1 {
			t.a.emit(0x41, 0xBB) // mov r11d, totals[1]
			t.a.u32(totals[1])
		} else {
			t.a.emit(0x45, 0x31, 0xDB) // xor r11d, r11d
		}
		t.pyCallStub(jitcore.HandPyAlloc)
		*slow = append(*slow, t.a.jLongCond(0x85))
		return
	}
	t.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+HdrBirthLog]
	t.a.u32(mem.HdrBirthLog)
	t.a.emit(0x48, 0x89, 0xC1)               // mov rcx, rax
	t.a.emit(0x48, 0xC1, 0xE9, 0x20)         // shr rcx, 32
	t.a.emit(0x41, 0x89, 0xC1)               // mov r9d, eax: the births log's body
	t.pyIdxU32(0x3B, 1, 9, mem.BirthLogRoom) // cmp ecx, [rsi+r9+BirthLogRoom]
	*slow = append(*slow, t.a.jLongCond(0x83))
	t.a.emit(0x48, 0x83, 0xBE) // cmp qword [rsi+HdrPrefixLimit], 0
	t.a.u32(mem.HdrPrefixLimit)
	t.a.emit(0)
	*slow = append(*slow, t.a.jLongCond(0x84))
	for i, total := range totals {
		r := regs[i]
		if h, ok := pyFreeHead(total); ok {
			t.pyIdxU32(0x8B, r, 9, h) // mov r32, [rsi+r9+head]
		} else {
			t.a.emit(0x45, 0x31, 0xC0|r&7<<3|r&7) // xor r32, r32: from the buffer
		}
	}
	// The buffer's room for the blocks no free list has.
	rebump := t.a.label()
	t.a.emit(0x45, 0x31, 0xE4) // xor r12d, r12d
	for i, total := range totals {
		r := regs[i]
		t.a.emit(0x4D, 0x85, 0xC0|r&7<<3|r&7) // test r, r
		popped := t.a.jLongCond(0x85)
		t.a.emit(0x49, 0x81, 0xC4) // add r12, total
		t.a.u32(total)
		t.a.patchRel32At(popped, t.a.label())
	}
	t.a.emit(0x4C, 0x8B, 0xAE) // mov r13, [rsi+HdrHeapNext]
	t.a.u32(mem.HdrHeapNext)
	t.a.emit(0x4D, 0x01, 0xEC) // add r12, r13
	t.a.emit(0x4C, 0x3B, 0xA6) // cmp r12, [rsi+HdrPrefixLimit]
	t.a.u32(mem.HdrPrefixLimit)
	// A full buffer moves on to its refill batch's next block and checks again (jitcore labRefill).
	fits := t.a.jLongCond(0x86)
	t.a.emit(0xFF, 0x96) // call [rsi+labRefill's address]
	t.a.u32(mem.HdrLabCall)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.patchRel32At(t.pyJmp(), rebump)
	t.a.patchRel32At(fits, t.a.label())
	for i, total := range totals {
		r := regs[i]
		t.a.emit(0x4D, 0x85, 0xC0|r&7<<3|r&7) // test r, r
		pop := t.a.jLongCond(0x85)
		t.a.emit(0x4D, 0x89, 0xE8|r&7) // mov r, r13
		t.a.emit(0x49, 0x81, 0xC5)     // add r13, total
		t.a.u32(total)
		done := t.pyJmp()
		t.a.patchRel32At(pop, t.a.label())
		if h, ok := pyFreeHead(total); ok {
			t.pyIdxU32(0x8B, 12, r, mem.FreeLinkOff) // mov r12d, [rsi+r+link]
			t.pyIdxU32(0x89, 12, 9, h)               // mov [rsi+r9+head], r12d
			t.a.emit(0x4A, 0x81, 0x84, 0x0E)         // add qword [rsi+r9+popped], total
			t.a.u32(mem.BirthLogFreePopped)
			t.a.u32(total)
		}
		t.a.patchRel32At(done, t.a.label())
	}
	t.a.emit(0x4C, 0x89, 0xAE) // mov [rsi+HdrHeapNext], r13
	t.a.u32(mem.HdrHeapNext)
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

// pyIdxU32 is op (0x8B a load, 0x89 a store) of the u32 at [rsi+idx+d] and register r.
func (t *tmpl) pyIdxU32(op, r, idx byte, d uint32) {
	t.a.emit(0x40|r>>3<<2|idx>>3<<1, op, 0x84|r&7<<3, idx&7<<3|6)
	t.a.u32(d)
}

// pyElemsCheck is pyAllocCells of an elements cell of n slots, into r10.
func (t *tmpl) pyElemsCheck(n int, slow *[]int) {
	t.pyAllocCells([]uint32{pyElemsTotal(n)}, []byte{10}, slow)
}

// pyElemsTotal is the bytes an elements cell of n slots takes, its prefix word included.
func pyElemsTotal(n int) uint32 {
	return mem.CellPrefixSize + mem.CellHeaderSize + value.ElemSlotsOff + uint32(n)*mem.SlotSize
}

// pyElemsBirth makes a cell in the block pyElemsCheck took, as mem's birth does with a prefix: the
// prefix word holding one reference (the slot the template writes it to), the header of a holey
// elements cell of n slots, the length and capacity n, and its birth logged. Its slots are the
// caller's to write. It leaves the cell's ref in r10 and uses rax, rcx and r9.
func (t *tmpl) pyElemsBirth(n int) {
	t.a.emit(0x49, 0xB9) // mov r9, the prefix word
	t.a.u64(uint64(mem.TagPrefix) | pyRCOne)
	t.a.emit(0x4E, 0x89, 0x0C, 0x16)               // mov [rsi+r10], r9
	t.a.emit(0x49, 0x83, 0xC2, mem.CellPrefixSize) // add r10, CellPrefixSize
	t.a.emit(0x49, 0xB9)                           // mov r9, the header word
	t.a.u64(uint64(value.TagElements) | uint64(value.ElemAux(value.ElemFmtHoley))<<16 | uint64(pyElemsTotal(n)-mem.CellPrefixSize)<<32)
	t.a.emit(0x4E, 0x89, 0x0C, 0x16) // mov [rsi+r10], r9
	t.a.emit(0x49, 0xB9)             // mov r9, length | capacity<<32
	t.a.u64(uint64(n) | uint64(n)<<32)
	t.a.emit(0x4E, 0x89, 0x4C, 0x16, mem.CellHeaderSize+value.ElemLengthOff) // mov [rsi+r10+length], r9
	t.a.emit(0x4A, 0xC7, 0x44, 0x16, mem.CellHeaderSize+value.ElemFlagsOff)  // mov qword [rsi+r10+flags], 0
	t.a.u32(0)
	t.pyLogBirth()
}

// pyLogBirth logs the birth of the cell r10 names: its ref at the births log's body address (in rax)
// plus 4 times the cells logged (in rcx). It uses r9.
func (t *tmpl) pyLogBirth() {
	t.a.emit(0x41, 0x89, 0xC1)       // mov r9d, eax
	t.a.emit(0x4D, 0x8D, 0x0C, 0x89) // lea r9, [r9+rcx*4]
	t.a.emit(0x46, 0x89, 0x14, 0x0E) // mov [rsi+r9], r10d
	t.a.emit(0x48, 0xB9)             // mov rcx, 1<<32
	t.a.u64(1 << 32)
	t.a.emit(0x48, 0x01, 0xC8) // add rax, rcx
	t.a.emit(0x48, 0x89, 0x86) // mov [rsi+HdrBirthLog], rax
	t.a.u32(mem.HdrBirthLog)
}

// pyElemStoreImm stores the value of kind k and payload p in slot i of the cell r10 names; it uses r9.
func (t *tmpl) pyElemStoreImm(i int, k, p uint64) {
	t.a.emit(0x49, 0xB9) // mov r9, k
	t.a.u64(k)
	t.pyMem(0x89, 9, 10, int8(pyElemKind+i*mem.SlotSize))
	t.a.emit(0x49, 0xB9) // mov r9, p
	t.a.u64(p)
	t.pyMem(0x89, 9, 10, int8(pyElemKind+i*mem.SlotSize+payloadOff))
}

// pyNewWrite writes the value of kind k whose payload is in r10 over slot a, letting go of the old
// value as the slot write does, freeing it in PyDrop or leaving it to Go at an owed exit when it held
// the last reference, then of the deaths, and goes on at the next instruction.
func (t *tmpl) pyNewWrite(a uint16, k uint64) {
	t.pyLoadReg(11, slot(a))
	t.pyLoadReg(8, slot(a)+payloadOff)
	t.a.emit(0x49, 0xBC) // mov r12, k
	t.a.u64(k)
	t.pyWriteOver(a)
}

// pyWriteOver is pyNewWrite of the value of kind r12 and payload r10 over slot a, whose old value is
// in r11 and r8.
func (t *tmpl) pyWriteOver(a uint16) {
	t.pyStoreReg(12, slot(a))
	t.pyStoreReg(10, slot(a)+payloadOff)
	var last []int
	t.pyAliveDecRef(11, 8, 9, 2, &last)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(last)
	t.a.emit(0x4C, 0x89, 0xDB) // mov rbx, r11
	t.pyStoreArena(3, mem.HdrPyOwed)
	t.pyStoreArena(8, mem.HdrPyOwed+payloadOff)
	t.pyDropOwed(nil)
	t.owed()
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
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pySeqAlive(b, c, &slow)
	t.pyElemsCheck(int(c), &slow)
	t.pyElemsBirth(int(c))
	t.pySeqFill(b, c, 10, moved, &slow)
	t.pyNewWrite(a, model.KTuple)
	t.patchAll(slow)
	t.handoff()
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
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pySeqAlive(b, c, &slow)
	t.pyAllocCells([]uint32{pyListObjTotal, pyElemsTotal(capacity)}, []byte{10, 11}, &slow)
	t.a.emit(0x49, 0xB9) // mov r9, the object's prefix word
	t.a.u64(uint64(mem.TagPrefix) | pyRCOne)
	t.a.emit(0x4E, 0x89, 0x0C, 0x16)               // mov [rsi+r10], r9
	t.a.emit(0x49, 0x83, 0xC2, mem.CellPrefixSize) // add r10, CellPrefixSize
	t.a.emit(0x49, 0xB9)                           // mov r9, the object's header word
	t.a.u64(uint64(value.TagObject) | uint64(pyListObjTotal-mem.CellPrefixSize)<<32)
	t.a.emit(0x4E, 0x89, 0x0C, 0x16)                       // mov [rsi+r10], r9
	t.a.emit(0x4A, 0xC7, 0x44, 0x16, mem.CellHeaderSize+0) // mov qword [rsi+r10+count], 0
	t.a.u32(0)
	t.a.emit(0x4A, 0xC7, 0x44, 0x16, mem.CellHeaderSize+value.ObjNextOff) // mov qword [rsi+r10+next], 0
	t.a.u32(0)
	t.a.emit(0x49, 0xB9) // mov r9, the storage's prefix word
	t.a.u64(uint64(mem.TagPrefix))
	t.a.emit(0x4E, 0x89, 0x0C, 0x1E)                                          // mov [rsi+r11], r9
	t.a.emit(0x49, 0x83, 0xC3, mem.CellPrefixSize)                            // add r11, CellPrefixSize: the storage's ref
	t.a.emit(0x4E, 0x89, 0x5C, 0x16, mem.CellHeaderSize+value.ObjInternalOff) // mov [rsi+r10+internal], r11
	t.a.emit(0x49, 0xB9)                                                      // mov r9, the storage's header word
	t.a.u64(uint64(value.TagElements) | uint64(value.ElemAux(value.ElemFmtHoley))<<16 | uint64(pyElemsTotal(capacity)-mem.CellPrefixSize)<<32)
	t.a.emit(0x4E, 0x89, 0x0C, 0x1E) // mov [rsi+r11], r9
	t.a.emit(0x49, 0xB9)             // mov r9, length | capacity<<32
	t.a.u64(uint64(c) | uint64(capacity)<<32)
	t.a.emit(0x4E, 0x89, 0x4C, 0x1E, mem.CellHeaderSize+value.ElemLengthOff) // mov [rsi+r11+length], r9
	t.a.emit(0x4A, 0xC7, 0x44, 0x1E, mem.CellHeaderSize+value.ElemFlagsOff)  // mov qword [rsi+r11+flags], 0
	t.a.u32(0)
	for i := int(c); i < capacity; i++ {
		t.a.emit(0x4A, 0xC7, 0x44, 0x1E, byte(pyElemKind+i*mem.SlotSize)) // mov qword [rsi+r11+kind], KindMissing
		t.a.u32(uint32(value.KindMissing))
		t.a.emit(0x4A, 0xC7, 0x44, 0x1E, byte(pyElemKind+i*mem.SlotSize+payloadOff)) // mov qword [rsi+r11+payload], 0
		t.a.u32(0)
	}
	t.pyLogBirth()
	t.pySeqFill(b, c, 11, moved, &slow)
	t.pyNewWrite(a, model.KList)
	t.patchAll(slow)
	t.handoff()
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
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyLoadReg(0, slot(b))
	t.pyLoadReg(8, slot(b)+payloadOff)
	t.a.emit(0x48, 0x3D) // cmp rax, KList
	t.a.u32(uint32(model.KList))
	seq := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KTuple
	t.a.u32(uint32(model.KTuple))
	seq2 := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KRange
	t.a.u32(uint32(model.KRange))
	seq3 := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KGen
	t.a.u32(uint32(model.KGen))
	same := t.a.jLongCond(0x84)
	t.a.emit(0x48, 0x3D) // cmp rax, KIter
	t.a.u32(uint32(model.KIter))
	other := t.a.jLongCond(0x85)
	t.a.emit(0x42, 0x0F, 0xB6, 0x4C, 0x06, pyIterVariant) // movzx ecx, byte [rsi+r8+variant]
	t.a.emit(0x48, 0x81, 0xF9)                            // cmp rcx, RecTool
	t.a.u32(uint32(model.RecTool))
	same2 := t.a.jLongCond(0x85)
	t.a.emit(0x4A, 0x83, 0x7C, 0x06, pyIterSeq+payloadOff, model.ToolTeeData) // cmp qword [rsi+r8+kind], ToolTeeData
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.patchRel32At(same, t.a.label())
	t.a.patchRel32At(same2, t.a.label())
	if a == b {
		t.pyRelease()
		t.a.emit(0xE9) // jmp rel32: the next instruction
		t.edge(EdgeToNext)
	} else {
		t.a.emit(0x49, 0x89, 0xC4) // mov r12, rax
		t.a.emit(0x4D, 0x89, 0xC5) // mov r13, r8
		t.pyIncRefCheck(12, 13, 9, &slow)
		if moved(b) {
			t.storeImm(slot(b), 0)
			t.storeImm(slot(b)+payloadOff, 0)
		} else {
			t.pyIncRef(12, 13, 9, &slow)
		}
		t.a.emit(0x4D, 0x89, 0xEA) // mov r10, r13
		t.pyLoadReg(11, slot(a))
		t.pyLoadReg(8, slot(a)+payloadOff)
		t.pyWriteOver(a)
	}
	t.a.patchRel32At(seq, t.a.label())
	t.a.patchRel32At(seq2, t.a.label())
	t.a.patchRel32At(seq3, t.a.label())
	t.a.emit(0x49, 0x89, 0xC4) // mov r12, rax
	t.a.emit(0x4D, 0x89, 0xC5) // mov r13, r8
	t.pyIncRefCheck(12, 13, 9, &slow)
	t.pyElemsCheck(3, &slow)
	t.pyElemsBirth(3)
	t.pyLoadReg(12, slot(b))
	t.pyLoadReg(13, slot(b)+payloadOff)
	if moved(b) {
		t.storeImm(slot(b), 0)
		t.storeImm(slot(b)+payloadOff, 0)
	} else {
		t.pyIncRef(12, 13, 9, &slow)
	}
	t.pyElemStoreImm(0, model.KInt, uint64(model.RecIter))
	t.pyMem(0x89, 12, 10, int8(pyElemKind+mem.SlotSize))
	t.pyMem(0x89, 13, 10, int8(pyElemKind+mem.SlotSize+payloadOff))
	t.pyElemStoreImm(2, model.KInt, 0)
	t.pyNewWrite(a, model.KIter)
	restore()
	t.outOfLine([]int{other}, func() {
		var s []int
		t.pyKernelCall(jitcore.GenPyIter, &s, nil, []uint16{b}, t.handoff)
		t.pyWriteCountedNext(a, &s)
		t.patchAll(s)
		t.handoff()
	})
	t.patchAll(slow)
	t.handoff()
	return true
}

// pySeqAlive is pyIncRefCheck of the c values in slots b on: in the shared kernel
// jitcore.HandPyAliveRange when t enters kernels directly. It uses R9, R12 and R13.
func (t *tmpl) pySeqAlive(b, c uint16, slow *[]int) {
	if c == 0 {
		return
	}
	if !t.indirect {
		t.a.emit(0x41, 0xBC) // mov r12d, slot b
		t.a.u32(slot(b))
		t.a.emit(0x41, 0xBD) // mov r13d, c
		t.a.u32(uint32(c))
		t.pyCallStub(jitcore.HandPyAliveRange)
		*slow = append(*slow, t.a.jLongCond(0x85))
		return
	}
	for i := range c {
		t.pyLoadReg(12, slot(b+i))
		t.pyLoadReg(13, slot(b+i)+payloadOff)
		t.pyIncRefCheck(12, 13, 9, slow)
	}
}

// pySeqFill writes the c live values in slots b on into the first slots of the elements cell
// register dst names, each counted one more or, when moved, its slot emptied: in the shared kernel
// jitcore.HandPyFillElems when t enters kernels directly. It uses RAX, RCX, R8, R9 and R11 to R13.
func (t *tmpl) pySeqFill(b, c uint16, dst byte, moved func(uint16) bool, slow *[]int) {
	if c == 0 {
		return
	}
	if !t.indirect {
		var mask uint32
		for i := range c {
			if moved(b + i) {
				mask |= 1 << i
			}
		}
		if dst != 11 {
			t.a.emit(0x49|dst>>3<<2, 0x89, 0xC3|dst&7<<3) // mov r11, dst
		}
		t.a.emit(0x41, 0xBC) // mov r12d, slot b
		t.a.u32(slot(b))
		t.a.emit(0x41, 0xBD) // mov r13d, c
		t.a.u32(uint32(c))
		t.a.emit(0x41, 0xB9) // mov r9d, the moves
		t.a.u32(mask)
		t.pyCallStub(jitcore.HandPyFillElems)
		return
	}
	for i := range c {
		t.pyLoadReg(12, slot(b+i))
		t.pyLoadReg(13, slot(b+i)+payloadOff)
		if moved(b + i) {
			t.storeImm(slot(b+i), 0)
			t.storeImm(slot(b+i)+payloadOff, 0)
		} else {
			t.pyIncRef(12, 13, 9, slow)
		}
		t.pyMem(0x89, 12, dst, int8(pyElemKind+int(i)*mem.SlotSize))
		t.pyMem(0x89, 13, dst, int8(pyElemKind+int(i)*mem.SlotSize+payloadOff))
	}
}
