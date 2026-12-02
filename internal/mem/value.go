package mem

import (
	"encoding/binary"
	"unsafe"
)

// ReadUint64 loads a raw 64-bit word from an 8-byte-aligned memory offset.
// Used for zero-copy access to single-word fields (frame headers, payloads).
func (m *Memory) ReadUint64(off Ref) uint64 {
	return *(*uint64)(unsafe.Pointer(&m.mem[off]))
}

// WriteUint64 stores a raw 64-bit word at an 8-byte-aligned memory offset.
func (m *Memory) WriteUint64(off Ref, v uint64) {
	*(*uint64)(unsafe.Pointer(&m.mem[off])) = v
}

// ReadUint8 reads a raw byte at a memory offset (a u8 header field).
func (m *Memory) ReadUint8(off Ref) uint8 { return m.mem[off] }

// WriteUint8 stores a raw byte at a memory offset.
func (m *Memory) WriteUint8(off Ref, v uint8) { m.mem[off] = v }

// ReadUint32 reads a raw 32-bit word at a 4-byte-aligned memory offset (a u32 header field).
func (m *Memory) ReadUint32(off Ref) uint32 {
	return *(*uint32)(unsafe.Pointer(&m.mem[off]))
}

// WriteUint32 stores a raw 32-bit word at a 4-byte-aligned memory offset.
func (m *Memory) WriteUint32(off Ref, v uint32) {
	*(*uint32)(unsafe.Pointer(&m.mem[off])) = v
}

// ReadU32 / WriteU32 / ReadU64 access a little-endian scalar field at bodyOff within the cell at ref,
// addressing the backing directly — no Body slice, no Size load, just the one index bounds-check. These
// are the hot cell-field accessors (every property scan, prototype-chain step, and entry read goes
// through them); callers pass a constant in-cell offset, so the address is valid by construction — the
// same trust ReadUint64/ReadSlot already rely on. A field may be 4-byte- (not 8-byte-) aligned, which
// unaligned loads on the supported arches handle. The Ref stays stable across a grow; these re-index
// m.mem each call, so (like Body) they must not be cached across an Alloc.
func (m *Memory) ReadU32(ref Ref, bodyOff int) uint32 {
	return *(*uint32)(unsafe.Pointer(&m.mem[int(ref)+cellHeaderSize+bodyOff]))
}

func (m *Memory) WriteU32(ref Ref, bodyOff int, v uint32) {
	*(*uint32)(unsafe.Pointer(&m.mem[int(ref)+cellHeaderSize+bodyOff])) = v
}

func (m *Memory) ReadU64(ref Ref, bodyOff int) uint64 {
	return *(*uint64)(unsafe.Pointer(&m.mem[int(ref)+cellHeaderSize+bodyOff]))
}

// WriteU64 stores the u64 at ref's body offset — ReadU64's write sibling.
func (m *Memory) WriteU64(ref Ref, bodyOff int, v uint64) {
	*(*uint64)(unsafe.Pointer(&m.mem[int(ref)+cellHeaderSize+bodyOff])) = v
}

// SlotSize is the byte width of one register window slot: a two-word tagged value
// (word 0 a kind tag, word 1 a payload). It is fixed at 16 on every architecture
// because the slot is addressed as two contiguous uint64s — word 0 at +0, word 1 at
// +8 — by the register VM, the emulator, and native machine code alike. mem stays
// JS-agnostic: it knows the slot is two words, not what the words mean.
const SlotSize = 16

// ReadSlot loads a register slot (two contiguous 64-bit words) from an 8-byte-aligned
// offset. The value layer's Value is exactly this [2]uint64, so a caller bridges with
// value.Value(m.ReadSlot(off)).
func (m *Memory) ReadSlot(off Ref) [2]uint64 {
	return *(*[2]uint64)(unsafe.Pointer(&m.mem[off]))
}

// FrameSlot is ReadSlot of register i of the frame at frame, cheap enough to inline into a very large
// function (an interpreter loop).
func (m *Memory) FrameSlot(frame Ref, i int) [2]uint64 {
	return *(*[2]uint64)(unsafe.Pointer(&m.mem[int(frame)+frameHeaderSize+i*SlotSize]))
}

// WriteSlot stores a register slot (two contiguous 64-bit words) at an 8-byte-aligned
// offset.
func (m *Memory) WriteSlot(off Ref, v [2]uint64) {
	*(*[2]uint64)(unsafe.Pointer(&m.mem[off])) = v
}

// MoveSlots moves the n register slots of the frame at src to the frame at dst, leaving src's empty.
func (m *Memory) MoveSlots(dst, src Ref, n int) {
	from := m.mem[int(src)+frameHeaderSize : int(src)+frameHeaderSize+n*SlotSize]
	copy(m.mem[int(dst)+frameHeaderSize:], from)
	clear(from)
}

// SlotPtr is the register slot at an 8-byte-aligned offset, for a caller that reads and replaces it in
// one go. The pointer is only valid until the next Alloc that grows the backing.
func (m *Memory) SlotPtr(off Ref) *[2]uint64 {
	return (*[2]uint64)(unsafe.Pointer(&m.mem[off]))
}

// stringHeaderSize is the byte prefix of a string cell's body: a uint32 live
// length followed by a uint32 capacity. The content bytes follow.
const stringHeaderSize = 8

// CellHeaderSize and StringHeaderSize expose the heap-cell and string-body prefix
// sizes so code that addresses string bytes directly — a backend lowering string
// ops to load/store/memcopy — can compute field offsets from a Ref:
//
//	len     u32 at ref + CellHeaderSize
//	cap     u32 at ref + CellHeaderSize + 4
//	content    at ref + CellHeaderSize + StringHeaderSize
const (
	CellHeaderSize   = cellHeaderSize
	StringHeaderSize = stringHeaderSize
)

// AllocString allocates a heap cell holding the bytes of s and returns its Ref.
// The cell body is a growable buffer { uint32 len | uint32 cap | content[cap] }:
// len is the live byte count, cap the reserved content room; content[len:cap] is
// UNINITIALIZED spare (an append writes before any read — nothing reads spare).
// capBytes is the requested capacity, clamped up to len(s) so the content always
// fits; a caller that wants room for in-place growth (a builder) passes a larger
// capBytes, while cap == len marks a frozen, immutable string.
//
// mem stays value-kind-agnostic: tag is caller-defined (the layer above owns the
// "this cell is a string" meaning, which the collector needs to know the body has
// no outgoing Refs), and the min-capacity/sizing policy lives above this layer too.
//
// Returns ErrOutOfMemory if the cap would be exceeded; the Ref is stable, but any
// previously held Body/Bytes slice is invalidated if the alloc triggered a grow.
func (m *Memory) AllocString(tag uint8, s string, capBytes uint32) (Ref, error) {
	ref, err := m.AllocStringN(tag, uint32(len(s)), capBytes)
	if err != nil {
		return 0, err
	}
	copy(m.Body(ref)[stringHeaderSize:], s)
	return ref, nil
}

// AllocStringN allocates a string cell with the given live length and capacity,
// leaving the content UNINITIALIZED for the caller to fill — the form every string
// producer uses (AllocString's copy, a flatten's rope walk, a lowered concat's
// memcopies), so the body skips Alloc's zeroing memset entirely (AllocRaw; a
// string cell is ref-free, so the collector never reads the stale bytes, and no
// reader touches content past len). capBytes is clamped up to length so the
// content always fits, and the recorded cap is the logical value (not the
// possibly-larger physical body), so the cap == len frozen invariant stays exact.
func (m *Memory) AllocStringN(tag uint8, length, capBytes uint32) (Ref, error) {
	if capBytes < length {
		capBytes = length
	}
	ref, err := m.AllocRaw(tag, stringHeaderSize+capBytes)
	if err != nil {
		return 0, err
	}
	body := m.Body(ref)
	binary.LittleEndian.PutUint32(body[0:4], length)
	binary.LittleEndian.PutUint32(body[4:8], capBytes)
	return ref, nil
}

// AllocStringSlot is AllocString of a frozen string (cap == len) with one zeroed 8-byte word past its
// content, StringSlot, which the layer above keeps a value of the content in. Nothing marks the
// cell as having it: the layer above records that.
func (m *Memory) AllocStringSlot(tag uint8, s string) (Ref, error) {
	ref, err := m.AllocStringSlotN(tag, uint32(len(s)))
	if err != nil {
		return 0, err
	}
	copy(m.Body(ref)[stringHeaderSize:], s)
	return ref, nil
}

// AllocStringSlotN is AllocStringN of a frozen string of length bytes with a StringSlot, its content
// uninitialized.
func (m *Memory) AllocStringSlotN(tag uint8, length uint32) (Ref, error) {
	off := stringSlotOff(length)
	ref, err := m.AllocRaw(tag, uint32(off)+8)
	if err != nil {
		return 0, err
	}
	body := m.Body(ref)
	binary.LittleEndian.PutUint32(body[0:4], length)
	binary.LittleEndian.PutUint32(body[4:8], length)
	binary.LittleEndian.PutUint64(body[off:], 0)
	return ref, nil
}

func stringSlotOff(capBytes uint32) int { return stringHeaderSize + int(align8(uintptr(capBytes))) }

// StringSlot reads the slot word of a string cell made by AllocStringSlot.
func (m *Memory) StringSlot(ref Ref) uint64 {
	return m.ReadU64(ref, stringSlotOff(m.ReadU32(ref, 4)))
}

// SetStringSlot writes the slot word of a string cell made by AllocStringSlot.
func (m *Memory) SetStringSlot(ref Ref, v uint64) {
	m.WriteU64(ref, stringSlotOff(m.ReadU32(ref, 4)), v)
}

// ReadString returns the live content of the string cell at ref (its first len
// bytes), ignoring any spare capacity beyond it.
func (m *Memory) ReadString(ref Ref) string {
	// The null ref (0) is not a string cell — it stands for an absent/zeroed name (e.g. a lowered
	// property-read inline-cache guard dereferences a zeroed entry slot and compares its name). Read it
	// as the empty string, matching the native tier's absolute-addressed byte compare (which reads the
	// zeroed length region). Body(0) would instead compute mem[8:0] and panic.
	if ref == 0 {
		return ""
	}
	body := m.Body(ref)
	n := binary.LittleEndian.Uint32(body[0:4])
	return string(body[stringHeaderSize : stringHeaderSize+n])
}

// ViewString returns the live content of the string cell at ref WITHOUT copying: the returned
// string aliases the heap and is invalidated by any Alloc (grow) or Sweep. Use only for an
// immediate, allocation-free scan (length count, unit walk, byte compare); anything that escapes
// or outlives the next allocation must use ReadString.
func (m *Memory) ViewString(ref Ref) string {
	if ref == 0 {
		return ""
	}
	body := m.Body(ref)
	n := binary.LittleEndian.Uint32(body[0:4])
	if n == 0 {
		return ""
	}
	return unsafe.String(&body[stringHeaderSize], n)
}

// StringBytes is the live content of the string cell at ref, aliasing the heap as ViewString does.
func (m *Memory) StringBytes(ref Ref) []byte {
	if ref == 0 {
		return nil
	}
	body := m.Body(ref)
	n := binary.LittleEndian.Uint32(body[0:4])
	return body[stringHeaderSize : stringHeaderSize+n : stringHeaderSize+n]
}

// Fixed reports whether the backing never moves: the arena grows inside one reservation, so the
// memory a cell holds keeps its address while the cell lives, and the system may read or write it
// while an operation the program started runs.
func (m *Memory) Fixed() bool { return m.reserve != nil }

// Bytes returns the current backing slice. Callers can address any location as
// base[ref+fieldOffset] for zero-copy reads and writes.
//
// The returned slice must be reloaded after any Alloc call: a grow reallocates the
// backing and changes the slice header. Caching Bytes() across a SERVICE_* exit
// (which may Alloc) is the one forbidden move.
func (m *Memory) Bytes() []byte { return m.mem }
