package runtime

import (
	"slices"
	"sort"
	"sync"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Builtin types' dicts as CPython has them (docs/56 §7.60). gen/pytypes dumps the __dict__ of every
// builtin type from CPython into typedict_data.go; a builtin type's attributes, its __dict__ and
// dir() are served from that table, each entry mapped to the builtin implementing it, and that
// builtin presents as the object CPython keeps there: a slot wrapper, a method or classmethod
// descriptor, a getset or member descriptor, a staticmethod, or a plain value.

type teKind uint8

const (
	teWrapper     teKind = iota // wrapper_descriptor: a slot's dunder
	teMethod                    // method_descriptor
	teClassMethod               // classmethod_descriptor: binds the class
	teGetSet                    // getset_descriptor
	teMember                    // member_descriptor
	teNew                       // __new__: a builtin method of the type, called with the class first
	teStatic                    // a staticmethod around a builtin function (str.maketrans)
	teStr
	teInt
	teNone
	teTuple
)

// typeEntry is one entry of a builtin type's __dict__: its name and kind, a plain entry's value,
// and a descriptor's __doc__ and __text_signature__ when it has them.
type typeEntry struct {
	name   string
	kind   teKind
	str    string
	num    int64
	items  []string
	doc    string
	hasDoc bool
	sig    string
	hasSig bool
}

func (e *typeEntry) callable() bool {
	return e.kind <= teClassMethod || e.kind == teNew || e.kind == teStatic
}

// builtinDesc is the dict entry a builtin implements and the type whose dict holds it; entry nil for
// a builtin no type's dict holds (a module's function).
type builtinDesc struct {
	objclass int
	entry    *typeEntry
}

// teAt is where a name resolves in a builtin type's MRO: the type whose dict holds it and the entry.
type teAt struct {
	owner int
	entry *typeEntry
}

// The descriptor types, which no global name reaches.
var tyWrapperDesc, tyMethodDesc, tyClassMethodDesc, tyMethodWrapper int

var (
	typeDescOnce sync.Once
	builtinDescs []builtinDesc
	typeEntries  map[int][]typeEntry
	typeImpls    map[typeKey]int  // (type, name) -> the builtin implementing a callable entry
	typeResolved map[typeKey]teAt // (type, name) -> the entry its MRO finds first
	builtinKinds [][]uint64       // by builtin id: the value kinds whose method it is (methods)
	sharedKinds  map[uint64]bool  // value kinds whose values belong to more than one type
)

// valueKinds are the value kinds whose methods registry (methods) holds a builtin type's methods.
func valueKinds(id int) []uint64 {
	var ks []uint64
	if k, ok := typeKinds[id]; ok {
		ks = append(ks, k)
	}
	switch id {
	case tyInt:
		ks = append(ks, value.KindBigInt)
	case tyBool:
		ks = append(ks, model.KBool)
	case tyRange:
		ks = append(ks, model.KRange)
	case tySlice:
		ks = append(ks, model.KSlice)
	case tyComplex:
		ks = append(ks, model.KComplex)
	case tyCoroutine:
		ks = append(ks, model.KCoro)
	case tyAsyncGen:
		ks = append(ks, model.KAsyncGen)
	case tyASend, tyAThrow, tyANext:
		ks = append(ks, model.KAGenAwait)
	case tyMemoryview:
		ks = append(ks, model.KMemView)
	case tyProperty:
		ks = append(ks, model.KDesc)
	}
	switch types[id].name {
	case "dict_keys", "dict_values", "dict_items":
		ks = append(ks, model.KDictView)
	case "mappingproxy":
		ks = append(ks, model.KProxy)
	}
	return ks
}

// ensureTypeDescs maps the table onto the builtins once every package init has registered them, at
// the first runtime made and before any runs: it may add builtins (a slot wrapper per type, a copy
// where two types share one implementation) and point a kind's method at its type's copy, which
// nothing reads concurrently yet.
func ensureTypeDescs() {
	typeDescOnce.Do(func() {
		tyWrapperDesc, tyMethodDesc = typeIDs["wrapper_descriptor"], typeIDs["method_descriptor"]
		tyClassMethodDesc, tyMethodWrapper = typeIDs["classmethod_descriptor"], typeIDs["method-wrapper"]
		typeEntries = map[int][]typeEntry{}
		typeImpls = map[typeKey]int{}
		typeResolved = map[typeKey]teAt{}
		// Each type gets its own copy of an implementation more than one type uses, or one the shared
		// iterator dunders and kinds outside the table also reach, so every one names its type.
		impl := map[typeKey]int{}
		users := map[int]int{}
		for _, id := range dunderIDs {
			users[id] = 2
		}
		for id, t := range types {
			es, ok := cpythonTypeDicts[t.name]
			if !ok {
				continue
			}
			typeEntries[id] = es
			for i := range es {
				if !es[i].callable() {
					continue
				}
				if bid, ok := typeImplOf(id, &es[i]); ok {
					impl[typeKey{id, es[i].name}] = bid
					users[bid]++
				}
			}
		}
		cloneSrc := map[int]int{}
		for id := range types {
			for _, e := range typeEntries[id] {
				k := typeKey{id, e.name}
				bid, ok := impl[k]
				if !ok {
					continue
				}
				if users[bid] > 1 {
					orig := bid
					bid = len(builtins)
					builtins = append(builtins, builtins[orig])
					cloneSrc[bid] = orig
				}
				typeImpls[k] = bid
			}
		}
		builtinDescs = make([]builtinDesc, len(builtins))
		for i := range builtinDescs {
			builtinDescs[i].objclass = -1
		}
		for k, bid := range typeImpls {
			es := typeEntries[k.t]
			for i := range es {
				if es[i].name == k.name {
					builtinDescs[bid] = builtinDesc{k.t, &es[i]}
				}
			}
		}
		// A value's methods reached through its kind are its type's copies; a kind's own implementation
		// (a big int's bit_length) presents as its type's entry. A kind several types' values share
		// (an async generator's three awaitables) keeps its methods, and its values' attributes come
		// from their types' dicts.
		kindTypes := map[uint64]int{}
		for id := range typeEntries {
			for _, k := range valueKinds(id) {
				kindTypes[k]++
			}
		}
		sharedKinds = map[uint64]bool{}
		for k, n := range kindTypes {
			sharedKinds[k] = n > 1
		}
		for id := range typeEntries {
			for _, k := range valueKinds(id) {
				if sharedKinds[k] {
					continue
				}
				for _, e := range typeEntries[id] {
					bid, ok := typeImpls[typeKey{id, e.name}]
					if !ok {
						continue
					}
					mk := methodKey{k, e.name}
					cur, had := methods[mk]
					switch {
					case !had || cur == bid:
					case cloneSrc[bid] == cur:
						methods[mk] = bid
					case builtinDescs[cur].entry == nil:
						builtinDescs[cur] = builtinDescs[bid]
					}
				}
			}
		}
		builtinKinds = make([][]uint64, len(builtins))
		for k, bid := range methods {
			if !slices.Contains(builtinKinds[bid], k.kind) {
				builtinKinds[bid] = append(builtinKinds[bid], k.kind)
			}
		}
		for id := range typeEntries {
			for _, c := range builtinMRO(id) {
				es := typeEntries[c]
				for i := range es {
					k := typeKey{id, es[i].name}
					if _, ok := typeResolved[k]; !ok {
						typeResolved[k] = teAt{c, &es[i]}
					}
				}
			}
		}
	})
}

// builtinMRO is a builtin type's MRO as type ids.
func builtinMRO(id int) []int {
	out := []int{id}
	if types[id].name == "ExceptionGroup" {
		return append(out, typeIDs["BaseExceptionGroup"], typeIDs["Exception"], typeIDs["BaseException"], tyObject)
	}
	for id != tyObject {
		id = types[id].base
		out = append(out, id)
	}
	return out
}

// typeImplOf finds the builtin implementing type id's callable entry e, or makes the slot wrapper
// for a dunder the generic slot code runs.
func typeImplOf(id int, e *typeEntry) (int, bool) {
	if bid, ok := typeMethods[typeKey{id, e.name}]; ok {
		return bid, true
	}
	for _, kind := range valueKinds(id) {
		if bid, ok := methods[methodKey{kind, e.name}]; ok {
			return bid, true
		}
	}
	for _, n := range dundersOf(id) {
		if n == e.name {
			return dunderID(id, n), true
		}
	}
	if e.name == "__init__" && isExcType(id) {
		return typeMethods[typeKey{tyBaseException, "__init__"}], true
	}
	if e.kind == teNew {
		t := id
		fn := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			return r.builtinNew(t, args, kwn, kwv)
		}
		builtins = append(builtins, builtin{name: "__new__", owner: ownerType, fn: func(r *Runtime, args []Value) (Value, error) {
			return fn(r, args, nil, nil)
		}, kw: fn})
		return len(builtins) - 1, true
	}
	if e.kind == teWrapper && slotSupported(id, e.name) {
		t, name := id, e.name
		builtins = append(builtins, builtin{name: name, owner: ownerType, fn: func(r *Runtime, args []Value) (Value, error) {
			return r.slotCall(t, name, args)
		}})
		return len(builtins) - 1, true
	}
	return 0, false
}

func descOf(id uint64) builtinDesc {
	if int(id) < len(builtinDescs) {
		return builtinDescs[id]
	}
	return builtinDesc{objclass: -1}
}

func builtinEntryKind(id uint64) (teKind, bool) {
	d := descOf(id)
	if d.entry == nil {
		return 0, false
	}
	return d.entry.kind, true
}

// typeEntryRaw is the value type id's dict holds for e: the implementing builtin, a staticmethod
// around it, a getset or member descriptor, or a plain value; ok false when warp has no
// implementation of a callable entry. Descriptors and plain values are made once per runtime, so
// they keep their identity.
func (r *Runtime) typeEntryRaw(id int, e *typeEntry) (Value, bool, error) {
	if e.callable() && e.kind != teStatic {
		bid, ok := typeImpls[typeKey{id, e.name}]
		return Value{Kind: model.KBuiltin, Payload: uint64(bid)}, ok, nil
	}
	switch e.kind {
	case teInt:
		return Int(e.num), true, nil
	case teNone:
		return None, true, nil
	}
	k := typeKey{id, e.name}
	if v, ok := r.typeDescCache[k]; ok {
		return v, true, nil
	}
	var v Value
	var err error
	switch e.kind {
	case teStatic:
		bid, ok := typeImpls[k]
		if !ok {
			return Value{}, false, nil
		}
		v, err = r.newDesc(descStatic, Value{Kind: model.KBuiltin, Payload: uint64(bid)}, None, None)
	case teGetSet, teMember:
		var name Value
		if name, err = r.newStr(e.name); err == nil {
			kind := descGetSet
			if e.kind == teMember {
				kind = descBuiltinMember
			}
			v, err = r.newDesc(kind, name, typeValue(id), None)
		}
	case teStr:
		v, err = r.newStr(e.str)
	case teTuple:
		items := make([]Value, len(e.items))
		for i, s := range e.items {
			if items[i], err = r.newStr(s); err != nil {
				return Value{}, false, err
			}
		}
		v, err = r.newTuple(items)
	}
	if err != nil {
		return Value{}, false, err
	}
	if r.typeDescCache == nil {
		r.typeDescCache = map[typeKey]Value{}
	}
	r.forever(v)
	r.typeDescCache[k] = v
	return v, true, nil
}

// typeEntryGet is a type dict entry read through the class cls (an instance obj, unbound for none),
// as the entry's __get__ gives it: a method or slot wrapper binds obj, a classmethod binds the class,
// a staticmethod gives its function. A getset or member read through an instance is the attribute
// itself, which getAttrPlain's own cases answer before the table is asked, so here it is missing.
func (r *Runtime) typeEntryGet(at teAt, obj, cls Value) (Value, bool, error) {
	v, ok, err := r.typeEntryRaw(at.owner, at.entry)
	if !ok || err != nil {
		return v, ok, err
	}
	switch at.entry.kind {
	case teMethod, teWrapper:
		if obj.Kind == model.KUnbound {
			return v, true, nil
		}
		// The method binds the instance; a value kind's runs on the builtin value a subclass's
		// instance carries (valueSelf).
		m, err := r.newMethod(model.KMeth, v, obj)
		return m, true, err
	case teClassMethod:
		m, err := r.newMethod(model.KMeth, v, cls)
		return m, true, err
	case teStatic:
		return r.descFn(v, 0), true, nil
	case teGetSet, teMember:
		if obj.Kind != model.KUnbound {
			return Value{}, false, nil
		}
	}
	return v, true, nil
}

// builtinTypeAttr is name read from the builtin type id, as type.__getattribute__ finds it: its own
// MRO's entry, else type's own (mro, __subclasses__...) bound to it.
func (r *Runtime) builtinTypeAttr(id int, name string) (Value, bool, error) {
	if at, ok := typeResolved[typeKey{id, name}]; ok {
		return r.typeEntryGet(at, Value{}, typeValue(id))
	}
	return r.metaTypeAttr(typeValue(id), name)
}

// metaTypeAttr is type's own dict entry read through the class c.
func (r *Runtime) metaTypeAttr(c Value, name string) (Value, bool, error) {
	at, ok := typeResolved[typeKey{tyType, name}]
	if !ok {
		return Value{}, false, nil
	}
	if at.entry.kind == teGetSet || at.entry.kind == teMember {
		return Value{}, false, nil
	}
	return r.typeEntryGet(at, c, typeValue(tyType))
}

// builtinValueAttr is name read from a builtin value (not an instance of a class) through its type's
// MRO: a method bound to it, a plain value of the type's dict.
func (r *Runtime) builtinValueAttr(obj Value, name string) (Value, bool, error) {
	t := r.typeOf(obj)
	at, ok := typeResolved[typeKey{t, name}]
	if !ok {
		return Value{}, false, nil
	}
	return r.typeEntryGet(at, obj, typeValue(t))
}

// classBuiltinAttr is name read from a class through the builtin types in its MRO, after its own
// classes' dicts: dict.fromkeys bound to a dict subclass, int.__add__ unbound.
func (r *Runtime) classBuiltinAttr(cls Value, name string) (Value, bool, error) {
	if at, ok := r.builtinMROEntry(cls, name, false); ok {
		return r.typeEntryGet(at, Value{}, cls)
	}
	return Value{}, false, nil
}

// builtinMROEntry is the entry of name that the first builtin type of cls's MRO defining it holds,
// skipping object when skipObject. It reads a class's MRO tuple in place.
func (r *Runtime) builtinMROEntry(cls Value, name string, skipObject bool) (teAt, bool) {
	if cls.Kind != model.KClass {
		for _, c := range r.linearization(cls) {
			if at, ok := resolvedAt(c, name, skipObject); ok {
				return at, true
			}
		}
		return teAt{}, false
	}
	mro := r.clsMRO(mem.Ref(cls.Payload))
	for i, n := 0, r.tupleLen(mro); i < n; i++ {
		if at, ok := resolvedAt(r.tupleAt(mro, i), name, skipObject); ok {
			return at, true
		}
	}
	return teAt{}, false
}

func resolvedAt(c Value, name string, skipObject bool) (teAt, bool) {
	if c.Kind != model.KType || skipObject && c.Payload == tyObject {
		return teAt{}, false
	}
	at, ok := typeResolved[typeKey{int(c.Payload), name}]
	return at, ok && at.owner == int(c.Payload)
}

// instanceBuiltinAttr is name read from an instance through the builtin types in its class's MRO.
func (r *Runtime) instanceBuiltinAttr(obj, cls Value, name string) (Value, bool, error) {
	if at, ok := r.builtinMROEntry(cls, name, false); ok {
		return r.typeEntryGet(at, obj, cls)
	}
	return Value{}, false, nil
}

// baseGetSet is a getset or member of the builtin type an instance's class derives from (int's real,
// classmethod's __func__), read from the builtin value the instance carries. Like any data
// descriptor it wins over the instance's dict.
func (r *Runtime) baseGetSet(obj, cls Value, name string) (Value, bool, error) {
	b, ok := r.baseOf(obj)
	if !ok {
		return Value{}, false, nil
	}
	at, ok := r.builtinMROEntry(cls, name, true)
	if !ok || at.entry.kind != teGetSet && at.entry.kind != teMember {
		return Value{}, false, nil
	}
	v, err := r.getAttrPlain(b, name)
	return v, true, err
}

// typeDictOf is a builtin type's __dict__ in CPython's order, nil when the table lacks the type.
func (r *Runtime) typeDictOf(id int) (Value, bool, error) {
	es, ok := typeEntries[id]
	if !ok {
		return Value{}, false, nil
	}
	d, err := r.newDict()
	if err != nil {
		return Value{}, true, err
	}
	for i := range es {
		v, ok, err := r.typeEntryRaw(id, &es[i])
		if err != nil {
			return Value{}, true, err
		}
		if !ok {
			continue
		}
		if err := r.dictSetStr(mem.Ref(d.Payload), es[i].name, v); err != nil {
			return Value{}, true, err
		}
	}
	return d, true, nil
}

// missingTypeEntries lists the callable entries of the table warp has no implementation of, by type
// (the coverage test reads it).
func missingTypeEntries() map[string][]string {
	ensureTypeDescs()
	out := map[string][]string{}
	for id, es := range typeEntries {
		for _, e := range es {
			if !e.callable() {
				continue
			}
			if _, ok := typeImpls[typeKey{id, e.name}]; !ok {
				out[types[id].name] = append(out[types[id].name], e.name)
			}
		}
	}
	for _, v := range out {
		sort.Strings(v)
	}
	return out
}

// builtinRepr is a builtin's repr: a module's function, or the descriptor a type's dict holds.
func builtinRepr(v Value) string {
	name := builtins[v.Payload].name
	d := descOf(v.Payload)
	if d.entry == nil {
		return "<built-in function " + name + ">"
	}
	switch d.entry.kind {
	case teWrapper:
		return "<slot wrapper '" + name + "' of '" + types[d.objclass].name + "' objects>"
	case teMethod, teClassMethod:
		return "<method '" + name + "' of '" + types[d.objclass].name + "' objects>"
	}
	return "<built-in method " + name + " of type object at " + idHex(typeValue(d.objclass)) + ">"
}

// builtinDescAttr answers the attributes a type's dict entry has as CPython's descriptor or builtin
// method: ok false sends the lookup on to its type's dict.
func (r *Runtime) builtinDescAttr(d builtinDesc, name string) (Value, bool, error) {
	e := d.entry
	switch name {
	case "__name__":
		v, err := r.newStr(e.name)
		return v, true, err
	case "__qualname__":
		v, err := r.newStr(types[d.objclass].name + "." + e.name)
		return v, true, err
	case "__doc__":
		return r.entryDoc(e)
	case "__text_signature__":
		if !e.hasSig {
			return None, true, nil
		}
		v, err := r.newStr(e.sig)
		return v, true, err
	}
	switch e.kind {
	case teWrapper, teMethod, teClassMethod:
		if name == "__objclass__" {
			return typeValue(d.objclass), true, nil
		}
	case teNew:
		switch name {
		case "__self__":
			return typeValue(d.objclass), true, nil
		case "__module__":
			return None, true, nil
		}
	case teStatic:
		switch name {
		case "__self__", "__module__":
			return None, true, nil
		}
	}
	return Value{}, false, nil
}

func (r *Runtime) entryDoc(e *typeEntry) (Value, bool, error) {
	if !e.hasDoc {
		return None, true, nil
	}
	v, err := r.newStr(e.doc)
	return v, true, err
}

// boundBuiltinAttr answers a builtin method bound to a value or class: 'x'.join, (1).__add__,
// dict.fromkeys.
func (r *Runtime) boundBuiltinAttr(m, f Value, name string) (Value, bool, error) {
	if fname, mod, ok := r.hostFuncOf(m); ok {
		switch name {
		case "__self__":
			return mod, true, nil
		case "__name__", "__qualname__":
			return fname, true, nil
		case "__module__":
			if mod.Kind == model.KNone {
				return None, true, nil
			}
			v, err := r.getAttr(mod, "__name__")
			return v, true, err
		case "__doc__", "__text_signature__":
			return None, true, nil
		}
		return Value{}, false, nil
	}
	if name == "__self__" {
		return r.methSelf(m), true, nil
	}
	d := descOf(f.Payload)
	if d.entry == nil {
		switch name {
		case "__name__", "__qualname__":
			v, err := r.newStr(builtins[f.Payload].name)
			return v, true, err
		case "__module__":
			if mod := r.builtinModuleName(f.Payload); mod != "" {
				v, err := r.newStr(mod)
				return v, true, err
			}
			return None, true, nil
		case "__doc__", "__text_signature__":
			v, err := r.builtinDoc(f.Payload, name)
			return v, true, err
		}
		return Value{}, false, nil
	}
	switch name {
	case "__module__":
		if d.entry.kind != teWrapper {
			return None, true, nil
		}
	case "__name__", "__qualname__", "__doc__", "__text_signature__":
		return r.builtinDescAttr(d, name)
	case "__objclass__":
		if d.entry.kind == teWrapper {
			return typeValue(d.objclass), true, nil
		}
	}
	return Value{}, false, nil
}

// ofClass is a classmethod's result v of the builtin type t for the class cls it was called on:
// v itself for t, cls(v) for a subclass, as float.fromhex and int.from_bytes do.
func (r *Runtime) ofClass(cls Value, t int, v Value) (Value, error) {
	if cls == typeValue(t) {
		return v, nil
	}
	return r.call(cls, []Value{v})
}

// fillingInit are the builtin types whose __init__ fills the value __new__ made empty.
var fillingInit = map[int]bool{tyList: true, tyDict: true, tySet: true, tyBytearray: true}

// builtinNew is t.__new__(cls, ...): a value of t for t itself, the instance of a subclass cls
// carrying one, as tp_new_wrapper checks and runs it.
func (r *Runtime) builtinNew(t int, args []Value, kwn []string, kwv []Value) (Value, error) {
	tn := types[t].name
	if len(args) == 0 {
		return Value{}, raise("TypeError", "%s.__new__(): not enough arguments", tn)
	}
	cls, rest := args[0], args[1:]
	if !isClass(cls) {
		return Value{}, raise("TypeError", "%s.__new__(X): X is not a type object (%s)", tn, r.typeName(cls))
	}
	if !r.isSubclass(cls, typeValue(t)) {
		return Value{}, raise("TypeError", "%s.__new__(%s): %s is not a subtype of %s", tn, r.className(cls), r.className(cls), tn)
	}
	if fillingInit[t] {
		rest, kwn, kwv = nil, nil, nil
	}
	if cls.Kind == model.KType {
		if int(cls.Payload) != t {
			return Value{}, raise("TypeError", "%s.__new__(%s) is not safe, use %s.__new__()", tn, r.className(cls), r.className(cls))
		}
		if isExcType(t) {
			return r.newExc(t, rest)
		}
		return r.callKw(cls, rest, kwn, kwv)
	}
	if isGroupType(t) {
		return r.newGroupExc(cls, rest)
	}
	if isExcType(t) {
		e, err := r.newExc(t, rest)
		if err != nil {
			return Value{}, err
		}
		return e, r.setClassOf(e, cls)
	}
	v, err := r.callKw(typeValue(t), rest, kwn, kwv)
	if err != nil {
		return Value{}, err
	}
	return r.newInstance(cls, v)
}

// attrDescEntry is the table entry a builtin getset or member descriptor stands for.
func (r *Runtime) attrDescEntry(d Value) (string, int, *typeEntry) {
	name, t := r.m.ReadString(mem.Ref(r.descFn(d, 0).Payload)), int(r.descFn(d, 1).Payload)
	es := typeEntries[t]
	for i := range es {
		if es[i].name == name {
			return name, t, &es[i]
		}
	}
	return name, t, nil
}

// builtinAttrDescAttr answers a builtin getset or member descriptor's own attributes.
func (r *Runtime) builtinAttrDescAttr(d Value, name string) (Value, bool, error) {
	n, t, e := r.attrDescEntry(d)
	switch name {
	case "__name__":
		return r.descFn(d, 0), true, nil
	case "__qualname__":
		v, err := r.newStr(types[t].name + "." + n)
		return v, true, err
	case "__objclass__":
		return typeValue(t), true, nil
	case "__doc__":
		if e == nil {
			return None, true, nil
		}
		return r.entryDoc(e)
	}
	return Value{}, false, nil
}

// attrDescGet is a builtin getset or member descriptor's __get__(obj, type): the attribute of obj,
// read as the type's own code answers it (on the builtin value a subclass instance carries).
func (r *Runtime) attrDescGet(d, obj Value) (Value, error) {
	n, t, _ := r.attrDescEntry(d)
	if obj.Kind == model.KNone {
		return d, nil
	}
	if !r.instanceOfType(obj, t) {
		return Value{}, raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", n, types[t].name, r.typeName(obj))
	}
	if t == tyType && obj.Kind == model.KClass {
		if v, ok, err := r.classGetSet(obj, n); ok || err != nil {
			return v, err
		}
	}
	return r.getAttrPlain(obj, n)
}

// attrDescSet is __set__(obj, value), or __delete__(obj) with del.
func (r *Runtime) attrDescSet(d, obj, v Value, del bool) error {
	n, t, _ := r.attrDescEntry(d)
	if !r.instanceOfType(obj, t) {
		return raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", n, types[t].name, r.typeName(obj))
	}
	if del {
		return r.delAttrPlain(obj, n)
	}
	return r.setAttrPlain(obj, n, v)
}

// descriptorTypeMethods defines the descriptor types' own methods: __get__, __set__, __delete__ and
// __reduce__ of method, slot wrapper, classmethod, getset and member descriptors and of builtin
// methods.
func descriptorTypeMethods() {
	getattrReduce := func(r *Runtime, obj Value, name string) (Value, error) {
		n, err := r.newStr(name)
		if err != nil {
			return Value{}, err
		}
		a, err := r.newTuple([]Value{obj, n})
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["getattr"])}, a})
	}
	for _, name := range []string{"method_descriptor", "wrapper_descriptor", "classmethod_descriptor"} {
		t := typeIDs[name]
		defType(t, "__get__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__get__", args, 2, 3); err != nil {
				return Value{}, err
			}
			self, obj := args[0], args[1]
			d := descOf(self.Payload)
			if self.Kind != model.KBuiltin || d.entry == nil {
				return Value{}, raise("TypeError", "descriptor '__get__' requires a '%s' object but received a '%s'", types[t].name, r.typeName(self))
			}
			if d.entry.kind == teClassMethod {
				cls := Value{}
				if len(args) == 3 && args[2].Kind != model.KNone {
					cls = args[2]
				} else if obj.Kind != model.KNone {
					cls = r.classOf(obj)
				} else {
					return Value{}, raise("TypeError", "descriptor '%s' for type '%s' needs either an object or a type", d.entry.name, types[d.objclass].name)
				}
				if !isClass(cls) {
					return Value{}, raise("TypeError", "descriptor '%s' for type '%s' needs a type, not a '%s' as arg 2", d.entry.name, types[d.objclass].name, r.typeName(cls))
				}
				if !r.isSubclass(cls, typeValue(d.objclass)) {
					return Value{}, raise("TypeError", "descriptor '%s' requires a subtype of '%s' but received '%s'", d.entry.name, types[d.objclass].name, r.className(cls))
				}
				return r.newMethod(model.KMeth, self, cls)
			}
			if obj.Kind == model.KNone {
				return self, nil
			}
			if !r.instanceOfType(obj, d.objclass) {
				return Value{}, raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", d.entry.name, types[d.objclass].name, r.typeName(obj))
			}
			return r.newMethod(model.KMeth, self, obj)
		})
		defType(t, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
			d := descOf(args[0].Payload)
			return getattrReduce(r, typeValue(d.objclass), d.entry.name)
		})
	}
	for _, name := range []string{"getset_descriptor", "member_descriptor"} {
		t := typeIDs[name]
		defType(t, "__get__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__get__", args, 2, 3); err != nil {
				return Value{}, err
			}
			if args[1].Kind == model.KNone {
				return args[0], nil
			}
			if r.isMember(args[0]) {
				return r.memberGet(args[0], args[1])
			}
			if r.isNativeAttr(args[0]) {
				return r.nativeAttrGet(args[0], args[1])
			}
			return r.attrDescGet(args[0], args[1])
		})
		defType(t, "__set__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__set__", args, 3, 3); err != nil {
				return Value{}, err
			}
			if r.isMember(args[0]) {
				return None, r.memberSet(args[0], args[1], args[2])
			}
			if r.isNativeAttr(args[0]) {
				return None, r.nativeAttrSet(args[0], args[1], args[2], false)
			}
			return None, r.attrDescSet(args[0], args[1], args[2], false)
		})
		defType(t, "__delete__", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("__delete__", args, 2, 2); err != nil {
				return Value{}, err
			}
			if r.isMember(args[0]) {
				return None, r.memberDelete(args[0], args[1])
			}
			if r.isNativeAttr(args[0]) {
				return None, r.nativeAttrSet(args[0], args[1], None, true)
			}
			return None, r.attrDescSet(args[0], args[1], None, true)
		})
		defType(t, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
			if r.isMember(args[0]) {
				return getattrReduce(r, r.descFn(args[0], 1), r.memberName(args[0]))
			}
			if r.isNativeAttr(args[0]) {
				return getattrReduce(r, r.descFn(args[0], 1), r.nativeAttrName(args[0]))
			}
			n, t, _ := r.attrDescEntry(args[0])
			return getattrReduce(r, typeValue(t), n)
		})
	}
	defType(tyBuiltin, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		f := args[0]
		if f.Kind == model.KMeth {
			return getattrReduce(r, r.methSelf(f), builtins[r.methFunc(f).Payload].name)
		}
		if d := descOf(f.Payload); d.entry != nil && d.entry.kind == teNew {
			return getattrReduce(r, typeValue(d.objclass), "__new__")
		}
		return r.newStr(builtins[f.Payload].name)
	})
	defType(tyMethodWrapperID(), "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		return getattrReduce(r, r.methSelf(args[0]), builtins[r.methFunc(args[0]).Payload].name)
	})
	defType(tyMethod, "__reduce__", func(r *Runtime, args []Value) (Value, error) {
		n, err := r.getAttr(r.methFunc(args[0]), "__name__")
		if err != nil {
			return Value{}, err
		}
		return getattrReduce(r, r.methSelf(args[0]), r.m.ReadString(mem.Ref(n.Payload)))
	})
}

func tyMethodWrapperID() int { return typeIDs["method-wrapper"] }

// selfCheck refuses a call of a builtin type's method on a value it does not apply to, as
// method_descriptor and wrapper_descriptor calls do: its implementation reads self as its type's.
func (r *Runtime) selfCheck(id uint64, args []Value) error {
	if int(id) >= len(builtinDescs) {
		return nil
	}
	d := builtinDescs[id]
	if d.entry != nil {
		switch d.entry.kind {
		case teMethod, teWrapper:
			if len(args) == 0 {
				return raise("TypeError", "unbound method %s.%s() needs an argument", types[d.objclass].name, d.entry.name)
			}
			if r.typeOf(args[0]) != d.objclass && !r.instanceOfType(args[0], d.objclass) {
				return raise("TypeError", "descriptor '%s' for '%s' objects doesn't apply to a '%s' object", d.entry.name, types[d.objclass].name, r.typeName(args[0]))
			}
		case teClassMethod:
			if len(args) == 0 {
				return raise("TypeError", "descriptor '%s' of '%s' object needs an argument", d.entry.name, types[d.objclass].name)
			}
			if !isClass(args[0]) {
				return raise("TypeError", "descriptor '%s' for type '%s' needs a type, not a '%s' as arg 2", d.entry.name, types[d.objclass].name, r.typeName(args[0]))
			}
			if !r.isSubclass(args[0], typeValue(d.objclass)) {
				return raise("TypeError", "descriptor '%s' requires a subtype of '%s' but received '%s'", d.entry.name, types[d.objclass].name, r.className(args[0]))
			}
		}
		return nil
	}
	if ks := builtinKinds[id]; len(ks) > 0 {
		if len(args) == 0 {
			return raise("TypeError", "unbound method %s() needs an argument", builtins[id].name)
		}
		if !slices.Contains(ks, args[0].Kind) && !slices.Contains(ks, r.unwrap(args[0]).Kind) {
			return raise("TypeError", "descriptor '%s' doesn't apply to a '%s' object", builtins[id].name, r.typeName(args[0]))
		}
	}
	return nil
}
