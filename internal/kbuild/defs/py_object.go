package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyMaxMold is the most bytes of an instance's block the kernel copies a mold into; a bigger one
// declines.
const pyMaxMold = 1024

func init() {
	kbuild.Register(kbuild.Def{Name: "PyObjectNew", Py: []kbuild.Binding{{Holder: "builtins", Name: "object"}}, Build: pyObjectNew})
}

// pyObjectNew is object(), and a call of a class whose construct plan (mem.PyCtor*) of its version
// makes its instance with no __init__ to call (the call template takes such a class to object's
// entry): the instance is a block of the plan's bytes, the plan's mold copied into it, of count zero
// (the template counts the answer), its birth logged. The class is counted twice more (the instance
// holds two references to it); a str subclass's instance holds its one argument, an exact str, as
// its base, counted one more, or the decimal str of an int argument of fewer than ten digits.
func pyObjectNew(b *kbuild.B) {
	fn := b.Fn()
	plan := b.Var(b.Const(0))
	b.IfElse(b.Eq(fn.Kind, b.Const(model.KType)), func() {
		b.If(b.NonZero(fn.Payload), b.Decline)
		plan.Set(b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelObjectPlanOff))
	}, func() {
		b.If(b.Ne(fn.Kind, b.Const(model.KClass)), b.Decline)
		cls := b.And(fn.Payload, b.Const(0xffffffff))
		p := b.Load32(cls, cellBody+value.PyClsPlanOff+8)
		b.If(b.Zero(p), b.Decline)
		b.If(b.Ne(b.Load32(p, mem.PyCtorVersionOff), b.Load32(cls, cellBody+value.PyClsVersionOff+8)), b.Decline)
		plan.Set(p)
	})
	p := plan.Get()
	b.If(b.Zero(p), b.Decline)
	kind := b.Load32(p, mem.PyCtorKindOff)
	// isInt is a str plan's argument being an int, whose str is a block of its own.
	isInt := b.Var(b.Const(0))
	b.IfElse(b.Eq(kind, b.Const(mem.PyCtorKindBare)), func() {
		b.If(b.NonZero(b.Argc()), b.Decline)
	}, func() {
		b.If(b.Ne(kind, b.Const(mem.PyCtorKindStr)), b.Decline)
		b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
		b.If(b.And2(b.Ne(b.Arg(0).Kind, b.Const(value.KindString)), b.Ne(b.Arg(0).Kind, b.Const(model.KInt))), b.Decline)
		b.If(b.Eq(b.Arg(0).Kind, b.Const(model.KInt)), func() { isInt.Set(b.Const(1)) })
	})
	total := b.Load32(p, mem.PyCtorTotalOff)
	b.If(b.GtU(total, b.Const(pyMaxMold)), b.Decline)
	digits, strTotal := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.NonZero(isInt.Get()), func() {
		digits.Set(pyDecimalLen(b, b.Arg(0).Payload))
		strTotal.Set(pyStrTotal(b, digits.Get()))
	})
	pyBirthRoom(b, 1)
	blocks := pyBlocks(b, total, strTotal.Get())
	blk := blocks[0]
	b.Store64(blk, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(blk, b.Const(mem.CellPrefixSize))
	end := b.Add(blk, total)
	src := b.Var(b.Add(p, b.Const(mem.PyCtorMoldOff)))
	dst := b.Var(cell)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(dst.Get(), end), l.Break)
		b.Store64(dst.Get(), 0, b.Load64(src.Get(), 0))
		src.Set(b.Add(src.Get(), b.Const(8)))
		dst.Set(b.Add(dst.Get(), b.Const(8)))
	})
	b.If(b.Eq(kind, b.Const(mem.PyCtorKindStr)), func() {
		x := b.Arg(0)
		b.IfElse(b.Eq(x.Kind, b.Const(model.KInt)), func() {
			s := pyStrAt(b, blocks[1], strTotal.Get(), digits.Get(), b.Const(uint64(value.StrSlot|value.StrAsciiYes)))
			pyDecimal(b, pyStrBytes(b, s), digits.Get(), x.Payload)
			b.Store64(cell, pyInstBase, b.Const(value.KindString))
			b.Store64(cell, pyInstBase+8, s)
		}, func() {
			b.Store64(cell, pyInstBase, x.Kind)
			b.Store64(cell, pyInstBase+8, x.Payload)
			pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
		})
	})
	cls := b.And(fn.Payload, b.Const(0xffffffff))
	pyIncRef(b, fn.Kind, cls)
	pyIncRef(b, fn.Kind, cls)
	pyLogBirth(b, cell)
	b.AnswerKind(model.KObj, cell)
}

// pyDecimalMax bounds the magnitude of an int pyDecimalLen writes; a larger one declines.
const pyDecimalMax = 999999999

// pyDivTen is n / 10 for n below 2^32, by its reciprocal.
func pyDivTen(b *kbuild.B, n kbuild.V) kbuild.V { return b.ShrU(b.Mul(n, b.Const(0xCCCCCCCD)), 35) }

// pyDecimalLen is the length of int n's decimal str, its sign included.
func pyDecimalLen(b *kbuild.B, n kbuild.V) kbuild.V {
	b.If(b.Or2(b.Gt(n, b.ConstI(pyDecimalMax)), b.Lt(n, b.ConstI(-pyDecimalMax))), b.Decline)
	d := b.Var(b.Const(1))
	b.If(b.Lt(n, b.ConstI(0)), func() { d.Set(b.Const(2)) })
	m := b.Var(pyMagnitude(b, n))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LtU(m.Get(), b.Const(10)), l.Break)
		m.Set(pyDivTen(b, m.Get()))
		d.Set(b.Add(d.Get(), b.Const(1)))
	})
	return d.Get()
}

// pyMagnitude is |n|.
func pyMagnitude(b *kbuild.B, n kbuild.V) kbuild.V {
	m := b.Var(n)
	b.If(b.Lt(n, b.ConstI(0)), func() { m.Set(b.Sub(b.Const(0), n)) })
	return m.Get()
}

// pyDecimal writes int n's decimal str, of length d (pyDecimalLen), to the bytes at p.
func pyDecimal(b *kbuild.B, p, d, n kbuild.V) {
	m := b.Var(pyMagnitude(b, n))
	at := b.Var(d)
	b.Loop(func(l *kbuild.Loop) {
		q := pyDivTen(b, m.Get())
		at.Set(b.Sub(at.Get(), b.Const(1)))
		b.Store8(b.Add(p, at.Get()), 0, b.Add(b.Sub(m.Get(), b.Mul(q, b.Const(10))), b.Const('0')))
		m.Set(q)
		b.If(b.Zero(m.Get()), l.Break)
	})
	b.If(b.Lt(n, b.ConstI(0)), func() { b.Store8(p, 0, b.Const('-')) })
}
