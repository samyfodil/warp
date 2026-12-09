package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "ObjectCreate", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "create"}}, Build: objectCreate})
	kbuild.Register(kbuild.Def{Name: "ObjectDefineProperties", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "defineProperties"}}, Build: objectDefineProperties})
	kbuild.Register(kbuild.Def{Name: "ObjectGetOwnPropertyDescriptors", Core: true, JS: []kbuild.Binding{{Holder: "Object", Name: "getOwnPropertyDescriptors"}}, Build: objectGetOwnPropertyDescriptors})
}

// newPlainCell is a new empty plain object cell of the default capacity, its whole body zero (the
// probes read entries below it unchecked), of no prototype and no shape.
func newPlainCell(b *kbuild.B) kbuild.V {
	total := (uint64(mem.CellHeaderSize) + uint64(value.ObjBodySize) + 7) &^ 7
	obj := allocCell(b, value.TagObject, b.Const(total))
	for off := int32(8); off < int32(total); off += 8 {
		b.Store64(obj, off, b.Const(0))
	}
	return obj
}

// objectCreate is Object.create(proto[, props]) of a proto that is an object or null: a new empty
// plain object of that prototype, defined the properties of a plainObject props as defineProperties
// does when given one (any other, a null among them, is the Go builtin's), with the
// shape root the VM gives it (stampRoot): the one of no prototype for null (the sweep mirror's
// value.MirrorNullRootOff), the first realm's plain root for its %Object.prototype%, and none while
// shapes are off. Any other prototype, whose root is in Go's table, is the Go builtin's.
func objectCreate(b *kbuild.B) {
	other := func() { whole(b, coreout.WholeObjectCreate) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	proto := b.Arg(0)
	ref := b.Var(b.Const(0))
	isNull := b.Eq(proto.Kind, b.Const(value.KindNull))
	b.If(b.NotC(isNull), func() {
		b.If(b.And2(b.Ne(proto.Kind, b.Const(value.KindObject)), b.Ne(proto.Kind, b.Const(value.KindFunction))), other)
		ref.Set(objRef(b, proto.Payload))
	})
	mir := b.Load32(b.Const(0), mem.HdrSweepMirror)
	root := b.Var(b.Const(0))
	b.IfElse(isNull, func() { root.Set(b.Load32(mir, int32(mem.CellHeaderSize+value.MirrorNullRootOff))) }, func() {
		plain := b.Load32(mir, int32(mem.CellHeaderSize+value.MirrorPlainRootsOff+4*value.DirectProps))
		b.IfElse(b.And2(b.NonZero(plain), b.Eq(b.Load32(plain, cellBody+value.ShapeProtoOff), ref.Get())), func() { root.Set(plain) }, func() {
			b.If(b.NonZero(b.Load32(b.Const(0), mem.HdrObjectRootShape)), other)
		})
	})
	obj := newPlainCell(b)
	b.Store32(obj, cellBody+value.ObjProtoOff, ref.Get())
	b.Store32(obj, cellBody+value.ObjShapeOff, root.Get())
	b.If(b.GtU(b.Argc(), b.Const(1)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(value.KindUndefined)), func() { defineEach(b, obj, plainObject(b, b.Arg(1), other), other) })
	})
	b.AnswerKind(value.KindObject, obj)
}

// objectDefineProperties is Object.defineProperties(o, props) of a plainObject o of no other flags
// than assignTargetFlags and a plainObject props, other than o, that never had an index key, each of
// whose own enumerable properties, strings in order and then symbols, is a data property holding a
// plainObject descriptor of readDescriptor, no key a canonical numeric string, and no descriptor o or
// of o in its chain, which a define could change. The first pass reads every descriptor before any
// define; the second defines (defineWith). A define the kernel cannot make ends the path at the Go
// builtin, which then defines each again: the ones made are made again, to the same attributes.
func objectDefineProperties(b *kbuild.B) {
	other := func() { whole(b, coreout.WholeObjectDefineProperties) }
	wholeAnswer(b)
	b.If(b.LtU(b.Argc(), b.Const(2)), other)
	target := b.Arg(0)
	to := plainObject(b, target, other)
	b.If(b.NonZero(b.And(b.Load32(to, cellBody+value.ObjFlagsOff), b.Const(uint64(^uint32(assignTargetFlags))))), other)
	b.Poll()
	defineEach(b, to, plainObject(b, b.Arg(1), other), other)
	b.Answer(target.Kind, target.Payload)
}

// defineEach defines each own enumerable property of the plainObject props on the plainObject at to
// as defineProperties does, in two passes: the first reads and checks every descriptor, the second
// defines. A props that is to, or has had an index key, and a descriptor that is to or has it in its
// chain, which a define could change, are the Go builtin's.
func defineEach(b *kbuild.B, to, props kbuild.V, other func()) {
	b.If(b.Eq(props, to), other)
	entryCap(b, props, other)
	b.If(b.NonZero(b.And(b.Load32(props, cellBody+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry))), other)
	assignBarrier(b, to)
	phase := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		for _, symbols := range []bool{false, true} {
			eachEntry(b, props, func(e kbuild.V, _ *kbuild.Loop) {
				f := b.Load32(e, value.PropFlagsOff)
				name := b.Load32(e, value.PropNameOff)
				sym := b.Eq(b.Load8(name, 0), b.Const(uint64(value.TagSymbol)))
				kind := uint64(value.KindString)
				if symbols {
					kind = value.KindSymbol
				} else {
					sym = b.NotC(sym)
				}
				b.If(b.And2(b.NonZero(b.And(f, b.Const(value.PropEnumerable))), sym), func() {
					b.If(b.NonZero(b.And(f, b.Const(value.PropAccessor))), other)
					key := defineKey(b, kbuild.Pair{Kind: b.Const(kind), Payload: name}, other)
					desc := plainObject(b, kbuild.Pair{Kind: b.Load64(e, value.PropValueOff), Payload: b.Load64(e, value.PropValueOff+8)}, other)
					d := readDescriptor(b, desc, other)
					p := b.Var(desc)
					b.Loop(func(c *kbuild.Loop) {
						b.If(b.Eq(p.Get(), to), other)
						up := b.Load32(p.Get(), cellBody+value.ObjProtoOff)
						b.If(b.Zero(up), c.Break)
						p.Set(up)
					})
					b.If(b.NonZero(phase.Get()), func() { defineWith(b, to, key, d, other) })
				})
			})
		}
		b.If(b.NonZero(phase.Get()), l.Break)
		phase.Set(b.Const(1))
	})
}

// objectGetOwnPropertyDescriptors is Object.getOwnPropertyDescriptors(o) of a plainObject that never
// had an index key and has at most value.DirectProps properties: a new plain object of the realm's
// %Object.prototype% appended (assignAppend) the descriptor object descriptorObject makes of each
// own property, strings in order and then symbols. A transition the result's shape lacks, and any
// other object, are the Go builtin's.
func objectGetOwnPropertyDescriptors(b *kbuild.B) {
	other := func() { whole(b, coreout.WholeObjectGetOwnPropertyDescriptors) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	obj := plainObject(b, b.Arg(0), other)
	b.If(b.NonZero(b.And(b.Load32(obj, cellBody+value.ObjFlagsOff), b.Const(value.ObjHasIndexedEntry))), other)
	b.If(b.GtU(b.Load32(obj, cellBody+value.ObjCountOff), b.Const(value.DirectProps)), other)
	res := newPlainCell(b)
	b.Store32(res, cellBody+value.ObjProtoOff, b.Load32(b.Const(0), mem.HdrObjectProto))
	for _, symbols := range []bool{false, true} {
		eachEntry(b, obj, func(e kbuild.V, _ *kbuild.Loop) {
			name := b.Load32(e, value.PropNameOff)
			is := b.Eq(b.Load8(name, 0), b.Const(uint64(value.TagSymbol)))
			if !symbols {
				is = b.NotC(is)
			}
			b.If(is, func() {
				desc := descriptorObject(b, e, other)
				assignAppend(b, res, name, kbuild.Pair{Kind: b.Const(value.KindObject), Payload: desc}, b.Const(value.DefaultDataAttrs), other)
			})
		})
	}
	b.AnswerKind(value.KindObject, res)
}
