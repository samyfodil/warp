package md

import (
	"encoding"
	"hash"

	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/blake2s"
)

// NewBLAKE2b512 is OpenSSL's BLAKE2B-512: BLAKE2b, unkeyed, with a 64-byte digest.
func NewBLAKE2b512() hash.Hash {
	h, err := blake2b.New512(nil)
	if err != nil {
		panic(err)
	}
	return &marshaled{h, NewBLAKE2b512}
}

// NewBLAKE2s256 is OpenSSL's BLAKE2S-256: BLAKE2s, unkeyed, with a 32-byte digest.
func NewBLAKE2s256() hash.Hash {
	h, err := blake2s.New256(nil)
	if err != nil {
		panic(err)
	}
	return &marshaled{h, NewBLAKE2s256}
}

// marshaled is a hash that copies its state through its binary form.
type marshaled struct {
	hash.Hash
	new func() hash.Hash
}

func (d *marshaled) Clone() (hash.Cloner, error) {
	b, err := d.Hash.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return nil, err
	}
	c := d.new().(*marshaled)
	return c, c.Hash.(encoding.BinaryUnmarshaler).UnmarshalBinary(b)
}
