package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PyListSort", Core: true, Py: []kbuild.Binding{{Holder: "list", Name: "sort"}},
		Build: func(b *kbuild.B) { pySort(b, false, false) }}, 0, model.KList))
	kbuild.Register(mutating(kbuild.Def{Name: "PyListSortKw", Build: func(b *kbuild.B) { pySort(b, false, true) }}, 0, model.KList))
	kbuild.Register(kbuild.Def{Name: "PySorted", Core: true, Py: []kbuild.Binding{{Holder: "builtins", Name: "sorted"}},
		Build: func(b *kbuild.B) { pySort(b, true, false) }})
	kbuild.Register(kbuild.Def{Name: "PySortedKw", Build: func(b *kbuild.B) { pySort(b, true, true) }})
}

// The sort keeps its work in the slots of a scratch list the caller makes (coreout.CallSortBegin):
// ControlSlots words of progress, then the values and keys, each twice, one array to merge from and
// one to merge into.
const (
	pySortCtrl  = 16
	pySortN     = 0
	pySortPar   = 1
	pySortKeyAt = 2
	pySortWidth = 3
	pySortLo    = 4
	pySortMid   = 5
	pySortHi    = 6
	pySortI     = 7
	pySortJ     = 8
	pySortK     = 9
	pySortStart = 10
)

// The phases a sort resumes in, the low byte of its state; the scratch list's object cell is the rest.
const (
	pySortBegun    = 1
	pySortKeyed    = 2
	pySortCompared = 3
	pySortEnded    = 4
)

// pySort is list.sort() and sorted(x), with key and reverse (the Kw kernels: arguments x, key, reverse
// with key None for none and reverse a bool; the others take x alone): CallSortBegin takes the items
// into a scratch list, the keys are made one call each (CallCall) in order, a reverse sort reverses
// the arrays, and a stable merge sort, bottom up, merges arrays of 1, 2, 4, ... items: the right
// item goes first when its key is less than the left's (pyLtKnown or CallLt). Every item moves
// out of its slot as it moves, each slot owning its reference. CallSortEnd puts the result where it
// goes. A list of fewer than two items is sorted by what it is (a copy for sorted). What a pass has done is kept in the control slots before every callback.
func pySort(b *kbuild.B, sorted, kw bool) {
	name := "sort() takes no positional arguments"
	argc := b.Argc()
	if kw {
		b.If(b.Ne(argc, b.Const(3)), b.Decline)
	} else {
		if sorted {
			b.If(b.Ne(argc, b.Const(1)), func() { b.Raise("TypeError", "sorted expected 1 argument, got %d", argc) })
		} else {
			b.If(b.Zero(argc), b.Decline)
			b.If(b.Ne(argc, b.Const(1)), func() { b.Raise("TypeError", name) })
		}
	}
	key, rev := kbuild.Pair{Kind: b.Const(model.KNone), Payload: b.Const(0)}, b.Const(0)
	if kw {
		key, rev = b.Arg(1), b.Arg(2).Payload
	}
	hasKey := b.Ne(key.Kind, b.Const(model.KNone))
	state := b.Resume()
	phase := b.And(state, b.Const(0xff))
	flag := b.Const(0)
	if sorted {
		flag = b.Const(1)
	}
	if !kw {
		b.If(b.Zero(state), func() {
			x := b.Arg(0)
			b.If(b.Eq(x.Kind, b.Const(model.KList)), func() {
				_, store := pyListStore(b, x)
				b.If(b.LtU(b.Load32(store.Get(), pyElemLen), b.Const(2)), func() {
					if sorted {
						pyListCopy(b)
					}
					b.AnswerKind(model.KNone, b.Const(0))
				})
			})
		})
	}
	b.If(b.Zero(state), func() {
		b.Callback(coreout.CallSortBegin, b.Const(pySortBegun), b.Const(0), b.Arg(0), kbuild.Pair{Kind: b.Const(model.KInt), Payload: flag})
	})
	scratch := b.Var(b.ShrU(state, 8))
	b.If(b.Eq(phase, b.Const(pySortBegun)), func() { scratch.Set(b.And(b.CallAnswer().Payload, b.Const(0xffffffff))) })
	obj := scratch.Get()
	store := b.Load32(obj, objCell)
	at := func(i kbuild.V) kbuild.V { return b.Add(store, b.Add(b.Shl(i, 4), b.Const(pyElemSlots))) }
	ctrl := func(c uint64) kbuild.V { return b.Load64(store, int32(pyElemSlots+16*c+8)) }
	setCtrl := func(c uint64, v kbuild.V) { b.Store64(store, int32(pyElemSlots+16*c+8), v) }
	pair := func(slot kbuild.V) kbuild.Pair {
		return kbuild.Pair{Kind: b.Load64(slot, 0), Payload: b.Load64(slot, 8)}
	}
	n := ctrl(pySortN)
	state3 := func(ph uint64) kbuild.V { return b.Or(b.Shl(obj, 8), b.Const(ph)) }
	// Slot indexes of the arrays: values and keys, from and into.
	va := b.Const(pySortCtrl)
	ka := b.Add(va, n)
	vb := b.Add(ka, n)
	kb := b.Add(vb, n)

	b.If(b.LtU(phase, b.Const(pySortCompared)), func() {
		b.If(hasKey, func() {
			i := b.Var(b.Const(0))
			b.If(b.Eq(phase, b.Const(pySortKeyed)), func() {
				i.Set(ctrl(pySortKeyAt))
				slot := at(b.Add(ka, i.Get()))
				ans := b.CallAnswer()
				pyIncRef(b, ans.Kind, b.And(ans.Payload, b.Const(0xffffffff)))
				b.Store64(slot, 0, ans.Kind)
				b.Store64(slot, 8, ans.Payload)
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			b.If(b.LtU(i.Get(), n), func() {
				setCtrl(pySortKeyAt, i.Get())
				b.Callback(coreout.CallCall, state3(pySortKeyed), b.Const(0), key, pair(at(b.Add(va, i.Get()))))
			})
		})
		b.If(b.And2(b.NonZero(rev), b.GtU(n, b.Const(1))), func() {
			swaps := func(base kbuild.V) {
				x, y := b.Var(b.Const(0)), b.Var(b.Sub(n, b.Const(1)))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(x.Get(), y.Get()), l.Break)
					px, py := at(b.Add(base, x.Get())), at(b.Add(base, y.Get()))
					xk, xp, yk, yp := b.Load64(px, 0), b.Load64(px, 8), b.Load64(py, 0), b.Load64(py, 8)
					b.Store64(px, 0, yk)
					b.Store64(px, 8, yp)
					b.Store64(py, 0, xk)
					b.Store64(py, 8, xp)
					x.Set(b.Add(x.Get(), b.Const(1)))
					y.Set(b.Sub(y.Get(), b.Const(1)))
				})
			}
			swaps(va)
			b.If(hasKey, func() { swaps(ka) })
		})
	})

	width, lo, mid, hi := b.Var(b.Const(1)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	i, j, k, par, start := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1))
	have := b.Var(b.Const(0))
	b.If(b.Eq(phase, b.Const(pySortCompared)), func() {
		have.Set(b.Const(1))
		width.Set(ctrl(pySortWidth))
		lo.Set(ctrl(pySortLo))
		mid.Set(ctrl(pySortMid))
		hi.Set(ctrl(pySortHi))
		i.Set(ctrl(pySortI))
		j.Set(ctrl(pySortJ))
		k.Set(ctrl(pySortK))
		par.Set(ctrl(pySortPar))
		start.Set(ctrl(pySortStart))
	})
	persist := func() {
		setCtrl(pySortWidth, width.Get())
		setCtrl(pySortLo, lo.Get())
		setCtrl(pySortMid, mid.Get())
		setCtrl(pySortHi, hi.Get())
		setCtrl(pySortI, i.Get())
		setCtrl(pySortJ, j.Get())
		setCtrl(pySortK, k.Get())
		setCtrl(pySortPar, par.Get())
		setCtrl(pySortStart, start.Get())
	}
	b.If(b.Eq(phase, b.Const(pySortEnded)), func() { b.Answer(b.CallAnswer().Kind, b.CallAnswer().Payload) })

	// from and into are the slot of index x of the values (or keys) read and written in this pass.
	index := func(arr0, arr1 kbuild.V, x kbuild.V, into bool) kbuild.V {
		base := b.Var(arr0)
		cond := b.Eq(par.Get(), b.Const(0))
		if into {
			cond = b.Ne(par.Get(), b.Const(0))
		}
		b.IfElse(cond, func() { base.Set(arr0) }, func() { base.Set(arr1) })
		return at(b.Add(base.Get(), x))
	}
	keyArr := func(x kbuild.V, into bool) kbuild.V {
		out := b.Var(b.Const(0))
		b.IfElse(hasKey, func() { out.Set(index(ka, kb, x, into)) }, func() { out.Set(index(va, vb, x, into)) })
		return out.Get()
	}
	move := func(from, to kbuild.V) {
		moveSlot := func(src, dst kbuild.V) {
			b.Store64(dst, 0, b.Load64(src, 0))
			b.Store64(dst, 8, b.Load64(src, 8))
			b.Store64(src, 0, b.Const(value.KindMissing))
			b.Store64(src, 8, b.Const(0))
		}
		moveSlot(index(va, vb, from, false), index(va, vb, to, true))
		b.If(hasKey, func() { moveSlot(index(ka, kb, from, false), index(ka, kb, to, true)) })
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(width.Get(), n), l.Break)
		b.If(b.GeU(lo.Get(), n), func() {
			width.Set(b.Shl(width.Get(), 1))
			lo.Set(b.Const(0))
			par.Set(b.Xor(par.Get(), b.Const(1)))
			start.Set(b.Const(1))
			l.Continue()
		})
		b.If(b.NonZero(start.Get()), func() {
			m, h := b.Var(b.Add(lo.Get(), width.Get())), b.Var(b.Add(lo.Get(), b.Shl(width.Get(), 1)))
			b.If(b.GtU(m.Get(), n), func() { m.Set(n) })
			b.If(b.GtU(h.Get(), n), func() { h.Set(n) })
			mid.Set(m.Get())
			hi.Set(h.Get())
			i.Set(lo.Get())
			j.Set(m.Get())
			k.Set(lo.Get())
			start.Set(b.Const(0))
		})
		inI, inJ := b.LtU(i.Get(), mid.Get()), b.LtU(j.Get(), hi.Get())
		b.If(b.And2(inI, inJ), func() {
			lt := b.Var(b.Const(0))
			b.IfElse(b.NonZero(have.Get()), func() {
				lt.Set(b.CallAnswer().Payload)
				have.Set(b.Const(0))
			}, func() {
				right, left := pair(keyArr(j.Get(), false)), pair(keyArr(i.Get(), false))
				known, less := pyLtKnown(b, right, left)
				b.If(b.Zero(known), func() {
					persist()
					b.Callback(coreout.CallLt, state3(pySortCompared), b.Const(0), right, left)
				})
				lt.Set(less)
			})
			b.IfElse(b.NonZero(lt.Get()), func() {
				move(j.Get(), k.Get())
				j.Set(b.Add(j.Get(), b.Const(1)))
			}, func() {
				move(i.Get(), k.Get())
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			k.Set(b.Add(k.Get(), b.Const(1)))
			l.Continue()
		})
		b.If(inI, func() {
			move(i.Get(), k.Get())
			i.Set(b.Add(i.Get(), b.Const(1)))
			k.Set(b.Add(k.Get(), b.Const(1)))
			l.Continue()
		})
		b.If(inJ, func() {
			move(j.Get(), k.Get())
			j.Set(b.Add(j.Get(), b.Const(1)))
			k.Set(b.Add(k.Get(), b.Const(1)))
			l.Continue()
		})
		lo.Set(hi.Get())
		start.Set(b.Const(1))
	})
	setCtrl(pySortPar, par.Get())
	b.Callback(coreout.CallSortEnd, state3(pySortEnded), b.Const(0), kbuild.Pair{Kind: b.Const(model.KList), Payload: obj}, kbuild.Pair{Kind: b.Const(model.KNone), Payload: b.Const(0)})
}

// pyLtKnown is x < y when it is known without Python code: two ints or bools, two floats of no NaN,
// two flat strs (their bytes, UTF-8, order as code points do). known is 1 then, and lt the answer.
func pyLtKnown(b *kbuild.B, x, y kbuild.Pair) (known, lt kbuild.V) {
	kn, l := b.Var(b.Const(0)), b.Var(b.Const(0))
	intLike := func(k kbuild.V) kbuild.C {
		return b.Or2(b.Eq(k, b.Const(model.KInt)), b.Eq(k, b.Const(model.KBool)))
	}
	b.IfElse(b.And2(intLike(x.Kind), intLike(y.Kind)), func() {
		kn.Set(b.Const(1))
		b.If(b.Lt(x.Payload, y.Payload), func() { l.Set(b.Const(1)) })
	}, func() {
		b.If(b.And2(b.Eq(x.Kind, b.Const(model.KFloat)), b.Eq(y.Kind, b.Const(model.KFloat))), func() {
			nan := func(p kbuild.V) kbuild.C { return b.GtU(b.Shl(p, 1), b.Const(0xFFE0000000000000)) }
			b.If(b.NotC(b.Or2(nan(x.Payload), nan(y.Payload))), func() {
				kn.Set(b.Const(1))
				mono := func(p kbuild.V) kbuild.V {
					out := b.Var(b.Or(p, b.Const(1<<63)))
					b.If(b.NonZero(b.And(p, b.Const(1<<63))), func() { out.Set(b.Not(p)) })
					return out.Get()
				}
				b.If(b.NotC(b.And2(b.Zero(b.Shl(x.Payload, 1)), b.Zero(b.Shl(y.Payload, 1)))), func() {
					b.If(b.LtU(mono(x.Payload), mono(y.Payload)), func() { l.Set(b.Const(1)) })
				})
			})
		})
		b.If(b.And2(b.Eq(x.Kind, b.Const(value.KindString)), b.Eq(y.Kind, b.Const(value.KindString))), func() {
			p, q := b.And(x.Payload, b.Const(0xffffffff)), b.And(y.Payload, b.Const(0xffffffff))
			flat := func(s kbuild.V) kbuild.C {
				return b.NotC(b.And2(b.Eq(b.Load8(s, 0), b.Const(uint64(value.TagConsString))), b.NonZero(b.Load32(s, consRight))))
			}
			b.If(b.And2(flat(p), flat(q)), func() {
				kn.Set(b.Const(1))
				fp, fq := flatString(b, p), flatString(b, q)
				np, nq := b.Load32(fp, cellBody), b.Load32(fq, cellBody)
				m := b.Var(np)
				b.If(b.LtU(nq, np), func() { m.Set(nq) })
				bp, bq := pyStrBytes(b, fp), pyStrBytes(b, fq)
				c := b.Var(b.Const(0))
				decided := b.Var(b.Const(0))
				b.Loop(func(lp *kbuild.Loop) {
					b.If(b.GeU(c.Get(), m.Get()), lp.Break)
					cp, cq := b.Load8(b.Add(bp, c.Get()), 0), b.Load8(b.Add(bq, c.Get()), 0)
					b.If(b.Ne(cp, cq), func() {
						decided.Set(b.Const(1))
						b.If(b.LtU(cp, cq), func() { l.Set(b.Const(1)) })
						lp.Break()
					})
					c.Set(b.Add(c.Get(), b.Const(1)))
				})
				b.If(b.Zero(decided.Get()), func() {
					b.If(b.LtU(np, nq), func() { l.Set(b.Const(1)) })
				})
			})
		})
	})
	return kn.Get(), l.Get()
}
