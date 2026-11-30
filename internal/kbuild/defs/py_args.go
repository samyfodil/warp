package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pySsize is argument i as the Py_ssize_t converter takes it (py/runtime clinicSsize): an int's or a
// bool's value; a big int past an int64 raises OverflowError, and anything else asks the caller for
// its __index__ (kbuild.B.Coerce).
func pySsize(b *kbuild.B, i int) kbuild.V {
	x := b.Arg(i)
	out := b.Var(x.Payload)
	b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool)))), func() {
		b.IfElse(b.Eq(x.Kind, b.Const(value.KindBigInt)), func() {
			out.Set(pyBigSsize(b, b.And(x.Payload, b.Const(0xffffffff))))
		}, func() { b.Coerce(i, coreout.CoerceIndex) })
	})
	return out.Get()
}

// pyBigSsize is big int cell c's value, which raises OverflowError past an int64.
func pyBigSsize(b *kbuild.B, c kbuild.V) kbuild.V {
	overflow := func() { b.Raise("OverflowError", "Python int too large to convert to C ssize_t") }
	n := b.Load32(c, cellBody+value.BigLenOff)
	b.If(b.GtU(n, b.Const(8)), overflow)
	mag, j := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(j.Get(), n), l.Break)
		mag.Set(b.Or(b.Shl(mag.Get(), 8), b.Load8(b.Add(c, j.Get()), cellBody+value.BigBytesOff)))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	out := b.Var(mag.Get())
	b.IfElse(b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))), func() {
		b.If(b.GtU(mag.Get(), b.Const(1<<63)), overflow)
		out.Set(b.Sub(b.Const(0), mag.Get()))
	}, func() {
		b.If(b.GtU(mag.Get(), b.Const(1<<63-1)), overflow)
	})
	return out.Get()
}
