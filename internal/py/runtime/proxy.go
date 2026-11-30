package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// mappingproxy (docs/56 §7.44 step 6b): a read-only live view of a mapping, a class's __dict__ among
// them. Its cell is a value box holding the mapping.

func (r *Runtime) newProxy(m Value) (Value, error) {
	ref, err := r.heap.AllocBox(value.FromPair(m))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{model.KProxy, uint64(ref)}), nil
}

func (r *Runtime) proxyTarget(v Value) Value { return r.boxGet(uint32(v[1])) }

// unproxy is v's mapping when v is a mappingproxy, else v.
func (r *Runtime) unproxy(v Value) Value {
	if v[0] == model.KProxy {
		return r.proxyTarget(v)
	}
	return v
}

// constructProxy is mappingproxy(mapping).
func (r *Runtime) constructProxy(args []Value) (Value, error) {
	if err := arity("mappingproxy", args, 1, 1); err != nil {
		return Value{}, err
	}
	m := args[0]
	switch r.unwrap(m)[0] {
	case model.KDict, model.KProxy, model.KGlobals:
	default:
		c := r.classOf(m)
		_, hasKeys := r.lookup(c, "keys")
		_, hasItem := r.lookup(c, "__getitem__")
		if !isInstance(m) || !hasKeys || !hasItem {
			return Value{}, raise("TypeError", "mappingproxy() argument must be a mapping, not %s", r.typeName(m))
		}
	}
	return r.newProxy(m)
}

func (r *Runtime) writeProxyRepr(sb *strings.Builder, v Value, open map[mem.Ref]bool) error {
	sb.WriteString("mappingproxy(")
	if err := r.writeRepr(sb, r.proxyTarget(v), open); err != nil {
		return err
	}
	sb.WriteString(")")
	return nil
}

// proxyBinary is | with a mappingproxy operand: the operation on the mappings themselves.
func (r *Runtime) proxyBinary(op bytecode.Op, a, b Value) (Value, bool, error) {
	if op != bytecode.OpPyOr || a[0] != model.KProxy && b[0] != model.KProxy {
		return Value{}, false, nil
	}
	v, err := r.binary(op, r.unproxy(a), r.unproxy(b))
	return v, true, err
}

func proxyMethods() {
	for _, name := range []string{"keys", "values", "items", "copy", "__reversed__"} {
		name := name
		def(name, model.KProxy, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 0, 0); err != nil {
				return Value{}, err
			}
			fn, err := r.getAttr(r.proxyTarget(args[0]), name)
			if err != nil {
				return Value{}, err
			}
			return r.call(fn, nil)
		})
	}
	def("get", model.KProxy, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get", args[1:], 1, 2); err != nil {
			return Value{}, err
		}
		fn, err := r.getAttr(r.proxyTarget(args[0]), "get")
		if err != nil {
			return Value{}, err
		}
		return r.call(fn, args[1:])
	})
}
