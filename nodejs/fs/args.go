package fs

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
)

// Argument handling: node's lib/internal/fs/utils.js.

const kMaxUserId = 1<<32 - 1

func (a *api) num(f float64) js.Value { return a.val(f) }

func (a *api) val(x any) js.Value {
	v, err := a.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// opt reads options[name]; undefined when options is nullish.
func (a *api) opt(o js.Value, name string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, nil
	}
	return o.Get(name)
}

// isUint8Array is v instanceof Uint8Array.
func (a *api) isUint8Array(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	g, err := a.r.GlobalObject()
	if err != nil {
		return false, err
	}
	u8, err := g.Get("Uint8Array")
	if err != nil {
		return false, err
	}
	return a.r.InstanceOf(v, u8)
}

// isURL is node's isURL: a URL-like object, href and protocol set, auth and path undefined.
func (a *api) isURL(v js.Value) (bool, error) {
	if !v.IsObject() {
		return false, nil
	}
	for _, k := range []string{"href", "protocol"} {
		x, err := v.Get(k)
		if err != nil || !x.ToBoolean() {
			return false, err
		}
	}
	for _, k := range []string{"auth", "path"} {
		x, err := v.Get(k)
		if err != nil || !x.IsUndefined() {
			return false, err
		}
	}
	return true, nil
}

func (a *api) toPathIfFileURL(v js.Value) (js.Value, error) {
	ok, err := a.isURL(v)
	if err != nil || !ok {
		return v, err
	}
	url, err := a.require("url")
	if err != nil {
		return js.Value{}, err
	}
	f, err := url.Get("fileURLToPath")
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(js.Value{}, v)
}

// validatedPath is getValidatedPath(fileURLOrPath, propName), which hideStackFrames wraps.
func (a *api) validatedPath(v js.Value, prop string) (string, error) {
	s, err := a.checkPath(v, prop)
	return s, a.hide(err)
}

func (a *api) checkPath(v js.Value, prop string) (string, error) {
	path, err := a.toPathIfFileURL(v)
	if err != nil {
		return "", err
	}
	u8, err := a.isUint8Array(path)
	if err != nil {
		return "", err
	}
	var s string
	switch {
	case path.IsString():
		s = path.String()
	case u8:
		s = string(buffer.Bytes(a.r, path))
	default:
		return "", errors.ArgType(a.r, prop, []string{"string", "Buffer", "URL"}, path)
	}
	if strings.IndexByte(s, 0) >= 0 {
		return "", errors.ArgValue(a.r, prop, path, "must be a string, Uint8Array, or URL without null bytes")
	}
	return s, nil
}

func (a *api) path(v js.Value) (string, error) { return a.validatedPath(v, "path") }

// validatedFd is getValidatedFd(fd, propName).
func (a *api) validatedFd(v js.Value, prop string) (int, error) {
	if v.IsNumber() {
		if f, _ := v.ToNumber(); f == 0 {
			return 0, nil
		}
	}
	if err := errors.ValidateInt32(a.r, v, prop, 0, math.MaxInt32); err != nil {
		return 0, err
	}
	f, _ := v.ToNumber()
	return int(f), nil
}

func (a *api) fd(v js.Value) (int, error) { return a.validatedFd(v, "fd") }

// isFd is fs's isFd, validators' isInt32: v === (v | 0). The | converts v as JavaScript's does, so
// a Symbol throws, a BigInt does not mix with the 0, and an object's valueOf runs.
func (a *api) isFd(v js.Value) (bool, error) {
	if v.IsNumber() {
		f, _ := v.ToNumber()
		i, _ := v.ToInt32()
		return f == float64(i), nil
	}
	return false, a.in(sIsInt32, js.Value{}, func() error {
		n, err := a.r.ToNumeric(v)
		if err != nil {
			return err
		}
		if n.IsBigInt() {
			return a.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		return nil
	})
}

// target is a path or, for a number that is a descriptor, the validated fd, as readFile and
// writeFile take either.
func (a *api) target(v js.Value, prop string) (pathOrFd, error) {
	fd, err := a.isFd(v)
	if err != nil {
		return pathOrFd{}, err
	}
	if fd {
		fd, err := a.fd(v)
		return pathOrFd{fd: fd, isFd: true}, err
	}
	p, err := a.validatedPath(v, prop)
	return pathOrFd{path: p}, err
}

// int32Target is the path or fd of node's C++ fast paths for UTF-8, readFileUtf8 and writeFileUtf8:
// an int32 is an fd as it stands (the read or write fails for one that is not open), anything else
// a validated path; the caller checks with isInt32 at isInt32 and validates at validate.
func (a *api) int32Target(v js.Value, isInt32, validate fsite) (pathOrFd, error) {
	a.at(isInt32)
	fd, err := a.isFd(v)
	if err != nil {
		return pathOrFd{}, err
	}
	if fd {
		i, _ := v.ToInt32()
		return pathOrFd{fd: int(i), isFd: true}, nil
	}
	a.at(validate)
	p, err := a.validatedPath(v, "path")
	return pathOrFd{path: p}, err
}

var flagStrings = map[string]int{}

func init() {
	c := map[string]int{}
	for _, k := range constants() {
		c[k.name] = k.value
	}
	rd, rw, wr := c["O_RDONLY"], c["O_RDWR"], c["O_WRONLY"]
	cr, ex, tr, ap, sy := c["O_CREAT"], c["O_EXCL"], c["O_TRUNC"], c["O_APPEND"], c["O_SYNC"]
	for k, v := range map[string]int{
		"r": rd, "rs": rd | sy, "sr": rd | sy, "r+": rw, "rs+": rw | sy, "sr+": rw | sy,
		"w": tr | cr | wr, "wx": tr | cr | wr | ex, "xw": tr | cr | wr | ex,
		"w+": tr | cr | rw, "wx+": tr | cr | rw | ex, "xw+": tr | cr | rw | ex,
		"a": ap | cr | wr, "ax": ap | cr | wr | ex, "xa": ap | cr | wr | ex, "as": ap | cr | wr | sy, "sa": ap | cr | wr | sy,
		"a+": ap | cr | rw, "ax+": ap | cr | rw | ex, "xa+": ap | cr | rw | ex, "as+": ap | cr | rw | sy, "sa+": ap | cr | rw | sy,
	} {
		flagStrings[k] = v
	}
}

// stringToFlags is node's stringToFlags(flags, name): name is a number's, which validateInt32
// checks; a string that is no flag is always 'flags' in the error.
func (a *api) stringToFlags(v js.Value, name string) (int, error) {
	if v.IsNumber() {
		if err := a.in(sStringToFlagsInt32, js.Value{}, func() error {
			return errors.ValidateInt32(a.r, v, name, math.MinInt32, math.MaxInt32)
		}); err != nil {
			return 0, err
		}
		n, _ := v.ToInt32()
		return int(n), nil
	}
	if v.IsNullish() {
		return flagStrings["r"], nil
	}
	if v.IsString() {
		if f, ok := flagStrings[v.String()]; ok {
			return f, nil
		}
	}
	return 0, a.in(sStringToFlags, js.Value{}, func() error { return errors.ArgValue(a.r, "flags", v, "is invalid") })
}

func isOctal(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return true
}

// parseFileMode is node's parseFileMode(value, name, def); hasDef false is no default. Its own throw
// is a HideStackFramesError nothing recaptures: no frames.
func (a *api) parseFileMode(v js.Value, name string, def int, hasDef bool) (int, error) {
	if v.IsNullish() && hasDef {
		v = a.val(def)
	}
	if v.IsString() {
		s := v.String()
		if !isOctal(s) {
			return 0, a.hiddenError("ERR_INVALID_ARG_VALUE", a.val(name), v, a.val("must be a 32-bit unsigned integer or an octal string"))
		}
		n, err := strconv.ParseUint(s, 8, 64)
		f := float64(n)
		if err != nil {
			f = math.Inf(1)
		}
		v = a.val(f)
	}
	if err := a.in(sParseFileMode, js.Value{}, func() error { return errors.ValidateUint32(a.r, v, name, false) }); err != nil {
		return 0, err
	}
	f, _ := v.ToNumber()
	return int(f), nil
}

func (a *api) isEncoding(enc js.Value) bool {
	return enc.IsString() && buffer.StringCodecByName(enc.String()) != nil
}

func (a *api) assertEncoding(enc js.Value) error {
	if enc.ToBoolean() && !a.isEncoding(enc) {
		return a.in(sAssertEncoding, js.Value{}, func() error {
			return errors.ArgValue(a.r, "encoding", enc, "is invalid encoding")
		})
	}
	return nil
}

// validateEncoding is fs's validateEncoding(data, encoding): hex data of odd length is refused.
func (a *api) validateEncoding(data, enc js.Value) error {
	name, _, err := nodeutil.NormalizeEncoding(a.r, enc)
	if err != nil || name != "hex" {
		return err
	}
	n, err := data.Length()
	if err != nil || n%2 == 0 {
		return err
	}
	return errors.ArgValue(a.r, "encoding", enc, "is invalid for data of length "+strconv.FormatInt(n, 10))
}

// stringBytes is the binding's writeString's bytes of s: in encoding enc, UTF-8 when enc names
// none (ParseEncoding's default).
func (a *api) stringBytes(s, enc js.Value) (js.Value, float64, error) {
	var c buffer.StringCodec
	if enc.IsString() {
		c = buffer.StringCodecByName(enc.String())
	}
	if c == nil {
		c = buffer.StringCodecByName("utf8")
	}
	b := c.Decode(s.String())
	v, err := buffer.WrapBytes(a.r, b)
	return v, float64(len(b)), err
}

// getOptions is node's getOptions(options, defaultOptions): the options object fs reads from. def
// makes the defaults object when one is needed (nil: kEmptyObject).
func (a *api) getOptions(options js.Value, def func() (js.Value, error)) (js.Value, error) {
	defaults := func() (js.Value, error) {
		if def == nil {
			return a.emptyObject, nil
		}
		return def()
	}
	if options.IsNullish() || options.IsFunction() {
		return defaults()
	}
	return inV(a, sGetOptions, js.Value{}, func() (js.Value, error) { return a.checkOptions(options, defaults) })
}

func (a *api) checkOptions(options js.Value, defaults func() (js.Value, error)) (js.Value, error) {
	if options.IsString() {
		o, err := defaults()
		if err != nil {
			return js.Value{}, err
		}
		cp, err := a.spread(o)
		if err != nil {
			return js.Value{}, err
		}
		if err := cp.Set("encoding", options); err != nil {
			return js.Value{}, err
		}
		options = cp
	} else if !options.IsObject() {
		return js.Value{}, errors.ArgType(a.r, "options", []string{"string", "Object"}, options)
	}
	a.at(sGetOptionsEncoding)
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	if !(enc.IsString() && enc.String() == "buffer") {
		if err := a.assertEncoding(enc); err != nil {
			return js.Value{}, err
		}
	}
	a.at(sGetOptionsSignal)
	signal, err := options.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateAbortSignal(a.r, signal, "options.signal"); err != nil {
		return js.Value{}, err
	}
	return options, nil
}

// internalErrors is require('internal/errors')[name].
func (a *api) internalErrors(name string) (js.Value, error) {
	m, err := builtin.Require(a.r, "internal/errors")
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}

// aborted is signal?.aborted, as a boolean.
func (a *api) aborted(signal js.Value) (bool, error) {
	v, err := a.opt(signal, "aborted")
	return v.ToBoolean(), err
}

// abortError is new AbortError(undefined, { cause: signal.reason }).
func (a *api) abortError(signal js.Value) (js.Value, error) {
	reason, err := signal.Get("reason")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("cause", reason); err != nil {
		return js.Value{}, err
	}
	ctor, err := a.internalErrors("AbortError")
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(ctor, js.Value{}, opts)
}

// checkAborted is fs's checkAborted(signal, callback): when signal is aborted, callback gets an
// AbortError, at once, and checkAborted says so.
func (a *api) checkAborted(signal, cb js.Value) (bool, error) {
	if signal.IsNullish() {
		return false, nil
	}
	return inV(a, sCheckAborted, js.Value{}, func() (bool, error) {
		if ab, err := a.aborted(signal); err != nil || !ab {
			return false, err
		}
		a.at(sCheckAbortedError)
		e, err := a.abortError(signal)
		if err != nil {
			return true, err
		}
		a.at(sCheckAbortedCallback)
		return true, call(cb, e)
	})
}

// throwIfAborted is fs/promises' checkAborted(signal): when signal is aborted, it throws the
// AbortError, made in its frame.
func (a *api) throwIfAborted(signal js.Value) error {
	if ab, err := a.aborted(signal); err != nil || !ab {
		return err
	}
	return a.in(sPCheckAborted, js.Value{}, func() error {
		e, err := a.abortError(signal)
		if err != nil {
			return err
		}
		return a.r.Throw(e)
	})
}

// aggregateTwoErrors is internal/errors' aggregateTwoErrors(inner, outer): the one that is there,
// or both in outer's AggregateError.
func (a *api) aggregateTwoErrors(inner, outer js.Value) (js.Value, error) {
	if !inner.ToBoolean() || !outer.ToBoolean() {
		return or(inner, outer), nil
	}
	f, err := a.internalErrors("aggregateTwoErrors")
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(js.Value{}, inner, outer)
}

// spread is { ...srcs[0], ...srcs[1], ... }.
func (a *api) spread(srcs ...js.Value) (js.Value, error) {
	target, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, src := range srcs {
		if err := target.CopyDataProperties(src); err != nil {
			return js.Value{}, err
		}
	}
	return target, nil
}

// options makes a plain object of the given properties, in order.
func (a *api) options(kv ...any) func() (js.Value, error) {
	return func() (js.Value, error) {
		o, err := a.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i := 0; i+1 < len(kv); i += 2 {
			if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
				return js.Value{}, err
			}
		}
		return o, nil
	}
}

// copyObject is node's copyObject: for-in's keys (own and inherited enumerable) copied to a new
// object.
func (a *api) copyObject(src js.Value) (js.Value, error) {
	target, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if !src.IsObject() {
		return target, nil
	}
	keys, err := forInKeys(src)
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range keys {
		v, err := src.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		if err := target.SetKey(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return target, nil
}

const (
	kMaximumAccessMode = 7 // F_OK | R_OK | W_OK | X_OK
	kMaximumCopyMode   = 1 | 2 | 4
)

// validMode is the binding's access mode check, GetValidFileMode.
func (a *api) validMode(mode js.Value) (int, error) { return a.validFileMode(mode, kMaximumAccessMode) }

// copyMode is the binding's copyFile mode check, GetValidFileMode.
func (a *api) copyMode(mode js.Value) (int, error) { return a.validFileMode(mode, kMaximumCopyMode) }

// validFileMode is node_file.cc's GetValidFileMode: null or undefined for 0, else a number in
// [0, max], read as V8's Int32::Value reads it: truncated, and NaN, the infinities and the numbers
// past int32 INT32_MIN, as x86-64's conversion makes them.
func (a *api) validFileMode(mode js.Value, max int) (int, error) {
	if mode.IsNullish() {
		return 0, nil
	}
	if !mode.IsNumber() {
		return 0, errors.Throw(errors.NewNativeError(a.r, "TypeError", "ERR_INVALID_ARG_TYPE", "mode must be int32 or null/undefined"))
	}
	f, _ := mode.ToNumber()
	m := math.MinInt32
	if f > math.MinInt32-1 && f < math.MaxInt32+1 {
		m = int(int32(f))
	}
	if m < 0 || m > max {
		return 0, errors.Throw(errors.NewNativeError(a.r, "RangeError", "ERR_OUT_OF_RANGE", "mode is out of range: >= 0 && <= "+strconv.Itoa(max)))
	}
	return m, nil
}

func (a *api) validateBuffer(buf js.Value, name string) error {
	if !buf.IsArrayBufferView() {
		return errors.ArgType(a.r, name, []string{"Buffer", "TypedArray", "DataView"}, buf)
	}
	return nil
}

func (a *api) validateStringAfterView(v js.Value, name string) error {
	if !v.IsString() {
		return errors.ArgType(a.r, name, []string{"string", "Buffer", "TypedArray", "DataView"}, v)
	}
	return nil
}

func (a *api) numStr(f float64) string {
	s, err := a.val(f).ToString()
	if err != nil {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	return s
}

func (a *api) offsetLengthRead(offset, length, bufLen float64) error {
	switch {
	case offset < 0:
		return errors.OutOfRange(a.r, "offset", ">= 0", a.num(offset), false)
	case length < 0:
		return errors.OutOfRange(a.r, "length", ">= 0", a.num(length), false)
	case offset+length > bufLen:
		return errors.OutOfRange(a.r, "length", "<= "+a.numStr(bufLen-offset), a.num(length), false)
	}
	return nil
}

func (a *api) offsetLengthWrite(offset, length float64, lengthVal js.Value, byteLength float64) error {
	switch {
	case offset > byteLength:
		return errors.OutOfRange(a.r, "offset", "<= "+a.numStr(byteLength), a.num(offset), false)
	case length > byteLength-offset:
		return errors.OutOfRange(a.r, "length", "<= "+a.numStr(byteLength-offset), a.num(length), false)
	case length < 0:
		return errors.OutOfRange(a.r, "length", ">= 0", a.num(length), false)
	}
	return errors.ValidateInt32(a.r, lengthVal, "length", 0, math.MaxInt32)
}

var maxPosition = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 63), big.NewInt(1))

// validatePosition is node's validatePosition(position, name).
func (a *api) validatePosition(pos js.Value, name string) error {
	switch {
	case pos.IsNumber():
		return errors.ValidateIntegerIn(a.r, pos, name, -1, 1<<53-1)
	case pos.IsBigInt():
		b := pos.ToBigInt()
		if b.Cmp(big.NewInt(-1)) < 0 || b.Cmp(maxPosition) > 0 {
			return errors.OutOfRange(a.r, name, ">= -1 && <= "+maxPosition.String(), pos, false)
		}
		return nil
	}
	return errors.ArgType(a.r, name, []string{"integer", "bigint"}, pos)
}

// positionNumber is Number(position).
func positionNumber(pos js.Value) float64 {
	if pos.IsBigInt() {
		f, _ := new(big.Float).SetInt(pos.ToBigInt()).Float64()
		return f
	}
	f, _ := pos.ToNumber()
	return f
}

// toUnixTimestamp is node's toUnixTimestamp(time, name).
func (a *api) toUnixTimestamp(t js.Value, name string) (float64, error) {
	if t.IsString() { // +time == time: the string is a number
		if n, err := t.ToNumber(); err != nil || !math.IsNaN(n) {
			return n, err
		}
	}
	if t.IsNumber() {
		f, _ := t.ToNumber()
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			if f < 0 {
				return float64(time.Now().UnixMilli()) / 1000, nil
			}
			return f, nil
		}
	}
	if t.IsObject() && a.r.InternalClass(t) == "Date" {
		prim, err := builtin.Primordials(a.r)
		if err != nil {
			return 0, err
		}
		getTime, err := prim.Get("DatePrototypeGetTime")
		if err != nil {
			return 0, err
		}
		ms, err := getTime.Call(js.Value{}, t)
		if err != nil {
			return 0, err
		}
		f, err := ms.ToNumber()
		return f / 1000, err
	}
	return 0, a.in(sToUnixTimestamp, js.Value{}, func() error {
		return errors.ArgType(a.r, name, []string{"Date", "Time in seconds"}, t)
	})
}

// dateCtor is the primordial Date, which a program's own globalThis.Date does not replace.
func (a *api) dateCtor() (js.Value, error) {
	prim, err := builtin.Primordials(a.r)
	if err != nil {
		return js.Value{}, err
	}
	return prim.Get("Date")
}

// isUTF8Name is `encoding === 'utf8' || encoding === 'utf-8'`, the test of node's UTF-8 fast paths.
func isUTF8Name(enc js.Value) bool {
	if !enc.IsString() {
		return false
	}
	s := enc.String()
	return s == "utf8" || s == "utf-8"
}

func isUTF8(enc js.Value) bool {
	if !enc.ToBoolean() {
		return true
	}
	s := enc.String()
	return enc.IsString() && (s == "utf8" || s == "utf-8")
}

// encodeResult is node's encodeResult(str, encoding): str, or its UTF-8 bytes as a Buffer or in
// another encoding.
func (a *api) encodeResult(s string, enc js.Value) (js.Value, error) {
	if isUTF8(enc) {
		return a.r.ToValue(s)
	}
	if enc.IsString() && enc.String() == "buffer" {
		return buffer.WrapBytes(a.r, []byte(s))
	}
	return buffer.EncodeBytes(a.r, []byte(s), enc)
}

// encodeData is node's encodeData(buffer, encoding).
func (a *api) encodeData(buf js.Value, enc js.Value) (js.Value, error) {
	if !enc.ToBoolean() || (enc.IsString() && enc.String() == "buffer") {
		return buf, nil
	}
	toString, err := buf.Get("toString")
	if err != nil {
		return js.Value{}, err
	}
	return toString.Call(buf, enc)
}

// toBuffer is node's toBuffer(data, encoding): the bytes to write.
func (a *api) toBuffer(data, enc js.Value) ([]byte, js.Value, error) {
	if data.IsArrayBufferView() {
		b, _ := a.r.Bytes(data)
		return b, data, nil
	}
	if err := a.validateStringAfterView(data, "data"); err != nil {
		return nil, js.Value{}, err
	}
	name := "utf8"
	if enc.ToBoolean() {
		name = enc.String()
	}
	c := buffer.StringCodecByName(name)
	if c == nil {
		return nil, js.Value{}, errors.UnknownEncoding(a.r, enc)
	}
	return c.Decode(data.String()), js.Value{}, nil
}

func (a *api) validateFunction(cb js.Value) error { return errors.ValidateFunction(a.r, cb, "cb") }

// makeCallback and makeStatsCallback are fs's checks of a callback the binding is to call, in their
// own frames.
func (a *api) makeCallback(cb js.Value) error {
	return a.in(sMakeCallback, js.Value{}, func() error { return a.validateFunction(cb) })
}

func (a *api) makeStatsCallback(cb js.Value) error {
	return a.in(sMakeStatsCallback, js.Value{}, func() error { return a.validateFunction(cb) })
}

// bindingFd is the binding's own check of an fd (GetValidatedFd), as close, fstat, fsync, fdatasync,
// ftruncate, fchmod, fchown and futimes make it.
func (a *api) bindingFd(v js.Value) (int, error) { return errors.NativeFd(a.r, v) }
