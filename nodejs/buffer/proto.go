package buffer

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
)

// The hidden encoding methods node's addBufferPrototypeMethods adds after the numeric ones: the
// binding's slices and writes (C++: no prototype), and the JS wrappers of the one-byte and UTF-8
// writes, which check their offset and length first.
func (s *state) addEncodingMethods() error {
	p := s.proto
	for _, e := range []encoding{encASCII, encBase64, encBase64URL, encLatin1, encHex, encUCS2, encUTF8} {
		e := e
		name := encMethodName(e) + "Slice"
		fn, err := s.method(name, 0, func(call js.FunctionCall) (js.Value, error) { return s.sliceMethod(call, e) })
		if err := s.assign(p, name, fn, err); err != nil {
			return err
		}
	}
	for _, e := range []encoding{encASCII, encBase64, encBase64URL, encLatin1, encHex, encUCS2, encUTF8} {
		e := e
		name := encMethodName(e) + "Write"
		var fn js.Value
		var err error
		switch e {
		case encASCII, encLatin1, encUTF8:
			fn, err = s.jsFn("", 1, func(call js.FunctionCall) (js.Value, error) { return s.checkedWrite(call, e) })
		default:
			fn, err = s.method(name, 0, func(call js.FunctionCall) (js.Value, error) {
				return s.stringWrite(call.This, call.Argument(0), call.Argument(1), call.Argument(2), e)
			})
		}
		if err := s.assign(p, name, fn, err); err != nil {
			return err
		}
	}
	return nil
}

func encMethodName(e encoding) string {
	switch e {
	case encUCS2:
		return "ucs2"
	case encBase64URL:
		return "base64url"
	}
	return encNames[e]
}

// parseArrayIndex is node's ParseArrayIndex: def for undefined, else ToInteger, ok false when negative.
func parseArrayIndex(v js.Value, def int) (int, bool, error) {
	if v.IsUndefined() {
		return def, true, nil
	}
	n, err := v.ToNumber()
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(n) {
		return 0, true, nil
	}
	n = math.Trunc(n)
	if n < 0 {
		return 0, false, nil
	}
	if n > math.MaxInt32*4 {
		return math.MaxInt, true, nil
	}
	return int(n), true, nil
}

func indexOutOfRange(r *js.Runtime) error {
	return errors.Throw(errors.NewNativeError(r, "RangeError", errors.ErrCodeOutOfRange, "Index out of range"))
}

// sliceMethod is the binding's <encoding>Slice(start, end) (SLICE_START_END).
func (s *state) sliceMethod(call js.FunctionCall, e encoding) (js.Value, error) {
	r := s.r
	this := call.This
	if !this.IsArrayBufferView() {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", errors.ErrCodeInvalidArgType, "argument must be a buffer"))
	}
	length := len(s.bytes(this))
	start, ok, err := parseArrayIndex(call.Argument(0), 0)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, indexOutOfRange(r)
	}
	end, ok, err := parseArrayIndex(call.Argument(1), length)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, indexOutOfRange(r)
	}
	if end < start {
		end = start
	}
	if end > length {
		return js.Value{}, indexOutOfRange(r)
	}
	return r.ToValue(slice(s.bytes(this)[start:end], e))
}

// stringWrite is the binding's StringWrite<encoding>(string, offset, length).
func (s *state) stringWrite(this, str, offsetV, lengthV js.Value, e encoding) (js.Value, error) {
	r := s.r
	if !this.IsArrayBufferView() {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", errors.ErrCodeInvalidArgType, "argument must be a buffer"))
	}
	if !str.IsString() {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", errors.ErrCodeInvalidArgType, "argument must be a string"))
	}
	total := len(s.bytes(this))
	offset, ok, err := parseArrayIndex(offsetV, 0)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, indexOutOfRange(r)
	}
	if offset > total {
		return js.Value{}, outOfBounds(r, "offset")
	}
	maxLength, ok, err := parseArrayIndex(lengthV, total-offset)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, indexOutOfRange(r)
	}
	maxLength = min(total-offset, maxLength)
	if maxLength == 0 {
		return r.ToValue(0)
	}
	buf := s.bytes(this)
	return r.ToValue(write(buf[offset:offset+maxLength], str.String(), e))
}

// checkedWrite is asciiWrite, latin1Write and utf8Write: the offset and length checked against the
// buffer's byteLength, read where node's wrappers read it, then the binding's write.
func (s *state) checkedWrite(call js.FunctionCall, e encoding) (js.Value, error) {
	r := s.r
	this := call.This
	offsetV := call.Argument(1)
	if offsetV.IsUndefined() {
		offsetV = s.num(0)
	}
	off, err := offsetV.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	lengthV := call.Argument(2)
	if lengthV.IsUndefined() {
		bl, err := s.viewNum(this, "byteLength")
		if err != nil {
			return js.Value{}, err
		}
		lengthV = s.num(bl - off)
	}
	if off < 0 {
		return js.Value{}, outOfBounds(r, "offset")
	}
	if bl, err := s.viewNum(this, "byteLength"); err != nil {
		return js.Value{}, err
	} else if off > bl {
		return js.Value{}, outOfBounds(r, "offset")
	}
	l, err := lengthV.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if l < 0 {
		return js.Value{}, outOfBounds(r, "length")
	}
	if bl, err := s.viewNum(this, "byteLength"); err != nil {
		return js.Value{}, err
	} else if l > bl-off {
		return js.Value{}, outOfBounds(r, "length")
	}
	return s.stringWrite(this, call.Argument(0), offsetV, lengthV, e)
}

func (s *state) installProto() error {
	r, p := s.r, s.proto
	if err := s.addEncodingMethods(); err != nil {
		return err
	}
	for _, acc := range []struct{ name, prop string }{{"parent", "buffer"}, {"offset", "byteOffset"}} {
		prop := acc.prop
		get, err := s.jsFn("get", 0, func(call js.FunctionCall) (js.Value, error) {
			ok, err := s.isBuffer(call.This)
			if err != nil || !ok {
				return js.Value{}, err
			}
			return call.This.Get(prop)
		})
		if err != nil {
			return err
		}
		if err := p.DefineAccessorProperty(acc.name, get, js.Value{}, true, false); err != nil {
			return err
		}
	}
	type m struct {
		name   string
		length int
		f      js.Func
	}
	first := []m{
		{"copy", 4, s.copyMethod},
		{"toString", 3, s.toStringMethod},
		{"equals", 1, s.equals},
	}
	for _, x := range first {
		fn, err := s.jsFn(x.name, x.length, x.f)
		if err := s.assign(p, x.name, fn, err); err != nil {
			return err
		}
	}
	custom, err := r.ToValue("nodejs.util.inspect.custom")
	if err != nil {
		return err
	}
	symbolFor, err := r.Get("Symbol")
	if err != nil {
		return err
	}
	forFn, err := symbolFor.Get("for")
	if err != nil {
		return err
	}
	customSym, err := r.Call(forFn, symbolFor, custom)
	if err != nil {
		return err
	}
	inspect, err := s.jsFn("inspect", 2, s.inspectMethod)
	if err != nil {
		return err
	}
	if err := p.SetKey(customSym, inspect); err != nil {
		return err
	}
	if err := p.Set("inspect", inspect); err != nil {
		return err
	}
	rest := []m{
		{"compare", 5, s.compareMethod},
		{"indexOf", 3, func(call js.FunctionCall) (js.Value, error) {
			return s.bidirectionalIndexOf(call.This, call.Argument(0), call.Argument(1), call.Argument(2), true)
		}},
		{"lastIndexOf", 3, func(call js.FunctionCall) (js.Value, error) {
			return s.bidirectionalIndexOf(call.This, call.Argument(0), call.Argument(1), call.Argument(2), false)
		}},
		{"includes", 3, func(call js.FunctionCall) (js.Value, error) {
			indexOf, err := goGet(r, call.This, "indexOf")
			if err != nil {
				return js.Value{}, err
			}
			v, err := r.Call(indexOf, call.This, call.Argument(0), call.Argument(1), call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			n, _ := v.ToNumber()
			return r.ToValue(n != -1)
		}},
		{"fill", 4, func(call js.FunctionCall) (js.Value, error) {
			return s.fillImpl(call.This, call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3))
		}},
		{"write", 4, s.writeMethod},
		{"toJSON", 0, s.toJSON},
		{"subarray", 2, s.subarray},
		{"slice", 2, func(call js.FunctionCall) (js.Value, error) {
			sub, err := goGet(r, call.This, "subarray")
			if err != nil {
				return js.Value{}, err
			}
			return r.Call(sub, call.This, call.Argument(0), call.Argument(1))
		}},
		{"swap16", 0, func(call js.FunctionCall) (js.Value, error) { return s.swap(call.This, 2) }},
		{"swap32", 0, func(call js.FunctionCall) (js.Value, error) { return s.swap(call.This, 4) }},
		{"swap64", 0, func(call js.FunctionCall) (js.Value, error) { return s.swap(call.This, 8) }},
	}
	for _, x := range rest {
		fn, err := s.jsFn(x.name, x.length, x.f)
		if err := s.assign(p, x.name, fn, err); err != nil {
			return err
		}
	}
	toString, err := p.Get("toString")
	if err != nil {
		return err
	}
	return p.Set("toLocaleString", toString)
}

// toInteger is lib/buffer.js's toInteger: n as an integer within the safe range, else def.
func toInteger(n float64, def float64) float64 {
	if !math.IsNaN(n) && n >= -9007199254740991 && n <= 9007199254740991 {
		if math.Mod(n, 1) == 0 {
			return n
		}
		return math.Floor(n)
	}
	return def
}

func isInteger(n float64) bool { return !math.IsInf(n, 0) && math.Trunc(n) == n }

// copyMethod is buf.copy(target[, targetStart[, sourceStart[, sourceEnd]]]).
func (s *state) copyMethod(call js.FunctionCall) (js.Value, error) {
	r := s.r
	source, target := call.This, call.Argument(0)
	if !source.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(r, "source", []string{"Buffer", "Uint8Array"}, source)
	}
	if !target.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(r, "target", []string{"Buffer", "Uint8Array"}, target)
	}
	param := func(v js.Value, def float64) (float64, error) {
		if v.IsUndefined() {
			return def, nil
		}
		n, err := v.ToNumber()
		if err != nil {
			return 0, err
		}
		if v.IsNumber() && isInteger(n) {
			return n, nil
		}
		return toInteger(n, 0), nil
	}
	targetStart, err := param(call.Argument(1), 0)
	if err != nil {
		return js.Value{}, err
	}
	if targetStart < 0 {
		return js.Value{}, errors.OutOfRange(r, "targetStart", ">= 0", s.num(targetStart), false)
	}
	// The views' byteLengths are read where copyImpl and _copyActual read them, through [[Get]].
	byteLength := func(v js.Value) (js.Value, float64, error) {
		x, err := goGet(r, v, "byteLength")
		if err != nil {
			return js.Value{}, 0, err
		}
		n, err := x.ToNumber()
		return x, n, err
	}
	sourceStart := 0.0
	if v := call.Argument(2); !v.IsUndefined() {
		if sourceStart, err = param(v, 0); err != nil {
			return js.Value{}, err
		}
		bad := sourceStart < 0
		if !bad {
			_, bl, err := byteLength(source)
			if err != nil {
				return js.Value{}, err
			}
			bad = sourceStart > bl
		}
		if bad {
			blv, _, err := byteLength(source)
			if err != nil {
				return js.Value{}, err
			}
			bs, err := blv.ToString()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, errors.OutOfRange(r, "sourceStart", ">= 0 && <= "+bs, s.num(sourceStart), false)
		}
	}
	var sourceEnd float64
	if v := call.Argument(3); v.IsUndefined() {
		if _, sourceEnd, err = byteLength(source); err != nil {
			return js.Value{}, err
		}
	} else {
		if sourceEnd, err = param(v, 0); err != nil {
			return js.Value{}, err
		}
		if sourceEnd < 0 {
			return js.Value{}, errors.OutOfRange(r, "sourceEnd", ">= 0", s.num(sourceEnd), false)
		}
	}
	_, targetLen, err := byteLength(target)
	if err != nil {
		return js.Value{}, err
	}
	if targetStart >= targetLen || sourceStart >= sourceEnd {
		return r.ToValue(0)
	}
	nb, err := s.copyActual(source, target, targetStart, sourceStart, sourceEnd)
	if err != nil {
		return js.Value{}, err
	}
	return s.num(nb), nil
}

// copyActual is lib/buffer.js's _copyActual: sourceEnd clamped to the target's byteLength past
// targetStart and the count to the source's past sourceStart, each byteLength read through [[Get]]
// where node reads it; the count it returns. _copy moves that many bytes, and past either view's
// own bytes there is nothing to move.
func (s *state) copyActual(source, target js.Value, targetStart, sourceStart, sourceEnd float64) (float64, error) {
	tbl, err := s.viewNum(target, "byteLength")
	if err != nil {
		return 0, err
	}
	if sourceEnd-sourceStart > tbl-targetStart {
		if tbl, err = s.viewNum(target, "byteLength"); err != nil {
			return 0, err
		}
		sourceEnd = sourceStart + tbl - targetStart
	}
	nb := sourceEnd - sourceStart
	sbl, err := s.viewNum(source, "byteLength")
	if err != nil {
		return 0, err
	}
	if l := sbl - sourceStart; nb > l {
		nb = l
	}
	if nb <= 0 {
		return 0, nil
	}
	src, dst := s.bytes(source), s.bytes(target)
	ts, ss := clampIndex(targetStart), clampIndex(sourceStart)
	if n := min(clampIndex(nb), len(dst)-ts, len(src)-ss); n > 0 && ts >= 0 && ss >= 0 {
		copy(dst[ts:ts+n], src[ss:ss+n])
	}
	return nb, nil
}

// toStringMethod is buf.toString([encoding[, start[, end]]]).
func (s *state) toStringMethod(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	if len(call.Arguments) == 0 {
		return s.callSlice(this, "utf8Slice", s.num(0), s.lengthOf(this))
	}
	lv, err := goGet(r, this, "length")
	if err != nil {
		return js.Value{}, err
	}
	length, _ := lv.ToNumber()
	enc, startV, endV := call.Argument(0), call.Argument(1), call.Argument(2)
	var start, end float64
	switch {
	case lessEq(startV, 0):
		start = 0
	case greaterEq(startV, length):
		return r.ToValue("")
	default:
		n, err := startV.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		start = truncOr0(n)
	}
	if endV.IsUndefined() || greater(endV, length) {
		end = length
	} else {
		n, err := endV.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		end = truncOr0(n)
	}
	if end <= start {
		return r.ToValue("")
	}
	if enc.IsUndefined() {
		return s.callSlice(this, "utf8Slice", s.num(start), s.num(end))
	}
	name, err := enc.ToString()
	if err != nil {
		return js.Value{}, err
	}
	e, ok := getEncoding(name)
	if !ok {
		return js.Value{}, errors.UnknownEncoding(r, enc)
	}
	return s.callSlice(this, encMethodName(e)+"Slice", s.num(start), s.num(end))
}

// viewNum is v[name] as lib/buffer.js reads a view's length or byteLength, a [[Get]] a replaced
// getter answers, as a number.
func (s *state) viewNum(v js.Value, name string) (float64, error) {
	x, err := goGet(s.r, v, name)
	if err != nil {
		return 0, err
	}
	return x.ToNumber()
}

// clampIndex is n as an int index: NaN is 0, and the rest is truncated into ±(kMaxLength+1), so a
// replaced getter's answer never overflows; the caller's bounds checks refuse what the bytes lack.
func clampIndex(n float64) int {
	switch {
	case n != n:
		return 0
	case n > kMaxLength:
		return kMaxLength + 1
	case n < -kMaxLength:
		return -kMaxLength - 1
	}
	return int(n)
}

func (s *state) lengthOf(v js.Value) js.Value {
	l, err := goGet(s.r, v, "length")
	if err != nil {
		return js.Value{}
	}
	return l
}

// callSlice is this[method](start, end), as lib/buffer.js calls the binding through the prototype.
func (s *state) callSlice(this js.Value, method string, start, end js.Value) (js.Value, error) {
	f, err := goGet(s.r, this, method)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.Call(f, this, start, end)
}

// The comparisons JS makes between an argument and a number.
func lessEq(v js.Value, n float64) bool {
	x, err := v.ToNumber()
	return err == nil && x <= n
}

func greaterEq(v js.Value, n float64) bool {
	x, err := v.ToNumber()
	return err == nil && x >= n
}

func greater(v js.Value, n float64) bool {
	x, err := v.ToNumber()
	return err == nil && x > n
}

// truncOr0 is Math.trunc(n) || 0.
func truncOr0(n float64) float64 {
	t := math.Trunc(n)
	if math.IsNaN(t) || t == 0 {
		return 0
	}
	return t
}

// equals is buf.equals(otherBuffer).
func (s *state) equals(call js.FunctionCall) (js.Value, error) {
	r := s.r
	other := call.Argument(0)
	if !s.isUint8Array(other) {
		return js.Value{}, errors.ArgType(r, "otherBuffer", []string{"Buffer", "Uint8Array"}, other)
	}
	if call.This.SameAs(other) {
		return r.ToValue(true)
	}
	a, b := s.bytes(call.This), s.bytes(other)
	return r.ToValue(len(a) == len(b) && (len(a) == 0 || compareBytes(a, b) == 0))
}

// inspectMethod is the custom inspector: "<Buffer 68 65 ...>", the bytes past INSPECT_MAX_BYTES
// counted, and the buffer's own non-index properties.
func (s *state) inspectMethod(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this, ctx := call.This, call.Argument(1)
	lv, err := goGet(r, this, "length")
	if err != nil {
		return js.Value{}, err
	}
	length, _ := lv.ToNumber()
	max := s.inspectMaxBytes
	actualMax := math.Min(max, length)
	remaining := length - max
	hexV, err := s.callSlice(this, "hexSlice", s.num(0), s.num(actualMax))
	if err != nil {
		return js.Value{}, err
	}
	hex := hexV.String()
	var b strings.Builder
	for i := 0; i+1 < len(hex); i += 2 {
		b.WriteString(hex[i : i+2])
		b.WriteByte(' ')
	}
	if len(hex)%2 == 1 {
		b.WriteString(hex[len(hex)-1:])
	}
	str := strings.TrimSpace(b.String())
	if remaining > 0 {
		str += " ... " + strconv.FormatFloat(remaining, 'f', -1, 64) + " more byte"
		if remaining > 1 {
			str += "s"
		}
	}
	if ctx.ToBoolean() {
		extra, err := s.inspectExtras(this, ctx)
		if err != nil {
			return js.Value{}, err
		}
		if extra != "" {
			if length != 0 {
				str += ", "
			}
			str += extra
		}
	}
	name := "Buffer"
	if ctor, err := this.Get("constructor"); err == nil && ctor.IsFunction() {
		if own, err := ctor.Has("name"); err == nil && own {
			if hasOwn, err := s.hasOwn(ctor, "name"); err == nil && hasOwn {
				if n, err := ctor.Get("name"); err == nil {
					name = n.String()
				}
			}
		}
	}
	return r.ToValue("<" + name + " " + str + ">")
}

func (s *state) hasOwn(o js.Value, key string) (bool, error) {
	object, err := s.r.Get("Object")
	if err != nil {
		return false, err
	}
	hasOwn, err := object.Get("hasOwn")
	if err != nil {
		return false, err
	}
	k, err := s.r.ToValue(key)
	if err != nil {
		return false, err
	}
	v, err := s.r.Call(hasOwn, object, o, k)
	return v.ToBoolean(), err
}

// inspectExtras is the buffer's own non-index properties (all of them with showHidden, else the
// enumerable ones), inspected compactly on one line without the braces.
func (s *state) inspectExtras(this, ctx js.Value) (string, error) {
	r := s.r
	showHidden, err := ctx.Get("showHidden")
	if err != nil {
		return "", err
	}
	filter := js.OnlyEnumerable
	if showHidden.ToBoolean() {
		filter = 0
	}
	keys, err := this.OwnPropertyNames(filter, true)
	if err != nil || len(keys) == 0 {
		return "", err
	}
	obj, err := r.NewObject()
	if err != nil {
		return "", err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return "", err
	}
	if err := obj.SetPrototype(null); err != nil {
		return "", err
	}
	for _, k := range keys {
		v, err := this.GetKey(k)
		if err != nil {
			return "", err
		}
		if err := obj.SetKey(k, v); err != nil {
			return "", err
		}
	}
	opts, err := r.NewObject()
	if err != nil {
		return "", err
	}
	object, err := r.Get("Object")
	if err != nil {
		return "", err
	}
	assign, err := object.Get("assign")
	if err != nil {
		return "", err
	}
	if _, err := r.Call(assign, object, opts, ctx); err != nil {
		return "", err
	}
	inf, err := r.ToValue(math.Inf(1))
	if err != nil {
		return "", err
	}
	if err := opts.Set("breakLength", inf); err != nil {
		return "", err
	}
	if err := opts.Set("compact", true); err != nil {
		return "", err
	}
	out, err := errors.Inspect(r, obj, opts)
	if err != nil {
		return "", err
	}
	// '[Object: null prototype] {'.length === 26
	if len(out) < 29 {
		return "", nil
	}
	return out[27 : len(out)-2], nil
}

// compareMethod is buf.compare(target[, targetStart[, targetEnd[, sourceStart[, sourceEnd]]]]).
func (s *state) compareMethod(call js.FunctionCall) (js.Value, error) {
	r := s.r
	target := call.Argument(0)
	if !s.isUint8Array(target) {
		return js.Value{}, errors.ArgType(r, "target", []string{"Buffer", "Uint8Array"}, target)
	}
	if len(call.Arguments) == 1 {
		return r.ToValue(compareBytes(s.bytes(call.This), s.bytes(target)))
	}
	// offset is the argument v, its default def, validated against [0, max]; the receiver's lengths
	// are read where lib/buffer.js reads them, the max of a given end and the default of a missing one.
	offset := func(v js.Value, name string, def, max float64) (float64, error) {
		if v.IsUndefined() {
			return def, nil
		}
		if err := errors.ValidateIntegerIn(r, v, name, 0, max); err != nil {
			return 0, err
		}
		return v.ToNumber()
	}
	targetStart, err := offset(call.Argument(1), "targetStart", 0, kMaxLength)
	if err != nil {
		return js.Value{}, err
	}
	tl, err := s.viewNum(target, "length")
	if err != nil {
		return js.Value{}, err
	}
	targetEnd, err := offset(call.Argument(2), "targetEnd", tl, tl)
	if err != nil {
		return js.Value{}, err
	}
	sourceStart, err := offset(call.Argument(3), "sourceStart", 0, kMaxLength)
	if err != nil {
		return js.Value{}, err
	}
	sl, err := s.viewNum(call.This, "length")
	if err != nil {
		return js.Value{}, err
	}
	sourceEnd, err := offset(call.Argument(4), "sourceEnd", sl, sl)
	if err != nil {
		return js.Value{}, err
	}
	if sourceStart >= sourceEnd {
		if targetStart >= targetEnd {
			return r.ToValue(0)
		}
		return r.ToValue(-1)
	}
	if targetStart >= targetEnd {
		return r.ToValue(1)
	}
	// compareOffset (CompareOffset in node_buffer.cc), over the views' own bytes.
	src, dst := s.bytes(call.This), s.bytes(target)
	if sourceStart > float64(len(src)) {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "RangeError", errors.ErrCodeOutOfRange, `The value of "sourceStart" is out of range.`))
	}
	if targetStart > float64(len(dst)) {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "RangeError", errors.ErrCodeOutOfRange, `The value of "targetStart" is out of range.`))
	}
	ss, se, ts, te := int(sourceStart), clampIndex(sourceEnd), int(targetStart), clampIndex(targetEnd)
	toCmp := min(se-ss, te-ts, len(src)-ss, len(dst)-ts)
	val := 0
	if toCmp > 0 {
		val = compareBytes(src[ss:ss+toCmp], dst[ts:ts+toCmp])
	}
	if val == 0 {
		switch {
		case se-ss > te-ts:
			val = 1
		case se-ss < te-ts:
			val = -1
		}
	}
	return r.ToValue(val)
}

// bidirectionalIndexOf is indexOf (forward) and lastIndexOf over a number, a string in an encoding,
// or a Uint8Array.
func (s *state) bidirectionalIndexOf(buf, val, byteOffsetV, encV js.Value, forward bool) (js.Value, error) {
	r := s.r
	if !buf.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(r, "buffer", []string{"Buffer", "TypedArray", "DataView"}, buf)
	}
	if byteOffsetV.IsString() {
		encV = byteOffsetV
		byteOffsetV = js.Value{}
	}
	byteOffset, err := byteOffsetV.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if byteOffset > 0x7fffffff {
		byteOffset = 0x7fffffff
	} else if byteOffset < -0x80000000 {
		byteOffset = -0x80000000
	}
	if math.IsNaN(byteOffset) {
		if forward {
			byteOffset = 0
		} else {
			lv, err := goGet(r, buf, "length")
			if err != nil {
				return js.Value{}, err
			}
			l, _ := lv.ToNumber()
			if !(l != 0 && !math.IsNaN(l)) {
				bl, err := goGet(r, buf, "byteLength")
				if err != nil {
					return js.Value{}, err
				}
				l, _ = bl.ToNumber()
			}
			byteOffset = l
		}
	}
	offset := int64(byteOffset)
	if val.IsNumber() {
		n, _ := val.ToNumber()
		return r.ToValue(indexOfNumber(s.bytes(buf), byte(toUint32(n)), offset, forward))
	}
	e := encUTF8
	known := true
	if !encV.IsUndefined() {
		name, err := encV.ToString()
		if err != nil {
			return js.Value{}, err
		}
		e, known = getEncoding(name)
	}
	if val.IsString() {
		if !known {
			return js.Value{}, errors.UnknownEncoding(r, encV)
		}
		hay := s.bytes(buf)
		if e == encUCS2 {
			hay = hay[:len(hay)&^1]
		}
		needle := needleBytes(val.String(), e)
		if e == encUTF8 || e == encUCS2 || e == encLatin1 {
			// IndexOfString sizes the needle by StringBytes::Size, which is the needle's own length.
			return r.ToValue(indexOfBytes(hay, needle, offset, forward, e == encUCS2))
		}
		return r.ToValue(indexOfBytes(hay, needle, offset, forward, false))
	}
	if s.isUint8Array(val) {
		if !known {
			e = encUTF8
		}
		return r.ToValue(indexOfBytes(s.bytes(buf), s.bytes(val), offset, forward, e == encUCS2))
	}
	return js.Value{}, errors.ArgType(r, "value", []string{"number", "string", "Buffer", "Uint8Array"}, val)
}

// indexOfOffset is node's IndexOfOffset: where a search starts, -1 when none can match.
func indexOfOffset(length, offset, needle int64, forward bool) int64 {
	if offset < 0 {
		switch {
		case offset+length >= 0:
			return length + offset
		case forward || needle == 0:
			return 0
		}
		return -1
	}
	switch {
	case offset+needle <= length:
		return offset
	case needle == 0:
		return length
	case forward:
		return -1
	}
	return length - 1
}

// indexOfBytes is IndexOfBuffer and IndexOfString's search: the first match at or after the offset,
// or the last at or before it; in 2-byte units for UCS-2.
func indexOfBytes(hay, needle []byte, offset int64, forward, ucs2 bool) int64 {
	hl, nl := int64(len(hay)), int64(len(needle))
	opt := indexOfOffset(hl, offset, nl, forward)
	if nl == 0 {
		return opt
	}
	if hl == 0 || opt <= -1 {
		return -1
	}
	if forward && nl+opt > hl || nl > hl {
		return -1
	}
	if ucs2 {
		if hl < 2 || nl < 2 {
			return -1
		}
		h := hay[:hl&^1]
		n := needle[:nl&^1]
		start := opt / 2
		units := int64(len(h) / 2)
		nunits := int64(len(n) / 2)
		match := func(i int64) bool { return string(h[2*i:2*i+2*nunits]) == string(n) }
		if forward {
			for i := start; i+nunits <= units; i++ {
				if match(i) {
					return 2 * i
				}
			}
			return -1
		}
		for i := min(start, units-nunits); i >= 0; i-- {
			if match(i) {
				return 2 * i
			}
		}
		return -1
	}
	if forward {
		for i := opt; i+nl <= hl; i++ {
			if string(hay[i:i+nl]) == string(needle) {
				return i
			}
		}
		return -1
	}
	for i := min(opt, hl-nl); i >= 0; i-- {
		if string(hay[i:i+nl]) == string(needle) {
			return i
		}
	}
	return -1
}

// indexOfNumber is IndexOfNumber: a byte, memchr forward or memrchr backward.
func indexOfNumber(hay []byte, needle byte, offset int64, forward bool) int64 {
	opt := indexOfOffset(int64(len(hay)), offset, 1, forward)
	if opt <= -1 || len(hay) == 0 {
		return -1
	}
	if forward {
		for i := opt; i < int64(len(hay)); i++ {
			if hay[i] == needle {
				return i
			}
		}
		return -1
	}
	for i := opt; i >= 0; i-- {
		if hay[i] == needle {
			return i
		}
	}
	return -1
}

// fillImpl is _fill: a number, a buffer, or a string in an encoding, over [offset, end).
func (s *state) fillImpl(buf, value, offsetV, endV, encV js.Value) (js.Value, error) {
	r := s.r
	isNumber := false
	var num float64
	var str string
	e := encUTF8
	switch {
	case value.IsString():
		var err error
		if offsetV.IsUndefined() || offsetV.IsString() {
			encV = offsetV
			offsetV = s.num(0)
			endV, err = goGet(r, buf, "length")
		} else if endV.IsString() {
			encV = endV
			endV, err = goGet(r, buf, "length")
		}
		if err != nil {
			return js.Value{}, err
		}
		var ok bool
		if e, ok = normalizeEncoding(encV); !ok {
			if err := errors.ValidateString(r, encV, "encoding"); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, errors.UnknownEncoding(r, encV)
		}
		str = value.String()
		if units := wtf8.Decode(str); len(units) == 0 {
			isNumber, num = true, 0
		} else if len(units) == 1 && e == encUTF8 && units[0] < 128 || len(units) == 1 && e == encLatin1 {
			isNumber, num = true, float64(units[0])
		}
	case value.IsArrayBufferView():
	default:
		isNumber = true
		n, err := value.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		num = n
	}
	start, end, done, err := s.fillRange(buf, offsetV, endV)
	if err != nil || done {
		return buf, err
	}
	b := s.bytes(buf)
	if start > end || end > len(b) {
		return js.Value{}, outOfBounds(r, "")
	}
	if isNumber {
		v := byte(toUint32(num))
		for i := start; i < end; i++ {
			b[i] = v
		}
		return buf, nil
	}
	// The binding's Fill: the pattern written once, then doubled.
	var n int
	switch {
	case !value.IsString():
		n = copy(b[start:end], s.bytes(value))
	case e == encUTF8 || e == encUCS2:
		n = copy(b[start:end], needleBytes(str, e))
	default:
		n = write(b[start:end], str, e)
	}
	if fillLen := end - start; n < fillLen {
		if n == 0 {
			return js.Value{}, errors.ArgValue(r, "value", value, "")
		}
		for in := n; in < fillLen; {
			in += copy(b[start+in:end], b[start:start+min(in, fillLen-in)])
		}
	}
	return buf, nil
}

// fillRange checks [offset, end) of buf as _fill does, buf.length read where it reads it; done when
// the range is empty.
func (s *state) fillRange(buf, offsetV, endV js.Value) (start, end int, done bool, err error) {
	r := s.r
	if offsetV.IsUndefined() {
		e, err := s.viewNum(buf, "length")
		return 0, clampIndex(e), false, err
	}
	if err := errors.ValidateIntegerIn(r, offsetV, "offset", 0, kMaxLength); err != nil {
		return 0, 0, false, err
	}
	o, _ := offsetV.ToNumber()
	length, err := s.viewNum(buf, "length")
	if err != nil {
		return 0, 0, false, err
	}
	e := length
	if !endV.IsUndefined() {
		if err := errors.ValidateIntegerIn(r, endV, "end", 0, length); err != nil {
			return 0, 0, false, err
		}
		e, _ = endV.ToNumber()
	}
	if o >= e {
		return 0, 0, true, nil
	}
	return int(o), clampIndex(e), false, nil
}

// writeMethod is buf.write(string[, offset[, length]][, encoding]).
func (s *state) writeMethod(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	str, offsetV, lengthV, encV := call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3)
	// Each read is lib/buffer.js's this.length, a [[Get]] a replaced getter answers.
	thisLength := func() (js.Value, float64, error) {
		lv, err := goGet(r, this, "length")
		if err != nil {
			return js.Value{}, 0, err
		}
		n, err := lv.ToNumber()
		return lv, n, err
	}
	if offsetV.IsUndefined() {
		lv, _, err := thisLength()
		if err != nil {
			return js.Value{}, err
		}
		return s.callWrite(this, "utf8Write", str, s.num(0), lv)
	}
	if lengthV.IsUndefined() && offsetV.IsString() {
		lv, _, err := thisLength()
		if err != nil {
			return js.Value{}, err
		}
		encV = offsetV
		lengthV = lv
		offsetV = s.num(0)
	} else {
		_, length, err := thisLength()
		if err != nil {
			return js.Value{}, err
		}
		if err := errors.ValidateIntegerIn(r, offsetV, "offset", 0, length); err != nil {
			return js.Value{}, err
		}
		if _, length, err = thisLength(); err != nil {
			return js.Value{}, err
		}
		off, _ := offsetV.ToNumber()
		remaining := length - off
		switch {
		case lengthV.IsUndefined():
			lengthV = s.num(remaining)
		case lengthV.IsString():
			encV = lengthV
			lengthV = s.num(remaining)
		default:
			if _, length, err = thisLength(); err != nil {
				return js.Value{}, err
			}
			if err := errors.ValidateIntegerIn(r, lengthV, "length", 0, length); err != nil {
				return js.Value{}, err
			}
			if l, _ := lengthV.ToNumber(); l > remaining {
				lengthV = s.num(remaining)
			}
		}
	}
	if !encV.ToBoolean() || encV.IsString() && encV.String() == "utf8" {
		return s.callWrite(this, "utf8Write", str, offsetV, lengthV)
	}
	if encV.IsString() && encV.String() == "ascii" {
		return s.callWrite(this, "asciiWrite", str, offsetV, lengthV)
	}
	name, err := encV.ToString()
	if err != nil {
		return js.Value{}, err
	}
	e, ok := getEncoding(name)
	if !ok {
		return js.Value{}, errors.UnknownEncoding(r, encV)
	}
	return s.callWrite(this, encMethodName(e)+"Write", str, offsetV, lengthV)
}

func (s *state) callWrite(this js.Value, method string, str, offset, length js.Value) (js.Value, error) {
	f, err := goGet(s.r, this, method)
	if err != nil {
		return js.Value{}, err
	}
	return s.r.Call(f, this, str, offset, length)
}

// toJSON is buf.toJSON(): { type: 'Buffer', data: [...bytes] }.
// this.length is read as lib/buffer.js reads it: to test, to size new Array and to bound each step;
// an index past the view's bytes reads undefined.
func (s *state) toJSON(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	n, err := s.viewNum(this, "length")
	if err != nil {
		return js.Value{}, err
	}
	var data js.Value
	if !(n > 0) {
		if data, err = r.NewArray(); err != nil {
			return js.Value{}, err
		}
	} else {
		// new Array(this.length).
		lv, err := goGet(r, this, "length")
		if err != nil {
			return js.Value{}, err
		}
		if lv.IsNumber() {
			l, _ := lv.ToNumber()
			data, err = r.NewArrayLength(l)
		} else {
			data, err = r.NewArray(lv)
		}
		if err != nil {
			return js.Value{}, err
		}
		for i := 0; ; i++ {
			l, err := s.viewNum(this, "length")
			if err != nil {
				return js.Value{}, err
			}
			if !(float64(i) < l) {
				break
			}
			var x js.Value
			if b := s.bytes(this); i < len(b) {
				x = r.Number(float64(b[i]))
			}
			if err := data.SetIndex(int64(i), x); err != nil {
				return js.Value{}, err
			}
		}
	}
	keys := [2]js.PropKey{s.kType, s.kData}
	vals := [2]js.Value{s.typeName, data}
	return r.NewObjectWith(js.Value{}, keys[:], vals[:])
}

// adjustOffset is lib/buffer.js's adjustOffset.
func adjustOffset(v js.Value, length float64) (float64, error) {
	n, err := v.ToNumber()
	if err != nil {
		return 0, err
	}
	offset := math.Trunc(n)
	switch {
	case offset == 0:
		return 0, nil
	case offset < 0:
		offset += length
		if offset > 0 {
			return offset, nil
		}
		return 0, nil
	case offset < length:
		return offset, nil
	case math.IsNaN(offset):
		return 0, nil
	}
	return length, nil
}

// subarray is buf.subarray([start[, end]]): a FastBuffer over the same memory.
func (s *state) subarray(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	lv, err := goGet(r, this, "length")
	if err != nil {
		return js.Value{}, err
	}
	srcLength, _ := lv.ToNumber()
	start, err := adjustOffset(call.Argument(0), srcLength)
	if err != nil {
		return js.Value{}, err
	}
	end := srcLength
	if e := call.Argument(1); !e.IsUndefined() {
		if end, err = adjustOffset(e, srcLength); err != nil {
			return js.Value{}, err
		}
	}
	newLength := 0.0
	if end > start {
		newLength = end - start
	}
	ab, err := goGet(r, this, "buffer")
	if err != nil {
		return js.Value{}, err
	}
	bo, err := goGet(r, this, "byteOffset")
	if err != nil {
		return js.Value{}, err
	}
	off, _ := bo.ToNumber()
	return s.newFast(ab, s.num(off+start), s.num(newLength))
}

// swap is swap16/32/64: each group of size bytes reversed in place. this.length is read once, as
// lib/buffer.js reads it: a short buffer is swapped by index up to it, a long one by the binding over
// the view's own bytes.
func (s *state) swap(this js.Value, size int) (js.Value, error) {
	r := s.r
	n, err := s.viewNum(this, "length")
	if err != nil {
		return js.Value{}, err
	}
	if math.Mod(n, float64(size)) != 0 {
		return js.Value{}, errors.Coded(r, "RangeError", "ERR_INVALID_BUFFER_SIZE", "Buffer size must be a multiple of "+strconv.Itoa(size*8)+"-bits")
	}
	b := s.bytes(this)
	limit := 192.0
	if size == 2 {
		limit = 128
	}
	if n < limit {
		for i := 0; float64(i) < n; i += size {
			for a, z := i, i+size-1; a < z; a, z = a+1, z-1 {
				swapAt(b, a, z)
			}
		}
		return this, nil
	}
	for i := 0; i+size <= len(b); i += size {
		for a, z := i, i+size-1; a < z; a, z = a+1, z-1 {
			b[a], b[z] = b[z], b[a]
		}
	}
	return this, nil
}

// swapAt is lib/buffer.js's swap(b, n, m) on a Uint8Array's bytes: an index past them reads
// undefined, which writes as 0, and takes no write.
func swapAt(b []byte, n, m int) {
	var x, y byte
	if n < len(b) {
		x = b[n]
	}
	if m < len(b) {
		y = b[m]
	}
	if n < len(b) {
		b[n] = y
	}
	if m < len(b) {
		b[m] = x
	}
}
