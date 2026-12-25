package md

import (
	"encoding/binary"
	"hash"
	"math/bits"
)

// MD4 (RFC 1320).
type md4 struct {
	h [4]uint32
	buffer
}

// NewMD4 is MD4.
func NewMD4() hash.Hash {
	d := &md4{}
	d.Reset()
	return d
}

func (d *md4) Reset() {
	d.h = [4]uint32{0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476}
	d.buffer = buffer{}
}

func (d *md4) Size() int                   { return 16 }
func (d *md4) BlockSize() int              { return 64 }
func (d *md4) Clone() (hash.Cloner, error) { return clone(d) }
func (d *md4) Write(p []byte) (int, error) { d.write(p, d.blocks); return len(p), nil }
func (d *md4) Sum(in []byte) []byte {
	c := *d
	c.pad(false, c.blocks)
	for _, v := range c.h {
		in = binary.LittleEndian.AppendUint32(in, v)
	}
	return in
}

var (
	md4Order2 = [16]uint8{0, 4, 8, 12, 1, 5, 9, 13, 2, 6, 10, 14, 3, 7, 11, 15}
	md4Order3 = [16]uint8{0, 8, 4, 12, 2, 10, 6, 14, 1, 9, 5, 13, 3, 11, 7, 15}
	md4Shift  = [3][4]int{{3, 7, 11, 19}, {3, 5, 9, 13}, {3, 9, 11, 15}}
)

func (d *md4) blocks(p []byte) {
	for ; len(p) >= 64; p = p[64:] {
		var x [16]uint32
		for i := range x {
			x[i] = binary.LittleEndian.Uint32(p[4*i:])
		}
		a, b, c, e := d.h[0], d.h[1], d.h[2], d.h[3]
		for i := range 16 {
			a = bits.RotateLeft32(a+(b&c|^b&e)+x[i], md4Shift[0][i%4])
			a, b, c, e = e, a, b, c
		}
		for i := range 16 {
			a = bits.RotateLeft32(a+(b&c|b&e|c&e)+x[md4Order2[i]]+0x5a827999, md4Shift[1][i%4])
			a, b, c, e = e, a, b, c
		}
		for i := range 16 {
			a = bits.RotateLeft32(a+(b^c^e)+x[md4Order3[i]]+0x6ed9eba1, md4Shift[2][i%4])
			a, b, c, e = e, a, b, c
		}
		d.h[0] += a
		d.h[1] += b
		d.h[2] += c
		d.h[3] += e
	}
}
