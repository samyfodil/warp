package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArrayCopyWithin", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "copyWithin"}}, Build: typedArrayCopyWithin})
	kbuild.Register(kbuild.Def{Name: "Uint8ArrayToHex", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array.prototype", Name: "toHex"}}, Build: uint8ArrayToHex})
	kbuild.Register(kbuild.Def{Name: "Uint8ArrayToBase64", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array.prototype", Name: "toBase64"}}, Build: uint8ArrayToBase64})
}

// typedArrayCopyWithin is copyWithin(target, start, end): the elements from start up to end, each
// relative to the length, moved as bytes to the index target; it answers the receiver. An index that
// would run code to convert is the Go builtin's.
func typedArrayCopyWithin(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayCopyWithin)
	wholeAnswer(b)
	for i := range 3 {
		numericArgOrWhole(b, i, which)
	}
	t := taValidateWrite(b, which, "TypedArray.prototype.copyWithin")
	n := t.length.Get()
	to := relativeArg(b, 0, n, b.Const(0))
	from := relativeArg(b, 1, n, b.Const(0))
	final := relativeArg(b, 2, n, n)
	this := b.Recv()
	count := mins(b, b.Sub(final, from), b.Sub(n, to))
	b.If(b.Le(count, b.Const(0)), func() { b.Answer(this.Kind, this.Payload) })
	b.Poll()
	moveBytes(b, taElemAt(b, t, to), taElemAt(b, t, from), b.Mul(count, t.width))
	b.Answer(this.Kind, this.Payload)
}

// thisUint8ArrayView is the in-bounds view of this Uint8Array, method naming it in the TypeErrors;
// one over a shared buffer is all of builtin which in Go.
func thisUint8ArrayView(b *kbuild.B, which uint64, method, name string) *taView {
	p := b.Recv()
	ta := internalCell(b, p.Kind, p.Payload, value.TagTypedArray)
	b.If(b.Or2(b.Zero(ta), b.Ne(b.Load32(ta, cellBody+value.TAKindOff), b.Const(uint64(value.TAUint8)))), func() {
		b.Raise("TypeError", method+" called on a non-Uint8Array")
	})
	t := typedArrayView(b, ta, which)
	b.If(b.NonZero(t.oob.Get()), func() { b.Raise("TypeError", name+" called on a detached or out-of-bounds Uint8Array") })
	return t
}

// uint8ArrayToHex is toHex(): the bytes as two lowercase hexadecimal digits each.
func uint8ArrayToHex(b *kbuild.B) {
	which := uint64(coreout.WholeUint8ArrayToHex)
	wholeAnswer(b)
	t := thisUint8ArrayView(b, which, "Uint8Array.prototype.toHex", "toHex")
	n := t.length.Get()
	b.If(b.GtU(b.Shl(n, 1), b.Const(value.MaxStringLength)), func() { whole(b, which) })
	b.Poll()
	d := allocASCII(b, b.Shl(n, 1))
	src := taElemAt(b, t, b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		x := b.Load8(b.Add(src, i.Get()), 0)
		at := b.Add(d, b.Shl(i.Get(), 1))
		b.Store8(at, strBytes, hexLower(b, b.ShrU(x, 4)))
		b.Store8(at, strBytes+1, hexLower(b, b.And(x, b.Const(15))))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, d)
}

// hexLower is the lowercase hexadecimal digit of d, 0 to 15.
func hexLower(b *kbuild.B, d kbuild.V) kbuild.V {
	c := b.Var(b.Add(d, b.Const('0')))
	b.If(b.GeU(d, b.Const(10)), func() { c.Set(b.Add(d, b.Const('a'-10))) })
	return c.Get()
}

// base64Digit is the base64 character of the six bits d, in the URL alphabet when url.
func base64Digit(b *kbuild.B, d, url kbuild.V) kbuild.V {
	c := b.Var(b.Add(d, b.Const('A')))
	b.If(b.GeU(d, b.Const(26)), func() {
		c.Set(b.Add(d, b.Const('a'-26)))
		b.If(b.GeU(d, b.Const(52)), func() {
			c.Set(b.Sub(d, b.Const(52-'0')))
			b.If(b.GeU(d, b.Const(62)), func() {
				c.Set(b.Add(b.Const('+'), b.Shl(url, 1)))
				b.If(b.Eq(d, b.Const(63)), func() { c.Set(b.Add(b.Const('/'), b.Mul(url, b.Const('_'-'/')))) })
			})
		})
	})
	return c.Get()
}

// uint8ArrayToBase64 is toBase64(options): the bytes in the standard base64 alphabet, or the URL one,
// padded unless omitPadding. Go reads the options, getters and all, after the receiver is known to be
// a Uint8Array and before it is known to be in bounds.
func uint8ArrayToBase64(b *kbuild.B) {
	which := uint64(coreout.WholeUint8ArrayToBase64)
	wholeAnswer(b)
	t := u8Receiver(b, which, "toBase64", false)
	url, omit, _ := u8Options(b, 0, false)
	b.If(b.NonZero(t.oob.Get()), func() { b.Raise("TypeError", "toBase64 called on a detached or out-of-bounds Uint8Array") })
	n := t.length.Get()
	full := b.DivU(n, b.Const(3))
	rest := b.Sub(n, b.Mul(full, b.Const(3)))
	tail := b.Var(b.Const(0))
	b.If(b.NonZero(rest), func() {
		tail.Set(b.Const(4))
		b.If(b.NonZero(omit), func() { tail.Set(b.Add(rest, b.Const(1))) })
	})
	out := b.Add(b.Shl(full, 2), tail.Get())
	b.If(b.GtU(out, b.Const(value.MaxStringLength)), func() { b.Raise("TypeError", "Invalid string length") })
	b.Poll()
	d := allocASCII(b, out)
	src := taElemAt(b, t, b.Const(0))
	i := b.Var(b.Const(0))
	o := b.Var(b.Add(d, b.Const(strBytes)))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(b.Add(i.Get(), b.Const(3)), n), l.Break)
		p := b.Add(src, i.Get())
		w := b.Or(b.Or(b.Shl(b.Load8(p, 0), 16), b.Shl(b.Load8(p, 1), 8)), b.Load8(p, 2))
		for k := range 4 {
			b.Store8(o.Get(), int32(k), base64Digit(b, b.And(b.ShrU(w, uint8(18-6*k)), b.Const(63)), url))
		}
		o.Set(b.Add(o.Get(), b.Const(4)))
		i.Set(b.Add(i.Get(), b.Const(3)))
	})
	b.If(b.NonZero(rest), func() {
		p := b.Add(src, i.Get())
		w := b.Var(b.Shl(b.Load8(p, 0), 16))
		b.If(b.Eq(rest, b.Const(2)), func() { w.Set(b.Or(w.Get(), b.Shl(b.Load8(p, 1), 8))) })
		b.Store8(o.Get(), 0, base64Digit(b, b.ShrU(w.Get(), 18), url))
		b.Store8(o.Get(), 1, base64Digit(b, b.And(b.ShrU(w.Get(), 12), b.Const(63)), url))
		b.IfElse(b.Eq(rest, b.Const(2)), func() {
			b.Store8(o.Get(), 2, base64Digit(b, b.And(b.ShrU(w.Get(), 6), b.Const(63)), url))
			b.If(b.Zero(omit), func() { b.Store8(o.Get(), 3, b.Const('=')) })
		}, func() {
			b.If(b.Zero(omit), func() {
				b.Store8(o.Get(), 2, b.Const('='))
				b.Store8(o.Get(), 3, b.Const('='))
			})
		})
	})
	b.AnswerKind(value.KindString, d)
}
