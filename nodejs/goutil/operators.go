package goutil

import (
	"math/big"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
)

// ToPrimitive is the abstract operation ToPrimitive(v, hint) for hint "default", "number" or
// "string": v when it is no object, else what its Symbol.toPrimitive returns, or else the first
// primitive its valueOf and toString return, in hint's order.
func ToPrimitive(r *js.Runtime, v js.Value, hint string) (js.Value, error) {
	if !v.IsObject() {
		return v, nil
	}
	sym, err := r.Symbol("toPrimitive")
	if err != nil {
		return js.Value{}, err
	}
	exotic, err := v.GetKey(sym)
	if err != nil {
		return js.Value{}, err
	}
	if !exotic.IsNullish() {
		if !exotic.IsFunction() {
			return js.Value{}, r.ThrowTypeError("%s is not a function", DefaultCallSite(exotic))
		}
		h, err := r.ToValue(hint)
		if err != nil {
			return js.Value{}, err
		}
		p, err := exotic.Call(v, h)
		if err != nil {
			return js.Value{}, err
		}
		if p.IsObject() {
			return js.Value{}, r.ThrowTypeError("Cannot convert object to primitive value")
		}
		return p, nil
	}
	order := []string{"valueOf", "toString"}
	if hint == "string" {
		order[0], order[1] = order[1], order[0]
	}
	for _, name := range order {
		f, err := v.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		if !f.IsFunction() {
			continue
		}
		p, err := f.Call(v)
		if err != nil {
			return js.Value{}, err
		}
		if !p.IsObject() {
			return p, nil
		}
	}
	return js.Value{}, r.ThrowTypeError("Cannot convert object to primitive value")
}

// DefaultCallSite is how V8 names a callee it has no source text for (BuildDefaultCallSite): its
// type, with the value itself for a string, number, boolean or null.
func DefaultCallSite(v js.Value) string {
	switch {
	case v.IsString():
		return `string "` + v.String() + `"`
	case v.IsNull():
		return "object null"
	case v.IsNumber(), v.IsBool():
		return v.TypeOf() + " " + v.String()
	}
	return v.TypeOf()
}

// Add is the + operator.
func Add(r *js.Runtime, a, b js.Value) (js.Value, error) {
	pa, err := ToPrimitive(r, a, "default")
	if err != nil {
		return js.Value{}, err
	}
	pb, err := ToPrimitive(r, b, "default")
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
	if pa.IsBigInt() || pb.IsBigInt() {
		if !pa.IsBigInt() || !pb.IsBigInt() {
			return js.Value{}, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		return r.NewBigInt(new(big.Int).Add(pa.ToBigInt(), pb.ToBigInt()))
	}
	na, err := pa.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	nb, err := pb.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	return r.ToValue(na + nb)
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
