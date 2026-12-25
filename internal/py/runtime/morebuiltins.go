package runtime

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func moreBuiltins() {
	def("chr", 0, chrFn)
	def("ord", 0, ordFn)
	def("hex", 0, hexFn)
	def("oct", 0, octFn)
	def("bin", 0, binFn)
	def("divmod", 0, divmodFn)
	def("round", 0, roundFn)
	def("map", 0, func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 2 {
			return Value{}, raise("TypeError", "map() must have at least two arguments.")
		}
		its := make([]Value, len(args)-1)
		for i, a := range args[1:] {
			it, err := r.getIter(a)
			if err != nil {
				return Value{}, err
			}
			its[i] = it
		}
		ref, err := r.newRecord(model.RecMap, append([]Value{args[0]}, its...)...)
		if err != nil {
			return Value{}, err
		}
		return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
	})
	def("filter", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("filter", args, 2, 2); err != nil {
			return Value{}, err
		}
		it, err := r.getIter(args[1])
		if err != nil {
			return Value{}, err
		}
		ref, err := r.newRecord(model.RecFilter, args[0], it)
		if err != nil {
			return Value{}, err
		}
		return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
	})
	def("getattr", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getattr", args, 2, 3); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "getattr")
		if err != nil {
			return Value{}, err
		}
		if len(args) == 2 {
			v, err := r.getAttr(args[0], name)
			if err == nil {
				r.notePlan(args[0], args[1], name, true, false)
			}
			return v, err
		}
		v, ok, err := r.lookupAttr(args[0], name)
		if err == nil {
			r.notePlan(args[0], args[1], name, ok, false)
		}
		if !ok && err == nil {
			return args[2], nil
		}
		return v, err
	})
	def("hasattr", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("hasattr", args, 2, 2); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "hasattr")
		if err != nil {
			return Value{}, err
		}
		_, ok, err := r.lookupAttr(args[0], name)
		if err == nil {
			r.notePlan(args[0], args[1], name, ok, false)
		}
		return Bool(ok), err
	})
	def("setattr", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setattr", args, 3, 3); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "setattr")
		if err != nil {
			return Value{}, err
		}
		return None, r.setAttr(args[0], name, args[2])
	})
	def("delattr", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("delattr", args, 2, 2); err != nil {
			return Value{}, err
		}
		name, err := r.attrName(args[1], "delattr")
		if err != nil {
			return Value{}, err
		}
		return None, r.delAttr(args[0], name)
	})
	def("id", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("id", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.idOf(args[0])
	})
	def("ascii", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("ascii", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.textOf(args[0], "__repr__", true)
	})
	def("vars", 0, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("vars", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.locals()
		}
		switch args[0].Kind {
		case model.KModule:
			return r.moduleDictValue(args[0]), nil
		case value.KindFunction:
			d, err := r.funcDict(args[0])
			return Value{Kind: model.KDict, Payload: uint64(d)}, err
		case model.KType:
			return r.typeDict(int(args[0].Payload))
		case model.KObj, model.KExc:
			if allowed, slotted := r.slotNames(r.classOf(args[0])); slotted && !allowed["__dict__"] {
				return Value{}, raise("TypeError", "vars() argument must have __dict__ attribute")
			}
			if args[0].Kind == model.KObj || args[0].Kind == model.KExc {
				return r.instDictValue(args[0])
			}
			d, _, err := r.instDict(args[0], true)
			return Value{Kind: model.KDict, Payload: uint64(d)}, err
		case model.KClass:
			return r.newProxy(Value{Kind: model.KDict, Payload: uint64(args[0].Payload)})
		}
		return Value{}, raise("TypeError", "vars() argument must have __dict__ attribute")
	})
	def("remove", model.KList, listRemoveFn)
	def("clear", model.KDict, func(r *Runtime, args []Value) (Value, error) {
		if in := mem.Ref(r.heap.ObjInternal(uint32(args[0].Payload))); in != 0 && r.m.Cell(in).Tag == value.TagObject {
			// An instance's __dict__ is the instance's own storage: its attributes go, the view stays.
			keys, _ := r.dictRecords(mem.Ref(args[0].Payload))
			for _, k := range keys {
				if _, err := r.dictDelete(mem.Ref(args[0].Payload), k); err != nil {
					return Value{}, err
				}
			}
			return None, nil
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.adopt(args[0], d)
		return None, nil
	})
	def("bit_length", model.KInt, selfUnwrapped(intBitLengthFn))
	def("bit_length", value.KindBigInt, selfUnwrapped(intBitLengthFn))
	def("is_integer", model.KFloat, selfUnwrapped(floatIsIntegerFn))
	def("as_integer_ratio", model.KFloat, selfUnwrapped(floatAsIntegerRatioFn))
	for _, k := range []uint64{model.KInt, value.KindBigInt, model.KBool} {
		def("as_integer_ratio", k, selfUnwrapped(intAsIntegerRatioFn))
	}
}

func (r *Runtime) attrName(v Value, fn string) (string, error) {
	if v.Kind == value.KindString {
		return r.nameString(mem.Ref(v.Payload)), nil
	}
	s, ok := r.strValue(v)
	if !ok {
		return "", raise("TypeError", "attribute name must be string, not '%s'", r.typeName(v))
	}
	return s, nil
}

// roundFloat is round(x[, n]) on a float: the correctly rounded decimal (half to even on the
// exact binary value, as CPython's dtoa rounding is), an int when n is absent.
func (r *Runtime) roundFloat(f float64, nd Value) (Value, error) {
	if nd.Kind == model.KNone {
		switch {
		case math.IsNaN(f):
			return Value{}, raise("ValueError", "cannot convert float NaN to integer")
		case math.IsInf(f, 0):
			return Value{}, raise("OverflowError", "cannot convert float infinity to integer")
		}
		return r.toInt(Float(math.RoundToEven(f)))
	}
	n := r.bigOf(nd)
	if math.IsNaN(f) || math.IsInf(f, 0) || f == 0 {
		return Float(f), nil
	}
	// ndigits clamps to Py_ssize_t, as PyNumber_AsSsize_t(ndigits, NULL) does.
	if n.Sign() > 0 && (!n.IsInt64() || n.Int64() > 323) {
		return Float(f), nil
	}
	if !n.IsInt64() || n.Int64() < -308 {
		return Float(math.Copysign(0, f)), nil
	}
	if k := n.Int64(); k >= 0 {
		g, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', int(k), 64), 64)
		return Float(g), nil
	}
	// A negative n rounds to tens: scale exactly through big.Float, round half to even.
	pow := new(big.Float).SetPrec(2000).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(-n.Int64()), nil))
	q := new(big.Float).SetPrec(2000).Quo(new(big.Float).SetPrec(2000).SetFloat64(f), pow)
	i := roundHalfEven(q)
	g, _ := new(big.Float).SetPrec(2000).Mul(new(big.Float).SetInt(i), pow).Float64()
	if math.IsInf(g, 0) {
		return Value{}, raise("OverflowError", "rounded value too large to represent")
	}
	return Float(math.Copysign(g, f)), nil
}

func roundHalfEven(q *big.Float) *big.Int {
	fl, _ := q.Int(nil)
	frac := new(big.Float).Sub(q, new(big.Float).SetInt(fl))
	half := big.NewFloat(0.5)
	switch frac.Sign() {
	case 1:
		if c := frac.Cmp(half); c > 0 || c == 0 && fl.Bit(0) == 1 {
			fl.Add(fl, big.NewInt(1))
		}
	case -1:
		if c := frac.Neg(frac).Cmp(half); c > 0 || c == 0 && fl.Bit(0) == 1 {
			fl.Sub(fl, big.NewInt(1))
		}
	}
	return fl
}

// roundInt is round(i, n): i itself for n >= 0, else rounded half to even at 10**-n.
func (r *Runtime) roundInt(v, nd Value) (Value, error) {
	if v.Kind == model.KBool {
		v = Int(int64(v.Payload))
	}
	if nd.Kind == model.KNone || r.bigOf(nd).Sign() >= 0 {
		return v, nil
	}
	x := r.bigOf(v)
	// 10**-nd past twice |x| rounds it to 0.
	if k := new(big.Int).Neg(r.bigOf(nd)); k.Cmp(big.NewInt(int64(x.BitLen()+1))) >= 0 {
		return Int(0), nil
	}
	pow := new(big.Int).Exp(big.NewInt(10), new(big.Int).Neg(r.bigOf(nd)), nil)
	q, m := new(big.Int).DivMod(x, pow, new(big.Int))
	twice := new(big.Int).Lsh(m, 1)
	if c := twice.Cmp(pow); c > 0 || c == 0 && q.Bit(0) == 1 {
		q.Add(q, big.NewInt(1))
	}
	return r.newBig(q.Mul(q, pow))
}

// nextMap and nextFilter drive map and filter, calling back into Python per item.
func (r *Runtime) nextMap(ref mem.Ref) (Value, bool, error) {
	n := r.nfields(ref) - 1
	var buf [4]Value
	args := buf[:0]
	if n > len(buf) {
		args = make([]Value, 0, n)
	}
	args = args[:n]
	// With several iterators, each item is held across the next ones' __next__ and the call, and let
	// go of after it, as map_next's stack is.
	if n > 1 {
		defer r.dropRoots(len(r.roots))
	}
	for i := range args {
		x, ok, err := r.next(r.field(ref, 1+i))
		if !ok || err != nil {
			return Value{}, false, err
		}
		if n > 1 {
			r.hold(x)
		}
		args[i] = x
	}
	v, err := r.call(r.field(ref, 0), args)
	return v, err == nil, err
}

func (r *Runtime) nextFilter(ref mem.Ref) (Value, bool, error) {
	fn := r.field(ref, 0)
	mark := len(r.roots)
	for {
		r.loopPoint(mark)
		x, ok, err := r.next(r.field(ref, 1))
		if !ok || err != nil {
			return Value{}, false, err
		}
		test := x
		if fn.Kind != model.KNone {
			r.hold(x) // across the function and the result's __bool__
			if test, err = r.call(fn, []Value{x}); err != nil {
				return Value{}, false, err
			}
		}
		keep, err := r.truth(test)
		if err != nil {
			return Value{}, false, err
		}
		if keep {
			return x, true, nil
		}
	}
}

// rsplit is rsplit: split from the right at sep, or at runs of space when space is not nil, at
// most max times; the remainder keeps its leading whitespace.
func rsplit(s string, sep string, space func(rune) bool, max int) []string {
	if space != nil {
		var out []string
		for {
			s = strings.TrimRightFunc(s, space)
			if s == "" {
				break
			}
			if max >= 0 && len(out) == max {
				out = append(out, s)
				break
			}
			i := strings.LastIndexFunc(s, space)
			if i < 0 {
				out = append(out, s)
				break
			}
			_, size := decodeRune(s[i:])
			out = append(out, s[i+size:])
			s = s[:i]
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
	var out []string
	for max < 0 || len(out) < max {
		i := strings.LastIndex(s, sep)
		if i < 0 {
			break
		}
		out = append(out, s[i+len(sep):])
		s = s[:i]
	}
	out = append(out, s)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// idOf is id(v): an identity that is equal exactly when `is` is true. A value whose payload fits 32
// bits (a cell's ref, a small int) has a small int, its kind and payload, as CPython's is an address;
// any other a wider one, past every small one.
func (r *Runtime) idOf(v Value) (Value, error) {
	if id, ok := smallID(v); ok {
		return Int(id), nil
	}
	return r.newBig(bigID(v))
}

func smallID(v Value) (int64, bool) {
	if v.Kind == 0 || v.Payload >= 1<<32 {
		return 0, false
	}
	return int64(v.Kind<<32 | v.Payload), true
}

func bigID(v Value) *big.Int {
	return new(big.Int).Or(new(big.Int).Lsh(big.NewInt(int64(v.Kind)+1), 64), new(big.Int).SetUint64(v.Payload))
}
