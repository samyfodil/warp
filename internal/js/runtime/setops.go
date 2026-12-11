package runtime

// The ES2024 Set composition methods: union, intersection, difference, symmetricDifference,
// isSubsetOf, isSupersetOf, isDisjointFrom. Each takes a set-like argument (a numeric `size`, a callable
// `has` and `keys`), read once into a Set Record (GetSetRecord) in the spec's observable order. Whether
// `has` or the `keys` iterator is exercised depends on the relative sizes, as the spec prescribes.

import (
	"math"

	"github.com/samyfodil/warp/internal/value"
)

// setRecord is the spec's Set Record: the set-like object plus its read-once size and has/keys methods.
type setRecord struct {
	obj  value.Value
	size float64 // ToIntegerOrInfinity(other.size); never NaN, never negative
	has  value.Value
	keys value.Value
}

// getSetRecord implements GetSetRecord(obj): validate obj is an object, read size→ToNumber→reject
// NaN→ToIntegerOrInfinity→reject negative, then read the callable has and keys — in that order.
func (vm *VM) getSetRecord(other value.Value) (setRecord, error) {
	var rec setRecord
	if !other.IsObjectLike() {
		return rec, vm.throwType("Set method argument is not an object")
	}
	rawSize, err := vm.getMember(other.Ref(), "size")
	if err != nil {
		return rec, err
	}
	numSize, err := vm.toNumberErr(rawSize)
	if err != nil {
		return rec, err
	}
	if numSize != numSize { // NaN
		return rec, vm.throwType("Set method argument has a NaN size")
	}
	intSize := math.Trunc(numSize) // ToIntegerOrInfinity (NaN already rejected; ±Inf pass through)
	if intSize < 0 {
		return rec, vm.throwRange("Set method argument has a negative size")
	}
	has, err := vm.getMember(other.Ref(), "has")
	if err != nil {
		return rec, err
	}
	if !has.IsFunction() {
		return rec, vm.throwType("Set method argument has a non-callable has")
	}
	keys, err := vm.getMember(other.Ref(), "keys")
	if err != nil {
		return rec, err
	}
	if !keys.IsFunction() {
		return rec, vm.throwType("Set method argument has a non-callable keys")
	}
	return setRecord{obj: other, size: intSize, has: has, keys: keys}, nil
}

// keysIterator is GetKeysIterator's Iterator Record. It is its own value because the seam matters:
// union and symmetricDifference run GetKeysIterator before copying the receiver's [[SetData]], so
// `keys()` mutating the receiver is visible in the copy; the size-branching methods reach it only
// inside the chosen branch.
type keysIterator struct{ iter, next value.Value }

// getKeysIterator implements GetKeysIterator(setRec): Call(setRec.[[Keys]], setRec.[[SetObject]]),
// require an Object, read `next` once, require it callable. Arbitrary user code runs here.
func (vm *VM) getKeysIterator(rec setRecord) (keysIterator, error) {
	iter, err := vm.Call(rec.keys, rec.obj, nil)
	if err != nil {
		return keysIterator{}, err
	}
	if !iter.IsObjectLike() {
		return keysIterator{}, vm.throwType("Result of the keys method is not an object")
	}
	next, err := vm.getMemberRef(iter.Ref(), vm.nextKeyRef())
	if err != nil {
		return keysIterator{}, err
	}
	if !next.IsFunction() {
		// V8 reports the property name as the value that is not callable.
		return keysIterator{}, vm.throwType(`string "next" is not a function`)
	}
	return keysIterator{iter: iter, next: next}, nil
}

// iterateSetKeys is GetKeysIterator followed by iterateKeys — the shape the methods that only reach
// the keys iterator inside a size branch use (intersection, difference, isSupersetOf, isDisjointFrom).
func (vm *VM) iterateSetKeys(rec setRecord, fn func(v value.Value) (stop bool, err error)) error {
	it, err := vm.getKeysIterator(rec)
	if err != nil {
		return err
	}
	return vm.iterateKeys(it, fn)
}

// iterateKeys drives an already-obtained keys iterator, calling fn for each yielded value (with -0
// normalized to +0). If fn returns stop=true or an error, the iterator is closed (IteratorClose) and
// iteration ends.
func (vm *VM) iterateKeys(it keysIterator, fn func(v value.Value) (stop bool, err error)) error {
	iter, next := it.iter, it.next
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		res, cerr := vm.Call(next, iter, nil)
		if cerr != nil {
			return cerr
		}
		if !res.IsObjectLike() {
			return vm.iterResultError(res)
		}
		done, derr := vm.getMemberRef(res.Ref(), vm.doneKeyRef())
		if derr != nil {
			return derr
		}
		if vm.toBoolean(done) {
			return nil
		}
		val, verr := vm.getMemberRef(res.Ref(), vm.valueKeyRef())
		if verr != nil {
			return verr
		}
		stop, ferr := fn(normalizeKey(val))
		if ferr != nil {
			_ = vm.iterClose(iter) // close on abrupt completion; the original error wins
			return ferr
		}
		if stop {
			return vm.iterClose(iter)
		}
	}
}

// iterateOwn visits the receiver Set's own live elements in insertion order, re-reading the table each
// step so a callback that calls into user code (the other set's `has`, which may mutate the receiver)
// is observed; a grow that packs the table moves the walk (walkMap). Returns early when fn reports
// stop. This is an internal index walk, not a JS iterator, so there is nothing to close.
func (vm *VM) iterateOwn(objRef uint32, fn func(e value.Value) (stop bool, err error)) error {
	var next uint32
	defer vm.walkMap(objRef, &next)()
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		g := vm.geometry(vm.objInternal(objRef))
		if next >= vm.readU32(g.Ref, value.HTUsedOff) {
			return nil
		}
		i := next
		next++
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		stop, err := fn(k)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
}

// setTableHas reports SameValueZero membership of key in a Set table.
func (vm *VM) setTableHas(table uint32, key value.Value) bool {
	return vm.htFind(vm.geometry(table), key) != value.HTEmpty
}

// newSetObject builds a fresh empty Set (proto = %Set.prototype%) — the result container of the
// composition methods.
func (vm *VM) newSetObject() (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.setProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.setProto)
	}
	table, err := vm.newHashTable(value.TagSetTable, htInitCap, htInitCap, setStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(obj.Ref(), table)
	return obj, nil
}

// cloneSet returns a new Set holding a copy of srcTable's live elements in insertion order.
func (vm *VM) cloneSet(srcTable uint32) (value.Value, error) {
	result, err := vm.newSetObject()
	if err != nil {
		return value.Undefined, err
	}
	g := vm.geometry(srcTable)
	used := vm.readU32(srcTable, value.HTUsedOff)
	for i := uint32(0); i < used; i++ {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		if err := vm.htInsert(result.Ref(), k, value.Undefined); err != nil {
			return value.Undefined, err
		}
	}
	return result, nil
}

// Every composition method reaches O.[[SetData]] only after step 3 GetSetRecord(other) (and, for
// union/symmetricDifference, step 4 GetKeysIterator), which run arbitrary user code. That code can add to
// the receiver and make htInsert grow: htGrow allocates a new table cell and abandons the old one. So
// the table ref tableOf returned at entry is stale by then: re-read vm.objInternal(objRef). tableOf's
// return is used only for the brand check.
func hostSetUnion(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.union")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	keysIter, err := vm.getKeysIterator(rec) // step 4 — BEFORE the copy: keys() may mutate the receiver
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.cloneSet(vm.objInternal(objRef)) // step 5: a copy of the LIVE O.[[SetData]]
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.iterateKeys(keysIter, func(v value.Value) (bool, error) {
		return false, vm.htInsert(result.Ref(), v, value.Undefined)
	}); err != nil {
		return value.Undefined, err
	}
	return result, nil
}

func hostSetIntersection(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.intersection")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.newSetObject()
	if err != nil {
		return value.Undefined, err
	}
	if float64(vm.readU32(vm.objInternal(objRef), value.HTSizeOff)) <= rec.size {
		err = vm.iterateOwn(objRef, func(e value.Value) (bool, error) {
			inOther, cerr := vm.call1(rec.has, rec.obj, e)
			if cerr != nil {
				return false, cerr
			}
			if vm.toBoolean(inOther) {
				return false, vm.htInsert(result.Ref(), e, value.Undefined)
			}
			return false, nil
		})
	} else {
		// Iterate the other set's keys, keep those this has (result follows the other's order; deduped).
		err = vm.iterateSetKeys(rec, func(v value.Value) (bool, error) {
			if vm.setTableHas(vm.objInternal(objRef), v) {
				return false, vm.htInsert(result.Ref(), v, value.Undefined)
			}
			return false, nil
		})
	}
	if err != nil {
		return value.Undefined, err
	}
	return result, nil
}

func hostSetDifference(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.difference")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.cloneSet(vm.objInternal(objRef)) // step 4: a copy of the LIVE O.[[SetData]]
	if err != nil {
		return value.Undefined, err
	}
	if float64(vm.readU32(vm.objInternal(objRef), value.HTSizeOff)) <= rec.size {
		err = vm.iterateOwn(objRef, func(e value.Value) (bool, error) {
			inOther, cerr := vm.call1(rec.has, rec.obj, e)
			if cerr != nil {
				return false, cerr
			}
			if vm.toBoolean(inOther) {
				vm.htDelete(vm.objInternal(result.Ref()), e)
			}
			return false, nil
		})
	} else {
		err = vm.iterateSetKeys(rec, func(v value.Value) (bool, error) {
			vm.htDelete(vm.objInternal(result.Ref()), v)
			return false, nil
		})
	}
	if err != nil {
		return value.Undefined, err
	}
	return result, nil
}

func hostSetSymmetricDifference(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.symmetricDifference")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	keysIter, err := vm.getKeysIterator(rec) // step 4 — BEFORE the copy: keys() may mutate the receiver
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.cloneSet(vm.objInternal(objRef)) // step 5: a copy of the LIVE O.[[SetData]]
	if err != nil {
		return value.Undefined, err
	}
	err = vm.iterateKeys(keysIter, func(v value.Value) (bool, error) {
		if vm.setTableHas(vm.objInternal(objRef), v) {
			vm.htDelete(vm.objInternal(result.Ref()), v)
			return false, nil
		}
		return false, vm.htInsert(result.Ref(), v, value.Undefined)
	})
	if err != nil {
		return value.Undefined, err
	}
	return result, nil
}

func hostSetIsSubsetOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.isSubsetOf")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if float64(vm.readU32(vm.objInternal(objRef), value.HTSizeOff)) > rec.size {
		return value.False, nil
	}
	subset := true
	if err := vm.iterateOwn(objRef, func(e value.Value) (bool, error) {
		inOther, cerr := vm.call1(rec.has, rec.obj, e)
		if cerr != nil {
			return false, cerr
		}
		if !vm.toBoolean(inOther) {
			subset = false
			return true, nil
		}
		return false, nil
	}); err != nil {
		return value.Undefined, err
	}
	return boolVal(subset), nil
}

func hostSetIsSupersetOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.isSupersetOf")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if float64(vm.readU32(vm.objInternal(objRef), value.HTSizeOff)) < rec.size {
		return value.False, nil
	}
	superset := true
	if err := vm.iterateSetKeys(rec, func(v value.Value) (bool, error) {
		if !vm.setTableHas(vm.objInternal(objRef), v) {
			superset = false
			return true, nil
		}
		return false, nil
	}); err != nil {
		return value.Undefined, err
	}
	return boolVal(superset), nil
}

func hostSetIsDisjointFrom(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.isDisjointFrom")
	if err != nil {
		return value.Undefined, err
	}
	rec, err := vm.getSetRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	disjoint := true
	if float64(vm.readU32(vm.objInternal(objRef), value.HTSizeOff)) <= rec.size {
		err = vm.iterateOwn(objRef, func(e value.Value) (bool, error) {
			inOther, cerr := vm.call1(rec.has, rec.obj, e)
			if cerr != nil {
				return false, cerr
			}
			if vm.toBoolean(inOther) {
				disjoint = false
				return true, nil
			}
			return false, nil
		})
	} else {
		err = vm.iterateSetKeys(rec, func(v value.Value) (bool, error) {
			if vm.setTableHas(vm.objInternal(objRef), v) {
				disjoint = false
				return true, nil
			}
			return false, nil
		})
	}
	if err != nil {
		return value.Undefined, err
	}
	return boolVal(disjoint), nil
}
