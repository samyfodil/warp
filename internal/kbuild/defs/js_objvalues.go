package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectValues", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "values"}},
		Build: func(b *kbuild.B) { objectEnumerable(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ObjectEntries", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "entries"}},
		Build: func(b *kbuild.B) { objectEnumerable(b, true) }})
}

// objectEnumerable is Object.values(o), and with pairs Object.entries(o), of a plainObject that never
// had an index key: its own enumerable string-keyed properties in insertion order, each its value or
// a [key, value] array. A getter among them (code to run) and any other object are the Go builtin's. Entries asks for the room of every array it makes at once, so no array is left
// half written by a later ask.
func objectEnumerable(b *kbuild.B, pairs bool) {
	which := uint64(coreout.WholeObjectValues)
	if pairs {
		which = uint64(coreout.WholeObjectEntries)
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	obj := plainObject(b, b.Arg(0), other)
	entryPoll(b, obj, other)
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry))), other)
	// each runs body on each entry the answer holds, the path ending at other for one Go must read.
	each := func(body func(e kbuild.V)) {
		eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
			f := b.Load32(e, value.PropFlagsOff)
			named := b.Ne(b.Load8(b.Load32(e, value.PropNameOff), 0), b.Const(uint64(value.TagSymbol)))
			b.If(b.And2(b.NonZero(b.And(f, b.Const(value.PropEnumerable))), named), func() {
				b.If(b.NonZero(b.And(f, b.Const(value.PropAccessor))), other)
				body(e)
			})
		})
	}
	n := b.Var(b.Const(0))
	each(func(kbuild.V) { n.Set(b.Add(n.Get(), b.Const(1))) })
	if pairs {
		pair := uint64(exoObjTotal + elemCellBase + 2*16)
		need := b.Add(b.Add(b.Shl(n.Get(), 4), b.Const(exoObjTotal+elemCellBase)), b.Mul(n.Get(), b.Const(pair)))
		b.If(b.GtU(b.Add(b.Load64(b.Const(0), mem.HdrHeapNext), need), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(need) })
	}
	elems := newArray(b, n.Get())
	slot := b.Var(b.Add(elems, b.Const(elemCellBase)))
	each(func(e kbuild.V) {
		kind, payload := b.Load64(e, value.PropValueOff), b.Load64(e, value.PropValueOff+8)
		if pairs {
			p := newArray(b, b.Const(2))
			b.Store64(p, elemCellBase, b.Const(value.KindString))
			b.Store64(p, elemCellBase+8, b.Load32(e, value.PropNameOff))
			b.Store64(p, elemCellBase+16, kind)
			b.Store64(p, elemCellBase+24, payload)
			kind, payload = b.Const(value.KindObject), b.Sub(p, b.Const(exoObjTotal))
		}
		at := slot.Get()
		b.Store64(at, 0, kind)
		b.Store64(at, 8, payload)
		slot.Set(b.Add(at, b.Const(16)))
	})
	b.AnswerKind(value.KindObject, b.Sub(elems, b.Const(exoObjTotal)))
}
