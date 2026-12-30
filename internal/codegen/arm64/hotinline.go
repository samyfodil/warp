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

// DeoptExit is the exit that has Go push deoptimization id's frames.
func (h *HotAsm) DeoptExit(id int) {
	h.a.movImm64Full(0, DeoptExitFlag|uint64(id))
	h.a.ret()
}
