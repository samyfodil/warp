package crypto

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"encoding/asn1"
	"errors"
	"io"

	"github.com/cloudflare/circl/dh/x448"
	"github.com/cloudflare/circl/sign/ed448"
)

// Ed448 and X448 keys (RFC 8032, RFC 7748), which crypto/x509 does not read or write: their SPKI
// and PKCS#8 forms (RFC 8410), raw forms and JWKs.

// x448Public is an X448 public key; x448Key a private one.
type x448Public [56]byte

type x448Key struct {
	secret, public x448.Key
}

var (
	oidEd448 = asn1.ObjectIdentifier{1, 3, 101, 113}
	oidX448  = asn1.ObjectIdentifier{1, 3, 101, 111}
)

func newX448(secret []byte) (*x448Key, error) {
	if len(secret) != x448.Size {
		return nil, errUnsupportedKey
	}
	k := &x448Key{}
	copy(k.secret[:], secret)
	x448.KeyGen(&k.public, &k.secret)
	return k, nil
}

func x448KeyData(k *x448Key) *keyData { return &keyData{pub: x448Public(k.public), x448: k} }

// x448Shared is X448's shared secret; an all-zero one (a low-order point) fails, as OpenSSL's does.
func x448Shared(priv *x448Key, pub x448Public) ([]byte, error) {
	var out x448.Key
	p := x448.Key(pub)
	if !x448.Shared(&out, &priv.secret, &p) {
		return nil, errDeriveBits
	}
	return out[:], nil
}

func generate448(rnd io.Reader, typ string) (*keyData, error) {
	switch typ {
	case "ed448":
		_, p, err := ed448.GenerateKey(rnd)
		if err != nil {
			return nil, err
		}
		return privateKeyData(p), nil
	case "x448":
		secret := make([]byte, x448.Size)
		if _, err := io.ReadFull(rnd, secret); err != nil {
			return nil, err
		}
		k, err := newX448(secret)
		if err != nil {
			return nil, err
		}
		return x448KeyData(k), nil
	}
	return nil, errors.New("unsupported key type " + typ)
}

// cfrgRaw is a CFRG key of its raw bytes (node's initEDRaw): a public key, or a private one (the
// seed of an Edwards key, the scalar of a Montgomery one).
func cfrgRaw(name string, data []byte, public bool) (*keyData, error) {
	switch name {
	case "Ed25519":
		if public {
			return &keyData{pub: ed25519.PublicKey(append([]byte(nil), data...))}, nil
		}
		return privateKeyData(ed25519.NewKeyFromSeed(data)), nil
	case "Ed448":
		if public {
			return &keyData{pub: ed448.PublicKey(append([]byte(nil), data...))}, nil
		}
		return privateKeyData(ed448.NewKeyFromSeed(data)), nil
	case "X25519":
		if public {
			pub, err := ecdh.X25519().NewPublicKey(data)
			if err != nil {
				return nil, err
			}
			return &keyData{pub: pub}, nil
		}
		priv, err := ecdh.X25519().NewPrivateKey(data)
		if err != nil {
			return nil, err
		}
		return privateKeyData(priv), nil
	case "X448":
		if public {
			var p x448Public
			copy(p[:], data)
			return &keyData{pub: p}, nil
		}
		k, err := newX448(data)
		if err != nil {
			return nil, err
		}
		return x448KeyData(k), nil
	}
	return nil, errUnsupportedKey
}

type algIdent struct {
	Algorithm asn1.ObjectIdentifier
}

type spki448 struct {
	Algorithm algIdent
	PublicKey asn1.BitString
}

type pkcs8448 struct {
	Version    int
	Algorithm  algIdent
	PrivateKey []byte
}

// marshal448 is an Ed448 or X448 key's SPKI (public) or PKCS#8 (private) DER; ok false for any
// other key.
func marshal448(k *keyData, private bool) ([]byte, bool, error) {
	switch pub := k.pub.(type) {
	case ed448.PublicKey:
		if private {
			p, isPriv := k.priv.(ed448.PrivateKey)
			if !isPriv {
				return nil, true, errUnsupportedKey
			}
			inner, err := asn1.Marshal(p.Seed())
			if err != nil {
				return nil, true, err
			}
			der, err := asn1.Marshal(pkcs8448{Algorithm: algIdent{oidEd448}, PrivateKey: inner})
			return der, true, err
		}
		der, err := asn1.Marshal(spki448{algIdent{oidEd448}, asn1.BitString{Bytes: pub, BitLength: 8 * len(pub)}})
		return der, true, err
	case x448Public:
		if private {
			if k.x448 == nil {
				return nil, true, errUnsupportedKey
			}
			inner, err := asn1.Marshal(k.x448.secret[:])
			if err != nil {
				return nil, true, err
			}
			der, err := asn1.Marshal(pkcs8448{Algorithm: algIdent{oidX448}, PrivateKey: inner})
			return der, true, err
		}
		der, err := asn1.Marshal(spki448{algIdent{oidX448}, asn1.BitString{Bytes: pub[:], BitLength: 8 * len(pub)}})
		return der, true, err
	}
	return nil, false, nil
}

// parse448 reads an Ed448 or X448 SPKI or PKCS#8; ok false when the DER is neither.
func parse448(der []byte, typ string) (*keyData, bool) {
	switch typ {
	case "spki":
		var s spki448
		if rest, err := asn1.Unmarshal(der, &s); err != nil || len(rest) != 0 {
			return nil, false
		}
		switch {
		case s.Algorithm.Algorithm.Equal(oidEd448) && len(s.PublicKey.Bytes) == ed448.PublicKeySize:
			return &keyData{pub: ed448.PublicKey(s.PublicKey.Bytes)}, true
		case s.Algorithm.Algorithm.Equal(oidX448) && len(s.PublicKey.Bytes) == x448.Size:
			var p x448Public
			copy(p[:], s.PublicKey.Bytes)
			return &keyData{pub: p}, true
		}
	case "pkcs8":
		var p pkcs8448
		if rest, err := asn1.Unmarshal(der, &p); err != nil || len(rest) != 0 {
			return nil, false
		}
		var raw []byte
		if rest, err := asn1.Unmarshal(p.PrivateKey, &raw); err != nil || len(rest) != 0 {
			return nil, false
		}
		switch {
		case p.Algorithm.Algorithm.Equal(oidEd448) && len(raw) == ed448.SeedSize:
			return privateKeyData(ed448.NewKeyFromSeed(raw)), true
		case p.Algorithm.Algorithm.Equal(oidX448):
			k, err := newX448(raw)
			if err != nil {
				return nil, false
			}
			return x448KeyData(k), true
		}
	}
	return nil, false
}
