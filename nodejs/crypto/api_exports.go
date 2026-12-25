package crypto

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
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
		v, err := builtin.OptionJS(r, "--tls-cipher-list")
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

// randomBytesAliases are prng, pseudoRandomBytes and rng (getRandomBytesAlias): accessors that
// settle on the receiver as randomBytes, deprecated (DEP0115) under --pending-deprecation, or as
// what is assigned.
func (a *api) randomBytesAliases(exports js.Value) error {
	randomBytes, err := exports.Get("randomBytes")
	if err != nil {
		return err
	}
	randomBytes = randomBytes.Keep()
	for _, key := range []string{"prng", "pseudoRandomBytes", "rng"} {
		get, err := a.r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
			v := randomBytes
			if builtin.OptionBool(a.r, "--pending-deprecation") {
				var err error
				if v, err = nutil.Deprecate(a.r, v, a.val("crypto."+key+" is deprecated."), a.val("DEP0115")); err != nil {
					return js.Value{}, err
				}
			}
			return v, c.This.DefineDataProperty(key, v, true, false, true)
		})
		if err != nil {
			return err
		}
		set, err := a.r.NewScopedMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, c.This.DefineDataProperty(key, c.Argument(0), true, true, true)
		})
		if err != nil {
			return err
		}
		if err := exports.DefineAccessorProperty(key, get, set, false, true); err != nil {
			return err
		}
	}
	return nil
}

// fipsEnabled is ncrypto::isFipsEnabled, which runs under ClearErrorOnReturn.
func (a *api) fipsEnabled() bool {
	a.b.q.clear()
	return defaultProperties(a.r).FIPS()
}

// getFips is lib/crypto.js's getFips: the binding's getFipsCrypto, 1 when the default properties
// are fips=yes.
func (a *api) getFips(js.FunctionCall) (js.Value, error) {
	if a.fipsEnabled() {
		return a.val(1), nil
	}
	return a.val(0), nil
}

// setFips is lib/crypto.js's setFips(val): refused in a Worker, and under --force-fips for a
// false val. The binding's setFipsCrypto then is ncrypto::setFipsEnabled, which reports turning
// fips=yes off as a failure, since it then checks that fips=yes is on; nothing being queued, node
// throws an Error of "Ok".
func (a *api) setFips(c js.FunctionCall) (js.Value, error) {
	val := c.Argument(0)
	if builtin.OptionBool(a.r, "--force-fips") {
		if val.ToBoolean() {
			return js.Value{}, nil
		}
		return js.Value{}, nerrors.ThrowNew(a.r, "", "ERR_CRYPTO_FIPS_FORCED")
	}
	worker, err := builtin.Binding(a.r, "worker")
	if err != nil {
		return js.Value{}, err
	}
	owns, err := worker.Get("ownsProcessState")
	if err != nil {
		return js.Value{}, err
	}
	if !owns.ToBoolean() {
		return js.Value{}, nerrors.ThrowNew(a.r, "", "ERR_WORKER_UNSUPPORTED_OPERATION", "Calling crypto.setFips()")
	}
	enable := val.ToBoolean()
	if a.fipsEnabled() == enable {
		return js.Value{}, nil
	}
	defaultProperties(a.r).SetFIPS(enable)
	if enable {
		return js.Value{}, nil
	}
	return js.Value{}, nerrors.Throw(a.r.NewError("Error", "Ok"))
}

// fipsAccessor is lib/crypto.js's fips: getFips and setFips through deprecate, DEP0093.
func (a *api) fipsAccessor(exports js.Value) error {
	var fns [2]js.Value
	for i, name := range []string{"getFips", "setFips"} {
		f, err := exports.Get(name)
		if err != nil {
			return err
		}
		if fns[i], err = nutil.Deprecate(a.r, f, a.val("The crypto.fips is deprecated. Please use crypto."+name+"()"),
			a.val("DEP0093")); err != nil {
			return err
		}
	}
	return exports.DefineAccessorProperty("fips", fns[0], fns[1], false, false)
}

// An export is a function of node's lib/crypto.js: a function declaration (constructible, with a
// prototype) of its name or of exportNames', or one of arrowExports, an arrow function or a
// binding's method, which has neither and no name; with no fn, internal/crypto/util's of its name;
// with an alias, the export of that name.
type export struct {
	name   string
	length int
	fn     js.Func
	alias  string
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
		{name: "checkPrime", length: 1, fn: a.checkPrime},
		{name: "checkPrimeSync", length: 1, fn: a.checkPrimeSync},
		{name: "createCipheriv", length: 4, fn: a.newInstance(&a.cipheriv)},
		{name: "createDecipheriv", length: 4, fn: a.newInstance(&a.decipheriv)},
		{name: "createDiffieHellman", length: 4, fn: a.newInstance(&a.dhc.dh)},
		{name: "createDiffieHellmanGroup", length: 1, fn: a.newInstance(&a.dhc.group)},
		{name: "createECDH", length: 1, fn: a.newInstance(&a.dhc.ecdh)},
		{name: "createHash", length: 2, fn: a.newInstance(&a.hash)},
		{name: "createHmac", length: 3, fn: a.newInstance(&a.hmac)},
		{name: "createPrivateKey", length: 1, fn: a.createPrivateKey},
		{name: "createPublicKey", length: 1, fn: a.createPublicKey},
		{name: "createSecretKey", length: 2, fn: a.createSecretKey},
		{name: "createSign", length: 2, fn: a.newInstance(&a.sign)},
		{name: "createVerify", length: 2, fn: a.newInstance(&a.verify)},
		{name: "diffieHellman", length: 2, fn: a.diffieHellman},
		{name: "generatePrime", length: 3, fn: a.generatePrime},
		{name: "generatePrimeSync", length: 1, fn: a.generatePrimeSync},
		{name: "getCiphers"},
		{name: "getCipherInfo", length: 2, fn: a.getCipherInfo},
		{name: "getCurves"},
		{name: "getDiffieHellman", alias: "createDiffieHellmanGroup"},
		{name: "getHashes"},
		{name: "hkdf", length: 6, fn: a.hkdf},
		{name: "hkdfSync", length: 5, fn: a.hkdfSync},
		{name: "pbkdf2", length: 6, fn: a.pbkdf2},
		{name: "pbkdf2Sync", length: 5, fn: a.pbkdf2Sync},
		{name: "generateKeyPair", length: 3, fn: a.generateKeyPair},
		{name: "generateKeyPairSync", length: 2, fn: a.generateKeyPairSync},
		{name: "generateKey", length: 3, fn: a.generateKey},
		{name: "generateKeySync", length: 2, fn: a.generateKeySync},
		{name: "privateDecrypt", length: 2, fn: a.privateDecrypt},
		{name: "privateEncrypt", length: 2, fn: a.rsaFunction("privateEncrypt", rsaPKCS1Padding, true)},
		{name: "publicDecrypt", length: 2, fn: a.rsaFunction("publicDecrypt", rsaPKCS1Padding, false)},
		{name: "publicEncrypt", length: 2, fn: a.rsaFunction("publicEncrypt", rsaPKCS1OAEP, false)},
		{name: "randomBytes", length: 2, fn: a.randomBytes},
		{name: "randomFill", length: 4, fn: a.randomFill},
		{name: "randomFillSync", length: 1, fn: a.randomFillSync},
		{name: "randomInt", length: 3, fn: a.randomInt},
		{name: "randomUUID", length: 1, fn: a.randomUUID},
		{name: "scrypt", length: 4, fn: a.scrypt},
		{name: "scryptSync", length: 3, fn: a.scryptSync},
		{name: "sign", length: 4, fn: a.signOneShot},
		{name: "setEngine", length: 2},
		{name: "timingSafeEqual", fn: a.timingSafeEqual},
		{name: "getFips", fn: a.getFips},
		{name: "setFips", length: 1, fn: a.setFips},
		{name: "verify", length: 5, fn: a.verifyOneShot},
		{name: "hash", length: 2, fn: a.hashOneShot},
	}
}

// keygenPromisifyArgs names what generateKeyPair calls back with, which util.promisify resolves
// with as an object: keygen.js's customPromisifyArgs.
func (a *api) keygenPromisifyArgs(exports js.Value) error {
	util, err := builtin.Require(a.r, "internal/util")
	if err != nil {
		return err
	}
	key, err := util.Get("customPromisifyArgs")
	if err != nil {
		return err
	}
	f, err := exports.Get("generateKeyPair")
	if err != nil {
		return err
	}
	names, err := a.r.NewArray(a.val("publicKey"), a.val("privateKey"))
	if err != nil {
		return err
	}
	return f.DefineDataProperty(key, names, false, false, false)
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
	if err := a.installDH(); err != nil {
		return err
	}
	for _, e := range a.exportList() {
		var f js.Value
		switch {
		case e.alias != "":
			f, err = exports.Get(e.alias)
		case e.fn == nil:
			f, err = a.u.exports.Get(e.name)
		case arrowExports[e.name]:
			f, err = r.NewScopedMethod("", e.length, e.fn)
		default:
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
	if err := a.keygenPromisifyArgs(exports); err != nil {
		return err
	}
	cert, err := a.newCertificate()
	if err != nil {
		return err
	}
	// Cipher and Decipher are undefined: lib/crypto.js takes them from internal/crypto/cipher, which
	// exports neither.
	for _, kv := range []struct {
		name string
		v    js.Value
	}{{"Certificate", cert}, {"Cipher", js.Value{}}, {"Cipheriv", a.cipheriv}, {"Decipher", js.Value{}},
		{"Decipheriv", a.decipheriv}, {"DiffieHellman", a.dhc.dh},
		{"DiffieHellmanGroup", a.dhc.group}, {"ECDH", a.dhc.ecdh}, {"Hash", a.hash}, {"Hmac", a.hmac},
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
	if err := a.fipsAccessor(exports); err != nil {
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
	if err := a.randomBytesAliases(exports); err != nil {
		return err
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
