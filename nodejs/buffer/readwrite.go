package buffer

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// The numeric reads and writes of lib/internal/buffer.js, with its checks and messages: an offset
// must be a number naming bytes inside the buffer (boundsError), a written value must fit
// (checkInt), and the variable-width methods take byteLength 1 to 6.

// boundsError is node's boundsError: a non-integer is "an integer" out of range, a buffer too short
// for the read is ERR_BUFFER_OUT_OF_BOUNDS, anything else is out of range of [0 or 1, length].
func (s *state) boundsError(value js.Value, length float64, typ string) error {
	r := s.r
	n, _ := value.ToNumber()
	if !value.IsNumber() || math.Floor(n) != n {
		if err := errors.ValidateNumber(r, value, typ, nil, nil); err != nil {
			return err
		}
		name := typ
		if name == "" {
			name = "offset"
		}
		return errors.OutOfRange(r, name, "an integer", value, false)
	}
	if length < 0 {
		return outOfBounds(r, "")
	}
	name, low := typ, "0"
	if name == "" {
		name = "offset"
	} else {
		low = "1"
	}
	return errors.OutOfRange(r, name, ">= "+low+" and <= "+s.num(length).String(), value, false)
}

// at checks offset for size bytes as node does (validateNumber, then buf[offset] and
// buf[offset + size - 1] must exist) and gives the buffer's bytes and the offset; an undefined
// offset is 0 (a method's default).
func (s *state) at(this, offsetV js.Value, size int) ([]byte, int, error) {
	if offsetV.IsUndefined() {
		offsetV = s.num(0)
	}
	return s.atExact(this, offsetV, size)
}

// atExact is at without the default.
func (s *state) atExact(this, offsetV js.Value, size int) ([]byte, int, error) {
	r := s.r
	if err := errors.ValidateNumber(r, offsetV, "offset", nil, nil); err != nil {
		return nil, 0, err
	}
	b := s.bytes(this)
	n, _ := offsetV.ToNumber()
	if !isInteger(n) || n < 0 || n+float64(size) > float64(len(b)) {
		// lib/internal/buffer.js's boundsError(offset, this.length - size), this.length a [[Get]].
		l, err := s.viewNum(this, "length")
		if err != nil {
			return nil, 0, err
		}
		return nil, 0, s.boundsError(offsetV, l-float64(size), "")
	}
	return b, int(n), nil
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
	read := func(size int, le, signed bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			b, off, err := s.at(call.This, call.Argument(0), size)
			if err != nil {
				return js.Value{}, err
			}
			v := readUnsigned(b[off:off+size], size, le)
			if signed {
				return r.ToValue(float64(signExtend(v, size)))
			}
			return r.ToValue(float64(v))
		}
	}
	readBig := func(le, signed bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			b, off, err := s.at(call.This, call.Argument(0), 8)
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
	readFloat := func(size int, le bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			b, off, err := s.at(call.This, call.Argument(0), size)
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
	readVar := func(le, signed bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			offset, byteLength := call.Argument(0), call.Argument(1)
			if offset.IsUndefined() {
				return js.Value{}, errors.ArgType(r, "offset", []string{"number"}, offset)
			}
			if n, _ := byteLength.ToNumber(); byteLength.IsNumber() && n >= 1 && n <= 6 && n == math.Trunc(n) {
				return read(int(n), le, signed)(js.FunctionCall{This: call.This, Arguments: []js.Value{offset}})
			}
			return js.Value{}, s.boundsError(byteLength, 6, "byteLength")
		}
	}
	write := func(size int, le bool, min, max float64) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			offset := call.Argument(1)
			if offset.IsUndefined() {
				offset = s.num(0)
			}
			return s.writeInt(call.This, call.Argument(0), offset, size, le, min, max)
		}
	}
	writeVar := func(le, signed bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			value, offset, byteLength := call.Argument(0), call.Argument(1), call.Argument(2)
			if n, _ := byteLength.ToNumber(); byteLength.IsNumber() && n >= 1 && n <= 6 && n == math.Trunc(n) {
				size := int(n)
				lo, hi := 0.0, math.Pow(2, float64(8*size))-1
				if signed {
					lo, hi = -math.Pow(2, float64(8*size-1)), math.Pow(2, float64(8*size-1))-1
				}
				return s.writeInt(call.This, value, offset, size, le, lo, hi)
			}
			return js.Value{}, s.boundsError(byteLength, 6, "byteLength")
		}
	}
	writeBig := func(le, signed bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			return s.writeBigInt(call.This, call.Argument(0), call.Argument(1), le, signed)
		}
	}
	writeFloat := func(size int, le bool) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			v, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			b, off, err := s.at(call.This, call.Argument(1), size)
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
		{[]string{"readBigUInt64LE", "readBigUint64LE"}, "readBigUInt64LE", 0, readBig(true, false)},
		{[]string{"readBigUInt64BE", "readBigUint64BE"}, "readBigUInt64BE", 0, readBig(false, false)},
		{[]string{"readBigInt64LE"}, "readBigInt64LE", 0, readBig(true, true)},
		{[]string{"readBigInt64BE"}, "readBigInt64BE", 0, readBig(false, true)},
		{[]string{"writeBigUInt64LE", "writeBigUint64LE"}, "writeBigUInt64LE", 1, writeBig(true, false)},
		{[]string{"writeBigUInt64BE", "writeBigUint64BE"}, "writeBigUInt64BE", 1, writeBig(false, false)},
		{[]string{"writeBigInt64LE"}, "writeBigInt64LE", 1, writeBig(true, true)},
		{[]string{"writeBigInt64BE"}, "writeBigInt64BE", 1, writeBig(false, true)},
		{[]string{"readUIntLE", "readUintLE"}, "readUIntLE", 2, readVar(true, false)},
		{[]string{"readUInt32LE", "readUint32LE"}, "readUInt32LE", 0, read(4, true, false)},
		{[]string{"readUInt16LE", "readUint16LE"}, "readUInt16LE", 0, read(2, true, false)},
		{[]string{"readUInt8", "readUint8"}, "readUInt8", 0, read(1, true, false)},
		{[]string{"readUIntBE", "readUintBE"}, "readUIntBE", 2, readVar(false, false)},
		{[]string{"readUInt32BE", "readUint32BE"}, "readUInt32BE", 0, read(4, false, false)},
		{[]string{"readUInt16BE", "readUint16BE"}, "readUInt16BE", 0, read(2, false, false)},
		{[]string{"readIntLE"}, "readIntLE", 2, readVar(true, true)},
		{[]string{"readInt32LE"}, "readInt32LE", 0, read(4, true, true)},
		{[]string{"readInt16LE"}, "readInt16LE", 0, read(2, true, true)},
		{[]string{"readInt8"}, "readInt8", 0, read(1, true, true)},
		{[]string{"readIntBE"}, "readIntBE", 2, readVar(false, true)},
		{[]string{"readInt32BE"}, "readInt32BE", 0, read(4, false, true)},
		{[]string{"readInt16BE"}, "readInt16BE", 0, read(2, false, true)},
		{[]string{"writeUIntLE", "writeUintLE"}, "writeUIntLE", 3, writeVar(true, false)},
		{[]string{"writeUInt32LE", "writeUint32LE"}, "writeUInt32LE", 1, write(4, true, 0, u(4))},
		{[]string{"writeUInt16LE", "writeUint16LE"}, "writeUInt16LE", 1, write(2, true, 0, u(2))},
		{[]string{"writeUInt8", "writeUint8"}, "writeUInt8", 1, write(1, true, 0, u(1))},
		{[]string{"writeUIntBE", "writeUintBE"}, "writeUIntBE", 3, writeVar(false, false)},
		{[]string{"writeUInt32BE", "writeUint32BE"}, "writeUInt32BE", 1, write(4, false, 0, u(4))},
		{[]string{"writeUInt16BE", "writeUint16BE"}, "writeUInt16BE", 1, write(2, false, 0, u(2))},
		{[]string{"writeIntLE"}, "writeIntLE", 3, writeVar(true, true)},
		{[]string{"writeInt32LE"}, "writeInt32LE", 1, write(4, true, smin(4), smax(4))},
		{[]string{"writeInt16LE"}, "writeInt16LE", 1, write(2, true, smin(2), smax(2))},
		{[]string{"writeInt8"}, "writeInt8", 1, write(1, true, smin(1), smax(1))},
		{[]string{"writeIntBE"}, "writeIntBE", 3, writeVar(false, true)},
		{[]string{"writeInt32BE"}, "writeInt32BE", 1, write(4, false, smin(4), smax(4))},
		{[]string{"writeInt16BE"}, "writeInt16BE", 1, write(2, false, smin(2), smax(2))},
		// On a little-endian host the LE methods are node's Forwards ones.
		{[]string{"readFloatLE"}, "readFloatForwards", 0, readFloat(4, true)},
		{[]string{"readFloatBE"}, "readFloatBackwards", 0, readFloat(4, false)},
		{[]string{"readDoubleLE"}, "readDoubleForwards", 0, readFloat(8, true)},
		{[]string{"readDoubleBE"}, "readDoubleBackwards", 0, readFloat(8, false)},
		{[]string{"writeFloatLE"}, "writeFloatForwards", 1, writeFloat(4, true)},
		{[]string{"writeFloatBE"}, "writeFloatBackwards", 1, writeFloat(4, false)},
		{[]string{"writeDoubleLE"}, "writeDoubleForwards", 1, writeFloat(8, true)},
		{[]string{"writeDoubleBE"}, "writeDoubleBackwards", 1, writeFloat(8, false)},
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
		if err := p.Set(n, fns[n]); err != nil {
			return err
		}
	}
	return nil
}

// writeInt is writeU_Int<N><LE|BE>: value converted to a number and range-checked (before the offset
// for two or more bytes, after its type check for one), then stored.
func (s *state) writeInt(this, valueV, offsetV js.Value, size int, le bool, min, max float64) (js.Value, error) {
	r := s.r
	value, err := valueV.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	outOfRange := func() error {
		return errors.OutOfRange(r, "value", rangeText(min, max, size, false), s.num(value), false)
	}
	if size == 1 {
		if err := errors.ValidateNumber(r, offsetV, "offset", nil, nil); err != nil {
			return js.Value{}, err
		}
		if value > max || value < min {
			return js.Value{}, outOfRange()
		}
	} else if value > max || value < min {
		return js.Value{}, outOfRange()
	}
	b, off, err := s.atExact(this, offsetV, size)
	if err != nil {
		return js.Value{}, err
	}
	writeBytes(b[off:off+size], value, size, le)
	return r.ToValue(off + size)
}

// writeBigInt is writeBigU_Int64<LE|BE>: a BigInt in range, then stored in eight bytes.
func (s *state) writeBigInt(this, valueV, offsetV js.Value, le, signed bool) (js.Value, error) {
	r := s.r
	if offsetV.IsUndefined() {
		offsetV = s.num(0)
	}
	lo, hi := new(big.Int), new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))
	if signed {
		lo = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 63))
		hi = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 63), big.NewInt(1))
	}
	var outside bool
	if valueV.IsBigInt() {
		v := valueV.ToBigInt()
		outside = v.Cmp(hi) > 0 || v.Cmp(lo) < 0
	} else {
		f, err := valueV.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		lf, _ := new(big.Float).SetInt(lo).Float64()
		hf, _ := new(big.Float).SetInt(hi).Float64()
		outside = f > hf || f < lf
	}
	if outside {
		text := ">= 0n and < 2n ** 64n"
		if signed {
			text = ">= -(2n ** 63n) and < 2n ** 63n"
		}
		return js.Value{}, errors.OutOfRange(r, "value", text, valueV, false)
	}
	b, off, err := s.at(this, offsetV, 8)
	if err != nil {
		return js.Value{}, err
	}
	if !valueV.IsBigInt() {
		return js.Value{}, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	v := valueV.ToBigInt()
	u := new(big.Int).And(v, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))).Uint64()
	dst := b[off : off+8]
	if le {
		binary.LittleEndian.PutUint64(dst, u)
	} else {
		binary.BigEndian.PutUint64(dst, u)
	}
	return r.ToValue(off + 8)
}
