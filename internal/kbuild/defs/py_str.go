package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	str := func(name string, names ...string) []kbuild.Binding {
		var bs []kbuild.Binding
		for _, n := range append([]string{name}, names...) {
			bs = append(bs, kbuild.Binding{Holder: "str", Name: n})
		}
		return bs
	}
	reg := func(name string, py []kbuild.Binding, build func(b *kbuild.B)) {
		kbuild.Register(kbuild.Def{Name: name, Py: py, Build: build})
	}
	reg("PyStrEncode", str("encode"), pyStrEncode)
}

// pyStrMax bounds the strs a str kernel scans or copies (strMaxBytes) and pyJoinMax the str a join
// makes; longer ones decline. pySubMax bounds the needle of a search, which is naive.
const (
	pyStrMax  = strMaxBytes
	pyJoinMax = 1 << 20
	pySubMax  = 256
)

// pyExactStr is the flat cell of operand p, an exact str (a subclass's instance declines) of at
// most pyStrMax bytes.
func pyExactStr(b *kbuild.B, p kbuild.Pair) kbuild.V {
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), b.Decline)
	s := flatString(b, b.And(p.Payload, b.Const(0xffffffff)))
	b.If(b.GtU(b.Load32(s, cellBody), b.Const(pyStrMax)), b.Decline)
	return s
}

// pyStrOrSub is pyExactStr of an exact str or of a str subclass's instance's str (PyUnicode_Check's),
// for a builtin that reads the text and answers a fresh object.
func pyStrOrSub(b *kbuild.B, p kbuild.Pair) kbuild.V {
	v := b.Var(p.Payload)
	b.If(b.Eq(p.Kind, b.Const(model.KObj)), func() {
		cell := b.And(p.Payload, b.Const(0xffffffff))
		b.If(b.Ne(b.Load64(cell, pyInstBase), b.Const(value.KindString)), b.Decline)
		v.Set(b.Load64(cell, pyInstBase+8))
	})
	b.If(b.NotC(b.Or2(b.Eq(p.Kind, b.Const(value.KindString)), b.Eq(p.Kind, b.Const(model.KObj)))), b.Decline)
	return pyExactStr(b, kbuild.Pair{Kind: b.Const(value.KindString), Payload: v.Get()})
}

// pyStrText is the flat str cell of a value pyStrOrSub took, without its checks, for a pass after an
// allocation.
func pyStrText(b *kbuild.B, p kbuild.Pair) kbuild.V {
	v := b.Var(p.Payload)
	b.If(b.Eq(p.Kind, b.Const(model.KObj)), func() { v.Set(b.Load64(b.And(p.Payload, b.Const(0xffffffff)), pyInstBase+8)) })
	return flatString(b, b.And(v.Get(), b.Const(0xffffffff)))
}

// pyStrBytes is the offset of flat str cell s's first byte.
func pyStrBytes(b *kbuild.B, s kbuild.V) kbuild.V { return b.Add(s, b.Const(strBytes)) }

// pySpace is Py_UNICODE_ISSPACE of an ASCII byte: \t \n \v \f \r, \x1c to \x1f and the space.
func pySpace(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Or2(inRange(b, c, '\t', 5), inRange(b, c, 0x1c, 5))
}

// pyStrAux is the flag half-word of a str cell made of bytes of flat str cell s: StrSlot, and ASCII
// known when s is known ASCII (a slice of a str of unknown or non-ASCII bytes is of unknown bytes).
func pyStrAux(b *kbuild.B, s kbuild.V) kbuild.V {
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() {
		aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes)))
	})
	return aux.Get()
}

// pyStrTotal is the block a Python str of n bytes takes (pyAllocASCII's).
func pyStrTotal(b *kbuild.B, n kbuild.V) kbuild.V {
	return b.And(b.Add(n, b.Const(pyStrFixed+7)), b.Const(^uint64(7)))
}

// pyStrAt writes a Python str cell of n bytes, its flag half-word aux, in block p of total bytes
// (pyStrTotal), count zero and StringSlot zeroed, its bytes the caller's, and is its ref.
func pyStrAt(b *kbuild.B, p, total, n, aux kbuild.V) kbuild.V {
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(cell, 0, b.Or(b.Or(b.Shl(b.Sub(total, b.Const(mem.CellPrefixSize)), 32), b.Shl(aux, 16)),
		b.Const(uint64(value.TagString))))
	b.Store64(cell, cellBody, b.Or(b.Shl(n, 32), n))
	b.Store64(b.Add(p, total), -8, b.Const(0))
	return cell
}

// pyNewStr is a fresh Python str of n bytes, its flag half-word aux, for the caller to write
// (pyAllocASCII of any aux).
func pyNewStr(b *kbuild.B, n, aux kbuild.V) kbuild.V {
	total := pyStrTotal(b, n)
	return pyStrAt(b, pyBlocks(b, total)[0], total, n, aux)
}

// pySlice is a fresh str of bytes lo to hi of flat str cell s, its aux the caller's (pyStrAux).
func pySlice(b *kbuild.B, s, lo, hi, aux kbuild.V) kbuild.V {
	d := pyNewStr(b, b.Sub(hi, lo), aux)
	copyBytes(b, pyStrBytes(b, d), b.Add(pyStrBytes(b, s), lo), b.Sub(hi, lo))
	return d
}

// pyIsLit runs yes when flat str cell s holds lit, compared a word at a time, each word's load in
// its own block (a condition's operands are made where it is built): a Python str's bytes are
// followed by its StringSlot word, so the word at a short one's bytes is in its cell.
func pyIsLit(b *kbuild.B, s kbuild.V, lit string, yes func()) {
	var words func(i int)
	words = func(i int) {
		if i >= len(lit) {
			yes()
			return
		}
		var x, mask uint64
		for k := i; k < min(i+8, len(lit)); k++ {
			x |= uint64(lit[k]) << (8 * (k - i))
			mask |= 0xff << (8 * (k - i))
		}
		w := b.Load64(s, int32(strBytes+i))
		if mask != ^uint64(0) {
			w = b.And(w, b.Const(mask))
		}
		b.If(b.Eq(w, b.Const(x)), func() { words(i + 8) })
	}
	b.If(b.Eq(b.Load32(s, cellBody), b.Const(uint64(len(lit)))), func() { words(0) })
}

// pySplitScan runs emit(lo, hi) on each piece of str.split (rsplit when last, pieces from the end)
// of the n bytes at hay by the m bytes at sep (m > 0), or by runs of whitespace (the bytes space
// tells) when ws, at most maxSplit splits: stringlib's split, rsplit, split_whitespace and
// rsplit_whitespace.
func pySplitScan(b *kbuild.B, hay, n, sep, m kbuild.V, ws, last bool, maxSplit kbuild.V, space func(*kbuild.B, kbuild.V) kbuild.C, emit func(lo, hi kbuild.V)) {
	left := b.Var(maxSplit)
	isWS := func(at kbuild.V) kbuild.C { return space(b, b.Load8(b.Add(hay, at), 0)) }
	switch {
	case !ws && !last:
		lo := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			at := findIn(b, hay, lo.Get(), n, sep, m, false, false)
			b.If(b.Eq(at, b.Const(notFound)), l.Break)
			emit(lo.Get(), at)
			lo.Set(b.Add(at, m))
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
		emit(lo.Get(), n)
	case !ws:
		hi := b.Var(n)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			at := findIn(b, hay, b.Const(0), hi.Get(), sep, m, true, false)
			b.If(b.Eq(at, b.Const(notFound)), l.Break)
			emit(b.Add(at, m), hi.Get())
			hi.Set(at)
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
		emit(b.Const(0), hi.Get())
	case !last:
		i := b.Var(b.Const(0))
		skip := func() {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), n), l.Break)
				b.If(b.NotC(isWS(i.Get())), l.Break)
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		}
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			skip()
			b.If(b.Eq(i.Get(), n), l.Break)
			lo := i.Get()
			b.Loop(func(w *kbuild.Loop) {
				b.If(b.Eq(i.Get(), n), w.Break)
				b.If(isWS(i.Get()), w.Break)
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			emit(lo, i.Get())
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
		skip()
		b.If(b.Ne(i.Get(), n), func() { emit(i.Get(), n) })
	default:
		q := b.Var(n)
		skip := func() {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Zero(q.Get()), l.Break)
				b.If(b.NotC(isWS(b.Sub(q.Get(), b.Const(1)))), l.Break)
				q.Set(b.Sub(q.Get(), b.Const(1)))
			})
		}
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			skip()
			b.If(b.Zero(q.Get()), l.Break)
			hi := q.Get()
			b.Loop(func(w *kbuild.Loop) {
				b.If(b.Zero(q.Get()), w.Break)
				b.If(isWS(b.Sub(q.Get(), b.Const(1))), w.Break)
				q.Set(b.Sub(q.Get(), b.Const(1)))
			})
			emit(q.Get(), hi)
			left.Set(b.Sub(left.Get(), b.Const(1)))
		})
		skip()
		b.If(b.NonZero(q.Get()), func() { emit(b.Const(0), q.Get()) })
	}
}

// pyASCIICodecs are the encodings whose code of an ASCII text is its bytes, spelled as codecs
// finds them without a lookup (pyIsLit's, at most 16 bytes).
var pyASCIICodecs = []string{"utf-8", "utf8", "UTF-8", "ascii", "latin-1", "latin1", "iso-8859-1"}

// pyCodecArgs declines unless the encoding and errors operands from i on (at most two, as argc
// tells) are exact strs, the encoding one of pyASCIICodecs: any errors handler does, as an ASCII
// text raises no error to handle.
func pyCodecArgs(b *kbuild.B, argc kbuild.V) {
	b.If(b.GtU(argc, b.Const(3)), b.Decline)
	b.If(b.GeU(argc, b.Const(2)), func() {
		e := pyExactStr(b, b.Arg(1))
		known := b.Var(b.Const(0))
		for _, c := range pyASCIICodecs {
			b.If(b.Zero(known.Get()), func() { pyIsLit(b, e, c, func() { known.Set(b.Const(1)) }) })
		}
		b.If(b.Zero(known.Get()), b.Decline)
	})
	b.If(b.Eq(argc, b.Const(3)), func() { pyExactStr(b, b.Arg(2)) })
}

// pyStrEncode is str.encode of an ASCII str, or a str subclass's, to an ASCII-compatible encoding
// (pyCodecArgs): fresh bytes of its bytes, the one empty bytes object of the empty str.
func pyStrEncode(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	s := pyStrOrSub(b, b.Arg(0))
	n := b.Load32(s, cellBody)
	pyCodecArgs(b, argc)
	b.If(b.Zero(n), func() { b.AnswerKind(model.KBytes, pyEmptyBytes(b)) })
	requireASCII(b, s)
	total := pyBytesTotal(b, n)
	cell := pyBytesAt(b, pyBlocks(b, total)[0], total, n)
	copyBytes(b, pyStrBytes(b, cell), pyStrBytes(b, s), n)
	b.AnswerKind(model.KBytes, cell)
}
