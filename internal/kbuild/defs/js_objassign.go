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

// assignBarrier asks for mem.Barrier of the target at to when it outlived a collection and is not yet
// traced for the references stored into it, before any is; the run after it starts again. The sweep
// mirror exists while any kernel runs (ensureSweepMirror).
func assignBarrier(b *kbuild.B, to kbuild.V) {
	tenure := b.Load32(b.Load32(b.Const(0), mem.HdrSweepMirror), mem.CellHeaderSize+8)
	b.If(b.And2(b.LtU(to, tenure), b.Zero(b.And(b.Load8(to, 1), b.Const(uint64(mem.FlagRemembered))))), func() {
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
			plainLevel(b, p.Get(), other)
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

// assignAppend appends key's property of v and attrs to the target at to, in its cell, as appendProp does:
// the object takes the transition its shape has for the entry (heap.ShapeAppended), an empty object
// of the VM's first realm's %Object.prototype% first taking that prototype's root of its capacity
// (value.MirrorPlainRootsOff) when it has one, and an empty one of no such root (shapes off, another
// prototype) stays unshaped, which claims nothing. A full cell and a shape with no such transition
// yet are the Go builtin's.
func assignAppend(b *kbuild.B, to, key kbuild.V, v kbuild.Pair, attrs kbuild.V, other func()) {
	count := b.Load32(to, cellBody+value.ObjCountOff)
	size := b.Load32(to, 4)
	end := b.Add(b.Mul(b.Add(count, b.Const(1)), b.Const(value.PropEntrySize)), b.Const(mem.CellHeaderSize+value.ObjEntriesOff))
	b.If(b.GtU(end, size), other)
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
	b.If(b.NonZero(s.Get()), func() {
		shape.Set(shapeChild(b, s.Get(), key, attrs))
		b.If(b.Zero(shape.Get()), other)
	})
	e := b.Add(to, b.Add(b.Mul(count, b.Const(value.PropEntrySize)), b.Const(cellBody+value.ObjEntriesOff)))
	b.Store32(e, value.PropNameOff, key)
	b.Store64(e, value.PropValueOff, v.Kind)
	b.Store64(e, value.PropValueOff+8, v.Payload)
	b.Store32(e, value.PropFlagsOff, attrs)
	b.Store32(to, cellBody+value.ObjCountOff, b.Add(count, b.Const(1)))
	b.Store32(to, cellBody+value.ObjShapeOff, shape.Get())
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
			h := b.And(b.Mul(b.Xor(key, b.Shl(attrs, 24)), b.Const(0x9E3779B1)), b.Const(0xffffffff))
			at := b.Var(b.And(b.ShrU(h, 7), mask))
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
