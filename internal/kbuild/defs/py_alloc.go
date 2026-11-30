package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The Python str a kernel makes (jitcore's handPyStrCase's): its block is the prefix, the header,
// the string header and the bytes, then a zero word, in words.
const (
	pyStrFixed      = mem.CellPrefixSize + mem.CellHeaderSize + mem.StringHeaderSize + 8
	pyFreeHeadsBase = mem.BirthLogFreeHeads - 4*mem.FreeArenaMin

	// pyElemsFixed is an elements cell's bytes but its slots, its prefix included; pyListObjTotal a
	// list's object cell's (an object with no direct entries).
	pyElemsFixed   = mem.CellPrefixSize + mem.CellHeaderSize + value.ElemSlotsOff
	pyListObjTotal = mem.CellPrefixSize + mem.CellHeaderSize + value.ObjEntriesOff
)

// pyElemsHeader is a holey elements cell's header but its size, as the templates write it.
var pyElemsHeader = uint64(value.TagElements) | uint64(value.ElemAux(value.ElemFmtHoley))<<16

// pyBlocks takes a block of each of totals' bytes (8-aligned, the prefix included) for the caller
// to write, as the templates' pyAllocCells takes them: off its class's free list in the arena when
// that is not empty, as Go's allocator takes an exact fit first, else out of the paced allocation
// buffer, whose room for all of them it checks first. Allocation off, no births log or no room asks
// for room (kbuild.B.Room) before any write; nothing may decline after it. A block of an earlier one's class comes
// from the buffer. Every header word is loaded where it is used, so that little stays live while
// the blocks are taken.
func pyBlocks(b *kbuild.B, totals ...kbuild.V) []kbuild.V {
	births := func() kbuild.V { return b.Zext32(b.Load64(b.Const(0), int32(mem.HdrBirthLog))) }
	all := b.Const(0)
	for _, t := range totals {
		all = b.Add(all, t)
	}
	b.If(b.Or2(b.Zero(b.Load64(b.Const(0), int32(mem.HdrPrefixLimit))), b.Zero(births())), func() { b.Room(all) })
	// head runs list with the address of block i's class's list head when it has one.
	head := func(i int, list func(h kbuild.V)) {
		words := b.ShrU(totals[i], 3)
		cs := []kbuild.C{b.GeU(words, b.Const(mem.FreeArenaMin)), b.LeU(words, b.Const(mem.FreeArenaMax))}
		for _, t := range totals[:i] {
			cs = append(cs, b.Ne(words, b.ShrU(t, 3)))
		}
		b.If(b.And2(cs...), func() { list(b.Add(births(), b.Add(b.Shl(words, 2), b.Const(pyFreeHeadsBase)))) })
	}
	need := b.Var(b.Const(0))
	for i, total := range totals {
		popped := b.Var(b.Const(0))
		head(i, func(h kbuild.V) {
			b.If(b.NonZero(b.Load32(h, 0)), func() { popped.Set(b.Const(1)) })
		})
		b.If(b.Zero(popped.Get()), func() { need.Set(b.Add(need.Get(), total)) })
	}
	b.If(b.GtU(b.Add(b.Load64(b.Const(0), int32(mem.HdrHeapNext)), need.Get()),
		b.Load64(b.Const(0), int32(mem.HdrPrefixLimit))), func() { b.Room(need.Get()) })
	blocks := make([]kbuild.V, len(totals))
	for i, total := range totals {
		blk := b.Var(b.Const(0))
		head(i, func(h kbuild.V) {
			p := b.Load32(h, 0)
			b.If(b.NonZero(p), func() {
				b.Store32(h, 0, b.Load32(p, mem.FreeLinkOff))
				bl := births()
				b.Store64(bl, mem.BirthLogFreePopped, b.Add(b.Load64(bl, mem.BirthLogFreePopped), total))
				blk.Set(p)
			})
		})
		b.If(b.Zero(blk.Get()), func() {
			next := b.Load64(b.Const(0), int32(mem.HdrHeapNext))
			b.Store64(b.Const(0), int32(mem.HdrHeapNext), b.Add(next, total))
			blk.Set(next)
		})
		blocks[i] = blk.Get()
	}
	return blocks
}

// pyBirthRoom asks for room unless the births log has room for n more cells; it goes before pyBlocks.
func pyBirthRoom(b *kbuild.B, n int) {
	w := b.Load64(b.Const(0), int32(mem.HdrBirthLog))
	room := b.Load64(b.Zext32(w), mem.BirthLogRoom)
	b.If(b.GtU(b.Add(b.ShrU(w, 32), b.Const(uint64(n))), room), func() { b.Room(b.Const(0)) })
}

// pyLogBirth logs the birth of cell, as the templates' pyLogBirth does.
func pyLogBirth(b *kbuild.B, cell kbuild.V) {
	w := b.Load64(b.Const(0), int32(mem.HdrBirthLog))
	b.Store32(b.Add(b.Zext32(w), b.Shl(b.ShrU(w, 32), 2)), 0, cell)
	b.Store64(b.Const(0), int32(mem.HdrBirthLog), b.Add(w, b.Const(1<<32)))
}

// pyAllocASCII is a fresh Python str cell of n ASCII bytes, for the caller to write: a StringSlot
// cell of count zero (the template counts the answer once), as jitcore's handPyStrCase takes one
// (pyBlocks). Nothing may decline after it.
func pyAllocASCII(b *kbuild.B, n kbuild.V) kbuild.V {
	return pyNewStr(b, n, b.Const(uint64(value.StrSlot|value.StrAsciiYes)))
}

// pyNewTuple is a fresh tuple of n slots, for the caller to fill with counted values (pyIncRef): an
// elements cell of count zero, its birth logged, as the tuple template makes one. It declines
// before any write without room in the births log or the buffer; nothing may decline after it.
func pyNewTuple(b *kbuild.B, n kbuild.V) kbuild.V {
	pyBirthRoom(b, 1)
	total := b.Add(b.Shl(n, 4), b.Const(pyElemsFixed))
	p := pyBlocks(b, total)[0]
	cell := pyElemsCell(b, p, total, n, n)
	pyLogBirth(b, cell)
	return cell
}

// pyNewTupleWith is pyNewTuple and a block of extra bytes (8-aligned, at least the arena's least
// class or zero) for the caller to carve into the cells it holds.
func pyNewTupleWith(b *kbuild.B, n, extra kbuild.V) (kbuild.V, kbuild.V) {
	pyBirthRoom(b, 1)
	total := b.Add(b.Shl(n, 4), b.Const(pyElemsFixed))
	blocks := pyBlocks(b, total, extra)
	cell := pyElemsCell(b, blocks[0], total, n, n)
	pyLogBirth(b, cell)
	return cell, blocks[1]
}

// pyNewList is a fresh list of n items in storage of capacity cp (at least n, holes past it), for
// the caller to fill its first n slots (pyListSlots) with counted values: an object cell of count
// zero, its birth logged, holding an elements cell nothing counts or logs, as the list template
// makes them. It asks for room before any write as pyNewTuple does.
func pyNewList(b *kbuild.B, n, cp kbuild.V) kbuild.V {
	obj, _ := pyNewListWith(b, n, cp, nil)
	return obj
}

// pyNewListWith is pyNewList and, unless extra is nil, a block of extra bytes as pyNewTupleWith
// takes one.
func pyNewListWith(b *kbuild.B, n, cp kbuild.V, extra *kbuild.V) (kbuild.V, kbuild.V) {
	pyBirthRoom(b, 1)
	stotal := b.Add(b.Shl(cp, 4), b.Const(pyElemsFixed))
	totals := []kbuild.V{b.Const(pyListObjTotal), stotal}
	if extra != nil {
		totals = append(totals, *extra)
	}
	blocks := pyBlocks(b, totals...)
	b.Store64(blocks[0], 0, b.Const(uint64(mem.TagPrefix)))
	obj := b.Add(blocks[0], b.Const(mem.CellPrefixSize))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32))
	b.Store64(obj, cellBody, b.Const(0))
	b.Store64(obj, cellBody+value.ObjNextOff, b.Const(0))
	store := pyElemsCell(b, blocks[1], stotal, n, cp)
	b.Store64(obj, cellBody+value.ObjInternalOff, store)
	p := b.Var(b.Add(store, b.Shl(n, 4)))
	end := b.Add(store, b.Shl(cp, 4))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(p.Get(), end), l.Break)
		b.Store64(p.Get(), pyElemSlots, b.Const(value.KindMissing))
		b.Store64(p.Get(), pyElemSlots+8, b.Const(0))
		p.Set(b.Add(p.Get(), b.Const(value.ElemSlotSize)))
	})
	pyLogBirth(b, obj)
	if extra == nil {
		return obj, kbuild.V{}
	}
	return obj, blocks[2]
}

// pyElemsCell writes an elements cell of length n and capacity cp in block p of total bytes, of
// count zero, its slots the caller's, and is its ref.
func pyElemsCell(b *kbuild.B, p, total, n, cp kbuild.V) kbuild.V {
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(cell, 0, b.Or(b.Shl(b.Sub(total, b.Const(mem.CellPrefixSize)), 32), b.Const(pyElemsHeader)))
	b.Store64(cell, pyElemLen, b.Or(b.Shl(cp, 32), n))
	b.Store64(cell, cellBody+value.ElemFlagsOff, b.Const(0))
	return cell
}

// pyListSlots is the address of list obj's first slot's kind (its storage's), and its length.
func pyListSlots(b *kbuild.B, obj kbuild.V) (kbuild.V, kbuild.V) {
	store := b.Load32(obj, objCell)
	return b.Add(store, b.Const(pyElemSlots)), b.Load32(store, pyElemLen)
}

// pyOutlives declines unless one reference fewer leaves the value of kind k and payload p alive: an
// uncounted value, an immortal object or one counted more than once (decRef's zero table is Go's).
func pyOutlives(b *kbuild.B, k, p kbuild.V) {
	b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
		w := b.Load64(p, -mem.CellPrefixSize)
		b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() {
			b.If(b.LtU(w, b.Const(2*PyRCOne)), b.Decline)
		})
	})
}

// pyDropRef counts one reference fewer to the value of kind k and payload p when it is counted and
// not immortal, with no death: what pyOutlives let go of, or a reference that passes to an answer
// the template counts.
func pyDropRef(b *kbuild.B, k, p kbuild.V) {
	b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
		w := b.Load64(p, -mem.CellPrefixSize)
		b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() {
			b.Store64(p, -mem.CellPrefixSize, b.Sub(w, b.Const(PyRCOne)))
		})
	})
}

// pyIncRef counts one reference more to the value of kind k and payload p when it is counted and
// not immortal (py/runtime incRef of a live object).
func pyIncRef(b *kbuild.B, k, p kbuild.V) {
	b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
		w := b.Load64(p, -mem.CellPrefixSize)
		b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() {
			b.Store64(p, -mem.CellPrefixSize, b.Add(w, b.Const(PyRCOne)))
		})
	})
}
