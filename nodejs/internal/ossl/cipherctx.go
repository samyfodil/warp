package ossl

import (
	"cmp"
	"io"
	"math"
)

// CipherCtx is an EVP_CIPHER_CTX over OpenSSL 3.0's providers: the calls node makes on one, each
// false where OpenSSL's fails, with the errors OpenSSL raises raised on Q.
type CipherCtx struct {
	Q *Queue
	// Legacy is whether the legacy provider is loaded, Rand what RAND_bytes draws from.
	Legacy bool
	Rand   io.Reader

	cipher  *Cipher
	encrypt bool
	noPad   bool
	p       provider
}

// provider is a provider's cipher context (algctx) and the functions it dispatches.
type provider interface {
	// init is OSSL_FUNC_cipher_encrypt_init or _decrypt_init, key and iv nil for none.
	init(x *CipherCtx, key, iv []byte) bool
	// update is OSSL_FUNC_cipher_update of in into out: out nil for no output buffer, in nil
	// for no input, of length n.
	update(x *CipherCtx, out, in []byte, n int) (int, bool)
	final(x *CipherCtx, out []byte) (int, bool)
	set(x *CipherCtx, p param) bool
	// tag is the AEAD_TAG parameter get of n bytes.
	tag(x *CipherCtx, n int) ([]byte, bool)
	keyLength() int
	ivLength() int
	base() *generic
}

// param is the one parameter a set_ctx_params call of node's carries.
type param struct {
	kind  paramKind
	n     int
	data  []byte
	isNil bool
}

type paramKind int

const (
	paramKeyLen paramKind = iota
	paramIVLen
	paramPadding
	paramTag
	// paramAlgorithmID is OSSL_CIPHER_PARAM_ALGORITHM_ID_PARAMS: an AlgorithmIdentifier's
	// parameters, encoded.
	paramAlgorithmID
)

// Init is EVP_CipherInit_ex: c the cipher (nil to keep the context's), key and iv nil for none.
func (x *CipherCtx) Init(c *Cipher, encrypt bool, key, iv []byte) bool {
	if c == nil && x.cipher == nil {
		x.Q.Raise(Raised{LibEVP, "no cipher set"})
		return false
	}
	if c != nil && x.cipher != nil {
		noPad := x.noPad
		*x = CipherCtx{Q: x.Q, Legacy: x.Legacy, Rand: x.Rand, noPad: noPad}
	}
	x.encrypt = encrypt
	if c != nil {
		if !c.Fetchable(x.Legacy) {
			x.Q.Raise(Raised{LibEVP, "unsupported"})
			return false
		}
		x.cipher = c
	}
	if x.p == nil {
		x.p = newProvider(x.cipher)
	}
	if x.noPad && !x.SetPadding(false) {
		return false
	}
	return x.p.init(x, key, iv)
}

// Cipher is the context's cipher.
func (x *CipherCtx) Cipher() *Cipher { return x.cipher }

// Encrypting is whether the context encrypts.
func (x *CipherCtx) Encrypting() bool { return x.encrypt }

// KeyLength is EVP_CIPHER_CTX_get_key_length.
func (x *CipherCtx) KeyLength() int { return x.p.keyLength() }

// IVLength is EVP_CIPHER_CTX_get_iv_length.
func (x *CipherCtx) IVLength() int { return x.p.ivLength() }

// SetKeyLength is EVP_CIPHER_CTX_set_key_length.
func (x *CipherCtx) SetKeyLength(n int) bool {
	if x.KeyLength() == n {
		return true
	}
	if !keyLengthSettable(x.cipher) {
		x.Q.Raise(Raised{LibEVP, "invalid key length"})
		return false
	}
	return x.p.set(x, param{kind: paramKeyLen, n: n})
}

func keyLengthSettable(c *Cipher) bool {
	switch c.Kind {
	case "ocb", "xts", "chacha20", "rc4-hmac-md5", "cbc-hmac":
		return true
	}
	return c.VarKey
}

// SetIVLength is EVP_CIPHER_CTX_ctrl's EVP_CTRL_AEAD_SET_IVLEN.
func (x *CipherCtx) SetIVLength(n int) bool {
	if n < 0 {
		return false
	}
	return x.p.set(x, param{kind: paramIVLen, n: n})
}

// SetTag is EVP_CIPHER_CTX_ctrl's EVP_CTRL_AEAD_SET_TAG with tag.
func (x *CipherCtx) SetTag(tag []byte) bool {
	return x.p.set(x, param{kind: paramTag, n: len(tag), data: tag})
}

// SetTagLength is EVP_CIPHER_CTX_ctrl's EVP_CTRL_AEAD_SET_TAG with no tag, the length alone.
func (x *CipherCtx) SetTagLength(n int) bool {
	return x.p.set(x, param{kind: paramTag, n: n, isNil: true})
}

// Tag is EVP_CIPHER_CTX_ctrl's EVP_CTRL_AEAD_GET_TAG of n bytes.
func (x *CipherCtx) Tag(n int) ([]byte, bool) { return x.p.tag(x, n) }

// SetPadding is EVP_CIPHER_CTX_set_padding.
func (x *CipherCtx) SetPadding(pad bool) bool {
	x.noPad = !pad
	n := 0
	if pad {
		n = 1
	}
	return x.p.set(x, param{kind: paramPadding, n: n})
}

// ASN1ToParam is EVP_CIPHER_asn1_to_param: the cipher's parameters from those of its
// AlgorithmIdentifier, t (nil when absent). RC2's provider decodes them itself; a key wrap takes
// none; GCM, CCM, XTS and OCB cannot here; the others take their IV as an OCTET STRING.
func (x *CipherCtx) ASN1ToParam(t *Value) bool {
	ret := -1
	switch c := x.cipher; {
	case c.Alg == "rc2":
		var der []byte
		if t != nil {
			der = t.DER
		}
		if x.p.set(x, param{kind: paramAlgorithmID, data: der}) {
			ret = 1
		}
	case c.Mode == "wrap":
		ret = 1
	case c.Mode == "gcm":
		ret = 0
	case c.Mode == "ccm" || c.Mode == "xts" || c.Mode == "ocb":
		ret = -2
	default:
		ret = x.asn1IV(t)
	}
	switch {
	case ret == -2:
		x.Q.Raise(Raised{LibEVP, "unsupported cipher"})
	case ret <= 0:
		x.Q.Raise(Raised{LibEVP, "cipher parameter error"})
	}
	return ret > 0
}

// asn1IV is EVP_CIPHER_get_asn1_iv's outcome as EVP_CIPHER_asn1_to_param takes it.
func (x *CipherCtx) asn1IV(t *Value) int {
	if t == nil {
		return 1
	}
	if t.Tag != tagOctetString {
		x.Q.Raise(Raised{LibASN1, "data is wrong"})
		return -1
	}
	if len(t.Bytes) != x.IVLength() || !x.Init(nil, x.encrypt, nil, t.Bytes) {
		return -1
	}
	return 1
}

// BlockSize is EVP_CIPHER_CTX_get_block_size.
func (x *CipherCtx) BlockSize() int { return x.cipher.Block }

// OutSize is the room Update needs for n bytes in: the most a provider writes, a block held back
// or a key wrap's 16 bytes more.
func (x *CipherCtx) OutSize(n int) int { return n + x.BlockSize() + 16 }

// Update is EVP_CipherUpdate of in into out, of OutSize(len(in)) bytes: the length it wrote.
func (x *CipherCtx) Update(out, in []byte) (int, bool) {
	if in == nil {
		in = []byte{}
	}
	return x.update(out, in, len(in))
}

// UpdateAAD is EVP_CipherUpdate with no output buffer: additional data, or for a key wrap the
// length of what it would write.
func (x *CipherCtx) UpdateAAD(in []byte) (int, bool) {
	if in == nil {
		in = []byte{}
	}
	return x.update(nil, in, len(in))
}

// UpdateLength is EVP_CipherUpdate with neither input nor output: CCM's message length.
func (x *CipherCtx) UpdateLength(n int) bool {
	_, ok := x.update(nil, nil, n)
	return ok
}

func (x *CipherCtx) update(out, in []byte, n int) (int, bool) {
	if x.cipher == nil {
		x.Q.Raise(Raised{LibEVP, "no cipher set"})
		return 0, false
	}
	w, ok := x.p.update(x, out, in, n)
	if ok && w > math.MaxInt32 {
		x.Q.Raise(Raised{LibEVP, "update error"})
		return 0, false
	}
	if !ok {
		w = 0
	}
	return w, ok
}

// Final is EVP_CipherFinal_ex into out, of BlockSize bytes: the length it wrote.
func (x *CipherCtx) Final(out []byte) (int, bool) {
	if x.cipher == nil {
		x.Q.Raise(Raised{LibEVP, "no cipher set"})
		return 0, false
	}
	n, ok := x.p.final(x, out)
	if !ok {
		return 0, false
	}
	return n, true
}

func newProvider(c *Cipher) provider {
	g := generic{c: c, keyLen: c.Key, ivLen: c.IV, pad: true}
	if c.Alg == "rc2" {
		g.keyBits = cmp.Or(rc2Bits[c.NID], 128)
	}
	switch c.Kind {
	case "ecb", "cbc":
		return &blockMode{generic: g}
	case "gcm":
		return &gcmMode{generic: g, tagLen: -1}
	case "ccm":
		return &ccmMode{generic: g, m: 12, l: 8}
	case "ocb":
		return &ocbMode{generic: g, tagLen: 16}
	case "xts":
		return &xtsMode{generic: g}
	case "wrap", "wrap-pad":
		g.pad = c.Kind == "wrap-pad"
		return &aesWrap{generic: g}
	case "des3-wrap":
		return &des3Wrap{generic: g}
	case "chacha20-poly1305":
		return &chachaPoly{generic: g}
	}
	return &streamMode{generic: g}
}
