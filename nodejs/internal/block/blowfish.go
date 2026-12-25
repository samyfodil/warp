package block

import (
	"crypto/cipher"
	"encoding/binary"
)

type blowfish struct {
	p [18]uint32
	s [4][256]uint32
}

// NewBlowfish is Blowfish with OpenSSL's key handling: the key's bytes, cycled, fill the P-array,
// so a key past 72 bytes uses its first 72.
func NewBlowfish(key []byte) cipher.Block {
	c := &blowfish{p: bfP, s: [4][256]uint32{bfS0, bfS1, bfS2, bfS3}}
	key = key[:min(len(key), 72)]
	j := 0
	for i := range c.p {
		var d uint32
		for range 4 {
			var b byte
			if len(key) > 0 {
				b = key[j]
				j = (j + 1) % len(key)
			}
			d = d<<8 | uint32(b)
		}
		c.p[i] ^= d
	}
	var l, r uint32
	for i := 0; i < len(c.p); i += 2 {
		l, r = c.encrypt(l, r)
		c.p[i], c.p[i+1] = l, r
	}
	for i := range c.s {
		for j := 0; j < 256; j += 2 {
			l, r = c.encrypt(l, r)
			c.s[i][j], c.s[i][j+1] = l, r
		}
	}
	return c
}

func (c *blowfish) f(x uint32) uint32 {
	return (c.s[0][x>>24] + c.s[1][x>>16&0xff]) ^ c.s[2][x>>8&0xff] + c.s[3][x&0xff]
}

func (c *blowfish) encrypt(l, r uint32) (uint32, uint32) {
	for i := 0; i < 16; i += 2 {
		l ^= c.p[i]
		r ^= c.f(l)
		r ^= c.p[i+1]
		l ^= c.f(r)
	}
	return r ^ c.p[17], l ^ c.p[16]
}

func (c *blowfish) decrypt(l, r uint32) (uint32, uint32) {
	for i := 17; i > 1; i -= 2 {
		l ^= c.p[i]
		r ^= c.f(l)
		r ^= c.p[i-1]
		l ^= c.f(r)
	}
	return r ^ c.p[0], l ^ c.p[1]
}

func (c *blowfish) BlockSize() int { return 8 }

func (c *blowfish) Encrypt(dst, src []byte) {
	l, r := c.encrypt(binary.BigEndian.Uint32(src), binary.BigEndian.Uint32(src[4:]))
	binary.BigEndian.PutUint32(dst, l)
	binary.BigEndian.PutUint32(dst[4:], r)
}

func (c *blowfish) Decrypt(dst, src []byte) {
	l, r := c.decrypt(binary.BigEndian.Uint32(src), binary.BigEndian.Uint32(src[4:]))
	binary.BigEndian.PutUint32(dst, l)
	binary.BigEndian.PutUint32(dst[4:], r)
}
