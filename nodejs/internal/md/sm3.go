package md

import (
	"encoding/binary"
	"hash"
	"math/bits"
)

// SM3 (GB/T 32905-2016).
type sm3 struct {
	h [8]uint32
	buffer
}

// NewSM3 is SM3.
func NewSM3() hash.Hash {
	d := &sm3{}
	d.Reset()
	return d
}

func (d *sm3) Reset() {
	d.h = [8]uint32{0x7380166f, 0x4914b2b9, 0x172442d7, 0xda8a0600, 0xa96f30bc, 0x163138aa, 0xe38dee4d, 0xb0fb0e4e}
	d.buffer = buffer{}
}

func (d *sm3) Size() int                   { return 32 }
func (d *sm3) BlockSize() int              { return 64 }
func (d *sm3) Clone() (hash.Cloner, error) { return clone(d) }
func (d *sm3) Write(p []byte) (int, error) { d.write(p, d.blocks); return len(p), nil }
func (d *sm3) Sum(in []byte) []byte {
	c := *d
	c.pad(true, c.blocks)
	for _, v := range c.h {
		in = binary.BigEndian.AppendUint32(in, v)
	}
	return in
}

func sm3P0(x uint32) uint32 { return x ^ bits.RotateLeft32(x, 9) ^ bits.RotateLeft32(x, 17) }
func sm3P1(x uint32) uint32 { return x ^ bits.RotateLeft32(x, 15) ^ bits.RotateLeft32(x, 23) }

func (d *sm3) blocks(p []byte) {
	for ; len(p) >= 64; p = p[64:] {
		var w [68]uint32
		for i := range 16 {
			w[i] = binary.BigEndian.Uint32(p[4*i:])
		}
		for j := 16; j < 68; j++ {
			w[j] = sm3P1(w[j-16]^w[j-9]^bits.RotateLeft32(w[j-3], 15)) ^ bits.RotateLeft32(w[j-13], 7) ^ w[j-6]
		}
		a, b, c, e, f, g, h, k := d.h[0], d.h[1], d.h[2], d.h[3], d.h[4], d.h[5], d.h[6], d.h[7]
		for j := range 64 {
			t, ff, gg := uint32(0x79cc4519), a^b^c, f^g^h
			if j >= 16 {
				t, ff, gg = 0x7a879d8a, a&b|a&c|b&c, f&g|^f&h
			}
			ss1 := bits.RotateLeft32(bits.RotateLeft32(a, 12)+f+bits.RotateLeft32(t, j%32), 7)
			ss2 := ss1 ^ bits.RotateLeft32(a, 12)
			tt1 := ff + e + ss2 + (w[j] ^ w[j+4])
			tt2 := gg + k + ss1 + w[j]
			e, c, b, a = c, bits.RotateLeft32(b, 9), a, tt1
			k, h, g, f = h, bits.RotateLeft32(g, 19), f, sm3P0(tt2)
		}
		for i, v := range [8]uint32{a, b, c, e, f, g, h, k} {
			d.h[i] ^= v
		}
	}
}
