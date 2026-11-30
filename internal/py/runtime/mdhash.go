package runtime

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// RIPEMD-160 and SM3 (GB/T 32905-2016), the two digests CPython's OpenSSL build offers that Go's
// standard library lacks. Both are Merkle-Damgard hashes over 64-byte blocks of 32-bit words,
// sharing mdHash; RIPEMD-160 is little-endian, SM3 big-endian.

type mdHash struct {
	h      [8]uint32
	words  int // the state's words (5 or 8)
	buf    [64]byte
	n      int
	length uint64
	big    bool
	comp   func(h *[8]uint32, block []byte)
}

func (d *mdHash) Write(p []byte) (int, error) {
	n := len(p)
	d.length += uint64(n)
	for len(p) > 0 {
		k := copy(d.buf[d.n:], p)
		d.n += k
		p = p[k:]
		if d.n == 64 {
			d.comp(&d.h, d.buf[:])
			d.n = 0
		}
	}
	return n, nil
}

func (d *mdHash) Sum(in []byte) []byte {
	c := *d
	var pad [72]byte
	pad[0] = 0x80
	padLen := 56 - c.n
	if c.n >= 56 {
		padLen += 64
	}
	bitsLen := c.length * 8
	if c.big {
		binary.BigEndian.PutUint64(pad[padLen:], bitsLen)
	} else {
		binary.LittleEndian.PutUint64(pad[padLen:], bitsLen)
	}
	c.Write(pad[:padLen+8])
	out := make([]byte, 4*c.words)
	for i := 0; i < c.words; i++ {
		if c.big {
			binary.BigEndian.PutUint32(out[4*i:], c.h[i])
		} else {
			binary.LittleEndian.PutUint32(out[4*i:], c.h[i])
		}
	}
	return append(in, out...)
}

func (d *mdHash) Size() int      { return 4 * d.words }
func (d *mdHash) BlockSize() int { return 64 }

func (d *mdHash) MarshalBinary() ([]byte, error) {
	out := make([]byte, 0, 32+64+9)
	for _, w := range d.h {
		out = binary.LittleEndian.AppendUint32(out, w)
	}
	out = append(out, d.buf[:]...)
	out = append(out, byte(d.n))
	return binary.LittleEndian.AppendUint64(out, d.length), nil
}

func (d *mdHash) UnmarshalBinary(b []byte) error {
	if len(b) != 32+64+9 {
		return errors.New("mdhash: bad state")
	}
	for i := range d.h {
		d.h[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	copy(d.buf[:], b[32:96])
	d.n = int(b[96])
	d.length = binary.LittleEndian.Uint64(b[97:])
	return nil
}

func newRIPEMD160() *mdHash {
	return &mdHash{h: [8]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0}, words: 5, comp: ripemdBlock}
}

func (d *mdHash) Reset() {
	if d.words == 5 {
		*d = *newRIPEMD160()
	} else {
		*d = *newSM3()
	}
}

var ripemdR = [80]uint8{
	0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15,
	7, 4, 13, 1, 10, 6, 15, 3, 12, 0, 9, 5, 2, 14, 11, 8,
	3, 10, 14, 4, 9, 15, 8, 1, 2, 7, 0, 6, 13, 11, 5, 12,
	1, 9, 11, 10, 0, 8, 12, 4, 13, 3, 7, 15, 14, 5, 6, 2,
	4, 0, 5, 9, 7, 12, 2, 10, 14, 1, 3, 8, 11, 6, 15, 13,
}
var ripemdRP = [80]uint8{
	5, 14, 7, 0, 9, 2, 11, 4, 13, 6, 15, 8, 1, 10, 3, 12,
	6, 11, 3, 7, 0, 13, 5, 10, 14, 15, 8, 12, 4, 9, 1, 2,
	15, 5, 1, 3, 7, 14, 6, 9, 11, 8, 12, 2, 10, 0, 4, 13,
	8, 6, 4, 1, 3, 11, 15, 0, 5, 12, 2, 13, 9, 7, 10, 14,
	12, 15, 10, 4, 1, 5, 8, 7, 6, 2, 13, 14, 0, 3, 9, 11,
}
var ripemdS = [80]uint8{
	11, 14, 15, 12, 5, 8, 7, 9, 11, 13, 14, 15, 6, 7, 9, 8,
	7, 6, 8, 13, 11, 9, 7, 15, 7, 12, 15, 9, 11, 7, 13, 12,
	11, 13, 6, 7, 14, 9, 13, 15, 14, 8, 13, 6, 5, 12, 7, 5,
	11, 12, 14, 15, 14, 15, 9, 8, 9, 14, 5, 6, 8, 6, 5, 12,
	9, 15, 5, 11, 6, 8, 13, 12, 5, 12, 13, 14, 11, 8, 5, 6,
}
var ripemdSP = [80]uint8{
	8, 9, 9, 11, 13, 15, 15, 5, 7, 7, 8, 11, 14, 14, 12, 6,
	9, 13, 15, 7, 12, 8, 9, 11, 7, 7, 12, 7, 6, 15, 13, 11,
	9, 7, 15, 11, 8, 6, 6, 14, 12, 13, 5, 14, 13, 13, 7, 5,
	15, 5, 8, 11, 14, 14, 6, 14, 6, 9, 12, 9, 12, 5, 15, 8,
	8, 5, 12, 9, 12, 5, 14, 6, 8, 13, 6, 5, 15, 13, 11, 11,
}
var ripemdK = [5]uint32{0x00000000, 0x5a827999, 0x6ed9eba1, 0x8f1bbcdc, 0xa953fd4e}
var ripemdKP = [5]uint32{0x50a28be6, 0x5c4dd124, 0x6d703ef3, 0x7a6d76e9, 0x00000000}

func ripemdF(j int, x, y, z uint32) uint32 {
	switch j / 16 {
	case 0:
		return x ^ y ^ z
	case 1:
		return x&y | ^x&z
	case 2:
		return (x | ^y) ^ z
	case 3:
		return x&z | y&^z
	}
	return x ^ (y | ^z)
}

func ripemdBlock(h *[8]uint32, block []byte) {
	var x [16]uint32
	for i := range x {
		x[i] = binary.LittleEndian.Uint32(block[4*i:])
	}
	al, bl, cl, dl, el := h[0], h[1], h[2], h[3], h[4]
	ar, br, cr, dr, er := al, bl, cl, dl, el
	for j := 0; j < 80; j++ {
		t := bits.RotateLeft32(al+ripemdF(j, bl, cl, dl)+x[ripemdR[j]]+ripemdK[j/16], int(ripemdS[j])) + el
		al, el, dl, cl, bl = el, dl, bits.RotateLeft32(cl, 10), bl, t
		t = bits.RotateLeft32(ar+ripemdF(79-j, br, cr, dr)+x[ripemdRP[j]]+ripemdKP[j/16], int(ripemdSP[j])) + er
		ar, er, dr, cr, br = er, dr, bits.RotateLeft32(cr, 10), br, t
	}
	t := h[1] + cl + dr
	h[1] = h[2] + dl + er
	h[2] = h[3] + el + ar
	h[3] = h[4] + al + br
	h[4] = h[0] + bl + cr
	h[0] = t
}

func newSM3() *mdHash {
	return &mdHash{h: [8]uint32{0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600, 0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e},
		words: 8, big: true, comp: sm3Block}
}

func sm3Block(h *[8]uint32, block []byte) {
	var w [68]uint32
	var w1 [64]uint32
	for i := 0; i < 16; i++ {
		w[i] = binary.BigEndian.Uint32(block[4*i:])
	}
	p1 := func(x uint32) uint32 { return x ^ bits.RotateLeft32(x, 15) ^ bits.RotateLeft32(x, 23) }
	p0 := func(x uint32) uint32 { return x ^ bits.RotateLeft32(x, 9) ^ bits.RotateLeft32(x, 17) }
	for i := 16; i < 68; i++ {
		w[i] = p1(w[i-16]^w[i-9]^bits.RotateLeft32(w[i-3], 15)) ^ bits.RotateLeft32(w[i-13], 7) ^ w[i-6]
	}
	for i := 0; i < 64; i++ {
		w1[i] = w[i] ^ w[i+4]
	}
	a, b, c, d, e, f, g, hh := h[0], h[1], h[2], h[3], h[4], h[5], h[6], h[7]
	for j := 0; j < 64; j++ {
		t := uint32(0x79cc4519)
		if j >= 16 {
			t = 0x7a879d8a
		}
		ss1 := bits.RotateLeft32(bits.RotateLeft32(a, 12)+e+bits.RotateLeft32(t, j%32), 7)
		ss2 := ss1 ^ bits.RotateLeft32(a, 12)
		var ff, gg uint32
		if j < 16 {
			ff, gg = a^b^c, e^f^g
		} else {
			ff, gg = a&b|a&c|b&c, e&f|^e&g
		}
		tt1 := ff + d + ss2 + w1[j]
		tt2 := gg + hh + ss1 + w[j]
		d, c, b, a = c, bits.RotateLeft32(b, 9), a, tt1
		hh, g, f, e = g, bits.RotateLeft32(f, 19), e, p0(tt2)
	}
	h[0] ^= a
	h[1] ^= b
	h[2] ^= c
	h[3] ^= d
	h[4] ^= e
	h[5] ^= f
	h[6] ^= g
	h[7] ^= hh
}
