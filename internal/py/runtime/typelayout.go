package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A class's instance layout is type_new's (Objects/typeobject.c, docs/56 §7.89): its best base is the
// base whose solid base (the nearest class up tp_base whose basic or item size differs) is the most
// derived; it adds a __dict__ when that base has none, and a weak-reference list when that base has
// none and no item size, unless __slots__ leaves them out; and a class that adds one gets the
// __dict__ or __weakref__ getset in its namespace. Builtin types' layouts are CPython's own
// (cpythonLayouts); a class's is kept under a private entry.

// typeLayout is a builtin type's: does a subclass inherit a __dict__ or a weak-reference list, its
// tp_basicsize and tp_itemsize, and its solid base's name.
type typeLayout struct {
	dict, weak  bool
	basic, item int
	solid       string
}

// classLayout is typeLayout with the solid base as a class or type.
type classLayout struct {
	dict, weak  bool
	basic, item int
	solid       Value
}

const pkLayoutInfo = "\x00PyLayoutInfo"

// layoutOf is c's layout. A native class, which keeps none (a C type), has its own state, so it is
// its own solid base; its __dict__ and weak references are what its __slots__ and marks say
// (slotNames).
func (r *Runtime) layoutOf(c Value) classLayout {
	if c.Kind == model.KType {
		l, ok := cpythonLayouts[types[c.Payload].name]
		if !ok {
			l = cpythonLayouts["object"]
		}
		return classLayout{dict: l.dict, weak: l.weak, basic: l.basic, item: l.item, solid: typeValue(typeIDs[l.solid])}
	}
	if cell, off, ok := r.privateEntry(mem.Ref(c.Payload), pkLayoutInfo); ok {
		t := mem.Ref(r.heap.EntryRaw(cell, off).Payload)
		return classLayout{dict: r.tupleAt(t, 0).Payload != 0, weak: r.tupleAt(t, 1).Payload != 0, basic: int(r.tupleAt(t, 2).Payload),
			item: int(r.tupleAt(t, 3).Payload), solid: r.tupleAt(t, 4)}
	}
	allowed, slotted := r.slotNames(c)
	l := classLayout{dict: !slotted || allowed["__dict__"], weak: !slotted || allowed["__weakref__"], solid: c}
	if m, ok := r.nativeModules[c]; ok && cBaseSized[m+"."+r.className(c)] {
		// A C type whose instances are object's size: object is its solid base.
		ol := r.layoutOf(typeValue(tyObject))
		l.solid, l.basic, l.item = ol.solid, ol.basic, ol.item
	}
	return l
}

// cBaseSized are the C types of modules whose instances are object's size (tp_basicsize), so
// object is their solid base.
var cBaseSized = map[string]bool{"typing.Generic": true}

// typeNewLayout gives the new class cls (bases bs, namespace ns) its layout and getsets, raising
// type_new's errors: two bases whose solid bases are unrelated, or a __dict__ or __weakref__ slot
// the class already has.
func (r *Runtime) typeNewLayout(cls Value, bs []Value, ns mem.Ref) error {
	if r.makingNative {
		return nil // a C type's layout is what its module marks (layoutOf)
	}
	base, err := r.bestBase(bs)
	if err != nil {
		return err
	}
	bl := r.layoutOf(base)
	mayDict, mayWeak := !bl.dict, !bl.weak && bl.item == 0
	addDict, addWeak, nslots := mayDict, mayWeak, 0
	if slots, ok := r.dictGetStr(ns, "__slots__"); ok {
		addDict, addWeak = false, false
		names := []Value{slots}
		if r.unwrap(slots).Kind != value.KindString {
			names, _ = r.items(slots)
		}
		seen := map[string]bool{}
		for _, nv := range names {
			s, ok := r.strValue(nv)
			if !ok {
				continue
			}
			switch s {
			case "__dict__":
				if !mayDict || addDict {
					return raise("TypeError", "__dict__ slot disallowed: we already got one")
				}
				addDict = true
			case "__weakref__":
				if !mayWeak || addWeak {
					return raise("TypeError", "__weakref__ slot disallowed: we already got one")
				}
				addWeak = true
			default:
				if ms := mangle(r.className(cls), s); !seen[ms] {
					seen[ms] = true
					nslots++
				}
			}
		}
		// type_new_slots_bases: another base with a __dict__ or weak references gives them.
		if len(bs) > 1 {
			for _, b := range bs {
				if b == base {
					continue
				}
				l := r.layoutOf(b)
				addDict = addDict || mayDict && l.dict
				addWeak = addWeak || mayWeak && l.weak
			}
		}
	}
	l := classLayout{dict: bl.dict || addDict, weak: bl.weak || addWeak, basic: bl.basic + 8*nslots, item: bl.item, solid: bl.solid}
	if sl := r.layoutOf(bl.solid); l.basic != sl.basic || l.item != sl.item {
		l.solid = cls
	}
	t, err := r.newTuple([]Value{Bool(l.dict), Bool(l.weak), Int(int64(l.basic)), Int(int64(l.item)), l.solid})
	if err != nil {
		return err
	}
	k, err := r.internKey(pkLayoutInfo)
	if err != nil {
		return err
	}
	if err := r.heap.AppendProp(uint32(cls.Payload), k, t, value.PropPrivate); err != nil {
		return err
	}
	var attrs []nativeAttr
	if addDict {
		attrs = append(attrs, nativeAttr{name: "__dict__", get: subtypeDictGet, set: subtypeDictSet})
	}
	if addWeak {
		attrs = append(attrs, nativeAttr{name: "__weakref__", get: subtypeWeakrefGet, set: -1})
	}
	for _, a := range attrs {
		if _, ok := r.dictGetStr(ns, a.name); ok {
			continue
		}
		if err := r.addNativeAttrs(cls, []nativeAttr{a}); err != nil {
			return err
		}
		d, _ := r.dictGetStr(ns, a.name)
		doc, err := r.newStr(map[string]string{"__dict__": "dictionary for instance variables", "__weakref__": "list of weak references to the object"}[a.name])
		if err != nil {
			return err
		}
		r.setField(mem.Ref(d.Payload), descDocF, doc)
	}
	return nil
}

// bestBase is best_base: the base whose solid base the others' solid bases are bases of; object for
// none.
func (r *Runtime) bestBase(bs []Value) (Value, error) {
	var base, winner Value
	for _, b := range bs {
		cand := r.layoutOf(b).solid
		switch {
		case winner.Kind == 0:
			winner, base = cand, b
		case r.isSubclass(winner, cand):
		case r.isSubclass(cand, winner):
			winner, base = cand, b
		default:
			return Value{}, raise("TypeError", "multiple bases have instance lay-out conflict")
		}
	}
	if base.Kind == 0 {
		// A class's bases leave out object, which is then its best base, as type_new's (object,).
		return typeValue(tyObject), nil
	}
	return base, nil
}

// The subtype getsets' builtins: subtype_dict, subtype_setdict and subtype_getweakref.
var subtypeDictGet, subtypeDictSet, subtypeWeakrefGet int

func lazyInit109() {
	subtypeDictGet = len(builtins)
	builtins = append(builtins, builtin{name: "__dict__", fn: func(r *Runtime, args []Value) (Value, error) {
		// A class's is its builtin base's, type's own getset, as subtype_dict reads it: a metaclass's
		// mixin finds this one first.
		if args[0].Kind == model.KClass {
			v, _, err := r.classGetSet(args[0], "__dict__")
			return v, err
		}
		return r.getAttr(args[0], "__dict__")
	}})
	subtypeDictSet = len(builtins)
	builtins = append(builtins, builtin{name: "__dict__", fn: func(r *Runtime, args []Value) (Value, error) {
		if args[1].Kind == model.KUnbound {
			// Deleting it is allowed: the instance starts a new, empty dict.
			fresh, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			return None, r.setInstDict(args[0], fresh, fresh)
		}
		d := r.unwrap(args[1])
		if d.Kind != model.KDict {
			return Value{}, raise("TypeError", "__dict__ must be set to a dictionary, not a '%s'", r.typeName(args[1]))
		}
		return None, r.setInstDict(args[0], args[1], d)
	}})
	nullableSetters[subtypeDictSet] = true
	subtypeWeakrefGet = len(builtins)
	builtins = append(builtins, builtin{name: "__weakref__", fn: func(r *Runtime, args []Value) (Value, error) {
		if refs := r.weakRefsTo(args[0]); len(refs) > 0 {
			return refs[0], nil
		}
		return None, nil
	}})
}

// Type flags (Include/object.h) a class's __flags__ is made of.
const (
	tpManagedWeakref = 1 << 3
	tpManagedDict    = 1 << 4
	tpSequence       = 1 << 5
	tpMapping        = 1 << 6
	tpImmutable      = 1 << 8
	tpHeapType       = 1 << 9
	tpBaseType       = 1 << 10
	tpVectorcall     = 1 << 11
	tpReady          = 1 << 12
	tpHaveGC         = 1 << 14
	tpAbstract       = 1 << 20
	tpMatchSelf      = 1 << 22
	tpItemsAtEnd     = 1 << 23
	// tpInherited are the flags a class takes from its base: the fast subclass bits and the ones
	// inherit_special and type_ready copy.
	tpInherited = 0xff000000 | tpMatchSelf | tpItemsAtEnd | tpSequence | tpMapping | tpVectorcall
)

// typeFlags is type c's __flags__: a builtin type's CPython value; a class's as type_new makes them,
// a heap type's bits, its base's inherited ones, a managed __dict__ and weak-reference list when its
// layout adds them over the builtin base, and Py_TPFLAGS_IS_ABSTRACT while it has abstract methods.
func (r *Runtime) typeFlags(c Value) uint64 {
	if c.Kind == model.KType {
		if f, ok := cpythonTypeFlags[types[c.Payload].name]; ok {
			return f
		}
		return tpImmutable | tpReady | tpHaveGC
	}
	ref := mem.Ref(c.Payload)
	_, _, native := r.privateEntry(ref, pkNative)
	if f, ok := r.cTypeFlags(c); ok {
		return f
	}
	base := typeValue(r.clsBase(ref))
	// The inherited bits come from tp_base, the best base.
	from := base
	if bb, err := r.bestBase(r.tupleItems(r.clsField(ref, clsBases))); err == nil && bb.Kind != 0 {
		from = bb
	}
	f := uint64(tpHeapType|tpBaseType|tpReady|tpHaveGC) | r.typeFlags(from)&tpInherited
	if native {
		f |= tpImmutable
	}
	l, bl := r.layoutOf(c), r.layoutOf(base)
	if l.dict && !bl.dict {
		f |= tpManagedDict
	}
	if l.weak && !bl.weak && bl.item == 0 {
		f |= tpManagedWeakref
	}
	if cell, off, ok := r.privateEntry(ref, pkAbstract); ok && r.heap.EntryRaw(cell, off) == Bool(true) {
		f |= tpAbstract
	}
	f = f&^collectionFlags | r.collectionFlag(c)
	return f
}

// cTypeFlags is a module's C type's flags, CPython's own.
func (r *Runtime) cTypeFlags(c Value) (uint64, bool) {
	ref := mem.Ref(c.Payload)
	if _, _, native := r.privateEntry(ref, pkNative); !native {
		return 0, false
	}
	mod, ok := r.nativeModules[c]
	if !ok {
		m, found := r.dictGetStr(r.clsDict(ref), "__module__")
		if !found || m.Kind != value.KindString {
			return 0, false
		}
		mod = r.m.ReadString(mem.Ref(m.Payload))
	}
	f, ok := cpythonCTypeFlags[mod+"."+r.m.ReadString(mem.Ref(r.clsField(ref, clsQual).Payload))]
	return f, ok
}

// collectionFlag is a class's Py_TPFLAGS_SEQUENCE or Py_TPFLAGS_MAPPING: _abc's, else the first its
// MRO has (type_ready_inherit's inherit_patma_flags).
func (r *Runtime) collectionFlag(c Value) uint64 {
	if c.Kind == model.KType {
		return r.typeFlags(c) & collectionFlags
	}
	if cell, off, ok := r.privateEntry(mem.Ref(c.Payload), pkCollection); ok {
		return uint64(r.heap.EntryRaw(cell, off).Payload)
	}
	if f, ok := r.cTypeFlags(c); ok {
		return f & collectionFlags
	}
	for _, b := range r.linearization(c)[1:] {
		if f := r.collectionFlag(b); f != 0 {
			return f
		}
	}
	return 0
}

func init() { lazyInits = append(lazyInits, lazyInit109) }
