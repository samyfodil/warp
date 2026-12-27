package runtime

import (
	"math"

	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/py/model"
)

func lazyInit39() {
	modFn("math", "fmod", mathFmodFn)
	modFn("math", "remainder", mathRemainderFn)
	modFn("math", "modf", mathModfFn)
	modFn("math", "frexp", mathFrexpFn)
	na := modFn("math", "nextafter", mathNextafterFn)
	naSig := cpythonSigs["math.nextafter"]
	builtins[na].kw = naSig.byKeyword("math", "nextafter", mathNextafterKwFn)
	ic := modFn("math", "isclose", mathIscloseFn)
	icSig := cpythonSigs["math.isclose"]
	builtins[ic].kw = icSig.byKeyword("math", "isclose", mathIscloseKwFn)
}

// mathFmod is math_fmod_impl: libm's fmod, which is x itself where y is infinite and x finite.
func mathFmod(x, y float64) (Value, error) {
	return checked(fdlibm.Eval2(fdM.Fmod, x, y), x, y)
}

func mathRemainder(x, y float64) (Value, error) {
	return checked(fdlibm.Eval2(fdM.Remainder, x, y), x, y)
}

func mathNextafter(x, y float64) (Value, error) {
	return Float(fdlibm.Eval2(fdM.NextAfter, x, y)), nil
}

func mathModf(r *Runtime, args []Value) (Value, error) {
	if err := mathArity("modf", args); err != nil {
		return Value{}, err
	}
	x, err := r.floatArg(args[0])
	if err != nil {
		return Value{}, err
	}
	f, i := fdM{O: &fdlibm.Eager{}}.Modf(math.Float64bits(x))
	return r.newTuple([]Value{Float(math.Float64frombits(f)), Float(math.Float64frombits(i))})
}

func mathFrexp(r *Runtime, args []Value) (Value, error) {
	if err := mathArity("frexp", args); err != nil {
		return Value{}, err
	}
	x, err := r.floatArg(args[0])
	if err != nil {
		return Value{}, err
	}
	f, e := fdM{O: &fdlibm.Eager{}}.Frexp(math.Float64bits(x))
	return r.newTuple([]Value{Float(math.Float64frombits(f)), Int(int64(e))})
}

// mathNextafterKw is math_nextafter_impl as the keyword entry passes it: x, y and steps when given.
func (r *Runtime) mathNextafterKw(args []Value) (Value, error) {
	if err := arity("nextafter", args, 2, 3); err != nil {
		return Value{}, err
	}
	x, err := r.floatArg(args[0])
	if err != nil {
		return Value{}, err
	}
	y, err := r.floatArg(args[1])
	if err != nil {
		return Value{}, err
	}
	if len(args) < 3 || args[2].Kind == 0 || args[2].Kind == model.KNone {
		return mathNextafter(x, y)
	}
	iv, err := r.indexValue(args[2])
	if err != nil {
		return Value{}, err
	}
	b := r.bigOf(iv)
	if b.Sign() < 0 {
		return Value{}, raise("ValueError", "steps must be a non-negative integer")
	}
	// PyLong_AsUnsignedLongLong, ULLONG_MAX when it overflows.
	steps := uint64(math.MaxUint64)
	if b.IsUint64() {
		steps = b.Uint64()
	}
	return Float(nextAfterSteps(x, y, steps)), nil
}

// nextAfterSteps is math_nextafter_impl's move of x by steps floats toward y, as bit patterns.
func nextAfterSteps(x, y float64, steps uint64) float64 {
	if steps == 0 || math.IsNaN(x) {
		return x
	}
	if math.IsNaN(y) {
		return y
	}
	ux, uy := math.Float64bits(x), math.Float64bits(y)
	if ux == uy {
		return x
	}
	const sign = 1 << 63
	ax, ay := ux&^sign, uy&^sign
	switch {
	case (ux^uy)&sign != 0:
		switch {
		case ax+ay <= steps:
			return y
		case ax < steps:
			return math.Float64frombits(uy&sign | (steps - ax))
		}
		return math.Float64frombits(ux - steps)
	case ax > ay:
		if ax-ay >= steps {
			return math.Float64frombits(ux - steps)
		}
		return y
	}
	if ay-ax >= steps {
		return math.Float64frombits(ux + steps)
	}
	return y
}

func mathIsclose(r *Runtime, args []Value) (Value, error) {
	if err := mathArity("isclose", args); err != nil {
		return Value{}, err
	}
	return r.isclose(args)
}

// isclose is math_isclose_impl of a, b and, as the keyword entry passes them, rel_tol and abs_tol,
// each absent (a zero kind) at its default.
func (r *Runtime) isclose(args []Value) (Value, error) {
	if err := arity("isclose", args, 2, 4); err != nil {
		return Value{}, err
	}
	fs := [4]float64{0, 0, 1e-09, 0}
	for i, a := range args {
		if a.Kind == 0 {
			continue
		}
		f, err := r.floatArg(a)
		if err != nil {
			return Value{}, err
		}
		fs[i] = f
	}
	a, b, rel, abs := fs[0], fs[1], fs[2], fs[3]
	if rel < 0 || abs < 0 {
		return Value{}, raise("ValueError", "tolerances must be non-negative")
	}
	if a == b {
		return Bool(true), nil
	}
	if math.IsInf(a, 0) || math.IsInf(b, 0) {
		return Bool(false), nil
	}
	d := math.Abs(b - a)
	return Bool(d <= math.Abs(rel*b) || d <= math.Abs(rel*a) || d <= abs), nil
}

func init() { lazyInits = append(lazyInits, lazyInit39) }
