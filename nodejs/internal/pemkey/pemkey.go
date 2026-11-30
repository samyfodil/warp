// Package pemkey reads private keys as OpenSSL does for node: PEM or DER, in PKCS#1, PKCS#8 or
// SEC 1, encrypted with a passphrase the old way (a PEM Proc-Type header) or as PKCS#8's
// EncryptedPrivateKeyInfo (PBES2: PBKDF2 and AES or 3DES in CBC mode).
package pemkey

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"hash"
)

// ErrNoKey is no private key in the data. ErrPassphrase is an encrypted key without its
// passphrase, or with a wrong one. ErrUnsupported is an encryption this package does not read.
var (
	ErrNoKey       = errors.New("no private key")
	ErrPassphrase  = errors.New("bad decrypt")
	ErrUnsupported = errors.New("unsupported key encryption")
)

// Parse is the first private key in data: a PEM key block (decrypted with passphrase when it is
// encrypted), or failing PEM, DER.
func Parse(data, passphrase []byte) (crypto.PrivateKey, error) {
	rest := data
	sawPEM := false
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		sawPEM = true
		der := block.Bytes
		switch block.Type {
		case "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY":
			if block.Headers["Proc-Type"] != "" {
				if passphrase == nil {
					return nil, ErrPassphrase
				}
				var err error
				// OpenSSL's traditional encrypted PEM, which node still reads.
				if der, err = x509.DecryptPEMBlock(block, passphrase); err != nil {
					return nil, ErrPassphrase
				}
			}
			return ParseDER(der)
		case "ENCRYPTED PRIVATE KEY":
			if passphrase == nil {
				return nil, ErrPassphrase
			}
			plain, err := decryptPKCS8(der, passphrase)
			if err != nil {
				return nil, err
			}
			return ParseDER(plain)
		}
	}
	if sawPEM {
		return nil, ErrNoKey
	}
	return ParseDER(data)
}

// ParseDER is a DER private key: PKCS#8, PKCS#1 or SEC 1.
func ParseDER(der []byte) (crypto.PrivateKey, error) {
	if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(der); err == nil {
		return k, nil
	}
	return nil, ErrNoKey
}

var (
	oidPBES2      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidHMACSHA1   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHMACSHA224 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 8}
	oidHMACSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHMACSHA384 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 10}
	oidHMACSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
	oidAES128CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
	oidDESEDE3CBC = asn1.ObjectIdentifier{1, 2, 840, 113549, 3, 7}
)

type algorithm struct {
	OID    asn1.ObjectIdentifier
	Params asn1.RawValue `asn1:"optional"`
}

type encryptedPrivateKeyInfo struct {
	Algo algorithm
	Data []byte
}

type pbes2Params struct {
	KDF algorithm
	Enc algorithm
}

type pbkdf2Params struct {
	Salt      []byte
	Iter      int
	KeyLength int       `asn1:"optional"`
	PRF       algorithm `asn1:"optional"`
}

// decryptPKCS8 is an EncryptedPrivateKeyInfo's PrivateKeyInfo.
func decryptPKCS8(der, passphrase []byte) ([]byte, error) {
	var info encryptedPrivateKeyInfo
	if _, err := asn1.Unmarshal(der, &info); err != nil {
		return nil, ErrNoKey
	}
	if !info.Algo.OID.Equal(oidPBES2) {
		return nil, ErrUnsupported
	}
	var params pbes2Params
	if _, err := asn1.Unmarshal(info.Algo.Params.FullBytes, &params); err != nil || !params.KDF.OID.Equal(oidPBKDF2) {
		return nil, ErrUnsupported
	}
	var kdf pbkdf2Params
	if _, err := asn1.Unmarshal(params.KDF.Params.FullBytes, &kdf); err != nil {
		return nil, ErrUnsupported
	}
	prf := func() hash.Hash { return sha1.New() }
	switch {
	case kdf.PRF.OID == nil, kdf.PRF.OID.Equal(oidHMACSHA1):
	case kdf.PRF.OID.Equal(oidHMACSHA224):
		prf = sha256.New224
	case kdf.PRF.OID.Equal(oidHMACSHA256):
		prf = sha256.New
	case kdf.PRF.OID.Equal(oidHMACSHA384):
		prf = sha512.New384
	case kdf.PRF.OID.Equal(oidHMACSHA512):
		prf = sha512.New
	default:
		return nil, ErrUnsupported
	}
	var keyLen int
	var newBlock func([]byte) (cipher.Block, error)
	switch {
	case params.Enc.OID.Equal(oidAES128CBC):
		keyLen, newBlock = 16, aes.NewCipher
	case params.Enc.OID.Equal(oidAES192CBC):
		keyLen, newBlock = 24, aes.NewCipher
	case params.Enc.OID.Equal(oidAES256CBC):
		keyLen, newBlock = 32, aes.NewCipher
	case params.Enc.OID.Equal(oidDESEDE3CBC):
		keyLen, newBlock = 24, des.NewTripleDESCipher
	default:
		return nil, ErrUnsupported
	}
	var iv []byte
	if _, err := asn1.Unmarshal(params.Enc.Params.FullBytes, &iv); err != nil {
		return nil, ErrUnsupported
	}
	key, err := pbkdf2.Key(prf, string(passphrase), kdf.Salt, kdf.Iter, keyLen)
	if err != nil {
		return nil, ErrUnsupported
	}
	block, err := newBlock(key)
	if err != nil || len(iv) != block.BlockSize() || len(info.Data)%block.BlockSize() != 0 || len(info.Data) == 0 {
		return nil, ErrPassphrase
	}
	plain := make([]byte, len(info.Data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, info.Data)
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > block.BlockSize() || pad > len(plain) {
		return nil, ErrPassphrase
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return nil, ErrPassphrase
		}
	}
	return plain[:len(plain)-pad], nil
}
