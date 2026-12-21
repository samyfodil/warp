package block

import (
	"crypto/cipher"
	"crypto/subtle"
)

// XTS is OpenSSL's CRYPTO_xts128_encrypt: one data unit of at least 16 bytes with tweak iv, k1
// enciphering the data and k2 the tweak, a last partial block by ciphertext stealing. false for
// less than 16 bytes.
func XTS(k1, k2 cipher.Block, iv, dst, src []byte, decrypt bool) bool {
	if len(src) < 16 {
		return false
	}
	var tweak, scratch [16]byte
	k2.Encrypt(tweak[:], iv)
	crypt := k1.Encrypt
	if decrypt {
		crypt = k1.Decrypt
	}
	full := len(src) &^ 15
	r := len(src) - full
	if decrypt && r != 0 {
		full -= 16
	}
	for i := 0; i < full; i += 16 {
		if i > 0 {
			mulX(&tweak)
		}
		subtle.XORBytes(scratch[:], src[i:i+16], tweak[:])
		crypt(scratch[:], scratch[:])
		subtle.XORBytes(dst[i:i+16], scratch[:], tweak[:])
		copy(scratch[:], dst[i:i+16])
	}
	if r == 0 {
		return true
	}
	if full > 0 {
		mulX(&tweak)
	}
	if !decrypt {
		for i := range r {
			c := src[full+i]
			dst[full+i] = scratch[i]
			scratch[i] = c
		}
		subtle.XORBytes(scratch[:], scratch[:], tweak[:])
		crypt(scratch[:], scratch[:])
		subtle.XORBytes(dst[full-16:full], scratch[:], tweak[:])
		return true
	}
	next := tweak
	mulX(&next)
	subtle.XORBytes(scratch[:], src[full:full+16], next[:])
	crypt(scratch[:], scratch[:])
	subtle.XORBytes(scratch[:], scratch[:], next[:])
	for i := range r {
		c := src[full+16+i]
		dst[full+16+i] = scratch[i]
		scratch[i] = c
	}
	subtle.XORBytes(scratch[:], scratch[:], tweak[:])
	crypt(scratch[:], scratch[:])
	subtle.XORBytes(dst[full:full+16], scratch[:], tweak[:])
	return true
}

// mulX multiplies the tweak by x, a little-endian 128-bit number reduced by x^128+x^7+x^2+x+1.
func mulX(t *[16]byte) {
	carry := t[15] >> 7
	for i := 15; i > 0; i-- {
		t[i] = t[i]<<1 | t[i-1]>>7
	}
	t[0] = t[0]<<1 ^ 0x87*carry
}
