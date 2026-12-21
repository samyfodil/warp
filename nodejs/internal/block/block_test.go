package block

import (
	"bufio"
	"bytes"
	"crypto/cipher"
	"crypto/des"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func ok(c cipher.Block) (cipher.Block, error) { return c, nil }

var ciphers = map[string]func([]byte) (cipher.Block, error){
	"sm4-ecb":          NewSM4,
	"aria-128-ecb":     NewARIA,
	"aria-192-ecb":     NewARIA,
	"aria-256-ecb":     NewARIA,
	"camellia-128-ecb": NewCamellia,
	"camellia-192-ecb": NewCamellia,
	"camellia-256-ecb": NewCamellia,
	"seed-ecb":         NewSEED,
	"idea-ecb":         NewIDEA,
	"des-ecb":          des.NewCipher,
	"bf-ecb":           func(k []byte) (cipher.Block, error) { return ok(NewBlowfish(k)) },
	"cast5-ecb":        func(k []byte) (cipher.Block, error) { return ok(NewCAST5(k)) },
	"rc2-ecb":          func(k []byte) (cipher.Block, error) { return ok(NewRC2(k, 128)) },
	"rc2-40-cbc":       func(k []byte) (cipher.Block, error) { return ok(NewRC2(k, 40)) },
	"rc2-64-cbc":       func(k []byte) (cipher.Block, error) { return ok(NewRC2(k, 64)) },
}

// TestBlocks checks each cipher against node's OpenSSL: testdata/ecb.txt is testdata/gen.js's
// output.
func TestBlocks(t *testing.T) {
	f, err := os.Open("testdata/ecb.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Split(s.Text(), "\t")
		name := fields[0]
		newCipher, ok := ciphers[name]
		if !ok {
			t.Fatalf("no cipher %s", name)
		}
		key, _ := hex.DecodeString(fields[1])
		plain, _ := hex.DecodeString(fields[2])
		want, _ := hex.DecodeString(fields[3])
		c, err := newCipher(key)
		if err != nil {
			t.Fatalf("%s key %x: %v", name, key, err)
		}
		var enc, dec cipher.BlockMode = ecb{c, false}, ecb{c, true}
		if strings.HasSuffix(name, "-cbc") {
			iv := make([]byte, c.BlockSize())
			enc, dec = cipher.NewCBCEncrypter(c, iv), cipher.NewCBCDecrypter(c, iv)
		}
		got := make([]byte, len(plain))
		enc.CryptBlocks(got, plain)
		if !bytes.Equal(got, want) {
			t.Errorf("%s key %x: encrypt %x, want %x", name, key, got, want)
		}
		back := make([]byte, len(want))
		dec.CryptBlocks(back, want)
		if !bytes.Equal(back, plain) {
			t.Errorf("%s key %x: decrypt %x, want %x", name, key, back, plain)
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
}

type ecb struct {
	b       cipher.Block
	decrypt bool
}

func (e ecb) BlockSize() int { return e.b.BlockSize() }

func (e ecb) CryptBlocks(dst, src []byte) {
	for n := e.b.BlockSize(); len(src) > 0; dst, src = dst[n:], src[n:] {
		if e.decrypt {
			e.b.Decrypt(dst, src[:n])
		} else {
			e.b.Encrypt(dst, src[:n])
		}
	}
}
