//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// LoadAccessor is Q x = the getter (with set, the setter) of the accessor direct entry own of the
// prototype holds, found as LoadProto finds a data property (tier2 OpLoadAccessor); and the branch
// sites taken when the object has another shape or the entry is not an accessor of the name.
func (h *HotAsm) LoadAccessor(x, g int, key uint16, own int, at uint32, set bool) []int {
	h.arenaAddr(g)
	h.a.movImm64(17, uint64(at))
	h.a.ldrRegW(16, regArena, 17) // the shape
	h.a.ldrW(17, 9, mem.CellHeaderSize+value.ObjShapeOff)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	miss := []int{h.bcond(1)}
	h.a.movImm64(17, uint64(at+value.ICWayDataOff-value.ICWayShapeOff))
	h.a.ldrRegW(16, regArena, 17) // the prototype
	h.arenaAddr(16)
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.ldrW(16, 9, 4)                                           // the cell's size
	h.a.emit32(0x7100001F | (e+value.PropEntrySize)<<10 | 16<<5) // cmp w16, #end of the entry
	miss = append(miss, h.bcond(3))                              // b.lo
	if d := uint32(key)*slotSize + payloadOff; d/8 <= 0xFFF {
		h.a.ldrX(17, regConsts, d) // the key's ref, the payload's low word
	} else {
		h.a.movImm64(17, uint64(d))
		h.a.ldrRegW(17, regConsts, 17)
	}
	h.a.ldrW(16, 9, e+value.PropNameOff)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	miss = append(miss, h.bcond(1))
	h.a.ldrW(16, 9, e+value.PropFlagsOff)
	h.a.movImm64(17, uint64(propHidden))
	h.a.emit32(0x0A000000 | 17<<16 | 16<<5 | 16)            // and w16, w16, w17
	h.a.emit32(0x7100001F | value.PropAccessor<<10 | 16<<5) // cmp w16, #an accessor alone
	miss = append(miss, h.bcond(1))
	h.a.ldrW(9, 9, e+value.PropValueOff+payloadOff) // the accessor cell
	h.arenaAddr(9)
	fn := uint32(value.AccessorGetterOff)
	if set {
		fn = value.AccessorSetterOff
	}
	h.loadAt(x, uint32(mem.CellHeaderSize)+fn)
	return miss
}

// loadAt is Q x = [X9 + off].
func (h *HotAsm) loadAt(x int, off uint32) {
	if off <= 0xFF {
		h.a.emit32(0x3CC00000 | off<<12 | 9<<5 | uint32(x)) // ldur qx, [x9, off]
		return
	}
	h.a.emit32(0x91000000 | off<<10 | 9<<5 | 16) // add x16, x9, #off
	h.a.emit32(0x3CC00000 | 16<<5 | uint32(x))   // ldur qx, [x16]
}

// IsCallee is general register g = whether Q x holds a function of flat id want-1.
func (h *HotAsm) IsCallee(g, x int, want uint32) {
	h.ConstI(g, 0)
	h.vecKind(x)
	h.a.cmpXImm(9, value.KindFunction)
	kind := h.bcond(1) // b.ne
	h.vecRef(x)
	other := h.funcIDIs(want)
	h.ConstI(g, 1)
	h.Patch(kind, h.Len())
	h.Patch(other, h.Len())
}

// boundCell is X9 = the address of the internal cell of the function whose ref W9 holds.
func (h *HotAsm) boundCell() {
	h.arenaAddr(9)
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)+value.ObjInternalOff)
	h.arenaAddr(9)
}

// CheckBound is Q d = the target of the bound function Q x holds, when its target is a function of
// flat id want-1 and it binds n arguments; and the branch sites taken otherwise, d untouched.
func (h *HotAsm) CheckBound(d, x int, want, n uint32) []int {
	h.vecKind(x)
	h.a.cmpXImm(9, value.KindFunction)
	miss := []int{h.bcond(1)} // b.ne
	h.vecRef(x)
	h.arenaAddr(9)
	h.a.ldrW(16, 9, uint32(mem.CellHeaderSize)+value.ObjInternalOff)
	miss = append(miss, len(h.a.buf))
	h.a.emit32(0x34000000 | 16) // cbz w16
	h.arenaAddr(16)
	h.a.emit32(0x39400000 | 9<<5 | 16)                          // ldrb w16, [x9]: the cell's tag
	h.a.emit32(0x7100001F | uint32(value.TagBound)<<10 | 16<<5) // cmp w16, #TagBound
	miss = append(miss, h.bcond(1))
	h.a.ldrW(16, 9, uint32(mem.CellHeaderSize)+value.BoundArgsOff)
	h.a.emit32(0x8B204000 | 16<<16 | uint32(regArena)<<5 | 17) // add x17, x1, w16, uxtw
	h.a.ldrW(16, 17, uint32(mem.CellHeaderSize)+value.ElemLengthOff)
	h.a.movImm64(17, uint64(n))
	h.a.emit32(0x6B11021F) // cmp w16, w17
	miss = append(miss, h.bcond(1))
	h.a.ldrW(16, 9, uint32(mem.CellHeaderSize)+value.BoundTargetOff)
	h.MoveI(17, 16)
	h.MoveI(9, 16)
	miss = append(miss, h.funcIDIs(want))
	if d != x {
		h.a.emit32(0x4EA01C00 | uint32(x)<<16 | uint32(x)<<5 | uint32(d)) // mov vd.16b, vx.16b: the kind is a function's
	}
	h.insert(d, 17)
	return miss
}

// BoundThis is Q d = the bound this of the bound function Q x holds (CheckBound checked it).
func (h *HotAsm) BoundThis(d, x int) {
	h.vecRef(x)
	h.boundCell()
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)+value.BoundThisOff) // its box
	h.arenaAddr(9)
	h.loadAt(d, uint32(mem.CellHeaderSize))
}

// BoundArg is Q d = bound argument i of the bound function Q x holds (CheckBound checked it).
func (h *HotAsm) BoundArg(d, x int, i uint32) {
	h.vecRef(x)
	h.boundCell()
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)+value.BoundArgsOff)
	h.arenaAddr(9)
	h.loadAt(d, uint32(mem.CellHeaderSize)+value.ElemSlotsOff+16*i)
}
