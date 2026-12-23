package runtime

// ShadowRealm (built-ins/ShadowRealm): a realm whose code runs against its own global and intrinsics,
// with a hard value boundary: only primitives and callables cross. evaluate() runs a Script in the shadow
// realm; a callable result comes back as a WrappedFunction that forwards calls across the boundary.
// Built on the realm substrate (realm.go): the shadow realm is a CreateRealm whose global is held by the
// instance.

import (
	"math"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

const shadowRealmSlot = "\x00ShadowRealmGlobal" // private slot: the instance's shadow-realm global ref

func (vm *VM) installShadowRealm() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.installCtor("ShadowRealm", proto, hostShadowRealmCtor, nil)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(ctor.Ref(), 0); err != nil {
		return err
	}
	if err := vm.defineMethods(proto, map[string]HostFunc{
		"evaluate":    hostShadowRealmEvaluate,
		"importValue": hostShadowRealmImportValue,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(proto.Ref(), map[string]int{"evaluate": 1, "importValue": 2}); err != nil {
		return err
	}
	return vm.setToStringTag(proto.Ref(), "ShadowRealm")
}

// hostShadowRealmCtor is `new ShadowRealm()`: requires construct (new.target), builds a fresh realm,
// and stores its global on the instance. `this` is already created from new.target.prototype.
func hostShadowRealmCtor(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("ShadowRealm"); err != nil { // step 1: no new.target → TypeError
		return value.Undefined, err
	}
	g, err := vm.CreateRealm()
	if err != nil {
		return value.Undefined, err
	}
	k, err := vm.internPropKey(shadowRealmSlot)
	if err != nil {
		return value.Undefined, err
	}
	return value.Undefined, vm.addPrivate(this.Ref(), k, g)
}

// shadowRealmGlobal returns the global ref of `this`'s shadow realm, or 0 if this is not a ShadowRealm.
func (vm *VM) shadowRealmGlobal(this value.Value) uint32 {
	if !this.IsObjectLike() {
		return 0
	}
	k, err := vm.internPropKey(shadowRealmSlot)
	if err != nil {
		return 0
	}
	if box, ok := vm.privateEntry(this.Ref(), k); ok {
		if g := vm.readBox(box); g.IsObjectLike() {
			return g.Ref()
		}
	}
	return 0
}

func hostShadowRealmEvaluate(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	realmGlobal := vm.shadowRealmGlobal(this)
	if realmGlobal == 0 {
		return value.Undefined, vm.throwType("ShadowRealm.prototype.evaluate called on a non-ShadowRealm")
	}
	src := arg(args, 0)
	if !src.IsString() {
		return value.Undefined, vm.throwType("ShadowRealm.prototype.evaluate expects a string")
	}
	if err := vm.ensureCanCompileStrings(); err != nil { // HostEnsureCanCompileStrings(callerRealm, evalRealm)
		return value.Undefined, err
	}
	// Parse+compile in the caller realm: a parse error is a caller-realm SyntaxError (NOT wrapped).
	e, ok := evalCacheGet(evalCacheKey{src: vm.toString(src), disabled: vm.disabled})
	if !ok {
		prog, perr := parser.Parse("<ShadowRealm>", vm.toString(src), vm.ParseOptions()...)
		if perr != nil {
			return vm.throwCompileError(perr, 0, 0)
		}
		a, cerr := compiler.Compile(prog)
		if cerr != nil {
			return vm.throwCompileError(cerr, 0, 0)
		}
		e = &evalCacheEntry{art: a}
		evalCachePut(evalCacheKey{src: vm.toString(src), disabled: vm.disabled}, e)
	}
	home := vm.globalObj // the realm evaluate() was called from
	saved := vm.holdRealm()
	vm.loadRealm(vm.realmsByGlobal[realmGlobal])
	res, rerr := vm.runArtFresh(e)
	vm.restoreRealm(&saved)
	if rerr != nil { // a runtime abrupt completion does NOT cross the boundary — it becomes a TypeError
		return value.Undefined, vm.throwType("ShadowRealm evaluate threw")
	}
	// Wrapping the result can itself fail (a non-callable result, or a throwing name/length getter);
	// such a failure is also reported as a caller-realm TypeError, not the underlying error.
	wrapped, werr := vm.getWrappedValue(home, realmGlobal, res)
	if werr != nil {
		return value.Undefined, vm.throwType("ShadowRealm evaluate result could not be wrapped")
	}
	return wrapped, nil
}

// runArtFresh runs a compiled artifact as Script code against the current realm's global, building a
// fresh module each call (the moduleByArt cache is realm-specific and would leak a scope across
// realms). Returns the completion value.
//
// `new Function` must produce a distinct evaluation each call: corpus files (the
// private-*-brand-check-multiple-evaluations-of-class-function-ctor family, Function.prototype.{apply,call}
// S15.3.4.x_A8_T6, wellKnownIntrinsicObjects.js) construct the same source twice and require two
// classes with different private brands, and the shared evalUnit path memoizes the module by artifact.
func (vm *VM) runArtFresh(e *evalCacheEntry) (value.Value, error) {
	m, err := vm.buildModule(e.art, vm.globalObj, true)
	if err != nil {
		return value.Undefined, err
	}
	caller := vm.curMid
	mid := vm.registerModule(m)
	vm.setOrigin(mid, unitOrigin{evalFrom: caller + 1})
	vm.perfBasicUnit(mid)
	return vm.runEvalModule(mid)
}

// getWrappedValue is the realm boundary (spec GetWrappedValue): a primitive crosses unchanged; a
// callable becomes a WrappedFunction living in `home` that forwards to the target running in
// targetRealm; any other object throws a TypeError. Used for evaluate results and call arg/return wrapping.
func (vm *VM) getWrappedValue(home, targetRealm uint32, v value.Value) (value.Value, error) {
	if !v.IsObjectLike() { // primitive (string/number/bool/undefined/null/symbol/bigint) crosses as-is
		return v, nil
	}
	if v.IsFunction() {
		return vm.newWrappedFunction(v, home, targetRealm)
	}
	return value.Undefined, vm.throwType("cannot pass a non-primitive, non-callable value across the realm boundary")
}

// newWrappedFunction builds a WrappedFunction exotic living in realm `home`, wrapping target (which
// runs in realm targetRealm). It copies the target's name and length per CopyNameAndLength.
func (vm *VM) newWrappedFunction(target value.Value, home, targetRealm uint32) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	// WrappedFunctionCreate step 5: obj.[[Prototype]] is callerRealm.[[Intrinsics]].[[%Function.prototype%]]
	// — the realm the WRAPPER lives in (`home`), which is NOT the running realm when callWrapped wraps an
	// ARGUMENT inward (home is then the target realm while the caller's realm is still active).
	fp := vm.funcProto
	if rf, ok := vm.realmsByGlobal[home]; ok && rf.funcProto != 0 {
		fp = rf.funcProto
	}
	if fp != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, fp)
	}
	cell, err := vm.mem.Alloc(value.TagWrappedFunc, value.WFBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(cell, value.WFTargetOff, target.Ref())
	vm.writeU32(cell, value.WFHomeOff, home)
	vm.writeU32(cell, value.WFTargetRealmOff, targetRealm)
	vm.setObjInternal(obj.Ref(), cell)
	w := value.NewFunction(obj.Ref())
	if err := vm.copyNameAndLength(w, target); err != nil { // accessing target.length/name may throw → TypeError
		return value.Undefined, err
	}
	return w, nil
}

// copyNameAndLength gives the wrapper own length/name data props copied from target (non-writable,
// non-enumerable, configurable). A throwing length/name getter (e.g. a revoked proxy) propagates.
//
// Steps 3-4 are ? HasOwnProperty(Target, "length") then ? Get, both observable: a Proxy target answers
// them through its traps and a revoked one throws (hasOwnProperty below, not the trap-blind hasOwnProp).
// Step 4.b.i keeps a +Inf length as +Inf (truncating it through an int64 is undefined in Go); -Inf, NaN
// and anything <= 0 become 0 (ToIntegerOrInfinity then max(_ - argCount, 0), with argCount 0).
func (vm *VM) copyNameAndLength(w, target value.Value) error {
	length := 0.0
	has, herr := vm.hasOwnProperty(target.Ref(), vm.mustKey("length"))
	if herr != nil {
		return herr
	}
	if has {
		lv, err := vm.getMemberValue(target, vm.mustKey("length"))
		if err != nil {
			return err
		}
		if lv.IsNumber() {
			n := lv.Number()
			if math.IsInf(n, 1) {
				length = n
			} else if t := math.Trunc(n); t > 0 {
				length = t
			}
		}
	}
	if err := vm.defineOwnProp(w.Ref(), vm.mustKey("length"), value.Number(length), value.PropConfigurable); err != nil {
		return err
	}
	name := ""
	nv, err := vm.getMemberValue(target, vm.mustKey("name")) // step 6: ? Get(Target, "name") — proxy-aware
	if err != nil {
		return err
	}
	if nv.IsString() {
		name = vm.toString(nv)
	}
	nameV, err := vm.AllocString(name)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(w.Ref(), vm.mustKey("name"), nameV, value.PropConfigurable)
}

// callWrapped invokes a WrappedFunction (cell wfCell): wrap each argument into the target's realm,
// run the target there, then wrap the return back into the home realm. A non-primitive, non-callable
// argument/return throws a TypeError; a throw from the target becomes a TypeError in the home realm.
func (vm *VM) callWrapped(wfCell uint32, args []value.Value) (value.Value, error) {
	target := value.NewFunction(vm.readU32(wfCell, value.WFTargetOff))
	home := vm.readU32(wfCell, value.WFHomeOff)
	targetRealm := vm.readU32(wfCell, value.WFTargetRealmOff)

	// A wrapped function's [[Realm]] is `home` (WrappedFunctionCreate), so its whole [[Call]] runs with
	// that realm current (10.3.1): every boundary TypeError comes from the realm the wrapper lives in.
	outer := vm.holdRealm()
	if r, ok := vm.realmsByGlobal[home]; ok {
		vm.loadRealm(r)
	}
	defer vm.restoreRealm(&outer)

	wrappedArgs := make([]value.Value, len(args))
	for i, a := range args { // wrap each argument INTO the target's realm
		wa, err := vm.getWrappedValue(targetRealm, home, a)
		if err != nil {
			return value.Undefined, err
		}
		wrappedArgs[i] = wa
	}
	// Run the target in its own realm so its global accesses resolve against the right global.
	saved := vm.holdRealm()
	if r, ok := vm.realmsByGlobal[targetRealm]; ok {
		vm.loadRealm(r)
	}
	res, cerr := vm.Call(target, value.Undefined, wrappedArgs)
	vm.restoreRealm(&saved)
	if cerr != nil {
		return value.Undefined, vm.throwType("WrappedFunction target threw")
	}
	return vm.getWrappedValue(home, targetRealm, res) // wrap the return back INTO the home realm
}

// hostShadowRealmImportValue is ShadowRealm.prototype.importValue (28.2.3.3): steps 1-4
// (ValidateShadowRealmObject, ToString(specifier), the exportName string check) are `?`, synchronous
// abrupt completions before any promise capability exists. Only RealmImportValue (28.2.3.3.1) turns
// every JS-observable failure (resolution, parse, evaluation, missing export) into a rejection of the
// returned promise; steps 8-17 route it through the boundary's %ThrowTypeError%.
func hostShadowRealmImportValue(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	realmGlobal := vm.shadowRealmGlobal(this)
	if realmGlobal == 0 {
		return value.Undefined, vm.throwType("ShadowRealm.prototype.importValue called on a non-ShadowRealm")
	}
	specV, serr := vm.toStringErr(arg(args, 0))
	if serr != nil {
		return value.Undefined, serr
	}
	if !arg(args, 1).IsString() {
		return value.Undefined, vm.throwType("ShadowRealm.prototype.importValue: bindingName must be a string")
	}
	home := vm.globalObj // callerRealm: where the returned promise + the wrapped result value live
	prom, promCell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	wrapped, ierr := vm.shadowRealmImportValue(realmGlobal, specV, vm.toString(arg(args, 1)), home)
	if ierr != nil {
		if _, ok := ierr.(*ThrownError); !ok {
			return value.Undefined, ierr // engine fault
		}
		// RealmImportValue step 17: the inner promise's rejection handler is callerRealm's
		// %ThrowTypeError% — every failure crosses the boundary as a single generic TypeError, not the
		// underlying SyntaxError/Test262Error/whatever the target module actually threw.
		te, terr := vm.newError("TypeError", "ShadowRealm.prototype.importValue failed")
		if terr != nil {
			return value.Undefined, terr
		}
		vm.rejectPromise(promCell, te)
		return prom, nil
	}
	if rerr := vm.resolvePromise(promCell, wrapped); rerr != nil {
		return value.Undefined, rerr
	}
	return prom, nil
}

// shadowRealmImportValue is RealmImportValue's load-and-get: it resolves and evaluates specifier in
// realmGlobal's realm (resolveModule runs with that realm active, as in hostShadowRealmEvaluate), reads
// exportName off the namespace (a HasOwnProperty miss is the ExportGetter's TypeError, folded into the
// *ThrownError) and wraps the value across the boundary into home. Every failure comes back as a
// *ThrownError; the caller reduces all of them to one caller-realm TypeError.
//
// It does not handle a top-level-await dependency of the imported module (resolveModule can return its
// evaluation promise rather than a namespace): the non-blocking fix belongs with opRequireModule's own
// async handling, not a second copy of it here.
func (vm *VM) shadowRealmImportValue(realmGlobal uint32, specifier, exportName string, home uint32) (value.Value, error) {
	saved := vm.holdRealm()
	vm.loadRealm(vm.realmsByGlobal[realmGlobal])
	ns, rerr := vm.resolveModule(vm.currentReferrer(), specifier, true, nil) // dynamic-import()-shaped root: run the static link check too; ShadowRealm.importValue takes no attributes
	var result value.Value
	if rerr == nil {
		keyRef, kerr := vm.internPropKey(exportName)
		if kerr != nil {
			rerr = kerr
		} else if has, herr := vm.hasOwnProperty(ns.Ref(), keyRef); herr != nil {
			rerr = herr
		} else if !has {
			rerr = vm.makeThrow("TypeError", "ShadowRealm.prototype.importValue: no export named '"+exportName+"'")
		} else {
			var val value.Value
			if val, rerr = vm.getMemberValue(ns, keyRef); rerr == nil {
				result, rerr = vm.getWrappedValue(home, realmGlobal, val)
			}
		}
	}
	vm.restoreRealm(&saved)
	if rerr != nil {
		return value.Undefined, rerr
	}
	return result, nil
}
