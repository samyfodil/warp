package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/value"
)

// appendOwnStringKeys appends ref's own string keys to dst as string refs, in OrdinaryOwnPropertyKeys
// order: the integer keys ascending (array elements, a typed array's indexes, a String object's units,
// index-named entries), then the other keys in insertion order. A named key is its entry's interned
// name, an index without an entry its indexString.
// With enumerable, only the enumerable ones (Object.keys); without, every one, an array's or a String
// object's "length" among them (Object.getOwnPropertyNames). A proxy is the caller's to ask.
func (vm *VM) appendOwnStringKeys(dst []uint32, ref uint32, enumerable bool) ([]uint32, error) {
	base := len(vm.idxKeys)
	defer func() { vm.idxKeys = vm.idxKeys[:base] }()
	length := uint32(0) // the interned "length" when ref has an own one among its integer keys' owners
	needLength := func() error {
		if enumerable || length != 0 {
			return nil
		}
		k, err := vm.internPropKey("length")
		length = k
		return err
	}
	if elems := vm.arrayElements(ref); elems != 0 {
		// Present dense slots only: a hole is not an own key, and an index evicted to a named entry is
		// one of the entries below.
		end := min(vm.readU32(elems, value.ElemCapOff), vm.readU32(elems, value.ElemLengthOff))
		for i := uint32(0); i < end; i++ {
			if err := vm.poll(); err != nil {
				return dst, err
			}
			if !vm.rawSlot(elems, i).IsMissing() && (!enumerable || vm.elemFlags(elems, i)&value.PropEnumerable != 0) {
				vm.idxKeys = append(vm.idxKeys, idxKeyRef{idx: i})
			}
		}
		if err := needLength(); err != nil {
			return dst, err
		}
	} else if dict := vm.arrayDict(ref); dict != 0 { // sparse (dictionary) array: present indices
		for _, idx := range vm.dictSortedKeys(dict) {
			if err := vm.poll(); err != nil {
				return dst, err
			}
			if _, flags, _ := vm.dictGet(dict, idx); !enumerable || flags&value.PropEnumerable != 0 {
				vm.idxKeys = append(vm.idxKeys, idxKeyRef{idx: idx})
			}
		}
		if err := needLength(); err != nil {
			return dst, err
		}
	}
	// Integer-Indexed exotic own keys 0..length-1 (10.4.5.6 step 1) live in the backing buffer, not the
	// entry chain; its "length" is an accessor on %TypedArray%.prototype.
	if ta := vm.typedArrayParts(ref); ta != 0 && !vm.taDetached(ta) {
		for i := uint32(0); i < vm.taLength(ta); i++ {
			if err := vm.poll(); err != nil {
				return dst, err
			}
			vm.idxKeys = append(vm.idxKeys, idxKeyRef{idx: i})
		}
	}
	if n, ok := vm.boxedStringUnitLen(ref); ok { // String exotic: indexed chars, then its "length"
		for i := range uint32(n) {
			if err := vm.poll(); err != nil {
				return dst, err
			}
			vm.idxKeys = append(vm.idxKeys, idxKeyRef{idx: i})
		}
		if err := needLength(); err != nil {
			return dst, err
		}
	}
	named := len(dst)
	if length != 0 {
		dst = append(dst, length)
	}
	sorted := true
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if vm.isSymbolKey(nameRef) || flags&value.PropPrivate != 0 || enumerable && flags&value.PropEnumerable == 0 {
			return true
		}
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
			if n := len(vm.idxKeys); n > base && vm.idxKeys[n-1].idx > idx {
				sorted = false
			}
			vm.idxKeys = append(vm.idxKeys, idxKeyRef{idx, nameRef})
		} else {
			dst = append(dst, nameRef)
		}
		return true
	})
	ints := vm.idxKeys[base:]
	if len(ints) == 0 {
		return dst, nil
	}
	if !sorted {
		slices.SortFunc(ints, func(a, b idxKeyRef) int { return int(a.idx) - int(b.idx) })
	}
	// The integer keys go first: the named ones move up past them.
	rest := len(dst) - named
	dst = slices.Grow(dst, len(ints))[:len(dst)+len(ints)]
	copy(dst[named+len(ints):], dst[named:named+rest])
	for i, ik := range ints {
		if ik.ref == 0 {
			if err := vm.poll(); err != nil {
				return dst[:named], err
			}
			k, err := vm.indexString(ik.idx)
			if err != nil {
				return dst[:named], err
			}
			ik.ref = k
		}
		dst[named+i] = ik.ref
	}
	return dst, nil
}

// indexStringValue is indexString as a string value.
func (vm *VM) indexStringValue(i uint32) (value.Value, error) {
	k, err := vm.indexString(i)
	return value.NewString(k), err
}

// keyRefArray is a new array of the strings refs.
func (vm *VM) keyRefArray(refs []uint32) (value.Value, error) {
	arr, err := vm.newArray(uint32(len(refs)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, k := range refs {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		vm.setElemAt(elems, uint32(i), value.NewString(k))
	}
	return arr, nil
}
