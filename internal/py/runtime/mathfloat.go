package runtime

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/py/model"
)

// The floating-point functions of math that jitcore implements (docs/80): the machine code answers
// ints and floats and calls these (CallMath) for every other call, and the Go bodies the oracle checks
// it against run them for all of them. The libm functions are fdlibm's, the same operations as the
// kernels'.

type fdM = fdlibm.M[uint64, bool, int]

type mathBody = func(r *Runtime, args []Value) (Value, error)

func fd1(f func(fdM, uint64) uint64) func(float64) float64 {
	return func(x float64) float64 { return fdlibm.Eval1(f, x) }
}

// mathArity checks a call of math's name by its CPython parser.
func mathArity(name string, args []Value) error {
	s := cpythonSigs["math."+name]
	_, err := s.check("math", name, args, nil, nil)
	return err
}

// mathResult1 is math_1's check of the result res of x: a NaN from a number is a domain error, an
// infinity from a finite number a range error where the function can overflow, else a domain error.
func mathResult1(res, x float64, overflow bool) (Value, error) {
	switch {
	case math.IsNaN(res) && !math.IsNaN(x):
		return Value{}, domain()
	case math.IsInf(res, 0) && finite(x):
		if overflow {
			return Value{}, raise("OverflowError", "math range error")
		}
		return Value{}, domain()
	}
	return Float(res), nil
}

func mathUnary(name string, f func(float64) float64, overflow bool) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		x, err := r.floatArg(args[0])
		if err != nil {
			return Value{}, err
		}
		return mathResult1(f(x), x, overflow)
	}
}

// mathGamma is math_1a's function f, CPython's gamma or lgamma, raising for the errno it leaves:
// ValueError for a domain error, OverflowError for a range error of a result at least 1.5 in
// magnitude (is_error).
func mathGamma(name string, f func(fdM, uint64) (uint64, uint64)) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		x, err := r.floatArg(args[0])
		if err != nil {
			return Value{}, err
		}
		v, e := f(fdM{O: &fdlibm.Eager{}}, math.Float64bits(x))
		y := math.Float64frombits(v)
		switch {
		case e == fdlibm.GammaEDOM:
			return Value{}, raise("ValueError", "math domain error")
		case e == fdlibm.GammaERANGE:
			return Value{}, raise("OverflowError", "math range error")
		}
		return Float(y), nil
	}
}

// mathPlain is a function of one number that never raises for its result.
func mathPlain(name string, f func(float64) float64) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		x, err := r.floatArg(args[0])
		return Float(f(x)), err
	}
}

// mathLogUnary is math's log2 or log10, which take an int of any size as log does.
func mathLogUnary(name string, f func(float64) float64) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		x, err := r.logArg(args[0], f)
		return Float(x), err
	}
}

// logArg is CPython's loghelper: f of a positive int, taken of its leading 53 bits and the exponent
// when it is too big for a float; f of a float with math_1's checks.
func (r *Runtime) logArg(v Value, f func(float64) float64) (float64, error) {
	u := v
	if b, ok := r.baseOf(v); ok {
		u = b
	}
	if isIntLike(u) {
		n := r.bigOf(u)
		if n.Sign() <= 0 {
			return 0, domain()
		}
		if x, _ := new(big.Float).SetInt(n).Float64(); !math.IsInf(x, 0) {
			return f(x), nil
		}
		frac := new(big.Float)
		e := new(big.Float).SetPrec(53).SetInt(n).MantExp(frac)
		x, _ := frac.Float64()
		return f(x) + float64(f(2.0)*float64(e)), nil
	}
	x, err := r.floatArg(v)
	if err != nil {
		return 0, err
	}
	res, err := mathResult1(f(x), x, false)
	return math.Float64frombits(res.Payload), err
}

func mathLog(r *Runtime, args []Value) (Value, error) {
	sig := argSig{style: sigPositional, minpos: 1, maxpos: 2}
	if _, err := sig.check("math", "log", args, nil, nil); err != nil {
		return Value{}, err
	}
	logf := fd1(fdM.LibmLog)
	num, err := r.logArg(args[0], logf)
	if err != nil || len(args) == 1 {
		return Float(num), err
	}
	den, err := r.logArg(args[1], logf)
	if err != nil {
		return Value{}, err
	}
	if den == 0 {
		return Value{}, raise("ZeroDivisionError", "float division by zero")
	}
	return Float(num / den), nil
}

func mathBinary(name string, f func(x, y float64) (Value, error)) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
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
		return f(x, y)
	}
}

func mathPow(x, y float64) (Value, error) {
	res := fdlibm.Pow(x, y)
	if finite(x) && finite(y) {
		switch {
		case math.IsNaN(res), math.IsInf(res, 0) && x == 0:
			return Value{}, domain()
		case math.IsInf(res, 0):
			return Value{}, raise("OverflowError", "math range error")
		}
	}
	return Float(res), nil
}

func mathPredicate(name string, f func(float64) bool) mathBody {
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		x, err := r.floatArg(args[0])
		return Bool(f(x)), err
	}
}

func mathRound(name string, round func(float64) float64) mathBody {
	dunder := "__" + name + "__"
	return func(r *Runtime, args []Value) (Value, error) {
		if err := mathArity(name, args); err != nil {
			return Value{}, err
		}
		v := args[0]
		if isIntLike(v) {
			return r.toInt(v)
		}
		if v.Kind == model.KFloat {
			// An exact float, as CPython's PyFloat_CheckExact, before any special method.
			return r.toInt(Float(round(math.Float64frombits(v.Payload))))
		}
		if fn, ok := r.special(v, dunder); ok {
			return r.callSpecial(fn, v)
		}
		x, err := r.floatArg(v)
		if err != nil {
			return Value{}, err
		}
		return r.toInt(Float(round(x)))
	}
}

func mathHypot(r *Runtime, args []Value) (Value, error) {
	vec := make([]float64, len(args))
	max, nan := 0.0, false
	for i, a := range args {
		x, err := r.floatArg(a)
		if err != nil {
			return Value{}, err
		}
		x = math.Abs(x)
		vec[i] = x
		nan = nan || math.IsNaN(x)
		if x > max {
			max = x
		}
	}
	return Float(vectorNorm(vec, max, nan)), nil
}

// vectorNorm is the Euclidean norm of vec, whose greatest magnitude is max, as CPython 3.12
// computes it: the elements scaled by a power of two to under 1, their squares exact in two parts,
// and one differential correction at the end.
func vectorNorm(vec []float64, max float64, nan bool) float64 {
	const min = 0x1p-1022
	if math.IsInf(max, 0) {
		return max
	}
	if nan {
		return math.NaN()
	}
	if max == 0 || len(vec) <= 1 {
		return max
	}
	_, maxE := math.Frexp(max)
	if maxE < -1023 {
		for i := range vec {
			vec[i] /= min
		}
		return min * vectorNorm(vec, max/min, nan)
	}
	scale := math.Ldexp(1, -maxE)
	csum, frac1, frac2 := 1.0, 0.0, 0.0
	accumulate := func(x, y float64) {
		hi := float64(x * y)
		lo := math.FMA(x, y, -hi)
		sum := csum + hi
		err := (csum - sum) + hi
		csum = sum
		frac1 += lo
		frac2 += err
	}
	for _, x := range vec {
		x *= scale
		accumulate(x, x)
	}
	h := math.Sqrt(csum - 1.0 + (frac1 + frac2))
	accumulate(-h, h)
	x := csum - 1.0 + (frac1 + frac2)
	h += x / (2.0 * h)
	return h / scale
}

// mathUlp is the gap from |x| to the next float up, or down from the greatest finite one.
func mathUlp(x float64) float64 {
	if math.IsNaN(x) {
		return x
	}
	x = math.Abs(x)
	if math.IsInf(x, 0) {
		return x
	}
	if up := math.Nextafter(x, math.Inf(1)); !math.IsInf(up, 0) {
		return up - x
	}
	return x - math.Nextafter(x, math.Inf(-1))
}

// mathLdexp is math.ldexp as math_ldexp_impl makes it.
func mathLdexp(r *Runtime, args []Value) (Value, error) {
	if err := mathArity("ldexp", args); err != nil {
		return Value{}, err
	}
	x, err := r.floatArg(args[0])
	if err != nil {
		return Value{}, err
	}
	// An int (PyLong_Check) whose overflow clamps, as math_ldexp_impl takes it.
	e := r.unwrap(args[1])
	if !isIntLike(e) {
		return Value{}, raise("TypeError", "Expected an int as second argument to ldexp.")
	}
	b := r.bigOf(e)
	exp := int64(math.MaxInt64)
	switch {
	case b.IsInt64():
		exp = b.Int64()
	case b.Sign() < 0:
		exp = math.MinInt64
	}
	switch {
	case x == 0 || math.IsInf(x, 0) || math.IsNaN(x):
		return Float(x), nil
	case exp > math.MaxInt32:
		return Value{}, raise("OverflowError", "math range error")
	case exp < math.MinInt32:
		return Float(math.Copysign(0, x)), nil
	}
	return checked(math.Ldexp(x, int(exp)), x)
}

var mathBodies = [coreout.NumMath]mathBody{
	coreout.MathSqrt:        mathUnary("sqrt", math.Sqrt, false),
	coreout.MathExp:         mathUnary("exp", fd1(fdM.LibmExp), true),
	coreout.MathExpm1:       mathUnary("expm1", fd1(fdM.Expm1), true),
	coreout.MathLog:         mathLog,
	coreout.MathLog2:        mathLogUnary("log2", fd1(fdM.Log2)),
	coreout.MathLog10:       mathLogUnary("log10", fd1(fdM.LibmLog10)),
	coreout.MathLog1p:       mathUnary("log1p", fd1(fdM.Log1p), false),
	coreout.MathSin:         mathUnary("sin", fd1(fdM.Sin), false),
	coreout.MathCos:         mathUnary("cos", fd1(fdM.Cos), false),
	coreout.MathTan:         mathUnary("tan", fd1(fdM.Tan), false),
	coreout.MathAsin:        mathUnary("asin", fd1(fdM.Asin), false),
	coreout.MathAcos:        mathUnary("acos", fd1(fdM.Acos), false),
	coreout.MathAtan:        mathUnary("atan", fd1(fdM.Atan), false),
	coreout.MathSinh:        mathUnary("sinh", fd1(fdM.Sinh), true),
	coreout.MathCosh:        mathUnary("cosh", fd1(fdM.Cosh), true),
	coreout.MathTanh:        mathUnary("tanh", fd1(fdM.Tanh), false),
	coreout.MathAsinh:       mathUnary("asinh", fd1(fdM.Asinh), false),
	coreout.MathAcosh:       mathUnary("acosh", fd1(fdM.Acosh), false),
	coreout.MathAtanh:       mathUnary("atanh", fd1(fdM.Atanh), false),
	coreout.MathCbrt:        mathUnary("cbrt", fd1(fdM.Cbrt), false),
	coreout.MathFabs:        mathPlain("fabs", math.Abs),
	coreout.MathDegrees:     mathPlain("degrees", func(x float64) float64 { return x * coreout.RadToDeg }),
	coreout.MathRadians:     mathPlain("radians", func(x float64) float64 { return x * coreout.DegToRad }),
	coreout.MathAtan2:       mathBinary("atan2", func(y, x float64) (Value, error) { return checked(fdlibm.Eval2(fdM.Atan2, y, x), y, x) }),
	coreout.MathPow:         mathBinary("pow", mathPow),
	coreout.MathCopysign:    mathBinary("copysign", func(x, y float64) (Value, error) { return Float(math.Copysign(x, y)), nil }),
	coreout.MathIsnan:       mathPredicate("isnan", math.IsNaN),
	coreout.MathIsinf:       mathPredicate("isinf", func(x float64) bool { return math.IsInf(x, 0) }),
	coreout.MathIsfinite:    mathPredicate("isfinite", finite),
	coreout.MathFloor:       mathRound("floor", math.Floor),
	coreout.MathCeil:        mathRound("ceil", math.Ceil),
	coreout.MathTrunc:       mathRound("trunc", math.Trunc),
	coreout.MathHypot:       mathHypot,
	coreout.MathUlp:         mathUnary("ulp", mathUlp, false),
	coreout.MathLdexp:       mathLdexp,
	coreout.MathGcd:         (*Runtime).mathGcd,
	coreout.MathLcm:         (*Runtime).mathLcm,
	coreout.MathIsqrt:       (*Runtime).mathIsqrt,
	coreout.MathFactorial:   (*Runtime).mathFactorial,
	coreout.MathComb:        (*Runtime).mathComb,
	coreout.MathPerm:        (*Runtime).mathPerm,
	coreout.MathProd:        (*Runtime).mathProd,
	coreout.MathDist:        (*Runtime).mathDist,
	coreout.MathSumprod:     (*Runtime).mathSumprod,
	coreout.MathFsum:        (*Runtime).mathFsum,
	coreout.MathFmod:        mathBinary("fmod", mathFmod),
	coreout.MathRemainder:   mathBinary("remainder", mathRemainder),
	coreout.MathNextafter:   mathBinary("nextafter", mathNextafter),
	coreout.MathNextafterKw: (*Runtime).mathNextafterKw,
	coreout.MathModf:        mathModf,
	coreout.MathFrexp:       mathFrexp,
	coreout.MathIsclose:     mathIsclose,
	coreout.MathIscloseKw:   (*Runtime).isclose,
	coreout.MathExp2:        mathUnary("exp2", fd1(func(m fdM, x uint64) uint64 { m.Unfused = true; return m.Exp2(x) }), true),
	coreout.MathErf:         mathPlain("erf", fd1(fdM.Erf)),
	coreout.MathErfc:        mathPlain("erfc", fd1(fdM.Erfc)),
	coreout.MathGamma:       mathGamma("gamma", fdM.Tgamma),
	coreout.MathLgamma:      mathGamma("lgamma", fdM.Lgamma),
}

func lazyInit38() {
	for _, f := range []struct {
		name string
		fn   mathBody
	}{
		{"sqrt", mathSqrtFn}, {"exp", mathExpFn}, {"expm1", mathExpm1Fn}, {"log", mathLogFn},
		{"log2", mathLog2Fn}, {"log10", mathLog10Fn}, {"log1p", mathLog1pFn}, {"sin", mathSinFn},
		{"cos", mathCosFn}, {"tan", mathTanFn}, {"asin", mathAsinFn}, {"acos", mathAcosFn},
		{"atan", mathAtanFn}, {"sinh", mathSinhFn}, {"cosh", mathCoshFn}, {"tanh", mathTanhFn},
		{"asinh", mathAsinhFn}, {"acosh", mathAcoshFn}, {"atanh", mathAtanhFn}, {"cbrt", mathCbrtFn},
		{"fabs", mathFabsFn}, {"degrees", mathDegreesFn}, {"radians", mathRadiansFn}, {"atan2", mathAtan2Fn},
		{"pow", mathPowFn}, {"copysign", mathCopysignFn}, {"isnan", mathIsnanFn}, {"isinf", mathIsinfFn},
		{"isfinite", mathIsfiniteFn}, {"floor", mathFloorFn}, {"ceil", mathCeilFn}, {"trunc", mathTruncFn},
		{"hypot", mathHypotFn}, {"ulp", mathUlpFn}, {"ldexp", mathLdexpFn}, {"exp2", mathExp2Fn},
		{"erf", mathErfFn}, {"erfc", mathErfcFn}, {"gamma", mathGammaFn}, {"lgamma", mathLgammaFn},
	} {
		modFn("math", f.name, f.fn)
	}
}

func init() { lazyInits = append(lazyInits, lazyInit38) }
