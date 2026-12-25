// Package md has the message digests OpenSSL 3.0 offers node that Go's library does not, or has in
// a form that cannot be copied mid-stream: RIPEMD-160, SM3, MD5-SHA1 and BLAKE2 from the default
// provider, MD4, MDC-2 and Whirlpool from the legacy one. Each hash.Hash is a hash.Cloner.
package md

import (
	"encoding/binary"
	"hash"
)

// buffer is the message schedule of a Merkle–Damgård hash over 64-byte blocks: a partial block and
// the length so far.
type buffer struct {
	x   [64]byte
	nx  int
	len uint64
}

func (b *buffer) write(p []byte, blocks func([]byte)) {
	b.len += uint64(len(p))
	if b.nx > 0 {
		n := copy(b.x[b.nx:], p)
		b.nx += n
		p = p[n:]
		if b.nx < len(b.x) {
			return
		}
		blocks(b.x[:])
		b.nx = 0
	}
	if n := len(p) &^ (len(b.x) - 1); n > 0 {
		blocks(p[:n])
		p = p[n:]
	}
	b.nx = copy(b.x[:], p)
}

// pad ends the message as MD4's family does: a 1 bit, zeros, and the length in bits in the last
// eight bytes, little- or big-endian.
func (b *buffer) pad(bigEndian bool, blocks func([]byte)) {
	bits := b.len << 3
	var tail [72]byte
	tail[0] = 0x80
	n := 56 - b.nx
	if n <= 0 {
		n += 64
	}
	if bigEndian {
		binary.BigEndian.PutUint64(tail[n:], bits)
	} else {
		binary.LittleEndian.PutUint64(tail[n:], bits)
	}
	b.write(tail[:n+8], blocks)
}

func clone[T any](d *T) (hash.Cloner, error) {
	c := *d
	return any(&c).(hash.Cloner), nil
}
