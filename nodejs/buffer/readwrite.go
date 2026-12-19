package buffer

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// The numeric reads and writes of lib/internal/buffer.js, with its checks and messages: an offset
// must be a number naming bytes inside the buffer (boundsError), a written value must fit
// (checkInt), and the variable-width methods take byteLength 1 to 6.

// boundsError is node's boundsError, called in the frames of chain: a non-integer is "an integer"
// out of range, a buffer too short for the read is ERR_BUFFER_OUT_OF_BOUNDS, anything else is out of
// range of [0 or 1, length].
func (s *state) boundsError(value js.Value, length float64, typ string, this js.Value, chain []bsite) error {
	r := s.r
	in := func(site bsite) []bsite { return append([]bsite{site}, chain...) }
	n, err := s.toNumber(value, this, in(sBoundsFloor))
	if err != nil {
		return err
	}
	if !value.IsNumber() || math.Floor(n) != n {
		if err := errors.ValidateNumber(r, value, typ, nil, nil); err != nil {
			return s.thrown(err, this, in(sBoundsValidate)...)
		}
		name := typ
		if name == "" {
			name = "offset"
		}
		return s.thrown(errors.OutOfRange(r, name, "an integer", value, false), this, in(sBoundsInteger)...)
	}
	if length < 0 {
		return s.thrown(outOfBounds(r, ""), this, in(sBoundsShort)...)
	}
	name, low := typ, "0"
	if name == "" {
		name = "offset"
	} else {
		low = "1"
	}
	return s.thrown(errors.OutOfRange(r, name, ">= "+low+" and <= "+s.num(length).String(), value, false), this, in(sBoundsRange)...)
}

// at checks offset for size bytes as node does (validateNumber, then buf[offset] and
// buf[offset + size - 1] must exist), in the frames of at, and gives the buffer's bytes and the
// offset; an undefined offset is 0 (a method's default).
func (s *state) at(this, offsetV js.Value, size int, at *rwAt) ([]byte, int, error) {
	if offsetV.IsUndefined() {
		offsetV = s.num(0)
	}
	return s.atExact(this, offsetV, size, at)
}

// atExact is at without the default.
func (s *state) atExact(this, offsetV js.Value, size int, at *rwAt) ([]byte, int, error) {
	r := s.r
	if err := errors.ValidateNumber(r, offsetV, "offset", nil, nil); err != nil {
		return nil, 0, s.thrown(err, this, at.validate...)
	}
	b := s.bytes(this)
	n, _ := offsetV.ToNumber()
	if !isInteger(n) || n < 0 || n+float64(size) > float64(len(b)) {
		// lib/internal/buffer.js's boundsError(offset, this.length - size), this.length a [[Get]].
		l, err := s.viewNum(this, "length")
		if err != nil {
			return nil, 0, err
		}
		return nil, 0, s.boundsError(offsetV, l-float64(size), "", this, at.bounds)
	}
	return b, int(n), nil
}

// readN reads size bytes at offsetV, checked in the frames of at.
func (s *state) readN(this, offsetV js.Value, size int, le, signed bool, at *rwAt) (js.Value, error) {
	b, off, err := s.at(this, offsetV, size, at)
	if err != nil {
		return js.Value{}, err
	}
	v := readUnsigned(b[off:off+size], size, le)
	if signed {
		return s.r.ToValue(float64(signExtend(v, size)))
	}
	return s.r.ToValue(float64(v))
}

func readUnsigned(b []byte, size int, le bool) uint64 {
	var v uint64
	for i := 0; i < size; i++ {
		var c byte
		if le {
			c = b[size-1-i]
		} else {
			c = b[i]
		}
		v = v<<8 | uint64(c)
	}
	return v
}

func signExtend(v uint64, size int) int64 {
	shift := 64 - 8*uint(size)
	return int64(v<<shift) >> shift
}

// writeBytes is how node's writes store value in size bytes: the low four from ToUint32(value), the
// two above from ToUint32(Math.floor(value * 2 ** -32)).
func writeBytes(b []byte, value float64, size int, le bool) {
	lo := uint64(toUint32(value))
	v := lo
	if size > 4 {
		hi := uint64(toUint32(math.Floor(value * (1.0 / (1 << 32)))))
		v = hi<<32 | lo
	}
	for i := 0; i < size; i++ {
		c := byte(v >> (8 * uint(i)))
		if le {
			b[i] = c
		} else {
			b[size-1-i] = c
		}
	}
}

// rangeText is checkInt's description of [min, max] for byteLength bytes.
func rangeText(min, max float64, size int, bigint bool) string {
	n := ""
	if bigint {
		n = "n"
	}
	if size > 4 {
		bits := strconv.Itoa(size * 8)
		if min == 0 {
			return ">= 0" + n + " and < 2" + n + " ** " + bits + n
		}
		bits1 := strconv.Itoa(size*8 - 1)
		return ">= -(2" + n + " ** " + bits1 + n + ") and < 2" + n + " ** " + bits1 + n
	}
	return ">= " + fmtNum(min) + n + " and <= " + fmtNum(max) + n
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func (s *state) addReadWriteMethods() error {
	r, p := s.r, s.proto
	type entry struct {
		names  []string
		fnName string
		length int
		f      js.Func
	}
	read := func(size int, le, signed bool, at *rwAt) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			return s.readN(call.This, call.Argument(0), size, le, signed, at)
		}
	}
	readBig := func(le, signed bool, at *rwAt) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			b, off, err := s.at(call.This, call.Argument(0), 8, at)
			if err != nil {
				return js.Value{}, err
			}
			v := readUnsigned(b[off:off+8], 8, le)
			if signed {
				return r.NewBigInt(big.NewInt(int64(v)))
			}
			return r.NewBigInt(new(big.Int).SetUint64(v))
		}
	}
	readFloat := func(size int, le bool, at *rwAt) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			b, off, err := s.at(call.This, call.Argument(0), size, at)
			if err != nil {
				return js.Value{}, err
			}
			v := readUnsigned(b[off:off+size], size, le)
			if size == 4 {
				return r.ToValue(float64(math.Float32frombits(uint32(v))))
			}
			return r.ToValue(math.Float64frombits(v))
		}
	}
	// readVar is readUIntLE / readUIntBE / readIntLE / readIntBE(offset, byteLength).
	readVar := func(le, signed bool, at *varRead) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			offset, byteLength := call.Argument(0), call.Argument(1)
			if offset.IsUndefined() {
				return js.Value{}, s.thrown(errors.ArgType(r, "offset", []string{"number"}, offset), call.This, at.noOffset)
			}
			if n, ok := byteSize(byteLength); ok {
				return s.readN(call.This, offset, n, le, signed, at.sized[n])
			}
			return js.Value{}, s.boundsError(byteLength, 6, "byteLength", call.This, []bsite{at.byteLength})
		}
	}
	write := func(size int, le bool, min, max float64, at *intWrite) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			offset := call.Argument(1)
			if offset.IsUndefined() {
				offset = s.num(0)
			}
			return s.writeInt(call.This, call.Argument(0), offset, size, le, min, max, at)
		}
	}
	writeVar := func(le, signed bool, at *varWrite) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			value, offset, byteLength := call.Argument(0), call.Argument(1), call.Argument(2)
			if size, ok := byteSize(byteLength); ok {
				lo, hi := 0.0, math.Pow(2, float64(8*size))-1
				if signed {
					lo, hi = -math.Pow(2, float64(8*size-1)), math.Pow(2, float64(8*size-1))-1
				}
				return s.writeInt(call.This, value, offset, size, le, lo, hi, at.sized[size])
			}
			return js.Value{}, s.boundsError(byteLength, 6, "byteLength", call.This, []bsite{at.byteLength})
		}
	}
	writeBig := func(le, signed bool, at *bigWrite) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			return s.writeBigInt(call.This, call.Argument(0), call.Argument(1), le, signed, at)
		}
	}
	writeFloat := func(size int, le bool, at *floatWrite) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			v, err := s.toNumber(call.Argument(0), call.This, at.value)
			if err != nil {
				return js.Value{}, err
			}
			b, off, err := s.at(call.This, call.Argument(1), size, &at.at)
			if err != nil {
				return js.Value{}, err
			}
			var bits uint64
			if size == 4 {
				bits = uint64(math.Float32bits(float32(v)))
			} else {
				bits = math.Float64bits(v)
			}
			dst := b[off : off+size]
			if size == 4 {
				if le {
					binary.LittleEndian.PutUint32(dst, uint32(bits))
				} else {
					binary.BigEndian.PutUint32(dst, uint32(bits))
				}
			} else if le {
				binary.LittleEndian.PutUint64(dst, bits)
			} else {
				binary.BigEndian.PutUint64(dst, bits)
			}
			return r.ToValue(off + size)
		}
	}
	u := func(size int) float64 { return math.Pow(2, float64(8*size)) - 1 }
	smin := func(size int) float64 { return -math.Pow(2, float64(8*size-1)) }
	smax := func(size int) float64 { return math.Pow(2, float64(8*size-1)) - 1 }
	entries := []entry{
		{[]string{"readBigUInt64LE", "readBigUint64LE"}, "readBigUInt64LE", 0, readBig(true, false, rdBigUInt64L)},
		{[]string{"readBigUInt64BE", "readBigUint64BE"}, "readBigUInt64BE", 0, readBig(false, false, rdBigUInt64B)},
		{[]string{"readBigInt64LE"}, "readBigInt64LE", 0, readBig(true, true, rdBigInt64L)},
		{[]string{"readBigInt64BE"}, "readBigInt64BE", 0, readBig(false, true, rdBigInt64B)},
		{[]string{"writeBigUInt64LE", "writeBigUint64LE"}, "writeBigUInt64LE", 1, writeBig(true, false, wrBigUInt64LE)},
		{[]string{"writeBigUInt64BE", "writeBigUint64BE"}, "writeBigUInt64BE", 1, writeBig(false, false, wrBigUInt64BE)},
		{[]string{"writeBigInt64LE"}, "writeBigInt64LE", 1, writeBig(true, true, wrBigInt64LE)},
		{[]string{"writeBigInt64BE"}, "writeBigInt64BE", 1, writeBig(false, true, wrBigInt64BE)},
		{[]string{"readUIntLE", "readUintLE"}, "readUIntLE", 2, readVar(true, false, rdUIntLE)},
		{[]string{"readUInt32LE", "readUint32LE"}, "readUInt32LE", 0, read(4, true, false, rdUInt32LE)},
		{[]string{"readUInt16LE", "readUint16LE"}, "readUInt16LE", 0, read(2, true, false, rdUInt16LE)},
		{[]string{"readUInt8", "readUint8"}, "readUInt8", 0, read(1, true, false, rdUInt8)},
		{[]string{"readUIntBE", "readUintBE"}, "readUIntBE", 2, readVar(false, false, rdUIntBE)},
		{[]string{"readUInt32BE", "readUint32BE"}, "readUInt32BE", 0, read(4, false, false, rdUInt32BE)},
		{[]string{"readUInt16BE", "readUint16BE"}, "readUInt16BE", 0, read(2, false, false, rdUInt16BE)},
		{[]string{"readIntLE"}, "readIntLE", 2, readVar(true, true, rdIntLE)},
		{[]string{"readInt32LE"}, "readInt32LE", 0, read(4, true, true, rdInt32LE)},
		{[]string{"readInt16LE"}, "readInt16LE", 0, read(2, true, true, rdInt16LE)},
		{[]string{"readInt8"}, "readInt8", 0, read(1, true, true, rdInt8)},
		{[]string{"readIntBE"}, "readIntBE", 2, readVar(false, true, rdIntBE)},
		{[]string{"readInt32BE"}, "readInt32BE", 0, read(4, false, true, rdInt32BE)},
		{[]string{"readInt16BE"}, "readInt16BE", 0, read(2, false, true, rdInt16BE)},
		{[]string{"writeUIntLE", "writeUintLE"}, "writeUIntLE", 3, writeVar(true, false, wrUIntLE)},
		{[]string{"writeUInt32LE", "writeUint32LE"}, "writeUInt32LE", 1, write(4, true, 0, u(4), wrUInt32LE)},
		{[]string{"writeUInt16LE", "writeUint16LE"}, "writeUInt16LE", 1, write(2, true, 0, u(2), wrUInt16LE)},
		{[]string{"writeUInt8", "writeUint8"}, "writeUInt8", 1, write(1, true, 0, u(1), wrUInt8)},
		{[]string{"writeUIntBE", "writeUintBE"}, "writeUIntBE", 3, writeVar(false, false, wrUIntBE)},
		{[]string{"writeUInt32BE", "writeUint32BE"}, "writeUInt32BE", 1, write(4, false, 0, u(4), wrUInt32BE)},
		{[]string{"writeUInt16BE", "writeUint16BE"}, "writeUInt16BE", 1, write(2, false, 0, u(2), wrUInt16BE)},
		{[]string{"writeIntLE"}, "writeIntLE", 3, writeVar(true, true, wrIntLE)},
		{[]string{"writeInt32LE"}, "writeInt32LE", 1, write(4, true, smin(4), smax(4), wrInt32LE)},
		{[]string{"writeInt16LE"}, "writeInt16LE", 1, write(2, true, smin(2), smax(2), wrInt16LE)},
		{[]string{"writeInt8"}, "writeInt8", 1, write(1, true, smin(1), smax(1), wrInt8)},
		{[]string{"writeIntBE"}, "writeIntBE", 3, writeVar(false, true, wrIntBE)},
		{[]string{"writeInt32BE"}, "writeInt32BE", 1, write(4, false, smin(4), smax(4), wrInt32BE)},
		{[]string{"writeInt16BE"}, "writeInt16BE", 1, write(2, false, smin(2), smax(2), wrInt16BE)},
		// On a little-endian host the LE methods are node's Forwards ones.
		{[]string{"readFloatLE"}, "readFloatForwards", 0, readFloat(4, true, rdFloatLE)},
		{[]string{"readFloatBE"}, "readFloatBackwards", 0, readFloat(4, false, rdFloatBE)},
		{[]string{"readDoubleLE"}, "readDoubleForwards", 0, readFloat(8, true, rdDoubleLE)},
		{[]string{"readDoubleBE"}, "readDoubleBackwards", 0, readFloat(8, false, rdDoubleBE)},
		{[]string{"writeFloatLE"}, "writeFloatForwards", 1, writeFloat(4, true, wrFloatLE)},
		{[]string{"writeFloatBE"}, "writeFloatBackwards", 1, writeFloat(4, false, wrFloatBE)},
		{[]string{"writeDoubleLE"}, "writeDoubleForwards", 1, writeFloat(8, true, wrDoubleLE)},
		{[]string{"writeDoubleBE"}, "writeDoubleBackwards", 1, writeFloat(8, false, wrDoubleBE)},
	}
	// node assigns them in this order: the uppercase names first, their lowercase aliases among them.
	fns := map[string]js.Value{}
	for _, e := range entries {
		fn, err := s.jsFn(e.fnName, e.length, e.f)
		if err != nil {
			return err
		}
		for _, n := range e.names {
			fns[n] = fn
		}
	}
	order := []string{
		"readBigUInt64LE", "readBigUInt64BE", "readBigUint64LE", "readBigUint64BE", "readBigInt64LE", "readBigInt64BE",
		"writeBigUInt64LE", "writeBigUInt64BE", "writeBigUint64LE", "writeBigUint64BE", "writeBigInt64LE", "writeBigInt64BE",
		"readUIntLE", "readUInt32LE", "readUInt16LE", "readUInt8", "readUIntBE", "readUInt32BE", "readUInt16BE",
		"readUintLE", "readUint32LE", "readUint16LE", "readUint8", "readUintBE", "readUint32BE", "readUint16BE",
		"readIntLE", "readInt32LE", "readInt16LE", "readInt8", "readIntBE", "readInt32BE", "readInt16BE",
		"writeUIntLE", "writeUInt32LE", "writeUInt16LE", "writeUInt8", "writeUIntBE", "writeUInt32BE", "writeUInt16BE",
		"writeUintLE", "writeUint32LE", "writeUint16LE", "writeUint8", "writeUintBE", "writeUint32BE", "writeUint16BE",
		"writeIntLE", "writeInt32LE", "writeInt16LE", "writeInt8", "writeIntBE", "writeInt32BE", "writeInt16BE",
		"readFloatLE", "readFloatBE", "readDoubleLE", "readDoubleBE", "writeFloatLE", "writeFloatBE", "writeDoubleLE", "writeDoubleBE",
	}
	for _, n := range order {
		fns[n] = fns[n].Keep()
		if err := p.Set(n, fns[n]); err != nil {
			return err
		}
	}
	s.readWrites = fns
	return nil
}

// byteSize is a variable-width read's or write's byteLength when it is one of 1 to 6.
func byteSize(v js.Value) (int, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	n, _ := v.ToNumber()
	if n >= 1 && n <= 6 && n == math.Trunc(n) {
		return int(n), true
	}
	return 0, false
}

// writeInt is writeU_Int<N><LE|BE>, in the frames of at: value converted to a number and
// range-checked (before the offset for two or more bytes, after its type check for one), then stored.
func (s *state) writeInt(this, valueV, offsetV js.Value, size int, le bool, min, max float64, at *intWrite) (js.Value, error) {
	r := s.r
	value, err := s.toNumber(valueV, this, at.value)
	if err != nil {
		return js.Value{}, err
	}
	if size == 1 {
		if err := errors.ValidateNumber(r, offsetV, "offset", nil, nil); err != nil {
			return js.Value{}, s.thrown(err, this, at.at.validate...)
		}
	}
	if value > max || value < min {
		err := errors.OutOfRange(r, "value", rangeText(min, max, size, false), s.num(value), false)
		return js.Value{}, s.thrown(err, this, at.outOfRange...)
	}
	b, off, err := s.atExact(this, offsetV, size, &at.at)
	if err != nil {
		return js.Value{}, err
	}
	writeBytes(b[off:off+size], value, size, le)
	return r.ToValue(off + size)
}

// writeBigInt is writeBigU_Int64<LE|BE>, in the frames of at: a BigInt in range, then stored in
// eight bytes.
func (s *state) writeBigInt(this, valueV, offsetV js.Value, le, signed bool, at *bigWrite) (js.Value, error) {
	r := s.r
	if offsetV.IsUndefined() {
		offsetV = s.num(0)
	}
	lo, hi := bigZero, bigU64Max
	if signed {
		lo, hi = bigI64Min, bigI64Max
	}
	// checkInt's value > max || value < min, each comparison converting an object again.
	outside, err := s.bigCompare(valueV, hi, 1, this, at.above)
	if err == nil && !outside {
		outside, err = s.bigCompare(valueV, lo, -1, this, at.below)
	}
	if err != nil {
		return js.Value{}, err
	}
	if outside {
		text := ">= 0n and < 2n ** 64n"
		if signed {
			text = ">= -(2n ** 63n) and < 2n ** 63n"
		}
		return js.Value{}, s.thrown(errors.OutOfRange(r, "value", text, valueV, false), this, at.outOfRange...)
	}
	b, off, err := s.at(this, offsetV, 8, &at.at)
	if err != nil {
		return js.Value{}, err
	}
	low, err := s.bigOperand(valueV, this, at.low)
	if err != nil {
		return js.Value{}, err
	}
	high := low
	if !valueV.IsBigInt() {
		if high, err = s.bigOperand(valueV, this, at.high); err != nil {
			return js.Value{}, err
		}
	}
	u := uint64(uint32(bigLow64(low))) | bigLow64(high)>>32<<32
	dst := b[off : off+8]
	if le {
		binary.LittleEndian.PutUint64(dst, u)
	} else {
		binary.BigEndian.PutUint64(dst, u)
	}
	return r.ToValue(off + 8)
}

var (
	bigZero   = new(big.Int)
	bigU64Max = new(big.Int).SetUint64(math.MaxUint64)
	bigI64Min = big.NewInt(math.MinInt64)
	bigI64Max = big.NewInt(math.MaxInt64)
)

// bigLow64 is v's low 64 bits, two's complement.
func bigLow64(v *big.Int) uint64 {
	if v.Sign() >= 0 && v.IsUint64() {
		return v.Uint64()
	}
	return new(big.Int).And(v, bigU64Max).Uint64()
}

// bigCompare is value > bound (dir 1) or value < bound (dir -1), the comparison of a value with a
// BigInt, in the frames of chain when it converts an object or throws.
func (s *state) bigCompare(v js.Value, bound *big.Int, dir int, this js.Value, chain []bsite) (bool, error) {
	if v.IsBigInt() {
		return v.ToBigInt().Cmp(bound) == dir, nil
	}
	compare := func() (bool, error) {
		p, err := s.r.ToPrimitive(v)
		if err != nil {
			return false, err
		}
		switch {
		case p.IsBigInt():
			return p.ToBigInt().Cmp(bound) == dir, nil
		case p.IsString():
			x, ok := stringToBigInt(p.String())
			return ok && x.Cmp(bound) == dir, nil
		}
		f, err := p.ToNumber()
		if err != nil || math.IsNaN(f) {
			return false, err
		}
		return new(big.Float).SetInt(bound).Cmp(big.NewFloat(f)) == -dir, nil
	}
	if !mayRun(v) {
		return compare()
	}
	var out bool
	err := s.within(this, chain, func() (err error) {
		out, err = compare()
		return err
	})
	return out, err
}

// bigOperand is value as an operand of value & 0xffffffffn or value >> 32n, in the frames of chain
// when it converts an object or throws: a BigInt, as the operator mixes no other type with one.
func (s *state) bigOperand(v, this js.Value, chain []bsite) (*big.Int, error) {
	if v.IsBigInt() {
		return v.ToBigInt(), nil
	}
	var out *big.Int
	err := s.within(this, chain, func() error {
		x, err := s.r.ToNumeric(v)
		if err != nil {
			return err
		}
		if !x.IsBigInt() {
			return s.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		out = x.ToBigInt()
		return nil
	})
	return out, err
}

// stringToBigInt is StringToBigInt: a decimal integer with an optional sign, or a 0x, 0o or 0b
// literal, between white space; the empty string is 0n.
func stringToBigInt(str string) (*big.Int, bool) {
	str = strings.TrimFunc(str, isJSSpace)
	if str == "" {
		return new(big.Int), true
	}
	base, digits := 10, str
	if len(str) > 2 && str[0] == '0' {
		switch str[1] {
		case 'x', 'X':
			base, digits = 16, str[2:]
		case 'o', 'O':
			base, digits = 8, str[2:]
		case 'b', 'B':
			base, digits = 2, str[2:]
		}
	}
	if base == 10 && (digits[0] == '+' || digits[0] == '-') {
		digits = digits[1:]
	}
	if digits == "" || strings.ContainsAny(digits, "_+-") {
		return nil, false
	}
	x, ok := new(big.Int).SetString(digits, base)
	if ok && base == 10 && str[0] == '-' {
		x.Neg(x)
	}
	return x, ok
}

// isJSSpace is whether r is JS white space or a line terminator.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}
