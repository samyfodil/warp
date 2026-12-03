package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// dvTypes are the element types of DataView's get and set methods: the name, the kind and the width.
var dvTypes = []struct {
	name  string
	kind  uint32
	width int
}{
	{"Int8", value.TAInt8, 1}, {"Uint8", value.TAUint8, 1}, {"Int16", value.TAInt16, 2}, {"Uint16", value.TAUint16, 2},
	{"Int32", value.TAInt32, 4}, {"Uint32", value.TAUint32, 4}, {"Float32", value.TAFloat32, 4}, {"Float64", value.TAFloat64, 8},
	{"Float16", value.TAFloat16, 2}, {"BigInt64", value.TABigInt64, 8}, {"BigUint64", value.TABigUint64, 8},
}

func init() {
	for _, t := range dvTypes {
		kbuild.Register(kbuild.Def{Name: "DataViewGet" + t.name, Core: true, JS: []kbuild.Binding{{Holder: "DataView.prototype", Name: "get" + t.name}},
			Build: func(b *kbuild.B) { dataViewAccess(b, t.name, t.kind, t.width, false) }})
		kbuild.Register(kbuild.Def{Name: "DataViewSet" + t.name, Core: true, JS: []kbuild.Binding{{Holder: "DataView.prototype", Name: "set" + t.name}},
			Build: func(b *kbuild.B) { dataViewAccess(b, t.name, t.kind, t.width, true) }})
	}
	kbuild.Register(kbuild.Def{Name: "DataViewBuffer", Core: true, JS: []kbuild.Binding{{Holder: "DataView.prototype", Name: "get buffer"}},
		Build: func(b *kbuild.B) {
			dv := thisDataView(b, "get DataView.prototype.buffer")
			b.AnswerKind(value.KindObject, b.Load32(dv, cellBody+value.DVBufferOff))
		}})
	kbuild.Register(kbuild.Def{Name: "DataViewByteLength", Core: true, JS: []kbuild.Binding{{Holder: "DataView.prototype", Name: "get byteLength"}},
		Build: func(b *kbuild.B) {
			wholeAnswer(b)
			dv := thisDataView(b, "get DataView.prototype.byteLength")
			jsAnswerNumber(b, b.I2F(dataViewLength(b, dv, "byteLength", coreout.WholeDataViewByteLength)))
		}})
	kbuild.Register(kbuild.Def{Name: "DataViewByteOffset", Core: true, JS: []kbuild.Binding{{Holder: "DataView.prototype", Name: "get byteOffset"}},
		Build: func(b *kbuild.B) {
			wholeAnswer(b)
			dv := thisDataView(b, "get DataView.prototype.byteOffset")
			dataViewLength(b, dv, "byteOffset", coreout.WholeDataViewByteOffset)
			jsAnswerNumber(b, b.I2F(b.Load32(dv, cellBody+value.DVOffsetOff)))
		}})
}

// dataViewLength is the byte length of the view dv: its buffer's length past its offset when it
// tracks it. A detached buffer and a view past its buffer's end are the TypeError of getter prop;
// a shared buffer, whose length is not in the arena, is the Go builtin's (which).
func dataViewLength(b *kbuild.B, dv kbuild.V, prop string, which uint64) kbuild.V {
	ab := b.Load32(b.Load32(dv, cellBody+value.DVBufferOff), objCell)
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABShared)))), func() { whole(b, which) })
	oob := func() {
		b.Raise("TypeError", "Cannot perform get DataView.prototype."+prop+" on a detached or out-of-bounds ArrayBuffer")
	}
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached)))), oob)
	off := b.Load32(dv, cellBody+value.DVOffsetOff)
	bufLen := b.Load32(ab, cellBody+value.ABByteLenOff)
	n := b.Var(b.Load32(dv, cellBody+value.DVLengthOff))
	b.IfElse(b.NonZero(b.And(b.Load32(dv, cellBody+value.DVFlagsOff), b.Const(uint64(value.DVLengthTracking)))), func() {
		b.If(b.GtU(off, bufLen), oob)
		n.Set(b.Sub(bufLen, off))
	}, func() {
		b.If(b.GtU(b.Add(off, n.Get()), bufLen), oob)
	})
	return n.Get()
}

// jsTruthy is ToBoolean of argument i (false when the call has fewer), as 0 or 1. A string literal
// is converted to its string first.
func jsTruthy(b *kbuild.B, i int) kbuild.V {
	t := b.Var(b.Const(0))
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		a := b.Arg(i)
		k, p := a.Kind, a.Payload
		t.Set(b.Const(1))
		b.If(b.Or2(b.Eq(k, b.Const(value.KindUndefined)), b.Eq(k, b.Const(value.KindNull))), func() { t.Set(b.Const(0)) })
		b.If(b.Eq(k, b.Const(value.KindBool)), func() { t.Set(p) })
		ifUndetectable(b, a, func() { t.Set(b.Const(0)) })
		b.If(b.Eq(k, b.Const(value.KindNumber)), func() {
			b.If(b.Or2(b.Zero(b.Shl(p, 1)), jsIsNaN(b, p)), func() { t.Set(b.Const(0)) })
		})
		b.If(b.Eq(k, b.Const(value.KindSmi)), func() {
			b.If(b.Zero(b.Zext32(p)), func() { t.Set(b.Const(0)) })
		})
		b.If(b.Eq(k, b.Const(value.KindString)), func() {
			b.If(b.Zero(b.Load32(b.And(p, b.Const(0xffffffff)), cellBody)), func() { t.Set(b.Const(0)) })
		})
		b.If(b.Eq(k, b.Const(value.KindBigInt)), func() {
			b.If(b.Eq(b.Load32(b.And(p, b.Const(0xffffffff)), cellBody+value.BigSignOff), b.Const(uint64(value.BigZero))), func() { t.Set(b.Const(0)) })
		})
		b.If(b.Eq(k, b.Const(value.KindStringConst)), func() { b.JSCoerceArg(b.Const(uint64(i)), coreout.CoerceString) })
	})
	return t.Get()
}

// roundShift is x >> n (n a word below 64, at least 1) rounded to nearest, ties to even.
func roundShift(b *kbuild.B, x, n kbuild.V) kbuild.V {
	q := b.Var(shrv(b, x, n))
	rem := b.And(x, b.Sub(shlv(b, b.Const(1), n), b.Const(1)))
	half := shlv(b, b.Const(1), b.Sub(n, b.Const(1)))
	b.If(b.Or2(b.GtU(rem, half), b.And2(b.Eq(rem, half), b.NonZero(b.And(q.Get(), b.Const(1))))), func() { q.Set(b.Add(q.Get(), b.Const(1))) })
	return q.Get()
}

// f64ToF32 is the binary32 bits the Number bits x round to, ties to even, as a conversion of the
// machine makes them: a NaN keeps its sign and the high bits of its payload and is quiet.
func f64ToF32(b *kbuild.B, x kbuild.V) kbuild.V {
	res := b.Var(b.Const(0))
	sign := b.And(b.ShrU(x, 32), b.Const(1<<31))
	e := jsExp(b, x)
	m := b.And(x, b.Const(jsMantBit-1))
	b.IfElse(b.Eq(e, b.Const(0x7ff)), func() {
		res.Set(b.Or(sign, b.Const(0x7f800000)))
		b.If(b.NonZero(m), func() { res.Set(b.Or(b.Or(sign, b.Const(0x7fc00000)), b.ShrU(m, 29))) })
	}, func() {
		res.Set(sign)
		b.If(b.GeU(e, b.Const(jsExpBias+128)), func() { res.Set(b.Or(sign, b.Const(0x7f800000))) })
		b.If(b.And2(b.GeU(e, b.Const(jsExpBias-126)), b.LtU(e, b.Const(jsExpBias+128))), func() {
			keep := b.ShrU(m, 29)
			rest := b.And(m, b.Const(1<<29-1))
			mag := b.Var(b.Or(b.Shl(b.Sub(e, b.Const(jsExpBias-127)), 23), keep))
			b.If(b.Or2(b.GtU(rest, b.Const(1<<28)), b.And2(b.Eq(rest, b.Const(1<<28)), b.NonZero(b.And(keep, b.Const(1))))), func() {
				mag.Set(b.Add(mag.Get(), b.Const(1)))
			})
			res.Set(b.Or(sign, mag.Get()))
		})
		// Below 2^-126: units of 2^-149, 0 under a quarter of one.
		b.If(b.And2(b.LtU(e, b.Const(jsExpBias-126)), b.GeU(e, b.Const(jsExpBias-151))), func() {
			shift := b.Sub(b.Const(jsExpBias-97), e)
			res.Set(b.Or(sign, roundShift(b, b.Or(m, b.Const(jsMantBit)), shift)))
		})
	})
	return res.Get()
}

// f32ToF64 is the Number bits of binary32 bits h, a NaN the canonical one.
func f32ToF64(b *kbuild.B, h kbuild.V) kbuild.V {
	return smallFloatToF64(b, h, 8, 23)
}

// f16ToF64 is the Number bits of binary16 bits h, a NaN the canonical one.
func f16ToF64(b *kbuild.B, h kbuild.V) kbuild.V {
	return smallFloatToF64(b, h, 5, 10)
}

// smallFloatToF64 is the Number bits of the binary float h of ebits exponent and mbits fraction bits,
// which a Number holds exactly.
func smallFloatToF64(b *kbuild.B, h kbuild.V, ebits, mbits uint8) kbuild.V {
	bias := uint64(1)<<(ebits-1) - 1
	emax := uint64(1)<<ebits - 1
	sign := b.Shl(b.ShrU(h, ebits+mbits), 63)
	e := b.And(b.ShrU(h, mbits), b.Const(emax))
	m := b.And(h, b.Const(uint64(1)<<mbits-1))
	res := b.Var(b.Or(sign, b.Or(b.Shl(b.Add(e, b.Const(jsExpBias-bias)), 52), b.Shl(m, 52-mbits))))
	b.If(b.Eq(e, b.Const(emax)), func() {
		res.Set(b.Or(sign, b.Const(jsInf)))
		b.If(b.NonZero(m), func() { res.Set(b.Const(jsNaN)) })
	})
	b.If(b.Zero(e), func() {
		// A subnormal is its fraction in units of 2^(1-bias-mbits).
		unit := (jsExpBias + 1 - bias - uint64(mbits)) << 52
		res.Set(b.Or(sign, b.FMul(b.I2F(m), b.Const(unit))))
	})
	return res.Get()
}

// f64ToF16 is the binary16 bits the Number bits x round to, ties to even, a NaN 0x7e00.
func f64ToF16(b *kbuild.B, x kbuild.V) kbuild.V {
	res := b.Var(b.Const(0))
	sign := b.And(b.ShrU(x, 48), b.Const(0x8000))
	e := jsExp(b, x)
	sig := b.Or(b.And(x, b.Const(jsMantBit-1)), b.Const(jsMantBit))
	res.Set(sign)
	b.If(b.GeU(e, b.Const(jsExpBias+16)), func() { res.Set(b.Or(sign, b.Const(0x7c00))) })
	b.If(jsIsNaN(b, x), func() { res.Set(b.Const(0x7e00)) })
	b.If(b.And2(b.NonZero(e), b.LtU(e, b.Const(jsExpBias+16))), func() {
		mag := b.Var(b.Const(0))
		b.IfElse(b.GeU(e, b.Const(jsExpBias-14)), func() {
			mag.Set(b.Add(roundShift(b, sig, b.Const(42)), b.Shl(b.Sub(e, b.Const(jsExpBias-14)), 10)))
		}, func() {
			// 28-exp, past 63 for a Number under 2^-35: 0.
			shift := b.Sub(b.Const(jsExpBias+28), e)
			b.If(b.LtU(shift, b.Const(64)), func() { mag.Set(roundShift(b, sig, shift)) })
		})
		b.If(b.GeU(mag.Get(), b.Const(0x7c00)), func() { mag.Set(b.Const(0x7c00)) })
		res.Set(b.Or(sign, mag.Get()))
	})
	return res.Get()
}

// thisDataView is this DataView's internal cell; anything else is a TypeError naming method.
func thisDataView(b *kbuild.B, method string) kbuild.V {
	p := b.Recv()
	dv := b.Var(b.Const(0))
	b.If(isObjectKind(b, p.Kind), func() { dv.Set(internalCell(b, p.Kind, p.Payload, value.TagDataView)) })
	b.If(b.Zero(dv.Get()), func() { b.Raise("TypeError", method+" called on a non-DataView") })
	return dv.Get()
}

// answerBigInt64 answers a new BigInt of the 64 bits w, signed when signed.
func answerBigInt64(b *kbuild.B, w kbuild.V, signed bool) {
	neg := b.Var(b.Const(0))
	mag := b.Var(w)
	if signed {
		b.If(b.Lt(w, b.Const(0)), func() {
			neg.Set(b.Const(1))
			mag.Set(b.Sub(b.Const(0), w))
		})
	}
	n := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Or2(b.Eq(n.Get(), b.Const(8)), b.Zero(shrv(b, mag.Get(), b.Shl(n.Get(), 3)))), l.Break)
		n.Set(b.Add(n.Get(), b.Const(1)))
	})
	total := b.And(b.Add(n.Get(), b.Const(cellBody+value.BigHeadSize+7)), b.Const(^uint64(7)))
	cell := allocCell(b, value.TagBigInt, total)
	sign := b.Var(b.Const(uint64(value.BigZero)))
	b.If(b.NonZero(n.Get()), func() { sign.Set(b.Add(neg.Get(), b.Const(uint64(value.BigPos)))) })
	b.Store64(cell, cellBody, b.Or(b.Shl(n.Get(), 32), sign.Get()))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n.Get()), l.Break)
		byteAt := shrv(b, mag.Get(), b.Shl(b.Sub(b.Sub(n.Get(), i.Get()), b.Const(1)), 3))
		b.Store8(b.Add(cell, i.Get()), cellBody+value.BigBytesOff, byteAt)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindBigInt, cell)
}

// allocCell is a new cell of tag taking total bytes (a multiple of 8, the header's among them) bumped
// from the allocation buffer, its last word zero.
func allocCell(b *kbuild.B, tag uint8, total kbuild.V) kbuild.V {
	cell := b.Load64(b.Const(0), mem.HdrHeapNext)
	end := b.Add(cell, total)
	b.If(b.GtU(end, b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(total) })
	b.Store64(b.Const(0), mem.HdrHeapNext, end)
	b.Store64(cell, 0, b.Or(b.Shl(total, 32), b.Const(uint64(tag))))
	b.Store64(end, -8, b.Const(0))
	return cell
}

// bigIntLow64 is BigInt cell c modulo 2^64: the low 8 bytes of its magnitude, negated for a negative one.
func bigIntLow64(b *kbuild.B, c kbuild.V) kbuild.V {
	n := b.Load32(c, cellBody+value.BigLenOff)
	w := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	first := b.Var(b.Const(0))
	b.If(b.GtU(n, b.Const(8)), func() { first.Set(b.Sub(n, b.Const(8))) })
	i.Set(first.Get())
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		w.Set(b.Or(b.Shl(w.Get(), 8), b.Load8(b.Add(c, i.Get()), cellBody+value.BigBytesOff)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Eq(b.Load32(c, cellBody+value.BigSignOff), b.Const(uint64(value.BigNeg))), func() { w.Set(b.Sub(b.Const(0), w.Get())) })
	return w.Get()
}

// dataViewAccess is get<Type>(byteOffset, littleEndian) and set<Type>(byteOffset, value,
// littleEndian): ToIndex of the offset (a RangeError past 2^53-1), the value converted (ToNumber,
// ToBigInt for a BigInt type), the view's bytes from the offset read or written in the order asked.
// A detached buffer and a view past its buffer's end are TypeErrors, an offset past the view's end
// a RangeError; a set on an immutable buffer is a TypeError before anything is converted. A buffer
// whose bytes are outside the arena (shared, an embedder's) and a BigInt set with no value are the
// Go builtin's.
func dataViewAccess(b *kbuild.B, name string, kind uint32, width int, set bool) {
	method := "DataView.prototype.get" + name
	which := uint64(coreout.WholeDataViewGet) + uint64(kind)
	if set {
		method = "DataView.prototype.set" + name
		which = uint64(coreout.WholeDataViewSet) + uint64(kind)
	}
	bigint := kind == value.TABigInt64 || kind == value.TABigUint64
	wholeAnswer(b)
	dv := thisDataView(b, method)
	ab := b.Load32(b.Load32(dv, cellBody+value.DVBufferOff), objCell)
	flags := b.Load32(ab, cellBody+value.ABFlagsOff)
	offArena := b.NonZero(b.And(flags, b.Const(uint64(value.ABShared|value.ABExternal))))
	if set && bigint {
		offArena = b.Or2(offArena, b.LtU(b.Argc(), b.Const(2)))
	}
	b.If(offArena, func() { whole(b, which) })
	if set {
		b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABImmutable)))), func() {
			b.Raise("TypeError", method+" on a DataView backed by an immutable ArrayBuffer")
		})
	}
	idx := jsIntArg(b, 0, b.Const(0))
	b.If(b.Or2(b.Lt(idx, b.Const(0)), b.Gt(idx, b.Const(1<<53-1))), func() { b.Raise("RangeError", "Offset is outside the bounds of the DataView") })
	bits := b.Var(b.Const(0))
	endianArg := 1
	if set {
		endianArg = 2
		if bigint {
			a := b.Arg(1)
			b.If(b.Ne(a.Kind, b.Const(value.KindBigInt)), func() { b.JSCoerceArg(b.Const(1), coreout.CoerceBigInt) })
			bits.Set(bigIntLow64(b, b.And(a.Payload, b.Const(0xffffffff))))
		} else {
			x := jsNumArg(b, 1)
			switch kind {
			case value.TAFloat64:
				bits.Set(x)
			case value.TAFloat32:
				bits.Set(f64ToF32(b, x))
			case value.TAFloat16:
				bits.Set(f64ToF16(b, x))
			default:
				bits.Set(jsUint32(b, x))
			}
		}
	}
	little := b.Const(1)
	if width > 1 {
		little = jsTruthy(b, endianArg)
	}
	verb := "read"
	if set {
		verb = "write"
	}
	b.If(b.NonZero(b.And(flags, b.Const(uint64(value.ABDetached)))), func() {
		b.Raise("TypeError", "Cannot perform DataView "+verb+" on a detached buffer")
	})
	off := b.Load32(dv, cellBody+value.DVOffsetOff)
	bufLen := b.Load32(ab, cellBody+value.ABByteLenOff)
	viewLen := b.Var(b.Load32(dv, cellBody+value.DVLengthOff))
	b.IfElse(b.NonZero(b.And(b.Load32(dv, cellBody+value.DVFlagsOff), b.Const(uint64(value.DVLengthTracking)))), func() {
		b.If(b.GtU(off, bufLen), func() { b.Raise("TypeError", "DataView is out of bounds") })
		viewLen.Set(b.Sub(bufLen, off))
	}, func() {
		b.If(b.GtU(b.Add(off, viewLen.Get()), bufLen), func() { b.Raise("TypeError", "DataView is out of bounds") })
	})
	b.If(b.GtU(b.Add(idx, b.Const(uint64(width))), viewLen.Get()), func() { b.Raise("RangeError", "Offset is outside the bounds of the DataView") })
	at := b.Add(b.Add(ab, b.Const(cellBody+value.ABDataOff)), b.Add(off, idx))
	w := uint8(width)
	if set {
		v := bits.Get()
		b.IfElse(b.NonZero(little), func() {
			for i := uint8(0); i < w; i++ {
				b.Store8(at, int32(i), b.ShrU(v, 8*i))
			}
		}, func() {
			for i := uint8(0); i < w; i++ {
				b.Store8(at, int32(i), b.ShrU(v, 8*(w-1-i)))
			}
		})
		b.AnswerKind(value.KindUndefined, b.Const(0))
		return
	}
	raw := b.Var(b.Const(0))
	b.IfElse(b.NonZero(little), func() {
		switch width {
		case 1:
			raw.Set(b.Load8(at, 0))
		case 2:
			raw.Set(b.Load16(at, 0))
		case 4:
			raw.Set(b.Load32(at, 0))
		default:
			raw.Set(b.Load64(at, 0))
		}
	}, func() {
		for i := uint8(0); i < w; i++ {
			raw.Set(b.Or(raw.Get(), b.Shl(b.Load8(at, int32(i)), 8*(w-1-i))))
		}
	})
	answerElement(b, kind, raw.Get())
}

// answerElement answers the element of kind whose bytes, read little-endian, are r.
func answerElement(b *kbuild.B, kind uint32, r kbuild.V) {
	switch kind {
	case value.TABigInt64, value.TABigUint64:
		answerBigInt64(b, r, kind == value.TABigInt64)
	case value.TAFloat64:
		v := b.Var(r)
		b.If(jsIsNaN(b, r), func() { v.Set(b.Const(jsNaN)) })
		jsAnswerNumber(b, v.Get())
	default:
		jsAnswerNumber(b, elemNumber(b, kind, r))
	}
}

// elemNumber is the Number bits of the element of a kind not BigInt whose bytes, read little-endian,
// are r; a Float64 NaN keeps its payload.
func elemNumber(b *kbuild.B, kind uint32, r kbuild.V) kbuild.V {
	switch kind {
	case value.TAInt8:
		return b.I2F(b.Sar(b.Shl(r, 56), 56))
	case value.TAInt16:
		return b.I2F(b.Sar(b.Shl(r, 48), 48))
	case value.TAInt32:
		return b.I2F(b.Sar(b.Shl(r, 32), 32))
	case value.TAFloat32:
		return f32ToF64(b, r)
	case value.TAFloat16:
		return f16ToF64(b, r)
	case value.TAFloat64:
		return r
	}
	return b.I2F(r)
}
