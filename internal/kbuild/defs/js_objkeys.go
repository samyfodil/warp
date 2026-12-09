package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// The own keys ownKeys lists.
const (
	keysNames = iota
	keysSymbols
	keysAll
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectGetOwnPropertyNames", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "getOwnPropertyNames"}},
		Build: func(b *kbuild.B) { ownKeys(b, keysNames) }})
	kbuild.Register(kbuild.Def{Name: "ObjectGetOwnPropertySymbols", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "getOwnPropertySymbols"}},
		Build: func(b *kbuild.B) { ownKeys(b, keysSymbols) }})
	kbuild.Register(kbuild.Def{Name: "ReflectOwnKeys", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "ownKeys"}},
		Build: func(b *kbuild.B) { ownKeys(b, keysAll) }})
	kbuild.Register(kbuild.Def{Name: "ReflectPreventExtensions", Core: true, JS: []kbuild.Binding{{Holder: "Reflect", Name: "preventExtensions"}},
		Build: reflectPreventExtensions})
}

// ownKeys is Object.getOwnPropertyNames(o), Object.getOwnPropertySymbols(o) or Reflect.ownKeys(o), by
// which, of a plainObject that never had an index key: an array of its own string keys, its symbol
// keys, or both, strings first, each in insertion order (OrdinaryOwnPropertyKeys). Any other value or
// object is the Go builtin's.
func ownKeys(b *kbuild.B, which int) {
	id := [...]uint64{keysNames: uint64(coreout.WholeObjectGetOwnPropertyNames), keysSymbols: uint64(coreout.WholeObjectGetOwnPropertySymbols),
		keysAll: uint64(coreout.WholeReflectOwnKeys)}[which]
	other := func() { whole(b, id) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	obj := plainObject(b, b.Arg(0), other)
	entryPoll(b, obj, other)
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry))), other)
	// each runs body on the name of each key of kind symbol (or string) the answer lists.
	each := func(symbol bool, body func(name kbuild.V)) {
		eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
			name := b.Load32(e, value.PropNameOff)
			is := b.Eq(b.Load8(name, 0), b.Const(uint64(value.TagSymbol)))
			if !symbol {
				is = b.NotC(is)
			}
			b.If(is, func() { body(name) })
		})
	}
	passes := map[int][]bool{keysNames: {false}, keysSymbols: {true}, keysAll: {false, true}}[which]
	n := b.Var(b.Const(0))
	for _, symbol := range passes {
		each(symbol, func(kbuild.V) { n.Set(b.Add(n.Get(), b.Const(1))) })
	}
	elems := newArray(b, n.Get())
	slot := b.Var(b.Add(elems, b.Const(elemCellBase)))
	for _, symbol := range passes {
		kind := b.Const(value.KindString)
		if symbol {
			kind = b.Const(value.KindSymbol)
		}
		each(symbol, func(name kbuild.V) {
			at := slot.Get()
			b.Store64(at, 0, kind)
			b.Store64(at, 8, name)
			slot.Set(b.Add(at, b.Const(16)))
		})
	}
	b.AnswerKind(value.KindObject, b.Sub(elems, b.Const(exoObjTotal)))
}

// reflectPreventExtensions is Reflect.preventExtensions(o) of a plainObject: o becomes non-extensible
// and loses its shape, and the answer is true. A value that is no object is a TypeError; any other
// object is the Go builtin's.
func reflectPreventExtensions(b *kbuild.B) {
	wholeAnswer(b)
	nonObject(b, func() { b.Raise("TypeError", "Reflect.preventExtensions called on non-object") })
	obj := plainObject(b, b.Arg(0), func() { whole(b, uint64(coreout.WholeReflectPreventExtensions)) })
	b.Store32(obj, cellBody+value.ObjFlagsOff, b.Or(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)))
	b.Store32(obj, cellBody+value.ObjShapeOff, b.Const(0))
	answerBool(b, b.Const(1))
}
