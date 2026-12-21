package ossl

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/rc4"
	"fmt"
	"slices"

	"github.com/samyfodil/warp/nodejs/internal/block"
)

// generic is PROV_CIPHER_CTX: what every provider context keeps.
type generic struct {
	c             *Cipher
	enc           bool
	keyLen, ivLen int
	iv, oiv       []byte
	ivSet, keySet bool
	pad           bool
	// keyBits is RC2's effective key bits.
	keyBits int
}

func (g *generic) keyLength() int { return g.keyLen }
func (g *generic) ivLength() int  { return g.ivLen }
func (g *generic) base() *generic { return g }

// initIV is ossl_cipher_generic_initiv.
func (g *generic) initIV(x *CipherCtx, iv []byte) bool {
	if len(iv) != g.ivLen {
		x.Q.Raise(Raised{LibProv, "invalid iv length"})
		return false
	}
	g.ivSet = true
	g.iv, g.oiv = slices.Clone(iv), slices.Clone(iv)
	return true
}

// checkKey is the key length check of a fixed-length cipher's init.
func (g *generic) checkKey(x *CipherCtx, key []byte) bool {
	if len(key) != g.keyLen {
		x.Q.Raise(Raised{LibProv, "invalid key length"})
		return false
	}
	return true
}

// set is ossl_cipher_generic_set_ctx_params, with the KEYLEN of the cipher's own: any length for
// a variable-length key, else only its own.
func (g *generic) set(x *CipherCtx, p param) bool {
	switch p.kind {
	case paramPadding:
		g.pad = p.n != 0
	case paramKeyLen:
		if g.c.VarKey {
			if g.keyLen != p.n {
				g.keyLen, g.keySet = p.n, false
			}
			return true
		}
		if g.keyLen != p.n {
			x.Q.Raise(Raised{LibProv, "invalid key length"})
			return false
		}
	case paramAlgorithmID:
		if g.c.Alg == "rc2" {
			return g.setRC2Params(x, p.data)
		}
	}
	return true
}

// setRC2Params is rc2_set_ctx_params' ALGORITHM_ID_PARAMS: an RC2-CBC-Parameter, the version
// that gives the effective key bits and the IV. The key length becomes those bits' bytes.
func (g *generic) setRC2Params(x *CipherCtx, der []byte) bool {
	ok := false
	if t, err := Decode(der, anyItem); err != nil {
		x.Q.raise(err)
	} else if num, iv, n := intOctetString(x.Q, t, g.ivLen); n == g.ivLen {
		g.initIV(x, iv)
		if g.keyBits = rc2MagicBits[num]; g.keyBits == 0 {
			x.Q.Raise(Raised{LibProv, "unsupported key size"})
		} else {
			ok = true
		}
	}
	if !ok {
		x.Q.Raise(Raised{LibProv, "failed to set parameter"})
		return false
	}
	g.keyLen = g.keyBits / 8
	return true
}

// rc2MagicBits are the effective key bits of RC2-CBC-Parameter's versions.
var rc2MagicBits = map[int64]int{0x3a: 128, 0x78: 64, 0xa0: 40}

// rc2Magic is rc2_keybits_to_magic: the RC2-CBC-Parameter version for bits.
func rc2Magic(x *CipherCtx, bits int) (int64, bool) {
	for m, b := range rc2MagicBits {
		if b == bits {
			return m, true
		}
	}
	x.Q.Raise(Raised{LibProv, "unsupported key size"})
	return 0, false
}

// intOctetString is ASN1_TYPE_get_int_octetstring: the INTEGER and the OCTET STRING, up to max
// bytes of it, of the SEQUENCE t holds, and the OCTET STRING's length; -1 with ASN1's "data is
// wrong" raised when t is not one.
func intOctetString(q *Queue, t *Value, max int) (int64, []byte, int) {
	if t.Tag == tagSequence {
		v, err := unpackSequence(t, intOctItem)
		if err == nil {
			oct := v.Fields[1].Bytes
			return intValue(v.Fields[0]), oct[:min(max, len(oct))], len(oct)
		}
		q.raise(err)
	}
	q.Raise(Raised{LibASN1, "data is wrong"})
	return 0, nil, -1
}

var intOctItem = seq(field(integer), field(octet))

func (g *generic) tag(*CipherCtx, int) ([]byte, bool) { return nil, true }

// rc2Bits are the effective key bits of each RC2 cipher.
var rc2Bits = map[int]int{98: 40, 166: 64}

// newBlock is the block cipher of g's under key.
func (g *generic) newBlock(key []byte) cipher.Block {
	c := g.c
	var b cipher.Block
	var err error
	switch c.Alg {
	case "aes":
		b, err = aes.NewCipher(key)
	case "aria":
		b, err = block.NewARIA(key)
	case "camellia":
		b, err = block.NewCamellia(key)
	case "sm4":
		b, err = block.NewSM4(key)
	case "seed":
		b, err = block.NewSEED(key)
	case "idea":
		b, err = block.NewIDEA(key)
	case "bf":
		b = block.NewBlowfish(key)
	case "cast5":
		b = block.NewCAST5(key)
	case "rc2":
		b = block.NewRC2(key, g.keyBits)
	case "des":
		b, err = des.NewCipher(key)
	case "des-ede":
		b, err = des.NewTripleDESCipher(append(slices.Clone(key[:16]), key[:8]...))
	case "des-ede3":
		b, err = des.NewTripleDESCipher(key)
	case "desx":
		var d cipher.Block
		if d, err = des.NewCipher(key[:8]); err == nil {
			b = block.NewDESX(d, key[8:24])
		}
	}
	if err != nil {
		panic(fmt.Sprintf("ossl: %s with a key of %d bytes, which its init checks: %v", c.LN, len(key), err))
	}
	return b
}

// blockMode is ECB and CBC: ossl_cipher_generic_block_update and _final, with their buffering
// and padding.
type blockMode struct {
	generic
	b cipher.Block
	// cbc is CBC's chaining from the IV the last init left, made on first use.
	cbc cipher.BlockMode
	buf []byte
}

// initGeneric is cipher_generic_init_internal: the IV, then the key.
func (g *generic) initGeneric(x *CipherCtx, key, iv []byte, setKey func([]byte)) bool {
	if iv != nil && g.c.Mode != "ecb" {
		if !g.initIV(x, iv) {
			return false
		}
	}
	if iv == nil && g.ivSet && (g.c.Mode == "cbc" || g.c.Mode == "cfb" || g.c.Mode == "ofb") {
		g.iv = slices.Clone(g.oiv)
	}
	if key != nil {
		if g.c.VarKey {
			g.keyLen = len(key)
		} else if !g.checkKey(x, key) {
			return false
		}
		setKey(key)
		g.keySet = true
	}
	return true
}

func (m *blockMode) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	m.buf = m.buf[:0]
	m.cbc = nil
	return m.initGeneric(x, key, iv, func(key []byte) { m.b = m.newBlock(key) })
}

// cipher runs the mode over whole blocks of in into out, which is in or does not overlap it.
func (m *blockMode) cipher(out, in []byte) {
	out = out[:len(in)]
	bs := m.b.BlockSize()
	if m.c.Mode == "cbc" {
		if m.cbc == nil {
			iv := m.iv
			if len(iv) != bs {
				iv = make([]byte, bs)
			}
			if m.enc {
				m.cbc = cipher.NewCBCEncrypter(m.b, iv)
			} else {
				m.cbc = cipher.NewCBCDecrypter(m.b, iv)
			}
		}
		m.cbc.CryptBlocks(out, in)
		return
	}
	for i := 0; i < len(in); i += bs {
		if m.enc {
			m.b.Encrypt(out[i:i+bs], in[i:i+bs])
		} else {
			m.b.Decrypt(out[i:i+bs], in[i:i+bs])
		}
	}
}

func (m *blockMode) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	if !m.keySet {
		x.Q.Raise(Raised{LibProv, "no key set"})
		return 0, false
	}
	bs := m.c.Block
	var nextBlocks int
	if len(m.buf) != 0 {
		k := min(bs-len(m.buf), len(in))
		m.buf = append(m.buf, in[:k]...)
		in = in[k:]
		nextBlocks = len(in) &^ (bs - 1)
	} else {
		nextBlocks = len(in) &^ (bs - 1)
	}
	written := 0
	if len(m.buf) == bs && (m.enc || len(in) > 0 || !m.pad) {
		m.cipher(out, m.buf)
		m.buf = m.buf[:0]
		written = bs
	}
	if nextBlocks > 0 && !m.enc && m.pad && nextBlocks == len(in) {
		nextBlocks -= bs
	}
	if nextBlocks > 0 {
		m.cipher(out[written:], in[:nextBlocks])
		written += nextBlocks
		in = in[nextBlocks:]
	}
	m.buf = append(m.buf, in...)
	return written, true
}

func (m *blockMode) final(x *CipherCtx, out []byte) (int, bool) {
	if !m.keySet {
		x.Q.Raise(Raised{LibProv, "no key set"})
		return 0, false
	}
	bs := m.c.Block
	if m.enc {
		switch {
		case m.pad:
			p := byte(bs - len(m.buf))
			for len(m.buf) < bs {
				m.buf = append(m.buf, p)
			}
		case len(m.buf) == 0:
			return 0, true
		case len(m.buf) != bs:
			x.Q.Raise(Raised{LibProv, "wrong final block length"})
			return 0, false
		}
		m.cipher(out, m.buf)
		m.buf = m.buf[:0]
		return bs, true
	}
	if len(m.buf) != bs {
		if len(m.buf) == 0 && !m.pad {
			return 0, true
		}
		x.Q.Raise(Raised{LibProv, "wrong final block length"})
		return 0, false
	}
	m.cipher(m.buf, m.buf)
	n := bs
	if m.pad {
		p := int(m.buf[bs-1])
		if p == 0 || p > bs {
			x.Q.Raise(Raised{LibProv, "bad decrypt"})
			return 0, false
		}
		for i := range p {
			if m.buf[bs-1-i] != byte(p) {
				x.Q.Raise(Raised{LibProv, "bad decrypt"})
				return 0, false
			}
		}
		n = bs - p
	}
	copy(out, m.buf[:n])
	m.buf = m.buf[:0]
	return n, true
}

// streamMode is the stream modes and ciphers ossl_cipher_generic_stream_update runs: CFB, OFB,
// CTR, RC4, ChaCha20, and, outside TLS, rc4-hmac-md5 and the AES CBC-HMAC ciphers.
type streamMode struct {
	generic
	s cipher.Stream
	// cbc is the AES CBC-HMAC ciphers' CBC, which takes whole blocks only and pads none.
	cbc cipher.BlockMode
}

func (m *streamMode) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	return m.initGeneric(x, key, iv, func(key []byte) {
		m.s, m.cbc = nil, nil
		switch m.c.Kind {
		case "rc4", "rc4-hmac-md5":
			k := key
			switch {
			case len(k) == 0:
				k = make([]byte, 256)
			case len(k) > 256:
				k = k[:256]
			}
			m.s, _ = rc4.NewCipher(k)
		case "chacha20":
			m.s = block.NewChaCha20(key, m.iv)
		case "cbc-hmac":
			b := m.newBlock(key)
			if m.enc {
				m.cbc = cipher.NewCBCEncrypter(b, m.iv)
			} else {
				m.cbc = cipher.NewCBCDecrypter(b, m.iv)
			}
		default:
			b := m.newBlock(key)
			switch m.c.Kind {
			case "cfb":
				m.s = block.NewCFB(b, m.iv, !m.enc)
			case "cfb8":
				m.s = block.NewCFB8(b, m.iv, !m.enc)
			case "cfb1":
				m.s = block.NewCFB1(b, m.iv, !m.enc)
			case "ofb":
				m.s = block.NewOFB(b, m.iv)
			case "ctr":
				m.s = cipher.NewCTR(b, m.iv)
			}
		}
	})
}

func (m *streamMode) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	if !m.keySet {
		x.Q.Raise(Raised{LibProv, "no key set"})
		return 0, false
	}
	if len(in) == 0 {
		return 0, true
	}
	if m.cbc != nil {
		if len(in)%16 != 0 {
			x.Q.Raise(Raised{LibProv, "cipher operation failed"})
			return 0, false
		}
		m.cbc.CryptBlocks(out[:len(in)], in)
		return len(in), true
	}
	m.s.XORKeyStream(out[:len(in)], in)
	return len(in), true
}

func (m *streamMode) final(x *CipherCtx, _ []byte) (int, bool) {
	if !m.keySet {
		x.Q.Raise(Raised{LibProv, "no key set"})
		return 0, false
	}
	return 0, true
}
