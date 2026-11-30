package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{
		Name:  "ArrayIsArray",
		JS:    []kbuild.Binding{{Holder: "Array", Name: "isArray"}},
		Build: arrayIsArray,
	})
}

// arrayIsArray is Array.isArray of the first argument: an object whose internal cell is an
// elements cell or an array dictionary; a proxy declines (jitcore.HandIsArray's port).
func arrayIsArray(b *kbuild.B) {
	no := func() { answerBool(b, b.Const(0)) }
	b.If(b.Zero(b.Argc()), no)
	a := b.Arg(0)
	b.If(b.NotC(isObjectKind(b, a.Kind)), no)
	cell := b.Load32(a.Payload, objCell)
	b.If(b.Zero(cell), no)
	tag := b.Load8(cell, 0)
	b.If(b.Eq(tag, b.Const(uint64(value.TagProxy))), b.Decline)
	b.If(b.Or2(b.Eq(tag, b.Const(uint64(value.TagElements))), b.Eq(tag, b.Const(uint64(value.TagArrayDict)))), func() {
		answerBool(b, b.Const(1))
	})
	no()
}
