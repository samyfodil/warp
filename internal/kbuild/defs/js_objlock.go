package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// The integrity levels objectLock sets.
const (
	lockExtensions = iota
	lockSealed
	lockFrozen
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectPreventExtensions", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "preventExtensions"}},
		Build: func(b *kbuild.B) { objectLock(b, lockExtensions) }})
	kbuild.Register(kbuild.Def{Name: "ObjectSeal", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "seal"}},
		Build: func(b *kbuild.B) { objectLock(b, lockSealed) }})
	kbuild.Register(kbuild.Def{Name: "ObjectFreeze", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "freeze"}},
		Build: func(b *kbuild.B) { objectLock(b, lockFrozen) }})
}

// objectLock is Object.preventExtensions(o), and at level Object.seal(o) or Object.freeze(o)
// (SetIntegrityLevel), of a plainObject: o becomes non-extensible and loses its shape, then every
// own property non-configurable and, frozen, every data property non-writable (an accessor entry
// never carries value.PropWritable, so clearing it there changes nothing); the answer is o. A
// value that is no object is the answer itself; any other object is the Go builtin's, and so is an
// object to freeze that owns an accessor, which may be a lazy or native data property freezing
// makes read-only. A lock changes no value, so a protector (value.ObjWatched) needs no word of it,
// and a chain arm reads the holder's flags on every probe.
func objectLock(b *kbuild.B, level int) {
	which := [...]uint64{lockExtensions: uint64(coreout.WholeObjectPreventExtensions), lockSealed: uint64(coreout.WholeObjectSeal),
		lockFrozen: uint64(coreout.WholeObjectFreeze)}[level]
	other := func() { whole(b, which) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	o := b.Arg(0)
	b.If(b.NotC(isObjectKind(b, o.Kind)), func() { b.Answer(o.Kind, o.Payload) })
	obj := plainObject(b, o, other)
	if level != lockExtensions {
		entryPoll(b, obj, other)
	}
	if level == lockFrozen {
		eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
			b.If(b.NonZero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropAccessor))), other)
		})
	}
	b.Store32(obj, cellBody+value.ObjFlagsOff, b.Or(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)))
	b.Store32(obj, cellBody+value.ObjShapeOff, b.Const(0))
	if level != lockExtensions {
		drop := uint64(value.PropConfigurable)
		if level == lockFrozen {
			drop |= value.PropWritable
		}
		eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
			b.Store32(e, value.PropFlagsOff, b.And(b.Load32(e, value.PropFlagsOff), b.Const(^drop)))
		})
	}
	b.Answer(o.Kind, o.Payload)
}
