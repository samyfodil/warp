package hostos

import (
	"encoding/pem"
	"os"
)

// TrustStore is a host that gives its system's trusted CA certificates (DER), as node's
// --use-system-ca reads them.
type TrustStore interface {
	SystemCertificates() ([][]byte, error)
}

// SystemCertificates is the first of the system's CA bundle files that reads.
func (realProc) SystemCertificates() ([][]byte, error) {
	for _, f := range caBundleFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var certs [][]byte
		for {
			var b *pem.Block
			b, data = pem.Decode(data)
			if b == nil {
				break
			}
			if b.Type == "CERTIFICATE" {
				certs = append(certs, b.Bytes)
			}
		}
		return certs, nil
	}
	return nil, nil
}
