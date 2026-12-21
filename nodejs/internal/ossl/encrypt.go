package ossl

import (
	"encoding/hex"
	"encoding/pem"
	"io"
	"strings"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/crypto/cryptobyte/asn1"
)

// pemBufSize is PEM_BUFSIZE: the room OpenSSL gives a passphrase.
const pemBufSize = 1024

// typeNIDs are the NIDs EVP_CIPHER_get_type takes ciphers to that have none of their own OIDs.
var typeNIDs = map[int]int{
	// RC2-40-CBC and RC2-64-CBC; RC4-40.
	98: 37, 166: 37, 97: 5,
	// AES-CFB1 and AES-CFB8, each key length.
	650: 421, 653: 421, 651: 425, 654: 425, 652: 429, 655: 429,
	// DES-CFB1, DES-CFB8 and DES-EDE3-CFB in all three.
	656: 30, 657: 30, 61: 30, 658: 30, 659: 30,
}

const nidRC2CBC = 37

// typeCipher is the cipher of EVP_CIPHER_get_type's NID for c.
func (c *Cipher) typeCipher() *Cipher {
	if n, ok := typeNIDs[c.NID]; ok {
		return ciphers().byNID[n]
	}
	return c
}

// oid is the content octets of c's OID, "" for none.
func (c *Cipher) oid() string {
	for _, a := range c.Aliases {
		if ids, ok := dottedOID(a); ok {
			return oidBytes(ids...)
		}
	}
	return ""
}

// untypedASN1 is how OpenSSL encodes an ASN1_TYPE whose type was never set, a key wrap's
// AlgorithmIdentifier parameters. OpenSSL 3.0 crashes encoding it, and 3.5 writes these bytes.
var untypedASN1 = []byte{0x3f, 0x80, 0x00, 0x00}

// paramToASN1 is EVP_CIPHER_param_to_asn1: the parameters of the cipher's AlgorithmIdentifier,
// encoded. RC2's provider encodes them itself; a key wrap has none (Triple DES's a NULL); GCM, CCM,
// XTS and OCB cannot here; the others give their original IV as an OCTET STRING.
func (x *CipherCtx) paramToASN1() ([]byte, bool) {
	ret := -1
	var der []byte
	g := x.p.base()
	switch c := x.cipher; {
	case c.Alg == "rc2":
		if magic, ok := rc2Magic(x, g.keyBits); ok {
			b := cryptobyte.NewBuilder(nil)
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				b.AddASN1Int64(magic)
				b.AddASN1OctetString(g.iv)
			})
			der, ret = b.BytesOrPanic(), 1
		}
	case c.Mode == "wrap":
		der, ret = untypedASN1, 1
		if c.Kind == "des3-wrap" {
			der = []byte{5, 0}
		}
	case c.Mode == "gcm":
		ret = 0
	case c.Mode == "ccm" || c.Mode == "xts" || c.Mode == "ocb":
		ret = -2
	default:
		b := cryptobyte.NewBuilder(nil)
		b.AddASN1OctetString(g.oiv[:x.IVLength()])
		der, ret = b.BytesOrPanic(), 1
	}
	switch {
	case ret == -2:
		x.Q.Raise(Raised{LibEVP, "unsupported cipher"})
	case ret <= 0:
		x.Q.Raise(Raised{LibEVP, "cipher parameter error"})
	}
	return der, ret > 0
}

// pbe2Algorithm is PKCS5_pbe2_set_iv_ex's AlgorithmIdentifier for PBES2 with c, as
// PKCS8_encrypt_ex asks for it: a random IV, PBKDF2 with HMAC-SHA256 and 2048 iterations of an
// 8-byte random salt, the key length given for RC2 alone.
func pbe2Algorithm(x *CipherCtx, c *Cipher) (*Value, bool) {
	t := c.typeCipher()
	oid := t.oid()
	if oid == "" {
		x.Q.Raise(Raised{LibASN1, "cipher has no object identifier"})
		return nil, false
	}
	iv := make([]byte, maxIVLength)
	if _, err := io.ReadFull(x.Rand, iv[:c.IV]); err != nil {
		return nil, false
	}
	// The dummy init that sets the IV, as much of it as the context's IV length.
	if !x.Init(c, false, nil, nil) || x.IVLength() > 0 && !x.Init(nil, false, nil, iv[:x.IVLength()]) {
		return nil, false
	}
	param, ok := x.paramToASN1()
	if !ok {
		return nil, false
	}
	salt := make([]byte, 8)
	if _, err := io.ReadFull(x.Rand, salt); err != nil {
		return nil, false
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		addOID(b, oidPBES2)
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				addOID(b, oidPBKDF2)
				b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
					b.AddASN1OctetString(salt)
					b.AddASN1Int64(2048)
					if t.NID == nidRC2CBC {
						b.AddASN1Int64(int64(c.Key))
					}
					b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
						addOID(b, hmacOID(9))
						b.AddASN1NULL()
					})
				})
			})
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				addOID(b, oid)
				b.AddBytes(param)
			})
		})
	})
	v, err := Decode(b.BytesOrPanic(), algorItem)
	if err != nil {
		x.Q.raise(err)
		return nil, false
	}
	return v, true
}

func addOID(b *cryptobyte.Builder, oid string) {
	b.AddASN1(asn1.OBJECT_IDENTIFIER, func(b *cryptobyte.Builder) { b.AddBytes([]byte(oid)) })
}

// EncryptPKCS8 is what OpenSSL's PrivateKeyInfo encoder makes of der, a PrivateKeyInfo, with
// cipher c and passphrase pass: PKCS8_encrypt_ex's EncryptedPrivateKeyInfo under PBES2, which
// encrypts with the cipher of the OID its AlgorithmIdentifier names. It raises on q, whose Legacy
// says whether the legacy provider is loaded, and draws random bytes from rand.
func EncryptPKCS8(q *Queue, rand io.Reader, c *Cipher, pass, der []byte) ([]byte, bool) {
	// The encoder fetches the cipher first.
	if !c.Fetchable(q.Legacy) {
		q.Raise(Raised{LibEVP, "unsupported"})
		return nil, false
	}
	x := &CipherCtx{Q: q, Legacy: q.Legacy, Rand: rand}
	alg, ok := pbe2Algorithm(x, c)
	if !ok {
		return nil, false
	}
	// The encoder's passphrase callback passes on what fits its buffer.
	out, ok := pbeCrypt(&CipherCtx{Q: q, Legacy: q.Legacy, Rand: rand}, alg, pass[:min(len(pass), pemBufSize)], der, true)
	if !ok {
		return nil, false
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddBytes(alg.DER)
		b.AddASN1OctetString(out)
	})
	return b.BytesOrPanic(), true
}

// EncryptPEM is PEM_ASN1_write_bio of der, a key of PEM type name, encrypted with c under pass:
// the key from the MD5 EVP_BytesToKey of pass and the first 8 bytes of the IV, which the DEK-Info
// header gives. It raises on q, whose Legacy says whether the legacy provider is loaded, and draws
// random bytes from rand.
func EncryptPEM(q *Queue, rand io.Reader, name string, c *Cipher, pass, der []byte) ([]byte, bool) {
	if c.IV == 0 || c.IV > maxIVLength || len(c.SN)+23+2*c.IV+13 > pemBufSize {
		q.Raise(Raised{LibPEM, "unsupported cipher"})
		return nil, false
	}
	// RAND_bytes fills the IV's length of the buffer, and the salt reads 8 bytes of it whatever
	// that length: past a shorter IV, bytes the buffer held before, which no reader of the header
	// has.
	iv := make([]byte, maxIVLength)
	if _, err := io.ReadFull(rand, iv); err != nil {
		return nil, false
	}
	x := &CipherCtx{Q: q, Legacy: q.Legacy, Rand: rand}
	if !x.Init(c, true, nil, nil) || !x.Init(nil, true, bytesToKey(pass, iv[:8], c.Key), iv[:x.IVLength()]) {
		return nil, false
	}
	out := make([]byte, x.OutSize(len(der)))
	n, ok := x.Update(out, der)
	if !ok {
		return nil, false
	}
	m, ok := x.Final(out[n:])
	if !ok {
		return nil, false
	}
	return pem.EncodeToMemory(&pem.Block{Type: name, Bytes: out[:n+m], Headers: map[string]string{
		"Proc-Type": "4,ENCRYPTED",
		"DEK-Info":  c.SN + "," + strings.ToUpper(hex.EncodeToString(iv[:c.IV])),
	}}), true
}
