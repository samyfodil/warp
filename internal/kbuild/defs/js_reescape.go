package defs

import (
	"unicode"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "RegExpEscape", Core: true, JS: []kbuild.Binding{{Holder: "RegExp", Name: "escape"}}, Build: regExpEscape})
}

// Kinds of what RegExp.escape writes for a code point.
const (
	reCopy      = iota // the code point itself
	reBackslash        // a backslash before it, or a control escape
	reHex2             // \x and two hex digits
	reHex4             // \u and four hex digits
)

// reEscapeKind is what RegExp.escape writes for code point cp: \x for the first one when it is an
// ASCII letter or digit, a backslash before a syntax character or /, a control escape for TAB to CR,
// \x for the other punctuators and a white space below U+0100, \u for any other white space or line
// terminator and a lone surrogate, and else cp itself.
func reEscapeKind(b *kbuild.B, cp kbuild.V, first kbuild.C) kbuild.V {
	is := func(xs ...rune) kbuild.C {
		cs := make([]kbuild.C, len(xs))
		for i, x := range xs {
			cs[i] = b.Eq(cp, b.Const(uint64(x)))
		}
		return b.Or2(cs...)
	}
	in := func(lo, hi rune) kbuild.C { return b.LeU(b.Sub(cp, b.Const(uint64(lo))), b.Const(uint64(hi-lo))) }
	alnum := b.Or2(in('0', '9'), in('a', 'z'), in('A', 'Z'))
	space := []kbuild.C{is(0x2028, 0x2029, 0xFEFF), in(0xD800, 0xDFFF)}
	for _, r := range unicode.Zs.R16 {
		for c := rune(r.Lo); c <= rune(r.Hi); c += rune(r.Stride) {
			if c >= 0x100 {
				space = append(space, is(c))
			}
		}
	}
	kind := b.Var(b.Const(reCopy))
	b.If(b.Or2(space...), func() { kind.Set(b.Const(reHex4)) })
	b.If(is(',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', '`', '"', ' ', 0xA0), func() { kind.Set(b.Const(reHex2)) })
	b.If(b.Or2(is('^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '/'), in(0x09, 0x0D)), func() { kind.Set(b.Const(reBackslash)) })
	b.If(b.And2(first, alnum), func() { kind.Set(b.Const(reHex2)) })
	return kind.Get()
}

// reEscapeBytes is the bytes of an escape of kind k of a code point of w bytes.
func reEscapeBytes(b *kbuild.B, k, w kbuild.V) kbuild.V {
	n := b.Var(w)
	for kind, bytes := range []uint64{reBackslash: 2, reHex2: 4, reHex4: 6} {
		if bytes != 0 {
			b.If(b.Eq(k, b.Const(uint64(kind))), func() { n.Set(b.Const(bytes)) })
		}
	}
	return n.Get()
}

// regExpEscape is RegExp.escape(S): S with each code point reEscapeKind escapes escaped. A string
// that needs no escape is itself; any other argument is a TypeError.
func regExpEscape(b *kbuild.B) {
	notString := func() { b.Raise("TypeError", "RegExp.escape: argument is not a string") }
	b.If(b.Zero(b.Argc()), notString)
	b.If(b.Ne(b.Arg(0).Kind, b.Const(value.KindString)), notString)
	s := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	n := b.Load32(s, cellBody)
	out, i, ascii := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(i.Get(), b.Const(4095))), b.Poll)
		cp, w := decodeAt(b, s, i.Get())
		k := reEscapeKind(b, cp, b.Zero(i.Get()))
		b.If(b.And2(b.Eq(k, b.Const(reCopy)), b.GtU(w, b.Const(1))), func() { ascii.Set(b.Const(0)) })
		out.Set(b.Add(out.Get(), reEscapeBytes(b, k, w)))
		i.Set(b.Add(i.Get(), w))
	})
	b.If(b.Eq(out.Get(), n), func() { b.AnswerKind(value.KindString, s) })
	b.If(b.GtU(out.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, out.Get(), b.NonZero(ascii.Get()))
	s2 := jsStrAgain(b, b.Arg(0))
	at := b.Var(b.Add(d, b.Const(strBytes)))
	put := func(cs ...kbuild.V) {
		for k, c := range cs {
			b.Store8(at.Get(), int32(k), c)
		}
		at.Set(b.Add(at.Get(), b.Const(uint64(len(cs)))))
	}
	hex := func(x kbuild.V, k uint8) kbuild.V { return hexLower(b, b.And(b.ShrU(x, k), b.Const(15))) }
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), n), l.Break)
		cp, w := decodeAt(b, s2, j.Get())
		k := reEscapeKind(b, cp, b.Zero(j.Get()))
		b.If(b.Eq(k, b.Const(reHex4)), func() { put(b.Const('\\'), b.Const('u'), hex(cp, 12), hex(cp, 8), hex(cp, 4), hex(cp, 0)) })
		b.If(b.Eq(k, b.Const(reHex2)), func() { put(b.Const('\\'), b.Const('x'), hex(cp, 4), hex(cp, 0)) })
		b.If(b.Eq(k, b.Const(reBackslash)), func() {
			c := b.Var(cp)
			for i, letter := range "tnvfr" {
				b.If(b.Eq(cp, b.Const(uint64(0x09+i))), func() { c.Set(b.Const(uint64(letter))) })
			}
			put(b.Const('\\'), c.Get())
		})
		b.If(b.Eq(k, b.Const(reCopy)), func() {
			copyBytes(b, at.Get(), b.Add(b.Add(s2, j.Get()), b.Const(strBytes)), w)
			at.Set(b.Add(at.Get(), w))
		})
		j.Set(b.Add(j.Get(), w))
	})
	b.AnswerKind(value.KindString, d)
}
