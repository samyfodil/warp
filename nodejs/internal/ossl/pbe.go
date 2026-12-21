package ossl

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/asn1"
	"hash"
	"math"
	"math/big"

	"golang.org/x/crypto/scrypt"
)

var (
	integer   = prim(tagInteger)
	octet     = prim(tagOctetString)
	oid       = prim(tagOID)
	anyItem   = &Item{kind: kindAny}
	algorItem = seq(field(oid), optional(anyItem))
	// X509_SIG: an EncryptedPrivateKeyInfo, or a MAC's DigestInfo.
	sigItem         = seq(field(algorItem), field(octet))
	pbeParamItem    = seq(field(octet), field(integer))
	pbe2ParamItem   = seq(field(algorItem), field(algorItem))
	pbkdf2ParamItem = seq(field(anyItem), field(integer), optional(integer), optional(algorItem))
	scryptParamItem = seq(field(octet), field(integer), field(integer), field(integer), optional(integer))
)

func oidBytes(ids ...int) string {
	der, err := asn1.Marshal(asn1.ObjectIdentifier(ids))
	if err != nil {
		panic(err)
	}
	return string(der[2:])
}

func pkcs12PBE(n int) string { return oidBytes(1, 2, 840, 113549, 1, 12, 1, n) }
func pkcs5(n int) string     { return oidBytes(1, 2, 840, 113549, 1, 5, n) }
func hmacOID(n int) string   { return oidBytes(1, 2, 840, 113549, 2, n) }

var (
	oidPBES2  = pkcs5(13)
	oidPBKDF2 = pkcs5(12)
	oidScrypt = oidBytes(1, 3, 6, 1, 4, 1, 11591, 4, 11)
)

// prfs are PBKDF2's pseudorandom functions (EVP_PBE_TYPE_PRF) that OpenSSL's default provider has.
var prfs = map[string]func() hash.Hash{
	hmacOID(7):                          sha1.New,
	oidBytes(1, 3, 6, 1, 5, 5, 8, 1, 2): sha1.New,
	oidBytes(1, 3, 6, 1, 5, 5, 8, 1, 1): md5.New,
	hmacOID(6):                          md5.New,
	hmacOID(8):                          sha256.New224,
	hmacOID(9):                          sha256.New,
	hmacOID(10):                         sha512.New384,
	hmacOID(11):                         sha512.New,
	hmacOID(12):                         sha512.New512_224,
	hmacOID(13):                         sha512.New512_256,
}

// intValue is ASN1_INTEGER_get: an INTEGER's value, or -1 when it does not fit a long.
func intValue(v *Value) int64 {
	if v == nil {
		return 0
	}
	n := new(big.Int).SetBytes(v.Bytes)
	if len(v.Bytes) > 0 && v.Bytes[0]&0x80 != 0 {
		n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(8*len(v.Bytes))))
	}
	if !n.IsInt64() {
		return -1
	}
	return n.Int64()
}

// uintValue is ASN1_INTEGER_get_uint64.
func uintValue(v *Value) (uint64, bool) {
	if len(v.Bytes) > 0 && v.Bytes[0]&0x80 != 0 {
		return 0, false
	}
	n := new(big.Int).SetBytes(v.Bytes)
	return n.Uint64(), n.IsUint64()
}

// unpackSequence is ASN1_TYPE_unpack_sequence: the item an ANY that is a SEQUENCE holds.
func unpackSequence(v *Value, it *Item) (*Value, error) {
	if v == nil || v.Tag != tagSequence {
		return nil, &Error{}
	}
	p, err := Decode(v.DER, it)
	if err != nil {
		return nil, raise(err, LibASN1, "decode error")
	}
	return p, nil
}

// pbe is an algorithm EVP_PBE_CipherInit_ex knows by OID (EVP_PBE_TYPE_OUTER) with a cipher and a
// digest: PKCS#12's PBEs and PKCS#5's PBES1, by the cipher's NID. A nil md is MD2, which OpenSSL
// 3.0 is built without.
type pbe struct {
	cipher int
	md     func() hash.Hash
	pkcs12 bool
}

var pbes = map[string]pbe{
	pkcs12PBE(1): {5, sha1.New, true},
	pkcs12PBE(2): {97, sha1.New, true},
	pkcs12PBE(3): {44, sha1.New, true},
	pkcs12PBE(4): {43, sha1.New, true},
	pkcs12PBE(5): {37, sha1.New, true},
	pkcs12PBE(6): {98, sha1.New, true},
	pkcs5(1):     {31, nil, false},
	pkcs5(4):     {166, nil, false},
	pkcs5(3):     {31, md5.New, false},
	pkcs5(6):     {166, md5.New, false},
	pkcs5(10):    {31, sha1.New, false},
	pkcs5(11):    {166, sha1.New, false},
}

// Decrypt is PKCS12_pbe_crypt_ex decrypting data with the password-based encryption alg names (an
// AlgorithmIdentifier, decoded as algorItem), with OpenSSL's legacy provider loaded or not. A nil
// pass is no password, which PKCS#12's key derivation tells apart from an empty one.
func Decrypt(alg *Value, pass, data []byte, legacy bool) ([]byte, error) {
	var q Queue
	if out, ok := pbeCrypt(&CipherCtx{Q: &q, Legacy: legacy}, alg, pass, data, false); ok {
		return out, nil
	}
	if err := errorOf(q.Take()); err != nil {
		return nil, err
	}
	return nil, &Error{}
}

// pbeCrypt is PKCS12_pbe_crypt_ex: data encrypted (enc) or decrypted with x initialized by alg
// and pass.
func pbeCrypt(x *CipherCtx, alg *Value, pass, data []byte, enc bool) ([]byte, bool) {
	if !pbeInit(x, alg, pass, enc) {
		return nil, false
	}
	out := make([]byte, x.OutSize(len(data)))
	n, ok := x.Update(out, data)
	if !ok {
		x.Q.Raise(Raised{LibPKCS12, "EVP lib"})
		return nil, false
	}
	m, ok := x.Final(out[n:])
	if !ok {
		x.Q.Raise(Raised{LibPKCS12, "pkcs12 cipherfinal error"})
		return nil, false
	}
	return out[:n+m], true
}

// pbeInit is EVP_PBE_CipherInit_ex: x initialized to encrypt (enc) or decrypt with the cipher, key
// and IV alg derives from pass.
func pbeInit(x *CipherCtx, alg *Value, pass []byte, enc bool) bool {
	algo, param := string(alg.Fields[0].Bytes), alg.Fields[1]
	switch algo {
	case oidPBES2:
		return pbes2(x, param, pass, enc)
	case oidPBKDF2:
		// PBKDF2's keygen, as the algorithm itself, has no cipher to make a key for.
		x.Q.Raise(Raised{LibEVP, "no cipher set"})
		return false
	}
	p, ok := pbes[algo]
	if !ok {
		x.Q.Raise(Raised{LibEVP, "unknown pbe algorithm"})
		return false
	}
	if p.md == nil {
		// Fetching MD2 fails, and no built-in digest stands in.
		x.Q.Raise(Raised{LibEVP, "unsupported"}, Raised{LibEVP, "unknown digest"})
		return false
	}
	c := ciphers().byNID[p.cipher]
	if p.pkcs12 {
		return pkcs12KeyIV(x, c, param, pass, enc)
	}
	return pbes1(x, c, p.md, param, pass, enc)
}

// pkcs12KeyIV is PKCS12_PBE_keyivgen_ex: x initialized with c, and the key and IV PKCS#12's key
// derivation with SHA-1 makes of the password.
func pkcs12KeyIV(x *CipherCtx, c *Cipher, param *Value, pass []byte, enc bool) bool {
	p, err := unpackSequence(param, pbeParamItem)
	if err != nil {
		x.Q.raise(raise(err, LibPKCS12, "decode error"))
		return false
	}
	uni, ok := bmpPassword(pass)
	if !ok {
		x.Q.Raise(Raised{LibPKCS12, "malloc failure"}, Raised{LibPKCS12, "key gen error"})
		return false
	}
	salt, iter := p.Fields[0].Bytes, intValue(p.Fields[1])
	if iter < 0 {
		x.Q.Raise(Raised{LibPKCS12, "key gen error"})
		return false
	}
	key := pkcs12KDF(sha1.New, uni, salt, 1, int(iter), c.Key)
	var iv []byte
	if c.IV > 0 {
		iv = pkcs12KDF(sha1.New, uni, salt, 2, int(iter), c.IV)
	}
	return x.Init(c, enc, key, iv)
}

// pbes1 is PKCS5_PBE_keyivgen_ex: x initialized with c, and the key and IV PBKDF1 with md makes of
// the password. PBKDF1 is the legacy provider's only.
func pbes1(x *CipherCtx, c *Cipher, md func() hash.Hash, param *Value, pass []byte, enc bool) bool {
	if param == nil || param.Tag != tagSequence {
		x.Q.Raise(Raised{LibEVP, "decode error"})
		return false
	}
	p, err := unpackSequence(param, pbeParamItem)
	if err != nil {
		x.Q.raise(raise(err, LibEVP, "decode error"))
		return false
	}
	if !x.Legacy {
		x.Q.raise(errUnsupported)
		return false
	}
	// The KDF takes the count as an int, and refuses a negative one without an error.
	iter := int32(intValue(p.Fields[1]))
	if iter < 0 {
		return false
	}
	h := md()
	h.Write(pass)
	h.Write(p.Fields[0].Bytes)
	t := h.Sum(nil)
	for i := int32(1); i < iter; i++ {
		h.Reset()
		h.Write(t)
		t = h.Sum(t[:0])
	}
	return x.Init(c, enc, t[:c.Key], t[16-c.IV:16])
}

// pbes2 is PKCS5_v2_PBE_keyivgen_ex: x initialized with PBES2's cipher, the parameters its
// AlgorithmIdentifier gives it, and the key its KDF makes of the password.
func pbes2(x *CipherCtx, param *Value, pass []byte, encrypt bool) bool {
	p, err := unpackSequence(param, pbe2ParamItem)
	if err != nil {
		x.Q.raise(raise(err, LibEVP, "decode error"))
		return false
	}
	kdf, enc := p.Fields[0], p.Fields[1]
	kdfOID := string(kdf.Fields[0].Bytes)
	if kdfOID != oidPBKDF2 && kdfOID != oidScrypt {
		x.Q.Raise(Raised{LibEVP, "unsupported key derivation function"})
		return false
	}
	c := cipherByOID(string(enc.Fields[0].Bytes))
	if c == nil {
		// The fetch's error stays, under the cipher's.
		x.Q.Raise(Raised{LibEVP, "unsupported"}, Raised{LibEVP, "unsupported cipher"})
		return false
	}
	if !x.Init(c, encrypt, nil, nil) {
		return false
	}
	if !x.ASN1ToParam(enc.Fields[1]) {
		x.Q.Raise(Raised{LibEVP, "cipher parameter error"})
		return false
	}
	var key []byte
	if kdfOID == oidPBKDF2 {
		key, err = pbkdf2Key(kdf.Fields[1], pass, x.KeyLength())
	} else {
		key, err = scryptKey(kdf.Fields[1], pass, x.KeyLength())
	}
	if err != nil {
		x.Q.raise(err)
		return false
	}
	return x.Init(nil, encrypt, key, nil)
}

// pbkdf2Key is PKCS5_v2_PBKDF2_keyivgen_ex's key.
func pbkdf2Key(param *Value, pass []byte, keyLen int) ([]byte, error) {
	p, err := unpackSequence(param, pbkdf2ParamItem)
	if err != nil {
		return nil, raise(err, LibEVP, "decode error")
	}
	if p.Fields[2] != nil && intValue(p.Fields[2]) != int64(keyLen) {
		return nil, libError(LibEVP, "unsupported keylength")
	}
	prf := sha1.New
	if p.Fields[3] != nil {
		var ok bool
		if prf, ok = prfs[string(p.Fields[3].Fields[0].Bytes)]; !ok {
			return nil, libError(LibEVP, "unsupported prf")
		}
	}
	if p.Fields[0].Tag != tagOctetString {
		return nil, libError(LibEVP, "unsupported salt type")
	}
	// The KDF takes the count as an int, and a negative one fails to convert without an error.
	iter := int32(intValue(p.Fields[1]))
	switch {
	case iter < 0:
		return nil, &Error{}
	case iter == 0:
		return nil, libError(LibProv, "invalid iteration count")
	}
	key, err := pbkdf2.Key(prf, string(pass), p.Fields[0].Bytes, int(iter), keyLen)
	if err != nil {
		return nil, &Error{}
	}
	return key, nil
}

// scryptKey is PKCS5_v2_scrypt_keyivgen_ex's key, with EVP_PBE_scrypt's 32 MiB limit.
func scryptKey(param *Value, pass []byte, keyLen int) ([]byte, error) {
	p, err := unpackSequence(param, scryptParamItem)
	if err != nil {
		return nil, raise(err, LibEVP, "decode error")
	}
	if p.Fields[4] != nil {
		if l, ok := uintValue(p.Fields[4]); !ok || l != uint64(keyLen) {
			return nil, libError(LibEVP, "unsupported keylength")
		}
	}
	n, okN := uintValue(p.Fields[1])
	r, okR := uintValue(p.Fields[2])
	par, okP := uintValue(p.Fields[3])
	if !okN || !okR || !okP {
		return nil, libError(LibEVP, "illegal scrypt parameters")
	}
	if r > math.MaxUint32 || par > math.MaxUint32 {
		return nil, libError(LibEVP, "parameter too large")
	}
	if r == 0 || par == 0 || n < 2 || n&(n-1) != 0 {
		return nil, libError(LibEVP, "illegal scrypt parameters")
	}
	const prMax, maxMem = 1<<30 - 1, 32 << 20
	if par > prMax/r || (16*r <= 63 && n >= 1<<(16*r)) {
		return nil, libError(LibEVP, "memory limit exceeded")
	}
	blen := par * 128 * r
	if blen > math.MaxInt32 || n+2 > math.MaxUint64/128/r {
		return nil, libError(LibEVP, "memory limit exceeded")
	}
	if vlen := 128 * r * (n + 2); blen > math.MaxUint64-vlen || blen+vlen > maxMem {
		return nil, libError(LibEVP, "memory limit exceeded")
	}
	key, err := scrypt.Key(pass, p.Fields[0].Bytes, int(n), int(r), int(par), keyLen)
	if err != nil {
		return nil, &Error{}
	}
	return key, nil
}

// bmpPassword is OPENSSL_utf82uni: the password as PKCS#12's key derivation takes it, a BMPString
// with a trailing zero; a password not in UTF-8 has each byte a character (OPENSSL_asc2uni). A nil
// password is no password. It fails, as for want of memory, on a character past U+10FFFF.
func bmpPassword(pass []byte) ([]byte, bool) {
	if pass == nil {
		return nil, true
	}
	var out []byte
	for i := 0; i < len(pass); {
		r, n := utf8Char(pass[i:])
		if n < 0 {
			out = out[:0]
			for _, b := range pass {
				out = append(out, 0, b)
			}
			return append(out, 0, 0), true
		}
		if r > 0x10ffff {
			return nil, false
		}
		if r >= 0x10000 {
			r -= 0x10000
			hi, lo := 0xd800|r>>10, 0xdc00|r&0x3ff
			out = append(out, byte(hi>>8), byte(hi), byte(lo>>8), byte(lo))
		} else {
			out = append(out, byte(r>>8), byte(r))
		}
		i += n
	}
	return append(out, 0, 0), true
}

// utf8Char is UTF8_getc: the character at the start of p and its length, which is negative for
// what is not UTF-8.
func utf8Char(p []byte) (uint32, int) {
	cont := func(n int) bool {
		if len(p) < n {
			return false
		}
		for _, b := range p[1:n] {
			if b&0xc0 != 0x80 {
				return false
			}
		}
		return true
	}
	switch c := uint32(p[0]); {
	case c&0x80 == 0:
		return c, 1
	case c&0xe0 == 0xc0:
		if !cont(2) {
			return 0, -1
		}
		if v := (c&0x1f)<<6 | uint32(p[1]&0x3f); v >= 0x80 {
			return v, 2
		}
	case c&0xf0 == 0xe0:
		if !cont(3) {
			return 0, -1
		}
		v := (c&0xf)<<12 | uint32(p[1]&0x3f)<<6 | uint32(p[2]&0x3f)
		if v >= 0x800 && (v < 0xd800 || v > 0xdfff) {
			return v, 3
		}
	case c&0xf8 == 0xf0:
		if !cont(4) {
			return 0, -1
		}
		if v := (c&0x7)<<18 | uint32(p[1]&0x3f)<<12 | uint32(p[2]&0x3f)<<6 | uint32(p[3]&0x3f); v >= 0x10000 {
			return v, 4
		}
	}
	return 0, -1
}

// pkcs12KDF is PKCS#12's key derivation (RFC 7292, appendix B.2): n bytes for the purpose id (1 a
// key, 2 an IV, 3 a MAC key) from the BMPString password and the salt.
func pkcs12KDF(newHash func() hash.Hash, pass, salt []byte, id byte, iter, n int) []byte {
	h := newHash()
	u, v := h.Size(), h.BlockSize()
	d := bytes.Repeat([]byte{id}, v)
	fill := func(src []byte) []byte {
		if len(src) == 0 {
			return nil
		}
		out := make([]byte, v*((len(src)+v-1)/v))
		for i := range out {
			out[i] = src[i%len(src)]
		}
		return out
	}
	in := append(fill(salt), fill(pass)...)
	out := make([]byte, 0, n)
	b := make([]byte, v)
	for {
		h.Reset()
		h.Write(d)
		h.Write(in)
		a := h.Sum(nil)
		for j := 1; j < iter; j++ {
			h.Reset()
			h.Write(a)
			a = h.Sum(a[:0])
		}
		out = append(out, a[:min(n-len(out), u)]...)
		if len(out) == n {
			return out
		}
		for j := range b {
			b[j] = a[j%u]
		}
		for j := 0; j < len(in); j += v {
			c := uint16(1)
			for k := v - 1; k >= 0; k-- {
				c += uint16(in[j+k]) + uint16(b[k])
				in[j+k] = byte(c)
				c >>= 8
			}
		}
	}
}

// hmacSum is HMAC with newHash.
func hmacSum(newHash func() hash.Hash, key, data []byte) []byte {
	m := hmac.New(newHash, key)
	m.Write(data)
	return m.Sum(nil)
}
