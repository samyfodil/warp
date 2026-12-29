package runtime

import (
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Hidden classes (docs/45). A plain object whose prototype is the realm's %Object.prototype% takes
// the realm's root with its first appended entry (heap.ShapeAppended) and the transition of every
// later one; a removal of the last-added entry rolls back, an attribute change of it re-takes its
// edge, and every other layout change demotes the object to unshaped.
//
// Births install a root where the prototype is known at birth: a construct's instance once
// new.target's prototype is resolved, Object.create's object, and a literal, whose template carries
// the shape its keys reach (objlit_template.go). Each later append transitions as above; no birth
// stamps a shape its stores have not reached yet.

// enableShapes is the shapes setting of the VMs made from now on (tests); WithShapes and
// WithoutShapes set one VM's.
// Off, a VM's first append takes no root: no shape is made and every shape path reads a zero word.
var enableShapes = true

// SetShapesForTest flips enableShapes and returns the restore func.
func SetShapesForTest(on bool) (restore func()) {
	old := enableShapes
	enableShapes = on
	return func() { enableShapes = old }
}

// makeShapeRoot makes the running realm's root with its %Object.prototype%, so the realm's snapshot
// (realmFields) holds it from the install on and a realm entered again finds the same tree: a second
// root for one realm would leave the first tree held by nothing but its objects, and once they die a
// shape way could match a new shape born at a freed one's ref (docs/45 §4). The knob is read here.
// A refused root (the metadata budget spent) leaves the realm's plain objects unshaped.
func (vm *VM) makeShapeRoot() {
	vm.objectRoot = 0
	if !vm.shapes {
		return
	}
	if vm.shapeBirths.mainProto == 0 {
		vm.shapeBirths.mainProto = vm.objectProto
	}
	vm.objectRoot = vm.shapeRootFor(vm.objectProto, value.DirectProps)
	if vm.objectRoot == 0 {
		return
	}
	for c := range value.PlainExactMax + 1 {
		if value.PlainCap(c) == c {
			vm.shapeRootFor(vm.objectProto, c)
		}
	}
	vm.shapeRootFor(0, value.DirectProps)
	vm.publishPlainRoots()
}

// shapeRoot is the running realm's root for plain objects; 0 while shapes are off or before
// InstallBuiltins.
func (vm *VM) shapeRoot() uint32 {
	if !vm.shapes {
		return 0
	}
	return vm.objectRoot
}

// publishObjectProto publishes the running realm's Object.prototype and its shape root in the
// machine header (mem.HdrObjectProto, mem.HdrObjectRootShape), where an inline birth reads the one
// and a kernel's first append to the object the other.
func (vm *VM) publishObjectProto() {
	vm.mem.WriteUint64(mem.HdrObjectProto, uint64(vm.objectProto)|uint64(vm.shapeRoot())<<32)
}

// publishPlainRoots publishes the VM's first realm's Object.prototype roots by capacity, the ones
// makeShapeRoot made, in the sweep-gen mirror cell (value.MirrorPlainRootsOff) once both exist, and
// the root of objects of no prototype (value.MirrorNullRootOff). A kernel's first append takes one
// only for an object of that prototype (SHROOT), as a literal template carries a shape only under
// that realm, so a realm switch republishes nothing; no prototype is every realm's.
func (vm *VM) publishPlainRoots() {
	p := vm.shapeBirths.mainProto
	if vm.sweepMirrorRef == 0 || p == 0 || !vm.shapes {
		return
	}
	for c := range value.PlainExactMax + 1 {
		if value.PlainCap(c) == c {
			r := vm.heap.ShapeRootOf(p, value.ShapeLayout(value.ShapeKindPlain, uint32(c)))
			vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), value.MirrorPlainRootsOff+4*c, r)
		}
	}
	vm.mem.WriteU32(mem.Ref(vm.sweepMirrorRef), value.MirrorNullRootOff, vm.heap.ShapeRootOf(0, value.ShapeLayout(value.ShapeKindPlain, value.DirectProps)))
}

// shapeDemote makes objRef unshaped: a layout change no transition describes.
func (vm *VM) shapeDemote(objRef uint32) { vm.heap.ShapeDemote(objRef) }

// shapeBirths is a VM's birth state. mainProto is its first realm's Object.prototype, which lives
// as long as the VM, and so does every tree of its roots: a literal template carries a shape only when
// built under that realm, and names it in the image's prototype word. A JavaScript function runs under
// its caller's realm, so a birth under another realm finds another prototype there and is born
// unshaped.
//
// rootsProto and roots cache shapeRootFor's answers for the running realm's Object.prototype by
// capacity, the roots every first append asks for; dropShapeRootCache empties them at every
// collection, the only time a prototype's ref can be reused.
type shapeBirths struct {
	mainProto  uint32
	rootsProto uint32
	roots      [value.PlainExactMax + 1]uint32
}

// shapeRootFor is the root of the plain objects of prototype proto (0 = null) and direct capacity
// capn (heap.ShapeRootFor: interned, living as long as the prototype). 0 when shapes are off or the
// root is refused.
func (vm *VM) shapeRootFor(proto uint32, capn int) uint32 {
	if !vm.shapes {
		return 0
	}
	b := &vm.shapeBirths
	if proto == b.rootsProto && capn <= value.PlainExactMax && b.roots[capn] != 0 {
		return b.roots[capn]
	}
	r := vm.heap.ShapeRootFor(proto, value.ShapeLayout(value.ShapeKindPlain, uint32(capn)))
	if r != 0 && proto == vm.objectProto && capn <= value.PlainExactMax {
		if proto != b.rootsProto {
			b.rootsProto, b.roots = proto, [value.PlainExactMax + 1]uint32{}
		}
		b.roots[capn] = r
	}
	return r
}

// dropShapeRootCache empties shapeRootFor's cache.
func (vm *VM) dropShapeRootCache() {
	vm.shapeBirths.rootsProto, vm.shapeBirths.roots = 0, [value.PlainExactMax + 1]uint32{}
}

// appendRoot is the root an unshaped object takes with its first entry (heap.ShapeAppended), newCount
// being its count after the append: the realm's Object.prototype root for the object's capacity. An
// object of another prototype takes its root at birth (stampRoot) or never. It inlines to two
// compares on every append.
func (vm *VM) appendRoot(objRef, newCount uint32) uint32 {
	if newCount != 1 || !vm.shapes {
		return 0
	}
	return vm.firstAppendRoot(objRef)
}

func (vm *VM) firstAppendRoot(objRef uint32) uint32 {
	if vm.readU32(objRef, value.ObjProtoOff) != vm.objectProto {
		return 0
	}
	return vm.shapeRootFor(vm.objectProto, vm.directCap(objRef))
}

// stampRoot gives the empty object objRef, its prototype written, the root of that prototype when
// heap.Shapeable allows it. Callers test vm.shapes first.
func (vm *VM) stampRoot(objRef uint32) {
	if vm.readU32(objRef, value.ObjCountOff) != 0 {
		return
	}
	root := vm.shapeRootFor(vm.readU32(objRef, value.ObjProtoOff), vm.directCap(objRef))
	if root != 0 && vm.heap.Shapeable(objRef, root) {
		vm.writeU32(objRef, value.ObjShapeOff, root)
	}
}

// noteCtorShape keeps in the constructor's cell (value.FuncCtorShapeOff) the root its instance inst
// was just born with, so the construct kernel births the next instances shaped. A root of another
// capacity than the constructor's instance capacity is not kept.
func (vm *VM) noteCtorShape(cell, inst uint32) {
	s := vm.readU32(inst, value.ObjShapeOff)
	if s == 0 || uint32(vm.directCap(inst)) != vm.readU32(cell, value.FuncFlagsOff)>>value.FuncFlagCtorCapShift ||
		vm.readU32(cell, value.FuncCtorShapeOff) == s {
		return
	}
	vm.writeU32(cell, value.FuncCtorShapeOff, s)
	vm.mem.Barrier(mem.Ref(cell))
}

// derivedCtorCell is the function cell of f when it is a JavaScript derived constructor, else 0.
func (vm *VM) derivedCtorCell(f value.Value) uint32 {
	cell := vm.objInternal(f.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS ||
		!vm.protoRef(vm.readU32(cell, value.FuncTargetOff)).DerivedCtor {
		return 0
	}
	return cell
}

// derivedInstanceCap is the direct capacity a base's construct gives the instance of newTarget, a
// derived constructor: the properties the bodies of its class chain store into this, at least
// value.DirectProps and at most value.PlainExactMax, so that a subclass's fields stay in the cell.
// Taken at the first such construct, it rides the constructor's capacity byte
// (value.FuncFlagCtorCapShift), which a derived constructor's own constructs never take and the
// super-call kernel reads. Any other newTarget's is value.DirectProps.
func (vm *VM) derivedInstanceCap(newTarget value.Value) int {
	cell := vm.derivedCtorCell(newTarget)
	if cell == 0 {
		return value.DirectProps
	}
	flags := vm.readU32(cell, value.FuncFlagsOff)
	if c := flags >> value.FuncFlagCtorCapShift; c != 0 {
		return int(c)
	}
	total := 0
	for f, depth := newTarget.Ref(), 0; f != 0 && depth < 8 && total < value.PlainExactMax; depth++ {
		fc := vm.objInternal(f)
		if fc == 0 || vm.mem.Cell(mem.Ref(fc)).Tag != value.TagFuncCell || vm.readU32(fc, value.FuncKindOff) != value.FuncKindJS {
			break
		}
		target := vm.readU32(fc, value.FuncTargetOff)
		m := vm.modules[vm.fnRefMid(target)]
		total += liveness.ThisStores(m.art, int(target-m.fnBase))
		if !vm.protoRef(target).DerivedCtor {
			break
		}
		f = vm.readU32(f, value.ObjProtoOff)
	}
	c := max(value.DirectProps, min(total, value.PlainExactMax))
	vm.writeU32(cell, value.FuncFlagsOff, flags|uint32(c)<<value.FuncFlagCtorCapShift)
	return c
}

// noteDerived records in the cell of newTarget, a derived constructor, the root its base's construct
// of inst gave it, so the super-call kernel, which hands the first super call to Go, births the next
// ones shaped. A root of another capacity than derivedInstanceCap's is not kept.
func (vm *VM) noteDerived(newTarget value.Value, inst uint32) {
	cell := vm.derivedCtorCell(newTarget)
	if cell == 0 {
		return
	}
	s := vm.readU32(inst, value.ObjShapeOff)
	if !vm.shapes || s == 0 || uint32(vm.directCap(inst)) != vm.readU32(cell, value.FuncFlagsOff)>>value.FuncFlagCtorCapShift ||
		vm.readU32(cell, value.FuncCtorShapeOff) == s {
		return
	}
	vm.writeU32(cell, value.FuncCtorShapeOff, s)
	vm.mem.Barrier(mem.Ref(cell))
}
