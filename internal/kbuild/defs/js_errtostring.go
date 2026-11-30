package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ErrorPrototypeToString", Core: true, JS: []kbuild.Binding{{Holder: "Error.prototype", Name: "toString"}}, Build: errorToString})
}

// errorToString is Error.prototype.toString(): this's name ("Error" when undefined) and message joined
// by ": ", either alone when the other is empty or the message undefined. A this that is no object is
// a TypeError. A name or message that is no string (ToString may run code) or a string not flat and
// classified, and a lookup chainGet leaves, are the Go builtin's.
func errorToString(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeErrorPrototypeToString)) }
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { b.Raise("TypeError", "Error.prototype.toString called on a non-object") })
	obj := objRef(b, this.Payload)
	nv := chainGet(b, obj, b.Load32(b.Const(0), mem.HdrNameKey), other)
	name := b.Var(b.Const(0))
	b.IfElse(b.Eq(nv.Kind, b.Const(value.KindUndefined)), func() { name.Set(constString(b, "Error")) }, func() { name.Set(jsStrCell(b, nv, other)) })
	mv := chainGet(b, obj, b.Load32(b.Const(0), mem.HdrMessageKey), other)
	b.If(b.Eq(mv.Kind, b.Const(value.KindUndefined)), func() { b.AnswerKind(value.KindString, name.Get()) })
	msg := jsStrCell(b, mv, other)
	n := b.Load32(name.Get(), cellBody)
	m := b.Load32(msg, cellBody)
	b.If(b.Zero(n), func() { b.AnswerKind(value.KindString, msg) })
	b.If(b.Zero(m), func() { b.AnswerKind(value.KindString, name.Get()) })
	d := allocStr(b, b.Add(b.Add(n, m), b.Const(2)), b.And2(isASCII(b, name.Get()), isASCII(b, msg)))
	p := copyBytes(b, b.Add(d, b.Const(strBytes)), b.Add(name.Get(), b.Const(strBytes)), n)
	storeConst(b, p, 0, ": ")
	copyBytes(b, b.Add(p, b.Const(2)), b.Add(msg, b.Const(strBytes)), m)
	b.AnswerKind(value.KindString, d)
}
