package runtime

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// BLAKE2b and BLAKE2s (RFC 7693) with the whole parameter block CPython's _blake2 takes: digest size,
// key, salt, personalization and the tree parameters (fanout, depth, leaf size, node offset, node
// depth, inner size, last node). Go's standard library has no BLAKE2, and golang.org/x/crypto's
// takes no salt, personalization or tree parameters. The state marshals to bytes, which the hash
// objects keep in the arena.

var blake2bIV = [8]uint64{
	0x6a09e667f3bcc908, 0xbb67ae8584caa73b, 0x3c6ef372fe94f82b, 0xa54ff53a5f1d36f1,
	0x510e527fade682d1, 0x9b05688c2b3e6c1f, 0x1f83d9abfb41bd6b, 0x5be0cd19137e2179,
}

var blake2sIV = [8]uint32{
	0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
}

var blake2Sigma = [12][16]byte{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	{14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3},
	{11, 8, 12, 0, 5, 2, 15, 13, 10, 14, 3, 6, 7, 1, 9, 4},
	{7, 9, 3, 1, 13, 12, 11, 14, 2, 6, 5, 10, 4, 0, 15, 8},
	{9, 0, 5, 7, 2, 4, 10, 15, 14, 1, 11, 12, 6, 8, 3, 13},
	{2, 12, 6, 10, 0, 11, 8, 3, 4, 13, 7, 5, 15, 14, 1, 9},
	{12, 5, 1, 15, 14, 13, 4, 10, 0, 7, 6, 3, 9, 2, 8, 11},
	{13, 11, 7, 14, 12, 1, 3, 9, 5, 0, 15, 4, 8, 6, 2, 10},
	{6, 15, 14, 9, 11, 3, 0, 8, 12, 2, 13, 7, 1, 4, 10, 5},
	{10, 2, 8, 4, 7, 6, 1, 5, 15, 11, 9, 14, 3, 12, 13, 0},
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	{14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3},
}

// blake2Params is the parameter block.
type blake2Params struct {
	digestSize, keyLen, fanout, depth int
	leafSize                          uint32
	nodeOffset                        uint64
	nodeDepth, innerSize              int
	salt, person                      []byte
	lastNode                          bool
}

// blake2 is either variant; s selects BLAKE2s (32-bit words, 64-byte blocks).
type blake2 struct {
	s        bool
	h        [8]uint64
	t        [2]uint64
	buf      [128]byte
	buflen   int
	outlen   int
	lastNode bool
	// init is the state after the parameter block and key, which Reset restores (hash.Hash's,
	// for Go's HMAC and PBKDF2). A state made by UnmarshalBinary has none.
	init *blake2
}

func (b *blake2) blockSize() int {
	if b.s {
		return 64
	}
	return 128
}

func newBlake2(s bool, p blake2Params, key []byte) *blake2 {
	b := &blake2{s: s, outlen: p.digestSize, lastNode: p.lastNode}
	var block [64]byte
	block[0], block[1], block[2], block[3] = byte(p.digestSize), byte(len(key)), byte(p.fanout), byte(p.depth)
	binary.LittleEndian.PutUint32(block[4:], p.leafSize)
	if s {
		// BLAKE2s: a 48-bit node offset, then node depth and inner size, an 8-byte salt and person.
		binary.LittleEndian.PutUint32(block[8:], uint32(p.nodeOffset))
		binary.LittleEndian.PutUint16(block[12:], uint16(p.nodeOffset>>32))
		block[14], block[15] = byte(p.nodeDepth), byte(p.innerSize)
		copy(block[16:24], p.salt)
		copy(block[24:32], p.person)
		for i := 0; i < 8; i++ {
			b.h[i] = uint64(blake2sIV[i] ^ binary.LittleEndian.Uint32(block[4*i:]))
		}
	} else {
		binary.LittleEndian.PutUint64(block[8:], p.nodeOffset)
		block[16], block[17] = byte(p.nodeDepth), byte(p.innerSize)
		copy(block[32:48], p.salt)
		copy(block[48:64], p.person)
		for i := 0; i < 8; i++ {
			b.h[i] = blake2bIV[i] ^ binary.LittleEndian.Uint64(block[8*i:])
		}
	}
	if len(key) > 0 {
		var kb [128]byte
		copy(kb[:], key)
		b.Write(kb[:b.blockSize()])
	}
	init := *b
	b.init = &init
	return b
}

func (b *blake2) Size() int      { return b.outlen }
func (b *blake2) BlockSize() int { return b.blockSize() }

func (b *blake2) Reset() {
	if b.init != nil {
		init := b.init
		*b = *init
		b.init = init
	}
}

func (b *blake2) increment(n uint64) {
	if b.s {
		t := uint32(b.t[0]) + uint32(n)
		carry := uint64(0)
		if t < uint32(n) {
			carry = 1
		}
		b.t[0], b.t[1] = uint64(t), uint64(uint32(b.t[1])+uint32(carry))
		return
	}
	var c uint64
	b.t[0], c = bits.Add64(b.t[0], n, 0)
	b.t[1] += c
}

func (b *blake2) compress(block []byte, last bool) {
	if b.s {
		b.compressS(block, last)
		return
	}
	var m [16]uint64
	for i := range m {
		m[i] = binary.LittleEndian.Uint64(block[8*i:])
	}
	var v [16]uint64
	copy(v[:8], b.h[:])
	copy(v[8:], blake2bIV[:])
	v[12] ^= b.t[0]
	v[13] ^= b.t[1]
	if last {
		v[14] = ^v[14]
		if b.lastNode {
			v[15] = ^v[15]
		}
	}
	g := func(a, bb, c, d int, x, y uint64) {
		v[a] = v[a] + v[bb] + x
		v[d] = bits.RotateLeft64(v[d]^v[a], -32)
		v[c] = v[c] + v[d]
		v[bb] = bits.RotateLeft64(v[bb]^v[c], -24)
		v[a] = v[a] + v[bb] + y
		v[d] = bits.RotateLeft64(v[d]^v[a], -16)
		v[c] = v[c] + v[d]
		v[bb] = bits.RotateLeft64(v[bb]^v[c], -63)
	}
	for r := 0; r < 12; r++ {
		s := &blake2Sigma[r]
		g(0, 4, 8, 12, m[s[0]], m[s[1]])
		g(1, 5, 9, 13, m[s[2]], m[s[3]])
		g(2, 6, 10, 14, m[s[4]], m[s[5]])
		g(3, 7, 11, 15, m[s[6]], m[s[7]])
		g(0, 5, 10, 15, m[s[8]], m[s[9]])
		g(1, 6, 11, 12, m[s[10]], m[s[11]])
		g(2, 7, 8, 13, m[s[12]], m[s[13]])
		g(3, 4, 9, 14, m[s[14]], m[s[15]])
	}
	for i := 0; i < 8; i++ {
		b.h[i] ^= v[i] ^ v[i+8]
	}
}

func (b *blake2) compressS(block []byte, last bool) {
	var m [16]uint32
	for i := range m {
		m[i] = binary.LittleEndian.Uint32(block[4*i:])
	}
	var v [16]uint32
	for i := 0; i < 8; i++ {
		v[i], v[i+8] = uint32(b.h[i]), blake2sIV[i]
	}
	v[12] ^= uint32(b.t[0])
	v[13] ^= uint32(b.t[1])
	if last {
		v[14] = ^v[14]
		if b.lastNode {
			v[15] = ^v[15]
		}
	}
	g := func(a, bb, c, d int, x, y uint32) {
		v[a] = v[a] + v[bb] + x
		v[d] = bits.RotateLeft32(v[d]^v[a], -16)
		v[c] = v[c] + v[d]
		v[bb] = bits.RotateLeft32(v[bb]^v[c], -12)
		v[a] = v[a] + v[bb] + y
		v[d] = bits.RotateLeft32(v[d]^v[a], -8)
		v[c] = v[c] + v[d]
		v[bb] = bits.RotateLeft32(v[bb]^v[c], -7)
	}
	for r := 0; r < 10; r++ {
		s := &blake2Sigma[r]
		g(0, 4, 8, 12, m[s[0]], m[s[1]])
		g(1, 5, 9, 13, m[s[2]], m[s[3]])
		g(2, 6, 10, 14, m[s[4]], m[s[5]])
		g(3, 7, 11, 15, m[s[6]], m[s[7]])
		g(0, 5, 10, 15, m[s[8]], m[s[9]])
		g(1, 6, 11, 12, m[s[10]], m[s[11]])
		g(2, 7, 8, 13, m[s[12]], m[s[13]])
		g(3, 4, 9, 14, m[s[14]], m[s[15]])
	}
	for i := 0; i < 8; i++ {
		b.h[i] = uint64(uint32(b.h[i]) ^ v[i] ^ v[i+8])
	}
}

// Write absorbs p. The last block is held back, as it is compressed with the final flag.
func (b *blake2) Write(p []byte) (int, error) {
	n := len(p)
	bs := b.blockSize()
	for len(p) > 0 {
		if b.buflen == bs {
			b.increment(uint64(bs))
			b.compress(b.buf[:bs], false)
			b.buflen = 0
		}
		k := copy(b.buf[b.buflen:bs], p)
		b.buflen += k
		p = p[k:]
	}
	return n, nil
}

func (b *blake2) Sum(in []byte) []byte {
	c := *b
	bs := c.blockSize()
	c.increment(uint64(c.buflen))
	for i := c.buflen; i < bs; i++ {
		c.buf[i] = 0
	}
	c.compress(c.buf[:bs], true)
	var out [64]byte
	for i := 0; i < 8; i++ {
		if c.s {
			binary.LittleEndian.PutUint32(out[4*i:], uint32(c.h[i]))
		} else {
			binary.LittleEndian.PutUint64(out[8*i:], c.h[i])
		}
	}
	return append(in, out[:c.outlen]...)
}

// MarshalBinary and UnmarshalBinary keep the state as bytes.
func (b *blake2) MarshalBinary() ([]byte, error) {
	out := make([]byte, 0, 8*8+16+128+4)
	if b.s {
		out = append(out, 's')
	} else {
		out = append(out, 'b')
	}
	for _, h := range b.h {
		out = binary.LittleEndian.AppendUint64(out, h)
	}
	out = binary.LittleEndian.AppendUint64(out, b.t[0])
	out = binary.LittleEndian.AppendUint64(out, b.t[1])
	out = append(out, b.buf[:]...)
	out = append(out, byte(b.buflen), byte(b.outlen), byte(b2i(b.lastNode)))
	return out, nil
}

func (b *blake2) UnmarshalBinary(data []byte) error {
	if len(data) != 1+8*8+16+128+3 {
		return errors.New("blake2: bad state")
	}
	b.s = data[0] == 's'
	data = data[1:]
	for i := range b.h {
		b.h[i] = binary.LittleEndian.Uint64(data[8*i:])
	}
	data = data[64:]
	b.t[0], b.t[1] = binary.LittleEndian.Uint64(data), binary.LittleEndian.Uint64(data[8:])
	data = data[16:]
	copy(b.buf[:], data[:128])
	data = data[128:]
	b.buflen, b.outlen, b.lastNode = int(data[0]), int(data[1]), data[2] != 0
	return nil
}
