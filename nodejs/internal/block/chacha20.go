package block

import (
	"crypto/subtle"
	"encoding/binary"
	"math/bits"
)

// ChaCha20 is OpenSSL's ChaCha20 stream: the 16-byte IV is the 32-bit block counter, little
// endian, then the 96-bit nonce, and a counter run past 2^32-1 carries into the nonce's first
// word, as OpenSSL's chacha20_cipher does.
type ChaCha20 struct {
	key [8]uint32
	ctr [4]uint32
	buf [64]byte
	n   int
}

func NewChaCha20(key, iv []byte) *ChaCha20 {
	c := &ChaCha20{n: 64}
	for i := range c.key {
		c.key[i] = binary.LittleEndian.Uint32(key[4*i:])
	}
	for i := range c.ctr {
		c.ctr[i] = binary.LittleEndian.Uint32(iv[4*i:])
	}
	return c
}

func (c *ChaCha20) XORKeyStream(dst, src []byte) {
	if c.n < 64 {
		k := subtle.XORBytes(dst, src, c.buf[c.n:])
		c.n += k
		dst, src = dst[k:], src[k:]
	}
	for len(src) > 0 {
		c.next()
		k := subtle.XORBytes(dst, src, c.buf[:])
		c.n = k
		dst, src = dst[k:], src[k:]
	}
}

// Block is the next keystream block whole: what follows starts at the block after it.
func (c *ChaCha20) Block() [64]byte {
	c.next()
	c.n = 64
	return c.buf
}

func (c *ChaCha20) next() {
	s := [16]uint32{0x61707865, 0x3320646e, 0x79622d32, 0x6b206574}
	copy(s[4:12], c.key[:])
	copy(s[12:], c.ctr[:])
	x := s
	for range 10 {
		quarter(&x, 0, 4, 8, 12)
		quarter(&x, 1, 5, 9, 13)
		quarter(&x, 2, 6, 10, 14)
		quarter(&x, 3, 7, 11, 15)
		quarter(&x, 0, 5, 10, 15)
		quarter(&x, 1, 6, 11, 12)
		quarter(&x, 2, 7, 8, 13)
		quarter(&x, 3, 4, 9, 14)
	}
	for i := range x {
		binary.LittleEndian.PutUint32(c.buf[4*i:], x[i]+s[i])
	}
	c.ctr[0]++
	if c.ctr[0] == 0 {
		c.ctr[1]++
	}
}

func quarter(x *[16]uint32, a, b, c, d int) {
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 16)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 12)
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 8)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 7)
}
