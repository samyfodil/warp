package crypto

import (
	"bytes"
	"crypto/rsa"
	"hash"
	"math/big"

	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// RSA's public operation, its PKCS#1 v1.5 and PSS checks, as OpenSSL 3.0's
// rsa_ossl_public_decrypt, ossl_rsa_verify and RSA_verify_PKCS1_PSS_mgf1 have them: each failure
// with the errors it raises, first to last.

func rsaError(reason string) ossl.Raised { return ossl.Raised{Lib: ossl.LibRSA, Reason: reason} }

var (
	provRSALib    = ossl.Raised{Lib: ossl.LibProv, Reason: "RSA lib"}
	paddingFailed = rsaError("padding check failed")
)

// raisedError is the failure errs, first to last, as node reports a job's.
func raisedError(errs []ossl.Raised) osslRaised {
	e := make(osslRaised, len(errs))
	for i, r := range errs {
		e[i] = r.String()
	}
	return e
}

// rsaPublicRaw is rsa_ossl_public_decrypt's RSA of data, which may be shorter than the key: the
// result, the key's size.
func rsaPublicRaw(p *rsa.PublicKey, data []byte) ([]byte, []ossl.Raised) {
	switch {
	case p.N.BitLen() > 16384:
		return nil, []ossl.Raised{rsaError("modulus too large")}
	case p.N.Cmp(big.NewInt(int64(p.E))) <= 0:
		return nil, []ossl.Raised{rsaError("bad e value")}
	case len(data) > p.Size():
		return nil, []ossl.Raised{rsaError("data greater than mod len")}
	case new(big.Int).SetBytes(data).Cmp(p.N) >= 0:
		return nil, []ossl.Raised{rsaError("data too large for modulus")}
	}
	m, err := rawRSA(p, data, nil)
	if err != nil {
		return nil, []ossl.Raised{rsaError("data too large for modulus")}
	}
	return m, nil
}

// pkcs1Type1 is RSA_padding_check_PKCS1_type_1 of em, a block the key's size, and the failure
// rsa_ossl_public_decrypt raises after it: the data the block holds.
func pkcs1Type1(em []byte) ([]byte, []ossl.Raised) {
	fail := func(reason string) ([]byte, []ossl.Raised) {
		return nil, []ossl.Raised{rsaError(reason), paddingFailed}
	}
	if len(em) < 11 {
		return nil, []ossl.Raised{paddingFailed}
	}
	if em[0] != 0 {
		return fail("invalid padding")
	}
	if em[1] != 1 {
		return fail("block type is not 01")
	}
	ps := em[2:]
	i := 0
	for ; i < len(ps) && ps[i] == 0xff; i++ {
	}
	switch {
	case i == len(ps):
		return fail("null before block missing")
	case ps[i] != 0:
		return fail("bad fixed header decrypt")
	case i < 8:
		return fail("bad pad byte count")
	}
	return ps[i+1:], nil
}

// mdc2DigestInfo is encode_pkcs1's DigestInfo for MDC-2, which ossl_rsa_verify takes besides the
// OCTET STRING RSA_sign_ASN1_OCTET_STRING signs.
var mdc2DigestInfo = []byte{0x30, 0x1c, 0x30, 0x08, 0x06, 0x04, 0x55, 0x08, 0x03, 0x65, 0x05, 0x00, 0x04, 0x10}

// pkcs1Verify is ossl_rsa_verify: whether sig is a PKCS#1 v1.5 signature of m, a digest by d.
func pkcs1Verify(p *rsa.PublicKey, d *digest, m, sig []byte) []ossl.Raised {
	if len(sig) != p.Size() {
		return []ossl.Raised{rsaError("wrong signature length")}
	}
	em, errs := rsaPublicRaw(p, sig)
	if errs == nil {
		em, errs = pkcs1Type1(em)
	}
	if errs != nil {
		return errs
	}
	want := append(d.rsa[:len(d.rsa):len(d.rsa)], m...)
	if d.name == "mdc2" && !(len(em) == 2+16 && em[0] == 0x04 && em[1] == 0x10) {
		want = append(mdc2DigestInfo[:len(mdc2DigestInfo):len(mdc2DigestInfo)], m...)
	}
	if !bytes.Equal(em, want) {
		return []ossl.Raised{rsaError("bad signature")}
	}
	return nil
}

// pssVerify is RSA_verify_PKCS1_PSS_mgf1 of the RSA of sig: whether it is a PSS signature of
// mHash, a digest by h, its mask made with mgf1, whose salt is sLen long: pssSaltLenDigest the
// digest's length, pssSaltLenAuto any, pssSaltLenMax the longest.
func pssVerify(p *rsa.PublicKey, h, mgf1 func() hash.Hash, mHash, sig []byte, sLen int) []ossl.Raised {
	em, errs := rsaPublicRaw(p, sig)
	if errs != nil {
		return errs
	}
	hLen := h().Size()
	if sLen == pssSaltLenDigest {
		sLen = hLen
	} else if sLen < pssSaltLenMax {
		return []ossl.Raised{rsaError("salt length check failed")}
	}
	msBits := (p.N.BitLen() - 1) & 7
	if int(em[0])&(0xff<<msBits) != 0 {
		return []ossl.Raised{rsaError("first octet invalid")}
	}
	if msBits == 0 {
		em = em[1:]
	}
	emLen := len(em)
	if emLen < hLen+2 {
		return []ossl.Raised{rsaError("data too large")}
	}
	if sLen == pssSaltLenMax {
		sLen = emLen - hLen - 2
	} else if sLen > emLen-hLen-2 {
		return []ossl.Raised{rsaError("data too large")}
	}
	if em[emLen-1] != 0xbc {
		return []ossl.Raised{rsaError("last octet invalid")}
	}
	dbLen := emLen - hLen - 1
	db, H := bytes.Clone(em[:dbLen]), em[dbLen:emLen-1]
	mgf1XOR(db, mgf1, H)
	if msBits != 0 {
		db[0] &= 0xff >> (8 - msBits)
	}
	i := 0
	for db[i] == 0 && i < dbLen-1 {
		i++
	}
	if db[i] != 1 {
		return []ossl.Raised{rsaError("salt length recovery failed")}
	}
	salt := db[i+1:]
	if sLen != pssSaltLenAuto && len(salt) != sLen {
		return []ossl.Raised{rsaError("salt length check failed")}
	}
	d := h()
	d.Write(make([]byte, 8))
	d.Write(mHash[:hLen])
	d.Write(salt)
	if !bytes.Equal(d.Sum(nil), H) {
		return []ossl.Raised{rsaError("bad signature")}
	}
	return nil
}
