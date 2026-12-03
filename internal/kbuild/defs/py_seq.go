package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	for _, s := range []struct {
		holder string
		tuple  bool
	}{{"list", false}, {"tuple", true}} {
		name := "PyList"
		if s.tuple {
			name = "PyTuple"
		}
		kbuild.Register(kbuild.Def{Name: name + "Index", Core: true, Py: []kbuild.Binding{{Holder: s.holder, Name: "index"}},
			Build: func(b *kbuild.B) { pySeqIndex(b, s.tuple) }})
		kbuild.Register(kbuild.Def{Name: name + "Count", Core: true, Py: []kbuild.Binding{{Holder: s.holder, Name: "count"}},
			Build: func(b *kbuild.B) { pySeqCount(b, s.tuple) }})
	}
	kbuild.Register(mutating(kbuild.Def{Name: "PyListRemove", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "remove"}}, Build: pyListRemove}, 0, model.KList))
}

// pySeqItems is the elements cell of list or tuple x (an exact one: any other declines).
func pySeqItems(b *kbuild.B, x kbuild.Pair, tuple bool) kbuild.V {
	if tuple {
		b.If(b.Ne(x.Kind, b.Const(model.KTuple)), b.Decline)
		return b.And(x.Payload, b.Const(0xffffffff))
	}
	_, store := pyListStore(b, x)
	return store.Get()
}

// pySliceIndex is argument i as a slice bound (_PyEval_SliceIndexNotNone): an int's or a bool's
// value, a big int's clipped to an int64, anything else asked of the caller (CoerceSliceIndex).
func pySliceIndex(b *kbuild.B, i int) kbuild.V {
	x := b.Arg(i)
	out := b.Var(x.Payload)
	b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool)))), func() {
		b.IfElse(b.Eq(x.Kind, b.Const(value.KindBigInt)), func() {
			c := b.And(x.Payload, b.Const(0xffffffff))
			b.IfElse(b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))),
				func() { out.Set(b.ConstI(math.MinInt64)) }, func() { out.Set(b.ConstI(math.MaxInt64)) })
		}, func() { b.Coerce(i, coreout.CoerceSliceIndex) })
	})
	return out.Get()
}

// pyBound is slice bound i of a sequence of n items as list.index takes it: a negative one counts
// from the end, and one still negative is 0.
func pyBound(b *kbuild.B, i, n kbuild.V) kbuild.V {
	v := b.Var(i)
	b.If(b.Lt(i, b.ConstI(0)), func() {
		v.Set(b.Add(i, n))
		b.If(b.Lt(v.Get(), b.ConstI(0)), func() { v.Set(b.ConstI(0)) })
	})
	return v.Get()
}

// pyEqKnown is x == y when it is known without Python code (PyObject_RichCompareBool): the same
// value (a float's is not the same object), two ints or bools, two floats of no NaN, two flat strs, an exact int, str or
// None and one of another of those kinds. known is 1 then, and eq the answer.
func pyEqKnown(b *kbuild.B, x, y kbuild.Pair) (known, eq kbuild.V) {
	kn, e := b.Var(b.Const(0)), b.Var(b.Const(0))
	intLike := func(k kbuild.V) kbuild.C {
		return b.Or2(b.Eq(k, b.Const(model.KInt)), b.Eq(k, b.Const(model.KBool)))
	}
	b.IfElse(b.And2(b.Eq(x.Kind, y.Kind), b.Eq(x.Payload, y.Payload), b.Ne(x.Kind, b.Const(model.KFloat))), func() {
		kn.Set(b.Const(1))
		e.Set(b.Const(1))
	}, func() {
		b.IfElse(b.And2(intLike(x.Kind), intLike(y.Kind)), func() {
			kn.Set(b.Const(1))
			b.If(b.Eq(x.Payload, y.Payload), func() { e.Set(b.Const(1)) })
		}, func() {
			b.If(b.And2(b.Eq(x.Kind, b.Const(model.KFloat)), b.Eq(y.Kind, b.Const(model.KFloat))), func() {
				nan := func(p kbuild.V) kbuild.C { return b.GtU(b.Shl(p, 1), b.Const(0xFFE0000000000000)) }
				b.If(b.NotC(b.Or2(nan(x.Payload), nan(y.Payload))), func() {
					kn.Set(b.Const(1))
					b.If(b.Or2(b.Eq(x.Payload, y.Payload), b.And2(b.Zero(b.Shl(x.Payload, 1)), b.Zero(b.Shl(y.Payload, 1)))), func() { e.Set(b.Const(1)) })
				})
			})
			plain := func(k kbuild.V) kbuild.C {
				return b.Or2(intLike(k), b.Eq(k, b.Const(value.KindString)), b.Eq(k, b.Const(model.KNone)))
			}
			b.If(b.And2(plain(x.Kind), plain(y.Kind), b.Ne(x.Kind, y.Kind)), func() { kn.Set(b.Const(1)) })
			b.If(b.And2(b.Eq(x.Kind, b.Const(value.KindString)), b.Eq(y.Kind, b.Const(value.KindString))), func() {
				p, q := b.And(x.Payload, b.Const(0xffffffff)), b.And(y.Payload, b.Const(0xffffffff))
				flat := func(s kbuild.V) kbuild.C {
					return b.NotC(b.And2(b.Eq(b.Load8(s, 0), b.Const(uint64(value.TagConsString))), b.NonZero(b.Load32(s, consRight))))
				}
				b.If(b.And2(flat(p), flat(q)), func() {
					fp, fq := flatString(b, p), flatString(b, q)
					kn.Set(b.Const(1))
					n := b.Load32(fp, cellBody)
					b.If(b.Eq(n, b.Load32(fq, cellBody)), func() {
						b.If(bytesEq(b, pyStrBytes(b, fp), pyStrBytes(b, fq), n), func() { e.Set(b.Const(1)) })
					})
				})
			})
		})
	})
	return kn.Get(), e.Get()
}

// pySeqScan runs over the items of list or tuple Arg(0) from i to stop, comparing each with Arg(1)
// as PyObject_RichCompareBool(item, x, Py_EQ) does: an answer known without Python code (pyEqKnown)
// or a callback (coreout.CallEq) the run after resumes from, with the item's index plus one as its
// state and aux kept. match runs for an item equal to x; it ends the path or the loop goes on. The
// list's length is read after every resume, as CPython reads it on every round.
func pySeqScan(b *kbuild.B, tuple bool, i, aux *kbuild.Var, stop kbuild.V, match func(i kbuild.V, l *kbuild.Loop)) {
	items := pySeqItems(b, b.Arg(0), tuple)
	x := b.Arg(1)
	n := b.Load32(items, pyElemLen)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Or2(b.Ge(i.Get(), stop), b.Ge(i.Get(), n)), l.Break)
		slot := b.Add(items, b.Shl(i.Get(), 4))
		item := kbuild.Pair{Kind: b.Load64(slot, pyElemSlots), Payload: b.Load64(slot, pyElemSlots+8)}
		known, eq := pyEqKnown(b, item, x)
		b.If(b.Zero(known), func() { b.Callback(coreout.CallEq, b.Add(i.Get(), b.Const(1)), aux.Get(), item, x) })
		b.If(b.NonZero(eq), func() { match(i.Get(), l) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

// pyResumed is whether the run resumes after a CallEq of pySeqScan, and the item's index then.
func pyResumed(b *kbuild.B) (kbuild.C, kbuild.V, kbuild.C) {
	r := b.Resume()
	return b.NonZero(r), b.Sub(r, b.Const(1)), b.NonZero(b.CallAnswer().Payload)
}

// pySeqIndex is list.index(x[, start[, stop]]) and tuple.index's: the first index from start to stop
// (pyBound of the length when called) whose item equals x, or ValueError.
func pySeqIndex(b *kbuild.B, tuple bool) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.LtU(argc, b.Const(2)), func() {
		b.Raise("TypeError", "index expected at least 1 argument, got %d", b.Sub(argc, b.Const(1)))
	})
	b.If(b.GtU(argc, b.Const(4)), func() {
		b.Raise("TypeError", "index expected at most 3 arguments, got %d", b.Sub(argc, b.Const(1)))
	})
	start, stop := b.Var(b.Const(0)), b.Var(b.ConstI(math.MaxInt64))
	b.If(b.GeU(argc, b.Const(3)), func() { start.Set(pySliceIndex(b, 2)) })
	b.If(b.GeU(argc, b.Const(4)), func() { stop.Set(pySliceIndex(b, 3)) })
	i := b.Var(b.Const(0))
	resumed, at, matched := pyResumed(b)
	b.IfElse(resumed, func() {
		b.If(matched, func() { b.AnswerKind(model.KInt, at) })
		i.Set(b.Add(at, b.Const(1)))
		stop.Set(b.ResumeAux())
	}, func() {
		n := b.Load32(pySeqItems(b, b.Arg(0), tuple), pyElemLen)
		i.Set(pyBound(b, start.Get(), n))
		stop.Set(pyBound(b, stop.Get(), n))
	})
	pySeqScan(b, tuple, i, stop, stop.Get(), func(i kbuild.V, l *kbuild.Loop) { b.AnswerKind(model.KInt, i) })
	if tuple {
		b.Raise("ValueError", "tuple.index(x): x not in tuple")
	} else {
		b.Raise("ValueError", "%r is not in list", b.Const(1))
	}
}

// pySeqCount is list.count(x) and tuple.count's: the items equal to x, counted in the aux word across
// callbacks.
func pySeqCount(b *kbuild.B, tuple bool) {
	holder := "list"
	if tuple {
		holder = "tuple"
	}
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(2)), func() {
		b.Raise("TypeError", holder+".count() takes exactly one argument (%d given)", b.Sub(argc, b.Const(1)))
	})
	i, count := b.Var(b.Const(0)), b.Var(b.Const(0))
	resumed, at, matched := pyResumed(b)
	b.If(resumed, func() {
		count.Set(b.ResumeAux())
		b.If(matched, func() { count.Set(b.Add(count.Get(), b.Const(1))) })
		i.Set(b.Add(at, b.Const(1)))
	})
	pySeqScan(b, tuple, i, count, b.ConstI(math.MaxInt64), func(kbuild.V, *kbuild.Loop) {
		count.Set(b.Add(count.Get(), b.Const(1)))
	})
	b.AnswerKind(model.KInt, count.Get())
}

// pyListRemove is list.remove(x): the first item equal to x let go of (pyReleaseEach) and the items
// past it moved down, or ValueError. An __eq__ that shortened the list past the item it matched
// leaves nothing to delete (CPython's list_ass_slice clips).
func pyListRemove(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.Ne(argc, b.Const(2)), func() {
		b.Raise("TypeError", "list.remove() takes exactly one argument (%d given)", b.Sub(argc, b.Const(1)))
	})
	i, found := b.Var(b.Const(0)), b.Var(b.ConstI(-1))
	resumed, at, matched := pyResumed(b)
	b.If(resumed, func() {
		b.IfElse(matched, func() { found.Set(at) }, func() { i.Set(b.Add(at, b.Const(1))) })
	})
	b.If(b.Lt(found.Get(), b.ConstI(0)), func() {
		pySeqScan(b, false, i, i, b.ConstI(math.MaxInt64), func(at kbuild.V, l *kbuild.Loop) {
			found.Set(at)
			l.Break()
		})
	})
	b.If(b.Lt(found.Get(), b.ConstI(0)), func() { b.Raise("ValueError", "list.remove(x): x not in list") })
	_, store := pyListStore(b, b.Arg(0))
	n := b.Load32(store.Get(), pyElemLen)
	b.If(b.GeU(found.Get(), n), func() { b.AnswerKind(model.KNone, b.Const(0)) })
	slot := b.Add(store.Get(), b.Shl(found.Get(), 4))
	k, v := b.Load64(slot, pyElemSlots), b.Load64(slot, pyElemSlots+8)
	pyReleaseEach(b, b.Const(1), func(visit func(k, p kbuild.V)) { visit(k, b.And(v, b.Const(0xffffffff))) })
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
	b.AnswerKind(model.KNone, b.Const(0))
}
