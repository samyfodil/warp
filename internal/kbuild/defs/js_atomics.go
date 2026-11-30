package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// The Atomics operations a kernel makes.
const (
	atomicLoad = iota
	atomicStore
	atomicAdd
	atomicSub
	atomicAnd
	atomicOr
	atomicXor
	atomicExchange
	atomicCompareExchange
)

var atomicNames = []string{"load", "store", "add", "sub", "and", "or", "xor", "exchange", "compareExchange"}

func init() {
	for op, name := range atomicNames {
		kbuild.Register(kbuild.Def{Name: "Atomics" + string(name[0]-'a'+'A') + name[1:], Core: true, JS: []kbuild.Binding{{Holder: "Atomics", Name: name}},
			Build: func(b *kbuild.B) { atomicsOp(b, op) }})
	}
	kbuild.Register(kbuild.Def{Name: "AtomicsIsLockFree", Core: true, JS: []kbuild.Binding{{Holder: "Atomics", Name: "isLockFree"}}, Build: atomicsIsLockFree})
	kbuild.Register(kbuild.Def{Name: "AtomicsPause", Core: true, JS: []kbuild.Binding{{Holder: "Atomics", Name: "pause"}}, Build: atomicsPause})
}

// atomicsPause is Atomics.pause(N): nothing, for N undefined or an integral Number; any other N is a
// TypeError.
func atomicsPause(b *kbuild.B) {
	undefined := func() { b.AnswerKind(value.KindUndefined, b.Const(0)) }
	b.If(b.Zero(b.Argc()), undefined)
	a := b.Arg(0)
	b.If(b.Or2(b.Eq(a.Kind, b.Const(value.KindUndefined)), b.Eq(a.Kind, b.Const(value.KindSmi))), undefined)
	b.If(b.And2(b.Eq(a.Kind, b.Const(value.KindNumber)), numberIsInteger(b, a.Payload)), undefined)
	b.Raise("TypeError", "Atomics.pause argument must be an integer")
}

// jsIntegerOrInfinity is ToIntegerOrInfinity of the Number bits x: truncated, a NaN and -0 both 0.
func jsIntegerOrInfinity(b *kbuild.B, x kbuild.V) kbuild.V {
	t := b.Var(jsIntegral(b, x, jsTrunc))
	b.If(b.Or2(jsIsNaN(b, x), b.Zero(b.And(t.Get(), b.Const(jsMagMask)))), func() { t.Set(b.Const(0)) })
	return t.Get()
}

// atomicsOp is Atomics op (typedArray, index, value...) over an integer typed array whose buffer is
// not shared: the element at the index ToIndex makes, read and written plainly. A shared buffer, an
// index or value that would run code to convert, and a value of the wrong numeric type (a ToBigInt
// or ToNumber that throws) are the Go builtin's.
func atomicsOp(b *kbuild.B, op int) {
	which := uint64(coreout.WholeAtomics) + uint64(op)
	values := 1
	switch op {
	case atomicLoad:
		values = 0
	case atomicCompareExchange:
		values = 2
	}
	wholeAnswer(b)
	numericArgOrWhole(b, 1, which)
	p := b.Var(b.Const(value.KindUndefined))
	pay := b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		p.Set(a.Kind)
		pay.Set(a.Payload)
	})
	ta := internalCell(b, p.Get(), pay.Get(), value.TagTypedArray)
	b.If(b.Zero(ta), func() { b.Raise("TypeError", "Atomics operation called on a non-TypedArray") })
	t := typedArrayView(b, ta, which)
	b.If(b.NonZero(t.oob.Get()), func() { b.Raise("TypeError", "Atomics operation on a detached or out-of-bounds TypedArray") })
	if op != atomicLoad {
		b.If(b.NonZero(b.And(b.Load32(t.ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABImmutable)))), func() {
			b.Raise("TypeError", "Atomics operation on a TypedArray backed by an immutable ArrayBuffer")
		})
	}
	k := t.kind
	integer := b.Or2(b.LeU(k, b.Const(uint64(value.TAUint8))), b.And2(b.GeU(k, b.Const(uint64(value.TAInt16))), b.LeU(k, b.Const(uint64(value.TAUint32)))),
		b.GeU(k, b.Const(uint64(value.TABigInt64))))
	b.If(b.NotC(integer), func() { b.Raise("TypeError", "Atomics operation requires an integer TypedArray") })
	idx := jsIntArg(b, 1, b.Const(0))
	b.If(b.Or2(b.Lt(idx, b.Const(0)), b.Gt(idx, b.Const(1<<53-1)), b.Ge(idx, t.length.Get())), func() {
		b.Raise("RangeError", "Invalid atomic access index")
	})
	big := b.GeU(k, b.Const(uint64(value.TABigInt64)))
	// raw is the value argument i as the element's bits: a BigInt's low 64, a Number's
	// ToIntegerOrInfinity modulo 2^32 (the element keeps its low bytes).
	raw := make([]*kbuild.Var, values)
	num := make([]*kbuild.Var, values)
	for j := range values {
		i := 2 + j
		raw[j] = b.Var(b.Const(0))
		num[j] = b.Var(b.Const(0))
		b.If(b.LeU(b.Argc(), b.Const(uint64(i))), func() { whole(b, which) })
		a := b.Arg(i)
		b.IfElse(big, func() {
			b.If(b.Ne(a.Kind, b.Const(value.KindBigInt)), func() { whole(b, which) })
			raw[j].Set(bigIntLow64(b, b.And(a.Payload, b.Const(0xffffffff))))
		}, func() {
			x := b.Var(a.Payload)
			b.If(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { x.Set(b.I2F(a.Payload)) })
			b.If(b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindNumber)), b.Eq(a.Kind, b.Const(value.KindSmi)))), func() { whole(b, which) })
			num[j].Set(jsIntegerOrInfinity(b, x.Get()))
			raw[j].Set(jsUint32(b, num[j].Get()))
		})
	}
	at := taElemAt(b, t, idx)
	for kind := range value.TAKindCount {
		if kind == value.TAUint8Clamped || kind == value.TAFloat32 || kind == value.TAFloat64 || kind == value.TAFloat16 {
			continue
		}
		b.If(b.Eq(k, b.Const(uint64(kind))), func() {
			w := taWidths[kind]
			old := taLoad(b, at, w)
			answerOld := func() { answerElement(b, kind, old) }
			switch op {
			case atomicLoad:
				answerOld()
			case atomicStore:
				taStore(b, at, w, raw[0].Get())
				if kind >= value.TABigInt64 {
					a := b.Arg(2)
					b.Answer(a.Kind, a.Payload)
				} else {
					jsAnswerNumber(b, num[0].Get())
				}
			case atomicCompareExchange:
				mask := b.Const(^uint64(0) >> (64 - 8*w))
				b.If(b.Eq(old, b.And(raw[0].Get(), mask)), func() { taStore(b, at, w, raw[1].Get()) })
				answerOld()
			default:
				v := raw[0].Get()
				var next kbuild.V
				switch op {
				case atomicAdd:
					next = b.Add(old, v)
				case atomicSub:
					next = b.Sub(old, v)
				case atomicAnd:
					next = b.And(old, v)
				case atomicOr:
					next = b.Or(old, v)
				case atomicXor:
					next = b.Xor(old, v)
				default:
					next = v
				}
				taStore(b, at, w, next)
				answerOld()
			}
		})
	}
	b.AnswerKind(value.KindUndefined, b.Const(0))
}

// atomicsIsLockFree is Atomics.isLockFree(size): whether ToIntegerOrInfinity of the size is 1, 2, 4 or 8.
// A size that would run code to convert is the Go builtin's.
func atomicsIsLockFree(b *kbuild.B) {
	wholeAnswer(b)
	numericArgOrWhole(b, 0, coreout.WholeAtomicsIsLockFree)
	n := b.Var(b.Const(jsNaN))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.IfElse(b.Eq(a.Kind, b.Const(value.KindSmi)), func() { n.Set(b.I2F(a.Payload)) }, func() {
			b.If(b.Eq(a.Kind, b.Const(value.KindNumber)), func() { n.Set(a.Payload) })
		})
	})
	t := jsIntegerOrInfinity(b, n.Get())
	yes := b.Or2(b.FEq(t, b.I2F(b.Const(1))), b.FEq(t, b.I2F(b.Const(2))), b.FEq(t, b.I2F(b.Const(4))), b.FEq(t, b.I2F(b.Const(8))))
	b.If(yes, func() { answerBool(b, b.Const(1)) })
	answerBool(b, b.Const(0))
}
