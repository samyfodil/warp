//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// BirthExitFlag is the exit code of an inline birth that needs Go, ORed with its index
// (baseline.Birth). It is a yield exit's code with bit 26 set.
const BirthExitFlag = YieldExitFlag | 1<<26

// Birth bumps a plain object of direct capacity cap from the allocation buffer into Q d, as the
// birth site cache at arena offset c (value.BirthSize) holds: a constructor's instance, the
// constructor in Q f, or with f < 0 a literal. It returns the branch sites taken when the cache does
// not hold this birth, or the buffer and its refill batch are full. It clobbers X9, X16 and X17, and
// writes d last.
func (h *HotAsm) Birth(d, f, cap int, c uint32) []int {
	slow := h.birthChecks(f, c)
	size := uint32(hotEntries + cap*value.PropEntrySize)
	again := len(h.a.buf)
	h.a.ldrX(9, regArena, mem.HdrHeapNext)
	h.a.emit32(0x91000000 | size<<10 | 9<<5 | 16) // add x16, x9, #size
	h.a.ldrX(17, regArena, mem.HdrHeapLimit)
	h.a.emit32(0xEB11021F) // cmp x16, x17
	fits := h.bcond(9)     // b.ls
	h.a.strX(30, regArena, mem.HdrLabSave)
	h.a.ldrX(16, regArena, mem.HdrLabCall)
	h.a.emit32(0xD63F0200) // blr x16: labRefill, which keeps every register but the flags
	h.a.ldrX(30, regArena, mem.HdrLabSave)
	h.Patch(h.bcond(0), again) // b.eq
	slow = append(slow, h.Jump())
	h.Patch(fits, len(h.a.buf))
	h.a.strX(16, regArena, mem.HdrHeapNext)
	h.a.addX(16, regArena, 9)
	h.a.movImm64(17, uint64(value.TagObject)|uint64(size)<<32)
	h.a.strX(17, 16, 0)
	for at := uint32(mem.CellHeaderSize); at < hotEntries; at += 8 {
		h.a.strX(31, 16, at)
	}
	for i := range cap {
		h.a.strX(31, 16, uint32(hotEntries+i*value.PropEntrySize+value.PropNameOff))
	}
	field := func(from, to uint32) {
		h.a.movImm64(17, uint64(c))
		h.a.addX(17, regArena, 17)
		h.a.ldrW(17, 17, from)
		h.a.emit32(0xB9000000 | to/4<<10 | 16<<5 | 17) // str w17, [x16, #to]
	}
	field(value.BirthProtoOff, mem.CellHeaderSize+value.ObjProtoOff)
	if f >= 0 {
		field(value.BirthRootOff, mem.CellHeaderSize+value.ObjShapeOff)
	}
	h.objectFromX9(d)
	return slow
}

// CheckBirth is Birth's checks alone, for an object never made: Q d is the prototype its cache holds.
func (h *HotAsm) CheckBirth(d, f int, c uint32) []int {
	slow := h.birthChecks(f, c)
	h.objectFromX9(d)
	return slow
}

// objectFromX9 is Q d = the object whose ref X9 holds.
func (h *HotAsm) objectFromX9(d int) {
	h.a.movz(17, value.KindObject, 0)
	h.a.emit32(0x9E670000 | 17<<5 | uint32(d)) // fmov dd, x17
	h.a.emit32(0x4E181C00 | 9<<5 | uint32(d))  // ins vd.d[1], x9: the ref
}

// CheckBirthShape is the branch site taken when the shape word at arena offset at does not hold the
// shape the one at shape, a birth cache's, does.
func (h *HotAsm) CheckBirthShape(at, shape uint32) int {
	h.a.movImm64(17, uint64(at))
	h.a.ldrRegW(16, regArena, 17)
	h.a.movImm64(17, uint64(shape))
	h.a.ldrRegW(17, regArena, 17)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	return h.bcond(1)      // b.ne
}

// birthChecks is the branch sites taken when the cache at c does not hold this birth (Birth). It
// leaves the prototype's ref in X9.
func (h *HotAsm) birthChecks(f int, c uint32) []int {
	var slow []int
	cache := func() { // x17 = the cache's address
		h.a.movImm64(17, uint64(c))
		h.a.addX(17, regArena, 17)
	}
	fail := func() { slow = append(slow, h.bcond(1)) } // b.ne
	cmp := func(x, y uint32) { h.a.emit32(0x6B00001F | y<<16 | x<<5) }
	cache()
	h.a.ldrW(9, regArena, mem.HdrSweepMirror)
	h.arenaAddr(9)
	h.a.ldrW(9, 9, mem.CellHeaderSize+value.MirrorChainEpochOff)
	h.a.ldrW(16, 17, value.BirthEpochOff)
	cmp(9, 16)
	fail()
	if f >= 0 {
		h.vecRef(f)
		h.a.ldrW(16, 17, value.BirthFnOff)
		cmp(9, 16)
		fail()
		h.a.ldrW(16, 17, value.BirthExtOff)
		own := len(h.a.buf)
		h.a.emit32(0x34000000 | 16) // cbz w16
		h.arenaAddr(9)
		h.a.ldrW(9, 9, mem.CellHeaderSize+value.ObjNextOff) // the first extension block
		h.Patch(own, len(h.a.buf))
		h.a.ldrW(16, 17, value.BirthEntryOff)
		h.a.emit32(0x0B000000 | 16<<16 | 9<<5 | 9) // add w9, w9, w16: the "prototype" entry
		h.a.addX(9, regArena, 9)
		h.a.ldrW(16, 9, value.PropNameOff)
		h.a.ldrW(17, regArena, mem.HdrPrototypeKey)
		cmp(16, 17)
		fail()
		h.a.ldrX(16, 9, value.PropValueOff)
		h.a.cmpXImm(16, value.KindObject)
		fail()
		h.a.ldrW(9, 9, value.PropValueOff+payloadOff)
		cache()
	} else {
		h.a.ldrW(9, regArena, mem.HdrObjectProto)
	}
	h.a.ldrW(16, 17, value.BirthProtoOff)
	cmp(9, 16)
	fail()
	return slow
}

// AppendEntry adds the entry of name constant key, at direct index idx, to the fresh object Q o
// holds, the object's count and its shape, the word at arena offset shape, with it; its value is
// StoreFieldVec's, StoreFieldNum's or StoreFieldImm's, or AppendVec's. It leaves the object's cell
// address in X9 and clobbers X16 and X17.
func (h *HotAsm) AppendEntry(o int, key uint16, idx int, shape uint32) {
	h.vecRef(o)
	h.a.addX(9, regArena, 9)
	e := uint32(hotEntries + idx*value.PropEntrySize)
	if d := hotSlot(key) + payloadOff; d/8 <= 0xFFF {
		h.a.ldrX(17, regConsts, d) // the key's ref, the payload's low word
	} else {
		h.a.movImm64(17, uint64(d))
		h.a.ldrRegW(17, regConsts, 17)
	}
	strW := func(t, at uint32) { h.a.emit32(0xB9000000 | at/4<<10 | 9<<5 | t) }
	strW(17, e+value.PropNameOff)
	h.a.movz(16, value.DefaultDataAttrs, 0)
	strW(16, e+value.PropFlagsOff)
	h.a.movz(16, uint16(idx+1), 0)
	strW(16, mem.CellHeaderSize+value.ObjCountOff)
	h.a.movImm64(17, uint64(shape))
	h.a.ldrRegW(16, regArena, 17)
	strW(16, mem.CellHeaderSize+value.ObjShapeOff)
}

// AppendVec stores Q x, a tagged value, into direct entry idx of the object whose cell X9 addresses
// (AppendEntry), with no barrier: the object is young or remembered.
func (h *HotAsm) AppendVec(idx, x int) {
	d := uint32(hotEntries + idx*value.PropEntrySize + value.PropValueOff)
	h.a.emit32(0x91000000 | d<<10 | 9<<5 | 16) // add x16, x9, #value
	h.a.emit32(0x3C800000 | 16<<5 | uint32(x)) // stur qx, [x16]
}

// SpillVec, SpillNum and SpillWord store a register as a tagged value at arena offset at, for the
// collector to trace while Go runs a birth: Q x's tagged value, D x's Number, general register g's
// word of kind kind. They clobber X16 and X17.
func (h *HotAsm) SpillVec(at uint32, x int) {
	h.spillAddr(at)
	h.a.emit32(0x3D800000 | 17<<5 | uint32(x)) // str qx, [x17]
}

func (h *HotAsm) SpillNum(at uint32, x int) {
	h.spillAddr(at)
	h.a.movz(16, value.KindNumber, 0)
	h.a.strX(16, 17, 0)
	h.a.emit32(0xFD000000 | payloadOff/8<<10 | 17<<5 | uint32(x)) // str dx, [x17, payload]
}

func (h *HotAsm) SpillWord(at uint32, g int, kind uint32) {
	h.spillAddr(at)
	h.a.movz(16, uint16(kind), 0)
	h.a.strX(16, 17, 0)
	h.a.strX(byte(g), 17, payloadOff)
}

// spillAddr is X17 = the address of arena offset at.
func (h *HotAsm) spillAddr(at uint32) {
	h.a.movImm64(17, uint64(at))
	h.a.addX(17, regArena, 17)
}

// UnspillVec, UnspillNum and UnspillWord load what SpillVec, SpillNum and SpillWord stored.
func (h *HotAsm) UnspillVec(x int, at uint32) {
	h.spillAddr(at)
	h.a.emit32(0x3DC00000 | 17<<5 | uint32(x)) // ldr qx, [x17]
}

func (h *HotAsm) UnspillNum(x int, at uint32) {
	h.spillAddr(at)
	h.a.emit32(0xFD400000 | payloadOff/8<<10 | 17<<5 | uint32(x)) // ldr dx, [x17, payload]
}

func (h *HotAsm) UnspillWord(g int, at uint32) {
	h.spillAddr(at)
	h.a.ldrW(byte(g), 17, payloadOff)
}

// BirthExit is the exit that has Go make birth id.
func (h *HotAsm) BirthExit(id int) {
	h.a.movImm64Full(0, BirthExitFlag|uint64(id))
	h.a.ret()
}

// Born is Q d = the object Go left at arena offset at, and the branch site taken when it left none (a
// zero payload).
func (h *HotAsm) Born(d int, at uint32) int {
	h.spillAddr(at)
	h.a.ldrX(16, 17, payloadOff)
	none := len(h.a.buf)
	h.a.emit32(0xB4000000 | 16) // cbz x16
	h.a.emit32(0x3DC00000 | 17<<5 | uint32(d))
	return none
}
