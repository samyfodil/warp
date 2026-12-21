package block

import (
	"crypto/cipher"
	"encoding/binary"
	"math/bits"
)

// camelliaS1 is Camellia's SBOX1 (RFC 3713); the other three are rotations of it.
var camelliaS1 = [256]byte{
	0x70, 0x82, 0x2c, 0xec, 0xb3, 0x27, 0xc0, 0xe5, 0xe4, 0x85, 0x57, 0x35, 0xea, 0x0c, 0xae, 0x41,
	0x23, 0xef, 0x6b, 0x93, 0x45, 0x19, 0xa5, 0x21, 0xed, 0x0e, 0x4f, 0x4e, 0x1d, 0x65, 0x92, 0xbd,
	0x86, 0xb8, 0xaf, 0x8f, 0x7c, 0xeb, 0x1f, 0xce, 0x3e, 0x30, 0xdc, 0x5f, 0x5e, 0xc5, 0x0b, 0x1a,
	0xa6, 0xe1, 0x39, 0xca, 0xd5, 0x47, 0x5d, 0x3d, 0xd9, 0x01, 0x5a, 0xd6, 0x51, 0x56, 0x6c, 0x4d,
	0x8b, 0x0d, 0x9a, 0x66, 0xfb, 0xcc, 0xb0, 0x2d, 0x74, 0x12, 0x2b, 0x20, 0xf0, 0xb1, 0x84, 0x99,
	0xdf, 0x4c, 0xcb, 0xc2, 0x34, 0x7e, 0x76, 0x05, 0x6d, 0xb7, 0xa9, 0x31, 0xd1, 0x17, 0x04, 0xd7,
	0x14, 0x58, 0x3a, 0x61, 0xde, 0x1b, 0x11, 0x1c, 0x32, 0x0f, 0x9c, 0x16, 0x53, 0x18, 0xf2, 0x22,
	0xfe, 0x44, 0xcf, 0xb2, 0xc3, 0xb5, 0x7a, 0x91, 0x24, 0x08, 0xe8, 0xa8, 0x60, 0xfc, 0x69, 0x50,
	0xaa, 0xd0, 0xa0, 0x7d, 0xa1, 0x89, 0x62, 0x97, 0x54, 0x5b, 0x1e, 0x95, 0xe0, 0xff, 0x64, 0xd2,
	0x10, 0xc4, 0x00, 0x48, 0xa3, 0xf7, 0x75, 0xdb, 0x8a, 0x03, 0xe6, 0xda, 0x09, 0x3f, 0xdd, 0x94,
	0x87, 0x5c, 0x83, 0x02, 0xcd, 0x4a, 0x90, 0x33, 0x73, 0x67, 0xf6, 0xf3, 0x9d, 0x7f, 0xbf, 0xe2,
	0x52, 0x9b, 0xd8, 0x26, 0xc8, 0x37, 0xc6, 0x3b, 0x81, 0x96, 0x6f, 0x4b, 0x13, 0xbe, 0x63, 0x2e,
	0xe9, 0x79, 0xa7, 0x8c, 0x9f, 0x6e, 0xbc, 0x8e, 0x29, 0xf5, 0xf9, 0xb6, 0x2f, 0xfd, 0xb4, 0x59,
	0x78, 0x98, 0x06, 0x6a, 0xe7, 0x46, 0x71, 0xba, 0xd4, 0x25, 0xab, 0x42, 0x88, 0xa2, 0x8d, 0xfa,
	0x72, 0x07, 0xb9, 0x55, 0xf8, 0xee, 0xac, 0x0a, 0x36, 0x49, 0x2a, 0x68, 0x3c, 0x38, 0xf1, 0xa4,
	0x40, 0x28, 0xd3, 0x7b, 0xbb, 0xc9, 0x43, 0xc1, 0x15, 0xe3, 0xad, 0xf4, 0x77, 0xc7, 0x80, 0x9e,
}

// camelliaSigma are the key schedule's constants Σ1 to Σ6.
var camelliaSigma = [6]uint64{
	0xa09e667f3bcc908b, 0xb67ae8584caa73b2, 0xc6ef372fe94f82be,
	0x54ff53a5f1d36f1c, 0x10e527fade682d1d, 0xb05688c2b3e6c1fd,
}

func camelliaS2(x byte) byte { return bits.RotateLeft8(camelliaS1[x], 1) }
func camelliaS3(x byte) byte { return bits.RotateLeft8(camelliaS1[x], 7) }
func camelliaS4(x byte) byte { return camelliaS1[bits.RotateLeft8(x, 1)] }

// camelliaF is Camellia's F-function: the S-function, then the P-function, of x xor k.
func camelliaF(x, k uint64) uint64 {
	x ^= k
	t1 := camelliaS1[byte(x>>56)]
	t2 := camelliaS2(byte(x >> 48))
	t3 := camelliaS3(byte(x >> 40))
	t4 := camelliaS4(byte(x >> 32))
	t5 := camelliaS2(byte(x >> 24))
	t6 := camelliaS3(byte(x >> 16))
	t7 := camelliaS4(byte(x >> 8))
	t8 := camelliaS1[byte(x)]
	y := [8]byte{
		t1 ^ t3 ^ t4 ^ t6 ^ t7 ^ t8,
		t1 ^ t2 ^ t4 ^ t5 ^ t7 ^ t8,
		t1 ^ t2 ^ t3 ^ t5 ^ t6 ^ t8,
		t2 ^ t3 ^ t4 ^ t5 ^ t6 ^ t7,
		t1 ^ t2 ^ t6 ^ t7 ^ t8,
		t2 ^ t3 ^ t5 ^ t7 ^ t8,
		t3 ^ t4 ^ t5 ^ t6 ^ t8,
		t1 ^ t4 ^ t5 ^ t6 ^ t7,
	}
	return binary.BigEndian.Uint64(y[:])
}

func camelliaFL(x, k uint64) uint64 {
	x1, x2 := uint32(x>>32), uint32(x)
	k1, k2 := uint32(k>>32), uint32(k)
	x2 ^= bits.RotateLeft32(x1&k1, 1)
	x1 ^= x2 | k2
	return uint64(x1)<<32 | uint64(x2)
}

func camelliaFLInv(y, k uint64) uint64 {
	y1, y2 := uint32(y>>32), uint32(y)
	k1, k2 := uint32(k>>32), uint32(k)
	y1 ^= y2 | k2
	y2 ^= bits.RotateLeft32(y1&k1, 1)
	return uint64(y1)<<32 | uint64(y2)
}

// camelliaKeys are the subkeys of one direction: kw1 to kw4, k1 to k18 (or k24), and ke1 to ke4
// (or ke6).
type camelliaKeys struct {
	kw    [4]uint64
	k, ke []uint64
}

type camellia struct{ enc, dec camelliaKeys }

// NewCamellia is Camellia (RFC 3713) with a 16, 24 or 32-byte key.
func NewCamellia(key []byte) (cipher.Block, error) {
	var kl, kr u128
	switch len(key) {
	case 16:
		kl = load128(key)
	case 24:
		kl = load128(key)
		r := binary.BigEndian.Uint64(key[16:])
		kr = u128{r, ^r}
	case 32:
		kl, kr = load128(key), load128(key[16:])
	default:
		return nil, KeySizeError(len(key))
	}
	d := kl.xor(kr)
	d.lo ^= camelliaF(d.hi, camelliaSigma[0])
	d.hi ^= camelliaF(d.lo, camelliaSigma[1])
	d = d.xor(kl)
	d.lo ^= camelliaF(d.hi, camelliaSigma[2])
	d.hi ^= camelliaF(d.lo, camelliaSigma[3])
	ka := d
	d = ka.xor(kr)
	d.lo ^= camelliaF(d.hi, camelliaSigma[4])
	d.hi ^= camelliaF(d.lo, camelliaSigma[5])
	kb := d

	// Each subkey pair is one of the keys rotated; a lone half takes the left (hi) or right (lo).
	var e camelliaKeys
	pair := func(x u128, n uint) []uint64 {
		r := x.rotl(n)
		return []uint64{r.hi, r.lo}
	}
	if len(key) == 16 {
		kw1, kw3 := pair(kl, 0), pair(ka, 111)
		e.kw = [4]uint64{kw1[0], kw1[1], kw3[0], kw3[1]}
		e.k = concat(pair(ka, 0), pair(kl, 15), pair(ka, 15), pair(kl, 45),
			[]uint64{ka.rotl(45).hi, kl.rotl(60).lo}, pair(ka, 60), pair(kl, 94), pair(ka, 94), pair(kl, 111))
		e.ke = concat(pair(ka, 30), pair(kl, 77))
	} else {
		kw1, kw3 := pair(kl, 0), pair(kb, 111)
		e.kw = [4]uint64{kw1[0], kw1[1], kw3[0], kw3[1]}
		e.k = concat(pair(kb, 0), pair(kr, 15), pair(ka, 15), pair(kb, 30), pair(kl, 45), pair(ka, 45),
			pair(kr, 60), pair(kb, 60), pair(kl, 77), pair(kr, 94), pair(ka, 94), pair(kl, 111))
		e.ke = concat(pair(kr, 30), pair(kl, 60), pair(ka, 77))
	}
	// Decryption takes the subkeys in reverse.
	dec := camelliaKeys{kw: [4]uint64{e.kw[2], e.kw[3], e.kw[0], e.kw[1]}}
	dec.k = make([]uint64, len(e.k))
	for i, k := range e.k {
		dec.k[len(e.k)-1-i] = k
	}
	dec.ke = make([]uint64, len(e.ke))
	for i, k := range e.ke {
		dec.ke[len(e.ke)-1-i] = k
	}
	return &camellia{e, dec}, nil
}

func concat(parts ...[]uint64) []uint64 {
	var out []uint64
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func (c *camellia) BlockSize() int { return 16 }

func (c *camellia) Encrypt(dst, src []byte) { camelliaCrypt(dst, src, &c.enc) }

func (c *camellia) Decrypt(dst, src []byte) { camelliaCrypt(dst, src, &c.dec) }

func camelliaCrypt(dst, src []byte, s *camelliaKeys) {
	d1 := binary.BigEndian.Uint64(src) ^ s.kw[0]
	d2 := binary.BigEndian.Uint64(src[8:]) ^ s.kw[1]
	for i := 0; i < len(s.k); i += 2 {
		// FL and FL^-1 come between each six rounds.
		if i > 0 && i%6 == 0 {
			d1 = camelliaFL(d1, s.ke[i/3-2])
			d2 = camelliaFLInv(d2, s.ke[i/3-1])
		}
		d2 ^= camelliaF(d1, s.k[i])
		d1 ^= camelliaF(d2, s.k[i+1])
	}
	binary.BigEndian.PutUint64(dst, d2^s.kw[2])
	binary.BigEndian.PutUint64(dst[8:], d1^s.kw[3])
}
