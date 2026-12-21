package block

import "crypto/cipher"

// CFB is cipher feedback with a whole-block segment, as OpenSSL's CRYPTO_cfb128_encrypt: a run
// of calls is one stream, the place in the current block carried from one to the next.
type CFB struct {
	b       cipher.Block
	reg     []byte
	n       int
	decrypt bool
}

func NewCFB(b cipher.Block, iv []byte, decrypt bool) *CFB {
	return &CFB{b: b, reg: append([]byte(nil), iv...), decrypt: decrypt}
}

func (c *CFB) XORKeyStream(dst, src []byte) {
	bs := len(c.reg)
	for i, x := range src {
		if c.n == 0 {
			c.b.Encrypt(c.reg, c.reg)
		}
		y := x ^ c.reg[c.n]
		if c.decrypt {
			c.reg[c.n] = x
		} else {
			c.reg[c.n] = y
		}
		dst[i] = y
		c.n = (c.n + 1) % bs
	}
}

// CFB8 is cipher feedback with an 8-bit segment.
type CFB8 struct {
	b       cipher.Block
	reg     []byte
	tmp     []byte
	decrypt bool
}

func NewCFB8(b cipher.Block, iv []byte, decrypt bool) *CFB8 {
	return &CFB8{b: b, reg: append([]byte(nil), iv...), tmp: make([]byte, len(iv)), decrypt: decrypt}
}

func (c *CFB8) XORKeyStream(dst, src []byte) {
	for i, x := range src {
		c.b.Encrypt(c.tmp, c.reg)
		y := x ^ c.tmp[0]
		copy(c.reg, c.reg[1:])
		if c.decrypt {
			c.reg[len(c.reg)-1] = x
		} else {
			c.reg[len(c.reg)-1] = y
		}
		dst[i] = y
	}
}

// CFB1 is cipher feedback with a 1-bit segment, the bits of each byte most significant first.
type CFB1 struct {
	b       cipher.Block
	reg     []byte
	tmp     []byte
	decrypt bool
}

func NewCFB1(b cipher.Block, iv []byte, decrypt bool) *CFB1 {
	return &CFB1{b: b, reg: append([]byte(nil), iv...), tmp: make([]byte, len(iv)), decrypt: decrypt}
}

func (c *CFB1) XORKeyStream(dst, src []byte) {
	for i, x := range src {
		var y byte
		for bit := 7; bit >= 0; bit-- {
			c.b.Encrypt(c.tmp, c.reg)
			in := x >> bit & 1
			out := in ^ c.tmp[0]>>7
			y |= out << bit
			fb := out
			if c.decrypt {
				fb = in
			}
			for j := 0; j < len(c.reg)-1; j++ {
				c.reg[j] = c.reg[j]<<1 | c.reg[j+1]>>7
			}
			c.reg[len(c.reg)-1] = c.reg[len(c.reg)-1]<<1 | fb
		}
		dst[i] = y
	}
}

// OFB is output feedback, as OpenSSL's CRYPTO_ofb128_encrypt, a run of calls one stream.
type OFB struct {
	b   cipher.Block
	reg []byte
	n   int
}

func NewOFB(b cipher.Block, iv []byte) *OFB {
	return &OFB{b: b, reg: append([]byte(nil), iv...)}
}

func (o *OFB) XORKeyStream(dst, src []byte) {
	for i, x := range src {
		if o.n == 0 {
			o.b.Encrypt(o.reg, o.reg)
		}
		dst[i] = x ^ o.reg[o.n]
		o.n = (o.n + 1) % len(o.reg)
	}
}

// DESX is DES-X as one block cipher: the middle 8 bytes of its key are XORed into each block
// before DES, the last 8 after.
type DESX struct {
	des       cipher.Block
	pre, post [8]byte
}

func NewDESX(des cipher.Block, whiten []byte) *DESX {
	d := &DESX{des: des}
	copy(d.pre[:], whiten[:8])
	copy(d.post[:], whiten[8:16])
	return d
}

func (d *DESX) BlockSize() int { return 8 }

func (d *DESX) Encrypt(dst, src []byte) {
	var t [8]byte
	for i := range t {
		t[i] = src[i] ^ d.pre[i]
	}
	d.des.Encrypt(t[:], t[:])
	for i := range t {
		dst[i] = t[i] ^ d.post[i]
	}
}

func (d *DESX) Decrypt(dst, src []byte) {
	var t [8]byte
	for i := range t {
		t[i] = src[i] ^ d.post[i]
	}
	d.des.Decrypt(t[:], t[:])
	for i := range t {
		dst[i] = t[i] ^ d.pre[i]
	}
}
