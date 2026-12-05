package runtime

// %TypedArray%.prototype method tail that creates derived typed arrays (map/filter/sort/toSorted/
// copyWithin/toReversed/with) plus the %TypedArray%.from/of statics. The derived-array shape is decided
// by TypedArraySpeciesCreate (constructor[@@species], defaulting to the receiver's own kind); the
// same-type forms (toSorted/toReversed/with) use the kind's intrinsic constructor directly.

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"unsafe"

	"github.com/samyfodil/warp/internal/value"
)

// typedArraySpeciesCreate (TypedArraySpeciesCreate): a new typed array of `length` elements, built via
// the exemplar's SpeciesConstructor — its constructor[@@species], defaulting to the exemplar's own kind.
func (vm *VM) typedArraySpeciesCreate(exemplar value.Value, length int64, write bool) (value.Value, error) {
	kind := vm.readU32(vm.typedArrayParts(exemplar.Ref()), value.TAKindOff)
	c, isDefault, err := vm.typedArraySpeciesCtor(exemplar)
	if err != nil {
		return value.Undefined, err
	}
	if isDefault { // fast path: the kind's own constructor → build directly
		return vm.newTypedArray(kind, uint32(length))
	}
	result, err := vm.construct(c, []value.Value{value.Number(float64(length))}, c)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.validateSpeciesResult(result, length, write); err != nil {
		return value.Undefined, err
	}
	return result, nil
}

// typedArraySpeciesCtor resolves SpeciesConstructor(exemplar, defaultCtor): exemplar.constructor, then
// its @@species, defaulting to the exemplar kind's own constructor. isDefault is true when the result
// is that default (so callers can take a direct build path); otherwise c is a user constructor.
func (vm *VM) typedArraySpeciesCtor(exemplar value.Value) (c value.Value, isDefault bool, err error) {
	kind := vm.readU32(vm.typedArrayParts(exemplar.Ref()), value.TAKindOff)
	defaultCtor := value.NewFunction(vm.taCtors[kind])
	c, err = vm.readMember(exemplar, exemplar.Ref(), vm.ctorKeyRef())
	if err != nil {
		return value.Undefined, false, err
	}
	switch {
	case c == value.Undefined:
		c = defaultCtor
	case !c.IsObjectLike():
		return value.Undefined, false, vm.throwType("constructor property is not an object")
	default:
		s, serr := vm.readMember(c, c.Ref(), vm.symSpecies)
		if serr != nil {
			return value.Undefined, false, serr
		}
		if s == value.Null || s == value.Undefined {
			c = defaultCtor
		} else {
			c = s
		}
	}
	if c == defaultCtor {
		return defaultCtor, true, nil
	}
	if !c.IsFunction() {
		return value.Undefined, false, vm.throwType("Symbol.species is not a constructor")
	}
	return c, false, nil
}

// validateSpeciesResult checks a species constructor's result is a non-detached TypedArray of at least
// minLength (the shared post-construction validation of TypedArraySpeciesCreate / the subarray path).
// write is TypedArrayCreateFromConstructor's accessMode: the result of a call that will then STORE into
// the new array (map/filter/slice, %TypedArray%.from/of) is validated in ~write~ mode, so a destination
// backed by an immutable buffer is a TypeError at construction — not a silent no-op at the first store.
// subarray creates a VIEW it never writes, so it validates in the default ~read~ mode.
func (vm *VM) validateSpeciesResult(result value.Value, minLength int64, write bool) error {
	res := vm.typedArrayParts(result.Ref())
	if res == 0 {
		return vm.throwType("species constructor did not return a TypedArray")
	}
	if vm.taDetached(res) {
		return vm.throwType("species constructor returned a detached TypedArray")
	}
	if write && vm.taImmutable(res) {
		return vm.throwType("species constructor returned a TypedArray backed by an immutable ArrayBuffer")
	}
	if int64(vm.taLength(res)) < minLength {
		return vm.throwType("species constructor returned a TypedArray that is too small")
	}
	return nil
}

func hostTAmap(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armKinds()
	ta, err := vm.validateTypedArray(this, "TypedArray.prototype.map")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg := arg(args, 0), arg(args, 1)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType(vm.NoSideEffectsToString(cb) + " is not a function")
	}
	n := vm.taLength(ta)
	out, err := vm.typedArraySpeciesCreate(this, int64(n), true)
	if err != nil {
		return value.Undefined, err
	}
	dst := vm.typedArrayParts(out.Ref())
	for i := uint32(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, gerr := vm.taGetLive(ta, i) // [[Get]]: a callback that shrank the buffer makes later indices undefined
		if gerr != nil {
			return value.Undefined, gerr
		}
		mapped, cerr := vm.call3(cb, thisArg, el, value.Number(float64(i)), this)
		if cerr != nil {
			return value.Undefined, cerr
		}
		if serr := vm.typedArraySet(dst, i, mapped); serr != nil {
			return value.Undefined, serr
		}
	}
	return out, nil
}

func hostTAfilter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	vm.armKinds()
	ta, err := vm.validateTypedArray(this, "TypedArray.prototype.filter")
	if err != nil {
		return value.Undefined, err
	}
	cb, thisArg, err := vm.requireCallback(args)
	if err != nil {
		return value.Undefined, err
	}
	return vm.taFilterFrom(this, ta, cb, thisArg, 0, vm.taLength(ta), 0, 0)
}

// taFilterFrom is filter on this, the typed array of cell ta, from index from of the n it had at the
// start, having kept the first held elements of the typed array of cell prior: the callbacks on the
// rest, then the new array.
func (vm *VM) taFilterFrom(this value.Value, ta uint32, cb, thisArg value.Value, from, n, prior, held uint32) (value.Value, error) {
	var kept []value.Value
	for i := from; i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, gerr := vm.taGetLive(ta, i) // [[Get]]: a callback that shrank the buffer makes later indices undefined
		if gerr != nil {
			return value.Undefined, gerr
		}
		keep, cerr := vm.call3(cb, thisArg, el, value.Number(float64(i)), this)
		if cerr != nil {
			return value.Undefined, cerr
		}
		if vm.toBoolean(keep) {
			kept = append(kept, el)
		}
	}
	total := int(held) + len(kept)
	out, err := vm.typedArraySpeciesCreate(this, int64(total), true)
	if err != nil {
		return value.Undefined, err
	}
	dst := vm.typedArrayParts(out.Ref())
	for lo := 0; lo < total; {
		hi, err := vm.pollBlockAt(lo, total)
		if err != nil {
			return value.Undefined, err
		}
		for i := lo; i < hi; i++ {
			var v value.Value
			if i < int(held) {
				if v, err = vm.typedArrayGet(prior, uint32(i)); err != nil {
					return value.Undefined, err
				}
			} else {
				v = kept[i-int(held)]
			}
			if serr := vm.typedArraySet(dst, uint32(i), v); serr != nil {
				return value.Undefined, serr
			}
		}
		lo = hi
	}
	return out, nil
}

// taDefaultCompare is the default TypedArray sort order: ascending numeric, NaN last, -0 before +0; for
// BigInt elements it compares by mathematical value.
func (vm *VM) taDefaultCompare(a, b value.Value) int {
	if a.IsBigInt() {
		return vm.bigIntOf(a).Cmp(vm.bigIntOf(b))
	}
	x, y := a.Number(), b.Number()
	xNaN, yNaN := math.IsNaN(x), math.IsNaN(y)
	switch {
	case xNaN && yNaN:
		return 0
	case xNaN:
		return 1
	case yNaN:
		return -1
	case x < y:
		return -1
	case x > y:
		return 1
	case x == 0 && y == 0: // -0 sorts before +0
		switch {
		case math.Signbit(x) && !math.Signbit(y):
			return -1
		case !math.Signbit(x) && math.Signbit(y):
			return 1
		}
	}
	return 0
}

// taSortInPlace sorts ta's elements where they are stored, in the default order (numeric, -0 before
// +0), reading the interrupt word as it compares. It answers false with ta untouched for a Float16Array
// or a float array holding a NaN, which sortedTAValues orders (its NaNs go last, in their order).
func (vm *VM) taSortInPlace(ta uint32) (bool, error) {
	n := vm.taLength(ta)
	if n < 2 {
		return true, nil
	}
	kind := vm.readU32(ta, value.TAKindOff)
	p := unsafe.Pointer(unsafe.SliceData(vm.taRangeBytes(ta, 0, n)))
	if uintptr(p)%uintptr(taCodecs[kind].width) != 0 {
		return false, nil
	}
	switch kind {
	case value.TAInt8:
		return true, sortTA(vm, unsafe.Slice((*int8)(p), n), cmp.Compare[int8])
	case value.TAUint8, value.TAUint8Clamped:
		return true, sortTA(vm, unsafe.Slice((*uint8)(p), n), cmp.Compare[uint8])
	case value.TAInt16:
		return true, sortTA(vm, unsafe.Slice((*int16)(p), n), cmp.Compare[int16])
	case value.TAUint16:
		return true, sortTA(vm, unsafe.Slice((*uint16)(p), n), cmp.Compare[uint16])
	case value.TAInt32:
		return true, sortTA(vm, unsafe.Slice((*int32)(p), n), cmp.Compare[int32])
	case value.TAUint32:
		return true, sortTA(vm, unsafe.Slice((*uint32)(p), n), cmp.Compare[uint32])
	case value.TABigInt64:
		return true, sortTA(vm, unsafe.Slice((*int64)(p), n), cmp.Compare[int64])
	case value.TABigUint64:
		return true, sortTA(vm, unsafe.Slice((*uint64)(p), n), cmp.Compare[uint64])
	case value.TAFloat32:
		return sortFloatTA(vm, unsafe.Slice((*float32)(p), n))
	case value.TAFloat64:
		return sortFloatTA(vm, unsafe.Slice((*float64)(p), n))
	}
	return false, nil
}

// sortTA sorts s by compare, reading the interrupt word every builtinPollEvery compares.
func sortTA[T any](vm *VM, s []T, compare func(a, b T) int) error {
	return vm.sortPolled(func() {
		slices.SortFunc(s, func(a, b T) int {
			vm.sortPoll()
			return compare(a, b)
		})
	})
}

// sortFloatTA is taSortInPlace for float elements: false, s untouched, when one is a NaN.
func sortFloatTA[T float32 | float64](vm *VM, s []T) (bool, error) {
	for lo := 0; lo < len(s); {
		hi, err := vm.pollBlockAt(lo, len(s))
		if err != nil {
			return true, err
		}
		for _, x := range s[lo:hi] {
			if x != x {
				return false, nil
			}
		}
		lo = hi
	}
	return true, sortTA(vm, s, func(a, b T) int {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		case a == 0 && math.Signbit(float64(a)) != math.Signbit(float64(b)):
			if math.Signbit(float64(a)) {
				return -1
			}
			return 1
		}
		return 0
	})
}

// sortedTAValues returns ta's elements sorted by the user comparator cmp (when not undefined) or the
// default numeric order. A throwing comparator aborts and surfaces the error.
func (vm *VM) sortedTAValues(ta uint32, cmp value.Value) ([]value.Value, error) {
	n := vm.taLength(ta)
	vals := make([]value.Value, n)
	for lo := 0; lo < len(vals); {
		hi, err := vm.pollBlockAt(lo, len(vals))
		if err != nil {
			return nil, err
		}
		for i := lo; i < hi; i++ {
			v, err := vm.typedArrayGet(ta, uint32(i))
			if err != nil {
				return nil, err
			}
			vals[i] = v
		}
		lo = hi
	}
	if cmp == value.Undefined {
		err := vm.sortPolled(func() {
			slices.SortStableFunc(vals, func(a, b value.Value) int {
				vm.sortPoll()
				return vm.taDefaultCompare(a, b)
			})
		})
		return vals, err
	}
	var sortErr error
	slices.SortStableFunc(vals, func(a, b value.Value) int {
		if sortErr != nil {
			return 0
		}
		r, err := vm.call2(cmp, value.Undefined, a, b)
		if err != nil {
			sortErr = err
			return 0
		}
		// CompareTypedArrayElements step 2.a is `? ToNumber(...)` — the OBSERVABLE coercion, which runs
		// the result's @@toPrimitive/valueOf and can throw. vm.toNumber is the internal non-throwing
		// approximation and never calls back into user code.
		f, err := vm.toNumberErr(r)
		if err != nil {
			sortErr = err
			return 0
		}
		switch {
		case math.IsNaN(f) || f == 0:
			return 0
		case f < 0:
			return -1
		default:
			return 1
		}
	})
	return vals, sortErr
}

func hostTAsort(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArrayWrite(this, "TypedArray.prototype.sort")
	if err != nil {
		return value.Undefined, err
	}
	cmp := arg(args, 0)
	if cmp != value.Undefined && !cmp.IsFunction() {
		return value.Undefined, vm.throwType("TypedArray.prototype.sort comparator is not a function")
	}
	if cmp == value.Undefined {
		done, err := vm.taSortInPlace(ta)
		if err != nil {
			return value.Undefined, err
		}
		if done {
			return this, nil
		}
	}
	vals, err := vm.sortedTAValues(ta, cmp)
	if err != nil {
		return value.Undefined, err
	}
	for lo := 0; lo < len(vals); {
		hi, err := vm.pollBlockAt(lo, len(vals))
		if err != nil {
			return value.Undefined, err
		}
		for i, v := range vals[lo:hi] {
			if serr := vm.typedArraySet(ta, uint32(lo+i), v); serr != nil {
				return value.Undefined, serr
			}
		}
		lo = hi
	}
	return this, nil
}

func hostTAtoSorted(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArray(this, "TypedArray.prototype.toSorted")
	if err != nil {
		return value.Undefined, err
	}
	cmp := arg(args, 0)
	if cmp != value.Undefined && !cmp.IsFunction() {
		return value.Undefined, vm.throwType("TypedArray.prototype.toSorted comparator is not a function")
	}
	kind := vm.readU32(ta, value.TAKindOff)
	n := vm.taLength(ta)
	out, err := vm.newTypedArray(kind, n)
	if err != nil {
		return value.Undefined, err
	}
	if cmp == value.Undefined {
		dst := vm.typedArrayParts(out.Ref())
		if err := vm.copyPolled(vm.taRangeBytes(dst, 0, n), vm.taRangeBytes(ta, 0, n)); err != nil {
			return value.Undefined, err
		}
		_, err := typedArrayPrototypeSortFn(vm, out, nil)
		return out, err
	}
	vals, err := vm.sortedTAValues(ta, cmp)
	if err != nil {
		return value.Undefined, err
	}
	dst := vm.typedArrayParts(out.Ref())
	for lo := 0; lo < len(vals); {
		hi, err := vm.pollBlockAt(lo, len(vals))
		if err != nil {
			return value.Undefined, err
		}
		for i, v := range vals[lo:hi] {
			if serr := vm.typedArraySet(dst, uint32(lo+i), v); serr != nil {
				return value.Undefined, serr
			}
		}
		lo = hi
	}
	return out, nil
}

func hostTAcopyWithin(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArrayWrite(this, "TypedArray.prototype.copyWithin")
	if err != nil {
		return value.Undefined, err
	}
	length := int64(vm.taLength(ta))
	to, err := vm.relativeIndex(arg(args, 0), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	from, err := vm.relativeIndex(arg(args, 1), length, 0)
	if err != nil {
		return value.Undefined, err
	}
	final, err := vm.relativeIndex(arg(args, 2), length, length)
	if err != nil {
		return value.Undefined, err
	}
	count := min(final-from, length-to)
	if count <= 0 {
		return this, nil
	}
	// The index coercions can run user code that detaches / shrinks the buffer — re-validate and
	// re-clamp the operation to the current length before touching bytes. With count > 0, an
	// out-of-bounds (or detached) view is a TypeError (spec step: IsTypedArrayOutOfBounds → throw).
	if vm.taOutOfBounds(ta) {
		return value.Undefined, vm.throwType("TypedArray is out of bounds")
	}
	if newLen := int64(vm.taLength(ta)); newLen < length {
		if to >= newLen || from >= newLen {
			return this, nil
		}
		if final > newLen {
			final = newLen
		}
		if count = min(final-from, newLen-to); count <= 0 {
			return this, nil
		}
	}
	ab, detached := vm.taBufferCell(ta)
	if detached {
		return this, nil
	}
	width := int(taCodecs[vm.readU32(ta, value.TAKindOff)].width)
	b := vm.abData(ab)[vm.readU32(ta, value.TAOffsetOff):]
	dst := int(to) * width
	src := int(from) * width
	nbytes := int(count) * width
	copy(b[dst:dst+nbytes], b[src:src+nbytes]) // Go copy is memmove-safe for overlapping ranges
	return this, nil
}

func hostTAtoReversed(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArray(this, "TypedArray.prototype.toReversed")
	if err != nil {
		return value.Undefined, err
	}
	n := vm.taLength(ta)
	kind := vm.readU32(ta, value.TAKindOff)
	out, err := vm.newTypedArray(kind, n)
	if err != nil {
		return value.Undefined, err
	}
	// The elements move as their bytes, as Get and Set of the same element type keep them.
	w := int(taCodecs[kind].width)
	src, dst := vm.taRangeBytes(ta, 0, n), vm.taRangeBytes(vm.typedArrayParts(out.Ref()), 0, n)
	for lo := 0; lo < int(n); {
		hi, err := vm.pollBlockAt(lo, int(n))
		if err != nil {
			return value.Undefined, err
		}
		for i := lo; i < hi; i++ {
			j := int(n) - 1 - i
			copy(dst[i*w:i*w+w], src[j*w:j*w+w])
		}
		lo = hi
	}
	return out, nil
}

func hostTAwith(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	ta, err := vm.validateTypedArray(this, "TypedArray.prototype.with")
	if err != nil {
		return value.Undefined, err
	}
	n := int64(vm.taLength(ta))
	relIdx, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	idx := jsToInteger(relIdx)
	if idx < 0 {
		idx += n
	}
	kind := vm.readU32(ta, value.TAKindOff)
	// Convert the replacement value BEFORE the bounds check (per spec ordering).
	var repl value.Value
	if taCodecs[kind].bigint {
		repl, err = vm.toBigIntElement(arg(args, 1))
	} else {
		var f float64
		f, err = vm.toNumberErr(arg(args, 1))
		repl = value.Number(f)
	}
	if err != nil {
		return value.Undefined, err
	}
	// Step 7: IsValidIntegerIndex against the CURRENT array length — coercing the replacement value above
	// can run a valueOf that resizes (shrinks) the backing buffer, taking this view out of bounds or past
	// its new length (actualIndex was fixed at step 5 from the original length).
	if cur := int64(vm.taLength(ta)); idx < 0 || idx >= cur {
		return value.Undefined, vm.throwRange("Invalid typed array index")
	}
	out, err := vm.newTypedArray(kind, uint32(n))
	if err != nil {
		return value.Undefined, err
	}
	dst := vm.typedArrayParts(out.Ref())
	// The elements the view still has move as their bytes; past them (a shrunk buffer) each is Get's
	// undefined, Set as the element type converts it.
	cur := min(n, int64(vm.taLength(ta)))
	if err := vm.copyPolled(vm.taRangeBytes(dst, 0, uint32(cur)), vm.taRangeBytes(ta, 0, uint32(cur))); err != nil {
		return value.Undefined, err
	}
	for i := cur; i < n; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if err := vm.typedArraySet(dst, uint32(i), value.Undefined); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.typedArraySet(dst, uint32(idx), repl); err != nil {
		return value.Undefined, err
	}
	return out, nil
}

// hostTAfrom is %TypedArray%.from(source, mapFn?, thisArg?): `this` is the constructor used to build the
// result. Ignores the iterator-with-mapFn interleave subtlety (collects then maps).
func hostTAfrom(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !vm.isConstructor(this) {
		return value.Undefined, vm.throwType("TypedArray.from must be called on a constructor")
	}
	source := arg(args, 0)
	mapFn := arg(args, 1)
	thisArg := arg(args, 2)
	hasMap := mapFn != value.Undefined
	if hasMap && !mapFn.IsFunction() {
		return value.Undefined, vm.throwType("TypedArray.from: mapping function is not callable")
	}
	if source == value.Undefined || source == value.Null {
		return value.Undefined, vm.throwType("TypedArray.from: source is " + nullishName(source))
	}
	// Step 5: usingIterator = ? GetMethod(source, %Symbol.iterator%) — fetched ONCE and reused by
	// step 6.a's GetIteratorFromMethod (re-reading would run an accessor twice). iteratorMethod IS
	// GetMethod, and its 7.3.11 step 3 is the point: a PRESENT, non-nullish, non-callable @@iterator is a TypeError;
	// a callability test inline would fall through to the array-like branch.
	usingIterator, err := vm.iteratorMethod(source)
	if err != nil {
		return value.Undefined, err
	}
	iterable := usingIterator.IsFunction() || (vm.symIterator == 0 && source.IsString())
	// create builds the destination: Construct(C, «len») then TypedArrayCreateFromConstructor's
	// ValidateTypedArray(..., ~write~) — the destination is about to be stored into, so one backed by an
	// immutable buffer is rejected HERE rather than silently swallowing every element.
	create := func(n int64) (value.Value, uint32, error) {
		out, cerr := vm.construct(this, []value.Value{value.Number(float64(n))}, this)
		if cerr != nil {
			return value.Undefined, 0, cerr
		}
		if verr := vm.validateSpeciesResult(out, n, true); verr != nil {
			return value.Undefined, 0, verr
		}
		return out, vm.typedArrayParts(out.Ref()), nil
	}
	store := func(dst uint32, i int64, v value.Value) error {
		if hasMap {
			mv, cerr := vm.call2(mapFn, thisArg, v, value.Number(float64(i)))
			if cerr != nil {
				return cerr
			}
			v = mv
		}
		return vm.typedArraySet(dst, uint32(i), v)
	}
	if iterable {
		// Steps 6.a–6.g: the iterator is fully drained into a List FIRST (its length is not known up
		// front), and only then is the destination constructed.
		var vals []value.Value
		var verr error
		if usingIterator.IsFunction() { // GetIteratorFromMethod(source, usingIterator)
			it, cerr := vm.Call(usingIterator, source, nil)
			if cerr != nil {
				return value.Undefined, cerr
			}
			if !it.IsObjectLike() {
				return value.Undefined, vm.throwType("[Symbol.iterator]() did not return an object")
			}
			vals, verr = vm.iteratorToList(it)
		} else {
			vals, verr = vm.iterableToValues(source) // builtins-absent fallback (no interned @@iterator)
		}
		if verr != nil {
			return value.Undefined, verr
		}
		out, dst, cerr := create(int64(len(vals)))
		if cerr != nil {
			return value.Undefined, cerr
		}
		for i, v := range vals {
			if serr := store(dst, int64(i), v); serr != nil {
				return value.Undefined, serr
			}
		}
		return out, nil
	}
	// Steps 8–12 (array-like): ToObject, LengthOfArrayLike, then CONSTRUCT THE DESTINATION, and only
	// after that read the source elements one at a time. The order is observable — a destination that
	// cannot be written must be rejected before any source getter runs.
	o, oerr := vm.toObject(source)
	if oerr != nil {
		return value.Undefined, oerr
	}
	lv, lerr := vm.getMember(o.Ref(), "length")
	if lerr != nil {
		return value.Undefined, lerr
	}
	srcN, lerr := vm.toLengthErr(lv)
	if lerr != nil {
		return value.Undefined, lerr
	}
	out, dst, cerr := create(srcN)
	if cerr != nil {
		return value.Undefined, cerr
	}
	for i := int64(0); i < srcN; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		el, gerr := vm.getMember(o.Ref(), strconv.FormatInt(i, 10))
		if gerr != nil {
			return value.Undefined, gerr
		}
		if serr := store(dst, i, el); serr != nil {
			return value.Undefined, serr
		}
	}
	return out, nil
}

// hostTAof is %TypedArray%.of(...items): `this` is the constructor used to build the result.
func hostTAof(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if !vm.isConstructor(this) {
		return value.Undefined, vm.throwType("TypedArray.of must be called on a constructor")
	}
	out, err := vm.construct(this, []value.Value{value.Number(float64(len(args)))}, this)
	if err != nil {
		return value.Undefined, err
	}
	if verr := vm.validateSpeciesResult(out, int64(len(args)), true); verr != nil { // TypedArrayCreate: result length >= len
		return value.Undefined, verr
	}
	dst := vm.typedArrayParts(out.Ref())
	for i, a := range args {
		if serr := vm.typedArraySet(dst, uint32(i), a); serr != nil {
			return value.Undefined, serr
		}
	}
	return out, nil
}
