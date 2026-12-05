package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "BigIntValueOf", Core: true, JS: []kbuild.Binding{{Holder: "BigInt.prototype", Name: "valueOf"}},
		Build: func(b *kbuild.B) { b.AnswerKind(value.KindBigInt, thisBigInt(b, "valueOf")) }})
	kbuild.Register(kbuild.Def{Name: "BigIntToString", Core: true, JS: []kbuild.Binding{{Holder: "BigInt.prototype", Name: "toString"}}, Build: bigIntToString})
}

// thisBigInt is this BigInt's payload, or a BigInt object's [[BigIntData]]; anything else is a
// TypeError naming method.
func thisBigInt(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	s := b.Var(b.Const(0))
	b.If(b.Eq(p.Kind, b.Const(value.KindBigInt)), func() { s.Set(p.Payload) })
	b.If(isObjectKind(b, p.Kind), func() {
		box := b.Load32(b.And(p.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(box), b.Eq(b.Load8(box, 0), b.Const(uint64(value.TagPrimitive)))), func() {
			b.If(b.Eq(b.Load64(box, cellBody), b.Const(value.KindBigInt)), func() { s.Set(b.Load64(box, cellBody+8)) })
		})
	})
	b.If(b.Zero(s.Get()), func() { b.Raise("TypeError", "BigInt.prototype."+method+" requires that 'this' be a BigInt") })
	return s.Get()
}

// bigDigit is the digit character of x, below 36.
func bigDigit(b *kbuild.B, x kbuild.V) kbuild.V {
	c := b.Var(b.Add(x, b.Const('0')))
	b.If(b.GeU(x, b.Const(10)), func() { c.Set(b.Add(x, b.Const('a'-10))) })
	return c.Get()
}

// bigIntToStringMax is the longest magnitude, in bytes, bigIntToString writes itself: its long
// division takes time quadratic in the bytes, a byte at a time, where Go's conversion splits a long
// one, polling between the parts, and divides a word at a time.
const bigIntToStringMax = 16

// bigIntToString is toString(radix): the digits of the BigInt in radix (10 when undefined, else
// ToIntegerOrInfinity of it from 2 to 36, a RangeError past them), a "-" before a negative one. A
// magnitude of one word divides as a word; a longer one, up to bigIntToStringMax bytes, is copied
// and divided in place by the largest power of the radix under 2^32, bytes first to last, a chunk
// of digits per pass; a longer one still goes to Go (CallBigIntText) once the radix is known.
func bigIntToString(b *kbuild.B) {
	this := thisBigInt(b, "toString")
	big := b.And(this, b.Const(0xffffffff))
	b.If(b.Eq(b.Resume(), b.Const(1)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	radix := b.Var(b.Const(10))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			r := jsIntArg(b, 0, b.Const(10))
			b.If(b.Or2(b.Lt(r, b.Const(2)), b.Gt(r, b.Const(36))), func() { b.Raise("RangeError", "toString() radix must be between 2 and 36") })
			radix.Set(r)
		})
	})
	r := radix.Get()
	n := b.Load32(big, cellBody+value.BigLenOff)
	b.If(b.GtU(n, b.Const(bigIntToStringMax)), func() {
		b.Callback(coreout.CallBigIntText, b.Const(1), b.Const(0), kbuild.Pair{Kind: b.Const(value.KindBigInt), Payload: this}, kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: r})
	})
	neg := b.Eq(b.Load32(big, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg)))
	// per is the digits of a radix^per chunk under 2^32; log2 is floor(log2(radix)), so a digit holds
	// that many bits at least.
	per, chunk, log2 := b.Var(b.Const(0)), b.Var(b.Const(1)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(b.Mul(chunk.Get(), r), b.Const(1<<32)), l.Break)
		chunk.Set(b.Mul(chunk.Get(), r))
		per.Set(b.Add(per.Get(), b.Const(1)))
	})
	pow2 := b.Var(b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(b.Add(pow2.Get(), pow2.Get()), r), l.Break)
		pow2.Set(b.Add(pow2.Get(), pow2.Get()))
		log2.Set(b.Add(log2.Get(), b.Const(1)))
	})
	scratch := b.Var(b.Const(0))
	b.If(b.GtU(n, b.Const(8)), func() {
		s := allocStr(b, n, b.Eq(b.Const(0), b.Const(0)))
		copyBytes(b, b.Add(s, b.Const(strBytes)), b.Add(big, b.Const(cellBody+value.BigBytesOff)), n)
		scratch.Set(s)
	})
	most := b.Add(b.DivU(b.Add(b.Shl(n, 3), b.Sub(log2.Get(), b.Const(1))), log2.Get()), b.Const(2))
	d := allocStr(b, most, b.Eq(b.Const(0), b.Const(0)))
	end := b.Add(d, b.Add(most, b.Const(strBytes)))
	at := b.Var(end)
	put := func(c kbuild.V) {
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(at.Get(), 0, c)
	}
	b.IfElse(b.Zero(scratch.Get()), func() {
		w := b.Var(b.Const(0))
		i := b.Var(b.Const(0))
		src := b.Add(big, b.Const(cellBody+value.BigBytesOff))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			w.Set(b.Or(b.Shl(w.Get(), 8), b.Load8(b.Add(src, i.Get()), 0)))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.Loop(func(l *kbuild.Loop) {
			q, rem := b.DivU(w.Get(), r), b.RemU(w.Get(), r)
			put(bigDigit(b, rem))
			w.Set(q)
			b.If(b.Zero(w.Get()), l.Break)
		})
	}, func() {
		mag := b.Add(scratch.Get(), b.Const(strBytes))
		top := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(top.Get(), n), l.Break)
			b.Poll()
			rem := b.Var(b.Const(0))
			i := b.Var(top.Get())
			b.Loop(func(l2 *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), l2.Break)
				cur := b.Or(b.Shl(rem.Get(), 8), b.Load8(b.Add(mag, i.Get()), 0))
				b.Store8(b.Add(mag, i.Get()), 0, b.DivU(cur, chunk.Get()))
				rem.Set(b.RemU(cur, chunk.Get()))
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			b.Loop(func(l2 *kbuild.Loop) {
				b.If(b.GeU(top.Get(), n), l2.Break)
				b.If(b.NonZero(b.Load8(b.Add(mag, top.Get()), 0)), l2.Break)
				top.Set(b.Add(top.Get(), b.Const(1)))
			})
			// A chunk below the top one is per digits, its leading zeros among them.
			k := b.Var(b.Const(0))
			b.Loop(func(l2 *kbuild.Loop) {
				b.If(b.And2(b.GeU(top.Get(), n), b.Zero(rem.Get())), l2.Break)
				b.If(b.GeU(k.Get(), per.Get()), l2.Break)
				put(bigDigit(b, b.RemU(rem.Get(), r)))
				rem.Set(b.DivU(rem.Get(), r))
				k.Set(b.Add(k.Get(), b.Const(1)))
			})
		})
	})
	b.If(b.Eq(at.Get(), end), func() { put(b.Const('0')) })
	b.If(neg, func() { put(b.Const('-')) })
	m := b.Sub(end, at.Get())
	copyBytes(b, b.Add(d, b.Const(strBytes)), at.Get(), m)
	shrinkStr(b, d, m)
	b.AnswerKind(value.KindString, d)
}
