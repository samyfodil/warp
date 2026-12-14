package defs

import (
	"encoding/binary"
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The String.prototype core builtins read a string cell as WTF-8 with UTF-16 indices: an index counts
// a code unit, and a character of four bytes is two units, a pair a lone surrogate (three bytes)
// may be cut out of. A string classified ASCII (value.StrAsciiYes) has byte indices for them.

func init() {
	for _, d := range []struct {
		name, fn string
		build    func(b *kbuild.B)
	}{
		{"StringCharCodeAt", "charCodeAt", func(b *kbuild.B) { stringUnitMethod(b, unitCharCode) }},
		{"StringCharAt", "charAt", func(b *kbuild.B) { stringUnitMethod(b, unitCharAt) }},
		{"StringAt", "at", func(b *kbuild.B) { stringUnitMethod(b, unitAt) }},
		{"StringCodePointAt", "codePointAt", func(b *kbuild.B) { stringUnitMethod(b, unitCodePoint) }},
		{"StringSlice", "slice", stringSlice},
		{"StringSubstring", "substring", stringSubstring},
		{"StringSubstr", "substr", stringSubstr},
		{"StringRepeat", "repeat", stringRepeat},
		{"StringConcat", "concat", stringConcat},
		{"StringSplit", "split", stringSplit},
		{"StringReplace", "replace", func(b *kbuild.B) { stringReplace(b, false) }},
		{"StringReplaceAll", "replaceAll", func(b *kbuild.B) { stringReplace(b, true) }},
		{"StringPadStart", "padStart", func(b *kbuild.B) { stringPad(b, true) }},
		{"StringPadEnd", "padEnd", func(b *kbuild.B) { stringPad(b, false) }},
		{"StringStartsWith", "startsWith", func(b *kbuild.B) { stringSearch(b, searchStarts) }},
		{"StringEndsWith", "endsWith", func(b *kbuild.B) { stringSearch(b, searchEnds) }},
		{"StringIncludes", "includes", func(b *kbuild.B) { stringSearch(b, searchIncludes) }},
		{"StringIndexOf", "indexOf", func(b *kbuild.B) { stringSearch(b, searchIndexOf) }},
		{"StringLastIndexOf", "lastIndexOf", func(b *kbuild.B) { stringSearch(b, searchLastIndexOf) }},
		{"StringIsWellFormed", "isWellFormed", func(b *kbuild.B) { stringWellFormed(b, false) }},
		{"StringToWellFormed", "toWellFormed", func(b *kbuild.B) { stringWellFormed(b, true) }},
		{"StringToString", "toString", stringValueOf},
		{"StringValueOf", "valueOf", stringValueOf},
		{"StringTrim", "trim", func(b *kbuild.B) { stringTrim(b, true, true) }},
		{"StringTrimStart", "trimStart", func(b *kbuild.B) { stringTrim(b, true, false) }},
		{"StringTrimEnd", "trimEnd", func(b *kbuild.B) { stringTrim(b, false, true) }},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "String.prototype", Name: d.fn}}, Build: d.build})
	}
	kbuild.Register(kbuild.Def{Name: "StringFromCharCode", Core: true, JS: []kbuild.Binding{{Holder: "String", Name: "fromCharCode"}},
		Build: func(b *kbuild.B) { stringFrom(b, false) }})
	kbuild.Register(kbuild.Def{Name: "StringFromCodePoint", Core: true, JS: []kbuild.Binding{{Holder: "String", Name: "fromCodePoint"}},
		Build: func(b *kbuild.B) { stringFrom(b, true) }})
}

// jsStrCell is the flat, classified string cell of operand p, or asks Go (ask ends the path) to
// convert it: a value that is no string, a rope not yet flat, a string not yet classified.
func jsStrCell(b *kbuild.B, p kbuild.Pair, ask func()) kbuild.V {
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), ask)
	s := b.Var(b.And(p.Payload, b.Const(0xffffffff)))
	b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(s.Get(), consRight)), ask)
		s.Set(b.Load32(s.Get(), consLeft))
	})
	b.If(b.Zero(asciiState(b, s.Get())), ask)
	return s.Get()
}

// jsThisStr is the string cell of this: RequireObjectCoercible and ToString are Go's.
func jsThisStr(b *kbuild.B) kbuild.V {
	return jsStrCell(b, b.Recv(), func() { b.JSCoerceThis(coreout.CoerceThisString) })
}

// jsIntArg is ToIntegerOrInfinity of argument i as a signed word, saturated at 2^62 in magnitude, or
// dflt when the argument is missing or undefined.
func jsIntArg(b *kbuild.B, i int, dflt kbuild.V) kbuild.V {
	res := b.Var(dflt)
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		a := b.Arg(i)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() {
				b.JSCoerceArg(b.Const(uint64(i)), coreout.CoerceInteger)
			})
			res.Set(jsToInt(b, a.Payload))
		})
	})
	return res.Get()
}

// jsToInt is the integer part of the Number bits x as a signed word, a NaN 0, saturated at 2^62.
func jsToInt(b *kbuild.B, x kbuild.V) kbuild.V {
	res := b.Var(b.Const(0))
	b.IfElse(b.LtU(jsExp(b, x), b.Const(jsExpBias+62)), func() { res.Set(b.F2I(x)) }, func() {
		b.If(b.NotC(jsIsNaN(b, x)), func() {
			res.Set(b.Const(1 << 62))
			b.If(b.NonZero(b.And(x, b.Const(jsSignBit))), func() { res.Set(b.ConstI(-1 << 62)) })
		})
	})
	return res.Get()
}

// maxs and mins are the signed maximum and minimum.
func maxs(b *kbuild.B, x, y kbuild.V) kbuild.V {
	r := b.Var(x)
	b.If(b.Lt(x, y), func() { r.Set(y) })
	return r.Get()
}

func mins(b *kbuild.B, x, y kbuild.V) kbuild.V {
	r := b.Var(x)
	b.If(b.Gt(x, y), func() { r.Set(y) })
	return r.Get()
}

// clampIdx is the signed x clamped to [0, n].
func clampIdx(b *kbuild.B, x, n kbuild.V) kbuild.V { return mins(b, maxs(b, x, b.Const(0)), n) }

// charWidth is the byte length of the character whose first byte is c.
func charWidth(b *kbuild.B, c kbuild.V) kbuild.V {
	w := b.Var(b.Const(1))
	b.If(b.GeU(c, b.Const(0xC0)), func() { w.Set(b.Const(2)) })
	b.If(b.GeU(c, b.Const(0xE0)), func() { w.Set(b.Const(3)) })
	b.If(b.GeU(c, b.Const(0xF0)), func() { w.Set(b.Const(4)) })
	return w.Get()
}

// isASCII is whether string cell s is classified ASCII.
func isASCII(b *kbuild.B, s kbuild.V) kbuild.C {
	return b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes)))
}

// unitLen is the length of string cell s in UTF-16 units, counted once for a long string while the
// string cursor is on it.
func unitLen(b *kbuild.B, s kbuild.V) kbuild.V {
	n := b.Load32(s, cellBody)
	res := b.Var(n)
	b.If(b.NotC(isASCII(b, s)), func() {
		b.IfElse(strCursor(b, s, n), func() {
			c := b.Load32(b.Const(0), curUnits)
			b.IfElse(b.NonZero(c), func() { res.Set(c) }, func() {
				k := unitsTo(b, s, n)
				b.Store32(b.Const(0), curUnits, k)
				res.Set(k)
			})
		}, func() { res.Set(unitsTo(b, s, n)) })
	})
	return res.Get()
}

// The string cursor (mem.HdrStrCursor, as arenastr.UnitAt keeps it): the long string not all ASCII last read
// by unit, the code point read there and its count of units.
const (
	curKey   = int32(mem.HdrStrCursor)
	curPos   = int32(mem.HdrStrCursor + 8)
	curUnits = int32(mem.HdrStrCursor + 16)
)

// strCursor is whether string cell s, of n bytes, is long enough for the string cursor, which it
// moves to s, at its start, unless it is there already.
func strCursor(b *kbuild.B, s, n kbuild.V) kbuild.C {
	b.If(b.GeU(n, b.Const(mem.StrCursorMin)), func() {
		key := b.Or(s, b.Shl(n, 32))
		b.If(b.Ne(b.Load64(b.Const(0), curKey), key), func() {
			b.Store64(b.Const(0), curKey, key)
			b.Store64(b.Const(0), curPos, b.Const(0))
			b.Store64(b.Const(0), curUnits, b.Const(0))
		})
	})
	return b.GeU(n, b.Const(mem.StrCursorMin))
}

// unitsTo is the UTF-16 units in the first off bytes of string cell s.
func unitsTo(b *kbuild.B, s, off kbuild.V) kbuild.V {
	res := b.Var(off)
	b.If(b.NotC(isASCII(b, s)), func() {
		cnt := b.Var(b.Const(0))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), off), l.Break)
			c := b.Load8(b.Add(s, i.Get()), strBytes)
			b.If(b.Ne(b.And(c, b.Const(0xC0)), b.Const(0x80)), func() { cnt.Set(b.Add(cnt.Get(), b.Const(1))) })
			b.If(b.GeU(c, b.Const(0xF0)), func() { cnt.Set(b.Add(cnt.Get(), b.Const(1))) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		res.Set(cnt.Get())
	})
	return res.Get()
}

// unitToByte is the byte offset of unit u (0 to the length) of string cell s, and whether u is the
// second unit of a four-byte character, in which case the offset is that character's.
func unitToByte(b *kbuild.B, s, u kbuild.V) (kbuild.V, kbuild.V) {
	off := b.Var(u)
	half := b.Var(b.Const(0))
	b.If(b.NotC(isASCII(b, s)), func() {
		n := b.Load32(s, cellBody)
		off.Set(b.Const(0))
		cnt := b.Var(b.Const(0))
		long := strCursor(b, s, n)
		// A long string is walked from the code point last read in it, backwards when u is before
		// it and nearer it than the start.
		b.If(long, func() {
			pos := b.Load64(b.Const(0), curPos)
			cu := b.And(pos, b.Const(0xFFFFFFFF))
			b.If(b.Or2(b.GeU(u, cu), b.LtU(b.Sub(cu, u), u)), func() {
				cnt.Set(cu)
				off.Set(b.ShrU(pos, 32))
			})
		})
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(u, cnt.Get()), l.Break)
			off.Set(b.Sub(off.Get(), b.Const(1)))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Ne(b.And(b.Load8(b.Add(s, off.Get()), strBytes), b.Const(0xC0)), b.Const(0x80)), l.Break)
				off.Set(b.Sub(off.Get(), b.Const(1)))
			})
			units := b.Var(b.Const(1))
			b.If(b.GeU(b.Load8(b.Add(s, off.Get()), strBytes), b.Const(0xF0)), func() { units.Set(b.Const(2)) })
			cnt.Set(b.Sub(cnt.Get(), units.Get()))
		})
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(cnt.Get(), u), l.Break)
			b.If(b.GeU(off.Get(), n), l.Break)
			w := charWidth(b, b.Load8(b.Add(s, off.Get()), strBytes))
			units := b.Add(b.ShrU(w, 2), b.Const(1))
			b.If(b.GtU(b.Add(cnt.Get(), units), u), func() {
				half.Set(b.Const(1))
				l.Break()
			})
			cnt.Set(b.Add(cnt.Get(), units))
			off.Set(b.Add(off.Get(), w))
		})
		b.If(long, func() { b.Store64(b.Const(0), curPos, b.Or(cnt.Get(), b.Shl(off.Get(), 32))) })
	})
	return off.Get(), half.Get()
}

// decodeAt is the code point of the character of string cell s at byte off, and its width.
func decodeAt(b *kbuild.B, s, off kbuild.V) (kbuild.V, kbuild.V) {
	at := b.Add(s, off)
	c := b.Load8(at, strBytes)
	w := charWidth(b, c)
	cp := b.Var(c)
	cont := func(k int32) kbuild.V { return b.And(b.Load8(at, strBytes+k), b.Const(0x3f)) }
	b.If(b.Eq(w, b.Const(2)), func() {
		cp.Set(b.Or(b.Shl(b.And(c, b.Const(0x1f)), 6), cont(1)))
	})
	b.If(b.Eq(w, b.Const(3)), func() {
		cp.Set(b.Or(b.Or(b.Shl(b.And(c, b.Const(0xf)), 12), b.Shl(cont(1), 6)), cont(2)))
	})
	b.If(b.Eq(w, b.Const(4)), func() {
		cp.Set(b.Or(b.Or(b.Shl(b.And(c, b.Const(7)), 18), b.Shl(cont(1), 12)), b.Or(b.Shl(cont(2), 6), cont(3))))
	})
	return cp.Get(), w
}

// unitAtByte is the code unit at unit position of string cell s whose byte offset and half are off
// and half (unitToByte), and the width of its character.
func unitAtByte(b *kbuild.B, s, off, half kbuild.V) (kbuild.V, kbuild.V) {
	cp, w := decodeAt(b, s, off)
	u := b.Var(cp)
	b.If(b.Eq(w, b.Const(4)), func() {
		t := b.Sub(cp, b.Const(0x10000))
		b.IfElse(b.NonZero(half), func() { u.Set(b.Or(b.Const(0xDC00), b.And(t, b.Const(0x3ff)))) },
			func() { u.Set(b.Or(b.Const(0xD800), b.ShrU(t, 10))) })
	})
	return u.Get(), w
}

// allocStr is a fresh flat string cell of n bytes, its bytes for the caller to write, classified
// ASCII when ascii holds; a full allocation buffer asks for room before anything is written.
func allocStr(b *kbuild.B, n kbuild.V, ascii kbuild.C) kbuild.V {
	state := b.Var(b.Const(0))
	b.If(ascii, func() { state.Set(b.Const(uint64(value.StrAsciiYes) << 16)) })
	size := b.And(b.Add(n, b.Const(strBytes+7)), b.Const(^uint64(7)))
	cell := b.Load64(b.Const(0), mem.HdrHeapNext)
	end := b.Add(cell, size)
	b.If(b.GtU(end, b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(size) })
	b.Store64(b.Const(0), mem.HdrHeapNext, end)
	b.Store64(cell, 0, b.Or(b.Or(b.Shl(size, 32), b.Const(uint64(value.TagString))), state.Get()))
	b.Store32(cell, cellBody, n)
	b.Store32(cell, cellBody+4, n)
	return cell
}

// putUnit writes code unit u as WTF-8 at arena offset p (a string cell's content address): the bytes
// written, as a word.
func putUnit(b *kbuild.B, p, u kbuild.V) kbuild.V {
	w := b.Var(b.Const(1))
	b.IfElse(b.LtU(u, b.Const(0x80)), func() { b.Store8(p, 0, u) }, func() {
		b.IfElse(b.LtU(u, b.Const(0x800)), func() {
			b.Store8(p, 0, b.Or(b.ShrU(u, 6), b.Const(0xC0)))
			b.Store8(p, 1, b.Or(b.And(u, b.Const(0x3f)), b.Const(0x80)))
			w.Set(b.Const(2))
		}, func() {
			b.Store8(p, 0, b.Or(b.ShrU(u, 12), b.Const(0xE0)))
			b.Store8(p, 1, b.Or(b.And(b.ShrU(u, 6), b.Const(0x3f)), b.Const(0x80)))
			b.Store8(p, 2, b.Or(b.And(u, b.Const(0x3f)), b.Const(0x80)))
			w.Set(b.Const(3))
		})
	})
	return w.Get()
}

// answerUnitString answers the one-unit string of code unit u.
func answerUnitString(b *kbuild.B, u kbuild.V) {
	n := b.Var(b.Const(1))
	b.If(b.GeU(u, b.Const(0x80)), func() { n.Set(b.Const(2)) })
	b.If(b.GeU(u, b.Const(0x800)), func() { n.Set(b.Const(3)) })
	d := allocStr(b, n.Get(), b.LtU(u, b.Const(0x80)))
	putUnit(b, b.Add(d, b.Const(strBytes)), u)
	b.AnswerKind(value.KindString, d)
}

func answerEmptyString(b *kbuild.B) {
	b.AnswerKind(value.KindString, allocStr(b, b.Const(0), b.Eq(b.Const(0), b.Const(0))))
}

const (
	unitCharCode = iota
	unitCharAt
	unitAt
	unitCodePoint
)

// stringUnitMethod is charCodeAt, charAt, at and codePointAt: the unit at the position
// ToIntegerOrInfinity makes of the argument, counted from the end for at when negative.
// On an ASCII string the unit is the byte, read first for a Number position that is an integer
// within the string. Elsewhere the walk to the position is the range check: it is past the end when
// it stops at the last byte and not inside a pair. Only at counts every unit, for a position
// counted from the end.
func stringUnitMethod(b *kbuild.B, mode int) {
	s := jsThisStr(b)
	answer := func(u kbuild.V) {
		if mode == unitCharCode || mode == unitCodePoint {
			jsAnswerNumber(b, b.I2F(u))
		} else {
			answerUnitString(b, u)
		}
	}
	b.If(b.And2(b.GtU(b.Argc(), b.Const(0)), isASCII(b, s)), func() {
		a := b.Arg(0)
		b.If(b.Eq(a.Kind, b.Const(value.KindNumber)), func() {
			i := b.F2I(a.Payload)
			b.If(b.And2(b.Eq(b.I2F(i), a.Payload), b.LtU(i, b.Load32(s, cellBody))), func() {
				answer(b.Load8(b.Add(s, i), strBytes))
			})
		})
	})
	posArg := jsIntArg(b, 0, b.Const(0))
	out := func() {
		switch mode {
		case unitCharCode:
			jsAnswerNumber(b, b.Const(jsNaN))
		case unitCharAt:
			answerEmptyString(b)
		default:
			b.AnswerKind(value.KindUndefined, b.Const(0))
		}
	}
	posVar := b.Var(posArg)
	b.If(isASCII(b, s), func() {
		n := b.Load32(s, cellBody)
		if mode == unitAt {
			b.If(b.Lt(posArg, b.Const(0)), func() { posVar.Set(b.Add(posArg, n)) })
		}
		b.If(b.GeU(posVar.Get(), n), out)
		answer(b.Load8(b.Add(s, posVar.Get()), strBytes))
	})
	if mode == unitAt {
		b.If(b.Lt(posArg, b.Const(0)), func() { posVar.Set(b.Add(posArg, unitLen(b, s))) })
	}
	pos := posVar.Get()
	b.If(b.Lt(pos, b.Const(0)), out)
	off, half := unitToByte(b, s, pos)
	b.If(b.And2(b.Zero(half), b.GeU(off, b.Load32(s, cellBody))), out)
	u, w := unitAtByte(b, s, off, half)
	if mode == unitCodePoint {
		answer(codePointOf(b, s, off, half, u, w))
	} else {
		answer(u)
	}
}

// codePointOf is String.prototype.codePointAt's result at the unit u of the character at off: the
// whole code point at the first unit of a pair, the unit itself at the second, and for a lone
// high surrogate stored as three bytes followed by a lone low one, the pair they make.
func codePointOf(b *kbuild.B, s, off, half, u, w kbuild.V) kbuild.V {
	cp := b.Var(u)
	b.If(b.And2(b.Eq(w, b.Const(4)), b.Zero(half)), func() {
		c, _ := decodeAt(b, s, off)
		cp.Set(c)
	})
	b.If(b.And2(b.Eq(w, b.Const(3)), b.LtU(b.Sub(u, b.Const(0xD800)), b.Const(0x400))), func() {
		next := b.Add(off, b.Const(3))
		b.If(b.LtU(next, b.Load32(s, cellBody)), func() {
			c, nw := decodeAt(b, s, next)
			b.If(b.And2(b.Eq(nw, b.Const(3)), b.LtU(b.Sub(c, b.Const(0xDC00)), b.Const(0x400))), func() {
				cp.Set(b.Add(b.Add(b.Shl(b.Sub(u, b.Const(0xD800)), 10), b.Sub(c, b.Const(0xDC00))), b.Const(0x10000)))
			})
		})
	})
	return cp.Get()
}

// answerSubstring answers units from to to (from <= to, both within the string) of string cell s,
// which has n: s itself for all of it, else a new string, cut through a pair at either end as a
// lone surrogate.
func answerSubstring(b *kbuild.B, s, from, to, n kbuild.V) {
	b.If(b.Eq(from, to), func() { answerEmptyString(b) })
	b.If(b.And2(b.Zero(from), b.Eq(to, n)), func() { b.AnswerKind(value.KindString, s) })
	offA, halfA := unitToByte(b, s, from)
	offB, halfB := unitToByte(b, s, to)
	start := b.Add(offA, b.Shl(halfA, 2))
	total := b.Add(b.Sub(offB, start), b.Mul(b.Add(halfA, halfB), b.Const(3)))
	d := allocStr(b, total, isASCII(b, s))
	p := b.Var(b.Add(d, b.Const(strBytes)))
	b.If(b.NonZero(halfA), func() {
		u, _ := unitAtByte(b, s, offA, halfA)
		p.Set(b.Add(p.Get(), putUnit(b, p.Get(), u)))
	})
	p.Set(copyBytes(b, p.Get(), b.Add(b.Add(s, b.Const(strBytes)), start), b.Sub(offB, start)))
	b.If(b.NonZero(halfB), func() {
		u, _ := unitAtByte(b, s, offB, b.Const(0))
		putUnit(b, p.Get(), u)
	})
	b.AnswerKind(value.KindString, d)
}

// stringSlice is slice(start, end): both counted from the end when negative.
func stringSlice(b *kbuild.B) {
	s := jsThisStr(b)
	n := unitLen(b, s)
	rel := func(x kbuild.V) kbuild.V {
		r := b.Var(mins(b, x, n))
		b.If(b.Lt(x, b.Const(0)), func() { r.Set(maxs(b, b.Add(x, n), b.Const(0))) })
		return r.Get()
	}
	from := rel(jsIntArg(b, 0, b.Const(0)))
	to := rel(jsIntArg(b, 1, n))
	answerSubstring(b, s, mins(b, from, to), to, n)
}

// stringSubstring is substring(start, end): both clamped to the string, the smaller first.
func stringSubstring(b *kbuild.B) {
	s := jsThisStr(b)
	n := unitLen(b, s)
	x := clampIdx(b, jsIntArg(b, 0, b.Const(0)), n)
	y := clampIdx(b, jsIntArg(b, 1, n), n)
	from, to := mins(b, x, y), maxs(b, x, y)
	answerSubstring(b, s, from, to, n)
}

// stringSubstr is substr(start, length): start counted from the end when negative.
func stringSubstr(b *kbuild.B) {
	s := jsThisStr(b)
	n := unitLen(b, s)
	st := jsIntArg(b, 0, b.Const(0))
	start := b.Var(mins(b, st, n))
	b.If(b.Lt(st, b.Const(0)), func() { start.Set(maxs(b, b.Add(st, n), b.Const(0))) })
	rest := b.Sub(n, start.Get())
	length := clampIdx(b, jsIntArg(b, 1, rest), rest)
	answerSubstring(b, s, start.Get(), b.Add(start.Get(), length), n)
}

// isSpace is whether code point c is JavaScript white space or a line terminator.
func isSpace(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Or2(inRange(b, c, 9, 5), b.Eq(c, b.Const(0x20)), b.Eq(c, b.Const(0xA0)), b.Eq(c, b.Const(0x1680)),
		inRange(b, c, 0x2000, 11), inRange(b, c, 0x2028, 2), b.Eq(c, b.Const(0x202F)), b.Eq(c, b.Const(0x205F)),
		b.Eq(c, b.Const(0x3000)), b.Eq(c, b.Const(0xFEFF)))
}

// stringTrim is trim, trimStart and trimEnd: the string without the white space at the ends asked,
// polling after each character of it. An ASCII string's white space is its bytes 9 to 13 and 32.
func stringTrim(b *kbuild.B, start, end bool) {
	s := jsThisStr(b)
	n := b.Load32(s, cellBody)
	i := b.Var(b.Const(0))
	j := b.Var(n)
	b.IfElse(isASCII(b, s), func() {
		space := func(at kbuild.V) kbuild.C {
			c := b.Load8(b.Add(s, at), strBytes)
			return b.Or2(b.Eq(c, b.Const(0x20)), b.LeU(b.Sub(c, b.Const(9)), b.Const(4)))
		}
		if start {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), j.Get()), l.Break)
				b.If(b.NotC(space(i.Get())), l.Break)
				i.Set(b.Add(i.Get(), b.Const(1)))
				b.Poll()
			})
		}
		if end {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.LeU(j.Get(), i.Get()), l.Break)
				b.If(b.NotC(space(b.Sub(j.Get(), b.Const(1)))), l.Break)
				j.Set(b.Sub(j.Get(), b.Const(1)))
				b.Poll()
			})
		}
	}, func() {
		if start {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), j.Get()), l.Break)
				cp, w := decodeAt(b, s, i.Get())
				b.If(b.NotC(isSpace(b, cp)), l.Break)
				i.Set(b.Add(i.Get(), w))
				b.Poll()
			})
		}
		if end {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.LeU(j.Get(), i.Get()), l.Break)
				k := b.Var(b.Sub(j.Get(), b.Const(1)))
				b.Loop(func(m *kbuild.Loop) {
					b.If(b.LeU(k.Get(), i.Get()), m.Break)
					b.If(b.Ne(b.And(b.Load8(b.Add(s, k.Get()), strBytes), b.Const(0xC0)), b.Const(0x80)), m.Break)
					k.Set(b.Sub(k.Get(), b.Const(1)))
				})
				cp, _ := decodeAt(b, s, k.Get())
				b.If(b.NotC(isSpace(b, cp)), l.Break)
				j.Set(k.Get())
				b.Poll()
			})
		}
	})
	b.If(b.And2(b.Zero(i.Get()), b.Eq(j.Get(), n)), func() { b.AnswerKind(value.KindString, s) })
	total := b.Sub(j.Get(), i.Get())
	d := allocStr(b, total, isASCII(b, s))
	copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(b.Add(s, b.Const(strBytes)), i.Get()), total)
	b.AnswerKind(value.KindString, d)
}

// jsThisAgain is the cell jsThisStr found, for a kernel that needs it where registers are short.
func jsThisAgain(b *kbuild.B) kbuild.V { return jsStrAgain(b, b.Recv()) }

// jsStrAgain is the cell jsStrCell found for operand p.
func jsStrAgain(b *kbuild.B, p kbuild.Pair) kbuild.V {
	s := b.Var(b.And(p.Payload, b.Const(0xffffffff)))
	b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() { s.Set(b.Load32(s.Get(), consLeft)) })
	return s.Get()
}

// stringRepeat is repeat(count): the string count times. A negative count and an infinite one are a
// RangeError, an empty string or a count of 0 give the empty string, a result past the longest string
// is a RangeError. A string that starts with a lone low surrogate and ends with a lone high one meets
// itself as a pair at each seam, which is written as the one four-byte character (the bytes a + of the
// copies makes). It writes the string once, then copies what it has written (fillRepeat).
func stringRepeat(b *kbuild.B) {
	jsThisStr(b)
	n := jsIntArg(b, 0, b.Const(0))
	b.If(b.Lt(n, b.Const(0)), func() { b.Raise("RangeError", "Invalid count value") })
	b.If(b.GtU(b.Argc(), b.Const(0)), func() {
		b.If(b.And2(b.Eq(b.Arg(0).Kind, b.Const(value.KindNumber)), b.Eq(b.Arg(0).Payload, b.Const(jsInf))), func() {
			b.Raise("RangeError", "Invalid count value")
		})
	})
	b.If(b.Or2(b.Zero(n), b.Zero(b.Load32(jsThisAgain(b), cellBody))), func() { answerEmptyString(b) })
	b.If(b.Gt(n, b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	b.If(b.Gt(b.Mul(n, unitLen(b, jsThisAgain(b))), b.Const(value.MaxStringLength)), func() {
		b.Raise("RangeError", "Invalid string length")
	})
	m := b.Load32(jsThisAgain(b), cellBody)
	pair := b.Var(b.Const(0))
	b.If(b.GeU(m, b.Const(6)), func() {
		first := b.Add(jsThisAgain(b), b.Const(strBytes))
		last := b.Add(first, b.Sub(m, b.Const(3)))
		b.If(b.And2(loneLow(b, first), loneHigh(b, last)), func() { pair.Set(joinPair(b, last, first)) })
	})
	total := b.Var(b.Mul(n, m))
	b.If(b.NonZero(pair.Get()), func() { total.Set(b.Sub(total.Get(), b.Shl(b.Sub(n, b.Const(1)), 1))) })
	d := allocStr(b, total.Get(), isASCII(b, jsThisAgain(b)))
	p := b.Var(b.Add(d, b.Const(strBytes)))
	b.IfElse(b.Zero(pair.Get()), func() {
		copyBytes(b, p.Get(), b.Add(jsThisAgain(b), b.Const(strBytes)), m)
		fillRepeat(b, p.Get(), m, total.Get())
	}, func() {
		// The low surrogate, then mid and the pair for each seam, then mid and the high surrogate.
		p.Set(copyBytes(b, p.Get(), b.Add(jsThisAgain(b), b.Const(strBytes)), b.Const(3)))
		mid := b.Sub(m, b.Const(6))
		b.If(b.GtU(n, b.Const(1)), func() {
			b.Store32(copyBytes(b, p.Get(), b.Add(jsThisAgain(b), b.Const(strBytes+3)), mid), 0, pair.Get())
			per := b.Sub(m, b.Const(2))
			rest := b.Mul(b.Sub(n, b.Const(1)), per)
			fillRepeat(b, p.Get(), per, rest)
			p.Set(b.Add(p.Get(), rest))
		})
		s := jsThisAgain(b)
		p.Set(copyBytes(b, p.Get(), b.Add(s, b.Const(strBytes+3)), mid))
		copyBytes(b, p.Get(), b.Add(b.Add(s, b.Const(strBytes-3)), m), b.Const(3))
	})
	b.AnswerKind(value.KindString, d)
}

// loneLow and loneHigh are whether the three bytes at arena offset p encode a lone low or high
// surrogate.
func loneLow(b *kbuild.B, p kbuild.V) kbuild.C {
	return b.And2(b.Eq(b.Load8(p, 0), b.Const(0xED)), b.GeU(b.Load8(p, 1), b.Const(0xB0)))
}

func loneHigh(b *kbuild.B, p kbuild.V) kbuild.C {
	c := b.Load8(p, 1)
	return b.And2(b.Eq(b.Load8(p, 0), b.Const(0xED)), b.GeU(c, b.Const(0xA0)), b.LtU(c, b.Const(0xB0)))
}

// joinPair is the four bytes, as a little-endian word, of the character the lone high surrogate at
// hi and the lone low one at lo make together.
func joinPair(b *kbuild.B, hi, lo kbuild.V) kbuild.V {
	unit := func(p kbuild.V) kbuild.V {
		return b.Or(b.Const(0xD000), b.Or(b.Shl(b.And(b.Load8(p, 1), b.Const(0x3F)), 6), b.And(b.Load8(p, 2), b.Const(0x3F))))
	}
	return fourBytes(b, pairCode(b, unit(hi), unit(lo)))
}

// pairCode is the code point of high surrogate hi and low surrogate lo.
func pairCode(b *kbuild.B, hi, lo kbuild.V) kbuild.V {
	return b.Add(b.Const(0x10000), b.Add(b.Shl(b.Sub(hi, b.Const(0xD800)), 10), b.Sub(lo, b.Const(0xDC00))))
}

// fourBytes is the UTF-8 of supplementary code point cp, as a little-endian word.
func fourBytes(b *kbuild.B, cp kbuild.V) kbuild.V {
	return b.Or(b.Or(b.Or(b.Const(0xF0), b.ShrU(cp, 18)),
		b.Shl(b.Or(b.Const(0x80), b.And(b.ShrU(cp, 12), b.Const(0x3F))), 8)),
		b.Or(b.Shl(b.Or(b.Const(0x80), b.And(b.ShrU(cp, 6), b.Const(0x3F))), 16),
			b.Shl(b.Or(b.Const(0x80), b.And(cp, b.Const(0x3F))), 24)))
}

// putSeam copies the n bytes of WTF-8 at src to p, in a string whose bytes start at base: a lone low
// surrogate starting them after a lone high one ending at p joins it as one four-byte character. It
// is the end of what it wrote.
func putSeam(b *kbuild.B, base, p, src, n kbuild.V) kbuild.V {
	q, from, cnt := b.Var(p), b.Var(src), b.Var(n)
	b.If(b.And2(b.GeU(n, b.Const(3)), b.GeU(b.Sub(p, base), b.Const(3))), func() {
		hi := b.Sub(p, b.Const(3))
		b.If(b.And2(loneLow(b, src), loneHigh(b, hi)), func() {
			b.Store32(hi, 0, joinPair(b, hi, src))
			q.Set(b.Add(p, b.Const(1)))
			from.Set(b.Add(src, b.Const(3)))
			cnt.Set(b.Sub(n, b.Const(3)))
		})
	})
	return copyBytes(b, q.Get(), from.Get(), cnt.Get())
}

// fillBlock is the most fillRepeat copies between polls, in bytes.
const fillBlock = 1 << 16

// fillRepeat fills the n bytes at p with the first w of them (written, 0 < w <= n) over and over:
// each copy reads the width written before it, which doubles, cut into blocks with a poll after each.
func fillRepeat(b *kbuild.B, p, w, n kbuild.V) {
	limit := b.Add(p, n)
	width := b.Var(w)
	at := b.Var(b.Add(p, w))
	next := b.Var(b.Add(p, b.Shl(w, 1)))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(at.Get(), limit), l.Break)
		hi := mins(b, mins(b, b.Add(at.Get(), b.Const(fillBlock)), next.Get()), limit)
		at.Set(copyBytes(b, at.Get(), b.Sub(at.Get(), width.Get()), b.Sub(hi, at.Get())))
		b.Poll()
		b.If(b.Eq(at.Get(), next.Get()), func() {
			width.Set(b.Shl(width.Get(), 1))
			next.Set(b.Add(at.Get(), width.Get()))
		})
	})
}

// divU is x / y and x % y, for x below 2^30 and y not 0: shift and subtract.
func divU(b *kbuild.B, x, y kbuild.V) (kbuild.V, kbuild.V) {
	q, r, xs := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(x)
	i := b.Var(b.Const(30))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(i.Get()), l.Break)
		r.Set(b.Or(b.Shl(r.Get(), 1), b.And(b.ShrU(xs.Get(), 29), b.Const(1))))
		xs.Set(b.Shl(xs.Get(), 1))
		q.Set(b.Shl(q.Get(), 1))
		b.If(b.GeU(r.Get(), y), func() {
			r.Set(b.Sub(r.Get(), y))
			q.Set(b.Or(q.Get(), b.Const(1)))
		})
		i.Set(b.Sub(i.Get(), b.Const(1)))
	})
	return q.Get(), r.Get()
}

// stringPad is padStart (atStart) and padEnd: this filled out to ToLength(maxLength) units with
// copies of the filler, " " when it is missing or undefined, the last copy cut short. The filler is
// converted only when padding is needed; an empty one pads nothing; a length past the longest
// string is a RangeError. An ASCII filler's bytes double into place. Any other filler fills k whole
// copies and a cut one: a lone high surrogate meeting a lone low one at a seam joins it as one
// four-byte character, so the first two copies are written one by one and the bytes the second
// added repeat from there on (a joined seam leaves the filler's high surrogate at the end); a copy
// cut inside a pair ends with the pair's high surrogate. The cell is allocated for k+1 copies and
// this, and gives back what it did not use.
func stringPad(b *kbuild.B, atStart bool) {
	s := jsThisStr(b)
	n := jsIntArg(b, 0, b.Const(0))
	ln := unitLen(b, s)
	b.If(b.Le(n, ln), func() { b.AnswerKind(value.KindString, s) })
	fill := b.Var(b.Const(0))
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		a := b.Arg(1)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			fill.Set(jsStrCell(b, a, func() { b.JSCoerceArg(b.Const(1), coreout.CoerceString) }))
		})
	})
	f := fill.Get()
	plain := b.Var(b.Const(1))
	b.If(b.NonZero(f), func() {
		b.If(b.Zero(b.Load32(f, cellBody)), func() { b.AnswerKind(value.KindString, s) })
		b.If(b.NotC(isASCII(b, f)), func() { plain.Set(b.Const(0)) })
	})
	b.If(b.Gt(n, b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	padLen := b.Sub(n, ln)
	again := func() kbuild.V { return jsThisAgain(b) }
	filler := func() kbuild.V { return jsStrAgain(b, b.Arg(1)) }
	b.If(b.NonZero(plain.Get()), func() {
		d := allocStr(b, b.Add(b.Load32(s, cellBody), padLen), isASCII(b, s))
		pad := b.Add(d, b.Const(strBytes))
		if atStart {
			s := again()
			copyBytes(b, b.Add(pad, padLen), b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody))
		} else {
			s := again()
			pad = copyBytes(b, pad, b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody))
		}
		w := b.Var(b.Const(1))
		b.IfElse(b.Zero(fill.Get()), func() { b.Store8(pad, 0, b.Const(' ')) }, func() {
			f := filler()
			w.Set(mins(b, b.Load32(f, cellBody), padLen))
			copyBytes(b, pad, b.Add(f, b.Const(strBytes)), w.Get())
		})
		fillRepeat(b, pad, w.Get(), padLen)
		b.AnswerKind(value.KindString, d)
	})
	k, r := divU(b, padLen, unitLen(b, f))
	d := allocStr(b, b.Add(b.Load32(again(), cellBody), b.Mul(b.Add(k, b.Const(1)), b.Load32(filler(), cellBody))), b.Ne(b.Const(0), b.Const(0)))
	p := b.Var(b.Add(d, b.Const(strBytes)))
	if !atStart {
		s := again()
		p.Set(copyBytes(b, p.Get(), b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody)))
	}
	b.If(b.NonZero(k), func() {
		f := filler()
		p.Set(putSeam(b, b.Add(d, b.Const(strBytes)), p.Get(), b.Add(f, b.Const(strBytes)), b.Load32(f, cellBody)))
		b.If(b.GtU(k, b.Const(1)), func() {
			f := filler()
			fb := b.Load32(f, cellBody)
			c1 := p.Get()
			per := b.Sub(putSeam(b, b.Add(d, b.Const(strBytes)), c1, b.Add(f, b.Const(strBytes)), fb), c1)
			from := b.Var(c1)
			rest := b.Mul(b.Sub(k, b.Const(1)), per)
			p.Set(b.Add(c1, rest))
			b.If(b.Ne(per, fb), func() {
				from.Set(b.Sub(c1, b.Const(3)))
				copyBytes(b, b.Sub(p.Get(), b.Const(3)), b.Add(f, b.Add(fb, b.Const(strBytes-3))), b.Const(3))
			})
			fillRepeat(b, from.Get(), per, rest)
		})
	})
	b.If(b.NonZero(r), func() {
		f := filler()
		off, half := unitToByte(b, f, r)
		p.Set(putSeam(b, b.Add(d, b.Const(strBytes)), p.Get(), b.Add(f, b.Const(strBytes)), off))
		b.If(b.NonZero(half), func() {
			u, _ := unitAtByte(b, filler(), off, b.Const(0))
			p.Set(b.Add(p.Get(), putUnit(b, p.Get(), u)))
		})
	})
	if atStart {
		s := again()
		p.Set(putSeam(b, b.Add(d, b.Const(strBytes)), p.Get(), b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody)))
	}
	shrinkStr(b, d, b.Sub(p.Get(), b.Add(d, b.Const(strBytes))))
	b.AnswerKind(value.KindString, d)
}

// shrinkStr cuts string cell d, the last one allocated, to n bytes, giving the rest back.
func shrinkStr(b *kbuild.B, d, n kbuild.V) {
	size := b.And(b.Add(n, b.Const(strBytes+7)), b.Const(^uint64(7)))
	b.Store64(d, 0, b.Or(b.And(b.Load64(d, 0), b.Const(0xffffffff)), b.Shl(size, 32)))
	b.Store32(d, cellBody, n)
	b.Store32(d, cellBody+4, n)
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(d, size))
}

const (
	searchStarts = iota
	searchEnds
	searchIncludes
	searchIndexOf
	searchLastIndexOf
)

// stringSearch is startsWith, endsWith, includes, indexOf and lastIndexOf. The search string is
// "undefined" when missing (ToString of the argument undefined), and must be no RegExp for the
// first three. A search string whose first unit is no low surrogate and whose last is no high one
// matches where its bytes do, on a character's first byte: a byte search, the unit positions
// converted at its ends (a position inside a pair starts at the character after it). Any other is
// compared unit by unit, as it may match half a pair. The searches poll at every position.
func stringSearch(b *kbuild.B, mode int) {
	s := jsThisStr(b)
	co := coreout.CoerceString
	if mode <= searchIncludes {
		co = coreout.CoerceSearchString
	}
	nd := b.Var(b.Const(0))
	b.IfElse(b.Zero(b.Argc()), func() {
		d := allocStr(b, b.Const(9), b.Eq(b.Const(0), b.Const(0)))
		b.Store64(d, strBytes, b.Const(binary.LittleEndian.Uint64([]byte("undefine"))))
		b.Store8(d, strBytes+8, b.Const('d'))
		nd.Set(d)
	}, func() {
		nd.Set(jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), co) }))
	})
	n := unitLen(b, s)
	notFoundAnswer := func() {
		if mode >= searchIndexOf {
			jsAnswerNumber(b, b.Const(math.Float64bits(-1)))
		} else {
			answerBool(b, b.Const(0))
		}
	}
	foundAnswer := func(u kbuild.V) {
		if mode >= searchIndexOf {
			jsAnswerNumber(b, b.I2F(u))
		} else {
			answerBool(b, b.Const(1))
		}
	}
	var at kbuild.V
	switch mode {
	case searchEnds:
		at = b.Sub(clampIdx(b, jsIntArg(b, 1, n), n), unitLen(b, nd.Get()))
		b.If(b.Lt(at, b.Const(0)), notFoundAnswer)
	case searchLastIndexOf:
		pos := b.Var(b.Const(1 << 62))
		b.If(b.GtU(b.Argc(), b.Const(1)), func() {
			a := b.Arg(1)
			b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
				b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { b.JSCoerceArg(b.Const(1), coreout.CoerceNumber) })
				b.If(b.NotC(jsIsNaN(b, a.Payload)), func() { pos.Set(jsToInt(b, a.Payload)) })
			})
		})
		m := unitLen(b, nd.Get())
		b.If(b.Gt(m, n), notFoundAnswer)
		at = mins(b, clampIdx(b, pos.Get(), n), b.Sub(n, m))
	default:
		at = clampIdx(b, jsIntArg(b, 1, b.Const(0)), n)
	}
	nb := b.Load32(nd.Get(), cellBody)
	b.If(b.Zero(nb), func() { foundAnswer(at) })
	plain := b.Var(b.Const(1))
	b.If(b.And2(b.NotC(isASCII(b, nd.Get())), b.GeU(nb, b.Const(3))), func() {
		p := b.Add(nd.Get(), b.Const(strBytes))
		b.If(b.Or2(loneLow(b, p), loneHigh(b, b.Add(p, b.Sub(nb, b.Const(3))))), func() { plain.Set(b.Const(0)) })
	})
	b.If(b.NonZero(plain.Get()), func() {
		s := jsThisAgain(b)
		hay, hb, needle := b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody), b.Add(nd.Get(), b.Const(strBytes))
		off, half := unitToByte(b, s, at)
		switch mode {
		case searchStarts, searchEnds:
			b.If(b.Or2(b.NonZero(half), b.GtU(b.Add(off, nb), hb)), notFoundAnswer)
			b.If(bytesEq(b, b.Add(hay, off), needle, nb), func() { foundAnswer(at) })
			notFoundAnswer()
		case searchIncludes, searchIndexOf:
			from := b.Var(off)
			b.If(b.NonZero(half), func() { from.Set(b.Add(off, b.Const(4))) })
			i := findIn(b, hay, from.Get(), hb, needle, nb, false, true)
			b.If(b.Eq(i, b.Const(notFound)), notFoundAnswer)
			foundAnswer(unitsTo(b, jsThisAgain(b), i))
		case searchLastIndexOf:
			i := findIn(b, hay, b.Const(0), mins(b, b.Add(off, nb), hb), needle, nb, true, true)
			b.If(b.Eq(i, b.Const(notFound)), notFoundAnswer)
			foundAnswer(unitsTo(b, jsThisAgain(b), i))
		}
	})
	off, half := unitToByte(b, jsThisAgain(b), at)
	c := b.Var(b.Add(b.Shl(off, 1), half))
	switch mode {
	case searchStarts, searchEnds:
		b.If(unitsMatch(b, nd.Get(), c.Get()), func() { foundAnswer(at) })
	case searchIncludes, searchIndexOf:
		i := b.Var(at)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(b.ShrU(c.Get(), 1), b.Load32(jsThisAgain(b), cellBody)), l.Break)
			b.Poll()
			b.If(unitsMatch(b, nd.Get(), c.Get()), func() { foundAnswer(i.Get()) })
			c.Set(curNext(b, c.Get(), curWidth(b, jsThisAgain(b), c.Get())))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	case searchLastIndexOf:
		i := b.Var(at)
		b.Loop(func(l *kbuild.Loop) {
			b.Poll()
			b.If(unitsMatch(b, nd.Get(), c.Get()), func() { foundAnswer(i.Get()) })
			b.If(b.Zero(i.Get()), l.Break)
			c.Set(curPrev(b, jsThisAgain(b), c.Get()))
			i.Set(b.Sub(i.Get(), b.Const(1)))
		})
	}
	notFoundAnswer()
}

// A unit cursor is a position in a string cell's units: the byte offset of its character times two,
// plus one at the second unit of a four-byte character.

// curUnit is the code unit at cursor c of string cell s and the width of its character.
func curUnit(b *kbuild.B, s, c kbuild.V) (kbuild.V, kbuild.V) {
	return unitAtByte(b, s, b.ShrU(c, 1), b.And(c, b.Const(1)))
}

// curNext is the cursor after c, whose character is w bytes wide.
func curNext(b *kbuild.B, c, w kbuild.V) kbuild.V {
	r := b.Var(b.Add(b.And(c, b.Const(^uint64(1))), b.Shl(w, 1)))
	b.If(b.And2(b.Eq(w, b.Const(4)), b.Zero(b.And(c, b.Const(1)))), func() { r.Set(b.Add(c, b.Const(1))) })
	return r.Get()
}

// curPrev is the cursor before c (not the first) in string cell s.
func curPrev(b *kbuild.B, s, c kbuild.V) kbuild.V {
	r := b.Var(b.Sub(c, b.Const(1)))
	b.If(b.Zero(b.And(c, b.Const(1))), func() {
		p := b.Var(b.Sub(b.ShrU(c, 1), b.Const(1)))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Ne(b.And(b.Load8(b.Add(s, p.Get()), strBytes), b.Const(0xC0)), b.Const(0x80)), l.Break)
			p.Set(b.Sub(p.Get(), b.Const(1)))
		})
		r.Set(b.Shl(p.Get(), 1))
		b.If(b.GeU(b.Load8(b.Add(s, p.Get()), strBytes), b.Const(0xF0)), func() { r.Set(b.Add(b.Shl(p.Get(), 1), b.Const(1))) })
	})
	return r.Get()
}

// curWidth is the byte width of the character at cursor c of string cell s.
func curWidth(b *kbuild.B, s, c kbuild.V) kbuild.V {
	return charWidth(b, b.Load8(b.Add(s, b.ShrU(c, 1)), strBytes))
}

// unitsMatch is whether the units of string cell nd are this string's from cursor c on.
func unitsMatch(b *kbuild.B, nd, c kbuild.V) kbuild.C {
	hc, nc := b.Var(c), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(b.ShrU(nc.Get(), 1), b.Load32(nd, cellBody)), l.Break)
		b.If(b.GeU(b.ShrU(hc.Get(), 1), b.Load32(jsThisAgain(b), cellBody)), l.Break)
		hu, _ := curUnit(b, jsThisAgain(b), hc.Get())
		nu, _ := curUnit(b, nd, nc.Get())
		b.If(b.Ne(hu, nu), l.Break)
		hc.Set(curNext(b, hc.Get(), curWidth(b, jsThisAgain(b), hc.Get())))
		nc.Set(curNext(b, nc.Get(), curWidth(b, nd, nc.Get())))
	})
	return b.GeU(b.ShrU(nc.Get(), 1), b.Load32(nd, cellBody))
}

// stringValueOf is toString and valueOf: this when it is a String, a String object's [[StringData]]
// (its internal TagPrimitive cell's value), anything else Go's (thisStringValue: a TypeError).
func stringValueOf(b *kbuild.B) {
	p := b.Recv()
	b.If(b.Eq(p.Kind, b.Const(value.KindObject)), func() {
		box := b.Load32(b.And(p.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.And2(b.NonZero(box), b.Eq(b.Load8(box, 0), b.Const(uint64(value.TagPrimitive)))), func() {
			b.If(b.Eq(b.Load64(box, cellBody), b.Const(value.KindString)), func() {
				b.AnswerKind(value.KindString, b.Load64(box, cellBody+8))
			})
		})
	})
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), func() { b.JSCoerceThis(coreout.CoerceThisStringValue) })
	b.AnswerKind(value.KindString, p.Payload)
}

// stringWellFormed is isWellFormed and toWellFormed (fix). A lone surrogate is a surrogate's three
// bytes in WTF-8 (ED A0..BF x: a pair is one four-byte character) and makes a string ill-formed;
// toWellFormed writes U+FFFD in its place, as many bytes (EF BF BD), and answers this when there
// is none.
func stringWellFormed(b *kbuild.B, fix bool) {
	s := jsThisStr(b)
	ok := func() {
		if fix {
			b.AnswerKind(value.KindString, s)
		} else {
			answerBool(b, b.Const(1))
		}
	}
	b.If(isASCII(b, s), ok)
	at := loneAt(b, s, b.Const(0))
	b.If(b.Eq(at, b.Const(notFound)), ok)
	if !fix {
		answerBool(b, b.Const(0))
	}
	n := b.Load32(s, cellBody)
	d := allocStr(b, n, b.Ne(b.Const(0), b.Const(0)))
	s = jsThisAgain(b)
	copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody))
	p := b.Var(at)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), b.Const(notFound)), l.Break)
		q := b.Add(d, p.Get())
		b.Store8(q, strBytes, b.Const(0xEF))
		b.Store8(q, strBytes+1, b.Const(0xBF))
		b.Store8(q, strBytes+2, b.Const(0xBD))
		p.Set(loneAt(b, d, b.Add(p.Get(), b.Const(3))))
	})
	b.AnswerKind(value.KindString, d)
}

// loneAt is the byte offset of the first lone surrogate of string cell s at from or after, or
// notFound: eight bytes at a time tested for ED (a zero byte of the word xor ED in every lane),
// polling after each word, then up to eight one by one.
func loneAt(b *kbuild.B, s, from kbuild.V) kbuild.V {
	i := b.Var(from)
	b.Loop(func(l *kbuild.Loop) {
		b.Loop(func(w *kbuild.Loop) {
			b.If(b.GtU(b.Add(i.Get(), b.Const(8)), b.Load32(s, cellBody)), w.Break)
			b.If(hasZeroByte(b, b.Xor(b.Load64(b.Add(s, i.Get()), strBytes), b.Const(0xED*lanes))), w.Break)
			i.Set(b.Add(i.Get(), b.Const(8)))
			b.Poll()
		})
		k := b.Var(b.Const(8))
		b.Loop(func(c *kbuild.Loop) {
			b.If(b.Zero(k.Get()), c.Break)
			b.If(b.GeU(i.Get(), b.Load32(s, cellBody)), func() {
				i.Set(b.Const(notFound))
				l.Break()
			})
			q := b.Add(s, i.Get())
			b.If(b.Eq(b.Load8(q, strBytes), b.Const(0xED)), func() {
				b.If(b.GeU(b.Load8(q, strBytes+1), b.Const(0xA0)), l.Break)
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
			k.Set(b.Sub(k.Get(), b.Const(1)))
		})
		b.Poll()
	})
	return i.Get()
}

// stringConcat is String.prototype.concat: this and the arguments as strings, joined into a fresh
// flat string (putSeam joins a lone high surrogate and a lone low one meeting at a seam), a
// RangeError past the longest string. An argument that is no flat, classified string goes to Go's
// ToString first, in order, after this.
func stringConcat(b *kbuild.B) {
	s := jsThisStr(b)
	b.If(b.Zero(b.Argc()), func() {
		this := b.Recv()
		b.Answer(this.Kind, this.Payload)
	})
	total, ascii := b.Var(b.Load32(s, cellBody)), b.Var(b.Const(1))
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(0)) })
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), b.Argc()), l.Break)
		c := jsStrCell(b, b.ArgAt(i.Get()), func() { b.JSCoerceArg(i.Get(), coreout.CoerceString) })
		total.Set(b.Add(total.Get(), b.Load32(c, cellBody)))
		b.If(b.Ne(asciiState(b, c), b.Const(uint64(value.StrAsciiYes))), func() { ascii.Set(b.Const(0)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	// A joined pair is still two units: the units are the parts', counted only when the bytes could
	// pass the longest string's units.
	b.If(b.GtU(total.Get(), b.Const(value.MaxStringLength)), func() {
		units := b.Var(unitLen(b, jsThisAgain(b)))
		k := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(k.Get(), b.Argc()), l.Break)
			units.Set(b.Add(units.Get(), unitLen(b, jsStrAgain(b, b.ArgAt(k.Get())))))
			k.Set(b.Add(k.Get(), b.Const(1)))
			b.Poll()
		})
		b.If(b.GtU(units.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	d := allocStr(b, total.Get(), b.NonZero(ascii.Get()))
	b.If(b.Zero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiNo) })
	this := jsThisAgain(b)
	p := b.Var(copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(this, b.Const(strBytes)), b.Load32(this, cellBody)))
	k := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(k.Get(), b.Argc()), l.Break)
		c := jsStrAgain(b, b.ArgAt(k.Get()))
		p.Set(putSeam(b, b.Add(d, b.Const(strBytes)), p.Get(), b.Add(c, b.Const(strBytes)), b.Load32(c, cellBody)))
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
	n := b.Sub(p.Get(), b.Add(d, b.Const(strBytes)))
	b.If(b.Ne(n, total.Get()), func() { shrinkStr(b, d, n) })
	b.AnswerKind(value.KindString, d)
}

// stringFrom is String.fromCharCode (ToUint16 of each argument) and String.fromCodePoint (each
// argument an integral Number from 0 to 0x10FFFF, else a RangeError naming it). A low surrogate
// following a high one is one four-byte character. An argument that is no Number goes to Go's
// ToNumber first, in order.
func stringFrom(b *kbuild.B, codePoint bool) {
	unitOf := func(i kbuild.V) kbuild.V {
		a := b.ArgAt(i)
		b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { b.JSCoerceArg(i, coreout.CoerceNumber) })
		if !codePoint {
			return b.And(jsUint32(b, a.Payload), b.Const(0xFFFF))
		}
		cp := b.Var(b.Const(0))
		x := a.Payload
		b.If(b.NonZero(b.And(x, b.Const(jsMagMask))), func() {
			bad := func() { b.Raise("RangeError", "Invalid code point %r", b.Add(i, b.Const(1))) }
			b.If(b.Or2(b.NonZero(b.And(x, b.Const(jsSignBit))), b.GeU(jsExp(b, x), b.Const(jsExpBias+21))), bad)
			n := b.F2I(x)
			b.If(b.Or2(b.Ne(b.I2F(n), x), b.GtU(n, b.Const(0x10FFFF))), bad)
			cp.Set(n)
		})
		return cp.Get()
	}
	total, units, ascii := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), b.Argc()), l.Break)
		u := unitOf(i.Get())
		w := b.Var(b.Const(1))
		b.If(b.GeU(u, b.Const(0x80)), func() {
			ascii.Set(b.Const(0))
			w.Set(b.Const(2))
		})
		b.If(b.GeU(u, b.Const(0x800)), func() { w.Set(b.Const(3)) })
		units.Set(b.Add(units.Get(), b.Const(1)))
		b.If(b.GeU(u, b.Const(0x10000)), func() {
			w.Set(b.Const(4))
			units.Set(b.Add(units.Get(), b.Const(1)))
		})
		total.Set(b.Add(total.Get(), w.Get()))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.GtU(units.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, total.Get(), b.NonZero(ascii.Get()))
	b.If(b.Zero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiNo) })
	base := b.Add(d, b.Const(strBytes))
	p, high := b.Var(base), b.Var(b.Const(0))
	k := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(k.Get(), b.Argc()), l.Break)
		u := unitOf(k.Get())
		next := b.Var(b.Const(0))
		b.IfElse(b.And2(b.NonZero(high.Get()), b.LtU(u, b.Const(0x10000)), b.Eq(b.And(u, b.Const(0xFC00)), b.Const(0xDC00))), func() {
			b.Store32(b.Sub(p.Get(), b.Const(3)), 0, fourBytes(b, pairCode(b, high.Get(), u)))
			p.Set(b.Add(p.Get(), b.Const(1)))
		}, func() {
			b.IfElse(b.GeU(u, b.Const(0x10000)), func() {
				b.Store32(p.Get(), 0, fourBytes(b, u))
				p.Set(b.Add(p.Get(), b.Const(4)))
			}, func() {
				p.Set(b.Add(p.Get(), putUnit(b, p.Get(), u)))
				b.If(b.Eq(b.And(u, b.Const(0xFC00)), b.Const(0xD800)), func() { next.Set(u) })
			})
		})
		high.Set(next.Get())
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
	n := b.Sub(p.Get(), base)
	b.If(b.Ne(n, total.Get()), func() { shrinkStr(b, d, n) })
	b.AnswerKind(value.KindString, d)
}

// The states a split resumes at after a callback.
const (
	splitAtSymbol = 1 + iota
	splitArrayOf
)

// stringSplit is String.prototype.split(separator, limit). An object separator's @@split answers for
// it (CallAtSymbol), before anything converts this; without one, this, the limit (ToUint32) and the
// separator convert in that order. The pieces are written one after another in the heap as they are
// found, and the array made after them walks them; an array past the dense ceiling is Go's
// (CallArrayOf). An empty separator gives each code unit, a pair's halves as lone surrogates. A
// separator whose first unit is no low surrogate and whose last is no high one matches where its bytes
// do (findIn); any other is compared unit by unit, as it may match half a pair.
func stringSplit(b *kbuild.B) {
	this := b.Recv()
	b.If(b.Or2(b.Eq(this.Kind, b.Const(value.KindUndefined)), b.Eq(this.Kind, b.Const(value.KindNull))), func() {
		b.Raise("TypeError", "String.prototype.split called on null or undefined")
	})
	b.If(b.NonZero(b.Argc()), func() {
		sep := b.Arg(0)
		b.If(isObjectKind(b, sep.Kind), func() {
			b.If(b.Zero(b.Resume()), func() {
				b.Callback(coreout.CallAtSymbol, b.Const(splitAtSymbol), b.Const(0), sep,
					kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(uint64(coreout.SymSplit))})
			})
			a := b.CallAnswer()
			b.If(b.Ne(a.Kind, b.Const(value.KindMissing)), func() { b.Answer(a.Kind, a.Payload) })
		})
	})
	b.If(b.Eq(b.Resume(), b.Const(splitArrayOf)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	jsThisStr(b)
	lim := b.Var(b.Const(1<<32 - 1))
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		a := b.Arg(1)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindNumber)), func() { b.JSCoerceArg(b.Const(1), coreout.CoerceNumber) })
			lim.Set(jsUint32(b, a.Payload))
		})
	})
	given := b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		b.If(b.Ne(b.Arg(0).Kind, b.Const(value.KindUndefined)), func() { given.Set(b.Const(1)) })
	})
	r := b.Var(b.Const(0))
	b.If(b.NonZero(given.Get()), func() {
		r.Set(jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) }))
	})
	first := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.Zero(lim.Get()), func() { answerPieces(b, first, b.Const(0)) })
	whole := func() {
		elems := newArray(b, b.Const(1))
		b.Store64(elems, elemCellBase, b.Const(value.KindString))
		b.Store64(elems, elemCellBase+8, jsThisAgain(b))
		b.AnswerKind(value.KindObject, b.Sub(elems, b.Const(exoObjTotal)))
	}
	b.If(b.Zero(given.Get()), whole)
	k := b.Var(b.Const(0))
	nr := b.Load32(r.Get(), cellBody)
	b.If(b.Zero(nr), func() {
		c := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), lim.Get()), l.Break)
			b.Poll()
			s := jsThisAgain(b)
			b.If(b.GeU(b.ShrU(c.Get(), 1), b.Load32(s, cellBody)), l.Break)
			u, w := curUnit(b, s, c.Get())
			n := b.Var(b.Const(1))
			b.If(b.GeU(u, b.Const(0x80)), func() { n.Set(b.Const(2)) })
			b.If(b.GeU(u, b.Const(0x800)), func() { n.Set(b.Const(3)) })
			d := allocStr(b, n.Get(), b.LtU(u, b.Const(0x80)))
			b.If(b.GeU(u, b.Const(0x80)), func() { markASCII(b, d, value.StrAsciiNo) })
			putUnit(b, b.Add(d, b.Const(strBytes)), u)
			k.Set(b.Add(k.Get(), b.Const(1)))
			c.Set(curNext(b, c.Get(), w))
		})
		answerPieces(b, first, k.Get())
	})
	b.If(b.Zero(b.Load32(jsThisAgain(b), cellBody)), whole)
	at := b.Var(b.Const(0))
	piece := func(to kbuild.V) {
		splitPiece(b, at.Get(), to)
		k.Set(b.Add(k.Get(), b.Const(1)))
		b.If(b.Eq(k.Get(), lim.Get()), func() { answerPieces(b, first, k.Get()) })
	}
	plain := b.Var(b.Const(1))
	b.If(b.And2(b.NotC(isASCII(b, r.Get())), b.GeU(nr, b.Const(3))), func() {
		p := b.Add(r.Get(), b.Const(strBytes))
		b.If(b.Or2(loneLow(b, p), loneHigh(b, b.Add(p, b.Sub(nr, b.Const(3))))), func() { plain.Set(b.Const(0)) })
	})
	b.IfElse(b.NonZero(plain.Get()), func() {
		b.Loop(func(l *kbuild.Loop) {
			b.Poll()
			s := jsThisAgain(b)
			m := findIn(b, b.Add(s, b.Const(strBytes)), b.ShrU(at.Get(), 1), b.Load32(s, cellBody),
				b.Add(r.Get(), b.Const(strBytes)), b.Load32(r.Get(), cellBody), false, true)
			b.If(b.Eq(m, b.Const(notFound)), l.Break)
			piece(b.Shl(m, 1))
			at.Set(b.Shl(b.Add(m, b.Load32(r.Get(), cellBody)), 1))
		})
	}, func() {
		pos := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			s := jsThisAgain(b)
			b.If(b.GeU(b.ShrU(pos.Get(), 1), b.Load32(s, cellBody)), l.Break)
			b.Poll()
			b.IfElse(unitsMatch(b, r.Get(), pos.Get()), func() {
				piece(pos.Get())
				n := b.Var(unitLen(b, r.Get()))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.Zero(n.Get()), l.Break)
					pos.Set(curNext(b, pos.Get(), curWidth(b, jsThisAgain(b), pos.Get())))
					n.Set(b.Sub(n.Get(), b.Const(1)))
				})
				at.Set(pos.Get())
			}, func() {
				pos.Set(curNext(b, pos.Get(), curWidth(b, jsThisAgain(b), pos.Get())))
			})
		})
	})
	piece(b.Shl(b.Load32(jsThisAgain(b), cellBody), 1))
	answerPieces(b, first, k.Get())
}

// splitPiece writes this string's units from cursor from to cursor to as a new string cell, a pair cut
// at either end as a lone surrogate.
func splitPiece(b *kbuild.B, from, to kbuild.V) {
	s := jsThisAgain(b)
	offA, halfA := b.ShrU(from, 1), b.And(from, b.Const(1))
	offB, halfB := b.ShrU(to, 1), b.And(to, b.Const(1))
	start := b.Add(offA, b.Shl(halfA, 2))
	total := b.Var(b.Add(b.Sub(offB, start), b.Mul(b.Add(halfA, halfB), b.Const(3))))
	b.If(b.Eq(from, to), func() { total.Set(b.Const(0)) })
	ascii := isASCII(b, s)
	d := allocStr(b, total.Get(), ascii)
	b.If(b.NotC(ascii), func() {
		s := jsThisAgain(b)
		p := b.Var(b.Add(d, b.Const(strBytes)))
		b.If(b.Ne(from, to), func() {
			b.If(b.NonZero(halfA), func() {
				u, _ := unitAtByte(b, s, offA, halfA)
				p.Set(b.Add(p.Get(), putUnit(b, p.Get(), u)))
			})
			p.Set(copyBytes(b, p.Get(), b.Add(b.Add(s, b.Const(strBytes)), start), b.Sub(offB, start)))
			b.If(b.NonZero(halfB), func() {
				u, _ := unitAtByte(b, s, offB, b.Const(0))
				putUnit(b, p.Get(), u)
			})
		})
		classifyStr(b, d)
	})
	b.If(ascii, func() {
		copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(b.Add(jsThisAgain(b), b.Const(strBytes)), offA), b.Sub(offB, offA))
	})
}

// newArray is the elements cell of a fresh Array of n slots for the caller to fill (each a string's
// 16 bytes), the array object just before it.
func newArray(b *kbuild.B, n kbuild.V) kbuild.V { return newArrayFmt(b, n, value.ElemFmtHoley) }

// newArrayFmt is newArray whose elements cell has format f (a 16-byte one).
func newArrayFmt(b *kbuild.B, n kbuild.V, f uint16) kbuild.V {
	esize := b.Add(b.Shl(n, 4), b.Const(elemCellBase))
	arr := b.Load64(b.Const(0), mem.HdrHeapNext)
	need := b.Add(esize, b.Const(exoObjTotal))
	b.If(b.GtU(b.Add(arr, need), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(need) })
	elems := b.Add(arr, b.Const(exoObjTotal))
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(elems, esize))
	b.Store64(elems, 0, b.Or(b.Shl(esize, 32), b.Const(uint64(value.ElemTagWord(f)))))
	b.Store64(elems, cellBody+value.ElemLengthOff, b.Or(b.Shl(n, 32), n))
	b.Store64(elems, cellBody+value.ElemFlagsOff, b.Const(0))
	b.Store64(arr, 0, b.Const(exoObjHeader))
	b.Store64(arr, 8, b.Const(0))
	b.Store64(arr, 16, b.Const(0))
	b.Store64(arr, 24, b.Const(0))
	b.Store64(arr, mem.CellHeaderSize+value.ObjEntriesOff, b.Const(0))
	b.Store32(arr, mem.CellHeaderSize+value.ObjProtoOff, b.Load32(b.Const(0), mem.HdrArrayProto))
	b.Store32(arr, objCell, elems)
	return elems
}

// answerPieces answers an Array of the n string cells written one after another from cell first on.
func answerPieces(b *kbuild.B, first, n kbuild.V) {
	b.If(b.GtU(n, b.Const(value.MaxDenseElems)), func() {
		num := func(x kbuild.V) kbuild.Pair { return kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: x} }
		b.Callback(coreout.CallArrayOf, b.Const(splitArrayOf), b.Const(0), num(first), num(n))
	})
	elems := newArray(b, n)
	at, i := b.Var(first), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		slot := b.Add(elems, b.Add(b.Shl(i.Get(), 4), b.Const(elemCellBase)))
		b.Store64(slot, 0, b.Const(value.KindString))
		b.Store64(slot, 8, at.Get())
		at.Set(b.Add(at.Get(), b.ShrU(b.Load64(at.Get(), 0), 32)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindObject, b.Sub(elems, b.Const(exoObjTotal)))
}

// classifyStr classifies the string cell d it has written: ASCII unless a byte has its top bit.
func classifyStr(b *kbuild.B, d kbuild.V) {
	n := b.Load32(d, cellBody)
	state := b.Var(b.Const(uint64(value.StrAsciiYes)))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		x := b.Var(b.Load64(b.Add(d, i.Get()), strBytes))
		rest := b.Sub(n, i.Get())
		b.If(b.LtU(rest, b.Const(8)), func() { x.Set(b.And(x.Get(), b.Sub(shlv(b, b.Const(1), b.Shl(rest, 3)), b.Const(1)))) })
		b.If(b.NonZero(b.And(x.Get(), b.Const(0x8080808080808080))), func() {
			state.Set(b.Const(uint64(value.StrAsciiNo)))
			l.Break()
		})
		i.Set(b.Add(i.Get(), b.Const(8)))
	})
	aux := b.Load8(d, strAux)
	b.Store8(d, strAux, b.Or(b.And(aux, b.Const(uint64(^value.StrAsciiMask&0xff))), state.Get()))
}

// The states a replace resumes at after a callback. From replaceCollect on, replaceAll's function has
// answered for state - replaceCollect matches, the answer the chunks of their strings (collectChunk to
// a chunk), aux the cursor to search on from.
const (
	replaceAtSymbol = 1 + iota
	replaceCalled
	replaceCollect
)

// collectChunk is the strings in each chunk of a replaceAll's function answers.
const collectChunk = 1 << 20

// noMatch is a cursor no string reaches.
const noMatch = 1 << 62

// A replacer is the replacement of the k-th match, from cursor mc to me: its bytes, its units (umc and
// ume the units before the match's ends, n this string's), and its writing at p of a string whose bytes
// start at base.
type replacer struct {
	bytes func(k, mc, me kbuild.V) kbuild.V
	units func(k, umc, ume, n kbuild.V) kbuild.V
	put   func(base, p, k, mc, me kbuild.V) kbuild.V
}

// stringReplacer is the replacer whose k-th replacement is string cell r(k).
func stringReplacer(b *kbuild.B, r func(k kbuild.V) kbuild.V) replacer {
	return replacer{
		bytes: func(k, _, _ kbuild.V) kbuild.V { return b.Load32(r(k), cellBody) },
		units: func(k, _, _, _ kbuild.V) kbuild.V { return unitLen(b, r(k)) },
		put: func(base, p, k, _, _ kbuild.V) kbuild.V {
			c := r(k)
			return putSeam(b, base, p, b.Add(c, b.Const(strBytes)), b.Load32(c, cellBody))
		},
	}
}

// stringReplace is String.prototype.replace (the first occurrence) and replaceAll (each, searching on
// past the one before; an empty search string occurs before every unit and at the end). An object
// search value's @@replace answers for it (CallAtSymbol; replaceAll's checks a RegExp's flags first),
// before anything converts this; without one, this, the search value and a replacement that is no
// function convert in that order. A function is called with the match, its position and the string
// (CallReplace), replaceAll's for each match in order before anything is written (CallCollect); a
// template's $$, $&, $` and $' expand, anything else is itself. The answer is this itself when there is
// no match; else a first pass sizes it and a second writes it, joining a lone high surrogate and a
// lone low one that meet. A RangeError past the longest string.
func stringReplace(b *kbuild.B, all bool) {
	name, sym := "replace", coreout.SymReplace
	if all {
		name, sym = "replaceAll", coreout.SymReplaceAll
	}
	this := b.Recv()
	b.If(b.Or2(b.Eq(this.Kind, b.Const(value.KindUndefined)), b.Eq(this.Kind, b.Const(value.KindNull))), func() {
		b.Raise("TypeError", "String.prototype."+name+" called on null or undefined")
	})
	b.If(b.NonZero(b.Argc()), func() {
		sv := b.Arg(0)
		b.If(isObjectKind(b, sv.Kind), func() {
			b.If(b.Zero(b.Resume()), func() {
				regExpReplace(b, sv, all)
				b.Callback(coreout.CallAtSymbol, b.Const(replaceAtSymbol), b.Const(0), sv,
					kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(uint64(sym))})
			})
			a := b.CallAnswer()
			b.If(b.And2(b.Eq(b.Resume(), b.Const(replaceAtSymbol)), b.Ne(a.Kind, b.Const(value.KindMissing))), func() {
				b.Answer(a.Kind, a.Payload)
			})
		})
	})
	jsThisStr(b)
	nd := b.Var(b.Const(0))
	b.IfElse(b.Zero(b.Argc()), func() { nd.Set(undefinedStr(b)) }, func() {
		nd.Set(jsStrCell(b, b.Arg(0), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) }))
	})
	fn := b.Var(b.Const(0))
	rep := b.Var(b.Const(0))
	b.IfElse(b.LtU(b.Argc(), b.Const(2)), func() { rep.Set(undefinedStr(b)) }, func() {
		r := b.Arg(1)
		b.IfElse(b.Eq(r.Kind, b.Const(value.KindFunction)), func() { fn.Set(b.Const(1)) }, func() {
			rep.Set(jsStrCell(b, r, func() { b.JSCoerceArg(b.Const(1), coreout.CoerceString) }))
		})
	})
	call := func(c coreout.Call, state, mc, aux kbuild.V) {
		pos := b.Add(unitsTo(b, jsThisAgain(b), b.ShrU(mc, 1)), b.And(mc, b.Const(1)))
		b.Callback(c, state, aux, b.Arg(1), kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(pos)})
	}
	b.If(b.NonZero(fn.Get()), func() {
		if !all {
			b.If(b.Ne(b.Resume(), b.Const(replaceCalled)), func() {
				mc, _ := nextMatch(b, nd.Get(), b.Const(0))
				b.If(b.Eq(mc, b.Const(noMatch)), func() { answerThis(b) })
				call(coreout.CallReplace, b.Const(replaceCalled), mc, b.Const(0))
			})
			buildReplace(b, needle(b, nd.Get()), false, stringReplacer(b, func(kbuild.V) kbuild.V { return b.CallAnswer().Payload }), nil)
			return
		}
		st := b.Resume()
		from := b.Var(b.Const(0))
		b.If(b.GeU(st, b.Const(replaceCollect)), func() { from.Set(b.ResumeAux()) })
		mc, me := nextMatch(b, nd.Get(), from.Get())
		b.If(b.Ne(mc, b.Const(noMatch)), func() {
			k := b.Var(b.Const(0))
			b.If(b.GeU(st, b.Const(replaceCollect)), func() { k.Set(b.Sub(st, b.Const(replaceCollect))) })
			call(coreout.CallCollect, b.Add(b.Const(replaceCollect+1), k.Get()), mc, afterMatch(b, nd.Get(), mc, me))
		})
		b.If(b.LtU(st, b.Const(replaceCollect)), func() { answerThis(b) })
		buildReplace(b, needle(b, nd.Get()), true, stringReplacer(b, func(k kbuild.V) kbuild.V {
			chunk := elemPayload(b, b.CallAnswer().Payload, b.ShrU(k, 20))
			return elemPayload(b, chunk, b.And(k, b.Const(collectChunk-1)))
		}), nil)
	})
	replaceASCII(b, nd.Get(), rep.Get(), all)
	buildReplace(b, needle(b, nd.Get()), all, replacer{
		bytes: func(_, mc, me kbuild.V) kbuild.V { return template(b, rep.Get(), nd.Get(), mc, me, nil, nil) },
		units: func(_, umc, ume, n kbuild.V) kbuild.V {
			return template(b, rep.Get(), nd.Get(), umc, ume, &templateUnits{n}, nil)
		},
		put: func(base, p, _, mc, me kbuild.V) kbuild.V {
			at := b.Var(p)
			template(b, rep.Get(), nd.Get(), mc, me, nil, &templateOut{base, at})
			return at.Get()
		},
	}, nil)
}

// replaceASCII answers a replace whose this string, search string and replacement are ASCII, the
// search string not empty and the replacement without a $: each match's bytes swapped for the
// replacement's. Anything else falls through.
func replaceASCII(b *kbuild.B, nd, rep kbuild.V, all bool) {
	nb := b.Load32(nd, cellBody)
	ok := b.Var(b.Const(0))
	b.If(b.NonZero(nb), func() {
		b.If(b.And2(asciiOf(b, jsThisAgain(b)), b.And2(asciiOf(b, nd), asciiOf(b, rep))), func() { ok.Set(b.Const(1)) })
	})
	b.If(b.NonZero(ok.Get()), func() {
		rb := b.Load32(rep, cellBody)
		rp := b.Add(rep, b.Const(strBytes))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), rb), l.Break)
			b.If(b.Eq(b.Load8(b.Add(rp, i.Get()), 0), b.Const('$')), func() { ok.Set(b.Const(0)) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	b.If(b.NonZero(ok.Get()), func() {
		hb := b.Load32(jsThisAgain(b), cellBody)
		np := b.Add(nd, b.Const(strBytes))
		count, from, first := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.Poll()
			m := findIn(b, b.Add(jsThisAgain(b), b.Const(strBytes)), from.Get(), hb, np, nb, false, true)
			b.If(b.Eq(m, b.Const(notFound)), l.Break)
			count.Set(b.Add(count.Get(), b.Const(1)))
			from.Set(b.Add(m, nb))
			if !all {
				first.Set(m)
				l.Break()
			}
		})
		b.If(b.Zero(count.Get()), func() { answerThis(b) })
		rb := b.Load32(rep, cellBody)
		total := b.Sub(b.Add(hb, b.Mul(count.Get(), rb)), b.Mul(count.Get(), nb))
		b.If(b.GtU(total, b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
		d := allocStr(b, total, b.Eq(b.Const(0), b.Const(0)))
		sp := b.Add(jsThisAgain(b), b.Const(strBytes))
		p := b.Var(b.Add(d, b.Const(strBytes)))
		from.Set(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(count.Get()), l.Break)
			b.Poll()
			m := first.Get()
			if all {
				m = findIn(b, sp, from.Get(), hb, np, nb, false, true)
			}
			p.Set(copyBytes(b, p.Get(), b.Add(sp, from.Get()), b.Sub(m, from.Get())))
			p.Set(copyBytes(b, p.Get(), b.Add(rep, b.Const(strBytes)), rb))
			from.Set(b.Add(m, nb))
			count.Set(b.Sub(count.Get(), b.Const(1)))
		})
		copyBytes(b, p.Get(), b.Add(sp, from.Get()), b.Sub(hb, from.Get()))
		b.AnswerKind(value.KindString, d)
	})
}

// asciiOf is whether flat string cell s is ASCII, classifying it first when it is not yet.
func asciiOf(b *kbuild.B, s kbuild.V) kbuild.C {
	b.If(b.Zero(asciiState(b, s)), func() { classifyStr(b, s) })
	return isASCII(b, s)
}

// elemPayload is the payload of slot i of the dense array object arr.
func elemPayload(b *kbuild.B, arr, i kbuild.V) kbuild.V {
	return b.Load64(b.Add(b.Load32(arr, objCell), b.Shl(i, 4)), elemCellBase+8)
}

// undefinedStr is a new string cell "undefined", ToString of a missing argument.
func undefinedStr(b *kbuild.B) kbuild.V {
	d := allocStr(b, b.Const(9), b.Eq(b.Const(0), b.Const(0)))
	b.Store64(d, strBytes, b.Const(binary.LittleEndian.Uint64([]byte("undefine"))))
	b.Store8(d, strBytes+8, b.Const('d'))
	return d
}

// answerThis answers this string, the flat cell jsThisStr found.
func answerThis(b *kbuild.B) { b.AnswerKind(value.KindString, jsThisAgain(b)) }

// nextMatch is the cursor of the first occurrence of string cell nd in this string at or after cursor
// from, and the cursor after it; noMatch when there is none. A search string whose first unit is no
// low surrogate and whose last is no high one matches where its bytes do (findIn), on a character's
// first byte; any other is compared unit by unit. An empty one occurs at from itself.
func nextMatch(b *kbuild.B, nd, from kbuild.V) (kbuild.V, kbuild.V) {
	mc, me := b.Var(b.Const(noMatch)), b.Var(b.Const(0))
	nb := b.Load32(nd, cellBody)
	hb := b.Load32(jsThisAgain(b), cellBody)
	b.If(b.LeU(b.ShrU(from, 1), hb), func() {
		b.If(b.Zero(nb), func() {
			mc.Set(from)
			me.Set(from)
		})
		plain := b.Var(b.Const(1))
		b.If(b.And2(b.NotC(isASCII(b, nd)), b.GeU(nb, b.Const(3))), func() {
			p := b.Add(nd, b.Const(strBytes))
			b.If(b.Or2(loneLow(b, p), loneHigh(b, b.Add(p, b.Sub(nb, b.Const(3))))), func() { plain.Set(b.Const(0)) })
		})
		b.IfElse(b.And2(b.NonZero(plain.Get()), b.NonZero(nb)), func() {
			start := b.Var(b.ShrU(from, 1))
			b.If(b.NonZero(b.And(from, b.Const(1))), func() { start.Set(b.Add(start.Get(), b.Const(4))) })
			s := jsThisAgain(b)
			m := findIn(b, b.Add(s, b.Const(strBytes)), start.Get(), hb, b.Add(nd, b.Const(strBytes)), nb, false, true)
			b.If(b.Ne(m, b.Const(notFound)), func() {
				mc.Set(b.Shl(m, 1))
				me.Set(b.Shl(b.Add(m, nb), 1))
			})
		}, func() {
			b.If(b.NonZero(nb), func() {
				pos := b.Var(from)
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(b.ShrU(pos.Get(), 1), b.Load32(jsThisAgain(b), cellBody)), l.Break)
					b.Poll()
					b.If(unitsMatch(b, nd, pos.Get()), func() {
						mc.Set(pos.Get())
						me.Set(advanceUnits(b, pos.Get(), unitLen(b, nd)))
						l.Break()
					})
					pos.Set(curNext(b, pos.Get(), curWidth(b, jsThisAgain(b), pos.Get())))
				})
			})
		})
	})
	return mc.Get(), me.Get()
}

// advanceUnits is cursor c of this string moved on by n units.
func advanceUnits(b *kbuild.B, c, n kbuild.V) kbuild.V {
	pos, left := b.Var(c), b.Var(n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(left.Get()), l.Break)
		pos.Set(curNext(b, pos.Get(), curWidth(b, jsThisAgain(b), pos.Get())))
		left.Set(b.Sub(left.Get(), b.Const(1)))
	})
	return pos.Get()
}

// afterMatch is the cursor replaceAll searches on from after the match from mc to me: me, or for an
// empty search string the next unit's, noMatch past the end.
func afterMatch(b *kbuild.B, nd, mc, me kbuild.V) kbuild.V {
	r := b.Var(me)
	b.If(b.Zero(b.Load32(nd, cellBody)), func() {
		s := jsThisAgain(b)
		r.Set(b.Const(noMatch))
		b.If(b.LtU(b.ShrU(mc, 1), b.Load32(s, cellBody)), func() { r.Set(curNext(b, mc, curWidth(b, s, mc))) })
	})
	return r.Get()
}

// A matcher finds what buildReplace replaces in this string: next, the cursors of the first match at
// or after cursor from, noMatch when there is none; after, the cursor the search goes on from past the
// match from mc to me.
type matcher struct {
	next  func(from kbuild.V) (mc, me kbuild.V)
	after func(mc, me kbuild.V) kbuild.V
}

// needle is the matcher of the occurrences of string cell nd.
func needle(b *kbuild.B, nd kbuild.V) matcher {
	return matcher{
		next:  func(from kbuild.V) (kbuild.V, kbuild.V) { return nextMatch(b, nd, from) },
		after: func(mc, me kbuild.V) kbuild.V { return afterMatch(b, nd, mc, me) },
	}
}

// eachMatch calls f with the number, start and end cursors of the first match of m in this string, or
// of each for all.
func eachMatch(b *kbuild.B, m matcher, all bool, f func(k, mc, me kbuild.V)) {
	if !all {
		mc, me := m.next(b.Const(0))
		b.If(b.Ne(mc, b.Const(noMatch)), func() { f(b.Const(0), mc, me) })
		return
	}
	from, k := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.Poll()
		mc, me := m.next(from.Get())
		b.If(b.Eq(mc, b.Const(noMatch)), l.Break)
		f(k.Get(), mc, me)
		from.Set(m.after(mc, me))
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
}

// rangeLen is the bytes of this string's units from cursor from to cursor to, a pair cut at either end
// as a lone surrogate.
func rangeLen(b *kbuild.B, from, to kbuild.V) kbuild.V {
	r := b.Var(b.Const(0))
	b.If(b.Ne(from, to), func() {
		halfA, halfB := b.And(from, b.Const(1)), b.And(to, b.Const(1))
		start := b.Add(b.ShrU(from, 1), b.Shl(halfA, 2))
		r.Set(b.Add(b.Sub(b.ShrU(to, 1), start), b.Mul(b.Add(halfA, halfB), b.Const(3))))
	})
	return r.Get()
}

// putRange writes this string's units from cursor from to cursor to at p, in a string whose bytes start
// at base, joining a lone surrogate with one it meets; the end of what it wrote.
func putRange(b *kbuild.B, base, p, from, to kbuild.V) kbuild.V {
	q := b.Var(p)
	b.If(b.Ne(from, to), func() {
		offA, halfA := b.ShrU(from, 1), b.And(from, b.Const(1))
		offB, halfB := b.ShrU(to, 1), b.And(to, b.Const(1))
		start := b.Add(offA, b.Shl(halfA, 2))
		b.If(b.NonZero(halfA), func() {
			u, _ := unitAtByte(b, jsThisAgain(b), offA, halfA)
			q.Set(putJoin(b, base, q.Get(), u))
		})
		b.If(b.GtU(offB, start), func() {
			q.Set(putSeam(b, base, q.Get(), b.Add(b.Add(jsThisAgain(b), b.Const(strBytes)), start), b.Sub(offB, start)))
		})
		b.If(b.NonZero(halfB), func() {
			u, _ := unitAtByte(b, jsThisAgain(b), offB, b.Const(0))
			q.Set(putJoin(b, base, q.Get(), u))
		})
	})
	return q.Get()
}

// putJoin writes surrogate u at p, in a string whose bytes start at base: a low one after a lone high
// one joins it as one four-byte character. The end of what it wrote.
func putJoin(b *kbuild.B, base, p, u kbuild.V) kbuild.V {
	end := b.Var(b.Add(p, putUnit(b, p, u)))
	b.If(b.And2(b.GeU(b.Sub(p, base), b.Const(3)), b.Eq(b.And(u, b.Const(0xFC00)), b.Const(0xDC00))), func() {
		hi := b.Sub(p, b.Const(3))
		b.If(loneHigh(b, hi), func() {
			b.Store32(hi, 0, joinPair(b, hi, p))
			end.Set(b.Add(p, b.Const(1)))
		})
	})
	return end.Get()
}

// templateOut is where template writes: the string's first byte and the end so far.
type templateOut struct {
	base kbuild.V
	at   *kbuild.Var
}

// templateUnits makes template count units: mc and me are then the units before the match's ends, and
// n is this string's.
type templateUnits struct{ n kbuild.V }

// template is the length in bytes of replacement template t for the match of nd from cursor mc to me
// ($$ a dollar sign, $& the match, $` this string before it, $' after it, any other $ itself), in units
// with units, or with out writes it there.
func template(b *kbuild.B, t, nd, mc, me kbuild.V, units *templateUnits, out *templateOut) kbuild.V {
	n := b.Load32(t, cellBody)
	total, i, run := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	flush := func() {
		b.If(b.GtU(i.Get(), run.Get()), func() {
			ln := b.Sub(i.Get(), run.Get())
			switch {
			case units != nil:
				total.Set(b.Add(total.Get(), unitsIn(b, t, run.Get(), i.Get())))
			case out != nil:
				out.at.Set(putSeam(b, out.base, out.at.Get(), b.Add(b.Add(t, b.Const(strBytes)), run.Get()), ln))
			default:
				total.Set(b.Add(total.Get(), ln))
			}
		})
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Ne(b.Load8(b.Add(t, i.Get()), strBytes), b.Const('$')), func() {
			i.Set(b.Add(i.Get(), b.Const(1)))
			l.Continue()
		})
		b.If(b.Eq(b.Add(i.Get(), b.Const(1)), n), func() {
			i.Set(n)
			l.Continue()
		})
		c := b.Load8(b.Add(t, i.Get()), strBytes+1)
		b.If(b.Eq(c, b.Const('$')), func() {
			i.Set(b.Add(i.Get(), b.Const(1)))
			flush()
			i.Set(b.Add(i.Get(), b.Const(1)))
			run.Set(i.Get())
			l.Continue()
		})
		piece := func(bytes, unitsOf func() kbuild.V, put func(p kbuild.V) kbuild.V) {
			flush()
			switch {
			case units != nil:
				total.Set(b.Add(total.Get(), unitsOf()))
			case out != nil:
				out.at.Set(put(out.at.Get()))
			default:
				total.Set(b.Add(total.Get(), bytes()))
			}
			i.Set(b.Add(i.Get(), b.Const(2)))
			run.Set(i.Get())
			l.Continue()
		}
		b.If(b.Eq(c, b.Const('&')), func() {
			piece(func() kbuild.V { return b.Load32(nd, cellBody) }, func() kbuild.V { return unitLen(b, nd) },
				func(p kbuild.V) kbuild.V {
					return putSeam(b, out.base, p, b.Add(nd, b.Const(strBytes)), b.Load32(nd, cellBody))
				})
		})
		b.If(b.Eq(c, b.Const('`')), func() {
			piece(func() kbuild.V { return rangeLen(b, b.Const(0), mc) }, func() kbuild.V { return mc },
				func(p kbuild.V) kbuild.V { return putRange(b, out.base, p, b.Const(0), mc) })
		})
		b.If(b.Eq(c, b.Const('\'')), func() {
			end := func() kbuild.V { return b.Shl(b.Load32(jsThisAgain(b), cellBody), 1) }
			piece(func() kbuild.V { return rangeLen(b, me, end()) }, func() kbuild.V { return b.Sub(units.n, me) },
				func(p kbuild.V) kbuild.V { return putRange(b, out.base, p, me, end()) })
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	flush()
	return total.Get()
}

// unitsIn is the UTF-16 units in bytes from to to of string cell s.
func unitsIn(b *kbuild.B, s, from, to kbuild.V) kbuild.V {
	res := b.Var(b.Sub(to, from))
	b.If(b.NotC(isASCII(b, s)), func() {
		cnt := b.Var(b.Const(0))
		i := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), to), l.Break)
			c := b.Load8(b.Add(s, i.Get()), strBytes)
			b.If(b.Ne(b.And(c, b.Const(0xC0)), b.Const(0x80)), func() { cnt.Set(b.Add(cnt.Get(), b.Const(1))) })
			b.If(b.GeU(c, b.Const(0xF0)), func() { cnt.Set(b.Add(cnt.Get(), b.Const(1))) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		res.Set(cnt.Get())
	})
	return res.Get()
}

// buildReplace answers this string with its first match of m (each, for all) replaced by r: this
// itself when there is none. Past the longest string's bytes the answer's units are counted, this
// string walked once, and past its units it is a RangeError. done, when not nil, runs once the matches
// are known, before anything is answered: with whether there is one, and the start of the last.
func buildReplace(b *kbuild.B, m matcher, all bool, r replacer, done func(found, last kbuild.V)) {
	total, prev, found := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	var last *kbuild.Var
	if done != nil {
		last = b.Var(b.Const(0))
	}
	eachMatch(b, m, all, func(k, mc, me kbuild.V) {
		total.Set(b.Add(total.Get(), b.Add(rangeLen(b, prev.Get(), mc), r.bytes(k, mc, me))))
		prev.Set(me)
		found.Set(b.Const(1))
		if done != nil {
			last.Set(mc)
		}
	})
	if done != nil {
		done(found.Get(), last.Get())
	}
	b.If(b.Zero(found.Get()), func() { answerThis(b) })
	total.Set(b.Add(total.Get(), rangeLen(b, prev.Get(), b.Shl(b.Load32(jsThisAgain(b), cellBody), 1))))
	b.If(b.GtU(total.Get(), b.Const(value.MaxStringLength)), func() {
		n := unitLen(b, jsThisAgain(b))
		units, off, uoff, before := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
		at := func(c kbuild.V) kbuild.V {
			o := b.ShrU(c, 1)
			uoff.Set(b.Add(uoff.Get(), unitsIn(b, jsThisAgain(b), off.Get(), o)))
			off.Set(o)
			return b.Add(uoff.Get(), b.And(c, b.Const(1)))
		}
		eachMatch(b, m, all, func(k, mc, me kbuild.V) {
			umc := at(mc)
			ume := at(me)
			units.Set(b.Add(units.Get(), b.Add(b.Sub(umc, before.Get()), r.units(k, umc, ume, n))))
			before.Set(ume)
			b.Poll()
		})
		units.Set(b.Add(units.Get(), b.Sub(n, before.Get())))
		b.If(b.GtU(units.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	d := allocStr(b, total.Get(), b.Eq(b.Const(0), b.Const(1)))
	base := b.Add(d, b.Const(strBytes))
	p := b.Var(base)
	prev.Set(b.Const(0))
	eachMatch(b, m, all, func(k, mc, me kbuild.V) {
		p.Set(putRange(b, base, p.Get(), prev.Get(), mc))
		p.Set(r.put(base, p.Get(), k, mc, me))
		prev.Set(me)
	})
	p.Set(putRange(b, base, p.Get(), prev.Get(), b.Shl(b.Load32(jsThisAgain(b), cellBody), 1)))
	n := b.Sub(p.Get(), base)
	b.If(b.Ne(n, total.Get()), func() { shrinkStr(b, d, n) })
	classifyStr(b, d)
	b.AnswerKind(value.KindString, d)
}
