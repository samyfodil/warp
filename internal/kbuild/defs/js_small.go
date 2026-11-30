package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "IteratorConstructor", Core: true, JS: []kbuild.Binding{{Holder: "Iterator.prototype", Name: "get constructor"}},
		Build: func(b *kbuild.B) {
			b.AnswerKind(value.KindFunction, b.Load32(realmSlot(b, value.RealmIterProtoSlot+value.IterCtor, b.Const(0)), cellBody))
		}})
	kbuild.Register(kbuild.Def{Name: "IteratorToStringTag", Core: true, JS: []kbuild.Binding{{Holder: "Iterator.prototype", Name: "get @@toStringTag"}},
		Build: func(b *kbuild.B) { answerConstString(b, "Iterator") }})
	kbuild.Register(kbuild.Def{Name: "JSONIsRawJSON", Core: true, JS: []kbuild.Binding{{Holder: "JSON", Name: "isRawJSON"}}, Build: jsonIsRawJSON})
	kbuild.Register(kbuild.Def{Name: "MathRandom", Core: true, JS: []kbuild.Binding{{Holder: "Math", Name: "random"}}, Build: mathRandom})
}

// jsonIsRawJSON is JSON.isRawJSON(O): whether O is an object JSON.rawJSON made, which has the
// private [[IsRawJSON]] entry (mem.HdrRawJSONKey). JSON.rawJSON adds it first and freezes the object,
// and nothing else adds it, so the first entry of that name is it or there is none.
func jsonIsRawJSON(b *kbuild.B) {
	no := func() { answerBool(b, b.Const(0)) }
	b.If(b.Zero(b.Argc()), no)
	o := b.Arg(0)
	b.If(b.NotC(isObjectKind(b, o.Kind)), no)
	pyOwnEntry(b, objRef(b, o.Payload), b.Load32(b.Const(0), mem.HdrRawJSONKey), 0, func(e kbuild.V) {
		answerBool(b, b.ShrU(b.And(b.Load32(e, value.PropFlagsOff), b.Const(uint64(value.PropPrivate))), uint8(bitIndex(value.PropPrivate))))
	})
	no()
}

// mathRandom is Math.random(): V8's xorshift128+ step over the two words at mem.HdrMathRandom, the
// result the new first word's top 52 bits as a fraction in [0, 1).
func mathRandom(b *kbuild.B) {
	z := b.Const(0)
	s1 := b.Var(b.Load64(z, mem.HdrMathRandom))
	s0 := b.Load64(z, mem.HdrMathRandom+8)
	b.Store64(z, mem.HdrMathRandom, s0)
	s1.Set(b.Xor(s1.Get(), b.Shl(s1.Get(), 23)))
	s1.Set(b.Xor(s1.Get(), b.ShrU(s1.Get(), 17)))
	s1.Set(b.Xor(s1.Get(), s0))
	s1.Set(b.Xor(s1.Get(), b.ShrU(s0, 26)))
	b.Store64(z, mem.HdrMathRandom+8, s1.Get())
	jsAnswerNumber(b, b.FSub(b.Or(b.ShrU(s0, 12), b.Const(fbits(1))), b.Const(fbits(1))))
}
