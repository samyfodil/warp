package crypto

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// The Web Crypto API's WebIDL conversions as node's lib/internal/crypto/webidl.js does them, and
// normalizeAlgorithm (lib/internal/crypto/util.js).

// idlOpts are a conversion's prefix and context, as node's opts.
type idlOpts struct {
	prefix, context string
	noContext       bool // node's context '' (requiredArguments)
	enforceRange    bool
}

// idlError is node's makeException: a TypeError whose code is code (ERR_INVALID_ARG_TYPE by default).
func (w *webCrypto) idlError(msg string, o idlOpts, code string) error {
	prefix := ""
	if o.prefix != "" {
		prefix = o.prefix + ": "
	}
	context := ""
	if !o.noContext {
		c := o.context
		if c == "" {
			c = "Value"
		}
		context = c + " "
	}
	if code == "" {
		code = "ERR_INVALID_ARG_TYPE"
	}
	e, err := w.r.NewError("TypeError", prefix+context+msg)
	if err != nil {
		return err
	}
	if err := e.Set("code", code); err != nil {
		return err
	}
	return w.r.Throw(e)
}

func idlType(v js.Value) string {
	switch {
	case v.IsNull():
		return "Null"
	case v.IsUndefined():
		return "Undefined"
	case v.IsBool():
		return "Boolean"
	case v.IsNumber():
		return "Number"
	case v.IsString():
		return "String"
	case v.IsSymbol():
		return "Symbol"
	case v.IsBigInt():
		return "BigInt"
	}
	return "Object"
}

func (w *webCrypto) domString(v js.Value, o idlOpts) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	if v.IsSymbol() {
		return "", w.idlError("is a Symbol and cannot be converted to a string.", o, "")
	}
	return v.ToString()
}

func (w *webCrypto) toNumber(v js.Value, o idlOpts) (float64, error) {
	switch {
	case v.IsNumber():
		return v.ToNumber()
	case v.IsBigInt():
		return 0, w.idlError("is a BigInt and cannot be converted to a number.", o, "")
	case v.IsSymbol():
		return 0, w.idlError("is a Symbol and cannot be converted to a number.", o, "")
	}
	return v.ToNumber()
}

// integer is createIntegerConversion(bits).
func (w *webCrypto) integer(v js.Value, bits int, o idlOpts) (float64, error) {
	x, err := w.toNumber(v, o)
	if err != nil {
		return 0, err
	}
	upper := math.Pow(2, float64(bits)) - 1
	if o.enforceRange {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, w.idlError("is not a finite number.", o, "")
		}
		x = math.Trunc(x)
		if x < 0 || x > upper {
			return 0, w.idlError("is outside the expected range of 0 to "+strconv.FormatFloat(upper, 'f', -1, 64)+".", o, "ERR_OUT_OF_RANGE")
		}
		return x, nil
	}
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return 0, nil
	}
	x = math.Trunc(x)
	if x >= 0 && x <= upper {
		return x, nil
	}
	return math.Mod(x, upper+1), nil
}

// bufferSource is converters.BufferSource: the bytes of a view or an ArrayBuffer, copied.
func (w *webCrypto) bufferSource(v js.Value, o idlOpts) ([]byte, error) {
	if w.isView(v) {
		if w.isShared(v) {
			return nil, w.idlError("is a view on a SharedArrayBuffer, which is not allowed.", o, "")
		}
		return w.b.bytesOf(v)
	}
	if !w.isArrayBuffer(v) {
		return nil, w.idlError("is not instance of ArrayBuffer, Buffer, TypedArray, or DataView.", o, "")
	}
	return w.b.bytesOf(v)
}

// uint8Array is converters.Uint8Array (BigInteger).
func (w *webCrypto) uint8Array(v js.Value, o idlOpts) ([]byte, error) {
	tag := ""
	if w.isView(v) {
		t, err := w.typedArrayTag.Call(v)
		if err != nil {
			return nil, err
		}
		if t.IsString() {
			tag = t.String()
		}
	}
	if tag != "Uint8Array" {
		return nil, w.idlError("is not an Uint8Array object.", o, "")
	}
	if w.isShared(v) {
		return nil, w.idlError("is a view on a SharedArrayBuffer, which is not allowed.", o, "")
	}
	return w.b.bytesOf(v)
}

func (w *webCrypto) isView(v js.Value) bool {
	r, err := w.isViewFn.Call(js.Value{}, v)
	return err == nil && r.ToBoolean()
}

func (w *webCrypto) isArrayBuffer(v js.Value) bool {
	if !v.IsObject() {
		return false
	}
	r, err := w.isPrototypeOf.Call(w.arrayBufferProto, v)
	return err == nil && r.ToBoolean()
}

func (w *webCrypto) isShared(view js.Value) bool {
	if w.sharedArrayBufferProto.IsUndefined() {
		return false
	}
	buf, err := view.Get("buffer")
	if err != nil || !buf.IsObject() {
		return false
	}
	r, err := w.isPrototypeOf.Call(w.sharedArrayBufferProto, buf)
	return err == nil && r.ToBoolean()
}

// enum is createEnumConverter(name, values).
func (w *webCrypto) enum(v js.Value, name string, values []string, o idlOpts) (string, error) {
	s, err := webidl.String(v)
	if err != nil {
		return "", err
	}
	for _, x := range values {
		if x == s {
			return s, nil
		}
	}
	return "", w.idlError("value '"+s+"' is not a valid enum value of type "+name+".", o, "ERR_INVALID_ARG_VALUE")
}

var (
	keyFormats = []string{"raw", "pkcs8", "spki", "jwk"}
	keyUsages  = []string{"encrypt", "decrypt", "sign", "verify", "deriveKey", "deriveBits", "wrapKey", "unwrapKey"}
)

// sequence is createSequenceConverter(conv).
func (w *webCrypto) sequence(v js.Value, o idlOpts, conv func(js.Value, idlOpts) (string, error)) ([]string, error) {
	if idlType(v) != "Object" {
		return nil, w.idlError("can not be converted to sequence.", o, "")
	}
	iterSym, err := w.r.Symbol("iterator")
	if err != nil {
		return nil, err
	}
	method, err := v.GetKey(iterSym)
	if err != nil {
		return nil, err
	}
	if !method.IsFunction() {
		return nil, w.idlError("can not be converted to sequence.", o, "")
	}
	it, err := method.Call(v)
	if err != nil {
		return nil, err
	}
	var next js.Value
	if !it.IsNullish() {
		if next, err = it.Get("next"); err != nil {
			return nil, err
		}
	}
	out := []string{}
	for {
		if !next.IsFunction() {
			return nil, w.idlError("can not be converted to sequence.", o, "")
		}
		res, err := next.Call(it)
		if err != nil {
			return nil, err
		}
		if res.IsUndefined() {
			return nil, w.idlError("can not be converted to sequence.", o, "")
		}
		done, err := res.Get("done")
		if err != nil {
			return nil, err
		}
		if done.IsBool() && done.ToBoolean() {
			return out, nil
		}
		x, err := res.Get("value")
		if err != nil {
			return nil, err
		}
		eo := o
		eo.context = o.context + "[" + strconv.Itoa(len(out)) + "]"
		s, err := conv(x, eo)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
}

func (w *webCrypto) keyUsageSeq(v js.Value, o idlOpts) ([]string, error) {
	return w.sequence(v, o, func(x js.Value, eo idlOpts) (string, error) { return w.enum(x, "KeyUsage", keyUsages, eo) })
}

// requiredArguments is node's: a TypeError coded ERR_MISSING_ARGS.
func (w *webCrypto) requiredArguments(n, required int, prefix string) error {
	if n >= required {
		return nil
	}
	s := "s"
	if required == 1 {
		s = ""
	}
	return w.idlError(strconv.Itoa(required)+" argument"+s+" required, but only "+strconv.Itoa(n)+" present.",
		idlOpts{prefix: prefix, noContext: true}, "ERR_MISSING_ARGS")
}

// algorithmIdentifier is converters.AlgorithmIdentifier: an object as it is, else a DOMString.
func (w *webCrypto) algorithmIdentifier(v js.Value, o idlOpts) (js.Value, error) {
	if idlType(v) == "Object" {
		return v, nil
	}
	s, err := w.domString(v, o)
	if err != nil {
		return js.Value{}, err
	}
	return w.val(s), nil
}

// cryptoKeyArg is converters.CryptoKey: an object with CryptoKey.prototype on its chain.
func (w *webCrypto) cryptoKeyArg(v js.Value, o idlOpts) (js.Value, error) {
	if v.IsObject() {
		r, err := w.isPrototypeOf.Call(w.cryptoKeyProto, v)
		if err != nil {
			return js.Value{}, err
		}
		if r.ToBoolean() {
			return v, nil
		}
	}
	return js.Value{}, w.idlError("is not of type CryptoKey.", o, "")
}

// ── dictionaries ────────────────────────────────────────────────────────────────────────────────

// member is a dictionary member: its converter, an optional validator (which may throw a
// DOMException) and whether it is required.
type member struct {
	key      string
	conv     func(w *webCrypto, v js.Value, o idlOpts) (any, error)
	validate func(w *webCrypto, v any, dict map[string]any) error
	required bool
}

type dictionary struct {
	name    string
	members []member
	hasReq  bool
}

func newDictionary(name string, members ...[]member) *dictionary {
	d := &dictionary{name: name}
	for _, ms := range members {
		for _, m := range ms {
			d.members = append(d.members, m)
			d.hasReq = d.hasReq || m.required
		}
	}
	sort.SliceStable(d.members, func(i, j int) bool { return d.members[i].key < d.members[j].key })
	return d
}

// defineConverters puts on w.converters each dictionary's converter, as webidl.converters has them:
// the function that a conversion's frame is the call of.
func (w *webCrypto) defineConverters() error {
	var err error
	if w.converters, err = w.r.NewObject(); err != nil {
		return err
	}
	all := []*dictionary{otherPrimesInfo}
	for _, d := range dictionaries {
		all = append(all, d)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].name < all[j].name })
	w.converterFns = make(map[string]js.Value, len(all))
	for _, d := range all {
		f, err := w.r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
			o, err := w.idlOptsOf(c.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			raw := map[string]js.Value{}
			members, err := w.convertRaw(d, c.Argument(0), o, raw)
			if err != nil {
				return js.Value{}, err
			}
			return w.dictObject(d, members, raw)
		})
		if err != nil {
			return err
		}
		if err := w.converters.Set(d.name, f); err != nil {
			return err
		}
		w.converterFns[d.name] = f
	}
	return nil
}

// idlOptsOf is a converter's opts as makeException reads them: a prefix when truthy, and a context,
// "" for none, "Value" when it has none.
func (w *webCrypto) idlOptsOf(opts js.Value) (idlOpts, error) {
	var o idlOpts
	if opts.IsNullish() {
		return o, nil
	}
	prefix, err := opts.Get("prefix")
	if err != nil {
		return o, err
	}
	if prefix.ToBoolean() {
		if o.prefix, err = prefix.ToString(); err != nil {
			return o, err
		}
	}
	context, err := opts.Get("context")
	if err != nil {
		return o, err
	}
	switch {
	case context.EqualsString(""):
		o.noContext = true
	case !context.IsNullish():
		if o.context, err = context.ToString(); err != nil {
			return o, err
		}
	}
	return o, nil
}

// dictObject is the dictionary d converts to, its members present in d's order: the members
// converted, those whose conversion is the value itself (a BufferSource, a CryptoKey) as given.
func (w *webCrypto) dictObject(d *dictionary, members map[string]any, raw map[string]js.Value) (js.Value, error) {
	o, err := w.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range d.members {
		v, ok := raw[m.key]
		if !ok {
			continue
		}
		var x any = v
		switch c := members[m.key].(type) {
		case string, float64, bool, []string:
			x = c
		case []map[string]any:
			items := make([]js.Value, len(c))
			for i, item := range c {
				itemRaw := map[string]js.Value{}
				for k, s := range item {
					itemRaw[k] = w.val(s)
				}
				if items[i], err = w.dictObject(otherPrimesInfo, item, itemRaw); err != nil {
					return js.Value{}, err
				}
			}
			if x, err = w.r.NewArray(items...); err != nil {
				return js.Value{}, err
			}
		}
		if err := o.Set(m.key, x); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// convert is createDictionaryConverter's converter: the members present, converted, by key.
func (w *webCrypto) convert(d *dictionary, v js.Value, o idlOpts) (map[string]any, error) {
	return w.convertRaw(d, v, o, nil)
}

// convertRaw is convert, which records in raw each member's value as v has it.
func (w *webCrypto) convertRaw(d *dictionary, v js.Value, o idlOpts, raw map[string]js.Value) (map[string]any, error) {
	out := map[string]any{}
	err := w.wf.Method("", 274, 19, w.converters, w.converterFns[d.name], func() error {
		t := idlType(v)
		if t != "Undefined" && t != "Null" && t != "Object" {
			w.wf.At("", 281, 15)
			return w.idlError("can not be converted to a dictionary", o, "")
		}
		if v.IsNullish() && !d.hasReq {
			return nil
		}
		for _, m := range d.members {
			var x js.Value
			if !v.IsNullish() {
				w.wf.At("", 300, 25)
				var err error
				if x, err = v.Get(m.key); err != nil {
					return err
				}
			}
			if x.IsUndefined() {
				if m.required {
					w.wf.At("", 316, 15)
					return w.idlError("can not be converted to '"+d.name+"' because '"+m.key+"' is required in '"+d.name+"'.", o, "ERR_MISSING_OPTION")
				}
				continue
			}
			ctx := "'" + m.key + "' of '" + d.name + "'"
			if o.context != "" {
				ctx += " (" + o.context + ")"
			}
			mo := o
			mo.context, mo.noContext = ctx, false
			w.wf.At("", 308, 32)
			val, err := m.conv(w, x, mo)
			if err != nil {
				return err
			}
			if m.validate != nil {
				w.wf.At("", 313, 20)
				if err := m.validate(w, val, out); err != nil {
					return err
				}
			}
			out[m.key] = val
			if raw != nil {
				raw[m.key] = x
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func convDOMString(w *webCrypto, v js.Value, o idlOpts) (any, error) { return w.domString(v, o) }
func convBufferSource(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	return w.bufferSource(v, o)
}

// bigInteger is a converted BigInteger: its bytes, and the Uint8Array itself (a generated RSA
// key's algorithm keeps it).
type bigInteger struct {
	bytes []byte
	value js.Value
}

func convBigInteger(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	b, err := w.uint8Array(v, o)
	if err != nil {
		return nil, err
	}
	return bigInteger{b, v}, nil
}
func convAlgorithmIdentifier(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	return w.algorithmIdentifier(v, o)
}
func convBool(w *webCrypto, v js.Value, o idlOpts) (any, error) { return v.ToBoolean(), nil }
func convCryptoKey(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	return w.cryptoKeyArg(v, o)
}

func convUnsigned(bits int) func(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	return func(w *webCrypto, v js.Value, o idlOpts) (any, error) {
		o.enforceRange = true
		return w.integer(v, bits, o)
	}
}

func convDOMStringSeq(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	return w.sequence(v, o, w.domString)
}

// validatorError is a validator's DOMException: thrown in the arrow validator at line (whose call,
// or throw, is at col), and in the function it calls, fn at fnLine:fnCol, when fn is not "".
func (w *webCrypto) validatorError(line, col int, fn string, fnLine, fnCol int, msg, name string) error {
	return w.wf.In("validator", line, col, func() error {
		if fn == "" {
			return w.domException(msg, name, js.Value{})
		}
		return w.wf.In(fn, fnLine, fnCol, func() error { return w.domException(msg, name, js.Value{}) })
	})
}

// validateByteLength is the validator (at line) calling validateByteLength(V, name, target).
func validateByteLength(name string, target, line int) func(w *webCrypto, v any, _ map[string]any) error {
	return func(w *webCrypto, v any, _ map[string]any) error {
		if len(v.([]byte)) != target {
			return w.validatorError(line, 31, "validateByteLength", 102, 11,
				name+" must contain exactly "+strconv.Itoa(target)+" bytes", "OperationError")
		}
		return nil
	}
}

// validateAESLength is AESLengthValidator.
func validateAESLength(w *webCrypto, v any, _ map[string]any) error {
	if l := v.(float64); l != 128 && l != 192 && l != 256 {
		return w.wf.In("AESLengthValidator", 110, 11, func() error {
			return w.domException("AES key length must be 128, 192, or 256 bits", "OperationError", js.Value{})
		})
	}
	return nil
}

// validateNamedCurve is namedCurveValidator.
func validateNamedCurve(w *webCrypto, v any, _ map[string]any) error {
	if _, ok := namedCurveAliases[v.(string)]; !ok {
		return w.wf.In("namedCurveValidator", 117, 11, func() error {
			return w.domException("Unrecognized namedCurve", "NotSupportedError", js.Value{})
		})
	}
	return nil
}

// validateHmacLength is the validator (at line) calling validateHmacKeyAlgorithm(V).
func validateHmacLength(line int) func(w *webCrypto, v any, _ map[string]any) error {
	return func(w *webCrypto, v any, _ map[string]any) error {
		l := v.(float64)
		if l == 0 {
			return w.validatorError(line, 31, "validateHmacKeyAlgorithm", 472, 11, "Zero-length key is not supported", "DataError")
		}
		if math.Mod(l, 8) != 0 {
			return w.validatorError(line, 31, "validateHmacKeyAlgorithm", 476, 11, "Unsupported algorithm.length", "NotSupportedError")
		}
		return nil
	}
}

// validateMaxBuffer is the validator (at line) calling internal/crypto/util's
// validateMaxBufferLength(V, name).
func validateMaxBuffer(name string, line int) func(w *webCrypto, v any, _ map[string]any) error {
	return func(w *webCrypto, v any, _ map[string]any) error {
		if len(v.([]byte)) <= kMaxBufferLength {
			return nil
		}
		return w.wf.In("validator", line, 31, func() error { return w.validateMaxBufferLength(v.([]byte), name) })
	}
}

// validateInline is a validator (at line) that throws msg itself, at col 17.
func validateInline(line int, bad func(v any) bool, msg func(v any) string, name string) func(w *webCrypto, v any, _ map[string]any) error {
	return func(w *webCrypto, v any, _ map[string]any) error {
		if bad(v) {
			return w.validatorError(line, 17, "", 0, 0, msg(v), name)
		}
		return nil
	}
}

func fixed(msg string) func(any) string { return func(any) string { return msg } }

// kMaxBufferLength is the largest input node's Web Crypto takes: what fits in a uint32 less one.
const kMaxBufferLength = 1<<31 - 1

// validateMaxBufferLength is internal/crypto/util's validateMaxBufferLength(data, name).
func (w *webCrypto) validateMaxBufferLength(b []byte, name string) error {
	if len(b) <= kMaxBufferLength {
		return nil
	}
	u, err := utilOf(w.r)
	if err != nil {
		return err
	}
	return u.f.In("validateMaxBufferLength", 309, 11, func() error {
		return w.domException(name+" must be less than "+strconv.Itoa(kMaxBufferLength+1)+" bits", "OperationError", js.Value{})
	})
}

// namedCurveAliases are the curves node's Web Crypto takes, by their OpenSSL names.
var namedCurveAliases = map[string]string{"P-256": "prime256v1", "P-384": "secp384r1", "P-521": "secp521r1"}

var (
	dictAlgorithm = []member{{key: "name", conv: convDOMString, required: true}}
	dictHash      = []member{{key: "hash", conv: convAlgorithmIdentifier, required: true}}

	dictRsaKeyGen = []member{
		{key: "modulusLength", conv: convUnsigned(32), required: true},
		{key: "publicExponent", conv: convBigInteger, required: true},
	}

	dictionaries = map[string]*dictionary{
		"Algorithm":             newDictionary("Algorithm", dictAlgorithm),
		"RsaHashedKeyGenParams": newDictionary("RsaHashedKeyGenParams", dictAlgorithm, dictRsaKeyGen, dictHash),
		"RsaHashedImportParams": newDictionary("RsaHashedImportParams", dictAlgorithm, dictHash),
		"EcKeyImportParams": newDictionary("EcKeyImportParams", dictAlgorithm, []member{
			{key: "namedCurve", conv: convDOMString, validate: validateNamedCurve, required: true}}),
		"EcKeyGenParams": newDictionary("EcKeyGenParams", dictAlgorithm, []member{
			{key: "namedCurve", conv: convDOMString, validate: validateNamedCurve, required: true}}),
		"AesKeyGenParams": newDictionary("AesKeyGenParams", dictAlgorithm, []member{
			{key: "length", conv: convUnsigned(16), validate: validateAESLength, required: true}}),
		"HmacKeyGenParams": newDictionary("HmacKeyGenParams", dictAlgorithm, dictHash, []member{
			{key: "length", conv: convUnsigned(32), validate: validateHmacLength(466)}}),
		"RsaPssParams": newDictionary("RsaPssParams", dictAlgorithm, []member{
			{key: "saltLength", conv: convUnsigned(32), required: true}}),
		"RsaOaepParams": newDictionary("RsaOaepParams", dictAlgorithm, []member{
			{key: "label", conv: convBufferSource}}),
		"EcdsaParams": newDictionary("EcdsaParams", dictAlgorithm, dictHash),
		"HmacImportParams": newDictionary("HmacImportParams", dictAlgorithm, dictHash, []member{
			{key: "length", conv: convUnsigned(32), validate: validateHmacLength(521)}}),
		"HkdfParams": newDictionary("HkdfParams", dictAlgorithm, dictHash, []member{
			{key: "salt", conv: convBufferSource, required: true},
			{key: "info", conv: convBufferSource, required: true}}),
		"Pbkdf2Params": newDictionary("Pbkdf2Params", dictAlgorithm, dictHash, []member{
			{key: "iterations", conv: convUnsigned(32), required: true, validate: validateInline(601,
				func(v any) bool { return v.(float64) == 0 }, fixed("iterations cannot be zero"), "OperationError")},
			{key: "salt", conv: convBufferSource, required: true}}),
		"AesDerivedKeyParams": newDictionary("AesDerivedKeyParams", dictAlgorithm, []member{
			{key: "length", conv: convUnsigned(16), validate: validateAESLength, required: true}}),
		"AesCbcParams": newDictionary("AesCbcParams", dictAlgorithm, []member{
			{key: "iv", conv: convBufferSource, validate: validateByteLength("algorithm.iv", 16, 630), required: true}}),
		"AesGcmParams": newDictionary("AesGcmParams", dictAlgorithm, []member{
			{key: "iv", conv: convBufferSource, validate: validateMaxBuffer("algorithm.iv", 641), required: true},
			{key: "tagLength", conv: convUnsigned(8), validate: validateInline(650, func(v any) bool {
				switch v.(float64) {
				case 32, 64, 96, 104, 112, 120, 128:
					return false
				}
				return true
			}, func(v any) string {
				return strconv.FormatFloat(v.(float64), 'f', -1, 64) + " is not a valid AES-GCM tag length"
			}, "OperationError")},
			{key: "additionalData", conv: convBufferSource, validate: validateMaxBuffer("algorithm.additionalData", 659)}}),
		"AesCtrParams": newDictionary("AesCtrParams", dictAlgorithm, []member{
			{key: "counter", conv: convBufferSource, validate: validateByteLength("algorithm.counter", 16, 669), required: true},
			{key: "length", conv: convUnsigned(8), required: true, validate: validateInline(678, func(v any) bool {
				l := v.(float64)
				return l == 0 || l > 128
			}, fixed("AES-CTR algorithm.length must be between 1 and 128"), "OperationError")}}),
		"EcdhKeyDeriveParams": newDictionary("EcdhKeyDeriveParams", dictAlgorithm, []member{
			{key: "public", conv: convCryptoKey, required: true, validate: validateEcdhPublic}}),
		"Ed448Params": newDictionary("Ed448Params", dictAlgorithm, []member{
			{key: "context", conv: convBufferSource, validate: validateInline(717,
				func(v any) bool { return len(v.([]byte)) != 0 }, fixed("Non zero-length context is not supported."), "NotSupportedError")}}),
		"JsonWebKey": newDictionary("JsonWebKey", []member{
			{key: "kty", conv: convDOMString}, {key: "use", conv: convDOMString},
			{key: "key_ops", conv: convDOMStringSeq}, {key: "alg", conv: convDOMString},
			{key: "ext", conv: convBool}, {key: "crv", conv: convDOMString},
			{key: "x", conv: convDOMString}, {key: "y", conv: convDOMString},
			{key: "d", conv: convDOMString}, {key: "n", conv: convDOMString},
			{key: "e", conv: convDOMString}, {key: "p", conv: convDOMString},
			{key: "q", conv: convDOMString}, {key: "dp", conv: convDOMString},
			{key: "dq", conv: convDOMString}, {key: "qi", conv: convDOMString},
			{key: "oth", conv: convOtherPrimes}, {key: "k", conv: convDOMString}}),
	}
	otherPrimesInfo = newDictionary("RsaOtherPrimesInfo", []member{
		{key: "r", conv: convDOMString}, {key: "d", conv: convDOMString}, {key: "t", conv: convDOMString}})
)

func convOtherPrimes(w *webCrypto, v js.Value, o idlOpts) (any, error) {
	var out []map[string]any
	_, err := w.sequence(v, o, func(x js.Value, eo idlOpts) (string, error) {
		m, err := w.convert(otherPrimesInfo, x, eo)
		out = append(out, m)
		return "", err
	})
	return out, err
}

func validateEcdhPublic(w *webCrypto, v any, dict map[string]any) error {
	k := v.(js.Value)
	ck, err := w.keyOf(k)
	if err != nil {
		return err
	}
	if ck.typ != "public" {
		return w.validatorError(697, 17, "", 0, 0, "algorithm.public must be a public key", "InvalidAccessError")
	}
	name, _ := dict["name"].(string)
	if strings.ToUpper(ck.alg.name) != strings.ToUpper(name) {
		return w.validatorError(701, 17, "", 0, 0, "algorithm.public must be an "+strings.ToUpper(name)+" key", "InvalidAccessError")
	}
	return nil
}

// ── normalizeAlgorithm ──────────────────────────────────────────────────────────────────────────

// algorithm is a normalized algorithm: its name and the members its dictionary gives.
type algorithm struct {
	name    string
	members map[string]any
	hash    *algorithm // a normalized HashAlgorithmIdentifier member
	dict    *dictionary
	raw     map[string]js.Value // the members as the algorithm given has them
}

func (a *algorithm) num(key string) (float64, bool) {
	v, ok := a.members[key].(float64)
	return v, ok
}

func (a *algorithm) bytes(key string) ([]byte, bool) {
	v, ok := a.members[key].([]byte)
	return v, ok
}

// supportedAlgorithms is node's kSupportedAlgorithms: each operation's algorithms, in node's order,
// and the dictionary of each ("" for none).
var supportedAlgorithms = map[string][][2]string{
	"digest": {{"SHA-1", ""}, {"SHA-256", ""}, {"SHA-384", ""}, {"SHA-512", ""}},
	"generateKey": {{"RSASSA-PKCS1-v1_5", "RsaHashedKeyGenParams"}, {"RSA-PSS", "RsaHashedKeyGenParams"},
		{"RSA-OAEP", "RsaHashedKeyGenParams"}, {"ECDSA", "EcKeyGenParams"}, {"ECDH", "EcKeyGenParams"},
		{"AES-CTR", "AesKeyGenParams"}, {"AES-CBC", "AesKeyGenParams"}, {"AES-GCM", "AesKeyGenParams"},
		{"AES-KW", "AesKeyGenParams"}, {"HMAC", "HmacKeyGenParams"}, {"Ed25519", ""}, {"X25519", ""},
		{"X448", ""}, {"Ed448", ""}},
	"sign": {{"RSASSA-PKCS1-v1_5", ""}, {"RSA-PSS", "RsaPssParams"}, {"ECDSA", "EcdsaParams"}, {"HMAC", ""},
		{"Ed25519", ""}, {"Ed448", "Ed448Params"}},
	"verify": {{"RSASSA-PKCS1-v1_5", ""}, {"RSA-PSS", "RsaPssParams"}, {"ECDSA", "EcdsaParams"}, {"HMAC", ""},
		{"Ed25519", ""}, {"Ed448", "Ed448Params"}},
	"importKey": {{"RSASSA-PKCS1-v1_5", "RsaHashedImportParams"}, {"RSA-PSS", "RsaHashedImportParams"},
		{"RSA-OAEP", "RsaHashedImportParams"}, {"ECDSA", "EcKeyImportParams"}, {"ECDH", "EcKeyImportParams"},
		{"HMAC", "HmacImportParams"}, {"HKDF", ""}, {"PBKDF2", ""}, {"AES-CTR", ""}, {"AES-CBC", ""},
		{"AES-GCM", ""}, {"AES-KW", ""}, {"Ed25519", ""}, {"X25519", ""}, {"X448", ""}, {"Ed448", ""}},
	"deriveBits": {{"HKDF", "HkdfParams"}, {"PBKDF2", "Pbkdf2Params"}, {"ECDH", "EcdhKeyDeriveParams"},
		{"X25519", "EcdhKeyDeriveParams"}, {"X448", "EcdhKeyDeriveParams"}},
	"encrypt": {{"RSA-OAEP", "RsaOaepParams"}, {"AES-CBC", "AesCbcParams"}, {"AES-GCM", "AesGcmParams"},
		{"AES-CTR", "AesCtrParams"}},
	"decrypt": {{"RSA-OAEP", "RsaOaepParams"}, {"AES-CBC", "AesCbcParams"}, {"AES-GCM", "AesGcmParams"},
		{"AES-CTR", "AesCtrParams"}},
	"get key length": {{"AES-CBC", "AesDerivedKeyParams"}, {"AES-CTR", "AesDerivedKeyParams"},
		{"AES-GCM", "AesDerivedKeyParams"}, {"AES-KW", "AesDerivedKeyParams"}, {"HMAC", "HmacImportParams"},
		{"HKDF", ""}, {"PBKDF2", ""}},
	"wrapKey":   {{"AES-KW", ""}},
	"unwrapKey": {{"AES-KW", ""}},
}

// experimentalAlgorithms emit node's ExperimentalWarning when an operation names them.
var experimentalAlgorithms = map[string]bool{"X448": true, "Ed448": true}

// simpleAlgorithmDictionaries are the members normalization copies (BufferSource) or normalizes as
// a hash (HashAlgorithmIdentifier), by dictionary.
var simpleAlgorithmDictionaries = map[string][][2]string{
	"AesGcmParams":          {{"iv", "BufferSource"}, {"additionalData", "BufferSource"}},
	"RsaHashedKeyGenParams": {{"hash", "HashAlgorithmIdentifier"}},
	"HmacKeyGenParams":      {{"hash", "HashAlgorithmIdentifier"}},
	"EcdsaParams":           {{"hash", "HashAlgorithmIdentifier"}},
	"HmacImportParams":      {{"hash", "HashAlgorithmIdentifier"}},
	"HkdfParams":            {{"hash", "HashAlgorithmIdentifier"}, {"salt", "BufferSource"}, {"info", "BufferSource"}},
	"Ed448Params":           {{"context", "BufferSource"}},
	"Pbkdf2Params":          {{"hash", "HashAlgorithmIdentifier"}, {"salt", "BufferSource"}},
	"RsaOaepParams":         {{"label", "BufferSource"}},
	"RsaHashedImportParams": {{"hash", "HashAlgorithmIdentifier"}},
}

const normalizePrefix = "Failed to normalize algorithm"

// normalize is node's normalizeAlgorithm(algorithm, op).
func (w *webCrypto) normalize(v js.Value, op string) (*algorithm, error) {
	return w.normalizeOn(js.Value{}, v, op)
}

// normalizeOn is normalizeAlgorithm(algorithm, op) called on this.
func (w *webCrypto) normalizeOn(this, v js.Value, op string) (*algorithm, error) {
	u, err := utilOf(w.r)
	if err != nil {
		return nil, err
	}
	var a *algorithm
	err = u.f.Method("normalizeAlgorithm", 321, 7, this, js.Value{}, func() error {
		if v.IsString() {
			o, err := w.object("name", v)
			if err != nil {
				return err
			}
			u.f.At("normalizeAlgorithm", 322, 12)
			a, err = w.normalize(o, op)
			return err
		}
		o := idlOpts{prefix: normalizePrefix, context: "passed algorithm"}
		u.f.At("normalizeAlgorithm", 329, 40)
		initial, err := w.convert(dictionaries["Algorithm"], v, o)
		if err != nil {
			return err
		}
		name := initial["name"].(string)
		desired, found := "", false
		for _, a := range supportedAlgorithms[op] {
			if strings.ToUpper(a[0]) == strings.ToUpper(name) {
				name, desired, found = a[0], a[1], true
				if experimentalAlgorithms[a[0]] {
					if err := warning.Experimental(w.r, "The "+a[0]+" Web Crypto API algorithm"); err != nil {
						return err
					}
				}
			}
		}
		if !found {
			u.f.At("normalizeAlgorithm", 350, 11)
			return w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
		}
		if desired == "" {
			a = &algorithm{name: name, members: map[string]any{}}
			return nil
		}
		raw := map[string]js.Value{}
		u.f.At("normalizeAlgorithm", 357, 61)
		members, err := w.convertRaw(dictionaries[desired], v, o, raw)
		if err != nil {
			return err
		}
		a = &algorithm{name: name, members: members, dict: dictionaries[desired], raw: raw}
		for _, m := range simpleAlgorithmDictionaries[desired] {
			if m[1] != "HashAlgorithmIdentifier" {
				continue
			}
			hv, _ := members[m[0]].(js.Value)
			u.f.At("normalizeAlgorithm", 385, 37)
			if a.hash, err = w.normalize(hv, "digest"); err != nil {
				return err
			}
		}
		return nil
	})
	return a, err
}

// object is a as normalizeAlgorithm returns it: the members its dictionary converts, a
// BufferSource that normalization copies as a Uint8Array copy, a hash normalized.
func (w *webCrypto) algorithmObject(a *algorithm) (js.Value, error) {
	if a.dict == nil {
		return w.object("name", a.name)
	}
	o, err := w.dictObject(a.dict, a.members, a.raw)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("name", a.name); err != nil {
		return js.Value{}, err
	}
	for _, m := range simpleAlgorithmDictionaries[a.dict.name] {
		var v js.Value
		switch b, isBytes := a.members[m[0]].([]byte); {
		case m[1] == "HashAlgorithmIdentifier":
			v, err = w.algorithmObject(a.hash)
		case isBytes:
			v, err = w.uint8ArrayOf(b)
		default:
			continue
		}
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(m[0], v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// normalizeJS is internal/crypto/util's normalizeAlgorithm(algorithm, op), called on this.
func (w *webCrypto) normalizeJS(alg, op, this js.Value) (js.Value, error) {
	opName, err := op.ToString()
	if err != nil {
		return js.Value{}, err
	}
	a, err := w.normalizeOn(this, alg, opName)
	if err != nil {
		return js.Value{}, err
	}
	return w.algorithmObject(a)
}
