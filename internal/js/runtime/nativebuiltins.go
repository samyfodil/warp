package runtime

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// nativeBuiltins are the builtins with a kernel of their own (docs/69): a call of one from machine
// code runs the kernel, which hands the call to the Go builtin for what it does not answer. An empty
// name is the holder itself, a constructor: its kernel constructs (HandMapNew, HandSetNew) or answers a
// call of it as a function (HandBoolean, HandObjectCall), a construct handing off.
var nativeBuiltins = []struct {
	holder, name string
	k            jitcore.HandKernel
}{
	{"String.prototype", "charCodeAt", jitcore.HandStrCharCodeAt},
	{"String.prototype", "toLowerCase", jitcore.HandToLowerCase},
	{"String.prototype", "startsWith", jitcore.HandStartsWith},
	{"String.prototype", "endsWith", jitcore.HandEndsWith},
	{"String.prototype", "includes", jitcore.HandIncludes},
	{"String.prototype", "indexOf", jitcore.HandIndexOf},
	{"String.prototype", "lastIndexOf", jitcore.HandLastIndexOf},
	{"Array", "isArray", jitcore.HandIsArray},
	{"Math", "clz32", jitcore.HandClz32},
	{"Promise.prototype", "then", jitcore.HandPromiseThen},
	{"Function.prototype", "call", jitcore.HandFuncCall},
	{"Function.prototype", "apply", jitcore.HandFuncApply},
	{"Reflect", "apply", jitcore.HandReflectApply},
	{"Array.prototype", "push", jitcore.HandArrayPush},
	{"Array.prototype", "includes", jitcore.HandArrayIncludes},
	{"Map", "", jitcore.HandMapNew},
	{"Boolean", "", jitcore.HandBoolean},
	{"Object", "", jitcore.HandObjectCall},
	{"Object", "getPrototypeOf", jitcore.HandGetPrototypeOf},
	{"Object", "hasOwn", jitcore.HandObjectHasOwn},
	{"Object.prototype", "hasOwnProperty", jitcore.HandHasOwnProperty},
	{"Set", "", jitcore.HandSetNew},
	{"WeakMap", "", jitcore.HandWeakMapNew},
	{"WeakSet", "", jitcore.HandWeakSetNew},
	{"Uint8Array", "", jitcore.HandU8New},
	{"Uint8Array.prototype", "set", jitcore.HandTASet},
	{"String", "", jitcore.HandStringCall},
	{"Array", "", jitcore.HandArrayCtor},
	{"Set.prototype", "forEach", jitcore.HandSetForEach},
	{"Map.prototype", "forEach", jitcore.HandMapForEach},
	{"Number", "isInteger", jitcore.HandIsInteger},
	{"String.prototype", "toString", jitcore.HandStrValueOf},
	{"String.prototype", "valueOf", jitcore.HandStrValueOf},
	{"String.prototype", "slice", jitcore.HandStrSlice},
	{"String.prototype", "substring", jitcore.HandStrSubstring},
	{"Number.prototype", "toString", jitcore.HandNumToString},
	{"String.prototype", "trim", jitcore.HandStrTrim},
	{"String.prototype", "trimStart", jitcore.HandStrTrimStart},
	{"String.prototype", "trimEnd", jitcore.HandStrTrimEnd},
	{"Object", "keys", jitcore.HandObjectKeys},
	{"String.prototype", "toUpperCase", jitcore.HandStrToUpper},
	{"Number", "parseInt", jitcore.HandParseInt},
	{"Array.prototype", "join", jitcore.HandArrayJoin},
	{"Promise.prototype", "catch", jitcore.HandPromiseCatch},
}

// nativeGetters are the accessor getters with a kernel of their own, which handGetterCall also
// answers in place where a property read calls them.
var nativeGetters = []struct {
	holder, name string
	k            jitcore.HandKernel
}{
	{"Map.prototype", "size", jitcore.HandMapSize},
	{"Set.prototype", "size", jitcore.HandSetSize},
}

// installNativeBuiltins puts each native builtin's kernel on its function cell (setNativeKernel):
// the hand-written ones, then the generated ones (docs/76), which take the place of a hand-written
// kernel of the same builtin.
func (vm *VM) installNativeBuiltins() error {
	install := func(holderName, name string, k jitcore.HandKernel) error {
		holder, err := vm.globalProtoRef(holderName)
		if err != nil || holder == 0 {
			return err
		}
		fn := value.NewFunction(holder) // a constructor's own kernel: the holder itself
		prop, getter := strings.CutPrefix(name, "get ")
		prop, setter := strings.CutPrefix(prop, "set ")
		if getter || setter {
			key, err := vm.nativeBindingKey(prop)
			if err != nil {
				return err
			}
			cell, off, flags, found := vm.ownEntry(holder, key)
			if !found && vm.featureRemoved(holderName, prop) {
				return nil
			}
			if !found || flags&value.PropAccessor == 0 {
				return fmt.Errorf("%s.%s is no accessor", holderName, prop)
			}
			if getter {
				fn = vm.accessorGetter(vm.entryPayload(cell, off))
			} else {
				fn = vm.accessorSetter(vm.entryPayload(cell, off))
			}
		} else if strings.HasPrefix(name, "@@") {
			key, err := vm.nativeBindingKey(name)
			if err != nil {
				return err
			}
			var found bool
			if fn, found = vm.getProp(holder, key); !found {
				return fmt.Errorf("%s has no %s", holderName, name)
			}
		} else if name != "" {
			if fn, err = vm.getMember(holder, name); err != nil {
				return err
			}
		}
		vm.setNativeKernel(fn, k)
		return nil
	}
	for _, nb := range nativeBuiltins {
		if err := install(nb.holder, nb.name, nb.k); err != nil {
			return err
		}
	}
	for _, ng := range nativeGetters {
		holder, err := vm.globalProtoRef(ng.holder)
		if err != nil || holder == 0 {
			return err
		}
		key, err := vm.internPropKey(ng.name)
		if err != nil {
			return err
		}
		if cell, off, flags, found := vm.ownEntry(holder, key); found && flags&value.PropAccessor != 0 {
			if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
				vm.setNativeKernel(g, ng.k)
			}
		}
	}
	for _, g := range jitcore.GenBuiltins {
		for _, b := range g.JS {
			if b.Holder == "Uint8Array" && b.Name == "" {
				continue // handConstruct runs HandU8New from compiled code; the generated kernel is the Go entry's
			}
			if err := install(b.Holder, b.Name, g.K); err != nil {
				return err
			}
		}
	}
	vm.watchSpecies()
	fn, err := vm.getMember(vm.globalObj, "encodeURIComponent")
	if err != nil {
		return err
	}
	vm.setNativeKernel(fn, jitcore.HandEncodeURIComponent)
	// new Uint8Array(n) births its ArrayBuffer of the realm's %ArrayBuffer.prototype%.
	u8, err := vm.globalProtoRef("Uint8Array")
	if err != nil || u8 == 0 || vm.arrayBufferProto == 0 {
		return err
	}
	data, err := vm.arrayFromValues([]value.Value{value.NewObject(vm.arrayBufferProto)})
	if err != nil {
		return err
	}
	if cell := vm.objInternal(u8); cell != 0 {
		vm.writeU32(cell, value.FuncFastDataOff, data.Ref())
	}
	return nil
}

// promiseResolveKernel gives the running realm's Promise.resolve its kernel (HandPromiseResolve), whose
// data are the %Promise% it answers for and the realm's %Promise.prototype%, once, on its first call in
// Go (so a program that never calls it allocates nothing for it at startup). A
// Promise.resolve replaced by then (the intrinsic called through a saved reference) is left alone
// (ownHostFunc).
func (vm *VM) promiseResolveKernel() error {
	if vm.promiseResolveArmed {
		return nil
	}
	vm.promiseResolveArmed = true
	if !vm.promiseCtor.IsFunction() || vm.promiseProto == 0 {
		return nil
	}
	fn, ok, err := vm.ownHostFunc(vm.promiseCtor.Ref(), "resolve", hostPromiseResolveStatic)
	if err != nil || !ok {
		return err
	}
	return vm.SetHostKernel(fn, jitcore.HandPromiseResolve, []value.Value{vm.promiseCtor, value.NewObject(vm.promiseProto)})
}

// speciesWatch is a realm's typed array species protector (V8's TypedArraySpeciesProtector): the proof
// that a typed array with no own entries over its kind's prototype has the kind's own constructor for
// species constructor is the generated kernels' (value.RealmTASpeciesSlot). objs are %Uint8Array.prototype%,
// %Uint8Array% and %TypedArray%, getter the intrinsic @@species getter, recorded at install. armKinds,
// on the first call in Go of a builtin that makes a typed array, checks the proof over protos and ctors,
// watches them, and sets the word in mirror, the realm's cell; kindProbes are the kinds' constructor
// entries. A write of one, or a define on or a delete from any of the objects, clears the word for good.
type speciesWatch struct {
	objs   [3]uint32
	getter uint32

	protos, ctors [value.TAKindCount]uint32
	kindsArmed    bool
	mirror        uint32
	kindProbes    [value.TAKindCount]uint32

	abProto, abCtor, abGetter uint32
	abProbe, abMirror         uint32
	abArmed                   bool

	arrProto, arrCtor, arrGetter uint32
	arrProbe, arrMirror          uint32
	arrArmed                     bool
}

// watchSpecies records the running realm's species protector, not armed yet.
func (vm *VM) watchSpecies() {
	ta := vm.typedArrayCtor
	if vm.symSpecies == 0 || ta == 0 {
		return
	}
	w := speciesWatch{objs: [3]uint32{vm.taProtos[value.TAUint8], vm.taCtors[value.TAUint8], ta}, protos: vm.taProtos, ctors: vm.taCtors}
	if ac := vm.arrayIntrinsicCtor; ac != 0 {
		if cell, off, flags, found := vm.ownEntry(ac, vm.symSpecies); found && flags&value.PropAccessor != 0 {
			if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
				w.arrProto, w.arrCtor, w.arrGetter = vm.arrayProto, ac, g.Ref()
			}
		}
	}
	if cell, off, flags, found := vm.ownEntry(ta, vm.symSpecies); found && flags&value.PropAccessor != 0 {
		if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
			w.getter = g.Ref()
		}
	}
	w.abProto = vm.arrayBufferProto
	if cell, off, flags, found := vm.ownEntry(w.abProto, vm.ctorKeyRef()); found && flags&(value.PropAccessor|value.PropDeleted) == 0 {
		if c := vm.entryRaw(cell, off); c.IsFunction() {
			w.abCtor = c.Ref()
			if cell, off, flags, found := vm.ownEntry(w.abCtor, vm.symSpecies); found && flags&value.PropAccessor != 0 {
				if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
					w.abGetter = g.Ref()
				}
			}
		}
	}
	vm.speciesWatches = append(vm.speciesWatches, w)
}

// armAB arms the running realm's ArrayBuffer species protector, once: it stands while
// %ArrayBuffer.prototype%'s constructor is %ArrayBuffer% and %ArrayBuffer%'s @@species is the getter
// installed with it, neither object changed by a define or a delete.
func (vm *VM) armAB() {
	for i := range vm.speciesWatches {
		w := &vm.speciesWatches[i]
		if w.abProto != vm.arrayBufferProto || w.abArmed || w.abGetter == 0 || vm.realmProtoMirrorRef == 0 {
			continue
		}
		w.abArmed = true
		cell, off, flags, found := vm.ownEntry(w.abProto, vm.ctorKeyRef())
		if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 || vm.entryRaw(cell, off) != value.NewFunction(w.abCtor) {
			return
		}
		sCell, sOff, sFlags, found := vm.ownEntry(w.abCtor, vm.symSpecies)
		if !found || sFlags&value.PropAccessor == 0 || vm.accessorGetter(vm.entryPayload(sCell, sOff)) != value.NewFunction(w.abGetter) {
			return
		}
		vm.setObjFlag(w.abProto, value.ObjWatched)
		vm.setObjFlag(w.abCtor, value.ObjWatched)
		w.abProbe = cell + uint32(off)
		vm.watchEntry(w.abProbe)
		w.abMirror = vm.realmProtoMirrorRef
		vm.writeU32(w.abMirror, int(value.RealmABSpeciesSlot)*4, 1)
		return
	}
}

// tripAB clears w's ArrayBuffer word, so the generated kernel hands every slice off.
func (vm *VM) tripAB(w *speciesWatch) {
	if w.abMirror != 0 {
		vm.writeU32(w.abMirror, int(value.RealmABSpeciesSlot)*4, 0)
		w.abMirror = 0
	}
}

// armArray arms the running realm's Array species protector (V8's ArraySpeciesProtector), once: it
// stands while %Array.prototype%'s constructor is %Array% and %Array%'s @@species is the getter
// installed with it, neither object changed by a define or a delete.
func (vm *VM) armArray() {
	for i := range vm.speciesWatches {
		w := &vm.speciesWatches[i]
		if w.arrProto != vm.arrayProto || w.arrArmed || w.arrGetter == 0 || vm.realmProtoMirrorRef == 0 {
			continue
		}
		w.arrArmed = true
		cell, off, flags, found := vm.ownEntry(w.arrProto, vm.ctorKeyRef())
		if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 || vm.entryRaw(cell, off) != value.NewFunction(w.arrCtor) {
			return
		}
		sCell, sOff, sFlags, found := vm.ownEntry(w.arrCtor, vm.symSpecies)
		if !found || sFlags&value.PropAccessor == 0 || vm.accessorGetter(vm.entryPayload(sCell, sOff)) != value.NewFunction(w.arrGetter) {
			return
		}
		vm.setObjFlag(w.arrProto, value.ObjWatched)
		vm.setObjFlag(w.arrCtor, value.ObjWatched)
		w.arrProbe = cell + uint32(off)
		vm.watchEntry(w.arrProbe)
		w.arrMirror = vm.realmProtoMirrorRef
		vm.writeU32(w.arrMirror, int(value.RealmArraySpeciesSlot)*4, 1)
		return
	}
}

// tripArray clears w's Array word, so the generated kernels ask Go for every array's species.
func (vm *VM) tripArray(w *speciesWatch) {
	if w.arrMirror != 0 {
		vm.writeU32(w.arrMirror, int(value.RealmArraySpeciesSlot)*4, 0)
		w.arrMirror = 0
	}
}

// armKinds arms the running realm's species protector of every kind (speciesWatch), once.
func (vm *VM) armKinds() {
	proto := vm.taProtos[value.TAUint8]
	for i := range vm.speciesWatches {
		if w := &vm.speciesWatches[i]; w.objs[0] == proto && !w.kindsArmed {
			w.kindsArmed = true
			vm.kindsData(w)
			return
		}
	}
}

// kindsData sets w's word in the realm's cell when its proof holds for every kind.
func (vm *VM) kindsData(w *speciesWatch) {
	ta := w.objs[2]
	if w.getter == 0 || vm.realmProtoMirrorRef == 0 {
		return
	}
	cell, off, flags, found := vm.ownEntry(ta, vm.symSpecies)
	if !found || flags&value.PropAccessor == 0 || vm.accessorGetter(vm.entryPayload(cell, off)) != value.NewFunction(w.getter) {
		return
	}
	for k := range value.TAKindCount {
		proto, ctor := w.protos[k], w.ctors[k]
		if proto == 0 || ctor == 0 {
			return
		}
		if _, _, _, own := vm.ownEntry(ctor, vm.symSpecies); own {
			return
		}
		cCell, cOff, cFlags, found := vm.ownEntry(proto, vm.ctorKeyRef())
		if !found || cFlags&(value.PropAccessor|value.PropDeleted) != 0 || vm.entryRaw(cCell, cOff) != value.NewFunction(ctor) {
			return
		}
		w.kindProbes[k] = cCell + uint32(cOff)
	}
	vm.setObjFlag(ta, value.ObjWatched)
	for k := range value.TAKindCount {
		vm.setObjFlag(w.protos[k], value.ObjWatched)
		vm.setObjFlag(w.ctors[k], value.ObjWatched)
		vm.watchEntry(w.kindProbes[k])
	}
	w.mirror = vm.realmProtoMirrorRef
	vm.writeU32(w.mirror, int(value.RealmTASpeciesSlot)*4, 1)
}

// noteSpeciesEntry trips the species protector whose constructor entry is at address a.
func (vm *VM) noteSpeciesEntry(a uint32) {
	for i := range vm.speciesWatches {
		w := &vm.speciesWatches[i]
		if w.mirror != 0 && slices.Contains(w.kindProbes[:], a) {
			vm.tripKinds(w)
		}
		if w.abMirror != 0 && a == w.abProbe {
			vm.tripAB(w)
		}
		if w.arrMirror != 0 && a == w.arrProbe {
			vm.tripArray(w)
		}
	}
}

// tripKinds clears w's word, so the generated kernels hand every typed array they would make off.
func (vm *VM) tripKinds(w *speciesWatch) {
	if w.mirror != 0 {
		vm.writeU32(w.mirror, int(value.RealmTASpeciesSlot)*4, 0)
		w.mirror = 0
	}
}

// noteSpeciesObject trips the species protector watching objRef (a define on it or a delete from it).
func (vm *VM) noteSpeciesObject(objRef uint32) {
	for i := range vm.speciesWatches {
		w := &vm.speciesWatches[i]
		if w.mirror != 0 && (objRef == w.objs[2] || slices.Contains(w.protos[:], objRef) || slices.Contains(w.ctors[:], objRef)) {
			vm.tripKinds(w)
		}
		if w.abMirror != 0 && (objRef == w.abProto || objRef == w.abCtor) {
			vm.tripAB(w)
		}
		if w.arrMirror != 0 && (objRef == w.arrProto || objRef == w.arrCtor) {
			vm.tripArray(w)
		}
	}
}

// ownHostFunc is obj's own data property name when it holds host function f, read with no code run
// (an accessor's getter is not called): the function a kernel's arming at its first call in Go gives
// the kernel, which that call may have reached through a saved reference once the property was
// replaced. ok is false for a replacement, an accessor or no such property.
func (vm *VM) ownHostFunc(obj uint32, name string, f HostFunc) (fn value.Value, ok bool, err error) {
	key, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, false, err
	}
	cell, off, flags, found := vm.ownEntry(obj, key)
	if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 {
		return value.Undefined, false, nil
	}
	fn = vm.entryValue(cell, off)
	if !fn.IsFunction() {
		return value.Undefined, false, nil
	}
	c := vm.objInternal(fn.Ref())
	if c == 0 || vm.mem.Cell(mem.Ref(c)).Tag != value.TagFuncCell || vm.readU32(c, value.FuncKindOff) != value.FuncKindHost {
		return value.Undefined, false, nil
	}
	id := vm.readU32(c, value.FuncTargetOff)
	return fn, int(id) < len(vm.hostFuncs) && reflect.ValueOf(vm.hostFuncs[id]).Pointer() == reflect.ValueOf(f).Pointer(), nil
}

// setNativeKernel writes kernel k, plus one, into host function fn's cell flags
// (value.FuncFlagNativeShift), where the call kernel finds it.
func (vm *VM) setNativeKernel(fn value.Value, k jitcore.HandKernel) {
	if !fn.IsFunction() {
		return
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return
	}
	flags := vm.readU32(cell, value.FuncFlagsOff) &^ (value.FuncFlagNativeMask << value.FuncFlagNativeShift)
	vm.writeU32(cell, value.FuncFlagsOff, flags|uint32(k+1)<<value.FuncFlagNativeShift)
}

// ClearHostKernel takes host function fn's native builtin away (SetHostKernel's): its Go function
// answers every call.
func (vm *VM) ClearHostKernel(fn value.Value) {
	if !fn.IsFunction() {
		return
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return
	}
	vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)&^(value.FuncFlagNativeMask<<value.FuncFlagNativeShift))
}

// SetHostKernel gives host function fn kernel k as its native builtin, an embedder's fast path (V8's
// fast API call), with data, the values the kernel reads (an array at value.FuncFastDataOff). The
// kernel answers the calls it can and hands the others to fn's Go function, which must answer every
// call the same way.
func (vm *VM) SetHostKernel(fn value.Value, k jitcore.HandKernel, data []value.Value) error {
	if !fn.IsFunction() {
		return vm.throwType("SetHostKernel: not a function")
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return vm.throwType("SetHostKernel: not a host function")
	}
	arr, err := vm.arrayFromValues(data)
	if err != nil {
		return err
	}
	cell = vm.objInternal(fn.Ref())
	vm.writeU32(cell, value.FuncFastDataOff, arr.Ref())
	vm.setNativeKernel(fn, k)
	return nil
}

// InternKey is name's interned property key as a string value, which a kernel compares by ref.
func (vm *VM) InternKey(name string) (value.Value, error) {
	ref, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return value.NewString(ref), nil
}

// Uint8ArrayProtos is the realm's %Uint8Array.prototype% and %ArrayBuffer.prototype%: the prototypes
// a fast path gives the Uint8Array and buffer it makes.
func (vm *VM) Uint8ArrayProtos() (u8, ab value.Value) {
	return value.NewObject(vm.taProtos[value.TAUint8]), value.NewObject(vm.arrayBufferProto)
}

// nativeBindingKey is the property key a binding's name gives: the well-known symbol of "@@x", else
// the interned string.
func (vm *VM) nativeBindingKey(name string) (uint32, error) {
	if sym, ok := strings.CutPrefix(name, "@@"); ok {
		s, err := vm.wellKnownSymbol(sym)
		return s.Ref(), err
	}
	return vm.internPropKey(name)
}
