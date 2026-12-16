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
	"os"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/pemkey"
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

type secureContext struct {
	minVer, maxVer uint16
	options        int64

	chain   [][]byte // setCert's certificates, the leaf first
	key     crypto.PrivateKey
	pool    *x509.CertPool
	cas     []*x509.Certificate
	crls    []*x509.RevocationList
	partial bool // setAllowPartialTrustChain: a CA certificate of the store anchors a chain

	ciphers      []uint16 // nil: Go's default
	curves       []tls.CurveID
	ticketKeys   [ticketKeysLen]byte
	sessionIDCtx []byte
	closed       bool
}

// cryptoError is node's error for an OpenSSL failure: the message OpenSSL prints, and its code,
// library and reason.
func cryptoError(r *js.Runtime, code, errno, library, reason string) error {
	e, err := nerrors.NewNativeError(r, "Error", code, "error:"+errno+":"+library+"::"+reason)
	if err != nil {
		return err
	}
	for k, v := range map[string]string{"library": library, "reason": reason} {
		if err := e.Set(k, v); err != nil {
			return err
		}
	}
	return r.Throw(e)
}

// pemBytes is the bytes of a PEM argument: a string or a buffer.
func pemBytes(r *js.Runtime, v js.Value) []byte {
	if b, ok := r.Bytes(v); ok {
		return append([]byte(nil), b...)
	}
	return []byte(v.String())
}

// parseCerts is every certificate in the PEM data.
func parseCerts(data []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := data
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" && b.Type != "TRUSTED CERTIFICATE" && b.Type != "X509 CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, errors.New("no certificate")
	}
	return certs, nil
}

func (sc *secureContext) addCA(c *x509.Certificate) {
	if sc.pool == nil {
		sc.pool = x509.NewCertPool()
	}
	sc.pool.AddCert(c)
	sc.cas = append(sc.cas, c)
}

// keyMatches reports whether the context's key is the one its leaf certificate's.
func (sc *secureContext) keyMatches() bool {
	if sc.key == nil || len(sc.chain) == 0 {
		return true
	}
	leaf, err := x509.ParseCertificate(sc.chain[0])
	if err != nil {
		return false
	}
	pub, ok := sc.key.(interface{ Public() crypto.PublicKey })
	if !ok {
		return false
	}
	eq, ok := pub.Public().(interface{ Equal(crypto.PublicKey) bool })
	return ok && eq.Equal(leaf.PublicKey)
}

// certificate is the context's certificate and key as Go's TLS takes them, with the chain
// completed from the CA store as OpenSSL's auto-chaining does.
func (sc *secureContext) certificate() ([]tls.Certificate, error) {
	if len(sc.chain) == 0 || sc.key == nil {
		return nil, nil
	}
	chain := append([][]byte(nil), sc.chain...)
	if len(chain) == 1 && len(sc.cas) > 0 {
		if leaf, err := x509.ParseCertificate(chain[0]); err == nil {
			for c := leaf; ; {
				var issuer *x509.Certificate
				for _, ca := range sc.cas {
					if bytes.Equal(ca.RawSubject, c.RawIssuer) && !bytes.Equal(ca.Raw, c.Raw) && c.CheckSignatureFrom(ca) == nil {
						issuer = ca
						break
					}
				}
				if issuer == nil || bytes.Equal(issuer.RawSubject, issuer.RawIssuer) || len(chain) > 10 {
					break
				}
				chain = append(chain, issuer.Raw)
				c = issuer
			}
		}
	}
	return []tls.Certificate{{Certificate: chain, PrivateKey: sc.key}}, nil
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

// extraCACerts are NODE_EXTRA_CA_CERTS' certificates, read through the host.
func extraCACerts(r *js.Runtime) []*x509.Certificate {
	st := nodehost.Of(r)
	var file string
	for _, kv := range st.Host.Env.Environ() {
		if v, ok := strings.CutPrefix(kv, "NODE_EXTRA_CA_CERTS="); ok {
			file = v
		}
	}
	if file == "" {
		return nil
	}
	p, err := st.Abs(file)
	if err != nil {
		return nil
	}
	f, err := st.Host.FS.OpenFile(p, os.O_RDONLY, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(f); err != nil {
		return nil
	}
	certs, _ := parseCerts(buf.Bytes())
	return certs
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
	ctor, err := r.NewConstructor("SecureContext", func(call js.FunctionCall) (js.Value, error) {
		sc := &secureContext{}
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
		"setCert": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			certs, err := parseCerts(pemBytes(r, call.Argument(0)))
			if err != nil {
				return js.Value{}, cryptoError(r, "ERR_OSSL_PEM_NO_START_LINE", "0480006C", "PEM routines", "no start line")
			}
			sc.chain = nil
			for _, c := range certs {
				sc.chain = append(sc.chain, c.Raw)
			}
			if !sc.keyMatches() {
				return js.Value{}, cryptoError(r, "ERR_OSSL_X509_KEY_VALUES_MISMATCH", "05800074", "x509 certificate routines", "key values mismatch")
			}
			return js.Value{}, nil
		}),
		// setKey(key, passphrase).
		"setKey": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			var pass []byte
			if p := call.Argument(1); !p.IsNullish() {
				pass = pemBytes(r, p)
			}
			k, err := pemkey.Parse(pemBytes(r, call.Argument(0)), pass)
			switch {
			case errors.Is(err, pemkey.ErrPassphrase):
				return js.Value{}, cryptoError(r, "ERR_OSSL_BAD_DECRYPT", "1C800064", "Provider routines", "bad decrypt")
			case err != nil:
				return js.Value{}, cryptoError(r, "ERR_OSSL_UNSUPPORTED", "1E08010C", "DECODER routines", "unsupported")
			}
			sc.key = k
			if !sc.keyMatches() {
				sc.key = nil
				return js.Value{}, cryptoError(r, "ERR_OSSL_X509_KEY_VALUES_MISMATCH", "05800074", "x509 certificate routines", "key values mismatch")
			}
			return js.Value{}, nil
		}),
		"addCACert": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			certs, err := parseCerts(pemBytes(r, call.Argument(0)))
			if err != nil {
				return js.Value{}, cryptoError(r, "ERR_OSSL_PEM_NO_START_LINE", "0480006C", "PEM routines", "no start line")
			}
			for _, c := range certs {
				sc.addCA(c)
			}
			return js.Value{}, nil
		}),
		"addRootCerts": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			_, roots := bundledRoots()
			for _, c := range roots {
				sc.addCA(c)
			}
			for _, c := range extraCACerts(r) {
				sc.addCA(c)
			}
			return js.Value{}, nil
		}),
		"addCRL": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			data := pemBytes(r, call.Argument(0))
			der := data
			if b, _ := pem.Decode(data); b != nil {
				der = b.Bytes
			}
			crl, err := x509.ParseRevocationList(der)
			if err != nil {
				return js.Value{}, cryptoError(r, "ERR_OSSL_PEM_NO_START_LINE", "0480006C", "PEM routines", "no start line")
			}
			sc.crls = append(sc.crls, crl)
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
				return js.Value{}, cryptoError(r, "ERR_SSL_NO_CIPHER_MATCH", "0A0000B9", "SSL routines", "no cipher match")
			}
			sc.ciphers = ids
			return js.Value{}, nil
		}),
		// setCipherSuites(tls13Suites): Go's TLS 1.3 offers all three suites it has, so a list is
		// checked to name one of them.
		"setCipherSuites": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if list := call.Argument(0).String(); list != "" && !hasTLS13Suite(list) {
				return js.Value{}, cryptoError(r, "ERR_SSL_NO_CIPHER_MATCH", "0A0000B9", "SSL routines", "no cipher match")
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
					return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_CRYPTO_OPERATION_FAILED", "Failed to set ECDH curve"))
				}
				ids = append(ids, id)
			}
			sc.curves = ids
			return js.Value{}, nil
		}),
		// setDHParam: Go's TLS has no finite-field Diffie-Hellman suites, so DH parameters select
		// nothing; they are checked to be DH parameters.
		"setDHParam": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			v := call.Argument(0)
			if v.IsBool() || v.String() == "auto" {
				return r.ToValue(true)
			}
			if b, _ := pem.Decode(pemBytes(r, v)); b == nil || b.Type != "DH PARAMETERS" {
				return js.Value{}, cryptoError(r, "ERR_OSSL_UNSUPPORTED", "1E08010C", "DECODER routines", "unsupported")
			}
			return r.ToValue(true)
		}),
		// setSigalgs: Go's TLS chooses its signature schemes itself; a list is checked for form.
		"setSigalgs": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if strings.TrimSpace(call.Argument(0).String()) == "" {
				return js.Value{}, cryptoError(r, "ERR_SSL_NO_SUITABLE_SIGNATURE_ALGORITHM", "0A000076", "SSL routines", "no suitable signature algorithm")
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
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_VALUE", "Ticket keys length must be 48 bytes"))
			}
			copy(sc.ticketKeys[:], b)
			return js.Value{}, nil
		}),
		"getTicketKeys": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			return buffer.WrapBytes(r, append([]byte(nil), sc.ticketKeys[:]...))
		}),
		"getCertificate": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			if len(sc.chain) == 0 {
				return js.Value{}, nil
			}
			return buffer.WrapBytes(r, append([]byte(nil), sc.chain[0]...))
		}),
		"getIssuer": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			certs, err := sc.certificate()
			if err != nil || len(certs) == 0 || len(certs[0].Certificate) < 2 {
				return js.Value{}, err
			}
			return buffer.WrapBytes(r, append([]byte(nil), certs[0].Certificate[1]...))
		}),
		"close": method(func(sc *secureContext, call js.FunctionCall) (js.Value, error) {
			sc.closed = true
			return js.Value{}, nil
		}),
		// OpenSSL engines: Go's TLS has none, as node built without engine support has none.
		"setEngineKey": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED", "Custom engines not supported by this OpenSSL"))
		},
		"setClientCertEngine": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED", "Custom engines not supported by this OpenSSL"))
		},
	}
	for name, f := range fns {
		if err := goutil.SetFunc(r, proto, name, f); err != nil {
			return js.Value{}, err
		}
	}
	return ctor, nil
}
