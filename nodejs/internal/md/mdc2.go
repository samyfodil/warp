package md

import (
	"crypto/des"
	"hash"
)

// MDC-2 (ISO/IEC 10118-2) over DES, as OpenSSL's MDC2 computes it: two DES encryptions of each
// 8-byte block, keyed by the two halves of the state with their second and third bits fixed, whose
// outputs (xored with the block) swap right halves; a last partial block is padded with zeros.
type mdc2 struct {
	h, hh [8]byte
	x     [8]byte
	nx    int
}

// NewMDC2 is MDC-2.
func NewMDC2() hash.Hash {
	d := &mdc2{}
	d.Reset()
	return d
}

func (d *mdc2) Reset() {
	*d = mdc2{}
	for i := range 8 {
		d.h[i], d.hh[i] = 0x52, 0x25
	}
}

func (d *mdc2) Size() int                   { return 16 }
func (d *mdc2) BlockSize() int              { return 8 }
func (d *mdc2) Clone() (hash.Cloner, error) { return clone(d) }

func (d *mdc2) Write(p []byte) (int, error) {
	n := len(p)
	if d.nx > 0 {
		c := copy(d.x[d.nx:], p)
		d.nx += c
		p = p[c:]
		if d.nx < 8 {
			return n, nil
		}
		d.block(d.x[:])
		d.nx = 0
	}
	for ; len(p) >= 8; p = p[8:] {
		d.block(p[:8])
	}
	d.nx = copy(d.x[:], p)
	return n, nil
}

func (d *mdc2) Sum(in []byte) []byte {
	c := *d
	if c.nx > 0 {
		clear(c.x[c.nx:])
		c.block(c.x[:])
	}
	return append(append(in, c.h[:]...), c.hh[:]...)
}

func (d *mdc2) block(p []byte) {
	d.h[0] = d.h[0]&0x9f | 0x40
	d.hh[0] = d.hh[0]&0x9f | 0x20
	var a, b [8]byte
	des1, err := des.NewCipher(d.h[:])
	if err != nil {
		panic(err)
	}
	des2, err := des.NewCipher(d.hh[:])
	if err != nil {
		panic(err)
	}
	des1.Encrypt(a[:], p)
	des2.Encrypt(b[:], p)
	for i := range 8 {
		a[i] ^= p[i]
		b[i] ^= p[i]
	}
	copy(d.h[:4], a[:4])
	copy(d.h[4:], b[4:])
	copy(d.hh[:4], b[:4])
	copy(d.hh[4:], a[4:])
}
