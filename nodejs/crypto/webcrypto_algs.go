package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/cloudflare/circl/sign/ed448"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/ec"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

// The algorithm modules of node's Web Crypto: aes.js, mac.js, keys.js's generic secret keys,
// rsa.js, ec.js, cfrg.js, hkdf.js, pbkdf2.js and diffiehellman.js's ecdhDeriveBits.

// keyInput is importKey's keyData: raw bytes (raw, spki, pkcs8), a converted JsonWebKey, or a
// KeyObject's key (toCryptoKey).
type keyInput struct {
	format string
	raw    []byte
	jwk    map[string]any
	key    *keyData
	object js.Value // the KeyObject itself, for format KeyObject
}

func (in *keyInput) jwkString(name string) (string, bool) {
	v, ok := in.jwk[name].(string)
	return v, ok
}

// keyGen is a generateKey: the key made off the loop, the CryptoKey (or pair) made of it on it.
type keyGen struct {
	pair     bool
	generate func() (*keyData, error)
	make     func(*keyData) (js.Value, error)
	failed   func(error) (js.Value, error)
}

// webDigest is the digest a Web Crypto hash name names.
func webDigest(name string) *digest {
	switch name {
	case "SHA-1":
		return digests["sha1"]
	case "SHA-256":
		return digests["sha256"]
	case "SHA-384":
		return digests["sha384"]
	case "SHA-512":
		return digests["sha512"]
	}
	return nil
}

func blockSize(name string) int {
	switch name {
	case "SHA-1", "SHA-256":
		return 512
	case "SHA-384", "SHA-512":
		return 1024
	}
	return 0
}

func digestSize(name string) int {
	switch name {
	case "SHA-1":
		return 20
	case "SHA-256":
		return 32
	case "SHA-384":
		return 48
	case "SHA-512":
		return 64
	}
	return 0
}

// jwkHashName is normalizeHashName in a JWK context: the alg a key of the hash names.
func jwkHashName(hash, context string) string {
	bits := map[string]string{"SHA-1": "1", "SHA-256": "256", "SHA-384": "384", "SHA-512": "512"}[hash]
	if bits == "" {
		return ""
	}
	switch context {
	case "rsa":
		return "RS" + bits
	case "rsapss":
		return "PS" + bits
	case "rsaoaep":
		if bits == "1" {
			return "RSA-OAEP"
		}
		return "RSA-OAEP-" + bits
	case "hmac":
		return "HS" + bits
	}
	return ""
}

// hasAnyNotIn reports whether a usage is outside allowed.
func hasAnyNotIn(usages []string, allowed ...string) bool {
	for _, u := range usages {
		ok := false
		for _, a := range allowed {
			if u == a {
				ok = true
				break
			}
		}
		if !ok {
			return true
		}
	}
	return false
}

// dedupe is ArrayFrom(new SafeSet(usages)).
func dedupe(usages []string) []string {
	out := []string{}
	for _, u := range usages {
		seen := false
		for _, o := range out {
			if o == u {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, u)
		}
	}
	return out
}

// usagesUnion is getUsagesUnion(set, ...usages): those of usages in the set, in usages' order.
func usagesUnion(set []string, usages ...string) []string {
	out := []string{}
	for _, u := range usages {
		for _, s := range set {
			if s == u {
				out = append(out, u)
				break
			}
		}
	}
	return out
}

var keyOpFlags = map[string]uint{"sign": 1, "verify": 2, "encrypt": 3, "decrypt": 4, "wrapKey": 5, "unwrapKey": 6, "deriveKey": 7, "deriveBits": 8}

// validateKeyOps is util.js's: a JWK's key_ops, no known one twice, covering every usage.
func (w *webCrypto) validateKeyOps(in *keyInput, usages []string) error {
	raw, ok := in.jwk["key_ops"]
	if !ok {
		return nil
	}
	ops, _ := raw.([]string)
	var flags uint
	for _, op := range ops {
		f, known := keyOpFlags[op]
		if !known {
			continue
		}
		if flags&(1<<f) != 0 {
			return w.domException("Duplicate key operation", "DataError", js.Value{})
		}
		flags |= 1 << f
	}
	for _, u := range dedupe(usages) {
		found := false
		for _, op := range ops {
			if op == u {
				found = true
				break
			}
		}
		if !found {
			return w.domException("Key operations and usage mismatch", "DataError", js.Value{})
		}
	}
	return nil
}

// jwkCommon checks a JWK's use, key_ops and ext against the import.
func (w *webCrypto) jwkCommon(in *keyInput, usages []string, use string, extractable bool) error {
	if u, ok := in.jwkString("use"); ok && len(dedupe(usages)) > 0 && u != use {
		return w.domException("Invalid JWK \"use\" Parameter", "DataError", js.Value{})
	}
	if err := w.validateKeyOps(in, usages); err != nil {
		return err
	}
	if ext, ok := in.jwk["ext"].(bool); ok && !ext && extractable {
		return w.domException("JWK \"ext\" Parameter and extractable mismatch", "DataError", js.Value{})
	}
	return nil
}

// invalidKeyData is the DataError node throws for keyData it cannot read, its cause the reason.
func (w *webCrypto) invalidKeyData(cause error) error {
	var c js.Value
	if cause != nil {
		if x, ok := thrownValue(cause); ok {
			c = x
		} else if e, err := w.r.NewError("Error", cause.Error()); err == nil {
			c = e
		}
	}
	return w.domException("Invalid keyData", "DataError", c)
}

func (w *webCrypto) object(props ...any) (js.Value, error) {
	o, err := w.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i+1 < len(props); i += 2 {
		if err := o.Set(props[i].(string), props[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (w *webCrypto) hashObject(name string) (js.Value, error) { return w.object("name", name) }

// newKey makes a CryptoKey over k: its KeyObject, then the key.
func (w *webCrypto) newKey(k *keyData, alg js.Value, usages []string, extractable bool) (js.Value, error) {
	ko, err := w.b.keyObject(k)
	if err != nil {
		return js.Value{}, err
	}
	return w.newCryptoKey(ko, alg, usages, extractable)
}

// keyFromInput is the key of a KeyObject input, or of one made of raw bytes.
func (w *webCrypto) keyObjectInput(in *keyInput) (js.Value, error) {
	if in.object.Runtime() != nil {
		return in.object, nil
	}
	return w.b.keyObject(in.key)
}

func (w *webCrypto) newKeyFrom(in *keyInput, k *keyData, alg js.Value, usages []string, extractable bool) (js.Value, error) {
	if in.format == "KeyObject" {
		return w.newCryptoKey(in.object, alg, usages, extractable)
	}
	return w.newKey(k, alg, usages, extractable)
}

// pair is generateKey's { __proto__: null, publicKey, privateKey } (privateKey first when first).
func (w *webCrypto) pair(pub, priv js.Value, privateFirst bool) (js.Value, error) {
	o, err := w.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := w.r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrototype(null); err != nil {
		return js.Value{}, err
	}
	if privateFirst {
		if err := o.Set("privateKey", priv); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("publicKey", pub)
	}
	if err := o.Set("publicKey", pub); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("privateKey", priv)
}

// pairOf makes a generated pair's two CryptoKeys: the public one always extractable.
func (w *webCrypto) pairOf(k *keyData, alg js.Value, pubUsages, privUsages []string, extractable, privateFirst bool) (js.Value, error) {
	pub, err := w.newKey(k.publicHalf(), alg, pubUsages, true)
	if err != nil {
		return js.Value{}, err
	}
	priv, err := w.newKey(k, alg, privUsages, extractable)
	if err != nil {
		return js.Value{}, err
	}
	return w.pair(pub, priv, privateFirst)
}

// ── AES ─────────────────────────────────────────────────────────────────────────────────────────

func aesAlgName(name string, length float64) string {
	l := strconv.Itoa(int(length))
	switch name {
	case "AES-CBC":
		return "A" + l + "CBC"
	case "AES-CTR":
		return "A" + l + "CTR"
	case "AES-GCM":
		return "A" + l + "GCM"
	case "AES-KW":
		return "A" + l + "KW"
	}
	return ""
}

func aesUsages(name string) []string {
	u := []string{"wrapKey", "unwrapKey"}
	if name != "AES-KW" {
		u = append(u, "encrypt", "decrypt")
	}
	return u
}

func (w *webCrypto) aesGenerateKey(alg *algorithm, extractable bool, usages []string) (*keyGen, error) {
	if hasAnyNotIn(usages, aesUsages(alg.name)...) {
		return nil, w.domException("Unsupported key usage for an AES key", "SyntaxError", js.Value{})
	}
	length, _ := alg.num("length")
	return &keyGen{
		generate: func() (*keyData, error) {
			b := make([]byte, int(length)/8)
			if _, err := readRand(w.b.rnd, b); err != nil {
				return nil, err
			}
			return &keyData{secret: b}, nil
		},
		make: func(k *keyData) (js.Value, error) {
			a, err := w.object("name", alg.name, "length", length)
			if err != nil {
				return js.Value{}, err
			}
			return w.newKey(k, a, dedupe(usages), extractable)
		},
		failed: func(cause error) (js.Value, error) {
			c, err := w.r.NewError("Error", cause.Error())
			if err != nil {
				return js.Value{}, err
			}
			return w.newDOMException("The operation failed for an operation-specific reason["+cause.Error()+"]", "OperationError", c)
		},
	}, nil
}

func (w *webCrypto) aesImportKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	if hasAnyNotIn(usages, aesUsages(alg.name)...) {
		return js.Value{}, w.domException("Unsupported key usage for an AES key", "SyntaxError", js.Value{})
	}
	invalidLength := func(n int) bool { return n != 128 && n != 192 && n != 256 }
	var k *keyData
	switch in.format {
	case "KeyObject", "raw":
		k = in.key
		if in.format == "raw" {
			k = &keyData{secret: in.raw}
		}
		if invalidLength(len(k.secret) * 8) {
			return js.Value{}, w.domException("Invalid key length", "DataError", js.Value{})
		}
	case "jwk":
		kty, _ := in.jwkString("kty")
		if kty == "" {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		if kty != "oct" {
			return js.Value{}, w.domException("Invalid JWK \"kty\" Parameter", "DataError", js.Value{})
		}
		if err := w.jwkCommon(in, usages, "enc", extractable); err != nil {
			return js.Value{}, err
		}
		secret, err := jwkSecret(in)
		if err != nil {
			return js.Value{}, w.invalidKeyData(err)
		}
		k = &keyData{secret: secret}
		if invalidLength(len(secret) * 8) {
			return js.Value{}, w.domException("Invalid key length", "DataError", js.Value{})
		}
		if a, ok := in.jwkString("alg"); ok && a != aesAlgName(alg.name, float64(len(secret)*8)) {
			return js.Value{}, w.domException("JWK \"alg\" does not match the requested algorithm", "DataError", js.Value{})
		}
	default:
		return js.Value{}, w.domException("Unable to import AES key with format "+in.format, "NotSupportedError", js.Value{})
	}
	a, err := w.object("name", alg.name, "length", len(k.secret)*8)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, extractable)
}

// jwkSecret is an oct JWK's k (node's KeyObjectHandle.initJwk).
func jwkSecret(in *keyInput) ([]byte, error) {
	k, ok := in.jwkString("k")
	if !ok {
		return nil, errors.New("Invalid JWK secret key format")
	}
	return base64.RawURLEncoding.DecodeString(trimPad(k))
}

var (
	errCipherJob      = errors.New("Cipher job failed")
	errWebBadDecrypt  = errors.New("error:1C800064:Provider routines::bad decrypt")
	errCipherOpFailed = errors.New("error:1C800066:Provider routines::cipher operation failed")
)

func (w *webCrypto) aesCipher(encrypt bool, key *cryptoKey, data []byte, alg *algorithm) (js.Value, error) {
	secret := key.key.secret
	switch alg.name {
	case "AES-CTR":
		counter, _ := alg.bytes("counter")
		bits, _ := alg.num("length")
		return w.jobBytes(func() ([]byte, error) { return aesCTR(secret, counter, int(bits), data) })
	case "AES-CBC":
		iv, _ := alg.bytes("iv")
		return w.jobBytes(func() ([]byte, error) { return aesCBC(secret, iv, data, encrypt) })
	case "AES-GCM":
		tagLength := 128.0
		if t, ok := alg.num("tagLength"); ok {
			tagLength = t
		}
		tagBytes := int(tagLength) / 8
		iv, _ := alg.bytes("iv")
		aad, _ := alg.bytes("additionalData")
		if !encrypt && len(data) < tagBytes {
			e, err := w.newDOMException("The provided data is too small.", "OperationError", js.Value{})
			if err != nil {
				return js.Value{}, err
			}
			p, err := w.r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			return p, w.r.RejectPromise(p, e)
		}
		return w.jobBytes(func() ([]byte, error) { return aesGCM(secret, iv, aad, tagBytes, data, encrypt) })
	case "AES-KW":
		return w.jobBytes(func() ([]byte, error) {
			if encrypt {
				return aesKeyWrap(secret, data)
			}
			return aesKeyUnwrap(secret, data)
		})
	}
	return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
}

// aesCTR is AES-CTR with a counter block whose low bits bits count, wrapping within them; it fails
// when the data needs more blocks than the counter has values.
func aesCTR(key, counter []byte, bits int, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errCipherJob
	}
	blocks := (len(data) + 15) / 16
	if bits < 128 && blocks > 0 && big.NewInt(int64(blocks)).Cmp(new(big.Int).Lsh(big.NewInt(1), uint(bits))) > 0 {
		return nil, errCipherJob
	}
	ctr := new(big.Int).SetBytes(counter)
	mod := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	low := new(big.Int).Mod(ctr, mod)
	high := new(big.Int).Sub(ctr, low)
	out := make([]byte, len(data))
	var ks [16]byte
	cb := make([]byte, 16)
	for i := 0; i < blocks; i++ {
		v := new(big.Int).Add(high, low)
		vb := v.Bytes()
		clear(cb)
		copy(cb[16-len(vb):], vb)
		block.Encrypt(ks[:], cb)
		end := min((i+1)*16, len(data))
		for j := i * 16; j < end; j++ {
			out[j] = data[j] ^ ks[j-i*16]
		}
		low.Add(low, big.NewInt(1))
		low.Mod(low, mod)
	}
	return out, nil
}

// aesCBC is AES-CBC with PKCS#7 padding.
func aesCBC(key, iv, data []byte, encrypt bool) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errCipherJob
	}
	if encrypt {
		pad := 16 - len(data)%16
		buf := append(append([]byte(nil), data...), make([]byte, pad)...)
		for i := len(data); i < len(buf); i++ {
			buf[i] = byte(pad)
		}
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(buf, buf)
		return buf, nil
	}
	if len(data) == 0 || len(data)%16 != 0 {
		return nil, errCipherJob
	}
	buf := append([]byte(nil), data...)
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(buf, buf)
	pad := int(buf[len(buf)-1])
	if pad == 0 || pad > 16 {
		return nil, errWebBadDecrypt
	}
	for _, b := range buf[len(buf)-pad:] {
		if int(b) != pad {
			return nil, errWebBadDecrypt
		}
	}
	return buf[:len(buf)-pad], nil
}

// aesGCM is AES-GCM with any IV length and a tag of tagBytes (the full tag truncated, as GCM
// defines a shorter tag); encryption appends the tag, decryption takes it off the end.
func aesGCM(key, iv, aad []byte, tagBytes int, data []byte, encrypt bool) ([]byte, error) {
	if len(iv) < 12 {
		return nil, &codedError{"TypeError", "ERR_CRYPTO_INVALID_IV", "Invalid initialization vector"}
	}
	if len(iv) > 128 {
		return nil, errors.New("error:1C80006D:Provider routines::invalid iv length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errCipherJob
	}
	g, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return nil, errCipherJob
	}
	if encrypt {
		out := g.Seal(nil, iv, data, aad)
		return out[:len(data)+tagBytes], nil
	}
	ct, tag := data[:len(data)-tagBytes], data[len(data)-tagBytes:]
	if tagBytes == g.Overhead() {
		out, err := g.Open(nil, iv, data, aad)
		if err != nil {
			return nil, errCipherJob
		}
		return out, nil
	}
	// A truncated tag: decrypt with the keystream (sealing zeros gives it), then seal the plaintext
	// again and compare the tag's first bytes.
	ks := g.Seal(nil, iv, make([]byte, len(ct)), nil)[:len(ct)]
	pt := make([]byte, len(ct))
	subtle.XORBytes(pt, ct, ks)
	full := g.Seal(nil, iv, pt, aad)
	if subtle.ConstantTimeCompare(full[len(ct):len(ct)+tagBytes], tag) != 1 {
		return nil, errCipherJob
	}
	return pt, nil
}

var kwIV = []byte{0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6}

// aesKeyWrap is RFC 3394's key wrap.
func aesKeyWrap(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil || len(data) < 16 || len(data)%8 != 0 {
		return nil, errCipherJob
	}
	n := len(data) / 8
	a := append([]byte(nil), kwIV...)
	r := append([]byte(nil), data...)
	var b [16]byte
	for j := 0; j < 6; j++ {
		for i := 0; i < n; i++ {
			copy(b[:8], a)
			copy(b[8:], r[i*8:i*8+8])
			block.Encrypt(b[:], b[:])
			t := uint64(n*j + i + 1)
			copy(a, b[:8])
			for k := 0; k < 8; k++ {
				a[7-k] ^= byte(t >> (8 * k))
			}
			copy(r[i*8:], b[8:])
		}
	}
	return append(a, r...), nil
}

// aesKeyUnwrap is RFC 3394's key unwrap, checking the integrity value.
func aesKeyUnwrap(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil || len(data) < 24 || len(data)%8 != 0 {
		return nil, errCipherJob
	}
	n := len(data)/8 - 1
	a := append([]byte(nil), data[:8]...)
	r := append([]byte(nil), data[8:]...)
	var b [16]byte
	for j := 5; j >= 0; j-- {
		for i := n - 1; i >= 0; i-- {
			t := uint64(n*j + i + 1)
			for k := 0; k < 8; k++ {
				a[7-k] ^= byte(t >> (8 * k))
			}
			copy(b[:8], a)
			copy(b[8:], r[i*8:i*8+8])
			block.Decrypt(b[:], b[:])
			copy(a, b[:8])
			copy(r[i*8:], b[8:])
		}
	}
	if subtle.ConstantTimeCompare(a, kwIV) != 1 {
		return nil, errCipherOpFailed
	}
	return r, nil
}

// ── HMAC ────────────────────────────────────────────────────────────────────────────────────────

func (w *webCrypto) hmacGenerateKey(alg *algorithm, extractable bool, usages []string) (*keyGen, error) {
	length, ok := alg.num("length")
	if !ok {
		length = float64(blockSize(alg.hashName()))
	}
	if hasAnyNotIn(usages, "sign", "verify") {
		return nil, w.domException("Unsupported key usage for an HMAC key", "SyntaxError", js.Value{})
	}
	return &keyGen{
		generate: func() (*keyData, error) {
			b := make([]byte, int(length)/8)
			if _, err := readRand(w.b.rnd, b); err != nil {
				return nil, err
			}
			return &keyData{secret: b}, nil
		},
		make: func(k *keyData) (js.Value, error) {
			h, err := w.hashObject(alg.hashName())
			if err != nil {
				return js.Value{}, err
			}
			a, err := w.object("name", alg.name, "length", length, "hash", h)
			if err != nil {
				return js.Value{}, err
			}
			return w.newKey(k, a, dedupe(usages), extractable)
		},
	}, nil
}

func (w *webCrypto) hmacImportKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	if hasAnyNotIn(usages, "sign", "verify") {
		return js.Value{}, w.domException("Unsupported key usage for an HMAC key", "SyntaxError", js.Value{})
	}
	var k *keyData
	switch in.format {
	case "KeyObject":
		k = in.key
	case "raw":
		k = &keyData{secret: in.raw}
	case "jwk":
		kty, _ := in.jwkString("kty")
		if kty == "" {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		if kty != "oct" {
			return js.Value{}, w.domException("Invalid JWK \"kty\" Parameter", "DataError", js.Value{})
		}
		if err := w.jwkCommon(in, usages, "sig", extractable); err != nil {
			return js.Value{}, err
		}
		if a, ok := in.jwkString("alg"); ok {
			want := jwkHashName(alg.hashName(), "hmac")
			if want == "" {
				return js.Value{}, w.domException("Unsupported digest algorithm", "DataError", js.Value{})
			}
			if a != want {
				return js.Value{}, w.domException("JWK \"alg\" does not match the requested algorithm", "DataError", js.Value{})
			}
		}
		secret, err := jwkSecret(in)
		if err != nil {
			return js.Value{}, w.invalidKeyData(err)
		}
		k = &keyData{secret: secret}
	default:
		return js.Value{}, w.domException("Unable to import HMAC key with format "+in.format, "Error", js.Value{})
	}
	length := float64(len(k.secret) * 8)
	if length == 0 {
		return js.Value{}, w.domException("Zero-length key is not supported", "DataError", js.Value{})
	}
	if l, ok := alg.num("length"); ok && l != length {
		return js.Value{}, w.domException("Invalid key length", "DataError", js.Value{})
	}
	h, err := w.hashObject(alg.hashName())
	if err != nil {
		return js.Value{}, err
	}
	a, err := w.object("name", "HMAC", "hash", h, "length", length)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, extractable)
}

func (w *webCrypto) hmacSignVerify(key *cryptoKey, data, signature []byte, verify bool) (js.Value, error) {
	d := webDigest(key.alg.hash)
	secret := key.key.secret
	mac := func() []byte {
		m := hmac.New(d.new, secret)
		m.Write(data)
		return m.Sum(nil)
	}
	if !verify {
		return w.digestJob(func() ([]byte, error) { return mac(), nil })
	}
	var ok bool
	return w.fetchingJob(digestJobFailed, func() ([]byte, error) {
		sum := mac()
		ok = len(sum) == len(signature) && subtle.ConstantTimeCompare(sum, signature) == 1
		return nil, nil
	}, func([]byte) (js.Value, error) { return w.val(ok), nil }, nil)
}

// verifyJob is an asymmetric key's verify job: a promise for a boolean.
func (w *webCrypto) verifyJob(work func() (bool, error)) (js.Value, error) {
	var ok bool
	return w.fetchingJob(keytypeJobFailed, func() ([]byte, error) {
		var err error
		ok, err = work()
		return nil, err
	}, func([]byte) (js.Value, error) { return w.val(ok), nil }, nil)
}

// pkeyBytes is a job of an EVP_PKEY operation, which under fips=yes finds no implementation for
// the key's type, whose result is an ArrayBuffer of its bytes.
func (w *webCrypto) pkeyBytes(work func() ([]byte, error)) (js.Value, error) {
	return w.fetchingJob(keytypeJobFailed, work, w.arrayBuffer, nil)
}

var keytypeJobFailed = jobFailed{errNoKeytypeOp.String()}

// ── generic secret keys (HKDF, PBKDF2) ──────────────────────────────────────────────────────────

func (w *webCrypto) importGenericSecretKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	if extractable {
		return js.Value{}, w.domException(alg.name+" keys are not extractable", "SyntaxError", js.Value{})
	}
	if hasAnyNotIn(usages, "deriveKey", "deriveBits") {
		return js.Value{}, w.domException("Unsupported key usage for a "+alg.name+" key", "SyntaxError", js.Value{})
	}
	var k *keyData
	switch in.format {
	case "KeyObject":
		k = in.key
	case "raw":
		k = &keyData{secret: in.raw}
	default:
		return js.Value{}, w.domException("Unable to import "+alg.name+" key with format "+in.format, "NotSupportedError", js.Value{})
	}
	a, err := w.object("name", alg.name)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, false)
}

func (w *webCrypto) deriveLengthBytes(length *float64) (int, error) {
	if length == nil {
		return 0, w.domException("length cannot be null", "OperationError", js.Value{})
	}
	if math.Mod(*length, 8) != 0 {
		return 0, w.domException("length must be a multiple of 8", "OperationError", js.Value{})
	}
	return int(*length) / 8, nil
}

func (w *webCrypto) hkdfDeriveBits(alg *algorithm, baseKey *cryptoKey, length *float64) (js.Value, error) {
	n, err := w.deriveLengthBytes(length)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return w.arrayBuffer(nil)
	}
	d := webDigest(alg.hashName())
	salt, _ := alg.bytes("salt")
	info, _ := alg.bytes("info")
	secret := baseKey.key.secret
	if n > 255*digestSize(alg.hashName()) {
		e, err := w.newDOMException("The operation failed for an operation-specific reason", "OperationError", w.invalidKeyLenError())
		if err != nil {
			return js.Value{}, err
		}
		return w.rejected(e)
	}
	return w.jobBytes(func() ([]byte, error) { return hkdf.Key(d.new, secret, salt, string(info), n) })
}

// invalidKeyLenError is node's ERR_CRYPTO_INVALID_KEYLEN.
func (w *webCrypto) invalidKeyLenError() js.Value {
	e, err := w.r.NewError("RangeError", "Invalid key length")
	if err != nil {
		return js.Value{}
	}
	if err := e.Set("code", "ERR_CRYPTO_INVALID_KEYLEN"); err != nil {
		return js.Value{}
	}
	return e
}

func (w *webCrypto) rejected(e js.Value) (js.Value, error) {
	p, err := w.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, w.r.RejectPromise(p, e)
}

func (w *webCrypto) pbkdf2DeriveBits(alg *algorithm, baseKey *cryptoKey, length *float64) (js.Value, error) {
	n, err := w.deriveLengthBytes(length)
	if err != nil {
		return js.Value{}, err
	}
	if n == 0 {
		return w.arrayBuffer(nil)
	}
	d := webDigest(alg.hashName())
	salt, _ := alg.bytes("salt")
	iterations, _ := alg.num("iterations")
	secret := baseKey.key.secret
	return w.jobBytes(func() ([]byte, error) {
		return pbkdf2.Key(d.new, string(secret), salt, int(iterations), n)
	})
}

// ── RSA ─────────────────────────────────────────────────────────────────────────────────────────

func (w *webCrypto) verifyRsaKeyUse(name string, public bool, usages []string) error {
	var allowed []string
	switch name {
	case "RSA-OAEP":
		allowed = []string{"decrypt", "unwrapKey"}
		if public {
			allowed = []string{"encrypt", "wrapKey"}
		}
	case "RSA-PSS", "RSASSA-PKCS1-v1_5":
		allowed = []string{"sign"}
		if public {
			allowed = []string{"verify"}
		}
	default:
		return w.domException("The algorithm is not supported", "NotSupportedError", js.Value{})
	}
	if hasAnyNotIn(usages, allowed...) {
		return w.domException("Unsupported key usage for an "+name+" key", "SyntaxError", js.Value{})
	}
	return nil
}

// bigIntToUint32 is bigIntArrayToUnsignedInt: the big-endian value, ok false past 32 bits.
func bigIntToUint32(b []byte) (uint32, bool) {
	var r uint32
	for n := range b {
		rev := len(b) - n - 1
		if rev >= 4 && b[n] != 0 {
			return 0, false
		}
		if rev < 4 {
			r |= uint32(b[n]) << (8 * rev)
		}
	}
	return r, true
}

func (w *webCrypto) rsaGenerateKey(alg *algorithm, extractable bool, usages []string) (*keyGen, error) {
	pe := alg.members["publicExponent"].(bigInteger)
	exponent, ok := bigIntToUint32(pe.bytes)
	if !ok {
		return nil, w.domException("The publicExponent must be equivalent to an unsigned 32-bit value", "OperationError", js.Value{})
	}
	if alg.name == "RSA-OAEP" {
		if hasAnyNotIn(usages, "encrypt", "decrypt", "wrapKey", "unwrapKey") {
			return nil, w.domException("Unsupported key usage for a RSA key", "SyntaxError", js.Value{})
		}
	} else if hasAnyNotIn(usages, "sign", "verify") {
		return nil, w.domException("Unsupported key usage for a RSA key", "SyntaxError", js.Value{})
	}
	modulusLength, _ := alg.num("modulusLength")
	peValue := pe.value
	set := dedupe(usages)
	return &keyGen{
		pair: true,
		generate: func() (*keyData, error) {
			// bigIntArrayToUnsignedInt ors the bytes into a JS int32, which generateKeyPair's
			// validateUint32 refuses when the top bit is set.
			if e := int32(exponent); e < 0 {
				return nil, &codedError{"RangeError", "ERR_OUT_OF_RANGE", `The value of "options.publicExponent" is out of range. ` +
					"It must be >= 0 && <= 4294967295. Received " + strconv.Itoa(int(e))}
			}
			p, err := generateRSA(w.b.rnd, int(modulusLength), uint64(exponent))
			if err != nil {
				return nil, keygenFailure(err)
			}
			return privateKeyData(p), nil
		},
		make: func(k *keyData) (js.Value, error) {
			h, err := w.hashObject(alg.hashName())
			if err != nil {
				return js.Value{}, err
			}
			a, err := w.object("name", alg.name, "modulusLength", modulusLength, "publicExponent", peValue, "hash", h)
			if err != nil {
				return js.Value{}, err
			}
			pubU, privU := usagesUnion(set, "verify"), usagesUnion(set, "sign")
			if alg.name == "RSA-OAEP" {
				pubU, privU = usagesUnion(set, "encrypt", "wrapKey"), usagesUnion(set, "decrypt", "unwrapKey")
			}
			return w.pairOf(k, a, pubU, privU, extractable, false)
		},
	}, nil
}

func (w *webCrypto) rsaImportKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	var k *keyData
	var err error
	switch in.format {
	case "KeyObject":
		if err := w.verifyRsaKeyUse(alg.name, in.key.kind() == "public", usages); err != nil {
			return js.Value{}, err
		}
		k = in.key
	case "spki":
		if err := w.verifyRsaKeyUse(alg.name, true, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "spki", nil, false); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPublicKey's error
		}
	case "pkcs8":
		if err := w.verifyRsaKeyUse(alg.name, false, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "pkcs8", nil, true); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPrivateKey's error
		}
	case "jwk":
		kty, _ := in.jwkString("kty")
		if kty == "" {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		if kty != "RSA" {
			return js.Value{}, w.domException("Invalid JWK \"kty\" Parameter", "DataError", js.Value{})
		}
		_, hasD := in.jwk["d"]
		if err := w.verifyRsaKeyUse(alg.name, !hasD, usages); err != nil {
			return js.Value{}, err
		}
		use := "sig"
		if alg.name == "RSA-OAEP" {
			use = "enc"
		}
		if err := w.jwkCommon(in, usages, use, extractable); err != nil {
			return js.Value{}, err
		}
		if a, ok := in.jwkString("alg"); ok {
			ctxName := map[string]string{"RSASSA-PKCS1-v1_5": "rsa", "RSA-PSS": "rsapss", "RSA-OAEP": "rsaoaep"}[alg.name]
			if a != jwkHashName(alg.hashName(), ctxName) {
				return js.Value{}, w.domException("JWK \"alg\" does not match the requested algorithm", "DataError", js.Value{})
			}
		}
		if k, err = jwkImport(jwkStrings(in.jwk), hasD); err != nil || k == nil {
			return js.Value{}, w.invalidKeyData(err)
		}
	default:
		return js.Value{}, w.domException("Unable to import RSA key with format "+in.format, "NotSupportedError", js.Value{})
	}
	pub, ok := k.pub.(*rsa.PublicKey)
	if !ok {
		return js.Value{}, w.domException("Invalid key type", "DataError", js.Value{})
	}
	peBytes := big.NewInt(int64(pub.E)).Bytes()
	ab, err := w.r.NewArrayBuffer(peBytes)
	if err != nil {
		return js.Value{}, err
	}
	pe, err := w.r.New(w.uint8ArrayCtor, ab)
	if err != nil {
		return js.Value{}, err
	}
	h, err := w.hashObject(alg.hashName())
	if err != nil {
		return js.Value{}, err
	}
	a, err := w.object("name", alg.name, "modulusLength", pub.N.BitLen(), "publicExponent", pe, "hash", h)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, extractable)
}

func jwkStrings(m map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func (w *webCrypto) rsaOaepCipher(encrypt bool, key *cryptoKey, data []byte, alg *algorithm) (js.Value, error) {
	label, hasLabel := alg.bytes("label")
	if hasLabel {
		if err := w.validateMaxBufferLength(label, "algorithm.label"); err != nil {
			return js.Value{}, err
		}
	}
	want := "private"
	if encrypt {
		want = "public"
	}
	if key.typ != want {
		return js.Value{}, w.domException("The requested operation is not valid for the provided key", "InvalidAccessError", js.Value{})
	}
	d := webDigest(key.alg.hash)
	k := key.key
	return w.pkeyBytes(func() ([]byte, error) {
		if encrypt {
			out, err := oaepEncrypt(w.b.rnd, k.pub.(*rsa.PublicKey), d.new, data, label)
			if err != nil {
				return nil, errDataTooLarge
			}
			return out, nil
		}
		out, ok := oaepDecrypt(k.priv.(*rsa.PrivateKey), d.new, data, label)
		if !ok {
			return nil, errDecrypt
		}
		return out, nil
	})
}

var errSignJob = errors.New("Sign job failed")

func (w *webCrypto) rsaSignVerify(key *cryptoKey, data []byte, alg *algorithm, signature []byte, verify bool) (js.Value, error) {
	want := "private"
	if verify {
		want = "public"
	}
	if key.typ != want {
		return js.Value{}, w.domException("Key must be a "+want+" key", "InvalidAccessError", js.Value{})
	}
	salt, _ := alg.num("saltLength")
	pss := key.alg.name == "RSA-PSS"
	if pss {
		max := math.Ceil((key.alg.modulusLength-1)/8) - float64(digestSize(key.alg.hash)) - 2
		if err := w.validateInt32(alg.members["saltLength"], "algorithm.saltLength", max); err != nil {
			e, ferr := w.opFailed(err)
			if ferr != nil {
				return js.Value{}, ferr
			}
			return w.rejected(e)
		}
	}
	o := signOpts{d: webDigest(key.alg.hash), padding: rsaPKCS1Padding}
	if pss {
		o.padding, o.saltLength, o.hasSalt = rsaPKCS1PSSPadding, int(salt), true
	}
	k := key.key
	if !verify {
		return w.pkeyBytes(func() ([]byte, error) {
			sig, err := sign(w.b.rnd, k, data, o)
			if err != nil {
				return nil, errSignJob
			}
			return sig, nil
		})
	}
	return w.verifyJob(func() (bool, error) { return verify2(k, data, signature, o) })
}

func verify2(k *keyData, data, sig []byte, o signOpts) (bool, error) {
	ok, err := verify(k, data, sig, o)
	if err != nil {
		return false, nil
	}
	return ok, nil
}

// validateInt32 is node's validateInt32 of v (an IDL number) with bounds 0..max, for its error.
func (w *webCrypto) validateInt32(v any, what string, max float64) error {
	n, _ := v.(float64)
	_, err := nutil.Validate(w.r, nutil.ValidateInt32, w.val(n), w.val(what), w.val(0), w.val(max))
	return err
}

// ── EC ──────────────────────────────────────────────────────────────────────────────────────────

func (w *webCrypto) verifyEcKeyUse(name string, public bool, usages []string) error {
	var allowed []string
	switch name {
	case "ECDH":
		if !public {
			allowed = []string{"deriveKey", "deriveBits"}
		}
	case "ECDSA":
		allowed = []string{"sign"}
		if public {
			allowed = []string{"verify"}
		}
	default:
		return w.domException("The algorithm is not supported", "NotSupportedError", js.Value{})
	}
	if hasAnyNotIn(usages, allowed...) {
		return w.domException("Unsupported key usage for a "+name+" key", "SyntaxError", js.Value{})
	}
	return nil
}

// webCurve is the curve of a Web Crypto namedCurve.
func webCurve(namedCurve string) *ec.Curve { return ec.ByName(namedCurveAliases[namedCurve]) }

func (w *webCrypto) ecGenerateKey(alg *algorithm, extractable bool, usages []string) (*keyGen, error) {
	namedCurve := alg.members["namedCurve"].(string)
	switch alg.name {
	case "ECDSA":
		if hasAnyNotIn(usages, "sign", "verify") {
			return nil, w.domException("Unsupported key usage for an ECDSA key", "SyntaxError", js.Value{})
		}
	case "ECDH":
		if hasAnyNotIn(usages, "deriveKey", "deriveBits") {
			return nil, w.domException("Unsupported key usage for an ECDH key", "SyntaxError", js.Value{})
		}
	}
	set := dedupe(usages)
	return &keyGen{
		pair: true,
		generate: func() (*keyData, error) {
			p, err := ossl.GenerateECKey(w.b.rnd, ossl.NamedGroup(webCurve(namedCurve), false), false)
			if err != nil {
				return nil, err
			}
			return privateKeyData(p), nil
		},
		make: func(k *keyData) (js.Value, error) {
			a, err := w.object("name", alg.name, "namedCurve", namedCurve)
			if err != nil {
				return js.Value{}, err
			}
			pubU, privU := usagesUnion(set, "verify"), usagesUnion(set, "sign")
			if alg.name == "ECDH" {
				pubU, privU = []string{}, usagesUnion(set, "deriveKey", "deriveBits")
			}
			return w.pairOf(k, a, pubU, privU, extractable, false)
		},
	}, nil
}

func (w *webCrypto) ecImportKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	namedCurve := alg.members["namedCurve"].(string)
	var k *keyData
	var err error
	switch in.format {
	case "KeyObject":
		if err := w.verifyEcKeyUse(alg.name, in.key.kind() == "public", usages); err != nil {
			return js.Value{}, err
		}
		k = in.key
	case "spki":
		if err := w.verifyEcKeyUse(alg.name, true, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "spki", nil, false); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPublicKey's error
		}
	case "pkcs8":
		if err := w.verifyEcKeyUse(alg.name, false, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "pkcs8", nil, true); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPrivateKey's error
		}
	case "jwk":
		kty, _ := in.jwkString("kty")
		if kty == "" {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		if kty != "EC" {
			return js.Value{}, w.domException("Invalid JWK \"kty\" Parameter", "DataError", js.Value{})
		}
		if crv, _ := in.jwkString("crv"); crv != namedCurve {
			return js.Value{}, w.domException("JWK \"crv\" does not match the requested algorithm", "DataError", js.Value{})
		}
		_, hasD := in.jwk["d"]
		if err := w.verifyEcKeyUse(alg.name, !hasD, usages); err != nil {
			return js.Value{}, err
		}
		use := "sig"
		if alg.name == "ECDH" {
			use = "enc"
		}
		if err := w.jwkCommon(in, usages, use, extractable); err != nil {
			return js.Value{}, err
		}
		if a, ok := in.jwkString("alg"); ok && alg.name == "ECDSA" {
			if map[string]string{"ES256": "P-256", "ES384": "P-384", "ES512": "P-521"}[a] != namedCurve {
				return js.Value{}, w.domException("JWK \"alg\" does not match the requested algorithm", "DataError", js.Value{})
			}
		}
		if k, err = jwkImport(jwkStrings(in.jwk), hasD); err != nil || k == nil {
			return js.Value{}, w.invalidKeyData(err)
		}
	case "raw":
		if err := w.verifyEcKeyUse(alg.name, true, usages); err != nil {
			return js.Value{}, err
		}
		// KeyObjectHandle::InitECRaw: the point as EC_POINT_oct2point reads it.
		c := webCurve(namedCurve)
		pt, err := c.Decode(in.raw)
		if err != nil {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		k = &keyData{pub: &ossl.ECPublicKey{Group: ossl.NamedGroup(c, false), Point: pt, Form: ec.Uncompressed}}
	}
	if k.asymmetricKeyType() != "ec" {
		return js.Value{}, w.domException("Invalid key type", "DataError", js.Value{})
	}
	pub := k.pub.(*ossl.ECPublicKey)
	// KeyObjectHandle::CheckEcKeyData: EVP_PKEY_check of a private key, EVP_PKEY_public_check of
	// a public one.
	valid := pub.CheckKey() == nil
	if p, ok := k.priv.(*ossl.ECPrivateKey); ok {
		valid = p.CheckGroup() == nil && p.CheckKey() == nil
	}
	if !valid {
		return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
	}
	if curveName(pub.Group.Curve) != namedCurveAliases[namedCurve] {
		return js.Value{}, w.domException("Named curve mismatch", "DataError", js.Value{})
	}
	a, err := w.object("name", alg.name, "namedCurve", namedCurve)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, extractable)
}

func (w *webCrypto) ecdsaSignVerify(key *cryptoKey, data []byte, alg *algorithm, signature []byte, verify bool) (js.Value, error) {
	want := "private"
	if verify {
		want = "public"
	}
	if key.typ != want {
		return js.Value{}, w.domException("Key must be a "+want+" key", "InvalidAccessError", js.Value{})
	}
	o := signOpts{d: webDigest(alg.hashName()), p1363: true}
	k := key.key
	if !verify {
		return w.pkeyBytes(func() ([]byte, error) {
			sig, err := sign(w.b.rnd, k, data, o)
			if err != nil {
				return nil, errSignJob
			}
			return sig, nil
		})
	}
	return w.verifyJob(func() (bool, error) { return verify2(k, data, signature, o) })
}

// ── CFRG (Ed25519, Ed448, X25519, X448) ─────────────────────────────────────────────────────────

func (w *webCrypto) verifyCfrgKeyUse(name string, public bool, usages []string) error {
	var allowed []string
	switch name {
	case "X25519", "X448":
		if !public {
			allowed = []string{"deriveKey", "deriveBits"}
		}
	case "Ed25519", "Ed448":
		allowed = []string{"sign"}
		if public {
			allowed = []string{"verify"}
		}
	default:
		return w.domException("The algorithm is not supported", "NotSupportedError", js.Value{})
	}
	if hasAnyNotIn(usages, allowed...) {
		return w.domException("Unsupported key usage for a "+name+" key", "SyntaxError", js.Value{})
	}
	return nil
}

func (w *webCrypto) cfrgGenerateKey(alg *algorithm, extractable bool, usages []string) (*keyGen, error) {
	switch alg.name {
	case "Ed25519", "Ed448":
		if hasAnyNotIn(usages, "sign", "verify") {
			return nil, w.domException("Unsupported key usage for an "+alg.name+" key", "SyntaxError", js.Value{})
		}
	case "X25519", "X448":
		if hasAnyNotIn(usages, "deriveKey", "deriveBits") {
			return nil, w.domException("Unsupported key usage for an "+alg.name+" key", "SyntaxError", js.Value{})
		}
	}
	set := dedupe(usages)
	return &keyGen{
		pair: true,
		generate: func() (*keyData, error) {
			return generateKeyPair(w.b.rnd, strings.ToLower(alg.name))
		},
		make: func(k *keyData) (js.Value, error) {
			a, err := w.object("name", alg.name)
			if err != nil {
				return js.Value{}, err
			}
			pubU, privU := usagesUnion(set, "verify"), usagesUnion(set, "sign")
			if alg.name == "X25519" || alg.name == "X448" {
				pubU, privU = []string{}, usagesUnion(set, "deriveKey", "deriveBits")
			}
			return w.pairOf(k, a, pubU, privU, extractable, true)
		},
	}, nil
}

// cfrgRawKey is createCFRGRawKey: a raw public key, or a private one (a JWK's d).
func (w *webCrypto) cfrgRawKey(name string, data []byte, public bool) (*keyData, error) {
	want := map[string]int{"Ed25519": 32, "X25519": 32, "Ed448": 57, "X448": 56}[name]
	if len(data) != want {
		return nil, w.domException(name+" raw keys must be exactly "+strconv.Itoa(want)+"-bytes", "DataError", js.Value{})
	}
	k, err := cfrgRaw(name, data, public)
	if err != nil {
		return nil, w.domException("Invalid keyData", "DataError", js.Value{})
	}
	return k, nil
}

func (w *webCrypto) cfrgImportKey(in *keyInput, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	name := alg.name
	var k *keyData
	var err error
	switch in.format {
	case "KeyObject":
		if err := w.verifyCfrgKeyUse(name, in.key.kind() == "public", usages); err != nil {
			return js.Value{}, err
		}
		k = in.key
	case "spki":
		if err := w.verifyCfrgKeyUse(name, true, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "spki", nil, false); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPublicKey's error
		}
	case "pkcs8":
		if err := w.verifyCfrgKeyUse(name, false, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.b.parsedKey(in.raw, "der", "pkcs8", nil, true); err != nil {
			return js.Value{}, w.invalidKeyData(err) // createPrivateKey's error
		}
	case "jwk":
		kty, _ := in.jwkString("kty")
		if kty == "" {
			return js.Value{}, w.domException("Invalid keyData", "DataError", js.Value{})
		}
		if kty != "OKP" {
			return js.Value{}, w.domException("Invalid JWK \"kty\" Parameter", "DataError", js.Value{})
		}
		if crv, _ := in.jwkString("crv"); crv != name {
			return js.Value{}, w.domException("JWK \"crv\" Parameter and algorithm name mismatch", "DataError", js.Value{})
		}
		_, hasD := in.jwk["d"]
		use := "sig"
		if name == "X25519" || name == "X448" {
			use = "enc"
		}
		if err := w.jwkCommon(in, usages, use, extractable); err != nil {
			return js.Value{}, err
		}
		if a, ok := in.jwkString("alg"); ok && (name == "Ed25519" || name == "Ed448") && a != name && a != "EdDSA" {
			return js.Value{}, w.domException("JWK \"alg\" does not match the requested algorithm", "DataError", js.Value{})
		}
		x, hasX := in.jwkString("x")
		if hasD && !hasX {
			return js.Value{}, w.domException("Invalid JWK", "DataError", js.Value{})
		}
		if err := w.verifyCfrgKeyUse(name, !hasD, usages); err != nil {
			return js.Value{}, err
		}
		pubKey, err := w.cfrgRawKey(name, base64Loose(x), true)
		if err != nil {
			return js.Value{}, w.invalidKeyData(err)
		}
		k = pubKey
		if hasD {
			d, _ := in.jwkString("d")
			priv, err := w.cfrgRawKey(name, base64Loose(d), false)
			if err != nil {
				return js.Value{}, w.invalidKeyData(err)
			}
			if !(&keyData{pub: priv.pub}).equals(pubKey) {
				e, err := w.r.NewError("TypeError", "Invalid JWK data")
				if err != nil {
					return js.Value{}, err
				}
				if err := e.Set("code", "ERR_CRYPTO_INVALID_JWK"); err != nil {
					return js.Value{}, err
				}
				return js.Value{}, w.domException("Invalid keyData", "DataError", e)
			}
			k = priv
		}
	case "raw":
		if err := w.verifyCfrgKeyUse(name, true, usages); err != nil {
			return js.Value{}, err
		}
		if k, err = w.cfrgRawKey(name, in.raw, true); err != nil {
			return js.Value{}, err
		}
	}
	if k.asymmetricKeyType() != strings.ToLower(name) {
		return js.Value{}, w.domException("Invalid key type", "DataError", js.Value{})
	}
	a, err := w.object("name", name)
	if err != nil {
		return js.Value{}, err
	}
	return w.newKeyFrom(in, k, a, usages, extractable)
}

// base64Loose is Buffer.from(s, 'base64'): both alphabets, padding optional, junk skipped.
func base64Loose(s string) []byte {
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case c == '+' || c == '-':
			b.WriteByte('+')
		case c == '/' || c == '_':
			b.WriteByte('/')
		case c == '=':
			goto done
		}
	}
done:
	out, _ := base64.RawStdEncoding.DecodeString(strings.TrimRight(b.String(), "="))
	return out
}

func (w *webCrypto) eddsaSignVerify(key *cryptoKey, data []byte, alg *algorithm, signature []byte, verify bool) (js.Value, error) {
	want := "private"
	if verify {
		want = "public"
	}
	if key.typ != want {
		return js.Value{}, w.domException("Key must be a "+want+" key", "InvalidAccessError", js.Value{})
	}
	k := key.key
	if !verify {
		return w.pkeyBytes(func() ([]byte, error) {
			switch p := k.priv.(type) {
			case ed25519.PrivateKey:
				return ed25519.Sign(p, data), nil
			case ed448.PrivateKey:
				return ed448.Sign(p, data, ""), nil
			}
			return nil, errSignJob
		})
	}
	return w.verifyJob(func() (bool, error) {
		switch p := k.pub.(type) {
		case ed25519.PublicKey:
			return ed25519.Verify(p, data, signature), nil
		case ed448.PublicKey:
			return ed448.Verify(p, data, signature, ""), nil
		}
		return false, nil
	})
}

// ── ECDH, X25519, X448 ──────────────────────────────────────────────────────────────────────────

var errDeriveBits = errors.New("Failed to derive bits")

func (w *webCrypto) ecdhDeriveBits(alg *algorithm, baseKey *cryptoKey, length *float64) (js.Value, error) {
	pubV := alg.members["public"].(js.Value)
	pub, err := w.keyOf(pubV)
	if err != nil {
		return js.Value{}, err
	}
	if baseKey.typ != "private" {
		return js.Value{}, w.domException("baseKey must be a private key", "InvalidAccessError", js.Value{})
	}
	if pub.alg.name != baseKey.alg.name {
		return js.Value{}, w.domException("The public and private keys must be of the same type", "InvalidAccessError", js.Value{})
	}
	if pub.alg.name == "ECDH" && pub.alg.namedCurve != baseKey.alg.namedCurve {
		return js.Value{}, w.domException("Named curve mismatch", "InvalidAccessError", js.Value{})
	}
	priv, peer := baseKey.key, pub.key
	return w.fetchingJob(keytypeJobFailed, func() ([]byte, error) { return sharedSecret(priv, peer) }, func(bits []byte) (js.Value, error) {
		if length == nil {
			return w.arrayBuffer(bits)
		}
		n := int(math.Ceil(*length / 8))
		if len(bits) < n {
			return js.Value{}, w.domException("derived bit length is too small", "OperationError", js.Value{})
		}
		out := append([]byte(nil), bits[:n]...)
		if mod := int(*length) % 8; mod != 0 {
			out[n-1] &= byte(0xff << (8 - mod))
		}
		return w.arrayBuffer(out)
	}, nil)
}

// sharedSecret is ECDH between a private key and a public one of the same kind.
func sharedSecret(priv, peer *keyData) ([]byte, error) {
	switch p := priv.priv.(type) {
	case *ossl.ECPrivateKey:
		pp, ok := peer.pub.(*ossl.ECPublicKey)
		if !ok {
			return nil, errDeriveBits
		}
		s, err := p.ECDH(pp)
		if err != nil {
			return nil, errDeriveBits
		}
		return s, nil
	}
	if priv.xpriv != nil {
		pp, ok := peer.pub.(*ecdh.PublicKey)
		if !ok {
			return nil, errDeriveBits
		}
		s, err := priv.xpriv.ECDH(pp)
		if err != nil {
			return nil, errDeriveBits
		}
		return s, nil
	}
	if priv.x448 != nil {
		pp, ok := peer.pub.(x448Public)
		if !ok {
			return nil, errDeriveBits
		}
		return x448Shared(priv.x448, pp)
	}
	return nil, errDeriveBits
}
