// Package errors makes the errors node's lib and its C++ throw, for core modules written in Go: a
// code of node's internal/errors is an instance of that code's class (NodeError, ...), as node's lib
// makes it; any other code is an error of the realm's kind with a code property, as node's C++
// THROW_ERR_* makes it.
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

// NodeError makes `new codes[code](...args)` of internal/errors, or of the code's class of kind when
// kind names another of its classes (codes[code][kind]); an empty kind is the code's own class. ok is
// false for a code node's internal/errors lacks. nodejs/util, which has internal/errors, sets it.
var NodeError func(r *js.Runtime, kind, code string, args ...js.Value) (e js.Value, ok bool, err error)

// NodeErrorMessage is NodeError of a message the Go module formatted itself.
var NodeErrorMessage func(r *js.Runtime, kind, code, message string) (e js.Value, ok bool, err error)

// New is NodeError of a code node's internal/errors has.
func New(r *js.Runtime, kind, code string, args ...js.Value) (js.Value, error) {
	if NodeError == nil {
		return js.Value{}, fmt.Errorf("internal error: %s needs internal/errors (nodejs/util)", code)
	}
	e, ok, err := NodeError(r, kind, code, args...)
	if err == nil && !ok {
		err = fmt.Errorf("internal error: %s is not one of internal/errors' codes", code)
	}
	return e, err
}

// Throw returns the error that throws e from a host function, or err when e could not be built, so
// `return v, errors.Throw(errors.NewTypeError(r, code, ...))` is a host function's throw.
func Throw(e js.Value, err error) error {
	if err != nil {
		return err
	}
	return e.Runtime().Throw(e)
}

// NewTypeError is NewKind of TypeError.
func NewTypeError(r *js.Runtime, code string, params ...interface{}) (js.Value, error) {
	return NewKind(r, "TypeError", code, params...)
}

// NewRangeError is NewKind of RangeError.
func NewRangeError(r *js.Runtime, code string, params ...interface{}) (js.Value, error) {
	return NewKind(r, "RangeError", code, params...)
}

// NewKind is the error of code whose message is fmt.Sprintf of args: of internal/errors' class of
// code and kind for one of its codes, else of the realm's kind constructor (Error, TypeError, ...) as
// node's primordials and C++ make it, so a script that replaces the global of that name does not
// change it.
func NewKind(r *js.Runtime, kind, code string, args ...interface{}) (js.Value, error) {
	msg := message(args)
	if NodeErrorMessage != nil {
		if e, ok, err := NodeErrorMessage(r, kind, code, msg); ok || err != nil {
			return e, err
		}
	}
	return NewNativeError(r, kind, code, msg)
}

func message(args []interface{}) string {
	if len(args) == 0 {
		return ""
	}
	f, _ := args[0].(string)
	return fmt.Sprintf(f, args[1:]...)
}

// NewError is NewKind of Error.
func NewError(r *js.Runtime, code string, args ...interface{}) (js.Value, error) {
	return NewKind(r, "Error", code, args...)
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

// RequireFunc returns the runtime's require function. nodejs/require sets it (it imports this
// package, so this one cannot import it); the global binding is only the fallback, since `warp -node`
// deletes it, as node has no global require.
var RequireFunc = func(r *js.Runtime) (js.Value, error) { return r.Get("require") }
