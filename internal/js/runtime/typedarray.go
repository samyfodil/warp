package runtime

// TypedArray / ArrayBuffer subsystem (the 12 element views over an inline-byte ArrayBuffer).
//
// An ArrayBuffer cell (ObjInternalOff -> TagArrayBuffer) holds the raw bytes inline (a GC leaf); a
// TypedArray cell (TagTypedArray) is a {byteOffset, length, bufferObjRef, kind, flags} view. Resizable
// buffers reserve maxByteLength inline up front; length-tracking views and DataViews derive their
// length live (taLength/dvByteLength). A SharedArrayBuffer reuses the cell with the ABShared flag but
// keeps its bytes in a process-global off-arena store named by handle (sabstore.go), so another agent
// can hold them and this VM's sweep never frees them. abData/abByteLen are the seam.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// taCodec is the per-element-kind metadata: the constructor name (also the @@toStringTag), the byte
// width, and whether elements are BigInts (which take ToBigInt rather than ToNumber on store).
type taCodec struct {
	name   string
	width  uint32
	bigint bool
}

var taCodecs = [value.TAKindCount]taCodec{
	value.TAInt8:         {"Int8Array", 1, false},
	value.TAUint8:        {"Uint8Array", 1, false},
	value.TAUint8Clamped: {"Uint8ClampedArray", 1, false},
	value.TAInt16:        {"Int16Array", 2, false},
	value.TAUint16:       {"Uint16Array", 2, false},
	value.TAInt32:        {"Int32Array", 4, false},
	value.TAUint32:       {"Uint32Array", 4, false},
	value.TAFloat32:      {"Float32Array", 4, false},
	value.TAFloat64:      {"Float64Array", 8, false},
	value.TAFloat16:      {"Float16Array", 2, false},
	value.TABigInt64:     {"BigInt64Array", 8, true},
	value.TABigUint64:    {"BigUint64Array", 8, true},
}

// A non-shared ArrayBuffer keeps its bytes inline in its arena cell; a SharedArrayBuffer keeps them in
// the off-arena store (sabstore.go). These three helpers are the only code that knows the difference:
// abData is the sole reader of ABDataOff, and abByteLen / abSetByteLen the sole accessors of
// ABByteLenOff, which is dead for a shared buffer (its byteLength is an atomic in the store). Enforced
// by TestABDataOffHasExactlyOneReader.

// abData returns the buffer's live data window, based at byte 0 (the inline arm runs to the end of the
// arena, the shared arm to the store's capacity). Never cache it across an Alloc or user-code call.
func (vm *VM) abData(abCell uint32) []byte {
	flags := vm.readU32(abCell, value.ABFlagsOff)
	if flags&value.ABShared != 0 {
		return vm.sabStoreOf(abCell).bytes()
	}
	if flags&value.ABExternal != 0 {
		return vm.extBytes(abCell)
	}
	return vm.mem.Bytes()[int(abCell)+mem.CellHeaderSize+value.ABDataOff:]
}

// abByteLen is the buffer's CURRENT byteLength.
func (vm *VM) abByteLen(abCell uint32) uint32 {
	if vm.readU32(abCell, value.ABFlagsOff)&(value.ABShared|value.ABExternal) == value.ABShared {
		return vm.sabStoreOf(abCell).byteLen.Load()
	}
	return vm.readU32(abCell, value.ABByteLenOff)
}

// abSetByteLen publishes a new byteLength (resize / grow / detach). For a shared buffer this is a
// store visible to every agent holding the handle.
func (vm *VM) abSetByteLen(abCell, n uint32) {
	if vm.readU32(abCell, value.ABFlagsOff)&(value.ABShared|value.ABExternal) == value.ABShared {
		vm.sabStoreOf(abCell).byteLen.Store(n)
		return
	}
	vm.writeU32(abCell, value.ABByteLenOff, n)
}

// typedArrayParts returns the TagTypedArray internal cell of objRef, or 0 if it is not a typed array.
func (vm *VM) typedArrayParts(objRef uint32) uint32 {
	if cell := vm.objInternal(objRef); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagTypedArray {
		return cell
	}
	return 0
}

// arrayBufferParts returns the TagArrayBuffer internal cell of objRef, or 0 if it is not an ArrayBuffer.
func (vm *VM) arrayBufferParts(objRef uint32) uint32 {
	if cell := vm.objInternal(objRef); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagArrayBuffer {
		return cell
	}
	return 0
}

// taLength computes the view's current element count: derived live for a length-tracking view, 0 for
// a fixed-length view that a shrink took out of bounds or for a detached buffer.
func (vm *VM) taLength(taCell uint32) uint32 {
	ab, detached := vm.taBufferCell(taCell)
	if detached {
		return 0
	}
	off := vm.readU32(taCell, value.TAOffsetOff)
	bufLen := vm.abByteLen(ab)
	width := taCodecs[vm.readU32(taCell, value.TAKindOff)].width
	if vm.readU32(taCell, value.TAFlagsOff)&value.TALengthTracking != 0 {
		if off > bufLen {
			return 0
		}
		return (bufLen - off) / width
	}
	stored := vm.readU32(taCell, value.TALengthOff)
	if off+stored*width > bufLen {
		return 0 // out of bounds: the resizable buffer shrank below this fixed-length view
	}
	return stored
}

// taOutOfBounds reports whether the view no longer fits its (possibly shrunk) backing buffer — distinct
// from a legitimately-empty view, which has length 0 but is in bounds. byteOffset reports 0 when true.
func (vm *VM) taOutOfBounds(taCell uint32) bool {
	ab, detached := vm.taBufferCell(taCell)
	if detached {
		return true
	}
	off := vm.readU32(taCell, value.TAOffsetOff)
	bufLen := vm.abByteLen(ab)
	if vm.readU32(taCell, value.TAFlagsOff)&value.TALengthTracking != 0 {
		return off > bufLen
	}
	width := taCodecs[vm.readU32(taCell, value.TAKindOff)].width
	return off+vm.readU32(taCell, value.TALengthOff)*width > bufLen
}

// taBufferCell returns the view's backing ArrayBuffer cell and whether it is detached.
func (vm *VM) taBufferCell(taCell uint32) (abCell uint32, detached bool) {
	abCell = vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	if abCell == 0 {
		return 0, true
	}
	return abCell, vm.readU32(abCell, value.ABFlagsOff)&value.ABDetached != 0
}

// taDetached reports whether the view's backing buffer has been detached (or is somehow gone).
func (vm *VM) taDetached(taCell uint32) bool {
	ab := vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	return ab == 0 || vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0
}

// taImmutableIndex reports whether a [[Set]] of element idx fails because the view is immutable: the
// index is valid (an invalid one is a silent success either way) and the buffer cannot be written.
func (vm *VM) taImmutableIndex(taCell, idx uint32) bool {
	return vm.taImmutable(taCell) && !vm.taDetached(taCell) && idx < vm.taLength(taCell)
}

// taElemBytes returns the live byte slice of element idx (caller guarantees in-bounds + not detached).
// Reloaded from the buffer each call — never cache across an Alloc/user-code call.
func (vm *VM) taElemBytes(taCell, idx, width uint32) []byte {
	ab := vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	off := int(vm.readU32(taCell, value.TAOffsetOff)) + int(idx)*int(width)
	return vm.abData(ab)[off : off+int(width)]
}

// pollCopy is the interrupt check of a typed-array loop over n elements done in one copy or scan: as the
// element loop it replaces (pollBlockAt), one past the first block reads the interrupt word.
func (vm *VM) pollCopy(n int64) error {
	if n <= pollBlock {
		return nil
	}
	return vm.pollSlow()
}

// bulkPollBytes is how many bytes a Go-side clear or copy of a buffer works through between reads of
// the interrupt word: zeroing a 160 MB store takes hundreds of milliseconds on a slow machine.
const bulkPollBytes = 1 << 20

// copyPolled is copy(d, s) for a typed-array byte transfer that reads the interrupt word between
// chunks. Within one store d starts after s when its capacity is smaller; the chunks then run from the
// end, so an overlapping copy reads every source byte before it overwrites it, as a memmove does.
func (vm *VM) copyPolled(d, s []byte) error {
	n := min(len(d), len(s))
	if n <= bulkPollBytes {
		copy(d, s)
		return nil
	}
	if cap(d) < cap(s) {
		for hi := n; hi > 0; hi -= bulkPollBytes {
			if hi < n {
				if err := vm.pollSlow(); err != nil {
					return err
				}
			}
			lo := max(hi-bulkPollBytes, 0)
			copy(d[lo:hi], s[lo:hi])
		}
		return nil
	}
	for lo := 0; lo < n; lo += bulkPollBytes {
		if lo > 0 {
			if err := vm.pollSlow(); err != nil {
				return err
			}
		}
		hi := min(lo+bulkPollBytes, n)
		copy(d[lo:hi], s[lo:hi])
	}
	return nil
}

// taRangeBytes is taElemBytes for elements [idx, idx+n).
func (vm *VM) taRangeBytes(taCell, idx, n uint32) []byte {
	width := taCodecs[vm.readU32(taCell, value.TAKindOff)].width
	ab := vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	off := int(vm.readU32(taCell, value.TAOffsetOff)) + int(idx)*int(width)
	return vm.abData(ab)[off : off+int(n)*int(width)]
}

// taIndexOfByte is indexOf over a typed array of bytes (Int8, Uint8, Uint8Clamped), searched from
// start below length and the view's live length: the index or -1, and false for another element type,
// which the generic loop answers.
func (vm *VM) taIndexOfByte(ta uint32, target value.Value, start, length int64) (int64, bool) {
	kind := vm.readU32(ta, value.TAKindOff)
	if kind != value.TAInt8 && kind != value.TAUint8 && kind != value.TAUint8Clamped {
		return 0, false
	}
	if vm.taOutOfBounds(ta) || !target.IsNumber() {
		return -1, true
	}
	end := min(length, int64(vm.taLength(ta)))
	lo, hi := 0.0, 255.0
	if kind == value.TAInt8 {
		lo, hi = -128, 127
	}
	f := target.Number()
	if start >= end || f != math.Trunc(f) || f < lo || f > hi {
		return -1, true
	}
	if vm.pollCopy(end-start) != nil {
		return 0, false // the generic loop reports the interrupt
	}
	if i := bytes.IndexByte(vm.taRangeBytes(ta, uint32(start), uint32(end-start)), byte(int64(f))); i >= 0 {
		return start + int64(i), true
	}
	return -1, true
}

// typedArrayGet reads element idx as a JS Number (or BigInt). idx must be < length and not detached.
// Typed-array elements are stored in native byte order (little-endian on the only target, amd64).
func (vm *VM) typedArrayGet(taCell, idx uint32) (value.Value, error) {
	kind := vm.readU32(taCell, value.TAKindOff)
	width := taCodecs[kind].width
	return vm.decodeElem(kind, readBits(vm.taElemBytes(taCell, idx, width), width, true))
}

// taGetLive is the integer-indexed [[Get]] used while iterating (map/filter/...): it re-reads the
// current length so a callback that shrinks the buffer makes later indices read undefined.
func (vm *VM) taGetLive(taCell, idx uint32) (value.Value, error) {
	if idx >= vm.taLength(taCell) {
		return value.Undefined, nil
	}
	return vm.typedArrayGet(taCell, idx)
}

// readBits assembles the low `width` bytes of b into a uint64 using the given byte order.
func readBits(b []byte, width uint32, littleEndian bool) uint64 {
	switch width {
	case 1:
		return uint64(b[0])
	case 2:
		if littleEndian {
			return uint64(binary.LittleEndian.Uint16(b))
		}
		return uint64(binary.BigEndian.Uint16(b))
	case 4:
		if littleEndian {
			return uint64(binary.LittleEndian.Uint32(b))
		}
		return uint64(binary.BigEndian.Uint32(b))
	default: // 8
		if littleEndian {
			return binary.LittleEndian.Uint64(b)
		}
		return binary.BigEndian.Uint64(b)
	}
}

// writeBits stores the low `width` bytes of bits into b using the given byte order.
func writeBits(b []byte, width uint32, littleEndian bool, bits uint64) {
	switch width {
	case 1:
		b[0] = byte(bits)
	case 2:
		if littleEndian {
			binary.LittleEndian.PutUint16(b, uint16(bits))
		} else {
			binary.BigEndian.PutUint16(b, uint16(bits))
		}
	case 4:
		if littleEndian {
			binary.LittleEndian.PutUint32(b, uint32(bits))
		} else {
			binary.BigEndian.PutUint32(b, uint32(bits))
		}
	default: // 8
		if littleEndian {
			binary.LittleEndian.PutUint64(b, bits)
		} else {
			binary.BigEndian.PutUint64(b, bits)
		}
	}
}

// Go has no float16, so Float16Array / DataView.{get,set}Float16 carry their own conversions. Values
// are stored as the raw 16 bits (sign:1, exp:5 bias-15, mantissa:10) via the width-2 readBits/writeBits.

// float16ToFloat64 decodes binary16 bits to a JS Number (NaN payloads collapse to a plain NaN).
func float16ToFloat64(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1.0
	}
	exp := int(h>>10) & 0x1f
	mant := int(h & 0x3ff)
	switch exp {
	case 0: // subnormal (mant==0 → ±0): mant * 2^-24
		return sign * math.Ldexp(float64(mant), -24)
	case 0x1f: // inf / NaN
		if mant == 0 {
			return sign * math.Inf(1)
		}
		return math.NaN()
	default: // normal: (1024+mant) * 2^(exp-25)
		return sign * math.Ldexp(float64(mant|0x400), exp-25)
	}
}

// float64ToFloat16 rounds f to binary16, ties-to-even, and returns its 16 bits. Overflow gives ±Inf,
// tiny magnitudes ±0, NaN a canonical quiet NaN. The right shift folds normal carries into the
// exponent field and lets a subnormal round-up land exactly on the smallest normal (0x0400).
func float64ToFloat16(f float64) uint16 {
	if math.IsNaN(f) {
		return 0x7e00
	}
	bits := math.Float64bits(f)
	sign := uint16(bits>>48) & 0x8000
	if math.IsInf(f, 0) {
		return sign | 0x7c00
	}
	exp := int((bits>>52)&0x7ff) - 1023
	if exp == -1023 { // ±0 or an f64-subnormal: magnitude << 2^-25, rounds to ±0
		return sign
	}
	if exp >= 16 { // |f| >= 2^16 > max half (65504) → infinity
		return sign | 0x7c00
	}
	sig := (bits & ((uint64(1) << 52) - 1)) | (uint64(1) << 52) // 53-bit significand
	var mag uint16
	if exp >= -14 { // normal half: keep 11 significant bits; carries fold into the exponent field
		mag = uint16(int(roundShiftRNE(sig, 42)) + (exp+14)*1024)
	} else { // subnormal half: round to a multiple of 2^-24 (0 … 1024, where 1024 == smallest normal)
		mag = uint16(roundShiftRNE(sig, uint(28-exp)))
	}
	if mag >= 0x7c00 { // rounded up past the largest finite half → infinity
		return sign | 0x7c00
	}
	return sign | mag
}

// roundShiftRNE returns x >> n with round-to-nearest, ties-to-even on the discarded low n bits.
func roundShiftRNE(x uint64, n uint) uint64 {
	if n == 0 {
		return x
	}
	if n >= 64 {
		return 0
	}
	keep := x >> n
	rem := x & ((uint64(1) << n) - 1)
	half := uint64(1) << (n - 1)
	if rem > half || (rem == half && keep&1 == 1) {
		keep++
	}
	return keep
}

// decodeElem interprets the assembled bits of an element of `kind` as a JS Number (or BigInt).
func (vm *VM) decodeElem(kind uint32, bits uint64) (value.Value, error) {
	switch kind {
	case value.TAInt8:
		return value.Number(float64(int8(uint8(bits)))), nil
	case value.TAUint8, value.TAUint8Clamped:
		return value.Number(float64(uint8(bits))), nil
	case value.TAInt16:
		return value.Number(float64(int16(uint16(bits)))), nil
	case value.TAUint16:
		return value.Number(float64(uint16(bits))), nil
	case value.TAInt32:
		return value.Number(float64(int32(uint32(bits)))), nil
	case value.TAUint32:
		return value.Number(float64(uint32(bits))), nil
	case value.TAFloat32:
		return value.Number(float64(math.Float32frombits(uint32(bits)))), nil
	case value.TAFloat64:
		return value.Number(math.Float64frombits(bits)), nil
	case value.TAFloat16:
		return value.Number(float16ToFloat64(uint16(bits))), nil
	case value.TABigInt64:
		return vm.newBigInt(big.NewInt(int64(bits)))
	case value.TABigUint64:
		return vm.newBigInt(new(big.Int).SetUint64(bits))
	}
	return value.Undefined, nil
}

// typedArraySet stores v into element idx. Per spec it converts the value FIRST (which may run user
// code via valueOf/@@toPrimitive — possibly detaching or reallocating the buffer), then re-checks
// bounds/detachment before writing. An out-of-bounds or detached target is a silent no-op (never a
// throw, never a stored property).
func (vm *VM) typedArraySet(taCell, idx uint32, v value.Value) error {
	kind := vm.readU32(taCell, value.TAKindOff)
	c := taCodecs[kind]
	var bits uint64
	if c.bigint {
		bv, err := vm.toBigIntElement(v) // throws TypeError for a non-BigInt (incl. a plain Number)
		if err != nil {
			return err
		}
		bits = bigIntLow64(vm.bigIntOf(bv))
	} else {
		f, err := vm.toNumberErr(v) // throws TypeError for a BigInt
		if err != nil {
			return err
		}
		bits = taEncode(kind, f)
	}
	if idx >= vm.taLength(taCell) || vm.taDetached(taCell) || vm.taImmutable(taCell) {
		return nil // an immutable buffer's bytes never change: the caller's [[Set]] reports false
	}
	writeBits(vm.taElemBytes(taCell, idx, c.width), c.width, true, bits)
	return nil
}

// typedArraySetNum stores a number-keyed assignment ta[f] = v. A valid index stores; any other number
// (negative, fractional, out of range) still converts v — running its valueOf side effects per spec —
// then no-ops (forced by an out-of-bounds index). A number key never creates an ordinary property.
func (vm *VM) typedArraySetNum(taCell uint32, f float64, v value.Value) error {
	idx, ok := canonicalIndexNumber(f)
	if !ok {
		idx = vm.taLength(taCell) // not a valid index: convert (side effects) then no-op
	}
	return vm.typedArraySet(taCell, idx, v)
}

// taEncode applies the ECMAScript numeric conversion for a non-BigInt element kind and returns the
// raw bits to store in the element's low `width` bytes.
func taEncode(kind uint32, f float64) uint64 {
	switch kind {
	case value.TAFloat64:
		if f != f {
			return value.Number(f).Payload // V8 writes its one NaN; Go's math.NaN() has another payload
		}
		return math.Float64bits(f)
	case value.TAFloat32:
		return uint64(math.Float32bits(float32(f)))
	case value.TAFloat16:
		return uint64(float64ToFloat16(f))
	case value.TAUint8Clamped:
		return uint64(toUint8Clamp(f))
	case value.TAInt8, value.TAUint8:
		return toUintN(f, 8)
	case value.TAInt16, value.TAUint16:
		return toUintN(f, 16)
	case value.TAInt32, value.TAUint32:
		return toUintN(f, 32)
	}
	return 0
}

// toUintN implements ECMAScript ToInt{8,16,32}/ToUint{8,16,32} modular reduction: NaN/±Inf/±0 -> 0,
// else truncate toward zero and reduce modulo 2^bits into [0, 2^bits). The signed kinds store the same
// low bits (two's complement), recovered on read by the int8/int16/int32 cast.
func toUintN(f float64, bits uint) uint64 {
	if math.IsNaN(f) || math.IsInf(f, 0) || f == 0 {
		return 0
	}
	f = math.Trunc(f)
	m := math.Ldexp(1, int(bits)) // 2^bits, exact for bits<=32; math.Mod is exact for integer f
	f = math.Mod(f, m)
	if f < 0 {
		f += m
	}
	return uint64(f)
}

// toUint8Clamp implements ECMAScript ToUint8Clamp: NaN/<=0 -> 0, >=255 -> 255, else round half to even.
func toUint8Clamp(f float64) uint8 {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	if f >= 255 {
		return 255
	}
	return uint8(math.RoundToEven(f))
}

// toBigIntElement is the abstract ToBigInt (BigInt typed-array stores, Atomics, BigInt.asIntN/asUintN):
// ToPrimitive(v, number) first, then a Number primitive throws a TypeError (unlike the lenient BigInt()
// constructor), while BigInt/Boolean/String coerce normally.
func (vm *VM) toBigIntElement(v value.Value) (value.Value, error) {
	prim, err := vm.toPrimitiveErr(v, hintNumber)
	if err != nil {
		return value.Undefined, err
	}
	if prim.IsNumber() {
		return value.Undefined, vm.throwType("Cannot convert " + vm.bigIntSource(prim) + " to a BigInt")
	}
	return vm.toBigInt(prim)
}

// bigIntLow64 reduces z modulo 2^64 into [0, 2^64) and returns its low 64 bits — the value stored for
// both BigInt64 (read back via int64) and BigUint64 (read back via uint64) elements.
func bigIntLow64(z *big.Int) uint64 {
	m := new(big.Int).Lsh(big.NewInt(1), 64)
	return new(big.Int).Mod(z, m).Uint64()
}

// canonicalNumericIndex reports whether s is a CanonicalNumericIndexString — "-0", or any string that
// round-trips through ToString(ToNumber(s)). Such a key on a typed array is handled by the integer-
// indexed exotic (a valid in-bounds index reads/writes the byte store; everything else is undefined /
// a no-op) and never becomes an ordinary property. Returns the numeric value too.
func canonicalNumericIndex(s string) (float64, bool) {
	if s == "-0" {
		return math.Copysign(0, -1), true
	}
	// Number::toString writes a digit, a minus sign, "Infinity" or "NaN" first.
	if s == "" || !(s[0] >= '0' && s[0] <= '9' || s[0] == '-' || s[0] == 'I' || s[0] == 'N') {
		return 0, false
	}
	f := value.ParseNumber(s)
	if value.NumberToString(f) == s {
		return f, true
	}
	return 0, false
}

// allocArrayBufferCell allocates a zeroed TagArrayBuffer cell. A resizable buffer reserves
// maxByteLength bytes up front (mem cells are fixed-size; resize only moves byteLength).
//
// shared splits the two byte homes: a SharedArrayBuffer's cell is header-only and its bytes come from
// the off-arena registry, adopted here (sabstore.go).
func (vm *VM) allocArrayBufferCell(byteLength, maxByteLength uint32, resizable, shared bool) (uint32, error) {
	flags := uint32(0)
	if resizable {
		flags = value.ABResizable
	}
	if shared {
		cell, err := vm.mem.Alloc(value.TagArrayBuffer, value.ABSharedSize)
		if err != nil {
			return 0, err
		}
		c := uint32(cell)
		h, s := sabAlloc(byteLength, maxByteLength, resizable)
		vm.sabAdoptCreated(h, s) // sabAlloc already took the reference; this VM now owns it
		vm.writeU32(c, value.ABFlagsOff, flags|value.ABShared)
		vm.writeU32(c, value.ABMaxByteLenOff, maxByteLength)
		vm.writeU32(c, value.ABHandleOff, h) // must precede any abByteLen/abData on this cell
		return c, nil
	}
	reserve := byteLength
	if resizable {
		reserve = maxByteLength
	}
	cell, err := vm.allocABStore(value.ABHeaderSize + reserve)
	if err != nil {
		return 0, err
	}
	c := uint32(cell)
	vm.writeU32(c, value.ABFlagsOff, flags)
	vm.writeU32(c, value.ABMaxByteLenOff, maxByteLength)
	vm.abSetByteLen(c, byteLength) // bytes zeroed by Alloc
	return c, nil
}

// allocABStore is mem.Alloc of a TagArrayBuffer cell of body bytes. A large one is cleared in chunks
// that read the interrupt word between them; an interrupt leaves the cell, its header zeroed, as garbage.
func (vm *VM) allocABStore(body uint32) (mem.Ref, error) {
	if body <= bulkPollBytes {
		return vm.mem.Alloc(value.TagArrayBuffer, body)
	}
	cell, err := vm.mem.AllocRaw(value.TagArrayBuffer, body)
	if err != nil {
		return 0, err
	}
	b := vm.mem.Body(cell)
	clear(b[:value.ABHeaderSize])
	for lo := int(value.ABHeaderSize); lo < len(b); lo += bulkPollBytes {
		if lo > int(value.ABHeaderSize) {
			if err := vm.pollSlow(); err != nil {
				return 0, err
			}
		}
		clear(b[lo:min(lo+bulkPollBytes, len(b))])
	}
	return cell, nil
}

// newArrayBuffer builds a fresh non-resizable ArrayBuffer object of byteLength bytes.
func (vm *VM) newArrayBuffer(byteLength uint32) (value.Value, error) {
	return vm.newArrayBufferEx(byteLength, byteLength, false)
}

// newArrayBufferEx builds a fresh ArrayBuffer object (proto = %ArrayBuffer.prototype%), resizable or not.
func (vm *VM) newArrayBufferEx(byteLength, maxByteLength uint32, resizable bool) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayBufferProto)
	cell, err := vm.allocArrayBufferCell(byteLength, maxByteLength, resizable, false)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(obj.Ref(), cell)
	return obj, nil
}

func hostArrayBufferCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // NewTarget undefined → called without `new`
		return value.Undefined, vm.throwType("Constructor ArrayBuffer requires 'new'")
	}
	n, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Invalid array buffer length"))
	if err != nil {
		return value.Undefined, err
	}
	// Optional second argument: an options bag { maxByteLength } makes the buffer resizable.
	maxLen, resizable := n, false
	if opts := arg(args, 1); opts.IsObjectLike() {
		mblV, err := vm.getMember(opts.Ref(), "maxByteLength")
		if err != nil {
			return value.Undefined, err
		}
		if mblV != value.Undefined {
			m, err := vm.toIndexOr(mblV, vm.rangeFail("Invalid array buffer max length"))
			if err != nil {
				return value.Undefined, err
			}
			if n > m { // step 3.a — the ONLY throw that precedes OrdinaryCreateFromConstructor
				return value.Undefined, vm.throwRange("Invalid array buffer max length")
			}
			maxLen, resizable = m, true
		}
	}
	// AllocateArrayBuffer orders the byteLength > maxByteLength RangeError (step 3.a) BEFORE
	// OrdinaryCreateFromConstructor (step 4), so a throwing newTarget.prototype getter must not be
	// observed on an over-long resizable buffer. That means this constructor makes its own `this`
	// (FuncFlagSelfThis) — construct() would otherwise have read .prototype before we ran at all.
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayBufferProto)
	p, err := vm.protoFromNewTarget(vm.hostNewTarget, func(rf realmFields) uint32 { return rf.arrayBufferProto })
	if err != nil {
		return value.Undefined, err
	}
	if p != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, p)
	}
	// A length past our 32-bit backing limit is an ALLOCATION failure, which the spec orders after
	// step 4 — `Reflect.construct(ArrayBuffer, [7 PiB], newTarget)` must surface the prototype
	// getter's throw, not a RangeError raised before the getter ever ran.
	if n > int64(math.MaxUint32) || maxLen > int64(math.MaxUint32) {
		return value.Undefined, vm.abAllocFailed(nil)
	}
	cell, err := vm.allocArrayBufferCell(uint32(n), uint32(maxLen), resizable, false)
	if err != nil {
		return value.Undefined, vm.abAllocFailed(err)
	}
	vm.setObjInternal(obj.Ref(), cell)
	return obj, nil
}

// A SharedArrayBuffer reuses the TagArrayBuffer cell with the ABShared flag; it is never detachable and
// a growable one only grows, so a fixed-length view over it never goes out of bounds. Its bytes and
// byteLength live in the process-global store (sabstore.go) because grow() must be visible to every
// agent; the cell keeps the handle and the immutable maxByteLength.

func hostSharedArrayBufferCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // NewTarget undefined → called without `new`
		return value.Undefined, vm.throwType("Constructor SharedArrayBuffer requires 'new'")
	}
	n, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Invalid array buffer length"))
	if err != nil {
		return value.Undefined, err
	}
	maxLen, growable := n, false
	if opts := arg(args, 1); opts.IsObjectLike() {
		mblV, err := vm.getMember(opts.Ref(), "maxByteLength")
		if err != nil {
			return value.Undefined, err
		}
		if mblV != value.Undefined {
			m, err := vm.toIndexOr(mblV, vm.rangeFail("Invalid array buffer max length"))
			if err != nil {
				return value.Undefined, err
			}
			if n > m { // the ONLY throw that precedes OrdinaryCreateFromConstructor
				return value.Undefined, vm.throwRange("Invalid array buffer max length")
			}
			maxLen, growable = m, true
		}
	}
	// Same ordering as ArrayBuffer: the RangeError precedes OrdinaryCreateFromConstructor, so this
	// constructor makes its own `this` rather than letting construct() read .prototype first.
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.sharedArrayBufferProto)
	p, err := vm.protoFromNewTarget(vm.hostNewTarget, func(rf realmFields) uint32 { return rf.sharedArrayBufferProto })
	if err != nil {
		return value.Undefined, err
	}
	if p != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, p)
	}
	if n > int64(math.MaxUint32) || maxLen > int64(math.MaxUint32) { // allocation failure — after step 4
		return value.Undefined, vm.abAllocFailed(nil)
	}
	cell, err := vm.allocArrayBufferCell(uint32(n), uint32(maxLen), growable, true)
	if err != nil {
		return value.Undefined, vm.abAllocFailed(err)
	}
	vm.setObjInternal(obj.Ref(), cell)
	return obj, nil
}

func hostSABbyteLength(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisSharedArrayBuffer(this, "get SharedArrayBuffer.prototype.byteLength")
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(float64(vm.abByteLen(ab))), nil
}

func hostSABgrowable(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisSharedArrayBuffer(this, "get SharedArrayBuffer.prototype.growable")
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0), nil
}

func hostSABmaxByteLength(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ab, err := vm.thisSharedArrayBuffer(this, "get SharedArrayBuffer.prototype.maxByteLength")
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0 {
		return value.Number(float64(vm.readU32(ab, value.ABMaxByteLenOff))), nil
	}
	return value.Number(float64(vm.abByteLen(ab))), nil
}

// hostSABgrow is SharedArrayBuffer.prototype.grow(newLength): monotonic — newLength must be in
// [byteLength, maxByteLength]. The grown region is already zero (a SAB never shrinks, and no view can
// write past the current byteLength), so no zeroing is needed.
func hostSABgrow(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ab, err := vm.thisSharedArrayBuffer(this, "SharedArrayBuffer.prototype.grow")
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABResizable == 0 {
		return value.Undefined, vm.throwType("SharedArrayBuffer.prototype.grow called on a non-growable buffer")
	}
	n, err := vm.toIndex(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if n > int64(vm.readU32(ab, value.ABMaxByteLenOff)) || n < int64(vm.abByteLen(ab)) {
		return value.Undefined, vm.throwRange("SharedArrayBuffer.prototype.grow newLength is out of range")
	}
	vm.abSetByteLen(ab, uint32(n))
	return value.Undefined, nil
}

// hostSABslice is SharedArrayBuffer.prototype.slice(start, end): copies [start, end) into a fresh
// (non-growable) SharedArrayBuffer.
func hostSABslice(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ab, err := vm.thisSharedArrayBuffer(this, "SharedArrayBuffer.prototype.slice")
	if err != nil {
		return value.Undefined, err
	}
	length := int64(vm.abByteLen(ab))
	first, err := vm.relativeIndex(arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	final, err := vm.relativeIndex(arg(args, 1), length, length)
	if err != nil {
		return value.Undefined, err
	}
	newLen := final - first
	if newLen < 0 {
		newLen = 0
	}
	// The result comes from SpeciesConstructor(O, %SharedArrayBuffer%) then ? Construct(ctor, «newLen»).
	defaultCtor, derr := vm.readGlobalResolved("SharedArrayBuffer")
	if derr != nil {
		return value.Undefined, derr
	}
	ctor, serr := vm.speciesConstructor(this, defaultCtor)
	if serr != nil {
		return value.Undefined, serr
	}
	out, cerr := vm.construct(ctor, []value.Value{value.Number(float64(newLen))}, ctor)
	if cerr != nil {
		return value.Undefined, cerr
	}
	dstCell := uint32(0)
	if out.IsObjectLike() {
		dstCell = vm.arrayBufferParts(out.Ref())
	}
	if dstCell == 0 {
		return value.Undefined, vm.throwType("SharedArrayBuffer slice: species constructor did not return an ArrayBuffer")
	}
	switch {
	case vm.readU32(dstCell, value.ABFlagsOff)&value.ABShared == 0:
		return value.Undefined, vm.throwType("SharedArrayBuffer slice: species constructor did not return a SharedArrayBuffer")
	case out.Ref() == this.Ref():
		return value.Undefined, vm.throwType("SharedArrayBuffer slice: species constructor returned the source buffer")
	case int64(vm.abByteLen(dstCell)) < newLen:
		return value.Undefined, vm.throwType("SharedArrayBuffer slice: species constructor returned a too-small SharedArrayBuffer")
	}
	srcCell := vm.arrayBufferParts(this.Ref()) // re-read: the alloc may have moved the backing slice
	src, dst := vm.abData(srcCell), vm.abData(dstCell)
	copy(dst[:newLen], src[first:first+newLen])
	return out, nil
}

// newSharedArrayBuffer builds a fresh SharedArrayBuffer object (proto = %SharedArrayBuffer.prototype%).
func (vm *VM) newSharedArrayBuffer(byteLength, maxByteLength uint32, growable bool) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.sharedArrayBufferProto)
	cell, err := vm.allocArrayBufferCell(byteLength, maxByteLength, growable, true)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(obj.Ref(), cell)
	return obj, nil
}

// SharedArrayBufferHandle returns the off-arena store handle behind v when v is a SharedArrayBuffer
// (false otherwise). The handle is the one form of the buffer that may cross an agent boundary: it is
// process-global and never recycled (sabstore.go), while a Ref is arena-relative. The sender must keep
// its own reference alive until the receiver has adopted.
func (vm *VM) SharedArrayBufferHandle(v value.Value) (uint32, bool) {
	if !v.IsObjectLike() {
		return 0, false
	}
	cell := vm.arrayBufferParts(v.Ref())
	if cell == 0 || vm.readU32(cell, value.ABFlagsOff)&value.ABShared == 0 {
		return 0, false
	}
	return vm.readU32(cell, value.ABHandleOff), true
}

// NewSharedArrayBufferFromHandle builds a SharedArrayBuffer object in THIS VM over a store another
// agent created. Requires InstallBuiltins (the proto). The handle is adopted first (one refcount per
// VM, idempotent), so the census/reconcile pairing in collect() owns the cell's lifetime; a collection
// only runs at a safe point or service exit, never inside mem.Alloc, so adopt-then-alloc is safe, and
// an orphaned adoption self-heals at the next reconcile. The store, not the originating cell, is the
// source of truth. Fails when the handle no longer resolves (a protocol error in the caller's handoff).
func (vm *VM) NewSharedArrayBufferFromHandle(h uint32) (value.Value, error) {
	s := vm.sabAdopt(h)
	if s == nil {
		return value.Undefined, fmt.Errorf("vm: SharedArrayBuffer handle %d no longer resolves — the sending agent released it before this VM adopted it", h)
	}
	return vm.sharedArrayBufferOver(h, s)
}

// sharedArrayBufferOver builds a SharedArrayBuffer object over store s, whose handle h this VM has
// adopted. A buffer over an embedder's store keeps the byteLength the store has in use now.
func (vm *VM) sharedArrayBufferOver(h uint32, s *sabStore) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.sharedArrayBufferProto)
	cell, err := vm.mem.Alloc(value.TagArrayBuffer, value.ABSharedSize)
	if err != nil {
		return value.Undefined, err
	}
	c := uint32(cell)
	flags, maxLen := uint32(value.ABShared), s.maxByteLen
	if s.growable {
		flags |= value.ABResizable
	}
	if s.ext != nil {
		flags |= value.ABExternal
		maxLen = min(s.extLen(), uint32(len(s.ext)))
	}
	vm.writeU32(c, value.ABFlagsOff, flags)
	vm.writeU32(c, value.ABMaxByteLenOff, maxLen)
	vm.writeU32(c, value.ABHandleOff, h) // must precede any abByteLen/abData on this cell
	if s.ext != nil {
		vm.abSetByteLen(c, maxLen)
	}
	vm.setObjInternal(obj.Ref(), c)
	return obj, nil
}

// CloneSharedArrayBuffer is a new SharedArrayBuffer over v's backing store (V8's SharedArrayBuffer::New
// over v's GetBackingStore()), as structured clone makes one: it shares v's bytes, and its byteLength is
// the store's now.
func (vm *VM) CloneSharedArrayBuffer(v value.Value) (value.Value, error) {
	h, ok := vm.SharedArrayBufferHandle(v)
	if !ok {
		return value.Undefined, vm.throwType("not a SharedArrayBuffer")
	}
	return vm.NewSharedArrayBufferFromHandle(h)
}

// hostArrayBufferResize is ArrayBuffer.prototype.resize(newLength): grow or shrink a resizable buffer
// up to maxByteLength. Newly-grown bytes are zeroed (a prior shrink may have left stale data there).
func hostArrayBufferResize(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ab, err := vm.thisArrayBuffer(this, "ArrayBuffer.prototype.resize")
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABResizable == 0 {
		return value.Undefined, vm.throwType("ArrayBuffer.prototype.resize called on a non-resizable buffer")
	}
	n, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("ArrayBuffer.prototype.resize: Invalid length parameter"))
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 { // user code in ToIndex may have detached it
		return value.Undefined, vm.detachedBuffer("ArrayBuffer.prototype.resize")
	}
	if n > int64(vm.readU32(ab, value.ABMaxByteLenOff)) {
		return value.Undefined, vm.throwRange("ArrayBuffer.prototype.resize: Invalid length parameter")
	}
	oldLen := vm.abByteLen(ab)
	newLen := uint32(n)
	if newLen > oldLen { // zero the newly-exposed region [oldLen, newLen)
		b := vm.abData(ab)
		clear(b[oldLen:newLen])
	}
	vm.abSetByteLen(ab, newLen)
	return value.Undefined, nil
}

// hostArrayBufferTransfer / …ToFixedLength implement the two transfer variants (both detach the source).
func hostArrayBufferTransfer(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.arrayBufferTransfer(this, arg(args, 0), true, false)
}

func hostArrayBufferTransferToFixedLength(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.arrayBufferTransfer(this, arg(args, 0), false, false)
}

// hostArrayBufferTransferToImmutable is ArrayBuffer.prototype.transferToImmutable: ArrayBufferCopyAndDetach
// with preserveResizability = immutable (the result is fixed-length and immutable, the source is detached).
func hostArrayBufferTransferToImmutable(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.arrayBufferTransfer(this, arg(args, 0), false, true)
}

// arrayBufferTransfer moves the source buffer's bytes into a fresh buffer of newLength (default: the
// source's current byteLength), then detaches the source. transfer() keeps the source's resizability
// (and maxByteLength); transferToFixedLength() always produces a fixed-length buffer; toImmutable produces
// a fixed-length immutable buffer (and rejects an already-immutable source).
func (vm *VM) arrayBufferTransfer(this, newLenArg value.Value, preserveResizability, toImmutable bool) (value.Value, error) {
	method := "ArrayBuffer.prototype.transfer"
	switch {
	case toImmutable:
		method = "ArrayBuffer.prototype.transferToImmutable"
	case !preserveResizability:
		method = "ArrayBuffer.prototype.transferToFixedLength"
	}
	ab, err := vm.thisArrayBuffer(this, method)
	if err != nil {
		return value.Undefined, err
	}
	resizable := preserveResizability && vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0
	maxLen := vm.readU32(ab, value.ABMaxByteLenOff)
	oldLen := int64(vm.abByteLen(ab))
	newLen := oldLen
	if newLenArg != value.Undefined {
		fail := func(n int64) error {
			if n < 0 {
				return vm.throwRange("Invalid array buffer length")
			}
			return vm.throwRange("ArrayBuffer.prototype.transfer: Invalid length parameter")
		}
		if newLen, err = vm.toIndexOr(newLenArg, fail); err != nil {
			return value.Undefined, err
		}
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 { // ToIndex may have detached it
		return value.Undefined, vm.detachedBuffer(method)
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABImmutable != 0 {
		return value.Undefined, vm.throwType("Cannot transfer an immutable ArrayBuffer")
	}
	if vm.isExternal(ab) {
		return value.Undefined, vm.throwType(errNotDetachable)
	}
	if resizable && newLen > int64(maxLen) {
		return value.Undefined, vm.throwRange("Invalid array buffer length")
	}
	if newLen > int64(math.MaxUint32) {
		return value.Undefined, vm.abAllocFailed(nil)
	}
	if toImmutable {
		maxLen = uint32(newLen) // a fixed-length immutable buffer reserves exactly its byteLength
	}
	out, err := vm.newArrayBufferEx(uint32(newLen), maxLen, resizable)
	if err != nil {
		return value.Undefined, vm.abAllocFailed(err)
	}
	// Re-read both cells after the alloc (it may have moved the backing slice); copy min(old,new) bytes.
	srcCell := vm.arrayBufferParts(this.Ref())
	dstCell := vm.arrayBufferParts(out.Ref())
	n := oldLen
	if newLen < n {
		n = newLen
	}
	src, dst := vm.abData(srcCell), vm.abData(dstCell)
	copy(dst[:n], src[:n])
	if toImmutable {
		vm.writeU32(dstCell, value.ABFlagsOff, vm.readU32(dstCell, value.ABFlagsOff)|value.ABImmutable)
	}
	vm.writeU32(srcCell, value.ABFlagsOff, vm.readU32(srcCell, value.ABFlagsOff)|value.ABDetached)
	vm.abSetByteLen(srcCell, 0)
	return out, nil
}

// thisArrayBuffer brand-checks the receiver as a NON-shared ArrayBuffer (ArrayBuffer.prototype methods
// and getters throw a TypeError on a SharedArrayBuffer) and returns its internal cell.
func (vm *VM) thisArrayBuffer(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if ab := vm.arrayBufferParts(this.Ref()); ab != 0 && vm.readU32(ab, value.ABFlagsOff)&value.ABShared == 0 {
			return ab, nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// thisSharedArrayBuffer brand-checks the receiver as a SharedArrayBuffer (SharedArrayBuffer.prototype
// methods and getters throw on a non-shared buffer) and returns its internal cell.
func (vm *VM) thisSharedArrayBuffer(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if ab := vm.arrayBufferParts(this.Ref()); ab != 0 && vm.readU32(ab, value.ABFlagsOff)&value.ABShared != 0 {
			return ab, nil
		}
	}
	return 0, vm.incompatibleReceiver(method, this)
}

// DetachArrayBuffer implements DetachArrayBuffer(buf), exported so the test262 harness can back
// $262.detachArrayBuffer. Returns a TypeError throw value if buf is not an ArrayBuffer.
//
// A shared buffer is refused (the spec asserts IsSharedArrayBuffer is false): its byteLength lives in
// the off-arena store, so zeroing it would silently empty live views in every other VM.
func (vm *VM) DetachArrayBuffer(buf value.Value) (value.Value, error) {
	if !buf.IsObjectLike() {
		return value.Undefined, vm.throwType("DetachArrayBuffer on a non-object")
	}
	ab := vm.arrayBufferParts(buf.Ref())
	if ab == 0 {
		return value.Undefined, vm.throwType("DetachArrayBuffer on a non-ArrayBuffer")
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABShared != 0 {
		return value.Undefined, vm.throwType("DetachArrayBuffer on a SharedArrayBuffer")
	}
	if vm.isExternal(ab) {
		return value.Undefined, vm.throwType(errNotDetachable)
	}
	vm.writeU32(ab, value.ABFlagsOff, vm.readU32(ab, value.ABFlagsOff)|value.ABDetached)
	vm.abSetByteLen(ab, 0)
	return value.Null, nil
}

func hostArrayBufferSlice(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armAB()
	return vm.arrayBufferSlice(this, args, false)
}

// hostArrayBufferSliceToImmutable is ArrayBuffer.prototype.sliceToImmutable: like slice but the result is
// an immutable ArrayBuffer (the source is not detached).
func hostArrayBufferSliceToImmutable(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.arrayBufferSlice(this, args, true)
}

func (vm *VM) arrayBufferSlice(this value.Value, args []value.Value, toImmutable bool) (value.Value, error) {
	method := "ArrayBuffer.prototype.slice"
	if toImmutable {
		method = "ArrayBuffer.prototype.sliceToImmutable"
	}
	ab, err := vm.thisArrayBuffer(this, method)
	if err != nil {
		return value.Undefined, err
	}
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 {
		return value.Undefined, vm.detachedBuffer(method)
	}
	length := int64(vm.abByteLen(ab))
	first, err := vm.relativeIndex(arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	final, err := vm.relativeIndex(arg(args, 1), length, length)
	if err != nil {
		return value.Undefined, err
	}
	newLen := final - first
	if newLen < 0 {
		newLen = 0
	}
	// ToIndex coercion in relativeIndex may have run user code that detached the source.
	if vm.readU32(vm.arrayBufferParts(this.Ref()), value.ABFlagsOff)&value.ABDetached != 0 {
		return value.Undefined, vm.detachedBuffer(method)
	}
	out := value.Undefined
	if toImmutable {
		// Step 14: the start/end coercions can resize a resizable source downward, so re-read the length
		// and refuse if the resolved end no longer fits. Ordered after the detachment check: a coercion
		// that both shrinks and detaches must report the detachment
		// (built-ins/ArrayBuffer/prototype/sliceToImmutable/this-shrinks.js).
		if int64(vm.abByteLen(vm.arrayBufferParts(this.Ref()))) < final {
			return value.Undefined, vm.throwRange("ArrayBuffer.prototype.sliceToImmutable: the source shrank below the resolved end")
		}
		// sliceToImmutable does NOT use SpeciesConstructor — it allocates a fresh immutable buffer.
		o, oerr := vm.newArrayBuffer(uint32(newLen))
		if oerr != nil {
			return value.Undefined, vm.abAllocFailed(oerr)
		}
		oc := vm.arrayBufferParts(o.Ref())
		vm.writeU32(oc, value.ABFlagsOff, vm.readU32(oc, value.ABFlagsOff)|value.ABImmutable)
		out = o
	} else {
		// slice: the result is SpeciesConstructor(O, %ArrayBuffer%) then ? Construct(ctor, «newLen»), validated.
		defaultCtor, derr := vm.readGlobalResolved("ArrayBuffer")
		if derr != nil {
			return value.Undefined, derr
		}
		ctor, serr := vm.speciesConstructor(this, defaultCtor)
		if serr != nil {
			return value.Undefined, serr
		}
		nb, cerr := vm.construct(ctor, []value.Value{value.Number(float64(newLen))}, ctor)
		if cerr != nil {
			return value.Undefined, cerr
		}
		nbCell := uint32(0)
		if nb.IsObjectLike() {
			nbCell = vm.arrayBufferParts(nb.Ref())
		}
		if nbCell == 0 {
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor did not return an ArrayBuffer")
		}
		flags := vm.readU32(nbCell, value.ABFlagsOff)
		switch {
		case flags&value.ABShared != 0:
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor returned a SharedArrayBuffer")
		case nb.Ref() == this.Ref():
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor returned the source buffer")
		case flags&value.ABDetached != 0:
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor returned a detached ArrayBuffer")
		case int64(vm.abByteLen(nbCell)) < newLen:
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor returned a too-small ArrayBuffer")
		case flags&value.ABImmutable != 0:
			return value.Undefined, vm.throwType("ArrayBuffer slice: species constructor returned an immutable ArrayBuffer")
		}
		// Construct may have run user code that detached the source.
		if vm.readU32(vm.arrayBufferParts(this.Ref()), value.ABFlagsOff)&value.ABDetached != 0 {
			return value.Undefined, vm.detachedBuffer(method)
		}
		out = nb
	}
	// Re-read cells after any allocation (it may have moved the backing slice); the source can't have detached.
	srcCell := vm.arrayBufferParts(this.Ref())
	dstCell := vm.arrayBufferParts(out.Ref())
	src, dst := vm.abData(srcCell), vm.abData(dstCell)
	copy(dst[:newLen], src[first:first+newLen])
	return out, nil
}

// jsToInteger implements ToIntegerOrInfinity, clamped to ±2^53 so it fits an int64 (indices are tiny).
func jsToInteger(f float64) int64 {
	if math.IsNaN(f) {
		return 0
	}
	f = math.Trunc(f)
	const lim = 1 << 53
	switch {
	case f > lim:
		return lim
	case f < -lim:
		return -lim
	}
	return int64(f)
}

// toIndex implements ToIndex: undefined -> 0; else ToIntegerOrInfinity with a RangeError for negatives
// or values past 2^53-1.
func (vm *VM) toIndex(v value.Value) (int64, error) {
	return vm.toIndexOr(v, vm.rangeFail("Invalid index"))
}

// toIndexOr is ToIndex with fail's RangeError for a value out of range (the integer it found), as V8
// words it for each use.
func (vm *VM) toIndexOr(v value.Value, fail func(n int64) error) (int64, error) {
	if v == value.Undefined {
		return 0, nil
	}
	if v.IsBigInt() { // ToIndex → ToNumber(BigInt) is a TypeError (Number() is the only lenient path)
		return 0, vm.throwType("Cannot convert a BigInt value to a number")
	}
	f, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	n := jsToInteger(f)
	if n < 0 || n > (1<<53-1) {
		return 0, fail(n)
	}
	return n, nil
}

// rangeFail is a RangeError with msg, for toIndexOr.
func (vm *VM) rangeFail(msg string) func(int64) error {
	return func(int64) error { return vm.throwRange(msg) }
}

// invalidOffset is V8's RangeError for a typed array's or DataView's start offset.
func (vm *VM) invalidOffset(v value.Value) error {
	return vm.throwRange("Start offset " + vm.NoSideEffectsToString(v) + " is outside the bounds of the buffer")
}

// invalidTALength is V8's RangeError for a typed array's length.
func (vm *VM) invalidTALength(v value.Value) error {
	return vm.throwRange("Invalid typed array length: " + vm.NoSideEffectsToString(v))
}

// abAllocFailed is V8's RangeError for a backing store it could not get (err, the allocation's error),
// which past our 32-bit backing limit or the memory cap is every buffer V8 itself would still try to
// allocate. An interrupt that stopped a large store's clear stays that interrupt.
func (vm *VM) abAllocFailed(err error) error {
	if errors.Is(err, ErrDeadlineExceeded) || errors.Is(err, ErrInterrupted) {
		return err
	}
	return vm.throwRange("Array buffer allocation failed")
}

// taByteLengthFits checks n elements of kind: past V8's maximum byte length the length is invalid,
// past the uint32 backing limit the allocation fails.
func (vm *VM) taByteLengthFits(n int64, kind uint32, lenArg value.Value) error {
	bytes := n * int64(taCodecs[kind].width)
	if bytes > 1<<53-1 {
		return vm.invalidTALength(lenArg)
	}
	if bytes > math.MaxUint32 {
		return vm.abAllocFailed(nil)
	}
	return nil
}

// relativeIndex resolves a relative start/end argument against length (negative counts from the end),
// defaulting to def when the argument is undefined, and clamps the result to [0, length].
func (vm *VM) relativeIndex(v value.Value, length, def int64) (int64, error) {
	if v == value.Undefined {
		return def, nil
	}
	f, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	i := jsToInteger(f)
	if i < 0 {
		if length+i < 0 {
			return 0, nil
		}
		return length + i, nil
	}
	if i > length {
		return length, nil
	}
	return i, nil
}

// attachTypedArray installs a TagTypedArray internal cell on objRef. A length-tracking view (auto
// length over a resizable buffer) ignores `length` and derives it live from the buffer.
func (vm *VM) attachTypedArray(objRef, bufObjRef, byteOffset, length, kind uint32, lengthTracking bool) error {
	cell, err := vm.mem.Alloc(value.TagTypedArray, value.TABodySize)
	if err != nil {
		return err
	}
	c := uint32(cell)
	vm.writeU32(c, value.TAOffsetOff, byteOffset)
	vm.writeU32(c, value.TALengthOff, length)
	vm.writeU32(c, value.TABufferOff, bufObjRef)
	vm.writeU32(c, value.TAKindOff, kind)
	if lengthTracking {
		vm.writeU32(c, value.TAFlagsOff, value.TALengthTracking)
	}
	vm.setObjInternal(objRef, c)
	return nil
}

// makeTypedArray dispatches the four `new <Type>Array(...)` argument forms onto the pre-built `this`.
func (vm *VM) makeTypedArray(this value.Value, kind uint32, args []value.Value) error {
	a0 := arg(args, 0)
	if a0.IsObjectLike() {
		switch {
		case vm.arrayBufferParts(a0.Ref()) != 0:
			return vm.taFromBuffer(this, kind, a0, arg(args, 1), arg(args, 2))
		case vm.typedArrayParts(a0.Ref()) != 0:
			return vm.taFromTypedArray(this, kind, vm.typedArrayParts(a0.Ref()))
		default:
			return vm.taFromArrayLikeOrIterable(this, kind, a0)
		}
	}
	return vm.taFromLength(this, kind, a0)
}

func (vm *VM) taFromLength(this value.Value, kind uint32, lenArg value.Value) error {
	n, err := vm.toIndexOr(lenArg, func(int64) error { return vm.invalidTALength(lenArg) })
	if err != nil {
		return err
	}
	if err := vm.taByteLengthFits(n, kind, lenArg); err != nil {
		return err
	}
	width := taCodecs[kind].width
	buf, err := vm.newArrayBuffer(uint32(n) * width)
	if err != nil {
		return vm.abAllocFailed(err)
	}
	return vm.attachTypedArray(this.Ref(), buf.Ref(), 0, uint32(n), kind, false)
}

func (vm *VM) taFromBuffer(this value.Value, kind uint32, bufObj, offArg, lenArg value.Value) error {
	width := int64(taCodecs[kind].width)
	off, err := vm.toIndexOr(offArg, func(int64) error { return vm.invalidOffset(offArg) })
	if err != nil {
		return err
	}
	if off%width != 0 {
		return vm.throwRange("start offset of " + taCodecs[kind].name + " should be a multiple of " + strconv.Itoa(int(width)))
	}
	// InitializeTypedArrayFromArrayBuffer step 4: bufferIsFixedLength is read BEFORE the length
	// coercion (resizability cannot change, but the read order is the spec's).
	resizable := vm.readU32(vm.arrayBufferParts(bufObj.Ref()), value.ABFlagsOff)&value.ABResizable != 0
	var newLength int64
	hasLen := lenArg != value.Undefined
	if hasLen { // step 5.a: ToIndex(length) — user code that can DETACH or resize the buffer
		if newLength, err = vm.toIndexOr(lenArg, func(int64) error { return vm.invalidTALength(lenArg) }); err != nil {
			return err
		}
	}
	// Step 6 runs AFTER that coercion: a `length` whose valueOf detaches the buffer still produces the
	// TypeError. Re-read the cell — a user callback may have allocated (moving cells) as well.
	ab := vm.arrayBufferParts(bufObj.Ref())
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 {
		return vm.throwType("Cannot perform Construct on a detached ArrayBuffer")
	}
	bufLen := int64(vm.abByteLen(ab)) // step 7, on the CURRENT (possibly resized) buffer
	var length int64
	lengthTracking := false
	switch {
	case hasLen: // explicit length: a fixed-length view (may go out of bounds later)
		length = newLength
		if off+length*width > bufLen {
			return vm.invalidTALength(lenArg)
		}
	case resizable: // no length over a resizable buffer: length-tracking (derived live)
		if off > bufLen {
			return vm.invalidOffset(offArg)
		}
		lengthTracking = true
	default: // no length over a fixed buffer: a fixed view spanning offset..end
		if bufLen%width != 0 {
			return vm.throwRange("byte length of " + taCodecs[kind].name + " should be a multiple of " + strconv.Itoa(int(width)))
		}
		if off > bufLen {
			return vm.invalidOffset(offArg)
		}
		length = (bufLen - off) / width
	}
	return vm.attachTypedArray(this.Ref(), bufObj.Ref(), uint32(off), uint32(length), kind, lengthTracking)
}

func (vm *VM) taFromTypedArray(this value.Value, kind, srcTA uint32) error {
	// InitializeTypedArrayFromTypedArray step 7: a source view that is out of bounds — detached, or a
	// fixed-length view over a resizable buffer that has since shrunk below its extent — is a TypeError.
	// Its TypedArrayLength is not merely 0; the copy must not happen at all.
	if vm.taOutOfBounds(srcTA) {
		return vm.detachedOperation("Construct")
	}
	n := vm.taLength(srcTA)
	buf, err := vm.newArrayBuffer(n * taCodecs[kind].width)
	if err != nil {
		return vm.abAllocFailed(err)
	}
	if err := vm.attachTypedArray(this.Ref(), buf.Ref(), 0, n, kind, false); err != nil {
		return err
	}
	dst := vm.typedArrayParts(this.Ref())
	// Of the same element type the source's bytes are cloned (step 9's CloneArrayBuffer), so a NaN
	// keeps its encoding.
	if vm.readU32(srcTA, value.TAKindOff) == kind {
		if err := vm.pollCopy(int64(n)); err != nil {
			return err
		}
		return vm.copyPolled(vm.taRangeBytes(dst, 0, n), vm.taRangeBytes(srcTA, 0, n))
	}
	for lo := 0; lo < int(n); {
		hi, err := vm.pollBlockAt(lo, int(n))
		if err != nil {
			return err
		}
		for i := uint32(lo); i < uint32(hi); i++ {
			el, err := vm.typedArrayGet(srcTA, i)
			if err != nil {
				return err
			}
			if err := vm.typedArraySet(dst, i, el); err != nil { // bigint<->number mismatch throws here
				return err
			}
		}
		lo = hi
	}
	return nil
}

func (vm *VM) taFromArrayLikeOrIterable(this value.Value, kind uint32, src value.Value) error {
	// Iterable (has @@iterator): drain to a slice, then build a view of that length.
	if vm.symIterator != 0 {
		itFn, err := vm.readMember(src, src.Ref(), vm.symIterator)
		if err != nil {
			return err
		}
		if itFn != value.Undefined && itFn != value.Null { // GetMethod: a present, non-nullish @@iterator must be callable
			if !itFn.IsFunction() {
				return vm.throwType("object @@iterator is not callable")
			}
			vals, err := vm.iterableToValues(src)
			if err != nil {
				return err
			}
			buf, err := vm.newArrayBuffer(uint32(len(vals)) * taCodecs[kind].width)
			if err != nil {
				return vm.abAllocFailed(err)
			}
			if err := vm.attachTypedArray(this.Ref(), buf.Ref(), 0, uint32(len(vals)), kind, false); err != nil {
				return err
			}
			dst := vm.typedArrayParts(this.Ref())
			for lo := 0; lo < len(vals); {
				hi, err := vm.pollBlockAt(lo, len(vals))
				if err != nil {
					return err
				}
				for i, v := range vals[lo:hi] {
					if err := vm.typedArraySet(dst, uint32(lo+i), v); err != nil {
						return err
					}
				}
				lo = hi
			}
			return nil
		}
	}
	// Array-like: read .length, then indices 0..length-1.
	lv, err := vm.getMember(src.Ref(), "length")
	if err != nil {
		return err
	}
	n, err := vm.toLengthErr(lv)
	if err != nil {
		return err
	}
	// byteLength = n × elementSize must fit a uint32 buffer, or uint32(n) would truncate a huge length
	// and the fill loop would write out of bounds.
	if err := vm.taByteLengthFits(n, kind, value.Number(float64(n))); err != nil {
		return err
	}
	buf, err := vm.newArrayBuffer(uint32(n) * taCodecs[kind].width)
	if err != nil {
		return vm.abAllocFailed(err)
	}
	if err := vm.attachTypedArray(this.Ref(), buf.Ref(), 0, uint32(n), kind, false); err != nil {
		return err
	}
	dst := vm.typedArrayParts(this.Ref())
	for i := int64(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return err
		}
		v, err := vm.getMember(src.Ref(), strconv.FormatInt(i, 10))
		if err != nil {
			return err
		}
		if err := vm.typedArraySet(dst, uint32(i), v); err != nil {
			return err
		}
	}
	return nil
}

// iterableToValues drives src's iterator protocol to completion (IteratorToList over
// GetIterator(src, sync)). The Iterator Record captures nextMethod once (GetIteratorFromMethod step 3);
// re-reading `.next` per step is observable.
func (vm *VM) iterableToValues(src value.Value) ([]value.Value, error) {
	iter, err := vm.getIterator(src)
	if err != nil {
		return nil, err
	}
	return vm.iteratorToList(iter)
}

// iteratorToList is IteratorToList(iteratorRecord): drain an already-opened iterator into a List.
func (vm *VM) iteratorToList(iter value.Value) ([]value.Value, error) {
	if !iter.IsObjectLike() {
		return nil, vm.throwType("iterator is not an object")
	}
	next, err := vm.getMemberRef(iter.Ref(), vm.nextKeyRef())
	if err != nil {
		return nil, err
	}
	var out []value.Value
	for {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		res, err := vm.iterNextCached(iter, next)
		if err != nil {
			return nil, err
		}
		done, err := vm.getMemberRef(res.Ref(), vm.doneKeyRef())
		if err != nil {
			return nil, err
		}
		if vm.toBoolean(done) {
			return out, nil
		}
		val, err := vm.getMemberRef(res.Ref(), vm.valueKeyRef())
		if err != nil {
			return nil, err
		}
		out = append(out, val)
	}
}

// taCtorFns are the host constructors, by element kind.
var taCtorFns = [value.TAKindCount]HostFunc{int8ArrayFn, uint8ArrayFn, uint8ClampedArrayFn, int16ArrayFn, uint16ArrayFn, int32ArrayFn,
	uint32ArrayFn, float32ArrayFn, float64ArrayFn, float16ArrayFn, bigInt64ArrayFn, bigUint64ArrayFn}

// taConcreteCtor returns the host constructor for one element kind.
func taConcreteCtor(kind uint32) HostFunc {
	return func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		return vm.taConstruct(kind, args)
	}
}

// taConstruct is new <kind>Array(...args).
func (vm *VM) taConstruct(kind uint32, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // NewTarget undefined → called without `new`
		return value.Undefined, vm.throwType("Constructor " + taCodecs[kind].name + " requires 'new'")
	}
	// Step 6.c: a non-object first argument is ToIndex'd (6.c.ii) before AllocateTypedArray (6.c.iii);
	// an object argument allocates first (6.b.i), so only this branch builds its own `this`.
	a0 := arg(args, 0)
	if len(args) > 0 && !a0.IsObjectLike() {
		orig := a0
		n, err := vm.toIndexOr(a0, func(int64) error { return vm.invalidTALength(orig) })
		if err != nil {
			return value.Undefined, err
		}
		a0 = value.Number(float64(n)) // already coerced; re-coercing a number has no observable effect
		args = []value.Value{a0}
	}
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.taProtos[kind])
	p, err := vm.protoFromNewTarget(vm.hostNewTarget, func(rf realmFields) uint32 { return rf.taProtos[kind] })
	if err != nil {
		return value.Undefined, err
	}
	if p != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, p)
	}
	if err := vm.makeTypedArray(obj, kind, args); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

func hostTypedArrayAbstractCtor(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("Abstract class TypedArray not directly constructable")
}

// thisTypedArray brand-checks the receiver of %TypedArray%.prototype method name ("at", "get length").
func (vm *VM) thisTypedArray(this value.Value, name string) (uint32, error) {
	if this.IsObjectLike() {
		if ta := vm.typedArrayParts(this.Ref()); ta != 0 {
			return ta, nil
		}
	}
	return 0, vm.notTypedArrayError(name, this)
}

// notTypedArrayError is what V8 throws for %TypedArray%.prototype method name on a receiver that is no
// typed array: kIncompatibleMethodReceiver from its C++ and Torque methods, kNotTypedArray from the
// others.
func (vm *VM) notTypedArrayError(name string, this value.Value) error {
	switch name {
	case "get buffer":
		return vm.incompatibleReceiver("get %TypedArray%.prototype.buffer", this)
	case "get byteLength", "get byteOffset", "get length":
		return vm.incompatibleReceiver("get TypedArray.prototype."+strings.TrimPrefix(name, "get "), this)
	case "at", "join", "slice", "sort", "subarray", "toLocaleString", "toReversed", "toSorted":
		return vm.incompatibleReceiver("%TypedArray%.prototype."+name, this)
	}
	return vm.throwType("this is not a typed array.")
}

// detachedOperation is V8's TypeError for method on a view whose buffer is detached, or that a shrink
// took out of bounds.
func (vm *VM) detachedOperation(method string) error {
	return vm.throwType("Cannot perform " + method + " on a detached or out-of-bounds ArrayBuffer")
}

// detachedBuffer is V8's kDetachedOperation, its older text: ArrayBuffer methods, the DataView and
// typed array constructors, and two %TypedArray%.prototype methods still say it.
func (vm *VM) detachedBuffer(method string) error {
	return vm.throwType("Cannot perform " + method + " on a detached ArrayBuffer")
}

// validateTypedArray is ValidateTypedArray(O): O must be a TypedArray whose backing buffer is neither
// detached nor (for a resizable buffer that shrank) out of bounds — otherwise a TypeError. The entry
// check almost every %TypedArray%.prototype method (name) performs before touching elements.
func (vm *VM) validateTypedArray(this value.Value, name string) (uint32, error) {
	ta, err := vm.thisTypedArray(this, name)
	if err != nil {
		return 0, err
	}
	if vm.taOutOfBounds(ta) {
		switch name {
		case "findLastIndex":
			name = "findIndexLast" // sic, V8's
		case "keys", "reduce":
			return 0, vm.detachedBuffer("%TypedArray%.prototype." + name)
		}
		return 0, vm.detachedOperation("%TypedArray%.prototype." + name)
	}
	return ta, nil
}

// taImmutable is IsImmutableBuffer(O.[[ViewedArrayBuffer]]): the view is backed by an immutable
// ArrayBuffer (one produced by ArrayBuffer.prototype.transferToImmutable / sliceToImmutable).
func (vm *VM) taImmutable(taCell uint32) bool {
	ab, detached := vm.taBufferCell(taCell)
	return !detached && vm.readU32(ab, value.ABFlagsOff)&value.ABImmutable != 0
}

// validateTypedArrayWrite is ValidateTypedArray(O, order, ~write~): step 4 throws on an immutable
// buffer. The mutating methods (copyWithin/fill/reverse/sort) use it so the refusal precedes every
// argument coercion.
func (vm *VM) validateTypedArrayWrite(this value.Value, name string) (uint32, error) {
	ta, err := vm.validateTypedArray(this, name)
	if err != nil {
		return 0, err
	}
	if vm.taImmutable(ta) {
		return 0, vm.throwType("%TypedArray%.prototype." + name + " called on a TypedArray backed by an immutable ArrayBuffer")
	}
	return ta, nil
}

// hostTypedArrayToLocaleString is %TypedArray%.prototype.toLocaleString: it Invokes "toLocaleString"
// on every non-null element (the generic Array path only invokes on objects).
func hostTypedArrayToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArray(this, "toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	tlsKey, err := vm.internPropKey("toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	length := vm.taLength(ta)
	var sb strings.Builder
	for i := uint32(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if i > 0 {
			sb.WriteString(",") // implementation-defined list separator (matches Array.prototype.toLocaleString)
		}
		el, err := vm.idxGet(this.Ref(), int64(i))
		if err != nil {
			return value.Undefined, err
		}
		if el == value.Undefined || el == value.Null {
			continue
		}
		r, err := vm.invokeToLocaleString(el, tlsKey, arg(args, 0), arg(args, 1))
		if err != nil {
			return value.Undefined, err
		}
		s, err := vm.toStringErr(r)
		if err != nil {
			return value.Undefined, err
		}
		sb.WriteString(s)
	}
	return vm.AllocString(sb.String())
}

// invokeToLocaleString is Invoke(V, "toLocaleString", « locales, options »). ECMA-402 forwards the
// caller's locales and options to each element in both Array and %TypedArray%.prototype.toLocaleString.
func (vm *VM) invokeToLocaleString(el value.Value, keyRef uint32, callArgs ...value.Value) (value.Value, error) {
	boxed, err := vm.toObject(el)
	if err != nil {
		return value.Undefined, err
	}
	fn, err := vm.readMember(boxed, boxed.Ref(), keyRef)
	if err != nil {
		return value.Undefined, err
	}
	return vm.Call(fn, el, callArgs)
}

// hostTAValues, hostTAKeys and hostTAEntries are %TypedArray%.prototype.values, keys and entries:
// ValidateTypedArray, then the Array iterator.
func hostTAValues(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.taIterator(this, arrayIterValues, "values")
}

func hostTAKeys(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.taIterator(this, arrayIterKeys, "keys")
}

func hostTAEntries(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.taIterator(this, arrayIterEntries, "entries")
}

func (vm *VM) taIterator(this value.Value, kind int, name string) (value.Value, error) {
	prev, err := vm.taEnter(this, name)
	if err != nil {
		return value.Undefined, err
	}
	r, err := vm.arrayIterFrom(this, kind)
	vm.taMethodThis = prev
	return r, err
}

// taEnter is ValidateTypedArray(this) — a non-TypedArray receiver, or a detached/out-of-bounds buffer,
// is a TypeError before any argument coercion — and marks this as the receiver of a
// %TypedArray%.prototype invocation, so the shared iteration methods visit every captured index (see
// iterHas). The caller restores taMethodThis to prev when the method returns.
func (vm *VM) taEnter(this value.Value, name string) (prev uint32, err error) {
	if _, err := vm.validateTypedArray(this, name); err != nil {
		return 0, err
	}
	prev = vm.taMethodThis
	vm.taMethodThis = this.Ref()
	return prev, nil
}

// The %TypedArray%.prototype methods that are the Array methods run on a typed array receiver:
// ValidateTypedArray first, as the generic logic would see length 0 and silently no-op. Each calls
// the Array method directly, so that a whole call from machine code (core.go) passes its arguments
// without them escaping.

func hostTAjoin(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "join")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayJoin(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "at")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayAt(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAincludes(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "includes")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayIncludes(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAindexOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "indexOf")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayIndexOf(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAlastIndexOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	prev, err := vm.taEnter(this, "lastIndexOf")
	if err != nil {
		return value.Undefined, err
	}
	r, err := hostArrayLastIndexOf(vm, this, args)
	vm.taMethodThis = prev
	return r, err
}

func hostTAbuffer(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.thisTypedArray(this, "get buffer")
	if err != nil {
		return value.Undefined, err
	}
	return value.NewObject(vm.readU32(ta, value.TABufferOff)), nil
}

func hostTAbyteLength(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.thisTypedArray(this, "get byteLength")
	if err != nil {
		return value.Undefined, err
	}
	if vm.taDetached(ta) {
		return value.Number(0), nil
	}
	return value.Number(float64(vm.taLength(ta) * taCodecs[vm.readU32(ta, value.TAKindOff)].width)), nil
}

func hostTAbyteOffset(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.thisTypedArray(this, "get byteOffset")
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) { // detached, or shrunk out of bounds
		return value.Number(0), nil
	}
	return value.Number(float64(vm.readU32(ta, value.TAOffsetOff))), nil
}

func hostTAlength(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.thisTypedArray(this, "get length")
	if err != nil {
		return value.Undefined, err
	}
	if vm.taDetached(ta) {
		return value.Number(0), nil
	}
	return value.Number(float64(vm.taLength(ta))), nil
}

// hostTAtoStringTag is the %TypedArray%.prototype[@@toStringTag] getter: the element type's name for a
// typed array, undefined for anything else (so Object.prototype.toString reports "[object Int8Array]").
func hostTAtoStringTag(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if this.IsObjectLike() {
		if ta := vm.typedArrayParts(this.Ref()); ta != 0 {
			return vm.AllocString(taCodecs[vm.readU32(ta, value.TAKindOff)].name)
		}
	}
	return value.Undefined, nil
}

func hostTAset(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArrayWrite(this, "set")
	if err != nil {
		return value.Undefined, err
	}
	offset, err := vm.toIndexOr(arg(args, 1), vm.rangeFail("offset is out of bounds"))
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) { // a valueOf during the offset coercion may have detached/shrunk the target
		return value.Undefined, vm.throwType("TypedArray.prototype.set called on a detached or out-of-bounds TypedArray")
	}
	taLen := int64(vm.taLength(ta))
	src := arg(args, 0)
	if src.IsObjectLike() {
		if srcTA := vm.typedArrayParts(src.Ref()); srcTA != 0 {
			if vm.taOutOfBounds(srcTA) {
				return value.Undefined, vm.detachedOperation("%TypedArray%.prototype.set")
			}
			srcLen := int64(vm.taLength(srcTA))
			if offset+srcLen > taLen {
				return value.Undefined, vm.throwRange("offset is out of bounds")
			}
			if taCodecs[vm.readU32(ta, value.TAKindOff)].bigint != taCodecs[vm.readU32(srcTA, value.TAKindOff)].bigint {
				return value.Undefined, vm.throwType("Cannot mix BigInt and other types, use explicit conversions")
			}
			// Of the same element type the bytes are copied as they are (SetTypedArrayFromTypedArray),
			// and a memmove reads every source byte of an overlapping copy before it overwrites it.
			if vm.readU32(ta, value.TAKindOff) == vm.readU32(srcTA, value.TAKindOff) {
				if err := vm.pollCopy(srcLen); err != nil {
					return value.Undefined, err
				}
				return value.Undefined, vm.copyPolled(vm.taRangeBytes(ta, uint32(offset), uint32(srcLen)), vm.taRangeBytes(srcTA, 0, uint32(srcLen)))
			}
			// SetTypedArrayFromTypedArray: when source and target share a buffer, read the whole source
			// region BEFORE writing so an overlapping copy (any element types) is not self-corrupting.
			if vm.readU32(srcTA, value.TABufferOff) == vm.readU32(ta, value.TABufferOff) {
				tmp := make([]value.Value, srcLen)
				for lo := 0; lo < int(srcLen); {
					hi, err := vm.pollBlockAt(lo, int(srcLen))
					if err != nil {
						return value.Undefined, err
					}
					for i := lo; i < hi; i++ {
						if tmp[i], err = vm.typedArrayGet(srcTA, uint32(i)); err != nil {
							return value.Undefined, err
						}
					}
					lo = hi
				}
				for lo := 0; lo < int(srcLen); {
					hi, err := vm.pollBlockAt(lo, int(srcLen))
					if err != nil {
						return value.Undefined, err
					}
					for i := lo; i < hi; i++ {
						if err := vm.typedArraySet(ta, uint32(offset+int64(i)), tmp[i]); err != nil {
							return value.Undefined, err
						}
					}
					lo = hi
				}
				return value.Undefined, nil
			}
			for lo := 0; lo < int(srcLen); {
				hi, err := vm.pollBlockAt(lo, int(srcLen))
				if err != nil {
					return value.Undefined, err
				}
				for i := lo; i < hi; i++ {
					el, err := vm.typedArrayGet(srcTA, uint32(i))
					if err != nil {
						return value.Undefined, err
					}
					if err := vm.typedArraySet(ta, uint32(offset+int64(i)), el); err != nil {
						return value.Undefined, err
					}
				}
				lo = hi
			}
			return value.Undefined, nil
		}
	}
	// SetTypedArrayFromArrayLike: ToObject(source) — a primitive (string chars, or a length-less
	// Number/Boolean/Symbol → no elements) is wrapped; a nullish source throws TypeError.
	srcObj, err := vm.toObject(src)
	if err != nil {
		return value.Undefined, err
	}
	lv, err := vm.getMember(srcObj.Ref(), "length")
	if err != nil {
		return value.Undefined, err
	}
	srcLen, err := vm.toLengthErr(lv)
	if err != nil {
		return value.Undefined, err
	}
	if offset+srcLen > taLen {
		return value.Undefined, vm.throwRange("offset is out of bounds")
	}
	for i := int64(0); i < srcLen; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v, err := vm.getMember(srcObj.Ref(), strconv.FormatInt(i, 10))
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.typedArraySet(ta, uint32(offset+i), v); err != nil {
			return value.Undefined, err
		}
	}
	return value.Undefined, nil
}

// hostTAsubarray returns a new typed array sharing this buffer over [begin, end), made by
// TypedArraySpeciesCreate.
func hostTAsubarray(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armKinds()
	ta, err := vm.thisTypedArray(this, "subarray")
	if err != nil {
		return value.Undefined, err
	}
	length := int64(vm.taLength(ta))
	begin, err := vm.relativeIndex(arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := vm.relativeIndex(arg(args, 1), length, length)
	if err != nil {
		return value.Undefined, err
	}
	newLen := end - begin
	if newLen < 0 {
		newLen = 0
	}
	kind := vm.readU32(ta, value.TAKindOff)
	byteOffset := vm.readU32(ta, value.TAOffsetOff) + uint32(begin)*taCodecs[kind].width
	bufObj := vm.readU32(ta, value.TABufferOff)
	// A length-tracking source with no explicit end yields another length-tracking view.
	tracking := arg(args, 1) == value.Undefined && vm.readU32(ta, value.TAFlagsOff)&value.TALengthTracking != 0
	c, isDefault, err := vm.typedArraySpeciesCtor(this)
	if err != nil {
		return value.Undefined, err
	}
	if isDefault { // the kind's own constructor → build the view directly over the same buffer
		// TypedArraySpeciesCreate runs InitializeTypedArrayFromArrayBuffer's checks in order: a detached
		// buffer is a TypeError (step 9), observed after both coercions ran; an offset/extent past the
		// (possibly shrunk) buffer is a RangeError. The species path validates via taFromBuffer; so must this.
		if vm.taDetached(ta) {
			return value.Undefined, vm.throwType("Cannot perform Construct on a detached ArrayBuffer")
		}
		bufLen := int64(vm.abByteLen(vm.arrayBufferParts(bufObj)))
		if tracking {
			if int64(byteOffset) > bufLen {
				return value.Undefined, vm.invalidOffset(value.Number(float64(byteOffset)))
			}
		} else if int64(byteOffset)+newLen*int64(taCodecs[kind].width) > bufLen {
			return value.Undefined, vm.invalidTALength(value.Number(float64(newLen)))
		}
		return vm.newTypedArrayView(kind, bufObj, byteOffset, uint32(newLen), tracking)
	}
	// SpeciesConstructor: new C(buffer, byteOffset, newLength) — a length-tracking view omits the length.
	ctorArgs := []value.Value{value.NewObject(bufObj), value.Number(float64(byteOffset))}
	if !tracking {
		ctorArgs = append(ctorArgs, value.Number(float64(newLen)))
	}
	result, err := vm.construct(c, ctorArgs, c)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.validateSpeciesResult(result, 0, false, "%TypedArray%.prototype.subarray"); err != nil {
		return value.Undefined, err
	}
	return result, nil
}

// hostTAslice copies [begin, end) into a brand-new same-kind typed array (fresh buffer).
func hostTAslice(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armKinds()
	ta, err := vm.validateTypedArray(this, "slice")
	if err != nil {
		return value.Undefined, err
	}
	length := int64(vm.taLength(ta))
	begin, err := vm.relativeIndex(arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := vm.relativeIndex(arg(args, 1), length, length)
	if err != nil {
		return value.Undefined, err
	}
	newLen := end - begin
	if newLen < 0 {
		newLen = 0
	}
	out, err := vm.typedArraySpeciesCreate(this, newLen, true, "%TypedArray%.prototype.slice") // may run user code (a species constructor)
	if err != nil {
		return value.Undefined, err
	}
	dst := vm.typedArrayParts(out.Ref())
	if newLen > 0 {
		if vm.taOutOfBounds(ta) { // the species constructor may have detached / shrunk the source
			return value.Undefined, vm.throwType("the source became out of bounds during species construction")
		}
		srcLen := int64(vm.taLength(ta))
		count := min(newLen, srcLen-begin)
		// Of the same element type the bytes are copied as they are (step 14's byte transfer), forward one
		// at a time, so a species result over the same buffer sees the bytes already written.
		if count > 0 && vm.readU32(dst, value.TAKindOff) == vm.readU32(ta, value.TAKindOff) && !vm.taImmutable(dst) {
			if err := vm.pollCopy(count); err != nil {
				return value.Undefined, err
			}
			d, src := vm.taRangeBytes(dst, 0, uint32(count)), vm.taRangeBytes(ta, uint32(begin), uint32(count))
			if vm.readU32(dst, value.TABufferOff) == vm.readU32(ta, value.TABufferOff) {
				for lo := 0; lo < len(d); {
					hi, err := vm.pollBlockAt(lo, len(d))
					if err != nil {
						return value.Undefined, err
					}
					for i := lo; i < hi; i++ {
						d[i] = src[i]
					}
					lo = hi
				}
			} else if err := vm.copyPolled(d, src); err != nil {
				return value.Undefined, err
			}
			return out, nil
		}
		for lo := 0; lo < int(count); {
			hi, err := vm.pollBlockAt(lo, int(count))
			if err != nil {
				return value.Undefined, err
			}
			for i := lo; i < hi; i++ {
				el, err := vm.typedArrayGet(ta, uint32(begin+int64(i)))
				if err != nil {
					return value.Undefined, err
				}
				if err := vm.typedArraySet(dst, uint32(i), el); err != nil {
					return value.Undefined, err
				}
			}
			lo = hi
		}
	}
	return out, nil
}

// validIntegerIndex is IsValidIntegerIndex(O, idx): the buffer is in bounds and idx is a non-negative
// integer (not -0) below the view's length.
func (vm *VM) validIntegerIndex(taCell uint32, idx float64) bool {
	if vm.taOutOfBounds(taCell) {
		return false
	}
	if math.IsNaN(idx) || math.IsInf(idx, 0) || idx != math.Trunc(idx) {
		return false
	}
	if idx == 0 && math.Signbit(idx) { // -0 is not a valid index
		return false
	}
	return idx >= 0 && idx < float64(vm.taLength(taCell))
}

// typedArrayDefineIndex is the integer-indexed exotic [[DefineOwnProperty]]: an invalid index, a
// non-configurable / non-enumerable / non-writable / accessor descriptor is rejected (false); a valid
// data descriptor sets the element (coercing the value, which may detach) and returns true.
func (vm *VM) typedArrayDefineIndex(taCell uint32, idx float64, d descFields) (bool, error) {
	if !vm.validIntegerIndex(taCell, idx) {
		return false, nil
	}
	if (d.hasConfig && !d.configurable) || (d.hasEnum && !d.enumerable) || d.hasGet || d.hasSet || (d.hasWritable && !d.writable) {
		return false, nil
	}
	if d.hasValue {
		cv, err := vm.coerceTAElement(taCell, d.value) // coercion can detach / shrink the buffer
		if err != nil {
			return false, err
		}
		if vm.validIntegerIndex(taCell, idx) { // re-validate before storing
			if err := vm.typedArraySet(taCell, uint32(idx), cv); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// coerceTAElement coerces v to the element type of taCell ONCE (ToBigInt for a BigInt kind, else
// ToNumber), returning a primitive that typedArraySet can store without re-running a user valueOf.
func (vm *VM) coerceTAElement(taCell uint32, v value.Value) (value.Value, error) {
	if taCodecs[vm.readU32(taCell, value.TAKindOff)].bigint {
		return vm.toBigIntElement(v)
	}
	f, err := vm.toNumberErr(v)
	if err != nil {
		return value.Undefined, err
	}
	return value.Number(f), nil
}

func hostTAfill(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArrayWrite(this, "fill")
	if err != nil {
		return value.Undefined, err
	}
	length := int64(vm.taLength(ta))
	cv, err := vm.coerceTAElement(ta, arg(args, 0)) // coerce the value ONCE up front (may detach via valueOf)
	if err != nil {
		return value.Undefined, err
	}
	start, err := vm.relativeIndex(arg(args, 1), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := vm.relativeIndex(arg(args, 2), length, length)
	if err != nil {
		return value.Undefined, err
	}
	if vm.taOutOfBounds(ta) { // a coercion may have detached / shrunk the buffer
		return value.Undefined, vm.throwType("TypedArray.prototype.fill called on a detached or out-of-bounds TypedArray")
	}
	if n := int64(vm.taLength(ta)); end > n { // re-clamp to the (possibly shrunk) length
		end = n
		if start > n {
			start = n
		}
	}
	for lo := 0; lo < int(end-start); {
		hi, err := vm.pollBlockAt(lo, int(end-start))
		if err != nil {
			return value.Undefined, err
		}
		for i := start + int64(lo); i < start+int64(hi); i++ {
			if err := vm.typedArraySet(ta, uint32(i), cv); err != nil {
				return value.Undefined, err
			}
		}
		lo = hi
	}
	return this, nil
}

func hostTAreverse(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArrayWrite(this, "reverse")
	if err != nil {
		return value.Undefined, err
	}
	n := vm.taLength(ta)
	for i, j := uint32(0), n-1; i < j && n > 0; i, j = i+1, j-1 {
		if i > 0 && i%pollBlock == 0 {
			if err := vm.pollBy(pollBlock); err != nil {
				return value.Undefined, err
			}
		}
		a, err := vm.typedArrayGet(ta, i)
		if err != nil {
			return value.Undefined, err
		}
		b, err := vm.typedArrayGet(ta, j)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.typedArraySet(ta, i, b); err != nil {
			return value.Undefined, err
		}
		if err := vm.typedArraySet(ta, j, a); err != nil {
			return value.Undefined, err
		}
	}
	return this, nil
}

// typedArrayIterStep is the %ArrayIteratorPrototype%.next body for a typed-array iterand: it reads the
// element/key/entry at the cursor through the byte store and advances. Shares the kind slot with the
// array iterator.
func (vm *VM) typedArrayIterStep(this value.Value, ta, idx uint32, idxBox, arrBox uint32) (value.Value, error) {
	// %ArrayIteratorPrototype%.next re-validates the view each step: a detached buffer or a resizable
	// buffer that shrank past the view (IsTypedArrayOutOfBounds) is a TypeError, BEFORE the done check.
	if vm.taOutOfBounds(ta) {
		return value.Undefined, vm.throwType("Array Iterator.next called on a typed array that is out of bounds or detached")
	}
	if idx >= vm.taLength(ta) {
		vm.writeBox(arrBox, value.Undefined) // exhausted: clear [[IteratedArrayLike]] so a later next() stays done (no re-validation)
		return vm.iterResult(value.Undefined, true)
	}
	vm.writeBox(idxBox, value.Number(float64(idx+1)))
	kind := arrayIterValues
	if kindBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(arrayIterKindKey)); ok {
		kind = int(vm.readBox(kindBox).Number())
	}
	if kind == arrayIterKeys {
		return vm.iterResult(value.Number(float64(idx)), false)
	}
	el, err := vm.typedArrayGet(ta, idx)
	if err != nil {
		return value.Undefined, err
	}
	if kind == arrayIterEntries {
		pair, err := vm.valueArray([]value.Value{value.Number(float64(idx)), el})
		if err != nil {
			return value.Undefined, err
		}
		return vm.iterResult(pair, false)
	}
	return vm.iterResult(el, false)
}

// newTypedArrayView builds a typed array object (canonical per-kind prototype) over an existing buffer.
func (vm *VM) newTypedArrayView(kind, bufObjRef, byteOffset, length uint32, lengthTracking bool) (value.Value, error) {
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.taProtos[kind])
	if err := vm.attachTypedArray(obj.Ref(), bufObjRef, byteOffset, length, kind, lengthTracking); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// newTypedArray builds a typed array of the given kind backed by a fresh zeroed buffer.
func (vm *VM) newTypedArray(kind, length uint32) (value.Value, error) {
	buf, err := vm.newArrayBuffer(length * taCodecs[kind].width)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newTypedArrayView(kind, buf.Ref(), 0, length, false)
}

// installTypedArrays wires %TypedArray%, the 11 concrete constructors, ArrayBuffer, and their
// prototypes. Called from InstallBuiltins after the iterator/symbol machinery is up.
func (vm *VM) installTypedArrays() error {
	// ArrayBuffer.
	abProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.arrayBufferProto = abProto.Ref()
	abCtor, err := vm.installCtor("ArrayBuffer", abProto, hostArrayBufferCtor, map[string]HostFunc{
		"isView": arrayBufferIsViewFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(abCtor.Ref(), map[string]int{"isView": 1}); err != nil {
		return err
	}
	vm.markSelfCreatesThis(abCtor) // the maxByteLength RangeError precedes Get(newTarget,"prototype")
	if err := vm.defineMethods(abProto, map[string]HostFunc{
		"slice":                 arrayBufferPrototypeSliceFn,
		"resize":                arrayBufferPrototypeResizeFn,
		"transfer":              arrayBufferPrototypeTransferFn,
		"transferToFixedLength": arrayBufferPrototypeTransferToFixedLengthFn,
		"transferToImmutable":   arrayBufferPrototypeTransferToImmutableFn,
		"sliceToImmutable":      arrayBufferPrototypeSliceToImmutableFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(abProto.Ref(), map[string]int{
		"slice": 2, "resize": 1, "transfer": 0, "transferToFixedLength": 0,
		"transferToImmutable": 0, "sliceToImmutable": 2,
	}); err != nil {
		return err
	}
	if err := vm.installGetter(abProto.Ref(), "byteLength", arrayBufferPrototypeGetByteLengthFn); err != nil {
		return err
	}
	if err := vm.installGetter(abProto.Ref(), "maxByteLength", arrayBufferPrototypeGetMaxByteLengthFn); err != nil {
		return err
	}
	if err := vm.installGetter(abProto.Ref(), "resizable", arrayBufferPrototypeGetResizableFn); err != nil {
		return err
	}
	if err := vm.installGetter(abProto.Ref(), "detached", arrayBufferPrototypeGetDetachedFn); err != nil {
		return err
	}
	if err := vm.installGetter(abProto.Ref(), "immutable", arrayBufferPrototypeGetImmutableFn); err != nil {
		return err
	}
	if err := vm.setToStringTag(abProto.Ref(), "ArrayBuffer"); err != nil {
		return err
	}
	if err := vm.installSpecies(abCtor, arrayBufferGetSpeciesFn); err != nil {
		return err
	}

	// SharedArrayBuffer (reuses the TagArrayBuffer cell with the ABShared flag).
	sabProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.sharedArrayBufferProto = sabProto.Ref()
	sabCtor, err := vm.installCtor("SharedArrayBuffer", sabProto, hostSharedArrayBufferCtor, nil)
	if err != nil {
		return err
	}
	vm.markSelfCreatesThis(sabCtor) // as ArrayBuffer: the RangeError precedes Get(newTarget,"prototype")
	if err := vm.defineMethods(sabProto, map[string]HostFunc{"slice": hostSABslice, "grow": hostSABgrow}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(sabProto.Ref(), map[string]int{"slice": 2, "grow": 1}); err != nil {
		return err
	}
	for name, getter := range map[string]HostFunc{"byteLength": hostSABbyteLength, "maxByteLength": sharedArrayBufferPrototypeGetMaxByteLengthFn, "growable": sharedArrayBufferPrototypeGetGrowableFn} {
		if err := vm.installGetter(sabProto.Ref(), name, getter); err != nil {
			return err
		}
	}
	if err := vm.setToStringTag(sabProto.Ref(), "SharedArrayBuffer"); err != nil {
		return err
	}
	if err := vm.installSpecies(sabCtor, sharedArrayBufferGetSpeciesFn); err != nil {
		return err
	}

	// %TypedArray% (abstract intrinsic) + its prototype.
	taCtor, err := vm.DefineHostFunc(hostTypedArrayAbstractCtor)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(taCtor.Ref(), "TypedArray"); err != nil {
		return err
	}
	if err := vm.setFuncLength(taCtor.Ref(), 0); err != nil {
		return err
	}
	taProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.typedArrayCtor = taCtor.Ref()
	vm.typedArrayProto = taProto.Ref()
	protoKey := vm.mustKey("prototype")
	if err := vm.defineOwnProp(taCtor.Ref(), protoKey, taProto, 0); err != nil {
		return err
	}
	if err := vm.setProtoCtor(taProto, taCtor); err != nil {
		return err
	}
	if err := vm.defineMethods(taProto, map[string]HostFunc{
		// Generic Array.prototype methods reused on TypedArray, wrapped so a detached/OOB receiver throws
		// (ValidateTypedArray) before the generic logic runs.
		"at": typedArrayPrototypeAtFn, "indexOf": typedArrayPrototypeIndexOfFn, "lastIndexOf": typedArrayPrototypeLastIndexOfFn,
		"includes": typedArrayPrototypeIncludesFn, "join": typedArrayPrototypeJoinFn, "forEach": typedArrayPrototypeForEachFn,
		"some": typedArrayPrototypeSomeFn, "every": typedArrayPrototypeEveryFn, "find": typedArrayPrototypeFindFn,
		"findIndex": typedArrayPrototypeFindIndexFn, "findLast": typedArrayPrototypeFindLastFn, "findLastIndex": typedArrayPrototypeFindLastIndexFn,
		"reduce": typedArrayPrototypeReduceFn, "reduceRight": typedArrayPrototypeReduceRightFn,
		"toLocaleString": hostTypedArrayToLocaleString,
		"set":            typedArrayPrototypeSetFn, "subarray": typedArrayPrototypeSubarrayFn, "slice": typedArrayPrototypeSliceFn, "fill": typedArrayPrototypeFillFn,
		"reverse": typedArrayPrototypeReverseFn, "map": typedArrayPrototypeMapFn, "filter": typedArrayPrototypeFilterFn, "sort": typedArrayPrototypeSortFn,
		"toSorted": typedArrayPrototypeToSortedFn, "copyWithin": typedArrayPrototypeCopyWithinFn, "toReversed": typedArrayPrototypeToReversedFn,
		"with": typedArrayPrototypeWithFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(taProto.Ref(), map[string]int{
		"at": 1, "indexOf": 1, "lastIndexOf": 1, "includes": 1, "join": 1, "forEach": 1,
		"some": 1, "every": 1, "find": 1, "findIndex": 1, "findLast": 1, "findLastIndex": 1,
		"reduce": 1, "reduceRight": 1, "toLocaleString": 0, "set": 1, "subarray": 2, "slice": 2,
		"fill": 1, "reverse": 0, "map": 1, "filter": 1, "sort": 1, "toSorted": 1,
		"copyWithin": 2, "toReversed": 0, "with": 2,
	}); err != nil {
		return err
	}
	// %TypedArray%.prototype.toString is the SAME built-in function object as Array.prototype.toString.
	tsKey, err := vm.internPropKey("toString")
	if err != nil {
		return err
	}
	if arrToString, _, found := vm.getOwnProp(vm.arrayProto, tsKey); found {
		if err := vm.defineOwnProp(taProto.Ref(), tsKey, arrToString, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	// %TypedArray%.from / %TypedArray%.of statics (inherited by the concrete constructors).
	if err := vm.defineMethods(taCtor, map[string]HostFunc{"from": hostTAfrom, "of": typedArrayOfFn}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(taCtor.Ref(), map[string]int{"from": 1, "of": 0}); err != nil {
		return err
	}
	for name, getter := range map[string]HostFunc{
		"buffer": typedArrayPrototypeGetBufferFn, "byteLength": typedArrayPrototypeGetByteLengthFn, "byteOffset": typedArrayPrototypeGetByteOffsetFn, "length": typedArrayPrototypeGetLengthFn,
	} {
		if err := vm.installGetter(taProto.Ref(), name, getter); err != nil {
			return err
		}
	}
	// %TypedArray%.prototype.values + keys + entries; @@iterator === values. taGuard makes each first
	// ValidateTypedArray (a detached / out-of-bounds receiver throws before an iterator is created).
	taProtoVal := value.NewObject(taProto.Ref())
	values, err := vm.defineMethodReturningFn(taProtoVal, "values", typedArrayPrototypeValuesFn)
	if err != nil {
		return err
	}
	keys, err := vm.defineMethodReturningFn(taProtoVal, "keys", typedArrayPrototypeKeysFn)
	if err != nil {
		return err
	}
	entries, err := vm.defineMethodReturningFn(taProtoVal, "entries", typedArrayPrototypeEntriesFn)
	if err != nil {
		return err
	}
	for _, fn := range []value.Value{values, keys, entries} { // each is a 0-length function
		if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
			return err
		}
	}
	if vm.symIterator != 0 {
		if err := vm.defineOwnProp(taProto.Ref(), vm.symIterator, values, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	// %TypedArray%.prototype[@@toStringTag] getter + %TypedArray%[@@species].
	if vm.symToStringTag != 0 {
		tag, err := vm.DefineHostFunc(typedArrayPrototypeGetToStringTagFn)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(tag.Ref(), "get [Symbol.toStringTag]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(tag.Ref(), 0); err != nil { // a built-in getter has own length 0
			return err
		}
		vm.markNonConstructor(tag)
		if err := vm.defineAccessor(taProto.Ref(), vm.symToStringTag, tag, value.Undefined, value.PropConfigurable); err != nil {
			return err
		}
	}
	if err := vm.installSpecies(taCtor, typedArrayGetSpeciesFn); err != nil {
		return err
	}

	// 12 concrete constructors: [[Prototype]] = %TypedArray%, prototype's proto = %TypedArray%.prototype.
	for kind := uint32(0); kind < value.TAKindCount; kind++ {
		c := taCodecs[kind]
		proto, err := vm.newObject()
		if err != nil {
			return err
		}
		vm.writeU32(proto.Ref(), value.ObjProtoOff, taProto.Ref())
		vm.shapeDemote(proto.Ref())
		vm.taProtos[kind] = proto.Ref()
		ctor, err := vm.DefineHostFunc(taCtorFns[kind])
		if err != nil {
			return err
		}
		if err := vm.setFuncName(ctor.Ref(), c.name); err != nil {
			return err
		}
		if err := vm.setFuncLength(ctor.Ref(), 3); err != nil {
			return err
		}
		vm.markSelfCreatesThis(ctor)                             // ToIndex of a non-object length precedes Get(newTarget,"prototype")
		vm.writeU32(ctor.Ref(), value.ObjProtoOff, taCtor.Ref()) // <Type>Array.__proto__ === %TypedArray%
		if err := vm.defineOwnProp(ctor.Ref(), protoKey, proto, 0); err != nil {
			return err
		}
		if err := vm.setProtoCtor(proto, ctor); err != nil {
			return err
		}
		bpe := value.Number(float64(c.width))
		bpeKey := vm.mustKey("BYTES_PER_ELEMENT")
		if err := vm.defineOwnProp(ctor.Ref(), bpeKey, bpe, 0); err != nil {
			return err
		}
		if err := vm.defineOwnProp(proto.Ref(), bpeKey, bpe, 0); err != nil {
			return err
		}
		vm.taCtors[kind] = ctor.Ref()
		if err := vm.DefineGlobal(c.name, ctor); err != nil {
			return err
		}
	}

	// Uint8Array base64/hex (proposal-arraybuffer-base64): statics on the Uint8Array ctor, methods on
	// its prototype — these live only on Uint8Array, not %TypedArray%.
	u8ctor, u8proto := value.NewObject(vm.taCtors[value.TAUint8]), value.NewObject(vm.taProtos[value.TAUint8])
	if err := vm.defineMethods(u8ctor, map[string]HostFunc{"fromBase64": uint8ArrayFromBase64Fn, "fromHex": uint8ArrayFromHexFn}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(u8ctor.Ref(), map[string]int{"fromBase64": 1, "fromHex": 1}); err != nil {
		return err
	}
	if err := vm.defineMethods(u8proto, map[string]HostFunc{
		"toBase64": uint8ArrayPrototypeToBase64Fn, "toHex": uint8ArrayPrototypeToHexFn,
		"setFromBase64": uint8ArrayPrototypeSetFromBase64Fn, "setFromHex": uint8ArrayPrototypeSetFromHexFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(u8proto.Ref(), map[string]int{
		"toBase64": 0, "toHex": 0, "setFromBase64": 1, "setFromHex": 1,
	}); err != nil {
		return err
	}
	// Arm the getter protector (value.ObjTALengthShadowed) only now that every prototype is built:
	// installing the getters defines its keys. The hooks compare against vm.lengthKey and
	// vm.taGetterKeys, interned before any user code runs.
	if vm.lengthKey == 0 {
		if vm.lengthKey, err = vm.internPropKey("length"); err != nil {
			return err
		}
	}
	for i, name := range []string{"byteLength", "byteOffset", "buffer"} {
		if vm.taGetterKeys[i], err = vm.internPropKey(name); err != nil {
			return err
		}
	}
	vm.writeU32(taProto.Ref(), value.ObjFlagsOff, vm.readU32(taProto.Ref(), value.ObjFlagsOff)|value.ObjTAProto)
	vm.shapeDemote(taProto.Ref())
	for _, p := range vm.taProtos {
		vm.writeU32(p, value.ObjFlagsOff, vm.readU32(p, value.ObjFlagsOff)|value.ObjTAKindProto)
		vm.shapeDemote(p)
	}
	return nil
}

// taGetterKey reports whether keyRef is one of the TypedArray getters the protector covers: "length",
// "byteLength", "byteOffset", "buffer".
func (vm *VM) taGetterKey(keyRef uint32) bool {
	return keyRef != 0 && (keyRef == vm.lengthKey || keyRef == vm.taGetterKeys[0] ||
		keyRef == vm.taGetterKeys[1] || keyRef == vm.taGetterKeys[2])
}

// taOwnGetter is taIntrinsicGetter for a [[Get]] whose receiver is objRef itself, nil when objRef is
// no typed array.
func (vm *VM) taOwnGetter(objRef, keyRef uint32) HostFunc {
	if !vm.taGetterKey(keyRef) || vm.typedArrayParts(objRef) == 0 {
		return nil
	}
	return vm.taIntrinsicGetter(objRef, keyRef)
}

// taIntrinsicGetter is the %TypedArray%.prototype getter a [[Get]] of keyRef on the typed array
// objRef provably calls, by the getter protector (value.ObjTALengthShadowed) as the native reads
// check it: objRef unshadowed, its prototype an unshadowed kind prototype, and the kind prototypes
// above it ending at an unshadowed %TypedArray%.prototype. nil when keyRef is no getter key or the
// lookup could end elsewhere. The getter is its Go body: a Go caller entering the kernel through core
// would pay more than the read.
func (vm *VM) taIntrinsicGetter(objRef, keyRef uint32) HostFunc {
	var f HostFunc
	switch {
	case keyRef == 0:
		return nil
	case keyRef == vm.lengthKey:
		f = hostTAlength
	case keyRef == vm.taGetterKeys[0]:
		f = hostTAbyteLength
	case keyRef == vm.taGetterKeys[1]:
		f = hostTAbyteOffset
	case keyRef == vm.taGetterKeys[2]:
		f = hostTAbuffer
	default:
		return nil
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjTALengthShadowed != 0 {
		return nil
	}
	p := vm.readU32(objRef, value.ObjProtoOff)
	if p == 0 || vm.readU32(p, value.ObjFlagsOff)&(value.ObjTAKindProto|value.ObjTALengthShadowed) != value.ObjTAKindProto {
		return nil
	}
	for {
		if p = vm.readU32(p, value.ObjProtoOff); p == 0 {
			return nil
		}
		switch vm.readU32(p, value.ObjFlagsOff) & (value.ObjTAProto | value.ObjTAKindProto | value.ObjTALengthShadowed) {
		case value.ObjTAKindProto:
		case value.ObjTAProto:
			return f
		default:
			return nil
		}
	}
}

// noteTALength records that one of objRef's own getter keys (taGetterKey) appeared, changed or went
// away (or, for a kind prototype, that it was reparented): a typed array or typed-array prototype so
// touched is shadowed for the native getter reads (value.ObjTALengthShadowed). Everything else is
// left alone.
func (vm *VM) noteTALength(objRef uint32) {
	f := vm.readU32(objRef, value.ObjFlagsOff)
	if f&(value.ObjTAKindProto|value.ObjTAProto) != 0 || vm.typedArrayParts(objRef) != 0 {
		vm.writeU32(objRef, value.ObjFlagsOff, f|value.ObjTALengthShadowed)
		vm.shapeDemote(objRef)
	}
}

// joinsTAChain reports whether objRef, an ordinary object given the prototype newProto, can join the
// getter protector (value.ObjTALengthShadowed) as a kind prototype: newProto is a kind prototype or
// %TypedArray%.prototype, unshadowed, and objRef has no entry of a getter key (taGetterKey). Marked so,
// a key that appears there later or a reparenting shadows it as either hook shadows a kind prototype.
func (vm *VM) joinsTAChain(objRef, newProto uint32) bool {
	if newProto == 0 || vm.lengthKey == 0 || vm.readU32(objRef, value.ObjInternalOff) != 0 {
		return false
	}
	if f := vm.readU32(newProto, value.ObjFlagsOff); f&(value.ObjTAKindProto|value.ObjTAProto) == 0 ||
		f&value.ObjTALengthShadowed != 0 {
		return false
	}
	for _, k := range [4]uint32{vm.lengthKey, vm.taGetterKeys[0], vm.taGetterKeys[1], vm.taGetterKeys[2]} {
		if _, _, _, found := vm.ownEntryAny(objRef, k); found {
			return false
		}
	}
	return true
}

// installGetter defines a non-enumerable, configurable accessor `name` with the given host getter.
func (vm *VM) installGetter(objRef uint32, name string, getter HostFunc) error {
	fn, err := vm.DefineHostFunc(getter)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(fn.Ref(), "get "+name); err != nil {
		return err
	}
	if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
		return err
	}
	vm.markNonConstructor(fn)
	return vm.defineAccessor(objRef, vm.mustKey(name), fn, value.Undefined, value.PropConfigurable)
}

// installSpecies adds a configurable `get [Symbol.species]` accessor whose getter returns the receiver.
func (vm *VM) installSpecies(ctor value.Value, get HostFunc) error {
	if vm.symSpecies == 0 {
		return nil
	}
	getter, err := vm.DefineHostFunc(get)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(getter.Ref(), "get [Symbol.species]"); err != nil {
		return err
	}
	if err := vm.setFuncLength(getter.Ref(), 0); err != nil {
		return err
	}
	vm.markNonConstructor(getter)
	return vm.defineAccessor(ctor.Ref(), vm.symSpecies, getter, value.Undefined, value.PropConfigurable)
}
