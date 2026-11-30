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

// validatedPath is getValidatedPath(fileURLOrPath, propName).
func (a *api) validatedPath(v js.Value, prop string) (string, error) {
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

// isFd is (path >>> 0) === path.
func isFd(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f >= 0 && f <= math.MaxUint32 && f == math.Trunc(f)
}

// target is a path or, for a number that is a descriptor, the validated fd, as readFile and
// writeFile take either.
func (a *api) target(v js.Value, prop string) (pathOrFd, error) {
	if isFd(v) {
		fd, err := a.fd(v)
		return pathOrFd{fd: fd, isFd: true}, err
	}
	p, err := a.validatedPath(v, prop)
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

// stringToFlags is node's stringToFlags(flags, name).
func (a *api) stringToFlags(v js.Value, name string) (int, error) {
	if v.IsNumber() {
		n, err := v.ToInteger()
		return int(n), err
	}
	if v.IsNullish() {
		return flagStrings["r"], nil
	}
	if v.IsString() {
		if f, ok := flagStrings[v.String()]; ok {
			return f, nil
		}
	}
	return 0, errors.ArgValue(a.r, name, v, "is invalid")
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

// parseFileMode is node's parseFileMode(value, name, def); hasDef false is no default.
func (a *api) parseFileMode(v js.Value, name string, def int, hasDef bool) (int, error) {
	if v.IsNullish() && hasDef {
		v = a.val(def)
	}
	if v.IsString() {
		s := v.String()
		if !isOctal(s) {
			return 0, errors.ArgValue(a.r, name, v, "must be a 32-bit unsigned integer or an octal string")
		}
		n, err := strconv.ParseUint(s, 8, 64)
		f := float64(n)
		if err != nil {
			f = math.Inf(1)
		}
		v = a.val(f)
	}
	if err := errors.ValidateUint32(a.r, v, name, false); err != nil {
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
		return errors.ArgValue(a.r, "encoding", enc, "is invalid encoding")
	}
	return nil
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
	enc, err := options.Get("encoding")
	if err != nil {
		return js.Value{}, err
	}
	if !(enc.IsString() && enc.String() == "buffer") {
		if err := a.assertEncoding(enc); err != nil {
			return js.Value{}, err
		}
	}
	signal, err := options.Get("signal")
	if err != nil {
		return js.Value{}, err
	}
	if !signal.IsUndefined() {
		aborted, err := a.opt(signal, "aborted")
		if err != nil {
			return js.Value{}, err
		}
		if aborted.ToBoolean() {
			reason, err := signal.Get("reason")
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, a.abortError(reason)
		}
	}
	return options, nil
}

// abortError throws node's AbortError('The operation was aborted', { cause }).
func (a *api) abortError(cause js.Value) error {
	opts, err := a.r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("cause", cause); err != nil {
		return err
	}
	e, err := a.r.NewErrorWithOptions("Error", "The operation was aborted", opts)
	if err != nil {
		return err
	}
	if err := e.Set("code", "ABORT_ERR"); err != nil {
		return err
	}
	if err := e.Set("name", "AbortError"); err != nil {
		return err
	}
	return a.r.Throw(e)
}

// spread is { ...o }: o's own enumerable properties, copied in order.
func (a *api) spread(o js.Value) (js.Value, error) {
	assign, err := a.objectAssign()
	if err != nil {
		return js.Value{}, err
	}
	target, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return assign.Call(js.Value{}, target, o)
}

func (a *api) objectAssign() (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	obj, err := g.Get("Object")
	if err != nil {
		return js.Value{}, err
	}
	return obj.Get("assign")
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

// getValidMode is access's mode check.
func (a *api) validMode(mode js.Value) (int, error) {
	if mode.IsNullish() {
		return 0, nil
	}
	if err := errors.ValidateIntegerIn(a.r, mode, "mode", 0, 7); err != nil {
		return 0, err
	}
	f, _ := mode.ToNumber()
	return int(f), nil
}

const kMaximumCopyMode = 1 | 2 | 4

// copyMode is the check node's C++ copyFile binding makes.
func (a *api) copyMode(mode js.Value) (int, error) {
	if mode.IsNullish() {
		return 0, nil
	}
	f, _ := mode.ToNumber()
	if !mode.IsNumber() || f != math.Trunc(f) || math.IsInf(f, 0) || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, errors.Coded(a.r, "TypeError", "ERR_INVALID_ARG_TYPE", "mode must be int32 or null/undefined")
	}
	if f < 0 || f > kMaximumCopyMode {
		return 0, errors.Coded(a.r, "RangeError", "ERR_OUT_OF_RANGE", "mode is out of range: >= 0 && <= "+strconv.Itoa(kMaximumCopyMode))
	}
	return int(f), nil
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
	if t.IsObject() {
		date, err := a.dateCtor()
		if err != nil {
			return 0, err
		}
		if ok, err := a.r.InstanceOf(t, date); err != nil {
			return 0, err
		} else if ok {
			getTime, err := t.Get("getTime")
			if err != nil {
				return 0, err
			}
			ms, err := getTime.Call(t)
			if err != nil {
				return 0, err
			}
			f, err := ms.ToNumber()
			return f / 1000, err
		}
	}
	return 0, errors.ArgType(a.r, name, []string{"Date", "Time in seconds"}, t)
}

func (a *api) dateCtor() (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	return g.Get("Date")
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
