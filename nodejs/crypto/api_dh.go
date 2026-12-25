package crypto

import (
	"encoding/hex"
	stderrors "errors"
	"math"
	"math/big"
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/ec"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// node's lib/internal/crypto/diffiehellman.js (DiffieHellman, DiffieHellmanGroup, ECDH,
// diffieHellman) over src/crypto/crypto_dh.cc's and crypto_ec.cc's handles, and the primes of
// lib/internal/crypto/random.js (generatePrime, checkPrime).

const dhGenerator = 2

// dhClasses are diffiehellman.js's classes, the prototypes of their handles (the binding's
// DiffieHellman, DiffieHellmanGroup and ECDH) and of the jobs a callback is called on.
type dhClasses struct {
	dh, group, ecdh   js.Value
	handles, jobs     map[string]js.Value
	verifyErrorGetter js.Value
	empty             js.Value // kEmptyObject
}

// bindingClass is a prototype whose constructor is a function named name, as the binding's
// classes' are.
func (a *api) bindingClass(name string) (js.Value, error) {
	ctor, err := goutil.ScopedFunction(a.r, name, 0, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.r.ThrowTypeError("Illegal constructor")
	})
	if err != nil {
		return js.Value{}, err
	}
	return ctor.Get("prototype")
}

func (a *api) dhHandleProto(name string) (js.Value, error) {
	if p, ok := a.dhc.handles[name]; ok {
		return p, nil
	}
	p, err := a.bindingClass(name)
	if err != nil {
		return js.Value{}, err
	}
	a.dhc.handles[name] = p.Keep()
	return p, nil
}

// jobObject is a new crypto job of class name (DHBitsJob, CheckPrimeJob...), the this its callback
// is called on.
func (a *api) jobObject(name string) (js.Value, error) {
	proto, ok := a.dhc.jobs[name]
	if !ok {
		p, err := a.bindingClass(name)
		if err != nil {
			return js.Value{}, err
		}
		proto = p.Keep()
		a.dhc.jobs[name] = proto
	}
	return a.r.NewObjectWithPrototype(proto)
}

// runJob is a crypto job: work off the loop (in place with no loop), then done on it with the job
// object.
func (a *api) runJob(name string, work func() (any, error), done func(job js.Value, res any, err error) error) error {
	job, err := a.jobObject(name)
	if err != nil {
		return err
	}
	job = job.Keep()
	var res any
	var werr error
	finish := func() error { return done(job, res, werr) }
	if loop := eventloop.Get(a.r); loop != nil {
		loop.RunAsyncErr(func() { res, werr = work() }, func(*js.Runtime) error { return loop.CallbackScope(finish) })
		return nil
	}
	res, werr = work()
	f, err := a.r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, finish() })
	if err != nil {
		return err
	}
	return a.r.QueueJob(f)
}

// dhEncode is diffiehellman.js's encode: buf as a string in encoding, unless it is falsy or
// 'buffer'.
func (a *api) dhEncode(buf, encoding js.Value) (js.Value, error) {
	if !encoding.ToBoolean() || encoding.EqualsString("buffer") {
		return buf, nil
	}
	return a.toStringIn(buf, encoding)
}

func (a *api) dhBytes(p []byte, encoding js.Value) (js.Value, error) {
	buf, err := a.b.buf(p)
	if err != nil {
		return js.Value{}, err
	}
	return a.dhEncode(buf, encoding)
}

// instanceClass is a constructor of diffiehellman.js's kind: `if (!(this instanceof C)) return new
// C(...)`.
func (a *api) instanceClass(name string, length int, init func(this js.Value, args []js.Value) error) (js.Value, js.Value, error) {
	var ctor js.Value
	c, err := a.r.NewScopedConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		if ok, err := a.r.InstanceOf(call.This, ctor); err != nil || !ok {
			if err != nil {
				return js.Value{}, err
			}
			return a.r.New(ctor, call.Arguments...)
		}
		return js.Value{}, init(call.This, call.Arguments)
	})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	ctor = c.Keep()
	if err := ctor.DefineDataProperty("length", a.val(length), false, false, true); err != nil {
		return js.Value{}, js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	return ctor, proto, err
}

func (a *api) installDH() error {
	a.dhc = &dhClasses{handles: map[string]js.Value{}, jobs: map[string]js.Value{}}
	empty, err := a.r.NewObjectWithPrototype(a.null())
	if err != nil {
		return err
	}
	a.dhc.empty = empty.Keep()
	getter, err := a.r.NewScopedMethod("verifyError", 0, func(c js.FunctionCall) (js.Value, error) {
		d, ok := a.r.HostData(c.This)
		s, ok2 := d.(*dhState)
		if !ok || !ok2 {
			return js.Value{}, a.r.ThrowTypeError("Illegal invocation")
		}
		return a.verifyError(s)
	})
	if err != nil {
		return err
	}
	a.dhc.verifyErrorGetter = getter.Keep()
	var dhProto, groupProto, ecdhProto js.Value
	if a.dhc.dh, dhProto, err = a.instanceClass("DiffieHellman", 4, a.initDH); err != nil {
		return err
	}
	if a.dhc.group, groupProto, err = a.instanceClass("DiffieHellmanGroup", 1, a.initDHGroup); err != nil {
		return err
	}
	if a.dhc.ecdh, ecdhProto, err = a.instanceClass("ECDH", 1, a.initECDH); err != nil {
		return err
	}
	shared := map[string]js.Value{}
	for _, m := range []struct {
		prop, name string
		length     int
		fn         js.Func
	}{
		{"generateKeys", "dhGenerateKeys", 1, a.dhGenerateKeys},
		{"computeSecret", "dhComputeSecret", 3, a.dhComputeSecret},
		{"getPrime", "dhGetPrime", 1, a.dhGetter(func(s *dhState) *big.Int { return s.p }, "p is null")},
		{"getGenerator", "dhGetGenerator", 1, a.dhGetter(func(s *dhState) *big.Int { return s.g }, "g is null")},
		{"getPublicKey", "dhGetPublicKey", 1, a.dhGetter(func(s *dhState) *big.Int { return s.pub },
			"No public key - did you forget to generate one?")},
		{"getPrivateKey", "dhGetPrivateKey", 1, a.dhGetPrivateKey},
	} {
		f, err := goutil.ScopedFunction(a.r, m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		shared[m.prop] = f
		for _, p := range []js.Value{groupProto, dhProto} {
			if err := p.Set(m.prop, f); err != nil {
				return err
			}
		}
	}
	for _, m := range []struct {
		name string
		fn   js.Func
	}{{"setPublicKey", a.dhSetPublicKey}, {"setPrivateKey", a.dhSetPrivateKey}} {
		f, err := goutil.ScopedFunction(a.r, m.name, 2, m.fn)
		if err != nil {
			return err
		}
		shared[m.name] = f
		if err := dhProto.Set(m.name, f); err != nil {
			return err
		}
	}
	for _, name := range []string{"computeSecret", "setPrivateKey", "setPublicKey", "getPrivateKey"} {
		if err := ecdhProto.Set(name, shared[name]); err != nil {
			return err
		}
	}
	for _, m := range []struct {
		name string
		fn   js.Func
	}{{"generateKeys", a.ecdhGenerateKeys}, {"getPublicKey", a.ecdhGetPublicKey}} {
		f, err := goutil.ScopedFunction(a.r, m.name, 2, m.fn)
		if err != nil {
			return err
		}
		if err := ecdhProto.Set(m.name, f); err != nil {
			return err
		}
	}
	convert, err := goutil.ScopedFunction(a.r, "convertKey", 5, a.ecdhConvertKey)
	if err != nil {
		return err
	}
	return a.dhc.ecdh.Set("convertKey", convert)
}

// verifyError is the handle's verifyError: DHPointer::check, under ClearErrorOnReturn as all of
// ncrypto's DHPointer is.
func (a *api) verifyError(s *dhState) (js.Value, error) {
	a.b.q.clear()
	codes, err := s.check(a.b.rnd)
	if stderrors.Is(err, errDHCheck) {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_OPERATION_FAILED", "Checking DH parameters failed")
	}
	if err != nil {
		return js.Value{}, err
	}
	return a.val(codes), nil
}

// dhInstall sets this[kHandle] to a handle of class over s, and this.verifyError.
func (a *api) dhInstall(this js.Value, class string, s *dhState) error {
	proto, err := a.dhHandleProto(class)
	if err != nil {
		return err
	}
	h, err := a.r.NewHostObject(proto, s)
	if err != nil {
		return err
	}
	if err := h.DefineAccessorProperty("verifyError", a.dhc.verifyErrorGetter, js.Value{}, true, false); err != nil {
		return err
	}
	if err := this.SetKey(a.kHandle, h); err != nil {
		return err
	}
	v, err := a.verifyError(s)
	if err != nil {
		return err
	}
	return this.DefineDataProperty("verifyError", v, false, true, false)
}

var dhSourceTypes = []string{"number", "string", "ArrayBuffer", "Buffer", "TypedArray", "DataView"}

func (a *api) isBufferLike(v js.Value) bool { return a.u.isAnyArrayBuffer(v) || v.IsArrayBufferView() }

func (a *api) initDH(this js.Value, args []js.Value) error {
	sizeOrKey, keyEncoding, generator, genEncoding := arg(args, 0), arg(args, 1), arg(args, 2), arg(args, 3)
	if !sizeOrKey.IsNumber() && !sizeOrKey.IsString() && !a.isBufferLike(sizeOrKey) {
		return errors.ArgType(a.r, "sizeOrKey", dhSourceTypes, sizeOrKey)
	}
	if sizeOrKey.IsNumber() {
		if err := errors.ValidateInt32(a.r, sizeOrKey, "sizeOrKey", math.MinInt32, math.MaxInt32); err != nil {
			return err
		}
	}
	if keyEncoding.ToBoolean() && !keyEncoding.EqualsString("buffer") {
		ok, err := a.isEncoding(keyEncoding)
		if err != nil {
			return err
		}
		if !ok {
			genEncoding, generator, keyEncoding = generator, keyEncoding, a.val(false)
		}
	}
	if !sizeOrKey.IsNumber() {
		var err error
		if sizeOrKey, err = a.toBuf(sizeOrKey, keyEncoding); err != nil {
			return err
		}
	}
	switch {
	case !generator.ToBoolean():
		generator = a.val(dhGenerator)
	case generator.IsNumber():
		if err := errors.ValidateInt32(a.r, generator, "generator", math.MinInt32, math.MaxInt32); err != nil {
			return err
		}
	case generator.IsString():
		var err error
		if generator, err = a.toBuf(generator, genEncoding); err != nil {
			return err
		}
	case !a.isBufferLike(generator):
		return errors.ArgType(a.r, "generator", dhSourceTypes, generator)
	}
	s, err := a.newDiffieHellman(sizeOrKey, generator)
	if err != nil {
		return err
	}
	return a.dhInstall(this, "DiffieHellman", s)
}

// newDiffieHellman is the binding's new DiffieHellman(sizeOrKey, generator) (crypto_dh.cc's New).
func (a *api) newDiffieHellman(sizeOrKey, generator js.Value) (*dhState, error) {
	badGenerator := func() error {
		return a.throwOpenSSL("error:02800065:Diffie-Hellman routines::bad generator")
	}
	if sizeOrKey.IsNumber() {
		bits, err := sizeOrKey.ToInt32()
		if err != nil {
			return nil, err
		}
		if bits < 2 {
			return nil, a.throwOpenSSL("error:0280007E:Diffie-Hellman routines::modulus too small")
		}
		if !generator.IsNumber() {
			return nil, a.coded("TypeError", "ERR_INVALID_ARG_TYPE", "Second argument must be an int32")
		}
		g, err := generator.ToInt32()
		if err != nil {
			return nil, err
		}
		if g < 2 {
			return nil, badGenerator()
		}
		s, err := generateDH(a.b.rnd, int(bits), int(g))
		if err != nil {
			// DHPointer::New leaves on the error queue what DH_generate_parameters_ex raised.
			if e, ok := stderrors.AsType[*ossl.Error](err); ok {
				a.b.q.leave(e.Errors()...)
			}
			return nil, a.coded("TypeError", "ERR_INVALID_ARG_VALUE", "Invalid DH parameters")
		}
		return s, nil
	}
	p, err := a.b.bytesOf(sizeOrKey)
	if err != nil {
		return nil, err
	}
	var g *big.Int
	if generator.IsNumber() {
		n, err := generator.ToInt32()
		if err != nil {
			return nil, err
		}
		if n < 2 {
			return nil, badGenerator()
		}
		g = big.NewInt(int64(n))
	} else {
		gb, err := a.b.bytesOf(generator)
		if err != nil {
			return nil, err
		}
		if g = new(big.Int).SetBytes(gb); word(g) < 2 {
			return nil, badGenerator()
		}
	}
	return newDH(new(big.Int).SetBytes(p), g), nil
}

func (a *api) initDHGroup(this js.Value, args []js.Value) error {
	name := arg(args, 0)
	if !name.IsString() {
		return a.coded("TypeError", "ERR_INVALID_ARG_TYPE", "Group name must be a string")
	}
	g := findDHGroup(name.String())
	if g == nil {
		return a.coded("Error", "ERR_CRYPTO_UNKNOWN_DH_GROUP", "Unknown DH group")
	}
	return a.dhInstall(this, "DiffieHellmanGroup", newDH(g.p, g.g))
}

func (a *api) initECDH(this js.Value, args []js.Value) error {
	curve := arg(args, 0)
	if err := errors.ValidateString(a.r, curve, "curve"); err != nil {
		return err
	}
	c, err := a.curveOf(curve.String(), "Failed to create key using named curve")
	if err != nil {
		return err
	}
	proto, err := a.dhHandleProto("ECDH")
	if err != nil {
		return err
	}
	h, err := a.r.NewHostObject(proto, &ecdhState{c: c})
	if err != nil {
		return err
	}
	return this.SetKey(a.kHandle, h)
}

// curveOf is the curve OBJ_sn2nid finds for name: ERR_CRYPTO_INVALID_CURVE for no object of that
// name, and failed for an object that is no curve.
func (a *api) curveOf(name, failed string) (*ec.Curve, error) {
	if !ossl.KnownShortName(name) {
		return nil, a.coded("TypeError", "ERR_CRYPTO_INVALID_CURVE", "Invalid EC curve name")
	}
	c := ec.ByName(name)
	if c == nil {
		return nil, a.coded("Error", "ERR_CRYPTO_OPERATION_FAILED", failed)
	}
	return c, nil
}

// dhHandle is this[kHandle]'s state: a *dhState or an *ecdhState.
func (a *api) dhHandle(this js.Value) (any, error) {
	h, err := this.GetKey(a.kHandle)
	if err != nil {
		return nil, err
	}
	d, ok := a.r.HostData(h)
	switch d.(type) {
	case *dhState, *ecdhState:
		if ok {
			return d, nil
		}
	}
	return nil, a.r.ThrowTypeError("Illegal invocation")
}

func (a *api) dhOf(this js.Value) (*dhState, error) {
	d, err := a.dhHandle(this)
	if err != nil {
		return nil, err
	}
	s, ok := d.(*dhState)
	if !ok {
		return nil, a.r.ThrowTypeError("Illegal invocation")
	}
	return s, nil
}

func (a *api) ecdhOf(this js.Value) (*ecdhState, error) {
	d, err := a.dhHandle(this)
	if err != nil {
		return nil, err
	}
	s, ok := d.(*ecdhState)
	if !ok {
		return nil, a.r.ThrowTypeError("Illegal invocation")
	}
	return s, nil
}

func (a *api) operationFailed(msg string) error {
	return a.coded("Error", "ERR_CRYPTO_OPERATION_FAILED", msg)
}

// dhKey is getArrayBufferOrView(key, 'key', encoding)'s bytes.
func (a *api) dhKey(key, encoding js.Value) ([]byte, error) {
	v, err := a.arrayBufferOrView(key, "key", encoding)
	if err != nil {
		return nil, err
	}
	return a.b.bytesOf(v)
}

func (a *api) dhGenerateKeys(c js.FunctionCall) (js.Value, error) {
	s, err := a.dhOf(c.This)
	if err != nil {
		return js.Value{}, err
	}
	a.b.q.clear()
	if err := s.generateKeys(a.b.rnd); err != nil || s.pub.Sign() == 0 {
		return js.Value{}, a.operationFailed("Key generation failed")
	}
	return a.dhBytes(s.pub.Bytes(), c.Argument(0))
}

func (a *api) dhComputeSecret(c js.FunctionCall) (js.Value, error) {
	key, err := a.dhKey(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.dhHandle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	var secret []byte
	switch s := h.(type) {
	case *dhState:
		a.b.q.clear()
		peer := new(big.Int).SetBytes(key)
		codes, err := s.checkPublicKey(peer)
		switch {
		case err != nil:
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYTYPE", "Unspecified validation error")
		case codes&dhCheckPubkeyTooSmall != 0:
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYLEN", "Supplied key is too small")
		case codes&dhCheckPubkeyTooLarge != 0:
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYLEN", "Supplied key is too large")
		case codes != 0:
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYTYPE", "Unspecified validation error")
		}
		secret = s.computeSecret(peer)
	case *ecdhState:
		if !s.checkKey() {
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYPAIR", "Invalid key pair")
		}
		peer, err := s.c.Decode(key)
		if err != nil {
			return js.Value{}, a.coded("Error", "ERR_CRYPTO_ECDH_INVALID_PUBLIC_KEY", "Public key is not valid for specified curve")
		}
		if s.priv == nil {
			return js.Value{}, a.operationFailed("Failed to compute ECDH key")
		}
		if secret, err = s.sharedX(peer); err != nil {
			return js.Value{}, a.operationFailed("Failed to compute ECDH key")
		}
	}
	return a.dhBytes(secret, c.Argument(2))
}

func (a *api) dhGetter(field func(*dhState) *big.Int, missing string) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		s, err := a.dhOf(c.This)
		if err != nil {
			return js.Value{}, err
		}
		n := field(s)
		if n == nil || n.Sign() == 0 {
			return js.Value{}, a.coded("Error", "ERR_CRYPTO_INVALID_STATE", missing)
		}
		return a.dhBytes(n.Bytes(), c.Argument(0))
	}
}

func (a *api) dhGetPrivateKey(c js.FunctionCall) (js.Value, error) {
	h, err := a.dhHandle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	var k *big.Int
	switch s := h.(type) {
	case *dhState:
		if s.priv == nil || s.priv.Sign() == 0 {
			return js.Value{}, a.coded("Error", "ERR_CRYPTO_INVALID_STATE", "No private key - did you forget to generate one?")
		}
		k = s.priv
	case *ecdhState:
		if s.priv == nil {
			return js.Value{}, a.operationFailed("Failed to get ECDH private key")
		}
		k = s.priv
	}
	return a.dhBytes(k.Bytes(), c.Argument(0))
}

func (a *api) dhSetPublicKey(c js.FunctionCall) (js.Value, error) {
	key, err := a.dhKey(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.dhHandle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	switch s := h.(type) {
	case *dhState:
		s.pub = new(big.Int).SetBytes(key)
	case *ecdhState:
		pt, err := s.c.Decode(key)
		if err != nil {
			return js.Value{}, a.operationFailed("Failed to convert Buffer to EC_POINT")
		}
		s.pub = &pt
	}
	return c.This, nil
}

func (a *api) dhSetPrivateKey(c js.FunctionCall) (js.Value, error) {
	key, err := a.dhKey(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.dhHandle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	k := new(big.Int).SetBytes(key)
	switch s := h.(type) {
	case *dhState:
		s.priv = k
	case *ecdhState:
		if !s.validPrivate(k) {
			return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYTYPE", "Private key is not valid for specified curve.")
		}
		key, err := ossl.NewECPrivateKey(ossl.NamedGroup(s.c, false), k)
		if err != nil {
			return js.Value{}, a.operationFailed("Failed to generate ECDH public key")
		}
		s.priv, s.pub = k, &key.Point
	}
	return c.This, nil
}

// pointFormat is diffiehellman.js's getFormat.
func (a *api) pointFormat(format js.Value) (int, error) {
	if format.ToBoolean() {
		switch {
		case format.EqualsString("compressed"):
			return ec.Compressed, nil
		case format.EqualsString("hybrid"):
			return ec.Hybrid, nil
		case !format.EqualsString("uncompressed"):
			s, err := format.ToString()
			if err != nil {
				return 0, err
			}
			return 0, a.coded("TypeError", "ERR_CRYPTO_ECDH_INVALID_FORMAT", "Invalid ECDH format: "+s)
		}
	}
	return ec.Uncompressed, nil
}

func (a *api) ecdhGenerateKeys(c js.FunctionCall) (js.Value, error) {
	s, err := a.ecdhOf(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if err := s.generateKeys(a.b.rnd); err != nil {
		return js.Value{}, a.operationFailed("Failed to generate key")
	}
	get, err := c.This.Get("getPublicKey")
	if err != nil {
		return js.Value{}, err
	}
	return get.Call(c.This, c.Argument(0), c.Argument(1))
}

func (a *api) ecdhGetPublicKey(c js.FunctionCall) (js.Value, error) {
	form, err := a.pointFormat(c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	s, err := a.ecdhOf(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if s.pub == nil {
		return js.Value{}, a.operationFailed("Failed to get ECDH public key")
	}
	return a.dhBytes(s.c.Encode(*s.pub, form), c.Argument(0))
}

func (a *api) ecdhConvertKey(c js.FunctionCall) (js.Value, error) {
	key, curve, inEnc, outEnc, format := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	if err := errors.ValidateString(a.r, curve, "curve"); err != nil {
		return js.Value{}, err
	}
	p, err := a.dhKey(key, inEnc)
	if err != nil {
		return js.Value{}, err
	}
	form, err := a.pointFormat(format)
	if err != nil {
		return js.Value{}, err
	}
	if len(p) == 0 {
		return a.dhEncode(a.val(""), outEnc)
	}
	cv, err := a.curveOf(curve.String(), "Failed to get EC_GROUP")
	if err != nil {
		return js.Value{}, err
	}
	pt, err := cv.Decode(p)
	if err != nil {
		return js.Value{}, a.operationFailed("Failed to convert Buffer to EC_POINT")
	}
	return a.dhBytes(cv.Encode(pt, form), outEnc)
}

// ── diffieHellman ───────────────────────────────────────────────────────────────────────────────

var dhKeyTypes = map[string]bool{"dh": true, "ec": true, "x448": true, "x25519": true}

const (
	errMismatchingDomain = opensslPlain("error:1C8000CB:Provider routines::mismatching domain parameters")
	errFailedDerivation  = opensslPlain("error:1C8000A4:Provider routines::failed during derivation")
)

// dhStateless is DHPointer::stateless: EVP_PKEY_derive between priv and peer, which under fips=yes
// finds no provider with the key type's key exchange.
func dhStateless(priv, peer *keyData, fips bool) ([]byte, error) {
	if fips {
		return nil, osslRaised{errNoKeytypeOp.String()}
	}
	if p, ok := priv.priv.(*ossl.DHPrivateKey); ok {
		pp, ok := peer.pub.(*ossl.DHPublicKey)
		if !ok {
			return nil, errFailedDerivation
		}
		return dhAgree(p, pp)
	}
	if p, ok := priv.priv.(*ossl.ECPrivateKey); ok {
		if pp, ok := peer.pub.(*ossl.ECPublicKey); ok && !ossl.SameCurve(p.Group.Curve, pp.Group.Curve) {
			return nil, errMismatchingDomain
		}
	}
	s, err := sharedSecret(priv, peer)
	if err != nil {
		return nil, errFailedDerivation
	}
	return s, nil
}

func (a *api) keyObjectData(key js.Value) (*keyData, error) {
	h, err := key.GetKey(a.kHandle)
	if err != nil {
		return nil, err
	}
	d, ok := a.r.HostData(h)
	k, ok2 := d.(*keyData)
	if !ok || !ok2 {
		return nil, a.r.ThrowTypeError("Invalid handle")
	}
	return k, nil
}

func (a *api) diffieHellman(c js.FunctionCall) (js.Value, error) {
	options, callback := c.Argument(0), c.Argument(1)
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return js.Value{}, err
	}
	if !callback.IsUndefined() {
		if err := errors.ValidateFunction(a.r, callback, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	privateKey, err := options.Get("privateKey")
	if err != nil {
		return js.Value{}, err
	}
	publicKey, err := options.Get("publicKey")
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range []struct {
		name string
		v    js.Value
	}{{"options.privateKey", privateKey}, {"options.publicKey", publicKey}} {
		ok, err := a.r.InstanceOf(k.v, a.keyObject)
		if err != nil {
			return js.Value{}, err
		}
		if !ok {
			return js.Value{}, errors.ArgValue(a.r, k.name, k.v, "")
		}
	}
	privType, err := a.keyType(privateKey)
	if err != nil {
		return js.Value{}, err
	}
	if !privType.EqualsString("private") {
		return js.Value{}, a.invalidKeyObjectType(privType, "private")
	}
	pubType, err := a.keyType(publicKey)
	if err != nil {
		return js.Value{}, err
	}
	if !pubType.EqualsString("public") && !pubType.EqualsString("private") {
		return js.Value{}, a.invalidKeyObjectType(pubType, "private or public")
	}
	privAsym, err := privateKey.Get("asymmetricKeyType")
	if err != nil {
		return js.Value{}, err
	}
	pubAsym, err := publicKey.Get("asymmetricKeyType")
	if err != nil {
		return js.Value{}, err
	}
	if !privAsym.StrictEquals(pubAsym) || !dhKeyTypes[privAsym.String()] {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_INCOMPATIBLE_KEY",
			"Incompatible key types for Diffie-Hellman: "+privAsym.String()+" and "+pubAsym.String())
	}
	peer, err := a.keyObjectData(publicKey)
	if err != nil {
		return js.Value{}, err
	}
	priv, err := a.keyObjectData(privateKey)
	if err != nil {
		return js.Value{}, err
	}
	fips := defaultProperties(a.r).FIPS()
	if callback.IsUndefined() {
		a.b.syncJob()
		a.b.q.clear() // the job runs on this thread, under ClearErrorOnReturn
		secret, err := dhStateless(priv, peer, fips)
		if err != nil {
			return js.Value{}, a.throwCaptured(raisedMessages(err)...)
		}
		return a.b.buf(secret)
	}
	callback = callback.Keep()
	return js.Value{}, a.runJob("DHBitsJob", func() (any, error) { return dhStateless(priv, peer, fips) },
		func(job js.Value, res any, err error) error {
			if err != nil {
				e, err := a.b.errorValue(err)
				if err != nil {
					return err
				}
				_, err = callback.Call(job, e)
				return err
			}
			buf, err := a.b.buf(res.([]byte))
			if err != nil {
				return err
			}
			_, err = callback.Call(job, a.null(), buf)
			return err
		})
}

// ── generatePrime, checkPrime ───────────────────────────────────────────────────────────────────

var primeSourceTypes = []string{"ArrayBuffer", "TypedArray", "Buffer", "DataView", "bigint"}

// unsignedBigIntBytes is random.js's unsignedBigIntToBuffer: the bytes of a bigint, which must not
// be negative.
func (a *api) unsignedBigIntBytes(v js.Value, name string) ([]byte, error) {
	n := v.ToBigInt()
	if n.Sign() < 0 {
		return nil, errors.OutOfRange(a.r, name, ">= 0", v, false)
	}
	h := n.Text(16)
	if len(h)%2 == 1 {
		h = "0" + h
	}
	return hex.DecodeString(h)
}

// primeSource is the bytes of a bigint or buffer option (add, rem, candidate), ERR_INVALID_ARG_TYPE
// for anything else.
func (a *api) primeSource(v js.Value, name string) ([]byte, error) {
	if v.IsBigInt() {
		return a.unsignedBigIntBytes(v, name)
	}
	if !a.isBufferLike(v) {
		return nil, errors.ArgType(a.r, name, primeSourceTypes, v)
	}
	return a.b.bytesOf(v)
}

type primeJob struct {
	bits     int
	safe     bool
	add, rem *big.Int
	bigint   bool
}

// randomPrimeJob is createRandomPrimeJob and RandomPrimeTraits::AdditionalConfig.
func (a *api) randomPrimeJob(size, options js.Value) (*primeJob, error) {
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return nil, err
	}
	opt := func(name string, def js.Value) (js.Value, error) {
		v, err := options.Get(name)
		if err != nil || !v.IsUndefined() {
			return v, err
		}
		return def, nil
	}
	safe, err := opt("safe", a.val(false))
	if err != nil {
		return nil, err
	}
	bigint, err := opt("bigint", a.val(false))
	if err != nil {
		return nil, err
	}
	add, err := options.Get("add")
	if err != nil {
		return nil, err
	}
	rem, err := options.Get("rem")
	if err != nil {
		return nil, err
	}
	if err := errors.ValidateBoolean(a.r, safe, "options.safe"); err != nil {
		return nil, err
	}
	if err := errors.ValidateBoolean(a.r, bigint, "options.bigint"); err != nil {
		return nil, err
	}
	n, err := size.ToInt32()
	if err != nil {
		return nil, err
	}
	j := &primeJob{bits: int(n), safe: safe.ToBoolean(), bigint: bigint.ToBoolean()}
	for _, o := range []struct {
		v    js.Value
		name string
		dst  **big.Int
	}{{add, "options.add", &j.add}, {rem, "options.rem", &j.rem}} {
		if o.v.IsUndefined() {
			continue
		}
		p, err := a.primeSource(o.v, o.name)
		if err != nil {
			return nil, err
		}
		*o.dst = new(big.Int).SetBytes(p)
	}
	a.b.q.clear() // RandomPrimeTraits::AdditionalConfig runs under ClearErrorOnReturn
	if j.add != nil {
		if j.add.BitLen() > j.bits {
			return nil, a.coded("RangeError", "ERR_OUT_OF_RANGE", "invalid options.add")
		}
		if j.rem != nil && j.add.Cmp(j.rem) <= 0 {
			return nil, a.coded("RangeError", "ERR_OUT_OF_RANGE", "invalid options.rem")
		}
	}
	return j, nil
}

func (a *api) primeResult(j *primeJob, p *big.Int) (js.Value, error) {
	if j.bigint {
		return a.r.NewBigInt(p)
	}
	return a.r.NewArrayBuffer(p.Bytes())
}

func (a *api) generatePrimeSync(c js.FunctionCall) (js.Value, error) {
	size, options := c.Argument(0), c.Argument(1)
	if err := errors.ValidateInt32(a.r, size, "size", 1, math.MaxInt32); err != nil {
		return js.Value{}, err
	}
	if options.IsUndefined() {
		options = a.dhc.empty
	}
	j, err := a.randomPrimeJob(size, options)
	if err != nil {
		return js.Value{}, err
	}
	a.b.syncJob()
	p, err := generatePrime(a.b.rnd, j.bits, j.safe, j.add, j.rem)
	if err != nil {
		e, err := a.b.errorValue(err)
		return js.Value{}, errors.Throw(e, err)
	}
	return a.primeResult(j, p)
}

func (a *api) generatePrime(c js.FunctionCall) (js.Value, error) {
	size, options, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	if err := errors.ValidateInt32(a.r, size, "size", 1, math.MaxInt32); err != nil {
		return js.Value{}, err
	}
	if options.IsFunction() {
		callback, options = options, a.dhc.empty
	}
	if err := errors.ValidateFunction(a.r, callback, "callback"); err != nil {
		return js.Value{}, err
	}
	j, err := a.randomPrimeJob(size, options)
	if err != nil {
		return js.Value{}, err
	}
	callback = callback.Keep()
	fips := defaultProperties(a.r).FIPS()
	return js.Value{}, a.runJob("RandomPrimeJob", func() (any, error) {
		if fips {
			// BN_generate_prime_ex2 asks RAND twice, its error then RAND's queued each time.
			return nil, append(slices.Clone(poolDRBGFailed), poolDRBGFailed...)
		}
		return generatePrime(a.b.rnd, j.bits, j.safe, j.add, j.rem)
	}, func(_ js.Value, res any, err error) error {
		if err != nil {
			e, err := a.b.errorValue(err)
			if err != nil {
				return err
			}
			_, err = callback.Call(js.Value{}, e)
			return err
		}
		v, err := a.primeResult(j, res.(*big.Int))
		if err != nil {
			return err
		}
		_, err = callback.Call(js.Value{}, js.Value{}, v)
		return err
	})
}

// primeCandidate is checkPrime's candidate: a bigint or a buffer.
func (a *api) primeCandidate(candidate js.Value) (*big.Int, error) {
	p, err := a.primeSource(candidate, "candidate")
	if err != nil {
		return nil, err
	}
	return new(big.Int).SetBytes(p), nil
}

func (a *api) primeChecks(options js.Value) (int, error) {
	if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
		return 0, err
	}
	checks, err := options.Get("checks")
	if err != nil {
		return 0, err
	}
	if checks.IsUndefined() {
		return 0, nil
	}
	if err := errors.ValidateInt32(a.r, checks, "options.checks", 0, math.MaxInt32); err != nil {
		return 0, err
	}
	n, err := checks.ToInt32()
	return int(n), err
}

func (a *api) checkPrimeSync(c js.FunctionCall) (js.Value, error) {
	candidate, options := c.Argument(0), c.Argument(1)
	w, err := a.primeCandidate(candidate)
	if err != nil {
		return js.Value{}, err
	}
	if options.IsUndefined() {
		options = a.dhc.empty
	}
	checks, err := a.primeChecks(options)
	if err != nil {
		return js.Value{}, err
	}
	a.b.syncJob()
	a.b.q.clear() // the job runs on this thread, under ClearErrorOnReturn
	ok, err := bnCheckPrime(a.b.rnd, w, checks, false)
	if err != nil {
		return js.Value{}, err
	}
	return a.r.Bool(ok), nil
}

func (a *api) checkPrime(c js.FunctionCall) (js.Value, error) {
	candidate, options, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	w, err := a.primeCandidate(candidate)
	if err != nil {
		return js.Value{}, err
	}
	if options.IsUndefined() {
		options = a.dhc.empty
	}
	if options.IsFunction() {
		callback, options = options, a.dhc.empty
	}
	if err := errors.ValidateFunction(a.r, callback, "callback"); err != nil {
		return js.Value{}, err
	}
	checks, err := a.primeChecks(options)
	if err != nil {
		return js.Value{}, err
	}
	callback = callback.Keep()
	fips := defaultProperties(a.r).FIPS()
	return js.Value{}, a.runJob("CheckPrimeJob", func() (any, error) {
		if fips {
			return nil, poolDRBGFailed
		}
		return bnCheckPrime(a.b.rnd, w, checks, false)
	},
		func(job js.Value, res any, err error) error {
			if err != nil {
				e, err := a.b.errorValue(err)
				if err != nil {
					return err
				}
				_, err = callback.Call(job, e)
				return err
			}
			_, err = callback.Call(job, js.Value{}, a.r.Bool(res.(bool)))
			return err
		})
}
