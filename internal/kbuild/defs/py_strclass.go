package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	digit := func(b *kbuild.B, c kbuild.V) kbuild.C { return inRange(b, c, '0', 10) }
	alpha := func(b *kbuild.B, c kbuild.V) kbuild.C { return inRange(b, b.Or(c, b.Const(0x20)), 'a', 26) }
	all := func(name string, ascii func(b *kbuild.B, c kbuild.V) kbuild.C, mask uint64, empty bool) {
		kbuild.Register(kbuild.Def{Name: "PyStr" + upperFirst(name), Core: true, Py: []kbuild.Binding{{Holder: "str", Name: name}},
			Build: func(b *kbuild.B) { pyStrIsAll(b, name, ascii, mask, empty) }})
	}
	all("isdigit", digit, unicodedb.FlagDigit, false)
	all("isdecimal", digit, unicodedb.FlagDecimal, false)
	all("isnumeric", digit, unicodedb.FlagNumeric, false)
	all("isalpha", alpha, unicodedb.FlagAlpha, false)
	all("isalnum", func(b *kbuild.B, c kbuild.V) kbuild.C { return b.Or2(digit(b, c), alpha(b, c)) },
		unicodedb.FlagAlpha|unicodedb.FlagDecimal|unicodedb.FlagDigit|unicodedb.FlagNumeric, false)
	all("isspace", pySpace, unicodedb.FlagSpace, false)
	all("isprintable", func(b *kbuild.B, c kbuild.V) kbuild.C { return inRange(b, c, 0x20, 0x7f-0x20) }, unicodedb.FlagPrintable, true)
	kbuild.Register(kbuild.Def{Name: "PyStrIsascii", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "isascii"}}, Build: pyStrIsASCII})
	kbuild.Register(kbuild.Def{Name: "PyStrIsupper", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "isupper"}},
		Build: func(b *kbuild.B) { pyStrCased(b, "isupper", 'A', 'a', unicodedb.FlagUpper, unicodedb.FlagLower) }})
	kbuild.Register(kbuild.Def{Name: "PyStrIslower", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "islower"}},
		Build: func(b *kbuild.B) { pyStrCased(b, "islower", 'a', 'A', unicodedb.FlagLower, unicodedb.FlagUpper) }})
	kbuild.Register(kbuild.Def{Name: "PyStrIstitle", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "istitle"}}, Build: pyStrIsTitle})
	kbuild.Register(kbuild.Def{Name: "PyStrIsidentifier", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "isidentifier"}}, Build: pyStrIsIdentifier})
	for _, m := range []struct {
		name string
		mode caseMode
	}{{"lower", caseLower}, {"upper", caseUpper}, {"casefold", caseFold}, {"swapcase", caseSwap}, {"capitalize", caseCapitalize}, {"title", caseTitle}} {
		kbuild.Register(kbuild.Def{Name: "PyStr" + upperFirst(m.name), Core: true, Py: []kbuild.Binding{{Holder: "str", Name: m.name}},
			Build: func(b *kbuild.B) { pyStrCaseMap(b, m.name, m.mode) }})
	}
	for _, m := range []struct {
		name  string
		align byte
	}{{"ljust", '<'}, {"rjust", '>'}, {"center", '^'}} {
		kbuild.Register(kbuild.Def{Name: "PyStr" + upperFirst(m.name), Core: true, Py: []kbuild.Binding{{Holder: "str", Name: m.name}},
			Build: func(b *kbuild.B) { pyStrPad(b, m.name, m.align) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyStrZfill", Core: true, Py: []kbuild.Binding{{Holder: "str", Name: "zfill"}}, Build: pyStrZfill})
}

func upperFirst(s string) string { return string(s[0]-'a'+'A') + s[1:] }

// pyStrNoArgs is the flat cell of the receiver of a str method that takes no arguments, a call of
// any other length raising as CPython's argument clinic does.
func pyStrNoArgs(b *kbuild.B, name string) kbuild.V {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(1)), func() {
		b.Raise("TypeError", "str."+name+"() takes no arguments (%d given)", b.Sub(argc, b.Const(1)))
	})
	p := b.Arg(0)
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), b.Decline)
	return flatString(b, b.And(p.Payload, b.Const(0xffffffff)))
}

// pyDecode is the code point of the (WTF-8) character at byte p of a flat str cell, and its size.
func pyDecode(b *kbuild.B, p kbuild.V) (kbuild.V, kbuild.V) {
	c := b.Load8(p, strBytes)
	cp, size := b.Var(c), b.Var(b.Const(1))
	cont := func(k int32) kbuild.V { return b.And(b.Load8(p, strBytes+k), b.Const(0x3f)) }
	b.If(b.GeU(c, b.Const(0xc0)), func() {
		b.IfElse(b.LtU(c, b.Const(0xe0)), func() {
			cp.Set(b.Or(b.Shl(b.And(c, b.Const(0x1f)), 6), cont(1)))
			size.Set(b.Const(2))
		}, func() {
			b.IfElse(b.LtU(c, b.Const(0xf0)), func() {
				cp.Set(b.Or(b.Or(b.Shl(b.And(c, b.Const(0x0f)), 12), b.Shl(cont(1), 6)), cont(2)))
				size.Set(b.Const(3))
			}, func() {
				cp.Set(b.Or(b.Or(b.Or(b.Shl(b.And(c, b.Const(0x07)), 18), b.Shl(cont(1), 12)), b.Shl(cont(2), 6)), cont(3)))
				size.Set(b.Const(4))
			})
		})
	})
	return cp.Get(), size.Get()
}

// pyUniFlags is the flags of code point cp in the Unicode table tab (unicodedb.TableLayout).
func pyUniFlags(b *kbuild.B, tab, cp kbuild.V) kbuild.V {
	_, records, _, _ := unicodedb.TableLayout()
	return b.Load32(pyUniRecord(b, tab, cp), int32(records))
}

// pyUniRecord is the address, less the records' offset (unicodedb.TableLayout), of code point cp's
// record in the Unicode table tab.
func pyUniRecord(b *kbuild.B, tab, cp kbuild.V) kbuild.V {
	stage2, _, _, _ := unicodedb.TableLayout()
	blk := b.Load16(b.Add(tab, b.Shl(b.ShrU(cp, unicodedb.TableShift), 1)), 0)
	idx := b.Load16(b.Add(tab, b.Shl(b.Or(b.Shl(blk, unicodedb.TableShift), b.And(cp, b.Const(1<<unicodedb.TableShift-1))), 1)), int32(stage2))
	return b.Add(tab, b.Shl(idx, unicodedb.TableRecordShift))
}

// pyStrWalk runs each on every code point of flat str cell s and the table's flags for it, in order.
func pyStrWalk(b *kbuild.B, s kbuild.V, each func(cp, flags kbuild.V)) {
	tab := b.Table(coreout.TableUnicode)
	n := b.Load32(s, cellBody)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		cp, size := pyDecode(b, b.Add(s, i.Get()))
		each(cp, pyUniFlags(b, tab, cp))
		i.Set(b.Add(i.Get(), size))
	})
}

// pyHas is whether flags holds any bit of mask.
func pyHas(b *kbuild.B, flags kbuild.V, mask uint64) kbuild.C {
	return b.NonZero(b.And(flags, b.Const(mask)))
}

// pyStrIsAll is a str predicate: whether every character's flags hold a bit of mask, empty answering
// for the empty str. An ASCII str is tested byte by byte (ascii) and needs no table; the first
// non-ASCII byte sends the str to the Unicode table.
func pyStrIsAll(b *kbuild.B, name string, ascii func(b *kbuild.B, c kbuild.V) kbuild.C, mask uint64, empty bool) {
	s := pyStrNoArgs(b, name)
	n := b.Load32(s, cellBody)
	b.If(b.Zero(n), func() {
		if empty {
			answerBool(b, b.Const(1))
		} else {
			answerBool(b, b.Const(0))
		}
	})
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), func() {
		at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return b.Or2(nonASCII(b, c), b.NotC(ascii(b, c))) })
		b.If(b.Eq(at, n), func() {
			markASCII(b, s, value.StrAsciiYes)
			answerBool(b, b.Const(1))
		})
		b.If(b.NotC(nonASCII(b, b.Load8(b.Add(s, at), strBytes))), func() { answerBool(b, b.Const(0)) })
		markASCII(b, s, value.StrAsciiNo)
	})
	pyStrWalk(b, s, func(_, flags kbuild.V) {
		b.If(b.NotC(pyHas(b, flags, mask)), func() { answerBool(b, b.Const(0)) })
	})
	answerBool(b, b.Const(1))
}

// pyStrIsASCII is str.isascii.
func pyStrIsASCII(b *kbuild.B) {
	s := pyStrNoArgs(b, "isascii")
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() { answerBool(b, b.Const(1)) })
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), func() { answerBool(b, b.Const(0)) })
	at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return nonASCII(b, c) })
	b.If(b.Eq(at, b.Load32(s, cellBody)), func() {
		markASCII(b, s, value.StrAsciiYes)
		answerBool(b, b.Const(1))
	})
	markASCII(b, s, value.StrAsciiNo)
	answerBool(b, b.Const(0))
}

// pyStrCased is str.isupper (want 'A', other 'a') or str.islower: no character of the other case or
// a title case one, and one of its own (the flags own and other). Objects/unicodeobject.c's.
func pyStrCased(b *kbuild.B, name string, want, other, own, otherFlag uint64) {
	s := pyStrNoArgs(b, name)
	n := b.Load32(s, cellBody)
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), func() {
		at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return b.Or2(nonASCII(b, c), inRange(b, c, other, 26)) })
		b.If(b.Eq(at, n), func() {
			markASCII(b, s, value.StrAsciiYes)
			seen := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return inRange(b, c, want, 26) })
			b.If(b.Ne(seen, n), func() { answerBool(b, b.Const(1)) })
			answerBool(b, b.Const(0))
		})
		b.If(b.NotC(nonASCII(b, b.Load8(b.Add(s, at), strBytes))), func() { answerBool(b, b.Const(0)) })
		markASCII(b, s, value.StrAsciiNo)
	})
	cased := b.Var(b.Const(0))
	pyStrWalk(b, s, func(_, flags kbuild.V) {
		b.If(pyHas(b, flags, unicodedb.FlagTitle|otherFlag), func() { answerBool(b, b.Const(0)) })
		b.If(pyHas(b, flags, own), func() { cased.Set(b.Const(1)) })
	})
	answerBool(b, cased.Get())
}

// pyStrIsTitle is str.istitle: uppercase and titlecase characters only after uncased ones, lowercase
// only after cased ones, and at least one cased character.
func pyStrIsTitle(b *kbuild.B) {
	s := pyStrNoArgs(b, "istitle")
	cased, prev := b.Var(b.Const(0)), b.Var(b.Const(0))
	pyStrWalk(b, s, func(_, flags kbuild.V) {
		b.IfElse(pyHas(b, flags, unicodedb.FlagUpper|unicodedb.FlagTitle), func() {
			b.If(b.NonZero(prev.Get()), func() { answerBool(b, b.Const(0)) })
			prev.Set(b.Const(1))
			cased.Set(b.Const(1))
		}, func() {
			b.IfElse(pyHas(b, flags, unicodedb.FlagLower), func() {
				b.If(b.Zero(prev.Get()), func() { answerBool(b, b.Const(0)) })
				prev.Set(b.Const(1))
				cased.Set(b.Const(1))
			}, func() { prev.Set(b.Const(0)) })
		})
	})
	answerBool(b, cased.Get())
}

// pyStrIsIdentifier is str.isidentifier: XID_Start or '_', then XID_Continue. A str that starts
// with an ASCII letter or '_' and holds only ASCII is read byte by byte; the first non-ASCII byte
// sends it to the Unicode table.
func pyStrIsIdentifier(b *kbuild.B) {
	s := pyStrNoArgs(b, "isidentifier")
	n := b.Load32(s, cellBody)
	b.If(b.Zero(n), func() { answerBool(b, b.Const(0)) })
	word := func(c kbuild.V, digits bool) kbuild.C {
		cs := []kbuild.C{inRange(b, b.Or(c, b.Const(0x20)), 'a', 26), b.Eq(c, b.Const('_'))}
		if digits {
			cs = append(cs, inRange(b, c, '0', 10))
		}
		return b.Or2(cs...)
	}
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), func() {
		first := b.Load8(s, strBytes)
		b.If(b.And2(b.NotC(nonASCII(b, first)), b.NotC(word(first, false))), func() { answerBool(b, b.Const(0)) })
		b.If(b.NotC(nonASCII(b, first)), func() {
			at := asciiScan(b, s, b.Const(1), func(c kbuild.V) kbuild.C { return b.Or2(nonASCII(b, c), b.NotC(word(c, true))) })
			b.If(b.Eq(at, n), func() {
				markASCII(b, s, value.StrAsciiYes)
				answerBool(b, b.Const(1))
			})
			b.If(b.NotC(nonASCII(b, b.Load8(b.Add(s, at), strBytes))), func() { answerBool(b, b.Const(0)) })
		})
	})
	first := b.Var(b.Const(1))
	pyStrWalk(b, s, func(cp, flags kbuild.V) {
		b.IfElse(b.NonZero(first.Get()), func() {
			b.If(b.NotC(b.Or2(b.Eq(cp, b.Const('_')), pyHas(b, flags, unicodedb.FlagXIDStart))), func() { answerBool(b, b.Const(0)) })
			first.Set(b.Const(0))
		}, func() {
			b.If(b.NotC(pyHas(b, flags, unicodedb.FlagXIDContinue)), func() { answerBool(b, b.Const(0)) })
		})
	})
	answerBool(b, b.Const(1))
}

// A caseMode is one of the str methods that map every character (String.prototype.toLowerCase and
// toUpperCase are caseLower and caseUpper).
type caseMode int

const (
	caseLower caseMode = iota
	caseUpper
	caseFold
	caseSwap
	caseCapitalize
	caseTitle
)

// pyEncLen is the bytes of code point cp's (WTF-8) encoding.
func pyEncLen(b *kbuild.B, cp kbuild.V) kbuild.V {
	n := b.Var(b.Const(1))
	b.If(b.GeU(cp, b.Const(0x80)), func() { n.Set(b.Const(2)) })
	b.If(b.GeU(cp, b.Const(0x800)), func() { n.Set(b.Const(3)) })
	b.If(b.GeU(cp, b.Const(0x10000)), func() { n.Set(b.Const(4)) })
	return n.Get()
}

// pyEncode writes code point cp, of size bytes (pyEncLen), at p.
func pyEncode(b *kbuild.B, p, cp, size kbuild.V) {
	cont := func(k int32, shift uint8) {
		b.Store8(p, k, b.Or(b.And(b.ShrU(cp, shift), b.Const(0x3f)), b.Const(0x80)))
	}
	b.IfElse(b.Eq(size, b.Const(1)), func() { b.Store8(p, 0, cp) }, func() {
		b.IfElse(b.Eq(size, b.Const(2)), func() {
			b.Store8(p, 0, b.Or(b.ShrU(cp, 6), b.Const(0xc0)))
			cont(1, 0)
		}, func() {
			b.IfElse(b.Eq(size, b.Const(3)), func() {
				b.Store8(p, 0, b.Or(b.ShrU(cp, 12), b.Const(0xe0)))
				cont(1, 6)
				cont(2, 0)
			}, func() {
				b.Store8(p, 0, b.Or(b.ShrU(cp, 18), b.Const(0xf0)))
				cont(1, 12)
				cont(2, 6)
				cont(3, 0)
			})
		})
	})
}

// pyAsciiCaseMap answers str.lower or str.upper (flipping the letters from 'A' or 'a') of an ASCII
// str, a fresh str; any other str falls through, its classification recorded.
func pyAsciiCaseMap(b *kbuild.B, s, n kbuild.V, from uint64) {
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), func() {
		at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return nonASCII(b, c) })
		b.If(b.Eq(at, n), func() {
			markASCII(b, s, value.StrAsciiYes)
			d := pyAllocASCII(b, n)
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), n), l.Break)
				c := b.Var(b.Load8(b.Add(s, i.Get()), strBytes))
				b.If(inRange(b, c.Get(), from, 26), func() { c.Set(b.Xor(c.Get(), b.Const(0x20))) })
				b.Store8(b.Add(d, i.Get()), strBytes, c.Get())
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			b.AnswerKind(value.KindString, d)
		})
		markASCII(b, s, value.StrAsciiNo)
	})
}

// pyStrCaseMap is str.lower, upper, casefold, swapcase, capitalize or title (caseMapFull): always a
// fresh str.
func pyStrCaseMap(b *kbuild.B, name string, mode caseMode) {
	s := pyStrNoArgs(b, name)
	n := b.Load32(s, cellBody)
	b.If(b.Zero(n), func() { b.Answer(b.Arg(0).Kind, b.Arg(0).Payload) })
	switch mode {
	case caseLower, caseFold:
		pyAsciiCaseMap(b, s, n, 'A')
	case caseUpper:
		pyAsciiCaseMap(b, s, n, 'a')
	}
	out := caseMapFull(b, s, coreout.TableUnicode, mode, false, func(w, ascii kbuild.V) kbuild.V {
		aux := b.Var(b.Const(uint64(value.StrSlot)))
		b.If(b.NonZero(ascii), func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
		return pyNewStr(b, w, aux.Get())
	})
	b.AnswerKind(value.KindString, out)
}

// caseMapFull is the case mapping mode of flat string cell s by Unicode table table (CPython's or
// JavaScript's, in one layout), Objects/unicodeobject.c's
// full case mappings (the Unicode table's extension entries make one character several) and a
// capital sigma lowered to its final form where Final_Sigma says (handle_capital_sigma); a lone
// surrogate maps to itself. It runs the text twice: the first pass sizes the answer, which newStr
// then allocates (asking for room before anything is written) from its bytes and whether it is
// ASCII; the second pass writes it. With poll it polls after each character it maps or looks past.
func caseMapFull(b *kbuild.B, s kbuild.V, table coreout.Table, mode caseMode, poll bool, newStr func(w, ascii kbuild.V) kbuild.V) kbuild.V {
	_, records, exts, _ := unicodedb.TableLayout()
	tab := b.Table(table)
	pass, out, w, ascii := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1))
	i, prev := b.Var(b.Const(0)), b.Var(b.Const(0))
	c0, c1, c2 := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	rec := func(cp kbuild.V) kbuild.V { return pyUniRecord(b, tab, cp) }
	maybePoll := func() {
		if poll {
			b.Poll()
		}
	}
	// mapping is code point cp's full mapping by the extension number at extOff, else cp moved by
	// the simple delta at deltaOff.
	mapping := func(cp, r kbuild.V, extOff, deltaOff int32) {
		ext := b.Load16(r, int32(records)+extOff)
		b.IfElse(b.NonZero(ext), func() {
			e := b.Add(tab, b.Add(b.Shl(ext, 3), b.Shl(ext, 2)))
			c0.Set(b.Load32(e, int32(exts)))
			c1.Set(b.Load32(e, int32(exts)+4))
			c2.Set(b.Load32(e, int32(exts)+8))
		}, func() {
			c0.Set(b.Zext32(b.Add(cp, b.Load32(r, int32(records)+deltaOff))))
		})
	}
	// neighbour is the flags of the character before byte q (back) or at it, and its end.
	lowerAt := func(cp, r kbuild.V) {
		b.IfElse(b.Ne(cp, b.Const(0x3a3)), func() { mapping(cp, r, unicodedb.RecordExtLower, unicodedb.RecordLower) }, func() {
			final := b.Var(b.Const(0))
			q := b.Var(i.Get())
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Zero(q.Get()), l.Break)
				q.Set(b.Sub(q.Get(), b.Const(1)))
				b.Loop(func(m *kbuild.Loop) {
					b.If(b.Zero(q.Get()), m.Break)
					b.If(b.Ne(b.And(b.Load8(b.Add(s, q.Get()), strBytes), b.Const(0xc0)), b.Const(0x80)), m.Break)
					q.Set(b.Sub(q.Get(), b.Const(1)))
				})
				cp, _ := pyDecode(b, b.Add(s, q.Get()))
				f := pyUniFlags(b, tab, cp)
				b.If(b.NotC(pyHas(b, f, unicodedb.FlagCaseIgnorable)), func() {
					b.If(pyHas(b, f, unicodedb.FlagCased), func() { final.Set(b.Const(1)) })
					l.Break()
				})
				maybePoll()
			})
			b.If(b.NonZero(final.Get()), func() {
				_, size := pyDecode(b, b.Add(s, i.Get()))
				q.Set(b.Add(i.Get(), size))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.Eq(q.Get(), b.Load32(s, cellBody)), l.Break)
					cp, size := pyDecode(b, b.Add(s, q.Get()))
					f := pyUniFlags(b, tab, cp)
					b.If(b.NotC(pyHas(b, f, unicodedb.FlagCaseIgnorable)), func() {
						b.If(pyHas(b, f, unicodedb.FlagCased), func() { final.Set(b.Const(0)) })
						l.Break()
					})
					q.Set(b.Add(q.Get(), size))
					maybePoll()
				})
			})
			c0.Set(b.Const(0x3c3))
			b.If(b.NonZero(final.Get()), func() { c0.Set(b.Const(0x3c2)) })
		})
	}
	emit := func(cp kbuild.V) {
		size := pyEncLen(b, cp)
		b.If(b.NonZero(pass.Get()), func() { pyEncode(b, b.Add(b.Add(out.Get(), b.Const(strBytes)), w.Get()), cp, size) })
		b.If(b.GeU(cp, b.Const(0x80)), func() { ascii.Set(b.Const(0)) })
		w.Set(b.Add(w.Get(), size))
	}
	b.Loop(func(outer *kbuild.Loop) {
		i.Set(b.Const(0))
		prev.Set(b.Const(0))
		w.Set(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), b.Load32(s, cellBody)), l.Break)
			cp, size := pyDecode(b, b.Add(s, i.Get()))
			r := rec(cp)
			f := b.Load32(r, int32(records))
			c1.Set(b.Const(0))
			c2.Set(b.Const(0))
			switch mode {
			case caseLower:
				lowerAt(cp, r)
			case caseUpper:
				mapping(cp, r, unicodedb.RecordExtUpper, unicodedb.RecordUpper)
			case caseFold:
				mapping(cp, r, unicodedb.RecordExtFold, unicodedb.RecordLower)
			case caseSwap:
				b.IfElse(pyHas(b, f, unicodedb.FlagUpper), func() { lowerAt(cp, r) }, func() {
					b.IfElse(pyHas(b, f, unicodedb.FlagLower), func() { mapping(cp, r, unicodedb.RecordExtUpper, unicodedb.RecordUpper) },
						func() { c0.Set(cp) })
				})
			case caseCapitalize:
				b.IfElse(b.Zero(i.Get()), func() { mapping(cp, r, unicodedb.RecordExtTitle, unicodedb.RecordTitle) }, func() { lowerAt(cp, r) })
			case caseTitle:
				b.IfElse(b.NonZero(prev.Get()), func() { lowerAt(cp, r) }, func() { mapping(cp, r, unicodedb.RecordExtTitle, unicodedb.RecordTitle) })
				prev.Set(b.Const(0))
				b.If(pyHas(b, f, unicodedb.FlagCased), func() { prev.Set(b.Const(1)) })
			}
			emit(c0.Get())
			b.If(b.NonZero(c1.Get()), func() {
				emit(c1.Get())
				b.If(b.NonZero(c2.Get()), func() { emit(c2.Get()) })
			})
			i.Set(b.Add(i.Get(), size))
			maybePoll()
		})
		b.If(b.NonZero(pass.Get()), outer.Break)
		out.Set(newStr(w.Get(), ascii.Get()))
		pass.Set(b.Const(1))
	})
	return out.Get()
}

// pyStrArgFlat is the flat cell of argument i, a str or the str inside a str subclass's instance;
// any other raises TypeError with msg, which takes the argument's type name (%t).
func pyStrArgFlat(b *kbuild.B, i int, msg string) kbuild.V {
	x := b.Arg(i)
	v, isStr := b.Var(x.Payload), b.Var(b.Const(0))
	b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() { isStr.Set(b.Const(1)) })
	b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() {
		cell := b.And(x.Payload, b.Const(0xffffffff))
		b.If(b.Eq(b.Load64(cell, pyInstBase), b.Const(value.KindString)), func() {
			v.Set(b.Load64(cell, pyInstBase+8))
			isStr.Set(b.Const(1))
		})
	})
	b.If(b.Zero(isStr.Get()), func() { b.Raise("TypeError", msg, b.Const(uint64(i))) })
	return flatString(b, b.And(v.Get(), b.Const(0xffffffff)))
}

// pyStrRuneCount is the code points of flat str cell s.
func pyStrRuneCount(b *kbuild.B, s kbuild.V) kbuild.V {
	n := b.Load32(s, cellBody)
	count := b.Var(n)
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() {
		count.Set(b.Const(0))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			b.If(b.Ne(b.And(b.Load8(b.Add(s, i.Get()), strBytes), b.Const(0xc0)), b.Const(0x80)), func() {
				count.Set(b.Add(count.Get(), b.Const(1)))
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	return count.Get()
}

// pyPadMax bounds the pad of ljust, rjust, center and zfill: the answer's bytes must fit a cell.
const pyPadMax = 1<<32 - 1<<10

// pyStrPad is str.ljust, rjust (align '<', '>') or center ('^') of a width and an optional one
// character fill: the receiver itself when it is as wide, else a fresh str, the pad on the left, the
// right or both (CPython puts the odd fill character left when the width is odd).
func pyStrPad(b *kbuild.B, name string, align byte) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Eq(argc, b.Const(1)), func() { b.Raise("TypeError", name+" expected at least 1 argument, got %d", b.Const(0)) })
	b.If(b.GtU(argc, b.Const(3)), func() {
		b.Raise("TypeError", name+" expected at most 2 arguments, got %d", b.Sub(argc, b.Const(1)))
	})
	self := b.Arg(0)
	b.If(b.Ne(self.Kind, b.Const(value.KindString)), b.Decline)
	s := flatString(b, b.And(self.Payload, b.Const(0xffffffff)))
	width := pySsize(b, 1)
	fill, fsize := b.Var(b.Const(' ')), b.Var(b.Const(1))
	b.If(b.Eq(argc, b.Const(3)), func() {
		f := pyStrArgFlat(b, 2, "The fill character must be a unicode character, not %t")
		fn := b.Load32(f, cellBody)
		b.If(b.Zero(fn), func() { b.Raise("TypeError", "The fill character must be exactly one character long") })
		cp, size := pyDecode(b, f)
		b.If(b.Ne(size, fn), func() { b.Raise("TypeError", "The fill character must be exactly one character long") })
		fill.Set(cp)
		fsize.Set(size)
	})
	n, count := b.Load32(s, cellBody), pyStrRuneCount(b, s)
	b.If(b.Le(width, count), func() { b.Answer(self.Kind, self.Payload) })
	pad := b.Sub(width, count)
	b.If(b.GtU(pad, b.Const(pyPadMax)), func() { b.Raise("MemoryError", "") })
	total := b.Add(n, b.Mul(pad, fsize.Get()))
	b.If(b.GtU(total, b.Const(pyPadMax)), func() { b.Raise("MemoryError", "") })
	left := b.Var(b.Const(0))
	switch align {
	case '>':
		left.Set(pad)
	case '^':
		left.Set(b.Add(b.ShrU(pad, 1), b.And(b.And(pad, width), b.Const(1))))
	}
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.And2(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), b.LtU(fill.Get(), b.Const(0x80))), func() {
		aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes)))
	})
	d := pyNewStr(b, total, aux.Get())
	at := b.Var(b.Add(d, b.Const(strBytes)))
	put := func(count kbuild.V) {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), count), l.Break)
			pyEncode(b, at.Get(), fill.Get(), fsize.Get())
			at.Set(b.Add(at.Get(), fsize.Get()))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}
	put(left.Get())
	copyBytes(b, at.Get(), pyStrBytes(b, s), n)
	at.Set(b.Add(at.Get(), n))
	put(b.Sub(pad, left.Get()))
	b.AnswerKind(value.KindString, d)
}

// pyStrZfill is str.zfill of a width: the receiver itself when it is as wide, else a fresh str with
// zeros between a leading sign and the digits.
func pyStrZfill(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(2)), func() {
		b.Raise("TypeError", "str.zfill() takes exactly one argument (%d given)", b.Sub(argc, b.Const(1)))
	})
	self := b.Arg(0)
	b.If(b.Ne(self.Kind, b.Const(value.KindString)), b.Decline)
	s := flatString(b, b.And(self.Payload, b.Const(0xffffffff)))
	width := pySsize(b, 1)
	n, count := b.Load32(s, cellBody), pyStrRuneCount(b, s)
	b.If(b.Le(width, count), func() { b.Answer(self.Kind, self.Payload) })
	pad := b.Sub(width, count)
	b.If(b.GtU(pad, b.Const(pyPadMax)), func() { b.Raise("MemoryError", "") })
	total := b.Add(n, pad)
	b.If(b.GtU(total, b.Const(pyPadMax)), func() { b.Raise("MemoryError", "") })
	signed := b.Var(b.Const(0))
	first := b.Load8(s, strBytes)
	b.If(b.And2(b.NonZero(n), b.Or2(b.Eq(first, b.Const('+')), b.Eq(first, b.Const('-')))), func() { signed.Set(b.Const(1)) })
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
	d := pyNewStr(b, total, aux.Get())
	out := b.Add(d, b.Const(strBytes))
	b.If(b.NonZero(signed.Get()), func() { b.Store8(out, 0, first) })
	zeros := b.Add(out, signed.Get())
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), pad), l.Break)
		b.Store8(b.Add(zeros, i.Get()), 0, b.Const('0'))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	copyBytes(b, b.Add(zeros, pad), b.Add(pyStrBytes(b, s), signed.Get()), b.Sub(n, signed.Get()))
	b.AnswerKind(value.KindString, d)
}
