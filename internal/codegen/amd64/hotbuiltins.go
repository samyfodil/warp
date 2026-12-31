//go:build amd64

package amd64

import (
	"math"

	"golang.org/x/sys/cpu"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Tier-2 code's globals, builtin guards, length and element accesses and Math ops (tier2
// OpLoadGlobal to OpImulI32). Each guard's branch sites are taken before the destination is written.

const (
	hotObjInt     = mem.CellHeaderSize + value.ObjInternalOff
	hotObjFlags   = mem.CellHeaderSize + value.ObjFlagsOff
	hotElemLength = mem.CellHeaderSize + value.ElemLengthOff
	hotElemCap    = mem.CellHeaderSize + value.ElemCapOff
	hotElemSlots  = mem.CellHeaderSize + value.ElemSlotsOff
	hotElemSlots8 = mem.CellHeaderSize + value.ElemSlots8Off
	hotElemFmt    = value.ElemFmtTagShift / 8 // the format's byte of the cell's tag word
	hotGCFlags    = 1                         // the GC flags byte of a cell's header
)

// HotScratch2 is the second scratch XMM register.
const HotScratch2 = hotScratch2

// HotRounds reports whether the CPU has ROUNDSD: without it the rounding builtins stay calls.
func HotRounds() bool { return cpu.X86.HasSSE41 }

func (h *HotAsm) ne() int { return h.a.jLongCond(0x85) }
func (h *HotAsm) eq() int { return h.a.jLongCond(0x84) }

// atArena emits op with register field reg and operand [rsi+off].
func (h *HotAsm) atArena(reg byte, off uint32, op ...byte) {
	h.a.emit(op...)
	h.a.emit(0x86 | reg<<3)
	h.a.u32(off)
}

// atRAX emits op with register field reg and operand [rsi+rax+off].
func (h *HotAsm) atRAX(reg byte, off uint32, op ...byte) {
	h.a.emit(op...)
	h.a.emit(0x84|reg<<3, 0x06)
	h.a.u32(off)
}

// atRCX emits op with register field reg and operand [rsi+rcx+off].
func (h *HotAsm) atRCX(reg byte, off uint32, op ...byte) {
	h.a.emit(op...)
	h.a.emit(0x84|reg<<3, 0x0E)
	h.a.u32(off)
}

// vecPrefix emits the prefix of an SSE instruction whose register field is XMM x.
func (h *HotAsm) vecPrefix(prefix byte, x int) {
	h.a.emit(prefix)
	if x >= 8 {
		h.a.emit(0x44)
	}
}

// kind is RAX = o's kind.
func (h *HotAsm) kind(o HotOperand) {
	if o.Vec {
		h.vecKind(o.Reg)
		return
	}
	h.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
	h.a.u32(slot(o.At))
}

// payload is EAX = the ref o holds. It may clobber XMM14.
func (h *HotAsm) payload(o HotOperand) {
	if o.Vec {
		h.vecPayload(HotScratch, o.Reg)
		h.a.emit(0x66, 0x44, 0x0F, 0x7E, 0xF0) // movd eax, xmm14
		return
	}
	h.a.emit(0x8B, 0x87) // mov eax, [rdi+payload]
	h.a.u32(slot(o.At) + payloadOff)
}

// object leaves in RAX the ref of the object o holds; the returned site is taken on another kind.
func (h *HotAsm) object(o HotOperand) int {
	h.kind(o)
	h.a.emit(0x48, 0x83, 0xF8, value.KindObject)
	other := h.ne()
	h.payload(o)
	return other
}

// gcache is RAX = the ref of the module's global box cache cell, constant k.
func (h *HotAsm) gcache(k uint32) {
	h.a.emit(0x8B, 0x82) // mov eax, [rdx+k]
	h.a.u32(k*slotSize + payloadOff)
}

// LoadGlobal is XMM x = the value of the box the global cache's entry (name const k) names, and the
// branch sites taken on a stale entry, an accessor or the dead zone. cache is the cache's const.
func (h *HotAsm) LoadGlobal(x int, cache uint32, k int) []int {
	entry := uint32(mem.CellHeaderSize + value.GCacheEntriesOff + value.GCacheEntrySize*k)
	h.gcache(cache)
	h.atRAX(1, entry+4, 0x8B) // mov ecx, [the entry's generation]
	h.a.emit(0x81, 0xE1)      // and ecx, GCacheDataMask
	h.a.u32(value.GCacheDataMask)
	h.atRAX(1, mem.CellHeaderSize+value.GCacheGenOff, 0x3B) // cmp ecx, [the live generation]
	stale := h.ne()
	h.atRAX(0, entry, 0x8B)                    // mov eax, [the entry's box]
	h.atRAX(7, mem.CellHeaderSize, 0x48, 0x83) // cmp qword [box], KindMissing
	h.a.emit(value.KindMissing)
	tdz := h.eq()
	h.vecPrefix(0xF3, x)
	h.atRAX(byte(x&7), mem.CellHeaderSize, 0x0F, 0x6F) // movdqu x, [box]
	return []int{stale, tdz}
}

// CheckIntrinsic is the branch sites taken unless o holds the object holder and holder's entry at
// arena offset at is a data property named key holding the builtin function fn.
func (h *HotAsm) CheckIntrinsic(o HotOperand, holder, at, key, fn uint32) []int {
	kind := h.object(o)
	h.a.emit(0x3D) // cmp eax, holder
	h.a.u32(holder)
	other := h.ne()
	h.atArena(7, at+value.PropNameOff, 0x81)
	h.a.u32(key)
	name := h.ne()
	h.atArena(0, at+value.PropFlagsOff, 0xF7) // test dword [flags], an accessor, private or deleted
	h.a.u32(value.PropAccessor | value.PropPrivate | value.PropDeleted)
	flags := h.ne()
	h.atArena(7, at+value.PropValueOff, 0x83)
	h.a.emit(value.KindFunction)
	notFn := h.ne()
	h.atArena(7, at+value.PropValueOff+payloadOff, 0x81)
	h.a.u32(fn)
	return []int{kind, other, name, flags, notFn, h.ne()}
}

// internalTag leaves in RAX the internal cell of the object whose ref RAX holds and compares its tag
// with tag; the returned site is taken for a plain object.
func (h *HotAsm) internalTag(tag byte) int {
	h.atRAX(0, hotObjInt, 0x8B) // mov eax, [rsi+rax+internal]
	h.a.emit(0x85, 0xC0)        // test eax, eax
	plain := h.eq()
	h.a.emit(0x80, 0x3C, 0x06, tag) // cmp byte [rsi+rax], tag
	return plain
}

// LoadLength is general register g = the length of the dense or dictionary array or flat ASCII string
// o holds, and the branch sites taken for anything else.
func (h *HotAsm) LoadLength(g int, o HotOperand) []int {
	h.kind(o)
	h.a.emit(0x48, 0x83, 0xF8, value.KindString)
	str := h.eq()
	fails := []int{h.object(o), h.internalTag(value.TagElements)}
	dense := h.eq()
	h.a.emit(0x80, 0x3C, 0x06, value.TagArrayDict)
	fails = append(fails, h.ne())
	h.Patch(dense, h.Len())
	h.atRAX(0, hotElemLength, 0x8B)
	done := h.Jump()
	h.Patch(str, h.Len())
	h.payload(o)
	h.a.emit(0x80, 0x3C, 0x06, value.TagString)
	fails = append(fails, h.ne())
	h.atRAX(1, 2, 0x0F, 0xB7) // movzx ecx, word [the cell's aux]
	h.a.emit(0x83, 0xE1, byte(value.StrAsciiMask))
	h.a.emit(0x83, 0xF9, byte(value.StrAsciiYes))
	fails = append(fails, h.ne())
	h.atRAX(0, mem.CellHeaderSize, 0x8B) // the body's length
	h.Patch(done, h.Len())
	h.a.emit(0x85, 0xC0) // test eax, eax
	fails = append(fails, h.a.jLongCond(0x88))
	h.MoveI(g, 0)
	return fails
}

// element leaves in RAX the elements cell of the dense array o holds, general register idx below its
// length and capacity and ECX its format, and returns the sites taken otherwise. writable also takes
// one for an array whose element writes go to Go.
func (h *HotAsm) element(o HotOperand, idx int, writable bool) []int {
	fails := []int{h.object(o)}
	if writable {
		h.atRAX(0, hotObjFlags, 0xF7)
		h.a.u32(value.ObjModuleNamespace | value.ObjWatched)
		fails = append(fails, h.ne())
	}
	fails = append(fails, h.internalTag(value.TagElements))
	fails = append(fails, h.ne())
	for _, off := range []uint32{hotElemLength, hotElemCap} {
		if idx >= 8 {
			h.a.emit(0x44)
		}
		h.atRAX(byte(idx&7), off, 0x39)            // cmp [rsi+rax+off], idx
		fails = append(fails, h.a.jLongCond(0x86)) // jbe: the index is past it
	}
	h.atRAX(1, hotElemFmt, 0x0F, 0xB6) // movzx ecx, byte [format]
	return fails
}

// slot16 is RCX = RAX + 16*idx, the 16-byte slot's address less its displacement.
func (h *HotAsm) slot16(idx int) {
	h.MoveI(1, idx)
	h.a.emit(0x48, 0xC1, 0xE1, 4) // shl rcx, 4
	h.a.emit(0x48, 0x01, 0xC1)    // add rcx, rax
}

// slotHeld is the sites taken for a hole or an element with attributes in the slot RCX addresses.
func (h *HotAsm) slotHeld() []int {
	var fails []int
	for _, k := range []byte{value.KindMissing, value.KindElemDesc} {
		h.atRCX(7, hotElemSlots, 0x48, 0x83)
		h.a.emit(k)
		fails = append(fails, h.eq())
	}
	return fails
}

// LoadElem is XMM d (not XMM14) = element general register idx of the dense array o holds; the sites
// are taken on anything else, past the length, and on a hole.
func (h *HotAsm) LoadElem(d int, o HotOperand, idx int) []int {
	fails := h.element(o, idx, false)
	h.a.emit(0xF6, 0xC1, byte(value.ElemFmtStrideBits)) // test cl, stride8
	eight := h.ne()
	h.slot16(idx)
	fails = append(fails, h.slotHeld()...)
	h.vecPrefix(0xF3, d)
	h.atRCX(byte(d&7), hotElemSlots, 0x0F, 0x6F)
	done := h.Jump()
	h.Patch(eight, h.Len())
	h.a.emit(0xF6, 0xC1, byte(value.ElemFmtDoubleBit))
	fails = append(fails, h.eq())
	h.MoveI(1, idx)
	h.a.emit(0x48, 0x8D, 0x04, 0xC8)       // lea rax, [rax+rcx*8]
	h.a.emit(0x48, 0x8D, 0x0C, 0x06)       // lea rcx, [rsi+rax]
	h.a.emit(0xF2, 0x44, 0x0F, 0x10, 0xB1) // movsd xmm14, [rcx+payloads]
	h.a.u32(hotElemSlots8)
	h.number(d, HotScratch)
	h.Patch(done, h.Len())
	return fails
}

// StoreElem writes XMM v (not XMM14), a tagged value, to element general register idx of the dense
// array o holds; the sites are taken on anything else, at or past the length, on a hole, and on a
// store that needs Go: a watched array, the collector's barrier, a non-number into doubles.
func (h *HotAsm) StoreElem(o HotOperand, idx, v int) []int {
	fails := h.element(o, idx, true)
	h.a.emit(0xF6, 0xC1, byte(value.ElemFmtStrideBits))
	eight := h.ne()
	h.slot16(idx)
	fails = append(fails, h.slotHeld()...)
	// A Number keeps the format; anything else marks it holey, and a reference goes only into a young
	// cell or one the collector remembers already.
	h.a.emit(0x66, 0x4C, 0x0F, 0x6E, 0xF0) // movq xmm14, rax: the cell
	h.vecKind(v)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax
	number := h.eq()
	h.a.emit(0x48, 0x83, 0xF8, value.KindNull)
	ref := h.a.jLongCond(0x87) // ja
	h.a.emit(0x48, 0x83, 0xF8, value.KindString)
	plain := h.ne()
	h.Patch(ref, h.Len())
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	h.atRAX(0, hotGCFlags, 0xF6)           // test byte [GC flags], old
	h.a.emit(mem.FlagOld)
	young := h.eq()
	h.atRAX(0, hotGCFlags, 0xF6)
	h.a.emit(mem.FlagRemembered)
	fails = append(fails, h.eq())
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	h.atRAX(1, hotElemFmt, 0x80)           // or byte [format], holey
	h.a.emit(byte(value.ElemFmtHoleyBit))
	h.Patch(number, h.Len())
	h.vecPrefix(0xF3, v)
	h.atRCX(byte(v&7), hotElemSlots, 0x0F, 0x7F) // movdqu [slot], v
	done := h.Jump()
	h.Patch(eight, h.Len())
	h.a.emit(0xF6, 0xC1, byte(value.ElemFmtDoubleBit))
	fails = append(fails, h.eq())
	h.MoveI(1, idx)
	h.a.emit(0x48, 0x8D, 0x0C, 0xC8) // lea rcx, [rax+rcx*8]
	h.vecKind(v)
	h.a.emit(0x48, 0x85, 0xC0)
	fails = append(fails, h.ne())
	h.vecPayload(HotScratch, v)
	h.a.emit(0xF2, 0x44, 0x0F, 0x11, 0xB4, 0x0E) // movsd [rsi+rcx+payloads], xmm14
	h.a.u32(hotElemSlots8)
	h.Patch(done, h.Len())
	return fails
}

// Number is XMM d = the tagged Number of XMM x; d is not x.
func (h *HotAsm) Number(d, x int) { h.number(d, x) }

// Bool is XMM d (not XMM14) = the tagged Boolean of general register g.
func (h *HotAsm) Bool(d, g int) {
	h.a.emit(0x66, 0x4C|byte(g>>3), 0x0F, 0x6E, 0xF0|byte(g&7)) // movq xmm14, g
	h.Const(d, value.KindBool)
	h.sse(0x66, 0x6C, d, HotScratch) // punpcklqdq d, xmm14
}

// Tagged is XMM d (not XMM14) = the tagged value of the two words.
func (h *HotAsm) Tagged(d int, kind, payload uint64) {
	h.Const(d, kind)
	h.Const(HotScratch, payload)
	h.sse(0x66, 0x6C, d, HotScratch) // punpcklqdq d, xmm14
}

// Abs is XMM d = |x|.
func (h *HotAsm) Abs(d, x int) {
	h.Const(HotScratch, 1<<63-1)
	h.Move(d, x)
	h.sse(0x66, 0x54, d, HotScratch) // andpd
}

// Sqrt is XMM d = sqrt(x), a NaN canonical.
func (h *HotAsm) Sqrt(d, x int) {
	h.sse(0xF2, 0x51, d, x)
	h.Canon(d)
}

// roundsd is XMM d = x rounded by mode: 1 down, 2 up, 3 to zero.
func (h *HotAsm) roundsd(d, x int, mode byte) {
	h.a.emit(0x66)
	if rex := byte(d>>3)<<2 | byte(x>>3); rex != 0 {
		h.a.emit(0x40 | rex)
	}
	h.a.emit(0x0F, 0x3A, 0x0B, 0xC0|byte(d&7)<<3|byte(x&7), mode|8) // 8: no precision exception
}

// Floor, Ceil and Trunc are XMM d = x rounded down, up and to zero (HotRounds).
func (h *HotAsm) Floor(d, x int) { h.roundsd(d, x, 1) }
func (h *HotAsm) Ceil(d, x int)  { h.roundsd(d, x, 2) }
func (h *HotAsm) Trunc(d, x int) { h.roundsd(d, x, 3) }

// Round is XMM d = Math.round(x): the ceiling r, less one when r-0.5 > x.
func (h *HotAsm) Round(d, x int) {
	h.roundsd(hotScratch2, x, 2)
	h.Const(HotScratch, math.Float64bits(0.5))
	h.sse(0xF2, 0x5C, HotScratch, hotScratch2) // 0.5 - r, the exact negation of r - 0.5
	h.sse(0xF2, 0x58, HotScratch, x)           // x - (r - 0.5): negative when r - 0.5 > x
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0)     // movq rax, xmm14
	h.a.emit(0x48, 0x85, 0xC0)                 // test rax, rax
	keep := h.a.jLongCond(0x89)                // jns
	h.Const(HotScratch, math.Float64bits(1))
	h.sse(0xF2, 0x5C, hotScratch2, HotScratch)
	h.Patch(keep, h.Len())
	h.Move(d, hotScratch2)
	h.Canon(d)
}

// PowHalf is XMM d = x ** 0.5: sqrt(x+0), and +Inf for -Inf.
func (h *HotAsm) PowHalf(d, x int) {
	h.Const(HotScratch, math.Float64bits(math.Inf(-1)))
	h.sse(0x66, 0x2E, x, HotScratch) // ucomisd x, -Inf: unordered sets ZF and PF
	nan := h.a.jLongCond(0x8A)
	other := h.ne()
	h.Const(d, math.Float64bits(math.Inf(1)))
	done := h.Jump()
	h.Patch(nan, h.Len())
	h.Patch(other, h.Len())
	h.Const(HotScratch, 0)
	h.sse(0xF2, 0x58, HotScratch, x) // x + 0: -0 gives +0
	h.sse(0xF2, 0x51, d, HotScratch)
	h.Canon(d)
	h.Patch(done, h.Len())
}

// MinMax is XMM d = Math.min or Math.max of x and y: a NaN of either is NaN, and -0 is below +0.
func (h *HotAsm) MinMax(d, x, y int, isMax bool) {
	sel, both := byte(0x5D), byte(0x56) // minsd; orpd: either's sign
	if isMax {
		sel, both = 0x5F, 0x54 // maxsd; andpd
	}
	h.Move(hotScratch2, x)
	h.sse(0x66, 0x2E, x, y) // ucomisd x, y
	nan := h.a.jLongCond(0x8A)
	differ := h.ne()
	h.sse(0x66, both, hotScratch2, y)
	done := h.Jump()
	h.Patch(differ, h.Len())
	h.sse(0xF2, sel, hotScratch2, y)
	other := h.Jump()
	h.Patch(nan, h.Len())
	h.Const(hotScratch2, 0x7ff8000000000000)
	h.Patch(done, h.Len())
	h.Patch(other, h.Len())
	h.Move(d, hotScratch2)
}

// Imul is general register d = the low 32 bits of x * y.
func (h *HotAsm) Imul(d, x, y int) {
	h.MoveI(0, x)
	if y >= 8 {
		h.a.emit(0x41)
	}
	h.a.emit(0x0F, 0xAF, 0xC0|byte(y&7)) // imul eax, y
	h.MoveI(d, 0)
}

// LoadPool is XMM x = constant pool entry k.
func (h *HotAsm) LoadPool(x int, k uint16) {
	h.vecPrefix(0xF3, x)
	h.a.emit(0x0F, 0x6F, 0x82|byte(x&7)<<3) // movdqu x, [rdx+k]
	h.a.u32(uint32(k) * slotSize)
}
