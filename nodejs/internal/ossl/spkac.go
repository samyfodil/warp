package ossl

import (
	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/crypto/cryptobyte/asn1"
)

var (
	// spkacItem is NETSCAPE_SPKAC, a PublicKeyAndChallenge.
	spkacItem = seq(field(spkiItem), field(prim(tagIA5String)))
	// netscapeSPKIItem is NETSCAPE_SPKI, a signed PublicKeyAndChallenge.
	netscapeSPKIItem = seq(field(spkacItem), field(algorItem), field(bitString))
)

// SPKI is a NETSCAPE_SPKI: a PublicKeyAndChallenge, its signature and the signature's algorithm.
type SPKI struct {
	// PublicKey is the SubjectPublicKeyInfo, and Challenge the IA5String's content.
	PublicKey, Challenge []byte
	// Signed is the PublicKeyAndChallenge as ASN1_item_i2d encodes what was read: what
	// NETSCAPE_SPKI_verify takes the signature to sign.
	Signed []byte
	// Alg is the signature algorithm, and Signature the BIT STRING's content, unused bits first.
	Alg       SigAlgorithm
	Signature []byte
}

// DecodeSPKI is NETSCAPE_SPKI_b64_decode: the NETSCAPE_SPKI whose DER is the base64 b64, with what
// follows the DER ignored.
func DecodeSPKI(b64 []byte) (*SPKI, error) {
	der, ok := decodeBlock(b64)
	if !ok {
		return nil, libError(LibX509, "base64 decode error")
	}
	v, err := Decode(der, netscapeSPKIItem)
	if err != nil {
		return nil, err
	}
	pkac := v.Fields[0]
	spki, challenge := pkac.Fields[0], pkac.Fields[1]
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
			addDecodedAlgorithm(b, spki.Fields[0])
			addPrimitive(b, spki.Fields[1])
		})
		addPrimitive(b, challenge)
	})
	signed, err := b.Bytes()
	if err != nil {
		return nil, err
	}
	return &SPKI{
		PublicKey: spki.DER,
		Challenge: challenge.Bytes,
		Signed:    signed,
		Alg:       SigAlgorithm{v.Fields[1]},
		Signature: v.Fields[2].Bytes,
	}, nil
}

// addDecodedAlgorithm adds what i2d_X509_ALGOR writes of a decoded AlgorithmIdentifier.
func addDecodedAlgorithm(b *cryptobyte.Builder, alg *Value) {
	b.AddASN1(asn1.SEQUENCE, func(b *cryptobyte.Builder) {
		addPrimitive(b, alg.Fields[0])
		if p := alg.Fields[1]; p != nil {
			addPrimitive(b, p)
		}
	})
}

// addPrimitive adds the DER asn1_ex_i2c and ASN1_put_object make of a decoded primitive or ANY:
// its content under its tag, a BIT STRING's unused bits cleared, and a SEQUENCE, a SET or another
// class's ANY as it was read.
func addPrimitive(b *cryptobyte.Builder, v *Value) {
	switch v.Tag {
	case tagSequence, tagSet, tagOther:
		b.AddBytes(v.Bytes)
	case tagBitString:
		b.AddASN1(asn1.BIT_STRING, func(b *cryptobyte.Builder) {
			b.AddUint8(v.Bytes[0])
			b.AddBytes(bitStringBytes(v.Bytes))
		})
	default:
		b.AddASN1(asn1.Tag(v.Tag), func(b *cryptobyte.Builder) { b.AddBytes(v.Bytes) })
	}
}
