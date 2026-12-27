package python

import (
	"math"

	"github.com/samyfodil/warp/internal/py/model"
	pyrt "github.com/samyfodil/warp/internal/py/runtime"
)

// Raw is a Python object as the runtime holds it, lent to one host call (docs/70): the caller keeps
// it alive, so it takes no pin, and it is good until that call returns. The zero Raw is None. What a
// raw function keeps past its call it makes a Value (RawCall.Value).
//
// Its kind and payload are two fields, not a pyrt.Value, so that a Raw goes in registers.
type Raw struct{ k, p uint64 }

func raw(v pyrt.Value) Raw { return Raw{v.Kind, v.Payload} }

// val is x as the runtime holds it: kind 0, an unbound local's, is no argument's or result's, and
// stands for None.
func (x Raw) val() pyrt.Value {
	if x.k == model.KUnbound {
		return pyrt.None
	}
	return pyrt.Value{Kind: x.k, Payload: x.p}
}

// IsNone reports whether x is None.
func (x Raw) IsNone() bool { return x.k == model.KUnbound || x.k == model.KNone }

// Int is x's value and true where x is a bool or an int the runtime holds inline (IntRaw's range);
// RawCall.Int64 reads any int.
func (x Raw) Int() (int64, bool) {
	if x.k == model.KInt || x.k == model.KBool {
		return int64(x.p), true
	}
	return 0, false
}

// Float is x's value and true where x is a float.
func (x Raw) Float() (float64, bool) {
	if x.k == model.KFloat {
		return math.Float64frombits(x.p), true
	}
	return 0, false
}

// IntRaw is n as a Raw, and true where the runtime holds n inline; RawCall.Int makes any int.
func IntRaw(n int64) (Raw, bool) {
	if !model.IsSmall(n) {
		return Raw{}, false
	}
	return Raw{model.KInt, uint64(n)}, true
}

// FloatRaw is f as a Raw.
func FloatRaw(f float64) Raw { return Raw{model.KFloat, math.Float64bits(f)} }

// BoolRaw is b as a Raw.
func BoolRaw(b bool) Raw { return raw(pyrt.Bool(b)) }

// Raw is v lent as a Raw, for a raw function's result.
func (v Value) Raw() Raw { return raw(v.v) }

// RawCall is a raw function's call: its positional arguments and its keywords where the runtime
// holds them, as CPython's vectorcall passes them. It is a few words, which a call passes in
// registers.
type RawCall struct {
	rt   *Runtime
	args []pyrt.Value
	kw   *rawKeywords
}

// rawKeywords is a call's keywords, made only for a call that passes some.
type rawKeywords struct {
	names []string
	vals  []pyrt.Value
}

// Runtime is the Runtime the call runs in.
func (c RawCall) Runtime() *Runtime { return c.rt }

// Len is the number of positional arguments passed.
func (c RawCall) Len() int { return len(c.args) }

// Arg is positional argument i, None past the ones passed.
func (c RawCall) Arg(i int) Raw {
	if i < 0 || i >= len(c.args) {
		return Raw{}
	}
	return raw(c.args[i])
}

// Keywords is the number of keyword arguments passed.
func (c RawCall) Keywords() int {
	if c.kw == nil {
		return 0
	}
	return len(c.kw.names)
}

// Keyword is keyword argument i's name and value.
func (c RawCall) Keyword(i int) (string, Raw) { return c.kw.names[i], raw(c.kw.vals[i]) }

// Value makes x a Value the function can keep past the call: a pinned one.
func (c RawCall) Value(x Raw) Value { return c.rt.wrap(x.val()) }

// Lend is x as a lent Value, good until the call returns, for the Value API: no pin is made, since
// the caller's frame or the call's holds keep x. Value makes one to keep.
func (c RawCall) Lend(x Raw) Value { return Value{rt: c.rt, v: x.val()} }

// Int64 is x's value where x is an int or a bool, an error for another type or one that does not
// fit, as Value.Int64.
func (c RawCall) Int64(x Raw) (n int64, err error) {
	if n = int64(x.p); x.k != model.KInt {
		n, err = rawInt64(c.rt, x)
	}
	return
}

// rawInt64 is Int64 of an x that is not an inline int. Not inlined, Int64 is.
//
//go:noinline
func rawInt64(rt *Runtime, x Raw) (int64, error) { return Value{rt: rt, v: x.val()}.Int64() }

// Float64 is x's value where x is a float, an int or a bool, as Value.Float64.
func (c RawCall) Float64(x Raw) (f float64, err error) {
	if f = math.Float64frombits(x.p); x.k != model.KFloat {
		f, err = rawFloat64(c.rt, x)
	}
	return
}

// rawFloat64 is Float64 of an x that is not a float. Not inlined, Float64 is.
//
//go:noinline
func rawFloat64(rt *Runtime, x Raw) (float64, error) { return Value{rt: rt, v: x.val()}.Float64() }

// Str is str(x).
func (c RawCall) Str(x Raw) (string, error) {
	if v := x.val(); c.rt.r.IsStr(v) {
		return c.rt.r.StrOf(v), nil
	}
	return c.Lend(x).Str()
}

// AppendString appends Str(x) to dst: a str's text is copied from where the runtime holds it, with
// no Go string in between, for a function that parses, compares or forwards the text without keeping
// it.
func (c RawCall) AppendString(dst []byte, x Raw) ([]byte, error) {
	if v := x.val(); c.rt.r.IsStr(v) {
		return c.rt.r.AppendStr(dst, v), nil
	}
	return c.Lend(x).AppendString(dst)
}

// Int is n as a Python int, good until the call returns.
func (c RawCall) Int(n int64) (x Raw, err error) {
	if x = (Raw{model.KInt, uint64(n)}); !model.IsSmall(n) {
		x, err = rawBigInt(c.rt, n)
	}
	return
}

// rawBigInt is Int of an n past the small ints. Not inlined, Int is.
//
//go:noinline
func rawBigInt(rt *Runtime, n int64) (Raw, error) { return RawCall{rt: rt}.made(rt.r.NewInt(n)) }

// String is s as a Python str, good until the call returns.
func (c RawCall) String(s string) (Raw, error) { return c.made(c.rt.r.NewStr(s)) }

// made is v, which the call made, held until the call returns.
func (c RawCall) made(v pyrt.Value, err error) (Raw, error) {
	if err != nil {
		return Raw{}, err
	}
	return raw(c.rt.r.Hold(v)), nil
}

// RawFunc is a Go function given to the program that takes its arguments where the runtime holds
// them (RawCall) and returns its result as a Raw: nothing is pinned or wrapped unless it asks. An error
// it returns raises as Func's does.
type RawFunc func(c RawCall) (Raw, error)

// NewRawFunc is NewFunc for a RawFunc.
func (rt *Runtime) NewRawFunc(name string, fn RawFunc) (Value, error) {
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	f, err := rt.newRawFunc(name, pyrt.None, fn)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(f), nil
}

// RawFunc is Func for a RawFunc.
func (m *Module) RawFunc(name string, fn RawFunc) error {
	f, err := m.rt.newRawFunc(name, m.mod, fn)
	if err != nil {
		return err
	}
	return m.rt.r.SetAttr(m.mod, name, f)
}

// newRawFunc is newFunc for a RawFunc.
func (rt *Runtime) newRawFunc(name string, mod pyrt.Value, fn RawFunc) (pyrt.Value, error) {
	if name == "" {
		name = "<go function>"
	}
	f, err := rt.r.NewHostFunc(name, mod, func(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
		c := RawCall{rt: rt, args: args}
		if len(kwn) > 0 {
			c.kw = &rawKeywords{kwn, kwv}
		}
		out, err := fn(c)
		if err != nil {
			return pyrt.Value{}, rt.raise(err)
		}
		return out.val(), nil
	})
	if err == nil {
		rt.r.SetHostBody(f, fn)
	}
	return f, err
}
