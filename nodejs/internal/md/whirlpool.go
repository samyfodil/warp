package md

import (
	"encoding/binary"
	"hash"
	"math/bits"
)

// Whirlpool (Barreto and Rijmen, the 2003 version ISO/IEC 10118-3 adopted): the block cipher W in
// Miyaguchi–Preneel mode over 64-byte blocks, the length padded to 256 bits.
type whirlpool struct {
	h   [8]uint64
	x   [64]byte
	nx  int
	len [2]uint64 // bytes, low word first
}

// NewWhirlpool is Whirlpool.
func NewWhirlpool() hash.Hash { return &whirlpool{} }

func (d *whirlpool) Reset()                      { *d = whirlpool{} }
func (d *whirlpool) Size() int                   { return 64 }
func (d *whirlpool) BlockSize() int              { return 64 }
func (d *whirlpool) Clone() (hash.Cloner, error) { return clone(d) }

func (d *whirlpool) Write(p []byte) (int, error) {
	n := len(p)
	var carry uint64
	d.len[0], carry = bits.Add64(d.len[0], uint64(n), 0)
	d.len[1] += carry
	if d.nx > 0 {
		c := copy(d.x[d.nx:], p)
		d.nx += c
		p = p[c:]
		if d.nx < 64 {
			return n, nil
		}
		d.block(d.x[:])
		d.nx = 0
	}
	for ; len(p) >= 64; p = p[64:] {
		d.block(p[:64])
	}
	d.nx = copy(d.x[:], p)
	return n, nil
}

func (d *whirlpool) Sum(in []byte) []byte {
	c := *d
	lo, hi := c.len[0]<<3, c.len[1]<<3|c.len[0]>>61
	c.x[c.nx] = 0x80
	c.nx++
	if c.nx > 32 {
		clear(c.x[c.nx:])
		c.block(c.x[:])
		c.nx = 0
	}
	clear(c.x[c.nx:])
	binary.BigEndian.PutUint64(c.x[48:], hi)
	binary.BigEndian.PutUint64(c.x[56:], lo)
	c.block(c.x[:])
	for _, v := range c.h {
		in = binary.BigEndian.AppendUint64(in, v)
	}
	return in
}

// whirlpoolC are the circulant matrix cir(1, 1, 4, 1, 8, 5, 2, 9) applied to each S-box output,
// rotated a byte further per table; whirlpoolRC the round constants.
var (
	whirlpoolC  [8][256]uint64
	whirlpoolRC [11]uint64
)

func init() {
	// The S-box from its mini-boxes E, its inverse and R.
	e := [16]byte{0x1, 0xb, 0x9, 0xc, 0xd, 0x6, 0xf, 0x3, 0xe, 0x8, 0x7, 0x4, 0xa, 0x2, 0x5, 0x0}
	r := [16]byte{0x7, 0xc, 0xb, 0xd, 0xe, 0x4, 0x9, 0xf, 0x6, 0x3, 0x8, 0xa, 0x2, 0x5, 0x1, 0x0}
	var einv [16]byte
	for i, v := range e {
		einv[v] = byte(i)
	}
	var s [256]byte
	for u := range 256 {
		a, b := e[u>>4], einv[u&15]
		t := r[a^b]
		s[u] = e[a^t]<<4 | einv[b^t]
	}
	// Multiplication in GF(2^8) modulo x^8 + x^4 + x^3 + x^2 + 1.
	mul := func(a byte, n int) byte {
		var p byte
		for ; n > 0; n >>= 1 {
			if n&1 != 0 {
				p ^= a
			}
			hi := a & 0x80
			a <<= 1
			if hi != 0 {
				a ^= 0x1d
			}
		}
		return p
	}
	for x := range 256 {
		v := s[x]
		c := uint64(v)<<56 | uint64(v)<<48 | uint64(mul(v, 4))<<40 | uint64(v)<<32 |
			uint64(mul(v, 8))<<24 | uint64(mul(v, 5))<<16 | uint64(mul(v, 2))<<8 | uint64(mul(v, 9))
		for t := range 8 {
			whirlpoolC[t][x] = bits.RotateLeft64(c, -8*t)
		}
	}
	for round := 1; round <= 10; round++ {
		whirlpoolRC[round] = binary.BigEndian.Uint64(s[8*(round-1):])
	}
}

// whirlpoolRound is the round function on a state of eight rows: substitution, the cyclic shift of
// the columns and the mixing of the rows, then key addition.
func whirlpoolRound(st, key *[8]uint64) [8]uint64 {
	var out [8]uint64
	for i := range 8 {
		v := key[i]
		for t := range 8 {
			v ^= whirlpoolC[t][byte(st[(i-t)&7]>>(56-8*t))]
		}
		out[i] = v
	}
	return out
}

func (d *whirlpool) block(p []byte) {
	var m, k, st [8]uint64
	for i := range 8 {
		m[i] = binary.BigEndian.Uint64(p[8*i:])
		k[i] = d.h[i]
		st[i] = m[i] ^ k[i]
	}
	for round := 1; round <= 10; round++ {
		rc := [8]uint64{whirlpoolRC[round]}
		k = whirlpoolRound(&k, &rc)
		st = whirlpoolRound(&st, &k)
	}
	for i := range 8 {
		d.h[i] ^= st[i] ^ m[i]
	}
}
