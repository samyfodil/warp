//go:build amd64 || arm64

package runtime

import (
	"math"

	"github.com/samyfodil/warp/internal/py/model"
)

// coerceBytes is bytes of the content conv reads out of v: a bytes-like object the machine code
// cannot read itself, or what conv raises.
func (r *Runtime) coerceBytes(v Value, conv func(Value) (string, error)) (Value, error) {
	s, err := conv(v)
	if err != nil {
		return Value{}, err
	}
	return r.newBytes(s)
}

// coerceSlice is a slice bound as r.window takes it: an __index__ saturated to the int64 range.
func (r *Runtime) coerceSlice(v Value) (Value, error) {
	if !r.indexable(v) {
		return Value{}, raise("TypeError", "slice indices must be integers or None or have an __index__ method")
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return Value{}, err
	}
	b := r.bigOf(iv)
	switch {
	case b.IsInt64():
		return Int(b.Int64()), nil
	case b.Sign() < 0:
		return Int(math.MinInt64), nil
	}
	return Int(math.MaxInt64), nil
}

// coerceAffix is the argument of startswith or endswith with its first item that is no bytes or
// bytearray made bytes, in a tuple of the other items; an argument that is no tuple is made bytes
// or raises as the method's first argument.
func (r *Runtime) coerceAffix(v Value, name string) (Value, error) {
	u := r.unwrap(v)
	if u.Kind != model.KTuple {
		b, err := r.bytesArg(v)
		if err != nil {
			if r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "%s first arg must be bytes or a tuple of bytes, not %s", name, r.typeName(v))
			}
			return Value{}, err
		}
		return r.newBytes(b)
	}
	xs, err := r.items(u)
	if err != nil {
		return Value{}, err
	}
	out := make([]Value, len(xs))
	copy(out, xs)
	for i, x := range xs {
		if isBytesLike(x) {
			continue
		}
		b, err := r.bytesArg(x)
		if err != nil {
			return Value{}, err
		}
		if out[i], err = r.newBytes(b); err != nil {
			return Value{}, err
		}
		r.hold(out[i])
		break
	}
	return r.newTuple(out)
}

// coerceFill is the pad character of ljust, rjust or center made bytes of length one, as the method
// reads it.
func (r *Runtime) coerceFill(v Value, name string) (Value, error) {
	c, err := r.fillByte(v, name)
	if err != nil {
		return Value{}, err
	}
	return r.newBytes(string([]byte{c}))
}

// coerceJoin is the items of bytes.join's argument v as a tuple of bytes.
func (r *Runtime) coerceJoin(v Value) (Value, error) {
	xs, err := r.joinItems(v)
	if err != nil {
		return Value{}, err
	}
	parts := make([]Value, len(xs))
	for i, x := range xs {
		if !isBytesLike(x) && x.Kind != model.KMemView && !r.isBuffer(x) {
			return Value{}, raise("TypeError", "sequence item %d: expected a bytes-like object, %s found", i, r.typeName(x))
		}
		b, err := r.bytesArg(x)
		if err != nil {
			return Value{}, err
		}
		if parts[i], err = r.newBytes(b); err != nil {
			return Value{}, err
		}
		r.hold(parts[i])
	}
	return r.newTuple(parts)
}
