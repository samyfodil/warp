package ossl

import (
	"bytes"
	"crypto/rand"
	"testing"
)

// PKCS#8 under a key wrap, which node 23's OpenSSL crashes writing: the parameters OpenSSL 3.5
// writes (Triple DES's a NULL), and the key decrypts. node reads OpenSSL 3.5's (crypto's
// export_enc.js).
//
// Ablate: write AES key wrap's parameters as a NULL, and they are not 3.5's.
func TestEncryptPKCS8Wrap(t *testing.T) {
	der := bytes.Repeat([]byte{7}, 48)
	for name, param := range map[string][]byte{
		"aes128-wrap":        untypedASN1,
		"id-aes256-wrap-pad": untypedASN1,
		"des3-wrap":          {5, 0},
	} {
		var q Queue
		out, ok := EncryptPKCS8(&q, rand.Reader, CipherByName(name, false), []byte("pass"), der)
		if !ok {
			t.Fatalf("%s: %v", name, q.Errors())
		}
		sig, err := Decode(out, sigItem)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pbe2, err := unpackSequence(sig.Fields[0].Fields[1], pbe2ParamItem)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := pbe2.Fields[1].Fields[1].DER; !bytes.Equal(got, param) {
			t.Errorf("%s: parameters % x, want % x", name, got, param)
		}
		plain, err := Decrypt(sig.Fields[0], []byte("pass"), sig.Fields[1].Bytes, Providers{})
		if err != nil || !bytes.Equal(plain, der) {
			t.Errorf("%s: decrypts to % x, %v", name, plain, err)
		}
	}
}
