package defs

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "TypedArrayJoin", Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: "join"}}, Build: typedArrayJoin})
}

// taMaxDigits is how many decimal digits an element of each kind can have; a float kind's integers
// are under 2^53.
var taMaxDigits = [value.TAKindCount]int{3, 3, 3, 5, 5, 10, 10, 16, 16, 16, 20, 20}

// typedArrayJoin is join(separator): each element's decimal string, the separator (a comma when it
// is undefined) between them. A separator that is not a string, and an element of a float type that
// is not an integer under 2^53 or is -0, are the Go builtin's.
func typedArrayJoin(b *kbuild.B) {
	which := uint64(coreout.WholeTypedArrayJoin)
	wholeAnswer(b)
	t := taValidate(b, which, taAnyMethod)
	sep := b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindString)), func() { whole(b, which) })
			sep.Set(arrFlatCell(b, a.Payload, func() { whole(b, which) }))
		})
	})
	b.If(b.Zero(t.length.Get()), func() {
		b.AnswerKind(value.KindString, allocStr(b, b.Const(0), b.Eq(b.Const(0), b.Const(0))))
	})
	sepLen := b.Var(b.Const(1))
	ascii := b.Var(b.Const(1))
	b.If(b.NonZero(sep.Get()), func() {
		sepLen.Set(b.Load32(sep.Get(), cellBody))
		b.If(b.NotC(asciiOf(b, sep.Get())), func() { ascii.Set(b.Const(0)) })
	})
	for kind := range value.TAKindCount {
		b.If(b.Eq(t.kind, b.Const(uint64(kind))), func() { taJoinKind(b, which, t, kind, sep.Get(), sepLen.Get(), ascii.Get()) })
	}
	whole(b, which)
}

// taJoinKind is typedArrayJoin over a view t of elements of kind.
func taJoinKind(b *kbuild.B, which uint64, t *taView, kind uint32, sep, sepLen, ascii kbuild.V) {
	w := taWidths[kind]
	n := t.length.Get()
	base := taElemAt(b, t, b.Const(0))
	shift := uint8(bits.TrailingZeros(uint(w)))
	// elem is element i as a sign (1 when negative) and a magnitude.
	elem := func(i kbuild.V) (neg, mag kbuild.V) {
		raw := taLoad(b, b.Add(base, b.Shl(i, shift)), w)
		var x kbuild.V
		switch kind {
		case value.TAUint8, value.TAUint8Clamped, value.TAUint16, value.TAUint32, value.TABigUint64:
			return b.Const(0), raw
		case value.TAInt8, value.TAInt16, value.TAInt32:
			x = b.Sar(b.Shl(raw, uint8(64-8*w)), uint8(64-8*w))
		case value.TABigInt64:
			x = raw
		default:
			ok, v := arrInt(b, elemNumber(b, kind, raw))
			b.If(b.NotC(ok), func() { whole(b, which) })
			x = v
		}
		s := b.Var(b.Const(0))
		m := b.Var(x)
		b.If(b.Lt(x, b.Const(0)), func() {
			s.Set(b.Const(1))
			m.Set(b.Sub(b.Const(0), x))
		})
		return s.Get(), m.Get()
	}
	digits := func(x kbuild.V) kbuild.V {
		nd := b.Var(b.Const(1))
		pw := uint64(10)
		for k := 1; k < taMaxDigits[kind]; k++ {
			b.If(b.GeU(x, b.Const(pw)), func() { nd.Set(b.Const(uint64(k + 1))) })
			pw *= 10
		}
		return nd.Get()
	}
	total := b.Var(b.Mul(b.Sub(n, b.Const(1)), sepLen))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.Zero(b.And(i.Get(), b.Const(1<<16-1))), b.Poll)
		neg, mag := elem(i.Get())
		total.Set(b.Add(total.Get(), b.Add(neg, digits(mag))))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.GtU(total.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, total.Get(), b.NonZero(ascii))
	b.If(b.Zero(ascii), func() { markASCII(b, d, value.StrAsciiNo) })
	p := b.Var(b.Add(d, b.Const(strBytes)))
	i.Set(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		b.If(b.NonZero(i.Get()), func() {
			b.IfElse(b.NonZero(sep), func() {
				p.Set(copyBytes(b, p.Get(), b.Add(sep, b.Const(strBytes)), sepLen))
			}, func() {
				b.Store8(p.Get(), 0, b.Const(','))
				p.Set(b.Add(p.Get(), b.Const(1)))
			})
		})
		neg, mag := elem(i.Get())
		b.If(b.NonZero(neg), func() {
			b.Store8(p.Get(), 0, b.Const('-'))
			p.Set(b.Add(p.Get(), b.Const(1)))
		})
		end := b.Add(p.Get(), digits(mag))
		at, x := b.Var(end), b.Var(mag)
		b.Loop(func(l *kbuild.Loop) {
			var q kbuild.V
			if w == 8 {
				q = b.DivU(x.Get(), b.Const(10))
			} else {
				q = divu10(b, x.Get())
			}
			at.Set(b.Sub(at.Get(), b.Const(1)))
			b.Store8(at.Get(), 0, b.Add(b.Sub(x.Get(), b.Mul(q, b.Const(10))), b.Const('0')))
			x.Set(q)
			b.If(b.Zero(x.Get()), l.Break)
		})
		p.Set(end)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, d)
}
