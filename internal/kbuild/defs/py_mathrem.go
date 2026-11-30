package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyMathfmod", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "fmod"}},
		Build: func(b *kbuild.B) {
			x, y := pyMathBinaryArgs(b, coreout.MathFmod)
			pyMathAnswer2(b, x, y, pyMathM(b, coreout.MathFmod, false).Fmod(x, y))
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathremainder", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "remainder"}},
		Build: func(b *kbuild.B) {
			x, y := pyMathBinaryArgs(b, coreout.MathRemainder)
			pyMathAnswer2(b, x, y, pyMathM(b, coreout.MathRemainder, false).Remainder(x, y))
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathnextafter", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "nextafter"}},
		Build: func(b *kbuild.B) {
			x, y := pyMathBinaryArgs(b, coreout.MathNextafter)
			b.AnswerKind(model.KFloat, pyMathM(b, coreout.MathNextafter, false).NextAfter(x, y))
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathNextafterKw", Build: pyMathNextafterKw})
	kbuild.Register(kbuild.Def{Name: "PyMathmodf", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "modf"}},
		Build: func(b *kbuild.B) {
			f, i := pyMathM(b, coreout.MathModf, false).Modf(pyMathUnaryArg(b, coreout.MathModf))
			pyAnswerPair(b, model.KFloat, f, model.KFloat, i)
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathfrexp", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "frexp"}},
		Build: func(b *kbuild.B) {
			f, e := pyMathM(b, coreout.MathFrexp, false).Frexp(pyMathUnaryArg(b, coreout.MathFrexp))
			pyAnswerPair(b, model.KFloat, f, model.KInt, e)
		}})
	kbuild.Register(kbuild.Def{Name: "PyMathisclose", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "isclose"}},
		Build: func(b *kbuild.B) { pyMathIsclose(b, coreout.MathIsclose) }})
	kbuild.Register(kbuild.Def{Name: "PyMathIscloseKw", Build: func(b *kbuild.B) { pyMathIsclose(b, coreout.MathIscloseKw) }})
}

// pyMathAnswer2 answers r, the result of math_2's function of x and y, with math_2's checks: a NaN
// from numbers is a domain error, an infinity from finite numbers a range error.
func pyMathAnswer2(b *kbuild.B, x, y, r kbuild.V) {
	mag := b.Const(pyMathMag)
	xm, ym, rm := b.And(x, mag), b.And(y, mag), b.And(r, mag)
	b.If(b.And2(b.GtU(rm, b.Const(pyMathInf)), b.LeU(xm, b.Const(pyMathInf)), b.LeU(ym, b.Const(pyMathInf))), func() {
		b.Raise("ValueError", "math domain error")
	})
	b.If(b.And2(b.Eq(rm, b.Const(pyMathInf)), b.LtU(xm, b.Const(pyMathInf)), b.LtU(ym, b.Const(pyMathInf))), func() {
		b.Raise("OverflowError", "math range error")
	})
	b.AnswerKind(model.KFloat, r)
}

// pyAnswerPair answers the tuple of two uncounted values.
func pyAnswerPair(b *kbuild.B, k0 uint64, p0 kbuild.V, k1 uint64, p1 kbuild.V) {
	t := pyNewTuple(b, b.Const(2))
	b.Store64(t, pyElemSlots, b.Const(k0))
	b.Store64(t, pyElemSlots+8, p0)
	b.Store64(t, pyElemSlots+16, b.Const(k1))
	b.Store64(t, pyElemSlots+24, p1)
	b.AnswerKind(model.KTuple, t)
}

// pyMathNextafterKw is nextafter(x, y, steps=None) as its keyword entry passes it: steps, when it is
// given and not None, a small int, which moves x that many floats toward y as CPython's
// math_nextafter_impl does, stopping at y. A steps of another kind is Go's.
func pyMathNextafterKw(b *kbuild.B) {
	fn := coreout.MathNextafterKw
	pyAnswerResumed(b)
	argc := b.Argc()
	b.If(b.Or2(b.LtU(argc, b.Const(2)), b.GtU(argc, b.Const(3))), func() { pyMathWhole(b, fn) })
	x := pyMathFloat(b, fn, b.Arg(0))
	y := pyMathFloat(b, fn, b.Arg(1))
	next := pyMathM(b, fn, false).NextAfter(x, y)
	one := func() { b.AnswerKind(model.KFloat, next) }
	b.If(b.Eq(argc, b.Const(2)), one)
	s := b.Arg(2)
	b.If(b.Or2(b.Zero(s.Kind), b.Eq(s.Kind, b.Const(model.KNone))), one)
	b.If(b.NotC(pyIsSmallKind(b, s.Kind)), func() { pyMathWhole(b, fn) })
	steps := s.Payload
	b.If(b.Lt(steps, b.Const(0)), func() { b.Raise("ValueError", "steps must be a non-negative integer") })
	answer := func(v kbuild.V) { b.AnswerKind(model.KFloat, v) }
	b.If(b.Zero(steps), func() { answer(x) })
	mag := b.Const(pyMathMag)
	ax, ay := b.And(x, mag), b.And(y, mag)
	b.If(b.GtU(ax, b.Const(pyMathInf)), func() { answer(x) })
	b.If(b.GtU(ay, b.Const(pyMathInf)), func() { answer(y) })
	b.If(b.Eq(x, y), func() { answer(x) })
	b.If(b.NonZero(b.And(b.Xor(x, y), b.Const(pyMathSgn))), func() {
		b.If(b.LeU(b.Add(ax, ay), steps), func() { answer(y) })
		b.If(b.LtU(ax, steps), func() { answer(b.Or(b.And(y, b.Const(pyMathSgn)), b.Sub(steps, ax))) })
		answer(b.Sub(x, steps))
	})
	b.If(b.GtU(ax, ay), func() {
		b.If(b.GeU(b.Sub(ax, ay), steps), func() { answer(b.Sub(x, steps)) })
		answer(y)
	})
	b.If(b.GeU(b.Sub(ay, ax), steps), func() { answer(b.Add(x, steps)) })
	answer(y)
}

// pyMathIsclose is isclose(a, b): within a relative tolerance of 1e-09; or, from the keyword entry
// (fn MathIscloseKw), isclose(a, b, rel_tol, abs_tol) with either tolerance absent (a zero kind)
// at its default.
func pyMathIsclose(b *kbuild.B, fn coreout.MathFn) {
	pyAnswerResumed(b)
	argc := b.Argc()
	if fn == coreout.MathIscloseKw {
		b.If(b.Or2(b.LtU(argc, b.Const(2)), b.GtU(argc, b.Const(4))), func() { pyMathWhole(b, fn) })
	} else {
		b.If(b.Ne(argc, b.Const(2)), func() { pyMathWhole(b, fn) })
	}
	x := pyMathFloat(b, fn, b.Arg(0))
	y := pyMathFloat(b, fn, b.Arg(1))
	rel, abs := b.Var(b.Const(math.Float64bits(1e-09))), b.Var(b.Const(0))
	if fn == coreout.MathIscloseKw {
		for i, v := range []*kbuild.Var{rel, abs} {
			b.If(b.GtU(argc, b.Const(uint64(2+i))), func() {
				a := b.Arg(2 + i)
				b.If(b.NonZero(a.Kind), func() { v.Set(pyMathFloat(b, fn, a)) })
			})
		}
		b.If(b.Or2(b.FLt(rel.Get(), b.Const(0)), b.FLt(abs.Get(), b.Const(0))), func() {
			b.Raise("ValueError", "tolerances must be non-negative")
		})
	}
	b.If(b.FEq(x, y), func() { b.AnswerKind(model.KBool, b.Const(1)) })
	mag := b.Const(pyMathMag)
	b.If(b.Or2(b.Eq(b.And(x, mag), b.Const(pyMathInf)), b.Eq(b.And(y, mag), b.Const(pyMathInf))), func() {
		b.AnswerKind(model.KBool, b.Const(0))
	})
	diff := b.And(b.FSub(y, x), mag)
	r := b.Var(b.Const(0))
	b.If(b.Or2(b.FLe(diff, b.And(b.FMul(rel.Get(), y), mag)), b.FLe(diff, b.And(b.FMul(rel.Get(), x), mag)), b.FLe(diff, abs.Get())), func() {
		r.Set(b.Const(1))
	})
	b.AnswerKind(model.KBool, r.Get())
}
