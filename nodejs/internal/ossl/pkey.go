package ossl

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"math"
	"math/big"
	"strings"

	"github.com/cloudflare/circl/sign/ed448"
)

// The private key structures as OpenSSL 3.0's templates describe them. An EC key's explicit curve
// parameters (ECPARAMETERS) are kept encoded.
var (
	int32Item         = &Item{kind: kindInt32}
	rsaPrimeItem      = seq(field(bignum), field(bignum), field(bignum))
	rsaPrivateKeyItem = seq(field(int32Item), field(bignum), field(bignum), field(bignum), field(bignum),
		field(bignum), field(bignum), field(bignum), field(bignum), optional(seqOf(rsaPrimeItem)))
	ecParametersItem  = choice(field(oid), field(prim(tagSequence)), field(prim(tagNull)))
	ecPrivateKeyItem  = seq(field(int32Item), field(octet), optExplicit(0, ecParametersItem), optExplicit(1, prim(tagBitString)))
	dsaPrivateKeyItem = seq(field(int32Item), field(bignum), field(bignum), field(bignum), field(bignum), field(bignum))
)

var (
	oidRSA     = oidBytes(1, 2, 840, 113549, 1, 1, 1)
	oidRSAPSS  = oidBytes(1, 2, 840, 113549, 1, 1, 10)
	oidEC      = oidBytes(1, 2, 840, 10045, 2, 1)
	oidX25519  = oidBytes(1, 3, 101, 110)
	oidX448    = oidBytes(1, 3, 101, 111)
	oidEd25519 = oidBytes(1, 3, 101, 112)
	oidEd448   = oidBytes(1, 3, 101, 113)
	oidDSA     = oidBytes(1, 2, 840, 10040, 4, 1)
	oidDH      = oidBytes(1, 2, 840, 113549, 1, 3, 1)
	oidDHX     = oidBytes(1, 2, 840, 10046, 2, 1)
	// oidSM2Curve is the SM2 curve, whose keys are EC keys under their own decoders.
	oidSM2Curve = oidBytes(1, 2, 156, 10197, 1, 301)
)

// curves are the named curves Go has. A key on another curve OpenSSL has (secp256k1, the Brainpool
// curves, ...) fails here as on one it does not know.
var curves = map[string]elliptic.Curve{
	oidBytes(1, 3, 132, 0, 33):          elliptic.P224(),
	oidBytes(1, 2, 840, 10045, 3, 1, 7): elliptic.P256(),
	oidBytes(1, 3, 132, 0, 34):          elliptic.P384(),
	oidBytes(1, 3, 132, 0, 35):          elliptic.P521(),
}

var (
	// errNoDecoder is what OSSL_DECODER_from_bio raises when none of its decoders read anything.
	errNoDecoder = &Error{Lib: LibDecoder, Reason: "unsupported"}
	// errCancelled is what OpenSSL raises when node's PasswordCallback fails, as it does for a
	// passphrase longer than the PEM_BUFSIZE bytes it is given room for.
	errCancelled = &Error{Lib: LibCrypto, Reason: "interrupted or cancelled"}
	// errCancelledTwice is errCancelled through the decoders, whose passphrase callback wraps the
	// one pem_read_bio_key wraps node's in, each raising it.
	errCancelledTwice = raise(errCancelled, LibCrypto, "interrupted or cancelled")
	// errNoGoKey is a key OpenSSL reads that Go has no type for: an EC key with explicit curve
	// parameters or the point at infinity for its public key, an RSA key whose exponent does not
	// fit an int. It raises nothing, so the failure is the decoders' "unsupported" alone.
	errNoGoKey = &Error{}
)

// password is what node's PasswordCallback gives for pass, nil when it fails: when node has no
// passphrase (pass nil), or one longer than the PEM_BUFSIZE bytes it is given room for.
func password(pass []byte) []byte {
	if pass == nil || len(pass) > 1024 {
		return nil
	}
	return pass
}

// isLegacyName is check_pem's test for PEM_STRING_EVP_PKEY: PKCS#8, or the name of a key type that
// has its own structure (old_priv_decode), whose case does not matter.
func isLegacyName(name string) bool {
	if name == "PRIVATE KEY" || name == "ENCRYPTED PRIVATE KEY" {
		return true
	}
	typ, ok := strings.CutSuffix(name, " PRIVATE KEY")
	switch strings.ToUpper(typ) {
	case "RSA", "EC", "DSA":
		return ok
	}
	return false
}

// typeKey is d2i_RSAPrivateKey, d2i_ECPrivateKey or d2i_DSAPrivateKey.
func typeKey(typ string, der []byte) (crypto.PrivateKey, error) {
	switch typ {
	case "RSA":
		return rsaKey(der)
	case "EC":
		return ecKey(der, nil)
	}
	k, err := dsaTypeKey(der)
	if err != nil {
		return nil, raise(err, LibDSA, "DSA lib")
	}
	return k, nil
}

// infoKey is evp_pkcs82pkey_legacy: the key a PrivateKeyInfo holds.
func infoKey(info *Value) (crypto.PrivateKey, error) {
	alg, key := info.Fields[1], info.Fields[2].Bytes
	switch algo := string(alg.Fields[0].Bytes); algo {
	case oidRSA:
		k, err := rsaKey(key)
		if err != nil && err != errNoGoKey {
			return nil, raise(raise(err, LibRSA, "RSA lib"), LibEVP, "private key decode error")
		}
		return k, err
	case oidEC:
		return ecInfoKey(alg.Fields[1], key)
	case oidEd25519, oidX25519, oidEd448, oidX448:
		// ossl_ecx_key_from_pkcs8: an OCTET STRING of the algorithm's key length, the algorithm
		// without parameters.
		var err error = &Error{}
		var seed []byte
		if oct, derr := Decode(key, octet); derr != nil {
			err = derr
		} else {
			seed = oct.Bytes
		}
		if alg.Fields[1] != nil || len(seed) != ecxKeyLen[algo] {
			return nil, raise(err, LibEC, "invalid encoding")
		}
		switch algo {
		case oidEd25519:
			return ed25519.NewKeyFromSeed(seed), nil
		case oidEd448:
			return ed448.NewKeyFromSeed(seed), nil
		case oidX448:
			return X448PrivateKey(seed), nil
		}
		k, err := ecdh.X25519().NewPrivateKey(seed)
		if err != nil {
			return nil, errNoGoKey
		}
		return k, nil
	case oidRSAPSS, oidDSA, oidDH, oidDHX:
		return typedInfoKey(algo, alg, key)
	}
	return nil, raise(libError(LibEVP, "unsupported algorithm"), LibEVP, "unsupported private key algorithm")
}

// rsaKey is d2i_RSAPrivateKey, which checks nothing of the numbers but their encoding.
func rsaKey(der []byte) (crypto.PrivateKey, error) {
	v, err := Decode(der, rsaPrivateKeyItem)
	if err != nil {
		return nil, err
	}
	num := func(v *Value) *big.Int { return new(big.Int).SetBytes(v.Bytes) }
	e := num(v.Fields[2])
	if !e.IsInt64() || e.Int64() > math.MaxInt {
		return nil, errNoGoKey
	}
	k := &rsa.PrivateKey{
		PublicKey: rsa.PublicKey{N: num(v.Fields[1]), E: int(e.Int64())},
		D:         num(v.Fields[3]),
		Primes:    []*big.Int{num(v.Fields[4]), num(v.Fields[5])},
	}
	if extra := v.Fields[9]; extra != nil {
		for _, p := range extra.Items {
			k.Primes = append(k.Primes, num(p.Fields[0]))
		}
	}
	k.Precompute()
	return k, nil
}

// ecInfoKey is ossl_ec_key_from_pkcs8: the EC key of a PrivateKeyInfo, on the curve its algorithm's
// parameter names.
func ecInfoKey(param *Value, key []byte) (crypto.PrivateKey, error) {
	var curve elliptic.Curve
	switch {
	case param != nil && param.Tag == tagOID:
		c, ok := curves[string(param.Bytes)]
		if !ok {
			return nil, libError(LibEC, "unknown group")
		}
		curve = c
	case param != nil && param.Tag == tagSequence:
		return nil, errNoGoKey
	default:
		return nil, libError(LibEC, "decode error")
	}
	k, err := ecKey(key, curve)
	if err != nil && err != errNoGoKey {
		return nil, raise(err, LibEC, "decode error")
	}
	return k, err
}

// ecKey is d2i_ECPrivateKey: the key on the curve its parameters name, or else on curve. It takes
// the private number as it is and the public key from its encoding, or makes it.
func ecKey(der []byte, curve elliptic.Curve) (crypto.PrivateKey, error) {
	v, err := Decode(der, ecPrivateKeyItem)
	if err != nil {
		return nil, err
	}
	if p := v.Fields[2]; p != nil {
		switch p.Choice {
		case 0:
			c, ok := curves[string(p.Fields[0].Bytes)]
			if !ok {
				err := raise(libError(LibEC, "unknown group"), LibEC, "ec group new by name failure")
				return nil, raise(err, LibEC, "EC lib")
			}
			curve = c
		case 1:
			return nil, errNoGoKey
		default:
			curve = nil
		}
	}
	if curve == nil {
		return nil, libError(LibEC, "EC lib")
	}
	d := new(big.Int).SetBytes(v.Fields[1].Bytes)
	k := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: curve}, D: d}
	if pub := v.Fields[3]; pub != nil {
		x, y, err := ecPoint(curve, bitStringBytes(pub.Bytes))
		if err != nil {
			return nil, raise(err, LibEC, "EC lib")
		}
		if x == nil {
			return nil, errNoGoKey
		}
		k.X, k.Y = x, y
	} else {
		k.X, k.Y = curve.ScalarBaseMult(d.Bytes())
	}
	return k, nil
}

// bitStringBytes is c2i_ASN1_BIT_STRING's bytes of a BIT STRING's content: its unused bits cleared.
func bitStringBytes(c []byte) []byte {
	b := append([]byte(nil), c[1:]...)
	if len(b) > 0 {
		b[len(b)-1] &= 0xff << c[0]
	}
	return b
}

// ecPoint is EC_POINT_oct2point: the point b encodes on curve, nil for the point at infinity.
func ecPoint(curve elliptic.Curve, b []byte) (x, y *big.Int, err error) {
	invalid := libError(LibEC, "invalid encoding")
	if len(b) == 0 {
		return nil, nil, libError(LibEC, "buffer too small")
	}
	form, yBit := b[0]&^1, b[0]&1
	if form != 0 && form != 2 && form != 4 && form != 6 || (form == 0 || form == 4) && yBit != 0 {
		return nil, nil, invalid
	}
	if form == 0 {
		if len(b) != 1 {
			return nil, nil, invalid
		}
		return nil, nil, nil
	}
	params := curve.Params()
	size := (params.BitSize + 7) / 8
	want := 1 + 2*size
	if form == 2 {
		want = 1 + size
	}
	if len(b) != want {
		return nil, nil, invalid
	}
	x = new(big.Int).SetBytes(b[1 : 1+size])
	if x.Cmp(params.P) >= 0 {
		return nil, nil, invalid
	}
	if form == 2 {
		if x, y = elliptic.UnmarshalCompressed(curve, b); x == nil {
			return nil, nil, libError(LibEC, "invalid compressed point")
		}
		return x, y, nil
	}
	y = new(big.Int).SetBytes(b[1+size:])
	if y.Cmp(params.P) >= 0 || form == 6 && y.Bit(0) != uint(yBit) {
		return nil, nil, invalid
	}
	if !curve.IsOnCurve(x, y) {
		return nil, nil, libError(LibEC, "point is not on curve")
	}
	return x, y, nil
}
