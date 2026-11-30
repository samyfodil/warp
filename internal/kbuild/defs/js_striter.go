package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "StringIterator", Core: true, JS: []kbuild.Binding{{Holder: "String.prototype", Name: "@@iterator"}},
		Build: stringIterator})
	kbuild.Register(kbuild.Def{Name: "StringIteratorNext", Core: true, JS: []kbuild.Binding{{Holder: "%StringIteratorPrototype%", Name: "next"}},
		Build: stringIteratorNext})
}

// stringIterator is String.prototype[@@iterator] of a string this: a String Iterator over it, as the
// VM's newStringIterator makes one (an object of the size newObject gives, of the running realm's
// %StringIteratorPrototype%, whose entries are the private ones of mem.HdrStringIterKeys holding the
// string and the byte offset 0). Any other this, which ToString converts or throws for, is Go's.
func stringIterator(b *kbuild.B) {
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.Ne(this.Kind, b.Const(value.KindString)), func() { whole(b, coreout.WholeStringIterator) })
	b.AnswerKind(value.KindObject, newSlotsObject(b, value.IterProtoString, value.ObjBodySize, mem.HdrStringIterKeys,
		this, kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(0)}))
}

// stringIteratorNext is %StringIteratorPrototype%.next(): the result of the code point at the
// iterator's byte offset, as a string, the offset moved past it, or at the end the result done. A
// string is canonical WTF-8 (AllocString), so a surrogate of three bytes is a lone one. An iterator
// over a rope not yet flat, a byte that starts no character, and any object that is not a String
// Iterator are the Go builtin's. The offset moves only once the result is made, so a kernel
// run again for room yields the same code point.
func stringIteratorNext(b *kbuild.B) {
	other := func() { whole(b, coreout.WholeStringIteratorNext) }
	wholeAnswer(b)
	slots := slotBoxes(b, b.Recv(), mem.HdrStringIterKeys, 2, other)
	strBox, idxBox := slots[0], slots[1]
	s := b.Var(b.And(b.Load64(strBox, cellBody+8), b.Const(0xffffffff)))
	b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(s.Get(), consRight)), other)
		s.Set(b.Load32(s.Get(), consLeft))
	})
	size := b.Load32(s.Get(), cellBody)
	off := b.F2I(b.Load64(idxBox, cellBody+8))
	b.If(b.GeU(off, size), func() {
		b.AnswerKind(value.KindObject, newResult(b, value.ResultIter, kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)},
			kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(1)}))
	})
	w := charAt(b, b.Add(b.Add(s.Get(), off), b.Const(strBytes)), b.Sub(size, off))
	b.If(b.Zero(w), other)
	d := allocStr(b, w, b.Eq(w, b.Const(1)))
	copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(b.Add(s.Get(), off), b.Const(strBytes)), w)
	r := newResult(b, value.ResultIter, kbuild.Pair{Kind: b.Const(value.KindString), Payload: d},
		kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(0)})
	b.Store64(idxBox, cellBody+8, b.I2F(b.Add(off, w)))
	b.AnswerKind(value.KindObject, r)
}

// charAt is the byte length of the WTF-8 character at arena offset p, of the left bytes there, or 0
// when no character of at most left bytes starts there: a well-formed UTF-8 sequence, or the three
// bytes of a lone surrogate.
func charAt(b *kbuild.B, p, left kbuild.V) kbuild.V {
	c := b.Load8(p, 0)
	w := b.Var(b.Const(0))
	cont := func(k int32) kbuild.C { return b.Eq(b.And(b.Load8(p, k), b.Const(0xC0)), b.Const(0x80)) }
	b.IfElse(b.LtU(c, b.Const(0x80)), func() { w.Set(b.Const(1)) }, func() {
		b.If(b.And2(inRange(b, c, 0xC2, 0xE0-0xC2), b.GeU(left, b.Const(2))), func() {
			b.If(cont(1), func() { w.Set(b.Const(2)) })
		})
		b.If(b.And2(inRange(b, c, 0xE0, 0x10), b.GeU(left, b.Const(3))), func() {
			b.If(b.And2(cont(1), cont(2)), func() {
				b.IfElse(b.Eq(c, b.Const(0xE0)), func() {
					b.If(b.GeU(b.Load8(p, 1), b.Const(0xA0)), func() { w.Set(b.Const(3)) })
				}, func() { w.Set(b.Const(3)) })
			})
		})
		b.If(b.And2(inRange(b, c, 0xF0, 5), b.GeU(left, b.Const(4))), func() {
			b.If(b.And2(cont(1), cont(2), cont(3)), func() {
				c1 := b.Load8(p, 1)
				ok := b.Var(b.Const(1))
				b.If(b.And2(b.Eq(c, b.Const(0xF0)), b.LtU(c1, b.Const(0x90))), func() { ok.Set(b.Const(0)) })
				b.If(b.And2(b.Eq(c, b.Const(0xF4)), b.GeU(c1, b.Const(0x90))), func() { ok.Set(b.Const(0)) })
				b.If(b.NonZero(ok.Get()), func() { w.Set(b.Const(4)) })
			})
		})
	})
	return w.Get()
}
