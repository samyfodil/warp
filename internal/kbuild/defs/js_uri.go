package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "GlobalEncodeURI", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "encodeURI"}},
		Build: func(b *kbuild.B) { uriEncode(b, false) }})
	kbuild.Register(kbuild.Def{Name: "GlobalEncodeURIComponent", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "encodeURIComponent"}},
		Build: func(b *kbuild.B) { uriEncode(b, true) }})
	kbuild.Register(kbuild.Def{Name: "GlobalDecodeURI", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "decodeURI"}},
		Build: func(b *kbuild.B) { uriDecode(b, false) }})
	kbuild.Register(kbuild.Def{Name: "GlobalDecodeURIComponent", Core: true, JS: []kbuild.Binding{{Holder: "globalThis", Name: "decodeURIComponent"}},
		Build: func(b *kbuild.B) { uriDecode(b, true) }})
}

// uriKeep is whether byte c stays as it is: an ASCII letter or digit or one of -_.!~*'() for a
// component; for a URI anything printable in ASCII but "%<>[\]^`{|} and space.
func uriKeep(b *kbuild.B, c kbuild.V, component bool) kbuild.C {
	is := func(xs ...byte) kbuild.C {
		cs := make([]kbuild.C, len(xs))
		for i, x := range xs {
			cs[i] = b.Eq(c, b.Const(uint64(x)))
		}
		return b.Or2(cs...)
	}
	in := func(lo, hi byte) kbuild.C { return b.LeU(b.Sub(c, b.Const(uint64(lo))), b.Const(uint64(hi-lo))) }
	if !component {
		return b.And2(in('!', '~'), b.NotC(b.Or2(is('"', '%', '<', '>', '`'), in('[', '^'), in('{', '}'))))
	}
	lower := b.Or(c, b.Const(0x20))
	return b.Or2(in('0', '9'), b.LeU(b.Sub(lower, b.Const('a')), b.Const('z'-'a')), is('!', '\'', '(', ')', '*', '-', '.', '_', '~'))
}

// hexUpper is the upper-case hex digit of x, below 16.
func hexUpper(b *kbuild.B, x kbuild.V) kbuild.V {
	c := b.Var(b.Add(x, b.Const('0')))
	b.If(b.GeU(x, b.Const(10)), func() { c.Set(b.Add(x, b.Const('A'-10))) })
	return c.Get()
}

// answerUndefinedString answers "undefined", a new string.
func answerUndefinedString(b *kbuild.B) {
	answerConstString(b, "undefined")
}

// uriEncode is encodeURI and encodeURIComponent: each byte of the string's UTF-8 that is not kept
// (uriKeep) as %XX, a lone surrogate a URIError. The string is a WTF-8 one: a pair is one four-byte
// character, a lone surrogate three bytes from ED A0. A missing argument is "undefined", which
// encodes as itself.
func uriEncode(b *kbuild.B, component bool) {
	b.If(b.Zero(b.Argc()), func() { answerUndefinedString(b) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	n := b.Load32(s, cellBody)
	src := b.Add(s, b.Const(strBytes))
	out := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(i.Get(), b.Const(4095))), b.Poll)
		c := b.Load8(b.Add(src, i.Get()), 0)
		b.IfElse(b.And2(b.LtU(c, b.Const(0x80)), uriKeep(b, c, component)), func() { out.Set(b.Add(out.Get(), b.Const(1))) }, func() {
			b.If(b.And2(b.Eq(c, b.Const(0xed)), b.GeU(b.Load8(b.Add(src, i.Get()), 1), b.Const(0xa0))), func() { b.Raise("URIError", "URI malformed") })
			out.Set(b.Add(out.Get(), b.Const(3)))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Eq(out.Get(), n), func() { b.AnswerKind(value.KindString, s) })
	b.If(b.GtU(out.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, out.Get(), b.Eq(b.Const(0), b.Const(0)))
	src2 := b.Add(jsStrAgain(b, b.Arg(0)), b.Const(strBytes))
	at := b.Var(b.Add(d, b.Const(strBytes)))
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), n), l.Break)
		c := b.Load8(b.Add(src2, j.Get()), 0)
		b.IfElse(b.And2(b.LtU(c, b.Const(0x80)), uriKeep(b, c, component)), func() {
			b.Store8(at.Get(), 0, c)
			at.Set(b.Add(at.Get(), b.Const(1)))
		}, func() {
			b.Store8(at.Get(), 0, b.Const('%'))
			b.Store8(at.Get(), 1, hexUpper(b, b.ShrU(c, 4)))
			b.Store8(at.Get(), 2, hexUpper(b, b.And(c, b.Const(15))))
			at.Set(b.Add(at.Get(), b.Const(3)))
		})
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, d)
}

// hexValue is the value of hex digit byte c, 16 for any other byte.
func hexValue(b *kbuild.B, c kbuild.V) kbuild.V {
	v := b.Var(b.Const(16))
	b.If(b.LeU(b.Sub(c, b.Const('0')), b.Const(9)), func() { v.Set(b.Sub(c, b.Const('0'))) })
	lower := b.Or(c, b.Const(0x20))
	b.If(b.LeU(b.Sub(lower, b.Const('a')), b.Const(5)), func() { v.Set(b.Sub(lower, b.Const('a'-10))) })
	return v.Get()
}

// uriOctet is the byte %XX at src+i stands for, 256 when it is no % and two hex digits within n.
func uriOctet(b *kbuild.B, src, i, n kbuild.V) kbuild.V {
	v := b.Var(b.Const(256))
	b.If(b.LtU(b.Add(i, b.Const(2)), n), func() {
		p := b.Add(src, i)
		b.If(b.Eq(b.Load8(p, 0), b.Const('%')), func() {
			hi, lo := hexValue(b, b.Load8(p, 1)), hexValue(b, b.Load8(p, 2))
			b.If(b.And2(b.LtU(hi, b.Const(16)), b.LtU(lo, b.Const(16))), func() { v.Set(b.Or(b.Shl(hi, 4), lo)) })
		})
	})
	return v.Get()
}

// uriDecode is decodeURI and decodeURIComponent: each %XX escape the byte it stands for, a byte
// from 0x80 the first of a UTF-8 character of two to four escaped bytes (no overlong form, no
// surrogate, none past U+10FFFF); anything else a URIError. decodeURI keeps an escape of one of
// ;/?:@&=+$,# as it is. Any byte that is no escape is copied.
func uriDecode(b *kbuild.B, component bool) {
	b.If(b.Zero(b.Argc()), func() { answerUndefinedString(b) })
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	n := b.Load32(s, cellBody)
	src := b.Add(s, b.Const(strBytes))
	first := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(first.Get(), n), l.Break)
		b.If(b.Eq(b.Load8(b.Add(src, first.Get()), 0), b.Const('%')), l.Break)
		first.Set(b.Add(first.Get(), b.Const(1)))
	})
	b.If(b.GeU(first.Get(), n), func() { b.AnswerKind(value.KindString, s) })
	ascii := b.Var(b.Const(0))
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(1)) })
	d := allocStr(b, n, b.Eq(b.Const(0), b.Const(0)))
	src2 := b.Add(jsStrAgain(b, b.Arg(0)), b.Const(strBytes))
	dst := b.Add(d, b.Const(strBytes))
	copyBytes(b, dst, src2, first.Get())
	at := b.Var(b.Add(dst, first.Get()))
	i := b.Var(first.Get())
	bad := func() { b.Raise("URIError", "URI malformed") }
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(i.Get(), b.Const(4095))), b.Poll)
		c := b.Load8(b.Add(src2, i.Get()), 0)
		b.If(b.Ne(c, b.Const('%')), func() {
			b.Store8(at.Get(), 0, c)
			at.Set(b.Add(at.Get(), b.Const(1)))
			i.Set(b.Add(i.Get(), b.Const(1)))
			l.Continue()
		})
		b0 := uriOctet(b, src2, i.Get(), n)
		b.If(b.Eq(b0, b.Const(256)), bad)
		b.If(b.LtU(b0, b.Const(0x80)), func() {
			if !component {
				reserved := make([]kbuild.C, 0, 11)
				for _, r := range ";/?:@&=+$,#" {
					reserved = append(reserved, b.Eq(b0, b.Const(uint64(r))))
				}
				b.If(b.Or2(reserved...), func() {
					p := b.Add(src2, i.Get())
					b.Store8(at.Get(), 0, b.Load8(p, 0))
					b.Store8(at.Get(), 1, b.Load8(p, 1))
					b.Store8(at.Get(), 2, b.Load8(p, 2))
					at.Set(b.Add(at.Get(), b.Const(3)))
					i.Set(b.Add(i.Get(), b.Const(3)))
					l.Continue()
				})
			}
			b.Store8(at.Get(), 0, b0)
			at.Set(b.Add(at.Get(), b.Const(1)))
			i.Set(b.Add(i.Get(), b.Const(3)))
			l.Continue()
		})
		// lo and hi bound the second byte: E0 and F0 forbid the overlong forms, ED the surrogates,
		// F4 what is past U+10FFFF.
		count, lo, hi := b.Var(b.Const(0)), b.Var(b.Const(0x80)), b.Var(b.Const(0xbf))
		b.If(b.LeU(b.Sub(b0, b.Const(0xc2)), b.Const(0xdf-0xc2)), func() { count.Set(b.Const(2)) })
		b.If(b.LeU(b.Sub(b0, b.Const(0xe0)), b.Const(0xef-0xe0)), func() { count.Set(b.Const(3)) })
		b.If(b.LeU(b.Sub(b0, b.Const(0xf0)), b.Const(0xf4-0xf0)), func() { count.Set(b.Const(4)) })
		b.If(b.Zero(count.Get()), bad)
		b.If(b.Eq(b0, b.Const(0xe0)), func() { lo.Set(b.Const(0xa0)) })
		b.If(b.Eq(b0, b.Const(0xed)), func() { hi.Set(b.Const(0x9f)) })
		b.If(b.Eq(b0, b.Const(0xf0)), func() { lo.Set(b.Const(0x90)) })
		b.If(b.Eq(b0, b.Const(0xf4)), func() { hi.Set(b.Const(0x8f)) })
		k := b.Var(b.Const(1))
		b.Loop(func(l2 *kbuild.Loop) {
			b.If(b.GeU(k.Get(), count.Get()), l2.Break)
			bk := uriOctet(b, src2, b.Add(i.Get(), b.Mul(k.Get(), b.Const(3))), n)
			b.If(b.Eq(k.Get(), b.Const(1)), func() {
				b.If(b.Or2(b.LtU(bk, lo.Get()), b.GtU(bk, hi.Get())), bad)
			})
			b.If(b.NotC(b.LeU(b.Sub(bk, b.Const(0x80)), b.Const(0x3f))), bad)
			k.Set(b.Add(k.Get(), b.Const(1)))
		})
		m := b.Var(b.Const(0))
		b.Loop(func(l2 *kbuild.Loop) {
			b.If(b.GeU(m.Get(), count.Get()), l2.Break)
			b.Store8(at.Get(), 0, uriOctet(b, src2, b.Add(i.Get(), b.Mul(m.Get(), b.Const(3))), n))
			at.Set(b.Add(at.Get(), b.Const(1)))
			m.Set(b.Add(m.Get(), b.Const(1)))
		})
		ascii.Set(b.Const(0))
		i.Set(b.Add(i.Get(), b.Mul(count.Get(), b.Const(3))))
	})
	b.If(b.Zero(ascii.Get()), func() { b.Store8(d, strAux, b.And(b.Load8(d, strAux), b.Const(^uint64(value.StrAsciiMask)&0xff))) })
	shrinkStr(b, d, b.Sub(at.Get(), dst))
	b.AnswerKind(value.KindString, d)
}
