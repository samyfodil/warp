package defs

import (
	"fmt"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The str search, strip, split, replace and join builtins as core builtins (docs/80): UTF-8 aware,
// whatever the size, every error raised in machine code. A str is UTF-8 in the arena with no
// character count kept, so a character index is found by scanning (nothing to scan in a str known
// ASCII); a byte offset that a search finds is a character boundary because UTF-8 synchronizes itself.

func init() {
	str := func(name string) []kbuild.Binding { return []kbuild.Binding{{Holder: "str", Name: name}} }
	reg := func(name, method string, build func(b *kbuild.B)) {
		kbuild.Register(kbuild.Def{Name: name, Core: true, Py: str(method), Build: build})
	}
	for _, f := range []struct {
		kernel, name string
		last, raises bool
	}{{"PyStrFind", "find", false, false}, {"PyStrRFind", "rfind", true, false}, {"PyStrIndex", "index", false, true}, {"PyStrRIndex", "rindex", true, true}} {
		reg(f.kernel, f.name, func(b *kbuild.B) { pyStrFind(b, f.name, f.last, f.raises) })
	}
	reg("PyStrCount", "count", pyStrCount)
	reg("PyStrStartswith", "startswith", func(b *kbuild.B) { pyStrAffix(b, "startswith", false) })
	reg("PyStrEndswith", "endswith", func(b *kbuild.B) { pyStrAffix(b, "endswith", true) })
	reg("PyStrPartition", "partition", func(b *kbuild.B) { pyStrPartition(b, "partition", false) })
	reg("PyStrRPartition", "rpartition", func(b *kbuild.B) { pyStrPartition(b, "rpartition", true) })
	reg("PyStrRemoveprefix", "removeprefix", func(b *kbuild.B) { pyStrRemoveAffix(b, "removeprefix", false) })
	reg("PyStrRemovesuffix", "removesuffix", func(b *kbuild.B) { pyStrRemoveAffix(b, "removesuffix", true) })
	reg("PyStrStrip", "strip", func(b *kbuild.B) { pyStrStrip(b, "strip", true, true) })
	reg("PyStrLStrip", "lstrip", func(b *kbuild.B) { pyStrStrip(b, "lstrip", true, false) })
	reg("PyStrRStrip", "rstrip", func(b *kbuild.B) { pyStrStrip(b, "rstrip", false, true) })
	reg("PyStrSplit", "split", func(b *kbuild.B) { pyStrSplit(b, "split", false) })
	reg("PyStrRSplit", "rsplit", func(b *kbuild.B) { pyStrSplit(b, "rsplit", true) })
	reg("PyStrReplace", "replace", pyStrReplace)
	reg("PyStrJoin", "join", pyStrJoin)
}

const (
	pyMinInt64 = uint64(1) << 63
	pyMaxInt64 = uint64(1)<<63 - 1
	pyMaxStr   = uint64(1) << 31
)

// The argument parsers of str's methods, whose arity errors differ.
const (
	pyArgsTuple  = iota // PyArg_ParseTuple (and a keyword parser's positional count)
	pyArgsO             // METH_O
	pyArgsClinic        // _PyArg_CheckPositional
)

// pyArity raises what CPython's parser style raises for a method given a number of arguments outside
// lo to hi, self not counted, and TypeError for a call with no receiver at all.
func pyArity(b *kbuild.B, name string, lo, hi, style int) {
	argc := b.Argc()
	b.If(b.Zero(argc), func() {
		b.Raise("TypeError", fmt.Sprintf("unbound method str.%s() needs an argument", name))
	})
	plural := func(n int) string {
		if n == 1 {
			return ""
		}
		return "s"
	}
	msg := func(how string, n int) string {
		switch style {
		case pyArgsO:
			return fmt.Sprintf("str.%s() takes exactly one argument (%%d given)", name)
		case pyArgsClinic:
			if lo == hi {
				how = ""
			} else {
				how += " "
			}
			return fmt.Sprintf("%s expected %s%d argument%s, got %%d", name, how, n, plural(n))
		}
		if lo == hi {
			how = "exactly"
		}
		return fmt.Sprintf("%s() takes %s %d argument%s (%%d given)", name, how, n, plural(n))
	}
	given := b.Sub(argc, b.Const(1))
	if lo > 0 {
		b.If(b.LtU(given, b.Const(uint64(lo))), func() { b.Raise("TypeError", msg("at least", lo), given) })
	}
	b.If(b.GtU(given, b.Const(uint64(hi))), func() { b.Raise("TypeError", msg("at most", hi), given) })
}

// pyText is the flat str cell of operand p, an exact str or a str subclass's instance's str (its
// base), and that str's payload; any other operand runs fail, which ends the path.
func pyText(b *kbuild.B, p kbuild.Pair, fail func()) (cell, pay kbuild.V) {
	v := b.Var(p.Payload)
	b.If(b.Eq(p.Kind, b.Const(model.KObj)), func() {
		c := b.And(p.Payload, b.Const(0xffffffff))
		b.If(b.Ne(b.Load64(c, pyInstBase), b.Const(value.KindString)), fail)
		v.Set(b.Load64(c, pyInstBase+8))
	})
	b.If(b.NotC(b.Or2(b.Eq(p.Kind, b.Const(value.KindString)), b.Eq(p.Kind, b.Const(model.KObj)))), fail)
	pay = b.And(v.Get(), b.Const(0xffffffff))
	return flatString(b, pay), pay
}

// pyRecv is the receiver's text.
func pyRecv(b *kbuild.B, name string) (cell, pay kbuild.V) {
	return pyText(b, b.Arg(0), func() {
		b.Raise("TypeError", fmt.Sprintf("descriptor '%s' for 'str' objects doesn't apply to a '%%t' object", name), b.Const(0))
	})
}

// pyStrArg is operand i's text, raising TypeError msg (ending "not ") with its type when it is not a
// str; none says None is spelled so.
func pyStrArg(b *kbuild.B, i int, msg string, none bool) (cell, pay kbuild.V) {
	return pyText(b, b.Arg(i), func() {
		if none {
			b.If(b.Eq(b.Arg(i).Kind, b.Const(model.KNone)), func() { b.Raise("TypeError", msg+"None") })
		}
		b.Raise("TypeError", msg+"%t", b.Const(uint64(i)))
	})
}

// pyAsciiFlag is 1 when flat str cell s holds only ASCII bytes, scanning (and recording what it
// finds) when that is not yet known.
func pyAsciiFlag(b *kbuild.B, s kbuild.V) kbuild.V {
	r := b.Var(b.Const(0))
	st := asciiState(b, s)
	b.IfElse(b.Eq(st, b.Const(uint64(value.StrAsciiYes))), func() { r.Set(b.Const(1)) }, func() {
		b.If(b.Zero(st), func() {
			at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return nonASCII(b, c) })
			b.IfElse(b.Eq(at, b.Load32(s, cellBody)), func() {
				markASCII(b, s, value.StrAsciiYes)
				r.Set(b.Const(1))
			}, func() { markASCII(b, s, value.StrAsciiNo) })
		})
	})
	return r.Get()
}

// pyIsCont is whether byte c is a UTF-8 continuation byte.
func pyIsCont(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Eq(b.And(c, b.Const(0xc0)), b.Const(0x80))
}

// pyAdvance is the byte offset reached from offset from by k characters of the n bytes at hay,
// n at most.
func pyAdvance(b *kbuild.B, hay, n, ascii, from, k kbuild.V) kbuild.V {
	off := b.Var(b.Const(0))
	b.IfElse(b.NonZero(ascii), func() {
		off.Set(b.Add(from, k))
		b.If(b.GtU(off.Get(), n), func() { off.Set(n) })
	}, func() {
		off.Set(from)
		left := b.Var(k)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			b.If(b.GeU(off.Get(), n), l.Break)
			off.Set(b.Add(off.Get(), b.Const(1)))
			b.Loop(func(w *kbuild.Loop) {
				b.If(b.GeU(off.Get(), n), w.Break)
				b.If(b.NotC(pyIsCont(b, b.Load8(b.Add(hay, off.Get()), 0))), w.Break)
				off.Set(b.Add(off.Get(), b.Const(1)))
			})
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
	})
	return off.Get()
}

// pyChars is the characters among bytes lo to hi of the bytes at hay.
func pyChars(b *kbuild.B, hay, ascii, lo, hi kbuild.V) kbuild.V {
	k := b.Var(b.Sub(hi, lo))
	b.If(b.Zero(ascii), func() {
		k.Set(b.Const(0))
		i := b.Var(lo)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), hi), l.Break)
			b.If(b.NotC(pyIsCont(b, b.Load8(b.Add(hay, i.Get()), 0))), func() { k.Set(b.Add(k.Get(), b.Const(1))) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	return k.Get()
}

// pyArgBound is slice bound operand i, default dflt when it is absent or None, an int as a signed word
// saturated to the ssize_t range: any other value asks for CoerceSliceBound.
func pyArgBound(b *kbuild.B, i int, dflt kbuild.V) kbuild.V {
	v := b.Var(dflt)
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		x := b.Arg(i)
		b.If(b.Ne(x.Kind, b.Const(model.KNone)), func() {
			b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool))), func() { v.Set(x.Payload) }, func() {
				b.IfElse(b.Eq(x.Kind, b.Const(value.KindBigInt)), func() {
					c := b.And(x.Payload, b.Const(0xffffffff))
					b.IfElse(b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))),
						func() { v.Set(b.Const(pyMinInt64)) }, func() { v.Set(b.Const(pyMaxInt64)) })
				}, func() { b.Coerce(i, coreout.CoerceSliceBound) })
			})
		})
	})
	return v.Get()
}

// pyWindow is the window of the n bytes at hay that start and end operands first and first+1 name,
// as stringlib's ADJUST_INDICES resolves them: its byte offsets, the character index its start
// stands for, and whether it is not empty of room (start not past end).
func pyWindow(b *kbuild.B, hay, n, ascii kbuild.V, first int) (lo, hi, loC, ok kbuild.V) {
	loV, hiV, loCV, okV := b.Var(b.Const(0)), b.Var(n), b.Var(b.Const(0)), b.Var(b.Const(1))
	b.If(b.GtU(b.Argc(), b.Const(uint64(first))), func() {
		total := b.Var(n)
		b.If(b.Zero(ascii), func() { total.Set(pyChars(b, hay, ascii, b.Const(0), n)) })
		t := total.Get()
		start := pyArgBound(b, first, b.Const(0))
		end := b.Var(pyArgBound(b, first+1, t))
		b.IfElse(b.Gt(end.Get(), t), func() { end.Set(t) }, func() {
			b.If(b.Lt(end.Get(), b.ConstI(0)), func() {
				end.Set(b.Add(end.Get(), t))
				b.If(b.Lt(end.Get(), b.ConstI(0)), func() { end.Set(b.Const(0)) })
			})
		})
		st := b.Var(start)
		b.If(b.Lt(st.Get(), b.ConstI(0)), func() {
			st.Set(b.Add(st.Get(), t))
			b.If(b.Lt(st.Get(), b.ConstI(0)), func() { st.Set(b.Const(0)) })
		})
		b.IfElse(b.Gt(st.Get(), end.Get()), func() { okV.Set(b.Const(0)) }, func() {
			l := pyAdvance(b, hay, n, ascii, b.Const(0), st.Get())
			loV.Set(l)
			hiV.Set(pyAdvance(b, hay, n, ascii, l, b.Sub(end.Get(), st.Get())))
			loCV.Set(st.Get())
		})
	})
	return loV.Get(), hiV.Get(), loCV.Get(), okV.Get()
}

// pyStrFind is str.find, rfind, index or rindex.
func pyStrFind(b *kbuild.B, name string, last, raises bool) {
	pyArity(b, name, 1, 3, pyArgsTuple)
	s, _ := pyRecv(b, name)
	n := b.Load32(s, cellBody)
	hay := pyStrBytes(b, s)
	ascii := pyAsciiFlag(b, s)
	lo, hi, loC, ok := pyWindow(b, hay, n, ascii, 2)
	sub, _ := pyStrArg(b, 1, "must be str, not ", false)
	m := b.Load32(sub, cellBody)
	at := b.Var(b.Const(notFound))
	b.If(b.NonZero(ok), func() { at.Set(findIn(b, hay, lo, hi, pyStrBytes(b, sub), m, last, false)) })
	b.If(b.Eq(at.Get(), b.Const(notFound)), func() {
		if raises {
			b.Raise("ValueError", "substring not found")
		}
		b.AnswerKind(model.KInt, b.Const(notFound))
	})
	b.AnswerKind(model.KInt, b.Add(loC, pyChars(b, hay, ascii, lo, at.Get())))
}

// pyStrCount is str.count: the non-overlapping occurrences in the window, the characters of the
// window and one for an empty sub.
func pyStrCount(b *kbuild.B) {
	pyArity(b, "count", 1, 3, pyArgsTuple)
	s, _ := pyRecv(b, "count")
	n := b.Load32(s, cellBody)
	hay := pyStrBytes(b, s)
	ascii := pyAsciiFlag(b, s)
	lo, hi, _, ok := pyWindow(b, hay, n, ascii, 2)
	sub, _ := pyStrArg(b, 1, "must be str, not ", false)
	m, needle := b.Load32(sub, cellBody), pyStrBytes(b, sub)
	b.If(b.Zero(ok), func() { b.AnswerKind(model.KInt, b.Const(0)) })
	b.If(b.Zero(m), func() {
		b.AnswerKind(model.KInt, b.Add(pyChars(b, hay, ascii, lo, hi), b.Const(1)))
	})
	count, from := b.Var(b.Const(0)), b.Var(lo)
	b.Loop(func(l *kbuild.Loop) {
		at := findIn(b, hay, from.Get(), hi, needle, m, false, false)
		b.If(b.Eq(at, b.Const(notFound)), l.Break)
		count.Set(b.Add(count.Get(), b.Const(1)))
		from.Set(b.Add(at, m))
	})
	b.AnswerKind(model.KInt, count.Get())
}

// pyStrAffix is str.startswith or endswith of a str or a tuple of strs, in a window.
func pyStrAffix(b *kbuild.B, name string, suffix bool) {
	pyArity(b, name, 1, 3, pyArgsTuple)
	s, _ := pyRecv(b, name)
	n := b.Load32(s, cellBody)
	hay := pyStrBytes(b, s)
	ascii := pyAsciiFlag(b, s)
	lo, hi, _, ok := pyWindow(b, hay, n, ascii, 2)
	x := b.Arg(1)
	xk, xp := b.Var(x.Kind), b.Var(x.Payload)
	b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() {
		c := b.And(x.Payload, b.Const(0xffffffff))
		xk.Set(b.Load64(c, pyInstBase))
		xp.Set(b.Load64(c, pyInstBase+8))
	})
	b.If(b.NotC(kindIn(b, xk.Get(), []uint64{value.KindString, model.KTuple})), func() {
		b.Raise("TypeError", name+" first arg must be str or a tuple of str, not %t", b.Const(1))
	})
	match := func(c kbuild.V) {
		m := b.Load32(c, cellBody)
		b.If(b.And2(b.NonZero(ok), b.LeU(m, b.Sub(hi, lo))), func() {
			off := lo
			if suffix {
				off = b.Sub(hi, m)
			}
			b.If(bytesEq(b, b.Add(hay, off), pyStrBytes(b, c), m), func() { answerBool(b, b.Const(1)) })
		})
	}
	b.If(b.Eq(xk.Get(), b.Const(value.KindString)), func() {
		match(flatString(b, b.And(xp.Get(), b.Const(0xffffffff))))
		answerBool(b, b.Const(0))
	})
	t := b.And(xp.Get(), b.Const(0xffffffff))
	k := b.Load32(t, pyElemLen)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k), l.Break)
		e := b.Add(t, b.Shl(i.Get(), 4))
		ek, ep := b.Load64(e, pyElemSlots), b.Load64(e, pyElemSlots+8)
		c, _ := pyText(b, kbuild.Pair{Kind: ek, Payload: ep}, func() {
			b.Raise("TypeError", "tuple for "+name+" must only contain str, not %v", ek, ep)
		})
		match(c)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(0))
}

// pySelf answers the receiver's own str: the receiver itself when it is an exact str, else its base.
func pySelf(b *kbuild.B, pay kbuild.V) {
	b.Answer(b.Const(value.KindString), pay)
}

// pyStrRemoveAffix is str.removeprefix or removesuffix: the str itself when it does not begin (end)
// with a non-empty argument, else the rest.
func pyStrRemoveAffix(b *kbuild.B, name string, suffix bool) {
	pyArity(b, name, 1, 1, pyArgsO)
	s, spay := pyRecv(b, name)
	x, _ := pyStrArg(b, 1, name+"() argument must be str, not ", true)
	n, m := b.Load32(s, cellBody), b.Load32(x, cellBody)
	hay := pyStrBytes(b, s)
	b.If(b.Or2(b.Zero(m), b.GtU(m, n)), func() { pySelf(b, spay) })
	off := b.Const(0)
	if suffix {
		off = b.Sub(n, m)
	}
	b.If(b.NotC(bytesEq(b, b.Add(hay, off), pyStrBytes(b, x), m)), func() { pySelf(b, spay) })
	lo, hi := m, n
	if suffix {
		lo, hi = b.Const(0), b.Sub(n, m)
	}
	b.AnswerKind(value.KindString, pySlice(b, s, lo, hi, pyStrAux(b, s)))
}

// pyDecodeAt is the code point of the character at byte offset at of the bytes at hay and its length.
func pyDecodeAt(b *kbuild.B, hay, at kbuild.V) (cp, size kbuild.V) {
	p := b.Add(hay, at)
	c0 := b.Load8(p, 0)
	cv, lv := b.Var(c0), b.Var(b.Const(1))
	b.If(b.GeU(c0, b.Const(0x80)), func() {
		cont := func(i int32) kbuild.V { return b.And(b.Load8(p, i), b.Const(0x3f)) }
		b.IfElse(b.LtU(c0, b.Const(0xe0)), func() {
			cv.Set(b.Or(b.Shl(b.And(c0, b.Const(0x1f)), 6), cont(1)))
			lv.Set(b.Const(2))
		}, func() {
			b.IfElse(b.LtU(c0, b.Const(0xf0)), func() {
				cv.Set(b.Or(b.Or(b.Shl(b.And(c0, b.Const(0x0f)), 12), b.Shl(cont(1), 6)), cont(2)))
				lv.Set(b.Const(3))
			}, func() {
				cv.Set(b.Or(b.Or(b.Shl(b.And(c0, b.Const(0x07)), 18), b.Shl(cont(1), 12)), b.Or(b.Shl(cont(2), 6), cont(3))))
				lv.Set(b.Const(4))
			})
		})
	})
	return cv.Get(), lv.Get()
}

// pyPrevStart is the byte offset where the character that ends at byte offset q (above lo) starts.
func pyPrevStart(b *kbuild.B, hay, lo, q kbuild.V) kbuild.V {
	i := b.Var(b.Sub(q, b.Const(1)))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LeU(i.Get(), lo), l.Break)
		b.If(b.NotC(pyIsCont(b, b.Load8(b.Add(hay, i.Get()), 0))), l.Break)
		i.Set(b.Sub(i.Get(), b.Const(1)))
	})
	return i.Get()
}

// pyUniSpace is Py_UNICODE_ISSPACE of code point c.
func pyUniSpace(b *kbuild.B, c kbuild.V) kbuild.C {
	cs := []kbuild.C{pySpace(b, c), inRange(b, c, 0x2000, 11)}
	for _, x := range []uint64{0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000} {
		cs = append(cs, b.Eq(c, b.Const(x)))
	}
	return b.Or2(cs...)
}

// pyInChars is whether code point c is one of the characters of the n bytes at set.
func pyInChars(b *kbuild.B, set, n, c kbuild.V) kbuild.V {
	found, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		cp, size := pyDecodeAt(b, set, i.Get())
		b.If(b.Eq(cp, c), func() {
			found.Set(b.Const(1))
			l.Break()
		})
		i.Set(b.Add(i.Get(), size))
	})
	return found.Get()
}

// pyStrStrip is str.strip, lstrip or rstrip of whitespace or of the characters of a str.
func pyStrStrip(b *kbuild.B, name string, left, right bool) {
	pyArity(b, name, 0, 1, pyArgsClinic)
	s, spay := pyRecv(b, name)
	chars := b.Var(b.Const(0))
	b.If(b.Eq(b.Argc(), b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KNone)), func() {
			c, _ := pyText(b, b.Arg(1), func() { b.Raise("TypeError", name+" arg must be None or str") })
			chars.Set(c)
		})
	})
	n := b.Load32(s, cellBody)
	hay := pyStrBytes(b, s)
	cut := func(at, cp kbuild.V) kbuild.V {
		yes := b.Var(b.Const(0))
		b.IfElse(b.Zero(chars.Get()), func() {
			b.If(pyUniSpace(b, cp), func() { yes.Set(b.Const(1)) })
		}, func() {
			yes.Set(pyInChars(b, pyStrBytes(b, chars.Get()), b.Load32(chars.Get(), cellBody), cp))
		})
		return yes.Get()
	}
	lo, hi := b.Var(b.Const(0)), b.Var(n)
	if left {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(lo.Get(), n), l.Break)
			cp, size := pyDecodeAt(b, hay, lo.Get())
			b.If(b.Zero(cut(lo.Get(), cp)), l.Break)
			lo.Set(b.Add(lo.Get(), size))
		})
	}
	if right {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.LeU(hi.Get(), lo.Get()), l.Break)
			start := pyPrevStart(b, hay, lo.Get(), hi.Get())
			cp, _ := pyDecodeAt(b, hay, start)
			b.If(b.Zero(cut(start, cp)), l.Break)
			hi.Set(start)
		})
	}
	b.If(b.And2(b.Zero(lo.Get()), b.Eq(hi.Get(), n)), func() { pySelf(b, spay) })
	b.AnswerKind(value.KindString, pySlice(b, s, lo.Get(), hi.Get(), pyStrAux(b, s)))
}

// pyStrPartition is str.partition or rpartition: a fresh tuple of the part before the separator, the
// separator itself and the part after it, or of the str itself (last or first) and two fresh empty
// strs when it is not found.
func pyStrPartition(b *kbuild.B, name string, last bool) {
	pyArity(b, name, 1, 1, pyArgsO)
	s, _ := pyRecv(b, name)
	sep, _ := pyStrArg(b, 1, "must be str, not ", false)
	n, m := b.Load32(s, cellBody), b.Load32(sep, cellBody)
	b.If(b.Zero(m), func() { b.Raise("ValueError", "empty separator") })
	hay := pyStrBytes(b, s)
	at := findIn(b, hay, b.Const(0), n, pyStrBytes(b, sep), m, last, false)
	aux := pyStrAux(b, s)
	self, other := b.Arg(0), b.Arg(1)
	put := func(t kbuild.V, i int, kind, p kbuild.V) {
		b.Store64(t, int32(pyElemSlots+16*i), kind)
		b.Store64(t, int32(pyElemSlots+16*i+8), p)
	}
	b.If(b.Eq(at, b.Const(notFound)), func() {
		e := pyStrTotal(b, b.Const(0))
		t, extra := pyNewTupleWith(b, b.Const(3), b.Add(e, e))
		si, a, c := 0, 1, 2
		if last {
			si, a, c = 2, 0, 1
		}
		put(t, si, self.Kind, self.Payload)
		pyIncRef(b, self.Kind, b.And(self.Payload, b.Const(0xffffffff)))
		put(t, a, b.Const(value.KindString), pyStrAt(b, extra, e, b.Const(0), aux))
		put(t, c, b.Const(value.KindString), pyStrAt(b, b.Add(extra, e), e, b.Const(0), aux))
		b.AnswerKind(model.KTuple, t)
	})
	after := b.Add(at, m)
	lt, rt := pyStrTotal(b, at), pyStrTotal(b, b.Sub(n, after))
	t, extra := pyNewTupleWith(b, b.Const(3), b.Add(lt, rt))
	l := pyStrAt(b, extra, lt, at, aux)
	copyBytes(b, pyStrBytes(b, l), hay, at)
	r := pyStrAt(b, b.Add(extra, lt), rt, b.Sub(n, after), aux)
	copyBytes(b, pyStrBytes(b, r), b.Add(hay, after), b.Sub(n, after))
	put(t, 0, b.Const(value.KindString), l)
	put(t, 1, other.Kind, other.Payload)
	pyIncRef(b, other.Kind, b.And(other.Payload, b.Const(0xffffffff)))
	put(t, 2, b.Const(value.KindString), r)
	b.AnswerKind(model.KTuple, t)
}

// pyWSScan runs emit(lo, hi) on each piece of str.split (rsplit when last, pieces from the end) of
// the n bytes at hay by runs of Unicode whitespace, at most maxSplit splits, as stringlib's
// split_whitespace and rsplit_whitespace do.
func pyWSScan(b *kbuild.B, hay, n kbuild.V, last bool, maxSplit kbuild.V, emit func(lo, hi kbuild.V)) {
	left := b.Var(maxSplit)
	if !last {
		i := b.Var(b.Const(0))
		skip := func() {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), l.Break)
				cp, size := pyDecodeAt(b, hay, i.Get())
				b.If(b.NotC(pyUniSpace(b, cp)), l.Break)
				i.Set(b.Add(i.Get(), size))
			})
		}
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			skip()
			b.If(b.GeU(i.Get(), n), l.Break)
			lo := i.Get()
			b.Loop(func(w *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), w.Break)
				cp, size := pyDecodeAt(b, hay, i.Get())
				b.If(pyUniSpace(b, cp), w.Break)
				i.Set(b.Add(i.Get(), size))
			})
			emit(lo, i.Get())
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
		skip()
		b.If(b.Ne(i.Get(), n), func() { emit(i.Get(), n) })
		return
	}
	q := b.Var(n)
	skip := func() {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(q.Get()), l.Break)
			st := pyPrevStart(b, hay, b.Const(0), q.Get())
			cp, _ := pyDecodeAt(b, hay, st)
			b.If(b.NotC(pyUniSpace(b, cp)), l.Break)
			q.Set(st)
		})
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(left.Get()), l.Break)
		skip()
		b.If(b.Zero(q.Get()), l.Break)
		hi := q.Get()
		b.Loop(func(w *kbuild.Loop) {
			b.If(b.Zero(q.Get()), w.Break)
			st := pyPrevStart(b, hay, b.Const(0), q.Get())
			cp, _ := pyDecodeAt(b, hay, st)
			b.If(pyUniSpace(b, cp), w.Break)
			q.Set(st)
		})
		emit(q.Get(), hi)
		left.Set(b.Sub(left.Get(), b.Const(1)))
	})
	skip()
	b.If(b.NonZero(q.Get()), func() { emit(b.Const(0), q.Get()) })
}

// pyStrSplit is str.split or rsplit by a str separator or, with None or none given, by whitespace,
// at most maxsplit splits: a fresh list of fresh strs, the str itself for a piece that is all of it.
func pyStrSplit(b *kbuild.B, name string, last bool) {
	pyArity(b, name, 0, 2, pyArgsTuple)
	argc := b.Argc()
	s, spay := pyRecv(b, name)
	n := b.Load32(s, cellBody)
	maxSplit := b.Var(b.Add(n, b.Const(1)))
	b.If(b.Eq(argc, b.Const(3)), func() {
		x := pySsize(b, 2)
		b.If(b.Ge(x, b.ConstI(0)), func() {
			b.If(b.LtU(x, maxSplit.Get()), func() { maxSplit.Set(x) })
		})
	})
	ws := b.Var(b.Const(1))
	b.If(b.GeU(argc, b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KNone)), func() { ws.Set(b.Const(0)) })
	})
	sepBytes, m := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.Zero(ws.Get()), func() {
		sep, _ := pyText(b, b.Arg(1), func() { b.Raise("TypeError", "must be str or None, not %t", b.Const(1)) })
		b.If(b.Zero(b.Load32(sep, cellBody)), func() { b.Raise("ValueError", "empty separator") })
		sepBytes.Set(pyStrBytes(b, sep))
		m.Set(b.Load32(sep, cellBody))
	})
	hay := pyStrBytes(b, s)
	scan := func(emit func(lo, hi kbuild.V)) {
		b.IfElse(b.NonZero(ws.Get()), func() { pyWSScan(b, hay, n, last, maxSplit.Get(), emit) }, func() {
			pySplitScan(b, hay, n, sepBytes.Get(), m.Get(), false, last, maxSplit.Get(), pySpace, emit)
		})
	}
	whole := func(lo, hi kbuild.V) kbuild.C { return b.And2(b.Zero(lo), b.Eq(hi, n)) }
	count, total := b.Var(b.Const(0)), b.Var(b.Const(0))
	scan(func(lo, hi kbuild.V) {
		count.Set(b.Add(count.Get(), b.Const(1)))
		b.If(b.NotC(whole(lo, hi)), func() { total.Set(b.Add(total.Get(), pyStrTotal(b, b.Sub(hi, lo)))) })
	})
	aux := pyStrAux(b, s)
	k, t := count.Get(), total.Get()
	obj, extra := pyNewListWith(b, k, pyListCap(b, k), &t)
	slots, _ := pyListSlots(b, obj)
	at, i := b.Var(extra), b.Var(b.Const(0))
	scan(func(lo, hi kbuild.V) {
		slot := b.Var(b.Add(slots, b.Shl(i.Get(), 4)))
		if last {
			slot.Set(b.Add(slots, b.Shl(b.Sub(b.Sub(k, i.Get()), b.Const(1)), 4)))
		}
		b.Store64(slot.Get(), 0, b.Const(value.KindString))
		b.IfElse(whole(lo, hi), func() { b.Store64(slot.Get(), 8, spay) }, func() {
			ln := b.Sub(hi, lo)
			tt := pyStrTotal(b, ln)
			d := pyStrAt(b, at.Get(), tt, ln, aux)
			copyBytes(b, pyStrBytes(b, d), b.Add(hay, lo), ln)
			b.Store64(slot.Get(), 8, d)
			at.Set(b.Add(at.Get(), tt))
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(model.KList, obj)
}

// pyStrReplace is str.replace(old, new[, count]): the occurrences of old (a negative count: all)
// replaced by new, an empty old standing before every character and at the end; the str itself when
// nothing is replaced.
func pyStrReplace(b *kbuild.B) {
	pyArity(b, "replace", 2, 3, pyArgsClinic)
	s, spay := pyRecv(b, "replace")
	old, _ := pyStrArg(b, 1, "replace() argument 1 must be str, not ", true)
	nw, _ := pyStrArg(b, 2, "replace() argument 2 must be str, not ", true)
	limit := b.Var(b.ConstI(-1))
	b.If(b.Eq(b.Argc(), b.Const(4)), func() { limit.Set(pySsize(b, 3)) })
	n, m, w := b.Load32(s, cellBody), b.Load32(old, cellBody), b.Load32(nw, cellBody)
	hay, oldb, newb := pyStrBytes(b, s), pyStrBytes(b, old), pyStrBytes(b, nw)
	b.If(b.Zero(limit.Get()), func() { pySelf(b, spay) })
	same := b.And2(b.Eq(b.Arg(1).Kind, b.Arg(2).Kind), b.Eq(b.Arg(1).Payload, b.Arg(2).Payload))
	b.If(b.Or2(same, b.And2(b.Zero(m), b.Zero(w))), func() { pySelf(b, spay) })
	unl := b.Lt(limit.Get(), b.ConstI(0))
	k, from := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Zero(m), func() {
		slots := b.Add(pyChars(b, hay, pyAsciiFlag(b, s), b.Const(0), n), b.Const(1))
		k.Set(slots)
		b.If(b.And2(b.NotC(unl), b.LtU(limit.Get(), slots)), func() { k.Set(limit.Get()) })
	}, func() {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.And2(b.NotC(unl), b.GeU(k.Get(), limit.Get())), l.Break)
			at := findIn(b, hay, from.Get(), n, oldb, m, false, false)
			b.If(b.Eq(at, b.Const(notFound)), l.Break)
			k.Set(b.Add(k.Get(), b.Const(1)))
			from.Set(b.Add(at, m))
		})
	})
	b.If(b.Zero(k.Get()), func() { pySelf(b, spay) })
	total := b.Sub(b.Add(n, b.Mul(k.Get(), w)), b.Mul(k.Get(), m))
	b.If(b.GtU(total, b.Const(pyMaxStr)), func() { b.Raise("MemoryError", "") })
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	yes := b.Const(uint64(value.StrAsciiYes))
	b.If(b.And2(b.Eq(asciiState(b, s), yes), b.Eq(asciiState(b, nw), yes)), func() {
		aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes)))
	})
	d := pyNewStr(b, total, aux.Get())
	out, r := b.Var(pyStrBytes(b, d)), b.Var(b.Const(0))
	put := func(src, ln kbuild.V) {
		copyBytes(b, out.Get(), src, ln)
		out.Set(b.Add(out.Get(), ln))
	}
	b.IfElse(b.Zero(m), func() {
		p := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(r.Get(), k.Get()), l.Break)
			put(newb, w)
			r.Set(b.Add(r.Get(), b.Const(1)))
			b.If(b.GeU(p.Get(), n), l.Break)
			_, size := pyDecodeAt(b, hay, p.Get())
			put(b.Add(hay, p.Get()), size)
			p.Set(b.Add(p.Get(), size))
		})
		put(b.Add(hay, p.Get()), b.Sub(n, p.Get()))
	}, func() {
		pos := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(r.Get(), k.Get()), l.Break)
			at := findIn(b, hay, pos.Get(), n, oldb, m, false, false)
			put(b.Add(hay, pos.Get()), b.Sub(at, pos.Get()))
			put(newb, w)
			pos.Set(b.Add(at, m))
			r.Set(b.Add(r.Get(), b.Const(1)))
		})
		put(b.Add(hay, pos.Get()), b.Sub(n, pos.Get()))
	})
	b.AnswerKind(value.KindString, d)
}

// pyStrJoin is str.join of a list or a tuple of strs or str subclasses' instances (their text), any
// other iterable made a list first (coreout.CoerceSeq): the lone exact str itself (_PyUnicode_JoinArray's),
// else a fresh str, known ASCII when the separator and every item are.
func pyStrJoin(b *kbuild.B) {
	pyArity(b, "join", 1, 1, pyArgsO)
	sep, _ := pyRecv(b, "join")
	seq := b.Arg(1)
	slots, k := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(seq.Kind, b.Const(model.KTuple)), func() {
		t := b.And(seq.Payload, b.Const(0xffffffff))
		slots.Set(b.Add(t, b.Const(pyElemSlots)))
		k.Set(b.Load32(t, pyElemLen))
	}, func() {
		b.If(b.Ne(seq.Kind, b.Const(model.KList)), func() { b.Coerce(1, coreout.CoerceSeq) })
		obj := b.And(seq.Payload, b.Const(0xffffffff))
		b.If(b.NonZero(b.Load32(obj, objCell)), func() {
			p, n := pyListSlots(b, obj)
			slots.Set(p)
			k.Set(n)
		})
	})
	item := func(i kbuild.V) kbuild.Pair {
		e := b.Add(slots.Get(), b.Shl(i, 4))
		return kbuild.Pair{Kind: b.Load64(e, 0), Payload: b.Load64(e, 8)}
	}
	b.If(b.Eq(k.Get(), b.Const(1)), func() {
		x := item(b.Const(0))
		b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() { b.Answer(x.Kind, x.Payload) })
	})
	sn := b.Load32(sep, cellBody)
	yes := b.Const(uint64(value.StrAsciiYes))
	ascii := b.Var(b.Const(1))
	b.If(b.Ne(asciiState(b, sep), yes), func() { ascii.Set(b.Const(0)) })
	total, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k.Get()), l.Break)
		x := item(i.Get())
		p, _ := pyText(b, x, func() {
			b.Raise("TypeError", "sequence item %d: expected str instance, %v found", i.Get(), x.Kind, x.Payload)
		})
		b.If(b.Ne(asciiState(b, p), yes), func() { ascii.Set(b.Const(0)) })
		total.Set(b.Add(total.Get(), b.Load32(p, cellBody)))
		b.If(b.NonZero(i.Get()), func() { total.Set(b.Add(total.Get(), sn)) })
		b.If(b.GtU(total.Get(), b.Const(pyMaxStr)), func() {
			b.Raise("OverflowError", "join() result is too long for a Python string")
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.NonZero(ascii.Get()), func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
	d := pyNewStr(b, total.Get(), aux.Get())
	w := b.Var(pyStrBytes(b, d))
	i.Set(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k.Get()), l.Break)
		b.If(b.NonZero(i.Get()), func() {
			copyBytes(b, w.Get(), pyStrBytes(b, sep), sn)
			w.Set(b.Add(w.Get(), sn))
		})
		p := pyStrText(b, item(i.Get()))
		pn := b.Load32(p, cellBody)
		copyBytes(b, w.Get(), pyStrBytes(b, p), pn)
		w.Set(b.Add(w.Get(), pn))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, d)
}
