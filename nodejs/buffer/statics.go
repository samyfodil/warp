package buffer

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// jsFn is a function as node's lib writes one: named, of a length, with a prototype, constructible.
func (s *state) jsFn(name string, length int, f js.Func) (js.Value, error) {
	v, err := s.r.NewScopedConstructor(name, f)
	if err != nil {
		return js.Value{}, err
	}
	return v, v.DefineDataProperty("length", s.num(float64(length)), false, false, true)
}

// rawFn is jsFn for a raw host function (docs/70).
func (s *state) rawFn(name string, length int, f js.RawFunc) (js.Value, error) {
	v, err := s.r.NewRawConstructor(name, f)
	if err != nil {
		return js.Value{}, err
	}
	return v, v.DefineDataProperty("length", s.num(float64(length)), false, false, true)
}

// method is a function the way node's C++ binding makes one, or an arrow function: no prototype,
// not a constructor.
func (s *state) method(name string, length int, f js.Func) (js.Value, error) {
	return s.r.NewScopedMethod(name, length, f)
}

// assign is o[name] = fn, as lib/buffer.js assigns its methods (enumerable).
func (s *state) assign(o js.Value, name string, fn js.Value, err error) error {
	if err != nil {
		return err
	}
	return o.Set(name, fn)
}

func (s *state) installStatics() error {
	r, b := s.r, s.buffer
	statics := []struct {
		name   string
		length int
		f      js.Func
		arrow  bool
	}{
		{"from", 3, s.from, false},
		{"copyBytesFrom", 3, s.copyBytesFrom, false},
		{"of", 0, s.of, true},
		{"alloc", 3, s.alloc, false},
		{"allocUnsafe", 1, s.allocUnsafe, false},
		{"allocUnsafeSlow", 1, s.allocUnsafeSlow, false},
		{"isBuffer", 1, func(call js.FunctionCall) (js.Value, error) {
			ok, err := s.isBuffer(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(ok)
		}, false},
		{"compare", 2, s.compare, false},
		{"isEncoding", 1, func(call js.FunctionCall) (js.Value, error) {
			e := call.Argument(0)
			if !e.IsString() || e.String() == "" {
				return r.ToValue(false)
			}
			_, ok := getEncoding(e.String())
			return r.ToValue(ok)
		}, false},
		{"concat", 2, s.concat, false},
		{"byteLength", 2, nil, false},
	}
	for _, st := range statics {
		var fn js.Value
		var err error
		if st.f == nil {
			fn, err = s.rawFn(st.name, st.length, s.byteLengthFn)
		} else if st.arrow {
			fn, err = s.method(st.name, st.length, st.f)
		} else {
			fn, err = s.jsFn(st.name, st.length, st.f)
		}
		if err := s.assign(b, st.name, fn, err); err != nil {
			return err
		}
		if st.name == "isBuffer" {
			if err := r.SetFastPath(fn, js.FastInstanceOf, js.FastPathData{Values: []js.Value{b}}); err != nil {
				return err
			}
		}
	}
	species, err := r.Symbol("species")
	if err != nil {
		return err
	}
	get, err := s.method("get [Symbol.species]", 0, func(js.FunctionCall) (js.Value, error) { return s.fastBuffer, nil })
	if err != nil {
		return err
	}
	if err := b.DefineAccessorProperty(species, get, js.Value{}, false, true); err != nil {
		return err
	}
	util, err := Builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	kIsEncoding, err := util.Get("kIsEncodingSymbol")
	if err != nil {
		return err
	}
	isEncoding, err := b.Get("isEncoding")
	if err != nil {
		return err
	}
	return b.SetKey(kIsEncoding, isEncoding)
}

// from is Buffer.from(value[, encodingOrOffset[, length]]).
func (s *state) from(call js.FunctionCall) (js.Value, error) {
	return s.fromValue(call.Argument(0), call.Argument(1), call.Argument(2))
}

func (s *state) fromValue(value, encodingOrOffset, length js.Value) (js.Value, error) {
	r := s.r
	if value.IsString() {
		return s.fromString(value.String(), encodingOrOffset)
	}
	if value.IsObject() && !value.IsFunction() {
		if s.isAnyArrayBuffer(value) {
			return s.fromArrayBuffer(value, encodingOrOffset, length)
		}
		valueOf, err := value.Get("valueOf")
		if err != nil {
			return js.Value{}, err
		}
		if valueOf.ToBoolean() {
			v, err := r.Call(valueOf, value)
			if err != nil {
				return js.Value{}, err
			}
			if !v.IsNullish() && !v.SameAs(value) && (v.IsString() || v.IsObject() && !v.IsFunction()) {
				return s.fromValue(v, encodingOrOffset, length)
			}
		}
		b, ok, err := s.fromObject(value)
		if err != nil || ok {
			return b, err
		}
		toPrim, err := r.Symbol("toPrimitive")
		if err != nil {
			return js.Value{}, err
		}
		tp, err := value.GetKey(toPrim)
		if err != nil {
			return js.Value{}, err
		}
		if tp.IsFunction() {
			hint, err := r.ToValue("string")
			if err != nil {
				return js.Value{}, err
			}
			p, err := r.Call(tp, value, hint)
			if err != nil {
				return js.Value{}, err
			}
			if p.IsString() {
				return s.fromString(p.String(), encodingOrOffset)
			}
		}
	}
	return js.Value{}, errors.ArgType(r, "first argument", []string{"string", "Buffer", "ArrayBuffer", "Array", "Array-like Object"}, value)
}

// fromString is lib/buffer.js's fromString: utf8 for an encoding that is falsy, utf8 or not a string.
func (s *state) fromString(str string, encoding js.Value) (js.Value, error) {
	e := encUTF8
	if encoding.ToBoolean() && encoding.IsString() && encoding.String() != "utf8" {
		var ok bool
		if e, ok = getEncoding(encoding.String()); !ok {
			return js.Value{}, errors.UnknownEncoding(s.r, encoding)
		}
	}
	if str == "" {
		return s.newFast()
	}
	return s.fromStringFast(str, e)
}

// fromStringFast writes a short string into the pool, a long one into memory of its own.
func (s *state) fromStringFast(str string, e encoding) (js.Value, error) {
	maxLength, err := s.halfPool()
	if err != nil {
		return js.Value{}, err
	}
	length := unitLen(str)
	if length >= maxLength {
		return s.createFromString(str, e, byteLength(str, e))
	}
	length *= 4
	if length >= maxLength {
		length = byteLength(str, e)
	}
	if length >= maxLength {
		return s.createFromString(str, e, length)
	}
	if length > s.poolSize-s.poolOffset {
		if err := s.createPool(); err != nil {
			return js.Value{}, err
		}
	}
	pool := s.bytes(s.allocPool)
	actual := write(pool[s.poolOffset:s.poolOffset+length], str, e)
	b, err := s.newFast(s.allocPool, s.num(float64(s.poolOffset)), s.num(float64(actual)))
	if err != nil {
		return js.Value{}, err
	}
	s.poolOffset += actual
	s.alignPool()
	return b, nil
}

func (s *state) createFromString(str string, e encoding, length int) (js.Value, error) {
	b, err := s.newSized(length)
	if err != nil {
		return js.Value{}, err
	}
	actual := write(s.bytes(b), str, e)
	if actual < length {
		ab, err := b.Get("buffer")
		if err != nil {
			return js.Value{}, err
		}
		return s.newFast(ab, s.num(0), s.num(float64(actual)))
	}
	return b, nil
}

// fromArrayBuffer is a Buffer over obj's memory from byteOffset, length bytes or to its end.
func (s *state) fromArrayBuffer(obj, byteOffsetV, lengthV js.Value) (js.Value, error) {
	r := s.r
	byteOffset := 0.0
	if !byteOffsetV.IsUndefined() {
		n, err := byteOffsetV.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if !math.IsNaN(n) {
			byteOffset = n
		}
	}
	bl, err := obj.Get("byteLength")
	if err != nil {
		return js.Value{}, err
	}
	total, err := bl.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	maxLength := total - byteOffset
	if maxLength < 0 {
		return js.Value{}, outOfBounds(r, "offset")
	}
	args := []js.Value{obj, s.num(byteOffset)}
	if !lengthV.IsUndefined() {
		length, err := lengthV.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if length > 0 {
			if length > maxLength {
				return js.Value{}, outOfBounds(r, "length")
			}
		} else {
			length = 0
		}
		args = append(args, s.num(length))
	}
	return s.newFast(args...)
}

// outOfBounds throws ERR_BUFFER_OUT_OF_BOUNDS, about name when given.
func outOfBounds(r *js.Runtime, name string) error {
	msg := "Attempt to access memory outside buffer bounds"
	if name != "" {
		msg = `"` + name + `" is outside of buffer bounds`
	}
	return errors.Coded(r, "RangeError", "ERR_BUFFER_OUT_OF_BOUNDS", msg)
}

// fromObject is an array-like, a typed array or { type: 'Buffer', data: [...] } as a Buffer; ok
// false for anything else.
func (s *state) fromObject(obj js.Value) (js.Value, bool, error) {
	length, err := obj.Get("length")
	if err != nil {
		return js.Value{}, false, err
	}
	isAB := false
	if length.IsUndefined() {
		buf, err := obj.Get("buffer")
		if err != nil {
			return js.Value{}, false, err
		}
		isAB = s.isAnyArrayBuffer(buf)
	}
	if !length.IsUndefined() || isAB {
		if !length.IsNumber() {
			b, err := s.newFast()
			return b, true, err
		}
		b, err := s.fromArrayLike(obj, length)
		return b, true, err
	}
	typ, err := obj.Get("type")
	if err != nil {
		return js.Value{}, false, err
	}
	if typ.IsString() && typ.String() == "Buffer" {
		data, err := obj.Get("data")
		if err != nil {
			return js.Value{}, false, err
		}
		if data.IsArray() {
			l, err := data.Get("length")
			if err != nil {
				return js.Value{}, false, err
			}
			b, err := s.fromArrayLike(data, l)
			return b, true, err
		}
	}
	return js.Value{}, false, nil
}

// fromArrayLike copies obj's elements, converted as a Uint8Array converts them.
func (s *state) fromArrayLike(obj, lengthV js.Value) (js.Value, error) {
	n, err := lengthV.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if !(n > 0) {
		return s.newFast()
	}
	half, err := s.halfPool()
	if err != nil {
		return js.Value{}, err
	}
	if n < float64(half) {
		b, err := s.poolSlice(int(n))
		if err != nil {
			return js.Value{}, err
		}
		set, err := s.uint8Proto.Get("set")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := s.r.Call(set, b, obj, s.num(0)); err != nil {
			return js.Value{}, err
		}
		return b, nil
	}
	return s.newFast(obj)
}

// copyBytesFrom is Buffer.copyBytesFrom(view[, offset[, length]]): a copy of a typed array's
// elements, from offset, length of them.
func (s *state) copyBytesFrom(call js.FunctionCall) (js.Value, error) {
	r := s.r
	view, offsetV, lengthV := call.Argument(0), call.Argument(1), call.Argument(2)
	if !view.IsArrayBufferView() || r.TypedArrayName(view) == "" {
		return js.Value{}, errors.ArgType(r, "view", []string{"TypedArray"}, view)
	}
	lv, err := view.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	viewLength, err := lv.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if viewLength == 0 {
		return s.newFast()
	}
	if !offsetV.IsUndefined() || !lengthV.IsUndefined() {
		offset := 0.0
		if !offsetV.IsUndefined() {
			if err := errors.ValidateIntegerIn(r, offsetV, "offset", 0, kMaxLength); err != nil {
				return js.Value{}, err
			}
			offset, _ = offsetV.ToNumber()
			if offset >= viewLength {
				return s.newFast()
			}
		}
		end := viewLength
		if !lengthV.IsUndefined() {
			if err := errors.ValidateIntegerIn(r, lengthV, "length", 0, kMaxLength); err != nil {
				return js.Value{}, err
			}
			l, _ := lengthV.ToNumber()
			end = offset + l
		}
		proto, err := view.Prototype()
		if err != nil {
			return js.Value{}, err
		}
		taProto, err := proto.Prototype()
		if err != nil {
			return js.Value{}, err
		}
		sliceFn, err := taProto.Get("slice")
		if err != nil {
			return js.Value{}, err
		}
		if view, err = r.Call(sliceFn, view, s.num(offset), s.num(end)); err != nil {
			return js.Value{}, err
		}
	}
	ab, err := view.Get("buffer")
	if err != nil {
		return js.Value{}, err
	}
	off, err := view.Get("byteOffset")
	if err != nil {
		return js.Value{}, err
	}
	bl, err := view.Get("byteLength")
	if err != nil {
		return js.Value{}, err
	}
	u8, err := r.New(s.uint8Array, ab, off, bl)
	if err != nil {
		return js.Value{}, err
	}
	return s.fromArrayLike(u8, bl)
}

// of is Buffer.of(...items).
func (s *state) of(call js.FunctionCall) (js.Value, error) {
	b, err := s.newSized(len(call.Arguments))
	if err != nil {
		return js.Value{}, err
	}
	for k, item := range call.Arguments {
		if err := b.Set(strconv.Itoa(k), item); err != nil {
			return js.Value{}, err
		}
	}
	return b, nil
}

func (s *state) validateSize(v js.Value) (int, error) {
	min, max := 0.0, float64(kMaxLength)
	if err := errors.ValidateNumber(s.r, v, "size", &min, &max); err != nil {
		return 0, err
	}
	n, err := v.ToNumber()
	return int(n), err
}

// alloc is Buffer.alloc(size[, fill[, encoding]]).
func (s *state) alloc(call js.FunctionCall) (js.Value, error) {
	sizeV, fill, enc := call.Argument(0), call.Argument(1), call.Argument(2)
	size, err := s.validateSize(sizeV)
	if err != nil {
		return js.Value{}, err
	}
	if !fill.IsUndefined() && !(fill.IsNumber() && fill.String() == "0") && size > 0 {
		b, err := s.newSized(size)
		if err != nil {
			return js.Value{}, err
		}
		end, err := goGet(s.r, b, "length")
		if err != nil {
			return js.Value{}, err
		}
		return s.fillImpl(b, fill, s.num(0), end, enc)
	}
	return s.newFast(sizeV)
}

// allocUnsafe is Buffer.allocUnsafe(size): from the pool when small.
func (s *state) allocUnsafe(call js.FunctionCall) (js.Value, error) {
	size, err := s.validateSize(call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	return s.allocate(size)
}

// allocUnsafeSlow is Buffer.allocUnsafeSlow(size): memory of its own.
func (s *state) allocUnsafeSlow(call js.FunctionCall) (js.Value, error) {
	if _, err := s.validateSize(call.Argument(0)); err != nil {
		return js.Value{}, err
	}
	return s.newFast(call.Argument(0))
}

// compareBytes is node's normalizeCompareVal over memcmp: -1, 0 or 1, the shorter first on a tie.
func compareBytes(a, b []byte) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a) > len(b):
		return 1
	case len(a) < len(b):
		return -1
	}
	return 0
}

// compare is Buffer.compare(buf1, buf2).
func (s *state) compare(call js.FunctionCall) (js.Value, error) {
	r := s.r
	a, b := call.Argument(0), call.Argument(1)
	if !s.isUint8Array(a) {
		return js.Value{}, errors.ArgType(r, "buf1", []string{"Buffer", "Uint8Array"}, a)
	}
	if !s.isUint8Array(b) {
		return js.Value{}, errors.ArgType(r, "buf2", []string{"Buffer", "Uint8Array"}, b)
	}
	if a.SameAs(b) {
		return r.ToValue(0)
	}
	return r.ToValue(compareBytes(s.bytes(a), s.bytes(b)))
}

// concat is Buffer.concat(list[, totalLength]).
func (s *state) concat(call js.FunctionCall) (js.Value, error) {
	r := s.r
	list, lengthV := call.Argument(0), call.Argument(1)
	if err := errors.ValidateArray(r, list, "list", 0); err != nil {
		return js.Value{}, err
	}
	// The loops read list.length on every step and list[i] and its length as lib/buffer.js does.
	n, err := list.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	if f, _ := n.ToNumber(); n.IsNumber() && f == 0 {
		return s.newFast()
	}
	more := func(i int) (bool, error) {
		n, err := list.Get("length")
		if err != nil {
			return false, err
		}
		l, err := n.ToNumber()
		return float64(i) < l, err
	}
	itemLength := func(i int) (js.Value, error) {
		it, err := list.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		if it.IsNullish() {
			return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading 'length')", it.String())
		}
		return it.Get("length")
	}
	var length float64
	if lengthV.IsUndefined() {
		for i := 0; ; i++ {
			if ok, err := more(i); err != nil || !ok {
				if err != nil {
					return js.Value{}, err
				}
				break
			}
			l, err := itemLength(i)
			if err != nil {
				return js.Value{}, err
			}
			if !l.ToBoolean() {
				continue
			}
			if l, err = itemLength(i); err != nil {
				return js.Value{}, err
			}
			x, err := l.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			length += x
		}
	} else {
		if err := errors.ValidateIntegerIn(r, lengthV, "length", 0, kMaxLength); err != nil {
			return js.Value{}, err
		}
		length, _ = lengthV.ToNumber()
	}
	size, err := s.validateSize(s.num(length))
	if err != nil {
		return js.Value{}, err
	}
	out, err := s.allocate(size)
	if err != nil {
		return js.Value{}, err
	}
	var pos float64
	for i := 0; ; i++ {
		if ok, err := more(i); err != nil || !ok {
			if err != nil {
				return js.Value{}, err
			}
			break
		}
		buf, err := list.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		if !s.isUint8Array(buf) {
			it, err := list.GetIndex(int64(i))
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, errors.ArgType(r, "list["+strconv.Itoa(i)+"]", []string{"Buffer", "Uint8Array"}, it)
		}
		end, err := s.viewNum(buf, "length")
		if err != nil {
			return js.Value{}, err
		}
		nb, err := s.copyActual(buf, out, pos, 0, end)
		if err != nil {
			return js.Value{}, err
		}
		pos += nb
	}
	// %TypedArray%.prototype.fill(0, pos, length) on the new buffer's own bytes.
	if pos < length {
		b := s.bytes(out)
		if from, to := clampIndex(pos), min(clampIndex(length), len(b)); from < to {
			clear(b[from:to])
		}
	}
	return out, nil
}

// byteLengthFn is Buffer.byteLength(string[, encoding]).
func (s *state) byteLengthFn(c js.RawCall) (js.Raw, error) {
	str, enc := c.Arg(0), c.Arg(1)
	if !str.IsString() {
		v := c.Lend(str)
		if v.IsArrayBufferView() || s.isAnyArrayBuffer(v) {
			n, err := v.Get("byteLength")
			return n.Raw(), err
		}
		return js.Raw{}, errors.ArgType(s.r, "string", []string{"string", "Buffer", "ArrayBuffer"}, v)
	}
	v, err := c.ToString(str)
	if err != nil {
		return js.Raw{}, err
	}
	if v == "" {
		return js.NumberRaw(0), nil
	}
	if !c.ToBoolean(enc) {
		return js.NumberRaw(float64(byteLength(v, encUTF8))), nil
	}
	name, err := c.ToString(enc)
	if err != nil {
		return js.Raw{}, err
	}
	if enc.IsString() {
		switch name {
		case "utf8":
			return js.NumberRaw(float64(byteLength(v, encUTF8))), nil
		case "ascii":
			return js.NumberRaw(float64(unitLen(v))), nil
		}
	}
	e, ok := getEncoding(name)
	if !ok {
		e = encUTF8
	}
	return js.NumberRaw(float64(byteLength(v, e))), nil
}

// goGet is v[name] for any value, undefined for undefined and null.
func goGet(r *js.Runtime, v js.Value, name string) (js.Value, error) {
	return v.Get(name)
}

// toUint32 is ToUint32.
func toUint32(n float64) uint32 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return uint32(int64(math.Mod(math.Trunc(n), 1<<32)))
}
