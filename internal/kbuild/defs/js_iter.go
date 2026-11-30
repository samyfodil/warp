package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	var species []kbuild.Binding
	for _, h := range []string{"Array", "Map", "Set", "Promise", "RegExp", "ArrayBuffer", "SharedArrayBuffer", "%TypedArray%"} {
		species = append(species, kbuild.Binding{Holder: h, Name: "get @@species"})
	}
	for _, h := range []string{"Iterator.prototype", "%ArrayIteratorPrototype%", "%StringIteratorPrototype%", "%RegExpStringIteratorPrototype%", "%GeneratorPrototype%"} {
		species = append(species, kbuild.Binding{Holder: h, Name: "@@iterator"})
	}
	kbuild.Register(kbuild.Def{Name: "ReturnThis", Core: true, JS: append(species, kbuild.Binding{Holder: "%AsyncIteratorPrototype%", Name: "@@asyncIterator"}),
		Build: func(b *kbuild.B) {
			t := b.Recv()
			b.Answer(t.Kind, t.Payload)
		}})
	kbuild.Register(kbuild.Def{Name: "ArrayIteratorNext", Core: true, JS: []kbuild.Binding{{Holder: "%ArrayIteratorPrototype%", Name: "next"}},
		Build: arrayIteratorNext})
}

// The kinds of an Array Iterator, as newArrayIterator stores them.
const (
	arrayIterValues = iota
	arrayIterKeys
	arrayIterEntries
)

// arrayIterEntriesTotal is the bytes an entries step allocates: the [index, element] array, then the
// result.
const arrayIterEntriesTotal = exoObjTotal + elemCellBase + 2*16 + (mem.CellHeaderSize+value.ObjEntriesOff+2*value.PropEntrySize+7)&^7

// arrayIteratorNext is %ArrayIteratorPrototype%.next() of an Array Iterator over an Array of
// elements (value.TagElements): the result of the element at its index, its index, or both, the index
// moved on; the result done at the length, the iterator then over undefined. A hole is undefined when
// the array is plain (arrView), as Get makes it. The iterator's first three entries are the private
// ones newArrayIterator adds, in order (mem.HdrArrayIterKeys), each holding its box, inline (an
// exotic object's cell holds one entry): an object made any other way, an iterator over anything
// else and a hole Get would look up are the Go builtin's.
func arrayIteratorNext(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeArrayIteratorNext)) }
	wholeAnswer(b)
	t := b.Recv()
	b.If(b.Ne(t.Kind, b.Const(value.KindObject)), other)
	it := objRef(b, t.Payload)
	size := b.ShrU(b.Load64(it, 0), 32)
	b.If(b.LtU(size, b.Const(mem.CellHeaderSize+value.ObjEntriesOff+3*value.PropEntrySize)), other)
	b.If(b.LtU(b.Load32(it, cellBody+value.ObjCountOff), b.Const(3)), other)
	box := func(i int) kbuild.V {
		e := int32(cellBody + value.ObjEntriesOff + i*value.PropEntrySize)
		b.If(b.Ne(b.Load32(it, e+value.PropNameOff), b.Load32(b.Const(0), mem.HdrArrayIterKeys+int32(4*i))), other)
		b.If(b.Ne(b.And(b.Load32(it, e+value.PropFlagsOff), b.Const(uint64(value.PropPrivate|value.PropDeleted))), b.Const(uint64(value.PropPrivate))), other)
		b.If(b.Ne(b.Load64(it, e+value.PropValueOff), b.Const(value.KindBox)), other)
		return objRef(b, b.Load64(it, e+value.PropValueOff+8))
	}
	arrBox, idxBox, kindBox := box(0), box(1), box(2)
	undefined := kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
	done := func() {
		r := newResult(b, value.ResultIter, undefined, kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(1)})
		b.Store64(arrBox, cellBody, b.Const(value.KindUndefined))
		b.Store64(arrBox, cellBody+8, b.Const(0))
		b.AnswerKind(value.KindObject, r)
	}
	ak := b.Load64(arrBox, cellBody)
	b.If(b.Eq(ak, b.Const(value.KindUndefined)), func() {
		b.AnswerKind(value.KindObject, newResult(b, value.ResultIter, undefined, kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(1)}))
	})
	b.If(b.Ne(ak, b.Const(value.KindObject)), other)
	b.If(b.Ne(b.Load64(idxBox, cellBody), b.Const(value.KindNumber)), other)
	b.If(b.Ne(b.Load64(kindBox, cellBody), b.Const(value.KindNumber)), other)
	v := newArrView(b, b.Load64(arrBox, cellBody+8))
	b.If(b.Zero(v.elems.Get()), other)
	idx := b.F2I(b.Load64(idxBox, cellBody+8))
	kind := b.F2I(b.Load64(kindBox, cellBody+8))
	b.If(b.GeU(idx, b.Load32(v.elems.Get(), cellBody+value.ElemLengthOff)), done)
	s := newArrSlot(b)
	v.load(s, idx)
	b.If(b.Zero(s.ok.Get()), other)
	elem := kbuild.Pair{Kind: s.kind.Get(), Payload: s.pay.Get()}
	index := kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(idx)}
	step := func() {
		b.Store64(idxBox, cellBody, b.Const(value.KindNumber))
		b.Store64(idxBox, cellBody+8, b.I2F(b.Add(idx, b.Const(1))))
	}
	notDone := kbuild.Pair{Kind: b.Const(value.KindBool), Payload: b.Const(0)}
	b.If(b.Eq(kind, b.Const(arrayIterValues)), func() {
		r := newResult(b, value.ResultIter, elem, notDone)
		step()
		b.AnswerKind(value.KindObject, r)
	})
	b.If(b.Eq(kind, b.Const(arrayIterKeys)), func() {
		r := newResult(b, value.ResultIter, index, notDone)
		step()
		b.AnswerKind(value.KindObject, r)
	})
	b.If(b.Ne(kind, b.Const(arrayIterEntries)), other)
	at := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(at, b.Const(arrayIterEntriesTotal)), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(b.Const(arrayIterEntriesTotal)) })
	d := newArrayFmt(b, b.Const(2), value.ElemFmtPacked)
	b.If(b.Ne(elem.Kind, b.Const(value.KindNumber)), func() {
		b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley)))
	})
	b.Store64(d, elemCellBase, index.Kind)
	b.Store64(d, elemCellBase+8, index.Payload)
	b.Store64(d, elemCellBase+16, elem.Kind)
	b.Store64(d, elemCellBase+24, elem.Payload)
	r := newResult(b, value.ResultIter, kbuild.Pair{Kind: b.Const(value.KindObject), Payload: b.Sub(d, b.Const(exoObjTotal))}, notDone)
	step()
	b.AnswerKind(value.KindObject, r)
}
