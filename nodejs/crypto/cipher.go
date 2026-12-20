package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"sort"
	"strings"

	"golang.org/x/crypto/chacha20"
	"golang.org/x/crypto/chacha20poly1305"
)

// The ciphers createCipheriv / createDecipheriv offer: AES in CBC, ECB, CTR, CFB, OFB and GCM, and
// ChaCha20-Poly1305, by OpenSSL's names. They stream as OpenSSL's do: update returns what it can,
// final the rest (a CBC/ECB block with its padding), and an AEAD's tag is made or checked at final.

type cipherMode int

const (
	modeCBC cipherMode = iota
	modeECB
	modeCTR
	modeCFB
	modeOFB
	modeGCM
	modeChaCha
)

type cipherSpec struct {
	mode   cipherMode
	keyLen int
	ivLen  int    // the IV length; for an AEAD, the default one
	name   string // OpenSSL's canonical name (getCipherInfo)
	nid    int    // OpenSSL's NID
}

var cipherSpecs = map[string]cipherSpec{}

func init() {
	// OpenSSL's NIDs: ECB, CBC, OFB, CFB (from 418 by 4 per key size), CTR (904..906), GCM (895..901 by 3).
	for i, bits := range []int{128, 192, 256} {
		b := itoa(bits)
		n := "aes-" + b + "-"
		k := bits / 8
		cipherSpecs[n+"ecb"] = cipherSpec{modeECB, k, 0, n + "ecb", 418 + 4*i}
		cipherSpecs[n+"cbc"] = cipherSpec{modeCBC, k, 16, n + "cbc", 419 + 4*i}
		cipherSpecs[n+"ofb"] = cipherSpec{modeOFB, k, 16, n + "ofb", 420 + 4*i}
		cipherSpecs[n+"cfb"] = cipherSpec{modeCFB, k, 16, n + "cfb", 421 + 4*i}
		cipherSpecs[n+"ctr"] = cipherSpec{modeCTR, k, 16, n + "ctr", 904 + i}
		gcm := cipherSpec{modeGCM, k, 12, "id-aes" + b + "-gcm", 895 + 3*i}
		cipherSpecs[n+"gcm"] = gcm
		cipherSpecs["id-aes"+b+"-gcm"] = gcm
		cipherSpecs["aes"+b] = cipherSpecs[n+"cbc"] // OpenSSL's alias of aes-N-cbc
	}
	cipherSpecs["chacha20-poly1305"] = cipherSpec{modeChaCha, 32, 12, "chacha20-poly1305", 1018}
}

func itoa(i int) string {
	var b [20]byte
	n := len(b)
	for {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
		if i == 0 {
			break
		}
	}
	return string(b[n:])
}

// cipherNames is the binding's getCiphers: OpenSSL's names of the ciphers, sorted; it spells the
// GCM ones' object names id-aesN-GCM.
func cipherNames() []string {
	names := make([]string, 0, len(cipherSpecs))
	for n := range cipherSpecs {
		if strings.HasPrefix(n, "id-aes") && strings.HasSuffix(n, "-gcm") {
			n = strings.TrimSuffix(n, "gcm") + "GCM"
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Why a cipher could not be set up, as node's messages tell it (crypto.js maps these).
const (
	errUnknownCipher = "unknown"
	errKeyLen        = "keylen"
	errIV            = "iv"
	errAuthTagLen    = "authtag"
)

// A cipherState is one Cipheriv or Decipheriv.
type cipherState struct {
	spec    cipherSpec
	decrypt bool
	block   cipher.Block
	mode    cipher.BlockMode // CBC / ECB
	stream  cipher.Stream    // CTR / CFB / OFB, and an AEAD's keystream
	padding bool
	pending []byte // CBC / ECB: the bytes not yet a whole block (decrypting: at least the last block)
	done    bool

	// An AEAD: the whole plaintext is kept (it is what the tag is computed or checked over).
	aead      cipher.AEAD
	iv        []byte
	aad       []byte
	plaintext []byte
	tagLen    int
	tag       []byte // the tag: getAuthTag's (encrypting), setAuthTag's (decrypting)
	started   bool
}

func newCipherState(name string, key, iv []byte, hasIV, decrypt bool, authTagLen int) (*cipherState, string) {
	spec, ok := cipherSpecs[strings.ToLower(name)]
	if !ok {
		return nil, errUnknownCipher
	}
	if len(key) != spec.keyLen {
		return nil, errKeyLen
	}
	s := &cipherState{spec: spec, decrypt: decrypt, padding: true}
	switch spec.mode {
	case modeGCM, modeChaCha:
		if !hasIV || len(iv) == 0 || spec.mode == modeChaCha && len(iv) != 12 {
			return nil, errIV
		}
		s.tagLen = 16
		if authTagLen >= 0 {
			if !validTagLen(spec.mode, authTagLen) {
				return nil, errAuthTagLen
			}
			s.tagLen = authTagLen
		}
		s.iv = append([]byte(nil), iv...)
		if spec.mode == modeChaCha {
			a, err := chacha20poly1305.New(key)
			if err != nil {
				return nil, errKeyLen
			}
			ks, err := chacha20.NewUnauthenticatedCipher(key, iv)
			if err != nil {
				return nil, errIV
			}
			ks.SetCounter(1) // block 0 keys Poly1305; the payload's keystream starts at block 1
			s.aead, s.stream = a, ks
			return s, ""
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, errKeyLen
		}
		a, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, errIV
		}
		s.block, s.aead = block, a
		s.stream = newGCMStream(block, a, s.iv)
		return s, ""
	}
	if authTagLen >= 0 {
		return nil, errAuthTagLen
	}
	if spec.ivLen == 0 {
		if hasIV && len(iv) != 0 {
			return nil, errIV
		}
	} else if len(iv) != spec.ivLen {
		return nil, errIV
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errKeyLen
	}
	s.block = block
	switch spec.mode {
	case modeCBC:
		if decrypt {
			s.mode = cipher.NewCBCDecrypter(block, iv)
		} else {
			s.mode = cipher.NewCBCEncrypter(block, iv)
		}
	case modeECB:
		s.mode = ecb{block, decrypt}
	case modeCTR:
		s.stream = cipher.NewCTR(block, iv)
	case modeCFB:
		if decrypt {
			s.stream = cipher.NewCFBDecrypter(block, iv)
		} else {
			s.stream = cipher.NewCFBEncrypter(block, iv)
		}
	case modeOFB:
		s.stream = cipher.NewOFB(block, iv)
	}
	return s, ""
}

// validTagLen: GCM takes 4, 8 and 12 to 16 bytes; ChaCha20-Poly1305 1 to 16.
func validTagLen(m cipherMode, n int) bool {
	if m == modeChaCha {
		return n >= 1 && n <= 16
	}
	return n == 4 || n == 8 || n >= 12 && n <= 16
}

func (s *cipherState) isAEAD() bool { return s.aead != nil }

// update returns what OpenSSL's EVP_CipherUpdate returns for in.
func (s *cipherState) update(in []byte) []byte {
	s.started = true
	if s.isAEAD() {
		out := make([]byte, len(in))
		s.stream.XORKeyStream(out, in)
		if s.decrypt {
			s.plaintext = append(s.plaintext, out...)
		} else {
			s.plaintext = append(s.plaintext, in...)
		}
		return out
	}
	if s.stream != nil {
		out := make([]byte, len(in))
		s.stream.XORKeyStream(out, in)
		return out
	}
	bs := s.block.BlockSize()
	s.pending = append(s.pending, in...)
	n := len(s.pending) / bs * bs
	if s.decrypt && s.padding && n == len(s.pending) && n > 0 {
		n -= bs // the last block may be the padding: final decides
	}
	out := make([]byte, n)
	s.mode.CryptBlocks(out, s.pending[:n])
	s.pending = append(s.pending[:0], s.pending[n:]...)
	return out
}

// Why final failed, as OpenSSL reports it.
const (
	errBadDecrypt      = "bad decrypt"
	errWrongFinalBlock = "wrong final block length"
	errAuth            = "auth"
	errState           = "state"
)

func (s *cipherState) final() ([]byte, string) {
	if s.done {
		return nil, errState
	}
	s.done = true
	if s.isAEAD() {
		return s.finalAEAD()
	}
	if s.stream != nil {
		return nil, ""
	}
	bs := s.block.BlockSize()
	if !s.decrypt {
		if s.padding {
			pad := bs - len(s.pending)%bs
			for i := 0; i < pad; i++ {
				s.pending = append(s.pending, byte(pad))
			}
		} else if len(s.pending)%bs != 0 {
			return nil, errWrongFinalBlock
		}
		out := make([]byte, len(s.pending))
		s.mode.CryptBlocks(out, s.pending)
		return out, ""
	}
	if len(s.pending)%bs != 0 || s.padding && len(s.pending) == 0 {
		return nil, errWrongFinalBlock
	}
	out := make([]byte, len(s.pending))
	s.mode.CryptBlocks(out, s.pending)
	if !s.padding {
		return out, ""
	}
	pad := int(out[len(out)-1])
	if pad == 0 || pad > bs {
		return nil, errBadDecrypt
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return nil, errBadDecrypt
		}
	}
	return out[:len(out)-pad], ""
}

// finalAEAD makes the tag (encrypting) or checks it (decrypting). The tag is the standard
// library's: sealing the plaintext gives the ciphertext the stream produced and, after it, the full
// tag, whose first tagLen bytes are the truncated one. Decrypting, the plaintext is what the stream
// recovered, so sealing it again gives the tag the ciphertext should have come with.
func (s *cipherState) finalAEAD() ([]byte, string) {
	sealed := s.aead.Seal(nil, s.iv, s.plaintext, s.aad)
	full := sealed[len(s.plaintext):]
	if !s.decrypt {
		s.tag = full[:s.tagLen]
		return nil, ""
	}
	if len(s.tag) == 0 || subtle.ConstantTimeCompare(full[:len(s.tag)], s.tag) != 1 {
		return nil, errAuth
	}
	return nil, ""
}

func (s *cipherState) setAutoPadding(on bool) bool {
	if s.done || s.stream != nil || s.isAEAD() {
		return !s.done
	}
	s.padding = on
	return true
}

func (s *cipherState) setAAD(aad []byte) bool {
	if !s.isAEAD() || s.done || s.started {
		return false
	}
	s.aad = append(s.aad, aad...)
	return true
}

func (s *cipherState) getAuthTag() []byte {
	if !s.isAEAD() || s.decrypt || !s.done {
		return nil
	}
	return s.tag
}

func (s *cipherState) setAuthTag(tag []byte) (ok bool, badLen bool) {
	if !s.isAEAD() || !s.decrypt || s.done || len(s.tag) != 0 {
		return false, false
	}
	if !validTagLen(s.spec.mode, len(tag)) {
		return false, true
	}
	s.tagLen = len(tag)
	s.tag = append([]byte(nil), tag...)
	return true, false
}

// ecb is AES in ECB mode: each block on its own.
type ecb struct {
	b       cipher.Block
	decrypt bool
}

func (e ecb) BlockSize() int { return e.b.BlockSize() }

func (e ecb) CryptBlocks(dst, src []byte) {
	bs := e.b.BlockSize()
	for i := 0; i < len(src); i += bs {
		if e.decrypt {
			e.b.Decrypt(dst[i:i+bs], src[i:i+bs])
		} else {
			e.b.Encrypt(dst[i:i+bs], src[i:i+bs])
		}
	}
}

// gcmStream is GCM's keystream: AES in counter mode from inc32(J0), the counter's low 32 bits
// wrapping as GCM's do. For a 96-bit IV, J0 is IV || 1; for any other, J0 is a GHASH of the IV, which
// is recovered from the standard library's GCM itself: sealing one zero block gives
// E(K, inc32(J0)), and decrypting that block gives the counter.
type gcmStream struct {
	block   cipher.Block
	counter [16]byte
	buf     [16]byte
	used    int
}

func newGCMStream(block cipher.Block, a cipher.AEAD, iv []byte) *gcmStream {
	g := &gcmStream{block: block, used: 16}
	if len(iv) == 12 {
		copy(g.counter[:], iv)
		binary.BigEndian.PutUint32(g.counter[12:], 2)
		return g
	}
	first := a.Seal(nil, iv, make([]byte, 16), nil)[:16]
	block.Decrypt(g.counter[:], first)
	return g
}

func (g *gcmStream) XORKeyStream(dst, src []byte) {
	for i := range src {
		if g.used == 16 {
			g.block.Encrypt(g.buf[:], g.counter[:])
			binary.BigEndian.PutUint32(g.counter[12:], binary.BigEndian.Uint32(g.counter[12:])+1)
			g.used = 0
		}
		dst[i] = src[i] ^ g.buf[g.used]
		g.used++
	}
}
