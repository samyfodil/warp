package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "DateUTC", Core: true, JS: []kbuild.Binding{{Holder: "Date", Name: "UTC"}}, Build: dateUTC})
	kbuild.Register(kbuild.Def{Name: "DateSetTime", Core: true, JS: []kbuild.Binding{{Holder: "Date.prototype", Name: "setTime"}}, Build: dateSetTime})
	for _, d := range []struct {
		name, fn string
		time     bool
		start    int
		which    uint64
	}{
		{"DateSetUTCMilliseconds", "setUTCMilliseconds", true, 3, coreout.WholeDateSetUTCMilliseconds},
		{"DateSetUTCSeconds", "setUTCSeconds", true, 2, coreout.WholeDateSetUTCSeconds},
		{"DateSetUTCMinutes", "setUTCMinutes", true, 1, coreout.WholeDateSetUTCMinutes},
		{"DateSetUTCHours", "setUTCHours", true, 0, coreout.WholeDateSetUTCHours},
		{"DateSetUTCDate", "setUTCDate", false, 2, coreout.WholeDateSetUTCDate},
		{"DateSetUTCMonth", "setUTCMonth", false, 1, coreout.WholeDateSetUTCMonth},
		{"DateSetUTCFullYear", "setUTCFullYear", false, 0, coreout.WholeDateSetUTCFullYear},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "Date.prototype", Name: d.fn}},
			Build: func(b *kbuild.B) { dateSetUTC(b, "Date.prototype."+d.fn, d.time, d.start, d.which) }})
	}
	kbuild.Register(kbuild.Def{Name: "DateToISOString", Core: true, JS: []kbuild.Binding{{Holder: "Date.prototype", Name: "toISOString"}}, Build: dateToISOString})
	kbuild.Register(kbuild.Def{Name: "DateToUTCString", Core: true, JS: []kbuild.Binding{{Holder: "Date.prototype", Name: "toUTCString"}}, Build: dateToUTCString})
}

func fbits(f float64) uint64 { return math.Float64bits(f) }

// thisDateCell is the Date cell of this; anything else is a TypeError naming method.
func thisDateCell(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	cell := b.Var(b.Const(0))
	b.If(isObjectKind(b, p.Kind), func() {
		c := b.Load32(b.And(p.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(c), b.Eq(b.Load8(c, 0), b.Const(uint64(value.TagDate)))), func() { cell.Set(c) })
	})
	b.If(b.Zero(cell.Get()), func() { b.Raise("TypeError", method+" called on a non-Date") })
	return cell.Get()
}

// dateNumArg is ToNumber of argument i, which the call has: a Number, an int, undefined, null or a
// Boolean converts with no code run; anything else is all of builtin which in Go, whose conversion
// may run code that changes the Date after the time value the builtin read first.
func dateNumArg(b *kbuild.B, i int, which uint64) kbuild.V {
	a := b.Arg(i)
	k := a.Kind
	r := b.Var(a.Payload)
	b.If(b.Eq(k, b.Const(value.KindSmi)), func() { r.Set(b.I2F(b.Sar(b.Shl(a.Payload, 32), 32))) })
	b.If(b.Eq(k, b.Const(value.KindBool)), func() { r.Set(b.I2F(a.Payload)) })
	b.If(b.Eq(k, b.Const(value.KindNull)), func() { r.Set(b.Const(0)) })
	b.If(b.Eq(k, b.Const(value.KindUndefined)), func() { r.Set(b.Const(jsNaN)) })
	is := func(kind uint64) kbuild.C { return b.Eq(k, b.Const(kind)) }
	b.If(b.NotC(b.Or2(is(value.KindNumber), is(value.KindSmi), is(value.KindBool), is(value.KindNull), is(value.KindUndefined))), func() {
		whole(b, which)
	})
	return r.Get()
}

// dateArgOr is dateNumArg of argument i, or dflt when the call has no argument i.
func dateArgOr(b *kbuild.B, i int, which uint64, dflt kbuild.V) kbuild.V {
	r := b.Var(dflt)
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() { r.Set(dateNumArg(b, i, which)) })
	return r.Get()
}

func fFinite(b *kbuild.B, x kbuild.V) kbuild.C {
	return b.LtU(b.And(x, b.Const(jsMagMask)), b.Const(jsInf))
}

// dateMakeTime is MakeTime: the fields' integer parts as milliseconds, each product and sum rounded
// as the spec's operators are; NaN for a field that is not finite.
func dateMakeTime(b *kbuild.B, h, m, s, ms kbuild.V) kbuild.V {
	r := b.Var(b.Const(jsNaN))
	b.If(b.And2(fFinite(b, h), fFinite(b, m), fFinite(b, s), fFinite(b, ms)), func() {
		tr := func(x kbuild.V) kbuild.V { return jsIntegral(b, x, jsTrunc) }
		t := b.FAdd(b.FMul(tr(h), b.Const(fbits(3600000))), b.FMul(tr(m), b.Const(fbits(60000))))
		t = b.FAdd(b.FAdd(t, b.FMul(tr(s), b.Const(fbits(1000)))), tr(ms))
		r.Set(t)
	})
	return r.Get()
}

// dateMakeDay is MakeDay as V8 computes it (the Go body's makeDay): NaN for a year past ±1,000,000
// or a month past ±10,000,000 before either is truncated, or a date that is not finite; the days
// before the year counted from 399,999 years before year 0, each quotient truncated.
func dateMakeDay(b *kbuild.B, y, m, dt kbuild.V) kbuild.V {
	r := b.Var(b.Const(jsNaN))
	in := func(x kbuild.V, lim float64) kbuild.C {
		return b.And2(b.FGe(x, b.Const(fbits(-lim))), b.FLe(x, b.Const(fbits(lim))))
	}
	b.If(b.And2(in(y, 1e6), in(m, 1e7), fFinite(b, dt)), func() {
		// Words biased up by multiples of 12 and of 400 that keep them unsigned.
		const mBias, yBias = 12 * 1000000, 400 * 10000
		mb := b.Add(b.F2I(m), b.Const(mBias))
		mn := b.RemU(mb, b.Const(12))
		yr := b.Add(b.F2I(y), b.Sub(b.DivU(mb, b.Const(12)), b.Const(mBias/12)))
		const delta = 399999
		const base = 365*(1970+delta) + (1970+delta)/4 - (1970+delta)/100 + (1970+delta)/400
		yd := b.Add(yr, b.Const(delta))
		quot := func(n uint64) kbuild.V {
			q := b.Var(b.DivU(yd, b.Const(n)))
			b.If(b.Lt(yd, b.Const(0)), func() { q.Set(b.Sub(b.Const(0), b.DivU(b.Sub(b.Const(0), yd), b.Const(n)))) })
			return q.Get()
		}
		d := b.Add(b.Sub(b.Add(b.Mul(yd, b.Const(365)), quot(4)), quot(100)), quot(400))
		days := b.Var(b.Sub(d, b.Const(base+1)))
		for i, n := range []uint64{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334} {
			if i > 0 {
				b.If(b.Eq(mn, b.Const(uint64(i))), func() { days.Set(b.Add(days.Get(), b.Const(n))) })
			}
		}
		yb := b.Add(yr, b.Const(yBias))
		leap := b.And2(b.Zero(b.RemU(yb, b.Const(4))), b.Or2(b.NonZero(b.RemU(yb, b.Const(100))), b.Zero(b.RemU(yb, b.Const(400)))))
		b.If(b.And2(b.GeU(mn, b.Const(2)), leap), func() { days.Set(b.Add(days.Get(), b.Const(1))) })
		r.Set(b.FAdd(b.I2F(days.Get()), jsIntegral(b, dt, jsTrunc)))
	})
	return r.Get()
}

// dateMakeDate is MakeDate: day days and t milliseconds, the product rounded before the sum.
func dateMakeDate(b *kbuild.B, day, t kbuild.V) kbuild.V {
	return b.FAdd(b.FMul(day, b.Const(fbits(msPerDay))), t)
}

// dateTimeClip is TimeClip: NaN past 8.64e15 milliseconds either side of the epoch, else the integer
// part, -0 as +0.
func dateTimeClip(b *kbuild.B, t kbuild.V) kbuild.V {
	r := b.Var(b.Const(jsNaN))
	b.If(b.LeU(b.And(t, b.Const(jsMagMask)), b.Const(fbits(8.64e15))), func() {
		r.Set(b.FAdd(jsIntegral(b, t, jsTrunc), b.Const(0)))
	})
	return r.Get()
}

// dateSplit is the day number of the time value t, a valid one, and the milliseconds into that day.
func dateSplit(b *kbuild.B, t kbuild.V) (days, ms kbuild.V) {
	u := b.Add(b.F2I(t), b.Const(msPerDay*dayBias))
	return b.Sub(b.DivU(u, b.Const(msPerDay)), b.Const(dayBias)), b.RemU(u, b.Const(msPerDay))
}

// dateUTC is Date.UTC(year, month, date, hours, minutes, seconds, ms): the time value of those UTC
// fields, a year 0 to 99 in the 1900s. The year is converted whether or not it is there, the others
// only when they are, as the spec does.
func dateUTC(b *kbuild.B) {
	which := uint64(coreout.WholeDateUTC)
	wholeAnswer(b)
	f := [7]kbuild.V{dateArgOr(b, 0, which, b.Const(jsNaN))}
	for i, dflt := range []float64{0, 1, 0, 0, 0, 0} {
		f[i+1] = dateArgOr(b, i+1, which, b.Const(fbits(dflt)))
	}
	yr := b.Var(f[0])
	b.If(b.NotC(jsIsNaN(b, f[0])), func() {
		yi := jsIntegral(b, f[0], jsTrunc)
		b.If(b.And2(b.FGe(yi, b.Const(0)), b.FLe(yi, b.Const(fbits(99)))), func() { yr.Set(b.FAdd(b.Const(fbits(1900)), yi)) })
	})
	day := dateMakeDay(b, yr.Get(), f[1], f[2])
	jsAnswerNumber(b, dateTimeClip(b, dateMakeDate(b, day, dateMakeTime(b, f[3], f[4], f[5], f[6]))))
}

// dateSetTime is setTime(time): the Date's time value TimeClip of time.
func dateSetTime(b *kbuild.B) {
	which := uint64(coreout.WholeDateSetTime)
	wholeAnswer(b)
	cell := thisDateCell(b, "Date.prototype.setTime")
	t := dateTimeClip(b, dateArgOr(b, 0, which, b.Const(jsNaN)))
	b.Store64(cell, cellBody+value.DateValueOff, t)
	jsAnswerNumber(b, t)
}

// dateSetUTC is setUTCHours, setUTCMinutes, setUTCSeconds and setUTCMilliseconds (time, the fields
// from start of hours, minutes, seconds, milliseconds) and setUTCFullYear, setUTCMonth and setUTCDate
// (of year, month, date): the field at start is converted whether or not it is there, the next ones
// only when they are, and the others are the time value's, read before them. An invalid time value
// stays NaN, but setUTCFullYear's starts from +0.
func dateSetUTC(b *kbuild.B, method string, time bool, start int, which uint64) {
	wholeAnswer(b)
	cell := thisDateCell(b, method)
	t := b.Load64(cell, cellBody+value.DateValueOff)
	nan := jsIsNaN(b, t)
	base := b.Var(t)
	if !time {
		b.If(nan, func() { base.Set(b.Const(0)) })
	}
	days, ms := dateSplit(b, base.Get())
	n := 3
	if time {
		n = 4
	}
	fields := make([]*kbuild.Var, n)
	if time {
		for i, x := range []kbuild.V{
			b.DivU(ms, b.Const(3600000)), b.RemU(b.DivU(ms, b.Const(60000)), b.Const(60)),
			b.RemU(b.DivU(ms, b.Const(1000)), b.Const(60)), b.RemU(ms, b.Const(1000)),
		} {
			fields[i] = b.Var(b.I2F(x))
		}
	} else {
		y, m, d := civilFromDays(b, days)
		for i, x := range []kbuild.V{y, b.Sub(m, b.Const(1)), d} {
			fields[i] = b.Var(b.I2F(x))
		}
	}
	for i := start; i < n; i++ {
		if i == start {
			fields[i].Set(dateArgOr(b, 0, which, b.Const(jsNaN)))
			continue
		}
		idx := i - start
		b.If(b.GtU(b.Argc(), b.Const(uint64(idx))), func() { fields[i].Set(dateNumArg(b, idx, which)) })
	}
	if time || start != 0 {
		b.If(jsIsNaN(b, t), func() { jsAnswerNumber(b, b.Const(jsNaN)) })
	}
	var wall kbuild.V
	if time {
		wall = dateMakeDate(b, b.I2F(days), dateMakeTime(b, fields[0].Get(), fields[1].Get(), fields[2].Get(), fields[3].Get()))
	} else {
		wall = dateMakeDate(b, dateMakeDay(b, fields[0].Get(), fields[1].Get(), fields[2].Get()), b.I2F(ms))
	}
	nt := dateTimeClip(b, wall)
	b.Store64(cell, cellBody+value.DateValueOff, nt)
	jsAnswerNumber(b, nt)
}

// dateDigits writes x, a word below 10^n, as n decimal digits at at.
func dateDigits(b *kbuild.B, at kbuild.V, off int32, x kbuild.V, n int) {
	p := uint64(1)
	for range n - 1 {
		p *= 10
	}
	for k := range n {
		b.Store8(at, off+int32(k), b.Add(b.RemU(b.DivU(x, b.Const(p)), b.Const(10)), b.Const('0')))
		p /= 10
	}
}

// dateFields is the year, month (1 to 12), day, hours, minutes, seconds and milliseconds of the
// valid time value t.
func dateFields(b *kbuild.B, t kbuild.V) (days kbuild.V, f [7]kbuild.V) {
	days, ms := dateSplit(b, t)
	y, m, d := civilFromDays(b, days)
	return days, [7]kbuild.V{y, m, d, b.DivU(ms, b.Const(3600000)), b.RemU(b.DivU(ms, b.Const(60000)), b.Const(60)),
		b.RemU(b.DivU(ms, b.Const(1000)), b.Const(60)), b.RemU(ms, b.Const(1000))}
}

// dateToISOString is toISOString(): YYYY-MM-DDTHH:mm:ss.sssZ, a year before 0 or after 9999 as six
// digits with its sign. An invalid date is a RangeError.
func dateToISOString(b *kbuild.B) {
	cell := thisDateCell(b, "Date.prototype.toISOString")
	t := b.Load64(cell, cellBody+value.DateValueOff)
	b.If(jsIsNaN(b, t), func() { b.Raise("RangeError", "Invalid time value") })
	_, f := dateFields(b, t)
	y := f[0]
	ext := b.Or2(b.Lt(y, b.Const(0)), b.Gt(y, b.Const(9999)))
	n := b.Var(b.Const(24))
	b.If(ext, func() { n.Set(b.Const(27)) })
	d := allocStr(b, n.Get(), b.Eq(b.Const(0), b.Const(0)))
	at := b.Var(b.Add(d, b.Const(strBytes)))
	b.IfElse(ext, func() {
		sign := b.Var(b.Const('+'))
		mag := b.Var(y)
		b.If(b.Lt(y, b.Const(0)), func() {
			sign.Set(b.Const('-'))
			mag.Set(b.Sub(b.Const(0), y))
		})
		b.Store8(at.Get(), 0, sign.Get())
		dateDigits(b, at.Get(), 1, mag.Get(), 6)
		at.Set(b.Add(at.Get(), b.Const(7)))
	}, func() {
		dateDigits(b, at.Get(), 0, y, 4)
		at.Set(b.Add(at.Get(), b.Const(4)))
	})
	p := at.Get()
	for i, c := range []struct {
		sep byte
		off int32
		n   int
	}{{'-', 0, 2}, {'-', 3, 2}, {'T', 6, 2}, {':', 9, 2}, {':', 12, 2}, {'.', 15, 3}} {
		b.Store8(p, c.off, b.Const(uint64(c.sep)))
		dateDigits(b, p, c.off+1, f[i+1], c.n)
	}
	b.Store8(p, 19, b.Const('Z'))
	b.AnswerKind(value.KindString, d)
}

// dateName3 writes the three letters of name i of names, packed, at at.
func dateName3(b *kbuild.B, at kbuild.V, off int32, i kbuild.V, names string) {
	w := b.Var(b.Const(0))
	for k := 0; k+3 <= len(names); k += 3 {
		b.If(b.Eq(i, b.Const(uint64(k/3))), func() {
			w.Set(b.Const(uint64(names[k]) | uint64(names[k+1])<<8 | uint64(names[k+2])<<16))
		})
	}
	for k := range 3 {
		b.Store8(at, off+int32(k), b.ShrU(w.Get(), uint8(8*k)))
	}
}

// dateToUTCString is toUTCString() (and toGMTString, the same function): "Www, DD Mmm YYYY HH:mm:ss
// GMT", the year at least four digits and its sign when negative; an invalid date "Invalid Date".
func dateToUTCString(b *kbuild.B) {
	cell := thisDateCell(b, "toUTCString")
	t := b.Load64(cell, cellBody+value.DateValueOff)
	b.If(jsIsNaN(b, t), func() { answerLiteral(b, "Invalid Date") })
	days, f := dateFields(b, t)
	y := f[0]
	neg := b.Lt(y, b.Const(0))
	mag := b.Var(y)
	sign := b.Var(b.Const(0))
	b.If(neg, func() {
		mag.Set(b.Sub(b.Const(0), y))
		sign.Set(b.Const(1))
	})
	nd := b.Var(b.Const(4))
	b.If(b.GeU(mag.Get(), b.Const(10000)), func() { nd.Set(b.Const(5)) })
	b.If(b.GeU(mag.Get(), b.Const(100000)), func() { nd.Set(b.Const(6)) })
	d := allocStr(b, b.Add(b.Const(25), b.Add(sign.Get(), nd.Get())), b.Eq(b.Const(0), b.Const(0)))
	p := b.Add(d, b.Const(strBytes))
	dateName3(b, p, 0, b.RemU(b.Add(days, b.Const(4+7*dayBias)), b.Const(7)), "SunMonTueWedThuFriSat")
	b.Store8(p, 3, b.Const(','))
	b.Store8(p, 4, b.Const(' '))
	dateDigits(b, p, 5, f[2], 2)
	b.Store8(p, 7, b.Const(' '))
	dateName3(b, p, 8, b.Sub(f[1], b.Const(1)), "JanFebMarAprMayJunJulAugSepOctNovDec")
	b.Store8(p, 11, b.Const(' '))
	b.Store8(p, 12, b.Const('-'))
	q := b.Add(p, b.Add(b.Const(12), sign.Get()))
	for _, k := range []int{4, 5, 6} {
		b.If(b.Eq(nd.Get(), b.Const(uint64(k))), func() { dateDigits(b, q, 0, mag.Get(), k) })
	}
	r := b.Add(q, nd.Get())
	b.Store8(r, 0, b.Const(' '))
	dateDigits(b, r, 1, f[3], 2)
	b.Store8(r, 3, b.Const(':'))
	dateDigits(b, r, 4, f[4], 2)
	b.Store8(r, 6, b.Const(':'))
	dateDigits(b, r, 7, f[5], 2)
	for k, c := range " GMT" {
		b.Store8(r, int32(9+k), b.Const(uint64(c)))
	}
	b.AnswerKind(value.KindString, d)
}
