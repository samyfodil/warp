package crypto

import (
	"bytes"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/binary"
	"hash"
	"io"
	"math/big"

	"filippo.io/bigmod"
)

// rawRSA is RSA without padding: data^e mod n with a public key; data^d mod n with a private one,
// in constant time by the CRT and checked by encrypting it back. data may be shorter than the key,
// as OpenSSL reads it as a number; the result is the key's size.
func rawRSA(pub *rsa.PublicKey, data []byte, priv *rsa.PrivateKey) ([]byte, error) {
	if len(data) > pub.Size() {
		return nil, errDataTooLarge
	}
	N, err := bigmod.NewModulus(pub.N.Bytes())
	if err != nil {
		return nil, errDataTooLarge
	}
	c, err := bigmod.NewNat().SetBytes(data, N)
	if err != nil {
		return nil, errDataTooLarge
	}
	if priv == nil {
		return bigmod.NewNat().ExpShortVarTime(c, uint(pub.E), N).Bytes(N), nil
	}
	var m *bigmod.Nat
	if pre := priv.Precomputed; len(priv.Primes) == 2 && pre.Dp != nil {
		P, err := bigmod.NewModulus(priv.Primes[0].Bytes())
		if err != nil {
			return nil, err
		}
		Q, err := bigmod.NewModulus(priv.Primes[1].Bytes())
		if err != nil {
			return nil, err
		}
		qInv, err := bigmod.NewNat().SetBytes(pre.Qinv.Bytes(), P)
		if err != nil {
			return nil, err
		}
		t0 := bigmod.NewNat()
		m = bigmod.NewNat().Exp(t0.Mod(c, P), pre.Dp.Bytes(), P)
		m2 := bigmod.NewNat().Exp(t0.Mod(c, Q), pre.Dq.Bytes(), Q)
		m.Sub(t0.Mod(m2, P), P)
		m.Mul(qInv, P)
		m.ExpandFor(N).Mul(t0.Mod(Q.Nat(), N), N)
		m.Add(m2.ExpandFor(N), N)
	} else {
		m = bigmod.NewNat().Exp(c, priv.D.Bytes(), N)
	}
	if bigmod.NewNat().ExpShortVarTime(m, uint(pub.E), N).Equal(c) != 1 {
		return nil, rsa.ErrDecryption
	}
	return m.Bytes(N), nil
}

// x931HashID is the hash identifier X9.31 puts after the digest.
var x931HashID = map[string]byte{"sha1": 0x33, "sha256": 0x34, "sha384": 0x36, "sha512": 0x35}

// x931Encode is RSA_padding_add_X931 of sum, with d's id, for a key of k bytes.
func x931Encode(d *digest, sum []byte, k int) ([]byte, error) {
	if k < len(sum)+1 {
		return nil, errKeySizeTooSmall
	}
	j := k - len(sum) - 3 // the padding, less its first and last bytes
	if j < 0 {
		return nil, errDataTooLarge
	}
	em := make([]byte, 0, k)
	if j == 0 {
		em = append(em, 0x6a)
	} else {
		em = append(em, 0x6b)
		em = append(em, bytes.Repeat([]byte{0xbb}, j-1)...)
		em = append(em, 0xba)
	}
	em = append(em, sum...)
	return append(em, x931HashID[d.name], 0xcc), nil
}

// x931Sign is an X9.31 signature: the smaller of s and n - s.
func x931Sign(p *rsa.PrivateKey, em []byte) ([]byte, error) {
	s, err := rawRSA(&p.PublicKey, em, p)
	if err != nil {
		return nil, err
	}
	v := new(big.Int).SetBytes(s)
	if alt := new(big.Int).Sub(p.N, v); v.Cmp(alt) > 0 {
		v = alt
	}
	return padded(v, p.Size()), nil
}

// x931Verify is whether sig is an X9.31 signature of want, a representative whose low nibble is
// not 0xc being n - s.
func x931Verify(p *rsa.PublicKey, want, sig []byte) bool {
	m, err := rawRSA(p, sig, nil)
	if err != nil {
		return false
	}
	if m[len(m)-1]&0xf != 0xc {
		m = padded(new(big.Int).Sub(p.N, new(big.Int).SetBytes(m)), p.Size())
	}
	return subtle.ConstantTimeCompare(m, want) == 1
}

// pssEM is the length of a PSS encoding for a key of bits bits and its first byte's unused bits.
func pssEM(bits int) (emLen int, mask byte) {
	emBits := bits - 1
	return (emBits + 7) / 8, 0xff >> (8*((emBits+7)/8) - emBits)
}

// pssSign is a PSS signature of mHash, a digest by h, its mask made with mgf1, with
// RSA_padding_add_PKCS1_PSS_mgf1's salt lengths: pssSaltLenDigest the digest's, pssSaltLenMaxSign or
// pssSaltLenMax the longest.
func pssSign(rnd io.Reader, p *rsa.PrivateKey, h, mgf1 func() hash.Hash, mHash []byte, sLen int) ([]byte, error) {
	hLen := len(mHash)
	emLen, mask := pssEM(p.N.BitLen())
	switch {
	case sLen == pssSaltLenDigest:
		sLen = hLen
	case sLen == pssSaltLenMaxSign:
		sLen = pssSaltLenMax
	case sLen < pssSaltLenMax:
		return nil, errInvalidSaltLength
	}
	if emLen < hLen+2 {
		return nil, errDataTooLarge
	}
	if sLen == pssSaltLenMax {
		sLen = emLen - hLen - 2
	} else if sLen > emLen-hLen-2 {
		return nil, errDataTooLarge
	}
	salt := make([]byte, sLen)
	if _, err := io.ReadFull(rnd, salt); err != nil {
		return nil, err
	}
	em := make([]byte, emLen)
	db, H := em[:emLen-hLen-1], em[emLen-hLen-1:emLen-1]
	d := h()
	d.Write(make([]byte, 8))
	d.Write(mHash)
	d.Write(salt)
	d.Sum(H[:0])
	mgf1XOR(db, mgf1, H)
	db[emLen-sLen-hLen-2] ^= 1
	subtle.XORBytes(db[emLen-sLen-hLen-1:], db[emLen-sLen-hLen-1:], salt)
	db[0] &= mask
	em[emLen-1] = 0xbc
	return rawRSA(&p.PublicKey, em, p)
}

// pssVerify is RSA_verify_PKCS1_PSS_mgf1: whether sig is a PSS signature of mHash, a digest by h,
// its mask made with mgf1, whose salt is sLen long: pssSaltLenDigest the digest's length,
// pssSaltLenAuto any, pssSaltLenMax the longest.
func pssVerify(p *rsa.PublicKey, h, mgf1 func() hash.Hash, mHash, sig []byte, sLen int) bool {
	m, err := rawRSA(p, sig, nil)
	if err != nil {
		return false
	}
	hLen := len(mHash)
	emLen, mask := pssEM(p.N.BitLen())
	if sLen == pssSaltLenDigest {
		sLen = hLen
	}
	em := m[len(m)-emLen:]
	if len(m) > emLen && m[0] != 0 || em[0]&^mask != 0 || emLen < hLen+2 {
		return false
	}
	if sLen == pssSaltLenMax {
		sLen = emLen - hLen - 2
	} else if sLen > emLen-hLen-2 {
		return false
	}
	if em[emLen-1] != 0xbc {
		return false
	}
	db, H := bytes.Clone(em[:emLen-hLen-1]), em[emLen-hLen-1:emLen-1]
	mgf1XOR(db, mgf1, H)
	db[0] &= mask
	i := 0
	for i < len(db)-1 && db[i] == 0 {
		i++
	}
	if db[i] != 1 {
		return false
	}
	salt := db[i+1:]
	if sLen != pssSaltLenAuto && len(salt) != sLen {
		return false
	}
	d := h()
	d.Write(make([]byte, 8))
	d.Write(mHash)
	d.Write(salt)
	return subtle.ConstantTimeCompare(d.Sum(nil), H) == 1
}

// mgf1XOR xors out with MGF1 of seed by h.
func mgf1XOR(out []byte, h func() hash.Hash, seed []byte) {
	var counter [4]byte
	d := h()
	for done := 0; done < len(out); {
		d.Reset()
		d.Write(seed)
		d.Write(counter[:])
		done += subtle.XORBytes(out[done:], out[done:], d.Sum(nil))
		binary.BigEndian.PutUint32(counter[:], binary.BigEndian.Uint32(counter[:])+1)
	}
}
