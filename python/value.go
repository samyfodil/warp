package python

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/py/model"
	pyrt "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/warp/internal/value"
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
// any other error raises RuntimeError with the error's text. The args slice is the call's own until
// the function returns, when the next call reuses it: a Func that keeps the arguments copies the
// slice (its Values stay valid).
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
	outer, err := v.rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer v.rt.leave(outer)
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
	outer, err := v.rt.enter()
	if err != nil {
		return err
	}
	defer v.rt.leave(outer)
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

// CallAny is v(*args), each converted as ToValue does but for a Go function, which NewFunc makes a
// Value first. Nothing keeps an argument, so Go need not allocate the any that holds one.
func (v Value) CallAny(args ...any) (Value, error) { return v.CallKw(args, nil) }

// CallKw is v(*args, **kwargs), converted as CallAny's arguments are.
func (v Value) CallKw(args []any, kwargs map[string]any) (Value, error) {
	rt := v.rt
	if rt == nil {
		return Value{}, errors.New("python: None has no runtime")
	}
	outer, err := rt.enterCall()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	if len(kwargs) == 0 {
		if p := rt.r.EntryArgs(v.v, len(args)); p != nil && rt.putAny(p, args) {
			return rt.entered(v.v, len(args))
		}
		if body := rt.r.HostBody(v.v); body != nil && len(args) <= 8 {
			var buf [8]Value
			if in, ok := rt.anyValues(buf[:0], args); ok {
				return rt.callDirect(body, in)
			}
		}
	}
	// Converting an argument may run Python too.
	rt.r.Reentered()
	if len(kwargs) == 0 {
		if st := rt.r.CallStage(len(args)); st != nil {
			for i, a := range args {
				pa, err := rt.toPy(a)
				if err != nil {
					rt.r.DropStage(len(args))
					return Value{}, rt.convertErr(err)
				}
				st[i] = pa
			}
			out, err := rt.r.CallStaged(v.v, len(args))
			if err != nil {
				return Value{}, rt.convertErr(err)
			}
			return rt.wrap(out), nil
		}
	}
	pos := make([]pyrt.Value, 0, len(args))
	for _, a := range args {
		pa, err := rt.toPy(a)
		if err != nil {
			return Value{}, rt.convertErr(err)
		}
		pos = append(pos, pa)
	}
	var kwn []string
	var kwv []pyrt.Value
	for k, a := range kwargs {
		pa, err := rt.toPy(a)
		if err != nil {
			return Value{}, rt.convertErr(err)
		}
		kwn, kwv = append(kwn, k), append(kwv, pa)
	}
	out, err := rt.r.Call(v.v, pos, kwn, kwv)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(out), nil
}

// Call is v(*args). CallAny converts Go values.
func (v Value) Call(args ...Value) (Value, error) {
	rt := v.rt
	if rt == nil {
		return Value{}, errors.New("python: None has no runtime")
	}
	outer, err := rt.enterCall()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	if p := rt.r.EntryArgs(v.v, len(args)); p != nil && rt.put(p, args) {
		rt.r.Reentered()
		out, ok, err := rt.r.CallEntry(v.v, len(args))
		if !ok {
			out, err = rt.r.CallDeclined(v.v, len(args))
		}
		if err != nil {
			return Value{}, rt.convertErr(err)
		}
		return rt.wrap(out), nil
	}
	if body := rt.r.HostBody(v.v); body != nil && rt.own(args) {
		return rt.callDirect(body, args)
	}
	return rt.callValues(v.v, args)
}

// anyValues appends args to dst as Values when each is a Value of rt's, None or an immediate, which
// converts with no allocation; ok is false otherwise.
func (rt *Runtime) anyValues(dst []Value, args []any) ([]Value, bool) {
	for _, a := range args {
		if v, isValue := a.(Value); isValue {
			if v.rt != rt && v.rt != nil {
				return nil, false
			}
			dst = append(dst, v)
			continue
		}
		pa, ok := immediate(a)
		if !ok {
			return nil, false
		}
		dst = append(dst, Value{rt: rt, v: pa})
	}
	return dst, true
}

// own reports whether each of args is rt's or None.
func (rt *Runtime) own(args []Value) bool {
	for i := range args {
		if args[i].rt != rt && args[i].rt != nil {
			return false
		}
	}
	return true
}

// callDirect is Call of a Go function of rt's (NewFunc, NewRawFunc) whose body is body: what the
// runtime's call of it does around the body (EnterHostCall, EndHostCall), with the body run here and
// the arguments handed over as they are, not made the runtime's values and Values again.
func (rt *Runtime) callDirect(body any, args []Value) (Value, error) {
	mark, err := rt.r.EnterHostCall()
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	var out Value
	switch fn := body.(type) {
	case Func:
		base := len(rt.args)
		rt.args = append(rt.args, args...)
		in := rt.args[base:len(rt.args):len(rt.args)]
		for i := range in {
			if in[i].rt == nil {
				in[i] = Value{rt: rt, v: pyrt.None}
			}
		}
		out, err = fn(in, nil)
		clear(rt.args[base:])
		rt.args = rt.args[:base]
		if err != nil {
			// The exception's str() is Python.
			rt.r.Reentered()
			out, err = Value{}, rt.convertErr(rt.raise(err))
		} else if out.rt == nil {
			out = Value{rt: rt, v: pyrt.None}
		} else if out.rt != rt {
			out, err = Value{}, errOtherRuntime
		}
	case RawFunc:
		st := rt.r.CallStage(len(args))
		staged := st != nil
		if !staged {
			st = make([]pyrt.Value, len(args))
		}
		for i := range args {
			st[i] = args[i].v
			if args[i].rt == nil {
				st[i] = pyrt.None
			}
		}
		x, ferr := fn(RawCall{rt: rt, args: st})
		if staged {
			rt.r.DropStage(len(args))
		}
		if ferr != nil {
			rt.r.Reentered()
			err = rt.convertErr(rt.raise(ferr))
		} else {
			out = rt.wrap(x.val())
		}
	}
	if !rt.r.EndedClean(mark) {
		rt.r.EndHostCall(mark)
	}
	return out, err
}

// entered is Call's call in machine code, for CallKw, with the n arguments EntryArgs had written.
func (rt *Runtime) entered(fn pyrt.Value, n int) (Value, error) {
	rt.r.Reentered()
	out, ok, err := rt.r.CallEntry(fn, n)
	if !ok {
		out, err = rt.r.CallDeclined(fn, n)
	}
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(out), nil
}

// callValues is Call in the interpreter's way, each argument of another runtime converted.
func (rt *Runtime) callValues(fn pyrt.Value, args []Value) (Value, error) {
	rt.r.Reentered()
	st := rt.r.CallStage(len(args))
	staged := st != nil
	if !staged {
		st = make([]pyrt.Value, len(args))
	}
	for i := range args {
		a := &args[i]
		if a.rt == rt {
			st[i] = a.v
			continue
		}
		pa, err := rt.valueOf(*a)
		if err != nil {
			if staged {
				rt.r.DropStage(len(args))
			}
			return Value{}, err
		}
		st[i] = pa
	}
	var out pyrt.Value
	var err error
	if staged {
		out, err = rt.r.CallStaged(fn, len(args))
	} else {
		out, err = rt.r.Call(fn, st, nil, nil)
	}
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(out), nil
}

// putAny is put of args that are Values or immediates, which convert with no allocation.
func (rt *Runtime) putAny(p *pyrt.Value, args []any) bool {
	for i, a := range args {
		pa, ok := immediate(a)
		if v, isValue := a.(Value); isValue {
			pa, ok = v.v, v.rt == rt
		}
		if !ok {
			return false
		}
		*(*pyrt.Value)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*unsafe.Sizeof(*p))) = pa
	}
	return true
}

// put writes the Python values of args from p on, when all of them are rt's.
func (rt *Runtime) put(p *pyrt.Value, args []Value) bool {
	for i := range args {
		if args[i].rt != rt {
			return false
		}
		*(*pyrt.Value)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*unsafe.Sizeof(*p))) = args[i].v
	}
	return true
}

// CallMethod is v.name(*args).
func (v Value) CallMethod(name string, args ...Value) (Value, error) {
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
	switch v.v.Kind {
	case model.KNone, model.KBool, model.KInt:
		return v.v.Payload != 0, nil
	}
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
		if v.v.Kind == value.KindString {
			s = r.StrOf(v.v)
			return nil
		}
		s, err = r.Str(v.raw())
		return err
	})
	return s, err
}

// AppendString appends Str() of v to dst. A str's text is copied from where it lies in the arena,
// with no Go string in between, for a host that parses, compares or forwards the text without keeping
// it.
func (v Value) AppendString(dst []byte) ([]byte, error) {
	if v.rt == nil {
		return append(dst, "None"...), nil
	}
	err := v.do(func(r *pyrt.Runtime) error {
		if v.v.Kind == value.KindString {
			dst = r.AppendStr(dst, v.v)
			return nil
		}
		s, err := r.Str(v.v)
		dst = append(dst, s...)
		return err
	})
	return dst, err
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
func (v Value) Int64() (n int64, err error) {
	if n = int64(v.v.Payload); v.v.Kind != model.KInt {
		n, err = v.bigInt64()
	}
	return
}

// bigInt64 is Int64 of a value that is not a small int.
func (v Value) bigInt64() (int64, error) {
	if v.v.Kind == model.KBool {
		return int64(v.v.Payload), nil
	}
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
	switch v.v.Kind {
	case model.KFloat:
		return math.Float64frombits(v.v.Payload), nil
	case model.KInt, model.KBool:
		return float64(int64(v.v.Payload)), nil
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
// []byte (bytes), a slice or array (a list), a map (a dict) and a Value. A Go function is NewFunc's.
// Nothing keeps x, so Go need not allocate the any that holds it.
func (rt *Runtime) ToValue(x any) (Value, error) {
	switch x := x.(type) {
	case int64:
		if model.IsSmall(x) {
			return Value{rt: rt, v: pyrt.Int(x)}, nil
		}
	case int:
		if model.IsSmall(int64(x)) {
			return Value{rt: rt, v: pyrt.Int(int64(x))}, nil
		}
	case float64:
		return Value{rt: rt, v: pyrt.Float(x)}, nil
	}
	return rt.toValue(x)
}

// Int is n as a Python int, as ToValue converts it without boxing n in an interface (which, for an
// n past 255, Go allocates).
func (rt *Runtime) Int(n int64) (v Value, err error) {
	if v = (Value{rt: rt, v: pyrt.Int(n)}); !model.IsSmall(n) {
		v, err = rt.bigInt(n)
	}
	return
}

// bigInt is Int of an n past the small ints. Not inlined, Int is.
//
//go:noinline
func (rt *Runtime) bigInt(n int64) (Value, error) { return rt.toValue(n) }

// Float is f as a Python float.
func (rt *Runtime) Float(f float64) Value { return Value{rt: rt, v: pyrt.Float(f)} }

// toValue is ToValue past the conversions it makes inline.
func (rt *Runtime) toValue(x any) (Value, error) {
	if v, ok := immediate(x); ok {
		return Value{rt: rt, v: v}, nil
	}
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	v, err := rt.toPy(x)
	if err != nil {
		return Value{}, err
	}
	return rt.wrap(v), nil
}

// immediate is x as a value all in its two words (pyrt.Immediate): None, a bool, a small int or a
// float; false for any other x.
func immediate(x any) (pyrt.Value, bool) {
	small := func(n int64) (pyrt.Value, bool) { return pyrt.Int(n), model.IsSmall(n) }
	switch x := x.(type) {
	case nil:
		return pyrt.None, true
	case bool:
		return pyrt.Bool(x), true
	case int:
		return small(int64(x))
	case int8:
		return pyrt.Int(int64(x)), true
	case int16:
		return pyrt.Int(int64(x)), true
	case int32:
		return pyrt.Int(int64(x)), true
	case int64:
		return small(x)
	case uint8:
		return pyrt.Int(int64(x)), true
	case uint16:
		return pyrt.Int(int64(x)), true
	case uint32:
		return pyrt.Int(int64(x)), true
	case uint:
		return small(int64(min(uint64(x), math.MaxInt64)))
	case uint64:
		return small(int64(min(x, math.MaxInt64)))
	case float32:
		return pyrt.Float(float64(x)), true
	case float64:
		return pyrt.Float(x), true
	}
	return pyrt.Value{}, false
}

// valueOf is v for the program: None for the zero Value.
func (rt *Runtime) valueOf(v Value) (pyrt.Value, error) {
	if v.rt == nil {
		return pyrt.None, nil
	}
	if v.rt != rt {
		return pyrt.Value{}, errOtherRuntime
	}
	return v.v, nil
}

// errOtherRuntime is valueOf's error for a Value of another runtime.
var errOtherRuntime = errors.New("python: a Value of another runtime")

// errGoFunc is toPy's error for a Go function.
var errGoFunc = errors.New("python: a Go function is converted by NewFunc, not here")

// toPy is x for the program, its data copied. A Go function, which a builtin function would keep,
// is an error: nothing keeps x, so the any that holds it need not be on the heap.
func (rt *Runtime) toPy(x any) (pyrt.Value, error) {
	if v, ok := immediate(x); ok {
		return v, nil
	}
	r := rt.r
	switch x := x.(type) {
	case Value:
		return rt.valueOf(x)
	case int:
		return r.NewInt(int64(x))
	case int64:
		return r.NewInt(x)
	case uint:
		return r.NewBigInt(new(big.Int).SetUint64(uint64(x)))
	case uint64:
		return r.NewBigInt(new(big.Int).SetUint64(x))
	case *big.Int:
		return r.NewBigInt(x)
	case string:
		return r.NewStr(x)
	case []byte:
		return r.NewBytes(x)
	}
	return rt.toPyOf(reflect.ValueOf(x))
}

var (
	valueType  = reflect.TypeFor[Value]()
	bytesType  = reflect.TypeFor[[]byte]()
	bigIntType = reflect.TypeFor[*big.Int]()
	funcType   = reflect.TypeFor[Func]()
	funcLit    = reflect.TypeFor[func(args []Value, kwargs map[string]Value) (Value, error)]()
)

// toPyOf is toPy of what rv holds, read where it is: Interface would copy an element to the heap,
// and the any it makes would keep x.
func (rt *Runtime) toPyOf(rv reflect.Value) (pyrt.Value, error) {
	r, t := rt.r, rv.Type()
	switch t {
	case valueType:
		v := rv.Field(1)
		return rt.valueOf(Value{rt: (*Runtime)(rv.Field(0).UnsafePointer()), v: pyrt.Value{Kind: v.Field(0).Uint(), Payload: v.Field(1).Uint()}})
	case bytesType:
		return r.NewBytes(rv.Bytes())
	case bigIntType:
		return r.NewBigInt((*big.Int)(rv.UnsafePointer()))
	case funcType, funcLit:
		return pyrt.Value{}, errGoFunc
	}
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return pyrt.None, nil
		}
		return rt.toPyOf(rv.Elem())
	case reflect.Bool:
		return pyrt.Bool(rv.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n := rv.Int()
		if model.IsSmall(n) {
			return pyrt.Int(n), nil
		}
		return r.NewInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if n := int64(min(u, math.MaxInt64)); model.IsSmall(n) {
			return pyrt.Int(n), nil
		}
		return r.NewBigInt(new(big.Int).SetUint64(u))
	case reflect.Float32, reflect.Float64:
		return pyrt.Float(rv.Float()), nil
	case reflect.String:
		return r.NewStr(rv.String())
	case reflect.Slice, reflect.Array:
		items := make([]pyrt.Value, rv.Len())
		for i := range items {
			it, err := rt.toPyOf(rv.Index(i))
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
		// By escape analysis, MapRange keeps the map, and so toPy would every any it is given;
		// MapKeys does not. A key holding a NaN is the one its own map does not find.
		for _, k := range rv.MapKeys() {
			pk, err := rt.toPyOf(k)
			if err != nil {
				return pyrt.Value{}, err
			}
			e := rv.MapIndex(k)
			if !e.IsValid() {
				return pyrt.Value{}, fmt.Errorf("python: a %v key that is not equal to itself (NaN)", t)
			}
			pv, err := rt.toPyOf(e)
			if err != nil {
				return pyrt.Value{}, err
			}
			if err := r.DictSet(d, pk, pv); err != nil {
				return pyrt.Value{}, err
			}
		}
		return d, nil
	}
	return pyrt.Value{}, fmt.Errorf("python: cannot convert %v", t)
}

// newFunc makes fn a builtin function called name, of module mod.
func (rt *Runtime) newFunc(name string, mod pyrt.Value, fn Func) (pyrt.Value, error) {
	if name == "" {
		name = "<go function>"
	}
	f, err := rt.r.NewHostFunc(name, mod, func(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
		base, n := len(rt.args), len(args)
		if cap(rt.args)-base < n {
			rt.args = slices.Grow(rt.args, n)
		}
		rt.args = rt.args[:base+n]
		in, pinned := rt.args[base:base+n:base+n], false
		for i, a := range args {
			if pyrt.Immediate(a) {
				in[i] = Value{rt: rt, v: a}
				continue
			}
			in[i], pinned = rt.wrapPinned(a), true
		}
		var kw map[string]Value
		if len(kwn) > 0 {
			kw = make(map[string]Value, len(kwn))
			for i, k := range kwn {
				kw[k] = rt.wrap(kwv[i])
			}
		}
		out, err := fn(in, kw)
		if pinned {
			clear(rt.args[base:])
		}
		rt.args = rt.args[:base]
		if err != nil {
			return pyrt.Value{}, rt.raise(err)
		}
		return rt.valueOf(out)
	})
	if err == nil {
		rt.r.SetHostBody(f, fn)
	}
	return f, err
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
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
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
	// A dict of x's hashes its keys, which is Python.
	m.rt.r.Reentered()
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
