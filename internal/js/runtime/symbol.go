package runtime

// Symbols. A symbol is a unique primitive (KindSymbol) whose value is a ref to a TagSymbol cell
// holding its description; identity is the ref. A symbol key is distinct from any string key and
// invisible to string enumeration. Only @@iterator is wired behaviorally (getIterator).

import (
	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// newSymbol allocates a fresh symbol with the given description (a string value, or undefined).
func (vm *VM) newSymbol(desc value.Value) (value.Value, error) {
	if desc != value.Undefined && !desc.IsString() { // ToString(description) runs user toString/valueOf and throws on a Symbol — before any alloc
		s, derr := vm.toStringErr(desc)
		if derr != nil {
			return value.Undefined, derr
		}
		if desc, derr = vm.AllocString(s); derr != nil {
			return value.Undefined, derr
		}
	}
	var descRef uint32
	if desc != value.Undefined {
		// The collector marks a description as one cell, so a rope is stored flat.
		ref, err := arenastr.Flatten(vm.mem, desc.Ref())
		if err != nil {
			return value.Undefined, err
		}
		descRef = ref
	}
	cell, err := vm.mem.Alloc(value.TagSymbol, value.SymBodySize)
	if err != nil {
		return value.Undefined, err
	}
	if desc != value.Undefined {
		vm.writeU32(cell, value.SymDescOff, descRef)
	}
	return value.NewSymbol(cell), nil
}

func hostSymbolCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if vm.hostNewTarget.IsFunction() { // `new Symbol()` throws — Symbol is callable but not a constructor
		return value.Undefined, vm.throwType("Symbol is not a constructor")
	}
	return vm.newSymbol(arg(args, 0))
}

// hostSymbolFor is Symbol.for(key): ToString(key), then return the registry's existing symbol for that
// key or a freshly created+registered one (description = key).
func hostSymbolFor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if k := arg(args, 0); k.IsString() {
		keyRef, err := vm.heap.InternPropKeyRef(k.Ref())
		if err != nil {
			return value.Undefined, err
		}
		if vm.keyIndexName(keyRef) == "" {
			if existing, e := vm.readMember(vm.refValue(vm.symbolRegistry), vm.symbolRegistry, keyRef); e == nil && existing.IsSymbol() {
				return existing, nil
			}
			s, err := vm.newSymbol(k)
			if err != nil {
				return value.Undefined, err
			}
			vm.mem.Cell(mem.Ref(s.Ref())).Aux |= value.SymRegisteredAux
			_, err = vm.setMemberRefResult(vm.symbolRegistry, keyRef, s)
			return s, err
		}
	}
	key, err := vm.toStringErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	if existing, e := vm.getMember(vm.symbolRegistry, key); e == nil && existing.IsSymbol() {
		return existing, nil
	}
	desc, err := vm.AllocString(key)
	if err != nil {
		return value.Undefined, err
	}
	s, err := vm.newSymbol(desc)
	if err != nil {
		return value.Undefined, err
	}
	vm.mem.Cell(mem.Ref(s.Ref())).Aux |= value.SymRegisteredAux
	return s, vm.setMember(vm.symbolRegistry, key, s)
}

// hostSymbolKeyFor is Symbol.keyFor(sym): the registry key under which sym is registered, which is
// its description (Symbol.for makes it of the key), or undefined. A non-symbol argument is a
// TypeError.
func hostSymbolKeyFor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	s := arg(args, 0)
	if !s.IsSymbol() {
		return value.Undefined, vm.throwType(vm.NoSideEffectsToString(s) + " is not a symbol")
	}
	if vm.mem.Cell(mem.Ref(s.Ref())).Aux&value.SymRegisteredAux == 0 {
		return value.Undefined, nil
	}
	return value.NewString(vm.readU32(s.Ref(), value.SymDescOff)), nil
}

// thisSymbolValue implements the spec abstract op: a primitive symbol, or the [[SymbolData]] of a
// boxed Symbol wrapper; anything else is a TypeError.
func (vm *VM) thisSymbolValue(this value.Value, method string) (value.Value, error) {
	if this.IsSymbol() {
		return this, nil
	}
	if this.IsObjectLike() {
		if prim, ok := vm.boxedPrimitive(this.Ref()); ok && prim.IsSymbol() {
			return prim, nil
		}
	}
	return value.Undefined, vm.throwType("Symbol.prototype." + method + " requires that 'this' be a Symbol")
}

func hostSymbolToString(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	sym, err := vm.thisSymbolValue(this, "toString")
	if err != nil {
		return value.Undefined, err
	}
	return vm.AllocString(vm.symbolString(sym))
}

// hostSymbolValueOf is Symbol.prototype.valueOf() and Symbol.prototype[Symbol.toPrimitive](hint):
// both return the symbol primitive value of `this`.
func hostSymbolValueOf(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.thisSymbolValue(this, "valueOf")
}

// hostGetOwnPropertySymbols implements Object.getOwnPropertySymbols: the own symbol-keyed properties.
func hostGetOwnPropertySymbols(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(arg(args, 0)) // ToObject: throws on null/undefined, boxes a primitive
	if err != nil {
		return value.Undefined, err
	}
	var syms []value.Value
	if o.IsObjectLike() {
		if t, h, ok := vm.proxyParts(o.Ref()); ok {
			return vm.proxyOwnKeysFiltered(t, h, true) // symbol keys
		}
		// [[OwnPropertyKeys]] on a deferred namespace evaluates the module even when the caller then keeps
		// only the symbol keys: the filter is Object.getOwnPropertySymbols', not the exotic's.
		if derr := vm.deferredTouch(o.Ref(), 0); derr != nil {
			return value.Undefined, derr
		}
		vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, nameRef uint32) bool {
			if vm.isSymbolKey(nameRef) && isOwnProperty(vm.readU32(cellRef, eOff+value.PropFlagsOff)) {
				syms = append(syms, value.NewSymbol(nameRef))
			}
			return true
		})
	}
	arr, err := vm.newArray(uint32(len(syms)))
	if err != nil {
		return value.Undefined, err
	}
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		for i, s := range syms {
			vm.setElemAt(elems, uint32(i), s)
		}
	}
	return arr, nil
}

// arrayIterFrom is the shared body of Array.prototype.values/keys/entries: ? ToObject(this), then the
// kind-appropriate array iterator over it.
func (vm *VM) arrayIterFrom(this value.Value, kind int) (value.Value, error) {
	if this == value.Null || this == value.Undefined {
		return value.Undefined, vm.throwType("Array.prototype method called on null or undefined")
	}
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newArrayIterator(o, kind)
}

// hostArrayValues is Array.prototype.values (=== Array.prototype[@@iterator]): a values iterator over `this`.
func hostArrayValues(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.arrayIterFrom(this, arrayIterValues)
}

// hostArrayKeys is Array.prototype.keys: an index iterator over `this`.
func hostArrayKeys(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.arrayIterFrom(this, arrayIterKeys)
}

// hostArrayEntries is Array.prototype.entries: an [index, value] iterator over `this`.
func hostArrayEntries(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return vm.arrayIterFrom(this, arrayIterEntries)
}

// hostReturnThis is Generator.prototype[@@iterator] / ArrayIterator[@@iterator]: an iterator is its
// own iterable.
func hostReturnThis(_ *VM, this value.Value, _ []value.Value) (value.Value, error) {
	return this, nil
}

// installSymbol sets up Symbol (constructor + well-known symbols + prototype) and wires @@iterator
// into Array.prototype, Generator.prototype, and the array iterator. Called from InstallBuiltins
// after the array/generator prototypes exist.
func (vm *VM) installSymbol() error {
	symProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.symbolProto = symProto.Ref()
	if err := vm.defineMethods(symProto, map[string]HostFunc{"toString": symbolPrototypeToStringFn, "valueOf": symbolPrototypeValueOfFn}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(symProto.Ref(), map[string]int{"toString": 0, "valueOf": 0}); err != nil {
		return err
	}
	// description is an accessor getter.
	descKey, err := vm.internPropKey("description")
	if err != nil {
		return err
	}
	descGetter, err := vm.DefineHostFunc(symbolPrototypeGetDescriptionFn)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(descGetter.Ref(), "get description"); err != nil {
		return err
	}
	if err := vm.setFuncLength(descGetter.Ref(), 0); err != nil {
		return err
	}
	vm.markNonConstructor(descGetter)
	// Symbol.prototype.description is a non-enumerable, configurable accessor (get only).
	if err := vm.defineAccessor(symProto.Ref(), descKey, descGetter, value.Undefined, value.PropConfigurable); err != nil {
		return err
	}

	sym, err := vm.installCtor("Symbol", symProto, hostSymbolCtor, map[string]HostFunc{
		"for":    symbolForFn,
		"keyFor": symbolKeyForFn,
	})
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(sym.Ref(), 0); err != nil { // Symbol([description]) — length 0
		return err
	}
	if err := vm.setMethodLengths(sym.Ref(), map[string]int{"for": 1, "keyFor": 1}); err != nil {
		return err
	}
	// The global symbol registry: a null-prototype object mapping a string key to its registered symbol
	// (so Symbol.for(k) returns the same symbol each call; Symbol.keyFor reverses it). SHARED by all
	// realms — a child realm reuses it, so Symbol.for(k) === childRealm.Symbol.for(k).
	if vm.symbolRegistry == 0 {
		reg, rerr := vm.newObject()
		if rerr != nil {
			return rerr
		}
		vm.writeU32(reg.Ref(), value.ObjProtoOff, 0)
		vm.symbolRegistry = reg.Ref()
		vm.mem.WriteUint32(mem.HdrSymbolRegistry, reg.Ref())
	}
	// Well-known symbols as Symbol statics. Only @@iterator is wired behaviorally.
	for _, name := range wellKnownSymbolNames {
		s, serr := vm.wellKnownSymbol(name) // shared cell (created once, reused by every realm)
		if serr != nil {
			return serr
		}
		// A well-known symbol is a non-writable, non-enumerable, non-configurable own property of Symbol
		// (flags 0) — not the writable+configurable setHidden default.
		wk, kerr := vm.internPropKey(name)
		if kerr != nil {
			return kerr
		}
		if err := vm.defineOwnProp(sym.Ref(), wk, s, 0); err != nil {
			return err
		}
		if name == "iterator" {
			vm.symIterator = s.Ref()
		}
		if name == "asyncIterator" {
			vm.symAsyncIterator = s.Ref()
		}
		if name == "toPrimitive" {
			vm.symToPrimitive = s.Ref()
		}
		if name == "toStringTag" {
			vm.symToStringTag = s.Ref()
			vm.mem.WriteUint32(mem.HdrToStringTagSym, vm.symToStringTag)
		}
		if name == "hasInstance" {
			vm.symHasInstance = s.Ref()
			vm.mem.WriteUint64(mem.HdrHasInstanceSym, uint64(vm.symHasInstance)|uint64(vm.protoKeyRef())<<32)
		}
		if name == "dispose" {
			vm.symDispose = s.Ref()
		}
		if name == "asyncDispose" {
			vm.symAsyncDispose = s.Ref()
		}
		if name == "isConcatSpreadable" {
			vm.symConcatSpread = s.Ref()
		}
		if name == "unscopables" {
			vm.symUnscopables = s.Ref()
		}
		if name == "species" {
			vm.symSpecies = s.Ref()
		}
		if name == "match" {
			vm.symMatch = s.Ref()
		}
		if name == "matchAll" {
			vm.symMatchAll = s.Ref()
		}
		if name == "replace" {
			vm.symReplace = s.Ref()
		}
		if name == "search" {
			vm.symSearch = s.Ref()
		}
		if name == "split" {
			vm.symSplit = s.Ref()
		}
	}

	// Function.prototype[@@hasInstance](V) = OrdinaryHasInstance(this, V). Uniquely among the well-known
	// symbol methods its property is non-configurable: { writable:false, enumerable:false, configurable:false }.
	if vm.symHasInstance != 0 && vm.funcProto != 0 {
		hi, herr := vm.DefineHostFunc(functionPrototypeHasInstanceFn)
		if herr != nil {
			return herr
		}
		if err := vm.setFuncName(hi.Ref(), "[Symbol.hasInstance]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(hi.Ref(), 1); err != nil {
			return err
		}
		vm.markNonConstructor(hi)
		if err := vm.defineOwnProp(vm.funcProto, vm.symHasInstance, hi, 0); err != nil {
			return err
		}
	}

	// Symbol.prototype[@@toPrimitive](hint) returns the symbol value. Its property is
	// { [[Writable]]: false, [[Enumerable]]: false, [[Configurable]]: true } — not the writable
	// default — so define it explicitly with PropConfigurable only.
	if vm.symToPrimitive != 0 {
		tp, terr := vm.DefineHostFunc(symbolPrototypeToPrimitiveFn)
		if terr != nil {
			return terr
		}
		if err := vm.setFuncName(tp.Ref(), "[Symbol.toPrimitive]"); err != nil {
			return err
		}
		if err := vm.setFuncLength(tp.Ref(), 1); err != nil {
			return err
		}
		vm.markNonConstructor(tp)
		if err := vm.defineOwnProp(symProto.Ref(), vm.symToPrimitive, tp, value.PropConfigurable); err != nil {
			return err
		}
	}
	// Symbol.prototype[@@toStringTag] = "Symbol" (non-writable, non-enumerable, configurable).
	if vm.symToStringTag != 0 {
		tag, terr := vm.AllocString("Symbol")
		if terr != nil {
			return terr
		}
		if err := vm.defineOwnProp(symProto.Ref(), vm.symToStringTag, tag, value.PropConfigurable); err != nil {
			return err
		}
	}

	// @@iterator methods: arrays iterate via an array iterator; a generator / array iterator is its
	// own iterable.
	if vm.arrayProto != 0 {
		arrProtoVal := value.NewObject(vm.arrayProto)
		// Array.prototype.values, with Array.prototype[@@iterator] === values (same function object).
		values, ferr := vm.defineMethodReturningFn(arrProtoVal, "values", arrayPrototypeValuesFn)
		if ferr != nil {
			return ferr
		}
		vm.arrayValuesFn = values // the intrinsic an Arguments object's @@iterator captures (not the user-mutable Array.prototype slot)
		keys, ferr := vm.defineMethodReturningFn(arrProtoVal, "keys", arrayPrototypeKeysFn)
		if ferr != nil {
			return ferr
		}
		entries, ferr := vm.defineMethodReturningFn(arrProtoVal, "entries", arrayPrototypeEntriesFn)
		if ferr != nil {
			return ferr
		}
		for _, fn := range []value.Value{values, keys, entries} {
			if err := vm.setFuncLength(fn.Ref(), 0); err != nil {
				return err
			}
		}
		if err := vm.defineOwnProp(vm.arrayProto, vm.symIterator, values, value.PropWritable|value.PropConfigurable); err != nil {
			return err
		}
		// Array.prototype[@@unscopables]: a null-prototype object listing the methods `with` must not
		// shadow (the ones added after ES5). Its property is non-writable, non-enumerable, configurable.
		unscopables, oerr := vm.newObject()
		if oerr != nil {
			return oerr
		}
		vm.writeU32(unscopables.Ref(), value.ObjProtoOff, 0) // null [[Prototype]]
		vm.shapeDemote(unscopables.Ref())
		for _, m := range []string{"at", "copyWithin", "entries", "fill", "find", "findIndex", "findLast", "findLastIndex", "flat", "flatMap", "includes", "keys", "toReversed", "toSorted", "toSpliced", "values"} {
			k, kerr := vm.internPropKey(m)
			if kerr != nil {
				return kerr
			}
			if err := vm.defineOwnProp(unscopables.Ref(), k, value.True, value.DefaultDataAttrs); err != nil {
				return err
			}
		}
		if err := vm.defineOwnProp(vm.arrayProto, vm.symUnscopables, unscopables, value.PropConfigurable); err != nil {
			return err
		}
		// Array[@@species]: a configurable accessor whose getter returns the receiver, so a subclass
		// inherits %Array% as its default species. ArraySpeciesCreate consults it (see arraySpeciesCreate).
		if ctor, cerr := vm.getMember(vm.arrayProto, "constructor"); cerr == nil && ctor.IsFunction() && vm.symSpecies != 0 {
			getter, gerr := vm.DefineHostFunc(arrayGetSpeciesFn)
			if gerr != nil {
				return gerr
			}
			if err := vm.setFuncName(getter.Ref(), "get [Symbol.species]"); err != nil {
				return err
			}
			if err := vm.setFuncLength(getter.Ref(), 0); err != nil { // every built-in getter has an own length
				return err
			}
			vm.markNonConstructor(getter)
			if err := vm.defineAccessor(ctor.Ref(), vm.symSpecies, getter, value.Undefined, value.PropConfigurable); err != nil {
				return err
			}
		}
	}
	if vm.arrayIterProto != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.arrayIterProto), vm.symIterator, "[Symbol.iterator]", arrayIteratorPrototypeIteratorFn, 0); err != nil {
			return err
		}
		if err := vm.setToStringTag(vm.arrayIterProto, "Array Iterator"); err != nil {
			return err
		}
	}
	if vm.stringProto != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.stringProto), vm.symIterator, "[Symbol.iterator]", stringPrototypeIteratorFn, 0); err != nil {
			return err
		}
	}
	if vm.stringIterProto != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.stringIterProto), vm.symIterator, "[Symbol.iterator]", stringIteratorPrototypeIteratorFn, 0); err != nil {
			return err
		}
	}
	if vm.regexpStringIterProto != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.regexpStringIterProto), vm.symIterator, "[Symbol.iterator]", regExpStringIteratorPrototypeIteratorFn, 0); err != nil {
			return err
		}
		if err := vm.setToStringTag(vm.regexpStringIterProto, "RegExp String Iterator"); err != nil {
			return err
		}
	}
	if vm.generatorProto != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.generatorProto), vm.symIterator, "[Symbol.iterator]", generatorPrototypeIteratorFn, 0); err != nil {
			return err
		}
	}
	// %AsyncIteratorPrototype%[@@asyncIterator]() = this (an async iterator is its own async-iterable);
	// async generators / the Async-from-Sync adapter inherit it. Non-enumerable, writable, configurable.
	if vm.asyncIteratorProto != 0 && vm.symAsyncIterator != 0 {
		if err := vm.installSymbolMethod(vm.refValue(vm.asyncIteratorProto), vm.symAsyncIterator, "[Symbol.asyncIterator]", asyncIteratorPrototypeAsyncIteratorFn, 0); err != nil {
			return err
		}
	}
	// %AsyncIteratorPrototype%[@@asyncDispose] (Explicit Resource Management): closes the async iterator
	// via its `return` method, reporting completion as a promise for undefined. The `unwrap` handler of
	// its step 6e is a single shared builtin (never exposed to user code), created alongside it.
	if vm.asyncIteratorProto != 0 && vm.symAsyncDispose != 0 {
		unwrap, uerr := vm.DefineHostFunc(hostAsyncIterDisposeUnwrap)
		if uerr != nil {
			return uerr
		}
		vm.markNonConstructor(unwrap)
		if err := vm.setFuncLength(unwrap.Ref(), 1); err != nil {
			return err
		}
		if err := vm.setFuncName(unwrap.Ref(), ""); err != nil {
			return err
		}
		vm.asyncIterDisposeUnwrapFn = unwrap
		if err := vm.installSymbolMethod(vm.refValue(vm.asyncIteratorProto), vm.symAsyncDispose, "[Symbol.asyncDispose]", hostAsyncIterDispose, 0); err != nil {
			return err
		}
	}
	// @@toStringTag on the generator-function / async-function / string-iterator prototypes, so
	// Object.prototype.toString.call(...) is "[object GeneratorFunction]", etc. (each a non-writable,
	// non-enumerable, configurable string value). NOTE: %GeneratorPrototype% / %AsyncGeneratorPrototype%
	// (the per-instance object prototypes) get their tag — and a .constructor — in installFunctionFamilies
	// (dynfunc.go); setting it here too would append a SECOND duplicate entry that delete can't fully remove.
	if vm.symToStringTag != 0 {
		for _, t := range []struct {
			proto uint32
			tag   string
		}{
			{vm.genFuncProto, "GeneratorFunction"},
			{vm.asyncGenFuncProto, "AsyncGeneratorFunction"},
			{vm.asyncFuncProto, "AsyncFunction"},
			{vm.stringIterProto, "String Iterator"},
		} {
			if t.proto != 0 {
				if err := vm.setToStringTag(t.proto, t.tag); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
