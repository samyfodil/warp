package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ArraySort", Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: "sort"}}, Build: arraySort})
}

// A run of sort that resumes is in the merge of pass lw (runs of 1<<lw elements merged into runs of
// twice that) at left index i and right index j, or past the sort: its state word holds the phase in
// its low sortBits, then lw, i and j. sortCalled resumes with the comparator's answer, sortNumbered
// with its ToNumber, sortLeft and sortRight past the barrier of the scratch array, the comparison's
// outcome known; sortBackBar past the barrier of the receiver's elements, sortBack past the Go
// write-back (CallArraySortBack).
const (
	sortCalled   = 2
	sortNumbered = 3
	sortLeft     = 4
	sortRight    = 5
	sortBack     = 6
	sortBackBar  = 7
	sortBits     = 3
	sortIdxBits  = 25
	sortIdxMask  = 1<<sortIdxBits - 1
)

// sortState is the state word of phase at pass lw, indexes i and j.
func sortState(b *kbuild.B, phase uint64, lw, i, j kbuild.V) kbuild.V { return sortStateAt(b, b.Const(phase), lw, i, j) }

// sortStateAt is sortState of a phase in a word.
func sortStateAt(b *kbuild.B, phase, lw, i, j kbuild.V) kbuild.V {
	s := b.Or(b.Shl(lw, sortBits), b.Shl(i, sortBits+5))
	return b.Or(b.Or(s, b.Shl(j, sortBits+5+sortIdxBits)), phase)
}

// sortWidth is 1<<lw.
func sortWidth(b *kbuild.B, lw kbuild.V) kbuild.V {
	w, k := b.Var(b.Const(1)), b.Var(lw)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(k.Get()), l.Break)
		w.Set(b.Shl(w.Get(), 1))
		k.Set(b.Sub(k.Get(), b.Const(1)))
	})
	return w.Get()
}

// sorter is a sort of the m elements other than undefined that the receiver's n held, in the
// scratch array d of 2n slots: a pass reads the half of its parity and writes the other. aux is the
// call's aux word: n, m and the receiver's element format.
type sorter struct {
	b              *kbuild.B
	d, n, m, fmt   kbuild.V
	aux            kbuild.V
	scratch, cmpFn kbuild.Pair
}

func (s *sorter) slot(half, i kbuild.V) kbuild.V {
	b := s.b
	return b.Add(s.d, b.Shl(b.Add(b.Mul(half, s.n), i), 4))
}

func (s *sorter) load(half, i kbuild.V) kbuild.Pair {
	a := s.slot(half, i)
	return kbuild.Pair{Kind: s.b.Load64(a, elemCellBase), Payload: s.b.Load64(a, elemCellBase+8)}
}

func (s *sorter) move(from, i, to, k kbuild.V) {
	p := s.load(from, i)
	a := s.slot(to, k)
	s.b.Store64(a, elemCellBase, p.Kind)
	s.b.Store64(a, elemCellBase+8, p.Payload)
}

// copyRange moves the elements [i, end) of half from to half to, at k on.
func (s *sorter) copyRange(from, to, i, end, k kbuild.V) {
	b := s.b
	at, out := b.Var(i), b.Var(k)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at.Get(), end), l.Break)
		s.move(from, at.Get(), to, out.Get())
		at.Set(b.Add(at.Get(), b.Const(1)))
		out.Set(b.Add(out.Get(), b.Const(1)))
	})
}

// run merges from pass lw at the segment that starts at seg, after the elements an earlier run took,
// until it asks the comparator about left index i and right index j, or the elements are sorted.
func (s *sorter) run(lw, seg kbuild.V) {
	b := s.b
	pass, at := b.Var(lw), b.Var(seg)
	b.Loop(func(l *kbuild.Loop) {
		w := sortWidth(b, pass.Get())
		b.If(b.GeU(w, s.m), func() { s.writeBack(pass.Get()) })
		b.If(b.GeU(at.Get(), s.m), func() {
			pass.Set(b.Add(pass.Get(), b.Const(1)))
			at.Set(b.Const(0))
			l.Continue()
		})
		from := b.And(pass.Get(), b.Const(1))
		to := b.Xor(from, b.Const(1))
		mid := b.Add(at.Get(), w)
		hi := mins(b, b.Add(mid, w), s.m)
		b.If(b.GeU(mid, hi), func() {
			s.copyRange(from, to, at.Get(), hi, at.Get())
			at.Set(b.Add(at.Get(), b.Shl(w, 1)))
			l.Continue()
		})
		s.compare(pass.Get(), at.Get(), mid)
	})
	b.Decline()
}

// compare asks the comparator about the right element j and the left element i: the right one goes
// first when the answer is below 0.
func (s *sorter) compare(lw, i, j kbuild.V) {
	b := s.b
	from := b.And(lw, b.Const(1))
	b.CallJS(sortState(b, sortCalled, lw, i, j), s.aux, s.scratch, s.cmpFn, arrUndefined(b), s.load(from, j), s.load(from, i))
}

// take puts the right element j (right) or the left element i first in the merge of pass lw, then
// goes on with the merge.
func (s *sorter) take(lw, i, j kbuild.V, right kbuild.C) {
	b := s.b
	w := sortWidth(b, lw)
	seg := b.Sub(i, b.And(i, b.Sub(b.Shl(w, 1), b.Const(1))))
	mid := b.Add(seg, w)
	hi := mins(b, b.Add(mid, w), s.m)
	from := b.And(lw, b.Const(1))
	to := b.Xor(from, b.Const(1))
	k := b.Sub(b.Add(i, j), mid)
	li, rj := b.Var(i), b.Var(j)
	b.IfElse(right, func() {
		s.move(from, j, to, k)
		rj.Set(b.Add(j, b.Const(1)))
	}, func() {
		s.move(from, i, to, k)
		li.Set(b.Add(i, b.Const(1)))
	})
	ended := b.Var(b.Const(0))
	b.IfElse(b.GeU(li.Get(), mid), func() {
		s.copyRange(from, to, rj.Get(), hi, rj.Get())
		ended.Set(b.Const(1))
	}, func() {
		b.If(b.GeU(rj.Get(), hi), func() {
			s.copyRange(from, to, li.Get(), mid, b.Add(li.Get(), b.Sub(hi, mid)))
			ended.Set(b.Const(1))
		})
	})
	b.IfElse(b.NonZero(ended.Get()), func() { s.run(lw, b.Add(seg, b.Shl(w, 1))) }, func() { s.compare(lw, li.Get(), rj.Get()) })
	b.Decline()
}

// writeBack sets the receiver's first m elements to the sorted ones, which pass lw left in the half of
// its parity, and the rest up to n to undefined, then answers the receiver. A receiver whose elements
// are no longer the dense plain ones of the same format is Go's (CallArraySortBack).
func (s *sorter) writeBack(lw kbuild.V) {
	b := s.b
	half := b.And(lw, b.Const(1))
	this := b.Recv()
	v := newArrView(b, this.Payload)
	inPlace := b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		same := b.And2(b.Eq(v.fmt, s.fmt), b.Eq(b.Load32(e, cellBody+value.ElemLengthOff), s.n))
		b.If(b.And2(same, b.LeU(s.n, b.Load32(e, cellBody+value.ElemCapOff))), func() {
			inPlace.Set(arrPlainRun(b, v, s.n))
		})
	})
	b.If(b.Zero(inPlace.Get()), func() {
		b.Callback(coreout.CallArraySortBack, sortState(b, sortBack, lw, b.Const(0), b.Const(0)), s.aux, s.scratch,
			kbuild.Pair{Kind: b.Mul(half, s.n), Payload: b.Or(s.m, b.Shl(s.n, 32))})
	})
	b.If(needsBarrier(b, v.elems.Get()), func() {
		b.Callback(coreout.CallBarrier, sortState(b, sortBackBar, lw, b.Const(0), b.Const(0)), s.aux, s.scratch, arrIndexPair(b, v.elems.Get()))
	})
	t := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(t.Get(), s.m), l.Break)
		arrStore(b, v, t.Get(), s.load(half, t.Get()))
		t.Set(b.Add(t.Get(), b.Const(1)))
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(t.Get(), s.n), l.Break)
		arrStore(b, v, t.Get(), arrUndefined(b))
		t.Set(b.Add(t.Get(), b.Const(1)))
	})
	b.Answer(this.Kind, this.Payload)
}

// arraySort is sort(comparefn) of a dense array of plain elements with a function comparefn: the
// elements other than undefined copied to a scratch array, merge sorted there, each comparison a
// CallJS of comparefn (docs/94), and written back in order before the undefined ones. A merge sort is
// stable, as sort must be. Any other call is all of sort in Go (WholeArraySort).
func arraySort(b *kbuild.B) {
	wholeAnswer(b)
	z := b.Const(0)
	b.If(b.Zero(b.Argc()), func() { whole(b, coreout.WholeArraySort) })
	cmpFn := b.Arg(0)
	b.If(b.Ne(cmpFn.Kind, b.Const(value.KindFunction)), func() { whole(b, coreout.WholeArraySort) })
	st := b.ResumeCall()
	b.If(b.NonZero(st), func() { sortResume(b, st, cmpFn) })

	v, n := arrDenseCopy(b, coreout.WholeArraySort)
	b.If(b.GtU(n, b.Const(value.MaxDenseElems/2)), func() { whole(b, coreout.WholeArraySort) })
	d := newArrayFmt(b, b.Shl(n, 1), value.ElemFmtHoley)
	e := v.elems.Get()
	m := b.Var(z)
	i := b.Var(z)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		undef := b.Var(z)
		b.If(b.NotC(v.stride8()), func() {
			b.If(b.Eq(b.Load64(b.Add(e, b.Shl(i.Get(), 4)), elemCellBase), b.Const(value.KindUndefined)), func() { undef.Set(b.Const(1)) })
		})
		b.If(b.Zero(undef.Get()), func() {
			arrCopyOut(b, e, v.fmt, i.Get(), d, m.Get())
			m.Set(b.Add(m.Get(), b.Const(1)))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	i.Set(m.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), b.Shl(n, 1)), l.Break)
		slot := b.Add(d, b.Shl(i.Get(), 4))
		b.Store64(slot, elemCellBase, b.Const(value.KindUndefined))
		b.Store64(slot, elemCellBase+8, z)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	aux := b.Or(b.Or(n, b.Shl(m.Get(), sortIdxBits)), b.Shl(v.fmt, 2*sortIdxBits))
	s := &sorter{b: b, d: d, n: n, m: m.Get(), fmt: v.fmt, aux: aux, cmpFn: cmpFn,
		scratch: kbuild.Pair{Kind: b.Const(value.KindObject), Payload: b.Sub(d, b.Const(exoObjTotal))}}
	s.run(z, z)
}

// sortResume is the run of arraySort that resumes at state st.
func sortResume(b *kbuild.B, st kbuild.V, cmpFn kbuild.Pair) {
	phase := b.And(st, b.Const(1<<sortBits-1))
	lw := b.And(b.ShrU(st, sortBits), b.Const(31))
	i := b.And(b.ShrU(st, sortBits+5), b.Const(sortIdxMask))
	j := b.And(b.ShrU(st, sortBits+5+sortIdxBits), b.Const(sortIdxMask))
	aux := b.ResumeAux()
	first := b.CallFirst()
	d := b.Load32(objRef(b, first.Payload), objCell)
	s := &sorter{b: b, d: d, aux: aux, cmpFn: cmpFn, scratch: first,
		n:   b.And(aux, b.Const(sortIdxMask)),
		m:   b.And(b.ShrU(aux, sortIdxBits), b.Const(sortIdxMask)),
		fmt: b.ShrU(aux, 2*sortIdxBits)}
	b.If(b.Eq(phase, b.Const(sortBack)), func() {
		this := b.Recv()
		b.Answer(this.Kind, this.Payload)
	})
	b.If(b.Eq(phase, b.Const(sortBackBar)), func() { s.writeBack(lw) })
	right := b.Var(b.Const(0))
	b.IfElse(b.Or2(b.Eq(phase, b.Const(sortLeft)), b.Eq(phase, b.Const(sortRight))), func() {
		b.If(b.Eq(phase, b.Const(sortRight)), func() { right.Set(b.Const(1)) })
	}, func() {
		a := b.CallAnswer()
		b.IfElse(b.Eq(a.Kind, b.Const(value.KindNumber)), func() {
			b.If(b.FLt(a.Payload, b.I2F(b.Const(0))), func() { right.Set(b.Const(1)) })
		}, func() {
			b.IfElse(b.Eq(a.Kind, b.Const(value.KindSmi)), func() {
				b.If(b.Lt(b.Sar(b.Shl(a.Payload, 32), 32), b.Const(0)), func() { right.Set(b.Const(1)) })
			}, func() {
				plain := b.Or2(b.Eq(a.Kind, b.Const(value.KindUndefined)), b.Eq(a.Kind, b.Const(value.KindNull)), b.Eq(a.Kind, b.Const(value.KindBool)))
				b.If(b.NotC(plain), func() {
					b.Callback(coreout.CallTANumeric, sortState(b, sortNumbered, lw, i, j), aux, first, a)
				})
			})
		})
		b.If(needsBarrier(b, d), func() {
			b.Callback(coreout.CallBarrier, sortStateAt(b, b.Add(b.Const(sortLeft), right.Get()), lw, i, j), aux, first, arrIndexPair(b, d))
		})
	})
	s.take(lw, i, j, b.NonZero(right.Get()))
}
