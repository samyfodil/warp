// Package certobj gives an X.509 certificate to JS as node does: X509ToObject's object
// (getPeerCertificate, X509Certificate.toLegacy) and the strings its fields are printed as.
package certobj

import (
	"bytes"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// NameKeys are OpenSSL's short names for the attribute types of a distinguished name.
var NameKeys = map[string]string{
	"2.5.4.3": "CN", "2.5.4.6": "C", "2.5.4.7": "L", "2.5.4.8": "ST", "2.5.4.10": "O", "2.5.4.11": "OU",
	"2.5.4.5": "serialNumber", "2.5.4.9": "street", "2.5.4.17": "postalCode", "2.5.4.4": "SN",
	"2.5.4.42": "GN", "2.5.4.12": "title", "2.5.4.46": "dnQualifier", "2.5.4.65": "pseudonym",
	"2.5.4.15": "businessCategory", "2.5.4.97": "organizationIdentifier", "2.5.4.43": "initials",
	"2.5.4.44": "generationQualifier", "2.5.4.41": "name", "2.5.4.13": "description",
	"1.2.840.113549.1.9.1":       "emailAddress",
	"0.9.2342.19200300.100.1.25": "DC", "0.9.2342.19200300.100.1.1": "UID",
	"1.3.6.1.4.1.311.60.2.1.3": "jurisdictionC", "1.3.6.1.4.1.311.60.2.1.2": "jurisdictionST",
	"1.3.6.1.4.1.311.60.2.1.1": "jurisdictionL",
}

// NameObject is GetX509NameObject: a null-prototype object of the name's attributes by short name,
// an array where a type repeats.
func NameObject(r *js.Runtime, n pkix.Name) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrototype(null); err != nil {
		return js.Value{}, err
	}
	vals := map[string][]string{}
	var order []string
	for _, a := range n.Names {
		key, ok := NameKeys[a.Type.String()]
		if !ok {
			key = a.Type.String()
		}
		if _, seen := vals[key]; !seen {
			order = append(order, key)
		}
		vals[key] = append(vals[key], fmt.Sprint(a.Value))
	}
	for _, k := range order {
		var v any = vals[k][0]
		if len(vals[k]) > 1 {
			v = vals[k]
		}
		if err := o.Set(k, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// AltNames is GetSubjectAltNameString: "DNS:a, IP Address:1.2.3.4, email:x, URI:y".
func AltNames(c *x509.Certificate) (string, bool) {
	var parts []string
	for _, d := range c.DNSNames {
		parts = append(parts, "DNS:"+d)
	}
	for _, e := range c.EmailAddresses {
		parts = append(parts, "email:"+e)
	}
	for _, ip := range c.IPAddresses {
		parts = append(parts, "IP Address:"+ipString(ip))
	}
	for _, u := range c.URIs {
		parts = append(parts, "URI:"+u.String())
	}
	return strings.Join(parts, ", "), len(parts) > 0
}

// ipString is an address as node prints one in a certificate: dotted for IPv4, eight full
// lower-case groups for IPv6.
func ipString(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	var groups []string
	for i := 0; i+1 < len(ip); i += 2 {
		groups = append(groups, strconv.FormatUint(uint64(ip[i])<<8|uint64(ip[i+1]), 16))
	}
	return strings.ToUpper(strings.Join(groups, ":"))
}

// InfoAccess is GetInfoAccessString: each access description on its line.
func InfoAccess(c *x509.Certificate) (string, bool) {
	var b strings.Builder
	for _, u := range c.OCSPServer {
		b.WriteString("OCSP - URI:" + u + "\n")
	}
	for _, u := range c.IssuingCertificateURL {
		b.WriteString("CA Issuers - URI:" + u + "\n")
	}
	return b.String(), b.Len() > 0
}

// SerialHex is BN_bn2hex of a serial number, as node prints one: whole bytes in upper case, "0"
// for zero, and a minus for a negative one.
func SerialHex(n *big.Int) string {
	if n.Sign() == 0 {
		return "0"
	}
	s := strings.ToUpper(hex.EncodeToString(new(big.Int).Abs(n).Bytes()))
	if n.Sign() < 0 {
		return "-" + s
	}
	return s
}

func ColonHex(b []byte) string {
	var s strings.Builder
	for i, c := range b {
		if i > 0 {
			s.WriteByte(':')
		}
		fmt.Fprintf(&s, "%02X", c)
	}
	return s.String()
}

// ASN1Time is ASN1_TIME_print: "Jan  2 03:04:05 2025 GMT".
func ASN1Time(t time.Time) string {
	return t.UTC().Format("Jan _2 15:04:05 2006 GMT")
}

// nistNames are EC_curve_nid2nist's names, by the curves' short names.
var nistNames = map[string]string{
	"sect163r2": "B-163", "sect233r1": "B-233", "sect283r1": "B-283", "sect409r1": "B-409", "sect571r1": "B-571",
	"sect163k1": "K-163", "sect233k1": "K-233", "sect283k1": "K-283", "sect409k1": "K-409", "sect571k1": "K-571",
	"prime192v1": "P-192", "secp224r1": "P-224", "prime256v1": "P-256", "secp384r1": "P-384", "secp521r1": "P-521",
}

// Object is X509ToObject.
func Object(r *js.Runtime, c *x509.Certificate) (js.Value, error) {
	return ObjectMissing(r, c, Missing{})
}

// Missing is what OpenSSL fails to compute of a certificate for X509ToObject, which it then leaves
// out: under fips=yes no provider answers a digest, nor exports a key to its legacy form, save
// what OpenSSL computed before and kept.
type Missing struct {
	CA        bool // X509_check_ca's extensions' cache, computed now and failing
	PublicKey bool // the legacy form of the certificate's key
	SHA1      bool // X509_digest's SHA-1, none cached
	SHA2      bool // the SHA-256 and SHA-512 fingerprints
}

// ObjectMissing is X509ToObject of c with what m says OpenSSL fails to compute.
func ObjectMissing(r *js.Runtime, c *x509.Certificate, m Missing) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	subject, err := NameObject(r, c.Subject)
	if err != nil {
		return js.Value{}, err
	}
	issuer, err := NameObject(r, c.Issuer)
	if err != nil {
		return js.Value{}, err
	}
	sum1, sum256, sum512 := sha1.Sum(c.Raw), sha256.Sum256(c.Raw), sha512.Sum512(c.Raw)
	raw, err := buffer.WrapBytes(r, append([]byte(nil), c.Raw...))
	if err != nil {
		return js.Value{}, err
	}
	props := []struct {
		k string
		v any
	}{{"subject", subject}, {"issuer", issuer}}
	if s, ok := AltNames(c); ok {
		props = append(props, struct {
			k string
			v any
		}{"subjectaltname", s})
	}
	if s, ok := InfoAccess(c); ok {
		props = append(props, struct {
			k string
			v any
		}{"infoAccess", s})
	}
	props = append(props, struct {
		k string
		v any
	}{"ca", c.BasicConstraintsValid && c.IsCA && !m.CA})
	// X509_get0_pubkey: the key as OpenSSL reads it, none when it does not.
	var key any
	if !m.PublicKey {
		key, _ = ossl.PUBKEY(c.RawSubjectPublicKeyInfo)
	}
	if p, ok := key.(*ossl.RSAPSSPublicKey); ok {
		key = p.Key
	}
	switch k := key.(type) {
	case *rsa.PublicKey:
		spki, ok := ossl.RSAPUBKEY(c.RawSubjectPublicKeyInfo)
		if !ok {
			return js.Value{}, errors.New("certobj: no RSA key")
		}
		pub, err := buffer.WrapBytes(r, spki)
		if err != nil {
			return js.Value{}, err
		}
		props = append(props, []struct {
			k string
			v any
		}{{"modulus", strings.ToUpper(k.N.Text(16))}, {"bits", k.N.BitLen()},
			{"exponent", "0x" + strconv.FormatInt(int64(k.E), 16)}, {"pubkey", pub}}...)
	case *ossl.ECPublicKey:
		// The order's bits (GetECGroupBits), the point in the key's form (GetECPubKey), and for a
		// named curve its short and NIST names, undefined for none. An SM2 key is no EVP_PKEY_EC.
		if k.SM2 {
			break
		}
		c := k.Group.Curve
		pub, err := buffer.WrapBytes(r, c.Encode(k.Point, k.Form))
		if err != nil {
			return js.Value{}, err
		}
		props = append(props, []struct {
			k string
			v any
		}{{"bits", c.N.BitLen()}, {"pubkey", pub}}...)
		if c.NID != 0 {
			var nist any = js.Value{}
			if n, ok := nistNames[c.Name]; ok {
				nist = n
			}
			props = append(props, []struct {
				k string
				v any
			}{{"asn1Curve", c.Name}, {"nistCurve", nist}}...)
		}
	}
	props = append(props, []struct {
		k string
		v any
	}{{"valid_from", ASN1Time(c.NotBefore)}, {"valid_to", ASN1Time(c.NotAfter)}}...)
	if !m.SHA1 {
		props = append(props, struct {
			k string
			v any
		}{"fingerprint", ColonHex(sum1[:])})
	}
	if !m.SHA2 {
		props = append(props, []struct {
			k string
			v any
		}{{"fingerprint256", ColonHex(sum256[:])}, {"fingerprint512", ColonHex(sum512[:])}}...)
	}
	if usages := ExtKeyUsages(c); usages != nil {
		props = append(props, struct {
			k string
			v any
		}{"ext_key_usage", usages})
	}
	props = append(props, []struct {
		k string
		v any
	}{{"serialNumber", SerialHex(c.SerialNumber)}, {"raw", raw}}...)
	for _, p := range props {
		if err := o.Set(p.k, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

var extKeyUsageOIDs = map[x509.ExtKeyUsage]string{
	x509.ExtKeyUsageAny: "2.5.29.37.0", x509.ExtKeyUsageServerAuth: "1.3.6.1.5.5.7.3.1",
	x509.ExtKeyUsageClientAuth: "1.3.6.1.5.5.7.3.2", x509.ExtKeyUsageCodeSigning: "1.3.6.1.5.5.7.3.3",
	x509.ExtKeyUsageEmailProtection: "1.3.6.1.5.5.7.3.4", x509.ExtKeyUsageIPSECEndSystem: "1.3.6.1.5.5.7.3.5",
	x509.ExtKeyUsageIPSECTunnel: "1.3.6.1.5.5.7.3.6", x509.ExtKeyUsageIPSECUser: "1.3.6.1.5.5.7.3.7",
	x509.ExtKeyUsageTimeStamping: "1.3.6.1.5.5.7.3.8", x509.ExtKeyUsageOCSPSigning: "1.3.6.1.5.5.7.3.9",
	x509.ExtKeyUsageMicrosoftServerGatedCrypto: "1.3.6.1.4.1.311.10.3.3",
	x509.ExtKeyUsageNetscapeServerGatedCrypto:  "2.16.840.1.113730.4.1",
}

// ExtKeyUsages is GetKeyUsage: the extended key usages' OIDs, nil without the extension.
func ExtKeyUsages(c *x509.Certificate) []string {
	present := false
	for _, e := range c.Extensions {
		if e.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 37}) {
			present = true
		}
	}
	if !present {
		return nil
	}
	out := []string{}
	for _, u := range c.ExtKeyUsage {
		if oid, ok := extKeyUsageOIDs[u]; ok {
			out = append(out, oid)
		}
	}
	for _, oid := range c.UnknownExtKeyUsage {
		out = append(out, oid.String())
	}
	return out
}

// PeerObject is getPeerCertificate(detailed): the leaf's object, and with detailed each
// certificate's issuerCertificate up the chain, from the certificates the peer sent and then from
// store (a self-signed root's being itself).
func PeerObject(r *js.Runtime, chain, store []*x509.Certificate, detailed bool) (js.Value, error) {
	if len(chain) == 0 {
		return js.Value{}, nil
	}
	leaf, err := Object(r, chain[0])
	if err != nil || !detailed {
		return leaf, err
	}
	prev, prevCert := leaf, chain[0]
	rest := chain[1:]
	for !selfIssued(prevCert) {
		c, i := issuerOf(prevCert, rest)
		if c != nil {
			rest = append(rest[:i:i], rest[i+1:]...)
		} else if c, _ = issuerOf(prevCert, store); c == nil {
			break
		}
		o, err := Object(r, c)
		if err != nil {
			return js.Value{}, err
		}
		if err := prev.Set("issuerCertificate", o); err != nil {
			return js.Value{}, err
		}
		prev, prevCert = o, c
	}
	if selfIssued(prevCert) {
		return leaf, prev.Set("issuerCertificate", prev)
	}
	return leaf, nil
}

func selfIssued(c *x509.Certificate) bool { return bytes.Equal(c.RawIssuer, c.RawSubject) }

func issuerOf(c *x509.Certificate, certs []*x509.Certificate) (*x509.Certificate, int) {
	for i, p := range certs {
		if bytes.Equal(c.RawIssuer, p.RawSubject) && c.CheckSignatureFrom(p) == nil {
			return p, i
		}
	}
	return nil, -1
}
