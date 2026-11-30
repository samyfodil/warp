package runtime

// DisposableStack and AsyncDisposableStack (the Explicit Resource Management built-in classes — the
// programmatic companion of the `using` / `await using` keywords). Both are exotic objects whose
// ObjInternalOff points to a TagDisposeStack cell holding { state, async-brand, resources }. The
// disposal registry ([[DisposeCapability]]) is just a JS Array of entries (so the GC traces it and the
// everything-in-vm.mem rule holds — see the TagDisposeStack layout in value). Each entry is a dense
// array decoded by disposeEntryCall: [target, thisArg] → target.call(thisArg); [target, thisArg, arg]
// → target.call(thisArg, arg). `use` stores [method, value] (the resource's @@dispose, this = value),
// `adopt` stores [onDispose, undefined, value], `defer` stores [onDispose, undefined].
//
// Sync disposal (DisposableStack.prototype.dispose) calls the entries in reverse, folding a thrown
// error into the running completion via SuppressedError (newSuppressedError) — the same model as the
// `using` scope's OpDisposeMerge. Async disposal (AsyncDisposableStack.prototype.disposeAsync) returns
// a Promise and drives the same reverse walk with an Await between resources, via a bound continuation
// host function (asyncDisposeContinueFn) carrying a per-disposal state object — the Promise.all idiom.

import (
	"errors"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// disposeStackCell brand-checks `this` as a (Async)DisposableStack of the wanted kind and returns its
// internal cell. wantAsync selects DisposableStack (false) vs AsyncDisposableStack (true) — a
// cross-brand call (e.g. DisposableStack.prototype.use on an AsyncDisposableStack) throws.
func (vm *VM) disposeStackCell(this value.Value, wantAsync bool, method string) (uint32, error) {
	if this.IsObjectLike() {
		if c := vm.objInternal(this.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagDisposeStack {
			isAsync := vm.readU32(c, value.DSAsyncOff) == 1
			if isAsync == wantAsync {
				return c, nil
			}
		}
	}
	return 0, vm.throwType(method + " called on incompatible receiver")
}

// dsResources returns the cell's resource-entry array (as an object value).
func (vm *VM) dsResources(cell uint32) value.Value {
	return value.NewObject(vm.readU32(cell, value.DSResourcesOff))
}

// dsDisposed reports whether the stack's [[DisposableState]] is disposed.
func (vm *VM) dsDisposed(cell uint32) bool {
	return vm.readU32(cell, value.DSStateOff) == value.DSDisposed
}

// initDisposeStack attaches a fresh TagDisposeStack cell (empty resources, pending) to objRef.
func (vm *VM) initDisposeStack(objRef uint32, async bool) (uint32, error) {
	res, err := vm.newArray(0)
	if err != nil {
		return 0, err
	}
	cell, err := vm.mem.Alloc(value.TagDisposeStack, value.DSBodySize)
	if err != nil {
		return 0, err
	}
	vm.writeU32(uint32(cell), value.DSStateOff, value.DSPending)
	if async {
		vm.writeU32(uint32(cell), value.DSAsyncOff, 1)
	}
	vm.writeU32(uint32(cell), value.DSResourcesOff, res.Ref())
	vm.setObjInternal(objRef, uint32(cell))
	return uint32(cell), nil
}

// addDisposeEntry appends a decoded disposal entry (the call to make at disposal) to the cell's
// resource array: [method, value] for `use`, [onDispose, undefined, value] for `adopt`, [onDispose,
// undefined] for `defer` — see disposeEntryCall for the decode.
func (vm *VM) addDisposeEntry(cell uint32, slots ...value.Value) error {
	entry, err := vm.newArray(uint32(len(slots)))
	if err != nil {
		return err
	}
	elems := vm.arrayElements(entry.Ref())
	for i, s := range slots {
		vm.setElemAt(elems, uint32(i), s)
	}
	return vm.arrayAppend(vm.dsResources(cell), entry)
}

// disposeEntryCall decodes one resource-entry array into the call it represents: target, thisArg, and
// (for an adopt entry, length 3) the single captured argument.
func (vm *VM) disposeEntryCall(entry value.Value) (target, thisArg value.Value, callArgs []value.Value) {
	elems := vm.arrayElements(entry.Ref())
	n := vm.readU32(elems, value.ElemLengthOff)
	target = vm.elemAt(elems, 0)
	thisArg = vm.elemAt(elems, 1)
	if n == 3 {
		callArgs = []value.Value{vm.elemAt(elems, 2)}
	}
	return target, thisArg, callArgs
}

// mergeDisposeError folds a freshly thrown dispose error into the running completion: with a prior
// error it becomes new SuppressedError(newErr, prior), else it is the completion. Mirrors OpDisposeMerge.
func (vm *VM) mergeDisposeError(hasErr bool, prior, newErr value.Value) (value.Value, error) {
	if !hasErr {
		return newErr, nil
	}
	return vm.newSuppressedError(newErr, prior)
}

// ── DisposableStack host methods ─────────────────────────────────────────────────

func hostDisposableStackCtor(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("DisposableStack"); err != nil { // 27.3.1.1 step 1
		return value.Undefined, err
	}
	_, err := vm.initDisposeStack(this.Ref(), false)
	return value.Undefined, err
}

func hostAsyncDisposableStackCtor(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("AsyncDisposableStack"); err != nil { // 27.4.1.1 step 1
		return value.Undefined, err
	}
	_, err := vm.initDisposeStack(this.Ref(), true)
	return value.Undefined, err
}

// stackUse implements `use(value)` for both brands (async selects @@asyncDispose vs @@dispose). A
// null/undefined value adds no resource; any other value must expose the brand's dispose method.
func (vm *VM) stackUse(this value.Value, async bool, method string, args []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, async, method)
	if err != nil {
		return value.Undefined, err
	}
	if vm.dsDisposed(cell) {
		return value.Undefined, vm.throwRef("cannot use a disposed stack")
	}
	v := arg(args, 0)
	if v == value.Undefined || v == value.Null {
		if async {
			// A nullish resource on an ASYNC stack registers a no-method resource that still performs an
			// Await(undefined) at disposal (one microtask tick); on a SYNC stack it adds nothing.
			return v, vm.addDisposeEntry(cell, value.Null) // length-1 entry = await-only (see disposeEntryCall)
		}
		return v, nil
	}
	m, err := vm.getDisposeMethod(v, async)
	if err != nil {
		return value.Undefined, err
	}
	return v, vm.addDisposeEntry(cell, m, v) // dispose: m.call(v)
}

// stackAdopt implements `adopt(value, onDispose)`: register onDispose(value) to run at disposal.
func (vm *VM) stackAdopt(this value.Value, async bool, method string, args []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, async, method)
	if err != nil {
		return value.Undefined, err
	}
	if vm.dsDisposed(cell) {
		return value.Undefined, vm.throwRef("cannot adopt into a disposed stack")
	}
	v, onDispose := arg(args, 0), arg(args, 1)
	if !onDispose.IsFunction() {
		return value.Undefined, vm.throwType("onDispose is not a function")
	}
	return v, vm.addDisposeEntry(cell, onDispose, value.Undefined, v) // dispose: onDispose(v)
}

// stackDefer implements `defer(onDispose)`: register onDispose() to run at disposal.
func (vm *VM) stackDefer(this value.Value, async bool, method string, args []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, async, method)
	if err != nil {
		return value.Undefined, err
	}
	if vm.dsDisposed(cell) {
		return value.Undefined, vm.throwRef("cannot defer onto a disposed stack")
	}
	onDispose := arg(args, 0)
	if !onDispose.IsFunction() {
		return value.Undefined, vm.throwType("onDispose is not a function")
	}
	return value.Undefined, vm.addDisposeEntry(cell, onDispose, value.Undefined) // dispose: onDispose()
}

// stackMove transfers this stack's resources to a fresh stack and marks this disposed (so the resources
// dispose exactly once, through the new stack). Throws if already disposed.
func (vm *VM) stackMove(this value.Value, async bool, method string, proto uint32) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, async, method)
	if err != nil {
		return value.Undefined, err
	}
	if vm.dsDisposed(cell) {
		return value.Undefined, vm.throwRef("cannot move a disposed stack")
	}
	newObj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if proto != 0 {
		vm.writeU32(newObj.Ref(), value.ObjProtoOff, proto)
	}
	newCell, err := vm.mem.Alloc(value.TagDisposeStack, value.DSBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if async {
		vm.writeU32(uint32(newCell), value.DSAsyncOff, 1)
	}
	vm.writeU32(uint32(newCell), value.DSResourcesOff, vm.readU32(cell, value.DSResourcesOff)) // take this's resources
	vm.setObjInternal(newObj.Ref(), uint32(newCell))
	// This keeps a fresh empty registry and becomes disposed.
	fresh, err := vm.newArray(0)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(cell, value.DSResourcesOff, fresh.Ref())
	vm.writeU32(cell, value.DSStateOff, value.DSDisposed)
	return newObj, nil
}

// disposeStackSync runs the reverse disposal walk for a sync DisposableStack, returning a *ThrownError
// if (the SuppressedError-folded) disposal threw.
func (vm *VM) disposeStackSync(cell uint32) error {
	resources := vm.dsResources(cell)
	elems := vm.arrayElements(resources.Ref())
	n := vm.readU32(elems, value.ElemLengthOff)
	var completion value.Value
	hasErr := false
	for i := int(n) - 1; i >= 0; i-- {
		target, thisArg, callArgs := vm.disposeEntryCall(vm.elemAt(elems, uint32(i)))
		if _, cerr := vm.Call(target, thisArg, callArgs); cerr != nil {
			var te *ThrownError
			if !errors.As(cerr, &te) {
				return cerr // engine fault
			}
			merged, merr := vm.mergeDisposeError(hasErr, completion, te.Value)
			if merr != nil {
				return merr
			}
			completion, hasErr = merged, true
		}
	}
	if hasErr {
		return &ThrownError{Value: completion}
	}
	return nil
}

func hostDisposableStackDispose(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, false, "DisposableStack.prototype.dispose")
	if err != nil {
		return value.Undefined, err
	}
	if vm.dsDisposed(cell) {
		return value.Undefined, nil // idempotent
	}
	vm.writeU32(cell, value.DSStateOff, value.DSDisposed)
	return value.Undefined, vm.disposeStackSync(cell)
}

func hostDisposableStackUse(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackUse(this, false, "DisposableStack.prototype.use", args)
}
func hostDisposableStackAdopt(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackAdopt(this, false, "DisposableStack.prototype.adopt", args)
}
func hostDisposableStackDefer(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackDefer(this, false, "DisposableStack.prototype.defer", args)
}
func hostDisposableStackMove(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.stackMove(this, false, "DisposableStack.prototype.move", vm.disposableStackProto)
}
func hostDisposableStackDisposed(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, false, "get DisposableStack.prototype.disposed")
	if err != nil {
		return value.Undefined, err
	}
	return boolVal(vm.dsDisposed(cell)), nil
}

// ── AsyncDisposableStack host methods ────────────────────────────────────────────

func hostAsyncDisposableStackUse(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackUse(this, true, "AsyncDisposableStack.prototype.use", args)
}
func hostAsyncDisposableStackAdopt(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackAdopt(this, true, "AsyncDisposableStack.prototype.adopt", args)
}
func hostAsyncDisposableStackDefer(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.stackDefer(this, true, "AsyncDisposableStack.prototype.defer", args)
}
func hostAsyncDisposableStackMove(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.stackMove(this, true, "AsyncDisposableStack.prototype.move", vm.asyncDisposableStackProto)
}
func hostAsyncDisposableStackDisposed(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	cell, err := vm.disposeStackCell(this, true, "get AsyncDisposableStack.prototype.disposed")
	if err != nil {
		return value.Undefined, err
	}
	return boolVal(vm.dsDisposed(cell)), nil
}

// hostAsyncDisposableStackDisposeAsync returns a Promise that settles once every resource has disposed
// (in reverse, awaiting each). A brand-check failure REJECTS the promise rather than throwing (the
// IfAbruptRejectPromise idiom); an already-disposed stack resolves with undefined.
func hostAsyncDisposableStackDisposeAsync(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	prom, promCell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	cell, berr := vm.disposeStackCell(this, true, "AsyncDisposableStack.prototype.disposeAsync")
	if berr != nil {
		var te *ThrownError
		if errors.As(berr, &te) {
			vm.rejectPromise(promCell, te.Value)
			return prom, nil
		}
		return value.Undefined, berr // engine fault
	}
	if vm.dsDisposed(cell) {
		return prom, vm.resolvePromise(promCell, value.Undefined)
	}
	vm.writeU32(cell, value.DSStateOff, value.DSDisposed)
	resolve, reject, cerr := vm.capabilityFns(prom)
	if cerr != nil {
		return value.Undefined, cerr
	}
	state, serr := vm.newAsyncDisposeState(cell, resolve, reject)
	if serr != nil {
		return value.Undefined, serr
	}
	return prom, vm.asyncDisposeAdvance(state)
}

// newAsyncDisposeState builds the per-disposal state object (a plain JS object so the GC traces it):
// the resource array, the current reverse index, the running SuppressedError completion, and the
// promise's resolve/reject.
func (vm *VM) newAsyncDisposeState(cell uint32, resolve, reject value.Value) (value.Value, error) {
	resources := vm.dsResources(cell)
	n := vm.readU32(vm.arrayElements(resources.Ref()), value.ElemLengthOff)
	state, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	set := func(k string, v value.Value) {
		if err == nil {
			err = vm.setMember(state.Ref(), k, v)
		}
	}
	set("resources", resources)
	set("idx", value.Number(float64(int(n)-1)))
	set("hasError", value.False)
	set("error", value.Undefined)
	set("resolve", resolve)
	set("reject", reject)
	return state, err
}

// asyncDisposeAdvance runs the reverse disposal loop until it must Await a resource's result (it
// schedules the bound continuation and returns) or the stack is exhausted (it settles the promise). A
// synchronously-thrown dispose error folds into the completion and the loop continues with no Await.
func (vm *VM) asyncDisposeAdvance(state value.Value) error {
	resources, err := vm.getMember(state.Ref(), "resources")
	if err != nil {
		return err
	}
	elems := vm.arrayElements(resources.Ref())
	for {
		idxV, err := vm.getMember(state.Ref(), "idx")
		if err != nil {
			return err
		}
		idx := int(idxV.Number())
		if idx < 0 {
			return vm.asyncDisposeSettle(state)
		}
		if err := vm.setMember(state.Ref(), "idx", value.Number(float64(idx-1))); err != nil {
			return err
		}
		target, thisArg, callArgs := vm.disposeEntryCall(vm.elemAt(elems, uint32(idx)))
		if !target.IsFunction() {
			// An await-only entry (a nullish `use` on an async stack): no method to call, but the spec
			// still Awaits undefined — one microtask tick — then continues.
			onF, err := vm.newBoundFunction(vm.asyncDisposeContinueFn, value.Undefined, []value.Value{state, value.Number(0)})
			if err != nil {
				return err
			}
			return vm.resolveAndThen(value.Undefined, onF, onF)
		}
		res, cerr := vm.Call(target, thisArg, callArgs)
		if cerr != nil {
			var te *ThrownError
			if !errors.As(cerr, &te) {
				return cerr // engine fault
			}
			if err := vm.recordAsyncDisposeError(state, te.Value); err != nil {
				return err
			}
			continue // a synchronous throw is not Awaited — straight to the next resource
		}
		// Await the (possibly thenable) result, then resume the loop via the bound continuation.
		onF, err := vm.newBoundFunction(vm.asyncDisposeContinueFn, value.Undefined, []value.Value{state, value.Number(0)})
		if err != nil {
			return err
		}
		onR, err := vm.newBoundFunction(vm.asyncDisposeContinueFn, value.Undefined, []value.Value{state, value.Number(1)})
		if err != nil {
			return err
		}
		return vm.resolveAndThen(res, onF, onR)
	}
}

// asyncDisposeSettle resolves the disposal promise with undefined, or rejects it with the folded error.
func (vm *VM) asyncDisposeSettle(state value.Value) error {
	hasErr, err := vm.getMember(state.Ref(), "hasError")
	if err != nil {
		return err
	}
	if vm.toBoolean(hasErr) {
		reject, err := vm.getMember(state.Ref(), "reject")
		if err != nil {
			return err
		}
		errVal, err := vm.getMember(state.Ref(), "error")
		if err != nil {
			return err
		}
		_, err = vm.call1(reject, value.Undefined, errVal)
		return err
	}
	resolve, err := vm.getMember(state.Ref(), "resolve")
	if err != nil {
		return err
	}
	_, err = vm.call1(resolve, value.Undefined, value.Undefined)
	return err
}

// recordAsyncDisposeError folds newErr into the state's running completion (SuppressedError chaining).
func (vm *VM) recordAsyncDisposeError(state value.Value, newErr value.Value) error {
	hasErr, err := vm.getMember(state.Ref(), "hasError")
	if err != nil {
		return err
	}
	prior, err := vm.getMember(state.Ref(), "error")
	if err != nil {
		return err
	}
	merged, err := vm.mergeDisposeError(vm.toBoolean(hasErr), prior, newErr)
	if err != nil {
		return err
	}
	if err := vm.setMember(state.Ref(), "error", merged); err != nil {
		return err
	}
	return vm.setMember(state.Ref(), "hasError", value.True)
}

// hostAsyncDisposeContinue is the await continuation: bound args are (state, isRejectFlag), the call arg
// is the awaited value (a rejection reason when isRejectFlag is 1). It folds a rejection into the
// completion, then resumes the reverse disposal loop.
func hostAsyncDisposeContinue(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	state := arg(args, 0)
	if vm.toBoolean(arg(args, 1)) { // the awaited dispose call rejected
		if err := vm.recordAsyncDisposeError(state, arg(args, 2)); err != nil {
			return value.Undefined, err
		}
	}
	return value.Undefined, vm.asyncDisposeAdvance(state)
}

// ── install ──────────────────────────────────────────────────────────────────────

// installDisposableStacks sets up DisposableStack and AsyncDisposableStack: prototypes, methods, the
// `disposed` getter, @@toStringTag, the @@dispose/@@asyncDispose aliases, and the constructors.
func (vm *VM) installDisposableStacks() error {
	vm.asyncDisposeContinueFn, _ = vm.DefineHostFunc(hostAsyncDisposeContinue)

	if err := vm.installOneDisposableStack(false); err != nil {
		return err
	}
	return vm.installOneDisposableStack(true)
}

func (vm *VM) installOneDisposableStack(async bool) error {
	name, tag := "DisposableStack", "DisposableStack"
	methods := map[string]HostFunc{
		"use": hostDisposableStackUse, "adopt": hostDisposableStackAdopt,
		"defer": hostDisposableStackDefer, "move": hostDisposableStackMove,
		"dispose": hostDisposableStackDispose,
	}
	disposeName, disposeSym := "dispose", vm.symDispose
	disposedGetter := hostDisposableStackDisposed
	lengths := map[string]int{"use": 1, "adopt": 2, "defer": 1, "move": 0, "dispose": 0}
	if async {
		name, tag = "AsyncDisposableStack", "AsyncDisposableStack"
		methods = map[string]HostFunc{
			"use": hostAsyncDisposableStackUse, "adopt": hostAsyncDisposableStackAdopt,
			"defer": hostAsyncDisposableStackDefer, "move": hostAsyncDisposableStackMove,
			"disposeAsync": hostAsyncDisposableStackDisposeAsync,
		}
		disposeName, disposeSym = "disposeAsync", vm.symAsyncDispose
		disposedGetter = hostAsyncDisposableStackDisposed
		lengths = map[string]int{"use": 1, "adopt": 2, "defer": 1, "move": 0, "disposeAsync": 0}
	}

	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	if async {
		vm.asyncDisposableStackProto = proto.Ref()
	} else {
		vm.disposableStackProto = proto.Ref()
	}
	if err := vm.defineMethods(proto, methods); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), lengths); err != nil {
		return err
	}
	// The @@dispose / @@asyncDispose method IS the same function object as dispose / disposeAsync.
	disposeFn, err := vm.getMember(proto.Ref(), disposeName)
	if err != nil {
		return err
	}
	if disposeSym != 0 {
		if err := vm.defineOwnProp(proto.Ref(), disposeSym, disposeFn, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
	}
	// `disposed` accessor getter.
	getter, err := vm.DefineHostFunc(disposedGetter)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(getter.Ref(), "get disposed"); err != nil {
		return err
	}
	if err := vm.setFuncLength(getter.Ref(), 0); err != nil {
		return err
	}
	vm.markNonConstructor(getter)
	disposedKey, err := vm.internPropKey("disposed")
	if err != nil {
		return err
	}
	if err := vm.defineAccessor(proto.Ref(), disposedKey, getter, value.Undefined, value.PropConfigurable); err != nil {
		return err
	}
	if err := vm.setToStringTag(proto.Ref(), tag); err != nil {
		return err
	}

	ctor := hostDisposableStackCtor
	if async {
		ctor = hostAsyncDisposableStackCtor
	}
	ctorVal, err := vm.installCtor(name, proto, ctor, nil)
	if err != nil {
		return err
	}
	return vm.setFuncLength(ctorVal.Ref(), 0)
}
