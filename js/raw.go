package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// Raw is a value as the engine holds it, lent to one host call (docs/70): the caller keeps it alive,
// so it takes no pin and no handle, and it is good until that call returns. The zero Raw is
// undefined. What a host function keeps past its call it makes a Value (RawCall.Value), as a V8 fast
// API callback turns an argument into a Global.
type Raw struct {
	v  value.Value
	ok bool
}

func (x Raw) val() value.Value {
	if !x.ok {
		return value.Undefined
	}
	return x.v
}

// IsUndefined reports whether x is undefined.
func (x Raw) IsUndefined() bool { return !x.ok || x.v.Kind == value.KindUndefined }

// IsFunction reports whether x is callable.
func (x Raw) IsFunction() bool { return x.ok && x.v.IsFunction() }

// Number is x's number, and whether x is one.
func (x Raw) Number() (float64, bool) {
	if !x.ok || !x.v.IsNumber() {
		return 0, false
	}
	return x.v.Number(), true
}

// NumberRaw is the number f as a Raw.
func NumberRaw(f float64) Raw { return Raw{v: value.Number(f), ok: true} }

// BoolRaw is b as a Raw.
func BoolRaw(b bool) Raw { return Raw{v: value.Bool(b), ok: true} }

// Raw is v lent as a Raw, for a raw host function's result.
func (v Value) Raw() Raw { return Raw{v: v.v, ok: v.r != nil} }

// RawCall is a raw host function's call: its receiver and arguments where the engine holds them.
type RawCall struct {
	r    *Runtime
	this value.Value
	args []value.Value
}

// Runtime is the Runtime the call runs in.
func (c RawCall) Runtime() *Runtime { return c.r }

// Len is the number of arguments passed.
func (c RawCall) Len() int { return len(c.args) }

// Arg is argument i, undefined past the ones passed.
func (c RawCall) Arg(i int) Raw {
	if i < 0 || i >= len(c.args) {
		return Raw{}
	}
	return Raw{v: c.args[i], ok: true}
}

// This is the call's receiver.
func (c RawCall) This() Raw { return Raw{v: c.this, ok: true} }

// ToBoolean is ToBoolean(x).
func (c RawCall) ToBoolean(x Raw) bool { return c.r.vm.ToBoolean(x.val()) }

// Value makes x a Value the function can keep past the call.
func (c RawCall) Value(x Raw) (Value, error) { return c.r.wrap(x.val()) }

// RawFunc is a host function that reads its arguments as Raw values and converts only what it uses
// (docs/70). Its zero result is undefined.
type RawFunc func(c RawCall) (Raw, error)

// NewRawFunction is NewFunction for a RawFunc.
func (r *Runtime) NewRawFunction(name string, fn RawFunc) (Value, error) {
	return r.newHostFunction(name, r.rawHostFunc(fn))
}

// NewRawMethod is NewMethod for a RawFunc.
func (r *Runtime) NewRawMethod(name string, length int, fn RawFunc) (Value, error) {
	f, err := r.NewRawFunction(name, fn)
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

// rawHostFunc is hostFunc for a RawFunc: the receiver and arguments are lent, not wrapped.
func (r *Runtime) rawHostFunc(fn RawFunc) jsruntime.HostFunc {
	return func(_ *jsruntime.VM, this value.Value, args []value.Value) (res value.Value, err error) {
		r.depth++
		frames := len(r.bodies)
		defer func() {
			r.bodies = r.bodies[:frames]
			r.depth--
			if p := recover(); p != nil {
				res, err = value.Undefined, r.fromPanic(p)
			}
		}()
		r.bodies = append(r.bodies, pinnedBody)
		out, ferr := fn(RawCall{r: r, this: this, args: args})
		if ferr != nil {
			return value.Undefined, r.toThrow(ferr)
		}
		return out.val(), nil
	}
}

// NewContinuationFunction makes a function named name that answers the current continuation-preserved
// data (ContinuationData), or with set one that replaces it with its first argument: V8's builtins for
// them, which native code runs without leaving machine code.
func (r *Runtime) NewContinuationFunction(name string, set bool) (Value, error) {
	return r.newContinuation(name, func() (value.Value, error) { return r.vm.NewContinuationFunction(set) })
}

// A ContinuationOp is what a continuation method does with the continuation-preserved data.
type ContinuationOp uint8

const (
	// ContinuationGet answers the data.
	ContinuationGet ContinuationOp = iota
	// ContinuationSet replaces it with the first argument and answers undefined.
	ContinuationSet
	// ContinuationExchange replaces it with the first argument and answers the data it replaced.
	ContinuationExchange
)

// NewContinuationMethod is a method named name, of the given length and with no [[Construct]], doing
// op with the continuation-preserved data natively, as NewContinuationFunction's functions do.
func (r *Runtime) NewContinuationMethod(name string, length int, op ContinuationOp) (Value, error) {
	f, err := r.newContinuation(name, func() (value.Value, error) {
		if op == ContinuationExchange {
			return r.vm.NewContinuationExchange()
		}
		return r.vm.NewContinuationFunction(op == ContinuationSet)
	})
	if err != nil {
		return Value{}, err
	}
	return r.asMethod(f, length)
}

func (r *Runtime) newContinuation(name string, build func() (value.Value, error)) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		mark := r.vm.HostFuncCount()
		f, err := build()
		if err == nil {
			err = r.nameFunction(f, name)
		}
		if err != nil {
			r.vm.TruncateHostFuncs(mark)
			return Value{}, r.convertErr(err)
		}
		return r.wrap(f)
	})
}

// Key is the property key name as a string, interned as the engine's own keys are, so a get or set
// with it (Value.GetKey, Value.SetKey) finds the key without hashing the name each time.
func (r *Runtime) Key(name string) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	return r.alloc(func() (Value, error) {
		k, err := r.vm.InternKey(name)
		if err != nil {
			return Value{}, r.convertErr(err)
		}
		return r.wrap(k)
	})
}

// ContinuationRaw is the current continuation-preserved data (ContinuationData), lent.
func (r *Runtime) ContinuationRaw() Raw { return Raw{v: r.vm.ContinuationData(), ok: true} }

// SetContinuationRaw makes x the current continuation-preserved data.
func (r *Runtime) SetContinuationRaw(x Raw) { r.vm.SetContinuationData(x.val()) }
