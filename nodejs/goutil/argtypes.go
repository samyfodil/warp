// Package goutil holds what the host functions share: argument validation the way Node.js does it
// (ported from goja_nodejs/goutil), whose Required*/Optional* helpers return the error that throws
// in JS for the host function to return, and SetFunc.
package goutil

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

func RequiredIntegerArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (int64, error) {
	arg := call.Argument(argIndex)
	if arg.IsNumber() {
		return arg.ToInteger()
	}
	if arg.IsUndefined() {
		return 0, errors.Throw(errors.NewTypeError(r, errors.ErrCodeInvalidArgType, "The \"%s\" argument is required.", name))
	}
	return 0, errors.Throw(errors.NewArgumentNotNumberTypeError(r, name))
}

func RequiredStrictIntegerArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (int64, error) {
	arg := call.Argument(argIndex)
	if arg.IsNumber() {
		val, err := arg.ToNumber()
		if err != nil {
			return 0, err
		}
		if val != math.Trunc(val) {
			return 0, errors.Throw(errors.NewRangeError(r, errors.ErrCodeOutOfRange, "The value of %q is out of range. It must be an integer.", name))
		}
		return int64(val), nil
	}
	if arg.IsUndefined() {
		return 0, errors.Throw(errors.NewTypeError(r, errors.ErrCodeInvalidArgType, "The %q argument is required.", name))
	}
	return 0, errors.Throw(errors.NewArgumentNotNumberTypeError(r, name))
}

func RequiredFloatArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (float64, error) {
	arg := call.Argument(argIndex)
	if arg.IsNumber() {
		return arg.ToNumber()
	}
	if arg.IsUndefined() {
		return 0, errors.Throw(errors.NewTypeError(r, errors.ErrCodeInvalidArgType, "The \"%s\" argument is required.", name))
	}
	return 0, errors.Throw(errors.NewArgumentNotNumberTypeError(r, name))
}

func CoercedIntegerArgument(call js.FunctionCall, argIndex int, defaultValue int64, typeMismatchValue int64) (int64, error) {
	arg := call.Argument(argIndex)
	if arg.IsNumber() {
		return arg.ToInteger()
	}
	if arg.IsUndefined() {
		return defaultValue, nil
	}
	return typeMismatchValue, nil
}

func OptionalIntegerArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int, defaultValue int64) (int64, error) {
	arg := call.Argument(argIndex)
	if arg.IsNumber() {
		return arg.ToInteger()
	}
	if arg.IsUndefined() {
		return defaultValue, nil
	}
	return 0, errors.Throw(errors.NewArgumentNotNumberTypeError(r, name))
}

func RequiredBigIntArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (*big.Int, error) {
	arg := call.Argument(argIndex)
	if arg.IsUndefined() {
		return nil, errors.Throw(errors.NewTypeError(r, errors.ErrCodeInvalidArgType, "The \"%s\" argument is required.", name))
	}
	if !arg.IsBigInt() {
		return nil, errors.Throw(errors.NewArgumentNotBigIntTypeError(r, name))
	}
	n := arg.ToBigInt()
	if n == nil {
		n = new(big.Int)
	}
	return n, nil
}

func RequiredStringArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (string, error) {
	arg := call.Argument(argIndex)
	if arg.IsString() {
		return arg.String(), nil
	}
	if arg.IsUndefined() {
		return "", errors.Throw(errors.NewTypeError(r, errors.ErrCodeInvalidArgType, "The \"%s\" argument is required.", name))
	}
	return "", errors.Throw(errors.NewArgumentNotStringTypeError(r, name))
}

// RequiredArrayArgument requires an Array (goja checked that the value exports as []any, which is
// exactly Array.isArray).
func RequiredArrayArgument(r *js.Runtime, call js.FunctionCall, name string, argIndex int) (js.Value, error) {
	arg := call.Argument(argIndex)
	if !arg.IsArray() {
		return js.Value{}, errors.Throw(errors.NewNotCorrectTypeError(r, name, "Array"))
	}
	return arg, nil
}
