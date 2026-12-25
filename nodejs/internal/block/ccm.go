package block

import (
	"crypto/cipher"
	"crypto/subtle"
)

// CCM is counter with CBC-MAC over a 16-byte block cipher as OpenSSL's CRYPTO_ccm128 has it: a
// nonce and message length (SetIV), additional data in one call, then the message in one call,
// then the tag. Its quirks are OpenSSL's: a second AAD call starts the MAC over, and the length
// SetIV wrote is checked only when the message comes.
type CCM struct {
	b      cipher.Block
	nonce  [16]byte
	cmac   [16]byte
	blocks uint64
}

// NewCCM is CRYPTO_ccm128_init with tag length m and length field size l.
func NewCCM(b cipher.Block, m, l int) *CCM {
	c := &CCM{b: b}
	c.nonce[0] = byte((l-1)&7) | byte((m-2)/2&7)<<3
	return c
}

// SetIV is CRYPTO_ccm128_setiv: false for a nonce too short for the length field.
func (c *CCM) SetIV(nonce []byte, mlen uint64) bool {
	l := int(c.nonce[0] & 7)
	if len(nonce) < 14-l {
		return false
	}
	if l >= 3 {
		for i := 8; i < 12; i++ {
			c.nonce[i] = byte(mlen >> (8 * (15 - i)))
		}
	} else {
		clear(c.nonce[8:12])
	}
	for i := 12; i < 16; i++ {
		c.nonce[i] = byte(mlen >> (8 * (15 - i)))
	}
	c.nonce[0] &^= 0x40
	copy(c.nonce[1:], nonce[:14-l])
	return true
}

// AAD is CRYPTO_ccm128_aad.
func (c *CCM) AAD(aad []byte) {
	if len(aad) == 0 {
		return
	}
	c.nonce[0] |= 0x40
	c.b.Encrypt(c.cmac[:], c.nonce[:])
	c.blocks++
	n := len(aad)
	var i int
	switch {
	case n < 0x10000-0x100:
		c.cmac[0] ^= byte(n >> 8)
		c.cmac[1] ^= byte(n)
		i = 2
	case uint64(n) < 1<<32:
		c.cmac[0] ^= 0xff
		c.cmac[1] ^= 0xfe
		for j := range 4 {
			c.cmac[2+j] ^= byte(uint64(n) >> (8 * (3 - j)))
		}
		i = 6
	default:
		c.cmac[0] ^= 0xff
		c.cmac[1] ^= 0xff
		for j := range 8 {
			c.cmac[2+j] ^= byte(uint64(n) >> (8 * (7 - j)))
		}
		i = 10
	}
	for len(aad) > 0 {
		for ; i < 16 && len(aad) > 0; i++ {
			c.cmac[i] ^= aad[0]
			aad = aad[1:]
		}
		c.b.Encrypt(c.cmac[:], c.cmac[:])
		c.blocks++
		i = 0
	}
}

// start is the opening of CRYPTO_ccm128_encrypt and _decrypt: the MAC of the first block if no
// additional data began it, and the length check, with the flags byte the end puts back. false
// for a message of another length than SetIV's, or, encrypting, too much data.
func (c *CCM) start(n int, encrypt bool) (byte, bool) {
	flags0 := c.nonce[0]
	if flags0&0x40 == 0 {
		c.b.Encrypt(c.cmac[:], c.nonce[:])
		c.blocks++
	}
	l := int(flags0 & 7)
	c.nonce[0] = byte(l)
	var want uint64
	for i := 15 - l; i < 15; i++ {
		want = (want | uint64(c.nonce[i])) << 8
		c.nonce[i] = 0
	}
	want |= uint64(c.nonce[15])
	c.nonce[15] = 1
	if want != uint64(n) {
		return 0, false
	}
	if encrypt {
		c.blocks += uint64((n+15)>>3) | 1
		if c.blocks > 1<<61 {
			return 0, false
		}
	}
	return flags0, true
}

func (c *CCM) ctrInc() {
	for i := 15; i >= 8; i-- {
		c.nonce[i]++
		if c.nonce[i] != 0 {
			return
		}
	}
}

// Encrypt is CRYPTO_ccm128_encrypt of src into dst.
func (c *CCM) Encrypt(dst, src []byte) bool {
	flags0, ok := c.start(len(src), true)
	if !ok {
		return false
	}
	var scratch [16]byte
	for len(src) > 0 {
		n := min(16, len(src))
		subtle.XORBytes(c.cmac[:n], c.cmac[:n], src[:n])
		c.b.Encrypt(c.cmac[:], c.cmac[:])
		c.b.Encrypt(scratch[:], c.nonce[:])
		c.ctrInc()
		subtle.XORBytes(dst[:n], src[:n], scratch[:n])
		src, dst = src[n:], dst[n:]
	}
	c.finish(flags0)
	return true
}

// Decrypt is CRYPTO_ccm128_decrypt of src into dst.
func (c *CCM) Decrypt(dst, src []byte) bool {
	flags0, ok := c.start(len(src), false)
	if !ok {
		return false
	}
	var scratch [16]byte
	for len(src) > 0 {
		n := min(16, len(src))
		c.b.Encrypt(scratch[:], c.nonce[:])
		c.ctrInc()
		subtle.XORBytes(dst[:n], src[:n], scratch[:n])
		subtle.XORBytes(c.cmac[:n], c.cmac[:n], dst[:n])
		c.b.Encrypt(c.cmac[:], c.cmac[:])
		src, dst = src[n:], dst[n:]
	}
	c.finish(flags0)
	return true
}

// finish encrypts the MAC with counter 0 and puts the flags back, as both end.
func (c *CCM) finish(flags0 byte) {
	l := int(c.nonce[0] & 7)
	for i := 15 - l; i < 16; i++ {
		c.nonce[i] = 0
	}
	var scratch [16]byte
	c.b.Encrypt(scratch[:], c.nonce[:])
	subtle.XORBytes(c.cmac[:], c.cmac[:], scratch[:])
	c.nonce[0] = flags0
}

// Tag is CRYPTO_ccm128_tag: the first m bytes of the MAC, false for another length than the
// context's m.
func (c *CCM) Tag(m int) ([]byte, bool) {
	want := int(c.nonce[0]>>3&7)*2 + 2
	if m != want {
		return nil, false
	}
	return append([]byte(nil), c.cmac[:m]...), true
}
