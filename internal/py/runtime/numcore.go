package runtime

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The bodies of the numeric builtins that jitcore implements (docs/80): the machine code answers
// ints and floats itself and calls these for every other operand, and the Go bodies the oracle
// checks it against call them for all of them.

// powValue is pow(a, b[, m]); a modulus of None is no modulus.
func (r *Runtime) powValue(a, b, m Value) (Value, error) {
	if m.Kind != model.KNone && m.Kind != model.KUnbound {
		return r.pow3(a, b, m)
	}
	return r.binary(bytecode.OpPyPow, a, b)
}

// divmod is PyNumber_Divmod: nb_divmod, an instance's __divmod__ or the other's __rdivmod__, and the
// builtin numbers' own.
func (r *Runtime) divmod(a, b Value) (Value, error) {
	if isInstance(a) || isInstance(b) {
		fwd, hasFwd := r.special(a, "__divmod__")
		rev, hasRev := r.special(b, "__rdivmod__")
		if v, ok, err := r.objNumeric(a, b, fwd, hasFwd, rev, hasRev, "__rdivmod__"); ok {
			return v, err
		}
	}
	// The builtin numbers' nb_divmod computes on the numbers a subclass's instances carry, never
	// through the subclass's own // and %.
	ua, ub := r.unwrap(a), r.unwrap(b)
	number := func(v Value) bool { return isIntLike(v) || v.Kind == model.KFloat }
	if !number(ua) || !number(ub) {
		return Value{}, raise("TypeError", "unsupported operand type(s) for divmod(): '%s' and '%s'", r.typeName(a), r.typeName(b))
	}
	if ua.Kind == model.KFloat || ub.Kind == model.KFloat {
		if z, err := r.truth(ub); err == nil && !z {
			return Value{}, raise("ZeroDivisionError", "float divmod()")
		}
	}
	q, err := r.binary(bytecode.OpPyFloorDiv, ua, ub)
	if err != nil {
		return Value{}, err
	}
	m, err := r.binary(bytecode.OpPyMod, ua, ub)
	if err != nil {
		return Value{}, err
	}
	return r.newTuple([]Value{q, m})
}

// round is round(v[, nd]); nd is None when absent.
func (r *Runtime) round(v, nd Value) (Value, error) {
	if fn, ok := r.special(v, "__round__"); ok {
		if nd.Kind == model.KNone {
			return r.callSpecial(fn, v)
		}
		return r.callSpecial(fn, v, nd)
	}
	if nd.Kind != model.KNone {
		var err error
		if nd, err = r.toIndex(nd); err != nil {
			return Value{}, err
		}
	}
	switch {
	case v.Kind == model.KFloat:
		return r.roundFloat(math.Float64frombits(v.Payload), nd)
	case isIntLike(v):
		return r.roundInt(v, nd)
	}
	return Value{}, raise("TypeError", "type %s doesn't define __round__ method", r.typeName(v))
}

// sumFrom is acc plus xs[from:], as CPython 3.12's sum adds them, in its three phases: while the sum
// is an exact int in 64 bits, items that are exact ints or bools are added in a word; then, if the sum
// is an exact float, floats are added by Neumaier's compensated sum and ints in 64 bits plainly, the
// compensation applied when another item arrives; every item after is added generically. Each phase
// ends with the generic add of the item that ended it, and a phase never resumes. The machine code
// calls it from the int phase, with acc the word sum so far, or from the float phase, with comp the
// compensation so far. Each partial sum is garbage once the next exists: only the latest stays
// rooted.
func (r *Runtime) sumFrom(acc Value, xs []Value, from int, comp float64) (Value, error) {
	switch u := r.unwrap(acc); u.Kind {
	case value.KindString:
		return Value{}, raise("TypeError", "sum() can't sum strings [use ''.join(seq) instead]")
	case model.KBytes:
		return Value{}, raise("TypeError", "sum() can't sum bytes [use b''.join(seq) instead]")
	case model.KByteArray:
		return Value{}, raise("TypeError", "sum() can't sum bytearray [use b''.join(seq) instead]")
	}
	mark := len(r.roots)
	i := from
	var err error
	add := func() error {
		if acc, err = r.binary(bytecode.OpPyAdd, acc, xs[i]); err != nil {
			return err
		}
		i++
		r.dropRoots(mark)
		r.hold(acc)
		return nil
	}
	if acc.Kind == model.KInt || acc.Kind == value.KindBigInt {
		if n, ok := r.int64Of(acc); ok {
			for ; i < len(xs); i++ {
				x := xs[i]
				if !isIntLike(x) {
					break
				}
				v, ok := r.int64Of(x)
				if !ok || (n >= 0 && v > math.MaxInt64-n) || (n < 0 && v < math.MinInt64-n) {
					break
				}
				n += v
			}
			if acc, err = r.newBig(big.NewInt(n)); err != nil {
				return Value{}, err
			}
			r.hold(acc)
			if i < len(xs) {
				if err := add(); err != nil {
					return Value{}, err
				}
			}
		}
	}
	if acc.Kind == model.KFloat {
		f, c := math.Float64frombits(acc.Payload), comp
		for ; i < len(xs); i++ {
			x := xs[i]
			if x.Kind == model.KFloat {
				v := math.Float64frombits(x.Payload)
				t := f + v
				if math.Abs(f) >= math.Abs(v) {
					c += (f - t) + v
				} else {
					c += (v - t) + f
				}
				f = t
				continue
			}
			if u := r.unwrap(x); isIntLike(u) {
				if v, ok := r.int64Of(u); ok {
					f += float64(v)
					continue
				}
			}
			break
		}
		if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
			f += c
		}
		acc = Float(f)
		if i < len(xs) {
			if err := add(); err != nil {
				return Value{}, err
			}
		}
	}
	for i < len(xs) {
		if err := add(); err != nil {
			return Value{}, err
		}
	}
	return acc, nil
}

// minMax is min or max (want OpPyLt or OpPyGt) of the arguments, or of the items of the one argument,
// by the keywords key and default.
func (r *Runtime) minMax(name string, want bytecode.Op, args []Value, kw map[string]Value) (Value, error) {
	xs := args
	if len(args) == 0 {
		return Value{}, raise("TypeError", "%s expected at least 1 argument, got 0", name)
	}
	def, hasDef := kw["default"]
	if len(args) == 1 {
		var err error
		if xs, err = r.items(args[0]); err != nil {
			return Value{}, err
		}
	} else if hasDef {
		return Value{}, raise("TypeError", "Cannot specify a default for %s() with multiple positional arguments", name)
	}
	if len(xs) == 0 {
		if hasDef {
			return def, nil
		}
		return Value{}, raise("ValueError", "%s() iterable argument is empty", name)
	}
	keys, err := r.sortKeys(xs, kw["key"])
	if err != nil {
		return Value{}, err
	}
	best := 0
	for i := 1; i < len(xs); i++ {
		better, err := r.compare(want, keys[i], keys[best])
		if err != nil {
			return Value{}, err
		}
		if better {
			best = i
		}
	}
	return xs[best], nil
}
