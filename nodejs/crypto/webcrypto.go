package crypto

import (
	"errors"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
)

// The Web Crypto API as node has it (lib/internal/crypto/webcrypto.js and the algorithm modules
// under it): Crypto, SubtleCrypto and CryptoKey, a CryptoKey wrapping one of the crypto module's
// KeyObjects as node's does, every operation of node's algorithms. Its methods are async as
// node's are: an argument error rejects; the operations node runs as crypto jobs run off the loop.

type webCrypto struct {
	r *js.Runtime
	b *binding

	cryptoClass, subtleClass *webidl.Class
	cryptoKeyCtor            js.Value
	cryptoKeyProto           js.Value
	internalKeyCtor          js.Value
	internalKeyProto         js.Value
	crypto, subtle           js.Value

	kKeyObject, kHandle, kAlgorithm, kExtractable, kKeyUsages js.Value

	isViewFn, typedArrayTag, isPrototypeOf   js.Value
	arrayBufferProto, sharedArrayBufferProto js.Value
	jsonStringify, jsonParse                 js.Value
	uint8ArrayCtor                           js.Value

	wf           *goutil.Frames      // node:internal/crypto/webidl
	converters   js.Value            // webidl.converters: the dictionaries' converters
	converterFns map[string]js.Value // the converters, by dictionary
}

type webCryptoKey struct{}

func getWebCrypto(r *js.Runtime) (*webCrypto, error) {
	if w, ok := r.Data(webCryptoKey{}).(*webCrypto); ok {
		return w, nil
	}
	b, err := moduleBinding(r)
	if err != nil {
		return nil, err
	}
	w := &webCrypto{r: r, b: b, wf: goutil.NewFrames(r, "node:internal/crypto/webidl")}
	r.SetData(webCryptoKey{}, w)
	if err := r.Unscoped(w.init); err != nil {
		r.SetData(webCryptoKey{}, nil)
		return nil, err
	}
	return w, nil
}

func (w *webCrypto) val(x any) js.Value {
	v, err := w.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (w *webCrypto) init() error {
	r := w.r
	if err := w.defineConverters(); err != nil {
		return err
	}
	path := func(p ...string) (js.Value, error) {
		v, err := r.Get(p[0])
		for _, k := range p[1:] {
			if err != nil {
				return js.Value{}, err
			}
			v, err = v.Get(k)
		}
		return v, err
	}
	for _, in := range []struct {
		dst *js.Value
		p   []string
	}{
		{&w.isViewFn, []string{"ArrayBuffer", "isView"}},
		{&w.isPrototypeOf, []string{"Object", "prototype", "isPrototypeOf"}},
		{&w.arrayBufferProto, []string{"ArrayBuffer", "prototype"}},
		{&w.jsonStringify, []string{"JSON", "stringify"}},
		{&w.jsonParse, []string{"JSON", "parse"}},
		{&w.uint8ArrayCtor, []string{"Uint8Array"}},
	} {
		v, err := path(in.p...)
		if err != nil {
			return err
		}
		*in.dst = v
	}
	var err error
	if sab, err := r.Get("SharedArrayBuffer"); err == nil && sab.IsFunction() {
		if w.sharedArrayBufferProto, err = sab.Get("prototype"); err != nil {
			return err
		}
	}
	if w.typedArrayTag, err = w.typedArrayTagGetter(); err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/crypto/util")
	if err != nil {
		return err
	}
	if w.kKeyObject, err = util.Get("kKeyObject"); err != nil {
		return err
	}
	if w.kHandle, err = util.Get("kHandle"); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&w.kAlgorithm, "kAlgorithm"}, {&w.kExtractable, "kExtractable"}, {&w.kKeyUsages, "kKeyUsages"}} {
		if *s.dst, err = r.NewSymbol(s.desc); err != nil {
			return err
		}
	}
	if err := w.defineCryptoKey(); err != nil {
		return err
	}
	return w.defineCrypto()
}

// ── errors ──────────────────────────────────────────────────────────────────────────────────────

// domException returns the error throwing node's lazyDOMException(msg, name), with cause when
// given.
func (w *webCrypto) domException(msg, name string, cause js.Value) error {
	e, err := w.newDOMException(msg, name, cause)
	if err != nil {
		return err
	}
	return w.r.Throw(e)
}

func (w *webCrypto) newDOMException(msg, name string, cause js.Value) (js.Value, error) {
	u, err := utilOf(w.r)
	if err != nil {
		return js.Value{}, err
	}
	return u.newDOMException(msg, name, cause)
}

func (w *webCrypto) coded(ctor, code, msg string) error {
	return webidl.Coded(w.r, ctor, code, "%s", msg)
}

func thrownValue(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) && ex.Value().Runtime() != nil {
		return ex.Value(), true
	}
	return js.Value{}, false
}

// ── promises and jobs ───────────────────────────────────────────────────────────────────────────

// async is an async function's completion: a promise resolved with v, or rejected with what err
// throws (an error that is no throw, an engine failure, is returned as it is).
func (w *webCrypto) async(v js.Value, err error) (js.Value, error) {
	p, perr := w.r.NewPendingPromise()
	if perr != nil {
		return js.Value{}, perr
	}
	if err != nil {
		x, ok := thrownValue(err)
		if !ok {
			return js.Value{}, err
		}
		return p, w.r.RejectPromise(p, x)
	}
	return p, w.r.ResolvePromise(p, v)
}

// codedError is a job failure node reports as one of its coded errors.
type codedError struct{ ctor, code, msg string }

func (e *codedError) Error() string { return e.msg }

// opFailed is the rejection of a crypto job that failed: node's onDone, an OperationError whose
// cause is the job's error.
func (w *webCrypto) opFailed(cause error) (js.Value, error) {
	var c js.Value
	var ce *codedError
	if x, ok := thrownValue(cause); ok {
		c = x
	} else if _, ok := errors.AsType[jobFailed](cause); ok {
		e, err := w.b.errorValue(cause)
		if err != nil {
			return js.Value{}, err
		}
		c = e
	} else if errors.As(cause, &ce) {
		e, err := w.r.NewError(ce.ctor, ce.msg)
		if err != nil {
			return js.Value{}, err
		}
		if err := e.Set("code", ce.code); err != nil {
			return js.Value{}, err
		}
		c = e
	} else {
		e, err := w.r.NewError("Error", cause.Error())
		if err != nil {
			return js.Value{}, err
		}
		c = e
	}
	return w.newDOMException("The operation failed for an operation-specific reason", "OperationError", c)
}

// job is node's jobPromise: work runs off the loop (as node's crypto jobs run on the thread pool)
// and its result is made on the loop; a failure rejects with an OperationError.
func (w *webCrypto) job(work func() ([]byte, error), result func([]byte) (js.Value, error)) (js.Value, error) {
	return w.jobWith(work, result, nil)
}

// jobWith is job with the rejection of a failure made by failed (nil: node's OperationError). Its
// work fetches what it runs, which under fips=yes no provider answers: digests, ciphers, MACs,
// KDFs, signatures, key exchanges and key management, and RAND on a thread of the pool.
func (w *webCrypto) jobWith(work func() ([]byte, error), result func([]byte) (js.Value, error), failed func(error) (js.Value, error)) (js.Value, error) {
	return w.fetchingJob(errFetch, work, result, failed)
}

// fetchingJob is jobWith for a job whose fetch of its algorithm fails with fetchFailed under
// fips=yes.
func (w *webCrypto) fetchingJob(fetchFailed error, work func() ([]byte, error), result func([]byte) (js.Value, error), failed func(error) (js.Value, error)) (js.Value, error) {
	if defaultProperties(w.r).FIPS() {
		work = func() ([]byte, error) { return nil, fetchFailed }
	}
	return w.exportJob(work, result, failed)
}

// digestJob is a job of a digest, a HashJob or an HmacJob, whose EVP_DigestInit_ex fails under
// fips=yes.
func (w *webCrypto) digestJob(work func() ([]byte, error)) (js.Value, error) {
	return w.fetchingJob(digestJobFailed, work, w.arrayBuffer, nil)
}

var digestJobFailed = jobFailed{digestInitFailed[0].String(), digestInitFailed[1].String()}

// exportJob is jobWith for an export job, whose encoders take the key as its provider has it.
func (w *webCrypto) exportJob(work func() ([]byte, error), result func([]byte) (js.Value, error), failed func(error) (js.Value, error)) (js.Value, error) {
	if failed == nil {
		failed = w.opFailed
	}
	p, err := w.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var out []byte
	var werr error
	done := func(r *js.Runtime) error {
		if werr != nil {
			e, err := failed(werr)
			if err != nil {
				return err
			}
			return r.RejectPromise(p, e)
		}
		v, err := result(out)
		if err != nil {
			if x, ok := thrownValue(err); ok {
				return r.RejectPromise(p, x)
			}
			return err
		}
		return r.ResolvePromise(p, v)
	}
	if loop := eventloop.Get(w.r); loop != nil {
		loop.RunAsyncErr(func() { out, werr = work() }, func(r *js.Runtime) error {
			return loop.CallbackScope(func() error { return done(r) }) // CryptoJob's MakeCallback
		})
		return p, nil
	}
	out, werr = work()
	return p, done(w.r)
}

func (w *webCrypto) arrayBuffer(b []byte) (js.Value, error) { return w.r.NewArrayBuffer(b) }

// uint8ArrayOf is a Uint8Array over a copy of b.
func (w *webCrypto) uint8ArrayOf(b []byte) (js.Value, error) {
	ab, err := w.arrayBuffer(b)
	if err != nil {
		return js.Value{}, err
	}
	return w.r.New(w.uint8ArrayCtor, ab)
}

// jobBytes is a job whose result is an ArrayBuffer of its bytes.
func (w *webCrypto) jobBytes(work func() ([]byte, error)) (js.Value, error) {
	return w.job(work, w.arrayBuffer)
}

// exportBytes is an export job whose result is an ArrayBuffer of the encoding.
func (w *webCrypto) exportBytes(work func() ([]byte, error)) (js.Value, error) {
	return w.exportJob(work, w.arrayBuffer, nil)
}

// ── CryptoKey ───────────────────────────────────────────────────────────────────────────────────

// keyAlg is what an operation reads of a key's algorithm object.
type keyAlg struct {
	name, hash, namedCurve string
	length, modulusLength  float64
}

// cryptoKey is a CryptoKey as an operation sees it: node's symbol properties, read.
type cryptoKey struct {
	obj, keyObject, algObj js.Value
	key                    *keyData
	typ                    string
	extractable            bool
	alg                    keyAlg
	usages                 []string
}

func (k *cryptoKey) has(usage string) bool {
	for _, u := range k.usages {
		if u == usage {
			return true
		}
	}
	return false
}

// keyOf reads a CryptoKey (one the converter accepted).
func (w *webCrypto) keyOf(v js.Value) (*cryptoKey, error) {
	k := &cryptoKey{obj: v}
	var err error
	if k.keyObject, err = v.GetKey(w.kKeyObject); err != nil {
		return nil, err
	}
	if k.algObj, err = v.GetKey(w.kAlgorithm); err != nil {
		return nil, err
	}
	ext, err := v.GetKey(w.kExtractable)
	if err != nil {
		return nil, err
	}
	k.extractable = ext.ToBoolean()
	us, err := v.GetKey(w.kKeyUsages)
	if err != nil {
		return nil, err
	}
	if us.IsObject() {
		list, err := w.r.Iterate(us)
		if err != nil {
			return nil, err
		}
		for _, u := range list {
			k.usages = append(k.usages, u.String())
		}
	}
	if k.keyObject.IsObject() {
		h, err := k.keyObject.GetKey(w.kHandle)
		if err != nil {
			return nil, err
		}
		d, _ := w.r.HostData(h)
		k.key, _ = d.(*keyData)
	}
	if k.key == nil {
		return nil, w.r.ThrowTypeError("Invalid CryptoKey")
	}
	k.typ = k.key.kind()
	if k.algObj.IsObject() {
		str := func(o js.Value, name string) string {
			x, err := o.Get(name)
			if err != nil || !x.IsString() {
				return ""
			}
			return x.String()
		}
		num := func(name string) float64 {
			x, err := k.algObj.Get(name)
			if err != nil {
				return 0
			}
			f, _ := x.ToNumber()
			return f
		}
		k.alg.name = str(k.algObj, "name")
		k.alg.namedCurve = str(k.algObj, "namedCurve")
		k.alg.length = num("length")
		k.alg.modulusLength = num("modulusLength")
		if h, err := k.algObj.Get("hash"); err == nil && h.IsObject() {
			k.alg.hash = str(h, "name")
		}
	}
	return k, nil
}

func (w *webCrypto) defineCryptoKey() error {
	r := w.r
	ctor, err := goutil.Class(r, "CryptoKey", 0, r.NewFunction, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, w.coded("TypeError", "ERR_ILLEGAL_CONSTRUCTOR", "Illegal constructor")
	})
	if err != nil {
		return err
	}
	w.cryptoKeyCtor = ctor
	if w.cryptoKeyProto, err = ctor.Get("prototype"); err != nil {
		return err
	}
	symbol, err := r.Get("Symbol")
	if err != nil {
		return err
	}
	symFor, err := symbol.Get("for")
	if err != nil {
		return err
	}
	inspectSym, err := symFor.Call(symbol, w.val("nodejs.util.inspect.custom"))
	if err != nil {
		return err
	}
	inspect, err := r.NewFunction("[nodejs.util.inspect.custom]", w.inspectCryptoKey)
	if err != nil {
		return err
	}
	if err := inspect.DefineDataProperty("length", w.val(2), false, false, true); err != nil {
		return err
	}
	if err := w.cryptoKeyProto.DefineDataProperty(inspectSym, inspect, true, false, true); err != nil {
		return err
	}
	for _, a := range []struct {
		name string
		get  func(*cryptoKey) (js.Value, error)
	}{
		{"type", func(k *cryptoKey) (js.Value, error) { return w.val(k.typ), nil }},
		{"extractable", func(k *cryptoKey) (js.Value, error) { return k.obj.GetKey(w.kExtractable) }},
		{"algorithm", func(k *cryptoKey) (js.Value, error) { return k.algObj, nil }},
		{"usages", func(k *cryptoKey) (js.Value, error) { return k.obj.GetKey(w.kKeyUsages) }},
	} {
		get, err := r.NewFunction("get "+a.name, func(call js.FunctionCall) (js.Value, error) {
			ok, err := r.InstanceOf(call.This, w.cryptoKeyCtor)
			if err != nil {
				return js.Value{}, err
			}
			if !ok {
				return js.Value{}, w.coded("TypeError", nerrors.ErrCodeInvalidThis, "Value of \"this\" must be of type CryptoKey")
			}
			k, err := w.keyOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return a.get(k)
		})
		if err != nil {
			return err
		}
		if err := w.cryptoKeyProto.DefineAccessorProperty(a.name, get, js.Value{}, true, true); err != nil {
			return err
		}
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	if err := w.cryptoKeyProto.DefineDataProperty(tag, w.val("CryptoKey"), false, false, true); err != nil {
		return err
	}
	return w.defineInternalCryptoKey()
}

// defineInternalCryptoKey makes InternalCryptoKey, the class of the keys Web Crypto makes and of
// those a message carries: new InternalCryptoKey(keyObject, algorithm, keyUsages, extractable), its
// prototype's [kClone] and [kDeserialize]. Its prototype is under CryptoKey's, and has CryptoKey as
// its constructor.
func (w *webCrypto) defineInternalCryptoKey() error {
	r := w.r
	ctor, err := goutil.Class(r, "InternalCryptoKey", 4, r.NewFunction, func(call js.FunctionCall) (js.Value, error) {
		if err := w.markCloneable(call.This); err != nil {
			return js.Value{}, err
		}
		// A key a message carries gets its properties from [kDeserialize].
		if !call.Argument(0).ToBoolean() {
			return js.Value{}, nil
		}
		return js.Value{}, w.defineKeyProperties(call.This, call.Argument(0), call.Argument(1), call.Argument(3), call.Argument(2))
	})
	if err != nil {
		return err
	}
	if w.internalKeyProto, err = ctor.Get("prototype"); err != nil {
		return err
	}
	if err := w.internalKeyProto.Set("constructor", w.cryptoKeyCtor); err != nil {
		return err
	}
	if err := w.internalKeyProto.SetPrototype(w.cryptoKeyProto); err != nil {
		return err
	}
	w.internalKeyCtor = ctor
	syms, err := builtin.Binding(r, "symbols")
	if err != nil {
		return err
	}
	kClone, err := syms.Get("messaging_clone_symbol")
	if err != nil {
		return err
	}
	kDeserialize, err := syms.Get("messaging_deserialize_symbol")
	if err != nil {
		return err
	}
	clone, err := r.NewFunction("[kClone]", func(call js.FunctionCall) (js.Value, error) {
		data, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, p := range []struct {
			name string
			sym  js.Value
		}{{"keyObject", w.kKeyObject}, {"algorithm", w.kAlgorithm}, {"usages", w.kKeyUsages}, {"extractable", w.kExtractable}} {
			v, err := call.This.GetKey(p.sym)
			if err != nil {
				return js.Value{}, err
			}
			if err := data.Set(p.name, v); err != nil {
				return js.Value{}, err
			}
		}
		out, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := out.Set("data", data); err != nil {
			return js.Value{}, err
		}
		return out, out.Set("deserializeInfo", "internal/crypto/keys:InternalCryptoKey")
	})
	if err != nil {
		return err
	}
	deserialize, err := r.NewFunction("[kDeserialize]", func(call js.FunctionCall) (js.Value, error) {
		d := call.Argument(0)
		if !d.IsObject() {
			return js.Value{}, r.ThrowTypeError("Cannot destructure the key's data")
		}
		var v [4]js.Value
		for i, name := range []string{"keyObject", "algorithm", "usages", "extractable"} {
			var err error
			if v[i], err = d.Get(name); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, w.defineKeyProperties(call.This, v[0], v[1], v[3], v[2])
	})
	if err != nil {
		return err
	}
	if err := w.internalKeyProto.DefineDataProperty(kClone, clone, true, false, true); err != nil {
		return err
	}
	return w.internalKeyProto.DefineDataProperty(kDeserialize, deserialize, true, false, true)
}

// markCloneable is markTransferMode(key, true, false).
func (w *webCrypto) markCloneable(key js.Value) error {
	mode, err := builtin.PrivateSymbol(w.r, "transfer_mode_private_symbol")
	if err != nil {
		return err
	}
	return key.SetKey(mode, w.val(2))
}

// defineKeyProperties is node's defineCryptoKeyProperties: the key's own read-only symbol
// properties.
func (w *webCrypto) defineKeyProperties(key, keyObject, algorithm, extractable, usages js.Value) error {
	for _, p := range []struct{ k, v js.Value }{
		{w.kKeyObject, keyObject}, {w.kAlgorithm, algorithm}, {w.kExtractable, extractable}, {w.kKeyUsages, usages},
	} {
		if err := key.DefineDataProperty(p.k, p.v, false, false, false); err != nil {
			return err
		}
	}
	return nil
}

// inspectCryptoKey is CryptoKey's [util.inspect.custom](depth, options).
func (w *webCrypto) inspectCryptoKey(call js.FunctionCall) (js.Value, error) {
	r := w.r
	depth, options := call.Argument(0), call.Argument(1)
	if d, _ := depth.ToNumber(); d < 0 {
		return call.This, nil
	}
	opts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := w.spread(opts, options); err != nil {
		return js.Value{}, err
	}
	od, err := options.Get("depth")
	if err != nil {
		return js.Value{}, err
	}
	nd := w.val(nil)
	if !od.IsNullish() {
		n, _ := od.ToNumber()
		nd = w.val(n - 1)
	}
	if err := opts.Set("depth", nd); err != nil {
		return js.Value{}, err
	}
	shown, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"type", "extractable", "algorithm", "usages"} {
		v, err := call.This.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		if err := shown.Set(name, v); err != nil {
			return js.Value{}, err
		}
	}
	s, err := nerrors.Inspect(r, shown, opts)
	if err != nil {
		return js.Value{}, err
	}
	return w.val("CryptoKey " + s), nil
}

// typedArrayTagGetter is %TypedArray%.prototype's @@toStringTag getter.
func (w *webCrypto) typedArrayTagGetter() (js.Value, error) {
	proto, err := w.uint8ArrayCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	ta, err := proto.Prototype()
	if err != nil {
		return js.Value{}, err
	}
	reflect, err := w.r.Get("Reflect")
	if err != nil {
		return js.Value{}, err
	}
	gopd, err := reflect.Get("getOwnPropertyDescriptor")
	if err != nil {
		return js.Value{}, err
	}
	tag, err := w.r.Symbol("toStringTag")
	if err != nil {
		return js.Value{}, err
	}
	d, err := gopd.Call(js.Value{}, ta, tag)
	if err != nil {
		return js.Value{}, err
	}
	return d.Get("get")
}

// spread copies src's own enumerable properties onto dst, as {...src} does.
func (w *webCrypto) spread(dst, src js.Value) error {
	if !src.IsObject() {
		return nil
	}
	reflect, err := w.r.Get("Reflect")
	if err != nil {
		return err
	}
	ownKeys, err := reflect.Get("ownKeys")
	if err != nil {
		return err
	}
	gopd, err := reflect.Get("getOwnPropertyDescriptor")
	if err != nil {
		return err
	}
	keys, err := ownKeys.Call(js.Value{}, src)
	if err != nil {
		return err
	}
	list, err := w.r.Iterate(keys)
	if err != nil {
		return err
	}
	for _, k := range list {
		d, err := gopd.Call(js.Value{}, src, k)
		if err != nil {
			return err
		}
		if d.IsUndefined() {
			continue
		}
		en, err := d.Get("enumerable")
		if err != nil {
			return err
		}
		if !en.ToBoolean() {
			continue
		}
		v, err := src.GetKey(k)
		if err != nil {
			return err
		}
		if err := dst.DefineDataProperty(k, v, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

// newCryptoKey is new InternalCryptoKey(keyObject, algorithm, usages, extractable).
func (w *webCrypto) newCryptoKey(keyObject, alg js.Value, usages []string, extractable bool) (js.Value, error) {
	r := w.r
	k, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := k.SetPrototype(w.internalKeyProto); err != nil {
		return js.Value{}, err
	}
	if err := w.markCloneable(k); err != nil {
		return js.Value{}, err
	}
	us := make([]js.Value, len(usages))
	for i, u := range usages {
		us[i] = w.val(u)
	}
	arr, err := r.NewArray(us...)
	if err != nil {
		return js.Value{}, err
	}
	if err := w.defineKeyProperties(k, keyObject, alg, w.val(extractable), arr); err != nil {
		return js.Value{}, err
	}
	return k, nil
}

// ── Crypto and SubtleCrypto ─────────────────────────────────────────────────────────────────────

func (w *webCrypto) defineCrypto() error {
	r := w.r
	illegal := func(call js.FunctionCall) (any, error) {
		return nil, w.coded("TypeError", "ERR_ILLEGAL_CONSTRUCTOR", "Illegal constructor")
	}
	var err error
	if w.subtleClass, err = webidl.NewClass(r, "SubtleCrypto", 0, illegal); err != nil {
		return err
	}
	if w.cryptoClass, err = webidl.NewClass(r, "Crypto", 0, illegal); err != nil {
		return err
	}
	if w.subtle, err = r.NewObject(); err != nil {
		return err
	}
	if err := w.subtle.SetPrototype(w.subtleClass.Proto); err != nil {
		return err
	}
	if w.crypto, err = r.NewObject(); err != nil {
		return err
	}
	if err := w.crypto.SetPrototype(w.cryptoClass.Proto); err != nil {
		return err
	}
	if err := w.cryptoClass.Attribute("subtle", func(call js.FunctionCall) (js.Value, error) {
		if !call.This.SameAs(w.crypto) {
			return js.Value{}, w.invalidThis("Crypto")
		}
		return w.subtle, nil
	}, nil); err != nil {
		return err
	}
	if err := w.cryptoClass.Method("getRandomValues", 1, w.getRandomValues); err != nil {
		return err
	}
	if err := w.cryptoClass.Method("randomUUID", 0, func(call js.FunctionCall) (js.Value, error) {
		if !call.This.SameAs(w.crypto) {
			return js.Value{}, w.invalidThis("Crypto")
		}
		return w.randomUUID()
	}); err != nil {
		return err
	}
	for _, m := range []struct {
		name   string
		length int
		fn     func(js.FunctionCall) (js.Value, error)
	}{
		{"encrypt", 3, w.encrypt}, {"decrypt", 3, w.decrypt}, {"sign", 3, w.sign}, {"verify", 4, w.verify},
		{"digest", 2, w.digest}, {"generateKey", 3, w.generateKey}, {"deriveKey", 5, w.deriveKey},
		{"deriveBits", 2, w.deriveBits}, {"importKey", 5, w.importKey}, {"exportKey", 2, w.exportKey},
		{"wrapKey", 4, w.wrapKey}, {"unwrapKey", 7, w.unwrapKey},
	} {
		fn := m.fn
		if err := w.subtleClass.Method(m.name, m.length, func(call js.FunctionCall) (js.Value, error) {
			if !call.This.SameAs(w.subtle) {
				return w.async(js.Value{}, w.invalidThis("SubtleCrypto"))
			}
			v, err := fn(call)
			if err != nil {
				return w.async(js.Value{}, err)
			}
			if w.isPromise(v) {
				return v, nil
			}
			return w.async(v, nil)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (w *webCrypto) invalidThis(iface string) error {
	return w.coded("TypeError", nerrors.ErrCodeInvalidThis, "Value of \"this\" must be of type "+iface)
}

func (w *webCrypto) isPromise(v js.Value) bool {
	if !v.IsObject() {
		return false
	}
	ctor, err := w.r.Get("Promise")
	if err != nil {
		return false
	}
	ok, err := w.r.InstanceOf(v, ctor)
	return err == nil && ok
}

// ── module wiring ───────────────────────────────────────────────────────────────────────────────

// webCryptoExports are internal/crypto/webcrypto's exports: Crypto, CryptoKey, SubtleCrypto and
// the crypto instance.
func webCryptoExports(r *js.Runtime) (js.Value, error) {
	w, err := getWebCrypto(r)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"Crypto", w.cryptoClass.Ctor}, {"CryptoKey", w.cryptoKeyCtor}, {"SubtleCrypto", w.subtleClass.Ctor}, {"crypto", w.crypto}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func init() {
	require.RegisterCoreModule("internal/crypto/webcrypto", func(r *js.Runtime, module js.Value) error {
		exports, err := webCryptoExports(r)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}
