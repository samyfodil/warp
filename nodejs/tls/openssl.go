package tls

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/cryptobyte"
	cbasn1 "golang.org/x/crypto/cryptobyte/asn1"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// What SecureContext takes from OpenSSL 3.0 and node's crypto_context.cc: PEM reading, the
// certificate slots and store, issuer lookup and the signature algorithm list.

// loadBIO is node's LoadBIO: the bytes of a string (UTF-8) or buffer argument; ok is false for
// anything else.
func loadBIO(r *js.Runtime, v js.Value) ([]byte, bool) {
	if b, ok := r.Bytes(v); ok {
		return append([]byte(nil), b...), true
	}
	if v.IsString() {
		return []byte(v.String()), true
	}
	return nil, false
}

// readCert is PEM_read_bio_X509, or PEM_read_bio_X509_AUX when aux: the next certificate. A
// certificate whose parts Go's parser rejects fails with "nested asn1 error", where OpenSSL, which
// decodes inside them too, names the reason of the field it rejects.
func readCert(pr *ossl.PEMReader, aux bool) (*x509.Certificate, error) {
	der, err := pr.ReadCertificate(aux)
	if err != nil {
		return nil, err
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, ossl.ASN1Lib(&ossl.Error{Lib: ossl.LibASN1, Reason: "nested asn1 error"})
	}
	return c, nil
}

// readCerts are the certificates readCert reads from data one after another, and the error that
// stopped it.
func readCerts(data []byte, aux bool) ([]*x509.Certificate, error) {
	pr := ossl.NewPEMReader(data)
	var certs []*x509.Certificate
	for {
		c, err := readCert(pr, aux)
		if err != nil {
			return certs, err
		}
		certs = append(certs, c)
	}
}

// lastError is ERR_peek_last_error after err: the last error raised.
func lastError(err error) (ossl.Raised, bool) {
	e, ok := err.(*ossl.Error)
	if !ok {
		return ossl.Raised{}, false
	}
	errs := e.Errors()
	if len(errs) == 0 {
		return ossl.Raised{}, false
	}
	return errs[len(errs)-1], true
}

// endOfPEM is whether err ends a run of PEM blocks: its last error is PEM's "no start line".
func endOfPEM(err error) bool {
	last, ok := lastError(err)
	return ok && last.Lib == ossl.LibPEM && last.Reason == "no start line"
}

// osslLibCodes are the libraries node names in an OpenSSL error's code: ERR_OSSL_<LIB>_<REASON>,
// but ERR_SSL_<REASON> for SSL's.
var osslLibCodes = map[ossl.Lib]string{
	ossl.LibRSA: "OSSL_RSA_", ossl.LibEVP: "OSSL_EVP_", ossl.LibDSA: "OSSL_DSA_", ossl.LibPEM: "OSSL_PEM_",
	ossl.LibX509: "OSSL_X509_", ossl.LibASN1: "OSSL_ASN1_", ossl.LibCrypto: "OSSL_CRYPTO_",
	ossl.LibEC: "OSSL_EC_", ossl.LibSSL: "SSL_", ossl.LibPKCS12: "OSSL_PKCS12_",
}

// throwOSSL throws err as node's ThrowCryptoError does: an Error of the first error OpenSSL raised,
// with the ones after it newest first in opensslErrorStack, its library, reason and code; an Error
// of message when OpenSSL raised none.
func throwOSSL(r *js.Runtime, err error, message string) error {
	e, ok := err.(*ossl.Error)
	if !ok {
		return err
	}
	errs := e.Errors()
	if len(errs) == 0 {
		o, err := r.NewError("Error", message)
		if err != nil {
			return err
		}
		return r.Throw(o)
	}
	first := errs[0]
	o, err := r.NewError("Error", first.String())
	if err != nil {
		return err
	}
	if len(errs) > 1 {
		var stack []js.Value
		for i := len(errs) - 1; i > 0; i-- {
			v, err := r.ToValue(errs[i].String())
			if err != nil {
				return err
			}
			stack = append(stack, v)
		}
		a, err := r.NewArray(stack...)
		if err != nil {
			return err
		}
		if err := o.Set("opensslErrorStack", a); err != nil {
			return err
		}
	}
	lib, ok := osslLibCodes[first.Lib]
	if !ok {
		lib = "OSSL_"
	}
	code := "ERR_" + lib + strings.ToUpper(strings.ReplaceAll(first.Reason, " ", "_"))
	for _, kv := range [][2]string{{"library", first.Lib.Name()}, {"reason", first.Reason}, {"code", code}} {
		if err := o.Set(kv[0], kv[1]); err != nil {
			return err
		}
	}
	return r.Throw(o)
}

// keyType is the type of a certificate's public key as OpenSSL names it (its SubjectPublicKeyInfo
// algorithm), which picks its slot.
func keyType(c *x509.Certificate) string {
	in := cryptobyte.String(c.RawSubjectPublicKeyInfo)
	var spki, alg cryptobyte.String
	var oid asn1.ObjectIdentifier
	if !in.ReadASN1(&spki, cbasn1.SEQUENCE) || !spki.ReadASN1(&alg, cbasn1.SEQUENCE) || !alg.ReadASN1ObjectIdentifier(&oid) {
		return ""
	}
	return keyTypes[oid.String()]
}

var keyTypes = map[string]string{
	"1.2.840.113549.1.1.1":  "RSA",
	"1.2.840.113549.1.1.10": "RSA-PSS",
	"1.2.840.10040.4.1":     "DSA",
	"1.2.840.10045.2.1":     "EC",
	"1.3.101.112":           "ED25519",
	"1.3.101.113":           "ED448",
}

// privateKeyType is keyType for a private key.
func privateKeyType(k any) string {
	switch k.(type) {
	case *rsa.PrivateKey:
		return "RSA"
	case *ecdsa.PrivateKey:
		return "EC"
	case ed25519.PrivateKey:
		return "ED25519"
	}
	return ""
}

// signatureKeyTypes are the key types of the signature algorithms OpenSSL's OBJ_find_sigid_algs
// knows, by OID.
var signatureKeyTypes = func() map[string]string {
	m := map[string]string{
		"1.2.840.113549.1.1.10": "RSA-PSS",
		"2.5.8.3.100":           "RSA", "1.3.36.3.3.1.2": "RSA", "1.3.14.3.2.29": "RSA", "1.3.14.3.2.3": "RSA",
		"1.2.840.10040.4.3": "DSA", "1.3.14.3.2.27": "DSA", "1.3.14.3.2.13": "DSA",
		"1.2.840.10045.4.1": "EC", "1.2.840.10045.4.2": "EC", "1.2.840.10045.4.3": "EC",
		"1.3.101.112": "ED25519", "1.3.101.113": "ED448",
	}
	for _, n := range []int{2, 3, 4, 5, 11, 12, 13, 14, 15, 16} {
		m["1.2.840.113549.1.1."+strconv.Itoa(n)] = "RSA"
	}
	// NIST's: DSA with SHA-2 and SHA-3, ECDSA with SHA-3, RSA with SHA-3.
	for n := 1; n <= 16; n++ {
		t := "RSA"
		switch {
		case n <= 8:
			t = "DSA"
		case n <= 12:
			t = "EC"
		}
		m["2.16.840.1.101.3.4.3."+strconv.Itoa(n)] = t
	}
	for n := 1; n <= 4; n++ {
		m["1.2.840.10045.4.3."+strconv.Itoa(n)] = "EC"
	}
	return m
}()

// signatureKeyType is the key type c's signature algorithm signs with.
func signatureKeyType(c *x509.Certificate) string {
	in := cryptobyte.String(c.Raw)
	var cert, alg cryptobyte.String
	var oid asn1.ObjectIdentifier
	if !in.ReadASN1(&cert, cbasn1.SEQUENCE) || !cert.SkipASN1(cbasn1.SEQUENCE) ||
		!cert.ReadASN1(&alg, cbasn1.SEQUENCE) || !alg.ReadASN1ObjectIdentifier(&oid) {
		return ""
	}
	return signatureKeyTypes[oid.String()]
}

// likelyIssued is ossl_x509_likely_issued: whether ca's name, key identifiers and key type let it
// be c's issuer. The signature is not checked.
func likelyIssued(ca, c *x509.Certificate) bool {
	if !nameEqual(ca.RawSubject, c.RawIssuer) {
		return false
	}
	keyID, dirName, serial := authorityKeyID(c)
	if keyID != nil && ca.SubjectKeyId != nil && !bytes.Equal(keyID, ca.SubjectKeyId) {
		return false
	}
	if serial != nil && serial.Cmp(ca.SerialNumber) != 0 {
		return false
	}
	if dirName != nil && !nameEqual(dirName, ca.RawIssuer) {
		return false
	}
	sig, key := signatureKeyType(c), keyType(ca)
	return sig != "" && (sig == key || sig == "RSA-PSS" && key == "RSA")
}

var (
	oidKeyUsage  = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidProxyInfo = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 1, 14}
	oidAKID      = asn1.ObjectIdentifier{2, 5, 29, 35}
)

func extension(c *x509.Certificate, oid asn1.ObjectIdentifier) []byte {
	for _, e := range c.Extensions {
		if e.Id.Equal(oid) {
			return e.Value
		}
	}
	return nil
}

// issued is X509_check_issued: likelyIssued, and ca's key usage lets it sign certificates (or,
// for a proxy certificate, sign).
func issued(ca, c *x509.Certificate) bool {
	if !likelyIssued(ca, c) {
		return false
	}
	if extension(ca, oidKeyUsage) == nil {
		return true
	}
	if extension(c, oidProxyInfo) != nil {
		return ca.KeyUsage&x509.KeyUsageDigitalSignature != 0
	}
	return ca.KeyUsage&x509.KeyUsageCertSign != 0
}

// authorityKeyID is c's authority key identifier: the key identifier, the first directory name of
// the issuer's names, and the issuer's serial number, each nil when absent.
func authorityKeyID(c *x509.Certificate) (keyID, dirName []byte, serial *big.Int) {
	ext := extension(c, oidAKID)
	if ext == nil {
		return nil, nil, nil
	}
	s := cryptobyte.String(ext)
	var akid, id, names, sn cryptobyte.String
	var has bool
	if !s.ReadASN1(&akid, cbasn1.SEQUENCE) {
		return nil, nil, nil
	}
	if akid.ReadOptionalASN1(&id, &has, cbasn1.Tag(0).ContextSpecific()) && has {
		keyID = []byte(id)
	}
	if akid.ReadOptionalASN1(&names, &has, cbasn1.Tag(1).ContextSpecific().Constructed()) && has {
		for !names.Empty() {
			var name cryptobyte.String
			var tag cbasn1.Tag
			if !names.ReadAnyASN1(&name, &tag) {
				break
			}
			if tag == cbasn1.Tag(4).ContextSpecific().Constructed() {
				var dn cryptobyte.String
				if name.ReadASN1Element(&dn, cbasn1.SEQUENCE) {
					dirName = []byte(dn)
				}
				break
			}
		}
	}
	if akid.ReadOptionalASN1(&sn, &has, cbasn1.Tag(2).ContextSpecific()) && has && len(sn) > 0 {
		serial = new(big.Int).SetBytes(sn)
		if sn[0]&0x80 != 0 {
			serial.Sub(serial, new(big.Int).Lsh(big.NewInt(1), uint(8*len(sn))))
		}
	}
	return keyID, dirName, serial
}

// nameEqual is X509_NAME_cmp(a, b) == 0 for DER names: equal in their canonical forms.
func nameEqual(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	ca, ok := canonName(a)
	if !ok {
		return false
	}
	cb, ok := canonName(b)
	return ok && ca == cb
}

// canonName is x509_name_canon: the name with each string in UTF-8, its ASCII letters lowercased,
// its spaces trimmed and runs of them one, and each RDN's attributes in DER order; ok is false when
// a string does not convert.
func canonName(der []byte) (string, bool) {
	in := cryptobyte.String(der)
	var rdns cryptobyte.String
	if !in.ReadASN1(&rdns, cbasn1.SEQUENCE) {
		return "", false
	}
	var out cryptobyte.Builder
	for !rdns.Empty() {
		var set cryptobyte.String
		if !rdns.ReadASN1(&set, cbasn1.SET) {
			return "", false
		}
		var entries [][]byte
		for !set.Empty() {
			var atv, oid, value cryptobyte.String
			var tag cbasn1.Tag
			if !set.ReadASN1(&atv, cbasn1.SEQUENCE) || !atv.ReadASN1Element(&oid, cbasn1.OBJECT_IDENTIFIER) || !atv.ReadAnyASN1(&value, &tag) {
				return "", false
			}
			v, ok := canonString(tag, value)
			if !ok {
				return "", false
			}
			if v != nil {
				tag = cbasn1.UTF8String
				value = v
			}
			var e cryptobyte.Builder
			e.AddASN1(cbasn1.SEQUENCE, func(e *cryptobyte.Builder) {
				e.AddBytes(oid)
				e.AddASN1(tag, func(e *cryptobyte.Builder) { e.AddBytes(value) })
			})
			entries = append(entries, e.BytesOrPanic())
		}
		if len(entries) == 0 {
			continue
		}
		slices.SortFunc(entries, bytes.Compare)
		out.AddASN1(cbasn1.SET, func(b *cryptobyte.Builder) {
			for _, e := range entries {
				b.AddBytes(e)
			}
		})
	}
	b, err := out.Bytes()
	return string(b), err == nil
}

// canonString is asn1_string_canon: a string type's value in canonical form, or nil for a type
// compared as it is.
func canonString(tag cbasn1.Tag, v []byte) ([]byte, bool) {
	var runes []rune
	switch tag {
	case cbasn1.UTF8String:
		if !utf8.Valid(v) {
			return nil, false
		}
		runes = []rune(string(v))
	case cbasn1.PrintableString, cbasn1.T61String, cbasn1.IA5String, cbasn1.Tag(26):
		for _, b := range v {
			runes = append(runes, rune(b))
		}
	case cbasn1.Tag(30):
		if len(v)%2 != 0 {
			return nil, false
		}
		for i := 0; i < len(v); i += 2 {
			runes = append(runes, rune(binary.BigEndian.Uint16(v[i:])))
		}
	case cbasn1.Tag(28):
		if len(v)%4 != 0 {
			return nil, false
		}
		for i := 0; i < len(v); i += 4 {
			runes = append(runes, rune(binary.BigEndian.Uint32(v[i:])))
		}
	default:
		return nil, true
	}
	var u []byte
	for _, c := range runes {
		if c > utf8.MaxRune || c >= 0xd800 && c <= 0xdfff {
			return nil, false
		}
		u = utf8.AppendRune(u, c)
	}
	isSpace := func(b byte) bool { return b == ' ' || b >= '\t' && b <= '\r' }
	for len(u) > 0 && isSpace(u[0]) {
		u = u[1:]
	}
	for len(u) > 0 && isSpace(u[len(u)-1]) {
		u = u[:len(u)-1]
	}
	out := []byte{}
	for i := 0; i < len(u); {
		switch c := u[i]; {
		case isSpace(c):
			out = append(out, ' ')
			for i < len(u) && isSpace(u[i]) {
				i++
			}
		case c >= 'A' && c <= 'Z':
			out = append(out, c+'a'-'A')
			i++
		default:
			out = append(out, c)
			i++
		}
	}
	return out, true
}

// certStore is an X509_STORE: the CA certificates and CRLs a context verifies with.
type certStore struct {
	certs []*x509.Certificate
	crls  []*x509.RevocationList
	// roots marks node's root store, which contexts share and copy before adding to it.
	roots bool
}

// addCert is X509_STORE_add_cert, which keeps one of each certificate.
func (s *certStore) addCert(c *x509.Certificate) {
	for _, have := range s.certs {
		if bytes.Equal(have.Raw, c.Raw) {
			return
		}
	}
	s.certs = append(s.certs, c)
}

func (s *certStore) addCRL(crl *x509.RevocationList) {
	for _, have := range s.crls {
		if bytes.Equal(have.Raw, crl.Raw) {
			return
		}
	}
	s.crls = append(s.crls, crl)
}

// issuer is X509_STORE_CTX_get1_issuer: the first certificate of the store that likely issued c and
// is valid now, else the one of those that expired last.
func (s *certStore) issuer(c *x509.Certificate, now time.Time) *x509.Certificate {
	var expired *x509.Certificate
	for _, ca := range s.certs {
		if !likelyIssued(ca, c) {
			continue
		}
		if !now.Before(ca.NotBefore) && !now.After(ca.NotAfter) {
			return ca
		}
		if expired == nil || ca.NotAfter.After(expired.NotAfter) {
			expired = ca
		}
	}
	return expired
}

// The signature algorithms of OpenSSL 3.0's sigalg_lookup_tbl, in its order: the TLS 1.3 name
// (none for some), the key type and the hash.
var sigalgTable = []struct{ name, sig, hash string }{
	{"ecdsa_secp256r1_sha256", "EC", "sha256"},
	{"ecdsa_secp384r1_sha384", "EC", "sha384"},
	{"ecdsa_secp521r1_sha512", "EC", "sha512"},
	{"ed25519", "ED25519", ""},
	{"ed448", "ED448", ""},
	{"", "EC", "sha224"},
	{"", "EC", "sha1"},
	{"rsa_pss_rsae_sha256", "RSA-PSS", "sha256"},
	{"rsa_pss_rsae_sha384", "RSA-PSS", "sha384"},
	{"rsa_pss_rsae_sha512", "RSA-PSS", "sha512"},
	{"rsa_pss_pss_sha256", "RSA-PSS", "sha256"},
	{"rsa_pss_pss_sha384", "RSA-PSS", "sha384"},
	{"rsa_pss_pss_sha512", "RSA-PSS", "sha512"},
	{"rsa_pkcs1_sha256", "RSA", "sha256"},
	{"rsa_pkcs1_sha384", "RSA", "sha384"},
	{"rsa_pkcs1_sha512", "RSA", "sha512"},
	{"rsa_pkcs1_sha224", "RSA", "sha224"},
	{"rsa_pkcs1_sha1", "RSA", "sha1"},
	{"", "DSA", "sha256"},
	{"", "DSA", "sha384"},
	{"", "DSA", "sha512"},
	{"", "DSA", "sha224"},
	{"", "DSA", "sha1"},
}

// digestNames are the digests of sigalgTable by their short and long names (OBJ_sn2nid and
// OBJ_ln2nid); other digests are in no entry.
var digestNames = map[string]string{
	"SHA1": "sha1", "sha1": "sha1", "SHA224": "sha224", "sha224": "sha224", "SHA256": "sha256",
	"sha256": "sha256", "SHA384": "sha384", "sha384": "sha384", "SHA512": "sha512", "sha512": "sha512",
}

// sigalgsList is SSL_CTX_set1_sigalgs_list's parse of a list (sig_cb): the entries' indexes in
// sigalgTable, or false when OpenSSL refuses it. An entry, spaces around it dropped, is a TLS 1.3
// name, or SIG+HASH in either order with SIG one of RSA, RSA-PSS, PSS, DSA and ECDSA.
func sigalgsList(list string) ([]int, bool) {
	var out []int
	for _, e := range strings.Split(list, ":") {
		e = strings.Trim(e, " \t\n\v\f\r")
		if e == "" || len(e) > 39 {
			return nil, false
		}
		i := -1
		if s, h, ok := strings.Cut(e, "+"); !ok {
			i = slices.IndexFunc(sigalgTable, func(a struct{ name, sig, hash string }) bool { return a.name != "" && a.name == e })
		} else if h != "" {
			var sig, hash string
			for _, part := range []string{s, h} {
				switch part {
				case "RSA":
					sig = "RSA"
				case "RSA-PSS", "PSS":
					sig = "RSA-PSS"
				case "DSA":
					sig = "DSA"
				case "ECDSA":
					sig = "EC"
				default:
					hash = digestNames[part]
				}
			}
			if sig != "" && hash != "" {
				i = slices.IndexFunc(sigalgTable, func(a struct{ name, sig, hash string }) bool { return a.sig == sig && a.hash == hash })
			}
		}
		if i < 0 || slices.Contains(out, i) {
			return nil, false
		}
		out = append(out, i)
	}
	return out, true
}
