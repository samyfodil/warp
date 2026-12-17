package ossl

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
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

type cbcCipher struct {
	keyLen, ivLen int
	newBlock      func([]byte) (cipher.Block, error)
}

var (
	desEDE3 = cbcCipher{24, 8, des.NewTripleDESCipher}
	// desEDE is two-key triple DES, its first key last again.
	desEDE = cbcCipher{16, 8, func(k []byte) (cipher.Block, error) {
		return des.NewTripleDESCipher(append(append([]byte(nil), k...), k[:8]...))
	}}
)

// pbes2Ciphers are PBES2's ciphers by OID. OpenSSL's default provider also has Camellia, ARIA, SM4
// and AES's other modes, which Go does not; a PFX or key encrypted with one fails here with
// "unsupported cipher" where node reads it.
var pbes2Ciphers = map[string]cbcCipher{
	oidBytes(2, 16, 840, 1, 101, 3, 4, 1, 2):  {16, 16, aes.NewCipher},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 1, 22): {24, 16, aes.NewCipher},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 1, 42): {32, 16, aes.NewCipher},
	oidBytes(1, 2, 840, 113549, 3, 7):         desEDE3,
}

// legacyCiphers are the ciphers OpenSSL 3.0 has only in its legacy provider: DES, RC2, RC5,
// Blowfish, CAST5, IDEA and SEED in CBC mode.
var legacyCiphers = map[string]bool{
	oidBytes(1, 3, 14, 3, 2, 7):                 true,
	oidBytes(1, 2, 840, 113549, 3, 2):           true,
	oidBytes(1, 2, 840, 113549, 3, 8):           true,
	oidBytes(1, 3, 6, 1, 4, 1, 3029, 1, 2):      true,
	oidBytes(1, 2, 840, 113533, 7, 66, 10):      true,
	oidBytes(1, 3, 6, 1, 4, 1, 188, 7, 1, 1, 2): true,
	oidBytes(1, 2, 410, 200004, 1, 4):           true,
}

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

// Decrypt is PKCS12_pbe_crypt_ex decrypting data with the password-based encryption alg names (an
// AlgorithmIdentifier, decoded as algorItem). A nil pass is no password, which PKCS#12's key
// derivation tells apart from an empty one.
func Decrypt(alg *Value, pass, data []byte) ([]byte, error) {
	algo, param := string(alg.Fields[0].Bytes), alg.Fields[1]
	var c cbcCipher
	var key, iv []byte
	switch algo {
	case pkcs12PBE(3), pkcs12PBE(4):
		c = desEDE3
		if algo == pkcs12PBE(4) {
			c = desEDE
		}
		var err error
		if key, iv, err = pkcs12KeyIV(param, pass, c); err != nil {
			return nil, err
		}
	case pkcs12PBE(1), pkcs12PBE(2), pkcs12PBE(5), pkcs12PBE(6):
		if _, err := unpackSequence(param, pbeParamItem); err != nil {
			return nil, raise(err, LibPKCS12, "decode error")
		}
		return nil, errUnsupported
	case pkcs5(1), pkcs5(4):
		// MD2, which OpenSSL 3.0 is built without.
		return nil, libError(LibEVP, "unknown digest")
	case pkcs5(3), pkcs5(6), pkcs5(10), pkcs5(11):
		if param == nil || param.Tag != tagSequence {
			return nil, libError(LibEVP, "decode error")
		}
		if _, err := unpackSequence(param, pbeParamItem); err != nil {
			return nil, raise(err, LibEVP, "decode error")
		}
		return nil, errUnsupported
	case oidPBES2:
		var err error
		if c, key, iv, err = pbes2(param, pass); err != nil {
			return nil, err
		}
	default:
		return nil, libError(LibEVP, "unknown pbe algorithm")
	}
	out, err := c.decrypt(key, iv, data)
	if err != nil {
		return nil, raise(err, LibPKCS12, "pkcs12 cipherfinal error")
	}
	return out, nil
}

// decrypt is EVP_DecryptUpdate and EVP_DecryptFinal_ex: data decrypted, its padding removed.
func (c cbcCipher) decrypt(key, iv, data []byte) ([]byte, error) {
	block, err := c.newBlock(key)
	if err != nil {
		return nil, &Error{}
	}
	bs := block.BlockSize()
	if len(data) == 0 || len(data)%bs != 0 {
		return nil, libError(LibProv, "wrong final block length")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > bs {
		return nil, libError(LibProv, "bad decrypt")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, libError(LibProv, "bad decrypt")
		}
	}
	return out[:len(out)-pad], nil
}

// pkcs12KeyIV is PKCS12_PBE_keyivgen_ex: c's key and IV from the password, by PKCS#12's key
// derivation with SHA-1.
func pkcs12KeyIV(param *Value, pass []byte, c cbcCipher) ([]byte, []byte, error) {
	p, err := unpackSequence(param, pbeParamItem)
	if err != nil {
		return nil, nil, raise(err, LibPKCS12, "decode error")
	}
	uni, err := bmpPassword(pass)
	if err != nil {
		return nil, nil, err
	}
	salt, iter := p.Fields[0].Bytes, intValue(p.Fields[1])
	if iter < 0 {
		return nil, nil, libError(LibPKCS12, "key gen error")
	}
	key := pkcs12KDF(sha1.New, uni, salt, 1, int(iter), c.keyLen)
	iv := pkcs12KDF(sha1.New, uni, salt, 2, int(iter), c.ivLen)
	return key, iv, nil
}

// pbes2 is PKCS5_v2_PBE_keyivgen_ex: PBES2's cipher, key and IV.
func pbes2(param *Value, pass []byte) (cbcCipher, []byte, []byte, error) {
	var c cbcCipher
	p, err := unpackSequence(param, pbe2ParamItem)
	if err != nil {
		return c, nil, nil, raise(err, LibEVP, "decode error")
	}
	kdf, enc := p.Fields[0], p.Fields[1]
	kdfOID := string(kdf.Fields[0].Bytes)
	if kdfOID != oidPBKDF2 && kdfOID != oidScrypt {
		return c, nil, nil, libError(LibEVP, "unsupported key derivation function")
	}
	encOID := string(enc.Fields[0].Bytes)
	c, ok := pbes2Ciphers[encOID]
	switch {
	case legacyCiphers[encOID]:
		return c, nil, nil, errUnsupported
	case !ok:
		return c, nil, nil, libError(LibEVP, "unsupported cipher")
	}
	// EVP_CIPHER_asn1_to_param: no parameter leaves the IV zero. A bad one raises "cipher parameter
	// error" there and again in PKCS5_v2_PBE_keyivgen_ex.
	iv := make([]byte, c.ivLen)
	if ivParam := enc.Fields[1]; ivParam != nil {
		var err error = &Error{}
		if ivParam.Tag != tagOctetString {
			err = libError(LibASN1, "data is wrong")
		}
		if ivParam.Tag != tagOctetString || len(ivParam.Bytes) != c.ivLen {
			err = raise(err, LibEVP, "cipher parameter error")
			return c, nil, nil, raise(err, LibEVP, "cipher parameter error")
		}
		copy(iv, ivParam.Bytes)
	}
	var key []byte
	if kdfOID == oidPBKDF2 {
		key, err = pbkdf2Key(kdf.Fields[1], pass, c.keyLen)
	} else {
		key, err = scryptKey(kdf.Fields[1], pass, c.keyLen)
	}
	return c, key, iv, err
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
	iter := intValue(p.Fields[1])
	if iter < 1 || iter > math.MaxInt32 {
		return nil, &Error{}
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
// password is no password.
func bmpPassword(pass []byte) ([]byte, error) {
	if pass == nil {
		return nil, nil
	}
	var out []byte
	for i := 0; i < len(pass); {
		r, n := utf8Char(pass[i:])
		if n < 0 {
			out = out[:0]
			for _, b := range pass {
				out = append(out, 0, b)
			}
			return append(out, 0, 0), nil
		}
		if r > 0x10ffff {
			return nil, fail("malloc failure")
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
	return append(out, 0, 0), nil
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
