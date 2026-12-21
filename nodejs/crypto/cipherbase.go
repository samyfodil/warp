package crypto

import (
	"math"
	"slices"
	"strconv"

	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// noAuthTagLength is node's kNoAuthTagLength, the unsigned -1: no authentication tag length given.
const noAuthTagLength = math.MaxUint32

// The states of a Decipheriv's authentication tag.
const (
	authTagUnknown = iota
	authTagKnown
	authTagPassedToOpenSSL
)

// cipherBase is node's CipherBase (src/crypto/crypto_cipher.cc), the handle of a Cipheriv or a
// Decipheriv, over an EVP cipher context whose errors go on the binding's OpenSSL error queue.
type cipherBase struct {
	b       *binding
	decrypt bool
	// ctx is nil once final ran.
	ctx               *ossl.CipherCtx
	authTagState      int
	authTagLen        uint32
	authTag           [16]byte
	pendingAuthFailed bool
	maxMessageSize    int
	scratch           []byte
}

func newCipherBase(b *binding, decrypt bool) *cipherBase {
	return &cipherBase{b: b, decrypt: decrypt, authTagLen: noAuthTagLength}
}

func (c *cipherBase) queue() *ossl.Queue { return &c.b.q.Queue }

func (c *cipherBase) coded(ctor, code, msg string) error { return errors.Coded(c.b.r, ctor, code, msg) }

func (c *cipherBase) invalidIV() error {
	return c.coded("TypeError", "ERR_CRYPTO_INVALID_IV", "Invalid initialization vector")
}

func (c *cipherBase) invalidAuthTag(msg string) error {
	return c.coded("TypeError", "ERR_CRYPTO_INVALID_AUTH_TAG", msg)
}

func invalidTagLength(n uint32) string {
	return "Invalid authentication tag length: " + strconv.FormatUint(uint64(n), 10)
}

// throwCryptoError is ThrowCryptoError(env, ERR_peek_error(), msg): an Error of the queue's oldest
// error, with every error queued in its opensslErrorStack, or of msg on an empty queue.
func (c *cipherBase) throwCryptoError(msg string) error {
	if c.queue().Len() == 0 {
		e, err := c.b.r.NewError("Error", msg)
		return errors.Throw(e, err)
	}
	return c.b.throwQueued()
}

// mark is MarkPopErrorOnReturn: the errors raised until the function it returns runs are popped,
// the ones a throw took off the queue aside.
func (c *cipherBase) mark() func() {
	q := c.queue()
	q.SetMark()
	return q.PopToMark
}

func validGCMTagLength(n uint32) bool { return n == 4 || n == 8 || n >= 12 && n <= 16 }

func (c *cipherBase) cipher() *ossl.Cipher { return c.ctx.Cipher() }

func (c *cipherBase) isMode(mode string) bool { return c.cipher().Mode == mode }

// initIV is CipherBase::InitIv of the cipher named name.
func (c *cipherBase) initIV(name string, key, iv []byte, tagLen uint32) error {
	defer c.mark()()
	ci := ossl.CipherByName(cString(name), legacyProvider(c.b.r))
	if ci == nil {
		return c.coded("Error", "ERR_CRYPTO_UNKNOWN_CIPHER", "Unknown cipher")
	}
	hasIV := len(iv) > 0
	switch {
	case !hasIV && ci.IV != 0,
		!ci.AEAD() && hasIV && len(iv) != ci.IV,
		ci.Kind == "chacha20-poly1305" && len(iv) > 12:
		return c.invalidIV()
	}
	return c.commonInit(name, ci, key, iv, tagLen)
}

// commonInit is CipherBase::CommonInit. Node passes an empty key or IV as one, of no bytes.
func (c *cipherBase) commonInit(name string, ci *ossl.Cipher, key, iv []byte, tagLen uint32) error {
	defer c.mark()()
	c.ctx = &ossl.CipherCtx{Q: c.queue(), Legacy: legacyProvider(c.b.r), Rand: c.b.rnd}
	encrypt := !c.decrypt
	if !c.ctx.Init(ci, encrypt, nil, nil) {
		return c.throwCryptoError("Failed to initialize cipher")
	}
	if ci.AEAD() {
		if err := c.initAuthenticated(name, len(iv), tagLen); err != nil {
			return err
		}
	}
	if !c.ctx.SetKeyLength(len(key)) {
		c.ctx = nil
		return c.coded("RangeError", "ERR_CRYPTO_INVALID_KEYLEN", "Invalid key length")
	}
	if key == nil {
		key = []byte{}
	}
	if iv == nil {
		iv = []byte{}
	}
	if !c.ctx.Init(nil, encrypt, key, iv) {
		return c.throwCryptoError("Failed to initialize cipher")
	}
	return nil
}

// initAuthenticated is CipherBase::InitAuthenticated.
func (c *cipherBase) initAuthenticated(name string, ivLen int, tagLen uint32) error {
	defer c.mark()()
	if !c.ctx.SetIVLength(ivLen) {
		return c.invalidIV()
	}
	if c.isMode("gcm") {
		if tagLen != noAuthTagLength {
			if !validGCMTagLength(tagLen) {
				return c.invalidAuthTag(invalidTagLength(tagLen))
			}
			c.authTagLen = tagLen
		}
		return nil
	}
	if tagLen == noAuthTagLength {
		if c.cipher().Kind != "chacha20-poly1305" {
			return c.invalidAuthTag("authTagLength required for " + name)
		}
		tagLen = 16
	}
	if c.isMode("ccm") && c.decrypt {
		// Node refuses CCM decryption in FIPS mode, and asks OpenSSL whether it is on under
		// ClearErrorOnReturn, which empties the queue.
		c.queue().Clear()
	}
	if !c.ctx.SetTagLength(int(tagLen)) {
		return c.invalidAuthTag(invalidTagLength(tagLen))
	}
	c.authTagLen = tagLen
	if c.isMode("ccm") {
		c.maxMessageSize = math.MaxInt32
		switch ivLen {
		case 12:
			c.maxMessageSize = 1<<24 - 1
		case 13:
			c.maxMessageSize = 1<<16 - 1
		}
	}
	return nil
}

func (c *cipherBase) checkCCMMessageLength(n int) error {
	if n > c.maxMessageSize {
		return c.coded("RangeError", "ERR_CRYPTO_INVALID_MESSAGELEN", "Invalid message length")
	}
	return nil
}

// maybePassAuthTag is MaybePassAuthTagToOpenSSL.
func (c *cipherBase) maybePassAuthTag() bool {
	if c.authTagState == authTagKnown {
		if !c.ctx.SetTag(c.authTag[:c.authTagLen]) {
			return false
		}
		c.authTagState = authTagPassedToOpenSSL
	}
	return true
}

// update is the update method: the bytes data made.
func (c *cipherBase) update(data []byte) ([]byte, error) {
	defer c.mark()()
	if len(data) > math.MaxInt32 {
		return nil, c.coded("RangeError", "ERR_OUT_OF_RANGE", "data is too long")
	}
	out, ok, err := c.doUpdate(data)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, c.throwCryptoError("Trying to add data in unsupported state")
	}
	return out, nil
}

// doUpdate is CipherBase::Update: ok false for kErrorState, and the error thrown for
// kErrorMessageSize.
func (c *cipherBase) doUpdate(data []byte) ([]byte, bool, error) {
	if c.ctx == nil {
		return nil, false, nil
	}
	defer c.mark()()
	if c.isMode("ccm") {
		if err := c.checkCCMMessageLength(len(data)); err != nil {
			return nil, false, err
		}
	}
	if c.decrypt && c.cipher().AEAD() {
		// node CHECKs this: the tag was taken at a length the cipher sets.
		c.maybePassAuthTag()
	}
	if len(data)+c.ctx.BlockSize() > math.MaxInt32 {
		return nil, false, nil
	}
	if !c.decrypt && c.isMode("wrap") {
		if _, ok := c.ctx.UpdateAAD(data); !ok {
			return nil, false, nil
		}
	}
	out := c.out(c.ctx.OutSize(len(data)))
	n, ok := c.ctx.Update(out, data)
	if !ok && c.decrypt && c.isMode("ccm") {
		c.pendingAuthFailed = true
		return out[:n], true, nil
	}
	return out[:n], ok, nil
}

// out is the scratch space of n bytes the context writes to, which the caller copies out of
// before the next call.
func (c *cipherBase) out(n int) []byte {
	if cap(c.scratch) < n {
		c.scratch = make([]byte, n)
	}
	return c.scratch[:n]
}

// final is the final method: the last bytes.
func (c *cipherBase) final() ([]byte, error) {
	defer c.mark()()
	if c.ctx == nil {
		return nil, c.coded("Error", "ERR_CRYPTO_INVALID_STATE", "Invalid state")
	}
	auth := c.cipher().AEAD()
	out, ok := c.doFinal()
	if !ok {
		msg := "Unsupported state"
		if auth {
			msg = "Unsupported state or unable to authenticate data"
		}
		return nil, c.throwCryptoError(msg)
	}
	return out, nil
}

// doFinal is CipherBase::Final, which ends the context.
func (c *cipherBase) doFinal() ([]byte, bool) {
	defer func() { c.ctx, c.scratch = nil, nil }()
	aead := c.cipher().AEAD()
	if c.decrypt && aead {
		c.maybePassAuthTag()
	}
	// CCM decryption authenticated in update; EVP_CipherFinal_ex would fail.
	if c.decrypt && c.isMode("ccm") {
		return []byte{}, !c.pendingAuthFailed
	}
	out := c.out(c.ctx.BlockSize())
	n, ok := c.ctx.Final(out)
	out = out[:n]
	if ok && !c.decrypt && aead {
		if c.authTagLen == noAuthTagLength {
			c.authTagLen = uint32(len(c.authTag))
		}
		var tag []byte
		if tag, ok = c.ctx.Tag(int(c.authTagLen)); ok {
			copy(c.authTag[:], tag)
		}
	}
	return out, ok
}

// setAutoPadding is CipherBase::SetAutoPadding.
func (c *cipherBase) setAutoPadding(pad bool) bool {
	if c.ctx == nil {
		return false
	}
	defer c.mark()()
	return c.ctx.SetPadding(pad)
}

// setAAD is CipherBase::SetAAD, plaintextLen -1 for none given.
func (c *cipherBase) setAAD(aad []byte, plaintextLen int) (bool, error) {
	if c.ctx == nil || !c.cipher().AEAD() {
		return false, nil
	}
	defer c.mark()()
	if c.isMode("ccm") {
		if plaintextLen < 0 {
			return false, c.coded("TypeError", "ERR_MISSING_ARGS", "options.plaintextLength required for CCM mode with AAD")
		}
		if err := c.checkCCMMessageLength(plaintextLen); err != nil {
			return false, err
		}
		if c.decrypt && !c.maybePassAuthTag() {
			return false, nil
		}
		if !c.ctx.UpdateLength(plaintextLen) {
			return false, nil
		}
	}
	_, ok := c.ctx.UpdateAAD(aad)
	return ok, nil
}

// getAuthTag is CipherBase::GetAuthTag: the tag of a Cipheriv that ended, nil for undefined.
func (c *cipherBase) getAuthTag() []byte {
	if c.ctx != nil || c.decrypt || c.authTagLen == noAuthTagLength {
		return nil
	}
	return slices.Clone(c.authTag[:c.authTagLen])
}

// setAuthTag is CipherBase::SetAuthTag.
func (c *cipherBase) setAuthTag(tag []byte) (bool, error) {
	if c.ctx == nil || !c.cipher().AEAD() || !c.decrypt || c.authTagState != authTagUnknown {
		return false, nil
	}
	if len(tag) > math.MaxInt32 {
		return false, c.coded("RangeError", "ERR_OUT_OF_RANGE", "buffer is too big")
	}
	n := uint32(len(tag))
	gcm := c.isMode("gcm")
	valid := c.authTagLen == n
	if gcm {
		valid = (c.authTagLen == noAuthTagLength || c.authTagLen == n) && validGCMTagLength(n)
	}
	if !valid {
		return false, c.invalidAuthTag(invalidTagLength(n))
	}
	if gcm && c.authTagLen == noAuthTagLength && n != 16 && builtin.EmitProcessEnvWarning(c.b.r) {
		if err := builtin.ProcessEmitWarning(c.b.r, "Using AES-GCM authentication tags of less than 128 bits without "+
			"specifying the authTagLength option when initializing decryption is deprecated.",
			"DeprecationWarning", "DEP0182"); err != nil {
			return false, err
		}
	}
	c.authTagLen = n
	c.authTagState = authTagKnown
	clear(c.authTag[:])
	copy(c.authTag[:], tag)
	return true, nil
}
