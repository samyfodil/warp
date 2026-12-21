package crypto_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/crypto"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"

	_ "github.com/samyfodil/warp/nodejs/fs"  // the cases read their key fixtures
	_ "github.com/samyfodil/warp/nodejs/tls" // X509Certificate's toLegacyObject takes _tls_common's
)

// Each case compares what it prints, on both tiers, with what node v23.11.1 printed for it
// (nodetest/gen.js). Randomized operations are checked by their properties, and by verifying or
// decrypting what node produced (testdata/keys/vectors.json).

func check(t *testing.T, file string) {
	nodetest.Check(t, file, crypto.Enable)
}

func TestHash(t *testing.T)       { check(t, "testdata/hash.js") }
func TestDigests(t *testing.T)    { check(t, "testdata/digests.js") }
func TestKDF(t *testing.T)        { check(t, "testdata/kdf.js") }
func TestRandom(t *testing.T)     { check(t, "testdata/random.js") }
func TestCipher(t *testing.T)     { check(t, "testdata/cipher.js") }
func TestKeys(t *testing.T)       { check(t, "testdata/keys.js") }
func TestSign(t *testing.T)       { check(t, "testdata/sign.js") }
func TestWebCrypto(t *testing.T)  { check(t, "testdata/webcrypto.js") }
func TestSubtle(t *testing.T)     { check(t, "testdata/subtle.js") }
func TestDH(t *testing.T)         { check(t, "testdata/dh.js") }
func TestErrorQueue(t *testing.T) { check(t, "testdata/errqueue.js") }

func TestKeyParse(t *testing.T) { check(t, "testdata/keyparse.js") }

// The legacy provider's digests, under --openssl-legacy-provider as node was for legacy.node.txt.
//
// Ablate: drop the option, and every legacy digest is unsupported.
func TestLegacyDigests(t *testing.T) {
	o, err := builtin.NewOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := o.Parse([]string{"--openssl-legacy-provider"}, false); len(errs) > 0 {
		t.Fatal(errs)
	}
	nodetest.Check(t, "testdata/legacy.js", crypto.Enable, builtin.WithOptions(o))
}

// Hash, Hmac and the ciphers are LazyTransforms, Sign and Verify Writables, as node's lib makes them.
//
// Ablate: leave Hash's prototype on Object.prototype, and it has no write.
func TestStreams(t *testing.T) { check(t, "testdata/streams.js") }

// An X509Certificate, the KeyObjects and a CryptoKey cloned and posted: copies over the same
// certificate or key.
func TestClone(t *testing.T) { check(t, "testdata/clone.js") }

// node's internal/crypto/{hashnames,keys,util,x509}, which node's lib takes from the crypto module
// and which the case reads as cryptoInternals: their exports, and what they return and throw.
func TestInternals(t *testing.T) {
	nodetest.Check(t, "testdata/internals.js", func(r *js.Runtime) error {
		if err := crypto.Enable(r); err != nil {
			return err
		}
		g, err := r.GlobalObject()
		if err != nil {
			return err
		}
		return g.SetLazyDataProperty("cryptoInternals", func() (js.Value, error) {
			mods, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			for _, n := range []string{"hashnames", "keys", "util", "x509"} {
				m, err := builtin.Require(r, "internal/crypto/"+n)
				if err != nil {
					return js.Value{}, err
				}
				if err := mods.Set(n, m); err != nil {
					return js.Value{}, err
				}
			}
			return mods, nil
		}, false)
	})
}
