package errors

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
)

// node's lib/internal/validators.js, for core modules written in Go: each returns the error a host
// function returns to throw what node's throws, nil when the value is valid.

const (
	maxSafeInteger = 1<<53 - 1
	minSafeInteger = -maxSafeInteger
)

// numberString is a number as JS's ToString renders it.
func numberString(r *js.Runtime, f float64) string {
	v, err := r.ToValue(f)
	if err != nil {
		return ""
	}
	return v.String()
}

func isInteger(f float64) bool { return f == math.Trunc(f) && !math.IsInf(f, 0) }

// ValidateString is validateString.
func ValidateString(r *js.Runtime, v js.Value, name string) error {
	if !v.IsString() {
		return ArgType(r, name, []string{"string"}, v)
	}
	return nil
}

// ValidateFunction is validateFunction.
func ValidateFunction(r *js.Runtime, v js.Value, name string) error {
	if !v.IsFunction() {
		return ArgType(r, name, []string{"Function"}, v)
	}
	return nil
}

// ValidateBoolean is validateBoolean.
func ValidateBoolean(r *js.Runtime, v js.Value, name string) error {
	if !v.IsBool() {
		return ArgType(r, name, []string{"boolean"}, v)
	}
	return nil
}

// ValidateNumber is validateNumber(value, name, min, max), a nil bound being absent.
func ValidateNumber(r *js.Runtime, v js.Value, name string, min, max *float64) error {
	if !v.IsNumber() {
		return ArgType(r, name, []string{"number"}, v)
	}
	f, _ := v.ToNumber()
	if min != nil && f < *min || max != nil && f > *max || (min != nil || max != nil) && math.IsNaN(f) {
		var rng string
		if min != nil {
			rng = ">= " + numberString(r, *min)
		}
		if min != nil && max != nil {
			rng += " && "
		}
		if max != nil {
			rng += "<= " + numberString(r, *max)
		}
		return OutOfRange(r, name, rng, v, false)
	}
	return nil
}

func validateIntegerIn(r *js.Runtime, v js.Value, name string, min, max float64) error {
	if !v.IsNumber() {
		return ArgType(r, name, []string{"number"}, v)
	}
	f, _ := v.ToNumber()
	if !isInteger(f) {
		return OutOfRange(r, name, "an integer", v, false)
	}
	if f < min || f > max {
		return OutOfRange(r, name, ">= "+numberString(r, min)+" && <= "+numberString(r, max), v, false)
	}
	return nil
}

// ValidateInteger is validateInteger with node's default bounds, the safe integers.
func ValidateInteger(r *js.Runtime, v js.Value, name string) error {
	return validateIntegerIn(r, v, name, minSafeInteger, maxSafeInteger)
}

// ValidateIntegerIn is validateInteger(value, name, min, max).
func ValidateIntegerIn(r *js.Runtime, v js.Value, name string, min, max float64) error {
	return validateIntegerIn(r, v, name, min, max)
}

// ValidateInt32 is validateInt32(value, name, min, max).
func ValidateInt32(r *js.Runtime, v js.Value, name string, min, max float64) error {
	return validateIntegerIn(r, v, name, min, max)
}

// ValidateUint32 is validateUint32(value, name, positive).
func ValidateUint32(r *js.Runtime, v js.Value, name string, positive bool) error {
	min := 0.0
	if positive {
		min = 1
	}
	return validateIntegerIn(r, v, name, min, 4294967295)
}

// The flags of validateObject.
const (
	AllowNullable = 1 << iota
	AllowArray
	AllowFunction
)

// ValidateObject is validateObject(value, name, flags).
func ValidateObject(r *js.Runtime, v js.Value, name string, flags int) error {
	if v.IsNull() && flags&AllowNullable == 0 || v.IsArray() && flags&AllowArray == 0 ||
		!v.IsNull() && (!v.IsObject() || v.IsFunction() && flags&AllowFunction == 0) {
		return ArgType(r, name, []string{"Object"}, v)
	}
	return nil
}

// ValidateArray is validateArray(value, name, minLength).
func ValidateArray(r *js.Runtime, v js.Value, name string, minLength int) error {
	if !v.IsArray() {
		return ArgType(r, name, []string{"Array"}, v)
	}
	l, err := v.Get("length")
	if err != nil {
		return err
	}
	if n, _ := l.ToNumber(); n < float64(minLength) {
		return ArgValue(r, name, v, "must be longer than "+numberString(r, float64(minLength)))
	}
	return nil
}

// ValidateOneOf is validateOneOf(value, name, oneOf).
func ValidateOneOf(r *js.Runtime, v js.Value, name string, oneOf ...js.Value) error {
	for _, o := range oneOf {
		if sameValueZero(v, o) {
			return nil
		}
	}
	allowed := make([]string, len(oneOf))
	for i, o := range oneOf {
		if o.IsString() {
			allowed[i] = "'" + o.String() + "'"
		} else {
			allowed[i] = o.String()
		}
	}
	return ArgValue(r, name, v, "must be one of: "+strings.Join(allowed, ", "))
}

// sameValueZero is Array.prototype.includes' comparison.
func sameValueZero(a, b js.Value) bool {
	if a.IsNumber() && b.IsNumber() {
		x, _ := a.ToNumber()
		y, _ := b.ToNumber()
		return x == y || math.IsNaN(x) && math.IsNaN(y)
	}
	return a.StrictEquals(b)
}

// ValidateAbortSignal is validateAbortSignal.
func ValidateAbortSignal(r *js.Runtime, v js.Value, name string) error {
	if v.IsUndefined() {
		return nil
	}
	if v.IsObject() && !v.IsFunction() {
		has, err := v.Has("aborted")
		if err != nil || has {
			return err
		}
	}
	return ArgType(r, name, []string{"AbortSignal"}, v)
}

// ValidateBuffer is validateBuffer.
func ValidateBuffer(r *js.Runtime, v js.Value, name string) error {
	if !v.IsArrayBufferView() {
		return ArgType(r, name, []string{"Buffer", "TypedArray", "DataView"}, v)
	}
	return nil
}
