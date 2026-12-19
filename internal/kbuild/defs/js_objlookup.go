package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeLookupGetter", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "__lookupGetter__"}},
		Build: func(b *kbuild.B) { lookupAccessor(b, true) }})
	kbuild.Register(kbuild.Def{Name: "ObjectPrototypeLookupSetter", Core: true, JS: []kbuild.Binding{{Holder: "Object.prototype", Name: "__lookupSetter__"}},
		Build: func(b *kbuild.B) { lookupAccessor(b, false) }})
	kbuild.Register(kbuild.Def{Name: "ErrorIsError", Core: true, JS: []kbuild.Binding{{Holder: "Error", Name: "isError"}}, Build: errorIsError})
	kbuild.Register(kbuild.Def{Name: "ThrowTypeError", Core: true, JS: []kbuild.Binding{{Holder: "Function.prototype", Name: "set caller"}},
		Build: func(b *kbuild.B) {
			b.Raise("TypeError", "'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them")
		}})
}

// The multiplier of heap.phHash, which picks a name's first bucket in a property hash index.
const phMul = 2654435761

// anyOwnEntry is the address of the own entry of the object at obj named key, as heap.OwnEntry
// finds it: through the object's property hash index when it has one, else over the entries of its
// own cell and then of its extension cells. A deleted entry is never seen, nor one whose flags have
// any of skip or lack any of need. Properties an object keeps outside its entries (an array's
// elements, a function's deferred ones) are not looked at.
func anyOwnEntry(b *kbuild.B, obj, key kbuild.V, skip, need uint64) kbuild.V {
	skip |= value.PropDeleted
	match := func(e kbuild.V) kbuild.C {
		f := b.Load32(e, value.PropFlagsOff)
		return b.And2(b.Eq(b.Load32(e, value.PropNameOff), key), b.Eq(b.And(f, b.Const(skip|need)), b.Const(need)))
	}
	found := b.Var(b.Const(0))
	ext := b.Load32(obj, cellBody+value.ObjNextOff)
	hash := b.Var(b.Const(0))
	b.If(b.NonZero(ext), func() { hash.Set(b.Load32(ext, cellBody+value.ExtHashOff)) })
	b.IfElse(b.NonZero(hash.Get()), func() {
		h := hash.Get()
		capn := b.Load32(h, cellBody+value.PHCapOff)
		mask := b.Sub(capn, b.Const(1))
		at := b.Var(b.And(b.Mul(key, b.Const(phMul)), mask))
		left := b.Var(capn)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(left.Get()), l.Break)
			left.Set(b.Sub(left.Get(), b.Const(1)))
			bk := b.Add(h, b.Add(b.Mul(at.Get(), b.Const(value.PHBucketSize)), b.Const(cellBody+value.PHBucketsOff)))
			name := b.Load32(bk, value.PHNameOff)
			b.If(b.Zero(name), l.Break)
			b.If(b.Eq(name, key), func() {
				e := b.Add(b.Load32(bk, value.PHCellOff), b.Add(b.Load32(bk, value.PHEOff), b.Const(cellBody)))
				b.If(match(e), func() {
					found.Set(e)
					l.Break()
				})
			})
			at.Set(b.And(b.Add(at.Get(), b.Const(1)), mask))
		})
	}, func() {
		count := b.Load32(obj, cellBody+value.ObjCountOff)
		seen := b.Var(b.Const(0))
		cell := b.Var(obj)
		at := b.Var(b.Add(obj, b.Const(cellBody+value.ObjEntriesOff)))
		per := b.Var(pyDirectCap(b, b.Load32(obj, cellSize)))
		next := b.Var(b.Load32(obj, cellBody+value.ObjNextOff))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(seen.Get(), count), l.Break)
			n := b.Var(per.Get())
			b.If(b.GtU(n.Get(), b.Sub(count, seen.Get())), func() { n.Set(b.Sub(count, seen.Get())) })
			end := b.Add(at.Get(), b.Mul(n.Get(), b.Const(value.PropEntrySize)))
			b.Loop(func(inner *kbuild.Loop) {
				b.If(b.GeU(at.Get(), end), inner.Break)
				e := at.Get()
				at.Set(b.Add(e, b.Const(value.PropEntrySize)))
				b.If(match(e), func() {
					found.Set(e)
					l.Break()
				})
			})
			seen.Set(b.Add(seen.Get(), n.Get()))
			c := next.Get()
			b.If(b.Zero(c), l.Break)
			cell.Set(c)
			next.Set(b.Load32(c, cellBody+value.ExtNextOff))
			at.Set(b.Add(c, b.Const(cellBody+value.ExtEntriesOff)))
			per.Set(b.Const(value.ExtProps))
		})
	})
	return found.Get()
}

// ordinaryCell is whether the object at obj keeps all its own properties in its entries: it has no
// internal cell (an exotic or a function object does). A scope object's or a namespace's data
// properties hold boxes, which neither lookup reads.
func ordinaryCell(b *kbuild.B, obj kbuild.V) kbuild.C {
	return b.Zero(b.Load32(obj, cellBody+value.ObjInternalOff))
}

// lookupAccessor is Object.prototype.__lookupGetter__(key), and with getter false __lookupSetter__,
// of an object this whose prototype chain is of ordinaryCell objects, by a chainKey: the first own
// property of the key on the chain gives its getter (setter) when it is an accessor and undefined
// when it is data; with none, undefined. Any other this, key or object on the chain, and an accessor
// with a bound getter, which may be a lazy data property's, are the Go builtin's.
func lookupAccessor(b *kbuild.B, getter bool) {
	which := uint64(coreout.WholeObjectPrototypeLookupSetter)
	if getter {
		which = uint64(coreout.WholeObjectPrototypeLookupGetter)
	}
	other := func() { whole(b, which) }
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.Ne(this.Kind, b.Const(value.KindObject)), other)
	b.If(b.Zero(b.Argc()), other)
	k := b.Arg(0)
	key := chainKey(b, k, other)
	b.If(b.And2(b.Eq(k.Kind, b.Const(value.KindSymbol)), b.NonZero(b.And(b.Load16(key, strAux), b.Const(uint64(value.SymPrivateAux))))), other)
	at := b.Var(objRef(b, this.Payload))
	b.Loop(func(l *kbuild.Loop) {
		obj := at.Get()
		b.If(b.NotC(ordinaryCell(b, obj)), other)
		e := anyOwnEntry(b, obj, key, value.PropPrivate, 0)
		b.If(b.NonZero(e), func() {
			b.If(b.Zero(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropAccessor))), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
			acc := objRef(b, b.Load64(e, value.PropValueOff+8))
			g := kbuild.Pair{Kind: b.Load64(acc, cellBody+value.AccessorGetterOff), Payload: b.Load64(acc, cellBody+value.AccessorGetterOff+8)}
			b.If(b.Eq(g.Kind, b.Const(value.KindFunction)), func() {
				cell := b.Load32(objRef(b, g.Payload), cellBody+value.ObjInternalOff)
				b.If(b.And2(b.NonZero(cell), b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagBound)))), other)
			})
			if getter {
				b.Answer(g.Kind, g.Payload)
			} else {
				b.Answer(b.Load64(acc, cellBody+value.AccessorSetterOff), b.Load64(acc, cellBody+value.AccessorSetterOff+8))
			}
		})
		p := b.Load32(obj, cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		at.Set(p)
	})
	b.AnswerKind(value.KindUndefined, b.Const(0))
}

// errorIsError is Error.isError(v): whether v, an object, has the [[ErrorData]] internal slot, a
// private entry named by the key at mem.HdrErrorDataKey. A value that is no object has none.
func errorIsError(b *kbuild.B) {
	nonObject(b, func() { answerBool(b, b.Const(0)) })
	e := anyOwnEntry(b, objRef(b, b.Arg(0).Payload), b.Load32(b.Const(0), mem.HdrErrorDataKey), 0, value.PropPrivate)
	is := b.Var(b.Const(0))
	b.If(b.NonZero(e), func() { is.Set(b.Const(1)) })
	answerBool(b, is.Get())
}
