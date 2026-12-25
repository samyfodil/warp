package ossl

import (
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"math/big"

	"filippo.io/bigmod"
	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/crypto/cryptobyte/asn1"
)

// DSA, DH and RSA-PSS keys as OpenSSL 3.0's backends read them from a PrivateKeyInfo or a
// SubjectPublicKeyInfo (crypto/dsa/dsa_backend.c, crypto/dh/dh_backend.c, crypto/rsa/rsa_backend.c
// and their ameths), and as its encoders write them (encode_key2any.c).

// DSAPublicKey is a DSA key's domain parameters and public number, which is negative when its
// INTEGER is.
type DSAPublicKey struct{ P, Q, G, Y *big.Int }

// DSAPrivateKey is a DSA key pair.
type DSAPrivateKey struct {
	DSAPublicKey
	X *big.Int
}

// DHGroup is a DH key's domain parameters: PKCS#3's (DHparams), or X9.42's (DHxparams) when X942,
// which the dhpublicnumber algorithm takes.
type DHGroup struct {
	X942 bool
	P, G *big.Int
	// Length is PKCS#3's privateValueLength, 0 for none.
	Length int
	// Q is X9.42's subgroup order; J, Seed and Counter its optional parts, Counter -1 for none.
	Q, J    *big.Int
	Seed    []byte
	Counter int
}

// DHPublicKey is a DH public key, its number negative when its INTEGER is.
type DHPublicKey struct {
	DHGroup
	Y *big.Int
}

// DHPrivateKey is a DH key pair. Its private number is negative when its INTEGER is, which DH takes
// the magnitude of.
type DHPrivateKey struct {
	DHPublicKey
	X *big.Int
}

// PSSParams are an RSA-PSS key's restrictions: its digest and MGF1's, by OBJ_nid2ln's names, the
// least salt length its signatures take, and its trailer field.
type PSSParams struct {
	Hash, MGF1Hash      string
	SaltLength, Trailer int
}

// RSAPSSPublicKey is an RSA-PSS public key, Params nil for one without restrictions.
type RSAPSSPublicKey struct {
	Key    *rsa.PublicKey
	Params *PSSParams
}

// RSAPSSPrivateKey is an RSA-PSS key pair.
type RSAPSSPrivateKey struct {
	Key    *rsa.PrivateKey
	Params *PSSParams
}

// Public is the key pair's public key.
func (k *RSAPSSPrivateKey) Public() *RSAPSSPublicKey {
	return &RSAPSSPublicKey{Key: &k.Key.PublicKey, Params: k.Params}
}

var (
	dsaParamsItem = seq(field(bignum), field(bignum), field(bignum))
	pssParamsItem = seq(optExplicit(0, algorItem), optExplicit(1, algorItem), optExplicit(2, integer),
		optExplicit(3, integer))
	oidMGF1 = oidBytes(1, 2, 840, 113549, 1, 1, 8)
)

// digestNames are the digests EVP_get_digestbyobj finds, by OID, under OBJ_nid2ln's names.
var digestNames = map[string]string{
	oidBytes(1, 2, 840, 113549, 2, 4):              "md4",
	oidBytes(1, 2, 840, 113549, 2, 5):              "md5",
	oidBytes(1, 3, 14, 3, 2, 26):                   "sha1",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 4):       "sha224",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 1):       "sha256",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 2):       "sha384",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 3):       "sha512",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 5):       "sha512-224",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 6):       "sha512-256",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 7):       "sha3-224",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 8):       "sha3-256",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 9):       "sha3-384",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 10):      "sha3-512",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 11):      "shake128",
	oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 12):      "shake256",
	oidBytes(1, 3, 36, 3, 2, 1):                    "ripemd160",
	oidBytes(2, 5, 8, 3, 101):                      "mdc2",
	oidBytes(1, 0, 10118, 3, 0, 55):                "whirlpool",
	oidBytes(1, 2, 156, 10197, 1, 401):             "sm3",
	oidBytes(1, 3, 6, 1, 4, 1, 1722, 12, 2, 1, 16): "blake2b512",
	oidBytes(1, 3, 6, 1, 4, 1, 1722, 12, 2, 2, 8):  "blake2s256",
}

// OAEPPSSDigests are the digests RFC 8017 lists for OAEP and PSS (OAEP-PSSDigestAlgorithms), the
// only ones OpenSSL's RSA-PSS restrictions take, by name and OID.
var OAEPPSSDigests = map[string]string{
	"sha1":       oidBytes(1, 3, 14, 3, 2, 26),
	"sha224":     oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 4),
	"sha256":     oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 1),
	"sha384":     oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 2),
	"sha512":     oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 3),
	"sha512-224": oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 5),
	"sha512-256": oidBytes(2, 16, 840, 1, 101, 3, 4, 2, 6),
}

// signedBig is the number an INTEGER's content encodes, in two's complement.
func signedBig(c []byte) *big.Int {
	n := new(big.Int).SetBytes(c)
	if len(c) > 0 && c[0]&0x80 != 0 {
		n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(8*len(c))))
	}
	return n
}

func unsignedBig(v *Value) *big.Int { return new(big.Int).SetBytes(v.Bytes) }

// ModExp is x^|e| mod p, in constant time for e (BN_mod_exp_mont_consttime), or false for an even p,
// which Montgomery multiplication does not take.
func ModExp(x, e, p *big.Int) (*big.Int, bool) {
	if p.Bit(0) == 0 {
		return nil, false
	}
	if p.Cmp(big.NewInt(1)) == 0 {
		return new(big.Int), true
	}
	m, err := bigmod.NewModulus(p.Bytes())
	if err != nil {
		return nil, false
	}
	base, err := bigmod.NewNat().SetBytes(new(big.Int).Mod(x, p).Bytes(), m)
	if err != nil {
		return nil, false
	}
	return new(big.Int).SetBytes(bigmod.NewNat().Exp(base, new(big.Int).Abs(e).Bytes(), m).Bytes(m)), true
}

// ── reading ─────────────────────────────────────────────────────────────────────────────────────

// dsaInfoKey is ossl_dsa_key_from_pkcs8: the key of a PrivateKeyInfo whose algorithm's parameter is
// param, its public number made from the private one.
func dsaInfoKey(param *Value, key []byte) (crypto.PrivateKey, error) {
	x, err := Decode(key, integer)
	if err != nil {
		return nil, raise(err, LibDSA, "decode error")
	}
	if signedBig(x.Bytes).Sign() < 0 || param == nil || param.Tag != tagSequence {
		return nil, libError(LibDSA, "decode error")
	}
	v, err := Decode(param.DER, dsaParamsItem)
	if err != nil {
		return nil, raise(err, LibDSA, "decode error")
	}
	k := &DSAPrivateKey{DSAPublicKey: DSAPublicKey{P: unsignedBig(v.Fields[0]), Q: unsignedBig(v.Fields[1]),
		G: unsignedBig(v.Fields[2])}, X: unsignedBig(x)}
	// BN_mod_exp hands a constant-time exponent and an even modulus to BN_mod_exp_recp, which
	// refuses it.
	y, ok := ModExp(k.G, k.X, k.P)
	if !ok {
		return nil, raise(&Error{Lib: LibBN, Reason: "called a function you should not call"}, LibDSA, "bn error")
	}
	k.Y = y
	return k, nil
}

// dsaTypeKey is d2i_DSAPrivateKey: a DSA PRIVATE KEY's numbers as they are.
func dsaTypeKey(der []byte) (crypto.PrivateKey, error) {
	v, err := Decode(der, dsaPrivateKeyItem)
	if err != nil {
		return nil, err
	}
	return &DSAPrivateKey{DSAPublicKey: DSAPublicKey{P: unsignedBig(v.Fields[1]), Q: unsignedBig(v.Fields[2]),
		G: unsignedBig(v.Fields[3]), Y: unsignedBig(v.Fields[4])}, X: unsignedBig(v.Fields[5])}, nil
}

// dhGroup is d2i_DHparams, or d2i_DHxparams for X9.42's parameters.
func dhGroup(der []byte, x942 bool) (DHGroup, error) {
	if !x942 {
		v, err := Decode(der, dhParamsItem)
		if err != nil {
			return DHGroup{}, err
		}
		g := DHGroup{P: unsignedBig(v.Fields[0]), G: unsignedBig(v.Fields[1]), Counter: -1}
		if l := v.Fields[2]; l != nil {
			g.Length = int(intValue(l))
		}
		return g, nil
	}
	v, err := Decode(der, dhxParamsItem)
	if err != nil {
		return DHGroup{}, err
	}
	g := DHGroup{X942: true, P: unsignedBig(v.Fields[0]), G: unsignedBig(v.Fields[1]), Q: unsignedBig(v.Fields[2]),
		Counter: -1}
	if j := v.Fields[3]; j != nil {
		g.J = unsignedBig(j)
	}
	if vp := v.Fields[4]; vp != nil {
		// The counter is a BN_get_word stored as an int.
		word := uint64(1<<64 - 1)
		if c := unsignedBig(vp.Fields[1]); c.BitLen() <= 64 {
			word = c.Uint64()
		}
		if seed := bitStringBytes(vp.Fields[0].Bytes); len(seed) > 0 {
			g.Seed, g.Counter = seed, int(int32(uint32(word)))
		}
	}
	return g, nil
}

// dhInfoKey is ossl_dh_key_from_pkcs8: the key of a PrivateKeyInfo whose algorithm (DH or DHX) has
// the parameter param, its public number made from the private one (DH_generate_key). Its decode
// errors raise EVP_R_DECODE_ERROR's number under DH's library, which DH names invalid parameter nid.
func dhInfoKey(algo string, param *Value, key []byte) (crypto.PrivateKey, error) {
	const decodeError = "invalid parameter nid"
	if param == nil || param.Tag != tagSequence {
		return nil, libError(LibDH, decodeError)
	}
	x, err := Decode(key, integer)
	if err != nil {
		return nil, raise(err, LibDH, decodeError)
	}
	g, err := dhGroup(param.DER, algo == oidDHX)
	if err != nil {
		return nil, raise(err, LibDH, decodeError)
	}
	switch bits := g.P.BitLen(); {
	case bits > dhMaxModulusBits:
		return nil, libError(LibDH, "modulus too large")
	case g.Q != nil && g.Q.BitLen() > dhMaxModulusBits:
		return nil, libError(LibDH, "q too large")
	case bits < dhMinModulusBits:
		return nil, libError(LibDH, "modulus too small")
	}
	k := &DHPrivateKey{DHPublicKey: DHPublicKey{DHGroup: g}, X: signedBig(x.Bytes)}
	// Its Montgomery context needs the inverse of an odd modulus.
	y, ok := ModExp(g.G, k.X, g.P)
	if !ok {
		return nil, raise(libError(LibBN, "no inverse"), LibDH, "BN lib")
	}
	k.Y = y
	return k, nil
}

const (
	dhMinModulusBits = 512   // DH_MIN_MODULUS_BITS
	dhMaxModulusBits = 10000 // OPENSSL_DH_MAX_MODULUS_BITS
)

// pssInfoKey is ossl_rsa_key_from_pkcs8 for RSA-PSS: the RSA key, then its restrictions.
func pssInfoKey(param *Value, key []byte) (crypto.PrivateKey, error) {
	k, err := rsaKey(key)
	switch {
	case err == errNoGoKey:
		return nil, err
	case err != nil:
		return nil, raise(err, LibRSA, "RSA lib")
	}
	p, err := pssParams(param)
	if err != nil {
		return nil, err
	}
	return &RSAPSSPrivateKey{Key: k.(*rsa.PrivateKey), Params: p}, nil
}

// errNoPSSParams is ossl_rsa_param_decode's failure on restrictions it cannot read, which raises
// nothing of its own.
var errNoPSSParams = &Error{}

// pssParams is ossl_rsa_param_decode for RSA-PSS: an algorithm's restrictions, nil for none.
func pssParams(param *Value) (*PSSParams, error) {
	if param == nil {
		return nil, nil
	}
	if param.Tag != tagSequence {
		return nil, libError(LibRSA, "invalid pss parameters")
	}
	v, err := Decode(param.DER, pssParamsItem)
	if err != nil {
		return nil, raise(err, LibASN1, "decode error")
	}
	// ossl_x509_algor_mgf1_decode: MGF1, whose parameter is the digest's algorithm.
	var maskHash *Value
	if mgf := v.Fields[1]; mgf != nil {
		mp := mgf.Fields[1]
		if string(mgf.Fields[0].Bytes) != oidMGF1 || mp == nil || mp.Tag != tagSequence {
			return nil, errNoPSSParams
		}
		if maskHash, err = Decode(mp.DER, algorItem); err != nil {
			return nil, raise(err, LibASN1, "decode error")
		}
	}
	// ossl_rsa_pss_get_param_unverified.
	p := &PSSParams{Hash: "sha1", MGF1Hash: "sha1", SaltLength: 20, Trailer: 1}
	for _, d := range []struct {
		alg  *Value
		name *string
	}{{v.Fields[0], &p.Hash}, {maskHash, &p.MGF1Hash}} {
		if d.alg == nil {
			continue
		}
		n, ok := digestNames[string(d.alg.Fields[0].Bytes)]
		if !ok {
			return nil, libError(LibASN1, "unknown digest")
		}
		*d.name = n
	}
	// ASN1_INTEGER_get, a long, as an int.
	if s := v.Fields[2]; s != nil {
		p.SaltLength = int(int32(intValue(s)))
	}
	if t := v.Fields[3]; t != nil {
		p.Trailer = int(int32(intValue(t)))
	}
	return p, nil
}

// typedInfoKey is the key of a PrivateKeyInfo of a DSA, DH, DHX or RSA-PSS algorithm, with the
// errors evp_pkcs82pkey_legacy raises.
func typedInfoKey(algo string, alg *Value, key []byte) (crypto.PrivateKey, error) {
	var k crypto.PrivateKey
	var err error
	switch algo {
	case oidDSA:
		k, err = dsaInfoKey(alg.Fields[1], key)
	case oidDH, oidDHX:
		k, err = dhInfoKey(algo, alg.Fields[1], key)
	default:
		k, err = pssInfoKey(alg.Fields[1], key)
	}
	if err != nil && err != errNoGoKey {
		return nil, raise(err, LibEVP, "private key decode error")
	}
	return k, err
}

// typedPublicKey is the key of a SubjectPublicKeyInfo of a DSA, DH, DHX or RSA-PSS algorithm,
// whose parameter is param.
func typedPublicKey(algo string, param *Value, pub []byte) (crypto.PublicKey, error) {
	switch algo {
	case oidDSA:
		if param == nil || param.Tag != tagSequence {
			return nil, errDecode
		}
		v, err := Decode(param.DER, dsaParamsItem)
		if err != nil {
			return nil, errDecode
		}
		y, err := Decode(pub, integer)
		if err != nil {
			return nil, errDecode
		}
		return &DSAPublicKey{P: unsignedBig(v.Fields[0]), Q: unsignedBig(v.Fields[1]), G: unsignedBig(v.Fields[2]),
			Y: signedBig(y.Bytes)}, nil
	case oidDH, oidDHX:
		if param == nil || param.Tag != tagSequence {
			return nil, errDecode
		}
		g, err := dhGroup(param.DER, algo == oidDHX)
		if err != nil {
			return nil, errDecode
		}
		y, err := Decode(pub, integer)
		if err != nil {
			return nil, errDecode
		}
		return &DHPublicKey{DHGroup: g, Y: signedBig(y.Bytes)}, nil
	}
	rv, err := Decode(pub, rsaPublicKeyItem)
	if err != nil {
		return nil, errDecode
	}
	k, err := rsaPublic(rv)
	if k == nil {
		return nil, err
	}
	p, err := pssParams(param)
	if err != nil {
		return nil, errDecode
	}
	return &RSAPSSPublicKey{Key: k.(*rsa.PublicKey), Params: p}, nil
}

// ── writing ─────────────────────────────────────────────────────────────────────────────────────

// errEncode is an encoder's failure that raises nothing.
var errEncode = &Error{}

// MarshalPKCS8 is a PrivateKeyInfo of a DSA, DH, RSA-PSS or EC key, as key2any writes one; false
// for a key of another type. Its error is what OpenSSL raises, an *Error of no reason for nothing.
func MarshalPKCS8(k crypto.PrivateKey) ([]byte, bool, error) {
	var oid string
	var param, key []byte
	switch k := k.(type) {
	case *ECPrivateKey:
		der, err := k.pkcs8()
		return der, true, err
	case *DSAPrivateKey:
		oid, param, key = oidDSA, dsaParamsDER(&k.DSAPublicKey), integerDER(k.X)
	case *DHPrivateKey:
		oid, param, key = dhOID(&k.DHGroup), dhGroupDER(&k.DHGroup), integerDER(k.X)
	case *RSAPSSPrivateKey:
		var err error
		if param, err = pssParamsDER(k.Params); err != nil {
			return nil, true, err
		}
		oid, key = oidRSAPSS, x509.MarshalPKCS1PrivateKey(k.Key)
	default:
		return nil, false, nil
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1Int64(0)
		addAlgorithm(b, oid, param)
		b.AddASN1OctetString(key)
	})
	return b.BytesOrPanic(), true, nil
}

// MarshalSPKI is a SubjectPublicKeyInfo of a DSA, DH, RSA-PSS or EC key, as key2any writes one;
// false for a key of another type. Its error is as MarshalPKCS8's.
func MarshalSPKI(k crypto.PublicKey) ([]byte, bool, error) {
	var oid string
	var param, key []byte
	switch k := k.(type) {
	case *ECPublicKey:
		der, err := k.spki()
		return der, true, err
	case *DSAPublicKey:
		oid, param, key = oidDSA, dsaParamsDER(k), integerDER(k.Y)
	case *DHPublicKey:
		oid, param, key = dhOID(&k.DHGroup), dhGroupDER(&k.DHGroup), integerDER(k.Y)
	case *RSAPSSPublicKey:
		var err error
		if param, err = pssParamsDER(k.Params); err != nil {
			return nil, true, err
		}
		oid, key = oidRSAPSS, x509.MarshalPKCS1PublicKey(k.Key)
	default:
		return nil, false, nil
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		addAlgorithm(b, oid, param)
		b.AddASN1BitString(key)
	})
	return b.BytesOrPanic(), true, nil
}

// addAlgorithm adds an AlgorithmIdentifier, param its encoded parameter or nil for none.
func addAlgorithm(b *cryptobyte.Builder, oid string, param []byte) {
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		addOID(b, oid)
		if param != nil {
			b.AddBytes(param)
		}
	})
}

func integerDER(n *big.Int) []byte {
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1BigInt(n)
	return b.BytesOrPanic()
}

func dsaParamsDER(k *DSAPublicKey) []byte {
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1BigInt(k.P)
		b.AddASN1BigInt(k.Q)
		b.AddASN1BigInt(k.G)
	})
	return b.BytesOrPanic()
}

func dhOID(g *DHGroup) string {
	if g.X942 {
		return oidDHX
	}
	return oidDH
}

// dhGroupDER is i2d_DHparams, or i2d_DHxparams for X9.42's parameters: a zero length and
// validation parameters without a seed or a counter are left out.
func dhGroupDER(g *DHGroup) []byte {
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1BigInt(g.P)
		b.AddASN1BigInt(g.G)
		if !g.X942 {
			if g.Length != 0 {
				b.AddASN1Int64(int64(g.Length))
			}
			return
		}
		b.AddASN1BigInt(g.Q)
		if g.J != nil {
			b.AddASN1BigInt(g.J)
		}
		if g.Counter != -1 && len(g.Seed) > 0 {
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				b.AddASN1BitString(g.Seed)
				// BN_set_word of the int as a BN_ULONG.
				b.AddASN1BigInt(new(big.Int).SetUint64(uint64(int64(g.Counter))))
			})
		}
	})
	return b.BytesOrPanic()
}

// pssParamsDER is the parameter prepare_rsa_params gives an RSA-PSS key: none without
// restrictions, else ossl_DER_w_RSASSA_PSS_params's, which leaves defaults out, writes a digest's
// algorithm with a NULL parameter, and takes only the OAEP and PSS digests.
func pssParamsDER(p *PSSParams) ([]byte, error) {
	if p == nil {
		return nil, nil
	}
	switch {
	case p.SaltLength < 0:
		return nil, libError(LibRSA, "invalid salt length")
	case p.Trailer != 1:
		return nil, libError(LibRSA, "invalid trailer")
	}
	hash, ok := OAEPPSSDigests[p.Hash]
	mgf1Hash, mgf1OK := OAEPPSSDigests[p.MGF1Hash]
	if !ok || !mgf1OK {
		return nil, errEncode
	}
	digestAlg := func(b *cryptobyte.Builder, oid string) {
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			addOID(b, oid)
			b.AddASN1NULL()
		})
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		if p.Hash != "sha1" {
			b.AddASN1(asn1.Tag(0).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) { digestAlg(b, hash) })
		}
		if p.MGF1Hash != "sha1" {
			b.AddASN1(asn1.Tag(1).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) {
				b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
					addOID(b, oidMGF1)
					digestAlg(b, mgf1Hash)
				})
			})
		}
		if p.SaltLength != 20 {
			b.AddASN1(asn1.Tag(2).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) {
				b.AddASN1Int64(int64(p.SaltLength))
			})
		}
	})
	return b.BytesOrPanic(), nil
}
