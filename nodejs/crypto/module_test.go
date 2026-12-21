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

// EC keys on all of OpenSSL's curves, explicit parameters and SM2.
func TestEC(t *testing.T) { check(t, "testdata/ec.js") }

// Every cipher of the default provider, and the legacy provider's known but not fetched.
func TestCiphers(t *testing.T) { check(t, "testdata/ciphers.js") }

// checkWith runs file under the options args, as node was for its .node.txt.
func checkWith(t *testing.T, file string, args ...string) {
	o, err := builtin.NewOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := o.Parse(args, false); len(errs) > 0 {
		t.Fatal(errs)
	}
	nodetest.Check(t, file, crypto.Enable, builtin.WithOptions(o))
}

func checkLegacy(t *testing.T, file string) { checkWith(t, file, "--openssl-legacy-provider") }

// The legacy provider's digests.
//
// Ablate: drop the option, and every legacy digest is unsupported.
func TestLegacyDigests(t *testing.T) { checkLegacy(t, "testdata/legacy.js") }

// The legacy provider's ciphers.
//
// Ablate: drop the option, and every legacy cipher fails to initialize.
func TestLegacyCiphers(t *testing.T) { checkLegacy(t, "testdata/ciphers_legacy.js") }

// Encrypted private keys decrypt through OpenSSL's PBE and PEM layers, over its cipher layer: every
// cipher PBES2 and DEK-Info name, PBES1 and PKCS#12's PBEs, and the algorithm identifiers and
// headers they refuse, with their errors.
//
// Ablate: give GCM's parameters to get_asn1_iv, and they are wrong data rather than a cipher
// parameter error.
func TestPBE(t *testing.T) { check(t, "testdata/pbe.js") }

// Under --openssl-legacy-provider, the legacy ciphers and PBES1's PBKDF1 decrypt keys too.
//
// Ablate: refuse PBKDF1 whatever the providers, and PBES1 keys do not decrypt.
func TestPBELegacy(t *testing.T) { checkLegacy(t, "testdata/pbe_legacy.js") }

// Private keys export encrypted as OpenSSL writes them: PKCS#8 under PBES2 with each cipher, and
// PKCS#1 and SEC1 PEM under DEK-Info, generateKeyPair's included, with the errors of the ciphers
// they refuse.
//
// Ablate: give AES-128-CFB8 its own type rather than CFB128's, and its PKCS#8 has no object
// identifier.
func TestExportEncrypted(t *testing.T) { check(t, "testdata/export_enc.js") }

// Under --openssl-legacy-provider, the legacy ciphers export keys too.
//
// Ablate: leave out RC2's key length, and RC2's PBKDF2 parameters lack it.
func TestExportEncryptedLegacy(t *testing.T) { checkLegacy(t, "testdata/export_enc_legacy.js") }

// Hash, Hmac and the ciphers are LazyTransforms, Sign and Verify Writables, as node's lib makes them.
//
// Ablate: leave Hash's prototype on Object.prototype, and it has no write.
func TestStreams(t *testing.T) { check(t, "testdata/streams.js") }

// DSA, DH and RSA-PSS KeyObjects: details, exports, equality, signatures and DH agreement, over
// fixed keys and keys with odd parameters.
//
// Ablate: make an RSA-PSS key's MGF1 digest the signature's, and node's signature by a key of
// sha512 with MGF1 over sha256 verifies no more.
func TestKeyTypes(t *testing.T) { check(t, "testdata/keytypes.js") }

// generateKeyPair's RSA keys of any exponent, and its RSA-PSS, DSA and DH keys, as OpenSSL 3.0
// generates them: their sizes, how d, g and y derive, their restrictions and every refusal.
//
// Ablate: leave MGF1's digest the default when the job names only the key's (node sets it to the
// key's), and the RSA-PSS keys of sha256 or sha512 show sha1 for MGF1, in their details and their
// AlgorithmIdentifier.
func TestKeyGen(t *testing.T) { check(t, "testdata/keygen.js") }

// Certificates over every key type and signature algorithm: the key each holds, the keys that
// verify it and match it, its legacy object's key fields, and Web Crypto's refusals of its key.
//
// Ablate: take MGF1's digest for an RSASSA-PSS signature from its hash, not its parameters, and
// the DSA certificate signed with MGF1 over SHA-1 under SHA-256 verifies no more.
func TestX509Keys(t *testing.T) { check(t, "testdata/x509keys.js") }

// crypto.Certificate over SPKACs of every key type and signature algorithm, and the errors each
// failure leaves on OpenSSL's queue, which the next error thrown reports.
//
// Ablate: check the signature over the PublicKeyAndChallenge as read rather than re-encoded, and
// the SPKAC signed over its BER verifies.
func TestSPKAC(t *testing.T) { check(t, "testdata/spkac.js") }

// publicDecrypt's paddings, and the RSA public operation's and the PKCS#1 type 1 block's checks,
// with the errors OpenSSL raises for each.
//
// Ablate: check the padding after the public operation, and data longer than the modulus fails
// on its length under OAEP.
func TestRSARecover(t *testing.T) { check(t, "testdata/rsarecover.js") }

// Every export's place and property, and the randomBytes aliases, which settle on their receiver.
//
// Ablate: settle an alias on the module rather than the receiver, and the object inheriting from
// the module has no property of its own once it reads it.
func TestLegacyAPI(t *testing.T) { check(t, "testdata/legacyapi.js") }

// setFips, getFips and the deprecated fips, and every call under fips=yes: what fails to fetch its
// algorithm, what OpenSSL computed before and kept (a digest's cache, a key's legacy form, a
// certificate's extensions), the errors left on the queue, and the pool's DRBG failing.
//
// Ablate: make a key's legacy form per KeyObject rather than per EVP_PKEY, and leave nothing on
// the queue when a fingerprint fails.
func TestFIPS(t *testing.T) { check(t, "testdata/fips.js") }

// Under --pending-deprecation, the aliases settle as randomBytes deprecated, which warns once.
func TestLegacyAPIPending(t *testing.T) {
	checkWith(t, "testdata/legacyapi_pending.js", "--pending-deprecation")
}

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

// The EC curve names node takes, as written.
//
// Ablate: look curves up lowercased, and p-256 generates a key.
func TestCurveNames(t *testing.T) { nodetest.Check(t, "testdata/curvenames.js", nil) }
