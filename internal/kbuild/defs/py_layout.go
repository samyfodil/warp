package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The Python layouts the kernels read (docs/56 §7.4, §7.44). py/runtime's TestKernelLayout checks
// them against the runtime's own.
const (
	// PyClsMetaField and PyClsMROField are a class cell's leading private entries holding its
	// metaclass (unset for type) and its MRO (a tuple from the class down to object).
	PyClsMetaField = 0
	PyClsMROField  = 5

	pyInstClass = cellBody + value.PyInstClassOff
	pyInstBase  = cellBody + value.PyInstBaseOff
	pyClsMeta   = cellBody + value.ObjEntriesOff + PyClsMetaField*value.PropEntrySize + value.PropValueOff
	pyClsMRO    = cellBody + value.ObjEntriesOff + PyClsMROField*value.PropEntrySize + value.PropValueOff
	pyElemLen   = cellBody + value.ElemLengthOff
	pyElemSlots = cellBody + value.ElemSlotsOff

	// PyKernelEmptyBytesOff is how far before the builtin kernel table's entries the word holding the
	// empty bytes object's ref is.
	PyKernelEmptyBytesOff = 32
	// PyKernelObjectPlanOff is how far before them the word holding object()'s plan (mem.PyCtor*,
	// of kind PyCtorKindBare) is.
	PyKernelObjectPlanOff = 40
	// PyKernelIdentOff is how far before them the running thread's ident is.
	PyKernelIdentOff = 48
	// PyKernelTypeBasesOff is how far before them the word holding the builtin types' bases' cell is:
	// the types' count, then each type's base id by id, PyTypeBaseNone for object's and PyTypeBaseAsk
	// for a type whose bases one id cannot say.
	PyKernelTypeBasesOff = 56
	PyTypeBaseNone       = 1<<32 - 1
	PyTypeBaseAsk        = 1<<32 - 2
	// PyKernelHashK0Off and PyKernelHashK1Off are how far before them str hashing's SipHash keys are.
	PyKernelHashK0Off = 64
	PyKernelHashK1Off = 72
	// PyKernelIOKeyOff is how far before them the property key of an IO object's private state is.
	PyKernelIOKeyOff = 80

	// pyMaxMRO and pyMaxTuple bound the kernels' walks; a longer one declines.
	pyMaxMRO   = 64
	pyMaxTuple = 16
)

// The builtin type ids (py/runtime's ty* constants) the kernels name.
const (
	PyTyObject    = 0
	PyTyType      = 1
	PyTyNone      = 2
	PyTyBool      = 3
	PyTyInt       = 4
	PyTyFloat     = 5
	PyTyStr       = 6
	PyTyList      = 7
	PyTyTuple     = 8
	PyTyDict      = 9
	PyTySet       = 10
	PyTyFunction  = 12
	PyTyFrozenset = 21
	PyTyBytes     = 22
	// PyTyFixed bounds the ids fixed at build time; every one below it but bool's and
	// BaseException's derives from object alone, so a value of one is an instance of a builtin type
	// only of its own and object.
	PyTyFixed         = 36
	PyTyBaseException = PyTyFixed - 1
)

// PyKindTypes are the kinds whose values' type is fixed by the kind: a value of one is a builtin
// type's own value, never an instance of a subclass, and its __class__ cannot be assigned.
var PyKindTypes = []struct {
	Kind uint64
	Type int
}{
	{model.KNone, PyTyNone}, {model.KBool, PyTyBool}, {model.KInt, PyTyInt}, {value.KindBigInt, PyTyInt},
	{model.KFloat, PyTyFloat}, {value.KindString, PyTyStr}, {model.KList, PyTyList},
	{model.KTuple, PyTyTuple}, {model.KDict, PyTyDict}, {model.KSet, PyTySet},
	{model.KFrozenSet, PyTyFrozenset}, {model.KBytes, PyTyBytes}, {model.KType, PyTyType},
	{value.KindFunction, PyTyFunction},
}

// pyKey is a class value's identity in one word, its kind above its payload: a builtin type's id
// and a class's ref are both below 2^32.
func pyKey(b *kbuild.B, kind, payload kbuild.V) kbuild.V { return b.Or(b.Shl(kind, 32), payload) }

func pyTypeKey(id int) uint64 { return model.KType<<32 | uint64(id) }

// pyClassOf is type(x)'s key: an instance's or an exception's class, a class's metaclass, or the
// builtin type of a kind in PyKindTypes. Any other kind declines.
func pyClassOf(b *kbuild.B, x kbuild.Pair) kbuild.V {
	k := b.Var(b.Const(0))
	b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KObj)), b.Eq(x.Kind, b.Const(model.KExc))), func() {
		k.Set(pyKey(b, b.Load64(x.Payload, pyInstClass), b.Load64(x.Payload, pyInstClass+8)))
	}, func() {
		b.IfElse(b.Eq(x.Kind, b.Const(model.KClass)), func() {
			b.IfElse(b.Eq(b.Load64(x.Payload, pyClsMeta), b.Const(model.KClass)), func() {
				k.Set(b.Or(b.Const(model.KClass<<32), b.Load64(x.Payload, pyClsMeta+8)))
			}, func() {
				k.Set(b.Const(pyTypeKey(PyTyType)))
			})
		}, func() {
			k.Set(pyKindType(b, x.Kind))
		})
	})
	return k.Get()
}

// pyKindType is the type key of a value of kind kind in PyKindTypes; any other declines.
func pyKindType(b *kbuild.B, kind kbuild.V) kbuild.V {
	k := b.Var(b.Const(0))
	done := b.Label()
	for _, e := range PyKindTypes {
		hit, next := b.Label(), b.Label()
		b.Branch(b.Eq(kind, b.Const(e.Kind)), hit, next)
		b.Bind(hit)
		k.Set(b.Const(pyTypeKey(e.Type)))
		b.Jump(done)
		b.Bind(next)
	}
	b.Decline()
	b.Bind(done)
	return k.Get()
}

// pyMROOf is the MRO tuple's ref of class key k, 0 when k is a builtin type's. A class whose MRO is
// not yet a tuple declines.
func pyMROOf(b *kbuild.B, k kbuild.V) kbuild.V {
	mro := b.Var(b.Const(0))
	b.If(b.Eq(b.ShrU(k, 32), b.Const(model.KClass)), func() {
		ref := b.And(k, b.Const(0xffffffff))
		b.If(b.Ne(b.Load64(ref, pyClsMRO), b.Const(model.KTuple)), b.Decline)
		mro.Set(b.Load64(ref, pyClsMRO+8))
	})
	return mro.Get()
}

// pyTupleHas runs found when tuple t holds the class whose key is c, compared by identity; it
// declines past pyMaxMRO entries.
func pyTupleHas(b *kbuild.B, t, c kbuild.V, found func()) {
	n := b.Load32(t, pyElemLen)
	b.If(b.GtU(n, b.Const(pyMaxMRO)), b.Decline)
	end := b.Add(t, b.Shl(n, 4))
	p := b.Var(t)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), end), l.Break)
		e := p.Get()
		b.If(b.Eq(pyKey(b, b.Load64(e, pyElemSlots), b.Load64(e, pyElemSlots+8)), c), found)
		p.Set(b.Add(e, b.Const(value.ElemSlotSize)))
	})
}

// pyPlainClass declines unless class value c (kind, payload) is a builtin type or a class whose
// metaclass is type: its __instancecheck__ and __subclasscheck__ are type's, which run no Python.
// Any other kind declines too.
func pyPlainClass(b *kbuild.B, c kbuild.Pair) {
	b.IfElse(b.Eq(c.Kind, b.Const(model.KClass)), func() {
		b.If(b.Eq(b.Load64(c.Payload, pyClsMeta), b.Const(model.KClass)), b.Decline)
	}, func() {
		b.If(b.Ne(c.Kind, b.Const(model.KType)), b.Decline)
	})
}
