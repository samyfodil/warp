package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	core := func(name, holder, method string, build func(b *kbuild.B)) {
		kbuild.Register(kbuild.Def{Name: name, Core: true, Py: []kbuild.Binding{{Holder: holder, Name: method}}, Build: build})
	}
	core("PyIntBitLength", "int", "bit_length", pyIntBitLength)
	core("PyIntBitCount", "int", "bit_count", pyIntBitCount)
	core("PyIntIsInteger", "int", "is_integer", func(b *kbuild.B) {
		pyIntSelf(b, "int.is_integer", func(kbuild.Pair) { b.AnswerKind(model.KBool, b.Const(1)) })
	})
	for _, m := range []string{"conjugate", "__ceil__", "__floor__", "__trunc__"} {
		core("PyInt"+pyCamel(m), "int", m, func(b *kbuild.B) {
			pyIntSelf(b, "int."+m, func(x kbuild.Pair) {
				b.If(b.Eq(x.Kind, b.Const(model.KBool)), func() { b.AnswerKind(model.KInt, x.Payload) })
				b.Answer(x.Kind, x.Payload)
			})
		})
	}
	core("PyIntAsIntegerRatio", "int", "as_integer_ratio", pyIntAsIntegerRatio)
	core("PyFloatIsInteger", "float", "is_integer", pyFloatIsInteger)
	core("PyFloatConjugate", "float", "conjugate", func(b *kbuild.B) {
		pyFloatSelf(b, "float.conjugate", func(x kbuild.Pair) { b.AnswerKind(model.KFloat, x.Payload) })
	})
	for _, m := range []struct {
		name string
		mode int
	}{{"__trunc__", 0}, {"__floor__", 1}, {"__ceil__", 2}} {
		core("PyFloat"+pyCamel(m.name), "float", m.name, func(b *kbuild.B) { pyFloatToInt(b, m.name, m.mode) })
	}
	core("PyFloatAsIntegerRatio", "float", "as_integer_ratio", pyFloatAsIntegerRatio)
	core("PyFloatHex", "float", "hex", pyFloatHex)
	core("PyOrd", "builtins", "ord", pyOrd)
	core("PyChr", "builtins", "chr", pyChr)
	for _, r := range []struct {
		kernel, name string
		k            uint8
		prefix       string
	}{{"PyBin", "bin", 1, "b"}, {"PyOct", "oct", 3, "o"}, {"PyHex", "hex", 4, "x"}} {
		core(r.kernel, "builtins", r.name, func(b *kbuild.B) { pyRadix(b, r.name, r.k, r.prefix[0]) })
	}
}

// pyCamel is a method name in mixed caps without its underscores, as kbuild.Binding.GoName makes it.
func pyCamel(m string) string {
	var s []byte
	up := true
	for i := 0; i < len(m); i++ {
		c := m[i]
		switch {
		case c == '_':
			up = len(s) > 0
		case up && 'a' <= c && c <= 'z':
			s = append(s, c-'a'+'A')
			up = false
		default:
			s = append(s, c)
			up = false
		}
	}
	return string(s)
}

// pyBitLen64 is the bit length of v, without a variable shift: a halving search.
func pyBitLen64(b *kbuild.B, v kbuild.V) kbuild.V {
	n, x := b.Var(b.Const(0)), b.Var(v)
	for _, s := range []uint8{32, 16, 8, 4, 2, 1} {
		b.If(b.GeU(x.Get(), b.Const(1<<s)), func() {
			x.Set(b.ShrU(x.Get(), s))
			n.Set(b.Add(n.Get(), b.Const(uint64(s))))
		})
	}
	return b.Add(n.Get(), x.Get())
}

// pyTrailingZeros is the number of low zero bits of the nonzero v.
func pyTrailingZeros(b *kbuild.B, v kbuild.V) kbuild.V {
	n, x := b.Var(b.Const(0)), b.Var(v)
	for _, s := range []uint8{32, 16, 8, 4, 2, 1} {
		b.If(b.Zero(b.And(x.Get(), b.Const(1<<s-1))), func() {
			x.Set(b.ShrU(x.Get(), s))
			n.Set(b.Add(n.Get(), b.Const(uint64(s))))
		})
	}
	return n.Get()
}

// pyPopCount is the number of set bits of v.
func pyPopCount(b *kbuild.B, v kbuild.V) kbuild.V {
	x := b.Sub(v, b.And(b.ShrU(v, 1), b.Const(0x5555555555555555)))
	x = b.Add(b.And(x, b.Const(0x3333333333333333)), b.And(b.ShrU(x, 2), b.Const(0x3333333333333333)))
	x = b.And(b.Add(x, b.ShrU(x, 4)), b.Const(0x0f0f0f0f0f0f0f0f))
	return b.ShrU(b.Mul(x, b.Const(0x0101010101010101)), 56)
}

// pyMethodArgs checks the call of a method of no arguments: its receiver, then nothing.
func pyMethodArgs(b *kbuild.B, holder, method string) {
	b.If(b.Zero(b.Argc()), func() {
		b.Raise("TypeError", "descriptor '"+method+"' of '"+holder+"' object needs an argument")
	})
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", holder+"."+method+"() takes no arguments (%d given)", b.Sub(b.Argc(), b.Const(1)))
	})
}

// pyIntSelf runs body on the receiver of a method of int of no arguments, an int or a bool (a
// subclass's instance, or any other receiver, declines).
func pyIntSelf(b *kbuild.B, name string, body func(x kbuild.Pair)) {
	pyMethodArgs(b, "int", name[len("int."):])
	x := b.Arg(0)
	b.If(b.NotC(pyIsInt(b, x.Kind)), b.Decline)
	body(x)
}

// pyFloatSelf is pyIntSelf for float.
func pyFloatSelf(b *kbuild.B, name string, body func(x kbuild.Pair)) {
	pyMethodArgs(b, "float", name[len("float."):])
	x := b.Arg(0)
	b.If(b.Ne(x.Kind, b.Const(model.KFloat)), b.Decline)
	body(x)
}

// pyIsInt is whether kind k is an int's, small or big, or a bool's.
func pyIsInt(b *kbuild.B, k kbuild.V) kbuild.C {
	return b.Or2(b.Eq(k, b.Const(model.KInt)), b.Eq(k, b.Const(model.KBool)), b.Eq(k, b.Const(value.KindBigInt)))
}

// pyBigLen is big int cell c's length in magnitude bytes, pyBigByte its byte i.
func pyBigLen(b *kbuild.B, c kbuild.V) kbuild.V { return b.Load32(c, cellBody+value.BigLenOff) }
func pyBigByte(b *kbuild.B, c, i kbuild.V) kbuild.V {
	return b.Load8(b.Add(c, i), cellBody+value.BigBytesOff)
}

// pyIntBitLength is int.bit_length: the bits of the magnitude, a big int's from its first byte.
func pyIntBitLength(b *kbuild.B) {
	pyIntSelf(b, "int.bit_length", func(x kbuild.Pair) {
		b.If(b.Ne(x.Kind, b.Const(value.KindBigInt)), func() {
			m, _ := pyAbs(b, x.Payload)
			b.AnswerKind(model.KInt, pyBitLen64(b, m))
		})
		c := b.And(x.Payload, b.Const(0xffffffff))
		n := pyBigLen(b, c)
		b.If(b.Zero(n), func() { b.AnswerKind(model.KInt, b.Const(0)) })
		bits := b.Add(b.Shl(b.Sub(n, b.Const(1)), 3), pyBitLen64(b, pyBigByte(b, c, b.Const(0))))
		b.AnswerKind(model.KInt, bits)
	})
}

// pyIntBitCount is int.bit_count: the set bits of the magnitude.
func pyIntBitCount(b *kbuild.B) {
	pyIntSelf(b, "int.bit_count", func(x kbuild.Pair) {
		b.If(b.Ne(x.Kind, b.Const(value.KindBigInt)), func() {
			m, _ := pyAbs(b, x.Payload)
			b.AnswerKind(model.KInt, pyPopCount(b, m))
		})
		c := b.And(x.Payload, b.Const(0xffffffff))
		n := pyBigLen(b, c)
		i, sum := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			sum.Set(b.Add(sum.Get(), pyPopCount(b, pyBigByte(b, c, i.Get()))))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.AnswerKind(model.KInt, sum.Get())
	})
}

// pyIntAsIntegerRatio is int.as_integer_ratio: the pair of the int and one.
func pyIntAsIntegerRatio(b *kbuild.B) {
	pyIntSelf(b, "int.as_integer_ratio", func(x kbuild.Pair) {
		kind := b.Var(x.Kind)
		b.If(b.Eq(x.Kind, b.Const(model.KBool)), func() { kind.Set(b.Const(model.KInt)) })
		t := pyNewTuple(b, b.Const(2))
		b.Store64(t, pyElemSlots, kind.Get())
		b.Store64(t, pyElemSlots+8, x.Payload)
		b.Store64(t, pyElemSlots+16, b.Const(model.KInt))
		b.Store64(t, pyElemSlots+24, b.Const(1))
		pyIncRef(b, kind.Get(), b.And(x.Payload, b.Const(0xffffffff)))
		b.AnswerKind(model.KTuple, t)
	})
}

// pyFloatIsInteger is float.is_integer: finite, and no set bit of the significand below the binary
// point.
func pyFloatIsInteger(b *kbuild.B) {
	pyFloatSelf(b, "float.is_integer", func(x kbuild.Pair) {
		exp := b.And(b.ShrU(x.Payload, 52), b.Const(0x7ff))
		mant := b.And(x.Payload, b.Const(1<<52-1))
		yes := func() { b.AnswerKind(model.KBool, b.Const(1)) }
		no := func() { b.AnswerKind(model.KBool, b.Const(0)) }
		b.If(b.Eq(exp, b.Const(0x7ff)), no)
		b.If(b.Zero(exp), func() { b.IfElse(b.Zero(mant), yes, no) })
		b.If(b.LtU(exp, b.Const(1023)), no)
		e := b.Sub(exp, b.Const(1023))
		b.If(b.GeU(e, b.Const(52)), yes)
		tz := pyTrailingZeros(b, b.Or(mant, b.Const(1<<52)))
		b.If(b.GeU(tz, b.Sub(b.Const(52), e)), yes)
		no()
	})
}

// pyOrd is ord(c): the code point of a one-character str or the byte of one-byte bytes or bytearray,
// each an exact one or a subclass's instance (its base value).
func pyOrd(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", "ord() takes exactly one argument (%d given)", b.Argc())
	})
	x := b.Arg(0)
	kind, pay := b.Var(x.Kind), b.Var(x.Payload)
	b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() {
		cell := b.And(x.Payload, b.Const(0xffffffff))
		kind.Set(b.Load64(cell, pyInstBase))
		pay.Set(b.Load64(cell, pyInstBase+8))
	})
	data, n, isStr := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(kind.Get(), b.Const(model.KBytes)), func() {
		c := b.And(pay.Get(), b.Const(0xffffffff))
		data.Set(pyStrBytes(b, c))
		n.Set(b.Load32(c, cellBody))
	}, func() {
		b.IfElse(b.Eq(kind.Get(), b.Const(model.KByteArray)), func() {
			ab := b.Load32(b.And(pay.Get(), b.Const(0xffffffff)), objCell)
			data.Set(b.Add(ab, b.Const(cellBody+value.ABDataOff)))
			n.Set(b.Load32(ab, cellBody+value.ABByteLenOff))
		}, func() {
			text := b.Var(b.Const(0))
			b.If(b.Eq(kind.Get(), b.Const(value.KindString)), func() { text.Set(pay.Get()) })
			b.If(b.Zero(text.Get()), func() {
				b.Raise("TypeError", "ord() expected string of length 1, but %t found", b.Const(0))
			})
			s := flatString(b, b.And(text.Get(), b.Const(0xffffffff)))
			data.Set(pyStrBytes(b, s))
			n.Set(b.Load32(s, cellBody))
			isStr.Set(b.Const(1))
		})
	})
	count := b.Var(n.Get())
	b.If(b.NonZero(isStr.Get()), func() {
		i, k := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n.Get()), l.Break)
			c := b.Load8(data.Get(), 0)
			b.If(b.Ne(b.And(c, b.Const(0xc0)), b.Const(0x80)), func() { k.Set(b.Add(k.Get(), b.Const(1))) })
			data.Set(b.Add(data.Get(), b.Const(1)))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		data.Set(b.Sub(data.Get(), n.Get()))
		count.Set(k.Get())
	})
	b.If(b.Ne(count.Get(), b.Const(1)), func() {
		b.Raise("TypeError", "ord() expected a character, but string of length %d found", count.Get())
	})
	b0 := b.Load8(data.Get(), 0)
	b.If(b.Or2(b.Zero(isStr.Get()), b.LtU(b0, b.Const(0x80))), func() { b.AnswerKind(model.KInt, b0) })
	cont := func(i int32) kbuild.V { return b.And(b.Load8(data.Get(), i), b.Const(0x3f)) }
	b.If(b.LtU(b0, b.Const(0xe0)), func() {
		b.AnswerKind(model.KInt, b.Or(b.Shl(b.And(b0, b.Const(0x1f)), 6), cont(1)))
	})
	b.If(b.LtU(b0, b.Const(0xf0)), func() {
		b.AnswerKind(model.KInt, b.Or(b.Or(b.Shl(b.And(b0, b.Const(0x0f)), 12), b.Shl(cont(1), 6)), cont(2)))
	})
	b.AnswerKind(model.KInt, b.Or(b.Or(b.Shl(b.And(b0, b.Const(0x07)), 18), b.Shl(cont(1), 12)), b.Or(b.Shl(cont(2), 6), cont(3))))
}

// pyChr is chr(i): the one-character str, UTF-8 (a lone surrogate as WTF-8). The index is a C int.
func pyChr(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", "chr() takes exactly one argument (%d given)", b.Argc())
	})
	const overflow = "Python int too large to convert to C int"
	x := b.Arg(0)
	b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool)))), func() {
		b.IfElse(b.Eq(x.Kind, b.Const(value.KindBigInt)), func() { b.Raise("OverflowError", overflow) },
			func() { b.Coerce(0, coreout.CoerceIndex) })
	})
	v := x.Payload
	b.If(b.Or2(b.Lt(v, b.ConstI(-1<<31)), b.Gt(v, b.ConstI(1<<31-1))), func() { b.Raise("OverflowError", overflow) })
	b.If(b.GtU(v, b.Const(0x10ffff)), func() { b.Raise("ValueError", "chr() arg not in range(0x110000)") })
	size := b.Var(b.Const(1))
	b.If(b.GeU(v, b.Const(0x80)), func() { size.Set(b.Const(2)) })
	b.If(b.GeU(v, b.Const(0x800)), func() { size.Set(b.Const(3)) })
	b.If(b.GeU(v, b.Const(0x10000)), func() { size.Set(b.Const(4)) })
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.Eq(size.Get(), b.Const(1)), func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
	s := pyNewStr(b, size.Get(), aux.Get())
	p := pyStrBytes(b, s)
	tail := func(shift uint8) kbuild.V { return b.Or(b.And(b.ShrU(v, shift), b.Const(0x3f)), b.Const(0x80)) }
	b.If(b.Eq(size.Get(), b.Const(1)), func() { b.Store8(p, 0, v) })
	b.If(b.Eq(size.Get(), b.Const(2)), func() {
		b.Store8(p, 0, b.Or(b.ShrU(v, 6), b.Const(0xc0)))
		b.Store8(p, 1, tail(0))
	})
	b.If(b.Eq(size.Get(), b.Const(3)), func() {
		b.Store8(p, 0, b.Or(b.ShrU(v, 12), b.Const(0xe0)))
		b.Store8(p, 1, tail(6))
		b.Store8(p, 2, tail(0))
	})
	b.If(b.Eq(size.Get(), b.Const(4)), func() {
		b.Store8(p, 0, b.Or(b.ShrU(v, 18), b.Const(0xf0)))
		b.Store8(p, 1, tail(12))
		b.Store8(p, 2, tail(6))
		b.Store8(p, 3, tail(0))
	})
	b.AnswerKind(value.KindString, s)
}

// pyRadix is bin, oct and hex (k bits a digit, prefix the base's letter) of an int, a bool or what
// __index__ makes of the argument: its text with the sign and the prefix, a big int's from its bytes
// in groups of three bytes at most, so that every shift is a constant.
func pyRadix(b *kbuild.B, name string, k uint8, prefix byte) {
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", name+"() takes exactly one argument (%d given)", b.Argc())
	})
	x := b.Arg(0)
	b.If(b.NotC(pyIsInt(b, x.Kind)), func() { b.Coerce(0, coreout.CoerceIndex) })
	big := b.Eq(x.Kind, b.Const(value.KindBigInt))
	cell := b.And(x.Payload, b.Const(0xffffffff))
	neg, bl, mag := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(big, func() {
		n := pyBigLen(b, cell)
		b.If(b.Eq(b.Load32(cell, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))), func() { neg.Set(b.Const(1)) })
		b.If(b.NonZero(n), func() {
			bl.Set(b.Add(b.Shl(b.Sub(n, b.Const(1)), 3), pyBitLen64(b, pyBigByte(b, cell, b.Const(0)))))
		})
	}, func() {
		m, isNeg := pyAbs(b, x.Payload)
		mag.Set(m)
		b.If(isNeg, func() { neg.Set(b.Const(1)) })
		bl.Set(pyBitLen64(b, m))
	})
	b.If(b.GtU(bl.Get(), b.Const(1<<31)), func() { b.Room(b.Const(1 << 40)) })
	nd := b.Var(b.Const(1))
	b.If(b.NonZero(bl.Get()), func() {
		switch k {
		case 1:
			nd.Set(bl.Get())
		case 3:
			nd.Set(b.ShrU(b.Mul(b.Add(bl.Get(), b.Const(2)), b.Const(0xaaaaaaab)), 33))
		default:
			nd.Set(b.ShrU(b.Add(bl.Get(), b.Const(3)), 2))
		}
	})
	total := b.Add(b.Add(nd.Get(), b.Const(2)), neg.Get())
	s := pyAllocASCII(b, total)
	text := pyStrBytes(b, s)
	end := b.Add(text, total)
	b.If(b.NonZero(neg.Get()), func() { b.Store8(text, 0, b.Const('-')) })
	pre := b.Add(text, neg.Get())
	b.Store8(pre, 0, b.Const('0'))
	b.Store8(pre, 1, b.Const(uint64(prefix)))
	q := b.Var(end)
	b.Store8(end, -1, b.Const('0'))
	digit := func(d kbuild.V) {
		q.Set(b.Sub(q.Get(), b.Const(1)))
		c := b.Var(b.Add(d, b.Const('0')))
		b.If(b.GtU(d, b.Const(9)), func() { c.Set(b.Add(c.Get(), b.Const('a'-'0'-10))) })
		b.Store8(q.Get(), 0, c.Get())
	}
	mask := b.Const(1<<k - 1)
	b.IfElse(big, func() {
		group, per := 1, 8
		switch k {
		case 3:
			group = 3
		case 4:
			per = 2
		}
		n := pyBigLen(b, cell)
		written, g := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(b.Mul(g.Get(), b.Const(uint64(group))), n), l.Break)
			w := b.Var(b.Const(0))
			for t := 0; t < group; t++ {
				at := b.Add(b.Mul(g.Get(), b.Const(uint64(group))), b.Const(uint64(t)))
				b.If(b.LtU(at, n), func() {
					by := pyBigByte(b, cell, b.Sub(b.Sub(n, b.Const(1)), at))
					w.Set(b.Or(w.Get(), b.Shl(by, uint8(8*t))))
				})
			}
			for j := 0; j < per; j++ {
				b.If(b.LtU(written.Get(), nd.Get()), func() {
					digit(b.And(b.ShrU(w.Get(), uint8(int(k)*j)), mask))
					written.Set(b.Add(written.Get(), b.Const(1)))
				})
			}
			g.Set(b.Add(g.Get(), b.Const(1)))
		})
	}, func() {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), nd.Get()), l.Break)
			digit(b.And(mag.Get(), mask))
			mag.Set(b.ShrU(mag.Get(), k))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	b.AnswerKind(value.KindString, s)
}

// pyShrVar is v shifted right by n (below 64) with constant shifts, pyShlVar left.
func pyShrVar(b *kbuild.B, v, n kbuild.V) kbuild.V {
	x := b.Var(v)
	for j := uint8(0); j < 6; j++ {
		b.If(b.NonZero(b.And(n, b.Const(1<<j))), func() { x.Set(b.ShrU(x.Get(), 1<<j)) })
	}
	return x.Get()
}

func pyShlVar(b *kbuild.B, v, n kbuild.V) kbuild.V {
	x := b.Var(v)
	for j := uint8(0); j < 6; j++ {
		b.If(b.NonZero(b.And(n, b.Const(1<<j))), func() { x.Set(b.Shl(x.Get(), 1<<j)) })
	}
	return x.Get()
}

// pyBigTotal is the block a big int of n magnitude bytes takes: its prefix, header, sign and length
// words and the bytes, as py/runtime's heap.NewBigInt allocates them.
func pyBigTotal(b *kbuild.B, n kbuild.V) kbuild.V {
	return b.And(b.Add(n, b.Const(mem.CellPrefixSize+mem.CellHeaderSize+value.BigHeadSize+7)), b.Const(^uint64(7)))
}

// pyBigAt writes a big int cell of sign and n magnitude bytes in block p of total bytes (pyBigTotal),
// count zero, its last word zero and its bytes the caller's, and is its ref.
func pyBigAt(b *kbuild.B, p, total, sign, n kbuild.V) kbuild.V {
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(cell, 0, b.Or(b.Shl(b.Sub(total, b.Const(mem.CellPrefixSize)), 32), b.Const(uint64(value.TagBigInt))))
	b.Store64(b.Add(p, total), -8, b.Const(0))
	b.Store64(cell, cellBody, b.Or(b.Shl(n, 32), sign))
	return cell
}

// pyBigSign is the sign word of a big int of sign neg (0 or 1).
func pyBigSign(b *kbuild.B, neg kbuild.V) kbuild.V {
	return b.Add(neg, b.Const(uint64(value.BigPos)))
}

// pyBigBytes is the address of big int cell c's first magnitude byte.
func pyBigBytes(b *kbuild.B, c kbuild.V) kbuild.V {
	return b.Add(c, b.Const(cellBody+value.BigBytesOff))
}

// pyWriteMag writes the magnitude mag, nb bytes of it, big-endian at p.
func pyWriteMag(b *kbuild.B, p, nb, mag kbuild.V) {
	at, m, i := b.Var(b.Add(p, nb)), b.Var(mag), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), nb), l.Break)
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(at.Get(), 0, m.Get())
		m.Set(b.ShrU(m.Get(), 8))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

// pyIntFromMag is the int of magnitude mag and sign neg (0 or 1) as its kind and payload: a small
// int, else a fresh big int of up to eight bytes.
func pyIntFromMag(b *kbuild.B, mag, neg kbuild.V) (kbuild.V, kbuild.V) {
	kind, payload := b.Var(b.Const(model.KInt)), b.Var(b.Const(0))
	small := b.Or2(b.And2(b.Zero(neg), b.LeU(mag, b.Const(model.MaxSmall))), b.And2(b.NonZero(neg), b.LeU(mag, b.Const(1<<62))))
	b.IfElse(small, func() {
		payload.Set(mag)
		b.If(b.NonZero(neg), func() { payload.Set(b.Sub(b.Const(0), mag)) })
	}, func() {
		nb := b.ShrU(b.Add(pyBitLen64(b, mag), b.Const(7)), 3)
		total := pyBigTotal(b, nb)
		cell := pyBigAt(b, pyBlocks(b, total)[0], total, pyBigSign(b, neg), nb)
		pyWriteMag(b, pyBigBytes(b, cell), nb, mag)
		kind.Set(b.Const(value.KindBigInt))
		payload.Set(cell)
	})
	return kind.Get(), payload.Get()
}

// pyIntFromShifted is the int of magnitude sig times two to the power e (at least 0), sign neg, with
// sig under 2**53: a small int or a big one, whose bytes are those of sig shifted by the bits of e past
// whole bytes, then zeros.
func pyIntFromShifted(b *kbuild.B, sig, e, neg kbuild.V) (kbuild.V, kbuild.V) {
	kind, payload := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.LeU(e, b.Const(11)), func() {
		k, p := pyIntFromMag(b, pyShlVar(b, sig, e), neg)
		kind.Set(k)
		payload.Set(p)
	}, func() {
		m := pyShlVar(b, sig, b.And(e, b.Const(7)))
		nb := b.ShrU(b.Add(pyBitLen64(b, m), b.Const(7)), 3)
		q := b.ShrU(e, 3)
		n := b.Add(nb, q)
		total := pyBigTotal(b, n)
		cell := pyBigAt(b, pyBlocks(b, total)[0], total, pyBigSign(b, neg), n)
		data := pyBigBytes(b, cell)
		pyWriteMag(b, data, nb, m)
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), q), l.Break)
			b.Store8(b.Add(b.Add(data, nb), i.Get()), 0, b.Const(0))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		kind.Set(b.Const(value.KindBigInt))
		payload.Set(cell)
	})
	return kind.Get(), payload.Get()
}

// pyFloatParts are the biased exponent, the fraction bits and the sign (0 or 1) of the float bits u.
func pyFloatParts(b *kbuild.B, u kbuild.V) (exp, mant, neg kbuild.V) {
	return b.And(b.ShrU(u, 52), b.Const(0x7ff)), b.And(u, b.Const(1<<52-1)), b.ShrU(u, 63)
}

// pyFloatToInt is float.__trunc__, __floor__ (mode 1) and __ceil__ (mode 2): the int of the float's
// integral part, one more in magnitude for a fraction rounded away. A NaN and an infinity raise.
func pyFloatToInt(b *kbuild.B, name string, mode int) {
	pyFloatSelf(b, "float."+name, func(x kbuild.Pair) { pyFloatToIntOf(b, x.Payload, mode) })
}

// pyFloatToIntOf answers the int of the float bits u by mode: 0 truncates, 1 floors, 2 ceils and 3
// rounds half to even.
func pyFloatToIntOf(b *kbuild.B, u kbuild.V, mode int) {
	exp, mant, neg := pyFloatParts(b, u)
	b.If(b.Eq(exp, b.Const(0x7ff)), func() {
		b.If(b.Zero(mant), func() { b.Raise("OverflowError", "cannot convert float infinity to integer") })
		b.Raise("ValueError", "cannot convert float NaN to integer")
	})
	b.If(b.LtU(exp, b.Const(1023)), func() {
		nonzero := b.NotC(b.And2(b.Zero(exp), b.Zero(mant)))
		v := b.Var(b.Const(0))
		if mode == 1 {
			b.If(b.And2(b.NonZero(neg), nonzero), func() { v.Set(b.ConstI(-1)) })
		}
		if mode == 2 {
			b.If(b.And2(b.Zero(neg), nonzero), func() { v.Set(b.Const(1)) })
		}
		if mode == 3 {
			b.If(b.And2(b.Eq(exp, b.Const(1022)), b.NonZero(mant)), func() {
				v.Set(b.Const(1))
				b.If(b.NonZero(neg), func() { v.Set(b.ConstI(-1)) })
			})
		}
		b.AnswerKind(model.KInt, v.Get())
	})
	e := b.Sub(exp, b.Const(1023))
	sig := b.Or(mant, b.Const(1<<52))
	b.If(b.GeU(e, b.Const(52)), func() {
		k, p := pyIntFromShifted(b, sig, b.Sub(e, b.Const(52)), neg)
		b.Answer(k, p)
	})
	down := b.Sub(b.Const(52), e)
	whole := b.Var(pyShrVar(b, sig, down))
	frac := b.LtU(pyTrailingZeros(b, sig), down)
	if mode == 1 {
		b.If(b.And2(b.NonZero(neg), frac), func() { whole.Set(b.Add(whole.Get(), b.Const(1))) })
	}
	if mode == 2 {
		b.If(b.And2(b.Zero(neg), frac), func() { whole.Set(b.Add(whole.Get(), b.Const(1))) })
	}
	if mode == 3 {
		rem := b.Sub(sig, pyShlVar(b, whole.Get(), down))
		half := pyShlVar(b, b.Const(1), b.Sub(down, b.Const(1)))
		up := b.Or2(b.GtU(rem, half), b.And2(b.Eq(rem, half), b.NonZero(b.And(whole.Get(), b.Const(1)))))
		b.If(up, func() { whole.Set(b.Add(whole.Get(), b.Const(1))) })
	}
	b.If(b.NonZero(neg), func() { whole.Set(b.Sub(b.Const(0), whole.Get())) })
	b.AnswerKind(model.KInt, whole.Get())
}

// pyFloatAsIntegerRatio is float.as_integer_ratio: the numerator and the power of two denominator in
// lowest terms, as a tuple; a numerator or denominator past a small int is a fresh big int, carved with
// the tuple from one block.
func pyFloatAsIntegerRatio(b *kbuild.B) {
	pyFloatSelf(b, "float.as_integer_ratio", func(x kbuild.Pair) {
		exp, mant, neg := pyFloatParts(b, x.Payload)
		b.If(b.Eq(exp, b.Const(0x7ff)), func() {
			b.If(b.Zero(mant), func() { b.Raise("OverflowError", "cannot convert Infinity to integer ratio") })
			b.Raise("ValueError", "cannot convert NaN to integer ratio")
		})
		sig, e := b.Var(b.Or(mant, b.Const(1<<52))), b.Var(b.Sub(exp, b.Const(1075)))
		b.If(b.Zero(exp), func() {
			sig.Set(mant)
			e.Set(b.ConstI(-1074))
		})
		b.If(b.Zero(sig.Get()), func() { e.Set(b.Const(0)) })
		up := b.Ge(e.Get(), b.ConstI(0))
		// The shift of a numerator, or the exponent of a denominator and the shift of a numerator
		// reduced by the zeros of its significand.
		t := b.Var(b.Const(0))
		k := b.Var(b.Const(0))
		b.If(b.NotC(up), func() {
			tz := pyTrailingZeros(b, sig.Get())
			t.Set(tz)
			neg := b.Sub(b.Const(0), e.Get())
			b.If(b.GtU(tz, neg), func() { t.Set(neg) })
			k.Set(b.Sub(neg, t.Get()))
		})
		// bigLen is the magnitude bytes of the one big int, zero for none.
		bigLen := b.Var(b.Const(0))
		upShift := b.Var(b.Const(0))
		b.IfElse(up, func() {
			upShift.Set(e.Get())
			b.IfElse(b.LeU(e.Get(), b.Const(11)), func() {
				m := pyShlVar(b, sig.Get(), e.Get())
				small := b.Or2(b.And2(b.Zero(neg), b.LeU(m, b.Const(model.MaxSmall))), b.And2(b.NonZero(neg), b.LeU(m, b.Const(1<<62))))
				b.If(b.NotC(small), func() { bigLen.Set(b.ShrU(b.Add(pyBitLen64(b, m), b.Const(7)), 3)) })
			}, func() {
				m := pyShlVar(b, sig.Get(), b.And(e.Get(), b.Const(7)))
				bigLen.Set(b.Add(b.ShrU(b.Add(pyBitLen64(b, m), b.Const(7)), 3), b.ShrU(e.Get(), 3)))
			})
		}, func() {
			b.If(b.GeU(k.Get(), b.Const(62)), func() { bigLen.Set(b.Add(b.ShrU(k.Get(), 3), b.Const(1))) })
		})
		extra := b.Var(b.Const(0))
		b.If(b.NonZero(bigLen.Get()), func() { extra.Set(pyBigTotal(b, bigLen.Get())) })
		tuple, block := pyNewTupleWith(b, b.Const(2), extra.Get())
		put := func(i int, kind, payload kbuild.V) {
			b.Store64(tuple, int32(pyElemSlots+16*i), kind)
			b.Store64(tuple, int32(pyElemSlots+16*i+8), payload)
		}
		signed := func(m kbuild.V) kbuild.V {
			v := b.Var(m)
			b.If(b.NonZero(neg), func() { v.Set(b.Sub(b.Const(0), m)) })
			return v.Get()
		}
		b.IfElse(up, func() {
			put(1, b.Const(model.KInt), b.Const(1))
			b.IfElse(b.Zero(bigLen.Get()), func() {
				put(0, b.Const(model.KInt), signed(pyShlVar(b, sig.Get(), e.Get())))
			}, func() {
				cell := pyBigAt(b, block, extra.Get(), pyBigSign(b, neg), bigLen.Get())
				data := pyBigBytes(b, cell)
				m := pyShlVar(b, sig.Get(), b.And(e.Get(), b.Const(7)))
				nb := b.ShrU(b.Add(pyBitLen64(b, m), b.Const(7)), 3)
				pyWriteMag(b, data, nb, m)
				i := b.Var(b.Const(0))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.Eq(b.Add(nb, i.Get()), bigLen.Get()), l.Break)
					b.Store8(b.Add(b.Add(data, nb), i.Get()), 0, b.Const(0))
					i.Set(b.Add(i.Get(), b.Const(1)))
				})
				put(0, b.Const(value.KindBigInt), cell)
			})
		}, func() {
			put(0, b.Const(model.KInt), signed(pyShrVar(b, sig.Get(), t.Get())))
			b.IfElse(b.Zero(bigLen.Get()), func() {
				put(1, b.Const(model.KInt), pyShlVar(b, b.Const(1), k.Get()))
			}, func() {
				cell := pyBigAt(b, block, extra.Get(), b.Const(uint64(value.BigPos)), bigLen.Get())
				data := pyBigBytes(b, cell)
				i := b.Var(b.Const(0))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.Eq(i.Get(), bigLen.Get()), l.Break)
					b.Store8(b.Add(data, i.Get()), 0, b.Const(0))
					i.Set(b.Add(i.Get(), b.Const(1)))
				})
				b.Store8(data, 0, pyShlVar(b, b.Const(1), b.And(k.Get(), b.Const(7))))
				put(1, b.Const(value.KindBigInt), cell)
			})
		})
		b.AnswerKind(model.KTuple, tuple)
	})
}

// pyFloatHex is float.hex: nan, inf and -inf, 0x0.0p+0 for a zero, else the sign, 0x, a digit (1, or 0
// for a subnormal), a point, thirteen hex digits of the fraction and p with the signed decimal exponent.
func pyFloatHex(b *kbuild.B) {
	pyFloatSelf(b, "float.hex", func(x kbuild.Pair) {
		exp, mant, neg := pyFloatParts(b, x.Payload)
		lit := func(text string, minus kbuild.V) {
			n := b.Add(b.Const(uint64(len(text))), minus)
			s := pyAllocASCII(b, n)
			p := pyStrBytes(b, s)
			b.If(b.NonZero(minus), func() { b.Store8(p, 0, b.Const('-')) })
			for i := 0; i < len(text); i++ {
				b.Store8(b.Add(p, minus), int32(i), b.Const(uint64(text[i])))
			}
			b.AnswerKind(value.KindString, s)
		}
		b.If(b.Eq(exp, b.Const(0x7ff)), func() {
			b.If(b.NonZero(mant), func() { lit("nan", b.Const(0)) })
			lit("inf", neg)
		})
		b.If(b.And2(b.Zero(exp), b.Zero(mant)), func() { lit("0x0.0p+0", neg) })
		e := b.Var(b.Sub(exp, b.Const(1023)))
		lead := b.Var(b.Const(1))
		b.If(b.Zero(exp), func() {
			e.Set(b.ConstI(-1022))
			lead.Set(b.Const(0))
		})
		eneg := b.Lt(e.Get(), b.ConstI(0))
		a := b.Var(e.Get())
		b.If(eneg, func() { a.Set(b.Sub(b.Const(0), e.Get())) })
		total := b.Add(b.Add(b.Add(pyDecLen(b, a.Get()), b.Const(2+1+1+13+1+1)), neg), b.Const(0))
		s := pyAllocASCII(b, total)
		w := b.Var(pyStrBytes(b, s))
		put := func(c kbuild.V) {
			b.Store8(w.Get(), 0, c)
			w.Set(b.Add(w.Get(), b.Const(1)))
		}
		b.If(b.NonZero(neg), func() { put(b.Const('-')) })
		put(b.Const('0'))
		put(b.Const('x'))
		put(b.Add(lead.Get(), b.Const('0')))
		put(b.Const('.'))
		for i := 12; i >= 0; i-- {
			d := b.And(b.ShrU(mant, uint8(4*i)), b.Const(15))
			c := b.Var(b.Add(d, b.Const('0')))
			b.If(b.GtU(d, b.Const(9)), func() { c.Set(b.Add(c.Get(), b.Const('a'-'0'-10))) })
			put(c.Get())
		}
		put(b.Const('p'))
		sign := b.Var(b.Const('+'))
		b.If(eneg, func() { sign.Set(b.Const('-')) })
		put(sign.Get())
		pyWriteDec(b, w, a.Get())
		b.AnswerKind(value.KindString, s)
	})
}
