package ossl

import (
	"crypto"
	"slices"
	"strings"
)

// ReadPrivateKey is PEM_read_bio_PrivateKey with node's PasswordCallback giving pass, nil for none,
// on a thread whose error queue held nothing, with the legacy provider loaded or not: the first
// private key of data's PEM blocks, or the errors it left.
func ReadPrivateKey(data, pass []byte, legacy bool) (crypto.PrivateKey, error) {
	q := Queue{Legacy: legacy}
	k, ok := q.ReadPrivateKey(data, pass)
	switch {
	case k != nil:
		return k, nil
	case ok:
		return nil, errNoDecoder
	}
	return nil, errorOf(q.Errors())
}

// ReadPrivateKey is PEM_read_bio_PrivateKey (pem_read_bio_key) on a thread whose error queue is q:
// OpenSSL's decoders on one block after another, then its legacy reader on the first block named
// for a private key. ok is whether it read a key, which is nil when Go has no type for it.
//
// The errors it leaves are the queue's, which hold what earlier calls left: what it pops to the
// marks it sets reaches below them when asn1_d2i_read_bio drops a mark of its callers', as it does
// for DER whose header announces more than there is.
func (q *Queue) ReadPrivateKey(data, pass []byte) (k crypto.PrivateKey, ok bool) {
	pw := passphrase{pass: pass}
	q.SetMark()
	if k, ok = q.decodePrivateKey(data, pw); !ok {
		k, ok = q.legacyPrivateKey(data, pass)
	}
	if ok {
		q.PopToMark()
	} else {
		q.ClearLastMark()
	}
	return k, ok
}

// A passphrase is how a decoder context gets a passphrase: node's PasswordCallback giving pass, nil
// for none, or with noCallback, no callback at all.
type passphrase struct {
	pass       []byte
	noCallback bool
}

// get is the passphrase, or the errors raised failing to get one.
func (pw passphrase) get() ([]byte, error) {
	if pw.noCallback {
		return nil, errNoCallback
	}
	if p := password(pw.pass); p != nil {
		return p, nil
	}
	// pem_read_bio_key's wrapper of node's callback raises its failure, and the decoders' wrapper
	// of that raises it again.
	return nil, errCancelledTwice
}

// errNoCallback is ossl_pw_get_passphrase with no way to get one.
var errNoCallback = libError(LibCrypto, "passed invalid argument")

// decodePrivateKey is pem_read_bio_key_decoder: the decoders on each block in turn, until they
// construct a key or fail on a block with an error other than ERR_R_UNSUPPORTED first on the queue.
func (q *Queue) decodePrivateKey(data []byte, pw passphrase) (crypto.PrivateKey, bool) {
	r := &PEMReader{in: data, Legacy: q.Legacy}
	q.SetMark()
	for {
		pos := len(r.in)
		res := q.fromBIO(r, pw)
		if res.ok {
			q.PopToMark()
			return res.key, true
		}
		if len(r.in) == 0 || len(r.in) >= pos || q.peek()&reasonMask != commonReasons["unsupported"] {
			q.ClearLastMark()
			return nil, false
		}
		q.PopToMark()
		q.SetMark()
	}
}

const reasonMask = 0x7fffff

// A decodeResult is what a decoder's decode function did: ok false is a fatal failure; constructed
// is whether a key was constructed from what it read (key, nil when Go has no type for it); next is
// whether it passed what it read on to the next decoders.
type decodeResult struct {
	ok, constructed, next bool
	key                   crypto.PrivateKey
}

// fromBIO is OSSL_DECODER_from_bio for the decoder context of PEM_read_bio_PrivateKey, which takes
// PEM and wants a key pair, at the next PEM block of r. It is ok only when it constructs a key.
func (q *Queue) fromBIO(r *PEMReader, pw passphrase) decodeResult {
	last := q.peekLast()
	// decoder_process from the start: pem2der is the one decoder that takes PEM.
	q.SetMark()
	res := q.pem2der(r, pw)
	if !res.ok || res.constructed {
		q.ClearLastMark()
	} else {
		q.PopToMark()
	}
	return q.fromEnd(res, last)
}

// fromDER is OSSL_DECODER_from_data for a decoder context that takes DER of the input structure
// ("" for any) and wants a key pair, whose decoders are stack. It is ok only when it constructs a
// key.
func (q *Queue) fromDER(stack []keyDecoder, structure string, der []byte, pw passphrase) decodeResult {
	last := q.peekLast()
	return q.fromEnd(q.derProcess(stack, "", "", der, pw, structure), last)
}

// fromEnd is the end of OSSL_DECODER_from_bio, after the decoders did res with last the newest
// error before them: unless they constructed a key it fails, with "unsupported" when they raised
// nothing they left.
func (q *Queue) fromEnd(res decodeResult, last uint32) decodeResult {
	if !res.constructed {
		if q.peekLast() == last || q.Len() == 0 {
			q.raise(errNoDecoder)
		}
		res.ok = false
	}
	return res
}

// pem2der is pem2der_decode: the next PEM block, decrypted by its headers, passed on as DER of the
// data type and structure its name gives.
func (q *Queue) pem2der(r *PEMReader, pw passphrase) decodeResult {
	b, err := r.Read()
	if err != nil {
		q.raise(err)
		return decodeResult{ok: true}
	}
	// "Proc-Type:" is the shortest header PEM_get_EVP_CIPHER_INFO takes.
	if len(b.Header) > 10 {
		p, perr := pw.get()
		if err := b.decrypt(p, perr, r.Legacy); err != nil {
			q.raise(err)
			return decodeResult{}
		}
	}
	n, ok := pemDataNames[b.Name]
	if !ok {
		return decodeResult{ok: true}
	}
	res := q.derProcess(keyDecoders, n.typ, n.structure, b.Data, pw, "")
	res.next = true
	return res
}

// pemDataNames are the data types and structures pem2der gives the blocks it knows by name.
var pemDataNames = map[string]struct{ typ, structure string }{
	"ENCRYPTED PRIVATE KEY": {"", "EncryptedPrivateKeyInfo"},
	"PRIVATE KEY":           {"", "PrivateKeyInfo"},
	"PUBLIC KEY":            {"", "SubjectPublicKeyInfo"},
	"DH PARAMETERS":         {"DH", "type-specific"},
	"X9.42 DH PARAMETERS":   {"DHX", "type-specific"},
	"DSA PRIVATE KEY":       {"DSA", "type-specific"},
	"DSA PUBLIC KEY":        {"DSA", "type-specific"},
	"DSA PARAMETERS":        {"DSA", "type-specific"},
	"EC PRIVATE KEY":        {"EC", "type-specific"},
	"EC PARAMETERS":         {"EC", "type-specific"},
	"RSA PRIVATE KEY":       {"RSA", "type-specific"},
	"RSA PUBLIC KEY":        {"RSA", "type-specific"},
	"CERTIFICATE":           {"", "Certificate"},
	"TRUSTED CERTIFICATE":   {"", "Certificate"},
	"X509 CERTIFICATE":      {"", "Certificate"},
	"X509 CRL":              {"", "CertificateList"},
}

// derProcess is decoder_process on DER, with the data type and structure a decoder passed it on with
// (empty for none): each decoder of stack that takes them, last first, until one fails, constructs
// a key or passes data on. What it raises is popped unless it fails. check is the input structure
// the context's user asked for, which OpenSSL 3.0 checks against the first decoder it considers
// only (flag_input_structure_checked), "" for none.
func (q *Queue) derProcess(stack []keyDecoder, typ, structure string, der []byte, pw passphrase, check string) decodeResult {
	// The data type is enough to find the next decoders by.
	if typ != "" && strings.EqualFold(structure, "type-specific") {
		structure = ""
	}
	var res decodeResult
	for i, d := range slices.Backward(stack) {
		if typ != "" && d.name != typ || structure != "" && !strings.EqualFold(structure, d.structure) {
			continue
		}
		if check != "" {
			want := check
			check = ""
			if !strings.EqualFold(want, d.structure) {
				continue
			}
		}
		q.SetMark()
		// The next decoders are those below this one on the stack.
		res = q.decode(stack[:i], d, der, pw)
		if !res.ok || res.constructed {
			q.ClearLastMark()
			break
		}
		q.PopToMark()
		if res.next {
			break
		}
	}
	return res
}

// A keyDecoder is a decoder of the default provider that takes DER, as a decoder context for a key
// pair has it: its name (the key type, or DER for one that passes DER on) and input structure.
type keyDecoder struct{ name, structure string }

// keyDecoders are the decoders a key pair's decoder context has, of der2key's those that read a
// private key, in the order of the context's stack, which decoder_process tries last first: a key
// type's own structures before its PrivateKeyInfo, whose failure on them raises three errors that
// cost the oldest of a full queue. The order of the key types, by the numbers of their names, shows
// nowhere: der2key raises nothing for a PrivateKeyInfo of another type.
var keyDecoders = []keyDecoder{
	{"DH", "PrivateKeyInfo"}, {"DHX", "PrivateKeyInfo"},
	{"DSA", "PrivateKeyInfo"}, {"DSA", "type-specific"}, {"DSA", "dsa"},
	{"EC", "PrivateKeyInfo"}, {"EC", "type-specific"}, {"EC", "ec"},
	{"ED25519", "PrivateKeyInfo"}, {"ED448", "PrivateKeyInfo"}, {"X25519", "PrivateKeyInfo"},
	{"X448", "PrivateKeyInfo"}, {"SM2", "PrivateKeyInfo"},
	{"RSA", "PrivateKeyInfo"}, {"RSA", "type-specific"}, {"RSA", "rsa"}, {"RSA-PSS", "PrivateKeyInfo"},
	{"DER", "SubjectPublicKeyInfo"}, {"DER", "EncryptedPrivateKeyInfo"},
}

// typeDecoders are the decoders of a context for keys of type typ: its own, and those that pass DER
// on. None when OpenSSL has no key type typ.
func typeDecoders(typ string) []keyDecoder {
	var stack []keyDecoder
	for _, d := range keyDecoders {
		if d.name == typ {
			stack = append(stack, d)
		}
	}
	if stack == nil {
		return nil
	}
	for _, d := range keyDecoders {
		if d.name == "DER" {
			stack = append(stack, d)
		}
	}
	return stack
}

// decode is d's decode function on der, with next the decoders it passes data on to.
func (q *Queue) decode(next []keyDecoder, d keyDecoder, der []byte, pw passphrase) decodeResult {
	switch {
	case d.name != "DER" && d.structure == "PrivateKeyInfo":
		return q.der2key(der, func(in []byte) (crypto.PrivateKey, error) { return pkiKey(d.name, in) })
	case d.name != "DER":
		return q.der2key(der, func(in []byte) (crypto.PrivateKey, error) { return typeSpecificKey(d.name, in) })
	case d.structure == "SubjectPublicKeyInfo":
		return q.spki2typespki(next, der, pw)
	}
	return q.epki2pki(next, der, pw)
}

// pkiKey is der2key_decode_p8 for key type typ: the key of a PrivateKeyInfo of the type.
func pkiKey(typ string, in []byte) (crypto.PrivateKey, error) {
	info, err := Decode(in, pkcs8Item)
	if err != nil {
		return nil, err
	}
	alg := algName(string(info.Fields[1].Fields[0].Bytes))
	// SM2 keys are EC keys on the SM2 curve. ec_check lets the EC decoders take them too, and the
	// SM2 ones no other.
	if alg != typ && (typ != "SM2" || alg != "EC") {
		return nil, &Error{}
	}
	if typ == "SM2" && !sm2Curve(info.Fields[1]) {
		return nil, errKeyRejected
	}
	return infoKey(info)
}

// typeSpecificKey is the key type's own d2i of a private key.
func typeSpecificKey(typ string, in []byte) (crypto.PrivateKey, error) {
	switch typ {
	case "RSA":
		return rsaKey(in)
	case "EC":
		return asPrivateKey(ecKey(in, nil))
	}
	return dsaTypeKey(in)
}

// errKeyRejected is a key a decoder reads and its check_key turns down, raising nothing.
var errKeyRejected = &Error{}

// der2key is der2key_decode, which reads a private key from the DER with d2i: a key it constructs
// (none when d2i fails or its key is rejected), the errors raised popped.
func (q *Queue) der2key(der []byte, d2i func([]byte) (crypto.PrivateKey, error)) decodeResult {
	in := q.readBIO(der, 0)
	if in == nil {
		return decodeResult{ok: true}
	}
	q.SetMark()
	k, err := d2i(in)
	if err != nil && err != errNoGoKey && err != errKeyRejected {
		q.raise(err)
		q.ClearLastMark()
		return decodeResult{ok: true}
	}
	q.PopToMark()
	if err == errKeyRejected {
		return decodeResult{ok: true}
	}
	return decodeResult{ok: true, constructed: true, next: true, key: k}
}

// spki2typespki is spki2typespki_decode: a SubjectPublicKeyInfo passed on with its key type, which
// none of a key pair's decoders take.
func (q *Queue) spki2typespki(next []keyDecoder, der []byte, pw passphrase) decodeResult {
	in := q.readBIO(der, 0)
	if in == nil {
		return decodeResult{ok: true}
	}
	v, err := Decode(in, spkiItem)
	if err != nil {
		q.raise(err)
		return decodeResult{ok: true}
	}
	typ := algName(string(v.Fields[0].Fields[0].Bytes))
	if typ == "EC" && sm2Curve(v.Fields[0]) {
		typ = "SM2"
	}
	res := q.derProcess(next, typ, "SubjectPublicKeyInfo", in, pw, "")
	res.next = true
	return res
}

// epki2pki is epki2pki_decode: an EncryptedPrivateKeyInfo decrypted, and passed on as a
// PrivateKeyInfo of its key type; DER that is not one passes on as it is.
func (q *Queue) epki2pki(next []keyDecoder, der []byte, pw passphrase) decodeResult {
	in := q.readBIO(der, 0)
	if in == nil {
		return decodeResult{ok: true}
	}
	ok := true
	q.SetMark()
	if sig, err := Decode(in, sigItem); err == nil {
		q.ClearLastMark()
		if p, err := pw.get(); p == nil {
			q.raise(raise(err, LibProv, "unable to get passphrase"))
			ok = false
		} else if plain, err := Decrypt(sig.Fields[0], p, sig.Fields[1].Bytes, q.Legacy); err != nil {
			q.raise(err)
			ok = false
		} else {
			in = plain
		}
	} else {
		q.raise(err)
		q.PopToMark()
	}
	q.SetMark()
	info, err := Decode(in, pkcs8Item)
	q.raise(err)
	q.PopToMark()
	if err != nil {
		return decodeResult{ok: ok}
	}
	res := q.derProcess(next, algName(string(info.Fields[1].Fields[0].Bytes)), "PrivateKeyInfo", in, pw, "")
	res.next = true
	return res
}

// algName is the key type an algorithm OID names, as the decoders are named; "?" for none.
func algName(oid string) string {
	switch oid {
	case oidRSA:
		return "RSA"
	case oidRSAPSS:
		return "RSA-PSS"
	case oidEC:
		return "EC"
	case oidDSA:
		return "DSA"
	case oidDH:
		return "DH"
	case oidDHX:
		return "DHX"
	case oidEd25519:
		return "ED25519"
	case oidEd448:
		return "ED448"
	case oidX25519:
		return "X25519"
	case oidX448:
		return "X448"
	}
	return "?"
}

// sm2Curve is whether an EC key's AlgorithmIdentifier names the SM2 curve.
func sm2Curve(alg *Value) bool {
	if len(alg.Fields) < 2 || alg.Fields[1] == nil {
		return false
	}
	switch p := alg.Fields[1]; p.Tag {
	case tagOID:
		return string(p.Bytes) == oidSM2Curve
	case tagSequence:
		// ossl_x509_algor_is_sm2: explicit parameters that are the SM2 curve's.
		v, err := Decode(p.DER, ecpkParametersItem)
		if err != nil {
			return false
		}
		g, err := ecGroupOf(v)
		return err == nil && g.SM2()
	}
	return false
}

// legacyPrivateKey is pem_read_bio_key_legacy: the key of the first block named for one. What its
// PEM read raises is popped.
func (q *Queue) legacyPrivateKey(data, pass []byte) (crypto.PrivateKey, bool) {
	q.SetMark()
	b, err := (&PEMReader{in: data, Legacy: q.Legacy}).readBytes(isLegacyName, password(pass), errCancelled)
	if err != nil {
		q.raise(err)
		q.PopToMark()
		return nil, false
	}
	q.ClearLastMark()
	k, ok := q.legacyBlockKey(b, pass)
	// Some error is reported.
	if !ok && q.Len() == 0 {
		q.Raise(Raised{LibPEM, "ASN1 lib"})
	}
	return k, ok
}

// legacyBlockKey is the key pem_read_bio_key_legacy reads from the block b: a PrivateKeyInfo, an
// EncryptedPrivateKeyInfo, or a key type's own structure.
func (q *Queue) legacyBlockKey(b *PEM, pass []byte) (crypto.PrivateKey, bool) {
	var info *Value
	switch b.Name {
	case "PRIVATE KEY":
		var err error
		if info, err = Decode(b.Data, pkcs8Item); err != nil {
			q.raise(err)
			return nil, false
		}
	case "ENCRYPTED PRIVATE KEY":
		sig, err := Decode(b.Data, sigItem)
		if err != nil {
			q.raise(err)
			return nil, false
		}
		p := password(pass)
		if p == nil {
			q.raise(raise(errCancelled, LibPEM, "bad password read"))
			return nil, false
		}
		plain, err := Decrypt(sig.Fields[0], p, sig.Fields[1].Bytes, q.Legacy)
		if err != nil {
			q.raise(err)
			return nil, false
		}
		if info, err = Decode(plain, pkcs8Item); err != nil {
			q.raise(raise(err, LibPKCS12, "decode error"))
			return nil, false
		}
	default:
		return q.legacyKey(strings.ToUpper(strings.TrimSuffix(b.Name, " PRIVATE KEY")), b.Data)
	}
	return q.infoKey(info)
}

// infoKey is evp_pkcs82pkey_legacy on the queue.
func (q *Queue) infoKey(info *Value) (crypto.PrivateKey, bool) {
	k, err := infoKey(info)
	if err != nil && err != errNoGoKey {
		q.raise(err)
		return nil, false
	}
	return k, true
}

// legacyKey is ossl_d2i_PrivateKey_legacy: the type's own structure, failing that a PrivateKeyInfo
// of the type, whose key pops the errors of the first.
func (q *Queue) legacyKey(typ string, der []byte) (crypto.PrivateKey, bool) {
	q.SetMark()
	k, err := typeKey(typ, der)
	if err == nil || err == errNoGoKey {
		q.ClearLastMark()
		return k, true
	}
	q.raise(err)
	info, err := Decode(der, pkcs8Item)
	if err != nil {
		q.raise(err)
		q.ClearLastMark()
		return nil, false
	}
	k, ok := q.infoKey(info)
	if !ok {
		q.ClearLastMark()
		return nil, false
	}
	q.PopToMark()
	if algName(string(info.Fields[1].Fields[0].Bytes)) != typ {
		return nil, false
	}
	return k, true
}
