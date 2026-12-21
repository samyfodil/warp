package block

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/xts"
)

func seq(n int, start byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = start + byte(i*7)
	}
	return b
}

// chunks runs f over src in pieces of n.
func chunks(dst, src []byte, n int, f func(dst, src []byte)) {
	for len(src) > 0 {
		k := min(n, len(src))
		f(dst[:k], src[:k])
		dst, src = dst[k:], src[k:]
	}
}

func TestGCMAgainstStdlib(t *testing.T) {
	b, _ := aes.NewCipher(seq(16, 1))
	for _, ivLen := range []int{1, 12, 16, 60} {
		for _, n := range []int{0, 1, 15, 16, 17, 100} {
			iv, aad, msg := seq(ivLen, 3), seq(21, 5), seq(n, 9)
			ref, _ := cipher.NewGCMWithNonceSize(b, ivLen)
			want := ref.Seal(nil, iv, msg, aad)
			g := NewGCM(b, iv)
			g.AAD(aad[:5])
			g.AAD(aad[5:])
			got := make([]byte, n)
			chunks(got, msg, 7, func(d, s []byte) { g.Crypt(d, s, false) })
			tag := g.Tag()
			if !bytes.Equal(append(got, tag[:]...), want) {
				t.Fatalf("iv %d len %d: %x, want %x", ivLen, n, append(got, tag[:]...), want)
			}
			g = NewGCM(b, iv)
			g.AAD(aad)
			back := make([]byte, n)
			chunks(back, got, 5, func(d, s []byte) { g.Crypt(d, s, true) })
			if !bytes.Equal(back, msg) || g.Tag() != tag {
				t.Fatalf("iv %d len %d: decrypt %x", ivLen, n, back)
			}
		}
	}
}

func TestFeedbackAgainstStdlib(t *testing.T) {
	b, _ := aes.NewCipher(seq(16, 1))
	iv, msg := seq(16, 2), seq(77, 3)
	want := make([]byte, len(msg))
	cipher.NewOFB(b, iv).XORKeyStream(want, msg)
	got := make([]byte, len(msg))
	chunks(got, msg, 7, NewOFB(b, iv).XORKeyStream)
	if !bytes.Equal(got, want) {
		t.Fatalf("ofb %x, want %x", got, want)
	}
	cipher.NewCFBEncrypter(b, iv).XORKeyStream(want, msg)
	chunks(got, msg, 7, NewCFB(b, iv, false).XORKeyStream)
	if !bytes.Equal(got, want) {
		t.Fatalf("cfb %x, want %x", got, want)
	}
	back := make([]byte, len(msg))
	chunks(back, got, 5, NewCFB(b, iv, true).XORKeyStream)
	if !bytes.Equal(back, msg) {
		t.Fatalf("cfb decrypt %x", back)
	}
	pairs := [][2]cipher.Stream{
		{NewCFB8(b, iv, false), NewCFB8(b, iv, true)},
		{NewCFB1(b, iv, false), NewCFB1(b, iv, true)},
	}
	for _, p := range pairs {
		chunks(got, msg, 7, p[0].XORKeyStream)
		chunks(back, got, 5, p[1].XORKeyStream)
		if !bytes.Equal(back, msg) {
			t.Fatalf("%T round trip %x", p[0], back)
		}
	}
}

func TestChaChaPolyAgainstXCrypto(t *testing.T) {
	key, nonce := seq(32, 1), seq(12, 2)
	ref, _ := chacha20poly1305.New(key)
	for _, n := range []int{0, 1, 63, 64, 65, 200} {
		aad, msg := seq(19, 4), seq(n, 5)
		want := ref.Seal(nil, nonce, msg, aad)
		p := NewChaChaPoly(key, nonce)
		p.AAD(aad)
		got := make([]byte, n)
		chunks(got, msg, 7, func(d, s []byte) { p.Crypt(d, s, false) })
		tag := p.Tag()
		if !bytes.Equal(append(got, tag[:]...), want) {
			t.Fatalf("len %d: %x, want %x", n, append(got, tag[:]...), want)
		}
		p = NewChaChaPoly(key, nonce)
		p.AAD(aad)
		back := make([]byte, n)
		chunks(back, got, 5, func(d, s []byte) { p.Crypt(d, s, true) })
		if !bytes.Equal(back, msg) || !p.Verify(tag[:12]) {
			t.Fatalf("len %d: decrypt %x", n, back)
		}
	}
}

func TestXTSAgainstXCrypto(t *testing.T) {
	key := seq(32, 1)
	ref, _ := xts.NewCipher(aes.NewCipher, key)
	k1, _ := aes.NewCipher(key[:16])
	k2, _ := aes.NewCipher(key[16:])
	var iv [16]byte
	iv[0] = 9
	for _, n := range []int{16, 32, 64} {
		msg := seq(n, 3)
		want := make([]byte, n)
		ref.Encrypt(want, msg, 9)
		got := make([]byte, n)
		XTS(k1, k2, iv[:], got, msg, false)
		if !bytes.Equal(got, want) {
			t.Fatalf("len %d: %x, want %x", n, got, want)
		}
	}
	for _, n := range []int{17, 33, 47} {
		msg := seq(n, 3)
		ct := make([]byte, n)
		XTS(k1, k2, iv[:], ct, msg, false)
		back := make([]byte, n)
		XTS(k1, k2, iv[:], back, ct, true)
		if !bytes.Equal(back, msg) {
			t.Fatalf("len %d: round trip %x", n, back)
		}
	}
}

func TestOCBRoundTrip(t *testing.T) {
	b, _ := aes.NewCipher(seq(16, 0))
	for _, n := range []int{0, 1, 16, 17, 40} {
		msg, aad := seq(n, 1), seq(n+3, 2)
		o := NewOCB(b)
		o.SetIV(seq(12, 3), 16)
		o.AAD(aad)
		ct := make([]byte, n)
		o.Crypt(ct, msg, false)
		tag := o.Tag()
		o = NewOCB(b)
		o.SetIV(seq(12, 3), 16)
		o.AAD(aad)
		back := make([]byte, n)
		o.Crypt(back, ct, true)
		if !bytes.Equal(back, msg) || o.Tag() != tag {
			t.Fatalf("len %d: round trip %x", n, back)
		}
	}
}

func TestCCMRoundTrip(t *testing.T) {
	b, _ := aes.NewCipher(seq(16, 0))
	for _, n := range []int{0, 1, 16, 17, 40} {
		msg, aad := seq(n, 1), seq(n+3, 2)
		c := NewCCM(b, 16, 3)
		c.SetIV(seq(12, 3), uint64(n))
		c.AAD(aad)
		ct := make([]byte, n)
		if !c.Encrypt(ct, msg) {
			t.Fatal("encrypt")
		}
		tag, _ := c.Tag(16)
		c = NewCCM(b, 16, 3)
		c.SetIV(seq(12, 3), uint64(n))
		c.AAD(aad)
		back := make([]byte, n)
		c.Decrypt(back, ct)
		got, _ := c.Tag(16)
		if !bytes.Equal(back, msg) || !bytes.Equal(got, tag) {
			t.Fatalf("len %d: round trip %x", n, back)
		}
	}
}

func TestWrapRFC3394(t *testing.T) {
	kek := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	key := []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	want := []byte{0x1f, 0xa6, 0x8b, 0x0a, 0x81, 0x12, 0xb4, 0x47, 0xae, 0xf3, 0x4b, 0xd8, 0xfb, 0x5a, 0x7b, 0x82, 0x9d, 0x3e, 0x86, 0x23, 0x71, 0xd2, 0xcf, 0xe5}
	b, _ := aes.NewCipher(kek)
	got, ok := Wrap(b, nil, key)
	if !ok || !bytes.Equal(got, want) {
		t.Fatalf("wrap %x", got)
	}
	back, ok := Unwrap(b, nil, got)
	if !ok || !bytes.Equal(back, key) {
		t.Fatalf("unwrap %x", back)
	}
	for _, n := range []int{1, 8, 9, 20} {
		w, _ := WrapPad(b, nil, seq(n, 1))
		u, ok := UnwrapPad(b, nil, w)
		if !ok || !bytes.Equal(u, seq(n, 1)) {
			t.Fatalf("pad %d: %x", n, u)
		}
	}
}
