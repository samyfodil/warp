package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// A dateField is what a Date.prototype getter reads of the time value.
type dateField int

const (
	dateTime dateField = iota
	dateYear
	dateMonth
	dateDate
	dateDay
	dateHours
	dateMinutes
	dateSeconds
	dateMillis
)

func init() {
	for _, d := range []struct {
		name, fn string
		field    dateField
	}{
		{"DateGetTime", "getTime", dateTime},
		{"DateValueOf", "valueOf", dateTime},
		{"DateGetUTCFullYear", "getUTCFullYear", dateYear},
		{"DateGetUTCMonth", "getUTCMonth", dateMonth},
		{"DateGetUTCDate", "getUTCDate", dateDate},
		{"DateGetUTCDay", "getUTCDay", dateDay},
		{"DateGetUTCHours", "getUTCHours", dateHours},
		{"DateGetUTCMinutes", "getUTCMinutes", dateMinutes},
		{"DateGetUTCSeconds", "getUTCSeconds", dateSeconds},
		{"DateGetUTCMilliseconds", "getUTCMilliseconds", dateMillis},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "Date.prototype", Name: d.fn}},
			Build: func(b *kbuild.B) { dateGet(b, d.fn, d.field) }})
	}
	kbuild.Register(kbuild.Def{Name: "BooleanToString", Core: true, JS: []kbuild.Binding{{Holder: "Boolean.prototype", Name: "toString"}},
		Build: booleanToString})
	kbuild.Register(kbuild.Def{Name: "BooleanValueOf", Core: true, JS: []kbuild.Binding{{Holder: "Boolean.prototype", Name: "valueOf"}},
		Build: func(b *kbuild.B) { b.AnswerKind(value.KindBool, thisBoolean(b, "valueOf")) }})
	kbuild.Register(kbuild.Def{Name: "ObjectIs", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "is"}}, Build: objectIs})
}

const (
	msPerDay = 86400000
	// dayBias is days a time value's day number is moved up by to divide unsigned: a time value
	// is at most 10^8 days from the epoch.
	dayBias = 200000000
)

// dateGet is getTime and valueOf (the time value) and the UTC getters: the field of the proleptic
// Gregorian date and time of the time value, NaN for an invalid date. A receiver that is no Date is
// a TypeError.
func dateGet(b *kbuild.B, method string, field dateField) {
	p := b.Recv()
	cell := b.Var(b.Const(0))
	b.If(isObjectKind(b, p.Kind), func() {
		c := b.Load32(b.And(p.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(c), b.Eq(b.Load8(c, 0), b.Const(uint64(value.TagDate)))), func() { cell.Set(c) })
	})
	b.If(b.Zero(cell.Get()), func() {
		if field == dateTime {
			b.Raise("TypeError", "Date.prototype.getTime called on a non-Date")
		}
		b.Raise("TypeError", method+" called on a non-Date")
	})
	t := b.Load64(cell.Get(), cellBody+value.DateValueOff)
	b.If(jsIsNaN(b, t), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	if field == dateTime {
		jsAnswerNumber(b, t)
		return
	}
	u := b.Add(b.F2I(t), b.Const(msPerDay*dayBias))
	days := b.Sub(b.DivU(u, b.Const(msPerDay)), b.Const(dayBias))
	ms := b.RemU(u, b.Const(msPerDay))
	answer := func(x kbuild.V) { jsAnswerNumber(b, b.I2F(x)) }
	switch field {
	case dateHours:
		answer(b.DivU(ms, b.Const(3600000)))
		return
	case dateMinutes:
		answer(b.RemU(b.DivU(ms, b.Const(60000)), b.Const(60)))
		return
	case dateSeconds:
		answer(b.RemU(b.DivU(ms, b.Const(1000)), b.Const(60)))
		return
	case dateMillis:
		answer(b.RemU(ms, b.Const(1000)))
		return
	case dateDay:
		answer(b.RemU(b.Add(days, b.Const(4+7*dayBias)), b.Const(7)))
		return
	}
	y, m, d := civilFromDays(b, days)
	switch field {
	case dateYear:
		answer(y)
	case dateMonth:
		answer(b.Sub(m, b.Const(1)))
	default:
		answer(d)
	}
}

// civilFromDays is the year, month (1 to 12) and day of the month of day number days since the
// epoch (a signed word), by eras of 400 years from March 1st of year 0.
func civilFromDays(b *kbuild.B, days kbuild.V) (kbuild.V, kbuild.V, kbuild.V) {
	const eraDays, eraBias = 146097, 1000
	z := b.Add(days, b.Const(719468))
	era := b.Sub(b.DivU(b.Add(z, b.Const(eraDays*eraBias)), b.Const(eraDays)), b.Const(eraBias))
	doe := b.Sub(z, b.Mul(era, b.Const(eraDays)))
	yoe := b.DivU(b.Sub(b.Add(b.Sub(doe, b.DivU(doe, b.Const(1460))), b.DivU(doe, b.Const(36524))), b.DivU(doe, b.Const(eraDays-1))), b.Const(365))
	doy := b.Sub(doe, b.Sub(b.Add(b.Mul(yoe, b.Const(365)), b.ShrU(yoe, 2)), b.DivU(yoe, b.Const(100))))
	mp := b.DivU(b.Add(b.Mul(doy, b.Const(5)), b.Const(2)), b.Const(153))
	d := b.Add(b.Sub(doy, b.DivU(b.Add(b.Mul(mp, b.Const(153)), b.Const(2)), b.Const(5))), b.Const(1))
	m := b.Var(b.Add(mp, b.Const(3)))
	b.If(b.GeU(mp, b.Const(10)), func() { m.Set(b.Sub(mp, b.Const(9))) })
	y := b.Var(b.Add(yoe, b.Mul(era, b.Const(400))))
	b.If(b.LeU(m.Get(), b.Const(2)), func() { y.Set(b.Add(y.Get(), b.Const(1))) })
	return y.Get(), m.Get(), d
}

// thisBoolean is this Boolean, or a Boolean object's [[BooleanData]], as 0 or 1; anything else is a
// TypeError naming method.
func thisBoolean(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	v := b.Var(b.Const(2))
	b.If(b.Eq(p.Kind, b.Const(value.KindBool)), func() { v.Set(p.Payload) })
	b.If(isObjectKind(b, p.Kind), func() {
		box := b.Load32(b.And(p.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(box), b.Eq(b.Load8(box, 0), b.Const(uint64(value.TagPrimitive)))), func() {
			b.If(b.Eq(b.Load64(box, cellBody), b.Const(value.KindBool)), func() { v.Set(b.Load64(box, cellBody+8)) })
		})
	})
	b.If(b.Eq(v.Get(), b.Const(2)), func() { b.Raise("TypeError", "Boolean.prototype."+method+" is not generic") })
	r := b.Var(b.Const(0))
	b.If(b.NonZero(v.Get()), func() { r.Set(b.Const(1)) })
	return r.Get()
}

// booleanToString is "true" or "false", a new string.
func booleanToString(b *kbuild.B) {
	v := thisBoolean(b, "toString")
	n := b.Var(b.Const(5))
	word := b.Var(b.Const(uint64('f') | uint64('a')<<8 | uint64('l')<<16 | uint64('s')<<24 | uint64('e')<<32))
	b.If(b.NonZero(v), func() {
		n.Set(b.Const(4))
		word.Set(b.Const(uint64('t') | uint64('r')<<8 | uint64('u')<<16 | uint64('e')<<24))
	})
	d := allocStr(b, n.Get(), b.Eq(b.Const(0), b.Const(0)))
	b.Store64(d, strBytes, word.Get())
	b.AnswerKind(value.KindString, d)
}

// objectIs is Object.is, SameValue: strings by their units, BigInts by their values, Numbers by
// their bits but for NaN, which is any NaN, anything else by kind and payload.
func objectIs(b *kbuild.B) {
	no := func() { answerBool(b, b.Const(0)) }
	yes := func() { answerBool(b, b.Const(1)) }
	arg := func(i int) (*kbuild.Var, *kbuild.Var) {
		k, p := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
		b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
			a := b.Arg(i)
			k.Set(a.Kind)
			p.Set(a.Payload)
			b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() {
				k.Set(b.Const(value.KindNumber))
				p.Set(b.I2F(b.Sar(b.Shl(a.Payload, 32), 32)))
			})
		})
		return k, p
	}
	xk, xp := arg(0)
	yk, yp := arg(1)
	b.If(b.Ne(xk.Get(), yk.Get()), no)
	b.If(b.Eq(xk.Get(), b.Const(value.KindNumber)), func() {
		b.If(b.And2(jsIsNaN(b, xp.Get()), jsIsNaN(b, yp.Get())), yes)
	})
	b.If(b.Eq(xp.Get(), yp.Get()), yes)
	b.If(b.Eq(xk.Get(), b.Const(value.KindString)), func() {
		x := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
		y := jsStrCell(b, b.Arg(1), func() { b.JSCoerceArg(b.Const(1), coreout.CoerceString) })
		n := b.Load32(x, cellBody)
		b.If(b.Ne(n, b.Load32(y, cellBody)), no)
		b.If(bytesEq(b, b.Add(x, b.Const(strBytes)), b.Add(y, b.Const(strBytes)), n), yes)
	})
	b.If(b.Eq(xk.Get(), b.Const(value.KindBigInt)), func() {
		x, y := b.And(xp.Get(), b.Const(0xffffffff)), b.And(yp.Get(), b.Const(0xffffffff))
		n := b.Load32(x, cellBody+value.BigLenOff)
		b.If(b.Ne(b.Load32(x, cellBody+value.BigSignOff), b.Load32(y, cellBody+value.BigSignOff)), no)
		b.If(b.Ne(n, b.Load32(y, cellBody+value.BigLenOff)), no)
		b.If(bytesEq(b, b.Add(x, b.Const(cellBody+value.BigBytesOff)), b.Add(y, b.Const(cellBody+value.BigBytesOff)), n), yes)
	})
	no()
}
