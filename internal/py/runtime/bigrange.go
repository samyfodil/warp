package runtime

import (
	"fmt"
	"math"
	"math/big"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Ranges over any ints, CPython's longrange (docs/56 §7.48): a range's start, stop and step are
// Python ints, and one with a field that is not a small int takes the paths here, its length,
// items, membership, slices and iterators computed in math/big. A range whose fields and length all
// fit a C long iterates as a range_iterator, any other as a longrange_iterator, as in CPython.

// toIndex is v as an int, through __index__: a range bound or a sequence index.
func (r *Runtime) toIndex(v Value) (Value, error) {
	switch v.Kind {
	case model.KInt, value.KindBigInt:
		return v, nil
	case model.KBool:
		return Int(int64(v.Payload)), nil
	}
	if b, ok := r.baseOf(v); ok && isIntLike(b) {
		return r.toIndex(b)
	}
	if fn, ok := r.special(v, "__index__"); ok {
		iv, err := r.callSpecial(fn, v)
		if err != nil {
			return Value{}, err
		}
		return r.intResult(iv, "__index__")
	}
	return Value{}, raise("TypeError", "'%s' object cannot be interpreted as an integer", r.typeName(v))
}

// intResult is the int that special method name returned, as PyNumber_Index and PyNumber_Long take
// it: an exact int as it is, an instance of a strict subclass (bool too) as the int it carries,
// with CPython's DeprecationWarning, and anything else a TypeError.
func (r *Runtime) intResult(res Value, name string) (Value, error) {
	if res.Kind == model.KInt || res.Kind == value.KindBigInt {
		return res, nil
	}
	b, ok := r.baseOf(res)
	switch {
	case res.Kind == model.KBool:
		b = Int(int64(res.Payload))
	case !ok || !isIntLike(b):
		return Value{}, raise("TypeError", "%s returned non-int (type %s)", name, r.typeName(res))
	}
	// The warning can run Python, and res, which nothing else holds, carries b.
	mark := len(r.roots)
	r.hold(res)
	err := r.warn("DeprecationWarning", fmt.Sprintf("%s returned non-int (type %s).  The ability to return an instance of a strict subclass of int is deprecated, and may be removed in a future version of Python.", name, r.typeName(res)))
	r.dropRoots(mark)
	return b, err
}

// makeRange is range(stop) or range(start, stop[, step]).
func (r *Runtime) makeRange(args []Value) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		v, err := r.toIndex(a)
		if err != nil {
			return Value{}, err
		}
		r.hold(v) // across the next bound's __index__, which can run Python
		vals[i] = v
	}
	start, stop, step := Int(0), vals[0], Int(1)
	if len(vals) > 1 {
		start, stop = vals[0], vals[1]
	}
	if len(vals) > 2 {
		step = vals[2]
	}
	if start.Kind == model.KInt && stop.Kind == model.KInt && step.Kind == model.KInt {
		return r.newRange(int64(start.Payload), int64(stop.Payload), int64(step.Payload))
	}
	if r.bigOf(step).Sign() == 0 {
		return Value{}, raise("ValueError", "range() arg 3 must not be zero")
	}
	return r.newRangeOf(start, stop, step)
}

func (r *Runtime) newRangeOf(start, stop, step Value) (Value, error) {
	r.hold(start, stop, step)
	ref, err := r.newRecord(model.RecRange, start, stop, step)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KRange, Payload: uint64(ref)}), nil
}

// isBigRange reports a range with a field that is not a small int.
func (r *Runtime) isBigRange(v Value) bool {
	ref := mem.Ref(v.Payload)
	for i := range 3 {
		if r.field(ref, i).Kind == value.KindBigInt {
			return true
		}
	}
	return false
}

// rangeBig is a range's start, step and length in math/big.
func (r *Runtime) rangeBig(v Value) (start, step, n *big.Int) {
	ref := mem.Ref(v.Payload)
	start, stop, step := r.bigOf(r.field(ref, 0)), r.bigOf(r.field(ref, 1)), r.bigOf(r.field(ref, 2))
	n = new(big.Int)
	lo, hi, st := start, stop, step
	if step.Sign() < 0 {
		lo, hi, st = stop, start, new(big.Int).Neg(step)
	}
	if lo.Cmp(hi) < 0 {
		// (hi - lo - 1) / st + 1
		n.Sub(hi, lo)
		n.Sub(n, big.NewInt(1))
		n.Quo(n, st)
		n.Add(n, big.NewInt(1))
	}
	return start, step, n
}

// rangeIterFast reports whether CPython iterates range v, reversed when rev, with a range_iterator
// rather than a longrange_iterator: range_iter's and range_reverse's checks, against the C long
// of this run's platform.
func (r *Runtime) rangeIterFast(v Value, rev bool) bool {
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	if r.cLongSize() == 4 {
		lo, hi = math.MinInt32, math.MaxInt32
	}
	ref := mem.Ref(v.Payload)
	var f [3]int64
	for i := range f {
		b := r.bigOf(r.field(ref, i))
		if !b.IsInt64() || b.Int64() < lo || b.Int64() > hi {
			return false
		}
		f[i] = b.Int64()
	}
	start, stop, step := f[0], f[1], f[2]
	if rev {
		if step == lo {
			return false
		}
		// start - step must not overflow.
		if step > 0 && uint64(start)-uint64(lo) < uint64(step) || step < 0 && uint64(hi)-uint64(start) < uint64(-step) {
			return false
		}
	}
	var n uint64
	switch {
	case step > 0 && start < stop:
		n = 1 + (uint64(stop)-1-uint64(start))/uint64(step)
	case step < 0 && start > stop:
		n = 1 + (uint64(start)-1-uint64(stop))/(0-uint64(step))
	}
	if n > uint64(hi) {
		return false
	}
	// Forward, start + n*step must not overflow.
	return rev || n == 0 || step > 0 && stop <= hi-(step-1) || step < 0 && stop >= lo+(-1-step)
}

// bigRangeLen is len() of a big range: an OverflowError past sys.maxsize.
func (r *Runtime) bigRangeLen(v Value) (int, error) {
	_, _, n := r.rangeBig(v)
	if !n.IsInt64() || n.Int64() > math.MaxInt {
		return 0, raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	return int(n.Int64()), nil
}

// rangeItem is item i of a range, i an int that may be big and negative.
func (r *Runtime) rangeItem(v, key Value) (Value, error) {
	if !isIntLike(key) {
		k, err := r.toIndex(key)
		if err != nil {
			return Value{}, raise("TypeError", "range indices must be integers or slices, not %s", r.typeName(key))
		}
		key = k
	}
	start, step, n := r.rangeBig(v)
	i := r.bigOf(key)
	if i.Sign() < 0 {
		i = new(big.Int).Add(i, n)
	}
	if i.Sign() < 0 || i.Cmp(n) >= 0 {
		return Value{}, raise("IndexError", "range object index out of range")
	}
	return r.newBig(new(big.Int).Add(start, new(big.Int).Mul(i, step)))
}

// rangeNext is a forward iterator's item at pos, or ok false past the end.
func (r *Runtime) rangeNext(v Value, pos int) (Value, bool, error) {
	start, step, n := r.rangeBig(v)
	p := big.NewInt(int64(pos))
	if p.Cmp(n) >= 0 {
		return Value{}, false, nil
	}
	x, err := r.newBig(p.Add(start, p.Mul(p, step)))
	return x, err == nil, err
}

// rangeContains is x in a range, x an int.
func (r *Runtime) rangeContains(v, x Value) bool {
	start, step, n := r.rangeBig(v)
	if n.Sign() == 0 {
		return false
	}
	d := new(big.Int).Sub(r.bigOf(x), start)
	q, m := new(big.Int).QuoRem(d, step, new(big.Int))
	return m.Sign() == 0 && q.Sign() >= 0 && q.Cmp(n) < 0
}

// rangeSlice is a range sliced, its bounds computed in math/big as compute_slice does.
func (r *Runtime) rangeSlice(v, lo, hi, st Value) (Value, error) {
	start, step, n := r.rangeBig(v)
	sstep := big.NewInt(1)
	if st.Kind != model.KNone {
		s, err := r.toIndex(st)
		if err != nil {
			return Value{}, raise("TypeError", "slice indices must be integers or None or have an __index__ method")
		}
		sstep = r.bigOf(s)
		if sstep.Sign() == 0 {
			return Value{}, raise("ValueError", "slice step cannot be zero")
		}
	}
	neg := sstep.Sign() < 0
	bound := func(x Value, dflt *big.Int) (*big.Int, error) {
		if x.Kind == model.KNone {
			return dflt, nil
		}
		xi, err := r.toIndex(x)
		if err != nil {
			return nil, raise("TypeError", "slice indices must be integers or None or have an __index__ method")
		}
		b := new(big.Int).Set(r.bigOf(xi))
		lower, upper := big.NewInt(0), n
		if neg {
			lower, upper = big.NewInt(-1), new(big.Int).Sub(n, big.NewInt(1))
		}
		if b.Sign() < 0 {
			b.Add(b, n)
			if b.Cmp(lower) < 0 {
				b.Set(lower)
			}
		} else if b.Cmp(upper) > 0 {
			b.Set(upper)
		}
		return b, nil
	}
	dlo, dhi := big.NewInt(0), n
	if neg {
		dlo, dhi = new(big.Int).Sub(n, big.NewInt(1)), big.NewInt(-1)
	}
	slo, err := bound(lo, dlo)
	if err != nil {
		return Value{}, err
	}
	shi, err := bound(hi, dhi)
	if err != nil {
		return Value{}, err
	}
	at := func(i *big.Int) *big.Int { return new(big.Int).Add(start, new(big.Int).Mul(i, step)) }
	a, err := r.newBig(at(slo))
	if err != nil {
		return Value{}, err
	}
	b, err := r.newBig(at(shi))
	if err != nil {
		return Value{}, err
	}
	c, err := r.newBig(new(big.Int).Mul(step, sstep))
	if err != nil {
		return Value{}, err
	}
	return r.newRangeOf(a, b, c)
}

// reversedRange is the range reversed(v) iterates: from the last item back past the first.
func (r *Runtime) reversedRange(v Value) (Value, error) {
	start, step, n := r.rangeBig(v)
	last := new(big.Int).Add(start, new(big.Int).Mul(new(big.Int).Sub(n, big.NewInt(1)), step))
	a, err := r.newBig(last)
	if err != nil {
		return Value{}, err
	}
	b, err := r.newBig(new(big.Int).Sub(start, step))
	if err != nil {
		return Value{}, err
	}
	c, err := r.newBig(new(big.Int).Neg(step))
	if err != nil {
		return Value{}, err
	}
	if n.Sign() == 0 {
		a, b = Int(0), Int(0)
	}
	return r.newRangeOf(a, b, c)
}

// rangeEqual is range == range: the same items (CPython's range_richcompare).
func (r *Runtime) rangeEqual(a, b Value) bool {
	if a == b {
		return true
	}
	sa, ta, na := r.rangeBig(a)
	sb, tb, nb := r.rangeBig(b)
	switch {
	case na.Cmp(nb) != 0:
		return false
	case na.Sign() == 0:
		return true
	case sa.Cmp(sb) != 0:
		return false
	case na.Cmp(big.NewInt(1)) == 0:
		return true
	}
	return ta.Cmp(tb) == 0
}

// rangeHash is hash((len, start, step)), with None for the parts equality ignores.
func (r *Runtime) rangeHash(v Value) (uint64, error) {
	start, step, n := r.rangeBig(v)
	parts := make([]Value, 3)
	var err error
	if parts[0], err = r.newBig(n); err != nil {
		return 0, err
	}
	parts[1], parts[2] = None, None
	if n.Sign() != 0 {
		if parts[1], err = r.newBig(start); err != nil {
			return 0, err
		}
		if n.Cmp(big.NewInt(1)) != 0 {
			if parts[2], err = r.newBig(step); err != nil {
				return 0, err
			}
		}
	}
	t, err := r.newTuple(parts)
	if err != nil {
		return 0, err
	}
	return r.hash(t)
}

func rangeMethods() {
	def("count", model.KRange, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("count", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		if isIntLike(args[1]) && args[1].Kind != model.KBool {
			return Int(int64(b2i(r.rangeContains(args[0], args[1])))), nil
		}
		n := 0
		it, err := r.getIter(args[0])
		if err != nil {
			return Value{}, err
		}
		for {
			x, ok, err := r.next(it)
			if err != nil || !ok {
				return Int(int64(n)), err
			}
			if eq, err := r.equal(x, args[1]); err != nil {
				return Value{}, err
			} else if eq {
				n++
			}
		}
	})
	def("index", model.KRange, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("index", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		x := args[1]
		if isIntLike(x) {
			if !r.rangeContains(args[0], x) {
				return Value{}, raise("ValueError", "%s is not in range", r.repr(x))
			}
			start, step, _ := r.rangeBig(args[0])
			return r.newBig(new(big.Int).Quo(new(big.Int).Sub(r.bigOf(x), start), step))
		}
		it, err := r.getIter(args[0])
		if err != nil {
			return Value{}, err
		}
		for i := 0; ; i++ {
			y, ok, err := r.next(it)
			if err != nil {
				return Value{}, err
			}
			if !ok {
				return Value{}, raise("ValueError", "sequence.index(x): x not in sequence")
			}
			if eq, err := r.equal(y, x); err != nil {
				return Value{}, err
			} else if eq {
				return Int(int64(i)), nil
			}
		}
	})
}
