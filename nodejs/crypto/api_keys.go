package crypto

import (
	"math"
	"slices"
	"sort"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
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
	if !typ.IsString() || (typ.String() != "secret" && typ.String() != "public" && typ.String() != "private") {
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
		if t.IsString() && (t.String() == "rsa" || t.String() == "ec") {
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
		if format.IsString() && format.String() == "jwk" {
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
			if format.IsString() && format.String() == "jwk" {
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
		if !public && !enc.cipher.IsNullish() {
			return js.Value{}, a.unsupported("encrypted private keys")
		}
		return a.call("keyExport", h, enc.format, enc.typ)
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
	if a.kKeyObject.IsUndefined() {
		util, err := builtin.Require(a.r, "internal/crypto/util")
		if err != nil {
			return false, err
		}
		k, err := util.Get("kKeyObject")
		if err != nil {
			return false, err
		}
		a.kKeyObject = k.Keep()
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
	return js.Value{}, errors.ArgValue(a.r, optionName, format, "is invalid")
}

// parseKeyType is node's: isPublic is true, false or undefined (either).
func (a *api) parseKeyType(typ js.Value, required bool, keyType, isPublic js.Value, optionName string) (js.Value, error) {
	if typ.IsUndefined() && !required {
		return js.Value{}, nil
	}
	pub := isPublic.IsBool() && isPublic.ToBoolean()
	priv := isPublic.IsBool() && !isPublic.ToBoolean()
	if typ.IsString() {
		switch typ.String() {
		case "pkcs1":
			if !keyType.IsUndefined() && keyType.String() != "rsa" {
				return js.Value{}, a.incompatibleKeyOptions("pkcs1", "can only be used for RSA keys")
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
				if !keyType.IsUndefined() && keyType.String() != "ec" {
					return js.Value{}, a.incompatibleKeyOptions("sec1", "can only be used for EC keys")
				}
				return typ, nil
			}
		}
	}
	return js.Value{}, errors.ArgValue(a.r, optionName, typ, "is invalid")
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
	var ke keyEncoding
	if err := errors.ValidateObject(a.r, enc, "options", 0); err != nil {
		return ke, err
	}
	isInput := keyType.IsUndefined()
	format, err := enc.Get("format")
	if err != nil {
		return ke, err
	}
	def := js.Value{}
	if isInput {
		def = a.val("pem")
	}
	if ke.format, err = a.parseKeyFormat(format, def, option("format", objName)); err != nil {
		return ke, err
	}
	f := ke.format.String()
	required := (!isInput || f == "der") && f != "jwk"
	typ, err := enc.Get("type")
	if err != nil {
		return ke, err
	}
	if ke.typ, err = a.parseKeyType(typ, required, keyType, isPublic, option("type", objName)); err != nil {
		return ke, err
	}
	if !(isPublic.IsBool() && isPublic.ToBoolean()) {
		for _, p := range []struct {
			name string
			dst  *js.Value
		}{{"cipher", &ke.cipher}, {"passphrase", &ke.passphrase}, {"encoding", &ke.encoding}} {
			if *p.dst, err = enc.Get(p.name); err != nil {
				return ke, err
			}
		}
		if !isInput && !ke.cipher.IsNullish() && !ke.cipher.IsString() {
			return ke, errors.ArgValue(a.r, option("cipher", objName), ke.cipher, "is invalid")
		}
	}
	return ke, nil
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

func (a *api) prepareSecretKey(key, encoding js.Value, bufferOnly bool) (js.Value, error) {
	if !bufferOnly {
		if ok, err := a.isKeyObject(key); err != nil {
			return js.Value{}, err
		} else if ok {
			t, err := a.keyType(key)
			if err != nil {
				return js.Value{}, err
			}
			if t.String() != "secret" {
				return js.Value{}, a.invalidKeyObjectType(t, "secret")
			}
			return key, nil
		}
	}
	if ok, err := a.isStringOrBuffer(key); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, errors.ArgType(a.r, "key", keyTypes(!bufferOnly, bufferOnly), key)
	}
	return a.arrayBufferOrView(key, "key", encoding)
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

func (a *api) keyObjectHandle(key js.Value, ctx int) (js.Value, error) {
	if ctx == kCreatePrivate {
		return js.Value{}, errors.ArgType(a.r, "key", rawKeyTypes, key)
	}
	t, err := a.keyType(key)
	if err != nil {
		return js.Value{}, err
	}
	if t.String() != "private" {
		if ctx == kConsumePrivate || ctx == kCreatePublic {
			return js.Value{}, a.invalidKeyObjectType(t, "private")
		}
		if t.String() != "public" {
			return js.Value{}, a.invalidKeyObjectType(t, "private or public")
		}
	}
	return key.GetKey(a.kHandle)
}

func (a *api) keyObjectHandleFromJwk(key js.Value, ctx int) (js.Value, error) {
	if err := errors.ValidateObject(a.r, key, "key", 0); err != nil {
		return js.Value{}, err
	}
	get := func(k string) (js.Value, error) { return key.Get(k) }
	str := func(k string) error {
		v, err := get(k)
		if err != nil {
			return err
		}
		return errors.ValidateString(a.r, v, "key."+k)
	}
	kty, err := get("kty")
	if err != nil {
		return js.Value{}, err
	}
	if err := a.validateOneOf(kty, "key.kty", a.val("RSA"), a.val("EC"), a.val("OKP")); err != nil {
		return js.Value{}, err
	}
	isPublic := ctx == kConsumePublic || ctx == kCreatePublic
	oneOf := func(k string, vals ...string) error {
		if err := str(k); err != nil {
			return err
		}
		v, err := get(k)
		if err != nil {
			return err
		}
		opts := make([]js.Value, len(vals))
		for i, s := range vals {
			opts[i] = a.val(s)
		}
		return a.validateOneOf(v, "key."+k, opts...)
	}
	var fields []string
	switch kty.String() {
	case "OKP":
		if err := oneOf("crv", "Ed25519", "Ed448", "X25519", "X448"); err != nil {
			return js.Value{}, err
		}
		fields = []string{"x"}
		if !isPublic {
			fields = append(fields, "d")
		}
	case "EC":
		if err := oneOf("crv", "P-256", "secp256k1", "P-384", "P-521"); err != nil {
			return js.Value{}, err
		}
		fields = []string{"x", "y"}
		if !isPublic {
			fields = append(fields, "d")
		}
	default:
		fields = []string{"n", "e"}
		if !isPublic {
			fields = append(fields, "d", "p", "q", "dp", "dq", "qi")
		}
	}
	for _, k := range fields {
		if err := str(k); err != nil {
			return js.Value{}, err
		}
	}
	h, err := a.call("keyFromJwk", key, a.val(!isPublic))
	if err != nil {
		return js.Value{}, err
	}
	if h.IsUndefined() {
		return js.Value{}, a.coded("TypeError", "ERR_CRYPTO_INVALID_JWK", "Invalid JWK data")
	}
	return h, nil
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

// prepareAsymmetricKey is node's: a KeyObject, a PEM string or buffer, or { key, format, type,
// encoding, passphrase } (DER or JWK). The result is a handle.
func (a *api) prepareAsymmetricKey(key js.Value, ctx int) (js.Value, error) {
	if ok, err := a.isKeyObject(key); err != nil {
		return js.Value{}, err
	} else if ok {
		return a.keyObjectHandle(key, ctx)
	}
	wantPrivate := ctx == kConsumePrivate || ctx == kCreatePrivate
	if ok, err := a.isStringOrBuffer(key); err != nil {
		return js.Value{}, err
	} else if ok {
		data, err := a.arrayBufferOrView(key, "key", js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		if data, err = a.toParseable(data); err != nil {
			return js.Value{}, err
		}
		return a.call("keyParse", data, a.val("pem"), js.Value{}, a.val(wantPrivate))
	}
	if key.IsObject() {
		data, err := key.Get("key")
		if err != nil {
			return js.Value{}, err
		}
		encoding, err := key.Get("encoding")
		if err != nil {
			return js.Value{}, err
		}
		format, err := key.Get("format")
		if err != nil {
			return js.Value{}, err
		}
		if ok, err := a.isKeyObject(data); err != nil {
			return js.Value{}, err
		} else if ok {
			return a.keyObjectHandle(data, ctx)
		}
		if format.IsString() && format.String() == "jwk" {
			if err := errors.ValidateObject(a.r, data, "key.key", 0); err != nil {
				return js.Value{}, err
			}
			return a.keyObjectHandleFromJwk(data, ctx)
		}
		if ok, err := a.isStringOrBuffer(data); err != nil {
			return js.Value{}, err
		} else if !ok {
			return js.Value{}, errors.ArgType(a.r, "key.key", keyTypes(ctx != kCreatePrivate, false), data)
		}
		isPublic := js.Value{}
		if wantPrivate {
			isPublic = a.val(false)
		}
		enc, err := a.parseKeyEncoding(key, js.Value{}, isPublic, "")
		if err != nil {
			return js.Value{}, err
		}
		if !enc.passphrase.IsUndefined() {
			return js.Value{}, a.unsupported("encrypted private keys")
		}
		buf, err := a.arrayBufferOrView(data, "key", encoding)
		if err != nil {
			return js.Value{}, err
		}
		if buf, err = a.toParseable(buf); err != nil {
			return js.Value{}, err
		}
		return a.call("keyParse", buf, enc.format, enc.typ, a.val(wantPrivate))
	}
	return js.Value{}, errors.ArgType(a.r, "key", keyTypes(ctx != kCreatePrivate, false), key)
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
	if t.IsString() && t.String() == "private" {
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
		if !ke.priv.cipher.IsNullish() {
			return ke, a.unsupported("encrypted private keys")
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
	case "rsa":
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
		return enc, []js.Value{typ, ml, pe, a.val("")}, nil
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
		if !pe.IsNullish() && !(pe.IsString() && pe.String() == "named") {
			if pe.IsString() && pe.String() == "explicit" {
				return enc, nil, a.unsupported("explicit EC parameters")
			}
			return enc, nil, errors.ArgValue(a.r, "options.paramEncoding", pe, "is invalid")
		}
		if !slices.Contains(curves, curve.String()) && !slices.Contains([]string{"P-256", "P-384", "P-521"}, curve.String()) {
			return enc, nil, a.coded("TypeError", "ERR_CRYPTO_INVALID_CURVE", "Invalid EC curve name")
		}
		return enc, []js.Value{typ, a.val(0), a.val(0), curve}, nil
	case "ed25519", "x25519":
		return enc, []js.Value{typ, a.val(0), a.val(0), a.val("")}, nil
	case "rsa-pss", "dsa", "ed448", "x448", "dh":
		return enc, nil, a.unsupported("generating " + t + " keys")
	}
	return enc, nil, errors.ArgValue(a.r, "type", typ, "must be a supported key type")
}

var curves = []string{"prime256v1", "secp384r1", "secp521r1"}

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

func (a *api) generateKeyPairSync(c js.FunctionCall) (js.Value, error) {
	enc, args, err := a.keygenParams(c.Argument(0), c.Argument(1))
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
	if err != nil {
		return js.Value{}, err
	}
	enc.pub, enc.priv = enc.pub.keep(), enc.priv.keep()
	cb = cb.Keep()
	done, err := a.r.NewFunction("", func(dc js.FunctionCall) (js.Value, error) {
		if e := dc.Argument(0); e.ToBoolean() {
			return js.Value{}, callFn(cb, js.Value{}, e)
		}
		pub, priv, err := a.keygenResult(enc, dc.Argument(1))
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

func (a *api) generateKeySync(c js.FunctionCall) (js.Value, error) {
	typ, options := c.Argument(0), c.Argument(1)
	if err := errors.ValidateString(a.r, typ, "type"); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	length, err := options.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	switch typ.String() {
	case "hmac":
		if err := errors.ValidateIntegerIn(a.r, length, "options.length", 8, math.MaxInt32); err != nil {
			return js.Value{}, err
		}
	case "aes":
		if err := a.validateOneOf(length, "options.length", a.val(128), a.val(192), a.val(256)); err != nil {
			return js.Value{}, err
		}
	default:
		return js.Value{}, errors.ArgValue(a.r, "type", typ, "must be a supported key type")
	}
	n, _ := length.ToNumber()
	buf, err := a.randomBytes(js.FunctionCall{Arguments: []js.Value{a.val(math.Floor(n / 8))}})
	if err != nil {
		return js.Value{}, err
	}
	return a.createSecretKeyFrom(buf, js.Value{})
}

func (a *api) generateKey(c js.FunctionCall) (js.Value, error) {
	cb := c.Argument(2)
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	key, err := a.generateKeySync(c)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.nextTick(cb, a.null(), key)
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
	if v.IsString() && (v.String() == "der" || v.String() == "ieee-p1363") {
		return v, nil
	}
	return js.Value{}, errors.ArgValue(a.r, "options.dsaEncoding", v, "is invalid")
}

func orZero(a *api, v js.Value) js.Value {
	if v.IsNullish() {
		return a.val(0)
	}
	return v
}

// signState is a Sign's or a Verify's this[kHandle]: its algorithm and the data so far.
type signState struct {
	algorithm string
	data      []byte
}

func (a *api) initSign(this js.Value, args []js.Value) error {
	algorithm := arg(args, 0)
	if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
		return err
	}
	if lookupDigest(algorithm.String()) == nil {
		return a.coded("TypeError", "ERR_CRYPTO_INVALID_DIGEST", "Invalid digest")
	}
	h, err := a.b.newHandle(&signState{algorithm: algorithm.String()})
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
	s.data = append(s.data, p...)
	return c.This, nil
}

func (a *api) signSign(c js.FunctionCall) (js.Value, error) {
	options, encoding := c.Argument(0), c.Argument(1)
	if !options.ToBoolean() {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_SIGN_KEY_REQUIRED", "No key provided to sign")
	}
	key, err := a.prepareAsymmetricKey(options, kConsumePrivate)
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
	s, err := a.signState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	data, err := a.b.buf(s.data)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := a.call("sign", key, data, a.val(s.algorithm), orZero(a, padding), saltLength, dsa)
	if err != nil {
		return js.Value{}, err
	}
	if encoding.ToBoolean() && !(encoding.IsString() && encoding.String() == "buffer") {
		return a.toStringIn(ret, encoding)
	}
	return ret, nil
}

func (a *api) verifyVerify(c js.FunctionCall) (js.Value, error) {
	options, signature, sigEncoding := c.Argument(0), c.Argument(1), c.Argument(2)
	key, err := a.prepareAsymmetricKey(options, kConsumePublic)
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
	s, err := a.signState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	data, err := a.b.buf(s.data)
	if err != nil {
		return js.Value{}, err
	}
	return a.call("verify", key, data, signature, a.val(s.algorithm), orZero(a, padding), saltLength, dsa)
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
	h, err := a.prepareAsymmetricKey(key, kConsumePrivate)
	if err != nil {
		return js.Value{}, err
	}
	if algorithm, err = a.oneShotDigest(algorithm); err != nil {
		return js.Value{}, err
	}
	args := []js.Value{h, data, algorithm, orZero(a, padding), saltLength, dsa}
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
	h, err := a.prepareAsymmetricKey(key, kConsumePublic)
	if err != nil {
		return js.Value{}, err
	}
	if algorithm, err = a.oneShotDigest(algorithm); err != nil {
		return js.Value{}, err
	}
	args := []js.Value{h, data, signature, algorithm, orZero(a, padding), saltLength, dsa}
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

// ── lists ───────────────────────────────────────────────────────────────────────────────────────

func (a *api) getHashes(js.FunctionCall) (js.Value, error) {
	names := slices.Clone(hashNames)
	sort.Strings(names)
	return a.r.ToValue(names)
}

func (a *api) getCiphers(js.FunctionCall) (js.Value, error) { return a.call("cipherNames") }

func (a *api) getCurves(js.FunctionCall) (js.Value, error) { return a.r.ToValue(curves) }
