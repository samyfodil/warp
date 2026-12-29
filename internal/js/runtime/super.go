package runtime

// Construction protocol and `super` runtime — the class `extends`/`super` machinery.
//
// `new C(args)` and `super(args)` both go through vm.construct(ctor, args, newTarget). A BASE
// constructor (an ordinary function, or a class with no `extends`) has its `this` created up front
// with newTarget.prototype; a DERIVED constructor starts with `this` uninitialized (a TDZ marked by
// the KindMissing sentinel) — super() is what creates and binds it, threading the SAME newTarget
// down so the eventual base constructor uses the most-derived prototype. A `super.x` lookup starts
// at the running function's [[HomeObject]].[[Prototype]] with `this` as the receiver; the running
// function value and new.target ride the call frame's metadata slots (UsesSuper functions only).

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// throwRef builds a ReferenceError throw (the derived-`this` TDZ violations).
func (vm *VM) throwRef(msg string) error {
	return &ThrownError{Value: mustError(vm, "ReferenceError", msg)}
}

// V8's errors for a derived constructor's `this` before super() runs, and for a second super().
const (
	superNotCalled     = "Must call super constructor in derived class before accessing 'this' or returning from derived constructor"
	superAlreadyCalled = "Super constructor may only be called once"
)

// notSuperConstructor is V8's TypeError for a super() whose super constructor, the running
// constructor's [[Prototype]] proto (0 for null), cannot construct: it names that function as compiled,
// or another object as NoSideEffectsToString does, and the running function fn as compiled.
func (vm *VM) notSuperConstructor(proto uint32, fn string) error {
	var name string
	if proto != 0 {
		if vm.isPlainFunction(proto) {
			name = vm.functionName(proto)
		} else {
			name = vm.NoSideEffectsToString(vm.refValue(proto))
		}
	}
	if name == "" {
		name = "null"
	}
	if fn == "" {
		return vm.throwType("Super constructor " + name + " of anonymous class is not a constructor")
	}
	return vm.throwType("Super constructor " + name + " of " + fn + " is not a constructor")
}

// holeError is the ReferenceError of the instruction at s finding the binding it reads or writes in its
// dead zone, naming it as V8 does (FuncProto.HoleName); the binding "this" is a derived constructor's.
func (vm *VM) holeError(s errSite) error {
	name := "a lexical binding"
	if k, ok := s.art.Funcs[s.idx].HoleName(s.ip); ok {
		if n, ok := vm.propName(k); ok {
			if n == "this" {
				return vm.throwRef(superNotCalled)
			}
			name = "'" + n + "'"
		}
	}
	return vm.throwRef("Cannot access " + name + " before initialization")
}

// ordinaryCreateFromConstructor allocates the instance for a base construction: a fresh object whose
// [[Prototype]] is newTarget.prototype (the most-derived prototype), or the default object prototype
// when newTarget has no object .prototype.
func (vm *VM) ordinaryCreateFromConstructor(newTarget, ctor value.Value) (value.Value, error) {
	return vm.ordinaryCreateSized(newTarget, ctor, value.ObjBodySize)
}

// ordinaryCreateSized is ordinaryCreateFromConstructor with the object cell's body size: an exotic
// constructor whose instances seldom gain an own property passes value.ExoObjBodySize. The prototype
// is read before the object exists (GetPrototypeFromConstructor, then OrdinaryObjectCreate): the read
// can run JS that collects, and an object allocated first would be held by nothing through it.
func (vm *VM) ordinaryCreateSized(newTarget, ctor value.Value, bodySize uint32) (value.Value, error) {
	p, err := vm.protoFromConstructor(newTarget, ctor)
	if err != nil {
		return value.Undefined, err
	}
	mark := vm.holdRoots(p)
	obj, err := vm.newObjectSized(bodySize)
	vm.releaseRoots(mark)
	if err != nil {
		return value.Undefined, err
	}
	if p.IsObjectLike() {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, p.Ref())
	}
	return obj, nil
}

// protoFromConstructor is GetPrototypeFromConstructor: newTarget.prototype when it is an object, else
// the default; a non-object leaves a new object's default prototype.
func (vm *VM) protoFromConstructor(newTarget, ctor value.Value) (value.Value, error) {
	if !newTarget.IsObjectLike() {
		return value.Undefined, nil
	}
	if p, ok := vm.hostCtorProto(newTarget.Ref()); ok {
		return value.NewObject(p), nil
	}
	proto, err := vm.getMemberValue(newTarget, vm.protoKeyRef()) // Get(newTarget,"prototype") — runs an accessor, propagates an abrupt one
	if err != nil {
		return value.Undefined, err
	}
	if proto.IsObjectLike() {
		return proto, nil
	}
	// newTarget.prototype is not an object: GetPrototypeFromConstructor step 3.a resolves the
	// intrinsic default proto in newTarget's REALM — and that step is `?`, so a newTarget whose own
	// .prototype getter just revoked it throws out of GetFunctionRealm here rather than falling back.
	// Cross-realm resolves there first; same realm (intrinsicDefaultProto returns 0) falls back to the
	// constructor's own .prototype — e.g. %WeakRef.prototype% when newTarget is a same-realm subclass
	// with a non-object prototype.
	p, err := vm.intrinsicDefaultProto(newTarget, ctor)
	if err != nil {
		return value.Undefined, err
	}
	if p != 0 {
		return value.NewObject(p), nil
	}
	if ctor.IsObjectLike() {
		if cp, _ := vm.getProp(ctor.Ref(), vm.protoKeyRef()); cp.IsObjectLike() {
			return cp, nil
		}
	}
	return value.Undefined, nil
}

// hostCtorProto answers Get(ctor, "prototype") for a host constructor whose own "prototype" is a
// non-writable, non-configurable data property holding an object -- every builtin constructor's -- so
// no step can observe or change it: the read is the entry's value, and the value never changes. The
// answer is cached per constructor ref (vm.ctorProtoCache), and the cache is dropped at every
// collection, so a ref freed and reused cannot hit a stale entry. Anything else (a JS function, a
// writable or accessor prototype, a proxy) answers false and takes the generic Get.
func (vm *VM) hostCtorProto(ref uint32) (uint32, bool) {
	if p, ok := vm.ctorProtoCache[ref]; ok {
		return p, true
	}
	cell := vm.objInternal(ref)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return 0, false
	}
	entryCell, eOff, flags, found := vm.ownEntry(ref, vm.protoKeyRef())
	if !found || flags&(value.PropWritable|value.PropConfigurable|value.PropAccessor) != 0 {
		return 0, false
	}
	v := vm.entryValue(entryCell, eOff)
	if !v.IsObjectLike() {
		return 0, false
	}
	if vm.ctorProtoCache == nil {
		vm.ctorProtoCache = map[uint32]uint32{}
	}
	vm.ctorProtoCache[ref] = v.Ref()
	return v.Ref(), true
}

// intrinsicDefaultProto resolves the default [[Prototype]] for a construction whose newTarget has no
// object .prototype: the same-named constructor's prototype in newTarget's realm (e.g. the realm's
// %Error.prototype%), or that realm's %Object.prototype% as a last resort. Returns 0 to keep the
// default (current realm) prototype. Only reached on the rare non-object-prototype path. The error is
// GetFunctionRealm 10.2.5 step 3.a — newTarget is a revoked proxy.
func (vm *VM) intrinsicDefaultProto(newTarget, ctor value.Value) (uint32, error) {
	realmGlobal, err := vm.getFunctionRealm(newTarget)
	if err != nil {
		return 0, err
	}
	if realmGlobal == 0 || realmGlobal == vm.globalObj {
		return 0, nil // same as the current realm → existing default object prototype is already correct
	}
	rf, haveRealm := vm.realmsByGlobal[realmGlobal]
	// Nested intrinsics (Intl.NumberFormat, …) are not reachable by top-level name, so resolve them
	// from the target realm's snapshot by matching the constructor's identity in the current realm.
	if haveRealm && ctor.IsFunction() {
		if p := vm.nestedIntrinsicProto(ctor.Ref(), rf); p != 0 {
			return p, nil
		}
	}
	if ctor.IsFunction() {
		if nameV, err := vm.getMember(ctor.Ref(), "name"); err == nil && nameV.IsString() {
			if c, _ := vm.getProp(realmGlobal, vm.mustKey(vm.toString(nameV))); c.IsObjectLike() {
				if p, _ := vm.getProp(c.Ref(), vm.mustKey("prototype")); p.IsObjectLike() {
					return p.Ref(), nil
				}
			}
		}
	}
	if haveRealm { // fall back to newTarget realm's %Object.prototype%
		return rf.objectProto, nil
	}
	return 0, nil
}

// nestedIntrinsicProto maps an Intl constructor (identified by its current-realm value) to the matching
// %X.prototype% in another realm's snapshot — the realm-correct default proto these constructors get
// when newTarget.prototype is not an object.
func (vm *VM) nestedIntrinsicProto(ctorRef uint32, rf *realmFields) uint32 {
	switch ctorRef {
	case vm.numberFormatCtor.Ref():
		return rf.numberFormatProto
	case vm.dateTimeFormatCtor.Ref():
		return rf.dateTimeFormatProto
	case vm.localeCtor.Ref():
		return rf.localeProto
	case vm.listFormatCtor.Ref():
		return rf.listFormatProto
	case vm.pluralRulesCtor.Ref():
		return rf.pluralRulesProto
	case vm.collatorCtor.Ref():
		return rf.collatorProto
	case vm.relativeTimeFormatCtor.Ref():
		return rf.relativeTimeFormatProto
	case vm.displayNamesCtor.Ref():
		return rf.displayNamesProto
	case vm.durationFormatCtor.Ref():
		return rf.durationFormatProto
	case vm.segmenterCtor.Ref():
		return rf.segmenterProto
	}
	return 0
}

// construct performs [[Construct]]: build (or, for a derived class, let super() build) an instance of
// ctor with args and the given newTarget. Used by both `new C(args)` (newTarget = C) and `super(args)`
// (newTarget inherited from the active construction).
func (vm *VM) construct(ctor value.Value, args []value.Value, newTarget value.Value) (value.Value, error) {
	if !ctor.IsFunction() {
		return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
	}
	cell := vm.objInternal(ctor.Ref()) // function value -> object -> [[Call]] cell
	if cell == 0 {
		// A function-tagged value with no [[Call]] cell is not callable/constructable — e.g.
		// %Function.prototype%, which is the super-constructor of a `class extends null` (super()
		// there must throw, per IsConstructor(func) is false).
		return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
	}
	tag := vm.mem.Cell(mem.Ref(cell)).Tag
	if tag == value.TagProxy { // a constructor proxy: divert to the construct trap
		return vm.proxyConstruct(vm.readU32(cell, value.ProxyTargetOff), vm.readU32(cell, value.ProxyHandlerOff), args, newTarget)
	}
	if tag == value.TagWrappedFunc { // a ShadowRealm wrapped function has no [[Construct]]
		return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
	}
	if vm.isMarkedNonConstructor(ctor.Ref()) { // a marked non-constructor (e.g. a combinator element fn)
		return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
	}
	if tag == value.TagBound { // bound-function [[Construct]]: Construct(target, boundArgs ++ args, newTarget)
		target := value.NewFunction(vm.readU32(cell, value.BoundTargetOff))
		boundArgs := vm.appendBoundArgs(nil, cell)
		nt := newTarget
		if newTarget.IsObjectLike() && newTarget.Ref() == ctor.Ref() { // SameValue(F, newTarget) → target
			nt = target
		}
		return vm.construct(target, append(boundArgs, args...), nt)
	}
	// Host and bound constructors: create `this` from newTarget.prototype, invoke through vm.Call
	// (which routes host/bound), and apply the return-override (a returned object wins; e.g. Array
	// returns a fresh array, Error populates the created `this` and returns undefined).
	if tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
		// A host function is a constructor unless flagged non-constructor (a plain builtin method,
		// static, getter, or global function); `new` on those throws. (Bound functions — tag !=
		// TagFuncCell — keep their existing construct behavior.)
		if tag == value.TagFuncCell && !vm.hostConstructable(cell) {
			return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
		}
		// A self-this host ctor (DataView/Promise) runs OrdinaryCreateFromConstructor itself, AFTER its
		// argument validation, so a throwing newTarget.prototype getter isn't observed too early. It is
		// passed `this = undefined` and MUST return the object it creates (the return-override picks it up).
		selfThis := tag == value.TagFuncCell && vm.hostSelfCreatesThis(cell)
		var thisObj value.Value
		if !selfThis {
			var cerr error
			thisObj, cerr = vm.ordinaryCreateFromConstructor(newTarget, ctor)
			if cerr != nil {
				return value.Undefined, cerr
			}
		}
		saved := vm.pendingNewTarget
		vm.pendingNewTarget = newTarget // the host-call site hands this to ctor, and to nothing else
		// Only this frame holds the instance: an embedder's constructor that calls into JS lets a
		// collection run, which must find it rooted.
		locals := vm.PushHostLocal(thisObj)
		res, err := vm.Call(ctor, thisObj, args)
		vm.TruncateHostLocals(locals)
		vm.pendingNewTarget = saved
		if err != nil {
			return value.Undefined, err
		}
		if res.IsObjectLike() {
			return res, nil
		}
		return thisObj, nil
	}

	target := vm.readU32(cell, value.FuncTargetOff) // packed (module, index) ref
	callee := vm.protoRef(target)
	// Generator/async functions have no [[Construct]]; nor do arrows, concise methods, and accessors
	// (all carry NoPrototype — only ordinary functions and class constructors are constructable).
	if callee.IsGenerator || callee.IsAsync || callee.NoPrototype {
		return value.Undefined, vm.typeErr(vm.defaultCallSite(ctor) + " is not a constructor")
	}

	// Base: create `this` now (10.2.2 step 3). Derived: `this` is uninitialized (TDZ) until super()
	// binds it.
	thisVal := value.Missing(0)
	if !callee.DerivedCtor {
		bodySize := uint32(value.ObjBodySize)
		first := false
		if newTarget == ctor && (callee.FieldInit == 0 || callee.FieldInitsInBody) {
			first = vm.readU32(cell, value.FuncFlagsOff)>>value.FuncFlagCtorCapShift == 0
			bodySize = value.PlainBodySize(vm.ctorInstanceCap(cell, target))
		} else if newTarget != ctor {
			bodySize = value.PlainBodySize(vm.derivedInstanceCap(newTarget))
		}
		t, err := vm.ordinaryCreateSized(newTarget, ctor, bodySize)
		if err != nil {
			return value.Undefined, err
		}
		if first {
			if err := vm.nameInitialProto(t.Ref(), ctor); err != nil {
				return value.Undefined, err
			}
		}
		// The instance takes the root of the prototype new.target gave it; each store of the
		// constructor then transitions. A host constructor's instance is left unshaped: most get an
		// internal cell, which demotes.
		if vm.shapes {
			vm.stampRoot(t.Ref())
			if newTarget == ctor {
				vm.noteCtorShape(cell, t.Ref())
			}
		}
		if newTarget != ctor {
			vm.noteDerived(newTarget, t.Ref())
		}
		thisVal = t
	}
	// 10.2.2 step 4 is PrepareForOrdinaryCall, whose step 5 sets calleeContext's Realm to F.[[Realm]]:
	// [[Construct]] switches realms exactly as [[Call]] does (bindArgsAndDispatch has the same block).
	// A cross-realm constructor runs its body under its OWN realm: a free global in it resolves against
	// F.[[Realm]]'s global (built-ins/RegExp/prototype/Symbol.split/splitter-proto-from-ctor-realm.js).
	// After step 3 (whose Get(newTarget,"prototype") getter must see the caller's realm), before step 6.
	//
	// popCalleeContext is step 9 — "Remove calleeContext … and restore callerContext" — and it comes
	// BEFORE steps 10.c/12, so the derived-constructor "returned a primitive" TypeError and the
	// "super() was never called" ReferenceError belong to the CALLER's realm, not the constructor's
	// (built-ins/Function/internals/Construct/derived-{return-val,this-uninitialized}-realm.js). The
	// deferred call is the safety net for the abrupt exits between here and there; it is idempotent, so
	// the explicit one at step 9 wins.
	popCalleeContext := func() {}
	if vm.realmsByGlobal != nil {
		mark := vm.realmSaveMark()
		savedRealm, swapped := vm.calleeRealmSwitch(ctor)
		popped := false
		popCalleeContext = func() {
			if popped {
				return
			}
			popped = true
			vm.realmSaveRelease(mark)
			if swapped {
				vm.restoreCallerRealm(savedRealm)
			}
		}
		defer popCalleeContext()
	}
	if !callee.DerivedCtor {
		// Base class: run the instance-field initializers (their own closure, new.target undefined)
		// before the constructor body. A derived class runs them inside super() instead.
		if callee.FieldInit != 0 && !callee.FieldInitsInBody {
			if ferr := vm.runFieldInit(ctor, thisVal); ferr != nil {
				return value.Undefined, ferr
			}
		}
	}

	if vm.useNative && callee.DerivedCtor && vm.baselineOwns(int(target)) {
		// A derived constructor on baseline code, whose frame holds `this` where super() binds it.
		cf, ok := vm.callCf(int(target))
		if ok {
			vm.markDerivedEnter(cell, target, callee)
			res, this, rerr := vm.runBaselineDerived(ctor, target, callee, newTarget, args, cf)
			popCalleeContext()
			if rerr != nil {
				return value.Undefined, rerr
			}
			return vm.derivedResult(res, this)
		}
	}
	if vm.useNative && !callee.DerivedCtor && !thisVal.IsMissing() {
		if cf, ok := vm.callCf(int(target)); ok {
			res, rerr := vm.runNativeCallee(ctor, target, callee, thisVal, newTarget, args, 0, 0, len(args), cf)
			if rerr != nil {
				return value.Undefined, rerr
			}
			if res.IsObjectLike() {
				return res, nil // an explicit object return overrides the instance
			}
			return thisVal, nil // a base ctor cannot rebind `this`, so the created object stands
		}
	}

	f, err := vm.pushFrame(frameSlots(callee))
	if err != nil {
		return value.Undefined, err
	}
	nargs := callee.NumParams
	if a := uint16(len(args)); a < nargs {
		nargs = a
	}
	for i := range nargs {
		vm.setReg(f, i, args[i])
	}
	for i := nargs; i < callee.NumParams; i++ {
		vm.setReg(f, i, value.Undefined)
	}
	if callee.UsesArguments {
		// Mirror bindArgsAndDispatch (func.go) and the dispatch OpCall arm's makeArguments: a MAPPED
		// (sloppy, simple-param) callee's parameter slots are boxed in f and shared with the matching
		// indices, so arguments[i] aliases the parameter binding.
		argv, aerr := vm.argumentsValue(callee, args, ctor, vm.mappedArgBoxes(f, callee, uint16(len(args))))
		if aerr != nil {
			vm.mem.PopFrame(f)
			return value.Undefined, aerr
		}
		vm.setReg(f, callee.ArgumentsReg, argv)
	}
	if callee.HasRest {
		rv, rerr := vm.restFromSlice(args, callee.NumParams)
		if rerr != nil {
			vm.mem.PopFrame(f)
			return value.Undefined, rerr
		}
		vm.setReg(f, callee.RestReg, rv)
	}
	vm.writeThis(f, callee.NumRegs, thisVal)
	vm.writeFuncObj(f, callee.NumRegs, ctor)
	if callee.UsesSuper || callee.UsesNewTarget {
		vm.writeNewTarget(f, callee.NumRegs, newTarget) // the constructor `new` invoked (threaded through super())
	}
	if e := vm.installFrameEnv(f, callee, callee.NumRegs, ctor); e != nil { // env-participating only (inert today)
		vm.mem.PopFrame(f)
		return value.Undefined, e
	}
	vm.writeCallRecord(f, callee.NumRegs, 0, 0, 0, 0)
	roots := vm.pushCtorRoot(f)
	defer vm.dropCtorRoots(roots) // a panic past dispatch
	mark := len(vm.entryArgs)
	if hasLegacyAccessors(callee) {
		vm.noteEntryArgs(f, args, 0, 0, len(args))
	}

	handlerBase := vm.handlerSP()
	res, rerr := vm.dispatch(f, int(target), int(callee.Entry), handlerBase)
	vm.dropEntryArgs(mark)
	vm.dropCtorRoots(roots)
	// A base ctor cannot rebind `this`, and its frame may no longer hold it where readThis looks: an
	// OSR entry re-pushes the frame in the native geometry, whose registers cover the bytecode `this`
	// slot. A derived ctor (a class ctor, never OSR-entered) reads what super() bound.
	finalThis := thisVal
	if callee.DerivedCtor {
		finalThis = vm.readThis(f, callee.NumRegs) // read before popping
	}
	if callee.DerivedCtor && callee.DerivedThisBoxReg != 0 {
		// This derived constructor exposes `this` to arrows, so `this` is canonical in the box: super()
		// (direct — which also refreshes the box — or from an arrow via OpSuperCallT) binds it there.
		if boxVal := vm.getReg(f, callee.DerivedThisBoxReg-1); boxVal.IsBox() {
			finalThis = vm.readBox(boxVal.Ref())
		}
	}
	vm.setHandlerSP(handlerBase)
	vm.mem.PopFrame(f)
	popCalleeContext() // step 9: the checks below are steps 10.c/12, in the CALLER's realm
	if rerr != nil {
		return value.Undefined, rerr
	}
	if callee.DerivedCtor {
		return vm.derivedResult(res, finalThis)
	}
	if res.IsObjectLike() {
		return res, nil // an explicit object return overrides the instance
	}
	return finalThis, nil
}

// derivedResult is a derived constructor's [[Construct]] result from its completion res and the
// `this` super() bound: an object returned overrides it. A derived constructor may only return
// undefined or an object; a primitive is a TypeError thrown HERE at the [[Construct]] boundary (step
// "If result.[[Value]] is not undefined"), after the body completes, so the constructor's own
// try/catch/finally never sees it. Returning without a successful super() is a ReferenceError.
func (vm *VM) derivedResult(res, this value.Value) (value.Value, error) {
	if res.IsObjectLike() {
		return res, nil
	}
	if res.Kind != value.KindUndefined {
		return value.Undefined, vm.throwType("Derived constructors may only return object or undefined")
	}
	if this.IsMissing() {
		return value.Undefined, vm.throwRef(superNotCalled)
	}
	return this, nil
}

// superCallThruBox is super() invoked from inside an arrow: the enclosing derived constructor's bits
// arrive as captured values rather than the running frame's metadata. ctorFunc carries the
// super-constructor (its [[Prototype]]) and the class's field-init; thisBox is the shared `this` binding
// (BindThisValue writes it). Spec order: construct FIRST (so a second super() still runs the
// super-constructor), THEN BindThisValue — which throws if `this` is already bound.
func (vm *VM) superCallThruBox(ctorFunc, thisBox, newTarget value.Value, args []value.Value, fn string) error {
	superCtorRef := uint32(0)
	if ctorFunc.IsObjectLike() {
		superCtorRef = vm.readU32(ctorFunc.Ref(), value.ObjProtoOff)
	}
	if superCtorRef == 0 || !vm.isConstructor(vm.refValue(superCtorRef)) {
		return vm.notSuperConstructor(superCtorRef, fn)
	}
	obj, err := vm.construct(value.NewFunction(superCtorRef), args, newTarget)
	if err != nil {
		return err
	}
	if !vm.readBox(thisBox.Ref()).IsMissing() { // BindThisValue: `this` already bound → super() twice
		return vm.throwRef(superAlreadyCalled)
	}
	vm.writeBox(thisBox.Ref(), obj) // bind the shared `this`
	return vm.runFieldInit(ctorFunc, obj)
}

// homeObject returns the [[HomeObject]] of a function value (0 if none) — the object a class member
// was defined on. super.x resolves on its [[Prototype]].
func (vm *VM) homeObject(fn value.Value) uint32 {
	if !fn.IsObjectLike() {
		return 0
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell {
		return 0
	}
	return vm.readU32(cell, value.FuncHomeOff)
}

// superProto returns the prototype object super.x starts its lookup from: the running function's
// [[HomeObject]].[[Prototype]] (0 when there is no home or it has no prototype).
func (vm *VM) superProto(frame mem.Ref, numRegs uint16) uint32 {
	home := vm.homeObject(vm.readFuncObj(frame, numRegs))
	if home == 0 {
		return 0
	}
	return vm.readU32(home, value.ObjProtoOff)
}

// superCall is the runtime of `super(args)` in a derived constructor: construct the super-constructor
// (the running function's [[Prototype]]) with the inherited new.target, bind the result as `this`
// (a ReferenceError if super() already ran), then run the derived class's instance-field initializers.
//
// `frame`/`numRegs` are the RUNNING frame. That is normally the derived constructor's own activation,
// but a direct eval — which SHARES the caller's `this` binding rather than copying it
// (GetThisEnvironment walks to the caller's function Environment Record) — executes `eval("super()")`
// on the eval <main>'s frame. vm.evalThis names the frame that really owns the binding then, so
// BindThisValue lands in the constructor's activation instead of dying with the eval's.
func (vm *VM) superCall(frame mem.Ref, numRegs uint16, args []value.Value) error {
	funcObj := vm.readFuncObj(frame, numRegs)
	superCtorRef := uint32(0)
	if funcObj.IsObjectLike() {
		superCtorRef = vm.readU32(funcObj.Ref(), value.ObjProtoOff)
	}
	if superCtorRef == 0 || !vm.isConstructor(vm.refValue(superCtorRef)) {
		var fn string
		if funcObj.IsObjectLike() {
			fn = vm.functionName(funcObj.Ref())
		}
		return vm.notSuperConstructor(superCtorRef, fn)
	}
	funcTarget := vm.readU32(vm.objInternal(funcObj.Ref()), value.FuncTargetOff) // packed (module, index)
	callee := vm.protoRef(funcTarget)
	// Which frame holds the `this` binding this super() binds, and whose registers DerivedThisBoxReg
	// indexes: the running frame (whose function is `callee` — funcObj is its own running value) unless
	// this super() is executing inside a direct eval that shares its caller's binding.
	bindFrame, bindProto := frame, callee
	if vm.evalThis.evalFrame != 0 && vm.evalThis.evalFrame == frame {
		bindFrame, bindProto = vm.evalThis.frame, vm.evalThis.proto
	}
	// Spec order: construct FIRST (so a repeated super() still runs the super-constructor's side effects),
	// THEN BindThisValue — which throws if `this` is already bound (super() called twice).
	obj, err := vm.construct(value.NewFunction(superCtorRef), args, vm.readNewTarget(frame, numRegs))
	if err != nil {
		return err
	}
	if !vm.readThis(bindFrame, bindProto.NumRegs).IsMissing() {
		return vm.throwRef(superAlreadyCalled)
	}
	vm.writeThis(bindFrame, bindProto.NumRegs, obj) // BindThisValue (step 8)
	if bindFrame != frame {
		// The eval's own frame keeps a copy so a plain `this` later in the eval source reads the value
		// just bound; the caller's frame above holds the binding both now agree on.
		vm.writeThis(frame, numRegs, obj)
	}
	// BindThisValue is step 8, InitializeInstanceElements step 10 — the binding is complete BEFORE any
	// field initializer runs. When this constructor exposes `this` to arrows, the BOX is the canonical
	// binding (construct reads the final `this` from it), so binding has to reach the box here and not
	// at the OpSuperCall's trailing refresh: a field initializer — or an arrow it calls, which is
	// exactly what `field = (probe = () => this, probe())` does — reads `this` through that box and
	// would otherwise still find the TDZ sentinel.
	if bindProto.DerivedThisBoxReg != 0 {
		if boxVal := vm.getReg(bindFrame, bindProto.DerivedThisBoxReg-1); boxVal.IsBox() {
			vm.writeBox(boxVal.Ref(), obj)
		}
	}
	// Run this class's instance-field initializers now (after super, before the rest of the body).
	if callee.FieldInit != 0 {
		// funcObj is the running (derived) constructor — its field-init closure was stashed on it at
		// class definition; run it with the freshly super()-bound `this`.
		return vm.runFieldInit(funcObj, obj)
	}
	return nil
}

// runFieldInit runs a class's instance field initializers: the closure stashed on the constructor at
// class definition (under PrivateFieldInitKey), called with the new instance as `this`. The closure
// carries the prototype as its [[HomeObject]] (super.x) and the per-evaluation private keys as
// upvalues. new.target is undefined (a plain call). A no-op if the constructor carries no field-init.
func (vm *VM) runFieldInit(ctor, this value.Value) error {
	if !ctor.IsObjectLike() {
		return nil
	}
	keyRef, err := vm.internPropKey(bytecode.PrivateFieldInitKey)
	if err != nil {
		return err
	}
	box, found := vm.privateEntry(ctor.Ref(), keyRef)
	if !found {
		return nil
	}
	_, cerr := vm.Call(vm.readBox(box), this, nil)
	return cerr
}

// superKeyOperand is a super member's key as it stands BEFORE ToPropertyKey: either a name-constant
// index (`super.x`, already a property key) or the raw evaluated value of a computed `super[expr]`.
// It is deliberately NOT resolved at the instruction boundary — see superRefBase.
type superKeyOperand struct {
	raw      value.Value // computed: the value of Expression, before ToPropertyKey
	nameIdx  uint16      // static: the name-constant index
	computed bool
}

// superNameKey / superComputedKey build the two forms of a super member key operand.
func superNameKey(nameIdx uint16) superKeyOperand { return superKeyOperand{nameIdx: nameIdx} }
func superComputedKey(raw value.Value) superKeyOperand {
	return superKeyOperand{raw: raw, computed: true}
}

// resolve performs the ToPropertyKey that GetValue/PutValue owe on a computed key. Its only caller is
// superGet/superSet, and only AFTER the reference's base is settled.
func (vm *VM) resolveSuperKey(k superKeyOperand) (uint32, error) {
	if k.computed {
		return vm.propKeyOf(k.raw)
	}
	keyRef, ok := vm.propKeyRef(k.nameIdx)
	if !ok {
		return 0, badNameIndex(k.nameIdx)
	}
	return keyRef, nil
}

// nullSuperError is the TypeError of a super reference whose base is null, naming the key as V8 does.
// A computed key is still unconverted (ToObject(base) comes first), so an object key, whose
// conversion would run user code, goes unnamed.
func (vm *VM) nullSuperError(k superKeyOperand, set bool) error {
	if k.computed {
		return vm.nullSuperKeyError(k.raw, set)
	}
	keyRef, ok := vm.propKeyRef(k.nameIdx)
	if !ok {
		return badNameIndex(k.nameIdx)
	}
	return vm.nullishNameError(value.Null, vm.mem.ReadString(keyRef), set)
}

// nullSuperKeyError is nullishKeyError for a super reference, which names Symbol.iterator like any
// other symbol.
func (vm *VM) nullSuperKeyError(key value.Value, set bool) error {
	if key.IsSymbol() {
		return vm.nullishNameError(value.Null, vm.symbolString(key), set)
	}
	return vm.nullishKeyError(value.Null, key, set)
}

// superRefBase performs the two steps MakeSuperPropertyReference owns: GetThisBinding (a derived
// constructor's `this` is in the TDZ until super() binds it) and GetSuperBase. Both belong to the
// creation of the Reference Record, so both precede the ToPropertyKey that a computed `super[expr]`
// needs — that coercion is step 3.c of GetValue/PutValue, which run only once the reference (and so
// its [[Base]]) is complete. A user `toString` on the key may therefore re-point the home object's
// prototype, and the already-captured base must win. sp == 0 means the super base is null/undefined.
func (vm *VM) superRefBase(frame mem.Ref, fn *bytecode.FuncProto) (value.Value, uint32, error) {
	this := vm.superThis(frame, fn)
	if this.IsMissing() {
		return value.Undefined, 0, vm.throwRef(superNotCalled)
	}
	return this, vm.superProto(frame, fn.NumRegs), nil
}

// superThis is GetThisBinding for a super reference in fn, running in frame: the `this` of the
// function GetThisEnvironment finds, which a derived constructor keeps in the box it shares with its
// arrows (FuncProto.DerivedThisBoxReg) and an arrow reads from that box or its enclosing function's
// (FuncRare.ThisUpval), its own frame holding the receiver it was called with.
func (vm *VM) superThis(frame mem.Ref, fn *bytecode.FuncProto) value.Value {
	if fn.DerivedThisBoxReg != 0 {
		if box := vm.getReg(frame, fn.DerivedThisBoxReg-1); box.IsBox() {
			return vm.readBox(box.Ref())
		}
	}
	if fn.Rare != nil && fn.Rare.ThisUpval != 0 {
		return vm.readBox(vm.upvalBoxAt(vm.currentUpvals(frame, fn.NumRegs), fn.Rare.ThisUpval-1))
	}
	return vm.readThis(frame, fn.NumRegs)
}

// superGet is the runtime of `super.name` (a read): look up name starting at the super prototype with
// `this` as the accessor receiver, so an inherited getter runs with the current `this` and a method
// read yields the function (which a following call then invokes with the current `this`).
func (vm *VM) superGet(frame mem.Ref, fn *bytecode.FuncProto, k superKeyOperand) (value.Value, error) {
	this, sp, err := vm.superRefBase(frame, fn)
	if err != nil {
		return value.Undefined, err
	}
	if sp == 0 {
		// GetSuperBase is null/undefined (`extends null`, or the home object's prototype is null): the
		// super reference's GetValue does GetV(ToObject(base), key), and ToObject(null) throws a TypeError —
		// step 3.a, before the key coercion of step 3.c.
		return value.Undefined, vm.nullSuperError(k, false)
	}
	keyRef, kerr := vm.resolveSuperKey(k)
	if kerr != nil {
		return value.Undefined, kerr
	}
	return vm.readMember(this, sp, keyRef)
}

// superSet is the runtime of `super.name = v`: an inherited setter on the super prototype fires with
// the current `this`; otherwise the value is written as an own data property of `this`.
func (vm *VM) superSet(frame mem.Ref, fn *bytecode.FuncProto, k superKeyOperand, v value.Value, strict bool) error {
	this, sp, err := vm.superRefBase(frame, fn)
	if err != nil {
		return err
	}
	if sp == 0 {
		// GetSuperBase is null/undefined (e.g. `extends null`, or the home object's prototype set to
		// null): PutValue performs ToObject(base) on the super reference, which throws a TypeError.
		return vm.nullSuperError(k, true)
	}
	keyRef, kerr := vm.resolveSuperKey(k)
	if kerr != nil {
		return kerr
	}
	return vm.superPut(this, sp, keyRef, v, strict)
}

// superPut is PutValue's step 3.d for a super reference whose base and key are already settled:
// succeeded = base.[[Set]](P, W, thisValue). A failed [[Set]] (a setter-less accessor, or a
// non-writable / non-extensible receiver) throws a TypeError when the reference is STRICT, and is a
// silent no-op when sloppy.
func (vm *VM) superPut(this value.Value, sp, keyRef uint32, v value.Value, strict bool) error {
	ok, err := vm.setWithReceiver(vm.refValue(sp), keyRef, v, this)
	if err != nil || ok || !strict {
		return err
	}
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymSetFailure(vm.refValue(sp), keyRef, this)
	}
	if !this.IsObjectLike() {
		// V8 reports a super write that cannot land on a primitive receiver as a read-only one.
		return vm.readOnlyError(this, keyRef)
	}
	return vm.setFailure(this, vm.refValue(sp), keyRef)
}

// superBaseValue is OpSuperBase: the [[Base]] of the Reference Record `super.x` / `super[e]` denotes.
// GetThisBinding first (a derived constructor's `this` sits in its TDZ until super() binds it), then
// GetSuperBase — Null when the running method's [[HomeObject]] has no prototype. Capturing the base
// into a register is what lets ONE Reference serve both the GetValue and the PutValue of a compound
// assignment or an update expression, whose "Let lref be ? Evaluation of LeftHandSideExpression"
// runs exactly once.
func (vm *VM) superBaseValue(frame mem.Ref, fn *bytecode.FuncProto) (value.Value, error) {
	_, sp, err := vm.superRefBase(frame, fn)
	if err != nil {
		return value.Undefined, err
	}
	if sp == 0 {
		return value.Null, nil
	}
	return value.NewObject(sp), nil
}

// superGetFrom is OpSuperGetB: GetValue over a super reference whose [[Base]] was captured earlier.
// ToObject(base) (step 3.a) precedes the key coercion (step 3.c); the key here was already coerced
// once by the caller, so its ToPropertyKey is the identity and runs no user code.
func (vm *VM) superGetFrom(frame mem.Ref, fn *bytecode.FuncProto, base, key value.Value) (value.Value, error) {
	this, _, err := vm.superRefBase(frame, fn)
	if err != nil {
		return value.Undefined, err
	}
	if !base.IsObjectLike() {
		return value.Undefined, vm.nullSuperKeyError(key, false)
	}
	keyRef, kerr := vm.propKeyOf(key)
	if kerr != nil {
		return value.Undefined, kerr
	}
	return vm.readMember(this, base.Ref(), keyRef)
}

// superSetFrom is OpSuperSetB: PutValue over a super reference whose [[Base]] was captured earlier —
// the write half of `super.x op= v` / `super[e]++`, over the same base and the same already-coerced
// key the read used.
func (vm *VM) superSetFrom(frame mem.Ref, fn *bytecode.FuncProto, base, key, v value.Value, strict bool) error {
	this, _, err := vm.superRefBase(frame, fn)
	if err != nil {
		return err
	}
	if !base.IsObjectLike() {
		return vm.nullSuperKeyError(key, true)
	}
	keyRef, kerr := vm.propKeyOf(key)
	if kerr != nil {
		return kerr
	}
	return vm.superPut(this, base.Ref(), keyRef, v, strict)
}

// markDerivedEnter answers, at derived constructor cell's first construct, whether its returns give
// the [[Construct]] result themselves, which lets handConstruct enter it in machine code
// (value.FuncFlagDerivedEnter): this only in its frame (no box arrows share it through, no environment
// a direct eval binds it in), and no handler a return or a throw at its end could run under, so a
// return's step (baselineOp) throws derivedResult's errors where the construct would.
func (vm *VM) markDerivedEnter(cell, target uint32, callee *bytecode.FuncProto) {
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if flags&value.FuncFlagDerivedChecked != 0 {
		return
	}
	flags |= value.FuncFlagDerivedChecked
	if callee.DerivedThisBoxReg == 0 && callee.EnvRole == bytecode.EnvNone && !callee.TopLevelEval && !vm.hasHandlers(target, callee) {
		flags |= value.FuncFlagDerivedEnter
	}
	vm.writeU32(cell, value.FuncFlagsOff, flags)
}

// hasHandlers reports whether function target's body installs a try handler.
func (vm *VM) hasHandlers(target uint32, fn *bytecode.FuncProto) bool {
	code := vm.modules[vm.fnRefMid(target)].art.Code
	for off := int(fn.Entry); off < int(fn.Entry+fn.Length); off += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(code, off); op == bytecode.OpPushHandler {
			return true
		}
	}
	return false
}

// ctorInstanceCap is the direct capacity of the instances JS constructor cell (function target)
// makes: PlainCap of the properties its body stores into this (liveness.ThisProps), DirectProps when
// it stores none or this escapes it. Taken at the first construct, it rides the top byte of the function's flags
// (value.FuncFlagCtorCapShift), where handConstruct reads it.
func (vm *VM) ctorInstanceCap(cell, target uint32) int {
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if c := flags >> value.FuncFlagCtorCapShift; c != 0 {
		return int(c)
	}
	m := vm.modules[vm.fnRefMid(target)]
	c := value.PlainCap(liveness.ThisProps(m.art, int(target-m.fnBase)))
	vm.writeU32(cell, value.FuncFlagsOff, flags|uint32(c)<<value.FuncFlagCtorCapShift)
	return c
}
