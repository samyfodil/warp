package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

func init() {
	core := func(name, fn string, build func(b *kbuild.B)) {
		kbuild.Register(kbuild.Def{Name: name, Core: true, Py: []kbuild.Binding{{Holder: "math", Name: fn}}, Build: build})
	}
	core("PyMathGcd", "gcd", pyMathGcd)
	core("PyMathLcm", "lcm", pyMathLcm)
	core("PyMathIsqrt", "isqrt", pyMathIsqrt)
	core("PyMathFactorial", "factorial", pyMathFactorial)
	core("PyMathComb", "comb", pyMathComb)
	core("PyMathPerm", "perm", pyMathPerm)
	core("PyMathProd", "prod", pyMathProd)
	kbuild.Register(kbuild.Def{Name: "PyMathProdKw", Build: pyMathProdKw})
	kbuild.Register(kbuild.Def{Name: "PyMathDist", Core: true, Py: []kbuild.Binding{{Holder: "math", Name: "dist"}}, Build: pyMathDist(false), NoFMA: pyMathDist(true)})
	core("PyMathSumprod", "sumprod", pyMathSumprod)
	core("PyMathFsum", "fsum", pyMathFsum)
}

// pyMathPoll polls every 64K iterations of the loop counter i; a rerun is idempotent, the loops
// write nothing.
func pyMathPoll(b *kbuild.B, i kbuild.V) {
	b.If(b.And2(b.NonZero(i), b.Zero(b.And(i, b.Const(0xffff)))), b.Poll)
}

// pyMathAbs is the magnitude of the small int or bool payload v.
func pyMathAbs(b *kbuild.B, v kbuild.V) kbuild.V {
	m := b.Var(v)
	b.If(b.Lt(v, b.ConstI(0)), func() { m.Set(b.Sub(b.Const(0), v)) })
	return m.Get()
}

// pyMathGcd64 is the greatest common divisor of unsigned words x and y.
func pyMathGcd64(b *kbuild.B, x, y kbuild.V) kbuild.V {
	a, c := b.Var(x), b.Var(y)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(c.Get()), l.Break)
		t := b.RemU(a.Get(), c.Get())
		a.Set(c.Get())
		c.Set(t)
	})
	return a.Get()
}

// pyMathAnswerMag answers the non-negative int of magnitude mag.
func pyMathAnswerMag(b *kbuild.B, mag kbuild.V) {
	k, p := pyIntFromMag(b, mag, b.Const(0))
	b.Answer(k, p)
}

// pyMathGcd is gcd(*integers) of small ints and bools: a fold of Euclid's algorithm; any other
// argument sends the whole call to Go, which indexes each as CPython does.
func pyMathGcd(b *kbuild.B) {
	pyAnswerResumed(b)
	argc := b.Argc()
	acc, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), argc), l.Break)
		pyMathPoll(b, i.Get())
		x := b.ArgAt(i.Get())
		b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { pyMathWhole(b, coreout.MathGcd) })
		acc.Set(pyMathGcd64(b, acc.Get(), pyMathAbs(b, x.Payload)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyMathAnswerMag(b, acc.Get())
}

// pyMathLcm is lcm(*integers) of small ints and bools whose result fits a word. Every argument is
// looked at, as CPython indexes each after a zero.
func pyMathLcm(b *kbuild.B) {
	pyAnswerResumed(b)
	argc := b.Argc()
	acc, i := b.Var(b.Const(1)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), argc), l.Break)
		pyMathPoll(b, i.Get())
		x := b.ArgAt(i.Get())
		b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { pyMathWhole(b, coreout.MathLcm) })
		m := pyMathAbs(b, x.Payload)
		b.IfElse(b.Or2(b.Zero(m), b.Zero(acc.Get())), func() { acc.Set(b.Const(0)) }, func() {
			q := b.DivU(m, pyMathGcd64(b, acc.Get(), m))
			b.If(b.GtU(acc.Get(), b.DivU(b.Const(^uint64(0)), q)), func() { pyMathWhole(b, coreout.MathLcm) })
			acc.Set(b.Mul(acc.Get(), q))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyMathAnswerMag(b, acc.Get())
}

// pyMathIsqrt is isqrt(n) of a small int: the floor of the float square root, corrected by one step
// either way; a negative one raises, any other argument is Go's.
func pyMathIsqrt(b *kbuild.B) {
	pyBuiltinArity(b, "isqrt", 1, 1)
	pyAnswerResumed(b)
	x := b.Arg(0)
	b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { pyMathWhole(b, coreout.MathIsqrt) })
	n := x.Payload
	b.If(b.Lt(n, b.ConstI(0)), func() { b.Raise("ValueError", "isqrt() argument must be nonnegative") })
	s := b.Var(b.F2I(b.FSqrt(b.I2F(n))))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LeU(b.Mul(s.Get(), s.Get()), n), l.Break)
		s.Set(b.Sub(s.Get(), b.Const(1)))
	})
	b.Loop(func(l *kbuild.Loop) {
		next := b.Add(s.Get(), b.Const(1))
		b.If(b.GtU(b.Mul(next, next), n), l.Break)
		s.Set(next)
	})
	pyMathAnswerMag(b, s.Get())
}

// pyMathFactorialOf answers n! for the small int payload n up to 20, raises for a negative one, and
// sends any other to Go as function f.
func pyMathFactorialOf(b *kbuild.B, n kbuild.V, f coreout.MathFn) {
	b.If(b.Lt(n, b.ConstI(0)), func() { b.Raise("ValueError", "factorial() not defined for negative values") })
	b.If(b.Gt(n, b.ConstI(20)), func() { pyMathWhole(b, f) })
	acc, i := b.Var(b.Const(1)), b.Var(b.Const(2))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(i.Get(), n), l.Break)
		acc.Set(b.Mul(acc.Get(), i.Get()))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyMathAnswerMag(b, acc.Get())
}

// pyMathFactorial is factorial(n) of a small int up to 20.
func pyMathFactorial(b *kbuild.B) {
	pyBuiltinArity(b, "factorial", 1, 1)
	pyAnswerResumed(b)
	x := b.Arg(0)
	b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { pyMathWhole(b, coreout.MathFactorial) })
	pyMathFactorialOf(b, x.Payload, coreout.MathFactorial)
}

// pyMathNK is the arguments n and k of comb and perm when both are small ints, which are checked as
// CPython does (n first); any other pair is Go's, which indexes both before it checks either.
func pyMathNK(b *kbuild.B, f coreout.MathFn) (n, k kbuild.V) {
	x, y := b.Arg(0), b.Arg(1)
	b.If(b.NotC(b.And2(pyIsSmallKind(b, x.Kind), pyIsSmallKind(b, y.Kind))), func() { pyMathWhole(b, f) })
	b.If(b.Lt(x.Payload, b.ConstI(0)), func() { b.Raise("ValueError", "n must be a non-negative integer") })
	b.If(b.Lt(y.Payload, b.ConstI(0)), func() { b.Raise("ValueError", "k must be a non-negative integer") })
	b.If(b.Lt(x.Payload, y.Payload), func() { b.AnswerKind(model.KInt, b.Const(0)) })
	return x.Payload, y.Payload
}

// pyMathComb is comb(n, k) of small ints: k is the smaller of k and n-k, and the result is built by
// the exact steps result*(n-k+i)/i, which any step that leaves a word gives to Go.
func pyMathComb(b *kbuild.B) {
	pyBuiltinArity(b, "comb", 2, 2)
	pyAnswerResumed(b)
	n, k0 := pyMathNK(b, coreout.MathComb)
	k := b.Var(k0)
	b.If(b.LtU(b.Sub(n, k0), k0), func() { k.Set(b.Sub(n, k0)) })
	b.If(b.Zero(k.Get()), func() { b.AnswerKind(model.KInt, b.Const(1)) })
	acc, i := b.Var(b.Const(1)), b.Var(b.Const(1))
	base := b.Sub(n, k.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(i.Get(), k.Get()), l.Break)
		m := b.Add(base, i.Get())
		b.If(b.GtU(acc.Get(), b.DivU(b.Const(^uint64(0)), m)), func() { pyMathWhole(b, coreout.MathComb) })
		acc.Set(b.DivU(b.Mul(acc.Get(), m), i.Get()))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyMathAnswerMag(b, acc.Get())
}

// pyMathPerm is perm(n[, k]) of small ints: n!/(n-k)! as the product of k descending words, or n! for
// an absent or None k.
func pyMathPerm(b *kbuild.B) {
	pyBuiltinArity(b, "perm", 1, 2)
	pyAnswerResumed(b)
	argc := b.Argc()
	factorial := b.Var(b.Const(1))
	b.If(b.Eq(argc, b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KNone)), func() { factorial.Set(b.Const(0)) })
	})
	b.If(b.NonZero(factorial.Get()), func() {
		x := b.Arg(0)
		b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { pyMathWhole(b, coreout.MathPerm) })
		pyMathFactorialOf(b, x.Payload, coreout.MathPerm)
	})
	n, k := pyMathNK(b, coreout.MathPerm)
	acc, i := b.Var(b.Const(1)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), k), l.Break)
		m := b.Sub(n, i.Get())
		b.If(b.GtU(acc.Get(), b.DivU(b.Const(^uint64(0)), m)), func() { pyMathWhole(b, coreout.MathPerm) })
		acc.Set(b.Mul(acc.Get(), m))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyMathAnswerMag(b, acc.Get())
}

// pyMathProd is prod(iterable) called with its arguments by position, which can only be the
// iterable: start is keyword-only.
func pyMathProd(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.GtU(argc, b.Const(2)), func() { b.Raise("TypeError", "prod() takes at most 2 arguments (%d given)", argc) })
	b.If(b.Ne(argc, b.Const(1)), func() { b.Raise("TypeError", "prod() takes exactly 1 positional argument (%d given)", argc) })
	pyMathProdOf(b)
}

// pyMathProdKw is prod(iterable, start=1) as its keyword entry passes it: the iterable, then start
// when it is given.
func pyMathProdKw(b *kbuild.B) {
	pyBuiltinArity(b, "prod", 1, 2)
	pyMathProdOf(b)
}

// pyMathProdOf is prod over the iterable and start of a list or tuple of small ints and floats: ints
// multiplied in a word while the product stays a small int, floats as CPython's float path does (an
// int item as the float it converts to). Another iterable, item or start, or an int product past a
// small int, is Go's whole call, which reads the iterable item by item.
func pyMathProdOf(b *kbuild.B) {
	pyAnswerResumed(b)
	x := b.Arg(0)
	b.If(b.And2(b.Ne(x.Kind, b.Const(model.KList)), b.Ne(x.Kind, b.Const(model.KTuple))), func() { pyMathWhole(b, coreout.MathProd) })
	items, n := pySeqCell(b)
	sk, sp := b.Var(b.Const(model.KInt)), b.Var(b.Const(1))
	b.If(b.Eq(b.Argc(), b.Const(2)), func() {
		s := b.Arg(1)
		sk.Set(s.Kind)
		sp.Set(s.Payload)
	})
	b.If(b.Zero(n), func() { b.Answer(sk.Get(), sp.Get()) })
	isFloat := b.Var(b.Const(0))
	acc := b.Var(sp.Get())
	b.IfElse(b.Eq(sk.Get(), b.Const(model.KFloat)), func() { isFloat.Set(b.Const(1)) }, func() {
		b.If(b.Ne(sk.Get(), b.Const(model.KInt)), func() { pyMathWhole(b, coreout.MathProd) })
	})
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		pyMathPoll(b, i.Get())
		it := pySlotAt(b, items, i.Get())
		small := pyIsSmallKind(b, it.Kind)
		b.IfElse(b.NonZero(isFloat.Get()), func() {
			f := b.Var(it.Payload)
			b.If(small, func() { f.Set(b.I2F(it.Payload)) })
			b.If(b.And2(b.NotC(small), b.Ne(it.Kind, b.Const(model.KFloat))), func() { pyMathWhole(b, coreout.MathProd) })
			acc.Set(b.FMul(acc.Get(), f.Get()))
		}, func() {
			b.IfElse(small, func() {
				ma, mi := pyMathAbs(b, acc.Get()), pyMathAbs(b, it.Payload)
				neg := b.Xor(b.ShrU(acc.Get(), 63), b.ShrU(it.Payload, 63))
				b.If(b.NonZero(mi), func() {
					b.If(b.GtU(ma, b.DivU(b.Const(model.MaxSmall), mi)), func() { pyMathWhole(b, coreout.MathProd) })
				})
				p := b.Mul(ma, mi)
				b.IfElse(b.NonZero(neg), func() { acc.Set(b.Sub(b.Const(0), p)) }, func() { acc.Set(p) })
			}, func() {
				b.If(b.NotC(b.Eq(it.Kind, b.Const(model.KFloat))), func() { pyMathWhole(b, coreout.MathProd) })
				acc.Set(b.FMul(b.I2F(acc.Get()), it.Payload))
				isFloat.Set(b.Const(1))
			})
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.NonZero(isFloat.Get()), func() { b.AnswerKind(model.KFloat, acc.Get()) })
	pyAnswerInt(b, acc.Get())
}

// pyMathSeq is the elements cell and the length of the list or tuple x.
func pyMathSeq(b *kbuild.B, x kbuild.Pair) (kbuild.V, kbuild.V) {
	items, n := b.Var(b.And(x.Payload, b.Const(0xffffffff))), b.Var(b.Const(0))
	b.If(b.Eq(x.Kind, b.Const(model.KList)), func() { items.Set(b.Load32(items.Get(), objCell)) })
	b.If(b.NonZero(items.Get()), func() { n.Set(b.Load32(items.Get(), pyElemLen)) })
	return items.Get(), n.Get()
}

// pyMathFloatOf is the float bits of item x, a float or a small int; any other item sends the call
// to Go as function f.
func pyMathFloatOf(b *kbuild.B, x kbuild.Pair, f coreout.MathFn) kbuild.V {
	v := b.Var(x.Payload)
	b.IfElse(pyIsSmallKind(b, x.Kind), func() { v.Set(b.I2F(x.Payload)) }, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KFloat)), func() { pyMathWhole(b, f) })
	})
	return v.Get()
}

// pyMathDist is dist(p, q) of two lists or tuples of equal length holding floats and small ints:
// CPython 3.12's vector_norm (pyMathNorm) over the absolute differences. Another argument and a
// length mismatch are Go's.
func pyMathDist(unfused bool) func(b *kbuild.B) {
	return func(b *kbuild.B) { pyMathDistBody(b, unfused) }
}

func pyMathDistBody(b *kbuild.B, unfused bool) {
	pyBuiltinArity(b, "dist", 2, 2)
	pyAnswerResumed(b)
	p, q := b.Arg(0), b.Arg(1)
	seq := func(x kbuild.Pair) kbuild.C {
		return b.Or2(b.Eq(x.Kind, b.Const(model.KList)), b.Eq(x.Kind, b.Const(model.KTuple)))
	}
	b.If(b.NotC(b.And2(seq(p), seq(q))), func() { pyMathWhole(b, coreout.MathDist) })
	pi, n := pyMathSeq(b, p)
	qi, qn := pyMathSeq(b, q)
	b.If(b.Ne(n, qn), func() { pyMathWhole(b, coreout.MathDist) })
	mask := b.Const(1<<63 - 1)
	diff := func(i kbuild.V) kbuild.V {
		x := pyMathFloatOf(b, pySlotAt(b, pi, i), coreout.MathDist)
		y := pyMathFloatOf(b, pySlotAt(b, qi, i), coreout.MathDist)
		return b.And(b.FSub(x, y), mask)
	}
	max, nan, i := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		pyMathPoll(b, i.Get())
		d := diff(i.Get())
		b.If(jsIsNaN(b, d), func() { nan.Set(b.Const(1)) })
		b.If(b.FGt(d, max.Get()), func() { max.Set(d) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Eq(max.Get(), b.Const(jsInf)), func() { b.AnswerKind(model.KFloat, max.Get()) })
	b.If(b.NonZero(nan.Get()), func() { b.AnswerKind(model.KFloat, b.Const(0x7ff8000000000000)) })
	b.If(b.Or2(b.Zero(max.Get()), b.LeU(n, b.Const(1))), func() { b.AnswerKind(model.KFloat, max.Get()) })
	pyMathNorm(b, unfused, n, max.Get(), diff, func(i kbuild.V) { pyMathPoll(b, i) })
}

// pyMathTwoProd is the product z of float bits x and y and its rounding error, by Dekker's
// algorithm, which is exact while no split overflows and no error term is subnormal (the callers
// keep the operands to the range 2**-400 to 2**500).
func pyMathTwoProd(b *kbuild.B, x, y kbuild.V) (z, zz kbuild.V) {
	t27 := b.Const(math.Float64bits(134217729.0))
	split := func(v kbuild.V) (hi, lo kbuild.V) {
		t := b.FMul(v, t27)
		hi = b.FSub(t, b.FSub(t, v))
		return hi, b.FSub(v, hi)
	}
	z = b.FMul(x, y)
	xh, xl := split(x)
	yh, yl := split(y)
	e := b.FSub(b.FMul(xh, yh), z)
	e = b.FAdd(e, b.FMul(xh, yl))
	e = b.FAdd(e, b.FMul(xl, yh))
	return z, b.FAdd(e, b.FMul(xl, yl))
}

// pyMathDlSum is the sum x of float bits a and b and its rounding error y (Knuth's two-sum).
func pyMathDlSum(b *kbuild.B, a, c kbuild.V) (x, y kbuild.V) {
	x = b.FAdd(a, c)
	z := b.FSub(x, a)
	return x, b.FAdd(b.FSub(a, b.FSub(x, z)), b.FSub(c, z))
}

// pyMathSumprod is sumprod(p, q) of two lists or tuples of equal length: pairs of ints summed in a
// word, then pairs of a float with a float, int or bool (or of an int or bool with a float) summed
// as CPython's three-double total, with the int sum added to it at the end. Any other pair,
// operands outside the range the error-free product keeps exact, a total that stops being finite,
// and every other argument are Go's.
func pyMathSumprod(b *kbuild.B) {
	pyBuiltinArity(b, "sumprod", 2, 2)
	pyAnswerResumed(b)
	p, q := b.Arg(0), b.Arg(1)
	seq := func(x kbuild.Pair) kbuild.C {
		return b.Or2(b.Eq(x.Kind, b.Const(model.KList)), b.Eq(x.Kind, b.Const(model.KTuple)))
	}
	b.If(b.NotC(b.And2(seq(p), seq(q))), func() { pyMathWhole(b, coreout.MathSumprod) })
	pi, n := pyMathSeq(b, p)
	qi, qn := pyMathSeq(b, q)
	b.If(b.Ne(n, qn), func() { pyMathWhole(b, coreout.MathSumprod) })
	whole := func() { pyMathWhole(b, coreout.MathSumprod) }
	itotal, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		pyMathPoll(b, i.Get())
		x, y := pySlotAt(b, pi, i.Get()), pySlotAt(b, qi, i.Get())
		b.If(b.NotC(b.And2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(y.Kind, b.Const(model.KInt)))), l.Break)
		ma, mi := pyMathAbs(b, x.Payload), pyMathAbs(b, y.Payload)
		b.If(b.NonZero(mi), func() { b.If(b.GtU(ma, b.DivU(b.Const(model.MaxSmall), mi)), whole) })
		prod := b.Var(b.Mul(ma, mi))
		b.If(b.NonZero(b.Xor(b.ShrU(x.Payload, 63), b.ShrU(y.Payload, 63))), func() { prod.Set(b.Sub(b.Const(0), prod.Get())) })
		sum := b.Add(itotal.Get(), prod.Get())
		b.If(b.NonZero(b.ShrU(b.And(b.Xor(itotal.Get(), sum), b.Xor(prod.Get(), sum)), 63)), whole)
		itotal.Set(sum)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.GeU(i.Get(), n), func() { pyAnswerInt(b, itotal.Get()) })
	zero := b.Const(0)
	hi, lo, tiny := b.Var(zero), b.Var(zero), b.Var(zero)
	// inRange is whether float bits v are zero or in the range the error-free product keeps exact.
	inRange := func(v kbuild.V) kbuild.C {
		e := b.ShrU(b.And(v, b.Const(1<<63-1)), 52)
		return b.Or2(b.Zero(b.And(v, b.Const(1<<63-1))), b.And2(b.GeU(e, b.Const(623)), b.LeU(e, b.Const(1523))))
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		pyMathPoll(b, i.Get())
		x, y := pySlotAt(b, pi, i.Get()), pySlotAt(b, qi, i.Get())
		isInt := func(k kbuild.V) kbuild.C { return pyIsSmallKind(b, k) }
		xf, yf := b.Eq(x.Kind, b.Const(model.KFloat)), b.Eq(y.Kind, b.Const(model.KFloat))
		b.If(b.NotC(b.Or2(b.And2(xf, b.Or2(yf, isInt(y.Kind))), b.And2(yf, isInt(x.Kind)))), whole)
		xv, yv := b.Var(x.Payload), b.Var(y.Payload)
		b.If(isInt(x.Kind), func() { xv.Set(b.I2F(x.Payload)) })
		b.If(isInt(y.Kind), func() { yv.Set(b.I2F(y.Payload)) })
		b.If(b.NotC(b.And2(inRange(xv.Get()), inRange(yv.Get()))), whole)
		z, zz := pyMathTwoProd(b, xv.Get(), yv.Get())
		sh, sl := pyMathDlSum(b, hi.Get(), z)
		r1h, r1l := pyMathDlSum(b, lo.Get(), zz)
		r2h, r2l := pyMathDlSum(b, r1h, sl)
		b.If(b.GeU(b.And(sh, b.Const(1<<63-1)), b.Const(jsInf)), whole)
		hi.Set(sh)
		lo.Set(r2h)
		tiny.Set(b.FAdd(b.FAdd(tiny.Get(), r1l), r2l))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	last, lastLo := pyMathDlSum(b, lo.Get(), hi.Get())
	d := b.FAdd(b.FAdd(tiny.Get(), lastLo), last)
	b.AnswerKind(model.KFloat, b.FAdd(b.I2F(itotal.Get()), d))
}

// pyMathFsum is fsum(iterable) of a list or tuple of floats and small ints, CPython's msum: the
// partials, non-overlapping and in increasing magnitude, in the header's scratch words
// (mem.HdrKernelScratch); an infinity or a NaN summed aside, the partials summed exactly at the end
// and the last rounding corrected half way. Another iterable or item, or more partials than the
// scratch words hold, is Go's whole call.
func pyMathFsum(b *kbuild.B) {
	pyAnswerResumed(b)
	pyBuiltinArity(b, "fsum", 1, 1)
	x := b.Arg(0)
	b.If(b.And2(b.Ne(x.Kind, b.Const(model.KList)), b.Ne(x.Kind, b.Const(model.KTuple))), func() { pyMathWhole(b, coreout.MathFsum) })
	items, n := pySeqCell(b)
	zero, mag := b.Const(0), b.Const(pyMathMag)
	partial := func(j kbuild.V) kbuild.V { return b.Add(b.Const(mem.HdrKernelScratch), b.Shl(j, 3)) }
	np, special, inf := b.Var(zero), b.Var(zero), b.Var(zero)
	i := b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		pyMathPoll(b, i.Get())
		it := pySlotAt(b, items, i.Get())
		i.Set(b.Add(i.Get(), b.Const(1)))
		xv := b.Var(it.Payload)
		b.IfElse(pyIsSmallKind(b, it.Kind), func() { xv.Set(b.I2F(it.Payload)) }, func() {
			b.If(b.Ne(it.Kind, b.Const(model.KFloat)), func() { pyMathWhole(b, coreout.MathFsum) })
		})
		xsave := xv.Get()
		w, j := b.Var(zero), b.Var(zero)
		b.Loop(func(inner *kbuild.Loop) {
			b.If(b.GeU(j.Get(), np.Get()), inner.Break)
			y := b.Var(b.Load64(partial(j.Get()), 0))
			j.Set(b.Add(j.Get(), b.Const(1)))
			b.If(b.FLt(b.And(xv.Get(), mag), b.And(y.Get(), mag)), func() {
				t := xv.Get()
				xv.Set(y.Get())
				y.Set(t)
			})
			hi := b.FAdd(xv.Get(), y.Get())
			lo := b.FSub(y.Get(), b.FSub(hi, xv.Get()))
			b.If(b.NotC(b.FEq(lo, zero)), func() {
				b.Store64(partial(w.Get()), 0, lo)
				w.Set(b.Add(w.Get(), b.Const(1)))
			})
			xv.Set(hi)
		})
		np.Set(w.Get())
		b.If(b.FEq(xv.Get(), zero), l.Continue)
		b.If(b.GeU(b.And(xv.Get(), mag), b.Const(pyMathInf)), func() {
			b.If(b.LtU(b.And(xsave, mag), b.Const(pyMathInf)), func() { b.Raise("OverflowError", "intermediate overflow in fsum") })
			b.If(b.Eq(b.And(xsave, mag), b.Const(pyMathInf)), func() { inf.Set(b.FAdd(inf.Get(), xsave)) })
			special.Set(b.FAdd(special.Get(), xsave))
			np.Set(zero)
			l.Continue()
		})
		b.If(b.GeU(np.Get(), b.Const(mem.KernelScratchWords)), func() { pyMathWhole(b, coreout.MathFsum) })
		b.Store64(partial(np.Get()), 0, xv.Get())
		np.Set(b.Add(np.Get(), b.Const(1)))
	})
	b.If(b.NotC(b.FEq(special.Get(), zero)), func() {
		b.If(b.GtU(b.And(inf.Get(), mag), b.Const(pyMathInf)), func() { b.Raise("ValueError", "-inf + inf in fsum") })
		b.AnswerKind(model.KFloat, special.Get())
	})
	b.If(b.Zero(np.Get()), func() { b.AnswerKind(model.KFloat, zero) })
	k := b.Var(b.Sub(np.Get(), b.Const(1)))
	hi, lo := b.Var(b.Load64(partial(k.Get()), 0)), b.Var(zero)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(k.Get()), l.Break)
		xh := hi.Get()
		k.Set(b.Sub(k.Get(), b.Const(1)))
		y := b.Load64(partial(k.Get()), 0)
		hi.Set(b.FAdd(xh, y))
		lo.Set(b.FSub(y, b.FSub(hi.Get(), xh)))
		b.If(b.NotC(b.FEq(lo.Get(), zero)), l.Break)
	})
	b.If(b.NonZero(k.Get()), func() {
		below := b.Load64(partial(b.Sub(k.Get(), b.Const(1))), 0)
		b.If(b.Or2(b.And2(b.FLt(lo.Get(), zero), b.FLt(below, zero)), b.And2(b.FGt(lo.Get(), zero), b.FGt(below, zero))), func() {
			y := b.FMul(lo.Get(), b.Const(math.Float64bits(2)))
			xs := b.FAdd(hi.Get(), y)
			b.If(b.FEq(y, b.FSub(xs, hi.Get())), func() { hi.Set(xs) })
		})
	})
	b.AnswerKind(model.KFloat, hi.Get())
}
