//go:build amd64

package amd64

import (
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
	h.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+kind]
	h.a.u32(slot(r))
	h.a.emit(0x48, 0x83, 0xF8, value.KindObject) // cmp rax, KindObject
	kind := h.a.jLongCond(0x85)
	h.LoadBool(g, r) // the payload, the ref
	return []int{kind, h.plain(g)}
}

// CheckPlainVec is CheckPlain of the tagged value XMM x holds.
func (h *HotAsm) CheckPlainVec(g, x int) []int {
	h.vecKind(x)
	h.a.emit(0x48, 0x83, 0xF8, value.KindObject) // cmp rax, KindObject
	kind := h.a.jLongCond(0x85)
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C|byte(g>>3), 0x0F, 0x7E, 0xF0|byte(g&7)) // movq g, xmm14
	return []int{kind, h.plain(g)}
}

// plain is the branch site taken when the object whose ref general register g holds has an internal
// cell. It leaves the ref in RAX.
func (h *HotAsm) plain(g int) int {
	h.MoveI(0, g)
	h.a.emit(0x83, 0xBC, 0x06) // cmp dword [rsi+rax+internal], 0
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjInternalOff)
	h.a.emit(0)
	return h.a.jLongCond(0x85)
}

// StoreObjRef stores general register g, a plain object's ref, into window slot r as the object.
func (h *HotAsm) StoreObjRef(r uint16, g int) {
	h.a.emit(0x48, 0xC7, 0x87) // mov qword [rdi+kind], KindObject
	h.a.u32(slot(r))
	h.a.u32(value.KindObject)
	h.rex(true, g, 0)
	h.a.emit(0x89, 0x87|byte(g&7)<<3) // mov [rdi+payload], g64
	h.a.u32(slot(r) + payloadOff)
}

// LoadField is XMM x = the own data property of the plain object whose ref general register g holds,
// its name constant key, at direct entry own, else at own2 (-1: none); and the branch sites taken when
// neither holds the name as a data property in place: past the cell, another name, an accessor, a
// private name or a deleted entry, a shared slot or a hole.
func (h *HotAsm) LoadField(x, g int, key uint16, own, own2 int) []int {
	h.MoveI(0, g)
	return h.field(x, key, own, own2)
}

// LoadProto is XMM x = the data property at direct entry own of the prototype the shape word at arena
// ref at proves the plain object whose ref general register g holds has, the way's data word (tier2
// OpLoadProto); and the branch sites taken when the object has another shape or the entry does not
// hold the name as LoadField's must.
func (h *HotAsm) LoadProto(x, g int, key uint16, own int, at uint32) []int {
	h.MoveI(0, g)
	h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+at]: the shape
	h.a.u32(at)
	h.a.emit(0x3B, 0x8C, 0x06) // cmp ecx, [rsi+rax+shape]
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjShapeOff)
	miss := []int{h.a.jLongCond(0x85)}
	h.a.emit(0x8B, 0x86) // mov eax, [rsi+at+data]: the prototype
	h.a.u32(at + value.ICWayDataOff - value.ICWayShapeOff)
	return append(miss, h.field(x, key, own, -1)...)
}

// field is LoadField of the object whose ref RAX holds. An index past the direct ones is a direct
// entry of a bigger cell or one of the first extension cell of a plain object cell of the usual size,
// whose ref then replaces the object's in RAX: such an index is the only one.
func (h *HotAsm) field(x int, key uint16, own, own2 int) []int {
	var done, miss []int
	ps := probes(own, own2)
	for n, p := range ps {
		idx := p.idx
		for _, s := range miss {
			h.Patch(s, h.Len())
		}
		e := uint32(hotEntries + idx*value.PropEntrySize)
		if !p.ext {
			h.a.emit(0x81, 0xBC, 0x06) // cmp dword [rsi+rax+size], end of the entry
			h.a.u32(4)
			h.a.u32(e + value.PropEntrySize)
			miss = []int{h.a.jLongCond(0x82)} // jb
		} else {
			h.a.emit(0x81, 0xBC, 0x06) // cmp dword [rsi+rax+size], a plain object cell's
			h.a.u32(4)
			h.a.u32(plainCellSize)
			miss = []int{h.a.jLongCond(0x85)}
			h.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+next]
			h.a.u32(uint32(mem.CellHeaderSize) + value.ObjNextOff)
			h.a.emit(0x85, 0xC0) // test eax, eax
			miss = append(miss, h.a.jLongCond(0x84))
			e = uint32(mem.CellHeaderSize + value.ExtEntriesOff + (idx-value.DirectProps)*value.PropEntrySize)
		}
		h.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+name]
		h.a.u32(e + value.PropNameOff)
		h.a.emit(0x3B, 0x8A) // cmp ecx, [rdx+key's payload]
		h.a.u32(slot(key) + payloadOff)
		miss = append(miss, h.a.jLongCond(0x85))
		h.a.emit(0xF7, 0x84, 0x06) // test dword [rsi+rax+flags], propHidden
		h.a.u32(e + value.PropFlagsOff)
		h.a.u32(propHidden)
		miss = append(miss, h.a.jLongCond(0x85))
		h.a.emit(0x48, 0x8B, 0x8C, 0x06) // mov rcx, [rsi+rax+value's kind]
		h.a.u32(e + value.PropValueOff)
		for _, k := range []byte{value.KindBox, value.KindMissing} {
			h.a.emit(0x48, 0x83, 0xF9, k) // cmp rcx, k
			miss = append(miss, h.a.jLongCond(0x84))
		}
		h.a.emit(0xF3)
		if x >= 8 {
			h.a.emit(0x44)
		}
		h.a.emit(0x0F, 0x6F, 0x84|byte(x&7)<<3, 0x06) // movdqu x, [rsi+rax+value]
		h.a.u32(e + value.PropValueOff)
		if n+1 < len(ps) {
			done = append(done, h.Jump())
		}
	}
	for _, s := range done {
		h.Patch(s, h.Len())
	}
	return miss
}

// TruthyVec is Truthy of the tagged value XMM x holds.
func (h *HotAsm) TruthyVec(g, x int) int {
	h.vecKind(x)
	is := func(kind byte) int {
		h.a.emit(0x48, 0x83, 0xF8, kind) // cmp rax, kind
		return h.a.jLongCond(0x84)       // je
	}
	boolean := is(value.KindBool)
	no := []int{is(value.KindUndefined), is(value.KindNull)}
	object := []int{is(value.KindObject), is(value.KindFunction)}
	yes := []int{is(value.KindSymbol)}
	str := is(value.KindString)
	h.a.emit(0x48, 0x85, 0xC0) // test rax, rax: a Number
	fail := h.a.jLongCond(0x85)
	h.vecPayload(HotScratch, x)
	h.sse(0, 0x57, hotScratch2, hotScratch2)                  // xorps
	h.sse(0x66, 0x2E, HotScratch, hotScratch2)                // ucomisd: ±0 and NaN are false
	no = append(no, h.a.jLongCond(0x8A), h.a.jLongCond(0x84)) // jp, je
	yes = append(yes, h.Jump())
	for _, s := range object {
		h.Patch(s, h.Len())
	}
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	yes, no = h.markTruthy(yes, no)
	h.Patch(str, h.Len())
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C, 0x0F, 0x7E, 0xF0) // movq rax, xmm14
	h.a.emit(0x8B, 0x84, 0x06)             // mov eax, [rsi+rax+body]: the string's length
	h.a.u32(uint32(mem.CellHeaderSize))
	h.a.emit(0x85, 0xC0) // test eax, eax
	no = append(no, h.a.jLongCond(0x84))
	yes = append(yes, h.Jump())
	h.Patch(boolean, h.Len())
	h.vecPayload(HotScratch, x)
	h.a.emit(0x66, 0x4C|byte(g>>3), 0x0F, 0x7E, 0xF0|byte(g&7)) // movq g, xmm14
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
// in XMM register x (fp): not zero, and not NaN.
func (h *HotAsm) TruthyNum(g, x int, fp bool) {
	if fp {
		h.sse(0, 0x57, hotScratch2, hotScratch2) // xorps
		h.sse(0x66, 0x2E, x, hotScratch2)        // ucomisd: ±0 and NaN set ZF
	} else {
		h.alu(0x85, x, x) // test x, x
	}
	h.a.emit(0x0F, 0x95, 0xC0) // setne al
	h.a.emit(0x0F, 0xB6, 0xC0) // movzx eax, al
	h.MoveI(g, 0)
}

// StoreFieldCheck is the test of a store into the own data property of the plain object whose ref
// general register g holds, its name constant key, at direct entry own: the branch sites taken unless
// the entry, in the cell, holds the name as a writable data property in place (no accessor, deleted
// entry or shared slot) of an object neither watched nor a module namespace. It leaves the ref in RAX
// for StoreFieldVec, StoreFieldNum or StoreFieldImm.
func (h *HotAsm) StoreFieldCheck(g int, key uint16, own int) []int {
	h.MoveI(0, g)
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit(0xF7, 0x84, 0x06) // test dword [rsi+rax+flags], namespace|watched
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjFlagsOff)
	h.a.u32(value.ObjModuleNamespace | value.ObjWatched)
	fails := []int{h.a.jLongCond(0x85)}
	h.a.emit(0x81, 0xBC, 0x06) // cmp dword [rsi+rax+size], end of the entry
	h.a.u32(4)
	h.a.u32(e + value.PropEntrySize)
	fails = append(fails, h.a.jLongCond(0x82)) // jb
	h.a.emit(0x8B, 0x8C, 0x06)                 // mov ecx, [rsi+rax+name]
	h.a.u32(e + value.PropNameOff)
	h.a.emit(0x3B, 0x8A) // cmp ecx, [rdx+key's payload]
	h.a.u32(slot(key) + payloadOff)
	fails = append(fails, h.a.jLongCond(0x85))
	h.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+flags]
	h.a.u32(e + value.PropFlagsOff)
	h.a.emit(0x81, 0xE1) // and ecx, accessor|deleted|writable
	h.a.u32(value.PropAccessor | value.PropDeleted | value.PropWritable)
	h.a.emit(0x83, 0xF9, value.PropWritable) // cmp ecx, writable
	fails = append(fails, h.a.jLongCond(0x85))
	h.a.emit(0x48, 0x83, 0xBC, 0x06) // cmp qword [rsi+rax+value's kind], KindBox
	h.a.u32(e + value.PropValueOff)
	h.a.emit(value.KindBox)
	return append(fails, h.a.jLongCond(0x84))
}

// StoreFieldVec stores XMM x, a tagged value, into direct entry own of the object whose ref RAX holds
// (StoreFieldCheck), with the collector's barrier as SETPROP has it: a value holding a ref goes into an
// old object only when the object is already remembered; the branch site is taken otherwise (Go
// remembers it).
func (h *HotAsm) StoreFieldVec(own, x int) []int {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit(0x66, 0x48|byte(x>>3)<<2, 0x0F, 0x7E, 0xC1|byte(x&7)<<3) // movq rcx, x: the kind
	h.a.emit(0x48, 0x83, 0xF9, value.KindNull)                        // cmp rcx, KindNull
	ref := h.a.jLongCond(0x87)                                        // ja: a ref
	h.a.emit(0x48, 0x83, 0xF9, value.KindString)                      // cmp rcx, KindString
	str := h.a.jLongCond(0x84)
	plain := h.Jump()
	h.Patch(ref, h.Len())
	h.Patch(str, h.Len())
	h.a.emit(0xF6, 0x44, 0x06, 1, mem.FlagOld) // test byte [rsi+rax+gcflags], FlagOld: a young object
	young := h.a.jLongCond(0x84)
	h.a.emit(0xF6, 0x44, 0x06, 1, mem.FlagRemembered) // test byte [rsi+rax+gcflags], FlagRemembered
	fails := []int{h.a.jLongCond(0x84)}
	h.Patch(plain, h.Len())
	h.Patch(young, h.Len())
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x7F, 0x84|byte(x&7)<<3, 0x06) // movdqu [rsi+rax+value], x
	h.a.u32(e + value.PropValueOff)
	return fails
}

// StoreFieldNum stores a value that holds no ref (no barrier) into direct entry own of the object
// whose ref RAX holds (StoreFieldCheck): kind, and the payload in XMM x (fp) or general register x.
func (h *HotAsm) StoreFieldNum(own int, kind uint32, x int, fp bool) {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+value's kind], kind
	h.a.u32(e + value.PropValueOff)
	h.a.u32(kind)
	if fp {
		h.a.emit(0xF2)
		if x >= 8 {
			h.a.emit(0x44)
		}
		h.a.emit(0x0F, 0x11, 0x84|byte(x&7)<<3, 0x06) // movsd [rsi+rax+value's payload], x
	} else {
		h.rex(true, x, 0)
		h.a.emit(0x89, 0x84|byte(x&7)<<3, 0x06) // mov [rsi+rax+value's payload], x
	}
	h.a.u32(e + value.PropValueOff + payloadOff)
}

// StoreFieldImm stores the constant kind, payload, which holds no ref (no barrier), into direct entry
// own of the object whose ref RAX holds (StoreFieldCheck).
func (h *HotAsm) StoreFieldImm(own int, kind uint32, payload uint64) {
	e := uint32(hotEntries + own*value.PropEntrySize)
	h.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+value's kind], kind
	h.a.u32(e + value.PropValueOff)
	h.a.u32(kind)
	h.a.emit(0x48, 0xB9) // mov rcx, payload
	h.a.u64(payload)
	h.a.emit(0x48, 0x89, 0x8C, 0x06) // mov [rsi+rax+value's payload], rcx
	h.a.u32(e + value.PropValueOff + payloadOff)
}

// CheckShape is the branch site taken unless the object whose ref general register g holds has the
// shape the shape word at arena ref at holds (tier2 OpCheckShape).
func (h *HotAsm) CheckShape(g int, at uint32) int {
	h.MoveI(0, g)
	h.a.emit(0x8B, 0x8E) // mov ecx, [rsi+at]
	h.a.u32(at)
	h.a.emit(0x3B, 0x8C, 0x06) // cmp ecx, [rsi+rax+shape]
	h.a.u32(uint32(mem.CellHeaderSize) + value.ObjShapeOff)
	return h.a.jLongCond(0x85)
}

// LoadSlot is XMM x = the value of direct entry own of the object whose ref general register g holds,
// its shape checked (tier2 OpLoadSlot).
func (h *HotAsm) LoadSlot(x, g, own int) {
	h.MoveI(0, g)
	h.a.emit(0xF3)
	if x >= 8 {
		h.a.emit(0x44)
	}
	h.a.emit(0x0F, 0x6F, 0x84|byte(x&7)<<3, 0x06) // movdqu x, [rsi+rax+value]
	h.a.u32(uint32(hotEntries + own*value.PropEntrySize + value.PropValueOff))
}

// StoreSlotCheck is the branch site taken unless direct entry own of the object whose ref general
// register g holds, its shape checked, is writable (tier2 OpStoreSlot). It leaves the ref in RAX for
// StoreFieldVec, StoreFieldNum or StoreFieldImm.
func (h *HotAsm) StoreSlotCheck(g, own int) int {
	h.MoveI(0, g)
	h.a.emit(0xF7, 0x84, 0x06) // test dword [rsi+rax+flags], writable
	h.a.u32(uint32(hotEntries + own*value.PropEntrySize + value.PropFlagsOff))
	h.a.u32(value.PropWritable)
	return h.a.jLongCond(0x84)
}
