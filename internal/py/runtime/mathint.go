package runtime

import (
	"math"
	"math/big"
	"math/bits"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The math module's integer and aggregate functions, as Modules/mathmodule.c of CPython 3.12 computes
// them. jitcore's kernels (py_mathint.go) answer the small cases and hand every other call to these.

func (r *Runtime) indexAll(args []Value) ([]*big.Int, error) {
	out := make([]*big.Int, len(args))
	for i, a := range args {
		v, err := r.toIndex(a)
		if err != nil {
			return nil, err
		}
		out[i] = r.bigOf(v)
	}
	return out, nil
}

func (r *Runtime) mathGcd(args []Value) (Value, error) {
	ns, err := r.indexAll(args)
	if err != nil {
		return Value{}, err
	}
	g := new(big.Int)
	for _, n := range ns {
		g.GCD(nil, nil, g, new(big.Int).Abs(n))
	}
	return r.newBig(g)
}

func (r *Runtime) mathLcm(args []Value) (Value, error) {
	ns, err := r.indexAll(args)
	if err != nil {
		return Value{}, err
	}
	l := big.NewInt(1)
	for _, n := range ns {
		a := new(big.Int).Abs(n)
		if a.Sign() == 0 || l.Sign() == 0 {
			l.SetInt64(0)
			continue
		}
		g := new(big.Int).GCD(nil, nil, l, a)
		l.Mul(l, a.Quo(a, g))
	}
	return r.newBig(l)
}

func (r *Runtime) mathIsqrt(args []Value) (Value, error) {
	if err := arity("isqrt", args, 1, 1); err != nil {
		return Value{}, err
	}
	ns, err := r.indexAll(args)
	if err != nil {
		return Value{}, err
	}
	if ns[0].Sign() < 0 {
		return Value{}, raise("ValueError", "isqrt() argument must be nonnegative")
	}
	return r.newBig(new(big.Int).Sqrt(ns[0]))
}

func (r *Runtime) mathFactorial(args []Value) (Value, error) {
	if err := arity("factorial", args, 1, 1); err != nil {
		return Value{}, err
	}
	ns, err := r.indexAll(args)
	if err != nil {
		return Value{}, err
	}
	n := ns[0]
	switch {
	case n.Sign() < 0:
		return Value{}, raise("ValueError", "factorial() not defined for negative values")
	case !n.IsInt64():
		return Value{}, raise("OverflowError", "factorial() argument should not exceed %d", int64(math.MaxInt64))
	}
	return r.newBig(new(big.Int).MulRange(1, n.Int64()))
}

// combPerm is the two arguments of comb and perm as non-negative ints.
func (r *Runtime) combPerm(args []Value) (n, k *big.Int, err error) {
	ns, err := r.indexAll(args)
	if err != nil {
		return nil, nil, err
	}
	if ns[0].Sign() < 0 {
		return nil, nil, raise("ValueError", "n must be a non-negative integer")
	}
	if ns[1].Sign() < 0 {
		return nil, nil, raise("ValueError", "k must be a non-negative integer")
	}
	return ns[0], ns[1], nil
}

// stepProduct is n(n-1)...(n-k+1), or for comb that over k!, by repeated exact steps; for an n
// MulRange and Binomial cannot take.
func stepProduct(n *big.Int, k int64, comb bool) *big.Int {
	res := new(big.Int).Set(n)
	f := new(big.Int)
	for i := int64(1); i < k; i++ {
		res.Mul(res, f.Sub(n, big.NewInt(i)))
		if comb {
			res.Quo(res, f.SetInt64(i+1))
		}
	}
	return res
}

func (r *Runtime) mathComb(args []Value) (Value, error) {
	if err := arity("comb", args, 2, 2); err != nil {
		return Value{}, err
	}
	n, k, err := r.combPerm(args)
	if err != nil {
		return Value{}, err
	}
	if n.Cmp(k) < 0 {
		return Int(0), nil
	}
	if nk := new(big.Int).Sub(n, k); nk.Cmp(k) < 0 {
		k = nk
	}
	if !k.IsInt64() {
		return Value{}, raise("OverflowError", "min(n - k, k) must not exceed %d", int64(math.MaxInt64))
	}
	ki := k.Int64()
	switch {
	case ki == 0:
		return Int(1), nil
	case ki == 1:
		return r.newBig(n)
	case n.IsInt64():
		return r.newBig(new(big.Int).Binomial(n.Int64(), ki))
	}
	return r.newBig(stepProduct(n, ki, true))
}

func (r *Runtime) mathPerm(args []Value) (Value, error) {
	if err := arity("perm", args, 1, 2); err != nil {
		return Value{}, err
	}
	if len(args) == 1 || args[1].Kind == model.KNone {
		return r.mathFactorial(args[:1])
	}
	n, k, err := r.combPerm(args)
	if err != nil {
		return Value{}, err
	}
	if n.Cmp(k) < 0 {
		return Int(0), nil
	}
	if !k.IsInt64() {
		return Value{}, raise("OverflowError", "k must not exceed %d", int64(math.MaxInt64))
	}
	ki := k.Int64()
	switch {
	case ki == 0:
		return Int(1), nil
	case ki == 1:
		return r.newBig(n)
	case n.IsInt64():
		return r.newBig(new(big.Int).MulRange(n.Int64()-ki+1, n.Int64()))
	}
	return r.newBig(stepProduct(n, ki, false))
}

// prodPositional is the error of prod called with n arguments by position, where it takes one.
func prodPositional(n int) error {
	if n > 2 {
		return raise("TypeError", "prod() takes at most 2 arguments (%d given)", n)
	}
	return raise("TypeError", "prod() takes exactly 1 positional argument (%d given)", n)
}

// mathProd is prod(iterable, start=1) with start, when given, the second argument.
func (r *Runtime) mathProd(args []Value) (Value, error) {
	if err := arity("prod", args, 1, 2); err != nil {
		return Value{}, err
	}
	it, err := r.getIter(args[0])
	if err != nil {
		return Value{}, err
	}
	r.hold(it)
	acc := Int(1)
	if len(args) == 2 {
		acc = args[1]
	}
	mark := len(r.roots)
	for {
		x, ok, err := r.next(it)
		if err != nil || !ok {
			return acc, err
		}
		// The item is held across the product: the left operand's method can let go of it and run
		// Python before the item's reflected one is called.
		r.hold(x)
		if acc, err = r.binary(bytecode.OpPyMul, acc, x); err != nil {
			return Value{}, err
		}
		// The last product and the item are let go of, as math_prod's Py_SETREF and Py_DECREF.
		r.keepRoots(mark, acc)
		if r.gcDue() {
			r.autoGC()
		}
	}
}

// mathFsum is fsum(seq) by CPython's msum: the exact sum of the floats kept as non-overlapping
// partials, rounded once (half to even across partials).
func (r *Runtime) mathFsum(args []Value) (Value, error) {
	if err := arity("fsum", args, 1, 1); err != nil {
		return Value{}, err
	}
	it, err := r.getIter(args[0])
	if err != nil {
		return Value{}, err
	}
	r.hold(it)
	var buf [32]float64
	p := buf[:0]
	var specialSum, infSum float64
	for {
		item, ok, err := r.next(it)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			break
		}
		x, err := r.floatArg(item)
		if err != nil {
			return Value{}, err
		}
		xsave := x
		i := 0
		for _, y := range p {
			if math.Abs(x) < math.Abs(y) {
				x, y = y, x
			}
			hi := x + y
			lo := y - (hi - x)
			if lo != 0 {
				p[i] = lo
				i++
			}
			x = hi
		}
		p = p[:i]
		if x == 0 {
			continue
		}
		if math.IsInf(x, 0) || math.IsNaN(x) {
			if !math.IsInf(xsave, 0) && !math.IsNaN(xsave) {
				return Value{}, raise("OverflowError", "intermediate overflow in fsum")
			}
			if math.IsInf(xsave, 0) {
				infSum += xsave
			}
			specialSum += xsave
			p = p[:0]
		} else {
			p = append(p, x)
		}
	}
	if specialSum != 0 || math.IsNaN(specialSum) {
		if math.IsNaN(infSum) {
			return Value{}, raise("ValueError", "-inf + inf in fsum")
		}
		return Float(specialSum), nil
	}
	hi := 0.0
	if n := len(p); n > 0 {
		n--
		hi = p[n]
		var lo float64
		for n > 0 {
			x := hi
			n--
			y := p[n]
			hi = x + y
			lo = y - (hi - x)
			if lo != 0 {
				break
			}
		}
		if n > 0 && (lo < 0 && p[n-1] < 0 || lo > 0 && p[n-1] > 0) {
			y := lo * 2
			x := hi + y
			if y == x-hi {
				hi = x
			}
		}
	}
	return Float(hi), nil
}

func (r *Runtime) mathDist(args []Value) (Value, error) {
	if err := arity("dist", args, 2, 2); err != nil {
		return Value{}, err
	}
	p, err := r.items(args[0])
	if err != nil {
		return Value{}, err
	}
	q, err := r.items(args[1])
	if err != nil {
		return Value{}, err
	}
	if len(p) != len(q) {
		return Value{}, raise("ValueError", "both points must have the same number of dimensions")
	}
	diffs := make([]float64, len(p))
	max, foundNaN := 0.0, false
	for i := range p {
		px, err := r.floatArg(p[i])
		if err != nil {
			return Value{}, err
		}
		qx, err := r.floatArg(q[i])
		if err != nil {
			return Value{}, err
		}
		x := math.Abs(px - qx)
		diffs[i] = x
		foundNaN = foundNaN || math.IsNaN(x)
		if x > max {
			max = x
		}
	}
	return Float(vectorNorm(diffs, max, foundNaN)), nil
}

// tripleLength is sumprod's running float total: three non-overlapping doubles.
type tripleLength struct{ hi, lo, tiny float64 }

func dlSum(a, b float64) (x, y float64) {
	x = a + b
	z := x - a
	return x, (a - (x - z)) + (b - z)
}

func (t tripleLength) fma(x, y float64) tripleLength {
	z := float64(x * y)
	zz := math.FMA(x, y, -z)
	sh, sl := dlSum(t.hi, z)
	r1h, r1l := dlSum(t.lo, zz)
	r2h, r2l := dlSum(r1h, sl)
	return tripleLength{sh, r2h, t.tiny + r1l + r2l}
}

func (t tripleLength) float() float64 {
	h, l := dlSum(t.lo, t.hi)
	return t.tiny + l + h
}

// sumprodFloats are a and b as sumprod's float path takes them: two floats, or a float and an exact
// int or bool that converts to one.
func (r *Runtime) sumprodFloats(a, b Value) (x, y float64, ok bool) {
	exactInt := func(v Value) bool { return v.Kind == model.KInt || v.Kind == model.KBool || v.Kind == value.KindBigInt }
	conv := func(v Value) (float64, bool) {
		if v.Kind == model.KFloat {
			return math.Float64frombits(v.Payload), true
		}
		f, err := r.floatArg(v)
		return f, err == nil
	}
	switch {
	case a.Kind == model.KFloat && (b.Kind == model.KFloat || exactInt(b)):
	case b.Kind == model.KFloat && exactInt(a):
	default:
		return 0, 0, false
	}
	if x, ok = conv(a); !ok {
		return 0, 0, false
	}
	y, ok = conv(b)
	return x, y, ok
}

// mathSumprod is sumprod(p, q): exact ints summed in a word, floats with extended precision (three
// doubles), anything else, and what either path gives up on, through * and +.
func (r *Runtime) mathSumprod(args []Value) (Value, error) {
	if err := arity("sumprod", args, 2, 2); err != nil {
		return Value{}, err
	}
	pit, err := r.getIter(args[0])
	if err != nil {
		return Value{}, err
	}
	r.hold(pit)
	qit, err := r.getIter(args[1])
	if err != nil {
		return Value{}, err
	}
	r.hold(qit)
	total := Int(0)
	add := func(v Value) error {
		var err error
		total, err = r.binary(bytecode.OpPyAdd, total, v)
		r.hold(total)
		return err
	}
	intPath, fltPath := true, true
	var intTotal int64
	intUsed, fltUsed := false, false
	var flt tripleLength
	pdone, qdone := false, false
	mark := len(r.roots)
	for {
		// What the last step held is let go of, the total kept, so a long input's items and products
		// do not pile up.
		r.keepRoots(mark, total)
		var p, q Value
		var pok, qok bool
		if !pdone {
			if p, pok, err = r.next(pit); err != nil {
				return Value{}, err
			}
			pdone = !pok
			if pok {
				r.hold(p) // across the next of the second iterator and the product, which can run Python
			}
		}
		if !qdone {
			if q, qok, err = r.next(qit); err != nil {
				return Value{}, err
			}
			qdone = !qok
			if qok {
				r.hold(q)
			}
		}
		finished := !pok && !qok
		if !finished && (!pok || !qok) {
			return Value{}, raise("ValueError", "Inputs are not the same length")
		}
		if intPath {
			if !finished {
				if ip, okp := r.longOf(p); okp {
					if iq, okq := r.longOf(q); okq {
						if prod, over := mulOverflow(ip, iq); !over && r.fitsCLong(prod) {
							if sum, over := addOverflow(intTotal, prod); !over && r.fitsCLong(sum) {
								intTotal, intUsed = sum, true
								continue
							}
						}
					}
				}
			}
			intPath = false
			if intUsed {
				v, err := r.newBig(big.NewInt(intTotal))
				if err != nil {
					return Value{}, err
				}
				if err := add(v); err != nil {
					return Value{}, err
				}
				intTotal, intUsed = 0, false
			}
		}
		if fltPath {
			if !finished {
				if x, y, ok := r.sumprodFloats(p, q); ok {
					if n := flt.fma(x, y); !math.IsInf(n.hi, 0) && !math.IsNaN(n.hi) {
						flt, fltUsed = n, true
						continue
					}
				}
			}
			fltPath = false
			if fltUsed {
				if err := add(Float(flt.float())); err != nil {
					return Value{}, err
				}
				flt, fltUsed = tripleLength{}, false
			}
		}
		if finished {
			return total, nil
		}
		prod, err := r.binary(bytecode.OpPyMul, p, q)
		if err != nil {
			return Value{}, err
		}
		r.hold(prod)
		if err := add(prod); err != nil {
			return Value{}, err
		}
	}
}

// longOf is v's value when v is an exact int (not a bool) that fits a C long, as sumprod's int path
// takes it.
func (r *Runtime) longOf(v Value) (int64, bool) {
	switch v.Kind {
	case model.KInt:
		return int64(v.Payload), r.fitsCLong(int64(v.Payload))
	case value.KindBigInt:
		return r.cLong(r.bigOf(v))
	}
	return 0, false
}

func mulOverflow(a, b int64) (int64, bool) {
	hi, lo := bits.Mul64(uint64(abs64(a)), uint64(abs64(b)))
	neg := (a < 0) != (b < 0)
	if hi != 0 || lo > math.MaxInt64+1 || lo == math.MaxInt64+1 && !neg {
		return 0, true
	}
	if neg {
		return -int64(lo), false
	}
	return int64(lo), false
}

func abs64(a int64) int64 {
	if a < 0 {
		return -a
	}
	return a
}

func addOverflow(a, b int64) (int64, bool) {
	s := a + b
	return s, (a >= 0) == (b >= 0) && (s >= 0) != (a >= 0)
}
