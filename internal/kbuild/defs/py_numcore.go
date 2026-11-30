package defs

import (
	"fmt"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
)

func init() {
	core := func(name, fn string, build func(b *kbuild.B)) {
		kbuild.Register(kbuild.Def{Name: name, Core: true, Py: []kbuild.Binding{{Holder: "builtins", Name: fn}}, Build: build})
	}
	core("PyAbs", "abs", pyAbsBuiltin)
	core("PyMin", "min", func(b *kbuild.B) { pyMinMax(b, "min", false) })
	core("PyMax", "max", func(b *kbuild.B) { pyMinMax(b, "max", true) })
	core("PySum", "sum", pySum)
	core("PyDivmod", "divmod", pyDivmod)
	core("PyRound", "round", pyRound)
	core("PyPow", "pow", pyPow)
}

// pyBuiltinArity raises the TypeError of PyArg_ParseTuple's count message for builtin name, given
// argc arguments, taking lo to hi.
func pyBuiltinArity(b *kbuild.B, name string, lo, hi int) {
	argc := b.Argc()
	least, most := "at least", "at most"
	if lo == hi {
		least, most = "exactly", "exactly"
	}
	b.If(b.LtU(argc, b.Const(uint64(lo))), func() {
		b.Raise("TypeError", fmt.Sprintf("%s() takes %s %d argument%s ", name, least, lo, pluralS(lo))+"(%d given)", argc)
	})
	b.If(b.GtU(argc, b.Const(uint64(hi))), func() {
		b.Raise("TypeError", fmt.Sprintf("%s() takes %s %d argument%s ", name, most, hi, pluralS(hi))+"(%d given)", argc)
	})
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// pyIsSmallKind is whether kind k is an int's or a bool's, whose payload is an int64.
func pyIsSmallKind(b *kbuild.B, k kbuild.V) kbuild.C {
	return b.Or2(b.Eq(k, b.Const(model.KInt)), b.Eq(k, b.Const(model.KBool)))
}

// pyAnswerResumed answers what the callback that a run before it made answered, when this run
// resumes after one.
func pyAnswerResumed(b *kbuild.B) {
	b.If(b.NonZero(b.Resume()), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
}

// pyAnswerBy ends the path with the answer of callback c on x and y.
func pyAnswerBy(b *kbuild.B, c coreout.Call, x, y kbuild.Pair) {
	b.Callback(c, b.Const(1), b.Const(0), x, y)
}

// pyAnswerInt answers the int of signed word v: a small int, else a fresh big int.
func pyAnswerInt(b *kbuild.B, v kbuild.V) {
	neg := b.ShrU(v, 63)
	mag := b.Var(v)
	b.If(b.NonZero(neg), func() { mag.Set(b.Sub(b.Const(0), v)) })
	k, p := pyIntFromMag(b, mag.Get(), neg)
	b.Answer(k, p)
}

// pyAbsBuiltin is abs(x): an int's magnitude, a float's with its sign bit cleared, anything else by
// coreout.CallAbs.
func pyAbsBuiltin(b *kbuild.B) {
	pyBuiltinArity(b, "abs", 1, 1)
	pyAnswerResumed(b)
	x := b.Arg(0)
	b.If(b.Eq(x.Kind, b.Const(model.KFloat)), func() { b.AnswerKind(model.KFloat, b.And(x.Payload, b.Const(1<<63-1))) })
	b.If(pyIsSmallKind(b, x.Kind), func() {
		v := b.Var(x.Payload)
		b.If(b.Lt(x.Payload, b.ConstI(0)), func() { v.Set(b.Sub(b.Const(0), x.Payload)) })
		pyAnswerInt(b, v.Get())
	})
	pyAnswerBy(b, coreout.CallAbs, x, x)
}

// pySeqCell is the elements cell of the sequence argument 0 of min, max or sum and its length: a
// tuple's or a list's as it is, any other value made a tuple of its items first (coreout.CoerceItems).
func pySeqCell(b *kbuild.B) (kbuild.V, kbuild.V) {
	x := b.Arg(0)
	items := b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KTuple)), func() { items.Set(b.And(x.Payload, b.Const(0xffffffff))) }, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KList)), func() { b.Coerce(0, coreout.CoerceItems) })
		items.Set(b.Load32(b.And(x.Payload, b.Const(0xffffffff)), objCell))
	})
	n := b.Var(b.Const(0))
	b.If(b.NonZero(items.Get()), func() { n.Set(b.Load32(items.Get(), pyElemLen)) })
	return items.Get(), n.Get()
}

// pySlotAt is the pair in slot i of elements cell items.
func pySlotAt(b *kbuild.B, items, i kbuild.V) kbuild.Pair {
	slot := b.Add(items, b.Shl(i, 4))
	return kbuild.Pair{Kind: b.Load64(slot, pyElemSlots), Payload: b.Load64(slot, pyElemSlots+8)}
}

// pyFloatLess is x < y for float bits: false for a NaN, and for the two zeros, which are equal.
func pyFloatLess(b *kbuild.B, x, y kbuild.V) kbuild.C {
	nan := b.Or2(jsIsNaN(b, x), jsIsNaN(b, y))
	zeros := b.And2(b.Zero(b.And(x, b.Const(jsMagMask))), b.Zero(b.And(y, b.Const(jsMagMask))))
	return b.And2(b.NotC(nan), b.NotC(zeros), b.LtU(jsKey(b, x), jsKey(b, y)))
}

// pyLessKnown is whether the comparison of x with y (x < y; y < x for the greatest) is known without
// Python code, which holds for two ints, bools or floats, and the answer then.
func pyLessKnown(b *kbuild.B, x, y kbuild.Pair, max bool) (kbuild.V, kbuild.V) {
	known, lt := b.Var(b.Const(0)), b.Var(b.Const(0))
	a, c := x, y
	if max {
		a, c = y, x
	}
	b.IfElse(b.And2(pyIsSmallKind(b, x.Kind), pyIsSmallKind(b, y.Kind)), func() {
		known.Set(b.Const(1))
		b.If(b.Lt(a.Payload, c.Payload), func() { lt.Set(b.Const(1)) })
	}, func() {
		b.If(b.And2(b.Eq(x.Kind, b.Const(model.KFloat)), b.Eq(y.Kind, b.Const(model.KFloat))), func() {
			known.Set(b.Const(1))
			b.If(pyFloatLess(b, a.Payload, c.Payload), func() { lt.Set(b.Const(1)) })
		})
	})
	return known.Get(), lt.Get()
}

// pyMinMax is min or max of the arguments, or of the items of the one argument, by the comparison of
// each item with the best so far (CPython's item < best, item > best): ints and floats are compared
// here, any other pair by a callback (coreout.CallLt, CallGt) the run after resumes from, with the
// index of the item as its state plus one and the best's as its aux.
func pyMinMax(b *kbuild.B, name string, max bool) {
	argc := b.Argc()
	b.If(b.Zero(argc), func() { b.Raise("TypeError", name+" expected at least 1 argument, got 0") })
	cmp := coreout.CallLt
	if max {
		cmp = coreout.CallGt
	}
	single := b.Eq(argc, b.Const(1))
	items, n := b.Var(b.Const(0)), b.Var(argc)
	b.If(single, func() {
		it, count := pySeqCell(b)
		items.Set(it)
		n.Set(count)
		b.If(b.Zero(count), func() { b.Raise("ValueError", name+"() iterable argument is empty") })
	})
	item := func(i kbuild.V) kbuild.Pair {
		k, p := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.IfElse(single, func() {
			a := pySlotAt(b, items.Get(), i)
			k.Set(a.Kind)
			p.Set(a.Payload)
		}, func() {
			a := b.ArgAt(i)
			k.Set(a.Kind)
			p.Set(a.Payload)
		})
		return kbuild.Pair{Kind: k.Get(), Payload: p.Get()}
	}
	best, i := b.Var(b.Const(0)), b.Var(b.Const(1))
	res := b.Resume()
	b.If(b.NonZero(res), func() {
		at := b.Sub(res, b.Const(1))
		b.IfElse(b.NonZero(b.CallAnswer().Payload), func() { best.Set(at) }, func() { best.Set(b.ResumeAux()) })
		i.Set(b.Add(at, b.Const(1)))
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Ge(i.Get(), n.Get()), l.Break)
		x, y := item(i.Get()), item(best.Get())
		known, lt := pyLessKnown(b, x, y, max)
		b.If(b.Zero(known), func() {
			// A list is copied before a callback may change it.
			b.If(b.And2(single, b.Eq(b.Arg(0).Kind, b.Const(model.KList))), func() { b.Coerce(0, coreout.CoerceItems) })
			b.Callback(cmp, b.Add(i.Get(), b.Const(1)), best.Get(), x, y)
		})
		b.If(b.NonZero(lt), func() { best.Set(i.Get()) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	r := item(best.Get())
	b.Answer(r.Kind, r.Payload)
}

// pySum is sum(iterable[, start]) of small ints, added in a word, then floats, added as CPython
// does (Neumaier's compensated sum; small ints added plainly). Another item, or an int sum past a
// small int, ends it by coreout.CallSumRest, which adds the rest of the items to the sum so far,
// carrying the compensation in its aux word.
func pySum(b *kbuild.B) {
	pyBuiltinArity(b, "sum", 1, 2)
	pyAnswerResumed(b)
	argc := b.Argc()
	items, n := pySeqCell(b)
	rest := func(acc kbuild.Pair, comp, i kbuild.V) {
		b.Callback(coreout.CallSumRest, b.Const(1), comp, acc, kbuild.Pair{Kind: b.Const(model.KInt), Payload: i})
	}
	zero := b.Const(0)
	acc, fl, f := b.Var(zero), b.Var(zero), b.Var(zero)
	b.If(b.Eq(argc, b.Const(2)), func() {
		s := b.Arg(1)
		b.IfElse(b.Eq(s.Kind, b.Const(model.KFloat)), func() {
			fl.Set(b.Const(1))
			f.Set(s.Payload)
		}, func() {
			b.If(b.Ne(s.Kind, b.Const(model.KInt)), func() { rest(s, zero, zero) })
			acc.Set(s.Payload)
		})
	})
	i := b.Var(zero)
	b.If(b.Zero(fl.Get()), func() {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Ge(i.Get(), n), l.Break)
			x := pySlotAt(b, items, i.Get())
			b.If(b.Eq(x.Kind, b.Const(model.KFloat)), func() {
				f.Set(b.FAdd(b.I2F(acc.Get()), x.Payload))
				fl.Set(b.Const(1))
				i.Set(b.Add(i.Get(), b.Const(1)))
				l.Break()
			})
			accPair := kbuild.Pair{Kind: b.Const(model.KInt), Payload: acc.Get()}
			b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() { rest(accPair, zero, i.Get()) })
			sum := b.Add(acc.Get(), x.Payload)
			b.If(b.Or2(b.Lt(sum, b.ConstI(-1<<62)), b.Gt(sum, b.ConstI(model.MaxSmall))), func() { rest(accPair, zero, i.Get()) })
			acc.Set(sum)
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.If(b.Zero(fl.Get()), func() { b.AnswerKind(model.KInt, acc.Get()) })
	})
	c := b.Var(zero)
	abs := func(x kbuild.V) kbuild.V { return b.And(x, b.Const(1<<63-1)) }
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Ge(i.Get(), n), l.Break)
		x := pySlotAt(b, items, i.Get())
		b.IfElse(b.Eq(x.Kind, b.Const(model.KFloat)), func() {
			v := x.Payload
			t := b.FAdd(f.Get(), v)
			b.IfElse(b.FGe(abs(f.Get()), abs(v)), func() {
				c.Set(b.FAdd(c.Get(), b.FAdd(b.FSub(f.Get(), t), v)))
			}, func() {
				c.Set(b.FAdd(c.Get(), b.FAdd(b.FSub(v, t), f.Get())))
			})
			f.Set(t)
		}, func() {
			b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() {
				rest(kbuild.Pair{Kind: b.Const(model.KFloat), Payload: f.Get()}, c.Get(), i.Get())
			})
			f.Set(b.FAdd(f.Get(), b.I2F(x.Payload)))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	// The compensation is added when it is finite and not zero.
	b.If(b.And2(b.LtU(abs(c.Get()), b.Const(0x7ff0000000000000)), b.NonZero(abs(c.Get()))), func() {
		f.Set(b.FAdd(f.Get(), c.Get()))
	})
	b.AnswerKind(model.KFloat, f.Get())
}

// pyDivU is the quotient and remainder of unsigned words x and d, d not 0: shift and subtract over the
// bits x has more than d.
func pyDivU(b *kbuild.B, x, d kbuild.V) (kbuild.V, kbuild.V) {
	q, rem := b.Var(b.Const(0)), b.Var(x)
	b.If(b.GeU(x, d), func() {
		steps := b.Sub(pyBitLen64(b, x), pyBitLen64(b, d))
		div := b.Var(shlv(b, d, steps))
		i := b.Var(b.Add(steps, b.Const(1)))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(i.Get()), l.Break)
			q.Set(b.Shl(q.Get(), 1))
			b.If(b.GeU(rem.Get(), div.Get()), func() {
				rem.Set(b.Sub(rem.Get(), div.Get()))
				q.Set(b.Or(q.Get(), b.Const(1)))
			})
			div.Set(b.ShrU(div.Get(), 1))
			i.Set(b.Sub(i.Get(), b.Const(1)))
		})
	})
	return q.Get(), rem.Get()
}

// pyDivmod is divmod(x, y) of two ints as Python floors it: a tuple of the quotient and the remainder
// of y's sign; a zero divisor raises, a quotient past a small int and every other pair go by
// coreout.CallDivmod.
func pyDivmod(b *kbuild.B) {
	pyBuiltinArity(b, "divmod", 2, 2)
	pyAnswerResumed(b)
	x, y := b.Arg(0), b.Arg(1)
	b.If(b.And2(pyIsSmallKind(b, x.Kind), pyIsSmallKind(b, y.Kind)), func() {
		b.If(b.Zero(y.Payload), func() { b.Raise("ZeroDivisionError", "integer division or modulo by zero") })
		xneg, yneg := b.ShrU(x.Payload, 63), b.ShrU(y.Payload, 63)
		abs := func(v, neg kbuild.V) kbuild.V {
			m := b.Var(v)
			b.If(b.NonZero(neg), func() { m.Set(b.Sub(b.Const(0), v)) })
			return m.Get()
		}
		ux, uy := abs(x.Payload, xneg), abs(y.Payload, yneg)
		q0, r0 := pyDivU(b, ux, uy)
		q, m := b.Var(q0), b.Var(r0)
		b.IfElse(b.Eq(xneg, yneg), func() {
			b.If(b.NonZero(yneg), func() { m.Set(b.Sub(b.Const(0), r0)) })
		}, func() {
			b.IfElse(b.Zero(r0), func() { q.Set(b.Sub(b.Const(0), q0)) }, func() {
				q.Set(b.Sub(b.Const(0), b.Add(q0, b.Const(1))))
				m.Set(b.Sub(uy, r0))
				b.If(b.NonZero(yneg), func() { m.Set(b.Sub(b.Const(0), m.Get())) })
			})
		})
		b.If(b.Gt(q.Get(), b.ConstI(model.MaxSmall)), func() { pyAnswerBy(b, coreout.CallDivmod, x, y) })
		t := pyNewTuple(b, b.Const(2))
		b.Store64(t, pyElemSlots, b.Const(model.KInt))
		b.Store64(t, pyElemSlots+8, q.Get())
		b.Store64(t, pyElemSlots+16, b.Const(model.KInt))
		b.Store64(t, pyElemSlots+24, m.Get())
		b.AnswerKind(model.KTuple, t)
	})
	pyAnswerBy(b, coreout.CallDivmod, x, y)
}

// pyRound is round(x[, ndigits]) without ndigits: an int itself, a float's nearest int (half to even);
// every other call goes by coreout.CallRound.
func pyRound(b *kbuild.B) {
	pyBuiltinArity(b, "round", 1, 2)
	pyAnswerResumed(b)
	x := b.Arg(0)
	ndKind, ndPay := b.Var(b.Const(model.KNone)), b.Var(b.Const(0))
	absent := b.Var(b.Const(1))
	b.If(b.Eq(b.Argc(), b.Const(2)), func() {
		nd := b.Arg(1)
		ndKind.Set(nd.Kind)
		ndPay.Set(nd.Payload)
		b.If(b.Ne(nd.Kind, b.Const(model.KNone)), func() { absent.Set(b.Const(0)) })
	})
	b.If(b.NonZero(absent.Get()), func() {
		b.If(pyIsSmallKind(b, x.Kind), func() { b.AnswerKind(model.KInt, x.Payload) })
		b.If(b.Eq(x.Kind, b.Const(model.KFloat)), func() { pyFloatToIntOf(b, x.Payload, 3) })
	})
	pyAnswerBy(b, coreout.CallRound, x, kbuild.Pair{Kind: ndKind.Get(), Payload: ndPay.Get()})
}

// pyPow is pow(x, y) of an int and a non-negative int whose power stays below 2**63, by squaring with
// every product checked to fit; every other call goes by coreout.CallPow (CallPow3 with a modulus).
func pyPow(b *kbuild.B) {
	pyBuiltinArity(b, "pow", 2, 3)
	pyAnswerResumed(b)
	argc := b.Argc()
	x, y := b.Arg(0), b.Arg(1)
	b.If(b.Eq(argc, b.Const(3)), func() {
		b.If(b.Ne(b.Arg(2).Kind, b.Const(model.KNone)), func() { pyAnswerBy(b, coreout.CallPow3, x, y) })
	})
	b.If(b.And2(pyIsSmallKind(b, x.Kind), pyIsSmallKind(b, y.Kind), b.Ge(y.Payload, b.ConstI(0))), func() {
		neg := b.ShrU(x.Payload, 63)
		base := b.Var(x.Payload)
		b.If(b.NonZero(neg), func() { base.Set(b.Sub(b.Const(0), x.Payload)) })
		fits := func(p, q kbuild.V) kbuild.C {
			return b.And2(b.LtU(p, b.Const(1<<32)), b.LtU(q, b.Const(1<<32)), b.LtU(b.Mul(p, q), b.Const(1<<63)))
		}
		acc, e := b.Var(b.Const(1)), b.Var(y.Payload)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(e.Get()), l.Break)
			b.If(b.NonZero(b.And(e.Get(), b.Const(1))), func() {
				b.If(b.NotC(fits(acc.Get(), base.Get())), func() { pyAnswerBy(b, coreout.CallPow, x, y) })
				acc.Set(b.Mul(acc.Get(), base.Get()))
			})
			e.Set(b.ShrU(e.Get(), 1))
			b.If(b.NonZero(e.Get()), func() {
				b.If(b.NotC(fits(base.Get(), base.Get())), func() { pyAnswerBy(b, coreout.CallPow, x, y) })
				base.Set(b.Mul(base.Get(), base.Get()))
			})
		})
		odd := b.And(y.Payload, b.Const(1))
		sign := b.And(neg, odd)
		k, p := pyIntFromMag(b, acc.Get(), sign)
		b.Answer(k, p)
	})
	pyAnswerBy(b, coreout.CallPow, x, y)
}
