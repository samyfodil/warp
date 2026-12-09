package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectGetOwnPropertyDescriptor", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "getOwnPropertyDescriptor"}},
		Build: func(b *kbuild.B) { getOwnPropertyDescriptor(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ReflectGetOwnPropertyDescriptor", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "getOwnPropertyDescriptor"}},
		Build: func(b *kbuild.B) { getOwnPropertyDescriptor(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectIsExtensible", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "isExtensible"}},
		Build: func(b *kbuild.B) { isExtensible(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ReflectIsExtensible", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "isExtensible"}},
		Build: func(b *kbuild.B) { isExtensible(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectIsSealed", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "isSealed"}},
		Build: func(b *kbuild.B) { testIntegrity(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ObjectIsFrozen", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "isFrozen"}},
		Build: func(b *kbuild.B) { testIntegrity(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ReflectGetPrototypeOf", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "getPrototypeOf"}}, Build: reflectGetPrototypeOf})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeValueOf", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "valueOf"}}, Build: objectValueOf})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeIsPrototypeOf", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "isPrototypeOf"}}, Build: isPrototypeOf})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypePropertyIsEnumerable", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "propertyIsEnumerable"}},
		Build: propertyIsEnumerable})
}

// The bit positions of the property attributes.
const (
	writableShift     = 0
	enumerableShift   = 1
	configurableShift = 2
)

// nonObject runs end, which ends the path, when the call's first argument is missing or no object.
// The argument is read only once the count shows it is there.
func nonObject(b *kbuild.B, end func()) {
	b.If(b.Zero(b.Argc()), end)
	b.If(b.NotC(isObjectKind(b, b.Arg(0).Kind)), end)
}

// objRef is the cell of the object an object-kind payload names.
func objRef(b *kbuild.B, payload kbuild.V) kbuild.V { return b.And(payload, b.Const(0xffffffff)) }

// isProxy is whether the object at obj is a Proxy.
func isProxy(b *kbuild.B, obj kbuild.V) kbuild.C {
	cell := b.Var(b.Load32(obj, cellBody+value.ObjInternalOff))
	is := b.Var(b.Const(0))
	b.If(b.NonZero(cell.Get()), func() {
		b.If(b.Eq(b.Load8(cell.Get(), 0), b.Const(uint64(value.TagProxy))), func() { is.Set(b.Const(1)) })
	})
	return b.NonZero(is.Get())
}

// objectKindOf is the value kind of the object at obj, as the VM's refValue gives it: a function for
// a function, bound or wrapped function cell; a Proxy, callable as its target is, ends the path at
// proxy.
func objectKindOf(b *kbuild.B, obj kbuild.V, proxy func()) kbuild.V {
	k := b.Var(b.Const(value.KindObject))
	cell := b.Load32(obj, cellBody+value.ObjInternalOff)
	b.If(b.NonZero(cell), func() {
		tag := b.Load8(cell, 0)
		b.If(b.Or2(b.Eq(tag, b.Const(uint64(value.TagFuncCell))), b.Eq(tag, b.Const(uint64(value.TagBound))), b.Eq(tag, b.Const(uint64(value.TagWrappedFunc)))),
			func() { k.Set(b.Const(value.KindFunction)) })
		b.If(b.Eq(tag, b.Const(uint64(value.TagProxy))), proxy)
	})
	return k.Get()
}

// chainKey is the name a lookup of key k probes entries for: a symbol, or the interned ref of a
// string's text (internedRef), which for a text no property is named by names nothing. Any other key,
// and a string internedRef leaves to other, end the path at other.
func chainKey(b *kbuild.B, k kbuild.Pair, other func()) kbuild.V {
	key := b.Var(objRef(b, k.Payload))
	b.IfElse(b.Eq(k.Kind, b.Const(value.KindString)), func() { key.Set(internedRef(b, k.Payload, nil, other)) }, func() {
		b.If(b.Ne(k.Kind, b.Const(value.KindSymbol)), other)
	})
	return key.Get()
}

// propertyKey is key as the property key it is with no code run: a symbol, or a string that is
// interned; any other key ends the path at other.
func propertyKey(b *kbuild.B, k kbuild.Pair, other func()) kbuild.V {
	key := objRef(b, k.Payload)
	b.IfElse(b.Eq(k.Kind, b.Const(value.KindString)), func() {
		interned := b.And2(b.Eq(b.Load8(key, 0), b.Const(uint64(value.TagString))), b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.StrInterned)))))
		b.If(b.NotC(interned), other)
	}, func() {
		b.If(b.Ne(k.Kind, b.Const(value.KindSymbol)), other)
	})
	return key
}

// internedRef is the canonical ref of the text of string payload p: p itself when interned, else
// the intern index's entry for its bytes (mem.HdrInternHash, probed as heap.internHashLookup does:
// FNV-1a, linear probing, a hash hit confirmed by length and bytes). A rope is its left side when it
// was flattened. A text no name has ends the path at absent, or with absent nil gives its own ref,
// which names nothing; a rope not flat, and no index, end it at other.
func internedRef(b *kbuild.B, p kbuild.V, absent, other func()) kbuild.V {
	s := b.Var(objRef(b, p))
	b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(s.Get(), consRight)), other)
		s.Set(b.Load32(s.Get(), consLeft))
	})
	ref := b.Var(s.Get())
	b.If(b.Zero(b.And(b.Load16(s.Get(), strAux), b.Const(uint64(value.StrInterned)))), func() {
		ih := b.Load32(b.Const(0), mem.HdrInternHash)
		b.If(b.Zero(ih), other)
		n := b.Load32(s.Get(), cellBody)
		bytes := b.Add(s.Get(), b.Const(strBytes))
		h := b.Var(b.Const(fnvBasis))
		fnv(b, h, bytes, n)
		mask := b.Sub(b.Load32(ih, cellBody+value.IHCapOff), b.Const(1))
		at := b.Var(b.And(h.Get(), mask))
		left := b.Var(b.Load32(ih, cellBody+value.IHCapOff))
		b.Loop(func(l *kbuild.Loop) {
			miss := absent
			if miss == nil {
				miss = l.Break
			}
			b.If(b.Zero(left.Get()), miss)
			left.Set(b.Sub(left.Get(), b.Const(1)))
			bk := b.Add(ih, b.Add(b.Shl(at.Get(), 3), b.Const(cellBody+value.IHBucketsOff)))
			r := b.Load32(bk, value.IHRefOff)
			b.If(b.Zero(r), miss)
			b.If(b.And2(b.Eq(b.Load32(bk, value.IHHashOff), h.Get()), b.Eq(b.Load32(r, cellBody), n)), func() {
				b.If(bytesEq(b, b.Add(r, b.Const(strBytes)), bytes, n), func() {
					ref.Set(r)
					l.Break()
				})
			})
			at.Set(b.And(b.Add(at.Get(), b.Const(1)), mask))
		})
	})
	return ref.Get()
}

// plainObject is the object o names, when it is an ordinary object whose properties are all in its
// entries: not exotic (no internal cell), not a namespace, no shared slots. Its entries run on from its
// own cell into its extension cells, and one with a property index may have deleted entries
// (value.PropDeleted), which eachEntry and ownEntry skip; its properties hold their values (a shared
// box is a scope's, a namespace's, a mapped argument's or a private element's). Any other value ends
// the path at other.
func plainObject(b *kbuild.B, o kbuild.Pair, other func()) kbuild.V {
	b.If(b.Ne(o.Kind, b.Const(value.KindObject)), other)
	obj := objRef(b, o.Payload)
	exotic := b.Const(uint64(value.ObjModuleNamespace | value.ObjDeferredNamespace | value.ObjBoxedProps))
	b.If(b.Or2(b.NonZero(b.Load32(obj, cellBody+value.ObjInternalOff)), b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), exotic))), other)
	return obj
}

// entryPoll readies a walk of plainObject obj's entries by a path that has written nothing yet: it
// polls, as the Go builtins poll in theirs, and leaves obj to other past pollChunk entries (entryCap).
func entryPoll(b *kbuild.B, obj kbuild.V, other func()) {
	entryCap(b, obj, other)
	b.Poll()
}

// entryCap leaves a plainObject obj of more than pollChunk entries to other, the Go builtin, which
// polls on through them.
func entryCap(b *kbuild.B, obj kbuild.V, other func()) {
	b.If(b.GtU(b.Load32(obj, cellBody+value.ObjCountOff), b.Const(pollChunk)), other)
}

// eachEntry runs body on the address of each of the entries of plainObject obj that is a property,
// not a private element nor a deleted entry, in their order (heap.ForEachEntry): its own cell's,
// then each extension cell's.
func eachEntry(b *kbuild.B, obj kbuild.V, body func(e kbuild.V, l *kbuild.Loop)) {
	left := b.Var(b.Load32(obj, cellBody+value.ObjCountOff))
	at := b.Var(b.Add(obj, b.Const(cellBody+value.ObjEntriesOff)))
	n := b.Var(pyDirectCap(b, b.Load32(obj, cellSize)))
	next := b.Var(b.Load32(obj, cellBody+value.ObjNextOff))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(left.Get()), l.Break)
		b.If(b.Zero(n.Get()), func() {
			c := next.Get()
			b.If(b.Zero(c), l.Break)
			at.Set(b.Add(c, b.Const(cellBody+value.ExtEntriesOff)))
			next.Set(b.Load32(c, cellBody+value.ExtNextOff))
			n.Set(b.Const(value.ExtProps))
		})
		e := at.Get()
		at.Set(b.Add(e, b.Const(value.PropEntrySize)))
		n.Set(b.Sub(n.Get(), b.Const(1)))
		left.Set(b.Sub(left.Get(), b.Const(1)))
		b.If(b.Zero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropPrivate|value.PropDeleted))), func() { body(e, l) })
	})
}

// ownEntry is the address of plainObject obj's property key, 0 for none.
func ownEntry(b *kbuild.B, obj, key kbuild.V) kbuild.V {
	return anyOwnEntry(b, obj, key, value.PropPrivate, 0)
}

// getOwnPropertyDescriptor is Object.getOwnPropertyDescriptor(o, key), and with reflect
// Reflect.getOwnPropertyDescriptor(o, key), of a plainObject by a propertyKey: the property's
// descriptor object (FromPropertyDescriptor), or undefined. Any other object or key, a private
// symbol among them (its element, which eachEntry skips, has a descriptor), and an accessor with a
// bound getter, which may be a lazy data property's, are the Go builtin's.
func getOwnPropertyDescriptor(b *kbuild.B, reflect bool) {
	which := uint64(coreout.WholeObjectGetOwnPropertyDescriptor)
	if reflect {
		which = uint64(coreout.WholeReflectGetOwnPropertyDescriptor)
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	if reflect {
		nonObject(b, func() { b.Raise("TypeError", "Reflect.getOwnPropertyDescriptor called on non-object") })
	}
	b.If(b.LtU(b.Argc(), b.Const(2)), other)
	obj := plainObject(b, b.Arg(0), other)
	k := b.Arg(1)
	key := propertyKey(b, k, other)
	b.If(b.And2(b.Eq(k.Kind, b.Const(value.KindSymbol)), b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.SymPrivateAux))))), other)
	e := ownEntry(b, obj, key)
	b.If(b.Zero(e), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	b.AnswerKind(value.KindObject, descriptorObject(b, e, other))
}

// descriptorObject is the new descriptor object of the property at entry e (FromPropertyDescriptor).
// An accessor with a bound getter, which may be a lazy data property's, ends the path at other.
func descriptorObject(b *kbuild.B, e kbuild.V, other func()) kbuild.V {
	f := b.Load32(e, value.PropFlagsOff)
	attr := func(bit uint32, shift uint8) kbuild.Pair {
		return kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.ShrU(b.And(f, b.Const(uint64(bit))), shift)}
	}
	enumerable, configurable := attr(value.PropEnumerable, enumerableShift), attr(value.PropConfigurable, configurableShift)
	res := b.Var(b.Const(0))
	b.IfElse(b.NonZero(b.And(f, b.Const(value.PropAccessor))), func() {
		acc := objRef(b, b.Load64(e, value.PropValueOff+8))
		slot := func(off int32) kbuild.Pair {
			return kbuild.Pair{Kind: b.Load64(acc, cellBody+off), Payload: b.Load64(acc, cellBody+off+8)}
		}
		g, s := slot(value.AccessorGetterOff), slot(value.AccessorSetterOff)
		b.If(b.Eq(g.Kind, b.Const(value.KindFunction)), func() {
			cell := b.Load32(objRef(b, g.Payload), cellBody+value.ObjInternalOff)
			b.If(b.And2(b.NonZero(cell), b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagBound)))), other)
		})
		res.Set(newResult(b, value.ResultAccessorDesc, g, s, enumerable, configurable))
	}, func() {
		v := kbuild.Pair{Kind: b.Load64(e, value.PropValueOff), Payload: b.Load64(e, value.PropValueOff+8)}
		res.Set(newResult(b, value.ResultDataDesc, v, attr(value.PropWritable, writableShift), enumerable, configurable))
	})
	return res.Get()
}

// isExtensible is Object.isExtensible(o), and with reflect Reflect.isExtensible(o): whether an object
// that is not a Proxy may gain properties; false for a value that is no object, which Reflect's
// throws for. A Proxy is the Go builtin's.
func isExtensible(b *kbuild.B, reflect bool) {
	which := uint64(coreout.WholeObjectIsExtensible)
	if reflect {
		which = uint64(coreout.WholeReflectIsExtensible)
	}
	wholeAnswer(b)
	nonObject(b, func() {
		if reflect {
			b.Raise("TypeError", "Reflect.isExtensible called on non-object")
		} else {
			answerBool(b, b.Const(0))
		}
	})
	obj := objRef(b, b.Arg(0).Payload)
	b.If(isProxy(b, obj), func() { whole(b, which) })
	answerBool(b, b.Xor(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)), b.Const(value.ObjNonExtensible)))
}

// testIntegrity is Object.isSealed(o), and with frozen Object.isFrozen(o), of a plainObject: false
// while it is extensible, else whether no property is configurable and, frozen, no data property is
// writable. A value that is no object is sealed and frozen; any other object is the Go builtin's.
func testIntegrity(b *kbuild.B, frozen bool) {
	which := uint64(coreout.WholeObjectIsSealed)
	if frozen {
		which = uint64(coreout.WholeObjectIsFrozen)
	}
	wholeAnswer(b)
	nonObject(b, func() { answerBool(b, b.Const(1)) })
	obj := plainObject(b, b.Arg(0), func() { whole(b, which) })
	entryPoll(b, obj, func() { whole(b, which) })
	b.If(b.Zero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjNonExtensible))), func() { answerBool(b, b.Const(0)) })
	eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
		f := b.Load32(e, value.PropFlagsOff)
		b.If(b.NonZero(b.And(f, b.Const(value.PropConfigurable))), func() { answerBool(b, b.Const(0)) })
		if frozen {
			b.If(b.Eq(b.And(f, b.Const(value.PropAccessor|value.PropWritable)), b.Const(value.PropWritable)), func() { answerBool(b, b.Const(0)) })
		}
	})
	answerBool(b, b.Const(1))
}

// reflectGetPrototypeOf is Reflect.getPrototypeOf(o): the prototype of an object that is not a Proxy,
// or null. A value that is no object is a TypeError; a Proxy, or a prototype that is one, is the Go
// builtin's.
func reflectGetPrototypeOf(b *kbuild.B) {
	which := uint64(coreout.WholeReflectGetPrototypeOf)
	wholeAnswer(b)
	nonObject(b, func() { b.Raise("TypeError", "Reflect.getPrototypeOf called on non-object") })
	obj := objRef(b, b.Arg(0).Payload)
	b.If(isProxy(b, obj), func() { whole(b, which) })
	p := b.Load32(obj, cellBody+value.ObjProtoOff)
	b.If(b.Zero(p), func() { b.AnswerKind(value.KindNull, b.Const(0)) })
	b.Answer(objectKindOf(b, p, func() { whole(b, which) }), p)
}

// objectValueOf is Object.prototype.valueOf(): this, an object. Any other this, which ToObject boxes
// or throws for, is the Go builtin's.
func objectValueOf(b *kbuild.B) {
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { whole(b, uint64(coreout.WholeObjectPrototypeValueOf)) })
	b.Answer(this.Kind, this.Payload)
}

// isPrototypeOf is Object.prototype.isPrototypeOf(v): whether this, an object, is on the prototype
// chain of v; false for a v that is no object, before this is looked at. Any other this, and a chain
// with a Proxy on it, are the Go builtin's.
func isPrototypeOf(b *kbuild.B) {
	which := uint64(coreout.WholeObjectPrototypeIsPrototypeOf)
	wholeAnswer(b)
	nonObject(b, func() { answerBool(b, b.Const(0)) })
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { whole(b, which) })
	target := objRef(b, this.Payload)
	at := b.Var(objRef(b, b.Arg(0).Payload))
	b.Loop(func(l *kbuild.Loop) {
		b.If(isProxy(b, at.Get()), func() { whole(b, which) })
		p := b.Load32(at.Get(), cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		b.If(b.Eq(p, target), func() { answerBool(b, b.Const(1)) })
		at.Set(p)
	})
	answerBool(b, b.Const(0))
}

// propertyIsEnumerable is Object.prototype.propertyIsEnumerable(key) of a plainObject this by a
// propertyKey: whether this has the property and it is enumerable. Any other key or this is the Go
// builtin's.
func propertyIsEnumerable(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeObjectPrototypePropertyIsEnumerable)) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	key := propertyKey(b, b.Arg(0), other)
	e := ownEntry(b, plainObject(b, b.Recv(), other), key)
	b.If(b.Zero(e), func() { answerBool(b, b.Const(0)) })
	answerBool(b, b.ShrU(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropEnumerable)), enumerableShift))
}
