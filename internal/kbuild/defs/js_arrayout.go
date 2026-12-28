package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// arrPlainRange is 1 when every slot of the cell from index from up to to is present and plain.
func arrPlainRange(b *kbuild.B, v *arrView, from, to kbuild.V) kbuild.V {
	ok := b.Var(b.Const(1))
	b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtHoleyBit)))), func() {
		e := v.elems.Get()
		i := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), to), l.Break)
			k := b.Load64(b.Add(e, b.Shl(i.Get(), 4)), elemCellBase)
			b.If(b.Or2(b.Eq(k, b.Const(value.KindMissing)), b.Eq(k, b.Const(value.KindElemDesc))), func() {
				ok.Set(b.Const(0))
				l.Break()
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.Poll()
		})
	})
	return ok.Get()
}

// arrCopyOut writes the slot at index from of the cell e of format fmt as a 16-byte slot at index to
// of the cell d, a Smi a Number, and answers 1 when the value copied is no Number.
func arrCopyOut(b *kbuild.B, e, fmt, from, d, to kbuild.V) kbuild.V {
	notNum := b.Var(b.Const(0))
	kind, pay := b.Var(b.Const(value.KindNumber)), b.Var(b.Const(0))
	b.IfElse(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {
		pay.Set(b.Load64(b.Add(e, b.Shl(from, 3)), elemCellBase+8))
		b.If(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtIntBit)))), func() { pay.Set(b.I2F(pay.Get())) })
	}, func() {
		a := b.Add(e, b.Shl(from, 4))
		kind.Set(b.Load64(a, elemCellBase))
		pay.Set(b.Load64(a, elemCellBase+8))
		b.If(b.Eq(kind.Get(), b.Const(value.KindSmi)), func() {
			kind.Set(b.Const(value.KindNumber))
			pay.Set(b.I2F(b.Sar(b.Shl(pay.Get(), 32), 32)))
		})
		b.If(b.Ne(kind.Get(), b.Const(value.KindNumber)), func() { notNum.Set(b.Const(1)) })
	})
	slot := b.Add(d, b.Shl(to, 4))
	b.Store64(slot, elemCellBase, kind.Get())
	b.Store64(slot, elemCellBase+8, pay.Get())
	return notNum.Get()
}

// arraySlice is slice(start, end): the elements of a dense array of plain elements over the range,
// copied into a new plain array (the species ask of CallArraySpecies), the elements' format kept as
// packed while they are all Numbers. Any other receiver is CallArraySliceGeneric's.
func arraySlice(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, b.Or2(arrNeedsCoercion(b, 0), arrNeedsCoercion(b, 1)))
	length := st.length
	start := arrFromArg(b, 0, length, b.Const(0))
	end := arrFromArg(b, 1, length, length)
	count := maxs(b, b.Sub(end, start), b.Const(0))
	b.If(b.Eq(st.phase, b.Const(arrCreate)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	generic := func() {
		b.Callback(coreout.CallArraySliceGeneric, b.Const(arrCreate), length, arrUndefined(b), kbuild.Pair{Kind: end, Payload: start})
	}
	v := newArrView(b, obj)
	dense := b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		n := b.Load32(e, cellBody+value.ElemLengthOff)
		b.If(b.And2(b.LeU(count, b.Const(value.MaxDenseElems)), b.LeU(n, b.Load32(e, cellBody+value.ElemCapOff))), func() {
			b.If(b.LeU(end, n), func() {
				b.If(b.NonZero(arrPlainRange(b, v, start, end)), func() { dense.Set(b.Const(1)) })
			})
		})
	})
	b.If(b.Zero(dense.Get()), generic)
	arrSpeciesPlain(b, obj, st.phase, length, generic)
	d := newArrayFmt(b, count, value.ElemFmtPacked)
	holey := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), count), l.Break)
		b.If(b.NonZero(arrCopyOut(b, v.elems.Get(), v.fmt, b.Add(start, i.Get()), d, i.Get())), func() { holey.Set(b.Const(1)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	b.If(b.NonZero(holey.Get()), func() { b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley))) })
	b.AnswerKind(value.KindObject, b.Sub(d, b.Const(exoObjTotal)))
}

// arrConcatItem is where concat's pass over an item stands: how many elements it adds when the
// machine code can copy them (a plain array, or any value that is no object, adding itself), 0 and
// ok clear when it cannot.
type arrConcatItem struct{ adds, ok *kbuild.Var }

// arrayConcat is concat(...items): the receiver and each item that is a plain array (no named
// properties, Array.prototype its prototype, no holes unless the chain has no indexed property) or no
// object, copied into a new plain array when CallConcatPlain says the species and @@isConcatSpreadable
// are the built-in ones; any other call makes the new array by CallArraySpeciesNew and takes each item
// through CallConcatItem.
func arrayConcat(b *kbuild.B) {
	obj := arrThis(b)
	st := b.Resume()
	phase := b.And(st, b.Const(1<<arrPhaseBits-1))
	idx := b.ShrU(st, arrPhaseBits)
	argc := b.Argc()
	b.If(b.Eq(phase, b.Const(arrSetLen)), func() {
		f := b.CallFirst()
		b.Answer(f.Kind, f.Payload)
	})
	b.If(b.Eq(phase, b.Const(arrSpeciesNew)), func() {
		b.Callback(coreout.CallConcatItem, b.Const(arrCreate), b.Const(0), b.CallAnswer(), kbuild.Pair{Kind: b.Const(0), Payload: b.Const(0)})
	})
	b.If(b.Eq(phase, b.Const(arrCreate)), func() {
		n := b.F2I(b.CallAnswer().Payload)
		j := b.Add(idx, b.Const(1))
		b.If(b.LeU(j, argc), func() {
			b.Callback(coreout.CallConcatItem, arrStateWord(b, j, arrCreate), n, b.CallFirst(), kbuild.Pair{Kind: n, Payload: j})
		})
		b.Callback(coreout.CallArraySetLengthOf, b.Const(arrSetLen), n, b.CallFirst(), kbuild.Pair{Kind: b.Const(0), Payload: n})
	})
	generic := func() {
		b.Callback(coreout.CallArraySpeciesNew, b.Const(arrSpeciesNew), b.Const(0), arrUndefined(b), arrIndexPair(b, b.Const(0)))
	}
	arrayProto := b.Load32(b.Const(0), mem.HdrArrayProto)
	idxFree := b.Load32(b.Const(0), mem.HdrIdxFreeProto)
	// itemShape reads item j (0 the receiver): the elements it adds, or the failure to copy it.
	itemShape := func(j kbuild.V, it kbuild.Pair) (adds, ok kbuild.V) {
		a, o := b.Var(b.Const(1)), b.Var(b.Const(1))
		b.If(b.Eq(it.Kind, b.Const(value.KindFunction)), func() { o.Set(b.Const(0)) })
		b.If(b.Eq(it.Kind, b.Const(value.KindObject)), func() {
			ref := it.Payload
			cell := b.Load32(ref, objCell)
			o.Set(b.Const(0))
			b.If(b.And2(b.NonZero(cell), b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagElements)))), func() {
				b.If(b.And2(b.Eq(b.Load32(ref, mem.CellHeaderSize+value.ObjProtoOff), arrayProto), b.Zero(b.Load32(ref, mem.CellHeaderSize+value.ObjCountOff))), func() {
					n := b.Load32(cell, cellBody+value.ElemLengthOff)
					b.If(b.LeU(n, b.Load32(cell, cellBody+value.ElemCapOff)), func() {
						iv := &arrView{b: b, elems: b.Var(cell), fmt: b.Load8(cell, value.ElemFmtByteOff)}
						b.If(b.NonZero(arrPlainRange(b, iv, b.Const(0), n)), func() {
							a.Set(n)
							o.Set(b.Const(1))
						})
						// A hole is a hole of the result only when nothing inherited fills it.
						b.If(b.And2(b.Zero(o.Get()), b.Eq(idxFree, arrayProto)), func() {
							b.If(b.NonZero(arrPlainRangeNoHole(b, iv, n)), func() {
								a.Set(n)
								o.Set(b.Const(1))
							})
						})
					})
				})
			})
		})
		return a.Get(), o.Get()
	}
	pairOf := func(j kbuild.V) kbuild.Pair {
		k, p := b.Var(b.Recv().Kind), b.Var(obj)
		b.If(b.NonZero(j), func() {
			a := b.ArgAt(b.Sub(j, b.Const(1)))
			k.Set(a.Kind)
			p.Set(a.Payload)
		})
		return kbuild.Pair{Kind: k.Get(), Payload: p.Get()}
	}
	total, ok := b.Var(b.Const(0)), b.Var(b.Const(1))
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(j.Get(), argc), l.Break)
		adds, iok := itemShape(j.Get(), pairOf(j.Get()))
		b.If(b.Zero(iok), func() {
			ok.Set(b.Const(0))
			l.Break()
		})
		total.Set(b.Add(total.Get(), adds))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	b.If(b.Zero(ok.Get()), generic)
	b.If(b.GtU(total.Get(), b.Const(value.MaxDenseElems)), generic)
	b.If(b.Ne(phase, b.Const(arrSpecies)), func() {
		b.Callback(coreout.CallConcatPlain, b.Const(arrSpecies), b.Const(0), arrUndefined(b), arrUndefined(b))
	})
	b.If(b.Zero(b.CallAnswer().Payload), generic)
	d := newArrayFmt(b, total.Get(), value.ElemFmtHoley)
	at := b.Var(b.Const(0))
	j.Set(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GtU(j.Get(), argc), l.Break)
		it := pairOf(j.Get())
		isArr := b.Var(b.Const(0))
		b.If(b.Eq(it.Kind, b.Const(value.KindObject)), func() { isArr.Set(b.Const(1)) })
		b.IfElse(b.NonZero(isArr.Get()), func() {
			cell := b.Load32(it.Payload, objCell)
			n := b.Load32(cell, cellBody+value.ElemLengthOff)
			f := b.Load8(cell, value.ElemFmtByteOff)
			i := b.Var(b.Const(0))
			b.Loop(func(m *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), m.Break)
				arrCopyConcatSlot(b, cell, f, i.Get(), d, at.Get())
				at.Set(b.Add(at.Get(), b.Const(1)))
				i.Set(b.Add(i.Get(), b.Const(1)))
				b.Poll()
			})
		}, func() {
			slot := b.Add(d, b.Shl(at.Get(), 4))
			kind, pay := b.Var(it.Kind), b.Var(it.Payload)
			b.If(b.Eq(it.Kind, b.Const(value.KindSmi)), func() {
				kind.Set(b.Const(value.KindNumber))
				pay.Set(arrNumBits(b, it))
			})
			b.Store64(slot, elemCellBase, kind.Get())
			b.Store64(slot, elemCellBase+8, pay.Get())
			at.Set(b.Add(at.Get(), b.Const(1)))
		})
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindObject, b.Sub(d, b.Const(exoObjTotal)))
}

// arrPlainRangeNoHole is 1 when the cell's first n slots hold no promoted property: a hole is
// there to be copied as one.
func arrPlainRangeNoHole(b *kbuild.B, v *arrView, n kbuild.V) kbuild.V {
	ok := b.Var(b.Const(1))
	b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtHoleyBit)))), func() {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			k := b.Load64(b.Add(v.elems.Get(), b.Shl(i.Get(), 4)), elemCellBase)
			b.If(b.Eq(k, b.Const(value.KindElemDesc)), func() {
				ok.Set(b.Const(0))
				l.Break()
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.Poll()
		})
	})
	return ok.Get()
}

// arrCopyConcatSlot copies element from of cell e (format fmt) to slot to of the new cell d: a hole
// stays a hole.
func arrCopyConcatSlot(b *kbuild.B, e, fmt, from, d, to kbuild.V) {
	slot := b.Add(d, b.Shl(to, 4))
	b.IfElse(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {
		arrCopyOut(b, e, fmt, from, d, to)
	}, func() {
		a := b.Add(e, b.Shl(from, 4))
		kind, pay := b.Var(b.Load64(a, elemCellBase)), b.Var(b.Load64(a, elemCellBase+8))
		b.If(b.Eq(kind.Get(), b.Const(value.KindSmi)), func() {
			kind.Set(b.Const(value.KindNumber))
			pay.Set(b.I2F(b.Sar(b.Shl(pay.Get(), 32), 32)))
		})
		b.Store64(slot, elemCellBase, kind.Get())
		b.Store64(slot, elemCellBase+8, pay.Get())
	})
}

// arrayOf is Array.of(...items): the array the receiver makes (CallArrayOfCreate), its slots filled
// in place when it is a plain array of that many empty slots, else each item
// CreateDataPropertyOrThrow'd (CallArrayCreateData) and the length Set.
func arrayOf(b *kbuild.B) {
	st := b.Resume()
	phase := b.And(st, b.Const(1<<arrPhaseBits-1))
	idx := b.ShrU(st, arrPhaseBits)
	argc := b.Argc()
	b.If(b.Eq(phase, b.Const(arrSetLen)), func() {
		f := b.CallFirst()
		b.Answer(f.Kind, f.Payload)
	})
	create := func(a kbuild.Pair, k kbuild.V) {
		b.If(b.LtU(k, argc), func() {
			b.Callback(coreout.CallArrayCreateData, arrStateWord(b, k, arrSet), b.Const(0), a, arrIndexPair(b, k))
		})
		b.Callback(coreout.CallArraySetLengthOf, b.Const(arrSetLen), b.Const(0), a, kbuild.Pair{Kind: b.Const(1), Payload: argc})
	}
	b.If(b.Eq(phase, b.Const(arrSet)), func() { create(b.CallFirst(), b.Add(idx, b.Const(1))) })
	b.If(b.Ne(phase, b.Const(arrCreate)), func() {
		b.Callback(coreout.CallArrayOfCreate, b.Const(arrCreate), b.Const(0), arrUndefined(b), arrIndexPair(b, argc))
	})
	a := b.CallAnswer()
	b.If(b.Eq(a.Kind, b.Const(value.KindObject)), func() {
		cell := b.Load32(a.Payload, objCell)
		b.If(b.And2(b.NonZero(cell), b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagElements)))), func() {
			v := &arrView{b: b, elems: b.Var(cell), fmt: b.Load8(cell, value.ElemFmtByteOff)}
			b.If(b.And2(v.writable(), b.Zero(b.And(b.Load32(a.Payload, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)))), func() {
				b.If(b.And2(b.Eq(b.Load32(cell, cellBody+value.ElemLengthOff), argc), b.LeU(argc, b.Load32(cell, cellBody+value.ElemCapOff))), func() {
					b.If(b.Zero(b.And(v.fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {
						b.If(b.NonZero(arrPlainRangeNoHole(b, v, argc)), func() {
							arrBarrier(b, v, b.Const(0), b.Const(0))
							i := b.Var(b.Const(0))
							b.Loop(func(l *kbuild.Loop) {
								b.If(b.GeU(i.Get(), argc), l.Break)
								arrStore(b, v, i.Get(), b.ArgAt(i.Get()))
								i.Set(b.Add(i.Get(), b.Const(1)))
							})
							b.Answer(a.Kind, a.Payload)
						})
					})
				})
			})
		})
	})
	create(a, b.Const(0))
}

// arrayJoin is join(separator): the elements, strings, integers, booleans, null, undefined and
// holes, written one after another into a new string when the receiver is a dense array of them
// (and no piece's edge could meet another's as the halves of a pair); anything else is
// CallArrayJoin's, which is the generic join. The separator's conversion comes after the length.
func arrayJoin(b *kbuild.B) {
	obj := arrThis(b)
	sepArg := b.Arg(0)
	needsSep := b.And2(b.NonZero(b.Argc()), b.NotC(b.Or2(b.Eq(sepArg.Kind, b.Const(value.KindUndefined)), b.Eq(sepArg.Kind, b.Const(value.KindString)))))
	st := arrLength(b, obj, needsSep)
	length := st.length
	b.If(b.Eq(st.phase, b.Const(arrCreate)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	sepKind, sepCell := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		b.If(b.Ne(sepArg.Kind, b.Const(value.KindUndefined)), func() {
			sepCell.Set(jsStrCell(b, sepArg, func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) }))
			sepKind.Set(b.Const(value.KindString))
		})
	})
	sepLen := b.Var(b.Const(1))
	b.If(b.NonZero(sepCell.Get()), func() { sepLen.Set(b.Load32(sepCell.Get(), cellBody)) })
	generic := func() {
		b.Callback(coreout.CallArrayJoin, b.Const(arrCreate), length, kbuild.Pair{Kind: sepKind.Get(), Payload: sepCell.Get()}, arrIndexPair(b, length))
	}
	b.If(b.Zero(length), func() {
		d := allocStr(b, b.Const(0), b.Eq(b.Const(0), b.Const(0)))
		b.AnswerKind(value.KindString, d)
	})
	v := newArrView(b, obj)
	b.If(b.Zero(v.elems.Get()), generic)
	e := v.elems.Get()
	b.If(b.GtU(length, b.Load32(e, cellBody+value.ElemCapOff)), generic)
	ascii := b.Var(b.Const(1))
	b.If(b.NonZero(sepCell.Get()), func() {
		b.If(b.NotC(asciiOf(b, sepCell.Get())), func() {
			ascii.Set(b.Const(0))
			b.If(arrEdgeRisk(b, sepCell.Get()), generic)
		})
	})
	total := b.Var(b.Mul(b.Sub(length, b.Const(1)), sepLen.Get()))
	s := newArrSlot(b)
	wide := b.Zero(b.And(v.fmt, b.Const(uint64(value.ElemFmtStrideBits))))
	ints := b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtIntBit))))
	upto := mins(b, b.Load32(e, cellBody+value.ElemLengthOff), length)
	read := func(i kbuild.V) {
		s.kind.Set(b.Const(value.KindMissing))
		s.pay.Set(b.Const(0))
		b.If(b.LtU(i, upto), func() {
			b.IfElse(wide, func() {
				a := b.Add(e, b.Shl(i, 4))
				k, p := b.Load64(a, elemCellBase), b.Load64(a, elemCellBase+8)
				s.kind.Set(k)
				s.pay.Set(p)
				b.If(b.Eq(k, b.Const(value.KindSmi)), func() {
					s.kind.Set(b.Const(value.KindNumber))
					s.pay.Set(b.I2F(b.Sar(b.Shl(p, 32), 32)))
				})
			}, func() {
				p := b.Var(b.Load64(b.Add(e, b.Shl(i, 3)), elemCellBase+8))
				b.If(ints, func() { p.Set(b.I2F(p.Get())) })
				s.kind.Set(b.Const(value.KindNumber))
				s.pay.Set(p.Get())
			})
		})
		b.If(b.Eq(s.kind.Get(), b.Const(value.KindMissing)), func() {
			b.If(b.Zero(v.plain), generic)
			s.kind.Set(b.Const(value.KindUndefined))
		})
		b.If(b.Eq(s.kind.Get(), b.Const(value.KindElemDesc)), generic)
	}
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), length), l.Break)
		b.Poll()
		read(i.Get())
		piece := arrPieceSize(b, s, ascii, generic)
		total.Set(b.Add(total.Get(), piece))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.Gt(total.Get(), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	d := allocStr(b, total.Get(), b.NonZero(ascii.Get()))
	b.If(b.Zero(ascii.Get()), func() { markASCII(b, d, value.StrAsciiNo) })
	p := b.Var(b.Add(d, b.Const(strBytes)))
	i.Set(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), length), l.Break)
		b.If(b.NonZero(i.Get()), func() {
			b.IfElse(b.NonZero(sepCell.Get()), func() {
				p.Set(copyBytes(b, p.Get(), b.Add(sepCell.Get(), b.Const(strBytes)), sepLen.Get()))
			}, func() {
				b.Store8(p.Get(), 0, b.Const(','))
				p.Set(b.Add(p.Get(), b.Const(1)))
			})
		})
		read(i.Get())
		p.Set(arrPutPiece(b, p.Get(), s))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.AnswerKind(value.KindString, d)
}

// arrEdgeRisk is whether string cell c may begin or end with half of a surrogate pair: a byte of 0xED
// at its first or its third from last, where the result's canonical form could merge it with the
// piece next to it.
func arrEdgeRisk(b *kbuild.B, c kbuild.V) kbuild.C {
	n := b.Load32(c, cellBody)
	risk := b.Var(b.Const(0))
	b.If(b.NonZero(n), func() {
		b.If(b.Eq(b.Load8(c, strBytes), b.Const(0xED)), func() { risk.Set(b.Const(1)) })
	})
	b.If(b.GeU(n, b.Const(3)), func() {
		b.If(b.Eq(b.Load8(b.Add(c, b.Sub(n, b.Const(3))), strBytes), b.Const(0xED)), func() { risk.Set(b.Const(1)) })
	})
	return b.NonZero(risk.Get())
}

// arrFlatCell is the flat cell of string payload p, or ask when it is a rope not yet flat.
func arrFlatCell(b *kbuild.B, p kbuild.V, ask func()) kbuild.V {
	c := b.Var(b.And(p, b.Const(0xffffffff)))
	b.If(b.Eq(b.Load8(c.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
		b.If(b.NonZero(b.Load32(c.Get(), consRight)), ask)
		c.Set(b.Load32(c.Get(), consLeft))
	})
	return c.Get()
}

// arrInt is whether the Number bits x are an integer under 2^53 in magnitude that is no -0, and
// the integer.
func arrInt(b *kbuild.B, x kbuild.V) (kbuild.C, kbuild.V) {
	i := b.F2I(x)
	ok := b.And2(b.Eq(b.I2F(i), x), b.LtU(b.Add(i, b.Const(1<<53)), b.Const(1<<54)))
	return ok, i
}

// arrDigits is how many decimal digits the word x under 10^16 has (1 for 0).
func arrDigits(b *kbuild.B, x kbuild.V) kbuild.V {
	n := b.Var(b.Const(1))
	pw := uint64(10)
	for k := 1; k < 16; k++ {
		b.If(b.GeU(x, b.Const(pw)), func() { n.Set(b.Const(uint64(k + 1))) })
		pw *= 10
	}
	return n.Get()
}

// arrPieceSize is the bytes the element s adds to the joined string, or asks for the generic join:
// null, undefined and a hole nothing, a boolean 4 or 5, a string its own, an integer its digits. A
// string that is not ASCII clears ascii, and asks when its edge could meet the next piece's.
func arrPieceSize(b *kbuild.B, s arrSlot, ascii *kbuild.Var, generic func()) kbuild.V {
	n := b.Var(b.Const(0))
	k := s.kind.Get()
	b.IfElse(b.Eq(k, b.Const(value.KindString)), func() {
		c := arrFlatCell(b, s.pay.Get(), generic)
		b.If(b.NotC(asciiOf(b, c)), func() {
			ascii.Set(b.Const(0))
			b.If(arrEdgeRisk(b, c), generic)
		})
		n.Set(b.Load32(c, cellBody))
	}, func() {
		b.IfElse(b.Eq(k, b.Const(value.KindNumber)), func() {
			ok, i := arrInt(b, s.pay.Get())
			b.If(b.NotC(ok), generic)
			neg := b.Lt(i, b.Const(0))
			mag := b.Var(i)
			b.If(neg, func() { mag.Set(b.Sub(b.Const(0), i)) })
			n.Set(arrDigits(b, mag.Get()))
			b.If(neg, func() { n.Set(b.Add(n.Get(), b.Const(1))) })
		}, func() {
			b.IfElse(b.Eq(k, b.Const(value.KindBool)), func() {
				n.Set(b.Const(4))
				b.If(b.Zero(s.pay.Get()), func() { n.Set(b.Const(5)) })
			}, func() {
				b.If(b.NotC(b.Or2(b.Eq(k, b.Const(value.KindUndefined)), b.Eq(k, b.Const(value.KindNull)))), generic)
			})
		})
	})
	return n.Get()
}

// arrPutPiece writes the element s at p, as arrPieceSize counted it, and answers the address after.
func arrPutPiece(b *kbuild.B, p kbuild.V, s arrSlot) kbuild.V {
	q := b.Var(p)
	k := s.kind.Get()
	b.If(b.Eq(k, b.Const(value.KindString)), func() {
		c := arrFlatCell(b, s.pay.Get(), b.Decline)
		q.Set(copyBytes(b, q.Get(), b.Add(c, b.Const(strBytes)), b.Load32(c, cellBody)))
	})
	b.If(b.Eq(k, b.Const(value.KindNumber)), func() {
		_, i := arrInt(b, s.pay.Get())
		neg := b.Lt(i, b.Const(0))
		mag := b.Var(i)
		b.If(neg, func() {
			mag.Set(b.Sub(b.Const(0), i))
			b.Store8(q.Get(), 0, b.Const('-'))
			q.Set(b.Add(q.Get(), b.Const(1)))
		})
		nd := arrDigits(b, mag.Get())
		end := b.Add(q.Get(), nd)
		at, x := b.Var(end), b.Var(mag.Get())
		b.Loop(func(l *kbuild.Loop) {
			d := divu10(b, x.Get())
			at.Set(b.Sub(at.Get(), b.Const(1)))
			b.Store8(at.Get(), 0, b.Add(b.Sub(x.Get(), b.Mul(d, b.Const(10))), b.Const('0')))
			x.Set(d)
			b.If(b.Zero(x.Get()), l.Break)
		})
		q.Set(end)
	})
	b.If(b.Eq(k, b.Const(value.KindBool)), func() {
		b.IfElse(b.NonZero(s.pay.Get()), func() {
			b.Store32(q.Get(), 0, b.Const(0x65757274))
			q.Set(b.Add(q.Get(), b.Const(4)))
		}, func() {
			b.Store32(q.Get(), 0, b.Const(0x736c6166))
			b.Store8(q.Get(), 4, b.Const('e'))
			q.Set(b.Add(q.Get(), b.Const(5)))
		})
	})
	return q.Get()
}

// arrFlatCount is how many elements flat of the dense array whose cell is e (length n, format fmt)
// adds to depth 1 or 0, or ok clear when a promoted slot or an array the machine code cannot flatten
// is there: a hole adds nothing; an element that is an array adds each element it has.
func arrFlatCount(b *kbuild.B, e, fmt, n, depth kbuild.V, spreads bool, arrayProto, idxFree kbuild.V, ok *kbuild.Var) kbuild.V {
	total := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		kind, pay := b.Var(b.Const(value.KindNumber)), b.Var(b.Const(0))
		present := b.Var(b.Const(1))
		b.IfElse(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {}, func() {
			a := b.Add(e, b.Shl(i.Get(), 4))
			kind.Set(b.Load64(a, elemCellBase))
			pay.Set(b.Load64(a, elemCellBase+8))
			b.If(b.Eq(kind.Get(), b.Const(value.KindElemDesc)), func() {
				ok.Set(b.Const(0))
				l.Break()
			})
			b.If(b.Eq(kind.Get(), b.Const(value.KindMissing)), func() {
				present.Set(b.Const(0))
				b.If(b.Ne(idxFree, arrayProto), func() {
					ok.Set(b.Const(0))
					l.Break()
				})
			})
		})
		b.If(b.NonZero(present.Get()), func() {
			spread := b.Var(b.Const(0))
			b.If(b.And2(b.Eq(kind.Get(), b.Const(value.KindObject)), b.NonZero(depth)), func() {
				if !spreads {
					return
				}
				ref := b.And(pay.Get(), b.Const(0xffffffff))
				cell := b.Load32(ref, objCell)
				b.If(b.Zero(cell), func() {
					ok.Set(b.Const(0))
					l.Break()
				})
				// A proxy and an array of a dictionary are arrays too, which the generic flat spreads.
				tag := b.Load8(cell, 0)
				b.If(b.Or2(b.Eq(tag, b.Const(uint64(value.TagProxy))), b.Eq(tag, b.Const(uint64(value.TagArrayDict)))), func() {
					ok.Set(b.Const(0))
					l.Break()
				})
				b.If(b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagElements))), func() {
					spread.Set(b.Const(1))
					inner := b.Load32(cell, cellBody+value.ElemLengthOff)
					f := b.Load8(cell, value.ElemFmtByteOff)
					good := b.Var(b.Const(0))
					b.If(b.And2(b.Eq(b.Load32(ref, mem.CellHeaderSize+value.ObjProtoOff), arrayProto), b.Zero(b.Load32(ref, mem.CellHeaderSize+value.ObjCountOff))), func() {
						b.If(b.LeU(inner, b.Load32(cell, cellBody+value.ElemCapOff)), func() { good.Set(b.Const(1)) })
					})
					b.If(b.Zero(good.Get()), func() {
						ok.Set(b.Const(0))
						l.Break()
					})
					c := arrFlatCount(b, cell, f, inner, b.Const(0), false, arrayProto, idxFree, ok)
					b.If(b.Zero(ok.Get()), l.Break)
					total.Set(b.Add(total.Get(), c))
				})
			})
			b.If(b.Zero(spread.Get()), func() { total.Set(b.Add(total.Get(), b.Const(1))) })
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	return total.Get()
}

// arrFlatCopy writes the elements arrFlatCount counted for cell e to the new cell d from index at on,
// and answers the index after.
func arrFlatCopy(b *kbuild.B, e, fmt, n, depth, d, at kbuild.V, spreads bool) kbuild.V {
	to := b.Var(at)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		kind := b.Var(b.Const(value.KindNumber))
		stride := b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtStrideBits))))
		pay := b.Var(b.Const(0))
		present := b.Var(b.Const(1))
		b.IfElse(stride, func() {}, func() {
			a := b.Add(e, b.Shl(i.Get(), 4))
			kind.Set(b.Load64(a, elemCellBase))
			pay.Set(b.Load64(a, elemCellBase+8))
			b.If(b.Eq(kind.Get(), b.Const(value.KindMissing)), func() { present.Set(b.Const(0)) })
		})
		b.If(b.NonZero(present.Get()), func() {
			spread := b.Var(b.Const(0))
			b.If(b.And2(b.Eq(kind.Get(), b.Const(value.KindObject)), b.NonZero(depth)), func() {
				if !spreads {
					return
				}
				cell := b.Load32(b.And(pay.Get(), b.Const(0xffffffff)), objCell)
				spread.Set(b.Const(1))
				to.Set(arrFlatCopy(b, cell, b.Load8(cell, value.ElemFmtByteOff), b.Load32(cell, cellBody+value.ElemLengthOff), b.Const(0), d, to.Get(), false))
			})
			b.If(b.Zero(spread.Get()), func() {
				arrCopyConcatSlot(b, e, fmt, i.Get(), d, to.Get())
				to.Set(b.Add(to.Get(), b.Const(1)))
			})
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	return to.Get()
}

// arrayFlat is flat(depth): a dense array of plain elements flattens to depth 0 or 1 in machine code
// (its nested arrays plain too: no named properties, Array.prototype their prototype) when the species
// is the plain array (CallArraySpecies); a deeper flattening, and any other receiver, is
// CallArrayFlatGeneric's.
func arrayFlat(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNeedsCoercion(b, 0))
	length := st.length
	depth := b.Var(jsIntArg(b, 0, b.Const(1)))
	b.If(b.Eq(st.phase, b.Const(arrCreate)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	generic := func() {
		b.Callback(coreout.CallArrayFlatGeneric, b.Const(arrCreate), length, arrUndefined(b), kbuild.Pair{Kind: length, Payload: depth.Get()})
	}
	b.If(b.Gt(depth.Get(), b.Const(1)), generic)
	v := newArrView(b, obj)
	b.If(b.Zero(v.elems.Get()), generic)
	e := v.elems.Get()
	n := b.Load32(e, cellBody+value.ElemLengthOff)
	b.If(b.Or2(b.Ne(n, length), b.GtU(n, b.Load32(e, cellBody+value.ElemCapOff))), generic)
	arrayProto := b.Load32(b.Const(0), mem.HdrArrayProto)
	idxFree := b.Load32(b.Const(0), mem.HdrIdxFreeProto)
	ok := b.Var(b.Const(1))
	b.If(b.Eq(v.plain, b.Const(0)), func() {
		b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtHoleyBit)))), func() { ok.Set(b.Const(0)) })
	})
	pos := b.Var(b.Const(0))
	b.If(b.Gt(depth.Get(), b.Const(0)), func() { pos.Set(b.Const(1)) })
	total := arrFlatCount(b, e, v.fmt, n, pos.Get(), true, arrayProto, idxFree, ok)
	b.If(b.Zero(ok.Get()), generic)
	b.If(b.GtU(total, b.Const(value.MaxDenseElems)), generic)
	arrSpeciesPlain(b, obj, st.phase, length, generic)
	d := newArrayFmt(b, total, value.ElemFmtHoley)
	arrFlatCopy(b, e, v.fmt, n, pos.Get(), d, b.Const(0), true)
	b.AnswerKind(value.KindObject, b.Sub(d, b.Const(exoObjTotal)))
}

// arrSpeciesPlain goes on when ArraySpeciesCreate of the array obj makes a plain array, which the
// realm's Array species protector proves in place for an array with no own properties over
// %Array.prototype%, and CallArraySpecies otherwise; it is generic when the species is another.
func arrSpeciesPlain(b *kbuild.B, obj, phase, length kbuild.V, generic func()) {
	b.If(b.NotC(arrSpeciesProven(b, obj)), func() {
		b.If(b.Ne(phase, b.Const(arrSpecies)), func() {
			b.Callback(coreout.CallArraySpecies, b.Const(arrSpecies), length, arrUndefined(b), arrUndefined(b))
		})
		b.If(b.Zero(b.CallAnswer().Payload), generic)
	})
}

// arrSpeciesProven is whether the realm's Array species protector stands and the array obj has no own
// properties over %Array.prototype%: ArraySpeciesCreate of it makes a plain array with no code run.
func arrSpeciesProven(b *kbuild.B, obj kbuild.V) kbuild.C {
	ok := b.Var(b.Const(0))
	b.If(b.NonZero(b.Load32(realmSlot(b, value.RealmArraySpeciesSlot, b.Const(0)), cellBody)), func() {
		b.If(b.And2(b.Eq(b.Load32(obj, cellBody+value.ObjProtoOff), b.Load32(b.Const(0), mem.HdrArrayProto)),
			b.Zero(b.Load32(obj, cellBody+value.ObjCountOff))), func() { ok.Set(b.Const(1)) })
	})
	return b.NonZero(ok.Get())
}
