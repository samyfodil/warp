package crypto

import (
	"bytes"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/certobj"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
	"github.com/samyfodil/warp/nodejs/require"
)

// The crypto binding's X509Certificate (src/crypto/crypto_x509.cc), which node's
// lib/internal/crypto/x509.js wraps: a parsed certificate and what can be asked of it.

// X509_CHECK_FLAG_*, as OpenSSL numbers them.
const (
	checkAlwaysSubject      = 0x1
	checkNoWildcards        = 0x2
	checkNoPartialWildcards = 0x4
	checkMultiLabel         = 0x8
	checkSingleLabelSubdom  = 0x10
	checkNeverSubject       = 0x20
)

type x509Handle struct {
	cert *x509.Certificate
	// issuers is the chain it came with, read by position as node's X509Certificate does: the first
	// is getIssuerCert's, whose own issuers are the rest.
	issuers []*x509.Certificate
	cache   certCache
}

// certCache is what OpenSSL computes of an X509 once and keeps: its extensions' cache
// (ossl_x509v3_cache_extensions), with the SHA-1 digest X509_digest then reads, and the legacy
// key of its public key's EVP_PKEY, which the KeyObjects of publicKey share.
type certCache struct {
	mu     sync.Mutex
	set    bool
	noSHA1 bool
	key    legacyKey
}

// extensions is ossl_x509v3_cache_extensions: computed the first time, which fails when no provider
// answers its SHA-1 digest (fips=yes), and then kept without the digest, which fails no more.
func (c *certCache) extensions(fips bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.set {
		return true
	}
	c.set, c.noSHA1 = true, fips
	return !fips
}

// sha1 is whether the extensions' cache holds the SHA-1 digest X509_digest takes from it.
func (c *certCache) sha1() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.set && !c.noSHA1
}

// Clone is X509Certificate's TransferData: the copy holds the same certificate.
func (h *x509Handle) Clone(r *js.Runtime) (js.Value, error) {
	if r.Data(x509ProtoKey{}) == nil {
		if _, err := builtin.Binding(r, "crypto"); err != nil {
			return js.Value{}, err
		}
	}
	return r.NewHostObject(r.Data(x509ProtoKey{}).(js.Value), h)
}

type (
	bindingKey   struct{}
	x509ProtoKey struct{} // the X509Certificate handles' prototype, for the clones made in a runtime
)

// moduleBinding is the crypto module's binding, made when the module loads.
func moduleBinding(r *js.Runtime) (*binding, error) {
	if b, ok := r.Data(bindingKey{}).(*binding); ok {
		return b, nil
	}
	if _, err := require.Require(r, ModuleName); err != nil {
		return nil, err
	}
	b, ok := r.Data(bindingKey{}).(*binding)
	if !ok {
		return nil, nerrors.Throw(r.NewError("Error", "the crypto module did not load"))
	}
	return b, nil
}

// printName is X509_NAME_print_ex with node's multiline flags: each attribute on its line, short
// names, values escaped as RFC 2253 escapes them.
func printName(n pkix.Name) string {
	var lines []string
	for _, a := range n.Names {
		key, ok := nameKeys[a.Type.String()]
		if !ok {
			key = a.Type.String()
		}
		lines = append(lines, key+"="+escape2253(fmt.Sprint(a.Value)))
	}
	return strings.Join(lines, "\n")
}

// nameKeys are OpenSSL's short names (certobj's table).
var nameKeys = certobj.NameKeys

func escape2253(s string) string {
	var b strings.Builder
	for i, c := range s {
		switch {
		case strings.ContainsRune(",+\"\\<>;", c):
			b.WriteByte('\\')
			b.WriteRune(c)
		case i == 0 && (c == '#' || c == ' '):
			b.WriteByte('\\')
			b.WriteRune(c)
		case i == len(s)-1 && c == ' ':
			b.WriteString("\\ ")
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%02X", c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// matchHost is X509_check_host's comparison of one certificate name with host.
func matchHost(pattern, host string, flags int) bool {
	pattern, host = strings.ToLower(pattern), strings.ToLower(strings.TrimSuffix(host, "."))
	pattern = strings.TrimSuffix(pattern, ".")
	if flags&checkSingleLabelSubdom != 0 && strings.HasPrefix(pattern, ".") {
		return strings.HasSuffix(host, pattern) && !strings.Contains(strings.TrimSuffix(host, pattern), ".")
	}
	if pattern == host {
		return true
	}
	star := strings.IndexByte(pattern, '*')
	if star < 0 || flags&checkNoWildcards != 0 {
		return false
	}
	labels := strings.Split(pattern, ".")
	if len(labels) < 3 || !strings.Contains(labels[0], "*") || strings.Contains(strings.Join(labels[1:], "."), "*") {
		return false
	}
	first := labels[0]
	if first != "*" && (flags&checkNoPartialWildcards != 0 || strings.HasPrefix(first, "xn--")) {
		return false
	}
	suffix := "." + strings.Join(labels[1:], ".")
	if !strings.HasSuffix(host, suffix) {
		return false
	}
	head := strings.TrimSuffix(host, suffix)
	if head == "" || strings.HasPrefix(head, "xn--") && first != "*" {
		return false
	}
	if strings.Contains(head, ".") && flags&checkMultiLabel == 0 {
		return false
	}
	pre, post := first[:strings.IndexByte(first, '*')], first[strings.IndexByte(first, '*')+1:]
	return len(head) >= len(pre)+len(post) && strings.HasPrefix(head, pre) && strings.HasSuffix(head, post)
}

func subjectValues(n pkix.Name, oid string) []string {
	var out []string
	for _, a := range n.Names {
		if a.Type.String() == oid {
			out = append(out, fmt.Sprint(a.Value))
		}
	}
	return out
}

// unguardedX509 are the X509Certificate handle's methods that do not run under
// ClearErrorOnReturn, as ncrypto's X509View methods the others call do.
var unguardedX509 = map[string]bool{
	"fingerprint": true, "fingerprint256": true, "fingerprint512": true, "validFromDate": true,
	"validToDate": true, "getIssuerCert": true,
}

// x509Extend adds parseX509, the X509Certificate class and the X509_CHECK_FLAG_ constants to the
// crypto binding.
func x509Extend(r *js.Runtime, o js.Value) error {
	ctor, err := r.NewAPIConstructor("X509Certificate", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Illegal constructor"))
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	r.SetData(x509ProtoKey{}, proto)
	newHandle := func(h *x509Handle) (js.Value, error) { return r.NewHostObject(proto, h) }
	self := func(this js.Value) (*x509Handle, error) {
		if d, ok := r.HostData(this); ok {
			if h, ok := d.(*x509Handle); ok {
				return h, nil
			}
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	method := func(f func(h *x509Handle, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			h, err := self(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return f(h, call)
		}
	}
	str := func(f func(c *x509.Certificate) (string, bool)) js.Func {
		return method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			s, ok := f(h.cert)
			if !ok {
				return js.Value{}, nil
			}
			return r.ToValue(s)
		})
	}
	fips := func() bool { return defaultProperties(r).FIPS() }
	// X509_digest failing to fetch its digest leaves the fetch's error.
	noDigest := func() (js.Value, error) {
		errorQueue(r).leave(mdFetchFailed)
		return js.Value{}, nil
	}
	keyOf := func(v js.Value) (*keyData, error) {
		if d, ok := r.HostData(v); ok {
			if k, ok := d.(*keyData); ok {
				return k, nil
			}
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Invalid key handle"))
	}
	fns := map[string]js.Func{
		"subject":        str(func(c *x509.Certificate) (string, bool) { return printName(c.Subject), true }),
		"issuer":         str(func(c *x509.Certificate) (string, bool) { return printName(c.Issuer), true }),
		"subjectAltName": str(certobj.AltNames),
		"infoAccess":     str(certobj.InfoAccess),
		"validFrom":      str(func(c *x509.Certificate) (string, bool) { return certobj.ASN1Time(c.NotBefore), true }),
		"validTo":        str(func(c *x509.Certificate) (string, bool) { return certobj.ASN1Time(c.NotAfter), true }),
		// X509_digest, whose fetch fails under fips=yes: SHA-1's digest comes from the extensions'
		// cache when it holds it.
		"fingerprint": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			if fips() && !h.cache.sha1() {
				return noDigest()
			}
			s := sha1.Sum(h.cert.Raw)
			return r.ToValue(certobj.ColonHex(s[:]))
		}),
		"fingerprint256": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			if fips() {
				return noDigest()
			}
			s := sha256.Sum256(h.cert.Raw)
			return r.ToValue(certobj.ColonHex(s[:]))
		}),
		"fingerprint512": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			if fips() {
				return noDigest()
			}
			s := sha512.Sum512(h.cert.Raw)
			return r.ToValue(certobj.ColonHex(s[:]))
		}),
		"serialNumber": str(func(c *x509.Certificate) (string, bool) {
			return certobj.SerialHex(c.SerialNumber), true
		}),
		"pem": str(func(c *x509.Certificate) (string, bool) {
			return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})), true
		}),
		"validFromDate": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) { return r.NewDate(h.cert.NotBefore) }),
		"validToDate":   method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) { return r.NewDate(h.cert.NotAfter) }),
		"keyUsage": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			u := certobj.ExtKeyUsages(h.cert)
			if u == nil {
				return js.Value{}, nil
			}
			return r.ToValue(u)
		}),
		"raw": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			return buffer.WrapBytes(r, append([]byte(nil), h.cert.Raw...))
		}),
		"publicKey": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			b, err := moduleBinding(r)
			if err != nil {
				return js.Value{}, err
			}
			k, err := certPublicKey(h.cert)
			if err != nil {
				return js.Value{}, b.throw(err)
			}
			k.legacy.Store(&h.cache.key)
			return b.newHandle(k)
		}),
		"checkCA": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			return r.ToValue(h.cache.extensions(fips()) && h.cert.BasicConstraintsValid && h.cert.IsCA)
		}),
		"checkHost": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			host := call.Argument(0).String()
			flags, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			names := h.cert.DNSNames
			if (len(names) == 0 || flags&checkAlwaysSubject != 0) && flags&checkNeverSubject == 0 {
				cns := subjectValues(h.cert.Subject, "2.5.4.3")
				if len(cns) > 0 {
					names = append(append([]string(nil), names...), cns[len(cns)-1])
				}
			}
			for _, n := range names {
				if matchHost(n, host, int(flags)) {
					return r.ToValue(n)
				}
			}
			return js.Value{}, nil
		}),
		"checkEmail": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			email := call.Argument(0).String()
			flags, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			names := h.cert.EmailAddresses
			if (len(names) == 0 || flags&checkAlwaysSubject != 0) && flags&checkNeverSubject == 0 {
				names = append(append([]string(nil), names...), subjectValues(h.cert.Subject, "1.2.840.113549.1.9.1")...)
			}
			for _, n := range names {
				at, eat := strings.LastIndexByte(n, '@'), strings.LastIndexByte(email, '@')
				if at >= 0 && eat >= 0 && n[:at] == email[:eat] && strings.EqualFold(n[at:], email[eat:]) {
					return r.ToValue(n)
				}
			}
			return js.Value{}, nil
		}),
		"checkIP": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			ip := net.ParseIP(call.Argument(0).String())
			if ip == nil {
				return js.Value{}, nil
			}
			for _, a := range h.cert.IPAddresses {
				if a.Equal(ip) {
					return r.ToValue(call.Argument(0).String())
				}
			}
			return js.Value{}, nil
		}),
		"checkIssued": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			other, err := self(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			// x509_likely_issued: the names, then the issuer's extensions cached, then the subject's.
			if !bytes.Equal(h.cert.RawIssuer, other.cert.RawSubject) {
				return r.ToValue(false)
			}
			if f := fips(); !other.cache.extensions(f) || !h.cache.extensions(f) {
				return r.ToValue(false)
			}
			ok := len(h.cert.AuthorityKeyId) == 0 || len(other.cert.SubjectKeyId) == 0 ||
				bytes.Equal(h.cert.AuthorityKeyId, other.cert.SubjectKeyId)
			return r.ToValue(ok)
		}),
		"checkPrivateKey": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			k, err := keyOf(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			if k.kind() != "private" || fips() {
				return r.ToValue(false)
			}
			// X509_check_private_key: EVP_PKEY_eq of the certificate's key and k, which under
			// fips=yes finds no provider to compare them in.
			pub, err := certPublicKey(h.cert)
			return r.ToValue(err == nil && publicKeysEqual(pub.pub, k.pub))
		}),
		"verify": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			k, err := keyOf(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			b, err := moduleBinding(r)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(x509Verify(h.cert, k, b.q.P))
		}),
		"toLegacy": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			// X509ToObject: ca by X509_check_ca, the RSA or EC key's fields off its legacy key,
			// and the fingerprints by X509_digest.
			f := fips()
			m := certobj.Missing{CA: !h.cache.extensions(f), SHA2: f}
			m.SHA1 = f && !h.cache.sha1()
			key, _ := ossl.PUBKEY(h.cert.RawSubjectPublicKeyInfo)
			switch k := key.(type) {
			case *rsa.PublicKey, *ossl.RSAPSSPublicKey:
				m.PublicKey = !h.cache.key.form(f)
			case *ossl.ECPublicKey:
				m.PublicKey = !k.SM2 && !h.cache.key.form(f)
			}
			return certobj.ObjectMissing(r, h.cert, m)
		}),
		"getIssuerCert": method(func(h *x509Handle, call js.FunctionCall) (js.Value, error) {
			if len(h.issuers) == 0 {
				return js.Value{}, nil
			}
			return newHandle(&x509Handle{cert: h.issuers[0], issuers: h.issuers[1:]})
		}),
	}
	for name := range fns {
		if !unguardedX509[name] {
			Guarded(r, fns, name)
		}
	}
	for name, f := range fns {
		if err := goutil.SetFunc(r, proto, name, f); err != nil {
			return err
		}
	}
	err = goutil.SetFunc(r, o, "parseX509", func(call js.FunctionCall) (js.Value, error) {
		data, ok := r.Bytes(call.Argument(0))
		if !ok {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "The \"buffer\" argument must be a buffer"))
		}
		ClearErrors(r) // X509Pointer::Parse runs under ClearErrorOnReturn
		c, err := ossl.ParseX509(data)
		if err != nil {
			// The error queue is cleared on return, so node reports the first error alone.
			e, ok := err.(*ossl.Error)
			if !ok || len(e.Errors()) == 0 {
				return js.Value{}, err
			}
			o, err := OpenSSLError(r, e.Errors()[:1])
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, r.Throw(o)
		}
		return newHandle(&x509Handle{cert: c})
	})
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		v    int
	}{{"X509_CHECK_FLAG_ALWAYS_CHECK_SUBJECT", checkAlwaysSubject}, {"X509_CHECK_FLAG_NEVER_CHECK_SUBJECT", checkNeverSubject},
		{"X509_CHECK_FLAG_NO_WILDCARDS", checkNoWildcards}, {"X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS", checkNoPartialWildcards},
		{"X509_CHECK_FLAG_MULTI_LABEL_WILDCARDS", checkMultiLabel}, {"X509_CHECK_FLAG_SINGLE_LABEL_SUBDOMAINS", checkSingleLabelSubdom}} {
		if err := o.Set(f.name, f.v); err != nil {
			return err
		}
	}
	return o.Set("X509Certificate", ctor)
}

// NewX509Handle is a native X509Certificate for c with the issuer chain it came with, for the TLS
// binding's peer certificates.
func NewX509Handle(r *js.Runtime, c *x509.Certificate, issuers []*x509.Certificate) (js.Value, error) {
	b, err := builtinCrypto(r)
	if err != nil {
		return js.Value{}, err
	}
	parse, err := b.Get("parseX509")
	if err != nil {
		return js.Value{}, err
	}
	raw, err := buffer.WrapBytes(r, append([]byte(nil), c.Raw...))
	if err != nil {
		return js.Value{}, err
	}
	h, err := r.Call(parse, b, raw)
	if err != nil {
		return js.Value{}, err
	}
	if d, ok := r.HostData(h); ok {
		if xh, ok := d.(*x509Handle); ok {
			xh.issuers = issuers
		}
	}
	return h, nil
}

// certPublicKey is X509_get_pubkey: c's key as OpenSSL reads its SubjectPublicKeyInfo.
func certPublicKey(c *x509.Certificate) (*keyData, error) {
	return pubkeyGet(c.RawSubjectPublicKeyInfo)
}

// x509Verify is X509_verify: whether k signed c's TBSCertificate with the signature c holds, by the
// algorithm c names, under the providers p.
func x509Verify(c *x509.Certificate, k *keyData, p ossl.Providers) bool {
	alg, sig, ok := ossl.CertSignature(c.Raw)
	return ok && itemVerify(alg, sig, c.RawTBSCertificate, k, p) == nil
}
