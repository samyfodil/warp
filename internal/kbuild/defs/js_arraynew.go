package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ArrayToReversed", Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: "toReversed"}}, Build: arrayToReversed})
	kbuild.Register(kbuild.Def{Name: "ArrayWith", Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: "with"}}, Build: arrayWith})
	kbuild.Register(kbuild.Def{Name: "ArrayCopyWithin", Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: "copyWithin"}}, Build: arrayCopyWithin})
	kbuild.Register(kbuild.Def{Name: "ArrayToSpliced", Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: "toSpliced"}}, Build: arrayToSpliced})
}

const wholeAsked = 1

// wholeAnswer answers what CallWhole answered, on the run after it.
func wholeAnswer(b *kbuild.B) {
	b.If(b.Eq(b.Resume(), b.Const(wholeAsked)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
}

// arrWhole asks Go for all of builtin which over the call (coreout.CallWhole).
func whole(b *kbuild.B, which uint64) {
	b.Callback(coreout.CallWhole, b.Const(wholeAsked), b.Const(0), arrUndefined(b), kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(which)})
}

// arrDenseCopy is the receiver as the elements cell of a dense array that holds a plain value at
// each of its indexes, and its length; anything else is all of builtin which in Go.
func arrDenseCopy(b *kbuild.B, which uint64) (*arrView, kbuild.V) {
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { whole(b, which) })
	v := newArrView(b, this.Payload)
	n := b.Var(b.Const(0))
	ok := b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		n.Set(b.Load32(e, cellBody+value.ElemLengthOff))
		b.If(b.And2(b.LeU(n.Get(), b.Const(value.MaxDenseElems)), b.LeU(n.Get(), b.Load32(e, cellBody+value.ElemCapOff))), func() {
			ok.Set(arrPlainRange(b, v, b.Const(0), n.Get()))
		})
	})
	b.If(b.Zero(ok.Get()), func() { whole(b, which) })
	return v, n.Get()
}

// arrNewAnswer answers the new array of elements cell d, its format the generic one when notNum.
func arrNewAnswer(b *kbuild.B, d, notNum kbuild.V) {
	b.If(b.NonZero(notNum), func() { b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley))) })
	b.AnswerKind(value.KindObject, b.Sub(d, b.Const(exoObjTotal)))
}

// arrayToReversed is toReversed(): a new array of a dense array's elements in reverse order. Any other
// receiver is the Go builtin's.
func arrayToReversed(b *kbuild.B) {
	wholeAnswer(b)
	v, n := arrDenseCopy(b, coreout.WholeArrayToReversed)
	b.Poll()
	d := newArrayFmt(b, n, value.ElemFmtPacked)
	notNum := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		notNum.Set(b.Or(notNum.Get(), arrCopyOut(b, v.elems.Get(), v.fmt, b.Sub(b.Sub(n, i.Get()), b.Const(1)), d, i.Get())))
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	arrNewAnswer(b, d, notNum.Get())
}

// arrayWith is with(index, value): a new array of a dense array's elements but the value at the
// index ToIntegerOrInfinity makes of the first argument, counted from the end when negative. An index
// that would run code to convert, an index past either end (a RangeError naming the argument as it
// was given) and any other receiver are the Go builtin's.
func arrayWith(b *kbuild.B) {
	wholeAnswer(b)
	b.If(b.NonZero(b.Argc()), func() {
		k := b.Arg(0).Kind
		b.If(b.NotC(b.Or2(b.Or2(b.Eq(k, b.Const(value.KindUndefined)), b.Eq(k, b.Const(value.KindNumber))), b.Eq(k, b.Const(value.KindSmi)))), func() {
			whole(b, coreout.WholeArrayWith)
		})
	})
	v, n := arrDenseCopy(b, coreout.WholeArrayWith)
	k := b.Var(jsIntArg(b, 0, b.Const(0)))
	b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(b.Add(k.Get(), n)) })
	b.If(b.Or2(b.Lt(k.Get(), b.Const(0)), b.Ge(k.Get(), n)), func() { whole(b, coreout.WholeArrayWith) })
	kind, pay := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		a := b.Arg(1)
		kind.Set(a.Kind)
		pay.Set(a.Payload)
		b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() {
			kind.Set(b.Const(value.KindNumber))
			pay.Set(b.I2F(b.Sar(b.Shl(a.Payload, 32), 32)))
		})
	})
	b.Poll()
	d := newArrayFmt(b, n, value.ElemFmtPacked)
	notNum := b.Var(b.Const(0))
	b.If(b.Ne(kind.Get(), b.Const(value.KindNumber)), func() { notNum.Set(b.Const(1)) })
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.IfElse(b.Eq(i.Get(), k.Get()), func() {
			slot := b.Add(d, b.Shl(i.Get(), 4))
			b.Store64(slot, elemCellBase, kind.Get())
			b.Store64(slot, elemCellBase+8, pay.Get())
		}, func() {
			notNum.Set(b.Or(notNum.Get(), arrCopyOut(b, v.elems.Get(), v.fmt, i.Get(), d, i.Get())))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	arrNewAnswer(b, d, notNum.Get())
}

// arrPlainArgs is whether the first n arguments are each a Number or undefined (none that
// converting could run code for, or need converting before the length is read).
func arrPlainArgs(b *kbuild.B, n int) kbuild.C {
	ok := b.Var(b.Const(1))
	for i := range n {
		b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
			k := b.Arg(i).Kind
			b.If(b.NotC(b.Or2(b.Eq(k, b.Const(value.KindUndefined)), b.Eq(k, b.Const(value.KindNumber)))), func() { ok.Set(b.Const(0)) })
		})
	}
	return b.NonZero(ok.Get())
}

// arrayCopyWithin is copyWithin(target, start, end): the elements of the range [start, end) of a
// dense array of plain elements moved in place to target on, as many as fit, back to front when
// the ranges overlap that way. Arguments that are no Numbers and any other receiver are the Go
// builtin's; a frozen array's elements are no plain ones.
func arrayCopyWithin(b *kbuild.B) {
	wholeAnswer(b)
	b.If(b.NotC(arrPlainArgs(b, 3)), func() { whole(b, coreout.WholeArrayCopyWithin) })
	v, n := arrDenseCopy(b, coreout.WholeArrayCopyWithin)
	to := arrFromArg(b, 0, n, b.Const(0))
	from := arrFromArg(b, 1, n, b.Const(0))
	final := arrFromArg(b, 2, n, n)
	count := b.Var(b.Const(0))
	b.If(b.Lt(from, final), func() { count.Set(mins(b, b.Sub(final, from), b.Sub(n, to))) })
	first := pollFrom(b, count.Get())
	back := b.Var(b.Const(0))
	b.If(b.And2(b.Lt(from, to), b.Lt(to, b.Add(from, count.Get()))), func() { back.Set(b.Const(1)) })
	step := b.Var(first)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(step.Get(), count.Get()), l.Break)
		pollEvery(b, step.Get(), first)
		i := b.Var(step.Get())
		b.If(b.NonZero(back.Get()), func() { i.Set(b.Sub(b.Sub(count.Get(), step.Get()), b.Const(1))) })
		arrCopySlot(b, v, b.Add(from, i.Get()), b.Add(to, i.Get()))
		step.Set(b.Add(step.Get(), b.Const(1)))
	})
	r := b.Recv()
	b.Answer(r.Kind, r.Payload)
}

// arrayToSpliced is toSpliced(start, skipCount, ...items): a new array of a dense array's elements
// with skipCount of them from start on (all of them when skipCount is not given) replaced by the
// items. Arguments that are no Numbers, a result past the dense limit and any other receiver are
// the Go builtin's.
func arrayToSpliced(b *kbuild.B) {
	wholeAnswer(b)
	b.If(b.NotC(arrPlainArgs(b, 2)), func() { whole(b, coreout.WholeArrayToSpliced) })
	v, n := arrDenseCopy(b, coreout.WholeArrayToSpliced)
	start := arrFromArg(b, 0, n, b.Const(0))
	skip := b.Var(b.Const(0))
	items := b.Var(b.Const(0))
	b.If(b.Eq(b.Argc(), b.Const(1)), func() { skip.Set(b.Sub(n, start)) })
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		skip.Set(mins(b, maxs(b, jsIntArg(b, 1, b.Const(0)), b.Const(0)), b.Sub(n, start)))
		items.Set(b.Sub(b.Argc(), b.Const(2)))
	})
	m := b.Sub(b.Add(n, items.Get()), skip.Get())
	b.If(b.GtU(m, b.Const(value.MaxDenseElems)), func() { whole(b, coreout.WholeArrayToSpliced) })
	b.Poll()
	d := newArrayFmt(b, m, value.ElemFmtPacked)
	notNum := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), start), l.Break)
		notNum.Set(b.Or(notNum.Get(), arrCopyOut(b, v.elems.Get(), v.fmt, i.Get(), d, i.Get())))
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), items.Get()), l.Break)
		a := b.ArgAt(b.Add(j.Get(), b.Const(2)))
		kind, pay := b.Var(a.Kind), b.Var(a.Payload)
		b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() {
			kind.Set(b.Const(value.KindNumber))
			pay.Set(b.I2F(b.Sar(b.Shl(a.Payload, 32), 32)))
		})
		b.If(b.Ne(kind.Get(), b.Const(value.KindNumber)), func() { notNum.Set(b.Const(1)) })
		slot := b.Add(d, b.Shl(b.Add(start, j.Get()), 4))
		b.Store64(slot, elemCellBase, kind.Get())
		b.Store64(slot, elemCellBase+8, pay.Get())
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	at := b.Var(b.Add(start, skip.Get()))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at.Get(), n), l.Break)
		notNum.Set(b.Or(notNum.Get(), arrCopyOut(b, v.elems.Get(), v.fmt, at.Get(), d, b.Sub(b.Add(at.Get(), items.Get()), skip.Get()))))
		at.Set(b.Add(at.Get(), b.Const(1)))
		b.Poll()
	})
	arrNewAnswer(b, d, notNum.Get())
}
