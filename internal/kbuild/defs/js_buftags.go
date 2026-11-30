package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArrayToStringTag", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "get @@toStringTag"}},
		Build: typedArrayToStringTag})
	kbuild.Register(kbuild.Def{Name: "SharedArrayBufferGrowable", Core: true, JS: []kbuild.Binding{{Holder: "SharedArrayBuffer.prototype", Name: "get growable"}},
		Build: func(b *kbuild.B) {
			abFlag(b, b.Load32(thisSharedArrayBuffer(b, "get SharedArrayBuffer.prototype.growable"), cellBody+value.ABFlagsOff), value.ABResizable)
		}})
	kbuild.Register(kbuild.Def{Name: "SharedArrayBufferMaxByteLength", Core: true, JS: []kbuild.Binding{{Holder: "SharedArrayBuffer.prototype", Name: "get maxByteLength"}},
		Build: sharedArrayBufferMaxByteLength})
}

// typedArrayToStringTag is get %TypedArray%.prototype[@@toStringTag]: the name of a typed array's
// element type, undefined for any other this.
func typedArrayToStringTag(b *kbuild.B) {
	p := b.Recv()
	ta := internalCell(b, p.Kind, p.Payload, value.TagTypedArray)
	b.If(b.Zero(ta), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	kind := b.Load32(ta, cellBody+value.TAKindOff)
	last := len(taCtorNames) - 1
	for k, name := range taCtorNames[:last] {
		b.If(b.Eq(kind, b.Const(uint64(k))), func() { answerConstString(b, name) })
	}
	answerConstString(b, taCtorNames[last])
}

// thisSharedArrayBuffer is the cell of this SharedArrayBuffer; anything else is a TypeError naming
// method.
func thisSharedArrayBuffer(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	ab := internalCell(b, p.Kind, p.Payload, value.TagArrayBuffer)
	b.If(b.Or2(b.Zero(ab), b.Zero(b.And(b.Load32(ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABShared))))), func() {
		b.Raise("TypeError", method+" called on a non-SharedArrayBuffer")
	})
	return ab
}

// sharedArrayBufferMaxByteLength is get SharedArrayBuffer.prototype.maxByteLength of a growable
// buffer. A fixed-length one's is its byteLength, which every agent sharing it reads outside the
// arena: Go's.
func sharedArrayBufferMaxByteLength(b *kbuild.B) {
	wholeAnswer(b)
	ab := thisSharedArrayBuffer(b, "get SharedArrayBuffer.prototype.maxByteLength")
	b.If(b.Zero(b.And(b.Load32(ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABResizable)))), func() {
		whole(b, coreout.WholeSharedArrayBufferMaxByteLength)
	})
	jsAnswerNumber(b, b.I2F(b.Load32(ab, cellBody+value.ABMaxByteLenOff)))
}
