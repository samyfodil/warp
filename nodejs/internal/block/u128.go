package block

import "encoding/binary"

// u128 is a 128-bit value, its first 8 bytes in hi, big endian.
type u128 struct{ hi, lo uint64 }

func load128(b []byte) u128 {
	return u128{binary.BigEndian.Uint64(b), binary.BigEndian.Uint64(b[8:])}
}

func (x u128) bytes() (b [16]byte) {
	binary.BigEndian.PutUint64(b[:], x.hi)
	binary.BigEndian.PutUint64(b[8:], x.lo)
	return b
}

func (x u128) xor(y u128) u128 { return u128{x.hi ^ y.hi, x.lo ^ y.lo} }

// rotr is x rotated right by n bits, 0 < n < 64.
func (x u128) rotr(n uint) u128 {
	return u128{x.hi>>n | x.lo<<(64-n), x.lo>>n | x.hi<<(64-n)}
}

// rotl is x rotated left by n bits, 0 <= n < 128.
func (x u128) rotl(n uint) u128 {
	if n >= 64 {
		x, n = u128{x.lo, x.hi}, n-64
	}
	if n == 0 {
		return x
	}
	return u128{x.hi<<n | x.lo>>(64-n), x.lo<<n | x.hi>>(64-n)}
}
