package python

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"

	pyrt "github.com/samyfodil/warp/internal/py/runtime"
)

// Value is a Python object held from Go. It stays alive while Go holds it. The zero Value is None.
// Its methods call into the runtime, as Runtime's do.
type Value struct {
	rt *Runtime
	v  pyrt.Value
	p  *pin
}

// Func is a Go function given to the program: called with its positional arguments and keywords,
// it returns its result (the zero Value is None). An *Exception it returns raises that exception;
// any other error raises RuntimeError with the error's text.
type Func func(args []Value, kwargs map[string]Value) (Value, error)

func (v Value) raw() pyrt.Value {
	if v.rt == nil {
		return pyrt.None
	}
	return v.v
}

// call runs f inside a runtime call on v's runtime.
func (v Value) call(f func(r *pyrt.Runtime) (pyrt.Value, error)) (Value, error) {
	if v.rt == nil {
		return Value{}, errors.New("python: None has no runtime")
	}
	if err := v.rt.enter(); err != nil {
		return Value{}, err
	}
	defer v.rt.leave()
	out, err := f(v.rt.r)
	if err != nil {
		return Value{}, v.rt.convertErr(err)
	}
	return v.rt.wrap(out), nil
}

func (v Value) do(f func(r *pyrt.Runtime) error) error {
	if v.rt == nil {
		return errors.New("python: None has no runtime")
	}
	if err := v.rt.enter(); err != nil {
		return err
	}
	defer v.rt.leave()
	return v.rt.convertErr(f(v.rt.r))
}

// GetAttr is getattr(v, name).
func (v Value) GetAttr(name string) (Value, error) {
	return v.call(func(r *pyrt.Runtime) (pyrt.Value, error) { return r.GetAttr(v.v, name) })
}

// SetAttr is setattr(v, name, x), x converted as ToValue does.
func (v Value) SetAttr(name string, x any) error {
	return v.do(func(r *pyrt.Runtime) error {
		px, err := v.rt.toPy(x)
		if err != nil {
			return err
		}
		return r.SetAttr(v.v, name, px)
	})
}

// DelAttr is delattr(v, name).
func (v Value) DelAttr(name string) error {
	return v.do(func(r *pyrt.Runtime) error { return r.DelAttr(v.v, name) })
}

// GetItem is v[key].
func (v Value) GetItem(key any) (Value, error) {
	return v.call(func(r *pyrt.Runtime) (pyrt.Value, error) {
		k, err := v.rt.toPy(key)
		if err != nil {
			return pyrt.Value{}, err
		}
		return r.GetItem(v.v, k)
	})
}

// SetItem is v[key] = x.
func (v Value) SetItem(key, x any) error {
	return v.do(func(r *pyrt.Runtime) error {
		k, err := v.rt.toPy(key)
		if err != nil {
			return err
		}
		px, err := v.rt.toPy(x)
		if err != nil {
			return err
		}
		return r.SetItem(v.v, k, px)
	})
}

// DelItem is del v[key].
func (v Value) DelItem(key any) error {
	return v.do(func(r *pyrt.Runtime) error {
		k, err := v.rt.toPy(key)
		if err != nil {
			return err
		}
		return r.DelItem(v.v, k)
	})
}

// Call is v(*args), each converted as ToValue does.
func (v Value) Call(args ...any) (Value, error) { return v.CallKw(args, nil) }

// CallKw is v(*args, **kwargs).
func (v Value) CallKw(args []any, kwargs map[string]any) (Value, error) {
	return v.call(func(r *pyrt.Runtime) (pyrt.Value, error) {
		pos := make([]pyrt.Value, len(args))
		for i, a := range args {
			pa, err := v.rt.toPy(a)
			if err != nil {
				return pyrt.Value{}, err
			}
			pos[i] = pa
		}
		var kwn []string
		var kwv []pyrt.Value
		for k, a := range kwargs {
			pa, err := v.rt.toPy(a)
			if err != nil {
				return pyrt.Value{}, err
			}
			kwn, kwv = append(kwn, k), append(kwv, pa)
		}
		return r.Call(v.v, pos, kwn, kwv)
	})
}

// CallMethod is v.name(*args).
func (v Value) CallMethod(name string, args ...any) (Value, error) {
	m, err := v.GetAttr(name)
	if err != nil {
		return Value{}, err
	}
	return m.Call(args...)
}

// Iterate is the items iterating v yields.
func (v Value) Iterate() ([]Value, error) {
	var out []Value
	err := v.do(func(r *pyrt.Runtime) error {
		items, err := r.Items(v.raw())
		if err != nil {
			return err
		}
		for _, it := range items {
			out = append(out, v.rt.wrap(it))
		}
		return nil
	})
	return out, err
}

// Len is len(v).
func (v Value) Len() (int, error) {
	var n int
	err := v.do(func(r *pyrt.Runtime) (err error) {
		n, err = r.Len(v.raw())
		return err
	})
	return n, err
}

// Bool is bool(v).
func (v Value) Bool() (bool, error) {
	var b bool
	err := v.do(func(r *pyrt.Runtime) (err error) {
		b, err = r.Truth(v.raw())
		return err
	})
	return b, err
}

// Str is str(v).
func (v Value) Str() (string, error) {
	var s string
	err := v.do(func(r *pyrt.Runtime) (err error) {
		s, err = r.Str(v.raw())
		return err
	})
	return s, err
}

// Repr is repr(v).
func (v Value) Repr() (string, error) {
	var s string
	err := v.do(func(r *pyrt.Runtime) (err error) {
		s, err = r.Repr(v.raw())
		return err
	})
	return s, err
}

// Type is type(v).
func (v Value) Type() (Value, error) {
	return v.call(func(r *pyrt.Runtime) (pyrt.Value, error) { return r.TypeOf(v.raw()), nil })
}

// IsNone reports whether v is None.
func (v Value) IsNone() bool { return v.rt == nil || v.v == pyrt.None }

// Int64 is an int's value, an error for another type or one that does not fit.
func (v Value) Int64() (int64, error) {
	b, err := v.BigInt()
	if err != nil {
		return 0, err
	}
	if !b.IsInt64() {
		return 0, fmt.Errorf("python: %s does not fit int64", b)
	}
	return b.Int64(), nil
}

// BigInt is an int's value (bool included), an error for another type.
func (v Value) BigInt() (*big.Int, error) {
	if v.rt == nil {
		return nil, errors.New("python: None is not an int")
	}
	var out *big.Int
	err := v.do(func(r *pyrt.Runtime) error {
		if !r.IsInt(v.v) {
			return pyrt.RaiseNew("TypeError", "an int is required, not "+r.TypeName(v.v))
		}
		out = r.BigIntOf(v.v)
		return nil
	})
	return out, err
}

// Float64 is a float's value, or an int's converted.
func (v Value) Float64() (float64, error) {
	if v.rt == nil {
		return 0, errors.New("python: None is not a float")
	}
	var out float64
	err := v.do(func(r *pyrt.Runtime) error {
		switch {
		case r.IsFloat(v.v):
			out = r.FloatOf(v.v)
		case r.IsInt(v.v):
			out, _ = new(big.Float).SetInt(r.BigIntOf(v.v)).Float64()
		default:
			return pyrt.RaiseNew("TypeError", "must be real number, not "+r.TypeName(v.v))
		}
		return nil
	})
	return out, err
}

// String is a str's text, an error for another type (Str is str(v) of any value).
func (v Value) String() string {
	if v.rt == nil {
		return "None"
	}
	s, err := v.Str()
	if err != nil {
		return fmt.Sprintf("<python value: %v>", err)
	}
	return s
}

// Bytes is a bytes or bytearray's content, copied.
func (v Value) Bytes() ([]byte, error) {
	if v.rt == nil {
		return nil, errors.New("python: None is not bytes")
	}
	var out []byte
	err := v.do(func(r *pyrt.Runtime) error {
		if !r.IsBytes(v.v) {
			return pyrt.RaiseNew("TypeError", "a bytes-like object is required, not '"+r.TypeName(v.v)+"'")
		}
		out = r.BytesOf(v.v)
		return nil
	})
	return out, err
}

// Export is v as plain Go data: nil, bool, int64 (or *big.Int when it does not fit), float64,
// string, []byte, []any for a list or tuple, map[any]any for a dict; an error for anything else.
func (v Value) Export() (any, error) {
	if v.rt == nil {
		return nil, nil
	}
	var out any
	err := v.do(func(r *pyrt.Runtime) (err error) {
		out, err = v.rt.export(v.v, 0)
		return err
	})
	return out, err
}

func (rt *Runtime) export(v pyrt.Value, depth int) (any, error) {
	r := rt.r
	if depth > 1000 {
		return nil, pyrt.RaiseNew("RecursionError", "maximum recursion depth exceeded while exporting")
	}
	switch {
	case r.IsNone(v):
		return nil, nil
	case r.TypeName(v) == "bool":
		return r.Truth(v)
	case r.IsInt(v):
		b := r.BigIntOf(v)
		if b.IsInt64() {
			return b.Int64(), nil
		}
		return b, nil
	case r.IsFloat(v):
		return r.FloatOf(v), nil
	case r.IsStr(v):
		return r.StrOf(v), nil
	case r.IsBytes(v):
		return r.BytesOf(v), nil
	case r.IsList(v), r.IsTuple(v):
		items, err := r.Items(v)
		if err != nil {
			return nil, err
		}
		out := make([]any, len(items))
		for i, it := range items {
			if out[i], err = rt.export(it, depth+1); err != nil {
				return nil, err
			}
		}
		return out, nil
	case r.IsDict(v):
		keys, vals, err := r.DictItems(v)
		if err != nil {
			return nil, err
		}
		out := make(map[any]any, len(keys))
		for i := range keys {
			k, err := rt.export(keys[i], depth+1)
			if err != nil {
				return nil, err
			}
			if !reflect.TypeOf(k).Comparable() {
				return nil, pyrt.RaiseNew("TypeError", "a dict key that exports as "+reflect.TypeOf(k).String()+" is no Go map key")
			}
			if out[k], err = rt.export(vals[i], depth+1); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, pyrt.RaiseNew("TypeError", "cannot export a '"+r.TypeName(v)+"' object")
}

// ToValue converts Go data for the program: nil (None), bool, integers, *big.Int, floats, string,
// []byte (bytes), a slice or array (a list), a map (a dict), a Value, and a Func (a builtin
// function).
func (rt *Runtime) ToValue(x any) (Value, error) {
	if err := rt.enter(); err != nil {
		return Value{}, err
	}
	defer rt.leave()
	v, err := rt.toPy(x)
	if err != nil {
		return Value{}, err
	}
	return rt.wrap(v), nil
}

func (rt *Runtime) toPy(x any) (pyrt.Value, error) {
	r := rt.r
	switch x := x.(type) {
	case nil:
		return pyrt.None, nil
	case Value:
		if x.rt == nil {
			return pyrt.None, nil
		}
		if x.rt != rt {
			return pyrt.Value{}, errors.New("python: a Value of another runtime")
		}
		return x.v, nil
	case bool:
		return pyrt.Bool(x), nil
	case int:
		return pyrt.Int(int64(x)), nil
	case int8:
		return pyrt.Int(int64(x)), nil
	case int16:
		return pyrt.Int(int64(x)), nil
	case int32:
		return pyrt.Int(int64(x)), nil
	case int64:
		return pyrt.Int(x), nil
	case uint8:
		return pyrt.Int(int64(x)), nil
	case uint16:
		return pyrt.Int(int64(x)), nil
	case uint32:
		return pyrt.Int(int64(x)), nil
	case uint:
		return rt.toPy(uint64(x))
	case uint64:
		if x <= math.MaxInt64 {
			return pyrt.Int(int64(x)), nil
		}
		return r.NewBigInt(new(big.Int).SetUint64(x))
	case *big.Int:
		return r.NewBigInt(x)
	case float32:
		return pyrt.Float(float64(x)), nil
	case float64:
		return pyrt.Float(x), nil
	case string:
		return r.NewStr(x)
	case []byte:
		return r.NewBytes(x)
	case Func:
		return rt.newFunc("", pyrt.None, x)
	case func(args []Value, kwargs map[string]Value) (Value, error):
		return rt.newFunc("", pyrt.None, x)
	}
	rv := reflect.ValueOf(x)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		items := make([]pyrt.Value, rv.Len())
		for i := range items {
			it, err := rt.toPy(rv.Index(i).Interface())
			if err != nil {
				return pyrt.Value{}, err
			}
			items[i] = it
		}
		return r.NewList(items)
	case reflect.Map:
		d, err := r.NewDict()
		if err != nil {
			return pyrt.Value{}, err
		}
		it := rv.MapRange()
		for it.Next() {
			k, err := rt.toPy(it.Key().Interface())
			if err != nil {
				return pyrt.Value{}, err
			}
			val, err := rt.toPy(it.Value().Interface())
			if err != nil {
				return pyrt.Value{}, err
			}
			if err := r.DictSet(d, k, val); err != nil {
				return pyrt.Value{}, err
			}
		}
		return d, nil
	}
	return pyrt.Value{}, fmt.Errorf("python: cannot convert %T", x)
}

// newFunc makes fn a builtin function called name, of module mod.
func (rt *Runtime) newFunc(name string, mod pyrt.Value, fn Func) (pyrt.Value, error) {
	if name == "" {
		name = "<go function>"
	}
	return rt.r.NewHostFunc(name, mod, func(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
		rt.depth++
		defer func() { rt.depth-- }()
		in := make([]Value, len(args))
		for i, a := range args {
			in[i] = rt.wrap(a)
		}
		var kw map[string]Value
		if len(kwn) > 0 {
			kw = make(map[string]Value, len(kwn))
			for i, k := range kwn {
				kw[k] = rt.wrap(kwv[i])
			}
		}
		out, err := fn(in, kw)
		if err != nil {
			return pyrt.Value{}, rt.raise(err)
		}
		return rt.toPy(out)
	})
}

// raise is the runtime error a Go function's error raises.
func (rt *Runtime) raise(err error) error {
	var e *Exception
	if errors.As(err, &e) && e.Value.rt == rt {
		return rt.r.Raise(e.Value.v)
	}
	return pyrt.RaiseNew("RuntimeError", err.Error())
}

// NewFunc makes fn a builtin function called name.
func (rt *Runtime) NewFunc(name string, fn Func) (Value, error) {
	if err := rt.enter(); err != nil {
		return Value{}, err
	}
	defer rt.leave()
	f, err := rt.newFunc(name, pyrt.None, fn)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(f), nil
}

// Module is a built-in module being filled by its WithModule function.
type Module struct {
	rt  *Runtime
	mod pyrt.Value
}

// Set binds name in the module to x, converted as ToValue does.
func (m *Module) Set(name string, x any) error {
	v, err := m.rt.toPy(x)
	if err != nil {
		return err
	}
	return m.rt.r.SetAttr(m.mod, name, v)
}

// Func binds name in the module to fn, a builtin function of the module.
func (m *Module) Func(name string, fn Func) error {
	f, err := m.rt.newFunc(name, m.mod, fn)
	if err != nil {
		return err
	}
	return m.rt.r.SetAttr(m.mod, name, f)
}

// Value is the module object.
func (m *Module) Value() Value { return m.rt.wrap(m.mod) }
