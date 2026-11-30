package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
)

const (
	pyMathMag = 1<<63 - 1
	pyMathInf = 0x7ff0000000000000
	pyMathNaN = 0x7ff8000000000000
	pyMathMin = 0x0010000000000000
	pyMathOne = 0x3ff0000000000000
	pyMathSgn = 1 << 63
)

func init() {
	// exp, log and log10 are glibc's, built for a machine with fused multiply-add or (NoFMA) without,
	// as its ifunc picks; exp2 is glibc's, which has only the build without.
	kbuild.Register(kbuild.Def{Name: "PyMathexp", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "exp"}},
		Build: pyMathUnary(coreout.MathExp, irM.LibmExp, true, false), NoFMA: pyMathUnary(coreout.MathExp, irM.LibmExp, true, true)})
	kbuild.Register(kbuild.Def{Name: "PyMathlog10", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "log10"}},
		Build: pyMathUnary(coreout.MathLog10, irM.LibmLog10, false, false), NoFMA: pyMathUnary(coreout.MathLog10, irM.LibmLog10, false, true)})
	kbuild.Register(kbuild.Def{Name: "PyMathlog", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "log"}}, Build: pyMathLog(false),
		NoFMA: pyMathLog(true)})
	kbuild.Register(kbuild.Def{Name: "PyMathexp2", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "exp2"}},
		Build: pyMathUnary(coreout.MathExp2, irM.Exp2, true, true)})
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		f    func(irM, kbuild.V) kbuild.V
	}{{coreout.MathErf, "erf", irM.Erf}, {coreout.MathErfc, "erfc", irM.Erfc}} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: pyMathPlain1(d.fn, d.f, false), NoFMA: pyMathPlain1(d.fn, d.f, true)})
	}
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		f    func(irM, kbuild.V) (kbuild.V, kbuild.V)
	}{{coreout.MathGamma, "gamma", irM.Tgamma}, {coreout.MathLgamma, "lgamma", irM.Lgamma}} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: pyMathGamma(d.fn, d.f, false), NoFMA: pyMathGamma(d.fn, d.f, true)})
	}
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		f    func(irM, kbuild.V) kbuild.V
		over bool
	}{
		{coreout.MathSqrt, "sqrt", irM.FSqrt, false},
		{coreout.MathExpm1, "expm1", irM.Expm1, true}, {coreout.MathLog2, "log2", irM.Log2, false},
		{coreout.MathLog1p, "log1p", irM.Log1p, false},
		{coreout.MathSin, "sin", irM.Sin, false}, {coreout.MathCos, "cos", irM.Cos, false},
		{coreout.MathTan, "tan", irM.Tan, false}, {coreout.MathAsin, "asin", irM.Asin, false},
		{coreout.MathAcos, "acos", irM.Acos, false}, {coreout.MathAtan, "atan", irM.Atan, false},
		{coreout.MathSinh, "sinh", irM.Sinh, true}, {coreout.MathCosh, "cosh", irM.Cosh, true},
		{coreout.MathTanh, "tanh", irM.Tanh, false}, {coreout.MathAsinh, "asinh", irM.Asinh, false},
		{coreout.MathAcosh, "acosh", irM.Acosh, false}, {coreout.MathAtanh, "atanh", irM.Atanh, false},
		{coreout.MathCbrt, "cbrt", irM.Cbrt, false},
	} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: pyMathUnary(d.fn, d.f, d.over, false)})
	}
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		f    func(b *kbuild.B, x kbuild.V) kbuild.V
	}{
		{coreout.MathFabs, "fabs", func(b *kbuild.B, x kbuild.V) kbuild.V { return b.And(x, b.Const(pyMathMag)) }},
		{coreout.MathDegrees, "degrees", func(b *kbuild.B, x kbuild.V) kbuild.V {
			return b.FMul(x, b.Const(math.Float64bits(coreout.RadToDeg)))
		}},
		{coreout.MathRadians, "radians", func(b *kbuild.B, x kbuild.V) kbuild.V {
			return b.FMul(x, b.Const(math.Float64bits(coreout.DegToRad)))
		}},
	} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: func(b *kbuild.B) { b.AnswerKind(model.KFloat, d.f(b, pyMathUnaryArg(b, d.fn))) }})
	}
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		f    func(b *kbuild.B, mag kbuild.V) kbuild.C
	}{
		{coreout.MathIsnan, "isnan", func(b *kbuild.B, m kbuild.V) kbuild.C { return b.GtU(m, b.Const(pyMathInf)) }},
		{coreout.MathIsinf, "isinf", func(b *kbuild.B, m kbuild.V) kbuild.C { return b.Eq(m, b.Const(pyMathInf)) }},
		{coreout.MathIsfinite, "isfinite", func(b *kbuild.B, m kbuild.V) kbuild.C { return b.LtU(m, b.Const(pyMathInf)) }},
	} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: func(b *kbuild.B) {
				m := b.And(pyMathUnaryArg(b, d.fn), b.Const(pyMathMag))
				res := b.Var(b.Const(0))
				b.If(d.f(b, m), func() { res.Set(b.Const(1)) })
				b.AnswerKind(model.KBool, res.Get())
			}})
	}
	for _, d := range []struct {
		fn   coreout.MathFn
		name string
		up   bool
		down bool
	}{{coreout.MathFloor, "floor", false, true}, {coreout.MathCeil, "ceil", true, false}, {coreout.MathTrunc, "trunc", false, false}} {
		kbuild.Register(kbuild.Def{Name: "PyMath" + d.name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: d.name}},
			Build: func(b *kbuild.B) { pyMathRound(b, d.fn, d.up, d.down) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyMathatan2", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "atan2"}},
		Build: func(b *kbuild.B) {
			y, x := pyMathBinaryArgs(b, coreout.MathAtan2)
			b.AnswerKind(model.KFloat, pyMathM(b, coreout.MathAtan2, false).Atan2(y, x))
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathcopysign", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "copysign"}},
		Build: func(b *kbuild.B) {
			x, y := pyMathBinaryArgs(b, coreout.MathCopysign)
			b.AnswerKind(model.KFloat, b.Or(b.And(x, b.Const(pyMathMag)), b.And(y, b.Const(pyMathSgn))))
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathulp", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "ulp"}}, Build: pyMathUlp})
	kbuild.Register(kbuild.Def{Name: "PyMathldexp", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "ldexp"}}, Build: pyMathLdexp})
	kbuild.Register(kbuild.Def{Name: "PyMathpow", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "pow"}},
		Build: pyMathPow(false), NoFMA: pyMathPow(true)})
	kbuild.Register(kbuild.Def{Name: "PyMathhypot", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "hypot"}}, Build: pyMathHypot(false), NoFMA: pyMathHypot(true)})
}

// pyMathUnary is math_1's function f of one float: f(x), with math_1's checks, over (a function
// that can overflow) choosing the error of an infinity from a finite x.
func pyMathUnary(fn coreout.MathFn, f func(irM, kbuild.V) kbuild.V, over, unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		x := pyMathUnaryArg(b, fn)
		r := f(pyMathM(b, fn, unfused), x)
		pyMathCheck1(b, x, r, over)
		b.AnswerKind(model.KFloat, r)
	}
}

// pyMathPlain1 is math_1a's function f of one float, whose result raises nothing.
func pyMathPlain1(fn coreout.MathFn, f func(irM, kbuild.V) kbuild.V, unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		b.AnswerKind(model.KFloat, f(pyMathM(b, fn, unfused), pyMathUnaryArg(b, fn)))
	}
}

// pyMathGamma is math_1a's function f, CPython's gamma or lgamma: a domain error raises ValueError,
// a range error OverflowError (is_error's; f leaves one only with an infinite result, never below
// its 1.5).
func pyMathGamma(fn coreout.MathFn, f func(irM, kbuild.V) (kbuild.V, kbuild.V), unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		r, e := f(pyMathM(b, fn, unfused), pyMathUnaryArg(b, fn))
		b.If(b.Eq(e, b.Const(fdlibm.GammaEDOM)), func() { b.Raise("ValueError", "math domain error") })
		b.If(b.Eq(e, b.Const(fdlibm.GammaERANGE)), func() { b.Raise("OverflowError", "math range error") })
		b.AnswerKind(model.KFloat, r)
	}
}

// pyIrOps is irOps for a Python kernel, whose arena has no scratch to bump-allocate the way a
// JavaScript string cell is: the reduction of a huge argument (the one user) is Go's.
type pyIrOps struct {
	irOps
	fn coreout.MathFn
}

func (o pyIrOps) Scratch(int) kbuild.V {
	pyMathWhole(o.B, o.fn)
	return o.Const(0)
}

func pyMathM(b *kbuild.B, fn coreout.MathFn, unfused bool) irM {
	return irM{O: pyIrOps{irOps{b}, fn}, Unfused: unfused}
}

// pyMathWhole ends the path asking for all of math function fn in Go.
func pyMathWhole(b *kbuild.B, fn coreout.MathFn) {
	none := kbuild.Pair{Kind: b.Const(model.KNone), Payload: b.Const(0)}
	b.Callback(coreout.CallMath, b.Const(1), b.Const(uint64(fn)), none, none)
}

// pyMathFloat is the float bits of the number v of kind k: a float's as they are, an int's or a
// bool's converted; any other value is for Go (pyMathWhole).
func pyMathFloat(b *kbuild.B, fn coreout.MathFn, a kbuild.Pair) kbuild.V {
	x := b.Var(b.Const(0))
	b.IfElse(b.Eq(a.Kind, b.Const(model.KFloat)), func() { x.Set(a.Payload) }, func() {
		b.If(b.NotC(pyIsSmallKind(b, a.Kind)), func() { pyMathWhole(b, fn) })
		x.Set(b.I2F(a.Payload))
	})
	return x.Get()
}

// pyMathUnaryArg answers a run that resumes, asks Go for any call but the one of one argument, and is
// that argument as float bits.
func pyMathUnaryArg(b *kbuild.B, fn coreout.MathFn) kbuild.V {
	pyAnswerResumed(b)
	b.If(b.Ne(b.Argc(), b.Const(1)), func() { pyMathWhole(b, fn) })
	return pyMathFloat(b, fn, b.Arg(0))
}

// pyMathBinaryArgs is pyMathUnaryArg for a call of two.
func pyMathBinaryArgs(b *kbuild.B, fn coreout.MathFn) (kbuild.V, kbuild.V) {
	pyAnswerResumed(b)
	b.If(b.Ne(b.Argc(), b.Const(2)), func() { pyMathWhole(b, fn) })
	x := pyMathFloat(b, fn, b.Arg(0))
	return x, pyMathFloat(b, fn, b.Arg(1))
}

// pyMathCheck1 is math_1's check of result r of argument x: a NaN from a number is a domain error, an
// infinity from a finite number a range error where the function can overflow, else a domain error.
func pyMathCheck1(b *kbuild.B, x, r kbuild.V, overflow bool) {
	xm, rm := b.And(x, b.Const(pyMathMag)), b.And(r, b.Const(pyMathMag))
	b.If(b.And2(b.GtU(rm, b.Const(pyMathInf)), b.LeU(xm, b.Const(pyMathInf))), func() {
		b.Raise("ValueError", "math domain error")
	})
	b.If(b.And2(b.Eq(rm, b.Const(pyMathInf)), b.LtU(xm, b.Const(pyMathInf))), func() {
		if overflow {
			b.Raise("OverflowError", "math range error")
		} else {
			b.Raise("ValueError", "math domain error")
		}
	})
}

// pyMathLog is log(x) and log(x, base), of glibc's log.
func pyMathLog(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		pyAnswerResumed(b)
		argc := b.Argc()
		b.If(b.Or2(b.Zero(argc), b.GtU(argc, b.Const(2))), func() { pyMathWhole(b, coreout.MathLog) })
		m := pyMathM(b, coreout.MathLog, unfused)
		x := pyMathFloat(b, coreout.MathLog, b.Arg(0))
		num := m.LibmLog(x)
		pyMathCheck1(b, x, num, false)
		b.If(b.Eq(argc, b.Const(1)), func() { b.AnswerKind(model.KFloat, num) })
		base := pyMathFloat(b, coreout.MathLog, b.Arg(1))
		den := m.LibmLog(base)
		pyMathCheck1(b, base, den, false)
		b.If(b.Zero(b.And(den, b.Const(pyMathMag))), func() { b.Raise("ZeroDivisionError", "float division by zero") })
		b.AnswerKind(model.KFloat, b.FDiv(num, den))
	}
}

// pyMathUlp is math.ulp: a NaN as it is, an infinity's magnitude, else the gap from |x| to the next
// float up, or down from the greatest finite one.
func pyMathUlp(b *kbuild.B) {
	x := pyMathUnaryArg(b, coreout.MathUlp)
	m := b.And(x, b.Const(pyMathMag))
	b.If(b.GtU(m, b.Const(pyMathInf)), func() { b.AnswerKind(model.KFloat, x) })
	b.If(b.Eq(m, b.Const(pyMathInf)), func() { b.AnswerKind(model.KFloat, m) })
	b.If(b.Eq(m, b.Const(pyMathInf-1)), func() { b.AnswerKind(model.KFloat, b.FSub(m, b.Sub(m, b.Const(1)))) })
	b.AnswerKind(model.KFloat, b.FSub(b.Add(m, b.Const(1)), m))
}

// pyMathLdexp is math.ldexp(x, i) of a small int i, as musl's scalbn: x scaled in steps that keep the
// result rounded once, also where it is subnormal. An exponent beyond ±2100 scales any nonzero finite
// float to an overflow or to zero as that bound does.
func pyMathLdexp(b *kbuild.B) {
	pyAnswerResumed(b)
	b.If(b.Ne(b.Argc(), b.Const(2)), func() { pyMathWhole(b, coreout.MathLdexp) })
	x := pyMathFloat(b, coreout.MathLdexp, b.Arg(0))
	i := b.Arg(1)
	b.If(b.NotC(pyIsSmallKind(b, i.Kind)), func() { pyMathWhole(b, coreout.MathLdexp) })
	xm := b.And(x, b.Const(pyMathMag))
	b.If(b.Or2(b.Zero(xm), b.GeU(xm, b.Const(pyMathInf))), func() { b.AnswerKind(model.KFloat, x) })
	n, y := b.Var(i.Payload), b.Var(x)
	b.If(b.Gt(n.Get(), b.ConstI(2100)), func() { n.Set(b.ConstI(2100)) })
	b.If(b.Lt(n.Get(), b.ConstI(-2100)), func() { n.Set(b.ConstI(-2100)) })
	for range 2 {
		b.If(b.Gt(n.Get(), b.ConstI(1023)), func() {
			y.Set(b.FMul(y.Get(), b.Const(math.Float64bits(0x1p1023))))
			n.Set(b.Sub(n.Get(), b.Const(1023)))
		})
		b.If(b.Lt(n.Get(), b.ConstI(-1022)), func() {
			y.Set(b.FMul(y.Get(), b.Const(math.Float64bits(0x1p-1022*0x1p53))))
			n.Set(b.Add(n.Get(), b.Const(1022-53)))
		})
	}
	r := b.FMul(y.Get(), b.Shl(b.Add(n.Get(), b.Const(0x3ff)), 52))
	b.If(b.Eq(b.And(r, b.Const(pyMathMag)), b.Const(pyMathInf)), func() { b.Raise("OverflowError", "math range error") })
	b.AnswerKind(model.KFloat, r)
}

// pyMathPow is math.pow: libm's pow, whose NaN from finite arguments is a domain error and whose
// infinity from them a range error, but a domain error when the base is zero.
func pyMathPow(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		x, y := pyMathBinaryArgs(b, coreout.MathPow)
		r := pyMathM(b, coreout.MathPow, unfused).Pow(x, y)
		xm, ym, rm := b.And(x, b.Const(pyMathMag)), b.And(y, b.Const(pyMathMag)), b.And(r, b.Const(pyMathMag))
		finite := b.And2(b.LtU(xm, b.Const(pyMathInf)), b.LtU(ym, b.Const(pyMathInf)))
		b.If(b.And2(finite, b.GtU(rm, b.Const(pyMathInf))), func() { b.Raise("ValueError", "math domain error") })
		b.If(b.And2(finite, b.Eq(rm, b.Const(pyMathInf))), func() {
			b.If(b.Zero(xm), func() { b.Raise("ValueError", "math domain error") })
			b.Raise("OverflowError", "math range error")
		})
		b.AnswerKind(model.KFloat, r)
	}
}

// pyMathRound is floor, ceil or trunc: an int is its own, a float below 2**63 in magnitude is
// rounded in a word, any other value is for Go (an int too big, a NaN, an infinity, an object's method).
func pyMathRound(b *kbuild.B, fn coreout.MathFn, up, down bool) {
	pyAnswerResumed(b)
	b.If(b.Ne(b.Argc(), b.Const(1)), func() { pyMathWhole(b, fn) })
	a := b.Arg(0)
	b.If(pyIsSmallKind(b, a.Kind), func() { b.AnswerKind(model.KInt, a.Payload) })
	b.If(b.Ne(a.Kind, b.Const(model.KFloat)), func() { pyMathWhole(b, fn) })
	b.If(b.GeU(b.And(a.Payload, b.Const(pyMathMag)), b.Const(math.Float64bits(1<<63))), func() { pyMathWhole(b, fn) })
	t := b.Var(b.F2I(a.Payload))
	back := b.I2F(t.Get())
	if down {
		b.If(b.FLt(a.Payload, back), func() { t.Set(b.Sub(t.Get(), b.Const(1))) })
	}
	if up {
		b.If(b.FGt(a.Payload, back), func() { t.Set(b.Add(t.Get(), b.Const(1))) })
	}
	pyAnswerInt(b, t.Get())
}

// pyMathHypot is math.hypot as CPython 3.12 computes it: the Euclidean norm of the arguments,
// each scaled by a power of two to under 1 and squared exactly, the squares' rounding errors and
// the sum's gathered and applied with one differential correction (vector_norm).
//
// A machine without fused multiply-add (unfused) gets each product's error from Dekker's split, the
// same exact value.
func pyMathHypot(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) { pyMathHypotBody(b, unfused) }
}

func pyMathHypotBody(b *kbuild.B, unfused bool) {
	pyAnswerResumed(b)
	argc := b.Argc()
	zero := b.Const(0)
	mask := b.Const(pyMathMag)
	arg := func(i kbuild.V) kbuild.V { return pyMathFloat(b, coreout.MathHypot, b.ArgAt(i)) }
	i, max, nan := b.Var(zero), b.Var(zero), b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), argc), l.Break)
		m := b.And(arg(i.Get()), mask)
		b.IfElse(b.GtU(m, b.Const(pyMathInf)), func() { nan.Set(b.Const(1)) }, func() {
			b.If(b.GtU(m, max.Get()), func() { max.Set(m) })
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Eq(max.Get(), b.Const(pyMathInf)), func() { b.AnswerKind(model.KFloat, max.Get()) })
	b.If(b.NonZero(nan.Get()), func() { b.AnswerKind(model.KFloat, b.Const(pyMathNaN)) })
	b.If(b.Or2(b.Zero(max.Get()), b.LeU(argc, b.Const(1))), func() { b.AnswerKind(model.KFloat, max.Get()) })
	pyMathNorm(b, unfused, argc, max.Get(), func(j kbuild.V) kbuild.V { return b.And(arg(j), mask) }, nil)
}

// pyMathNorm answers vector_norm of n magnitudes, elem(i) the float bits of the i-th and max the
// greatest, which is finite and not zero, none of them NaN, n at least 2; poll, when set, runs before
// each element is read.
func pyMathNorm(b *kbuild.B, unfused bool, n, max kbuild.V, elem func(i kbuild.V) kbuild.V, poll func(i kbuild.V)) {
	zero := b.Const(0)
	one := b.Const(pyMathOne)
	div, mx := b.Var(one), b.Var(max)
	rescaled := b.And2(b.Zero(b.ShrU(max, 52)), b.LtU(max, b.Const(1<<50)))
	b.If(rescaled, func() {
		div.Set(b.Const(pyMathMin))
		mx.Set(b.FDiv(max, b.Const(pyMathMin)))
	})
	field := b.ShrU(mx.Get(), 52)
	e := b.Var(b.Sub(field, b.Const(1022)))
	b.If(b.Zero(field), func() {
		e.Set(b.ConstI(-1023))
		b.If(b.GeU(mx.Get(), b.Const(1<<51)), func() { e.Set(b.ConstI(-1022)) })
	})
	sf := b.Sub(b.Const(1023), e.Get())
	scale := b.Var(b.Shl(sf, 52))
	b.If(b.Le(sf, zero), func() {
		scale.Set(b.Const(1 << 50))
		b.If(b.Zero(sf), func() { scale.Set(b.Const(1 << 51)) })
	})
	csum, frac1, frac2 := b.Var(one), b.Var(zero), b.Var(zero)
	negate := func(x kbuild.V) kbuild.V { return b.Xor(x, b.Const(pyMathSgn)) }
	split := func(a kbuild.V) (kbuild.V, kbuild.V) {
		c := b.FMul(a, b.Const(math.Float64bits(134217729)))
		hi := b.FSub(c, b.FSub(c, a))
		return hi, b.FSub(a, hi)
	}
	productError := func(x, y, hi kbuild.V) kbuild.V {
		if !unfused {
			return b.FMA(x, y, negate(hi))
		}
		xh, xl := split(x)
		yh, yl := split(y)
		err := b.FSub(b.FMul(xh, yh), hi)
		err = b.FAdd(err, b.FMul(xh, yl))
		err = b.FAdd(err, b.FMul(xl, yh))
		return b.FAdd(err, b.FMul(xl, yl))
	}
	step := func(x, y kbuild.V) {
		hi := b.FMul(x, y)
		lo := productError(x, y, hi)
		sum := b.FAdd(csum.Get(), hi)
		err := b.FAdd(b.FSub(csum.Get(), sum), hi)
		csum.Set(sum)
		frac1.Set(b.FAdd(frac1.Get(), lo))
		frac2.Set(b.FAdd(frac2.Get(), err))
	}
	j := b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), n), l.Break)
		if poll != nil {
			poll(j.Get())
		}
		x := b.Var(elem(j.Get()))
		b.If(rescaled, func() { x.Set(b.FDiv(x.Get(), div.Get())) })
		scaled := b.FMul(x.Get(), scale.Get())
		step(scaled, scaled)
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	rest := func() kbuild.V { return b.FAdd(b.FSub(csum.Get(), one), b.FAdd(frac1.Get(), frac2.Get())) }
	h := b.FSqrt(rest())
	step(negate(h), h)
	corrected := b.FAdd(h, b.FDiv(rest(), b.FAdd(h, h)))
	b.AnswerKind(model.KFloat, b.FMul(b.FDiv(corrected, scale.Get()), div.Get()))
}
