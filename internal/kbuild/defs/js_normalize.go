package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "StringNormalize", Core: true, JS: []kbuild.Binding{{Holder: "String.prototype", Name: "normalize"}},
		Build: stringNormalize})
}

// The forms String.prototype.normalize takes, as the kernel numbers them.
const (
	formNFC = iota
	formNFD
	formNFKC
	formNFKD
)

// normWork is the longest run of non-starters that is put in order by insertion; a longer one by a
// counting sort of the classes, which needs a second array.
const normWork = 32

// An entry of the working array: a code point with its combining class shifted left by NormCCCShift.
const (
	normRune = 1<<unicodedb.NormCCCShift - 1
	// normMaxWork is the most bytes the working arrays may take: the answer is a string.
	normMaxWork = 1 << 30
)

// normForm is the form named by string cell f (the first argument): NFC, NFD, NFKC or NFKD, else a
// RangeError.
func normForm(b *kbuild.B, f kbuild.V) kbuild.V {
	code := b.Var(b.Const(4))
	n := b.Load32(f, cellBody)
	c := func(i int32) kbuild.V { return b.Load8(f, strBytes+i) }
	b.If(b.And2(b.GeU(n, b.Const(3)), b.And2(b.Eq(c(0), b.Const('N')), b.Eq(c(1), b.Const('F')))), func() {
		b.If(b.Eq(n, b.Const(3)), func() {
			b.If(b.Eq(c(2), b.Const('C')), func() { code.Set(b.Const(formNFC)) })
			b.If(b.Eq(c(2), b.Const('D')), func() { code.Set(b.Const(formNFD)) })
		})
		b.If(b.And2(b.Eq(n, b.Const(4)), b.Eq(c(2), b.Const('K'))), func() {
			b.If(b.Eq(c(3), b.Const('C')), func() { code.Set(b.Const(formNFKC)) })
			b.If(b.Eq(c(3), b.Const('D')), func() { code.Set(b.Const(formNFKD)) })
		})
	})
	b.If(b.Eq(code.Get(), b.Const(4)), func() { b.Raise("RangeError", "Invalid normalization form") })
	return code.Get()
}

// normRecord is the address of the record of code point r in table tab.
func normRecord(b *kbuild.B, tab, r kbuild.V) kbuild.V {
	blk := b.Load16(b.Add(tab, b.Shl(b.ShrU(r, unicodedb.NormBlockShift), 1)), unicodedb.NormHeader)
	idx := b.Add(b.Shl(blk, unicodedb.NormBlockShift), b.And(r, b.Const(unicodedb.NormBlock-1)))
	rec := b.Load16(b.Add(b.Add(tab, b.Load32(tab, 0)), b.Shl(idx, 1)), 0)
	return b.Add(b.Add(tab, b.Load32(tab, 4)), b.Shl(rec, 3))
}

// hangulParts is the leading consonant, vowel and trailing consonant numbers of Hangul syllable
// number s (below NormSCount), by multiplications that are exact in that range.
func hangulParts(b *kbuild.B, s kbuild.V) (kbuild.V, kbuild.V, kbuild.V) {
	l := b.ShrU(b.Mul(s, b.Const(28533)), 24)
	rem := b.Sub(s, b.Mul(l, b.Const(unicodedb.NormNCount)))
	v := b.ShrU(b.Mul(rem, b.Const(149797)), 22)
	return l, v, b.Sub(rem, b.Mul(v, b.Const(unicodedb.NormTCount)))
}

// normDecomposition is where and how long the decomposition of the character whose record is rec is
// in form compat (compatibility, else canonical): the offset in entries and the length, 0 for none.
func normDecomposition(b *kbuild.B, rec, compat kbuild.V) (kbuild.V, kbuild.V) {
	off, n := b.Var(b.Load16(rec, unicodedb.NormRecCanonOff)), b.Var(b.Load8(rec, unicodedb.NormRecCanonLen))
	b.If(b.NonZero(compat), func() {
		off.Set(b.Load16(rec, unicodedb.NormRecCompatOff))
		n.Set(b.Load8(rec, unicodedb.NormRecCompatLen))
	})
	return off.Get(), n.Get()
}

// stringNormalize is String.prototype.normalize(form): form is NFC (missing or undefined), NFD, NFKC
// or NFKD, else a RangeError. An ASCII string is its own answer. Any other is decomposed (UAX #15
// §3, canonically or by compatibility) into an array of entries, put in canonical order, composed
// for NFC and NFKC (§5; the reference algorithm with no Stream-Safe Text joiners), and written as
// WTF-8 over the same array, which becomes the answer's cell. Hangul syllables go by arithmetic,
// the rest by unicodedb.JSNormTable. The arrays are one cell: the entries, then, for more than
// normWork of them, a second array and 256 counters for the counting sort of long runs.
func stringNormalize(b *kbuild.B) {
	s := jsThisStr(b)
	form := b.Var(b.Const(formNFC))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			form.Set(normForm(b, jsStrCell(b, a, func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })))
		})
	})
	b.If(isASCII(b, s), func() { answerThis(b) })
	tab := b.Table(coreout.TableJSNorm)
	compat := b.Var(b.Const(0))
	b.If(b.GeU(form.Get(), b.Const(formNFKC)), func() { compat.Set(b.Const(1)) })
	compose := b.Var(b.Const(0))
	b.If(b.Or2(b.Eq(form.Get(), b.Const(formNFC)), b.Eq(form.Get(), b.Const(formNFKC))), func() { compose.Set(b.Const(1)) })
	// The entries the string decomposes into.
	count := b.Var(b.Const(0))
	off := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(off.Get(), b.Load32(s, cellBody)), l.Break)
		r, w := decodeAt(b, s, off.Get())
		off.Set(b.Add(off.Get(), w))
		n := b.Var(b.Const(1))
		b.IfElse(b.And2(b.GeU(r, b.Const(unicodedb.NormSBase)), b.LtU(r, b.Const(unicodedb.NormSBase+unicodedb.NormSCount))), func() {
			_, _, t := hangulParts(b, b.Sub(r, b.Const(unicodedb.NormSBase)))
			n.Set(b.Const(2))
			b.If(b.NonZero(t), func() { n.Set(b.Const(3)) })
		}, func() {
			_, k := normDecomposition(b, normRecord(b, tab, r), compat.Get())
			b.If(b.NonZero(k), func() { n.Set(k) })
		})
		count.Set(b.Add(count.Get(), n.Get()))
		b.Poll()
	})
	size := b.Var(b.Shl(count.Get(), 2))
	b.If(b.GtU(count.Get(), b.Const(normWork)), func() { size.Set(b.Add(b.Shl(size.Get(), 1), b.Const(4*256))) })
	b.If(b.GtU(size.Get(), b.Const(normMaxWork)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, size.Get(), b.Eq(b.Const(0), b.Const(1)))
	base := b.Add(d, b.Const(strBytes))
	ccc := func(e kbuild.V) kbuild.V { return b.ShrU(e, unicodedb.NormCCCShift) }

	// Decompose.
	w := b.Var(base)
	put := func(e kbuild.V) {
		b.Store32(w.Get(), 0, e)
		w.Set(b.Add(w.Get(), b.Const(4)))
	}
	src := jsThisAgain(b)
	off.Set(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(off.Get(), b.Load32(src, cellBody)), l.Break)
		r, wd := decodeAt(b, src, off.Get())
		off.Set(b.Add(off.Get(), wd))
		b.IfElse(b.And2(b.GeU(r, b.Const(unicodedb.NormSBase)), b.LtU(r, b.Const(unicodedb.NormSBase+unicodedb.NormSCount))), func() {
			lp, vp, tp := hangulParts(b, b.Sub(r, b.Const(unicodedb.NormSBase)))
			put(b.Add(lp, b.Const(unicodedb.NormLBase)))
			put(b.Add(vp, b.Const(unicodedb.NormVBase)))
			b.If(b.NonZero(tp), func() { put(b.Add(tp, b.Const(unicodedb.NormTBase))) })
		}, func() {
			rec := normRecord(b, tab, r)
			o, k := normDecomposition(b, rec, compat.Get())
			b.IfElse(b.Zero(k), func() { put(b.Or(r, b.Shl(b.Load8(rec, unicodedb.NormRecCCC), unicodedb.NormCCCShift))) }, func() {
				e := b.Var(b.Add(b.Add(tab, b.Load32(tab, 8)), b.Shl(o, 2)))
				end := b.Add(e.Get(), b.Shl(k, 2))
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(e.Get(), end), l2.Break)
					put(b.Load32(e.Get(), 0))
					e.Set(b.Add(e.Get(), b.Const(4)))
				})
			})
		})
		b.Poll()
	})

	// Canonical order: each run of non-starters by combining class, stably.
	n := count.Get()
	entry := func(i kbuild.V) kbuild.V { return b.Load32(b.Add(base, b.Shl(i, 2)), 0) }
	setEntry := func(i, e kbuild.V) { b.Store32(b.Add(base, b.Shl(i, 2)), 0, e) }
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(ccc(entry(i.Get()))), func() {
			i.Set(b.Add(i.Get(), b.Const(1)))
			l.Continue()
		})
		j := b.Var(b.Add(i.Get(), b.Const(1)))
		b.Loop(func(l2 *kbuild.Loop) {
			b.If(b.GeU(j.Get(), n), l2.Break)
			b.If(b.Zero(ccc(entry(j.Get()))), l2.Break)
			j.Set(b.Add(j.Get(), b.Const(1)))
			b.Poll()
		})
		run := b.Sub(j.Get(), i.Get())
		b.If(b.GtU(run, b.Const(1)), func() {
			b.IfElse(b.LeU(run, b.Const(normWork)), func() {
				k := b.Var(b.Add(i.Get(), b.Const(1)))
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), j.Get()), l2.Break)
					e := entry(k.Get())
					p := b.Var(k.Get())
					b.Loop(func(l3 *kbuild.Loop) {
						b.If(b.LeU(p.Get(), i.Get()), l3.Break)
						prev := entry(b.Sub(p.Get(), b.Const(1)))
						b.If(b.LeU(ccc(prev), ccc(e)), l3.Break)
						setEntry(p.Get(), prev)
						p.Set(b.Sub(p.Get(), b.Const(1)))
					})
					setEntry(p.Get(), e)
					k.Set(b.Add(k.Get(), b.Const(1)))
				})
			}, func() {
				work := b.Add(base, b.Shl(n, 2))
				counts := b.Add(work, b.Shl(n, 2))
				at := func(c kbuild.V) kbuild.V { return b.Add(counts, b.Shl(c, 2)) }
				k := b.Var(b.Const(0))
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), b.Const(256)), l2.Break)
					b.Store32(at(k.Get()), 0, b.Const(0))
					k.Set(b.Add(k.Get(), b.Const(1)))
				})
				k.Set(i.Get())
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), j.Get()), l2.Break)
					c := at(ccc(entry(k.Get())))
					b.Store32(c, 0, b.Add(b.Load32(c, 0), b.Const(1)))
					k.Set(b.Add(k.Get(), b.Const(1)))
					b.Poll()
				})
				pos := b.Var(b.Const(0))
				k.Set(b.Const(0))
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), b.Const(256)), l2.Break)
					c := b.Load32(at(k.Get()), 0)
					b.Store32(at(k.Get()), 0, pos.Get())
					pos.Set(b.Add(pos.Get(), c))
					k.Set(b.Add(k.Get(), b.Const(1)))
				})
				k.Set(i.Get())
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), j.Get()), l2.Break)
					e := entry(k.Get())
					c := at(ccc(e))
					slot := b.Load32(c, 0)
					b.Store32(b.Add(work, b.Shl(slot, 2)), 0, e)
					b.Store32(c, 0, b.Add(slot, b.Const(1)))
					k.Set(b.Add(k.Get(), b.Const(1)))
					b.Poll()
				})
				k.Set(b.Const(0))
				b.Loop(func(l2 *kbuild.Loop) {
					b.If(b.GeU(k.Get(), run), l2.Break)
					setEntry(b.Add(i.Get(), k.Get()), b.Load32(b.Add(work, b.Shl(k.Get(), 2)), 0))
					k.Set(b.Add(k.Get(), b.Const(1)))
					b.Poll()
				})
			})
		})
		i.Set(j.Get())
		b.Poll()
	})

	// Canonical composition (UAX #15 §5), over the same array.
	m := b.Var(n)
	b.If(b.NonZero(compose.Get()), func() {
		pairs := b.Add(tab, b.Load32(tab, 12))
		npairs := b.Load32(tab, 16)
		composite := func(x, y kbuild.V) kbuild.V {
			res := b.Var(b.Const(0))
			b.If(b.And2(b.GeU(x, b.Const(unicodedb.NormLBase)), b.LtU(x, b.Const(unicodedb.NormLBase+unicodedb.NormLCount)),
				b.GeU(y, b.Const(unicodedb.NormVBase)), b.LtU(y, b.Const(unicodedb.NormVBase+unicodedb.NormVCount))), func() {
				lv := b.Add(b.Mul(b.Sub(x, b.Const(unicodedb.NormLBase)), b.Const(unicodedb.NormVCount)), b.Sub(y, b.Const(unicodedb.NormVBase)))
				res.Set(b.Add(b.Const(unicodedb.NormSBase), b.Mul(lv, b.Const(unicodedb.NormTCount))))
			})
			b.If(b.And2(b.GeU(x, b.Const(unicodedb.NormSBase)), b.LtU(x, b.Const(unicodedb.NormSBase+unicodedb.NormSCount)),
				b.GtU(y, b.Const(unicodedb.NormTBase)), b.LtU(y, b.Const(unicodedb.NormTBase+unicodedb.NormTCount))), func() {
				rem := b.Sub(x, b.Const(unicodedb.NormSBase))
				_, _, t := hangulParts(b, rem)
				b.If(b.Zero(t), func() { res.Set(b.Add(x, b.Sub(y, b.Const(unicodedb.NormTBase)))) })
			})
			b.If(b.Zero(res.Get()), func() {
				key := b.Or(b.Shl(x, 32), y)
				lo, hi := b.Var(b.Const(0)), b.Var(npairs)
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(lo.Get(), hi.Get()), l.Break)
					mid := b.ShrU(b.Add(lo.Get(), hi.Get()), 1)
					p := b.Add(pairs, b.Shl(mid, 4))
					pk := b.Load64(p, 0)
					b.If(b.Eq(pk, key), func() {
						res.Set(b.Load32(p, 8))
						l.Break()
					})
					b.IfElse(b.LtU(pk, key), func() { lo.Set(b.Add(mid, b.Const(1))) }, func() { hi.Set(mid) })
				})
			})
			return res.Get()
		}
		first := entry(b.Const(0))
		out, starter, hasStarter := b.Var(b.Const(1)), b.Var(b.Const(0)), b.Var(b.Const(0))
		last := b.Var(ccc(first))
		b.If(b.Zero(ccc(first)), func() { hasStarter.Set(b.Const(1)) })
		k := b.Var(b.Const(1))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), n), l.Break)
			e := entry(k.Get())
			k.Set(b.Add(k.Get(), b.Const(1)))
			cls := ccc(e)
			b.If(b.And2(b.NonZero(hasStarter.Get()), b.Or2(b.Zero(last.Get()), b.LtU(last.Get(), cls))), func() {
				c := composite(b.And(entry(starter.Get()), b.Const(normRune)), b.And(e, b.Const(normRune)))
				b.If(b.NonZero(c), func() {
					setEntry(starter.Get(), c)
					l.Continue()
				})
			})
			b.If(b.Zero(cls), func() {
				starter.Set(out.Get())
				hasStarter.Set(b.Const(1))
			})
			last.Set(cls)
			setEntry(out.Get(), e)
			out.Set(b.Add(out.Get(), b.Const(1)))
			b.Poll()
		})
		m.Set(out.Get())
	})

	// WTF-8, over the entries as they are read: a character's bytes end at or before its entry's end.
	p := b.Var(base)
	ascii := b.Var(b.Const(1))
	k := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(k.Get(), m.Get()), l.Break)
		r := b.And(entry(k.Get()), b.Const(normRune))
		b.If(b.GeU(r, b.Const(0x80)), func() { ascii.Set(b.Const(0)) })
		b.IfElse(b.GeU(r, b.Const(0x10000)), func() {
			b.Store32(p.Get(), 0, fourBytes(b, r))
			p.Set(b.Add(p.Get(), b.Const(4)))
		}, func() {
			p.Set(b.Add(p.Get(), putUnit(b, p.Get(), r)))
		})
		k.Set(b.Add(k.Get(), b.Const(1)))
		b.Poll()
	})
	shrinkStr(b, d, b.Sub(p.Get(), base))
	b.IfElse(b.NonZero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiYes) }, func() { markASCII(b, d, value.StrAsciiNo) })
	b.If(b.GtU(b.Load32(d, cellBody), b.Const(value.MaxStringLength)), func() {
		b.If(b.GtU(unitLen(b, d), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	b.AnswerKind(value.KindString, d)
}
