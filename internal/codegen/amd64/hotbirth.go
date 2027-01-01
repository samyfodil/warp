//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// BirthExitFlag is the exit code of an inline birth that needs Go, ORed with its index
// (baseline.Birth). It is a yield exit's code with bit 26 set.
const BirthExitFlag = YieldExitFlag | 1<<26

// Birth bumps a plain object of direct capacity cap from the allocation buffer into XMM d, as the
// birth site cache at arena offset c (value.BirthSize) holds: a constructor's instance, the
// constructor in XMM f, or with f < 0 a literal. It returns the branch sites taken when the cache
// does not hold this birth, or the buffer and its refill batch are full. It clobbers RAX, RCX and
// the first scratch XMM register, and writes d last.
func (h *HotAsm) Birth(d, f, cap int, c uint32) []int {
	slow := h.birthChecks(f, c)
	size := uint32(hotEntries + cap*value.PropEntrySize)
	again := len(h.a.buf)
	h.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+HdrHeapNext]
	h.a.u32(mem.HdrHeapNext)
	h.a.emit(0x48, 0x8D, 0x88) // lea rcx, [rax+size]
	h.a.u32(size)
	h.a.emit(0x48, 0x3B, 0x8E) // cmp rcx, [rsi+HdrHeapLimit]
	h.a.u32(mem.HdrHeapLimit)
	fits := h.a.jLongCond(0x86) // jbe
	h.a.emit(0xFF, 0x96)        // call [rsi+HdrLabCall]: labRefill, which keeps every register
	h.a.u32(mem.HdrLabCall)
	moved := h.a.jLongCond(0x84)
	h.a.patchRel32At(moved, again)
	slow = append(slow, h.Jump())
	h.a.patchRel32At(fits, len(h.a.buf))
	h.a.emit(0x48, 0x89, 0x8E) // mov [rsi+HdrHeapNext], rcx
	h.a.u32(mem.HdrHeapNext)
	h.a.emit(0x48, 0xB9) // mov rcx, header
	h.a.u64(uint64(value.TagObject) | uint64(size)<<32)
	h.a.emit(0x48, 0x89, 0x0C, 0x06) // mov [rsi+rax], rcx
	zero := func(at uint32) {
		h.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+at], 0
		h.a.u32(at)
		h.a.u32(0)
	}
	for at := uint32(mem.CellHeaderSize); at < hotEntries; at += 8 {
		zero(at)
	}
	for i := range cap {
		zero(uint32(hotEntries + i*value.PropEntrySize + value.PropNameOff))
	}
	field := func(from, to uint32) {
		h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+from]
		h.a.u32(from)
		h.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+to], ecx
		h.a.u32(to)
	}
	field(c+value.BirthProtoOff, mem.CellHeaderSize+value.ObjProtoOff)
	if f >= 0 {
		field(c+value.BirthRootOff, mem.CellHeaderSize+value.ObjShapeOff)
	}
	h.objectFromRax(d)
	return slow
}

// CheckBirth is Birth's checks alone, for an object never made: XMM d is the prototype its cache
// holds.
func (h *HotAsm) CheckBirth(d, f int, c uint32) []int {
	slow := h.birthChecks(f, c)
	h.objectFromRax(d)
	return slow
}

// objectFromRax is XMM d = the object whose ref RAX holds.
func (h *HotAsm) objectFromRax(d int) {
	h.movqFromRax(HotScratch)
	h.a.emit(0xB8) // mov eax, KindObject
	h.a.u32(value.KindObject)
	h.movqFromRax(d)
	h.sse(0x66, 0x6C, d, HotScratch) // punpcklqdq d, the ref
}

// CheckBirthShape is the branch site taken when the shape word at arena offset at does not hold the
// shape the one at shape, a birth cache's, does.
func (h *HotAsm) CheckBirthShape(at, shape uint32) int {
	h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+at]
	h.a.u32(at)
	h.a.emit(0x3B, 0x8E) // cmp ecx, [rsi+shape]
	h.a.u32(shape)
	return h.a.jLongCond(0x85)
}

// birthChecks is the branch sites taken when the cache at c does not hold this birth (Birth). It
// leaves the prototype's ref in RAX.
func (h *HotAsm) birthChecks(f int, c uint32) []int {
	var slow []int
	epoch := func() {
		h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+mirror]
		h.a.u32(mem.HdrSweepMirror)
		h.a.emit(0x8B, 0x8C, 0x0E) // mov ecx, [rsi+rcx+epoch]
		h.a.u32(mem.CellHeaderSize + value.MirrorChainEpochOff)
		h.a.emit(0x3B, 0x8E) // cmp ecx, [rsi+c.epoch]
		h.a.u32(c + value.BirthEpochOff)
		slow = append(slow, h.a.jLongCond(0x85))
	}
	cacheCmp := func(at uint32) {
		h.a.emit(0x3B, 0x86) // cmp eax, [rsi+at]
		h.a.u32(at)
		slow = append(slow, h.a.jLongCond(0x85))
	}
	if f >= 0 {
		h.vecPayload(HotScratch, f)
		h.vecKind(HotScratch) // rax = the constructor's ref
		cacheCmp(c + value.BirthFnOff)
		epoch()
		h.a.emit(0x89, 0xC1) // mov ecx, eax
		h.a.emit(0x83, 0xBE) // cmp dword [rsi+c.ext], 0
		h.a.u32(c + value.BirthExtOff)
		h.a.emit(0)
		own := h.a.jLongCond(0x84)
		h.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+next]: the first extension block
		h.a.u32(mem.CellHeaderSize + value.ObjNextOff)
		h.a.patchRel32At(own, len(h.a.buf))
		h.a.emit(0x03, 0x8E) // add ecx, [rsi+c.entry]: the constructor's "prototype" entry
		h.a.u32(c + value.BirthEntryOff)
		h.a.emit(0x8B, 0x86) // mov eax, [rsi+HdrPrototypeKey]
		h.a.u32(mem.HdrPrototypeKey)
		h.a.emit(0x3B, 0x84, 0x0E) // cmp eax, [rsi+rcx+name]
		h.a.u32(value.PropNameOff)
		slow = append(slow, h.a.jLongCond(0x85))
		h.a.emit(0x48, 0x83, 0xBC, 0x0E) // cmp qword [rsi+rcx+value's kind], KindObject
		h.a.u32(value.PropValueOff)
		h.a.emit(value.KindObject)
		slow = append(slow, h.a.jLongCond(0x85))
		h.a.emit(0x8B, 0x84, 0x0E) // mov eax, [rsi+rcx+value's payload]
		h.a.u32(value.PropValueOff + payloadOff)
		cacheCmp(c + value.BirthProtoOff)
	} else {
		epoch()
		h.a.emit(0x8B, 0x86) // mov eax, [rsi+HdrObjectProto]
		h.a.u32(mem.HdrObjectProto)
		cacheCmp(c + value.BirthProtoOff)
	}
	return slow
}

// AppendEntry adds the entry of name constant key, at direct index idx, to the fresh object XMM o
// holds, the object's count and its shape, the word at arena offset shape, with it; its value is
// StoreFieldVec's, StoreFieldNum's or StoreFieldImm's, or AppendVec's. It leaves the object's ref in
// RAX and clobbers RCX and the first scratch XMM register.
func (h *HotAsm) AppendEntry(o int, key uint16, idx int, shape uint32) {
	h.vecPayload(HotScratch, o)
	h.vecKind(HotScratch) // rax = the ref
	e := uint32(hotEntries + idx*value.PropEntrySize)
	h.a.emit(0x8B, 0x8A) // mov ecx, [rdx+key's payload]
	h.a.u32(slot(key) + payloadOff)
	h.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+name], ecx
	h.a.u32(e + value.PropNameOff)
	h.a.emit(0xC7, 0x84, 0x06) // mov dword [rsi+rax+flags], data
	h.a.u32(e + value.PropFlagsOff)
	h.a.u32(value.DefaultDataAttrs)
	h.a.emit(0xC7, 0x84, 0x06) // mov dword [rsi+rax+count], idx+1
	h.a.u32(mem.CellHeaderSize + value.ObjCountOff)
	h.a.u32(uint32(idx + 1))
	h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+shape]
	h.a.u32(shape)
	h.a.emit(0x89, 0x8C, 0x06) // mov [rsi+rax+shape], ecx
	h.a.u32(mem.CellHeaderSize + value.ObjShapeOff)
}

// AppendVec stores XMM x, a tagged value, into direct entry idx of the object whose ref RAX holds
// (AppendEntry), with no barrier: the object is young or remembered.
func (h *HotAsm) AppendVec(idx, x int) {
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x7F, 0x84|byte(x&7)<<3, 0x06) // movdqu [rsi+rax+value], x
	h.a.u32(uint32(hotEntries + idx*value.PropEntrySize + value.PropValueOff))
}

// rsiMem emits an SSE instruction with an [rsi+disp32] operand.
func (h *HotAsm) rsiMem(prefix, op byte, reg int, disp uint32) {
	h.a.emit(prefix)
	if reg >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, op, 0x86|byte(reg&7)<<3)
	h.a.u32(disp)
}

// SpillVec, SpillNum and SpillWord store a register as a tagged value at arena offset at, for the
// collector to trace while Go runs a birth: XMM x's tagged value, XMM x's Number, general register
// g's word of kind kind. SpillWord clobbers RAX.
func (h *HotAsm) SpillVec(at uint32, x int) { h.rsiMem(0xF3, 0x7F, x, at) }

func (h *HotAsm) SpillNum(at uint32, x int) {
	h.a.emit(0x48, 0xC7, 0x86) // mov qword [rsi+at], Number
	h.a.u32(at)
	h.a.u32(value.KindNumber)
	h.rsiMem(0xF2, 0x11, x, at+payloadOff)
}

func (h *HotAsm) SpillWord(at uint32, g int, kind uint32) {
	h.a.emit(0x48, 0xC7, 0x86) // mov qword [rsi+at], kind
	h.a.u32(at)
	h.a.u32(kind)
	h.MoveI(0, g)
	h.a.emit(0x48, 0x89, 0x86) // mov [rsi+at+payload], rax
	h.a.u32(at + payloadOff)
}

// UnspillVec, UnspillNum and UnspillWord load what SpillVec, SpillNum and SpillWord stored.
func (h *HotAsm) UnspillVec(x int, at uint32) { h.rsiMem(0xF3, 0x6F, x, at) }

func (h *HotAsm) UnspillNum(x int, at uint32) { h.rsiMem(0xF2, 0x10, x, at+payloadOff) }

func (h *HotAsm) UnspillWord(g int, at uint32) {
	h.rex(false, g, 0)
	h.a.emit(0x8B, 0x86|byte(g&7)<<3) // mov g32, [rsi+at+payload]
	h.a.u32(at + payloadOff)
}

// BirthExit is the exit that has Go make birth id.
func (h *HotAsm) BirthExit(id int) {
	h.a.emit(0xB8) // mov eax, BirthExitFlag|id
	h.a.u32(BirthExitFlag | uint32(id))
	h.a.emit(0xC3) // ret
}

// Born is XMM d = the object Go left at arena offset at, and the branch site taken when it left none
// (a zero payload).
func (h *HotAsm) Born(d int, at uint32) int {
	h.a.emit(0x48, 0x83, 0xBE) // cmp qword [rsi+at+payload], 0
	h.a.u32(at + payloadOff)
	h.a.emit(0)
	none := h.a.jLongCond(0x84)
	h.UnspillVec(d, at)
	return none
}
