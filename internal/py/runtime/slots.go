package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Slots: each name in a class's __slots__ becomes a member descriptor in its namespace, as
// type.__new__ makes it, naming a slot index. An instance keeps its slot values in a holey elements
// cell under a private entry, apart from its attributes, so replacing its __dict__ leaves them. A
// class's slots follow the most its bases carry, so two slots of one instance never share an index.

const (
	pkSlots     = "\x00PySlots"
	pkSlotCount = "\x00PySlotCount"
)

// mangle is name as written inside class cls: __x becomes _cls__x.
func mangle(cls, name string) string {
	if !strings.HasPrefix(name, "__") || strings.HasSuffix(name, "__") || strings.Contains(name, ".") {
		return name
	}
	cls = strings.TrimLeft(cls, "_")
	if cls == "" {
		return name
	}
	return "_" + cls + name
}

// slotCount is how many slots an instance of c carries: the most any class in its MRO declares.
func (r *Runtime) slotCount(c Value) int {
	n := 0
	var buf [8]Value
	for _, m := range r.linearizationBuf(buf[:], c) {
		if m.Kind != model.KClass {
			continue
		}
		if cell, off, ok := r.privateEntry(mem.Ref(m.Payload), pkSlotCount); ok {
			n = max(n, int(r.heap.EntryRaw(cell, off).Payload))
		}
	}
	return n
}

// makeSlots adds the member descriptors of the new class cls (its MRO after itself is mro).
func (r *Runtime) makeSlots(cls Value, mro, bs []Value) error {
	ref := mem.Ref(cls.Payload)
	slots, ok := r.dictGetStr(ref, "__slots__")
	if !ok {
		return nil
	}
	names := []Value{slots}
	if r.unwrap(slots).Kind != value.KindString {
		var err error
		if names, err = r.items(slots); err != nil {
			return err
		}
	}
	if len(names) > 0 {
		base, err := r.bestBase(bs)
		if err != nil {
			return err
		}
		if r.layoutOf(base).item != 0 {
			return raise("TypeError", "nonempty __slots__ not supported for subtype of '%s'", r.tpName(base))
		}
	}
	base := 0
	for _, m := range mro {
		base = max(base, r.slotCount(m))
	}
	cname := r.clsName(ref)
	n := 0
	seen := map[string]bool{}
	for _, nv := range names {
		s, ok := r.strValue(nv)
		if !ok {
			return raise("TypeError", "__slots__ items must be strings, not '%s'", r.typeName(nv))
		}
		if !isIdentifier(s) {
			return raise("TypeError", "__slots__ must be identifiers")
		}
		if s == "__dict__" || s == "__weakref__" {
			continue
		}
		ms := mangle(cname, s)
		if seen[ms] {
			continue
		}
		seen[ms] = true
		if _, ok := r.dictGetStr(ref, ms); ok {
			return raise("ValueError", "'%s' in __slots__ conflicts with class variable", s)
		}
		name, err := r.newStr(ms)
		if err != nil {
			return err
		}
		d, err := r.newDesc(descMember, name, cls, rawInt(int64(base+n)))
		if err != nil {
			return err
		}
		if err := r.dictSetStr(ref, ms, d); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return nil
	}
	k, err := r.internKey(pkSlotCount)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, rawInt(int64(base+n)), value.PropPrivate|value.PropWritable)
}

func (r *Runtime) isMember(v Value) bool { return v.Kind == model.KDesc && r.descKind(v) == descMember }

func (r *Runtime) memberName(d Value) string { return r.m.ReadString(mem.Ref(r.descFn(d, 0).Payload)) }

// memberCheck rejects an object the member descriptor d does not apply to.
func (r *Runtime) memberCheck(d, obj Value) error {
	// descr_check's PyObject_TypeCheck: obj's own type, not isinstance, which an ABC's register
	// answers for a class without the slot (whose slot values have no room for it).
	owner := r.descFn(d, 1)
	if !r.isSubclass(r.classOf(obj), owner) || obj.Kind != model.KObj && obj.Kind != model.KExc {
		return raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", r.memberName(d), r.className(owner), r.typeName(obj))
	}
	return nil
}

// slotsCell is obj's slot values, made (sized for its class) when make is set.
func (r *Runtime) slotsCell(obj Value, make bool) (mem.Ref, error) {
	ref := mem.Ref(obj.Payload)
	cell, off, ok := r.privateEntry(ref, pkSlots)
	var old mem.Ref
	if ok {
		old = mem.Ref(r.heap.EntryRaw(cell, off).Payload)
	}
	if !make {
		return old, nil
	}
	n := r.slotCount(r.classOf(obj))
	if ok && r.tupleLen(old) >= n {
		return old, nil
	}
	// A new cell, or a longer one after __class__ moved the instance to a class with more slots.
	e, err := r.heap.NewElements(uint32(n), uint32(n), value.ElemFmtHoley)
	if err != nil {
		return 0, err
	}
	for i := range n {
		v := value.Hole
		if ok && i < r.tupleLen(old) {
			v = r.elemAt(old, i)
		}
		r.setElem(mem.Ref(e), i, v)
	}
	ev := Value{Kind: model.KTuple, Payload: uint64(e)}
	if ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, ev)
		return mem.Ref(e), nil
	}
	k, err := r.internKey(pkSlots)
	if err != nil {
		return 0, err
	}
	return mem.Ref(e), r.heap.AppendProp(uint32(ref), k, ev, value.PropPrivate|value.PropWritable)
}

func (r *Runtime) memberGet(d, obj Value) (Value, error) {
	if err := r.memberCheck(d, obj); err != nil {
		return Value{}, err
	}
	if i := int64(r.descFn(d, 2).Payload); i < 0 {
		// A struct sequence's field: an item of its tuple (structseq.go).
		return r.tupleAt(mem.Ref(r.instBase(mem.Ref(obj.Payload)).Payload), int(-1-i)), nil
	}
	e, err := r.slotsCell(obj, false)
	if i := int(r.descFn(d, 2).Payload); err == nil && e != 0 && i < r.tupleLen(e) {
		if v := r.elemAt(e, i); !v.IsMissing() {
			return v, nil
		}
	}
	return Value{}, raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), r.memberName(d))
}

func (r *Runtime) memberSet(d, obj, v Value) error {
	if err := r.memberCheck(d, obj); err != nil {
		return err
	}
	if int64(r.descFn(d, 2).Payload) < 0 {
		return raise("AttributeError", "readonly attribute")
	}
	e, err := r.slotsCell(obj, true)
	if err != nil {
		return err
	}
	r.setElem(e, int(r.descFn(d, 2).Payload), v)
	return nil
}

func (r *Runtime) memberDelete(d, obj Value) error {
	if err := r.memberCheck(d, obj); err != nil {
		return err
	}
	if int64(r.descFn(d, 2).Payload) < 0 {
		return raise("AttributeError", "readonly attribute")
	}
	e, err := r.slotsCell(obj, false)
	if err != nil {
		return err
	}
	i := int(r.descFn(d, 2).Payload)
	if e == 0 || i >= r.tupleLen(e) || r.elemAt(e, i).IsMissing() {
		return raise("AttributeError", "%s", r.memberName(d))
	}
	r.setElem(e, i, value.Hole)
	return nil
}

// isDataDesc reports a builtin data descriptor: a property or a member.
func (r *Runtime) isDataDesc(v Value) bool {
	return v.Kind == model.KDesc && (r.descKind(v) == descProperty || r.descKind(v) == descMember || r.isNativeAttr(v))
}

// dataDescGet is a builtin data descriptor read through obj.
func (r *Runtime) dataDescGet(d, obj Value, name string) (Value, error) {
	if r.descKind(d) == descMember {
		return r.memberGet(d, obj)
	}
	if r.isNativeAttr(d) {
		return r.nativeAttrGet(d, obj)
	}
	return r.propertyGet(d, obj, name)
}

// propMissing is property_descr_set's error for a missing setter or deleter, naming the property
// when __set_name__ gave it one.
func (r *Runtime) propMissing(d, obj Value, what string) error {
	if n := r.field(mem.Ref(d.Payload), descNameF); n.Kind == value.KindString {
		return raise("AttributeError", "property '%s' of '%s' object has no %s", r.m.ReadString(mem.Ref(n.Payload)), r.typeName(obj), what)
	}
	return raise("AttributeError", "property of '%s' object has no %s", r.typeName(obj), what)
}

func descMethods() {
	get := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__get__", args[1:], 1, 2); err != nil {
			return Value{}, err
		}
		d, obj, typ := r.unwrap(args[0]), args[1], None
		if len(args) == 3 {
			typ = args[2]
		}
		if obj.Kind == model.KNone && typ.Kind == model.KNone {
			return Value{}, raise("TypeError", "__get__(None, None) is invalid")
		}
		switch r.descKind(d) {
		case descStatic:
			return r.descFn(d, 0), nil
		case descClass:
			if typ.Kind == model.KNone {
				typ = r.classOf(obj)
			}
			return r.newMethod(model.KMeth, r.descFn(d, 0), typ)
		}
		if obj.Kind == model.KNone {
			return args[0], nil
		}
		return r.dataDescGet(d, obj, "")
	}
	set := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__set__", args[1:], 2, 2); err != nil {
			return Value{}, err
		}
		d, obj := r.unwrap(args[0]), args[1]
		if r.descKind(d) == descMember {
			return None, r.memberSet(d, obj, args[2])
		}
		if r.isNativeAttr(d) {
			return None, r.nativeAttrSet(d, obj, args[2], false)
		}
		fset := r.descFn(d, 1)
		if fset.Kind == model.KNone {
			return Value{}, r.propMissing(d, obj, "setter")
		}
		_, err := r.call(fset, []Value{obj, args[2]})
		return None, err
	}
	del := func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__delete__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		d, obj := r.unwrap(args[0]), args[1]
		if r.descKind(d) == descMember {
			return None, r.memberDelete(d, obj)
		}
		if r.isNativeAttr(d) {
			return None, r.nativeAttrSet(d, obj, None, true)
		}
		fdel := r.descFn(d, 2)
		if fdel.Kind == model.KNone {
			return Value{}, r.propMissing(d, obj, "deleter")
		}
		_, err := r.call(fdel, []Value{obj})
		return None, err
	}
	def("__get__", model.KDesc, get)
	def("__set__", model.KDesc, set)
	def("__delete__", model.KDesc, del)
	// A property subclass's class finds these through property's own dict, and __get__(None, cls)
	// gives the subclass's instance rather than the property it carries.
	defType(tyProperty, "__get__", get)
	defType(tyProperty, "__set__", set)
	defType(tyProperty, "__delete__", del)
}
