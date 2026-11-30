package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeToString", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "toString"}}, Build: objectToString})
}

// The builtin tags of Object.prototype.toString, by the index objectToString picks.
var builtinTags = []string{"Object", "Array", "Arguments", "Function", "Error", "Date", "RegExp", "Boolean", "Number", "String"}

const (
	tagArray = iota + 1
	tagArguments
	tagFunction
	tagError
	tagDate
	tagRegExp
	tagBoolean
	tagNumber
	tagString
)

// objectToString is Object.prototype.toString(): "[object Undefined]" and "[object Null]", else
// "[object " + the @@toStringTag of ToObject(this) when it is a string, else the builtin tag of its
// internal slots + "]". A primitive's lookup starts at the running realm's wrapper prototype. A Proxy
// on the chain (IsArray and [[Get]] run its traps), an accessor @@toStringTag and a tag string not
// flat and classified are the Go builtin's. A scope object or a module namespace keeps its tag in a
// shared box, read through it.
func objectToString(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeObjectPrototypeToString)) }
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.Eq(this.Kind, b.Const(value.KindUndefined)), func() { answerConstString(b, "[object Undefined]") })
	b.If(b.Eq(this.Kind, b.Const(value.KindNull)), func() { answerConstString(b, "[object Null]") })
	builtin := b.Var(b.Const(0))
	start := b.Var(b.Const(0))
	b.IfElse(isObjectKind(b, this.Kind), func() {
		obj := objRef(b, this.Payload)
		start.Set(obj)
		cell := b.Load32(obj, cellBody+value.ObjInternalOff)
		ctag := b.Var(b.Const(0))
		b.If(b.NonZero(cell), func() { ctag.Set(b.Load8(cell, 0)) })
		is := func(tag uint8) kbuild.C { return b.Eq(ctag.Get(), b.Const(uint64(tag))) }
		b.IfElse(b.Or2(is(value.TagElements), is(value.TagArrayDict)), func() { builtin.Set(b.Const(tagArray)) }, func() {
			b.IfElse(is(value.TagArguments), func() { builtin.Set(b.Const(tagArguments)) }, func() {
				b.IfElse(b.Eq(this.Kind, b.Const(value.KindFunction)), func() { builtin.Set(b.Const(tagFunction)) }, func() {
					b.IfElse(b.NonZero(anyOwnEntry(b, obj, b.Load32(b.Const(0), mem.HdrErrorDataKey), 0, value.PropPrivate)), func() { builtin.Set(b.Const(tagError)) }, func() {
						b.If(is(value.TagDate), func() { builtin.Set(b.Const(tagDate)) })
						b.If(is(value.TagRegExp), func() { builtin.Set(b.Const(tagRegExp)) })
						b.If(is(value.TagPrimitive), func() { builtin.Set(primitiveTag(b, b.Load64(cell, cellBody))) })
					})
				})
			})
		})
	}, func() {
		p := b.Load32(realmSlot(b, 0, b.And(this.Kind, b.Const(value.RealmProtoSlots-1))), cellBody)
		start.Set(p)
		builtin.Set(primitiveTag(b, this.Kind))
	})
	sym := b.Load32(b.Const(0), mem.HdrToStringTagSym)
	tag := b.Var(b.Const(0))
	at := b.Var(start.Get())
	b.Loop(func(l *kbuild.Loop) {
		obj := at.Get()
		b.If(isProxy(b, obj), other)
		e := anyOwnEntry(b, obj, sym, value.PropPrivate, 0)
		b.If(b.NonZero(e), func() {
			b.If(b.NonZero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropAccessor))), other)
			k := b.Var(b.Load64(e, value.PropValueOff))
			v := b.Var(b.Load64(e, value.PropValueOff+8))
			b.If(b.Eq(k.Get(), b.Const(value.KindBox)), func() {
				box := objRef(b, v.Get())
				k.Set(b.Load64(box, cellBody))
				v.Set(b.Load64(box, cellBody+8))
			})
			b.If(b.Eq(k.Get(), b.Const(value.KindString)), func() { tag.Set(jsStrCell(b, kbuild.Pair{Kind: k.Get(), Payload: v.Get()}, other)) })
			l.Break()
		})
		p := b.Load32(obj, cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		at.Set(p)
	})
	t := tag.Get()
	b.If(b.NonZero(t), func() {
		n := b.Load32(t, cellBody)
		d := allocStr(b, b.Add(n, b.Const(9)), isASCII(b, t))
		storeConst(b, d, strBytes, "[object ")
		end := copyBytes(b, b.Add(d, b.Const(strBytes+8)), b.Add(t, b.Const(strBytes)), n)
		b.Store8(end, 0, b.Const(']'))
		b.AnswerKind(value.KindString, d)
	})
	for i, name := range builtinTags[1:] {
		b.If(b.Eq(builtin.Get(), b.Const(uint64(i+1))), func() { answerConstString(b, "[object "+name+"]") })
	}
	answerConstString(b, "[object Object]")
}

// primitiveTag is the builtin tag of a primitive of value kind k, or of a wrapper holding one: Boolean,
// Number or String, and Object for the others.
func primitiveTag(b *kbuild.B, k kbuild.V) kbuild.V {
	t := b.Var(b.Const(0))
	b.If(b.Eq(k, b.Const(value.KindBool)), func() { t.Set(b.Const(tagBoolean)) })
	b.If(b.Or2(b.Eq(k, b.Const(value.KindNumber)), b.Eq(k, b.Const(value.KindSmi))), func() { t.Set(b.Const(tagNumber)) })
	b.If(b.Eq(k, b.Const(value.KindString)), func() { t.Set(b.Const(tagString)) })
	return t.Get()
}

// storeConst writes the bytes of s at arena offset d+off, a word at a time and then the bytes left.
func storeConst(b *kbuild.B, d kbuild.V, off int32, s string) {
	for len(s) >= 8 {
		var w uint64
		for i := 7; i >= 0; i-- {
			w = w<<8 | uint64(s[i])
		}
		b.Store64(d, off, b.Const(w))
		s, off = s[8:], off+8
	}
	for i := range len(s) {
		b.Store8(d, off+int32(i), b.Const(uint64(s[i])))
	}
}

// constString is a new string of the ASCII text s.
func constString(b *kbuild.B, s string) kbuild.V {
	d := allocStr(b, b.Const(uint64(len(s))), b.Eq(b.Const(0), b.Const(0)))
	storeConst(b, d, strBytes, s)
	return d
}

// answerConstString answers a new string of the ASCII text s.
func answerConstString(b *kbuild.B, s string) { b.AnswerKind(value.KindString, constString(b, s)) }
