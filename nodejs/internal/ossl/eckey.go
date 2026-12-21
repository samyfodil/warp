package ossl

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"hash"
	"io"
	"math/big"
	"sync/atomic"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/crypto/cryptobyte/asn1"

	"github.com/samyfodil/warp/nodejs/internal/ec"
)

// EC keys as OpenSSL 3.0's EC_KEY holds them: on any curve it has, named or given by explicit
// parameters, with the forms their encodings keep.

var (
	oidPrimeField = oidBytes(1, 2, 840, 10045, 1, 1)
	oidChar2Field = oidBytes(1, 2, 840, 10045, 1, 2)
	oidOnBasis    = oidBytes(1, 2, 840, 10045, 1, 2, 3, 1)
	oidTpBasis    = oidBytes(1, 2, 840, 10045, 1, 2, 3, 2)
	oidPpBasis    = oidBytes(1, 2, 840, 10045, 1, 2, 3, 3)
)

// The templates of ec_asn1.c.
var (
	pentanomialItem = seq(field(int32Item), field(int32Item), field(int32Item))
	char2Item       = seq(field(int32Item), field(oid), Field{ADB: func(f []*Value) Field {
		switch string(f[1].Bytes) {
		case oidOnBasis:
			return field(prim(tagNull))
		case oidTpBasis:
			return field(integer)
		case oidPpBasis:
			return field(pentanomialItem)
		}
		return field(anyItem)
	}})
	fieldIDItem = seq(field(oid), Field{ADB: func(f []*Value) Field {
		switch string(f[0].Bytes) {
		case oidPrimeField:
			return field(integer)
		case oidChar2Field:
			return field(char2Item)
		}
		return field(anyItem)
	}})
	x962CurveItem      = seq(field(octet), field(octet), optional(prim(tagBitString)))
	ecParamsItem       = seq(field(int32Item), field(fieldIDItem), field(x962CurveItem), field(octet), field(integer), optional(integer))
	ecpkParametersItem = choice(field(oid), field(ecParamsItem), field(prim(tagNull)))
)

// ECGroup is an EC key's EC_GROUP: its curve, and how encodings give it.
type ECGroup struct {
	Curve *ec.Curve
	// Explicit is OPENSSL_EC_EXPLICIT_CURVE: encodings give the parameters in full, not the name.
	Explicit bool
	// Seed is the seed explicit parameters carry, nil for none; Form is the conversion form of
	// their base point.
	Seed []byte
	Form int
}

// NamedGroup is EC_GROUP_new_by_curve_name's group of c, encoded by name unless explicit.
func NamedGroup(c *ec.Curve, explicit bool) ECGroup {
	return ECGroup{Curve: c, Explicit: explicit, Seed: c.Seed, Form: ec.Uncompressed}
}

// ECPublicKey is an EC key's public half: its point, and the conversion form (conv_form) its
// encodings write it in. SM2 is whether it is an SM2 key (EVP_PKEY_SM2), as OpenSSL decodes a key
// on the SM2 curve.
type ECPublicKey struct {
	Group ECGroup
	Point ec.Point
	Form  int
	SM2   bool
}

// ECPrivateKey is an EC key: D its private number, Version its ECPrivateKey's version, NoPublic
// EC_PKEY_NO_PUBKEY, a key read without its public key, which its encodings leave out.
type ECPrivateKey struct {
	ECPublicKey
	D        *big.Int
	Version  int64
	NoPublic bool

	goKey atomic.Pointer[goPrivate] // GoKey's, once found
}

type goPrivate struct{ k *ecdsa.PrivateKey }

func (k *ECPrivateKey) Public() crypto.PublicKey { return &k.ECPublicKey }

// Equal is EVP_PKEY_eq of EC keys, which compares their public keys only.
func (k *ECPrivateKey) Equal(x crypto.PrivateKey) bool {
	o, ok := x.(*ECPrivateKey)
	return ok && k.ECPublicKey.Equal(&o.ECPublicKey)
}

// NewECPrivateKey is the key of the private number d on the group, and d·G.
func NewECPrivateKey(g ECGroup, d *big.Int) (*ECPrivateKey, error) {
	c := g.Curve
	if gc := goCurve(c); gc != nil && d.Sign() > 0 && d.Cmp(c.N) < 0 {
		if k, err := ecdsa.ParseRawPrivateKey(gc, d.FillBytes(make([]byte, (c.N.BitLen()+7)/8))); err == nil {
			p := &ECPrivateKey{ECPublicKey: ECPublicKey{Group: g, Point: ec.Point{X: k.X, Y: k.Y}, Form: ec.Uncompressed},
				D: d, Version: 1}
			p.goKey.Store(&goPrivate{k})
			return p, nil
		}
	}
	pub, err := c.BaseMul(d.Bytes())
	if err != nil {
		return nil, err
	}
	return &ECPrivateKey{ECPublicKey: ECPublicKey{Group: g, Point: pub, Form: ec.Uncompressed}, D: d, Version: 1}, nil
}

// GenerateECKey is EC_KEY_generate_key: a private number in [1, n), or [1, n-1) for sm2Range
// (EC_FLAG_SM2_RANGE, which a key gets as its group is set to the SM2 curve), and its public key.
func GenerateECKey(rand io.Reader, g ECGroup, sm2Range bool) (*ECPrivateKey, error) {
	if gc := goCurve(g.Curve); gc != nil {
		k, err := ecdsa.GenerateKey(gc, rand)
		if err != nil {
			return nil, err
		}
		p := &ECPrivateKey{ECPublicKey: ECPublicKey{Group: g, Point: ec.Point{X: k.X, Y: k.Y}, Form: ec.Uncompressed},
			D: k.D, Version: 1}
		p.goKey.Store(&goPrivate{k})
		return p, nil
	}
	last := new(big.Int).Sub(g.Curve.N, big.NewInt(1))
	for {
		b, err := g.Curve.RandomScalar(rand)
		if err != nil {
			return nil, err
		}
		if d := new(big.Int).SetBytes(b); !sm2Range || d.Cmp(last) != 0 {
			return NewECPrivateKey(g, d)
		}
	}
}

// CheckKey is EC_KEY_check_key: the public key a point of the group's order, not the point at
// infinity; the private number, when there is one, in [1, n) and the public key's.
func (k *ECPrivateKey) CheckKey() error {
	if err := k.ECPublicKey.CheckKey(); err != nil {
		return err
	}
	if k.GoKey() != nil {
		return nil
	}
	c := k.Group.Curve
	if k.D.Sign() <= 0 || k.D.Cmp(c.N) >= 0 {
		return libError(LibEC, "invalid private key")
	}
	pub, err := c.BaseMul(k.D.Bytes())
	if err != nil || !samePoint(pub, k.Point) {
		return libError(LibEC, "invalid private key")
	}
	return nil
}

// CheckGroup is EC_GROUP_check: a curve that is not singular, its generator a point of it of the
// group's order.
func (k *ECPublicKey) CheckGroup() error {
	c := k.Group.Curve
	switch {
	case c.NID != 0:
		// Every built-in curve passes.
		return nil
	case !c.Discriminant():
		return libError(LibEC, "discriminant is zero")
	case !c.IsOnCurve(c.G()):
		return libError(LibEC, "point is not on curve")
	case c.N.Sign() == 0:
		return libError(LibEC, "undefined order")
	}
	if p, err := c.BaseMul(c.N.Bytes()); err != nil || !p.Infinity() {
		return libError(LibEC, "invalid group order")
	}
	return nil
}

// CheckKey is ossl_ec_key_public_check.
func (k *ECPublicKey) CheckKey() error {
	c := k.Group.Curve
	if k.Point.Infinity() {
		return libError(LibEC, "point at infinity")
	}
	if !c.IsOnCurve(k.Point) {
		return libError(LibEC, "point is not on curve")
	}
	if c.N.Sign() == 0 {
		return libError(LibEC, "invalid group order")
	}
	// Every point of a built-in curve of cofactor 1 has the group's order; explicit parameters may
	// give an order that is not the curve's.
	if c.NID != 0 && c.H.Cmp(big.NewInt(1)) == 0 {
		return nil
	}
	if p, err := c.Mul(k.Point, c.N.Bytes()); err != nil || !p.Infinity() {
		return libError(LibEC, "wrong order")
	}
	return nil
}

// goCurves are the curves Go has, by OpenSSL's names.
var goCurves = map[string]elliptic.Curve{
	"secp224r1": elliptic.P224(), "prime256v1": elliptic.P256(), "secp384r1": elliptic.P384(), "secp521r1": elliptic.P521(),
}

func goCurve(c *ec.Curve) elliptic.Curve { return goCurves[c.Name] }

// ECCurveOfGo is the curve of Go's c, nil for one OpenSSL does not have.
func ECCurveOfGo(c elliptic.Curve) *ec.Curve {
	for name, gc := range goCurves {
		if gc == c {
			return ec.ByName(name)
		}
	}
	return nil
}

// GoKey is k as Go's key, nil for a curve Go does not have or the point at infinity.
func (k *ECPublicKey) GoKey() *ecdsa.PublicKey {
	gc := goCurve(k.Group.Curve)
	if gc == nil || k.Point.Infinity() {
		return nil
	}
	return &ecdsa.PublicKey{Curve: gc, X: k.Point.X, Y: k.Point.Y}
}

// GoKey is k as Go's key, nil when Go's could not be k: on a curve Go does not have, or with a
// private number outside [1, n) or a public key not its own.
func (k *ECPrivateKey) GoKey() *ecdsa.PrivateKey {
	if c := k.goKey.Load(); c != nil {
		return c.k
	}
	p := k.findGoKey()
	k.goKey.Store(&goPrivate{p})
	return p
}

func (k *ECPrivateKey) findGoKey() *ecdsa.PrivateKey {
	pub := k.ECPublicKey.GoKey()
	if pub == nil || k.D.Sign() <= 0 || k.D.Cmp(k.Group.Curve.N) >= 0 {
		return nil
	}
	p, err := ecdsa.ParseRawPrivateKey(pub.Curve, k.D.FillBytes(make([]byte, (k.Group.Curve.N.BitLen()+7)/8)))
	if err != nil || !p.PublicKey.Equal(pub) {
		return nil
	}
	return p
}

// ECKeyOfGo is Go's key as an EC key, of the curve encoded by name.
func ECKeyOfGo(k *ecdsa.PrivateKey) *ECPrivateKey {
	g := NamedGroup(ECCurveOfGo(k.Curve), false)
	p := &ECPrivateKey{ECPublicKey: ECPublicKey{Group: g, Point: ec.Point{X: k.X, Y: k.Y}, Form: ec.Uncompressed},
		D: k.D, Version: 1}
	p.goKey.Store(&goPrivate{k})
	return p
}

// ECPublicKeyOfGo is Go's public key as an EC key, of the curve encoded by name.
func ECPublicKeyOfGo(k *ecdsa.PublicKey) *ECPublicKey {
	return &ECPublicKey{Group: NamedGroup(ECCurveOfGo(k.Curve), false), Point: ec.Point{X: k.X, Y: k.Y}, Form: ec.Uncompressed}
}

// SameCurve is EC_GROUP_cmp's equality: the same named curve, or the same parameters.
func SameCurve(a, b *ec.Curve) bool {
	if a == b {
		return true
	}
	if a.NID != 0 && b.NID != 0 && a.NID != b.NID {
		return false
	}
	return a.Binary == b.Binary && a.P.Cmp(b.P) == 0 && a.A.Cmp(b.A) == 0 && a.B.Cmp(b.B) == 0 &&
		a.Gx.Cmp(b.Gx) == 0 && a.Gy.Cmp(b.Gy) == 0 && a.N.Cmp(b.N) == 0 && a.H.Cmp(b.H) == 0
}

// Equal is EVP_PKEY_eq of EC keys: the same key type, curve and point. x may be Go's key.
func (k *ECPublicKey) Equal(x crypto.PublicKey) bool {
	var o *ECPublicKey
	switch x := x.(type) {
	case *ECPublicKey:
		o = x
	case *ecdsa.PublicKey:
		if ECCurveOfGo(x.Curve) == nil {
			return false
		}
		o = ECPublicKeyOfGo(x)
	default:
		return false
	}
	return k.SM2 == o.SM2 && SameCurve(k.Group.Curve, o.Group.Curve) && samePoint(k.Point, o.Point)
}

func samePoint(p, q ec.Point) bool {
	if p.Infinity() || q.Infinity() {
		return p.Infinity() == q.Infinity()
	}
	return p.X.Cmp(q.X) == 0 && p.Y.Cmp(q.Y) == 0
}

// ── decoding ─────────────────────────────────────────────────────────────────────────────────────

// ecGroupOf is EC_GROUP_new_from_ecpkparameters of a decoded ECPKParameters: a named curve, or
// explicit parameters. Implicit parameters (implicitlyCA) fail raising nothing.
func ecGroupOf(v *Value) (ECGroup, error) {
	switch v.Choice {
	case 0:
		c := ec.ByOID(string(v.Fields[0].Bytes))
		if c == nil {
			return ECGroup{}, raise(libError(LibEC, "unknown group"), LibEC, "ec group new by name failure")
		}
		return NamedGroup(c, false), nil
	case 1:
		g, err := ecParametersGroup(v.Fields[0])
		if err != nil {
			return ECGroup{}, raise(err, LibEC, "EC lib")
		}
		return g, nil
	}
	return ECGroup{}, &Error{}
}

// ecLib is err as EC raises it over the BN or EC failure under it.
func ecError(err error) error {
	switch err {
	case ec.ErrNoInverse, ec.ErrDivByZero, ec.ErrPNotPrime, ec.ErrTooManyIterations:
		return raise(libError(LibBN, err.Error()), LibEC, "BN lib")
	case ec.ErrBNLib:
		return libError(LibEC, "BN lib")
	}
	if e, ok := err.(ec.Error); ok {
		return libError(LibEC, string(e))
	}
	return err
}

// int64Get is ASN1_INTEGER_get_int64: the INTEGER's value, or what it raises for one that does not
// fit.
func int64Get(v *Value) (int64, error) {
	n := signedBig(v.Bytes)
	switch {
	case (new(big.Int).Abs(n).BitLen()+7)/8 > 8:
		return 0, libError(LibASN1, "too large")
	case n.IsInt64():
		return n.Int64(), nil
	case n.Sign() < 0:
		return 0, libError(LibASN1, "too small")
	}
	return 0, libError(LibASN1, "too large")
}

// ecParametersGroup is EC_GROUP_new_from_ecparameters: the curve the parameters give, as the
// built-in curve they match when they match one, still encoded in full.
func ecParametersGroup(v *Value) (ECGroup, error) {
	fieldID, curve := v.Fields[1], v.Fields[2]
	a, b := new(big.Int).SetBytes(curve.Fields[0].Bytes), new(big.Int).SetBytes(curve.Fields[1].Bytes)
	var p *big.Int
	var fieldBits int
	var c *ec.Curve
	var err error
	switch string(fieldID.Fields[0].Bytes) {
	case oidChar2Field:
		ct := fieldID.Fields[1]
		m := intValue(ct.Fields[0])
		if m > ec.MaxFieldBits {
			return ECGroup{}, libError(LibEC, "field too large")
		}
		fieldBits = int(m)
		p = new(big.Int)
		switch string(ct.Fields[1].Bytes) {
		case oidTpBasis:
			// ASN1_INTEGER_get: -1, raising why, for an integer that does not fit.
			k, kerr := int64Get(ct.Fields[2])
			if kerr != nil {
				k = -1
			}
			if !(m > k && k > 0) {
				if kerr != nil {
					return ECGroup{}, raise(kerr, LibEC, "invalid trinomial basis")
				}
				return ECGroup{}, libError(LibEC, "invalid trinomial basis")
			}
			p.SetBit(p, int(m), 1).SetBit(p, int(k), 1).SetBit(p, 0, 1)
		case oidPpBasis:
			pp := ct.Fields[2]
			k1, k2, k3 := intValue(pp.Fields[0]), intValue(pp.Fields[1]), intValue(pp.Fields[2])
			if !(m > k3 && k3 > k2 && k2 > k1 && k1 > 0) {
				return ECGroup{}, libError(LibEC, "invalid pentanomial basis")
			}
			for _, e := range []int64{m, k1, k2, k3, 0} {
				p.SetBit(p, int(e), 1)
			}
		case oidOnBasis:
			return ECGroup{}, libError(LibEC, "not implemented")
		default:
			return ECGroup{}, libError(LibEC, "asn1 error")
		}
		c, err = ec.NewCurve(true, p, a, b)
	case oidPrimeField:
		p = signedBig(fieldID.Fields[1].Bytes)
		if p.Sign() <= 0 {
			return ECGroup{}, libError(LibEC, "invalid field")
		}
		if fieldBits = p.BitLen(); fieldBits > ec.MaxFieldBits {
			return ECGroup{}, libError(LibEC, "field too large")
		}
		c, err = ec.NewCurve(false, p, a, b)
	default:
		return ECGroup{}, libError(LibEC, "invalid field")
	}
	if err != nil {
		return ECGroup{}, raise(ecError(err), LibEC, "EC lib")
	}
	var seed []byte
	if s := curve.Fields[2]; s != nil {
		if seed = bitStringBytes(s.Bytes); len(seed) == 0 {
			return ECGroup{}, libError(LibEC, "asn1 error")
		}
	}
	base := v.Fields[3].Bytes
	if len(base) == 0 {
		return ECGroup{}, libError(LibEC, "asn1 error")
	}
	form := int(base[0] &^ 1)
	g, err := c.Decode(base)
	if err != nil {
		return ECGroup{}, raise(ecError(err), LibEC, "EC lib")
	}
	order := signedBig(v.Fields[4].Bytes)
	if order.Sign() <= 0 || order.BitLen() > fieldBits+1 {
		return ECGroup{}, libError(LibEC, "invalid group order")
	}
	var cofactor *big.Int
	if v.Fields[5] != nil {
		cofactor = signedBig(v.Fields[5].Bytes)
	}
	if err := c.SetGenerator(g, order, cofactor); err != nil {
		return ECGroup{}, raise(ecError(err), LibEC, "EC lib")
	}
	// The parameters as a built-in curve's, its cofactor guessed and the seed left out: the
	// built-in curve's group, keeping the seed the parameters have.
	dup := *c
	if err := dup.SetGenerator(g, order, nil); err != nil {
		return ECGroup{}, raise(ecError(err), LibEC, "EC lib")
	}
	dup.Seed = nil
	if named := dup.Builtin(); named != nil {
		grp := NamedGroup(named, true)
		if seed == nil {
			grp.Seed = nil
		}
		return grp, nil
	}
	c.Seed = seed
	return ECGroup{Curve: c, Explicit: true, Seed: seed, Form: form}, nil
}

// ecKey is d2i_ECPrivateKey: the key on the group its parameters give, or else on group (nil for
// none). It takes the private number as it is and the public key from its encoding, or makes it.
func ecKey(der []byte, group *ECGroup) (*ECPrivateKey, error) {
	v, err := Decode(der, ecPrivateKeyItem)
	if err != nil {
		return nil, err
	}
	var g ECGroup
	switch {
	case v.Fields[2] != nil:
		if g, err = ecGroupOf(v.Fields[2]); err != nil {
			return nil, raise(err, LibEC, "EC lib")
		}
	case group != nil:
		g = *group
	default:
		return nil, libError(LibEC, "EC lib")
	}
	k := &ECPrivateKey{ECPublicKey: ECPublicKey{Group: g, Form: ec.Uncompressed, SM2: g.SM2()},
		D: new(big.Int).SetBytes(v.Fields[1].Bytes), Version: intValue(v.Fields[0])}
	if pub := v.Fields[3]; pub != nil {
		b := bitStringBytes(pub.Bytes)
		pt, err := g.Curve.Decode(b)
		if err != nil {
			return nil, raise(ecError(err), LibEC, "EC lib")
		}
		k.Point, k.Form = pt, int(b[0]&^1)
	} else {
		pt, err := g.Curve.BaseMul(k.D.Bytes())
		if err != nil {
			return nil, ecError(err)
		}
		k.Point, k.NoPublic = pt, true
	}
	return k, nil
}

// ecInfoKey is ossl_ec_key_from_pkcs8: the EC key of a PrivateKeyInfo, on the curve its algorithm's
// parameter gives.
func ecInfoKey(param *Value, key []byte) (*ECPrivateKey, error) {
	g, err := ecAlgorithmGroup(param)
	if err != nil {
		return nil, err
	}
	k, err := ecKey(key, &g)
	if err != nil {
		return nil, raise(err, LibEC, "decode error")
	}
	return k, nil
}

// ecAlgorithmGroup is ossl_ec_key_param_from_x509_algor's group: the curve an AlgorithmIdentifier's
// parameter names, or the ECPKParameters (d2i_ECParameters) a SEQUENCE holds.
func ecAlgorithmGroup(param *Value) (ECGroup, error) {
	switch {
	case param != nil && param.Tag == tagOID:
		c := ec.ByOID(string(param.Bytes))
		if c == nil {
			return ECGroup{}, libError(LibEC, "unknown group")
		}
		return NamedGroup(c, false), nil
	case param != nil && param.Tag == tagSequence:
		v, err := Decode(param.DER, ecpkParametersItem)
		if err != nil {
			return ECGroup{}, raise(err, LibEC, "decode error")
		}
		g, err := ecGroupOf(v)
		if err != nil {
			return ECGroup{}, raise(err, LibEC, "decode error")
		}
		return g, nil
	}
	return ECGroup{}, libError(LibEC, "decode error")
}

// ecPublicKey is the EC key of a SubjectPublicKeyInfo's algorithm parameter and key, which fails
// as one decode error whatever went wrong.
func ecPublicKey(param *Value, pub []byte) (*ECPublicKey, error) {
	g, err := ecAlgorithmGroup(param)
	if err != nil {
		return nil, errDecode
	}
	pt, err := g.Curve.Decode(pub)
	if err != nil {
		return nil, errDecode
	}
	return &ECPublicKey{Group: g, Point: pt, Form: int(pub[0] &^ 1), SM2: g.SM2()}, nil
}

// SM2 is whether the group is the SM2 curve, which makes a key OpenSSL reads an SM2 key: the
// decoders name it so (der2key_decode), and EVP_PKEY_assign turns an EC key on it into one.
func (g ECGroup) SM2() bool { return g.Curve.OID == oidSM2Curve }

// ── encoding ─────────────────────────────────────────────────────────────────────────────────────

// ecParametersDER is EC_GROUP_get_ecparameters encoded: the field, the curve's coefficients padded
// to the field's length and its seed, the base point in the group's form, the order and cofactor.
func ecParametersDER(g ECGroup) ([]byte, error) {
	c := g.Curve
	if g.Form != ec.Compressed && g.Form != ec.Uncompressed && g.Form != ec.Hybrid {
		return nil, raise(libError(LibEC, "invalid form"), LibEC, "EC lib")
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1Int64(1)
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			if !c.Binary {
				addOID(b, oidPrimeField)
				b.AddASN1BigInt(c.P)
				return
			}
			addOID(b, oidChar2Field)
			b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
				b.AddASN1Int64(int64(c.Degree))
				var ks []int64
				for i := c.Degree - 1; i > 0; i-- {
					if c.P.Bit(i) == 1 {
						ks = append(ks, int64(i))
					}
				}
				if len(ks) == 1 {
					addOID(b, oidTpBasis)
					b.AddASN1Int64(ks[0])
					return
				}
				addOID(b, oidPpBasis)
				b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
					for i := len(ks) - 1; i >= 0; i-- {
						b.AddASN1Int64(ks[i])
					}
				})
			})
		})
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			b.AddASN1OctetString(c.A.FillBytes(make([]byte, c.FieldLen)))
			b.AddASN1OctetString(c.B.FillBytes(make([]byte, c.FieldLen)))
			if g.Seed != nil {
				b.AddASN1BitString(g.Seed)
			}
		})
		b.AddASN1OctetString(c.Encode(c.G(), g.Form))
		b.AddASN1BigInt(c.N)
		b.AddASN1BigInt(c.H)
	})
	return b.BytesOrPanic(), nil
}

// named is OPENSSL_EC_NAMED_CURVE on a curve with a name: the group encodes as its OID.
func (g ECGroup) named() bool { return g.Curve.NID != 0 && !g.Explicit }

// ecAlgorithmParam is prepare_ec_params' parameter: the curve's OID, or its explicit parameters
// (i2d_ECParameters).
func ecAlgorithmParam(g ECGroup) ([]byte, error) {
	if g.named() {
		if g.Curve.OID == "" {
			return nil, libError(LibProv, "missing OID")
		}
		return oidDER(g.Curve.OID), nil
	}
	der, err := ecParametersDER(g)
	if err != nil {
		return nil, raise(raise(err, LibEC, "group2pkparameters failure"), LibProv, "malloc failure")
	}
	return der, nil
}

func oidDER(oid string) []byte {
	b := cryptobyte.NewBuilder(nil)
	addOID(b, oid)
	return b.BytesOrPanic()
}

// ecPointBytes is EC_POINT_point2oct of the public key in the key's form, which must be one even
// for the point at infinity.
func (k *ECPublicKey) ecPointBytes() ([]byte, error) {
	if k.Form != ec.Compressed && k.Form != ec.Uncompressed && k.Form != ec.Hybrid {
		return nil, libError(LibEC, "invalid form")
	}
	return k.Group.Curve.Encode(k.Point, k.Form), nil
}

func (k *ECPublicKey) spki() ([]byte, error) {
	param, err := ecAlgorithmParam(k.Group)
	if err != nil {
		return nil, err
	}
	pub, err := k.ecPointBytes()
	if err != nil {
		return nil, raise(err, LibProv, "malloc failure")
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		addAlgorithm(b, oidEC, param)
		b.AddASN1BitString(pub)
	})
	return b.BytesOrPanic(), nil
}

// sec1 is i2d_ECPrivateKey: the private number padded to the order's length, the parameters unless
// params is false (EC_PKEY_NO_PARAMETERS), the public key unless the key was read without one.
func (k *ECPrivateKey) sec1(params bool) ([]byte, error) {
	c := k.Group.Curve
	n := (c.N.BitLen() + 7) / 8
	if (k.D.BitLen()+7)/8 > n {
		return nil, raise(libError(LibEC, "buffer too small"), LibEC, "EC lib")
	}
	var param []byte
	if params {
		// EC_GROUP_get_ecpkparameters
		var err error
		switch {
		case !k.Group.named():
			param, err = ecParametersDER(k.Group)
		case c.OID == "":
			err = libError(LibEC, "missing OID")
		default:
			param = oidDER(c.OID)
		}
		if err != nil {
			return nil, raise(err, LibEC, "EC lib")
		}
	}
	var pub []byte
	if !k.NoPublic {
		var err error
		if pub, err = k.ecPointBytes(); err != nil {
			return nil, raise(err, LibEC, "EC lib")
		}
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1Int64(k.Version)
		b.AddASN1OctetString(k.D.FillBytes(make([]byte, n)))
		if param != nil {
			b.AddASN1(asn1.Tag(0).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) { b.AddBytes(param) })
		}
		if pub != nil {
			b.AddASN1(asn1.Tag(1).Constructed().ContextSpecific(), func(b *cryptobyte.Builder) {
				b.AddASN1BitString(pub)
			})
		}
	})
	return b.BytesOrPanic(), nil
}

func (k *ECPrivateKey) pkcs8() ([]byte, error) {
	param, err := ecAlgorithmParam(k.Group)
	if err != nil {
		return nil, err
	}
	key, err := k.sec1(false)
	if err != nil {
		return nil, raise(err, LibProv, "malloc failure")
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1Int64(0)
		addAlgorithm(b, oidEC, param)
		b.AddASN1OctetString(key)
	})
	return b.BytesOrPanic(), nil
}

// MarshalSEC1 is i2d_ECPrivateKey: an EC key's ECPrivateKey.
func MarshalSEC1(k *ECPrivateKey) ([]byte, error) { return k.sec1(true) }

// ── ECDSA and ECDH ───────────────────────────────────────────────────────────────────────────────

// SignECDSA is ECDSA_do_sign: r and s for the digest, by Go's code on its curves.
func (k *ECPrivateKey) SignECDSA(rand io.Reader, digest []byte) (r, s *big.Int, err error) {
	if gk := k.GoKey(); gk != nil {
		return ecdsa.Sign(rand, gk, digest)
	}
	r, s, err = k.Group.Curve.Sign(rand, k.D.Bytes(), digest)
	if err != nil {
		return nil, nil, raise(ecError(err), LibEC, "ECDSA lib")
	}
	return r, s, nil
}

// VerifyECDSA is ECDSA_do_verify's success.
func (k *ECPublicKey) VerifyECDSA(digest []byte, r, s *big.Int) bool {
	if gk := k.GoKey(); gk != nil {
		return ecdsa.Verify(gk, digest, r, s)
	}
	ok, err := k.Group.Curve.Verify(k.Point, digest, r, s)
	return ok && err == nil
}

// ECDH is ECDH_compute_key: x of d·peer, the field's length, the peer on the key's curve.
func (k *ECPrivateKey) ECDH(peer *ECPublicKey) ([]byte, error) {
	c := k.Group.Curve
	if gk, gp := k.GoKey(), peer.GoKey(); gk != nil && gp != nil {
		if x, ok := goECDH(gk, gp); ok {
			return x, nil
		}
	}
	pt, err := c.Mul(peer.Point, k.D.Bytes())
	if err != nil {
		return nil, raise(ecError(err), LibEC, "point arithmetic failure")
	}
	if pt.Infinity() {
		return nil, raise(libError(LibEC, "point at infinity"), LibEC, "point arithmetic failure")
	}
	return pt.X.FillBytes(make([]byte, c.FieldLen)), nil
}

// ── SM2 (crypto/sm2/sm2_sign.c) ─────────────────────────────────────────────────────────────────

// SM2Z is ossl_sm2_compute_z_digest with no distinguishing ID, by h: the hash of ENTL (0), the
// curve's a and b, its generator and the public key, each the length of p.
func (k *ECPublicKey) SM2Z(h hash.Hash) ([]byte, error) {
	if k.Point.Infinity() {
		return nil, raise(libError(LibEC, "point at infinity"), LibSM2, "internal error")
	}
	c := k.Group.Curve
	buf := make([]byte, (c.P.BitLen()+7)/8)
	h.Write([]byte{0, 0})
	for _, v := range []*big.Int{c.A, c.B, c.Gx, c.Gy, k.Point.X, k.Point.Y} {
		h.Write(v.FillBytes(buf))
	}
	return h.Sum(nil), nil
}

// SignSM2 is sm2_sig_gen: for e the digest, r = (e + x(kG)) mod n and s = (1 + d)⁻¹(k − rd) mod n,
// k drawn again while r is 0, r + k is n or s is 0.
func (k *ECPrivateKey) SignSM2(rand io.Reader, digest []byte) (r, s *big.Int, err error) {
	c := k.Group.Curve
	n := c.N
	inv := new(big.Int).Add(k.D, big.NewInt(1))
	if inv.ModInverse(inv, n) == nil {
		// d = n − 1, which the SM2 range leaves out: OpenSSL's s is always 0, and it draws k
		// forever.
		return nil, nil, libError(LibSM2, "internal error")
	}
	e := new(big.Int).SetBytes(digest)
	for {
		kb, err := c.RandomScalar(rand)
		if err != nil {
			return nil, nil, err
		}
		kG, err := c.BaseMul(kb)
		if err != nil {
			return nil, nil, raise(ecError(err), LibSM2, "internal error")
		}
		kn := new(big.Int).SetBytes(kb)
		r = new(big.Int).Add(e, kG.X)
		r.Mod(r, n)
		if r.Sign() == 0 || new(big.Int).Add(r, kn).Cmp(n) == 0 {
			continue
		}
		s = new(big.Int).Mul(r, k.D)
		s.Sub(kn, s).Mul(s, inv).Mod(s, n)
		if s.Sign() != 0 {
			return r, s, nil
		}
	}
}

// VerifySM2 is sm2_sig_verify's success: r and s in [1, n), t = (r + s) mod n not 0, and r the
// digest plus x(sG + tP), mod n.
func (k *ECPublicKey) VerifySM2(digest []byte, r, s *big.Int) bool {
	c := k.Group.Curve
	n := c.N
	if r.Sign() <= 0 || s.Sign() <= 0 || r.Cmp(n) >= 0 || s.Cmp(n) >= 0 {
		return false
	}
	t := new(big.Int).Add(r, s)
	if t.Mod(t, n).Sign() == 0 {
		return false
	}
	sG, err := c.BaseMul(s.Bytes())
	if err != nil {
		return false
	}
	tP, err := c.Mul(k.Point, t.Bytes())
	if err != nil {
		return false
	}
	pt := c.Add(sG, tP)
	if pt.Infinity() {
		return false
	}
	e := new(big.Int).SetBytes(digest)
	return e.Add(e, pt.X).Mod(e, n).Cmp(r) == 0
}

// goECDH is crypto/ecdh's shared secret of Go's keys.
func goECDH(k *ecdsa.PrivateKey, peer *ecdsa.PublicKey) ([]byte, bool) {
	dk, err := k.ECDH()
	if err != nil {
		return nil, false
	}
	pk, err := peer.ECDH()
	if err != nil {
		return nil, false
	}
	x, err := dk.ECDH(pk)
	return x, err == nil
}
