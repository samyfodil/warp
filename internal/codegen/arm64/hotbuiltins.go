//go:build arm64

package arm64

import (
	"math"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Tier-2 code's globals, builtin guards, length and element accesses and Math ops (tier2
// OpLoadGlobal to OpImulI32). Each guard's branch sites are taken before the destination is written.
// X9, X16 and X17 are their scratch.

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

// HotScratch2 is the second scratch D register.
const (
	HotScratch2 = 31
	hotScratch2 = HotScratch2
)

// HotRounds reports whether the CPU rounds floats in an instruction: every arm64 does.
func HotRounds() bool { return true }

func (h *HotAsm) ne() int { return h.bcond(1) }
func (h *HotAsm) eq() int { return h.bcond(0) }

func (h *HotAsm) cmpW(x, y byte)           { h.a.emit32(0x6B00001F | uint32(y)<<16 | uint32(x)<<5) }
func (h *HotAsm) cmpWImm(x byte, v uint32) { h.a.emit32(0x7100001F | v<<10 | uint32(x)<<5) }
func (h *HotAsm) tstW(x, y byte)           { h.a.emit32(0x6A00001F | uint32(y)<<16 | uint32(x)<<5) }
func (h *HotAsm) ldrb(t, n byte, off uint32) {
	h.a.emit32(0x39400000 | off<<10 | uint32(n)<<5 | uint32(t))
}

// addr is X d = the arena address of the ref in W ref.
func (h *HotAsm) addr(d, ref byte) {
	h.a.emit32(0x8B204000 | uint32(ref)<<16 | uint32(regArena)<<5 | uint32(d))
}

// abs is X9 = the arena address at.
func (h *HotAsm) abs(at uint32) {
	h.a.movImm64(9, uint64(at))
	h.a.addX(9, regArena, 9)
}

// kind is X9 = o's kind.
func (h *HotAsm) kind(o HotOperand) {
	if o.Vec {
		h.vecKind(o.Reg)
		return
	}
	h.a.ldrX(9, regWindow, hotSlot(o.At))
}

// payload is W16 = the ref o holds.
func (h *HotAsm) payload(o HotOperand) {
	if o.Vec {
		h.a.emit32(0x4E183C00 | uint32(o.Reg)<<5 | 16) // umov x16, vx.d[1]
		return
	}
	h.a.ldrX(16, regWindow, hotSlot(o.At)+payloadOff)
}

// object leaves in W16 the ref of the object o holds and in X9 its cell's address; the returned site
// is taken on another kind.
func (h *HotAsm) object(o HotOperand) int {
	h.kind(o)
	h.a.cmpXImm(9, value.KindObject)
	other := h.ne()
	h.payload(o)
	h.addr(9, 16)
	return other
}

// gcache is X9 = the cell of the module's global box cache, constant k.
func (h *HotAsm) gcache(k uint32) {
	h.a.movImm64(17, uint64(k*slotSize+payloadOff))
	h.a.ldrRegW(9, regConsts, 17)
	h.addr(9, 9)
}

// LoadGlobal is Q x = the value of the box the global cache's entry (name const k) names, and the
// branch sites taken on a stale entry, an accessor or the dead zone. cache is the cache's const.
func (h *HotAsm) LoadGlobal(x int, cache uint32, k int) []int {
	entry := uint64(mem.CellHeaderSize + value.GCacheEntriesOff + value.GCacheEntrySize*k)
	h.gcache(cache)
	h.a.movImm64(17, entry+4)
	h.a.ldrRegW(16, 9, 17) // the entry's generation
	h.a.movImm64(17, value.GCacheDataMask)
	h.a.emit32(0x0A000000 | 17<<16 | 16<<5 | 16) // and w16, w16, w17
	h.a.ldrW(17, 9, mem.CellHeaderSize+value.GCacheGenOff)
	h.cmpW(16, 17)
	stale := h.ne()
	h.a.movImm64(17, entry)
	h.a.ldrRegW(16, 9, 17) // the box
	h.addr(9, 16)
	h.a.ldrX(16, 9, mem.CellHeaderSize)
	h.a.cmpXImm(16, value.KindMissing)
	tdz := h.eq()
	h.a.emit32(0x3CC00000 | uint32(mem.CellHeaderSize)<<12 | 9<<5 | uint32(x)) // ldur qx, [x9, body]
	return []int{stale, tdz}
}

// CheckIntrinsic is the branch sites taken unless o holds the object holder and holder's entry at
// arena offset at is a data property named key holding the builtin function fn.
func (h *HotAsm) CheckIntrinsic(o HotOperand, holder, at, key, fn uint32) []int {
	sites := []int{h.object(o)}
	is := func(word uint32) {
		h.a.movImm64(17, uint64(word))
		h.cmpW(16, 17)
		sites = append(sites, h.ne())
	}
	is(holder)
	h.abs(at)
	h.a.ldrW(16, 9, value.PropNameOff)
	is(key)
	h.a.ldrW(16, 9, value.PropFlagsOff)
	h.a.movImm64(17, value.PropAccessor|value.PropPrivate|value.PropDeleted)
	h.tstW(16, 17)
	sites = append(sites, h.ne())
	h.a.ldrX(16, 9, value.PropValueOff)
	h.a.cmpXImm(16, value.KindFunction)
	sites = append(sites, h.ne())
	h.a.ldrW(16, 9, value.PropValueOff+payloadOff)
	is(fn)
	return sites
}

// internal is X9 = the internal cell of the object whose cell X9 addresses, and W16 its tag; the
// returned site is taken for a plain object.
func (h *HotAsm) internal() int {
	h.a.ldrW(16, 9, hotObjInt)
	plain := len(h.a.buf)
	h.a.emit32(0x34000000 | 16) // cbz w16
	h.addr(9, 16)
	h.ldrb(16, 9, 0)
	return plain
}

// LoadLength is general register g = the length of the dense or dictionary array or flat ASCII string
// o holds, and the branch sites taken for anything else.
func (h *HotAsm) LoadLength(g int, o HotOperand) []int {
	h.kind(o)
	h.a.cmpXImm(9, value.KindString)
	str := h.eq()
	fails := []int{h.object(o), h.internal()}
	h.cmpWImm(16, uint32(value.TagElements))
	dense := h.eq()
	h.cmpWImm(16, uint32(value.TagArrayDict))
	fails = append(fails, h.ne())
	h.Patch(dense, h.Len())
	h.a.ldrW(16, 9, hotElemLength)
	done := h.Jump()
	h.Patch(str, h.Len())
	h.payload(o)
	h.addr(9, 16)
	h.ldrb(16, 9, 0)
	h.cmpWImm(16, uint32(value.TagString))
	fails = append(fails, h.ne())
	h.a.emit32(0x79400000 | 1<<10 | 9<<5 | 16) // ldrh w16, [x9, #2]: the cell's aux
	h.a.movImm64(17, uint64(value.StrAsciiMask))
	h.a.emit32(0x0A000000 | 17<<16 | 16<<5 | 16) // and w16, w16, w17
	h.cmpWImm(16, uint32(value.StrAsciiYes))
	fails = append(fails, h.ne())
	h.a.ldrW(16, 9, mem.CellHeaderSize) // the body's length
	h.Patch(done, h.Len())
	h.cmpWImm(16, 0)
	fails = append(fails, h.bcond(4)) // b.mi
	h.MoveI(g, 16)
	return fails
}

// element leaves in X9 the address of the elements cell of the dense array o holds, general register
// idx below its length and capacity and W16 its format, and returns the sites taken otherwise.
// writable also takes one for an array whose element writes go to Go.
func (h *HotAsm) element(o HotOperand, idx int, writable bool) []int {
	fails := []int{h.object(o)}
	if writable {
		h.a.ldrW(16, 9, hotObjFlags)
		h.a.movImm64(17, value.ObjModuleNamespace|value.ObjWatched)
		h.tstW(16, 17)
		fails = append(fails, h.ne())
	}
	fails = append(fails, h.internal())
	h.cmpWImm(16, uint32(value.TagElements))
	fails = append(fails, h.ne())
	for _, off := range []uint32{hotElemLength, hotElemCap} {
		h.a.ldrW(16, 9, off)
		h.cmpW(byte(idx), 16)
		fails = append(fails, h.bcond(2)) // b.hs: the index is past it
	}
	h.ldrb(16, 9, hotElemFmt)
	return fails
}

// slotAt is X17 = X9 + idx<<shift.
func (h *HotAsm) slotAt(idx, shift int) {
	h.a.emit32(0x8B204000 | uint32(idx)<<16 | uint32(shift)<<10 | 9<<5 | 17) // add x17, x9, widx, uxtw #shift
}

// fmtHas compares the format in W16 with bits: ne when it has one.
func (h *HotAsm) fmtHas(bits uint16) {
	h.a.movImm64(17, uint64(bits))
	h.tstW(16, 17)
}

// slotHeld is the sites taken for a hole or an element with attributes in the slot X17 addresses.
func (h *HotAsm) slotHeld() []int {
	h.a.ldrX(16, 17, hotElemSlots)
	h.a.cmpXImm(16, value.KindMissing)
	hole := h.eq()
	h.a.cmpXImm(16, uint32(value.KindElemDesc))
	return []int{hole, h.eq()}
}

// LoadElem is Q d = element general register idx of the dense array o holds; the sites are taken on
// anything else, past the length, and on a hole.
func (h *HotAsm) LoadElem(d int, o HotOperand, idx int) []int {
	fails := h.element(o, idx, false)
	h.fmtHas(value.ElemFmtStrideBits)
	eight := h.ne()
	h.slotAt(idx, 4)
	fails = append(fails, h.slotHeld()...)
	h.a.emit32(0x3CC00000 | uint32(hotElemSlots)<<12 | 17<<5 | uint32(d)) // ldur qd, [x17, slots]
	done := h.Jump()
	h.Patch(eight, h.Len())
	h.fmtHas(value.ElemFmtDoubleBit)
	fails = append(fails, h.eq())
	h.slotAt(idx, 3)
	h.a.emit32(0xFD400000 | uint32(hotElemSlots8)/8<<10 | 17<<5 | hotScratch2) // ldr d31, [x17, payloads]
	h.number(d, hotScratch2)
	h.Patch(done, h.Len())
	return fails
}

// StoreElem writes Q v, a tagged value, to element general register idx of the dense array o holds;
// the sites are taken on anything else, at or past the length, on a hole, and on a store that needs
// Go: a watched array, the collector's barrier, a non-number into doubles.
func (h *HotAsm) StoreElem(o HotOperand, idx, v int) []int {
	fails := h.element(o, idx, true)
	h.fmtHas(value.ElemFmtStrideBits)
	eight := h.ne()
	h.slotAt(idx, 4)
	fails = append(fails, h.slotHeld()...)
	// A Number keeps the format; anything else marks it holey, and a reference goes only into a young
	// cell or one the collector remembers already.
	h.a.emit32(0x9E660000 | uint32(v)<<5 | 16) // fmov x16, dv
	number := len(h.a.buf)
	h.a.emit32(0xB4000000 | 16) // cbz x16
	h.a.cmpXImm(16, value.KindNull)
	ref := h.bcond(8) // b.hi
	h.a.cmpXImm(16, value.KindString)
	plain := h.ne()
	h.Patch(ref, h.Len())
	h.ldrb(16, 9, hotGCFlags)
	h.a.movImm64(17, uint64(mem.FlagOld))
	h.tstW(16, 17)
	young := h.eq()
	h.a.movImm64(17, uint64(mem.FlagRemembered))
	h.tstW(16, 17)
	fails = append(fails, h.eq())
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.ldrb(16, 9, hotElemFmt)
	h.a.emit32(0x32000000 | 16<<5 | 16)                         // orr w16, w16, #holey
	h.a.emit32(0x39000000 | uint32(hotElemFmt)<<10 | 9<<5 | 16) // strb w16, [x9, format]
	h.Patch(number, h.Len())
	h.slotAt(idx, 4)
	h.a.emit32(0x3C800000 | uint32(hotElemSlots)<<12 | 17<<5 | uint32(v)) // stur qv, [x17, slots]
	done := h.Jump()
	h.Patch(eight, h.Len())
	h.fmtHas(value.ElemFmtDoubleBit)
	fails = append(fails, h.eq())
	h.slotAt(idx, 3)
	h.a.emit32(0x9E660000 | uint32(v)<<5 | 16) // fmov x16, dv
	kind := len(h.a.buf)
	h.a.emit32(0xB5000000 | 16) // cbnz x16
	fails = append(fails, kind)
	h.a.emit32(0x5E180400 | uint32(v)<<5 | hotScratch2)                        // mov d31, vv.d[1]
	h.a.emit32(0xFD000000 | uint32(hotElemSlots8)/8<<10 | 17<<5 | hotScratch2) // str d31, [x17, payloads]
	h.Patch(done, h.Len())
	return fails
}

// number is Q d = the tagged Number of D x; d is not x.
func (h *HotAsm) number(d, x int) {
	h.a.emit32(0x6F00E400 | uint32(d))                // movi vd.2d, #0
	h.a.emit32(0x6E180400 | uint32(x)<<5 | uint32(d)) // mov vd.d[1], vx.d[0]
}

// Number is Q d = the tagged Number of D x; d is not x.
func (h *HotAsm) Number(d, x int) { h.number(d, x) }

// insert is Q d's payload = X g.
func (h *HotAsm) insert(d, g int) { h.a.emit32(0x4E181C00 | uint32(g)<<5 | uint32(d)) }

// Bool is Q d = the tagged Boolean of general register g.
func (h *HotAsm) Bool(d, g int) {
	h.Const(d, value.KindBool)
	h.insert(d, g)
}

// Tagged is Q d = the tagged value of the two words.
func (h *HotAsm) Tagged(d int, kind, payload uint64) {
	h.Const(d, kind)
	h.a.movImm64(9, payload)
	h.insert(d, 9)
}

// Abs, Sqrt, Floor, Ceil and Trunc are D d = that of D x, a NaN canonical.
func (h *HotAsm) Abs(d, x int)   { h.a.emit32(0x1E60C000 | uint32(x)<<5 | uint32(d)) }
func (h *HotAsm) Floor(d, x int) { h.a.emit32(0x1E654000 | uint32(x)<<5 | uint32(d)) } // frintm
func (h *HotAsm) Ceil(d, x int)  { h.a.emit32(0x1E64C000 | uint32(x)<<5 | uint32(d)) } // frintp
func (h *HotAsm) Trunc(d, x int) { h.a.emit32(0x1E65C000 | uint32(x)<<5 | uint32(d)) } // frintz

func (h *HotAsm) Sqrt(d, x int) {
	h.a.emit32(0x1E61C000 | uint32(x)<<5 | uint32(d)) // fsqrt
	h.Canon(d)
}

// Round is D d = Math.round(x): the ceiling r, less one when r-0.5 > x.
func (h *HotAsm) Round(d, x int) {
	h.a.emit32(0x1E64C000 | uint32(x)<<5 | hotScratch2) // frintp d31, dx
	h.Const(HotScratch, math.Float64bits(0.5))
	h.a.emit32(0x1E603800 | HotScratch<<16 | hotScratch2<<5 | HotScratch) // fsub d30, d31, d30
	h.a.emit32(0x1E602000 | uint32(x)<<16 | HotScratch<<5)                // fcmp d30, dx
	keep := h.bcond(13)                                                   // b.le: not above, or unordered
	h.Const(HotScratch, math.Float64bits(1))
	h.a.emit32(0x1E603800 | HotScratch<<16 | hotScratch2<<5 | hotScratch2) // fsub d31, d31, d30
	h.Patch(keep, h.Len())
	h.Move(d, hotScratch2)
	h.Canon(d)
}

// PowHalf is D d = x ** 0.5: sqrt(x+0), and +Inf for -Inf.
func (h *HotAsm) PowHalf(d, x int) {
	h.Const(HotScratch, math.Float64bits(math.Inf(-1)))
	h.a.emit32(0x1E602000 | HotScratch<<16 | uint32(x)<<5) // fcmp dx, d30
	other := h.ne()
	h.Const(d, math.Float64bits(math.Inf(1)))
	done := h.Jump()
	h.Patch(other, h.Len())
	h.Const(HotScratch, 0)
	h.a.emit32(0x1E602800 | HotScratch<<16 | uint32(x)<<5 | HotScratch) // fadd d30, dx, d30: -0 gives +0
	h.Sqrt(d, HotScratch)
	h.Patch(done, h.Len())
}

// MinMax is D d = Math.min or Math.max of x and y: a NaN of either is NaN, and -0 is below +0.
func (h *HotAsm) MinMax(d, x, y int, isMax bool) {
	op := uint32(0x1E605800) // fmin
	if isMax {
		op = 0x1E604800 // fmax
	}
	h.a.emit32(op | uint32(y)<<16 | uint32(x)<<5 | uint32(d))
	h.Canon(d)
}

// Imul is general register d = the low 32 bits of x * y.
func (h *HotAsm) Imul(d, x, y int) {
	h.a.emit32(0x1B007C00 | uint32(y)<<16 | uint32(x)<<5 | uint32(d))
}

// LoadPool is Q x = constant pool entry k (at most HotMaxConst).
func (h *HotAsm) LoadPool(x int, k uint16) {
	h.a.emit32(0x3DC00000 | uint32(k)<<10 | regConsts<<5 | uint32(x)) // ldr qx, [x2, k]
}
