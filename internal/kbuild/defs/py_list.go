package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PyListAppend", Py: []kbuild.Binding{{Holder: "list", Name: "append"}}, Core: true, Build: pyListAppend}, 0, model.KList))
	kbuild.Register(kbuild.Def{Name: "PyListCopy", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "copy"}}, Build: pyListCopy})
	kbuild.Register(mutating(kbuild.Def{Name: "PyListPop", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "pop"}}, Build: pyListPop}, 0, model.KList))
	kbuild.Register(mutating(kbuild.Def{Name: "PyListClear", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "clear"}}, Build: pyListClear}, 0, model.KList))
	kbuild.Register(mutating(kbuild.Def{Name: "PyListExtend", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "extend"}}, Build: pyListExtend}, 0, model.KList))
	kbuild.Register(mutating(kbuild.Def{Name: "PyListReverse", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "reverse"}}, Build: pyListReverse}, 0, model.KList))
	kbuild.Register(mutating(kbuild.Def{Name: "PyListInsert", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "insert"}}, Build: pyListInsert}, 0, model.KList))
	for _, v := range []struct {
		kernel, name string
		mode         uint64
	}{{"PyDictKeys", "keys", pyViewKeys}, {"PyDictValues", "values", pyViewValues}, {"PyDictItems", "items", pyViewItems}} {
		kbuild.Register(kbuild.Def{Name: v.kernel, Py: []kbuild.Binding{{Holder: "dict", Name: v.name}},
			Build: func(b *kbuild.B) { pyDictView(b, v.mode) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyIter", Py: []kbuild.Binding{{Holder: "builtins", Name: "iter"}}, Build: pyIter})
}

// A dict view is a record (py/runtime newRecord): an elements cell of the variant, the dict and the
// view's mode, as py/runtime's viewKeys, viewValues and viewItems.
const (
	pyViewKeys   = 0
	pyViewValues = 1
	pyViewItems  = 2
	// pyListMinCap is the least capacity py/runtime newList gives a list.
	pyListMinCap = 4
	// pyElemsMaxSlots is the most slots an elements cell's u32 size holds.
	pyElemsMaxSlots = (1<<32 - 1 - pyElemsFixed) / value.ElemSlotSize
)

// pyListCap is the capacity py/runtime newList gives a list of n items.
func pyListCap(b *kbuild.B, n kbuild.V) kbuild.V {
	c := b.Var(n)
	b.If(b.LtU(n, b.Const(pyListMinCap)), func() { c.Set(b.Const(pyListMinCap)) })
	return c.Get()
}

// pyListReserve makes room in exact list obj, of n items in storage store, for need items: storage
// grown as py/runtime listReserve grows it (to twice the capacity, at least to need), into storage
// nothing counts or logs, the old one left to the collector. Storage past what a cell's size holds
// raises MemoryError; nothing may decline after it.
func pyListReserve(b *kbuild.B, obj kbuild.V, store *kbuild.Var, n, need kbuild.V) {
	c := b.Load32(store.Get(), pyElemLen+4)
	b.If(b.GtU(need, c), func() {
		grow := b.Var(c)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(grow.Get(), need), l.Break)
			b.IfElse(b.Zero(grow.Get()), func() { grow.Set(b.Const(1)) }, func() { grow.Set(b.Shl(grow.Get(), 1)) })
		})
		nc := grow.Get()
		b.If(b.GtU(nc, b.Const(pyElemsMaxSlots)), func() { b.Raise("MemoryError", "") })
		total := b.Add(b.Shl(nc, 4), b.Const(pyElemsFixed))
		grown := pyElemsCell(b, pyBlocks(b, total)[0], total, n, nc)
		copyBytes(b, b.Add(grown, b.Const(pyElemSlots)), b.Add(store.Get(), b.Const(pyElemSlots)), b.Shl(n, 4))
		pyHoles(b, b.Add(grown, b.Shl(n, 4)), b.Add(grown, b.Shl(nc, 4)))
		b.Store32(obj, objCell, grown)
		pyLeftBehind(b, store.Get())
		store.Set(grown)
	})
}

// pyHoles writes a hole to every slot from the one at p (an elements cell's address plus the slot's
// offset from the first) to the one at end.
func pyHoles(b *kbuild.B, from, end kbuild.V) {
	p := b.Var(from)
	b.Loop(func(lp *kbuild.Loop) {
		b.If(b.Eq(p.Get(), end), lp.Break)
		b.Store64(p.Get(), pyElemSlots, b.Const(value.KindMissing))
		b.Store64(p.Get(), pyElemSlots+8, b.Const(0))
		p.Set(b.Add(p.Get(), b.Const(value.ElemSlotSize)))
	})
}

// pyListStore is exact list x's object cell and its storage, which it declines without.
func pyListStore(b *kbuild.B, x kbuild.Pair) (kbuild.V, *kbuild.Var) {
	b.If(b.Ne(x.Kind, b.Const(model.KList)), b.Decline)
	obj := b.And(x.Payload, b.Const(0xffffffff))
	store := b.Var(b.Load32(obj, objCell))
	b.If(b.Zero(store.Get()), b.Decline)
	return obj, store
}

// pyListAppend is list.append(x) of an exact list: x counted one more in the slot past the last
// (pyListReserve).
func pyListAppend(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), func() {
		b.Raise("TypeError", "list.append() takes exactly one argument (%d given)", b.Sub(b.Argc(), b.Const(1)))
	})
	obj, store := pyListStore(b, b.Arg(0))
	n := b.Load32(store.Get(), pyElemLen)
	pyListReserve(b, obj, store, n, b.Add(n, b.Const(1)))
	x := b.Arg(1)
	slot := b.Add(store.Get(), b.Shl(n, 4))
	b.Store64(slot, pyElemSlots, x.Kind)
	b.Store64(slot, pyElemSlots+8, x.Payload)
	b.Store32(store.Get(), pyElemLen, b.Add(n, b.Const(1)))
	pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyIndexArg is a small int or bool index argument's value; any other declines (__index__).
func pyIndexArg(b *kbuild.B, x kbuild.Pair) kbuild.V {
	b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool)))), b.Decline)
	return x.Payload
}

// pyListPop is list.pop([i]) of an exact list: the item at i (the last by default, a negative i
// counting from the end), the items past it moved down and a hole left at the end. The list's
// reference passes to the answer, which the caller counts. An empty list and an index out of range
// raise IndexError, as py/runtime popIndex does.
func pyListPop(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.GtU(argc, b.Const(2)), func() {
		b.Raise("TypeError", "pop expected at most 1 argument, got %d", b.Sub(argc, b.Const(1)))
	})
	_, store := pyListStore(b, b.Arg(0))
	i := b.Var(b.ConstI(-1))
	b.If(b.Eq(argc, b.Const(2)), func() { i.Set(pySsize(b, 1)) })
	n := b.Load32(store.Get(), pyElemLen)
	b.If(b.Zero(n), func() { b.Raise("IndexError", "pop from empty list") })
	b.If(b.Lt(i.Get(), b.ConstI(0)), func() { i.Set(b.Add(i.Get(), n)) })
	b.If(b.Or2(b.Lt(i.Get(), b.ConstI(0)), b.Ge(i.Get(), n)), func() { b.Raise("IndexError", "pop index out of range") })
	slot := b.Add(store.Get(), b.Shl(i.Get(), 4))
	k, v := b.Load64(slot, pyElemSlots), b.Load64(slot, pyElemSlots+8)
	last := b.Sub(n, b.Const(1))
	p := b.Var(slot)
	end := b.Add(store.Get(), b.Shl(last, 4))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), end), l.Break)
		b.Store64(p.Get(), pyElemSlots, b.Load64(p.Get(), pyElemSlots+value.ElemSlotSize))
		b.Store64(p.Get(), pyElemSlots+8, b.Load64(p.Get(), pyElemSlots+value.ElemSlotSize+8))
		p.Set(b.Add(p.Get(), b.Const(value.ElemSlotSize)))
	})
	b.Store64(end, pyElemSlots, b.Const(value.KindMissing))
	b.Store64(end, pyElemSlots+8, b.Const(0))
	b.Store32(store.Get(), pyElemLen, last)
	pyDropRef(b, k, b.And(v, b.Const(0xffffffff)))
	b.Answer(k, v)
}

// pyListClear is list.clear() of an exact list: holes in its slots and a length of zero, each item
// let go of (pyReleaseEach) from the last, as py/runtime setListLen and CPython's _list_clear let go
// of them.
func pyListClear(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", "list.clear() takes no arguments (%d given)", b.Sub(b.Argc(), b.Const(1)))
	})
	_, store := pyListStore(b, b.Arg(0))
	n := b.Load32(store.Get(), pyElemLen)
	slots := b.Add(store.Get(), b.Const(pyElemSlots))
	end := b.Add(slots, b.Shl(n, 4))
	p := b.Var(slots)
	pyReleaseEach(b, n, func(visit func(k, q kbuild.V)) {
		p.Set(end)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(p.Get(), slots), l.Break)
			p.Set(b.Sub(p.Get(), b.Const(value.ElemSlotSize)))
			visit(b.Load64(p.Get(), 0), b.Load32(p.Get(), 8))
		})
	})
	p.Set(slots)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), end), l.Break)
		b.Store64(p.Get(), 0, b.Const(value.KindMissing))
		b.Store64(p.Get(), 8, b.Const(0))
		p.Set(b.Add(p.Get(), b.Const(value.ElemSlotSize)))
	})
	b.Store32(store.Get(), pyElemLen, b.Const(0))
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyListExtend is list.extend(iterable) as CPython's list_extend: a list or tuple (the list itself
// included) copied in at once, its items counted one more each; any other iterable taken through
// iter() and next() callbacks (coreout.CallIter, CallNext), each item appended as it comes, so the
// iterable sees the list grow. The iterator is the first operand of every CallNext, which the run
// after finds at mem.HdrCoreCallY.
func pyListExtend(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(2)), func() {
		b.Raise("TypeError", "list.extend() takes exactly one argument (%d given)", b.Sub(argc, b.Const(1)))
	})
	obj, store := pyListStore(b, b.Arg(0))
	none := kbuild.Pair{Kind: b.Const(model.KNone), Payload: b.Const(0)}
	r := b.Resume()
	b.If(b.NonZero(r), func() {
		it := b.Var(b.CallAnswer().Kind)
		itp := b.Var(b.CallAnswer().Payload)
		b.If(b.Eq(r, b.Const(pyExtendNext)), func() {
			x := b.CallAnswer()
			b.If(b.Eq(x.Kind, b.Const(value.KindMissing)), func() { b.AnswerKind(model.KNone, b.Const(0)) })
			n := b.Load32(store.Get(), pyElemLen)
			pyListReserve(b, obj, store, n, b.Add(n, b.Const(1)))
			slot := b.Add(store.Get(), b.Shl(n, 4))
			b.Store64(slot, pyElemSlots, x.Kind)
			b.Store64(slot, pyElemSlots+8, x.Payload)
			b.Store32(store.Get(), pyElemLen, b.Add(n, b.Const(1)))
			pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
			y := b.Load64(b.Const(0), int32(mem.HdrCoreCallY))
			it.Set(y)
			itp.Set(b.Load64(b.Const(0), int32(mem.HdrCoreCallY+8)))
		})
		b.Callback(coreout.CallNext, b.Const(pyExtendNext), b.Const(0), kbuild.Pair{Kind: it.Get(), Payload: itp.Get()}, none)
	})
	xs := b.Arg(1)
	src, k := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(xs.Kind, b.Const(model.KTuple)), func() {
		t := b.And(xs.Payload, b.Const(0xffffffff))
		src.Set(t)
		k.Set(b.Load32(t, pyElemLen))
	}, func() {
		b.If(b.Ne(xs.Kind, b.Const(model.KList)), func() { b.Callback(coreout.CallIter, b.Const(pyExtendIter), b.Const(0), xs, none) })
		e := b.Load32(b.And(xs.Payload, b.Const(0xffffffff)), objCell)
		src.Set(e)
		k.Set(b.Load32(e, pyElemLen))
	})
	n := b.Load32(store.Get(), pyElemLen)
	pyListReserve(b, obj, store, n, b.Add(n, k.Get()))
	b.If(b.Eq(xs.Kind, b.Const(model.KList)), func() {
		src.Set(b.Load32(b.And(xs.Payload, b.Const(0xffffffff)), objCell))
	})
	to := b.Add(b.Add(store.Get(), b.Shl(n, 4)), b.Const(pyElemSlots))
	copyBytes(b, to, b.Add(src.Get(), b.Const(pyElemSlots)), b.Shl(k.Get(), 4))
	b.Store32(store.Get(), pyElemLen, b.Add(n, k.Get()))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k.Get()), l.Break)
		e := b.Add(to, b.Shl(i.Get(), 4))
		pyIncRef(b, b.Load64(e, 0), b.Load32(e, 8))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(model.KNone, b.Const(0))
}

// The states list.extend resumes at: after iter(), after next().
const (
	pyExtendIter = 1
	pyExtendNext = 2
)

// pyListReverse is list.reverse(): the items swapped end for end in place.
func pyListReverse(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(1)), func() {
		b.Raise("TypeError", "list.reverse() takes no arguments (%d given)", b.Sub(argc, b.Const(1)))
	})
	_, store := pyListStore(b, b.Arg(0))
	n := b.Load32(store.Get(), pyElemLen)
	lo := b.Var(b.Add(store.Get(), b.Const(pyElemSlots)))
	hi := b.Var(b.Add(lo.Get(), b.Shl(n, 4)))
	b.Loop(func(l *kbuild.Loop) {
		hi.Set(b.Sub(hi.Get(), b.Const(value.ElemSlotSize)))
		b.If(b.GeU(lo.Get(), hi.Get()), l.Break)
		for _, off := range []int32{0, 8} {
			a, c := b.Load64(lo.Get(), off), b.Load64(hi.Get(), off)
			b.Store64(lo.Get(), off, c)
			b.Store64(hi.Get(), off, a)
		}
		lo.Set(b.Add(lo.Get(), b.Const(value.ElemSlotSize)))
	})
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyListInsert is list.insert(i, x) of an exact list: x counted one more at i, clamped to the list
// as a slice bound (a negative i counting from the end), the items from i moved up
// (pyListReserve).
func pyListInsert(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(3)), func() {
		b.Raise("TypeError", "insert expected 2 arguments, got %d", b.Sub(b.Argc(), b.Const(1)))
	})
	obj, store := pyListStore(b, b.Arg(0))
	at := pySsize(b, 1)
	n := b.Load32(store.Get(), pyElemLen)
	i := b.Var(at)
	b.If(b.Lt(at, b.ConstI(0)), func() {
		i.Set(b.Add(at, n))
		b.If(b.Lt(i.Get(), b.ConstI(0)), func() { i.Set(b.Const(0)) })
	})
	b.If(b.Gt(i.Get(), n), func() { i.Set(n) })
	pyListReserve(b, obj, store, n, b.Add(n, b.Const(1)))
	slot := b.Add(store.Get(), b.Shl(i.Get(), 4))
	p := b.Var(b.Add(store.Get(), b.Shl(n, 4)))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), slot), l.Break)
		b.Store64(p.Get(), pyElemSlots, b.Load64(p.Get(), pyElemSlots-value.ElemSlotSize))
		b.Store64(p.Get(), pyElemSlots+8, b.Load64(p.Get(), pyElemSlots-value.ElemSlotSize+8))
		p.Set(b.Sub(p.Get(), b.Const(value.ElemSlotSize)))
	})
	x := b.Arg(2)
	b.Store64(slot, pyElemSlots, x.Kind)
	b.Store64(slot, pyElemSlots+8, x.Payload)
	b.Store32(store.Get(), pyElemLen, b.Add(n, b.Const(1)))
	pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyListCopy is list.copy() of an exact list: a fresh list of its items, each counted one more.
func pyListCopy(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), func() {
		b.Raise("TypeError", "list.copy() takes no arguments (%d given)", b.Sub(b.Argc(), b.Const(1)))
	})
	l := b.Arg(0)
	b.If(b.Ne(l.Kind, b.Const(model.KList)), b.Decline)
	src := b.Load32(b.And(l.Payload, b.Const(0xffffffff)), objCell)
	b.If(b.Zero(src), b.Decline)
	n := b.Load32(src, pyElemLen)
	obj := pyNewList(b, n, pyListCap(b, n))
	slots, _ := pyListSlots(b, obj)
	from := b.Add(b.Load32(b.And(b.Arg(0).Payload, b.Const(0xffffffff)), objCell), b.Const(pyElemSlots))
	copyBytes(b, slots, from, b.Shl(n, 4))
	i := b.Var(b.Const(0))
	b.Loop(func(lp *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), lp.Break)
		e := b.Add(slots, b.Shl(i.Get(), 4))
		pyIncRef(b, b.Load64(e, 0), b.Load32(e, 8))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(model.KList, obj)
}

// pyIter is iter(x) of an exact list, tuple or str: a sequence iterator record (py/runtime newIter)
// of the sequence and position zero; of an exact dict or a view of one, py/runtime dictIter's record:
// the dict or view, position zero, then the dict's size twice (the size it began at, the items left);
// of an instance whose class's iter plan says it iterates its list, tuple or str base, the base's
// sequence iterator record owned by the instance (py/runtime ownedIter): the instance its last field.
func pyIter(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	x := b.Arg(0)
	b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() {
		clsKind := b.Load64(x.Payload, pyInstClass)
		cls := b.Load32(x.Payload, pyInstClass+8)
		b.If(b.Ne(clsKind, b.Const(model.KClass)), b.Decline)
		ver := b.Load32(cls, pyClsVersion)
		b.If(b.Zero(ver), b.Decline)
		key := b.Or(b.Or(b.Shl(x.Kind, 40), b.Or(b.Shl(clsKind, 32), cls)), b.Const(PyPlanIter))
		e := pyPlanEntry(b, key, b.Const(PyPlanFlagName), ver)
		b.If(b.Ne(b.Load64(e, PyPlanResultOff), b.Const(PyPlanAbsent)), b.Decline)
		base := kbuild.Pair{Kind: b.Load64(x.Payload, pyInstBase), Payload: b.Load64(x.Payload, pyInstBase+8)}
		b.If(b.NotC(kindIn(b, base.Kind, []uint64{model.KList, model.KTuple, value.KindString})), b.Decline)
		v := pyNewTuple(b, b.Const(4))
		for i, w := range []kbuild.Pair{{Kind: b.Const(model.KInt), Payload: b.Const(uint64(model.RecIter))}, base, {Kind: b.Const(model.KInt), Payload: b.Const(0)}, x} {
			b.Store64(v, pySlot(int32(i)), w.Kind)
			b.Store64(v, pySlot(int32(i))+8, w.Payload)
		}
		pyIncRef(b, base.Kind, b.And(base.Payload, b.Const(0xffffffff)))
		pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
		b.AnswerKind(model.KIter, v)
	})
	b.If(kindIn(b, x.Kind, []uint64{model.KDict, model.KDictView}), func() {
		d := b.Var(x.Payload)
		b.If(b.Eq(x.Kind, b.Const(model.KDictView)), func() {
			view := b.And(x.Payload, b.Const(0xffffffff))
			b.If(b.Ne(b.Load32(view, pyElemLen), b.Const(3)), b.Decline)
			b.If(b.Ne(b.Load64(view, pySlot(1)), b.Const(model.KDict)), b.Decline)
			d.Set(b.Load64(view, pySlot(1)+8))
		})
		t := pyDictTable(b, kbuild.Pair{Kind: b.Const(model.KDict), Payload: d.Get()})
		n := b.Load32(t, cellBody+value.HTSizeOff)
		v := pyNewTuple(b, b.Const(5))
		for i, w := range []kbuild.Pair{
			{Kind: b.Const(model.KInt), Payload: b.Const(uint64(model.RecIter))}, x,
			{Kind: b.Const(model.KInt), Payload: b.Const(0)}, {Kind: b.Const(model.KInt), Payload: n}, {Kind: b.Const(model.KInt), Payload: n},
		} {
			b.Store64(v, pySlot(int32(i)), w.Kind)
			b.Store64(v, pySlot(int32(i))+8, w.Payload)
		}
		pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
		b.AnswerKind(model.KIter, v)
	})
	b.If(kindIn(b, x.Kind, []uint64{model.KList, model.KTuple, value.KindString}), func() {
		v := pyNewTuple(b, b.Const(3))
		b.Store64(v, pyElemSlots, b.Const(model.KInt))
		b.Store64(v, pyElemSlots+8, b.Const(uint64(model.RecIter)))
		b.Store64(v, pyElemSlots+16, x.Kind)
		b.Store64(v, pyElemSlots+24, x.Payload)
		b.Store64(v, pyElemSlots+32, b.Const(model.KInt))
		b.Store64(v, pyElemSlots+40, b.Const(0))
		pyIncRef(b, x.Kind, b.And(x.Payload, b.Const(0xffffffff)))
		b.AnswerKind(model.KIter, v)
	})
	b.Decline()
}

// pyDictView is dict.keys(), values() or items() of an exact dict: a fresh view record of mode, the
// dict counted one more.
func pyDictView(b *kbuild.B, mode uint64) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	d := b.Arg(0)
	b.If(b.Ne(d.Kind, b.Const(model.KDict)), b.Decline)
	v := pyNewTuple(b, b.Const(3))
	b.Store64(v, pyElemSlots, b.Const(model.KInt))
	b.Store64(v, pyElemSlots+8, b.Const(uint64(model.RecDictView)))
	b.Store64(v, pyElemSlots+16, b.Const(model.KDict))
	b.Store64(v, pyElemSlots+24, b.Arg(0).Payload)
	b.Store64(v, pyElemSlots+32, b.Const(model.KInt))
	b.Store64(v, pyElemSlots+40, b.Const(mode))
	pyIncRef(b, b.Const(model.KDict), b.And(b.Arg(0).Payload, b.Const(0xffffffff)))
	b.AnswerKind(model.KDictView, v)
}
