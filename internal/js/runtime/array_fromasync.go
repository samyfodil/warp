package runtime

// Array.fromAsync: a host (Go) implementation driven as a state machine over the Promise/microtask machinery. The spec
// runs the algorithm inside an async closure; hostArrayFromAsync builds the capability and kicks off fromAsyncStep,
// which calls next() (or reads an array-like index) synchronously and then awaits by attaching a bound continuation
// (resolveAndThen), like the Promise combinators. Per-call state lives in a plain JS object (GC-traced via the pending
// reaction); `phase`/`rejectMode` select which continuation step a fired reaction is.

import (
	"strconv"

	"github.com/samyfodil/warp/internal/value"
)

// fulfill-continuation phases (state "phase")
const (
	faAfterNext         = iota // resumed after `await iterator.next()`
	faAfterMap                 // resumed after awaiting the mapfn result
	faAfterArrayLikeGet        // resumed after awaiting an array-like element
	faAfterClose               // resumed after awaiting the closing return() — reject with the pending error
)

// reject-continuation modes (state "rejectMode")
const (
	faRejectPlain   = iota // reject the result promise with the rejection reason
	faRejectClose          // close the iterator, then reject with the rejection reason
	faRejectPending        // reject with state "perr" (the original error, after a close's await settled)
)

// iteration modes (state "mode")
const (
	faModeIter = iota
	faModeArrayLike
)

func hostArrayFromAsync(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	cap, err := vm.newPromiseCapability(vm.promiseCtor)
	if err != nil {
		return value.Undefined, err // NewPromiseCapability throws synchronously — there is no promise to reject
	}
	if err := vm.fromAsyncStart(cap, this, arg(args, 0), arg(args, 1), arg(args, 2)); err != nil {
		return value.Undefined, err // engine fault only — JS throws self-reject the capability below
	}
	return cap.promise, nil
}

// fromAsyncStart runs the synchronous prefix (validate, get the iterator or fall back to array-like,
// build the result) and kicks off the loop. A JS throw in the prefix rejects the capability; once the
// loop is running, every step self-rejects, so this returns only nil or an engine fault.
func (vm *VM) fromAsyncStart(cap *promiseCapability, C, items, mapfn, thisArg value.Value) error {
	if err := vm.fromAsyncBody(cap, C, items, mapfn, thisArg); err != nil {
		if te, ok := err.(*ThrownError); ok {
			_, e := vm.call1(cap.reject, value.Undefined, te.Value)
			return e
		}
		return err
	}
	return nil
}

func (vm *VM) fromAsyncBody(cap *promiseCapability, C, items, mapfn, thisArg value.Value) error {
	mapping := mapfn != value.Undefined
	if mapping && !mapfn.IsFunction() {
		return vm.throwType(vm.NoSideEffectsToString(mapfn) + " is not a function")
	}
	st, err := vm.newObject()
	if err != nil {
		return err
	}
	sr := st.Ref()
	vm.faSet(sr, "resolve", cap.resolve)
	vm.faSet(sr, "reject", cap.reject)
	vm.faSet(sr, "mapfn", mapfn)
	vm.faSet(sr, "thisArg", thisArg)
	vm.faSet(sr, "mapping", value.Bool(mapping))
	vm.faSet(sr, "k", value.Number(0))

	ctor := vm.isConstructor(C)

	asyncM, err := vm.faGetMethod(items, vm.symAsyncIterator)
	if err != nil {
		return err
	}
	if asyncM != value.Undefined {
		return vm.fromAsyncInitIterator(st, C, items, ctor, asyncM, true)
	}
	syncM, err := vm.faGetMethod(items, vm.symIterator)
	if err != nil {
		return err
	}
	if syncM != value.Undefined {
		return vm.fromAsyncInitIterator(st, C, items, ctor, syncM, false)
	}

	// Neither async- nor sync-iterable: treat items as an array-like object.
	alike, err := vm.toObject(items)
	if err != nil {
		return err
	}
	lenV, err := vm.getMember(alike.Ref(), "length")
	if err != nil {
		return err
	}
	n, err := vm.toLengthErr(lenV) // ToLength (throws on a BigInt length, per ToNumber)
	if err != nil {
		return err
	}
	if !ctor && n > 4294967295 { // a plain array can't hold length > 2^32-1; Set(length) would RangeError
		return vm.throwRange("Array.fromAsync: invalid array length")
	}
	A, err := vm.faNewResult(C, ctor, true, n) // array-like: Construct(C, «len»)
	if err != nil {
		return err
	}
	vm.faSet(sr, "mode", value.Number(faModeArrayLike))
	vm.faSet(sr, "arrayLike", alike)
	vm.faSet(sr, "len", value.Number(float64(n)))
	vm.faSet(sr, "A", A)
	return vm.fromAsyncStep(st)
}

// fromAsyncInitIterator finishes setup for the iterator path: call the @@asyncIterator/@@iterator
// method, capture its next method, build the result, and kick the loop.
func (vm *VM) fromAsyncInitIterator(st, C, items value.Value, ctor bool, method value.Value, isAsync bool) error {
	iter, err := vm.Call(method, items, nil)
	if err != nil {
		return err
	}
	if !iter.IsObjectLike() {
		return vm.iteratorMethodResultError(false) // V8 says Symbol.iterator for both methods here
	}
	nextM, err := vm.getMemberRef(iter.Ref(), vm.nextKeyRef())
	if err != nil {
		return err
	}
	if !isAsync {
		// CreateAsyncFromSyncIterator: the adapter awaits each value, and closes the source when one
		// rejects.
		if iter, err = vm.createAsyncFromSyncIterator(iter, nextM); err != nil {
			return err
		}
		if nextM, err = vm.getMemberRef(iter.Ref(), vm.nextKeyRef()); err != nil {
			return err
		}
	}
	A, err := vm.faNewResult(C, ctor, false, 0) // iterator path: Construct(C) with no args
	if err != nil {
		return err
	}
	sr := st.Ref()
	vm.faSet(sr, "mode", value.Number(faModeIter))
	vm.faSet(sr, "iter", iter)
	vm.faSet(sr, "next", nextM)
	vm.faSet(sr, "A", A)
	return vm.fromAsyncStep(st)
}

// fromAsyncStep starts one iteration: synchronously fetch the next source value (iterator.next() or an
// array-like index read), then await it. Reachable from the kick-off and from each continuation, so it
// self-rejects JS throws and returns only nil or an engine fault.
func (vm *VM) fromAsyncStep(st value.Value) error {
	if int(vm.faNum(st, "mode")) == faModeArrayLike {
		k := vm.faNum(st, "k")
		if k >= vm.faNum(st, "len") {
			return vm.fromAsyncFinalize(st, vm.faNum(st, "len"))
		}
		kv, err := vm.getMember(vm.faGet(st, "arrayLike").Ref(), strconv.FormatInt(int64(k), 10))
		if err != nil {
			return vm.faRejectErr(st, err)
		}
		return vm.fromAsyncAwait(st, kv, faAfterArrayLikeGet, faRejectPlain)
	}
	nextResult, err := vm.Call(vm.faGet(st, "next"), vm.faGet(st, "iter"), nil)
	if err != nil {
		return vm.faRejectErr(st, err) // a synchronous next() throw propagates (spec `?` — no IteratorClose)
	}
	return vm.fromAsyncAwait(st, nextResult, faAfterNext, faRejectPlain)
}

// fromAsyncAwait is the host "await v": PromiseResolve(v).then(onFulfilled, onRejected), where both
// continuations are bound over the state and the recorded phase/rejectMode.
func (vm *VM) fromAsyncAwait(st, v value.Value, phase, rejectMode int) error {
	sr := st.Ref()
	vm.faSet(sr, "phase", value.Number(float64(phase)))
	vm.faSet(sr, "rejectMode", value.Number(float64(rejectMode)))
	onF, err := vm.newBoundFunction(vm.fromAsyncFulfillFn, value.Undefined, []value.Value{st})
	if err != nil {
		return err
	}
	onR, err := vm.newBoundFunction(vm.fromAsyncRejectFn, value.Undefined, []value.Value{st})
	if err != nil {
		return err
	}
	return vm.resolveAndThen(v, onF, onR)
}

// hostFromAsyncFulfill is the shared fulfillment continuation: bound arg 0 is the state, arg 1 the
// settled value; it dispatches on the recorded phase.
func hostFromAsyncFulfill(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	st := arg(args, 0)
	v := arg(args, 1)
	switch int(vm.faNum(st, "phase")) {
	case faAfterNext:
		return value.Undefined, vm.fromAsyncAfterNext(st, v)
	case faAfterArrayLikeGet:
		return value.Undefined, vm.fromAsyncProcessValue(st, v)
	case faAfterMap:
		return value.Undefined, vm.fromAsyncDefineAndAdvance(st, v)
	case faAfterClose:
		return value.Undefined, vm.faRejectVal(st, vm.faGet(st, "perr"))
	}
	return value.Undefined, nil
}

// hostFromAsyncReject is the shared rejection continuation: bound arg 0 is the state, arg 1 the reason.
func hostFromAsyncReject(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	st := arg(args, 0)
	reason := arg(args, 1)
	switch int(vm.faNum(st, "rejectMode")) {
	case faRejectClose:
		return value.Undefined, vm.faCloseAndReject(st, reason)
	case faRejectPending:
		return value.Undefined, vm.faRejectVal(st, vm.faGet(st, "perr"))
	}
	return value.Undefined, vm.faRejectVal(st, reason)
}

// fromAsyncAfterNext handles a resolved iterator result: validate it, finish on done, else take the
// value (a sync source's adapter has awaited it already).
func (vm *VM) fromAsyncAfterNext(st, result value.Value) error {
	if !result.IsObjectLike() {
		// V8 names the builtin where the result belongs in this message.
		return vm.faRejectVal(st, mustError(vm, "TypeError", "Iterator result Array.fromAsync is not an object"))
	}
	doneV, err := vm.getMemberRef(result.Ref(), vm.doneKeyRef())
	if err != nil {
		return vm.faRejectErr(st, err)
	}
	if vm.toBoolean(doneV) {
		return vm.fromAsyncFinalize(st, vm.faNum(st, "k"))
	}
	v, err := vm.getMemberRef(result.Ref(), vm.valueKeyRef())
	if err != nil {
		return vm.faRejectErr(st, err)
	}
	return vm.fromAsyncProcessValue(st, v)
}

// fromAsyncProcessValue applies the mapfn (with an await) when mapping, else defines the value.
func (vm *VM) fromAsyncProcessValue(st, v value.Value) error {
	if !vm.faBool(st, "mapping") {
		return vm.fromAsyncDefineAndAdvance(st, v)
	}
	mapped, err := vm.call2(vm.faGet(st, "mapfn"), vm.faGet(st, "thisArg"), v, value.Number(vm.faNum(st, "k")))
	if err != nil {
		return vm.faAbruptClose(st, err) // a mapfn throw closes the iterator (IfAbruptCloseAsyncIterator)
	}
	rejectMode := faRejectPlain
	if int(vm.faNum(st, "mode")) == faModeIter {
		rejectMode = faRejectClose
	}
	return vm.fromAsyncAwait(st, mapped, faAfterMap, rejectMode)
}

// fromAsyncDefineAndAdvance does CreateDataPropertyOrThrow(A, k, v), then loops.
func (vm *VM) fromAsyncDefineAndAdvance(st, v value.Value) error {
	A := vm.faGet(st, "A")
	k := vm.faNum(st, "k")
	ok, err := vm.faDefine(st, A, v, k)
	if err != nil {
		return vm.faAbruptClose(st, err)
	}
	if !ok {
		return vm.faAbruptCloseVal(st, mustError(vm, "TypeError", "Array.fromAsync: cannot define array index"))
	}
	vm.faSet(st.Ref(), "k", value.Number(k+1))
	return vm.fromAsyncStep(st)
}

// fromAsyncFinalize sets the result length and resolves the promise with it.
func (vm *VM) fromAsyncFinalize(st value.Value, length float64) error {
	A := vm.faGet(st, "A")
	ok, err := vm.setMemberResult(A.Ref(), "length", value.Number(length))
	if err != nil {
		return vm.faRejectErr(st, err)
	}
	if !ok {
		return vm.faRejectVal(st, mustError(vm, "TypeError", "Array.fromAsync: cannot set result length"))
	}
	_, e := vm.call1(vm.faGet(st, "resolve"), value.Undefined, A)
	return e
}

// faCloseAndReject is AsyncIteratorClose with an abrupt (throw) completion: call the iterator's return()
// if present and await it, then reject with the ORIGINAL error regardless of return's outcome (a throw
// completion wins over return's result). A throwing/absent return() just rejects with the original error.
func (vm *VM) faCloseAndReject(st, errVal value.Value) error {
	iter := vm.faGet(st, "iter")
	ret, err := vm.getMember(iter.Ref(), "return")
	if err != nil { // a throwing return getter is discarded — the original completion wins
		return vm.faRejectVal(st, errVal)
	}
	if ret == value.Undefined || ret == value.Null {
		return vm.faRejectVal(st, errVal)
	}
	r, cerr := vm.Call(ret, iter, nil)
	if cerr != nil { // return() threw — discarded, the original completion wins
		return vm.faRejectVal(st, errVal)
	}
	vm.faSet(st.Ref(), "perr", errVal)
	return vm.fromAsyncAwait(st, r, faAfterClose, faRejectPending) // await return's result, then reject errVal
}

// faAbruptClose routes a Go error (a JS throw or engine fault) to either close-then-reject (iterator
// mode) or a plain reject (array-like mode); an engine fault propagates.
func (vm *VM) faAbruptClose(st value.Value, err error) error {
	te, ok := err.(*ThrownError)
	if !ok {
		return err
	}
	return vm.faAbruptCloseVal(st, te.Value)
}

func (vm *VM) faAbruptCloseVal(st, errVal value.Value) error {
	if int(vm.faNum(st, "mode")) == faModeIter {
		return vm.faCloseAndReject(st, errVal)
	}
	return vm.faRejectVal(st, errVal)
}

// faRejectErr rejects with a JS throw's value (engine faults propagate). faRejectVal rejects with a
// value directly.
func (vm *VM) faRejectErr(st value.Value, err error) error {
	if te, ok := err.(*ThrownError); ok {
		return vm.faRejectVal(st, te.Value)
	}
	return err
}

func (vm *VM) faRejectVal(st, v value.Value) error {
	_, e := vm.call1(vm.faGet(st, "reject"), value.Undefined, v)
	return e
}

// faDefine is the CreateDataProperty half of CreateDataPropertyOrThrow(A, ToString(k), v); the caller throws on false.
// It goes through createDataProperty's descriptor record so Object.prototype get/set cannot leak into the descriptor.
func (vm *VM) faDefine(st, A, v value.Value, k float64) (bool, error) {
	name := strconv.FormatInt(int64(k), 10)
	key, err := vm.internPropKey(name)
	if err != nil {
		return false, err
	}
	return vm.createDataProperty(A.Ref(), key, name, v)
}

// faNewResult builds the result: Construct(C[, len]) for a constructor C, else a fresh plain array.
func (vm *VM) faNewResult(C value.Value, ctor, withLen bool, n int64) (value.Value, error) {
	if !ctor {
		return vm.newArray(0)
	}
	var ctorArgs []value.Value
	if withLen {
		ctorArgs = []value.Value{value.Number(float64(n))}
	}
	return vm.construct(C, ctorArgs, C)
}

// faGetMethod is GetMethod(items, symbol): a nullish items throws; an absent (undefined/null) method is
// undefined; a present non-callable method throws. A primitive items is boxed so its inherited
// symbol-keyed members resolve.
func (vm *VM) faGetMethod(items value.Value, symRef uint32) (value.Value, error) {
	key := "Symbol.iterator"
	if symRef == vm.symAsyncIterator {
		key = "Symbol.asyncIterator"
	}
	if items == value.Undefined || items == value.Null {
		return value.Undefined, vm.nullishNameError(items, "Symbol("+key+")", false)
	}
	o, err := vm.toObject(items)
	if err != nil {
		return value.Undefined, err
	}
	m, err := vm.readMember(o, o.Ref(), symRef)
	if err != nil {
		return value.Undefined, err
	}
	if m == value.Undefined || m == value.Null {
		return value.Undefined, nil
	}
	if !m.IsFunction() {
		return value.Undefined, vm.throwType("Array.fromAsync requires that the property of the first argument, items[" + key + "], when exists, be a function")
	}
	return m, nil
}

// state-object accessors (the state is a plain JS object; see the file header)
func (vm *VM) faSet(stRef uint32, key string, v value.Value) { vm.setMember(stRef, key, v) }
func (vm *VM) faGet(st value.Value, key string) value.Value {
	v, _ := vm.getMember(st.Ref(), key)
	return v
}
func (vm *VM) faNum(st value.Value, key string) float64 { return vm.toNumber(vm.faGet(st, key)) }
func (vm *VM) faBool(st value.Value, key string) bool   { return vm.toBoolean(vm.faGet(st, key)) }

// installArrayFromAsync registers the two shared continuation host functions (Array.fromAsync itself is
// a plain host method on %Array%, see InstallBuiltins). Called once from InstallBuiltins.
func (vm *VM) installArrayFromAsync() error {
	var err error
	if vm.fromAsyncFulfillFn, err = vm.DefineHostFunc(hostFromAsyncFulfill); err != nil {
		return err
	}
	vm.fromAsyncRejectFn, err = vm.DefineHostFunc(hostFromAsyncReject)
	return err
}
