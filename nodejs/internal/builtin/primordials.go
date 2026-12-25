package builtin

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

const primordialsID = "internal/per_context/primordials"

func init() {
	// The per-context script makes the primordials of the object it is given; the builtin loader
	// gives it the module's exports.
	RegisterInternal(primordialsID, func(r *js.Runtime, module js.Value) error {
		exports, err := module.Get("exports")
		if err != nil {
			return err
		}
		return makePrimordials(r, exports)
	})
}

// varargsMethods are the copies that also get a `${name}Apply`, calling through
// Function.prototype.apply.
var varargsMethods = map[string]bool{
	"ArrayOf": true, "ArrayPrototypePush": true, "ArrayPrototypeUnshift": true, "MathHypot": true, "MathMax": true,
	"MathMin": true, "StringFromCharCode": true, "StringFromCodePoint": true, "StringPrototypeConcat": true,
	"TypedArrayOf": true,
}

// intrinsics are the constructors primordials holds with their statics and their prototype's
// members.
var intrinsics = []string{
	"AggregateError", "Array", "ArrayBuffer", "BigInt", "BigInt64Array", "BigUint64Array", "Boolean", "DataView",
	"Date", "Error", "EvalError", "FinalizationRegistry", "Float32Array", "Float64Array", "Function", "Int16Array",
	"Int32Array", "Int8Array", "Map", "Number", "Object", "RangeError", "ReferenceError", "RegExp", "Set", "String",
	"Symbol", "SyntaxError", "TypeError", "URIError", "Uint16Array", "Uint32Array", "Uint8Array",
	"Uint8ClampedArray", "WeakMap", "WeakRef", "WeakSet",
}

// hardened are the flags hardenRegExp makes own values of, in its literal's order, each read by
// its getter on line.
var hardened = [...]struct {
	key, getter string
	line        int
}{
	{"dotAll", "RegExpPrototypeGetDotAll", 679}, {"global", "RegExpPrototypeGetGlobal", 689},
	{"hasIndices", "RegExpPrototypeGetHasIndices", 694}, {"ignoreCase", "RegExpPrototypeGetIgnoreCase", 699},
	{"multiline", "RegExpPrototypeGetMultiline", 704}, {"source", "RegExpPrototypeGetSource", 709},
	{"sticky", "RegExpPrototypeGetSticky", 714}, {"unicode", "RegExpPrototypeGetUnicode", 719},
}

// regexMember is RegExpLikeForStringSplitting's #regex.
var regexMember = js.NewPrivate("#regex")

// primordials is node's lib/internal/per_context/primordials.js: the builtins node's lib uses,
// copied before user code runs (statics renamed, methods uncurried, accessors in halves), and the
// Safe classes and helpers made of them. Each runs through the builtins node's JS calls, in its
// order and in its frames.
type primordials struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	o js.Value

	null, bind, call, apply                                                          js.Value
	arrayCtor, arrayForEach, arrayMap, fnCall, freeze, setProto                      js.Value
	defineProperties, defineProperty, ownKeys, getOwnDesc, reflectDefine             js.Value
	reflectGet, reflectSet, promise, promiseThen, promiseResolve, regExp, regExpExec js.Value
	symbolIterator, symbolSpecies, safePromise, safeArrayIterator, splitter          js.Value
	// RegExp.prototype's exec, then its @@match, @@matchAll, @@replace, @@search and @@split.
	originals [6]js.Value
	symbols   [5]js.Value
	getters   [len(hardened)]js.Value
	getFlags  js.Value
	descKeys  []js.PropKey

	makeSafeFn, finallyFn, arrayLikeFn, voidFn, settledVoidFn, hardenFn, searchFn js.Value

	iterInit, iterNext, iterSelf, iterWrap, safeKey, copyKey, finallyExec, finallyThen *js.FunctionTemplate
	toSafe, toSafeExec, arrayLikeExec, arrayLikeSettle, voidExec, onFulfilled          *js.FunctionTemplate
	settledExec, onSettle                                                              *js.FunctionTemplate

	err error // the first error of the build
}

// makePrimordials makes node's primordials on o, then makes o frozen with no prototype.
func makePrimordials(r *js.Runtime, o js.Value) error {
	p := &primordials{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:"+primordialsID), o: o}
	return r.HandleScope(p.build)
}

func (p *primordials) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// set is primordials[key] = v.
func (p *primordials) set(key string, v js.Value) {
	if p.err == nil {
		p.fail(p.o.DefineDataProperty(key, v, true, true, true))
	}
}

// scoped runs fn in a HandleScope of its own, so the locals of one step of the build die with it.
func (p *primordials) scoped(fn func()) {
	if p.err == nil {
		p.fail(p.r.HandleScope(func() error {
			fn()
			return p.err
		}))
	}
}

// get is o[key].
func (p *primordials) get(o js.Value, key string) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	v, err := o.Get(key)
	p.fail(err)
	return v
}

// keep is o[key], kept past the build.
func (p *primordials) keep(o js.Value, key string) js.Value {
	return p.get(o, key).Keep()
}

func (p *primordials) global(name string) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	v, err := p.r.Get(name)
	p.fail(err)
	return v
}

// method makes a function that new refuses (an arrow function, a method), kept.
func (p *primordials) method(name string, length int, fn js.Func) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	v, err := p.r.NewScopedMethod(name, length, fn)
	p.fail(err)
	return v.Keep()
}

func (p *primordials) build() error {
	r := p.r
	var err error
	if p.null, err = r.ToValue(nil); err != nil {
		return err
	}
	p.null = p.null.Keep()
	fnProto := p.get(p.global("Function"), "prototype")
	p.apply, p.bind, p.call = p.keep(fnProto, "apply"), p.keep(fnProto, "bind"), p.keep(fnProto, "call")
	p.set("uncurryThis", p.callOf(p.bind, p.bind, p.call))
	p.set("applyBind", p.callOf(p.bind, p.bind, p.apply))
	for _, name := range []string{"Proxy", "globalThis"} {
		p.set(name, p.global(name))
	}
	for _, name := range []string{"decodeURI", "decodeURIComponent", "encodeURI", "encodeURIComponent", "escape",
		"eval", "unescape"} {
		fn := p.global(name)
		p.set(p.get(fn, "name").String(), fn)
	}
	for _, name := range []string{"Atomics", "JSON", "Math", "Proxy", "Reflect"} {
		p.scoped(func() { p.copy(p.global(name), name, renamed) })
	}
	for _, name := range intrinsics {
		p.scoped(func() {
			original := p.global(name)
			p.set(name, original)
			p.copy(original, name, renamed)
			p.copy(p.get(original, "prototype"), name+"Prototype", uncurried)
		})
	}
	p.scoped(func() {
		promise := p.global("Promise")
		p.set("Promise", promise)
		p.copy(promise, "Promise", bound)
		p.copy(p.get(promise, "prototype"), "PromisePrototype", uncurried)
	})
	if p.symbolIterator, err = r.Symbol("iterator"); err != nil {
		return err
	}
	p.symbolIterator = p.symbolIterator.Keep()
	// %TypedArray%, and objects holding the array and string iterators' prototype.
	p.scoped(func() {
		typedArray := p.prototypeOf(p.global("Uint8Array"))
		p.set("TypedArray", typedArray)
		p.copy(typedArray, "TypedArray", uncurried)
		p.copy(p.get(typedArray, "prototype"), "TypedArrayPrototype", uncurried)
	})
	for _, it := range []struct{ name, ctor string }{{"ArrayIterator", "Array"}, {"StringIterator", "String"}} {
		p.scoped(func() {
			original := p.iteratorHolder(p.get(p.global(it.ctor), "prototype"))
			p.set(it.name, original)
			p.copy(original, it.name, uncurried)
			p.copy(p.get(original, "prototype"), it.name+"Prototype", uncurried)
		})
	}
	p.set("IteratorPrototype", p.prototypeOf(p.get(p.o, "ArrayIteratorPrototype")))
	if p.err != nil {
		return p.err
	}
	p.takePrimordials()

	p.safeArrayIterator = p.made(p.safeIterator(p.get(p.o, "ArrayPrototypeSymbolIterator"),
		p.get(p.o, "ArrayIteratorPrototypeNext")))
	p.set("SafeArrayIterator", p.safeArrayIterator)
	p.set("SafeStringIterator", p.made(p.safeIterator(p.get(p.o, "StringPrototypeSymbolIterator"),
		p.get(p.o, "StringIteratorPrototypeNext"))))
	p.makeSafeFn = p.method("makeSafe", 2, func(c js.FunctionCall) (js.Value, error) {
		return p.makeSafe(c.This, c.Argument(0), c.Argument(1))
	})
	p.set("makeSafe", p.makeSafeFn)
	for _, c := range []struct {
		name, base string
		line, col  int
	}{{"SafeMap", "Map", 409, 22}, {"SafeWeakMap", "WeakMap", 415, 22}, {"SafeSet", "Set", 422, 22},
		{"SafeWeakSet", "WeakSet", 428, 22}, {"SafeFinalizationRegistry", "FinalizationRegistry", 436, 36},
		{"SafeWeakRef", "WeakRef", 443, 27}} {
		p.set(c.name, p.made(p.safeClass(c.name, p.get(p.o, c.base), c.line, c.col)))
	}
	p.safePromise = p.made(p.safeClass("SafePromise", p.promise, 451, 29))

	p.finallyFn = p.method("", 2, p.promiseFinally)
	p.set("SafePromisePrototypeFinally", p.finallyFn)
	asyncIteratorProto, err := r.Intrinsic("AsyncIteratorPrototype")
	p.fail(err)
	p.set("AsyncIteratorPrototype", asyncIteratorProto)
	p.set("SafePromiseAll", p.combinator("all", 497, 17, 21, 66))
	p.arrayLikeFn = p.method("", 2, p.allArrayLike)
	p.set("SafePromiseAllReturnArrayLike", p.arrayLikeFn)
	p.voidFn = p.method("", 2, p.allVoid)
	p.set("SafePromiseAllReturnVoid", p.voidFn)
	p.set("SafePromiseAllSettled", p.combinator("allSettled", 560, 17, 28, 73))
	p.settledVoidFn = p.method("", 2, p.allSettledVoid)
	p.set("SafePromiseAllSettledReturnVoid", p.settledVoidFn)
	p.set("SafePromiseAny", p.combinator("any", 593, 17, 21, 66))
	p.set("SafePromiseRace", p.combinator("race", 606, 17, 22, 67))

	p.makeSplitter()
	if p.err != nil {
		return p.err
	}
	if p.hardenFn, err = goutil.ScopedFunction(r, "hardenRegExp", 1, p.harden); err != nil {
		return err
	}
	p.hardenFn = p.hardenFn.Keep()
	p.set("hardenRegExp", p.hardenFn)
	p.searchFn = p.method("", 2, p.search)
	p.set("SafeStringPrototypeSearch", p.searchFn)
	if p.err != nil {
		return p.err
	}
	if err := p.o.SetPrototype(p.null); err != nil {
		return err
	}
	return p.o.SetIntegrityLevel(true)
}

// callOf is fn.call(this, ...args).
func (p *primordials) callOf(fn, this js.Value, args ...js.Value) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	v, err := p.r.Call(fn, this, args...)
	p.fail(err)
	return v
}

func (p *primordials) prototypeOf(o js.Value) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	v, err := o.Prototype()
	p.fail(err)
	return v
}

// made is v, kept, unless making it failed.
func (p *primordials) made(v js.Value, err error) js.Value {
	p.fail(err)
	if p.err != nil {
		return js.Value{}
	}
	return v.Keep()
}

// iteratorHolder is { prototype: ReflectGetPrototypeOf(proto[SymbolIterator]()) }.
func (p *primordials) iteratorHolder(proto js.Value) js.Value {
	if p.err != nil {
		return js.Value{}
	}
	values, err := proto.GetKey(p.symbolIterator)
	if err != nil {
		p.fail(err)
		return js.Value{}
	}
	itProto := p.prototypeOf(p.callOf(values, proto))
	o, err := p.r.NewObject()
	p.fail(err)
	if p.err == nil {
		p.fail(o.DefineDataProperty("prototype", itProto, true, true, true))
	}
	return o
}

// takePrimordials keeps the primordials the rest of the file calls.
func (p *primordials) takePrimordials() {
	for _, k := range []struct {
		dst *js.Value
		key string
	}{
		{&p.arrayCtor, "Array"}, {&p.arrayForEach, "ArrayPrototypeForEach"}, {&p.arrayMap, "ArrayPrototypeMap"},
		{&p.fnCall, "FunctionPrototypeCall"}, {&p.freeze, "ObjectFreeze"}, {&p.setProto, "ObjectSetPrototypeOf"},
		{&p.defineProperties, "ObjectDefineProperties"}, {&p.defineProperty, "ObjectDefineProperty"},
		{&p.ownKeys, "ReflectOwnKeys"}, {&p.getOwnDesc, "ReflectGetOwnPropertyDescriptor"},
		{&p.reflectDefine, "ReflectDefineProperty"}, {&p.reflectGet, "ReflectGet"}, {&p.reflectSet, "ReflectSet"},
		{&p.promise, "Promise"}, {&p.promiseThen, "PromisePrototypeThen"}, {&p.promiseResolve, "PromiseResolve"},
		{&p.regExp, "RegExp"}, {&p.regExpExec, "RegExpPrototypeExec"}, {&p.symbolSpecies, "SymbolSpecies"},
		{&p.getFlags, "RegExpPrototypeGetFlags"},
	} {
		*k.dst = p.keep(p.o, k.key)
	}
	for i, h := range hardened {
		p.getters[i] = p.keep(p.o, h.getter)
	}
	for _, key := range []string{"configurable", "value"} {
		k, err := p.r.PropKey(key)
		p.fail(err)
		p.descKeys = append(p.descKeys, k)
	}
}

// A copyMode is how copy takes a function.
type copyMode int

const (
	renamed   copyMode = iota // copyPropsRenamed: as it is, its Apply bound to the source
	bound                     // copyPropsRenamedBound: bound to the source, as its Apply
	uncurried                 // copyPrototype: uncurried, its Apply taking this first
)

// copy copies src's own properties to primordials, renamed with prefix (copyPropsRenamed,
// copyPropsRenamedBound and copyPrototype).
func (p *primordials) copy(src js.Value, prefix string, mode copyMode) {
	if p.err != nil {
		return
	}
	keys, err := src.OwnPropertyNames(0, false)
	if err != nil {
		p.fail(err)
		return
	}
	for _, key := range keys {
		newKey := renamedKey(key)
		d, _, err := src.OwnPropertyDescriptor(key)
		if err != nil {
			p.fail(err)
			return
		}
		if d.Accessor {
			p.copyAccessor(prefix, newKey, d)
			continue
		}
		value := d.Value
		if mode != renamed && value.TypeOf() == "function" {
			if mode == bound {
				value = p.callOf(p.bind, d.Value, src)
			} else {
				value = p.callOf(p.bind, p.call, d.Value)
			}
		}
		name := prefix + newKey
		if p.err == nil {
			p.fail(p.o.DefineDataProperty(name, value, d.Writable, d.Enumerable, d.Configurable))
		}
		if varargsMethods[name] {
			var apply js.Value
			if mode == uncurried {
				apply = p.callOf(p.bind, p.apply, d.Value)
			} else {
				apply = p.callOf(p.bind, p.apply, d.Value, src)
			}
			if p.err == nil {
				p.fail(p.o.DefineDataProperty(name+"Apply", apply, false, false, false))
			}
		}
		if p.err != nil {
			return
		}
	}
}

// copyAccessor is copyAccessor: the halves of an accessor, uncurried.
func (p *primordials) copyAccessor(prefix, key string, d js.PropertyDescriptor) {
	get := p.callOf(p.bind, p.call, d.Get)
	if p.err == nil {
		p.fail(p.o.DefineDataProperty(prefix+"Get"+key, get, false, d.Enumerable, false))
	}
	if d.Set.IsUndefined() {
		return
	}
	set := p.callOf(p.bind, p.call, d.Set)
	if p.err == nil {
		p.fail(p.o.DefineDataProperty(prefix+"Set"+key, set, false, d.Enumerable, false))
	}
}

// renamedKey is getNewKey: a symbol's description past "Symbol." after "Symbol", or a string with
// its first letter upper case.
func renamedKey(key js.Value) string {
	s := key.String()
	if key.IsSymbol() {
		desc := s[len("Symbol(") : len(s)-1]
		return "Symbol" + strings.ToUpper(desc[7:8]) + desc[8:]
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// scope is a closure's scope object.
func (p *primordials) scope(x *goutil.Run, kv ...any) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	v, err := p.l.Scope(kv...)
	x.Fail(err)
	return v
}

// in is key in o, at line:col.
func in(x *goutil.Run, line, col int, key, o js.Value) bool {
	return x.Do(line, col, func() (js.Value, error) {
		ok, err := o.Has(key)
		return x.Bool(ok), err
	}).ToBoolean()
}

// uncurry is uncurryThis(fn) at line:col.
func (p *primordials) uncurry(x *goutil.Run, line, col int, fn js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return p.r.Call(p.bind, p.call, fn) })
}

// spread is { __proto__: null, ...v } at line:col.
func (p *primordials) spread(x *goutil.Run, line, col int, v js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		o, err := p.r.NewObjectWithPrototype(p.null)
		if err != nil {
			return js.Value{}, err
		}
		return o, o.CopyDataProperties(v)
	})
}

// safeIterator is createSafeIterator(factory, next): a class of iterators over what factory makes
// of an iterable, each step next of it.
func (p *primordials) safeIterator(factory, next js.Value) (js.Value, error) {
	scope, err := p.l.Scope("factory", factory, "next", next)
	if err != nil {
		return js.Value{}, err
	}
	init, err := p.l.Closure(&p.iterInit, "SafeIterator", 1, p.iteratorInit, scope, false)
	if err != nil {
		return js.Value{}, err
	}
	class, err := goutil.ClassFrom(p.r, "SafeIterator", 1, init)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := class.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	nextFn, err := p.l.Closure(&p.iterNext, "next", 0, p.iteratorNext, scope, false)
	if err != nil {
		return js.Value{}, err
	}
	self, err := p.l.Closure(&p.iterSelf, "[Symbol.iterator]", 0, iteratorSelf, js.Value{}, false)
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		key any
		fn  js.Value
	}{{"next", nextFn}, {p.symbolIterator, self}} {
		if err := proto.DefineDataProperty(m.key, m.fn, true, false, true); err != nil {
			return js.Value{}, err
		}
	}
	if err := proto.SetPrototype(p.null); err != nil {
		return js.Value{}, err
	}
	if err := proto.SetIntegrityLevel(true); err != nil {
		return js.Value{}, err
	}
	return class, class.SetIntegrityLevel(true)
}

// iteratorInit is a SafeIterator's constructor: this._iterator = factory(iterable).
func (p *primordials) iteratorInit(c js.FunctionCall) (js.Value, error) {
	this := c.This
	x := &goutil.Run{L: p.l, F: p.f, Name: "SafeIterator", Ctor: true}
	err := p.f.Construct("SafeIterator", 329, 24, this, func() error {
		it := x.Call(329, 24, p.l.Var(c.Data, "factory"), js.Value{}, "factory", c.Argument(0))
		x.Set(329, 22, this, "_iterator", it)
		return x.Err
	})
	return this, err
}

// iteratorNext is a SafeIterator's next(): next(this._iterator).
func (p *primordials) iteratorNext(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "next", 332, 14, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		it := x.Get(332, 24, c.This, "_iterator")
		return x.Call(332, 14, p.l.Var(c.Data, "next"), js.Value{}, "next", it)
	})
}

// iteratorSelf is a SafeIterator's [SymbolIterator]().
func iteratorSelf(c js.FunctionCall) (js.Value, error) { return c.This, nil }

// iteratorWrap is the method makeSafe puts in place of one that makes an iterator: function() {
// return new SafeIterator(this); }.
func (p *primordials) iteratorWrap(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 384, 20, c.This, p.l.Var(c.Data, "self"), func(x *goutil.Run) js.Value {
		return x.Construct(384, 20, p.l.Var(c.Data, "SafeIterator"), c.This)
	})
}

// makeSafe is makeSafe(unsafe, safe): safe given unsafe's members, its iterators safe ones, then
// frozen.
func (p *primordials) makeSafe(this, unsafe, safe js.Value) (js.Value, error) {
	return p.l.In(p.f, "makeSafe", 368, 32, this, p.makeSafeFn, func(x *goutil.Run) js.Value {
		if in(x, 368, 22, p.symbolIterator, x.Get(368, 32, unsafe, "prototype")) {
			dummy := x.Construct(369, 19, unsafe)
			scope := p.scope(x, "unsafe", unsafe, "safe", safe, "dummy", dummy, "next", js.Value{})
			keys := x.Prim(372, 27, p.ownKeys, x.Get(372, 49, unsafe, "prototype"))
			x.Prim(372, 5, p.arrayForEach, keys, x.Closure(&p.safeKey, "", 1, p.makeSafeKey, scope, false))
		} else {
			src, dest := x.Get(391, 22, unsafe, "prototype"), x.Get(391, 38, safe, "prototype")
			x.Do(391, 5, func() (js.Value, error) { return js.Value{}, p.copyProps(src, dest) })
		}
		x.Do(393, 3, func() (js.Value, error) { return js.Value{}, p.copyProps(unsafe, safe) })
		x.Prim(395, 3, p.setProto, x.Get(395, 29, safe, "prototype"), p.null)
		x.Prim(396, 3, p.freeze, x.Get(396, 21, safe, "prototype"))
		x.Prim(397, 3, p.freeze, safe)
		return safe
	})
}

// makeSafeKey is makeSafe's callback for each key of unsafe.prototype.
func (p *primordials) makeSafeKey(c js.FunctionCall) (js.Value, error) {
	key, s := c.Argument(0), c.Data
	return p.l.In(p.f, "", 373, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		unsafe, safe := p.l.Var(s, "unsafe"), p.l.Var(s, "safe")
		if x.Prim(373, 12, p.getOwnDesc, x.Get(373, 49, safe, "prototype"), key).ToBoolean() || x.Err != nil {
			return js.Value{}
		}
		desc := x.Prim(374, 22, p.getOwnDesc, x.Get(374, 61, unsafe, "prototype"), key)
		if x.Get(376, 23, desc, "value").TypeOf() == "function" &&
			goutil.IsNumber(x.Get(377, 22, x.Get(377, 16, desc, "value"), "length"), 0) {
			dummy := p.l.Var(s, "dummy")
			made := x.Prim(378, 30, p.fnCall, x.Get(378, 57, desc, "value"), dummy)
			if x.Err == nil && made.IsNullish() {
				made = x.Object()
			}
			if in(x, 378, 26, p.symbolIterator, made) {
				createIterator := p.uncurry(x, 380, 34, x.Get(380, 51, desc, "value"))
				next := p.l.Var(s, "next")
				if next.IsNullish() {
					it := x.Call(381, 32, createIterator, js.Value{}, "createIterator", dummy)
					next = p.uncurry(x, 381, 20, x.Get(381, 54, it, "next"))
					if x.Err == nil {
						x.Fail(p.l.Set(s, "next", next))
					}
				}
				class := x.Do(382, 32, func() (js.Value, error) { return p.safeIterator(createIterator, next) })
				x.Set(383, 22, desc, "value", p.iteratorMethod(x, class))
			}
		}
		literal := p.spread(x, 387, 71, desc)
		x.Prim(387, 9, p.reflectDefine, x.Get(387, 36, safe, "prototype"), key, literal)
		return js.Value{}
	})
}

// iteratorMethod is a function of iteratorWrap's, for SafeIterator class.
func (p *primordials) iteratorMethod(x *goutil.Run, class js.Value) js.Value {
	scope := p.scope(x, "SafeIterator", class, "self", js.Value{})
	fn := x.Closure(&p.iterWrap, "", 0, p.iteratorWrap, scope, true)
	if x.Err == nil {
		x.Fail(p.l.Set(scope, "self", fn))
	}
	return fn
}

// copyProps is copyProps(src, dest): src's own properties that dest has not.
func (p *primordials) copyProps(src, dest js.Value) error {
	_, err := p.l.In(p.f, "copyProps", 354, 25, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		keys := x.Prim(354, 25, p.ownKeys, src)
		scope := p.scope(x, "src", src, "dest", dest)
		x.Prim(354, 3, p.arrayForEach, keys, x.Closure(&p.copyKey, "", 1, p.copyPropsKey, scope, false))
		return js.Value{}
	})
	return err
}

// copyPropsKey is copyProps' callback for each key of src.
func (p *primordials) copyPropsKey(c js.FunctionCall) (js.Value, error) {
	key, s := c.Argument(0), c.Data
	return p.l.In(p.f, "", 355, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		dest := p.l.Var(s, "dest")
		if x.Prim(355, 10, p.getOwnDesc, dest, key).ToBoolean() || x.Err != nil {
			return js.Value{}
		}
		literal := p.spread(x, 359, 28, x.Prim(359, 31, p.getOwnDesc, p.l.Var(s, "src"), key))
		x.Prim(356, 7, p.reflectDefine, dest, key, literal)
		return js.Value{}
	})
}

// safeClass is makeSafe(base, class name extends base { constructor(arg) { super(arg); } }), its
// super call at line:col.
func (p *primordials) safeClass(name string, base js.Value, line, col int) (js.Value, error) {
	base = base.Keep()
	class, err := goutil.Subclass(p.r, name, 1, base, p.r.NewScopedFunction, func(c js.FunctionCall) (out js.Value, err error) {
		err = p.f.Construct(name, line, col, js.Value{}, func() (err error) {
			out, err = p.r.Construct(base, c.NewTarget, c.Argument(0))
			return err
		})
		return out, err
	})
	if err != nil {
		return js.Value{}, err
	}
	return p.makeSafe(js.Value{}, base, class)
}

// promiseFinally is SafePromisePrototypeFinally(thisPromise, onFinally).
func (p *primordials) promiseFinally(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 467, 3, c.This, p.finallyFn, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "thisPromise", c.Argument(0), "onFinally", c.Argument(1))
		return x.Construct(467, 3, p.promise, x.Closure(&p.finallyExec, "", 2, p.finallyExecutor, scope, false))
	})
}

// finallyExecutor is (a, b) => new SafePromise((a, b) => PromisePrototypeThen(thisPromise, a,
// b)).finally(onFinally).then(a, b).
func (p *primordials) finallyExecutor(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 468, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		inner := x.Construct(468, 5, p.safePromise, x.Closure(&p.finallyThen, "", 2, p.finallyThenExecutor, c.Data, false))
		finally := x.Get(469, 8, inner, "finally")
		settled := x.CallFn(469, 8, finally, inner, "(intermediate value).finally", p.l.Var(c.Data, "onFinally"))
		then := x.Get(470, 8, settled, "then")
		return x.CallFn(470, 8, then, settled, "(intermediate value).finally(...).then", c.Argument(0), c.Argument(1))
	})
}

func (p *primordials) finallyThenExecutor(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 468, 31, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Prim(468, 31, p.promiseThen, p.l.Var(c.Data, "thisPromise"), c.Argument(0), c.Argument(1))
	})
}

// A combinator is SafePromiseAll, -AllSettled, -Any or -Race: (promises, mapFn) => new Promise((a,
// b) => SafePromise[method](arrayToSafePromiseIterable(promises, mapFn)).then(a, b)), the executor
// on line, SafePromise[method] at col, arrayToSafePromiseIterable at iter and then at then.
type combinator struct {
	p                     *primordials
	method                string
	line, col, iter, then int
	fn                    js.Value
	exec                  *js.FunctionTemplate
}

func (p *primordials) combinator(method string, line, col, iter, then int) js.Value {
	k := &combinator{p: p, method: method, line: line, col: col, iter: iter, then: then}
	k.fn = p.method("", 2, k.run)
	return k.fn
}

func (k *combinator) run(c js.FunctionCall) (js.Value, error) {
	p := k.p
	return p.l.In(p.f, "", k.line-1, 3, c.This, k.fn, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "promises", c.Argument(0), "mapFn", c.Argument(1))
		return x.Construct(k.line-1, 3, p.promise, x.Closure(&k.exec, "", 2, k.executor, scope, false))
	})
}

func (k *combinator) executor(c js.FunctionCall) (js.Value, error) {
	p := k.p
	return p.l.In(p.f, "", k.line, k.col, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		method := x.Get(k.line, k.col, p.safePromise, k.method)
		iterable := x.Do(k.line, k.iter, func() (js.Value, error) {
			return p.toSafeIterable(p.l.Var(c.Data, "promises"), p.l.Var(c.Data, "mapFn"))
		})
		combined := x.CallFn(k.line, k.col, method, p.safePromise, "SafePromise."+k.method, iterable)
		then := x.Get(k.line, k.then, combined, "then")
		return x.CallFn(k.line, k.then, then, combined, "SafePromise."+k.method+"(...).then", c.Argument(0), c.Argument(1))
	})
}

// toSafeIterable is arrayToSafePromiseIterable(promises, mapFn): a SafeArrayIterator over a
// SafePromise of each promise, or of what mapFn makes of it.
func (p *primordials) toSafeIterable(promises, mapFn js.Value) (js.Value, error) {
	return p.l.In(p.f, "arrayToSafePromiseIterable", 480, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		each := x.Closure(&p.toSafe, "", 2, p.toSafePromise, p.scope(x, "mapFn", mapFn), false)
		return x.Construct(479, 3, p.safeArrayIterator, x.Prim(480, 5, p.arrayMap, promises, each))
	})
}

// toSafePromise is (promise, i) => new SafePromise((a, b) => PromisePrototypeThen(mapFn == null ?
// promise : mapFn(promise, i), a, b)).
func (p *primordials) toSafePromise(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 483, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "mapFn", p.l.Var(c.Data, "mapFn"), "promise", c.Argument(0), "i", c.Argument(1))
		return x.Construct(483, 9, p.safePromise, x.Closure(&p.toSafeExec, "", 2, p.toSafeExecutor, scope, false))
	})
}

func (p *primordials) toSafeExecutor(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 483, 35, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		promise := p.l.Var(c.Data, "promise")
		if mapFn := p.l.Var(c.Data, "mapFn"); !p.looseNull(mapFn) {
			promise = x.Call(483, 82, mapFn, js.Value{}, "mapFn", promise, p.l.Var(c.Data, "i"))
		}
		return x.Prim(483, 35, p.promiseThen, promise, c.Argument(0), c.Argument(1))
	})
}

// looseNull is v == null.
func (p *primordials) looseNull(v js.Value) bool {
	if v.IsNullish() {
		return true
	}
	if !v.IsObject() {
		return false
	}
	eq, err := p.r.Equals(v, p.null)
	return err == nil && eq
}

// element is `mapFn != null ? mapFn(promises[i], i) : promises[i]` on line: mapFn called at call,
// promises[i] read at get, or at bare with no mapFn.
func (p *primordials) element(x *goutil.Run, line, call, get, bare int, promises, mapFn, i js.Value) js.Value {
	if p.looseNull(mapFn) {
		return x.GetK(line, bare, promises, i)
	}
	return x.Call(line, call, mapFn, js.Value{}, "mapFn", x.GetK(line, get, promises, i), i)
}

// allArrayLike is SafePromiseAllReturnArrayLike(promises, mapFn).
func (p *primordials) allArrayLike(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 510, 3, c.This, p.arrayLikeFn, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "promises", c.Argument(0), "mapFn", c.Argument(1))
		return x.Construct(510, 3, p.promise, x.Closure(&p.arrayLikeExec, "", 2, p.arrayLikeExecutor, scope, false))
	})
}

func (p *primordials) arrayLikeExecutor(c js.FunctionCall) (js.Value, error) {
	resolve, reject := c.Argument(0), c.Argument(1)
	return p.l.In(p.f, "", 511, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		promises, mapFn := p.l.Var(c.Data, "promises"), p.l.Var(c.Data, "mapFn")
		length := x.Do(511, 13, func() (js.Value, error) { return goutil.Destructure(p.r, promises, "length", "promises") })
		returnVal := x.Prim(513, 23, p.arrayCtor, length)
		x.Prim(514, 5, p.setProto, returnVal, p.null)
		if x.Err == nil && goutil.IsNumber(length, 0) {
			x.Call(515, 23, resolve, js.Value{}, "resolve", returnVal)
		}
		shared := p.scope(x, "returnVal", returnVal, "resolve", resolve, "pendingPromises", length)
		for i := 0; x.Err == nil; i++ {
			at := x.Number(float64(i))
			if !x.Lt(518, 23, at, length) {
				break
			}
			promise := x.Prim(520, 28, p.promiseResolve, p.element(x, 519, 39, 53, 71, promises, mapFn, at))
			settle := x.Closure(&p.arrayLikeSettle, "", 1, p.arrayLikeSettled, p.scope(x, "i", at, "s", shared), false)
			x.Prim(520, 7, p.promiseThen, promise, settle, reject)
		}
		return js.Value{}
	})
}

// arrayLikeSettled is (result) => { returnVal[i] = result; if (--pendingPromises === 0)
// resolve(returnVal); }.
func (p *primordials) arrayLikeSettled(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 521, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := p.l.Var(c.Data, "s")
		returnVal := p.l.Var(s, "returnVal")
		x.SetK(521, 22, returnVal, p.l.Var(c.Data, "i"), c.Argument(0))
		if p.countDown(x, 522, 13, s) {
			x.Call(522, 38, p.l.Var(s, "resolve"), js.Value{}, "resolve", returnVal)
		}
		return js.Value{}
	})
}

// countDown is --pendingPromises === 0, s the scope holding pendingPromises.
func (p *primordials) countDown(x *goutil.Run, line, col int, s js.Value) bool {
	n := x.Dec(line, col, p.l.Var(s, "pendingPromises"))
	if x.Err != nil {
		return false
	}
	x.Fail(p.l.Set(s, "pendingPromises", n))
	return x.Err == nil && goutil.IsNumber(n, 0)
}

// allVoid is SafePromiseAllReturnVoid(promises, mapFn).
func (p *primordials) allVoid(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 536, 3, c.This, p.voidFn, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "promises", c.Argument(0), "mapFn", c.Argument(1))
		return x.Construct(536, 3, p.promise, x.Closure(&p.voidExec, "", 2, p.voidExecutor, scope, false))
	})
}

func (p *primordials) voidExecutor(c js.FunctionCall) (js.Value, error) {
	resolve, reject := c.Argument(0), c.Argument(1)
	return p.l.In(p.f, "", 537, 36, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		promises, mapFn := p.l.Var(c.Data, "promises"), p.l.Var(c.Data, "mapFn")
		pending := x.Get(537, 36, promises, "length")
		if x.Err == nil && goutil.IsNumber(pending, 0) {
			x.Call(538, 32, resolve, js.Value{}, "resolve")
		}
		scope := p.scope(x, "pendingPromises", pending, "resolve", resolve)
		onFulfilled := x.Closure(&p.onFulfilled, "onFulfilled", 0, p.voidSettled, scope, false)
		for i := 0; x.Err == nil; i++ {
			at := x.Number(float64(i))
			if !x.Lt(544, 23, at, x.Get(544, 34, promises, "length")) {
				break
			}
			promise := x.Prim(546, 28, p.promiseResolve, p.element(x, 545, 39, 53, 71, promises, mapFn, at))
			x.Prim(546, 7, p.promiseThen, promise, onFulfilled, reject)
		}
		return js.Value{}
	})
}

// voidSettled is onFulfilled: () => { if (--pendingPromises === 0) { resolve(); } }.
func (p *primordials) voidSettled(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "onFulfilled", 540, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if p.countDown(x, 540, 11, c.Data) {
			x.Call(541, 9, p.l.Var(c.Data, "resolve"), js.Value{}, "resolve")
		}
		return js.Value{}
	})
}

// allSettledVoid is SafePromiseAllSettledReturnVoid(promises, mapFn).
func (p *primordials) allSettledVoid(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "", 571, 68, c.This, p.settledVoidFn, func(x *goutil.Run) js.Value {
		scope := p.scope(x, "promises", c.Argument(0), "mapFn", c.Argument(1))
		return x.Construct(571, 68, p.promise, x.Closure(&p.settledExec, "", 1, p.settledVoidExecutor, scope, false))
	})
}

func (p *primordials) settledVoidExecutor(c js.FunctionCall) (js.Value, error) {
	resolve := c.Argument(0)
	return p.l.In(p.f, "", 572, 34, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		promises, mapFn := p.l.Var(c.Data, "promises"), p.l.Var(c.Data, "mapFn")
		pending := x.Get(572, 34, promises, "length")
		if x.Err == nil && goutil.IsNumber(pending, 0) {
			x.Call(573, 30, resolve, js.Value{}, "resolve")
		}
		scope := p.scope(x, "pendingPromises", pending, "resolve", resolve)
		onSettle := x.Closure(&p.onSettle, "onSettle", 0, p.settledVoidSettled, scope, false)
		for i := 0; x.Err == nil; i++ {
			at := x.Number(float64(i))
			if !x.Lt(577, 21, at, x.Get(577, 32, promises, "length")) {
				break
			}
			promise := x.Prim(579, 26, p.promiseResolve, p.element(x, 578, 37, 51, 69, promises, mapFn, at))
			x.Prim(579, 5, p.promiseThen, promise, onSettle, onSettle)
		}
		return js.Value{}
	})
}

// settledVoidSettled is onSettle: () => { if (--pendingPromises === 0) resolve(); }.
func (p *primordials) settledVoidSettled(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "onSettle", 575, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if p.countDown(x, 575, 9, c.Data) {
			x.Call(575, 34, p.l.Var(c.Data, "resolve"), js.Value{}, "resolve")
		}
		return js.Value{}
	})
}

// makeSplitter makes RegExpLikeForStringSplitting, the species hardenRegExp gives a pattern's
// split, and keeps RegExp.prototype's methods hardenRegExp puts on a pattern.
func (p *primordials) makeSplitter() {
	r := p.r
	regExpProto := p.get(p.regExp, "prototype")
	p.originals[0] = p.keep(regExpProto, "exec")
	for i, name := range []string{"match", "matchAll", "replace", "search", "split"} {
		if p.err != nil {
			return
		}
		sym, err := r.Symbol(name)
		if err != nil {
			p.fail(err)
			return
		}
		original, err := regExpProto.GetKey(sym)
		p.fail(err)
		p.symbols[i], p.originals[i+1] = sym.Keep(), original.Keep()
	}
	if p.err != nil {
		return
	}
	p.splitter = p.made(goutil.Class(r, "RegExpLikeForStringSplitting", 0, r.NewScopedFunction, p.splitterInit))
	proto := p.get(p.splitter, "prototype")
	get := p.method("get lastIndex", 0, p.splitterLastIndex)
	set := p.method("set lastIndex", 1, p.splitterSetLastIndex)
	exec := p.method("exec", 0, p.splitterExec)
	if p.err != nil {
		return
	}
	p.fail(proto.DefineAccessorProperty("lastIndex", get, set, false, true))
	if p.err == nil {
		p.fail(proto.DefineDataProperty("exec", exec, true, false, true))
	}
	if p.err == nil {
		p.fail(proto.SetPrototype(p.null))
	}
}

// splitterInit is RegExpLikeForStringSplitting's constructor: this.#regex = ReflectConstruct(RegExp,
// arguments).
func (p *primordials) splitterInit(c js.FunctionCall) (js.Value, error) {
	this := c.This
	err := p.f.Construct("RegExpLikeForStringSplitting", 622, 19, this, func() error {
		re, err := p.r.Construct(p.regExp, p.regExp, c.Arguments...)
		if err != nil {
			return err
		}
		return this.SetPrivate(regexMember, re)
	})
	return this, err
}

func (p *primordials) splitterLastIndex(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "get lastIndex", 626, 28, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		re := x.PrivateGet(626, 28, c.This, regexMember, "#regex")
		return x.Prim(626, 12, p.reflectGet, re, x.Str("lastIndex"))
	})
}

func (p *primordials) splitterSetLastIndex(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "set lastIndex", 629, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		re := x.PrivateGet(629, 21, c.This, regexMember, "#regex")
		x.Prim(629, 5, p.reflectSet, re, x.Str("lastIndex"), c.Argument(0))
		return js.Value{}
	})
}

func (p *primordials) splitterExec(c js.FunctionCall) (js.Value, error) {
	return p.l.In(p.f, "exec", 633, 59, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		re := x.PrivateGet(633, 59, c.This, regexMember, "#regex")
		return x.Do(633, 12, func() (js.Value, error) { return p.r.Call(p.originals[0], re, c.Arguments...) })
	})
}

// harden is hardenRegExp(pattern): pattern given RegExp.prototype's methods and its flags as own
// values, and a constructor whose species splits with a RegExpLikeForStringSplitting.
func (p *primordials) harden(c js.FunctionCall) (js.Value, error) {
	pattern := c.Argument(0)
	return p.l.In(p.f, "hardenRegExp", 643, 3, c.This, p.hardenFn, func(x *goutil.Run) js.Value {
		props := x.Object()
		for i, sym := range p.symbols {
			literal(x, props, sym, p.descriptor(x, p.originals[i+1]))
		}
		species := x.Object()
		literal(x, species, p.symbolSpecies, p.splitter)
		literal(x, props, x.Str("constructor"), p.descriptor(x, species))
		for i, h := range hardened {
			if i == 1 {
				literal(x, props, x.Str("exec"), p.descriptor(x, p.originals[0]))
			}
			literal(x, props, x.Str(h.key), p.descriptor(x, x.Prim(h.line, 14, p.getters[i], pattern)))
		}
		x.Prim(643, 3, p.defineProperties, pattern, props)
		flags := p.descriptor(x, x.Prim(725, 12, p.getFlags, pattern))
		x.Prim(722, 3, p.defineProperty, pattern, x.Str("flags"), flags)
		return pattern
	})
}

// literal is the property key: v of the object literal o.
func literal(x *goutil.Run, o, key, v js.Value) {
	if x.Err == nil {
		x.Fail(o.DefineDataProperty(key, v, true, true, true))
	}
}

// descriptor is { __proto__: null, configurable: true, value: v }.
func (p *primordials) descriptor(x *goutil.Run, v js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	o, err := p.r.NewObjectWith(p.null, p.descKeys, []js.Value{x.Bool(true), v})
	x.Fail(err)
	return o
}

// search is SafeStringPrototypeSearch(str, regexp): where regexp first matches in str, from the
// start, or -1.
func (p *primordials) search(c js.FunctionCall) (js.Value, error) {
	str, regexp := c.Argument(0), c.Argument(1)
	return p.l.In(p.f, "", 737, 20, c.This, p.searchFn, func(x *goutil.Run) js.Value {
		x.SetK(737, 20, regexp, x.Str("lastIndex"), x.Number(0))
		match := x.Prim(738, 17, p.regExpExec, regexp, str)
		if x.Err != nil || !match.ToBoolean() {
			return x.Number(-1)
		}
		return x.Get(739, 24, match, "index")
	})
}
