package heap

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Layout reads the tracer and both runtimes share: accessors, array elements and their dictionary
// form, the map/set tables, ropes, symbols, promises.

func (h *Heap) AccessorGetter(cellRef uint32) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(cellRef) + mem.CellHeaderSize + value.AccessorGetterOff))
}

func (h *Heap) AccessorSetter(cellRef uint32) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(cellRef) + mem.CellHeaderSize + value.AccessorSetterOff))
}

func (h *Heap) AdState(dictRef, i uint32) uint32 {
	return h.ReadU32(dictRef, AdBucketOff(i)+value.ADStateOff)
}

func (h *Heap) AdValue(dictRef, i uint32) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(dictRef) + mem.CellHeaderSize + mem.Ref(AdBucketOff(i)+value.ADValueOff)))
}

// descValue / setDescValue access the value field of a TagElemDesc (promoted element) cell.
func (h *Heap) DescValue(descRef uint32) value.Value {
	return value.FromPair(h.Mem.ReadSlot(mem.Ref(descRef) + mem.CellHeaderSize + value.ElemDescValueOff))
}

// elem8 / setElem8 access a packed slot's raw f64 bits. No write barrier: a packed cell holds no
// refs, which is the whole point (see value.ElemFmtDouble).
func (h *Heap) Elem8(elemsRef, i uint32) uint64 {
	return h.Mem.ReadU64(mem.Ref(elemsRef), ElemOff8(i))
}

// elemFmt reads an elements cell's FORMAT code (value.ElemFmt*) out of its header Aux.
// This is the SINGLE source of truth for the format on every tier: the lowered tiers read the same
// bits as the high byte of the u32 tag word at cell offset 0.
func (h *Heap) ElemFmt(elemsRef uint32) uint16 {
	return value.ElemFmtOf(h.Mem.Cell(mem.Ref(elemsRef)).Aux)
}

func (h *Heap) HtKey(table, dataBase, stride, i uint32) value.Value {
	return h.ReadCellValue(table, int(dataBase+i*stride))
}

func (h *Heap) HtValue(table, dataBase, stride, i uint32) value.Value {
	return h.ReadCellValue(table, int(dataBase+i*stride+16))
}

// isCons reports whether a string cell is a cons node (vs a flat TagString).
func (h *Heap) IsCons(ref uint32) bool {
	return h.Mem.Cell(mem.Ref(ref)).Tag == value.TagConsString
}

// isSymbolKey reports whether a property entry's name ref is a symbol cell (a symbol-keyed property),
// which string enumeration (for-in / Object.keys / getOwnPropertyNames / spread) must skip.
func (h *Heap) IsSymbolKey(nameRef uint32) bool {
	return nameRef != 0 && h.Mem.Cell(mem.Ref(nameRef)).Tag == value.TagSymbol
}

// payloadIsDouble reports whether an 8-byte cell's payloads are raw f64 bits (value.ElemFmtDouble).
// This is the DOMAIN question: what the bits MEAN, not where they are. Callers constructing a
// value.Value out of a payload need this one; callers computing an address need stride8.
func (h *Heap) PayloadIsDouble(elemsRef uint32) bool {
	return h.ElemFmt(elemsRef)&value.ElemFmtDoubleBit != 0
}

// promiseObj rebuilds the promise OBJECT value from its internal cell (via the PromObjOff back-ref).
func (h *Heap) PromiseObj(promCell uint32) value.Value {
	return value.NewObject(h.ReadU32(promCell, value.PromObjOff))
}

// rawSlot reads the raw slot at index i — which may be a promoted KindElemDesc marker. Callers that
// must preserve promotion (growElements, the GC) use this; most want elemAt's dereferenced value.
// A packed cell reconstitutes the tagged Value from the payload: the kind is implied KindNumber.
func (h *Heap) RawSlot(elemsRef, i uint32) value.Value {
	// Clamp to cap, the choke point: `length > cap` is a legal state (a length extension does not
	// grow dense storage), and mem.ReadSlot is bounds-checked against the ARENA, never this CELL. An
	// arena-bounds check would not substitute: mem.Ref is uint32, so elemAddr's `i * ElemSlotSize`
	// WRAPS and a large index can land back inside the arena, where the caller would read a foreign
	// word as a slot kind and forge a cell ref. Hole is every caller's "not a dense element at this
	// index" answer; callers fall through to the named-entry path.
	if i >= h.ReadU32(elemsRef, value.ElemCapOff) {
		return value.Hole
	}
	if h.Stride8(elemsRef) {
		raw := h.Elem8(elemsRef, i)
		if h.PayloadIsDouble(elemsRef) {
			return value.Value{Kind: value.KindNumber, Payload: raw}
		}
		// ElemFmtInt32: the payload is a sign-extended int32, so it becomes a KindSmi.
		return value.Smi(int32(uint32(raw)))
	}
	return value.FromPair(h.Mem.ReadSlot(ElemAddr(elemsRef, i)))
}

// stride8 reports whether the elements cell stores 8-BYTE payloads rather than 16-byte slots. This
// is the ADDRESSING question, and it is the one every reader that computes an element's location
// is really asking.
//
// The 8-byte formats share the stride but not the payload domain (ElemFmtInt32 vs
// ElemFmtDouble), so a site that guesses is a cross-domain miscompile: f64 bits read as an integer
// or the reverse.
func (h *Heap) Stride8(elemsRef uint32) bool {
	return h.ElemFmt(elemsRef)&value.ElemFmtStrideBits != 0
}

func AdBucketOff(i uint32) int { return value.ADBucketsOff + int(i)*value.ADBucketSize }

// elemAddr is the absolute mem offset of element i within the elements cell at elemsRef.
func ElemAddr(elemsRef, i uint32) mem.Ref {
	return mem.Ref(elemsRef) + mem.CellHeaderSize + mem.Ref(value.ElemSlotsOff) + mem.Ref(i)*value.ElemSlotSize
}

// elemOff8 is the cell-body offset of PACKED element i (an 8-byte raw f64 payload). Note the +8
// base (value.ElemSlots8Off): it makes a packed payload share the 16-byte format's payload
// displacement so one lowered address computation serves both formats.
func ElemOff8(i uint32) int { return value.ElemSlots8Off + int(i)*value.ElemSlot8Size }

func FinRegRec(i uint32) int { return value.FRRecordsOff + int(i)*value.FRRecordSize }

func HtAlign8(n uint32) uint32 { return (n + 7) &^ 7 }

// htDataBase is the body offset of the data region given the bucket count (the buckets region of
// BucketCount u32s sits between the header and the 8-byte-aligned data region).
func HtDataBase(bucketCount uint32) uint32 { return HtAlign8(value.HTHeaderSize + bucketCount*4) }
