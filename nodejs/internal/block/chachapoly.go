package block

import (
	"crypto/subtle"
	"encoding/binary"

	"golang.org/x/crypto/poly1305"
)

// ChaChaPoly is OpenSSL's chacha20-poly1305 outside TLS: a stream of additional data and text
// calls in any order, the MAC taking each as it comes and padding the additional data's total
// when text follows it, as chacha20_poly1305_aead_cipher does.
type ChaChaPoly struct {
	key            [32]byte
	nonce          [12]byte
	c              *ChaCha20
	mac            *poly1305.MAC
	aadLen, txtLen uint64
	aad            bool
}

func NewChaChaPoly(key, nonce []byte) *ChaChaPoly {
	p := &ChaChaPoly{}
	copy(p.key[:], key)
	copy(p.nonce[:], nonce)
	return p
}

var zero16 [16]byte

func (p *ChaChaPoly) init() {
	if p.mac != nil {
		return
	}
	var iv [16]byte
	copy(iv[4:], p.nonce[:])
	p.c = NewChaCha20(p.key[:], iv[:])
	blk := p.c.Block()
	var mk [32]byte
	copy(mk[:], blk[:32])
	p.mac = poly1305.New(&mk)
	p.aadLen, p.txtLen = 0, 0
}

func (p *ChaChaPoly) padAAD() {
	if p.aad {
		if r := p.aadLen % 16; r != 0 {
			p.mac.Write(zero16[:16-r])
		}
		p.aad = false
	}
}

func (p *ChaChaPoly) AAD(a []byte) {
	p.init()
	p.mac.Write(a)
	p.aadLen += uint64(len(a))
	p.aad = true
}

func (p *ChaChaPoly) Crypt(dst, src []byte, decrypt bool) {
	p.init()
	p.padAAD()
	if decrypt {
		p.mac.Write(src)
		p.c.XORKeyStream(dst, src)
	} else {
		p.c.XORKeyStream(dst, src)
		p.mac.Write(dst[:len(src)])
	}
	p.txtLen += uint64(len(src))
}

// Tag ends the message: the full tag, and a fresh MAC for whatever comes after.
func (p *ChaChaPoly) Tag() [16]byte {
	p.init()
	p.padAAD()
	if r := p.txtLen % 16; r != 0 {
		p.mac.Write(zero16[:16-r])
	}
	var lens [16]byte
	binary.LittleEndian.PutUint64(lens[:8], p.aadLen)
	binary.LittleEndian.PutUint64(lens[8:], p.txtLen)
	p.mac.Write(lens[:])
	var t [16]byte
	p.mac.Sum(t[:0])
	p.mac = nil
	return t
}

// Verify ends a decryption: whether its tag starts with want.
func (p *ChaChaPoly) Verify(want []byte) bool {
	t := p.Tag()
	return subtle.ConstantTimeCompare(t[:len(want)], want) == 1
}
