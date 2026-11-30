package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	for _, d := range []struct {
		name, fn string
		build    func(b *kbuild.B)
	}{
		{"NumberValueOf", "valueOf", numberValueOf},
		{"NumberToString", "toString", numberToString},
		{"NumberToFixed", "toFixed", numberToFixed},
		{"NumberToExponential", "toExponential", numberToExponential},
		{"NumberToPrecision", "toPrecision", numberToPrecision},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "Number.prototype", Name: d.fn}}, Build: d.build})
	}
}

// jsThisNumber is the bits of this Number: a Number or a small integer itself, any other receiver
// is Go's to unwrap (a Number object) or reject.
func jsThisNumber(b *kbuild.B) kbuild.V {
	res := b.Var(b.Const(0))
	r := b.Recv()
	b.IfElse(b.Eq(r.Kind, b.Const(value.KindNumber)), func() { res.Set(r.Payload) }, func() {
		b.IfElse(b.Eq(r.Kind, b.Const(value.KindSmi)), func() { res.Set(b.I2F(r.Payload)) }, func() {
			b.JSCoerceThis(coreout.CoerceThisNumberValue)
		})
	})
	return res.Get()
}

func numberValueOf(b *kbuild.B) { jsAnswerNumber(b, jsThisNumber(b)) }

// answerLiteral answers the ASCII string s.
func answerLiteral(b *kbuild.B, s string) {
	cell := allocASCII(b, b.Const(uint64(len(s))))
	for i := range len(s) {
		b.Store8(cell, strBytes+int32(i), b.Const(uint64(s[i])))
	}
	b.AnswerKind(value.KindString, cell)
}

// divu10 is x / 10 by shifts and adds.
func divu10(b *kbuild.B, x kbuild.V) kbuild.V {
	q := b.Add(b.ShrU(x, 1), b.ShrU(x, 2))
	q = b.Add(q, b.ShrU(q, 4))
	q = b.Add(q, b.ShrU(q, 8))
	q = b.Add(q, b.ShrU(q, 16))
	q = b.Add(q, b.ShrU(q, 32))
	q = b.ShrU(q, 3)
	r := b.Sub(x, b.Mul(q, b.Const(10)))
	return b.Add(q, b.ShrU(b.Add(r, b.Const(6)), 4))
}

// digitChar is the character of digit d below 36: 0-9, then a-z.
func digitChar(b *kbuild.B, d kbuild.V) kbuild.V {
	c := b.Var(b.Add(d, b.Const('0')))
	b.If(b.GeU(d, b.Const(10)), func() { c.Set(b.Add(d, b.Const('a'-10))) })
	return c.Get()
}

// numberToString is Number.prototype.toString(radix).
func numberToString(b *kbuild.B) {
	x := jsThisNumber(b)
	radix := jsIntArg(b, 0, b.Const(10))
	b.If(b.Or2(b.Lt(radix, b.Const(2)), b.Gt(radix, b.Const(36))), func() {
		b.Raise("RangeError", "toString() radix must be between 2 and 36")
	})
	numberString(b, x, radix)
}

// numberString answers the string of the Number bits x in radix 2 to 36, 10 being ToString.
func numberString(b *kbuild.B, x, radix kbuild.V) {
	answerNonFinite(b, x)
	m := b.And(x, b.Const(jsMagMask))
	b.If(b.Zero(m), func() { answerLiteral(b, "0") })
	neg := b.ShrU(x, 63)
	safe := b.And2(numberIsInteger(b, m), b.LtU(m, b.Const(jsTwo53)))
	b.If(safe, func() {
		v := b.F2I(m)
		b.If(b.Eq(radix, b.Const(10)), func() { answerIntDecimal(b, v, neg) })
		for _, sh := range []uint64{1, 2, 3, 4, 5} {
			b.If(b.Eq(radix, b.Const(1<<sh)), func() { answerIntPow2(b, v, neg, sh) })
		}
	})
	nd, k, dig := shortestDigits(b, m, radix)
	answerDigits(b, neg, nd, k, dig, radix)
}

// answerIntDecimal answers the decimal digits of the word v, below 2^53, with a minus sign when neg.
func answerIntDecimal(b *kbuild.B, v, neg kbuild.V) {
	n := b.Var(b.Const(1))
	p := uint64(1)
	for range 15 {
		p *= 10
		b.If(b.GeU(v, b.Const(p)), func() { n.Set(b.Add(n.Get(), b.Const(1))) })
	}
	cell := allocASCII(b, b.Add(n.Get(), neg))
	b.If(b.NonZero(neg), func() { b.Store8(cell, strBytes, b.Const('-')) })
	at := b.Var(b.Add(n.Get(), neg))
	t := b.Var(v)
	b.Loop(func(l *kbuild.Loop) {
		q := divu10(b, t.Get())
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(b.Add(cell, at.Get()), strBytes, b.Add(b.Sub(t.Get(), b.Mul(q, b.Const(10))), b.Const('0')))
		t.Set(q)
		b.If(b.Zero(t.Get()), l.Break)
	})
	b.AnswerKind(value.KindString, cell)
}

// answerIntPow2 answers the digits of the word v in radix 2^sh.
func answerIntPow2(b *kbuild.B, v, neg kbuild.V, sh uint64) {
	cnt := b.Var(b.Const(0))
	c := b.Var(v)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(c.Get()), l.Break)
		c.Set(b.ShrU(c.Get(), uint8(sh)))
		cnt.Set(b.Add(cnt.Get(), b.Const(1)))
	})
	n := cnt.Get()
	cell := allocASCII(b, b.Add(n, neg))
	b.If(b.NonZero(neg), func() { b.Store8(cell, strBytes, b.Const('-')) })
	at := b.Var(b.Add(n, neg))
	t := b.Var(v)
	b.Loop(func(l *kbuild.Loop) {
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(b.Add(cell, at.Get()), strBytes, digitChar(b, b.And(t.Get(), b.Const(1<<sh-1))))
		t.Set(b.ShrU(t.Get(), uint8(sh)))
		b.If(b.Zero(t.Get()), l.Break)
	})
	b.AnswerKind(value.KindString, cell)
}

// logInv is 65536 / log2(radix) rounded down, for each radix: a lower bound of the digit count's
// log, as an integer.
func logInv(b *kbuild.B, radix kbuild.V) kbuild.V {
	inv := b.Var(b.Const(0))
	for r := 2; r <= 36; r++ {
		b.If(b.Eq(radix, b.Const(uint64(r))), func() { inv.Set(b.Const(uint64(65536 / math.Log2(float64(r))))) })
	}
	return inv.Get()
}

// answerNonFinite answers the string of a NaN or an infinity x, and goes on for any other Number.
func answerNonFinite(b *kbuild.B, x kbuild.V) {
	b.If(jsIsNaN(b, x), func() { answerLiteral(b, "NaN") })
	b.If(b.Eq(b.And(x, b.Const(jsMagMask)), b.Const(jsInf)), func() {
		b.If(b.NonZero(b.ShrU(x, 63)), func() { answerLiteral(b, "-Infinity") })
		answerLiteral(b, "Infinity")
	})
}
