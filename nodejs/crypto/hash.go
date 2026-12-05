package crypto

import (
	"crypto"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"hash"
	"strings"

	"golang.org/x/crypto/scrypt"
)

// A digest is one of the message digests OpenSSL offers node.
type digest struct {
	name string // node's (OpenSSL's) short name
	new  func() hash.Hash
	std  crypto.Hash // for signatures and RSA padding
	xof  func() *sha3.SHAKE
	size int // the output length (a SHAKE's default)
}

// digests maps every name a digest answers to, lowercased (OpenSSL's lookup ignores case).
var digests = map[string]*digest{}

// hashNames is getHashes(): the names node lists for the digests this package has, as it spells
// them.
var hashNames []string

func addDigest(d *digest, listed []string, aliases ...string) {
	if d.new != nil {
		d.size = d.new().Size()
	}
	digests[d.name] = d
	for _, a := range append(listed, aliases...) {
		digests[strings.ToLower(a)] = d
	}
	hashNames = append(hashNames, listed...)
}

func sha3New(f func() *sha3.SHA3) func() hash.Hash { return func() hash.Hash { return f() } }

func init() {
	addDigest(&digest{name: "md5", new: md5.New, std: crypto.MD5},
		[]string{"RSA-MD5", "md5", "md5WithRSAEncryption", "ssl3-md5"})
	addDigest(&digest{name: "sha1", new: sha1.New, std: crypto.SHA1},
		[]string{"RSA-SHA1", "RSA-SHA1-2", "sha1", "sha1WithRSAEncryption", "ssl3-sha1"}, "sha-1")
	addDigest(&digest{name: "sha224", new: sha256.New224, std: crypto.SHA224},
		[]string{"RSA-SHA224", "sha224", "sha224WithRSAEncryption"}, "sha-224", "sha2-224")
	addDigest(&digest{name: "sha256", new: sha256.New, std: crypto.SHA256},
		[]string{"RSA-SHA256", "sha256", "sha256WithRSAEncryption"}, "sha-256", "sha2-256")
	addDigest(&digest{name: "sha384", new: sha512.New384, std: crypto.SHA384},
		[]string{"RSA-SHA384", "sha384", "sha384WithRSAEncryption"}, "sha-384", "sha2-384")
	addDigest(&digest{name: "sha512", new: sha512.New, std: crypto.SHA512},
		[]string{"RSA-SHA512", "sha512", "sha512WithRSAEncryption"}, "sha-512", "sha2-512")
	addDigest(&digest{name: "sha512-224", new: sha512.New512_224, std: crypto.SHA512_224},
		[]string{"RSA-SHA512/224", "sha512-224", "sha512-224WithRSAEncryption"}, "sha-512/224", "sha2-512/224")
	addDigest(&digest{name: "sha512-256", new: sha512.New512_256, std: crypto.SHA512_256},
		[]string{"RSA-SHA512/256", "sha512-256", "sha512-256WithRSAEncryption"}, "sha-512/256", "sha2-512/256")
	addDigest(&digest{name: "sha3-224", new: sha3New(sha3.New224), std: crypto.SHA3_224},
		[]string{"RSA-SHA3-224", "id-rsassa-pkcs1-v1_5-with-sha3-224", "sha3-224"})
	addDigest(&digest{name: "sha3-256", new: sha3New(sha3.New256), std: crypto.SHA3_256},
		[]string{"RSA-SHA3-256", "id-rsassa-pkcs1-v1_5-with-sha3-256", "sha3-256"})
	addDigest(&digest{name: "sha3-384", new: sha3New(sha3.New384), std: crypto.SHA3_384},
		[]string{"RSA-SHA3-384", "id-rsassa-pkcs1-v1_5-with-sha3-384", "sha3-384"})
	addDigest(&digest{name: "sha3-512", new: sha3New(sha3.New512), std: crypto.SHA3_512},
		[]string{"RSA-SHA3-512", "id-rsassa-pkcs1-v1_5-with-sha3-512", "sha3-512"})
	addDigest(&digest{name: "shake128", xof: sha3.NewSHAKE128, size: 16}, []string{"shake128"})
	addDigest(&digest{name: "shake256", xof: sha3.NewSHAKE256, size: 32}, []string{"shake256"})
}

// lookupDigest finds a digest by any of its names, case-insensitively.
func lookupDigest(name string) *digest {
	return digests[strings.ToLower(name)]
}

// A hashState is a Hash or an Hmac in progress: a hash.Hash, or a SHAKE and its output length.
type hashState struct {
	h      hash.Hash
	xof    *sha3.SHAKE
	xofLen int
	d      *digest
	mac    bool   // an HMAC's
	done   bool   // an HMAC's context is gone: its digest was taken
	out    []byte // a hash's digest, once taken
}

func newHashState(d *digest, xofLen int) *hashState {
	if d.xof != nil {
		if xofLen < 0 {
			xofLen = d.size
		}
		return &hashState{xof: d.xof(), xofLen: xofLen, d: d}
	}
	return &hashState{h: d.new(), d: d}
}

func (s *hashState) write(p []byte) {
	if s.xof != nil {
		s.xof.Write(p)
		return
	}
	s.h.Write(p)
}

// digest is the handle's digest, as node's Hash and Hmac give it: a hash's is taken once and kept,
// so an XOF's output is read once; an HMAC's context goes with its first, after which node returns
// EVP_MAX_MD_SIZE bytes it never wrote (zeros here).
func (s *hashState) digest() []byte {
	if s.mac {
		if s.done {
			return make([]byte, 64)
		}
		s.done = true
		return s.sum()
	}
	if s.out == nil {
		s.out = s.sum()
	}
	return s.out
}

func (s *hashState) sum() []byte {
	if s.xof != nil {
		out := make([]byte, s.xofLen)
		s.xof.Read(out)
		return out
	}
	return s.h.Sum(nil)
}

// clone is Hash.copy(): an independent state holding what was written so far. A SHAKE copy's
// output length is xofLen, or when that is negative the default one (not the original's), as
// OpenSSL copies it.
func (s *hashState) clone(xofLen int) (*hashState, error) {
	if s.xof != nil {
		b, err := s.xof.MarshalBinary()
		if err != nil {
			return nil, err
		}
		c := &hashState{xof: new(sha3.SHAKE), xofLen: s.d.size, d: s.d}
		if xofLen >= 0 {
			c.xofLen = xofLen
		}
		return c, c.xof.UnmarshalBinary(b)
	}
	h, err := s.h.(hash.Cloner).Clone()
	if err != nil {
		return nil, err
	}
	return &hashState{h: h.(hash.Hash), d: s.d}, nil
}

func newHMAC(d *digest, key []byte) *hashState {
	return &hashState{h: hmac.New(d.new, key), mac: true}
}

func pbkdf2Key(d *digest, password, salt []byte, iter, keylen int) ([]byte, error) {
	return pbkdf2.Key(d.new, string(password), salt, iter, keylen)
}

func hkdfKey(d *digest, ikm, salt, info []byte, length int) ([]byte, error) {
	return hkdf.Key(d.new, ikm, salt, string(info), length)
}

func scryptKey(password, salt []byte, n, r, p, keylen int) ([]byte, error) {
	return scrypt.Key(password, salt, n, r, p, keylen)
}
