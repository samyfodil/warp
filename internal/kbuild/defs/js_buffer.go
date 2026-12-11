package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	for _, d := range []struct {
		name, fn string
		get      func(b *kbuild.B, ab, flags kbuild.V)
	}{
		{"ArrayBufferByteLength", "byteLength", func(b *kbuild.B, ab, flags kbuild.V) {
			b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached)))), func() { jsAnswerNumber(b, b.I2F(b.Const(0))) })
			jsAnswerNumber(b, b.I2F(b.Load32(ab, cellBody+value.ABByteLenOff)))
		}},
		{"ArrayBufferMaxByteLength", "maxByteLength", func(b *kbuild.B, ab, flags kbuild.V) {
			b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached)))), func() { jsAnswerNumber(b, b.I2F(b.Const(0))) })
			b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABResizable)))), func() {
				jsAnswerNumber(b, b.I2F(b.Load32(ab, cellBody+value.ABMaxByteLenOff)))
			})
			jsAnswerNumber(b, b.I2F(b.Load32(ab, cellBody+value.ABByteLenOff)))
		}},
		{"ArrayBufferResizable", "resizable", func(b *kbuild.B, _, flags kbuild.V) { abFlag(b, flags, value.ABResizable) }},
		{"ArrayBufferDetached", "detached", func(b *kbuild.B, _, flags kbuild.V) { abFlag(b, flags, value.ABDetached) }},
		{"ArrayBufferImmutable", "immutable", func(b *kbuild.B, _, flags kbuild.V) { abFlag(b, flags, value.ABImmutable) }},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer.prototype", Name: "get " + d.fn}},
			Build: func(b *kbuild.B) {
				ab := thisArrayBuffer(b, "get ArrayBuffer.prototype."+d.fn)
				d.get(b, ab, b.Load32(ab, cellBody+value.ABFlagsOff))
			}})
	}
	kbuild.Register(kbuild.Def{Name: "ArrayBufferIsView", Core: true, JS: []kbuild.Binding{{Holder: "ArrayBuffer", Name: "isView"}}, Build: arrayBufferIsView})
	kbuild.Register(kbuild.Def{Name: "SymbolValueOf", Core: true, JS: []kbuild.Binding{{Holder: "Symbol.prototype", Name: "valueOf"}},
		Build: func(b *kbuild.B) { b.AnswerKind(value.KindSymbol, thisSymbol(b, "Symbol.prototype.valueOf")) }})
	kbuild.Register(kbuild.Def{Name: "SymbolToPrimitive", Core: true, JS: []kbuild.Binding{{Holder: "Symbol.prototype", Name: "@@toPrimitive"}},
		Build: func(b *kbuild.B) { b.AnswerKind(value.KindSymbol, thisSymbol(b, "Symbol.prototype [ @@toPrimitive ]")) }})
	kbuild.Register(kbuild.Def{Name: "SymbolDescription", Core: true, JS: []kbuild.Binding{{Holder: "Symbol.prototype", Name: "get description"}},
		Build: symbolDescription})
	kbuild.Register(kbuild.Def{Name: "SymbolToString", Core: true, JS: []kbuild.Binding{{Holder: "Symbol.prototype", Name: "toString"}}, Build: symbolToString})
}

// internalCell is the internal cell of an object of kind k and payload p when its tag is tag, else 0.
func internalCell(b *kbuild.B, k, p kbuild.V, tag uint8) kbuild.V {
	cell := b.Var(b.Const(0))
	b.If(isObjectKind(b, k), func() {
		c := b.Load32(b.And(p, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(c), b.Eq(b.Load8(c, 0), b.Const(uint64(tag)))), func() { cell.Set(c) })
	})
	return cell.Get()
}

// thisArrayBuffer is the cell of this ArrayBuffer, not a shared one; anything else is a TypeError
// naming method.
func thisArrayBuffer(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	ab := internalCell(b, p.Kind, p.Payload, value.TagArrayBuffer)
	b.If(b.Or2(b.Zero(ab), b.NonZero(b.And(b.Load32(ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABShared))))), func() {
		incompatibleReceiver(b, method)
	})
	return ab
}

// incompatibleReceiver raises V8's TypeError for a method called on a receiver it has no use for.
func incompatibleReceiver(b *kbuild.B, method string) {
	b.Raise("TypeError", "Method "+method+" called on incompatible receiver %r", b.Const(0))
}

func abFlag(b *kbuild.B, flags kbuild.V, bit uint32) {
	answerBool(b, b.ShrU(b.And(flags, b.Const(uint64(bit))), uint8(bitIndex(bit))))
}

func bitIndex(bit uint32) int {
	n := 0
	for bit > 1 {
		bit >>= 1
		n++
	}
	return n
}

// arrayBufferIsView is ArrayBuffer.isView: whether the argument is a typed array or a DataView.
func arrayBufferIsView(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { answerBool(b, b.Const(0)) })
	a := b.Arg(0)
	r := b.Var(b.Const(0))
	b.If(isObjectKind(b, a.Kind), func() {
		c := b.Load32(b.And(a.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.NonZero(c), func() {
			tag := b.Load8(c, 0)
			b.If(b.Or2(b.Eq(tag, b.Const(uint64(value.TagTypedArray))), b.Eq(tag, b.Const(uint64(value.TagDataView)))), func() { r.Set(b.Const(1)) })
		})
	})
	answerBool(b, r.Get())
}

// thisSymbol is this Symbol's payload, or a Symbol object's [[SymbolData]]; anything else is a
// TypeError naming method.
func thisSymbol(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	s := b.Var(b.Const(0))
	b.If(b.Eq(p.Kind, b.Const(value.KindSymbol)), func() { s.Set(p.Payload) })
	box := internalCell(b, p.Kind, p.Payload, value.TagPrimitive)
	b.If(b.NonZero(box), func() {
		b.If(b.Eq(b.Load64(box, cellBody), b.Const(value.KindSymbol)), func() { s.Set(b.Load64(box, cellBody+8)) })
	})
	b.If(b.Zero(s.Get()), func() { b.Raise("TypeError", method+" requires that 'this' be a Symbol") })
	return s.Get()
}

// symbolDescription is get Symbol.prototype.description: the description string, or undefined.
func symbolDescription(b *kbuild.B) {
	d := b.Load32(b.And(thisSymbol(b, "Symbol.prototype.description"), b.Const(0xffffffff)), cellBody+value.SymDescOff)
	b.If(b.Zero(d), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	b.AnswerKind(value.KindString, d)
}

// symbolToString is SymbolDescriptiveString: "Symbol(", the description (none for undefined), ")".
// A rope description is made flat first (CallFlatten).
func symbolToString(b *kbuild.B) {
	d := b.Var(b.Load32(b.And(thisSymbol(b, "Symbol.prototype.toString"), b.Const(0xffffffff)), cellBody+value.SymDescOff))
	b.If(b.And2(b.NonZero(d.Get()), b.Eq(b.Load8(d.Get(), 0), b.Const(uint64(value.TagConsString)))), func() {
		b.If(b.NonZero(b.Load32(d.Get(), consRight)), func() {
			b.Callback(coreout.CallFlatten, b.Const(1), b.Const(0), kbuild.Pair{Kind: b.Const(value.KindString), Payload: d.Get()}, arrUndefined(b))
		})
		d.Set(b.Load32(d.Get(), consLeft))
	})
	n, ascii := b.Var(b.Const(0)), b.Var(b.Const(1))
	b.If(b.NonZero(d.Get()), func() {
		n.Set(b.Load32(d.Get(), cellBody))
		b.If(b.Ne(asciiState(b, d.Get()), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(0)) })
	})
	s := allocStr(b, b.Add(n.Get(), b.Const(8)), b.NonZero(ascii.Get()))
	b.Store64(s, strBytes, b.Const(uint64('S')|uint64('y')<<8|uint64('m')<<16|uint64('b')<<24|uint64('o')<<32|uint64('l')<<40|uint64('(')<<48))
	b.If(b.NonZero(d.Get()), func() { copyBytes(b, b.Add(s, b.Const(strBytes+7)), b.Add(d.Get(), b.Const(strBytes)), n.Get()) })
	b.Store8(b.Add(s, n.Get()), strBytes+7, b.Const(')'))
	b.AnswerKind(value.KindString, s)
}
