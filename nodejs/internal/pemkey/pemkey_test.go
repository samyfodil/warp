package pemkey

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"errors"
	"os"
	"testing"
)

// The keys in testdata are node 23.11.1's (OpenSSL's) exports of one RSA, one P-256 and one
// Ed25519 key, plain and encrypted with the passphrase "secret".
func TestParse(t *testing.T) {
	for _, c := range []struct {
		file, kind string
		pass       string
	}{
		{"rsa.pkcs1.pem", "rsa", ""}, {"rsa.pkcs8.pem", "rsa", ""}, {"rsa.pkcs8.der", "rsa", ""},
		{"rsa.pkcs1.enc.pem", "rsa", "secret"}, {"rsa.pkcs8.aes256.pem", "rsa", "secret"},
		{"ec.sec1.pem", "ec", ""}, {"ec.pkcs8.3des.pem", "ec", "secret"},
		{"ed.pkcs8.aes128.pem", "ed25519", "secret"},
	} {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		var pass []byte
		if c.pass != "" {
			pass = []byte(c.pass)
			if _, err := Parse(data, nil); !errors.Is(err, ErrPassphrase) {
				t.Errorf("%s without its passphrase: %v", c.file, err)
			}
			if _, err := Parse(data, []byte("wrong")); !errors.Is(err, ErrPassphrase) {
				t.Errorf("%s with a wrong passphrase: %v", c.file, err)
			}
		}
		k, err := Parse(data, pass)
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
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
	data, _ := os.ReadFile("testdata/rsa.pub.pem")
	if _, err := Parse(data, nil); !errors.Is(err, ErrNoKey) {
		t.Errorf("a public key: %v", err)
	}
}
