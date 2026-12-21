package block

import (
	"crypto/cipher"
	"encoding/binary"
	"math/bits"
)

type cast5 struct {
	km     [16]uint32
	kr     [16]int
	rounds int
}

// NewCAST5 is CAST5 (RFC 2144) with OpenSSL's key handling: a key is zero-padded, or cut, to 16
// bytes, and one of 10 bytes or less takes 12 rounds.
func NewCAST5(key []byte) cipher.Block {
	var x [16]byte
	n := copy(x[:], key)
	c := &cast5{rounds: 16}
	if n <= 10 {
		c.rounds = 12
	}
	var t [8]uint32
	for i := range 4 {
		t[i] = binary.BigEndian.Uint32(x[4*i:])
	}
	// byteAt is byte i of x (i < 16) or z (i >= 16), the two halves of t.
	byteAt := func(i uint8) uint32 { return t[i>>2] >> (24 - 8*(i&3)) & 0xff }
	var k [32]uint32
	ki := 0
	for range 2 {
		for _, round := range cast5Schedule {
			for j, a := range round.a {
				w := t[a[1]]
				w ^= cast5S[4][byteAt(a[2])] ^ cast5S[5][byteAt(a[3])] ^ cast5S[6][byteAt(a[4])] ^ cast5S[7][byteAt(a[5])]
				w ^= cast5S[[4]int{6, 7, 4, 5}[j]][byteAt(a[6])]
				t[a[0]] = w
			}
			for j, b := range round.b {
				k[ki] = cast5S[4][byteAt(b[0])] ^ cast5S[5][byteAt(b[1])] ^ cast5S[6][byteAt(b[2])] ^
					cast5S[7][byteAt(b[3])] ^ cast5S[4+j][byteAt(b[4])]
				ki++
			}
		}
	}
	for i := range 16 {
		c.km[i] = k[i]
		c.kr[i] = int(k[16+i] & 0x1f)
	}
	return c
}

// cast5Schedule is the key schedule of RFC 2144 section 2.4, from golang.org/x/crypto/cast5.
// Each round's a lines are "z0z1z2z3 = x0x1x2x3 ^ S5[xD] ^ S6[xF] ^ S7[xC] ^ S8[xE] ^ S7[x8]":
// the word written, the word read (x is words 0 to 3, z 4 to 7), then the bytes looked up (x is
// bytes 0 to 15, z 16 to 31). Its b lines are "K1 = S5[z8] ^ S6[z9] ^ S7[z7] ^ S8[z6] ^ S5[z2]":
// the bytes looked up.
var cast5Schedule = [4]struct {
	a [4][7]uint8
	b [4][5]uint8
}{
	{
		[4][7]uint8{
			{4, 0, 0xd, 0xf, 0xc, 0xe, 0x8},
			{5, 2, 16 + 0, 16 + 2, 16 + 1, 16 + 3, 0xa},
			{6, 3, 16 + 7, 16 + 6, 16 + 5, 16 + 4, 9},
			{7, 1, 16 + 0xa, 16 + 9, 16 + 0xb, 16 + 8, 0xb},
		},
		[4][5]uint8{
			{16 + 8, 16 + 9, 16 + 7, 16 + 6, 16 + 2},
			{16 + 0xa, 16 + 0xb, 16 + 5, 16 + 4, 16 + 6},
			{16 + 0xc, 16 + 0xd, 16 + 3, 16 + 2, 16 + 9},
			{16 + 0xe, 16 + 0xf, 16 + 1, 16 + 0, 16 + 0xc},
		},
	},
	{
		[4][7]uint8{
			{0, 6, 16 + 5, 16 + 7, 16 + 4, 16 + 6, 16 + 0},
			{1, 4, 0, 2, 1, 3, 16 + 2},
			{2, 5, 7, 6, 5, 4, 16 + 1},
			{3, 7, 0xa, 9, 0xb, 8, 16 + 3},
		},
		[4][5]uint8{
			{3, 2, 0xc, 0xd, 8},
			{1, 0, 0xe, 0xf, 0xd},
			{7, 6, 8, 9, 3},
			{5, 4, 0xa, 0xb, 7},
		},
	},
	{
		[4][7]uint8{
			{4, 0, 0xd, 0xf, 0xc, 0xe, 8},
			{5, 2, 16 + 0, 16 + 2, 16 + 1, 16 + 3, 0xa},
			{6, 3, 16 + 7, 16 + 6, 16 + 5, 16 + 4, 9},
			{7, 1, 16 + 0xa, 16 + 9, 16 + 0xb, 16 + 8, 0xb},
		},
		[4][5]uint8{
			{16 + 3, 16 + 2, 16 + 0xc, 16 + 0xd, 16 + 9},
			{16 + 1, 16 + 0, 16 + 0xe, 16 + 0xf, 16 + 0xc},
			{16 + 7, 16 + 6, 16 + 8, 16 + 9, 16 + 2},
			{16 + 5, 16 + 4, 16 + 0xa, 16 + 0xb, 16 + 6},
		},
	},
	{
		[4][7]uint8{
			{0, 6, 16 + 5, 16 + 7, 16 + 4, 16 + 6, 16 + 0},
			{1, 4, 0, 2, 1, 3, 16 + 2},
			{2, 5, 7, 6, 5, 4, 16 + 1},
			{3, 7, 0xa, 9, 0xb, 8, 16 + 3},
		},
		[4][5]uint8{
			{8, 9, 7, 6, 3},
			{0xa, 0xb, 5, 4, 7},
			{0xc, 0xd, 3, 2, 8},
			{0xe, 0xf, 1, 0, 0xd},
		},
	},
}

// f is round i's function: RFC 2144's f1, f2 and f3 in turn.
func (c *cast5) f(i int, d uint32) uint32 {
	var x uint32
	switch i % 3 {
	case 0:
		x = c.km[i] + d
	case 1:
		x = c.km[i] ^ d
	default:
		x = c.km[i] - d
	}
	x = bits.RotateLeft32(x, c.kr[i])
	s1, s2, s3, s4 := cast5S[0][x>>24], cast5S[1][x>>16&0xff], cast5S[2][x>>8&0xff], cast5S[3][x&0xff]
	switch i % 3 {
	case 0:
		return (s1 ^ s2) - s3 + s4
	case 1:
		return (s1 - s2) + s3 ^ s4
	default:
		return (s1 + s2) ^ s3 - s4
	}
}

func (c *cast5) BlockSize() int { return 8 }

func (c *cast5) Encrypt(dst, src []byte) {
	l, r := binary.BigEndian.Uint32(src), binary.BigEndian.Uint32(src[4:])
	for i := range c.rounds {
		l, r = r, l^c.f(i, r)
	}
	binary.BigEndian.PutUint32(dst, r)
	binary.BigEndian.PutUint32(dst[4:], l)
}

func (c *cast5) Decrypt(dst, src []byte) {
	l, r := binary.BigEndian.Uint32(src), binary.BigEndian.Uint32(src[4:])
	for i := c.rounds - 1; i >= 0; i-- {
		l, r = r, l^c.f(i, r)
	}
	binary.BigEndian.PutUint32(dst, r)
	binary.BigEndian.PutUint32(dst[4:], l)
}
