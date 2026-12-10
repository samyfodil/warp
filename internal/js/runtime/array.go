package runtime

// Arrays. An array is an exotic object: an ordinary object cell whose internal-data slot points to an elements
// cell, a dense growable vector of inline 16-byte Values indexed by array index (or a packed 8-byte form). Growth
// reallocates a larger elements cell and repoints the object's internalRef; the object ref stays stable.

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// maxDenseElems bounds an array's dense backing vector; a store at or beyond it is kept as a named property (capacity*16
// would wrap uint32 in ElemBodySize). Aliases value.MaxDenseElems, the shared source of truth (also the bound for
// hoist.go's packed dense-read address proof, visa.PackedDenseReadAddrProof): never duplicate the number.
const maxDenseElems = value.MaxDenseElems

// newArray builds an array of n elements (all undefined until filled) as a KindObject; array-ness is carried by the
// internal cell's tag.
func (vm *VM) newArray(n uint32) (value.Value, error) {
	return vm.newArrayCell(n, true, value.ExoObjBodySize)
}

// newArrayUnfilled is newArray for a builder that immediately overwrites every slot in [0, n) (OpNewArray). It skips
// the hole prefill, which would mark the cell holey (value.ElemFmtHoley) forever; the lowered literal fill has the same
// property. The caller must write all n slots; n is under maxDenseElems, so cap == n.
func (vm *VM) newArrayUnfilled(n uint32) (value.Value, error) {
	return vm.newArrayCell(n, false, value.ExoObjBodySize)
}

// denseArrayOf is CreateArrayFromList(vals) for a list that fits the dense elements (at most
// maxDenseElems). A fresh array has no own index and writable elements, and CreateDataProperty never
// consults an inherited one, so defining index i is writing slot i, as OpNewArray fills a literal.
func (vm *VM) denseArrayOf(vals []value.Value) (value.Value, error) {
	arr, err := vm.newArrayUnfilled(uint32(len(vals)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, v := range vals {
		vm.setElemAt(elems, uint32(i), v)
	}
	return arr, nil
}

// newArrayCell builds the array in an object cell of bodySize: an array seldom gains an own
// property, so it is born in an exotic cell (value.ExoObjBodySize); Array.prototype, which holds
// the methods, in a plain one.
func (vm *VM) newArrayCell(n uint32, fillHoles bool, bodySize uint32) (value.Value, error) {
	obj, err := vm.newObjectSized(bodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.arrayProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayProto)
	}
	// A length beyond the dense ceiling (`new Array(2**31)`) is a length-only array: the physical allocation is capped.
	physCap := min(n, maxDenseElems)
	elems, err := vm.mem.Alloc(value.TagElements, value.ElemBodySize(physCap))
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(elems, value.ElemLengthOff, n)
	vm.writeU32(elems, value.ElemCapOff, physCap)
	if fillHoles {
		for i := uint32(0); i < physCap; i++ {
			vm.setElemAt(elems, i, value.Hole)
		}
	}
	vm.setObjInternal(obj.Ref(), elems)
	return obj, nil
}

// newArrayReserve is OpNewArrayRes: `[]` born with `reserve` spare slots past length 0, so the pushes the compiler saw
// coming land in existing capacity. To JS it is exactly `[]`; every spare slot is a true hole (the [length, cap)
// invariant), and the format stays ElemFmtPacked. The spare slots are speculative and yield to the budget: reserve is
// clamped to bytecode.MaxArrayReserve and the cell is born exact when the heap is at 3/4 of its cap (arrayReserveRoom)
// or the reserved cell does not fit.
func (vm *VM) newArrayReserve(reserve uint32) (value.Value, error) {
	reserve = min(reserve, bytecode.MaxArrayReserve)
	if reserve == 0 || !vm.arrayReserveRoom(uintptr(reserve)*value.ElemSlotSize) {
		return vm.newArrayUnfilled(0)
	}
	obj, err := vm.newObjectSized(value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.arrayProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayProto)
	}
	elems, err := vm.mem.Alloc(value.TagElements, value.ElemBodySize(reserve))
	if err == mem.ErrOutOfMemory {
		reserve = 0
		elems, err = vm.mem.Alloc(value.TagElements, value.ElemBodySize(0))
	}
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(elems, value.ElemCapOff, reserve)
	for i := range reserve {
		vm.setElemAt(elems, i, value.Hole)
	}
	vm.setObjInternal(obj.Ref(), elems)
	return obj, nil
}

// arrayReserveRoom reports whether `extra` speculative bytes may be taken while the heap stays under 3/4 of the cap.
func (vm *VM) arrayReserveRoom(extra uintptr) bool {
	c := vm.mem.Cap()
	return vm.mem.Used()+extra <= c-c/4
}

// arrayElements returns objRef's dense elements-cell ref, or 0 (a plain object or a dict-mode array).
func (vm *VM) arrayElements(objRef uint32) uint32 {
	internal := vm.objInternal(objRef)
	if internal != 0 && vm.mem.Cell(mem.Ref(internal)).Tag == value.TagElements {
		return internal
	}
	return 0
}

// arrayInternal returns objRef's element store (dense TagElements or sparse TagArrayDict) and whether it is sparse.
func (vm *VM) arrayInternal(objRef uint32) (cell uint32, dict bool) {
	internal := vm.objInternal(objRef)
	if internal == 0 {
		return 0, false
	}
	switch vm.mem.Cell(mem.Ref(internal)).Tag {
	case value.TagElements:
		return internal, false
	case value.TagArrayDict:
		return internal, true
	}
	return 0, false
}

func (vm *VM) arrayDict(objRef uint32) uint32 {
	if cell, dict := vm.arrayInternal(objRef); dict {
		return cell
	}
	return 0
}

// opAppendSpread appends every value src produces onto the array dst, in order (OpAppendSpread). Each value lands with
// CreateDataPropertyOrThrow (listAppendFast), never [[Set]] (13.2.4.1 step 2.e.iv), so an inherited index accessor
// cannot hijack the build.
func (vm *VM) opAppendSpread(dst, src value.Value, s errSite) error {
	// Fast path: when the iteration is provably the pristine intrinsic Array-values protocol (the predicate for-of's
	// indexed fast path uses), a dense copy is observably identical to driving it.
	if srcElems := vm.spreadDenseElems(src); srcElems != 0 {
		n := int(vm.readU32(srcElems, value.ElemLengthOff))
		for lo := 0; lo < n; {
			hi, err := vm.pollBlockAt(lo, n)
			if err != nil {
				return err
			}
			for i := lo; i < hi; i++ {
				if err := vm.listAppendFast(dst, vm.elemAt(srcElems, uint32(i))); err != nil {
					return err
				}
			}
			lo = hi
		}
		return nil
	}
	// General iterable: drive the iterator protocol. A non-iterable source is a TypeError. [[NextMethod]] is captured once
	// (7.4.2 step 5).
	iter, next, err := vm.getIteratorRecordAt(src, s)
	if err != nil {
		return err
	}
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		val, done, err := vm.iterBindStep(iter, next, false) // a built-in iterator's step builds no result
		if err != nil || done {
			return err
		}
		if err := vm.listAppendFast(dst, val); err != nil {
			return err
		}
	}
}

// opAppendElem is ArrayAccumulation for one ElementList entry appended to a literal under construction (OpAppendElem),
// emitted once a spread has made the length non-static. 13.2.4.1 step 5 is CreateDataPropertyOrThrow: a define that
// never consults the prototype chain. A hole is the Elision production: its only step is
// `Set(array, "length", nextIndex + padding)`, creating no property and running no inherited setter.
func (vm *VM) opAppendElem(dst, v value.Value) error {
	if v.IsMissing() {
		elems := vm.arrayElements(dst.Ref())
		if elems == 0 {
			return nil
		}
		return vm.setSeqLengthThrow(dst.Ref(), int64(vm.readU32(elems, value.ElemLengthOff))+1)
	}
	return vm.listAppendFast(dst, v)
}

// spreadDenseElems returns src's elements-cell ref when spreading src is observably a straight dense copy, or 0 when
// the iterator protocol must run. Both are required: the pristine Array-values protocol (forOfArrayFastEligible), and
// every slot in [0, length) a present plain value (densePlainRun), since a hole walks the prototype chain and an
// accessor runs a getter. Before builtins are installed an array is iterated directly, so the path is unconditional.
func (vm *VM) spreadDenseElems(src value.Value) uint32 {
	if !src.IsObjectLike() {
		return 0
	}
	elems := vm.arrayElements(src.Ref())
	if elems == 0 {
		return 0
	}
	if vm.symIterator != 0 && !vm.forOfArrayFastEligible(src) {
		return 0
	}
	if !vm.densePlainRun(elems) {
		return 0
	}
	return elems
}

// densePlainRun reports whether every index in [0, length) is a present plain slot: no sparse tail past capacity, no
// hole, no promoted slot. O(1) for a packed cell (a clear holey bit promises plain KindNumbers).
func (vm *VM) densePlainRun(elemsRef uint32) bool {
	length, capacity := vm.readU32(elemsRef, value.ElemLengthOff), vm.readU32(elemsRef, value.ElemCapOff)
	if length > capacity {
		return false
	}
	if vm.elemFmt(elemsRef)&value.ElemFmtHoleyBit == 0 {
		return true
	}
	for i := uint32(0); i < length; i++ {
		if s := vm.rawSlot(elemsRef, i); s.IsMissing() || s.IsElemDesc() {
			return false
		}
	}
	return true
}

func (vm *VM) setElem8(elemsRef, i uint32, bits uint64) {
	vm.mem.WriteU64(mem.Ref(elemsRef), elemOff8(i), bits)
}

// setElemFmt stamps the format code, leaving the rest of Aux alone. Aux is never traced, so no write barrier.
func (vm *VM) setElemFmt(elemsRef uint32, fmt uint16) { vm.heap.SetElemFmt(elemsRef, fmt) }

// densePresent reports whether index i is a present own dense element: the question every absent-index rule turns on
// ([[Set]]'s prototype walk, `in`, delete, defineProperty). It is not `!rawSlot(i).IsMissing()`: a packed cell has no hole
// representation, so its slack [length, cap) reads as live elements and must be bounded by length. A 16-byte cell
// keeps its slack stamped Hole (INV-READ), so the Missing test is exact there.
func (vm *VM) densePresent(elemsRef, i uint32) bool {
	if i >= vm.readU32(elemsRef, value.ElemCapOff) {
		return false
	}
	if vm.stride8(elemsRef) {
		return i < vm.readU32(elemsRef, value.ElemLengthOff)
	}
	return !vm.rawSlot(elemsRef, i).IsMissing()
}

// unpack8 converts a packed cell to the 16-byte {kind, payload} form in place and lands it on ElemFmtHoley. Sound
// without a realloc because the cell was allocated with 16-byte-per-slot capacity (see value.ElemFmtDouble), and
// top-down: 16-byte slot i covers packed payloads 2i-1 and 2i, none still to be read. Idempotent; the elements ref
// does not move.
func (vm *VM) unpack8(elemsRef uint32) {
	if !vm.stride8(elemsRef) {
		return
	}
	// Convert by domain, not stride: a double cell's payload is the f64 bits and copies through, an ElemFmtInt32 payload is
	// a sign-extended int32 and must be converted. It widens to a plain KindNumber, not KindSmi (a VM/emulator-tier representation).
	dbl := vm.payloadIsDouble(elemsRef)
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	for i := int64(length) - 1; i >= 0; i-- {
		bits := vm.elem8(elemsRef, uint32(i))
		if !dbl {
			bits = math.Float64bits(float64(int32(uint32(bits))))
		}
		vm.mem.WriteSlot(elemAddr(elemsRef, uint32(i)), [2]uint64{value.KindNumber, bits})
	}
	// The array is 16-byte from here on; the holey bit is set-only and the store that forced this is a non-number, so
	// landing on ElemFmtHoley keeps the codes consistent (the Double -> Holey lattice is monotone, Holey the top).
	vm.setElemFmt(elemsRef, value.ElemFmtHoley)
	// Restore the 16-byte invariant: slots in [length, cap) must read as true holes. A packed cell's slack is
	// meaningless, and stale 8-byte data could look like KindNumber to a later length extension.
	capn := vm.readU32(elemsRef, value.ElemCapOff)
	for i := length; i < capn; i++ {
		vm.mem.WriteSlot(elemAddr(elemsRef, i), value.Hole.Pair())
	}
}

// elemAt reads the value at array index i, dereferencing a promoted slot. An index at or beyond the dense capacity reads
// undefined (`length` can exceed `cap` for a sparse array; the tail's values live as named properties).
func (vm *VM) elemAt(elemsRef, i uint32) value.Value {
	if i >= vm.readU32(elemsRef, value.ElemCapOff) {
		return value.Undefined
	}
	s := vm.rawSlot(elemsRef, i)
	if s.IsElemDesc() {
		return vm.descValue(s.Ref())
	}
	if s.IsMissing() {
		return value.Undefined
	}
	if s.Kind == value.KindSmi {
		// KindSmi is canonicalized back to KindNumber at every edge of the Smi domain, and elemAt is that edge for an
		// ElemFmtInt32 cell: a Smi escaping here breaks raw two-word comparisons (Object.is, test262's assert.sameValue).
		// Only the bytecode tier pays the convert; the native fast path reads the raw int payload.
		return value.Number(float64(int32(s.Payload)))
	}
	return s
}

// newArrayLen creates an array of the given logical length, throwing RangeError past 2^32-1 (ArrayCreate(len)).
func (vm *VM) newArrayLen(length int64) (value.Value, error) {
	if length < 0 || length > 4294967295 {
		return value.Undefined, &ThrownError{Value: mustError(vm, "RangeError", "Invalid array length")}
	}
	return vm.newArray(uint32(length))
}

// arrayElementAt reads array index i with sparse awareness: the dense region via elemAt, the sparse tail via the named
// property. The caller passes i < length.
func (vm *VM) arrayElementAt(objRef, elems, i uint32) value.Value {
	if i < vm.readU32(elems, value.ElemCapOff) {
		return vm.elemAt(elems, i)
	}
	key, err := vm.internPropKey(strconv.FormatUint(uint64(i), 10))
	if err != nil {
		return value.Undefined
	}
	if v, _, found := vm.getOwnProp(objRef, key); found {
		return v
	}
	return value.Undefined
}

// setElemAt writes the raw slot at index i (a plain value, no promotion); the attribute-aware writers are setArrayElem
// ([[Set]]) and writeElem ([[DefineOwnProperty]]). It is the VM tier's sole raw writer of a TagElements slot and so the
// holey-bit choke point: a non-number landing in [0, length) marks the cell holey (value.ElemFmtHoley); stores at
// i >= length must not. KindSmi is not accepted: the bit promises a plain KindNumber kind word.
func (vm *VM) setElemAt(elemsRef, i uint32, v value.Value) {
	// One format read serves both the stride dispatch and the holey mark; a plain-number store pays only that read.
	f := vm.elemFmt(elemsRef)
	if v.Kind == value.KindSmi {
		// Heap residency of a Smi is allowed (value.KindSmi's doc); canonicalize to the f64 this function is written against.
		v = value.Number(float64(int32(v.Payload)))
	}
	if v.Kind == value.KindNumber {
		// Domain, not stride: this arm writes raw f64 bits, so it admits only the double format; an ElemFmtInt32 cell falls to
		// the else-arm and unpack8s. Do not fold it into a stride test.
		if f&value.ElemFmtDoubleBit != 0 {
			vm.setElem8(elemsRef, i, v.Payload)
			return
		}
		if f&value.ElemFmtIntBit != 0 {
			// The int arm. An int32-exact value stays in the format; anything else (fraction, past int32, NaN/Inf, -0) widens the
			// cell to double in place and takes the double arm (Int -> Double -> Holey, each one-way).
			if n, ok := int32ExactBits(v.Payload); ok {
				vm.setElem8(elemsRef, i, uint64(int64(n)))
				return
			}
			vm.widenIntToDouble(elemsRef)
			vm.setElem8(elemsRef, i, v.Payload)
			return
		}
	} else {
		// Stride: any 8-byte cell must widen before a non-number can be stored.
		if f&value.ElemFmtStrideBits != 0 {
			// Anything but a plain number forces the in-place widening first; unpack8 lands on ElemFmtHoley, so the in-range mark is done.
			vm.unpack8(elemsRef)
		} else if i < vm.readU32(elemsRef, value.ElemLengthOff) {
			vm.setElemFmt(elemsRef, f|value.ElemFmtHoleyBit)
		}
	}
	vm.mem.Barrier(mem.Ref(elemsRef))
	vm.mem.WriteSlot(elemAddr(elemsRef, i), v.Pair())
}

// int32ExactBits reports whether f64 bits are exactly representable in an ElemFmtInt32 slot (NaN and -0 are rejected).
func int32ExactBits(bits uint64) (int32, bool) {
	f := math.Float64frombits(bits)
	if f != math.Trunc(f) || !(f >= -2147483648 && f <= 2147483647) {
		return 0, false
	}
	if f == 0 && math.Signbit(f) {
		return 0, false
	}
	return int32(f), true
}

// widenIntToDouble rewrites an ElemFmtInt32 cell's payloads as f64 bits in place. Same stride, so no realloc or object
// ref is needed; the slack past `length` is meaningless for an 8-byte cell and left alone.
func (vm *VM) widenIntToDouble(elemsRef uint32) {
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	for i := uint32(0); i < length; i++ {
		vm.setElem8(elemsRef, i, math.Float64bits(float64(int32(uint32(vm.elem8(elemsRef, i))))))
	}
	vm.setElemFmt(elemsRef, value.ElemFmtDouble)
}

// markElemsHoley sets the holey bit (never cleared). Its one caller runs after unpack8, so the double bit is clear and
// this yields ElemFmtHoley, never the unassigned code 3.
func (vm *VM) markElemsHoley(elemsRef uint32) {
	vm.setElemFmt(elemsRef, vm.elemFmt(elemsRef)|value.ElemFmtHoleyBit)
}

// growElemLength extends the elements cell's logical length, the second half of the holey-bit contract: setElemAt only
// sees stores in range at store time, so a slot written at i >= length is judged here when the length brings it into
// range. Only the one-slot append whose new slot holds a plain number stays packed; any larger jump marks. Not for a
// shrink or a fresh cell's length init.
// storedAtOld says the caller just wrote slot[old]. It is passed, not inferred: rawSlot synthesises KindNumber for every
// slot of a packed cell, so an inferred test is a tautology and packed slack was handed out as a live element:
//
//	var a=[1,2,3]; a.push(4); a.length=5;   // a[4] must be undefined
//
// Pass false when in doubt: it merely unpacks a cell that might not have needed it. True on an unwritten slot is wrong.
func (vm *VM) growElemLength(elemsRef, newLen uint32, storedAtOld bool) {
	old := vm.readU32(elemsRef, value.ElemLengthOff)
	// IsNumber, not `== KindNumber`: an ElemFmtInt32 cell's rawSlot yields a KindSmi, and a plain int is a plain number here.
	appendOne := storedAtOld && newLen == old+1 && old < vm.readU32(elemsRef, value.ElemCapOff) &&
		vm.rawSlot(elemsRef, old).IsNumber()
	if !appendOne {
		// A packed cell must widen here, not merely mark: its slack is raw f64 bits. The proven one-slot append is exempt (slot[old]
		// was just written).
		vm.unpack8(elemsRef)
		vm.markElemsHoley(elemsRef)
	}
	if old == 0 && newLen > 0 {
		vm.dropIdxMemo()
	}
	vm.writeU32(elemsRef, value.ElemLengthOff, newLen)
}

// elemFlags returns index i's attribute flags: the promoted slot's own, else the default data attributes.
func (vm *VM) elemFlags(elemsRef, i uint32) uint32 {
	if s := vm.rawSlot(elemsRef, i); s.IsElemDesc() {
		return vm.readU32(s.Ref(), value.ElemDescFlagsOff)
	}
	return value.DefaultDataAttrs
}

func (vm *VM) setDescValue(descRef uint32, v value.Value) {
	vm.mem.Barrier(mem.Ref(descRef))
	vm.mem.WriteSlot(mem.Ref(descRef)+mem.CellHeaderSize+value.ElemDescValueOff, v.Pair())
}

// writeElem stores v with attribute flags at index i. Default attributes keep a plain inline slot; any other promotes to a TagElemDesc cell.
func (vm *VM) writeElem(elemsRef, i uint32, v value.Value, flags uint32) error {
	s := vm.rawSlot(elemsRef, i)
	if flags == value.DefaultDataAttrs {
		vm.setElemAt(elemsRef, i, v)
		return nil
	}
	if s.IsElemDesc() {
		vm.setDescValue(s.Ref(), v)
		vm.writeU32(s.Ref(), value.ElemDescFlagsOff, flags)
		return nil
	}
	cell, err := vm.mem.Alloc(value.TagElemDesc, value.ElemDescBodySize)
	if err != nil {
		return err
	}
	vm.setDescValue(cell, v)
	vm.writeU32(cell, value.ElemDescFlagsOff, flags)
	vm.setElemAt(elemsRef, i, value.NewElemDesc(cell))
	return nil
}

// defineElem is [[DefineOwnProperty]] for a dense array index with a data/generic descriptor. An existing element
// (isNew false) is validated against its current attributes and only specified ones apply; a new property defaults
// unspecified attributes to false. Returns false on an incompatible redefine (no throw, like validateRedefine).
func (vm *VM) defineElem(elemsRef, idx uint32, d descFields, isNew bool) (bool, error) {
	cur := vm.elemAt(elemsRef, idx)
	flags := vm.elemFlags(elemsRef, idx)
	if !isNew && flags&value.PropConfigurable == 0 {
		switch {
		case d.hasConfig && d.configurable:
			return false, nil
		case d.hasEnum && d.enumerable != (flags&value.PropEnumerable != 0):
			return false, nil
		case flags&value.PropWritable == 0 && d.hasWritable && d.writable:
			return false, nil
		case flags&value.PropWritable == 0 && d.hasValue && !vm.sameValue(d.value, cur):
			return false, nil
		}
	}
	if isNew {
		flags, cur = 0, value.Undefined
	}
	flags = setFlag(flags, value.PropWritable, d.hasWritable, d.writable)
	flags = setFlag(flags, value.PropEnumerable, d.hasEnum, d.enumerable)
	flags = setFlag(flags, value.PropConfigurable, d.hasConfig, d.configurable)
	if d.hasValue {
		cur = d.value
	}
	return true, vm.writeElem(elemsRef, idx, cur, flags)
}

// defineDictElem is defineElem for a sparse (dictionary) index; it repoints the object's internal ref if the dict grows.
func (vm *VM) defineDictElem(objRef, dictRef, idx uint32, d descFields, isNew bool) (bool, error) {
	cur, flags, _ := vm.dictGet(dictRef, idx)
	if !isNew && flags&value.PropConfigurable == 0 {
		switch {
		case d.hasConfig && d.configurable:
			return false, nil
		case d.hasEnum && d.enumerable != (flags&value.PropEnumerable != 0):
			return false, nil
		case flags&value.PropWritable == 0 && d.hasWritable && d.writable:
			return false, nil
		case flags&value.PropWritable == 0 && d.hasValue && !vm.sameValue(d.value, cur):
			return false, nil
		}
	}
	if isNew {
		flags, cur = 0, value.Undefined
	}
	flags = setFlag(flags, value.PropWritable, d.hasWritable, d.writable)
	flags = setFlag(flags, value.PropEnumerable, d.hasEnum, d.enumerable)
	flags = setFlag(flags, value.PropConfigurable, d.hasConfig, d.configurable)
	if d.hasValue {
		cur = d.value
	}
	nd, err := vm.dictSet(dictRef, idx, cur, flags)
	if err != nil {
		return false, err
	}
	if nd != dictRef {
		vm.setObjInternal(objRef, nd)
	}
	return true, nil
}

// arraySetIntegrity applies SetIntegrityLevel to an array's exotic own properties (dense elements and "length"), which
// the entry-chain walk of Object.seal/freeze misses.
func (vm *VM) arraySetIntegrity(elemsRef uint32, freeze bool) error {
	end := vm.readU32(elemsRef, value.ElemCapOff)
	if l := vm.readU32(elemsRef, value.ElemLengthOff); l < end {
		end = l
	}
	d := descFields{hasConfig: true, configurable: false}
	if freeze {
		d.hasWritable, d.writable = true, false
	}
	for i := uint32(0); i < end; i++ {
		if vm.rawSlot(elemsRef, i).IsMissing() {
			continue
		}
		if _, err := vm.defineElem(elemsRef, i, d, false); err != nil {
			return err
		}
	}
	if freeze {
		vm.setArrayLengthWritableFlag(elemsRef, false)
	}
	return nil
}

// arrayIntegrityHolds reports whether an array's dense elements (and, when freeze, "length") satisfy the integrity level.
func (vm *VM) arrayIntegrityHolds(elemsRef uint32, freeze bool) bool {
	if freeze && vm.arrayLengthWritable(elemsRef) {
		return false
	}
	end := vm.readU32(elemsRef, value.ElemCapOff)
	if l := vm.readU32(elemsRef, value.ElemLengthOff); l < end {
		end = l
	}
	for i := uint32(0); i < end; i++ {
		if vm.rawSlot(elemsRef, i).IsMissing() {
			continue
		}
		f := vm.elemFlags(elemsRef, i)
		if f&value.PropConfigurable != 0 || (freeze && f&value.PropWritable != 0) {
			return false
		}
	}
	return true
}

// dictSetIntegrity is arraySetIntegrity for a sparse (dictionary) array.
func (vm *VM) dictSetIntegrity(dictRef uint32, freeze bool) {
	for _, idx := range vm.dictSortedKeys(dictRef) {
		b, _ := vm.dictFind(dictRef, idx)
		f := vm.adFlags(dictRef, b) &^ value.PropConfigurable
		if freeze {
			f &^= value.PropWritable
		}
		vm.writeU32(dictRef, adBucketOff(b)+value.ADFlagOff, f)
	}
	if freeze {
		vm.setArrayLengthWritableFlag(dictRef, false)
	}
}

func (vm *VM) dictIntegrityHolds(dictRef uint32, freeze bool) bool {
	if freeze && vm.arrayLengthWritable(dictRef) {
		return false
	}
	for _, idx := range vm.dictSortedKeys(dictRef) {
		_, f, _ := vm.dictGet(dictRef, idx)
		if f&value.PropConfigurable != 0 || (freeze && f&value.PropWritable != 0) {
			return false
		}
	}
	return true
}

// dataDescriptor is the descFields for CreateDataProperty(_, _, v): all attributes true.
func dataDescriptor(v value.Value) descFields {
	return descFields{
		hasValue: true, value: v,
		hasWritable: true, writable: true,
		hasEnum: true, enumerable: true,
		hasConfig: true, configurable: true,
	}
}

// setFlag returns flags with bit set to on when present, otherwise unchanged.
func setFlag(flags, bit uint32, present, on bool) uint32 {
	if !present {
		return flags
	}
	if on {
		return flags | bit
	}
	return flags &^ bit
}

// restElements builds a fresh array of src's dense elements from index start onward (`[a, ...r]`, OpRestArray); a
// non-array or short source yields an empty array.
func (vm *VM) restElements(src value.Value, start uint32) (value.Value, error) {
	var n, srcElems uint32
	if src.IsObjectLike() {
		if e := vm.arrayElements(src.Ref()); e != 0 {
			if length := vm.readU32(e, value.ElemLengthOff); length > start {
				n, srcElems = length-start, e
			}
		}
	}
	arr, err := vm.newArray(n)
	if err != nil {
		return value.Undefined, err
	}
	if n > 0 {
		dst := vm.arrayElements(arr.Ref())
		for i := uint32(0); i < n; i++ {
			vm.setElemAt(dst, i, vm.elemAt(srcElems, start+i))
		}
	}
	return arr, nil
}

// setArrayElem stores v at array index idx, growing the elements cell when idx is past capacity and extending length
// (filling the gap with holes) when idx is at or past it.
func (vm *VM) setArrayElem(objRef, elemsRef, idx uint32, v value.Value) (bool, error) {
	if idx >= maxDenseElems {
		// Far past the dense region: store as a named property (defineOwnProp, not setMember, which would recurse back here)
		// and advance the length, so length exceeds cap; read paths resolve [cap, length) via the named lookup.
		key, err := vm.internPropKey(strconv.FormatUint(uint64(idx), 10))
		if err != nil {
			return false, err
		}
		if _, _, _, found := vm.ownEntry(objRef, key); !found {
			if handled, ok, herr := vm.arraySetInherited(objRef, idx, v); handled || herr != nil {
				return ok, herr
			}
		}
		if err := vm.defineOwnProp(objRef, key, v, value.DefaultDataAttrs); err != nil {
			return false, err
		}
		if idx >= vm.readU32(elemsRef, value.ElemLengthOff) {
			vm.growElemLength(elemsRef, idx+1, false)
		}
		return true, nil
	}
	// An accessor (or attributed data property) defined on an index via defineProperty lives as a named entry, either a
	// hole inside the dense region or in the sparse tail [cap, length). Route [[Set]] there so a setter runs and
	// [[Writable]] is honored. The count > 0 gate matters: the probe formats the index into a string and interns it, so on
	// an array with no named entries (notably `new Array(n)` past arrayDictMaxGap, born with cap 0) every store would
	// pay it. arrayHoleResolvable (stdlib_methods.go) gates the same question the same way.
	if count, _ := vm.objCountAndExtensible(objRef); count > 0 {
		if l := vm.readU32(elemsRef, value.ElemLengthOff); idx < l && !vm.densePresent(elemsRef, idx) {
			key, err := vm.internPropKey(strconv.FormatUint(uint64(idx), 10))
			if err != nil {
				return false, err
			}
			if _, _, _, found := vm.ownEntry(objRef, key); found {
				return vm.setPropResult(objRef, key, v)
			}
		}
	}
	// OrdinarySet: an absent own index consults the prototype chain before creating the element (an inherited setter runs
	// with this = the array, an inherited non-writable property rejects, an inherited writable data property shadows).
	// Guarded by the memoized protoChainIndexed. This runs before the extensibility/length-writability rejection, which
	// govern creation only.
	if !vm.densePresent(elemsRef, idx) {
		if handled, ok, err := vm.arraySetInherited(objRef, idx, v); handled || err != nil {
			return ok, err
		}
	}
	// Creation rejections: an absent index is a fresh own property wherever it sits, so a non-extensible array rejects it,
	// including a hole below length. Growing the length additionally needs the length writable.
	if !vm.densePresent(elemsRef, idx) && !vm.isExtensible(objRef) {
		return false, nil
	}
	if idx >= vm.readU32(elemsRef, value.ElemLengthOff) && !vm.arrayLengthWritable(elemsRef) {
		return false, nil
	}
	if idx >= vm.readU32(elemsRef, value.ElemCapOff) {
		// A store that would gap-fill far past capacity makes the array mostly holes: transition to sparse dictionary elements
		// (V8's ShouldConvertToSlowElements) so storage stays O(present). The dict then owns the array.
		if idx-vm.readU32(elemsRef, value.ElemCapOff) >= arrayDictMaxGap {
			dict, err := vm.convertToDict(objRef, elemsRef)
			if err != nil {
				return false, err
			}
			return vm.dictArraySet(objRef, dict, idx, v)
		}
		grown, err := vm.growElements(objRef, elemsRef, idx+1)
		if err != nil {
			return false, err
		}
		elemsRef = grown
	}
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	if idx < length {
		if s := vm.rawSlot(elemsRef, idx); s.IsElemDesc() {
			if vm.readU32(s.Ref(), value.ElemDescFlagsOff)&value.PropWritable == 0 {
				return false, nil
			}
			vm.setDescValue(s.Ref(), v)
			return true, nil
		}
	}
	for j := length; j < idx; j++ {
		vm.setElemAt(elemsRef, j, value.Hole)
	}
	vm.setElemAt(elemsRef, idx, v)
	if idx >= length {
		vm.growElemLength(elemsRef, idx+1, true)
	}
	return true, nil
}

// materializeDenseSlot physically backs index idx of a dense array for the define path (capacity growth or the dict
// transition, gap hole-fill, an undefined value, the length extension) with no [[Set]] semantics: [[DefineOwnProperty]]
// never consults the prototype chain or runs setters (reflect.go has validated extensibility and length writability).
// Routing through setArrayElem let an inherited non-writable index reject the materialization (15.2.3.6-4-192).
func (vm *VM) materializeDenseSlot(objRef, elemsRef, idx uint32) error {
	if idx >= vm.readU32(elemsRef, value.ElemCapOff) {
		if idx-vm.readU32(elemsRef, value.ElemCapOff) >= arrayDictMaxGap {
			dict, err := vm.convertToDict(objRef, elemsRef)
			if err != nil {
				return err
			}
			if idx >= vm.readU32(dict, value.ADLengthOff) {
				vm.writeU32(dict, value.ADLengthOff, idx+1)
			}
			return nil
		}
		grown, err := vm.growElements(objRef, elemsRef, idx+1)
		if err != nil {
			return err
		}
		elemsRef = grown
	}
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	for j := length; j < idx; j++ {
		vm.setElemAt(elemsRef, j, value.Hole)
	}
	vm.setElemAt(elemsRef, idx, value.Undefined)
	if idx >= length {
		vm.growElemLength(elemsRef, idx+1, true)
	}
	return nil
}

// growElements reallocates the elements cell to at least minCap slots (doubling), copies the live elements, repoints
// objRef's internalRef and returns the new ref; the object ref does not change.
func (vm *VM) growElements(objRef, elemsRef, minCap uint32) (uint32, error) {
	// Cap at maxDenseElems so the doubling can't overflow ElemBodySize.
	oldCap := vm.readU32(elemsRef, value.ElemCapOff)
	newCap := min(max(oldCap*2, minCap, 4), maxDenseElems)
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	grown, err := vm.mem.Alloc(value.TagElements, value.ElemBodySize(newCap))
	if err != nil {
		return 0, err
	}
	vm.writeU32(grown, value.ElemLengthOff, length)
	vm.writeU32(grown, value.ElemCapOff, newCap)
	vm.writeU32(grown, value.ElemFlagsOff, vm.readU32(elemsRef, value.ElemFlagsOff))
	// Carry the format: a realloc births a cell with Aux zeroed (ElemFmtPacked), so a grown double cell would be read at
	// stride 16 and a holey cell would lose its holey bit. It must happen before the copy loop (setElemAt dispatches on
	// the destination's format).
	vm.setElemFmt(grown, vm.elemFmt(elemsRef))
	// Copy only the physically-dense slots: for a sparse array `length` exceeds the old cap.
	copyN := min(oldCap, newCap)
	for j := uint32(0); j < copyN; j++ {
		vm.setElemAt(grown, j, vm.rawSlot(elemsRef, j))
	}
	// The tail is hole-filled only for a 16-byte cell, where "[length, cap) reads as a true hole" is the invariant. A packed
	// cell's slack stays raw (a fill would unpack the cell we just grew); unpack8 hole-fills it if the format ends.
	if !vm.stride8(grown) {
		for j := copyN; j < newCap; j++ {
			vm.setElemAt(grown, j, value.Hole)
		}
	}
	vm.setObjInternal(objRef, grown)
	return grown, nil
}

func (vm *VM) arrayLengthWritable(elemsRef uint32) bool {
	return vm.readU32(elemsRef, value.ElemFlagsOff)&value.ArrayLengthNonWritable == 0
}

func (vm *VM) setArrayLengthWritableFlag(elemsRef uint32, writable bool) {
	f := vm.readU32(elemsRef, value.ElemFlagsOff)
	if writable {
		f &^= value.ArrayLengthNonWritable
	} else {
		f |= value.ArrayLengthNonWritable
	}
	vm.writeU32(elemsRef, value.ElemFlagsOff, f)
}

// setArrayLength implements the ordinary [[Set]] of `arr.length` via ArraySetLength. Returns ok=false on a rejected set.
func (vm *VM) setArrayLength(objRef, elemsRef uint32, newLenV value.Value) (bool, error) {
	// [[Set]] of "length": a non-writable length rejects up front, without coercing the value, even if unchanged (the
	// same-value leniency is a [[DefineOwnProperty]] rule).
	if !vm.arrayLengthWritable(elemsRef) {
		return false, nil
	}
	return vm.arraySetLength(objRef, elemsRef, descFields{hasValue: true, value: newLenV})
}

// arraySetLength is the spec ArraySetLength(A, Desc): validates the value (ToUint32 round-trip, RangeError), honours
// [[Writable]], extends with holes or truncates top-down, stopping at the highest non-configurable element.
func (vm *VM) arraySetLength(objRef, elemsRef uint32, d descFields) (bool, error) {
	if d.hasGet || d.hasSet {
		return false, nil
	}
	// Steps 3-5: coerce [[Value]] and reject a non-uint32 length with RangeError before any attribute validation.
	hasNewLen := false
	var newLen uint32
	if d.hasValue {
		// The spec coerces twice (ToUint32 then ToNumber), so a user valueOf runs twice; RangeError if the two disagree.
		u, err := vm.toNumberErr(d.value)
		if err != nil {
			return false, err
		}
		newLen = value.ToUint32(u)
		num, err := vm.toNumberErr(d.value)
		if err != nil {
			return false, err
		}
		if float64(newLen) != num {
			return false, vm.throwRange("Invalid array length")
		}
		hasNewLen = true
	}
	if (d.hasConfig && d.configurable) || (d.hasEnum && d.enumerable) {
		return false, nil
	}
	writable := vm.arrayLengthWritable(elemsRef)
	if d.hasWritable && d.writable && !writable {
		return false, nil
	}
	applyWritable := func() {
		if d.hasWritable && !d.writable {
			vm.setArrayLengthWritableFlag(elemsRef, false)
		}
	}
	if !hasNewLen {
		applyWritable()
		return true, nil
	}
	oldLen := vm.readU32(elemsRef, value.ElemLengthOff)
	if newLen == oldLen {
		applyWritable()
		return true, nil
	}
	if !writable {
		return false, nil
	}
	if newLen > oldLen {
		vm.growElemLength(elemsRef, newLen, false)
		applyWritable()
		return true, nil
	}
	var full bool
	if vm.mem.Cell(mem.Ref(elemsRef)).Tag == value.TagArrayDict {
		_, full = vm.dictShrinkTo(elemsRef, newLen)
	} else {
		_, full = vm.arrayShrinkTo(objRef, elemsRef, newLen)
	}
	applyWritable()
	return full, nil
}

// dictShrinkTo truncates a sparse array to newLen: it deletes every configurable index above the highest
// non-configurable one in [newLen, oldLen) (ArraySetLength), then sets length. Returns the achieved length and success.
func (vm *VM) dictShrinkTo(dictRef, newLen uint32) (uint32, bool) {
	keys := vm.dictSortedKeys(dictRef)
	achieved := newLen
	for _, k := range keys {
		if k >= newLen {
			if _, flags, _ := vm.dictGet(dictRef, k); flags&value.PropConfigurable == 0 {
				achieved = k + 1
			}
		}
	}
	for _, k := range keys {
		if k >= achieved {
			vm.dictDelete(dictRef, k)
		}
	}
	vm.writeU32(dictRef, value.ADLengthOff, achieved)
	return achieved, achieved == newLen
}

// arraySetInherited implements OrdinarySet's prototype walk for an absent own array index. handled=true means the walk
// consumed the [[Set]] (an inherited setter ran, an inherited non-writable property or setter-less accessor rejected, or
// a proxy trap ran); handled=false means the caller creates the own element. Callers gate on protoChainIndexed; the
// walk must see both named entries and dense/ElemDesc slots of an array ancestor (Array.prototype[1] = 5).
func (vm *VM) arraySetInherited(objRef, idx uint32, v value.Value) (handled, ok bool, err error) {
	if !vm.protoChainIndexed(objRef) {
		return false, false, nil
	}
	key, err := vm.internPropKey(strconv.FormatUint(uint64(idx), 10))
	if err != nil {
		return true, false, err
	}
	for p := vm.readU32(objRef, value.ObjProtoOff); p != 0; p = vm.readU32(p, value.ObjProtoOff) {
		if t, h, isProxy := vm.proxyParts(p); isProxy {
			r, perr := vm.proxySet(t, h, key, v, vm.refValue(objRef))
			return true, r, perr
		}
		if ta := vm.typedArrayParts(p); ta != 0 {
			// Integer-indexed exotic [[Set]] with Receiver != O: an invalid index is a silent success; a valid one shadows onto the receiver.
			if !vm.validIntegerIndex(ta, float64(idx)) {
				return true, true, nil
			}
			return false, false, nil
		}
		if elems := vm.arrayElements(p); elems != 0 &&
			idx < vm.readU32(elems, value.ElemLengthOff) && idx < vm.readU32(elems, value.ElemCapOff) {
			if s := vm.rawSlot(elems, idx); !s.IsMissing() {
				if s.IsElemDesc() && vm.readU32(s.Ref(), value.ElemDescFlagsOff)&value.PropWritable == 0 {
					return true, false, nil
				}
				return false, false, nil
			}
		}
		if dict := vm.arrayDict(p); dict != 0 {
			if _, flags, found := vm.dictGet(dict, idx); found {
				if flags&value.PropWritable == 0 {
					return true, false, nil
				}
				return false, false, nil
			}
		}
		if eCell, eOff, flags, found := vm.ownEntry(p, key); found {
			if flags&value.PropAccessor != 0 {
				r, serr := vm.invokeSetterResult(vm.entryPayload(eCell, eOff), value.NewObject(objRef), v)
				return true, r, serr
			}
			if flags&value.PropWritable == 0 {
				return true, false, nil
			}
			return false, false, nil
		}
	}
	return false, false, nil
}

// dictArraySet is [[Set]] of an integer index on a sparse array. An existing entry honors [[Writable]]; a new index past
// length checks extensibility and a writable length, then extends length.
func (vm *VM) dictArraySet(objRef, dictRef, idx uint32, v value.Value) (bool, error) {
	if _, flags, found := vm.dictGet(dictRef, idx); found {
		if flags&value.PropWritable == 0 {
			return false, nil
		}
		nd, err := vm.dictSet(dictRef, idx, v, flags)
		if err != nil {
			return false, err
		}
		if nd != dictRef {
			vm.setObjInternal(objRef, nd)
		}
		return true, nil
	}
	if handled, ok, err := vm.arraySetInherited(objRef, idx, v); handled || err != nil {
		return ok, err
	}
	length := vm.readU32(dictRef, value.ADLengthOff)
	if idx >= length && (!vm.isExtensible(objRef) || vm.readU32(dictRef, value.ADFlagsOff)&value.ArrayLengthNonWritable != 0) {
		return false, nil
	}
	nd, err := vm.dictSet(dictRef, idx, v, value.DefaultDataAttrs)
	if err != nil {
		return false, err
	}
	if nd != dictRef {
		vm.setObjInternal(objRef, nd)
		dictRef = nd
	}
	if idx >= length {
		vm.writeU32(dictRef, value.ADLengthOff, idx+1)
	}
	return true, nil
}

func (vm *VM) arraySetIndexAny(objRef, cell uint32, isDict bool, idx uint32, v value.Value) (bool, error) {
	if isDict {
		return vm.dictArraySet(objRef, cell, idx, v)
	}
	return vm.setArrayElem(objRef, cell, idx, v)
}

// arrayShrinkTo truncates the array toward newLen, deleting from the top down. A non-configurable element stops the scan
// at the highest such index j, truncating only to j+1. Returns the achieved length and whether it reached newLen.
//
// INV-READ (the compiler relies on this): a dense slot in [0, cap) whose kind is neither Hole nor ElemDesc always sits
// at idx < length. The lowered GetIndex/SetIndex fast paths emit no length check, so a length shrink must shrink cap to
// the same value in the same operation. Every other slot writer stamps Hole or extends length past the written index;
// keep it that way, or re-emit the length guard.
func (vm *VM) arrayShrinkTo(objRef, elemsRef, newLen uint32) (uint32, bool) {
	oldLen := vm.readU32(elemsRef, value.ElemLengthOff)
	capn := vm.readU32(elemsRef, value.ElemCapOff)
	achieved := newLen
	// Dense region [newLen, min(cap,oldLen)): the highest promoted non-configurable slot, bounded by cap.
	for idx := min(capn, oldLen); idx > newLen; idx-- {
		if s := vm.rawSlot(elemsRef, idx-1); s.IsElemDesc() &&
			vm.readU32(s.Ref(), value.ElemDescFlagsOff)&value.PropConfigurable == 0 {
			achieved = idx
			break
		}
	}
	// Sparse tail: iterate the actual named index entries, not the index range (which could be 2^32).
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) {
			return true
		}
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok && idx >= newLen && idx < oldLen {
			if vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropConfigurable == 0 && idx+1 > achieved {
				achieved = idx + 1
			}
		}
		return true
	})
	// Truncate length before dropping the sparse tail (deleteProp keys an index as dense iff idx<length).
	vm.writeU32(elemsRef, value.ElemLengthOff, achieved)
	// The cell keeps its capacity, so the pushes after a truncation reuse it rather than reallocate
	// it each time: the slots past the new length read as true holes, as growElements leaves them
	// (stores at i >= length mark nothing holey), and a packed cell's slack stays raw.
	if !vm.stride8(elemsRef) {
		for idx := achieved; idx < min(capn, oldLen); idx++ {
			vm.setElemAt(elemsRef, idx, value.Hole)
		}
	}
	vm.deleteArrayIndexPropsFrom(objRef, achieved)
	return achieved, achieved == newLen
}

// deleteArrayIndexPropsFrom deletes every own canonical-index named property with index >= from (the sparse tail).
func (vm *VM) deleteArrayIndexPropsFrom(objRef, from uint32) {
	var keys []uint32
	vm.forEachEntry(objRef, func(_ uint32, _ int, nameRef uint32) bool {
		if !vm.isSymbolKey(nameRef) {
			if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok && idx >= from {
				keys = append(keys, nameRef)
			}
		}
		return true
	})
	for _, k := range keys {
		vm.deleteProp(objRef, k)
	}
}

// opGetIndex executes OpGetIndex: R[a] = R[b][R[c]]; the read logic lives in getIndexValue.
func (vm *VM) opGetIndex(frame mem.Ref, a, b, c uint16) error {
	v, err := vm.getIndexValue(vm.getReg(frame, b), vm.getReg(frame, c))
	if err != nil {
		return err
	}
	vm.setReg(frame, a, v)
	return nil
}

// getIndexValue reads o[k] with a dynamic key: nullish base is a TypeError, a primitive base reads a wrapper member, an
// array with an integer key takes the dense fast path, other keys go through getMember. Shared by the register VM and
// the native/emulator SvcGetIndex exit so all tiers agree.
func (vm *VM) getIndexValue(o, k value.Value) (value.Value, error) {
	if o == value.Null || o == value.Undefined {
		return value.Undefined, vm.nullishKeyError(o, k, false)
	}
	if vm.isPrivateSymbol(k) {
		return vm.privateSymGet(o, k), nil
	}
	if !o.IsObjectLike() {
		if k.IsSymbol() {
			v := value.Undefined
			if proto := vm.primitiveProto(o); proto != 0 {
				var err error
				if v, err = vm.readMember(o, proto, k.Ref()); err != nil {
					return value.Undefined, err
				}
			}
			return v, nil
		}
		if k.IsString() {
			keyRef, err := vm.heap.InternPropKeyRef(k.Ref())
			if err != nil {
				return value.Undefined, err
			}
			return vm.primitiveMemberRef(o, keyRef)
		}
		if o.IsString() && k.IsNumber() {
			// A canonical index of a string is its code unit; anything else is a property of
			// String.prototype, read below by the key's text.
			if f := k.Number(); f >= 0 && f < 1<<32-1 && f == math.Trunc(f) {
				if u, in, err := arenastr.UnitAt(vm.mem, o.Ref(), int(f)); err != nil || in {
					if err != nil {
						return value.Undefined, err
					}
					ch, err := arenastr.FromUnit(vm.mem, u)
					return value.NewString(ch), err
				}
			}
		}
		return vm.primitiveMember(o, vm.toString(k))
	}
	objRef := o.Ref()
	if k.IsObjectLike() {
		p, err := vm.toPrimitiveErr(k, hintString)
		if err != nil {
			return value.Undefined, err
		}
		k = p
	}
	if t, h, ok := vm.proxyParts(objRef); ok {
		keyRef, err := vm.propKeyOf(k)
		if err != nil {
			return value.Undefined, err
		}
		return vm.proxyGet(t, h, keyRef, o)
	}
	if elems := vm.arrayElements(objRef); elems != 0 && k.IsNumber() {
		if idx, ok := canonicalIndexNumber(k.Number()); ok {
			if idx >= vm.readU32(elems, value.ElemLengthOff) {
				if !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil
				}
				// Past length but the prototype chain carries an index: [[Get]] resolves it via getMember.
			} else if idx < vm.readU32(elems, value.ElemCapOff) {
				if !vm.rawSlot(elems, idx).IsMissing() {
					return vm.elemAt(elems, idx), nil
				}
				if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjHasIndexedEntry == 0 && !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // a hole, with no indexed property on the array or its chain
				}
			}
			// A hole holding an evicted accessor, or the sparse tail: the named-property read resolves it.
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 && k.IsNumber() {
		// Integer-indexed exotic [[Get]]: a valid in-bounds index reads the byte store; any other number key is undefined.
		v := value.Undefined
		if idx, ok := canonicalIndexNumber(k.Number()); ok && !vm.taDetached(ta) && idx < vm.taLength(ta) {
			var err error
			if v, err = vm.typedArrayGet(ta, idx); err != nil {
				return value.Undefined, err
			}
		}
		return v, nil
	}
	if k.IsSymbol() {
		return vm.readMember(o, objRef, k.Ref())
	}
	// An interned key that is neither "length" nor numeric is no array's or typed array's own: the
	// read is the entries' and the chain's, by the key's own ref, without reading its text.
	if keyRef, name, ok := vm.internedHasKey(k); ok && name == "" {
		return vm.readMember(o, objRef, keyRef)
	}
	// Any other index reads by its interned key: readMember answers an exotic level's own index too.
	if idx, ok := canonicalNumberKey(k); ok {
		keyRef, err := vm.indexKey(idx)
		if err != nil {
			return value.Undefined, err
		}
		return vm.readMember(o, objRef, keyRef)
	}
	return vm.getMember(objRef, vm.toString(k))
}

// opDefineIndex executes OpDefineIndex: CreateDataPropertyOrThrow(R[a], ToPropertyKey(R[b]), R[c]), not [[Set]], so
// an inherited setter is never triggered. R[a] is always the freshly built literal object.
func (vm *VM) opDefineIndex(frame mem.Ref, a, b, c uint16) error {
	return vm.defineIndexValue(vm.getReg(frame, a), vm.getReg(frame, b), vm.getReg(frame, c))
}

// defineIndexValue is the value core of OpDefineIndex, shared by the bytecode arm and SvcDefineIndexStaged (the compiler
// emits it only against object receivers; another receiver is malformed bytecode).
func (vm *VM) defineIndexValue(obj, k, v value.Value) error {
	if !obj.IsObjectLike() {
		return badOperand(bytecode.OpDefineIndex, "of no object")
	}
	keyRef, name, err := vm.propKeyArg(k)
	if err != nil {
		return err
	}
	ok, err := vm.createDataProperty(obj.Ref(), keyRef, name, v)
	if err != nil {
		return err
	}
	if !ok {
		return vm.defineFailure(obj.Ref(), keyRef)
	}
	return nil
}

// opSetIndex executes OpSetIndex: R[a][R[b]] = R[c]; a nullish base is a TypeError and a non-object base ignores the write.
func (vm *VM) opSetIndex(frame mem.Ref, a, b, c uint16, strict bool) error {
	return vm.setIndexValue(vm.getReg(frame, a), vm.getReg(frame, b), vm.getReg(frame, c), strict)
}

// setIndexValue is the value core of OpSetIndex, shared by the register VM and SvcSetIndex; strict mode throws on a failed set.
func (vm *VM) setIndexValue(o, k, v value.Value, strict bool) error {
	if o == value.Null || o == value.Undefined {
		return vm.nullishKeyError(o, k, true)
	}
	if vm.isPrivateSymbol(k) {
		return vm.privateSymPut(o, k, v)
	}
	if k.IsObjectLike() {
		p, err := vm.toPrimitiveErr(k, hintString)
		if err != nil {
			return err
		}
		k = p
	}
	if !o.IsObjectLike() {
		// PutValue with a primitive base: ToObject(base), then [[Set]] with the primitive as Receiver.
		keyRef, kerr := vm.propKeyOf(k)
		if kerr != nil {
			return kerr
		}
		boxed, berr := vm.toObject(o)
		if berr != nil {
			return berr
		}
		okSet, serr := vm.setWithReceiver(boxed, keyRef, v, o)
		if serr != nil {
			return serr
		}
		if !okSet {
			return vm.strictSetFail(strict, o, keyRef)
		}
		return nil
	}
	objRef := o.Ref()
	if elems := vm.arrayElements(objRef); elems != 0 && k.IsNumber() {
		if idx, ok := canonicalIndexNumber(k.Number()); ok {
			okSet, err := vm.setArrayElem(objRef, elems, idx, v)
			if err != nil {
				return err
			}
			if !okSet {
				return vm.strictSetIndexFail(strict, o, k)
			}
			return nil
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 && k.IsNumber() {
		// Integer-indexed exotic [[Set]]: convert and store at a valid index; a view over an immutable buffer has [[Set]] false.
		if err := vm.typedArraySetNum(ta, k.Number(), v); err != nil {
			return err
		}
		if idx, ok := canonicalIndexNumber(k.Number()); ok && vm.taImmutableIndex(ta, idx) {
			return vm.strictSetIndexFail(strict, o, k)
		}
		return nil
	}
	var okSet bool
	var err error
	if k.IsSymbol() {
		okSet, err = vm.setPropResult(objRef, k.Ref(), v)
	} else if keyRef, _, ok := vm.internedHasKey(k); ok {
		okSet, err = vm.setMemberRefResult(objRef, keyRef, v)
	} else if idx, ok := canonicalNumberKey(k); ok {
		var keyRef uint32
		if keyRef, err = vm.indexKey(idx); err == nil {
			okSet, err = vm.setMemberRefResult(objRef, keyRef, v)
		}
	} else {
		okSet, err = vm.setMemberResult(objRef, vm.toString(k), v)
	}
	if err != nil {
		return err
	}
	if !okSet {
		return vm.strictSetIndexFail(strict, o, k)
	}
	return nil
}

// strictSetIndexFail is strictSetFail for a key not yet interned.
func (vm *VM) strictSetIndexFail(strict bool, o, k value.Value) error {
	if !strict {
		return nil
	}
	keyRef, err := vm.propKeyOf(k)
	if err != nil {
		return err
	}
	return vm.strictSetFail(strict, o, keyRef)
}

// canonicalNumberKey is canonicalIndexNumber for a key that may be no number.
func canonicalNumberKey(k value.Value) (uint32, bool) {
	if !k.IsNumber() {
		return 0, false
	}
	return canonicalIndexNumber(k.Number())
}

// canonicalIndexNumber returns the array index for a number key: a non-negative integer in [0, MaxArrayIndex].
func canonicalIndexNumber(f float64) (uint32, bool) {
	if f < 0 || f != math.Trunc(f) || f > float64(value.MaxArrayIndex) {
		return 0, false
	}
	return uint32(f), true
}

// canonicalIndexString returns the array index for a string key iff it is the canonical decimal form of a uint32 in [0, MaxArrayIndex].
func canonicalIndexString(s string) (uint32, bool) {
	if s == "0" {
		return 0, true
	}
	if len(s) == 0 || len(s) > 10 || s[0] < '1' || s[0] > '9' {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n > uint64(value.MaxArrayIndex) {
		return 0, false
	}
	return uint32(n), true
}

// packed8Births mirrors compile's enablePacked8 for the bytecode tier's array-literal producer (OpNewArray). The two must
// agree, or tiers would disagree on the elements-cell layout; vm does not import compile, so both defaults flip together.
var packed8Births = true

// elemFmtInt32Births gates the ElemFmtInt32 producer, off: an int cell is correct everywhere but the lowered dense-read
// gates pin ElemFmtDouble, so an int array would decline the 8-byte fast path. Turn on with the reader.
var elemFmtInt32Births = false

// SetElemFmtInt32BirthsForTest toggles the ElemFmtInt32 producer.
func SetElemFmtInt32BirthsForTest(v bool) (restore func()) {
	old := elemFmtInt32Births
	elemFmtInt32Births = v
	return func() { elemFmtInt32Births = old }
}

// SetPacked8BirthsForTest toggles the bytecode tier's packed-literal producer; pair it with compile.SetPacked8ForTest.
func SetPacked8BirthsForTest(v bool) (restore func()) {
	old := packed8Births
	packed8Births = v
	return func() { packed8Births = old }
}

// arrayNumAt is OpArrayNumGet's checked VM-tier read: arr[idx] for a dense Array, exact in-length idx and a present
// Number element; undefined otherwise. It runs no user code.
func (vm *VM) arrayNumAt(arr, idx value.Value) value.Value {
	if !arr.IsObject() || !idx.IsNumber() {
		return value.Undefined
	}
	elems := vm.arrayElements(arr.Ref())
	if elems == 0 {
		return value.Undefined
	}
	f := idx.Number()
	if !(f >= 0) || f != math.Trunc(f) || f >= float64(vm.readU32(elems, value.ElemLengthOff)) {
		return value.Undefined
	}
	s := vm.rawSlot(elems, uint32(f))
	if s.Kind == value.KindSmi {
		return value.Number(float64(int32(s.Payload)))
	}
	if !s.IsNumber() {
		return value.Undefined
	}
	return s
}

// arrayChainInert is OpArrayChainInert: the chain is [%Array.prototype% -> %Object.prototype% -> null] with no inherited
// indexed property (the VM-tier twin of emitPristineArrayChainGlobal).
func (vm *VM) arrayChainInert() bool {
	ap, op := vm.arrayProto, vm.objectProto
	if ap == 0 || op == 0 {
		return false
	}
	elems := vm.arrayElements(ap)
	return elems != 0 && vm.readU32(elems, value.ElemLengthOff) == 0 &&
		vm.readU32(ap, value.ObjProtoOff) == op && vm.readU32(op, value.ObjProtoOff) == 0 &&
		vm.readU32(op, value.ObjFlagsOff)&value.ObjHasIndexedEntry == 0
}
