package runtime

import "github.com/samyfodil/warp/internal/value"

// Object.groupBy / Map.groupBy (ES2024). Both drive the shared GroupBy abstract operation: iterate
// items, call callbackfn(value, k) per element, and bucket the values by the returned key — by
// ToPropertyKey for Object.groupBy (result is a null-prototype object), by SameValueZero with -0→+0
// for Map.groupBy (result is a Map). Groups preserve first-seen key order.

// groupEntry accumulates one key's values in encounter order (the spec's keyed Records list).
type groupEntry struct {
	keyRef uint32      // interned property-key ref — Object.groupBy
	key    value.Value // the (normalized) collection key — Map.groupBy
	elems  []value.Value
}

func (vm *VM) groupBy(items, callbackfn value.Value, asProperty bool) ([]groupEntry, error) {
	if items == value.Undefined || items == value.Null {
		method := "Map.groupBy"
		if asProperty {
			method = "Object.groupBy"
		}
		return nil, vm.throwType(method + " called on null or undefined")
	}
	if !callbackfn.IsFunction() {
		return nil, vm.throwType(vm.NoSideEffectsToString(callbackfn) + " is not a function")
	}
	iter, nextM, err := vm.getIteratorRecord(items)
	if err != nil {
		return nil, err
	}
	var groups []groupEntry
	for k := int64(0); ; k++ {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		res, err := vm.iterNextCached(iter, nextM)
		if err != nil {
			return nil, err
		}
		done, err := vm.getMemberRef(res.Ref(), vm.doneKeyRef())
		if err != nil {
			return nil, err
		}
		if vm.toBoolean(done) {
			return groups, nil
		}
		val, err := vm.getMemberRef(res.Ref(), vm.valueKeyRef())
		if err != nil {
			return nil, err
		}
		key, err := vm.call2(callbackfn, value.Undefined, val, value.Number(float64(k)))
		if err != nil {
			return nil, vm.closeOnAbrupt(iter, err)
		}
		if asProperty {
			kr, kerr := vm.propKeyOfInline(key) // ToPropertyKey (observable: ToPrimitive then intern)
			if kerr != nil {
				return nil, vm.closeOnAbrupt(iter, kerr)
			}
			found := false
			for i := range groups {
				if groups[i].keyRef == kr {
					groups[i].elems, found = append(groups[i].elems, val), true
					break
				}
			}
			if !found {
				groups = append(groups, groupEntry{keyRef: kr, elems: []value.Value{val}})
			}
		} else {
			ck := normalizeKey(key) // -0 → +0
			found := false
			for i := range groups {
				if vm.sameValueZero(groups[i].key, ck) {
					groups[i].elems, found = append(groups[i].elems, val), true
					break
				}
			}
			if !found {
				groups = append(groups, groupEntry{key: ck, elems: []value.Value{val}})
			}
		}
	}
}

// closeOnAbrupt is IfAbruptCloseIterator: close the iterator (best effort) and propagate the original
// abrupt completion (the close's own error, if any, is discarded — the first error wins).
func (vm *VM) closeOnAbrupt(iter value.Value, err error) error {
	_ = vm.iterClose(iter)
	return err
}

func (vm *VM) arrayFromValues(vals []value.Value) (value.Value, error) {
	if len(vals) <= maxDenseElems {
		return vm.denseArrayOf(vals)
	}
	arr, err := vm.newArrayLen(int64(len(vals)))
	if err != nil {
		return value.Undefined, err
	}
	for i, v := range vals {
		// CreateArrayFromList is CreateDataPropertyOrThrow, NOT [[Set]] — a fresh array built this way must
		// not trigger an inherited (possibly poisoned) Array.prototype index setter.
		if err := vm.idxCreateDataThrow(arr.Ref(), int64(i), v); err != nil {
			return value.Undefined, err
		}
	}
	return arr, nil
}

func hostObjectGroupBy(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	groups, err := vm.groupBy(arg(args, 0), arg(args, 1), true)
	if err != nil {
		return value.Undefined, err
	}
	obj, err := vm.nullProtoObject()
	if err != nil {
		return value.Undefined, err
	}
	for _, g := range groups {
		arr, err := vm.arrayFromValues(g.elems)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.appendProp(obj.Ref(), g.keyRef, arr, value.PropWritable|value.PropEnumerable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

func hostMapGroupBy(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	groups, err := vm.groupBy(arg(args, 0), arg(args, 1), false)
	if err != nil {
		return value.Undefined, err
	}
	table, err := vm.newHashTable(value.TagMapTable, htInitCap, htInitCap, mapStride)
	if err != nil {
		return value.Undefined, err
	}
	mapObj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.mapProto != 0 {
		vm.writeU32(mapObj.Ref(), value.ObjProtoOff, vm.mapProto)
	}
	vm.setObjInternal(mapObj.Ref(), table)
	for _, g := range groups { // each g.key is already normalized and unique (deduped above)
		arr, err := vm.arrayFromValues(g.elems)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.htInsert(mapObj.Ref(), g.key, arr); err != nil {
			return value.Undefined, err
		}
	}
	return mapObj, nil
}
