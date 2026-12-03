package runtime

import (
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The attribute plan table answers hasattr(x, "name") and getattr(x, "name"[, default]) from machine
// code (the generated kernels PyHasattr and PyGetattr, kbuild/defs py_attr.go), CPython's
// _PyObject_LookupAttr asked of a class that has not changed. An entry says, for a receiver key and a
// name's cell, whether the lookup finds the name (planPresent) or not (planAbsent), or where an
// instance's own entry or a function's dict would be (planOwn, planFuncAbsent); the builtins fill it
// when they answer, the kernels read it.
//
// A receiver's key is its kind in the high word and in the low its class (an instance), itself (a
// class or a builtin type) or nothing (a kind no class or instance dict stands behind: the lookup
// there is fixed since the runtime's tables were made). A class's answer holds while it has the
// version tag the entry recorded (typeModified takes it away), so an entry survives a class's change
// no longer than an attribute cache's. The name's cell is pinned while an entry holds it, so no other
// string takes its ref.
const (
	planEntrySize = 1 << 5
	planEntries   = 1 << jitcore.PyPlanBits
	planAbsent    = 1
	planPresent   = 2
	// planOwn: an instance's own entry under the property key at planPropOff, the class having
	// nothing under the name; planFuncAbsent: absent from a function without an attribute dict (the
	// entry under the key at planPropOff), or from a bound method of one.
	planOwn        = 3
	planFuncAbsent = 4
	// planMethod: an instance's class gives a function (its ref in the answer's high word) that no own
	// entry under the property key at planPropOff shadows; a receiver with the entry declines.
	planMethod = 5
	// planDictOwn: an instance that reads through its dict (setInstDict) holds the name as a str key
	// of it, the class having nothing under the name or a plain value.
	planDictOwn = 6
	// planDequeLen: a truth plan's instance is true when its deque state holds an item.
	planDequeLen = 7
	// planGeneric marks the key of a plan for object.__getattribute__'s lookup, which no class's own
	// __getattribute__ or __getattr__ takes part in.
	planGeneric = 1 << 63
	// planTruth marks the key of a truth plan (noteTruthPlan) and planIter of an iter plan
	// (noteIterPlan), whose name is planFlagName: no str cell has that ref.
	planTruth = 1 << 62
	// planLen marks the key of a len plan (noteLenPlan).
	planLen      = 1 << 60
	planIter     = 1 << 61
	planFlagName = 1
)

const (
	planKeyOff     = 0
	planNameOff    = 8
	planVersionOff = 12
	planResultOff  = 16
	planPropOff    = 24
)

// planSlot is the offset from the table's entries of the first entry of the set of two that may hold
// key and name, as the kernels hash; the other is next to it (slot ^ planEntrySize).
func planSlot(key uint64, name uint32) mem.Ref {
	h := (key*jitcore.PyPlanHash ^ uint64(name)) * jitcore.PyPlanHash
	return mem.Ref(h>>(64-jitcore.PyPlanBits)) * planEntrySize
}

// planFirstWay is the set's way notePlan fills first: 0, or planEntrySize for a test that has the
// kernels find every pair in the second.
var planFirstWay mem.Ref

// planEntry is the entry notePlan writes key and name to: the set's entry that holds them, else a
// free one, else the first, whose old pair moves to the second, so the newest two of the set's pairs
// stay. fresh tells that the entry held no pair of key and name, evicted the name of the pair that
// left the set (0 for none).
func (r *Runtime) planEntry(base mem.Ref, key uint64, name uint32) (e mem.Ref, fresh bool, evicted uint32) {
	first := planSlot(key, name) ^ planFirstWay
	set := [2]mem.Ref{base + first, base + (first ^ planEntrySize)}
	for _, e := range set {
		if r.m.ReadUint32(e+planNameOff) == name && r.m.ReadUint64(e+planKeyOff) == key {
			return e, false, 0
		}
	}
	for _, e := range set {
		if r.m.ReadUint32(e+planNameOff) == 0 {
			return e, true, 0
		}
	}
	evicted = r.m.ReadUint32(set[1] + planNameOff)
	for off := mem.Ref(0); off < planEntrySize; off += 8 {
		r.m.WriteUint64(set[1]+off, r.m.ReadUint64(set[0]+off))
	}
	return set[0], true, evicted
}

// planBase is where the table's entries start, in the word before the kernel table's builtin count,
// made when the first plan is noted: 0 before, which the kernels treat as no table.
func (r *Runtime) planBase() (mem.Ref, error) {
	at := mem.Ref(uint32(r.m.ReadUint64(mem.HdrPyBuiltinKernels))) - 16
	if base := mem.Ref(r.m.ReadUint32(at)); base != 0 {
		return base, nil
	}
	cell, err := r.m.Alloc(value.TagNativeFnTable, planEntries*planEntrySize)
	if err != nil {
		return 0, err
	}
	r.m.Pin(cell)
	clear(r.m.Body(cell))
	r.m.WriteUint32(at, uint32(cell+mem.CellHeaderSize))
	return cell + mem.CellHeaderSize, nil
}

// planKinds are the kinds whose lookups no program changes: no class stands behind them, and a
// builtin type takes no attribute.
var planKinds = map[uint64]bool{
	model.KNone: true, model.KBool: true, model.KInt: true, model.KFloat: true, value.KindString: true,
	value.KindBigInt: true, model.KTuple: true, model.KList: true, model.KDict: true, model.KSet: true,
	model.KFrozenSet: true, model.KBytes: true,
}

// planKey is the key, version tag, answer and property key of the plan for obj's lookup of name,
// found or not, when the lookup is one the plans answer: any name of a plain kind; an absent name of
// a builtin type or of a class whose metaclass is type; a name an instance's class gives a builtin,
// or a function no own entry shadows (planMethod); an instance's own entry of a name its class has
// nothing under or a plain value under (planOwn); an absent name of a function without an attribute
// dict or of a bound method of one; any name of a class or a builtin type that is not a descriptor
// of a Python class's. A generic plan (object.__getattribute__'s) is an instance's, found, which no
// class's own __getattribute__ takes part in.
func (r *Runtime) planKey(obj Value, name string, found, generic bool) (key uint64, version uint32, result uint64, prop uint32, ok bool) {
	result = planAbsent
	if found {
		result = planPresent
	}
	switch obj.Kind {
	case model.KObj:
		if !found {
			return
		}
		if _, custom := r.userGetattribute(obj); custom && !generic {
			return
		}
		cls := r.classOf(obj)
		if cls.Kind != model.KClass {
			return
		}
		cv, inClass := r.lookup(cls, name)
		k, named := r.nameKey(name)
		plain := named && r.m.ReadUint32(mem.Ref(obj.Payload)+mem.CellHeaderSize+value.ObjInternalOff) == 0
		switch {
		case (!inClass || plainClassValue(cv)) && !plain && r.readsThroughDict(obj, name):
			result = planDictOwn
		case !inClass || plainClassValue(cv):
			if !plain {
				return 0, 0, 0, 0, false
			}
			if _, _, _, own := r.heap.OwnEntry(uint32(obj.Payload), k, value.PropPrivate); !own {
				return 0, 0, 0, 0, false
			}
			result, prop = planOwn, k
		case cv.Kind == value.KindFunction && plain:
			result, prop = planMethod|cv.Payload<<32, k
		case cv.Kind != value.KindFunction && cv.Kind != model.KBuiltin:
			return
		}
		if version = r.assignVersion(cls); version == 0 {
			return
		}
		key = model.KObj<<32 | cls.Payload
		if generic {
			key |= planGeneric
		}
		return key, version, result, prop, true
	}
	if generic {
		return
	}
	switch obj.Kind {
	case value.KindFunction, model.KMeth:
		fn := obj
		if obj.Kind == model.KMeth {
			fn = r.methFunc(obj)
		}
		if found || fn.Kind != value.KindFunction {
			return
		}
		if _, dict := r.fnProp(fn, pkDict); dict {
			return
		}
		k, err := r.internKey(pkDict)
		if err != nil {
			return
		}
		return obj.Kind << 32, 0, planFuncAbsent, k, true
	case model.KClass:
		if r.metaOf(obj).Kind == model.KClass {
			return
		}
		cv, inClass := r.lookup(obj, name)
		if found != inClass || inClass && isInstance(cv) {
			return
		}
		if version = r.assignVersion(obj); version == 0 {
			return
		}
		return model.KClass<<32 | obj.Payload, version, result, 0, true
	case model.KType:
		if found {
			if _, inClass := r.lookup(obj, name); !inClass {
				return
			}
		}
		return model.KType<<32 | obj.Payload, 0, result, 0, true
	}
	if !planKinds[obj.Kind] {
		return
	}
	return obj.Kind << 32, 0, result, 0, true
}

// readsThroughDict reports whether instance obj reads its attributes through a dict (an object cell
// over a hash table, setInstDict's) that holds name as a str key.
func (r *Runtime) readsThroughDict(obj Value, name string) bool {
	d := mem.Ref(r.heap.ObjInternal(uint32(obj.Payload)))
	if d == 0 || r.m.Cell(d).Tag != value.TagObject {
		return false
	}
	if t := mem.Ref(r.heap.ObjInternal(uint32(d))); t == 0 || !r.isTable(t) {
		return false
	}
	_, ok := r.dictGetStr(d, name)
	return ok
}

// plainClassValue reports whether a class attribute is a value of a kind no descriptor is of, which an
// instance's own entry of its name outranks.
func plainClassValue(v Value) bool {
	switch v.Kind {
	case model.KNone, model.KBool, model.KInt, model.KFloat, value.KindString, model.KBytes, model.KTuple:
		return true
	}
	return false
}

// notePlan records what hasattr or getattr (object.__getattribute__ when generic) found of name, the
// str nameV, in obj, for the kernels.
func (r *Runtime) notePlan(obj, nameV Value, name string, found, generic bool) {
	if nameV.Kind != value.KindString || r.m.ReadUint64(mem.HdrPyBuiltinKernels) == 0 {
		return
	}
	key, version, result, prop, ok := r.planKey(obj, name, found, generic)
	if !ok {
		return
	}
	base, err := r.planBase()
	if err != nil {
		return
	}
	ref := mem.Ref(nameV.Payload)
	e, fresh, evicted := r.planEntry(base, key, uint32(ref))
	if fresh {
		if r.planNames == nil {
			r.planNames = map[mem.Ref]int{}
		}
		if r.planNames[ref]++; r.planNames[ref] == 1 {
			r.m.Pin(ref)
		}
		r.planUnpin(evicted)
	}
	r.m.WriteUint64(e+planKeyOff, key)
	r.m.WriteUint32(e+planNameOff, uint32(ref))
	r.m.WriteUint32(e+planVersionOff, version)
	r.m.WriteUint64(e+planResultOff, result)
	r.m.WriteUint32(e+planPropOff, prop)
}

// planUnpin lets go of the pin a plan that left the table held on its name's cell.
func (r *Runtime) planUnpin(name uint32) {
	if name == 0 || name == planFlagName {
		return
	}
	if r.planNames[mem.Ref(name)]--; r.planNames[mem.Ref(name)] == 0 {
		delete(r.planNames, mem.Ref(name))
		r.m.Unpin(mem.Ref(name))
	}
}

// noteTruthPlan records that instance or exception obj, whose class gives neither __bool__ nor
// __len__, is true while the class keeps its version tag (a builtin type, which takes no attribute,
// always): the kernel PyTruth answers so. The key holds obj's kind and its class's kind and ref.
func (r *Runtime) noteTruthPlan(obj Value) { r.noteFlagPlan(obj, planTruth, planAbsent) }

// noteDequeTruthPlan records that instance obj, whose class gives no __bool__ and deque's __len__,
// is true when its deque holds an item while the class keeps its version tag.
func (r *Runtime) noteDequeTruthPlan(obj Value) { r.noteFlagPlan(obj, planTruth, planDequeLen) }

// noteLenPlan records that instance obj, of a str subclass whose class's __len__ is str's, has its
// str's length while the class keeps its version tag: the kernel PyLen answers it.
func (r *Runtime) noteLenPlan(obj Value) { r.noteFlagPlan(obj, planLen, planAbsent) }

// noteIterPlan records that instance obj, whose class gives no __iter__, iterates its builtin base
// (getIter's ownedIter) while the class keeps its version tag: the kernel PyIter does so.
func (r *Runtime) noteIterPlan(obj Value) { r.noteFlagPlan(obj, planIter, planAbsent) }

// noteFlagPlan is noteTruthPlan's entry under key mark, answering result.
func (r *Runtime) noteFlagPlan(obj Value, mark, result uint64) {
	if r.m.ReadUint64(mem.HdrPyBuiltinKernels) == 0 {
		return
	}
	cls := r.classOf(obj)
	var version uint32
	switch cls.Kind {
	case model.KClass:
		if version = r.assignVersion(cls); version == 0 {
			return
		}
	case model.KType:
	default:
		return
	}
	base, err := r.planBase()
	if err != nil {
		return
	}
	key := mark | obj.Kind<<40 | cls.Kind<<32 | cls.Payload
	e, fresh, evicted := r.planEntry(base, key, planFlagName)
	if fresh {
		r.planUnpin(evicted)
	}
	r.m.WriteUint64(e+planKeyOff, key)
	r.m.WriteUint32(e+planNameOff, planFlagName)
	r.m.WriteUint32(e+planVersionOff, version)
	r.m.WriteUint64(e+planResultOff, result)
	r.m.WriteUint32(e+planPropOff, 0)
}

// The method plan table gives machine code the class function a megamorphic site's receiver finds
// (attrByPlan): an entry per receiver shape, class and name, which names the function while the
// class keeps the version tag the entry recorded. A shape fixes the names an instance has of its own,
// so the function is what a receiver of that shape and class finds, as a site's cache entry for
// that shape says (icShaped). Its entries start at the word 24 bytes before the kernel table's builtin
// count, made when the first plan is noted.
const (
	methodPlanEntrySize = 1 << jitcore.PyMethodPlanShift
	methodPlanKeyOff    = 0
	methodPlanNameOff   = 8
	methodPlanVerOff    = 12
	methodPlanValueOff  = 16
)

func (r *Runtime) methodPlanBase() (mem.Ref, error) {
	at := mem.Ref(uint32(r.m.ReadUint64(mem.HdrPyBuiltinKernels))) - 24
	if base := mem.Ref(r.m.ReadUint32(at)); base != 0 {
		return base, nil
	}
	cell, err := r.m.Alloc(value.TagNativeFnTable, planEntries*methodPlanEntrySize)
	if err != nil {
		return 0, err
	}
	r.m.Pin(cell)
	clear(r.m.Body(cell))
	r.m.WriteUint32(at, uint32(cell+mem.CellHeaderSize))
	return cell + mem.CellHeaderSize, nil
}

// noteMethodPlan records that the shaped instance obj, of a megamorphic site's class cls, found
// the class function fn for the name with property key name.
func (r *Runtime) noteMethodPlan(obj, cls Value, name uint32, fn Value) {
	ref := uint32(obj.Payload)
	shape := r.heap.Shape(ref)
	version := r.typeVersion(mem.Ref(cls.Payload))
	if shape == 0 || version == 0 || obj.Kind != model.KObj || fn.Kind != value.KindFunction || r.m.ReadUint64(mem.HdrPyBuiltinKernels) == 0 {
		return
	}
	base, err := r.methodPlanBase()
	if err != nil {
		return
	}
	key := uint64(shape)<<32 | cls.Payload
	h := (key + uint64(name)) * jitcore.PyPlanHash
	e := base + mem.Ref(h>>(64-jitcore.PyPlanBits))*methodPlanEntrySize
	r.m.WriteUint64(e+methodPlanKeyOff, key)
	r.m.WriteUint32(e+methodPlanNameOff, name)
	r.m.WriteUint32(e+methodPlanVerOff, version)
	r.m.WriteUint64(e+methodPlanValueOff, fn.Kind)
	r.m.WriteUint64(e+methodPlanValueOff+8, fn.Payload)
}
