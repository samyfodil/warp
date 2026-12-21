package crypto

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/asn1"
	"errors"
	"io"
	"math/big"

	"filippo.io/bigmod"

	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// DSA, DH and RSA-PSS keys, which ossl reads and writes: their signatures, agreement and equality
// as OpenSSL 3.0's providers have them.

// osslRaised is a failure OpenSSL raised errors for, first to last, which node reports as a job
// does: the first as the message, the others in its opensslErrorStack.
type osslRaised []string

func (e osslRaised) Error() string { return e[0] }

// sigverInit is what EVP_DigestSignInit and EVP_DigestVerifyInit refuse before k signs or verifies
// with o's digest, under the providers p: any key under fips=yes, which leaves no provider with
// its signature; else a digest no provider answers, which the signature's provider fails to fetch
// and RSA's then does not allow. SM2's takes SM3 only, which it compares names with.
func sigverInit(k *keyData, o signOpts, p ossl.Providers) error {
	if p.Props.FIPS() {
		return osslRaised{errNoKeytypeOp.String()}
	}
	if o.d == nil || p.Fetch(o.d.legacy) {
		return nil
	}
	invalid := osslRaised{mdFetchFailed.String(), ossl.Raised{Lib: ossl.LibProv, Reason: "invalid digest"}.String()}
	switch pk := k.pub.(type) {
	case *rsa.PublicKey, *ossl.RSAPSSPublicKey:
		return append(invalid, ossl.Raised{Lib: ossl.LibProv, Reason: "digest not allowed"}.String())
	case *ossl.ECPublicKey:
		if !pk.SM2 {
			return invalid
		}
	case *ossl.DSAPublicKey:
		return invalid
	}
	return nil
}

// signFailure is err as node reports a signature's failure: the first error taken off the queue,
// not peeked at.
func signFailure(err error) error {
	if err == nil || !opensslMessage.MatchString(err.Error()) {
		return err
	}
	if _, ok := errors.AsType[osslRaised](err); ok {
		return err
	}
	return osslRaised{err.Error()}
}

// raisedMessages are the errors err stands for, first to last.
func raisedMessages(err error) []string {
	if r, ok := errors.AsType[osslRaised](err); ok {
		return r
	}
	return []string{err.Error()}
}

const errNoDefaultDigest = "error:0300009E:digital envelope routines::no default digest"

var errPSSSaltTooSmall = errors.New("error:1C8000AC:Provider routines::pss saltlen too small")

// dsaSignErrors are what DSA_do_sign raises for a key it cannot sign with: dsa_sign_setup's
// failure, its own "BN lib" after it when the setup raised one, and the do_sign's "BN lib".
func dsaSignErrors(first ossl.Raised, setupBNLib bool) osslRaised {
	bnLib := ossl.Raised{Lib: ossl.LibDSA, Reason: "BN lib"}.String()
	e := osslRaised{first.String()}
	if setupBNLib {
		e = append(e, bnLib)
	}
	return append(e, bnLib)
}

// pssDigestName is the name GetRsaKeyDetail gives an RSA-PSS key's digest: sha1, OpenSSL's
// default, for one its restrictions do not take.
func pssDigestName(name string) string {
	if _, ok := ossl.OAEPPSSDigests[name]; ok {
		return name
	}
	return "sha1"
}

// pssDigest is the digest an RSA-PSS key's restrictions name, if they take it.
func pssDigest(name string) (*digest, bool) {
	if _, ok := ossl.OAEPPSSDigests[name]; !ok {
		return nil, false
	}
	d, ok := digests[name]
	return d, ok
}

// keyDigest is o with the digest a signature by k takes when o names none: an RSA-PSS key's own
// when it has restrictions, which fails as its default digest name does for one they cannot take.
func (o signOpts) keyDigest(k *keyData) (signOpts, error) {
	p, ok := k.pub.(*ossl.RSAPSSPublicKey)
	if o.d != nil || !ok || p.Params == nil {
		return o, nil
	}
	d, ok := pssDigest(p.Params.Hash)
	if !ok {
		return o, osslRaised{errInvalidDigest.Error(), errNoDefaultDigest}
	}
	o.d = d
	return o, nil
}

// pssSetup is what an RSA-PSS signature is made with: the digest, MGF1's, and the salt length.
type pssSetup struct {
	d, mgf1 *digest
	salt    int
}

// pssKeySetup is what OpenSSL checks as a signature by an RSA-PSS key is set up: the key's
// restrictions (rsa_signverify_init), then the digest, the padding and its salt length
// (rsa_set_ctx_params), crypto.sign and crypto.verify giving the digest first and a Sign or a
// Verify last. Without restrictions the salt length is the longest when signing and any when
// verifying, MGF1's digest the signature's.
func (o signOpts) pssKeySetup(k *ossl.RSAPSSPublicKey, verifying bool) (pssSetup, error) {
	s := pssSetup{d: o.digest(), salt: pssSaltLenAuto}
	s.mgf1 = s.d
	r := k.Params
	var keyDigest *digest
	if r != nil {
		h, ok := pssDigest(r.Hash)
		m, mok := pssDigest(r.MGF1Hash)
		if !ok || !mok {
			return s, errInvalidDigest
		}
		maxSalt := k.Key.Size() - h.size
		if k.Key.N.BitLen()&7 == 1 {
			maxSalt--
		}
		if r.SaltLength < 0 || r.SaltLength > maxSalt {
			return s, errInvalidSaltLength
		}
		keyDigest, s.mgf1, s.salt = h, m, r.SaltLength
	}
	digestTaken := func() error {
		if s.d.rsa == nil || keyDigest != nil && s.d.name != keyDigest.name {
			return errDigestNotAllowed
		}
		return nil
	}
	if !o.stream {
		if err := digestTaken(); err != nil {
			return s, err
		}
	}
	if o.hasPadding && o.padding != rsaPKCS1PSSPadding {
		return s, errPaddingNotRSA
	}
	if o.hasSalt {
		l := o.saltLength
		switch {
		case l < pssSaltLenMax:
			return s, errInvalidSaltLength
		case keyDigest == nil:
		case l == pssSaltLenAuto && verifying:
			return s, errInvalidSaltLength
		case l == pssSaltLenDigest && s.salt > keyDigest.size, l >= 0 && l < s.salt:
			return s, errPSSSaltTooSmall
		}
		s.salt = l
	}
	if o.stream {
		if err := digestTaken(); err != nil {
			return s, err
		}
	}
	if !verifying && s.d.name == "mdc2" {
		return s, errInvalidPadding // OpenSSL signs MDC-2 with PKCS#1 v1.5 only
	}
	return s, nil
}

// rsBytes is the length of each of the numbers of an ECDSA or a DSA signature in IEEE P1363 form,
// 0 for other keys, SM2's among them (GetBytesOfRS).
func rsBytes(pub crypto.PublicKey) int {
	switch p := pub.(type) {
	case *ossl.ECPublicKey:
		if p.SM2 {
			return 0
		}
		return (p.Group.Curve.N.BitLen() + 7) / 8
	case *ossl.DSAPublicKey:
		return (p.Q.BitLen() + 7) / 8
	}
	return 0
}

// dsaSign is DSA_do_sign's signature of sum, DER encoded: r = (gᵏ mod p) mod q and
// s = k⁻¹(m + xr) mod q for a random k in [1, q) and m sum's first bytes, as many as q has, k's
// inverse by Fermat's little theorem as dsa_mod_inverse_fermat makes it, in constant time.
// OpenSSL blinds s with a random number below 2^(bits(q)-1), which fails to invert when it shares
// a factor with a q that is not prime.
func dsaSign(rnd io.Reader, k *ossl.DSAPrivateKey, sum []byte) ([]byte, error) {
	switch {
	case k.P.Sign() == 0 || k.Q.Sign() == 0 || k.G.Sign() == 0:
		return nil, dsaSignErrors(ossl.Raised{Lib: ossl.LibDSA, Reason: "invalid parameters"}, false)
	case k.P.Bit(0) == 0:
		return nil, dsaSignErrors(ossl.Raised{Lib: ossl.LibBN, Reason: "no inverse"}, true)
	case k.Q.Bit(0) == 0:
		return nil, dsaSignErrors(ossl.Raised{Lib: ossl.LibBN, Reason: "called with even modulus"}, true)
	}
	P, perr := bigmod.NewModulus(k.P.Bytes())
	Q, qerr := bigmod.NewModulus(k.Q.Bytes())
	if perr != nil || qerr != nil {
		// A p or a q of 1, which OpenSSL's signing loops on.
		return nil, dsaSignErrors(ossl.Raised{Lib: ossl.LibDSA, Reason: "invalid parameters"}, false)
	}
	blind := new(big.Int)
	for blind.Sign() == 0 {
		var err error
		if blind, err = rand.Int(rnd, new(big.Int).Lsh(big.NewInt(1), uint(k.Q.BitLen()-1))); err != nil {
			return nil, err
		}
	}
	if new(big.Int).GCD(nil, nil, blind, k.Q).Cmp(big.NewInt(1)) != 0 {
		return nil, dsaSignErrors(ossl.Raised{Lib: ossl.LibBN, Reason: "no inverse"}, false)
	}
	if n := (k.Q.BitLen() + 7) / 8; len(sum) > n {
		sum = sum[:n]
	}
	reduced := func(x *big.Int, m *big.Int, M *bigmod.Modulus) *bigmod.Nat {
		n, err := bigmod.NewNat().SetBytes(new(big.Int).Mod(x, m).Bytes(), M)
		if err != nil {
			panic(err) // x mod m is less than m
		}
		return n
	}
	g, x := reduced(k.G, k.P, P), reduced(k.X, k.Q, Q)
	m := reduced(new(big.Int).SetBytes(sum), k.Q, Q)
	qMinus2 := new(big.Int).Sub(k.Q, big.NewInt(2)).Bytes()
	for {
		kk, err := randRange(rnd, k.Q)
		if err != nil {
			return nil, err
		}
		kn := reduced(kk, k.Q, Q)
		r := new(big.Int).Mod(new(big.Int).SetBytes(bigmod.NewNat().Exp(g, kn.Bytes(Q), P).Bytes(P)), k.Q)
		if r.Sign() == 0 {
			continue
		}
		kinv := bigmod.NewNat().Exp(kn, qMinus2, Q)
		s := reduced(r, k.Q, Q).Mul(x, Q).Add(m, Q).Mul(kinv, Q)
		if s.IsZero() == 1 {
			continue
		}
		return asn1.Marshal(ecdsaSig{r, new(big.Int).SetBytes(s.Bytes(Q))})
	}
}

// randRange is a random number in [1, n).
func randRange(rnd io.Reader, n *big.Int) (*big.Int, error) {
	k, err := rand.Int(rnd, new(big.Int).Sub(n, big.NewInt(1)))
	if err != nil {
		return nil, err
	}
	return k.Add(k, big.NewInt(1)), nil
}

// dsaVerify is DSA_verify: whether sig, DER encoded as i2d_DSA_SIG encodes it, is k's signature of
// sum, of which it takes as many bytes as q has whole bytes. A key with a q of other than 160, 224
// or 256 bits verifies nothing.
func dsaVerify(k *ossl.DSAPublicKey, sum, sig []byte) bool {
	var s ecdsaSig
	if rest, err := asn1.Unmarshal(sig, &s); err != nil || len(rest) != 0 {
		return false
	}
	if der, err := asn1.Marshal(s); err != nil || !bytes.Equal(der, sig) {
		return false
	}
	q := k.Q
	switch q.BitLen() {
	case 160, 224, 256:
	default:
		return false
	}
	if k.P.BitLen() > dsaMaxModulusBits || k.P.Bit(0) == 0 {
		return false
	}
	if s.R.Sign() <= 0 || s.R.Cmp(q) >= 0 || s.S.Sign() <= 0 || s.S.Cmp(q) >= 0 {
		return false
	}
	if n := q.BitLen() >> 3; len(sum) > n {
		sum = sum[:n]
	}
	w := new(big.Int).ModInverse(s.S, q)
	if w == nil {
		return false
	}
	u1 := new(big.Int).Mul(new(big.Int).SetBytes(sum), w)
	u1.Mod(u1, q)
	u2 := new(big.Int).Mul(s.R, w)
	u2.Mod(u2, q)
	v := new(big.Int).Exp(k.G, u1, k.P)
	v.Mul(v, new(big.Int).Exp(new(big.Int).Mod(k.Y, k.P), u2, k.P))
	v.Mod(v, k.P)
	return v.Mod(v, q).Cmp(s.R) == 0
}

// dsaMaxModulusBits is OPENSSL_DSA_MAX_MODULUS_BITS.
const dsaMaxModulusBits = 10000

// dhAgree is EVP_PKEY_derive between DH keys: the peer's public key checked against its own
// parameters (DH_check_pub_key_ex), its parameters against ours (dh_match_params), then the
// secret (ossl_dh_compute_key), padded to p's length.
func dhAgree(priv *ossl.DHPrivateKey, peer *ossl.DHPublicKey) ([]byte, error) {
	codes, err := newDH(peer.P, peer.G).checkPublicKey(peer.Y)
	if err != nil {
		return nil, osslRaised{dhError("modulus too large")}
	}
	var raised osslRaised
	for _, c := range []struct {
		flag   int
		reason string
	}{{dhCheckPubkeyTooSmall, "check pubkey too small"}, {dhCheckPubkeyTooLarge, "check pubkey too large"},
		{dhCheckPubkeyInvalid, "check pubkey invalid"}} {
		if codes&c.flag != 0 {
			raised = append(raised, dhError(c.reason))
		}
	}
	if len(raised) > 0 {
		return nil, raised
	}
	if priv.P.Cmp(peer.P) != 0 || priv.G.Cmp(peer.G) != 0 {
		return nil, errMismatchingDomain
	}
	bits := priv.P.BitLen()
	switch {
	case bits > dhMaxModulusBits:
		return nil, osslRaised{dhError("modulus too large")}
	case bits < dhMinModulusBits:
		return nil, osslRaised{dhError("modulus too small")}
	}
	z, ok := ossl.ModExp(peer.Y, priv.X, priv.P)
	if !ok {
		return nil, osslRaised{ossl.Raised{Lib: ossl.LibBN, Reason: "no inverse"}.String()}
	}
	if z.Cmp(big.NewInt(1)) <= 0 || z.Cmp(new(big.Int).Sub(priv.P, big.NewInt(1))) == 0 {
		return nil, osslRaised{dhError("invalid secret")}
	}
	return z.FillBytes(make([]byte, (bits+7)/8)), nil
}

func dhError(reason string) string { return ossl.Raised{Lib: ossl.LibDH, Reason: reason}.String() }

// typedKeysEqual is EVP_PKEY_eq when either key is a DSA, a DH or an RSA-PSS key: keys of one type
// whose public parts match, and for DSA and DH their parameters but the subgroup order.
func typedKeysEqual(a, b crypto.PublicKey) (eq, handled bool) {
	switch p := a.(type) {
	case *ossl.DSAPublicKey:
		q, ok := b.(*ossl.DSAPublicKey)
		return ok && p.Y.Cmp(q.Y) == 0 && p.P.Cmp(q.P) == 0 && p.G.Cmp(q.G) == 0, true
	case *ossl.DHPublicKey:
		q, ok := b.(*ossl.DHPublicKey)
		return ok && p.X942 == q.X942 && p.Y.Cmp(q.Y) == 0 && p.P.Cmp(q.P) == 0 && p.G.Cmp(q.G) == 0, true
	case *ossl.RSAPSSPublicKey:
		q, ok := b.(*ossl.RSAPSSPublicKey)
		return ok && p.Key.N.Cmp(q.Key.N) == 0 && p.Key.E == q.Key.E, true
	}
	switch b.(type) {
	case *ossl.DSAPublicKey, *ossl.DHPublicKey, *ossl.RSAPSSPublicKey:
		return false, true
	}
	return false, false
}
