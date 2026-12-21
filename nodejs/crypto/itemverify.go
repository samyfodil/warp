package crypto

import (
	"crypto/ed25519"
	"crypto/rsa"

	"github.com/cloudflare/circl/sign/ed448"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

func asn1Error(reason string) ossl.Raised { return ossl.Raised{Lib: ossl.LibASN1, Reason: reason} }

func provError(reason string) ossl.Raised { return ossl.Raised{Lib: ossl.LibProv, Reason: reason} }

// raisedOf is the error a message names ("error:1C8000AE:Provider routines::digest not allowed").
func raisedOf(err error) ossl.Raised {
	m := opensslMessage.FindStringSubmatch(err.Error())
	lib, _ := ossl.LibNamed(m[1])
	return ossl.Raised{Lib: lib, Reason: m[2]}
}

// pubkeyGet is X509_PUBKEY_get0 of a SubjectPublicKeyInfo: its key as the providers' decoders read
// it.
func pubkeyGet(spki []byte) (*keyData, error) {
	k, err := ossl.PUBKEY(spki)
	if err != nil {
		return nil, err
	}
	if d := osslKeyData(k); d != nil {
		return d, nil
	}
	return nil, errUnsupportedKey
}

// keyIsA is EVP_PKEY_is_a of a provider's key: whether name is one of its key manager's names, or
// an alias the legacy methods of its type gave them.
func keyIsA(k *keyData, name string) bool {
	switch k.pub.(type) {
	case *rsa.PublicKey:
		return name == "rsaEncryption" || name == "RSA"
	case *ossl.RSAPSSPublicKey:
		return name == "RSA-PSS" || name == "RSASSA-PSS"
	case *ossl.DSAPublicKey:
		return name == "DSA" || name == "dsaEncryption" || name == "DSA-old"
	case *ossl.ECPublicKey:
		if k.pub.(*ossl.ECPublicKey).SM2 {
			return name == "SM2"
		}
		return name == "EC" || name == "id-ecPublicKey"
	case ed25519.PublicKey:
		return name == "ED25519"
	case ed448.PublicKey:
		return name == "ED448"
	}
	return false
}

// itemVerify is ASN1_item_verify_ctx of sig, a BIT STRING's content, over tbs, the signed item's
// encoding, by k under alg, under the providers pr: the errors it raises, none when the signature
// verifies.
func itemVerify(alg ossl.SigAlgorithm, sig, tbs []byte, k *keyData, pr ossl.Providers) []ossl.Raised {
	if sig[0]&7 != 0 {
		return []ossl.Raised{asn1Error("invalid bit string bits left")}
	}
	sig = sig[1:]
	a, ok := alg.Find()
	if !ok {
		return []ossl.Raised{asn1Error("unknown signature algorithm")}
	}
	if a.Key == "RSASSA-PSS" {
		return pssItemVerify(a, k, tbs, sig, pr)
	}
	if !keyIsA(k, a.Key) {
		return []ossl.Raised{asn1Error("wrong public key type")}
	}
	var d *digest
	if a.Digest != "" {
		// EVP_get_digestbynid: MD2 and SHA-0 are not built.
		if d = lookupDigest(a.Digest); d == nil {
			return []ossl.Raised{asn1Error("unknown message digest algorithm")}
		}
	}
	evpLib := asn1Error("EVP lib")
	if pr.Props.FIPS() {
		return []ossl.Raised{errNoKeytypeOp, evpLib}
	}
	p, isRSA := k.pub.(*rsa.PublicKey)
	if isRSA {
		if errs := rsaSetupMD(d, pr); errs != nil {
			return append(errs, evpLib)
		}
		o := signOpts{d: d}
		if errs := pkcs1Verify(p, d, o.digestOf(tbs), sig); errs != nil {
			return append(errs, provRSALib, evpLib)
		}
		return nil
	}
	if !nonRSAVerify(k, d, tbs, sig) {
		return []ossl.Raised{evpLib}
	}
	return nil
}

// errNoKeytypeOp is what an operation on a key raises when no provider has the operation for it:
// EVP_PKEY_CTX's init with no implementation fetched and no legacy method.
var errNoKeytypeOp = ossl.Raised{Lib: ossl.LibEVP, Reason: "operation not supported for this keytype"}

// rsaSetupMD is what rsa_setup_md raises for d: a digest that does not fetch from pr, or that RSA
// signatures do not take.
func rsaSetupMD(d *digest, pr ossl.Providers) []ossl.Raised {
	if !pr.Fetch(d.legacy) {
		return []ossl.Raised{{Lib: ossl.LibEVP, Reason: "unsupported"}, provError("invalid digest"), provError("digest not allowed")}
	}
	if d.rsa == nil {
		return []ossl.Raised{provError("digest not allowed")}
	}
	return nil
}

// nonRSAVerify is EVP_DigestVerify by an EdDSA, SM2, ECDSA or DSA key, with d, the key's default
// for nil. Their failures raise nothing.
func nonRSAVerify(k *keyData, d *digest, data, sig []byte) bool {
	ok, err := verify(k, data, sig, signOpts{d: d})
	return err == nil && ok
}

// pssItemVerify is ASN1_item_verify_ctx of an RSASSA-PSS signature: ossl_rsa_pss_to_ctx sets
// EVP_DigestVerifyInit up with the algorithm's parameters, under an RSA-PSS key's restrictions, and
// EVP_DigestVerify checks the signature.
func pssItemVerify(a ossl.SigAlg, k *keyData, tbs, sig []byte, pr ossl.Providers) []ossl.Raised {
	var pub *rsa.PublicKey
	var pss *ossl.RSAPSSPublicKey
	switch q := k.pub.(type) {
	case *rsa.PublicKey:
		pub = q
	case *ossl.RSAPSSPublicKey:
		pub, pss = q.Key, q
	default:
		return []ossl.Raised{asn1Error("wrong public key type")}
	}
	internal := asn1Error("internal error")
	p := a.PSS
	if p == nil {
		return append(a.PSSErrors, rsaError("invalid pss parameters"), internal)
	}
	d, mgf1 := lookupDigest(p.Hash), lookupDigest(p.MGF1Hash)
	if d == nil || mgf1 == nil {
		return []ossl.Raised{asn1Error("unknown digest"), rsaError("invalid pss parameters"), internal}
	}
	if pr.Props.FIPS() {
		return []ossl.Raised{errNoKeytypeOp, internal}
	}
	if errs := rsaSetupMD(d, pr); errs != nil {
		return append(errs, internal)
	}
	var keyMGF1 *digest
	if pss != nil {
		o := signOpts{d: d, padding: rsaPKCS1PSSPadding, hasPadding: true, saltLength: p.SaltLength, hasSalt: true}
		s, err := o.pssKeySetup(pss, true)
		if err != nil {
			return []ossl.Raised{raisedOf(err), internal}
		}
		if pss.Params != nil {
			keyMGF1 = s.mgf1
		}
	}
	// EVP_PKEY_CTX_set_rsa_mgf1_md: rsa_setup_mgf1_md, which takes SHA-1.
	switch {
	case !pr.Fetch(mgf1.legacy):
		return []ossl.Raised{{Lib: ossl.LibEVP, Reason: "unsupported"}, provError("invalid digest"), internal}
	case mgf1.rsa == nil, keyMGF1 != nil && keyMGF1.name != mgf1.name:
		return []ossl.Raised{provError("digest not allowed"), internal}
	}
	o := signOpts{d: d}
	if errs := pssVerify(pub, d.new, mgf1.new, o.digestOf(tbs), sig, p.SaltLength); errs != nil {
		return append(errs, provRSALib, asn1Error("EVP lib"))
	}
	return nil
}
