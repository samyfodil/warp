package crypto

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// defaultCipherList is lib/crypto.js's accessor on constants: --tls-cipher-list, read when first
// asked for. Reading or writing it leaves a plain data property.
func defaultCipherList(r *js.Runtime, consts js.Value) error {
	settle := func(c js.FunctionCall, v js.Value) error {
		return c.This.DefineDataProperty("defaultCipherList", v, true, true, true)
	}
	get, err := r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
		v, err := r.ToValue(builtin.OptionValue("--tls-cipher-list"))
		if err != nil {
			return js.Value{}, err
		}
		return v, settle(c, v)
	})
	if err != nil {
		return err
	}
	set, err := r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, settle(c, c.Argument(0))
	})
	if err != nil {
		return err
	}
	return consts.DefineAccessorProperty("defaultCipherList", get, set, true, true)
}

// An export is a function of node's lib/crypto.js: a function declaration (constructible, with a
// prototype) of its name or of exportNames', or one of arrowExports, an arrow function or a
// binding's method, which has neither and no name; with no fn, internal/crypto/util's of its name.
type export struct {
	name   string
	length int
	fn     js.Func
}

var (
	exportNames  = map[string]string{"sign": "signOneShot", "verify": "verifyOneShot"}
	arrowExports = map[string]bool{"getCiphers": true, "getCurves": true, "getHashes": true, "privateDecrypt": true,
		"privateEncrypt": true, "publicDecrypt": true, "publicEncrypt": true, "timingSafeEqual": true}
)

// newInstance is a createX(...) factory: new ctor(...args).
func (a *api) newInstance(ctor *js.Value) js.Func {
	return func(c js.FunctionCall) (js.Value, error) { return a.r.New(*ctor, c.Arguments...) }
}

// extend makes the class ctor inherit from super, as ObjectSetPrototypeOf does to it and its
// prototype.
func extend(ctor, proto, super js.Value) error {
	sp, err := super.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(sp); err != nil {
		return err
	}
	return ctor.SetPrototype(super)
}

func (a *api) installClasses() error {
	lazy, err := builtin.Require(a.r, "internal/streams/lazy_transform")
	if err != nil {
		return err
	}
	stream, err := builtin.Require(a.r, "stream")
	if err != nil {
		return err
	}
	writable, err := stream.Get("Writable")
	if err != nil {
		return err
	}
	a.writable = writable.Keep()
	transform, err := a.r.NewScopedMethod("_transform", 3, a.hashTransform)
	if err != nil {
		return err
	}
	flush, err := a.r.NewScopedMethod("_flush", 1, a.hashFlush)
	if err != nil {
		return err
	}
	var proto js.Value
	if a.hash, proto, err = a.fnClass("Hash", 2, a.initHash); err != nil {
		return err
	}
	if err := extend(a.hash, proto, lazy); err != nil {
		return err
	}
	if err := a.method(proto, "copy", 1, a.hashCopy); err != nil {
		return err
	}
	if err := proto.Set("_transform", transform); err != nil {
		return err
	}
	if err := proto.Set("_flush", flush); err != nil {
		return err
	}
	update, err := a.r.NewScopedMethod("update", 2, a.hashUpdate)
	if err != nil {
		return err
	}
	if err := proto.Set("update", update); err != nil {
		return err
	}
	if err := a.method(proto, "digest", 1, a.hashDigest); err != nil {
		return err
	}
	if a.hmac, proto, err = a.fnClass("Hmac", 3, a.initHmac); err != nil {
		return err
	}
	if err := extend(a.hmac, proto, lazy); err != nil {
		return err
	}
	if err := proto.Set("update", update); err != nil {
		return err
	}
	if err := a.method(proto, "digest", 1, a.hmacDigest); err != nil {
		return err
	}
	if err := proto.Set("_flush", flush); err != nil {
		return err
	}
	if err := proto.Set("_transform", transform); err != nil {
		return err
	}

	var cproto, dproto js.Value
	if a.cipheriv, cproto, err = a.fnClass("Cipheriv", 4, a.initCipher(false)); err != nil {
		return err
	}
	if a.decipheriv, dproto, err = a.fnClass("Decipheriv", 4, a.initCipher(true)); err != nil {
		return err
	}
	if err := extend(a.cipheriv, cproto, lazy); err != nil {
		return err
	}
	if err := extend(a.decipheriv, dproto, lazy); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"_transform", 3, a.cipherTransform}, {"_flush", 1, a.cipherFlush}, {"update", 3, a.cipherUpdate},
		{"final", 1, a.cipherFinal}, {"setAutoPadding", 1, a.setAutoPadding},
	} {
		f, err := a.r.NewScopedMethod(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		for _, p := range []js.Value{cproto, dproto} {
			if err := p.Set(m.name, f); err != nil {
				return err
			}
		}
	}
	if err := a.method(cproto, "getAuthTag", 0, a.getAuthTag); err != nil {
		return err
	}
	if err := a.method(dproto, "setAuthTag", 2, a.setAuthTag); err != nil {
		return err
	}
	setAAD, err := a.r.NewScopedMethod("setAAD", 2, a.setAAD)
	if err != nil {
		return err
	}
	for _, p := range []js.Value{cproto, dproto} {
		if err := p.Set("setAAD", setAAD); err != nil {
			return err
		}
	}

	if a.sign, proto, err = a.fnClass("Sign", 2, a.initSign); err != nil {
		return err
	}
	if err := extend(a.sign, proto, writable); err != nil {
		return err
	}
	write, err := a.r.NewScopedMethod("_write", 3, a.signWrite)
	if err != nil {
		return err
	}
	if err := proto.Set("_write", write); err != nil {
		return err
	}
	signUpdate, err := a.r.NewScopedMethod("update", 2, a.signUpdate)
	if err != nil {
		return err
	}
	if err := proto.Set("update", signUpdate); err != nil {
		return err
	}
	if err := a.method(proto, "sign", 2, a.signSign); err != nil {
		return err
	}
	if a.verify, proto, err = a.fnClass("Verify", 2, a.initSign); err != nil {
		return err
	}
	if err := extend(a.verify, proto, writable); err != nil {
		return err
	}
	if err := proto.Set("_write", write); err != nil {
		return err
	}
	if err := proto.Set("update", signUpdate); err != nil {
		return err
	}
	return a.method(proto, "verify", 3, a.verifyVerify)
}

func (a *api) exportList() []export {
	return []export{
		{"createCipheriv", 4, a.newInstance(&a.cipheriv)},
		{"createDecipheriv", 4, a.newInstance(&a.decipheriv)},
		{"createHash", 2, a.newInstance(&a.hash)},
		{"createHmac", 3, a.newInstance(&a.hmac)},
		{"createPrivateKey", 1, a.createPrivateKey},
		{"createPublicKey", 1, a.createPublicKey},
		{"createSecretKey", 2, a.createSecretKey},
		{"createSign", 2, a.newInstance(&a.sign)},
		{"createVerify", 2, a.newInstance(&a.verify)},
		{"getCiphers", 0, nil},
		{"getCipherInfo", 2, a.getCipherInfo},
		{"getCurves", 0, nil},
		{"getHashes", 0, nil},
		{"hkdf", 6, a.hkdf},
		{"hkdfSync", 5, a.hkdfSync},
		{"pbkdf2", 6, a.pbkdf2},
		{"pbkdf2Sync", 5, a.pbkdf2Sync},
		{"generateKeyPair", 3, a.generateKeyPair},
		{"generateKeyPairSync", 2, a.generateKeyPairSync},
		{"generateKey", 3, a.generateKey},
		{"generateKeySync", 2, a.generateKeySync},
		{"privateDecrypt", 2, a.privateDecrypt},
		{"privateEncrypt", 2, a.rsaFunction("privateEncrypt", rsaPKCS1Padding, true)},
		{"publicDecrypt", 2, a.rsaFunction("publicDecrypt", rsaPKCS1Padding, false)},
		{"publicEncrypt", 2, a.rsaFunction("publicEncrypt", rsaPKCS1OAEP, false)},
		{"randomBytes", 2, a.randomBytes},
		{"randomFill", 4, a.randomFill},
		{"randomFillSync", 1, a.randomFillSync},
		{"randomInt", 3, a.randomInt},
		{"randomUUID", 1, a.randomUUID},
		{"scrypt", 4, a.scrypt},
		{"scryptSync", 3, a.scryptSync},
		{"sign", 4, a.signOneShot},
		{"setEngine", 2, nil},
		{"timingSafeEqual", 0, a.timingSafeEqual},
		{"getFips", 0, func(js.FunctionCall) (js.Value, error) { return a.val(0), nil }},
		{"verify", 5, a.verifyOneShot},
		{"hash", 2, a.hashOneShot},
	}
}

func (a *api) lazyWebCrypto() (js.Value, error) {
	if !a.webcrypto.IsObject() {
		w, err := a.call("webcrypto")
		if err != nil {
			return js.Value{}, err
		}
		a.webcrypto = w.Keep()
	}
	return a.webcrypto.Get("crypto")
}

// build installs the crypto exports on exports.
func (a *api) build(exports js.Value) error {
	r := a.r
	buf, err := require.Require(r, "buffer")
	if err != nil {
		return err
	}
	if a.bufferCtor, err = buf.Get("Buffer"); err != nil {
		return err
	}
	a.bufferCtor = a.bufferCtor.Keep()
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&a.kState, "kState"}, {&a.kFinalized, "kFinalized"}, {&a.kKeyType, "kKeyType"}} {
		s, err := r.NewSymbol(p.name)
		if err != nil {
			return err
		}
		*p.dst = s.Keep()
	}
	if err := a.installClasses(); err != nil {
		return err
	}
	if err := a.installKeyObjects(); err != nil {
		return err
	}
	for _, e := range a.exportList() {
		var f js.Value
		if e.fn == nil {
			f, err = a.u.exports.Get(e.name)
		} else if arrowExports[e.name] {
			f, err = r.NewScopedMethod("", e.length, e.fn)
		} else {
			name := e.name
			if n, ok := exportNames[name]; ok {
				name = n
			}
			f, err = goutil.ScopedFunction(r, name, e.length, e.fn)
		}
		if err != nil {
			return err
		}
		if err := exports.Set(e.name, f); err != nil {
			return err
		}
	}
	for _, kv := range []struct {
		name string
		v    js.Value
	}{{"Cipheriv", a.cipheriv}, {"Decipheriv", a.decipheriv}, {"Hash", a.hash}, {"Hmac", a.hmac},
		{"KeyObject", a.keyObject}, {"Sign", a.sign}, {"Verify", a.verify}} {
		v := kv.v
		// lib/crypto.js exports Hash and Hmac through deprecate (DEP0179, DEP0181).
		if code, ok := map[string]string{"Hash": "DEP0179", "Hmac": "DEP0181"}[kv.name]; ok {
			if v, err = nutil.Deprecate(r, v, a.val("crypto."+kv.name+" constructor is deprecated."), a.val(code)); err != nil {
				return err
			}
		}
		if err := exports.Set(kv.name, v); err != nil {
			return err
		}
	}
	// X509Certificate's place in node's order; internal/crypto/x509 needs the keys build makes, so
	// its value comes once build is done.
	if err := exports.Set("X509Certificate", js.Value{}); err != nil {
		return err
	}
	heap, err := a.u.exports.Get("secureHeapUsed")
	if err != nil {
		return err
	}
	if err := exports.Set("secureHeapUsed", heap); err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "constants")
	if err != nil {
		return err
	}
	consts, err := binding.Get("crypto")
	if err != nil {
		return err
	}
	if err := defaultCipherList(r, consts); err != nil {
		return err
	}
	if err := exports.DefineDataProperty("constants", consts, false, true, false); err != nil {
		return err
	}
	webcrypto, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return a.lazyWebCrypto() })
	if err != nil {
		return err
	}
	subtle, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) {
		c, err := a.lazyWebCrypto()
		if err != nil {
			return js.Value{}, err
		}
		return c.Get("subtle")
	})
	if err != nil {
		return err
	}
	getRandomValues, err := goutil.ScopedFunction(r, "getRandomValues", 1, func(c js.FunctionCall) (js.Value, error) {
		w, err := a.lazyWebCrypto()
		if err != nil {
			return js.Value{}, err
		}
		f, err := w.Get("getRandomValues")
		if err != nil {
			return js.Value{}, err
		}
		return f.Call(w, c.Argument(0))
	})
	if err != nil {
		return err
	}
	getGRV, err := r.NewScopedMethod("get", 0, func(js.FunctionCall) (js.Value, error) { return getRandomValues, nil })
	if err != nil {
		return err
	}
	getRandomValues = getRandomValues.Keep()
	for _, acc := range []struct {
		name string
		get  js.Value
	}{{"webcrypto", webcrypto}, {"subtle", subtle}, {"getRandomValues", getGRV}} {
		if err := exports.DefineAccessorProperty(acc.name, acc.get, js.Value{}, true, false); err != nil {
			return err
		}
	}
	var preds [2]js.Value
	for i, p := range []struct {
		name string
		line int
		test func(js.Value) (bool, error)
	}{{"isKeyObject", 731, a.isKeyObject}, {"isCryptoKey", 894, a.isCryptoKey}} {
		site := r.FrameSite(p.name, "node:internal/crypto/keys", p.line, 28)
		f, err := goutil.ScopedFunction(r, p.name, 1, func(c js.FunctionCall) (js.Value, error) {
			var ok bool
			err := r.InFrameOf(site, c.This, preds[i], func() error {
				var err error
				ok, err = p.test(c.Argument(0))
				return err
			})
			return r.Bool(ok), err
		})
		if err != nil {
			return err
		}
		preds[i] = f.Keep()
	}
	keys, err := r.NewObject()
	if err != nil {
		return err
	}
	webCryptoCtor := func(ctor func(*webCrypto) js.Value) func() (js.Value, error) {
		return func() (js.Value, error) {
			w, err := getWebCrypto(r)
			if err != nil {
				return js.Value{}, err
			}
			return ctor(w), nil
		}
	}
	fn := func(name string, length int, f js.Func) js.Value {
		v, err := goutil.ScopedFunction(r, name, length, f)
		if err != nil {
			return js.Value{}
		}
		return v
	}
	for _, e := range []struct {
		name string
		v    js.Value
		lazy func() (js.Value, error) // Web Crypto's, made when it is first used
	}{
		{name: "createSecretKey"}, {name: "createPublicKey"}, {name: "createPrivateKey"},
		{name: "KeyObject", v: a.keyObject},
		{name: "CryptoKey", lazy: webCryptoCtor(func(w *webCrypto) js.Value { return w.cryptoKeyCtor })},
		{name: "InternalCryptoKey", lazy: webCryptoCtor(func(w *webCrypto) js.Value { return w.internalKeyCtor })},
		{name: "parsePublicKeyEncoding", v: fn("parsePublicKeyEncoding", 3, a.parsePublicKeyEncodingCall)},
		{name: "parsePrivateKeyEncoding", v: fn("parsePrivateKeyEncoding", 3, a.parsePrivateKeyEncodingCall)},
		{name: "parseKeyEncoding", v: fn("parseKeyEncoding", 4, a.parseKeyEncodingCall)},
		{name: "preparePrivateKey", v: fn("preparePrivateKey", 1, a.prepareKeyCall("preparePrivateKey", 667, kConsumePrivate))},
		{name: "preparePublicOrPrivateKey", v: fn("preparePublicOrPrivateKey", 1,
			a.prepareKeyCall("preparePublicOrPrivateKey", 671, kConsumePublic))},
		{name: "prepareSecretKey", v: fn("prepareSecretKey", 2, a.prepareSecretKeyCall)},
		{name: "SecretKeyObject", v: a.secretKey}, {name: "PublicKeyObject", v: a.publicKey},
		{name: "PrivateKeyObject", v: a.privateKey},
		{name: "isKeyObject", v: preds[0]}, {name: "isCryptoKey", v: preds[1]},
		{name: "importGenericSecretKey", v: fn("importGenericSecretKey", 5, a.importGenericSecretKey)},
	} {
		var err error
		switch {
		case e.lazy != nil:
			err = keys.SetLazyDataProperty(e.name, e.lazy, true)
		case e.v.Runtime() == nil:
			if e.v, err = exports.Get(e.name); err == nil {
				err = keys.Set(e.name, e.v)
			}
		default:
			err = keys.Set(e.name, e.v)
		}
		if err != nil {
			return err
		}
	}
	a.b.keys = keys.Keep()
	return nil
}
