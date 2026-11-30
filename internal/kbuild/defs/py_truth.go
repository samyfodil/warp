package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyTruth", Build: pyTruth})
}

// pyTruth is the truth of a tuple, a list, a str, a bytes, a dict whose entries are a table, a set or
// a frozenset (whether they hold anything), and of an instance or an exception whose class, a Python class or a builtin type, gives
// neither __bool__ nor __len__ (true, as its truth plan says) or deque's __len__ alone (whether the
// deque holds anything); anything else declines.
func pyTruth(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	nonEmpty := func(n kbuild.V) {
		b.If(b.Zero(n), func() { answerBool(b, b.Const(0)) })
		answerBool(b, b.Const(1))
	}
	b.If(b.Or2(b.Eq(x.Kind, b.Const(model.KSet)), b.Eq(x.Kind, b.Const(model.KFrozenSet))), func() {
		t := b.Load32(x.Payload, objCell)
		b.If(b.Zero(t), b.Decline)
		nonEmpty(b.Load32(t, cellBody+value.PTUsedOff))
	})
	b.If(b.Eq(x.Kind, b.Const(model.KTuple)), func() { nonEmpty(b.Load32(x.Payload, pyElemLen)) })
	b.If(b.Eq(x.Kind, b.Const(model.KList)), func() {
		e := b.Load32(x.Payload, objCell)
		b.If(b.Zero(e), b.Decline)
		nonEmpty(b.Load32(e, pyElemLen))
	})
	b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() { nonEmpty(b.Load32(flatString(b, x.Payload), cellBody)) })
	b.If(b.Eq(x.Kind, b.Const(model.KBytes)), func() { nonEmpty(b.Load32(b.And(x.Payload, b.Const(0xffffffff)), cellBody)) })
	b.If(b.Eq(x.Kind, b.Const(model.KDict)), func() {
		t := b.Load32(x.Payload, objCell)
		b.If(b.Zero(t), b.Decline)
		b.If(b.Ne(b.Load8(t, 0), b.Const(uint64(value.TagMapTable))), b.Decline)
		nonEmpty(b.Load32(t, cellBody+value.HTSizeOff))
	})
	b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KObj)), b.Eq(x.Kind, b.Const(model.KExc)))), b.Decline)
	clsKind := b.Load64(x.Payload, pyInstClass)
	cls := b.Load32(x.Payload, pyInstClass+8)
	ver := b.Var(b.Const(0))
	b.IfElse(b.Eq(clsKind, b.Const(model.KClass)), func() {
		ver.Set(b.Load32(cls, pyClsVersion))
		b.If(b.Zero(ver.Get()), b.Decline)
	}, func() {
		b.If(b.Ne(clsKind, b.Const(model.KType)), b.Decline)
	})
	key := b.Or(b.Or(b.Shl(x.Kind, 40), b.Or(b.Shl(clsKind, 32), cls)), b.Const(PyPlanTruth))
	e := pyPlanEntry(b, key, b.Const(PyPlanFlagName), ver.Get())
	res := b.Load64(e, PyPlanResultOff)
	b.If(b.Eq(res, b.Const(PyPlanDequeLen)), func() { nonEmpty(pyDqField(b, pyDequeState(b, x), pyDqLen)) })
	b.If(b.Ne(res, b.Const(PyPlanAbsent)), b.Decline)
	answerBool(b, b.Const(1))
}
