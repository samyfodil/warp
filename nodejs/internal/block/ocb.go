package block

import (
	"crypto/cipher"
	"crypto/subtle"
	"math/bits"
)

// OCB is OCB3 (RFC 7253) over a 16-byte block cipher, a stream of calls as OpenSSL's
// CRYPTO_ocb128 takes them: whole blocks of additional data and of text in any order and pieces,
// each one's last partial block at the end, then Finish.
type OCB struct {
	b cipher.Block
	// lStar, lDollar and l are L_*, L_$ and L_0, L_1, ...
	lStar, lDollar [16]byte
	l              [][16]byte
	offset         [16]byte
	checksum       [16]byte
	blocks         uint64
	aadOffset      [16]byte
	aadSum         [16]byte
	aadBlocks      uint64
}

func NewOCB(b cipher.Block) *OCB {
	o := &OCB{b: b}
	b.Encrypt(o.lStar[:], o.lStar[:])
	o.lDollar = double(o.lStar)
	o.l = append(o.l, double(o.lDollar))
	return o
}

func double(x [16]byte) (d [16]byte) {
	carry := x[0] >> 7
	for i := range 15 {
		d[i] = x[i]<<1 | x[i+1]>>7
	}
	d[15] = x[15]<<1 ^ 0x87*carry
	return d
}

func (o *OCB) li(i int) *[16]byte {
	for len(o.l) <= i {
		o.l = append(o.l, double(o.l[len(o.l)-1]))
	}
	return &o.l[i]
}

// SetIV is CRYPTO_ocb128_setiv: false for a nonce outside 1 to 15 bytes or a tag outside 1 to 16.
func (o *OCB) SetIV(iv []byte, tagLen int) bool {
	if len(iv) < 1 || len(iv) > 15 || tagLen < 1 || tagLen > 16 {
		return false
	}
	var nonce [16]byte
	nonce[0] = byte(tagLen*8%128) << 1
	nonce[15-len(iv)] |= 1
	copy(nonce[16-len(iv):], iv)
	bottom := uint(nonce[15] & 0x3f)
	nonce[15] &= 0xc0
	var stretch [24]byte
	o.b.Encrypt(stretch[:16], nonce[:])
	for i := range 8 {
		stretch[16+i] = stretch[i] ^ stretch[i+1]
	}
	byteShift, bitShift := bottom/8, bottom%8
	for i := range 16 {
		v := stretch[int(byteShift)+i] << bitShift
		if bitShift > 0 {
			v |= stretch[int(byteShift)+i+1] >> (8 - bitShift)
		}
		o.offset[i] = v
	}
	o.checksum = [16]byte{}
	o.blocks = 0
	o.aadOffset = [16]byte{}
	o.aadSum = [16]byte{}
	o.aadBlocks = 0
	return true
}

// AAD hashes additional data: its whole blocks, and a last partial one.
func (o *OCB) AAD(a []byte) {
	var t [16]byte
	for ; len(a) >= 16; a = a[16:] {
		o.aadBlocks++
		subtle.XORBytes(o.aadOffset[:], o.aadOffset[:], o.li(bits.TrailingZeros64(o.aadBlocks))[:])
		subtle.XORBytes(t[:], a[:16], o.aadOffset[:])
		o.b.Encrypt(t[:], t[:])
		subtle.XORBytes(o.aadSum[:], o.aadSum[:], t[:])
	}
	if len(a) > 0 {
		subtle.XORBytes(o.aadOffset[:], o.aadOffset[:], o.lStar[:])
		t = [16]byte{}
		copy(t[:], a)
		t[len(a)] = 0x80
		subtle.XORBytes(t[:], t[:], o.aadOffset[:])
		o.b.Encrypt(t[:], t[:])
		subtle.XORBytes(o.aadSum[:], o.aadSum[:], t[:])
	}
}

// Crypt encrypts or decrypts src into dst: its whole blocks, and a last partial one.
func (o *OCB) Crypt(dst, src []byte, decrypt bool) {
	var t [16]byte
	for ; len(src) >= 16; src, dst = src[16:], dst[16:] {
		o.blocks++
		subtle.XORBytes(o.offset[:], o.offset[:], o.li(bits.TrailingZeros64(o.blocks))[:])
		subtle.XORBytes(t[:], src[:16], o.offset[:])
		if decrypt {
			o.b.Decrypt(t[:], t[:])
		} else {
			subtle.XORBytes(o.checksum[:], o.checksum[:], src[:16])
			o.b.Encrypt(t[:], t[:])
		}
		subtle.XORBytes(dst[:16], t[:], o.offset[:])
		if decrypt {
			subtle.XORBytes(o.checksum[:], o.checksum[:], dst[:16])
		}
	}
	if len(src) > 0 {
		n := len(src)
		subtle.XORBytes(o.offset[:], o.offset[:], o.lStar[:])
		var pad [16]byte
		o.b.Encrypt(pad[:], o.offset[:])
		var plain [16]byte
		if decrypt {
			subtle.XORBytes(dst[:n], src, pad[:n])
			copy(plain[:], dst[:n])
		} else {
			copy(plain[:], src)
			subtle.XORBytes(dst[:n], src, pad[:n])
		}
		plain[n] = 0x80
		subtle.XORBytes(o.checksum[:], o.checksum[:], plain[:])
	}
}

// Tag is the full tag of what went through.
func (o *OCB) Tag() [16]byte {
	var t [16]byte
	subtle.XORBytes(t[:], o.checksum[:], o.offset[:])
	subtle.XORBytes(t[:], t[:], o.lDollar[:])
	o.b.Encrypt(t[:], t[:])
	subtle.XORBytes(t[:], t[:], o.aadSum[:])
	return t
}
