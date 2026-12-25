// Package crypto is Node.js's "crypto" core module, on Go's crypto libraries (the standard library,
// and golang.org/x/crypto for scrypt and ChaCha20-Poly1305) and internal/ossl, OpenSSL 3.0's
// behavior over them: hashes, HMAC, random bytes and numbers, PBKDF2, scrypt and HKDF,
// timingSafeEqual, the ciphers of OpenSSL's default and legacy providers (cipherbase.go), key
// objects, key pair generation, signatures and RSA encryption, and the Web Crypto API
// (webcrypto*.go), which globalThis.crypto is (Enable).
//
// The layering is node's own: the API (api*.go: node's lib/crypto.js and lib/internal/crypto/*.js,
// argument validation and defaults, encodings, the Hash / Hmac / Cipheriv / KeyObject / Sign
// classes, node's errors) calls binding functions (module.go) that each do one operation. One given
// a callback runs off the JS goroutine and calls back on the event loop, as node's crypto jobs run
// on libuv's thread pool.
package crypto

import (
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/pem"
	"errors"
	"io"
	"math/big"

	"github.com/cloudflare/circl/sign/ed448"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
	"github.com/samyfodil/warp/nodejs/require"
)

const ModuleName = "crypto"

// errDerive is node's error for a key derivation OpenSSL refuses.
var errDerive = errors.New("Deriving bits failed")

type binding struct {
	r     *js.Runtime
	proto js.Value    // the prototype of every handle
	fns   []namedFunc // what fn queued, for install to define
	rnd   io.Reader   // the host's entropy (hostos.Entropy)
	q     *errQueue   // OpenSSL's error queue
	// keys is internal/crypto/keys's exports.
	keys js.Value
}

// syncJob is what CryptoJob::Run does first for a job run on this thread: PrintSyncTrace.
func (b *binding) syncJob() {
	if loop := eventloop.Get(b.r); loop != nil {
		loop.PrintSyncTrace()
	}
}

// noEntropy is the entropy of a host that gives none: every read fails.
type noEntropy struct{}

func (noEntropy) Read([]byte) (int, error) {
	return 0, errors.New("the host gives no entropy source")
}

type namedFunc struct {
	name string
	f    js.Func
}

// args reads the arguments of one call. A conversion that fails leaves its error in err and a zero
// value, so a function reads what it needs and checks err once before it acts on any of it.
type args struct {
	js.FunctionCall
	b   *binding
	err error
}

func (a *args) fail(err error) {
	if a.err == nil {
		a.err = err
	}
}

func (a *args) bytes(i int) []byte {
	p, err := a.b.bytesOf(a.Argument(i))
	a.fail(err)
	return p
}

func (a *args) int(i int) int {
	n, err := a.Argument(i).ToInteger()
	a.fail(err)
	return int(n)
}

func (a *args) number(i int) float64 {
	f, err := a.Argument(i).ToNumber()
	a.fail(err)
	return f
}

// handleOf returns the Go state of the handle object that is argument i: the zero T, and a TypeError
// in a.err, when it is not one.
func handleOf[T any](a *args, i int) T {
	d, ok := a.b.r.HostData(a.Argument(i))
	t, ok2 := d.(T)
	if !ok || !ok2 {
		a.fail(a.b.r.ThrowTypeError("Invalid handle"))
	}
	return t
}

func (b *binding) newHandle(data any) (js.Value, error) { return b.r.NewHostObject(b.proto, data) }

// keyObject is the crypto module's KeyObject (SecretKeyObject, PublicKeyObject or PrivateKeyObject)
// over k.
func (b *binding) keyObject(k *keyData) (js.Value, error) {
	h, err := b.newHandle(k)
	if err != nil {
		return js.Value{}, err
	}
	class := map[string]string{"secret": "SecretKeyObject", "public": "PublicKeyObject", "private": "PrivateKeyObject"}[k.kind()]
	ctor, err := b.keys.Get(class)
	if err != nil {
		return js.Value{}, err
	}
	return b.r.New(ctor, h)
}

// bytesOf copies the bytes of a Buffer, TypedArray, DataView or ArrayBuffer: the engine's view of
// them aliases the heap and is only good until the next allocation.
func (b *binding) bytesOf(v js.Value) ([]byte, error) {
	if v.IsNullish() {
		return nil, nil
	}
	p, ok := b.r.Bytes(v)
	if !ok {
		if v.IsObject() {
			buf, err := v.Get("buffer")
			if err != nil {
				return nil, err
			}
			if buf.IsObject() { // a DataView
				ab, _ := b.r.Bytes(buf)
				var off, n int64
				for _, f := range []struct {
					name string
					dst  *int64
				}{{"byteOffset", &off}, {"byteLength", &n}} {
					prop, err := v.Get(f.name)
					if err != nil {
						return nil, err
					}
					if *f.dst, err = prop.ToInteger(); err != nil {
						return nil, err
					}
				}
				if int(off+n) <= len(ab) {
					return append([]byte(nil), ab[off:off+n]...), nil
				}
			}
		}
		return nil, b.r.ThrowTypeError("Expected a buffer")
	}
	return append([]byte(nil), p...), nil
}

func (b *binding) buf(p []byte) (js.Value, error) { return buffer.WrapBytes(b.r, p) }

// async runs work off the loop, then calls cb(err) or cb(null, value) on it, as node's crypto jobs
// do. With no event loop the work runs in place and cb runs from a promise job.
func (b *binding) async(cb js.Value, work func() (func() (js.Value, error), error)) error {
	var res func() (js.Value, error)
	var werr error
	done := func(r *js.Runtime) error {
		if werr != nil {
			e, err := b.errorValue(werr)
			if err != nil {
				return err
			}
			_, err = cb.Call(js.Value{}, e)
			return err
		}
		null, err := r.ToValue(nil)
		if err != nil {
			return err
		}
		v, err := res()
		if err != nil {
			return err
		}
		_, err = cb.Call(js.Value{}, null, v)
		return err
	}
	if loop := eventloop.Get(b.r); loop != nil {
		loop.RunAsyncErr(func() { res, werr = work() }, func(r *js.Runtime) error {
			return loop.CallbackScope(func() error { return done(r) }) // CryptoJob's MakeCallback
		})
		return nil
	}
	res, werr = work()
	job, err := b.r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, done(b.r)
	})
	if err != nil {
		return err
	}
	return b.r.QueueJob(job)
}

// errorFrom is the JS error of an operation that failed with err after left, what OpenSSL's error
// queue held: node's OpenSSL error for one OpenSSL raised (undecorated, as a job's, for an
// opensslPlain), a plain Error otherwise.
func (b *binding) errorFrom(left []string, err error) (js.Value, error) {
	if p, ok := errors.AsType[opensslPlain](err); ok {
		return opensslErrorOf(b.r, append(left, string(p)), false)
	}
	if e, ok := errors.AsType[encodeFailure](err); ok {
		return b.r.NewError("Error", string(e))
	}
	if k, ok := errors.AsType[jobFailed](err); ok {
		q := append(left, k...)
		if len(q) == 0 {
			q = []string{k.Error()}
		}
		return opensslErrorOf(b.r, q, false)
	}
	if r, ok := errors.AsType[osslRaised](err); ok {
		return cryptoError(b.r, append(left, r...), false)
	}
	if msg := err.Error(); opensslMessage.MatchString(msg) {
		return cryptoError(b.r, append(left, msg), peeked(msg))
	}
	return b.r.NewGoError(err)
}

// throwPopped is ThrowCryptoError of an error OpenSSL raised and its caller popped again: err is
// the message, with what the queue held before, newest first, in opensslErrorStack.
func (b *binding) throwPopped(err error) error {
	return nerrors.Throw(cryptoError(b.r, append([]string{err.Error()}, b.q.take()...), false))
}

// errorValue is the error an asynchronous operation's callback gets: its job ran on a thread of
// the pool, whose error queue held nothing before.
func (b *binding) errorValue(err error) (js.Value, error) { return b.errorFrom(nil, err) }

// throw throws the error of a synchronous operation, which reports what the error queue held when
// OpenSSL raised err.
func (b *binding) throw(err error) error {
	var left []string
	_, plain := errors.AsType[opensslPlain](err)
	_, job := errors.AsType[jobFailed](err)
	if plain || job || opensslMessage.MatchString(err.Error()) {
		left = b.q.take()
	}
	return nerrors.Throw(b.errorFrom(left, err))
}

// exportEncrypted is WritePrivateKey of k as format and typ, encrypted with c under pass. It runs
// under MarkPopErrorOnReturn: a failure throws the oldest error queued, with the errors queued
// before the call, and its own errors go.
func (b *binding) exportEncrypted(k *keyData, format, typ string, c *ossl.Cipher, pass []byte) ([]byte, error) {
	der, err := exportKey(k, "der", typ)
	if err != nil {
		return nil, b.throw(err)
	}
	q := &b.q.Queue
	q.SetMark()
	var out []byte
	var ok bool
	if typ == "pkcs8" {
		out, ok = ossl.EncryptPKCS8(q, b.rnd, c, pass, der)
		if ok && format == "pem" {
			out = pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: out})
		}
	} else {
		out, ok = ossl.EncryptPEM(q, b.rnd, pemTypes[typ], c, pass, der)
	}
	first, queued := q.Peek()
	q.PopToMark()
	switch {
	case ok:
		return out, nil
	case !queued:
		return nil, nerrors.Throw(b.r.NewError("Error", "Failed to encode private key"))
	}
	if left := b.q.take(); len(left) > 0 {
		return nil, nerrors.Throw(cryptoError(b.r, left, true))
	}
	return nil, nerrors.Throw(cryptoError(b.r, []string{first.String()}, false))
}

// pemTypes are the PEM types of the private key encodings PEM_ASN1_write_bio writes.
var pemTypes = map[string]string{"pkcs1": "RSA PRIVATE KEY", "sec1": "EC PRIVATE KEY"}

// parsedKey is the key KeyObjectData's GetPrivateKeyFromJs (wantPrivate) or
// GetPublicOrPrivateKeyFromJs parses from data with the passphrase pass (nil for none), the public
// half of a private key for the latter, or the error it throws. It runs under KeyObjectHandle::Init's
// MarkPopErrorOnReturn: the errors it raises and does not throw are popped.
func (b *binding) parsedKey(data []byte, format, typ string, pass []byte, wantPrivate bool) (*keyData, error) {
	b.q.SetMark()
	k, err := b.publicOrPrivateKey(data, format, typ, pass, wantPrivate)
	if err == errNeedPassphrase {
		b.q.PopToMark()
		return nil, nerrors.Coded(b.r, "TypeError", "ERR_MISSING_PASSPHRASE", "Passphrase required for encrypted key")
	}
	if err != nil {
		return nil, err
	}
	b.q.PopToMark()
	if !wantPrivate {
		k = k.publicHalf()
	}
	return k, nil
}

func (b *binding) publicOrPrivateKey(data []byte, format, typ string, pass []byte, wantPrivate bool) (*keyData, error) {
	switch {
	case wantPrivate:
	case format == "pem":
		// TryParsePublicKeyPEM, whose failure to find a public key leaves its errors queued for
		// TryParsePrivateKey.
		k, err := ossl.ReadPublicKey(data)
		if k != nil {
			return b.keyData(k)
		}
		b.raised(err)
	case typ == "spki" || typ == "pkcs1" && !ossl.IsRSAPrivateKey(data):
		k, err := ossl.ParsePublicKey(data, typ)
		if k != nil {
			return b.keyData(k)
		}
		b.raised(err)
		return nil, b.throwMessage("Failed to read asymmetric key")
	}
	return b.privateKey(data, format, typ, pass)
}

// errNeedPassphrase is ncrypto's NEED_PASSPHRASE: a key encrypted, read with no passphrase.
var errNeedPassphrase = errors.New("passphrase required")

// privateKey is node's TryParsePrivateKey, which fails on any error queued, even with a key
// (ncrypto's keyOrError).
func (b *binding) privateKey(data []byte, format, typ string, pass []byte) (*keyData, error) {
	var k any
	var read bool // OpenSSL read a key, which k has unless Go has no type for it
	hadPass := pass != nil
	if format == "pem" {
		k, read = b.q.ReadPrivateKey(data, pass)
	} else {
		k, read = b.q.ParsePrivateKey(data, typ, pass)
		hadPass = hadPass && typ == "pkcs8" && ossl.IsEncryptedPrivateKeyInfo(data)
	}
	if first, ok := b.q.Peek(); ok {
		if first == errBadPasswordRead && !hadPass {
			return nil, errNeedPassphrase
		}
		return nil, b.throwQueued()
	}
	if !read {
		return nil, b.throwMessage("Failed to read private key")
	}
	if defaultProperties(b.r).FIPS() {
		// Under fips=yes d2i_PrivateKey of an EC_KEY fetches no key management to import it into,
		// and the ED25519 and ED448 decoders fetch no digest to make the public key with, nor
		// does the legacy reading PEM_read_bio_PrivateKey falls back on.
		switch k.(type) {
		case ed25519.PrivateKey, ed448.PrivateKey:
			b.q.leave(ecxFIPSDecode...)
			return nil, b.throwQueued()
		case *ossl.ECPrivateKey:
			if format == "der" && typ == "sec1" {
				return nil, b.throw(errFetch)
			}
		}
	}
	return b.keyData(k)
}

// legacyForm is evp_pkey_get_legacy of k's EVP_PKEY, whose failure leaves the errors of exporting
// the provider's key to a legacy one.
func (b *binding) legacyForm(k *keyData) bool {
	if k.legacyKey().form(defaultProperties(b.r).FIPS()) {
		return true
	}
	b.q.leave(legacyExportFailed...)
	return false
}

var legacyExportFailed = []ossl.Raised{
	{Lib: ossl.LibEVP, Reason: "unsupported"}, {Lib: ossl.LibEVP, Reason: "malloc failure"},
	{Lib: ossl.LibEVP, Reason: "keymgmt export failure"},
}

var (
	errBadPasswordRead = ossl.Raised{Lib: ossl.LibPEM, Reason: "bad password read"}
	noPublicFromECX    = ossl.Raised{Lib: ossl.LibEC, Reason: "failed making public key"}
	ecxFIPSDecode      = []ossl.Raised{{Lib: ossl.LibDecoder, Reason: "unsupported"}, mdFetchFailed, noPublicFromECX, noPublicFromECX}
)

// keyData is the keyData of a key ossl read, which fails as the decoders' failure when it is one a
// KeyObject cannot hold.
func (b *binding) keyData(k any) (*keyData, error) {
	if d := osslKeyData(k); d != nil {
		return d, nil
	}
	return nil, b.throw(errUnsupportedKey)
}

// raised queues the errors err holds, which OpenSSL raised and left.
func (b *binding) raised(err error) {
	if e, ok := errors.AsType[*ossl.Error](err); ok {
		b.q.leave(e.Errors()...)
	}
}

// throwMessage is ThrowCryptoError with no error code: an Error of message, with what the queue
// held newest first in opensslErrorStack.
func (b *binding) throwMessage(message string) error {
	return nerrors.Throw(opensslErrorOf(b.r, append([]string{message}, b.q.take()...), false))
}

// fn queues f as the binding function name, which install defines.
func (b *binding) fn(name string, f func(a *args) (js.Value, error)) {
	b.fns = append(b.fns, namedFunc{name, func(c js.FunctionCall) (js.Value, error) {
		return f(&args{FunctionCall: c, b: b})
	}})
}

func (b *binding) install() error {
	vm := b.r
	b.webCryptoFns()
	// ── hashes and HMAC ──
	// hashNew is new Hash(algorithm, xofLen, algorithmId, algorithmCache).
	b.fn("hashNew", func(a *args) (js.Value, error) {
		id, err := a.Argument(2).ToInt32()
		if err != nil {
			return js.Value{}, err
		}
		d, err := digestImplementation(vm, a.Argument(0), id, a.Argument(3))
		if errors.Is(err, errFetch) {
			return js.Value{}, b.throwDigestInit(true)
		}
		if err != nil || d == nil {
			return js.Value{}, err
		}
		xofLen := -1
		if !a.Argument(1).IsUndefined() {
			xofLen = a.int(1)
			if a.err != nil {
				return js.Value{}, a.err
			}
			if d.xof == nil && xofLen != d.size {
				return vm.ToValue(false)
			}
		}
		return b.newHandle(newHashState(d, xofLen))
	})
	b.fn("hmacNew", func(a *args) (js.Value, error) {
		d, err := fetchDigest(vm, a.Argument(0).String())
		if err != nil {
			return js.Value{}, b.throwDigestInit(false)
		}
		if d == nil {
			return js.Value{}, nil
		}
		if d.xof != nil {
			return vm.ToValue(false) // OpenSSL cannot key an XOF
		}
		key := a.bytes(1)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return b.newHandle(newHMAC(d, key))
	})
	b.fn("hashUpdate", func(a *args) (js.Value, error) {
		h, data := handleOf[*hashState](a, 0), a.bytes(1)
		if a.err != nil {
			return js.Value{}, a.err
		}
		h.write(data)
		return js.Value{}, nil
	})
	b.fn("hashDigest", func(a *args) (js.Value, error) {
		h := handleOf[*hashState](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return b.buf(h.sum())
	})
	b.fn("hashCopy", func(a *args) (js.Value, error) {
		xofLen := -1
		if !a.Argument(1).IsUndefined() {
			xofLen = a.int(1)
		}
		h := handleOf[*hashState](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		s, err := h.clone(xofLen)
		if err != nil {
			return js.Value{}, err
		}
		return b.newHandle(s)
	})
	b.fn("hashNames", func(*args) (js.Value, error) { return vm.ToValue(hashNames(legacyProvider(vm))) })
	b.fn("hashSize", func(a *args) (js.Value, error) {
		if d := lookupDigest(a.Argument(0).String()); d != nil {
			return vm.ToValue(d.size)
		}
		return js.Value{}, nil
	})

	// ── random ──
	b.fn("randomFill", func(a *args) (js.Value, error) {
		// (buffer, offset, size[, callback]): the bytes are written in place, on the JS goroutine
		// even for the callback form (they alias the heap); only the callback is deferred.
		off, n := a.int(1), a.int(2)
		if a.err != nil {
			return js.Value{}, a.err
		}
		p, ok := vm.Bytes(a.Argument(0)) // after the conversions, which can run JS and move the heap
		if !ok || off < 0 || off+n > len(p) {
			return js.Value{}, vm.ThrowTypeError("Invalid buffer")
		}
		cb := a.Argument(3)
		if !cb.IsFunction() && n > 0 {
			b.syncJob()
			b.q.clear() // the job runs on this thread, under ClearErrorOnReturn
		}
		if cb.IsFunction() && defaultProperties(vm).FIPS() {
			return js.Value{}, b.async(cb, func() (func() (js.Value, error), error) { return nil, poolDRBGFailed })
		}
		if _, err := io.ReadFull(b.rnd, p[off:off+n]); err != nil {
			return js.Value{}, err
		}
		if cb.IsFunction() {
			err := b.async(cb, func() (func() (js.Value, error), error) {
				return func() (js.Value, error) { return js.Value{}, nil }, nil
			})
			return js.Value{}, err
		}
		return js.Value{}, nil
	})

	// ── key derivation ──
	derive := func(a *args, cbIdx int, work func() ([]byte, error), arrayBuffer bool) (js.Value, error) {
		wrap := func(p []byte) (js.Value, error) {
			if arrayBuffer {
				return vm.NewArrayBuffer(p)
			}
			return b.buf(p)
		}
		if cb := a.Argument(cbIdx); cb.IsFunction() {
			err := b.async(cb, func() (func() (js.Value, error), error) {
				p, err := work()
				return func() (js.Value, error) { return wrap(p) }, err
			})
			return js.Value{}, err
		}
		b.syncJob()
		b.q.clear() // ncrypto's pbkdf2, scrypt and hkdf run under ClearErrorOnReturn
		p, err := work()
		if err != nil {
			return js.Value{}, b.throw(err)
		}
		return wrap(p)
	}
	b.fn("pbkdf2", func(a *args) (js.Value, error) {
		// (password, salt, iterations, keylen, digest[, callback])
		pass, salt := a.bytes(0), a.bytes(1)
		iter, keylen := a.int(2), a.int(3)
		if a.err != nil {
			return js.Value{}, a.err
		}
		d, usable := kdfDigest(vm, a.Argument(4).String())
		if d == nil {
			return vm.ToValue(nil) // crypto.js throws ERR_CRYPTO_INVALID_DIGEST
		}
		return derive(a, 5, func() ([]byte, error) {
			if keylen == 0 || !usable {
				return nil, errDerive // OpenSSL derives no zero-length key
			}
			return pbkdf2Key(d, pass, salt, iter, keylen)
		}, false)
	})
	b.fn("scrypt", func(a *args) (js.Value, error) {
		// (password, salt, N, r, p, maxmem, keylen[, callback])
		pass, salt := a.bytes(0), a.bytes(1)
		n, r, p := a.int(2), a.int(3), a.int(4)
		maxmem, keylen := a.number(5), a.int(6)
		if a.err != nil {
			return js.Value{}, a.err
		}
		// EVP_PBE_scrypt_ex fetches the KDF, which no provider answers under fips=yes; then OpenSSL's
		// checks: N a power of two above 1, and 128 * N * r (plus the p lanes) within maxmem.
		if defaultProperties(vm).FIPS() {
			b.q.leave(mdFetchFailed)
			return vm.ToValue(false)
		}
		if n < 2 || n&(n-1) != 0 || r < 1 || p < 1 {
			return vm.ToValue(false)
		}
		if float64(128)*float64(n)*float64(r)+float64(128)*float64(r)*float64(p) > maxmem {
			return vm.ToValue("memory")
		}
		return derive(a, 7, func() ([]byte, error) {
			if keylen == 0 {
				return []byte{}, nil
			}
			return scryptKey(pass, salt, n, r, p, keylen)
		}, false)
	})
	b.fn("hkdf", func(a *args) (js.Value, error) {
		// (digest, key, salt, info, length[, callback]) → an ArrayBuffer
		d, usable := kdfDigest(vm, a.Argument(0).String())
		if d == nil {
			return vm.ToValue(nil)
		}
		ikm, salt, info := a.bytes(1), a.bytes(2), a.bytes(3)
		length := a.int(4)
		if a.err != nil {
			return js.Value{}, a.err
		}
		if length > 255*d.size {
			return vm.ToValue(false)
		}
		return derive(a, 5, func() ([]byte, error) {
			if length == 0 || !usable {
				return nil, errDerive
			}
			return hkdfKey(d, ikm, salt, info, length)
		}, true)
	})
	b.fn("timingSafeEqual", func(a *args) (js.Value, error) {
		x, y := a.bytes(0), a.bytes(1)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return vm.ToValue(len(x) == len(y) && subtle.ConstantTimeCompare(x, y) == 1)
	})

	// ── keys ──
	b.fn("keySecret", func(a *args) (js.Value, error) {
		secret := a.bytes(0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return b.newHandle(&keyData{secret: secret})
	})
	b.fn("keyParse", func(a *args) (js.Value, error) {
		// (data, format, type, wantPrivate, passphrase) → a handle
		var data, pass []byte
		if arg := a.Argument(0); arg.IsString() {
			data = []byte(arg.String())
		} else {
			data = a.bytes(0)
		}
		if !a.Argument(4).IsUndefined() {
			pass = append([]byte{}, a.bytes(4)...)
		}
		if a.err != nil {
			return js.Value{}, a.err
		}
		k, err := b.parsedKey(data, a.Argument(1).String(), a.Argument(2).String(), pass, a.Argument(3).ToBoolean())
		if err != nil {
			return js.Value{}, err
		}
		return b.newHandle(k)
	})
	b.fn("keyFromJwk", func(a *args) (js.Value, error) {
		// (jwk object, wantPrivate)
		o := a.Argument(0)
		m := map[string]string{}
		keys, err := o.Keys()
		if err != nil {
			return js.Value{}, err
		}
		for _, k := range keys {
			v, err := o.Get(k)
			if err != nil {
				return js.Value{}, err
			}
			if v.IsString() {
				m[k] = v.String()
			}
		}
		// EVP_PKEY_new_raw_private_key_ex and its public kin fetch the key management, which no
		// provider answers under fips=yes.
		if m["kty"] == "OKP" && defaultProperties(vm).FIPS() {
			return js.Value{}, nil
		}
		k, err := jwkImport(m, a.Argument(1).ToBoolean())
		if e, ok := errors.AsType[errInvalidJWK](err); ok {
			return js.Value{}, nerrors.Coded(vm, "TypeError", "ERR_CRYPTO_INVALID_JWK", string(e))
		}
		if err != nil {
			return js.Value{}, nil
		}
		return b.newHandle(k)
	})
	b.fn("keyPublic", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return b.newHandle(k.publicHalf())
	})
	b.fn("keyType", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return vm.ToValue(k.kind())
	})
	b.fn("keyAsymmetricType", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		t := k.asymmetricKeyType()
		if t == "" {
			return js.Value{}, nil
		}
		return vm.ToValue(t)
	})
	b.fn("keyDetails", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		o, err := vm.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		rsaDetails := func(p *rsa.PublicKey, more ...prop) (js.Value, error) {
			exponent, err := vm.NewBigInt(big.NewInt(int64(p.E)))
			if err != nil {
				return js.Value{}, err
			}
			return o, setProps(o, append([]prop{{"modulusLength", p.N.BitLen()}, {"publicExponent", exponent}}, more...))
		}
		// The details of RSA, RSA-PSS, DSA and EC keys are read off their legacy keys. node v23.11.1
		// aborts on an EC key's without one (GetEcKeyDetail's CHECK), which this leaves empty.
		switch k.pub.(type) {
		case *rsa.PublicKey, *ossl.RSAPSSPublicKey, *ossl.ECPublicKey:
			if !b.legacyForm(k) {
				return o, nil
			}
		}
		switch p := k.pub.(type) {
		case *rsa.PublicKey:
			return rsaDetails(p)
		case *ossl.RSAPSSPublicKey:
			s := p.Params
			if s == nil {
				return rsaDetails(p.Key)
			}
			return rsaDetails(p.Key, prop{"hashAlgorithm", pssDigestName(s.Hash)},
				prop{"mgf1HashAlgorithm", pssDigestName(s.MGF1Hash)}, prop{"saltLength", s.SaltLength})
		case *ossl.DSAPublicKey:
			// GetDsaKeyDetail exports the key to a legacy DSA, which fails for a negative public key.
			if !b.legacyForm(k) || p.Y.Sign() < 0 {
				return o, nil
			}
			return o, setProps(o, []prop{{"modulusLength", p.P.BitLen()}, {"divisorLength", p.Q.BitLen()}})
		case *ossl.ECPublicKey:
			// An SM2 key has no details.
			if p.SM2 {
				return o, nil
			}
			return o, setProps(o, []prop{{"namedCurve", curveName(p.Group.Curve)}})
		}
		return o, nil
	})
	b.fn("keySymmetricSize", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return vm.ToValue(len(k.secret))
	})
	b.fn("keySecretBytes", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return b.buf(append([]byte(nil), k.secret...))
	})
	b.fn("keyExport", func(a *args) (js.Value, error) {
		// (handle, format pem|der, type[, cipher, passphrase]) → a PEM string or a DER Buffer
		format, typ := a.Argument(1).String(), a.Argument(2).String()
		k := handleOf[*keyData](a, 0)
		var c *ossl.Cipher
		var pass []byte
		if name := a.Argument(3); name.IsString() {
			if c = ossl.CipherByName(name.String(), b.q.P.Legacy); c == nil {
				return js.Value{}, nerrors.Coded(b.r, "Error", "ERR_CRYPTO_UNKNOWN_CIPHER", "Unknown cipher")
			}
			pass = a.bytes(4)
		}
		if a.err != nil {
			return js.Value{}, a.err
		}
		// PKCS#1 and SEC1 are written from the key's legacy RSA or EC_KEY.
		_, isRSA := k.pub.(*rsa.PublicKey)
		_, isEC := k.pub.(*ossl.ECPublicKey)
		if (typ == "pkcs1" && isRSA || typ == "sec1" && isEC) && !k.legacyKey().form(defaultProperties(vm).FIPS()) {
			return js.Value{}, b.throwPopped(errFetch)
		}
		if c != nil {
			out, err := b.exportEncrypted(k, format, typ, c, pass)
			switch {
			case err != nil:
				return js.Value{}, err
			case format == "der":
				return b.buf(out)
			}
			return vm.ToValue(string(out))
		}
		out, err := exportKey(k, format, typ)
		if err != nil {
			return js.Value{}, b.throw(err)
		}
		if format == "pem" {
			return vm.ToValue(string(out))
		}
		return b.buf(out)
	})
	b.fn("keyExportJwk", func(a *args) (js.Value, error) {
		k := handleOf[*keyData](a, 0)
		if a.err != nil {
			return js.Value{}, a.err
		}
		// ExportJWKRsaKey and ExportJWKEcKey read the legacy key: an RSA key without one exports
		// nothing, and node v23.11.1 aborts on an EC key's (a CHECK), which this exports nothing for.
		switch k.pub.(type) {
		case *rsa.PublicKey, *ossl.ECPublicKey:
			if !b.legacyForm(k) {
				return js.Value{}, nil
			}
		}
		members, err := jwk(k)
		if errors.Is(err, errJWKUnsupported) {
			return js.Value{}, nerrors.Coded(vm, "Error", "ERR_CRYPTO_JWK_UNSUPPORTED_KEY_TYPE", err.Error())
		}
		if e, ok := errors.AsType[errJWKCurve](err); ok {
			return js.Value{}, nerrors.Coded(vm, "Error", "ERR_CRYPTO_JWK_UNSUPPORTED_CURVE", string(e))
		}
		if err != nil {
			return js.Value{}, b.throw(err)
		}
		o, err := vm.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		props := make([]prop, len(members))
		for i, m := range members {
			props[i] = prop{m[0], m[1]}
		}
		return o, setProps(o, props)
	})
	b.fn("keyEquals", func(a *args) (js.Value, error) {
		x, y := handleOf[*keyData](a, 0), handleOf[*keyData](a, 1)
		if a.err != nil {
			return js.Value{}, a.err
		}
		return vm.ToValue(x.equals(y))
	})
	b.fn("generateKeyPair", b.generateKeyPair)

	// ── signatures and RSA encryption ──
	signOptions := func(a *args, i int, stream bool) signOpts {
		// (padding|undefined, saltLength|undefined, dsaEncoding). Without a padding, or for
		// crypto.sign and crypto.verify with one that is not a uint32, the key's default.
		o := signOpts{padding: rsaPKCS1Padding, stream: stream}
		if p := a.Argument(i); !p.IsUndefined() {
			if n := a.int(i); stream || n >= 0 {
				o.padding, o.hasPadding = n, true
			}
		}
		if s := a.Argument(i + 1); !s.IsUndefined() {
			o.saltLength, o.hasSalt = a.int(i+1), true
		}
		o.p1363 = a.Argument(i + 2).EqualsString("ieee-p1363")
		return o
	}
	opts := func(a *args, i int) (signOpts, error) {
		// (digest|undefined, padding, saltLength, dsaEncoding)
		o := signOptions(a, i+1, false)
		if arg := a.Argument(i); !arg.IsNullish() {
			d := lookupDigest(arg.String())
			if d == nil {
				return o, errInvalidDigest
			}
			o.d = d
		}
		return o, nil
	}
	// fipsKeytype is what a Sign's or a Verify's final throws under fips=yes: EVP_PKEY_sign_init
	// finds no provider with the key's signature.
	fipsKeytype := func() error {
		if defaultProperties(vm).FIPS() {
			return b.throw(osslRaised{errNoKeytypeOp.String()})
		}
		return nil
	}
	// signFinal and verifyFinal end a Sign's or a Verify's digest; EdDSA has none to end.
	streamState := func(a *args, k *keyData) (*signState, error) {
		if k.eddsa() {
			return nil, nerrors.Coded(vm, "Error", "ERR_CRYPTO_UNSUPPORTED_OPERATION", "Unsupported crypto operation")
		}
		s := handleOf[*signState](a, 1)
		if a.err != nil {
			return nil, a.err
		}
		if s.h == nil {
			return nil, nerrors.Coded(vm, "Error", "ERR_CRYPTO_INVALID_STATE", "Not initialised")
		}
		return s, nil
	}
	b.fn("signFinal", func(a *args) (js.Value, error) {
		// (key, Sign handle, padding, saltLength, dsaEncoding)
		k, o := handleOf[*keyData](a, 0), signOptions(a, 2, true)
		if a.err != nil {
			return js.Value{}, a.err
		}
		s, err := streamState(a, k)
		if err != nil {
			return js.Value{}, err
		}
		if err := fipsKeytype(); err != nil {
			return js.Value{}, err
		}
		sum := s.h.sum()
		s.h, o.d = nil, s.d
		sig, err := signDigest(b.rnd, k, sum, o)
		if err != nil {
			return js.Value{}, b.throw(signFailure(err))
		}
		return b.buf(sig)
	})
	b.fn("verifyFinal", func(a *args) (js.Value, error) {
		// (key, Verify handle, signature, padding, saltLength, dsaEncoding): false for a signature
		// that does not verify and for options the key does not take
		k, sig, o := handleOf[*keyData](a, 0), a.bytes(2), signOptions(a, 3, true)
		if a.err != nil {
			return js.Value{}, a.err
		}
		s, err := streamState(a, k)
		if err != nil {
			return js.Value{}, err
		}
		if err := fipsKeytype(); err != nil {
			return js.Value{}, err
		}
		if n := rsBytes(k.pub); o.p1363 && n > 0 && len(sig) != 2*n {
			return js.Value{}, nerrors.Coded(vm, "Error", "ERR_CRYPTO_OPERATION_FAILED", "Malformed signature")
		}
		sum := s.h.sum()
		s.h, o.d = nil, s.d
		res, err := verifyDigest(k, sum, sig, o)
		if errors.Is(err, errNotSigningKey) {
			return js.Value{}, b.throw(signFailure(err))
		}
		return vm.ToValue(res)
	})
	b.fn("sign", func(a *args) (js.Value, error) {
		// (key, data, digest, padding, saltLength, dsaEncoding[, callback])
		k, data := handleOf[*keyData](a, 0), a.bytes(1)
		o, err := opts(a, 2)
		if a.err != nil {
			return js.Value{}, a.err
		}
		if err != nil {
			return js.Value{}, b.throw(err)
		}
		p := providers(vm)
		run := func() ([]byte, error) {
			if err := sigverInit(k, o, p); err != nil {
				return nil, err
			}
			return sign(b.rnd, k, data, o)
		}
		if cb := a.Argument(6); cb.IsFunction() {
			err := b.async(cb, func() (func() (js.Value, error), error) {
				sig, err := run()
				return func() (js.Value, error) { return b.buf(sig) }, signJobFailure(err)
			})
			return js.Value{}, err
		}
		b.syncJob()
		sig, err := run()
		if err != nil {
			return js.Value{}, b.throw(signFailure(err))
		}
		return b.buf(sig)
	})
	b.fn("verify", func(a *args) (js.Value, error) {
		// (key, data, signature, digest, padding, saltLength, dsaEncoding[, callback])
		k, data, sig := handleOf[*keyData](a, 0), a.bytes(1), a.bytes(2)
		o, err := opts(a, 3)
		if a.err != nil {
			return js.Value{}, a.err
		}
		if err != nil {
			return js.Value{}, b.throw(err)
		}
		p := providers(vm)
		run := func() (bool, error) {
			if err := sigverInit(k, o, p); err != nil {
				return false, err
			}
			return verify(k, data, sig, o)
		}
		if cb := a.Argument(7); cb.IsFunction() {
			err := b.async(cb, func() (func() (js.Value, error), error) {
				res, err := run()
				return func() (js.Value, error) { return vm.ToValue(res) }, signJobFailure(err)
			})
			return js.Value{}, err
		}
		b.syncJob()
		res, err := run()
		if err != nil {
			return js.Value{}, b.throw(signFailure(err))
		}
		return vm.ToValue(res)
	})
	b.fn("rsaCrypt", func(a *args) (js.Value, error) {
		// (op, key, data, padding, oaepHash|undefined, oaepLabel|undefined)
		op, k, data, padding := a.Argument(0).String(), handleOf[*keyData](a, 1), a.bytes(2), a.int(3)
		if a.err != nil {
			return js.Value{}, a.err
		}
		var h *digest
		if arg := a.Argument(4); !arg.IsUndefined() {
			if h = lookupDigest(arg.String()); h == nil {
				return js.Value{}, nerrors.Coded(vm, "Error", "ERR_OSSL_EVP_INVALID_DIGEST", "Invalid digest used")
			}
		}
		// EVP_PKEY_encrypt_init and its kin, then the OAEP digest's fetch.
		p := providers(vm)
		if p.Props.FIPS() {
			return js.Value{}, b.throw(osslRaised{errNoKeytypeOp.String()})
		}
		if h != nil && !p.Fetch(h.legacy) {
			return js.Value{}, b.throw(errFetch)
		}
		label := a.bytes(5)
		if a.err != nil {
			return js.Value{}, a.err
		}
		var out []byte
		var err error
		switch op {
		case "publicEncrypt":
			out, err = rsaPublicEncrypt(b.rnd, k, data, padding, h, label)
		case "privateDecrypt":
			out, err = rsaPrivateDecrypt(k, data, padding, h, label)
		case "privateEncrypt":
			out, err = rsaPrivateEncrypt(k, data, padding)
		case "publicDecrypt":
			out, err = rsaPublicDecrypt(k, data, padding)
		}
		if err != nil {
			return js.Value{}, b.throw(poppedError(err))
		}
		return b.buf(out)
	})

	// ── Web Crypto ──
	b.fn("digestAsync", func(a *args) (js.Value, error) {
		// (name, data, callback): subtle.digest's job, an ArrayBuffer
		d := lookupDigest(a.Argument(0).String())
		data := a.bytes(1)
		if a.err != nil {
			return js.Value{}, a.err
		}
		err := b.async(a.Argument(2), func() (func() (js.Value, error), error) {
			h := d.new()
			h.Write(data)
			sum := h.Sum(nil)
			return func() (js.Value, error) { return vm.NewArrayBuffer(sum) }, nil
		})
		return js.Value{}, err
	})
	return nil
}

type prop struct {
	key string
	v   any
}

func setProps(o js.Value, props []prop) error {
	for _, p := range props {
		if err := o.Set(p.key, p.v); err != nil {
			return err
		}
	}
	return nil
}

// Require is the module's loader.
func Require(r *js.Runtime, module js.Value) error {
	proto, err := r.NewObject()
	if err != nil {
		return err
	}
	b := &binding{r: r, proto: proto, rnd: hostos.EntropyReader(r.Host()), q: errorQueue(r)}
	if b.rnd == nil {
		b.rnd = noEntropy{}
	}
	if err := b.install(); err != nil {
		return err
	}
	u, err := utilOf(r)
	if err != nil {
		return err
	}
	a := &api{r: r, b: b, u: u, kHandle: u.kHandle, kKeyObject: u.kKeyObject, fns: make(map[string]js.Func, len(b.fns)),
		kf: goutil.NewFrames(r, "node:internal/crypto/keys")}
	for _, f := range b.fns {
		a.fns[f.name] = f.f
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	if err := a.build(exports); err != nil {
		return err
	}
	r.SetData(bindingKey{}, b)
	x509, err := x509Of(r)
	if err != nil {
		return err
	}
	return exports.Set("X509Certificate", x509.ctor)
}

func builtinCrypto(r *js.Runtime) (js.Value, error) { return builtin.Binding(r, "crypto") }

// cryptoBinding is internalBinding('crypto') (src/crypto/): node's lib's view of the crypto
// module (its KeyObject classes) and the X509Certificate class; the TLS module adds its
// SecureContext.
func cryptoBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := x509Extend(r, o); err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"getCachedAliases", 0, func(js.FunctionCall) (js.Value, error) { return cachedAliases(r) }},
		{"getCiphers", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(guardedCipherNames(r)) }},
		{"getCurves", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(builtinCurveNames()) }},
		{"getHashes", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(listedHashes(r)) }},
		// Go's crypto keeps no secure heap: none of it is used.
		{"secureHeapUsed", 0, func(js.FunctionCall) (js.Value, error) { return r.NewBigInt(new(big.Int)) }},
		// Go's TLS takes RSA keys of 1024 bits and more, OpenSSL's level 1 (80 bits of security).
		{"getOpenSSLSecLevelCrypto", 0, func(js.FunctionCall) (js.Value, error) { return r.ToValue(1) }},
	} {
		m, err := r.NewScopedMethod(f.name, f.length, f.fn)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(f.name, m); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// Enable makes globalThis.crypto node's: the Web Crypto API's Crypto object (require('crypto').webcrypto),
// loaded the first time it is read, as node does.
func Enable(r *js.Runtime) error {
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	getter, err := r.NewFunction("get crypto", func(js.FunctionCall) (js.Value, error) {
		c, err := require.Require(r, ModuleName)
		if err != nil {
			return js.Value{}, err
		}
		return c.Get("webcrypto")
	})
	if err != nil {
		return err
	}
	return g.DefineAccessorProperty("crypto", getter, js.Value{}, true, true)
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
	builtin.RegisterBinding("crypto", cryptoBinding)
}
