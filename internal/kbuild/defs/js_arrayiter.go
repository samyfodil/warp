package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	for _, m := range []struct {
		name, method string
		kind         int
		array, ta    uint64
	}{
		{"Values", "values", arrayIterValues, coreout.WholeArrayValues, coreout.WholeTypedArrayValues},
		{"Keys", "keys", arrayIterKeys, coreout.WholeArrayKeys, coreout.WholeTypedArrayKeys},
		{"Entries", "entries", arrayIterEntries, coreout.WholeArrayEntries, coreout.WholeTypedArrayEntries},
	} {
		kbuild.Register(kbuild.Def{Name: "Array" + m.name, Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: m.method}},
			Build: func(b *kbuild.B) { arrayIterator(b, m.kind, m.array) }})
		kbuild.Register(kbuild.Def{Name: "TypedArray" + m.name, Core: true, JS: []kbuild.Binding{{Holder: taHolder, Name: m.method}},
			Build: func(b *kbuild.B) { typedArrayIterator(b, m.kind, m.ta, m.method) }})
	}
}

// arrayIterator is Array.prototype.values, keys or entries: CreateArrayIterator(ToObject(this), kind).
// A primitive this, which ToObject wraps or throws for, is the Go builtin's.
func arrayIterator(b *kbuild.B, kind int, which uint64) {
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { whole(b, which) })
	b.AnswerKind(value.KindObject, newArrayIterator(b, this, kind))
}

// typedArrayIterator is %TypedArray%.prototype.values, keys or entries: ValidateTypedArray(this),
// then CreateArrayIterator(this, kind).
func typedArrayIterator(b *kbuild.B, kind int, which uint64, name string) {
	wholeAnswer(b)
	taValidate(b, which, name)
	b.AnswerKind(value.KindObject, newArrayIterator(b, b.Recv(), kind))
}

// newArrayIterator is a new Array Iterator over the object o, of kind, as the VM's newArrayIterator
// makes it: an object of the running realm's %ArrayIteratorPrototype%, of the capacity the VM gives an
// object of three properties, whose entries are the private ones of mem.HdrArrayIterKeys holding the
// array, the index 0 and the kind.
func newArrayIterator(b *kbuild.B, o kbuild.Pair, kind int) kbuild.V {
	return newSlotsObject(b, value.IterProtoArray, int32(value.PlainBodySize(value.PlainCap(3))), mem.HdrArrayIterKeys,
		o, kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(0)},
		kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(fbits(float64(kind)))})
}

const slotBoxTotal = int32(mem.CellHeaderSize+value.BoxBodySize+7) &^ 7

// newSlotsObject is a new object of the running realm's iterator prototype proto (value.IterProto*),
// of body bytes, whose entries are private ones, as addPrivate makes them: the i-th named by the u32
// at header word keys+4i, holding a box of vals[i]. With no room in the allocation buffer the path
// ends for Go to make some, and the kernel runs again.
func newSlotsObject(b *kbuild.B, proto uint32, body int32, keys int32, vals ...kbuild.Pair) kbuild.V {
	objTotal := (mem.CellHeaderSize + body + 7) &^ 7
	total := objTotal + int32(len(vals))*slotBoxTotal
	p := b.Load32(realmSlot(b, value.RealmIterProtoSlot+proto, b.Const(0)), cellBody)
	obj := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(obj, b.Const(uint64(total))), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(b.Const(uint64(total))) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(obj, b.Const(uint64(total))))
	for off := int32(0); off < total; off += 8 {
		b.Store64(obj, off, b.Const(0))
	}
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(objTotal)<<32))
	b.Store32(obj, cellBody+value.ObjCountOff, b.Const(uint64(len(vals))))
	b.Store32(obj, cellBody+value.ObjProtoOff, p)
	for i, v := range vals {
		box := b.Add(obj, b.Const(uint64(objTotal+int32(i)*slotBoxTotal)))
		b.Store64(box, 0, b.Const(uint64(value.TagValueBox)|uint64(slotBoxTotal)<<32))
		b.Store64(box, cellBody, v.Kind)
		b.Store64(box, cellBody+8, v.Payload)
		e := int32(cellBody + value.ObjEntriesOff + i*value.PropEntrySize)
		b.Store32(obj, e+value.PropNameOff, b.Load32(b.Const(0), keys+int32(4*i)))
		b.Store32(obj, e+value.PropFlagsOff, b.Const(uint64(value.PropPrivate|value.PropWritable|value.PropConfigurable)))
		b.Store64(obj, e+value.PropValueOff, b.Const(value.KindBox))
		b.Store64(obj, e+value.PropValueOff+8, box)
	}
	return obj
}
