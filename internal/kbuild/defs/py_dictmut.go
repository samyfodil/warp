package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictClear", Py: []kbuild.Binding{{Holder: "dict", Name: "clear"}}, Build: pyDictClear}, 0, model.KDict))
	kbuild.Register(kbuild.Def{Name: "PyDictCopy", Py: []kbuild.Binding{{Holder: "dict", Name: "copy"}}, Build: pyDictCopy})
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictStore", Build: pyDictStore}, 0, model.KDict))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictUpdate", Py: []kbuild.Binding{{Holder: "dict", Name: "update"}}, Build: pyDictUpdate}, 0, model.KDict))
	kbuild.Register(mutating(kbuild.Def{Name: "PyDictMerge", Build: pyDictMerge}, 0, model.KDict))
	kbuild.Register(kbuild.Def{Name: "PyBuildDict", Build: pyBuildDict})
}

const (
	// pyDictMaxCopy bounds the dicts dict.copy copies and dict.update merges from.
	pyDictMaxCopy  = 1 << 12
	pyDictMaxMerge = 256
)

// pyDictObj is the object cell of the exact dict d.
func pyDictObj(b *kbuild.B, d kbuild.Pair) kbuild.V { return b.And(d.Payload, b.Const(0xffffffff)) }

// pyDictGrows declines when the dict of object cell obj is watched (py/runtime dictGrew), where a key
// added would move the watched-dict epoch on.
func pyDictGrows(b *kbuild.B, obj kbuild.V) {
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(uint64(value.ObjAppendProto)))), b.Decline)
}

// pyTableMeta is dict table t's keys meta word (value.PyKeysGeneral), in the pad after its buckets.
func pyTableMeta(b *kbuild.B, t kbuild.V) kbuild.V { return b.Load32(pyTableData(b, t), -4) }

func pySetTableMeta(b *kbuild.B, t, m kbuild.V) { b.Store32(pyTableData(b, t), -4, m) }

// pyTableUnicode is whether dict table t has unicode keys that are not the empty keys, where a key
// not an exact str makes py/runtime dictPrepare resize the table before its lookup.
func pyTableUnicode(b *kbuild.B, t kbuild.V) kbuild.C {
	return b.Zero(b.And(pyTableMeta(b, t), b.Const(uint64(value.PyKeysGeneral|value.PyKeysEmpty))))
}

// pyKindBit is the meta kind of a table whose first key is of kind k: general unless an exact str.
func pyKindBit(b *kbuild.B, k kbuild.V) kbuild.V {
	g := b.Var(b.Const(uint64(value.PyKeysGeneral)))
	b.If(b.Eq(k, b.Const(value.KindString)), func() { g.Set(b.Const(0)) })
	return g.Get()
}

// pyTableNoRoom is dk_usable <= 0 of dict table t, not the empty keys, used entries in: its entries
// and the slots popitem took reach its capacity.
func pyTableNoRoom(b *kbuild.B, t, used kbuild.V) kbuild.C {
	lost := b.ShrU(pyTableMeta(b, t), value.PyKeysLostShift)
	return b.GeU(b.Add(used, lost), b.Load32(t, cellBody+value.HTDataCapOff))
}

// pyTableEach runs body with each live entry of dict table t below n.
func pyTableEach(b *kbuild.B, t, n kbuild.V, body func(ent kbuild.V)) {
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		ent := pyTableEntry(b, t, i.Get())
		b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindMissing)), func() { body(ent) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

// pyAllOutlive declines unless every reference each visits can be let go of with no death, a value
// visited twice counted twice: each counted one fewer, then all counted back, so the counts are
// as they were whether it declines or not.
func pyAllOutlive(b *kbuild.B, each func(visit func(k, p kbuild.V))) {
	fail := b.Var(b.Const(0))
	counted := func(k, p kbuild.V, then func(w kbuild.V)) {
		b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
			w := b.Load64(p, -mem.CellPrefixSize)
			b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() { then(w) })
		})
	}
	each(func(k, p kbuild.V) {
		counted(k, p, func(w kbuild.V) {
			b.If(b.LtU(w, b.Const(2*PyRCOne)), func() { fail.Set(b.Const(1)) })
			b.Store64(p, -mem.CellPrefixSize, b.Sub(w, b.Const(PyRCOne)))
		})
	})
	each(func(k, p kbuild.V) {
		counted(k, p, func(w kbuild.V) { b.Store64(p, -mem.CellPrefixSize, b.Add(w, b.Const(PyRCOne))) })
	})
	b.If(b.NonZero(fail.Get()), b.Decline)
}

// pyReleaseEach lets go of one reference to each value each visits, at most n of them, as py/runtime
// decRef does: a count above one goes down in place; in a run from the builtin's Go entry a reference
// that may be its object's last goes on the owed log, which the Go entry lets go of after the run, so
// the death is Go's; any other run declines first (pyAllOutlive), with nothing changed.
func pyReleaseEach(b *kbuild.B, n kbuild.V, each func(visit func(k, p kbuild.V))) {
	b.IfElse(b.InGo(), func() {
		b.If(b.GtU(n, b.Load64(b.Const(0), int32(mem.HdrCoreOwedCap))), func() { b.Owe(n) })
	}, func() { pyAllOutlive(b, each) })
	each(func(k, p kbuild.V) {
		b.If(b.And2(b.NonZero(p), pyCountedKind(b, k)), func() {
			w := b.Load64(p, -mem.CellPrefixSize)
			b.If(b.Zero(b.And(w, b.Const(PyRCImmortal))), func() {
				b.IfElse(b.GeU(w, b.Const(2*PyRCOne)), func() {
					b.Store64(p, -mem.CellPrefixSize, b.Sub(w, b.Const(PyRCOne)))
				}, func() { pyOwe(b, k, p) })
			})
		})
	})
}

// pyOwe puts the value of kind k and payload p on the owed log, which has room for it.
func pyOwe(b *kbuild.B, k, p kbuild.V) {
	w := b.Load64(b.Const(0), int32(mem.HdrCoreOwed))
	at := b.Add(b.Zext32(w), b.Shl(b.ShrU(w, 32), 4))
	b.Store64(at, 0, k)
	b.Store64(at, 8, p)
	b.Store64(b.Const(0), int32(mem.HdrCoreOwed), b.Add(w, b.Const(1<<32)))
}

// pyTableAppend adds the entry of key (kk, kp) and value (vk, vp), of hash h, at index used of dict
// table t, which has room for it, each counted one more, at the head of its bucket's chain
// (heap.HtLink).
func pyTableAppend(b *kbuild.B, t, used, kk, kp, vk, vp, h kbuild.V) {
	ent := pyTableEntry(b, t, used)
	b.Store64(ent, 0, kk)
	b.Store64(ent, 8, kp)
	b.Store64(ent, 16, vk)
	b.Store64(ent, 24, vp)
	b.Store64(ent, int32(value.HTHashedMapStride-8), h)
	pyIncRef(b, kk, b.And(kp, b.Const(0xffffffff)))
	pyIncRef(b, vk, b.And(vp, b.Const(0xffffffff)))
	pyTableLink(b, t, used, h)
	b.Store32(t, cellBody+value.HTSizeOff, b.Add(b.Load32(t, cellBody+value.HTSizeOff), b.Const(1)))
}

// pyTableLink puts entry used of dict table t, of hash h, at the head of its bucket's chain
// (heap.HtLink), the used count past it.
func pyTableLink(b *kbuild.B, t, used, h kbuild.V) {
	head := b.Add(t, b.Add(b.Shl(b.And(h, b.Sub(b.Load32(t, cellBody+value.HTBucketCntOff), b.Const(1))), 2), b.Const(cellBody+value.HTHeaderSize)))
	chains := b.Add(pyTableData(b, t), b.Mul(b.Load32(t, cellBody+value.HTDataCapOff), b.Const(uint64(value.HTHashedMapStride))))
	b.Store32(b.Add(chains, b.Shl(used, 2)), 0, b.Load32(head, 0))
	b.Store32(head, 0, used)
	b.Store32(t, cellBody+value.HTUsedOff, b.Add(used, b.Const(1)))
}

// pyTableRemove leaves entry ent of dict table t a tombstone (py/runtime dictDelete): its key
// Missing, its value undefined, the size one less. The caller lets go of what it held.
func pyTableRemove(b *kbuild.B, t, ent kbuild.V) {
	b.Store64(ent, 0, b.Const(value.KindMissing))
	b.Store64(ent, 8, b.Const(0))
	b.Store64(ent, 16, b.Const(value.KindUndefined))
	b.Store64(ent, 24, b.Const(0))
	b.Store32(t, cellBody+value.HTSizeOff, b.Sub(b.Load32(t, cellBody+value.HTSizeOff), b.Const(1)))
}

// pyDictClear is dict.clear() of an exact dict: every key and value let go of (none may die: a
// death's __del__ is Go's), the dict left the empty keys, as py/runtime's clear leaves it with a new
// table: the smallest table emptied in place, a bigger one emptied and replaced by a fresh one of the
// empty keys, the old one left behind (pyLeftBehind) to the collector.
func pyDictClear(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	t := pyDictTable(b, b.Arg(0))
	used := b.Load32(t, cellBody+value.HTUsedOff)
	pyAllOutlive(b, func(visit func(k, p kbuild.V)) {
		pyTableEach(b, t, used, func(ent kbuild.V) {
			visit(b.Load64(ent, 0), b.Load32(ent, 8))
			visit(b.Load64(ent, 16), b.Load32(ent, 24))
		})
	})
	big := b.Ne(b.Load32(t, cellBody+value.HTBucketCntOff), b.Const(pyDictMinBuckets))
	nt := b.Var(t)
	b.If(big, func() {
		bc, dataCap := b.Const(pyDictMinBuckets), b.Const(pyDictMinBuckets*2/3)
		ttotal := pyTableTotal(b, bc, dataCap)
		nt.Set(pyNewTable(b, pyBlocks(b, ttotal)[0], ttotal, bc, dataCap, b.Const(uint64(value.PyKeysEmpty)), b.Const(0)))
	})
	pyTableEach(b, t, used, func(ent kbuild.V) {
		pyDropRef(b, b.Load64(ent, 0), b.Load32(ent, 8))
		pyDropRef(b, b.Load64(ent, 16), b.Load32(ent, 24))
		pyTableRemove(b, t, ent)
	})
	b.IfElse(big, func() {
		b.Store32(pyDictObj(b, b.Arg(0)), objCell, nt.Get())
		pyLeftBehind(b, t)
	}, func() {
		pyTableBuckets(b, t)
		b.Store32(t, cellBody+value.HTUsedOff, b.Const(0))
		b.Store32(t, cellBody+value.HTSizeOff, b.Const(0))
		pySetTableMeta(b, t, b.Const(uint64(value.PyKeysEmpty)))
	})
	b.AnswerKind(model.KNone, b.Const(0))
}

// pyTableBuckets empties every bucket of dict table t, eight at a time: a table has at least
// pyDictMinBuckets, a power of two.
func pyTableBuckets(b *kbuild.B, t kbuild.V) {
	p := b.Var(b.Add(t, b.Const(cellBody+value.HTHeaderSize)))
	end := b.Add(p.Get(), b.Shl(b.Load32(t, cellBody+value.HTBucketCntOff), 2))
	empty := b.Const(uint64(value.HTEmpty)<<32 | uint64(value.HTEmpty))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(p.Get(), end), l.Break)
		for off := int32(0); off < 4*pyDictMinBuckets; off += 8 {
			b.Store64(p.Get(), off, empty)
		}
		p.Set(b.Add(p.Get(), b.Const(4*pyDictMinBuckets)))
	})
}

// pyDictCopy is dict.copy() of an exact dict (PyDict_Copy): an empty one a fresh dict, one at least
// two thirds live (2*used <= 3*size+2) a clone of its table, holes, chains and meta included, each
// live key and value counted one more; any other declines. The answer is a fresh dict of count zero
// (the template counts it), its birth logged.
func pyDictCopy(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(1)), b.Decline)
	src := pyDictTable(b, b.Arg(0))
	n := b.Load32(src, cellBody+value.HTSizeOff)
	used := b.Load32(src, cellBody+value.HTUsedOff)
	b.If(b.GtU(used, b.Const(pyDictMaxCopy)), b.Decline)
	b.If(b.Zero(n), func() {
		obj, _ := pyNewDict(b, b.Const(pyDictMinBuckets), b.Const(pyDictMinBuckets*2/3), b.Const(uint64(value.PyKeysEmpty)), b.Const(0))
		b.AnswerKind(model.KDict, obj)
	})
	b.If(b.GtU(b.Shl(used, 1), b.Add(b.Mul(n, b.Const(3)), b.Const(2))), b.Decline)
	ttotal := pyTableTotal(b, b.Load32(src, cellBody+value.HTBucketCntOff), b.Load32(src, cellBody+value.HTDataCapOff))
	obj, _ := pyNewDictOf(b, ttotal, func(blk kbuild.V) kbuild.V { return pyCloneTable(b, src, used, ttotal, blk) })
	b.AnswerKind(model.KDict, obj)
}

// pyCloneTable is a copy of dict table src, of used entries, in a block of its size
// (clone_combined_dict_keys): its geometry, holes, chains and meta, each live key and value counted
// one more. The copy runs in words to the end of the chains, rounded up: a table's size is a multiple
// of 8.
func pyCloneTable(b *kbuild.B, src, used, ttotal, blk kbuild.V) kbuild.V {
	b.Store64(blk, 0, b.Const(uint64(mem.TagPrefix)))
	t := b.Add(blk, b.Const(mem.CellPrefixSize))
	b.Store64(t, 0, b.Or(b.Shl(b.Sub(ttotal, b.Const(mem.CellPrefixSize)), 32), b.Const(uint64(value.TagMapTable))))
	end := b.Add(pyTableData(b, src), b.Mul(b.Load32(src, cellBody+value.HTDataCapOff), b.Const(uint64(value.HTHashedMapStride+4))))
	off := b.Var(b.Const(cellBody))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(b.Add(src, off.Get()), end), l.Break)
		b.Store64(b.Add(t, off.Get()), 0, b.Load64(b.Add(src, off.Get()), 0))
		off.Set(b.Add(off.Get(), b.Const(8)))
	})
	pyTableEach(b, t, used, func(ent kbuild.V) {
		pyIncRef(b, b.Load64(ent, 0), b.Load32(ent, 8))
		pyIncRef(b, b.Load64(ent, 16), b.Load32(ent, 24))
	})
	return t
}

// pyNewDict is a fresh exact dict, empty, its birth logged, as py/runtime newDict and newKeys make
// one: its object cell and its table of bc buckets, room for dataCap entries and meta m, the entries
// from keep on holes (pyNewTable). It declines
// before any write without room in the births log or the buffer; nothing may decline after it.
func pyNewDict(b *kbuild.B, bc, dataCap, m, keep kbuild.V) (obj, t kbuild.V) {
	ttotal := pyTableTotal(b, bc, dataCap)
	return pyNewDictOf(b, ttotal, func(blk kbuild.V) kbuild.V { return pyNewTable(b, blk, ttotal, bc, dataCap, m, keep) })
}

// pyNewDictOf is pyNewDict of the table fill makes in a block of ttotal bytes.
func pyNewDictOf(b *kbuild.B, ttotal kbuild.V, fill func(blk kbuild.V) kbuild.V) (obj, t kbuild.V) {
	pyBirthRoom(b, 1)
	blocks := pyBlocks(b, b.Const(pyListObjTotal), ttotal)
	t = fill(blocks[1])
	b.Store64(blocks[0], 0, b.Const(uint64(mem.TagPrefix)))
	obj = b.Add(blocks[0], b.Const(mem.CellPrefixSize))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32))
	b.Store64(obj, cellBody, b.Const(0))
	b.Store64(obj, cellBody+value.ObjNextOff, b.Const(0))
	b.Store64(obj, cellBody+value.ObjInternalOff, t)
	pyLogBirth(b, obj)
	return obj, t
}

// pyTableTotal is the block size of a dict table of bc buckets and room for dataCap entries
// (heap.NewHashTable's cell).
func pyTableTotal(b *kbuild.B, bc, dataCap kbuild.V) kbuild.V {
	dataOff := b.And(b.Add(b.Shl(bc, 2), b.Const(value.HTHeaderSize+7)), b.Const(^uint64(7)))
	dataBytes := b.Mul(dataCap, b.Const(uint64(value.HTHashedMapStride+4)))
	body := b.Add(b.Add(dataOff, dataBytes), b.Const(mem.CellHeaderSize+7))
	return b.Add(b.And(body, b.Const(^uint64(7))), b.Const(mem.CellPrefixSize))
}

// pyNewTable is an empty dict table in block blk of ttotal bytes (pyTableTotal): bc buckets, room
// for dataCap entries, meta m, the entries from keep on holes (those below are the caller's to
// write before it answers). Nothing counts or logs it: its dict holds it.
func pyNewTable(b *kbuild.B, blk, ttotal, bc, dataCap, m, keep kbuild.V) kbuild.V {
	b.Store64(blk, 0, b.Const(uint64(mem.TagPrefix)))
	t := b.Add(blk, b.Const(mem.CellPrefixSize))
	b.Store64(t, 0, b.Or(b.Shl(b.Sub(ttotal, b.Const(mem.CellPrefixSize)), 32), b.Const(uint64(value.TagMapTable))))
	b.Store32(t, cellBody+value.HTSizeOff, b.Const(0))
	b.Store32(t, cellBody+value.HTUsedOff, b.Const(0))
	b.Store32(t, cellBody+value.HTDataCapOff, dataCap)
	b.Store32(t, cellBody+value.HTBucketCntOff, bc)
	b.Store32(t, cellBody+value.HTStrideOff, b.Const(uint64(value.HTHashedMapStride)))
	pyTableBuckets(b, t)
	pySetTableMeta(b, t, m)
	p := b.Var(pyTableEntry(b, t, keep))
	end := pyTableEntry(b, t, dataCap)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(p.Get(), end), l.Break)
		for off := int32(0); off < int32(value.HTHashedMapStride); off += 8 {
			b.Store64(p.Get(), off, b.Const(0))
		}
		p.Set(b.Add(p.Get(), b.Const(uint64(value.HTHashedMapStride))))
	})
	return t
}

// pyKeysBuckets is 1 << calculate_log2_keysize(minsize), the bit-length form 64-bit builds compile.
func pyKeysBuckets(b *kbuild.B, minsize kbuild.V) kbuild.V {
	top := b.Or(b.Sub(b.Or(minsize, b.Const(pyDictMinBuckets)), b.Const(1)), b.Const(pyDictMinBuckets-1))
	bc := b.Var(b.Const(pyDictMinBuckets))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(bc.Get(), top), l.Break)
		bc.Set(b.Shl(bc.Get(), 1))
	})
	return bc.Get()
}

// pyDictResize is dictresize of exact dict obj, of table t, to the buckets
// calculate_log2_keysize(minsize) gives (py/runtime dictResize): the live entries in order in a
// fresh table, each chained anew, the kind kept, no slots lost; the old table, whose references
// moved, left behind (pyLeftBehind) to the collector. It answers the new table. A table past pyDictMaxCopy entries
// declines, as does no room for the new one, before any write; nothing may decline after it.
func pyDictResize(b *kbuild.B, obj, t, minsize kbuild.V) kbuild.V {
	used := b.Load32(t, cellBody+value.HTUsedOff)
	b.If(b.GtU(used, b.Const(pyDictMaxCopy)), b.Decline)
	bc := pyKeysBuckets(b, minsize)
	dataCap := b.DivU(b.Shl(bc, 1), b.Const(3))
	ttotal := pyTableTotal(b, bc, dataCap)
	nt := pyNewTable(b, pyBlocks(b, ttotal)[0], ttotal, bc, dataCap, b.And(pyTableMeta(b, t), b.Const(uint64(value.PyKeysGeneral))),
		b.Load32(t, cellBody+value.HTSizeOff))
	pyTableEach(b, t, used, func(ent kbuild.V) {
		at := pyTableEntry(b, nt, b.Load32(nt, cellBody+value.HTUsedOff))
		for off := int32(0); off < int32(value.HTHashedMapStride); off += 8 {
			b.Store64(at, off, b.Load64(ent, off))
		}
		pyTableLink(b, nt, b.Load32(nt, cellBody+value.HTUsedOff), pyTableHash(b, ent))
	})
	b.Store32(nt, cellBody+value.HTSizeOff, b.Load32(nt, cellBody+value.HTUsedOff))
	b.Store32(obj, objCell, nt)
	pyLeftBehind(b, t)
	return nt
}

// pyDictMinBuckets is DK_SIZE of the empty keys and of PyDict_LOG_MINSIZE.
const pyDictMinBuckets = 8

// PyBuildDictMax bounds the pairs of a dict display jitcore's PyBuildDict builds.
const PyBuildDictMax = 8

// pyBuildDict is a dict display {k0: v0, k1: v1, ...} of its arguments' pairs, at most
// PyBuildDictMax, each key one pyItemHash hashes: a fresh dict of them in order, each counted one
// more, as py/runtime's OpPyBuildDict builds it (_PyDict_FromItems): up to 5 pairs in the smallest
// table, kind by the first key, a str first and a later key not a str declining (Go resizes at that
// key); 6 to 8 pairs in a table of 16 buckets, unicode when every key is a str. Two keys under one
// hash (one key twice, or 1 and True) decline, as any other key does: Go's insert asks __eq__.
func pyBuildDict(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Or2(b.NonZero(b.And(argc, b.Const(1))), b.GtU(argc, b.Const(2*PyBuildDictMax))), b.Decline)
	n := b.ShrU(argc, 1)
	allStr := b.Var(b.Const(1))
	for i := range PyBuildDictMax {
		b.If(b.GtU(n, b.Const(uint64(i))), func() {
			b.If(b.Ne(b.Arg(2*i).Kind, b.Const(value.KindString)), func() { allStr.Set(b.Const(0)) })
		})
	}
	b.If(b.And2(b.LeU(n, b.Const(5)), b.Zero(allStr.Get())), func() {
		b.If(b.NonZero(n), func() {
			b.If(b.Eq(b.Arg(0).Kind, b.Const(value.KindString)), b.Decline)
		})
	})
	hs := make([]*kbuild.Var, PyBuildDictMax)
	for i := range PyBuildDictMax {
		hs[i] = b.Var(b.Const(0))
		b.If(b.GtU(n, b.Const(uint64(i))), func() {
			k := b.Arg(2 * i)
			h := pyItemHash(b, k.Kind, k.Payload)
			for j := range i {
				b.If(b.Eq(hs[j].Get(), h), b.Decline)
			}
			hs[i].Set(h)
		})
	}
	bc, dataCap := b.Var(b.Const(16)), b.Var(b.Const(10))
	m := b.Var(b.Const(uint64(value.PyKeysGeneral)))
	b.If(b.NonZero(allStr.Get()), func() { m.Set(b.Const(0)) })
	b.If(b.LeU(n, b.Const(5)), func() {
		bc.Set(b.Const(pyDictMinBuckets))
		dataCap.Set(b.Const(5))
		b.If(b.Zero(n), func() { m.Set(b.Const(uint64(value.PyKeysEmpty))) })
	})
	obj, t := pyNewDict(b, bc.Get(), dataCap.Get(), m.Get(), n)
	for i := range PyBuildDictMax {
		b.If(b.GtU(n, b.Const(uint64(i))), func() {
			k, v := b.Arg(2*i), b.Arg(2*i+1)
			pyTableAppend(b, t, b.Const(uint64(i)), k.Kind, k.Payload, v.Kind, v.Payload, hs[i].Get())
		})
	}
	b.AnswerKind(model.KDict, obj)
}

// pyDictStore is d[k] = v of an exact dict, for the store template, answering None: a key found
// gets the value, the old one let go of (none may die), and a key not found is added at the end when
// the table has room (the empty keys taking the key's kind) and the dict is not watched. A key not a
// str declines before its lookup in a unicode table, which Go resizes first.
func pyDictStore(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(3)), b.Decline)
	v := b.Arg(2)
	b.If(b.And2(pyTableUnicode(b, pyDictTable(b, b.Arg(0))), b.Ne(b.Arg(1).Kind, b.Const(value.KindString))), b.Decline)
	pyDictLookup(b, func(ent kbuild.V) {
		ok, op := b.Load64(ent, 16), b.And(b.Load64(ent, 24), b.Const(0xffffffff))
		pyOutlives(b, ok, op)
		pyIncRef(b, v.Kind, b.And(v.Payload, b.Const(0xffffffff)))
		b.Store64(ent, 16, v.Kind)
		b.Store64(ent, 24, v.Payload)
		pyDropRef(b, ok, op)
		b.Answer(b.Const(model.KNone), b.Const(0))
	})
	pyDictGrows(b, pyDictObj(b, b.Arg(0)))
	t := b.Var(pyDictTable(b, b.Arg(0)))
	b.IfElse(b.NonZero(b.And(pyTableMeta(b, t.Get()), b.Const(uint64(value.PyKeysEmpty)))), func() {
		pySetTableMeta(b, t.Get(), pyKindBit(b, b.Arg(1).Kind))
	}, func() { pyDictRoom(b, pyDictObj(b, b.Arg(0)), t) })
	pyTableAppend(b, t.Get(), b.Load32(t.Get(), cellBody+value.HTUsedOff), b.Arg(1).Kind, b.Arg(1).Payload, v.Kind, v.Payload, pyKeyHash(b))
	b.Answer(b.Const(model.KNone), b.Const(0))
}

// pyDictRoom is insertdict's insertion_resize(mp, 1) for exact dict obj of table t, not the empty
// keys: a table of no usable entry resized for GROWTH_RATE (three times its size), its kind kept.
func pyDictRoom(b *kbuild.B, obj kbuild.V, t *kbuild.Var) {
	b.If(pyTableNoRoom(b, t.Get(), b.Load32(t.Get(), cellBody+value.HTUsedOff)), func() {
		t.Set(pyDictResize(b, obj, t.Get(), b.Mul(b.Load32(t.Get(), cellBody+value.HTSizeOff), b.Const(3))))
	})
}

// pyDictMergeRoom makes room in exact dict obj's table t for n keys added one at a time, as
// insertdict's insertion_resize makes it on the way (py/runtime dictMerge stores each): the table
// resized once, to the buckets the last of those resizes gives. The entries come out the same: a
// resize keeps the live ones in order, and the keys added after it are appended in order.
func pyDictMergeRoom(b *kbuild.B, obj kbuild.V, t *kbuild.Var, n kbuild.V) {
	tt := t.Get()
	size, used := b.Var(b.Load32(tt, cellBody+value.HTSizeOff)), b.Var(b.Load32(tt, cellBody+value.HTUsedOff))
	lost, dataCap := b.Var(b.ShrU(pyTableMeta(b, tt), value.PyKeysLostShift)), b.Var(b.Load32(tt, cellBody+value.HTDataCapOff))
	resized, minsize := b.Var(b.Const(0)), b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		b.If(b.GeU(b.Add(used.Get(), lost.Get()), dataCap.Get()), func() {
			ms := b.Mul(size.Get(), b.Const(3))
			resized.Set(b.Const(1))
			minsize.Set(ms)
			dataCap.Set(b.DivU(b.Shl(pyKeysBuckets(b, ms), 1), b.Const(3)))
			used.Set(size.Get())
			lost.Set(b.Const(0))
		})
		used.Set(b.Add(used.Get(), b.Const(1)))
		size.Set(b.Add(size.Get(), b.Const(1)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.NonZero(resized.Get()), func() { t.Set(pyDictResize(b, obj, tt, minsize.Get())) })
}

// pyDictUpdate is dict.update(other) of an exact dict by an exact dict, in other's order: a key found
// gets other's value (the old one let go of; none may die), a key not found is added at the end. It
// declines before any write unless every key is found or added with no __eq__ to call: no stored key
// under its hash that pyTableFind leaves to __eq__, and no two of other's keys under one hash but
// strs; the keys added fit the table, and a dict that gains keys is not watched.
func pyDictUpdate(b *kbuild.B) { pyDictUpdateBy(b, false) }

// pyDictMerge is a call's **other (OpPyDictMerge, py/runtime dictMerge) of an exact dict into the
// keywords dict: pyDictUpdate, other's keys all strs and none in the dict yet; a repeated one
// (TypeError) and a key not a str decline.
func pyDictMerge(b *kbuild.B) { pyDictUpdateBy(b, true) }

func pyDictUpdateBy(b *kbuild.B, merge bool) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	tv := b.Var(pyDictTable(b, b.Arg(0)))
	t := tv.Get()
	src := pyDictTable(b, b.Arg(1))
	sUsed := b.Load32(src, cellBody+value.HTUsedOff)
	b.If(b.GtU(sUsed, b.Const(pyDictMaxMerge)), b.Decline)
	// dict_merge: an empty target and a clean source (py/runtime dictCleanForMerge) is a clone of the
	// source's table. A call's ** stores each key (py/runtime dictMerge), as CPython's keywords dict.
	cloneEmpty := func() {
		sSize := b.Load32(src, cellBody+value.HTSizeOff)
		sBc := b.Load32(src, cellBody+value.HTBucketCntOff)
		b.If(b.And2(b.Zero(b.Load32(t, cellBody+value.HTSizeOff)), b.NonZero(sSize), b.Eq(sUsed, sSize),
			b.Or2(b.Eq(sBc, b.Const(pyDictMinBuckets)), b.LtU(sBc, b.Mul(sSize, b.Const(3))))), func() {
			obj := pyDictObj(b, b.Arg(0))
			pyDictGrows(b, obj)
			ttotal := pyTableTotal(b, sBc, b.Load32(src, cellBody+value.HTDataCapOff))
			b.Store32(obj, objCell, pyCloneTable(b, src, sUsed, ttotal, pyBlocks(b, ttotal)[0]))
			pyLeftBehind(b, t)
			b.AnswerKind(model.KNone, b.Const(0))
		})
	}
	if !merge {
		cloneEmpty()
		// dict_merge: an empty target cloneEmpty does not take merges into a resized table, and a
		// unicode target meeting a key not a str resizes before its lookup: both Go's. A target whose capacity is
		// under the source's size, which resizes first, fails the room check below: the keys added
		// and the keys the target holds are at least the source's.
		b.If(b.Zero(b.Load32(t, cellBody+value.HTSizeOff)), b.Decline)
		b.If(pyTableUnicode(b, t), func() {
			pyTableEach(b, src, sUsed, func(ent kbuild.V) {
				b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindString)), b.Decline)
			})
		})
	}
	limit := b.Var(b.Load32(t, cellBody+value.HTUsedOff))
	// find runs hit with the target's entry of src's entry ent, or miss. The walks that write may meet
	// the entries added before them, which they pass over: they may walk pyDictMaxMerge more.
	steps := uint64(pyMaxChainSteps - pyDictMaxMerge)
	find := func(ent kbuild.V, hit func(at kbuild.V), miss func()) {
		got := b.Var(b.Const(0))
		pyTableFindN(b, tv.Get(), b.Load64(ent, 0), b.Load64(ent, 8), pyTableHash(b, ent), limit.Get(), steps, func(at kbuild.V) {
			got.Set(b.Const(1))
			hit(at)
		})
		b.If(b.Zero(got.Get()), miss)
	}
	if merge {
		pyTableEach(b, src, sUsed, func(ent kbuild.V) {
			b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindString)), b.Decline)
			find(ent, func(kbuild.V) { b.Decline() }, func() {})
		})
	}
	from := func() kbuild.V { return src }
	// Two of other's keys under one hash, either not a str: adding the second would call __eq__.
	pyTableEach(b, src, sUsed, func(ent kbuild.V) {
		b.If(b.Ne(b.Load64(ent, 0), b.Const(value.KindString)), func() {
			h := pyTableHash(b, ent)
			s := from()
			i := b.Var(b.Load32(b.Add(s, b.Shl(b.And(h, b.Sub(b.Load32(s, cellBody+value.HTBucketCntOff), b.Const(1))), 2)), cellBody+value.HTHeaderSize))
			n := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(i.Get(), b.Const(uint64(value.HTEmpty))), l.Break)
				e := pyTableEntry(b, from(), i.Get())
				b.If(b.And2(b.Eq(pyTableHash(b, e), h), b.Ne(b.Load64(e, 0), b.Const(value.KindMissing))), func() {
					n.Set(b.Add(n.Get(), b.Const(1)))
				})
				i.Set(pyTableNext(b, from(), i.Get()))
			})
			b.If(b.GtU(n.Get(), b.Const(1)), b.Decline)
		})
	})
	added := b.Var(b.Const(0))
	replaced := func(visit func(k, p kbuild.V)) {
		pyTableEach(b, src, sUsed, func(ent kbuild.V) {
			find(ent, func(at kbuild.V) {
				b.If(b.Or2(b.Ne(b.Load64(at, 16), b.Load64(ent, 16)), b.Ne(b.Load64(at, 24), b.Load64(ent, 24))), func() {
					visit(b.Load64(at, 16), b.Load32(at, 24))
				})
			}, func() {})
		})
	}
	pyAllOutlive(b, replaced)
	pyTableEach(b, src, sUsed, func(ent kbuild.V) {
		find(ent, func(kbuild.V) {}, func() { added.Set(b.Add(added.Get(), b.Const(1))) })
	})
	b.If(b.NonZero(added.Get()), func() {
		pyDictGrows(b, pyDictObj(b, b.Arg(0)))
		if merge {
			pyDictMergeRoom(b, pyDictObj(b, b.Arg(0)), tv, added.Get())
			limit.Set(b.Load32(tv.Get(), cellBody+value.HTUsedOff))
			// The empty keys (a fresh keywords dict) take the str kind of the first key added.
			b.If(b.NonZero(b.And(pyTableMeta(b, tv.Get()), b.Const(uint64(value.PyKeysEmpty)))), func() {
				pySetTableMeta(b, tv.Get(), b.Const(0))
			})
		} else {
			lost := b.ShrU(pyTableMeta(b, t), value.PyKeysLostShift)
			b.If(b.GtU(b.Add(b.Add(limit.Get(), added.Get()), lost), b.Load32(t, cellBody+value.HTDataCapOff)), b.Decline)
		}
	})
	steps = pyMaxChainSteps
	pyTableEach(b, src, sUsed, func(ent kbuild.V) {
		find(ent, func(at kbuild.V) {
			b.If(b.Or2(b.Ne(b.Load64(at, 16), b.Load64(ent, 16)), b.Ne(b.Load64(at, 24), b.Load64(ent, 24))), func() {
				vk, vp := b.Load64(ent, 16), b.Load64(ent, 24)
				pyIncRef(b, vk, b.And(vp, b.Const(0xffffffff)))
				pyDropRef(b, b.Load64(at, 16), b.Load32(at, 24))
				b.Store64(at, 16, vk)
				b.Store64(at, 24, vp)
			})
		}, func() {
			pyTableAppend(b, tv.Get(), b.Load32(tv.Get(), cellBody+value.HTUsedOff), b.Load64(ent, 0), b.Load64(ent, 8),
				b.Load64(ent, 16), b.Load64(ent, 24), pyTableHash(b, ent))
		})
	})
	b.AnswerKind(model.KNone, b.Const(0))
}
