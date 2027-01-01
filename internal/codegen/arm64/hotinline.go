//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// DeoptExitFlag is the exit code of a guard failing inside an inlined body, ORed with the index of
// the frames Go is to push (baseline.Deopt). It is a yield exit's code with bit 27 set.
const DeoptExitFlag = YieldExitFlag | 1<<27

// funcIDIs is the branch site taken when the function object whose ref W9 holds does not run the
// code of flat function id want-1.
func (h *HotAsm) funcIDIs(want uint32) int {
	h.arenaAddr(9)
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)+value.ObjFlagsOff)
	h.a.emit32(0x53000000 | value.ObjFuncIDShift<<16 | 31<<10 | 9<<5 | 9) // lsr w9, w9
	h.a.movImm64(16, uint64(want))
	h.a.emit32(0x6B00001F | 16<<16 | 9<<5) // cmp w9, w16
	return h.bcond(1)
}

// CheckCallee is the branch sites taken when window slot r does not hold a function of flat id
// want-1.
func (h *HotAsm) CheckCallee(r uint16, want uint32) []int {
	h.a.ldrX(9, regWindow, hotSlot(r))
	h.a.cmpXImm(9, value.KindFunction)
	kind := h.bcond(1) // b.ne
	h.a.ldrX(9, regWindow, hotSlot(r)+payloadOff)
	return []int{kind, h.funcIDIs(want)}
}

// vecRef is X9 = Q x's payload.
func (h *HotAsm) vecRef(x int) {
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | 9) // umov x9, vx.d[1]
}

// CheckCalleeVec is CheckCallee of the tagged value Q x holds.
func (h *HotAsm) CheckCalleeVec(x int, want uint32) []int {
	h.vecKind(x)
	h.a.cmpXImm(9, value.KindFunction)
	kind := h.bcond(1) // b.ne
	h.vecRef(x)
	return []int{kind, h.funcIDIs(want)}
}

// UpvalBoxVec is UpvalBox of the closure Q x holds.
func (h *HotAsm) UpvalBoxVec(g, x int, b uint16) {
	h.vecRef(x)
	h.upvalOf(g, b)
}

// Frame points the window at the frame whose window starts off bytes past the stack top, one a
// deoptimization is about to push; Current points it back at the running activation's.
func (h *HotAsm) Frame(off uint32) {
	h.a.ldrX(regWindow, regArena, mem.HdrStackSP)
	h.a.addX(regWindow, regArena, regWindow)
	h.a.movImm64(16, uint64(off))
	h.a.addX(regWindow, regWindow, 16)
}

// Current points the window at the running activation's frame (HdrCurrent).
func (h *HotAsm) Current() {
	h.a.ldrW(regWindow, regArena, mem.HdrCurrent)
	h.a.addX(regWindow, regArena, regWindow)
	h.a.emit32(0x91000000 | mem.FrameHeaderSize<<10 | regWindow<<5 | regWindow) // add x0, x0, #header
}

// FrameFits is the branch site taken when n bytes of frames past the stack top pass the stack limit.
func (h *HotAsm) FrameFits(n uint32) int {
	h.a.ldrX(9, regArena, mem.HdrStackSP)
	h.a.movImm64(16, uint64(n))
	h.a.addX(9, 9, 16)
	h.a.ldrX(16, regArena, mem.HdrStackLimit)
	h.a.emit32(0xEB00001F | 16<<16 | 9<<5) // cmp x9, x16
	return h.bcond(8)                      // b.hi
}

// Header writes the header of the frame the window points at (Frame), of slots slots, as
// mem.PushFrame writes it.
func (h *HotAsm) Header(slots uint32) {
	const stur = 0xB8000000                                               // stur wt, [xn, #imm9]
	h.a.emit32(0xCB000000 | regArena<<16 | regWindow<<5 | 9)              // sub x9, x0, x1
	h.a.emit32(0x51000000 | mem.FrameHeaderSize<<10 | 9<<5 | 9)           // sub w9, w9, #header
	h.a.emit32(stur | (0x200-mem.FrameHeaderSize)<<12 | regWindow<<5 | 9) // stur w9, [x0, #-8]
	h.a.movImm64(16, uint64(slots))
	h.a.emit32(stur | (0x200-mem.FrameHeaderSize+4)<<12 | regWindow<<5 | 16) // stur w16, [x0, #-4]
}

// Record writes the call record in window slot r: its caller the running activation (HdrCurrent),
// which resumes at code offset resume with the value in slot dst.
func (h *HotAsm) Record(r uint16, resume uint32, dst uint16) {
	h.a.ldrX(9, regArena, mem.HdrCurrent)
	h.a.strX(9, regWindow, hotSlot(r))
	h.resumeWord(r, resume, dst)
}

// RecordOf is Record with the caller the frame whose window starts off bytes past the stack top,
// of flat function fn.
func (h *HotAsm) RecordOf(r uint16, off, fn, resume uint32, dst uint16) {
	h.a.ldrW(9, regArena, mem.HdrStackSP)
	h.a.movImm64(16, uint64(off-mem.FrameHeaderSize))
	h.a.emit32(0x0B000000 | 16<<16 | 9<<5 | 9)          // add w9, w9, w16
	h.a.emit32(0xF2800000 | 2<<21 | (fn&0xFFFF)<<5 | 9) // movk x9, fn, lsl #32
	h.a.emit32(0xF2800000 | 3<<21 | (fn>>16)<<5 | 9)    // movk x9, fn>>16, lsl #48
	h.a.strX(9, regWindow, hotSlot(r))
	h.resumeWord(r, resume, dst)
}

func (h *HotAsm) resumeWord(r uint16, resume uint32, dst uint16) {
	h.a.movImm64(9, uint64(resume)|uint64(dst)<<32)
	h.a.strX(9, regWindow, hotSlot(r)+payloadOff)
}

// StoreGlobalThis stores the global object into window slot r.
func (h *HotAsm) StoreGlobalThis(r uint16) {
	h.a.ldrX(9, regArena, mem.HdrGlobalThisPayload)
	h.a.strX(9, regWindow, hotSlot(r)+payloadOff)
	h.a.movImm64(9, value.KindObject)
	h.a.strX(9, regWindow, hotSlot(r))
}

// Enter pushes the frames written past the stack top, total bytes of them, and makes the one whose
// window is off bytes past it the running activation, of the function running now, with the window
// at it.
func (h *HotAsm) Enter(off, total uint32) {
	h.a.ldrW(9, regArena, mem.HdrStackSP)
	h.a.movImm64(16, uint64(off-mem.FrameHeaderSize))
	h.a.emit32(0x0B000000 | 16<<16 | 9<<5 | 9) // add w9, w9, w16
	h.storeCurrent()                           // the function stays
	h.a.ldrX(9, regArena, mem.HdrStackSP)
	h.a.movImm64(16, uint64(total))
	h.a.addX(9, 9, 16)
	h.a.strX(9, regArena, mem.HdrStackSP)
	h.Current()
}

// Leave pops the total bytes of frames Enter pushed and makes the caller recorded in slot r of the
// first, whose window is off bytes past the stack top once popped, the running activation again.
func (h *HotAsm) Leave(total, off uint32, r uint16) {
	h.a.ldrX(9, regArena, mem.HdrStackSP)
	h.a.movImm64(16, uint64(total))
	h.a.emit32(0xCB000000 | 16<<16 | 9<<5 | 9) // sub x9, x9, x16
	h.a.strX(9, regArena, mem.HdrStackSP)
	h.Frame(off)
	h.a.ldrW(9, regWindow, hotSlot(r))
	h.storeCurrent()
	h.Current()
}

// storeCurrent stores W9 as the running activation's frame, HdrCurrent's low word.
func (h *HotAsm) storeCurrent() {
	h.a.emit32(0xB9000000 | mem.HdrCurrent/4<<10 | regArena<<5 | 9) // str w9, [x1, #current]
}

// ConstVec loads the tagged value of kind and payload into Q x.
func (h *HotAsm) ConstVec(x int, kind, payload uint64) {
	h.a.movImm64(9, kind)
	h.a.emit32(0x9E670000 | 9<<5 | uint32(x)) // fmov dx, x9
	h.a.movImm64(9, payload)
	h.a.emit32(0x4E181C00 | 9<<5 | uint32(x)) // mov vx.d[1], x9
}

// LoadConstVec loads constant pool entry k, a tagged value, into Q x.
func (h *HotAsm) LoadConstVec(x int, k uint16) {
	h.a.emit32(0x3DC00000 | hotSlot(k)/16<<10 | regConsts<<5 | uint32(x)) // ldr qx, [x2, k]
}

// DeoptExit is the exit that has Go push deoptimization id's frames.
func (h *HotAsm) DeoptExit(id int) {
	h.a.movImm64Full(0, DeoptExitFlag|uint64(id))
	h.a.ret()
}
