package runtime

import (
	"slices"
	"strings"
	"sync"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Classes, instances and special methods are docs/56 §7.4. A class is an object cell (§7.44 step
// 6b) whose namespace is its property entries; private leading entries, at fixed offsets, hold its
// metaclass (§7.17), instance layout, name, qualname, bases, MRO (a tuple from the class itself
// down to object, builtin types included), version tag (typeVersion) and construct plan
// (ctorcache.go noteCtorPlan), an uncounted int.

const (
	clsMeta = iota
	clsLayout
	clsNameF
	clsQual
	clsBases
	clsMROF
	clsVersion
	clsPlan
	clsFields
)

var clsFieldNames = [clsFields]string{"\x00PyMeta", "\x00PyLayout", "\x00PyName", "\x00PyQual", "\x00PyBases", "\x00PyMRO", "\x00PyVersion", "\x00PyPlan"}

// leadOff is the body offset of the value of an object's leading entry f, which sits in the direct
// block at a fixed position.
func leadOff(f int) int { return value.ObjEntriesOff + f*value.PropEntrySize + value.PropValueOff }

func (r *Runtime) clsField(ref mem.Ref, f int) Value {
	return r.heap.ReadCellValue(uint32(ref), leadOff(f))
}
func (r *Runtime) setClsField(ref mem.Ref, f int, v Value) {
	r.classChanged(ref)
	r.heap.WriteCellValue(uint32(ref), leadOff(f), v)
}

func (r *Runtime) clsName(ref mem.Ref) string {
	return r.nameString(mem.Ref(r.clsField(ref, clsNameF).Payload))
}
func (r *Runtime) clsMRO(ref mem.Ref) mem.Ref { return mem.Ref(r.clsField(ref, clsMROF).Payload) }

// clsDict is a class's namespace as a mapping: the class cell itself, whose storage dictEntries
// resolves.
func (r *Runtime) clsDict(ref mem.Ref) mem.Ref { return ref }
func (r *Runtime) clsBase(ref mem.Ref) int     { return int(r.clsField(ref, clsLayout).Payload) }

// linearization is a class's MRO: a builtin type's chain of bases, or a class's stored tuple.
func (r *Runtime) linearization(c Value) []Value { return r.linearizationBuf(nil, c) }

// linearizationBuf is linearization written into buf's storage, which a caller that does not keep the
// result gives a stack array: a lookup walks an MRO without a slice made for it.
func (r *Runtime) linearizationBuf(buf []Value, c Value) []Value {
	if c.Kind == model.KType {
		out := buf[:0]
		for id := int(c.Payload); id >= 0; id = types[id].base {
			out = append(out, typeValue(id))
			if types[id].name == "ExceptionGroup" {
				// Its second base, before Exception, as CPython's MRO has it.
				out = append(out, typeValue(typeIDs["BaseExceptionGroup"]))
			}
		}
		return out
	}
	mro := r.clsMRO(mem.Ref(c.Payload))
	out := buf[:0]
	for i, n := 0, r.tupleLen(mro); i < n; i++ {
		out = append(out, r.tupleAt(mro, i))
	}
	return out
}

// c3 merges linearizations as C3 does, false when no consistent order exists.
func c3(seqs [][]Value) ([]Value, bool) {
	var out []Value
	for {
		live := seqs[:0]
		for _, s := range seqs {
			if len(s) > 0 {
				live = append(live, s)
			}
		}
		if len(live) == 0 {
			return out, true
		}
		var next Value
		found := false
		for _, s := range live {
			head, inTail := s[0], false
			for _, t := range live {
				for _, x := range t[1:] {
					if x == head {
						inTail = true
					}
				}
			}
			if !inTail {
				next, found = head, true
				break
			}
		}
		if !found {
			return nil, false
		}
		out = append(out, next)
		for i := range live {
			if live[i][0] == next {
				live[i] = live[i][1:]
			}
		}
		seqs = live
	}
}

// makeClass is the class statement's last step: the class from its name, bases and namespace.
func (r *Runtime) makeClass(name, bases, ns Value) (Value, error) {
	bs := []Value{typeValue(tyObject)}
	if n := r.tupleLen(mem.Ref(bases.Payload)); n > 0 {
		bs = make([]Value, n)
		for i := range bs {
			bs[i] = r.tupleAt(mem.Ref(bases.Payload), i)
		}
	} else {
		// No bases are object's, as type_new makes them: __bases__ is (object,).
		var err error
		if bases, err = r.newTuple(bs); err != nil {
			return Value{}, err
		}
	}
	var seqs [][]Value
	for _, b := range bs {
		switch {
		case b.Kind == model.KClass && r.finalClasses[b] != "":
			return Value{}, raise("TypeError", "type '%s' is not an acceptable base type", r.finalClasses[b])
		case b.Kind == model.KClass:
		case b.Kind == model.KType && (b.Payload == tyObject || b.Payload == tyType || b.Payload == tyModule || isExcType(int(b.Payload)) || valueBases[int(b.Payload)]):
		case b.Kind == model.KType && cpythonTypeDicts[types[b.Payload].name] != nil && !cpythonBaseTypes[types[b.Payload].name]:
			return Value{}, raise("TypeError", "type '%s' is not an acceptable base type", typeTpName(int(b.Payload)))
		case b.Kind == model.KType:
			return Value{}, raise("TypeError", "subclassing '%s' is not supported", types[b.Payload].name)
		default:
			return Value{}, raise("TypeError", "bases must be types")
		}
		seqs = append(seqs, r.linearization(b))
	}
	seqs = append(seqs, append([]Value(nil), bs...))
	merged, ok := c3(seqs)
	if !ok {
		names := make([]string, len(bs))
		for i, b := range bs {
			names[i] = r.className(b)
		}
		return Value{}, raise("TypeError", "Cannot create a consistent method resolution order (MRO) for bases %s", strings.Join(names, ", "))
	}
	// The instance layout: object, an exception, or one builtin value type; two different ones
	// cannot share an instance.
	base := tyObject
	for _, m := range merged {
		if m.Kind != model.KType || m.Payload == tyObject {
			continue
		}
		id := int(m.Payload)
		layout := id
		if isExcType(id) {
			layout = tyBaseException
		}
		cur := base
		if isExcType(cur) {
			cur = tyBaseException
		}
		switch {
		case base == tyObject:
			base = id
		case layout != cur && !isSubtype(base, id):
			return Value{}, raise("TypeError", "multiple bases have instance lay-out conflict")
		}
	}
	// The class, its namespace a copy of the class body's, as type.__new__ makes it.
	obj, err := r.heap.NewObject(value.ObjBodySize, 0)
	if err != nil {
		return Value{}, err
	}
	cls := Value{Kind: model.KClass, Payload: uint64(obj)}
	r.hold(cls)
	ref := mem.Ref(obj)
	// The cell may be a dead class's: a cache entry naming that class must not match this one.
	r.classChanged(0)
	mro, err := r.newTuple(append([]Value{cls}, merged...))
	if err != nil {
		return Value{}, err
	}
	for f, v := range [clsFields]Value{{}, Int(int64(base)), name, name, bases, mro, Int(0), Int(0)} {
		k, err := r.internKey(clsFieldNames[f])
		if err != nil {
			return Value{}, err
		}
		if err := r.heap.AppendProp(obj, k, v, value.PropPrivate|value.PropWritable); err != nil {
			return Value{}, err
		}
	}
	if err := r.update(ref, ns); err != nil {
		return Value{}, err
	}
	nsRef := ref
	// __new__ is a staticmethod, and __init_subclass__ and __class_getitem__ classmethods, without
	// saying so, as type.__new__ makes them.
	if fn, ok := r.dictGetStr(nsRef, "__new__"); ok && fn.Kind == value.KindFunction {
		sm, err := r.newDesc(descStatic, fn, None, None)
		if err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(nsRef, "__new__", sm); err != nil {
			return Value{}, err
		}
	}
	for _, name := range []string{"__init_subclass__", "__class_getitem__"} {
		if fn, ok := r.dictGetStr(nsRef, name); ok && fn.Kind == value.KindFunction {
			cm, err := r.newDesc(descClass, fn, None, None)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSetStr(nsRef, name, cm); err != nil {
				return Value{}, err
			}
		}
	}
	if _, hasEq := r.dictGetStr(nsRef, "__eq__"); hasEq {
		if _, hasHash := r.dictGetStr(nsRef, "__hash__"); !hasHash {
			if err := r.dictSetStr(nsRef, "__hash__", None); err != nil {
				return Value{}, err
			}
		}
	}
	if err := r.makeSlots(cls, merged, bs); err != nil {
		return Value{}, err
	}
	if err := r.typeNewLayout(cls, bs, nsRef); err != nil {
		return Value{}, err
	}
	// __qualname__ leaves the namespace for its own slot, as type.__new__ takes it.
	if q, ok := r.dictGetStr(nsRef, "__qualname__"); ok {
		if r.unwrap(q).Kind != value.KindString {
			return Value{}, raise("TypeError", "type __qualname__ must be a str, not %s", r.typeName(q))
		}
		k, err := r.newStr("__qualname__")
		if err != nil {
			return Value{}, err
		}
		if _, err := r.dictDelete(nsRef, k); err != nil {
			return Value{}, err
		}
		r.setClsField(ref, clsQual, r.unwrap(q))
	}
	// The class body's implicit __class__ cell, which its methods' super() reads, now holds the class.
	if cell, ok := r.dictGetStr(nsRef, "__classcell__"); ok && cell.Kind == value.KindBox {
		r.boxSet(uint32(cell.Payload), cls)
		k, err := r.newStr("__classcell__")
		if err != nil {
			return Value{}, err
		}
		if _, err := r.dictDelete(nsRef, k); err != nil {
			return Value{}, err
		}
	}
	for _, b := range bs {
		if err := r.addSubclass(b, cls); err != nil {
			return Value{}, err
		}
	}
	return cls, nil
}

func (r *Runtime) className(c Value) string {
	if c.Kind == model.KClass {
		return r.clsName(mem.Ref(c.Payload))
	}
	return types[c.Payload].name
}

// lookup finds name along a class's MRO, builtin types' methods included. A class's answer is kept in
// the method cache under its version tag (typeVersion), which no class of the MRO changing keeps.
func (r *Runtime) lookup(cls Value, name string) (Value, bool) {
	if cls.Kind == model.KType {
		return r.lookupFrom(r.builtinMRO(int(cls.Payload)), name)
	}
	var buf [8]Value
	if cls.Kind != model.KClass {
		return r.lookupFrom(r.linearizationBuf(buf[:], cls), name)
	}
	version := r.assignVersion(cls)
	if version == 0 {
		return r.lookupFrom(r.linearizationBuf(buf[:], cls), name)
	}
	if r.mcache == nil {
		r.mcache = new([mcacheSize]mcacheEntry)
	}
	e := &r.mcache[mcacheIndex(version, name)]
	if e.version == version && e.name == name {
		return e.v, e.ok
	}
	v, ok := r.lookupFrom(r.linearizationBuf(buf[:], cls), name)
	*e = mcacheEntry{version: version, ok: ok, name: name, v: v}
	return v, ok
}

// builtinMROs is each builtin type's linearization, made at the first lookup: they never change, and
// lookup reads one for every method of a builtin type's value.
var (
	builtinMROsOnce sync.Once
	builtinMROs     [][]Value
)

// builtinMRO is builtin type id's linearization, shared: its callers only read it.
func (r *Runtime) builtinMRO(id int) []Value {
	builtinMROsOnce.Do(func() {
		builtinMROs = make([][]Value, len(types))
		for i := range types {
			builtinMROs[i] = r.linearization(typeValue(i))
		}
	})
	if id < len(builtinMROs) {
		return builtinMROs[id]
	}
	return r.linearization(typeValue(id))
}

// lookupFrom finds name in the dicts along mro. The name's interned key, which entries are found
// by, is looked up once for the walk; a name never interned is in no entries.
func (r *Runtime) lookupFrom(mro []Value, name string) (Value, bool) {
	var key uint32
	keyed, interned := false, false
	for _, c := range mro {
		if c.Kind == model.KClass {
			d := r.clsDict(mem.Ref(c.Payload))
			if st := r.dictEntries(d); !r.isTable(st) {
				if !keyed {
					key, interned = r.nameKey(name)
					keyed = true
				}
				if !interned {
					continue
				}
				if cell, off, _, found := r.heap.OwnEntry(uint32(st), key, value.PropPrivate); found {
					return r.heap.EntryRaw(cell, off), true
				}
				continue
			}
			if v, ok := r.dictGetStr(d, name); ok {
				return v, true
			}
		} else if id, ok := typeMethods[typeKey{int(c.Payload), name}]; ok {
			return Value{Kind: model.KBuiltin, Payload: uint64(id)}, true
		}
	}
	return Value{}, false
}

// isMethod reports whether a class attribute binds to the instance it is read through: a function,
// or a builtin type's method (a method descriptor), not a builtin function.
func isMethod(v Value) bool {
	if v.Kind == model.KBuiltin {
		if k, ok := builtinEntryKind(v.Payload); ok {
			return k == teMethod || k == teWrapper
		}
		return builtins[v.Payload].owner != 0
	}
	return v.Kind == value.KindFunction
}

// classOf is type(v): a builtin type or a class.
func (r *Runtime) classOf(v Value) Value {
	switch v.Kind {
	case model.KObj, model.KExc:
		return r.instClass(mem.Ref(v.Payload))
	case model.KClass:
		if m := r.metaOf(v); m.Kind == model.KClass {
			return m
		}
	case model.KModule:
		if c := r.moduleClass(v); c.Kind == model.KClass {
			return c
		}
	}
	return typeValue(r.typeOf(v))
}

func (r *Runtime) isSubclass(c, target Value) bool {
	if c.Kind == model.KType {
		// A builtin type's MRO is builtin types.
		return target.Kind == model.KType && isSubtype(int(c.Payload), int(target.Payload))
	}
	if c.Kind == model.KClass {
		mro := r.clsMRO(mem.Ref(c.Payload))
		for i := range r.tupleLen(mro) {
			if r.tupleAt(mro, i) == target {
				return true
			}
		}
		return false
	}
	for _, x := range r.linearization(c) {
		if x == target {
			return true
		}
	}
	return false
}

func isClass(v Value) bool { return v.Kind == model.KType || v.Kind == model.KClass }

// instDict is the attribute mapping of an instance or exception: the object itself, whose storage
// dictEntries resolves.
func (r *Runtime) instDict(v Value, create bool) (mem.Ref, bool, error) {
	return mem.Ref(v.Payload), true, nil
}

func (r *Runtime) newObject(cls Value) (Value, error) { return r.newInstance(cls, None) }

// callClass constructs an instance and runs __init__.
func (r *Runtime) callClass(cls Value, args []Value) (Value, error) {
	return r.callClassKw(cls, args, nil, nil)
}

func (r *Runtime) callClassKw(cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	if ci, ok := r.ctorOf(cls); ok && !ci.metaCall {
		if ci.plain {
			return r.constructPlain(cls, ci, args, kwn, kwv)
		}
		return r.constructInstance(cls, args, kwn, kwv)
	}
	if fn, ok := r.metaSpecial(cls, "__call__"); ok && !r.isTypeMethod(fn, tyType, "__call__") {
		return r.callSpecialKw(fn, cls, args, kwn, kwv)
	}
	return r.constructInstance(cls, args, kwn, kwv)
}

// A bound method (or a super object) is a record of its function (class) and self.
func (r *Runtime) methFunc(v Value) Value { return r.field(mem.Ref(v.Payload), 0) }
func (r *Runtime) methSelf(v Value) Value { return r.field(mem.Ref(v.Payload), 1) }

func (r *Runtime) newMethod(kind uint64, a, b Value) (Value, error) {
	ref, err := r.newRecord(model.RecMethod, a, b)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: kind, Payload: uint64(ref)}), nil
}

// bind is a function read through an instance: a bound method; anything else is itself.
func (r *Runtime) bind(v, self Value) (Value, error) {
	if isMethod(v) {
		return r.newMethod(model.KMeth, v, self)
	}
	return v, nil
}

// userDescriptor reports whether a class attribute is an instance of a class defining __get__ (its
// bound __get__ to call as get(desc, obj, owner)), and whether that class also defines __set__ or
// __delete__, which makes it a data descriptor that outranks the instance dict.
func (r *Runtime) userDescriptor(cv Value) (get Value, data, ok bool) {
	if !isInstance(cv) {
		return Value{}, false, false
	}
	get, ok = r.special(cv, "__get__")
	_, set := r.special(cv, "__set__")
	_, del := r.special(cv, "__delete__")
	return get, set || del, ok
}

// isNew reports whether v is a __new__, which Python makes a staticmethod: never bound.
func (r *Runtime) isNew(name string) bool { return name == "__new__" }

// superLookup finds name for a super object: the attribute, the object to bind it to and the type
// to bind it through. When super's second argument is a class whose own MRO holds the first (in
// __new__ or a classmethod), that class is the type and nothing is the object, as super_getattro
// passes NULL: a function comes back unbound and a classmethod binds the class itself.
func (r *Runtime) superLookup(sup Value, name string) (Value, Value, Value, bool) {
	ref := mem.Ref(sup.Payload)
	after, self := r.field(ref, 0), r.field(ref, 1)
	// In a metaclass's method self is a class whose metaclass's MRO holds after.
	owner, obj := r.classOf(self), self
	var buf [8]Value
	if isClass(self) && slices.Contains(r.linearizationBuf(buf[:], self), after) {
		owner, obj = self, Value{Kind: model.KUnbound, Payload: 0}
	}
	mro := r.linearizationBuf(buf[:], owner)
	for i, c := range mro {
		if c != after {
			continue
		}
		for _, m := range mro[i+1:] {
			if m.Kind == model.KClass {
				if v, ok := r.dictGetStr(r.clsDict(mem.Ref(m.Payload)), name); ok {
					return v, obj, owner, true
				}
				continue
			}
			// A builtin type's dict entry; a value kind's method binds the instance and runs on the
			// value it carries (valueSelf).
			if at, ok := typeResolved[typeKey{int(m.Payload), name}]; ok && at.owner == int(m.Payload) {
				if v, ok, err := r.typeEntryRaw(at.owner, at.entry); ok && err == nil {
					return v, obj, owner, true
				}
			}
			if id, ok := typeMethods[typeKey{int(m.Payload), name}]; ok {
				return Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj, owner, true
			}
		}
		break
	}
	return Value{}, obj, owner, false
}

// isInstance reports whether v is an instance of a user class (an object or an exception subclass).
func isInstance(v Value) bool { return v.Kind == model.KObj || v.Kind == model.KExc }

// special finds a special method on an instance's class, as CPython looks dunders up on the type.
func (r *Runtime) special(v Value, name string) (Value, bool) {
	if v.Kind == model.KModule {
		return r.moduleSpecial(v, name)
	}
	if !isInstance(v) {
		return Value{}, false
	}
	c := r.classOf(v)
	if c.Kind != model.KClass {
		return Value{}, false
	}
	return r.lookup(c, name)
}

// builtinSpecial is a special method of a builtin value, or of the builtin value an instance of a
// subclass carries: a lock's __enter__.
func (r *Runtime) builtinSpecial(v Value, name string) (Value, bool) {
	if b, ok := r.baseOf(v); ok {
		v = b
	}
	id, ok := methods[methodKey{v.Kind, name}]
	return Value{Kind: model.KBuiltin, Payload: uint64(id)}, ok
}

// callSpecial calls a special method found on self's class.
// It binds as CPython's lookup_maybe_method does: a function or method descriptor gets self, a
// static or class method its function, a descriptor what its __get__ returns, and anything else
// (a class, a builtin function) is called as it is: a metaclass's __call__ = dict calls dict().
func (r *Runtime) callSpecial(fn, self Value, args ...Value) (Value, error) {
	return r.callSpecialKw(fn, self, args, nil, nil)
}

// callSpecialKw is callSpecial with keyword arguments.
func (r *Runtime) callSpecialKw(fn, self Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	switch {
	case isMethod(fn):
		var buf [8]Value
		if len(kwn) == 0 {
			return r.call(fn, append(append(buf[:0], self), args...))
		}
		return r.callKw(fn, append([]Value{self}, args...), kwn, kwv)
	case fn.Kind == model.KDesc && r.descKind(fn) == descStatic:
		return r.callKwStaged(r.descFn(fn, 0), args, kwn, kwv)
	case fn.Kind == model.KDesc && r.descKind(fn) == descClass:
		return r.callKw(r.descFn(fn, 0), append([]Value{r.classOf(self)}, args...), kwn, kwv)
	}
	bound, err := r.bindSpecial(fn, self)
	if err != nil {
		return Value{}, err
	}
	r.hold(bound)
	return r.callKwStaged(bound, args, kwn, kwv)
}

// callKwStaged is callKw with pos copied onto the running thread's argument stack: pos does not
// escape, as callKw's does, so callSpecial's variadic arguments stay on its caller's stack.
func (r *Runtime) callKwStaged(callee Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	if len(kwn) == 0 {
		return r.call(callee, pos)
	}
	t := r.cur
	base := len(t.args)
	t.args = append(t.args, pos...)
	v, err := r.callKw(callee, t.args[base:len(t.args):len(t.args)], kwn, kwv)
	t.args = t.args[:base]
	return v, err
}

// bindSpecial is fn, a special method found on self's class, read through self as
// _PyObject_LookupSpecial reads it: what a descriptor's __get__ returns, a function bound to self,
// and anything without a __get__ as it is.
func (r *Runtime) bindSpecial(fn, self Value) (Value, error) {
	switch {
	case isMethod(fn):
		return r.newMethod(model.KMeth, fn, self)
	case fn.Kind == model.KDesc && r.descKind(fn) == descStatic:
		return r.descFn(fn, 0), nil
	case fn.Kind == model.KDesc && r.descKind(fn) == descClass:
		return r.newMethod(model.KMeth, r.descFn(fn, 0), r.classOf(self))
	case r.isDataDesc(fn):
		return r.dataDescGet(fn, self, "")
	}
	if get, _, ok := r.userDescriptor(fn); ok {
		return r.call(get, []Value{fn, self, r.classOf(self)})
	}
	return fn, nil
}

var binDunders = map[bytecode.Op][2]string{
	bytecode.OpPyAdd: {"__add__", "__radd__"}, bytecode.OpPySub: {"__sub__", "__rsub__"},
	bytecode.OpPyMul: {"__mul__", "__rmul__"}, bytecode.OpPyTrueDiv: {"__truediv__", "__rtruediv__"},
	bytecode.OpPyFloorDiv: {"__floordiv__", "__rfloordiv__"}, bytecode.OpPyMod: {"__mod__", "__rmod__"},
	bytecode.OpPyPow: {"__pow__", "__rpow__"}, bytecode.OpPyLShift: {"__lshift__", "__rlshift__"},
	bytecode.OpPyRShift: {"__rshift__", "__rrshift__"}, bytecode.OpPyAnd: {"__and__", "__rand__"},
	bytecode.OpPyOr: {"__or__", "__ror__"}, bytecode.OpPyXor: {"__xor__", "__rxor__"},
	bytecode.OpPyMatMul: {"__matmul__", "__rmatmul__"},
}

var inPlaceDunders = map[bytecode.Op]string{
	bytecode.OpPyInPlaceAdd: "__iadd__", bytecode.OpPyInPlaceMul: "__imul__", bytecode.OpPyInPlaceSub: "__isub__",
	bytecode.OpPyInPlaceOr: "__ior__", bytecode.OpPyInPlaceAnd: "__iand__", bytecode.OpPyInPlaceXor: "__ixor__",
	bytecode.OpPyInPlaceMatMul: "__imatmul__", bytecode.OpPyInPlaceTrueDiv: "__itruediv__",
	bytecode.OpPyInPlaceFloorDiv: "__ifloordiv__", bytecode.OpPyInPlaceMod: "__imod__", bytecode.OpPyInPlacePow: "__ipow__",
	bytecode.OpPyInPlaceLShift: "__ilshift__", bytecode.OpPyInPlaceRShift: "__irshift__",
}

// seqSlots are the builtin methods standing for a C type's sequence slots (sq_concat, sq_repeat
// and their in-place forms): an operator tries them only after both operands' numeric methods.
var seqSlots = map[uint64]bool{}

// markSeqSlots marks native class cls's methods names as sequence slots.
func markSeqSlots(cls string, names ...string) {
	for _, m := range ioMembers[cls] {
		if slices.Contains(names, m.name) {
			seqSlots[uint64(m.id)] = true
		}
	}
}

func isSeqSlot(fn Value) bool { return fn.Kind == model.KBuiltin && seqSlots[fn.Payload] }

// objBinary is a binary operator where an operand is an instance: a.__op__(b), then b.__rop__(a),
// the reflected one first when b's class is a proper subclass of a's that defines it. A sequence
// slot comes last, as PyNumber_Add and PyNumber_Multiply reach sq_concat and sq_repeat.
func (r *Runtime) objBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	names, ok := binDunders[op]
	if !ok {
		return Value{}, false, nil
	}
	fwd, hasFwd := r.special(a, names[0])
	rev, hasRev := r.special(b, names[1])
	fwdSeq, revSeq := hasFwd && isSeqSlot(fwd), hasRev && isSeqSlot(rev)
	if v, ok, err := r.objNumeric(a, b, fwd, hasFwd && !fwdSeq, rev, hasRev && !revSeq, names[1]); ok {
		return v, ok, err
	}
	// The left operand's sequence slot first, then the right's (PyNumber_Multiply).
	switch {
	case fwdSeq && (op == bytecode.OpPyAdd || op == bytecode.OpPyMul):
		return r.seqSlotCall(op, fwd, a, b)
	case op != bytecode.OpPyMul:
	case isBuiltinSeq(a):
		return r.builtinRepeat(a, b)
	case revSeq:
		return r.seqSlotCall(op, rev, b, a)
	case isBuiltinSeq(b):
		return r.builtinRepeat(b, a)
	}
	return Value{}, false, nil
}

// builtinRepeat is a builtin sequence's sq_repeat with an instance count.
func (r *Runtime) builtinRepeat(seq, count Value) (Value, bool, error) {
	if !r.indexable(count) {
		return Value{}, true, raise("TypeError", "can't multiply sequence by non-int of type '%s'", r.typeName(count))
	}
	n, err := r.repeatCount(count)
	if err != nil {
		return Value{}, true, err
	}
	v, err := r.binary(bytecode.OpPyMul, seq, Int(int64(n)))
	return v, true, err
}

// seqSlotCall is sequence slot fn of seq with operand other; a repeat needs an index count.
func (r *Runtime) seqSlotCall(op bytecode.Op, fn, seq, other Value) (Value, bool, error) {
	if op == bytecode.OpPyMul && !r.indexable(other) {
		return Value{}, true, raise("TypeError", "can't multiply sequence by non-int of type '%s'", r.typeName(other))
	}
	v, err := r.callSpecial(fn, seq, other)
	return v, true, err
}

// objNumeric is the numeric half of a binary operator: fwd of a and rev of b, each when present.
func (r *Runtime) objNumeric(a, b, fwd Value, hasFwd bool, rev Value, hasRev bool, revName string) (Value, bool, error) {
	// The right operand's reflected method goes first when its class derives from the left's and,
	// both being classes of Python methods, overrides it (method_is_overloaded).
	if hasRev && r.classOf(a) != r.classOf(b) && r.isSubclass(r.classOf(b), r.classOf(a)) && (!isInstance(a) || r.overloaded(r.classOf(a), r.classOf(b), revName)) {
		if v, err := r.callSpecial(rev, b, a); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
		hasRev = false
	}
	if hasFwd {
		if v, err := r.callSpecial(fwd, a, b); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
	}
	if hasRev && r.classOf(a) != r.classOf(b) {
		if v, err := r.callSpecial(rev, b, a); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
	}
	return Value{}, false, nil
}

// overloaded is method_is_overloaded: whether right's name is another method than left's.
func (r *Runtime) overloaded(left, right Value, name string) bool {
	rm, ok := r.lookup(right, name)
	if !ok {
		return false
	}
	lm, ok := r.lookup(left, name)
	return !ok || lm != rm
}

var cmpDunders = map[bytecode.Op][2]string{
	bytecode.OpPyLt: {"__lt__", "__gt__"}, bytecode.OpPyLe: {"__le__", "__ge__"},
	bytecode.OpPyGt: {"__gt__", "__lt__"}, bytecode.OpPyGe: {"__ge__", "__le__"},
	bytecode.OpPyEq: {"__eq__", "__eq__"}, bytecode.OpPyNe: {"__ne__", "__ne__"},
}

// objCompare is a rich comparison where an operand is an instance, with the reflected method as
// the fallback; false when neither side answers.
func (r *Runtime) objCompare(op bytecode.Op, a, b Value) (Value, bool, error) {
	names := cmpDunders[op]
	fwd, hasFwd := r.special(a, names[0])
	rev, hasRev := r.special(b, names[1])
	if hasRev && r.classOf(a) != r.classOf(b) && r.isSubclass(r.classOf(b), r.classOf(a)) {
		if v, err := r.callSpecial(rev, b, a); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
		hasRev = false
	}
	if hasFwd {
		if v, err := r.callSpecial(fwd, a, b); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
	} else if v, ok, err := r.builtinCompare(op, a, b); ok {
		return v, true, err
	}
	if hasRev {
		if v, err := r.callSpecial(rev, b, a); err != nil || v.Kind != model.KNotImplemented {
			return v, true, err
		}
	} else if v, ok, err := r.builtinCompare(reflectedCmp[op], b, a); ok {
		return v, true, err
	}
	return Value{}, false, nil
}

var reflectedCmp = map[bytecode.Op]bytecode.Op{
	bytecode.OpPyLt: bytecode.OpPyGt, bytecode.OpPyLe: bytecode.OpPyGe, bytecode.OpPyGt: bytecode.OpPyLt,
	bytecode.OpPyGe: bytecode.OpPyLe, bytecode.OpPyEq: bytecode.OpPyEq, bytecode.OpPyNe: bytecode.OpPyNe,
}

// builtinCompare is the comparison slot of a builtin value a (dict_richcompare and the like), which
// takes an instance of a subclass of its type as the other operand; ok false when a is an instance
// or the slot would answer NotImplemented.
func (r *Runtime) builtinCompare(op bytecode.Op, a, b Value) (Value, bool, error) {
	if isInstance(a) {
		return Value{}, false, nil
	}
	u := r.unwrap(b)
	if u == b {
		return Value{}, false, nil
	}
	num := func(v Value) bool { return v.Kind == model.KFloat || isIntLike(v) }
	switch {
	case a.Kind == u.Kind, num(a) && num(u), isAnySet(a) && isAnySet(u), isBytesLike(a) && isBytesLike(u):
	default:
		return Value{}, false, nil
	}
	ok, err := r.compare(op, a, u)
	return Bool(ok), true, err
}

// cmpValue is the comparison op's result: an instance's special method may return any object.
func (r *Runtime) cmpValue(op bytecode.Op, a, b Value) (Value, error) {
	if isInstance(a) || isInstance(b) {
		return r.richCompare(op, a, b)
	}
	ok, err := r.compare(op, a, b)
	return Bool(ok), err
}

// richCompare is a comparison with an instance operand, whose result is whatever the special
// method returns. Without an answer, == and != fall back to identity (!= first inverting __eq__,
// as object.__ne__ does) and an ordering is a TypeError.
func (r *Runtime) richCompare(op bytecode.Op, a, b Value) (Value, error) {
	// A memoryview compares with any buffer: first as the left operand, reflected as the right.
	viewEq := func(view, other Value) bool {
		return (op == bytecode.OpPyEq || op == bytecode.OpPyNe) && view.Kind == model.KMemView && r.isBuffer(other)
	}
	if viewEq(a, b) {
		eq, err := r.mvEqual(a, b)
		return Bool(eq == (op == bytecode.OpPyEq)), err
	}
	if v, ok, err := r.objCompare(op, a, b); ok {
		return v, err
	}
	if viewEq(b, a) {
		eq, err := r.mvEqual(a, b)
		return Bool(eq == (op == bytecode.OpPyEq)), err
	}
	switch op {
	case bytecode.OpPyEq:
		return Bool(a == b), nil
	case bytecode.OpPyNe:
		if v, ok, err := r.objCompare(bytecode.OpPyEq, a, b); ok {
			if err != nil {
				return Value{}, err
			}
			t, err := r.truth(v)
			return Bool(!t), err
		}
		return Bool(a != b), nil
	}
	return Value{}, raise("TypeError", "'%s' not supported between instances of '%s' and '%s'", cmpNames[op], r.typeName(a), r.typeName(b))
}

// objText is str() or repr() of an instance through its __str__ or __repr__, false without one.
func (r *Runtime) objText(v Value, name string) (string, bool, error) {
	res, ok, err := r.objTextValue(v, name)
	if !ok || err != nil {
		return "", ok, err
	}
	text, _ := r.strValue(res)
	return text, true, nil
}

// objTextValue is objText's str as the method returned it: an instance of a str subclass stays
// one, as PyObject_Str and PyObject_Repr give it back.
func (r *Runtime) objTextValue(v Value, name string) (Value, bool, error) {
	fn, ok := r.special(v, name)
	if !ok {
		return Value{}, false, nil
	}
	res, err := r.callSpecial(fn, v)
	if err != nil {
		return Value{}, true, err
	}
	if _, isStr := r.strValue(res); !isStr {
		return Value{}, true, raise("TypeError", "%s returned non-string (type %s)", name, r.typeName(res))
	}
	return res, true, nil
}

// textOf is str(v), repr(v) or ascii(v) (name __str__ or __repr__) as a value: what an object's own
// method returned when it returned a str subclass's instance.
func (r *Runtime) textOf(v Value, name string, ascii bool) (Value, error) {
	if v.Kind == model.KObj || v.Kind == model.KExc {
		what := " while getting the str of an object"
		if name == "__repr__" {
			what = " while getting the repr of an object"
		}
		if err := r.enterC(what); err != nil {
			return Value{}, err
		}
		res, ok, err := r.objTextValue(v, name)
		if !ok && name == "__str__" && v.Kind == model.KObj {
			// object.__str__ is the repr.
			res, ok, err = r.objTextValue(v, "__repr__")
		}
		r.leaveC()
		if ok && err == nil {
			text, _ := r.strValue(res)
			if !ascii || isASCII(text) {
				return res, nil
			}
			return r.newStr(asciiEscape(text))
		}
		if ok {
			return Value{}, err
		}
	}
	var s string
	var err error
	if name == "__str__" {
		s, err = r.toStr(v)
	} else {
		s, err = r.toRepr(v)
	}
	if err != nil {
		return Value{}, err
	}
	if ascii {
		s = asciiEscape(s)
	}
	return r.newStr(s)
}

// dictGetStr looks a str key up in a dict without making a str value.
func (r *Runtime) dictGetStr(ref mem.Ref, s string) (Value, bool) {
	if st := r.dictEntries(ref); !r.isTable(st) {
		k, ok := r.nameKey(s)
		if !ok {
			return Value{}, false
		}
		cell, off, _, found := r.heap.OwnEntry(uint32(st), k, value.PropPrivate)
		if !found {
			return Value{}, false
		}
		return r.heap.EntryRaw(cell, off), true
	}
	t := r.dictEntries(ref)
	if i, _, ok := r.dictStrIndex(t, s); ok {
		g := r.heap.HtGeometry(uint32(t))
		return r.heap.HtValue(g.Ref, g.DataBase, g.Stride, i), true
	}
	return Value{}, false
}

// dictStrIndex finds the entry of dict table t whose key is the str s: its index and its key's cell.
func (r *Runtime) dictStrIndex(t mem.Ref, s string) (uint32, uint32, bool) {
	h := r.nameHash(s)
	g := r.heap.HtGeometry(uint32(t))
	for i := r.heap.HtBucket(g.Ref, uint32(h)&(g.BucketCount-1)); i != value.HTEmpty; i = r.heap.HtChain(g.Ref, g.ChainsBase, i) {
		if r.heap.HtHash(g, i) != h {
			continue
		}
		if k := r.heap.HtKey(g.Ref, g.DataBase, g.Stride, i); k.Kind == value.KindString && r.m.ViewString(mem.Ref(k.Payload)) == s {
			return i, uint32(k.Payload), true
		}
	}
	return 0, 0, false
}

// dictSetStr stores v under the str key s. Entries are keyed by interned name alone, so there it
// makes no str value and no hash.
func (r *Runtime) dictSetStr(ref mem.Ref, s string, v Value) error {
	if st := r.dictEntries(ref); !r.isTable(st) {
		name, err := r.internKey(s)
		if err != nil {
			return err
		}
		if r.isClassCell(ref) {
			r.classChanged(ref)
		}
		if cell, off, _, found := r.heap.OwnEntry(uint32(st), name, value.PropPrivate); found {
			r.heap.WriteCellValue(cell, off+value.PropValueOff, v)
			return nil
		}
		return r.heap.AppendProp(uint32(st), name, v, dictEntryFlags)
	}
	k, err := r.newStr(s)
	if err != nil {
		return err
	}
	return r.dictSet(ref, k, v)
}

// hold roots values Go keeps across a call back into Python, until the running instruction (or
// builtin call) ends. Every value the runtime allocates is held this way (held), so Go code may keep
// what it made across a special method call, which can collect.
// The roots count what they hold (docs/65): an object Go makes and drops dies when they let go of it
// (dropRoots), as one a reference count frees.
func (r *Runtime) hold(vs ...Value) {
	for _, v := range vs {
		r.incRef(v)
	}
	r.roots = append(r.roots, vs...)
}

func (r *Runtime) held(v Value) Value {
	r.incRef(v)
	r.roots = append(r.roots, v)
	return v
}

// Descriptors: staticmethod, classmethod and property (docs/56 §7.6), a TagDesc cell of a kind and
// three function slots (a property's getter, setter and deleter).

const (
	descStatic = iota
	descClass
	descProperty
	descMember // a slot: its name, the class that declares it and its index (slots.go)
	// A builtin type's getset or member descriptor: its name and the type (typedesc.go).
	descGetSet
	descBuiltinMember
	// A native class's getset or member descriptor (nativedesc.go).
	descNativeGetSet
	descNativeMember
)

func (r *Runtime) newDesc(kind int, a, b, c Value) (Value, error) {
	ref, err := r.newRecord(model.RecDesc, rawInt(int64(kind)), a, b, c, None, rawInt(0), None)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KDesc, Payload: uint64(ref)}), nil
}

// newProperty is property(fget, fset, fdel, doc): without a doc it takes fget's __doc__, and
// remembers it did, so getter() on a copy takes the new getter's, as CPython's property_copy does.
func (r *Runtime) newProperty(fget, fset, fdel, doc Value) (Value, error) {
	p, err := r.newDesc(descProperty, fget, fset, fdel)
	if err != nil {
		return Value{}, err
	}
	getterDoc := 0
	if doc.Kind == model.KNone && fget.Kind != model.KNone {
		d, err := r.getAttr(fget, "__doc__")
		switch {
		case err == nil:
			doc, getterDoc = d, 1
		case !r.errIs(err, "AttributeError"):
			return Value{}, err
		}
	}
	r.setField(mem.Ref(p.Payload), descDocF, doc)
	r.setField(mem.Ref(p.Payload), descDocF+1, rawInt(int64(getterDoc)))
	return p, nil
}

// descDocF is the field of a descriptor record holding a property's doc; the next says it came
// from the getter.
const descDocF = 4

// descNameF holds the name a property was assigned to (__set_name__).
const descNameF = 6

func (r *Runtime) descKind(v Value) int { return int(r.intField(mem.Ref(v.Payload), 0)) }

// descFn is a descriptor's function i: a staticmethod's or classmethod's function, a property's
// fget, fset or fdel.
func (r *Runtime) descFn(v Value, i int) Value { return r.field(mem.Ref(v.Payload), 1+i) }

func (r *Runtime) isProperty(v Value) bool {
	return v.Kind == model.KDesc && r.descKind(v) == descProperty
}

func (r *Runtime) propertyGet(p, obj Value, name string) (Value, error) {
	fget := r.descFn(p, 0)
	if fget.Kind == model.KNone {
		return Value{}, raise("AttributeError", "property '%s' of '%s' object has no getter", name, r.typeName(obj))
	}
	return r.call(fget, []Value{obj})
}

// bindAttr is a class attribute read through an instance (obj) or the class itself (obj unbound):
// a function binds obj, a staticmethod gives its function, a classmethod binds the class.
func (r *Runtime) bindAttr(v, obj, cls Value) (Value, error) {
	if v.Kind == model.KBuiltin {
		if k, ok := builtinEntryKind(v.Payload); ok {
			switch k {
			case teClassMethod:
				if obj.Kind != model.KUnbound && !isClass(cls) {
					cls = r.classOf(obj)
				}
				return r.newMethod(model.KMeth, v, cls)
			case teNew, teStatic:
				return v, nil
			}
		}
	}
	if v.Kind == model.KDesc {
		f := r.descFn(v, 0)
		switch r.descKind(v) {
		case descStatic:
			return f, nil
		case descClass:
			return r.newMethod(model.KMeth, f, cls)
		}
		return v, nil
	}
	if obj.Kind == model.KUnbound {
		return v, nil
	}
	return r.bind(v, obj)
}

// methodOf is loadMethod's form of bindAttr: the callable and the self to pass, unbound for none.
func (r *Runtime) methodOf(v, obj, cls Value) (Value, Value, error) {
	if v.Kind == model.KBuiltin {
		if k, ok := builtinEntryKind(v.Payload); ok {
			switch k {
			case teClassMethod:
				return v, cls, nil
			case teNew, teStatic:
				return v, Value{}, nil
			}
		}
	}
	if v.Kind == model.KDesc {
		f := r.descFn(v, 0)
		switch r.descKind(v) {
		case descStatic:
			return f, Value{}, nil
		case descClass:
			return f, cls, nil
		}
		return v, Value{}, nil
	}
	if obj.Kind != model.KUnbound && isMethod(v) {
		return v, obj, nil
	}
	return v, Value{}, nil
}

// slotNames is the attribute names an instance of cls may hold when every class in its MRO declares
// __slots__ (slotted false otherwise: its instances have a __dict__).
func (r *Runtime) slotNames(cls Value) (allowed map[string]bool, slotted bool) {
	if cls.Kind != model.KClass {
		return nil, false
	}
	if _, ok := r.dictGetStr(r.clsDict(mem.Ref(cls.Payload)), "__slots__"); !ok && !r.noInstanceDict(cls) {
		return nil, false
	}
	allowed = map[string]bool{}
	for _, c := range r.linearization(cls) {
		if c.Kind != model.KClass {
			continue
		}
		slots, ok := r.dictGetStr(r.clsDict(mem.Ref(c.Payload)), "__slots__")
		if !ok {
			if r.noInstanceDict(c) {
				if _, _, ok := r.privateEntry(mem.Ref(c.Payload), pkWeakList); ok {
					allowed["__weakref__"] = true
				}
				continue
			}
			return nil, false
		}
		names := []Value{slots}
		if r.unwrap(slots).Kind != value.KindString {
			names, _ = r.items(slots)
		}
		for _, n := range names {
			if s, ok := r.strValue(n); ok {
				allowed[mangle(r.className(c), s)] = true
			}
		}
	}
	return allowed, true
}

// pkNoDict marks a native class whose instances have no __dict__ (a C type without tp_dictoffset):
// for attributes it acts as __slots__ = (), and a Python subclass without __slots__ gets a dict.
const pkNoDict = "\x00PyNoDict"

func (r *Runtime) markNoDict(cls Value) error {
	k, err := r.internKey(pkNoDict)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(cls.Payload), k, Bool(true), value.PropPrivate)
}

// pkWeakList marks a native class without a __dict__ whose instances still take weak references
// (a C type with tp_weaklistoffset).
const pkWeakList = "\x00PyWeakList"

func (r *Runtime) markWeakList(cls Value) error {
	k, err := r.internKey(pkWeakList)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(cls.Payload), k, Bool(true), value.PropPrivate)
}

func (r *Runtime) noInstanceDict(cls Value) bool {
	if cls.Kind != model.KClass {
		return false
	}
	_, _, ok := r.privateEntry(mem.Ref(cls.Payload), pkNoDict)
	return ok
}

// typeTpName is a builtin type's tp_name: module.name for one CPython defines outside builtins.
func typeTpName(id int) string {
	if mod := typeModules[types[id].name]; mod != "" {
		return mod + "." + types[id].name
	}
	return types[id].name
}
