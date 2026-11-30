package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyDictSubscr", Build: pyDictSubscr})
	kbuild.Register(kbuild.Def{Name: "PyDictHas", Build: pyDictHas})
}

const (
	// pyMaxSmallHash bounds the ints that are their own hash: below the hash modulus 2^61-1.
	pyMaxSmallHash = 1<<61 - 2
	// pyMaxKeyTuple bounds the tuple keys the kernels hash; a longer one declines.
	pyMaxKeyTuple = 8

	// The hashes of py/runtime hashOf: None's, and tuplehash's xxHash primes and constants.
	PyHashNone      = 0xFCA86420
	PyHashInf       = 314159
	pyHashModulus   = 1<<61 - 1
	PyXXPrime1      = 11400714785074694791
	PyXXPrime2      = 14029467366897019727
	PyXXPrime5      = 2870177450012600261
	PyXXLenMix      = PyXXPrime5 ^ 3527539
	PyTupleHashMiss = 1546275796
)

// pyDictSubscr is d[key] of a dict (pyDictLookup), for the subscript templates: the value found; a
// missing key declines (KeyError, or a subclass's __missing__).
func pyDictSubscr(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	pyDictLookup(b, func(ent kbuild.V) { b.Answer(b.Load64(ent, 16), b.Load64(ent, 24)) })
	b.Decline()
}

// pyDictHas is key in d of a dict (pyDictLookup), for the membership template.
func pyDictHas(b *kbuild.B) {
	b.If(b.Ne(b.Argc(), b.Const(2)), b.Decline)
	pyDictLookup(b, func(kbuild.V) { answerBool(b, b.Const(1)) })
	answerBool(b, b.Const(0))
}

// pyDictLookup runs found with the entry of key Arg(1) in dict Arg(0) whose entries are a table, as
// py/runtime dictFind finds it, and falls through when the key is absent. The key is a str whose hash
// the str has kept, an int that is its own hash, a bool, None, a value hashed by identity, or a tuple
// of those (pyKeyHash). The newest stored key under the same hash is the key when it is the same
// value, a str of the same bytes or a tuple of the same items, and no older one but a str is under
// the hash (CPython tries those first); a stored key of another kind declines (its __eq__ decides),
// as do any other key and a tuple too long.
func pyDictLookup(b *kbuild.B, found func(ent kbuild.V)) {
	t := pyDictTable(b, b.Arg(0))
	h := pyKeyHash(b)
	pyTableFind(b, t, b.Arg(1).Kind, b.Arg(1).Payload, h, b.Const(uint64(value.HTEmpty)), found)
}

// pyDictTable is the hash table of exact dict d, which every exact dict has (py/runtime newDict);
// any other value declines.
func pyDictTable(b *kbuild.B, d kbuild.Pair) kbuild.V {
	b.If(b.Ne(d.Kind, b.Const(model.KDict)), b.Decline)
	t := b.Load32(b.And(d.Payload, b.Const(0xffffffff)), objCell)
	b.If(b.Zero(t), b.Decline)
	b.If(b.Ne(b.Load8(t, 0), b.Const(uint64(value.TagMapTable))), b.Decline)
	b.If(b.Ne(b.Load32(t, cellBody+value.HTStrideOff), b.Const(uint64(value.HTHashedMapStride))), b.Decline)
	return t
}

// pyTableData is the address of dict table t's first data entry (heap.HtDataBase), pyTableEntry
// that of entry i, pyTableNext the entry after i in its chain.
func pyTableData(b *kbuild.B, t kbuild.V) kbuild.V {
	cnt := b.Load32(t, cellBody+value.HTBucketCntOff)
	return b.Add(t, b.And(b.Add(b.Shl(cnt, 2), b.Const(cellBody+value.HTHeaderSize+7)), b.Const(^uint64(7))))
}

func pyTableEntry(b *kbuild.B, t, i kbuild.V) kbuild.V {
	return b.Add(pyTableData(b, t), b.Mul(i, b.Const(uint64(value.HTHashedMapStride))))
}

func pyTableNext(b *kbuild.B, t, i kbuild.V) kbuild.V {
	chains := b.Add(pyTableData(b, t), b.Mul(b.Load32(t, cellBody+value.HTDataCapOff), b.Const(uint64(value.HTHashedMapStride))))
	return b.Load32(b.Add(chains, b.Shl(i, 2)), 0)
}

// pyTableHash is the hash kept with the entry at ent.
func pyTableHash(b *kbuild.B, ent kbuild.V) kbuild.V {
	return b.Load64(ent, int32(value.HTHashedMapStride-8))
}

// pyTableFind runs found with the entry of the key of kind kk and payload kp, of hash h, in dict
// table t, as py/runtime dictFind finds it among the entries below limit, and falls through when the
// key is absent. The newest entry under the hash is the key when it is the same value, a str of the
// same bytes or a tuple of the same items (pyTupleSame), and no older one but a str is under the hash
// (CPython tries those first); a stored key of another kind declines (its __eq__ decides), as does a
// stored key of the key's kind that is none of those.
func pyTableFind(b *kbuild.B, t, kk, kp, h, limit kbuild.V, found func(ent kbuild.V)) {
	pyTableFindN(b, t, kk, kp, h, limit, pyMaxChainSteps, found)
}

// pyMaxChainSteps bounds a chain walk; a longer one declines.
const pyMaxChainSteps = 1024

// pyTableFindN is pyTableFind walking at most maxSteps entries.
func pyTableFindN(b *kbuild.B, t, kk, kp, h, limit kbuild.V, maxSteps uint64, found func(ent kbuild.V)) {
	bucket := b.And(h, b.Sub(b.Load32(t, cellBody+value.HTBucketCntOff), b.Const(1)))
	idx := b.Var(b.Load32(b.Add(t, b.Shl(bucket, 2)), cellBody+value.HTHeaderSize))
	steps := b.Var(b.Const(0))
	step := func() {
		b.If(b.GtU(steps.Get(), b.Const(maxSteps)), b.Decline)
		steps.Set(b.Add(steps.Get(), b.Const(1)))
	}
	// under is whether entry ent, below limit, holds a key under the hash.
	under := func(i, ent kbuild.V, then func(k kbuild.V)) {
		b.If(b.LtU(i, limit), func() {
			b.If(b.Eq(pyTableHash(b, ent), h), func() {
				k := b.Load64(ent, 0)
				b.If(b.Ne(k, b.Const(value.KindMissing)), func() { then(k) })
			})
		})
	}
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(idx.Get(), b.Const(uint64(value.HTEmpty))), l.Break)
		step()
		under(idx.Get(), pyTableEntry(b, t, idx.Get()), func(k kbuild.V) {
			b.If(b.Ne(k, kk), b.Decline)
			l.Break()
		})
		idx.Set(pyTableNext(b, t, idx.Get()))
	})
	b.If(b.Ne(idx.Get(), b.Const(uint64(value.HTEmpty))), func() {
		ent := pyTableEntry(b, t, idx.Get())
		same := b.Var(b.Const(0))
		b.IfElse(b.Eq(b.Load64(ent, 8), kp), func() { same.Set(b.Const(1)) }, func() {
			b.If(b.Eq(kk, b.Const(value.KindString)), func() { same.Set(pyStrSame(b, b.Load64(ent, 8), kp)) })
			b.If(b.Eq(kk, b.Const(model.KTuple)), func() { same.Set(pyTupleSame(b, b.Load64(ent, 8), kp)) })
		})
		b.If(b.Zero(same.Get()), b.Decline)
		o := b.Var(pyTableNext(b, t, idx.Get()))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(o.Get(), b.Const(uint64(value.HTEmpty))), l.Break)
			step()
			under(o.Get(), pyTableEntry(b, t, o.Get()), func(k kbuild.V) {
				b.If(b.Ne(k, b.Const(value.KindString)), b.Decline)
			})
			o.Set(pyTableNext(b, t, o.Get()))
		})
		found(pyTableEntry(b, t, idx.Get()))
	})
}

// pyKeyHash is py/runtime hash of the key Arg(1): a str's (pyItemHash), an int's or a bool's own,
// None's, or tuplehash's xxHash rounds over a tuple's items of those kinds (pyKnownHash). Any other
// key declines, as do a tuple longer than pyMaxKeyTuple and one holding a str with no kept hash.
func pyKeyHash(b *kbuild.B) kbuild.V {
	h := b.Var(b.Const(0))
	b.IfElse(b.Eq(b.Arg(1).Kind, b.Const(model.KTuple)), func() {
		n := b.Load32(b.Arg(1).Payload, pyElemLen)
		b.If(b.GtU(n, b.Const(pyMaxKeyTuple)), b.Decline)
		acc := b.Var(b.Const(PyXXPrime5))
		p := b.Var(b.Arg(1).Payload)
		b.Loop(func(l *kbuild.Loop) {
			t := b.Arg(1).Payload
			b.If(b.Eq(p.Get(), b.Add(t, b.Shl(b.Load32(t, pyElemLen), 4))), l.Break)
			lane := pyKnownHash(b, b.Load64(p.Get(), pyElemSlots), b.Load64(p.Get(), pyElemSlots+8))
			x := b.Add(acc.Get(), b.Mul(lane, b.Const(PyXXPrime2)))
			acc.Set(b.Mul(b.Or(b.Shl(x, 31), b.ShrU(x, 33)), b.Const(PyXXPrime1)))
			p.Set(b.Add(p.Get(), b.Const(value.ElemSlotSize)))
		})
		x := b.Add(acc.Get(), b.Xor(b.Load32(b.Arg(1).Payload, pyElemLen), b.Const(PyXXLenMix)))
		b.IfElse(b.Eq(x, b.Const(^uint64(0))), func() { h.Set(b.Const(PyTupleHashMiss)) }, func() { h.Set(x) })
	}, func() {
		h.Set(pyItemHash(b, b.Arg(1).Kind, b.Arg(1).Payload))
	})
	return h.Get()
}

// pyItemHash is py/runtime hash of the value of kind k and payload p: a str (its kept hash, or the
// one pyStrHash computes and keeps), an int that is its own hash, a bool, None, or a class, a builtin
// type, a function, a builtin or a module, whose hash is its identity; any other declines.
func pyItemHash(b *kbuild.B, k, p kbuild.V) kbuild.V { return pyHashOf(b, k, p, true) }

// pyKnownHash is pyItemHash where a str with no kept hash declines: for the kernels that hash many
// items, which would each carry a copy of pyStrHash.
func pyKnownHash(b *kbuild.B, k, p kbuild.V) kbuild.V { return pyHashOf(b, k, p, false) }

func pyHashOf(b *kbuild.B, k, p kbuild.V, compute bool) kbuild.V {
	h := b.Var(b.Const(0))
	b.IfElse(b.Eq(k, b.Const(value.KindString)), func() {
		s := flatString(b, p)
		b.If(b.Zero(b.And(b.Load16(s, strAux), b.Const(uint64(value.StrSlot)))), b.Decline)
		capBytes := b.And(b.Add(b.Load32(s, cellBody+4), b.Const(7)), b.Const(^uint64(7)))
		slot := b.Add(s, capBytes)
		x := b.Load64(slot, strBytes)
		b.IfElse(b.Zero(x), func() {
			if !compute {
				b.Decline()
				return
			}
			h.Set(pyStrHash(b, s, slot))
		}, func() {
			b.IfElse(b.Eq(x, b.Const(^uint64(0))), func() { h.Set(b.Const(^uint64(1))) }, func() { h.Set(x) })
		})
	}, func() {
		b.IfElse(b.Eq(k, b.Const(model.KNone)), func() { h.Set(b.Const(PyHashNone)) }, func() {
			b.IfElse(b.Or2(b.Eq(k, b.Const(model.KClass)), b.Eq(k, b.Const(model.KType)), b.Eq(k, b.Const(value.KindFunction)),
				b.Eq(k, b.Const(model.KBuiltin)), b.Eq(k, b.Const(model.KModule))), func() {
				h.Set(b.Xor(b.Shl(k, 32), p))
			}, func() {
				b.IfElse(b.Eq(k, b.Const(model.KFloat)), func() { h.Set(pyFloatHash(b, p)) }, func() {
					b.If(b.NotC(b.Or2(b.Eq(k, b.Const(model.KInt)), b.Eq(k, b.Const(model.KBool)))), b.Decline)
					b.If(b.Or2(b.Gt(p, b.ConstI(pyMaxSmallHash)), b.Lt(p, b.ConstI(-pyMaxSmallHash))), b.Decline)
					b.IfElse(b.Eq(p, b.ConstI(-1)), func() { h.Set(b.ConstI(-2)) }, func() { h.Set(p) })
				})
			})
		})
	})
	return h.Get()
}

// pyFloatHash is py/runtime floatHash of the float of bits p. A finite float is M*2^E, M its 53-bit
// significand; as 2^61 is 1 modulo 2^61-1, it hashes as M*2^(E mod 61), which is M rotated left E mod 61
// places within 61 bits, negated for a negative float (-1 is -2). An infinity hashes as +-314159, a NaN
// as 0.
func pyFloatHash(b *kbuild.B, p kbuild.V) kbuild.V {
	h := b.Var(b.Const(0))
	be := b.And(b.ShrU(p, 52), b.Const(0x7ff))
	frac := b.And(p, b.Const(1<<52-1))
	b.IfElse(b.Eq(be, b.Const(0x7ff)), func() {
		b.If(b.Zero(frac), func() {
			b.IfElse(b.Lt(p, b.ConstI(0)), func() { h.Set(b.ConstI(-PyHashInf)) }, func() { h.Set(b.Const(PyHashInf)) })
		})
	}, func() {
		// e is E+1098, in [24, 2069]: a subnormal's E is -1074, a normal one's its biased exponent - 1075.
		m, e := b.Var(frac), b.Var(b.Const(24))
		b.If(b.NonZero(be), func() {
			m.Set(b.Or(frac, b.Const(1<<52)))
			e.Set(b.Add(be, b.Const(23)))
		})
		for _, s := range []uint64{61 * 32, 61 * 16, 61 * 8, 61 * 4, 61 * 2, 61} {
			b.If(b.GeU(e.Get(), b.Const(s)), func() { e.Set(b.Sub(e.Get(), b.Const(s))) })
		}
		for _, s := range []uint8{32, 16, 8, 4, 2, 1} {
			b.If(b.NonZero(b.And(e.Get(), b.Const(uint64(s)))), func() {
				m.Set(b.Or(b.And(b.Shl(m.Get(), s), b.Const(pyHashModulus)), b.ShrU(m.Get(), 61-s)))
			})
		}
		b.If(b.Lt(p, b.ConstI(0)), func() { m.Set(b.Sub(b.Const(0), m.Get())) })
		b.If(b.Eq(m.Get(), b.Const(^uint64(0))), func() { m.Set(b.Const(^uint64(1))) })
		h.Set(m.Get())
	})
	return h.Get()
}

// pyStrHash is py/runtime's strHash of the flat str s, whose hash slot is at slot+strBytes and is
// unset: SipHash-1-3 of its bytes under the runtime's keys, all ASCII and at most pyMaxScan of them
// (another declines), never all ones; it keeps the hash in the slot as strCellHash does. The empty
// str hashes as 0, which the slot cannot keep.
func pyStrHash(b *kbuild.B, s, slot kbuild.V) kbuild.V {
	n := b.Load32(s, cellBody)
	b.If(b.GtU(n, b.Const(pyMaxScan)), b.Decline)
	h := b.Var(b.Const(0))
	b.If(b.NonZero(n), func() {
		tab := b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels))
		k0, k1 := b.Load64(tab, -PyKernelHashK0Off), b.Load64(tab, -PyKernelHashK1Off)
		v0 := b.Var(b.Xor(k0, b.Const(0x736f6d6570736575)))
		v1 := b.Var(b.Xor(k1, b.Const(0x646f72616e646f6d)))
		v2 := b.Var(b.Xor(k0, b.Const(0x6c7967656e657261)))
		v3 := b.Var(b.Xor(k1, b.Const(0x7465646279746573)))
		rotl := func(x kbuild.V, k uint8) kbuild.V { return b.Or(b.Shl(x, k), b.ShrU(x, 64-k)) }
		round := func() {
			v0.Set(b.Add(v0.Get(), v1.Get()))
			v2.Set(b.Add(v2.Get(), v3.Get()))
			v1.Set(b.Xor(rotl(v1.Get(), 13), v0.Get()))
			v3.Set(b.Xor(rotl(v3.Get(), 16), v2.Get()))
			v0.Set(rotl(v0.Get(), 32))
			v2.Set(b.Add(v2.Get(), v1.Get()))
			v0.Set(b.Add(v0.Get(), v3.Get()))
			v1.Set(b.Xor(rotl(v1.Get(), 17), v2.Get()))
			v3.Set(b.Xor(rotl(v3.Get(), 21), v0.Get()))
			v2.Set(rotl(v2.Get(), 32))
		}
		high := b.Var(b.Const(0))
		at := b.Var(b.Const(0))
		full := b.And(n, b.Const(^uint64(7)))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(at.Get(), full), l.Break)
			m := b.Load64(b.Add(s, at.Get()), strBytes)
			high.Set(b.Or(high.Get(), m))
			v3.Set(b.Xor(v3.Get(), m))
			round()
			v0.Set(b.Xor(v0.Get(), m))
			at.Set(b.Add(at.Get(), b.Const(8)))
		})
		last := b.Var(b.Shl(n, 56))
		tail := b.Add(s, full)
		for i := range 7 {
			b.If(b.LtU(b.Add(full, b.Const(uint64(i))), n), func() {
				c := b.Load8(tail, strBytes+int32(i))
				high.Set(b.Or(high.Get(), c))
				last.Set(b.Or(last.Get(), b.Shl(c, uint8(8*i))))
			})
		}
		b.If(b.NonZero(b.And(high.Get(), b.Const(0x8080808080808080))), b.Decline)
		v3.Set(b.Xor(v3.Get(), last.Get()))
		round()
		v0.Set(b.Xor(v0.Get(), last.Get()))
		v2.Set(b.Xor(v2.Get(), b.Const(0xff)))
		round()
		round()
		round()
		x := b.Xor(b.Xor(v0.Get(), v1.Get()), b.Xor(v2.Get(), v3.Get()))
		b.IfElse(b.Eq(x, b.Const(^uint64(0))), func() { h.Set(b.Const(^uint64(1))) }, func() { h.Set(x) })
		b.Store64(slot, strBytes, h.Get())
	})
	return h.Get()
}

// pyStrSame is 1 when the strs of refs x and y hold the same bytes, 0 when not.
func pyStrSame(b *kbuild.B, x, y kbuild.V) kbuild.V {
	same := b.Var(b.Const(0))
	fx, fy := flatString(b, x), flatString(b, y)
	n := b.Load32(fx, cellBody)
	b.If(b.Eq(n, b.Load32(fy, cellBody)), func() {
		b.If(b.GtU(n, b.Const(pyMaxScan)), b.Decline)
		j := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(j.Get(), n), func() {
				same.Set(b.Const(1))
				l.Break()
			})
			b.If(b.Ne(b.Load8(b.Add(fx, j.Get()), strBytes), b.Load8(b.Add(fy, j.Get()), strBytes)), l.Break)
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
	return same.Get()
}

// pyTupleSame is 1 when the tuples of refs x and y hold equal items, as tuple equality compares the
// items pyItemHash hashes: the same value, or strs of the same bytes; 0 when not. Items of unlike
// kinds decline (1 == True: their __eq__ decides).
func pyTupleSame(b *kbuild.B, x, y kbuild.V) kbuild.V {
	same := b.Var(b.Const(0))
	n := b.Load32(x, pyElemLen)
	b.If(b.Eq(n, b.Load32(y, pyElemLen)), func() {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), func() {
				same.Set(b.Const(1))
				l.Break()
			})
			off := b.Shl(i.Get(), 4)
			xk, yk := b.Load64(b.Add(x, off), pyElemSlots), b.Load64(b.Add(y, off), pyElemSlots)
			b.If(b.Ne(xk, yk), b.Decline)
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.If(b.Eq(b.Load64(b.Add(x, off), pyElemSlots+8), b.Load64(b.Add(y, off), pyElemSlots+8)), l.Continue)
			b.If(b.Ne(xk, b.Const(value.KindString)), l.Break)
			b.If(b.Zero(pyStrSame(b, b.Load64(b.Add(x, off), pyElemSlots+8), b.Load64(b.Add(y, off), pyElemSlots+8))), l.Break)
		})
	})
	return same.Get()
}
