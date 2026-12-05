//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
)

// The Go bodies of the numeric builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

// methodArgs checks the call of a method of no arguments: its receiver, then nothing.
func methodArgs(holder, method string, args []Value) error {
	if len(args) == 0 {
		return raise("TypeError", "descriptor '%s' of '%s' object needs an argument", method, holder)
	}
	if len(args) != 1 {
		return raise("TypeError", "%s.%s() takes no arguments (%d given)", holder, method, len(args)-1)
	}
	return nil
}

func intBitLengthGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("int", "bit_length", args); err != nil {
		return Value{}, err
	}
	return Int(int64(new(big.Int).Abs(r.bigOf(args[0])).BitLen())), nil
}

func intBitCountGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("int", "bit_count", args); err != nil {
		return Value{}, err
	}
	n := 0
	for _, w := range new(big.Int).Abs(r.bigOf(args[0])).Bits() {
		n += bits.OnesCount(uint(w))
	}
	return Int(int64(n)), nil
}

func intIsIntegerGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("int", "is_integer", args); err != nil {
		return Value{}, err
	}
	return Bool(true), nil
}

func intSelfGo(method string, args []Value) (Value, error) {
	if err := methodArgs("int", method, args); err != nil {
		return Value{}, err
	}
	if args[0].Kind == model.KBool {
		return Int(int64(args[0].Payload)), nil
	}
	return args[0], nil
}

func intConjugateGo(r *Runtime, args []Value) (Value, error) { return intSelfGo("conjugate", args) }
func intCeilGo(r *Runtime, args []Value) (Value, error)      { return intSelfGo("__ceil__", args) }
func intFloorGo(r *Runtime, args []Value) (Value, error)     { return intSelfGo("__floor__", args) }
func intTruncGo(r *Runtime, args []Value) (Value, error)     { return intSelfGo("__trunc__", args) }

func intAsIntegerRatioGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("int", "as_integer_ratio", args); err != nil {
		return Value{}, err
	}
	n, err := r.newBig(r.bigOf(args[0]))
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{n, Int(1)})
}

func floatIsIntegerGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("float", "is_integer", args); err != nil {
		return Value{}, err
	}
	f := math.Float64frombits(args[0].Payload)
	return Bool(f == math.Trunc(f) && !math.IsInf(f, 0)), nil
}

func floatConjugateGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("float", "conjugate", args); err != nil {
		return Value{}, err
	}
	return args[0], nil
}

func ordGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "ord() takes exactly one argument (%d given)", len(args))
	}
	if v := r.unwrap(args[0]); isBytesLike(v) {
		s := r.bytesOf(v)
		if len(s) != 1 {
			return Value{}, raise("TypeError", "ord() expected a character, but string of length %d found", len(s))
		}
		return Int(int64(s[0])), nil
	}
	s, ok := r.strValue(args[0])
	if !ok {
		return Value{}, raise("TypeError", "ord() expected string of length 1, but %s found", r.typeName(args[0]))
	}
	if n := runeCount(s); n != 1 {
		return Value{}, raise("TypeError", "ord() expected a character, but string of length %d found", n)
	}
	c, _ := decodeRune(s)
	return Int(int64(c)), nil
}

func chrGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "chr() takes exactly one argument (%d given)", len(args))
	}
	n, err := r.clinicInt(args[0])
	if err != nil {
		return Value{}, err
	}
	if n < 0 || n > 0x10FFFF {
		return Value{}, raise("ValueError", "chr() arg not in range(0x110000)")
	}
	return r.newStr(runeString(rune(n)))
}

func radixGo(r *Runtime, name, prefix string, base int, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "%s() takes exactly one argument (%d given)", name, len(args))
	}
	iv, err := r.toIndex(args[0])
	if err != nil {
		return Value{}, err
	}
	n := r.bigOf(iv)
	sign := ""
	if n.Sign() < 0 {
		sign = "-"
	}
	return r.newStr(sign + prefix + new(big.Int).Abs(n).Text(base))
}

func binGo(r *Runtime, args []Value) (Value, error) { return radixGo(r, "bin", "0b", 2, args) }
func octGo(r *Runtime, args []Value) (Value, error) { return radixGo(r, "oct", "0o", 8, args) }
func hexGo(r *Runtime, args []Value) (Value, error) { return radixGo(r, "hex", "0x", 16, args) }

func floatToIntGo(r *Runtime, name string, args []Value, f func(float64) float64) (Value, error) {
	if err := methodArgs("float", name, args); err != nil {
		return Value{}, err
	}
	x := math.Float64frombits(args[0].Payload)
	switch {
	case math.IsNaN(x):
		return Value{}, raise("ValueError", "cannot convert float NaN to integer")
	case math.IsInf(x, 0):
		return Value{}, raise("OverflowError", "cannot convert float infinity to integer")
	}
	return r.toInt(Float(f(x)))
}

func floatTruncGo(r *Runtime, args []Value) (Value, error) {
	return floatToIntGo(r, "__trunc__", args, math.Trunc)
}

func floatFloorGo(r *Runtime, args []Value) (Value, error) {
	return floatToIntGo(r, "__floor__", args, math.Floor)
}

func floatCeilGo(r *Runtime, args []Value) (Value, error) {
	return floatToIntGo(r, "__ceil__", args, math.Ceil)
}

func floatAsIntegerRatioGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("float", "as_integer_ratio", args); err != nil {
		return Value{}, err
	}
	f := math.Float64frombits(args[0].Payload)
	switch {
	case math.IsNaN(f):
		return Value{}, raise("ValueError", "cannot convert NaN to integer ratio")
	case math.IsInf(f, 0):
		return Value{}, raise("OverflowError", "cannot convert Infinity to integer ratio")
	}
	q := new(big.Rat).SetFloat64(f)
	n, err := r.newBig(q.Num())
	if err != nil {
		return Value{}, err
	}
	d, err := r.newBig(q.Denom())
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{n, d})
}

func floatHexGo(r *Runtime, args []Value) (Value, error) {
	if err := methodArgs("float", "hex", args); err != nil {
		return Value{}, err
	}
	return r.newStr(floatHex(math.Float64frombits(args[0].Payload)))
}

func absGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("abs", args, 1, 1); err != nil {
		return Value{}, err
	}
	return r.absOf(args[0])
}

func powGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("pow", args, 2, 3); err != nil {
		return Value{}, err
	}
	mod := None
	if len(args) == 3 {
		mod = args[2]
	}
	return r.powValue(args[0], args[1], mod)
}

func minGo(r *Runtime, args []Value) (Value, error) {
	return r.minMax("min", bytecode.OpPyLt, args, nil)
}

func maxGo(r *Runtime, args []Value) (Value, error) {
	return r.minMax("max", bytecode.OpPyGt, args, nil)
}

func sumGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("sum", args, 1, 2); err != nil {
		return Value{}, err
	}
	xs, err := r.items(args[0])
	if err != nil {
		return Value{}, err
	}
	acc := Int(0)
	if len(args) == 2 {
		acc = args[1]
	}
	return r.sumFrom(acc, xs, 0, 0)
}

func divmodGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("divmod", args, 2, 2); err != nil {
		return Value{}, err
	}
	return r.divmod(args[0], args[1])
}

func roundGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("round", args, 1, 2); err != nil {
		return Value{}, err
	}
	nd := None
	if len(args) == 2 {
		nd = args[1]
	}
	return r.round(args[0], nd)
}
