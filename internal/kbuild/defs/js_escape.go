package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "GlobalEscape", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "escape"}}, Build: globalEscape})
	kbuild.Register(kbuild.Def{Name: "GlobalUnescape", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "unescape"}}, Build: globalUnescape})
}

// escapeKeep is whether ASCII byte c stays as it is in escape: a letter, a digit or one of @*_+-./.
func escapeKeep(b *kbuild.B, c kbuild.V) kbuild.C {
	in := func(lo, hi byte) kbuild.C { return b.LeU(b.Sub(c, b.Const(uint64(lo))), b.Const(uint64(hi-lo))) }
	is := func(xs ...byte) kbuild.C {
		cs := make([]kbuild.C, len(xs))
		for i, x := range xs {
			cs[i] = b.Eq(c, b.Const(uint64(x)))
		}
		return b.Or2(cs...)
	}
	lower := b.Or(c, b.Const(0x20))
	return b.Or2(in('0', '9'), b.LeU(b.Sub(lower, b.Const('a')), b.Const('z'-'a')), is('@', '*', '_', '+', '-', '.', '/'))
}

// globalEscape is escape(string) (B.2.1.1): each code unit kept, or %XX below U+0100, or %uXXXX, the
// hex digits upper-case; a character past U+FFFF is its two surrogates.
func globalEscape(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { answerUndefinedString(b) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	n := b.Load32(s, cellBody)
	out, i, k := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(k.Get(), b.Const(4095))), b.Poll)
		cp, w := decodeAt(b, s, i.Get())
		add := b.Var(b.Const(6))
		b.If(b.Eq(w, b.Const(4)), func() { add.Set(b.Const(12)) })
		b.If(b.LtU(cp, b.Const(256)), func() { add.Set(b.Const(3)) })
		b.If(b.And2(b.Eq(w, b.Const(1)), escapeKeep(b, cp)), func() { add.Set(b.Const(1)) })
		out.Set(b.Add(out.Get(), add.Get()))
		i.Set(b.Add(i.Get(), w))
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
	b.If(b.Eq(out.Get(), n), func() { b.AnswerKind(value.KindString, s) })
	b.If(b.GtU(out.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, out.Get(), b.Eq(b.Const(0), b.Const(0)))
	s2 := jsStrAgain(b, b.Arg(0))
	at := b.Var(b.Add(d, b.Const(strBytes)))
	hex := func(x kbuild.V, digits int) {
		for k := 0; k < digits; k++ {
			b.Store8(at.Get(), int32(k), hexUpper(b, b.And(b.ShrU(x, uint8(4*(digits-1-k))), b.Const(15))))
		}
		at.Set(b.Add(at.Get(), b.Const(uint64(digits))))
	}
	unit := func(u kbuild.V) {
		b.Store8(at.Get(), 0, b.Const('%'))
		b.Store8(at.Get(), 1, b.Const('u'))
		at.Set(b.Add(at.Get(), b.Const(2)))
		hex(u, 4)
	}
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), n), l.Break)
		cp, w := decodeAt(b, s2, j.Get())
		b.IfElse(b.And2(b.Eq(w, b.Const(1)), escapeKeep(b, cp)), func() {
			b.Store8(at.Get(), 0, cp)
			at.Set(b.Add(at.Get(), b.Const(1)))
		}, func() {
			b.IfElse(b.LtU(cp, b.Const(256)), func() {
				b.Store8(at.Get(), 0, b.Const('%'))
				at.Set(b.Add(at.Get(), b.Const(1)))
				hex(cp, 2)
			}, func() {
				b.IfElse(b.Eq(w, b.Const(4)), func() {
					t := b.Sub(cp, b.Const(0x10000))
					unit(b.Or(b.Const(0xD800), b.ShrU(t, 10)))
					unit(b.Or(b.Const(0xDC00), b.And(t, b.Const(0x3ff))))
				}, func() { unit(cp) })
			})
		})
		j.Set(b.Add(j.Get(), w))
	})
	b.AnswerKind(value.KindString, d)
}

// globalUnescape is unescape(string) (B.2.1.2): each %uXXXX the code unit it stands for and each %XX
// the one below U+0100, any other % as it is; a high surrogate the next code unit pairs with, escaped
// or not, makes one four-byte character with it. A string with no % is itself.
func globalUnescape(b *kbuild.B) {
	b.If(b.Zero(b.Argc()), func() { answerUndefinedString(b) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	n := b.Load32(s, cellBody)
	src := b.Add(s, b.Const(strBytes))
	first := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(first.Get(), n), l.Break)
		b.If(b.Zero(b.And(first.Get(), b.Const(4095))), b.Poll)
		b.If(b.Eq(b.Load8(b.Add(src, first.Get()), 0), b.Const('%')), l.Break)
		first.Set(b.Add(first.Get(), b.Const(1)))
	})
	b.If(b.GeU(first.Get(), n), func() { b.AnswerKind(value.KindString, s) })
	// The output is no longer than the input: an escape's unit takes at most half its bytes. Whether
	// it is ASCII is known at its end.
	d := allocStr(b, n, b.Ne(b.Const(0), b.Const(0)))
	s2 := jsStrAgain(b, b.Arg(0))
	src2 := b.Add(s2, b.Const(strBytes))
	dst := b.Add(d, b.Const(strBytes))
	copyBytes(b, dst, src2, first.Get())
	at := b.Var(b.Add(dst, first.Get()))
	i, k := b.Var(first.Get()), b.Var(b.Const(0))
	high, ascii := b.Var(b.Const(0)), b.Var(b.Const(1))
	// A high surrogate the copied part ends with pairs with what the first escape stands for.
	b.If(b.GeU(first.Get(), b.Const(3)), func() {
		lead := b.Sub(first.Get(), b.Const(3))
		b.If(b.Eq(b.Load8(b.Add(src2, lead), 0), b.Const(0xED)), func() {
			cp, _ := decodeAt(b, s2, lead)
			b.If(b.And2(b.GeU(cp, b.Const(0xD800)), b.LtU(cp, b.Const(0xDC00))), func() { high.Set(cp) })
		})
	})
	hexAt := func(off int32) kbuild.V { return hexValue(b, b.Load8(b.Add(src2, i.Get()), off)) }
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(k.Get(), b.Const(4095))), b.Poll)
		k.Set(b.Add(k.Get(), b.Const(1)))
		u, w := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.IfElse(b.Eq(b.Load8(b.Add(src2, i.Get()), 0), b.Const('%')), func() {
			u.Set(b.Const('%'))
			w.Set(b.Const(1))
			left := b.Sub(n, i.Get())
			b.IfElse(b.And2(b.GeU(left, b.Const(6)), b.Eq(b.Load8(b.Add(src2, i.Get()), 1), b.Const('u'))), func() {
				h1, h2, h3, h4 := hexAt(2), hexAt(3), hexAt(4), hexAt(5)
				b.If(b.LtU(b.Or(b.Or(h1, h2), b.Or(h3, h4)), b.Const(16)), func() {
					u.Set(b.Or(b.Or(b.Shl(h1, 12), b.Shl(h2, 8)), b.Or(b.Shl(h3, 4), h4)))
					w.Set(b.Const(6))
				})
			}, func() {
				b.If(b.GeU(left, b.Const(3)), func() {
					h1, h2 := hexAt(1), hexAt(2)
					b.If(b.LtU(b.Or(h1, h2), b.Const(16)), func() {
						u.Set(b.Or(b.Shl(h1, 4), h2))
						w.Set(b.Const(3))
					})
				})
			})
		}, func() {
			cp, cw := decodeAt(b, s2, i.Get())
			u.Set(cp)
			w.Set(cw)
		})
		b.If(b.GeU(u.Get(), b.Const(0x80)), func() { ascii.Set(b.Const(0)) })
		next := b.Var(b.Const(0))
		b.IfElse(b.And2(b.NonZero(high.Get()), b.LtU(u.Get(), b.Const(0x10000)), b.Eq(b.And(u.Get(), b.Const(0xFC00)), b.Const(0xDC00))), func() {
			b.Store32(b.Sub(at.Get(), b.Const(3)), 0, fourBytes(b, pairCode(b, high.Get(), u.Get())))
			at.Set(b.Add(at.Get(), b.Const(1)))
		}, func() {
			b.IfElse(b.GeU(u.Get(), b.Const(0x10000)), func() {
				b.Store32(at.Get(), 0, fourBytes(b, u.Get()))
				at.Set(b.Add(at.Get(), b.Const(4)))
			}, func() {
				at.Set(b.Add(at.Get(), putUnit(b, at.Get(), u.Get())))
				b.If(b.Eq(b.And(u.Get(), b.Const(0xFC00)), b.Const(0xD800)), func() { next.Set(u.Get()) })
			})
		})
		high.Set(next.Get())
		i.Set(b.Add(i.Get(), w.Get()))
	})
	m := b.Sub(at.Get(), dst)
	b.If(b.Ne(m, n), func() { shrinkStr(b, d, m) })
	b.IfElse(b.NonZero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiYes) }, func() { markASCII(b, d, value.StrAsciiNo) })
	b.AnswerKind(value.KindString, d)
}
