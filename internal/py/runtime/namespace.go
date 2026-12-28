package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
)

// types.SimpleNamespace as Objects/namespaceobject.c has it (docs/56 §7.55): attributes from
// keywords, a repr that lists them, equality by __dict__ between namespaces, and no hash.
// sys.implementation is one, so type(sys.implementation) is the type, as importlib relies on.

var namespaceMembers []member

func (r *Runtime) namespaceClass() (Value, error) {
	if c, ok := r.hostClasses["SimpleNamespace"]; ok {
		return c, nil
	}
	c, err := r.goClass("types", "SimpleNamespace", typeValue(tyObject), namespaceMembers, moduleConst{"__hash__", None})
	if err != nil {
		return Value{}, err
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(c)
	r.hostClasses["SimpleNamespace"] = c
	return c, nil
}

// newNamespace is a SimpleNamespace with the attributes given.
func (r *Runtime) newNamespace(attrs ...moduleConst) (Value, error) {
	c, err := r.namespaceClass()
	if err != nil {
		return Value{}, err
	}
	obj, err := r.newObject(c)
	if err != nil {
		return Value{}, err
	}
	for _, a := range attrs {
		if err := r.setAttr(obj, a.name, a.v); err != nil {
			return Value{}, err
		}
	}
	return obj, nil
}

func (r *Runtime) isNamespace(v Value) bool {
	c, err := r.namespaceClass()
	if err != nil {
		return false
	}
	ok, err := r.isinstance(v, c)
	return err == nil && ok
}

func lazyInit46() {
	add := func(name string, id int) { namespaceMembers = append(namespaceMembers, member{name, id}) }
	add("__init__", methodKw("__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, raise("TypeError", "no positional arguments expected")
		}
		for i, k := range kwn {
			if err := r.setAttr(args[0], k, kwv[i]); err != nil {
				return Value{}, err
			}
		}
		return None, nil
	}))
	add("__repr__", methodFn("__repr__", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		name := "namespace"
		if c, err := r.namespaceClass(); err == nil && r.classOf(self) != c {
			name = r.typeName(self)
		}
		if r.reprActive[self] {
			return r.newStr(name + "(...)")
		}
		if r.reprActive == nil {
			r.reprActive = map[Value]bool{}
		}
		r.reprActive[self] = true
		defer delete(r.reprActive, self)
		d, _, err := r.instDict(self, true)
		if err != nil {
			return Value{}, err
		}
		keys, vals := r.dictRecords(d)
		parts := make([]string, 0, len(keys))
		for i, k := range keys {
			ks, ok := r.strValue(k)
			if !ok {
				continue
			}
			s, err := r.toRepr(vals[i])
			if err != nil {
				return Value{}, err
			}
			parts = append(parts, ks+"="+s)
		}
		return r.newStr(name + "(" + strings.Join(parts, ", ") + ")")
	}))
	add("__eq__", methodFn("__eq__", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__eq__", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		if !r.isNamespace(args[1]) {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		a, err := r.instDictValue(args[0])
		if err != nil {
			return Value{}, err
		}
		b, err := r.instDictValue(args[1])
		if err != nil {
			return Value{}, err
		}
		eq, err := r.equal(a, b)
		return Bool(eq), err
	}))
	add("__reduce__", methodFn("__reduce__", func(r *Runtime, args []Value) (Value, error) {
		d, err := r.instDictValue(args[0])
		if err != nil {
			return Value{}, err
		}
		empty, err := r.newTuple(nil)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{r.classOf(args[0]), empty, d})
	}))
}

func init() { lazyInits = append(lazyInits, lazyInit46) }
