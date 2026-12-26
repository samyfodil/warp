package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ArrayFrom", Core: true, JS: []kbuild.Binding{{Holder: "Array", Name: "from"}}, Build: arrayFrom})
}

// A run of Array.from that resumes is at index k of the new array: its state word is k above the
// phase bits. fromCalled resumes with mapfn's answer for k, fromStored past the barrier of its store,
// fromGot with Get(items, k), which Go made when the chain no longer proved it undefined.
const (
	fromCalled = 2
	fromStored = 3
	fromGot    = 4
	fromBits   = 3
)

// fromIndexFree is whether Get of an index on the object obj runs no code and finds nothing: obj and
// each object of its prototype chain an ordinary object (no internal cell, no namespace) with no
// indexed entry and, with iter, no property of the key iterKey either.
func fromIndexFree(b *kbuild.B, obj, iterKey kbuild.V, iter bool) kbuild.C {
	ok := b.Var(b.Const(1))
	at := b.Var(obj)
	b.Loop(func(l *kbuild.Loop) {
		o := at.Get()
		fail := func() {
			ok.Set(b.Const(0))
			l.Break()
		}
		b.If(b.NonZero(b.And(b.Load32(o, cellBody+value.ObjFlagsOff), b.Const(uint64(value.ObjModuleNamespace|value.ObjDeferredNamespace|value.ObjHasIndexedEntry)))), fail)
		b.If(b.NonZero(b.Load32(o, cellBody+value.ObjInternalOff)), fail)
		if iter {
			b.If(b.NonZero(anyOwnEntry(b, o, iterKey, value.PropPrivate, 0)), fail)
		}
		p := b.Load32(o, cellBody+value.ObjProtoOff)
		b.If(b.Zero(p), l.Break)
		at.Set(p)
	})
	return b.NonZero(ok.Get())
}

// fromState is the state word of index k at phase.
func fromState(b *kbuild.B, k kbuild.V, phase uint64) kbuild.V {
	return b.Or(b.Shl(k, fromBits), b.Const(phase))
}

// fromNumber is the Number k as a value.
func fromNumber(b *kbuild.B, k kbuild.V) kbuild.Pair {
	return kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(k)}
}

// arrayFrom is Array.from(items [, mapfn [, thisArg]]) on the realm's %Array% of an array-like items:
// an object that fromIndexFree proves holds no index and no @@iterator, whose length is a Number in a
// data property no greater than MaxDenseElems. The new array holds undefined at each index, or what
// mapfn answers for (undefined, k), which a CallJS asks for one index a run, the array the call's
// first operand. A run that resumes proves the chain again, which the callback may have changed, or
// asks Go for Get(items, k) (CallFromGet). Any other call is all of Array.from in Go
// (WholeArrayFrom), asked for before any callback.
func arrayFrom(b *kbuild.B) {
	wholeAnswer(b)
	other := func() { whole(b, coreout.WholeArrayFrom) }
	z := b.Const(0)
	iterKey := b.Load32(realmSlot(b, value.RealmArgsIterSlot, z), cellBody)
	argc := b.Argc()
	thisK, thisP := b.Var(b.Const(value.KindUndefined)), b.Var(z)
	b.If(b.GeU(argc, b.Const(3)), func() {
		thisK.Set(b.Arg(2).Kind)
		thisP.Set(b.Arg(2).Payload)
	})
	mapThis := func() kbuild.Pair { return kbuild.Pair{Kind: thisK.Get(), Payload: thisP.Get()} }
	items := objRef(b, b.Arg(0).Payload)
	st := b.ResumeCall()
	b.If(b.NonZero(st), func() { fromResume(b, st, items, mapThis) })

	this := b.Recv()
	ctor := b.Load32(realmSlot(b, value.RealmArrayCtorSlot, z), cellBody)
	b.If(b.Or2(b.Ne(this.Kind, b.Const(value.KindFunction)), b.Zero(ctor), b.Ne(objRef(b, this.Payload), ctor)), other)
	b.If(b.Zero(argc), other)
	b.If(b.Ne(b.Arg(0).Kind, b.Const(value.KindObject)), other)
	mapping := b.Var(z)
	b.If(b.GeU(argc, b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(value.KindUndefined)), func() { mapping.Set(b.Const(1)) })
	})
	b.If(b.And2(b.NonZero(mapping.Get()), b.Ne(b.Arg(1).Kind, b.Const(value.KindFunction))), other)
	b.If(b.Zero(iterKey), other)
	b.If(b.NotC(fromIndexFree(b, items, iterKey, true)), other)
	lenV := chainGet(b, items, b.Load32(z, mem.HdrLengthKey), other)
	n := b.Var(z)
	b.IfElse(b.Eq(lenV.Kind, b.Const(value.KindSmi)), func() {
		s := b.Sar(b.Shl(lenV.Payload, 32), 32)
		b.If(b.Gt(s, z), func() { n.Set(s) })
	}, func() {
		b.If(b.Ne(lenV.Kind, b.Const(value.KindNumber)), other)
		f := lenV.Payload
		b.If(b.FGt(f, b.I2F(z)), func() {
			b.If(b.NotC(b.FLe(f, b.I2F(b.Const(value.MaxDenseElems)))), other)
			n.Set(b.F2I(f))
		})
	})
	b.If(b.GtU(n.Get(), b.Const(value.MaxDenseElems)), other)
	length := n.Get()
	d := newArrayFmt(b, length, value.ElemFmtPacked)
	arr := kbuild.Pair{Kind: b.Const(value.KindObject), Payload: b.Sub(d, b.Const(exoObjTotal))}
	fill := func(kind uint64) {
		i := b.Var(z)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), length), l.Break)
			slot := b.Add(d, b.Shl(i.Get(), 4))
			b.Store64(slot, elemCellBase, b.Const(kind))
			b.Store64(slot, elemCellBase+8, z)
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.Poll()
		})
	}
	b.If(b.Zero(mapping.Get()), func() {
		fill(value.KindUndefined)
		b.If(b.NonZero(length), func() { b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley))) })
		b.Answer(arr.Kind, arr.Payload)
	})
	fill(value.KindMissing)
	b.If(b.Zero(length), func() { b.Answer(arr.Kind, arr.Payload) })
	b.CallJS(fromState(b, z, fromCalled), length, arr, b.Arg(1), mapThis(), arrUndefined(b), fromNumber(b, z))
}

// fromResume is the run of arrayFrom that resumes at state st: it stores mapfn's answer at index k
// (asking Go for the barrier the store needs once the array outlived a collection), then answers the
// array past the last index, or calls mapfn on the next one's element.
func fromResume(b *kbuild.B, st, items kbuild.V, mapThis func() kbuild.Pair) {
	k := b.ShrU(st, fromBits)
	phase := b.And(st, b.Const(1<<fromBits-1))
	length := b.ResumeAux()
	first := b.CallFirst()
	d := b.Load32(objRef(b, first.Payload), objCell)
	b.If(b.Eq(phase, b.Const(fromGot)), func() {
		b.CallJS(fromState(b, k, fromCalled), length, first, b.Arg(1), mapThis(), b.CallAnswer(), fromNumber(b, k))
	})
	b.If(b.Eq(phase, b.Const(fromCalled)), func() {
		v := &arrView{b: b, elems: b.Var(d), fmt: b.Load8(d, value.ElemFmtByteOff), plain: b.Const(0)}
		b.If(needsBarrier(b, d), func() {
			b.If(b.NotC(b.InGo()), b.Decline)
			arrStore(b, v, k, b.CallAnswer())
			b.Callback(coreout.CallBarrier, fromState(b, k, fromStored), length, first, arrIndexPair(b, d))
		})
		arrStore(b, v, k, b.CallAnswer())
	})
	next := b.Add(k, b.Const(1))
	b.If(b.GeU(next, length), func() { b.Answer(first.Kind, first.Payload) })
	b.If(b.NotC(fromIndexFree(b, items, b.Const(0), false)), func() {
		b.Callback(coreout.CallFromGet, fromState(b, next, fromGot), length, first, arrIndexPair(b, next))
	})
	b.CallJS(fromState(b, next, fromCalled), length, first, b.Arg(1), mapThis(), arrUndefined(b), fromNumber(b, next))
}
