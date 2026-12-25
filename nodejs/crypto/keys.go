package crypto

import (
	"bytes"
	"crypto"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/subtle"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/cloudflare/circl/sign/ed448"

	"github.com/samyfodil/warp/nodejs/internal/ec"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// A keyData is what a KeyObject holds: secret bytes, or an asymmetric key (public or private).
type keyData struct {
	secret []byte
	pub    crypto.PublicKey
	// priv is an *rsa.PrivateKey, ed25519.PrivateKey, ed448.PrivateKey or one of ossl's EC, DSA, DH
	// and RSA-PSS keys; nil for a public key.
	priv   crypto.PrivateKey
	xpriv  *ecdh.PrivateKey
	x448   *x448Key
	legacy atomic.Pointer[legacyKey]
}

func (k *keyData) kind() string {
	switch {
	case k.pub == nil && k.priv == nil && k.xpriv == nil && k.x448 == nil:
		return "secret" // of any length, none included
	case k.priv != nil || k.xpriv != nil || k.x448 != nil:
		return "private"
	}
	return "public"
}

// asymmetricKeyType is node's: rsa, rsa-pss, dsa, dh, ec, ed25519, ed448, x25519, x448; "" for an
// X9.42 DH key or an SM2 key, which node has no name for.
func (k *keyData) asymmetricKeyType() string {
	switch p := k.pub.(type) {
	case *ossl.ECPublicKey:
		if p.SM2 {
			return ""
		}
		return "ec"
	case *ossl.RSAPSSPublicKey:
		return "rsa-pss"
	case *ossl.DSAPublicKey:
		return "dsa"
	case *ossl.DHPublicKey:
		if p.X942 {
			return ""
		}
		return "dh"
	case ed448.PublicKey:
		return "ed448"
	case x448Public:
		return "x448"
	case *rsa.PublicKey:
		return "rsa"
	case ed25519.PublicKey:
		return "ed25519"
	case *ecdh.PublicKey:
		return "x25519"
	}
	return ""
}

// nistCurves are the curves EC_curve_nist2nid finds by their NIST names.
var nistCurves = map[string]string{
	"B-163": "sect163r2", "B-233": "sect233r1", "B-283": "sect283r1", "B-409": "sect409r1", "B-571": "sect571r1",
	"K-163": "sect163k1", "K-233": "sect233k1", "K-283": "sect283k1", "K-409": "sect409k1", "K-571": "sect571k1",
	"P-192": "prime192v1", "P-224": "secp224r1", "P-256": "prime256v1", "P-384": "secp384r1", "P-521": "secp521r1",
}

// curveFromName is GetCurveFromName: the short name of the object EC_curve_nist2nid, then
// OBJ_sn2nid finds for name, which need not be a curve; false for none.
func curveFromName(name string) (string, bool) {
	if sn, ok := nistCurves[name]; ok {
		return sn, true
	}
	return name, ossl.KnownShortName(name)
}

// curveName is OBJ_nid2sn of the curve's NID: UNDEF for explicit parameters of no curve OpenSSL has.
func curveName(c *ec.Curve) string {
	if c.NID == 0 {
		return "UNDEF"
	}
	return c.Name
}

// builtinCurveNames are the short names of EC_get_builtin_curves' curves, in its order.
func builtinCurveNames() []string {
	var names []string
	for _, c := range ec.Curves() {
		names = append(names, c.Name)
	}
	return names
}

// jwkCurves are the curves ExportJWKEcKey names, by their short names.
var jwkCurves = map[string]string{"prime256v1": "P-256", "secp256k1": "secp256k1", "secp384r1": "P-384", "secp521r1": "P-521"}

// ── parsing ──────────────────────────────────────────────────────────────────────────────────────

var errUnsupportedKey = errors.New("error:1E08010C:DECODER routines::unsupported")

// publicHalf is k's public key, a KeyObject of the same EVP_PKEY.
func (k *keyData) publicHalf() *keyData {
	h := &keyData{pub: k.pub}
	h.legacy.Store(k.legacyKey())
	return h
}

// legacyKey is an EVP_PKEY's legacy key (its legacy_cache_pkey): exported from the provider's key
// the first time a legacy API asks for it, and then kept. The KeyObjects of an EVP_PKEY share it.
type legacyKey struct{ cached atomic.Bool }

// form is evp_pkey_get_legacy's success: a legacy key kept, or one exported now, which no provider
// does under fips=yes.
func (l *legacyKey) form(fips bool) bool {
	if l.cached.Load() {
		return true
	}
	if fips {
		return false
	}
	l.cached.Store(true)
	return true
}

// legacyKey is the legacy key cache of k's EVP_PKEY.
func (k *keyData) legacyKey() *legacyKey {
	if l := k.legacy.Load(); l != nil {
		return l
	}
	k.legacy.CompareAndSwap(nil, new(legacyKey))
	return k.legacy.Load()
}

// bornLegacy is k made a legacy key, as node's JWK import of an RSA or EC key makes one.
func (k *keyData) bornLegacy() *keyData {
	k.legacyKey().cached.Store(true)
	return k
}

// osslKeyData is the keyData of a key ossl read, nil for one a KeyObject cannot hold.
func osslKeyData(k any) *keyData {
	switch k := k.(type) {
	case ossl.X448PrivateKey:
		x, err := newX448(k)
		if err != nil {
			return nil
		}
		return x448KeyData(x)
	case ossl.X448PublicKey:
		return &keyData{pub: x448Public(k)}
	case *rsa.PublicKey, *ossl.ECPublicKey, ed25519.PublicKey, ed448.PublicKey, *ecdh.PublicKey,
		*ossl.RSAPSSPublicKey, *ossl.DSAPublicKey, *ossl.DHPublicKey:
		return &keyData{pub: k}
	}
	return privateKeyData(k)
}

func privateKeyData(priv any) *keyData {
	switch p := priv.(type) {
	case *ossl.RSAPSSPrivateKey:
		return &keyData{pub: p.Public(), priv: p}
	case *ossl.DSAPrivateKey:
		return &keyData{pub: &p.DSAPublicKey, priv: p}
	case *ossl.DHPrivateKey:
		return &keyData{pub: &p.DHPublicKey, priv: p}
	case *rsa.PrivateKey:
		return &keyData{pub: &p.PublicKey, priv: p}
	case *ossl.ECPrivateKey:
		return &keyData{pub: &p.ECPublicKey, priv: p}
	case ed25519.PrivateKey:
		return &keyData{pub: p.Public(), priv: p}
	case ed448.PrivateKey:
		return &keyData{pub: p.Public(), priv: p}
	case *ecdh.PrivateKey:
		if p.Curve() == ecdh.X25519() {
			return &keyData{pub: p.PublicKey(), xpriv: p}
		}
	}
	return nil
}

// ── export ───────────────────────────────────────────────────────────────────────────────────────

// exportKey is KeyObject.export for format pem or der, of type pkcs1, spki, pkcs8 or sec1.
func exportKey(k *keyData, format, typ string) ([]byte, error) {
	var der []byte
	var blockType string
	var err error
	private := k.kind() == "private"
	if typ == "spki" || typ == "pkcs8" {
		d, ok, err := marshal448(k, typ == "pkcs8")
		if ok {
			if err != nil {
				return nil, err
			}
			if format == "der" {
				return d, nil
			}
			bt := "PUBLIC KEY"
			if typ == "pkcs8" {
				bt = "PRIVATE KEY"
			}
			return pem.EncodeToMemory(&pem.Block{Type: bt, Bytes: d}), nil
		}
	}
	switch {
	case typ == "spki":
		if d, ok, err := ossl.MarshalSPKI(k.pub); ok {
			return osslEncoded(d, err, format, "PUBLIC KEY", errEncodePublic)
		}
	case typ == "pkcs8" && private:
		if d, ok, err := ossl.MarshalPKCS8(k.priv); ok {
			return osslEncoded(d, err, format, "PRIVATE KEY", errEncodePrivate)
		}
	}
	switch typ {
	case "spki":
		der, err = x509.MarshalPKIXPublicKey(k.pub)
		blockType = "PUBLIC KEY"
	case "pkcs1":
		if private {
			p, ok := k.priv.(*rsa.PrivateKey)
			if !ok {
				return nil, errEncodePrivate
			}
			der, blockType = x509.MarshalPKCS1PrivateKey(p), "RSA PRIVATE KEY"
		} else {
			p, ok := k.pub.(*rsa.PublicKey)
			if !ok {
				return nil, errExpectingRSAKey
			}
			der, blockType = x509.MarshalPKCS1PublicKey(p), "RSA PUBLIC KEY"
		}
	case "pkcs8":
		var priv any = k.priv
		if k.xpriv != nil {
			priv = k.xpriv
		}
		der, err = x509.MarshalPKCS8PrivateKey(priv)
		blockType = "PRIVATE KEY"
	case "sec1":
		// An SM2 key is no EVP_PKEY_EC, which SEC1 takes.
		p, ok := k.priv.(*ossl.ECPrivateKey)
		if !ok || p.SM2 {
			return nil, errEncodePrivate
		}
		d, err := ossl.MarshalSEC1(p)
		return osslEncoded(d, err, format, "EC PRIVATE KEY", errEncodePrivate)
	default:
		return nil, errUnsupportedKey
	}
	if err != nil {
		return nil, err
	}
	if format == "der" {
		return der, nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), nil
}

// encodeFailure is an export's failure that OpenSSL raises nothing for, which node throws as a
// plain Error.
type encodeFailure string

func (e encodeFailure) Error() string { return string(e) }

const (
	errEncodePrivate = encodeFailure("Failed to encode private key")
	errEncodePublic  = encodeFailure("Failed to encode public key")
)

// errExpectingRSAKey is EVP_PKEY_get0_RSA's failure on a key of another type, which
// PEM_write_bio_RSAPublicKey and i2d_RSAPublicKey_bio raise.
var errExpectingRSAKey = errors.New("error:0300007F:digital envelope routines::expecting an rsa key")

// osslEncoded is the DER ossl encoded, PEM of blockType for format pem; for its error, the first
// error OpenSSL raised, taken off the queue (ERR_get_error), or failed when it raised nothing.
func osslEncoded(der []byte, err error, format, blockType string, failed error) ([]byte, error) {
	if err != nil {
		if e, ok := err.(*ossl.Error); ok && e.Reason != "" {
			return nil, osslRaised{ossl.Raised{Lib: e.Lib, Reason: e.Reason}.String()}
		}
		return nil, failed
	}
	if format == "der" {
		return der, nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), nil
}

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// padded is n's big-endian bytes, left-padded to size (a JWK's EC coordinates are fixed-size).
func padded(n *big.Int, size int) []byte {
	b := n.Bytes()
	if len(b) >= size {
		return b
	}
	return append(make([]byte, size-len(b)), b...)
}

// jwk is KeyObject.export({ format: 'jwk' }): the members in node's order.
func jwk(k *keyData) ([][2]string, error) {
	if k.kind() == "secret" {
		return [][2]string{{"kty", "oct"}, {"k", b64u(k.secret)}}, nil
	}
	switch pub := k.pub.(type) {
	case *rsa.PublicKey:
		out := [][2]string{{"kty", "RSA"}, {"n", b64u(pub.N.Bytes())}, {"e", b64u(big.NewInt(int64(pub.E)).Bytes())}}
		if p, ok := k.priv.(*rsa.PrivateKey); ok {
			p.Precompute()
			out = append(out, [2]string{"d", b64u(p.D.Bytes())}, [2]string{"p", b64u(p.Primes[0].Bytes())},
				[2]string{"q", b64u(p.Primes[1].Bytes())}, [2]string{"dp", b64u(p.Precomputed.Dp.Bytes())},
				[2]string{"dq", b64u(p.Precomputed.Dq.Bytes())}, [2]string{"qi", b64u(p.Precomputed.Qinv.Bytes())})
		}
		return out, nil
	case *ossl.ECPublicKey:
		// ExportJWKEcKey: the coordinates and the private number at the field's length.
		if pub.SM2 {
			return nil, errJWKUnsupported
		}
		c := pub.Group.Curve
		if pub.Point.Infinity() {
			return nil, osslRaised{ossl.Raised{Lib: ossl.LibEC, Reason: "point at infinity"}.String()}
		}
		crv, ok := jwkCurves[c.Name]
		if !ok || c.NID == 0 {
			return nil, errJWKCurve("Unsupported JWK EC curve: " + curveName(c) + ".")
		}
		out := [][2]string{{"kty", "EC"}, {"x", b64u(padded(pub.Point.X, c.FieldLen))},
			{"y", b64u(padded(pub.Point.Y, c.FieldLen))}, {"crv", crv}}
		if p, ok := k.priv.(*ossl.ECPrivateKey); ok {
			out = append(out, [2]string{"d", b64u(binPad(p.D, c.FieldLen))})
		}
		return out, nil
	case ed25519.PublicKey:
		out := [][2]string{{"crv", "Ed25519"}}
		if p, ok := k.priv.(ed25519.PrivateKey); ok {
			out = append(out, [2]string{"d", b64u(p.Seed())})
		}
		return append(out, [2]string{"x", b64u(pub)}, [2]string{"kty", "OKP"}), nil
	case *ecdh.PublicKey:
		out := [][2]string{{"crv", "X25519"}}
		if k.xpriv != nil {
			out = append(out, [2]string{"d", b64u(k.xpriv.Bytes())})
		}
		return append(out, [2]string{"x", b64u(pub.Bytes())}, [2]string{"kty", "OKP"}), nil
	case ed448.PublicKey:
		out := [][2]string{{"crv", "Ed448"}}
		if p, ok := k.priv.(ed448.PrivateKey); ok {
			out = append(out, [2]string{"d", b64u(p.Seed())})
		}
		return append(out, [2]string{"x", b64u(pub)}, [2]string{"kty", "OKP"}), nil
	case x448Public:
		out := [][2]string{{"crv", "X448"}}
		if k.x448 != nil {
			out = append(out, [2]string{"d", b64u(k.x448.secret[:])})
		}
		return append(out, [2]string{"x", b64u(pub[:])}, [2]string{"kty", "OKP"}), nil
	}
	return nil, errJWKUnsupported
}

// errJWKUnsupported is ExportJWKAsymmetricKey's failure on a key JWK has no type for: DSA, DH,
// SM2, and RSA-PSS but for Web Crypto's.
var errJWKUnsupported = errors.New("Unsupported JWK Key Type.")

// errJWKCurve is ExportJWKEcKey's failure on a curve JWK has no name for.
type errJWKCurve string

func (e errJWKCurve) Error() string { return string(e) }

// binPad is n's bytes padded to size, as SetEncodedValue writes them. For an n of more bytes,
// BN_bn2binpad fails and node exports its buffer as malloc left it; zeros here.
func binPad(n *big.Int, size int) []byte {
	if len(n.Bytes()) > size {
		return make([]byte, size)
	}
	return padded(n, size)
}

// jwkImport makes a key of a JWK's members (kty RSA, EC, OKP or oct).
func jwkImport(m map[string]string, wantPrivate bool) (*keyData, error) {
	dec := func(name string) ([]byte, error) {
		v, ok := m[name]
		if !ok {
			return nil, errors.New("missing " + name)
		}
		return base64.RawURLEncoding.DecodeString(trimPad(v))
	}
	num := func(name string) (*big.Int, error) {
		b, err := dec(name)
		if err != nil {
			return nil, err
		}
		return new(big.Int).SetBytes(b), nil
	}
	_, hasD := m["d"]
	if wantPrivate && !hasD {
		return nil, errors.New("not a private key")
	}
	switch m["kty"] {
	case "oct":
		b, err := dec("k")
		if err != nil {
			return nil, err
		}
		return &keyData{secret: b}, nil
	case "RSA":
		n, err := num("n")
		if err != nil {
			return nil, err
		}
		e, err := num("e")
		if err != nil {
			return nil, err
		}
		pub := &rsa.PublicKey{N: n, E: int(e.Int64())}
		if !hasD || !wantPrivate {
			return (&keyData{pub: pub}).bornLegacy(), nil
		}
		var parts [3]*big.Int
		for i, name := range []string{"d", "p", "q"} {
			if parts[i], err = num(name); err != nil {
				return nil, err
			}
		}
		priv := &rsa.PrivateKey{PublicKey: *pub, D: parts[0], Primes: []*big.Int{parts[1], parts[2]}}
		if err := priv.Validate(); err != nil {
			return nil, err
		}
		priv.Precompute()
		return privateKeyData(priv).bornLegacy(), nil
	case "EC":
		return jwkECKey(m, wantPrivate)
	case "OKP":
		x, err := dec("x")
		if err != nil {
			return nil, err
		}
		switch m["crv"] {
		case "Ed448", "X448":
			size := map[string]int{"Ed448": ed448.PublicKeySize, "X448": 56}[m["crv"]]
			if len(x) != size {
				return nil, errors.New("invalid key")
			}
			pub, err := cfrgRaw(m["crv"], x, true)
			if err != nil || !hasD || !wantPrivate {
				return pub, err
			}
			d, err := dec("d")
			if err != nil {
				return nil, err
			}
			priv, err := cfrgRaw(m["crv"], d, false)
			if err != nil {
				return nil, err
			}
			if !(&keyData{pub: priv.pub}).equals(pub) {
				return nil, errors.New("invalid key")
			}
			return priv, nil
		case "Ed25519":
			if len(x) != ed25519.PublicKeySize {
				return nil, errors.New("invalid key")
			}
			if !hasD || !wantPrivate {
				return &keyData{pub: ed25519.PublicKey(x)}, nil
			}
			d, err := dec("d")
			if err != nil || len(d) != ed25519.SeedSize {
				return nil, errors.New("invalid key")
			}
			return privateKeyData(ed25519.NewKeyFromSeed(d)), nil
		case "X25519":
			pub, err := ecdh.X25519().NewPublicKey(x)
			if err != nil {
				return nil, err
			}
			if !hasD || !wantPrivate {
				return &keyData{pub: pub}, nil
			}
			d, err := dec("d")
			if err != nil {
				return nil, err
			}
			priv, err := ecdh.X25519().NewPrivateKey(d)
			if err != nil {
				return nil, err
			}
			return privateKeyData(priv), nil
		}
	}
	return nil, errors.New("unsupported key type")
}

// errInvalidJWK is a JWK's import failure node throws with its own message.
type errInvalidJWK string

func (e errInvalidJWK) Error() string { return string(e) }

// jwkECKey is ImportJWKEcKey: the public key the coordinates give, which must be a point of the
// curve's order (EC_KEY_set_public_key_affine_coordinates), and a private number, taken as it is.
func jwkECKey(m map[string]string, wantPrivate bool) (*keyData, error) {
	sn, ok := curveFromName(m["crv"])
	c := ec.ByName(sn)
	if !ok || c == nil {
		return nil, errInvalidJWK("Invalid EC curve name")
	}
	invalid := errInvalidJWK("Invalid JWK EC key")
	x, y := new(big.Int).SetBytes(base64Loose(m["x"])), new(big.Int).SetBytes(base64Loose(m["y"]))
	pt := ec.Point{X: x, Y: y}
	if x.Cmp(c.P) >= 0 || y.Cmp(c.P) >= 0 {
		return nil, invalid
	}
	pub := &ossl.ECPublicKey{Group: ossl.NamedGroup(c, false), Point: pt, Form: ec.Uncompressed}
	if pub.CheckKey() != nil {
		return nil, invalid
	}
	d, hasD := m["d"]
	if !wantPrivate || !hasD {
		return (&keyData{pub: pub}).bornLegacy(), nil
	}
	return privateKeyData(&ossl.ECPrivateKey{ECPublicKey: *pub, D: new(big.Int).SetBytes(base64Loose(d)), Version: 1}).bornLegacy(), nil
}

func trimPad(s string) string {
	for len(s) > 0 && s[len(s)-1] == '=' {
		s = s[:len(s)-1]
	}
	return s
}

func (k *keyData) equals(o *keyData) bool {
	if k.kind() != o.kind() {
		return false
	}
	if k.kind() == "secret" {
		return len(k.secret) == len(o.secret) && subtle.ConstantTimeCompare(k.secret, o.secret) == 1
	}
	if eq, ok := typedKeysEqual(k.pub, o.pub); ok {
		return eq
	}
	if k.priv != nil {
		e, ok := k.priv.(interface{ Equal(crypto.PrivateKey) bool })
		return ok && e.Equal(o.priv)
	}
	if k.xpriv != nil {
		return o.xpriv != nil && k.xpriv.Equal(o.xpriv)
	}
	if k.x448 != nil {
		return o.x448 != nil && subtle.ConstantTimeCompare(k.x448.secret[:], o.x448.secret[:]) == 1
	}
	return publicKeysEqual(k.pub, o.pub)
}

// publicKeysEqual is EVP_PKEY_eq of two public keys.
func publicKeysEqual(a, b crypto.PublicKey) bool {
	if eq, ok := typedKeysEqual(a, b); ok {
		return eq
	}
	if p, ok := a.(x448Public); ok {
		q, ok := b.(x448Public)
		return ok && p == q
	}
	e, ok := a.(interface{ Equal(crypto.PublicKey) bool })
	return ok && e.Equal(b)
}

// ── key generation ───────────────────────────────────────────────────────────────────────────────

// ecKeygen is EcKeyGenTraits' key: on the curve GetCurveFromName finds for name, its parameters
// encoded in full for explicit; or for the name of an EdDSA or ECDH key type, a key of it.
func ecKeygen(rnd io.Reader, name string, explicit bool) (*keyData, error) {
	sn, _ := curveFromName(name)
	switch sn {
	case "ED25519", "ED448", "X25519", "X448":
		return generateKeyPair(rnd, strings.ToLower(sn))
	}
	c := ec.ByName(sn)
	if c == nil {
		return nil, keygenFailure(&ossl.Error{Lib: ossl.LibEC, Reason: "invalid curve"})
	}
	g := ossl.NamedGroup(c, explicit)
	p, err := ossl.GenerateECKey(rnd, g, g.SM2())
	if err != nil {
		return nil, err
	}
	return privateKeyData(p), nil
}

// generateKeyPair is an EdDSA or ECDH key of typ (keygen.go has the other types).
func generateKeyPair(rnd io.Reader, typ string) (*keyData, error) {
	switch typ {
	case "ed25519":
		_, p, err := ed25519.GenerateKey(rnd)
		if err != nil {
			return nil, err
		}
		return privateKeyData(p), nil
	case "x25519":
		p, err := ecdh.X25519().GenerateKey(rnd)
		if err != nil {
			return nil, err
		}
		return privateKeyData(p), nil
	case "ed448", "x448":
		return generate448(rnd, typ)
	}
	return nil, errors.New("unsupported key type " + typ)
}

// ── signatures ───────────────────────────────────────────────────────────────────────────────────

// node's RSA padding and PSS salt-length constants.
const (
	rsaPKCS1Padding    = 1
	rsaNoPadding       = 3
	rsaPKCS1OAEP       = 4
	rsaX931Padding     = 5
	rsaPKCS1PSSPadding = 6

	pssSaltLenDigest  = -1
	pssSaltLenMaxSign = -2
	pssSaltLenAuto    = -2
	pssSaltLenMax     = -3
)

type signOpts struct {
	d          *digest // nil: the key's default (EdDSA takes none)
	padding    int
	hasPadding bool // padding given, not the key's default
	saltLength int
	hasSalt    bool
	p1363      bool // ECDSA's r || s rather than DER
	stream     bool // a Sign's or a Verify's: OpenSSL is given the padding before the digest
}

// eddsa is whether k is an Ed25519 or an Ed448 key, which signs data whole.
func (k *keyData) eddsa() bool {
	switch k.pub.(type) {
	case ed25519.PublicKey, ed448.PublicKey:
		return true
	}
	return false
}

func (o signOpts) digest() *digest {
	if o.d == nil {
		return digests["sha256"]
	}
	return o.d
}

// digestOf is data's digest as the signature takes it: an XOF's of its default length.
func (o signOpts) digestOf(data []byte) []byte {
	s := newHashState(o.digest(), -1)
	s.write(data)
	return s.sum()
}

// rsaSetup is what OpenSSL checks as an RSA signature is set up. crypto.sign and crypto.verify give
// it the digest, then the padding and its salt length; a Sign or a Verify gives it the padding
// first, when X9.31 has no digest to take.
func (o signOpts) rsaSetup() (*digest, error) {
	d := o.digest()
	if !o.stream && d.rsa == nil {
		return nil, errDigestNotAllowed
	}
	switch o.padding {
	case rsaPKCS1Padding, rsaNoPadding, rsaX931Padding, rsaPKCS1PSSPadding:
	default:
		return nil, errPaddingNotRSA
	}
	if !o.stream {
		if err := o.paddingTakes(d); err != nil {
			return nil, err
		}
	} else if o.padding == rsaX931Padding {
		return nil, errInvalidX931Digest
	}
	if o.padding == rsaPKCS1PSSPadding && o.hasSalt && o.saltLength < pssSaltLenMax {
		return nil, errInvalidSaltLength
	}
	if !o.stream {
		return d, nil
	}
	if d.rsa == nil {
		return nil, errDigestNotAllowed
	}
	return d, o.paddingTakes(d)
}

// paddingTakes is rsa_check_padding: no padding takes no digest, X9.31 only those it has an id for.
func (o signOpts) paddingTakes(d *digest) error {
	switch o.padding {
	case rsaNoPadding:
		return errInvalidPadding
	case rsaX931Padding:
		if _, ok := x931HashID[d.name]; !ok {
			return errInvalidX931Digest
		}
	}
	return nil
}

// salt is the PSS salt length OpenSSL is given: by default, the longest when signing and any when
// verifying.
func (o signOpts) salt() int {
	if o.hasSalt {
		return o.saltLength
	}
	return pssSaltLenAuto
}

var (
	errNotSigningKey     = errors.New("error:03000096:digital envelope routines::operation not supported for this keytype")
	errInvalidDigest     = errors.New("error:1C80007A:Provider routines::invalid digest")
	errDigestNotAllowed  = errors.New("error:1C8000AE:Provider routines::digest not allowed")
	errInvalidPadding    = errors.New("error:1C8000A8:Provider routines::invalid padding mode")
	errInvalidX931Digest = errors.New("error:1C8000AA:Provider routines::invalid x931 digest")
	errKeySizeTooSmall   = errors.New("error:1C8000AB:Provider routines::key size too small")
	errInvalidSaltLength = errors.New("error:1C800070:Provider routines::invalid salt length")
	errDigestTooBig      = errors.New("error:02000070:rsa routines::digest too big for rsa key")
)

// sign is crypto.sign: EdDSA signs the data, the other keys its digest.
func sign(rnd io.Reader, k *keyData, data []byte, o signOpts) ([]byte, error) {
	switch p := k.priv.(type) {
	case ed25519.PrivateKey:
		if o.d != nil {
			return nil, errInvalidDigest
		}
		return ed25519.Sign(p, data), nil
	case ed448.PrivateKey:
		if o.d != nil {
			return nil, errInvalidDigest
		}
		return ed448.Sign(p, data, ""), nil
	case *ossl.ECPrivateKey:
		if p.SM2 {
			o, err := o.sm2()
			if err != nil {
				return nil, err
			}
			e, err := sm2Digest(&p.ECPublicKey, o.d, data)
			if err != nil {
				return nil, osslErrors(err)
			}
			return signDigest(rnd, k, e, o)
		}
	}
	o, err := o.keyDigest(k)
	if err != nil {
		return nil, err
	}
	return signDigest(rnd, k, o.digestOf(data), o)
}

// sm2 is o for an SM2 key's signature, which takes SM3 only, by default (sm2sig_set_mdname).
func (o signOpts) sm2() (signOpts, error) {
	switch {
	case o.d == nil:
		o.d = digests["sm3"]
	case o.d.name != "sm3":
		return o, errInvalidDigest
	}
	return o, nil
}

// sm2Digest is what crypto.sign and crypto.verify sign by an SM2 key (EVP_DigestSign): the digest
// of the key's Z and the data.
func sm2Digest(k *ossl.ECPublicKey, d *digest, data []byte) ([]byte, error) {
	z, err := k.SM2Z(d.new())
	if err != nil {
		return nil, err
	}
	h := d.new()
	h.Write(z)
	h.Write(data)
	return h.Sum(nil), nil
}

// signDigest signs sum, a digest made with o's digest.
func signDigest(rnd io.Reader, k *keyData, sum []byte, o signOpts) ([]byte, error) {
	switch p := k.priv.(type) {
	case *rsa.PrivateKey:
		d, err := o.rsaSetup()
		if err != nil {
			return nil, err
		}
		switch o.padding {
		case rsaPKCS1PSSPadding:
			if d.name == "mdc2" {
				return nil, errInvalidPadding // OpenSSL signs MDC-2 with PKCS#1 v1.5 only
			}
			return pssSign(rnd, p, d.new, d.new, sum, o.salt())
		case rsaX931Padding:
			em, err := x931Encode(d, sum, p.Size())
			if err != nil {
				return nil, err
			}
			return x931Sign(p, em)
		}
		em := append(slices.Clip(d.rsa), sum...)
		if len(em)+11 > p.Size() {
			return nil, errDigestTooBig
		}
		return pkcs1Sign(p, em)
	case *ossl.ECPrivateKey:
		sig := p.SignECDSA
		if p.SM2 {
			// A Sign's digest, which EVP_PKEY_sign signs without Z.
			if _, err := o.sm2(); err != nil {
				return nil, err
			}
			sig = p.SignSM2
		}
		r, s, err := sig(rnd, sum)
		if err != nil {
			return nil, osslErrors(err)
		}
		if n := rsBytes(&p.ECPublicKey); o.p1363 && n > 0 {
			return append(padded(r, n), padded(s, n)...), nil
		}
		return asn1.Marshal(ecdsaSig{r, s})
	case *ossl.DSAPrivateKey:
		sig, err := dsaSign(rnd, p, sum)
		if err != nil || !o.p1363 {
			return sig, err
		}
		return derToP1363(sig, (p.Q.BitLen()+7)/8)
	case *ossl.RSAPSSPrivateKey:
		s, err := o.pssKeySetup(p.Public(), false)
		if err != nil {
			return nil, err
		}
		return pssSign(rnd, p.Key, s.d.new, s.mgf1.new, sum, s.salt)
	}
	return nil, errNotSigningKey
}

// verify is crypto.verify: false for a signature that does not verify, an error for options the key
// does not take.
func verify(k *keyData, data, sig []byte, o signOpts) (bool, error) {
	switch p := k.pub.(type) {
	case ed25519.PublicKey:
		if o.d != nil {
			return false, errInvalidDigest
		}
		return ed25519.Verify(p, data, sig), nil
	case ed448.PublicKey:
		if o.d != nil {
			return false, errInvalidDigest
		}
		return ed448.Verify(p, data, sig, ""), nil
	case *ossl.ECPublicKey:
		if p.SM2 {
			o, err := o.sm2()
			if err != nil {
				return false, err
			}
			e, err := sm2Digest(p, o.d, data)
			if err != nil {
				return false, nil
			}
			return verifyDigest(k, e, sig, o)
		}
	}
	o, err := o.keyDigest(k)
	if err != nil {
		return false, err
	}
	return verifyDigest(k, o.digestOf(data), sig, o)
}

// verifyDigest verifies sig over sum, a digest made with o's digest.
func verifyDigest(k *keyData, sum, sig []byte, o signOpts) (bool, error) {
	switch p := k.pub.(type) {
	case *rsa.PublicKey:
		d, err := o.rsaSetup()
		if err != nil {
			return false, err
		}
		switch o.padding {
		case rsaPKCS1PSSPadding:
			return pssVerify(p, d.new, d.new, sum, sig, o.salt()) == nil, nil
		case rsaX931Padding:
			want, err := x931Encode(d, sum, p.Size())
			if err != nil {
				return false, nil
			}
			return x931Verify(p, want, sig), nil
		}
		return pkcs1Verify(p, d, sum, sig) == nil, nil
	case *ossl.ECPublicKey:
		if n := rsBytes(p); o.p1363 && n > 0 {
			der, err := p1363ToDER(sig, n)
			if err != nil {
				return false, nil
			}
			sig = der
		}
		if p.SM2 {
			if _, err := o.sm2(); err != nil {
				return false, err
			}
		}
		// ECDSA_verify and ossl_sm2_internal_verify: a signature that is the DER of its numbers.
		var s ecdsaSig
		if rest, err := asn1.Unmarshal(sig, &s); err != nil || len(rest) != 0 {
			return false, nil
		}
		if der, err := asn1.Marshal(s); err != nil || !bytes.Equal(der, sig) {
			return false, nil
		}
		if p.SM2 {
			return p.VerifySM2(sum, s.R, s.S), nil
		}
		return p.VerifyECDSA(sum, s.R, s.S), nil
	case *ossl.DSAPublicKey:
		if o.p1363 {
			der, err := p1363ToDER(sig, (p.Q.BitLen()+7)/8)
			if err != nil {
				return false, nil
			}
			sig = der
		}
		return dsaVerify(p, sum, sig), nil
	case *ossl.RSAPSSPublicKey:
		s, err := o.pssKeySetup(p, true)
		if err != nil {
			return false, err
		}
		return pssVerify(p.Key, s.d.new, s.mgf1.new, sum, sig, s.salt) == nil, nil
	}
	return false, errNotSigningKey
}

type ecdsaSig struct{ R, S *big.Int }

// osslErrors is the errors an *ossl.Error raised, first to last.
func osslErrors(err error) error {
	e, ok := err.(*ossl.Error)
	if !ok || e.Reason == "" {
		return err
	}
	var out osslRaised
	for _, r := range e.Errors() {
		out = append(out, r.String())
	}
	return out
}

func derToP1363(der []byte, size int) ([]byte, error) {
	var s ecdsaSig
	if _, err := asn1.Unmarshal(der, &s); err != nil {
		return nil, err
	}
	return append(padded(s.R, size), padded(s.S, size)...), nil
}

func p1363ToDER(sig []byte, size int) ([]byte, error) {
	if len(sig) != 2*size {
		return nil, errors.New("invalid signature length")
	}
	return asn1.Marshal(ecdsaSig{new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:])})
}

// ── RSA encryption ───────────────────────────────────────────────────────────────────────────────

var (
	errDecrypt       = errors.New("error:02000079:rsa routines::oaep decoding error")
	errDataTooLarge  = errors.New("error:0200006E:rsa routines::data too large for key size")
	errNotRSAKey     = errNotSigningKey
	errPaddingNotRSA = errors.New("error:1C8000A5:Provider routines::illegal or unsupported padding mode")
)

func oaepHash(d *digest) *digest {
	if d == nil {
		return digests["sha1"]
	}
	return d
}

// publicEncrypt / privateDecrypt: OAEP (the default) or PKCS#1 v1.5 type 2.
func rsaPublicEncrypt(rnd io.Reader, k *keyData, data []byte, padding int, h *digest, label []byte) ([]byte, error) {
	pub, ok := k.pub.(*rsa.PublicKey)
	if !ok {
		return nil, errNotRSAKey
	}
	switch padding {
	case rsaPKCS1OAEP:
		return oaepEncrypt(rnd, pub, oaepHash(h).new, data, label)
	case rsaPKCS1Padding:
		em, err := pkcs1Pad(rnd, pub.Size(), 2, data)
		if err != nil {
			return nil, err
		}
		return rawRSA(pub, em, nil)
	case rsaNoPadding:
		return noPadding(pub, data, nil)
	}
	return nil, errPaddingNotRSA
}

// rsaPrivateDecrypt takes no PKCS#1 v1.5 padding: node refuses it (CVE-2023-46809) before it gets
// here, OpenSSL 3.0 having no implicit rejection.
func rsaPrivateDecrypt(k *keyData, data []byte, padding int, h *digest, label []byte) ([]byte, error) {
	priv, ok := k.priv.(*rsa.PrivateKey)
	if !ok {
		return nil, errNotRSAKey
	}
	switch padding {
	case rsaPKCS1OAEP:
		out, ok := oaepDecrypt(priv, oaepHash(h).new, data, label)
		if !ok {
			return nil, errDecrypt
		}
		return out, nil
	case rsaNoPadding:
		return noPadding(&priv.PublicKey, data, priv)
	}
	return nil, errPaddingNotRSA
}

// privateEncrypt / publicDecrypt: PKCS#1 v1.5 type 1 over the raw data (no DigestInfo).
func rsaPrivateEncrypt(k *keyData, data []byte, padding int) ([]byte, error) {
	priv, ok := k.priv.(*rsa.PrivateKey)
	if !ok {
		return nil, errNotRSAKey
	}
	switch padding {
	case rsaPKCS1Padding:
		return pkcs1Sign(priv, data)
	case rsaNoPadding:
		return noPadding(&priv.PublicKey, data, priv)
	}
	return nil, errPaddingNotRSA
}

func rsaPublicDecrypt(k *keyData, data []byte, padding int) ([]byte, error) {
	pub, ok := k.pub.(*rsa.PublicKey)
	if !ok {
		return nil, errNotRSAKey
	}
	// EVP_PKEY_CTX_set_rsa_padding refuses the paddings before the provider's verify_recover runs.
	switch padding {
	case rsaPKCS1Padding, rsaNoPadding:
	case rsaX931Padding:
		return nil, errInvalidX931Digest
	default:
		return nil, errPaddingNotRSA
	}
	m, errs := rsaPublicRaw(pub, data)
	if errs == nil && padding == rsaPKCS1Padding {
		m, errs = pkcs1Type1(m)
	}
	if errs != nil {
		return nil, raisedError(append(errs, provRSALib))
	}
	return m, nil
}

// noPadding is RSA_NO_PADDING's raw RSA, of data the key's size.
func noPadding(pub *rsa.PublicKey, data []byte, priv *rsa.PrivateKey) ([]byte, error) {
	if len(data) != pub.Size() {
		return nil, errDataTooLarge
	}
	return rawRSA(pub, data, priv)
}
