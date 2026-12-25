package ossl

import (
	"crypto/x509"
	"strings"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/crypto/cryptobyte/asn1"
)

// ReadX509 is ReadCertificate, the certificate parsed. One whose parts Go's parser rejects fails
// with "nested asn1 error", where OpenSSL, which decodes inside them too, names the reason of the
// field it rejects.
func (r *PEMReader) ReadX509(aux bool) (*x509.Certificate, error) {
	der, err := r.ReadCertificate(aux)
	if err != nil {
		return nil, err
	}
	c, err := ParseCertificate(der)
	if err != nil {
		return nil, ASN1Lib(asn1Fail("nested asn1 error"))
	}
	return c, nil
}

// oidExample is the arc {joint-iso-itu-t(2) example(999)}, which names no algorithm.
var oidExample = oidBytes(2, 999)

// ParseCertificate is Go's parse of a certificate, which fails for an EC key on a curve Go does
// not have or of explicit parameters, where OpenSSL reads the certificate and its key as it does
// any SubjectPublicKeyInfo. Such a certificate is parsed with its key under an algorithm Go does
// not know, then given back its own encodings, and its key as PUBKEY reads it (nil when it does
// not).
func ParseCertificate(der []byte) (*x509.Certificate, error) {
	c, err := x509.ParseCertificate(der)
	if err == nil {
		return c, nil
	}
	tbs, spki, alt, ok := withoutECKey(der)
	if !ok {
		return nil, err
	}
	c, aerr := x509.ParseCertificate(alt)
	if aerr != nil {
		return nil, err
	}
	c.Raw, c.RawTBSCertificate, c.RawSubjectPublicKeyInfo = der, tbs, spki
	c.PublicKeyAlgorithm, c.PublicKey = x509.ECDSA, nil
	if k, err := PUBKEY(spki); err == nil {
		c.PublicKey = k
	}
	return c, nil
}

// withoutECKey is a certificate with an EC key's TBSCertificate and SubjectPublicKeyInfo, and the
// certificate with that key's algorithm 2.999 and no key.
func withoutECKey(der []byte) (tbs, spki, alt []byte, ok bool) {
	in := cryptobyte.String(der)
	var cert, tbsIn cryptobyte.String
	if !in.ReadASN1(&cert, asn1.SEQUENCE) || !in.Empty() || !cert.ReadASN1Element(&tbsIn, asn1.SEQUENCE) {
		return nil, nil, nil, false
	}
	tbs = tbsIn
	var fields cryptobyte.String
	if !tbsIn.ReadASN1(&fields, asn1.SEQUENCE) {
		return nil, nil, nil, false
	}
	// [0] version, serialNumber, signature, issuer, validity, subject, then the key.
	var head []byte
	if fields.PeekASN1Tag(asn1.Tag(0).Constructed().ContextSpecific()) {
		var v cryptobyte.String
		if !fields.ReadASN1Element(&v, asn1.Tag(0).Constructed().ContextSpecific()) {
			return nil, nil, nil, false
		}
		head = append(head, v...)
	}
	for range 5 {
		var e cryptobyte.String
		var tag asn1.Tag
		if !fields.ReadAnyASN1Element(&e, &tag) {
			return nil, nil, nil, false
		}
		head = append(head, e...)
	}
	var key, keyIn, info, alg, oid cryptobyte.String
	if !fields.ReadASN1Element(&key, asn1.SEQUENCE) {
		return nil, nil, nil, false
	}
	keyIn = key
	if !keyIn.ReadASN1(&info, asn1.SEQUENCE) || !info.ReadASN1(&alg, asn1.SEQUENCE) || !alg.ReadASN1(&oid, asn1.OBJECT_IDENTIFIER) ||
		string(oid) != oidEC {
		return nil, nil, nil, false
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			b.AddBytes(head)
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) { addOID(b, oidExample) })
				b.AddASN1BitString(nil)
			})
			b.AddBytes(fields)
		})
		b.AddBytes(cert)
	})
	alt, err := b.Bytes()
	return tbs, key, alt, err == nil
}

// ParseX509 is ncrypto's X509Pointer::Parse: the certificate data holds as PEM
// (PEM_read_bio_X509_AUX), or else as DER (d2i_X509_bio). It fails with the errors of the PEM pass,
// the first of which node reports.
func ParseX509(data []byte) (*x509.Certificate, error) {
	c, err := NewPEMReader(data).ReadX509(true)
	if err == nil {
		return c, nil
	}
	obj, derr := readBIO(data, -1)
	if derr != nil {
		return nil, err
	}
	der, derr := Certificate(obj, false)
	if derr != nil {
		return nil, err
	}
	if c, derr := ParseCertificate(der); derr == nil {
		return c, nil
	}
	return nil, err
}

// SigAlg is what ASN1_item_verify makes of a signature algorithm (OBJ_find_sigid_algs).
type SigAlg struct {
	Digest string // by OBJ_nid2ln's name, "" for an algorithm that names none
	Key    string // the key type's short name, which EVP_PKEY_is_a takes
	// PSS is RSASSA-PSS's parameters as ossl_rsa_pss_get_param reads them, nil when they fail to,
	// with PSSErrors what reading them raised.
	PSS       *PSSParams
	PSSErrors []Raised
}

// sigAlgs is OBJ_find_sigid_algs' table (obj_xref.h), but for the algorithms of keys no KeyObject
// holds (GOST, the ECDH KDF schemes): each signature algorithm's digest and key type.
var sigAlgs = map[string][2]string{
	oidBytes(1, 2, 840, 113549, 1, 1, 2):      {"md2", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 3):      {"md4", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 4):      {"md5", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 5):      {"sha1", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 11):     {"sha256", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 12):     {"sha384", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 13):     {"sha512", "rsaEncryption"},
	oidBytes(1, 2, 840, 113549, 1, 1, 14):     {"sha224", "rsaEncryption"},
	oidBytes(1, 3, 14, 3, 2, 15):              {"sha", "rsaEncryption"},
	oidBytes(2, 5, 8, 3, 100):                 {"mdc2", "rsaEncryption"},
	oidBytes(1, 3, 36, 3, 3, 1, 2):            {"ripemd160", "rsaEncryption"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 13): {"sha3-224", "rsaEncryption"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 14): {"sha3-256", "rsaEncryption"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 15): {"sha3-384", "rsaEncryption"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 16): {"sha3-512", "rsaEncryption"},
	oidBytes(1, 3, 14, 3, 2, 3):               {"md5", "RSA"},
	oidBytes(1, 3, 14, 3, 2, 29):              {"sha1", "RSA"},
	oidBytes(1, 3, 14, 3, 2, 13):              {"sha", "DSA"},
	oidBytes(1, 3, 14, 3, 2, 27):              {"sha1", "DSA-old"},
	oidBytes(1, 2, 840, 10040, 4, 3):          {"sha1", "DSA"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 1):  {"sha224", "DSA"},
	oidBytes(2, 16, 840, 1, 101, 3, 4, 3, 2):  {"sha256", "DSA"},
	oidBytes(1, 2, 840, 10045, 4, 1):          {"sha1", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 2):          {"", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 3):          {"", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 3, 1):       {"sha224", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 3, 2):       {"sha256", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 3, 3):       {"sha384", "id-ecPublicKey"},
	oidBytes(1, 2, 840, 10045, 4, 3, 4):       {"sha512", "id-ecPublicKey"},
	oidBytes(1, 2, 156, 10197, 1, 501):        {"sm3", "SM2"},
	oidRSAPSS:                                 {"", "RSASSA-PSS"},
	oidEd25519:                                {"", "ED25519"},
	oidEd448:                                  {"", "ED448"},
}

// SigAlgorithm is a signature's AlgorithmIdentifier as decoded.
type SigAlgorithm struct{ v *Value }

// Find is OBJ_find_sigid_algs of the algorithm, with an RSASSA-PSS algorithm's parameters: false
// for an algorithm OpenSSL does not know.
func (a SigAlgorithm) Find() (SigAlg, bool) {
	t, ok := sigAlgs[string(a.v.Fields[0].Bytes)]
	if !ok {
		return SigAlg{}, false
	}
	s := SigAlg{Digest: t[0], Key: t[1]}
	if s.Key == "RSASSA-PSS" {
		p, err := pssSigParams(a.v.Fields[1])
		if e, ok := err.(*Error); ok {
			s.PSSErrors = e.Errors()
		}
		s.PSS = p
	}
	return s, true
}

// pssSigParams is ossl_rsa_pss_decode and ossl_rsa_pss_get_param of a signature algorithm's
// parameter: no parameter, or one not a SEQUENCE, is no parameters, and a salt length or trailer
// field the signature cannot have fails.
func pssSigParams(param *Value) (*PSSParams, error) {
	if param == nil || param.Tag != tagSequence {
		return nil, errNoPSSParams
	}
	p, err := pssParams(param)
	switch {
	case err != nil:
		return nil, err
	case p.SaltLength < 0:
		return nil, libError(LibRSA, "invalid salt length")
	case p.Trailer != 1:
		return nil, libError(LibRSA, "invalid trailer")
	}
	return p, nil
}

// CertSignature is the certificate der's signature algorithm and its signature, a BIT STRING's
// content, false for DER that is no certificate.
func CertSignature(der []byte) (SigAlgorithm, []byte, bool) {
	v, err := Decode(der, x509Item)
	if err != nil {
		return SigAlgorithm{}, nil, false
	}
	return SigAlgorithm{v.Fields[1]}, v.Fields[2].Bytes, true
}

// RSAPUBKEY is i2d_RSA_PUBKEY of the RSA or RSA-PSS key of the SubjectPublicKeyInfo spki, as
// X509ToObject gives a certificate's: under rsaEncryption whatever the key's type. An RSA-PSS key's
// restrictions are the parameter the legacy RSA made of the provider's key holds
// (ossl_rsa_pss_params_create in rsa_int_import_from). False for a key of another type.
func RSAPUBKEY(spki []byte) ([]byte, bool) {
	v, err := Decode(spki, spkiItem)
	if err != nil {
		return nil, false
	}
	alg := v.Fields[0]
	algo := string(alg.Fields[0].Bytes)
	var pss *PSSParams
	switch algo {
	case oidRSA:
	case oidRSAPSS:
		if pss, err = pssParams(alg.Fields[1]); err != nil {
			return nil, false
		}
	default:
		return nil, false
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			addOID(b, oidRSA)
			switch {
			case algo == oidRSA:
				b.AddASN1NULL()
			case pss != nil:
				addPSSParamsCreated(b, pss)
			}
		})
		b.AddASN1(asn1.BIT_STRING, func(b *cryptobyte.Builder) { b.AddBytes(v.Fields[1].Bytes) })
	})
	der, err := b.Bytes()
	return der, err == nil
}

// addPSSParamsCreated adds ossl_rsa_pss_params_create's RSASSA-PSS-params for p: a field for each
// value not the default, the digests' algorithms as X509_ALGOR_set_md makes them.
func addPSSParamsCreated(b *cryptobyte.Builder, p *PSSParams) {
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		if p.Hash != "sha1" {
			b.AddASN1(asn1.Tag(0).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) { addDigestAlg(b, p.Hash) })
		}
		if p.MGF1Hash != "sha1" {
			b.AddASN1(asn1.Tag(1).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) {
				b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
					addOID(b, oidMGF1)
					addDigestAlg(b, p.MGF1Hash)
				})
			})
		}
		if p.SaltLength != 20 {
			b.AddASN1(asn1.Tag(2).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) {
				b.AddASN1Int64(int64(p.SaltLength))
			})
		}
	})
}

// addDigestAlg adds X509_ALGOR_set_md's AlgorithmIdentifier of the digest name: without a
// parameter for the SHA families, whose EVP_MDs have EVP_MD_FLAG_DIGALGID_ABSENT, with NULL for
// the others.
func addDigestAlg(b *cryptobyte.Builder, name string) {
	for oid, n := range digestNames {
		if n != name {
			continue
		}
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			addOID(b, oid)
			if !strings.HasPrefix(name, "sha") {
				b.AddASN1NULL()
			}
		})
		return
	}
	b.SetError(errEncode)
}
