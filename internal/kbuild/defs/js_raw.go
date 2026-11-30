package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "StringRaw", Core: true, JS: []kbuild.Binding{{Holder: "String", Name: "raw"}}, Build: stringRaw})
}

// The states String.raw resumes at: the template made an object, its strings collected in one call
// (or not), its length read, then the number of segments collected plus rawCollected.
const (
	rawOpened    = 1
	rawBatched   = 2
	rawLengthed  = 3
	rawCollected = 4
)

// stringRaw is String.raw(template, ...substitutions). Go makes the template an object and reads its
// raw property (CallRawObject). When the substitutions are all primitives, nothing between the reads
// of the raw strings can be seen, and an Array of strings is collected in one call (CallRawBatch), or
// read in place when its strings are all flat (the answer is the Array itself; a frozen one's
// elements are data descriptors, whose values the reads take).
// Any other raw object has its length read (CallRawLength) and each segment raw[i] converted to a
// string and collected (CallRawSegment), the substitution after it (argument i+1, when it exists and
// another segment follows) converted in between, so the conversions run in the order the
// specification has. Then the substitutions not yet converted are, in order, and a first pass over
// the strings sizes the answer and a second writes it, a lone high surrogate and a lone low one that
// meet joined. A RangeError past the longest string.
func stringRaw(b *kbuild.B) {
	undefined := kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
	st := b.Resume()
	b.If(b.Zero(st), func() {
		tk, tp := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
		b.If(b.NonZero(b.Argc()), func() {
			a := b.Arg(0)
			tk.Set(a.Kind)
			tp.Set(a.Payload)
		})
		b.Callback(coreout.CallRawObject, b.Const(rawOpened), b.Const(0), kbuild.Pair{Kind: tk.Get(), Payload: tp.Get()}, undefined)
	})
	first := kbuild.Pair{Kind: b.Load64(b.Const(0), int32(mem.HdrCoreCallY)), Payload: b.Load64(b.Const(0), int32(mem.HdrCoreCallY+8))}
	b.If(b.Eq(st, b.Const(rawOpened)), func() {
		raw := b.CallAnswer()
		plain := b.Var(b.Const(1))
		i := b.Var(b.Const(1))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), b.Argc()), l.Break)
			b.If(isObjectKind(b, b.ArgAt(i.Get()).Kind), func() {
				plain.Set(b.Const(0))
				l.Break()
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.If(b.NonZero(plain.Get()), func() { b.Callback(coreout.CallRawBatch, b.Const(rawBatched), b.Const(0), raw, undefined) })
		b.Callback(coreout.CallRawLength, b.Const(rawLengthed), b.Const(0), raw, undefined)
	})
	count, direct := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.Eq(st, b.Const(rawBatched)), func() {
		a := b.CallAnswer()
		b.If(b.Eq(a.Kind, b.Const(value.KindMissing)), func() {
			b.Callback(coreout.CallRawLength, b.Const(rawLengthed), b.Const(0), first, undefined)
		})
		elems := b.Load32(a.Payload, objCell)
		b.IfElse(b.Eq(a.Payload, first.Payload), func() {
			direct.Set(b.Const(1))
			count.Set(b.Load32(elems, cellBody+value.ElemLengthOff))
		}, func() {
			chunks := b.Load32(elems, cellBody+value.ElemLengthOff)
			last := elemPayload(b, a.Payload, b.Sub(chunks, b.Const(1)))
			count.Set(b.Add(b.Shl(b.Sub(chunks, b.Const(1)), 20), b.Load32(b.Load32(last, objCell), cellBody+value.ElemLengthOff)))
		})
	})
	segment := func(k, n kbuild.V) {
		b.Callback(coreout.CallRawSegment, b.Add(k, b.Const(rawCollected+1)), n, first,
			kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(k)})
	}
	b.If(b.Eq(st, b.Const(rawLengthed)), func() {
		n := b.F2I(b.CallAnswer().Payload)
		b.If(b.Zero(n), func() { answerEmptyString(b) })
		segment(b.Const(0), n)
	})
	b.If(b.GeU(st, b.Const(rawCollected)), func() {
		n, k := b.ResumeAux(), b.Sub(st, b.Const(rawCollected))
		count.Set(n)
		b.If(b.LtU(k, n), func() {
			b.If(b.LtU(k, b.Argc()), func() {
				jsStrCell(b, b.ArgAt(k), func() { b.JSCoerceArg(k, coreout.CoerceString) })
			})
			segment(k, n)
		})
	})
	n := count.Get()
	g := b.Var(b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Or2(b.GeU(g.Get(), n), b.GeU(g.Get(), b.Argc())), l.Break)
		jsStrCell(b, b.ArgAt(g.Get()), func() { b.JSCoerceArg(g.Get(), coreout.CoerceString) })
		g.Set(b.Add(g.Get(), b.Const(1)))
	})
	segs := b.CallAnswer().Payload
	seg := func(j kbuild.V) kbuild.V {
		s := b.Var(b.Const(0))
		b.IfElse(b.NonZero(direct.Get()), func() {
			slot := b.Add(b.Load32(segs, objCell), b.Shl(j, 4))
			s.Set(b.Load64(slot, elemCellBase+8))
			b.If(b.Eq(b.Load64(slot, elemCellBase), b.Const(value.KindElemDesc)), func() {
				s.Set(b.Load64(b.And(s.Get(), b.Const(0xffffffff)), cellBody+value.ElemDescValueOff+8))
			})
		}, func() {
			s.Set(elemPayload(b, elemPayload(b, segs, b.ShrU(j, 20)), b.And(j, b.Const(collectChunk-1))))
		})
		return s.Get()
	}
	hasGap := func(j kbuild.V) kbuild.C {
		return b.And2(b.LtU(b.Add(j, b.Const(1)), n), b.LtU(b.Add(j, b.Const(1)), b.Argc()))
	}
	total, ascii := b.Var(b.Const(0)), b.Var(b.Const(1))
	part := func(c kbuild.V) {
		total.Set(b.Add(total.Get(), b.Load32(c, cellBody)))
		b.If(b.NotC(asciiOf(b, c)), func() { ascii.Set(b.Const(0)) })
	}
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(j.Get(), n), l.Break)
		part(seg(j.Get()))
		b.If(hasGap(j.Get()), func() { part(jsStrAgain(b, b.ArgAt(b.Add(j.Get(), b.Const(1))))) })
		j.Set(b.Add(j.Get(), b.Const(1)))
		b.Poll()
	})
	b.If(b.GtU(total.Get(), b.Const(value.MaxStringLength)), func() {
		units := b.Var(b.Const(0))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			units.Set(b.Add(units.Get(), unitLen(b, seg(i.Get()))))
			b.If(hasGap(i.Get()), func() {
				units.Set(b.Add(units.Get(), unitLen(b, jsStrAgain(b, b.ArgAt(b.Add(i.Get(), b.Const(1)))))))
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.Poll()
		})
		b.If(b.GtU(units.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	d := allocStr(b, total.Get(), b.NonZero(ascii.Get()))
	b.If(b.Zero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiNo) })
	base := b.Add(d, b.Const(strBytes))
	p := b.Var(base)
	put := func(c kbuild.V) {
		p.Set(putSeam(b, base, p.Get(), b.Add(c, b.Const(strBytes)), b.Load32(c, cellBody)))
	}
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		put(seg(i.Get()))
		b.If(hasGap(i.Get()), func() { put(jsStrAgain(b, b.ArgAt(b.Add(i.Get(), b.Const(1))))) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	cnt := b.Sub(p.Get(), base)
	b.If(b.Ne(cnt, total.Get()), func() { shrinkStr(b, d, cnt) })
	b.AnswerKind(value.KindString, d)
}
