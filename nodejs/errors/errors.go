// Package errors builds Node.js-style errors: a standard Error subclass instance carrying a `code`
// property and a toString that renders "Name [CODE]: message". Ported from goja_nodejs/errors.
package errors

import (
	"fmt"

	"github.com/samyfodil/warp/js"
)

const (
	ErrCodeInvalidArgType  = "ERR_INVALID_ARG_TYPE"
	ErrCodeInvalidArgValue = "ERR_INVALID_ARG_VALUE"
	ErrCodeInvalidThis     = "ERR_INVALID_THIS"
	ErrCodeMissingArgs     = "ERR_MISSING_ARGS"
	ErrCodeOutOfRange      = "ERR_OUT_OF_RANGE"
)

func errorToString(r *js.Runtime) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		var name, msg string
		n, err := this.Get("name")
		if err != nil {
			return js.Value{}, err
		}
		if !n.IsUndefined() {
			name = n.String()
		} else {
			name = "Error"
		}
		m, err := this.Get("message")
		if err != nil {
			return js.Value{}, err
		}
		if !m.IsUndefined() {
			msg = m.String()
		}
		code, err := this.Get("code")
		if err != nil {
			return js.Value{}, err
		}
		if !code.IsUndefined() {
			if name != "" {
				name += " "
			}
			name += "[" + code.String() + "]"
		}
		if msg != "" {
			if name != "" {
				name += ": "
			}
			name += msg
		}
		return r.ToValue(name)
	}
}

type toStringKey struct{}

func addProps(r *js.Runtime, e js.Value, code string) error {
	if err := e.Set("code", code); err != nil {
		return err
	}
	fn, _ := r.Data(toStringKey{}).(js.Value)
	if fn.IsUndefined() {
		var err error
		if fn, err = r.NewFunction("toString", errorToString(r)); err != nil {
			return err
		}
		r.SetData(toStringKey{}, fn)
	}
	if err := e.DefineDataProperty("toString", fn, true, false, true); err != nil {
		return err
	}
	return FixStack(r, e)
}

// FixStack rewrites the header of e's stack as Node's is for its coded errors, "TypeError [ERR_X]:
// message": the frames of its stack, as it recorded or Error.captureStackTrace last took them, under
// the header this port's toString renders from e's name, code and message. An error that recorded no
// frames is left as it is.
func FixStack(r *js.Runtime, e js.Value) error {
	frames, ok := r.ErrorFrames(e)
	if !ok {
		return nil
	}
	hdr, err := errorToString(r)(js.FunctionCall{This: e})
	if err != nil {
		return err
	}
	stack, err := r.ToValue(hdr.String() + frames)
	if err != nil {
		return err
	}
	return e.DefineDataProperty("stack", stack, true, false, true)
}

// Restack is FixStack for one of this port's coded errors whose stack was taken again
// (Error.captureStackTrace), as node's stack formatting renders a NodeError's header; any other
// error is left as it is.
func Restack(r *js.Runtime, e js.Value) error {
	fn, _ := r.Data(toStringKey{}).(js.Value)
	if fn.IsUndefined() || !e.IsObject() {
		return nil
	}
	k, ok := r.Data(toStringPropKey{}).(js.PropKey)
	if !ok {
		var err error
		if k, err = r.PropKey("toString"); err != nil {
			return err
		}
		r.SetData(toStringPropKey{}, k)
	}
	if t, ok := r.DataProperty(e.Raw(), k); !ok || !t.SameObject(fn.Raw()) {
		return nil
	}
	return FixStack(r, e)
}

type toStringPropKey struct{}

// Throw returns the error that throws e from a host function, or err when e could not be built, so
// `return v, errors.Throw(errors.NewTypeError(r, code, ...))` is a host function's throw.
func Throw(e js.Value, err error) error {
	if err != nil {
		return err
	}
	return e.Runtime().Throw(e)
}

// NewTypeError returns a TypeError with the given code; params are fmt.Sprintf's.
func NewTypeError(r *js.Runtime, code string, params ...interface{}) (js.Value, error) {
	return NewKind(r, "TypeError", code, params...)
}

// NewRangeError returns a RangeError with the given code.
func NewRangeError(r *js.Runtime, code string, params ...interface{}) (js.Value, error) {
	return NewKind(r, "RangeError", code, params...)
}

// NewKind is an error of the realm's own kind constructor (Error, TypeError, RangeError, ...) with
// the given code, as node's primordials make it: a script that replaces the global of that name does
// not change node's errors.
func NewKind(r *js.Runtime, kind, code string, args ...interface{}) (js.Value, error) {
	o, err := r.NewError(kind, message(args))
	if err != nil {
		return js.Value{}, err
	}
	if err := addProps(r, o, code); err != nil {
		return js.Value{}, err
	}
	return o, nil
}

func message(args []interface{}) string {
	if len(args) == 0 {
		return ""
	}
	f, _ := args[0].(string)
	return fmt.Sprintf(f, args[1:]...)
}

// NewError returns `new ctor(message)` with the code attached; an undefined ctor means the realm's
// Error.
func NewError(r *js.Runtime, ctor js.Value, code string, args ...interface{}) (js.Value, error) {
	if ctor.IsUndefined() {
		return NewKind(r, "Error", code, args...)
	}
	m, err := r.ToValue(message(args))
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.New(ctor, m)
	if err != nil {
		return js.Value{}, err
	}
	if err := addProps(r, o, code); err != nil {
		return js.Value{}, err
	}
	return o, nil
}

// NewNativeError returns the error node's C++ throws for code (its THROW_ERR_* helpers): the
// realm's ctorName error, as v8::Exception makes it, with code set; its stack and toString are those
// of any such error.
func NewNativeError(r *js.Runtime, ctorName, code, message string) (js.Value, error) {
	o, err := r.NewError(ctorName, message)
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("code", code)
}

func NewArgumentNotBigIntTypeError(r *js.Runtime, name string) (js.Value, error) {
	return NewNotCorrectTypeError(r, name, "BigInt")
}

func NewArgumentNotStringTypeError(r *js.Runtime, name string) (js.Value, error) {
	return NewNotCorrectTypeError(r, name, "string")
}

func NewArgumentNotNumberTypeError(r *js.Runtime, name string) (js.Value, error) {
	return NewNotCorrectTypeError(r, name, "number")
}

func NewNotCorrectTypeError(r *js.Runtime, name, _type string) (js.Value, error) {
	return NewTypeError(r, ErrCodeInvalidArgType, "The \"%s\" argument must be of type %s.", name, _type)
}

func NewArgumentOutOfRangeError(r *js.Runtime, name string, v any) (js.Value, error) {
	return NewRangeError(r, ErrCodeOutOfRange, "The value of \"%s\" %v is out of range.", name, v)
}

type internalKey struct{}

type inspectKey struct{}

// utilInspect is util.inspect: the util module's, node's inspect.js, loaded on first use, so every
// message of this port inspects values the one way node does.
func utilInspect(r *js.Runtime) (js.Value, error) {
	if v, ok := r.Data(inspectKey{}).(js.Value); ok {
		return v, nil
	}
	req, err := RequireFunc(r)
	if err != nil {
		return js.Value{}, err
	}
	if !req.IsFunction() {
		return js.Value{}, r.ThrowTypeError("util.inspect needs require (nodejs/require)")
	}
	name, err := r.ToValue("util")
	if err != nil {
		return js.Value{}, err
	}
	util, err := r.Call(req, js.Value{}, name)
	if err != nil {
		return js.Value{}, err
	}
	f, err := util.Get("inspect")
	if err != nil {
		return js.Value{}, err
	}
	r.SetData(inspectKey{}, f)
	return f, nil
}

// Internal is node's internal/errors and internal/validators as the core modules written in JS take
// them: newError, util.inspect, determineSpecificType, formatList, the ERR_INVALID_ARG_TYPE /
// ERR_INVALID_ARG_VALUE / ERR_OUT_OF_RANGE constructors (each returns the error) and the validators
// (each throws), over this package's Go. It is built once per Runtime.
func Internal(r *js.Runtime) (js.Value, error) {
	if v, ok := r.Data(internalKey{}).(js.Value); ok {
		return v, nil
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	str := func(v js.Value) string {
		if v.IsUndefined() {
			return ""
		}
		return v.String()
	}
	list := func(v js.Value) ([]string, error) {
		if !v.IsArray() {
			return []string{v.String()}, nil
		}
		items, err := r.Iterate(v)
		if err != nil {
			return nil, err
		}
		out := make([]string, len(items))
		for i, x := range items {
			out[i] = x.String()
		}
		return out, nil
	}
	errorOf := func(ctor, code, msg string) (js.Value, error) { return NewKind(r, ctor, code, "%s", msg) }
	num := func(v js.Value, def float64) (float64, error) {
		if v.IsNullish() {
			return def, nil
		}
		return v.ToNumber()
	}
	fns := []struct {
		name string
		f    js.Func
	}{
		{"newError", func(call js.FunctionCall) (js.Value, error) {
			return errorOf(call.Argument(0).String(), call.Argument(1).String(), call.Argument(2).String())
		}},
		{"inspect", func(call js.FunctionCall) (js.Value, error) {
			f, err := utilInspect(r)
			if err != nil {
				return js.Value{}, err
			}
			return r.Call(f, js.Value{}, call.Arguments...)
		}},
		{"determineSpecificType", func(call js.FunctionCall) (js.Value, error) {
			s, err := SpecificType(r, call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(s)
		}},
		{"formatList", func(call js.FunctionCall) (js.Value, error) {
			items, err := list(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			kind := "and"
			if t := call.Argument(1); !t.IsUndefined() {
				kind = t.String()
			}
			return r.ToValue(formatList(items, kind))
		}},
		{"ERR_INVALID_ARG_TYPE", func(call js.FunctionCall) (js.Value, error) {
			expected, err := list(call.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			msg, err := ArgTypeMessage(r, call.Argument(0).String(), expected, call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			return errorOf("TypeError", ErrCodeInvalidArgType, msg)
		}},
		{"ERR_INVALID_ARG_VALUE", func(call js.FunctionCall) (js.Value, error) {
			msg, err := ArgValueMessage(r, call.Argument(0).String(), call.Argument(1), str(call.Argument(2)))
			if err != nil {
				return js.Value{}, err
			}
			return errorOf("TypeError", ErrCodeInvalidArgValue, msg)
		}},
		{"ERR_OUT_OF_RANGE", func(call js.FunctionCall) (js.Value, error) {
			msg, err := OutOfRangeMessage(r, call.Argument(0).String(), call.Argument(1).String(), call.Argument(2), call.Argument(3).ToBoolean())
			if err != nil {
				return js.Value{}, err
			}
			return errorOf("RangeError", ErrCodeOutOfRange, msg)
		}},
		{"validateString", func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, ValidateString(r, call.Argument(0), call.Argument(1).String())
		}},
		{"validateBoolean", func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, ValidateBoolean(r, call.Argument(0), call.Argument(1).String())
		}},
		{"validateObject", func(call js.FunctionCall) (js.Value, error) {
			flags, err := num(call.Argument(2), 0)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, ValidateObject(r, call.Argument(0), call.Argument(1).String(), int(flags))
		}},
		{"validateNumber", func(call js.FunctionCall) (js.Value, error) {
			var min, max *float64
			for i, p := range []**float64{&min, &max} {
				if v := call.Argument(2 + i); !v.IsNullish() {
					f, err := v.ToNumber()
					if err != nil {
						return js.Value{}, err
					}
					*p = &f
				}
			}
			return js.Value{}, ValidateNumber(r, call.Argument(0), call.Argument(1).String(), min, max)
		}},
		{"validateInteger", func(call js.FunctionCall) (js.Value, error) {
			min, err := num(call.Argument(2), -9007199254740991)
			if err != nil {
				return js.Value{}, err
			}
			max, err := num(call.Argument(3), 9007199254740991)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, ValidateIntegerIn(r, call.Argument(0), call.Argument(1).String(), min, max)
		}},
		{"validateInt32", func(call js.FunctionCall) (js.Value, error) {
			min, err := num(call.Argument(2), -2147483648)
			if err != nil {
				return js.Value{}, err
			}
			max, err := num(call.Argument(3), 2147483647)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, ValidateInt32(r, call.Argument(0), call.Argument(1).String(), min, max)
		}},
		{"validateUint32", func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, ValidateUint32(r, call.Argument(0), call.Argument(1).String(), call.Argument(2).ToBoolean())
		}},
	}
	for _, f := range fns {
		fn, err := r.NewFunction(f.name, f.f)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(f.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	// validateFunction passes a function without making Values of its arguments.
	vf, err := r.NewRawFunction("validateFunction", func(c js.RawCall) (js.Raw, error) {
		if c.Arg(0).IsFunction() {
			return js.Raw{}, nil
		}
		v, err := c.Value(c.Arg(0))
		if err != nil {
			return js.Raw{}, err
		}
		name, err := c.Value(c.Arg(1))
		if err != nil {
			return js.Raw{}, err
		}
		return js.Raw{}, ValidateFunction(r, v, name.String())
	})
	if err != nil {
		return js.Value{}, err
	}
	if err := r.SetFastPath(vf, js.FastValidateFunction, js.FastPathData{}); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("validateFunction", vf); err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		name string
		v    int
	}{{"kValidateObjectNone", 0}, {"kValidateObjectAllowNullable", AllowNullable}, {"kValidateObjectAllowArray", AllowArray},
		{"kValidateObjectAllowFunction", AllowFunction}} {
		if err := o.Set(c.name, c.v); err != nil {
			return js.Value{}, err
		}
	}
	r.SetData(internalKey{}, o)
	return o, nil
}

// RequireFunc returns the runtime's require function. nodejs/require sets it (it imports this
// package, so this one cannot import it); the global binding is only the fallback, since `warp -node`
// deletes it, as node has no global require.
var RequireFunc = func(r *js.Runtime) (js.Value, error) { return r.Get("require") }
