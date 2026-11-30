package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// maxBigIntBits is V8's BigInt::kMaxLengthBits: a BigInt wider is a RangeError.
const maxBigIntBits = 1 << 30

func init() {
	kbuild.Register(kbuild.Def{Name: "BigIntAsIntN", Core: true, JS: []kbuild.Binding{{Holder: "BigInt", Name: "asIntN"}},
		Build: func(b *kbuild.B) { bigIntAsN(b, true) }})
	kbuild.Register(kbuild.Def{Name: "BigIntAsUintN", Core: true, JS: []kbuild.Binding{{Holder: "BigInt", Name: "asUintN"}},
		Build: func(b *kbuild.B) { bigIntAsN(b, false) }})
}

// bitLen8 is the number of bits of the byte x.
func bitLen8(b *kbuild.B, x kbuild.V) kbuild.V {
	n := b.Var(b.Const(0))
	for k := uint64(1); k <= 8; k++ {
		b.If(b.GeU(x, b.Const(1<<(k-1))), func() { n.Set(b.Const(k)) })
	}
	return n.Get()
}

// bigIntAsN is BigInt.asIntN (signed) or BigInt.asUintN (bits, bigint): bigint modulo 2^bits, the
// representative in [-2^(bits-1), 2^(bits-1)) or in [0, 2^bits); the bigint itself when it is one.
// bits is ToIndex of the first argument and bigint ToBigInt of the second, in that order.
func bigIntAsN(b *kbuild.B, signed bool) {
	which := uint64(coreout.WholeBigIntAsUintN)
	if signed {
		which = coreout.WholeBigIntAsIntN
	}
	wholeAnswer(b)
	bits := b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.If(b.Eq(a.Kind, b.Const(value.KindBigInt)), func() { b.Raise("TypeError", "Cannot convert a BigInt value to a number") })
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceNumber) })
			bits.Set(jsToInt(b, a.Payload))
		})
	})
	b.If(b.Or2(b.Lt(bits.Get(), b.Const(0)), b.Gt(bits.Get(), b.Const(1<<53-1))), func() {
		b.Raise("RangeError", "Invalid value: not (convertible to) a safe integer")
	})
	b.If(b.LtU(b.Argc(), b.Const(2)), func() { whole(b, which) })
	x := b.Arg(1)
	b.If(b.Ne(x.Kind, b.Const(value.KindBigInt)), func() { b.JSCoerceArg(b.Const(1), coreout.CoerceBigInt) })
	n := bits.Get()
	c := b.And(x.Payload, b.Const(0xffffffff))
	l := b.Load32(c, cellBody+value.BigLenOff)
	neg := b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg)))
	zero := func() {
		cell := allocCell(b, value.TagBigInt, b.Const(cellBody+value.BigHeadSize))
		b.Store64(cell, cellBody, b.Const(0))
		b.AnswerKind(value.KindBigInt, cell)
	}
	b.If(b.Zero(n), zero)
	width := b.Var(b.Const(0)) // the bits of the magnitude
	b.If(b.NonZero(l), func() {
		width.Set(b.Add(b.Shl(b.Sub(l, b.Const(1)), 3), bitLen8(b, b.Load8(c, cellBody+value.BigBytesOff))))
	})
	itself := func() { b.AnswerKind(value.KindBigInt, c) }
	if signed {
		b.If(b.And2(b.NotC(neg), b.LtU(width.Get(), n)), itself)
		// |x| - 1 has the bits of |x| but when |x| is a power of two
		pow2 := b.Var(b.Const(0))
		b.If(neg, func() {
			top := b.Load8(c, cellBody+value.BigBytesOff)
			pow2.Set(b.Const(1))
			b.If(b.NonZero(b.And(top, b.Sub(top, b.Const(1)))), func() { pow2.Set(b.Const(0)) })
			i := b.Var(b.Const(1))
			b.Loop(func(lp *kbuild.Loop) {
				b.If(b.Or2(b.GeU(i.Get(), l), b.Zero(pow2.Get())), lp.Break)
				b.If(b.NonZero(b.Load8(b.Add(c, i.Get()), cellBody+value.BigBytesOff)), func() { pow2.Set(b.Const(0)) })
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		})
		b.If(b.And2(neg, b.LtU(b.Sub(width.Get(), pow2.Get()), n)), itself)
	} else {
		b.If(b.And2(b.NotC(neg), b.LeU(width.Get(), n)), itself)
		b.If(b.GtU(n, b.Const(maxBigIntBits)), func() { b.Raise("RangeError", "Maximum BigInt size exceeded") })
	}
	b.Poll()
	nb := b.ShrU(b.Add(n, b.Const(7)), 3)
	topMask := b.Var(b.Const(0xff))
	b.If(b.NonZero(b.And(n, b.Const(7))), func() { topMask.Set(b.Sub(shlv(b, b.Const(1), b.And(n, b.Const(7))), b.Const(1))) })
	// r is the result's bytes from the least significant: the low bits of x's two's complement, and
	// for asIntN with its top bit set, negated again.
	negOut := b.Var(b.Const(0))
	if signed {
		first := byteOf(b, c, l, neg, b.Sub(nb, b.Const(1)), topMask.Get())
		b.If(b.NonZero(b.And(shrv(b, first, b.And(b.Sub(n, b.Const(1)), b.Const(7))), b.Const(1))), func() { negOut.Set(b.Const(1)) })
	}
	scan := func(each func(j, r kbuild.V)) {
		carry := b.Var(b.Const(1))
		carry2 := b.Var(b.Const(1))
		j := b.Var(b.Const(0))
		b.Loop(func(lp *kbuild.Loop) {
			b.If(b.GeU(j.Get(), nb), lp.Break)
			raw := b.Var(b.Const(0))
			b.If(b.LtU(j.Get(), l), func() { raw.Set(b.Load8(b.Add(c, b.Sub(b.Sub(l, b.Const(1)), j.Get())), cellBody+value.BigBytesOff)) })
			r := b.Var(raw.Get())
			b.If(neg, func() {
				t := b.Add(b.Xor(raw.Get(), b.Const(0xff)), carry.Get())
				r.Set(b.And(t, b.Const(0xff)))
				carry.Set(b.ShrU(t, 8))
			})
			last := b.Eq(j.Get(), b.Sub(nb, b.Const(1)))
			b.If(last, func() { r.Set(b.And(r.Get(), topMask.Get())) })
			b.If(b.NonZero(negOut.Get()), func() {
				t := b.Add(b.Xor(r.Get(), b.Const(0xff)), carry2.Get())
				r.Set(b.And(t, b.Const(0xff)))
				carry2.Set(b.ShrU(t, 8))
				b.If(last, func() { r.Set(b.And(r.Get(), topMask.Get())) })
			})
			each(j.Get(), r.Get())
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	}
	k := b.Var(b.Const(0)) // the significant bytes
	scan(func(j, r kbuild.V) { b.If(b.NonZero(r), func() { k.Set(b.Add(j, b.Const(1))) }) })
	b.If(b.Zero(k.Get()), zero)
	total := b.And(b.Add(k.Get(), b.Const(cellBody+value.BigHeadSize+7)), b.Const(^uint64(7)))
	cell := allocCell(b, value.TagBigInt, total)
	b.Store64(cell, cellBody, b.Or(b.Shl(k.Get(), 32), b.Add(negOut.Get(), b.Const(uint64(value.BigPos)))))
	scan(func(j, r kbuild.V) {
		b.If(b.LtU(j, k.Get()), func() {
			b.Store8(b.Add(cell, b.Sub(b.Sub(k.Get(), b.Const(1)), j)), cellBody+value.BigBytesOff, r)
		})
	})
	b.AnswerKind(value.KindBigInt, cell)
}

// byteOf is byte j, from the least significant, of the low bits of the two's complement of the BigInt
// cell c of magnitude length l (negative when neg), the top one masked by topMask.
func byteOf(b *kbuild.B, c, l kbuild.V, neg kbuild.C, j, topMask kbuild.V) kbuild.V {
	r := b.Var(b.Const(0))
	b.If(b.LtU(j, l), func() { r.Set(b.Load8(b.Add(c, b.Sub(b.Sub(l, b.Const(1)), j)), cellBody+value.BigBytesOff)) })
	b.If(neg, func() {
		// ~m + 1 carries into byte j only while every byte below it is zero
		lower := b.Var(b.Const(1))
		i := b.Var(b.Const(0))
		b.Loop(func(lp *kbuild.Loop) {
			b.If(b.Or2(b.GeU(i.Get(), j), b.GeU(i.Get(), l), b.Zero(lower.Get())), lp.Break)
			b.If(b.NonZero(b.Load8(b.Add(c, b.Sub(b.Sub(l, b.Const(1)), i.Get())), cellBody+value.BigBytesOff)), func() { lower.Set(b.Const(0)) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		r.Set(b.And(b.Add(b.Xor(r.Get(), b.Const(0xff)), lower.Get()), b.Const(0xff)))
	})
	return b.And(r.Get(), topMask)
}
