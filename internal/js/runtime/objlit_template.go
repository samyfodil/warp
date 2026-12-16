package runtime

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Object-literal boilerplate, the runtime half. The lowered literal birth block-copies a
// per-site template image out of its function's template cell; the cell is built here, on the
// function's first literal miss, from bytecode.LitTemplateImage — the same function of the bytecode
// the lowering read its offsets from.

// litConst reads module m's resolved constant-pool slot idx.
func (vm *VM) litConst(m *module, idx int) value.Value {
	return value.FromPair(vm.mem.ReadSlot(mem.Ref(m.constsRef) + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.SlotSize))
}

// litTemplateCell returns the running module's template cell for function fi, building it (and
// recording it in the module's directory) when the directory slot is still 0. When the arena refuses
// the cell it returns 0 and the image it would have held, which a birth copies instead: a native
// literal birth hands a cold or refused site to the bytecode tier and its constant keys' DEFINEPROPs
// emit nothing, so a planned site's object is always born whole.
func (vm *VM) litTemplateCell(fi uint32) (uint32, []bytecode.LitPlan, []byte, error) {
	m := vm.modules[vm.curMid]
	if int(fi) >= len(m.art.Funcs) {
		return 0, nil, nil, fmt.Errorf("vm: object-literal template for function %d of %d", fi, len(m.art.Funcs))
	}
	dir := vm.litConst(m, m.art.LitTemplateConst()).Ref()
	plans, cached := m.litPlans[fi]
	if ref := vm.readU32(dir, int(fi)*4); ref != 0 && cached {
		return ref, plans, nil, nil
	}
	img, refs, plans := bytecode.LitTemplateImage(m.art, int(fi))
	if m.litPlans == nil {
		m.litPlans = map[uint32][]bytecode.LitPlan{}
	}
	m.litPlans[fi] = plans
	if ref := vm.readU32(dir, int(fi)*4); ref != 0 {
		return ref, plans, nil, nil
	}
	if len(img) == 0 {
		return 0, nil, nil, fmt.Errorf("vm: function %d has no object-literal template site", fi)
	}
	for _, r := range refs {
		// The image word's low half is 0 here (a name word carries the flags in its high half, a
		// string value's payload is the ref alone); the resolved interned ref fills it.
		binary.LittleEndian.PutUint32(img[r.Off:], uint32(vm.litConst(m, int(r.Const)).Payload))
	}
	for i := range plans {
		p := &plans[i]
		if s := vm.litShape(img, p); s != 0 {
			binary.LittleEndian.PutUint32(img[p.Off+litShapeDisp:], s)
			binary.LittleEndian.PutUint32(img[p.Off+litProtoDisp:], vm.objectProto)
		}
	}
	cell, err := vm.mem.Alloc(value.TagInlineCache, uint32(len(img)))
	if err != nil {
		return 0, plans, img, nil
	}
	vm.mem.Pin(cell)
	m.pins = append(m.pins, uint32(cell))
	copy(vm.mem.Body(cell), img)
	vm.writeU32(dir, int(fi)*4, uint32(cell))
	return uint32(cell), plans, nil, nil
}

// litShapeDisp and litProtoDisp are the displacements of the shape and prototype words in a site's
// image (and in the object cell).
const (
	litShapeDisp = mem.CellHeaderSize + value.ObjShapeOff
	litProtoDisp = mem.CellHeaderSize + value.ObjProtoOff
)

// litShape is the shape a literal of site p is born with, img holding its resolved keys: the realm's
// root for the cell's capacity and one edge (key, DefaultDataAttrs) per key in order, the shape the
// keys' appends would reach. 0, which claims nothing, when shapes are off, the running realm is not
// the VM's first (shapeBirths), two keys are one, or a root or a transition is refused.
func (vm *VM) litShape(img []byte, p *bytecode.LitPlan) uint32 {
	if vm.objectProto != vm.shapeBirths.mainProto {
		return 0
	}
	s := vm.shapeRootFor(vm.objectProto, p.Cap())
	for i := 0; i < len(p.Keys) && s != 0; i++ {
		key := binary.LittleEndian.Uint32(img[p.Off+bytecode.LitEntryDisp(i)+value.PropNameOff:])
		for j := range i {
			if binary.LittleEndian.Uint32(img[p.Off+bytecode.LitEntryDisp(j)+value.PropNameOff:]) == key {
				return 0
			}
		}
		s = vm.heap.ShapeChild(s, key, value.DefaultDataAttrs&value.ShapeAttrMask)
	}
	return s
}

// newObjectAt is the bytecode tier's OpNewObject of n known keys at byte offset pc of function fi
// while shapes are on: a template site is born from its template (newObjectLit), as the native birth
// that hands it off here relies on, so a literal takes the same shape in both tiers; its range's
// OpDefineProps then overwrite the keys' placeholders in place.
func (vm *VM) newObjectAt(n int, fi uint32, pc int) (value.Value, error) {
	if site, ok := vm.litSite(fi, pc); ok {
		ref, err := vm.newObjectLit(fi, uint32(site))
		if err != nil {
			return value.Undefined, err
		}
		return value.NewObject(ref), nil
	}
	return vm.newObjectCap(n)
}

// litSite is the template site of the OpNewObject at byte offset pc of the running module's function
// fi.
func (vm *VM) litSite(fi uint32, pc int) (int, bool) {
	m := vm.modules[vm.curMid]
	plans, ok := m.litPlans[fi]
	if !ok {
		if int(fi) >= len(m.art.Funcs) {
			return 0, false
		}
		plans = bytecode.LitTemplatePlans(m.art, int(fi))
		if m.litPlans == nil {
			m.litPlans = map[uint32][]bytecode.LitPlan{}
		}
		m.litPlans[fi] = plans
	}
	i, found := slices.BinarySearchFunc(plans, pc, func(p bytecode.LitPlan, pc int) int { return p.PC - pc })
	return i, found
}

// newObjectLit is SvcNewObjectLit: a fresh object holding site `site` of function fi's template
// image — the cell the inline birth's block copy leaves (an exact-fit cell for a range, or a range
// plus its append slack, past DirectProps keys). The image's prototype word names the realm its shape
// word was made for: a birth under another realm stores its own prototype and no shape, as the native
// birth does.
func (vm *VM) newObjectLit(fi, site uint32) (uint32, error) {
	tcell, plans, img, err := vm.litTemplateCell(fi)
	if err != nil {
		return 0, err
	}
	if int(site) >= len(plans) {
		return 0, fmt.Errorf("vm: object-literal template site %d of %d in function %d", site, len(plans), fi)
	}
	p := plans[site]
	obj, err := vm.mem.Alloc(value.TagObject, uint32(p.CellTotal()-mem.CellHeaderSize))
	if err != nil {
		return 0, err
	}
	// The image's header word is not copied: Alloc wrote the same tag and size, and the capacity byte
	// (value.ObjCapExtraByteOff) is set here. The body is fetched after the allocation (an Alloc may
	// grow the backing).
	vm.mem.Cell(obj).Aux = uint16(max(p.Cap()-value.DirectProps, 0)) << value.ObjCapExtraAuxShift
	if tcell != 0 {
		img = vm.mem.Body(mem.Ref(tcell))
	}
	copy(vm.mem.Body(obj), img[p.Off+mem.CellHeaderSize:p.Off+p.N])
	if vm.readU32(uint32(obj), value.ObjProtoOff) != vm.objectProto {
		vm.writeU32(uint32(obj), value.ObjProtoOff, vm.objectProto)
		vm.writeU32(uint32(obj), value.ObjShapeOff, 0)
	}
	return uint32(obj), nil
}
