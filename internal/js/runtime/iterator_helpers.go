package runtime

// Iterator Helpers (ES2025) — the global `Iterator` constructor, %Iterator.prototype% with the
// lazy (map/filter/take/drop/flatMap) and eager (reduce/toArray/forEach/some/every/find) methods,
// and Iterator.from. A lazy helper's result is an ordinary object (proto = %IteratorHelperPrototype%)
// holding its underlying iterator, the cached next method, its callback, and a cursor in PropPrivate
// slots — the same no-new-cell idiom array/string iterators use, so the GC traces it like any object.
// All built-in iterator prototypes (array/string/map/set/regexp-string/generator) are reparented onto
// %Iterator.prototype% so e.g. `[1,2,3].values().map(x => x*2)` resolves .map.
//
// GetIteratorDirect caches the underlying's `next` method ONCE (the spec requirement a `get next`
// accessor relies on); the per-step engine calls that cached method, it never re-reads `.next`.

import (
	"math"

	"github.com/samyfodil/warp/internal/value"
)

// Private slot keys for an Iterator Helper object and the Iterator.from wrapper (unforgeable, never
// enumerated — they ride the same PropPrivate machinery class private fields use).
const (
	iterHelperUnderlyingKey = "\x00IteratorHelper.underlying"
	iterHelperNextKey       = "\x00IteratorHelper.next" // the cached next method (GetIteratorDirect)
	iterHelperKindKey       = "\x00IteratorHelper.kind"
	iterHelperFuncKey       = "\x00IteratorHelper.func"
	iterHelperCounterKey    = "\x00IteratorHelper.counter" // map/filter/flatMap: index; take/drop: remaining
	iterHelperDoneKey       = "\x00IteratorHelper.done"
	iterHelperInnerKey      = "\x00IteratorHelper.inner"     // flatMap: current inner iterator, or undefined
	iterHelperInnerNextKey  = "\x00IteratorHelper.innerNext" // flatMap: the inner's cached next method
	iterHelperRunningKey    = "\x00IteratorHelper.running"   // re-entrancy guard ("generator is already running")
	iterHelperStartedKey    = "\x00IteratorHelper.started"   // next() has run ≥ once (suspended-yield vs suspended-start)
	iterWrapUnderlyingKey   = "\x00WrapForValidIterator.underlying"
	iterWrapNextKey         = "\x00WrapForValidIterator.next"
)

// Lazy-helper kinds, stored in the kind private slot.
const (
	iterHelperMap = iota
	iterHelperFilter
	iterHelperTake
	iterHelperDrop
	iterHelperFlatMap
	iterHelperConcat // Iterator.concat: underlying slot = sources array, func slot = @@iterator methods array
	iterHelperZip    // Iterator.zip/zipKeyed: zip* private slots hold the per-iterator state
)

// installIteratorHelpers builds %Iterator.prototype% + %IteratorHelperPrototype%, the `Iterator`
// global, and reparents every built-in iterator prototype onto %Iterator.prototype%. Called from
// InstallBuiltins after Symbol/Map/Set/TypedArray/RegExp so all iterator prototypes and the
// well-known symbols already exist.
func (vm *VM) installIteratorHelpers() error {
	for _, k := range []string{
		iterHelperUnderlyingKey, iterHelperNextKey, iterHelperKindKey, iterHelperFuncKey,
		iterHelperCounterKey, iterHelperDoneKey, iterHelperInnerKey, iterHelperInnerNextKey, iterHelperRunningKey,
		iterHelperStartedKey,
		iterWrapUnderlyingKey, iterWrapNextKey,
		zipItersKey, zipNextsKey, zipModeKey, zipPaddingKey, zipKeysKey,
	} {
		if _, err := vm.internPropKey(k); err != nil {
			return err
		}
	}

	// %Iterator.prototype% — the shared root. [[Prototype]] = Object.prototype (newObject default).
	iterProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.iteratorProto = iterProto.Ref()
	if err := vm.defineMethods(iterProto, map[string]HostFunc{
		"map": hostIterMap, "filter": hostIterFilter, "take": hostIterTake, "drop": hostIterDrop,
		"flatMap": hostIterFlatMap, "reduce": hostIterReduce, "toArray": hostIterToArray,
		"forEach": hostIterForEach, "some": hostIterSome, "every": hostIterEvery, "find": hostIterFind,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(iterProto.Ref(), map[string]int{
		"map": 1, "filter": 1, "take": 1, "drop": 1, "flatMap": 1, "reduce": 1, "toArray": 0,
		"forEach": 1, "some": 1, "every": 1, "find": 1,
	}); err != nil {
		return err
	}

	// %IteratorHelperPrototype% — proto = %Iterator.prototype% (so a helper inherits map/filter/…).
	helperProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.writeU32(helperProto.Ref(), value.ObjProtoOff, vm.iteratorProto)
	vm.shapeDemote(helperProto.Ref())
	vm.iterHelperProto = helperProto.Ref()
	if err := vm.defineMethods(helperProto, map[string]HostFunc{
		"next": hostIterHelperNext, "return": hostIterHelperReturn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(helperProto.Ref(), map[string]int{"next": 0, "return": 0}); err != nil {
		return err
	}
	if vm.symToStringTag != 0 {
		if err := vm.setToStringTag(helperProto.Ref(), "Iterator Helper"); err != nil {
			return err
		}
	}

	// %WrapForValidIteratorPrototype% — proto = %Iterator.prototype%; the prototype of the wrapper
	// Iterator.from returns for an iterator that isn't already an %Iterator% instance.
	wrapProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.writeU32(wrapProto.Ref(), value.ObjProtoOff, vm.iteratorProto)
	vm.shapeDemote(wrapProto.Ref())
	vm.wrapForValidIterProto = wrapProto.Ref()
	if err := vm.defineMethods(wrapProto, map[string]HostFunc{
		"next": hostIterWrapNext, "return": hostIterWrapReturn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(wrapProto.Ref(), map[string]int{"next": 0, "return": 0}); err != nil {
		return err
	}

	// Reparent every built-in iterator prototype onto %Iterator.prototype% (so their products carry
	// the helper methods). Generators inherit through %GeneratorPrototype% → %Iterator.prototype%.
	for _, p := range []uint32{
		vm.arrayIterProto, vm.stringIterProto, vm.regexpStringIterProto, vm.generatorProto,
		vm.mapIterProto, vm.setIterProto,
	} {
		if p != 0 {
			vm.writeU32(p, value.ObjProtoOff, vm.iteratorProto)
			vm.shapeDemote(p)
		}
	}

	// The `Iterator` global (abstract: direct construction throws; subclassing is allowed).
	ctor, err := vm.installCtor("Iterator", iterProto, hostIteratorCtor, map[string]HostFunc{
		"from": hostIteratorFrom, "concat": hostIteratorConcat,
		"zip": hostIteratorZip, "zipKeyed": hostIteratorZipKeyed,
	})
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(ctor.Ref(), 0); err != nil { // Iterator.length === 0
		return err
	}
	if err := vm.setMethodLengths(ctor.Ref(), map[string]int{"from": 1, "concat": 0, "zip": 1, "zipKeyed": 1}); err != nil {
		return err
	}
	vm.iteratorCtor = ctor.Ref()

	// Iterator.prototype.constructor is an ACCESSOR, not the data property installCtor left: the getter
	// returns %Iterator%, the setter follows SetterThatIgnoresPrototypeProperties (so a write on the
	// home object throws, and elsewhere defines/sets an own property). { get, set, e:false, c:true }.
	{
		getter, gerr := vm.DefineHostFunc(iteratorPrototypeGetConstructorFn)
		if gerr != nil {
			return gerr
		}
		vm.markNonConstructor(getter)
		if err := vm.setFuncName(getter.Ref(), "get constructor"); err != nil {
			return err
		}
		setter, serr := vm.DefineHostFunc(hostIterConstructorSet)
		if serr != nil {
			return serr
		}
		vm.markNonConstructor(setter)
		if err := vm.setFuncName(setter.Ref(), "set constructor"); err != nil {
			return err
		}
		if err := vm.defineAccessor(vm.iteratorProto, vm.mustKey("constructor"), getter, setter, value.PropConfigurable); err != nil {
			return err
		}
	}

	// @@iterator (returns this) and @@toStringTag (accessor → "Iterator") on %Iterator.prototype%.
	if vm.symIterator != 0 {
		fn, ferr := vm.DefineHostFunc(iteratorPrototypeIteratorFn)
		if ferr != nil {
			return ferr
		}
		vm.markNonConstructor(fn)
		if err := vm.setFuncName(fn.Ref(), "[Symbol.iterator]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
			return err
		}
		if err := vm.defineOwnProp(vm.iteratorProto, vm.symIterator, fn, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	// @@dispose (Explicit Resource Management): close the iterator (call its return method if present).
	if vm.symDispose != 0 {
		fn, ferr := vm.DefineHostFunc(hostIterDispose)
		if ferr != nil {
			return ferr
		}
		vm.markNonConstructor(fn)
		if err := vm.setFuncName(fn.Ref(), "[Symbol.dispose]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
			return err
		}
		if err := vm.defineOwnProp(vm.iteratorProto, vm.symDispose, fn, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	if vm.symToStringTag != 0 {
		getter, gerr := vm.DefineHostFunc(iteratorPrototypeGetToStringTagFn)
		if gerr != nil {
			return gerr
		}
		vm.markNonConstructor(getter)
		if err := vm.setFuncName(getter.Ref(), "get [Symbol.toStringTag]"); err != nil {
			return err
		}
		setter, serr := vm.DefineHostFunc(hostIterToStringTagSet)
		if serr != nil {
			return serr
		}
		vm.markNonConstructor(setter)
		if err := vm.setFuncName(setter.Ref(), "set [Symbol.toStringTag]"); err != nil {
			return err
		}
		if err := vm.defineAccessor(vm.iteratorProto, vm.symToStringTag, getter, setter, value.PropConfigurable); err != nil {
			return err
		}
	}
	return nil
}

// hostIteratorCtor is the abstract `Iterator` constructor: throws when constructed directly
// (NewTarget === %Iterator% ⇒ the fresh `this` inherits %Iterator.prototype% directly) or called
// without new; a subclass instance (proto ≠ %Iterator.prototype%) passes through untouched.
// hostIterDispose is %Iterator.prototype%[@@dispose]: close the iterator — call its `return` method
// (GetMethod, so undefined/null is a no-op) — and return undefined.
func hostIterDispose(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.nullishNameError(this, "return", false)
	}
	ret, err := vm.getMemberValue(this, vm.mustKey("return"))
	if err != nil {
		return value.Undefined, err
	}
	if ret == value.Undefined || ret == value.Null {
		return value.Undefined, nil
	}
	if !ret.IsFunction() {
		return value.Undefined, vm.throwType("Iterator.prototype[Symbol.dispose]: return is not callable")
	}
	if _, err := vm.Call(ret, this, nil); err != nil {
		return value.Undefined, err
	}
	return value.Undefined, nil
}

// hostAsyncIterDisposeUnwrap is the `unwrap` abstract closure of step 6e: it discards `return`'s
// settled result so the disposal promise fulfills with undefined. Length 1, anonymous, per spec
// step 6f (CreateBuiltinFunction(unwrap, 1, "", « »)). Never reachable from user code — it exists
// only as the fulfillment handler of the internal PerformPromiseThen in step 6g.
func hostAsyncIterDisposeUnwrap(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, nil
}

// hostAsyncIterDispose is %AsyncIteratorPrototype%[@@asyncDispose] (Explicit Resource Management):
// close the async iterator by calling its `return` method, and report completion as a promise for
// undefined. Per the spec, every abrupt completion from step 3 onwards is routed to the capability's
// reject (IfAbruptRejectPromise) — so this method never throws synchronously once the capability
// exists, and `await using` observes a rejected promise instead.
//
//	%AsyncIteratorPrototype% [ @@asyncDispose ] ( )
//	1. Let O be the this value.
//	2. Let promiseCapability be ! NewPromiseCapability(%Promise%).
//	3. Let return be Completion(GetMethod(O, "return")).
//	4. IfAbruptRejectPromise(return, promiseCapability).
//	5. If return is undefined, perform ! Call(promiseCapability.[[Resolve]], undefined, « undefined »).
//	6. Else, call it, PromiseResolve(%Promise%, result), and PerformPromiseThen(resultWrapper,
//	   unwrap, undefined, promiseCapability).
//	7. Return promiseCapability.[[Promise]].
func hostAsyncIterDispose(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cap, err := vm.newPromiseCapability(vm.promiseCtor) // step 2
	if err != nil {
		return value.Undefined, err
	}
	// IfAbruptRejectPromise: a JS throw settles the capability and the method returns its promise;
	// an engine fault (not a *ThrownError) still propagates as one.
	abrupt := func(e error) (value.Value, error) {
		te, ok := e.(*ThrownError)
		if !ok {
			return value.Undefined, e
		}
		if _, cerr := vm.call1(cap.reject, value.Undefined, te.Value); cerr != nil {
			return value.Undefined, cerr
		}
		return cap.promise, nil
	}
	// step 3: GetMethod(O, "return") — GetV (so a nullish O is a TypeError and a primitive reads
	// through its wrapper), nullish → undefined, non-callable → TypeError.
	ret, err := vm.getMemberValue(this, vm.mustKey("return"))
	if err != nil {
		return abrupt(err) // step 4
	}
	if ret == value.Null {
		ret = value.Undefined
	}
	if ret != value.Undefined && !ret.IsFunction() {
		return abrupt(vm.throwType("[Symbol.asyncDispose]: return is not callable"))
	}
	if ret == value.Undefined { // step 5
		if _, err := vm.call1(cap.resolve, value.Undefined, value.Undefined); err != nil {
			return value.Undefined, err
		}
		return cap.promise, nil
	}
	result, err := vm.call1(ret, this, value.Undefined) // step 6a
	if err != nil {
		return abrupt(err) // step 6b
	}
	wrapper, err := vm.promiseResolve(vm.promiseCtor, result) // step 6c
	if err != nil {
		return abrupt(err) // step 6d
	}
	wrapCell := vm.promiseCellOf(wrapper)
	if wrapCell == 0 { // PromiseResolve(%Promise%, x) always yields a native promise
		return abrupt(vm.throwType("[Symbol.asyncDispose]: PromiseResolve did not return a promise"))
	}
	// steps 6e-6g: PerformPromiseThen(resultWrapper, unwrap, undefined, promiseCapability). With no
	// onRejected the rejection passes straight through to promiseCapability.[[Reject]].
	react, err := vm.newReaction(value.ReactNormal, wrapCell, 0, 0, vm.asyncIterDisposeUnwrapFn, value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.setReactionCapability(react, cap.resolve, cap.reject); err != nil {
		return value.Undefined, err
	}
	vm.addReaction(wrapCell, react)
	return cap.promise, nil // step 7
}

func hostIteratorCtor(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("Iterator"); err != nil {
		return value.Undefined, err
	}
	if !this.IsObjectLike() || vm.readU32(this.Ref(), value.ObjProtoOff) == vm.iteratorProto {
		return value.Undefined, vm.throwType("Abstract class Iterator not directly constructable")
	}
	return value.Undefined, nil
}

func hostIterToStringTagGet(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return vm.AllocString("Iterator")
}

func hostIterConstructorGet(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return vm.refValue(vm.iteratorCtor), nil // %Iterator%
}

// hostIterToStringTagSet / hostIterConstructorSet are SetterThatIgnoresPrototypeProperties over
// %Iterator.prototype% (the "home" object) for @@toStringTag and "constructor" respectively.
func hostIterToStringTagSet(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return value.Undefined, vm.setterIgnoringPrototype(this, vm.symToStringTag, arg(args, 0), "set Iterator.prototype[Symbol.toStringTag]")
}

func hostIterConstructorSet(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return value.Undefined, vm.setterIgnoringPrototype(this, vm.mustKey("constructor"), arg(args, 0), "set Iterator.prototype.constructor")
}

// setterIgnoringPrototype is SetterThatIgnoresPrototypeProperties(this, %Iterator.prototype%, key, v):
// a write on a non-object or on the home object itself throws (emulating a non-writable data property
// on the prototype in strict mode); otherwise it CreateDataProperty's the key when this lacks its own,
// else Set's it. method names the setter in the TypeError.
func (vm *VM) setterIgnoringPrototype(this value.Value, keyRef uint32, v value.Value, method string) error {
	if !this.IsObjectLike() {
		return vm.throwType(method + " called on non-object")
	}
	if this.Ref() == vm.iteratorProto {
		return vm.readOnlyError(this, keyRef)
	}
	if _, _, _, found := vm.ownEntry(this.Ref(), keyRef); !found { // ? CreateDataPropertyOrThrow(this, key, v)
		_, err := vm.createDataProperty(this.Ref(), keyRef, vm.keyIndexName(keyRef), v)
		return err
	}
	return vm.setProp(this.Ref(), keyRef, v) // ? Set(this, key, v, true)
}

// getIteratorDirect implements GetIteratorDirect(this): require an Object and read its `next` method
// ONCE (a `get next` accessor runs exactly here). Returns the cached next method.
func (vm *VM) getIteratorDirect(this value.Value, what string) (next value.Value, err error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType(what + " called on non-object")
	}
	return vm.getMemberRef(this.Ref(), vm.nextKeyRef())
}

// getIteratorDirectClose validates the callback first (a non-callable callback best-effort closes the
// underlying iterator — IteratorClose with a throw completion — before raising the TypeError, matching
// the "argument validation failure closes underlying" tests), THEN does GetIteratorDirect. The order
// matters: validation happens before `.next` is read.
func (vm *VM) getIteratorDirectClose(this, cb value.Value, what string) (next value.Value, err error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType(what + " called on non-object")
	}
	if !cb.IsFunction() {
		vm.iterClose(this) // close completion discarded; the TypeError wins (spec IteratorClose)
		if what == "Iterator.prototype.flatMap" {
			return value.Undefined, vm.throwType(what + " is not a function") // sic: V8 names the method
		}
		return value.Undefined, vm.notCallableError(cb, errSite{})
	}
	return vm.getMemberRef(this.Ref(), vm.nextKeyRef())
}

// newIteratorHelper builds a lazy helper object (proto = %IteratorHelperPrototype%) over `underlying`,
// caching its next method so the step engine never re-reads `.next`.
func (vm *VM) newIteratorHelper(underlying, next value.Value, kind int, fn value.Value, counter float64) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.iterHelperProto)
	slots := []struct {
		key string
		v   value.Value
	}{
		{iterHelperUnderlyingKey, underlying},
		{iterHelperNextKey, next},
		{iterHelperKindKey, value.Number(float64(kind))},
		{iterHelperFuncKey, fn},
		{iterHelperCounterKey, value.Number(counter)},
		{iterHelperDoneKey, value.False},
		{iterHelperInnerKey, value.Undefined},
		{iterHelperInnerNextKey, value.Undefined},
		{iterHelperRunningKey, value.False},
		{iterHelperStartedKey, value.False},
	}
	for _, s := range slots {
		if err := vm.addPrivate(obj.Ref(), vm.mustKey(s.key), s.v); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// --- lazy helpers -----------------------------------------------------------------------------

func hostIterMap(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), "Iterator.prototype.map")
	if err != nil {
		return value.Undefined, err
	}
	return vm.newIteratorHelper(this, next, iterHelperMap, arg(args, 0), 0)
}

func hostIterFilter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), "Iterator.prototype.filter")
	if err != nil {
		return value.Undefined, err
	}
	return vm.newIteratorHelper(this, next, iterHelperFilter, arg(args, 0), 0)
}

func hostIterFlatMap(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), "Iterator.prototype.flatMap")
	if err != nil {
		return value.Undefined, err
	}
	return vm.newIteratorHelper(this, next, iterHelperFlatMap, arg(args, 0), 0)
}

// hostIterTake / hostIterDrop: the limit is ToIntegerOrInfinity; NaN or a negative value is a
// RangeError (the iterator is closed first). The remaining count rides the counter slot.
func hostIterTake(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.iterTakeDrop(this, args, iterHelperTake, "Iterator.prototype.take")
}

func hostIterDrop(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.iterTakeDrop(this, args, iterHelperDrop, "Iterator.prototype.drop")
}

func (vm *VM) iterTakeDrop(this value.Value, args []value.Value, kind int, what string) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType(what + " called on non-object")
	}
	n, err := vm.toNumberErr(arg(args, 0)) // ToNumber + validation precede GetIteratorDirect (current spec order)
	if err != nil {
		vm.iterClose(this) // IfAbruptCloseIterator: a throwing ToNumber (e.g. valueOf) still closes O
		return value.Undefined, err
	}
	limit, ok := integerLimit(n)
	if !ok {
		vm.iterClose(this)
		return value.Undefined, vm.throwRange(vm.NoSideEffectsToString(arg(args, 0)) + " must be positive")
	}
	next, err := vm.getIteratorDirect(this, what)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newIteratorHelper(this, next, kind, value.Undefined, limit)
}

// integerLimit applies ToIntegerOrInfinity then the take/drop range check: NaN is a RangeError, the
// integer is truncated toward zero FIRST (so -0.5 → 0 is allowed, not rejected), a negative result is a
// RangeError, and +Infinity is allowed (the step loop never decrements past it).
func integerLimit(n float64) (float64, bool) {
	if n != n { // NaN → RangeError
		return 0, false
	}
	if !math.IsInf(n, 0) {
		n = math.Trunc(n) // ToIntegerOrInfinity: truncate toward zero (−0.5 → −0 → 0)
	}
	if n < 0 { // negative → RangeError
		return 0, false
	}
	return n, true
}

// hostIterHelperNext is %IteratorHelperPrototype%.next — the lazy engine, dispatching on the kind slot.
func hostIterHelperNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("Iterator Helper.prototype.next", this)
	}
	doneBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperDoneKey))
	if !ok {
		return value.Undefined, vm.incompatibleReceiver("Iterator Helper.prototype.next", this)
	}
	// Re-entrancy guard FIRST (GeneratorValidate: the "executing" check precedes the "completed" check):
	// calling next() while a step is already executing — e.g. a map callback, or an underlying return()
	// run during a .return() close, that calls the helper's own next — throws like a running generator.
	if runBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperRunningKey)); ok {
		if vm.toBoolean(vm.readBox(runBox)) {
			return value.Undefined, vm.throwType("Generator is already running")
		}
		vm.writeBox(runBox, value.True)
		defer vm.writeBox(runBox, value.False)
	}
	if vm.toBoolean(vm.readBox(doneBox)) {
		return vm.iterResult(value.Undefined, true)
	}
	if startBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperStartedKey)); ok {
		vm.writeBox(startBox, value.True) // suspended-start → suspended-yield: the generator has now run
	}
	und := vm.readBox(vm.mustEntry(this.Ref(), iterHelperUnderlyingKey))
	next := vm.readBox(vm.mustEntry(this.Ref(), iterHelperNextKey))
	kind := int(vm.readBox(vm.mustEntry(this.Ref(), iterHelperKindKey)).Number())
	fn := vm.readBox(vm.mustEntry(this.Ref(), iterHelperFuncKey))
	counterBox := vm.mustEntry(this.Ref(), iterHelperCounterKey)

	finish := func() (value.Value, error) {
		vm.writeBox(doneBox, value.True)
		return vm.iterResult(value.Undefined, true)
	}
	// closeAbrupt marks this helper done, closes the underlying iterator, then returns err.
	closeAbrupt := func(err error) (value.Value, error) {
		vm.writeBox(doneBox, value.True)
		vm.iterClose(und)
		return value.Undefined, err
	}

	switch kind {
	case iterHelperZip:
		return vm.zipStep(this, doneBox)
	case iterHelperMap:
		v, d, err := vm.stepWith(und, next)
		if err != nil {
			return closeAbrupt(err)
		}
		if d {
			return finish()
		}
		idx := vm.readBox(counterBox).Number()
		vm.writeBox(counterBox, value.Number(idx+1))
		mapped, cerr := vm.call2(fn, value.Undefined, v, value.Number(idx))
		if cerr != nil {
			return closeAbrupt(cerr)
		}
		return vm.iterResult(mapped, false)

	case iterHelperFilter:
		for {
			v, d, err := vm.stepWith(und, next)
			if err != nil {
				return closeAbrupt(err)
			}
			if d {
				return finish()
			}
			idx := vm.readBox(counterBox).Number()
			vm.writeBox(counterBox, value.Number(idx+1))
			keep, cerr := vm.call2(fn, value.Undefined, v, value.Number(idx))
			if cerr != nil {
				return closeAbrupt(cerr)
			}
			if vm.toBoolean(keep) {
				return vm.iterResult(v, false)
			}
		}

	case iterHelperTake:
		remaining := vm.readBox(counterBox).Number()
		if remaining <= 0 {
			vm.writeBox(doneBox, value.True)
			if clErr := vm.iterClose(und); clErr != nil { // IteratorClose(NormalCompletion): a throwing return propagates
				return value.Undefined, clErr
			}
			return vm.iterResult(value.Undefined, true)
		}
		vm.writeBox(counterBox, value.Number(remaining-1))
		v, d, err := vm.stepWith(und, next)
		if err != nil {
			return closeAbrupt(err)
		}
		if d {
			return finish()
		}
		return vm.iterResult(v, false)

	case iterHelperDrop:
		remaining := vm.readBox(counterBox).Number()
		for remaining > 0 {
			_, d, err := vm.stepWith(und, next)
			if err != nil {
				return closeAbrupt(err)
			}
			if d {
				return finish()
			}
			remaining--
		}
		vm.writeBox(counterBox, value.Number(0))
		v, d, err := vm.stepWith(und, next)
		if err != nil {
			return closeAbrupt(err)
		}
		if d {
			return finish()
		}
		return vm.iterResult(v, false)

	case iterHelperFlatMap:
		innerBox := vm.mustEntry(this.Ref(), iterHelperInnerKey)
		innerNextBox := vm.mustEntry(this.Ref(), iterHelperInnerNextKey)
		for {
			inner := vm.readBox(innerBox)
			if inner.IsObjectLike() {
				v, d, err := vm.stepWith(inner, vm.readBox(innerNextBox))
				if err != nil {
					return closeAbrupt(err)
				}
				if !d {
					return vm.iterResult(v, false)
				}
				vm.writeBox(innerBox, value.Undefined) // inner exhausted; advance the outer
			}
			v, d, err := vm.stepWith(und, next)
			if err != nil {
				return closeAbrupt(err)
			}
			if d {
				return finish()
			}
			idx := vm.readBox(counterBox).Number()
			vm.writeBox(counterBox, value.Number(idx+1))
			mapped, cerr := vm.call2(fn, value.Undefined, v, value.Number(idx))
			if cerr != nil {
				return closeAbrupt(cerr)
			}
			it, itNext, ferr := vm.getIteratorFlattenable(mapped, false, "Iterator.prototype.flatMap")
			if ferr != nil {
				return closeAbrupt(ferr)
			}
			vm.writeBox(innerBox, it)
			vm.writeBox(innerNextBox, itNext)
		}

	case iterHelperConcat:
		// underlying slot = sources array, func slot = matching @@iterator methods array (both captured
		// at Iterator.concat() time). Iterate each source's iterator in sequence.
		innerBox := vm.mustEntry(this.Ref(), iterHelperInnerKey)
		innerNextBox := vm.mustEntry(this.Ref(), iterHelperInnerNextKey)
		sources, methods := und, fn
		closeInner := func(err error) (value.Value, error) {
			vm.writeBox(doneBox, value.True)
			if inner := vm.readBox(innerBox); inner.IsObjectLike() {
				vm.iterClose(inner)
			}
			return value.Undefined, err
		}
		n, lerr := vm.getMember(sources.Ref(), "length")
		if lerr != nil {
			return closeInner(lerr)
		}
		srcLen := vm.toNumber(n)
		for {
			if inner := vm.readBox(innerBox); inner.IsObjectLike() {
				v, d, err := vm.stepWith(inner, vm.readBox(innerNextBox))
				if err != nil {
					return closeInner(err)
				}
				if !d {
					return vm.iterResult(v, false)
				}
				vm.writeBox(innerBox, value.Undefined)
			}
			idx := vm.readBox(counterBox).Number()
			if idx >= srcLen {
				return finish()
			}
			vm.writeBox(counterBox, value.Number(idx+1))
			iterable, gerr := vm.idxGet(sources.Ref(), int64(idx))
			if gerr != nil {
				return closeInner(gerr)
			}
			method, merr := vm.idxGet(methods.Ref(), int64(idx))
			if merr != nil {
				return closeInner(merr)
			}
			it, cerr := vm.Call(method, iterable, nil)
			if cerr != nil {
				return closeInner(cerr)
			}
			if !it.IsObjectLike() {
				return closeInner(vm.throwType(vm.NoSideEffectsToString(it) + " is not iterable"))
			}
			itNext, nerr := vm.getMemberRef(it.Ref(), vm.nextKeyRef())
			if nerr != nil {
				return closeInner(nerr)
			}
			vm.writeBox(innerBox, it)
			vm.writeBox(innerNextBox, itNext)
		}
	}
	return finish()
}

// hostIteratorConcat is Iterator.concat(...items): each item must be an Object with a callable
// @@iterator, read once now (the iterators themselves are created lazily during iteration). Returns a
// lazy helper that yields every item's values in argument order.
func hostIteratorConcat(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	sources, err := vm.newArray(0)
	if err != nil {
		return value.Undefined, err
	}
	methods, err := vm.newArray(0)
	if err != nil {
		return value.Undefined, err
	}
	for _, item := range args {
		if !item.IsObjectLike() {
			return value.Undefined, vm.throwType("Iterator.concat called on non-object")
		}
		if vm.symIterator == 0 {
			return value.Undefined, vm.throwType("Symbol.iterator unavailable")
		}
		m, merr := vm.readMember(item, item.Ref(), vm.symIterator)
		if merr != nil {
			return value.Undefined, merr
		}
		if m == value.Undefined || m == value.Null {
			return value.Undefined, vm.throwType(vm.NoSideEffectsToString(item) + " is not iterable")
		}
		if !m.IsFunction() {
			return value.Undefined, vm.propertyNotFunction(m, item)
		}
		if aerr := vm.listAppendFast(sources, item); aerr != nil {
			return value.Undefined, aerr
		}
		if aerr := vm.listAppendFast(methods, m); aerr != nil {
			return value.Undefined, aerr
		}
	}
	return vm.newIteratorHelper(sources, value.Undefined, iterHelperConcat, methods, 0)
}

// getIteratorFlattenable implements GetIteratorFlattenable(obj, primitiveHandling). With
// allowStringPrimitive=false (reject-primitives — flatMap/zip/concat) any non-object is a TypeError;
// with true (iterate-string-primitives — Iterator.from) a primitive String is allowed and every other
// primitive throws. @@iterator is read via GetMethod (a present-but-non-callable value throws,
// nullish/absent → the object itself is the iterator), then GetIteratorDirect caches the next method.
// A primitive refused is a TypeError of builtin what ("" for V8's not-iterable one).
func (vm *VM) getIteratorFlattenable(o value.Value, allowStringPrimitive bool, what string) (iter, next value.Value, err error) {
	if !o.IsObjectLike() && !(allowStringPrimitive && o.IsString()) {
		if what != "" {
			return value.Undefined, value.Undefined, vm.throwType(what + " called on non-object")
		}
		return value.Undefined, value.Undefined, vm.notIterableError(o, errSite{})
	}
	method, err := vm.iteratorMethod(o, "")
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	it := o
	if method != value.Undefined { // call @@iterator
		res, cerr := vm.Call(method, o, nil)
		if cerr != nil {
			return value.Undefined, value.Undefined, cerr
		}
		if !res.IsObjectLike() { // V8 names the iterable, not what its method returned
			return value.Undefined, value.Undefined, vm.throwType(vm.NoSideEffectsToString(o) + " is not iterable")
		}
		it = res
	} // else: no @@iterator — use o itself as the iterator (via its .next).
	n, nerr := vm.getMemberRef(it.Ref(), vm.nextKeyRef())
	if nerr != nil {
		return value.Undefined, value.Undefined, nerr
	}
	return it, n, nil
}

// iteratorMethod is GetMethod(o, @@iterator) with primitive support: a String primitive resolves the
// method through String.prototype (so a `get [Symbol.iterator]` accessor sees the primitive as its
// receiver). Returns undefined when the method is absent/nullish, throws when it is non-callable: the
// TypeError of builtin method that reads it from its first argument, or with no method V8's
// kPropertyNotFunction.
func (vm *VM) iteratorMethod(o value.Value, method string) (value.Value, error) {
	if vm.symIterator == 0 {
		return value.Undefined, nil
	}
	var m value.Value
	var err error
	if o.IsObjectLike() {
		m, err = vm.readMember(o, o.Ref(), vm.symIterator)
	} else if proto := vm.primitiveProto(o); proto != 0 {
		m, err = vm.readMember(o, proto, vm.symIterator)
	} else if o == value.Undefined || o == value.Null {
		return value.Undefined, vm.notIterableError(o, errSite{}) // GetV's ToObject
	} else {
		return value.Undefined, nil
	}
	if err != nil {
		return value.Undefined, err
	}
	if m == value.Undefined || m == value.Null {
		return value.Undefined, nil
	}
	if !m.IsFunction() {
		if method != "" {
			return value.Undefined, vm.throwType(method + " requires that the property of the first argument, items[Symbol.iterator], when exists, be a function")
		}
		return value.Undefined, vm.propertyNotFunction(m, o)
	}
	return m, nil
}

// propertyNotFunction is V8's TypeError for an @@iterator method m of o that is not callable.
func (vm *VM) propertyNotFunction(m, o value.Value) error {
	return vm.throwType("'" + vm.NoSideEffectsToString(m) + "' returned for property 'Symbol(Symbol.iterator)' of object '" +
		vm.NoSideEffectsToString(o) + "' is not a function")
}

// hostIterHelperReturn is %IteratorHelperPrototype%.return: mark done and close the underlying (and
// the flatMap inner) iterator, then report { value: undefined, done: true }.
func hostIterHelperReturn(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("Iterator Helper.prototype.return", this)
	}
	doneBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperDoneKey))
	if !ok {
		return value.Undefined, vm.incompatibleReceiver("Iterator Helper.prototype.return", this)
	}
	// Generator "executing" guard, but ONLY when the generator has actually started (suspended-yield):
	// resuming a suspended-yield generator runs the close as "executing", so a re-entrant next()/return()
	// from within an underlying return() throws (GeneratorValidate). A suspended-start generator (return
	// before any next) goes straight to "completed" with no resume, so the same re-entrant call instead
	// observes the completed state and returns { undefined, true }. The running check (throw if already
	// executing) is unconditional; only SETTING the guard during the close is gated on started.
	runBox, hasRun := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperRunningKey))
	if hasRun && vm.toBoolean(vm.readBox(runBox)) {
		return value.Undefined, vm.throwType("Generator is already running")
	}
	started := false
	if startBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperStartedKey)); ok {
		started = vm.toBoolean(vm.readBox(startBox))
	}
	if hasRun && started {
		vm.writeBox(runBox, value.True)
		defer vm.writeBox(runBox, value.False)
	}
	if !vm.toBoolean(vm.readBox(doneBox)) {
		vm.writeBox(doneBox, value.True)
		// Iterator.zip/zipKeyed: close every still-open underlying iterator (reverse order).
		if itersBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(zipItersKey)); ok {
			iters := vm.arrayToValues(vm.readBox(itersBox))
			live := make([]bool, len(iters))
			for i := range iters {
				live[i] = iters[i] != value.Null
			}
			if err := vm.zipCloseLive(iters, live, nil); err != nil {
				return value.Undefined, err
			}
			return vm.iterResult(value.Undefined, true)
		}
		if innerBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperInnerKey)); ok {
			if inner := vm.readBox(innerBox); inner.IsObjectLike() {
				if err := vm.iterClose(inner); err != nil { // IteratorClose propagates (e.g. a re-entrant return → "already running")
					return value.Undefined, err
				}
			}
		}
		if undBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterHelperUnderlyingKey)); ok {
			if err := vm.iterClose(vm.readBox(undBox)); err != nil {
				return value.Undefined, err
			}
		}
	}
	return vm.iterResult(value.Undefined, true)
}

// --- eager consumers --------------------------------------------------------------------------

func hostIterReduce(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), "Iterator.prototype.reduce")
	if err != nil {
		return value.Undefined, err
	}
	reducer := arg(args, 0)
	acc, hasAcc := value.Undefined, len(args) > 1
	if hasAcc {
		acc = args[1]
	}
	idx := float64(0)
	for {
		v, d, serr := vm.stepWith(this, next)
		if serr != nil {
			return value.Undefined, serr
		}
		if d {
			break
		}
		if !hasAcc { // no initial value: the first element seeds the accumulator
			acc, hasAcc = v, true
			idx++
			continue
		}
		r, cerr := vm.call3(reducer, value.Undefined, acc, v, value.Number(idx))
		if cerr != nil {
			vm.iterClose(this)
			return value.Undefined, cerr
		}
		acc = r
		idx++
	}
	if !hasAcc {
		return value.Undefined, vm.throwType("Reduce of a done iterator with no initial value")
	}
	return acc, nil
}

func hostIterToArray(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirect(this, "Iterator.prototype.toArray")
	if err != nil {
		return value.Undefined, err
	}
	out, err := vm.newArray(0)
	if err != nil {
		return value.Undefined, err
	}
	for {
		v, d, serr := vm.stepWith(this, next)
		if serr != nil {
			return value.Undefined, serr
		}
		if d {
			break
		}
		if aerr := vm.listAppendFast(out, v); aerr != nil { // CreateArrayFromList: a DEFINE, not a [[Set]]
			return value.Undefined, aerr
		}
	}
	return out, nil
}

func hostIterForEach(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), "Iterator.prototype.forEach")
	if err != nil {
		return value.Undefined, err
	}
	fn := arg(args, 0)
	idx := float64(0)
	for {
		v, d, serr := vm.stepWith(this, next)
		if serr != nil {
			return value.Undefined, serr
		}
		if d {
			break
		}
		if _, cerr := vm.call2(fn, value.Undefined, v, value.Number(idx)); cerr != nil {
			vm.iterClose(this)
			return value.Undefined, cerr
		}
		idx++
	}
	return value.Undefined, nil
}

func hostIterSome(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.iterPredicate(this, args, "Iterator.prototype.some", iterPredSome)
}

func hostIterEvery(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.iterPredicate(this, args, "Iterator.prototype.every", iterPredEvery)
}

func hostIterFind(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.iterPredicate(this, args, "Iterator.prototype.find", iterPredFind)
}

const (
	iterPredSome = iota
	iterPredEvery
	iterPredFind
)

// iterPredicate is the shared some/every/find driver: it steps `this`, calls the predicate, and on a
// match (some/find) or mismatch (every) closes the iterator and returns early.
func (vm *VM) iterPredicate(this value.Value, args []value.Value, what string, mode int) (value.Value, error) {
	next, err := vm.getIteratorDirectClose(this, arg(args, 0), what)
	if err != nil {
		return value.Undefined, err
	}
	fn := arg(args, 0)
	idx := float64(0)
	for {
		v, d, serr := vm.stepWith(this, next)
		if serr != nil {
			return value.Undefined, serr
		}
		if d {
			break
		}
		r, cerr := vm.call2(fn, value.Undefined, v, value.Number(idx))
		if cerr != nil {
			vm.iterClose(this)
			return value.Undefined, cerr
		}
		// A predicate that decides the result closes the underlying iterator with a NORMAL completion,
		// so a throwing `return` (or a throwing GetMethod for it) replaces the result and propagates.
		hit := vm.toBoolean(r)
		switch mode {
		case iterPredSome:
			if hit {
				if clErr := vm.iterClose(this); clErr != nil {
					return value.Undefined, clErr
				}
				return value.True, nil
			}
		case iterPredEvery:
			if !hit {
				if clErr := vm.iterClose(this); clErr != nil {
					return value.Undefined, clErr
				}
				return value.False, nil
			}
		case iterPredFind:
			if hit {
				if clErr := vm.iterClose(this); clErr != nil {
					return value.Undefined, clErr
				}
				return v, nil
			}
		}
		idx++
	}
	switch mode {
	case iterPredSome:
		return value.False, nil
	case iterPredEvery:
		return value.True, nil
	default: // find
		return value.Undefined, nil
	}
}

// hostIteratorFrom is Iterator.from(O): GetIteratorFlattenable(O, iterate-string-primitives) yields
// the iterator (a String primitive iterates, every other primitive throws); if it already inherits
// %Iterator.prototype% it is returned as is, otherwise it is wrapped in a fresh
// %WrapForValidIteratorPrototype% object delegating next/return to the cached underlying methods.
func hostIteratorFrom(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	iter, next, err := vm.getIteratorFlattenable(arg(args, 0), true, "Iterator.from")
	if err != nil {
		return value.Undefined, err
	}
	// If the iterator already inherits %Iterator.prototype%, it is a valid Iterator — return as is.
	if iter.IsObjectLike() && vm.inheritsIteratorProto(iter.Ref()) {
		return iter, nil
	}
	wrap, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(wrap.Ref(), value.ObjProtoOff, vm.wrapForValidIterProto)
	if err := vm.addPrivate(wrap.Ref(), vm.mustKey(iterWrapUnderlyingKey), iter); err != nil {
		return value.Undefined, err
	}
	if err := vm.addPrivate(wrap.Ref(), vm.mustKey(iterWrapNextKey), next); err != nil {
		return value.Undefined, err
	}
	return wrap, nil
}

// inheritsIteratorProto walks obj's [[Prototype]] chain looking for %Iterator.prototype%.
func (vm *VM) inheritsIteratorProto(ref uint32) bool {
	for ref != 0 {
		if ref == vm.iteratorProto {
			return true
		}
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	return false
}

func hostIterWrapNext(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("%WrapForValidIteratorPrototype%.next", this)
	}
	undBox, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterWrapUnderlyingKey))
	nextBox, ok2 := vm.privateEntry(this.Ref(), vm.mustKey(iterWrapNextKey))
	if !ok || !ok2 {
		return value.Undefined, vm.incompatibleReceiver("%WrapForValidIteratorPrototype%.next", this)
	}
	return vm.Call(vm.readBox(nextBox), vm.readBox(undBox), nil)
}

func hostIterWrapReturn(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.incompatibleReceiver("%WrapForValidIteratorPrototype%.return", this)
	}
	box, ok := vm.privateEntry(this.Ref(), vm.mustKey(iterWrapUnderlyingKey))
	if !ok { // RequireInternalSlot(O, [[Iterated]])
		return value.Undefined, vm.incompatibleReceiver("%WrapForValidIteratorPrototype%.return", this)
	}
	iter := vm.readBox(box)
	// GetMethod(iterator, "return"); a nullish/absent return() yields { undefined, true }, otherwise
	// return the result of calling it directly (the wrapper does not re-wrap or validate the result).
	retM, err := vm.getMethod(iter, vm.mustKey("return"))
	if err != nil {
		return value.Undefined, err
	}
	if retM == value.Undefined {
		return vm.iterResult(value.Undefined, true)
	}
	return vm.Call(retM, iter, nil)
}

// stepWith does one IteratorStep using a CACHED next method: call next(this=iter), read .done/.value.
// done=true yields (undefined, true). The cached method is the GetIteratorDirect requirement — `.next`
// is read once at helper creation, never re-read per step.
func (vm *VM) stepWith(iter, next value.Value) (val value.Value, done bool, err error) {
	if err := vm.poll(); err != nil {
		return value.Undefined, false, err
	}
	if !next.IsFunction() {
		return value.Undefined, false, vm.notCallableNextError(next, errSite{})
	}
	res, err := vm.Call(next, iter, nil)
	if err != nil {
		return value.Undefined, false, err
	}
	if !res.IsObjectLike() {
		return value.Undefined, false, vm.iterResultError(res)
	}
	d, err := vm.getMemberRef(res.Ref(), vm.doneKeyRef())
	if err != nil {
		return value.Undefined, false, err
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

// mustEntry returns the PropPrivate box ref for an interned key on a helper object; a structurally
// corrupt helper (keys are set at creation) is buckets by the runner's recover.
func (vm *VM) mustEntry(objRef uint32, key string) uint32 {
	box, _ := vm.privateEntry(objRef, vm.mustKey(key))
	return box
}
