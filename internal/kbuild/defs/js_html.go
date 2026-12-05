package defs

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	for _, d := range []struct{ name, fn, tag, attr string }{
		{"StringAnchor", "anchor", "a", "name"},
		{"StringBig", "big", "big", ""},
		{"StringBlink", "blink", "blink", ""},
		{"StringBold", "bold", "b", ""},
		{"StringFixed", "fixed", "tt", ""},
		{"StringFontcolor", "fontcolor", "font", "color"},
		{"StringFontsize", "fontsize", "font", "size"},
		{"StringItalics", "italics", "i", ""},
		{"StringLink", "link", "a", "href"},
		{"StringSmall", "small", "small", ""},
		{"StringStrike", "strike", "strike", ""},
		{"StringSub", "sub", "sub", ""},
		{"StringSup", "sup", "sup", ""},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "String.prototype", Name: d.fn}},
			Build: func(b *kbuild.B) { stringHTML(b, d.tag, d.attr) }})
	}
}

// putConst writes the constant bytes of text at arena offset p; it is the end of what it wrote.
func putConst(b *kbuild.B, p kbuild.V, text string) kbuild.V {
	for i := 0; i < len(text); i++ {
		b.Store8(p, int32(i), b.Const(uint64(text[i])))
	}
	return b.Add(p, b.Const(uint64(len(text))))
}

// stringHTML is an Annex B CreateHTML method: this string between <tag> and </tag>, with attr (when
// it has one) set to ToString of the first argument, each of its double quotes written as &quot;,
// polling after each byte of it. A missing argument is "undefined".
func stringHTML(b *kbuild.B, tag, attr string) {
	s := jsThisStr(b)
	open := "<" + tag
	fixed := uint64(len(open) + 1 + len("</"+tag+">"))
	undef, quotes := b.Var(b.Const(0)), b.Var(b.Const(0))
	vcell, vlen := b.Var(b.Const(0)), b.Var(b.Const(0))
	ascii := b.Var(b.Const(1))
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(0)) })
	if attr != "" {
		open += " " + attr + `="`
		fixed += uint64(len(" "+attr+`="`) + 1)
		undefined := func() {
			undef.Set(b.Const(1))
			vlen.Set(b.Const(uint64(len("undefined"))))
		}
		b.If(b.Zero(b.Argc()), undefined)
		b.If(b.Zero(undef.Get()), func() {
			a := b.Arg(0)
			b.If(b.Eq(a.Kind, b.Const(value.KindUndefined)), undefined)
		})
		b.If(b.Zero(undef.Get()), func() {
			c := jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
			vcell.Set(c)
			vlen.Set(b.Load32(c, cellBody))
			b.If(b.Ne(asciiState(b, c), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(0)) })
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), vlen.Get()), l.Break)
				b.If(b.Eq(b.Load8(b.Add(vcell.Get(), i.Get()), strBytes), b.Const('"')), func() {
					quotes.Set(b.Add(quotes.Get(), b.Const(1)))
				})
				i.Set(b.Add(i.Get(), b.Const(1)))
				b.Poll()
			})
		})
	}
	extra := b.Mul(quotes.Get(), b.Const(5))
	total := b.Add(b.Add(b.Add(b.Load32(s, cellBody), vlen.Get()), extra), b.Const(fixed))
	b.If(b.GtU(total, b.Const(value.MaxStringLength)), func() {
		units := b.Var(b.Add(unitLen(b, jsThisAgain(b)), b.Const(fixed)))
		units.Set(b.Add(units.Get(), extra))
		b.IfElse(b.NonZero(undef.Get()), func() { units.Set(b.Add(units.Get(), vlen.Get())) }, func() {
			units.Set(b.Add(units.Get(), unitLen(b, jsStrAgain(b, b.Arg(0)))))
		})
		b.If(b.GtU(units.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	d := allocStr(b, total, b.NonZero(ascii.Get()))
	b.If(b.Zero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiNo) })
	p := b.Var(putConst(b, b.Add(d, b.Const(strBytes)), open))
	if attr != "" {
		b.IfElse(b.NonZero(undef.Get()), func() {
			b.Store64(p.Get(), 0, b.Const(binary.LittleEndian.Uint64([]byte("undefine"))))
			b.Store8(p.Get(), 8, b.Const('d'))
			p.Set(b.Add(p.Get(), b.Const(9)))
		}, func() {
			v := jsStrAgain(b, b.Arg(0))
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), b.Load32(v, cellBody)), l.Break)
				c := b.Load8(b.Add(v, i.Get()), strBytes)
				b.IfElse(b.Eq(c, b.Const('"')), func() { p.Set(putConst(b, p.Get(), "&quot;")) }, func() {
					b.Store8(p.Get(), 0, c)
					p.Set(b.Add(p.Get(), b.Const(1)))
				})
				i.Set(b.Add(i.Get(), b.Const(1)))
				b.Poll()
			})
		})
		p.Set(putConst(b, p.Get(), `"`))
	}
	p.Set(putConst(b, p.Get(), ">"))
	this := jsThisAgain(b)
	p.Set(copyBytes(b, p.Get(), b.Add(this, b.Const(strBytes)), b.Load32(this, cellBody)))
	putConst(b, p.Get(), "</"+tag+">")
	b.AnswerKind(value.KindString, d)
}
