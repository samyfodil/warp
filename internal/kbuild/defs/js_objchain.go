package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ReflectHas", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "has"}}, Build: func(b *kbuild.B) { reflectLookup(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ReflectGet", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "get"}}, Build: func(b *kbuild.B) { reflectLookup(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeGetProto", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "get __proto__"}}, Build: protoGet})
	kbuild.Register(kbuild.Def{Name: "FunctionPrototypeHasInstance", Core: true, JS: []kbuild.Binding{{Holder: "Function.prototype", Name: "@@hasInstance"}}, Build: hasInstance})
}

// reflectLookup is Reflect.has(o, key), and with get Reflect.get(o, key [, receiver]), of an object
// whose prototype chain is of plainLevel objects (functions among them), by a chainKey that is no
// private symbol: whether a property of the key is on the chain; get answers the first one's value,
// undefined for none. A value that is no object is a TypeError. Any other object or key on the
// chain, an accessor get would call, and a value in a shared box are the Go builtin's.
func reflectLookup(b *kbuild.B, get bool) {
	which, name := uint64(coreout.WholeReflectHas), "has"
	if get {
		which, name = uint64(coreout.WholeReflectGet), "get"
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	nonObject(b, func() { b.Raise("TypeError", "Reflect."+name+" called on non-object") })
	b.If(b.LtU(b.Argc(), b.Const(2)), other)
	k := b.Arg(1)
	key := chainKey(b, k, other)
	b.If(b.And2(b.Eq(k.Kind, b.Const(value.KindSymbol)), b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.SymPrivateAux))))), other)
	obj := objRef(b, b.Arg(0).Payload)
	if get {
		v := chainGet(b, obj, key, other)
		b.Answer(v.Kind, v.Payload)
		return
	}
	at := b.Var(obj)
	b.Loop(func(l *kbuild.Loop) {
		o := at.Get()
		plainLevel(b, o, key, other)
		b.If(b.NonZero(anyOwnEntry(b, o, key, value.PropPrivate, 0)), func() { answerBool(b, b.Const(1)) })
		p := b.Load32(o, cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		at.Set(p)
	})
	answerBool(b, b.Const(0))
}

// plainLevel ends the path at other unless the object at obj is no namespace and keeps its own
// property of key, if any, in its entries, so no lookup of it runs code: an ordinaryCell object, or a
// function (a FuncCell) that defers none of its own properties or, deferring its length and name
// alone, is looked up by another key. A function's [[Get]] and [[HasProperty]] are ordinary.
func plainLevel(b *kbuild.B, obj, key kbuild.V, other func()) {
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(uint64(value.ObjModuleNamespace|value.ObjDeferredNamespace)))), other)
	cell := b.Load32(obj, cellBody+value.ObjInternalOff)
	b.If(b.NonZero(cell), func() {
		b.If(b.Ne(b.Load8(cell, 0), b.Const(uint64(value.TagFuncCell))), other)
		flags := b.Load32(cell, cellBody+value.FuncFlagsOff)
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.FuncFlagLazyTail)))), other)
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.FuncFlagLazyMeta)))), func() {
			b.If(b.Or2(b.Eq(key, b.Load32(b.Const(0), mem.HdrLengthKey)), b.Eq(key, b.Load32(b.Const(0), mem.HdrNameKey))), other)
		})
	})
}

// chainGet is [[Get]] of key on the object at obj, its prototype chain all plainLevel objects: the
// value of the first own property of the key, undefined for none. An accessor, which the get would
// call, and a value in a shared box end the path at other.
func chainGet(b *kbuild.B, obj, key kbuild.V, other func()) kbuild.Pair {
	return chainField(b, obj, key, other).v
}

// field is what HasProperty and [[Get]] find of a key: has is 1 when a property of it is on the
// chain, and v the value, undefined for none.
type field struct {
	has kbuild.V
	v   kbuild.Pair
}

// chainField is HasProperty and [[Get]] of key on the object at obj as chainGet reads it.
func chainField(b *kbuild.B, obj, key kbuild.V, other func()) field {
	has := b.Var(b.Const(0))
	kind := b.Var(b.Const(value.KindUndefined))
	payload := b.Var(b.Const(0))
	at := b.Var(obj)
	b.Loop(func(l *kbuild.Loop) {
		o := at.Get()
		plainLevel(b, o, key, other)
		e := anyOwnEntry(b, o, key, value.PropPrivate, 0)
		b.If(b.NonZero(e), func() {
			b.If(b.NonZero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropAccessor))), other)
			k := b.Load64(e, value.PropValueOff)
			b.If(b.Eq(k, b.Const(value.KindBox)), other)
			has.Set(b.Const(1))
			kind.Set(k)
			payload.Set(b.Load64(e, value.PropValueOff+8))
			l.Break()
		})
		p := b.Load32(o, cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		at.Set(p)
	})
	return field{has: has.Get(), v: kbuild.Pair{Kind: kind.Get(), Payload: payload.Get()}}
}

// protoGet is the getter of Object.prototype.__proto__: the prototype of this, an object that is no
// Proxy, or null. Any other this, which ToObject boxes or throws for, and a Proxy are the Go
// builtin's.
func protoGet(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeObjectPrototypeGetProto)) }
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), other)
	obj := objRef(b, this.Payload)
	b.If(isProxy(b, obj), other)
	p := b.Load32(obj, cellBody+value.ObjProtoOff)
	b.If(b.Zero(p), func() { b.AnswerKind(value.KindNull, b.Const(0)) })
	b.Answer(objectKindOf(b, p, other), p)
}

// hasInstance is Function.prototype[@@hasInstance](v), OrdinaryHasInstance(this, v), for this an
// ordinary function: false for a this that is no function or a v that is no object, else whether the
// object this's own data property "prototype" holds is on v's prototype chain. A bound or exotic
// function, a "prototype" that is no own data property holding an object (one a lazy function has
// not made yet among them: an accessor's entry holds no object kind, heap.EntryRaw), and a Proxy on
// v's chain are the Go builtin's.
func hasInstance(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeFunctionPrototypeHasInstance)) }
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.Ne(this.Kind, b.Const(value.KindFunction)), func() { answerBool(b, b.Const(0)) })
	c := objRef(b, this.Payload)
	cell := b.Load32(c, cellBody+value.ObjInternalOff)
	b.If(b.Or2(b.Zero(cell), b.Ne(b.Load8(cell, 0), b.Const(uint64(value.TagFuncCell)))), other)
	nonObject(b, func() { answerBool(b, b.Const(0)) })
	e := anyOwnEntry(b, c, b.Load32(b.Const(0), mem.HdrPrototypeKey), value.PropPrivate, 0)
	b.If(b.Zero(e), other)
	b.If(b.NotC(isObjectKind(b, b.Load64(e, value.PropValueOff))), other)
	target := objRef(b, b.Load64(e, value.PropValueOff+8))
	at := b.Var(objRef(b, b.Arg(0).Payload))
	b.Loop(func(l *kbuild.Loop) {
		b.If(isProxy(b, at.Get()), other)
		p := b.Load32(at.Get(), cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		b.If(b.Eq(p, target), func() { answerBool(b, b.Const(1)) })
		at.Set(p)
	})
	answerBool(b, b.Const(0))
}
