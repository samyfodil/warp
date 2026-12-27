package defs

import (
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ArrayOf", Core: true, JS: []kbuild.Binding{{Holder: "Array", Name: "of"}}, Build: arrayOf})
	for _, d := range []struct {
		name, fn string
		build    func(b *kbuild.B)
	}{
		{"ArrayIndexOf", "indexOf", func(b *kbuild.B) { arraySearch(b, searchFwd) }},
		{"ArrayLastIndexOf", "lastIndexOf", func(b *kbuild.B) { arraySearch(b, searchBack) }},
		{"ArrayIncludes", "includes", func(b *kbuild.B) { arraySearch(b, searchZero) }},
		{"ArrayAt", "at", arrayAt},
		{"ArrayPush", "push", arrayPush},
		{"ArrayPop", "pop", arrayPop},
		{"ArrayShift", "shift", arrayShift},
		{"ArrayUnshift", "unshift", arrayUnshift},
		{"ArrayFill", "fill", arrayFill},
		{"ArrayReverse", "reverse", arrayReverse},
		{"ArraySlice", "slice", arraySlice},
		{"ArraySplice", "splice", arraySplice},
		{"ArrayConcat", "concat", arrayConcat},
		{"ArrayJoin", "join", arrayJoin},
		{"ArrayFlat", "flat", arrayFlat},
	} {
		kbuild.Register(kbuild.Def{Name: d.name, Core: true, JS: []kbuild.Binding{{Holder: "Array.prototype", Name: d.fn}}, Build: d.build})
	}
}

// The states an Array builtin resumes at, in the low bits of the state word, the index it works on
// above them (the length in aux). arrLen is a run that has the receiver's length at CallAnswer;
// arrPolled is a move in place resuming at the step after a poll; the others have the answer of the
// callback that asks for that step of the index.
const (
	arrLen = 1 + iota
	arrHas
	arrGet
	arrEq
	arrSet
	arrDel
	arrSetLen
	arrMove
	arrSwap
	arrSpecies
	arrBar
	arrSpeciesNew
	arrCreate
	arrPolled
	arrPhaseBits = 4
)

// arrThis is the receiver as an object, which ToObject makes of any other value (and which raises for
// null and undefined).
func arrThis(b *kbuild.B) kbuild.V {
	this := b.Recv()
	b.If(b.NotC(isObjectKind(b, this.Kind)), func() { b.JSCoerceThis(coreout.CoerceObject) })
	return this.Payload
}

// arrUndefined is the pair of undefined.
func arrUndefined(b *kbuild.B) kbuild.Pair {
	return kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
}

// arrIndexPair is the pair a callback takes an index in: the integer word idx as the payload.
func arrIndexPair(b *kbuild.B, idx kbuild.V) kbuild.Pair {
	return kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: idx}
}

// arrState is where a run of an Array builtin stands: length is LengthOfArrayLike of the receiver,
// phase the step the run resumes at (0 for a run that starts at the first index) and idx the index it
// resumes at.
type arrState struct{ length, phase, idx kbuild.V }

// arrLength is the receiver's length: a dense array's own, read inline; any other receiver's by
// CallArrayLength. forceCall takes the callback for a dense array too, for a builtin whose arguments'
// conversion, which may change the array, comes after the length is read.
func arrLength(b *kbuild.B, obj kbuild.V, forceCall kbuild.C) arrState {
	st := b.Resume()
	phase := b.Var(b.And(st, b.Const(1<<arrPhaseBits-1)))
	idx := b.ShrU(st, arrPhaseBits)
	length := b.Var(b.ResumeAux())
	b.If(b.Zero(st), func() {
		cell := b.Load32(obj, objCell)
		dense := b.And2(b.NonZero(cell), b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagElements))))
		b.If(b.NotC(b.And2(dense, b.NotC(forceCall))), func() {
			b.Callback(coreout.CallArrayLength, b.Const(arrLen), b.Const(0), arrUndefined(b), arrUndefined(b))
		})
		length.Set(b.Load32(cell, cellBody+value.ElemLengthOff))
	})
	b.If(b.Eq(st, b.Const(arrLen)), func() { length.Set(b.F2I(b.CallAnswer().Payload)) })
	b.If(b.Eq(phase.Get(), b.Const(arrLen)), func() { phase.Set(b.Const(0)) })
	return arrState{length.Get(), phase.Get(), idx}
}

// arrView is a receiver as the dense array it may be.
type arrView struct {
	b     *kbuild.B
	elems *kbuild.Var // its elements cell, 0 for any other receiver
	fmt   kbuild.V
	plain kbuild.V // a hole of it is undefined: no own named property, no indexed one inherited
}

func newArrView(b *kbuild.B, obj kbuild.V) *arrView {
	cell := b.Load32(obj, objCell)
	elems := b.Var(b.Const(0))
	b.If(b.NonZero(cell), func() {
		b.If(b.Eq(b.Load8(cell, 0), b.Const(uint64(value.TagElements))), func() { elems.Set(cell) })
	})
	plain := b.Var(b.Const(0))
	proto := b.Load32(obj, mem.CellHeaderSize+value.ObjProtoOff)
	b.If(b.And2(b.Zero(b.Load32(obj, mem.CellHeaderSize+value.ObjCountOff)), b.Eq(proto, b.Load32(b.Const(0), mem.HdrIdxFreeProto))), func() {
		b.If(b.NonZero(proto), func() { plain.Set(b.Const(1)) })
	})
	return &arrView{b: b, elems: elems, fmt: b.Load8(elems.Get(), value.ElemFmtByteOff), plain: plain.Get()}
}

// An arrSlot is what reading an index of an array gives: ok when the machine code has it (any other
// index is for CallArrayHas or CallArrayGet), present when the index holds an element (a hole read
// as undefined is not), and its pair.
type arrSlot struct{ ok, present, kind, pay *kbuild.Var }

func newArrSlot(b *kbuild.B) arrSlot {
	return arrSlot{b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))}
}

// load reads index i (below the length the call works with) into s. An index of a cell's length or
// beyond is a hole, and a hole is undefined when the array is plain; a slot that is a promoted
// property is for the callbacks.
func (v *arrView) load(s arrSlot, i kbuild.V) {
	b := v.b
	s.ok.Set(b.Const(0))
	s.present.Set(b.Const(0))
	s.kind.Set(b.Const(value.KindUndefined))
	s.pay.Set(b.Const(0))
	hole := func() {
		b.If(b.NonZero(v.plain), func() { s.ok.Set(b.Const(1)) })
	}
	b.If(b.NonZero(v.elems.Get()), func() {
		e := v.elems.Get()
		length := b.Load32(e, cellBody+value.ElemLengthOff)
		capn := b.Load32(e, cellBody+value.ElemCapOff)
		upto := mins(b, length, capn)
		b.IfElse(b.LtU(i, upto), func() {
			b.IfElse(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtStrideBits)))), func() {
				p := b.Var(b.Load64(b.Add(e, b.Shl(i, 3)), elemCellBase+8))
				b.If(b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtIntBit)))), func() { p.Set(b.I2F(p.Get())) })
				s.ok.Set(b.Const(1))
				s.present.Set(b.Const(1))
				s.kind.Set(b.Const(value.KindNumber))
				s.pay.Set(p.Get())
			}, func() {
				a := b.Add(e, b.Shl(i, 4))
				k, p := b.Load64(a, elemCellBase), b.Load64(a, elemCellBase+8)
				b.IfElse(b.Eq(k, b.Const(value.KindMissing)), hole, func() {
					b.If(b.Ne(k, b.Const(value.KindElemDesc)), func() {
						s.ok.Set(b.Const(1))
						s.present.Set(b.Const(1))
						s.kind.Set(k)
						s.pay.Set(p)
						b.If(b.Eq(k, b.Const(value.KindSmi)), func() {
							s.kind.Set(b.Const(value.KindNumber))
							s.pay.Set(b.I2F(b.Sar(b.Shl(p, 32), 32)))
						})
					})
				})
			})
		}, hole)
	})
}

// arrNumBits is the Number bits of a Number or Smi pair.
func arrNumBits(b *kbuild.B, p kbuild.Pair) kbuild.V {
	v := b.Var(p.Payload)
	b.If(b.Eq(p.Kind, b.Const(value.KindSmi)), func() { v.Set(b.I2F(b.Sar(b.Shl(p.Payload, 32), 32))) })
	return v.Get()
}

func arrIsNum(b *kbuild.B, k kbuild.V) kbuild.C {
	return b.Or2(b.Eq(k, b.Const(value.KindNumber)), b.Eq(k, b.Const(value.KindSmi)))
}

// arrEquals sets res to a === c, or with zero SameValueZero of them. Two ropes, and BigInts of two
// cells, are for ask, which asks the caller.
func arrEquals(b *kbuild.B, res *kbuild.Var, a, c kbuild.Pair, zero bool, ask func()) {
	res.Set(b.Const(0))
	b.IfElse(b.And2(arrIsNum(b, a.Kind), arrIsNum(b, c.Kind)), func() {
		x, y := arrNumBits(b, a), arrNumBits(b, c)
		b.If(b.And2(b.Zero(b.And(x, b.Const(jsMagMask))), b.Zero(b.And(y, b.Const(jsMagMask)))), func() { res.Set(b.Const(1)) })
		b.If(b.And2(b.Eq(x, y), b.NotC(jsIsNaN(b, x))), func() { res.Set(b.Const(1)) })
		if zero {
			b.If(b.And2(jsIsNaN(b, x), jsIsNaN(b, y)), func() { res.Set(b.Const(1)) })
		}
	}, func() {
		b.If(b.Eq(a.Kind, c.Kind), func() {
			b.IfElse(b.Eq(a.Kind, b.Const(value.KindString)), func() {
				pa, pc := b.And(a.Payload, b.Const(0xffffffff)), b.And(c.Payload, b.Const(0xffffffff))
				b.IfElse(b.Eq(pa, pc), func() { res.Set(b.Const(1)) }, func() {
					ca, cc, rope := b.Var(pa), b.Var(pc), b.Var(b.Const(0))
					for _, s := range []*kbuild.Var{ca, cc} {
						b.If(b.Eq(b.Load8(s.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
							b.IfElse(b.NonZero(b.Load32(s.Get(), consRight)), func() { rope.Set(b.Const(1)) }, func() {
								s.Set(b.Load32(s.Get(), consLeft))
							})
						})
					}
					b.If(b.NonZero(rope.Get()), ask)
					n := b.Load32(ca.Get(), cellBody)
					b.If(b.Eq(n, b.Load32(cc.Get(), cellBody)), func() {
						b.If(bytesEq(b, b.Add(ca.Get(), b.Const(strBytes)), b.Add(cc.Get(), b.Const(strBytes)), n), func() { res.Set(b.Const(1)) })
					})
				})
			}, func() {
				b.IfElse(b.Eq(a.Kind, b.Const(value.KindBigInt)), func() {
					b.IfElse(b.Eq(a.Payload, c.Payload), func() { res.Set(b.Const(1)) }, ask)
				}, func() {
					b.If(b.Eq(a.Payload, c.Payload), func() { res.Set(b.Const(1)) })
				})
			})
		})
	})
}

const (
	searchFwd = iota
	searchBack
	searchZero
)

// arrayFromIndex is the first index a forward search looks at: fromIndex counted from the end when
// negative, 0 for a missing or undefined one. A start past the last index is found by the caller
// (start >= length).
func arrayFromIndex(b *kbuild.B, length, n kbuild.V) kbuild.V {
	start := b.Var(n)
	b.If(b.Lt(n, b.Const(0)), func() {
		start.Set(maxs(b, b.Add(length, n), b.Const(0)))
	})
	return start.Get()
}

// arrNeedsCoercion is whether argument i is one jsIntArg converts.
func arrNeedsCoercion(b *kbuild.B, i int) kbuild.C {
	a := b.Arg(i)
	return b.And2(b.GtU(b.Argc(), b.Const(uint64(i))), b.NotC(b.Or2(b.Eq(a.Kind, b.Const(value.KindUndefined)), b.Eq(a.Kind, b.Const(value.KindNumber)))))
}

// arraySearch is indexOf, lastIndexOf and includes: the receiver's length first (even where the
// arguments' conversion would change it), then fromIndex, then each index in turn. indexOf and
// lastIndexOf skip a hole, which they ask CallArrayHas about unless the array is plain; includes reads
// each index as undefined when nothing is there. The elements compare by ===, includes by
// SameValueZero.
func arraySearch(b *kbuild.B, mode int) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNeedsCoercion(b, 1))
	length := st.length
	notFoundAnswer := func() {
		if mode == searchZero {
			answerBool(b, b.Const(0))
		} else {
			jsAnswerNumber(b, b.Const(math.Float64bits(-1)))
		}
	}
	b.If(b.Zero(length), notFoundAnswer)
	start := b.Var(b.Const(0))
	if mode == searchBack {
		last := b.Sub(length, b.Const(1))
		start.Set(last)
		b.If(b.GtU(b.Argc(), b.Const(1)), func() {
			n := jsIntArg(b, 1, b.Const(0))
			b.IfElse(b.Ge(n, b.Const(0)), func() { start.Set(mins(b, n, last)) }, func() {
				b.IfElse(b.Ge(n, b.Sub(b.Const(0), length)), func() { start.Set(b.Add(length, n)) }, func() { start.Set(b.ConstI(-1)) })
			})
		})
	} else {
		n := jsIntArg(b, 1, b.Const(0))
		b.If(b.Ge(n, length), notFoundAnswer)
		start.Set(arrayFromIndex(b, length, n))
	}
	i := b.Var(start.Get())
	b.If(b.NonZero(st.phase), func() { i.Set(st.idx) })
	tk, tp := b.Var(b.Const(value.KindUndefined)), b.Var(b.Const(0))
	b.If(b.NonZero(b.Argc()), func() {
		tk.Set(b.Arg(0).Kind)
		tp.Set(b.Arg(0).Payload)
	})
	target := kbuild.Pair{Kind: tk.Get(), Payload: tp.Get()}
	v := newArrView(b, obj)
	needHas := mode != searchZero
	zero := mode == searchZero
	if mode != searchBack {
		b.If(b.And2(b.Zero(st.phase), b.NonZero(v.elems.Get())), func() {
			arrSearchCell(b, v, i, length, target, zero, func() {
				if zero {
					answerBool(b, b.Const(1))
				} else {
					jsAnswerNumber(b, b.I2F(i.Get()))
				}
			})
		})
	}
	ph := b.Var(st.phase)
	s := newArrSlot(b)
	res := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		if mode == searchBack {
			b.If(b.Lt(i.Get(), b.Const(0)), l.Break)
		} else {
			b.If(b.Ge(i.Get(), length), l.Break)
		}
		b.Poll()
		b.If(b.Ne(ph.Get(), b.Const(arrEq)), func() {
			b.If(b.Zero(ph.Get()), func() {
				v.load(s, i.Get())
				b.If(b.Zero(s.ok.Get()), func() {
					c, state := coreout.CallArrayGet, arrGet
					if needHas {
						c, state = coreout.CallArrayHas, arrHas
					}
					b.Callback(c, b.Or(b.Shl(i.Get(), arrPhaseBits), b.Const(uint64(state))), length, arrUndefined(b), arrIndexPair(b, i.Get()))
				})
			})
			b.If(b.Eq(ph.Get(), b.Const(arrHas)), func() {
				a := b.CallAnswer()
				s.present.Set(a.Payload)
				b.If(b.NonZero(a.Payload), func() {
					b.Callback(coreout.CallArrayGet, b.Or(b.Shl(i.Get(), arrPhaseBits), b.Const(arrGet)), length, arrUndefined(b), arrIndexPair(b, i.Get()))
				})
			})
			b.If(b.Eq(ph.Get(), b.Const(arrGet)), func() {
				a := b.CallAnswer()
				s.present.Set(b.Const(1))
				s.kind.Set(a.Kind)
				s.pay.Set(a.Payload)
			})
		})
		b.If(b.Eq(ph.Get(), b.Const(arrEq)), func() {
			res.Set(b.CallAnswer().Payload)
			s.present.Set(b.Const(1))
		})
		b.If(b.Ne(ph.Get(), b.Const(arrEq)), func() {
			compare := b.NonZero(s.present.Get())
			if !needHas {
				compare = b.Eq(b.Const(0), b.Const(0))
			}
			b.If(compare, func() {
				elem := kbuild.Pair{Kind: s.kind.Get(), Payload: s.pay.Get()}
				arrEquals(b, res, elem, target, zero, func() {
					call := coreout.CallStrictEq
					if zero {
						call = coreout.CallSameValueZero
					}
					b.Callback(call, b.Or(b.Shl(i.Get(), arrPhaseBits), b.Const(arrEq)), length, elem, target)
				})
			})
		})
		ph.Set(b.Const(0))
		b.If(b.NonZero(res.Get()), func() {
			if mode == searchZero {
				answerBool(b, b.Const(1))
			} else {
				jsAnswerNumber(b, b.I2F(i.Get()))
			}
		})
		if mode == searchBack {
			i.Set(b.Sub(i.Get(), b.Const(1)))
		} else {
			i.Set(b.Add(i.Get(), b.Const(1)))
		}
	})
	notFoundAnswer()
}

// arrSearchCell is a forward search's run over the elements a dense array's cell holds from index i
// on, by a loop for the kind of target: found answers at index i. It stops, i where it stopped, at the
// end of the cell or at an element it leaves to the generic loop (a promoted one, a rope, a hole of an
// array that is not plain, a BigInt or NaN target). zero is SameValueZero, which finds a hole of a
// plain array for undefined; === skips it.
func arrSearchCell(b *kbuild.B, v *arrView, i *kbuild.Var, length kbuild.V, target kbuild.Pair, zero bool, found func()) {
	e := v.elems.Get()
	upto := mins(b, length, mins(b, b.Load32(e, cellBody+value.ElemLengthOff), b.Load32(e, cellBody+value.ElemCapOff)))
	wide := b.Zero(b.And(v.fmt, b.Const(uint64(value.ElemFmtStrideBits))))
	slot := func(f func(k, p kbuild.V, stop func())) {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), upto), l.Break)
			b.Poll()
			a := b.Add(e, b.Shl(i.Get(), 4))
			k, p := b.Load64(a, elemCellBase), b.Load64(a, elemCellBase+8)
			f(k, p, l.Break)
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}
	hole := func(k kbuild.V, stop func()) {
		b.If(b.Eq(k, b.Const(value.KindElemDesc)), stop)
		b.If(b.Eq(k, b.Const(value.KindMissing)), func() { b.If(b.Zero(v.plain), stop) })
	}
	b.IfElse(arrIsNum(b, target.Kind), func() {
		t := arrNumBits(b, target)
		tmag := b.And(t, b.Const(jsMagMask))
		same := func(x kbuild.V) kbuild.C {
			return b.Or2(b.Eq(x, t), b.And2(b.Zero(tmag), b.Zero(b.And(x, b.Const(jsMagMask)))))
		}
		b.If(b.NotC(jsIsNaN(b, t)), func() {
			b.IfElse(wide, func() {
				slot(func(k, p kbuild.V, stop func()) {
					b.IfElse(b.Eq(k, b.Const(value.KindNumber)), func() { b.If(same(p), found) }, func() {
						b.IfElse(b.Eq(k, b.Const(value.KindSmi)), func() { b.If(same(b.I2F(b.Sar(b.Shl(p, 32), 32))), found) }, func() { hole(k, stop) })
					})
				})
			}, func() {
				ints := b.NonZero(b.And(v.fmt, b.Const(uint64(value.ElemFmtIntBit))))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(i.Get(), upto), l.Break)
					b.Poll()
					p := b.Var(b.Load64(b.Add(e, b.Shl(i.Get(), 3)), elemCellBase+8))
					b.If(ints, func() { p.Set(b.I2F(p.Get())) })
					b.If(same(p.Get()), found)
					i.Set(b.Add(i.Get(), b.Const(1)))
				})
			})
		})
	}, func() {
		b.If(b.NotC(wide), func() {
			b.If(b.Ne(target.Kind, b.Const(value.KindBigInt)), func() { i.Set(upto) })
		})
		b.If(wide, func() {
			b.IfElse(b.Eq(target.Kind, b.Const(value.KindString)), func() {
				tc := b.Var(b.And(target.Payload, b.Const(0xffffffff)))
				flat := b.Var(b.Const(1))
				b.If(b.Eq(b.Load8(tc.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
					b.IfElse(b.NonZero(b.Load32(tc.Get(), consRight)), func() { flat.Set(b.Const(0)) }, func() { tc.Set(b.Load32(tc.Get(), consLeft)) })
				})
				b.If(b.NonZero(flat.Get()), func() {
					t := tc.Get()
					n := b.Load32(t, cellBody)
					slot(func(k, p kbuild.V, stop func()) {
						b.IfElse(b.Eq(k, b.Const(value.KindString)), func() {
							c := b.Var(b.And(p, b.Const(0xffffffff)))
							b.If(b.Eq(c.Get(), t), found)
							b.If(b.Eq(b.Load8(c.Get(), 0), b.Const(uint64(value.TagConsString))), func() {
								b.If(b.NonZero(b.Load32(c.Get(), consRight)), stop)
								c.Set(b.Load32(c.Get(), consLeft))
							})
							b.If(b.Eq(b.Load32(c.Get(), cellBody), n), func() {
								b.If(bytesEq(b, b.Add(c.Get(), b.Const(strBytes)), b.Add(t, b.Const(strBytes)), n), found)
							})
						}, func() { hole(k, stop) })
					})
				})
			}, func() {
				b.If(b.Ne(target.Kind, b.Const(value.KindBigInt)), func() {
					slot(func(k, p kbuild.V, stop func()) {
						b.If(b.And2(b.Eq(k, target.Kind), b.Eq(p, target.Payload)), found)
						if zero {
							b.If(b.And2(b.Eq(k, b.Const(value.KindMissing)), b.Eq(target.Kind, b.Const(value.KindUndefined))), func() {
								b.If(b.NonZero(v.plain), found)
							})
						}
						hole(k, stop)
					})
				})
			})
		})
	})
}

// arrayAt is at(index): the element at the index ToIntegerOrInfinity makes of the argument, counted
// from the end when negative, undefined past either end.
func arrayAt(b *kbuild.B) {
	obj := arrThis(b)
	st := arrLength(b, obj, arrNeedsCoercion(b, 0))
	length := st.length
	k := b.Var(jsIntArg(b, 0, b.Const(0)))
	b.If(b.Lt(k.Get(), b.Const(0)), func() { k.Set(b.Add(k.Get(), length)) })
	b.If(b.Or2(b.Lt(k.Get(), b.Const(0)), b.Ge(k.Get(), length)), func() { b.AnswerKind(value.KindUndefined, b.Const(0)) })
	b.If(b.Eq(st.phase, b.Const(arrGet)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	v := newArrView(b, obj)
	s := newArrSlot(b)
	v.load(s, k.Get())
	b.If(b.NonZero(s.ok.Get()), func() { b.Answer(s.kind.Get(), s.pay.Get()) })
	b.Callback(coreout.CallArrayGet, b.Or(b.Shl(k.Get(), arrPhaseBits), b.Const(arrGet)), length, arrUndefined(b), arrIndexPair(b, k.Get()))
}
