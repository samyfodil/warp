package runtime

// Iterator.zip / Iterator.zipKeyed (joint-iteration proposal): step several iterators in lockstep,
// yielding a tuple (array for zip, keyed object for zipKeyed) per round. Three modes:
//   shortest — stop when any iterator is done (close the rest).
//   longest  — continue until all are done, substituting per-iterator padding for exhausted ones.
//   strict   — every iterator must have the same length, else a TypeError.
// On any early termination the still-open iterators are closed in REVERSE order, threading the
// completion (first throw wins, later close-throws are swallowed) — IteratorCloseAll.

import "github.com/samyfodil/warp/internal/value"

const (
	zipItersKey   = "\x00IteratorZip.iters"   // dense array of the iterators (value.Null = exhausted, longest)
	zipNextsKey   = "\x00IteratorZip.nexts"   // dense array of the cached next methods
	zipModeKey    = "\x00IteratorZip.mode"    // zipMode* below
	zipPaddingKey = "\x00IteratorZip.padding" // dense array of padding values (longest), else empty
	zipKeysKey    = "\x00IteratorZip.keys"    // dense array of property keys (zipKeyed), else undefined
)

const (
	zipModeShortest = iota
	zipModeLongest
	zipModeStrict
)

func hostIteratorZip(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.iteratorZip(arg(args, 0), arg(args, 1))
}

// zipOptions implements steps 2-5: GetOptionsObject, the mode value-check (RangeError), and the
// longest-only padding option (must be undefined or an Object).
func (vm *VM) zipOptions(options value.Value) (mode int, paddingOption value.Value, err error) {
	if options != value.Undefined && !options.IsObjectLike() {
		return 0, value.Undefined, vm.throwType("Iterator.zip: options is not an object")
	}
	mode = zipModeShortest
	if options.IsObjectLike() {
		modeV, gerr := vm.getMember(options.Ref(), "mode")
		if gerr != nil {
			return 0, value.Undefined, gerr
		}
		if modeV != value.Undefined {
			s, ok := vm.StringContent(modeV)
			switch {
			case ok && s == "shortest":
				mode = zipModeShortest
			case ok && s == "longest":
				mode = zipModeLongest
			case ok && s == "strict":
				mode = zipModeStrict
			default:
				return 0, value.Undefined, vm.throwType("Iterator.zip: mode must be 'shortest', 'longest', or 'strict'")
			}
		}
	}
	paddingOption = value.Undefined
	if mode == zipModeLongest && options.IsObjectLike() {
		p, gerr := vm.getMember(options.Ref(), "padding")
		if gerr != nil {
			return 0, value.Undefined, gerr
		}
		if p != value.Undefined && !p.IsObjectLike() {
			return 0, value.Undefined, vm.throwType("Iterator.zip: padding is not an object")
		}
		paddingOption = p
	}
	return mode, paddingOption, nil
}

func (vm *VM) iteratorZip(iterables, options value.Value) (value.Value, error) {
	if !iterables.IsObjectLike() {
		return value.Undefined, vm.throwType("Iterator.zip: iterables is not an object")
	}
	mode, paddingOption, err := vm.zipOptions(options)
	if err != nil {
		return value.Undefined, err
	}
	var iters, nexts []value.Value
	outer, err := vm.getIterator(iterables)
	if err != nil {
		return value.Undefined, err
	}
	outerNext, err := vm.getMemberRef(outer.Ref(), vm.nextKeyRef())
	if err != nil {
		return value.Undefined, err
	}
	for {
		v, done, serr := vm.stepWith(outer, outerNext)
		if serr != nil {
			return value.Undefined, vm.zipCloseList(iters, serr)
		}
		if done {
			break
		}
		it, n, ferr := vm.getIteratorFlattenable(v, false)
		if ferr != nil {
			// IfAbruptCloseIterators(iter, « inputIter » + iters): the gathered iters close in reverse,
			// then the input iterator last (zipCloseList closes its list back-to-front).
			return value.Undefined, vm.zipCloseList(append([]value.Value{outer}, iters...), ferr)
		}
		iters = append(iters, it)
		nexts = append(nexts, n)
	}
	padding, err := vm.zipPaddingIterable(mode, paddingOption, len(iters), iters)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newZipIterator(iters, nexts, padding, nil, mode)
}

// zipPaddingIterable builds the longest-mode padding list from a padding ITERABLE (zip): values are
// pulled in order, the rest defaulting to undefined; a padding iterator that outlives iterCount is
// closed. Non-longest modes need no padding. An abrupt completion closes the already-opened iters.
func (vm *VM) zipPaddingIterable(mode int, paddingOption value.Value, iterCount int, openIters []value.Value) ([]value.Value, error) {
	if mode != zipModeLongest {
		return nil, nil
	}
	padding := make([]value.Value, 0, iterCount)
	if paddingOption == value.Undefined {
		for len(padding) < iterCount {
			padding = append(padding, value.Undefined)
		}
		return padding, nil
	}
	pIter, err := vm.getIterator(paddingOption)
	if err != nil {
		return nil, vm.zipCloseList(openIters, err)
	}
	pNext, err := vm.getMemberRef(pIter.Ref(), vm.nextKeyRef())
	if err != nil {
		return nil, vm.zipCloseList(openIters, err)
	}
	done := false
	for len(padding) < iterCount && !done {
		v, d, serr := vm.stepWith(pIter, pNext)
		if serr != nil {
			return nil, vm.zipCloseList(openIters, serr)
		}
		if d {
			done = true
		} else {
			padding = append(padding, v)
		}
	}
	if !done { // padding not exhausted → close it; a throw from its return() closes the gathered iters too
		if cerr := vm.iterClose(pIter); cerr != nil {
			return nil, vm.zipCloseList(openIters, cerr)
		}
	}
	for len(padding) < iterCount {
		padding = append(padding, value.Undefined)
	}
	return padding, nil
}

// newZipIterator builds the lazy result iterator: an Iterator Helper carrying the per-iterator state in
// private slots (keys != nil ⇒ zipKeyed, yielding an object; else zip, yielding an array).
func (vm *VM) newZipIterator(iters, nexts, padding, keys []value.Value, mode int) (value.Value, error) {
	obj, err := vm.newIteratorHelper(value.Undefined, value.Undefined, iterHelperZip, value.Undefined, 0)
	if err != nil {
		return value.Undefined, err
	}
	itersArr, err := vm.valuesToArray(iters)
	if err != nil {
		return value.Undefined, err
	}
	nextsArr, err := vm.valuesToArray(nexts)
	if err != nil {
		return value.Undefined, err
	}
	paddingArr, err := vm.valuesToArray(padding)
	if err != nil {
		return value.Undefined, err
	}
	keysVal := value.Undefined
	if keys != nil {
		ka, kerr := vm.valuesToArray(keys)
		if kerr != nil {
			return value.Undefined, kerr
		}
		keysVal = ka
	}
	for _, s := range []struct {
		key string
		v   value.Value
	}{
		{zipItersKey, itersArr}, {zipNextsKey, nextsArr}, {zipModeKey, value.Number(float64(mode))},
		{zipPaddingKey, paddingArr}, {zipKeysKey, keysVal},
	} {
		if err := vm.addPrivate(obj.Ref(), vm.mustKey(s.key), s.v); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// zipStep produces one zipped tuple — dispatched from hostIterHelperNext for the iterHelperZip kind.
func (vm *VM) zipStep(this value.Value, doneBox uint32) (value.Value, error) {
	itersArr := vm.readBox(vm.mustEntry(this.Ref(), zipItersKey))
	nexts := vm.arrayToValues(vm.readBox(vm.mustEntry(this.Ref(), zipNextsKey)))
	mode := int(vm.readBox(vm.mustEntry(this.Ref(), zipModeKey)).Number())
	padding := vm.arrayToValues(vm.readBox(vm.mustEntry(this.Ref(), zipPaddingKey)))
	keys := vm.readBox(vm.mustEntry(this.Ref(), zipKeysKey))
	iters := vm.arrayToValues(itersArr)
	n := len(iters)

	finishDone := func() (value.Value, error) {
		vm.writeBox(doneBox, value.True)
		return vm.iterResult(value.Undefined, true)
	}
	if n == 0 {
		return finishDone()
	}
	live := make([]bool, n)
	for i := range iters {
		live[i] = iters[i] != value.Null
	}
	results := make([]value.Value, n)
	for i := 0; i < n; i++ {
		if !live[i] { // longest: an exhausted iterator contributes its padding
			results[i] = padding[i]
			continue
		}
		v, d, err := vm.stepWith(iters[i], nexts[i])
		if err != nil {
			live[i] = false
			vm.writeBox(doneBox, value.True)
			return value.Undefined, vm.zipCloseLive(iters, live, err)
		}
		if d {
			live[i] = false
			switch mode {
			case zipModeShortest:
				vm.writeBox(doneBox, value.True)
				if cerr := vm.zipCloseLive(iters, live, nil); cerr != nil {
					return value.Undefined, cerr
				}
				return vm.iterResult(value.Undefined, true)
			case zipModeStrict:
				vm.writeBox(doneBox, value.True)
				if i != 0 { // an iterator ended before iterator 0 → length mismatch
					return value.Undefined, vm.zipCloseLive(iters, live, vm.zipLenErr())
				}
				for k := 1; k < n; k++ {
					_, dk, ek := vm.stepWith(iters[k], nexts[k])
					if ek != nil {
						live[k] = false
						return value.Undefined, vm.zipCloseLive(iters, live, ek)
					}
					live[k] = false
					if !dk { // k still has values → mismatch (but it stays open until closed)
						live[k] = true
						return value.Undefined, vm.zipCloseLive(iters, live, vm.zipLenErr())
					}
				}
				return vm.iterResult(value.Undefined, true)
			default: // longest
				vm.setElemAt(vm.arrayElements(itersArr.Ref()), uint32(i), value.Null) // persist exhaustion
				if zipAllDone(live) {
					return finishDone()
				}
				results[i] = padding[i]
			}
		} else {
			results[i] = v
		}
	}
	out, err := vm.zipFinish(results, keys)
	if err != nil {
		return value.Undefined, err
	}
	return vm.iterResult(out, false)
}

// zipFinish builds the per-round result: an array (zip) or an object with the recorded keys (zipKeyed).
func (vm *VM) zipFinish(results []value.Value, keys value.Value) (value.Value, error) {
	if keys == value.Undefined {
		return vm.valuesToArray(results)
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0) // zipKeyed yields a null-prototype object (OrdinaryObjectCreate(null))
	keyVals := vm.arrayToValues(keys)
	for i, kv := range keyVals {
		kr, kerr := vm.propKeyOf(kv)
		if kerr != nil {
			return value.Undefined, kerr
		}
		if derr := vm.defineOwnProp(obj.Ref(), kr, results[i], value.DefaultDataAttrs); derr != nil {
			return value.Undefined, derr
		}
	}
	return obj, nil
}

// zipCloseLive runs IteratorCloseAll over the live iterators in REVERSE order, threading `pending`
// (the triggering completion: nil = normal): the first throw wins and later close-throws are swallowed;
// under a normal pending a throwing/non-object return becomes the completion. Returns nil to continue
// normally, or the error to propagate.
func (vm *VM) zipCloseLive(iters []value.Value, live []bool, pending error) error {
	for j := len(iters) - 1; j >= 0; j-- {
		if !live[j] {
			continue
		}
		it := iters[j]
		ret, gerr := vm.getMemberValue(it, vm.mustKey("return"))
		if gerr != nil {
			if pending == nil {
				pending = gerr
			}
			continue
		}
		if ret == value.Undefined || ret == value.Null {
			continue
		}
		res, cerr := vm.Call(ret, it, nil)
		if cerr != nil {
			if pending == nil {
				pending = cerr
			}
			continue
		}
		if pending == nil && !res.IsObjectLike() {
			pending = vm.throwType("iterator return result is not an object")
		}
	}
	return pending
}

// zipCloseList closes every iterator in the list (all live) — for an abrupt completion during setup.
func (vm *VM) zipCloseList(iters []value.Value, pending error) error {
	live := make([]bool, len(iters))
	for i := range live {
		live[i] = true
	}
	return vm.zipCloseLive(iters, live, pending)
}

func (vm *VM) zipLenErr() error {
	return vm.throwType("Iterator.zip: strict mode requires all iterators to have the same length")
}

func zipAllDone(live []bool) bool {
	for _, l := range live {
		if l {
			return false
		}
	}
	return true
}

func hostIteratorZipKeyed(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.iteratorZipKeyed(arg(args, 0), arg(args, 1))
}

// iteratorZipKeyed is Iterator.zipKeyed(iterables, options). Spec: take iterables.[[OwnPropertyKeys]]()
// ONCE, then for each key freshly [[GetOwnProperty]] (enumerability can change mid-iteration), and for
// each own-enumerable key [[Get]] the value; a key whose value is undefined is skipped entirely. Each
// round then yields a null-proto object keyed by the recorded keys (string or symbol).
func (vm *VM) iteratorZipKeyed(iterables, options value.Value) (value.Value, error) {
	if !iterables.IsObjectLike() {
		return value.Undefined, vm.throwType("Iterator.zipKeyed: iterables is not an object")
	}
	mode, paddingOption, err := vm.zipOptions(options)
	if err != nil {
		return value.Undefined, err
	}
	allKeys, err := vm.allOwnKeys(iterables.Ref())
	if err != nil {
		return value.Undefined, err
	}
	var keys, iters, nexts []value.Value
	for _, key := range allKeys {
		enumerable, ok, derr := vm.keyEnumerable(iterables, key) // [[GetOwnProperty]] — fresh per key
		if derr != nil {
			return value.Undefined, vm.zipCloseList(iters, derr)
		}
		if !ok || !enumerable {
			continue
		}
		keyRef, kerr := vm.propKeyOf(key)
		if kerr != nil {
			return value.Undefined, vm.zipCloseList(iters, kerr)
		}
		val, gerr := vm.getMemberValue(iterables, keyRef)
		if gerr != nil {
			return value.Undefined, vm.zipCloseList(iters, gerr)
		}
		if val == value.Undefined { // undefined-valued properties are skipped (not gathered, not keyed)
			continue
		}
		it, n, ferr := vm.getIteratorFlattenable(val, false)
		if ferr != nil {
			return value.Undefined, vm.zipCloseList(iters, ferr)
		}
		keys = append(keys, key)
		iters = append(iters, it)
		nexts = append(nexts, n)
	}
	padding, err := vm.zipPaddingKeyed(mode, paddingOption, keys, iters)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newZipIterator(iters, nexts, padding, keys, mode)
}

// keyEnumerable runs [[GetOwnProperty]](key) and reports whether the property exists and is enumerable.
// Routing through hostGetOwnPropertyDescriptor keeps proxy trap ordering correct (the spec re-reads the
// descriptor for each key, so enumerability changes during iteration are observed).
func (vm *VM) keyEnumerable(o, key value.Value) (enumerable, exists bool, err error) {
	desc, derr := hostGetOwnPropertyDescriptor(vm, value.Undefined, []value.Value{o, key})
	if derr != nil {
		return false, false, derr
	}
	if desc == value.Undefined {
		return false, false, nil
	}
	en, gerr := vm.getMember(desc.Ref(), "enumerable")
	if gerr != nil {
		return false, false, gerr
	}
	return vm.toBoolean(en), true, nil
}

// zipPaddingKeyed builds longest-mode padding for zipKeyed: each value comes from the padding OBJECT
// keyed by the same (recorded) property key — undefined when absent / no padding object.
func (vm *VM) zipPaddingKeyed(mode int, paddingOption value.Value, keys, openIters []value.Value) ([]value.Value, error) {
	if mode != zipModeLongest {
		return nil, nil
	}
	padding := make([]value.Value, len(keys))
	for i := range padding {
		padding[i] = value.Undefined
	}
	if paddingOption == value.Undefined {
		return padding, nil
	}
	for i, key := range keys {
		keyRef, kerr := vm.propKeyOf(key)
		if kerr != nil {
			return nil, vm.zipCloseList(openIters, kerr)
		}
		p, gerr := vm.getMemberValue(paddingOption, keyRef)
		if gerr != nil {
			return nil, vm.zipCloseList(openIters, gerr)
		}
		padding[i] = p
	}
	return padding, nil
}

// valuesToArray builds a fresh dense array holding vals.
func (vm *VM) valuesToArray(vals []value.Value) (value.Value, error) {
	arr, err := vm.newArray(uint32(len(vals)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, v := range vals {
		vm.setElemAt(elems, uint32(i), v)
	}
	return arr, nil
}
