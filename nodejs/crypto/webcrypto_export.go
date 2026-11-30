package crypto

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"errors"
	"io"
	"math/big"

	"github.com/cloudflare/circl/sign/ed448"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// exportKey's formats (webcrypto.js's exportKeySpki, exportKeyPkcs8, exportKeyRaw, exportKeyJWK),
// KeyObject.from and keyObject.toCryptoKey, and the key generation node's Web Crypto relies on.

func isRSAKey(name string) bool {
	return name == "RSASSA-PKCS1-v1_5" || name == "RSA-PSS" || name == "RSA-OAEP"
}

func isCFRGKey(name string) bool {
	return name == "Ed25519" || name == "Ed448" || name == "X25519" || name == "X448"
}

func (w *webCrypto) exportSpki(key *cryptoKey) (js.Value, error) {
	n := key.alg.name
	if key.typ == "public" && (isRSAKey(n) || n == "ECDSA" || n == "ECDH" || isCFRGKey(n)) {
		k := key.key
		return w.jobBytes(func() ([]byte, error) { return exportKey(k, "der", "spki") })
	}
	return js.Value{}, w.domException("Unable to export a raw "+n+" "+key.typ+" key", "InvalidAccessError", js.Value{})
}

func (w *webCrypto) exportPkcs8(key *cryptoKey) (js.Value, error) {
	n := key.alg.name
	if key.typ == "private" && (isRSAKey(n) || n == "ECDSA" || n == "ECDH" || isCFRGKey(n)) {
		k := key.key
		return w.jobBytes(func() ([]byte, error) { return exportKey(k, "der", "pkcs8") })
	}
	return js.Value{}, w.domException("Unable to export a pkcs8 "+n+" "+key.typ+" key", "InvalidAccessError", js.Value{})
}

func (w *webCrypto) exportRaw(key *cryptoKey) (js.Value, error) {
	n := key.alg.name
	k := key.key
	switch n {
	case "ECDSA", "ECDH":
		if key.typ == "public" {
			return w.jobBytes(func() ([]byte, error) { return k.pub.(*ecdsa.PublicKey).Bytes() })
		}
	case "Ed25519", "Ed448", "X25519", "X448":
		if key.typ == "public" {
			return w.jobBytes(func() ([]byte, error) { return rawPublic(k) })
		}
	case "AES-CTR", "AES-CBC", "AES-GCM", "AES-KW", "HMAC":
		return w.arrayBuffer(append([]byte(nil), k.secret...))
	}
	return js.Value{}, w.domException("Unable to export a raw "+n+" "+key.typ+" key", "InvalidAccessError", js.Value{})
}

// rawPublic is a CFRG public key's bytes.
func rawPublic(k *keyData) ([]byte, error) {
	switch p := k.pub.(type) {
	case ed25519.PublicKey:
		return append([]byte(nil), p...), nil
	case ed448.PublicKey:
		return append([]byte(nil), p...), nil
	case *ecdh.PublicKey:
		return p.Bytes(), nil
	case x448Public:
		return append([]byte(nil), p[:]...), nil
	}
	return nil, errUnsupportedKey
}

func (w *webCrypto) exportJwk(key *cryptoKey) (js.Value, error) {
	o, err := w.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	usages, err := key.obj.GetKey(w.kKeyUsages)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("key_ops", usages); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("ext", key.extractable); err != nil {
		return js.Value{}, err
	}
	members, err := jwk(key.key)
	if err != nil {
		return js.Value{}, w.domException("Not yet supported", "NotSupportedError", js.Value{})
	}
	for _, m := range members {
		if err := o.Set(m[0], m[1]); err != nil {
			return js.Value{}, err
		}
	}
	setAlg := func(alg string) (js.Value, error) { return o, o.Set("alg", alg) }
	n := key.alg.name
	switch n {
	case "RSASSA-PKCS1-v1_5":
		return setAlg(jwkHashName(key.alg.hash, "rsa"))
	case "RSA-PSS":
		return setAlg(jwkHashName(key.alg.hash, "rsapss"))
	case "RSA-OAEP":
		return setAlg(jwkHashName(key.alg.hash, "rsaoaep"))
	case "ECDSA", "ECDH", "X25519", "X448":
		return o, nil
	case "Ed25519", "Ed448":
		return setAlg(n)
	case "AES-CTR", "AES-CBC", "AES-GCM", "AES-KW":
		return setAlg(aesAlgName(n, key.alg.length))
	case "HMAC":
		return setAlg(jwkHashName(key.alg.hash, "hmac"))
	}
	return js.Value{}, w.domException("Not yet supported", "NotSupportedError", js.Value{})
}

// ── KeyObject interop ───────────────────────────────────────────────────────────────────────────

// isCryptoKey is keys.js's isCryptoKey: an object with a KeyObject under kKeyObject.
func (w *webCrypto) isCryptoKey(v js.Value) (bool, error) {
	if v.IsNullish() {
		return false, nil
	}
	ko, err := v.GetKey(w.kKeyObject)
	if err != nil {
		return false, err
	}
	return !ko.IsUndefined(), nil
}

// toCryptoKey is keyObject.toCryptoKey(algorithm, extractable, keyUsages) for the KeyObject ko.
func (w *webCrypto) toCryptoKey(ko, algArg, extArg, usagesArg js.Value) (js.Value, error) {
	h, err := ko.GetKey(w.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	d, _ := w.r.HostData(h)
	k, ok := d.(*keyData)
	if !ok {
		return js.Value{}, w.r.ThrowTypeError("Invalid KeyObject")
	}
	algV, err := w.algorithmIdentifier(algArg, idlOpts{})
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "importKey")
	if err != nil {
		return js.Value{}, err
	}
	extractable := extArg.ToBoolean()
	usages, err := w.keyUsageSeq(usagesArg, idlOpts{})
	if err != nil {
		return js.Value{}, err
	}
	in := &keyInput{format: "KeyObject", key: k, object: ko}
	var res js.Value
	secret := k.kind() == "secret"
	switch {
	case secret && alg.name == "HMAC":
		res, err = w.hmacImportKey(in, alg, extractable, usages)
	case secret && (alg.name == "AES-CTR" || alg.name == "AES-CBC" || alg.name == "AES-GCM" || alg.name == "AES-KW"):
		res, err = w.aesImportKey(in, alg, extractable, usages)
	case secret && (alg.name == "HKDF" || alg.name == "PBKDF2"):
		res, err = w.importGenericSecretKey(in, alg, extractable, usages)
	case !secret && isRSAKey(alg.name):
		res, err = w.rsaImportKey(in, alg, extractable, usages)
	case !secret && (alg.name == "ECDSA" || alg.name == "ECDH"):
		res, err = w.ecImportKey(in, alg, extractable, usages)
	case !secret && isCFRGKey(alg.name):
		res, err = w.cfrgImportKey(in, alg, extractable, usages)
	default:
		return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
	}
	if err != nil {
		return js.Value{}, err
	}
	ck, err := w.keyOf(res)
	if err != nil {
		return js.Value{}, err
	}
	if len(ck.usages) == 0 && (secret || ck.typ == "private") {
		return js.Value{}, w.domException("Usages cannot be empty when importing a "+ck.typ+" key.", "SyntaxError", js.Value{})
	}
	return res, nil
}

// validator is node's validator name (internal/validators), for the errors it throws.
func (b *binding) validator(name string) (js.Value, error) {
	v, err := builtin.Require(b.r, "internal/validators")
	if err != nil {
		return js.Value{}, err
	}
	return v.Get(name)
}

// ── key generation ──────────────────────────────────────────────────────────────────────────────

func readRand(r io.Reader, b []byte) (int, error) { return io.ReadFull(r, b) }

var errRSAExponent = errors.New("error:1C8000AE:Provider routines::invalid exponent")

// generateRSA makes an RSA key of bits with public exponent e, as OpenSSL does for any odd e > 1
// and any size from 512 bits; Go's own generator (65537, 1024 bits and up) when it can.
func generateRSA(rnd io.Reader, bits, e int) (*rsa.PrivateKey, error) {
	if e < 3 || e%2 == 0 {
		return nil, errRSAExponent
	}
	if e == 65537 && bits >= 1024 {
		return rsa.GenerateKey(rnd, bits)
	}
	if bits < 512 {
		return nil, errors.New("error:1C80006F:Provider routines::key size too small")
	}
	E := big.NewInt(int64(e))
	one := big.NewInt(1)
	for {
		p, err := randomPrime(rnd, bits-bits/2)
		if err != nil {
			return nil, err
		}
		q, err := randomPrime(rnd, bits/2)
		if err != nil {
			return nil, err
		}
		if p.Cmp(q) == 0 {
			continue
		}
		n := new(big.Int).Mul(p, q)
		if n.BitLen() != bits {
			continue
		}
		pm, qm := new(big.Int).Sub(p, one), new(big.Int).Sub(q, one)
		if new(big.Int).GCD(nil, nil, E, pm).Cmp(one) != 0 || new(big.Int).GCD(nil, nil, E, qm).Cmp(one) != 0 {
			continue
		}
		lambda := new(big.Int).Div(new(big.Int).Mul(pm, qm), new(big.Int).GCD(nil, nil, pm, qm))
		d := new(big.Int).ModInverse(E, lambda)
		if d == nil {
			continue
		}
		if p.Cmp(q) < 0 {
			p, q = q, p
		}
		priv := &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: n, E: e}, D: d, Primes: []*big.Int{p, q}}
		priv.Precompute()
		return priv, nil
	}
}

// webCryptoFns are the binding functions crypto.js reaches the Web Crypto API through: the module
// (lazily, as lib/crypto.js's lazyWebCrypto), KeyObject.from and keyObject.toCryptoKey.
func (b *binding) webCryptoFns() {
	b.fn("webcrypto", func(a *args) (js.Value, error) { return webCryptoExports(b.r) })
	b.fn("isCryptoKey", func(a *args) (js.Value, error) {
		w, err := getWebCrypto(b.r)
		if err != nil {
			return js.Value{}, err
		}
		ok, err := w.isCryptoKey(a.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		return b.r.ToValue(ok)
	})
	b.fn("cryptoKeyKeyObject", func(a *args) (js.Value, error) {
		w, err := getWebCrypto(b.r)
		if err != nil {
			return js.Value{}, err
		}
		return a.Argument(0).GetKey(w.kKeyObject)
	})
	b.fn("toCryptoKey", func(a *args) (js.Value, error) {
		w, err := getWebCrypto(b.r)
		if err != nil {
			return js.Value{}, err
		}
		return w.toCryptoKey(a.Argument(0), a.Argument(1), a.Argument(2), a.Argument(3))
	})
}

// randomPrime is a prime of exactly bits bits from rnd, as crypto/rand.Prime finds one: the top two
// bits set (so a product of two has twice the bits), odd, then tested.
func randomPrime(rnd io.Reader, bits int) (*big.Int, error) {
	top := uint(bits % 8)
	if top == 0 {
		top = 8
	}
	b := make([]byte, (bits+7)/8)
	p := new(big.Int)
	for {
		if _, err := io.ReadFull(rnd, b); err != nil {
			return nil, err
		}
		b[0] &= uint8(int(1<<top) - 1)
		if top >= 2 {
			b[0] |= 3 << (top - 2)
		} else {
			b[0] |= 1
			if len(b) > 1 {
				b[1] |= 0x80
			}
		}
		b[len(b)-1] |= 1
		p.SetBytes(b)
		if p.ProbablyPrime(20) {
			return p, nil
		}
	}
}
