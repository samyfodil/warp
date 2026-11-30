package defs

import (
	"math/bits"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The Map, Set, WeakMap and WeakSet methods over their hash tables (value.HT*), the machine code
// being the implementation (docs/80). A table is searched as vm.htFind does it; a miss in a full
// table asks Go to grow it (CallTableGrow: the iterators' cursors move with the entries), and a
// store into a tenured table that is not remembered yet asks for the barrier (CallBarrier). Both
// run the kernel again from the start.

type collection struct {
	holder string
	tag    uint8
	stride uint64
	weak   bool
	// keyMsg is the TypeError a weak collection's add or set raises for a key it cannot hold.
	keyMsg string
}

var collections = []struct {
	collection
	methods []string
}{
	{collection{"Map.prototype", value.TagMapTable, uint64(value.HTMapStride), false, ""}, []string{"get", "has", "set", "delete", "clear", "getOrInsert"}},
	{collection{"Set.prototype", value.TagSetTable, uint64(value.HTSetStride), false, ""}, []string{"has", "add", "delete", "clear"}},
	{collection{"WeakMap.prototype", value.TagWeakMapTable, uint64(value.HTMapStride), true, "Invalid value used as WeakMap key"}, []string{"get", "has", "set", "delete", "getOrInsert"}},
	{collection{"WeakSet.prototype", value.TagWeakSetTable, uint64(value.HTSetStride), true, "Invalid value used in WeakSet"}, []string{"add", "has", "delete"}},
}

const (
	collBarrierAsked = 2
	collGrowAsked    = 4
)

func init() {
	for _, cc := range collections {
		for _, m := range cc.methods {
			c := cc.collection
			name := map[string]string{"Map.prototype": "Map", "Set.prototype": "Set", "WeakMap.prototype": "WeakMap", "WeakSet.prototype": "WeakSet"}[c.holder]
			method := m
			kbuild.Register(kbuild.Def{
				Name:  name + string(method[0]-'a'+'A') + method[1:],
				Core:  true,
				JS:    []kbuild.Binding{{Holder: c.holder, Name: method}},
				Build: func(b *kbuild.B) { c.build(b, method) },
			})
		}
	}
}

func (c collection) build(b *kbuild.B, method string) {
	this := b.Recv()
	t := c.brand(b, this, method)
	if method == "clear" {
		c.clear(b, t)
		return
	}
	kk, kp := c.key(b)
	held := c.held(b, kk, kp)
	switch method {
	case "get", "has":
		b.If(b.Zero(held), func() { c.absent(b, method) })
		collFind(b, t, c.stride, kk, kp, func(e kbuild.V) {
			if method == "has" {
				answerBool(b, b.Const(1))
			} else {
				b.Answer(b.Load64(e, 16), b.Load64(e, 24))
			}
		}, func(collMiss) { c.absent(b, method) })
	case "delete":
		b.If(b.Zero(held), func() { answerBool(b, b.Const(0)) })
		collFind(b, t, c.stride, kk, kp, func(e kbuild.V) {
			b.Store64(e, 0, b.Const(value.KindMissing))
			b.Store64(e, 8, b.Const(0))
			if c.stride == uint64(value.HTMapStride) {
				b.Store64(e, 16, b.Const(value.KindUndefined))
				b.Store64(e, 24, b.Const(0))
			}
			size := b.Load32(t, cellBody+value.HTSizeOff)
			b.Store32(t, cellBody+value.HTSizeOff, b.Sub(size, b.Const(1)))
			answerBool(b, b.Const(1))
		}, func(collMiss) { answerBool(b, b.Const(0)) })
	case "set", "add", "getOrInsert":
		if c.weak {
			b.If(b.Zero(held), func() { b.Raise("TypeError", c.keyMsg) })
		}
		vk, vp := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
		if c.stride == uint64(value.HTMapStride) {
			b.If(b.GtU(b.Argc(), b.Const(1)), func() {
				a := b.Arg(1)
				vk.Set(a.Kind)
				vp.Set(a.Payload)
			})
		}
		valK, valP := vk.Get(), vp.Get()
		self := func() { b.Answer(this.Kind, this.Payload) }
		if method == "getOrInsert" {
			self = func() { b.Answer(valK, valP) }
		}
		collFind(b, t, c.stride, kk, kp, func(e kbuild.V) {
			if method == "getOrInsert" {
				b.Answer(b.Load64(e, 16), b.Load64(e, 24))
			}
			if c.stride == uint64(value.HTMapStride) {
				c.remember(b, this, t)
				b.Store64(e, 16, valK)
				b.Store64(e, 24, valP)
			}
			self()
		}, func(m collMiss) {
			used := b.Load32(t, cellBody+value.HTUsedOff)
			b.If(b.Eq(used, b.Load32(t, cellBody+value.HTDataCapOff)), func() {
				b.Callback(coreout.CallTableGrow, b.Const(collGrowAsked), b.Const(0), kbuild.Pair{Kind: this.Kind, Payload: this.Payload}, zeroPair(b))
			})
			c.remember(b, this, t)
			ent := b.Add(m.data, b.Shl(used, uint8(bits.TrailingZeros64(c.stride))))
			b.Store64(ent, 0, m.kind)
			b.Store64(ent, 8, m.key)
			if c.stride == uint64(value.HTMapStride) {
				b.Store64(ent, 16, valK)
				b.Store64(ent, 24, valP)
			}
			b.Store32(b.Add(m.chains, b.Shl(used, 2)), 0, b.Load32(m.slot, cellBody+value.HTHeaderSize))
			b.Store32(m.slot, cellBody+value.HTHeaderSize, used)
			b.Store32(t, cellBody+value.HTUsedOff, b.Add(used, b.Const(1)))
			b.Store32(t, cellBody+value.HTSizeOff, b.Add(b.Load32(t, cellBody+value.HTSizeOff), b.Const(1)))
			self()
		})
	}
}

func zeroPair(b *kbuild.B) kbuild.Pair { return kbuild.Pair{Kind: b.Const(0), Payload: b.Const(0)} }

// absent answers a get or has that found nothing.
func (c collection) absent(b *kbuild.B, method string) {
	if method == "has" {
		answerBool(b, b.Const(0))
	} else {
		b.AnswerKind(value.KindUndefined, b.Const(0))
	}
}

// brand is the receiver's table, TypeError for a receiver that has none of this collection's tag.
func (c collection) brand(b *kbuild.B, this kbuild.Pair, method string) kbuild.V {
	bad := func() { b.Raise("TypeError", c.holder+"."+method+" called on incompatible receiver") }
	b.If(b.Ne(this.Kind, b.Const(value.KindObject)), bad)
	t := b.Load32(this.Payload, objCell) // 0 for none: the null zone's tag is no collection's
	b.If(b.Ne(b.Load8(t, 0), b.Const(uint64(c.tag))), bad)
	return t
}

// key is the call's first argument as a table stores it: undefined when there is none, a Smi a
// Number (collFind makes -0 +0, normalizeKey).
func (c collection) key(b *kbuild.B) (kk, kp *kbuild.Var) {
	kk, kp = b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		kk.Set(a.Kind)
		kp.Set(a.Payload)
	})
	b.If(b.Eq(kk.Get(), b.Const(value.KindSmi)), func() {
		kp.Set(b.I2F(kp.Get()))
		kk.Set(b.Const(value.KindNumber))
	})
	return kk, kp
}

// held is 1 for a key a weak collection can hold, an object or a symbol not made by Symbol.for, and
// for every key of the others.
func (c collection) held(b *kbuild.B, kk, kp *kbuild.Var) kbuild.V {
	h := b.Var(b.Const(1))
	if !c.weak {
		return h.Get()
	}
	h.Set(b.Const(0))
	b.If(isObjectKind(b, kk.Get()), func() { h.Set(b.Const(1)) })
	b.If(b.Eq(kk.Get(), b.Const(value.KindSymbol)), func() {
		b.If(b.Zero(b.And(b.Load16(kp.Get(), 2), b.Const(value.SymRegisteredAux))), func() { h.Set(b.Const(1)) })
	})
	return h.Get()
}

// remember asks for the write barrier before a store into table t of object this when t is tenured
// and not yet in the remembered set (mem.Barrier), once.
func (c collection) remember(b *kbuild.B, this kbuild.Pair, t kbuild.V) {
	mirror := b.Load32(b.Const(0), int32(mem.HdrSweepMirror))
	tenure := b.Load32(mirror, mem.CellHeaderSize+8)
	remembered := b.NonZero(b.And(b.Load8(t, 1), b.Const(uint64(mem.FlagRemembered))))
	b.If(b.Or2(b.Zero(mirror), b.And2(b.LtU(t, tenure), b.NotC(remembered))), func() {
		b.If(b.Ne(b.Resume(), b.Const(collBarrierAsked)), func() {
			b.Callback(coreout.CallBarrier, b.Const(collBarrierAsked), b.Const(0), kbuild.Pair{Kind: this.Kind, Payload: this.Payload}, arrIndexPair(b, t))
		})
	})
}

// clear is htClear: each used entry's key Missing and a Map's value undefined, each bucket empty,
// the size 0; used stays, the bound an iterator made before reads.
func (c collection) clear(b *kbuild.B, t kbuild.V) {
	cnt := b.Load32(t, cellBody+value.HTBucketCntOff)
	data := b.Add(b.Add(t, b.Const(cellBody)), b.And(b.Add(b.Shl(cnt, 2), b.Const(value.HTHeaderSize+7)), b.Const(0xFFFFFFF8)))
	n := b.Var(b.Load32(t, cellBody+value.HTUsedOff))
	e := b.Var(data)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(n.Get()), l.Break)
		b.Store64(e.Get(), 0, b.Const(value.KindMissing))
		b.Store64(e.Get(), 8, b.Const(0))
		if c.stride == uint64(value.HTMapStride) {
			b.Store64(e.Get(), 16, b.Const(value.KindUndefined))
			b.Store64(e.Get(), 24, b.Const(0))
		}
		e.Set(b.Add(e.Get(), b.Const(c.stride)))
		n.Set(b.Sub(n.Get(), b.Const(1)))
	})
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), cnt), l.Break)
		b.Store32(b.Add(t, b.Shl(i.Get(), 2)), cellBody+value.HTHeaderSize, b.Const(uint64(value.HTEmpty)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.Store32(t, cellBody+value.HTSizeOff, b.Const(0))
	b.AnswerKind(value.KindUndefined, b.Const(0))
}

// collMiss is where a search that found nothing would link an entry: the bucket's head slot, the
// data region and the chain links.
type collMiss struct{ slot, data, chains, kind, key kbuild.V }

// collFind is vm.htFind of the key (kk, kp) in table cell t of entries stride bytes wide: hit gets
// the entry's address, miss runs when there is none; both end the path. A rope key not yet flattened
// is flattened first, by the call's coercion, and the kernel runs again; a stored key was flattened
// when it was hashed, so a stored rope is its left side.
func collFind(b *kbuild.B, t kbuild.V, stride uint64, kk, kp *kbuild.Var, hit func(e kbuild.V), miss func(m collMiss)) {
	h := b.Var(b.Const(0))
	k := kk.Get()
	m := b.Const(mix64Const)
	b.IfElse(b.Eq(k, b.Const(value.KindNumber)), func() {
		p := kp.Get()
		abs := b.And(p, b.Const(0x7FFFFFFFFFFFFFFF))
		b.IfElse(b.Zero(abs), func() {
			kp.Set(b.Const(0))
		}, func() {
			b.IfElse(b.GtU(abs, b.Const(0x7FF0000000000000)), func() {
				h.Set(b.Const(0x7ff80000))
			}, func() {
				h.Set(mix64(b, p, m))
			})
		})
	}, func() {
		b.IfElse(b.Eq(k, b.Const(value.KindString)), func() {
			s := collFlat(b, kp.Get(), func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
			kp.Set(s)
			x := b.Var(b.Const(fnvBasis))
			fnv(b, x, b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody))
			h.Set(x.Get())
		}, func() {
			b.IfElse(b.Eq(k, b.Const(value.KindBigInt)), func() {
				big := kp.Get()
				x := b.Var(b.Const(fnvBasis))
				b.If(b.Eq(b.Load32(big, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))), func() {
					x.Set(b.Mul32(b.Xor(x.Get(), b.Const(1)), b.Const(16777619)))
				})
				fnv(b, x, b.Add(big, b.Const(cellBody+value.BigBytesOff)), b.Load32(big, cellBody+value.BigLenOff))
				h.Set(x.Get())
			}, func() {
				h.Set(b.Xor(mix64(b, k, m), mix64(b, kp.Get(), m)))
			})
		})
	})
	collChain(b, t, stride, k, kp.Get(), h.Get(), hit, miss)
}

// collFlat is string ref s flat: a cons string already flattened (its right side 0) is its left side;
// any other rope runs ask, which ends the path.
func collFlat(b *kbuild.B, s kbuild.V, ask func()) kbuild.V {
	v := b.Var(s)
	b.If(b.Eq(b.Load8(s, 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(s, consRight)), ask)
		v.Set(b.Load32(s, consLeft))
	})
	return v.Get()
}

// collChain walks the chain of the bucket hash h selects for an entry whose key is SameValueZero
// to the key (kind k, payload key).
func collChain(b *kbuild.B, t kbuild.V, stride uint64, k, key, h kbuild.V, hit func(e kbuild.V), miss func(m collMiss)) {
	shift := uint8(bits.TrailingZeros64(stride))
	cnt := b.Load32(t, cellBody+value.HTBucketCntOff)
	bucket := b.Zext32(b.And(h, b.Sub(cnt, b.Const(1))))
	slot := b.Add(t, b.Shl(bucket, 2))
	data := b.Add(b.Add(t, b.Const(cellBody)), b.And(b.Add(b.Shl(cnt, 2), b.Const(value.HTHeaderSize+7)), b.Const(0xFFFFFFF8)))
	// The chain links follow the data region; a hit on a bucket's first entry never reads them.
	chains := func() kbuild.V { return b.Add(data, b.Shl(b.Load32(t, cellBody+value.HTDataCapOff), shift)) }
	idx := b.Var(b.Load32(slot, cellBody+value.HTHeaderSize))
	found, absent := b.Label(), b.Label()
	none := b.Const(0xFFFFFFFF)
	// walk visits the entries of the chain whose stored kind is kind: the same payload is the key,
	// eq jumps to found for another that is equal to it.
	walk := func(kind kbuild.V, eq func(sp kbuild.V)) {
		b.Loop(func(l *kbuild.Loop) {
			i := idx.Get()
			b.If(b.Eq(i, none), func() { b.Jump(absent) })
			ent := b.Add(data, b.Shl(i, shift))
			b.If(b.Eq(b.Load64(ent, 0), kind), func() {
				sp := b.Load64(ent, 8)
				b.If(b.Eq(sp, key), func() { b.Jump(found) })
				eq(sp)
			})
			idx.Set(b.Load32(b.Add(chains(), b.Shl(i, 2)), 0))
		})
	}
	b.IfElse(b.Eq(k, b.Const(value.KindNumber)), func() {
		// Two Numbers with other bits are SameValueZero only as two NaNs.
		nan := b.Const(0x7FF0000000000000)
		abs := b.Const(0x7FFFFFFFFFFFFFFF)
		keyAbs := b.And(key, abs)
		walk(b.Const(value.KindNumber), func(sp kbuild.V) {
			b.If(b.And2(b.GtU(keyAbs, nan), b.GtU(b.And(sp, abs), nan)), func() { b.Jump(found) })
		})
	}, func() {
		b.IfElse(b.Eq(k, b.Const(value.KindString)), func() {
			walk(b.Const(value.KindString), func(sp kbuild.V) {
				stored := b.Var(sp)
				b.If(b.Eq(b.Load8(sp, 0), b.Const(uint64(value.TagConsString))), func() { stored.Set(b.Load32(sp, consLeft)) })
				s := stored.Get()
				b.If(b.Eq(s, key), func() { b.Jump(found) })
				b.If(b.Zero(b.And(b.And(b.Load16(s, strAux), b.Load16(key, strAux)), b.Const(uint64(value.StrInterned)))), func() {
					n := b.Load32(s, cellBody)
					b.If(b.Eq(n, b.Load32(key, cellBody)), func() {
						j := b.Var(b.Const(0))
						b.Loop(func(inner *kbuild.Loop) {
							b.If(b.Eq(j.Get(), n), func() { b.Jump(found) })
							b.If(b.Ne(b.Load8(b.Add(s, j.Get()), strBytes), b.Load8(b.Add(key, j.Get()), strBytes)), inner.Break)
							j.Set(b.Add(j.Get(), b.Const(1)))
						})
					})
				})
			})
		}, func() {
			b.IfElse(b.Eq(k, b.Const(value.KindBigInt)), func() {
				walk(b.Const(value.KindBigInt), func(sp kbuild.V) {
					n := b.Load32(sp, cellBody+value.BigLenOff)
					b.If(b.And2(b.Eq(b.Load32(sp, cellBody+value.BigSignOff), b.Load32(key, cellBody+value.BigSignOff)), b.Eq(n, b.Load32(key, cellBody+value.BigLenOff))), func() {
						j := b.Var(b.Const(0))
						b.Loop(func(inner *kbuild.Loop) {
							b.If(b.Eq(j.Get(), n), func() { b.Jump(found) })
							b.If(b.Ne(b.Load8(b.Add(sp, j.Get()), cellBody+value.BigBytesOff), b.Load8(b.Add(key, j.Get()), cellBody+value.BigBytesOff)), inner.Break)
							j.Set(b.Add(j.Get(), b.Const(1)))
						})
					})
				})
			}, func() {
				walk(k, func(kbuild.V) {})
			})
		})
	})
	b.Bind(absent)
	miss(collMiss{slot: slot, data: data, chains: chains(), kind: k, key: key})
	b.Bind(found)
	hit(b.Add(data, b.Shl(idx.Get(), shift)))
}
