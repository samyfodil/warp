package runtime

import (
	"math"
	"math/big"
)

// clinicParser is an Argument Clinic _PyArg_Parser: the function's name, how many leading
// parameters are positional-only, and the names of the rest.
type clinicParser struct {
	fname    string
	posonly  int
	keywords []string
}

// unpack is _PyArg_UnpackKeywords with no required keyword-only parameter.
func (p *clinicParser) unpack(args []Value, kwn []string, kwv []Value, minpos, maxpos int) ([]Value, error) {
	return p.unpackKw(args, kwn, kwv, minpos, maxpos, 0)
}

// unpackKw is _PyArg_UnpackKeywords: the arguments by parameter, a zero Value for one not given,
// the first minkw keyword-only parameters required.
func (p *clinicParser) unpackKw(args []Value, kwn []string, kwv []Value, minpos, maxpos, minkw int) ([]Value, error) {
	return p.parseKw(true, args, kwn, kwv, minpos, maxpos, minkw)
}

// checkKw is unpackKw's check alone, for a caller that keeps nothing of it: the arguments by
// parameter are not made.
func (p *clinicParser) checkKw(args []Value, kwn []string, kwv []Value, minpos, maxpos, minkw int) error {
	_, err := p.parseKw(false, args, kwn, kwv, minpos, maxpos, minkw)
	return err
}

// parseKw is unpackKw, its result made only when keep is set.
func (p *clinicParser) parseKw(keep bool, args []Value, kwn []string, kwv []Value, minpos, maxpos, minkw int) ([]Value, error) {
	maxargs := p.posonly + len(p.keywords)
	minposonly := min(p.posonly, minpos)
	reqlimit := minpos
	if minkw != 0 {
		reqlimit = maxpos + minkw
	}
	nargs, nkw := len(args), len(kwn)
	if nkw == 0 && minkw == 0 && minpos <= nargs && nargs <= maxpos {
		if !keep {
			return nil, nil
		}
		out := make([]Value, maxargs)
		copy(out, args)
		return out, nil
	}
	if nargs+nkw > maxargs {
		kw := ""
		if nargs == 0 {
			kw = "keyword "
		}
		return nil, raise("TypeError", "%s() takes at most %d %sargument%s (%d given)", p.fname, maxargs, kw, plural(maxargs), nargs+nkw)
	}
	if nargs > maxpos {
		if maxpos == 0 {
			return nil, raise("TypeError", "%s() takes no positional arguments", p.fname)
		}
		how := "exactly"
		if minpos < maxpos {
			how = "at most"
		}
		return nil, raise("TypeError", "%s() takes %s %d positional argument%s (%d given)", p.fname, how, maxpos, plural(maxpos), nargs)
	}
	if nargs < minposonly {
		how := "exactly"
		if minposonly < maxpos {
			how = "at least"
		}
		return nil, raise("TypeError", "%s() takes %s %d positional argument%s (%d given)", p.fname, how, minposonly, plural(minposonly), nargs)
	}
	var out []Value
	if keep {
		out = make([]Value, maxargs)
		copy(out, args)
	}
	left := nkw
	for i := max(nargs, p.posonly); i < maxargs; i++ {
		var cur Value
		if left > 0 {
			if j := indexOf(kwn, p.keywords[i-p.posonly]); j >= 0 {
				cur = kwv[j]
			}
		} else if i >= reqlimit {
			break
		}
		if keep {
			out[i] = cur
		}
		if cur.Kind != 0 {
			left--
		} else if i < minpos || maxpos <= i && i < reqlimit {
			return nil, raise("TypeError", "%s() missing required argument '%s' (pos %d)", p.fname, p.keywords[i-p.posonly], i+1)
		}
	}
	if left > 0 {
		for i := p.posonly; i < nargs; i++ {
			if indexOf(kwn, p.keywords[i-p.posonly]) >= 0 {
				return nil, raise("TypeError", "argument for %s() given by name ('%s') and position (%d)", p.fname, p.keywords[i-p.posonly], i+1)
			}
		}
		for _, k := range kwn {
			if indexOf(p.keywords, k) < 0 {
				return nil, raise("TypeError", "'%s' is an invalid keyword argument for %s()", k, p.fname)
			}
		}
		return nil, raise("TypeError", "invalid keyword argument for %s()", p.fname)
	}
	return out, nil
}

// clinicInt is the "int" converter, _PyLong_AsInt.
func (r *Runtime) clinicInt(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() || n.Int64() > math.MaxInt32 || n.Int64() < math.MinInt32 {
		return 0, raise("OverflowError", "Python int too large to convert to C int")
	}
	return int(n.Int64()), nil
}

// clinicLong is PyLong_AsLong: an index that fits the host's C long.
func (r *Runtime) clinicLong(v Value) (int64, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n, ok := r.cLong(r.bigOf(iv))
	if !ok {
		return 0, raise("OverflowError", "Python int too large to convert to C long")
	}
	return n, nil
}

// clinicOffT is _Py_off_t_converter: PyLong_AsLongLong where Py_off_t is a long long (Windows'
// HAVE_LARGEFILE_SUPPORT), PyLong_AsLong where it is a long.
func (r *Runtime) clinicOffT(v Value) (int64, error) {
	if r.cLongSize() == 8 {
		return r.clinicLong(v)
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() {
		return 0, raise("OverflowError", "int too big to convert")
	}
	return n.Int64(), nil
}

// clinicSsize is the "Py_ssize_t" converter: _PyNumber_Index, then PyLong_AsSsize_t.
func (r *Runtime) clinicSsize(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	if !n.IsInt64() {
		return 0, raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	return int(n.Int64()), nil
}

// clinicULong is _PyLong_UnsignedLong_Converter: an int, not negative, that fits a C unsigned long.
func (r *Runtime) clinicULong(v Value) (uint64, error) {
	if u := r.unwrap(v); isIntLike(u) && r.bigOf(u).Sign() < 0 {
		return 0, raise("ValueError", "value must be positive")
	}
	return r.asULong(v)
}

// asULong is PyLong_AsUnsignedLong: an int that fits the platform's C unsigned long.
func (r *Runtime) asULong(v Value) (uint64, error) {
	u := r.unwrap(v)
	if !isIntLike(u) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(u)
	if n.Sign() < 0 {
		return 0, raise("OverflowError", "can't convert negative value to unsigned int")
	}
	limit := uint64(math.MaxUint64)
	if r.cLongSize() == 4 {
		limit = math.MaxUint32
	}
	if !n.IsUint64() || n.Uint64() > limit {
		return 0, raise("OverflowError", "Python int too large to convert to C unsigned long")
	}
	return n.Uint64(), nil
}

// numberAsSsize is PyNumber_AsSsize_t(v, exc): an index; one no Py_ssize_t holds raises exc, or
// clamps to the nearest Py_ssize_t when exc is "".
func (r *Runtime) numberAsSsize(v Value, exc string) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.bigOf(iv)
	switch {
	case n.IsInt64():
		return int(n.Int64()), nil
	case exc != "":
		return 0, raise(exc, "cannot fit '%s' into an index-sized integer", r.typeName(v))
	case n.Sign() < 0:
		return math.MinInt, nil
	}
	return math.MaxInt, nil
}

// ulongMaskArg is an unsigned long bit field (getargs' "k", clinic's unsigned_long(bitwise=True)):
// an int, not any index, as PyLong_AsUnsignedLongMask takes it.
func (r *Runtime) ulongMaskArg(v Value, fn string, pos int) (uint64, error) {
	if !isIntLike(r.unwrap(v)) {
		return 0, raise("TypeError", "%s() argument %d must be int, not %s", fn, pos, r.argTypeName(v))
	}
	return r.longMask(v)
}

// clinicUintMask is "unsigned_int(bitwise=True)", PyLong_AsUnsignedLongMask truncated to 32 bits.
func (r *Runtime) clinicUintMask(v Value) (uint32, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	return uint32(new(big.Int).And(r.bigOf(iv), big.NewInt(math.MaxUint32)).Uint64()), nil
}

// longMask is PyLong_AsUnsignedLongMask: the low 64 bits of an index.
func (r *Runtime) longMask(v Value) (uint64, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := new(big.Int).And(r.bigOf(iv), new(big.Int).SetUint64(math.MaxUint64))
	return n.Uint64(), nil
}

// checkPositional is _PyArg_CheckPositional's error for n positional arguments.
func checkPositional(name string, n, lo, hi int) error {
	if n < lo {
		how := "at least "
		if lo == hi {
			how = ""
		}
		return raise("TypeError", "%s expected %s%d argument%s, got %d", name, how, lo, plural(lo), n)
	}
	how := "at most "
	if lo == hi {
		how = ""
	}
	return raise("TypeError", "%s expected %s%d argument%s, got %d", name, how, hi, plural(hi), n)
}

// clinicUnsigned is _PyLong_UnsignedInt_Converter (bits 32) and
// _PyLong_UnsignedLongLong_Converter (bits 64): an int, not negative, that fits.
func (r *Runtime) clinicUnsigned(v Value, bits int) (uint64, error) {
	iv := r.unwrap(v)
	if !isIntLike(iv) {
		return 0, raise("TypeError", "an integer is required")
	}
	n := r.bigOf(iv)
	switch {
	case n.Sign() < 0:
		return 0, raise("ValueError", "value must be positive")
	case bits == 32 && (!n.IsUint64() || n.Uint64() > math.MaxUint32):
		return 0, raise("OverflowError", "Python int too large for C unsigned int")
	case !n.IsUint64():
		return 0, raise("OverflowError", "int too big to convert")
	}
	return n.Uint64(), nil
}

// parseInt is PyArg_Parse's "i", which pid_t parses with: an index that fits a C int.
func (r *Runtime) parseInt(v Value) (int, error) {
	n, err := r.clinicLong(v)
	if err != nil {
		if r.errIs(err, "OverflowError") {
			if iv, ierr := r.toIndex(v); ierr == nil && r.bigOf(iv).Sign() < 0 {
				return 0, raise("OverflowError", "signed integer is less than minimum")
			}
			return 0, raise("OverflowError", "signed integer is greater than maximum")
		}
		return 0, err
	}
	switch {
	case n > math.MaxInt32:
		return 0, raise("OverflowError", "signed integer is greater than maximum")
	case n < math.MinInt32:
		return 0, raise("OverflowError", "signed integer is less than minimum")
	}
	return int(n), nil
}
