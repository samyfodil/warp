package runtime

import (
	"slices"
	"sort"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// A builtin type's __mro__, __bases__ and __dict__ (docs/56 §7.27): its dict holds its methods and
// the dunders its values implement, each a builtin that runs the operation.

// slotDunders lists the dunders a builtin type's values implement, as its __dict__ names them.
var slotDunders = func() map[int][]string {
	cmp := []string{"__eq__", "__ne__", "__lt__", "__le__", "__gt__", "__ge__", "__repr__", "__hash__"}
	seq := append([]string{"__len__", "__iter__", "__contains__", "__getitem__"}, cmp...)
	num := append([]string{"__add__", "__sub__", "__mul__", "__truediv__", "__floordiv__", "__mod__", "__pow__",
		"__neg__", "__pos__", "__abs__", "__bool__"}, cmp...)
	bits := []string{"__and__", "__or__", "__xor__", "__lshift__", "__rshift__", "__invert__", "__index__", "__int__", "__float__"}
	mut := []string{"__setitem__", "__delitem__"}
	// A set is sized, iterable and a container, but takes no subscript.
	unordered := slices.DeleteFunc(slices.Clone(seq), func(d string) bool { return d == "__getitem__" })
	return map[int][]string{
		tyList:      append(append(append([]string{}, seq...), mut...), "__add__", "__mul__", "__reversed__", "__iadd__", "__imul__"),
		tyTuple:     append(append([]string{}, seq...), "__add__", "__mul__"),
		tyStr:       append(append([]string{}, seq...), "__add__", "__mul__", "__mod__", "__str__"),
		tyBytes:     append(append([]string{}, seq...), "__add__", "__mul__", "__mod__"),
		tyBytearray: append(append(append([]string{}, seq...), mut...), "__add__", "__mul__", "__mod__"),
		tyDict:      append(append(append([]string{}, seq...), mut...), "__reversed__", "__or__"),
		tySet:       append(append([]string{}, unordered...), "__or__", "__and__", "__sub__", "__xor__"),
		tyFrozenset: append(append([]string{}, unordered...), "__or__", "__and__", "__sub__", "__xor__"),
		tyRange:     append(append([]string{}, seq...), "__reversed__", "__bool__"),
		tyInt:       append(append([]string{}, num...), bits...),
		tyBool:      append(append([]string{}, num...), bits...),
		tyFloat:     append(append([]string{}, num...), "__int__", "__float__"),
		tyComplex:   append([]string{}, num...),
		tyBuiltin:   {"__call__", "__repr__"},
		tyFunction:  {"__call__", "__repr__"},
		tyMethod:    {"__call__", "__repr__"},
		tyGenerator: {"__iter__", "__next__", "__repr__"},
		tyIterator:  {"__iter__", "__next__"},
	}
}()

// iterDunders are what the iterator types CPython names but does not bind (list_iterator...) hold.
var iterDunders = []string{"__iter__", "__next__"}

// mutableTypes have __hash__ None in their dict, as CPython's mutable builtins do.
var mutableTypes = map[int]bool{tyList: true, tyDict: true, tySet: true, tyBytearray: true}

// dundersOf lists the slot dunders a builtin type's dict holds.
func dundersOf(id int) []string {
	if ds, ok := slotDunders[id]; ok {
		return ds
	}
	if hiddenTypes[types[id].name] {
		return iterDunders
	}
	return nil
}

var dunderOps = map[string]bytecode.Op{"__add__": bytecode.OpPyAdd, "__sub__": bytecode.OpPySub, "__mul__": bytecode.OpPyMul,
	"__truediv__": bytecode.OpPyTrueDiv, "__floordiv__": bytecode.OpPyFloorDiv, "__mod__": bytecode.OpPyMod,
	"__pow__": bytecode.OpPyPow, "__and__": bytecode.OpPyAnd, "__or__": bytecode.OpPyOr, "__xor__": bytecode.OpPyXor,
	"__lshift__": bytecode.OpPyLShift, "__rshift__": bytecode.OpPyRShift}

var cmpSlotOps = map[string]bytecode.Op{"__eq__": bytecode.OpPyEq, "__ne__": bytecode.OpPyNe, "__lt__": bytecode.OpPyLt,
	"__le__": bytecode.OpPyLe, "__gt__": bytecode.OpPyGt, "__ge__": bytecode.OpPyGe}

// dunderIDs maps each type's slot dunder to the builtin that runs it, one per type as CPython's slot
// wrappers are (pprint dispatches on type(x).__repr__); the hidden iterator types share type -1's.
var dunderIDs = map[typeKey]int{}

func dunderID(t int, name string) int {
	if _, ok := slotDunders[t]; !ok {
		t = -1
	}
	return dunderIDs[typeKey{t, name}]
}

func lazyInit108() {
	byType := map[int][]string{-1: iterDunders}
	for t, names := range slotDunders {
		byType[t] = names
	}
	ts := make([]int, 0, len(byType))
	for t := range byType {
		ts = append(ts, t)
	}
	sort.Ints(ts)
	for _, t := range ts {
		for _, n := range byType[t] {
			t, name := t, n
			dunderIDs[typeKey{t, name}] = len(builtins)
			builtins = append(builtins, builtin{name: name, owner: ownerType, fn: func(r *Runtime, args []Value) (Value, error) {
				return r.slotCall(t, name, args)
			}})
		}
	}
}

// typeDict is a builtin type's __dict__: its methods and slot dunders, sorted.
func (r *Runtime) typeDict(id int) (Value, error) {
	if d, ok, err := r.typeDictOf(id); ok {
		return d, err
	}
	names := map[string]Value{}
	if kind, ok := typeKinds[id]; ok {
		for key, bid := range methods {
			if key.kind == kind {
				names[key.name] = Value{Kind: model.KBuiltin, Payload: uint64(bid)}
			}
		}
	}
	for key, bid := range typeMethods {
		if key.t == id {
			names[key.name] = Value{Kind: model.KBuiltin, Payload: uint64(bid)}
		}
	}
	for _, n := range dundersOf(id) {
		names[n] = Value{Kind: model.KBuiltin, Payload: uint64(dunderID(id, n))}
	}
	if mutableTypes[id] {
		names["__hash__"] = None
	}
	keys := make([]string, 0, len(names))
	for n := range names {
		keys = append(keys, n)
	}
	sort.Strings(keys)
	d, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	for _, k := range keys {
		if err := r.dictSetStr(mem.Ref(d.Payload), k, names[k]); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}

// typeAttr answers a builtin type's own attributes: its MRO, bases, module, dict and slot dunders.
func (r *Runtime) typeAttr(obj Value, name string) (Value, bool, error) {
	id := int(obj.Payload)
	switch name {
	case "__mro__":
		t, err := r.newTuple(r.linearization(obj))
		return t, true, err
	case "__flags__":
		return Int(int64(r.typeFlags(obj))), true, nil
	case "__bases__":
		if id == tyObject {
			t, err := r.newTuple(nil)
			return t, true, err
		}
		t, err := r.newTuple([]Value{typeValue(types[id].base)})
		return t, true, err
	case "__abstractmethods__":
		return Value{}, true, raise("AttributeError", "__abstractmethods__")
	case "__base__":
		if id == tyObject {
			return None, true, nil
		}
		return typeValue(types[id].base), true, nil
	case "__module__":
		mod := typeModules[types[id].name]
		if mod == "" {
			mod = "builtins"
		}
		s, err := r.newStr(mod)
		return s, true, err
	case "__dict__":
		d, err := r.typeDict(id)
		if err != nil {
			return Value{}, true, err
		}
		p, err := r.newProxy(d)
		return p, true, err
	case "__doc__":
		// type_get_doc makes a builtin type's doc anew from its C string at each read.
		if es, ok := typeEntries[id]; ok {
			for i := range es {
				if es[i].name == "__doc__" && es[i].kind == teStr {
					v, err := r.newStr(es[i].str)
					return v, true, err
				}
			}
		}
		return None, true, nil
	}
	if _, ok := typeEntries[id]; ok {
		return Value{}, false, nil
	}
	if name == "__hash__" && mutableTypes[id] {
		return None, true, nil
	}
	for _, n := range dundersOf(id) {
		if n == name {
			return Value{Kind: model.KBuiltin, Payload: uint64(dunderID(id, n))}, true, nil
		}
	}
	return Value{}, false, nil
}

func init() { lazyInits = append(lazyInits, lazyInit108) }
