package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyIterNext", Build: pyIterNext})
}

// An iterator record's slots (py/runtime newIter, dictIter): the variant, the sequence, the position,
// and for a dict or a view the size the iteration began with and the items left; an iterator that
// owns a subclass's instance (ownedIter) holds it in one more slot.
const (
	pyIterDone    = ^uint64(0) // py/runtime iterDone
	pySeqLen      = 3
	pyDictIterLen = 5
	// pyMaxSkip bounds the deleted entries a dict iterator steps over; more decline.
	pyMaxSkip = 1024
)

// The ends a step (pySeqPeek) comes to.
const (
	pyStepItem = iota // an item, kind k and payload p
	pyStepPair        // an items view's entry: key k, p and value k2, p2, a tuple to make
	pyStepEnd         // the end, which finish marks
)

func pySlot(i int32) int32 { return pyElemSlots + i*value.ElemSlotSize }

// pyStep is what pySeqPeek found, with nothing written: commit writes the step past an item, finish
// marks the end (the position done, an owned instance let go of).
type pyStep struct {
	state, k, p, k2, p2 *kbuild.Var
	commit, finish      func()
}

// pySeqPeek is the next step of forward iterator record rec (model.RecIter) over a list, a tuple, a
// dict or a view of one, as py/runtime next takes it; any other sequence, a dict whose size changed
// or whose keys did (the RuntimeErrors), and an owned instance whose release would be its death
// decline. Only finish's release may decline, before its writes.
func pySeqPeek(b *kbuild.B, rec kbuild.V) pyStep {
	zero := b.Const(0)
	st := pyStep{state: b.Var(b.Const(pyStepEnd)), k: b.Var(zero), p: b.Var(zero), k2: b.Var(zero), p2: b.Var(zero)}
	n := b.Load32(rec, pyElemLen)
	seqK := b.Load64(rec, pySlot(1))
	seqP := b.Load64(rec, pySlot(1)+8)
	pos := b.Load64(rec, pySlot(2)+8)
	next := b.Var(zero)
	dict := b.Var(zero)
	st.commit = func() {
		b.Store64(rec, pySlot(2)+8, next.Get())
		b.If(b.NonZero(dict.Get()), func() {
			b.Store64(rec, pySlot(4)+8, b.Sub(b.Load64(rec, pySlot(4)+8), b.Const(1)))
		})
	}
	st.finish = func() {
		base := b.Var(b.Const(pySeqLen))
		b.If(b.NonZero(dict.Get()), func() { base.Set(b.Const(pyDictIterLen)) })
		b.If(b.GtU(n, base.Get()), func() {
			o := b.Add(rec, b.Shl(base.Get(), 4))
			ok, op := b.Load64(o, pyElemSlots), b.Load64(o, pyElemSlots+8)
			pyOutlives(b, ok, op)
			pyDropRef(b, ok, op)
			b.Store64(o, pyElemSlots, b.Const(model.KNone))
			b.Store64(o, pyElemSlots+8, b.Const(0))
		})
		b.Store64(rec, pySlot(2)+8, b.Const(pyIterDone))
	}
	// An iterator already ended is Go's: rare, and a chain's then takes its next iterable.
	b.If(b.Eq(pos, b.Const(pyIterDone)), b.Decline)
	item := func(elems kbuild.V) {
		b.IfElse(b.GeU(pos, b.Load32(elems, pyElemLen)), func() { st.state.Set(b.Const(pyStepEnd)) }, func() {
			e := b.Add(elems, b.Shl(pos, 4))
			st.k.Set(b.Load64(e, pyElemSlots))
			st.p.Set(b.Load64(e, pyElemSlots+8))
			next.Set(b.Add(pos, b.Const(1)))
			st.state.Set(b.Const(pyStepItem))
		})
	}
	seq := b.And(seqP, b.Const(0xffffffff))
	b.IfElse(b.Eq(seqK, b.Const(model.KList)), func() {
		b.If(b.GtU(n, b.Const(pySeqLen+1)), b.Decline)
		store := b.Load32(seq, objCell)
		b.If(b.Zero(store), b.Decline)
		item(store)
	}, func() {
		b.IfElse(b.Eq(seqK, b.Const(model.KTuple)), func() {
			b.If(b.GtU(n, b.Const(pySeqLen+1)), b.Decline)
			item(seq)
		}, func() {
			b.If(b.GtU(n, b.Const(pyDictIterLen+1)), b.Decline)
			b.If(b.LtU(n, b.Const(pyDictIterLen)), b.Decline)
			dict.Set(b.Const(1))
			dk, dp := b.Var(seqK), b.Var(seqP)
			mode := b.Var(b.Const(pyViewKeys))
			b.If(b.Eq(seqK, b.Const(model.KDictView)), func() {
				b.If(b.Ne(b.Load32(seq, pyElemLen), b.Const(3)), b.Decline)
				mode.Set(b.Load64(seq, pySlot(2)+8))
				dk.Set(b.Load64(seq, pySlot(1)))
				dp.Set(b.Load64(seq, pySlot(1)+8))
			})
			t := pyDictTable(b, kbuild.Pair{Kind: dk.Get(), Payload: dp.Get()})
			pyDictStep(b, &st, rec, t, pos, mode.Get(), next)
		})
	})
	return st
}

// pyDictStep is pySeqPeek of a dict iterator at pos over dict table t in view mode.
func pyDictStep(b *kbuild.B, st *pyStep, rec, t, pos, mode kbuild.V, next *kbuild.Var) {
	b.If(b.Ne(b.Load64(rec, pySlot(3)+8), b.Load32(t, cellBody+value.HTSizeOff)), b.Decline)
	used := b.Load32(t, cellBody+value.HTUsedOff)
	i := b.Var(pos)
	st.state.Set(b.Const(pyStepEnd))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), used), l.Break)
		b.If(b.GtU(b.Sub(i.Get(), pos), b.Const(pyMaxSkip)), b.Decline)
		ent := pyTableEntry(b, t, i.Get())
		b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindMissing)), func() {
			b.If(b.Zero(b.Load64(rec, pySlot(4)+8)), b.Decline)
			st.k.Set(b.Load64(ent, 0))
			st.p.Set(b.Load64(ent, 8))
			st.k2.Set(b.Load64(ent, 16))
			st.p2.Set(b.Load64(ent, 24))
			b.IfElse(b.Eq(mode, b.Const(pyViewItems)), func() { st.state.Set(b.Const(pyStepPair)) }, func() {
				st.state.Set(b.Const(pyStepItem))
				b.If(b.Eq(mode, b.Const(pyViewValues)), func() {
					st.k.Set(st.k2.Get())
					st.p.Set(st.p2.Get())
				})
			})
			next.Set(b.Add(i.Get(), b.Const(1)))
			l.Break()
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

// pyStoreCounted writes the value of kind k and payload p to elements cell e's slot i, counted one
// reference more.
func pyStoreCounted(b *kbuild.B, e kbuild.V, i int32, k, p kbuild.V) {
	b.Store64(e, pySlot(i), k)
	b.Store64(e, pySlot(i)+8, p)
	pyIncRef(b, k, b.And(p, b.Const(0xffffffff)))
}

// pyExhausted is a step's end: the hole, which the template takes for the loop's exit.
func pyExhausted(b *kbuild.B) { b.AnswerKind(value.KindMissing, b.Const(0)) }

// pyIterNext is next(it) of a forward iterator over a list, a tuple, a dict or a view of one
// (pySeqPeek) or a str (pyStrNext), an enumerate over one of a list, a tuple or a dict's keys or values, an
// itertools.chain (pyChainNext) or a reverse iterator over a list or a tuple (pyRevNext), the step
// its template's own path leaves: the item, a hole at the end.
func pyIterNext(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	it := b.Arg(0)
	b.If(b.Ne(it.Kind, b.Const(model.KIter)), b.Decline)
	rec := b.And(it.Payload, b.Const(0xffffffff))
	variant := b.Load64(rec, pySlot(0)+8)
	answer := func(st pyStep, end func()) {
		state := st.state.Get()
		b.If(b.Eq(state, b.Const(pyStepItem)), func() {
			st.commit()
			b.Answer(st.k.Get(), st.p.Get())
		})
		b.If(b.Eq(state, b.Const(pyStepPair)), func() {
			tup := pyNewTuple(b, b.Const(2))
			pyStoreCounted(b, tup, 0, st.k.Get(), st.p.Get())
			pyStoreCounted(b, tup, 1, st.k2.Get(), st.p2.Get())
			st.commit()
			b.AnswerKind(model.KTuple, tup)
		})
		end()
	}
	b.If(b.Eq(variant, b.Const(uint64(model.RecIter))), func() {
		b.If(b.Eq(b.Load64(rec, pySlot(1)), b.Const(value.KindString)), func() { pyStrNext(b, rec) })
		st := pySeqPeek(b, rec)
		answer(st, func() {
			st.finish()
			pyExhausted(b)
		})
	})
	b.If(b.Eq(variant, b.Const(uint64(model.RecEnumerate))), func() {
		inner := b.Load64(rec, pySlot(1))
		count := b.Load64(rec, pySlot(2)+8)
		b.If(b.Ne(inner, b.Const(model.KIter)), b.Decline)
		b.If(b.Ne(b.Load64(rec, pySlot(2)), b.Const(model.KInt)), b.Decline)
		b.If(b.Eq(count, b.Const(model.MaxSmall)), b.Decline)
		irec := b.And(b.Load64(rec, pySlot(1)+8), b.Const(0xffffffff))
		b.If(b.Ne(b.Load64(irec, pySlot(0)+8), b.Const(uint64(model.RecIter))), b.Decline)
		st := pySeqPeek(b, irec)
		state := st.state.Get()
		b.If(b.Eq(state, b.Const(pyStepItem)), func() {
			tup := pyNewTuple(b, b.Const(2))
			b.Store64(tup, pySlot(0), b.Const(model.KInt))
			b.Store64(tup, pySlot(0)+8, count)
			pyStoreCounted(b, tup, 1, st.k.Get(), st.p.Get())
			st.commit()
			b.Store64(rec, pySlot(2)+8, b.Add(count, b.Const(1)))
			b.AnswerKind(model.KTuple, tup)
		})
		b.If(b.Eq(state, b.Const(pyStepEnd)), func() {
			st.finish()
			pyExhausted(b)
		})
		b.Decline()
	})
	b.If(b.Eq(variant, b.Const(uint64(model.RecTool))), func() { pyChainNext(b, rec, answer) })
	b.If(b.Eq(variant, b.Const(uint64(model.RecRevIter))), func() { pyRevNext(b, rec) })
	b.Decline()
}

// pyStrNext is next(it) of forward iterator record rec over a str, as py/runtime next takes it: a
// fresh str of the ASCII character at the position, which moves one past it; at the end the position
// becomes done and an owning instance is let go of (a release that would be its death declines). A
// character past ASCII declines.
func pyStrNext(b *kbuild.B, rec kbuild.V) {
	pos := b.Load64(rec, pySlot(2)+8)
	b.If(b.Eq(pos, b.Const(pyIterDone)), b.Decline)
	s := flatString(b, b.And(b.Load64(rec, pySlot(1)+8), b.Const(0xffffffff)))
	b.If(b.GeU(pos, b.Load32(s, cellBody)), func() {
		b.If(b.GtU(b.Load32(rec, pyElemLen), b.Const(pySeqLen)), func() {
			o := b.Add(rec, b.Const(uint64(pySeqLen)<<4))
			ok, op := b.Load64(o, pyElemSlots), b.Load64(o, pyElemSlots+8)
			pyOutlives(b, ok, op)
			pyDropRef(b, ok, op)
			b.Store64(o, pyElemSlots, b.Const(model.KNone))
			b.Store64(o, pyElemSlots+8, b.Const(0))
		})
		b.Store64(rec, pySlot(2)+8, b.Const(pyIterDone))
		pyExhausted(b)
	})
	c := b.Load8(b.Add(pyStrBytes(b, s), pos), 0)
	b.If(b.GeU(c, b.Const(0x80)), b.Decline)
	d := pyNewStr(b, b.Const(1), b.Const(uint64(value.StrSlot|value.StrAsciiYes)))
	b.Store8(pyStrBytes(b, d), 0, c)
	b.Store64(rec, pySlot(2)+8, b.Add(pos, b.Const(1)))
	b.AnswerKind(value.KindString, d)
}

// pyChainNext is next(it) of an itertools.chain record rec, as py/runtime's toolChain step takes it:
// the current iterator's item (pySeqPeek); at its end, or with none, the iterator of the next of
// the source's iterables that has an item, made as getIter makes it, taking that item; past the last,
// the end, the chain's source and current iterator let go of. The source is a forward iterator over a
// tuple or a list, and its iterables tuples, lists, dicts and their plain views; anything else, an
// iterator that owns an instance, a release pyReleaseAll declines or no room for the new iterator
// declines before any write.
func pyChainNext(b *kbuild.B, rec kbuild.V, answer func(pyStep, func())) {
	b.If(b.Ne(b.Load32(rec, pyElemLen), b.Const(5)), b.Decline)
	b.If(b.Ne(b.Load64(rec, pySlot(1)+8), b.Const(model.ToolChain)), b.Decline)
	srcK, srcP := b.Load64(rec, pySlot(3)), b.Load64(rec, pySlot(3)+8)
	b.If(b.Eq(srcK, b.Const(model.KNone)), func() { pyExhausted(b) })
	curK, curP := b.Load64(rec, pySlot(4)), b.Load64(rec, pySlot(4)+8)
	cur := b.And(curP, b.Const(0xffffffff))
	b.IfElse(b.Eq(curK, b.Const(model.KIter)), func() {
		b.If(b.Ne(b.Load64(cur, pySlot(0)+8), b.Const(uint64(model.RecIter))), b.Decline)
		n := b.Load32(cur, pyElemLen)
		b.If(b.And2(b.Ne(n, b.Const(pySeqLen)), b.Ne(n, b.Const(pyDictIterLen))), b.Decline)
		answer(pySeqPeek(b, cur), func() {})
	}, func() {
		b.If(b.Ne(curK, b.Const(model.KNone)), b.Decline)
	})

	b.If(b.Ne(srcK, b.Const(model.KIter)), b.Decline)
	src := b.And(srcP, b.Const(0xffffffff))
	b.If(b.Ne(b.Load64(src, pySlot(0)+8), b.Const(uint64(model.RecIter))), b.Decline)
	b.If(b.Ne(b.Load32(src, pyElemLen), b.Const(pySeqLen)), b.Decline)
	srcPos := b.Load64(src, pySlot(2)+8)
	b.If(b.Eq(srcPos, b.Const(pyIterDone)), b.Decline)
	seqK, seq := b.Load64(src, pySlot(1)), b.And(b.Load64(src, pySlot(1)+8), b.Const(0xffffffff))
	elems := b.Var(seq)
	b.IfElse(b.Eq(seqK, b.Const(model.KList)), func() {
		store := b.Load32(seq, objCell)
		b.If(b.Zero(store), b.Decline)
		elems.Set(store)
	}, func() {
		b.If(b.Ne(seqK, b.Const(model.KTuple)), b.Decline)
	})
	srcLen := b.Load32(elems.Get(), pyElemLen)

	// The next iterable with an item, at source position p: x, the item (a pair for an items view),
	// the new iterator's position past it, and a dict's size.
	zero := b.Const(0)
	found, isDict, pair := b.Var(zero), b.Var(zero), b.Var(zero)
	xk, xp, ik, ip, ik2, ip2, pos, size := b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero)
	p := b.Var(srcPos)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(p.Get(), srcLen), l.Break)
		b.If(b.GtU(b.Sub(p.Get(), srcPos), b.Const(pyMaxSkip)), b.Decline)
		e := b.Add(elems.Get(), b.Shl(p.Get(), 4))
		k, v := b.Load64(e, pyElemSlots), b.Load64(e, pyElemSlots+8)
		x := b.And(v, b.Const(0xffffffff))
		xk.Set(k)
		xp.Set(v)
		items := func(es kbuild.V) {
			b.If(b.NonZero(b.Load32(es, pyElemLen)), func() {
				ik.Set(b.Load64(es, pyElemSlots))
				ip.Set(b.Load64(es, pyElemSlots+8))
				pos.Set(b.Const(1))
				found.Set(b.Const(1))
				l.Break()
			})
		}
		b.If(b.Eq(k, b.Const(model.KTuple)), func() { items(x) })
		b.If(b.Eq(k, b.Const(model.KList)), func() {
			store := b.Load32(x, objCell)
			b.If(b.Zero(store), b.Decline)
			items(store)
		})
		b.If(b.Or2(b.Eq(k, b.Const(model.KDict)), b.Eq(k, b.Const(model.KDictView))), func() {
			dk, dp, mode := b.Var(k), b.Var(v), b.Var(b.Const(pyViewKeys))
			b.If(b.Eq(k, b.Const(model.KDictView)), func() {
				b.If(b.Ne(b.Load32(x, pyElemLen), b.Const(3)), b.Decline)
				mode.Set(b.Load64(x, pySlot(2)+8))
				dk.Set(b.Load64(x, pySlot(1)))
				dp.Set(b.Load64(x, pySlot(1)+8))
			})
			t := pyDictTable(b, kbuild.Pair{Kind: dk.Get(), Payload: dp.Get()})
			used := b.Load32(t, cellBody+value.HTUsedOff)
			i := b.Var(zero)
			b.Loop(func(il *kbuild.Loop) {
				b.If(b.GeU(i.Get(), used), il.Break)
				b.If(b.GtU(i.Get(), b.Const(pyMaxSkip)), b.Decline)
				ent := pyTableEntry(b, t, i.Get())
				b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindMissing)), func() {
					m := mode.Get()
					b.IfElse(b.Eq(m, b.Const(pyViewValues)), func() {
						ik.Set(b.Load64(ent, 16))
						ip.Set(b.Load64(ent, 24))
					}, func() {
						ik.Set(b.Load64(ent, 0))
						ip.Set(b.Load64(ent, 8))
					})
					b.If(b.Eq(m, b.Const(pyViewItems)), func() {
						ik2.Set(b.Load64(ent, 16))
						ip2.Set(b.Load64(ent, 24))
						pair.Set(b.Const(1))
					})
					pos.Set(b.Add(i.Get(), b.Const(1)))
					size.Set(b.Load32(t, cellBody+value.HTSizeOff))
					isDict.Set(b.Const(1))
					found.Set(b.Const(1))
					il.Break()
				})
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			b.If(b.NonZero(found.Get()), l.Break)
		})
		b.If(b.And2(b.Ne(k, b.Const(model.KTuple)), b.Ne(k, b.Const(model.KList)), b.Ne(k, b.Const(model.KDict)),
			b.Ne(k, b.Const(model.KDictView))), b.Decline)
		p.Set(b.Add(p.Get(), b.Const(1)))
	})

	// The new iterator's record and an items view's pair go in blocks checked for room before the
	// releases, which free and never take.
	recN := b.Var(b.Const(pySeqLen))
	b.If(b.NonZero(isDict.Get()), func() { recN.Set(b.Const(pyDictIterLen)) })
	recTotal := b.Add(b.Shl(recN.Get(), 4), b.Const(pyElemsFixed))
	b.If(b.NonZero(found.Get()), func() {
		need := b.Var(recTotal)
		b.If(b.NonZero(pair.Get()), func() { need.Set(b.Add(recTotal, b.Const(pyElemsFixed+32))) })
		b.If(b.Zero(b.Load64(b.Const(0), int32(mem.HdrPrefixLimit))), b.Decline)
		b.If(b.Zero(b.Zext32(b.Load64(b.Const(0), int32(mem.HdrBirthLog)))), b.Decline)
		pyBirthRoom(b, 2)
		b.If(b.GtU(b.Add(b.Load64(b.Const(0), int32(mem.HdrHeapNext)), need.Get()),
			b.Load64(b.Const(0), int32(mem.HdrPrefixLimit))), b.Decline)
	})
	live := func(k, c kbuild.V) *kbuild.Var {
		f := b.Var(zero)
		b.If(b.Eq(k, b.Const(model.KIter)), func() {
			b.If(b.GeU(b.Load64(c, -mem.CellPrefixSize), b.Const(2*PyRCOne)), func() { f.Set(b.Const(1)) })
		})
		return f
	}
	curLive, srcLive := live(curK, cur), live(srcK, src)
	relK, relP := b.Var(srcK), b.Var(srcP)
	b.If(b.NonZero(found.Get()), func() {
		relK.Set(b.Const(model.KNone))
		relP.Set(zero)
	})
	b.If(b.Zero(pyReleaseAll(b, kbuild.Pair{Kind: curK, Payload: curP}, kbuild.Pair{Kind: relK.Get(), Payload: relP.Get()}).Get()), b.Decline)
	b.If(b.NonZero(curLive.Get()), func() { b.Store64(cur, pySlot(2)+8, b.Const(pyIterDone)) })
	b.If(b.Zero(found.Get()), func() {
		b.If(b.NonZero(srcLive.Get()), func() { b.Store64(src, pySlot(2)+8, b.Const(pyIterDone)) })
		for _, i := range []int32{3, 4} {
			b.Store64(rec, pySlot(i), b.Const(model.KNone))
			b.Store64(rec, pySlot(i)+8, zero)
		}
		pyExhausted(b)
	})
	blk := pyBlocks(b, recTotal)[0]
	it := pyElemsCell(b, blk, recTotal, recN.Get(), recN.Get())
	pyLogBirth(b, it)
	b.Store64(it, -mem.CellPrefixSize, b.Const(pyPrefixOne))
	b.Store64(it, pySlot(0), b.Const(model.KInt))
	b.Store64(it, pySlot(0)+8, b.Const(uint64(model.RecIter)))
	pyStoreCounted(b, it, 1, xk.Get(), xp.Get())
	b.Store64(it, pySlot(2), b.Const(model.KInt))
	b.Store64(it, pySlot(2)+8, pos.Get())
	b.If(b.NonZero(isDict.Get()), func() {
		b.Store64(it, pySlot(3), b.Const(model.KInt))
		b.Store64(it, pySlot(3)+8, size.Get())
		b.Store64(it, pySlot(4), b.Const(model.KInt))
		b.Store64(it, pySlot(4)+8, b.Sub(size.Get(), b.Const(1)))
	})
	b.Store64(rec, pySlot(4), b.Const(model.KIter))
	b.Store64(rec, pySlot(4)+8, it)
	b.Store64(src, pySlot(2)+8, b.Add(p.Get(), b.Const(1)))
	b.If(b.NonZero(pair.Get()), func() {
		tup := pyNewTuple(b, b.Const(2))
		pyStoreCounted(b, tup, 0, ik.Get(), ip.Get())
		pyStoreCounted(b, tup, 1, ik2.Get(), ip2.Get())
		b.AnswerKind(model.KTuple, tup)
	})
	b.Answer(ik.Get(), ip.Get())
}
