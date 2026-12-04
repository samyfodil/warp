package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// Dict views (docs/56 §7.42): keys(), values() and items() return live views of the dict. Keys and
// items views are set-like: comparisons and |, &, -, ^ treat them as the sets of their elements.

const (
	viewKeys = iota
	viewValues
	viewItems
)

var viewNames = [...]string{"dict_keys", "dict_values", "dict_items"}
var viewIterNames = [...]string{"dict_keyiterator", "dict_valueiterator", "dict_itemiterator"}
var viewRevIterNames = [...]string{"dict_reversekeyiterator", "dict_reversevalueiterator", "dict_reverseitemiterator"}

// newDictView is a view of d, a dict or an instance of a dict subclass: the view holds the instance
// too, as dv_dict does, so an iterator over it keeps the instance alive.
func (r *Runtime) newDictView(d Value, mode int) (Value, error) {
	fields := []Value{d, rawInt(int64(mode))}
	if base, ok := r.baseOf(d); ok {
		fields = []Value{base, rawInt(int64(mode)), d}
	}
	ref, err := r.newRecord(model.RecDictView, fields...)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KDictView, Payload: uint64(ref)}), nil
}

// viewMapping is the dict v is a view of, the subclass instance when it is one.
func (r *Runtime) viewMapping(v Value) Value {
	if ref := mem.Ref(v.Payload); r.nfields(ref) > 2 {
		return r.field(ref, 2)
	}
	return r.viewDictValue(v)
}

func (r *Runtime) viewDictValue(v Value) Value { return r.field(mem.Ref(v.Payload), 0) }
func (r *Runtime) viewDict(v Value) mem.Ref    { return mem.Ref(r.viewDictValue(v).Payload) }
func (r *Runtime) viewMode(v Value) int        { return int(r.intField(mem.Ref(v.Payload), 1)) }

// isSetView reports a keys or items view, which behaves as a set.
func (r *Runtime) isSetView(v Value) bool {
	return v.Kind == model.KDictView && r.viewMode(v) != viewValues
}

// viewEntry is what a view yields for the dict entry at i: its key, its value, or the pair.
func (r *Runtime) viewEntry(mode int, entries mem.Ref, i int) (Value, error) {
	switch mode {
	case viewKeys:
		return r.recKey(entries, i), nil
	case viewValues:
		return r.recVal(entries, i), nil
	}
	return r.newTuple([]Value{r.recKey(entries, i), r.recVal(entries, i)})
}

// nextView advances an iterator over a view, as one over the dict.
func (r *Runtime) nextView(view Value, pos int, advance func(int), took func() error) (Value, bool, error) {
	d := r.viewDict(view)
	entries := r.dictEntries(d)
	for ; pos < r.dictUsed(d); pos++ {
		if k := r.recKey(entries, pos); k.Kind != 0 {
			if err := took(); err != nil {
				return Value{}, false, err
			}
			advance(pos + 1)
			v, err := r.viewEntry(r.viewMode(view), entries, pos)
			return v, err == nil, err
		}
	}
	advance(pos)
	return Value{}, false, nil
}

// nextViewReversed is nextView from the end.
func (r *Runtime) nextViewReversed(view Value, pos int, advance func(int), took func() error) (Value, bool, error) {
	d := r.viewDict(view)
	for pos = min(pos, r.dictUsed(d)); pos > 0; pos-- {
		if k := r.recKey(r.dictEntries(d), pos-1); k.Kind != 0 {
			if err := took(); err != nil {
				return Value{}, false, err
			}
			advance(pos - 1)
			v, err := r.viewEntry(r.viewMode(view), r.dictEntries(d), pos-1)
			return v, err == nil, err
		}
	}
	advance(0)
	return Value{}, false, nil
}

func (r *Runtime) viewContains(view, item Value) (bool, error) {
	d := r.viewDict(view)
	switch r.viewMode(view) {
	case viewKeys:
		_, ok, err := r.dictGet(d, item)
		return ok, err
	case viewItems:
		if item.Kind != model.KTuple || r.tupleLen(mem.Ref(item.Payload)) != 2 {
			return false, nil
		}
		v, ok, err := r.dictGet(d, r.tupleAt(mem.Ref(item.Payload), 0))
		if err != nil || !ok {
			return false, err
		}
		return r.equal(v, r.tupleAt(mem.Ref(item.Payload), 1))
	}
	_, vals := r.dictRecords(d)
	for _, v := range vals {
		if eq, err := r.equal(v, item); err != nil || eq {
			return eq, err
		}
	}
	return false, nil
}

func (r *Runtime) writeViewRepr(sb *strings.Builder, view Value, open map[mem.Ref]bool) error {
	sb.WriteString(viewNames[r.viewMode(view)] + "([")
	keys, vals := r.dictRecords(r.viewDict(view))
	for i := range keys {
		if i > 0 {
			sb.WriteString(", ")
		}
		var err error
		switch r.viewMode(view) {
		case viewKeys:
			err = r.writeRepr(sb, keys[i], open)
		case viewValues:
			err = r.writeRepr(sb, vals[i], open)
		default:
			sb.WriteString("(")
			if err = r.writeRepr(sb, keys[i], open); err == nil {
				sb.WriteString(", ")
				err = r.writeRepr(sb, vals[i], open)
			}
			sb.WriteString(")")
		}
		if err != nil {
			return err
		}
	}
	sb.WriteString("])")
	return nil
}

// asSet is a set-like operand as a set: a set as itself, a keys or items view as the set of its
// elements; ok is false for anything else.
func (r *Runtime) asSet(v Value) (Value, bool, error) {
	switch {
	case isAnySet(v):
		return v, true, nil
	case r.isSetView(v):
		s, err := r.makeSet(v)
		return s, true, err
	}
	return Value{}, false, nil
}

// viewCompare is a comparison with a view operand: keys and items views compare as sets, a values
// view equals only itself. ok is false when the operands are not a view comparison.
func (r *Runtime) viewCompare(op bytecode.Op, a, b Value) (bool, bool, error) {
	if a.Kind != model.KDictView && b.Kind != model.KDictView {
		return false, false, nil
	}
	sa, okA, err := r.asSet(a)
	if err != nil {
		return false, true, err
	}
	sb, okB, err := r.asSet(b)
	if err != nil {
		return false, true, err
	}
	if !okA || !okB {
		switch op {
		case bytecode.OpPyEq:
			return a == b, true, nil
		case bytecode.OpPyNe:
			return a != b, true, nil
		}
		return false, true, raise("TypeError", "'%s' not supported between instances of '%s' and '%s'", binNames[op], r.typeName(a), r.typeName(b))
	}
	switch op {
	case bytecode.OpPyEq, bytecode.OpPyNe:
		eq, err := r.equal(sa, sb)
		return eq == (op == bytecode.OpPyEq), true, err
	}
	res, err := r.setCompare(map[bytecode.Op]string{bytecode.OpPyLt: "<", bytecode.OpPyLe: "<=", bytecode.OpPyGt: ">", bytecode.OpPyGe: ">="}[op], sa, sb)
	return res, true, err
}

// viewBinary is |, &, - or ^ with a keys or items view on either side: both operands as sets (the
// other may be any iterable), the result a set. ok is false when it does not apply.
func (r *Runtime) viewBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	name, setOp := map[bytecode.Op]string{bytecode.OpPyOr: "|", bytecode.OpPyAnd: "&", bytecode.OpPySub: "-", bytecode.OpPyXor: "^"}[op]
	if !setOp || !r.isSetView(a) && !r.isSetView(b) {
		return Value{}, false, nil
	}
	sa, err := r.makeSet(a)
	if err != nil {
		return Value{}, true, err
	}
	sb, err := r.makeSet(b)
	if err != nil {
		return Value{}, true, err
	}
	v, err := r.setBinary(name, sa, sb, false)
	return v, true, err
}

func dictViewMethods() {
	for mode, name := range []string{"keys", "values", "items"} {
		mode := mode
		def(name, model.KDict, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 0, 0); err != nil {
				return Value{}, err
			}
			return r.newDictView(args[0], mode)
		})
		builtins[methods[methodKey{model.KDict, name}]].instSelf = true
	}
	def("isdisjoint", model.KDictView, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("isdisjoint", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		xs, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		for _, x := range xs {
			if in, err := r.viewContains(args[0], x); err != nil || in {
				return Bool(false), err
			}
		}
		return Bool(true), nil
	})
}
