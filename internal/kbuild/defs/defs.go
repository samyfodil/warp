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

// mutating is d for a kernel that stores into a container in argument arg, an object cell of one of
// kinds: run from machine code it declines an old container the remembered set does not hold, which
// the builtin's Go entry stores into through the write barrier (mem.Barrier).
func mutating(d kbuild.Def, arg int, kinds ...uint64) kbuild.Def {
	build := d.Build
	d.Mutates = true
	d.Build = func(b *kbuild.B) {
		b.If(b.And2(b.NotC(b.InGo()), b.GtU(b.Argc(), b.Const(uint64(arg)))), func() {
			x := b.Arg(arg)
			is := b.Eq(x.Kind, b.Const(kinds[0]))
			for _, k := range kinds[1:] {
				is = b.Or2(is, b.Eq(x.Kind, b.Const(k)))
			}
			b.If(is, func() {
				b.If(needsBarrier(b, b.And(x.Payload, b.Const(0xffffffff))), b.Decline)
			})
		})
		build(b)
	}
	return d
}

// needsBarrier is whether a reference stored into the cell at ref takes mem.Barrier: the cell is old
// and not yet in the remembered set.
func needsBarrier(b *kbuild.B, ref kbuild.V) kbuild.C {
	flags := b.And(b.Load8(ref, 1), b.Const(uint64(mem.FlagOld|mem.FlagRemembered)))
	return b.Eq(flags, b.Const(uint64(mem.FlagOld)))
}

// pyLeftBehind takes storage st, which its object just left for another, out of the minor
// collection's scan of the remembered set by clearing its flag (py/runtime leftBehind): its slots are
// stale copies, whose counted values may die and their cells be reused.
func pyLeftBehind(b *kbuild.B, st kbuild.V) {
	b.Store8(st, 1, b.And(b.Load8(st, 1), b.Const(uint64(^mem.FlagRemembered))))
}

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
