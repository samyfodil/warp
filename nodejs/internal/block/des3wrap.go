package block

import (
	"crypto/cipher"
	"crypto/sha1"
	"crypto/subtle"
	"slices"
)

// des3WrapIV is RFC 3217's IV for the second encryption pass.
var des3WrapIV = [8]byte{0x4a, 0xdd, 0xa2, 0x2c, 0x79, 0xe8, 0x21, 0x05}

// cbc runs CBC over buf in place, iv the chaining value it carries on.
func cbc(b cipher.Block, iv *[8]byte, buf []byte, decrypt bool) {
	var prev [8]byte
	for i := 0; i < len(buf); i += 8 {
		blk := buf[i : i+8]
		if decrypt {
			copy(prev[:], blk)
			b.Decrypt(blk, blk)
			subtle.XORBytes(blk, blk, iv[:])
			*iv = prev
		} else {
			subtle.XORBytes(blk, blk, iv[:])
			b.Encrypt(blk, blk)
			copy(iv[:], blk)
		}
	}
}

// DES3Wrap is OpenSSL's des_ede3_wrap (RFC 3217) of in, a multiple of 8 bytes, with the random
// IV iv, b being DES-EDE3.
func DES3Wrap(b cipher.Block, iv [8]byte, in []byte) []byte {
	out := make([]byte, len(in)+16)
	copy(out[8:], in)
	icv := sha1.Sum(in)
	copy(out[8+len(in):], icv[:8])
	copy(out, iv[:])
	cbc(b, &iv, out[8:], false)
	slices.Reverse(out)
	chain := des3WrapIV
	cbc(b, &chain, out, false)
	return out
}

// DES3Unwrap is OpenSSL's des_ede3_unwrap of in, a multiple of 8 bytes: false for less than 24
// bytes or a wrong integrity value.
func DES3Unwrap(b cipher.Block, in []byte) ([]byte, bool) {
	if len(in) < 24 {
		return nil, false
	}
	n := len(in) - 16
	chain := des3WrapIV
	var icv, iv [8]byte
	copy(icv[:], in[:8])
	cbc(b, &chain, icv[:], true)
	out := append([]byte(nil), in[8:8+n]...)
	cbc(b, &chain, out, true)
	copy(iv[:], in[8+n:])
	cbc(b, &chain, iv[:], true)
	slices.Reverse(icv[:])
	slices.Reverse(out)
	slices.Reverse(iv[:])
	chain = iv
	cbc(b, &chain, out, true)
	cbc(b, &chain, icv[:], true)
	sum := sha1.Sum(out)
	if subtle.ConstantTimeCompare(sum[:8], icv[:]) != 1 {
		return nil, false
	}
	return out, true
}
