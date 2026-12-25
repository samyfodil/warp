package block

import (
	"crypto/cipher"
	"encoding/binary"
)

type idea struct{ ek, dk [52]uint16 }

// NewIDEA is IDEA with a 16-byte key.
func NewIDEA(key []byte) (cipher.Block, error) {
	if len(key) != 16 {
		return nil, KeySizeError(len(key))
	}
	c := &idea{}
	// The subkeys are the key's 16-bit words, then the words of the key rotated left by 25 bits
	// each time.
	k := load128(key)
	for i := range 52 {
		if i > 0 && i%8 == 0 {
			k = k.rotl(25)
		}
		b := k.bytes()
		c.ek[i] = binary.BigEndian.Uint16(b[2*(i%8):])
	}
	// Decryption runs the rounds backwards: multiplicative and additive inverses, with each
	// middle round's two additive keys swapped.
	for r := range 9 {
		e := 48 - 6*r
		a, b := c.ek[e+1], c.ek[e+2]
		if r > 0 && r < 8 {
			a, b = b, a
		}
		c.dk[6*r] = ideaInv(c.ek[e])
		c.dk[6*r+1] = -a
		c.dk[6*r+2] = -b
		c.dk[6*r+3] = ideaInv(c.ek[e+3])
		if r < 8 {
			c.dk[6*r+4] = c.ek[e-2]
			c.dk[6*r+5] = c.ek[e-1]
		}
	}
	return c, nil
}

// ideaMul is multiplication modulo 2^16+1, with 0 standing for 2^16.
func ideaMul(a, b uint16) uint16 {
	if a == 0 {
		return 1 - b
	}
	if b == 0 {
		return 1 - a
	}
	p := uint32(a) * uint32(b)
	lo, hi := uint16(p), uint16(p>>16)
	r := lo - hi
	if lo < hi {
		r++
	}
	return r
}

// ideaInv is the inverse of x for ideaMul.
func ideaInv(x uint16) uint16 {
	if x <= 1 {
		return x
	}
	// x^(p-2) modulo the prime p = 2^16+1.
	r, b := uint64(1), uint64(x)
	for e := 0x10001 - 2; e > 0; e >>= 1 {
		if e&1 == 1 {
			r = r * b % 0x10001
		}
		b = b * b % 0x10001
	}
	return uint16(r)
}

func (c *idea) BlockSize() int { return 8 }

func (c *idea) Encrypt(dst, src []byte) { ideaCrypt(dst, src, &c.ek) }

func (c *idea) Decrypt(dst, src []byte) { ideaCrypt(dst, src, &c.dk) }

func ideaCrypt(dst, src []byte, k *[52]uint16) {
	x1 := binary.BigEndian.Uint16(src)
	x2 := binary.BigEndian.Uint16(src[2:])
	x3 := binary.BigEndian.Uint16(src[4:])
	x4 := binary.BigEndian.Uint16(src[6:])
	for r := range 8 {
		k := k[6*r:]
		x1 = ideaMul(x1, k[0])
		x2 += k[1]
		x3 += k[2]
		x4 = ideaMul(x4, k[3])
		t0 := ideaMul(x1^x3, k[4])
		t1 := ideaMul(t0+(x2^x4), k[5])
		t0 += t1
		x1 ^= t1
		x4 ^= t0
		x2, x3 = x3^t1, x2^t0
	}
	binary.BigEndian.PutUint16(dst, ideaMul(x1, k[48]))
	binary.BigEndian.PutUint16(dst[2:], x3+k[49])
	binary.BigEndian.PutUint16(dst[4:], x2+k[50])
	binary.BigEndian.PutUint16(dst[6:], ideaMul(x4, k[51]))
}
