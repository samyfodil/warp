package ossl

import (
	"crypto/cipher"
	"crypto/subtle"
	"io"
	"slices"

	"github.com/samyfodil/warp/nodejs/internal/block"
)

// The IV states of the GCM and OCB providers.
const (
	ivUninitialised = iota
	ivBuffered
	ivCopied
	ivFinished
)

// gcmMode is ciphercommon_gcm.c's provider.
type gcmMode struct {
	generic
	b       cipher.Block
	g       *block.GCM
	ivState int
	// tagLen is the tag's length, -1 before one is set or made.
	tagLen int
	buf    [16]byte
}

func (m *gcmMode) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	if iv != nil {
		if len(iv) == 0 || len(iv) > 128 {
			x.Q.Raise(Raised{LibProv, "invalid iv length"})
			return false
		}
		m.ivLen = len(iv)
		m.iv = slices.Clone(iv)
		m.ivState = ivBuffered
	}
	if key != nil {
		if !m.checkKey(x, key) {
			return false
		}
		m.b = newBlock(m.c, key)
		m.keySet = true
	}
	return true
}

func (m *gcmMode) set(x *CipherCtx, p param) bool {
	switch p.kind {
	case paramTag:
		if p.isNil || p.n > 16 {
			x.Q.Raise(Raised{LibProv, "failed to get parameter"})
			return false
		}
		if p.n == 0 || m.enc {
			x.Q.Raise(Raised{LibProv, "invalid tag"})
			return false
		}
		copy(m.buf[:], p.data)
		m.tagLen = p.n
	case paramIVLen:
		if p.n == 0 || p.n > 128 {
			x.Q.Raise(Raised{LibProv, "invalid iv length"})
			return false
		}
		if m.ivLen != p.n {
			if m.ivState != ivUninitialised {
				m.ivState = ivFinished
			}
			m.ivLen = p.n
		}
	}
	return true
}

func (m *gcmMode) tag(x *CipherCtx, n int) ([]byte, bool) {
	if n == 0 || n > 16 || !m.enc || m.tagLen < 0 {
		x.Q.Raise(Raised{LibProv, "invalid tag"})
		return nil, false
	}
	return slices.Clone(m.buf[:n]), true
}

func (m *gcmMode) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	if len(in) == 0 {
		return 0, true
	}
	if !m.cipher(x, out, in, false) {
		x.Q.Raise(Raised{LibProv, "cipher operation failed"})
		return 0, false
	}
	return len(in), true
}

func (m *gcmMode) final(x *CipherCtx, _ []byte) (int, bool) {
	return 0, m.cipher(x, nil, nil, true)
}

// cipher is gcm_cipher_internal: additional data for out nil, the tag for final.
func (m *gcmMode) cipher(x *CipherCtx, out, in []byte, final bool) bool {
	if !m.keySet || m.ivState == ivFinished {
		return false
	}
	if m.ivState == ivUninitialised {
		// gcm_iv_generate: an encryption draws an IV of at least 96 bits.
		if !m.enc || m.ivLen < 12 {
			return false
		}
		m.iv = make([]byte, m.ivLen)
		if _, err := io.ReadFull(x.Rand, m.iv); err != nil {
			return false
		}
		m.ivState = ivBuffered
	}
	if m.ivState == ivBuffered {
		m.g = block.NewGCM(m.b, m.iv[:m.ivLen])
		m.ivState = ivCopied
	}
	if !final {
		if out == nil {
			return m.g.AAD(in)
		}
		m.g.Crypt(out[:len(in)], in, !m.enc)
		return true
	}
	if !m.enc && m.tagLen < 0 {
		return false
	}
	t := m.g.Tag()
	if m.enc {
		m.buf, m.tagLen = t, 16
	} else if subtle.ConstantTimeCompare(t[:m.tagLen], m.buf[:m.tagLen]) != 1 {
		return false
	}
	m.ivState = ivFinished
	return true
}

// ccmMode is ciphercommon_ccm.c's provider: m the tag's length, l the message length field's.
type ccmMode struct {
	generic
	m, l           int
	ccm            *block.CCM
	lenSet, tagSet bool
	buf            [16]byte
}

func (c *ccmMode) ivLength() int { return 15 - c.l }

func (c *ccmMode) init(x *CipherCtx, key, iv []byte) bool {
	c.enc = x.encrypt
	if iv != nil {
		if len(iv) != c.ivLength() {
			x.Q.Raise(Raised{LibProv, "invalid iv length"})
			return false
		}
		c.iv = slices.Clone(iv)
		c.ivSet = true
	}
	if key != nil {
		if !c.checkKey(x, key) {
			return false
		}
		c.ccm = block.NewCCM(newBlock(c.c, key), c.m, c.l)
		c.keySet = true
	}
	return true
}

func (c *ccmMode) set(x *CipherCtx, p param) bool {
	switch p.kind {
	case paramTag:
		if p.n&1 != 0 || p.n < 4 || p.n > 16 {
			x.Q.Raise(Raised{LibProv, "invalid tag length"})
			return false
		}
		if !p.isNil {
			if c.enc {
				x.Q.Raise(Raised{LibProv, "tag not needed"})
				return false
			}
			copy(c.buf[:], p.data)
			c.tagSet = true
		}
		c.m = p.n
	case paramIVLen:
		if p.n > 13 || p.n < 7 {
			x.Q.Raise(Raised{LibProv, "invalid iv length"})
			return false
		}
		if l := 15 - p.n; c.l != l {
			c.l, c.ivSet = l, false
		}
	}
	return true
}

func (c *ccmMode) tag(x *CipherCtx, n int) ([]byte, bool) {
	if !c.enc || !c.tagSet {
		x.Q.Raise(Raised{LibProv, "tag not set"})
		return nil, false
	}
	t, ok := c.ccm.Tag(n)
	if !ok {
		return nil, false
	}
	c.tagSet, c.ivSet, c.lenSet = false, false, false
	return t, true
}

func (c *ccmMode) update(x *CipherCtx, out, in []byte, n int) (int, bool) {
	w, ok := c.cipher(out, in, n)
	if !ok {
		x.Q.Raise(Raised{LibProv, "cipher operation failed"})
	}
	return w, ok
}

func (c *ccmMode) final(_ *CipherCtx, out []byte) (int, bool) {
	_, ok := c.cipher(out, nil, 0)
	return 0, ok
}

// cipher is ccm_cipher_internal: with out nil, the message length (in nil) or additional data;
// with in nil, the end, which does nothing.
func (c *ccmMode) cipher(out, in []byte, n int) (int, bool) {
	if !c.keySet {
		return 0, false
	}
	if in == nil && out != nil {
		return 0, true
	}
	if !c.ivSet {
		return 0, false
	}
	if out == nil {
		if in == nil {
			return n, c.setIV(n)
		}
		if !c.lenSet && len(in) > 0 {
			return 0, false
		}
		c.ccm.AAD(in)
		return len(in), true
	}
	if !c.lenSet && !c.setIV(len(in)) {
		return 0, false
	}
	if c.enc {
		if !c.ccm.Encrypt(out[:len(in)], in) {
			return 0, false
		}
		c.tagSet = true
		return len(in), true
	}
	if !c.tagSet {
		return 0, false
	}
	ok := c.ccm.Decrypt(out[:len(in)], in)
	if ok {
		t, tok := c.ccm.Tag(c.m)
		ok = tok && subtle.ConstantTimeCompare(t, c.buf[:c.m]) == 1
	}
	if !ok {
		clear(out[:len(in)])
		return 0, false
	}
	c.ivSet, c.tagSet, c.lenSet = false, false, false
	return len(in), true
}

func (c *ccmMode) setIV(mlen int) bool {
	if !c.ccm.SetIV(c.iv[:c.ivLength()], uint64(mlen)) {
		return false
	}
	c.lenSet = true
	return true
}

// ocbMode is cipher_aes_ocb.c's provider: whole blocks of text and of additional data go through
// as they come, each one's last partial block at the end.
type ocbMode struct {
	generic
	o               *block.OCB
	ivState         int
	tagLen          int
	tagBuf          [16]byte
	aadBuf, dataBuf []byte
}

func (m *ocbMode) init(x *CipherCtx, key, iv []byte) bool {
	m.aadBuf, m.dataBuf = m.aadBuf[:0], m.dataBuf[:0]
	m.enc = x.encrypt
	if iv != nil {
		if len(iv) != m.ivLen {
			if len(iv) < 1 || len(iv) > 15 {
				x.Q.Raise(Raised{LibProv, "invalid iv length"})
				return false
			}
			m.ivLen = len(iv)
		}
		if !m.initIV(x, iv) {
			return false
		}
		m.ivState = ivBuffered
	}
	if key != nil {
		if !m.checkKey(x, key) {
			return false
		}
		m.o = block.NewOCB(newBlock(m.c, key))
		m.keySet = true
	}
	return true
}

func (m *ocbMode) set(x *CipherCtx, p param) bool {
	switch p.kind {
	case paramTag:
		if p.isNil {
			if p.n > 16 {
				x.Q.Raise(Raised{LibProv, "invalid tag length"})
				return false
			}
			m.tagLen = p.n
			return true
		}
		if m.enc {
			x.Q.Raise(Raised{LibProv, "passed invalid argument"})
			return false
		}
		if p.n != m.tagLen {
			x.Q.Raise(Raised{LibProv, "invalid tag length"})
			return false
		}
		copy(m.tagBuf[:], p.data)
	case paramIVLen:
		if p.n < 1 || p.n > 15 {
			return false
		}
		if m.ivLen != p.n {
			m.ivLen, m.ivState = p.n, ivUninitialised
		}
	case paramKeyLen:
		if m.keyLen != p.n {
			x.Q.Raise(Raised{LibProv, "invalid key length"})
			return false
		}
	}
	return true
}

func (m *ocbMode) tag(x *CipherCtx, n int) ([]byte, bool) {
	if !m.enc || n != m.tagLen {
		x.Q.Raise(Raised{LibProv, "invalid tag length"})
		return nil, false
	}
	return slices.Clone(m.tagBuf[:m.tagLen]), true
}

// updateIV is update_iv: the IV goes to OCB on first use.
func (m *ocbMode) updateIV() bool {
	if m.ivState == ivFinished || m.ivLen < 1 || m.ivLen > 15 {
		return false
	}
	if m.ivState == ivBuffered {
		if !m.o.SetIV(m.iv[:m.ivLen], m.tagLen) {
			return false
		}
		m.ivState = ivCopied
	}
	return true
}

func (m *ocbMode) update(_ *CipherCtx, out, in []byte, _ int) (int, bool) {
	if !m.keySet || !m.updateIV() {
		return 0, false
	}
	if len(in) == 0 {
		return 0, true
	}
	aad := out == nil
	buf := &m.dataBuf
	if aad {
		buf = &m.aadBuf
	}
	run := func(o, b []byte) {
		if aad {
			m.o.AAD(b)
		} else {
			m.o.Crypt(o[:len(b)], b, !m.enc)
		}
	}
	if len(*buf) != 0 {
		k := min(16-len(*buf), len(in))
		*buf = append(*buf, in[:k]...)
		in = in[k:]
	}
	next := len(in) &^ 15
	written := 0
	if len(*buf) == 16 {
		run(out, *buf)
		*buf = (*buf)[:0]
		written = 16
	}
	if next > 0 {
		var o []byte
		if !aad {
			o = out[written:]
		}
		run(o, in[:next])
		written += next
		in = in[next:]
	}
	*buf = append(*buf, in...)
	return written, true
}

func (m *ocbMode) final(_ *CipherCtx, out []byte) (int, bool) {
	if !m.keySet || !m.updateIV() {
		return 0, false
	}
	n := len(m.dataBuf)
	if n > 0 {
		m.o.Crypt(out[:n], m.dataBuf, !m.enc)
		m.dataBuf = m.dataBuf[:0]
	}
	if len(m.aadBuf) > 0 {
		m.o.AAD(m.aadBuf)
		m.aadBuf = m.aadBuf[:0]
	}
	if m.tagLen < 1 || m.tagLen > 16 {
		return 0, false
	}
	t := m.o.Tag()
	if m.enc {
		copy(m.tagBuf[:], t[:m.tagLen])
	} else if subtle.ConstantTimeCompare(t[:m.tagLen], m.tagBuf[:m.tagLen]) != 1 {
		return 0, false
	}
	m.ivState = ivFinished
	return n, true
}

// chachaPoly is cipher_chacha20_poly1305.c's provider outside TLS.
type chachaPoly struct {
	generic
	key    []byte
	p      *block.ChaChaPoly
	tagLen int
	tagBuf [16]byte
}

func (m *chachaPoly) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	if !m.initGeneric(x, key, iv, func(key []byte) { m.key = slices.Clone(key) }) {
		return false
	}
	if iv != nil || key != nil {
		m.p = nil
		if m.keySet && m.ivSet {
			m.p = block.NewChaChaPoly(m.key, m.iv)
		}
	}
	return true
}

func (m *chachaPoly) set(x *CipherCtx, p param) bool {
	switch p.kind {
	case paramIVLen:
		if p.n != 12 {
			x.Q.Raise(Raised{LibProv, "invalid iv length"})
			return false
		}
	case paramTag:
		if p.n == 0 || p.n > 16 {
			x.Q.Raise(Raised{LibProv, "invalid tag length"})
			return false
		}
		if !p.isNil {
			if m.enc {
				x.Q.Raise(Raised{LibProv, "tag not needed"})
				return false
			}
			copy(m.tagBuf[:], p.data)
		}
		m.tagLen = p.n
	}
	return true
}

func (m *chachaPoly) tag(x *CipherCtx, n int) ([]byte, bool) {
	if !m.enc {
		x.Q.Raise(Raised{LibProv, "tag not set"})
		return nil, false
	}
	if n == 0 || n > 16 {
		x.Q.Raise(Raised{LibProv, "invalid tag length"})
		return nil, false
	}
	return slices.Clone(m.tagBuf[:n]), true
}

func (m *chachaPoly) update(_ *CipherCtx, out, in []byte, _ int) (int, bool) {
	if len(in) == 0 {
		return 0, true
	}
	if out == nil {
		m.p.AAD(in)
	} else {
		m.p.Crypt(out[:len(in)], in, !m.enc)
	}
	return len(in), true
}

func (m *chachaPoly) final(*CipherCtx, []byte) (int, bool) {
	if m.enc {
		m.tagBuf = m.p.Tag()
		return 0, true
	}
	return 0, m.p.Verify(m.tagBuf[:m.tagLen])
}
