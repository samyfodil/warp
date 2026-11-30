package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// A JavaScript Number is a float64's bits: the kernels have word operations only, so each Math
// function works on the exponent and the mantissa.
const (
	jsSignBit = 1 << 63
	jsMagMask = 1<<63 - 1
	jsNaN     = 0x7ff8000000000000
	jsInf     = 0x7ff0000000000000
	jsOne     = 0x3ff0000000000000
	jsHalf    = 0x3fe0000000000000
	jsMantBit = 1 << 52
	jsExpBias = 1023
	// jsTwo53 is 2^53, the first integer past the safe ones.
	jsTwo53 = 0x4340000000000000
)

func init() {
	for _, d := range []struct {
		name, holder, fn string
		build            func(b *kbuild.B)
	}{
		{"MathAbs", "Math", "abs", func(b *kbuild.B) { jsAnswerNumber(b, b.And(jsNumArg(b, 0), b.Const(jsMagMask))) }},
		{"MathFloor", "Math", "floor", func(b *kbuild.B) { jsAnswerNumber(b, jsIntegral(b, jsNumArg(b, 0), jsFloor)) }},
		{"MathCeil", "Math", "ceil", func(b *kbuild.B) { jsAnswerNumber(b, jsIntegral(b, jsNumArg(b, 0), jsCeil)) }},
		{"MathTrunc", "Math", "trunc", func(b *kbuild.B) { jsAnswerNumber(b, jsIntegral(b, jsNumArg(b, 0), jsTrunc)) }},
		{"MathRound", "Math", "round", func(b *kbuild.B) { jsAnswerNumber(b, jsIntegral(b, jsNumArg(b, 0), jsRoundHalfUp)) }},
		{"MathSign", "Math", "sign", mathSign},
		{"MathMin", "Math", "min", func(b *kbuild.B) { mathMinMax(b, false) }},
		{"MathMax", "Math", "max", func(b *kbuild.B) { mathMinMax(b, true) }},
		{"MathSqrt", "Math", "sqrt", mathSqrt},
		{"MathFround", "Math", "fround", mathFround},
		{"MathF16round", "Math", "f16round", func(b *kbuild.B) { jsAnswerNumber(b, f16ToF64(b, f64ToF16(b, jsNumArg(b, 0)))) }},
		{"MathClz32", "Math", "clz32", mathClz32},
		{"MathImul", "Math", "imul", mathImul},
		{"NumberIsNaN", "Number", "isNaN", func(b *kbuild.B) { numberPredicate(b, numberIsNaN, 0) }},
		{"NumberIsFinite", "Number", "isFinite", func(b *kbuild.B) { numberPredicate(b, numberIsFinite, 1) }},
		{"NumberIsInteger", "Number", "isInteger", func(b *kbuild.B) { numberPredicate(b, numberIsInteger, 1) }},
		{"NumberIsSafeInteger", "Number", "isSafeInteger", func(b *kbuild.B) { numberPredicate(b, numberIsSafeInteger, 1) }},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, Window: window(d.name), JS: []kbuild.Binding{{Holder: d.holder, Name: d.fn}}, Build: d.build})
	}
	kbuild.Register(kbuild.Def{Name: "GlobalIsNaN", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "isNaN"}},
		Build: func(b *kbuild.B) { globalPredicate(b, numberIsNaN, 0) }})
	kbuild.Register(kbuild.Def{Name: "GlobalIsFinite", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "isFinite"}},
		Build: func(b *kbuild.B) { globalPredicate(b, numberIsFinite, 1) }})
}

// globalPredicate is the global isNaN or isFinite: pred of ToNumber of the argument, smi for a Smi.
func globalPredicate(b *kbuild.B, pred func(b *kbuild.B, x kbuild.V) kbuild.C, smi uint64) {
	b.If(b.NonZero(b.Argc()), func() {
		b.If(b.Eq(b.Arg(0).Kind, b.Const(value.KindSmi)), func() { answerBool(b, b.Const(smi)) })
	})
	r := b.Var(b.Const(0))
	b.If(pred(b, jsNumArg(b, 0)), func() { r.Set(b.Const(1)) })
	answerBool(b, r.Get())
}

func jsAnswerNumber(b *kbuild.B, bits kbuild.V) { b.AnswerKind(value.KindNumber, bits) }

// shlv and shrv shift x by the word n, 0 to 63, one constant shift per bit of n.
func shlv(b *kbuild.B, x, n kbuild.V) kbuild.V {
	v := b.Var(x)
	for k := range 6 {
		b.If(b.NonZero(b.And(n, b.Const(1<<k))), func() { v.Set(b.Shl(v.Get(), uint8(1<<k))) })
	}
	return v.Get()
}

func shrv(b *kbuild.B, x, n kbuild.V) kbuild.V {
	v := b.Var(x)
	for k := range 6 {
		b.If(b.NonZero(b.And(n, b.Const(1<<k))), func() { v.Set(b.ShrU(v.Get(), uint8(1<<k))) })
	}
	return v.Get()
}

// jsNumArg is the bits of the Number that is argument i: NaN when the call has fewer arguments or
// the argument is undefined, else ToNumber of it, which the caller makes once, for any argument that
// is no Number.
func jsNumArg(b *kbuild.B, i int) kbuild.V {
	res := b.Var(b.Const(jsNaN))
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		a := b.Arg(i)
		b.If(b.Eq(a.Kind, b.Const(value.KindNumber)), func() { res.Set(a.Payload) })
		b.If(b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindNumber)), b.Eq(a.Kind, b.Const(value.KindUndefined)))), func() {
			b.JSCoerceArg(b.Const(uint64(i)), coreout.CoerceNumber)
		})
	})
	return res.Get()
}

// jsIsNaN is whether the Number bits x are a NaN.
func jsIsNaN(b *kbuild.B, x kbuild.V) kbuild.C {
	return b.GtU(b.And(x, b.Const(jsMagMask)), b.Const(jsInf))
}

// jsExp is the biased exponent of the Number bits x.
func jsExp(b *kbuild.B, x kbuild.V) kbuild.V {
	return b.ShrU(b.And(x, b.Const(jsMagMask)), 52)
}

const (
	jsFloor = iota
	jsCeil
	jsTrunc
	jsRoundHalfUp
)

// jsIntegral is the Number bits x rounded to an integer by mode: Math.floor, ceil, trunc, round (half
// toward +infinity, so -0.5 rounds to -0). A Number below 1 in magnitude rounds to a sign or a one;
// above, the fraction bits are the low bits under the exponent.
func jsIntegral(b *kbuild.B, x kbuild.V, mode int) kbuild.V {
	neg := b.NonZero(b.And(x, b.Const(jsSignBit)))
	mag := b.And(x, b.Const(jsMagMask))
	e := b.ShrU(mag, 52)
	res := b.Var(x)
	b.If(b.NonZero(mag), func() {
		b.If(b.LtU(e, b.Const(jsExpBias+52)), func() {
			b.IfElse(b.LtU(e, b.Const(jsExpBias)), func() {
				sign := b.And(x, b.Const(jsSignBit))
				one := b.Const(jsOne)
				neg1 := b.Or(sign, one)
				switch mode {
				case jsTrunc:
					res.Set(sign)
				case jsFloor:
					b.IfElse(neg, func() { res.Set(neg1) }, func() { res.Set(b.Const(0)) })
				case jsCeil:
					b.IfElse(neg, func() { res.Set(sign) }, func() { res.Set(one) })
				case jsRoundHalfUp:
					res.Set(sign)
					b.If(b.GeU(mag, b.Const(jsHalf)), func() {
						b.IfElse(neg, func() {
							b.If(b.GtU(mag, b.Const(jsHalf)), func() { res.Set(neg1) })
						}, func() { res.Set(one) })
					})
				}
			}, func() {
				unit := shlv(b, b.Const(1), b.Sub(b.Const(jsExpBias+52), e))
				mask := b.Sub(unit, b.Const(1))
				frac := b.And(x, mask)
				tr := b.And(x, b.Not(mask))
				res.Set(tr)
				up := func() { res.Set(b.Add(tr, unit)) }
				fracSet := b.NonZero(frac)
				switch mode {
				case jsFloor:
					b.If(b.And2(neg, fracSet), up)
				case jsCeil:
					b.If(b.And2(b.NotC(neg), fracSet), up)
				case jsRoundHalfUp:
					half := b.ShrU(unit, 1)
					b.IfElse(neg, func() { b.If(b.GtU(frac, half), up) }, func() { b.If(b.GeU(frac, half), up) })
				}
			})
		})
	})
	return res.Get()
}

// mathSign is Math.sign: the argument for a NaN and a zero, else a one with its sign.
func mathSign(b *kbuild.B) {
	x := jsNumArg(b, 0)
	b.If(b.Zero(b.And(x, b.Const(jsMagMask))), func() { jsAnswerNumber(b, x) })
	b.If(jsIsNaN(b, x), func() { jsAnswerNumber(b, x) })
	jsAnswerNumber(b, b.Or(b.And(x, b.Const(jsSignBit)), b.Const(jsOne)))
}

// jsKey orders Number bits as unsigned words: negative numbers below positive ones, -0 below +0.
func jsKey(b *kbuild.B, x kbuild.V) kbuild.V {
	k := b.Var(b.Xor(x, b.Const(jsSignBit)))
	b.If(b.NonZero(b.And(x, b.Const(jsSignBit))), func() { k.Set(b.Not(x)) })
	return k.Get()
}

// jsArgWindow is how many arguments Math.min and Math.max read in one run: a kernel reads its
// arguments at constant operands. Def.Window has the Go entry fold a longer call a window at a time.
const jsArgWindow = 64

// eachArg runs body for each argument the call has, up to jsArgWindow, with the argument's index.
func eachArg(b *kbuild.B, body func(i int, a kbuild.Pair)) {
	b.Loop(func(l *kbuild.Loop) {
		for i := range jsArgWindow {
			b.If(b.LeU(b.Argc(), b.Const(uint64(i))), l.Break)
			body(i, b.Arg(i))
		}
		l.Break()
	})
}

// mathMinMax is Math.min or Math.max: every argument converted first, in order, then the least or
// greatest, NaN when any is one, and -Infinity or +Infinity for none. A call with more arguments
// than a window, which compiled code may make, declines to the Go entry, which folds it.
func mathMinMax(b *kbuild.B, max bool) {
	b.If(b.GtU(b.Argc(), b.Const(jsArgWindow)), b.Decline)
	eachArg(b, func(i int, a kbuild.Pair) {
		b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() {
			b.JSCoerceArg(b.Const(uint64(i)), coreout.CoerceNumber)
		})
	})
	start := uint64(jsInf)
	if max {
		start = jsInf | jsSignBit
	}
	best := b.Var(b.Const(start))
	bestKey := b.Var(jsKey(b, b.Const(start)))
	eachArg(b, func(i int, a kbuild.Pair) {
		b.If(jsIsNaN(b, a.Payload), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
		k := jsKey(b, a.Payload)
		better := b.LtU(k, bestKey.Get())
		if max {
			better = b.GtU(k, bestKey.Get())
		}
		b.If(better, func() {
			best.Set(a.Payload)
			bestKey.Set(k)
		})
	})
	jsAnswerNumber(b, best.Get())
}

// jsUint32 is ToUint32 of the Number bits x: the integer part modulo 2^32, a NaN, an infinity and a
// value below 1 giving 0.
func jsUint32(b *kbuild.B, x kbuild.V) kbuild.V {
	res := b.Var(b.Const(0))
	e := jsExp(b, x)
	b.IfElse(b.LtU(e, b.Const(jsExpBias+63)), func() { res.Set(b.Zext32(b.F2I(x))) }, func() {
		b.If(b.LtU(e, b.Const(jsExpBias+84)), func() {
			m := b.Or(b.And(x, b.Const(jsMantBit-1)), b.Const(jsMantBit))
			u := b.And(shlv(b, m, b.Sub(e, b.Const(jsExpBias+52))), b.Const(1<<32-1))
			res.Set(u)
			b.If(b.NonZero(b.And(x, b.Const(jsSignBit))), func() {
				res.Set(b.And(b.Sub(b.Const(0), u), b.Const(1<<32-1)))
			})
		})
	})
	return res.Get()
}

// jsBits64 is the length in bits of the word x (0 for 0).
func jsBits64(b *kbuild.B, x kbuild.V) kbuild.V {
	v := b.Var(x)
	n := b.Var(b.Const(0))
	for _, s := range []uint8{32, 16, 8, 4, 2, 1} {
		b.If(b.NonZero(b.ShrU(v.Get(), s)), func() {
			v.Set(b.ShrU(v.Get(), s))
			n.Set(b.Add(n.Get(), b.Const(uint64(s))))
		})
	}
	b.If(b.NonZero(v.Get()), func() { n.Set(b.Add(n.Get(), b.Const(1))) })
	return n.Get()
}

func mathClz32(b *kbuild.B) {
	v := b.Var(jsUint32(b, jsNumArg(b, 0)))
	n := b.Var(b.Const(0))
	b.If(b.Zero(v.Get()), func() { jsAnswerNumber(b, b.Const(0x4040000000000000)) })
	for _, s := range []uint8{16, 8, 4, 2, 1} {
		b.If(b.Zero(b.ShrU(v.Get(), 32-s)), func() {
			v.Set(b.And(b.Shl(v.Get(), s), b.Const(1<<32-1)))
			n.Set(b.Add(n.Get(), b.Const(uint64(s))))
		})
	}
	jsAnswerNumber(b, b.I2F(n.Get()))
}

func mathImul(b *kbuild.B) {
	x := jsUint32(b, jsNumArg(b, 0))
	y := jsUint32(b, jsNumArg(b, 1))
	jsAnswerNumber(b, b.I2F(b.Sar(b.Shl(b.Mul(x, y), 32), 32)))
}

// numberPredicate answers the Boolean pred of the Number argument, smi for a small integer (an int32
// Number compiled code holds as value.KindSmi); no argument, and one that is no Number, is false:
// these functions do not convert.
func numberPredicate(b *kbuild.B, pred func(b *kbuild.B, x kbuild.V) kbuild.C, smi uint64) {
	b.If(b.Zero(b.Argc()), func() { answerBool(b, b.Const(0)) })
	a := b.Arg(0)
	b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { answerBool(b, b.Const(smi)) })
	b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { answerBool(b, b.Const(0)) })
	r := b.Var(b.Const(0))
	b.If(pred(b, a.Payload), func() { r.Set(b.Const(1)) })
	answerBool(b, r.Get())
}

func numberIsNaN(b *kbuild.B, x kbuild.V) kbuild.C { return jsIsNaN(b, x) }

func numberIsFinite(b *kbuild.B, x kbuild.V) kbuild.C {
	return b.LtU(b.And(x, b.Const(jsMagMask)), b.Const(jsInf))
}

func numberIsInteger(b *kbuild.B, x kbuild.V) kbuild.C {
	r := b.Var(b.Const(0))
	mag := b.And(x, b.Const(jsMagMask))
	e := b.ShrU(mag, 52)
	b.If(b.Zero(mag), func() { r.Set(b.Const(1)) })
	b.If(b.And2(b.NonZero(mag), b.LtU(e, b.Const(jsExpBias+52))), func() {
		b.If(b.GeU(e, b.Const(jsExpBias)), func() {
			mask := b.Sub(shlv(b, b.Const(1), b.Sub(b.Const(jsExpBias+52), e)), b.Const(1))
			b.If(b.Zero(b.And(x, mask)), func() { r.Set(b.Const(1)) })
		})
	})
	b.If(b.And2(b.GeU(e, b.Const(jsExpBias+52)), b.LtU(mag, b.Const(jsInf))), func() { r.Set(b.Const(1)) })
	return b.NonZero(r.Get())
}

func numberIsSafeInteger(b *kbuild.B, x kbuild.V) kbuild.C {
	return b.And2(numberIsInteger(b, x), b.LtU(b.And(x, b.Const(jsMagMask)), b.Const(jsTwo53)))
}

// window is the arguments a kernel reads in one run (Def.Window), 0 for one that reads a fixed few.
func window(name string) int {
	if name == "MathMin" || name == "MathMax" {
		return jsArgWindow
	}
	return 0
}

// mathSqrt is Math.sqrt: the correctly rounded root of a positive finite Number; a NaN, a negative
// number and -Infinity give NaN, zeros and +Infinity themselves.
func mathSqrt(b *kbuild.B) {
	x := jsNumArg(b, 0)
	b.If(jsIsNaN(b, x), func() { jsAnswerNumber(b, x) })
	b.If(b.Zero(b.And(x, b.Const(jsMagMask))), func() { jsAnswerNumber(b, x) })
	b.If(b.NonZero(b.And(x, b.Const(jsSignBit))), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	jsAnswerNumber(b, b.FSqrt(x))
}

// mathFround is Math.fround: the Number rounded to the nearest float32 (ties to even), which is
// the mantissa cut to 24 bits for a normal float32 and to fewer where it is subnormal, an overflow
// to the infinity, an underflow to zero.
func mathFround(b *kbuild.B) {
	x := jsNumArg(b, 0)
	mag := b.And(x, b.Const(jsMagMask))
	sign := b.And(x, b.Const(jsSignBit))
	b.If(b.Or2(b.Zero(mag), b.GeU(mag, b.Const(jsInf))), func() { jsAnswerNumber(b, x) })
	e := b.Sub(jsExp(b, x), b.Const(jsExpBias))
	// Below 2^-150 a Number rounds to zero.
	b.If(b.Lt(e, b.ConstI(-150)), func() { jsAnswerNumber(b, sign) })
	// d is how many low mantissa bits the float32 has no room for: 29 for a normal one, more below.
	d := b.Var(b.Const(29))
	b.If(b.Lt(e, b.ConstI(-126)), func() { d.Set(b.Sub(b.ConstI(-97), e)) })
	m := b.Or(b.And(x, b.Const(jsMantBit-1)), b.Const(jsMantBit))
	unit := shlv(b, b.Const(1), d.Get())
	low := b.And(m, b.Sub(unit, b.Const(1)))
	base := b.Var(b.And(m, b.Not(b.Sub(unit, b.Const(1)))))
	half := b.ShrU(unit, 1)
	up := b.Var(b.Const(0))
	b.If(b.GtU(low, half), func() { up.Set(b.Const(1)) })
	b.If(b.And2(b.Eq(low, half), b.NonZero(b.And(base.Get(), unit))), func() { up.Set(b.Const(1)) })
	b.If(b.NonZero(up.Get()), func() { base.Set(b.Add(base.Get(), unit)) })
	res := b.Var(b.Const(0))
	b.IfElse(b.Ge(e, b.ConstI(-126)), func() {
		t := b.Add(b.Shl(b.Add(e, b.Const(jsExpBias)), 52), b.Sub(base.Get(), b.Const(jsMantBit)))
		res.Set(t)
		b.If(b.GeU(t, b.Const((jsExpBias+128)<<52)), func() { res.Set(b.Const(jsInf)) })
	}, func() {
		q := shrv(b, base.Get(), d.Get())
		b.If(b.NonZero(q), func() {
			res.Set(b.Sub(b.I2F(q), b.Const(149<<52)))
		})
	})
	jsAnswerNumber(b, b.Or(res.Get(), sign))
}
