package defs

import (
	"slices"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyDrop", Build: pyDrop})
}

// The reference count bits of a counted object's prefix word (py/runtime's rcOne and rcImmortal).
const (
	PyRCImmortal = 1 << 8
	PyRCOne      = 1 << 16
	// pyPrefixOne is the prefix word of an object of one reference and no flags.
	pyPrefixOne = uint64(mem.TagPrefix) | PyRCOne
)

// pyDrop lets go of the reference Arg(0) holds (pyReleaseAll), declining with nothing changed where
// that does.
func pyDrop(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	b.If(b.Zero(pyReleaseAll(b, b.Arg(0)).Get()), b.Decline)
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyReleaseAll lets go of one reference to each of vals, and of each object of pyDropShape's kinds
// that the deaths let go of the last reference to, as py/runtime's deaths and freeDead do: every
// dying object goes on a list held in the prefix words (pyDying), its items count one reference fewer
// in turn, and then each one's cells go onto their free lists (pyCellFree). It is 1 when it did; a
// death of any other object, or of one whose cells are not pyDropShape's, counts everything back and
// it is 0 with nothing changed.
func pyReleaseAll(b *kbuild.B, vals ...kbuild.Pair) *kbuild.Var {
	zero := b.Const(0)
	ok := b.Var(zero)
	head, tail, cur, failAt, failVal := b.Var(zero), b.Var(zero), b.Var(zero), b.Var(zero), b.Var(b.Const(uint64(len(vals))))
	fail, out := b.Label(), b.Label()
	// step lets go of a reference of kind k to cell p: one fewer, or its death listed.
	step := func(k, p kbuild.V, failed func(), skip func()) {
		b.If(b.Or2(b.Zero(p), b.NotC(pyCountedKind(b, k))), skip)
		w := b.Load64(p, -mem.CellPrefixSize)
		b.If(b.NonZero(b.And(w, b.Const(PyRCImmortal))), skip)
		b.If(b.NonZero(b.And(w, b.Const(pyDying))), failed)
		b.If(b.GeU(w, b.Const(2*PyRCOne)), func() {
			b.Store64(p, -mem.CellPrefixSize, b.Sub(w, b.Const(PyRCOne)))
			skip()
		})
		b.If(b.Ne(w, b.Const(pyPrefixOne)), failed)
		b.If(b.Zero(pyDropShape(b, k, p).Get()), failed)
		b.Store64(p, -mem.CellPrefixSize, b.Const(uint64(mem.TagPrefix)|pyDying))
		b.IfElse(b.Zero(tail.Get()), func() { head.Set(p) }, func() {
			t := tail.Get()
			b.Store64(t, -mem.CellPrefixSize, b.Or(b.Load64(t, -mem.CellPrefixSize), b.Shl(p, 32)))
		})
		tail.Set(p)
	}
	for i, v := range vals {
		next := b.Label()
		step(v.Kind, b.And(v.Payload, b.Const(0xffffffff)), func() {
			failVal.Set(b.Const(uint64(i)))
			b.Jump(fail)
		}, func() { b.Jump(next) })
		b.Jump(next)
		b.Bind(next)
	}
	b.If(b.NonZero(head.Get()), func() {
		cur.Set(head.Get())
		b.Loop(func(l *kbuild.Loop) {
			m := cur.Get()
			pyDropItems(b, m, zero, func(at kbuild.V, skip *kbuild.Label) {
				step(b.Load64(at, 0), b.And(b.Load64(at, 8), b.Const(0xffffffff)), func() {
					failAt.Set(at)
					b.Jump(fail)
				}, func() { b.Jump(skip) })
			})
			next := b.ShrU(b.Load64(m, -mem.CellPrefixSize), 32)
			b.If(b.Zero(next), l.Break)
			cur.Set(next)
		})
		at := b.Var(head.Get())
		b.Loop(func(l *kbuild.Loop) {
			m := at.Get()
			next := b.ShrU(b.Load64(m, -mem.CellPrefixSize), 32)
			pyDropFree(b, m)
			b.If(b.Zero(next), l.Break)
			at.Set(next)
		})
	})
	ok.Set(b.Const(1))
	b.Jump(out)

	// The values before the one that failed count back, then the listed objects up to the one whose
	// item failed their items, that one's up to the item; each listed object's prefix word is its
	// own again, with what it counted back.
	b.Bind(fail)
	back := func(k, p kbuild.V) {
		b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
			w := b.Load64(p, -mem.CellPrefixSize)
			b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() {
				b.Store64(p, -mem.CellPrefixSize, b.Add(w, b.Const(PyRCOne)))
			})
		})
	}
	for i, v := range vals {
		b.If(b.GtU(failVal.Get(), b.Const(uint64(i))), func() { back(v.Kind, b.And(v.Payload, b.Const(0xffffffff))) })
	}
	b.If(b.NonZero(head.Get()), func() {
		at := b.Var(head.Get())
		done := b.Var(b.Const(1))
		b.If(b.NonZero(cur.Get()), func() { done.Set(zero) })
		b.Loop(func(l *kbuild.Loop) {
			m := at.Get()
			w := b.Load64(m, -mem.CellPrefixSize)
			next := b.ShrU(w, 32)
			b.Store64(m, -mem.CellPrefixSize, b.And(w, b.Const(0xFFFF0000|uint64(mem.TagPrefix))))
			b.If(b.Zero(done.Get()), func() {
				stop := b.Var(zero)
				b.If(b.Eq(m, cur.Get()), func() { stop.Set(failAt.Get()) })
				pyDropItems(b, m, stop.Get(), func(at kbuild.V, skip *kbuild.Label) {
					back(b.Load64(at, 0), b.And(b.Load64(at, 8), b.Const(0xffffffff)))
				})
				b.If(b.Eq(m, cur.Get()), func() { done.Set(b.Const(1)) })
			})
			b.If(b.Zero(next), l.Break)
			at.Set(next)
		})
	})
	b.Bind(out)
	return ok
}

// pyDying is the flag of an object on pyDrop's list (py/runtime's rcInSet, its scratch while
// nothing else runs): its prefix word keeps its count in bits 16 to 31 and names the next listed
// object above bit 32.
const pyDying = 1 << 15

// pyDropShape is 1 when the object of kind k at cell c is one whose cells pyDropFree frees: a
// tuple, a dict view, a range, a forward, reverse, enumerate or itertools.chain iterator record, or an
// exact list or dict whose object holds only its store or table, each cell unpinned, unflagged and of
// a free list's class (pyFreeable).
func pyDropShape(b *kbuild.B, k, c kbuild.V) *kbuild.Var {
	ok := b.Var(b.Const(0))
	elems := func(e kbuild.V) {
		b.If(b.And2(pyFreeable(b, e, value.TagElements), b.LeU(b.Load32(e, pyElemLen), b.Load32(e, cellBody+value.ElemCapOff))), func() {
			ok.Set(b.Const(1))
		})
	}
	b.If(kindIn(b, k, []uint64{model.KTuple, model.KDictView, model.KRange}), func() { elems(c) })
	b.If(b.Eq(k, b.Const(model.KIter)), func() {
		variant := b.Load64(c, pySlot(0)+8)
		chain := b.And2(b.Eq(variant, b.Const(uint64(model.RecTool))), b.Eq(b.Load32(c, pyElemLen), b.Const(5)),
			b.Eq(b.Load64(c, pySlot(1)+8), b.Const(model.ToolChain)))
		b.If(b.And2(b.Eq(b.Load64(c, pySlot(0)), b.Const(model.KInt)),
			b.Or2(b.Eq(variant, b.Const(uint64(model.RecIter))), b.Eq(variant, b.Const(uint64(model.RecRevIter))),
				b.Eq(variant, b.Const(uint64(model.RecEnumerate))), chain)), func() { elems(c) })
	})
	object := func(tag uint8, then func(in kbuild.V)) {
		b.If(b.And2(pyFreeable(b, c, value.TagObject), b.Zero(b.Load32(c, cellBody+value.ObjNextOff))), func() {
			in := b.Load32(c, objCell)
			b.If(b.NonZero(in), func() {
				b.If(b.And2(b.Eq(b.Load64(in, -mem.CellPrefixSize), b.Const(uint64(mem.TagPrefix))), pyFreeable(b, in, tag)), func() {
					then(in)
				})
			})
		})
	}
	b.If(b.Eq(k, b.Const(model.KList)), func() {
		object(value.TagElements, func(in kbuild.V) {
			b.If(b.LeU(b.Load32(in, pyElemLen), b.Load32(in, cellBody+value.ElemCapOff)), func() { ok.Set(b.Const(1)) })
		})
	})
	b.If(b.Eq(k, b.Const(model.KDict)), func() {
		object(value.TagMapTable, func(in kbuild.V) {
			b.If(b.Eq(b.Load32(in, cellBody+value.HTStrideOff), b.Const(uint64(value.HTHashedMapStride))), func() { ok.Set(b.Const(1)) })
		})
	})
	return ok
}

// pyDropItems runs f with each item slot of pyDrop's object m in order, up to the slot at stop: an
// elements cell's (a tuple's, a record's), a list's store's, or each live entry's key and value of a
// dict's table. f leaves a slot through skip.
func pyDropItems(b *kbuild.B, m, stop kbuild.V, f func(at kbuild.V, skip *kbuild.Label)) {
	slot := func(at kbuild.V, l *kbuild.Loop) {
		b.If(b.Eq(at, stop), l.Break)
		skip := b.Label()
		f(at, skip)
		b.Jump(skip)
		b.Bind(skip)
	}
	elems := func(e kbuild.V) {
		end := b.Add(b.Add(e, b.Const(pyElemSlots)), b.Shl(b.Load32(e, pyElemLen), 4))
		p := b.Var(b.Add(e, b.Const(pyElemSlots)))
		b.Loop(func(l *kbuild.Loop) {
			at := p.Get()
			b.If(b.GeU(at, end), l.Break)
			p.Set(b.Add(at, b.Const(value.ElemSlotSize)))
			slot(at, l)
		})
	}
	b.IfElse(b.Eq(b.Load8(m, 0), b.Const(uint64(value.TagElements))), func() { elems(m) }, func() {
		in := b.Load32(m, objCell)
		b.IfElse(b.Eq(b.Load8(in, 0), b.Const(uint64(value.TagElements))), func() { elems(in) }, func() {
			stride := b.Const(uint64(value.HTHashedMapStride))
			data := pyTableData(b, in)
			end := b.Add(data, b.Mul(b.Load32(in, cellBody+value.HTUsedOff), stride))
			e := b.Var(data)
			b.Loop(func(l *kbuild.Loop) {
				ent := e.Get()
				b.If(b.GeU(ent, end), l.Break)
				e.Set(b.Add(ent, stride))
				b.If(b.Eq(b.Load64(ent, 0), b.Const(value.KindMissing)), l.Continue)
				slot(ent, l)
				slot(b.Add(ent, b.Const(16)), l)
			})
		})
	})
}

// pyDropFree puts pyDrop's object m's cells onto their free lists: an elements cell, or an object
// and its store or table.
func pyDropFree(b *kbuild.B, m kbuild.V) {
	b.IfElse(b.Eq(b.Load8(m, 0), b.Const(uint64(value.TagElements))), func() { pyCellFree(b, m, b.Load64(m, 0)) }, func() {
		in := b.Load32(m, objCell)
		pyCellFree(b, in, b.Load64(in, 0))
		pyCellFree(b, m, b.Load64(m, 0))
	})
}

// pyFreeableCell declines unless inline frees are on and reach cell c, its tag is tag, and its block
// is of a free list's class: its header.
func pyFreeableCell(b *kbuild.B, c kbuild.V, tag uint8) kbuild.V {
	b.If(b.NotC(pyFreeable(b, c, tag)), b.Decline)
	return b.Load64(c, 0)
}

// pyFreeable is whether inline frees are on and reach cell c, its tag is tag, and its block is of a
// free list's class.
func pyFreeable(b *kbuild.B, c kbuild.V, tag uint8) kbuild.C {
	births := b.Zext32(b.Load64(b.Const(0), int32(mem.HdrBirthLog)))
	hdr := b.Load64(c, 0)
	words := b.ShrU(b.Add(b.ShrU(hdr, 32), b.Const(mem.CellPrefixSize)), 3)
	return b.And2(b.NonZero(births), b.GeU(c, b.Load64(births, mem.BirthLogFreeFloor)),
		b.Eq(b.And(hdr, b.Const(0xFFFF)), b.Const(uint64(tag))),
		b.GeU(words, b.Const(mem.FreeArenaMin)), b.LeU(words, b.Const(mem.FreeArenaMax)))
}

// pyCellFree puts cell c of header hdr (pyTupleFreeable), its items let go of, onto its size class's
// free list, counted freed (mem.BirthLogFreed) or its birth taken back. It reads the births log
// afresh, so the code may allocate between the two.
func pyCellFree(b *kbuild.B, c, hdr kbuild.V) {
	log := b.Load64(b.Const(0), int32(mem.HdrBirthLog))
	births := b.Zext32(log)
	block := b.Add(b.ShrU(hdr, 32), b.Const(mem.CellPrefixSize))
	words := b.ShrU(block, 3)
	b.Store64(c, 0, b.And(hdr, b.Const(^uint64(0xFFFF)|uint64(mem.TagFree))))
	free := b.Sub(c, b.Const(mem.CellPrefixSize))
	b.Store64(free, 0, b.Or(b.Shl(block, 32), b.Const(uint64(mem.TagFree))))
	head := b.Add(births, b.Add(b.Shl(words, 2), b.Const(pyFreeHeadsBase)))
	b.Store32(free, mem.FreeLinkOff, b.Load32(head, 0))
	b.Store32(head, 0, free)
	b.Store64(births, mem.BirthLogFreePushed, b.Add(b.Load64(births, mem.BirthLogFreePushed), block))
	b.Store8(b.Add(births, words), mem.BirthLogFreeDirty, b.Const(1))
	// A tuple the code made since Go last read the births log is its last entry, mostly: its birth
	// comes back off, and Go never lists it, as its sweep drops what died since it was born.
	logged := b.ShrU(log, 32)
	b.IfElse(b.And2(b.NonZero(logged), b.Eq(b.Load32(b.Add(births, b.Shl(logged, 2)), -4), c)), func() {
		b.Store64(b.Const(0), int32(mem.HdrBirthLog), b.Sub(log, b.Const(1<<32)))
	}, func() {
		b.Store64(births, mem.BirthLogFreed, b.Add(b.Load64(births, mem.BirthLogFreed), b.Const(1)))
	})
}

// pyCountedKind is whether a value of kind k holds a counted reference when its payload is not 0
// (py/runtime counted): the common uncounted kinds are told first, then the common counted ones.
func pyCountedKind(b *kbuild.B, k kbuild.V) kbuild.C {
	var plain []kbuild.C
	for _, u := range []uint64{model.KInt, value.KindString, model.KNone, model.KBool, model.KFloat} {
		plain = append(plain, b.Eq(k, b.Const(u)))
	}
	first := []uint64{model.KObj, model.KTuple, model.KList, model.KDict, value.KindFunction, model.KClass}
	var cs []kbuild.C
	for _, c := range first {
		cs = append(cs, b.Eq(k, b.Const(c)))
	}
	for _, kinds := range [][2]uint64{{0, model.CountedLow}, {0x80, model.CountedHigh}} {
		for i := range uint64(64) {
			if kinds[1]>>i&1 != 0 && !slices.Contains(first, kinds[0]+i) {
				cs = append(cs, b.Eq(k, b.Const(kinds[0]+i)))
			}
		}
	}
	return b.And2(b.NotC(b.Or2(plain...)), b.Or2(cs...))
}
