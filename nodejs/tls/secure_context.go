package tls

import (
	"bytes"
	"crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	ncrypto "github.com/samyfodil/warp/nodejs/crypto"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// SecureContext (src/crypto/crypto_context.cc): what a TLS session is configured from, as node's
// SSL_CTX is, over Go's crypto/tls.

// The protocol versions, as OpenSSL numbers them (and Go).
const (
	tls1Version   = tls.VersionTLS10
	tls11Version  = tls.VersionTLS11
	tls12Version  = tls.VersionTLS12
	tls13Version  = tls.VersionTLS13
	maxSupported  = tls13Version
	opNoTLSv1     = 0x04000000
	opNoTLSv11    = 0x10000000
	opNoTLSv12    = 0x08000000
	opNoTLSv13    = 0x20000000
	opNoTicket    = 0x00004000
	ticketKeysLen = 48
)

//go:embed rootcerts.pem
var rootCertsPEM []byte

var (
	rootsOnce sync.Once
	rootPEMs  []string
	rootCerts []*x509.Certificate
)

// bundledRoots are node's bundled root certificates, each as PEM and parsed.
func bundledRoots() ([]string, []*x509.Certificate) {
	rootsOnce.Do(func() {
		rest := rootCertsPEM
		for {
			var b *pem.Block
			b, rest = pem.Decode(rest)
			if b == nil {
				break
			}
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				continue
			}
			rootPEMs = append(rootPEMs, string(pem.EncodeToMemory(b)))
			rootCerts = append(rootCerts, c)
		}
	})
	return rootPEMs, rootCerts
}

// BundledRootPool is a pool of node's bundled root certificates (tls.rootCertificates), which a
// client verifying a server by default trusts.
func BundledRootPool() *x509.CertPool {
	_, certs := bundledRoots()
	pool := x509.NewCertPool()
	for _, c := range certs {
		pool.AddCert(c)
	}
	return pool
}

// certSlot is one of OpenSSL's certificate slots (CERT_PKEY): a context holds a certificate, its
// chain and its key for each type of key, and a server picks among them.
type certSlot struct {
	cert  *x509.Certificate
	chain []*x509.Certificate
	key   crypto.PrivateKey
}

// slotTypes are the key types of the slots, in the order a server prefers them (OpenSSL's
// signature algorithm order). Go parses no RSA-PSS or Ed448 key, so those slots get a certificate
// but never its key.
var slotTypes = []string{"EC", "ED25519", "ED448", "RSA-PSS", "RSA", "DSA"}

type secureContext struct {
	minVer, maxVer uint16
	options        int64

	slots [6]certSlot
	// current is CERT's key: the slot the last certificate or key went in.
	current *certSlot
	// leaf and issuer are node's cert_ and issuer_, which getCertificate and getIssuer return.
	leaf, issuer *x509.Certificate

	// store is the context's X509_STORE, and own the copy of it this context adds to
	// (GetCertStoreOwnedByThisSecureContext), nil until it adds one.
	store, own *certStore
	// clientCAs are the CA names a server's certificate request lists (SSL_CTX_add_client_CA).
	clientCAs []*x509.Certificate
	partial   bool // setAllowPartialTrustChain: a CA certificate of the store anchors a chain

	ciphers      []uint16 // nil: Go's default
	curves       []tls.CurveID
	ticketKeys   [ticketKeysLen]byte
	sessionIDCtx []byte
	closed       bool
}

// slot is the slot of the key type t, or nil for a type OpenSSL has no slot for.
func (sc *secureContext) slot(t string) *certSlot {
	if i := slices.Index(slotTypes, t); i >= 0 && t != "" {
		return &sc.slots[i]
	}
	return nil
}

// ownedStore is GetCertStoreOwnedByThisSecureContext: the store the context adds CA certificates
// and CRLs to, the root store copied first.
func (sc *secureContext) ownedStore() *certStore {
	if sc.own == nil {
		if sc.store.roots {
			sc.store = &certStore{certs: slices.Clone(sc.store.certs)}
		}
		sc.own = sc.store
	}
	return sc.own
}

// addCA is X509_STORE_add_cert to the owned store and SSL_CTX_add_client_CA.
func (sc *secureContext) addCA(c *x509.Certificate) {
	sc.ownedStore().addCert(c)
	sc.clientCAs = append(sc.clientCAs, c)
}

// cryptoError throws node's error for the one error OpenSSL raised.
func cryptoError(r *js.Runtime, lib ossl.Lib, reason string) error {
	return throwOSSL(r, &ossl.Error{Lib: lib, Reason: reason}, "")
}

// errUnknownCertificateType and errKeyValuesMismatch are useCertificateChain's and usePrivateKey's
// failures, which each caller throws its own way.
var (
	errUnknownCertificateType = errors.New("unknown certificate type")
	errKeyValuesMismatch      = errors.New("key values mismatch")
)

// useCertificateChain is node's SSL_CTX_use_certificate_chain: c goes in its key type's slot, a
// key there that is not its own dropped (ssl_set_cert), extra is added to the slot's chain, and
// the issuer node keeps is the first of extra that issued c, else one of the store's.
func (sc *secureContext) useCertificateChain(c *x509.Certificate, extra []*x509.Certificate) error {
	s := sc.slot(keyType(c))
	if s == nil {
		return errUnknownCertificateType
	}
	if s.key != nil && !ossl.KeyMatches(c, s.key) {
		s.key = nil
	}
	s.cert = c
	sc.current = s
	var issuer *x509.Certificate
	for _, ca := range extra {
		s.chain = append(s.chain, ca)
		if issuer == nil && issued(ca, c) {
			issuer = ca
		}
	}
	if issuer == nil {
		issuer = sc.store.issuer(c, time.Now())
	}
	sc.leaf, sc.issuer = c, issuer
	return nil
}

// usePrivateKey is SSL_CTX_use_PrivateKey: k goes in its type's slot, which must not hold another
// key's certificate.
func (sc *secureContext) usePrivateKey(k crypto.PrivateKey) error {
	s := sc.slot(privateKeyType(k))
	if s == nil {
		return errUnknownCertificateType
	}
	if s.cert != nil && !ossl.KeyMatches(s.cert, k) {
		return errKeyValuesMismatch
	}
	s.key = k
	sc.current = s
	return nil
}

// certificates are the context's certificates and keys as Go's TLS takes them, in the order a
// server prefers them; a certificate without chain certificates gets its chain from the CA store,
// as OpenSSL's auto-chaining builds it.
func (sc *secureContext) certificates() []tls.Certificate {
	var out []tls.Certificate
	for i := range sc.slots {
		s := &sc.slots[i]
		if s.cert != nil && s.key != nil {
			out = append(out, sc.tlsCertificate(s))
		}
	}
	return out
}

// clientCertificate is the certificate a client sends: the current slot's (a client does not
// pick among its slots).
func (sc *secureContext) clientCertificate() *tls.Certificate {
	if s := sc.current; s != nil && s.cert != nil && s.key != nil {
		c := sc.tlsCertificate(s)
		return &c
	}
	return nil
}

func (sc *secureContext) tlsCertificate(s *certSlot) tls.Certificate {
	chain := [][]byte{s.cert.Raw}
	for _, c := range s.chain {
		chain = append(chain, c.Raw)
	}
	if len(s.chain) == 0 {
		for c := s.cert; len(chain) <= 10; {
			var issuer *x509.Certificate
			for _, ca := range sc.store.certs {
				if bytes.Equal(ca.RawSubject, c.RawIssuer) && !bytes.Equal(ca.Raw, c.Raw) && c.CheckSignatureFrom(ca) == nil {
					issuer = ca
					break
				}
			}
			if issuer == nil || bytes.Equal(issuer.RawSubject, issuer.RawIssuer) {
				break
			}
			chain = append(chain, issuer.Raw)
			c = issuer
		}
	}
	key := s.key
	// Go's TLS signs with an ECDSA key of its own curves only.
	if k, ok := key.(*ossl.ECPrivateKey); ok {
		if g := k.GoKey(); g != nil {
			key = g
		}
	}
	return tls.Certificate{Certificate: chain, PrivateKey: key, Leaf: s.cert}
}

// clientCAPool is the pool of the CA names a server's certificate request lists, nil for none.
func (sc *secureContext) clientCAPool() *x509.CertPool {
	if len(sc.clientCAs) == 0 {
		return nil
	}
	pool := x509.NewCertPool()
	for _, c := range sc.clientCAs {
		pool.AddCert(c)
	}
	return pool
}

// versions are the context's protocol bounds with its NO_TLSv options applied.
func (sc *secureContext) versions() (uint16, uint16) {
	min, max := sc.minVer, sc.maxVer
	if min == 0 {
		min = tls1Version
	}
	if max == 0 {
		max = maxSupported
	}
	for v, flag := range map[uint16]int64{tls1Version: opNoTLSv1, tls11Version: opNoTLSv11, tls12Version: opNoTLSv12, tls13Version: opNoTLSv13} {
		if sc.options&flag == 0 {
			continue
		}
		if v == min {
			min++
		}
		if v == max {
			max--
		}
	}
	return min, max
}

// sessionTicketKey is Go's 32-byte ticket key from node's 48 bytes (name, HMAC and AES keys).
func (sc *secureContext) sessionTicketKey() [32]byte {
	return sha256.Sum256(sc.ticketKeys[:])
}

// rootStore is node's root store (NewRootCertStore): the bundled root certificates and
// NODE_EXTRA_CA_CERTS', read through the host.
func rootStore(r *js.Runtime) *certStore {
	_, roots := bundledRoots()
	s := &certStore{roots: true, certs: slices.Clone(roots)}
	for _, c := range extraCACerts(r) {
		s.addCert(c)
	}
	return s
}

type extraCAKey struct{}

// extraCACerts are NODE_EXTRA_CA_CERTS' certificates, read once as node reads them
// (LoadCertsFromFile): with PEM_read_bio_X509 up to the first that fails, warning on stderr when
// that is not the end of the file.
func extraCACerts(r *js.Runtime) []*x509.Certificate {
	if certs, ok := r.Data(extraCAKey{}).([]*x509.Certificate); ok {
		return certs
	}
	certs, warning := loadExtraCACerts(r)
	r.SetData(extraCAKey{}, certs)
	if warning != "" {
		eventloop.WriteStderr(r, warning)
	}
	return certs
}

func loadExtraCACerts(r *js.Runtime) ([]*x509.Certificate, string) {
	st := nodehost.Of(r)
	var file string
	for _, kv := range st.Host.Env.Environ() {
		if v, ok := strings.CutPrefix(kv, "NODE_EXTRA_CA_CERTS="); ok {
			file = v
		}
	}
	if file == "" {
		return nil, ""
	}
	warn := func(reason string) string {
		return "Warning: Ignoring extra certs from `" + file + "`, load failed: " + reason + "\n"
	}
	p, err := st.Abs(file)
	if err != nil {
		return nil, warn(sysError(err))
	}
	f, err := st.Host.FS.OpenFile(p, os.O_RDONLY, 0)
	if err != nil {
		return nil, warn(sysError(err))
	}
	defer f.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(f); err != nil {
		return nil, warn(sysError(err))
	}
	certs, err := readCerts(buf.Bytes(), false)
	if last, ok := lastError(err); ok && !endOfPEM(err) {
		return certs, warn(last.String())
	}
	return certs, ""
}

// sysError is OpenSSL's string of a system error (ERR_LIB_SYS): its errno and strerror.
func sysError(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			errno = syscall.ENOENT
		case errors.Is(err, fs.ErrPermission):
			errno = syscall.EACCES
		default:
			errno = syscall.EIO
		}
	}
	msg := errno.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return fmt.Sprintf("error:%08X:system library::%s", 0x80000000|uint32(errno), msg)
}

func secureContextOf(r *js.Runtime, v js.Value) (*secureContext, error) {
	if d, ok := r.HostData(v); ok {
		if sc, ok := d.(*secureContext); ok {
			return sc, nil
		}
	}
	return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
}

func secureContextClass(r *js.Runtime) (js.Value, error) {
	ctor, err := r.NewAPIConstructor("SecureContext", func(call js.FunctionCall) (js.Value, error) {
		sc := &secureContext{store: &certStore{}}
		if err := nodehost.ReadEntropy(r, sc.ticketKeys[:]); err != nil {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_CRYPTO_OPERATION_FAILED", "Error generating ticket keys"))
		}
		return js.Value{}, r.SetHostData(call.This, sc)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	method := func(f func(sc *secureContext, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			sc, err := secureContextOf(r, call.This)
			if err != nil {
				return js.Value{}, err
			}
			return f(sc, call)
		}
	}
	intArg := func(v js.Value) (int64, error) { return v.ToInteger() }
	protoMethod := func(msg string) error {
		return nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_TLS_INVALID_PROTOCOL_METHOD", msg))
	}
	nodeError := func(ctor, code, msg string) error {
		return nerrors.Throw(nerrors.NewNativeError(r, ctor, code, msg))
	}
	fns := map[string]js.Func{
		// init(secureProtocol, minVersion, maxVersion).
		"init": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			min, err := intArg(call.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			max, err := intArg(call.Argument(2))
			if err != nil {
				return js.Value{}, err
			}
			if max == 0 {
				max = maxSupported
			}
			if m := call.Argument(0); m.IsString() {
				switch method := m.String(); method {
				case "SSLv2_method", "SSLv2_server_method", "SSLv2_client_method":
					return js.Value{}, protoMethod("SSLv2 methods disabled")
				case "SSLv3_method", "SSLv3_server_method", "SSLv3_client_method":
					return js.Value{}, protoMethod("SSLv3 methods disabled")
				case "SSLv23_method", "SSLv23_server_method", "SSLv23_client_method":
					max = tls12Version
				case "TLS_method", "TLS_server_method", "TLS_client_method":
					min, max = 0, maxSupported
				case "TLSv1_method", "TLSv1_server_method", "TLSv1_client_method":
					min, max = tls1Version, tls1Version
				case "TLSv1_1_method", "TLSv1_1_server_method", "TLSv1_1_client_method":
					min, max = tls11Version, tls11Version
				case "TLSv1_2_method", "TLSv1_2_server_method", "TLSv1_2_client_method":
					min, max = tls12Version, tls12Version
				default:
					return js.Value{}, protoMethod("Unknown method: " + method)
				}
			}
			// SSL_CTX_new loads its ciphers and digests, and finds none under fips=yes.
			if providers(r).Props.FIPS() {
				return js.Value{}, cryptoError(r, ossl.LibSSL, "library has no ciphers")
			}
			sc.minVer, sc.maxVer = uint16(min), uint16(max)
			return js.Value{}, nil
		}),
		"setOptions": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			v, err := intArg(call.Argument(0))
			sc.options |= v
			return js.Value{}, err
		}),
		"setMinProto": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			v, err := intArg(call.Argument(0))
			sc.minVer = uint16(v)
			return js.Value{}, err
		}),
		"setMaxProto": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			v, err := intArg(call.Argument(0))
			sc.maxVer = uint16(v)
			return js.Value{}, err
		}),
		"getMinProto": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			min, _ := sc.versions()
			return r.ToValue(int(min))
		}),
		"getMaxProto": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			_, max := sc.versions()
			return r.ToValue(int(max))
		}),
		// setCert(cert): the first certificate (PEM_read_bio_X509_AUX) and the chain certificates
		// after it.
		"setCert": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			data, ok := loadBIO(r, call.Argument(0))
			if !ok {
				return js.Value{}, nil
			}
			sc.leaf, sc.issuer = nil, nil
			pr := ossl.NewPEMReader(data)
			c, err := pr.ReadX509(true)
			if err != nil {
				return js.Value{}, throwOSSL(r, err, "SSL_CTX_use_certificate_chain")
			}
			var extra []*x509.Certificate
			for {
				ca, err := pr.ReadX509(false)
				if err != nil {
					if endOfPEM(err) {
						break
					}
					return js.Value{}, throwOSSL(r, err, "SSL_CTX_use_certificate_chain")
				}
				extra = append(extra, ca)
			}
			if sc.useCertificateChain(c, extra) != nil {
				return js.Value{}, cryptoError(r, ossl.LibSSL, "unknown certificate type")
			}
			return js.Value{}, nil
		}),
		// setKey(key, passphrase).
		"setKey": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			data, ok := loadBIO(r, call.Argument(0))
			if !ok {
				return js.Value{}, nil
			}
			pass := []byte{}
			if p := call.Argument(1); p.IsString() {
				pass = []byte(p.String())
			}
			k, err := ossl.ReadPrivateKey(data, pass, providers(r))
			if err != nil {
				return js.Value{}, throwOSSL(r, err, "PEM_read_bio_PrivateKey")
			}
			switch sc.usePrivateKey(k) {
			case errUnknownCertificateType:
				return js.Value{}, cryptoError(r, ossl.LibSSL, "unknown certificate type")
			case errKeyValuesMismatch:
				return js.Value{}, cryptoError(r, ossl.LibX509, "key values mismatch")
			}
			return js.Value{}, nil
		}),
		"addCACert": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if data, ok := loadBIO(r, call.Argument(0)); ok {
				certs, _ := readCerts(data, true)
				for _, c := range certs {
					sc.addCA(c)
				}
			}
			return js.Value{}, nil
		}),
		// addRootCerts: the store becomes the root store, dropping what was added to the context's
		// own. Node 23 keeps its own store cached and crashes adding to it after this; here the
		// context copies the root store again.
		"addRootCerts": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			sc.store, sc.own = rootStore(r), nil
			return js.Value{}, nil
		}),
		"addCRL": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			data, ok := loadBIO(r, call.Argument(0))
			if !ok {
				return js.Value{}, nil
			}
			b, err := ossl.NewPEMReader(data).ReadBytes([]byte{}, "X509 CRL")
			if err != nil {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Failed to parse CRL")
			}
			crl, err := x509.ParseRevocationList(b.Data)
			if err != nil {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Failed to parse CRL")
			}
			sc.ownedStore().addCRL(crl)
			return js.Value{}, nil
		}),
		// loadPKCS12(pfx, passphrase): the key, certificate and CA certificates of a PKCS#12 file.
		"loadPKCS12": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if len(call.Arguments) < 1 {
				return js.Value{}, nodeError("TypeError", "ERR_MISSING_ARGS", "PFX certificate argument is mandatory")
			}
			data, ok := loadBIO(r, call.Argument(0))
			if !ok {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Unable to load PFX certificate")
			}
			var pass []byte
			if len(call.Arguments) >= 2 {
				b, ok := r.Bytes(call.Argument(1))
				if !ok {
					return js.Value{}, nodeError("TypeError", "ERR_INVALID_ARG_TYPE", "Pass phrase must be a buffer")
				}
				pass = append([]byte{}, b...)
			}
			sc.leaf, sc.issuer = nil, nil
			pfx, err := ossl.ParsePKCS12(data, pass, providers(r))
			if err != nil {
				e := err.(*ossl.Error)
				if e.Reason == "unsupported" {
					return js.Value{}, nodeError("Error", "ERR_CRYPTO_UNSUPPORTED_OPERATION", "Unsupported PKCS12 PFX data")
				}
				if e.Reason == "" {
					return js.Value{}, nerrors.Throw(r.NewError("Error", "Unknown error"))
				}
				return js.Value{}, nerrors.Throw(r.NewError("Error", e.Reason))
			}
			if pfx.Key == nil {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Unable to load private key from PFX data")
			}
			if pfx.Cert == nil {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Unable to load certificate from PFX data")
			}
			err = sc.useCertificateChain(pfx.Cert, pfx.CAs)
			if err == nil {
				err = sc.usePrivateKey(pfx.Key)
			}
			if err != nil {
				return js.Value{}, nerrors.Throw(r.NewError("Error", err.Error()))
			}
			for _, ca := range pfx.CAs {
				sc.addCA(ca)
			}
			return js.Value{}, nil
		}),
		"setAllowPartialTrustChain": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			sc.partial = true
			return js.Value{}, nil
		}),
		"setCiphers": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			list := call.Argument(0).String()
			ids, ok := parseCipherList(list)
			if !ok && strings.Trim(list, ": ") != "" {
				return js.Value{}, cryptoError(r, ossl.LibSSL, "no cipher match")
			}
			sc.ciphers = ids
			return js.Value{}, nil
		}),
		// setCipherSuites(tls13Suites): Go's TLS 1.3 offers all three suites it has, so a list is
		// checked to name one of them.
		"setCipherSuites": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if list := call.Argument(0).String(); list != "" && !hasTLS13Suite(list) {
				return js.Value{}, cryptoError(r, ossl.LibSSL, "no cipher match")
			}
			return js.Value{}, nil
		}),
		"setECDHCurve": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			list := call.Argument(0).String()
			if list == "auto" {
				sc.curves = nil
				return js.Value{}, nil
			}
			var ids []tls.CurveID
			for _, n := range strings.Split(list, ":") {
				id, ok := curves[n]
				if !ok {
					return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Failed to set ECDH curve")
				}
				ids = append(ids, id)
			}
			sc.curves = ids
			return js.Value{}, nil
		}),
		// setDHParam(dh): true for "auto", else PEM DH parameters, which are checked for size and
		// silently dropped when they do not parse. Go's TLS has no finite-field Diffie-Hellman
		// suites, so the parameters select nothing.
		"setDHParam": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			v := call.Argument(0)
			if v.IsBool() && v.ToBoolean() {
				return js.Value{}, nil
			}
			data, ok := loadBIO(r, v)
			if !ok {
				return js.Value{}, nil
			}
			b, err := ossl.NewPEMReader(data).ReadBytes(nil, "DH PARAMETERS", "X9.42 DH PARAMETERS")
			if err != nil {
				return js.Value{}, nil
			}
			dh, ok := ossl.ParseDHParams(b.Data, b.Name == "X9.42 DH PARAMETERS")
			if !ok {
				return js.Value{}, nil
			}
			if dh.PrimeBits < 1024 {
				return js.Value{}, nodeError("TypeError", "ERR_INVALID_ARG_VALUE", "DH parameter is less than 1024 bits")
			}
			if dh.SecurityBits() < 80 {
				return js.Value{}, nodeError("Error", "ERR_CRYPTO_OPERATION_FAILED", "Error setting temp DH parameter")
			}
			if dh.PrimeBits < 2048 {
				return r.ToValue("DH parameter is less than 2048 bits")
			}
			return js.Value{}, nil
		}),
		// setSigalgs(list): checked as OpenSSL parses it. Go's TLS picks its signature algorithms
		// itself, so the list selects nothing.
		"setSigalgs": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			list := call.Argument(0).String()
			if i := strings.IndexByte(list, 0); i >= 0 {
				list = list[:i]
			}
			if _, ok := sigalgsList(list); !ok {
				return js.Value{}, nerrors.Throw(r.NewError("Error", "error:00000000:lib(0)::reason(0)"))
			}
			return js.Value{}, nil
		}),
		"setSessionIdContext": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			sc.sessionIDCtx = []byte(call.Argument(0).String())
			return js.Value{}, nil
		}),
		// setSessionTimeout: Go's TLS keeps a ticket for its own fixed lifetime.
		"setSessionTimeout": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			_, err := intArg(call.Argument(0))
			return js.Value{}, err
		}),
		"setTicketKeys": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			b, ok := r.Bytes(call.Argument(0))
			if !ok || len(b) != ticketKeysLen {
				return js.Value{}, nodeError("TypeError", "ERR_INVALID_ARG_VALUE", "Ticket keys length must be 48 bytes")
			}
			copy(sc.ticketKeys[:], b)
			return js.Value{}, nil
		}),
		"getTicketKeys": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			return buffer.WrapBytes(r, append([]byte(nil), sc.ticketKeys[:]...))
		}),
		"getCertificate": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if sc.leaf == nil {
				return r.ToValue(nil)
			}
			return buffer.WrapBytes(r, append([]byte(nil), sc.leaf.Raw...))
		}),
		"getIssuer": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if sc.issuer == nil {
				return r.ToValue(nil)
			}
			return buffer.WrapBytes(r, append([]byte(nil), sc.issuer.Raw...))
		}),
		"close": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			sc.closed = true
			return js.Value{}, nil
		}),
		// OpenSSL engines: Go's TLS has none, as node built without engine support has none.
		"setEngineKey": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, nodeError("Error", "ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED", "Custom engines not supported by this OpenSSL")
		},
		"setClientCertEngine": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, nodeError("Error", "ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED", "Custom engines not supported by this OpenSSL")
		},
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	// node_crypto's order.
	ncrypto.Guarded(r, fns, "setCert", "addCACert", "addRootCerts", "addCRL", "loadPKCS12", "setCiphers",
		"setCipherSuites", "setDHParam", "setSigalgs")
	if err := goutil.SetFuncs(r, proto, fns, "init", "setKey", "setCert", "addCACert", "setAllowPartialTrustChain",
		"addCRL", "addRootCerts", "setCipherSuites", "setCiphers", "setSigalgs", "setECDHCurve", "setDHParam",
		"setMaxProto", "setMinProto", "getMaxProto", "getMinProto", "setOptions", "setSessionIdContext",
		"setSessionTimeout", "close", "loadPKCS12", "setTicketKeys", "getTicketKeys", "getCertificate", "getIssuer",
		"setEngineKey", "setClientCertEngine"); err != nil {
		return js.Value{}, err
	}
	// The indexes of a ticket key callback's results, which its template has (the constructor's own).
	for i, k := range []string{"kTicketKeyReturnIndex", "kTicketKeyHMACIndex", "kTicketKeyAESIndex", "kTicketKeyNameIndex", "kTicketKeyIVIndex"} {
		if err := ctor.Set(k, i); err != nil {
			return js.Value{}, err
		}
	}
	return ctor, goutil.ConstructorLast(proto, ctor)
}
