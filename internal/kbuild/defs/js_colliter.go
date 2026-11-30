package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "MapIteratorNext", Core: true, JS: []kbuild.Binding{{Holder: "%MapIteratorPrototype%", Name: "next"}},
		Build: func(b *kbuild.B) { collectionIteratorNext(b, true) }})
	kbuild.Register(kbuild.Def{Name: "SetIteratorNext", Core: true, JS: []kbuild.Binding{{Holder: "%SetIteratorPrototype%", Name: "next"}},
		Build: func(b *kbuild.B) { collectionIteratorNext(b, false) }})
}

// The kinds of a Map or Set Iterator, as collectionIterator stores them.
const (
	collIterKeys = iota
	collIterValues
	collIterEntries
)

// collectionIteratorNext is %MapIteratorPrototype%.next() (isMap) or %SetIteratorPrototype%.next():
// the result of the key, the value or both of the first live entry from the iterator's index, the
// index moved past it; at the table's used bound the result done, the iterator then over undefined.
// The iterator's first three entries are the private ones collectionIterator adds (slotBoxes): any
// other object is the Go builtin's, which throws.
// The index moves only once the result is made, so a kernel run again for room yields the same entry.
func collectionIteratorNext(b *kbuild.B, isMap bool) {
	which := uint64(coreout.WholeSetIteratorNext)
	keys := int32(mem.HdrCollIterKeys + 12)
	if isMap {
		which, keys = coreout.WholeMapIteratorNext, mem.HdrCollIterKeys
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	t := b.Recv()
	slots := slotBoxes(b, t, keys, 3, other)
	targetBox, idxBox, kindBox := slots[0], slots[1], slots[2]
	undefined := kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
	answerDone := func() {
		b.AnswerKind(value.KindObject, newResult(b, value.ResultIter, undefined, kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(1)}))
	}
	b.If(b.Ne(b.Load64(idxBox, cellBody), b.Const(value.KindNumber)), other)
	b.If(b.Ne(b.Load64(kindBox, cellBody), b.Const(value.KindNumber)), other)
	b.If(b.NotC(isObjectKind(b, b.Load64(targetBox, cellBody))), answerDone)
	table := b.Load32(objRef(b, b.Load64(targetBox, cellBody+8)), cellBody+value.ObjInternalOff)
	b.If(b.Zero(table), answerDone)
	data := b.Add(table, b.Add(b.Const(cellBody), b.And(b.Add(b.Const(value.HTHeaderSize+7), b.Shl(b.Load32(table, cellBody+value.HTBucketCntOff), 2)), b.Const(^uint64(7)))))
	used := b.Load32(table, cellBody+value.HTUsedOff)
	stride := b.Load32(table, cellBody+value.HTStrideOff)
	kind := b.F2I(b.Load64(kindBox, cellBody+8))
	idx := b.Var(b.F2I(b.Load64(idxBox, cellBody+8)))
	from := pollFrom(b, idx.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(idx.Get(), used), l.Break)
		e := b.Add(data, b.Mul(idx.Get(), stride))
		b.If(b.Ne(b.Load64(e, 0), b.Const(value.KindMissing)), func() {
			key := kbuild.Pair{Kind: b.Load64(e, 0), Payload: b.Load64(e, 8)}
			val := key
			if isMap {
				val = kbuild.Pair{Kind: b.Load64(e, 16), Payload: b.Load64(e, 24)}
			}
			notDone := kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(0)}
			step := func(r kbuild.V) {
				b.Store64(idxBox, cellBody, b.Const(value.KindNumber))
				b.Store64(idxBox, cellBody+8, b.I2F(b.Add(idx.Get(), b.Const(1))))
				b.AnswerKind(value.KindObject, r)
			}
			b.If(b.Eq(kind, b.Const(collIterKeys)), func() { step(newResult(b, value.ResultIter, key, notDone)) })
			b.If(b.Eq(kind, b.Const(collIterValues)), func() { step(newResult(b, value.ResultIter, val, notDone)) })
			step(newResult(b, value.ResultIter, newPair(b, key, val), notDone))
		})
		idx.Set(b.Add(idx.Get(), b.Const(1)))
		pollEvery(b, idx.Get(), from)
	})
	b.Store64(idxBox, cellBody, b.Const(value.KindNumber))
	b.Store64(idxBox, cellBody+8, b.I2F(used))
	b.Store64(targetBox, cellBody, b.Const(value.KindUndefined))
	b.Store64(targetBox, cellBody+8, b.Const(0))
	answerDone()
}

// slotBoxes are the boxes of the first n entries of object t when they are the private ones
// newSlotsObject adds, named by the u32 header words from keys; otherwise other runs (and ends the
// path). t is any operand.
func slotBoxes(b *kbuild.B, t kbuild.Pair, keys int32, n int, other func()) []kbuild.V {
	b.If(b.Ne(t.Kind, b.Const(value.KindObject)), other)
	it := objRef(b, t.Payload)
	b.If(b.LtU(b.Load32(it, cellBody+value.ObjCountOff), b.Const(uint64(n))), other)
	boxes := make([]kbuild.V, n)
	for i := range boxes {
		e := int32(cellBody + value.ObjEntriesOff + i*value.PropEntrySize)
		b.If(b.Ne(b.Load32(it, e+value.PropNameOff), b.Load32(b.Const(0), keys+int32(4*i))), other)
		b.If(b.Ne(b.And(b.Load32(it, e+value.PropFlagsOff), b.Const(uint64(value.PropPrivate|value.PropDeleted))), b.Const(uint64(value.PropPrivate))), other)
		b.If(b.Ne(b.Load64(it, e+value.PropValueOff), b.Const(value.KindBox)), other)
		boxes[i] = objRef(b, b.Load64(it, e+value.PropValueOff+8))
	}
	return boxes
}

// pairTotal is the bytes a two-element array and an iterator result take.
const pairTotal = exoObjTotal + elemCellBase + 2*16 + (mem.CellHeaderSize+value.ObjEntriesOff+2*value.PropEntrySize+7)&^7

// newPair is a new Array [a, b] as the VM's newArray and setElemAt make it, with room left for the
// iterator result that holds it: a Smi is stored as its Number, and the array is holey unless both
// are plain numbers.
func newPair(b *kbuild.B, a, c kbuild.Pair) kbuild.Pair {
	at := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(at, b.Const(pairTotal)), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(b.Const(pairTotal)) })
	d := newArrayFmt(b, b.Const(2), value.ElemFmtPacked)
	for i, p := range []kbuild.Pair{a, c} {
		k, v := b.Var(p.Kind), b.Var(p.Payload)
		b.If(b.Eq(k.Get(), b.Const(value.KindSmi)), func() {
			k.Set(b.Const(value.KindNumber))
			v.Set(b.I2F(b.Sar(b.Shl(p.Payload, 32), 32)))
		})
		b.If(b.Ne(k.Get(), b.Const(value.KindNumber)), func() {
			b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley)))
		})
		b.Store64(d, elemCellBase+int32(16*i), k.Get())
		b.Store64(d, elemCellBase+int32(16*i)+8, v.Get())
	}
	return kbuild.Pair{Kind: b.Const(value.KindObject), Payload: b.Sub(d, b.Const(exoObjTotal))}
}
