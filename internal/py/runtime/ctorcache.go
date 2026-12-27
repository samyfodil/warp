package runtime

import (
	"fmt"
	"strconv"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// ctorInfo is what calling a class needs from its MRO and its metaclass's (callClassKw,
// constructInstance, newInstance), kept per class while the class, and its metaclass when that is a
// class, keep the version tags it was found under (typeVersion).
type ctorInfo struct {
	version uint32
	// meta is the metaclass's cell when it is a class, metaVersion its tag; metaCall reports a
	// __call__ of its own, which a class call goes through.
	meta        mem.Ref
	metaVersion uint32
	metaCall    bool
	init        Value
	// plain: object's __new__ makes the instance (constructInstance's default case: no __new__ of
	// the class's own, no builtin base value, not abstract, makeable); objectInit: the class keeps
	// object's __init__; hasDel: it has a __del__.
	plain, objectInit, hasDel bool
	// noNew: the class cannot be made (noNew).
	noNew bool
	// getattribute is the class's __getattribute__, customGA whether it is not object's.
	getattribute Value
	customGA     bool
	// slots is the slot values an instance has (slotCount), which it is born with.
	slots int
	// shape is the shape a plain instance is born with (shapeInstance), 0 until the first.
	shape uint32
	// plans are the plans made for the class (noteCtorPlan, noteSpecialPlan), the last its current
	// one: the older ones' versions are gone, but a frame a template pushed may still run their
	// functions. planned: noteCtorPlan has looked at this version; specials: noteSpecialPlan has.
	plans             []mem.Ref
	planned, specials bool
}

// ctorOf is class cls's ctorInfo, false for a class that has no version tag to give.
func (r *Runtime) ctorOf(cls Value) (*ctorInfo, bool) {
	if cls.Kind != model.KClass {
		return nil, false
	}
	ref := mem.Ref(cls.Payload)
	old, ok := r.ctors[ref]
	if ok && old.version != 0 && old.version == r.typeVersion(ref) &&
		(old.meta == 0 || r.metaOf(cls) == Value{Kind: model.KClass, Payload: uint64(old.meta)} && r.typeVersion(old.meta) == old.metaVersion) {
		return old, true
	}
	v := r.assignVersion(cls)
	if v == 0 {
		return nil, false
	}
	ci := &ctorInfo{version: v}
	ci.slots = r.slotCount(cls)
	if ok {
		ci.plans = old.plans
	}
	if m := r.metaOf(cls); m.Kind == model.KClass {
		if ci.metaVersion = r.assignVersion(m); ci.metaVersion == 0 {
			return nil, false
		}
		ci.meta = mem.Ref(m.Payload)
		fn, ok := r.lookup(m, "__call__")
		ci.metaCall = ok && !r.isTypeMethod(fn, tyType, "__call__")
	}
	base := r.clsBase(ref)
	newFn, _ := r.lookup(cls, "__new__")
	ci.noNew = r.noNew(cls)
	ci.init, _ = r.lookup(cls, "__init__")
	userNew := true
	for _, t := range []int{tyObject, tyTuple, tyStr, tyInt, tyFloat, tyComplex, tyFrozenset, tyEnumerate, tyZip, tyMap, tyFilter, tyReversed} {
		userNew = userNew && !r.isTypeMethod(newFn, t, "__new__")
	}
	ci.plain = !userNew && !ci.noNew && !isExcType(base) && base != tyModule && !valueBases[base] && r.abstractCheck(cls) == nil
	ci.objectInit = r.isTypeMethod(ci.init, tyObject, "__init__")
	_, ci.hasDel = r.lookup(cls, "__del__")
	ga, ok := r.lookup(cls, "__getattribute__")
	ci.getattribute, ci.customGA = ga, ok && !r.isTypeMethod(ga, tyObject, "__getattribute__")
	if r.ctors == nil {
		r.ctors = map[mem.Ref]*ctorInfo{}
	}
	r.ctors[ref] = ci
	return ci, true
}

// constructPlain is constructInstance's default case for a class whose ctorInfo is plain: object's
// __new__, then the class's __init__.
func (r *Runtime) constructPlain(cls Value, ci *ctorInfo, args []Value, kwn []string, kwv []Value) (Value, error) {
	inst, err := r.newInstanceOf(cls, None, ci)
	if err != nil {
		return Value{}, err
	}
	if !ci.planned {
		r.noteCtorPlan(cls, ci, inst)
	}
	if ci.objectInit {
		if len(args) > 0 || len(kwn) > 0 {
			return Value{}, raise("TypeError", "%s() takes no arguments", r.clsName(mem.Ref(cls.Payload)))
		}
		return inst, nil
	}
	res, err := r.callSpecialKw(ci.init, inst, args, kwn, kwv)
	if err != nil {
		return Value{}, err
	}
	if res.Kind != model.KNone {
		return Value{}, raise("TypeError", "__init__() should return None, not '%s'", r.typeName(res))
	}
	return inst, nil
}

// maxPlans is the most construct plans a class is given: one whose __init__ keeps changing it calls
// in Go.
const maxPlans = 4

// noteCtorPlan gives class cls, whose ctorInfo ci is plain, a plan (mem.PyCtor*) made from inst, an
// instance just born, that constructs: for a call template to make its instances in machine code and
// call its __init__ in place of constructPlain. Only a class of a builtin metaclass, without a
// __del__, whose instances are shaped and whose __init__ is a Python function with no free variables
// has one.
func (r *Runtime) noteCtorPlan(cls Value, ci *ctorInfo, inst Value) {
	ci.planned = true
	if r.opts.NoNative || r.opts.GCStress || ci.meta != 0 || ci.hasDel || ci.shape == 0 || len(ci.plans) >= maxPlans {
		return
	}
	if ci.objectInit {
		r.makePlan(cls, ci, inst, mem.PyCtorKindBare)
		return
	}
	if ci.init.Kind != value.KindFunction || r.pyFunc(r.funcIndex(ci.init)).Frees > 0 {
		return
	}
	r.makePlan(cls, ci, inst, mem.PyCtorKindNone)
}

// noteStrPlan gives class cls, a str subclass with str's __new__ and object's __init__ whose instance
// inst was just born holding a str, a plan for the jitcore's object() kernel to make its instances of
// one str or int argument.
func (r *Runtime) noteStrPlan(cls Value, inst Value) {
	ci, ok := r.ctorOf(cls)
	if !ok || ci.planned {
		return
	}
	ci.planned = true
	if r.opts.NoNative || r.opts.GCStress || ci.meta != 0 || ci.hasDel || !ci.objectInit || len(ci.plans) >= maxPlans {
		return
	}
	r.makePlan(cls, ci, inst, mem.PyCtorKindStr)
}

// noteObjectPlan publishes object()'s plan for the jitcore's object() kernel, made from inst, an
// object() just born, when it has none.
func (r *Runtime) noteObjectPlan(inst Value) {
	w := r.m.ReadUint64(mem.HdrPyBuiltinKernels)
	at := mem.Ref(uint32(w)) - kernelObjectPlanOff
	if r.opts.NoNative || r.opts.GCStress || uint32(w) == 0 || r.m.ReadUint32(at) != 0 {
		return
	}
	cell, err := r.m.Alloc(value.TagNativeFnTable, mem.PyCtorMoldOff+r.m.Cell(mem.Ref(inst.Payload)).Size)
	if err != nil {
		return
	}
	r.m.Pin(cell)
	body := cell + mem.CellHeaderSize
	r.m.WriteUint32(body+mem.PyCtorKindOff, mem.PyCtorKindBare)
	r.planMold(body, inst, 0)
	r.m.WriteUint32(at, uint32(body))
}

// noteSpecialPlan gives class cls a plan whose __getitem__ or __setitem__ a subscript template calls,
// or whose __getattribute__ an attribute load's does, when its version has none and one of them is a
// Python function.
func (r *Runtime) noteSpecialPlan(cls Value) {
	ci, ok := r.ctorOf(cls)
	if !ok || ci.specials || r.opts.NoNative || r.opts.GCStress {
		return
	}
	ci.specials = true
	if n := len(ci.plans); n >= maxPlans || n > 0 && r.m.ReadUint32(ci.plans[n-1]+mem.CellHeaderSize+mem.PyCtorVersionOff) == ci.version {
		return
	}
	for _, sp := range planSpecials {
		if r.planSpecial(cls, sp.name).Kind != 0 {
			r.makePlan(cls, ci, Value{}, mem.PyCtorKindNone)
			return
		}
	}
}

// planSpecial is the special method name of class cls when a plan may name it: a Python function,
// which the template's call gives its closure.
func (r *Runtime) planSpecial(cls Value, name string) Value {
	fn, ok := r.lookup(cls, name)
	if !ok || fn.Kind != value.KindFunction {
		return Value{}
	}
	return fn
}

// planSpecials are the special methods a plan names, by their offsets in it.
var planSpecials = [...]struct {
	off  mem.Ref
	name string
}{{mem.PyCtorGetItemOff, "__getitem__"}, {mem.PyCtorSetItemOff, "__setitem__"}, {mem.PyCtorGetAttrOff, "__getattribute__"}}

// makePlan makes class cls's plan for its version, ci's, the current one: one that constructs from
// inst, an instance just born, as kind says (its __init__ called for PyCtorKindNone), unless inst is
// unset.
func (r *Runtime) makePlan(cls Value, ci *ctorInfo, inst Value, kind uint32) {
	var size, slots uint32
	if inst.Kind != 0 {
		var ok bool
		// Only an __init__ call constructs an instance with slot values in machine code.
		if size, slots, ok = r.moldSize(inst); !ok || slots != 0 && kind != mem.PyCtorKindNone {
			inst, size, slots = Value{}, 0, 0
		}
	}
	cell, err := r.m.Alloc(value.TagNativeFnTable, mem.PyCtorMoldOff+size)
	if err != nil {
		return
	}
	r.m.Pin(cell)
	body := cell + mem.CellHeaderSize
	r.m.WriteUint32(body+mem.PyCtorVersionOff, ci.version)
	r.m.WriteUint32(body+mem.PyCtorClassOff, uint32(cls.Payload))
	if inst.Kind != 0 {
		r.planMold(body, inst, slots)
		r.m.WriteUint32(body+mem.PyCtorKindOff, kind)
		switch kind {
		case mem.PyCtorKindNone:
			r.m.WriteUint32(body+mem.PyCtorInitOff, uint32(ci.init.Payload))
			r.own(ci.init)
		case mem.PyCtorKindStr:
			base := body + mem.PyCtorMoldOff + mem.CellHeaderSize + value.PyInstBaseOff
			r.m.WriteUint64(base, None.Kind)
			r.m.WriteUint64(base+8, None.Payload)
		}
	}
	for _, s := range planSpecials {
		if fn := r.planSpecial(cls, s.name); fn.Kind != 0 {
			r.m.WriteUint32(body+s.off, uint32(fn.Payload))
			r.own(fn)
		}
	}
	ci.plans = append(ci.plans, cell)
	r.heap.WriteCellValue(uint32(cls.Payload), leadOff(clsPlan), Int(int64(body)))
}

// moldSize is the bytes of inst's mold: its cell, and, when it has slot values, their tuple's block
// after it; slots is the plan's word for them (mem.PyCtorSlotsOff). ok is false for slot values whose
// entry is not in inst's own cell.
func (r *Runtime) moldSize(inst Value) (size, slots uint32, ok bool) {
	obj := mem.Ref(inst.Payload)
	size = r.m.Cell(obj).Size
	cell, off, has := r.privateEntry(obj, pkSlots)
	if !has {
		return size, 0, true
	}
	if mem.Ref(cell) != obj {
		return 0, 0, false
	}
	t := mem.Ref(r.heap.EntryRaw(cell, off).Payload)
	at := mem.CellHeaderSize + uint32(off) + value.PropValueOff + 8
	return size + mem.CellPrefixSize + r.m.Cell(t).Size, at | (size+mem.CellPrefixSize)<<16, true
}

// planMold writes inst, an instance just born, into the plan whose body is body as the instances it
// makes are born: its block's bytes, their free list's head and its cell, uncounted, then, for slots
// (moldSize's word) not 0, its slot values' block, the tuple counted once (by the instance).
func (r *Runtime) planMold(body mem.Ref, inst Value, slots uint32) {
	obj := mem.Ref(inst.Payload)
	size := r.m.Cell(obj).Size
	total := size + mem.CellPrefixSize
	mold := body + mem.PyCtorMoldOff
	if slots != 0 {
		t := mem.Ref(r.m.ReadUint64(obj + mem.Ref(slots&0xffff)))
		at := mold + mem.Ref(slots>>16)
		r.m.WriteUint64(at-mem.CellPrefixSize, uint64(mem.TagPrefix)|rcOne)
		r.moldCell(body, at, t)
		total += mem.CellPrefixSize + r.m.Cell(t).Size
	}
	var free uint32
	if g := total >> 3; g >= mem.FreeArenaMin && g <= mem.FreeArenaMax {
		free = mem.BirthLogFreeHeads + 4*(g-mem.FreeArenaMin)
	}
	r.m.WriteUint32(body+mem.PyCtorTotalOff, total)
	r.m.WriteUint32(body+mem.PyCtorFreeOff, free)
	r.m.WriteUint32(body+mem.PyCtorSlotsOff, slots)
	r.moldCell(body, mold, obj)
}

// moldCell copies cell c to at, in the plan whose body is body, as it is born: its header without
// collector flags, then its body.
func (r *Runtime) moldCell(body, at, c mem.Ref) {
	r.m.WriteUint64(at, r.m.ReadUint64(c)&^0xFF00)
	copy(r.m.Body(body - mem.CellHeaderSize)[at+mem.CellHeaderSize-body:], r.m.Body(c))
}

// ctorWhy says why a call of class cls has no construct plan the call template takes, for the call
// statistics.
func (r *Runtime) ctorWhy(cls Value) string {
	if cls.Kind != model.KClass {
		return "builtin type"
	}
	ci, ok := r.ctorOf(cls)
	switch {
	case !ok:
		return "no version"
	case ci.meta != 0:
		return "metaclass"
	case ci.hasDel:
		return "__del__"
	case ci.objectInit && len(ci.plans) == 0:
		return fmt.Sprintf("object.__init__ unplanned shape=%t planned=%t", ci.shape != 0, ci.planned)
	case ci.objectInit:
		return "object.__init__ kind=" + strconv.Itoa(int(r.m.ReadUint32(ci.plans[len(ci.plans)-1]+mem.CellHeaderSize+mem.PyCtorKindOff)))
	case !ci.plain:
		return "not plain"
	case ci.shape == 0:
		return "no shape"
	case ci.init.Kind != value.KindFunction:
		return "__init__ " + r.typeName(ci.init)
	case r.pyFunc(r.funcIndex(ci.init)).Frees > 0:
		return "__init__ closure"
	case len(ci.plans) == 0:
		return "no plan"
	}
	return "planned"
}

// dropPlans lets go of the construct plans of class ref, which is dying.
// forgetCtors drops every class's ctorInfo, the construct plans with them.
func (r *Runtime) forgetCtors() {
	for ref, ci := range r.ctors {
		if len(ci.plans) > 0 {
			r.dropPlans(ref)
			r.heap.WriteCellValue(uint32(ref), leadOff(clsPlan), Int(0))
		}
	}
	clear(r.ctors)
}

// planFuncs are the functions plan cell holds a count of: its __init__ and its special methods.
func (r *Runtime) planFuncs(cell mem.Ref) []Value {
	var fns []Value
	for _, off := range []mem.Ref{mem.PyCtorInitOff, mem.PyCtorGetItemOff, mem.PyCtorSetItemOff, mem.PyCtorGetAttrOff} {
		if ref := r.m.ReadUint32(cell + mem.CellHeaderSize + off); ref != 0 {
			fns = append(fns, Value{Kind: value.KindFunction, Payload: uint64(ref)})
		}
	}
	return fns
}

func (r *Runtime) dropPlans(ref mem.Ref) {
	ci, ok := r.ctors[ref]
	if !ok {
		return
	}
	for _, cell := range ci.plans {
		for _, fn := range r.planFuncs(cell) {
			r.disown(fn)
		}
		r.m.Unpin(cell)
	}
	ci.plans = nil
}

// mcacheSize is the number of entries of the method cache (lookup): CPython's type method cache,
// 4096 entries by (version tag, name).
const mcacheSize = 1 << 12

// mcacheEntry is one name's lookup along the MRO of the class with version tag version.
type mcacheEntry struct {
	version uint32
	ok      bool
	name    string
	v       Value
}

// mcacheIndex is the entry of the method cache a class version and a name share: the name's bytes
// by address (names are the program's strings and the runtime's constants), its length and the tag.
func mcacheIndex(version uint32, name string) int {
	h := (uint64(version)<<32 ^ uint64(uintptr(unsafe.Pointer(unsafe.StringData(name))))>>3 ^ uint64(len(name))) * 0x9E3779B97F4A7C15
	return int(h >> 52)
}
