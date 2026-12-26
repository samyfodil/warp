package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	if value.PlainExactMax >= value.MaxShapedProps || value.PlainExactMax+1 >= heap.PropHashThreshold {
		panic("defs: a plain object's direct entries no longer fit a shape and stay below a property index")
	}
	if heap.PropHashThreshold > value.MaxShapedProps || value.ExtProps != 1<<extShift {
		panic("defs: an object short of a property index no longer fits a shape, or an extension cell's entries changed")
	}
	kbuild.Register(kbuild.Def{Name: "ObjectAssign", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "assign"}}, Build: objectAssign})
}

// assignTargetFlags are the object flags Object.assign's kernel writes a target of: a target with
// any other (non-extensible, watched, a chain link, a typed array's prototype) is the Go builtin's.
const assignTargetFlags = value.ObjHasIndexedEntry | value.ObjNamesMask

// objectAssign is Object.assign(target, ...sources) of a plainObject target of no other flags than
// assignTargetFlags: each source that is a plainObject that never had an index key, its own
// enumerable string-keyed properties in insertion order and then its symbol-keyed ones, each [[Set]]
// on the target; a source undefined, null, a number or a boolean has none. [[Set]] writes a writable
// own data property, and appends one (assignAppend) when the key is on no object of the target's
// chain or a writable data property is. A getter, a setter, any other source or chain, and a new
// transition are the Go builtin's, which then runs the call again from the first source: every
// write the kernel made is one it makes again, to the same value.
func objectAssign(b *kbuild.B) {
	other := func() { whole(b, coreout.WholeObjectAssign) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	target := b.Arg(0)
	to := plainObject(b, target, other)
	b.If(b.NonZero(b.And(b.Load32(to, cellBody+value.ObjFlagsOff), b.Const(uint64(^uint32(assignTargetFlags))))), other)
	b.Poll()
	assignBarrier(b, to)
	i := b.Var(b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), b.Argc()), l.Break)
		src := b.ArgAt(i.Get())
		i.Set(b.Add(i.Get(), b.Const(1)))
		none := []kbuild.C{}
		for _, k := range []uint64{value.KindUndefined, value.KindNull, value.KindNumber, value.KindSmi, value.KindBool} {
			none = append(none, b.Eq(src.Kind, b.Const(k)))
		}
		b.If(b.Or2(none...), l.Continue)
		from := plainObject(b, src, other)
		entryCap(b, from, other)
		b.If(b.NonZero(b.And(b.Load32(from, cellBody+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry))), other)
		for _, symbols := range []bool{false, true} {
			eachEntry(b, from, func(e kbuild.V, _ *kbuild.Loop) {
				f := b.Load32(e, value.PropFlagsOff)
				key := b.Load32(e, value.PropNameOff)
				sym := b.Eq(b.Load8(key, 0), b.Const(uint64(value.TagSymbol)))
				if !symbols {
					sym = b.NotC(sym)
				}
				b.If(b.And2(b.NonZero(b.And(f, b.Const(value.PropEnumerable))), sym), func() {
					b.If(b.NonZero(b.And(f, b.Const(value.PropAccessor))), other)
					assignSet(b, to, key, kbuild.Pair{Kind: b.Load64(e, value.PropValueOff), Payload: b.Load64(e, value.PropValueOff+8)}, other)
				})
			})
		}
	})
	b.Answer(target.Kind, target.Payload)
}

// assignBarred is the run of Object.assign after its barrier (wholeAsked is the one after a whole).
const assignBarred = wholeAsked + 1

// assignBarrier asks for mem.Barrier of the cell at to (the target, or an extension cell of it) when
// it outlived a collection and is not yet traced for the references stored into it, before any is;
// the run after it starts again.
func assignBarrier(b *kbuild.B, to kbuild.V) {
	b.If(needsBarrier(b, to), func() {
		b.Callback(coreout.CallBarrier, b.Const(assignBarred), b.Const(0), arrUndefined(b), arrIndexPair(b, to))
	})
}

// assignSet is [[Set]] of key to v on the target at to: its own property of the key written when a
// writable data property, else appended past the target's chain.
func assignSet(b *kbuild.B, to, key kbuild.V, v kbuild.Pair, other func()) {
	e := ownEntry(b, to, key)
	b.IfElse(b.NonZero(e), func() {
		b.If(b.NotC(writableData(b, e)), other)
		b.Store64(e, value.PropValueOff, v.Kind)
		b.Store64(e, value.PropValueOff+8, v.Payload)
	}, func() {
		p := b.Var(b.Load32(to, cellBody+value.ObjProtoOff))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Zero(p.Get()), l.Break)
			plainLevel(b, p.Get(), key, other)
			pe := anyOwnEntry(b, p.Get(), key, value.PropPrivate, 0)
			b.If(b.NonZero(pe), func() {
				b.If(b.NotC(writableData(b, pe)), other)
				l.Break()
			})
			p.Set(b.Load32(p.Get(), cellBody+value.ObjProtoOff))
		})
		assignAppend(b, to, key, v, b.Const(value.DefaultDataAttrs), other)
	})
}

// writableData is whether the entry at e is a writable data property.
func writableData(b *kbuild.B, e kbuild.V) kbuild.C {
	return b.Eq(b.And(b.Load32(e, value.PropFlagsOff), b.Const(value.PropAccessor|value.PropWritable)), b.Const(value.PropWritable))
}

// assignAppend appends key's property of v and attrs to the target at to, as appendProp does: in its
// cell, or past it in the extension cell the chain has for the entry or a fresh one at its end
// (heap.AppendSlot), each cell a reference is stored into taking its barrier first. The object takes
// the transition its shape has for the entry (heap.ShapeAppended), an empty object of the VM's first
// realm's %Object.prototype% first taking that prototype's root of its capacity
// (value.MirrorPlainRootsOff) when it has one, and an empty one of no such root (shapes off, another
// prototype) stays unshaped, which claims nothing; a transition the tree lacks is made (shapeMake). An
// object with a property index and one the entry would give one (heap.PropHashThreshold) are the Go
// builtin's.
func assignAppend(b *kbuild.B, to, key kbuild.V, v kbuild.Pair, attrs kbuild.V, other func()) {
	count := b.Load32(to, cellBody+value.ObjCountOff)
	size := b.Load32(to, cellSize)
	s := b.Var(b.Load32(to, cellBody+value.ObjShapeOff))
	shape := b.Var(b.Const(0))
	b.If(b.And2(b.Zero(s.Get()), b.Zero(count)), func() {
		mir := b.Load32(b.Const(0), mem.HdrSweepMirror)
		root := b.Var(b.Const(0))
		for c := range value.PlainExactMax + 1 {
			if value.PlainCap(c) != c {
				continue
			}
			total := (uint64(mem.CellHeaderSize) + uint64(value.PlainBodySize(c)) + 7) &^ 7
			b.If(b.Eq(size, b.Const(total)), func() { root.Set(b.Load32(mir, int32(mem.CellHeaderSize+value.MirrorPlainRootsOff+4*c))) })
		}
		b.If(b.NonZero(root.Get()), func() {
			b.If(b.Eq(b.Load32(root.Get(), cellBody+value.ShapeProtoOff), b.Load32(to, cellBody+value.ObjProtoOff)), func() { s.Set(root.Get()) })
		})
	})
	b.If(b.NonZero(s.Get()), func() { shape.Set(shapeMake(b, s.Get(), key, attrs, other)) })
	direct := pyDirectCap(b, size)
	at := b.Var(b.Add(to, b.Add(b.Mul(count, b.Const(value.PropEntrySize)), b.Const(cellBody+value.ObjEntriesOff))))
	b.If(b.GeU(count, direct), func() { at.Set(extSlot(b, to, count, direct, other)) })
	e := at.Get()
	b.Store32(e, value.PropNameOff, key)
	b.Store64(e, value.PropValueOff, v.Kind)
	b.Store64(e, value.PropValueOff+8, v.Payload)
	b.Store32(e, value.PropFlagsOff, attrs)
	b.Store32(to, cellBody+value.ObjCountOff, b.Add(count, b.Const(1)))
	b.Store32(to, cellBody+value.ObjShapeOff, shape.Get())
}

// extShift is log2 of value.ExtProps.
const extShift = 3

// extTotal is a property extension cell's block.
const extTotal = (mem.CellHeaderSize + value.ExtBodySize + 7) &^ 7

// extSlot is the address of the entry at index count of the object at to, past its direct block of
// direct entries: in the extension cell the chain has for it, or in a fresh one linked at the chain's
// end, as heap.AppendSlot finds it, the cell the entry or the link is stored into taking its barrier
// first. An object with a property index, or one the entry would give one (heap.PropHashThreshold),
// ends the path at other.
func extSlot(b *kbuild.B, to, count, direct kbuild.V, other func()) kbuild.V {
	b.If(b.GeU(b.Add(count, b.Const(1)), b.Const(heap.PropHashThreshold)), other)
	first := b.Load32(to, cellBody+value.ObjNextOff)
	b.If(b.NonZero(first), func() { b.If(b.NonZero(b.Load32(first, cellBody+value.ExtHashOff)), other) })
	j := b.Sub(count, direct)
	block, slot := b.ShrU(j, extShift), b.And(j, b.Const(value.ExtProps-1))
	// The walk to the block's cell: owner is the cell whose word at link names it (0: one to come).
	owner := b.Var(to)
	link := b.Var(b.Add(to, b.Const(cellBody+value.ObjNextOff)))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		next := b.Load32(link.Get(), 0)
		b.If(b.Or2(b.Eq(i.Get(), block), b.Zero(next)), l.Break)
		owner.Set(next)
		link.Set(b.Add(next, b.Const(cellBody+value.ExtNextOff)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	cell := b.Var(b.Load32(link.Get(), 0))
	b.IfElse(b.Zero(cell.Get()), func() {
		b.If(b.Or2(b.Ne(i.Get(), block), b.NonZero(slot)), other)
		assignBarrier(b, owner.Get())
		ext := allocCell(b, value.TagPropExt, b.Const(extTotal))
		// The whole body, as Go's allocator gives it: a block off a free list still holds a dead
		// cell's entries, which the GC's walk of a standalone block reads as live (heap.MarkExtBlockChain).
		for off := int32(0); off < value.ExtBodySize; off += 8 {
			b.Store64(ext, cellBody+off, b.Const(0))
		}
		b.Store32(link.Get(), 0, ext)
		cell.Set(ext)
	}, func() {
		assignBarrier(b, cell.Get())
	})
	return b.Add(cell.Get(), b.Add(b.Mul(slot, b.Const(value.PropEntrySize)), b.Const(cellBody+value.ExtEntriesOff)))
}

// shapeChild is the transition shape s has for an entry of key and attrs (heap.ShapeChild's lookup),
// 0 for none yet: its one child, or the way of its transition table.
func shapeChild(b *kbuild.B, s, key, attrs kbuild.V) kbuild.V {
	c := b.Var(b.Const(0))
	t := b.Load32(s, cellBody+value.ShapeTransOff)
	b.If(b.NonZero(t), func() {
		b.IfElse(b.Eq(b.Load8(t, 0), b.Const(uint64(value.TagShape))), func() {
			b.If(b.And2(b.Eq(b.Load32(t, cellBody+value.ShapeKeyOff), key), b.Eq(b.Load32(t, cellBody+value.ShapeAttrsOff), attrs)), func() { c.Set(t) })
		}, func() {
			capn := b.Load32(t, cellBody+value.ShapeTransCapOff)
			mask := b.Sub(capn, b.Const(1))
			at := b.Var(transHash(b, key, attrs, mask))
			left := b.Var(capn)
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Zero(left.Get()), l.Break)
				left.Set(b.Sub(left.Get(), b.Const(1)))
				w := b.Add(t, b.Add(b.Mul(at.Get(), b.Const(value.ShapeTransEntrySize)), b.Const(cellBody+value.ShapeTransEntriesOff)))
				k := b.Load32(w, 0)
				b.If(b.Zero(k), l.Break)
				b.If(b.And2(b.Eq(k, key), b.Eq(b.Load32(w, 4), attrs)), func() {
					c.Set(b.Load32(w, 8))
					l.Break()
				})
				at.Set(b.And(b.Add(at.Get(), b.Const(1)), mask))
			})
		})
	})
	return c.Get()
}

// A shape's cell and header; a transition table's cell is transTableHead plus its ways.
const (
	shapeTotal     = mem.CellHeaderSize + value.ShapeBodySize
	shapeHeader    = uint64(value.TagShape) | shapeTotal<<32
	transTableHead = mem.CellHeaderSize + value.ShapeTransEntriesOff
)

// shapeMake is shapeChild's transition, made as heap.Heap.ShapeChild makes it when the tree lacks one
// (the hand-written kernels' SHAPEMAKE): 0 when s is closed, which demotes the object. s has its
// object's count of entries. A key on s's path (an object's caller skips its scan for the name on a
// transition), a tree or budget without room and a full remembered set are other's.
func shapeMake(b *kbuild.B, s, key, attrs kbuild.V, other func()) kbuild.V {
	c := b.Var(shapeChild(b, s, key, attrs))
	b.If(b.Zero(c.Get()), func() {
		b.If(b.Zero(b.And(b.Load32(s, cellBody+value.ShapeFlagsOff), b.Const(value.ShapeClosed))), func() {
			c.Set(shapeNew(b, s, key, attrs, other))
		})
	})
	return c.Get()
}

// shapeNew makes shape s's child for (key, attrs), as heap.Heap.shapeTransAdd records it: in s's
// trans word when it has none, in its table's first empty way when the table has room past it (below
// 3/4 full), else in a table born with the child in one allocation, of 4 ways beside s's one child
// or of twice the full table's ways, which takes its children; the root counts a born table's bytes
// (value.ShapeTableBytesOff). The word or the table written is remembered when old (remember).
func shapeNew(b *kbuild.B, s, key, attrs kbuild.V, other func()) kbuild.V {
	zero := b.Const(0)
	e := b.Var(s)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(e.Get()), l.Break)
		b.If(b.Eq(b.Load32(e.Get(), cellBody+value.ShapeKeyOff), key), other)
		e.Set(b.Load32(e.Get(), cellBody+value.ShapeParentOff))
	})
	root := b.Var(b.Load32(s, cellBody+value.ShapeRootOff))
	n := b.Var(b.Load32(root.Get(), cellBody+value.ShapeCountOff))
	b.If(b.GeU(n.Get(), b.Const(value.ShapeTreeBudget)), other)
	t := b.Var(b.Load32(s, cellBody+value.ShapeTransOff))
	way := b.Var(zero)
	ncap := b.Var(zero)
	b.If(b.NonZero(t.Get()), func() {
		b.IfElse(b.Eq(b.Load8(t.Get(), 0), b.Const(uint64(value.TagShape))), func() { ncap.Set(b.Const(4)) }, func() {
			capn := b.Load32(t.Get(), cellBody+value.ShapeTransCapOff)
			used := b.Load32(t.Get(), cellBody+value.ShapeTransUsedOff)
			b.IfElse(b.GtU(b.Mul(b.Add(used, b.Const(1)), b.Const(4)), b.Mul(capn, b.Const(3))), func() {
				ncap.Set(b.Mul(capn, b.Const(2)))
			}, func() { way.Set(transFree(b, t.Get(), key, attrs)) })
		})
	})
	tbytes := b.Var(zero)
	b.If(b.NonZero(ncap.Get()), func() {
		tbytes.Set(b.Add(b.Mul(ncap.Get(), b.Const(value.ShapeTransEntrySize)), b.Const(transTableHead)))
	})
	need := b.Var(b.Add(tbytes.Get(), b.Const(shapeTotal)))
	meta := b.Var(b.Load32(zero, mem.HdrShapeMeta))
	b.If(b.GtU(b.Add(meta.Get(), need.Get()), b.Load32(zero, mem.HdrShapeMeta+4)), other)
	b.IfElse(b.NonZero(way.Get()), func() { remember(b, t.Get(), other) }, func() { remember(b, s, other) })
	c := b.Var(allocCell(b, value.TagShape, need.Get()))
	b.Store64(c.Get(), 0, b.Const(shapeHeader))
	np := b.Var(b.Add(b.Load32(s, cellBody+value.ShapeNPropsOff), b.Const(1)))
	layout := b.Var(b.Load32(s, cellBody+value.ShapeLayoutOff))
	flags := b.Var(b.Or(b.And(b.Load32(s, cellBody+value.ShapeFlagsOff), b.Const(value.ShapeClosed-1)), shapeEdgeFlags(b, key, attrs)))
	b.If(b.Eq(np.Get(), b.Const(value.MaxShapedProps)), func() { flags.Set(b.Or(flags.Get(), b.Const(value.ShapeClosed))) })
	disp := b.Var(zero)
	b.If(b.LeU(np.Get(), b.And(layout.Get(), b.Const(value.ShapeLayoutCapMask))), func() {
		disp.Set(b.Add(b.Mul(np.Get(), b.Const(value.PropEntrySize)), b.Const(uint64(value.ShapeDirectValueDisp(0)-value.PropEntrySize))))
	})
	for _, w := range []struct {
		off int32
		v   kbuild.V
	}{
		{value.ShapeParentOff, s}, {value.ShapeKeyOff, key}, {value.ShapeAttrsOff, attrs}, {value.ShapeNPropsOff, np.Get()},
		{value.ShapeFlagsOff, flags.Get()}, {value.ShapeProtoOff, b.Load32(s, cellBody+value.ShapeProtoOff)}, {value.ShapeTransOff, zero},
		{value.ShapeCountOff, zero}, {value.ShapeRootOff, root.Get()}, {value.ShapeLayoutOff, layout.Get()}, {value.ShapeLookupOff, zero},
		{value.ShapeValueDispOff, disp.Get()},
	} {
		b.Store32(c.Get(), cellBody+w.off, w.v)
	}
	b.Store32(root.Get(), cellBody+value.ShapeCountOff, b.Add(n.Get(), b.Const(1)))
	b.Store32(zero, mem.HdrShapeMeta, b.Add(meta.Get(), need.Get()))
	b.IfElse(b.NonZero(way.Get()), func() {
		b.Store32(way.Get(), 0, key)
		b.Store32(way.Get(), 4, attrs)
		b.Store32(way.Get(), 8, c.Get())
		b.Store32(t.Get(), cellBody+value.ShapeTransUsedOff, b.Add(b.Load32(t.Get(), cellBody+value.ShapeTransUsedOff), b.Const(1)))
	}, func() {
		b.IfElse(b.NonZero(ncap.Get()), func() {
			tb := b.Var(b.Add(c.Get(), b.Const(shapeTotal)))
			b.Store64(tb.Get(), 0, b.Or(b.Shl(tbytes.Get(), 32), b.Const(uint64(value.TagShapeTrans))))
			b.Store32(tb.Get(), cellBody+value.ShapeTransCapOff, ncap.Get())
			b.Store32(tb.Get(), cellBody+value.ShapeTransUsedOff, zero)
			at := b.Var(b.Add(tb.Get(), b.Const(transTableHead)))
			end := b.Var(b.Add(tb.Get(), tbytes.Get()))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(at.Get(), end.Get()), l.Break)
				b.Store64(at.Get(), 0, zero)
				at.Set(b.Add(at.Get(), b.Const(8)))
			})
			b.IfElse(b.Eq(b.Load8(t.Get(), 0), b.Const(uint64(value.TagShape))), func() {
				transPut(b, tb.Get(), b.Load32(t.Get(), cellBody+value.ShapeKeyOff), b.Load32(t.Get(), cellBody+value.ShapeAttrsOff), t.Get())
			}, func() {
				w := b.Var(b.Add(t.Get(), b.Const(transTableHead)))
				wend := b.Var(b.Add(w.Get(), b.Mul(b.Load32(t.Get(), cellBody+value.ShapeTransCapOff), b.Const(value.ShapeTransEntrySize))))
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.GeU(w.Get(), wend.Get()), l.Break)
					k := b.Load32(w.Get(), 0)
					b.If(b.NonZero(k), func() { transPut(b, tb.Get(), k, b.Load32(w.Get(), 4), b.Load32(w.Get(), 8)) })
					w.Set(b.Add(w.Get(), b.Const(value.ShapeTransEntrySize)))
				})
			})
			transPut(b, tb.Get(), key, attrs, c.Get())
			b.Store32(root.Get(), cellBody+value.ShapeTableBytesOff, b.Add(b.Load32(root.Get(), cellBody+value.ShapeTableBytesOff), tbytes.Get()))
			b.Store32(s, cellBody+value.ShapeTransOff, tb.Get())
		}, func() {
			b.Store32(s, cellBody+value.ShapeTransOff, c.Get())
		})
	})
	return c.Get()
}

// transPut puts (key, attrs) -> child in its first empty way of table t, which has room.
func transPut(b *kbuild.B, t, key, attrs, child kbuild.V) {
	w := b.Var(transFree(b, t, key, attrs))
	b.Store32(w.Get(), 0, key)
	b.Store32(w.Get(), 4, attrs)
	b.Store32(w.Get(), 8, child)
	b.Store32(t, cellBody+value.ShapeTransUsedOff, b.Add(b.Load32(t, cellBody+value.ShapeTransUsedOff), b.Const(1)))
}

// transHash is value.ShapeTransHash of (key, attrs) for a table whose capacity less one is mask.
func transHash(b *kbuild.B, key, attrs, mask kbuild.V) kbuild.V {
	h := b.And(b.Mul(b.Xor(key, b.Shl(attrs, 24)), b.Const(0x9E3779B1)), b.Const(0xffffffff))
	return b.And(b.ShrU(h, 7), mask)
}

// transFree is the address of the first empty way of table t from (key, attrs)'s hash, which a table
// below 3/4 full has.
func transFree(b *kbuild.B, t, key, attrs kbuild.V) kbuild.V {
	mask := b.Var(b.Sub(b.Load32(t, cellBody+value.ShapeTransCapOff), b.Const(1)))
	at := b.Var(transHash(b, key, attrs, mask.Get()))
	way := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		w := b.Add(t, b.Add(b.Mul(at.Get(), b.Const(value.ShapeTransEntrySize)), b.Const(cellBody+value.ShapeTransEntriesOff)))
		b.If(b.Zero(b.Load32(w, 0)), func() {
			way.Set(w)
			l.Break()
		})
		at.Set(b.And(b.Add(at.Get(), b.Const(1)), mask.Get()))
	})
	return way.Get()
}

// shapeEdgeFlags is heap.Heap.ShapeEdgeFlags: the ShapeFlag bits an edge of key and attrs adds.
func shapeEdgeFlags(b *kbuild.B, key, attrs kbuild.V) kbuild.V {
	f := b.Var(b.Const(0))
	for _, m := range []struct{ attr, flag uint64 }{
		{value.PropAccessor, value.ShapeHasAccessor}, {value.PropPrivate, value.ShapeHasPrivate}, {value.ShapeAttrShared, value.ShapeHasShared},
	} {
		b.If(b.NonZero(b.And(attrs, b.Const(m.attr))), func() { f.Set(b.Or(f.Get(), b.Const(m.flag))) })
	}
	b.IfElse(b.Eq(b.Load8(key, 0), b.Const(uint64(value.TagSymbol))), func() { f.Set(b.Or(f.Get(), b.Const(value.ShapeHasSymbol))) }, func() {
		b.If(b.Zero(b.And(attrs, b.Const(value.PropEnumerable|value.PropPrivate))), func() { f.Set(b.Or(f.Get(), b.Const(value.ShapeHasNonEnum))) })
	})
	return f.Get()
}

// remember is mem.Barrier of the cell at ref in the kernel (docs/95, the hand-written kernels'
// REMEMBER): an old cell not yet remembered goes in the remembered set's buffer, and a full buffer,
// which Go's barrier grows, is full's.
func remember(b *kbuild.B, ref kbuild.V, full func()) {
	b.If(needsBarrier(b, ref), func() {
		zero := b.Const(0)
		at := b.Var(b.Load32(zero, mem.HdrRemSet))
		b.If(b.GeU(at.Get(), b.Load32(zero, mem.HdrRemSet+4)), full)
		b.Store32(at.Get(), 0, ref)
		b.Store32(zero, mem.HdrRemSet, b.Add(at.Get(), b.Const(4)))
		b.Store8(ref, 1, b.Or(b.Load8(ref, 1), b.Const(uint64(mem.FlagRemembered))))
	})
}
