package runtime

import (
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Array.prototype methods. They are generic over the receiver: seqLen applies ToObject + ToLength and
// idxGet/idxHas/idxSet/idxDelete read/write through the dense store for a real array or ordinary
// [[Get]]/[[Set]]/[[HasProperty]] for any other object (an array-like, a String wrapper, …). The
// callback-taking methods (map/forEach/filter/reduce/…) drive a host→JS call via vm.Call.

func hostArrayPush(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	if length+int64(len(args)) > maxSafeInteger {
		return value.Undefined, vm.throwType("Array length exceeds the maximum safe integer")
	}
	if n, ok, err := vm.pushDense(objRef, args); ok || err != nil {
		return value.Number(float64(n)), err
	}
	for _, a := range args {
		if err := vm.idxSetThrow(objRef, length, a); err != nil {
			return value.Undefined, err
		}
		length++
	}
	return value.Number(float64(length)), vm.setSeqLengthThrow(objRef, length)
}

// pushDense appends args to the array objRef as hostArrayPush's loop of [[Set]]s does when each of
// them is the plain store at the length: an extensible dense array, not sparse, with a writable length
// and the pristine chain pushChainClean asks for. The chain is read once and the capacity grown once;
// ok false leaves the array untouched.
func (vm *VM) pushDense(objRef uint32, args []value.Value) (n uint32, ok bool, err error) {
	elems := vm.arrayElements(objRef)
	if elems == 0 || !vm.pushChainClean(objRef) || !vm.isExtensible(objRef) || !vm.arrayLengthWritable(elems) {
		return 0, false, nil
	}
	length := vm.readU32(elems, value.ElemLengthOff)
	end := uint64(length) + uint64(len(args))
	if length > vm.readU32(elems, value.ElemCapOff) || end > maxDenseElems {
		return 0, false, nil
	}
	if uint32(end) > vm.readU32(elems, value.ElemCapOff) {
		if elems, err = vm.growElements(objRef, elems, uint32(end)); err != nil {
			return 0, false, err
		}
	}
	for i, a := range args {
		at := length + uint32(i)
		vm.setElemAt(elems, at, a)
		vm.growElemLength(elems, at+1, true)
	}
	return uint32(end), true, nil
}

func hostArrayPop(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	zzBuiltinEntered("Array.prototype.pop") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	if length == 0 {
		return value.Undefined, vm.setSeqLengthThrow(objRef, 0)
	}
	last, err := vm.idxGet(objRef, length-1)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.idxDeleteThrow(objRef, length-1); err != nil {
		return value.Undefined, err
	}
	return last, vm.setSeqLengthThrow(objRef, length-1)
}

func hostArrayIndexOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("Array.prototype.indexOf") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	objRef, length, err := vm.seqLenOf(this, "indexOf")
	if err != nil {
		return value.Undefined, err
	}
	if length == 0 {
		return value.Number(-1), nil
	}
	target := arg(args, 0)
	// fromIndex: ToIntegerOrInfinity, then clamp. A value >= length (including +Infinity) finds nothing;
	// a negative value counts from the end.
	n := 0.0
	if len(args) > 1 {
		f, ferr := vm.toNumberErr(args[1]) // ToIntegerOrInfinity — a throwing valueOf / Symbol propagates
		if ferr != nil {
			return value.Undefined, ferr
		}
		if n = f; math.IsNaN(n) {
			n = 0
		}
		n = math.Trunc(n)
	}
	if n >= float64(length) {
		return value.Number(-1), nil
	}
	var start int64
	if n >= 0 {
		start = int64(n)
	} else if from := float64(length) + n; from > 0 {
		start = int64(from)
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if i, ok := vm.taIndexOfByte(ta, target, start, length); ok {
			return value.Number(float64(i)), nil
		}
	}
	for i := start; i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		has, herr := vm.idxHas(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !has {
			continue // a hole — skip
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if vm.strictEquals(el, target) {
			return value.Number(float64(i)), nil
		}
	}
	return value.Number(-1), nil
}

func hostArrayJoin(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	sep := ","
	if a := arg(args, 0); a != value.Undefined {
		s, err := vm.toStringInline(a) // ToString(separator) ONCE, before the loop — a throwing toString propagates
		if err != nil {
			return value.Undefined, err
		}
		sep = s
	}
	return vm.arrayJoin(objRef, length, sep)
}

// arrayJoin is the elements of objRef joined by sep, behind the cycle guard.
func (vm *VM) arrayJoin(objRef uint32, length int64, sep string) (value.Value, error) {
	// Cycle guard, AFTER ToString(separator), which is step 3 and must run either way (only "it still
	// runs at the top level" is oracle-agreed). See joinEnter.
	if !vm.joinEnter(objRef) {
		return vm.AllocString("")
	}
	defer vm.joinLeave()
	// The result builds on vm.byteStack from this call's mark (an element's toString may join another
	// array above it); a String element appends its bytes and a Number formats in place.
	base := len(vm.byteStack)
	defer func() { vm.byteStack = vm.byteStack[:base] }()
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if i > 0 {
			vm.byteStack = append(vm.byteStack, sep...)
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		switch {
		case el == value.Undefined || el == value.Null:
		case el.IsString():
			flat, err := vm.flattenStr(el.Ref())
			if err != nil {
				return value.Undefined, err
			}
			vm.byteStack = append(vm.byteStack, vm.mem.ViewString(flat)...)
		case el.IsNumber():
			vm.byteStack = value.AppendNumber(vm.byteStack, el.Number())
		default:
			s, err := vm.toStringInline(el)
			if err != nil {
				return value.Undefined, err
			}
			vm.byteStack = append(vm.byteStack, s...)
		}
	}
	b := vm.byteStack[base:]
	return vm.AllocString(unsafe.String(unsafe.SliceData(b), len(b)))
}

// joinEnter pushes objRef onto the join stack and reports whether the caller may proceed; a false
// return means objRef is ALREADY being joined and the caller must contribute the empty string instead
// (and must NOT call joinLeave). joinLeave pops the entry on the way out, including an abrupt one.
//
// ECMA-262 23.1.3.18 does not specify this, but a self-referencing array would recurse through
// ToString unboundedly, and the recursion is entirely in GO frames
// (hostArrayJoin -> toStringErr -> ordinaryToPrimitive -> vm.Call -> hostArrayToString -> ...), none of
// which pushes a mem frame, so the call-stack budget never trips and the Go stack overflow kills the
// PROCESS. node and bun both answer `1,` for `var a=[1]; a[1]=a; String(a)`.
//
// The stack is shared with Array.prototype.toLocaleString (re-entry crosses between them) and keyed on
// the RECEIVER, so an array-like containing itself is guarded too, while a non-cyclic array that merely
// appears twice (`String([b,b])`) is not: the entry is popped between the two visits.
func (vm *VM) joinEnter(objRef uint32) bool {
	if slices.Contains(vm.joinStack, objRef) {
		return false
	}
	vm.joinStack = append(vm.joinStack, objRef)
	return true
}

func (vm *VM) joinLeave() { vm.joinStack = vm.joinStack[:len(vm.joinStack)-1] }

func hostArraySlice(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("Array.prototype.slice") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	start, err := relativeIndex(vm, arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := relativeIndex(vm, arg(args, 1), length, length)
	if err != nil {
		return value.Undefined, err
	}
	count := end - start
	if count < 0 {
		count = 0
	}
	if count <= maxDenseElems && vm.plainArraySpecies(objRef) {
		if elems := vm.arrayElements(objRef); elems != 0 && vm.densePlainRun(elems) && end <= int64(vm.readU32(elems, value.ElemLengthOff)) {
			return vm.sliceDense(objRef, start, count)
		}
	}
	return vm.arraySliceGeneric(objRef, start, end)
}

// arraySliceGeneric is slice of [start, end) through the spec's steps: ArraySpeciesCreate, then each
// index the receiver has CreateDataPropertyOrThrow'd, and the length Set.
func (vm *VM) arraySliceGeneric(objRef uint32, start, end int64) (value.Value, error) {
	count := max(end-start, 0)
	out, err := vm.arraySpeciesCreate(vm.refValue(objRef), count)
	if err != nil {
		return value.Undefined, err
	}
	// n counts the source slots WALKED, holes included (step 14.e increments it unconditionally), which
	// is why it has to outlive the loop: step 15 sets the result's length from it.
	n := int64(0)
	for i := start; i < end; i, n = i+1, n+1 {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		has, herr := vm.idxHas(objRef, i) // slice preserves holes
		if herr != nil {
			return value.Undefined, herr
		}
		if !has {
			continue
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.idxCreateDataThrow(out.Ref(), n, el); err != nil {
			return value.Undefined, err
		}
	}
	// Step 15, `Perform ? Set(A, "length", 𝔽(n), true)`. The copy loop only CreateDataProperty's the
	// PRESENT indices, so it cannot give the result the right length (a species constructor may ignore
	// its length argument, a non-Array species result has no "length"). The Set is also observable: it
	// runs a length setter the species installed, and Throw=true makes a frozen species result raise a
	// TypeError even when the loop wrote nothing.
	if err := vm.setSeqLengthThrow(out.Ref(), n); err != nil {
		return value.Undefined, err
	}
	return out, nil
}

// sliceDense is slice of [start, start+count) of arr, a genuine array whose species is %Array% and
// whose elements there are present plain values: every step of the general loop is then a read of a
// slot and the write of a fresh array's slot, so the copy is observably the same.
func (vm *VM) sliceDense(arr uint32, start, count int64) (value.Value, error) {
	out, err := vm.newArrayUnfilled(uint32(count))
	if err != nil {
		return value.Undefined, err
	}
	src, dst := vm.arrayElements(arr), vm.arrayElements(out.Ref())
	for lo, n := 0, int(count); lo < n; {
		hi, err := vm.pollBlockAt(lo, n)
		if err != nil {
			return value.Undefined, err
		}
		for i := lo; i < hi; i++ {
			vm.setElemAt(dst, uint32(i), vm.elemAt(src, uint32(start)+uint32(i)))
		}
		lo = hi
	}
	return out, nil
}

// concatPlain is whether concat on the genuine array arr takes each element of its plain arrays as
// they stand: ArraySpeciesCreate is the plain array, and no @@isConcatSpreadable is defined on
// Array.prototype or Object.prototype (an array of no named properties has none of its own).
func (vm *VM) concatPlain(arr uint32) bool {
	if !vm.plainArraySpecies(arr) {
		return false
	}
	for _, holder := range []uint32{vm.arrayProto, vm.objectProto} {
		if _, _, _, own := vm.ownEntry(holder, vm.symConcatSpread); own {
			return false
		}
	}
	return true
}

// isConcatSpreadable implements IsConcatSpreadable: an object with a true @@isConcatSpreadable, else
// IsArray(O). A non-object is never spreadable.
func (vm *VM) isConcatSpreadable(v value.Value) (bool, error) {
	if !v.IsObjectLike() {
		return false, nil
	}
	if vm.symConcatSpread != 0 {
		sp, err := vm.readMember(v, v.Ref(), vm.symConcatSpread)
		if err != nil {
			return false, err
		}
		if sp != value.Undefined {
			return vm.toBoolean(sp), nil
		}
	}
	return vm.isArray(v) // IsArray — proxy-aware, so a Proxy-of-array spreads
}

// concatItem is the step of concat for one item: the item itself at index n of out when it is not
// spreadable, else each element it has, a hole leaving its index empty. It answers the length out
// has reached.
func (vm *VM) concatItem(out, item value.Value, n int64) (int64, error) {
	spread, serr := vm.isConcatSpreadable(item)
	if serr != nil {
		return n, serr
	}
	if !spread {
		if err := vm.idxCreateDataThrow(out.Ref(), n, item); err != nil {
			return n, err
		}
		return n + 1, nil
	}
	ref := item.Ref()
	lv, lerr := vm.getMember(ref, "length")
	if lerr != nil {
		return n, lerr
	}
	length, lerr := vm.toLengthErr(lv)
	if lerr != nil {
		return n, lerr
	}
	if n+length > maxSafeInteger {
		return n, vm.throwType("Array length exceeds the maximum safe integer")
	}
	for k := int64(0); k < length; k++ {
		if err := vm.poll(); err != nil {
			return n, err
		}
		has, herr := vm.idxHas(ref, k)
		if herr != nil {
			return n, herr
		}
		if has { // a hole stays a hole in the result
			el, gerr := vm.idxGet(ref, k)
			if gerr != nil {
				return n, gerr
			}
			if serr := vm.idxCreateDataThrow(out.Ref(), n, el); serr != nil {
				return n, serr
			}
		}
		n++
	}
	return n, nil
}

func hostArrayConcat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("Array.prototype.concat called on null or undefined")
	}
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.arraySpeciesCreate(o, 0)
	if err != nil {
		return value.Undefined, err
	}
	n := int64(0)
	for _, item := range append([]value.Value{o}, args...) {
		if n, err = vm.concatItem(out, item, n); err != nil {
			return value.Undefined, err
		}
	}
	return out, vm.setSeqLength(out.Ref(), n)
}

// ── Generic array-like access (the spec's ToObject + ToLength + [[Get]]/[[Set]]/[[HasProperty]]) ──
// The Array.prototype methods operate on any object with a `length` and indexed properties
// (`Array.prototype.map.call({0:'a', length:1}, …)`). seqLen/idxGet/idxHas/idxSet route a real array
// through the dense store and any other object through ordinary property access.

// toLengthInt implements ToLength: ToIntegerOrInfinity clamped to [0, 2^53-1].
func clampLength(n float64) int64 {
	if math.IsNaN(n) || n <= 0 {
		return 0
	}
	if n = math.Trunc(n); n > maxSafeInteger {
		return maxSafeInteger
	}
	return int64(n)
}

// toLengthErr is the fallible ToLength: ToNumber (a throwing valueOf / a Symbol propagates) then clamp
// to [0, 2^53-1]. Used wherever the length value comes from a coercible property (Get(O, "length")).
func (vm *VM) toLengthErr(v value.Value) (int64, error) {
	n, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	return clampLength(n), nil
}

// toLengthInt is the infallible ToLength — for internal callers whose input is already a Number (e.g.
// RegExp match-result lengths), where coercion cannot throw.
func (vm *VM) toLengthInt(v value.Value) int64 {
	return clampLength(vm.toNumber(v))
}

// toIntegerErr is the fallible ToIntegerOrInfinity reduced to an int64: ToNumber (a throwing valueOf /
// a Symbol propagates), NaN → 0, truncate toward zero with ±∞ saturated to ±(2^53-1) so callers that
// clamp against a length still get the right result.
func (vm *VM) toIntegerErr(v value.Value) (int64, error) {
	f, err := vm.toNumberErr(v)
	if err != nil {
		return 0, err
	}
	switch {
	case math.IsNaN(f):
		return 0, nil
	case f > maxSafeInteger:
		return maxSafeInteger, nil
	case f < -maxSafeInteger:
		return -maxSafeInteger, nil
	}
	return int64(math.Trunc(f)), nil
}

const maxSafeInteger = 1<<53 - 1

// seqLen resolves the receiver to an object (ToObject — a nullish receiver throws, a primitive is
// boxed into its wrapper so inherited indexed/length properties resolve) and its length: a real array's
// dense length, else ToLength(Get(O, "length")). objRef is the ToObject result; the callback methods
// pass refValue(objRef) as the callback's array argument so it is the wrapper, not the raw primitive.
// seqLenOf is seqLen for the Array.prototype methods whose V8 builtin names itself when this is
// null or undefined; the others say ToObject's message.
func (vm *VM) seqLenOf(this value.Value, method string) (objRef uint32, length int64, err error) {
	if this == value.Undefined || this == value.Null {
		return 0, 0, vm.throwType("Array.prototype." + method + " called on null or undefined")
	}
	return vm.seqLen(this)
}

func (vm *VM) seqLen(this value.Value) (objRef uint32, length int64, err error) {
	o, oerr := vm.toObject(this)
	if oerr != nil {
		return 0, 0, oerr
	}
	objRef = o.Ref()
	if elems := vm.arrayElements(objRef); elems != 0 {
		return objRef, int64(vm.readU32(elems, value.ElemLengthOff)), nil
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		// A TypedArray's generic-method length is its internal [[ArrayLength]] (live for a length-tracking
		// resizable view), NOT a [[Get]] of "length" — so an own/overridden "length" property is ignored.
		return objRef, int64(vm.taLength(ta)), nil
	}
	lv, lerr := vm.getMember(objRef, "length")
	if lerr != nil {
		return objRef, 0, lerr
	}
	length, lerr = vm.toLengthErr(lv)
	return objRef, length, lerr
}

// idxGet reads O[i] — the present dense element for a real array, else a full [[Get]] (Get(O,
// ToString(i))) so an index evicted to a named accessor invokes its getter and a hole resolves up the
// prototype chain. A pure dense hole on an array with no named/inherited index shortcuts to undefined.
func (vm *VM) idxGet(objRef uint32, i int64) (value.Value, error) {
	if objRef == 0 {
		return value.Undefined, nil
	}
	if elems := vm.arrayElements(objRef); elems != 0 {
		if uint64(i) >= uint64(vm.readU32(elems, value.ElemLengthOff)) {
			if vm.arrayHoleResolvable(objRef) {
				return vm.getMember(objRef, strconv.FormatInt(i, 10)) // inherited / named sparse-tail index
			}
			return value.Undefined, nil // past length, nothing can resolve it
		}
		if uint64(i) <= uint64(^uint32(0)) && vm.densePresent(elems, uint32(i)) {
			return vm.elemAt(elems, uint32(i)), nil // present dense element
		}
		// A hole within cap (possibly an evicted accessor) or the sparse tail: a full [[Get]] resolves
		// it; skip that (undefined) for a plain hole the array can't possibly carry.
		if uint64(i) >= uint64(vm.readU32(elems, value.ElemCapOff)) || vm.arrayHoleResolvable(objRef) {
			return vm.getMember(objRef, strconv.FormatInt(i, 10))
		}
		return value.Undefined, nil
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		// An integer-indexed exotic object answers every canonical numeric key itself, without its
		// prototypes: the element, or undefined past the length (detached or out of bounds included).
		if i < 0 || i >= int64(vm.taLength(ta)) {
			return value.Undefined, nil
		}
		return vm.typedArrayGet(ta, uint32(i))
	}
	// Of an object no array, typed array or proxy, getMember is the read of the interned key, which the
	// index key cache has.
	if _, _, proxy := vm.proxyParts(objRef); !proxy && i >= 0 && i < 1<<32-1 && vm.arrayDict(objRef) == 0 {
		key, err := vm.indexKey(uint32(i))
		if err != nil {
			return value.Undefined, err
		}
		return vm.readMember(vm.refValue(objRef), objRef, key)
	}
	return vm.getMember(objRef, strconv.FormatInt(i, 10))
}

// arrayHoleResolvable reports whether a dense hole could still resolve to a property — via an OWN
// named entry (an index evicted to a defineProperty accessor / attributed property) or an inherited
// indexed property. A plain sparse array (no named entries, ordinary prototype) answers false, so
// hole-heavy scans stay O(real elements) instead of allocating + walking per hole.
func (vm *VM) arrayHoleResolvable(objRef uint32) bool {
	if count, _ := vm.objCountAndExtensible(objRef); count > 0 {
		return true
	}
	return vm.protoChainIndexed(objRef)
}

// idxHas reports HasProperty(O, ToString(i)) — used to skip holes. A present own dense element is the
// fast yes; a dense hole is absent on the array itself, so it is present only if an ancestor on the
// prototype chain carries that index — the uncommon case, gated by a memoized chain check so a sparse
// array (e.g. a[1e6]=x, a million holes) costs O(real elements), not O(length) ToString+HasProperty.
func (vm *VM) idxHas(objRef uint32, i int64) (bool, error) {
	if objRef == 0 {
		return false, nil
	}
	if elems := vm.arrayElements(objRef); elems != 0 {
		// Below the length as well as the capacity: a packed cell's slots past the length are raw
		// slack, which reads as a number, not a hole.
		if uint64(i) < uint64(min(vm.readU32(elems, value.ElemCapOff), vm.readU32(elems, value.ElemLengthOff))) && !vm.rawSlot(elems, uint32(i)).IsMissing() {
			return true, nil // present own dense element
		}
		// A dense hole, past the length, or the sparse tail [cap, length): absent unless it carries an OWN named entry (an
		// evicted accessor / attributed index) or is inherited. arrayHoleResolvable shortcuts a plain
		// sparse array to false without a per-index walk.
		if !vm.arrayHoleResolvable(objRef) {
			return false, nil
		}
	} else if dict := vm.arrayDict(objRef); dict != 0 {
		// Sparse (dictionary) array: an O(1) present-index check without the string round-trip, so a
		// [0,length) scan over a huge sparse array stays O(1) per hole (like the dense shortcut).
		if uint64(i) < uint64(value.MaxArrayIndex)+1 && vm.dictHas(dict, uint32(i)) {
			return true, nil
		}
		if !vm.arrayHoleResolvable(objRef) {
			return false, nil
		}
	} else if ta := vm.typedArrayParts(objRef); ta != 0 {
		return i >= 0 && i < int64(vm.taLength(ta)), nil // IsValidIntegerIndex
	}
	// A proxy, an array-like, or a resolvable hole: the full proxy-aware [[HasProperty]] (a has trap throws).
	name := strconv.FormatInt(i, 10)
	keyRef, err := vm.idxKey(i, name)
	if err != nil {
		return false, err
	}
	return vm.hasPropertyRef(objRef, keyRef, name)
}

// iterHas is idxHas for the callback-iteration methods (forEach/map/filter/some/every/reduce/…). When
// such a method is entered through %TypedArray%.prototype (taGuard set taMethodThis to this receiver),
// the typed-array algorithm Gets every index of the captured length — an index a callback's
// detach/shrink put out of bounds reads undefined (via idxGet), it is never skipped. Called as the
// generic Array.prototype.X on a typed array (taMethodThis ≠ receiver), the live HasProperty applies,
// so idxHas governs.
func (vm *VM) iterHas(objRef uint32, i int64) (bool, error) {
	if i >= 0 && objRef != 0 && objRef == vm.taMethodThis {
		return true, nil
	}
	return vm.idxHas(objRef, i)
}

// protoChainIndexed reports (memoized per receiver) whether objRef's prototype chain carries any
// integer-indexed property, so idxHas can treat a dense hole as absent without a per-index walk when it
// doesn't. The memo is invalidated by vm.Call (see the idxMemo fields), the only point arbitrary JS can
// mutate a chain between two idxHas calls — so it stays correct across callbacks and method boundaries.
// A clean answer also lives in its native mirror, mem.HdrIdxFreeProto, which machine code clears when
// an empty array, which may be a prototype, gains its first element: the answer stands only while the
// mirror still names the prototype.
func (vm *VM) protoChainIndexed(objRef uint32) bool {
	// Keyed on the prototype, not the receiver: the answer is a pure function of the chain hanging off
	// objRef, so every array sharing Array.prototype has the same one and a fresh array hits the memo.
	proto := vm.readU32(objRef, value.ObjProtoOff)
	if !vm.idxMemoOK || vm.idxMemoProto != proto || !vm.idxMemoVal && vm.mem.ReadUint64(mem.HdrIdxFreeProto) != uint64(proto) {
		vm.idxMemoProto, vm.idxMemoVal, vm.idxMemoOK = proto, vm.chainHasIndexed(proto), true
	}
	if !vm.idxMemoVal {
		vm.mem.WriteUint64(mem.HdrIdxFreeProto, uint64(proto))
	}
	return vm.idxMemoVal
}

// dropIdxMemo invalidates protoChainIndexed's memo and its native mirror.
func (vm *VM) dropIdxMemo() {
	vm.idxMemoOK = false
	vm.mem.WriteUint64(mem.HdrIdxFreeProto, 0)
}

// chainHasIndexed walks the prototype chain from proto upward and reports whether any ancestor could own
// an integer index. A typed-array or boxed-string ancestor (vanishingly rare on an array's chain) is
// treated conservatively as "yes" — the slow HasProperty path is then taken, which stays correct.
func (vm *VM) chainHasIndexed(proto uint32) bool {
	for o := proto; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		// One u32 read, not a scan of every entry. "Does this object own a NAMED property whose key is a
		// canonical array-index string" is what ObjHasIndexedEntry records; objHashAfterAppend, the single
		// choke point for every new named-entry append, sets it, and the arr.push fold's inherited-index
		// guard (pushChainClean) already trusts it. An array ancestor with no dense elements can still
		// carry such a NAMED indexed entry (Array.prototype[1]=1 after a delete), so it is read on every
		// level.
		//
		// It is set-only, never cleared on delete, so a stale bit reports "yes" for an object whose
		// index property is gone: that costs the slow OrdinarySet path and is always sound.
		if vm.readU32(o, value.ObjFlagsOff)&value.ObjHasIndexedEntry != 0 {
			return true
		}
		cell := vm.objInternal(o)
		if cell == 0 {
			continue
		}
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagElements:
			if vm.readU32(cell, value.ElemLengthOff) > 0 {
				return true
			}
		case value.TagArrayDict:
			// An array ancestor that went SPARSE keeps its indices in a dictionary, which is neither a
			// dense vector nor a named entry; length, not entry count, is the test, as in the dense arm,
			// so an inherited non-writable index or setter is never skipped.
			if vm.readU32(cell, value.ADLengthOff) > 0 {
				return true
			}
		case value.TagTypedArray, value.TagProxy:
			// A typed-array ancestor (vanishingly rare on an array's chain) is treated conservatively as
			// "yes", and so is a Proxy ancestor: it owns no entries of its own, every [[Get]]/[[Set]]/
			// [[HasProperty]] is answered by a trap, so it can report ANY index.
			return true
		case value.TagPrimitive:
			if vm.readBox(cell).IsString() {
				return true
			}
		}
	}
	return false
}

// idxSetResult is [[Set]](O, ToString(i), v, O) reporting success. The dense fast path handles a plain
// extensible array; when it declines (a non-extensible new index, or a slot needing proto-chain
// semantics) the write falls back to the full ordinary [[Set]], which honors an inherited setter and
// reports failure.
func (vm *VM) idxSetResult(objRef uint32, i int64, v value.Value) (bool, error) {
	if objRef == 0 {
		return true, nil
	}
	if elems := vm.arrayElements(objRef); elems != 0 && uint64(i) < 1<<32-1 {
		// The dense fast path is valid only when no ancestor carries indexed properties — otherwise a new
		// index must consult the prototype chain first (OrdinarySet). When it declines (non-extensible new
		// index, non-writable slot) the full [[Set]] reports failure.
		if !vm.protoChainIndexed(objRef) {
			ok, err := vm.setArrayElem(objRef, elems, uint32(i), v)
			if err != nil || ok {
				return ok, err
			}
			return vm.setMemberResult(objRef, strconv.FormatInt(i, 10), v)
		}
		// An ancestor carries indexed properties, so the write needs OrdinarySet's prototype consult:
		// setArrayElem runs it (arraySetInherited) for an index O does not own, and stores into O's own
		// slot, honoring its writable flag, for one it does. setWithReceiver is not enough: its ownEntry
		// walk sees only NAMED entries, not an index living in an ancestor's DENSE vector or sparse dict
		// (e.g. a non-writable Array.prototype[0]). setMemberResult is likewise wrong here: it shortcuts
		// an array index straight to the dense store, skipping the chain.
		return vm.setArrayElem(objRef, elems, uint32(i), v)
	}
	return vm.setMemberResult(objRef, strconv.FormatInt(i, 10), v)
}

// idxCreateData is CreateDataProperty(O, ToString(i), v): a [[DefineOwnProperty]] with a default data
// descriptor {value, writable, enumerable, configurable}, NOT a [[Set]]. The Array.prototype result
// builders (concat/slice/splice/map/filter/flat…) populate their result with this — so a non-writable
// target slot is overwritten and a non-configurable one is rejected (the OrThrow variant throws),
// instead of assignment silently respecting them. Reports success.
func (vm *VM) idxCreateData(objRef uint32, i int64, v value.Value) (bool, error) {
	if objRef == 0 {
		return true, nil
	}
	if vm.denseCreateData(objRef, i) {
		if ok, err := vm.setArrayElem(objRef, vm.arrayElements(objRef), uint32(i), v); err != nil || ok {
			return ok, err
		}
	}
	name := strconv.FormatInt(i, 10)
	keyRef, err := vm.idxKey(i, name)
	if err != nil {
		return false, err
	}
	if _, _, ok := vm.proxyParts(objRef); ok {
		return vm.createDataProperty(objRef, keyRef, name, v) // proxy-aware [[DefineOwnProperty]] (trap may throw)
	}
	return vm.defineOwnDesc(objRef, keyRef, name, dataDescriptor(v))
}

// idxKey is the interned key name, the text of i: an array index's from the index key cache.
func (vm *VM) idxKey(i int64, name string) (uint32, error) {
	if i >= 0 && i < 1<<32-1 {
		return vm.indexKey(uint32(i))
	}
	return vm.internPropKey(name)
}

// denseCreateData reports whether CreateDataProperty(arr, i) is the [[Set]] of a dense slot: arr a
// genuine extensible array with a writable length and no index among its named entries, i in the
// dense region and not an accessor or attributed element, and no index on the prototype chain whose
// setter [[Set]] would run. The define and the set then both make or overwrite a plain data element.
func (vm *VM) denseCreateData(arr uint32, i int64) bool {
	elems := vm.arrayElements(arr)
	if elems == 0 || i < 0 || i >= maxDenseElems || vm.readU32(arr, value.ObjFlagsOff)&value.ObjHasIndexedEntry != 0 {
		return false
	}
	if uint32(i) < vm.readU32(elems, value.ElemCapOff) && !vm.stride8(elems) && vm.rawSlot(elems, uint32(i)).IsElemDesc() {
		return false
	}
	return vm.isExtensible(arr) && vm.arrayLengthWritable(elems) && !vm.protoChainIndexed(arr)
}

// idxCreateDataThrow is CreateDataPropertyOrThrow(O, ToString(i), v): throws a TypeError when the define
// is rejected (a non-configurable target slot, or a non-extensible result object).
func (vm *VM) idxCreateDataThrow(objRef uint32, i int64, v value.Value) error {
	ok, err := vm.idxCreateData(objRef, i, v)
	if err != nil {
		return err
	}
	if !ok {
		k, err := vm.internPropKey(strconv.FormatInt(i, 10))
		if err != nil {
			return err
		}
		return vm.defineFailure(objRef, k)
	}
	return nil
}

// idxSetThrow is Set(O, ToString(i), v, true): the mutator (push/unshift/shift/fill/splice/…) element
// write that throws a TypeError when [[Set]] fails (frozen/non-extensible/read-only receiver, or an
// inherited non-writable index). EVERY Array.prototype mutator writes its elements with Throw=true,
// so there is deliberately no result-discarding idxSet: dropping the boolean would turn a required
// TypeError into a silent no-op.
func (vm *VM) idxSetThrow(objRef uint32, i int64, v value.Value) error {
	ok, err := vm.idxSetResult(objRef, i, v)
	if err != nil {
		return err
	}
	if !ok {
		k, err := vm.internPropKey(strconv.FormatInt(i, 10))
		if err != nil {
			return err
		}
		return vm.setFailure(vm.refValue(objRef), vm.refValue(objRef), k)
	}
	return nil
}

// setSeqLengthThrow is Set(O, "length", n, true): throws a TypeError when the length [[Set]] fails
// (a non-writable length, or a non-array receiver whose "length" is read-only).
func (vm *VM) setSeqLengthThrow(objRef uint32, length int64) error {
	if objRef == 0 {
		return nil
	}
	// A genuine array whose writable length already is length (push's appends extended it): the Set
	// is ArraySetLength to the same value, which changes nothing and succeeds.
	if elems := vm.arrayElements(objRef); elems != 0 && vm.arrayLengthWritable(elems) && int64(vm.readU32(elems, value.ElemLengthOff)) == length {
		return nil
	}
	ok, err := vm.setMemberResult(objRef, "length", value.Number(float64(length)))
	if err != nil {
		return err
	}
	if !ok {
		return vm.setFailure(vm.refValue(objRef), vm.refValue(objRef), vm.lengthKeyRef())
	}
	return nil
}

// idxDeleteThrow is DeletePropertyOrThrow(O, ToString(i)): proxy-aware (a deleteProperty trap runs and
// may throw, which propagates), and a falsish result throws a TypeError.
func (vm *VM) idxDeleteThrow(objRef uint32, i int64) error {
	if objRef == 0 {
		return nil
	}
	k, err := vm.internPropKey(strconv.FormatInt(i, 10))
	if err != nil {
		return err
	}
	ok, err := vm.deletePropertyKey(objRef, k) // proxy-aware: the trap may throw
	if err != nil {
		return err
	}
	if !ok {
		return vm.deleteFailure(objRef, k)
	}
	return nil
}

// idxDelete removes O[ToString(i)] (DeletePropertyOrThrow, best-effort).
func (vm *VM) idxDelete(objRef uint32, i int64) {
	if objRef == 0 {
		return
	}
	if k, err := vm.internPropKey(strconv.FormatInt(i, 10)); err == nil {
		vm.deleteProp(objRef, k)
	}
}

// setSeqLength writes O.length (the array length setter for a real array, else a plain Set).
func (vm *VM) setSeqLength(objRef uint32, length int64) error {
	if objRef == 0 {
		return nil
	}
	return vm.setMember(objRef, "length", value.Number(float64(length)))
}

// arrayCreateFromCtor builds the result of Array.from / Array.of: when the `this` value C is a
// constructor, Construct(C[, len]) (so a subclass / cross-realm Array constructor governs the result and
// its prototype); otherwise an ordinary ArrayCreate(len). withLen passes len as the sole Construct
// argument (Array.of / the array-like Array.from path); the iterator Array.from path constructs with none.
func (vm *VM) arrayCreateFromCtor(c value.Value, length int64, withLen bool) (value.Value, error) {
	if vm.isConstructor(c) {
		var args []value.Value
		if withLen {
			args = []value.Value{value.Number(float64(length))}
		}
		return vm.construct(c, args, c)
	}
	return vm.newArrayLen(length)
}

// arraySpeciesCreate implements ArraySpeciesCreate(originalArray, length): the result a method like
// map/filter/slice/splice/concat produces. For a plain array (or a non-array receiver) it is a fresh
// %Array% of the given length; a subclass / custom @@species constructs via that species, so the result
// is an instance of the subclass.
func (vm *VM) arraySpeciesCreate(original value.Value, length int64) (value.Value, error) {
	if original.IsObjectLike() && vm.plainArraySpecies(original.Ref()) {
		return vm.newArrayLen(length)
	}
	isArr, err := vm.isArray(original) // IsArray: proxy-aware, so a Proxy-to-array still consults @@species
	if err != nil {
		return value.Undefined, err
	}
	if !isArr {
		return vm.newArrayLen(length) // not an array → ordinary ArrayCreate
	}
	c, err := vm.getMember(original.Ref(), "constructor")
	if err != nil {
		return value.Undefined, err
	}
	// Step 4.c: if C is a constructor from ANOTHER realm and is that realm's %Array% intrinsic, set C
	// to undefined. The result is then this realm's plain ArrayCreate — and, crucially, @@species is
	// never READ on it (step 5 is skipped), so a species getter installed on the foreign %Array% must
	// not run. The witness is the realm's %Array% object by identity: Array.prototype.constructor is
	// writable, so it cannot stand in for the intrinsic.
	if vm.realmsByGlobal != nil && c.IsObjectLike() && vm.isConstructor(c) {
		g, gerr := vm.getFunctionRealm(c) // step 4.b is `?`: a revoked-proxy constructor throws here
		if gerr != nil {
			return value.Undefined, gerr
		}
		if g != 0 && g != vm.globalObj {
			if rf, ok := vm.realmsByGlobal[g]; ok && rf.arrayIntrinsicCtor != 0 && c.Ref() == rf.arrayIntrinsicCtor {
				c = value.Undefined
			}
		}
	}
	if c.IsObjectLike() && vm.symSpecies != 0 {
		s, serr := vm.readMember(c, c.Ref(), vm.symSpecies)
		if serr != nil {
			return value.Undefined, serr
		}
		if s == value.Null || s == value.Undefined {
			c = value.Undefined
		} else {
			c = s
		}
	}
	if c == value.Undefined {
		return vm.newArrayLen(length)
	}
	if !c.IsFunction() {
		return value.Undefined, vm.throwType(speciesNotCtor)
	}
	// Construct(%Array%, «length») IS ArrayCreate(length), so shortcutting it is sound, but only when
	// the species is the %Array% INTRINSIC by identity: Array.prototype.constructor is a writable data
	// property, so it cannot stand in as the witness.
	if c.Ref() == vm.arrayIntrinsicCtor {
		return vm.newArrayLen(length) // the default %Array% species → a plain array (fast path)
	}
	return vm.construct(c, []value.Value{value.Number(float64(length))}, c)
}

// plainArraySpecies reports whether ArraySpeciesCreate(arr, n) is ArrayCreate(n) by reading data
// only, as plainPromise does for then: arr a genuine array with no own constructor and the running
// realm's %Array.prototype% as its prototype, whose constructor is the data property %Array%, whose
// @@species getter answers its receiver.
func (vm *VM) plainArraySpecies(arr uint32) bool {
	if vm.arrayIntrinsicCtor == 0 || vm.symSpecies == 0 || vm.arrayProto == 0 || vm.readU32(arr, value.ObjProtoOff) != vm.arrayProto {
		return false
	}
	if cell, _ := vm.arrayInternal(arr); cell == 0 {
		return false
	}
	if _, _, _, own := vm.ownEntry(arr, vm.ctorKeyRef()); own {
		return false
	}
	cell, off, flags, found := vm.ownEntry(vm.arrayProto, vm.ctorKeyRef())
	if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 || vm.entryValue(cell, off) != value.NewFunction(vm.arrayIntrinsicCtor) {
		return false
	}
	cell, off, flags, found = vm.ownEntry(vm.arrayIntrinsicCtor, vm.symSpecies)
	if !found || flags&value.PropAccessor == 0 {
		return false
	}
	return vm.hostTrait(vm.accessorGetter(uint32(vm.entryPayload(cell, off)))) == hostTraitReturnThis
}

// arrayAppend appends v at the array's current length with [[Set]] semantics.
func (vm *VM) arrayAppend(arr, v value.Value) error {
	elems := vm.arrayElements(arr.Ref())
	_, err := vm.setArrayElem(arr.Ref(), elems, vm.readU32(elems, value.ElemLengthOff), v)
	return err
}

// listAppend appends v at the array's current length with CreateDataPropertyOrThrow semantics: the
// append an engine-owned array standing in for a spec LIST needs. A List has no prototype and no
// setters, and the array eventually handed to user code is CreateArrayFromList(list), whose step 4.a is
// CreateDataProperty, NOT [[Set]], so an inherited Array.prototype index setter must not observe it.
func (vm *VM) listAppend(arr, v value.Value) error {
	elems := vm.arrayElements(arr.Ref())
	return vm.idxCreateDataThrow(arr.Ref(), int64(vm.readU32(elems, value.ElemLengthOff)), v)
}

// listAppendFast is listAppend with an O(1)-checked shortcut, for the per-ELEMENT appends (array
// spread, an argument list, a rest element) where idxCreateData's ToString + property-key intern is
// paid once per value rather than once per call.
//
// [[Set]] and [[DefineOwnProperty]] on a fresh index of a dense array differ at exactly three
// points, all decidable here without touching the key:
//
//   - an index property somewhere on the DESTINATION's prototype chain (an inherited getter-only
//     property swallows a [[Set]], an inherited setter hijacks it; protoChainIndexed is the memoized
//     bool setArrayElem already consults);
//   - a non-extensible destination, and
//   - a non-writable length: either makes the CREATION fail, which [[Set]] reports as a sloppy
//     no-op and CreateDataPropertyOrThrow reports as a TypeError.
//
// With none of the three in play, OrdinarySet's own-property creation IS CreateDataProperty's, so
// the dense writer is exact. Anything else falls through to the literal spec helper.
func (vm *VM) listAppendFast(arr, v value.Value) error {
	objRef := arr.Ref()
	if elems := vm.arrayElements(objRef); elems != 0 && !vm.protoChainIndexed(objRef) &&
		vm.isExtensible(objRef) && vm.arrayLengthWritable(elems) {
		ok, err := vm.setArrayElem(objRef, elems, vm.readU32(elems, value.ElemLengthOff), v)
		if err != nil || ok {
			return err
		}
	}
	return vm.listAppend(arr, v)
}

// relativeIndex resolves a slice-style index: undefined → dflt, a negative value counts from the
// end, and the result is clamped to [0, length].
func relativeIndex(vm *VM, v value.Value, length, dflt int64) (int64, error) {
	if v == value.Undefined {
		return dflt, nil
	}
	f, err := vm.toNumberErr(v) // ToIntegerOrInfinity begins with a fallible ToNumber
	if err != nil {
		return 0, err
	}
	var n int64
	switch {
	case math.IsNaN(f) || f == 0:
		n = 0
	case math.IsInf(f, 1) || f > float64(length): // +∞ / huge → clamps to length
		return length, nil
	case math.IsInf(f, -1) || f < float64(-length): // -∞ / very negative → 0
		return 0, nil
	default:
		n = int64(math.Trunc(f))
	}
	if n < 0 {
		if n += length; n < 0 {
			n = 0
		}
	} else if n > length {
		n = length
	}
	return n, nil
}

// ── Number / String / Boolean wrappers ───────────────────────────────────────────
//
// A wrapper method's `this` is either the primitive itself (called on a primitive via auto-boxing
// of the property read, e.g. (5).toString()) or a boxed wrapper object (new Number(5).toString()).
// thisNumberValue/thisStringValue/thisBoolValue extract the underlying primitive from both; ok is
// false when `this` is neither, and the method then throws a TypeError ("not generic").

func (vm *VM) thisNumberValue(this value.Value) (float64, bool) {
	if this.IsNumber() {
		return this.Number(), true
	}
	if this.IsObjectLike() {
		if p, ok := vm.boxedPrimitive(this.Ref()); ok && p.IsNumber() {
			return p.Number(), true
		}
	}
	return 0, false
}

func (vm *VM) thisStringValue(this value.Value) (value.Value, bool) {
	if this.IsString() {
		return this, true
	}
	if this.IsObjectLike() {
		if p, ok := vm.boxedPrimitive(this.Ref()); ok && p.IsString() {
			return p, true
		}
	}
	return value.Undefined, false
}

func (vm *VM) thisBoolValue(this value.Value) (bool, bool) {
	if this.IsBool() {
		return this.Payload != 0, true
	}
	if this.IsObjectLike() {
		if p, ok := vm.boxedPrimitive(this.Ref()); ok && p.IsBool() {
			return p.Payload != 0, true
		}
	}
	return false, false
}

// wrapTypeError builds a thrown TypeError (the standard "method is not generic" / bad-receiver case).
func wrapTypeError(vm *VM, msg string) error {
	return &ThrownError{Value: mustError(vm, "TypeError", msg)}
}

// hostNumberCtor/hostBooleanCtor/hostStringCtor: called plainly they convert; called via `new`
// (this is the fresh object) they box the primitive into it so coercion of the result unwraps it.
//
// "Called via `new`" is NewTarget, read from vm.hostNewTarget, never `this.IsObjectLike()`:
// 21.1.1.1 / 20.3.1.1 / 22.1.1.1 all branch on NewTarget alone, and an object receiver is legal on a
// plain call (`String.call([1,2,3], "z")`); boxing into it would overwrite the receiver's single
// ObjInternalOff slot (an array's elements, a function's code, Map/Set data).
func hostNumberCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	num := value.Number(0)
	if len(args) > 0 {
		// Number(value) is ToNumeric, not ToNumber: a BigInt converts to its real value 𝔽(ℝ(prim)),
		// it does NOT throw (unlike a bare ToNumber(bigint)).
		p, err := vm.toPrimitiveErr(arg(args, 0), hintNumber)
		if err != nil {
			return value.Undefined, err
		}
		if p.IsBigInt() {
			f, _ := vm.bigIntOf(p).Float64()
			num = value.Number(f)
		} else {
			n, nerr := vm.toNumberErr(p)
			if nerr != nil {
				return value.Undefined, nerr
			}
			num = value.Number(n)
		}
	}
	if vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.SetPrimitive(this, num)
	}
	return num, nil
}

func hostBooleanCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	b := value.Bool(vm.toBoolean(arg(args, 0)))
	if vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.SetPrimitive(this, b)
	}
	return b, nil
}

func hostStringCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	s := ""
	if len(args) > 0 {
		// String(symbol) as a PLAIN call yields the descriptive string (no throw); with `new` (this is the
		// allocated wrapper) the symbol-special case does not apply, so ToString runs and throws. Otherwise
		// ToString (which may run a user toString/@@toPrimitive).
		if a := arg(args, 0); a.IsSymbol() && !vm.hostNewTarget.IsFunction() {
			s = vm.toString(a)
		} else {
			cs, err := vm.toStringInline(a)
			if err != nil {
				return value.Undefined, err
			}
			s = cs
		}
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	if vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.SetPrimitive(this, sv)
	}
	return sv, nil
}

// hostNumberToLocaleString is Number.prototype.toLocaleString(locales, options): ThisNumberValue,
// then Construct(%NumberFormat%, « locales, options ») and FormatNumeric. Delegating (instead of
// falling back to toString) is what the spec requires, and it is the only way the two invariants
// test262 checks can hold: it must throw exactly what Intl.NumberFormat throws for bad
// locales/options, and return exactly what that formatter's format() returns.
func hostNumberToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	n, ok := vm.thisNumberValue(this)
	if !ok {
		return value.Undefined, vm.notGeneric("Number.prototype.toLocaleString", "Number")
	}
	if !vm.numberFormatCtor.IsFunction() { // realm without Intl: fall back to ToString(x)
		return vm.AllocString(vm.toString(value.Number(n)))
	}
	nf, err := vm.newNumberFormat(arg(args, 0), arg(args, 1), "Number.prototype.toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	return vm.nfFormatValue(nf, value.Number(n))
}

// numberToRadixString is Number::toString(x, radix) (6.1.6.1.20) for radix ≠ 10. Step 5 asks for
// integers n, k, s with radix^(k-1) ≤ s < radix^k and 𝔽(s × radix^(n-k)) = x, "and k is as SMALL as
// possible": the shortest digit string that round-trips to x. Step 6 lays those k digits out
// positionally (radix ≠ 10 never uses exponential notation).
func numberToRadixString(x float64, radix int) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case x == 0: // step 2 — ±0 both render "0", before the sign test can see the sign bit
		return "0"
	case math.IsInf(x, -1):
		return "-Infinity"
	case x < 0: // step 3
		return "-" + numberToRadixString(-x, radix)
	case math.IsInf(x, 1): // step 4
		return "Infinity"
	}
	// An integer below 2^53 is already its own answer: its round-to-nearest interval is narrower than
	// 1, so no coarser digit grid has a point in it, and the only way to shrink k is to strip trailing
	// radix-zeros off s, which step 6.a puts back.
	if x < 1<<53 && x == math.Trunc(x) {
		return strconv.FormatUint(uint64(x), radix)
	}
	digits, n := shortestRadixDigits(x, radix)
	k := len(digits)
	switch {
	case n >= k: // step 6.a — the point sits past the last digit
		return digits + strings.Repeat("0", n-k)
	case n > 0: // step 6.b
		return digits[:n] + "." + digits[n:]
	default: // step 6.c
		return "0." + strings.Repeat("0", -n) + digits
	}
}

// shortestRadixDigits solves step 5 of Number::toString for a finite x > 0: it returns the digits of s
// in base radix and the position n of the radix point, choosing the smallest k that round-trips.
//
// Everything is exact (big.Rat over the float's true value), and the loop is bounded in practice by
// ⌈53 / log2(radix)⌉ + 1 digits, since then the digit grid is finer than one ULP of x and the
// round-trip must succeed.
func shortestRadixDigits(x float64, radix int) (string, int) {
	exact := new(big.Rat).SetFloat64(x)
	// n is the unique integer with radix^(n-1) ≤ x < radix^n. Seed it from the float log and correct
	// with exact comparisons — the log is off by one near a power of the radix.
	n := int(math.Floor(math.Log(x)/math.Log(float64(radix)))) + 1
	for exact.Cmp(ratPow(radix, n)) >= 0 {
		n++
	}
	for exact.Cmp(ratPow(radix, n-1)) < 0 {
		n--
	}
	ri := big.NewInt(int64(radix))
	one := big.NewInt(1)
	// sn/sd is radix^(k-n), the reciprocal of one unit in the last of k digits. It is carried across
	// iterations and scaled by radix per digit, so a k-digit answer costs k multiplications rather
	// than k exponentiations.
	sn, sd := big.NewInt(1), big.NewInt(1)
	if e := 1 - n; e >= 0 {
		sn.Exp(ri, big.NewInt(int64(e)), nil)
	} else {
		sd.Exp(ri, big.NewInt(int64(-e)), nil)
	}
	hi, lo := new(big.Int).Set(ri), big.NewInt(1) // radix^k and radix^(k-1)
	// Growing k divides the grid spacing by radix, so it terminates: once the grid is finer than one
	// ULP of x the nearest grid point is inside x's round-to-nearest interval by construction.
	for {
		// s = round(x × radix^(k-n)) — the k leading digits of x, as one integer.
		s := roundQuoToEvenDigit(new(big.Int).Mul(exact.Num(), sn), new(big.Int).Mul(exact.Denom(), sd), radix)
		// radix^(k-1) ≤ s < radix^k is a hard part of step 5: outside it the digit string is not k
		// long and n would no longer name the radix point's position.
		if s.Cmp(hi) >= 0 {
			// Rounding carried past the leading digit. The carried value is radix^n, whose only legal
			// spelling is the single digit "1" one position further left; if it does not round-trip,
			// fall back to the largest k-digit s and let the neighbour scan finish the job.
			if f, _ := ratPow(radix, n).Float64(); f == x {
				return "1", n + 1
			}
			s.Sub(hi, one)
		}
		// The nearest s is the best candidate, but the round-to-nearest interval around x is
		// asymmetric at a power of two, so a neighbour can round-trip when the nearest one does not.
		for _, d := range []int64{0, -1, 1} {
			cand := new(big.Int).Add(s, big.NewInt(d))
			if cand.Cmp(lo) < 0 || cand.Cmp(hi) >= 0 {
				continue
			}
			v := new(big.Rat).SetFrac(new(big.Int).Mul(cand, sd), sn) // cand × radix^(n-k)
			if f, _ := v.Float64(); f == x {
				return cand.Text(radix), n
			}
		}
		if sd.Cmp(one) > 0 { // one more digit ⇒ one more factor of radix in the scale
			sd.Quo(sd, ri)
		} else {
			sn.Mul(sn, ri)
		}
		lo.Set(hi)
		hi.Mul(hi, ri)
	}
}

// roundQuoToEvenDigit rounds the non-negative fraction p/q to the nearest integer, breaking an exact
// tie toward the neighbour whose least significant base-radix digit is even.
//
// Unlike toFixed/toExponential, Number::toString step 5 states NO tie rule ("the least significant
// digit of s is not necessarily uniquely determined"), so both neighbours are conformant. Half-to-even
// on the digit is what V8 and JSC both do, which keeps the output stable against the engines this is
// diffed against.
func roundQuoToEvenDigit(p, q *big.Int, radix int) *big.Int {
	quo, rem := new(big.Int), new(big.Int)
	quo.QuoRem(p, q, rem)
	switch rem.Lsh(rem, 1).Cmp(q) {
	case 1:
		quo.Add(quo, big.NewInt(1))
	case 0:
		if new(big.Int).Mod(quo, big.NewInt(int64(radix))).Bit(0) == 1 {
			quo.Add(quo, big.NewInt(1))
		}
	}
	return quo
}

// dyadicExp returns the j for which a finite non-zero x is exactly m × 2^-j with m an ODD integer.
// It is what decides whether a decimal rounding of x can be an exact tie: x × 10^k = m × 5^k × 2^(k-j)
// with m × 5^k odd, so the product is a half-integer exactly when j = k+1.
func dyadicExp(x float64) int {
	fr, exp := math.Frexp(x)                        // x = fr × 2^exp with 0.5 ≤ |fr| < 1
	m := uint64(math.Abs(fr) * (1 << 53))           // the 53-bit significand, an integer
	return 53 - exp - bits.TrailingZeros64(m|1<<53) // |1<<53 keeps m == 0 (x == 0) from returning 64
}

// ratPow is radix^e as an exact rational, for either sign of e.
func ratPow(radix, e int) *big.Rat {
	p := new(big.Int).Exp(big.NewInt(int64(radix)), big.NewInt(int64(absInt(e))), nil)
	if e < 0 {
		return new(big.Rat).SetFrac(big.NewInt(1), p)
	}
	return new(big.Rat).SetInt(p)
}

// jsExponent rewrites a Go FormatFloat 'e' exponent ("1.5e+05") to the ECMAScript form ("1.5e+5"):
// the exponent keeps its sign but drops leading zeros (and is never empty).
func jsExponent(s string) string {
	i := strings.IndexByte(s, 'e')
	if i < 0 {
		return s
	}
	exp := s[i+1:]
	sign := exp[0]
	digits := strings.TrimLeft(exp[1:], "0")
	if digits == "" {
		digits = "0"
	}
	return s[:i] + "e" + string(sign) + digits
}

// formatFixed is steps 8-11 of Number.prototype.toFixed for a finite x with |x| < 10^21.
//
// Two things the spec insists on that strconv.FormatFloat(x, 'f', f, 64) gets wrong:
//
//   - Step 9 splits the sign off with "If x < 0", and -0 < 0 is FALSE, so -0 never grows a minus
//     sign; Go formats from the sign BIT.
//   - Step 10.a picks the n minimising |n/10^f - x| and, "if there are two such n, pick the LARGER
//     n": ties away from zero once the sign is gone. Go rounds half-to-even (8.125 -> "8.12").
//
// The tie can only be recognised on the float's exact value, so n is computed over a big.Rat.
func formatFixed(x float64, f int) string {
	s := ""
	if x < 0 { // step 9 — deliberately NOT math.Signbit: -0 keeps no sign
		s, x = "-", -x
	}
	if x == 0 {
		// -0 reaches here with its sign bit intact, and strconv formats from the bit; the literal 0
		// drops it, as step 9's "x < 0" requires.
		return s + strconv.FormatFloat(0, 'f', f, 64)
	}
	// strconv is correctly rounded, so it can only disagree with "pick the larger n" on an exact tie —
	// and x × 10^f is exactly a half-integer only when x is m × 2^-(f+1) with m odd (see dyadicExp).
	// Every other value, which is nearly every call, keeps the cheap path.
	if dyadicExp(x) != f+1 {
		return s + strconv.FormatFloat(x, 'f', f, 64)
	}
	// step 10.a: n = round(x × 10^f), ties away from zero.
	scaled := new(big.Rat).SetFloat64(x)
	scaled.Mul(scaled, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(f)), nil)))
	m := roundRatHalfUp(scaled).String()
	if f == 0 { // step 10.b/10.c: no fraction, m is the whole result
		return s + m
	}
	if len(m) <= f { // step 10.c: pad so there is at least one digit before the point
		m = strings.Repeat("0", f+1-len(m)) + m
	}
	return s + m[:len(m)-f] + "." + m[len(m)-f:]
}

// formatExponential is the prec≥0 path of Number::toExponential: exactly prec digits after the decimal
// point, rounding ties AWAY FROM ZERO (the spec's "pick the larger n"), which strconv's round-half-to-
// even gets wrong ((25).toExponential(0) is "3e+1"). The exact decimal rounding runs over the float's
// exact value via math/big.Rat.
func formatExponential(x float64, prec int) string {
	neg := math.Signbit(x) && x != 0
	if neg {
		x = -x
	}
	mant, e := "0", 0
	if x != 0 {
		digits, exp := exponentialDigitsHalfUp(x, prec)
		e = exp
		if prec == 0 {
			mant = digits
		} else {
			mant = digits[:1] + "." + digits[1:]
		}
	} else if prec > 0 {
		mant = "0." + strings.Repeat("0", prec)
	}
	sign := "+"
	if e < 0 {
		sign = "-"
		e = -e
	}
	s := mant + "e" + sign + strconv.Itoa(e)
	if neg {
		s = "-" + s
	}
	return s
}

// exponentialDigitsHalfUp returns the prec+1 significant digits of x>0 (rounded ties-away-from-zero)
// and the decimal exponent e of the leading digit: the (e, n) pair of toExponential step 11 and
// toPrecision step 10.b, whose common requirement is that n × 10^(e-prec) be as close to x as possible.
//
// e must be floor(log10(x)), not the exponent of x's shortest decimal form, which can be one higher
// (1e-21 is really 9.99999999999999908…e-22). The shortest form is only a seed, corrected against the
// exact value.
func exponentialDigitsHalfUp(x float64, prec int) (string, int) {
	// strconv's prec+1-digit 'e' form already IS the closest such decimal to x, carry included, so it
	// can only disagree with "pick the larger n" on an exact tie — and x × 10^(prec-e) is a half-integer
	// only when x is m × 2^-(prec-e+1) with m odd. (When strconv's own rounding carried, its e is one
	// past floor(log10 x) and this test can miss a tie; that is safe, because a tie that carries rounds
	// up under BOTH rules.)
	fast := strconv.FormatFloat(x, 'e', prec, 64)
	fi := strings.IndexByte(fast, 'e')
	fe, _ := strconv.Atoi(fast[fi+1:])
	if dyadicExp(x) != prec-fe+1 {
		return strings.Replace(fast[:fi], ".", "", 1), fe
	}
	r := new(big.Rat).SetFloat64(x)
	es := strconv.FormatFloat(x, 'e', -1, 64)
	e, _ := strconv.Atoi(es[strings.IndexByte(es, 'e')+1:])
	for r.Cmp(ratPow(10, e+1)) >= 0 {
		e++
	}
	for r.Cmp(ratPow(10, e)) < 0 {
		e--
	}
	n := roundRatHalfUp(new(big.Rat).Quo(r, ratPow(10, e-prec)))
	// A carry off the top ((9.99).toExponential(1) → 1.0e+1) puts n at 10^(prec+1), one digit too wide;
	// the only in-range answer is then the leading 1 at the next exponent up.
	if hi := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(prec+1)), nil); n.Cmp(hi) >= 0 {
		n.Div(hi, big.NewInt(10))
		e++
	}
	return n.String(), e
}

// roundRatHalfUp rounds a non-negative rational to the nearest integer, ties away from zero.
func roundRatHalfUp(r *big.Rat) *big.Int {
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)
	if new(big.Int).Mul(rem, big.NewInt(2)).CmpAbs(r.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

func absInt(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// formatPrecision renders x with exactly p significant digits, following the ECMAScript toPrecision
// notation rule, then lays the digits out as fixed-point or exponential text, keeping trailing zeros.
//
// Step 10.b picks the e and n with 10^(p-1) ≤ n < 10^p minimising |n × 10^(e-p+1) - x| and, on a tie,
// "the e and n for which n × 10^(e-p+1) is LARGER": ties away from zero, the same rule toExponential
// obeys. strconv.FormatFloat rounds half-to-even, so the digits come from the exact-rational rounder
// shared with toExponential.
func formatPrecision(x float64, p int) string {
	if x == 0 {
		if p == 1 {
			return "0"
		}
		return "0." + strings.Repeat("0", p-1)
	}
	neg := math.Signbit(x)
	digits, e := exponentialDigitsHalfUp(math.Abs(x), p-1) // p digits + the exponent of the leading one
	var out string
	switch {
	case e < -6 || e >= p:
		// Exponential: one digit, point, the rest, then the JS-style exponent.
		if p == 1 {
			out = digits
		} else {
			out = digits[:1] + "." + digits[1:]
		}
		sign := "+"
		if e < 0 {
			sign = "-"
			e = -e
		}
		out += "e" + sign + strconv.Itoa(e)
	case e >= 0:
		// Fixed, decimal point after e+1 digits.
		if e+1 >= len(digits) {
			out = digits + strings.Repeat("0", e+1-len(digits))
		} else {
			out = digits[:e+1] + "." + digits[e+1:]
		}
	default:
		// Fixed, 0 < |x| < 1: "0.00…" then the digits.
		out = "0." + strings.Repeat("0", -e-1) + digits
	}
	if neg {
		return "-" + out
	}
	return out
}

// ── String.prototype ──────────────────────────────────────────────────────────────
// Indices are UTF-16 code units (JS semantics), so the receiver is decoded to a []uint16 once.

func (vm *VM) thisUnits(this value.Value) ([]uint16, bool) {
	s, ok := vm.thisStringValue(this)
	if !ok {
		return nil, false
	}
	return wtf8.Decode(vm.strContentBE(s.Ref())), true
}

// ── Final_Sigma ─────────────────────────────────────────────────────────────────
//
// GREEK CAPITAL LETTER SIGMA is the one language-INSENSITIVE conditional mapping in
// SpecialCasing.txt: it lowercases to ς (final sigma) when the Final_Sigma condition holds and to σ
// otherwise. The condition (Unicode Core Spec, table "Conditional Mappings") is
//
//	Before C: \p{cased} (\p{Case_Ignorable})*        After C: ¬( (\p{Case_Ignorable})* \p{cased} )
//
// and the scan tests Case_Ignorable FIRST: a character that is BOTH cased and case-ignorable
// (U+0345 COMBINING GREEK YPOGEGRAMMENI) is SKIPPED, not accepted as the preceding cased letter.
// x/text/cases accepts it, so the sigma is decided here instead.
//
// Splitting at each U+03A3 is safe: Σ is the only character whose lowering depends on surrounding
// context in a way a Σ boundary could disturb (the Lithuanian/Turkish conditionals key off dotted I
// and combining marks above, and Σ has ccc=0, which terminates those contexts anyway).
const capitalSigma = "Σ"

// ── Lithuanian More_Above ────────────────────────────────────────────────────────
//
// SpecialCasing.txt's Lithuanian block gives I, J and I-WITH-OGONEK a lowercase mapping that appends
// COMBINING DOT ABOVE when the More_Above condition holds:
//
//	0049; 0069 0307; …; lt More_Above;   # I
//	004A; 006A 0307; …; lt More_Above;   # J
//	012E; 012F 0307; …; lt More_Above;   # Į
//
// More_Above (Unicode Core Spec, "Context Specification for Casing"): C is followed by a character of
// combining class 230 (Above) with no intervening character of combining class 0 or 230.
//
// The DOT is part of the mapping OF C, so it lands immediately after the lowercased letter and ahead of
// everything that followed it. x/text/cases instead emits it after the intervening marks, which
// reorders the combining sequence. These three are decided here, like capitalSigma.
var ltDotAbove = map[rune]rune{'I': 'i', 'J': 'j', 'Į': 'į'}

// isLithuanian reports whether the tag's base language is Lithuanian — the only language whose casing
// conditionals this file overrides.
func isLithuanian(tag language.Tag) bool {
	base, _ := tag.Base()
	return base.String() == "lt"
}

// moreAbove is the More_Above condition, evaluated over the text FOLLOWING the character.
func moreAbove(after string) bool {
	for _, r := range after {
		switch norm.NFC.PropertiesString(string(r)).CCC() {
		case 230:
			return true // an Above mark, reached with nothing blocking in between
		case 0:
			return false // a starter ends the combining sequence
		}
	}
	return false
}

// lowerFullCase is the Unicode default (or locale tag's) full lowercase mapping with the conditional
// mappings the spec defines and x/text gets wrong — Final_Sigma everywhere, More_Above in Lithuanian —
// resolved here. Every other character is handed to x/text verbatim, in runs.
//
// Splitting the string at those characters is safe: they are the only ones whose lowering depends on
// surrounding context in a way a split could disturb. Σ has combining class 0 and so terminates a
// More_Above context anyway, and I/J/Į are split only when the language is Lithuanian, whose remaining
// conditional (0307 after a soft-dotted letter) applies to the UPPERCASE direction only.
func lowerFullCase(s string, tag language.Tag) string {
	lt := isLithuanian(tag)
	if !lt && !strings.Contains(s, capitalSigma) {
		return cases.Lower(tag).String(s) // no conditional mapping to correct
	}
	caser := cases.Lower(tag)
	var b strings.Builder
	run := 0 // start of the pending run to hand to x/text unchanged
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		var replacement string
		switch {
		case r == 'Σ': // GREEK CAPITAL LETTER SIGMA
			if precededByCased(s[:i]) && !followedByCased(s[i+size:]) {
				replacement = "ς" // final sigma
			} else {
				replacement = "σ"
			}
		case lt && ltDotAbove[r] != 0 && moreAbove(s[i+size:]):
			replacement = string(ltDotAbove[r]) + "̇"
		default:
			i += size
			continue
		}
		b.WriteString(caser.String(s[run:i]))
		b.WriteString(replacement)
		i += size
		run = i
	}
	b.WriteString(caser.String(s[run:]))
	return b.String()
}

// precededByCased matches `\p{cased} (\p{Case_Ignorable})*` against the END of before.
func precededByCased(before string) bool {
	for len(before) > 0 {
		r, size := utf8.DecodeLastRuneInString(before)
		before = before[:len(before)-size]
		if unicodedb.JSCaseIgnorable(r) {
			continue
		}
		return unicodedb.JSCased(r)
	}
	return false
}

// followedByCased matches `(\p{Case_Ignorable})* \p{cased}` against the START of after.
func followedByCased(after string) bool {
	for len(after) > 0 {
		r, size := utf8.DecodeRuneInString(after)
		after = after[size:]
		if unicodedb.JSCaseIgnorable(r) {
			continue
		}
		return unicodedb.JSCased(r)
	}
	return false
}

// localeCase is the shared body of toLocale{Upper,Lower}Case: CanonicalizeLocaleList(locales), then
// case-map s with the FIRST requested locale (Turkish/Azeri dotless-i, Lithuanian dot-above, …); an
// empty list (or no locale-specific rule) falls back to the Unicode default, exactly like toUpperCase.
func (vm *VM) localeCase(s string, localeList value.Value, upper bool) (value.Value, error) {
	locales, err := vm.canonicalizeLocaleList(localeList)
	if err != nil {
		return value.Undefined, err
	}
	tag := language.Und
	if len(locales) > 0 {
		tag = language.Make(locales[0]) // case mapping keys off the first requested locale's base language
	}
	if upper {
		return vm.AllocString(cases.Upper(tag).String(s))
	}
	return vm.AllocString(lowerFullCase(s, tag))
}

// indexOfUnits returns the first index ≥ from at which needle occurs in hay (UTF-16 units), or -1. It
// works in blocks of positions whose compares come to about pollBlock at most, and polls between them,
// the first block free: a long needle that nearly matches at every position is quadratic, and a block of
// one position is then the unit. The block is a power of two, so no division is paid per call.
func (vm *VM) indexOfUnits(hay, needle []uint16, from int) (int, error) {
	if from < 0 {
		from = 0
	}
	if len(needle) == 0 {
		return min(from, len(hay)), nil
	}
	last := len(hay) - len(needle)
	first := needle[0]
	step := max(pollBlock>>bits.Len(uint(len(needle))), 1)
	for lo := from; lo <= last; lo += step {
		if lo > from {
			if err := vm.pollBy(step * len(needle)); err != nil {
				return -1, err
			}
		}
		for i, hi := lo, min(lo+step, last+1); i < hi; i++ {
			if hay[i] != first {
				continue
			}
			j := 1
			for j < len(needle) && hay[i+j] == needle[j] {
				j++
			}
			if j == len(needle) {
				return i, nil
			}
		}
	}
	return -1, nil
}

// ── globals + Math ──────────────────────────────────────────────────────────────
// The global isNaN/isFinite DO coerce their argument (unlike Number.isNaN/isFinite).

// radixDigitsToFloat is steps 17-18 of parseInt: mathInt is "the integer value that is represented by
// Z in radix-R notation", one EXACT integer, and only then is it rounded once by 𝔽(mathInt).
//
// Accumulating `n = n*radix + d` in a float64 would round after every digit and the errors compound.
// The uint64 loop below stops the moment the running value could leave the exactly-representable
// integers, and the tail is redone exactly in big.Int, so a short input costs no allocation.
func radixDigitsToFloat(z string, radix int) float64 {
	const maxExact = uint64(1) << 53 // every integer ≤ 2^53 is a distinct float64
	acc, wide := uint64(0), false
	for i := 0; i < len(z) && !wide; i++ {
		d := uint64(digitVal(z[i]))
		if acc > (maxExact-d)/uint64(radix) { // the next step would leave the exact range
			wide = true
			break
		}
		acc = acc*uint64(radix) + d
	}
	if !wide {
		return float64(acc)
	}
	// Bound the big.Int work by the ANSWER, not by the input: big.Int.SetString on an attacker-sized
	// digit string is super-linear, so a long string is a CPU-DoS unless the hopeless cases are
	// decided arithmetically first. A run of m SIGNIFICANT radix-R digits denotes at least R^(m-1), so
	// once (m-1)·log2(R) ≥ 1024 the exact integer is ≥ 2^1024, past the top of the double range, and
	// 𝔽(mathInt) is +∞ whatever the remaining digits are. That leaves SetString at most ~309 decimal
	// (~1025 binary) digits.
	//
	// Leading zeros are stripped first so the count is of significant digits: "0"×2000+"42" is 42, not ∞.
	z = strings.TrimLeft(z, "0")
	if maxDigits := int(math.Ceil(1024/math.Log2(float64(radix)))) + 1; len(z) > maxDigits {
		return math.Inf(1) // parseInt applies the sign to this magnitude (step 19)
	}
	// Every byte of z is already a valid radix digit, so SetString cannot fail; the check only keeps a
	// nil big.Int out of SetInt.
	bi, ok := new(big.Int).SetString(z, radix)
	if !ok {
		return math.NaN()
	}
	f, _ := new(big.Float).SetInt(bi).Float64() // one round-to-nearest, ±Inf past the range
	return f
}

// digitVal maps an ASCII base-36 digit to its value (0–35), or -1 if not one.
func digitVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return -1
}

// floatPrefixLen returns the byte length of the longest prefix of s that strconv.ParseFloat accepts
// as a decimal float: [+-]? ( D+ (.D*)? | .D+ ) ([eE][+-]?D+)? . Returns 0 if there is none.
func floatPrefixLen(s string) int {
	i, digits := 0, 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i, digits = i+1, digits+1
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i, digits = i+1, digits+1
		}
	}
	if digits == 0 {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') { // exponent only counts if it has digits
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		exp := 0
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j, exp = j+1, exp+1
		}
		if exp > 0 {
			i = j
		}
	}
	return i
}

// math1 adapts a unary float64→float64 function (the bulk of Math) into a host function.
//
// Every one of these methods opens with "Let n be ? ToNumber(x)" (21.3.2.1 and siblings), so the
// coercion is the FALLIBLE one: an Object runs ToPrimitive→valueOf (a side effect whose throw must
// propagate), and a Symbol or BigInt argument is a TypeError. vm.toNumber is the infallible form and
// hands value.ToNumber an object, which yields NaN.
func math1(f func(float64) float64) HostFunc {
	return func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		n, err := vm.toNumberErr(arg(args, 0))
		if err != nil {
			return value.Undefined, err
		}
		return value.Number(f(n)), nil
	}
}

// jsRound is Math.round: round half toward +∞ (so round(-0.5) is -0, not -1), unlike Go's
// round-half-away-from-zero. Computed via floor(x) plus a fractional test rather than floor(x+0.5),
// which overshoots near 0.5 and loses precision for large magnitudes. NaN/±∞ pass through.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x // NaN, ±∞, ±0 unchanged
	}
	if x > 0 && x < 0.5 {
		return 0
	}
	if x < 0 && x >= -0.5 {
		return math.Copysign(0, -1) // (-0.5, 0) rounds to -0
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		return f + 1
	}
	return f
}

// coerceArgsToNumbers applies ToNumber to every argument in order (a throwing valueOf / a Symbol
// propagates), so callers that compare/aggregate still coerce all args even when an early one is NaN.
func (vm *VM) coerceArgsToNumbers(args []value.Value) ([]float64, error) {
	out := make([]float64, len(args))
	for i, a := range args {
		n, err := vm.toNumberErr(a)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

// math2Args coerces exactly the first TWO arguments with the fallible ToNumber, left to right — the
// shape of Math.pow / Math.atan2 / Math.imul, whose spec text is "? ToNumber(a)" then "? ToNumber(b)".
// It deliberately does not touch args[2:]: unlike the variadic max/min/hypot, a third argument to a
// binary Math method is ignored and its valueOf must NOT run.
func (vm *VM) math2Args(args []value.Value) (float64, float64, error) {
	a, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return 0, 0, err
	}
	b, err := vm.toNumberErr(arg(args, 1))
	if err != nil {
		return 0, 0, err
	}
	return a, b, nil
}

// hostMathRandom is Math.random: V8's xorshift128+ step over the state in the header
// (mem.HdrMathRandom, seeded by installMath), the result the new first word's top 52 bits as a
// fraction in [0, 1).
func hostMathRandom(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	s1 := vm.mem.ReadUint64(mem.HdrMathRandom)
	s0 := vm.mem.ReadUint64(mem.HdrMathRandom + 8)
	vm.mem.WriteUint64(mem.HdrMathRandom, s0)
	s1 ^= s1 << 23
	s1 ^= s1 >> 17
	s1 ^= s0
	s1 ^= s0 >> 26
	vm.mem.WriteUint64(mem.HdrMathRandom+8, s1)
	return value.Number(math.Float64frombits(s0>>12|math.Float64bits(1)) - 1), nil
}

// sumPrecise iteration state: minus-zero is the seed (so an empty / all-(-0) sum is -0); any value
// promotes it. plus/minus-infinity collapse to not-a-number if both signs appear.
const (
	sumMinusZero = iota
	sumFinite
	sumPlusInf
	sumMinusInf
	sumNaN
)

// hostMathSumPrecise is Math.sumPrecise(items): the correctly-rounded sum of an iterable of Numbers.
// Finite addends accumulate as exact rationals (big.Rat — every float64 is exact) and round ONCE at
// the end, so cancellation/precision is exact (the whole point of the proposal). NaN and mixed ±∞
// give NaN; a single-signed ∞ gives that ∞; an empty or all-(-0) sum gives -0.
func hostMathSumPrecise(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	iter, next, err := vm.getIteratorRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	state := sumMinusZero
	sum := new(big.Rat)
	for {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v, done, serr := vm.iterBindStep(iter, next, false)
		if serr != nil {
			return value.Undefined, serr
		}
		if done {
			break
		}
		if !v.IsNumber() { // every element is type-checked, even after NaN (close on the abrupt completion)
			_ = vm.iterClose(iter)
			return value.Undefined, vm.throwType("Math.sumPrecise: every value must be a Number")
		}
		if state == sumNaN {
			continue
		}
		n := v.Number()
		switch {
		case math.IsNaN(n):
			state = sumNaN
		case math.IsInf(n, 1):
			if state == sumMinusInf {
				state = sumNaN
			} else {
				state = sumPlusInf
			}
		case math.IsInf(n, -1):
			if state == sumPlusInf {
				state = sumNaN
			} else {
				state = sumMinusInf
			}
		case n == 0 && math.Signbit(n):
			// -0 leaves the state and the running sum untouched (so it cannot promote minus-zero).
		default:
			if state == sumMinusZero {
				state = sumFinite
			}
			if state == sumFinite { // a finite addend is ignored once the sum is already ±∞
				sum.Add(sum, new(big.Rat).SetFloat64(n))
			}
		}
	}
	switch state {
	case sumNaN:
		return value.Number(math.NaN()), nil
	case sumPlusInf:
		return value.Number(math.Inf(1)), nil
	case sumMinusInf:
		return value.Number(math.Inf(-1)), nil
	case sumMinusZero:
		return value.Number(math.Copysign(0, -1)), nil
	default:
		f, _ := sum.Float64() // exact rational → nearest float64 (±Inf on overflow)
		return value.Number(f), nil
	}
}

// ── Function.prototype.call / apply (host→JS) ─────────────────────────────────────

func hostFuncCall(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsFunction() {
		return value.Undefined, vm.forwardNonFunction("Function.prototype.call", this)
	}
	var rest []value.Value
	if len(args) > 1 {
		rest = args[1:]
	}
	return vm.forwardCall(this, arg(args, 0), rest)
}

func hostFuncApply(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsFunction() {
		return value.Undefined, vm.forwardNonFunction("Function.prototype.apply", this)
	}
	argArray := arg(args, 1)
	if argArray == value.Undefined || argArray == value.Null {
		return vm.forwardCall(this, arg(args, 0), nil)
	}
	list, err := vm.createListFromArrayLike(argArray)
	if err != nil {
		return value.Undefined, err
	}
	return vm.forwardCall(this, arg(args, 0), list)
}

// forwardCall is a forwarding builtin's last act (Function.prototype.call and apply, Reflect.apply
// and construct): the call it makes for JS. The builtin uses nothing after it returns, so its own
// hold on collection (callHost counts it in hostCallDepth) is lifted for the call (hostLifted), as
// if JS had called fn itself. A builtin further up the stack still holds. The arguments, which apply
// built from an array-like, live in Go alone until a callee frame takes them, and JS can run before
// one does (a proxy's trap lookup), so they are held (closeRoots) for the call. The builtin stays an activation for the call stack's
// accounting (enterHostActivation). Without this, everything node's
// lib calls through ReflectApply or FunctionPrototypeCall, a CommonJS module body included, ran
// unable to collect.
func (vm *VM) forwardCall(fn, this value.Value, args []value.Value) (value.Value, error) {
	mark := vm.holdRoots(args...)
	vm.hostLifted++
	res, err := vm.Call(fn, this, args)
	vm.hostLifted--
	vm.releaseRoots(mark)
	return res, err
}

// hostFuncBind implements Function.prototype.bind(thisArg, ...boundArgs): a new function that, when
// called, invokes `this` with the bound thisArg and the bound args followed by the call args.
func hostFuncBind(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !this.IsFunction() {
		return value.Undefined, vm.throwType("Bind must be called on a function")
	}
	var bound []value.Value
	if len(args) > 1 {
		bound = args[1:]
	}
	f, err := vm.newBoundFunction(this, arg(args, 0), bound)
	if err != nil {
		return value.Undefined, err
	}
	// length = max(0, ToIntegerOrInfinity(target.length) - boundArgs), only when target has an own
	// numeric "length"; +Inf stays +Inf. (SetFunctionLength after BoundFunctionCreate.)
	//
	// Step 4 is `? HasOwnProperty(Target, "length")`, the OBSERVABLE [[GetOwnProperty]], not a scan of
	// the receiver's own entry table: a Proxy owns no entries, so the trap-blind hasOwnProp would
	// report false for a proxy-wrapped function. The fallible form forwards to the
	// getOwnPropertyDescriptor trap (or, absent one, to the target).
	//
	// A target whose length and name are deferred (FuncFlagLazyMeta) has them as data properties its
	// FuncProto says, read without making them.
	length := 0.0
	lazy := vm.lazyFuncCell(this.Ref(), value.FuncFlagLazyMeta)
	var lazyLength float64
	var lazyName string
	targetHasLength := lazy != 0
	if lazy != 0 {
		lazyLength, lazyName = vm.lazyMeta(lazy)
		vm.noteLazyMeta(lazy, lazyLength, lazyName)
	} else if targetHasLength, err = vm.hasOwnProperty(this.Ref(), vm.lengthKeyRef()); err != nil {
		return value.Undefined, err
	}
	if targetHasLength {
		tl := value.Number(lazyLength)
		if lazy == 0 {
			var lerr error
			if tl, lerr = vm.GetProperty(this, "length"); lerr != nil {
				return value.Undefined, lerr
			}
		}
		if tl.IsNumber() {
			n := tl.Number()
			if math.IsNaN(n) {
				n = 0
			}
			if length = math.Trunc(n) - float64(len(bound)); length <= 0 {
				length = 0 // clamp to a non-negative +0 (≤ catches -0, which < would keep)
			}
		}
	}
	if err := vm.setFuncLength(f.Ref(), length); err != nil {
		return value.Undefined, err
	}
	// name = "bound " + (target.name when it is a String, else ""). SetFunctionName(F, targetName, "bound").
	var tn value.Value
	if lazy == 0 {
		var nerr error
		if tn, nerr = vm.GetProperty(this, "name"); nerr != nil {
			return value.Undefined, nerr
		}
	}
	var b arenastr.Builder
	b.Init(vm.mem)
	if err := b.WriteString("bound "); err != nil {
		return value.Undefined, err
	}
	switch {
	case lazy != 0:
		err = b.WriteString(lazyName)
	case tn.IsString():
		err = b.WriteRef(tn.Ref())
	case tn.IsStringConst():
		err = b.WriteString(vm.toString(tn))
	}
	if err != nil {
		return value.Undefined, err
	}
	name, err := b.Finish()
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(f.Ref(), vm.nameKeyRef(), value.NewString(name), value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return f, nil
}

// arrayToValues copies the dense elements of an array value into a slice (nil if v is not an array)
// — the bridge for apply's argument array.
// spreadArgs is a call-spread's argument list: `...arr` exactly as %ArrayIteratorPrototype%'s own next()
// produces it: the length re-read every step (a hole's getter may grow or shrink the array) and each
// index read with a full [[Get]]. The compiler hands a call-spread either its own fresh array
// (OpAppendSpread/OpAppendElem: dense and plain, where this is a straight copy) or, for a lone
// `f(...g)` whose g passed the for-of entry guard, g itself, which is why the per-step semantics matter.
func (vm *VM) spreadArgs(arr value.Value) ([]value.Value, error) {
	if !arr.IsObjectLike() {
		return nil, nil
	}
	r := arr.Ref()
	var out []value.Value
	for k := int64(0); ; k++ {
		if k&(pollBlock-1) == 0 && k > 0 {
			if err := vm.pollBy(pollBlock); err != nil {
				return nil, err
			}
		}
		elems := vm.arrayElements(r)
		var n int64
		if elems != 0 {
			n = int64(vm.readU32(elems, value.ElemLengthOff))
		} else {
			var err error
			if n, err = vm.lengthOfArrayLike(arr); err != nil {
				return nil, err
			}
		}
		if k >= n {
			return out, nil
		}
		if elems != 0 && uint32(k) < vm.readU32(elems, value.ElemCapOff) {
			if s := vm.rawSlot(elems, uint32(k)); !s.IsMissing() && !s.IsElemDesc() {
				out = append(out, vm.elemAt(elems, uint32(k)))
				continue
			}
		}
		v, err := vm.getIndexValue(arr, value.Number(float64(k)))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

// plainArrayValues is spreadArgs for an array whose every element below its length is a present plain
// value: then no user code can run, and ok reports it. Anything else (a hole, an accessor element, a
// sparse array) returns ok=false, for a caller that must register its exit first before JS may run.
func (vm *VM) plainArrayValues(arr value.Value) (vals []value.Value, ok bool) {
	if !arr.IsObjectLike() {
		return nil, false
	}
	elems := vm.arrayElements(arr.Ref())
	if elems == 0 {
		return nil, false
	}
	n := vm.readU32(elems, value.ElemLengthOff)
	if n > vm.readU32(elems, value.ElemCapOff) {
		return nil, false
	}
	vals = make([]value.Value, n)
	for i := range n {
		if s := vm.rawSlot(elems, i); s.IsMissing() || s.IsElemDesc() {
			return nil, false
		}
		vals[i] = vm.elemAt(elems, i)
	}
	return vals, true
}

func (vm *VM) arrayToValues(v value.Value) []value.Value {
	if !v.IsObjectLike() {
		return nil
	}
	elems := vm.arrayElements(v.Ref())
	if elems == 0 {
		return nil
	}
	n := vm.readU32(elems, value.ElemLengthOff)
	out := make([]value.Value, n)
	for i := range n {
		out[i] = vm.elemAt(elems, i)
	}
	return out
}

// ── Array.prototype iteration methods (host→JS callbacks) ─────────────────────────
//
// Each invokes its callback as cb(element, index, array) (reduce: cb(acc, element, index, array))
// through vm.Call. The element is re-fetched from a fresh arrayElements each step because a
// callback can grow the array and repoint its elements cell; length is snapshotted at entry.

// iterStep fetches element i (generic [[Get]]) and calls cb(element, i, O) with receiver thisArg, where
// O is the ToObject'd receiver (refValue(objRef)) — for a primitive receiver that is the wrapper, not
// the raw primitive.
func (vm *VM) iterStep(cb, thisArg value.Value, objRef uint32, i int64) (result, el value.Value, err error) {
	if el, err = vm.idxGet(objRef, i); err != nil {
		return value.Undefined, value.Undefined, err
	}
	result, err = vm.iterStepEl(cb, thisArg, objRef, i, el)
	return result, el, err
}

// iterStepEl is iterStep with the element already read (the iterGetPresent pairing — the has+get+call
// sequence then derives the element store once per element, not three times).
func (vm *VM) iterStepEl(cb, thisArg value.Value, objRef uint32, i int64, el value.Value) (value.Value, error) {
	// Pass the (element, index, array) callback args on the mem stack instead of a fresh Go slice — no
	// per-element allocation, and the layout native code would emit. callWindow reads them back via getReg.
	argFrame, ferr := vm.pushFrame(3)
	if ferr != nil {
		return value.Undefined, ferr
	}
	vm.setReg(argFrame, 0, el)
	vm.setReg(argFrame, 1, value.Number(float64(i)))
	vm.setReg(argFrame, 2, vm.refValue(objRef))
	result, err := vm.callWindow(cb, thisArg, argFrame, 3)
	vm.mem.PopFrame(argFrame)
	return result, err
}

// iterGetPresent is the HasProperty+Get pair every iteration method runs per element, sharing one
// element-store derivation: a present dense in-bounds element answers with a single bounds+slot
// check; everything else (holes, sparse tails, typed arrays, array-likes) falls back to the exact
// iterHas + idxGet sequence.
func (vm *VM) iterGetPresent(objRef uint32, i int64) (el value.Value, present bool, err error) {
	if elems := vm.arrayElements(objRef); elems != 0 &&
		uint64(i) < uint64(vm.readU32(elems, value.ElemLengthOff)) &&
		uint64(i) < uint64(vm.readU32(elems, value.ElemCapOff)) {
		if !vm.rawSlot(elems, uint32(i)).IsMissing() {
			return vm.elemAt(elems, uint32(i)), true, nil
		}
	}
	has, err := vm.iterHas(objRef, i)
	if err != nil || !has {
		return value.Undefined, false, err
	}
	el, err = vm.idxGet(objRef, i)
	return el, true, err
}

// requireCallback resolves (callback, thisArg) from args, erroring if the callback is not callable.
func (vm *VM) requireCallback(args []value.Value) (cb, thisArg value.Value, err error) {
	cb, thisArg = arg(args, 0), arg(args, 1)
	if !cb.IsFunction() {
		return value.Undefined, value.Undefined, vm.throwType(vm.defaultCallSite(cb) + " is not a function")
	}
	return cb, thisArg, nil
}

// hostArrayFrom is Array.from(items, mapFn?, thisArg?): builds a new array from an iterable or an
// array-like, optionally mapping each element. The `this` value, if a constructor, governs the result.
func hostArrayFrom(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	items := arg(args, 0)
	mapFn := arg(args, 1)
	thisArg := arg(args, 2)
	hasMap := mapFn != value.Undefined
	if hasMap && !mapFn.IsFunction() {
		return value.Undefined, vm.notCallableError(mapFn, errSite{})
	}
	itMethod, err := vm.iteratorMethod(items, "%Array%.from") // GetMethod(items, @@iterator): primitive-aware, throws if non-callable
	if err != nil {
		return value.Undefined, err
	}
	if itMethod != value.Undefined {
		// Iterator path: C-construct with no length, then CreateDataPropertyOrThrow each step; an abrupt
		// map/define closes the iterator (IteratorClose) before propagating.
		a, err := vm.arrayCreateFromCtor(this, 0, false)
		if err != nil {
			return value.Undefined, err
		}
		iter, nextM, err := vm.getIteratorRecord(items)
		if err != nil {
			return value.Undefined, err
		}
		for k := int64(0); ; k++ {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			v, done, err := vm.iterBindStep(iter, nextM, false)
			if err != nil {
				return value.Undefined, err
			}
			if done {
				return a, vm.setSeqLengthThrow(a.Ref(), k)
			}
			if hasMap {
				mv, cerr := vm.call2(mapFn, thisArg, v, value.Number(float64(k)))
				if cerr != nil {
					vm.iterClose(iter) // original throw wins; close error discarded
					return value.Undefined, cerr
				}
				v = mv
			}
			if cerr := vm.idxCreateDataThrow(a.Ref(), k, v); cerr != nil {
				vm.iterClose(iter)
				return value.Undefined, cerr
			}
		}
	}
	// Array-like path: ToObject + LengthOfArrayLike, C-construct with len, then CreateDataPropertyOrThrow.
	o, err := vm.toObject(items) // a nullish `items` (no @@iterator) throws here
	if err != nil {
		return value.Undefined, err
	}
	n, err := vm.lengthOfArrayLike(o)
	if err != nil {
		return value.Undefined, err
	}
	a, err := vm.arrayCreateFromCtor(this, n, true)
	if err != nil {
		return value.Undefined, err
	}
	for k := int64(0); k < n; k++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v, err := vm.getMember(o.Ref(), strconv.FormatInt(k, 10))
		if err != nil {
			return value.Undefined, err
		}
		if hasMap {
			if v, err = vm.call2(mapFn, thisArg, v, value.Number(float64(k))); err != nil {
				return value.Undefined, err
			}
		}
		if err := vm.idxCreateDataThrow(a.Ref(), k, v); err != nil {
			return value.Undefined, err
		}
	}
	return a, vm.setSeqLengthThrow(a.Ref(), n)
}

// hostArrayOf is Array.of(...items): a new array of the arguments. The `this` value, if a constructor,
// governs the result (Construct(C, «len»)); else an ordinary array. Elements via CreateDataPropertyOrThrow.
func hostArrayOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	length := int64(len(args))
	a, err := vm.arrayCreateFromCtor(this, length, true)
	if err != nil {
		return value.Undefined, err
	}
	for k := int64(0); k < length; k++ {
		if err := vm.idxCreateDataThrow(a.Ref(), k, args[k]); err != nil {
			return value.Undefined, err
		}
	}
	return a, vm.setSeqLengthThrow(a.Ref(), length)
}

func hostArrayForEach(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "forEach")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i) // forEach skips holes
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		if _, err := vm.iterStepEl(cb, thisArg, objRef, i, el); err != nil {
			return value.Undefined, err
		}
	}
	return value.Undefined, nil
}

func hostArrayMap(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "map")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.arraySpeciesCreate(vm.refValue(objRef), length) // ArraySpeciesCreate up front (RangeError for len >= 2^32)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i) // a hole maps to a hole in the result
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		r, err := vm.iterStepEl(cb, thisArg, objRef, i, el)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.idxCreateDataThrow(out.Ref(), i, r); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

func hostArrayFilter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "filter")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.arraySpeciesCreate(vm.refValue(objRef), 0)
	if err != nil {
		return value.Undefined, err
	}
	kept := int64(0) // CreateDataProperty into the (possibly subclass) result at a running index
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		keep, err := vm.iterStepEl(cb, thisArg, objRef, i, el)
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(keep) {
			if err := vm.idxCreateDataThrow(out.Ref(), kept, el); err != nil {
				return value.Undefined, err
			}
			kept++
		}
	}
	return out, nil
}

func hostArraySome(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "some")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		r, err := vm.iterStepEl(cb, thisArg, objRef, i, el)
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(r) {
			return value.True, nil
		}
	}
	return value.False, nil
}

func hostArrayEvery(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "every")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		r, err := vm.iterStepEl(cb, thisArg, objRef, i, el)
		if err != nil {
			return value.Undefined, err
		}
		if !vm.toBoolean(r) {
			return value.False, nil
		}
	}
	return value.True, nil
}

func hostArrayFind(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "find")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ { // find does NOT skip holes (predicate sees undefined)
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		r, el, err := vm.iterStep(cb, thisArg, objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(r) {
			return el, nil
		}
	}
	return value.Undefined, nil
}

func hostArrayFindIndex(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "findIndex")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		r, _, err := vm.iterStep(cb, thisArg, objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(r) {
			return value.Number(float64(i)), nil
		}
	}
	return value.Number(-1), nil
}

func hostArrayReduce(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "reduce")
	if err != nil {
		return value.Undefined, err
	}
	cb := arg(args, 0)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType(vm.defaultCallSite(cb) + " is not a function")
	}
	acc, hasAcc := value.Undefined, len(args) > 1
	if hasAcc {
		acc = args[1]
	}
	i := int64(0)
	for !hasAcc && i < length { // seed the accumulator from the first present element
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if present {
			acc, hasAcc = el, true
		}
		i++
	}
	if !hasAcc {
		return value.Undefined, wrapTypeError(vm, "Reduce of empty array with no initial value")
	}
	for ; i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		r, err := vm.Call(cb, value.Undefined, []value.Value{acc, el, value.Number(float64(i)), vm.refValue(objRef)})
		if err != nil {
			return value.Undefined, err
		}
		acc = r
	}
	return acc, nil
}

func hostArrayReduceRight(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "reduceRight")
	if err != nil {
		return value.Undefined, err
	}
	cb := arg(args, 0)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType(vm.defaultCallSite(cb) + " is not a function")
	}
	acc, hasAcc := value.Undefined, len(args) > 1
	if hasAcc {
		acc = args[1]
	}
	i := length - 1
	for !hasAcc && i >= 0 { // seed from the last present element
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if present {
			acc, hasAcc = el, true
		}
		i--
	}
	if !hasAcc {
		return value.Undefined, wrapTypeError(vm, "Reduce of empty array with no initial value")
	}
	for ; i >= 0; i-- {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, present, herr := vm.iterGetPresent(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !present {
			continue
		}
		r, err := vm.Call(cb, value.Undefined, []value.Value{acc, el, value.Number(float64(i)), vm.refValue(objRef)})
		if err != nil {
			return value.Undefined, err
		}
		acc = r
	}
	return acc, nil
}

// arrayFromIndex resolves a search fromIndex (indexOf/includes): ToIntegerOrInfinity then clamp into
// [0, length], reporting whether the search is empty (fromIndex at/after the end, including +Infinity).
func arrayFromIndex(vm *VM, v value.Value, length int64) (start int64, empty bool, err error) {
	if v == value.Undefined {
		return 0, false, nil
	}
	n, err := vm.toIntegerErr(v) // ToIntegerOrInfinity: a throwing valueOf / a Symbol propagates
	if err != nil {
		return 0, false, err
	}
	if n >= length {
		return 0, true, nil
	}
	if n >= 0 {
		return n, false, nil
	}
	if from := length + n; from > 0 {
		return from, false, nil
	}
	return 0, false, nil
}

func hostArrayLastIndexOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	if length == 0 {
		return value.Number(-1), nil
	}
	target := arg(args, 0)
	// fromIndex default = length-1; ToIntegerOrInfinity then clamp (negative counts from the end).
	start := length - 1
	if len(args) > 1 {
		n, ferr := vm.toNumberErr(args[1]) // ToIntegerOrInfinity — a throwing valueOf / Symbol propagates
		if ferr != nil {
			return value.Undefined, ferr
		}
		if math.IsNaN(n) {
			n = 0
		}
		n = math.Trunc(n)
		switch {
		case n >= 0:
			if n < float64(start) {
				start = int64(n)
			}
		case n >= -float64(length):
			start = length + int64(n)
		default:
			start = -1
		}
	}
	for i := start; i >= 0; i-- {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		has, herr := vm.idxHas(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !has {
			continue
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if vm.strictEquals(el, target) {
			return value.Number(float64(i)), nil
		}
	}
	return value.Number(-1), nil
}

func hostArrayIncludes(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	if length == 0 {
		return value.False, nil
	}
	target := arg(args, 0)
	start, empty, err := arrayFromIndex(vm, arg(args, 1), length)
	if err != nil {
		return value.Undefined, err
	}
	if empty {
		return value.False, nil
	}
	for i := start; i < length; i++ { // includes does NOT skip holes (a hole reads undefined)
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if vm.sameValueZero(el, target) {
			return value.True, nil
		}
	}
	return value.False, nil
}

func hostArrayAt(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	k, err := vm.toIntegerErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if k < 0 {
		k += length
	}
	if k < 0 || k >= length {
		return value.Undefined, nil
	}
	return vm.idxGet(objRef, k)
}

func hostArrayFindLast(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "findLast")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := length - 1; i >= 0; i-- { // does NOT skip holes
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		r, err := vm.call3(cb, thisArg, el, value.Number(float64(i)), vm.refValue(objRef))
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(r) {
			return el, nil
		}
	}
	return value.Undefined, nil
}

func hostArrayFindLastIndex(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLenOf(this, "findLastIndex")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	for i := length - 1; i >= 0; i-- {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		r, err := vm.call3(cb, thisArg, el, value.Number(float64(i)), vm.refValue(objRef))
		if err != nil {
			return value.Undefined, err
		}
		if vm.toBoolean(r) {
			return value.Number(float64(i)), nil
		}
	}
	return value.Number(-1), nil
}

func hostArrayFill(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	start, err := relativeIndex(vm, arg(args, 1), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := relativeIndex(vm, arg(args, 2), length, length)
	if err != nil {
		return value.Undefined, err
	}
	for k := start; k < end; k++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.idxSetThrow(objRef, k, v); err != nil { // step 8.c is Set(O, Pk, value, TRUE)
			return value.Undefined, err
		}
	}
	return vm.refValue(objRef), nil
}

func hostArrayReverse(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	for lo, hi := int64(0), length-1; lo < hi; lo, hi = lo+1, hi-1 {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.arraySwap(objRef, lo, hi); err != nil {
			return value.Undefined, err
		}
	}
	return vm.refValue(objRef), nil
}

// arraySwap is the step of Array.prototype.reverse on indexes lo and hi (spec 23.1.3.26): HasProperty
// both ends, then move the present value(s) and DELETE the slot whose partner was absent, so a hole
// stays a hole instead of being filled with undefined.
func (vm *VM) arraySwap(objRef uint32, lo, hi int64) error {
	loExists, err := vm.idxHas(objRef, lo)
	if err != nil {
		return err
	}
	var loVal value.Value
	if loExists {
		if loVal, err = vm.idxGet(objRef, lo); err != nil {
			return err
		}
	}
	hiExists, err := vm.idxHas(objRef, hi)
	if err != nil {
		return err
	}
	var hiVal value.Value
	if hiExists {
		if hiVal, err = vm.idxGet(objRef, hi); err != nil {
			return err
		}
	}
	switch {
	case loExists && hiExists:
		if err := vm.idxSetThrow(objRef, lo, hiVal); err != nil {
			return err
		}
		return vm.idxSetThrow(objRef, hi, loVal)
	case hiExists: // lo is a hole
		if err := vm.idxSetThrow(objRef, lo, hiVal); err != nil {
			return err
		}
		return vm.idxDeleteThrow(objRef, hi)
	case loExists: // hi is a hole
		if err := vm.idxDeleteThrow(objRef, lo); err != nil {
			return err
		}
		return vm.idxSetThrow(objRef, hi, loVal)
	}
	return nil
}

// arrayMove is the step of shift and unshift that moves element from to index to: Set(O, to,
// Get(O, from)) when O has from, else a delete of to, so a hole shifts as a hole.
func (vm *VM) arrayMove(objRef uint32, from, to int64) error {
	has, err := vm.idxHas(objRef, from)
	if err != nil {
		return err
	}
	if !has {
		return vm.idxDeleteThrow(objRef, to)
	}
	el, err := vm.idxGet(objRef, from)
	if err != nil {
		return err
	}
	return vm.idxSetThrow(objRef, to, el)
}

func hostArrayToReversed(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newArrayLen(length)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, err := vm.idxGet(objRef, length-1-i)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.idxCreateDataThrow(out.Ref(), i, el); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// flattenInto is FlattenIntoArray(target, source, sourceLen, start, depth[, mapper, thisArg]): appends
// source's (optionally mapped) elements into target via CreateDataPropertyOrThrow, recursively flattening
// a nested array (IsArray, so a proxy-to-array flattens too) up to `depth` levels. The mapper applies only
// at this level. Returns the next target index.
func (vm *VM) flattenInto(out, src value.Value, srcLen, start, depth int64, mapper, thisArg value.Value) (int64, error) {
	// FlattenIntoArray recurses in GO, and a nested plain array needs no vm.Call, so nothing on this
	// path charges the mem call-stack budget: `var a=[1]; a[1]=a; a.flat(Infinity)` would overflow the
	// Go stack and kill the PROCESS (flat has no cycle stack in any engine; node and bun answer with a
	// RangeError). Charging an empty frame per level makes this recursion cost what a JS call costs, so
	// it hits the same limit and surfaces as the same catchable RangeError.
	f, ferr := vm.pushFrame(0)
	if ferr != nil {
		return 0, ferr
	}
	defer vm.mem.PopFrame(f)
	target := start
	srcRef := src.Ref()
	for i := int64(0); i < srcLen; i++ {
		if err := vm.poll(); err != nil {
			return 0, err
		}
		has, herr := vm.idxHas(srcRef, i) // flat/flatMap skip holes
		if herr != nil {
			return 0, herr
		}
		if !has {
			continue
		}
		el, err := vm.idxGet(srcRef, i)
		if err != nil {
			return 0, err
		}
		if mapper != value.Undefined {
			if el, err = vm.call3(mapper, thisArg, el, value.Number(float64(i)), src); err != nil {
				return 0, err
			}
		}
		flatten := false
		if depth > 0 {
			if flatten, err = vm.isArray(el); err != nil {
				return 0, err
			}
		}
		if flatten {
			elLen, err := vm.lengthOfArrayLike(el)
			if err != nil {
				return 0, err
			}
			if target, err = vm.flattenInto(out, el, elLen, target, depth-1, value.Undefined, value.Undefined); err != nil {
				return 0, err
			}
			continue
		}
		if target >= maxSafeInteger {
			return 0, vm.throwType("Array length exceeds the maximum safe integer")
		}
		if err := vm.idxCreateDataThrow(out.Ref(), target, el); err != nil {
			return 0, err
		}
		target++
	}
	return target, nil
}

func hostArrayFlat(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	length, err := vm.lengthOfArrayLike(o)
	if err != nil {
		return value.Undefined, err
	}
	depth := int64(1)
	if a := arg(args, 0); a != value.Undefined {
		if depth, err = vm.toIntegerErr(a); err != nil {
			return value.Undefined, err
		}
	}
	return vm.arrayFlatGeneric(o, length, depth)
}

// arrayFlatGeneric is flat of o, of the length it has, to depth through the spec's steps:
// ArraySpeciesCreate and FlattenIntoArray.
func (vm *VM) arrayFlatGeneric(o value.Value, length, depth int64) (value.Value, error) {
	out, err := vm.arraySpeciesCreate(o, 0)
	if err != nil {
		return value.Undefined, err
	}
	_, err = vm.flattenInto(out, o, length, 0, depth, value.Undefined, value.Undefined)
	return out, err
}

func hostArrayFlatMap(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	length, err := vm.lengthOfArrayLike(o)
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.arraySpeciesCreate(o, 0)
	if err != nil {
		return value.Undefined, err
	}
	if _, err := vm.flattenInto(out, o, length, 0, 1, cb, thisArg); err != nil {
		return value.Undefined, err
	}
	return out, nil
}

// hostArrayToString is Array.prototype.toString: it calls the receiver's `join` (falling back to comma
// separation when join is not callable — Object.prototype.toString's tag is the spec fallback, but join
// covers the array case here).
func hostArrayToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	o, err := vm.toObject(this) // ToObject(this) — a primitive boxes (so its join lookup / tag is the wrapper's)
	if err != nil {
		return value.Undefined, err
	}
	join, err := vm.getMember(o.Ref(), "join")
	if err != nil {
		return value.Undefined, err
	}
	if join.IsFunction() {
		return vm.Call(join, o, nil)
	}
	return hostObjToString(vm, o, nil) // non-callable join → the %Object.prototype.toString% intrinsic
}

func hostArrayShift(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	zzBuiltinEntered("Array.prototype.shift") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	if length == 0 {
		return value.Undefined, vm.setSeqLengthThrow(objRef, 0)
	}
	// A dense array runs no code here (denseFrom): its store moves down by one directly.
	if elems, n, ok := vm.denseFrom(objRef, 0); ok {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		first := vm.elemAt(elems, 0)
		for k := uint32(1); k < n; k++ {
			vm.setElemAt(elems, k-1, vm.rawSlot(elems, k))
		}
		vm.truncateDense(elems, n, n-1)
		return first, nil
	}
	first, err := vm.idxGet(objRef, 0)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(1); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.arrayMove(objRef, i, i-1); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.idxDeleteThrow(objRef, length-1); err != nil {
		return value.Undefined, err
	}
	return first, vm.setSeqLengthThrow(objRef, length-1)
}

func hostArrayUnshift(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	argc := int64(len(args))
	if length+argc > maxSafeInteger {
		return value.Undefined, vm.throwType("Array length exceeds the maximum safe integer")
	}
	if argc > 0 {
		for i := length; i > 0; i-- { // shift existing elements up by argc, from the top down
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			if err := vm.arrayMove(objRef, i-1, i-1+argc); err != nil {
				return value.Undefined, err
			}
		}
		for i := int64(0); i < argc; i++ {
			if err := vm.idxSetThrow(objRef, i, args[i]); err != nil {
				return value.Undefined, err
			}
		}
	}
	newLen := length + argc
	return value.Number(float64(newLen)), vm.setSeqLengthThrow(objRef, newLen)
}

func hostArrayCopyWithin(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	target, err := relativeIndex(vm, arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	start, err := relativeIndex(vm, arg(args, 1), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	end, err := relativeIndex(vm, arg(args, 2), length, length)
	if err != nil {
		return value.Undefined, err
	}
	count := min(end-start, length-target)
	// Copy backward when the ranges overlap forward (from < to < from+count), so an in-place overlapping
	// copy reads each source before it is overwritten — the spec's direction trick (no snapshot needed,
	// which also keeps HasProperty/Get/Set/Delete observable in spec order on a proxy/array-like).
	dir := int64(1)
	if start < target && target < start+count {
		dir = -1
		start += count - 1
		target += count - 1
	}
	for ; count > 0; count-- {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		present, herr := vm.idxHas(objRef, start)
		if herr != nil {
			return value.Undefined, herr
		}
		if present {
			el, gerr := vm.idxGet(objRef, start)
			if gerr != nil {
				return value.Undefined, gerr
			}
			if serr := vm.idxSetThrow(objRef, target, el); serr != nil { // Set(O, to, v, true)
				return value.Undefined, serr
			}
		} else if derr := vm.idxDeleteThrow(objRef, target); derr != nil { // a hole at `from` → DeletePropertyOrThrow(O, to)
			return value.Undefined, derr
		}
		start += dir
		target += dir
	}
	return vm.refValue(objRef), nil
}

func hostArrayWith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, n, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	index := arg(args, 0)
	idx, err := vm.toIntegerErr(index)
	if err != nil {
		return value.Undefined, err
	}
	if idx < 0 {
		idx += n
	}
	if idx < 0 || idx >= n {
		return value.Undefined, vm.throwRange("Invalid index : " + vm.NoSideEffectsToString(index))
	}
	out, err := vm.newArrayLen(n)
	if err != nil {
		return value.Undefined, err
	}
	val := arg(args, 1)
	for i := int64(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v := val
		if i != idx {
			if v, err = vm.idxGet(objRef, i); err != nil {
				return value.Undefined, err
			}
		}
		if err := vm.idxCreateDataThrow(out.Ref(), i, v); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// sortAbort carries a poll's error out of a pure-Go sort comparator (sortPolled).
type sortAbort struct{ err error }

// sortPolled runs sort, whose comparator calls sortPoll, and returns the error a poll aborted it with:
// slices' sorts cannot be stopped from the comparator, and returning "equal" from then on would still
// pay the n log n compares.
func (vm *VM) sortPolled(sort func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			a, ok := r.(sortAbort)
			if !ok {
				panic(r)
			}
			err = a.err
		}
	}()
	sort()
	return nil
}

func (vm *VM) sortPoll() {
	if err := vm.poll(); err != nil {
		panic(sortAbort{err})
	}
}

// sortValues sorts vals in place per Array.prototype.sort as V8 does (array-sort.tq): the undefined
// elements leave, the rest are ordered by the comparator (cmp(a,b) < 0) or, with no comparator, by
// their string forms, with V8's TimSort (sortTimSort), and the undefineds follow them. A throwing
// comparator or conversion aborts and surfaces the error. Array.prototype.sort (inPlace) sorts fewer
// than 8 elements by binary insertion alone, as V8's does; toSorted does not.
func (vm *VM) sortValues(vals []value.Value, cmp value.Value, inPlace bool) error {
	n, observable := 0, false
	for _, v := range vals {
		if v != value.Undefined {
			vals[n] = v
			n++
			observable = observable || v.IsObjectLike()
		}
	}
	for i := n; i < len(vals); i++ {
		vals[i] = value.Undefined
	}
	vals = vals[:n]
	if n < 2 {
		return nil
	}
	if cmp.IsFunction() {
		return vm.sortPolled(func() {
			sortTimSort(vals, func(a, b value.Value) bool {
				vm.sortPoll()
				r, err := vm.call2(cmp, value.Undefined, a, b)
				if err != nil {
					panic(sortAbort{err})
				}
				f, err := vm.toNumberErr(r) // SortCompare: ToNumber the comparator result (NaN → 0)
				if err != nil {
					panic(sortAbort{err})
				}
				return f < 0
			}, inPlace)
		})
	}
	if observable {
		// An object's ToString runs code, so it runs where V8's SortCompareDefault runs it: x's then
		// y's, in each comparison.
		return vm.sortPolled(func() {
			sortTimSort(vals, func(a, b value.Value) bool {
				vm.sortPoll()
				x, err := vm.toStringInline(a)
				if err != nil {
					panic(sortAbort{err})
				}
				y, err := vm.toStringInline(b)
				if err != nil {
					panic(sortAbort{err})
				}
				return wtf8.Compare(x, y) < 0
			}, inPlace)
		})
	}
	// Primitives' string forms run no code: decorate-once — ToString each element a single time (n
	// conversions instead of ~2·n·log n inside the comparator), sort the (key, value) pairs stably,
	// which orders them as any stable sort does, and write the values back.
	type kv struct {
		key string
		val value.Value
		// Whether key carries a supplementary character, decided once here rather than per comparison —
		// see the comparator below for what it selects between.
		supp bool
	}
	keyed := make([]kv, len(vals))
	for i, v := range vals {
		if err := vm.poll(); err != nil {
			return err
		}
		s, err := vm.toStringInline(v) // the default comparator compares ToString(x) lexicographically
		if err != nil {
			return err
		}
		keyed[i] = kv{key: s, val: v, supp: wtf8.HasSupplementary(s)}
	}
	if err := vm.sortPolled(func() {
		slices.SortStableFunc(keyed, func(a, b kv) int {
			vm.sortPoll()
			// SortCompare step 5 with no comparator is IsLessThan over the two ToString results, and a JS
			// string orders by UTF-16 CODE UNIT (6.1.4), not by the WTF-8 bytes that spell it. Go's `<` is
			// byte-lexicographic (code-POINT order), and the two disagree exactly where a supplementary
			// character (4-byte, lead 0xF0) meets a BMP one in U+E000..U+FFFF (lead 0xEE/0xEF): by bytes
			// 0xF0 > 0xEE, by code units the lead surrogate D800..DBFF < E000. The `<` operator itself goes
			// through wtf8.Compare (jsRelational), so sort must too.
			//
			// With NEITHER key carrying a supplementary character every character is one code unit, so `<`
			// is the code-unit compare and stays: it is a word-at-a-time primitive against Compare's
			// per-code-unit decode, and this is an O(n log n) comparator. The flag is computed once per key,
			// in the decoration loop.
			if !a.supp && !b.supp {
				if a.key < b.key {
					return -1
				}
				return 0
			}
			return min(wtf8.Compare(a.key, b.key), 0)
		})
	}); err != nil {
		return err
	}
	for i := range keyed {
		vals[i] = keyed[i].val
	}
	return nil
}

// badComparator is V8's kBadSortComparisonFunction TypeError, which every sort and toSorted throws
// for a comparator that is no function.
func (vm *VM) badComparator(cmp value.Value) error {
	return vm.throwType("The comparison function must be either a function or undefined: " + vm.NoSideEffectsToString(cmp))
}

func hostArraySort(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cmp := arg(args, 0)
	if cmp != value.Undefined && !cmp.IsFunction() {
		return value.Undefined, vm.badComparator(cmp)
	}
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	// SortIndexedProperties: snapshot only the PRESENT elements (skip holes via HasProperty), in index
	// order, before sorting — so a comparator that mutates the array can't corrupt the snapshot.
	base := len(vm.valStack) // the snapshot is taken on vm.valStack; a comparator may nest a sort
	defer func() { vm.valStack = vm.valStack[:base] }()
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		has, herr := vm.idxHas(objRef, i)
		if herr != nil {
			return value.Undefined, herr
		}
		if !has {
			continue
		}
		v, gerr := vm.idxGet(objRef, i)
		if gerr != nil {
			return value.Undefined, gerr
		}
		vm.valStack = append(vm.valStack, v)
	}
	vals := vm.valStack[base:len(vm.valStack):len(vm.valStack)]
	if err := vm.sortValues(vals, cmp, true); err != nil {
		return value.Undefined, err
	}
	itemCount := int64(len(vals))
	// Write the sorted present elements to the front, then DELETE the trailing slots [itemCount, len) —
	// holes (and any excess) become deleted properties, not undefined values.
	for i := int64(0); i < itemCount; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.idxSetThrow(objRef, i, vals[i]); err != nil {
			return value.Undefined, err
		}
	}
	for i := itemCount; i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.idxDeleteThrow(objRef, i); err != nil {
			return value.Undefined, err
		}
	}
	return vm.refValue(objRef), nil
}

// arraySortBack is the write-back of the sort kernel (coreout.CallArraySortBack) into a receiver that
// is no longer the dense array it sorted: the m sorted elements of scratch from index off on, then
// undefined up to n.
func (vm *VM) arraySortBack(this, scratch, y value.Value) (value.Value, error) {
	off, m, n := int64(y.Kind), int64(uint32(y.Payload)), int64(y.Payload>>32)
	for i := int64(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v := value.Undefined
		if i < m {
			var err error
			if v, err = vm.idxGet(scratch.Ref(), off+i); err != nil {
				return value.Undefined, err
			}
		}
		if err := vm.idxSetThrow(this.Ref(), i, v); err != nil {
			return value.Undefined, err
		}
	}
	return value.Undefined, nil
}

func hostArrayToSorted(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cmp := arg(args, 0)
	if cmp != value.Undefined && !cmp.IsFunction() {
		return value.Undefined, vm.badComparator(cmp)
	}
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newArrayLen(length) // ArrayCreate(len) up front: RangeError for len >= 2^32, before any element Get
	if err != nil {
		return value.Undefined, err
	}
	vals := make([]value.Value, length)
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if vals[i], err = vm.idxGet(objRef, i); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.sortValues(vals, cmp, false); err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.idxCreateDataThrow(out.Ref(), i, vals[i]); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

func hostArraySplice(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armArray()
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	start, err := relativeIndex(vm, arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	var delCount int64
	switch {
	case len(args) == 0:
		delCount = 0
	case len(args) == 1:
		delCount = length - start
	default:
		dc, derr := vm.toIntegerErr(args[1])
		if derr != nil {
			return value.Undefined, derr
		}
		delCount = max(0, min(dc, length-start))
	}
	var items []value.Value
	if len(args) > 2 {
		items = args[2:]
	}
	if removed, ok, err := vm.spliceDense(objRef, start, delCount, items); ok || err != nil {
		return removed, err
	}
	removed, err := vm.arraySpeciesCreate(vm.refValue(objRef), delCount)
	if err != nil {
		return value.Undefined, err
	}
	for i := int64(0); i < delCount; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		has, herr := vm.idxHas(objRef, start+i)
		if herr != nil {
			return value.Undefined, herr
		}
		if has {
			el, err := vm.idxGet(objRef, start+i)
			if err != nil {
				return value.Undefined, err
			}
			if err := vm.idxCreateDataThrow(removed.Ref(), i, el); err != nil {
				return value.Undefined, err
			}
		}
	}
	// Step 12: Set(A, "length", actualDeleteCount, true). A no-op for an ordinary array (length already
	// tracks), but a species-created exotic/Proxy result observes the [[Set]] (its set/defineProperty traps).
	if serr := vm.setSeqLengthThrow(removed.Ref(), delCount); serr != nil {
		return value.Undefined, serr
	}
	itemCount := int64(len(items))
	if length-delCount+itemCount > maxSafeInteger { // the resulting length must stay a safe integer
		return value.Undefined, vm.throwType("Array length exceeds the maximum safe integer")
	}
	// Shift the tail [start+delCount, length) to open (or close) a gap of itemCount at `start`,
	// preserving holes via HasProperty/Delete, then write the inserted items and fix length.
	switch {
	case itemCount < delCount:
		for k := start; k < length-delCount; k++ {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			if err := vm.spliceMove(objRef, k+delCount, k+itemCount); err != nil {
				return value.Undefined, err
			}
		}
		for k := length; k > length-delCount+itemCount; k-- {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			vm.idxDelete(objRef, k-1)
		}
	case itemCount > delCount:
		for k := length - delCount; k > start; k-- {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			if err := vm.spliceMove(objRef, k+delCount-1, k+itemCount-1); err != nil {
				return value.Undefined, err
			}
		}
	}
	for i, it := range items {
		if err := vm.idxSetThrow(objRef, start+int64(i), it); err != nil { // step 15 is Set(O, …, E, TRUE)
			return value.Undefined, err
		}
	}
	// Set(O, "length", …, true): a read-only length (e.g. a frozen / non-writable-length array) throws.
	return removed, vm.setSeqLengthThrow(objRef, length-delCount+itemCount)
}

// spliceDense is splice on a genuine array whose store holds every element from start to the end as
// a plain value (no hole, no attributes), whose length is writable and whose species is %Array%
// (plainArraySpecies), putting back no more items than it removes. The spec's steps then run no code
// and meet no failure: the removed elements go into a new array, the tail moves down, the items go
// in and the length drops as arrayShrinkTo drops it (the cell keeps its capacity). ok is false when
// it does not apply.
func (vm *VM) spliceDense(objRef uint32, start, delCount int64, items []value.Value) (removed value.Value, ok bool, err error) {
	if int64(len(items)) > delCount || !vm.plainArraySpecies(objRef) {
		return value.Undefined, false, nil
	}
	elems, length, ok := vm.denseFrom(objRef, uint32(start))
	if !ok {
		return value.Undefined, false, nil
	}
	if err := vm.poll(); err != nil {
		return value.Undefined, true, err
	}
	del, from, to := uint32(delCount), uint32(start), uint32(start)+uint32(len(items))
	if removed, err = vm.newArrayUnfilled(del); err != nil {
		return value.Undefined, true, err
	}
	if del > 0 {
		out := vm.arrayElements(removed.Ref())
		for i := range del {
			vm.setElemAt(out, i, vm.rawSlot(elems, from+i))
		}
	}
	for k := from + del; k < length; k++ {
		vm.setElemAt(elems, to+k-from-del, vm.rawSlot(elems, k))
	}
	for i, it := range items {
		vm.setElemAt(elems, from+uint32(i), it)
	}
	vm.truncateDense(elems, length, length-del+uint32(len(items)))
	return removed, true, nil
}

// denseFrom is the elements cell and length of objRef when it is a genuine array with a writable
// length whose store holds every element from start to the end as a plain value (no hole, no
// attributes): the shape on which splice and shift run no code and cannot fail.
func (vm *VM) denseFrom(objRef, start uint32) (elems, length uint32, ok bool) {
	if elems = vm.arrayElements(objRef); elems == 0 || !vm.arrayLengthWritable(elems) {
		return 0, 0, false
	}
	length = vm.readU32(elems, value.ElemLengthOff)
	if length > vm.readU32(elems, value.ElemCapOff) {
		return 0, 0, false
	}
	for i := start; i < length; i++ {
		if s := vm.rawSlot(elems, i); s.IsMissing() || s.IsElemDesc() {
			return 0, 0, false
		}
	}
	return elems, length, true
}

// truncateDense drops a dense cell's length from length to newLen as arrayShrinkTo does for plain
// elements: the cell keeps its capacity and the slots past newLen read as true holes again.
func (vm *VM) truncateDense(elems, length, newLen uint32) {
	vm.writeU32(elems, value.ElemLengthOff, newLen)
	if !vm.stride8(elems) {
		for idx := newLen; idx < length; idx++ {
			vm.setElemAt(elems, idx, value.Hole)
		}
	}
}

// spliceMove relocates element `from` to `to` during a splice shift, preserving a hole (a missing
// `from` deletes `to` rather than writing undefined).
func (vm *VM) spliceMove(objRef uint32, from, to int64) error {
	has, herr := vm.idxHas(objRef, from)
	if herr != nil {
		return herr
	}
	if has {
		el, err := vm.idxGet(objRef, from)
		if err != nil {
			return err
		}
		return vm.idxSetThrow(objRef, to, el) // the shift loops are Set(O, to, fromValue, TRUE)
	}
	vm.idxDelete(objRef, to)
	return nil
}

func hostArrayToSpliced(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	start, err := relativeIndex(vm, arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	var delCount int64
	switch {
	case len(args) == 0:
		delCount = 0
	case len(args) == 1:
		delCount = length - start
	default:
		dc, derr := vm.toIntegerErr(args[1])
		if derr != nil {
			return value.Undefined, derr
		}
		delCount = max(0, min(dc, length-start))
	}
	var items []value.Value
	if len(args) > 2 {
		items = args[2:]
	}
	newLen := length - delCount + int64(len(items))
	if newLen > maxSafeInteger { // step 12: newLen > 2**53-1 is a TypeError (before ArrayCreate's RangeError)
		return value.Undefined, vm.throwType("Array length exceeds the maximum safe integer")
	}
	out, err := vm.newArrayLen(newLen)
	if err != nil {
		return value.Undefined, err
	}
	j := int64(0)
	copyRange := func(from, to int64) error {
		for i := from; i < to; i, j = i+1, j+1 {
			if perr := vm.poll(); perr != nil {
				return perr
			}
			el, gerr := vm.idxGet(objRef, i)
			if gerr != nil {
				return gerr
			}
			if serr := vm.idxCreateDataThrow(out.Ref(), j, el); serr != nil {
				return serr
			}
		}
		return nil
	}
	if err := copyRange(0, start); err != nil {
		return value.Undefined, err
	}
	for _, it := range items {
		if err := vm.idxCreateDataThrow(out.Ref(), j, it); err != nil {
			return value.Undefined, err
		}
		j++
	}
	if err := copyRange(start+delCount, length); err != nil {
		return value.Undefined, err
	}
	return out, nil
}

// hostArrayToLocaleString is Array.prototype.toLocaleString: comma-join the elements, each rendered by
// its own toLocaleString() (nullish elements contribute the empty string).
func hostArrayToLocaleString(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(this)
	if err != nil {
		return value.Undefined, err
	}
	nameRef, err := vm.internPropKey("toLocaleString")
	if err != nil {
		return value.Undefined, err
	}
	// Same cycle guard, same stack, as join — see joinEnter. The two share it because the recursion can
	// cross between them (an element whose toLocaleString calls the array's join, and the reverse), and
	// both oracles terminate on both directions.
	if !vm.joinEnter(objRef) {
		return vm.AllocString("")
	}
	defer vm.joinLeave()
	var sb strings.Builder
	for i := int64(0); i < length; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if i > 0 {
			sb.WriteString(",")
		}
		el, err := vm.idxGet(objRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if el == value.Undefined || el == value.Null {
			continue // a nullish element contributes the empty string
		}
		// R = ToString(? Invoke(element, "toLocaleString", « locales, options »)) — GetV boxes a primitive
		// element, so e.g. a boolean element calls Boolean.prototype.toLocaleString → its (overridable) toString.
		method, err := vm.getMemberValue(el, nameRef)
		if err != nil {
			return value.Undefined, err
		}
		// « locales, options » is exactly TWO arguments — neither fewer when the caller passed none
		// (a spy element must see [undefined, undefined]) nor more when the caller passed extras.
		r, err := vm.call2(method, el, arg(args, 0), arg(args, 1))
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
