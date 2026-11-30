package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The Python builtins' kernels: each answers what py/runtime's builtin answers for the calls it
// decides (its quickCall's cases and more) and declines the rest, so the Go builtin raises, calls
// Python and decides everything else exactly as before.

func init() {
	kbuild.Register(kbuild.Def{Name: "PyIsInstance", Py: []kbuild.Binding{{Holder: "builtins", Name: "isinstance"}}, Build: pyIsInstance})
	kbuild.Register(kbuild.Def{Name: "PyIsSubclass", Py: []kbuild.Binding{{Holder: "builtins", Name: "issubclass"}}, Build: pyIsSubclass})
	kbuild.Register(kbuild.Def{Name: "PyCallable", Py: []kbuild.Binding{{Holder: "builtins", Name: "callable"}}, Build: pyCallable})
	kbuild.Register(kbuild.Def{Name: "PyLen", Py: []kbuild.Binding{{Holder: "builtins", Name: "len"}}, Build: pyLen})
	kbuild.Register(kbuild.Def{Name: "PyType", Py: []kbuild.Binding{{Holder: "builtins", Name: "type"}}, Build: pyType})
	kbuild.Register(kbuild.Def{Name: "PyStr", Py: []kbuild.Binding{{Holder: "builtins", Name: "str"}}, Build: pyStr})
	kbuild.Register(kbuild.Def{Name: "PyId", Py: []kbuild.Binding{{Holder: "builtins", Name: "id"}}, Build: pyID})
	kbuild.Register(kbuild.Def{Name: "PyExcMatch", Build: pyExcMatch})
}

// pyID is id(x) of a value whose payload fits 32 bits (py/runtime smallID): its kind and payload, a
// small int. Any other declines (a wide int).
func pyID(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	b.If(b.Or2(b.Zero(x.Kind), b.GeU(x.Payload, b.Const(1<<32))), b.Decline)
	b.AnswerKind(model.KInt, b.Or(b.Shl(x.Kind, 32), x.Payload))
}

// pyNoInstance answers False for isinstance, but declines for an instance (KObj): CPython then asks
// its __class__, which a property may answer.
func pyNoInstance(b *kbuild.B) {
	b.If(b.Eq(b.Arg(0).Kind, b.Const(model.KObj)), b.Decline)
	answerBool(b, b.Const(0))
}

// pySubclassOf runs yes when the class whose key is k (mro its MRO tuple, 0 for a builtin type)
// derives from class c, which pyPlainClass passed; it falls through when it does not and declines
// when it cannot tell.
func pySubclassOf(b *kbuild.B, k, mro kbuild.V, c kbuild.Pair, yes func()) {
	ck := pyKey(b, c.Kind, c.Payload)
	b.IfElse(b.NonZero(mro), func() {
		pyTupleHas(b, mro, ck, yes)
	}, func() {
		b.If(b.Eq(ck, k), yes)
		// A builtin type's MRO is builtin types: a class is never among them.
		b.If(b.Eq(c.Kind, b.Const(model.KType)), func() {
			b.If(b.Eq(c.Payload, b.Const(PyTyObject)), yes)
			pyTypeDerives(b, b.And(k, b.Const(0xffffffff)), c.Payload, yes)
		})
	})
}

// pyMaxBases bounds pyTypeDerives's walk; a longer one declines.
const pyMaxBases = 16

// pyTypeDerives runs yes when builtin type id derives from builtin type base, walking the builtin
// types' bases (PyKernelTypeBasesOff); it falls through when it does not and declines when the table
// cannot tell.
func pyTypeDerives(b *kbuild.B, id, base kbuild.V, yes func()) {
	tb := b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelTypeBasesOff)
	b.If(b.Zero(tb), b.Decline)
	n := b.Load32(tb, cellBody)
	at := b.Var(id)
	steps := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(at.Get(), base), yes)
		b.If(b.GeU(at.Get(), n), b.Decline)
		b.If(b.GtU(steps.Get(), b.Const(pyMaxBases)), b.Decline)
		steps.Set(b.Add(steps.Get(), b.Const(1)))
		next := b.Load32(b.Add(tb, b.Shl(at.Get(), 2)), cellBody+4)
		b.If(b.Eq(next, b.Const(PyTypeBaseAsk)), b.Decline)
		b.If(b.Eq(next, b.Const(PyTypeBaseNone)), l.Break)
		at.Set(next)
	})
}

// pyExcMatch is OpPyExcMatch's test of exception exc against an except clause's class or tuple of
// classes (py/runtime excMatch): every class one that derives from BaseException, then isinstance's
// answer. A clause of any other value, or one the kernel cannot tell, declines: Go raises its
// TypeError.
func pyExcMatch(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	exc := pyTypeKey(PyTyBaseException)
	valid := func(c kbuild.Pair) {
		ok := b.Var(b.Const(0))
		b.IfElse(b.Eq(c.Kind, b.Const(model.KType)), func() {
			pyTypeDerives(b, c.Payload, b.Const(PyTyBaseException), func() { ok.Set(b.Const(1)) })
		}, func() {
			b.If(b.Ne(c.Kind, b.Const(model.KClass)), b.Decline)
			pyTupleHas(b, pyMROOf(b, pyKey(b, c.Kind, c.Payload)), b.Const(exc), func() { ok.Set(b.Const(1)) })
		})
		b.If(b.Zero(ok.Get()), b.Decline)
	}
	y := b.Arg(1)
	b.IfElse(b.Eq(y.Kind, b.Const(model.KTuple)), func() {
		n := b.Load32(y.Payload, pyElemLen)
		b.If(b.GtU(n, b.Const(pyMaxTuple)), b.Decline)
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			e := b.Add(y.Payload, b.Shl(i.Get(), 4))
			valid(kbuild.Pair{Kind: b.Load64(e, pyElemSlots), Payload: b.Load64(e, pyElemSlots+8)})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}, func() { valid(y) })
	pyIsInstance(b)
}

// pyIsInstance is isinstance(x, cls) for cls a builtin type, a class whose metaclass is type, or a
// tuple of them (CPython's exact-type test first, then the MRO).
func pyIsInstance(b *kbuild.B) {
	yes := func() { answerBool(b, b.Const(1)) }
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	k := pyClassOf(b, b.Arg(0))
	y := b.Arg(1)
	b.If(b.Eq(pyKey(b, y.Kind, y.Payload), k), yes)
	mro := pyMROOf(b, k)
	b.If(b.Eq(y.Kind, b.Const(model.KTuple)), func() {
		n := b.Load32(y.Payload, pyElemLen)
		b.If(b.GtU(n, b.Const(pyMaxTuple)), b.Decline)
		p := b.Var(y.Payload)
		b.Loop(func(l *kbuild.Loop) {
			t := b.Arg(1).Payload
			b.If(b.Eq(p.Get(), b.Add(t, b.Shl(b.Load32(t, pyElemLen), 4))), l.Break)
			e := p.Get()
			c := kbuild.Pair{Kind: b.Load64(e, pyElemSlots), Payload: b.Load64(e, pyElemSlots+8)}
			b.If(b.Eq(pyKey(b, c.Kind, c.Payload), k), yes)
			pyPlainClass(b, c)
			pySubclassOf(b, k, mro, c, yes)
			// An instance's miss asks its __class__ before the next class is tried.
			b.If(b.Eq(b.Arg(0).Kind, b.Const(model.KObj)), b.Decline)
			p.Set(b.Add(e, b.Const(value.ElemSlotSize)))
		})
		answerBool(b, b.Const(0))
	})
	pyPlainClass(b, y)
	pySubclassOf(b, k, mro, y, yes)
	pyNoInstance(b)
}

// pyIsSubclass is issubclass(c, cls) of a class against a builtin type or a class whose metaclass
// is type.
func pyIsSubclass(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	a, c := b.Arg(0), b.Arg(1)
	b.If(b.And2(b.Ne(a.Kind, b.Const(model.KType)), b.Ne(a.Kind, b.Const(model.KClass))), b.Decline)
	pyPlainClass(b, c)
	k := pyKey(b, a.Kind, a.Payload)
	pySubclassOf(b, k, pyMROOf(b, k), c, func() { answerBool(b, b.Const(1)) })
	answerBool(b, b.Const(0))
}

// pyCallableKinds are callable whatever their value (py/runtime isCallable); pyPlainKinds are
// builtin types' own values, none of whose types has a __call__.
var (
	pyCallableKinds = []uint64{value.KindFunction, model.KBuiltin, model.KType, model.KClass, model.KMeth,
		model.KPartial, model.KCached, model.KCmpKey, model.KGetter, model.KAlias, model.KWeakRef}
	pyPlainKinds = []uint64{model.KNone, model.KBool, model.KInt, value.KindBigInt, model.KFloat,
		value.KindString, model.KList, model.KTuple, model.KDict, model.KSet, model.KFrozenSet,
		model.KBytes, model.KByteArray, model.KRange, model.KComplex}
)

func kindIn(b *kbuild.B, k kbuild.V, kinds []uint64) kbuild.C {
	cs := make([]kbuild.C, len(kinds))
	for i, x := range kinds {
		cs[i] = b.Eq(k, b.Const(x))
	}
	return b.Or2(cs...)
}

// pyCallable is callable(x) of a value whose kind decides it; an instance, an exception, a module
// and a descriptor decline (their __call__ is looked up).
func pyCallable(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	k := b.Arg(0).Kind
	b.If(kindIn(b, k, pyCallableKinds), func() { answerBool(b, b.Const(1)) })
	b.If(kindIn(b, k, pyPlainKinds), func() { answerBool(b, b.Const(0)) })
	b.Decline()
}

// pyType is type(x), the one-argument form.
func pyType(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	k := pyClassOf(b, b.Arg(0))
	b.Answer(b.ShrU(k, 32), b.And(k, b.Const(0xffffffff)))
}

// pyStr is str(s) of an exact str: s itself.
func pyStr(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	s := b.Arg(0)
	b.If(b.Ne(s.Kind, b.Const(value.KindString)), b.Decline)
	b.Answer(s.Kind, s.Payload)
}

// pyMaxScan bounds the bytes a string kernel reads; a longer string declines.
const pyMaxScan = 4096

// pyASCIILen is the length of flat string ref s when every byte is ASCII (its code points are its
// bytes); any other declines.
func pyASCIILen(b *kbuild.B, s kbuild.V) kbuild.V {
	n := b.Load32(s, cellBody)
	st := b.And(b.Load16(s, strAux), b.Const(uint64(value.StrAsciiMask)))
	b.If(b.Eq(st, b.Const(uint64(value.StrAsciiNo))), b.Decline)
	b.If(b.Ne(st, b.Const(uint64(value.StrAsciiYes))), func() {
		b.If(b.GtU(n, b.Const(pyMaxScan)), b.Decline)
		p := b.Var(s)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GtU(b.Add(p.Get(), b.Const(8)), b.Add(s, n)), l.Break)
			b.If(b.NonZero(b.And(b.Load64(p.Get(), strBytes), b.Const(0x8080808080808080))), b.Decline)
			p.Set(b.Add(p.Get(), b.Const(8)))
		})
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(p.Get(), b.Add(s, n)), l.Break)
			b.If(b.GeU(b.Load8(p.Get(), strBytes), b.Const(0x80)), b.Decline)
			p.Set(b.Add(p.Get(), b.Const(1)))
		})
	})
	return n
}

// pyLen is len(x) of a tuple, a list, a set, a frozenset, a dict whose entries are a table, bytes, an
// ASCII str and an instance of a str subclass whose len plan says its class keeps str's __len__;
// anything else declines (__len__, other storage, code points to count).
func pyLen(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	ansInt := func(n kbuild.V) { b.AnswerKind(model.KInt, n) }
	b.If(b.Eq(x.Kind, b.Const(model.KTuple)), func() { ansInt(b.Load32(x.Payload, pyElemLen)) })
	b.If(b.Eq(x.Kind, b.Const(model.KList)), func() {
		e := b.Load32(x.Payload, objCell)
		b.If(b.Zero(e), b.Decline)
		ansInt(b.Load32(e, pyElemLen))
	})
	b.If(b.Or2(b.Eq(x.Kind, b.Const(model.KSet)), b.Eq(x.Kind, b.Const(model.KFrozenSet))), func() {
		t := b.Load32(x.Payload, objCell)
		b.If(b.Zero(t), b.Decline)
		ansInt(b.Load32(t, cellBody+value.PTUsedOff))
	})
	b.If(b.Eq(x.Kind, b.Const(model.KDict)), func() {
		t := b.Load32(x.Payload, objCell)
		b.If(b.Zero(t), b.Decline)
		b.If(b.Ne(b.Load8(t, 0), b.Const(uint64(value.TagMapTable))), b.Decline)
		ansInt(b.Load32(t, cellBody+value.HTSizeOff))
	})
	b.If(b.Eq(x.Kind, b.Const(value.KindString)), func() { ansInt(pyASCIILen(b, flatString(b, x.Payload))) })
	b.If(b.Eq(x.Kind, b.Const(model.KBytes)), func() { ansInt(b.Load32(b.And(x.Payload, b.Const(0xffffffff)), cellBody)) })
	b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() {
		cell := b.And(x.Payload, b.Const(0xffffffff))
		b.If(b.Ne(b.Load64(cell, pyInstBase), b.Const(value.KindString)), b.Decline)
		b.If(b.Ne(b.Load64(cell, pyInstClass), b.Const(model.KClass)), b.Decline)
		cls := b.Load32(cell, pyInstClass+8)
		ver := b.Load32(cls, pyClsVersion)
		b.If(b.Zero(ver), b.Decline)
		key := b.Or(b.Or(b.Shl(x.Kind, 40), b.Or(b.Const(model.KClass<<32), cls)), b.Const(PyPlanLen))
		e := pyPlanEntry(b, key, b.Const(PyPlanFlagName), ver)
		b.If(b.Ne(b.Load64(e, PyPlanResultOff), b.Const(PyPlanAbsent)), b.Decline)
		ansInt(pyASCIILen(b, flatString(b, b.And(b.Load64(cell, pyInstBase+8), b.Const(0xffffffff)))))
	})
	b.Decline()
}
