package ossl

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rsa"
	"math"
	"math/big"
	"strings"

	"github.com/cloudflare/circl/sign/ed448"
)

// The private key structures as OpenSSL 3.0's templates describe them.
var (
	int32Item         = &Item{kind: kindInt32}
	rsaPrimeItem      = seq(field(bignum), field(bignum), field(bignum))
	rsaPrivateKeyItem = seq(field(int32Item), field(bignum), field(bignum), field(bignum), field(bignum),
		field(bignum), field(bignum), field(bignum), field(bignum), optional(seqOf(rsaPrimeItem)))
	ecPrivateKeyItem  = seq(field(int32Item), field(octet), optExplicit(0, ecpkParametersItem), optExplicit(1, prim(tagBitString)))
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

var (
	// errNoDecoder is what OSSL_DECODER_from_bio raises when none of its decoders read anything.
	errNoDecoder = &Error{Lib: LibDecoder, Reason: "unsupported"}
	// errCancelled is what OpenSSL raises when node's PasswordCallback fails, as it does for a
	// passphrase longer than the PEM_BUFSIZE bytes it is given room for.
	errCancelled = &Error{Lib: LibCrypto, Reason: "interrupted or cancelled"}
	// errCancelledTwice is errCancelled through the decoders, whose passphrase callback wraps the
	// one pem_read_bio_key wraps node's in, each raising it.
	errCancelledTwice = raise(errCancelled, LibCrypto, "interrupted or cancelled")
	// errNoGoKey is a key OpenSSL reads that Go has no type for: an RSA key whose exponent does
	// not fit an int, an X25519 key Go refuses. It raises nothing, so the failure is the decoders'
	// "unsupported" alone.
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
		return asPrivateKey(ecKey(der, nil))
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
		return asPrivateKey(ecInfoKey(alg.Fields[1], key))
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

// asPrivateKey is an EC key as a crypto.PrivateKey, nil (not a nil *ECPrivateKey) on failure.
func asPrivateKey(k *ECPrivateKey, err error) (crypto.PrivateKey, error) {
	if err != nil {
		return nil, err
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
