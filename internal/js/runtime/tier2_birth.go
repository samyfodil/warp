//go:build arm64 || amd64

package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// The inline births of tier-2 code (docs/92 §5): the code births an object itself while its site's
// cache (value.BirthSize) holds, and otherwise exits here (baseline.Birth).

// tier2BirthMisses is how many times a birth site's cache is filled for another constructor or
// prototype than the one it held before the site gives up: its births then deoptimize, and the
// function is compiled with them generic.
const tier2BirthMisses = 8

// tier2BirthRequest gives req, a compile of flat function idx, the cells of inline births when the
// function or one it may inline births an object.
func (vm *VM) tier2BirthRequest(idx int, req *baseline.Tier2Request) {
	t := vm.t2
	m := vm.modules[vm.fnMid[idx]]
	births := func(c int) bool {
		fn := &m.art.Funcs[c-int(m.fnBase)]
		body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
		for at := 0; at < len(body); at += bytecode.InstrSize {
			if op, _, _, _ := bytecode.DecodeAt(body, at); op == bytecode.OpNewObject || op == bytecode.OpConstruct {
				return true
			}
		}
		return false
	}
	found := births(idx)
	for c := range req.Callees {
		found = found || births(c)
	}
	if !found || vm.ensureSweepMirror() != nil {
		return
	}
	if t.birthSpill == 0 {
		cell, err := vm.mem.Alloc(value.TagInlineCache, baseline.BirthSpillSlots*mem.SlotSize)
		if err != nil {
			return
		}
		vm.mem.Pin(cell)
		t.birthSpill = cell
	}
	cell, err := vm.mem.Alloc(value.TagInlineCache, tier2.MaxBirthSites*value.BirthSize)
	if err != nil {
		return
	}
	vm.mem.Pin(cell)
	t.birthCells[idx] = append(t.birthCells[idx], cell)
	req.Births = uint32(cell) + mem.CellHeaderSize
	req.Spill = uint32(t.birthSpill) + mem.CellHeaderSize
	req.BirthBase = len(t.births[idx])
}

// tier2Birth makes birth id of flat function idx's tier-2 code, which runs in frame, and returns the
// code offset it goes on at. It is a safe point: the registers the code kept in the spill cell are
// roots while the collector runs.
func (vm *VM) tier2Birth(frame mem.Ref, idx, id int) int {
	t := vm.t2
	b := &t.births[idx][id]
	t.stats.Births++
	spill := t.birthSpill + mem.CellHeaderSize
	vm.mem.WriteSlot(spill, value.NewObject(0).Pair())
	saved := vm.nat.PushHandoffExit(uint32(frame), idx, b.PC)
	t.spilled = b.Spill
	vm.collectAtExit()
	ref := vm.birth(b, vm.modules[vm.fnMid[idx]], spill)
	vm.mem.WriteSlot(spill, value.NewObject(ref).Pair())
	// The collection may have tenured an object born before this one, which the code goes on to
	// append to with no barrier: it has each in a register or in a slot of the frame.
	remember := func(at mem.Ref) {
		if v := value.FromPair(vm.mem.ReadSlot(at)); v.Kind == value.KindObject && v.Payload != 0 {
			vm.mem.Barrier(mem.Ref(v.Payload))
		}
	}
	for i := 1; i < b.Spill; i++ {
		remember(spill + mem.Ref(i*mem.SlotSize))
	}
	for i := range int(vm.nat.Fns[idx].NumRegs) {
		remember(frame + regBase + mem.Ref(i*mem.SlotSize))
	}
	t.spilled = 0
	vm.nat.PopExit(saved)
	return int(b.Resume)
}

// markBirthSpill marks what a birth's code kept in the spill cell (tier2Birth).
func (vm *VM) markBirthSpill() {
	t := vm.t2
	if t == nil {
		return
	}
	for i := 1; i < t.spilled; i++ {
		vm.markReachable(value.FromPair(vm.mem.ReadSlot(t.birthSpill + mem.CellHeaderSize + mem.Ref(i*mem.SlotSize))))
	}
}

// birth fills birth b's site cache from what is there now and returns the object (a virtual
// birth's: its prototype), 0 for none: the code then deoptimizes, and the baseline code births it. m
// is the running module, spill the spill cell's slots.
func (vm *VM) birth(b *baseline.Birth, m *module, spill mem.Ref) uint32 {
	cache := mem.Ref(b.Cache)
	read := func(off int) uint32 { return vm.mem.ReadUint32(cache + mem.Ref(off)) }
	write := func(off int, v uint32) { vm.mem.WriteUint32(cache+mem.Ref(off), v) }
	var fn, proto, entry, ext uint32
	if b.Ctor {
		fn = uint32(value.FromPair(vm.mem.ReadSlot(spill + mem.SlotSize)).Payload)
		cell := vm.objInternal(fn)
		if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell {
			return 0
		}
		// The code finds the entry in the function's own cell or its first extension block: a
		// function's "prototype" is made after its direct capacity is taken.
		at, off, flags, found := vm.ownEntry(fn, vm.mem.ReadUint32(mem.HdrPrototypeKey))
		if !found || at != fn && at != vm.readU32(fn, value.ObjNextOff) || flags&value.PropAccessor != 0 {
			return 0
		}
		if at != fn {
			ext = 1
		}
		entry = uint32(mem.CellHeaderSize + off)
		p := value.FromPair(vm.mem.ReadSlot(mem.Ref(at) + mem.Ref(entry) + value.PropValueOff))
		if p.Kind != value.KindObject || vm.ctorInstanceCap(cell, vm.readU32(cell, value.FuncTargetOff)) != b.Cap {
			return 0
		}
		proto = uint32(p.Payload)
	} else {
		proto = vm.mem.ReadUint32(mem.HdrObjectProto)
	}
	if held := read(value.BirthProtoOff); held != 0 && (held != proto || read(value.BirthFnOff) != fn) {
		write(value.BirthMissOff, read(value.BirthMissOff)+1)
	}
	if read(value.BirthMissOff) >= tier2BirthMisses {
		return 0
	}
	keys := make([]uint32, len(b.Appends))
	var sets []uint32
	for i, a := range b.Appends {
		k := value.FromPair(vm.mem.ReadSlot(mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(a.Key)*mem.SlotSize))
		keys[i] = k.Ref()
		if a.Set {
			sets = append(sets, k.Ref())
		}
	}
	if len(sets) > 0 && !vm.absentOnChain(proto, sets) {
		return 0
	}
	// A literal is born unshaped, as handNewObject leaves it; its first append takes the root, as
	// handDefineProp's does.
	root := vm.shapeRootFor(proto, b.Cap)
	shapes := make([]uint32, len(b.Appends))
	for i, a := range b.Appends {
		parent := root
		if a.Parent >= 0 {
			parent = shapes[a.Parent]
		}
		if parent != 0 {
			shapes[i] = vm.heap.ShapeChild(parent, keys[i], value.DefaultDataAttrs)
		}
		write(value.BirthShapesOff+4*i, shapes[i])
	}
	obj := proto
	if !b.Virtual {
		cell, err := vm.mem.Alloc(value.TagObject, value.PlainBodySize(b.Cap))
		if err != nil {
			return 0
		}
		vm.mem.WriteU32(cell, value.ObjProtoOff, proto)
		if b.Ctor {
			vm.mem.WriteU32(cell, value.ObjShapeOff, root)
		}
		obj = uint32(cell)
	}
	write(value.BirthFnOff, fn)
	write(value.BirthProtoOff, proto)
	write(value.BirthRootOff, root)
	write(value.BirthEntryOff, entry)
	write(value.BirthExtOff, ext)
	write(value.BirthEpochOff, vm.chainEpoch)
	return obj
}

// materialize makes the objects of deoptimization d, which the tier-2 code of flat function idx
// never made, from the values it left in the spill cell, and writes each into the slots of frames
// that hold it: frames[0] the function's own, then those d pushed, as many as there are. Each
// object is in its slots, rooted, before anything else is allocated.
func (vm *VM) materialize(d *baseline.Deopt, idx int, frames []mem.Ref) error {
	if len(d.Objects) == 0 {
		return nil
	}
	t := vm.t2
	m := vm.modules[vm.fnMid[idx]]
	spill := t.birthSpill + mem.CellHeaderSize
	t.spilled = d.Spill
	saved := vm.nat.PushHandoffExit(uint32(frames[0]), idx, d.PC)
	defer func() {
		t.spilled = 0
		vm.nat.PopExit(saved)
	}()
	constant := func(k int) value.Value {
		return value.FromPair(vm.mem.ReadSlot(mem.Ref(m.constsRef) + mem.CellHeaderSize + mem.Ref(k)*mem.SlotSize))
	}
	spilled := func(n int) value.Value {
		return value.FromPair(vm.mem.ReadSlot(spill + mem.Ref(n)*mem.SlotSize))
	}
	for _, o := range d.Objects {
		vm.collectAtExit()
		proto := uint32(spilled(o.Proto).Payload)
		cell, err := vm.mem.Alloc(value.TagObject, value.PlainBodySize(o.Cap))
		if err != nil {
			return err
		}
		vm.mem.WriteU32(cell, value.ObjProtoOff, proto)
		if o.Ctor {
			vm.mem.WriteU32(cell, value.ObjShapeOff, vm.shapeRootFor(proto, o.Cap))
		}
		for _, s := range o.Into {
			if s.Frame < len(frames) {
				vm.mem.WriteSlot(frames[s.Frame]+regBase+mem.Ref(s.Slot)*mem.SlotSize, value.NewObject(uint32(cell)).Pair())
			}
		}
		t.stats.Materialized++
		for _, f := range o.Fields {
			v := f.Value
			switch {
			case f.Spill > 0:
				v = spilled(f.Spill)
			case f.Pool >= 0:
				v = constant(f.Pool)
			}
			if err := vm.defineOwnProp(uint32(cell), constant(int(f.Key)).Ref(), v, value.DefaultDataAttrs); err != nil {
				return err
			}
		}
		if tier2Materialized != nil {
			tier2Materialized(vm, uint32(cell))
		}
	}
	return nil
}

// tier2Materialized, set by a test, sees each object a deoptimization made, whole.
var tier2Materialized func(*VM, uint32)

// absentOnChain reports whether no object on the prototype chain from proto has any of keys, or
// answers a lookup other than from its entries (chainFill's rule, and an array's or a String's
// "length", which is no entry), and then marks each link value.ObjAppendProto: a new entry or
// prototype on one bumps the chain epoch.
func (vm *VM) absentOnChain(proto uint32, keys []uint32) bool {
	if vm.anyDeferredNs {
		return false
	}
	for o := proto; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if vm.readU32(o, value.ObjFlagsOff)&value.ObjModuleNamespace != 0 {
			return false
		}
		if in := vm.objInternal(o); in != 0 {
			switch vm.mem.Cell(mem.Ref(in)).Tag {
			case value.TagFuncCell:
			case value.TagElements, value.TagArrayDict, value.TagPrimitive:
				if slices.Contains(keys, vm.lengthKeyRef()) {
					return false
				}
			default:
				return false
			}
		}
		if slices.ContainsFunc(keys, func(k uint32) bool {
			_, _, _, found := vm.ownEntry(o, k)
			return found
		}) {
			return false
		}
	}
	for o := proto; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if f := vm.readU32(o, value.ObjFlagsOff); f&value.ObjAppendProto == 0 {
			vm.writeU32(o, value.ObjFlagsOff, f|value.ObjAppendProto)
		}
	}
	return true
}
