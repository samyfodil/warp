package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectDefineProperty", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "defineProperty"}}, Build: func(b *kbuild.B) { defineProperty(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ReflectDefineProperty", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "defineProperty"}}, Build: func(b *kbuild.B) { defineProperty(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeDefineGetter", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "__defineGetter__"}}, Build: func(b *kbuild.B) { defineAccessorHalf(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeDefineSetter", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "__defineSetter__"}}, Build: func(b *kbuild.B) { defineAccessorHalf(b, false) }})
}

// The fields ToPropertyDescriptor reads, in the order of the scratch words descFields leaves them in.
const (
	descValue = iota
	descWritable
	descEnumerable
	descConfigurable
	descGet
	descSet
	descCount
)

// descFields reads the fields of the descriptor object at desc as ToPropertyDescriptor does, with
// HasProperty and [[Get]] over its chain of plainLevel objects, into the kernel scratch: for field
// i, the word 3i is 1 when the descriptor has it, and the words 3i+1 and 3i+2 its value, undefined
// when it has not. An accessor a [[Get]] would call and a value in a shared box end the path at
// other. Nothing a read does is observable, so the order is free.
func descFields(b *kbuild.B, desc kbuild.V, other func()) (has func(int) kbuild.V, val func(int) kbuild.Pair) {
	word := func(i int) int32 { return int32(mem.HdrKernelScratch + 8*i) }
	data, acc := value.ResultSlot(value.ResultDataDesc)+1, value.ResultSlot(value.ResultAccessorDesc)+1
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), b.Const(descCount)), l.Break)
		slot := b.Var(realmSlot(b, data, i.Get()))
		b.If(b.GeU(i.Get(), b.Const(descGet)), func() { slot.Set(realmSlot(b, acc, b.Sub(i.Get(), b.Const(descGet)))) })
		f := chainField(b, desc, b.Load32(slot.Get(), cellBody), other)
		at := b.Mul(i.Get(), b.Const(24))
		b.Store64(at, word(0), f.has)
		b.Store64(at, word(1), f.v.Kind)
		b.Store64(at, word(2), f.v.Payload)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	zero := b.Const(0)
	has = func(i int) kbuild.V { return b.Load64(zero, word(3*i)) }
	val = func(i int) kbuild.Pair {
		return kbuild.Pair{Kind: b.Load64(zero, word(3*i+1)), Payload: b.Load64(zero, word(3*i+2))}
	}
	return has, val
}

// truthy is ToBoolean of v, a value read from the heap (so no value.KindSmi), when v is no string,
// BigInt or undetectable object, which end the path at other.
func truthy(b *kbuild.B, v kbuild.Pair, other func()) kbuild.C {
	b.If(b.Or2(b.Eq(v.Kind, b.Const(value.KindString)), b.Eq(v.Kind, b.Const(value.KindBigInt))), other)
	ifUndetectable(b, v, other)
	t := b.Var(b.Const(1))
	b.If(b.Or2(b.Eq(v.Kind, b.Const(value.KindUndefined)), b.Eq(v.Kind, b.Const(value.KindNull))), func() { t.Set(b.Const(0)) })
	b.If(b.And2(b.Eq(v.Kind, b.Const(value.KindBool)), b.Zero(v.Payload)), func() { t.Set(b.Const(0)) })
	b.If(b.Eq(v.Kind, b.Const(value.KindNumber)), func() {
		mag := b.And(v.Payload, b.Const(math.MaxInt64))
		b.If(b.GtU(b.Sub(mag, b.Const(1)), b.Const(math.Float64bits(math.Inf(1))-1)), func() { t.Set(b.Const(0)) })
	})
	return b.NonZero(t.Get())
}

// defineKey is the key k names when it is a propertyKey that is no private symbol nor a canonical
// numeric string, whose property an ordinary object keeps in its entries in the order added; any
// other k ends the path at other.
func defineKey(b *kbuild.B, k kbuild.Pair, other func()) kbuild.V {
	key := propertyKey(b, k, other)
	sym := b.Eq(k.Kind, b.Const(value.KindSymbol))
	b.If(b.And2(sym, b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.SymPrivateAux))))), other)
	b.If(b.And2(b.NotC(sym), b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.StrCanonNumeric))))), other)
	return key
}

// defineProperty is Object.defineProperty(o, key, attributes), and with reflect
// Reflect.defineProperty, of a plainObject o of no other flags than assignTargetFlags, by a
// propertyKey that is no private symbol nor a canonical numeric string, of attributes a plainObject
// whose fields descFields reads: a property o has not is appended (assignAppend) of the attributes
// the descriptor gives, each it lacks false, a data property's value undefined when it gives none,
// an accessor's functions in a new accessor cell; a configurable data property o has takes a data or
// generic descriptor's value when its attributes stay as they are. An invalid descriptor, a field
// truthy leaves to Go, and any other target, key, descriptor or define are the Go builtin's.
func defineProperty(b *kbuild.B, reflect bool) {
	which := uint64(coreout.WholeObjectDefineProperty)
	if reflect {
		which = uint64(coreout.WholeReflectDefineProperty)
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	b.If(b.LtU(b.Argc(), b.Const(3)), other)
	target := b.Arg(0)
	to := plainObject(b, target, other)
	b.If(b.NonZero(b.And(b.Load32(to, cellBody+value.ObjFlagsOff), b.Const(uint64(^uint32(assignTargetFlags))))), other)
	key := defineKey(b, b.Arg(1), other)
	desc := plainObject(b, b.Arg(2), other)
	d := readDescriptor(b, desc, other)
	assignBarrier(b, to)
	defineWith(b, to, key, d, other)
	if reflect {
		answerBool(b, b.Const(1))
	}
	b.Answer(target.Kind, target.Payload)
}

// descriptor is a descriptor object's fields as ToPropertyDescriptor reads them: has and val of
// descFields, whether it is an accessor's, and the attribute bits it gives and those it sets.
type descriptor struct {
	has      func(int) kbuild.V
	val      func(int) kbuild.Pair
	accessor kbuild.C
	given    kbuild.V
	set      kbuild.V
}

// readDescriptor reads the descriptor object at desc and ends the path at other for a descriptor
// that is invalid or has a field truthy leaves to Go.
func readDescriptor(b *kbuild.B, desc kbuild.V, other func()) descriptor {
	has, val := descFields(b, desc, other)
	accessor := b.NonZero(b.Or(has(descGet), has(descSet)))
	b.If(b.And2(accessor, b.NonZero(b.Or(has(descValue), has(descWritable)))), other)
	for _, f := range []int{descGet, descSet} {
		k := val(f).Kind
		b.If(b.And2(b.Ne(k, b.Const(value.KindUndefined)), b.Ne(k, b.Const(value.KindFunction))), other)
	}
	given, set := b.Var(b.Const(0)), b.Var(b.Const(0))
	for _, a := range []struct {
		field int
		bit   uint64
	}{{descWritable, value.PropWritable}, {descEnumerable, value.PropEnumerable}, {descConfigurable, value.PropConfigurable}} {
		b.If(b.NonZero(has(a.field)), func() {
			given.Set(b.Or(given.Get(), b.Const(a.bit)))
			b.If(truthy(b, val(a.field), other), func() { set.Set(b.Or(set.Get(), b.Const(a.bit))) })
		})
	}
	return descriptor{has: has, val: val, accessor: accessor, given: given.Get(), set: set.Get()}
}

// defineWith defines key on the plainObject at to from descriptor d as defineProperty does; the
// target's barrier is asked for before.
func defineWith(b *kbuild.B, to, key kbuild.V, d descriptor, other func()) {
	e := ownEntry(b, to, key)
	b.IfElse(b.NonZero(e), func() {
		f := b.Load32(e, value.PropFlagsOff)
		b.If(d.accessor, other)
		b.If(b.Ne(b.And(f, b.Const(value.PropAccessor|value.PropConfigurable)), b.Const(value.PropConfigurable)), other)
		b.If(b.Ne(b.Or(b.And(f, b.Not(d.given)), d.set), f), other)
		b.If(b.NonZero(d.has(descValue)), func() {
			v := d.val(descValue)
			b.Store64(e, value.PropValueOff, v.Kind)
			b.Store64(e, value.PropValueOff+8, v.Payload)
		})
	}, func() {
		v := d.val(descValue)
		kind, payload, attrs := b.Var(v.Kind), b.Var(v.Payload), b.Var(d.set)
		b.If(d.accessor, func() {
			kind.Set(b.Const(0))
			payload.Set(newAccessor(b, d.val(descGet), d.val(descSet)))
			attrs.Set(b.Or(d.set, b.Const(value.PropAccessor)))
		})
		assignAppend(b, to, key, kbuild.Pair{Kind: kind.Get(), Payload: payload.Get()}, attrs.Get(), other)
	})
}

// newAccessor is a new accessor cell of getter get and setter set, an accessor entry's payload
// (its kind 0).
func newAccessor(b *kbuild.B, get, set kbuild.Pair) kbuild.V {
	cell := allocCell(b, value.TagAccessor, b.Const(uint64(mem.CellHeaderSize+value.AccessorBodySize)))
	for _, half := range []struct {
		off int32
		fn  kbuild.Pair
	}{{value.AccessorGetterOff, get}, {value.AccessorSetterOff, set}} {
		b.Store64(cell, cellBody+half.off, half.fn.Kind)
		b.Store64(cell, cellBody+half.off+8, half.fn.Payload)
	}
	return cell
}

// defineAccessorHalf is Object.prototype.__defineGetter__(key, fn), and with getter false
// __defineSetter__: of this a plainObject of no other flags than assignTargetFlags, fn a function and
// key a propertyKey that is no private symbol nor a canonical numeric string, a property this has
// not appended as an enumerable, configurable accessor of fn and an undefined other half. A fn that
// is no function, which is a TypeError, and any other this, key or define are the Go builtin's.
func defineAccessorHalf(b *kbuild.B, getter bool) {
	which := uint64(coreout.WholeObjectPrototypeDefineSetter)
	if getter {
		which = uint64(coreout.WholeObjectPrototypeDefineGetter)
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	b.If(b.LtU(b.Argc(), b.Const(2)), other)
	to := plainObject(b, b.Recv(), other)
	b.If(b.NonZero(b.And(b.Load32(to, cellBody+value.ObjFlagsOff), b.Const(uint64(^uint32(assignTargetFlags))))), other)
	fn := b.Arg(1)
	b.If(b.Ne(fn.Kind, b.Const(value.KindFunction)), other)
	key := defineKey(b, b.Arg(0), other)
	assignBarrier(b, to)
	b.If(b.NonZero(ownEntry(b, to, key)), other)
	none := kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
	get, set := fn, none
	if !getter {
		get, set = none, fn
	}
	cell := newAccessor(b, get, set)
	assignAppend(b, to, key, kbuild.Pair{Kind: b.Const(0), Payload: cell}, b.Const(value.PropEnumerable|value.PropConfigurable|value.PropAccessor), other)
	b.AnswerKind(value.KindUndefined, b.Const(0))
}
