//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// LoadAccessor is XMM x = the getter (with set, the setter) of the accessor direct entry own of the
// prototype holds, found as LoadProto finds a data property (tier2 OpLoadAccessor); and the branch
// sites taken when the object has another shape or the entry is not an accessor of the name.
func (h *HotAsm) LoadAccessor(x, g int, key uint16, own int, at uint32, set bool) []int {
	h.MoveI(0, g)
	h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+at]: the shape
	h.a.u32(at)
	h.a.emit(0x3B, 0x8C, 0x06) // cmp ecx, [rsi+rax+shape]
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjShapeOff)
	miss := []int{h.a.jLongCond(0x85)}
	h.a.emit(0x8B, 0x86) // mov eax, [rsi+at+data]: the prototype
	h.a.u32(at + value.ICWayDataOff - value.ICWayShapeOff)
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit(0x81, 0xBC, 0x06) // cmp dword [rsi+rax+size], end of the entry
	h.a.u32(4)
	h.a.u32(e + value.PropEntrySize)
	miss = append(miss, h.a.jLongCond(0x82)) // jb
	h.a.emit(0x8B, 0x8C, 0x06)               // mov ecx, [rsi+rax+name]
	h.a.u32(e + value.PropNameOff)
	h.a.emit(0x3B, 0x8A) // cmp ecx, [rdx+key's payload]
	h.a.u32(slot(key) + payloadOff)
	miss = append(miss, h.a.jLongCond(0x85))
	h.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+flags]
	h.a.u32(e + value.PropFlagsOff)
	h.a.emit(0x81, 0xE1) // and ecx, propHidden
	h.a.u32(propHidden)
	h.a.emit(0x81, 0xF9) // cmp ecx, an accessor alone
	h.a.u32(value.PropAccessor)
	miss = append(miss, h.a.jLongCond(0x85))
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+value's payload]: the accessor cell
	h.a.u32(e + value.PropValueOff + payloadOff)
	fn := uint32(value.AccessorGetterOff)
	if set {
		fn = value.AccessorSetterOff
	}
	h.loadAt(x, uint32(mem.CellHeaderSize)+fn)
	return miss
}

// loadAt is movdqu x, [rsi+rax+off].
func (h *HotAsm) loadAt(x int, off uint32) {
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x6F, 0x84|byte(x&7)<<3, 0x06)
	h.a.u32(off)
}

// IsCallee is general register g = whether XMM x holds a function of flat id want-1.
func (h *HotAsm) IsCallee(g, x int, want uint32) {
	h.ConstI(g, 0)
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindFunction) // cmp rax, KindFunction
	kind := h.a.jLongCond(0x85)
	h.vecRef(x)
	other := h.funcIDIs(want)
	h.ConstI(g, 1)
	h.Patch(kind, h.Len())
	h.Patch(other, h.Len())
}

// boundCell is RAX = the internal cell of the bound function XMM x holds.
func (h *HotAsm) boundCell(x int) {
	h.vecRef(x)
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+internal]
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjInternalOff)
}

// CheckBound is XMM d = the target of the bound function XMM x holds, when its target is a function
// of flat id want-1 and it binds n arguments; and the branch sites taken otherwise, d untouched.
func (h *HotAsm) CheckBound(d, x int, want, n uint32) []int {
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindFunction) // cmp rax, KindFunction
	miss := []int{h.a.jLongCond(0x85)}
	h.boundCell(x)
	h.a.emit(0x85, 0xC0) // test eax, eax
	miss = append(miss, h.a.jLongCond(0x84))
	h.a.emit(0x80, 0x3C, 0x06, value.TagBound) // cmp byte [rsi+rax], TagBound
	miss = append(miss, h.a.jLongCond(0x85))
	h.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+args]
	h.a.u32(uint32(mem.CellHeaderSize) + value.BoundArgsOff)
	h.a.emit(0x81, 0xBC, 0x0E) // cmp dword [rsi+rcx+length], n
	h.a.u32(uint32(mem.CellHeaderSize) + value.ElemLengthOff)
	h.a.u32(n)
	miss = append(miss, h.a.jLongCond(0x85))
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+target]
	h.a.u32(uint32(mem.CellHeaderSize) + value.BoundTargetOff)
	h.a.emit(0x89, 0xC1) // mov ecx, eax
	miss = append(miss, h.funcIDIs(want))
	if d != x {
		h.sse(0x66, 0x6F, d, x) // movdqa d, x: the kind is a function's
	}
	h.a.emit(0x66, 0x4C, 0x0F, 0x6E, 0xF1) // movq xmm14, rcx
	h.sse(0x66, 0x6C, d, HotScratch)       // punpcklqdq d, xmm14
	return miss
}

// BoundThis is XMM d = the bound this of the bound function XMM x holds (CheckBound checked it).
func (h *HotAsm) BoundThis(d, x int) {
	h.boundCell(x)
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+this]: its box
	h.a.u32(uint32(mem.CellHeaderSize) + value.BoundThisOff)
	h.loadAt(d, uint32(mem.CellHeaderSize))
}

// BoundArg is XMM d = bound argument i of the bound function XMM x holds (CheckBound checked it).
func (h *HotAsm) BoundArg(d, x int, i uint32) {
	h.boundCell(x)
	h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+args]
	h.a.u32(uint32(mem.CellHeaderSize) + value.BoundArgsOff)
	h.loadAt(d, uint32(mem.CellHeaderSize)+value.ElemSlotsOff+16*i)
}
