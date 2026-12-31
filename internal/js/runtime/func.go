package runtime

// Calls. A function value (value.KindFunction) is a host (Go) builtin, whose payload indexes the
// VM's hostFuncs table, or a JS function (a pushed frame with bound parameters); the call op and ABI
// are shared.
//
// The call frame is laid out in consecutive registers starting at base: R[base] is `this`,
// R[base+1] the function, R[base+2 .. base+1+argc] the arguments (see bytecode.OpCall).

import (
	"errors"
	"fmt"
	shared "github.com/samyfodil/warp/internal/vm"
	"maps"
	"math"
	"reflect"
	"slices"
	"unicode/utf8"
	"unsafe"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// HostNewTarget is new.target of the host function running: the constructor `new` named, or
// undefined on a plain call.
func (vm *VM) HostNewTarget() value.Value { return vm.hostNewTarget }

// takeNewTarget hands construct()'s staged newTarget to the host function about to be invoked, and
// only to it: pendingNewTarget is consumed, so any host call that function makes in turn sees
// Undefined and reads itself as a plain call. Returns the previous hostNewTarget for the caller to
// restore, which is what keeps a constructor's own view intact across its nested calls.
func (vm *VM) takeNewTarget() value.Value {
	saved := vm.hostNewTarget
	vm.hostNewTarget, vm.pendingNewTarget = vm.pendingNewTarget, value.Value{Kind: value.KindUndefined}
	return saved
}

// requireNewTarget is step 1 of every built-in constructor that has no [[Call]] behavior — Map
// 24.1.1.1, Set 24.2.1.1, WeakMap 24.3.1.1, WeakSet 24.4.1.1, WeakRef 26.1.1.1, FinalizationRegistry
// 26.2.1.1: "If NewTarget is undefined, throw a TypeError exception."
//
// The signal is NewTarget, never the receiver: testing `this` would let `Map.call({})` through and
// brand the CALLER's object as a Map via setObjInternal. vm.hostNewTarget is what construct()
// staged for exactly this invocation: undefined on [[Call]], the constructor on [[Construct]]/super().
func (vm *VM) requireNewTarget(name string) error {
	if vm.hostNewTarget.IsFunction() {
		return nil
	}
	return vm.throwType("Constructor " + name + " requires 'new'")
}

// HostFunc is a host (Go) builtin callable from JS. It receives the resolved `this` and the
// argument values, and returns the result. A returned error of type *ThrownError is a JS
// throw (e.g. an assertion failure) that unwinds like any other; any other error is an
// engine fault. A host function may call back into the VM (allocate strings/objects, read
// properties) through the vm it is given. args alias the caller's registers: a host function
// never writes them and never keeps the slice past its return.
type HostFunc func(vm *VM, this value.Value, args []value.Value) (value.Value, error)

// FastHostFunc is a host function's fast variant, which machine code calls without most of a host
// call's bookkeeping, as V8's fast API calls (v8::CFunction) call a C function: it reads its
// arguments and answers, and makes no throw. ok false has the call made by the function's HostFunc
// instead, as if the fast variant had not run. It needs nothing of the VM; a call back into the VM it
// makes all the same (through a captured handle) is made as from any host function. A panic out of it
// has the call throw what SetFastPanic makes of it: caught where machine code was entered, not at each
// call, where that entry catches (VM.enterCaught).
type FastHostFunc func(this value.Value, args []value.Value) (res value.Value, ok bool)

// SetFastPanic has a panic out of a fast variant (FastHostFunc) throw f(p) from its call. Without it,
// the panic unwinds on.
func (vm *VM) SetFastPanic(f func(p any) error) { vm.fastPanic = f }

// DefineHostFunc registers fn in the host-function table and returns a callable value: a
// (callable) object whose internal cell is tagged host with the table index as its target. The
// runner uses the returned value as a global binding or an object property (a method). It
// allocates, so it can fail on a full heap.
//
// fn is Go memory: the collector never sees what it captures. Its table slot is freed, and later
// reused, once the collector sweeps the function's cell (reclaimHostFuncs). A built-in that needs a
// fresh function carrying JS state per call (a thunk, a revoke function, a bound format) binds a
// shared per-realm target with newBoundHost instead (boundhost.go).
func (vm *VM) DefineHostFunc(fn HostFunc) (value.Value, error) { return vm.defineHost(fn, nil) }

// DefineCallback is DefineFastHostFunc for a function of the embedder's own, not the engine's: a CPU
// profile charges its time to a node of its own, as V8's charges an API callback's, where a builtin's
// is its caller's.
func (vm *VM) DefineCallback(fn HostFunc, fast FastHostFunc) (value.Value, error) {
	f, err := vm.defineHost(fn, fast)
	if err == nil {
		vm.hostCallback[vm.readU32(vm.objInternal(f.Ref()), value.FuncTargetOff)] = true
	}
	return f, err
}

// isCallback reports whether fn is a host function DefineCallback made.
func (vm *VM) isCallback(fn value.Value) bool {
	if !fn.IsObjectLike() {
		return false
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	id := vm.readU32(cell, value.FuncTargetOff)
	return id < uint32(len(vm.hostCallback)) && vm.hostCallback[id]
}

// DefineFastHostFunc is DefineHostFunc for a function with a fast variant, which machine code calls
// in its place (GoCall).
func (vm *VM) DefineFastHostFunc(fn HostFunc, fast FastHostFunc) (value.Value, error) {
	return vm.defineHost(fn, fast)
}

func (vm *VM) defineHost(fn HostFunc, fast FastHostFunc) (value.Value, error) {
	id := vm.newHostID(fn)
	vm.hostFast[id] = fast
	f, err := vm.newFunction(value.FuncKindHost, id)
	if err != nil {
		vm.releaseHostID(id)
		return f, err
	}
	vm.hostOwner[id] = vm.objInternal(f.Ref())
	vm.hostFnObj[id] = f.Ref()
	if vm.installingBuiltins > 0 {
		vm.setHostFlag(f, value.FuncFlagBuiltinFrame)
	}
	vm.hostYoung = append(vm.hostYoung, id)
	return f, nil
}

// newHostID is a free host-table entry holding fn, kept for good until DefineHostFunc names its cell.
func (vm *VM) newHostID(fn HostFunc) uint32 {
	if n := len(vm.hostFree); n > 0 {
		id := vm.hostFree[n-1]
		vm.hostFree = vm.hostFree[:n-1]
		vm.hostFuncs[id], vm.hostFast[id], vm.hostTraits[id], vm.hostOwner[id], vm.hostFnObj[id] = fn, nil, hostTraitOf(fn), 0, 0
		vm.hostBody[id], vm.hostCallback[id] = nil, false
		return id
	}
	vm.hostFuncs = append(vm.hostFuncs, fn)
	vm.hostFast = append(vm.hostFast, nil)
	vm.hostTraits = append(vm.hostTraits, hostTraitOf(fn))
	vm.hostOwner = append(vm.hostOwner, 0)
	vm.hostFnObj = append(vm.hostFnObj, 0)
	vm.hostBody = append(vm.hostBody, nil)
	vm.hostCallback = append(vm.hostCallback, false)
	return uint32(len(vm.hostFuncs) - 1)
}

// releaseHostID frees host-table entry id, whose function no cell carries.
func (vm *VM) releaseHostID(id uint32) {
	vm.hostFuncs[id], vm.hostFast[id], vm.hostTraits[id], vm.hostOwner[id], vm.hostFnObj[id] = nil, nil, hostTraitNone, 0, 0
	vm.hostBody[id], vm.hostCallback[id] = nil, false
	delete(vm.hostStackNames, id)
	vm.hostFree = append(vm.hostFree, id)
}

// keepHostID keeps host-table entry id for good: a table outside the function's cell names it.
func (vm *VM) keepHostID(id uint32) {
	if id < uint32(len(vm.hostOwner)) {
		vm.hostOwner[id] = 0
	}
}

// reclaimHostFuncs frees the host-table entries whose function cells the finished mark left for the
// sweep, dropping their Go functions. A tenured cell is immortal and leaves the lists. A minor
// collection checks only the entries made since the last collection: no old cell dies in it, and
// the 16000 a Next.js server kept took 30 µs of each.
func (vm *VM) reclaimHostFuncs() {
	if !vm.mem.Minor() {
		vm.hostOld = vm.reclaimHost(vm.hostOld, vm.hostOld[:0])
	}
	vm.hostOld = vm.reclaimHost(vm.hostYoung, vm.hostOld)
	vm.hostYoung = vm.hostYoung[:0]
}

// reclaimHost frees the entries of ids whose cells the sweep is about to free, and appends the
// others to kept.
func (vm *VM) reclaimHost(ids, kept []uint32) []uint32 {
	for _, id := range ids {
		cell := vm.hostOwner[id]
		switch {
		case cell == 0 || vm.mem.IsTenured(mem.Ref(cell)):
		case vm.mem.IsMarked(mem.Ref(cell)) || vm.mem.IsPinned(mem.Ref(cell)):
			kept = append(kept, id)
		default:
			vm.releaseHostID(id)
		}
	}
	return kept
}

// HostFuncCount is the size of the host-function table.
func (vm *VM) HostFuncCount() int { return len(vm.hostFuncs) }

// TruncateHostFuncs drops the host functions appended to the table after it held n, so a failed
// construction does not keep the Go closures it registered. The caller guarantees no reachable
// function refers to them. An entry the construction reused from the free list stays until the
// collector frees it with its cell.
func (vm *VM) TruncateHostFuncs(n int) {
	clear(vm.hostFuncs[n:])
	clear(vm.hostFast[n:])
	vm.hostFuncs, vm.hostFast, vm.hostTraits, vm.hostOwner = vm.hostFuncs[:n], vm.hostFast[:n], vm.hostTraits[:n], vm.hostOwner[:n]
	clear(vm.hostBody[n:])
	vm.hostFnObj, vm.hostBody, vm.hostCallback = vm.hostFnObj[:n], vm.hostBody[:n], vm.hostCallback[:n]
	appended := func(id uint32) bool { return id >= uint32(n) }
	vm.hostFree = slices.DeleteFunc(vm.hostFree, appended)
	vm.hostYoung = slices.DeleteFunc(vm.hostYoung, appended)
	vm.hostOld = slices.DeleteFunc(vm.hostOld, appended)
}

// The host builtins some calls answer without running: returnThisFns (every @@species getter, an
// iterator's @@iterator), whose answer is its receiver; hostFuncCall (Function.prototype.call), which
// a bound function forwards past (callBound); hostPromiseThen, which a promise's adoption of a plain
// promise does without (runResolveThenable); mapPrototypeSetFn and setPrototypeAddFn, which new Map(map) and a
// collection built from an array insert past; hostPromiseResolveStatic, which Promise.all does
// without for a plain promise or a primitive (aggThenNative).
const (
	hostTraitNone = iota
	hostTraitReturnThis
	hostTraitCall
	hostTraitPromiseThen
	hostTraitMapSet
	hostTraitSetAdd
	hostTraitPromiseResolve
	// A promise's resolving functions and the combinators' element functions, which an async stack
	// trace follows (asyncStep).
	hostTraitResolveCapability
	hostTraitRejectCapability
	hostTraitAggElement
	hostTraitAnyElement
	// Promise.prototype.finally's thenFinally and catchFinally, whose frame a stack trace shows
	// (anonFrameBuiltin).
	hostTraitFinallyThunk
)

// builtinTraits is the trait of each builtin that has one, by its code pointer: a host function's
// is found with one lookup when it is made, as every host function a host makes is.
var builtinTraits = map[uintptr]uint8{}

func init() {
	for _, fn := range []HostFunc{arrayGetSpeciesFn, mapGetSpeciesFn, setGetSpeciesFn, promiseGetSpeciesFn, regExpGetSpeciesFn,
		arrayBufferGetSpeciesFn, sharedArrayBufferGetSpeciesFn, typedArrayGetSpeciesFn, iteratorPrototypeIteratorFn,
		asyncIteratorPrototypeAsyncIteratorFn} {
		builtinTraits[reflect.ValueOf(fn).Pointer()] = hostTraitReturnThis
	}
	for _, t := range []struct {
		fn    HostFunc
		trait uint8
	}{
		{hostFuncCall, hostTraitCall}, {hostPromiseThen, hostTraitPromiseThen}, {mapPrototypeSetFn, hostTraitMapSet},
		{setPrototypeAddFn, hostTraitSetAdd}, {hostPromiseResolveStatic, hostTraitPromiseResolve},
		{hostResolveCapability, hostTraitResolveCapability}, {hostRejectCapability, hostTraitRejectCapability},
		{hostAggElement, hostTraitAggElement}, {hostAnyElement, hostTraitAnyElement},
		{hostFinallyThunk, hostTraitFinallyThunk},
	} {
		builtinTraits[reflect.ValueOf(t.fn).Pointer()] = t.trait
	}
}

func hostTraitOf(fn HostFunc) uint8 { return builtinTraits[reflect.ValueOf(fn).Pointer()] }

// hostTrait is fn's host trait, hostTraitNone for anything but a host function.
func (vm *VM) hostTrait(fn value.Value) uint8 {
	if !fn.IsFunction() {
		return hostTraitNone
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return hostTraitNone
	}
	if t := vm.readU32(cell, value.FuncTargetOff); t < uint32(len(vm.hostTraits)) {
		return vm.hostTraits[t]
	}
	return hostTraitNone
}

// newFunction builds a callable: an ordinary object cell (so the function has property storage
// — a callable object) whose internal-data cell is a FuncCell{kind, target} carrying the
// [[Call]] target. Host and JS functions share this representation; kind selects which table
// target indexes (host-function table or artifact FuncProto table). Returns a KindFunction
// value referencing the object.
func (vm *VM) newFunction(kind, target uint32) (value.Value, error) {
	// A function object cell has a smaller inline capacity (FuncDirectProps) than a plain object:
	// a JavaScript function is born with [length, name, prototype] (class ctor / generator, eager)
	// or, any other, with its length and name deferred in a smaller LazyFuncDirectProps cell. directCap
	// recovers the capacity from the header Size, so the property machinery treats this cell exactly
	// like a plain one.
	var meta *bytecode.FuncProto
	lazyMeta := false
	if kind == value.FuncKindJS {
		meta = vm.protoRef(target)
		lazyMeta = lazyMetaBirth(meta)
	}
	size := uint32(value.FuncObjBodySize)
	if lazyMeta {
		size = value.LazyFuncObjBodySize
	}
	obj, err := vm.newObjectSized(size)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.mem.Alloc(value.TagFuncCell, value.FuncBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.funcProto != 0 { // functions inherit Function.prototype
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.funcProto)
	}
	vm.writeU32(cell, value.FuncKindOff, kind)
	vm.writeU32(cell, value.FuncTargetOff, target)
	vm.setObjInternal(obj.Ref(), cell)
	fnVal := value.NewFunction(obj.Ref())

	if kind != value.FuncKindJS {
		// Host functions get a .prototype only when they are constructors (set by InstallBuiltins);
		// most are plain callables that never appear after `new`.
		vm.stampHostRealm(cell)
		return fnVal, nil
	}
	if target <= value.ObjFuncIDMax {
		vm.writeU32(obj.Ref(), value.ObjFlagsOff, (target+1)<<value.ObjFuncIDShift)
	}
	// The instance's [[Prototype]] and .prototype shape depend on the function kind. An ordinary
	// function inherits %Function.prototype% and gets a constructable .prototype (with .constructor); a
	// generator / async-generator inherits %Generator% / %AsyncGenerator% and its .prototype inherits
	// the matching %…Prototype% with NO .constructor; an async function inherits %AsyncFunction.prototype%
	// and has NO .prototype property. (Until installFunctionFamilies runs, the intrinsics are 0 → fall
	// back to %Function.prototype% and the ordinary shape.)
	instProto := vm.funcProto
	hasPrototype, wantCtor := true, true
	dotProtoParent := uint32(0) // 0 ⇒ the default object prototype (newObject's default); else an override
	switch {
	case meta.IsAsync && meta.IsGenerator:
		instProto, dotProtoParent, wantCtor = orDefault(vm.asyncGenFuncProto, vm.funcProto), vm.asyncGenProto, false
	case meta.IsGenerator:
		instProto, dotProtoParent, wantCtor = orDefault(vm.genFuncProto, vm.funcProto), vm.generatorProto, false
	case meta.IsAsync:
		instProto, hasPrototype = orDefault(vm.asyncFuncProto, vm.funcProto), false // async functions have no .prototype
	}
	if meta.NoPrototype && !meta.IsGenerator { // an arrow / concise method / getter / setter — but a generator method keeps its .prototype
		hasPrototype = false
	}
	if instProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, instProto)
	}
	// .length and .name come FIRST (own-property order is [length, name, prototype] per spec): each a
	// non-writable, non-enumerable, configurable own prop. The name is the declared name, or — for an
	// anonymous function in a named binding context — the inferred binding name (Named Evaluation).
	// A function born with nothing else own defers them (FuncFlagLazyMeta, materializeFuncMeta).
	if lazyMeta {
		cell := vm.objInternal(obj.Ref())
		vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|value.FuncFlagLazyMeta)
	} else if err := vm.defineFuncMeta(obj.Ref(), meta.Name, float64(meta.ArgCount)); err != nil {
		return value.Undefined, err
	}
	// An ORDINARY function (has .prototype, not a class ctor / generator / async) defers its whole
	// own-property tail [prototype, (caller, arguments)] — the .prototype object is ~224 bytes almost
	// always wasted on a closure that is never `new`'d or reflected (V8's lazy .prototype). Set the
	// FuncFlagLazyTail bit; ownEntry / forEachEntry materialize on first observation via
	// materializeFuncTail, which reproduces exactly the eager tail below.
	if hasPrototype && !meta.IsClassCtor && !meta.IsGenerator && !meta.IsAsync {
		cell := vm.objInternal(obj.Ref())
		vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|value.FuncFlagLazyTail)
		return fnVal, nil
	}
	// A non-strict ORDINARY function (not strict / generator / async / arrow / method / class ctor) gets
	// its own legacy arguments and caller, shadowing the Function.prototype poison, before .prototype.
	// (Ordinary functions take the lazy-tail path above; this remains for any non-lazy caller.)
	if !meta.Strict && !meta.IsGenerator && !meta.IsAsync && !meta.NoPrototype && !meta.IsClassCtor {
		if err := vm.installLegacyFunctionAccessors(obj.Ref()); err != nil {
			return value.Undefined, err
		}
	}
	// A function (other than async) then gets a .prototype object — writable, non-enumerable,
	// non-configurable. Its [[Prototype]] is %Object.prototype% for an ordinary function, or the matching
	// %…Prototype% for a generator / async-generator (which carry NO .constructor).
	if hasPrototype {
		proto, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		if dotProtoParent != 0 {
			vm.writeU32(proto.Ref(), value.ObjProtoOff, dotProtoParent)
			vm.shapeDemote(proto.Ref())
		}
		// An ordinary function's .prototype is writable; a CLASS constructor's is non-writable (and
		// non-enumerable, non-configurable like every .prototype).
		protoFlags := uint32(value.PropWritable)
		if meta.IsClassCtor {
			protoFlags = 0
		}
		if err := vm.defineOwnProp(obj.Ref(), vm.protoKeyRef(), proto, protoFlags); err != nil {
			return value.Undefined, err
		}
		if wantCtor {
			if err := vm.defineOwnProp(proto.Ref(), vm.ctorKeyRef(), fnVal, value.PropWritable|value.PropConfigurable); err != nil {
				return value.Undefined, err
			}
			if err := vm.setPrivateSlot(proto.Ref(), initialCtorKey, fnVal); err != nil {
				return value.Undefined, err
			}
		}
	}
	return fnVal, nil
}

// materializeFuncTail builds the deferred own-property tail of an ordinary function whose
// FuncFlagLazyTail bit is set: [(arguments, caller,) prototype (+ its .constructor)] in V8's order,
// exactly as newFunction's eager arm would have. The flag is cleared FIRST so the defineOwnProp /
// appendSlot calls below (which re-enter ownEntry) do not recurse back here. Best-effort: an alloc
// failure is terminal (OOM), so a returned error is swallowed by the property paths that have no
// error channel — the flag stays set and a retry happens on the next observation.
func (vm *VM) materializeFuncTail(objRef, cell uint32) error {
	if err := vm.materializeFuncMeta(objRef, cell); err != nil {
		return err
	}
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if flags&value.FuncFlagLazyTail == 0 {
		return nil // already materialized (re-entry guard)
	}
	vm.writeU32(cell, value.FuncFlagsOff, flags&^value.FuncFlagLazyTail)
	userCount := int(vm.readU32(objRef, value.ObjCountOff)) - 2 // own props added while lazy (after length,name)

	host := vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost
	fnVal := value.NewFunction(objRef)
	if vm.lazyTailSloppy(cell) { // sloppy ordinary: the legacy arguments and caller come before .prototype
		if err := vm.installLegacyFunctionAccessors(objRef); err != nil {
			return err
		}
	}
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	// MakeConstructor step 7.a is OrdinaryObjectCreate(%Object.prototype%) of the realm the function
	// was BORN in. Materialization happens at first OBSERVATION, which can be any realm (a function
	// built by `new otherRealm.Function()` inspected from here), so restamp it from the
	// function's own realm (10.2.5, modelled by its [[Prototype]]). Free until a second realm exists.
	if vm.realmsByGlobal != nil {
		if g := vm.functionRealmOrCurrent(fnVal); g != vm.globalObj {
			if rf, ok := vm.realmsByGlobal[g]; ok && rf.objectProto != 0 {
				vm.writeU32(proto.Ref(), value.ObjProtoOff, rf.objectProto)
				vm.shapeDemote(proto.Ref())
			}
		}
	}
	if err := vm.defineOwnProp(objRef, vm.protoKeyRef(), proto, value.PropWritable); err != nil {
		return err
	}
	if err := vm.defineOwnProp(proto.Ref(), vm.ctorKeyRef(), fnVal, value.PropWritable|value.PropConfigurable); err != nil {
		return err
	}
	// A host function's is MakeConstructor's prototype, which names no instances.
	if !host {
		if err := vm.setPrivateSlot(proto.Ref(), initialCtorKey, fnVal); err != nil {
			return err
		}
	}
	// The tail [(arguments, caller,) prototype] was just APPENDED after any own props the user added
	// while the tail was lazy. But its birth position is right after [length, name] — spec
	// [[OwnPropertyKeys]] order fixes .prototype at function-definition time, so `f.a=1; f.prototype`
	// must enumerate [length,name,prototype,a] (sloppy: [length,name,arguments,caller,prototype,a]),
	// as V8 does. Rotate the [2,count) window LEFT by userCount so the tail leads: a pure
	// in-place value permutation over already-allocated slots — no allocation, so no GC window and the
	// object roots every entry throughout (unlike a snapshot-truncate-reappend, which would orphan the
	// user props mid-rebuild). Skipped entirely when no user props were added (the common `new f` /
	// bare `f.prototype` case, count == 2).
	if userCount > 0 {
		count := int(vm.readU32(objRef, value.ObjCountOff))
		vm.reverseEntries(objRef, 2, 2+userCount)     // user props
		vm.reverseEntries(objRef, 2+userCount, count) // the appended tail
		vm.reverseEntries(objRef, 2, count)           // three-reversal = left-rotate by userCount
		vm.objHashAfterMutation(objRef)               // logical slots' names moved: rebuild the index if present
	}
	return nil
}

// entryLoc returns the (cell, body offset) of an object's logical entry idx (idx < count), walking
// the direct block then the extension chain. No allocation — every slot already exists.
func (vm *VM) entryLoc(objRef uint32, idx int) (uint32, int) {
	dc := vm.directCap(objRef)
	if idx < dc {
		return objRef, value.ObjEntriesOff + idx*value.PropEntrySize
	}
	j := idx - dc
	cellRef := vm.readU32(objRef, value.ObjNextOff)
	for b := 0; b < j/value.ExtProps; b++ {
		cellRef = vm.readU32(cellRef, value.ExtNextOff)
	}
	return cellRef, value.ExtEntriesOff + (j%value.ExtProps)*value.PropEntrySize
}

// swapEntries exchanges the (name, flags, raw value) of two logical entries in place. No allocation.
func (vm *VM) swapEntries(objRef uint32, i, j int) {
	vm.shapeDemote(objRef)
	ci, oi := vm.entryLoc(objRef, i)
	cj, oj := vm.entryLoc(objRef, j)
	ni, fi, vi := vm.readU32(ci, oi+value.PropNameOff), vm.readU32(ci, oi+value.PropFlagsOff), vm.entryRaw(ci, oi)
	nj, fj, vj := vm.readU32(cj, oj+value.PropNameOff), vm.readU32(cj, oj+value.PropFlagsOff), vm.entryRaw(cj, oj)
	vm.writeU32(ci, oi+value.PropNameOff, nj)
	vm.writeU32(ci, oi+value.PropFlagsOff, fj)
	vm.writeCellValue(ci, oi+value.PropValueOff, vj)
	vm.writeU32(cj, oj+value.PropNameOff, ni)
	vm.writeU32(cj, oj+value.PropFlagsOff, fi)
	vm.writeCellValue(cj, oj+value.PropValueOff, vi)
}

// reverseEntries reverses the object's logical entries [lo, hi) in place.
func (vm *VM) reverseEntries(objRef uint32, lo, hi int) {
	for lo < hi-1 {
		vm.swapEntries(objRef, lo, hi-1)
		lo, hi = lo+1, hi-1
	}
}

// isTailKey reports whether keyRef is one of the three lazy-tail keys (prototype/caller/arguments),
// caching the interned refs on first use (tailKeys). Gates the ownEntry materialization check so a
// lookup of any other key pays only these compares, inline.
func (vm *VM) isTailKey(keyRef uint32) bool {
	if vm.tailKeyArgs == 0 {
		vm.tailKeys()
	}
	return keyRef == vm.protoKey || keyRef == vm.tailKeyCaller || keyRef == vm.tailKeyArgs
}

// tailKeys interns isTailKey's three keys.
func (vm *VM) tailKeys() {
	vm.protoKeyRef()
	vm.tailKeyCaller, _ = vm.internPropKey("caller")
	vm.tailKeyArgs, _ = vm.internPropKey("arguments")
}

// maybeMaterializeFuncTail materializes all objRef defers if it is a function carrying
// FuncFlagLazyMeta or FuncFlagLazyTail: its length and name, then its tail. Called by the paths that
// list every own key.
func (vm *VM) maybeMaterializeFuncTail(objRef uint32) {
	cell := vm.lazyFuncCell(objRef, value.FuncFlagLazyMeta|value.FuncFlagLazyTail)
	if cell == 0 {
		return
	}
	vm.materializeFuncTail(objRef, cell) // OOM is terminal; flag stays set for a retry
}

// maybeMaterializeFuncMeta materializes objRef's length and name if it is a function carrying
// FuncFlagLazyMeta. Called by ownEntry, gated on either key.
func (vm *VM) maybeMaterializeFuncMeta(objRef uint32) {
	if cell := vm.lazyFuncCell(objRef, value.FuncFlagLazyMeta); cell != 0 {
		vm.materializeFuncMeta(objRef, cell) // OOM is terminal; flag stays set for a retry
	}
}

// forEachDeferredKey calls fn with each own key the function objRef defers, in the order it would make
// them: its length and name (FuncFlagLazyMeta), then, sloppy, the legacy arguments and caller, and its
// prototype (FuncFlagLazyTail).
func (vm *VM) forEachDeferredKey(objRef uint32, fn func(keyRef uint32)) {
	cell := vm.lazyFuncCell(objRef, value.FuncFlagLazyMeta|value.FuncFlagLazyTail)
	if cell == 0 {
		return
	}
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if flags&value.FuncFlagLazyMeta != 0 {
		fn(vm.lengthKeyRef())
		fn(vm.nameKeyRef())
	}
	if flags&value.FuncFlagLazyTail == 0 {
		return
	}
	if vm.lazyTailSloppy(cell) && vm.legacyCallerGet.IsFunction() {
		if vm.tailKeyArgs == 0 {
			vm.tailKeys()
		}
		fn(vm.tailKeyArgs)
		fn(vm.tailKeyCaller)
	}
	fn(vm.protoKeyRef())
}

// lazyTailSloppy reports whether the lazy tail of the function whose FuncCell is cell holds the
// legacy arguments and caller: a sloppy JS function's does, a host constructor's
// (MakeConstructorLazy) never.
func (vm *VM) lazyTailSloppy(cell uint32) bool {
	return vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost && !vm.protoRef(vm.readU32(cell, value.FuncTargetOff)).Strict
}

// lazyFuncCell is the FuncCell of objRef if it is a function with any of flags set, else 0.
func (vm *VM) lazyFuncCell(objRef, flags uint32) uint32 {
	cell := vm.objInternal(objRef)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncFlagsOff)&flags == 0 {
		return 0
	}
	return cell
}

// lazyMetaBirth reports whether a function of proto meta is born with nothing own but its length and
// name, which it then defers (FuncFlagLazyMeta): any but a generator and a class constructor, which
// are born with their .prototype. The birth kernel makes these and only these (baseline's birthOf).
func lazyMetaBirth(meta *bytecode.FuncProto) bool {
	return !meta.IsGenerator && (meta.NoPrototype || !meta.IsClassCtor)
}

// lazyMeta is the length and name a function with FuncFlagLazyMeta set in its FuncCell defers: its
// FuncProto's parameter count and its declared or inferred name.
func (vm *VM) lazyMeta(cell uint32) (length float64, name string) {
	meta := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	return float64(meta.ArgCount), meta.Name
}

// noteLazyMeta keeps the length and name Go read of the function whose FuncCell cell defers them in
// its native table entry (mem.FnTabLazyMetaOff), the name interned and so never freed, for the
// kernels to answer the next function of it without Go: the bind kernel makes a bound function of it
// and a property read reads them, as V8 reads them from the SharedFunctionInfo.
func (vm *VM) noteLazyMeta(cell uint32, length float64, name string) {
	idx := vm.readU32(cell, value.FuncTargetOff)
	if vm.nat.Tab == 0 || int(idx) >= vm.nat.TabEntries() || length >= 1<<31 {
		return
	}
	key, err := vm.internPropKey(name)
	if err != nil {
		return
	}
	e := vm.nat.Tab + mem.CellHeaderSize + mem.Ref(idx)*mem.FnTabEntrySize
	vm.mem.WriteUint64(e+mem.FnTabLazyMetaOff, uint64(length)|uint64(key)<<32)
}

// materializeFuncMeta makes the length and name of a function whose FuncFlagLazyMeta bit is set, in
// front of the own properties a script gave it since, as newFunction would have made them at birth.
// The flag is cleared first, as materializeFuncTail clears its own.
func (vm *VM) materializeFuncMeta(objRef, cell uint32) error {
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if flags&value.FuncFlagLazyMeta == 0 {
		return nil
	}
	vm.writeU32(cell, value.FuncFlagsOff, flags&^value.FuncFlagLazyMeta)
	userCount := int(vm.readU32(objRef, value.ObjCountOff))
	length, name := vm.lazyMeta(cell)
	vm.noteLazyMeta(cell, length, name)
	if err := vm.defineFuncMeta(objRef, name, length); err != nil {
		return err
	}
	if userCount > 0 {
		count := int(vm.readU32(objRef, value.ObjCountOff))
		vm.reverseEntries(objRef, 0, userCount)
		vm.reverseEntries(objRef, userCount, count)
		vm.reverseEntries(objRef, 0, count)
		vm.objHashAfterMutation(objRef)
	}
	return nil
}

// orDefault returns v if non-zero, else dflt — for the function-family intrinsics, which are 0 until
// installFunctionFamilies runs (functions created earlier fall back to %Function.prototype%).
func orDefault(v, dflt uint32) uint32 {
	if v != 0 {
		return v
	}
	return dflt
}

// defineFuncMeta installs a function's non-writable/non-enumerable/configurable .length then .name (own-
// property order is [length, name, …] per spec). The name here is STATIC (a FuncProto's declared or
// inferred binding name), so it is interned — one pinned cell shared by every closure of the same
// function — rather than a fresh string cell per creation. (setFuncName stays allocating for its
// dynamic-name callers: interning an unbounded computed name would pin it forever.)
func (vm *VM) defineFuncMeta(objRef uint32, name string, length float64) error {
	if err := vm.setFuncLength(objRef, length); err != nil {
		return err
	}
	nameRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(objRef, vm.nameKeyRef(), value.NewString(nameRef), value.PropConfigurable)
}

// setFuncName installs a function's .name: a non-writable, non-enumerable, configurable own property
// (the attributes every built-in / user function's name carries).
// hostFuncToString is Function.prototype.toString(): V8's Function::ToString (functionText) — a user JS
// function's exact source text ([[SourceText]]), a builtin's `function name() { [native code] }` by the
// name it was made with, and for a bound function or a callable proxy `function () { [native code] }`.
// A non-function receiver is a TypeError.
func hostFuncToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsFunction() {
		return value.Undefined, vm.throwType("Function.prototype.toString requires that 'this' be a Function")
	}
	s, ok := vm.functionText(this.Ref())
	if !ok {
		s = "function () { [native code] }"
	}
	return vm.AllocString(s)
}

// hostThrowTypeError is %ThrowTypeError%: it unconditionally throws a TypeError. It backs the
// Function.prototype caller/arguments poison-pill accessors and (per spec) is a frozen, anonymous,
// length-0 intrinsic with no own prototype.
func hostThrowTypeError(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them")
}

// activationOf reports whether walked frame f is an activation of function object fn. Closures of one
// function share its code, so it is the function object the activation runs with that tells them
// apart: every activation of a sloppy function, the only kind with a legacy caller and arguments,
// has one, a call the compiler inlined with its frame kept too.
func activationOf(f traceFrame, fn value.Value) bool {
	return f.fn&hostFrameBit == 0 && f.fnObj.IsFunction() && f.fnObj.Ref() == fn.Ref()
}

// hostLegacyCaller is the getter of a sloppy function's own caller (legacyHolder: the function owning
// the property this reads through), found as V8's FindCaller finds it. Below the function's innermost
// activation, it is the first frame that is not top-level code, past the builtins V8 runs as C++ or
// with no frame (FuncFlagExitFrame). It is null when there is none, or when that frame's function is
// strict: a builtin's is, and a host frame stands for the host's strict library code.
func hostLegacyCaller(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	this, ok := vm.legacyHolder(this, vm.legacyCallerKey)
	if !ok {
		return value.Null, nil
	}
	caller, found := value.Null, false
	vm.walkStack(func(f traceFrame) bool {
		switch {
		case !found:
			found = activationOf(f, this)
			return true
		case f.flags&frameBuiltin != 0:
			return f.fnObj.IsFunction() && vm.readU32(vm.objInternal(f.fnObj.Ref()), value.FuncFlagsOff)&value.FuncFlagExitFrame != 0
		case f.fn&hostFrameBit != 0:
			return false
		case f.flags&frameInlined == 0 && vm.fnRefIdx(f.fn) == 0:
			return true
		}
		if f.fnObj.IsFunction() && !vm.funcStrict(f.fnObj) {
			caller = f.fnObj
		}
		return false
	})
	return caller, nil
}

// hostLegacyArguments is the getter of a sloppy function's own arguments (legacyHolder,
// legacyArguments).
func hostLegacyArguments(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	this, ok := vm.legacyHolder(this, vm.legacyArgumentsKey)
	if !ok {
		return value.Null, nil
	}
	return vm.legacyArguments(this)
}

// installThrowTypeError builds the per-realm %ThrowTypeError% function (frozen: non-extensible, with
// non-writable/non-configurable length 0 and name "") and installs it as the SET of
// Function.prototype.{caller, arguments} (assignment always throws). The GET is the legacy accessor
// (hostLegacyCaller/hostLegacyArguments): it throws for a strict/built-in function (the poison) but
// returns the caller / arguments for a non-strict function (legacy web-compat behavior V8/Node match).
func (vm *VM) installThrowTypeError(funcProto value.Value) error {
	fn, err := vm.DefineHostFunc(functionPrototypeSetCallerFn)
	if err != nil {
		return err
	}
	empty, err := vm.AllocString("")
	if err != nil {
		return err
	}
	// length 0 and name "": present but non-writable, non-enumerable, non-configurable (frozen intrinsic).
	if err := vm.defineOwnProp(fn.Ref(), vm.mustKey("length"), value.Number(0), 0); err != nil {
		return err
	}
	if err := vm.defineOwnProp(fn.Ref(), vm.mustKey("name"), empty, 0); err != nil {
		return err
	}
	vm.preventExtensions(fn.Ref())
	vm.throwTypeErrorFn = fn

	// Function.prototype.{caller, arguments}: get === set === %ThrowTypeError% (a strict/built-in/generator/
	// arrow function inherits this poison). A non-strict ORDINARY function additionally gets its OWN
	// caller/arguments accessors (installLegacyFunctionAccessors, from newFunction) whose GET returns the
	// legacy caller / arguments — shadowing this poison. Those shared getters are created once here.
	callerGet, err := vm.DefineHostFunc(hostLegacyCaller)
	if err != nil {
		return err
	}
	argsGet, err := vm.DefineHostFunc(hostLegacyArguments)
	if err != nil {
		return err
	}
	vm.legacyCallerGet, vm.legacyArgumentsGet = callerGet, argsGet
	for _, name := range []string{"arguments", "caller"} {
		key, kerr := vm.internPropKey(name)
		if kerr != nil {
			return kerr
		}
		if derr := vm.defineAccessor(funcProto.Ref(), key, fn, fn, value.PropConfigurable); derr != nil {
			return derr
		}
	}
	// The realm's shared accessor cells over those getters, built NOW rather than at the first sloppy
	// function: they are per-realm state (realmFields), and a realm's snapshot is taken when CreateRealm
	// finishes — a cell built lazily while the realm runs later would live only in the live fields and
	// be dropped at the next realm switch, and rebuilt (a fresh pinned pair, never freed) on every
	// cross-realm call that made a sloppy function.
	return vm.ensureLegacyAccessors()
}

// isLegacyAcc reports whether the accessor cell acc is a realm's legacy caller or arguments cell.
func (vm *VM) isLegacyAcc(acc uint32) bool { return slices.Contains(vm.legacyAccs, acc) }

// legacyEntry reports whether the own entry at (eCell, eOff) of flags is a sloppy function's legacy
// caller or arguments: V8's AccessorInfo, which reads as a non-writable, non-enumerable,
// non-configurable data property.
func (vm *VM) legacyEntry(eCell uint32, eOff int, flags uint32) bool {
	return flags&value.PropAccessor != 0 && vm.isLegacyAcc(vm.entryPayload(eCell, eOff))
}

// legacyValue is the value the legacy entry at (eCell, eOff) of holder reads as.
func (vm *VM) legacyValue(holder, eCell uint32, eOff int) (value.Value, error) {
	return vm.Call(vm.accessorGetter(vm.entryPayload(eCell, eOff)), vm.refValue(holder), nil)
}

// legacyHolder is the function whose legacy keyRef a read through receiver reports: the first object of
// receiver's chain owning keyRef, when that entry is a legacy one. V8 calls an AccessorInfo with its
// holder, so an object inheriting from a sloppy function reads that function's caller.
func (vm *VM) legacyHolder(receiver value.Value, keyRef uint32) (value.Value, bool) {
	if !receiver.IsObjectLike() {
		return value.Undefined, false
	}
	for ref := receiver.Ref(); ref != 0; ref = vm.readU32(ref, value.ObjProtoOff) {
		if _, _, ok := vm.proxyParts(ref); ok {
			return value.Undefined, false
		}
		if eCell, eOff, flags, found := vm.ownEntry(ref, keyRef); found {
			if vm.legacyEntry(eCell, eOff, flags) {
				return vm.refValue(ref), true
			}
			return value.Undefined, false
		}
	}
	return value.Undefined, false
}

// installLegacyFunctionAccessors gives a non-strict ORDINARY function its own arguments and caller,
// shadowing the Function.prototype poison so `fn.caller` returns the caller / arguments instead of
// throwing. Each is an accessor entry over the realm's shared cell (get = the legacy getter) that
// reads as V8's: a non-writable, non-enumerable, non-configurable data property (isLegacyAcc). Not for
// strict/generator/async/arrow/method functions (they keep the inherited poison — the
// restricted-properties tests require no own prop).
func (vm *VM) installLegacyFunctionAccessors(fnObj uint32) error {
	if !vm.legacyCallerGet.IsFunction() {
		return nil // %ThrowTypeError% not installed yet (early bootstrap; a fresh realm's field is zero)
	}
	if err := vm.ensureLegacyAccessors(); err != nil {
		return err
	}
	// The function object is freshly built (only length/name defined), so both keys are absent:
	// append entries pointing at the shared cells directly — no lookup, no per-function cell. V8's
	// sloppy function map has them, arguments then caller, as non-configurable AccessorInfos.
	for _, a := range [2]struct{ key, acc uint32 }{
		{vm.legacyArgumentsKey, vm.legacyArgumentsAcc}, {vm.legacyCallerKey, vm.legacyCallerAcc},
	} {
		count := vm.readU32(fnObj, value.ObjCountOff)
		cellRef, eOff, err := vm.appendSlot(fnObj, count)
		if err != nil {
			return err
		}
		vm.writeU32(cellRef, eOff+value.PropNameOff, a.key)
		vm.writeCellValue(cellRef, eOff+value.PropValueOff, value.Value{Kind: 0, Payload: uint64(a.acc)})
		vm.writeU32(cellRef, eOff+value.PropFlagsOff, value.PropAccessor)
		vm.writeU32(fnObj, value.ObjCountOff, count+1)
		if err := vm.objHashAfterAppend(fnObj, a.key, cellRef, eOff, count+1); err != nil {
			return err
		}
	}
	return nil
}

// ensureLegacyAccessors builds the running realm's two shared caller/arguments accessor cells and the
// interned keys, once per realm (installThrowTypeError calls it as soon as the getters exist).
func (vm *VM) ensureLegacyAccessors() error {
	if vm.legacyCallerAcc == 0 {
		// Build the running realm's two shared accessor cells + interned keys once (see the field
		// comment for why sharing is sound). Pinned: every function points at them, and pinned cells
		// are never swept — their getter/setter referents are realm GC roots (markRealm), so nothing
		// inside dangles either. Each realm builds its own, over ITS getters and %ThrowTypeError%.
		callerAcc, err := vm.makeAccessor(vm.legacyCallerGet, vm.throwTypeErrorFn)
		if err != nil {
			return err
		}
		argsAcc, err := vm.makeAccessor(vm.legacyArgumentsGet, vm.throwTypeErrorFn)
		if err != nil {
			return err
		}
		callerKey, err := vm.internPropKey("caller")
		if err != nil {
			return err
		}
		argsKey, err := vm.internPropKey("arguments")
		if err != nil {
			return err
		}
		vm.mem.Pin(mem.Ref(callerAcc))
		vm.mem.Pin(mem.Ref(argsAcc))
		vm.legacyCallerAcc, vm.legacyArgumentsAcc = callerAcc, argsAcc
		vm.legacyAccs = append(vm.legacyAccs, callerAcc, argsAcc)
		vm.legacyCallerKey, vm.legacyArgumentsKey = callerKey, argsKey
		// Publish both shared cells in the machine-visible header (together — the lowered sloppy
		// function birth guards ONE and reads both). Until they exist the words are 0 and the inline
		// path routes to the service; a realm switch republishes them (publishRealmHeader).
		vm.mem.WriteUint64(mem.HdrLegacyCallerAcc, uint64(callerAcc))
		vm.mem.WriteUint64(mem.HdrLegacyArgsAcc, uint64(argsAcc))
	}
	return nil
}

// funcNameFromKey derives a function's Named-Evaluation name from a property key (already a primitive
// property key via ToPropertyKey): a symbol yields "[description]" — or "" when it has no description —
// and any other key yields its string form. Used by OpSetFnName for computed object/class members.
func (vm *VM) funcNameFromKey(key value.Value) string {
	if key.IsSymbol() {
		d := vm.readU32(key.Ref(), value.SymDescOff)
		if d == 0 {
			return "" // an anonymous symbol contributes no name
		}
		return "[" + vm.strContentBE(d) + "]"
	}
	return vm.toString(key) // a string key as-is; any other primitive key ToString'd (no user code)
}

// setFuncName gives a function its name. One with no length yet takes length 0 first, so that its own
// keys come in CreateBuiltinFunction's order, length then name; setFuncLength sets the value in place.
func (vm *VM) setFuncName(objRef uint32, name string) error {
	if _, _, _, found := vm.ownEntry(objRef, vm.lengthKeyRef()); !found {
		if err := vm.setFuncLength(objRef, 0); err != nil {
			return err
		}
	}
	nameVal, err := vm.AllocString(name)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(objRef, vm.nameKeyRef(), nameVal, value.PropConfigurable)
}

// setFuncLength installs a function's .length (the formal-parameter count): non-writable,
// non-enumerable, configurable.
func (vm *VM) setFuncLength(objRef uint32, length float64) error {
	return vm.defineOwnProp(objRef, vm.lengthKeyRef(), value.Number(length), value.PropConfigurable)
}

// markNonConstructor flags a host function as having no [[Construct]] (a method, static, getter, or
// global function), so `new` on it throws. fnVal must be a host function value.
// MarkNonConstructor makes a host function one `new` refuses (V8's ConstructorBehavior::kThrow).
func (vm *VM) MarkNonConstructor(fnVal value.Value) { vm.markNonConstructor(fnVal) }

func (vm *VM) markNonConstructor(fnVal value.Value) {
	cell := vm.objInternal(fnVal.Ref())
	vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|value.FuncFlagNonCtor)
}

// markSelfCreatesThis flags a host constructor as creating its own `this` (via ordinaryCreateFromConstructor
// after argument validation), so construct() must not pre-create it. fnVal must be a host function value.
func (vm *VM) markSelfCreatesThis(fnVal value.Value) {
	vm.setHostFlag(fnVal, value.FuncFlagSelfThis)
}

// setHostFlag sets flag in host function fnVal's flags.
func (vm *VM) setHostFlag(fnVal value.Value, flag uint32) {
	cell := vm.objInternal(fnVal.Ref())
	vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|flag)
}

// hostSelfCreatesThis reports whether a host constructor's cell carries the self-this flag.
func (vm *VM) hostSelfCreatesThis(funcCell uint32) bool {
	return vm.readU32(funcCell, value.FuncFlagsOff)&value.FuncFlagSelfThis != 0
}

// isMarkedNonConstructor reports whether a function object carries the non-constructor marker — used
// for the Promise combinator resolve/reject element functions, which are bound functions (so their
// state is GC-traced) but must not be constructable.
func (vm *VM) isMarkedNonConstructor(ref uint32) bool {
	if vm.notCtorKey == 0 {
		return false
	}
	if cell := vm.objInternal(ref); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell {
		return false // the marker only ever goes on bound functions (newAnonBoundFnLen)
	}
	_, ok := vm.privateEntry(ref, vm.notCtorKey)
	return ok
}

// hostConstructable reports whether a host (builtin) function is a constructor: every host function is,
// unless explicitly flagged FuncFlagNonCtor (methods/statics/getters/global functions). Constructors —
// Object/Array/Error/Map/Set/Promise and ad-hoc host constructors alike — are never flagged. (User JS
// functions take the separate FuncKindJS construct path and never reach this check.)
func (vm *VM) hostConstructable(funcCell uint32) bool {
	return vm.readU32(funcCell, value.FuncFlagsOff)&value.FuncFlagNonCtor == 0
}

// isConstructor reports whether v can serve as a [[Construct]] target or newTarget (spec
// IsConstructor). Mirrors the checks vm.construct performs: a non-constructor host method/static/getter
// (FuncFlagNonCtor) and a generator JS function are not constructors; bound functions are.
func (vm *VM) isConstructor(v value.Value) bool {
	if !v.IsFunction() {
		return false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 {
		return false
	}
	if tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag != value.TagFuncCell {
		switch tag {
		case value.TagWrappedFunc:
			return false // a ShadowRealm wrapped function is never a constructor
		case value.TagProxy:
			// A proxy has [[Construct]] iff its target does (the get trap is irrelevant).
			target := vm.readU32(cell, value.ProxyTargetOff)
			return target != 0 && vm.isConstructor(value.NewFunction(target))
		case value.TagBound:
			// A bound function has [[Construct]] iff its target does — bind() of an arrow is not a constructor.
			target := vm.readU32(cell, value.BoundTargetOff)
			return !vm.isMarkedNonConstructor(v.Ref()) && target != 0 && vm.isConstructor(value.NewFunction(target))
		default:
			return !vm.isMarkedNonConstructor(v.Ref())
		}
	}
	if vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
		return vm.hostConstructable(cell)
	}
	p := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	// Generator/async functions have no [[Construct]]; nor do arrows, concise methods, and accessors —
	// all of which carry NoPrototype (a class constructor and an ordinary function keep their .prototype).
	return !p.IsGenerator && !p.IsAsync && !p.NoPrototype
}

// bindThisArg implements OrdinaryCallBindThis's ThisMode=global substitution: a non-strict callee
// invoked with a nullish this binds the global object (globalThis), and a primitive this is boxed via
// ToObject. A strict callee — or a this that is already an object — keeps the value unchanged. The only
// error path is an allocation failure while boxing (an engine fault, never a JS throw — the nullish
// case is handled here, so toObject is reached only for primitives, which never throw).
//
// fn is the callee's own function value: step 6.a.i reads globalEnv from calleeRealm.[[GlobalEnv]],
// so a function built by ANOTHER realm's Function constructor binds THAT realm's globalThis, not the
// caller's. Free (one nil check) until a second realm exists — realmsByGlobal is nil until the first
// CreateRealm — and getFunctionRealm falls back to the current global whenever it can't tell.
func (vm *VM) bindThisArg(strict bool, this, fn value.Value) (value.Value, error) {
	if strict || this.IsObjectLike() {
		return this, nil
	}
	if this == value.Undefined || this == value.Null {
		if vm.realmsByGlobal != nil {
			if g := vm.functionRealmOrCurrent(fn); g != 0 {
				return value.NewObject(g), nil
			}
		}
		return value.NewObject(vm.globalObj), nil
	}
	return vm.toObject(this) // box a String/Number/Boolean/Symbol/BigInt primitive
}

// newBoundFunction builds a Function.prototype.bind result: a callable object whose internal cell
// is a TagBound holding the target, the bound `this` (in a value box), and the bound leading
// arguments (in a dense elements cell). All state lives in mem — no Go closure — so the GC traces it.
// Bound functions have no own .prototype (using one with `new` is a later refinement).
//
// BoundFunctionCreate (10.4.1.3) step 1 is `Let proto be ? targetFunction.[[GetPrototypeOf]]()` and
// step 5 stamps THAT onto the new object — NOT %Function.prototype%. The difference is visible
// whenever the target's own [[Prototype]] was moved off %Function.prototype%: for `class B extends A`
// it is A, so `B.bind(null).make()` must still find A's statics. The read is the real internal method
// (a Proxy target fires its getPrototypeOf trap), and it runs BEFORE the first Alloc because the trap
// can execute arbitrary JS — the freshly allocated cells must not be exposed to a collection.
func (vm *VM) newBoundFunction(target, thisArg value.Value, boundArgs []value.Value) (value.Value, error) {
	proto, err := vm.getProtoResult(target.Ref())
	if err != nil {
		return value.Undefined, err
	}
	// A function object's cell: its own length and name, and an anonymous one's non-constructor
	// marker, fill the three direct entries.
	obj, err := vm.newObjectSized(value.FuncObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	protoRef := uint32(0) // a null [[Prototype]] (the trap may return null, or the target may have none)
	if proto.IsObjectLike() {
		protoRef = proto.Ref()
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, protoRef) // unconditional: newObject seeded Object.prototype
	// Nothing writes a bound this after this: a function bound to undefined (every promise resolving
	// function and combinator element) takes the shared box.
	thisBox := vm.undefThisBox
	if thisBox == 0 || thisArg != value.Undefined {
		if thisBox, err = vm.allocBox(thisArg); err != nil {
			return value.Undefined, err
		}
	}
	// The arguments are a bare elements cell: no array object around them, which nothing could see.
	n := uint32(len(boundArgs))
	args, err := vm.mem.Alloc(value.TagElements, value.ElemBodySize(n))
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(args, value.ElemLengthOff, n)
	vm.writeU32(args, value.ElemCapOff, n)
	for i, a := range boundArgs {
		vm.setElemAt(uint32(args), uint32(i), a)
	}
	cell, err := vm.mem.Alloc(value.TagBound, value.BoundBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(cell, value.BoundTargetOff, target.Ref())
	vm.writeU32(cell, value.BoundThisOff, thisBox)
	vm.writeU32(cell, value.BoundArgsOff, uint32(args))
	vm.setObjInternal(obj.Ref(), cell)
	return value.NewFunction(obj.Ref()), nil
}

// callBound invokes the bound function fn (internal cell boundCell), called on this: call the bound
// target with this = the bound this and arguments = the bound leading args followed by callArgs. A
// promise resolving function's builtin frame shows fn called on this (boundResolving).
func (vm *VM) callBound(fn, this value.Value, boundCell uint32, callArgs []value.Value) (value.Value, error) {
	target := value.NewFunction(vm.readU32(boundCell, value.BoundTargetOff))
	thisArg := vm.readBox(vm.readU32(boundCell, value.BoundThisOff))
	if bound := vm.readU32(boundCell, value.BoundArgsOff); vm.readU32(bound, value.ElemLengthOff) != 0 {
		// The bound arguments then the call's, in a window of a reused stack a nested call grows past.
		top := len(vm.boundArgs)
		vm.boundArgs = vm.appendBoundArgs(vm.boundArgs, boundCell)
		vm.boundArgs = append(vm.boundArgs, callArgs...)
		if tc := vm.objInternal(target.Ref()); vm.mem.Cell(mem.Ref(tc)).Tag == value.TagFuncCell &&
			vm.readU32(tc, value.FuncFlagsOff)&(value.FuncFlagPromiseResolve|value.FuncFlagPromiseReject) != 0 {
			vm.boundResolving = boundCall{cell: tc, fn: fn, this: this}
		}
		res, err := vm.Call(target, thisArg, vm.boundArgs[top:len(vm.boundArgs):len(vm.boundArgs)])
		vm.boundResolving = boundCall{}
		vm.boundArgs = vm.boundArgs[:top]
		return res, err
	}
	// No bound arguments, so the call's are the target's. Function.prototype.call bound to a function
	// (uncurryThis) calls it as call would, with this the first argument.
	if thisArg.IsFunction() && vm.hostTrait(target) == hostTraitCall {
		var rest []value.Value
		if len(callArgs) > 1 {
			rest = callArgs[1:]
		}
		return vm.Call(thisArg, arg(callArgs, 0), rest)
	}
	return vm.Call(target, thisArg, callArgs)
}

// argUnseen reports whether calling fn cannot observe the argument at index i: fn is an ordinary
// strict-mode function with fewer than i+1 parameters, no rest parameter, no arguments object and no
// direct eval (no environment of its own), so nothing it runs can read that argument. A caller may
// then pass undefined there instead of building the value.
func (vm *VM) argUnseen(fn value.Value, i int) bool {
	if !fn.IsFunction() {
		return false
	}
	cell := vm.objInternal(uint32(fn.Payload))
	if vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return false
	}
	p := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	return p.Strict && int(p.NumParams) <= i && !p.HasRest && !p.UsesArguments && !p.HasEnvSlots()
}

// appendBoundArgs appends the bound function boundCell's bound arguments to dst.
func (vm *VM) appendBoundArgs(dst []value.Value, boundCell uint32) []value.Value {
	args := vm.readU32(boundCell, value.BoundArgsOff)
	for i := range vm.readU32(args, value.ElemLengthOff) {
		dst = append(dst, vm.elemAt(args, i))
	}
	return dst
}

// buildArgsObject builds an Arguments exotic object (CreateUnmappedArgumentsObject /
// CreateMappedArgumentsObject): an ORDINARY object (proto = %Object.prototype%, NOT an array) with a
// non-enumerable `length`, enumerable indexed data properties for vals, @@iterator =
// %Array.prototype.values%, a `callee` (the function when sloppy, a %ThrowTypeError% poison when
// strict), and a TagArguments brand cell carrying the [[ParameterMap]]. mapBoxes is nil for an
// UNMAPPED object; otherwise mapBoxes[i] (when non-zero) is the shared parameter-binding box that
// arguments[i] aliases — appended in place of a plain copy so reads/writes track the parameter.
func (vm *VM) buildArgsObject(vals []value.Value, unmapped bool, fnVal value.Value, mapBoxes []uint32) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	ref := obj.Ref()
	if vm.realmProtoMirrorRef != 0 && vm.readU32(vm.realmProtoMirrorRef, value.RealmArgsCalleeSlot*4) == 0 {
		vm.armArgsBirth()
	}
	if len(vals)+3 <= value.DirectProps {
		if err := vm.fillArgsEntries(ref, vals, unmapped, fnVal, mapBoxes); err != nil {
			return value.Undefined, err
		}
		return vm.brandArgs(obj, mapBoxes)
	}
	lenKey, err := vm.internPropKey("length")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.appendProp(ref, lenKey, value.Number(float64(len(vals))), value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	for i, v := range vals {
		idxKey, kerr := vm.indexKey(uint32(i))
		if kerr != nil {
			return value.Undefined, kerr
		}
		if i < len(mapBoxes) && mapBoxes[i] != 0 { // a mapped index: share the parameter's binding box
			if err := vm.appendPropBox(ref, idxKey, mapBoxes[i], value.DefaultDataAttrs); err != nil {
				return value.Undefined, err
			}
		} else if err := vm.appendProp(ref, idxKey, v, value.DefaultDataAttrs); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.appendProp(ref, vm.symIterator, vm.arrayValuesFn, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	calleeKey, err := vm.internPropKey("callee")
	if err != nil {
		return value.Undefined, err
	}
	if unmapped {
		if vm.throwTypeErrorFn != value.Undefined { // poison-pill accessor (non-enumerable, non-configurable)
			if err := vm.defineAccessor(ref, calleeKey, vm.throwTypeErrorFn, vm.throwTypeErrorFn, 0); err != nil {
				return value.Undefined, err
			}
		}
	} else if err := vm.appendProp(ref, calleeKey, fnVal, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return vm.brandArgs(obj, mapBoxes)
}

// fillArgsEntries gives the fresh object ref buildArgsObject's entries for at most DirectProps-3
// arguments, in its order and attributes, written straight into the direct block: of an append's
// choke point (appendPropAt, defineAccessor), a fresh object that is no scope object, no prototype
// and no object a protector watches keeps only the indexed-entry flag and the shape and index upkeep.
func (vm *VM) fillArgsEntries(ref uint32, vals []value.Value, unmapped bool, fnVal value.Value, mapBoxes []uint32) error {
	lenKey, err := vm.internPropKey("length")
	if err != nil {
		return err
	}
	calleeKey, err := vm.internPropKey("callee")
	if err != nil {
		return err
	}
	put := func(key uint32, v value.Value, flags uint32) error {
		count := vm.readU32(ref, value.ObjCountOff)
		cellRef, eOff, err := vm.heap.WriteEntry(ref, count, key, v, flags)
		if err != nil {
			return err
		}
		vm.heap.ShapeAppended(ref, key, cellRef, eOff, count+1, vm.shapeRoot())
		return vm.heap.IndexAppended(ref, key, cellRef, eOff, count+1)
	}
	if err := put(lenKey, value.Number(float64(len(vals))), value.PropWritable|value.PropConfigurable); err != nil {
		return err
	}
	for i, v := range vals {
		key, err := vm.indexKey(uint32(i))
		if err != nil {
			return err
		}
		if i < len(mapBoxes) && mapBoxes[i] != 0 {
			v = value.NewBox(mapBoxes[i])
		}
		if err := put(key, v, value.DefaultDataAttrs); err != nil {
			return err
		}
	}
	if len(vals) > 0 {
		vm.writeU32(ref, value.ObjFlagsOff, vm.readU32(ref, value.ObjFlagsOff)|value.ObjHasIndexedEntry)
		vm.dropIdxMemo()
	}
	if err := put(vm.symIterator, vm.arrayValuesFn, value.PropWritable|value.PropConfigurable); err != nil {
		return err
	}
	if !unmapped {
		return put(calleeKey, fnVal, value.PropWritable|value.PropConfigurable)
	}
	if vm.throwTypeErrorFn == value.Undefined {
		return nil
	}
	cell, err := vm.makeAccessor(vm.throwTypeErrorFn, vm.throwTypeErrorFn)
	if err != nil {
		return err
	}
	return put(calleeKey, value.Value{Kind: 0, Payload: uint64(cell)}, value.PropAccessor)
}

// armArgsBirth interns the keys the call kernel's arguments object birth reads and republishes the
// realm protos cell that holds them, at the first arguments object the bytecode tier builds.
func (vm *VM) armArgsBirth() {
	if _, err := vm.internPropKey("callee"); err != nil {
		return
	}
	for i := range value.RealmArgsIndexKeys {
		if _, err := vm.indexKey(uint32(i)); err != nil {
			return
		}
	}
	vm.publishRealmProtos()
}

// brandArgs gives the arguments object obj its brand and [[ParameterMap]] cell.
func (vm *VM) brandArgs(obj value.Value, mapBoxes []uint32) (value.Value, error) {
	ref := obj.Ref()
	// Brand + [[ParameterMap]] cell: mapCount is the highest mapped index + 1 (trailing-unmapped slots
	// within range store 0); 0 = an unmapped object (a pure brand, for Object.prototype.toString).
	mapCount := uint32(0)
	for i, b := range mapBoxes {
		if b != 0 {
			mapCount = uint32(i) + 1
		}
	}
	cell, err := vm.mem.Alloc(value.TagArguments, value.ArgsBodySize(mapCount))
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(cell, value.ArgsMapCountOff, mapCount)
	for i := uint32(0); i < mapCount; i++ {
		vm.writeU32(cell, value.ArgsSlotsOff+int(i)*4, mapBoxes[i])
	}
	vm.setObjInternal(ref, cell)
	return obj, nil
}

// templateObject implements GetTemplateObject for tagged-template site siteIdx in the current
// module: returns the realm-cached frozen template object if present, else builds it (the cooked
// `strings` array with a frozen, non-enumerable `.raw` array), freezes it, caches it, and returns
// it — so every evaluation of the same site hands the tag function the SAME object.
func (vm *VM) templateObject(siteIdx uint16) (value.Value, error) {
	key := uint64(vm.curMid)<<32 | uint64(siteIdx)
	if ref, ok := vm.templateCache[key]; ok {
		return value.NewObject(ref), nil
	}
	site := vm.art.Templates[siteIdx]
	cooked, err := vm.fixedCookedArray(site.Cooked, site.CookedValid)
	if err != nil {
		return value.Undefined, err
	}
	raw, err := vm.fixedStringArray(site.Raw)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.freezeObjectRef(raw.Ref()); err != nil {
		return value.Undefined, err
	}
	rawKey, err := vm.internPropKey("raw")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(cooked.Ref(), rawKey, raw, 0); err != nil { // .raw: non-enumerable, non-writable, non-configurable
		return value.Undefined, err
	}
	if err := vm.freezeObjectRef(cooked.Ref()); err != nil {
		return value.Undefined, err
	}
	if vm.templateCache == nil {
		vm.templateCache = map[uint64]uint32{}
	}
	vm.templateCache[key] = cooked.Ref()
	return cooked, nil
}

// fixedStringArray builds a fresh Array whose elements are the given strings (each AllocString'd).
func (vm *VM) fixedStringArray(parts []string) (value.Value, error) {
	arr, err := vm.newArray(uint32(len(parts)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, s := range parts {
		sv, serr := vm.AllocString(s)
		if serr != nil {
			return value.Undefined, serr
		}
		if elems != 0 {
			vm.setElemAt(elems, uint32(i), sv)
		}
	}
	return arr, nil
}

// fixedCookedArray is fixedStringArray for a tagged template's cooked segments: where valid[i] is
// false (an invalid escape) the element is undefined rather than a string. A nil valid means every
// segment is valid (the common case).
func (vm *VM) fixedCookedArray(parts []string, valid []bool) (value.Value, error) {
	arr, err := vm.newArray(uint32(len(parts)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, s := range parts {
		sv := value.Undefined
		if valid == nil || valid[i] {
			if sv, err = vm.AllocString(s); err != nil {
				return value.Undefined, err
			}
		}
		if elems != 0 {
			vm.setElemAt(elems, uint32(i), sv)
		}
	}
	return arr, nil
}

// freezeObjectRef applies SetIntegrityLevel(O, frozen): prevent extensions, clear every own
// property's configurable bit (and a data property's writable bit), and lock an array's dense
// elements + length. The shared core of Object.freeze and the tagged-template object build.
func (vm *VM) freezeObjectRef(ref uint32) error {
	if _, err := vm.doPreventExtensions(vm.refValue(ref)); err != nil {
		return err
	}
	vm.notePromiseObject(ref)
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, _ uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff) &^ value.PropConfigurable
		if f&value.PropAccessor == 0 {
			f &^= value.PropWritable
		}
		vm.writeU32(cellRef, eOff+value.PropFlagsOff, f)
		return true
	})
	if err := vm.freezeDataAccessors(ref); err != nil {
		return err
	}
	if elems := vm.arrayElements(ref); elems != 0 {
		return vm.arraySetIntegrity(elems, true)
	}
	return nil
}

// isArgumentsObject reports whether objRef is an Arguments exotic object — it carries a TagArguments
// internal cell (its [[ParameterMap]] brand). Used by Object.prototype.toString ("[object Arguments]")
// and the mapped-index alias hooks.
func (vm *VM) isArgumentsObject(objRef uint32) bool {
	cell := vm.objInternal(objRef)
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagArguments
}

// argMappedBox returns the shared parameter box for a mapped arguments index — the box arguments[i]
// aliases — or 0 when objRef is not an Arguments object, the key is not an in-range mapped index, or
// the index has been unmapped (delete / non-writable redefine). cell is the TagArguments internal cell.
func (vm *VM) argMappedBox(objRef, keyRef uint32) uint32 {
	cell := vm.objInternal(objRef)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagArguments {
		return 0
	}
	mapCount := vm.readU32(cell, value.ArgsMapCountOff)
	if mapCount == 0 || vm.isSymbolKey(keyRef) {
		return 0
	}
	idx, ok := canonicalIndexString(vm.mem.ReadString(keyRef))
	if !ok || idx >= mapCount {
		return 0
	}
	return vm.readU32(cell, value.ArgsSlotsOff+int(idx)*4)
}

// argUnmap clears the [[ParameterMap]] entry for a mapped arguments index (delete / non-writable or
// accessor redefine breaks the alias). A no-op when objRef is not an Arguments object or idx is out
// of the mapped range.
func (vm *VM) argUnmap(objRef uint32, idx uint32) {
	cell := vm.objInternal(objRef)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagArguments {
		return
	}
	if idx < vm.readU32(cell, value.ArgsMapCountOff) {
		vm.writeU32(cell, value.ArgsSlotsOff+int(idx)*4, 0)
	}
}

// argDetachBox breaks the box sharing of a mapped arguments DATA index: it gives keyRef's entry its
// own box (a copy of the current value), so the parameter binding (still on the old shared box) and
// arguments[i] no longer alias. Used when a redefine makes the index non-writable. A no-op for an
// accessor entry (its storage is already a private accessor cell, not the shared box).
func (vm *VM) argDetachBox(objRef, keyRef uint32) {
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if nameRef != keyRef {
			return true
		}
		if vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropAccessor == 0 {
			// Unshare: replace the KindBox alias with the current value stored INLINE (an unaliased
			// entry is just an inline value).
			vm.writeCellValue(cellRef, eOff+value.PropValueOff, vm.entryValue(cellRef, eOff))
		}
		return false
	})
}

// argumentsValue returns what belongs in the callee's ArgumentsReg.
//
// For an ArgsLengthOnly callee (compiler.argumentsLengthOnly: every reference is
// `arguments.length`) that is the ARGUMENT COUNT as a Number, and NO object is built -- newObject,
// the "length" intern, an appendProp per index, @@iterator and callee are all skipped. The compiler
// reads the slot directly for `arguments.length`, so nothing can observe the difference.
//
// Every bind path routes through here so the six of them cannot drift.
func (vm *VM) argumentsValue(callee *bytecode.FuncProto, args []value.Value, fnVal value.Value, mapBoxes []uint32) (value.Value, error) {
	if callee.ArgsLengthOnly {
		return value.Number(float64(len(args))), nil
	}
	return vm.buildArgsObject(args, callee.Strict || !callee.SimpleParams, fnVal, mapBoxes)
}

// makeArguments builds the arguments object for a callee that references `arguments`, reading the c
// call arguments from the caller frame at [base+2, base+2+c). calleeFrame/callee are the callee's
// freshly-pushed frame + proto: for a MAPPED (sloppy, simple-param) callee, each mapped parameter
// slot is boxed in place here and its box shared with the matching index, so arguments[i] aliases
// the parameter binding. (The compiler still EMITS the prologue OpBoxLocal for those slots —
// compiler.go's mappedArgs arm — and relies on its idempotence; it does not suppress it.)
func (vm *VM) makeArguments(frame mem.Ref, base, c uint16, calleeFrame mem.Ref, callee *bytecode.FuncProto, fnVal value.Value) (value.Value, error) {
	vals := make([]value.Value, c)
	for i := uint16(0); i < c; i++ {
		vals[i] = vm.getReg(frame, base+2+i)
	}
	mapBoxes := vm.mappedArgBoxes(calleeFrame, callee, c)
	return vm.argumentsValue(callee, vals, fnVal, mapBoxes)
}

// mappedArgBoxes boxes the mapped parameter slots of a sloppy simple-param callee in its frame and
// returns the per-index shared box refs (nil for an unmapped callee). Mapped indices are positions
// [0, min(numFormals, nargs)) whose name is not shadowed by a later duplicate parameter
// (MappedParamSlots[i] == argUnmapped marks a shadowed/unmapped position). Each mapped slot is
// boxed in place (R[slot] = box(R[slot])) and the box shared with arguments[i].
// The compiler does NOT suppress the prologue OpBoxLocal for these slots — it emits it
// unconditionally and relies on the op being IDEMPOTENT (vm.dispatch's arm re-uses an existing box;
// SvcBoxLocal returns the same ref). So a slot NOT reached here — index >= min(nargs, numFormals),
// or a non-register call path — is still boxed by the prologue. Every mapped param therefore holds
// a box once the prologue has run, whatever the argument count was.
func (vm *VM) mappedArgBoxes(calleeFrame mem.Ref, callee *bytecode.FuncProto, nargs uint16) []uint32 {
	if !callee.MappedArgs || len(callee.MappedParamSlots()) == 0 {
		return nil
	}
	if callee.ArgsLengthOnly {
		return nil // no arguments object is built, so there is nothing for a box to alias into
	}
	n := len(callee.MappedParamSlots())
	if int(nargs) < n {
		n = int(nargs)
	}
	boxes := make([]uint32, n)
	for i := 0; i < n; i++ {
		slot := callee.MappedParamSlots()[i]
		if slot == bytecode.ArgUnmapped {
			continue
		}
		box, err := vm.allocBox(vm.getReg(calleeFrame, slot))
		if err != nil {
			return boxes // an alloc failure leaves the rest unmapped — degrades to a plain copy, never wrong
		}
		vm.setReg(calleeFrame, slot, value.NewBox(box))
		boxes[i] = box
	}
	return boxes
}

// argumentsFromSlice builds the arguments object from a Go slice — the vm.Call / construct / generator
// path. Always UNMAPPED (mapped aliasing is materialized on the register-call path, which owns the
// callee frame); strict picks the poison `callee`, fnVal supplies the sloppy data `callee`.
func (vm *VM) argumentsFromSlice(args []value.Value, strict bool, fnVal value.Value) (value.Value, error) {
	return vm.buildArgsObject(args, strict, fnVal, nil)
}

// makeRest builds a rest parameter's array — the call arguments at index numParams onward, read from
// the caller frame at [base+2+numParams, base+2+c). Empty when there are no extra arguments. The
// OpCall-path counterpart of makeArguments (which takes all of them).
func (vm *VM) makeRest(frame mem.Ref, base, numParams, c uint16) (value.Value, error) {
	var n uint16
	if c > numParams {
		n = c - numParams
	}
	arr, err := vm.newArray(uint32(n))
	if err != nil {
		return value.Undefined, err
	}
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		for i := uint16(0); i < n; i++ {
			vm.setElemAt(elems, uint32(i), vm.getReg(frame, base+2+numParams+i))
		}
	}
	return arr, nil
}

// restFromSlice builds a rest parameter's array (a real Array, NOT an arguments object) from a Go
// slice — the vm.Call / construct path.
func (vm *VM) restFromSlice(args []value.Value, numParams uint16) (value.Value, error) {
	var tail []value.Value
	if int(numParams) < len(args) {
		tail = args[numParams:]
	}
	arr, err := vm.newArray(uint32(len(tail)))
	if err != nil {
		return value.Undefined, err
	}
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		for i, a := range tail {
			vm.setElemAt(elems, uint32(i), a)
		}
	}
	return arr, nil
}

// AllocString allocates a JS string with the given contents in the VM's memory and returns
// its value. Host builtins use it to build thrown-error messages and string results that must
// live in vm memory (surviving the frame unwind), mirroring the engine's own error strings.
//
// "Contents" means a sequence of UTF-16 code units, so the WTF-8 bytes handed in must be canonical —
// and the Go-side string building that produces them cannot keep that invariant on its own. A builder,
// a `+` or a strings.Repeat splices byte slices, and a piece ending in a lone high surrogate meeting one
// starting with a lone low surrogate spells a valid pair in 3+3 bytes where the encoding writes 4;
// downstream, where string identity is BYTE identity, that value is not === to its own literal. The `+`
// OPERATOR repairs its own seam in concatStrRefs and a rope repairs its leaf boundaries in flattenStr,
// neither of which comes through here. This is the same repair for every host builtin at once, applied
// where Go-built bytes enter the arena instead of at each of Array#join, String#concat, #replace,
// #replaceAll, #repeat and String.raw — all of which spliced without it. Canonicalize returns s
// untouched and unallocated when there is nothing to fuse, which is nearly always.
func (vm *VM) AllocString(s string) (value.Value, error) {
	s = wtf8.Canonicalize(s)
	ref, err := vm.mem.AllocString(tagString, s, uint32(len(s)))
	if err != nil {
		return value.Undefined, err
	}
	vm.heap.SetStrASCII(uint32(ref), wtf8.IsASCII(s))
	return value.NewString(ref), nil
}

// StringContent returns the contents of a JS string value, or ("", false) if v is not a
// string. Host builtins use it to inspect string arguments (e.g. SameValue over two strings,
// which compares by content) and thrown-error messages.
func (vm *VM) StringContent(v value.Value) (string, bool) {
	if !v.IsString() {
		return "", false
	}
	flat, err := vm.flattenStr(v.Ref()) // flatten a cons before reading its bytes
	if err != nil {
		return "", true
	}
	return vm.internedString(flat), true
}

// DefineHostObject binds a global object whose named properties are host functions — the
// shape of a builtin namespace such as the test262 `assert`. Each method becomes a callable
// property reachable by a member call (o.m(args), this = the object). Distinct from a bare
// DefineHostFunc, which binds a callable directly; a callable that ALSO carries properties
// (a function object) is a later addition.
func (vm *VM) DefineHostObject(name string, methods map[string]HostFunc) error {
	obj, err := vm.newObject()
	if err != nil {
		return err
	}
	for _, m := range slices.Sorted(maps.Keys(methods)) {
		key, err := vm.internPropKey(m)
		if err != nil {
			return err
		}
		fnVal, err := vm.DefineHostFunc(methods[m])
		if err != nil {
			return err
		}
		if err := vm.setProp(obj.Ref(), key, fnVal); err != nil {
			return err
		}
	}
	return vm.DefineGlobal(name, obj)
}

// NewObject allocates an empty plain object and returns its value. Host builtins use it to build
// result and exotic objects (e.g. a Test262Error instance).
func (vm *VM) NewObject() (value.Value, error) { return vm.newObject() }

// NewIterResult is CreateIterResultObject(v, done): a plain { value, done }.
func (vm *VM) NewIterResult(v value.Value, done bool) (value.Value, error) {
	return vm.iterResult(v, done)
}

// SetProperty sets property name on an object-or-function value (array-aware). A non-object
// target is a no-op, mirroring sloppy-mode assignment. An ordinary name is interned once, in the name
// cache, whose inline cache answers a write to an own writable data property.
func (vm *VM) SetProperty(obj value.Value, name string, v value.Value) error {
	if !obj.IsObjectLike() {
		return nil
	}
	e, err := vm.cachedName(name)
	if err != nil {
		return err
	}
	if !e.plain {
		return vm.setMember(obj.Ref(), name, v)
	}
	switch vm.setOwnCached(obj.Ref(), e.key, v, &e.ic) {
	case ownSetDone:
		return nil
	case ownSetAbsent:
		_, err = vm.setInherited(obj.Ref(), e.key, v)
		return err
	}
	_, err = vm.setPropResult(obj.Ref(), e.key, v)
	return err
}

// GetProperty reads property name from an object-or-function value (array-aware); undefined for
// a non-object target or an absent property. An ordinary name is read as GetPropertyCached reads it,
// through the name cache.
func (vm *VM) GetProperty(obj value.Value, name string) (value.Value, error) {
	if !obj.IsObjectLike() {
		return value.Undefined, nil
	}
	e, err := vm.cachedName(name)
	if err != nil {
		return value.Undefined, err
	}
	if e.plain {
		return vm.GetPropertyCached(obj, e.key, &e.ic)
	}
	if f := vm.taOwnGetter(obj.Ref(), e.key); f != nil {
		return f(vm, obj, nil)
	}
	return vm.getMember(obj.Ref(), name)
}

// GetPropertyRef is GetProperty for a name already interned (InternKey) that PlainPropKey accepts,
// read with no hashing of the name.
func (vm *VM) GetPropertyRef(obj value.Value, keyRef uint32) (value.Value, error) {
	if !obj.IsObjectLike() {
		return value.Undefined, nil
	}
	objRef := obj.Ref()
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyGet(t, h, keyRef, obj)
	}
	return vm.readMember(obj, objRef, keyRef)
}

// A PropCache is a host's inline cache of one property key (GetPropertyCached, SetPropertyCached),
// re-validated on every use as opGetProp's per-name cache is, so a stale entry only misses: the entry
// slot (entrySlot) the key was last found at as an own data property, and the last receiver found
// to have no own property by it, with what proves it still has none (absentFor).
type PropCache struct {
	idx                                             uint32
	absentObj, absentCount, absentEpoch, absentGone uint32
}

// absentFor is whether objRef is known to have no own property by c's key: it is the receiver c
// found none on, and it has gained no name since. A name comes only with an append, which raises the
// entry count, or back after a removal, which heap.Removals counts; a sweep that could free the
// object and give its ref to another bumps the chain epoch.
func (vm *VM) absentFor(c *PropCache, objRef uint32) bool {
	return c.absentObj == objRef && c.absentEpoch == vm.chainEpoch && c.absentGone == vm.heap.Removals() &&
		c.absentCount == vm.readU32(objRef, value.ObjCountOff)
}

// noteAbsent records in c that objRef has no own property by c's key.
func (vm *VM) noteAbsent(c *PropCache, objRef uint32) {
	c.absentObj, c.absentEpoch, c.absentGone = objRef, vm.chainEpoch, vm.heap.Removals()
	c.absentCount = vm.readU32(objRef, value.ObjCountOff)
}

// GetPropertyCached is GetPropertyRef with a host's cache c of keyRef: an own data property of a
// plain object, a function or an array at c's slot is read with no lookup, and so is the prototype
// chain of a receiver c knows has no own property by it. A miss looks the name up once and refills
// c; a name the object does not own is answered by the prototype chain cache when it can be.
func (vm *VM) GetPropertyCached(obj value.Value, keyRef uint32, c *PropCache) (value.Value, error) {
	if !obj.IsObjectLike() || vm.anyDeferredNs {
		return vm.GetPropertyRef(obj, keyRef)
	}
	objRef := obj.Ref()
	if in := vm.objInternal(objRef); in != 0 && !vm.entriesAnswer(in) {
		return vm.GetPropertyRef(obj, keyRef)
	}
	if cell, eOff, ok := vm.slotEntry(objRef, c.idx); ok {
		if v, ok := vm.cachedData(cell, eOff, keyRef); ok {
			return v, nil
		}
	}
	if !vm.absentFor(c, objRef) {
		cell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
		if found {
			if flags&(value.PropAccessor|value.PropDeleted) == 0 {
				c.idx = vm.entrySlot(objRef, cell, eOff)
				if v := vm.entryValue(cell, eOff); !v.IsMissing() {
					return v, nil
				}
			}
			return vm.readMember(obj, objRef, keyRef)
		}
		vm.noteAbsent(c, objRef)
	}
	p := vm.readU32(objRef, value.ObjProtoOff)
	if p == 0 {
		return value.Undefined, nil
	}
	if v, ok, err := vm.chainProbe(obj, p, keyRef); ok {
		return v, err
	}
	return vm.readMember(obj, objRef, keyRef)
}

// DataPropertyCached is [[Get]] of keyRef, a name PlainPropKey accepts, on obj with no code run, V8's
// JSReceiver::GetDataProperty, and with GetPropertyCached's caches: the value of the data property
// the walk up obj's prototype chain finds first. ok is false where the read would not be that: the
// walk meets a proxy or a deferred namespace, finds an accessor or a binding not yet initialized, or
// finds nothing.
func (vm *VM) DataPropertyCached(obj value.Value, keyRef uint32, c *PropCache) (value.Value, bool) {
	if !obj.IsObjectLike() || vm.anyDeferredNs {
		return value.Undefined, false
	}
	objRef := obj.Ref()
	if in := vm.objInternal(objRef); in != 0 && vm.mem.Cell(mem.Ref(in)).Tag == value.TagProxy {
		return value.Undefined, false
	}
	if cell, eOff, ok := vm.slotEntry(objRef, c.idx); ok {
		if v, ok := vm.cachedData(cell, eOff, keyRef); ok {
			return v, true
		}
	}
	if !vm.absentFor(c, objRef) {
		cell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
		if found {
			if flags&(value.PropAccessor|value.PropDeleted) != 0 {
				return value.Undefined, false
			}
			c.idx = vm.entrySlot(objRef, cell, eOff)
			return vm.dataEntry(cell, eOff)
		}
		vm.noteAbsent(c, objRef)
	}
	start := vm.readU32(objRef, value.ObjProtoOff)
	if start == 0 {
		return value.Undefined, false
	}
	if e := vm.chainSlot(start, keyRef); e != nil {
		if e.holder == 0 {
			return value.Undefined, false
		}
		if e.idx < vm.readU32(e.holder, value.ObjCountOff) {
			cell, off := vm.heap.EntryAt(e.holder, e.idx)
			flags := vm.readU32(cell, off+value.PropFlagsOff)
			if vm.readU32(cell, off+value.PropNameOff) == keyRef && flags&(value.PropDeleted|value.PropPrivate) == 0 {
				if flags&value.PropAccessor != 0 {
					return value.Undefined, false
				}
				return vm.dataEntry(cell, off)
			}
		}
	}
	for o := start; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if in := vm.objInternal(o); in != 0 && vm.mem.Cell(mem.Ref(in)).Tag == value.TagProxy {
			return value.Undefined, false
		}
		cell, off, flags, found := vm.ownEntry(o, keyRef)
		if !found {
			continue
		}
		vm.chainFill(start, o, keyRef, cell, off)
		if flags&value.PropAccessor != 0 {
			return value.Undefined, false
		}
		return vm.dataEntry(cell, off)
	}
	vm.chainFill(start, 0, keyRef, 0, 0)
	return value.Undefined, false
}

// GetterCached is the getter of the accessor property keyRef, a name PlainPropKey accepts, that the
// walk up obj's prototype chain finds first, with no code run and GetPropertyCached's caches: V8's
// LookupIterator in its ACCESSOR state and the AccessorPair's getter. ok is false where the walk
// meets a proxy, an exotic object or a deferred namespace, or finds a data property or nothing.
func (vm *VM) GetterCached(obj value.Value, keyRef uint32, c *PropCache) (value.Value, bool) {
	if !obj.IsObjectLike() || vm.anyDeferredNs {
		return value.Undefined, false
	}
	objRef := obj.Ref()
	if in := vm.objInternal(objRef); in != 0 && !vm.entriesAnswer(in) {
		return value.Undefined, false
	}
	if !vm.absentFor(c, objRef) {
		cell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
		if found {
			return vm.getterEntry(cell, eOff, flags)
		}
		vm.noteAbsent(c, objRef)
	}
	start := vm.readU32(objRef, value.ObjProtoOff)
	if start == 0 {
		return value.Undefined, false
	}
	if e := vm.chainSlot(start, keyRef); e != nil {
		if e.holder == 0 {
			return value.Undefined, false
		}
		if e.idx < vm.readU32(e.holder, value.ObjCountOff) {
			cell, off := vm.heap.EntryAt(e.holder, e.idx)
			flags := vm.readU32(cell, off+value.PropFlagsOff)
			if vm.readU32(cell, off+value.PropNameOff) == keyRef && flags&(value.PropDeleted|value.PropPrivate) == 0 {
				return vm.getterEntry(cell, off, flags)
			}
		}
	}
	for o := start; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if in := vm.objInternal(o); in != 0 && !vm.entriesAnswer(in) {
			return value.Undefined, false
		}
		cell, off, flags, found := vm.ownEntry(o, keyRef)
		if !found {
			continue
		}
		vm.chainFill(start, o, keyRef, cell, off)
		return vm.getterEntry(cell, off, flags)
	}
	vm.chainFill(start, 0, keyRef, 0, 0)
	return value.Undefined, false
}

// getterEntry is the getter of the accessor entry at (cell, off) of flags: ok false for a data
// entry, a deleted one, or a legacy one (which reads as data).
func (vm *VM) getterEntry(cell uint32, off int, flags uint32) (value.Value, bool) {
	if flags&(value.PropAccessor|value.PropDeleted) != value.PropAccessor {
		return value.Undefined, false
	}
	acc := vm.entryPayload(cell, off)
	if vm.isLegacyAcc(acc) {
		return value.Undefined, false
	}
	return vm.accessorGetter(acc), true
}

// dataEntry is a data entry's value, ok false for a namespace's binding not yet initialized.
func (vm *VM) dataEntry(cell uint32, off int) (value.Value, bool) {
	v := vm.entryValue(cell, off)
	return v, !v.IsMissing()
}

// entriesAnswer is whether an object with internal cell in has its own properties of the keys
// PlainPropKey accepts only in its entries, as readMember reads a level of it: a function or an
// array.
func (vm *VM) entriesAnswer(in uint32) bool {
	switch vm.mem.Cell(mem.Ref(in)).Tag {
	case value.TagFuncCell, value.TagElements, value.TagArrayDict:
		return true
	}
	return false
}

// SetPropertyRef is strict-mode obj[key] = v (ObjectSet) for a name already interned that
// PlainPropKey accepts.
func (vm *VM) SetPropertyRef(obj value.Value, keyRef uint32, v value.Value) error {
	return vm.setPropValue(obj, keyRef, v, true)
}

// SetPropertyCached is SetPropertyRef with the cache GetPropertyCached keeps: a hit on an own
// writable data property is the whole [[Set]], as opSetProp's inline cache hit is.
func (vm *VM) SetPropertyCached(obj value.Value, keyRef uint32, v value.Value, c *PropCache) error {
	if obj.IsObjectLike() {
		switch vm.setOwnCached(obj.Ref(), keyRef, v, c) {
		case ownSetDone:
			return nil
		case ownSetAbsent:
			ok, err := vm.setInherited(obj.Ref(), keyRef, v)
			if err == nil && !ok {
				err = vm.strictSetFail(true, obj, keyRef)
			}
			return err
		}
	}
	return vm.SetPropertyRef(obj, keyRef, v)
}

// ownSet is what setOwnCached found.
type ownSet uint8

const (
	ownSetNone   ownSet = iota // the generic [[Set]] decides
	ownSetDone                 // v went to an own writable data property
	ownSetAbsent               // no own property by the key: [[Set]] goes on from the prototype
)

// setOwnCached writes v to objRef's own writable data property keyRef when objRef is an ordinary
// object, with c caching where the property is: then the write is the whole [[Set]], in either mode. A
// key objRef has no own property by, which c may know without a lookup, is ownSetAbsent, so [[Set]]
// goes on from the prototype (setInherited) without looking for it again.
func (vm *VM) setOwnCached(objRef, keyRef uint32, v value.Value, c *PropCache) ownSet {
	if vm.objInternal(objRef) != 0 || vm.readU32(objRef, value.ObjFlagsOff)&value.ObjModuleNamespace != 0 {
		return ownSetNone
	}
	cell, eOff, ok := vm.ownDataAt(objRef, keyRef, c.idx)
	if !ok {
		if vm.absentFor(c, objRef) {
			return ownSetAbsent
		}
		var flags uint32
		var found bool
		if cell, eOff, flags, found = vm.ownEntry(objRef, keyRef); !found {
			vm.noteAbsent(c, objRef)
			return ownSetAbsent
		}
		if flags&(value.PropAccessor|value.PropDeleted) != 0 {
			return ownSetNone
		}
		c.idx = vm.entrySlot(objRef, cell, eOff)
	}
	if vm.readU32(cell, eOff+value.PropFlagsOff)&value.PropWritable == 0 {
		return ownSetNone
	}
	vm.setEntryValue(objRef, cell, eOff, v)
	return ownSetDone
}

// cachedData is the value of the entry at eOff in cell when it is a present data property named
// keyRef: a host's property cache hit, its name, flags and value read past one bounds check.
func (vm *VM) cachedData(cell uint32, eOff int, keyRef uint32) (value.Value, bool) {
	e := vm.mem.Bytes()[int(cell)+mem.CellHeaderSize+eOff:][:value.PropEntrySize]
	if *(*uint32)(unsafe.Pointer(&e[value.PropNameOff])) != keyRef ||
		*(*uint32)(unsafe.Pointer(&e[value.PropFlagsOff]))&(value.PropAccessor|value.PropDeleted) != 0 {
		return value.Value{}, false
	}
	v := value.FromPair(*(*[2]uint64)(unsafe.Pointer(&e[value.PropValueOff])))
	if v.IsBox() {
		v = vm.heap.ReadBox(v.Ref())
	}
	return v, !v.IsMissing()
}

// ownDataAt is where objRef's entry at slot idx (entrySlot) is when it is a data property named
// keyRef.
func (vm *VM) ownDataAt(objRef, keyRef, idx uint32) (uint32, int, bool) {
	cell, eOff, ok := vm.slotEntry(objRef, idx)
	if !ok || vm.readU32(cell, eOff+value.PropNameOff) != keyRef {
		return 0, 0, false
	}
	return cell, eOff, vm.readU32(cell, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted) == 0
}

// entrySlot is where objRef's entry at eOff in cell is among its entries, counting the direct ones
// first and then each extension cell's in chain order: the hint a PropKey keeps. An entry not in
// objRef's chain gets a slot no lookup finds.
func (vm *VM) entrySlot(objRef, cell uint32, eOff int) uint32 {
	if cell == objRef {
		return uint32((eOff - value.ObjEntriesOff) / value.PropEntrySize)
	}
	slot := uint32(vm.heap.DirectCap(objRef))
	for c := vm.readU32(objRef, value.ObjNextOff); c != 0; c = vm.readU32(c, value.ExtNextOff) {
		if c == cell {
			return slot + uint32((eOff-value.ExtEntriesOff)/value.PropEntrySize)
		}
		slot += value.ExtProps
	}
	return math.MaxUint32
}

// slotEntry is the cell and offset of objRef's entry at slot (entrySlot), when objRef has that many
// entries.
func (vm *VM) slotEntry(objRef, slot uint32) (uint32, int, bool) {
	if eOff, ok := vm.directEntryOff(objRef, slot); ok {
		return objRef, eOff, true
	}
	if slot >= vm.readU32(objRef, value.ObjCountOff) {
		return 0, 0, false
	}
	e := slot - uint32(vm.heap.DirectCap(objRef))
	cell := vm.readU32(objRef, value.ObjNextOff)
	for ; e >= value.ExtProps && cell != 0; e -= value.ExtProps {
		cell = vm.readU32(cell, value.ExtNextOff)
	}
	if cell == 0 {
		return 0, 0, false
	}
	return cell, value.ExtEntriesOff + int(e)*value.PropEntrySize, true
}

// PlainPropKey reports whether name is no array index, no canonical numeric string and not
// "length", so arrays and typed arrays read it as an ordinary property.
func PlainPropKey(name string) bool {
	if name == "length" {
		return false
	}
	if _, ok := canonicalIndexString(name); ok {
		return false
	}
	_, ok := canonicalNumericIndex(name)
	return !ok
}

// ToNumber, ToBoolean, and ToString expose JS coercion to host builtins (Number/Boolean/String/
// isNaN and the like).
func (vm *VM) ToNumber(v value.Value) float64 {
	if v.Kind == value.KindNumber {
		return math.Float64frombits(v.Payload)
	}
	return vm.toNumber(v)
}
func (vm *VM) ToBoolean(v value.Value) bool  { return vm.toBoolean(v) }
func (vm *VM) ToString(v value.Value) string { return vm.toString(v) }

// callHost invokes the host (Go) builtin of function cell `cell`, the callee R[base+1], with `this` =
// R[base] and the argc arguments in R[base+2 .. base+1+argc], writing the result to R[dst]. A
// *ThrownError it returns unwinds like any JS throw; any other error is an engine fault. The OpCall
// dispatch in Run resolves host-vs-JS from the function cell and calls this for the host case (the JS
// case is handled inline there, since it drives the call stack).
//
// cell names the builtin and, against the running realm, whether the call needs to run under the
// callee's own [[Realm]] (calleeRealmSwitch, the rare case that reads the callee).
func (vm *VM) callHost(frame mem.Ref, dst, base, argc uint16, cell uint32) error {
	hostIdx := vm.readU32(cell, value.FuncTargetOff)
	if hostIdx >= uint32(len(vm.hostFuncs)) || vm.hostFuncs[hostIdx] == nil {
		return fmt.Errorf("%w: host function id %d out of range", ErrUnknownOpcode, hostIdx)
	}
	// A host builtin is arbitrary engine code: Object.defineProperty / setPrototypeOf / delete can
	// mutate a prototype chain, and the bytecode dispatch loop reaches them HERE rather than through
	// vm.Call, which is where the idxHas memo is invalidated. Without this,
	// `Object.defineProperty(Array.prototype,"3",{set})` after the memo warmed would leave `a[3]=9`
	// taking the dense path past the inherited setter, on the bytecode tier only.
	vm.dropIdxMemo()
	this := vm.getReg(frame, base)
	// An activation, so it may cost stack — see enterHostActivation.
	sp := vm.mem.ReadUint64(mem.HdrStackSP)
	ha, ferr := vm.enterHostActivation()
	if ferr != nil {
		return ferr
	}
	e := vm.hostEntry()
	vm.hostCallDepth = e.depth + 1 // suppress GC while this host builtin runs (its Go locals aren't roots)
	var savedRealm *realmFields
	var swapped bool
	if vm.realmsByGlobal != nil && !vm.sameRealmHostCell(cell) {
		savedRealm, swapped = vm.calleeRealmSwitch(vm.getReg(frame, base+1))
		if swapped {
			e.global, e.held = vm.globalObj, int32(len(vm.heldRealms))
		}
	}
	savedNT := vm.takeNewTarget()
	// The arguments are the caller's operand region itself (regWindow), which the caller's frame
	// keeps alive and nothing writes until the call returns. Convention: a host builtin neither
	// writes nor retains its args slice (everything durable is copied into mem cells already).
	savedCell, acts := vm.hostCell, vm.pushHostAct(cell, this, vm.hostNewTarget.IsObjectLike())
	vm.hostCell = cell
	var ph value.Value
	var pa int
	if vm.profiling {
		ph, pa = vm.profEnterHost(vm.getReg(frame, base+1))
	}
	res, err := vm.hostFuncs[hostIdx](vm, this, vm.regWindow(frame, base+2, argc))
	if vm.profiling {
		vm.profLeaveHost(ph, pa)
	}
	vm.hostCell, vm.hostActs = savedCell, vm.hostActs[:acts]
	vm.hostNewTarget = savedNT
	if vm.hostCallDepth != e.depth+1 {
		vm.unwindHost(&e)
	}
	vm.hostCallDepth = e.depth
	if swapped {
		vm.restoreCallerRealm(savedRealm)
	}
	vm.leaveHostActivation(ha)
	if vm.mem.ReadUint64(mem.HdrStackSP) > sp {
		// A panic the builtin recovered left the activation a call under it charged.
		vm.mem.WriteUint64(mem.HdrStackSP, sp)
	}
	if err != nil {
		return err
	}
	vm.setReg(frame, dst, res)
	return nil
}

// regWindow is frame's registers r .. r+n-1 in place, nil for none.
func (vm *VM) regWindow(frame mem.Ref, r, n uint16) []value.Value {
	if n == 0 {
		return nil
	}
	return unsafe.Slice((*value.Value)(unsafe.Pointer(&vm.mem.Bytes()[frame+regBase+mem.Ref(r)*mem.SlotSize])), n)
}

// hostActivationSlots is the frame a HOST (Go builtin) activation charges to the shared mem call stack
// when it charges at all (enterHostActivation decides): 2 slots, 40 bytes with the header. The window
// itself is never addressed — a Go builtin keeps its locals and its `this` on the GO stack and reads
// its args in the caller's frame — so this is a COUNTER, sized to match the smallest JS frame (NumRegs 0 + the call
// record and `this` slots every frame carries; see frameSlots) so that a lap of a host recursion costs
// the budget what a lap of a JS recursion costs it.
//
// It has to pay SOMETHING, because a host activation can recurse with no JS frame anywhere in the
// cycle, so the budget would never be charged. Stringifying a deeply nested acyclic array walks
//
//	hostArrayJoin → toStringErr → ordinaryToPrimitive → Call → hostArrayToString → Call → hostArrayJoin
//
// one lap per nesting level, all in Go (`var a=[]; for (var i=0;i<200000;i++) a=[a]; String(a)`).
// joinStack bounds a CYCLE, not this acyclic shape, and an uncharged run overflows the Go
// goroutine stack and kills the PROCESS. node and bun answer with a catchable RangeError.
//
// The charge is made at BOTH host-invocation seams, here and in Call, because they are split by
// TIER: the bytecode dispatch reaches a builtin through callHost, while native and the emulator
// reach it through PerformCall → Call. Charging one seam would give the same program a different
// recursion ceiling on different tiers.
//
// Why not `len(args)` slots: `Math.max.apply(null, arrayOf100000)` is ordinary code, and charging it
// 100000 slots (1.6MB) would overflow a V8-sized budget on an activation that is one call deep.
const hostActivationSlots = 2

// hostActivation is one host activation's charge record: the frame it pushed (if any), and the
// hostFrameMark to put back on the way out. Returned by value — it lives on the caller's Go frame,
// which is the only place a per-activation record can live at this seam.
type hostActivation struct {
	frame   mem.Ref
	mark    uintptr
	charged bool
}

// enterHostActivation charges this host activation to the mem call stack IF it is a pure-GO hop —
// i.e. if no JS activation has been pushed since the enclosing host activation. leaveHostActivation
// undoes it, and must run on the abrupt path too.
//
// Conditional on purpose. `f.call(null, n-1)`, `[1].map(cb)`, a `String.prototype.replace`
// callback and a generator's `.next()` all recurse THROUGH a builtin, and every lap pushes a JS
// frame that is already charged; charging the host hop too taxes a recursion the budget already
// bounds and lowers the recursion ceiling below node's (TestHostChargeKeepsTheRecursionCeiling
// has the rows). The bound is unaffected for `String(a)` on a nested array, where every hop is
// pure-Go and every hop pays.
//
// The test is `mem.StackUsed() > vm.hostFrameMark`: hostFrameMark is where the stack pointer stood at
// the enclosing host activation, so a strictly higher one means a JS callee's frame (bytecode's
// bindArgsAndDispatch, native's driver push, the emulator's tryEmulatorCallee — every tier pushes) went
// on in between. Equal means the two host activations are adjacent Go frames with nothing between them.
// LOWER is possible too (a suspendable callee parked its frame to the heap under us) and takes the
// charging arm, which is the conservative direction. A lap that pushes and POPS a JS frame before
// recursing is also charged, correctly: its Go stack grew and the JS frame is gone.
//
// hostCallDepth == 0 is checked FIRST and is not an optimisation. With no host builtin on the Go
// stack there is no enclosing activation for the mark to be relative to, so the comparison is against a
// stale value and reads EQUAL whenever the caller's own frame is the bottom of the stack: `vm.Run`
// driving <main> on the EMULATOR pushes no frame for it. Its host calls would then look like pure-Go
// hops (charging <main>'s ordinary builtin calls, see TestLoweredEntryChargeMatchesBytecode), and
// its first host call would set the mark to 0, so a join cycle underneath it would compare EQUAL to
// 0 and be charged nothing at all.
func (vm *VM) enterHostActivation() (hostActivation, error) {
	vm.activateHost()
	mark := vm.hostFrameMark
	if used := vm.mem.StackUsed(); vm.hostCallDepth == 0 || used > mark {
		vm.hostFrameMark = used // reached from JS, or a JS frame is paying for this lap
		return hostActivation{mark: mark}, nil
	}
	return vm.chargeHostActivation(hostActivation{mark: mark})
}

// chargeHostActivation is enterHostActivation's pure-Go hop, which pushes a frame.
func (vm *VM) chargeHostActivation(ha hostActivation) (hostActivation, error) {
	f, err := vm.pushFrame(hostActivationSlots)
	if err != nil {
		return ha, err // mark untouched; the caller propagates without a leave
	}
	ha.frame, ha.charged = f, true
	vm.hostFrameMark = vm.mem.StackUsed()
	return ha, nil
}

// leaveHostActivation releases what enterHostActivation took. Called unconditionally — before the
// error check, like the arg-window truncation next to it — because a builtin that threw has left the
// engine exactly as much stack to reclaim as one that returned.
func (vm *VM) leaveHostActivation(ha hostActivation) {
	vm.hostFrameMark = ha.mark
	if ha.charged {
		vm.mem.PopFrame(ha.frame)
	}
}

// A HostCall is a host function's activation while its body runs (enterHost): what a call of the
// function does around the body, for leaveHost to undo.
type HostCall struct {
	nt      value.Value
	realm   *realmFields
	ha      hostActivation
	e       hostEntry
	acts    int
	cell    uint32
	swapped bool
}

// enterHost begins, in hc, the activation of the host function fn, function cell cell, called with
// this. It is the other half of the host-activation charge (see enterHostActivation): the seam a
// builtin's own re-entry into JS uses, and the one the native/emulator tiers reach a builtin
// through, so a host→host recursion that never touches a JS frame is bounded here.
func (vm *VM) enterHost(hc *HostCall, fn value.Value, cell uint32, this value.Value) error {
	ha, err := vm.enterHostActivation()
	if err != nil {
		return err
	}
	hc.ha, hc.e, hc.cell = ha, vm.hostEntry(), vm.hostCell
	vm.hostCallDepth++ // suppress GC while this host builtin runs (its Go locals aren't roots)
	hc.realm, hc.swapped = vm.calleeRealmSwitch(fn)
	if hc.swapped {
		hc.e.global, hc.e.held = vm.globalObj, int32(len(vm.heldRealms))
	}
	hc.nt = vm.takeNewTarget()
	hc.acts = vm.pushHostAct(cell, this, vm.hostNewTarget.IsObjectLike())
	vm.hostCell = cell
	return nil
}

// leaveHost ends the activation enterHost began.
func (vm *VM) leaveHost(hc *HostCall) {
	vm.hostCell, vm.hostActs = hc.cell, vm.hostActs[:hc.acts]
	vm.hostNewTarget = hc.nt
	if vm.hostCallDepth != hc.e.depth+1 {
		vm.unwindHost(&hc.e)
	}
	vm.hostCallDepth = hc.e.depth
	if hc.swapped {
		vm.restoreCallerRealm(hc.realm)
	}
	vm.leaveHostActivation(hc.ha)
}

// A hostEntry is what a host call finds that a panic its function recovers may leave changed: the
// panic skipped the ends of the calls, steps and JS entries it unwound. The call's end compares only
// the depth (hostCallDepth unlike depth+1 is such a panic: every panic comes out of a deeper host
// call) and puts the rest back then (unwindHost).
type hostEntry struct {
	depth, lifted int
	hostFound
}

// A hostFound is a hostEntry past the hold: what only JS changes, so a call that runs no JS before it
// takes it (makeHost) finds it as it began.
type hostFound struct {
	jsEntry     uint64
	hsp, hstack uint32  // the handler stack's depth and cell
	grows       uint32  // handlerGrows
	global      uint32  // the running realm's
	term        mem.Ref // run.term
	realmSaves  int32   // realms the calls made in the loop saved
	held        int32   // realms set aside (heldRealms)
	lowered     int32   // loweredDepth
	entryArgs   int32
	sp          uint64 // the call stack's top
}

func (vm *VM) hostEntry() hostEntry {
	return hostEntry{vm.hostCallDepth, vm.hostLifted, vm.hostFound()}
}

func (vm *VM) hostFound() hostFound {
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	return hostFound{vm.jsEntry, *(*uint32)(unsafe.Add(base, mem.HdrHandlerSP)), *(*uint32)(unsafe.Add(base, mem.HdrHandlerStack)),
		vm.handlerGrows, vm.globalObj, vm.run.term, int32(len(vm.realmSaves)), int32(len(vm.heldRealms)),
		int32(vm.loweredDepth), int32(len(vm.entryArgs)), *(*uint64)(unsafe.Add(base, mem.HdrStackSP))}
}

// unwindHost ends what a panic the host call that found e recovered left begun above it: the hold on
// collection the calls it unwound raised and lifted (a forwarding builtin's lift left raised lets
// collections run under a builtin further up whose Go locals hold values nothing else does), the
// generator steps, roots, stringifiers and builtin activations they pushed, each tagged with the depth
// it was pushed at, the realms they switched to, and the try handlers of the frames it unwound, which a
// throw would otherwise resume in a frame that is gone.
func (vm *VM) unwindHost(e *hostEntry) {
	d := e.depth
	vm.hostLifted, vm.jsEntry = e.lifted, e.jsEntry
	// Entries into machine code and calls from Go end these without a defer.
	vm.loweredDepth, vm.run.term = int(e.lowered), e.term
	vm.entryArgs = vm.entryArgs[:min(int(e.entryArgs), len(vm.entryArgs))]
	vm.builtinEntries = vm.builtinEntries[:above(vm.builtinEntries, d, func(b *builtinEntry) int { return b.depth })]
	vm.hostActs = vm.hostActs[:above(vm.hostActs, d, func(a *hostAct) int { return a.depth })]
	vm.closeRoots = vm.closeRoots[:above(vm.closeRoots, d, func(r *heldRoot) int { return r.depth })]
	vm.genSteps = vm.genSteps[:above(vm.genSteps, d, func(s *genStep) int { return s.depth })]
	vm.jsonActive = vm.jsonActive[:above(vm.jsonActive, d, func(s **jsonStringifier) int { return (*s).at })]
	vm.unwindDrives(d)
	vm.endGenCalls(e.sp)
	vm.unwindRealm(e)
	// Another stack where one was and none grew since is a body's that machine code swapped in
	// (handAsyncCall, handGenResume), and the one found is live.
	if vm.handlerStack() != e.hstack && e.hstack != 0 && vm.handlerGrows == e.grows {
		vm.setHandlerStack(e.hstack)
		vm.setHandlerCap(vm.handlerCapOf(e.hstack))
		vm.setHandlerSP(e.hsp)
	} else if vm.handlerSP() > e.hsp {
		vm.setHandlerSP(e.hsp)
	}
}

// unwindRealm makes the realm the call that found e began in the running one again: the saves of the
// calls a panic unwound are released, and a switch Go made (a host callee's, holdRealm's), whose
// snapshot went with its Go frame, is made again from the realm's record.
func (vm *VM) unwindRealm(e *hostEntry) {
	vm.realmSaveRelease(int(e.realmSaves))
	if vm.globalObj != e.global {
		if r := vm.realmsByGlobal[e.global]; r != nil {
			vm.loadRealm(r)
		}
	}
	vm.heldRealms = vm.heldRealms[:min(int(e.held), len(vm.heldRealms))]
}

// above is the length of s past its records pushed deeper than depth d.
func above[T any](s []T, d int, depth func(*T) int) int {
	n := len(s)
	for n > 0 && depth(&s[n-1]) > d {
		n--
	}
	return n
}

// hostID is the host-table entry of the host function fn, ok false for any other value. A
// JavaScript function's own flags name its code (value.ObjFuncIDShift), which answers for it at once.
func (vm *VM) hostID(fn value.Value) (uint32, bool) {
	if !fn.IsFunction() || vm.readU32(uint32(fn.Payload), value.ObjFlagsOff)>>value.ObjFuncIDShift != 0 {
		return 0, false
	}
	cell := vm.objInternal(uint32(fn.Payload))
	if vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return 0, false
	}
	id := vm.readU32(cell, value.FuncTargetOff)
	return id, id < uint32(len(vm.hostFuncs))
}

// SetHostBody keeps body with the host function fn, the embedder's own form of what a call of it
// runs, as V8 keeps an API function's callback in its template: HostBody gives it back while the
// function lives.
func (vm *VM) SetHostBody(fn value.Value, body any) {
	if id, ok := vm.hostID(fn); ok {
		vm.hostBody[id] = body
	}
}

// MaybeHostFunction is false for a value that is no host function, a JavaScript function answered
// by its own flags (value.ObjFuncIDShift): the test a caller makes before HostBody.
func (vm *VM) MaybeHostFunction(fn value.Value) bool {
	return fn.IsFunction() && vm.readU32(uint32(fn.Payload), value.ObjFlagsOff)>>value.ObjFuncIDShift == 0
}

// HostBody is what SetHostBody kept with fn when a call of fn runs its host function (it has no
// trait) and no CPU profile is taken, which records host calls, nil otherwise: a Go caller holding it
// may run it itself, between EnterHostCall and EndHostCall, in place of Call.
func (vm *VM) HostBody(fn value.Value) any {
	if id, ok := vm.hostID(fn); ok && vm.hostTraits[id] == hostTraitNone && !vm.profiling {
		return vm.hostBody[id]
	}
	return nil
}

// EnterHostCall begins, in hc, a call of the host function fn (HostBody) with this whose body the Go
// caller runs itself, as Call does around the body; EndHostCall ends it.
func (vm *VM) EnterHostCall(hc *HostCall, fn, this value.Value) error {
	vm.dropIdxMemo()
	vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	return vm.enterHost(hc, fn, vm.objInternal(uint32(fn.Payload)), this)
}

// EndHostCall ends the call EnterHostCall began.
func (vm *VM) EndHostCall(hc *HostCall) { vm.leaveHost(hc) }

// Call invokes a function value from Go — the host→JS re-entrancy seam Function.prototype.call/
// apply/bind, the Array iteration methods, and assert.throws build on. It binds `this` and args,
// runs fn to completion on a nested dispatch, and returns its result; a throw fn does not catch
// comes back as a *ThrownError so the caller can observe it (the dispatch's handler floor keeps it
// from unwinding across this Go boundary). A host-function fn runs directly on the Go stack, but still
// charges a frame for its activation — see hostActivationSlots.
// classCtorCallMsg is the TypeError message for invoking a class constructor without `new`.
func classCtorCallMsg(name string) string {
	if name == "" {
		return "Class constructor cannot be invoked without 'new'"
	}
	return "Class constructor " + name + " cannot be invoked without 'new'"
}

// classCtorCallError builds that TypeError. Spec 10.2.1 [[Call]] step 4 raises it AFTER
// PrepareForOrdinaryCall has already made calleeContext (whose Realm is F.[[Realm]]) the running
// context, and its NOTE says so explicitly: "the error is created in F's realm". So a class defined
// in another realm and called without `new` must report THAT realm's %TypeError% — the same rule
// 10.3.1 applies to built-ins (calleeRealmSwitch). Free when no second realm exists.
func (vm *VM) classCtorCallError(fn value.Value, name string) error {
	saved, swapped := vm.calleeRealmSwitch(fn)
	if vm.classCallHook != nil {
		e := vm.enterGoCallback()
		err := vm.classCallHook(fn)
		vm.leaveGoCallback(&e)
		if err != nil {
			if swapped {
				vm.restoreCallerRealm(saved)
			}
			return err
		}
	}
	thrown, err := vm.typeError(classCtorCallMsg(name))
	if swapped {
		vm.restoreCallerRealm(saved)
	}
	if err != nil {
		return err
	}
	return &ThrownError{Value: thrown}
}

func (vm *VM) Call(fn, this value.Value, args []value.Value) (value.Value, error) {
	vm.dropIdxMemo() // arbitrary JS runs here; any prototype-chain mutation invalidates the idxHas memo
	if target, nf := vm.callInFn(fn); nf != nil {
		if st := vm.CallStage(len(args)); st != nil {
			copy(st, args)
			return vm.callIn(fn, target, nf, this, len(args))
		}
	}
	if fn.IsFunction() && vm.useNative && FuncEntryHook == nil {
		cell := vm.objInternal(uint32(fn.Payload))
		if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell && vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
			target := vm.readU32(cell, value.FuncTargetOff)
			if nf := vm.nativeFn(int(target)); nf != nil && nf.Plain {
				if vm.realmsByGlobal != nil {
					return vm.callNativeRealm(fn, target, nf, this, args, 0, 0)
				}
				return vm.callNativePlain(fn, target, nf, this, args, 0, 0)
			}
		}
	}
	return vm.callSlow(fn, this, args)
}

// callSlow is Call for every callee callNativePlain does not take.
func (vm *VM) callSlow(fn, this value.Value, args []value.Value) (value.Value, error) {
	if !fn.IsFunction() {
		return value.Undefined, vm.typeErr(vm.defaultCallSite(fn) + " is not a function")
	}
	cell := vm.objInternal(uint32(fn.Payload)) // function value -> object -> [[Call]] FuncCell
	if tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag != value.TagFuncCell {
		// An exotic callable: the eventual target frame's record stays zeroed on the bytecode
		// tier too, so a pending deopt-caller linkage must not leak into it (or into anything
		// the exotic path invokes).
		vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	}
	if tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag == value.TagBound {
		return vm.callBound(fn, this, cell, args)
	} else if tag == value.TagProxy {
		return vm.proxyCall(vm.readU32(cell, value.ProxyTargetOff), vm.readU32(cell, value.ProxyHandlerOff), this, args)
	} else if tag == value.TagWrappedFunc {
		return vm.callWrapped(cell, args)
	}
	target := vm.readU32(cell, value.FuncTargetOff)
	if vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
		vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0 // a host builtin's nested calls must not inherit the linkage
		if target >= uint32(len(vm.hostFuncs)) || vm.hostFuncs[target] == nil {
			return value.Undefined, fmt.Errorf("%w: host function id %d out of range", ErrUnknownOpcode, target)
		}
		if vm.hostTraits[target] == hostTraitReturnThis {
			return this, nil
		}
		var hc HostCall
		if ferr := vm.enterHost(&hc, fn, cell, this); ferr != nil {
			return value.Undefined, ferr
		}
		var ph value.Value
		var pa int
		if vm.profiling {
			ph, pa = vm.profEnterHost(fn)
		}
		r, e := vm.hostFuncs[target](vm, this, args)
		if vm.profiling {
			vm.profLeaveHost(ph, pa)
		}
		vm.leaveHost(&hc)
		return r, e
	}

	// JS function: push its frame, bind this + the arguments (extras dropped, missing → undefined),
	// and run a nested dispatch until that frame returns. PopFrame(f) reclaims f and anything the
	// call left above it (e.g. frames an uncaught throw skipped past), so the stack is restored
	// whether the call returned or threw. target is a packed (module, index) ref; dispatch switches
	// to its module on entry, so a host builtin can drive a function from any loaded unit.
	callee := vm.protoRef(target)
	if callee.IsClassCtor { // a class constructor has no [[Call]] behavior — only `new`/super()/construct
		return value.Undefined, vm.classCtorCallError(fn, callee.Name)
	}
	if callee.IsAsync && callee.IsGenerator {
		return vm.makeAsyncGen(fn, args, this) // an async generator: returns an async-iterator object
	}
	if callee.IsGenerator {
		return vm.makeGenerator(fn, args, this) // a generator call builds a generator, never runs the body
	}
	if callee.IsAsync {
		return vm.makeAsync(fn, args, this) // an async call returns a result Promise and drives the frame
	}
	return vm.bindArgsAndDispatch(fn, target, callee, this, args, 0, 0)
}

// callWindow invokes fn with `this` and argc arguments read from the mem-stack arg frame at argFrame
// (its slots i in [0,argc), via getReg) — the no-Go-slice call form that native code and the array-
// method callbacks produce. It mirrors Call's callee-kind dispatch, but only a plain sync JS callee
// uses the window directly; any exotic callee (bound/proxy/wrapped/host/class-ctor/generator/async)
// materializes a Go slice and delegates to Call (rare on the callback path). The caller owns argFrame
// (PushFrame before, PopFrame after) — its slots are GC roots while live.
func (vm *VM) callWindow(fn, this value.Value, argFrame mem.Ref, argc int) (value.Value, error) {
	vm.dropIdxMemo()
	if !fn.IsFunction() {
		return value.Undefined, vm.typeErr(vm.defaultCallSite(fn) + " is not a function")
	}
	cell := vm.objInternal(uint32(fn.Payload))
	if vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell { // bound / proxy / wrapped
		return vm.Call(fn, this, vm.windowSlice(argFrame, argc))
	}
	target := vm.readU32(cell, value.FuncTargetOff)
	if vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
		return vm.Call(fn, this, vm.windowSlice(argFrame, argc)) // host ABI is still Go-slice based
	}
	if vm.useNative && FuncEntryHook == nil {
		if nf := vm.nativeFn(int(target)); nf != nil && nf.Plain {
			if vm.realmsByGlobal != nil {
				return vm.callNativeRealm(fn, target, nf, this, nil, argFrame, argc)
			}
			return vm.callNativePlain(fn, target, nf, this, nil, argFrame, argc)
		}
	}
	callee := vm.protoRef(target)
	if callee.IsClassCtor || callee.IsGenerator || callee.IsAsync {
		return vm.Call(fn, this, vm.windowSlice(argFrame, argc)) // exotic JS forms retain args
	}
	return vm.bindArgsAndDispatch(fn, target, callee, this, nil, argFrame, argc)
}

// windowSlice materializes the argc args of a stack arg frame into a fresh Go slice (the fallback when a
// window-form call reaches a callee that retains its args — bound/proxy/host/generator/async).
func (vm *VM) windowSlice(argFrame mem.Ref, argc int) []value.Value {
	return vm.windowSliceAt(argFrame, 0, argc)
}

// windowSliceAt is windowSlice from an arbitrary register base. A dedicated arg frame puts its
// arguments at slot 0 (base 0), but dispatch's inline OpCall arm never builds one — the outgoing
// arguments of `R[a] = R[b+1](this=R[b], args R[b+2..])` are already contiguous in the CALLER's
// window at base b+2, so the native entry reads them in place rather than copying twice.
func (vm *VM) windowSliceAt(argFrame mem.Ref, base uint16, argc int) []value.Value {
	s := make([]value.Value, argc)
	for i := range s {
		s[i] = vm.getReg(argFrame, base+uint16(i))
	}
	return s
}

// bindArgsAndDispatch pushes a plain (non-generator/async/ctor) JS callee's frame, binds `this` + args
// into it, and runs a nested dispatch to completion. The args come from a Go slice (argFrame == 0) or a
// mem-stack arg frame (argFrame != 0, argc slots read via getReg) — the shared frame setup for both the
// Go-slice Call and the window-form callWindow.
func (vm *VM) bindArgsAndDispatch(fn value.Value, target uint32, callee *bytecode.FuncProto, this value.Value, args []value.Value, argFrame mem.Ref, argc int) (value.Value, error) {
	// Consume the native driver's deopt-call linkage EXACTLY ONCE — before anything that can
	// nest another call — so this callee's record carries the caller (frame, funcIdx) the
	// dispatch OpCall arm would have written, and nested calls never inherit it. (A native
	// callee ignores it: its record is the load-bearing Go-entry sentinel.)
	dcFrame, dcFunc := vm.deoptCallerFrame, vm.deoptCallerFunc
	vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	// 10.2.1 PrepareForOrdinaryCall for the GO-ENTERED ordinary call (a builtin's callback, a proxy
	// trap, Function.prototype.call/apply, assert.throws): the callee's realm is the running one for
	// its body, restored when this dispatch returns OR throws past OpReturn. The whole block — and the
	// closure the defer would allocate — is behind the nil-map test, so a program that never created a
	// second realm pays one branch. realmSaveRelease drops entries an uncaught throw left behind: the
	// dispatch unwound past every OpReturn that would have popped them.
	if vm.realmsByGlobal != nil {
		mark := vm.realmSaveMark()
		savedRealm, swapped := vm.calleeRealmSwitch(fn)
		defer func() {
			vm.realmSaveRelease(mark)
			if swapped {
				vm.restoreCallerRealm(savedRealm)
			}
		}()
	}
	// A callee with baseline code runs it, so a callback a Go builtin invokes runs compiled.
	if vm.useNative {
		if cf, ok := vm.callCf(int(target)); ok {
			return vm.runNativeCallee(fn, target, callee, this, value.Undefined, args, argFrame, 0, argc, cf)
		}
	}
	f, err := vm.pushFrame(frameSlots(callee))
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(f)
	if hasLegacyAccessors(callee) {
		defer vm.dropEntryArgs(vm.noteEntryArgs(f, args, argFrame, 0, argc))
	}
	navail := uint16(argc)
	if argFrame == 0 {
		navail = uint16(len(args))
	}
	nargs := callee.NumParams
	if navail < nargs {
		nargs = navail
	}
	for i := range nargs {
		if argFrame != 0 {
			vm.setReg(f, i, vm.getReg(argFrame, i))
		} else {
			vm.setReg(f, i, args[i])
		}
	}
	if argFrame != 0 && (callee.UsesArguments || callee.HasRest) {
		args = vm.windowSlice(argFrame, argc) // arguments/rest need the whole vector as a slice
	}
	for i := nargs; i < callee.NumParams; i++ {
		vm.setReg(f, i, value.Undefined)
	}
	if callee.UsesArguments {
		// Mirror the dispatch OpCall arm's makeArguments: a MAPPED (sloppy, simple-param) callee's
		// parameter slots are boxed in f and shared with the matching indices, so arguments[i]
		// aliases the parameter binding. This host-re-entry path must not diverge from the
		// register-call path: a lowered entry routes every call through here (PerformCall), so an
		// unmapped copy would be a tier divergence (arguments[0]=x invisible to the param).
		argv, aerr := vm.argumentsValue(callee, args, fn, vm.mappedArgBoxes(f, callee, uint16(len(args))))
		if aerr != nil {
			return value.Undefined, aerr
		}
		vm.setReg(f, callee.ArgumentsReg, argv)
	}
	if callee.HasRest {
		rv, rerr := vm.restFromSlice(args, callee.NumParams)
		if rerr != nil {
			return value.Undefined, rerr
		}
		vm.setReg(f, callee.RestReg, rv)
	}
	boundThis, berr := vm.bindThisArg(callee.Strict, this, fn)
	if berr != nil {
		return value.Undefined, berr
	}
	vm.writeThis(f, callee.NumRegs, boundThis)
	vm.writeFuncObj(f, callee.NumRegs, fn)
	if callee.UsesSuper || callee.UsesNewTarget {
		vm.writeNewTarget(f, callee.NumRegs, value.Undefined) // a plain call has no new.target
	}
	if eerr := vm.installFrameEnv(f, callee, callee.NumRegs, fn); eerr != nil { // env-participating only (inert today)
		return value.Undefined, eerr
	}
	vm.writeCallRecord(f, callee.NumRegs, dcFrame, dcFunc, 0, 0) // retPC/dst never read (dispatch stops at f); the caller linkage feeds the legacy .caller walk

	handlerBase := vm.handlerSP()
	res, rerr := vm.dispatch(f, int(target), int(callee.Entry), handlerBase)
	vm.setHandlerSP(handlerBase) // drop any handler a non-local exit inside the call left installed
	return res, rerr
}

// runNativeCallee runs callee target on its baseline code from Go: it builds the frame, binds the
// parameters from a Go slice or a mem-stack arg frame (argBase is the first argument's register within
// argFrame), and drives it to its return. A plain [[Call]] passes an undefined newTarget.
func (vm *VM) runNativeCallee(fn value.Value, target uint32, callee *bytecode.FuncProto, this value.Value, newTarget value.Value, args []value.Value, argFrame mem.Ref, argBase uint16, argc int, cf *load.CompiledFn) (value.Value, error) {
	vm.flushHost()
	nf := vm.nativeFn(int(target))
	f, err := vm.pushFrame(cf.FrameSlots())
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(f)
	if hasLegacyAccessors(callee) {
		defer vm.dropEntryArgs(vm.noteEntryArgs(f, args, argFrame, argBase, argc))
	}
	if newTarget != value.Undefined {
		defer vm.dropCtorRoots(vm.pushCtorRoot(f))
	}
	if err := vm.bindNativeCalleeArgs(f, fn, callee, args, argFrame, argBase, argc); err != nil {
		return value.Undefined, err
	}
	boundThis, berr := vm.bindThisArg(callee.Strict, this, fn)
	if berr != nil {
		return value.Undefined, berr
	}
	vm.writeNativeThis(f, nf.NumRegs, boundThis.Payload, boundThis.Kind)
	vm.writeNativeFuncObj(f, nf.NumRegs, fn.Payload, fn.Kind)
	if nf.NeedsNewTarget {
		vm.writeNativeNewTarget(f, nf.NumRegs, newTarget)
	}
	vm.writeNativeSentinelRecord(f, nf.NumRegs)
	if FuncEntryHook != nil {
		FuncEntryHook(vm.fnRefMid(target), vm.fnRefIdx(target), true)
	}
	handlerBase := vm.handlerSP()
	res, rerr := vm.enterNative(f, target, cf, vm.mem.WindowSlots(f, int(cf.FrameSlots())), handlerBase)
	vm.setHandlerSP(handlerBase)
	return res, rerr
}

// callNativeRealm is callNativePlain while a second realm exists: the callee's realm is the running
// one for its body (10.2.1 PrepareForOrdinaryCall), and the realm saves a throw left are dropped, as
// bindArgsAndDispatch brackets a call.
func (vm *VM) callNativeRealm(fn value.Value, target uint32, nf *shared.Fn, this value.Value, args []value.Value, argFrame mem.Ref, argc int) (value.Value, error) {
	mark := vm.realmSaveMark()
	var savedRealm *realmFields
	swapped := false
	// A function whose code was loaded in the running realm's scope is of that realm
	// (functionRealmRef's step 1): no switch.
	if vm.modules[vm.fnRefMid(target)].scopeObj != vm.globalObj {
		savedRealm, swapped = vm.calleeRealmSwitch(fn)
	}
	res, err := vm.callNativePlain(fn, target, nf, this, args, argFrame, argc)
	vm.realmSaveRelease(mark)
	if swapped {
		vm.restoreCallerRealm(savedRealm)
	}
	return res, err
}

// callNativePlain is Call for a plain function with baseline code (no generator, async, class
// constructor, arguments object or rest parameter) in the running realm: runNativeCallee with the
// frame bound in place and the first run of the code entered here, so a call that returns without an
// exit pays no driver. Any exit continues in the driver (driveNativeResume). Only machine code runs
// between the entry and its return, so the bookkeeping needs no defer. The arguments are args, or argc
// registers of the mem-stack frame argFrame when it is not 0 (callWindow).
func (vm *VM) callNativePlain(fn value.Value, target uint32, nf *shared.Fn, this value.Value, args []value.Value, argFrame mem.Ref, argc int) (value.Value, error) {
	vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	boundThis := this
	if !nf.Strict && !this.IsObjectLike() {
		var err error
		if boundThis, err = vm.bindThisArg(false, this, fn); err != nil {
			return value.Undefined, err
		}
	}
	cf := nf.Code
	slots := cf.FrameSlots()
	f, err := vm.mem.PushFrameNoZero(slots)
	if err != nil {
		return value.Undefined, vm.throwStackOverflow(err)
	}
	// Nothing below allocates until the frame is popped, so the window stays where the arena is.
	w := vm.mem.WindowSlots(f, int(slots))
	clear(w)
	if argFrame == 0 {
		argc = len(args)
	}
	n := nf.Params
	if argc < int(n) {
		n = uint16(argc)
	}
	for i := range n {
		if argFrame != 0 {
			*windowSlot(w, i) = vm.mem.ReadSlot(argFrame + regBase + mem.Ref(i)*mem.SlotSize)
		} else {
			*windowSlot(w, i) = args[i].Pair()
		}
	}
	for i := n; i < nf.Params; i++ {
		*windowSlot(w, i) = value.Undefined.Pair()
	}
	r := nf.NumRegs
	*windowSlot(w, r) = [2]uint64{uint64(shared.SentinelFunc) << 32, 0} // writeNativeSentinelRecord
	*windowSlot(w, r+1) = boundThis.Pair()
	*windowSlot(w, r+2) = fn.Pair()
	if nf.NeedsNewTarget {
		*windowSlot(w, r+3) = value.Undefined.Pair()
	}
	mark := len(vm.entryArgs)
	if nf.Legacy {
		vm.noteEntryArgs(f, args, argFrame, 0, argc)
	}
	hbase := vm.handlerSP()
	res, err := vm.enterNative(f, target, cf, w, hbase)
	vm.dropEntryArgs(mark)
	vm.mem.PopFrame(f)
	vm.setHandlerSP(hbase)
	return res, err
}

// enterNative runs flat function target's code cf from its start in f, its bound frame whose window
// is w, to its return: one that takes no exit comes straight back to Go, and any exit continues in
// the driver (driveNativeSegment). A host call the code makes is stepped where it makes it
// (HostExit), with the driver's state, so a call that returns resumes the code without the driver.
// hbase is the handler stack's depth at the entry.
func (vm *VM) enterNative(f mem.Ref, target uint32, cf *load.CompiledFn, w []byte, hbase uint32) (value.Value, error) {
	vm.flushHost()
	if vm.profiling {
		vm.profEnter()
	}
	jsEntry, builtinEntries := vm.enterJS(f)
	entry := uint64(uint32(f)) | uint64(target)<<32
	vm.mem.WriteUint64(mem.HdrCurrent, entry)
	savedMid, rid := vm.curMid, vm.realmID
	vm.useFnModule(int(target))
	arena := vm.mem.Bytes()
	if vm.loweredDepth == 0 {
		// A driver further up this goroutine's stack recorded it already.
		load.NoteGoroutine(arena)
	}
	// No host call is out at an entry: HostExit leaves one only for the driver it returns to.
	vm.loweredDepth++
	savedTerm := vm.run.term
	vm.run.term = f
	entryFn := vm.fastEntryFn
	var code uint64
	if win, consts := (*uint64)(unsafe.Pointer(&w[0])), (*uint64)(unsafe.Pointer(&arena[vm.constBodyRef()])); vm.fastArmed(target) {
		code = vm.enterHookedCaught(cf, 0, win, &arena[0], consts)
	} else {
		nested := vm.fastNest()
		code = load.EnterHooked(cf, 0, win, &arena[0], consts, &vm.hook)
		if nested {
			vm.fastUnnest()
		}
	}
	vm.fastEntryFn = entryFn
	var out hostOut
	if vm.run.out.set {
		out, vm.run.out = vm.run.out, hostOut{}
	}
	vm.loweredDepth--
	vm.run.term = savedTerm
	if vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
		vm.adoptKernelRealm()
	}
	var res value.Value
	var err error
	if !out.set && code == 0 && vm.mem.ReadUint64(mem.HdrCurrent) == entry {
		// A host call may have moved the arena: the return slot is read from where it is now.
		res = value.FromPair(vm.mem.ReadSlot(f + regBase))
	} else {
		res, err = vm.driveNativeSegment(f, f, int(target), hbase, 0, true, code, out)
	}
	vm.leaveJS(jsEntry, builtinEntries)
	if vm.curMid != savedMid {
		vm.useModule(savedMid)
	}
	if vm.realmID != rid {
		vm.adoptRealmAt(rid) // a throw out of code the call kernel switched realms in
	}
	return res, err
}

// CallStage is where a call from Go stages its n arguments for CallStaged, at the stack top: the
// operand region of a call (the function in slot 1, the arguments from slot 2) as the window of a
// frame not yet pushed. Nil when n is more than the stack limit keeps room for (mem.OutReserve).
// Nothing may run on the VM between the two calls.
func (vm *VM) CallStage(n int) []value.Value {
	if n > maxCallInArgs {
		return nil
	}
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	ops := *(*uint64)(unsafe.Add(base, mem.HdrStackSP)) + mem.FrameHeaderSize
	return unsafe.Slice((*value.Value)(unsafe.Add(base, ops+2*mem.SlotSize)), n)
}

// maxCallInArgs is the most arguments CallStage holds: its frame header, the function and the
// arguments fit in the room the stack limit keeps past the top.
const maxCallInArgs = (mem.OutReserve - mem.FrameHeaderSize - 2*mem.SlotSize) / mem.SlotSize

// CallStaged is Call of fn with this and the n arguments CallStage(n) holds.
func (vm *VM) CallStaged(fn, this value.Value, n int) (value.Value, error) {
	vm.dropIdxMemo()
	if target, nf := vm.callInFn(fn); nf != nil {
		return vm.callIn(fn, target, nf, this, n)
	}
	args := append(vm.stagedArgs, vm.CallStage(n)...)
	vm.stagedArgs = args
	res, err := vm.Call(fn, this, args[len(args)-n:])
	vm.stagedArgs = vm.stagedArgs[:len(args)-n]
	return res, err
}

// callInFn is fn's flat id and code when a call from Go enters it at its call entry (callIn): a plain
// function with baseline code that has one, of the running realm, no entry hook.
func (vm *VM) callInFn(fn value.Value) (uint32, *shared.Fn) {
	if !fn.IsFunction() || !vm.useNative || FuncEntryHook != nil {
		return 0, nil
	}
	target := vm.readU32(uint32(fn.Payload), value.ObjFlagsOff) >> value.ObjFuncIDShift
	if target != 0 {
		target-- // a JavaScript function's own flags name it (value.ObjFuncIDShift)
	} else {
		cell := vm.objInternal(uint32(fn.Payload))
		if vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
			return 0, nil
		}
		target = vm.readU32(cell, value.FuncTargetOff)
	}
	if vm.realmsByGlobal != nil {
		// With other realms, only a callee of the running one: a call into another switches realms
		// in the driver.
		if rid, ok := vm.nat.TabRealm(int(target)); !ok || rid != vm.realmID || rid == realmNoDirect {
			return 0, nil
		}
	}
	if nf := vm.nativeFn(int(target)); nf != nil && nf.Plain && nf.Code.HasCallEntry() {
		return target, nf
	}
	return 0, nil
}

// callIn is Call for a callee callInFn takes, entered as the call kernel enters it from code, with the
// arguments staged (CallStage): the stage becomes a frame holding the function and the arguments, the
// callee's frame is pushed past it, and its call entry binds the parameters from it, a Go caller's
// record and this. A return without an exit comes straight back here; any exit continues in the
// driver (enterAtCallEntrySlow).
func (vm *VM) callIn(fn value.Value, target uint32, nf *shared.Fn, this value.Value, n int) (value.Value, error) {
	vm.deoptCallerFrame, vm.deoptCallerFunc = 0, 0
	if !nf.Strict && !this.IsObjectLike() {
		if (this == value.Undefined || this == value.Null) && vm.realmsByGlobal == nil {
			this = value.NewObject(vm.globalObj)
		} else {
			var err error
			if this, err = vm.bindThisArg(false, this, fn); err != nil {
				return value.Undefined, err
			}
		}
	}
	if vm.pendHost.set {
		vm.makeHost()
	}
	base := unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	sp := (*uint64)(unsafe.Add(base, mem.HdrStackSP))
	stage := *sp
	slots := uint64(2 + n)
	f := stage + mem.FrameHeaderSize + slots*mem.SlotSize
	top := f + mem.FrameHeaderSize + uint64(nf.Code.FrameSlots())*mem.SlotSize
	if top > *(*uint64)(unsafe.Add(base, mem.HdrStackLimit)) {
		return value.Undefined, vm.throwStackOverflow(mem.ErrStackOverflow)
	}
	*sp = top
	mark := len(vm.entryArgs)
	if nf.Legacy {
		vm.noteEntryArgs(mem.Ref(f), nil, mem.Ref(stage), 2, n)
	}
	jsEntry, builtinEntries := vm.enterJS(mem.Ref(f))
	*(*[2]uint32)(unsafe.Add(base, stage)) = [2]uint32{uint32(stage), uint32(slots)}
	ops := stage + mem.FrameHeaderSize
	*(*[2]value.Value)(unsafe.Add(base, ops)) = [2]value.Value{{}, fn}
	hbase := uint32(*(*uint64)(unsafe.Add(base, mem.HdrHandlerSP)))
	savedMid, rid := vm.curMid, vm.realmID
	if mid := int(vm.fnRefMid(target)); mid != savedMid {
		vm.useModule(mid)
	}
	vm.loweredDepth++
	savedTerm := vm.run.term
	vm.run.term = mem.Ref(f)
	h := &vm.hook
	h.InFrame, h.InOps, h.InArgc, h.InID, h.InThis = f, ops, uint64(n), uint64(target), [2]uint64{this.Kind, this.Payload}
	entryFn := vm.fastEntryFn
	var code uint64
	if vm.fastArmed(target) {
		code = vm.callInCaught(nf.Code, (*byte)(base))
	} else {
		nested := vm.fastNest()
		code = load.CallIn(nf.Code, (*byte)(base), h)
		if nested {
			vm.fastUnnest()
		}
	}
	vm.fastEntryFn = entryFn
	vm.loweredDepth--
	vm.run.term = savedTerm
	base = unsafe.Pointer(unsafe.SliceData(vm.mem.Bytes()))
	if vm.run.out.set || code != 0 || *(*uint64)(unsafe.Add(base, mem.HdrCurrent)) != f|uint64(target)<<32 ||
		*(*uint8)(unsafe.Add(base, mem.HdrRealmID)) != vm.realmID {
		res, err := vm.enterAtCallEntrySlow(mem.Ref(f), target, hbase, code, savedMid, rid)
		vm.dropEntryArgs(mark)
		vm.leaveJS(jsEntry, builtinEntries)
		vm.mem.WriteUint64(mem.HdrStackSP, stage)
		vm.setHandlerSP(hbase)
		return res, err
	}
	vm.dropEntryArgs(mark)
	vm.leaveJS(jsEntry, builtinEntries)
	res := *(*value.Value)(unsafe.Add(base, f+regBase))
	if vm.curMid != savedMid {
		vm.useModule(savedMid)
	}
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = stage
	return res, nil
}

// enterAtCallEntrySlow is enterAtCallEntry's continuation past an exit: enterNative's after its entry.
func (vm *VM) enterAtCallEntrySlow(f mem.Ref, target, hbase uint32, code uint64, savedMid int, rid uint8) (value.Value, error) {
	var out hostOut
	if vm.run.out.set {
		out, vm.run.out = vm.run.out, hostOut{}
	}
	if vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
		vm.adoptKernelRealm()
	}
	var res value.Value
	var err error
	if !out.set && code == 0 && vm.mem.ReadUint64(mem.HdrCurrent) == uint64(uint32(f))|uint64(target)<<32 {
		res = value.FromPair(vm.mem.ReadSlot(f + regBase))
	} else {
		res, err = vm.driveNativeSegment(f, f, int(target), hbase, 0, true, code, out)
	}
	if vm.curMid != savedMid {
		vm.useModule(savedMid)
	}
	if vm.realmID != rid {
		vm.adoptRealmAt(rid)
	}
	return res, err
}

// windowSlot is register i of a frame's window w (Memory.WindowSlots).
func windowSlot(w []byte, i uint16) *[2]uint64 {
	return (*[2]uint64)(unsafe.Pointer(&w[uintptr(i)*mem.SlotSize]))
}

// bindNativeCalleeArgs fills callee's parameters in its native frame f from args, or from argc
// registers of argFrame at argBase, and its rest array and arguments object: what a native callee's
// prologue reads and only the caller can fill.
func (vm *VM) bindNativeCalleeArgs(f mem.Ref, fn value.Value, callee *bytecode.FuncProto, args []value.Value, argFrame mem.Ref, argBase uint16, argc int) error {
	navail := uint16(argc)
	if argFrame == 0 {
		navail = uint16(len(args))
	}
	nargs := callee.NumParams
	if navail < nargs {
		nargs = navail
	}
	for i := range nargs {
		if argFrame != 0 {
			vm.setReg(f, i, vm.getReg(argFrame, argBase+i))
		} else {
			vm.setReg(f, i, args[i])
		}
	}
	for i := nargs; i < callee.NumParams; i++ {
		vm.setReg(f, i, value.Undefined)
	}
	if callee.HasRest || callee.UsesArguments {
		// Same obligation as bindNativeArgs on the driver's call exit: the lowered prologue reads
		// RestReg / ArgumentsReg's slot, and only the caller can fill it. The window form needs the
		// whole vector.
		if argFrame != 0 {
			args = vm.windowSliceAt(argFrame, argBase, argc)
		}
		if callee.HasRest {
			rv, rerr := vm.restFromSlice(args, callee.NumParams)
			if rerr != nil {
				return rerr
			}
			vm.setReg(f, callee.RestReg, rv)
		}
		if callee.UsesArguments {
			// Mapped or unmapped -- see the matching arm in vm.bindNativeArgs.
			boxes := vm.mappedArgBoxes(f, callee, uint16(len(args)))
			av, aerr := vm.argumentsValue(callee, args, fn, boxes)
			if aerr != nil {
				return aerr
			}
			vm.setReg(f, callee.ArgumentsReg, av)
		}
	}
	return nil
}

// runBaselineDerived runs derived constructor target on its baseline code for construct. Its frame
// is the bytecode tier's form, which baseline code shares, with `this` unbound: super(), a step on the
// bytecode tier, binds it there, as it does in an interpreted constructor. It returns the
// constructor's completion and the `this` super() bound (Missing if it never ran).
func (vm *VM) runBaselineDerived(ctor value.Value, target uint32, callee *bytecode.FuncProto, newTarget value.Value, args []value.Value, cf *load.CompiledFn) (res, this value.Value, err error) {
	f, err := vm.pushFrame(cf.FrameSlots())
	if err != nil {
		return value.Undefined, value.Missing(0), err
	}
	defer vm.mem.PopFrame(f)
	defer vm.dropCtorRoots(vm.pushCtorRoot(f))
	if err := vm.bindNativeCalleeArgs(f, ctor, callee, args, 0, 0, len(args)); err != nil {
		return value.Undefined, value.Missing(0), err
	}
	vm.writeThis(f, callee.NumRegs, value.Missing(0))
	vm.writeFuncObj(f, callee.NumRegs, ctor)
	vm.writeNewTarget(f, callee.NumRegs, newTarget)
	vm.writeNativeSentinelRecord(f, callee.NumRegs)
	vm.derivedBaselineRuns++
	handlerBase := vm.handlerSP()
	res, err = vm.driveNative(f, f, int(target), handlerBase)
	vm.setHandlerSP(handlerBase)
	this = vm.readThis(f, callee.NumRegs)
	if callee.DerivedThisBoxReg != 0 {
		if box := vm.getReg(f, callee.DerivedThisBoxReg-1); box.IsBox() {
			this = vm.readBox(box.Ref())
		}
	}
	return res, this, err
}

// callNativeInLoop is the NATIVE-tier entry for dispatch's inline OpCall arm: it runs a lowered +
// emittable JS callee as machine code and hands the result back as a value, so the arm writes R[a]
// and keeps interpreting — exactly like the host / bound / proxy arms beside it, and unlike the
// bytecode arm, which instead pushes a frame and transfers control in-loop.
//
// Why it exists. The native-entry test lived in bindArgsAndDispatch (the Go re-entry path: a
// builtin's callback, call/apply, a proxy trap), in super.go's construct path, and in the native
// driver's own call exit — but NOT here. So a BYTECODE activation calling a fully lowerable,
// emittable, exit-mapped callee ran it interpreted, and one unlowerable function (a `with`, an eval,
// a class body — anything that keeps <main> off the native tier) pinned its whole call subtree to
// the interpreter with it. That is the mechanism behind "one unlowerable <main> costs its program".
//
// The realm swap is PrepareForOrdinaryCall (10.2.1 step 5) and must precede the callee's frame
// being furnished, because runNativeCallee builds the `arguments` object — step 6's
// FunctionDeclarationInstantiation — whose `callee` poison must be the CALLEE realm's
// %ThrowTypeError%, not the caller's. This mirrors bindArgsAndDispatch's Go-boundary block rather
// than the arm's own pushCalleeRealm: that one is keyed by the frame ref and popped by OpReturn /
// catchThrow's unwind, and this callee's frame is popped inside runNativeCallee, never by either.
// The watermark form also unwinds a throw that escapes the native drive, which a keyed pop cannot.
func (vm *VM) callNativeInLoop(fn value.Value, target uint32, callee *bytecode.FuncProto, cf *load.CompiledFn, frame mem.Ref, base, argc uint16) (value.Value, error) {
	if vm.realmsByGlobal != nil {
		mark := vm.realmSaveMark()
		savedRealm, swapped := vm.calleeRealmSwitch(fn)
		defer func() {
			vm.realmSaveRelease(mark)
			if swapped {
				vm.restoreCallerRealm(savedRealm)
			}
		}()
	}
	// `this` is R[base] and the arguments are R[base+2..base+2+argc) — read in place out of the
	// caller's window, so an ordinary call allocates no Go slice (only a `arguments`/rest callee does).
	return vm.runNativeCallee(fn, target, callee, vm.getReg(frame, base), value.Undefined, nil, frame, base+2, int(argc), cf)
}

// A JS call record occupies the one extra window slot just past a callee's registers (register
// index NumRegs). It records where OpReturn resumes the caller — packed into the slot's two
// words: word0 = callerFrame | returnFunc<<32, word1 = returnPC | dstReg<<32. It lives in the
// callee frame (popped with it) rather than a separate stack, keeping register windows — and
// thus regBase, which the native/emulator tiers share — unchanged.
func (vm *VM) writeCallRecord(frame mem.Ref, numRegs uint16, caller mem.Ref, retFunc, retPC uint32, dst uint16) {
	addr := frame + regBase + mem.Ref(numRegs)*mem.SlotSize
	vm.mem.WriteSlot(addr, [2]uint64{
		uint64(caller) | uint64(retFunc)<<32,
		uint64(retPC) | uint64(dst)<<32,
	})
}

func (vm *VM) readCallRecord(frame mem.Ref, numRegs uint16) (caller mem.Ref, retFunc, retPC uint32, dst uint16) {
	w := vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs)*mem.SlotSize)
	return mem.Ref(uint32(w[0])), uint32(w[0] >> 32), uint32(w[1]), uint16(w[1] >> 32)
}

// The bound `this` receiver occupies the second metadata slot (register index NumRegs+1), the
// caller writes it at OpCall, and OpLoadThis reads it. It is a full tagged Value, so it gets a
// whole slot of its own rather than sharing the packed return record.
func (vm *VM) writeThis(frame mem.Ref, numRegs uint16, this value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+1)*mem.SlotSize, this.Pair())
}

func (vm *VM) readThis(frame mem.Ref, numRegs uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs+1)*mem.SlotSize))
}

// pushFrame is mem.PushFrame with the stack limit reported the way JS has to see it: as a thrown
// RangeError, not as an engine sentinel.
//
// mem.ErrStackOverflow is a plain Go error, and every call path propagated it verbatim out of Run.
// Nothing wrapped it into a *ThrownError, so the VM's exception machinery never saw it and neither
// did any JS `catch` or `finally`:
//
//	function f(){ return f(); }
//	try { f(); } catch (e) { /* never ran */ }
//
// aborted the whole program where node 23.11 and bun 1.3.13 both report a catchable RangeError.
// A `finally` did not run either, so a program could not even release resources on the way out.
// Routing every activation's frame push through here is what makes the limit a JS-level condition;
// the CALLERS still have to hand the result to their handler walk (dispatch's catch, the native
// driver's recoverThrow) for an in-program try to see it.
//
// The ThrownError carries mem.ErrStackOverflow as its Cause, so a Go caller that wants the CONDITION
// (the tier gates, mem's own budget tests) still matches it with errors.Is.
func (vm *VM) pushFrame(numSlots uint32) (mem.Ref, error) {
	f, err := vm.mem.PushFrame(numSlots)
	if err != nil {
		return 0, vm.throwStackOverflow(err)
	}
	return f, nil
}

// throwStackOverflow turns mem.ErrStackOverflow into the JS-observable RangeError; any other error
// passes through untouched (a caller can wrap unconditionally).
//
// Re-entrancy guard. Building the error runs newError → newObject → SetProperty, and [[Set]] walks
// the prototype chain: a program that installs a setter for "message" on Error.prototype gets its own
// JS called HERE, at the exact moment the stack is full, whose first act is to push a frame and land
// back in this function. The flag breaks that loop by handing back the bare sentinel — an engine error
// is a bad outcome, but an unrecoverable Go-stack death is a worse one.
func (vm *VM) throwStackOverflow(err error) error {
	if !errors.Is(err, mem.ErrStackOverflow) {
		return err
	}
	if vm.buildingOverflowErr {
		return err
	}
	vm.buildingOverflowErr = true
	ev, eerr := vm.newError("RangeError", "Maximum call stack size exceeded")
	vm.buildingOverflowErr = false
	if eerr != nil {
		return err // out of memory building the error object; the sentinel is all there is
	}
	return &ThrownError{Value: ev, Cause: mem.ErrStackOverflow}
}

// frameSlots is the number of slots a callee frame needs: its register window plus the metadata
// slots. Every frame has the call record (NumRegs), `this` (NumRegs+1) and the running function
// (NumRegs+2), which super() / super.x / upvalues / a named self-reference resolve through, a legacy
// Function.prototype.caller walks back by, and a stack trace names its frame by; hasNewTargetSlot adds
// new.target (NumRegs+3), and hasEnvSlots adds lexEnv (NumRegs+4) and varEnv (NumRegs+5). The
// metadata-slot OFFSETS are fixed; only how many of them are allocated varies — and only ops in such
// functions read them. Both predicates are named functions because the GC's by-hand walk of a
// suspended heap frame has to ask the same questions (see hasNewTargetSlot).
func frameSlots(callee *bytecode.FuncProto) uint32 {
	return uint32(callee.NumRegs) + uint32(callee.JSMetaSlots())
}

// hasNewTargetSlot reports whether a callee's frame has the new.target (NumRegs+3) metadata slot
// ALLOCATED.
//
// This is the ALLOCATION predicate, and it is deliberately WIDER than the WRITE predicate
// (UsesSuper||UsesNewTarget). It is a named function rather than an expression because it has two
// consumers that must never disagree: this sizing, and markGeneratorFrame's by-hand walk of a
// suspended heap frame (object.go). Marking a slot that was allocated but never written is free and
// safe: mem.Alloc zeroes the body and Kind 0 is KindNumber, which markOne treats as a non-ref no-op.
// Marking one that was NEVER ALLOCATED is not — it decodes the next cell's header as a tagged Value
// and can forge a ref out of it — so the marker must use exactly THIS predicate, never a wider one.
func hasNewTargetSlot(callee *bytecode.FuncProto) bool { return callee.HasNewTargetSlot() }

// hasEnvSlots reports whether a callee's frame has the lexEnv (NumRegs+4) / varEnv (NumRegs+5)
// metadata slots allocated — the direct-eval environment-record subsystem.
func hasEnvSlots(callee *bytecode.FuncProto) bool { return callee.HasEnvSlots() }

// The running function value occupies metadata slot NumRegs+2 of every frame: super() reads its
// [[Prototype]] as the super-constructor and its FuncCell [[HomeObject]] for super.x.
func (vm *VM) writeFuncObj(frame mem.Ref, numRegs uint16, fn value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+2)*mem.SlotSize, fn.Pair())
}

func (vm *VM) readFuncObj(frame mem.Ref, numRegs uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs+2)*mem.SlotSize))
}

// new.target occupies metadata slot NumRegs+3 (UsesSuper functions only): a derived constructor's
// super() passes it down so the eventual base constructor creates the instance with the
// most-derived prototype (newTarget.prototype).
func (vm *VM) writeNewTarget(frame mem.Ref, numRegs uint16, nt value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+3)*mem.SlotSize, nt.Pair())
}

func (vm *VM) readNewTarget(frame mem.Ref, numRegs uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs+3)*mem.SlotSize))
}

// lexEnv / varEnv occupy metadata slots NumRegs+4 / NumRegs+5 (env-participating functions only —
// direct-eval subsystem). Stored as KindEnv tagged Values so the stack-slot GC walker traces them
// like any other live slot (no separate root protocol needed). The frame's varEnv is the target for
// the eval's sloppy var hoist; the lexEnv is the innermost lexical record.
func (vm *VM) writeLexEnv(frame mem.Ref, numRegs uint16, env value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+4)*mem.SlotSize, env.Pair())
}

func (vm *VM) readLexEnv(frame mem.Ref, numRegs uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs+4)*mem.SlotSize))
}

func (vm *VM) writeVarEnv(frame mem.Ref, numRegs uint16, env value.Value) {
	vm.mem.WriteSlot(frame+regBase+mem.Ref(numRegs+5)*mem.SlotSize, env.Pair())
}

func (vm *VM) readVarEnv(frame mem.Ref, numRegs uint16) value.Value {
	return value.FromPair(vm.mem.ReadSlot(frame + regBase + mem.Ref(numRegs+5)*mem.SlotSize))
}

// LeaveHostCall lifts the running host function's hold on collection for a call into JS it makes
// holding no raw values; ReenterHostCall restores it when the call returns.
func (vm *VM) LeaveHostCall() { vm.hostLifted++ }

// ReenterHostCall ends LeaveHostCall.
func (vm *VM) ReenterHostCall() { vm.hostLifted-- }

// StringUnits appends the UTF-16 code units of the string v to dst, decoded where the string lies;
// nothing for a value that is no string.
func (vm *VM) StringUnits(dst []uint16, v value.Value) ([]uint16, error) {
	if !v.IsString() {
		return dst, nil
	}
	s, err := arenastr.View(vm.mem, v.Ref())
	if err != nil {
		return dst, err
	}
	return wtf8.AppendDecode(slices.Grow(dst, len(s)), s), nil
}

// StringFromUTF8 is a new string holding the UTF-8 bytes b, copied straight into an arena cell (b
// may view the arena), an ill-formed sequence decoded as U+FFFD (wtf8.AppendValidUTF8).
func (vm *VM) StringFromUTF8(b []byte) (value.Value, error) {
	s := unsafe.String(unsafe.SliceData(b), len(b)) // copied, not kept
	ascii := wtf8.IsASCII(s)
	if !ascii && !utf8.Valid(b) {
		b = wtf8.AppendValidUTF8(make([]byte, 0, len(b)+8), b)
		s = unsafe.String(unsafe.SliceData(b), len(b))
	}
	ref, err := vm.mem.AllocString(tagString, s, uint32(len(s)))
	if err != nil {
		return value.Undefined, err
	}
	vm.heap.SetStrASCII(uint32(ref), ascii)
	return value.NewString(ref), nil
}

// UTF8Length is the length of string v's UTF-8, a lone surrogate as U+FFFD; 0 for a value that is no
// string. It is the length of its WTF-8, which spells a lone surrogate in three bytes too.
func (vm *VM) UTF8Length(v value.Value) (int, error) {
	if !v.IsString() {
		return 0, nil
	}
	s, err := arenastr.View(vm.mem, v.Ref())
	return len(s), err
}

// WriteUTF8 writes as much of string v's UTF-8 as fits whole in dst, a lone surrogate as U+FFFD, and
// returns the bytes written; nothing for a value that is no string. dst may view the arena.
func (vm *VM) WriteUTF8(dst []byte, v value.Value) (int, error) {
	if !v.IsString() {
		return 0, nil
	}
	s, err := arenastr.View(vm.mem, v.Ref())
	if err != nil {
		return 0, err
	}
	n := min(len(dst), len(s))
	for n < len(s) && n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	copy(dst, s[:n])
	wtf8.ReplaceSurrogates(dst[:n])
	return n, nil
}

// NewUint8Array is a new %Uint8Array% of the running realm over a new ArrayBuffer of n zero bytes.
func (vm *VM) NewUint8Array(n uint32) (value.Value, error) { return vm.newTypedArray(value.TAUint8, n) }

// StringFromUnits is a new string holding the code units, written straight into an arena cell: ASCII
// units as their bytes, the string born ASCII.
func (vm *VM) StringFromUnits(units []uint16) (value.Value, error) {
	ascii := true
	for _, u := range units {
		if u >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		n := uint32(len(units))
		ref, err := vm.mem.AllocStringN(tagString, n, n)
		if err != nil {
			return value.Undefined, err
		}
		body := vm.mem.Body(ref)[mem.StringHeaderSize:]
		for i, u := range units {
			body[i] = byte(u)
		}
		vm.heap.SetStrASCII(uint32(ref), true)
		return value.NewString(uint32(ref)), nil
	}
	var b arenastr.Builder
	b.Init(vm.mem)
	if err := b.Grow(len(units)); err != nil {
		return value.Undefined, err
	}
	for _, u := range units {
		if err := b.WriteUnit(u); err != nil {
			return value.Undefined, err
		}
	}
	ref, err := b.Finish()
	return value.NewString(ref), err
}

// Substring is s.substring(from, to) for the string s: the code units between from and to, each
// clamped to the string, the smaller first (V8's Factory::NewSubString). A piece of an all-ASCII
// string is born ASCII; a piece whose ends fall between code points is its bytes, copied; a surrogate
// pair an end cuts leaves its half.
func (vm *VM) Substring(s value.Value, from, to int) (value.Value, error) {
	flat, err := vm.flattenStr(s.Ref())
	if err != nil {
		return value.Undefined, err
	}
	from, to = max(from, 0), max(to, 0)
	if from > to {
		from, to = to, from
	}
	ascii := vm.stringAsciiState(flat) == value.StrAsciiYes
	a, b := from, to
	if ascii {
		n := int(vm.readU32(flat, 0))
		a, b = min(from, n), min(to, n)
	} else {
		text := vm.mem.ViewString(mem.Ref(flat))
		u, off := wtf8.Seek(text, 0, 0, from)
		if u != from && off < len(text) {
			return vm.AllocString(unitSlice(text, from, to))
		}
		a = off
		v, end := wtf8.Seek(text, u, off, to)
		if v != to && end < len(text) {
			return vm.AllocString(unitSlice(text, from, to))
		}
		b = end
	}
	ref, err := vm.mem.AllocStringN(tagString, uint32(b-a), uint32(b-a))
	if err != nil {
		return value.Undefined, err
	}
	copy(vm.mem.Body(ref)[mem.StringHeaderSize:], vm.mem.Body(mem.Ref(flat))[mem.StringHeaderSize+a:mem.StringHeaderSize+b])
	if ascii {
		vm.heap.SetStrASCII(uint32(ref), true)
	}
	return value.NewString(uint32(ref)), nil
}
