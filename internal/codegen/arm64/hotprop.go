//go:build arm64

package arm64

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// propHidden is the entry flags of a property a field load does not read: an accessor, a private
// name, a deleted entry.
const propHidden = value.PropAccessor | value.PropPrivate | value.PropDeleted

// plainCellSize is a plain object cell's size, value.DirectProps entries.
const plainCellSize = (mem.CellHeaderSize + value.ObjBodySize + 7) &^ 7

// probe is an entry a field load tries: the direct entry idx, or ext, the first extension cell's entry
// idx-value.DirectProps.
type probe struct {
	idx int
	ext bool
}

// probes is the entries a field load of own, else own2, tries: an index past the direct ones names
// the direct entry of a cell with more, else the extension cell's.
func probes(own, own2 int) []probe {
	var ps []probe
	for _, idx := range []int{own, own2} {
		if idx >= 0 {
			ps = append(ps, probe{idx, false})
		}
		if idx >= value.DirectProps {
			ps = append(ps, probe{idx, true})
		}
	}
	return ps
}

// CheckPlain is general register g = the ref of the plain object (an object cell with no internal
// cell) window slot r holds, and the branch sites taken when it holds anything else.
func (h *HotAsm) CheckPlain(g int, r uint16) []int {
	h.a.ldrX(9, regWindow, hotSlot(r))
	h.a.cmpXImm(9, value.KindObject)
	kind := h.bcond(1) // b.ne
	h.LoadBool(g, r)   // the payload, the ref
	return []int{kind, h.plain(g)}
}

// CheckPlainVec is CheckPlain of the tagged value Q x holds.
func (h *HotAsm) CheckPlainVec(g, x int) []int {
	h.vecKind(x)
	h.a.cmpXImm(9, value.KindObject)
	kind := h.bcond(1)                                // b.ne
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | uint32(g)) // umov xg, vx.d[1]
	return []int{kind, h.plain(g)}
}

// plain is the branch site taken when the object whose ref W g holds has an internal cell. g is
// kept, X9 included: an OSR entry checks the object's shape from it next.
func (h *HotAsm) plain(g int) int {
	h.addr(16, byte(g))
	h.a.ldrW(16, 16, mem.CellHeaderSize+value.ObjInternalOff)
	at := len(h.a.buf)
	h.a.emit32(0x35000000 | 16) // cbnz w16
	return at
}

// StoreObjRef stores general register g, a plain object's ref, into window slot r as the object.
func (h *HotAsm) StoreObjRef(r uint16, g int) {
	h.a.movz(9, value.KindObject, 0)
	h.a.strX(9, regWindow, hotSlot(r))
	h.a.strX(byte(g), regWindow, hotSlot(r)+payloadOff)
}

// LoadField is Q x = the own data property of the plain object whose ref W g holds, its name
// constant key, at direct entry own, else at own2 (-1: none); and the branch sites taken when neither
// holds the name as a data property in place: past the cell, another name, an accessor, a private
// name or a deleted entry, a shared slot or a hole.
func (h *HotAsm) LoadField(x, g int, key uint16, own, own2 int) []int {
	h.arenaAddr(g)
	return h.field(x, key, own, own2)
}

// LoadProto is Q x = the data property at direct entry own of the prototype the shape word at arena
// ref at proves the plain object whose ref W g holds has, the way's data word (tier2 OpLoadProto);
// and the branch sites taken when the object has another shape or the entry does not hold the name
// as LoadField's must.
func (h *HotAsm) LoadProto(x, g int, key uint16, own int, at uint32) []int {
	h.arenaAddr(g)
	h.a.movImm64(17, uint64(at))
	h.a.ldrRegW(16, regArena, 17) // the shape
	h.a.ldrW(17, 9, mem.CellHeaderSize+value.ObjShapeOff)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	miss := []int{h.bcond(1)}
	h.a.movImm64(17, uint64(at+value.ICWayDataOff-value.ICWayShapeOff))
	h.a.ldrRegW(16, regArena, 17) // the prototype
	h.arenaAddr(16)
	return append(miss, h.field(x, key, own, -1)...)
}

// field is LoadField of the object whose cell X9 addresses. An index past the direct ones is a direct
// entry of a bigger cell or one of the first extension cell of a plain object cell of the usual size,
// whose address then replaces the object's in X9: such an index is the only one.
func (h *HotAsm) field(x int, key uint16, own, own2 int) []int {
	if d := uint32(key)*slotSize + payloadOff; d/8 <= 0xFFF {
		h.a.ldrX(17, regConsts, d) // the key's ref, the payload's low word
	} else {
		h.a.movImm64(17, uint64(d))
		h.a.ldrRegW(17, regConsts, 17)
	}
	hidden := logImm32(propHidden)
	var done, miss []int
	ps := probes(own, own2)
	for n, p := range ps {
		idx := p.idx
		for _, s := range miss {
			h.Patch(s, h.Len())
		}
		e := uint32(hotEntries + idx*value.PropEntrySize)
		h.a.ldrW(16, 9, 4) // the cell's size
		if !p.ext {
			h.a.emit32(0x7100001F | (e+value.PropEntrySize)<<10 | 16<<5) // cmp w16, #end of the entry
			miss = []int{h.bcond(3)}                                     // b.lo
		} else {
			h.a.emit32(0x7100001F | plainCellSize<<10 | 16<<5) // cmp w16, #a plain object cell's size
			miss = []int{h.bcond(1)}
			h.a.ldrW(16, 9, mem.CellHeaderSize+value.ObjNextOff)
			miss = append(miss, len(h.a.buf))
			h.a.emit32(0x34000000 | 16) // cbz w16
			h.arenaAddr(16)
			e = uint32(mem.CellHeaderSize + value.ExtEntriesOff + (idx-value.DirectProps)*value.PropEntrySize)
		}
		h.a.ldrW(16, 9, e+value.PropNameOff)
		h.a.emit32(0x6B11021F) // cmp w16, w17
		miss = append(miss, h.bcond(1))
		h.a.ldrW(16, 9, e+value.PropFlagsOff)
		h.a.emit32(0x7200001F | hidden | 16<<5) // tst w16, #propHidden
		miss = append(miss, h.bcond(1))
		h.a.ldrX(16, 9, e+value.PropValueOff)
		for _, k := range []uint32{value.KindBox, value.KindMissing} {
			h.a.cmpXImm(16, k)
			miss = append(miss, h.bcond(0))
		}
		if d := e + value.PropValueOff; d <= 0xFF {
			h.a.emit32(0x3CC00000 | d<<12 | 9<<5 | uint32(x)) // ldur qx, [x9, value]
		} else {
			h.a.emit32(0x91000000 | d<<10 | 9<<5 | 16) // add x16, x9, #value
			h.a.emit32(0x3CC00000 | 16<<5 | uint32(x)) // ldur qx, [x16]
		}
		if n+1 < len(ps) {
			done = append(done, h.Jump())
		}
	}
	for _, s := range done {
		h.Patch(s, h.Len())
	}
	return miss
}

// logImm32 is the immr and imms fields of a 32-bit logical immediate that is one run of ones.
func logImm32(mask uint32) uint32 {
	tz := uint32(bits.TrailingZeros32(mask))
	n := uint32(bits.OnesCount32(mask))
	if mask>>tz != 1<<n-1 {
		panic("arm64: not one run of ones")
	}
	return (32-tz)%32<<16 | (n-1)<<10
}

// logImm64 is the N, immr and imms fields of a 64-bit logical immediate that is one run of ones.
func logImm64(mask uint64) uint32 {
	tz := uint32(bits.TrailingZeros64(mask))
	n := uint32(bits.OnesCount64(mask))
	if mask>>tz != 1<<n-1 {
		panic("arm64: not one run of ones")
	}
	return 1<<22 | (64-tz)%64<<16 | (n-1)<<10
}

// TruthyVec is Truthy of the tagged value Q x holds.
func (h *HotAsm) TruthyVec(g, x int) int {
	h.vecKind(x)
	is := func(kind uint32) int {
		h.a.emit32(0xF100001F | kind<<10 | 9<<5) // cmp x9, #kind
		return h.bcond(0)                        // b.eq
	}
	boolean := is(value.KindBool)
	no := []int{is(value.KindUndefined), is(value.KindNull)}
	object := []int{is(value.KindObject), is(value.KindFunction)}
	yes := []int{is(value.KindSymbol)}
	str := is(value.KindString)
	fail := len(h.a.buf)
	h.a.emit32(0xB5000000 | 9)                         // cbnz x9: not a Number
	h.a.emit32(0x5E180400 | uint32(x)<<5 | HotScratch) // mov d30, vx.d[1]
	h.a.emit32(0x1E602008 | HotScratch<<5)             // fcmp d30, #0.0: ±0 and NaN are false
	no = append(no, h.bcond(0), h.bcond(6))            // b.eq, b.vs
	yes = append(yes, h.Jump())
	for _, s := range object {
		h.Patch(s, h.Len())
	}
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | 16) // umov x16, vx.d[1]
	yes, no = h.markTruthy(yes, no)
	h.Patch(str, h.Len())
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | 16) // umov x16, vx.d[1]
	h.arenaAddr(16)
	h.a.ldrW(9, 9, uint32(mem.CellHeaderSize)) // the string's length
	no = append(no, len(h.a.buf))
	h.a.emit32(0x34000000 | 9) // cbz w9
	yes = append(yes, h.Jump())
	h.Patch(boolean, h.Len())
	h.a.emit32(0x4E183C00 | uint32(x)<<5 | uint32(g)) // umov xg, vx.d[1]
	done := []int{h.Jump()}
	for _, s := range yes {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 1)
	done = append(done, h.Jump())
	for _, s := range no {
		h.Patch(s, h.Len())
	}
	h.ConstI(g, 0)
	for _, s := range done {
		h.Patch(s, h.Len())
	}
	return fail
}

// TruthyNum is general register g = ToBoolean of the int32 in general register x, or of the float64
// in D register x (fp): not zero, and not NaN.
func (h *HotAsm) TruthyNum(g, x int, fp bool) {
	if !fp {
		h.a.emit32(0x7100001F | uint32(x)<<5)      // cmp wx, #0
		h.a.emit32(0x1A9F07E0 | 0<<12 | uint32(g)) // cset wg, ne
		return
	}
	h.a.emit32(0x1E60C000 | uint32(x)<<5 | HotScratch) // fabs d30, dx
	h.a.emit32(0x1E602008 | HotScratch<<5)             // fcmp d30, #0.0: NaN is unordered
	h.a.emit32(0x1A9F07E0 | 0xD<<12 | uint32(g))       // cset wg, gt
}

// StoreFieldCheck is the test of a store into the own data property of the plain object whose ref
// W g holds, its name constant key, at direct entry own: the branch sites taken unless the entry, in
// the cell, holds the name as a writable data property in place (no accessor, deleted entry or shared
// slot) of an object neither watched nor a module namespace. It leaves the cell's address in X9 for
// StoreFieldVec, StoreFieldNum or StoreFieldImm.
func (h *HotAsm) StoreFieldCheck(g int, key uint16, own int) []int {
	h.arenaAddr(g)
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.ldrW(16, 9, mem.CellHeaderSize+value.ObjFlagsOff)
	h.a.movImm64(17, value.ObjModuleNamespace|value.ObjWatched)
	h.a.emit32(0x6A11021F)                                       // tst w16, w17
	fails := []int{h.bcond(1)}                                   // b.ne
	h.a.ldrW(16, 9, 4)                                           // the cell's size
	h.a.emit32(0x7100001F | (e+value.PropEntrySize)<<10 | 16<<5) // cmp w16, #end of the entry
	fails = append(fails, h.bcond(3))                            // b.lo
	if d := uint32(key)*slotSize + payloadOff; d/8 <= 0xFFF {
		h.a.ldrX(17, regConsts, d) // the key's ref, the payload's low word
	} else {
		h.a.movImm64(17, uint64(d))
		h.a.ldrRegW(17, regConsts, 17)
	}
	h.a.ldrW(16, 9, e+value.PropNameOff)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	fails = append(fails, h.bcond(1))
	h.a.ldrW(16, 9, e+value.PropFlagsOff)
	h.a.movImm64(17, value.PropAccessor|value.PropDeleted|value.PropWritable)
	h.a.emit32(0x0A110210)                                  // and w16, w16, w17
	h.a.emit32(0x7100001F | value.PropWritable<<10 | 16<<5) // cmp w16, #writable
	fails = append(fails, h.bcond(1))
	h.a.ldrX(16, 9, e+value.PropValueOff)
	h.a.cmpXImm(16, value.KindBox)
	return append(fails, h.bcond(0))
}

// StoreFieldVec stores Q x, a tagged value, into direct entry own of the object whose cell X9
// addresses (StoreFieldCheck), with the collector's barrier as SETPROP has it: a value holding a ref
// goes into an old object only when the object is already remembered; the branch site is taken
// otherwise (Go remembers it).
func (h *HotAsm) StoreFieldVec(own, x int) []int {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit32(0x9E660000 | uint32(x)<<5 | 16)            // fmov x16, dx: the kind
	h.a.emit32(0xF100001F | value.KindNull<<10 | 16<<5)   // cmp x16, #KindNull
	ref := h.bcond(8)                                     // b.hi: a ref
	h.a.emit32(0xF100001F | value.KindString<<10 | 16<<5) // cmp x16, #KindString
	str := h.bcond(0)
	plain := h.Jump()
	h.Patch(ref, h.Len())
	h.Patch(str, h.Len())
	h.a.emit32(0x39400000 | 1<<10 | 9<<5 | 17)   // ldrb w17, [x9, #1]: the GC flags
	h.a.emit32(0x72000000 | 17<<5 | 31)          // tst w17, #FlagOld (1<<0)
	young := h.bcond(0)                          // b.eq: a young object
	h.a.emit32(0x72000000 | 30<<16 | 17<<5 | 31) // tst w17, #FlagRemembered (1<<2)
	fails := []int{h.bcond(0)}
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.a.emit32(0x3C800000 | (e+value.PropValueOff)<<12 | 9<<5 | uint32(x)) // stur qx, [x9, value]
	return fails
}

// StoreFieldNum stores a value that holds no ref (no barrier) into direct entry own of the object
// whose cell X9 addresses (StoreFieldCheck): kind, and the payload in D x (fp) or general register x.
func (h *HotAsm) StoreFieldNum(own int, kind uint32, x int, fp bool) {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.movz(16, uint16(kind), 0)
	h.a.strX(16, 9, e+value.PropValueOff)
	if fp {
		h.a.emit32(0xFD000000 | (e+value.PropValueOff+payloadOff)/8<<10 | 9<<5 | uint32(x)) // str dx, [x9, payload]
	} else {
		h.a.strX(byte(x), 9, e+value.PropValueOff+payloadOff)
	}
}

// StoreFieldImm stores the constant kind, payload, which holds no ref (no barrier), into direct entry
// own of the object whose cell X9 addresses (StoreFieldCheck).
func (h *HotAsm) StoreFieldImm(own int, kind uint32, payload uint64) {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.movImm64(16, uint64(kind))
	h.a.strX(16, 9, e+value.PropValueOff)
	h.a.movImm64(16, payload)
	h.a.strX(16, 9, e+value.PropValueOff+payloadOff)
}

// CheckShape is the branch site taken unless the object whose ref W g holds has the shape the shape
// word at arena ref at holds (tier2 OpCheckShape).
func (h *HotAsm) CheckShape(g int, at uint32) int {
	h.arenaAddr(g)
	h.a.movImm64(17, uint64(at))
	h.a.ldrRegW(16, regArena, 17)
	h.a.ldrW(17, 9, mem.CellHeaderSize+value.ObjShapeOff)
	h.a.emit32(0x6B11021F) // cmp w16, w17
	return h.bcond(1)
}

// LoadSlot is Q x = the value of direct entry own of the object whose ref W g holds, its shape
// checked (tier2 OpLoadSlot).
func (h *HotAsm) LoadSlot(x, g, own int) {
	h.arenaAddr(g)
	if d := uint32(hotEntries + own*value.PropEntrySize + value.PropValueOff); d <= 0xFF {
		h.a.emit32(0x3CC00000 | d<<12 | 9<<5 | uint32(x)) // ldur qx, [x9, value]
	} else {
		h.a.emit32(0x91000000 | d<<10 | 9<<5 | 16) // add x16, x9, #value
		h.a.emit32(0x3CC00000 | 16<<5 | uint32(x)) // ldur qx, [x16]
	}
}

// StoreSlotCheck is the branch site taken unless direct entry own of the object whose ref W g holds,
// its shape checked, is writable (tier2 OpStoreSlot). It leaves the cell's address in X9 for
// StoreFieldVec, StoreFieldNum or StoreFieldImm.
func (h *HotAsm) StoreSlotCheck(g, own int) int {
	h.arenaAddr(g)
	h.a.ldrW(16, 9, uint32(hotEntries+own*value.PropEntrySize+value.PropFlagsOff))
	h.a.emit32(0x7200001F | logImm32(value.PropWritable) | 16<<5) // tst w16, #writable
	return h.bcond(0)                                             // b.eq
}
