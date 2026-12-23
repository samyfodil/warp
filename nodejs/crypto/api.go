package crypto

import (
	"encoding/hex"
	stderrors "errors"
	"io"
	"math"
	"regexp"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// The crypto API: node's lib/crypto.js and lib/internal/crypto/*.js (hash, random, pbkdf2, scrypt,
// hkdf, cipher, keys, keygen, sig), argument validation, defaults and errors, over the binding's
// operations (module.go), each one cryptographic operation.

type api struct {
	r   *js.Runtime
	b   *binding
	u   *cryptoUtil
	kf  *goutil.Frames // node:internal/crypto/keys
	fns map[string]js.Func

	bufferCtor                       js.Value
	kHandle, kState, kFinalized      js.Value
	kKeyType                         js.Value
	kKeyObject                       js.Value // internal/crypto/util's, under which a CryptoKey holds its KeyObject
	hash, hmac, cipheriv, decipheriv js.Value
	sign, verify                     js.Value
	writable                         js.Value // stream.Writable, which Sign and Verify call
	keyObject, secretKey             js.Value
	publicKey, privateKey            js.Value
	asymmetricKey                    js.Value
	webcrypto                        js.Value
	dhc                              *dhClasses

	randomCache       []byte
	randomCacheOffset int
	asyncFilling      bool
	pendingInts       []pendingInt
	uuidData          []byte
	uuidBatch         int
}

type pendingInt struct {
	min, max float64
	callback js.Value
}

func (a *api) val(x any) js.Value {
	v, err := a.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (a *api) null() js.Value { return a.val(nil) }

// call is binding function name on args.
func (a *api) call(name string, args ...js.Value) (js.Value, error) {
	for i, v := range args {
		if v.IsFunction() {
			args[i] = v.Keep() // a callback the binding calls later
		}
	}
	return a.fns[name](js.FunctionCall{Arguments: args})
}

func callFn(fn js.Value, this js.Value, args ...js.Value) error {
	_, err := fn.Call(this, args...)
	return err
}

func (a *api) global(name string) (js.Value, error) {
	g, err := a.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	return g.Get(name)
}

// coded throws node's error ctor with code and message.
func (a *api) coded(ctor, code, msg string) error { return errors.Coded(a.r, ctor, code, msg) }

func (a *api) plainError(msg string) error {
	e, err := a.r.NewError("Error", msg)
	return errors.Throw(e, err)
}

func (a *api) invalidDigest(d js.Value, prefix string) error {
	return a.coded("TypeError", "ERR_CRYPTO_INVALID_DIGEST", "Invalid "+prefix+"digest: "+d.String())
}

func (a *api) invalidState(op string) error {
	msg := "Invalid state"
	if op != "" {
		msg = "Invalid state for operation " + op
	}
	return a.coded("Error", "ERR_CRYPTO_INVALID_STATE", msg)
}

func (a *api) unsupported(what string) error {
	return a.coded("Error", "ERR_CRYPTO_UNSUPPORTED_OPERATION", "Unsupported crypto operation: "+what)
}

func (a *api) invalidKeyObjectType(t js.Value, want string) error {
	return a.coded("TypeError", "ERR_CRYPTO_INVALID_KEY_OBJECT_TYPE", "Invalid key object type "+t.String()+", expected "+want+".")
}

func (a *api) incompatibleKeyOptions(x, y string) error {
	return a.coded("Error", "ERR_CRYPTO_INCOMPATIBLE_KEY_OPTIONS", "The selected key encoding "+x+" "+y+".")
}

func (a *api) scryptParams(why string) error {
	msg := "Invalid scrypt params"
	if why != "" {
		msg += ": " + why
	}
	return a.coded("RangeError", "ERR_CRYPTO_INVALID_SCRYPT_PARAMS", msg)
}

var scryptMemoryLimit = ossl.Raised{Lib: ossl.LibEVP, Reason: "memory limit exceeded"}

var opensslMessage = regexp.MustCompile(`^error:[0-9A-F]+:([^:]*)::(.*)$`)

// osslLibCodes are the libraries node names in an OpenSSL error's code: ERR_OSSL_<LIB>_<REASON>,
// but ERR_SSL_<REASON> for SSL's, and ERR_OSSL_<REASON> for the others'.
var osslLibCodes = map[ossl.Lib]string{
	ossl.LibBN: "OSSL_BN_", ossl.LibRSA: "OSSL_RSA_", ossl.LibDH: "OSSL_DH_", ossl.LibEVP: "OSSL_EVP_",
	ossl.LibDSA: "OSSL_DSA_", ossl.LibPEM: "OSSL_PEM_", ossl.LibX509: "OSSL_X509_",
	ossl.LibASN1: "OSSL_ASN1_", ossl.LibCrypto: "OSSL_CRYPTO_", ossl.LibEC: "OSSL_EC_", ossl.LibSSL: "SSL_",
	ossl.LibPKCS12: "OSSL_PKCS12_", ossl.LibOBJ: "OSSL_OBJ_", ossl.LibSM2: "OSSL_SM2_",
}

// errQueue is OpenSSL's error queue of a runtime's thread: errors an operation raised and left there
// (node's DH parameter generation clears none), which the next ThrowCryptoError reports ahead of
// the errors of its own, which fail the parsing of a private key (TryParsePrivateKey takes any
// error queued for its own), and which an operation under ClearErrorOnReturn drops before it
// starts.
type errQueue struct{ ossl.Queue }

type errQueueKey struct{}

func errorQueue(r *js.Runtime) *errQueue {
	q, _ := r.Data(errQueueKey{}).(*errQueue)
	if q == nil {
		q = &errQueue{}
		q.P = providers(r)
		r.SetData(errQueueKey{}, q)
	}
	return q
}

// ClearErrors is ERR_clear_error on r's thread, which an operation under ClearErrorOnReturn does
// first.
func ClearErrors(r *js.Runtime) { errorQueue(r).clear() }

// Guarded makes the functions of fns named names clear r's error queue first, as node's methods
// they are run under ClearErrorOnReturn.
func Guarded(r *js.Runtime, fns map[string]js.Func, names ...string) {
	for _, name := range names {
		f := fns[name]
		fns[name] = func(call js.FunctionCall) (js.Value, error) {
			ClearErrors(r)
			return f(call)
		}
	}
}

func (q *errQueue) clear() { q.Clear() }

// leave puts errs on the queue, which an operation raised and did not clear.
func (q *errQueue) leave(errs ...ossl.Raised) { q.Raise(errs...) }

// take is what the queue held followed by more, as ThrowCryptoError's capture, which empties it,
// has them.
func (q *errQueue) take(more ...string) []string {
	var all []string
	for _, r := range q.Take() {
		all = append(all, r.String())
	}
	return append(all, more...)
}

// guardedCipherNames is the cipher names the binding's getCiphers lists, by Cipher::ForEach, under
// ClearErrorOnReturn.
func guardedCipherNames(r *js.Runtime) []string {
	ClearErrors(r)
	return ossl.CipherNames(providers(r))
}

// opensslErrorOf is the Error node makes of q, OpenSSL's error queue first to last (at least one
// error) when it fails: an Error of the first, with the others newest first in opensslErrorStack
// (all of them, when node peeked at the first rather than taking it off the queue).
func opensslErrorOf(r *js.Runtime, q []string, peek bool) (js.Value, error) {
	o, err := r.NewError("Error", q[0])
	if err != nil {
		return js.Value{}, err
	}
	rest := q[1:]
	if peek {
		rest = q
	}
	if len(rest) == 0 {
		return o, nil
	}
	stack := make([]js.Value, 0, len(rest))
	for i := len(rest) - 1; i >= 0; i-- {
		v, err := r.ToValue(rest[i])
		if err != nil {
			return js.Value{}, err
		}
		stack = append(stack, v)
	}
	a, err := r.NewArray(stack...)
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("opensslErrorStack", a)
}

// cryptoError is the error node's ThrowCryptoError makes of q: opensslErrorOf's, with the first
// error's library, reason and code, ERR_OSSL_<LIB>_<REASON>.
func cryptoError(r *js.Runtime, q []string, peek bool) (js.Value, error) {
	o, err := opensslErrorOf(r, q, peek)
	if err != nil {
		return js.Value{}, err
	}
	m := opensslMessage.FindStringSubmatch(q[0])
	if m == nil {
		return o, nil
	}
	library, reason := m[1], m[2]
	prefix := "OSSL_"
	if l, ok := ossl.LibNamed(library); ok {
		if c, ok := osslLibCodes[l]; ok {
			prefix = c
		}
	}
	code := "ERR_" + prefix + strings.ToUpper(strings.ReplaceAll(reason, " ", "_"))
	for _, kv := range [][2]string{{"library", library}, {"reason", reason}, {"code", code}} {
		if err := o.Set(kv[0], kv[1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// OpenSSLError is the error node's ThrowCryptoError makes of errs, the errors OpenSSL raised first
// to last (at least one), after what r's error queue held, which it empties.
func OpenSSLError(r *js.Runtime, errs []ossl.Raised) (js.Value, error) {
	q := errorQueue(r).take()
	for _, e := range errs {
		q = append(q, e.String())
	}
	return cryptoError(r, q, false)
}

// OpenSSLErrorPeeked is OpenSSLError's error when node peeks at the first error rather than taking
// it off the queue (ClearErrorOnReturn's peekError), which keeps it in opensslErrorStack.
func OpenSSLErrorPeeked(r *js.Runtime, errs []ossl.Raised) (js.Value, error) {
	q := errorQueue(r).take()
	for _, e := range errs {
		q = append(q, e.String())
	}
	return cryptoError(r, q, true)
}

// peeked is whether node peeks at the error message names, rather than taking it off the queue,
// when it throws one: the providers' and the decoders' errors, which keep it in
// opensslErrorStack.
func peeked(message string) bool {
	m := opensslMessage.FindStringSubmatch(message)
	return m != nil && (m[1] == "DECODER routines" || m[1] == "Provider routines") && m[2] != "invalid digest"
}

// poppedError is err as ThrowCryptoError(env, ERR_get_error()) throws it: its error taken off the
// queue, where a provider's error would otherwise stay.
func poppedError(err error) error {
	if msg := err.Error(); peeked(msg) {
		return osslRaised{msg}
	}
	return err
}

// opensslError is the error of an OpenSSL failure message ("error:1C800064:Provider
// routines::bad decrypt") after left, what the error queue held.
func (a *api) opensslError(left []string, message string) (js.Value, error) {
	return cryptoError(a.r, append(left, message), peeked(message))
}

func (a *api) throwOpenSSL(message string) error {
	e, err := a.opensslError(a.b.q.take(), message)
	return errors.Throw(e, err)
}

// throwCaptured throws the error of a job run on this thread that failed raising messages, first
// to last: what CryptoErrorStore's capture took off the queue.
func (a *api) throwCaptured(messages ...string) error {
	return errors.Throw(cryptoError(a.r, a.b.q.take(messages...), false))
}

// throwQueued throws what TryParsePrivateKey's failure for an error already queued makes: the
// queue's first error, peeked at.
func (b *binding) throwQueued() error {
	return errors.Throw(cryptoError(b.r, b.q.take(), true))
}

// ── shared helpers (lib/internal/crypto/util.js, validators) ────────────────────────────────────

func (a *api) isAnyArrayBuffer(v js.Value) (bool, error) { return a.u.isAnyArrayBuffer(v), nil }

func (a *api) validateEncoding(data, encoding js.Value) error {
	if encoding.IsUndefined() {
		return nil
	}
	s, err := encoding.ToString()
	if err != nil {
		return err
	}
	if strings.ToLower(s) == "hex" {
		n, err := data.Length()
		if err != nil {
			return err
		}
		if n%2 != 0 {
			return errors.ArgValue(a.r, "encoding", encoding, "is invalid for data of length "+a.val(n).String())
		}
	}
	return nil
}

// bufferFrom is Buffer.from(args...).
func (a *api) bufferFrom(args ...js.Value) (js.Value, error) {
	from, err := a.bufferCtor.Get("from")
	if err != nil {
		return js.Value{}, err
	}
	return from.Call(a.bufferCtor, args...)
}

func (a *api) toBuf(v, encoding js.Value) (js.Value, error) { return a.u.toBuf(v, encoding) }

var bufferSourceTypes = []string{"string", "ArrayBuffer", "Buffer", "TypedArray", "DataView"}

func (a *api) arrayBufferOrView(buf js.Value, name string, encoding js.Value) (js.Value, error) {
	return a.u.arrayBufferOrView(buf, name, encoding)
}

func (a *api) stringOption(options js.Value, key string) (js.Value, error) {
	if !options.ToBoolean() {
		return js.Value{}, nil
	}
	v, err := options.Get(key)
	if err != nil || v.IsNullish() {
		return v, err
	}
	return v, errors.ValidateString(a.r, v, "options."+key)
}

func (a *api) validateOneOf(v js.Value, name string, oneOf ...js.Value) error {
	for _, o := range oneOf {
		if v.StrictEquals(o) || (v.IsUndefined() && o.IsUndefined()) {
			return nil
		}
	}
	parts := make([]string, len(oneOf))
	for i, o := range oneOf {
		if o.IsString() {
			parts[i] = "'" + o.String() + "'"
		} else {
			parts[i] = o.String()
		}
	}
	return errors.ArgValue(a.r, name, v, "must be one of: "+strings.Join(parts, ", "))
}

func (a *api) isEncoding(enc js.Value) (bool, error) {
	f, err := a.bufferCtor.Get("isEncoding")
	if err != nil {
		return false, err
	}
	v, err := f.Call(a.bufferCtor, enc)
	return v.ToBoolean(), err
}

// toStringIn is buf.toString(encoding).
func (a *api) toStringIn(buf, encoding js.Value) (js.Value, error) {
	f, err := buf.Get("toString")
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(buf, encoding)
}

// encode is a digest's or a cipher's output in outputEncoding: a string for an encoding Buffer
// knows, the Buffer itself otherwise (node's C++ falls back to BUFFER).
func (a *api) encode(buf, outputEncoding js.Value) (js.Value, error) {
	if !outputEncoding.ToBoolean() || (outputEncoding.EqualsString("buffer")) {
		return buf, nil
	}
	ok, err := a.isEncoding(outputEncoding)
	if err != nil || !ok {
		return buf, err
	}
	return a.toStringIn(buf, outputEncoding)
}

// templateString is `${v}`.
func (a *api) templateString(v js.Value) (js.Value, error) {
	if !v.ToBoolean() {
		return v, nil
	}
	s, err := v.ToString()
	return a.val(s), err
}

// ── classes ─────────────────────────────────────────────────────────────────────────────────────

// fnClass is a function-style constructor (node's Hash, Hmac, Cipheriv... are plain functions):
// called without new it constructs, as `if (!new.target) return new C(...)` does.
func (a *api) fnClass(name string, length int, init func(this js.Value, args []js.Value) error) (js.Value, js.Value, error) {
	var ctor js.Value
	c, err := a.r.NewScopedConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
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

// method defines a writable, enumerable method, as an assignment to a prototype does.
func (a *api) method(proto js.Value, name string, length int, fn js.Func) error {
	f, err := a.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return err
	}
	return proto.Set(name, f)
}

func arg(args []js.Value, i int) js.Value {
	if i < len(args) {
		return args[i]
	}
	return js.Value{}
}

// state is this[kState], the { [kFinalized] } record of a Hash or an Hmac.
func (a *api) finalized(this js.Value) (bool, js.Value, error) {
	st, err := this.GetKey(a.kState)
	if err != nil {
		return false, js.Value{}, err
	}
	if !st.IsObject() {
		return false, js.Value{}, a.r.ThrowTypeError("Cannot read properties of undefined (reading 'Symbol(kFinalized)')")
	}
	f, err := st.GetKey(a.kFinalized)
	return f.ToBoolean(), st, err
}

func (a *api) newState() (js.Value, error) {
	st, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return st, st.SetKey(a.kFinalized, a.val(false))
}

// ── Hash, Hmac, hash() (lib/internal/crypto/hash.js) ────────────────────────────────────────────

func (a *api) hashState(this js.Value) (*hashState, error) {
	h, err := this.GetKey(a.kHandle)
	if err != nil {
		return nil, err
	}
	d, ok := a.r.HostData(h)
	s, ok2 := d.(*hashState)
	if !ok || !ok2 {
		return nil, a.r.ThrowTypeError("Invalid handle")
	}
	return s, nil
}

func (a *api) initHash(this js.Value, args []js.Value) error {
	algorithm, options := arg(args, 0), arg(args, 1)
	isCopy := false
	var copyOf js.Value
	if algorithm.IsObject() {
		h, err := algorithm.GetKey(a.kHandle)
		if err != nil {
			return err
		}
		isCopy, copyOf = !h.IsUndefined(), h
	}
	if !isCopy {
		if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
			return err
		}
	}
	xofLen := js.Value{}
	if options.IsObject() {
		var err error
		if xofLen, err = options.Get("outputLength"); err != nil {
			return err
		}
	}
	if !xofLen.IsUndefined() {
		if err := errors.ValidateUint32(a.r, xofLen, "options.outputLength", false); err != nil {
			return err
		}
	}
	var handle js.Value
	var err error
	if isCopy {
		handle, err = a.call("hashCopy", copyOf, xofLen)
	} else {
		var id int32
		if id, err = a.u.cachedHashID(algorithm); err != nil {
			return err
		}
		handle, err = a.call("hashNew", algorithm, xofLen, a.val(id), a.u.hashCache)
		if err == nil && handle.IsUndefined() {
			return a.plainError("Digest method not supported")
		}
		if err == nil && handle.IsBool() {
			return a.throwOpenSSL("error:030000B2:digital envelope routines::not XOF or invalid length")
		}
	}
	if err != nil {
		return err
	}
	if err := this.SetKey(a.kHandle, handle); err != nil {
		return err
	}
	st, err := a.newState()
	if err != nil {
		return err
	}
	if err := this.SetKey(a.kState, st); err != nil {
		return err
	}
	return this.Set("_options", options)
}

func (a *api) hashCopy(c js.FunctionCall) (js.Value, error) {
	fin, _, err := a.finalized(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if fin {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_HASH_FINALIZED", "Digest already called")
	}
	h, err := c.This.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	src, err := a.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := src.SetKey(a.kHandle, h); err != nil {
		return js.Value{}, err
	}
	return a.r.New(a.hash, src, c.Argument(0))
}

func (a *api) hashUpdate(c js.FunctionCall) (js.Value, error) {
	fin, _, err := a.finalized(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if fin {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_HASH_FINALIZED", "Digest already called")
	}
	data, encoding := c.Argument(0), c.Argument(1)
	if data.IsString() {
		if err := a.validateEncoding(data, encoding); err != nil {
			return js.Value{}, err
		}
	} else if !data.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "data", []string{"string", "Buffer", "TypedArray", "DataView"}, data)
	}
	s, err := a.hashState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if data.IsString() && (encoding.IsUndefined() || isUTF8Name(encoding)) {
		s.write([]byte(data.String()))
		return c.This, nil
	}
	buf, err := a.toBuf(data, encoding)
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.b.bytesOf(buf)
	if err != nil {
		return js.Value{}, err
	}
	s.write(p)
	return c.This, nil
}

func isUTF8Name(enc js.Value) bool {
	if !enc.IsString() {
		return false
	}
	switch enc.String() {
	case "utf8", "utf-8", "UTF8", "UTF-8", "buffer":
		return true
	}
	return false
}

// digestOut is the digest in outputEncoding: hex and base64 straight from Go, else by encode.
func (a *api) digestOut(sum []byte, outputEncoding js.Value) (js.Value, error) {
	if outputEncoding.EqualsString("hex") {
		return a.val(hex.EncodeToString(sum)), nil
	}
	buf, err := a.b.buf(sum)
	if err != nil {
		return js.Value{}, err
	}
	enc, err := a.templateString(outputEncoding)
	if err != nil {
		return js.Value{}, err
	}
	return a.encode(buf, enc)
}

func (a *api) hashDigest(c js.FunctionCall) (js.Value, error) {
	fin, st, err := a.finalized(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if fin {
		return js.Value{}, a.coded("Error", "ERR_CRYPTO_HASH_FINALIZED", "Digest already called")
	}
	s, err := a.hashState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	sum := s.digest()
	if err := st.SetKey(a.kFinalized, a.val(true)); err != nil {
		return js.Value{}, err
	}
	return a.digestOut(sum, c.Argument(0))
}

func (a *api) initHmac(this js.Value, args []js.Value) error {
	hmacName, key, options := arg(args, 0), arg(args, 1), arg(args, 2)
	if err := errors.ValidateString(a.r, hmacName, "hmac"); err != nil {
		return err
	}
	encoding, err := a.stringOption(options, "encoding")
	if err != nil {
		return err
	}
	if key, err = a.prepareSecretKey(key, encoding, false); err != nil {
		return err
	}
	kb, err := a.keyBytes(key)
	if err != nil {
		return err
	}
	handle, err := a.call("hmacNew", hmacName, kb)
	if err != nil {
		return err
	}
	if handle.IsUndefined() {
		return a.invalidDigest(hmacName, "")
	}
	if handle.IsBool() {
		return a.plainError("error:00000000:lib(0)::reason(0)")
	}
	if err := this.SetKey(a.kHandle, handle); err != nil {
		return err
	}
	st, err := a.newState()
	if err != nil {
		return err
	}
	if err := this.SetKey(a.kState, st); err != nil {
		return err
	}
	return this.Set("_options", options)
}

// hashTransform is Hash.prototype._transform, Hmac's too: the chunk goes to the handle, without
// update's checks.
func (a *api) hashTransform(c js.FunctionCall) (js.Value, error) {
	s, err := a.hashState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.toBuf(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	p, err := a.b.bytesOf(buf)
	if err != nil {
		return js.Value{}, err
	}
	s.write(p)
	_, err = c.Argument(2).Call(js.Value{})
	return js.Value{}, err
}

// hashFlush is Hash.prototype._flush, Hmac's too: the handle's digest is pushed, with no state
// finalized.
func (a *api) hashFlush(c js.FunctionCall) (js.Value, error) {
	s, err := a.hashState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.b.buf(s.digest())
	if err != nil {
		return js.Value{}, err
	}
	if err := push(c.This, buf); err != nil {
		return js.Value{}, err
	}
	_, err = c.Argument(0).Call(js.Value{})
	return js.Value{}, err
}

// push is stream.push(chunk), as node's lib calls it.
func push(stream, chunk js.Value) error {
	f, err := stream.Get("push")
	if err != nil {
		return err
	}
	_, err = f.Call(stream, chunk)
	return err
}

func (a *api) hmacDigest(c js.FunctionCall) (js.Value, error) {
	out := c.Argument(0)
	fin, st, err := a.finalized(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if fin {
		buf, err := a.b.buf(nil)
		if err != nil {
			return js.Value{}, err
		}
		if out.ToBoolean() && !(out.EqualsString("buffer")) {
			return a.toStringIn(buf, out)
		}
		return buf, nil
	}
	s, err := a.hashState(c.This)
	if err != nil {
		return js.Value{}, err
	}
	sum := s.digest()
	if err := st.SetKey(a.kFinalized, a.val(true)); err != nil {
		return js.Value{}, err
	}
	return a.digestOut(sum, out)
}

func (a *api) hashOneShot(c js.FunctionCall) (js.Value, error) {
	algorithm, input, out := c.Argument(0), c.Argument(1), c.Argument(2)
	if out.IsUndefined() {
		out = a.val("hex")
	}
	if err := errors.ValidateString(a.r, algorithm, "algorithm"); err != nil {
		return js.Value{}, err
	}
	if !input.IsString() && !input.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "input", []string{"Buffer", "TypedArray", "DataView", "string"}, input)
	}
	if !(out.EqualsString("hex")) {
		if err := errors.ValidateString(a.r, out, "outputEncoding"); err != nil {
			return js.Value{}, err
		}
		ok, err := a.isEncoding(out)
		if err != nil {
			return js.Value{}, err
		}
		if !ok && strings.ToLower(out.String()) != "buffer" {
			return js.Value{}, errors.ArgValue(a.r, "outputEncoding", out, "is invalid")
		}
	}
	d, err := a.u.digest(algorithm)
	if stderrors.Is(err, errFetch) {
		return js.Value{}, a.b.throwDigestInit(true)
	}
	if err != nil {
		return js.Value{}, err
	}
	if d == nil {
		return js.Value{}, a.plainError("Digest method " + algorithm.String() + " is not supported")
	}
	s := newHashState(d, -1)
	if input.IsString() {
		s.write([]byte(input.String()))
	} else {
		p, err := a.b.bytesOf(input)
		if err != nil {
			return js.Value{}, err
		}
		s.write(p)
	}
	sum := s.sum()
	if strings.ToLower(out.String()) == "buffer" {
		return a.b.buf(sum)
	}
	return a.digestOut(sum, out)
}

// ── random (lib/internal/crypto/random.js) ──────────────────────────────────────────────────────

const kMaxPossibleLength = 1<<31 - 1

func (a *api) assertOffset(offset js.Value, elementSize, length float64) (int, error) {
	if err := errors.ValidateNumber(a.r, offset, "offset", nil, nil); err != nil {
		return 0, err
	}
	f, _ := offset.ToNumber()
	f *= elementSize
	maxLength := math.Min(length, kMaxPossibleLength)
	if math.IsNaN(f) || f > maxLength || f < 0 {
		return 0, errors.OutOfRange(a.r, "offset", ">= 0 && <= "+a.val(maxLength).String(), a.val(f), false)
	}
	return int(uint32(f)), nil
}

func (a *api) assertSize(size js.Value, elementSize, offset, length float64) (int, error) {
	if err := errors.ValidateNumber(a.r, size, "size", nil, nil); err != nil {
		return 0, err
	}
	f, _ := size.ToNumber()
	f *= elementSize
	if math.IsNaN(f) || f > kMaxPossibleLength || f < 0 {
		return 0, errors.OutOfRange(a.r, "size", ">= 0 && <= "+a.val(kMaxPossibleLength).String(), a.val(f), false)
	}
	if f+offset > length {
		return 0, errors.OutOfRange(a.r, "size + offset", "<= "+a.val(length).String(), a.val(f+offset), false)
	}
	return int(uint32(f)), nil
}

func (a *api) numberProp(v js.Value, name string) (float64, error) {
	p, err := v.Get(name)
	if err != nil {
		return 0, err
	}
	if p.IsUndefined() {
		return math.NaN(), nil
	}
	return p.ToNumber()
}

// byteView is buf's bytes as a Uint8Array over the same memory (the binding fills that).
func (a *api) byteView(buf js.Value) (js.Value, error) {
	u8, err := a.global("Uint8Array")
	if err != nil {
		return js.Value{}, err
	}
	if ok, err := a.isAnyArrayBuffer(buf); err != nil {
		return js.Value{}, err
	} else if ok {
		return a.r.New(u8, buf)
	}
	ab, err := buf.Get("buffer")
	if err != nil {
		return js.Value{}, err
	}
	off, err := buf.Get("byteOffset")
	if err != nil {
		return js.Value{}, err
	}
	n, err := buf.Get("byteLength")
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(u8, ab, off, n)
}

func (a *api) isBufferSource(buf js.Value) (bool, error) {
	if buf.IsArrayBufferView() {
		return true, nil
	}
	return a.isAnyArrayBuffer(buf)
}

func (a *api) elementSize(buf js.Value) (float64, error) {
	e, err := buf.Get("BYTES_PER_ELEMENT")
	if err != nil || !e.ToBoolean() {
		return 1, err
	}
	return e.ToNumber()
}

// fill fills n bytes of buf at off from the host's entropy.
func (a *api) fill(buf js.Value, off, n int) error {
	view, err := a.byteView(buf)
	if err != nil {
		return err
	}
	_, err = a.call("randomFill", view, a.val(off), a.val(n))
	return err
}

func (a *api) randomFillSync(c js.FunctionCall) (js.Value, error) {
	buf := c.Argument(0)
	if ok, err := a.isBufferSource(buf); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, errors.ArgType(a.r, "buf", []string{"ArrayBuffer", "ArrayBufferView"}, buf)
	}
	es, err := a.elementSize(buf)
	if err != nil {
		return js.Value{}, err
	}
	bl, err := a.numberProp(buf, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	offset := c.Argument(1)
	if offset.IsUndefined() {
		offset = a.val(0)
	}
	off, err := a.assertOffset(offset, es, bl)
	if err != nil {
		return js.Value{}, err
	}
	var n int
	if size := c.Argument(2); size.IsUndefined() {
		n = int(bl) - off
	} else if n, err = a.assertSize(size, es, float64(off), bl); err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return buf, nil
	}
	return buf, a.fill(buf, off, n)
}

func (a *api) randomFill(c js.FunctionCall) (js.Value, error) {
	buf, offset, size, cb := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if ok, err := a.isBufferSource(buf); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, errors.ArgType(a.r, "buf", []string{"ArrayBuffer", "ArrayBufferView"}, buf)
	}
	es, err := a.elementSize(buf)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case offset.IsFunction():
		cb, offset = offset, a.val(0)
		if size, err = buf.Get("length"); err != nil {
			return js.Value{}, err
		}
	case size.IsFunction():
		cb = size
		l, err := a.numberProp(buf, "length")
		if err != nil {
			return js.Value{}, err
		}
		o, err := offset.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		size = a.val(l - o)
	default:
		if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	bl, err := a.numberProp(buf, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	off, err := a.assertOffset(offset, es, bl)
	if err != nil {
		return js.Value{}, err
	}
	var n int
	if size.IsUndefined() {
		n = int(bl) - off
	} else if n, err = a.assertSize(size, es, float64(off), bl); err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return js.Value{}, callFn(cb, js.Value{}, a.null(), buf)
	}
	return js.Value{}, a.randomJob(buf, off, n, cb)
}

// randomJob is random.js's RandomBytesJob filling n bytes of buf at off on a thread of the pool,
// whose DRBG no provider gives under fips=yes, and onJobDone calling cb with the job as this. The
// bytes are written as the job ends, on the JS goroutine: they are the arena's.
func (a *api) randomJob(buf js.Value, off, n int, cb js.Value) error {
	view, err := a.byteView(buf)
	if err != nil {
		return err
	}
	fips := defaultProperties(a.r).FIPS()
	view, buf, cb = view.Keep(), buf.Keep(), cb.Keep()
	return a.runJob("RandomBytesJob", func() (any, error) {
		if fips {
			return nil, poolDRBGFailed
		}
		return nil, nil
	}, func(job js.Value, _ any, err error) error {
		if err == nil {
			if p, ok := a.r.Bytes(view); ok && off+n <= len(p) {
				_, err = io.ReadFull(a.b.rnd, p[off:off+n])
			}
		}
		if err != nil {
			e, err := a.b.errorValue(err)
			if err != nil {
				return err
			}
			_, err = cb.Call(job, e)
			return err
		}
		_, err = cb.Call(job, a.null(), buf)
		return err
	})
}

// later runs fn after the current operation: off the loop's async queue as the binding's callbacks
// run, or as a job with no loop.
func (a *api) later(fn func() error) error {
	if loop := eventloop.Get(a.r); loop != nil {
		loop.RunAsyncErr(func() {}, func(*js.Runtime) error { return loop.CallbackScope(fn) })
		return nil
	}
	job, err := a.r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, fn() })
	if err != nil {
		return err
	}
	return a.r.QueueJob(job)
}

// randomSync fills p as randomFillSync does: a RandomBytesJob run on this thread, under
// ClearErrorOnReturn.
func (a *api) randomSync(p []byte) error {
	a.b.syncJob()
	a.b.q.clear()
	_, err := io.ReadFull(a.b.rnd, p)
	return err
}

func (a *api) randomBytes(c js.FunctionCall) (js.Value, error) {
	n, err := a.assertSize(c.Argument(0), 1, 0, math.Inf(1))
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(1)
	if !cb.IsUndefined() {
		if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	buf, err := buffer.Alloc(a.r, n)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case cb.IsUndefined():
		if n > 0 {
			a.b.syncJob()
			a.b.q.clear()
		}
		_, err := io.ReadFull(a.b.rnd, buffer.Bytes(a.r, buf))
		return buf, err
	case n == 0:
		// randomFill calls back at once for no bytes.
		return js.Value{}, callFn(cb, js.Value{}, a.null(), buf)
	}
	return js.Value{}, a.randomJob(buf, 0, n, cb)
}

const randMax = 0xFFFF_FFFF_FFFF

func (a *api) randomInt(c js.FunctionCall) (js.Value, error) {
	min, max, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	minNotSpecified := max.IsUndefined() || max.IsFunction()
	if minNotSpecified {
		cb, max, min = max, min, a.val(0)
	}
	isSync := cb.IsUndefined()
	if !isSync {
		if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
			return js.Value{}, err
		}
	}
	safe := func(v js.Value) (float64, bool) {
		if !v.IsNumber() {
			return 0, false
		}
		f, _ := v.ToNumber()
		return f, f == math.Trunc(f) && math.Abs(f) <= 1<<53-1
	}
	lo, ok := safe(min)
	if !ok {
		return js.Value{}, errors.ArgType(a.r, "min", []string{"a safe integer"}, min)
	}
	hi, ok := safe(max)
	if !ok {
		return js.Value{}, errors.ArgType(a.r, "max", []string{"a safe integer"}, max)
	}
	if hi <= lo {
		return js.Value{}, errors.OutOfRange(a.r, "max", `greater than the value of "min" (`+min.String()+`)`, max, false)
	}
	rng := hi - lo
	if !(rng <= randMax) {
		name := "max"
		if !minNotSpecified {
			name = "max - min"
		}
		return js.Value{}, errors.OutOfRange(a.r, name, "<= "+a.val(float64(randMax)).String(), a.val(rng), false)
	}
	return a.randomIntFrom(lo, hi, cb, isSync)
}

func (a *api) randomIntFrom(lo, hi float64, cb js.Value, isSync bool) (js.Value, error) {
	rng := uint64(hi - lo)
	randLimit := randMax - (randMax % rng)
	if a.randomCache == nil {
		a.randomCache = make([]byte, 6*1024)
		a.randomCacheOffset = len(a.randomCache)
	}
	for isSync || a.randomCacheOffset < len(a.randomCache) {
		if a.randomCacheOffset == len(a.randomCache) {
			if err := a.randomSync(a.randomCache); err != nil {
				return js.Value{}, err
			}
			a.randomCacheOffset = 0
		}
		var x uint64
		for _, b := range a.randomCache[a.randomCacheOffset : a.randomCacheOffset+6] {
			x = x<<8 | uint64(b)
		}
		a.randomCacheOffset += 6
		if x < randLimit {
			n := a.val(float64(x%rng) + lo)
			if isSync {
				return n, nil
			}
			return js.Value{}, a.nextTick(cb, js.Value{}, n)
		}
	}
	a.pendingInts = append(a.pendingInts, pendingInt{lo, hi, cb.Keep()})
	return js.Value{}, a.asyncRefillRandomIntCache()
}

func (a *api) asyncRefillRandomIntCache() error {
	if a.asyncFilling {
		return nil
	}
	a.asyncFilling = true
	// randomFill's RandomBytesJob, whose pool thread has no DRBG under fips=yes.
	var ferr error = poolDRBGFailed
	if !defaultProperties(a.r).FIPS() {
		_, ferr = io.ReadFull(a.b.rnd, a.randomCache)
	}
	return a.later(func() error {
		a.asyncFilling = false
		tasks := a.pendingInts
		a.pendingInts = nil
		var errorReceiver *pendingInt
		if ferr != nil && len(tasks) > 0 {
			errorReceiver, tasks = &tasks[0], tasks[1:]
		}
		if ferr == nil {
			a.randomCacheOffset = 0
		}
		for _, t := range tasks {
			if _, err := a.randomIntFrom(t.min, t.max, t.callback, false); err != nil {
				return err
			}
		}
		if errorReceiver != nil {
			e, err := a.b.errorValue(ferr)
			if err != nil {
				return err
			}
			return callFn(errorReceiver.callback, js.Value{}, e)
		}
		return nil
	})
}

// nextTick is process.nextTick(fn, ...args).
func (a *api) nextTick(fn js.Value, args ...js.Value) error {
	process, err := a.global("process")
	if err != nil {
		return err
	}
	if process.IsObject() {
		nt, err := process.Get("nextTick")
		if err != nil {
			return err
		}
		if nt.IsFunction() {
			return callFn(nt, process, append([]js.Value{fn}, args...)...)
		}
	}
	return a.later(func() error { return callFn(fn, js.Value{}, args...) })
}

func serializeUUID(p []byte) string {
	var b [36]byte
	q := [16]byte(p[:16])
	q[6] = q[6]&0x0f | 0x40
	q[8] = q[8]&0x3f | 0x80
	hex.Encode(b[0:8], q[0:4])
	b[8] = '-'
	hex.Encode(b[9:13], q[4:6])
	b[13] = '-'
	hex.Encode(b[14:18], q[6:8])
	b[18] = '-'
	hex.Encode(b[19:23], q[8:10])
	b[23] = '-'
	hex.Encode(b[24:], q[10:16])
	return string(b[:])
}

const kBatchSize = 128

func (a *api) randomUUID(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
	}
	disable := a.val(false)
	if options.ToBoolean() {
		v, err := options.Get("disableEntropyCache")
		if err != nil {
			return js.Value{}, err
		}
		if !v.IsUndefined() {
			disable = v
		}
	}
	if !disable.IsBool() {
		return js.Value{}, errors.ArgType(a.r, "options.disableEntropyCache", []string{"boolean"}, disable)
	}
	if disable.ToBoolean() {
		var p [16]byte
		if err := a.randomSync(p[:]); err != nil {
			return js.Value{}, err
		}
		return a.val(serializeUUID(p[:])), nil
	}
	if a.uuidData == nil {
		a.uuidData = make([]byte, 16*kBatchSize)
	}
	if a.uuidBatch == 0 {
		if err := a.randomSync(a.uuidData); err != nil {
			return js.Value{}, err
		}
	}
	a.uuidBatch = (a.uuidBatch + 1) % kBatchSize
	return a.val(serializeUUID(a.uuidData[a.uuidBatch*16:])), nil
}

func isException(err error) (*js.Exception, bool) {
	var ex *js.Exception
	return ex, stderrors.As(err, &ex)
}
