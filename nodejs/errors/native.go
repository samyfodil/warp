package errors

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
)

// NativeSpecificType is how node's C++ names a value it was given, DetermineSpecificErrorType
// (src/util.cc): unlike internal/errors' determineSpecificType it runs no JS, a function is
// "function", a symbol its description, and a string over 28 bytes is cut to 25.
func NativeSpecificType(r *js.Runtime, v js.Value) string {
	switch {
	case v.IsFunction():
		return "function"
	case v.IsString():
		s := v.String()
		if len(s) > 28 {
			s = s[:25] + "..."
		}
		if !strings.Contains(s, "'") {
			return "type string ('" + s + "')"
		}
		return "type string (" + QuoteJSON(v.String()) + ")"
	case v.IsObject():
		return "an instance of " + r.ConstructorName(v)
	case v.IsSymbol():
		return v.String()
	case v.IsNumber():
		f, _ := v.ToNumber()
		switch {
		case math.IsNaN(f):
			return "type number (NaN)"
		case math.IsInf(f, 0):
			return "type number (Infinity)"
		}
		return "type number (" + v.String() + ")"
	case v.IsBigInt():
		return "type bigint (" + v.String() + ")"
	case v.IsBool():
		return "type boolean (" + v.String() + ")"
	}
	return v.String()
}

// NativeFd is node's C++ check of an fd argument, GetValidatedFd (src/util.cc): an int32 at least 0,
// else the TypeError or RangeError its THROW_ERR_* helpers throw.
func NativeFd(r *js.Runtime, v js.Value) (int, error) {
	if !v.IsNumber() {
		return 0, Throw(NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE",
			`The "fd" argument must be of type number. Received `+NativeSpecificType(r, v)))
	}
	f, _ := v.ToNumber()
	out := f < 0 || f > math.MaxInt32
	if out || f != math.Trunc(f) || math.IsInf(f, 0) {
		if out && !math.IsInf(f, 0) {
			return 0, Throw(NewNativeError(r, "RangeError", "ERR_OUT_OF_RANGE",
				`The value of "fd" is out of range. It must be >= 0 && <= `+strconv.Itoa(math.MaxInt32)+". Received "+v.String()))
		}
		return 0, Throw(NewNativeError(r, "RangeError", "ERR_OUT_OF_RANGE",
			`The value of "fd" is out of range. It must be an integer. Received `+v.String()))
	}
	return int(f), nil
}
