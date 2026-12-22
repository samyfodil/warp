package crypto

import (
	"io"
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// ── KeyObject (lib/internal/crypto/keys.js) ─────────────────────────────────────────────────────

// class is an ES class name extending parent (none when parent is the zero Value): new only.
func (a *api) class(name string, length int, parent js.Value, construct func(js.FunctionCall) error) (js.Value, js.Value, error) {
	ctor, err := goutil.Class(a.r, name, length, a.r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, construct(c)
	})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if parent.IsObject() {
		if err := goutil.Extends(ctor, parent); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return ctor.Keep(), proto.Keep(), nil
}

// classMethod defines a class method: non-enumerable.
func (a *api) classMethod(o js.Value, name string, length int, fn js.Func) error {
	f, err := a.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, false, true)
}

func (a *api) getter(o js.Value, name string, fn js.Func) error {
	f, err := a.r.NewScopedMethod("get "+name, 0, fn)
	if err != nil {
		return err
	}
	return o.DefineAccessorProperty(name, f, js.Value{}, false, true)
}

func (a *api) initKeyObject(this, typ, handle js.Value) error {
	if !typ.IsString() || (!typ.EqualsString("secret") && !typ.EqualsString("public") && !typ.EqualsString("private")) {
		return errors.ArgValue(a.r, "type", typ, "is invalid")
	}
	if !handle.IsObject() || handle.IsFunction() {
		return errors.ArgType(a.r, "handle", []string{"object"}, handle)
	}
	if d, ok := a.r.HostData(handle); ok {
		if k, ok := d.(*keyData); ok {
			if err := a.r.SetHostData(this, nativeKeyObject{k}); err != nil {
				return err
			}
		}
	}
	if err := this.SetKey(a.kKeyType, typ); err != nil {
		return err
	}
	return this.DefineDataProperty(a.kHandle, handle, false, false, false)
}

// nativeKeyObject is a KeyObject's Go data, as node's KeyObject is a NativeKeyObject over its key.
type nativeKeyObject struct{ k *keyData }

// Clone is NativeKeyObject's KeyObjectTransferData: the crypto module's KeyObject of the same type
// over the same key.
func (n nativeKeyObject) Clone(r *js.Runtime) (js.Value, error) {
	b, err := moduleBinding(r)
	if err != nil {
		return js.Value{}, err
	}
	return b.keyObject(n.k)
}

func (a *api) keyType(key js.Value) (js.Value, error) { return key.Get("type") }

func (a *api) installKeyObjects() error {
	r := a.r
	var err error
	var proto js.Value
	if a.keyObject, proto, err = a.class("KeyObject", 2, js.Value{}, func(c js.FunctionCall) error {
		return a.initKeyObject(c.This, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	if err := a.getter(proto, "type", func(c js.FunctionCall) (js.Value, error) { return c.This.GetKey(a.kKeyType) }); err != nil {
		return err
	}
	if err := a.classMethod(a.keyObject, "from", 1, func(c js.FunctionCall) (js.Value, error) {
		key := c.Argument(0)
		ok, err := a.call("isCryptoKey", key)
		if err != nil {
			return js.Value{}, err
		}
		if !ok.ToBoolean() {
			return js.Value{}, errors.ArgType(a.r, "key", []string{"CryptoKey"}, key)
		}
		return a.call("cryptoKeyKeyObject", key)
	}); err != nil {
		return err
	}
	if err := a.classMethod(proto, "equals", 1, func(c js.FunctionCall) (js.Value, error) {
		other := c.Argument(0)
		if ok, err := a.isKeyObject(other); err != nil {
			return js.Value{}, err
		} else if !ok {
			return js.Value{}, errors.ArgType(a.r, "otherKeyObject", []string{"KeyObject"}, other)
		}
		t1, err := a.keyType(other)
		if err != nil {
			return js.Value{}, err
		}
		t2, err := a.keyType(c.This)
		if err != nil {
			return js.Value{}, err
		}
		if !t1.StrictEquals(t2) {
			return a.val(false), nil
		}
		h1, err := c.This.GetKey(a.kHandle)
		if err != nil {
			return js.Value{}, err
		}
		h2, err := other.GetKey(a.kHandle)
		if err != nil {
			return js.Value{}, err
		}
		return a.call("keyEquals", h1, h2)
	}); err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := proto.DefineDataProperty(tag, a.val("KeyObject"), false, false, true); err != nil {
		return err
	}

	toCryptoKey := func(c js.FunctionCall) (js.Value, error) {
		return a.call("toCryptoKey", c.This, c.Argument(0), c.Argument(1), c.Argument(2))
	}
	handleCall := func(name string) js.Func {
		return func(c js.FunctionCall) (js.Value, error) {
			h, err := c.This.GetKey(a.kHandle)
			if err != nil {
				return js.Value{}, err
			}
			return a.call(name, h)
		}
	}

	if a.secretKey, proto, err = a.class("SecretKeyObject", 1, a.keyObject, func(c js.FunctionCall) error {
		return a.initKeyObject(c.This, a.val("secret"), c.Argument(0))
	}); err != nil {
		return err
	}
	if err := a.getter(proto, "symmetricKeySize", handleCall("keySymmetricSize")); err != nil {
		return err
	}
	if err := a.classMethod(proto, "export", 1, a.exportSecret); err != nil {
		return err
	}
	if err := a.classMethod(proto, "toCryptoKey", 3, toCryptoKey); err != nil {
		return err
	}

	if a.asymmetricKey, proto, err = a.class("AsymmetricKeyObject", 2, a.keyObject, func(c js.FunctionCall) error {
		return a.initKeyObject(c.This, c.Argument(0), c.Argument(1))
	}); err != nil {
		return err
	}
	if err := a.getter(proto, "asymmetricKeyType", handleCall("keyAsymmetricType")); err != nil {
		return err
	}
	if err := a.classMethod(proto, "toCryptoKey", 3, toCryptoKey); err != nil {
		return err
	}
	if err := a.getter(proto, "asymmetricKeyDetails", func(c js.FunctionCall) (js.Value, error) {
		t, err := c.This.Get("asymmetricKeyType")
		if err != nil {
			return js.Value{}, err
		}
		if t.IsString() && (t.EqualsString("rsa") || t.EqualsString("rsa-pss") || t.EqualsString("dsa") || t.EqualsString("ec")) {
			return handleCall("keyDetails")(c)
		}
		return r.NewObject()
	}); err != nil {
		return err
	}

	if a.publicKey, proto, err = a.class("PublicKeyObject", 1, a.asymmetricKey, func(c js.FunctionCall) error {
		return a.initKeyObject(c.This, a.val("public"), c.Argument(0))
	}); err != nil {
		return err
	}
	if err := a.classMethod(proto, "export", 1, a.exportAsymmetric(true)); err != nil {
		return err
	}
	if a.privateKey, proto, err = a.class("PrivateKeyObject", 1, a.asymmetricKey, func(c js.FunctionCall) error {
		return a.initKeyObject(c.This, a.val("private"), c.Argument(0))
	}); err != nil {
		return err
	}
	return a.classMethod(proto, "export", 1, a.exportAsymmetric(false))
}

func (a *api) exportSecret(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	h, err := c.This.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
		format, err := options.Get("format")
		if err != nil {
			return js.Value{}, err
		}
		if err := a.validateOneOf(format, "options.format", js.Value{}, a.val("buffer"), a.val("jwk")); err != nil {
			return js.Value{}, err
		}
		if format.EqualsString("jwk") {
			return a.call("keyExportJwk", h)
		}
	}
	return a.call("keySecretBytes", h)
}

func (a *api) exportAsymmetric(public bool) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		options := c.Argument(0)
		h, err := c.This.GetKey(a.kHandle)
		if err != nil {
			return js.Value{}, err
		}
		if options.ToBoolean() {
			format, err := options.Get("format")
			if err != nil {
				return js.Value{}, err
			}
			if format.EqualsString("jwk") {
				if !public {
					pass, err := options.Get("passphrase")
					if err != nil {
						return js.Value{}, err
					}
					if !pass.IsUndefined() {
						return js.Value{}, a.incompatibleKeyOptions("jwk", "does not support encryption")
					}
				}
				return a.call("keyExportJwk", h)
			}
		}
		kt, err := c.This.Get("asymmetricKeyType")
		if err != nil {
			return js.Value{}, err
		}
		isPublic := a.val(public)
		enc, err := a.parseKeyEncoding(options, kt, isPublic, "")
		if err != nil {
			return js.Value{}, err
		}
		return a.call("keyExport", h, enc.format, enc.typ, enc.cipher, enc.passphrase)
	}
}

// isKeyObject is keys.js's isKeyObject: v not nullish, with a key type under kKeyType.
func (a *api) isKeyObject(v js.Value) (bool, error) {
	if v.IsNullish() {
		return false, nil
	}
	t, err := v.GetKey(a.kKeyType)
	return !t.IsUndefined(), err
}

// isCryptoKey is keys.js's isCryptoKey: v not nullish, with a KeyObject under kKeyObject.
func (a *api) isCryptoKey(v js.Value) (bool, error) {
	if v.IsNullish() {
		return false, nil
	}
	k, err := v.GetKey(a.kKeyObject)
	return !k.IsUndefined(), err
}

func option(name, objName string) string {
	if objName == "" {
		return "options." + name
	}
	return "options." + objName + "." + name
}

func (a *api) parseKeyFormat(format js.Value, def js.Value, optionName string) (js.Value, error) {
	if format.IsUndefined() && !def.IsUndefined() {
		return def, nil
	}
	if format.IsString() {
		switch format.String() {
		case "pem", "der", "jwk":
			return format, nil
		}
	}
	return js.Value{}, a.kf.In("parseKeyFormat", 359, 9, func() error {
		return errors.ArgValue(a.r, optionName, format, "is invalid")
	})
}

// parseKeyType is node's: isPublic is true, false or undefined (either).
func (a *api) parseKeyType(typ js.Value, required bool, keyType, isPublic js.Value, optionName string) (js.Value, error) {
	if typ.IsUndefined() && !required {
		return js.Value{}, nil
	}
	pub := isPublic.IsBool() && isPublic.ToBoolean()
	priv := isPublic.IsBool() && !isPublic.ToBoolean()
	incompatible := func(line int, what string) error {
		return a.kf.In("parseKeyType", line, 13, func() error {
			return a.incompatibleKeyOptions(typ.String(), "can only be used for "+what+" keys")
		})
	}
	if typ.IsString() {
		switch typ.String() {
		case "pkcs1":
			if !keyType.IsUndefined() && !keyType.EqualsString("rsa") {
				return js.Value{}, incompatible(367, "RSA")
			}
			return typ, nil
		case "spki":
			if !priv {
				return typ, nil
			}
		case "pkcs8":
			if !pub {
				return typ, nil
			}
		case "sec1":
			if !pub {
				if !keyType.IsUndefined() && !keyType.EqualsString("ec") {
					return js.Value{}, incompatible(377, "EC")
				}
				return typ, nil
			}
		}
	}
	return js.Value{}, a.kf.In("parseKeyType", 383, 9, func() error {
		return errors.ArgValue(a.r, optionName, typ, "is invalid")
	})
}

type keyEncoding struct {
	format, typ, cipher, passphrase, encoding js.Value
}

func (k keyEncoding) keep() keyEncoding {
	return keyEncoding{k.format.Keep(), k.typ.Keep(), k.cipher.Keep(), k.passphrase.Keep(), k.encoding.Keep()}
}

// parseKeyEncoding is node's parseKeyEncoding / parseKeyFormatAndType: keyType undefined for an
// input key (its format defaults to PEM), the key's type for an output one.
func (a *api) parseKeyEncoding(enc, keyType, isPublic js.Value, objName string) (keyEncoding, error) {
	return a.parseKeyEncodingOn(js.Value{}, enc, keyType, isPublic, objName)
}

// parseKeyEncodingOn is parseKeyEncoding called on this: its frame is a method call's when this is
// an object.
func (a *api) parseKeyEncodingOn(this, enc, keyType, isPublic js.Value, objName string) (keyEncoding, error) {
	var ke keyEncoding
	err := a.kf.Method("parseKeyEncoding", 417, 3, this, js.Value{}, func() error {
		if err := errors.ValidateObject(a.r, enc, "options", 0); err != nil {
			return err
		}
		isInput := keyType.IsUndefined()
		a.kf.At("parseKeyEncoding", 424, 7)
		if err := a.kf.In("parseKeyFormatAndType", 392, 19, func() error {
			format, err := enc.Get("format")
			if err != nil {
				return err
			}
			typ, err := enc.Get("type")
			if err != nil {
				return err
			}
			def := js.Value{}
			if isInput {
				def = a.val("pem")
			}
			a.kf.At("parseKeyFormatAndType", 395, 18)
			if ke.format, err = a.parseKeyFormat(format, def, option("format", objName)); err != nil {
				return err
			}
			f := ke.format.String()
			required := (!isInput || f == "der") && f != "jwk"
			a.kf.At("parseKeyFormatAndType", 402, 16)
			ke.typ, err = a.parseKeyType(typ, required, keyType, isPublic, option("type", objName))
			return err
		}); err != nil {
			return err
		}
		if !(isPublic.IsBool() && isPublic.ToBoolean()) {
			a.kf.At("parseKeyEncoding", 428, 8)
			for _, p := range []struct {
				name string
				dst  *js.Value
			}{{"cipher", &ke.cipher}, {"passphrase", &ke.passphrase}, {"encoding", &ke.encoding}} {
				var err error
				if *p.dst, err = enc.Get(p.name); err != nil {
					return err
				}
			}
			if !isInput {
				if !ke.cipher.IsNullish() {
					if !ke.cipher.IsString() {
						a.kf.At("parseKeyEncoding", 433, 17)
						return errors.ArgValue(a.r, option("cipher", objName), ke.cipher, "is invalid")
					}
					if ke.format.EqualsString("der") && (ke.typ.EqualsString("pkcs1") || ke.typ.EqualsString("sec1")) {
						a.kf.At("parseKeyEncoding", 437, 17)
						return a.incompatibleKeyOptions(ke.typ.String(), "does not support encryption")
					}
				} else if !ke.passphrase.IsUndefined() {
					a.kf.At("parseKeyEncoding", 441, 15)
					return errors.ArgValue(a.r, option("cipher", objName), ke.cipher, "is invalid")
				}
			}
			if isInput && !ke.passphrase.IsUndefined() || !isInput && !ke.cipher.IsNullish() {
				ok, err := a.isStringOrBuffer(ke.passphrase)
				if err != nil {
					return err
				}
				if !ok {
					a.kf.At("parseKeyEncoding", 448, 13)
					return errors.ArgValue(a.r, option("passphrase", objName), ke.passphrase, "is invalid")
				}
			}
		}
		if !ke.passphrase.IsUndefined() {
			a.kf.At("parseKeyEncoding", 454, 18)
			var err error
			ke.passphrase, err = a.u.arrayBufferOrView(ke.passphrase, "key.passphrase", ke.encoding)
			return err
		}
		return nil
	})
	return ke, err
}

// keyFormatNumbers and keyEncodingNumbers are the binding's kKeyFormat* and kKeyEncoding* numbers.
var (
	keyFormatNumbers   = map[string]int{"der": 0, "pem": 1, "jwk": 2}
	keyEncodingNumbers = map[string]int{"pkcs1": 0, "pkcs8": 1, "spki": 2, "sec1": 3}
)

// object is ke as parseKeyEncoding returns it: { format, type, cipher, passphrase }, the format
// and type as the binding's numbers.
func (ke keyEncoding) object(a *api) (js.Value, error) {
	return a.options("format", keyFormatNumbers[ke.format.String()], "type", ke.typeNumber(a), "cipher", ke.cipher, "passphrase", ke.passphrase)
}

// typeNumber is ke's type as the binding's number, undefined for none.
func (ke keyEncoding) typeNumber(a *api) js.Value {
	if ke.typ.IsString() {
		return a.val(keyEncodingNumbers[ke.typ.String()])
	}
	return js.Value{}
}

func (a *api) isStringOrBuffer(v js.Value) (bool, error) {
	if v.IsString() || v.IsArrayBufferView() {
		return true, nil
	}
	return a.isAnyArrayBuffer(v)
}

func keyTypes(allowKeyObject, bufferOnly bool) []string {
	types := []string{"ArrayBuffer", "Buffer", "TypedArray", "DataView", "string", "KeyObject", "CryptoKey"}
	switch {
	case bufferOnly:
		return types[:4]
	case !allowKeyObject:
		return types[:5]
	}
	return types
}

// prepareSecretKey is node's, but for a KeyObject or a CryptoKey it returns the KeyObject, whose
// handle node's returns.
func (a *api) prepareSecretKey(key, encoding js.Value, bufferOnly bool) (js.Value, error) {
	return a.prepareSecretKeyOn(js.Value{}, key, encoding, bufferOnly)
}

func (a *api) prepareSecretKeyOn(this, key, encoding js.Value, bufferOnly bool) (js.Value, error) {
	var out js.Value
	err := a.kf.Method("prepareSecretKey", 676, 9, this, js.Value{}, func() error {
		if !bufferOnly {
			ko, line := key, 678
			isKey, err := a.isKeyObject(key)
			if err != nil {
				return err
			}
			if !isKey {
				a.kf.At("prepareSecretKey", 680, 16)
				if isKey, err = a.isCryptoKey(key); err != nil {
					return err
				}
				if isKey {
					if ko, err = key.GetKey(a.kKeyObject); err != nil {
						return err
					}
					line = 682
				}
			}
			if isKey {
				t, err := key.Get("type")
				if err != nil {
					return err
				}
				if !t.EqualsString("secret") {
					a.kf.At("prepareSecretKey", line, 15)
					return a.invalidKeyObjectType(t, "secret")
				}
				out = ko
				return nil
			}
		}
		if ok, err := a.isStringOrBuffer(key); err != nil {
			return err
		} else if !ok {
			a.kf.At("prepareSecretKey", 689, 11)
			return errors.ArgType(a.r, "key", keyTypes(!bufferOnly, bufferOnly), key)
		}
		a.kf.At("prepareSecretKey", 694, 10)
		var err error
		out, err = a.u.arrayBufferOrView(key, "key", encoding)
		return err
	})
	return out, err
}

// keyBytes is a secret key's bytes, from a SecretKeyObject or a buffer.
func (a *api) keyBytes(key js.Value) (js.Value, error) {
	if ok, err := a.isKeyObject(key); err != nil || !ok {
		return key, err
	}
	h, err := key.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	return a.call("keySecretBytes", h)
}

const (
	kConsumePublic = iota
	kConsumePrivate
	kCreatePublic
	kCreatePrivate
)

var rawKeyTypes = []string{"string", "ArrayBuffer", "Buffer", "TypedArray", "DataView"}

// keyObjectHandle is getKeyObjectHandle(key, ctx): the handle of the KeyObject key, of a type ctx
// takes.
func (a *api) keyObjectHandle(key js.Value, ctx int) (js.Value, error) {
	var h js.Value
	err := a.kf.In("getKeyObjectHandle", 475, 11, func() error {
		if ctx == kCreatePrivate {
			return errors.ArgType(a.r, "key", rawKeyTypes, key)
		}
		a.kf.At("getKeyObjectHandle", 482, 11)
		t, err := a.keyType(key)
		if err != nil {
			return err
		}
		if !t.EqualsString("private") {
			if ctx == kConsumePrivate || ctx == kCreatePublic {
				a.kf.At("getKeyObjectHandle", 484, 13)
				return a.invalidKeyObjectType(t, "private")
			}
			if !t.EqualsString("public") {
				a.kf.At("getKeyObjectHandle", 486, 13)
				return a.invalidKeyObjectType(t, "private or public")
			}
		}
		a.kf.At("getKeyObjectHandle", 491, 14)
		h, err = key.GetKey(a.kHandle)
		return err
	})
	return h, err
}

// jwkCheck is one of getKeyObjectHandleFromJwk's validations: of key[field], one of oneOf or a
// string, at line:col.
type jwkCheck struct {
	field     string
	line, col int
	oneOf     []string
}

func (a *api) keyObjectHandleFromJwk(key js.Value, ctx int) (js.Value, error) {
	var h js.Value
	err := a.kf.In("getKeyObjectHandleFromJwk", 513, 3, func() error {
		if err := errors.ValidateObject(a.r, key, "key", 0); err != nil {
			return err
		}
		check := func(c jwkCheck) error {
			a.kf.At("getKeyObjectHandleFromJwk", c.line, c.col)
			v, err := key.Get(c.field)
			if err != nil {
				return err
			}
			if c.oneOf == nil {
				return errors.ValidateString(a.r, v, "key."+c.field)
			}
			opts := make([]js.Value, len(c.oneOf))
			for i, s := range c.oneOf {
				opts[i] = a.val(s)
			}
			return a.validateOneOf(v, "key."+c.field, opts...)
		}
		if err := check(jwkCheck{"kty", 514, 3, []string{"RSA", "EC", "OKP"}}); err != nil {
			return err
		}
		kty, err := key.Get("kty")
		if err != nil {
			return err
		}
		isPublic := ctx == kConsumePublic || ctx == kCreatePublic
		var checks []jwkCheck
		invalid := [2]int{617, 11}
		switch kty.String() {
		case "OKP":
			checks = []jwkCheck{{"crv", 519, 5, nil}, {"crv", 520, 5, []string{"Ed25519", "Ed448", "X25519", "X448"}},
				{"x", 522, 5, nil}}
			if !isPublic {
				checks = append(checks, jwkCheck{"d", 525, 7, nil})
			}
			invalid = [2]int{556, 13}
		case "EC":
			checks = []jwkCheck{{"crv", 563, 5, nil}, {"crv", 564, 5, []string{"P-256", "secp256k1", "P-384", "P-521"}},
				{"x", 566, 5, nil}, {"y", 567, 5, nil}}
			if !isPublic {
				checks = append(checks, jwkCheck{"d", 577, 7, nil})
			}
			invalid = [2]int{584, 13}
		default:
			checks = []jwkCheck{{"n", 590, 3, nil}, {"e", 591, 3, nil}}
			if !isPublic {
				for i, f := range []string{"d", "p", "q", "dp", "dq", "qi"} {
					checks = append(checks, jwkCheck{f, 600 + i, 5, nil})
				}
			}
		}
		for _, c := range checks {
			if err := check(c); err != nil {
				return err
			}
		}
		if kty.EqualsString("OKP") {
			if line, err := a.okpKeyLength(key, isPublic); err != nil || line != 0 {
				if err != nil {
					return err
				}
				invalid = [2]int{line, 17}
				a.kf.At("getKeyObjectHandleFromJwk", invalid[0], invalid[1])
				return a.coded("TypeError", "ERR_CRYPTO_INVALID_JWK", "Invalid JWK data")
			}
		}
		if h, err = a.call("keyFromJwk", key, a.val(!isPublic)); err != nil {
			return err
		}
		if h.IsUndefined() {
			a.kf.At("getKeyObjectHandleFromJwk", invalid[0], invalid[1])
			return a.coded("TypeError", "ERR_CRYPTO_INVALID_JWK", "Invalid JWK data")
		}
		return nil
	})
	return h, err
}

// okpKeyLength checks the length of an OKP JWK's key (x, or d for a private one) as base64 decodes
// it, against its curve's: the line of node's throw when it is not, else 0.
func (a *api) okpKeyLength(key js.Value, isPublic bool) (int, error) {
	field := "d"
	if isPublic {
		field = "x"
	}
	v, err := key.Get(field)
	if err != nil {
		return 0, err
	}
	data, err := a.bufferFrom(v, a.val("base64"))
	if err != nil {
		return 0, err
	}
	n, err := data.Get("byteLength")
	if err != nil {
		return 0, err
	}
	l, err := n.ToNumber()
	if err != nil {
		return 0, err
	}
	crv, err := key.Get("crv")
	if err != nil {
		return 0, err
	}
	want := okpKeyLengths[crv.String()]
	if int(l) != want.length {
		return want.line, nil
	}
	return 0, nil
}

// okpKeyLengths are each OKP curve's key length, and the line of node's check of it.
var okpKeyLengths = map[string]struct{ length, line int }{
	"Ed25519": {32, 537}, "X25519": {32, 537}, "Ed448": {57, 542}, "X448": {56, 547},
}

func (a *api) toParseable(data js.Value) (js.Value, error) {
	if ok, err := a.isAnyArrayBuffer(data); err != nil || !ok {
		return data, err
	}
	u8, err := a.global("Uint8Array")
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(u8, data)
}

// preparedKey is what node's prepareAsymmetricKey returns: a key's handle (a KeyObject's or a
// CryptoKey's, or one a JWK makes), or its PEM or DER data and their encoding.
type preparedKey struct {
	handle    js.Value
	jwk, bare bool // bare: PEM data given as the key itself
	data      js.Value
	enc       keyEncoding
}

// prepareAsymmetric is node's prepareAsymmetricKey(key, ctx): a KeyObject or a CryptoKey, a PEM
// string or buffer, or { key, format, type, encoding, passphrase } (PEM, DER or JWK).
func (a *api) prepareAsymmetric(key js.Value, ctx int) (preparedKey, error) {
	var p preparedKey
	keyTypes := keyTypes(ctx != kCreatePrivate, false)
	// handleOf is the handle of the KeyObject or CryptoKey v, called at line:20 (line+2 for a
	// CryptoKey); ok false for anything else.
	handleOf := func(v js.Value, line, col int) (bool, error) {
		ok, err := a.isKeyObject(v)
		if err != nil || !ok {
			if err != nil {
				return false, err
			}
			if ok, err = a.isCryptoKey(v); err != nil || !ok {
				return false, err
			}
			if v, err = v.GetKey(a.kKeyObject); err != nil {
				return false, err
			}
			line += 2
		}
		a.kf.At("prepareAsymmetricKey", line, col)
		p.handle, err = a.keyObjectHandle(v, ctx)
		return true, err
	}
	err := a.kf.In("prepareAsymmetricKey", 623, 7, func() error {
		if ok, err := handleOf(key, 625, 20); err != nil || ok {
			return err
		}
		if ok, err := a.isStringOrBuffer(key); err != nil {
			return err
		} else if ok {
			a.kf.At("prepareAsymmetricKey", 630, 43)
			p.bare, p.enc.format = true, a.val("pem")
			p.data, err = a.u.arrayBufferOrView(key, "key", js.Value{})
			return err
		}
		if !key.IsObject() && !key.IsNull() {
			a.kf.At("prepareAsymmetricKey", 660, 9)
			return errors.ArgType(a.r, "key", keyTypes, key)
		}
		a.kf.At("prepareAsymmetricKey", 632, 13)
		var data, encoding, format js.Value
		for _, f := range []struct {
			name string
			dst  *js.Value
		}{{"key", &data}, {"encoding", &encoding}, {"format", &format}} {
			var err error
			if *f.dst, err = goutil.Destructure(a.r, key, f.name, "key"); err != nil {
				return err
			}
		}
		if ok, err := handleOf(data, 637, 22); err != nil || ok {
			return err
		}
		if format.EqualsString("jwk") {
			a.kf.At("prepareAsymmetricKey", 641, 7)
			if err := errors.ValidateObject(a.r, data, "key.key", 0); err != nil {
				return err
			}
			a.kf.At("prepareAsymmetricKey", 642, 22)
			p.jwk = true
			var err error
			p.handle, err = a.keyObjectHandleFromJwk(data, ctx)
			return err
		}
		if ok, err := a.isStringOrBuffer(data); err != nil {
			return err
		} else if !ok {
			a.kf.At("prepareAsymmetricKey", 647, 13)
			return errors.ArgType(a.r, "key.key", keyTypes, data)
		}
		isPublic := js.Value{}
		if ctx == kConsumePrivate || ctx == kCreatePrivate {
			isPublic = a.val(false)
		}
		a.kf.At("prepareAsymmetricKey", 656, 13)
		var err error
		if p.data, err = a.u.arrayBufferOrView(data, "key", encoding); err != nil {
			return err
		}
		a.kf.At("prepareAsymmetricKey", 657, 10)
		p.enc, err = a.parseKeyEncoding(key, js.Value{}, isPublic, "")
		return err
	})
	return p, err
}

// object is p as node's prepareAsymmetricKey returns it.
func (p preparedKey) object(a *api) (js.Value, error) {
	switch {
	case p.jwk:
		return a.options("data", p.handle, "format", "jwk")
	case p.handle.Runtime() != nil:
		return a.options("data", p.handle)
	case p.bare:
		return a.options("format", keyFormatNumbers["pem"], "data", p.data)
	}
	return a.options("data", p.data, "format", keyFormatNumbers[p.enc.format.String()], "type", p.enc.typeNumber(a),
		"cipher", p.enc.cipher, "passphrase", p.enc.passphrase)
}

// prepareAsymmetricKey is prepareAsymmetric's key, as a handle.
func (a *api) prepareAsymmetricKey(key js.Value, ctx int) (js.Value, error) {
	p, err := a.prepareAsymmetric(key, ctx)
	if err != nil {
		return js.Value{}, err
	}
	return a.keyHandle(p, ctx)
}

// guardedKeyHandle is keyHandle for signing and verifying, whose C++ parses the key under
// ClearErrorOnReturn.
func (a *api) guardedKeyHandle(p preparedKey, ctx int) (js.Value, error) {
	a.b.q.clear()
	return a.keyHandle(p, ctx)
}

// keyHandle is the handle of a prepared key, which KeyObjectData::GetPrivateKeyFromJs or
// GetPublicOrPrivateKeyFromJs parses when it is no KeyObject.
func (a *api) keyHandle(p preparedKey, ctx int) (js.Value, error) {
	if p.handle.Runtime() != nil {
		return p.handle, nil
	}
	buf, err := a.toParseable(p.data)
	if err != nil {
		return js.Value{}, err
	}
	return a.call("keyParse", buf, p.enc.format, p.enc.typ, a.val(ctx == kConsumePrivate || ctx == kCreatePrivate), p.enc.passphrase)
}

func (a *api) createSecretKeyFrom(key, encoding js.Value) (js.Value, error) {
	key, err := a.prepareSecretKey(key, encoding, true)
	if err != nil {
		return js.Value{}, err
	}
	if key, err = a.toParseable(key); err != nil {
		return js.Value{}, err
	}
	h, err := a.call("keySecret", key)
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.secretKey, h)
}

func (a *api) createSecretKey(c js.FunctionCall) (js.Value, error) {
	return a.createSecretKeyFrom(c.Argument(0), c.Argument(1))
}

func (a *api) createPublicKey(c js.FunctionCall) (js.Value, error) {
	h, err := a.prepareAsymmetricKey(c.Argument(0), kCreatePublic)
	if err != nil {
		return js.Value{}, err
	}
	t, err := a.call("keyType", h)
	if err != nil {
		return js.Value{}, err
	}
	if t.EqualsString("private") {
		if h, err = a.call("keyPublic", h); err != nil {
			return js.Value{}, err
		}
	}
	return a.r.New(a.publicKey, h)
}

func (a *api) createPrivateKey(c js.FunctionCall) (js.Value, error) {
	h, err := a.prepareAsymmetricKey(c.Argument(0), kCreatePrivate)
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.privateKey, h)
}

// ── key pairs (lib/internal/crypto/keygen.js) ───────────────────────────────────────────────────

type keygenEnc struct {
	pub, priv       keyEncoding
	hasPub, hasPriv bool
}

func (a *api) keygenEncoding(keyType, options js.Value) (keygenEnc, error) {
	var ke keygenEnc
	if options.IsUndefined() {
		return ke, nil
	}
	pubEnc, err := options.Get("publicKeyEncoding")
	if err != nil {
		return ke, err
	}
	privEnc, err := options.Get("privateKeyEncoding")
	if err != nil {
		return ke, err
	}
	if !pubEnc.IsNullish() {
		if !pubEnc.IsObject() || pubEnc.IsFunction() {
			return ke, errors.ArgValue(a.r, "options.publicKeyEncoding", pubEnc, "is invalid")
		}
		isPublic := js.Value{}
		if keyType.ToBoolean() {
			isPublic = a.val(true)
		}
		if ke.pub, err = a.parseKeyEncoding(pubEnc, keyType, isPublic, "publicKeyEncoding"); err != nil {
			return ke, err
		}
		ke.hasPub = true
	}
	if !privEnc.IsNullish() {
		if !privEnc.IsObject() || privEnc.IsFunction() {
			return ke, errors.ArgValue(a.r, "options.privateKeyEncoding", privEnc, "is invalid")
		}
		if ke.priv, err = a.parseKeyEncoding(privEnc, keyType, a.val(false), "privateKeyEncoding"); err != nil {
			return ke, err
		}
		ke.hasPriv = true
	}
	return ke, nil
}

func (a *api) keygenParams(typ, options js.Value) (keygenEnc, []js.Value, error) {
	if err := errors.ValidateString(a.r, typ, "type"); err != nil {
		return keygenEnc{}, nil, err
	}
	enc, err := a.keygenEncoding(typ, options)
	if err != nil {
		return enc, nil, err
	}
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return enc, nil, err
		}
	}
	switch t := typ.String(); t {
	case "rsa", "rsa-pss":
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return enc, nil, err
		}
		ml, err := options.Get("modulusLength")
		if err != nil {
			return enc, nil, err
		}
		if err := errors.ValidateUint32(a.r, ml, "options.modulusLength", false); err != nil {
			return enc, nil, err
		}
		pe, err := options.Get("publicExponent")
		if err != nil {
			return enc, nil, err
		}
		if pe.IsNullish() {
			pe = a.val(0x10001)
		} else if err := errors.ValidateUint32(a.r, pe, "options.publicExponent", false); err != nil {
			return enc, nil, err
		}
		if t == "rsa" {
			return enc, []js.Value{typ, ml, pe}, nil
		}
		pss, err := a.pssKeygenOptions(options)
		if err != nil {
			return enc, nil, err
		}
		return enc, append([]js.Value{typ, ml, pe}, pss...), nil
	case "dsa":
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return enc, nil, err
		}
		ml, err := options.Get("modulusLength")
		if err != nil {
			return enc, nil, err
		}
		if err := errors.ValidateUint32(a.r, ml, "options.modulusLength", false); err != nil {
			return enc, nil, err
		}
		dl, err := options.Get("divisorLength")
		if err != nil {
			return enc, nil, err
		}
		if dl.IsNullish() {
			dl = a.val(-1)
		} else if err := errors.ValidateInt32(a.r, dl, "options.divisorLength", 0, math.MaxInt32); err != nil {
			return enc, nil, err
		}
		return enc, []js.Value{typ, ml, dl}, nil
	case "dh":
		dh, err := a.dhKeygenOptions(options)
		if err != nil {
			return enc, nil, err
		}
		return enc, append([]js.Value{typ}, dh...), nil
	case "ec":
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return enc, nil, err
		}
		curve, err := options.Get("namedCurve")
		if err != nil {
			return enc, nil, err
		}
		if err := errors.ValidateString(a.r, curve, "options.namedCurve"); err != nil {
			return enc, nil, err
		}
		pe, err := options.Get("paramEncoding")
		if err != nil {
			return enc, nil, err
		}
		encoding := opensslECNamedCurve
		switch {
		case pe.IsNullish() || pe.EqualsString("named"):
		case pe.EqualsString("explicit"):
			encoding = opensslECExplicitCurve
		default:
			return enc, nil, errors.ArgValue(a.r, "options.paramEncoding", pe, "is invalid")
		}
		// EcKeyGenTraits::AdditionalConfig
		if _, ok := curveFromName(curve.String()); !ok {
			return enc, nil, a.coded("TypeError", "ERR_CRYPTO_INVALID_CURVE", "Invalid EC curve name")
		}
		return enc, []js.Value{typ, curve, a.val(encoding)}, nil
	case "ed25519", "x25519", "ed448", "x448":
		return enc, []js.Value{typ}, nil
	}
	return enc, nil, errors.ArgValue(a.r, "type", typ, "must be a supported key type")
}

// pssKeygenOptions are createJob's RSA-PSS options: [digest, MGF1 digest, saltLength], the deprecated
// hash and mgf1Hash standing in for hashAlgorithm and mgf1HashAlgorithm.
func (a *api) pssKeygenOptions(options js.Value) ([]js.Value, error) {
	var o [5]js.Value // hash, mgf1Hash, hashAlgorithm, mgf1HashAlgorithm, saltLength
	for i, k := range []string{"hash", "mgf1Hash", "hashAlgorithm", "mgf1HashAlgorithm", "saltLength"} {
		v, err := options.Get(k)
		if err != nil {
			return nil, err
		}
		o[i] = v
	}
	hash, mgf1Hash, hashAlg, mgf1Alg, salt := o[0], o[1], o[2], o[3], o[4]
	if !salt.IsUndefined() {
		if err := errors.ValidateInt32(a.r, salt, "options.saltLength", 0, math.MaxInt32); err != nil {
			return nil, err
		}
	}
	if !hashAlg.IsUndefined() {
		if err := errors.ValidateString(a.r, hashAlg, "options.hashAlgorithm"); err != nil {
			return nil, err
		}
	}
	if !mgf1Alg.IsUndefined() {
		if err := errors.ValidateString(a.r, mgf1Alg, "options.mgf1HashAlgorithm"); err != nil {
			return nil, err
		}
	}
	for _, d := range []struct {
		old, alg js.Value
		name     string
	}{{hash, hashAlg, "hash"}, {mgf1Hash, mgf1Alg, "mgf1Hash"}} {
		if d.old.IsUndefined() {
			continue
		}
		if err := builtin.ProcessEmitWarning(a.r, `"options.`+d.name+`" is deprecated, use "options.`+d.name+
			`Algorithm" instead.`, "DeprecationWarning", "DEP0154"); err != nil {
			return nil, err
		}
		if err := errors.ValidateString(a.r, d.old, "options."+d.name); err != nil {
			return nil, err
		}
		if d.alg.ToBoolean() && !d.old.StrictEquals(d.alg) {
			return nil, errors.ArgValue(a.r, "options."+d.name, d.old, "")
		}
	}
	md, mgf1 := hash, mgf1Hash
	if hashAlg.ToBoolean() {
		md = hashAlg
	}
	if mgf1Alg.ToBoolean() {
		mgf1 = mgf1Alg
	}
	return []js.Value{md, mgf1, salt}, nil
}

// dhKeygenOptions are createJob's DH options: [group], or [prime or primeLength, generator].
func (a *api) dhKeygenOptions(options js.Value) ([]js.Value, error) {
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return nil, err
	}
	var o [4]js.Value // group, primeLength, prime, generator
	for i, k := range []string{"group", "primeLength", "prime", "generator"} {
		v, err := options.Get(k)
		if err != nil {
			return nil, err
		}
		o[i] = v
	}
	group, primeLength, prime, generator := o[0], o[1], o[2], o[3]
	pair := func(a1, a2 string) error {
		return a.coded("TypeError", "ERR_INCOMPATIBLE_OPTION_PAIR", `Option "`+a1+`" cannot be used in combination with option "`+a2+`"`)
	}
	if !group.IsNullish() {
		for _, other := range []struct {
			v    js.Value
			name string
		}{{prime, "prime"}, {primeLength, "primeLength"}, {generator, "generator"}} {
			if !other.v.IsNullish() {
				return nil, pair("group", other.name)
			}
		}
		if err := errors.ValidateString(a.r, group, "options.group"); err != nil {
			return nil, err
		}
		return []js.Value{group}, nil
	}
	size := prime
	switch {
	case !prime.IsNullish():
		if !primeLength.IsNullish() {
			return nil, pair("prime", "primeLength")
		}
		if err := errors.ValidateBuffer(a.r, prime, "options.prime"); err != nil {
			return nil, err
		}
	case !primeLength.IsNullish():
		if err := errors.ValidateInt32(a.r, primeLength, "options.primeLength", 0, math.MaxInt32); err != nil {
			return nil, err
		}
		size = primeLength
	default:
		return nil, errors.MissingOption(a.r, "At least one of the group, prime, or primeLength options")
	}
	if generator.IsNullish() {
		generator = a.val(2)
	} else if err := errors.ValidateInt32(a.r, generator, "options.generator", 0, math.MaxInt32); err != nil {
		return nil, err
	}
	return []js.Value{size, generator}, nil
}

func (a *api) keygenResult(enc keygenEnc, pair js.Value) (js.Value, js.Value, error) {
	ph, err := pair.GetKey(a.val(0))
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	sh, err := pair.GetKey(a.val(1))
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	pub, err := a.r.New(a.publicKey, ph)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	priv, err := a.r.New(a.privateKey, sh)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	export := func(k js.Value, e keyEncoding) (js.Value, error) {
		o, err := a.options("format", e.format, "type", e.typ, "cipher", e.cipher, "passphrase", e.passphrase, "encoding", e.encoding)
		if err != nil {
			return js.Value{}, err
		}
		f, err := k.Get("export")
		if err != nil {
			return js.Value{}, err
		}
		return f.Call(k, o)
	}
	if enc.hasPub {
		if pub, err = export(pub, enc.pub); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	if enc.hasPriv {
		if priv, err = export(priv, enc.priv); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	return pub, priv, nil
}

func (a *api) options(kv ...any) (js.Value, error) {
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

// keygenCipher is the check of the private key encoding's cipher the job makes when it is
// created (GetPrivateKeyEncodingFromJs), before the key exists to encode.
func (a *api) keygenCipher(enc keygenEnc) error {
	if c := enc.priv.cipher; c.IsString() && ossl.CipherByName(c.String(), a.b.q.P.Legacy) == nil {
		return a.coded("Error", "ERR_CRYPTO_UNKNOWN_CIPHER", "Unknown cipher")
	}
	return nil
}

func (a *api) generateKeyPairSync(c js.FunctionCall) (js.Value, error) {
	enc, args, err := a.keygenParams(c.Argument(0), c.Argument(1))
	if err == nil {
		err = a.keygenCipher(enc)
	}
	if err != nil {
		return js.Value{}, err
	}
	pair, err := a.call("generateKeyPair", args...)
	if err != nil {
		return js.Value{}, err
	}
	pub, priv, err := a.keygenResult(enc, pair)
	if err != nil {
		return js.Value{}, err
	}
	return a.options("publicKey", pub, "privateKey", priv)
}

func (a *api) generateKeyPair(c js.FunctionCall) (js.Value, error) {
	typ, options, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	enc, args, err := a.keygenParams(typ, options)
	if err == nil {
		err = a.keygenCipher(enc)
	}
	if err != nil {
		return js.Value{}, err
	}
	enc.pub, enc.priv = enc.pub.keep(), enc.priv.keep()
	cb = cb.Keep()
	done, err := a.r.NewFunction("", func(dc js.FunctionCall) (js.Value, error) {
		if e := dc.Argument(0); e.ToBoolean() {
			return js.Value{}, callFn(cb, js.Value{}, e)
		}
		// The job encodes the keys when it is done, and what that throws is the callback's error.
		pub, priv, err := a.keygenResult(enc, dc.Argument(1))
		if ex, ok := isException(err); ok {
			return js.Value{}, callFn(cb, js.Value{}, ex.Value())
		}
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, callFn(cb, js.Value{}, a.null(), pub, priv)
	})
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.call("generateKeyPair", append(args, done)...)
	return js.Value{}, err
}

// secretKeyLength is generateKeyJob's check of type and options: the length of the key, in bytes.
func (a *api) secretKeyLength(typ, options js.Value) (int, error) {
	if err := errors.ValidateString(a.r, typ, "type"); err != nil {
		return 0, err
	}
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return 0, err
	}
	length, err := options.Get("length")
	if err != nil {
		return 0, err
	}
	switch typ.String() {
	case "hmac":
		if err := errors.ValidateIntegerIn(a.r, length, "options.length", 8, math.MaxInt32); err != nil {
			return 0, err
		}
	case "aes":
		if err := a.validateOneOf(length, "options.length", a.val(128), a.val(192), a.val(256)); err != nil {
			return 0, err
		}
	default:
		return 0, errors.ArgValue(a.r, "type", typ, "must be a supported key type")
	}
	n, _ := length.ToNumber()
	return int(math.Floor(n / 8)), nil
}

func (a *api) generateKeySync(c js.FunctionCall) (js.Value, error) {
	n, err := a.secretKeyLength(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.randomBytes(js.FunctionCall{Arguments: []js.Value{a.val(n)}})
	if err != nil {
		return js.Value{}, err
	}
	return a.createSecretKeyFrom(buf, js.Value{})
}

// generateKey is a SecretKeyGenJob, whose random bytes come from a thread of the pool.
func (a *api) generateKey(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	n, err := a.secretKeyLength(c.Argument(0), options)
	if err != nil {
		return js.Value{}, err
	}
	fips := defaultProperties(a.r).FIPS()
	cb = cb.Keep()
	return js.Value{}, a.runJob("SecretKeyGenJob", func() (any, error) {
		if fips {
			return nil, poolDRBGFailed
		}
		key := make([]byte, n)
		_, err := io.ReadFull(a.b.rnd, key)
		return key, err
	}, func(job js.Value, res any, err error) error {
		if err != nil {
			e, err := a.b.errorValue(err)
			if err != nil {
				return err
			}
			_, err = cb.Call(job, e)
			return err
		}
		buf, err := a.b.buf(res.([]byte))
		if err != nil {
			return err
		}
		key, err := a.createSecretKeyFrom(buf, js.Value{})
		if err != nil {
			return err
		}
		_, err = cb.Call(job, a.null(), key)
		return err
	})
}

// ── signatures (lib/internal/crypto/sig.js) ─────────────────────────────────────────────────────

func (a *api) intOption(name string, options js.Value) (js.Value, error) {
	v, err := options.Get(name)
	if err != nil || v.IsUndefined() {
		return js.Value{}, err
	}
	if f, _ := v.ToNumber(); v.IsNumber() && f == float64(int32(f)) {
		return v, nil
	}
	return js.Value{}, errors.ArgValue(a.r, "options."+name, v, "is invalid")
}

func (a *api) dsaEncoding(options js.Value) (js.Value, error) {
	if !options.IsObject() || options.IsFunction() {
		return a.val("der"), nil
	}
	v, err := options.Get("dsaEncoding")
	if err != nil {
		return js.Value{}, err
	}
	if v.IsUndefined() {
		return a.val("der"), nil
	}
	if v.IsString() && (v.EqualsString("der") || v.EqualsString("ieee-p1363")) {
		return v, nil
	}
	return js.Value{}, errors.ArgValue(a.r, "options.dsaEncoding", v, "is invalid")
}

// signState is a Sign's or a Verify's this[kHandle], node's SignBase: the digest of the data so
// far, which signing or verifying ends.
type signState struct {
	d *digest
	h *hashState // nil once it signed or verified
}

func (a *api) initSign(this js.Value, args []js.Value) error {
	algorithm := arg(args, 0)
	if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
		return err
	}
	d, err := fetchDigest(a.r, algorithm.String())
	if err != nil {
		return a.b.throwDigestInit(false)
	}
	if d == nil {
		return a.coded("TypeError", "ERR_CRYPTO_INVALID_DIGEST", "Invalid digest")
	}
	h, err := a.b.newHandle(&signState{d: d, h: newHashState(d, -1)})
	if err != nil {
		return err
	}
	if err := this.SetKey(a.kHandle, h); err != nil {
		return err
	}
	_, err = a.writable.Call(this, arg(args, 1))
	return err
}

// signWrite is Sign.prototype._write, Verify's too: the chunk goes to this.update.
func (a *api) signWrite(c js.FunctionCall) (js.Value, error) {
	update, err := c.This.Get("update")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := update.Call(c.This, c.Argument(0), c.Argument(1)); err != nil {
		return js.Value{}, err
	}
	_, err = c.Argument(2).Call(js.Value{})
	return js.Value{}, err
}

func (a *api) signState(this js.Value) (*signState, error) {
	h, err := this.GetKey(a.kHandle)
	if err != nil {
		return nil, err
	}
	d, ok := a.r.HostData(h)
	s, ok2 := d.(*signState)
	if !ok || !ok2 {
		return nil, a.r.ThrowTypeError("Invalid handle")
	}
	return s, nil
}

func (a *api) signUpdate(c js.FunctionCall) (js.Value, error) {
	data, encoding := c.Argument(0), c.Argument(1)
	if data.IsString() {
		if err := a.validateEncoding(data, encoding); err != nil {
			return js.Value{}, err
		}
	} else if !data.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "data", []string{"string", "Buffer", "TypedArray", "DataView"}, data)
	}
	s, err := a.signState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.toBuf(data, encoding)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.b.bytesOf(buf)
	if err != nil {
		return js.Value{}, err
	}
	if s.h == nil {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_INVALID_STATE", "Not initialised")
	}
	s.h.write(p)
	return c.This, nil
}

func (a *api) signSign(c js.FunctionCall) (js.Value, error) {
	options, encoding := c.Argument(0), c.Argument(1)
	if !options.ToBoolean() {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_SIGN_KEY_REQUIRED", "No key provided to sign")
	}
	p, err := a.prepareAsymmetric(options, kConsumePrivate)
	if err != nil {
		return js.Value{}, err
	}
	padding, err := a.intOption("padding", options)
	if err != nil {
		return js.Value{}, err
	}
	saltLength, err := a.intOption("saltLength", options)
	if err != nil {
		return js.Value{}, err
	}
	dsa, err := a.dsaEncoding(options)
	if err != nil {
		return js.Value{}, err
	}
	key, err := a.guardedKeyHandle(p, kConsumePrivate)
	if err != nil {
		return js.Value{}, err
	}
	state, err := c.This.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := a.call("signFinal", key, state, padding, saltLength, dsa)
	if err != nil {
		return js.Value{}, err
	}
	if encoding.ToBoolean() && !(encoding.EqualsString("buffer")) {
		return a.toStringIn(ret, encoding)
	}
	return ret, nil
}

func (a *api) verifyVerify(c js.FunctionCall) (js.Value, error) {
	options, signature, sigEncoding := c.Argument(0), c.Argument(1), c.Argument(2)
	p, err := a.prepareAsymmetric(options, kConsumePublic)
	if err != nil {
		return js.Value{}, err
	}
	padding, err := a.intOption("padding", options)
	if err != nil {
		return js.Value{}, err
	}
	saltLength, err := a.intOption("saltLength", options)
	if err != nil {
		return js.Value{}, err
	}
	dsa, err := a.dsaEncoding(options)
	if err != nil {
		return js.Value{}, err
	}
	if signature, err = a.arrayBufferOrView(signature, "signature", sigEncoding); err != nil {
		return js.Value{}, err
	}
	key, err := a.guardedKeyHandle(p, kConsumePublic)
	if err != nil {
		return js.Value{}, err
	}
	state, err := c.This.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	return a.call("verifyFinal", key, state, signature, padding, saltLength, dsa)
}

func (a *api) oneShotDigest(algorithm js.Value) (js.Value, error) {
	if algorithm.IsNullish() {
		return js.Value{}, nil
	}
	if lookupDigest(algorithm.String()) == nil {
		return js.Value{}, a.invalidDigest(algorithm, "")
	}
	return algorithm, nil
}

func (a *api) signOneShot(c js.FunctionCall) (js.Value, error) {
	algorithm, data, key, cb := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if !algorithm.IsNullish() {
		if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
			return js.Value{}, err
		}
	}
	if !cb.IsUndefined() {
		if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	data, err := a.arrayBufferOrView(data, "data", js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !key.ToBoolean() {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_SIGN_KEY_REQUIRED", "No key provided to sign")
	}
	padding, err := a.intOption("padding", key)
	if err != nil {
		return js.Value{}, err
	}
	saltLength, err := a.intOption("saltLength", key)
	if err != nil {
		return js.Value{}, err
	}
	dsa, err := a.dsaEncoding(key)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.prepareAsymmetric(key, kConsumePrivate)
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.guardedKeyHandle(p, kConsumePrivate) // SignTraits::AdditionalConfig
	if err != nil {
		return js.Value{}, err
	}
	if algorithm, err = a.oneShotDigest(algorithm); err != nil {
		return js.Value{}, err
	}
	args := []js.Value{h, data, algorithm, padding, saltLength, dsa}
	if !cb.IsUndefined() {
		args = append(args, cb)
	}
	return a.call("sign", args...)
}

func (a *api) verifyOneShot(c js.FunctionCall) (js.Value, error) {
	algorithm, data, key, signature, cb := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	if !algorithm.IsNullish() {
		if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
			return js.Value{}, err
		}
	}
	if !cb.IsUndefined() {
		if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	data, err := a.arrayBufferOrView(data, "data", js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !data.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "data", []string{"Buffer", "TypedArray", "DataView"}, data)
	}
	padding, err := a.intOption("padding", key)
	if err != nil {
		return js.Value{}, err
	}
	saltLength, err := a.intOption("saltLength", key)
	if err != nil {
		return js.Value{}, err
	}
	dsa, err := a.dsaEncoding(key)
	if err != nil {
		return js.Value{}, err
	}
	if !signature.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "signature", []string{"Buffer", "TypedArray", "DataView"}, signature)
	}
	p, err := a.prepareAsymmetric(key, kConsumePublic)
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.guardedKeyHandle(p, kConsumePublic) // SignTraits::AdditionalConfig
	if err != nil {
		return js.Value{}, err
	}
	if algorithm, err = a.oneShotDigest(algorithm); err != nil {
		return js.Value{}, err
	}
	args := []js.Value{h, data, signature, algorithm, padding, saltLength, dsa}
	if !cb.IsUndefined() {
		args = append(args, cb)
	}
	return a.call("verify", args...)
}

// ── RSA encryption ──────────────────────────────────────────────────────────────────────────────

func (a *api) rsaFunction(op string, defaultPadding int, private bool) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		options, buf := c.Argument(0), c.Argument(1)
		ctx := kConsumePublic
		if private {
			ctx = kConsumePrivate
		}
		h, err := a.prepareAsymmetricKey(options, ctx)
		if err != nil {
			return js.Value{}, err
		}
		padding, err := options.Get("padding")
		if err != nil {
			return js.Value{}, err
		}
		if !padding.ToBoolean() {
			padding = a.val(defaultPadding)
		}
		oaepHash, err := options.Get("oaepHash")
		if err != nil {
			return js.Value{}, err
		}
		encoding, err := options.Get("encoding")
		if err != nil {
			return js.Value{}, err
		}
		oaepLabel, err := options.Get("oaepLabel")
		if err != nil {
			return js.Value{}, err
		}
		if !oaepHash.IsUndefined() {
			if err := errors.ValidateString(a.r, oaepHash, "key.oaepHash"); err != nil {
				return js.Value{}, err
			}
		}
		if !oaepLabel.IsUndefined() {
			if oaepLabel, err = a.arrayBufferOrView(oaepLabel, "key.oaepLabel", encoding); err != nil {
				return js.Value{}, err
			}
		}
		if buf, err = a.arrayBufferOrView(buf, "buffer", encoding); err != nil {
			return js.Value{}, err
		}
		return a.call("rsaCrypt", a.val(op), h, buf, padding, oaepHash, oaepLabel)
	}
}

func (a *api) privateDecrypt(c js.FunctionCall) (js.Value, error) {
	if options := c.Argument(0); options.ToBoolean() {
		p, err := options.Get("padding")
		if err != nil {
			return js.Value{}, err
		}
		if n, _ := p.ToNumber(); p.IsNumber() && n == rsaPKCS1Padding {
			return js.Value{}, a.coded("TypeError", "ERR_INVALID_ARG_VALUE", "RSA_PKCS1_PADDING is no longer supported for private decryption")
		}
	}
	return a.rsaFunction("privateDecrypt", rsaPKCS1OAEP, true)(c)
}
