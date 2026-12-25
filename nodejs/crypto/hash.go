package crypto

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"hash"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/scrypt"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/md"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// A digest is one of the message digests OpenSSL offers node.
type digest struct {
	name string // node's (OpenSSL's) short name
	new  func() hash.Hash
	xof  func() *sha3.SHAKE
	size int // the output length (a SHAKE's default)
	// ossl are the names OpenSSL's provider gives it, its object's short name (EVP_MD_get0_name)
	// first; a fetch takes any of them.
	ossl []string
	// rsa is what PKCS#1 v1.5 puts before the digest in an RSA signature, as OpenSSL encodes it:
	// a DigestInfo's start for most, an OCTET STRING's for MDC-2, nothing for MD5-SHA1. It is nil
	// for a digest OpenSSL's RSA signatures do not take.
	rsa    []byte
	legacy bool     // the legacy provider's
	listed []string // the names getHashes() lists for it
}

// digests maps every name a digest answers to, lowercased (OpenSSL's lookup ignores case), and
// allDigests has them in node's order.
var (
	digests    = map[string]*digest{}
	allDigests []*digest
)

func addDigest(d *digest, listed []string, aliases ...string) {
	if d.new != nil {
		d.size = d.new().Size()
	}
	d.listed = listed
	digests[d.name] = d
	for _, a := range slices.Concat(listed, aliases, d.ossl) {
		digests[strings.ToLower(a)] = d
	}
	allDigests = append(allDigests, d)
}

// rsaSigned is d with the DigestInfo OpenSSL's RSA signature encodes it in, for the OID among its
// provider names.
func rsaSigned(d *digest) *digest {
	for _, n := range d.ossl {
		if n[0] < '0' || n[0] > '9' {
			continue
		}
		var oid asn1.ObjectIdentifier
		for p := range strings.SplitSeq(n, ".") {
			v, err := strconv.Atoi(p)
			if err != nil {
				panic(err)
			}
			oid = append(oid, v)
		}
		size := d.new().Size()
		der, err := asn1.Marshal(struct {
			Algorithm pkix.AlgorithmIdentifier
			Digest    []byte
		}{pkix.AlgorithmIdentifier{Algorithm: oid, Parameters: asn1.NullRawValue}, make([]byte, size)})
		if err != nil {
			panic(err)
		}
		d.rsa = der[:len(der)-size]
	}
	return d
}

// hashNames is getHashes(): the names node lists for the digests it has, with the legacy
// provider's when it is loaded.
func hashNames(legacy bool) []string {
	var names []string
	for _, d := range allDigests {
		if !d.legacy || legacy {
			names = append(names, d.listed...)
		}
	}
	return names
}

// legacyProvider is whether node loaded OpenSSL's legacy provider (--openssl-legacy-provider).
func legacyProvider(r *js.Runtime) bool { return builtin.OptionBool(r, "--openssl-legacy-provider") }

// defaultProperties are the OpenSSL default properties of r's process, which setFips sets.
func defaultProperties(r *js.Runtime) *ossl.Properties {
	return builtin.ProcessData(r, ossl.PropertiesKey{}, ossl.NewProperties).(*ossl.Properties)
}

// providers are what node's OpenSSL answers a fetch from.
func providers(r *js.Runtime) ossl.Providers {
	return ossl.Providers{Legacy: legacyProvider(r), Props: defaultProperties(r)}
}

// errFetch is EVP_MD_fetch's (and EVP_CIPHER_fetch's) error for an algorithm OpenSSL knows that no
// provider answers.
var errFetch = errors.New("error:0308010C:digital envelope routines::unsupported")

// What OpenSSL raises for a digest no provider answers: EVP_MD_fetch's error, and EVP_DigestInit_ex's
// for the implicit digest node falls back to, whose own fetch fails first.
var (
	mdFetchFailed    = ossl.Raised{Lib: ossl.LibEVP, Reason: "unsupported"}
	digestInitFailed = []ossl.Raised{mdFetchFailed, {Lib: ossl.LibEVP, Reason: "initialization error"}}
)

// poolDRBGFailed is what RAND raises on a thread of the pool under fips=yes: the thread's DRBG,
// made the first time it asks, is fetched under the default properties, which no provider
// answers. A thread whose DRBG an earlier job made would not fail; which thread runs a job is the
// pool's choice, so this is a job on a thread none ran on.
var poolDRBGFailed = jobFailed{mdFetchFailed.String(), ossl.Raised{Lib: ossl.LibRAND, Reason: "unable to fetch drbg"}.String()}

// throwDigestInit throws ThrowCryptoError(ERR_get_error()) after EVP_DigestInit_ex failed for an
// implicit digest, fetched (the digest node's GetDigestImplementation caches) or not.
func (b *binding) throwDigestInit(fetched bool) error {
	if fetched {
		b.q.leave(mdFetchFailed)
	}
	b.q.leave(digestInitFailed...)
	return nerrors.Throw(cryptoError(b.r, b.q.take(), false))
}

// fetchDigest is EVP_get_digestbyname and then EVP_MD_fetch: nil and no error for a name OpenSSL
// does not know, errFetch for a digest the providers do not answer.
func fetchDigest(r *js.Runtime, name string) (*digest, error) {
	d := lookupDigest(name)
	if d != nil && !providers(r).Fetch(d.legacy) {
		return nil, errFetch
	}
	return d, nil
}

// kdfDigest is the digest a key derivation names, as EVP_get_digestbyname finds it, and whether its
// HMAC can be computed: not for an XOF, nor for a digest whose provider is not loaded.
func kdfDigest(r *js.Runtime, name string) (*digest, bool) {
	d := lookupDigest(name)
	if d == nil {
		return nil, false
	}
	_, err := fetchDigest(r, name)
	return d, err == nil && d.xof == nil
}

func sha3New(f func() *sha3.SHA3) func() hash.Hash { return func() hash.Hash { return f() } }

// sha2Names are a SHA-2 digest's provider names (bits "256", "512/224"), its short name first.
func sha2Names(short, bits, oid string) []string {
	return []string{short, "SHA2-" + bits, "SHA-" + bits, "2.16.840.1.101.3.4.2." + oid}
}

// xofHash is a SHAKE where a fixed-size digest is taken (ECDSA, OAEP), its default output length,
// as OpenSSL's EVP_MD for it gives.
type xofHash struct {
	*sha3.SHAKE
	new  func() *sha3.SHAKE
	size int
}

func (h *xofHash) Size() int { return h.size }

func (h *xofHash) Sum(in []byte) []byte {
	b, err := h.SHAKE.MarshalBinary()
	if err != nil {
		panic(err)
	}
	c := h.new()
	if err := c.UnmarshalBinary(b); err != nil {
		panic(err)
	}
	out := make([]byte, h.size)
	c.Read(out)
	return append(in, out...)
}

func xofDigest(name string, f func() *sha3.SHAKE, size int, ossl ...string) *digest {
	return &digest{name: name, xof: f, new: func() hash.Hash { return &xofHash{f(), f, size} }, ossl: ossl}
}

func init() {
	// OpenSSL 3's MD4 DigestInfo names 1.2.840.113549.2.3, not MD4's .2.4.
	addDigest(&digest{name: "md4", new: md.NewMD4, legacy: true, ossl: []string{"MD4", "1.2.840.113549.2.4"},
		rsa: []byte{0x30, 0x20, 0x30, 0x0c, 0x06, 0x08, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x02, 0x03, 0x05, 0x00, 0x04, 0x10}},
		[]string{"RSA-MD4", "md4", "md4WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "md5", new: md5.New, ossl: []string{"MD5", "SSL3-MD5", "1.2.840.113549.2.5"}}),
		[]string{"RSA-MD5", "md5", "md5WithRSAEncryption", "ssl3-md5"})
	addDigest(&digest{name: "md5-sha1", new: md.NewMD5SHA1, ossl: []string{"MD5-SHA1"}, rsa: []byte{}},
		[]string{"md5-sha1"})
	addDigest(&digest{name: "mdc2", new: md.NewMDC2, legacy: true, ossl: []string{"MDC2", "2.5.8.3.101"}, rsa: []byte{0x04, 0x10}},
		[]string{"RSA-MDC2", "mdc2", "mdc2WithRSA"})
	addDigest(rsaSigned(&digest{name: "ripemd160", new: md.NewRIPEMD160,
		ossl: []string{"RIPEMD-160", "RIPEMD160", "RIPEMD", "RMD160", "1.3.36.3.2.1"}}),
		[]string{"RSA-RIPEMD160", "ripemd", "ripemd160", "ripemd160WithRSA", "rmd160"})
	addDigest(rsaSigned(&digest{name: "sha1", new: sha1.New, ossl: []string{"SHA1", "SHA-1", "SSL3-SHA1", "1.3.14.3.2.26"}}),
		[]string{"RSA-SHA1", "RSA-SHA1-2", "sha1", "sha1WithRSAEncryption", "ssl3-sha1"})
	addDigest(rsaSigned(&digest{name: "sha224", new: sha256.New224, ossl: sha2Names("SHA224", "224", "4")}),
		[]string{"RSA-SHA224", "sha224", "sha224WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "sha256", new: sha256.New, ossl: sha2Names("SHA256", "256", "1")}),
		[]string{"RSA-SHA256", "sha256", "sha256WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "sha384", new: sha512.New384, ossl: sha2Names("SHA384", "384", "2")}),
		[]string{"RSA-SHA384", "sha384", "sha384WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "sha512", new: sha512.New, ossl: sha2Names("SHA512", "512", "3")}),
		[]string{"RSA-SHA512", "sha512", "sha512WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "sha512-224", new: sha512.New512_224, ossl: sha2Names("SHA512-224", "512/224", "5")}),
		[]string{"RSA-SHA512/224", "sha512-224", "sha512-224WithRSAEncryption"})
	addDigest(rsaSigned(&digest{name: "sha512-256", new: sha512.New512_256, ossl: sha2Names("SHA512-256", "512/256", "6")}),
		[]string{"RSA-SHA512/256", "sha512-256", "sha512-256WithRSAEncryption"})
	for i, bits := range []string{"224", "256", "384", "512"} {
		news := []func() *sha3.SHA3{sha3.New224, sha3.New256, sha3.New384, sha3.New512}[i]
		addDigest(rsaSigned(&digest{name: "sha3-" + bits, new: sha3New(news),
			ossl: []string{"SHA3-" + bits, "2.16.840.1.101.3.4.2." + strconv.Itoa(7+i)}}),
			[]string{"RSA-SHA3-" + bits, "id-rsassa-pkcs1-v1_5-with-sha3-" + bits, "sha3-" + bits})
	}
	addDigest(xofDigest("shake128", sha3.NewSHAKE128, 16, "SHAKE128", "SHAKE-128", "2.16.840.1.101.3.4.2.11"), []string{"shake128"})
	addDigest(xofDigest("shake256", sha3.NewSHAKE256, 32, "SHAKE256", "SHAKE-256", "2.16.840.1.101.3.4.2.12"), []string{"shake256"})
	addDigest(&digest{name: "blake2b512", new: md.NewBLAKE2b512, ossl: []string{"BLAKE2B-512", "BLAKE2b512", "1.3.6.1.4.1.1722.12.2.1.16"}},
		[]string{"blake2b512"})
	addDigest(&digest{name: "blake2s256", new: md.NewBLAKE2s256, ossl: []string{"BLAKE2S-256", "BLAKE2s256", "1.3.6.1.4.1.1722.12.2.2.8"}},
		[]string{"blake2s256"})
	addDigest(&digest{name: "sm3", new: md.NewSM3, ossl: []string{"SM3", "1.2.156.10197.1.401"}},
		[]string{"RSA-SM3", "sm3", "sm3WithRSAEncryption"})
	addDigest(&digest{name: "whirlpool", new: md.NewWhirlpool, legacy: true, ossl: []string{"WHIRLPOOL", "1.0.10118.3.0.55"}},
		[]string{"whirlpool"})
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
		// A zero SHAKE unmarshals only SHAKE256's state.
		c := &hashState{xof: s.d.xof(), xofLen: s.d.size, d: s.d}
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
