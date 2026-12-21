package ossl

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"math"
	"math/big"

	"github.com/cloudflare/circl/sign/ed448"
)

// X448PublicKey and X448PrivateKey are X448 keys, which Go's crypto has no type for: the public
// key's 56 bytes, and the private key's.
type (
	X448PublicKey  []byte
	X448PrivateKey []byte
)

const (
	tagUTCTime         = 23
	tagGeneralizedTime = 24
)

var (
	bitString = prim(tagBitString)
	// spkiItem is X509_PUBKEY, a SubjectPublicKeyInfo.
	spkiItem         = seq(field(algorItem), field(bitString))
	rsaPublicKeyItem = seq(field(bignum), field(bignum))

	// certItem is a certificate as OpenSSL 3.0's templates (X509, X509_CINF) describe it. A name's
	// entries are decoded, not canonicalized as x509_name_ex_d2i goes on to do.
	nameItem      = itemTemplate(field(seqOf(setOf(seq(field(oid), field(mstring(bPrintable)))))))
	timeItem      = mstring(bTime)
	extensionItem = seq(field(oid), optional(prim(tagBoolean)), field(octet))
	cinfItem      = seq(optExplicit(0, integer), field(integer), field(algorItem), field(nameItem),
		field(seq(field(timeItem), field(timeItem))), field(nameItem), field(spkiItem),
		optImplicit(1, bitString), optImplicit(2, bitString), optExplicit(3, seqOf(extensionItem)))
	certItem = seq(field(cinfItem), field(algorItem), field(bitString))
)

// errDecode is what X509_PUBKEY_get0 raises for a SubjectPublicKeyInfo whose key OpenSSL could not
// decode when it read it.
var errDecode = libError(LibEVP, "decode error")

// ReadPublicKey is ncrypto's TryParsePublicKeyPEM: the key of data's first PUBLIC KEY block, else of
// its first RSA PUBLIC KEY block, else of its first certificate. When none holds a key, the error is
// what decoding the blocks found raised; node goes on to read a private key.
func ReadPublicKey(data []byte) (crypto.PublicKey, error) {
	var err error = &Error{}
	for _, c := range []struct {
		name  string
		parse func([]byte) (crypto.PublicKey, error)
	}{
		{"PUBLIC KEY", PUBKEY},
		{"RSA PUBLIC KEY", rsaPublicKey},
		{"CERTIFICATE", certificateKey},
	} {
		// PEM_bytes_read_bio runs under MarkPopErrorOnReturn.
		b, perr := NewPEMReader(data).readBytes(func(name string) bool { return checkPEM(name, c.name) }, nil, errNoPrompt)
		if perr != nil {
			continue
		}
		k, kerr := c.parse(b.Data)
		if kerr == nil {
			return k, nil
		}
		err = appendErrors(err, kerr)
	}
	return nil, err
}

// checkPEM is check_pem for the names ReadPublicKey reads: a block named name, or an old style
// certificate's.
func checkPEM(nm, name string) bool {
	return nm == name || name == "CERTIFICATE" && nm == "X509 CERTIFICATE"
}

// ParsePublicKey is ncrypto's TryParsePublicKey for DER of type typ: d2i_PublicKey of an RSA key
// for pkcs1, d2i_PUBKEY for spki.
func ParsePublicKey(der []byte, typ string) (crypto.PublicKey, error) {
	switch typ {
	case "pkcs1":
		return rsaPublicKey(der)
	case "spki":
		return PUBKEY(der)
	}
	return nil, &Error{}
}

// rsaPublicKey is d2i_PublicKey(EVP_PKEY_RSA): d2i_RSAPublicKey.
func rsaPublicKey(der []byte) (crypto.PublicKey, error) {
	v, err := Decode(der, rsaPublicKeyItem)
	if err != nil {
		return nil, raise(err, LibASN1, "ASN1 lib")
	}
	return rsaPublic(v)
}

func rsaPublic(v *Value) (crypto.PublicKey, error) {
	e := new(big.Int).SetBytes(v.Fields[1].Bytes)
	if !e.IsInt64() || e.Int64() > math.MaxInt {
		return nil, errNoGoKey
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(v.Fields[0].Bytes), E: int(e.Int64())}, nil
}

// PUBKEY is d2i_PUBKEY: the key of the SubjectPublicKeyInfo at the start of der.
func PUBKEY(der []byte) (crypto.PublicKey, error) {
	v, err := Decode(der, spkiItem)
	if err != nil {
		return nil, err
	}
	return spkiKey(v)
}

// spkiKey is X509_PUBKEY_get of a decoded SubjectPublicKeyInfo: its key as the decoders read it,
// which fails as one decode error whatever went wrong.
func spkiKey(v *Value) (crypto.PublicKey, error) {
	alg, pub := v.Fields[0], bitStringBytes(v.Fields[1].Bytes)
	param := alg.Fields[1]
	switch algo := string(alg.Fields[0].Bytes); algo {
	case oidRSA:
		rv, err := Decode(pub, rsaPublicKeyItem)
		if err != nil {
			return nil, errDecode
		}
		return rsaPublic(rv)
	case oidEC:
		if param == nil {
			return nil, errDecode
		}
		if param.Tag == tagSequence {
			return nil, errNoGoKey
		}
		curve, ok := curves[string(param.Bytes)]
		if param.Tag != tagOID || !ok {
			return nil, errDecode
		}
		x, y, err := ecPoint(curve, pub)
		switch {
		case err != nil:
			return nil, errDecode
		case x == nil:
			return nil, errNoGoKey
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
	case oidEd25519, oidX25519, oidEd448, oidX448:
		// ossl_ecx_key_op: the algorithm without parameters, the key of its length.
		if param != nil || len(pub) != ecxKeyLen[algo] {
			return nil, errDecode
		}
		switch algo {
		case oidEd25519:
			return ed25519.PublicKey(pub), nil
		case oidX25519:
			k, err := ecdh.X25519().NewPublicKey(pub)
			if err != nil {
				return nil, errDecode
			}
			return k, nil
		case oidEd448:
			return ed448.PublicKey(pub), nil
		}
		return X448PublicKey(pub), nil
	case oidRSAPSS, oidDSA, oidDH, oidDHX:
		return typedPublicKey(algo, param, pub)
	}
	return nil, errDecode
}

// ecxKeyLen is each ECX algorithm's key length.
var ecxKeyLen = map[string]int{oidEd25519: 32, oidX25519: 32, oidEd448: 57, oidX448: 56}

// certificateKey is d2i_X509 and X509_get_pubkey: the key of the certificate at the start of der.
func certificateKey(der []byte) (crypto.PublicKey, error) {
	v, err := Decode(der, certItem)
	if err != nil {
		return nil, err
	}
	return spkiKey(v.Fields[0].Fields[6])
}
