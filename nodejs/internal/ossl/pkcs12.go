package ossl

import (
	"bytes"
	"crypto"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	"hash"
	"math/big"

	"github.com/samyfodil/warp/nodejs/internal/md"
)

// PKCS#12's structures as OpenSSL 3.0's templates describe them.
var (
	attributeItem  = seq(field(oid), field(setOf(anyItem)))
	pkcs8Item      = seq(field(integer), field(algorItem), field(octet), optImplicit(0, setOf(attributeItem)))
	macDataItem    = seq(field(sigItem), field(octet), optional(integer))
	encContentItem = seq(field(oid), field(algorItem), optImplicit(0, octet))
	encryptedItem  = seq(field(integer), field(encContentItem))
	pkcs7Item      = seq(field(oid), Field{ADB: pkcs7Content})
	pfxItem        = seq(field(integer), field(pkcs7Item), optional(macDataItem))
	bagsItem       = seq(field(oid), Field{ADB: bagValue})
	safeBagItem    = &Item{}
	safeBagsItem   = seqOf(safeBagItem)
	authSafesItem  = seqOf(pkcs7Item)
	// x509Item is a certificate's outer structure, its parts as OpenSSL decodes them left to Go's
	// parser; a certificate Go rejects inside them fails with "decode error", which OpenSSL raises
	// last, after the reason of the field it rejected.
	x509Item = seq(field(prim(tagSequence)), field(algorItem), field(prim(tagBitString)))
	// certAuxItem is X509_CERT_AUX, the trust settings of a TRUSTED CERTIFICATE.
	certAuxItem = seq(optional(seqOf(oid)), optImplicit(0, seqOf(oid)), optional(prim(tagUTF8String)),
		optional(octet), optImplicit(1, seqOf(algorItem)))

	// EncryptedPrivateKeyInfo is PKCS#8's encrypted key (X509_SIG).
	EncryptedPrivateKeyInfo = sigItem
)

func init() {
	*safeBagItem = *seq(field(oid), Field{ADB: safeBagValue}, Field{Item: setOf(attributeItem), Optional: true, Explicit: -1, Implicit: -1})
}

func optImplicit(n int, it *Item) Field { f := implicit(n, it); f.Optional = true; return f }

func optExplicit(n int, it *Item) Field { f := explicit(n, it); f.Optional = true; return f }

func pkcs7(n int) string   { return oidBytes(1, 2, 840, 113549, 1, 7, n) }
func safeBag(n int) string { return oidBytes(1, 2, 840, 113549, 1, 12, 10, 1, n) }

var (
	oidData        = pkcs7(1)
	oidEncrypted   = pkcs7(6)
	oidKeyBag      = safeBag(1)
	oidShroudedKey = safeBag(2)
	oidCertBag     = safeBag(3)
	oidSafeContent = safeBag(6)
	oidX509Cert    = oidBytes(1, 2, 840, 113549, 1, 9, 22, 1)
)

// pkcs7Content is PKCS7's content by its type. Signed, enveloped and digested content is read as
// an ANY: PKCS12_parse skips it, but a malformed one fails OpenSSL's decoding where it passes here.
func pkcs7Content(f []*Value) Field {
	switch string(f[0].Bytes) {
	case oidData:
		return optExplicit(0, octet)
	case oidEncrypted:
		return optExplicit(0, encryptedItem)
	}
	return optExplicit(0, anyItem)
}

func safeBagValue(f []*Value) Field {
	switch string(f[0].Bytes) {
	case oidKeyBag:
		return explicit(0, pkcs8Item)
	case oidShroudedKey:
		return explicit(0, sigItem)
	case oidSafeContent:
		return explicit(0, safeBagsItem)
	case oidCertBag, safeBag(4), safeBag(5):
		return explicit(0, bagsItem)
	}
	return explicit(0, anyItem)
}

func bagValue(f []*Value) Field {
	switch string(f[0].Bytes) {
	case oidX509Cert, oidBytes(1, 2, 840, 113549, 1, 9, 23, 1):
		return explicit(0, octet)
	case oidBytes(1, 2, 840, 113549, 1, 9, 22, 2):
		return explicit(0, prim(tagIA5String))
	}
	return explicit(0, anyItem)
}

// macDigests are the digests OpenSSL's default provider has for a MAC, by OID.
var macDigests = map[string]func() hash.Hash{
	oidBytes(1, 2, 840, 113549, 2, 5):              md5.New,
	oidBytes(1, 3, 14, 3, 2, 26):                   sha1.New,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 4):       sha256.New224,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 1):       sha256.New,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 2):       sha512.New384,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 3):       sha512.New,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 5):       sha512.New512_224,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 6):       sha512.New512_256,
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 7):       func() hash.Hash { return sha3.New224() },
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 8):       func() hash.Hash { return sha3.New256() },
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 9):       func() hash.Hash { return sha3.New384() },
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 10):      func() hash.Hash { return sha3.New512() },
	oidBytes(1, 3, 36, 3, 2, 1):                    md.NewRIPEMD160,
	oidBytes(1, 2, 156, 10197, 1, 401):             md.NewSM3,
	oidBytes(1, 3, 6, 1, 4, 1, 1722, 12, 2, 1, 16): md.NewBLAKE2b512,
	oidBytes(1, 3, 6, 1, 4, 1, 1722, 12, 2, 2, 8):  md.NewBLAKE2s256,
}

// legacyDigests are MD4, MDC2 and Whirlpool, which OpenSSL 3.0 has only in its legacy provider.
var legacyDigests = map[string]func() hash.Hash{
	oidBytes(1, 2, 840, 113549, 2, 4): md.NewMD4,
	oidBytes(2, 5, 8, 3, 101):         md.NewMDC2,
	oidBytes(1, 0, 10118, 3, 0, 55):   md.NewWhirlpool,
}

// PFX is what PKCS12_parse reads from a PKCS#12 file: the private key, the certificate of that
// key, and the other certificates, in the file's order.
type PFX struct {
	Key  crypto.PrivateKey
	Cert *x509.Certificate
	CAs  []*x509.Certificate
}

// ParsePKCS12 is d2i_PKCS12_bio then PKCS12_parse with the password pass, nil for none. As
// PKCS12_parse takes it, a password ends at its first zero byte.
func ParsePKCS12(data, pass []byte, legacy bool) (*PFX, error) {
	der, err := readBIO(data, -1)
	if err != nil {
		return nil, err
	}
	p12, err := Decode(der, pfxItem)
	if err != nil {
		return nil, err
	}
	if i := bytes.IndexByte(pass, 0); i >= 0 {
		pass = pass[:i]
	}
	authSafe, mac := p12.Fields[1], p12.Fields[2]
	if len(pass) == 0 {
		// No password and an empty one are different passwords to PKCS#12: the MAC tells which.
		pass = nil
		if mac != nil {
			ok, err := verifyMAC(authSafe, mac, nil, legacy)
			if err != nil {
				return nil, err
			}
			if !ok {
				if ok, err = verifyMAC(authSafe, mac, []byte{}, legacy); err != nil {
					return nil, err
				}
				if !ok {
					return nil, fail("mac verify failure")
				}
				pass = []byte{}
			}
		}
	} else {
		if mac == nil {
			return nil, fail("mac absent")
		}
		ok, err := verifyMAC(authSafe, mac, pass, legacy)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fail("mac verify failure")
		}
	}
	pfx := &PFX{}
	var certs []*x509.Certificate
	if err := parseAuthSafes(authSafe, pass, legacy, pfx, &certs); err != nil {
		return nil, raise(err, LibPKCS12, "parse error")
	}
	for _, c := range certs {
		if pfx.Key != nil && pfx.Cert == nil && KeyMatches(c, pfx.Key) {
			pfx.Cert = c
			continue
		}
		pfx.CAs = append(pfx.CAs, c)
	}
	return pfx, nil
}

// Certificate is d2i_X509, or d2i_X509_AUX when aux: the encoding of the certificate at the start
// of der, which aux lets trust settings follow. The certificate's outer structure and the trust
// settings are decoded as OpenSSL decodes them; what is inside the certificate's parts is left to
// Go's parser.
func Certificate(der []byte, aux bool) ([]byte, error) {
	v, err := Decode(der, x509Item)
	if err != nil {
		return nil, err
	}
	if rest := der[len(v.DER):]; aux && len(rest) > 0 {
		if _, err := Decode(rest, certAuxItem); err != nil {
			return nil, err
		}
	}
	return v.DER, nil
}

// KeyMatches is X509_check_private_key: whether key is the private key of c's public key, read as
// OpenSSL reads it (Go has no key for some, such as an EC key on a curve it lacks).
func KeyMatches(c *x509.Certificate, key crypto.PrivateKey) bool {
	k, ok := key.(interface{ Public() crypto.PublicKey })
	if !ok {
		return false
	}
	pub, ok := k.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok {
		return false
	}
	cp, err := PUBKEY(c.RawSubjectPublicKeyInfo)
	return err == nil && pub.Equal(cp)
}

// data is the content of PKCS7 data (PKCS7_type_is_data and d.data).
func data(p7 *Value) ([]byte, error) {
	if string(p7.Fields[0].Bytes) != oidData {
		return nil, fail("content type not data")
	}
	if p7.Fields[1] == nil {
		return nil, fail("decode error")
	}
	return p7.Fields[1].Bytes, nil
}

// verifyMAC is PKCS12_verify_mac, with the legacy provider loaded or not: whether the MAC is the
// password's; an error is one generating it.
func verifyMAC(authSafe, mac *Value, pass []byte, legacy bool) (bool, error) {
	content, err := data(authSafe)
	if err != nil {
		return false, err
	}
	dinfo := mac.Fields[0]
	alg := string(dinfo.Fields[0].Fields[0].Bytes)
	newHash, ok := macDigests[alg]
	if l, isLegacy := legacyDigests[alg]; isLegacy {
		if !legacy {
			return false, errUnsupported
		}
		newHash, ok = l, true
	}
	if !ok {
		return false, fail("unknown digest algorithm")
	}
	iter := int64(1)
	if mac.Fields[2] != nil {
		iter = intValue(mac.Fields[2])
	}
	if iter < 0 {
		return false, fail("key gen error")
	}
	uni, ok := bmpPassword(pass)
	if !ok {
		return false, fail("malloc failure")
	}
	key := pkcs12KDF(newHash, uni, mac.Fields[1].Bytes, 3, int(iter), newHash().Size())
	sum := hmacSum(newHash, key, content)
	return subtle.ConstantTimeCompare(sum, dinfo.Fields[1].Bytes) == 1, nil
}

// parseAuthSafes is parse_pk12: the key and certificates of the safes, decrypted with pass.
func parseAuthSafes(authSafe *Value, pass []byte, legacy bool, pfx *PFX, certs *[]*x509.Certificate) error {
	content, err := data(authSafe)
	if err != nil {
		return err
	}
	safes, err := Decode(content, authSafesItem)
	if err != nil {
		return err
	}
	for _, p7 := range safes.Items {
		var bags *Value
		switch string(p7.Fields[0].Bytes) {
		case oidData:
			content, err := data(p7)
			if err != nil {
				return err
			}
			if bags, err = Decode(content, safeBagsItem); err != nil {
				return err
			}
		case oidEncrypted:
			enc := p7.Fields[1]
			if enc == nil || enc.Fields[1].Fields[2] == nil {
				return fail("decode error")
			}
			ec := enc.Fields[1]
			plain, err := Decrypt(ec.Fields[1], pass, ec.Fields[2].Bytes, legacy)
			if err != nil {
				return err
			}
			if bags, err = Decode(plain, safeBagsItem); err != nil {
				return err
			}
		default:
			continue
		}
		if err := parseBags(bags.Items, pass, legacy, pfx, certs); err != nil {
			return err
		}
	}
	return nil
}

// bagKey is EVP_PKCS82PKEY of a key bag's PrivateKeyInfo.
func bagKey(info *Value) (crypto.PrivateKey, error) {
	k, err := infoKey(info)
	if err != nil && err != errNoGoKey {
		return nil, errUnsupported
	}
	return k, nil
}

// parseBags is parse_bags: the first key, and the X.509 certificates.
func parseBags(bags []*Value, pass []byte, legacy bool, pfx *PFX, certs *[]*x509.Certificate) error {
	for _, bag := range bags {
		value := bag.Fields[1]
		switch string(bag.Fields[0].Bytes) {
		case oidKeyBag:
			if pfx.Key != nil {
				continue
			}
			info, err := Decode(value.DER, pkcs8Item)
			if err != nil {
				return errUnsupported
			}
			if pfx.Key, err = bagKey(info); err != nil {
				return err
			}
		case oidShroudedKey:
			if pfx.Key != nil {
				continue
			}
			plain, err := Decrypt(value.Fields[0], pass, value.Fields[1].Bytes, legacy)
			if err != nil {
				return err
			}
			p8, err := Decode(plain, pkcs8Item)
			if err != nil {
				return err
			}
			if pfx.Key, err = bagKey(p8); err != nil {
				return err
			}
		case oidCertBag:
			if string(value.Fields[0].Bytes) != oidX509Cert {
				continue
			}
			der := value.Fields[1].Bytes
			if _, err := Decode(der, x509Item); err != nil {
				return err
			}
			c, err := ParseCertificate(der)
			if err != nil {
				return fail("decode error")
			}
			*certs = append(*certs, c)
		case oidSafeContent:
			if err := parseBags(value.Items, pass, legacy, pfx, certs); err != nil {
				return err
			}
		}
	}
	return nil
}

// DH parameters: PKCS#3's (DHparams) and X9.42's (DHxparams), their numbers BIGNUMs. PKCS#3's
// privateValueLength is an int32 (ZINT32).
var (
	bignum        = &Item{kind: kindBignum}
	dhParamsItem  = seq(field(bignum), field(bignum), optional(int32Item))
	dhvParamsItem = seq(field(prim(tagBitString)), field(bignum))
	dhxParamsItem = seq(field(bignum), field(bignum), field(bignum), optional(bignum), optional(dhvParamsItem))
)

// DHParams are DH parameters as OpenSSL reads them: the size of the prime, and the size the
// security of a key also rests on, the subgroup order's or PKCS#3's private value length, -1 for
// none. OpenSSL takes the subgroup order of a named group (RFC 7919's, RFC 3526's) whose prime and
// generator PKCS#3 parameters have; here they have none, which differs only for such parameters
// with a private value length under 160 bits.
type DHParams struct {
	PrimeBits, SubgroupBits int
}

// ParseDHParams is d2i_DHparams, or d2i_DHxparams when x942; ok is false when they do not decode.
func ParseDHParams(der []byte, x942 bool) (p DHParams, ok bool) {
	it := dhParamsItem
	if x942 {
		it = dhxParamsItem
	}
	v, err := Decode(der, it)
	if err != nil {
		return p, false
	}
	p.PrimeBits = new(big.Int).SetBytes(v.Fields[0].Bytes).BitLen()
	p.SubgroupBits = -1
	switch l := v.Fields[2]; {
	case x942:
		p.SubgroupBits = new(big.Int).SetBytes(l.Bytes).BitLen()
	case l != nil && intValue(l) != 0:
		p.SubgroupBits = int(intValue(l))
	}
	return p, true
}

// SecurityBits is BN_security_bits: the strength of keys of the parameters.
func (p DHParams) SecurityBits() int {
	var bits int
	switch l := p.PrimeBits; {
	case l >= 15360:
		bits = 256
	case l >= 7680:
		bits = 192
	case l >= 3072:
		bits = 128
	case l >= 2048:
		bits = 112
	case l >= 1024:
		bits = 80
	default:
		return 0
	}
	if p.SubgroupBits == -1 {
		return bits
	}
	if n := p.SubgroupBits / 2; n < 80 {
		return 0
	} else if n < bits {
		return n
	}
	return bits
}
