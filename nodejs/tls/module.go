// Package tls is node's tls and https modules: tls, _tls_common and internal/tls/secure-context
// in Go, node's _tls_wrap.js and https.js still its JS, over internalBinding('tls_wrap') and the
// crypto binding's SecureContext, written in Go on crypto/tls. A session runs over any stream
// handle (TCP, pipe, a JS duplex through JSStream), so its bytes go through the host as the
// stream's do.
package tls

import (
	"crypto/x509"
	"embed"
	"encoding/pem"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

//go:embed all:lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	for _, m := range []string{"tls", "https", "_tls_common", "_tls_wrap"} {
		builtin.CoreModule(m, m)
	}
	builtin.RegisterBinding("tls_wrap", tlsWrapBinding)
	builtin.ExtendBinding("crypto", cryptoExtend)
}

func pemOf(c *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
}

// systemCAs are the host's trusted CA certificates as PEM (hostos.TrustStore).
func systemCAs(r *js.Runtime) []string {
	ts, ok := r.Host().Proc.(hostos.TrustStore)
	if !ok {
		return []string{}
	}
	ders, err := ts.SystemCertificates()
	if err != nil {
		return []string{}
	}
	pems := []string{}
	for _, d := range ders {
		pems = append(pems, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d})))
	}
	return pems
}
