package ossl

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"io"

	"github.com/samyfodil/warp/nodejs/internal/block"
)

// xtsMode is cipher_aes_xts.c's provider: each update one data unit under the same tweak.
type xtsMode struct {
	generic
	k1, k2 cipher.Block
}

// xtsMaxBlocks is IEEE Std 1619-2018's limit on the blocks of a data unit.
const xtsMaxBlocks = 1 << 20

func (m *xtsMode) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	if iv != nil && !m.initIV(x, iv) {
		return false
	}
	if key != nil {
		if !m.checkKey(x, key) {
			return false
		}
		half := len(key) / 2
		// Decryption with equal halves is allowed, as ossl_aes_xts_allow_insecure_decrypt has it.
		if m.enc && subtle.ConstantTimeCompare(key[:half], key[half:]) == 1 {
			x.Q.Raise(Raised{LibProv, "xts duplicated keys"})
			return false
		}
		m.k1, _ = aes.NewCipher(key[:half])
		m.k2, _ = aes.NewCipher(key[half:])
		m.keySet = true
	}
	return true
}

// set refuses another key length, and raises nothing for it.
func (m *xtsMode) set(_ *CipherCtx, p param) bool {
	return p.kind != paramKeyLen || p.n == m.keyLen
}

func (m *xtsMode) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	ok := m.keySet && m.ivSet && out != nil && in != nil && len(in) >= 16
	if ok && len(in) > xtsMaxBlocks*16 {
		x.Q.Raise(Raised{LibProv, "xts data unit is too large"})
		ok = false
	}
	if !ok {
		x.Q.Raise(Raised{LibProv, "cipher operation failed"})
		return 0, false
	}
	block.XTS(m.k1, m.k2, m.iv, out[:len(in)], in, !m.enc)
	return len(in), true
}

func (m *xtsMode) final(*CipherCtx, []byte) (int, bool) { return 0, true }

// aesWrap is cipher_aes_wrp.c's provider, RFC 3394 or, padding, RFC 5649. Its padding is the
// cipher's, which EVP_CIPHER_CTX_set_padding does not change.
type aesWrap struct {
	generic
	b cipher.Block
}

func (m *aesWrap) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	if iv != nil && !m.initIV(x, iv) {
		return false
	}
	if key != nil {
		if !m.checkKey(x, key) {
			return false
		}
		m.b, _ = aes.NewCipher(key)
	}
	return true
}

func (m *aesWrap) set(x *CipherCtx, p param) bool {
	if p.kind == paramKeyLen && m.keyLen != p.n {
		x.Q.Raise(Raised{LibProv, "invalid key length"})
		return false
	}
	return true
}

func (m *aesWrap) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	if len(in) == 0 {
		return 0, true
	}
	// aes_wrap_cipher_internal's -1, which aes_wrap_cipher takes for an output too long.
	tooLong := func(reason string) (int, bool) {
		x.Q.Raise(Raised{LibProv, reason}, Raised{LibEVP, "update error"})
		return 0, false
	}
	n := len(in)
	if !m.enc && (n < 16 || n%8 != 0) || !m.pad && n%8 != 0 {
		return tooLong("invalid input length")
	}
	if out == nil {
		if !m.enc {
			return n - 8, true
		}
		if m.pad {
			n = (n + 7) / 8 * 8
		}
		return n + 8, true
	}
	var iv []byte
	if m.ivSet {
		iv = m.iv
	}
	var r []byte
	var ok bool
	switch {
	case m.pad && m.enc:
		r, ok = block.WrapPad(m.b, iv, in)
	case m.pad:
		r, ok = block.UnwrapPad(m.b, iv, in)
	case m.enc:
		r, ok = block.Wrap(m.b, iv, in)
	default:
		r, ok = block.Unwrap(m.b, iv, in)
	}
	if !ok {
		return tooLong("cipher operation failed")
	}
	return copy(out, r), true
}

func (m *aesWrap) final(*CipherCtx, []byte) (int, bool) { return 0, true }

// des3Wrap is cipher_tdes_wrap.c's provider, RFC 3217's wrap with DES-EDE3.
type des3Wrap struct {
	generic
	b cipher.Block
}

// evpMaxChunk is EVP_MAXCHUNK, the longest input des3-wrap takes.
const evpMaxChunk = 1 << 30

func (m *des3Wrap) init(x *CipherCtx, key, iv []byte) bool {
	m.enc = x.encrypt
	return m.initGeneric(x, key, iv, func(key []byte) { m.b = newBlock(m.c, key) })
}

func (m *des3Wrap) update(x *CipherCtx, out, in []byte, _ int) (int, bool) {
	if len(in) == 0 {
		return 0, true
	}
	n, ok := m.cipher(x, out, in)
	if !ok {
		x.Q.Raise(Raised{LibProv, "cipher operation failed"})
	}
	return n, ok
}

// cipher is tdes_wrap_cipher_internal.
func (m *des3Wrap) cipher(x *CipherCtx, out, in []byte) (int, bool) {
	if len(in) >= evpMaxChunk || len(in)%8 != 0 {
		return 0, false
	}
	if m.enc {
		if out == nil {
			return len(in) + 16, true
		}
		var iv [8]byte
		if _, err := io.ReadFull(x.Rand, iv[:]); err != nil {
			return 0, false
		}
		return copy(out, block.DES3Wrap(m.b, iv, in)), true
	}
	if len(in) < 24 {
		return 0, false
	}
	if out == nil {
		return len(in) - 16, true
	}
	r, ok := block.DES3Unwrap(m.b, in)
	if !ok {
		return 0, false
	}
	return copy(out, r), true
}

func (m *des3Wrap) final(x *CipherCtx, _ []byte) (int, bool) {
	if !m.keySet {
		x.Q.Raise(Raised{LibProv, "no key set"})
		return 0, false
	}
	return 0, true
}
