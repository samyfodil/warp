package runtime

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The standard library. InstallBuiltins wires the core built-in prototypes and constructors
// (Object, Function, Array, the Error hierarchy) as globals and makes ordinary objects, arrays and
// functions inherit them. It is opt-in (a minimal VM allocates none of it) and idempotent. Once
// installed, the engine throws real Error objects (newError); before, it falls back to message strings.

func arg(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undefined
}

// setHidden defines a non-enumerable, writable, configurable own property — the attribute set of
// a built-in method or infrastructure link (constructor/prototype), so Object.keys / for-in skip
// it per spec while it stays writable and deletable.
func (vm *VM) setHidden(obj value.Value, name string, v value.Value) error {
	if !obj.IsObjectLike() {
		return vm.SetProperty(obj, name, v)
	}
	kr, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(obj.Ref(), kr, v, value.PropWritable|value.PropConfigurable)
}

// setProtoCtor makes built-in constructor ctor the "constructor" of its prototype proto, and the
// function its instances are named by (initialCtorKey), as V8's initial map names them: an
// Intl.ListFormat is a ListFormat, whatever its @@toStringTag says.
func (vm *VM) setProtoCtor(proto, ctor value.Value) error {
	if err := vm.setHidden(proto, "constructor", ctor); err != nil {
		return err
	}
	return vm.setPrivateSlot(proto.Ref(), initialCtorKey, ctor)
}

// defineMethods binds each host function as a non-enumerable property of obj (built-in methods
// are non-enumerable).
func (vm *VM) defineMethods(obj value.Value, methods map[string]HostFunc) error {
	// Sorted, not map order: [[OwnPropertyKeys]] returns string keys in creation order, so ranging the
	// map directly made Object.getOwnPropertyNames(Array.prototype) differ per process and corpus runs
	// non-reproducible.
	names := make([]string, 0, len(methods))
	for name := range methods {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fn := methods[name]
		fv, err := vm.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(fv.Ref(), name); err != nil { // built-in methods carry their property name
			return err
		}
		vm.markNonConstructor(fv) // a method is not a constructor
		if err := vm.setHidden(obj, name, fv); err != nil {
			return err
		}
	}
	return nil
}

// installSymbolMethod installs a symbol-keyed built-in method (e.g. obj[@@iterator]) with the full
// spec shape: own `length` then `name` (a symbol method's name is "[<symbol description>]"), no
// [[Construct]], and a non-enumerable / writable / configurable data property.
func (vm *VM) installSymbolMethod(obj value.Value, symKey uint32, name string, fn HostFunc, length int) error {
	fv, err := vm.DefineHostFunc(fn)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(fv.Ref(), float64(length)); err != nil {
		return err
	}
	if err := vm.setFuncName(fv.Ref(), name); err != nil {
		return err
	}
	vm.markNonConstructor(fv)
	return vm.defineOwnProp(obj.Ref(), symKey, fv, value.PropWritable|value.PropConfigurable)
}

// installCtor creates a host constructor bound to the global `name`, links it to the shared
// prototype object (ctor.prototype = proto, proto.constructor = ctor), and attaches its statics.
func (vm *VM) installCtor(name string, proto value.Value, ctor HostFunc, statics map[string]HostFunc) (value.Value, error) {
	fn, err := vm.DefineHostFunc(ctor)
	if err != nil {
		return value.Undefined, err
	}
	// `length` is defined before `name` so the own-property order is [length, name, …] — the order
	// every built-in function is required to expose (verifyProperty / property-order tests).
	// Default constructor .length is 1 (Object/Array/Number/String/Boolean/Error/BigInt/Promise);
	// the length-0 constructors (Symbol/Map/Set) override it after install.
	if err := vm.setFuncLength(fn.Ref(), 1); err != nil {
		return value.Undefined, err
	}
	if err := vm.setFuncName(fn.Ref(), name); err != nil {
		return value.Undefined, err
	}
	// A built-in constructor's `prototype` is non-writable, non-enumerable AND non-configurable
	// (flags 0); only `constructor` on the prototype is writable+configurable.
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(fn.Ref(), protoKey, proto, 0); err != nil {
		return value.Undefined, err
	}
	if err := vm.setProtoCtor(proto, fn); err != nil {
		return value.Undefined, err
	}
	if err := vm.defineMethods(fn, statics); err != nil {
		return value.Undefined, err
	}
	return fn, vm.DefineGlobal(name, fn)
}

// InstallBuiltins sets up the standard library (see the file comment), less the features the VM
// was made without (WithoutFeatures). Safe to call more than once; only the first call allocates.
func (vm *VM) InstallBuiltins() error {
	if vm.objectProto != 0 {
		return nil
	}
	vm.installingBuiltins++
	err := vm.installBuiltins()
	vm.installingBuiltins--
	if err != nil {
		return err
	}
	if err := vm.hideBuiltinFrames(); err != nil {
		return err
	}
	if err := vm.markExitFrameBuiltins(); err != nil {
		return err
	}
	if err := vm.nameStackBuiltins(); err != nil {
		return err
	}
	// After the builtins, as V8 installs its extensions: an API function, which no stack trace shows.
	return vm.installExtensions()
}

func (vm *VM) installBuiltins() error {
	// Arm the iterator-close latch before anything can define a property: appendPropAt compares keyRef
	// against vm.returnKey, so it must be interned up front or a `return` defined on an iterator
	// prototype would leave the for-of fast path skipping IteratorClose.
	vm.returnKeyRef()
	// The interned "length" key, which the index-read kernel compares a computed key against.
	if vm.lengthKey == 0 {
		var err error
		if vm.lengthKey, err = vm.internPropKey("length"); err != nil {
			return err
		}
	}
	vm.mem.WriteUint64(mem.HdrRealmProtos, uint64(vm.realmProtoMirrorRef)|uint64(vm.lengthKey)<<32)
	vm.mem.WriteUint32(mem.HdrNameKey, vm.nameKeyRef())
	// Bootstrap the roots: Object.prototype gets a null [[Prototype]] (created while
	// vm.objectProto is still 0); Function.prototype then inherits it.
	objProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.objectProto = objProto.Ref()
	vm.makeShapeRoot()
	if err := vm.makeResultLayouts(); err != nil {
		return err
	}
	// Publish %Object.prototype% in the machine-visible header: the lowered tiers' inline
	// bump-allocation reads it to stamp a fresh object's proto (0 → the path takes the service).
	vm.publishObjectProto()
	funcProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.funcProto = funcProto.Ref()
	// Publish %Function.prototype% in the machine-visible header: the lowered tiers' inline
	// function birth reads it to stamp a fresh function's proto (0 → the path takes the service).
	vm.publishFunctionProtos()
	// %Function.prototype% is itself a built-in function object: invoking it (with any args) returns
	// undefined, and Object.prototype.toString tags it "[object Function]". Give it a host [[Call]]
	// (a no-op) and mark it a non-constructor (`new Function.prototype` throws). Its [[Prototype]] is
	// %Object.prototype% (newObject's default) and it carries no own .prototype — both correct.
	fpCell, err := vm.mem.Alloc(value.TagFuncCell, value.FuncBodySize)
	if err != nil {
		return err
	}
	vm.writeU32(fpCell, value.FuncKindOff, value.FuncKindHost)
	vm.writeU32(fpCell, value.FuncTargetOff, vm.newHostID(hostNoop))
	vm.stampHostRealm(fpCell)
	vm.setObjInternal(vm.funcProto, fpCell)
	vm.markNonConstructor(value.NewFunction(vm.funcProto))
	// %Function.prototype% has own length 0 and name "" (non-writable, non-enumerable, configurable),
	// so a callable whose own length/name is deleted still resolves to a value, not undefined.
	emptyStr, err := vm.AllocString("")
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(funcProto.Ref(), vm.mustKey("length"), value.Number(0), value.PropConfigurable); err != nil {
		return err
	}
	if err := vm.defineOwnProp(funcProto.Ref(), vm.mustKey("name"), emptyStr, value.PropConfigurable); err != nil {
		return err
	}
	// %ThrowTypeError% poison pill: Function.prototype.caller / .arguments are accessors whose get AND
	// set are this single frozen function, so touching `fn.caller` / `fn.arguments` throws a TypeError.
	if err := vm.installThrowTypeError(funcProto); err != nil {
		return err
	}
	vm.errProtos = map[string]uint32{}

	if err := vm.defineMethods(objProto, map[string]HostFunc{
		"hasOwnProperty":       hostHasOwnProperty,
		"isPrototypeOf":        objectPrototypeIsPrototypeOfFn,
		"propertyIsEnumerable": objectPrototypePropertyIsEnumerableFn,
		"toString":             objectPrototypeToStringFn,
		"toLocaleString":       hostObjToLocaleString,
		"valueOf":              objectPrototypeValueOfFn,
		"__defineGetter__":     objectPrototypeDefineGetterFn, // Annex B 2.2.2 legacy accessor helpers
		"__defineSetter__":     objectPrototypeDefineSetterFn,
		"__lookupGetter__":     objectPrototypeLookupGetterFn,
		"__lookupSetter__":     objectPrototypeLookupSetterFn,
	}); err != nil {
		return err
	}
	if err := vm.recordHost(objProto.Ref(), "toString", &vm.objToStringHosts); err != nil {
		return err
	}
	if err := vm.setMethodLengths(objProto.Ref(), map[string]int{
		"hasOwnProperty": 1, "isPrototypeOf": 1, "propertyIsEnumerable": 1, "toString": 0, "toLocaleString": 0, "valueOf": 0,
		"__defineGetter__": 2, "__defineSetter__": 2, "__lookupGetter__": 1, "__lookupSetter__": 1,
	}); err != nil {
		return err
	}
	if err := vm.installProtoAccessor(objProto); err != nil { // Object.prototype.__proto__ (Annex B 2.2.1)
		return err
	}
	objCtor, err := vm.installCtor("Object", objProto, hostObjectCtor, map[string]HostFunc{
		"keys":                      hostObjectKeys,
		"getPrototypeOf":            hostGetPrototypeOf,
		"setPrototypeOf":            hostSetPrototypeOf,
		"defineProperty":            objectDefinePropertyFn,
		"defineProperties":          objectDefinePropertiesFn,
		"getOwnPropertyDescriptor":  objectGetOwnPropertyDescriptorFn,
		"getOwnPropertyNames":       objectGetOwnPropertyNamesFn,
		"getOwnPropertySymbols":     objectGetOwnPropertySymbolsFn,
		"create":                    objectCreateFn,
		"preventExtensions":         objectPreventExtensionsFn,
		"isExtensible":              objectIsExtensibleFn,
		"seal":                      objectSealFn,
		"isSealed":                  objectIsSealedFn,
		"freeze":                    objectFreezeFn,
		"isFrozen":                  objectIsFrozenFn,
		"groupBy":                   hostObjectGroupBy,
		"hasOwn":                    hostObjectHasOwn,
		"is":                        objectIsFn,
		"values":                    objectValuesFn,
		"entries":                   objectEntriesFn,
		"assign":                    objectAssignFn,
		"fromEntries":               hostObjectFromEntries,
		"getOwnPropertyDescriptors": objectGetOwnPropertyDescriptorsFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(objCtor.Ref(), map[string]int{
		"keys": 1, "getPrototypeOf": 1, "setPrototypeOf": 2, "defineProperty": 3, "defineProperties": 2,
		"getOwnPropertyDescriptor": 2, "getOwnPropertyNames": 1, "getOwnPropertySymbols": 1, "create": 2,
		"preventExtensions": 1, "isExtensible": 1, "seal": 1, "isSealed": 1, "freeze": 1, "isFrozen": 1,
		"groupBy": 2, "hasOwn": 2, "is": 2, "values": 1, "entries": 1, "assign": 2, "fromEntries": 1,
		"getOwnPropertyDescriptors": 1,
	}); err != nil {
		return err
	}
	vm.objectCtor = objCtor.Ref() // for hostObjectCtor's subclass-newTarget check
	// Pass %Function.prototype% as a callable (KindFunction) value so the `Function.prototype` property
	// reads back callable, keeping identity with Object.getPrototypeOf(anyFn).
	if _, err := vm.installCtor("Function", vm.refValue(funcProto.Ref()), hostFunctionCtor, nil); err != nil {
		return err
	}
	if err := vm.defineMethods(funcProto, map[string]HostFunc{
		"call":     hostFuncCall,
		"apply":    hostFuncApply,
		"bind":     functionPrototypeBindFn,
		"toString": hostFuncToString,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(funcProto.Ref(), map[string]int{"call": 1, "apply": 2, "bind": 1, "toString": 0}); err != nil {
		return err
	}

	// Array.prototype is itself an Array exotic object (spec 22.1.3): length 0, and setting an index
	// grows length. Created before vm.arrayProto is set, so newArrayCell leaves its [[Prototype]] as
	// the newObject default (Object.prototype) rather than self-referencing. It holds the array
	// methods, so it takes a plain object's direct block, not an array's one slot.
	arrProto, err := vm.newArrayCell(0, true, value.ObjBodySize)
	if err != nil {
		return err
	}
	vm.arrayProto = arrProto.Ref()
	// Publish %Array.prototype% in the machine-visible header: the lowered tiers' inline array
	// bump-allocation reads it to stamp a fresh array's proto (0 → the path takes the service).
	vm.mem.WriteUint64(mem.HdrArrayProto, uint64(vm.arrayProto))
	arrCtor, err := vm.installCtor("Array", arrProto, hostArrayCtor, map[string]HostFunc{
		"isArray":   hostArrayIsArray,
		"from":      arrayFromFn,
		"fromAsync": hostArrayFromAsync,
		"of":        arrayOfFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(arrCtor.Ref(), map[string]int{"isArray": 1, "from": 1, "fromAsync": 1, "of": 0}); err != nil {
		return err
	}
	// The realm's %Array% intrinsic BY IDENTITY — Array.prototype.constructor is writable, so it is
	// not a sound witness for ArraySpeciesCreate's cross-realm check.
	vm.arrayIntrinsicCtor = arrCtor.Ref()
	if err := vm.defineMethods(arrProto, map[string]HostFunc{
		"push":           arrayPrototypePushFn,
		"pop":            arrayPrototypePopFn,
		"indexOf":        arrayPrototypeIndexOfFn,
		"join":           arrayPrototypeJoinFn,
		"slice":          arrayPrototypeSliceFn,
		"concat":         arrayPrototypeConcatFn,
		"forEach":        hostArrayForEach,
		"map":            hostArrayMap,
		"filter":         hostArrayFilter,
		"some":           hostArraySome,
		"every":          hostArrayEvery,
		"find":           hostArrayFind,
		"findIndex":      hostArrayFindIndex,
		"reduce":         hostArrayReduce,
		"reduceRight":    hostArrayReduceRight,
		"lastIndexOf":    arrayPrototypeLastIndexOfFn,
		"includes":       arrayPrototypeIncludesFn,
		"at":             arrayPrototypeAtFn,
		"findLast":       hostArrayFindLast,
		"findLastIndex":  hostArrayFindLastIndex,
		"fill":           arrayPrototypeFillFn,
		"reverse":        arrayPrototypeReverseFn,
		"toReversed":     arrayPrototypeToReversedFn,
		"flat":           arrayPrototypeFlatFn,
		"flatMap":        hostArrayFlatMap,
		"toString":       hostArrayToString,
		"shift":          arrayPrototypeShiftFn,
		"unshift":        arrayPrototypeUnshiftFn,
		"copyWithin":     arrayPrototypeCopyWithinFn,
		"with":           arrayPrototypeWithFn,
		"sort":           hostArraySort,
		"toSorted":       hostArrayToSorted,
		"splice":         hostArraySplice,
		"toSpliced":      arrayPrototypeToSplicedFn,
		"toLocaleString": hostArrayToLocaleString,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(arrProto.Ref(), map[string]int{
		"push": 1, "pop": 0, "indexOf": 1, "join": 1, "slice": 2, "concat": 1, "forEach": 1, "map": 1,
		"filter": 1, "some": 1, "every": 1, "find": 1, "findIndex": 1, "reduce": 1,
		"reduceRight": 1, "lastIndexOf": 1, "includes": 1, "at": 1, "findLast": 1, "findLastIndex": 1,
		"fill": 1, "reverse": 0, "toReversed": 0, "flat": 0, "flatMap": 1, "toString": 0,
		"shift": 0, "unshift": 1, "copyWithin": 2, "with": 2, "sort": 1, "toSorted": 1, "splice": 2,
		"toSpliced": 2, "toLocaleString": 0,
	}); err != nil {
		return err
	}

	// Error hierarchy: Error.prototype, then the standard subtypes inheriting it.
	errProto, err := vm.installError("Error", 0, "Error")
	if err != nil {
		return err
	}
	if err := vm.defineMethods(value.NewObject(errProto), map[string]HostFunc{"toString": errorPrototypeToStringFn}); err != nil {
		return err
	}
	if err := vm.recordHost(errProto, "toString", &vm.errToStringHosts); err != nil {
		return err
	}
	if err := vm.setMethodLengths(errProto, map[string]int{"toString": 0}); err != nil {
		return err
	}
	if err := vm.installErrorStackAccessor(errProto); err != nil {
		return err
	}
	if errCtor, _ := vm.readGlobalResolved("Error"); errCtor.IsFunction() { // Error.isError static
		if err := vm.defineMethods(errCtor, map[string]HostFunc{"isError": errorIsErrorFn}); err != nil {
			return err
		}
		k, err := vm.internPropKey(errorDataKey)
		if err != nil {
			return err
		}
		vm.mem.WriteUint32(mem.HdrErrorDataKey, k)
		if k, err = vm.internPropKey("message"); err != nil {
			return err
		}
		vm.mem.WriteUint32(mem.HdrMessageKey, k)
		// A second call rather than a second map entry: defineMethods ranges over the map, so two entries
		// would make Error's own-property order nondeterministic.
		if err := vm.defineMethods(errCtor, map[string]HostFunc{"captureStackTrace": hostErrorCaptureStackTrace}); err != nil {
			return err
		}
		if err := vm.setMethodLengths(errCtor.Ref(), map[string]int{"isError": 1, "captureStackTrace": 2}); err != nil {
			return err
		}
		// Error.stackTraceLimit: how many frames an Error records when created (errorstack.go reads it).
		limitKey, err := vm.internPropKey("stackTraceLimit")
		if err != nil {
			return err
		}
		if err := vm.defineOwnProp(errCtor.Ref(), limitKey, value.Number(float64(vm.initialStackTraceLimit)), value.PropWritable|value.PropEnumerable|value.PropConfigurable); err != nil {
			return err
		}
	}
	for _, name := range []string{"TypeError", "RangeError", "ReferenceError", "SyntaxError", "EvalError", "URIError"} {
		if _, err := vm.installError(name, errProto, name); err != nil {
			return err
		}
	}
	// SuppressedError (explicit-resource-management): a `new SuppressedError(error, suppressed, message)`
	// records the disposal error that suppressed an earlier completion. Custom ctor: see below.
	if _, err := vm.installErrorCtor("SuppressedError", errProto, "SuppressedError", hostSuppressedErrorCtor); err != nil {
		return err
	}
	// AggregateError (Promise.any): `new AggregateError(errors, message, options)` records an iterable of
	// errors plus an optional message/cause. Custom ctor: see below. Its .length is 2 (errors, message).
	if _, err := vm.installErrorCtor("AggregateError", errProto, "AggregateError", hostAggregateErrorCtor); err != nil {
		return err
	}
	if aggCtor, _ := vm.readGlobalResolved("AggregateError"); aggCtor.IsFunction() {
		if err := vm.setFuncLength(aggCtor.Ref(), 2); err != nil {
			return err
		}
	}
	if supCtor, _ := vm.readGlobalResolved("SuppressedError"); supCtor.IsFunction() {
		if err := vm.setFuncLength(supCtor.Ref(), 3); err != nil { // SuppressedError(error, suppressed, message)
			return err
		}
	}
	// Each NativeError / SuppressedError / AggregateError constructor's [[Prototype]] is the Error
	// constructor (not %Function.prototype%), so `Object.getPrototypeOf(TypeError) === Error`.
	if errCtor, _ := vm.readGlobalResolved("Error"); errCtor.IsFunction() {
		for _, name := range []string{"TypeError", "RangeError", "ReferenceError", "SyntaxError", "EvalError", "URIError", "SuppressedError", "AggregateError"} {
			if subCtor, _ := vm.readGlobalResolved(name); subCtor.IsFunction() {
				vm.writeU32(subCtor.Ref(), value.ObjProtoOff, errCtor.Ref())
			}
		}
	}

	if err := vm.installWrappers(); err != nil {
		return err
	}
	if err := vm.installMath(); err != nil {
		return err
	}
	if err := vm.installReflect(); err != nil {
		return err
	}
	if err := vm.installJSON(); err != nil {
		return err
	}
	if err := vm.installProxy(); err != nil {
		return err
	}
	if err := vm.installShadowRealm(); err != nil {
		return err
	}
	if err := vm.installAbstractModuleSource(); err != nil {
		return err
	}
	if err := vm.installIntl(); err != nil {
		return err
	}
	if err := vm.installConsole(); err != nil {
		return err
	}
	if err := vm.defineGlobalFuncs(map[string]HostFunc{
		"isNaN": globalThisIsNaNFn, "isFinite": globalThisIsFiniteFn, "eval": hostEval,
		"parseInt": numberParseIntFn, "parseFloat": numberParseFloatFn,
		"encodeURI": globalThisEncodeURIFn, "encodeURIComponent": globalThisEncodeURIComponentFn,
		"decodeURI": globalThisDecodeURIFn, "decodeURIComponent": globalThisDecodeURIComponentFn,
		"escape": globalThisEscapeFn, "unescape": globalThisUnescapeFn, // Annex B B.2.1
	}); err != nil {
		return err
	}
	// All global functions have .length 1 (parseInt(string, radix) is still 1: radix is optional).
	// They are own properties of the global object (DefineGlobal), so set their lengths there.
	if err := vm.setMethodLengths(vm.globalObj, map[string]int{
		"isNaN": 1, "isFinite": 1, "eval": 1, "parseInt": 2, "parseFloat": 1,
		"encodeURI": 1, "encodeURIComponent": 1, "decodeURI": 1, "decodeURIComponent": 1,
		"escape": 1, "unescape": 1,
	}); err != nil {
		return err
	}
	// NaN/Infinity (and undefined) are seeded as non-writable globals by ensureGlobals — no redefine here.
	// Number.parseInt / Number.parseFloat are the SAME function objects as the globals (spec identity).
	if numCtor, nerr := vm.readGlobalResolved("Number"); nerr == nil && numCtor.IsFunction() {
		for _, name := range []string{"parseInt", "parseFloat"} {
			fn, ferr := vm.readGlobalResolved(name)
			if ferr != nil {
				return ferr
			}
			if err := vm.defineOwnProp(numCtor.Ref(), vm.mustKey(name), fn, value.PropWritable|value.PropConfigurable); err != nil {
				return err
			}
		}
	}
	if err := vm.installFunctionFamilies(); err != nil { // %GeneratorFunction% / %AsyncFunction% / %AsyncGeneratorFunction%
		return err
	}
	vm.publishFunctionProtos()
	if err := vm.installArrayFromAsync(); err != nil { // register Array.fromAsync's continuation host fns
		return err
	}
	// The features the VM was made without go before anything below records an entry's address or
	// arms a protector: a delete moves the entries after it and trips a watched object's latch, which
	// would leave a realm built without a feature with its fast paths off for good.
	if err := vm.removeDisabledFeatures(); err != nil {
		return err
	}
	// V8's key order moves entries too, so it comes before the same captures.
	if err := vm.orderBuiltinKeys(); err != nil {
		return err
	}
	vm.watchPromise()
	if err := vm.installPredTable(); err != nil { // capture %Array.isArray% / %Number.isInteger% for the folds
		return err
	}
	if err := vm.installPushTable(); err != nil { // capture %Array.prototype.push% + the two protos for the arr.push(x) fold
		return err
	}
	vm.captureMapReduceRefs() // pin %Array.prototype.map/reduce% + species witnesses for the map.reduce fusion
	// The for-of ENTRY guard's probe block, LAST of the intrinsic captures: it records property-entry
	// addresses on %Array.prototype% / %ArrayIteratorPrototype% and the final iterator prototype chain
	// (installIteratorHelpers reparents %ArrayIteratorPrototype% onto %Iterator.prototype%).
	if err := vm.installArrayMethodTable(); err != nil {
		return err
	}
	if err := vm.installForOfGuardTable(); err != nil {
		return err
	}
	// The builtin fold table's intrinsic refs (internal/bytecode/builtinfold.go), after every holder
	// prototype and its methods exist.
	if err := vm.installFoldTable(); err != nil {
		return err
	}
	// The native builtins' kernels, on their function cells (docs/69), where the call kernel finds them.
	if err := vm.installNativeBuiltins(); err != nil {
		return err
	}
	// The method-guard registry (internal/bytecode/methodguard.go): every fold's (holder, method)
	// identity plus the address of the holder's own entry, so OpMethodGuard can prove a receiver's
	// lookup without performing it. It also marks every holder value.ObjWatched, which must happen
	// before any script can store into one.
	if err := vm.installMethodGuardTable(); err != nil {
		return err
	}
	// The pristine-RegExp probes (regexp_fast.go): entry addresses on %RegExp.prototype% / %RegExp%,
	// recorded once both are complete.
	if err := vm.installRegExpGuardTable(); err != nil {
		return err
	}
	// Make and fill the realm's words cell: the lowered primitive-holder property IC reads its wrapper
	// prototypes, and a kernel its result layouts, which a Go caller can run before any script loads.
	// LAST, because %Symbol.prototype% / %BigInt.prototype% are built above; and here rather than only
	// in publishRealmHeader, because the main realm never goes through loadRealm.
	if err := vm.ensureRealmProtoMirror(); err != nil {
		return err
	}
	// Seal everything built above (plus anything loaded before this call — const pools, IC cells) as
	// the immortal tenured prefix, so steady-state collects stop re-marking and re-sweeping it. A
	// no-op for a second realm (installed mid-run inside a host call — see tenureBuiltins guards).
	vm.tenureBuiltins()
	return nil
}

// installWrappers sets up the Number/String/Boolean primitive wrappers: a prototype carrying
// toString/valueOf (and, for String, the character methods), the constructor, and Number's
// statics and constants. Boxed primitives (new Number(x)) and primitive auto-boxing on property
// access (object.go's primitiveMember) both resolve through these prototypes.
func (vm *VM) installWrappers() error {
	numProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.numberProto = numProto.Ref()
	// %Number.prototype% is itself a Number object with [[NumberData]] = +0 (so Number.prototype.toString()
	// is "0" and Number.prototype == 0), per spec — same for Boolean/String below.
	if err := vm.setBoxedPrimitive(numProto.Ref(), value.Number(0)); err != nil {
		return err
	}
	if err := vm.defineMethods(numProto, map[string]HostFunc{
		"toString":       numberPrototypeToStringFn,
		"toLocaleString": hostNumberToLocaleString,
		"valueOf":        numberPrototypeValueOfFn,
		"toFixed":        numberPrototypeToFixedFn,
		"toExponential":  numberPrototypeToExponentialFn,
		"toPrecision":    numberPrototypeToPrecisionFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(numProto.Ref(), map[string]int{
		"toString": 1, "toLocaleString": 0, "valueOf": 0, "toFixed": 1, "toExponential": 1, "toPrecision": 1,
	}); err != nil {
		return err
	}
	numCtor, err := vm.installCtor("Number", numProto, hostNumberCtor, map[string]HostFunc{
		"isNaN":         numberIsNaNFn,
		"isFinite":      numberIsFiniteFn,
		"isInteger":     numberIsIntegerFn,
		"isSafeInteger": numberIsSafeIntegerFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(numCtor.Ref(), map[string]int{
		"isNaN": 1, "isFinite": 1, "isInteger": 1, "isSafeInteger": 1,
	}); err != nil {
		return err
	}
	if err := vm.defineConsts(numCtor, map[string]float64{
		"MAX_VALUE":         math.MaxFloat64,
		"MIN_VALUE":         5e-324,
		"MAX_SAFE_INTEGER":  9007199254740991,
		"MIN_SAFE_INTEGER":  -9007199254740991,
		"POSITIVE_INFINITY": math.Inf(1),
		"NEGATIVE_INFINITY": math.Inf(-1),
		"NaN":               math.NaN(),
		"EPSILON":           2.220446049250313e-16,
	}); err != nil {
		return err
	}
	vm.numberCtorRef = numCtor.Ref()
	// Patch %Number% into module 0's const pool at IntrinsicNumberConst: buildConsts ran at LoadProgram,
	// before this, so the slot holds a zero placeholder. The lowered `Number(x)` fast path reads it via
	// mainConstBodyRef. Later modules (eval) already got the live ref in buildConsts.
	if slot, ok := vm.installConstSlot((*bytecode.Artifact).IntrinsicNumberConst); ok {
		vm.mem.WriteSlot(slot, value.NewFunction(numCtor.Ref()).Pair())
	}

	strProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.stringProto = strProto.Ref()
	emptyStr, err := vm.AllocString("") // %String.prototype% is a String object with [[StringData]] = ""
	if err != nil {
		return err
	}
	if err := vm.setBoxedPrimitive(strProto.Ref(), emptyStr); err != nil {
		return err
	}
	if err := vm.defineMethods(strProto, map[string]HostFunc{
		"charAt":            stringPrototypeCharAtFn,
		"charCodeAt":        stringPrototypeCharCodeAtFn,
		"codePointAt":       stringPrototypeCodePointAtFn,
		"at":                stringPrototypeAtFn,
		"indexOf":           stringPrototypeIndexOfFn,
		"lastIndexOf":       stringPrototypeLastIndexOfFn,
		"includes":          stringPrototypeIncludesFn,
		"startsWith":        stringPrototypeStartsWithFn,
		"endsWith":          stringPrototypeEndsWithFn,
		"slice":             stringPrototypeSliceFn,
		"substring":         stringPrototypeSubstringFn,
		"substr":            stringPrototypeSubstrFn,
		"concat":            stringPrototypeConcatFn,
		"repeat":            stringPrototypeRepeatFn,
		"padStart":          stringPrototypePadStartFn,
		"padEnd":            stringPrototypePadEndFn,
		"trim":              stringPrototypeTrimFn,
		"trimStart":         stringPrototypeTrimStartFn,
		"trimEnd":           stringPrototypeTrimEndFn,
		"split":             stringPrototypeSplitFn,
		"replace":           stringPrototypeReplaceFn,
		"replaceAll":        stringPrototypeReplaceAllFn,
		"match":             hostStringMatch,
		"matchAll":          hostStringMatchAll,
		"search":            hostStringSearch,
		"localeCompare":     stringPrototypeLocaleCompareFn,
		"normalize":         stringPrototypeNormalizeFn,
		"toString":          stringPrototypeToStringFn,
		"valueOf":           stringPrototypeValueOfFn,
		"toUpperCase":       stringPrototypeToUpperCaseFn,
		"toLowerCase":       stringPrototypeToLowerCaseFn,
		"toLocaleUpperCase": stringPrototypeToLocaleUpperCaseFn,
		"toLocaleLowerCase": stringPrototypeToLocaleLowerCaseFn,
		"isWellFormed":      stringPrototypeIsWellFormedFn,
		"toWellFormed":      stringPrototypeToWellFormedFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(strProto.Ref(), map[string]int{
		"charAt": 1, "charCodeAt": 1, "codePointAt": 1, "at": 1, "indexOf": 1, "lastIndexOf": 1,
		"includes": 1, "startsWith": 1, "endsWith": 1, "slice": 2, "substring": 2, "substr": 2,
		"concat": 1, "repeat": 1, "padStart": 1, "padEnd": 1, "trim": 0, "trimStart": 0, "trimEnd": 0,
		"split": 2, "replace": 2, "replaceAll": 2, "match": 1, "matchAll": 1, "search": 1, "localeCompare": 1, "normalize": 0,
		"toString": 0, "valueOf": 0, "toUpperCase": 0, "toLowerCase": 0,
		"toLocaleUpperCase": 0, "toLocaleLowerCase": 0, "isWellFormed": 0, "toWellFormed": 0,
	}); err != nil {
		return err
	}
	// Annex B B.2.2's additions — the HTML methods and the trimLeft/trimRight aliases. After the two
	// calls above: the aliases must find the finished trimStart/trimEnd function objects to share them.
	if err := vm.installAnnexBString(strProto); err != nil {
		return err
	}
	strCtor, err := vm.installCtor("String", strProto, hostStringCtor, map[string]HostFunc{
		"fromCharCode":  stringFromCharCodeFn,
		"fromCodePoint": stringFromCodePointFn,
		"raw":           stringRawFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setMethodLengths(strCtor.Ref(), map[string]int{
		"fromCharCode": 1, "fromCodePoint": 1, "raw": 1,
	}); err != nil {
		return err
	}
	vm.stringCtorRef = strCtor.Ref()
	// Patch %String% into module 0's const pool at IntrinsicStringConst, same placeholder discipline as
	// %Number% above; the lowered `String(x).length` fast path reads it via mainConstBodyRef.
	if slot, ok := vm.installConstSlot((*bytecode.Artifact).IntrinsicStringConst); ok {
		vm.mem.WriteSlot(slot, value.NewFunction(strCtor.Ref()).Pair())
	}

	boolProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.boolProto = boolProto.Ref()
	if err := vm.setBoxedPrimitive(boolProto.Ref(), value.Bool(false)); err != nil { // [[BooleanData]] = false
		return err
	}
	if err := vm.defineMethods(boolProto, map[string]HostFunc{
		"toString": booleanPrototypeToStringFn,
		"valueOf":  booleanPrototypeValueOfFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(boolProto.Ref(), map[string]int{"toString": 0, "valueOf": 0}); err != nil {
		return err
	}
	if _, err = vm.installCtor("Boolean", boolProto, hostBooleanCtor, nil); err != nil {
		return err
	}

	// %GeneratorPrototype%: every generator object inherits next/return/throw from it.
	genProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.generatorProto = genProto.Ref()
	if err := vm.defineMethods(genProto, map[string]HostFunc{
		"next":   hostGeneratorNext,
		"return": hostGeneratorReturn,
		"throw":  hostGeneratorThrow,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(genProto.Ref(), map[string]int{"next": 1, "return": 1, "throw": 1}); err != nil {
		return err
	}
	for mode, name := range [...]string{resumeNext: "next", resumeThrow: "throw", resumeReturn: "return"} {
		if fn, ok := vm.ownDataValue(genProto.Ref(), name); ok && fn.IsFunction() {
			vm.generatorMethods[mode] = fn.Ref()
		}
	}
	vm.armGenNext()

	// %ArrayIteratorPrototype%: the iterator GetIterator(array) returns inherits .next from it (for-of
	// / spread / yield* over an array). Iterating a generator uses the generator itself, not this.
	arrayIterProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.arrayIterProto = arrayIterProto.Ref()
	if err := vm.defineMethods(arrayIterProto, map[string]HostFunc{"next": arrayIteratorPrototypeNextFn}); err != nil {
		return err
	}
	// Capture the intrinsic next's IDENTITY for the lowered for-of fast step (arrayIterNextFast):
	// a patched %ArrayIteratorPrototype%.next changes the cached-next ref and the check misses.
	if nk, kerr := vm.internPropKey("next"); kerr == nil {
		if fn, found := vm.getProp(arrayIterProto.Ref(), nk); found && fn.IsFunction() {
			vm.arrayIterNextFn = fn.Ref()
		}
	}
	if err := vm.setMethodLengths(arrayIterProto.Ref(), map[string]int{"next": 0}); err != nil {
		return err
	}
	if err := vm.installForOfTable(); err != nil { // capture the for-of fast-step intrinsic refs
		return err
	}

	// %StringIteratorPrototype%: GetIterator(string) returns an iterator inheriting .next from it, so
	// `for (c of str)`, `[...str]`, destructuring and `yield*` iterate a string by CODE POINT.
	stringIterProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.stringIterProto = stringIterProto.Ref()
	if err := vm.defineMethods(stringIterProto, map[string]HostFunc{"next": stringIteratorPrototypeNextFn}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(stringIterProto.Ref(), map[string]int{"next": 0}); err != nil {
		return err
	}

	// %RegExpStringIteratorPrototype%: the iterator String.prototype.matchAll / RegExp.prototype[@@matchAll]
	// returns inherits .next from it. @@iterator (self) + @@toStringTag are wired in installSymbol.
	reStrIterProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.regexpStringIterProto = reStrIterProto.Ref()
	if err := vm.defineMethods(reStrIterProto, map[string]HostFunc{"next": regExpStringIteratorNext}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(reStrIterProto.Ref(), map[string]int{"next": 0}); err != nil {
		return err
	}

	// %AsyncIteratorPrototype%: the shared root of async iterators (async generators, the Async-from-Sync
	// adapter, async iterator helpers). It carries the @@asyncIterator self-method (wired in installSymbol);
	// async-iterator prototypes inherit from it (NOT directly from Object.prototype). Distinct from
	// Object.prototype so poisoning AsyncIteratorPrototype does not affect ordinary objects.
	asyncIteratorProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.asyncIteratorProto = asyncIteratorProto.Ref()

	// %AsyncGeneratorPrototype%: an async generator object inherits next/return/throw (each returns a
	// Promise) from it; it in turn inherits @@asyncIterator from %AsyncIteratorPrototype%.
	asyncGenProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.asyncGenProto = asyncGenProto.Ref()
	vm.writeU32(vm.asyncGenProto, value.ObjProtoOff, vm.asyncIteratorProto)
	vm.shapeDemote(vm.asyncGenProto)
	if err := vm.defineMethods(asyncGenProto, map[string]HostFunc{
		"next":   hostAsyncGenNext,
		"return": hostAsyncGenReturn,
		"throw":  hostAsyncGenThrow,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(asyncGenProto.Ref(), map[string]int{"next": 1, "return": 1, "throw": 1}); err != nil {
		return err
	}

	// globalThis: a live reference to the global object (so `globalThis.X` and
	// `hasOwnProperty.call(globalThis, "X")` see every global, including ones bound later).
	gref, err := vm.ensureGlobals()
	if err != nil {
		return err
	}
	// The global object inherits from Object.prototype (so `globalThis.hasOwnProperty`, `this.toString`,
	// … resolve). globalObj is allocated at load — before Object.prototype exists — so its [[Prototype]]
	// was left null; relink it now that vm.objectProto is built. (The global lexical record stays null.)
	vm.writeU32(vm.globalObj, value.ObjProtoOff, vm.objectProto)
	vm.shapeDemote(vm.globalObj)
	if err := vm.DefineGlobal("globalThis", value.NewObject(gref)); err != nil {
		return err
	}

	// Symbol (+ well-known symbols) and the @@iterator wiring — after the array/generator prototypes.
	if err := vm.installSymbol(); err != nil {
		return err
	}
	// The shared targets of the per-instance built-in functions (boundhost.go): before Promise, Proxy and
	// Intl, whose finally thunks, revoke functions and bound formats are bound over them.
	if err := vm.installBoundHosts(); err != nil {
		return err
	}
	// Promise (+ async/await driving). After Symbol so its prototype can carry well-known methods later.
	if err := vm.installPromise(); err != nil {
		return err
	}
	if err := vm.installBigInt(); err != nil {
		return err
	}
	// Map and Set — after Symbol (they use @@iterator and @@toStringTag).
	if err := vm.installMapSet(); err != nil {
		return err
	}
	// WeakMap and WeakSet — reuse the Map/Set hash table; after installMapSet for its shared helpers.
	if err := vm.installWeakMapSet(); err != nil {
		return err
	}
	if err := vm.installWeakRefFinReg(); err != nil {
		return err
	}
	// ArrayBuffer + the 11 TypedArray views — after Symbol (@@iterator/@@species/@@toStringTag) and the
	// array iterator prototype, whose values/keys/entries the typed-array prototype reuses.
	if err := vm.installTypedArrays(); err != nil {
		return err
	}
	// DataView — after ArrayBuffer (it views the same buffer cell + shares the element codec).
	if err := vm.installDataView(); err != nil {
		return err
	}
	// Atomics — after the typed arrays it operates over.
	if err := vm.installAtomics(); err != nil {
		return err
	}
	if err := vm.installDate(); err != nil {
		return err
	}
	if err := vm.installRegExp(); err != nil {
		return err
	}
	// Temporal — after Date (shares the proleptic-Gregorian Go-time calendar math) and BigInt
	// (Instant.epochNanoseconds crosses the BigInt boundary).
	if err := vm.installTemporal(); err != nil {
		return err
	}
	// DisposableStack / AsyncDisposableStack — after Symbol (@@dispose/@@asyncDispose), SuppressedError
	// (disposal-error chaining), and Promise (the async stack's disposeAsync drives a promise).
	if err := vm.installDisposableStacks(); err != nil {
		return err
	}
	// Iterator + %Iterator.prototype% helpers — last, so every built-in iterator prototype
	// (array/string/map/set/regexp-string/generator) already exists to reparent onto the shared root.
	return vm.installIteratorHelpers()
}

// installMath builds the Math namespace object (a plain object, not a constructor) and binds it
// as the global `Math`: the unary functions, the variadic/binary ones, and the constants.
func (vm *VM) installMath() error {
	for i := range 2 {
		vm.mem.WriteUint64(mem.HdrMathRandom+mem.Ref(8*i), rand.Uint64()|1)
	}
	mathObj, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(mathObj, map[string]HostFunc{
		"abs": mathAbsFn, "floor": mathFloorFn, "ceil": mathCeilFn,
		"round": mathRoundFn, "trunc": mathTruncFn, "sign": mathSignFn,
		"sqrt": mathSqrtFn, "cbrt": mathCbrtFn, "exp": mathExpFn,
		"log": mathLogFn, "log2": mathLog2Fn, "log10": mathLog10Fn,
		"sin": mathSinFn, "cos": mathCosFn, "tan": mathTanFn,
		"asin": mathAsinFn, "acos": mathAcosFn, "atan": mathAtanFn,
		"sinh": mathSinhFn, "cosh": mathCoshFn, "tanh": mathTanhFn,
		"asinh": mathAsinhFn, "acosh": mathAcoshFn, "atanh": mathAtanhFn,
		"expm1": mathExpm1Fn, "log1p": mathLog1pFn,
		"fround": mathFroundFn,
		"clz32":  mathClz32Fn, "imul": mathImulFn, "random": mathRandomFn,
		"sumPrecise": hostMathSumPrecise,
		"max":        mathMaxFn, "min": mathMinFn, "pow": mathPowFn,
		"atan2": mathAtan2Fn, "hypot": mathHypotFn,
		"f16round": mathF16roundFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(mathObj.Ref(), map[string]int{
		"abs": 1, "floor": 1, "ceil": 1, "round": 1, "trunc": 1, "sign": 1, "sqrt": 1, "cbrt": 1,
		"exp": 1, "log": 1, "log2": 1, "log10": 1, "sin": 1, "cos": 1, "tan": 1, "asin": 1, "acos": 1,
		"atan": 1, "sinh": 1, "cosh": 1, "tanh": 1, "asinh": 1, "acosh": 1, "atanh": 1, "expm1": 1,
		"log1p": 1, "fround": 1, "clz32": 1, "imul": 2, "random": 0, "sumPrecise": 1,
		"max": 2, "min": 2, "pow": 2, "atan2": 2, "hypot": 2, "f16round": 1,
	}); err != nil {
		return err
	}
	if err := vm.defineConsts(mathObj, map[string]float64{
		"PI": math.Pi, "E": math.E, "LN2": math.Ln2, "LN10": math.Log(10),
		"LOG2E": math.Log2E, "LOG10E": math.Log10E, "SQRT2": math.Sqrt2, "SQRT1_2": 1 / math.Sqrt2,
	}); err != nil {
		return err
	}
	if err := vm.setToStringTag(mathObj.Ref(), "Math"); err != nil {
		return err
	}
	// Capture the 5 IEEE-exact unary method refs for the `Math.<m>(x)` fold and patch module 0's
	// intrinsic table cell (born zeroed at buildConsts, before this). The fold's guard ref-compares the
	// resolved method against these; a zero (unpatched / eval module already patched) simply never matches.
	mathNames := [value.MathTableSlots]string{
		value.MathFloorID: "floor", value.MathCeilID: "ceil", value.MathTruncID: "trunc",
		value.MathAbsID: "abs", value.MathSqrtID: "sqrt",
		value.MathMaxID: "max", value.MathMinID: "min", value.MathRoundID: "round",
		value.MathImulID: "imul", value.MathPowID: "pow",
	}
	for id, name := range mathNames {
		mv, gerr := vm.getMember(mathObj.Ref(), name)
		if gerr != nil {
			return gerr
		}
		if mv.IsFunction() {
			vm.mathMethodRefs[id] = mv.Ref()
		}
	}
	if cellRef := vm.installTableCell((*bytecode.Artifact).IntrinsicMathTableConst); cellRef != 0 {
		for id := 0; id < value.MathTableSlots; id++ {
			vm.mem.WriteU32(cellRef, id*4, vm.mathMethodRefs[id])
		}
	}
	return vm.DefineGlobal("Math", mathObj)
}

// installPredTable captures the %Array.isArray% and %Number.isInteger% intrinsic refs (after the Array
// and Number ctors are built) and patches module 0's IntrinsicPredTableConst cell (born zeroed at
// buildConsts). The `Array.isArray(x)` / `Number.isInteger(x)` folds ref-compare the resolved method
// against these; a zero (unpatched / eval module already patched) simply never matches. Mirrors how
// installMath patches the Math table.
func (vm *VM) installPredTable() error {
	sources := [value.PredTableSlots]struct{ ns, method string }{
		value.PredIsArrayID:   {"Array", "isArray"},
		value.PredIsIntegerID: {"Number", "isInteger"},
		value.PredIsFiniteID:  {"Number", "isFinite"},
		value.PredIsNaNID:     {"Number", "isNaN"},
	}
	for id, s := range sources {
		nsv, gerr := vm.readGlobalResolved(s.ns)
		if gerr != nil {
			return gerr
		}
		mv, merr := vm.getMember(nsv.Ref(), s.method)
		if merr != nil {
			return merr
		}
		if mv.IsFunction() {
			vm.predMethodRefs[id] = mv.Ref()
		}
	}
	if cellRef := vm.installTableCell((*bytecode.Artifact).IntrinsicPredTableConst); cellRef != 0 {
		for id := 0; id < value.PredTableSlots; id++ {
			vm.mem.WriteU32(cellRef, id*4, vm.predMethodRefs[id])
		}
	}
	return nil
}

// installPushTable captures the intrinsic refs the `arr.push(x)` and `s.charCodeAt(i)` folds ref-compare
// against — %Array.prototype.push% (push's guarded fn identity), %Array.prototype% (the receiver's
// expected [[Prototype]]), %Object.prototype% (Array.prototype's parent, whose ObjHasIndexedEntry bit is
// push's inherited-index protector), and %String.prototype.charCodeAt% (charCodeAt's guarded fn identity,
// slot 3 sharing this one pinned table cell) — and patches module 0's IntrinsicPushTableConst cell (born
// zeroed at buildConsts). A zero slot (unpatched / eval module already patched) simply never matches → the
// safe real call. Mirrors installPredTable; runs after the Array/Object/String prototypes and their methods
// are all built.
func (vm *VM) installPushTable() error {
	pushV, gerr := vm.getMember(vm.arrayProto, "push")
	if gerr != nil {
		return gerr
	}
	if pushV.IsFunction() {
		vm.pushMethodRefs[value.PushMethodID] = pushV.Ref()
	}
	vm.pushMethodRefs[value.PushArrayProtoID] = vm.arrayProto
	vm.pushMethodRefs[value.PushObjectProtoID] = vm.objectProto
	// Slot 3 (an unrelated intrinsic sharing this one pinned table cell): %String.prototype.charCodeAt%,
	// the `s.charCodeAt(i)` fold's guarded fn identity.
	if ccV, ccErr := vm.getMember(vm.stringProto, "charCodeAt"); ccErr == nil && ccV.IsFunction() {
		vm.pushMethodRefs[value.CharCodeAtMethodID] = ccV.Ref()
	}
	if apV, apErr := vm.getMember(vm.funcProto, "apply"); apErr == nil && apV.IsFunction() {
		vm.pushMethodRefs[value.ApplyMethodID] = apV.Ref()
	}
	// %Array%, read before any user code can have replaced Array.prototype.constructor.
	if acV, acErr := vm.getMember(vm.arrayProto, "constructor"); acErr == nil && acV.IsFunction() {
		vm.pushMethodRefs[value.ArrayCtorID] = acV.Ref()
	}
	if cellRef := vm.installTableCell((*bytecode.Artifact).IntrinsicPushTableConst); cellRef != 0 {
		for id := 0; id < value.PushTableSlots; id++ {
			vm.mem.WriteU32(cellRef, id*4, vm.pushMethodRefs[id])
		}
	}
	return nil
}

// installForOfTable captures the intrinsic refs the for-of dense-array-iterator fast step
// ref-compares/probes against: %ArrayIteratorPrototype%.next (== arrayIterNextFn) and the interned
// refs of the three private key strings newArrayIterator installs (array/index/kind, in that order).
// It patches module 0's IntrinsicForOfTableConst cell (born zeroed at buildConsts); a zero slot
// never matches, so the safe SvcIterNextCached fallback runs.
func (vm *VM) installForOfTable() error {
	vm.forOfMethodRefs[value.ForOfNextFnID] = vm.arrayIterNextFn
	akRef, err := vm.internPropKey(arrayIterArrayKey)
	if err != nil {
		return err
	}
	ikRef, err := vm.internPropKey(arrayIterIndexKey)
	if err != nil {
		return err
	}
	kkRef, err := vm.internPropKey(arrayIterKindKey)
	if err != nil {
		return err
	}
	vm.forOfMethodRefs[value.ForOfArrayKeyID] = akRef
	vm.forOfMethodRefs[value.ForOfIndexKeyID] = ikRef
	vm.forOfMethodRefs[value.ForOfKindKeyID] = kkRef
	for i, k := range []uint32{akRef, ikRef, kkRef} {
		vm.mem.WriteUint32(mem.HdrArrayIterKeys+mem.Ref(4*i), k)
	}
	for i, name := range []string{stringIterStringKey, stringIterIndexKey} {
		k, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		vm.mem.WriteUint32(mem.HdrStringIterKeys+mem.Ref(4*i), k)
	}
	rk, err := vm.internPropKey(rawJSONKey)
	if err != nil {
		return err
	}
	vm.mem.WriteUint32(mem.HdrRawJSONKey, rk)
	for i, isMap := range []bool{true, false} {
		keys := vm.collIterKeysOf(isMap)
		if keys == nil {
			return mem.ErrOutOfMemory
		}
		for j, k := range []uint32{keys.target, keys.index, keys.kind} {
			vm.mem.WriteUint32(mem.HdrCollIterKeys+mem.Ref(12*i+4*j), k)
		}
	}
	return vm.publishForOfTable()
}

// installForOfGuardTable fills slots 4..12 of the for-of intrinsic table — everything the LOWERED
// for-of ENTRY guard (lowerForOfFastGuard) compares against when it reproduces
// vm.forOfArrayFastEligible inline instead of exiting to SvcForOfArrayFast. Runs LAST in
// InstallBuiltins, after every other intrinsic capture: installIteratorHelpers has by then reparented
// %ArrayIteratorPrototype% onto %Iterator.prototype%, so the recorded chain is the final one.
//
// The two PROBE words are `cellRef + entryOff` — a property entry's address folded into one word so
// the inline chain reads its name/flags/value at constant displacements. Recording an address is
// sound for the same reason intrinsicDataEntryIs's memo is: the chain re-reads the name, the flags
// and the value at that address on every entry and misses to the service on any mismatch, and the
// entry storage never leaves stale bytes behind (deleteProp's shift zeroes the vacated tail slot;
// compactEntries zeroes every slot up to the old cursor), so a moved/deleted/redefined entry can
// only make the probe MISS. The objects themselves are immortal and mem cells never move.
//
// ALL-OR-NOTHING. If any piece is missing the whole block is written ZERO, because the inline
// chain proves the block live by testing ONE word (ForOfAPIterProbeID) before dereferencing the
// others. Half a block would let a zero proto ref through that test and be dereferenced.
func (vm *VM) installForOfGuardTable() error {
	for _, o := range []uint32{vm.arrayProto, vm.arrayIterProto} { // their entries are latch-watched
		if o != 0 {
			vm.writeU32(o, value.ObjFlagsOff, vm.readU32(o, value.ObjFlagsOff)|value.ObjWatched)
			vm.shapeDemote(o)
		}
	}
	nextKey := vm.nextKeyRef()
	probe := func(objRef, keyRef uint32) uint32 {
		if objRef == 0 || keyRef == 0 {
			return 0
		}
		cell, off, flags, found := vm.ownEntry(objRef, keyRef)
		if !found || flags&(value.PropAccessor|value.PropPrivate|value.PropDeleted) != 0 {
			return 0
		}
		return cell + uint32(off)
	}
	g := map[int]uint32{
		value.ForOfArrayProtoID:     vm.arrayProto,
		value.ForOfArrayIterProtoID: vm.arrayIterProto,
		value.ForOfIteratorProtoID:  vm.iteratorProto,
		value.ForOfObjectProtoID:    vm.objectProto,
		value.ForOfValuesFnID:       vm.arrayValuesFn.Ref(),
		value.ForOfSymIterKeyID:     vm.symIterator,
		value.ForOfNextKeyID:        nextKey,
		value.ForOfAPIterProbeID:    probe(vm.arrayProto, vm.symIterator),
		value.ForOfIterNextProbeID:  probe(vm.arrayIterProto, nextKey),
	}
	armed := vm.arrayIterNextFn != 0
	for _, v := range g {
		if v == 0 {
			armed = false
		}
	}
	for id, v := range g {
		if !armed {
			v = 0
		}
		vm.forOfMethodRefs[id] = v
	}
	vm.installForOfMapBlock()
	vm.installForOfSetBlock()
	vm.installIterStepBlock()
	// The realm's latch anchors, so a write from ANY realm to these prototypes latches (forof_latch.go).
	// This also re-asserts the mirrors of latches set before this realm's prototypes existed — by
	// another realm, or before %ArrayIteratorPrototype% / the Map block existed in this one.
	vm.addForOfAnchor()
	return vm.publishForOfTable()
}

// publishForOfTable copies vm.forOfMethodRefs into module 0's IntrinsicForOfTableConst cell (born
// zeroed at buildConsts; a module loaded after builtins — eval — reads the live values there
// directly). Shared by installForOfTable and installForOfGuardTable.
func (vm *VM) publishForOfTable() error {
	vm.bumpForOfEpoch() // a realm's install rewrites the identities a cached for-of proof was made against
	cellRef := vm.installTableCell((*bytecode.Artifact).IntrinsicForOfTableConst)
	if cellRef == 0 {
		return nil
	}
	for id := 0; id < value.ForOfTableSlots; id++ {
		vm.mem.WriteU32(cellRef, id*4, vm.forOfMethodRefs[id])
	}
	return nil
}

// pushChainClean reports whether objRef's prototype chain is EXACTLY the pristine array chain
// [arr → Array.prototype → Object.prototype → null] with NO inherited indexed property anywhere — the
// condition under which `arr.push` appends at index `length` without any inherited setter / non-writable
// index / data-shadow intervening (setArrayElem's OrdinarySet proto walk would otherwise be observable).
// It mirrors the lowered fold's guard 7 term-for-term: the receiver's [[Prototype]] is %Array.prototype%,
// Array.prototype carries no dense indexed elements (ElemLength 0 — every index property on an array bumps
// it), Array.prototype's parent is %Object.prototype%, Object.prototype's parent is null, and
// Object.prototype has never gained a named indexed entry (its ObjHasIndexedEntry bit is clear). Any
// deviation — a reassigned proto, an index on either proto — returns false so the fold defers to the real
// hostArrayPush (which honours the inherited property via protoChainIndexed).
func (vm *VM) pushChainClean(objRef uint32) bool {
	arrayProto := vm.pushMethodRefs[value.PushArrayProtoID]
	objectProto := vm.pushMethodRefs[value.PushObjectProtoID]
	if vm.readU32(objRef, value.ObjProtoOff) != arrayProto {
		return false
	}
	apInternal := vm.objInternal(arrayProto)
	if apInternal == 0 || vm.readU32(apInternal, value.ElemLengthOff) != 0 {
		return false // Array.prototype itself carries a dense indexed element (or isn't a dense array)
	}
	if vm.readU32(arrayProto, value.ObjProtoOff) != objectProto {
		return false
	}
	if vm.readU32(objectProto, value.ObjProtoOff) != 0 {
		return false
	}
	return vm.readU32(objectProto, value.ObjFlagsOff)&value.ObjHasIndexedEntry == 0
}

// arrayPushFold backs the `arr.push(x)` fold: the OpArrayPush handler and the semantics the native
// lowering inlines, over the call frame [this, fn, x]. When fn is still %Array.prototype.push%,
// `this` is a dense array with a growth-free slot, an extensible object with a writable length, a
// hole at slot[length] and a pristine prototype chain, the call appends x and returns the new
// length. Any guard miss runs the real fn(x) with this=arr. The store goes through setElemAt
// (mem.Barrier), so a ref into a tenured array is sound here.
func (vm *VM) arrayPushFold(this, fn, x value.Value) (value.Value, error) {
	if vm.pushMethodRefs[value.PushMethodID] != 0 && fn.IsFunction() && fn.Ref() == vm.pushMethodRefs[value.PushMethodID] && this.IsObject() {
		objRef := this.Ref()
		internal := vm.objInternal(objRef)
		if internal != 0 && vm.mem.Cell(mem.Ref(internal)).Tag == value.TagElements {
			length := vm.readU32(internal, value.ElemLengthOff)
			capn := vm.readU32(internal, value.ElemCapOff)
			if length < capn &&
				vm.readU32(objRef, value.ObjFlagsOff)&value.ObjNonExtensible == 0 &&
				vm.readU32(internal, value.ElemFlagsOff)&value.ArrayLengthNonWritable == 0 &&
				vm.rawSlot(internal, length).IsMissing() &&
				vm.pushChainClean(objRef) {
				vm.setElemAt(internal, length, x)           // barrier-safe raw slot store
				vm.growElemLength(internal, length+1, true) // setElemAt above wrote slot length == old
				return value.Number(float64(length + 1)), nil
			}
		}
	}
	return vm.call1(fn, this, x)
}

// strCharCodeAtFold backs the `s.charCodeAt(i)` fold over the call frame [this, fn, i]. When fn is
// still %String.prototype.charCodeAt%, `this` is a KindString whose flat cell is all-ASCII
// (StrAsciiYes, armed lazily by stringAsciiState or hostStringCharCodeAt) and `i` is a canonical
// u32 Number, the call loads content[i] as a byte (NaN when out of range). Any guard miss runs the
// real fn(i) with this=s.
func (vm *VM) strCharCodeAtFold(this, fn, x value.Value) (value.Value, error) {
	if vm.pushMethodRefs[value.CharCodeAtMethodID] != 0 && fn.IsFunction() &&
		fn.Ref() == vm.pushMethodRefs[value.CharCodeAtMethodID] && this.IsString() && x.IsNumber() {
		if flat, err := vm.flattenStr(this.Ref()); err == nil && vm.stringAsciiState(flat) == value.StrAsciiYes {
			f := x.Number()
			if u := uint32(f); float64(u) == f { // canonical non-negative integer index (rejects neg/frac/≥2³²/NaN)
				if u < vm.readU32(flat, 0) { // flat byte-len == UTF-16 unit-len for ASCII
					return value.Number(float64(vm.mem.Body(flat)[mem.StringHeaderSize+int(u)])), nil
				}
				return value.Number(math.NaN()), nil // in-range guard fails → NaN, exactly hostStringCharCodeAt
			}
		}
	}
	return vm.call1(fn, this, x)
}

// mathUnaryFns maps a method id (value.Math*ID) to the Go math function the fold's fast path uses —
// each the exact IEEE-754 equivalent of the corresponding SSE op (roundsd modes / andpd / sqrtsd).
var mathUnaryFns = [value.MathTableSlots]func(float64) float64{
	value.MathFloorID: math.Floor, value.MathCeilID: math.Ceil, value.MathTruncID: math.Trunc,
	value.MathAbsID: math.Abs, value.MathSqrtID: math.Sqrt, value.MathRoundID: jsRound,
}

// mathUnary backs the `Math.<m>(x)` fold over the call frame [this, fn, x]. When fn is still the
// intrinsic %Math.<m>% and x is a Number, the call equals the inline SSE op. Otherwise it runs the
// real fn(x) with this=Math, which coerces a non-Number x via ToNumber.
func (vm *VM) mathUnary(this, fn, x value.Value, methodID int) (value.Value, error) {
	if vm.mathMethodRefs[methodID] != 0 && fn.IsFunction() && fn.Ref() == vm.mathMethodRefs[methodID] && x.IsNumber() {
		return value.Number(mathUnaryFns[methodID](x.Number())), nil
	}
	return vm.call1(fn, this, x)
}

// predUnary backs the `Array.isArray(x)` / `Number.isInteger(x)` folds over the call frame
// [this, fn, x]. When fn is still the intrinsic the call equals the inline predicate, else it runs
// the real fn(x) with this=namespace. A proxy x runs the real Array.isArray too: its IsArray can
// throw (a revoked proxy), and the throw shows Array.isArray's frame, as the call's does. predID is
// value.PredIsArrayID or value.PredIsIntegerID.
func (vm *VM) predUnary(this, fn, x value.Value, predID int) (value.Value, error) {
	if vm.predMethodRefs[predID] != 0 && fn.IsFunction() && fn.Ref() == vm.predMethodRefs[predID] {
		switch predID {
		case value.PredIsArrayID:
			if x.IsObjectLike() {
				if _, _, proxy := vm.proxyParts(x.Ref()); proxy {
					return vm.call1(fn, this, x)
				}
			}
			ok, err := vm.isArray(x)
			if err != nil {
				return value.Undefined, err
			}
			return value.Bool(ok), nil
		case value.PredIsIntegerID:
			if !x.IsNumber() {
				return value.False, nil
			}
			f := x.Number()
			return value.Bool(!math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f), nil
		case value.PredIsFiniteID:
			return value.Bool(x.IsNumber() && !math.IsNaN(x.Number()) && !math.IsInf(x.Number(), 0)), nil
		case value.PredIsNaNID:
			return value.Bool(x.IsNumber() && math.IsNaN(x.Number())), nil
		}
	}
	return vm.call1(fn, this, x)
}

// mathBinary backs the `Math.max(a,b)` / `Math.min(a,b)` folds over the call frame [this, fn, a, b].
// When fn is still the intrinsic and both args are Numbers, the call is the spec-exact float
// max/min. Go's math.Max/math.Min resolve the +-Inf case before NaN (math.Max(+Inf, NaN) == +Inf,
// JS wants NaN), so NaN is checked first; past that they match the JS +-0 handling. Otherwise it
// runs the real fn(a,b) with this=Math. methodID is value.MathMaxID or value.MathMinID.
func (vm *VM) mathBinary(this, fn, a, b value.Value, methodID int) (value.Value, error) {
	if vm.mathMethodRefs[methodID] != 0 && fn.IsFunction() && fn.Ref() == vm.mathMethodRefs[methodID] && a.IsNumber() && b.IsNumber() {
		af, bf := a.Number(), b.Number()
		if math.IsNaN(af) || math.IsNaN(bf) {
			return value.Number(math.NaN()), nil // JS: either arg NaN → NaN (math.Max/Min would not)
		}
		if methodID == value.MathMaxID {
			return value.Number(math.Max(af, bf)), nil
		}
		return value.Number(math.Min(af, bf)), nil
	}
	return vm.call2(fn, this, a, b)
}

// defineConsts binds each name, in sorted order, to a numeric data property of obj. Built-in numeric constants
// (Number.MAX_VALUE, Math.PI, …) are non-writable, non-enumerable, non-configurable per spec — so a
// strict-mode assignment to one throws a TypeError (and getOwnPropertyDescriptor reports them right).
func (vm *VM) defineConsts(obj value.Value, consts map[string]float64) error {
	for _, name := range slices.Sorted(maps.Keys(consts)) {
		k, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		if err := vm.defineOwnProp(obj.Ref(), k, value.Number(consts[name]), 0); err != nil {
			return err
		}
	}
	return nil
}

// defineGlobalFuncs binds each host function as a global.
func (vm *VM) defineGlobalFuncs(fns map[string]HostFunc) error {
	for name, fn := range fns {
		fv, err := vm.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(fv.Ref(), name); err != nil {
			return err
		}
		vm.markNonConstructor(fv) // global functions (parseInt, isNaN, …) are not constructors
		if name == "eval" {
			vm.evalFnRef = fv.Ref() // the %eval% intrinsic identity OpDirectEval checks
		}
		if err := vm.DefineGlobal(name, fv); err != nil {
			return err
		}
	}
	return nil
}

// installError builds an error constructor's prototype (with .name and an empty .message own
// property, inheriting parentProto or Object.prototype), the constructor, and records the
// prototype in errProtos so the engine can throw instances of this kind. Returns the proto ref.
func (vm *VM) installError(name string, parentProto uint32, displayName string) (uint32, error) {
	kind := name
	return vm.installErrorCtor(name, parentProto, displayName, func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return vm.errorCtorBody(kind, this, args, vm.skipThrough(vm.hostNewTarget))
	})
}

// installErrorCtor is installError parameterized by the [[Construct]] behavior, so SuppressedError
// (and any future error subtype with a non-standard constructor) can reuse the prototype/name/message
// scaffolding while supplying its own ctor.
func (vm *VM) installErrorCtor(name string, parentProto uint32, displayName string, ctor HostFunc) (uint32, error) {
	proto, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	if parentProto != 0 {
		vm.writeU32(proto.Ref(), value.ObjProtoOff, parentProto) // subtype.prototype inherits Error.prototype
		vm.shapeDemote(proto.Ref())
	}
	nameV, err := vm.AllocString(displayName)
	if err != nil {
		return 0, err
	}
	empty, err := vm.AllocString("")
	if err != nil {
		return 0, err
	}
	// Error.prototype.name / .message are { writable, enumerable:false, configurable } data properties.
	nameKey, err := vm.internPropKey("name")
	if err != nil {
		return 0, err
	}
	if err := vm.defineOwnProp(proto.Ref(), nameKey, nameV, value.PropWritable|value.PropConfigurable); err != nil {
		return 0, err
	}
	msgKey, err := vm.internPropKey("message")
	if err != nil {
		return 0, err
	}
	if err := vm.defineOwnProp(proto.Ref(), msgKey, empty, value.PropWritable|value.PropConfigurable); err != nil {
		return 0, err
	}
	if _, err := vm.installCtor(name, proto, ctor, nil); err != nil {
		return 0, err
	}
	vm.errProtos[name] = proto.Ref()
	return proto.Ref(), nil
}

// newError builds an Error-family instance of the given kind ("TypeError", "ReferenceError", …)
// with message msg. With builtins installed it is a real object whose [[Prototype]] is the
// kind's prototype (so .name is inherited and `e instanceof TypeError` holds); otherwise it
// falls back to the "Kind: msg" message string. Its message is non-enumerable, as the constructor's.
func (vm *VM) newError(kind, msg string) (value.Value, error) {
	if proto, ok := vm.errProtos[kind]; ok && proto != 0 {
		obj, err := vm.newObject()
		if err != nil {
			return value.Undefined, err
		}
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
		if err := vm.markErrorData(obj); err != nil {
			return value.Undefined, err
		}
		msgV, err := vm.AllocString(msg)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(obj.Ref(), vm.mustKey("message"), msgV, value.PropWritable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
		return obj, nil
	}
	return vm.AllocString(kind + ": " + msg)
}

// hasOwnProp reports whether objRef has an own property named name (an array index/length, or a
// named entry — not inherited).
// hasProperty is the `in` operator's test: name is an own-or-inherited property of objRef. It walks
// the prototype chain calling hasOwnProp (which already covers array length/indices and named entries).
func (vm *VM) hasProperty(objRef uint32, name string) bool {
	for o := objRef; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if vm.hasOwnProp(o, name) {
			return true
		}
	}
	return false
}

// hasPropertyLazyRef is hasProperty for an already-interned string key (the global read/write hot
// path): a plain-object level compares entry refs directly; a level with exotic own properties
// (array/typed-array/boxed-string index or length) materializes the name once and defers to
// hasOwnProp. Same semantics as hasProperty — no proxy divert (that is hasPropertyRef).
func (vm *VM) hasPropertyLazyRef(objRef, keyRef uint32) bool {
	name := ""
	for o := objRef; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if vm.hasOwnLazyRef(o, keyRef, &name) {
			return true
		}
	}
	return false
}

// hasOwnLazyRef is one level of hasPropertyLazyRef's walk: whether objRef has the own property
// keyRef, *name the key's string once a level with exotic own properties needed it.
func (vm *VM) hasOwnLazyRef(objRef, keyRef uint32, name *string) bool {
	exotic := vm.arrayElements(objRef) != 0 || vm.arrayDict(objRef) != 0 || vm.typedArrayParts(objRef) != 0
	if !exotic {
		if prim, ok := vm.boxedPrimitive(objRef); ok && prim.IsString() {
			exotic = true
		}
	}
	if exotic {
		if *name == "" {
			*name = vm.mem.ReadString(keyRef)
		}
		return vm.hasOwnProp(objRef, *name)
	}
	_, _, _, found := vm.ownEntry(objRef, keyRef)
	return found
}

// globalHasRef is HasBinding on the global object's Environment Record, HasProperty(objRef, keyRef):
// hasPropertyLazyRef's walk up to a proxy in the prototype chain (an intercepted object is one), whose
// has trap answers for it and the rest of the chain.
func (vm *VM) globalHasRef(objRef, keyRef uint32) (bool, error) {
	name := ""
	for o := objRef; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if vm.hasOwnLazyRef(o, keyRef, &name) {
			return true, nil
		}
		if t, h, ok := vm.proxyParts(o); ok {
			return vm.proxyHas(t, h, keyRef)
		}
	}
	return false, nil
}

// hasOwnProperty is the abstract operation HasOwnProperty(O, P) = ? O.[[GetOwnProperty]](P) is not
// undefined — the form with an error channel, so a Proxy answers through its getOwnPropertyDescriptor
// trap (and a REVOKED proxy throws) instead of being scanned for own entries it never has. hasOwnProp
// below is the trap-blind fast form; use this one wherever the receiver can be arbitrary.
func (vm *VM) hasOwnProperty(objRef, keyRef uint32) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		desc, err := vm.proxyGetOwnProperty(t, h, keyRef)
		if err != nil {
			return false, err
		}
		return desc != value.Undefined, nil
	}
	if vm.isSymbolKey(keyRef) {
		_, _, _, found := vm.ownEntry(objRef, keyRef)
		return found, nil
	}
	if vm.internedKey(keyRef) {
		return vm.hasOwnPropRef(objRef, keyRef, vm.keyIndexName(keyRef)), nil
	}
	return vm.hasOwnProp(objRef, vm.mem.ReadString(keyRef)), nil
}

func (vm *VM) hasOwnProp(objRef uint32, name string) bool { return vm.hasOwnPropRef(objRef, 0, name) }

// hasOwnPropRef is hasOwnProp for a caller that has the key's interned ref (0: none): the entry
// lookup uses it, and name answers only the index and length cases.
func (vm *VM) hasOwnPropRef(objRef, keyRef uint32, name string) bool {
	if elems := vm.arrayElements(objRef); elems != 0 {
		if name == "length" {
			return true
		}
		if idx, ok := canonicalIndexString(name); ok {
			if idx >= vm.readU32(elems, value.ElemLengthOff) {
				return false
			}
			if idx < vm.readU32(elems, value.ElemCapOff) && !vm.rawSlot(elems, idx).IsMissing() {
				return true // own dense element present
			}
			// a hole within cap (possibly an index evicted to a named accessor), or the sparse tail
			// [cap, length): fall through to the named-entry scan below
		}
	} else if dict := vm.arrayDict(objRef); dict != 0 { // sparse (dictionary) array
		if name == "length" {
			return true
		}
		if idx, ok := canonicalIndexString(name); ok && vm.dictHas(dict, idx) {
			return true // own present index; an absent index may be an evicted accessor (named scan below)
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if idx, ok := canonicalIndexString(name); ok {
			return !vm.taDetached(ta) && idx < vm.taLength(ta)
		}
		if _, ok := canonicalNumericIndex(name); ok {
			return false // a numeric non-index is not an own property of a typed array
		}
	}
	if prim, ok := vm.boxedPrimitive(objRef); ok && prim.IsString() { // String wrapper: indexed chars + length
		if name == "length" {
			return true
		}
		if idx, ok := canonicalIndexString(name); ok {
			if _, inRange := wtf8.UnitAt(vm.strViewBE(prim.Ref()), int(idx)); inRange {
				return true // an in-range char index; an out-of-range index may still be an own named property below
			}
		}
	}
	if keyRef == 0 {
		var err error
		if keyRef, err = vm.internPropKey(name); err != nil {
			return false
		}
	}
	// ownEntry (not a raw forEachEntry scan) so a lazy function's deferred tail materializes first.
	_, _, _, found := vm.ownEntry(objRef, keyRef)
	return found
}

// ── host implementations ─────────────────────────────────────────────────────────

func hostNoop(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, nil
}

// hostObjectCtor: `new Object()` yields the fresh object (this); `Object()` yields a new object.
func hostObjectCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	// Object([value]) step 1: if NewTarget is neither undefined nor Object itself (a subclass), ignore
	// `value` and return OrdinaryCreateFromConstructor(NewTarget, %Object.prototype%) — the allocated
	// `this` already has NewTarget.prototype, so return it.
	if nt := vm.hostNewTarget; nt.IsFunction() && nt.Ref() != vm.objectCtor && this.IsObjectLike() {
		return value.Undefined, nil
	}
	// Object(value): a non-nullish value is ToObject'd (a primitive → its boxed wrapper, an object →
	// itself); undefined/null (or no arg) makes a fresh ordinary object.
	if v := arg(args, 0); v != value.Undefined && v != value.Null {
		return vm.toObject(v)
	}
	if this.IsObjectLike() {
		return value.Undefined, nil // new Object(): use the allocated `this`
	}
	return vm.newObject()
}

func hostHasOwnProperty(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("Object.prototype.hasOwnProperty") // fold-row instrument; nil in production
	// Object.prototype.hasOwnProperty(V): ToPropertyKey(V) runs BEFORE ToObject(this) (observable order —
	// a poisoned key throws even when this is undefined), and ToObject boxes a primitive (so e.g.
	// "ab".hasOwnProperty("0") sees the wrapper's indexed chars).
	keyRef, name, ok := vm.internedHasKey(arg(args, 0))
	if !ok {
		var err error
		if keyRef, name, err = vm.propKeyArg(arg(args, 0)); err != nil {
			return value.Undefined, err
		}
	}
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(o.Ref()); ok { // HasOwnProperty = [[GetOwnProperty]] != undefined (proxy-aware)
		desc, derr := vm.proxyGetOwnProperty(t, h, keyRef)
		if derr != nil {
			return value.Undefined, derr
		}
		return value.Bool(desc != value.Undefined), nil
	}
	if err := vm.nsOwnPropertyGuard(o.Ref(), keyRef); err != nil { // HasOwnProperty is [[GetOwnProperty]] != undefined
		return value.Undefined, err
	}
	if vm.isSymbolKey(keyRef) { // a symbol arg, or a toString/@@toPrimitive that returned a symbol
		_, _, _, found := vm.ownEntry(o.Ref(), keyRef)
		return value.Bool(found), nil
	}
	return value.Bool(vm.hasOwnPropRef(o.Ref(), keyRef, name)), nil
}

func hostIsPrototypeOf(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	v := arg(args, 0)
	if !v.IsObjectLike() { // 1. V not an Object → false (before ToObject(this))
		return value.False, nil
	}
	o, err := vm.toObject(this) // 2. ToObject(this) — throws TypeError for null/undefined
	if err != nil {
		return value.Undefined, err
	}
	// 3. Walk V's [[GetPrototypeOf]] chain (proxy-aware: a getPrototypeOf trap runs / may throw).
	for {
		p, perr := vm.getProtoResult(v.Ref())
		if perr != nil {
			return value.Undefined, perr
		}
		if p == value.Null {
			return value.False, nil
		}
		if p.Ref() == o.Ref() {
			return value.True, nil
		}
		v = p
	}
}

// hostObjToLocaleString is Object.prototype.toLocaleString: Return ? Invoke(O, "toString") — GetV(O,
// "toString") (boxing a primitive through its wrapper prototype, so a subclass override runs with this=O)
// then call it. Overridden by Number/Array/typed-array/Date/Temporal/Intl prototypes; this is the base.
func hostObjToLocaleString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("Object.prototype.toLocaleString called on null or undefined")
	}
	var fn value.Value
	var err error
	if this.IsObjectLike() {
		fn, err = vm.getMember(this.Ref(), "toString")
	} else {
		fn, err = vm.primitiveMember(this, "toString") // GetV through the wrapper proto (nullish → undefined → TypeError on call)
	}
	if err != nil {
		return value.Undefined, err
	}
	return vm.Call(fn, this, nil)
}

// hostObjToString is Object.prototype.toString: "[object <tag>]" where <tag> is @@toStringTag when
// the receiver carries a string one, else the spec builtin tag (Undefined/Null/Array/Function/the
// primitive-wrapper kinds, else Object). Date/RegExp/Error/Arguments lack internal slots here and
// fall through to their @@toStringTag or Object — refined when those exotics land.
func hostObjToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if this == value.Undefined {
		return vm.AllocString("[object Undefined]")
	}
	if this == value.Null {
		return vm.AllocString("[object Null]")
	}
	// O = ToObject(this): a primitive boxes, so its builtin tag and @@toStringTag come from the wrapper's
	// prototype chain (e.g. Boolean.prototype[@@toStringTag] overrides "[object Boolean]"). Symbol/BigInt
	// have NO builtin tag — "[object Symbol]"/"[object BigInt]" come solely from their prototype tag.
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	ref := o.Ref()
	tag := "Object"
	isArr, err := vm.isArray(o) // IsArray — proxy-aware (a Proxy-to-array tags as "Array")
	if err != nil {
		return value.Undefined, err
	}
	switch {
	case isArr:
		tag = "Array"
	case vm.isArgumentsObject(ref): // an object with a [[ParameterMap]] internal slot
		tag = "Arguments"
	case o.IsFunction():
		tag = "Function"
	case vm.hasErrorData(ref):
		tag = "Error" // an object with an [[ErrorData]] internal slot
	case vm.isDateObject(ref):
		tag = "Date" // an object with a [[DateValue]] internal slot
	default:
		if _, ok := vm.regExpInternal(o); ok {
			tag = "RegExp" // an object with a [[RegExpMatcher]] internal slot
		} else if prim, ok := vm.boxedPrimitive(ref); ok {
			switch {
			case prim.IsBool():
				tag = "Boolean"
			case prim.IsNumber():
				tag = "Number"
			case prim.IsString():
				tag = "String"
			}
		}
	}
	// @@toStringTag, if a string, overrides the builtin tag (covers JSON, Module namespaces, Symbol,
	// BigInt, RegExp-via-Symbol.match, and user overrides).
	if vm.symToStringTag != 0 {
		t, err := vm.readMember(o, ref, vm.symToStringTag)
		if err != nil {
			return value.Undefined, err
		}
		if t.IsString() {
			tag = vm.strContentBE(t.Ref())
		}
	}
	return vm.AllocString("[object " + tag + "]")
}

func hostObjValueOf(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.toObject(this) // Object.prototype.valueOf = ToObject(this) (a primitive boxes; null/undefined throw)
}

// hostObjectKeys returns an array of obj's own enumerable property names (array indices first,
// then named properties).
func hostObjectKeys(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(arg(args, 0)) // ToObject: throws on null/undefined, boxes a primitive (string chars etc.)
	if err != nil {
		return value.Undefined, err
	}
	if !o.IsObjectLike() {
		return vm.newArray(0)
	}
	ref := o.Ref()
	if err := vm.nsUninitCheckAll(ref); err != nil { // each key is reported via [[GetOwnProperty]]
		return value.Undefined, err
	}
	if _, _, ok := vm.proxyParts(ref); ok {
		keys, err := vm.proxyEnumerableStringKeys(ref)
		if err != nil {
			return value.Undefined, err
		}
		return vm.valueArray(keys)
	}
	if arr, ok, err := vm.plainObjectKeys(ref); ok || err != nil {
		return arr, err
	}
	base := len(vm.refStack)
	defer func() { vm.refStack = vm.refStack[:base] }()
	if vm.refStack, err = vm.appendOwnStringKeys(vm.refStack, ref, true); err != nil {
		return value.Undefined, err
	}
	return vm.keyRefArray(vm.refStack[base:])
}

// plainObjectKeys is Object.keys of an ordinary object (no internal cell) whose enumerable string keys
// are all non-index names, so OrdinaryOwnPropertyKeys order is plain insertion order. Each key is the
// entry's interned name cell itself: no copy out of the arena and back, and the name refs are gathered
// in a scratch slice the VM reuses (nothing between gathering and writing runs JS). ok=false sends any
// other object (an exotic, or one with an index key) to the general path.
func (vm *VM) plainObjectKeys(ref uint32) (value.Value, bool, error) {
	if vm.objInternal(ref) != 0 {
		return value.Undefined, false, nil
	}
	refs := vm.keyScratch[:0]
	index := false
	vm.forEachEntry(ref, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropEnumerable == 0 {
			return true
		}
		if _, ok := canonicalIndexString(vm.mem.ViewString(nameRef)); ok {
			index = true
			return false
		}
		refs = append(refs, nameRef)
		return true
	})
	vm.keyScratch = refs[:0]
	if index {
		return value.Undefined, false, nil
	}
	arr, err := vm.newArray(uint32(len(refs)))
	if err != nil {
		return value.Undefined, true, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, r := range refs {
		vm.setElemAt(elems, uint32(i), value.NewString(r))
	}
	return arr, true, nil
}

func hostGetPrototypeOf(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(arg(args, 0)) // Object.getPrototypeOf does ToObject: null/undefined throw, a primitive boxes
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		return vm.proxyGetProto(t, h)
	}
	if p := vm.readU32(o.Ref(), value.ObjProtoOff); p != 0 {
		return vm.refValue(p), nil // a constructor's [[Prototype]] is itself a function (static inheritance)
	}
	return value.Null, nil
}

func hostArrayIsArray(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	b, err := vm.isArray(arg(args, 0))
	return value.Bool(b), err
}

// isArray is the IsArray abstract operation: true for an Array exotic object; for a Proxy it recurses
// on [[ProxyTarget]] (throwing if the proxy is revoked) so a proxy-of-an-array reports as an array.
func (vm *VM) isArray(v value.Value) (bool, error) {
	if !v.IsObjectLike() {
		return false, nil
	}
	ref := v.Ref()
	for {
		t, h, ok := vm.proxyParts(ref)
		if !ok {
			cell, _ := vm.arrayInternal(ref) // an Array exotic in either dense or sparse-dictionary mode
			return cell != 0, nil
		}
		if h == 0 {
			return false, vm.throwType("Cannot perform 'IsArray' on a proxy that has been revoked")
		}
		ref = t
	}
}

// lengthOfArrayLike is the LengthOfArrayLike abstract operation: ToLength(Get(v, "length")). Get goes
// through the proxy/getter path, so a throwing "length" trap or a throwing ToLength propagates.
func (vm *VM) lengthOfArrayLike(v value.Value) (int64, error) {
	lv, err := vm.GetProperty(v, "length")
	if err != nil {
		return 0, err
	}
	return vm.toLengthErr(lv)
}

// hostArrayCtor: Array(n) (single number) is a length-n array; Array(a, b, …) is [a, b, …]. The
// result is the new array (delivered through the `new`-returns-object override).
func hostArrayCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	arr, err := vm.arrayCtorBody(args)
	if err != nil {
		return value.Undefined, err
	}
	// Subclassing: the array's [[Prototype]] is GetPrototypeFromConstructor(newTarget) — for
	// `new Sub()` (Sub extends Array) the result inherits Sub.prototype, not %Array.prototype%.
	// hostNewTarget is the constructor during a new/super construct and undefined for a plain Array().
	// A newTarget whose "prototype" is NOT an object falls back to %Array.prototype% of newTarget's
	// own realm (GetPrototypeFromConstructor step 4a), not the running realm's — protoFromNewTarget
	// resolves both arms.
	if nt := vm.hostNewTarget; nt.IsFunction() {
		p, perr := vm.protoFromNewTarget(nt, func(rf realmFields) uint32 { return rf.arrayProto })
		if perr != nil {
			return value.Undefined, perr
		}
		if p != 0 {
			vm.writeU32(arr.Ref(), value.ObjProtoOff, p)
		}
	}
	return arr, nil
}

func (vm *VM) arrayCtorBody(args []value.Value) (value.Value, error) {
	if len(args) == 1 && args[0].IsNumber() {
		n := args[0].Number()
		length := value.ToUint32(n)
		if float64(length) != n { // ToUint32(len) ≠ len → RangeError (a valid length is 0..2^32-1)
			return value.Undefined, &ThrownError{Value: mustError(vm, "RangeError", "Invalid array length")}
		}
		// new Array(len): a length-len array with no elements. A short one is born with its capacity backed
		// by true holes (cap == len, holey format), so filling it by index completes inline in the lowered
		// SetIndex instead of leaving native code to grow the cell. The bound is arrayDictMaxGap, the
		// distance past cap within which setArrayElem keeps a store dense anyway. A longer one stays sparse
		// (cap 0), so a huge len allocates nothing.
		if length <= arrayDictMaxGap {
			return vm.newArray(length)
		}
		arr, err := vm.newArray(0)
		if err != nil {
			return value.Undefined, err
		}
		vm.growElemLength(vm.arrayElements(arr.Ref()), length, false) // Array(n): length only, no element written
		return arr, nil
	}
	arr, err := vm.newArray(uint32(len(args)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, a := range args {
		vm.setElemAt(elems, uint32(i), a)
	}
	return arr, nil
}

// errorCreateO is steps 1-2 shared by every error constructor (20.5.1.1 Error, 20.5.6.1.1
// NativeError, 20.5.7.1.1 AggregateError, 20.5.8.1.1 SuppressedError):
//
//  1. If NewTarget is undefined, let newTarget be the active function object; else NewTarget.
//  2. Let O be ? OrdinaryCreateFromConstructor(newTarget, "%<Kind>.prototype%", « [[ErrorData]] »).
//
// The `this` value is never consulted: using the receiver's object-likeness made `Error.call(o, "m")`
// adopt the caller's object as O (stamping .message on ES5 subclass instances, corrupting
// %Error.prototype% via `Error.call(Error.prototype, "x")`). vm.hostNewTarget is the real signal:
// takeNewTarget hands construct()'s newTarget to exactly this host invocation.
//
// On the [[Construct]] path construct() has already run OrdinaryCreateFromConstructor and passed the
// result in as `this`, so it is returned unchanged. On the [[Call]] path newTarget is the active
// function, whose non-writable "prototype" is the kind's intrinsic prototype: errProtos, already
// resolved to the callee's realm by calleeRealmSwitch.
func (vm *VM) errorCreateO(kind string, this value.Value) (value.Value, error) {
	if vm.hostNewTarget.IsFunction() && this.IsObjectLike() {
		return this, nil
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if proto := vm.errProtos[kind]; proto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	}
	return obj, nil
}

// errorCtorBody is the shared [[Construct]]/[[Call]] body for Error and the NativeErrors: it builds
// O per errorCreateO and sets O.message (the .name is inherited from the prototype) — `new
// TypeError(m)` and a bare `TypeError(m)` alike. Its stack is captured last, past the frames skip
// drops.
func (vm *VM) errorCtorBody(kind string, this value.Value, args []value.Value, skip traceSkip) (value.Value, error) {
	this, err := vm.errorCreateO(kind, this)
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addErrorData(this); err != nil { // O has its [[ErrorData]] from its creation
		return value.Undefined, err
	}
	if a := arg(args, 0); a != value.Undefined {
		msgV := a // ToString of a string is the string itself
		if !a.IsString() {
			s, err := vm.toStringErr(a) // a throwing toString/@@toPrimitive propagates
			if err != nil {
				return value.Undefined, err
			}
			if msgV, err = vm.AllocString(s); err != nil {
				return value.Undefined, err
			}
		}
		// .message is a non-enumerable own data property (CreateNonEnumerableDataPropertyOrThrow).
		if err := vm.defineOwnProp(this.Ref(), vm.mustKey("message"), msgV, value.PropWritable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.installErrorCause(this, arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	return this, vm.captureErrorData(this, skip)
}

// errorDataKey marks an object as having an [[ErrorData]] internal slot (an Error instance) — what
// Error.isError tests for. The slot's value is the stack the error was created on (errorstack.go):
// its rendered frames, or True when Error.stackTraceLimit asked for none.
const errorDataKey = "\x00ErrorData"

// markErrorData tags an error instance with the [[ErrorData]] marker, capturing the stack it is
// being created on. A no-op on a non-object.
func (vm *VM) markErrorData(this value.Value) error {
	if err := vm.addErrorData(this); err != nil {
		return err
	}
	return vm.captureErrorData(this, traceSkip{})
}

// captureErrorData captures the stack of the error this, which addErrorData made one, past the
// frames skip drops. An Error constructor captures last, as V8's ErrorUtils::Construct does: a
// stackTraceLimit its message's toString sets applies, and that toString's errors do not take
// the throw-site fix (stackFix) from it.
func (vm *VM) captureErrorData(this value.Value, skip traceSkip) error {
	if !this.IsObjectLike() {
		return nil
	}
	data, err := vm.errorStackData(this.Ref(), skip)
	if err != nil {
		return err
	}
	return vm.setPrivateSlot(this.Ref(), errorDataKey, data)
}

// addErrorData gives the object this its [[ErrorData]] slot, with no stack until captureErrorData,
// and, when there is no Error.prototype.stack, its own stack accessor, the error's first property.
// A no-op on a non-object.
func (vm *VM) addErrorData(this value.Value) error {
	if !this.IsObjectLike() {
		return nil
	}
	k, err := vm.internPropKey(errorDataKey)
	if err != nil {
		return err
	}
	if err := vm.addPrivate(this.Ref(), k, value.True); err != nil {
		return err
	}
	if vm.featureOn(FeatureErrorStackAccessor) {
		return nil
	}
	// Without Error.prototype.stack, the error owns V8's stack accessor, its first property.
	get, set, err := vm.capturedStackAccessors()
	if err != nil {
		return err
	}
	return vm.defineAccessor(this.Ref(), vm.mustKey("stack"), get, set, value.PropConfigurable)
}

// hasErrorData reports whether objRef has the [[ErrorData]] internal slot (an Error instance).
func (vm *VM) hasErrorData(objRef uint32) bool {
	k := vm.mem.ReadUint32(mem.HdrErrorDataKey)
	if k == 0 {
		var err error
		if k, err = vm.internPropKey(errorDataKey); err != nil {
			return false
		}
	}
	_, ok := vm.privateEntry(objRef, k)
	return ok
}

// hasCapturedTrace reports whether Error.captureStackTrace has stored a trace on the object.
func (vm *VM) hasCapturedTrace(objRef uint32) bool {
	k, err := vm.internPropKey(capturedTraceKey)
	if err != nil {
		return false
	}
	_, ok := vm.privateEntry(objRef, k)
	return ok
}

// hostErrorIsError is Error.isError(arg): whether arg has an [[ErrorData]] internal slot.
func hostErrorIsError(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	v := arg(args, 0)
	if !v.IsObjectLike() {
		return value.False, nil
	}
	return value.Bool(vm.hasErrorData(v.Ref())), nil
}

// hostErrorCaptureStackTrace is Error.captureStackTrace(target [, constructorOpt]). It is not in
// ECMA-262 but is the de-facto standard from proposal-error-capturestacktrace (V8, JSC,
// SpiderMonkey), and the canonical custom-error constructor calls it first.
//
// As V8 does, it keeps the frames below constructorOpt on target and installs an own "stack"
// accessor (non-enumerable, configurable) whose getter formats them when first read
// (callsite.go), and returns undefined. target does not gain [[ErrorData]]. A non-callable
// constructorOpt is ignored, as in V8 and JSC.
//
// As V8's ErrorCaptureStackTrace does, a target that is no JSObject throws "invalid_argument": a
// primitive, and a proxy, whose traps do not run; and a non-extensible target throws before its
// "stack" is looked at, even one it could redefine.
func hostErrorCaptureStackTrace(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	target := arg(args, 0)
	if !target.IsObjectLike() {
		return value.Undefined, vm.throwType("invalid_argument") // sic: V8's
	}
	if _, _, isProxy := vm.proxyParts(target.Ref()); isProxy {
		return value.Undefined, vm.throwType("invalid_argument")
	}
	if !vm.isExtensible(target.Ref()) {
		return value.Undefined, vm.typeErr("Cannot define property stack, object is not extensible")
	}
	trace, detail, err := vm.captureTraceFor(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	getter, setter, err := vm.capturedStackAccessors()
	if err != nil {
		return value.Undefined, err
	}
	k, err := vm.internPropKey("stack")
	if err != nil {
		return value.Undefined, err
	}
	defined, err := vm.defineOwnDesc(target.Ref(), k, "stack", descFields{
		hasGet: true, hasSet: true, hasEnum: true, hasConfig: true,
		getter: getter, setter: setter, enumerable: false, configurable: true,
	})
	if err != nil {
		return value.Undefined, err
	}
	if !defined {
		return value.Undefined, vm.defineFailure(target.Ref(), k)
	}
	if err := vm.setPrivateSlot(target.Ref(), capturedTraceKey, trace); err != nil || !vm.captureDetail {
		return value.Undefined, err
	}
	return value.Undefined, vm.keepDetail(target.Ref(), detail)
}

// capturedStackAccessors are the getter and setter of the "stack" captureStackTrace installs,
// shared by every target, made on first use.
func (vm *VM) capturedStackAccessors() (getter, setter value.Value, err error) {
	if vm.capturedStackGet == 0 {
		mk := func(fn HostFunc, name string, length float64) (uint32, error) {
			f, e := vm.DefineHostFunc(fn)
			if e != nil {
				return 0, e
			}
			if e := vm.setFuncName(f.Ref(), name); e != nil {
				return 0, e
			}
			if e := vm.setFuncLength(f.Ref(), length); e != nil {
				return 0, e
			}
			vm.markNonConstructor(f)
			return f.Ref(), nil
		}
		getName, setName := "get stack", "set stack"
		if !vm.featureOn(FeatureErrorStackAccessor) { // V8's accessor before Error.prototype.stack: unnamed
			getName, setName = "", ""
		}
		get, err := mk(hostCapturedStackGet, getName, 0)
		if err != nil {
			return value.Undefined, value.Undefined, err
		}
		set, err := mk(hostCapturedStackSet, setName, 1)
		if err != nil {
			return value.Undefined, value.Undefined, err
		}
		vm.capturedStackGet, vm.capturedStackSet = get, set
	}
	return value.NewFunction(vm.capturedStackGet), value.NewFunction(vm.capturedStackSet), nil
}

// capturedHolder is the object on this's prototype chain a captureStackTrace was made on, 0 for none.
func (vm *VM) capturedHolder(this value.Value) uint32 {
	if !this.IsObjectLike() {
		return 0
	}
	for o, depth := this.Ref(), 0; o != 0 && depth < 1<<16; depth++ {
		if _, _, ok := vm.privateSlot(o, capturedTraceKey); ok {
			return o
		}
		o = vm.readU32(o, value.ObjProtoOff)
	}
	return 0
}

// errorHolder is the nearest object on this's prototype chain with an [[ErrorData]] slot, and the
// stack it was created with; 0 for none.
func (vm *VM) errorHolder(this value.Value) (uint32, value.Value) {
	if !this.IsObjectLike() {
		return 0, value.Undefined
	}
	k, err := vm.internPropKey(errorDataKey)
	if err != nil {
		return 0, value.Undefined
	}
	for o, depth := this.Ref(), 0; o != 0 && depth < 1<<16; depth++ {
		if box, ok := vm.privateEntry(o, k); ok {
			return o, vm.readBox(box)
		}
		o = vm.readU32(o, value.ObjProtoOff)
	}
	return 0, value.Undefined
}

// hostCapturedStackGet is the captured "stack" getter: the holder's stack, formatted on first read.
func hostCapturedStackGet(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	holder := vm.capturedHolder(this)
	if holder == 0 {
		if e, data := vm.errorHolder(this); e != 0 { // an error's own accessor (without Error.prototype.stack)
			if v, ok := vm.capturedStack(e, data); ok {
				return v, nil
			}
			return vm.errorStackOf(value.NewObject(e), data)
		}
		return value.Undefined, nil
	}
	trace, _, _ := vm.privateSlot(holder, capturedTraceKey)
	if v, ok := vm.capturedStack(holder, trace); ok {
		return v, nil
	}
	s, err := vm.formatStack(value.NewObject(holder), trace)
	if err != nil {
		return value.Undefined, err
	}
	return s, vm.setCapturedStack(holder, trace, s)
}

// capturedStack is the holder's stack for its current trace once formatted or set; it is kept as
// [trace, stack], so a later capture's trace is formatted afresh.
func (vm *VM) capturedStack(holder uint32, trace value.Value) (value.Value, bool) {
	pair, _, ok := vm.privateSlot(holder, capturedStackKey)
	if !ok || !pair.IsObjectLike() {
		return value.Undefined, false
	}
	vals := vm.arrayToValues(pair)
	if len(vals) != 2 || vals[0] != trace {
		return value.Undefined, false
	}
	return vals[1], true
}

func (vm *VM) setCapturedStack(holder uint32, trace, stack value.Value) error {
	pair, err := vm.newArrayFromValues([]value.Value{trace, stack})
	if err != nil {
		return err
	}
	return vm.setPrivateSlot(holder, capturedStackKey, pair)
}

// hostCapturedStackSet is the captured "stack" setter: the holder's stack becomes the value.
func hostCapturedStackSet(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	holder := vm.capturedHolder(this)
	if holder == 0 {
		if e, data := vm.errorHolder(this); e != 0 {
			return value.Undefined, vm.setCapturedStack(e, data, arg(args, 0))
		}
		return value.Undefined, nil
	}
	trace, _, _ := vm.privateSlot(holder, capturedTraceKey)
	return value.Undefined, vm.setCapturedStack(holder, trace, arg(args, 0))
}

// hostErrorStackGet is `get Error.prototype.stack` (error-stack-accessor): for any object with an
// [[ErrorData]] slot it returns an implementation-defined stack string — V8's, "Name: message" and
// the frames captured when the error was created (errorStackOf); for any other object,
// undefined; a non-object receiver is a TypeError.
func hostErrorStackGet(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Error.prototype.stack getter called on a non-object")
	}
	k, err := vm.internPropKey(errorDataKey)
	if err != nil {
		return value.Undefined, err
	}
	box, ok := vm.privateEntry(this.Ref(), k)
	if !ok {
		return value.Undefined, nil
	}
	return vm.errorStackOf(this, vm.readBox(box))
}

// hostErrorStackSet is `set Error.prototype.stack` = SetterThatIgnoresPrototypeProperties(this,
// %Error.prototype%, "stack", v): a non-object or the home prototype itself throws; an own "stack"
// is updated via [[Set]] (Throw=true); otherwise a fresh own data property is created.
func hostErrorStackSet(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	v := arg(args, 0)
	if !this.IsObjectLike() {
		return value.Undefined, vm.throwType("Error.prototype.stack setter called on a non-object")
	}
	if !v.IsString() && !v.IsStringConst() { // step 3: a non-String value throws (no slot mutation)
		return value.Undefined, vm.throwType("Error.prototype.stack setter requires a String value")
	}
	k, err := vm.internPropKey("stack")
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(this.Ref()); ok { // a proxy receiver: [[GetOwnProperty]]/define/[[Set]] via traps
		desc, derr := vm.proxyGetOwnProperty(t, h, k)
		if derr != nil {
			return value.Undefined, derr
		}
		// The trap may have revoked it.
		t, h, _ = vm.proxyParts(this.Ref())
		if desc == value.Undefined { // CreateDataPropertyOrThrow(O, "stack", v)
			descObj, merr := vm.makeDescriptor(v, value.DefaultDataAttrs)
			if merr != nil {
				return value.Undefined, merr
			}
			created, cerr := vm.proxyDefineOwnProperty(t, h, k, descObj)
			if cerr != nil {
				return value.Undefined, cerr
			}
			if !created {
				return value.Undefined, vm.defineFailure(this.Ref(), k)
			}
			return value.Undefined, nil
		}
		set, serr := vm.proxySet(t, h, k, v, this) // Set(O, "stack", v, O)
		if serr != nil {
			return value.Undefined, serr
		}
		if !set {
			return value.Undefined, vm.setFailure(this, this, k)
		}
		return value.Undefined, nil
	}
	// Step 2: SameValue(this, home). `home` is the %Error.prototype% of the setter's realm (already the
	// running one after calleeRealmSwitch), so vm.errProtos names it directly. Testing "is some realm's
	// %Error.prototype%" instead is wrong: another realm's is a distinct object, so step 3 finds its own
	// "stack" accessor and step 5 invokes its setter (built-ins/Error/prototype/stack/setter-cross-realm.js).
	if home := vm.errProtos["Error"]; home != 0 && this.Ref() == home {
		return value.Undefined, vm.throwType("Cannot assign Error.prototype.stack on Error.prototype")
	}
	_, _, _, found := vm.ownEntry(this.Ref(), k)
	if !found {
		return value.Undefined, vm.defineOwnProp(this.Ref(), k, v, value.DefaultDataAttrs) // CreateDataPropertyOrThrow
	}
	ok, serr := vm.setPropResult(this.Ref(), k, v) // [[Set]] with Throw=true (own data / own user accessor)
	if serr != nil {
		return value.Undefined, serr
	}
	if !ok {
		return value.Undefined, vm.setFailure(this, this, k)
	}
	return value.Undefined, nil
}

// installErrorStackAccessor defines the configurable, non-enumerable Error.prototype.stack accessor.
func (vm *VM) installErrorStackAccessor(errProto uint32) error {
	k, err := vm.internPropKey("stack")
	if err != nil {
		return err
	}
	mk := func(fn HostFunc, name string, length float64) (value.Value, error) {
		f, e := vm.DefineHostFunc(fn)
		if e != nil {
			return value.Undefined, e
		}
		if e := vm.setFuncName(f.Ref(), name); e != nil {
			return value.Undefined, e
		}
		if e := vm.setFuncLength(f.Ref(), length); e != nil {
			return value.Undefined, e
		}
		vm.markNonConstructor(f)
		return f, nil
	}
	getter, err := mk(hostErrorStackGet, "get stack", 0)
	if err != nil {
		return err
	}
	setter, err := mk(hostErrorStackSet, "set stack", 1)
	if err != nil {
		return err
	}
	return vm.defineAccessor(errProto, k, getter, setter, value.PropConfigurable)
}

// installErrorCause is InstallErrorCause(O, options): when options is an object that has a "cause"
// property, define O.cause (writable, non-enumerable, configurable) = options.cause.
func (vm *VM) installErrorCause(this, options value.Value) error {
	if !options.IsObjectLike() {
		return nil
	}
	causeKey, err := vm.internPropKey("cause")
	if err != nil {
		return err
	}
	has, err := vm.hasPropertyRef(options.Ref(), causeKey, "cause")
	if err != nil {
		return err
	}
	if !has {
		return nil
	}
	cause, err := vm.getMember(options.Ref(), "cause")
	if err != nil {
		return err
	}
	return vm.defineOwnProp(this.Ref(), causeKey, cause, value.PropWritable|value.PropConfigurable)
}

// hostSuppressedErrorCtor implements `new SuppressedError(error, suppressed, message)`: it records the
// dispose error and the completion it suppressed as non-enumerable own data properties (.error,
// .suppressed), plus .message when a message argument is given. The .name "SuppressedError" is inherited
// from the prototype.
func hostSuppressedErrorCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	skip := vm.skipThrough(vm.hostNewTarget)
	this, err := vm.errorCreateO("SuppressedError", this) // 20.5.8.1.1 steps 1-2; the receiver is not O
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addErrorData(this); err != nil {
		return value.Undefined, err
	}
	if msg := arg(args, 2); msg != value.Undefined {
		s, err := vm.toStringErr(msg) // a throwing toString/@@toPrimitive propagates
		if err != nil {
			return value.Undefined, err
		}
		msgV, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(this.Ref(), vm.mustKey("message"), msgV, value.PropWritable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
	}
	if err := vm.defineOwnProp(this.Ref(), vm.mustKey("error"), arg(args, 0), value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(this.Ref(), vm.mustKey("suppressed"), arg(args, 1), value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return this, vm.captureErrorData(this, skip)
}

// hostAggregateErrorCtor implements `new AggregateError(errors, message, options)`: it sets the
// optional .message (2nd arg) and .cause (options.cause), then iterates the FIRST argument into the
// own non-enumerable .errors array. Order matches the spec — message and cause are installed before
// the errors iterable is consumed.
func hostAggregateErrorCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	skip := vm.skipThrough(vm.hostNewTarget)
	this, err := vm.errorCreateO("AggregateError", this) // 20.5.7.1.1 steps 1-2; the receiver is not O
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.addErrorData(this); err != nil {
		return value.Undefined, err
	}
	if msg := arg(args, 1); msg != value.Undefined {
		s, err := vm.toStringErr(msg)
		if err != nil {
			return value.Undefined, err
		}
		msgV, err := vm.AllocString(s)
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.defineOwnProp(this.Ref(), vm.mustKey("message"), msgV, value.PropWritable|value.PropConfigurable); err != nil {
			return value.Undefined, err
		}
	}
	if opts := arg(args, 2); opts.IsObjectLike() { // InstallErrorCause(O, options)
		causeKey, err := vm.internPropKey("cause")
		if err != nil {
			return value.Undefined, err
		}
		has, herr := vm.hasPropertyRef(opts.Ref(), causeKey, "cause")
		if herr != nil {
			return value.Undefined, herr
		}
		if has {
			cause, gerr := vm.getMember(opts.Ref(), "cause")
			if gerr != nil {
				return value.Undefined, gerr
			}
			if err := vm.defineOwnProp(this.Ref(), causeKey, cause, value.PropWritable|value.PropConfigurable); err != nil {
				return value.Undefined, err
			}
		}
	}
	if err := vm.captureErrorData(this, skip); err != nil { // V8 captures before it reads the errors
		return value.Undefined, err
	}
	iter, next, err := vm.getIteratorRecord(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	arr, err := vm.iterToArray(iter, next, false, errSite{})
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(this.Ref(), vm.mustKey("errors"), arr, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return this, nil
}

// newAggregateError builds an AggregateError directly from an already-built errors array — the
// Promise.any rejection path, where there is no JS `new`. It is an error, with V8's message.
func (vm *VM) newAggregateError(errors value.Value) (value.Value, error) {
	if proto, ok := vm.errProtos["AggregateError"]; !ok || proto == 0 {
		return errors, nil // builtins not installed (shouldn't happen on the runner path)
	}
	obj, err := vm.newError("AggregateError", "All promises were rejected")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(obj.Ref(), vm.mustKey("errors"), errors, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// newSuppressedError builds a SuppressedError instance directly (the disposal merge path, where there is
// no JS `new`): .error = the dispose error that won, .suppressed = the completion it replaced.
func (vm *VM) newSuppressedError(disposeErr, suppressed value.Value) (value.Value, error) {
	proto, ok := vm.errProtos["SuppressedError"]
	if !ok || proto == 0 {
		return disposeErr, nil // builtins not installed (shouldn't happen on the runner path)
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	if err := vm.defineOwnProp(obj.Ref(), vm.mustKey("error"), disposeErr, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(obj.Ref(), vm.mustKey("suppressed"), suppressed, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// hostErrorToString renders an error as "name" or "name: message".
func hostErrorToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	if !this.IsObjectLike() { // 1. If Type(O) is not Object, throw a TypeError.
		return value.Undefined, vm.incompatibleReceiver("Error.prototype.toString", this)
	}
	nameV, err := vm.getMember(this.Ref(), "name") // Get(O,"name") — walks the chain, runs getters
	if err != nil {
		return value.Undefined, err
	}
	var name value.Value
	if nameV == value.Undefined {
		name, err = vm.AllocString("Error")
	} else {
		name, err = vm.toStringValue(nameV)
	}
	if err != nil {
		return value.Undefined, err
	}
	msgV, err := vm.getMember(this.Ref(), "message")
	if err != nil {
		return value.Undefined, err
	}
	if msgV == value.Undefined {
		return name, nil
	}
	msg, err := vm.toStringValue(msgV)
	if err != nil {
		return value.Undefined, err
	}
	switch {
	case vm.strLen(name.Ref()) == 0:
		return msg, nil
	case vm.strLen(msg.Ref()) == 0:
		return name, nil
	}
	var b arenastr.Builder
	b.Init(vm.mem)
	if err := b.WriteRef(name.Ref()); err != nil {
		return value.Undefined, err
	}
	if err := b.WriteString(": "); err != nil {
		return value.Undefined, err
	}
	if err := b.WriteRef(msg.Ref()); err != nil {
		return value.Undefined, err
	}
	out, err := b.Finish()
	return value.NewString(out), err
}

// itoa / mustKey / mustError are small internal conveniences for the host builtins.
func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

func (vm *VM) mustKey(name string) uint32 {
	ref, _ := vm.internPropKey(name)
	return ref
}

func mustError(vm *VM, kind, msg string) value.Value {
	v, _ := vm.newError(kind, msg)
	return v
}
