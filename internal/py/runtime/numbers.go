package runtime

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Power and the bitwise operators. Bitwise operators take ints only; on two bools &, | and ^ give a
// bool.

func isBitOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpPyAnd, bytecode.OpPyOr, bytecode.OpPyXor, bytecode.OpPyLShift, bytecode.OpPyRShift:
		return true
	}
	return false
}

// smallBits is a bitwise operator on two small ints, false when the result needs a big int.
func smallBits(op bytecode.Op, x, y int64) (Value, bool, error) {
	switch op {
	case bytecode.OpPyAnd:
		return Int(x & y), true, nil
	case bytecode.OpPyOr:
		return Int(x | y), true, nil
	case bytecode.OpPyXor:
		return Int(x ^ y), true, nil
	}
	if y < 0 {
		return Value{}, true, raise("ValueError", "negative shift count")
	}
	if op == bytecode.OpPyRShift {
		return Int(x >> min(y, 63)), true, nil
	}
	if y < 63 {
		if s := x << y; s>>y == x && model.IsSmall(s) {
			return Int(s), true, nil
		}
	}
	return Value{}, false, nil
}

func (r *Runtime) bigBits(op bytecode.Op, x, y *big.Int) (Value, error) {
	z := new(big.Int)
	switch op {
	case bytecode.OpPyAnd:
		return r.newBig(z.And(x, y))
	case bytecode.OpPyOr:
		return r.newBig(z.Or(x, y))
	case bytecode.OpPyXor:
		return r.newBig(z.Xor(x, y))
	}
	if y.Sign() < 0 {
		return Value{}, raise("ValueError", "negative shift count")
	}
	if op == bytecode.OpPyRShift {
		if !y.IsInt64() {
			return Int(int64(min(x.Sign(), 0))), nil
		}
		return r.newBig(z.Rsh(x, uint(y.Int64())))
	}
	if x.Sign() == 0 {
		return Int(0), nil
	}
	if !y.IsInt64() {
		return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	if n := y.Int64(); n/8 > int64(r.opts.MemCap) {
		return Value{}, raise("MemoryError", "")
	}
	return r.newBig(z.Lsh(x, uint(y.Int64())))
}

// pow is a ** b on numbers: an int for a non-negative int exponent, else a float.
func (r *Runtime) pow(a, b Value) (Value, error) {
	if isIntLike(a) && isIntLike(b) {
		if a.Kind != value.KindBigInt && b.Kind != value.KindBigInt {
			x, y := int64(a.Payload), int64(b.Payload)
			if y >= 0 {
				if p, ok := smallPow(x, y); ok {
					return Int(p), nil
				}
			}
		}
		x, y := r.bigOf(a), r.bigOf(b)
		if y.Sign() >= 0 {
			if x.CmpAbs(big.NewInt(1)) <= 0 { // 0, 1 and -1: any exponent is cheap
				switch {
				case y.Sign() == 0, x.Sign() < 0 && y.Bit(0) == 0:
					return Int(1), nil
				}
				return r.newBig(x)
			}
			if !y.IsInt64() || float64(x.BitLen())*float64(y.Int64())/8 > float64(r.opts.MemCap) {
				return Value{}, raise("MemoryError", "")
			}
			return r.newBig(new(big.Int).Exp(x, y, nil))
		}
	}
	// ** in machine code runs the PyOpPow kernel, which hands off until the math table is pinned; a
	// pin that fails leaves it handing off.
	if r.m.ReadUint64(mem.HdrMathTab) == 0 {
		r.m.PinTable(value.TagHandlers, fdlibm.Table(), mem.HdrMathTab)
	}
	return floatPow(r.toFloat(a), r.toFloat(b))
}

// smallPow is x**y by squaring, false when the result leaves the small range.
func smallPow(x, y int64) (int64, bool) {
	acc := int64(1)
	for {
		if y&1 == 1 {
			hi, lo := bits.Mul64(uint64(abs(acc)), uint64(abs(x)))
			if hi != 0 || lo > model.MaxSmall {
				return 0, false
			}
			p := int64(lo)
			if (acc < 0) != (x < 0) {
				p = -p
			}
			acc = p
		}
		if y >>= 1; y == 0 {
			return acc, true
		}
		hi, lo := bits.Mul64(uint64(abs(x)), uint64(abs(x)))
		if hi != 0 || lo > model.MaxSmall {
			return 0, false
		}
		x = int64(lo)
	}
}

// floatPow is CPython's float_pow, minus complex results.
func floatPow(x, y float64) (Value, error) {
	switch {
	case y == 0:
		return Float(1), nil
	case math.IsNaN(x):
		return Float(x), nil
	case math.IsNaN(y):
		if x == 1 {
			return Float(1), nil
		}
		return Float(y), nil
	case x == 0 && y < 0:
		return Value{}, raise("ZeroDivisionError", "0.0 cannot be raised to a negative power")
	case x < 0 && y != math.Trunc(y) && !math.IsInf(y, 0):
		return Value{}, raise("NotImplementedError", "complex numbers are not supported")
	}
	p := fdlibm.Pow(x, y)
	if math.IsInf(p, 0) && !math.IsInf(x, 0) && !math.IsInf(y, 0) {
		return Value{}, raise("OverflowError", "(34, 'Numerical result out of range')")
	}
	return Float(p), nil
}

// pow3 is pow(a, b, m) as ternary_op tries each operand's nb_power in turn: a class's __pow__ on the
// first, then int's when all three are ints (their subclasses' values included), float's refusal or
// complex's wherever one is, else no operand takes it.
func (r *Runtime) pow3(a, b, m Value) (Value, error) {
	if fn, ok := r.special(a, "__pow__"); ok && fn.Kind != model.KBuiltin {
		res, err := r.callSpecial(fn, a, b, m)
		if err != nil || res.Kind != model.KNotImplemented {
			return res, err
		}
	}
	x, y, z := r.unwrap(a), r.unwrap(b), r.unwrap(m)
	if isIntLike(x) && isIntLike(y) && isIntLike(z) {
		return r.modPow(x, y, z)
	}
	for _, v := range []Value{x, y, z} {
		switch v.Kind {
		case model.KFloat:
			return Value{}, raise("TypeError", "pow() 3rd argument not allowed unless all arguments are integers")
		case model.KComplex:
			return Value{}, raise("ValueError", "complex modulo")
		}
	}
	return Value{}, raise("TypeError", "unsupported operand type(s) for ** or pow(): '%s', '%s', '%s'", r.typeName(a), r.typeName(b), r.typeName(m))
}

// modPow is the three-argument pow on ints: a negative exponent takes the modular inverse, and the
// result has the modulus's sign.
func (r *Runtime) modPow(a, b, m Value) (Value, error) {
	if !isIntLike(a) || !isIntLike(b) || !isIntLike(m) {
		return Value{}, raise("TypeError", "pow() 3rd argument not allowed unless all arguments are integers")
	}
	x, y, mod := r.bigOf(a), r.bigOf(b), r.bigOf(m)
	if mod.Sign() == 0 {
		return Value{}, raise("ValueError", "pow() 3rd argument cannot be 0")
	}
	am := new(big.Int).Abs(mod)
	if y.Sign() < 0 {
		inv := new(big.Int).ModInverse(new(big.Int).Mod(x, am), am)
		if inv == nil {
			return Value{}, raise("ValueError", "base is not invertible for the given modulus")
		}
		x, y = inv, new(big.Int).Neg(y)
	}
	z := new(big.Int).Exp(new(big.Int).Mod(x, am), y, am)
	if mod.Sign() < 0 && z.Sign() != 0 {
		z.Add(z, mod)
	}
	return r.newBig(z)
}

func (r *Runtime) invert(v Value) (Value, error) {
	switch v.Kind {
	case model.KInt, model.KBool:
		return Int(^int64(v.Payload)), nil
	case value.KindBigInt:
		return r.newBig(new(big.Int).Not(r.bigOf(v)))
	}
	if fn, ok := r.special(v, "__invert__"); ok {
		return r.callSpecial(fn, v)
	}
	return Value{}, raise("TypeError", "bad operand type for unary ~: '%s'", r.typeName(v))
}
