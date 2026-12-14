package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// A regexp whose pattern has a byte-scan form, run over an all-ASCII subject by RegExp.prototype.test
// and String.prototype.replace (js/runtime/regexp_scan.go): the proof is the Go builtins' own
// (reSimpleTest, reSimpleReplace), read from the arena.

func init() {
	kbuild.Register(kbuild.Def{Name: "RegExpTest", Core: true, JS: []kbuild.Binding{{Holder: "RegExp.prototype", Name: "test"}},
		Build: regExpTest})
}

// regExpTest is RegExp.prototype.test of a plain RegExp, neither global nor sticky, whose own lastIndex
// holds a Number, over an all-ASCII String: whether the pattern occurs in it, a match noted for the
// legacy RegExp properties. Any other is all of the builtin in Go.
func regExpTest(b *kbuild.B) {
	which := uint64(coreout.WholeRegExpTest)
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), func() { whole(b, which) })
	re, sc := pristineScan(b, b.Recv(), value.ReGlobal|value.ReSticky, true)
	b.If(b.Zero(sc), func() { whole(b, which) })
	s := asciiCell(b, b.Arg(0))
	b.If(b.Zero(s), func() { whole(b, which) })
	st, _ := scanFind(b, sc, b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody), b.Const(0))
	b.If(b.Ne(st, b.Const(notFound)), func() {
		noteMatch(b, re, s, b.Const(0), 0)
		answerBool(b, b.Const(1))
	})
	answerBool(b, b.Const(0))
}

// regExpReplace answers replace (replaceAll, for all) whose search value sv is a plain RegExp, not
// sticky, over this an all-ASCII String, with a String replacement that holds no $: the replacement
// itself is then every match's substitution. The matches are the spec's exec loop's: the first for a
// regexp that is not global, whose own lastIndex must hold a Number, its exec's read; for a global one
// every match from 0, each search going on at the end of the one before (a unit past an empty one),
// lastIndex left at 0. The last match is noted for the legacy RegExp properties. replaceAll's must be
// global. Anything else falls through.
func regExpReplace(b *kbuild.B, sv kbuild.Pair, all bool) {
	b.If(b.GeU(b.Argc(), b.Const(2)), func() {
		re, sc := pristineScan(b, sv, value.ReSticky, false)
		b.If(b.NonZero(sc), func() {
			o := b.And(sv.Payload, b.Const(0xffffffff))
			global := b.NonZero(b.And(b.Load32(re, cellBody+value.ReFlagsOff), b.Const(uint64(value.ReGlobal))))
			read := b.Or2(global, isNumberKind(b, b.Load64(o, lastIndexValue)))
			if all {
				read = global
			}
			b.If(read, func() {
				s := asciiCell(b, b.Recv())
				r := plainReplacement(b, b.Arg(1))
				b.If(b.And2(b.NonZero(s), b.NonZero(r)), func() {
					m := scanMatcher(b, sc, b.Load32(s, cellBody), global)
					buildReplace(b, m, true, stringReplacer(b, func(kbuild.V) kbuild.V { return r }), func(found, last kbuild.V) {
						b.If(global, func() {
							b.Store64(o, lastIndexValue, b.Const(value.KindNumber))
							b.Store64(o, lastIndexValue+8, b.Const(0))
						})
						b.If(b.NonZero(found), func() { noteMatch(b, re, s, b.ShrU(last, 1), 1) })
					})
				})
			})
		})
	})
}

// lastIndexValue is the offset of the value of an object's direct entry 0, a plain RegExp's lastIndex.
const lastIndexValue = cellBody + value.ObjEntriesOff + value.PropValueOff

// isNumberKind is whether kind k is a Number's.
func isNumberKind(b *kbuild.B, k kbuild.V) kbuild.C {
	return b.Or2(b.Eq(k, b.Const(value.KindNumber)), b.Eq(k, b.Const(value.KindSmi)))
}

// pristineScan is the TagRegExp cell and byte-scan program of rx when rx is a plain RegExp of the
// running realm with no flag in refuse, as rePristineCheck has it: an object over a TagRegExp cell whose
// matcher has a byte-scan program, its [[Prototype]] the realm's %RegExp.prototype%, its one own
// property lastIndex, a writable data property in direct entry 0 not in a box (holding a Number, for
// number), not watched, and the realm's regexp protector standing. The program is 0 for any other.
func pristineScan(b *kbuild.B, rx kbuild.Pair, refuse uint32, number bool) (cell, scan kbuild.V) {
	c, sc := b.Var(b.Const(0)), b.Var(b.Const(0))
	zero := b.Const(0)
	b.If(b.Eq(rx.Kind, b.Const(value.KindObject)), func() {
		o := b.And(rx.Payload, b.Const(0xffffffff))
		re := b.Load32(o, objCell)
		b.If(b.And2(b.NonZero(re), b.Eq(b.Load8(re, 0), b.Const(uint64(value.TagRegExp)))), func() {
			s := b.Load32(re, cellBody+value.ReScanOff)
			ok := b.And2(b.NonZero(s),
				b.Zero(b.And(b.Load32(re, cellBody+value.ReFlagsOff), b.Const(uint64(refuse)))),
				b.NonZero(b.Load32(realmSlot(b, value.RealmReWatchSlot, zero), cellBody)),
				b.Eq(b.Load32(o, cellBody+value.ObjProtoOff), b.Load32(realmSlot(b, value.RealmReProtoSlot, zero), cellBody)),
				b.Eq(b.Load32(o, cellBody+value.ObjCountOff), b.Const(1)),
				b.Zero(b.And(b.Load32(o, cellBody+value.ObjFlagsOff), b.Const(value.ObjWatched))))
			b.If(ok, func() {
				flags := b.Load32(o, cellBody+value.ObjEntriesOff+value.PropFlagsOff)
				kind := b.Load64(o, lastIndexValue)
				entry := b.And2(
					b.Eq(b.Load32(o, cellBody+value.ObjEntriesOff+value.PropNameOff), b.Load32(realmSlot(b, value.RealmReLastIndexSlot, zero), cellBody)),
					b.Eq(b.And(flags, b.Const(uint64(value.PropAccessor|value.PropDeleted|value.PropPrivate|value.PropWritable))), b.Const(uint64(value.PropWritable))),
					b.Ne(kind, b.Const(value.KindBox)))
				if number {
					entry = b.And2(entry, isNumberKind(b, kind))
				}
				b.If(entry, func() {
					c.Set(re)
					sc.Set(s)
				})
			})
		})
	})
	return c.Get(), sc.Get()
}

// asciiCell is the flat string cell of p when p is an all-ASCII String, 0 otherwise.
func asciiCell(b *kbuild.B, p kbuild.Pair) kbuild.V {
	r := b.Var(b.Const(0))
	b.If(b.Eq(p.Kind, b.Const(value.KindString)), func() {
		s := flatCell(b, p.Payload)
		b.If(b.NonZero(s), func() {
			b.If(asciiOf(b, s), func() { r.Set(s) })
		})
	})
	return r.Get()
}

// flatCell is the flat string cell of the String payload p, 0 for a rope not flattened yet.
func flatCell(b *kbuild.B, p kbuild.V) kbuild.V {
	s := b.Var(b.And(p, b.Const(0xffffffff)))
	b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.IfElse(b.NonZero(b.Load32(s.Get(), consRight)), func() { s.Set(b.Const(0)) }, func() { s.Set(b.Load32(s.Get(), consLeft)) })
	})
	return s.Get()
}

// plainReplacement is the flat string cell of the replacement p when p is a String that holds no $,
// 0 otherwise.
func plainReplacement(b *kbuild.B, p kbuild.Pair) kbuild.V {
	r := b.Var(b.Const(0))
	b.If(b.Eq(p.Kind, b.Const(value.KindString)), func() {
		c := flatCell(b, p.Payload)
		b.If(b.NonZero(c), func() {
			n := b.Load32(c, cellBody)
			at := b.Add(c, b.Const(strBytes))
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), n), func() {
					r.Set(c)
					l.Break()
				})
				b.If(b.Eq(b.Load8(b.Add(at, i.Get()), 0), b.Const('$')), l.Break)
				i.Set(b.Add(i.Get(), b.Const(1)))
				b.Poll()
			})
		})
	})
	return r.Get()
}

// noteMatch notes in the running realm the match of the RegExp cell re in the flat string cell subj
// (value.RealmReLastSlot): starting at unit start when anchored, else searched for from there.
func noteMatch(b *kbuild.B, re, subj, start kbuild.V, anchored uint64) {
	word := func(i int) kbuild.V { return realmSlot(b, value.RealmReLastSlot, b.Const(uint64(i))) }
	b.Store32(word(value.ReLastProg), cellBody, b.Load32(re, cellBody+value.ReProgOff))
	b.Store32(word(value.ReLastBits), cellBody, b.Load32(re, cellBody+value.ReFlagsOff))
	b.Store32(word(value.ReLastStart), cellBody, start)
	b.Store32(word(value.ReLastAnchored), cellBody, b.Const(anchored))
	b.Store32(word(value.ReLastSubj), cellBody, subj)
}

// scanMatcher is the matcher of the matches of byte-scan program sc in this string, all ASCII and n
// bytes long: past a match the search goes on at its end, a unit further for an empty one, for global;
// else there is no match past the first.
func scanMatcher(b *kbuild.B, sc, n kbuild.V, global kbuild.C) matcher {
	return matcher{
		next: func(from kbuild.V) (kbuild.V, kbuild.V) {
			mc, me := b.Var(b.Const(noMatch)), b.Var(b.Const(0))
			f := b.ShrU(from, 1)
			b.If(b.LeU(f, n), func() {
				st, en := scanFind(b, sc, b.Add(jsThisAgain(b), b.Const(strBytes)), n, f)
				b.If(b.Ne(st, b.Const(notFound)), func() {
					mc.Set(b.Shl(st, 1))
					me.Set(b.Shl(en, 1))
				})
			})
			return mc.Get(), me.Get()
		},
		after: func(mc, me kbuild.V) kbuild.V {
			r := b.Var(b.Const(noMatch))
			b.If(global, func() {
				r.Set(me)
				b.If(b.Eq(mc, me), func() { r.Set(b.Add(me, b.Const(2))) })
			})
			return r.Get()
		},
	}
}

// scanFind is the leftmost match at or after byte from (at most n) of the byte-scan program sc in the
// n ASCII bytes at s, as syntax.Simple.Find finds it: its start and end, the start notFound for none.
func scanFind(b *kbuild.B, sc, s, n, from kbuild.V) (kbuild.V, kbuild.V) {
	st, en := b.Var(b.Const(notFound)), b.Var(b.Const(0))
	found := func(a, e kbuild.V) {
		st.Set(a)
		en.Set(e)
	}
	flags := b.Load32(sc, cellBody+value.ReScanFlagsOff)
	begin := b.NonZero(b.And(flags, b.Const(value.ReScanBegin)))
	end := b.NonZero(b.And(flags, b.Const(value.ReScanEnd)))
	b.IfElse(b.NonZero(b.And(flags, b.Const(value.ReScanLit))), func() {
		l := b.Load32(sc, cellBody+value.ReScanLenOff)
		lit := b.Add(sc, b.Const(cellBody+value.ReScanLitOff))
		b.IfElse(begin, func() {
			b.If(b.And2(b.Zero(from), b.GeU(n, l), b.Or2(b.NotC(end), b.Eq(n, l))), func() {
				b.If(bytesEq(b, s, lit, l), func() { found(b.Const(0), l) })
			})
		}, func() {
			b.IfElse(end, func() {
				b.If(b.And2(b.GeU(n, l), b.GeU(b.Sub(n, l), from)), func() {
					at := b.Sub(n, l)
					b.If(bytesEq(b, b.Add(s, at), lit, l), func() { found(at, n) })
				})
			}, func() {
				at := findIn(b, s, from, n, lit, l, false, true)
				b.If(b.Ne(at, b.Const(notFound)), func() { found(at, b.Add(at, l)) })
			})
		})
	}, func() {
		in := func(p kbuild.V) kbuild.C {
			return b.NonZero(b.Load8(b.Add(sc, b.Load8(b.Add(s, p), 0)), cellBody+value.ReScanClassOff))
		}
		min := b.Load32(sc, cellBody+value.ReScanMinOff)
		max := b.Load32(sc, cellBody+value.ReScanMaxOff)
		b.IfElse(begin, func() {
			b.If(b.Zero(from), func() {
				lim := b.Var(n)
				b.If(b.LtU(max, n), func() { lim.Set(max) })
				k := b.Var(b.Const(0))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(k.Get(), lim.Get()), l.Break)
					b.If(b.NotC(in(k.Get())), l.Break)
					k.Set(b.Add(k.Get(), b.Const(1)))
					b.Poll()
				})
				b.If(b.And2(b.GeU(k.Get(), min), b.Or2(b.NotC(end), b.Eq(k.Get(), n))), func() { found(b.Const(0), k.Get()) })
			})
		}, func() {
			b.IfElse(end, func() {
				t := b.Var(n)
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.LeU(t.Get(), from), l.Break)
					b.If(b.NotC(in(b.Sub(t.Get(), b.Const(1)))), l.Break)
					t.Set(b.Sub(t.Get(), b.Const(1)))
					b.Poll()
				})
				b.If(b.GtU(n, max), func() {
					b.If(b.LtU(t.Get(), b.Sub(n, max)), func() { t.Set(b.Sub(n, max)) })
				})
				b.If(b.GeU(b.Sub(n, t.Get()), min), func() { found(t.Get(), n) })
			}, func() {
				run, p := b.Var(b.Const(0)), b.Var(from)
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(p.Get(), n), func() {
						b.If(b.GeU(run.Get(), min), func() { found(b.Sub(n, run.Get()), n) })
						l.Break()
					})
					b.IfElse(in(p.Get()), func() {
						run.Set(b.Add(run.Get(), b.Const(1)))
						b.If(b.Eq(run.Get(), max), func() {
							found(b.Sub(b.Add(p.Get(), b.Const(1)), run.Get()), b.Add(p.Get(), b.Const(1)))
							l.Break()
						})
					}, func() {
						b.If(b.GeU(run.Get(), min), func() {
							found(b.Sub(p.Get(), run.Get()), p.Get())
							l.Break()
						})
						run.Set(b.Const(0))
					})
					p.Set(b.Add(p.Get(), b.Const(1)))
					b.Poll()
				})
			})
		})
	})
	return st.Get(), en.Get()
}
