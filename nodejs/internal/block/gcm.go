package block

import (
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
)

// GCM is Galois/Counter Mode over a 16-byte block cipher, a stream of calls as OpenSSL's
// CRYPTO_gcm128 takes them: additional data first, then the text, any of it in pieces, then the
// tag.
type GCM struct {
	b       cipher.Block
	h       ghash
	y       ghashState
	j0      [16]byte
	ctr     [16]byte
	ks      [16]byte
	ksUsed  int
	partial [16]byte
	pn      int
	aadLen  uint64
	textLen uint64
	inText  bool
}

func NewGCM(b cipher.Block, iv []byte) *GCM {
	g := &GCM{b: b, ksUsed: 16}
	var h [16]byte
	b.Encrypt(h[:], h[:])
	g.h.init(h)
	if len(iv) == 12 {
		copy(g.j0[:], iv)
		g.j0[15] = 1
	} else {
		var y ghashState
		g.h.update(&y, iv)
		var lens [16]byte
		binary.BigEndian.PutUint64(lens[8:], uint64(len(iv))*8)
		g.h.block(&y, lens[:])
		g.j0 = y.bytes()
	}
	g.ctr = g.j0
	inc32(&g.ctr)
	return g
}

// AAD adds additional data; false once text has gone through, as CRYPTO_gcm128_aad refuses.
func (g *GCM) AAD(p []byte) bool {
	if g.inText {
		return false
	}
	g.aadLen += uint64(len(p))
	g.absorb(p)
	return true
}

// Crypt encrypts or decrypts src into dst, the ciphertext hashed either way.
func (g *GCM) Crypt(dst, src []byte, decrypt bool) {
	if !g.inText {
		g.flush()
		g.inText = true
	}
	g.textLen += uint64(len(src))
	if decrypt {
		g.absorb(src)
	}
	for i := range src {
		if g.ksUsed == 16 {
			g.b.Encrypt(g.ks[:], g.ctr[:])
			inc32(&g.ctr)
			g.ksUsed = 0
		}
		dst[i] = src[i] ^ g.ks[g.ksUsed]
		g.ksUsed++
	}
	if !decrypt {
		g.absorb(dst[:len(src)])
	}
}

// Tag is the authentication tag of what went through.
func (g *GCM) Tag() [16]byte {
	g.flush()
	var lens [16]byte
	binary.BigEndian.PutUint64(lens[:8], g.aadLen*8)
	binary.BigEndian.PutUint64(lens[8:], g.textLen*8)
	g.h.block(&g.y, lens[:])
	t := g.y.bytes()
	var ek [16]byte
	g.b.Encrypt(ek[:], g.j0[:])
	subtle.XORBytes(t[:], t[:], ek[:])
	return t
}

// absorb hashes p, keeping a partial block for the next call.
func (g *GCM) absorb(p []byte) {
	if g.pn > 0 {
		n := copy(g.partial[g.pn:], p)
		g.pn += n
		p = p[n:]
		if g.pn < 16 {
			return
		}
		g.h.block(&g.y, g.partial[:])
		g.pn = 0
	}
	for len(p) >= 16 {
		g.h.block(&g.y, p[:16])
		p = p[16:]
	}
	g.pn = copy(g.partial[:], p)
}

// flush hashes the partial block, zero padded.
func (g *GCM) flush() {
	if g.pn > 0 {
		clear(g.partial[g.pn:])
		g.h.block(&g.y, g.partial[:])
		g.pn = 0
	}
}

func inc32(ctr *[16]byte) {
	binary.BigEndian.PutUint32(ctr[12:], binary.BigEndian.Uint32(ctr[12:])+1)
}

// ghashState is GHASH's running value Y, the first 8 bytes in hi.
type ghashState struct{ hi, lo uint64 }

func (y ghashState) bytes() (b [16]byte) {
	binary.BigEndian.PutUint64(b[:8], y.hi)
	binary.BigEndian.PutUint64(b[8:], y.lo)
	return b
}

// ghash multiplies by H with Shoup's 4-bit tables: table[i] is H times i, i's bits reversed.
type ghash struct{ table [16]ghashState }

var ghashReduction = [16]uint16{
	0x0000, 0x1c20, 0x3840, 0x2460, 0x7080, 0x6ca0, 0x48c0, 0x54e0,
	0xe100, 0xfd20, 0xd940, 0xc560, 0x9180, 0x8da0, 0xa9c0, 0xb5e0,
}

func reverse4(i int) int {
	i = i<<2&0xc | i>>2&0x3
	return i<<1&0xa | i>>1&0x5
}

func (g *ghash) init(h [16]byte) {
	x := ghashState{binary.BigEndian.Uint64(h[:8]), binary.BigEndian.Uint64(h[8:])}
	g.table[reverse4(1)] = x
	for i := 2; i < 16; i += 2 {
		d := g.table[reverse4(i/2)]
		msb := d.lo&1 == 1
		d.lo = d.lo>>1 | d.hi<<63
		d.hi >>= 1
		if msb {
			d.hi ^= 0xe100000000000000
		}
		g.table[reverse4(i)] = d
		g.table[reverse4(i+1)] = ghashState{d.hi ^ x.hi, d.lo ^ x.lo}
	}
}

// block folds one 16-byte block into y.
func (g *ghash) block(y *ghashState, p []byte) {
	y.hi ^= binary.BigEndian.Uint64(p[:8])
	y.lo ^= binary.BigEndian.Uint64(p[8:16])
	g.mul(y)
}

// update folds p into y, the last block zero padded.
func (g *ghash) update(y *ghashState, p []byte) {
	for len(p) >= 16 {
		g.block(y, p[:16])
		p = p[16:]
	}
	if len(p) > 0 {
		var last [16]byte
		copy(last[:], p)
		g.block(y, last[:])
	}
}

func (g *ghash) mul(y *ghashState) {
	var z ghashState
	for i := range 2 {
		word := y.lo
		if i == 1 {
			word = y.hi
		}
		for j := 0; j < 64; j += 4 {
			msw := z.lo & 0xf
			z.lo = z.lo>>4 | z.hi<<60
			z.hi = z.hi>>4 ^ uint64(ghashReduction[msw])<<48
			t := &g.table[word&0xf]
			z.hi ^= t.hi
			z.lo ^= t.lo
			word >>= 4
		}
	}
	*y = z
}
