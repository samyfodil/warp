package runtime

import "github.com/samyfodil/warp/internal/value"

// arrayToSlice reads a dense/host array value's [0,length) elements into a Go slice.
func (vm *VM) arrayToSlice(arr value.Value) ([]value.Value, error) {
	lenV, err := vm.getMember(arr.Ref(), "length")
	if err != nil {
		return nil, err
	}
	n := int(vm.toLengthInt(lenV))
	out := make([]value.Value, 0, n)
	for i := 0; i < n; i++ {
		v, err := vm.idxGet(arr.Ref(), int64(i))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Object.hasOwn(O, P): ToObject(O), then ToPropertyKey(P), then [[HasOwnProperty]].
func hostObjectHasOwn(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	obj, err := vm.toObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	keyRef, name, ok := vm.internedHasKey(arg(args, 1))
	if !ok {
		if keyRef, name, err = vm.propKeyArg(arg(args, 1)); err != nil {
			return value.Undefined, err
		}
	}
	if t, h, ok := vm.proxyParts(obj.Ref()); ok { // HasOwnProperty = [[GetOwnProperty]] != undefined (proxy-aware)
		desc, derr := vm.proxyGetOwnProperty(t, h, keyRef)
		if derr != nil {
			return value.Undefined, derr
		}
		return value.Bool(desc != value.Undefined), nil
	}
	if vm.isSymbolKey(keyRef) { // a symbol arg, or a toString/@@toPrimitive that returned a symbol
		_, _, _, found := vm.ownEntry(obj.Ref(), keyRef)
		return value.Bool(found), nil
	}
	return value.Bool(vm.hasOwnPropRef(obj.Ref(), keyRef, name)), nil
}

// entryLoc is where an own entry is: its block cell and offset.
type entryLoc struct {
	cell uint32
	off  int32
}

// plainStringKeysOnStack pushes the own string keys of an ordinary object (no internal cell) onto
// vm.valStack in insertion order -- [[OwnPropertyKeys]] minus its symbols -- and their entries onto
// vm.entryLocs, and reports true, or pushes nothing and reports false when an integer-index key means
// the order needs the general sort.
func (vm *VM) plainStringKeysOnStack(ref uint32) bool {
	base, lbase := len(vm.valStack), len(vm.entryLocs)
	index := false
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if !isOwnProperty(vm.readU32(cellRef, eOff+value.PropFlagsOff)) || vm.isSymbolKey(nameRef) {
			return true
		}
		if _, ok := canonicalIndexString(vm.mem.ViewString(nameRef)); ok {
			index = true
			return false
		}
		vm.valStack = append(vm.valStack, value.NewString(nameRef))
		vm.entryLocs = append(vm.entryLocs, entryLoc{cellRef, int32(eOff)})
		return true
	})
	if index {
		vm.valStack, vm.entryLocs = vm.valStack[:base], vm.entryLocs[:lbase]
	}
	return !index
}

// Object.values(O) / Object.entries(O): the own enumerable string-keyed values (or [key, value] pairs)
// in OrdinaryOwnPropertyKeys order.
func (vm *VM) enumerableOwn(args []value.Value, pairs bool) (value.Value, error) {
	obj, err := vm.toObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	// EnumerableOwnProperties: snapshot [[OwnPropertyKeys]], then for EACH String key do [[GetOwnProperty]]
	// (re-checked live — a getter may have deleted it or flipped its enumerable bit) and, if it exists and
	// is enumerable, [[Get]] it. The descriptor read and the value read interleave per key (observable on a
	// proxy), so this is one pass, not Object.keys-then-Get.
	ref := obj.Ref()
	plain := vm.objInternal(ref) == 0 && !vm.isNamespace(ref)
	// The key snapshot and the results collect on vm.valStack (a getter may nest another user above
	// them). A plain object's snapshot is its own string entries in insertion order, read straight
	// off the arena, unless an index key makes the order a sort (then the general list).
	kbase, lbase := len(vm.valStack), len(vm.entryLocs)
	defer func() { vm.valStack, vm.entryLocs = vm.valStack[:kbase], vm.entryLocs[:lbase] }()
	var keys []value.Value
	var locs []entryLoc
	if plain && vm.plainStringKeysOnStack(ref) {
		keys = vm.valStack[kbase:len(vm.valStack):len(vm.valStack)]
		locs = vm.entryLocs[lbase:len(vm.entryLocs):len(vm.entryLocs)]
	} else {
		var err error
		if keys, err = vm.allOwnKeys(ref); err != nil {
			return value.Undefined, err
		}
	}
	base := len(vm.valStack)
	// An ordinary object (no internal cell: not a proxy, array, typed array, boxed primitive or
	// function; not a module namespace) has [[GetOwnProperty]] = its own entry, so the per-key
	// descriptor OBJECT the general path builds and reads back is just the entry's flags. Still one
	// live lookup per key, so a getter deleting or hiding a later key is honoured. Until a getter runs
	// no code has run since the snapshot, so its entries still are what a lookup would find (quiet).
	quiet := locs != nil
	for i, k := range keys {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		if k.IsSymbol() { // EnumerableOwnProperties visits String keys only
			continue
		}
		if quiet {
			l := locs[i]
			flags := vm.readU32(l.cell, int(l.off)+value.PropFlagsOff)
			if flags&value.PropEnumerable == 0 {
				continue
			}
			if flags&value.PropAccessor == 0 {
				v := vm.entryValue(l.cell, int(l.off))
				if pairs {
					pair, err := vm.arrayFromValues([]value.Value{k, v})
					if err != nil {
						return value.Undefined, err
					}
					v = pair
				}
				vm.valStack = append(vm.valStack, v)
				continue
			}
			quiet = false
		}
		if plain {
			keyRef, ok := vm.stringKeyRef(k)
			if !ok {
				var err error
				if keyRef, err = vm.propKeyOf(k); err != nil {
					return value.Undefined, err
				}
			}
			if _, _, flags, found := vm.ownEntry(ref, keyRef); !found || flags&value.PropEnumerable == 0 {
				continue
			}
			v, err := vm.getMemberRef(ref, keyRef) // [[Get]]
			if err != nil {
				return value.Undefined, err
			}
			if pairs {
				pair, err := vm.arrayFromValues([]value.Value{k, v})
				if err != nil {
					return value.Undefined, err
				}
				v = pair
			}
			vm.valStack = append(vm.valStack, v)
			continue
		}
		desc, err := hostGetOwnPropertyDescriptor(vm, value.Undefined, []value.Value{obj, k}) // [[GetOwnProperty]]
		if err != nil {
			return value.Undefined, err
		}
		if desc == value.Undefined {
			continue // deleted since the key snapshot
		}
		enumV, err := vm.getMember(desc.Ref(), "enumerable")
		if err != nil {
			return value.Undefined, err
		}
		if !vm.toBoolean(enumV) {
			continue
		}
		v, err := vm.getMember(obj.Ref(), vm.toString(k)) // [[Get]] (proxy-aware)
		if err != nil {
			return value.Undefined, err
		}
		if pairs {
			pair, err := vm.arrayFromValues([]value.Value{k, v})
			if err != nil {
				return value.Undefined, err
			}
			vm.valStack = append(vm.valStack, pair)
		} else {
			vm.valStack = append(vm.valStack, v)
		}
	}
	return vm.arrayFromValues(vm.valStack[base:])
}

func hostObjectValues(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.enumerableOwn(args, false)
}

func hostObjectEntries(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.enumerableOwn(args, true)
}

// Object.assign(target, ...sources): copy each source's own enumerable string- and symbol-keyed
// properties into target via [[Get]]/[[Set]] (so source getters and target setters fire).
func hostObjectAssign(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	to, err := vm.toObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	for si := 1; si < len(args); si++ {
		src := args[si]
		if src == value.Undefined || src == value.Null {
			continue
		}
		from, err := vm.toObject(src)
		if err != nil {
			return value.Undefined, err
		}
		// Spec: ONE from.[[OwnPropertyKeys]]() (combined index/string/symbol order, proxy-aware), then per
		// key from.[[GetOwnProperty]] (proxy trap invoked once) → if enumerable, Get then Set(to,k,v,true).
		keys, err := vm.allOwnKeys(from.Ref())
		if err != nil {
			return value.Undefined, err
		}
		// An ordinary source's [[GetOwnProperty]] is its own entry, so its flags stand for the
		// descriptor object (enumerableOwn's shortcut), still looked up live per key.
		plain := vm.objInternal(from.Ref()) == 0 && !vm.isNamespace(from.Ref())
		for _, k := range keys {
			if err := vm.poll(); err != nil {
				return value.Undefined, err
			}
			kr, err := vm.propKeyOf(k)
			if err != nil {
				return value.Undefined, err
			}
			if plain {
				if _, _, flags, found := vm.ownEntry(from.Ref(), kr); !found || flags&value.PropEnumerable == 0 {
					continue
				}
			} else {
				desc, err := vm.ownDescriptorResult(from.Ref(), kr)
				if err != nil {
					return value.Undefined, err
				}
				if desc == value.Undefined {
					continue
				}
				if _, ev := vm.descGet(desc, "enumerable"); !vm.toBoolean(ev) {
					continue
				}
			}
			val, err := vm.readMember(from, from.Ref(), kr)
			if err != nil {
				return value.Undefined, err
			}
			ok, err := vm.targetSet(to.Ref(), kr, val) // Set(to, key, val, Throw=true) — array/String-exotic/proxy-aware
			if err != nil {
				return value.Undefined, err
			}
			if !ok {
				return value.Undefined, vm.setFailure(to, to, kr)
			}
		}
	}
	return to, nil
}

// Object.fromEntries(iterable): a fresh object whose own properties come from the iterable's
// [key, value] entries.
func hostObjectFromEntries(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	items := arg(args, 0)
	if items == value.Undefined || items == value.Null {
		return value.Undefined, vm.throwType("Object.fromEntries called on null or undefined")
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	iter, next, err := vm.getIteratorRecord(items)
	if err != nil {
		return value.Undefined, err
	}
	for {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		entry, done, err := vm.iterBindStep(iter, next, false)
		if err != nil {
			return value.Undefined, err
		}
		if done {
			return obj, nil
		}
		if !entry.IsObjectLike() {
			return value.Undefined, vm.closeOnAbrupt(iter, vm.throwType("Object.fromEntries entry is not an object"))
		}
		k, err := vm.getMember(entry.Ref(), "0")
		if err != nil {
			return value.Undefined, vm.closeOnAbrupt(iter, err)
		}
		v, err := vm.getMember(entry.Ref(), "1")
		if err != nil {
			return value.Undefined, vm.closeOnAbrupt(iter, err)
		}
		kr, err := vm.propKeyOf(k)
		if err != nil {
			return value.Undefined, vm.closeOnAbrupt(iter, err)
		}
		if err := vm.defineOwnProp(obj.Ref(), kr, v, value.DefaultDataAttrs); err != nil { // CreateDataPropertyOnObject (not [[Set]])
			return value.Undefined, vm.closeOnAbrupt(iter, err)
		}
	}
}

// Object.getOwnPropertyDescriptors(O): an object mapping each own key to its full property descriptor.
func hostObjectGetOwnPropertyDescriptors(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	obj, err := vm.toObject(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	// One [[OwnPropertyKeys]] (a single proxy ownKeys trap), then per key [[GetOwnProperty]] +
	// CreateDataProperty(result, key, descriptor) — the observable spec order.
	keys, err := vm.allOwnKeys(obj.Ref())
	if err != nil {
		return value.Undefined, err
	}
	for _, k := range keys {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		desc, err := hostGetOwnPropertyDescriptor(vm, value.Undefined, []value.Value{obj, k})
		if err != nil {
			return value.Undefined, err
		}
		if desc == value.Undefined {
			continue
		}
		kr, name, err := vm.propKeyArg(k)
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.createDataProperty(result.Ref(), kr, name, desc); err != nil {
			return value.Undefined, err
		}
	}
	return result, nil
}
