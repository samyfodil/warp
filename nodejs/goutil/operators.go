package goutil

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
)

// Add is the + operator: a string on either side after ToPrimitive concatenates, else the sum of
// the two numeric values.
func Add(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if x, y, ok := numbers(a, b); ok {
		return r.Number(x + y), nil
	}
	pa, err := r.ToPrimitive(a)
	if err != nil {
		return js.Value{}, err
	}
	pb, err := r.ToPrimitive(b)
	if err != nil {
		return js.Value{}, err
	}
	if pa.IsString() || pb.IsString() {
		sa, err := pa.ToString()
		if err != nil {
			return js.Value{}, err
		}
		sb, err := pb.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(Concat(sa, sb))
	}
	return arith(r, pa, pb, func(x, y float64) float64 { return x + y }, (*big.Int).Add)
}

// Sub is the - operator.
func Sub(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if x, y, ok := numbers(a, b); ok {
		return r.Number(x - y), nil
	}
	return arith(r, a, b, func(x, y float64) float64 { return x - y }, (*big.Int).Sub)
}

// Dec is --v's value: v's numeric value less one, of its type.
func Dec(r *js.Runtime, v js.Value) (js.Value, error) {
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return r.Number(f - 1), nil
	}
	n, err := r.ToNumeric(v)
	if err != nil {
		return js.Value{}, err
	}
	if n.IsBigInt() {
		return r.NewBigInt(new(big.Int).Sub(n.ToBigInt(), big.NewInt(1)))
	}
	f, err := n.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return r.Number(f - 1), nil
}

// Mul is the * operator.
func Mul(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if x, y, ok := numbers(a, b); ok {
		return r.Number(x * y), nil
	}
	return arith(r, a, b, func(x, y float64) float64 { return x * y }, (*big.Int).Mul)
}

// Div is the / operator: a BigInt quotient truncates, and a zero BigInt divisor is a RangeError.
func Div(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if x, y, ok := numbers(a, b); ok {
		return r.Number(x / y), nil
	}
	na, nb, err := dividing(r, a, b)
	if err != nil {
		return js.Value{}, err
	}
	return arith(r, na, nb, func(x, y float64) float64 { return x / y }, (*big.Int).Quo)
}

// Mod is the % operator: the remainder takes the dividend's sign, and a zero BigInt divisor is a
// RangeError.
func Mod(r *js.Runtime, a, b js.Value) (js.Value, error) {
	if x, y, ok := numbers(a, b); ok {
		return r.Number(math.Mod(x, y)), nil
	}
	na, nb, err := dividing(r, a, b)
	if err != nil {
		return js.Value{}, err
	}
	return arith(r, na, nb, math.Mod, (*big.Int).Rem)
}

// dividing is ToNumeric of a dividend and a divisor, or the RangeError of a zero BigInt divisor.
func dividing(r *js.Runtime, a, b js.Value) (na, nb js.Value, err error) {
	if na, err = r.ToNumeric(a); err != nil {
		return
	}
	if nb, err = r.ToNumeric(b); err != nil {
		return
	}
	if na.IsBigInt() && nb.IsBigInt() && nb.ToBigInt().Sign() == 0 {
		e, err := r.NewError("RangeError", "Division by zero")
		if err != nil {
			return js.Value{}, js.Value{}, err
		}
		return js.Value{}, js.Value{}, r.Throw(e)
	}
	return na, nb, nil
}

// BitAnd is the & operator.
func BitAnd(r *js.Runtime, a, b js.Value) (js.Value, error) {
	return arith(r, a, b, func(x, y float64) float64 { return float64(value.ToInt32(x) & value.ToInt32(y)) }, (*big.Int).And)
}

// BitOr is the | operator.
func BitOr(r *js.Runtime, a, b js.Value) (js.Value, error) {
	return arith(r, a, b, func(x, y float64) float64 { return float64(value.ToInt32(x) | value.ToInt32(y)) }, (*big.Int).Or)
}

// Positive is v > 0.
func Positive(r *js.Runtime, v js.Value) (bool, error) {
	n, err := r.ToNumeric(v)
	if err != nil {
		return false, err
	}
	if n.IsBigInt() {
		return n.ToBigInt().Sign() > 0, nil
	}
	f, err := n.ToNumber()
	return f > 0, err
}

// numbers is a and b when both are Numbers, which the operators take as they are.
func numbers(a, b js.Value) (x, y float64, ok bool) {
	if !a.IsNumber() || !b.IsNumber() {
		return 0, 0, false
	}
	x, errA := a.ToNumber()
	y, errB := b.ToNumber()
	return x, y, errA == nil && errB == nil
}

// arith is a numeric operator on ToNumeric(a) and ToNumeric(b): f on two Numbers, g on two
// BigInts, and a TypeError for one of each.
func arith(r *js.Runtime, a, b js.Value, f func(x, y float64) float64, g func(z, x, y *big.Int) *big.Int) (js.Value, error) {
	na, err := r.ToNumeric(a)
	if err != nil {
		return js.Value{}, err
	}
	nb, err := r.ToNumeric(b)
	if err != nil {
		return js.Value{}, err
	}
	if na.IsBigInt() != nb.IsBigInt() {
		return js.Value{}, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	if na.IsBigInt() {
		return r.NewBigInt(g(new(big.Int), na.ToBigInt(), nb.ToBigInt()))
	}
	x, err := na.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	y, err := nb.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return r.Number(f(x, y)), nil
}

// Concat joins strings as JS concatenation does: a lone high surrogate at the end of one and a
// lone low one at the start of the next become one pair.
func Concat(parts ...string) string {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 0, n)
	for _, p := range parts {
		b = append(b, p...)
	}
	return wtf8.Canonicalize(string(b))
}
