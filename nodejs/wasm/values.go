package wasm

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy/binary"
)

// Value types, and the JS API's conversions between JS values and wasm ones (ToWebAssemblyValue and
// ToJSValue).

const (
	tI32       binary.ValueType = 0x7f
	tI64       binary.ValueType = 0x7e
	tF32       binary.ValueType = 0x7d
	tF64       binary.ValueType = 0x7c
	tV128      binary.ValueType = 0x7b
	tFuncref   binary.ValueType = 0x70
	tExternref binary.ValueType = 0x6f
)

const typeIncompatible = "type incompatibility when transforming from/to JS"

// toWasm is ToWebAssemblyValue(v, t).
func (s *realm) toWasm(v js.Value, t binary.ValueType) (uint64, error) {
	switch t {
	case tI32:
		f, err := v.ToNumber()
		if err != nil {
			return 0, err
		}
		return uint64(uint32(toInt32(f))), nil
	case tI64:
		n, err := s.toI64(v)
		return uint64(n), err
	case tF32:
		f, err := v.ToNumber()
		if err != nil {
			return 0, err
		}
		return uint64(math.Float32bits(float32(f))), nil
	case tF64:
		f, err := v.ToNumber()
		if err != nil {
			return 0, err
		}
		return math.Float64bits(f), nil
	case tExternref:
		return s.externOf(v)
	case tFuncref:
		if v.IsNull() {
			return 0, nil
		}
		if ref, ok := s.funcRefOf(v); ok {
			return ref, nil
		}
	}
	return 0, s.r.ThrowTypeError("%s", typeIncompatible)
}

// toJS is ToJSValue(x, t).
func (s *realm) toJS(x uint64, t binary.ValueType) (js.Value, error) {
	switch t {
	case tI32:
		return s.val(int32(uint32(x))), nil
	case tI64:
		return s.r.NewBigInt(big.NewInt(int64(x)))
	case tF32:
		return s.val(float64(math.Float32frombits(uint32(x)))), nil
	case tF64:
		return s.val(math.Float64frombits(x)), nil
	case tExternref:
		return s.externValue(x)
	case tFuncref:
		if x == 0 {
			return s.val(nil), nil
		}
		return s.funcRefValue(x)
	}
	return js.Value{}, s.r.ThrowTypeError("%s", typeIncompatible)
}

// toInt32 is ECMAScript's ToInt32 of a number.
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Trunc(f)
	m := math.Mod(f, 4294967296)
	if m < 0 {
		m += 4294967296
	}
	return int32(uint32(m))
}

// toI64 is ToBigInt64(v): BigInt.asIntN(64, v) runs ToBigInt (a Number is a TypeError, a String
// parses, an object goes through ToPrimitive) and wraps to 64 bits.
func (s *realm) toI64(v js.Value) (int64, error) {
	ctor, err := s.r.Get("BigInt")
	if err != nil {
		return 0, err
	}
	asIntN, err := ctor.Get("asIntN")
	if err != nil {
		return 0, err
	}
	n, err := asIntN.Call(ctor, s.val(64), v)
	if err != nil {
		return 0, err
	}
	return n.ToBigInt().Int64(), nil
}

// externBase starts the handles JS values get as externrefs above any reference wasm makes itself
// (an immutable externref global's, refs.go).
const externBase = 1 << 48

// externOf is v as an externref: null is the null reference, anything else a handle to v.
func (s *realm) externOf(v js.Value) (uint64, error) {
	if v.IsNull() {
		return 0, nil
	}
	if s.externNext < externBase {
		s.externNext = externBase
	}
	s.externNext++
	if err := s.externs.Set(itoa(s.externNext), v); err != nil {
		return 0, err
	}
	return s.externNext, nil
}

func (s *realm) externValue(h uint64) (js.Value, error) {
	if h == 0 {
		return s.val(nil), nil
	}
	return s.externs.Get(itoa(h))
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
