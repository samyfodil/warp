// Package defs holds the builtin kernels written with internal/kbuild (docs/76): one file per
// family, js_ for JavaScript builtins, py_ for Python ones, shared_ for helpers both use. Each
// registers its Defs in an init; go generate ./internal/jitcore compiles them.
package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Layout offsets the kernels read, from a cell's ref.
const (
	cellBody   = mem.CellHeaderSize
	objCell    = mem.CellHeaderSize + value.ObjInternalOff // an object's internal cell
	strBytes   = mem.CellHeaderSize + mem.StringHeaderSize // a flat string's bytes
	strAux     = 2                                         // a string cell's flag half-word
	consLeft   = mem.CellHeaderSize + value.ConsLeftOff
	consRight  = mem.CellHeaderSize + value.ConsRightOff
	mix64Const = 0xff51afd7ed558ccd
)

// isObjectKind is whether kind k is an object's or a function's.
func isObjectKind(b *kbuild.B, k kbuild.V) kbuild.C {
	return b.Or2(b.Eq(k, b.Const(value.KindObject)), b.Eq(k, b.Const(value.KindFunction)))
}

// answerBool answers the Boolean x (0 or 1).
func answerBool(b *kbuild.B, x kbuild.V) { b.AnswerKind(value.KindBool, x) }

// mix64 is vm.hashValue's mixer of a word; m is b.Const(mix64Const), made once by a caller mixing
// two words.
func mix64(b *kbuild.B, x, m kbuild.V) kbuild.V {
	x = b.Xor(x, b.ShrU(x, 33))
	x = b.Mul(x, m)
	return b.Xor(x, b.ShrU(x, 33))
}

// flatString is string ref s flat: a cons string already flattened (its right side 0) is its left
// side; any other rope declines.
func flatString(b *kbuild.B, s kbuild.V) kbuild.V {
	v := b.Var(s)
	b.If(b.Eq(b.Load8(s, 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(s, consRight)), b.Decline)
		v.Set(b.Load32(s, consLeft))
	})
	return v.Get()
}

// ifUndetectable runs then when v is an undetectable object (value.ObjUndetectableAux, docs/81).
func ifUndetectable(b *kbuild.B, v kbuild.Pair, then func()) {
	b.If(b.Or2(b.Eq(v.Kind, b.Const(value.KindObject)), b.Eq(v.Kind, b.Const(value.KindFunction))), func() {
		mark := b.Load8(b.And(v.Payload, b.Const(0xffffffff)), value.ObjUndetectableByteOff)
		b.If(b.NonZero(b.And(mark, b.Const(value.ObjUndetectableAux))), then)
	})
}
