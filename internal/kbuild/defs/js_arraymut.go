package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// arrMaxSafe is 2^53-1, the longest length an Array builtin makes.
const arrMaxSafe = 1<<53 - 1

// arrNever is a condition that never holds.
func arrNever(b *kbuild.B) kbuild.C { return b.Ne(b.Const(0), b.Const(0)) }

// arrState wraps its state word: idx above the phase.
func arrStateWord(b *kbuild.B, idx kbuild.V, phase uint64) kbuild.V {
	return b.Or(b.Shl(idx, arrPhaseBits), b.Const(phase))
}

// writable is whether the receiver is a dense array whose length is writable.
func (v *arrView) writable() kbuild.C {
	b := v.b
	return b.And2(b.NonZero(v.elems.Get()), b.Zero(b.And(b.Load32(v.elems.Get(), cellBody+value.ElemFlagsOff), b.Const(uint64(value.ArrayLengthNonWritable)))))
}

// stride8 is whether the elements are 8-byte payloads.
func (v *arrView) stride8() kbuild.C {
	return v.b.NonZero(v.b.And(v.fmt, v.b.Const(uint64(value.ElemFmtStrideBits))))
}

// arrCleanChain is 1 when an element stored at a new index of the array is the plain store pushChainClean
// proves: Array.prototype's prototype Object.prototype, neither with an indexed element. The running
// realm's prototypes prove it for an array of that realm, whichever the builtin's is.
func arrCleanChain(b *kbuild.B, obj kbuild.V) kbuild.V {
	ok := b.Var(b.Const(0))
	var arrayProto, objectProto kbuild.V
	b.AnyRealm(func() {
		arrayProto, objectProto = b.Load32(b.Const(0), mem.HdrArrayProto), b.Load32(b.Const(0), mem.HdrObjectProto)
	})
	b.If(b.And2(b.NonZero(arrayProto), b.Eq(b.Load32(obj, mem.CellHeaderSize+value.ObjProtoOff), arrayProto)), func() {
		ap := b.Load32(arrayProto, objCell)
		b.If(b.NonZero(ap), func() {
			b.If(b.Zero(b.Load32(ap, cellBody+value.ElemLengthOff)), func() {
				b.If(b.Eq(b.Load32(arrayProto, mem.CellHeaderSize+value.ObjProtoOff), objectProto), func() {
					b.If(b.And2(b.Zero(b.Load32(objectProto, mem.CellHeaderSize+value.ObjProtoOff)),
						b.Zero(b.And(b.Load32(objectProto, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry)))), func() {
						ok.Set(b.Const(1))
					})
				})
			})
		})
	})
	return ok.Get()
}

// arrInt32Exact is whether the Number bits x are an integer of 32 bits that is no -0.
func arrInt32Exact(b *kbuild.B, x kbuild.V) kbuild.C {
	i := b.F2I(x)
	return b.And2(b.Eq(b.I2F(i), x), b.Eq(b.Sar(b.Shl(i, 32), 32), i))
}

// arrArgsFit is 1 when every argument of the call can be stored in the elements of format fmt as they
// are: a 16-byte cell holds any value, a double cell Numbers, an int cell Numbers of 32 bits.
func arrArgsFit(b *kbuild.B, fmt kbuild.V, from kbuild.V) kbuild.V {
	ok := b.Var(b.Const(1))
	b.If(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {
		j := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(j.Get(), b.Argc()), l.Break)
			a := b.ArgAt(j.Get())
			b.If(b.NotC(arrIsNum(b, a.Kind)), func() {
				ok.Set(b.Const(0))
				l.Break()
			})
			b.If(b.NonZero(b.And(fmt, b.Const(uint64(value.ElemFmtIntBit)))), func() {
				b.If(b.NotC(arrInt32Exact(b, arrNumBits(b, a))), func() {
					ok.Set(b.Const(0))
					l.Break()
				})
			})
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
	return ok.Get()
}

// arrBarrier asks for mem.Barrier of the receiver's elements cell when it outlived a collection and
// is not yet traced for the references stored into it; idx is where the builtin resumes.
func arrBarrier(b *kbuild.B, v *arrView, length, idx kbuild.V) {
	b.If(b.NonZero(v.elems.Get()), func() { arrBarrierCell(b, v.elems.Get(), length, idx) })
}

// arrBarrierCell is arrBarrier of the cell at ref.
func arrBarrierCell(b *kbuild.B, ref, length, idx kbuild.V) {
	b.If(needsBarrier(b, ref), func() {
		b.Callback(coreout.CallBarrier, arrStateWord(b, idx, arrBar), length, arrUndefined(b), arrIndexPair(b, ref))
	})
}

// arrGrowCell replaces the elements cell of the array obj, whose first length slots are live, by a
// cell that holds newLen: twice the capacity, at least 4 and newLen, bumped from the allocation
// buffer with the format and the flags carried, the slots copied and a 16-byte cell's tail holes, as
// growElements makes it. The array takes the new cell's ref, which an old array outside the
// remembered set has traced first (CallBarrier). v.elems is the new cell.
func arrGrowCell(b *kbuild.B, v *arrView, obj, length, newLen kbuild.V) {
	e := v.elems.Get()
	arrBarrierCell(b, obj, length, b.Const(0))
	oldCap := b.Load32(e, cellBody+value.ElemCapOff)
	newCap := b.Var(b.Shl(oldCap, 1))
	b.If(b.LtU(newCap.Get(), b.Const(4)), func() { newCap.Set(b.Const(4)) })
	b.If(b.LtU(newCap.Get(), newLen), func() { newCap.Set(newLen) })
	b.If(b.GtU(newCap.Get(), b.Const(value.MaxDenseElems)), func() { newCap.Set(b.Const(value.MaxDenseElems)) })
	esize := b.Add(b.Shl(newCap.Get(), 4), b.Const(elemCellBase))
	cell := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.If(b.GtU(b.Add(cell, esize), b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(esize) })
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(cell, esize))
	b.Store64(cell, 0, b.Or(b.Or(b.Shl(esize, 32), b.Const(uint64(value.TagElements))), b.Shl(v.fmt, value.ElemFmtTagShift)))
	b.Store64(cell, cellBody+value.ElemLengthOff, b.Or(b.Shl(newCap.Get(), 32), length))
	b.Store64(cell, cellBody+value.ElemFlagsOff, b.Load32(e, cellBody+value.ElemFlagsOff))
	b.IfElse(v.stride8(), func() {
		copyBytes(b, b.Add(cell, b.Const(elemCellBase+8)), b.Add(e, b.Const(elemCellBase+8)), b.Shl(oldCap, 3))
	}, func() {
		copyBytes(b, b.Add(cell, b.Const(elemCellBase)), b.Add(e, b.Const(elemCellBase)), b.Shl(oldCap, 4))
		i := b.Var(oldCap)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), newCap.Get()), l.Break)
			slot := b.Add(cell, b.Shl(i.Get(), 4))
			b.Store64(slot, elemCellBase, b.Const(value.KindMissing))
			b.Store64(slot, elemCellBase+8, b.Const(0))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	b.Store32(obj, objCell, cell)
	v.elems.Set(cell)
}

// arrStore writes the pair p at index i of the elements cell e of format fmt, which fits it
// (arrArgsFit): a number is a payload in an 8-byte cell, any value in a 16-byte one, which a
// packed cell stamps holey for a value that is no Number.
func arrStore(b *kbuild.B, v *arrView, i kbuild.V, p kbuild.Pair) {
	e := v.elems.Get()
	b.IfElse(v.stride8(), func() {
		bits := b.Var(arrNumBits(b, p))
		b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtIntBit)))), func() { bits.Set(b.F2I(bits.Get())) })
		b.Store64(b.Add(e, b.Shl(i, 3)), elemCellBase+8, bits.Get())
	}, func() {
		kind, pay := b.Var(p.Kind), b.Var(p.Payload)
		b.If(b.Eq(p.Kind, b.Const(value.KindSmi)), func() {
			kind.Set(b.Const(value.KindNumber))
			pay.Set(arrNumBits(b, p))
		})
		slot := b.Add(e, b.Shl(i, 4))
		b.Store64(slot, elemCellBase, kind.Get())
		b.Store64(slot, elemCellBase+8, pay.Get())
		b.If(b.And2(b.Ne(kind.Get(), b.Const(value.KindNumber)), b.Eq(v.fmt, b.Const(uint64(value.ElemFmtPacked)))), func() {
			b.Store8(e, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley)))
		})
	})
}

// arrPlainRun is 1 when every slot of the cell's first n is present and plain (a promoted slot and a
// hole are neither); a cell whose format has no holey bit holds nothing else.
func arrPlainRun(b *kbuild.B, v *arrView, n kbuild.V) kbuild.V {
	ok := b.Var(b.Const(1))
	b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtHoleyBit)))), func() {
		e := v.elems.Get()
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			k := b.Load64(b.Add(e, b.Shl(i.Get(), 4)), elemCellBase)
			b.If(b.Or2(b.Eq(k, b.Const(value.KindMissing)), b.Eq(k, b.Const(value.KindElemDesc))), func() {
				ok.Set(b.Const(0))
				l.Break()
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	return ok.Get()
}

// arrayPush is push(...items): the items stored at the end of a dense array that takes them as plain
// stores (the same ones pushDense proves), its cell regrown (arrGrowCell) when it has not room;
// any other receiver gets each item by CallArraySet and then its length by CallArraySetLength.
func arrayPush(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNever(b))
	length := st.length
	argc := b.Argc()
	newLen := b.Add(length, argc)
	b.If(b.GtU(newLen, b.Const(arrMaxSafe)), func() { b.Raise("TypeError", "Array length exceeds the maximum safe integer") })
	b.If(b.Eq(st.phase, b.Const(arrSetLen)), func() { jsAnswerNumber(b, b.I2F(newLen)) })
	j := b.Var(b.Const(0))
	b.IfElse(b.Eq(st.phase, b.Const(arrSet)), func() { j.Set(b.Add(st.idx, b.Const(1))) }, func() {
		v := newArrView(b, obj)
		fast := b.Var(b.Const(0))
		b.If(b.NonZero(v.elems.Get()), func() {
			e := v.elems.Get()
			b.If(b.And2(v.writable(), b.Zero(b.And(b.Load32(obj, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)))), func() {
				b.If(b.And2(b.LeU(length, b.Load32(e, cellBody+value.ElemCapOff)), b.LeU(newLen, b.Const(value.MaxDenseElems))), func() {
					b.If(b.And2(b.NonZero(arrCleanChain(b, obj)), b.NonZero(arrArgsFit(b, v.fmt, b.Const(0)))), func() { fast.Set(b.Const(1)) })
				})
			})
		})
		b.If(b.NonZero(fast.Get()), func() {
			e := v.elems.Get()
			b.If(b.GtU(newLen, b.Load32(e, cellBody+value.ElemCapOff)), func() { arrGrowCell(b, v, obj, length, newLen) })
			arrBarrier(b, v, length, b.Const(0))
			i := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), argc), l.Break)
				arrStore(b, v, b.Add(length, i.Get()), b.ArgAt(i.Get()))
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			b.Store32(v.elems.Get(), cellBody+value.ElemLengthOff, newLen)
			b.If(b.And2(b.Zero(length), b.NonZero(argc)), func() { b.Store64(b.Const(0), mem.HdrIdxFreeProto, b.Const(0)) })
			jsAnswerNumber(b, b.I2F(newLen))
		})
	})
	b.If(b.LtU(j.Get(), argc), func() {
		b.Callback(coreout.CallArraySet, arrStateWord(b, j.Get(), arrSet), length, b.ArgAt(j.Get()), arrIndexPair(b, b.Add(length, j.Get())))
	})
	b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, arrUndefined(b), arrIndexPair(b, newLen))
}

// arrEmptyAnswer ends a pop or shift of an array of no elements: undefined, after the length is set
// to 0 (a dense array of a writable length is already).
func arrEmptyAnswer(b *kbuild.B, v *arrView, length kbuild.V) {
	b.If(b.Zero(length), func() {
		b.If(v.writable(), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
		b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, arrUndefined(b), arrIndexPair(b, b.Const(0)))
	})
}

// arrayPop is pop(): the last element of a dense array with no named properties and a writable
// length, its slot a hole and its length one less; any other receiver is Get, DeletePropertyOrThrow
// and Set of the length, by callbacks that pass the element on as their first operand.
func arrayPop(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNever(b))
	length := st.length
	last := b.Sub(length, b.Const(1))
	b.If(b.Eq(st.phase, b.Const(arrSetLen)), func() {
		f := b.CallFirst()
		b.Answer(f.Kind, f.Payload)
	})
	b.If(b.Eq(st.phase, b.Const(arrDel)), func() {
		b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, b.CallFirst(), arrIndexPair(b, last))
	})
	b.If(b.Eq(st.phase, b.Const(arrGet)), func() {
		b.Callback(coreout.CallArrayDelete, b.Const(arrDel), length, b.CallAnswer(), arrIndexPair(b, last))
	})
	v := newArrView(b, obj)
	arrEmptyAnswer(b, v, length)
	b.If(b.And2(v.writable(), b.Zero(b.Load32(obj, mem.CellHeaderSize+value.ObjCountOff))), func() {
		e := v.elems.Get()
		b.If(b.LeU(length, b.Load32(e, cellBody+value.ElemCapOff)), func() {
			s := newArrSlot(b)
			v.load(s, last)
			b.If(b.And2(b.NonZero(s.ok.Get()), b.NonZero(s.present.Get())), func() {
				b.If(b.NotC(v.stride8()), func() {
					slot := b.Add(e, b.Shl(last, 4))
					b.Store64(slot, elemCellBase, b.Const(value.KindMissing))
					b.Store64(slot, elemCellBase+8, b.Const(0))
				})
				b.Store32(e, cellBody+value.ElemLengthOff, last)
				b.Answer(s.kind.Get(), s.pay.Get())
			})
		})
	})
	b.Callback(coreout.CallArrayGet, b.Const(arrGet), length, arrUndefined(b), arrIndexPair(b, last))
}

// arrCopySlot copies the slot at index from of the cell e to index to, whatever its format.
func arrCopySlot(b *kbuild.B, v *arrView, from, to kbuild.V) {
	e := v.elems.Get()
	b.IfElse(v.stride8(), func() {
		b.Store64(b.Add(e, b.Shl(to, 3)), elemCellBase+8, b.Load64(b.Add(e, b.Shl(from, 3)), elemCellBase+8))
	}, func() {
		src, dst := b.Add(e, b.Shl(from, 4)), b.Add(e, b.Shl(to, 4))
		b.Store64(dst, elemCellBase, b.Load64(src, elemCellBase))
		b.Store64(dst, elemCellBase+8, b.Load64(src, elemCellBase+8))
	})
}

// arrayShift is shift(): a dense array of plain elements and a writable length moves them down in
// place, as shift moves them; any other receiver is Get of the first element, a CallArrayMove for
// each other (a hole shifts as a delete), then DeletePropertyOrThrow of the last and Set of the
// length. The first element passes through the callbacks as their first operand.
func arrayShift(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNever(b))
	length := st.length
	last := b.Sub(length, b.Const(1))
	moveOrDelete := func(next kbuild.V, first kbuild.Pair) {
		b.If(b.LtU(next, length), func() {
			b.Callback(coreout.CallArrayMove, arrStateWord(b, next, arrMove), length, first,
				kbuild.Pair{Kind: b.Sub(next, b.Const(1)), Payload: next})
		})
		b.Callback(coreout.CallArrayDelete, b.Const(arrDel), length, first, arrIndexPair(b, last))
	}
	b.If(b.Eq(st.phase, b.Const(arrSetLen)), func() {
		f := b.CallFirst()
		b.Answer(f.Kind, f.Payload)
	})
	b.If(b.Eq(st.phase, b.Const(arrDel)), func() {
		b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, b.CallFirst(), arrIndexPair(b, last))
	})
	b.If(b.Eq(st.phase, b.Const(arrMove)), func() {
		b.Poll()
		moveOrDelete(b.Add(st.idx, b.Const(1)), b.CallFirst())
	})
	b.If(b.Eq(st.phase, b.Const(arrGet)), func() {
		b.Poll()
		moveOrDelete(b.Const(1), b.CallAnswer())
	})
	v := newArrView(b, obj)
	arrEmptyAnswer(b, v, length)
	b.If(v.writable(), func() {
		e := v.elems.Get()
		b.If(b.LeU(length, b.Load32(e, cellBody+value.ElemCapOff)), func() {
			b.If(b.NonZero(arrPlainRun(b, v, length)), func() {
				// The first element is the answer, and the move writes over it: a run made again after
				// a poll has it as its first operand.
				b.If(b.And2(b.NotC(b.InGo()), b.GtU(length, b.Const(pollChunk))), b.Decline)
				s := newArrSlot(b)
				from := b.Var(b.Const(1))
				b.IfElse(b.Eq(st.phase, b.Const(arrPolled)), func() {
					f := b.CallFirst()
					s.kind.Set(f.Kind)
					s.pay.Set(f.Payload)
					from.Set(st.idx)
				}, func() {
					v.load(s, b.Const(0))
					b.PollAtFirst(arrStateWord(b, b.Const(1), arrPolled), length, kbuild.Pair{Kind: s.kind.Get(), Payload: s.pay.Get()})
				})
				i := b.Var(from.Get())
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(i.Get(), length), l.Break)
					b.If(b.And2(b.Zero(b.And(i.Get(), b.Const(pollChunk-1))), b.Ne(i.Get(), from.Get())), func() {
						b.PollAtFirst(arrStateWord(b, i.Get(), arrPolled), length, kbuild.Pair{Kind: s.kind.Get(), Payload: s.pay.Get()})
					})
					arrCopySlot(b, v, i.Get(), b.Sub(i.Get(), b.Const(1)))
					i.Set(b.Add(i.Get(), b.Const(1)))
				})
				b.If(b.NotC(v.stride8()), func() {
					slot := b.Add(e, b.Shl(last, 4))
					b.Store64(slot, elemCellBase, b.Const(value.KindMissing))
					b.Store64(slot, elemCellBase+8, b.Const(0))
				})
				b.Store32(e, cellBody+value.ElemLengthOff, last)
				b.Answer(s.kind.Get(), s.pay.Get())
			})
		})
	})
	b.Callback(coreout.CallArrayGet, b.Const(arrGet), length, arrUndefined(b), arrIndexPair(b, b.Const(0)))
}

// arrayUnshift is unshift(...items): a dense array of plain elements that takes the items as plain
// stores moves its elements up in place (its cell regrown, arrGrowCell) and stores the items; any
// other receiver is a CallArrayMove for each element from the top down, a CallArraySet for each
// item, then Set of the length.
func arrayUnshift(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNever(b))
	length := st.length
	argc := b.Argc()
	newLen := b.Add(length, argc)
	b.If(b.GtU(newLen, b.Const(arrMaxSafe)), func() { b.Raise("TypeError", "Array length exceeds the maximum safe integer") })
	b.If(b.Eq(st.phase, b.Const(arrSetLen)), func() { jsAnswerNumber(b, b.I2F(newLen)) })
	setItem := func(j kbuild.V) {
		b.If(b.LtU(j, argc), func() {
			b.Callback(coreout.CallArraySet, arrStateWord(b, j, arrSet), length, b.ArgAt(j), arrIndexPair(b, j))
		})
		b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, arrUndefined(b), arrIndexPair(b, newLen))
	}
	moveDown := func(i kbuild.V) {
		b.If(b.NonZero(i), func() {
			b.Poll()
			b.Callback(coreout.CallArrayMove, arrStateWord(b, i, arrMove), length, arrUndefined(b),
				kbuild.Pair{Kind: b.Sub(b.Add(i, argc), b.Const(1)), Payload: b.Sub(i, b.Const(1))})
		})
		setItem(b.Const(0))
	}
	b.If(b.Eq(st.phase, b.Const(arrSet)), func() { setItem(b.Add(st.idx, b.Const(1))) })
	b.If(b.Eq(st.phase, b.Const(arrMove)), func() { moveDown(b.Sub(st.idx, b.Const(1))) })
	v := newArrView(b, obj)
	fast := b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		b.If(b.And2(v.writable(), b.Zero(b.And(b.Load32(obj, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjNonExtensible)))), func() {
			b.If(b.And2(b.LeU(length, b.Load32(e, cellBody+value.ElemCapOff)), b.LeU(newLen, b.Const(value.MaxDenseElems))), func() {
				b.If(b.And2(b.NonZero(arrCleanChain(b, obj)), b.NonZero(arrArgsFit(b, v.fmt, b.Const(0)))), func() {
					b.If(b.NonZero(arrPlainRun(b, v, length)), func() { fast.Set(b.Const(1)) })
				})
			})
		})
	})
	b.If(b.NonZero(fast.Get()), func() {
		// The move from the top down, step k moving the element at length-1-k, polls every pollChunk
		// steps; a run made again resumes at the step (arrPolled), its cell grown already.
		b.If(b.And2(b.NotC(b.InGo()), b.GtU(length, b.Const(pollChunk))), b.Decline)
		from := b.Var(b.Const(0))
		b.IfElse(b.Eq(st.phase, b.Const(arrPolled)), func() { from.Set(st.idx) }, func() {
			b.PollAt(arrStateWord(b, b.Const(0), arrPolled), length)
		})
		e := v.elems.Get()
		b.If(b.GtU(newLen, b.Load32(e, cellBody+value.ElemCapOff)), func() { arrGrowCell(b, v, obj, length, newLen) })
		arrBarrier(b, v, length, b.Const(0))
		k := b.Var(from.Get())
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), length), l.Break)
			b.If(b.And2(b.Zero(b.And(k.Get(), b.Const(pollChunk-1))), b.Ne(k.Get(), from.Get())), func() {
				b.PollAt(arrStateWord(b, k.Get(), arrPolled), length)
			})
			i := b.Sub(b.Sub(length, k.Get()), b.Const(1))
			arrCopySlot(b, v, i, b.Add(i, argc))
			k.Set(b.Add(k.Get(), b.Const(1)))
		})
		j := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(j.Get(), argc), l.Break)
			arrStore(b, v, j.Get(), b.ArgAt(j.Get()))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
		b.Store32(v.elems.Get(), cellBody+value.ElemLengthOff, newLen)
		b.If(b.And2(b.Zero(length), b.NonZero(argc)), func() { b.Store64(b.Const(0), mem.HdrIdxFreeProto, b.Const(0)) })
		jsAnswerNumber(b, b.I2F(newLen))
	})
	b.If(b.Zero(argc), func() {
		b.If(v.writable(), func() { jsAnswerNumber(b, b.I2F(newLen)) })
		b.Callback(coreout.CallArraySetLength, b.Const(arrSetLen), length, arrUndefined(b), arrIndexPair(b, newLen))
	})
	moveDown(length)
}

// arrFromArg is relativeIndex of argument i: ToIntegerOrInfinity counted from the end when negative
// and clamped to [0, length], dflt for a missing or undefined argument.
func arrFromArg(b *kbuild.B, i int, length, dflt kbuild.V) kbuild.V {
	k := b.Var(jsIntArg(b, i, dflt))
	b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(maxs(b, b.Add(length, k.Get()), b.Const(0))) })
	b.If(b.Gt(k.Get(), length), func() { k.Set(length) })
	return k.Get()
}

// arrayFill is fill(value, start, end): each index of the range Set to the value, a plain store
// into a slot of a dense array that has one the format takes, CallArraySet for any other.
func arrayFill(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, b.Or2(arrNeedsCoercion(b, 1), arrNeedsCoercion(b, 2)))
	length := st.length
	vk, vp := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		vk.Set(b.Arg(0).Kind)
		vp.Set(b.Arg(0).Payload)
	})
	val := kbuild.Pair{Kind: vk.Get(), Payload: vp.Get()}
	start := arrFromArg(b, 1, length, b.Const(0))
	end := arrFromArg(b, 2, length, length)
	k := b.Var(start)
	b.If(b.Eq(st.phase, b.Const(arrSet)), func() { k.Set(b.Add(st.idx, b.Const(1))) })
	b.If(b.Eq(st.phase, b.Const(arrBar)), func() { k.Set(st.idx) })
	v := newArrView(b, obj)
	s := newArrSlot(b)
	fits := b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		one := b.Var(b.Const(1))
		b.If(v.stride8(), func() {
			b.If(b.NotC(arrIsNum(b, val.Kind)), func() { one.Set(b.Const(0)) })
			b.If(b.And2(b.NonZero(one.Get()), b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtIntBit))))), func() {
				b.If(b.NotC(arrInt32Exact(b, arrNumBits(b, val))), func() { one.Set(b.Const(0)) })
			})
		})
		fits.Set(one.Get())
	})
	extensible, upto := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.NonZero(v.elems.Get()), func() {
		upto.Set(mins(b, b.Load32(v.elems.Get(), cellBody+value.ElemLengthOff), b.Load32(v.elems.Get(), cellBody+value.ElemCapOff)))
		b.If(b.Zero(b.And(b.Load32(obj, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjNonExtensible))), func() { extensible.Set(b.Const(1)) })
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Ge(k.Get(), end), l.Break)
		b.Poll()
		v.load(s, k.Get())
		// A hole of a plain array within its length is a store when the array is extensible: the
		// [[Set]] finds nothing on the chain and creates the element.
		hole := b.And2(b.NonZero(s.ok.Get()), b.And2(b.NonZero(extensible.Get()), b.LtU(k.Get(), upto.Get())))
		plain := b.And2(b.NonZero(fits.Get()), b.And2(b.NonZero(s.ok.Get()), b.Or2(b.NonZero(s.present.Get()), hole)))
		b.IfElse(plain, func() {
			arrBarrier(b, v, length, k.Get())
			arrStore(b, v, k.Get(), val)
		}, func() {
			b.Callback(coreout.CallArraySet, arrStateWord(b, k.Get(), arrSet), length, val, arrIndexPair(b, k.Get()))
		})
		k.Set(b.Add(k.Get(), b.Const(1)))
	})
	r := b.Recv()
	b.Answer(r.Kind, r.Payload)
}

// arrayReverse is reverse(): a dense array whose slots are all plain elements swaps each pair of
// indexes from the ends in place; any other receiver swaps a pair of plain elements in place and
// makes any other pair's HasProperty, Get, Set and DeletePropertyOrThrow steps by CallArraySwap. A
// run swaps pairs only where the run made again resumes after them, as a swap made twice undoes
// itself: a run from machine code takes the in-place path of at most pollChunk elements, the one
// that never polls, or declines before it swaps (V8 takes its fast path or its generic one before
// the first step too).
func arrayReverse(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNever(b))
	length := st.length
	lo := b.Var(b.Const(0))
	b.If(b.Eq(st.phase, b.Const(arrSwap)), func() { lo.Set(b.Add(st.idx, b.Const(1))) })
	b.If(b.Eq(st.phase, b.Const(arrPolled)), func() { lo.Set(st.idx) })
	from := b.Var(lo.Get())
	v := newArrView(b, obj)
	swap := func(i, j kbuild.V) {
		e := v.elems.Get()
		b.IfElse(v.stride8(), func() {
			p, q := b.Add(e, b.Shl(i, 3)), b.Add(e, b.Shl(j, 3))
			x, y := b.Load64(p, elemCellBase+8), b.Load64(q, elemCellBase+8)
			b.Store64(p, elemCellBase+8, y)
			b.Store64(q, elemCellBase+8, x)
		}, func() {
			p, q := b.Add(e, b.Shl(i, 4)), b.Add(e, b.Shl(j, 4))
			xk, xp := b.Load64(p, elemCellBase), b.Load64(p, elemCellBase+8)
			yk, yp := b.Load64(q, elemCellBase), b.Load64(q, elemCellBase+8)
			b.Store64(p, elemCellBase, yk)
			b.Store64(p, elemCellBase+8, yp)
			b.Store64(q, elemCellBase, xk)
			b.Store64(q, elemCellBase+8, xp)
		})
	}
	// pollAt polls every pollChunk pairs past the first a run swaps, the run made again resuming at
	// the pair it stopped at.
	pollAt := func(i kbuild.V) {
		b.If(b.And2(b.Zero(b.And(i, b.Const(pollChunk-1))), b.Ne(i, from.Get())), func() {
			b.PollAt(arrStateWord(b, i, arrPolled), length)
		})
	}
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		// A run resumed after callbacks works with the length read before them.
		within := b.And2(b.LeU(length, b.Load32(e, cellBody+value.ElemLengthOff)), b.LeU(length, b.Load32(e, cellBody+value.ElemCapOff)))
		b.If(within, func() {
			b.If(b.NonZero(arrPlainRun(b, v, length)), func() {
				b.If(b.And2(b.NotC(b.InGo()), b.GtU(length, b.Const(pollChunk))), b.Decline)
				b.Loop(func(l *kbuild.Loop) {
					hi := b.Sub(b.Sub(length, b.Const(1)), lo.Get())
					b.If(b.Ge(lo.Get(), hi), l.Break)
					pollAt(lo.Get())
					swap(lo.Get(), hi)
					lo.Set(b.Add(lo.Get(), b.Const(1)))
				})
				r := b.Recv()
				b.Answer(r.Kind, r.Payload)
			})
		})
	})
	b.If(b.NotC(b.InGo()), b.Decline)
	s1, s2 := newArrSlot(b), newArrSlot(b)
	b.Loop(func(l *kbuild.Loop) {
		hi := b.Sub(b.Sub(length, b.Const(1)), lo.Get())
		b.If(b.Ge(lo.Get(), hi), l.Break)
		pollAt(lo.Get())
		v.load(s1, lo.Get())
		v.load(s2, hi)
		both := b.And2(b.And2(b.NonZero(s1.ok.Get()), b.NonZero(s1.present.Get())), b.And2(b.NonZero(s2.ok.Get()), b.NonZero(s2.present.Get())))
		b.IfElse(both, func() { swap(lo.Get(), hi) }, func() {
			b.Callback(coreout.CallArraySwap, arrStateWord(b, lo.Get(), arrSwap), length, arrUndefined(b),
				kbuild.Pair{Kind: hi, Payload: lo.Get()})
		})
		lo.Set(b.Add(lo.Get(), b.Const(1)))
	})
	r := b.Recv()
	b.Answer(r.Kind, r.Payload)
}

// arraySplice is splice(start, deleteCount, ...items) over a dense array of plain elements with no
// named properties, a writable length, a clean chain and %Array% for species (arrSpeciesProven):
// the removed elements copied into a new plain array, the rest moved in place, the cell regrown
// (arrGrowCell) when the items need room, and the items stored. Any other call, and an array longer
// than pollChunk, is the Go builtin's, run whole (CallWhole).
func arraySplice(b *kbuild.B) {
	wholeAnswer(b)
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { whole(b, coreout.WholeArraySplice) })
	obj := this.Payload
	argc := b.Argc()
	for i := range 2 {
		b.If(arrNeedsCoercion(b, i), func() { whole(b, coreout.WholeArraySplice) })
	}
	v := newArrView(b, obj)
	b.If(b.Zero(v.elems.Get()), func() { whole(b, coreout.WholeArraySplice) })
	e := v.elems.Get()
	length := b.Load32(e, cellBody+value.ElemLengthOff)
	b.If(b.Or2(b.GtU(length, b.Load32(e, cellBody+value.ElemCapOff)), b.GtU(length, b.Const(pollChunk))), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.NotC(v.writable()), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.NonZero(b.And(b.Load32(obj, mem.CellHeaderSize+value.ObjFlagsOff), b.Const(value.ObjNonExtensible))), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.NotC(arrSpeciesProven(b, obj)), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.Zero(arrCleanChain(b, obj)), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.Zero(arrPlainRun(b, v, length)), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.Zero(arrArgsFit(b, v.fmt, b.Const(2))), func() { whole(b, coreout.WholeArraySplice) })
	start := arrFromArg(b, 0, length, b.Const(0))
	dc := b.Var(b.Const(0))
	b.If(b.Eq(argc, b.Const(1)), func() { dc.Set(b.Sub(length, start)) })
	b.If(b.GtU(argc, b.Const(1)), func() {
		dc.Set(mins(b, maxs(b, jsIntArg(b, 1, b.Const(0)), b.Const(0)), b.Sub(length, start)))
	})
	items := b.Var(b.Const(0))
	b.If(b.GtU(argc, b.Const(2)), func() { items.Set(b.Sub(argc, b.Const(2))) })
	newLen := b.Sub(b.Add(length, items.Get()), dc.Get())
	b.If(b.GtU(newLen, b.Const(value.MaxDenseElems)), func() { whole(b, coreout.WholeArraySplice) })
	b.If(b.NonZero(items.Get()), func() {
		arrBarrier(b, v, length, b.Const(0))
		b.If(b.GtU(newLen, b.Load32(v.elems.Get(), cellBody+value.ElemCapOff)), func() { arrGrowCell(b, v, obj, length, newLen) })
	})
	d := newArrayFmt(b, dc.Get(), value.ElemFmtPacked)
	holey := b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), dc.Get()), l.Break)
		b.If(b.NonZero(arrCopyOut(b, v.elems.Get(), v.fmt, b.Add(start, i.Get()), d, i.Get())), func() { holey.Set(b.Const(1)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	b.If(b.NonZero(holey.Get()), func() { b.Store8(d, value.ElemFmtByteOff, b.Const(uint64(value.ElemFmtHoley))) })
	from := b.Add(start, dc.Get())
	to := b.Add(start, items.Get())
	b.If(b.LtU(items.Get(), dc.Get()), func() {
		k := b.Var(from)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), length), l.Break)
			arrCopySlot(b, v, k.Get(), b.Sub(b.Add(k.Get(), to), from))
			k.Set(b.Add(k.Get(), b.Const(1)))
		})
		b.If(b.NotC(v.stride8()), func() {
			k := b.Var(newLen)
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(k.Get(), length), l.Break)
				slot := b.Add(v.elems.Get(), b.Shl(k.Get(), 4))
				b.Store64(slot, elemCellBase, b.Const(value.KindMissing))
				b.Store64(slot, elemCellBase+8, b.Const(0))
				k.Set(b.Add(k.Get(), b.Const(1)))
			})
		})
	})
	b.If(b.GtU(items.Get(), dc.Get()), func() {
		k := b.Var(length)
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.LeU(k.Get(), from), l.Break)
			k.Set(b.Sub(k.Get(), b.Const(1)))
			arrCopySlot(b, v, k.Get(), b.Sub(b.Add(k.Get(), to), from))
		})
	})
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(j.Get(), items.Get()), l.Break)
		arrStore(b, v, b.Add(start, j.Get()), b.ArgAt(b.Add(j.Get(), b.Const(2))))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	b.Store32(v.elems.Get(), cellBody+value.ElemLengthOff, newLen)
	b.If(b.And2(b.Zero(length), b.NonZero(newLen)), func() { b.Store64(b.Const(0), mem.HdrIdxFreeProto, b.Const(0)) })
	b.AnswerKind(value.KindObject, b.Sub(d, b.Const(exoObjTotal)))
}
