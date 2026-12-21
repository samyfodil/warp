package ossl

import "crypto"

// ParsePrivateKey is ncrypto's TryParsePrivateKey for DER of type typ (pkcs1, pkcs8 or sec1), with
// node's PasswordCallback giving pass, nil for none, on a thread whose error queue is q:
// d2i_PrivateKey_bio, or for pkcs8 d2i_PKCS8PrivateKey_bio of an EncryptedPrivateKeyInfo and
// d2i_PKCS8_PRIV_KEY_INFO_bio and EVP_PKCS82PKEY of a PrivateKeyInfo. ok is whether it read a key,
// which is nil when Go has no type for it; what node makes of the errors it left is the caller's.
func (q *Queue) ParsePrivateKey(data []byte, typ string, pass []byte) (crypto.PrivateKey, bool) {
	switch typ {
	case "pkcs1", "sec1":
		der := q.readBIO(data, 0)
		if der == nil {
			return nil, false
		}
		return q.autoPrivateKey(der)
	case "pkcs8":
		if IsEncryptedPrivateKeyInfo(data) {
			return q.readEncryptedPKCS8(data, pass)
		}
		return q.readPKCS8(data)
	}
	return nil, false
}

// readPKCS8 is d2i_PKCS8_PRIV_KEY_INFO_bio and EVP_PKCS82PKEY: the key of the PrivateKeyInfo data
// starts with.
func (q *Queue) readPKCS8(data []byte) (crypto.PrivateKey, bool) {
	der := q.readBIO(data, 0)
	if der == nil {
		return nil, false
	}
	info, err := Decode(der, pkcs8Item)
	if err != nil {
		q.raise(err)
		return nil, false
	}
	return q.pkcs82pkey(info)
}

// readEncryptedPKCS8 is d2i_PKCS8PrivateKey_bio: the key of the EncryptedPrivateKeyInfo data starts
// with, decrypted with the passphrase node's PasswordCallback gives for pass.
func (q *Queue) readEncryptedPKCS8(data, pass []byte) (crypto.PrivateKey, bool) {
	der := q.readBIO(data, 0)
	if der == nil {
		return nil, false
	}
	sig, err := Decode(der, sigItem)
	if err != nil {
		q.raise(err)
		return nil, false
	}
	p := password(pass)
	if p == nil {
		q.Raise(Raised{LibPEM, "bad password read"})
		return nil, false
	}
	plain, err := Decrypt(sig.Fields[0], p, sig.Fields[1].Bytes, q.Legacy)
	if err != nil {
		q.raise(err)
		return nil, false
	}
	info, err := Decode(plain, pkcs8Item)
	if err != nil {
		q.raise(raise(err, LibPKCS12, "decode error"))
		return nil, false
	}
	return q.pkcs82pkey(info)
}

// pkcs82pkey is EVP_PKCS82PKEY: the key the decoders of the PrivateKeyInfo's key type read from it,
// failing that (with their "unsupported") the one evp_pkcs82pkey_legacy reads. OpenSSL re-encodes
// the PrivateKeyInfo for its decoders; they read it as it was read here, which differs only for
// input that is BER rather than DER.
func (q *Queue) pkcs82pkey(info *Value) (crypto.PrivateKey, bool) {
	stack := typeDecoders(algName(string(info.Fields[1].Fields[0].Bytes)))
	if stack != nil {
		if res := q.fromDER(stack, "PrivateKeyInfo", info.DER, passphrase{noCallback: true}); res.ok {
			return res.key, true
		}
	}
	return q.infoKey(info)
}

// autoPrivateKey is d2i_AutoPrivateKey: the key the decoders of its three passes read (for the
// structures type-specific, PrivateKeyInfo and any), failing that the one
// d2i_AutoPrivateKey_legacy reads.
func (q *Queue) autoPrivateKey(der []byte) (crypto.PrivateKey, bool) {
	for _, structure := range []string{"type-specific", "PrivateKeyInfo", ""} {
		if res := q.fromDER(keyDecoders, structure, der, passphrase{noCallback: true}); res.ok {
			return res.key, true
		}
	}
	return q.autoPrivateKeyLegacy(der)
}

// autoPrivateKeyLegacy is d2i_AutoPrivateKey_legacy: by the number of elements of the SEQUENCE der
// is, a DSA, EC or (by default) RSA key of its own structure or a PrivateKeyInfo.
func (q *Queue) autoPrivateKeyLegacy(der []byte) (crypto.PrivateKey, bool) {
	n := -1
	if v, err := Decode(der, seqOf(anyItem)); err != nil {
		q.raise(err)
	} else {
		n = len(v.Items)
	}
	typ := "RSA"
	switch n {
	case 6:
		typ = "DSA"
	case 4:
		typ = "EC"
	case 3:
		info, err := Decode(der, pkcs8Item)
		if err != nil {
			q.raise(raise(err, LibASN1, "unsupported public key type"))
			return nil, false
		}
		return q.infoKey(info)
	}
	return q.legacyKey(typ, der)
}

// asn1Sequence is ncrypto's IsASN1Sequence: whether data starts with a SEQUENCE's header, and
// where its content starts and how much of it data has.
func asn1Sequence(data []byte) (offset, size int, ok bool) {
	if len(data) < 2 || data[0] != 0x30 {
		return 0, 0, false
	}
	if data[1]&0x80 == 0 {
		return 2, min(len(data)-2, int(data[1])), true
	}
	n := int(data[1] &^ 0x80)
	if n+2 > len(data) || n > 8 {
		return 0, 0, false
	}
	var length uint64
	for _, b := range data[2 : 2+n] {
		length = length<<8 | uint64(b)
	}
	return 2 + n, int(min(uint64(len(data)-2-n), length)), true
}

// IsRSAPrivateKey is ncrypto's EVPKeyPointer::IsRSAPrivateKey: whether data, an RSAPrivateKey or an
// RSAPublicKey, is the private key, whose SEQUENCE starts with a one byte INTEGER of 0 or 1.
func IsRSAPrivateKey(data []byte) bool {
	off, n, ok := asn1Sequence(data)
	return ok && n >= 3 && data[off] == 2 && data[off+1] == 1 && data[off+2]&0xfe == 0
}

// IsEncryptedPrivateKeyInfo is ncrypto's IsEncryptedPrivateKeyInfo: whether data, a PrivateKeyInfo
// or an EncryptedPrivateKeyInfo, is the latter, whose SEQUENCE does not start with an INTEGER.
func IsEncryptedPrivateKeyInfo(data []byte) bool {
	off, n, ok := asn1Sequence(data)
	return ok && n >= 1 && data[off] != 2
}
