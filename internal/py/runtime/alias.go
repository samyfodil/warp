package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// types.GenericAlias (list[int]) and types.UnionType (int | None): docs/56 §7.11, ported from
// CPython 3.12's genericaliasobject.c and unionobject.c (§7.48). Both are a RecAlias record: its
// origin (None for a union), its arguments (a tuple), its parameters (None until first computed)
// and whether it is starred (*tuple[int]). A GenericAlias may be subclassed, the instance carrying
// the alias as its builtin value; one forwards every attribute but a few to its origin.

const (
	alOrigin = iota
	alArgs
	alParams
	alStarred
)

// aliasable are the builtin types whose subscript is a GenericAlias (PEP 585).
var aliasable = map[int]bool{tyList: true, tyDict: true, tyTuple: true, tySet: true, tyFrozenset: true, tyType: true}

// gaAttrExceptions are the attributes a GenericAlias answers itself; it forwards any other to its
// origin.
var gaAttrExceptions = map[string]bool{"__class__": true, "__bases__": true, "__origin__": true, "__args__": true,
	"__unpacked__": true, "__parameters__": true, "__typing_unpacked_tuple_args__": true, "__mro_entries__": true,
	"__reduce_ex__": true, "__reduce__": true, "__copy__": true, "__deepcopy__": true}

var tyGenericAlias, tyUnionType int

func (r *Runtime) newAlias(kind uint64, origin Value, args []Value) (Value, error) {
	return r.newAliasStarred(kind, origin, args, false)
}

func (r *Runtime) newAliasStarred(kind uint64, origin Value, args []Value, starred bool) (Value, error) {
	t, err := r.newTuple(args)
	if err != nil {
		return Value{}, err
	}
	ref, err := r.newRecord(model.RecAlias, origin, t, None, rawInt(int64(b2i(starred))))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: kind, Payload: uint64(ref)}), nil
}

func (r *Runtime) aliasOrigin(v Value) Value    { return r.field(mem.Ref(v.Payload), alOrigin) }
func (r *Runtime) aliasArgsTuple(v Value) Value { return r.field(mem.Ref(v.Payload), alArgs) }
func (r *Runtime) aliasStarred(v Value) bool    { return r.intField(mem.Ref(v.Payload), alStarred) != 0 }
func (r *Runtime) aliasArgs(v Value) []Value    { return r.tupleItems(r.aliasArgsTuple(v)) }

// isAlias reports a GenericAlias, or an instance of a subclass of it.
func (r *Runtime) isAlias(v Value) bool { return r.unwrap(v).Kind == model.KAlias }

// subscriptAlias is origin[key]: a tuple key is the arguments, anything else the one argument.
func (r *Runtime) subscriptAlias(origin, key Value) (Value, error) {
	args := []Value{key}
	if key.Kind == model.KTuple {
		args = r.tupleItems(key)
	}
	return r.newAlias(model.KAlias, origin, args)
}

func isTypeLike(v Value) bool {
	switch v.Kind {
	case model.KType, model.KClass, model.KAlias, model.KUnion:
		return true
	}
	return false
}

// unionable is what | may join into a types.UnionType: None, a type, an alias, a union or a
// TypeAliasType.
func (r *Runtime) unionable(v Value) bool {
	return v.Kind == model.KNone || isTypeLike(v) || r.isAlias(v) || r.isTypeAliasType(v)
}

// union is a | b over types and None: the members flattened, repeats dropped.
func (r *Runtime) union(a, b Value) (Value, bool, error) {
	if !r.unionable(a) || !r.unionable(b) || a.Kind != model.KUnion && b.Kind != model.KUnion && !isTypeLike(a) && !isTypeLike(b) && !r.isAlias(a) && !r.isAlias(b) && !r.isTypeAliasType(a) && !r.isTypeAliasType(b) {
		return Value{}, false, nil
	}
	v, err := r.makeUnion([]Value{a, b})
	return v, true, err
}

// makeUnion is the union of members, flattened and deduplicated: the one member when one is left.
func (r *Runtime) makeUnion(xs []Value) (Value, error) {
	var members []Value
	add := func(v Value) error {
		if v.Kind == model.KNone {
			v = typeValue(tyNone)
		}
		if v.Kind == model.KUnion {
			for _, m := range r.aliasArgs(v) {
				if err := addUnique(r, &members, m); err != nil {
					return err
				}
			}
			return nil
		}
		return addUnique(r, &members, v)
	}
	for _, x := range xs {
		if err := add(x); err != nil {
			return Value{}, err
		}
	}
	if len(members) == 1 {
		return members[0], nil
	}
	return r.newAlias(model.KUnion, None, members)
}

func addUnique(r *Runtime, xs *[]Value, v Value) error {
	for _, x := range *xs {
		if eq, err := r.equal(x, v); err != nil || eq {
			return err
		}
	}
	*xs = append(*xs, v)
	return nil
}

// typeRepr is typing's _type_repr and genericaliasobject.c's ga_repr_item: ... as itself, an alias
// by its repr, a class or function by its module and qualified name (no module for builtins),
// anything else by repr.
func (r *Runtime) typeRepr(v Value) string {
	switch v.Kind {
	case model.KType:
		if m, ok := typeModules[types[v.Payload].name]; ok {
			return m + "." + types[v.Payload].name
		}
		return types[v.Payload].name
	case model.KEllipsis:
		return "..."
	case model.KAlias, model.KUnion:
		return r.repr(v)
	case model.KList:
		parts := make([]string, 0)
		for _, x := range r.seqItems(v) {
			parts = append(parts, r.typeRepr(x))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	if r.isAlias(v) {
		return r.repr(v)
	}
	// ga_repr_item: whatever has __origin__ and __args__ looks like a generic alias (typing's
	// Unpack[Ts], List[int]), shown by its repr.
	if o, err := r.getAttr(v, "__origin__"); err == nil {
		r.hold(o)
		if a, err := r.getAttr(v, "__args__"); err == nil {
			r.hold(a)
			return r.repr(v)
		}
	}
	qual, err1 := r.getAttr(v, "__qualname__")
	r.hold(qual)
	mod, err2 := r.getAttr(v, "__module__")
	if err1 == nil && err2 == nil && qual.Kind == value.KindString && mod.Kind == value.KindString {
		if m := r.m.ReadString(mem.Ref(mod.Payload)); m != "builtins" {
			return m + "." + r.m.ReadString(mem.Ref(qual.Payload))
		}
		return r.m.ReadString(mem.Ref(qual.Payload))
	}
	return r.repr(v)
}

func (r *Runtime) seqItems(v Value) []Value {
	xs, _ := r.items(v)
	return xs
}

func (r *Runtime) aliasRepr(v Value) string {
	parts := make([]string, 0)
	for _, a := range r.aliasArgs(v) {
		switch {
		case v.Kind == model.KUnion && a == typeValue(tyNone):
			parts = append(parts, "None")
		default:
			parts = append(parts, r.typeRepr(a))
		}
	}
	if v.Kind == model.KUnion {
		return strings.Join(parts, " | ")
	}
	if len(parts) == 0 {
		parts = []string{"()"}
	}
	s := r.typeRepr(r.aliasOrigin(v)) + "[" + strings.Join(parts, ", ") + "]"
	if r.aliasStarred(v) {
		return "*" + s
	}
	return s
}

// aliasEqual is == on two aliases: the same kind, starring, origin and arguments; two unions with
// the same members in any order.
func (r *Runtime) aliasEqual(a, b Value) (bool, error) {
	if a.Kind != b.Kind {
		return false, nil
	}
	if a.Kind == model.KUnion {
		x, y := r.aliasArgs(a), r.aliasArgs(b)
		for _, pair := range [][2][]Value{{x, y}, {y, x}} {
			for _, m := range pair[0] {
				found := false
				for _, n := range pair[1] {
					if eq, err := r.equal(m, n); err != nil {
						return false, err
					} else if eq {
						found = true
						break
					}
				}
				if !found {
					return false, nil
				}
			}
		}
		return true, nil
	}
	if r.aliasStarred(a) != r.aliasStarred(b) {
		return false, nil
	}
	if eq, err := r.equal(r.aliasOrigin(a), r.aliasOrigin(b)); err != nil || !eq {
		return false, err
	}
	return r.equal(r.aliasArgsTuple(a), r.aliasArgsTuple(b))
}

// aliasHash is ga_hash (hash(origin) ^ hash(args)) or a union's (its members' frozenset's).
func (r *Runtime) aliasHash(v Value) (uint64, error) {
	if v.Kind == model.KUnion {
		s, err := r.makeSet(r.aliasArgsTuple(v))
		if err != nil {
			return 0, err
		}
		return r.frozensetHash(mem.Ref(s.Payload)), nil
	}
	h1, err := r.hash(r.aliasOrigin(v))
	if err != nil {
		return 0, err
	}
	h2, err := r.hash(r.aliasArgsTuple(v))
	return h1 ^ h2, err
}

// aliasParams is __parameters__: the type variables among the arguments and their parameters, in
// order, each once (_Py_make_parameters).
func (r *Runtime) aliasParams(v Value) (Value, error) {
	ref := mem.Ref(v.Payload)
	if p := r.field(ref, alParams); p.Kind != model.KNone {
		return p, nil
	}
	var params []Value
	addParam := func(x Value) {
		for _, p := range params {
			if p == x {
				return
			}
		}
		params = append(params, x)
	}
	var collect func(args []Value) error
	collect = func(args []Value) error {
		for _, t := range args {
			if t.Kind == model.KType || t.Kind == model.KClass {
				continue
			}
			if t.Kind == model.KTuple || t.Kind == model.KList {
				if err := collect(r.seqItems(t)); err != nil {
					return err
				}
				continue
			}
			if _, err := r.getAttr(t, "__typing_subst__"); err == nil {
				addParam(t)
				continue
			} else if !isAttributeError(err) {
				return err
			}
			sub, err := r.getAttr(t, "__parameters__")
			if err != nil {
				if isAttributeError(err) {
					continue
				}
				return err
			}
			r.hold(sub)
			if sub.Kind == model.KTuple {
				for _, x := range r.tupleItems(sub) {
					addParam(x)
				}
			}
		}
		return nil
	}
	if err := collect(r.aliasArgs(v)); err != nil {
		return Value{}, err
	}
	t, err := r.newTuple(params)
	if err != nil {
		return Value{}, err
	}
	r.setField(ref, alParams, t)
	return t, nil
}

func isAttributeError(err error) bool {
	pe, ok := err.(*PyError)
	return ok && pe.Type == "AttributeError"
}

// unpackArgs expands *tuple[...] arguments of a fixed length (_unpack_args).
func (r *Runtime) unpackArgs(item Value) ([]Value, error) {
	var items []Value
	if item.Kind == model.KTuple {
		items = r.tupleItems(item)
	} else {
		items = []Value{item}
	}
	var out []Value
	for _, x := range items {
		if !isTypeLike(x) || x.Kind != model.KType && x.Kind != model.KClass {
			sub, err := r.getAttr(x, "__typing_unpacked_tuple_args__")
			r.hold(sub)
			if err == nil && sub.Kind == model.KTuple {
				xs := r.tupleItems(sub)
				if len(xs) == 0 || xs[len(xs)-1].Kind != model.KEllipsis {
					out = append(out, xs...)
					continue
				}
			} else if err != nil && !isAttributeError(err) {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// substParams is _Py_subs_parameters: the arguments of alias self with item substituted for its
// parameters.
func (r *Runtime) substParams(self Value, args []Value, params []Value, item Value) ([]Value, error) {
	if len(params) == 0 {
		return nil, raise("TypeError", "%s is not a generic class", r.repr(self))
	}
	argitems, err := r.unpackArgs(item)
	if err != nil {
		return nil, err
	}
	for _, p := range params {
		prepare, err := r.getAttr(p, "__typing_prepare_subst__")
		if err != nil {
			if isAttributeError(err) {
				continue
			}
			return nil, err
		}
		t, err := r.newTuple(argitems)
		if err != nil {
			return nil, err
		}
		res, err := r.call(prepare, []Value{self, t})
		if err != nil {
			return nil, err
		}
		r.hold(res)
		if argitems, err = r.items(res); err != nil {
			return nil, err
		}
	}
	if len(argitems) != len(params) {
		which := "few"
		if len(argitems) > len(params) {
			which = "many"
		}
		return nil, raise("TypeError", "Too %s arguments for %s; actual %d, expected %d", which, r.repr(self), len(argitems), len(params))
	}
	index := func(x Value) int {
		for i, p := range params {
			if p == x {
				return i
			}
		}
		return -1
	}
	var out []Value
	for _, arg := range args {
		if arg.Kind == model.KType || arg.Kind == model.KClass {
			out = append(out, arg)
			continue
		}
		unpack := false
		if u, err := r.getAttr(arg, "__typing_is_unpacked_typevartuple__"); err == nil {
			if unpack, err = r.truth(u); err != nil {
				return nil, err
			}
		}
		if subst, err := r.getAttr(arg, "__typing_subst__"); err == nil {
			i := index(arg)
			if i < 0 {
				out = append(out, arg)
				continue
			}
			if arg, err = r.call(subst, []Value{argitems[i]}); err != nil {
				return nil, err
			}
			r.hold(arg)
		} else if !isAttributeError(err) {
			return nil, err
		} else if arg, err = r.substTvars(arg, params, argitems); err != nil {
			return nil, err
		} else {
			r.hold(arg)
		}
		if unpack && arg.Kind == model.KTuple {
			out = append(out, r.tupleItems(arg)...)
		} else {
			out = append(out, arg)
		}
	}
	return out, nil
}

// substTvars is subs_tvars: obj with the parameters it has replaced by their arguments.
func (r *Runtime) substTvars(obj Value, params, argitems []Value) (Value, error) {
	sub, err := r.getAttr(obj, "__parameters__")
	if err != nil {
		if isAttributeError(err) {
			return obj, nil
		}
		return Value{}, err
	}
	if sub.Kind != model.KTuple || r.tupleLen(mem.Ref(sub.Payload)) == 0 {
		return obj, nil
	}
	var subargs []Value
	for _, p := range r.tupleItems(sub) {
		for i, q := range params {
			if q == p {
				a := argitems[i]
				if r.isTypeVarTuple(q) && a.Kind == model.KTuple {
					subargs = append(subargs, r.tupleItems(a)...)
				} else {
					subargs = append(subargs, a)
				}
				break
			}
		}
	}
	t, err := r.newTuple(subargs)
	if err != nil {
		return Value{}, err
	}
	return r.getItem(obj, t)
}

// aliasGetItem is alias[item]: the alias with its parameters substituted; a union of the
// substituted members.
func (r *Runtime) aliasGetItem(self, item Value) (Value, error) {
	v := r.unwrap(self)
	params, err := r.aliasParams(v)
	if err != nil {
		return Value{}, err
	}
	args, err := r.substParams(self, r.aliasArgs(v), r.tupleItems(params), item)
	if err != nil {
		return Value{}, err
	}
	if v.Kind == model.KUnion {
		res := args[0]
		for _, a := range args[1:] {
			if res, err = r.binary(bytecode.OpPyOr, res, a); err != nil {
				return Value{}, err
			}
			r.hold(res)
		}
		return res, nil
	}
	return r.newAliasStarred(model.KAlias, r.aliasOrigin(v), args, r.aliasStarred(v))
}

// aliasAttr answers a GenericAlias's or union's own attributes.
func (r *Runtime) aliasAttr(v Value, name string) (Value, bool, error) {
	switch name {
	case "__origin__":
		if v.Kind == model.KUnion {
			return Value{}, false, nil
		}
		return r.aliasOrigin(v), true, nil
	case "__args__":
		return r.aliasArgsTuple(v), true, nil
	case "__parameters__":
		p, err := r.aliasParams(v)
		return p, true, err
	case "__unpacked__":
		if v.Kind == model.KUnion {
			return Value{}, false, nil
		}
		return Bool(r.aliasStarred(v)), true, nil
	case "__typing_unpacked_tuple_args__":
		if v.Kind == model.KUnion {
			return Value{}, false, nil
		}
		if r.aliasStarred(v) && r.aliasOrigin(v) == typeValue(tyTuple) {
			return r.aliasArgsTuple(v), true, nil
		}
		return None, true, nil
	case "__class__":
		if v.Kind == model.KUnion {
			return typeValue(tyUnionType), true, nil
		}
		return typeValue(tyGenericAlias), true, nil
	}
	return Value{}, false, nil
}

// aliasForwards reports a GenericAlias attribute read on its origin instead (ga_getattro).
func aliasForwards(name string) bool { return !gaAttrExceptions[name] }

func aliasMethods() {
	tyGenericAlias, tyUnionType = typeIDs["GenericAlias"], typeIDs["UnionType"]
	typeModules["GenericAlias"], typeModules["UnionType"] = "types", "types"
	valueBases[tyGenericAlias] = true
	typeKinds[tyGenericAlias], typeKinds[tyUnionType] = model.KAlias, model.KUnion
	both := func(name string, kinds []uint64, fn func(r *Runtime, args []Value) (Value, error)) {
		defType(tyGenericAlias, name, fn)
		for _, k := range kinds {
			methods[methodKey{k, name}] = typeMethods[typeKey{tyGenericAlias, name}]
		}
	}
	ga := []uint64{model.KAlias}
	gu := []uint64{model.KAlias, model.KUnion}
	defType(tyGenericAlias, "__new__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 3 {
			return Value{}, raise("TypeError", "GenericAlias expected 2 arguments, got %d", max(len(args)-1, 0))
		}
		v, err := r.subscriptAlias(args[1], args[2])
		if err != nil || args[0] == typeValue(tyGenericAlias) {
			return v, err
		}
		return r.newInstance(args[0], v)
	})
	both("__getitem__", gu, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__getitem__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.aliasGetItem(args[0], args[1])
	})
	both("__repr__", gu, func(r *Runtime, args []Value) (Value, error) {
		return r.newStr(r.aliasRepr(r.unwrap(args[0])))
	})
	both("__mro_entries__", ga, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__mro_entries__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.aliasOrigin(r.unwrap(args[0]))})
	})
	both("__instancecheck__", ga, func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "isinstance() argument 2 cannot be a parameterized generic")
	})
	both("__subclasscheck__", ga, func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "issubclass() argument 2 cannot be a parameterized generic")
	})
	both("__reduce__", ga, func(r *Runtime, args []Value) (Value, error) {
		v := r.unwrap(args[0])
		t, err := r.newTuple([]Value{r.aliasOrigin(v), r.aliasArgsTuple(v)})
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.classOf(args[0]), t})
	})
	both("__dir__", ga, func(r *Runtime, args []Value) (Value, error) {
		d, err := r.dirOf(r.aliasOrigin(r.unwrap(args[0])))
		if err != nil {
			return Value{}, err
		}
		names := r.seqItems(d)
		for n := range gaAttrExceptions {
			s, err := r.newStr(n)
			if err != nil {
				return Value{}, err
			}
			names = append(names, s)
		}
		return r.newList(names)
	})
	both("__iter__", ga, func(r *Runtime, args []Value) (Value, error) {
		v := r.unwrap(args[0])
		starred, err := r.newAliasStarred(model.KAlias, r.aliasOrigin(v), r.aliasArgs(v), true)
		if err != nil {
			return Value{}, err
		}
		l, err := r.newList([]Value{starred})
		if err != nil {
			return Value{}, err
		}
		return r.getIter(l)
	})
	both("__call__", ga, func(r *Runtime, args []Value) (Value, error) { return r.aliasCall(args[0], args[1:], nil, nil) })
	both("__eq__", gu, func(r *Runtime, args []Value) (Value, error) {
		a, b := r.unwrap(args[0]), r.unwrap(args[1])
		if a.Kind != b.Kind || !isTypeLike(a) || a.Kind != model.KAlias && a.Kind != model.KUnion {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		eq, err := r.aliasEqual(a, b)
		return Bool(eq), err
	})
	both("__hash__", gu, func(r *Runtime, args []Value) (Value, error) {
		h, err := r.aliasHash(r.unwrap(args[0]))
		return Int(int64(h >> 2)), err
	})
	for _, name := range []string{"__or__", "__ror__"} {
		both(name, gu, func(r *Runtime, args []Value) (Value, error) {
			a, b := args[0], args[1]
			if name == "__ror__" {
				a, b = b, a
			}
			if !r.unionable(a) || !r.unionable(b) {
				return Value{Kind: model.KNotImplemented, Payload: 0}, nil
			}
			return r.makeUnion([]Value{a, b})
		})
	}
}

// aliasCall is alias(...): its origin called, the result told its __orig_class__ when it can be.
func (r *Runtime) aliasCall(self Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	obj, err := r.callKw(r.aliasOrigin(r.unwrap(self)), pos, kwn, kwv)
	if err != nil {
		return Value{}, err
	}
	r.hold(obj)
	if err := r.setAttr(obj, "__orig_class__", self); err != nil {
		if pe, ok := err.(*PyError); !ok || pe.Type != "AttributeError" && pe.Type != "TypeError" {
			return Value{}, err
		}
	}
	return obj, nil
}
