package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "MathHypot", Core: true, JS: []kbuild.Binding{{Holder: "Math", Name: "hypot"}}, Build: mathHypot})
	for _, d := range []struct {
		name, fn string
		f        func(irM, kbuild.V) kbuild.V
	}{
		{"MathLog", "log", irM.Log}, {"MathLog1p", "log1p", irM.Log1p}, {"MathLog2", "log2", irM.Log2},
		{"MathLog10", "log10", irM.Log10}, {"MathExp", "exp", irM.Exp}, {"MathExpm1", "expm1", irM.Expm1},
		{"MathCbrt", "cbrt", irM.Cbrt}, {"MathAsin", "asin", irM.Asin}, {"MathAcos", "acos", irM.Acos},
		{"MathAtan", "atan", irM.Atan}, {"MathAsinh", "asinh", irM.Asinh}, {"MathAcosh", "acosh", irM.Acosh},
		{"MathAtanh", "atanh", irM.Atanh}, {"MathSinh", "sinh", irM.Sinh}, {"MathCosh", "cosh", irM.Cosh},
		{"MathTanh", "tanh", irM.Tanh}, {"MathTan", "tan", irM.Tan}, {"MathSin", "sin", irM.Sin},
		{"MathCos", "cos", irM.Cos},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "Math", Name: d.fn}},
			Build: func(b *kbuild.B) { jsAnswerFloat(b, d.f(irM{O: irOps{b}}, jsNumArg(b, 0))) }})
	}
	kbuild.Register(kbuild.Def{Name: "MathPow", Core: true, JS: []kbuild.Binding{{Holder: "Math", Name: "pow"}},
		Build: mathPow(false), NoFMA: mathPow(true)})
	kbuild.Register(kbuild.Def{Name: "MathAtan2", Core: true, JS: []kbuild.Binding{{Holder: "Math", Name: "atan2"}},
		Build: func(b *kbuild.B) {
			y := jsNumArg(b, 0)
			jsAnswerFloat(b, irM{O: irOps{b}}.Atan2(y, jsNumArg(b, 1)))
		}})
}

// mathPow is Math.pow: glibc's pow as it is built for a machine with fused multiply-add or, when
// unfused, without; V8's own pow in a VM made with it (mem.HdrLegacyPow).
func mathPow(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) {
		x := jsNumArg(b, 0)
		y := jsNumArg(b, 1)
		m := irM{O: irOps{b}, Unfused: unfused}
		b.If(b.NonZero(b.Load8(b.Const(0), mem.HdrLegacyPow)), func() { jsAnswerFloat(b, m.LegacyPow(x, y)) })
		jsAnswerFloat(b, m.JSPow(x, y))
	}
}

// jsAnswerFloat answers the float x, a NaN as the one NaN of Numbers.
func jsAnswerFloat(b *kbuild.B, x kbuild.V) {
	b.If(jsIsNaN(b, x), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	jsAnswerNumber(b, x)
}

// mathHypot is Math.hypot as V8 makes it: every argument converted first, in order; +Infinity when
// one is infinite, else NaN when one is NaN, else 0 when all are zeros; else the root of the
// Kahan sum of the squares, each scaled by the greatest magnitude so that none overflows.
func mathHypot(b *kbuild.B) {
	argc := b.Argc()
	zero := b.Const(0)
	i, max, nan := b.Var(zero), b.Var(zero), b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), argc), l.Break)
		a := b.ArgAt(i.Get())
		b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { b.JSCoerceArg(i.Get(), coreout.CoerceNumber) })
		m := b.And(a.Payload, b.Const(jsMagMask))
		b.IfElse(b.GtU(m, b.Const(jsInf)), func() { nan.Set(b.Const(1)) }, func() {
			b.If(b.GtU(m, max.Get()), func() { max.Set(m) })
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Eq(max.Get(), b.Const(jsInf)), func() { jsAnswerNumber(b, b.Const(jsInf)) })
	b.If(b.NonZero(nan.Get()), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	b.If(b.Zero(max.Get()), func() { jsAnswerNumber(b, zero) })
	j, sum, comp := b.Var(zero), b.Var(zero), b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), argc), l.Break)
		n := b.FDiv(b.And(b.ArgAt(j.Get()).Payload, b.Const(jsMagMask)), max.Get())
		summand := b.FSub(b.FMul(n, n), comp.Get())
		pre := b.FAdd(sum.Get(), summand)
		comp.Set(b.FSub(b.FSub(pre, sum.Get()), summand))
		sum.Set(pre)
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	jsAnswerNumber(b, b.FMul(b.FSqrt(sum.Get()), max.Get()))
}
