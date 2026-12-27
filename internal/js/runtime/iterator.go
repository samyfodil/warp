package runtime

// The iterator protocol — what for-of, spread (`[...x]`, `f(...x)`), and `yield*` use to consume any
// iterable. Without Symbol.iterator (deferred), GetIterator recognizes the built-in iterables it can
// see directly: an array (→ a fresh array iterator) and any object with a callable `.next` (its own
// iterator — a generator, or a manual iterator object). Everything else is "not iterable". An array
// iterator is an ordinary object (proto = %ArrayIteratorPrototype%) holding its array and cursor in
// PropPrivate slots, so it needs no new heap-cell format and the GC traces it like any object.

import (
	"strconv"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Internal private keys for an array iterator's state (unforgeable, never enumerated — they ride the
// same PropPrivate machinery class private fields use).
const (
	arrayIterArrayKey   = "\x00ArrayIterator.array"
	arrayIterIndexKey   = "\x00ArrayIterator.index"
	arrayIterKindKey    = "\x00ArrayIterator.kind"
	stringIterStringKey = "\x00StringIterator.string"
	stringIterIndexKey  = "\x00StringIterator.index"
)

// Array iterator kinds (values()/keys()/entries()), stored in the kind private slot.
const (
	arrayIterValues  = 0
	arrayIterKeys    = 1
	arrayIterEntries = 2
)

// getIterator implements GetIterator(src): an array yields a fresh array iterator; a string yields a
// string iterator (code-point iteration); an object with a callable `.next` is its own iterator;
// anything else throws a TypeError.
func (vm *VM) getIterator(src value.Value) (value.Value, error) {
	return vm.getIteratorAt(src, errSite{})
}

// getIteratorAt is getIterator for the instruction at s, whose TypeError for a non-iterable source
// names it as V8 does.
func (vm *VM) getIteratorAt(src value.Value, s errSite) (value.Value, error) {
	// Spec GetIterator: call src[Symbol.iterator](). When builtins are loaded (@@iterator interned),
	// this is authoritative — including a string primitive, whose @@iterator resolves through
	// String.prototype (so an overwritten String.prototype[Symbol.iterator] is observed).
	if vm.symIterator != 0 {
		if src.IsObjectLike() {
			return vm.iterateViaSymbol(src, src.Ref(), s)
		}
		// A primitive resolves @@iterator through its wrapper prototype (String/Number/… .prototype),
		// with the primitive itself as the receiver — so an overwritten/added @@iterator is observed.
		if proto := vm.primitiveProto(src); proto != 0 {
			return vm.iterateViaSymbol(src, proto, s)
		}
	}
	if s.async {
		return value.Undefined, vm.notAsyncIterableError(src, s, value.Undefined)
	}
	if src.IsObjectLike() {
		// Builtins absent (no @@iterator interned — e.g. a bare VM in a unit test): recognize the
		// built-in iterables directly — an array, or any object with a callable .next (its own iterator).
		if cell, _ := vm.arrayInternal(src.Ref()); cell != 0 { // an array in either dense or sparse mode
			return vm.newArrayIterator(src, arrayIterValues)
		}
		if next, err := vm.getMemberRef(src.Ref(), vm.nextKeyRef()); err != nil {
			return value.Undefined, err
		} else if next.IsFunction() {
			return src, nil // a generator / manual iterator is its own iterator
		}
	}
	return value.Undefined, vm.notIterableError(src, s)
}

// getIteratorRecord is GetIterator(src, sync) in FULL — the two halves of the spec's Iterator
// Record: the iterator object, and the [[NextMethod]] pinned by step 5 (`Get(iterator, "next")`).
// Every consumer that steps the iterator must use this and call the captured method; re-reading
// `next` per step is observable twice over — a `get next` accessor (or a Proxy get trap) runs once
// per element instead of once, and a mid-iteration `delete it.next` throws a TypeError where the
// spec never looks at the property again.
func (vm *VM) getIteratorRecord(src value.Value) (iter, next value.Value, err error) {
	return vm.getIteratorRecordAt(src, errSite{})
}

func (vm *VM) getIteratorRecordAt(src value.Value, s errSite) (iter, next value.Value, err error) {
	iter, err = vm.getIteratorAt(src, s)
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	next, err = vm.iterNextMethod(iter)
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	return iter, next, nil
}

// iterNextMethod is GetIterator step 5's `Get(iterator, "next")` — the one read of the property that
// fills an Iterator Record's [[NextMethod]]. No callability check here: the spec defers that to
// IteratorNext's Call (7.4.4 step 1), so a non-callable `next` throws at the first step, not at
// GetIterator. A non-object iterator yields undefined rather than faulting (the bytecode
// OpGetIterator arm's guarded read, which SvcIterNextMethod mirrors byte for byte).
func (vm *VM) iterNextMethod(iter value.Value) (value.Value, error) {
	if !iter.IsObjectLike() {
		return value.Undefined, nil
	}
	return vm.getMemberRef(iter.Ref(), vm.nextKeyRef())
}

// iterateViaSymbol resolves @@iterator off base (the receiver's own ref, or a primitive's wrapper
// prototype) and calls it with this = src, validating the result is an object. Shared by the object
// and string cases of getIterator.
func (vm *VM) iterateViaSymbol(src value.Value, base uint32, s errSite) (value.Value, error) {
	fn, err := vm.readMember(src, base, vm.symIterator)
	if err != nil {
		return value.Undefined, err
	}
	if !fn.IsFunction() {
		if s.async {
			return value.Undefined, vm.notAsyncIterableError(src, s, fn)
		}
		return value.Undefined, vm.notIterableError(src, s)
	}
	if it, ok, err := vm.builtinCollectionIterator(fn, src); ok {
		return it, err
	}
	it, cerr := vm.Call(fn, src, nil)
	if cerr != nil {
		return value.Undefined, cerr
	}
	if !it.IsObjectLike() {
		return value.Undefined, vm.iteratorMethodResultError(false)
	}
	return it, nil
}

// iteratorMethodResultError is V8's TypeError for a [Symbol.iterator]() (or, async, a
// [Symbol.asyncIterator]()) that returned something other than an object.
func (vm *VM) iteratorMethodResultError(async bool) error {
	if async {
		return vm.throwType("Result of the Symbol.asyncIterator method is not an object")
	}
	return vm.throwType("Result of the Symbol.iterator method is not an object")
}

// iterResultError is V8's TypeError for an iterator step (next, return or throw) whose result, res,
// is not an object.
func (vm *VM) iterResultError(res value.Value) error {
	return vm.throwType("Iterator result " + vm.NoSideEffectsToString(res) + " is not an object")
}

// entryError is V8's TypeError for v, a value an iterator gave a Map, a WeakMap or
// Object.fromEntries, not being an object.
func (vm *VM) entryError(v value.Value) error {
	return vm.throwType("Iterator value " + vm.NoSideEffectsToString(v) + " is not an entry object")
}

// getAsyncIterator gets the async iterator for `for await (x of src)`: src[Symbol.asyncIterator]()
// when present (async generators install it), otherwise the sync iterator wrapped in an Async-from-Sync
// iterator — so `for await` over a sync iterable matches the spec PromiseResolve/await tick structure
// (the for-await loop then awaits a single next() per step; the wrapper unwraps each value).
func (vm *VM) getAsyncIterator(src value.Value) (value.Value, error) {
	return vm.getAsyncIteratorAt(src, errSite{})
}

func (vm *VM) getAsyncIteratorAt(src value.Value, s errSite) (value.Value, error) {
	if (src == value.Undefined || src == value.Null) && vm.symAsyncIterator != 0 {
		return value.Undefined, vm.nullishNameError(src, "Symbol(Symbol.asyncIterator)", false)
	}
	s.async = true
	if src.IsObjectLike() && vm.symAsyncIterator != 0 {
		fn, err := vm.readMember(src, src.Ref(), vm.symAsyncIterator)
		if err != nil {
			return value.Undefined, err
		}
		if fn != value.Undefined && fn != value.Null {
			// GetMethod: a PRESENT @@asyncIterator must be callable — a non-callable one (e.g. `false`)
			// is a TypeError, NOT a fall-through to the sync iterator. Only undefined/null falls back.
			if !fn.IsFunction() {
				return value.Undefined, vm.notAsyncIterableError(src, s, fn)
			}
			it, cerr := vm.Call(fn, src, nil)
			if cerr != nil {
				return value.Undefined, cerr
			}
			if !it.IsObjectLike() {
				return value.Undefined, vm.iteratorMethodResultError(true)
			}
			return it, nil
		}
	}
	sync, err := vm.getIteratorAt(src, s)
	if err != nil {
		return value.Undefined, err
	}
	if vm.asyncFromSyncProto == 0 { // no Promise machinery (bare VM): fall back to the sync iterator
		return sync, nil
	}
	syncNext, err := vm.getMemberRef(sync.Ref(), vm.nextKeyRef()) // GetIterator caches [[NextMethod]] (fetched once here)
	if err != nil {
		return value.Undefined, err
	}
	return vm.createAsyncFromSyncIterator(sync, syncNext)
}

// Async-from-Sync iterator: an ordinary object (proto = %AsyncFromSyncIteratorPrototype%) holding the
// wrapped sync iterator in a private slot. Its next()/return() run the sync method synchronously, then
// PromiseResolve the result's value and, when that settles, fulfill with { value, done } (the spec's
// AsyncFromSyncIteratorContinuation — two PromiseResolves/ticks per step, matching the observable order).
const asyncFromSyncIterKey = "\x00AsyncFromSync.iter"
const asyncFromSyncNextKey = "\x00AsyncFromSync.next" // the cached sync [[NextMethod]]

func (vm *VM) createAsyncFromSyncIterator(syncIter, syncNext value.Value) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.asyncFromSyncProto)
	key, err := vm.internPropKey(asyncFromSyncIterKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), key, syncIter); err != nil {
		return value.Undefined, err
	}
	nkey, err := vm.internPropKey(asyncFromSyncNextKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), nkey, syncNext); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// asyncFromSyncContinuation is AsyncFromSyncIteratorContinuation(result, cap, syncIteratorRecord,
// closeOnRejection): read done/value off the sync result (a poisoned getter rejects the capability) and,
// once PromiseResolve(value) settles, fulfil the call's result promise with { value, done }. When
// closeOnRejection is true and the iterator is not done, an abrupt PromiseResolve (e.g. a poisoned
// constructor) or a rejected value-wrapper closes the sync iterator before the rejection propagates.
func (vm *VM) asyncFromSyncContinuation(result, resolve, reject, resultProm, syncIter value.Value, closeOnRej bool, rej rejectFn) (value.Value, error) {
	done, err := vm.getMemberRef(result.Ref(), vm.doneKeyRef())
	if err != nil {
		return rej(err)
	}
	val, err := vm.getMemberRef(result.Ref(), vm.valueKeyRef())
	if err != nil {
		return rej(err)
	}
	closing := closeOnRej && !vm.toBoolean(done)
	onF, err := vm.newBoundFunction(vm.asyncFromSyncUnwrapFn, value.Undefined, []value.Value{done, resolve})
	if err != nil {
		return value.Undefined, err
	}
	onR := reject
	if closing { // a rejected value-wrapper must close the sync iterator before rejecting
		if onR, err = vm.newBoundFunction(vm.asyncFromSyncCloseRejectFn, value.Undefined, []value.Value{syncIter, reject}); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.resolveAndThen(val, onF, onR); err != nil { // PromiseResolve(value).then(unwrap, onR)
		if closing { // step 6a: IteratorClose(record, valueWrapper) — valueWrapper is already abrupt
			if cerr := vm.iterCloseThrowCompletion(syncIter); cerr != nil {
				return value.Undefined, cerr // engine fault only
			}
		}
		return rej(err)
	}
	return resultProm, nil
}

// hostAsyncFromSyncUnwrap is the continuation handler: bound args (done, resolveFn), call arg the
// resolved value — it resolves the call's result promise with { value, done }.
func hostAsyncFromSyncUnwrap(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	res, err := vm.iterResult(arg(args, 2), vm.toBoolean(arg(args, 0)))
	if err != nil {
		return value.Undefined, err
	}
	return vm.call1(arg(args, 1), value.Undefined, res)
}

// hostAsyncFromSyncCloseReject is the close-on-rejection handler: bound args (syncIter, rejectFn), call
// arg the rejection reason. Step 13a is `? IteratorClose(syncIteratorRecord, ThrowCompletion(error))`
// — a close whose completion is ALREADY abrupt, so the original reason is what rejects; see
// iterCloseThrowCompletion for why nothing the close produces can replace it.
func hostAsyncFromSyncCloseReject(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if cerr := vm.iterCloseThrowCompletion(arg(args, 0)); cerr != nil {
		return value.Undefined, cerr // engine fault only
	}
	return vm.call1(arg(args, 1), value.Undefined, arg(args, 2))
}

// hostAsyncFromSyncNext is %AsyncFromSyncIteratorPrototype%.next.
func hostAsyncFromSyncNext(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncFromSyncStep(this, "next", args)
}

// hostAsyncFromSyncReturn is %AsyncFromSyncIteratorPrototype%.return: delegate to the sync return() if
// present, else resolve with { value, done: true } (so AsyncIteratorClose has a method).
func hostAsyncFromSyncReturn(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncFromSyncStep(this, "return", args)
}

// hostAsyncFromSyncThrow is %AsyncFromSyncIteratorPrototype%.throw: delegate to the sync throw(); if the
// sync iterator has no throw method, close it (IteratorClose) and reject with a TypeError.
func hostAsyncFromSyncThrow(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.asyncFromSyncStep(this, "throw", args)
}

// rejectFn rejects the in-flight result promise with a thrown value (IfAbruptRejectPromise); an engine
// fault (non-*ThrownError) propagates as a Go error instead.
type rejectFn func(error) (value.Value, error)

// asyncFromSyncStep is the shared body of next/return/throw: build the result promise, GetMethod the sync
// method, thread value-presence into the Call (an absent value is NOT passed), and route every abrupt
// completion to the capability's reject. `next` always calls; `return`/`throw` handle a missing method.
func (vm *VM) asyncFromSyncStep(this value.Value, method string, args []value.Value) (value.Value, error) {
	resultProm, _, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	resolve, reject, err := vm.capabilityFns(resultProm)
	if err != nil {
		return value.Undefined, err
	}
	rej := func(e error) (value.Value, error) {
		te, ok := e.(*ThrownError)
		if !ok {
			return value.Undefined, e // engine fault (OOM/deadline) propagates
		}
		if _, ce := vm.call1(reject, value.Undefined, te.Value); ce != nil {
			return value.Undefined, ce
		}
		return resultProm, nil
	}

	syncIter, ok := vm.asyncFromSyncIter(this)
	if !ok {
		return rej(vm.throwType("AsyncFromSyncIterator method called on a non-adapter"))
	}
	var fn value.Value
	if method == "next" {
		// next() uses the sync iterator's CACHED [[NextMethod]] (GetIterator fetched it once) — a `next`
		// getter must not re-run per step. return/throw are GetMethod'd on demand (spec).
		cn, cok := vm.asyncFromSyncCachedNext(this)
		if !cok {
			return rej(vm.throwType("AsyncFromSyncIterator method called on a non-adapter"))
		}
		fn = cn
	} else {
		methodKey, err := vm.internPropKey(method)
		if err != nil {
			return value.Undefined, err
		}
		var gerr error
		if fn, gerr = vm.getMethod(syncIter, methodKey); gerr != nil { // GetMethod: undefined if nullish, throws if non-callable
			return rej(gerr)
		}
	}
	present := len(args) > 0
	v := arg(args, 0)

	if fn == value.Undefined {
		switch method {
		case "return": // no sync return(): resolve { value: v, done: true }
			res, rerr := vm.iterResult(v, true)
			if rerr != nil {
				return value.Undefined, rerr
			}
			if _, ce := vm.call1(resolve, value.Undefined, res); ce != nil {
				return value.Undefined, ce
			}
			return resultProm, nil
		case "throw": // no sync throw(): close the iterator, then reject with a TypeError
			if closeErr := vm.iterClose(syncIter); closeErr != nil {
				return rej(closeErr)
			}
			return rej(vm.throwType("The iterator does not provide a 'throw' method."))
		}
	}
	if !fn.IsFunction() {
		return rej(vm.notCallableNextError(fn, errSite{}))
	}

	var callArgs []value.Value
	if present {
		callArgs = []value.Value{v}
	}
	result, cerr := vm.Call(fn, syncIter, callArgs)
	if cerr != nil {
		return rej(cerr)
	}
	if !result.IsObjectLike() {
		return rej(vm.iterResultError(result))
	}
	return vm.asyncFromSyncContinuation(result, resolve, reject, resultProm, syncIter, method != "return", rej)
}

// asyncFromSyncIter reads the wrapped sync iterator from an adapter object.
func (vm *VM) asyncFromSyncIter(this value.Value) (value.Value, bool) {
	if !this.IsObjectLike() {
		return value.Undefined, false
	}
	box, ok := vm.privateEntry(this.Ref(), vm.mustKey(asyncFromSyncIterKey))
	if !ok {
		return value.Undefined, false
	}
	return vm.readBox(box), true
}

// asyncFromSyncCachedNext reads the cached sync [[NextMethod]] from an adapter object.
func (vm *VM) asyncFromSyncCachedNext(this value.Value) (value.Value, bool) {
	if !this.IsObjectLike() {
		return value.Undefined, false
	}
	box, ok := vm.privateEntry(this.Ref(), vm.mustKey(asyncFromSyncNextKey))
	if !ok {
		return value.Undefined, false
	}
	return vm.readBox(box), true
}

// iterNextCached is IteratorNext(iteratorRecord) with no `value`: it calls the record's pre-fetched
// [[NextMethod]] (captured once at GetIterator, per spec) on the iterator with no argument and
// returns the iterator-result object. EVERY consumer of the protocol goes through it — for-of,
// spread, array destructuring, Array.from, the Set/Map constructors, Object.fromEntries, groupBy,
// the Promise combinators — so a `get next` accessor runs exactly once per iteration; `yield*` is
// the only place that forwards a value, and it has its own opcode.
func (vm *VM) iterNextCached(iter, next value.Value) (value.Value, error) {
	return vm.iterNextAt(iter, next, errSite{})
}

// iterNextAt is iterNextCached for the step at s, which a next that is not callable is reported at.
func (vm *VM) iterNextAt(iter, next value.Value, s errSite) (value.Value, error) {
	res, err := vm.iterCallNext(iter, next, s)
	if err != nil {
		return value.Undefined, err
	}
	if !res.IsObjectLike() { // the result of next() must be an Object
		return value.Undefined, vm.iterResultError(res)
	}
	return res, nil
}

// iterCallNext is IteratorNext's call of next with no test of what it returns: a for-of's step, whose
// OpIterResultCheck follows (after the await, in a for await).
func (vm *VM) iterCallNext(iter, next value.Value, s errSite) (value.Value, error) {
	if !next.IsFunction() { // IteratorNext: ? Call(nextMethod, ...) throws if it is not callable
		return value.Undefined, vm.notCallableNextError(next, s)
	}
	// IteratorNext(iteratorRecord) with no `value` is `? Call(nextMethod, iterator)` — NO argument.
	// Passing an explicit undefined is observable: it makes arguments.length 1 and suppresses a
	// `next(v = …)` default. Only `yield*` forwards a value, and that has its own opcode
	// (OpYieldStarResume), so every user of this helper is the no-value form.
	return vm.Call(next, iter, nil)
}

// builtinIterStep is IteratorStepValue for an iterator whose cached next is an intrinsic built-in
// iterator's own: the value and done of the step, with the iterator advanced (or finished) exactly as
// next() would, and no iterator-result object built. Everything else -- another next, a receiver
// without the brand's slots, another realm's builtin, an array iterator's done step -- reports
// ok=false and takes the full protocol, which then throws or finishes as the builtin does.
// Non-invoking.
func (vm *VM) builtinIterStep(iter, next value.Value) (v value.Value, done, ok bool) {
	if !next.IsFunction() || !iter.IsObjectLike() {
		return value.Undefined, false, false
	}
	if next.Ref() == vm.arrayIterNextFn && vm.arrayIterNextFn != 0 {
		v, ok = vm.arrayIterStep(iter)
		return v, false, ok
	}
	cell := vm.objInternal(next.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return value.Undefined, false, false
	}
	host := vm.readU32(cell, value.FuncTargetOff)
	if host == 0 || (host != vm.mapIterNextHost && host != vm.setIterNextHost) {
		return value.Undefined, false, false
	}
	if vm.realmsByGlobal != nil && !vm.sameRealmHost(next) {
		return value.Undefined, false, false
	}
	return vm.collIterStep(iter, host == vm.mapIterNextHost)
}

// arrayIterStep is builtinIterStep for %ArrayIteratorPrototype%.next: a values-kind iterator over a
// plain array whose cursor sits on a present dense element. Holes, attributed slots, typed arrays, the
// keys and entries kinds and the end of the array take the full protocol.
func (vm *VM) arrayIterStep(iter value.Value) (value.Value, bool) {
	arrBox, ok := vm.privateEntry(iter.Ref(), vm.mustKey(arrayIterArrayKey))
	if !ok {
		return value.Undefined, false
	}
	idxBox, ok := vm.privateEntry(iter.Ref(), vm.mustKey(arrayIterIndexKey))
	if !ok {
		return value.Undefined, false
	}
	if kindBox, okk := vm.privateEntry(iter.Ref(), vm.mustKey(arrayIterKindKey)); !okk || int(vm.readBox(kindBox).Number()) != arrayIterValues {
		return value.Undefined, false
	}
	arr := vm.readBox(arrBox)
	if !arr.IsObjectLike() || vm.typedArrayParts(arr.Ref()) != 0 {
		return value.Undefined, false
	}
	elems := vm.arrayElements(arr.Ref())
	if elems == 0 {
		return value.Undefined, false
	}
	idx := uint32(vm.readBox(idxBox).Number())
	if idx >= vm.readU32(elems, value.ElemLengthOff) || idx >= vm.readU32(elems, value.ElemCapOff) {
		return value.Undefined, false
	}
	s := vm.rawSlot(elems, idx)
	if s.IsMissing() || s.IsElemDesc() {
		return value.Undefined, false
	}
	vm.writeBox(idxBox, value.Number(float64(idx+1)))
	return s, true
}

// collIterStep is builtinIterStep for %MapIteratorPrototype%.next (isMap) or
// %SetIteratorPrototype%.next: collectionIteratorNext's scan to the next live entry, the cursor
// advanced past it, and its value by the iterator's kind (an entries step's fresh [key, value] pair);
// an exhausted scan finishes the iterator as the builtin does, releasing the collection.
func (vm *VM) collIterStep(iter value.Value, isMap bool) (v value.Value, done, ok bool) {
	keys := vm.collIterKeysOf(isMap)
	if keys == nil {
		return value.Undefined, false, false
	}
	tBox, ok1 := vm.privateEntryAt(iter.Ref(), keys.target, &keys.at[0])
	iBox, ok2 := vm.privateEntryAt(iter.Ref(), keys.index, &keys.at[1])
	kBox, ok3 := vm.privateEntryAt(iter.Ref(), keys.kind, &keys.at[2])
	if !ok1 || !ok2 || !ok3 {
		return value.Undefined, false, false
	}
	target := vm.readBox(tBox)
	if !target.IsObjectLike() {
		return value.Undefined, false, false
	}
	table := vm.objInternal(target.Ref())
	if table == 0 {
		return value.Undefined, false, false
	}
	g := vm.geometry(table)
	used := vm.readU32(g.Ref, value.HTUsedOff)
	for idx := uint32(vm.readBox(iBox).Number()); idx < used; idx++ {
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, idx)
		if k.IsMissing() {
			continue
		}
		v := k
		if isMap {
			v = vm.htValue(g.Ref, g.DataBase, g.Stride, idx)
		}
		switch uint32(vm.readBox(kBox).Number()) {
		case iterKeys:
			v = k
		case iterValues:
		default:
			vm.hostCallDepth++ // k and v are Go locals across the allocation, and idx must not move
			arr, err := vm.newArray(2)
			vm.hostCallDepth--
			if err != nil {
				return value.Undefined, false, false
			}
			if elems := vm.arrayElements(arr.Ref()); elems != 0 {
				vm.setElemAt(elems, 0, k)
				vm.setElemAt(elems, 1, v)
			}
			v = arr
		}
		vm.writeBox(iBox, value.Number(float64(idx+1)))
		return v, false, true
	}
	vm.writeBox(iBox, value.Number(float64(used)))
	vm.writeBox(tBox, value.Undefined)
	return value.Undefined, true, true
}

// builtinIterNextScratch is builtinIterStep's value and done in the VM's reused result object,
// for a consumer that reads the result's two properties at once and never keeps it.
func (vm *VM) builtinIterNextScratch(iter, next value.Value) (value.Value, bool) {
	if vm.iterScratch == 0 { // built before the step, so that a step taken always lands
		if _, err := vm.scratchIterResult(value.Undefined); err != nil {
			return value.Undefined, false
		}
	}
	v, done, ok := vm.builtinIterStep(iter, next)
	if !ok {
		return value.Undefined, false
	}
	res, err := vm.scratchIterResult(v)
	vm.setEntryValue(vm.iterScratch, vm.iterScratch, value.ObjEntriesOff+value.PropEntrySize, value.Bool(done))
	return res, err == nil
}

// installIterStepBlock records what the baseline's ITERNEXT kernel steps a built-in iterator against
// (value.ForOfMapIterNextID..): the realm's Map and Set iterator next functions, their brands' slot
// keys and its %Array.prototype%, all or none. The three objects are pinned, so a ref the table holds
// never names another object.
func (vm *VM) installIterStepBlock() {
	if g := vm.generatorMethods[resumeNext]; g != 0 {
		vm.mem.Pin(mem.Ref(g))
		vm.forOfMethodRefs[value.ForOfGenNextID] = g
	}
	mapNext, setNext := vm.ownFnRef(vm.mapIterProto, "next"), vm.ownFnRef(vm.setIterProto, "next")
	mk, sk := vm.collIterKeysOf(true), vm.collIterKeysOf(false)
	if mapNext == 0 || setNext == 0 || mk == nil || sk == nil || vm.arrayProto == 0 {
		return
	}
	for _, r := range [...]uint32{mapNext, setNext, vm.arrayProto} {
		vm.mem.Pin(mem.Ref(r))
	}
	block := [...]uint32{mapNext, setNext, mk.target, mk.index, mk.kind, sk.target, sk.index, sk.kind, vm.arrayProto}
	for i, v := range block {
		vm.forOfMethodRefs[value.ForOfMapIterNextID+i] = v
	}
}

// ownFnRef is the function protoRef holds as its own data property name, 0 for none.
func (vm *VM) ownFnRef(protoRef uint32, name string) uint32 {
	if protoRef == 0 {
		return 0
	}
	k, err := vm.internPropKey(name)
	if err != nil {
		return 0
	}
	fn, _, found := vm.getOwnProp(protoRef, k)
	if !found || !fn.IsFunction() {
		return 0
	}
	return fn.Ref()
}

// scratchIterResult writes v into the per-VM reused {value, done:false} result object, building
// it on first use: a two-entry plain object (value @ entry 0, done @ entry 1 — a fixed layout the
// read ICs lock onto), pinned so a sweep never reclaims it between loops.
func (vm *VM) scratchIterResult(v value.Value) (value.Value, error) {
	if vm.iterScratch == 0 {
		obj, err := vm.iterResult(value.Undefined, false)
		if err != nil {
			return value.Undefined, err
		}
		vm.mem.Pin(mem.Ref(obj.Ref()))
		vm.iterScratch = obj.Ref()
		vm.publishIterScratch() // the lowered for-of fast step's mirror-load guard now sees it
	}
	// entry 0 is "value": overwrite its inline box words in place (the entries are plain data
	// appended by iterResult, never shared boxes).
	vm.setEntryValue(vm.iterScratch, vm.iterScratch, value.ObjEntriesOff, v)
	return value.NewObject(vm.iterScratch), nil
}

// forOfArrayFastEligible reports whether `for (x of src)` over src is exactly the pristine intrinsic
// Array-values protocol — a genuine Array (own elements), its own @@iterator un-overridden, its
// [[Prototype]] the pristine %Array.prototype% with an unpatched @@iterator, and %ArrayIteratorPrototype%.next
// unpatched. When true, an indexed loop (i<len; src[i]) is observably identical to the protocol, so the
// caller may skip GetIterator/handler/close entirely. Non-invoking (a data-property peek), never throws.
// Backs OpForOfFastGuard (the compiler's for-of→indexed-loop entry guard).
func (vm *VM) forOfArrayFastEligible(src value.Value) bool {
	if !src.IsObjectLike() {
		return false
	}
	r := src.Ref()
	if cell, _ := vm.arrayInternal(r); cell == 0 { // genuine array (dense or sparse); rejects proxy/typedarray/plain object
		return false
	}
	if vm.symIterator == 0 || vm.arrayValuesFn.Ref() == 0 || vm.arrayIterNextFn == 0 || vm.arrayProto == 0 || vm.arrayIterProto == 0 {
		return false
	}
	if _, _, _, own := vm.ownEntry(r, vm.symIterator); own { // instance-overridden @@iterator
		return false
	}
	// The array's own realm's %Array.prototype% (a subclass takes the slow path): the running realm's,
	// or another's, whose %Array.prototype% and %ArrayIteratorPrototype% the same latches watch
	// (forOfArrayWatched, iterReturnWatched), so its protocol is pristine on the same terms.
	iterProto, iteratorProto, objectProto := vm.arrayIterProto, vm.iteratorProto, vm.objectProto
	if p := vm.readU32(r, value.ObjProtoOff); p != vm.arrayProto {
		an := vm.forOfAnchorOfArrayProto(p)
		if an == nil || an.arrayProbes[0] == 0 {
			return false
		}
		iterProto, iteratorProto, objectProto = an.arrayIterProto, an.iteratorProto, an.objectProto
	}
	return vm.arrayProtocolIntact(iterProto, iteratorProto, objectProto)
}

// ArrayIterationIntact reports whether a for-of or a spread over an array of the running realm's,
// with its own elements and no own @@iterator, runs no JS: the protocol forOfArrayFastEligible
// trusts, as V8's array iterator protector does.
func (vm *VM) ArrayIterationIntact() bool {
	if vm.symIterator == 0 || vm.arrayValuesFn.Ref() == 0 || vm.arrayIterNextFn == 0 || vm.arrayProto == 0 || vm.arrayIterProto == 0 {
		return false
	}
	return vm.arrayProtocolIntact(vm.arrayIterProto, vm.iteratorProto, vm.objectProto)
}

// arrayProtocolIntact is whether the array iteration protocol of the realm whose
// %ArrayIteratorPrototype%, %IteratorPrototype% and %Object.prototype% these are is the intrinsic one,
// with no `return` an IteratorClose would call.
func (vm *VM) arrayProtocolIntact(iterProto, iteratorProto, objectProto uint32) bool {
	// %Array.prototype%[@@iterator] still the intrinsic data value (rejects a reassigned prototype
	// @@iterator)? And %ArrayIteratorPrototype%.next still the intrinsic (the fast path bypasses next,
	// so a patched next must deopt)? forOfProtoPatched latches both questions at every place either
	// could change (see value.ObjForOfProtoPatched) — a single bool read replaces two per-entry probes.
	if vm.forOfProtoPatched {
		return false
	}
	// ...and no `return` method reachable from the iterator. An abrupt exit from the loop body (`break`,
	// `return`, `throw`, a destructuring failure) owes the iterator an IteratorClose, which is
	// GetMethod(iterator, "return") — a full [[Get]] up its chain. The intrinsic array iterator has no
	// `return`, and that is the ONLY reason the fast path may skip closing.
	//
	// Both halves are O(1) on purpose: walking the chain and probing for the name per loop ENTRY is too costly for short loops.
	// iterReturnDefined latches a `return` DEFINED on any of the three intrinsic protos (see appendPropAt);
	// the walk below is pointer reads and identity compares only — no entry scan — and catches the other
	// route, a REPARENTED chain (`Object.setPrototypeOf(%ArrayIteratorPrototype%, {return(){}})`).
	if vm.iterReturnDefined {
		return false
	}
	for o := vm.readU32(iterProto, value.ObjProtoOff); o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if o != iteratorProto && o != objectProto {
			return false // reparented onto something unvetted — close the loop the slow way
		}
	}
	return true
}

// forOfAnchorOfArrayProto is the realm anchors whose %Array.prototype% is proto, nil for none.
func (vm *VM) forOfAnchorOfArrayProto(proto uint32) *forOfAnchor {
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; an.arrayProto == proto && proto != 0 {
			return an
		}
	}
	return nil
}

// iterBindStep performs one IteratorBindingInitialization step for an array pattern: if the iterator
// is already done it yields undefined without touching it; otherwise it calls the record's captured
// [[NextMethod]] and reads the result, reporting done so the caller stops stepping. Used by
// OpIterStep, whose `next` operand is the iterator register's neighbour (see OpGetIterator C&2).
func (vm *VM) iterBindStep(iter, next value.Value, done bool) (val value.Value, nowDone bool, err error) {
	return vm.iterBindStepAt(iter, next, done, errSite{})
}

// iterBindStepAt is iterBindStep for the step at s (see iterNextAt).
func (vm *VM) iterBindStepAt(iter, next value.Value, done bool, s errSite) (val value.Value, nowDone bool, err error) {
	if done {
		return value.Undefined, true, nil
	}
	if v, done, ok := vm.builtinIterStep(iter, next); ok {
		return v, done, nil
	}
	res, err := vm.iterNextAt(iter, next, s)
	if err != nil {
		return value.Undefined, true, err
	}
	d, err := vm.getMemberRef(res.Ref(), vm.doneKeyRef())
	if err != nil {
		return value.Undefined, true, err
	}
	if vm.toBoolean(d) {
		return value.Undefined, true, nil
	}
	v, err := vm.getMemberRef(res.Ref(), vm.valueKeyRef())
	if err != nil {
		return value.Undefined, false, err
	}
	return v, false, nil
}

// iterToArray drains the rest of an array pattern's iterator into a fresh array (`[a, ...r]`). Used
// by OpIterToArray; the iterator is exhausted afterward (the caller marks its done flag true).
// The values land with CreateDataPropertyOrThrow (listAppend): BindingRestElement step 3.f.ii is a
// CreateDataPropertyOrThrow on the fresh array, so an index accessor inherited from a poisoned
// Array.prototype must not intercept the drain (with [[Set]] it silently swallowed every value from
// the poisoned index on, truncating the rest array). Each step runs next(), JS that can collect, while
// the array is only in a Go local: it is held in closeRoots, with the iterator record, for the drain.
func (vm *VM) iterToArray(iter, next value.Value, done bool, s errSite) (value.Value, error) {
	arr, err := vm.newArray(0)
	if err != nil {
		return value.Undefined, err
	}
	defer vm.releaseRoots(vm.holdRoots(arr, iter, next))
	for !done {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		v, d, serr := vm.iterBindStepAt(iter, next, false, s)
		if serr != nil {
			return value.Undefined, serr
		}
		if d {
			break
		}
		if aerr := vm.listAppendFast(arr, v); aerr != nil {
			return value.Undefined, aerr
		}
	}
	return arr, nil
}

// iterClose is a non-abrupt IteratorClose: when an array pattern finishes binding without exhausting
// the iterator, call its return() (if any) and discard the result. Used by OpIterClose.
// iterCloseThrowCompletion is IteratorClose(iteratorRecord, ThrowCompletion(v)): the form whose
// completion is ALREADY abrupt. Step 4 — "If completion is a throw completion, return ? completion" —
// runs before both the innerResult-is-a-throw check (step 5) and the result-must-be-an-Object check
// (step 6), so EVERYTHING return() produces is discarded: a throwing `return` getter, a throwing
// return(), and (the common case in the wild) a return() that returns undefined. Only the original
// throw propagates. An engine fault is not a JS completion and still comes back.
func (vm *VM) iterCloseThrowCompletion(iter value.Value) error {
	err := vm.iterClose(iter)
	if _, isThrow := err.(*ThrownError); isThrow {
		return nil
	}
	return err
}

// closeElidedArrayIterator is IteratorClose for a for-of whose array iterator the compiler's indexed
// fast path never created. The fast path skips IteratorClose because its entry guard proved no `return`
// was reachable from an Array iterator; the spec looks `return` up at CLOSE time, though, and the body
// can define one afterwards (on %ArrayIteratorPrototype%, %IteratorPrototype% or Object.prototype). The
// sticky iterReturnDefined latch records exactly that, so this is free until it is set.
//
// When it is set, the iterator is materialized at [[ArrayLikeNextIndex]] = next -- the index a real one
// would hold after yielding the element being processed -- so a return() that calls this.next() sees
// the right element. It is rooted for the close: return() runs user JS, which can collect.
func (vm *VM) closeElidedArrayIterator(src value.Value, next uint32, throwCompletion bool) error {
	if !vm.iterReturnDefined || !src.IsObjectLike() {
		return nil
	}
	vm.closeRoots = append(vm.closeRoots, src)
	defer func() { vm.closeRoots = vm.closeRoots[:len(vm.closeRoots)-1] }()
	iter, err := vm.newArrayIterator(src, arrayIterValues)
	if err != nil {
		return err
	}
	vm.closeRoots[len(vm.closeRoots)-1] = iter // the iterator holds src in a private slot, so it roots it
	if idxBox, ok := vm.privateEntry(iter.Ref(), vm.mustKey(arrayIterIndexKey)); ok {
		vm.writeBox(idxBox, value.Number(float64(next)))
	}
	if throwCompletion {
		return vm.iterCloseThrowCompletion(iter)
	}
	return vm.iterClose(iter)
}

func (vm *VM) iterClose(iter value.Value) error {
	if !iter.IsObjectLike() {
		return nil
	}
	ret, err := vm.getMember(iter.Ref(), "return")
	if err != nil {
		return err
	}
	if ret == value.Undefined || ret == value.Null {
		return nil // GetMethod: a nullish return() → nothing to close
	}
	if !ret.IsFunction() {
		return vm.notCallableNextError(ret, errSite{}) // GetMethod: present but not callable
	}
	res, err := vm.Call(ret, iter, nil)
	if err != nil {
		return err
	}
	if !res.IsObjectLike() {
		return vm.iterResultError(res)
	}
	return nil
}

// asyncCloseCall is the synchronous half of AsyncIteratorClose (for-await): GetMethod(iter, "return")
// — which invokes a `return` getter — then, if the method is present and callable, Call(return, iter)
// and return the result for the caller to AWAIT. skip=true means a nullish return method (no call,
// nothing to await). A present-but-non-callable return is a TypeError; a throwing getter or return()
// propagates. (The post-await "result must be an object" check is left to a later refinement.)
func (vm *VM) asyncCloseCall(iter value.Value) (result value.Value, skip bool, err error) {
	if !iter.IsObjectLike() {
		return value.Undefined, true, nil
	}
	ret, err := vm.getMember(iter.Ref(), "return")
	if err != nil {
		return value.Undefined, false, err
	}
	if ret == value.Undefined || ret == value.Null {
		return value.Undefined, true, nil // GetMethod: a nullish return() → nothing to close
	}
	if !ret.IsFunction() {
		return value.Undefined, false, vm.notCallableNextError(ret, errSite{})
	}
	res, cerr := vm.Call(ret, iter, nil)
	if cerr != nil {
		return value.Undefined, false, cerr
	}
	return res, false, nil
}

// newArrayIterator builds an array iterator over arr: an ordinary object (proto =
// %ArrayIteratorPrototype%) carrying the array, a zero cursor, and the iteration kind
// (values/keys/entries) in private slots, in a cell sized for the three.
func (vm *VM) newArrayIterator(arr value.Value, kind int) (value.Value, error) {
	obj, err := vm.newObjectCap(3)
	if err != nil {
		return value.Undefined, err
	}
	if vm.arrayIterProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayIterProto)
	}
	ak, err := vm.internPropKey(arrayIterArrayKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), ak, arr); err != nil {
		return value.Undefined, err
	}
	ik, err := vm.internPropKey(arrayIterIndexKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), ik, value.Number(0)); err != nil {
		return value.Undefined, err
	}
	kk, err := vm.internPropKey(arrayIterKindKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), kk, value.Number(float64(kind))); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// arrayIteratorNext is %ArrayIteratorPrototype%.next: return the element at the cursor and advance,
// or { value: undefined, done: true } once the cursor reaches the (re-read) length.
func arrayIteratorNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("Array Iterator.prototype.next", this)
	}
	ak := vm.mustKey(arrayIterArrayKey)
	ik := vm.mustKey(arrayIterIndexKey)
	arrBox, ok := vm.privateEntry(this.Ref(), ak)
	idxBox, ok2 := vm.privateEntry(this.Ref(), ik)
	if !ok || !ok2 {
		// The receiver lacks the [[IteratedArrayLike]]/[[ArrayLikeNextIndex]] slots — it is not a genuine
		// Array Iterator (e.g. Object.create(%ArrayIteratorPrototype%)). Spec: throw a TypeError.
		return value.Undefined, vm.incompatibleReceiver("Array Iterator.prototype.next", this)
	}
	arr := vm.readBox(arrBox)
	idx := uint32(vm.readBox(idxBox).Number())
	if !arr.IsObjectLike() {
		vm.writeBox(arrBox, value.Undefined)
		return vm.iterResult(value.Undefined, true)
	}
	if ta := vm.typedArrayParts(arr.Ref()); ta != 0 {
		return vm.typedArrayIterStep(this, ta, idx, idxBox, arrBox)
	}
	kind := arrayIterValues
	if kindBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(arrayIterKindKey)); ok {
		kind = int(vm.readBox(kindBox).Number())
	}
	// A present dense element reads its store directly; a hole / accessor at idx, or an index past the
	// dense store (the array's logical length may exceed it via a named property), falls through to the
	// generic CreateArrayIterator path: ToLength(Get(O, "length")) then Get(O, idx) — so a named or
	// inherited accessor at the index fires (per spec the iterator uses [[Get]], not a raw store read).
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		if idx < vm.readU32(elems, value.ElemLengthOff) && idx < vm.readU32(elems, value.ElemCapOff) {
			if s := vm.rawSlot(elems, idx); !s.IsMissing() && !s.IsElemDesc() {
				vm.writeBox(idxBox, value.Number(float64(idx+1)))
				switch kind {
				case arrayIterKeys:
					return vm.iterResult(value.Number(float64(idx)), false)
				case arrayIterEntries:
					pair, err := vm.valueArray([]value.Value{value.Number(float64(idx)), s})
					if err != nil {
						return value.Undefined, err
					}
					return vm.iterResult(pair, false)
				default:
					return vm.iterResult(s, false)
				}
			}
		}
	}
	length, err := vm.lengthOfArrayLike(arr) // ToLength(Get(O, "length"))
	if err != nil {
		return value.Undefined, err
	}
	if int64(idx) >= length {
		vm.writeBox(arrBox, value.Undefined)
		return vm.iterResult(value.Undefined, true)
	}
	vm.writeBox(idxBox, value.Number(float64(idx+1)))
	if kind == arrayIterKeys {
		return vm.iterResult(value.Number(float64(idx)), false)
	}
	elem, err := vm.getMember(arr.Ref(), strconv.FormatUint(uint64(idx), 10))
	if err != nil {
		return value.Undefined, err
	}
	if kind == arrayIterEntries {
		pair, perr := vm.valueArray([]value.Value{value.Number(float64(idx)), elem})
		if perr != nil {
			return value.Undefined, perr
		}
		return vm.iterResult(pair, false)
	}
	return vm.iterResult(elem, false)
}

// newStringIterator builds a string iterator over str (a primitive string value): an ordinary object
// (proto = %StringIteratorPrototype%) carrying the string and a zero code-point cursor in private slots.
func (vm *VM) newStringIterator(str value.Value) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.stringIterProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.stringIterProto)
	}
	sk, err := vm.internPropKey(stringIterStringKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), sk, str); err != nil {
		return value.Undefined, err
	}
	ik, err := vm.internPropKey(stringIterIndexKey)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(obj.Ref(), ik, value.Number(0)); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// stringIteratorNext is %StringIteratorPrototype%.next: yield the next CODE POINT of the string as a
// one-character string and advance, or { value: undefined, done: true } at the end. Code points (not
// UTF-16 units) — an astral character iterates as a single step, matching `[...str]` / `for (c of str)`.
// The position is a byte offset into the string's WTF-8, so a step reads one code point and not the
// whole string.
func stringIteratorNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("String Iterator.prototype.next", this)
	}
	sk := vm.mustKey(stringIterStringKey)
	ik := vm.mustKey(stringIterIndexKey)
	strBox, ok := vm.privateEntry(this.Ref(), sk)
	idxBox, ok2 := vm.privateEntry(this.Ref(), ik)
	if !ok || !ok2 { // `this` lacks the String Iterator internal slots (own, not inherited) → TypeError
		return value.Undefined, vm.incompatibleReceiver("String Iterator.prototype.next", this)
	}
	flat, err := vm.flattenStr(vm.readBox(strBox).Ref())
	if err != nil {
		return value.Undefined, err
	}
	size := int(vm.readU32(flat, 0))
	off := int(vm.readBox(idxBox).Number())
	if off >= size {
		return vm.iterResult(value.Undefined, true)
	}
	// One code point. A string is canonical WTF-8 (AllocString): a surrogate pair is one 4-byte form,
	// a 3-byte surrogate a lone one.
	body := vm.mem.Body(flat)[mem.StringHeaderSize+off : mem.StringHeaderSize+size]
	head := string(body[:min(len(body), 4)])
	r, n := wtf8.DecodeRuneInString(head)
	ch := head[:n]
	if r == utf8.RuneError && n == 1 { // a stray byte, as a range over a Go string reads it
		ch = "\uFFFD"
	}
	sv, err := vm.AllocString(ch)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeBox(idxBox, value.Number(float64(off+n)))
	return vm.iterResult(sv, false)
}

// hostStringValues is String.prototype[@@iterator]: a string iterator over ToString(this).
func hostStringValues(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if this == value.Null || this == value.Undefined {
		return value.Undefined, vm.throwType("String.prototype[Symbol.iterator] called on null or undefined")
	}
	s, err := vm.toStringInline(this)
	if err != nil {
		return value.Undefined, err
	}
	sv, err := vm.AllocString(s)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newStringIterator(sv)
}
