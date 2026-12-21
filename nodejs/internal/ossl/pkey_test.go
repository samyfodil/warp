package ossl

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"os"
	"slices"
	"testing"
)

func queue(err error) []string {
	var s []string
	if e, ok := err.(*Error); ok {
		for _, r := range e.Errors() {
			s = append(s, r.String())
		}
	}
	return s
}

// The keys in testdata/keys are node 23.11.1's (OpenSSL's) exports of one RSA, one P-256 and one
// Ed25519 key, plain and encrypted with the passphrase "secret". The error queues are node's for
// them.
func TestReadPrivateKey(t *testing.T) {
	const (
		badDecrypt  = "error:1C800064:Provider routines::bad decrypt"
		cipherFinal = "error:11800074:PKCS12 routines::pkcs12 cipherfinal error"
		pemDecrypt  = "error:04800065:PEM routines::bad decrypt"
		noDecoder   = "error:1E08010C:DECODER routines::unsupported"
	)
	for _, c := range []struct {
		file, kind string
		pass       string
		wrong      []string
	}{
		{"rsa.pkcs1.pem", "rsa", "", nil}, {"rsa.pkcs8.pem", "rsa", "", nil},
		{"rsa.pkcs1.enc.pem", "rsa", "secret", []string{badDecrypt, pemDecrypt}},
		{"rsa.pkcs8.aes256.pem", "rsa", "secret", []string{badDecrypt, cipherFinal, badDecrypt, cipherFinal}},
		{"ec.sec1.pem", "ec", "", nil},
		{"ec.pkcs8.3des.pem", "ec", "secret", []string{badDecrypt, cipherFinal, badDecrypt, cipherFinal}},
		{"ed.pkcs8.aes128.pem", "ed25519", "secret", []string{badDecrypt, cipherFinal, badDecrypt, cipherFinal}},
	} {
		data, err := os.ReadFile("testdata/keys/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		if c.wrong != nil {
			for _, pass := range []string{"", "wrong"} {
				if _, err := ReadPrivateKey(data, []byte(pass), false); !slices.Equal(queue(err), c.wrong) {
					t.Errorf("%s with passphrase %q: %q", c.file, pass, queue(err))
				}
			}
		}
		k, err := ReadPrivateKey(data, []byte(c.pass), false)
		if err != nil {
			t.Errorf("%s: %q", c.file, queue(err))
			continue
		}
		var kind string
		switch k.(type) {
		case *rsa.PrivateKey:
			kind = "rsa"
		case *ecdsa.PrivateKey:
			kind = "ec"
		case ed25519.PrivateKey:
			kind = "ed25519"
		}
		if kind != c.kind {
			t.Errorf("%s: a %T", c.file, k)
		}
	}
	for _, file := range []string{"rsa.pub.pem", "rsa.pkcs8.der"} {
		data, _ := os.ReadFile("testdata/keys/" + file)
		if _, err := ReadPrivateKey(data, nil, false); !slices.Equal(queue(err), []string{noDecoder}) {
			t.Errorf("%s: %q", file, queue(err))
		}
	}
}
