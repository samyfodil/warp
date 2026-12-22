package crypto

import (
	"io"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
)

// SubtleCrypto's methods, as webcrypto.js has them: the arguments converted in order, the algorithm
// normalized, then the algorithm's module.

var argNames = []string{"1st argument", "2nd argument", "3rd argument", "4th argument", "5th argument", "6th argument", "7th argument"}

func opPrefix(method string) string { return "Failed to execute '" + method + "' on 'SubtleCrypto'" }

func ctx(prefix string, i int) idlOpts { return idlOpts{prefix: prefix, context: argNames[i]} }

func (w *webCrypto) digest(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("digest")
	if err := w.requiredArguments(len(call.Arguments), 2, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	data, err := w.bufferSource(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "digest")
	if err != nil {
		return js.Value{}, err
	}
	if err := w.validateMaxBufferLength(data, "data"); err != nil {
		return js.Value{}, err
	}
	d := webDigest(alg.name)
	if d == nil {
		return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
	}
	return w.digestJob(func() ([]byte, error) {
		h := d.new()
		h.Write(data)
		return h.Sum(nil), nil
	})
}

func (w *webCrypto) generateKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("generateKey")
	if err := w.requiredArguments(len(call.Arguments), 3, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	extractable := call.Argument(1).ToBoolean()
	usages, err := w.keyUsageSeq(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "generateKey")
	if err != nil {
		return js.Value{}, err
	}
	var gen *keyGen
	switch alg.name {
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		gen, err = w.rsaGenerateKey(alg, extractable, usages)
	case "Ed25519", "Ed448", "X25519", "X448":
		gen, err = w.cfrgGenerateKey(alg, extractable, usages)
	case "ECDSA", "ECDH":
		gen, err = w.ecGenerateKey(alg, extractable, usages)
	case "HMAC":
		gen, err = w.hmacGenerateKey(alg, extractable, usages)
	case "AES-CTR", "AES-CBC", "AES-GCM", "AES-KW":
		gen, err = w.aesGenerateKey(alg, extractable, usages)
	default:
		return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
	}
	if err != nil {
		return js.Value{}, err
	}
	var key *keyData
	return w.jobWith(func() ([]byte, error) {
		var gerr error
		key, gerr = gen.generate()
		return nil, gerr
	}, func([]byte) (js.Value, error) {
		res, err := gen.make(key)
		if err != nil {
			return js.Value{}, err
		}
		if gen.pair {
			priv, err := res.Get("privateKey")
			if err != nil {
				return js.Value{}, err
			}
			pk, err := w.keyOf(priv)
			if err != nil {
				return js.Value{}, err
			}
			if len(pk.usages) == 0 {
				return js.Value{}, w.domException("Usages cannot be empty when creating a key.", "SyntaxError", js.Value{})
			}
			return res, nil
		}
		k, err := w.keyOf(res)
		if err != nil {
			return js.Value{}, err
		}
		if (k.typ == "secret" || k.typ == "private") && len(k.usages) == 0 {
			return js.Value{}, w.domException("Usages cannot be empty when creating a key.", "SyntaxError", js.Value{})
		}
		return res, nil
	}, gen.failed)
}

// deriveLength is deriveBits' length argument: null when absent or null, else an unsigned long.
func (w *webCrypto) deriveLength(v js.Value, o idlOpts) (*float64, error) {
	if v.IsNullish() {
		return nil, nil
	}
	n, err := w.integer(v, 32, o)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (w *webCrypto) deriveBits(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("deriveBits")
	if err := w.requiredArguments(len(call.Arguments), 2, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	baseKeyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	length, err := w.deriveLength(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "deriveBits")
	if err != nil {
		return js.Value{}, err
	}
	baseKey, err := w.keyOf(baseKeyV)
	if err != nil {
		return js.Value{}, err
	}
	if !baseKey.has("deriveBits") {
		return js.Value{}, w.domException("baseKey does not have deriveBits usage", "InvalidAccessError", js.Value{})
	}
	if baseKey.alg.name != alg.name {
		return js.Value{}, w.domException("Key algorithm mismatch", "InvalidAccessError", js.Value{})
	}
	return w.derive(alg, baseKey, length)
}

// derive runs deriveBits' algorithm: a promise for an ArrayBuffer.
func (w *webCrypto) derive(alg *algorithm, baseKey *cryptoKey, length *float64) (js.Value, error) {
	switch alg.name {
	case "X25519", "X448", "ECDH":
		return w.ecdhDeriveBits(alg, baseKey, length)
	case "HKDF":
		return w.hkdfDeriveBits(alg, baseKey, length)
	case "PBKDF2":
		return w.pbkdf2DeriveBits(alg, baseKey, length)
	}
	return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
}

// keyLength is node's getKeyLength of a derived key's algorithm: nil for HKDF and PBKDF2.
func (w *webCrypto) keyLength(alg *algorithm) (*float64, error) {
	switch alg.name {
	case "AES-CTR", "AES-CBC", "AES-GCM", "AES-KW":
		l, _ := alg.num("length")
		if l != 128 && l != 192 && l != 256 {
			return nil, w.domException("Invalid key length", "OperationError", js.Value{})
		}
		return &l, nil
	case "HMAC":
		l, ok := alg.num("length")
		if !ok {
			b := float64(blockSize(alg.hashName()))
			return &b, nil
		}
		if l != 0 {
			return &l, nil
		}
		return nil, w.domException("Invalid key length", "OperationError", js.Value{})
	}
	return nil, nil
}

func (a *algorithm) hashName() string {
	if a.hash == nil {
		return ""
	}
	return a.hash.name
}

func (w *webCrypto) deriveKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("deriveKey")
	if err := w.requiredArguments(len(call.Arguments), 5, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	baseKeyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	derivedV, err := w.algorithmIdentifier(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	extractable := call.Argument(3).ToBoolean()
	usages, err := w.keyUsageSeq(call.Argument(4), ctx(prefix, 4))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "deriveBits")
	if err != nil {
		return js.Value{}, err
	}
	derived, err := w.normalize(derivedV, "importKey")
	if err != nil {
		return js.Value{}, err
	}
	baseKey, err := w.keyOf(baseKeyV)
	if err != nil {
		return js.Value{}, err
	}
	if !baseKey.has("deriveKey") {
		return js.Value{}, w.domException("baseKey does not have deriveKey usage", "InvalidAccessError", js.Value{})
	}
	if baseKey.alg.name != alg.name {
		return js.Value{}, w.domException("Key algorithm mismatch", "InvalidAccessError", js.Value{})
	}
	lengthAlg, err := w.normalize(call.Argument(2), "get key length")
	if err != nil {
		return js.Value{}, err
	}
	length, err := w.keyLength(lengthAlg)
	if err != nil {
		return js.Value{}, err
	}
	switch alg.name {
	case "X25519", "X448", "ECDH", "HKDF", "PBKDF2":
	default:
		return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
	}
	bitsP, err := w.derive(alg, baseKey, length)
	if err != nil {
		return js.Value{}, err
	}
	return w.then(bitsP, func(bits js.Value) (js.Value, error) {
		raw, err := w.b.bytesOf(bits)
		if err != nil {
			return js.Value{}, err
		}
		return w.importDispatch("raw", raw, nil, derived, extractable, usages)
	})
}

// then is p.then(f) over a Go f: the promise of its result, rejected with what it throws.
func (w *webCrypto) then(p js.Value, f func(js.Value) (js.Value, error)) (js.Value, error) {
	fn, err := w.r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		return f(call.Argument(0))
	})
	if err != nil {
		return js.Value{}, err
	}
	return w.r.PromiseThen(p, fn, js.Value{})
}

func (w *webCrypto) exportKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("exportKey")
	if err := w.requiredArguments(len(call.Arguments), 2, prefix); err != nil {
		return js.Value{}, err
	}
	format, err := w.enum(call.Argument(0), "KeyFormat", keyFormats, ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	keyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	key, err := w.keyOf(keyV)
	if err != nil {
		return js.Value{}, err
	}
	if !key.extractable {
		return js.Value{}, w.domException("key is not extractable", "InvalidAccessException", js.Value{})
	}
	return w.export(format, key)
}

// export is exportKey's format switch: a promise, or (raw secret and jwk) a value.
func (w *webCrypto) export(format string, key *cryptoKey) (js.Value, error) {
	switch format {
	case "spki":
		return w.exportSpki(key)
	case "pkcs8":
		return w.exportPkcs8(key)
	case "jwk":
		return w.exportJwk(key)
	case "raw":
		return w.exportRaw(key)
	}
	return js.Value{}, w.domException("Export format is unsupported", "NotSupportedError", js.Value{})
}

func (w *webCrypto) importKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("importKey")
	if err := w.requiredArguments(len(call.Arguments), 4, prefix); err != nil {
		return js.Value{}, err
	}
	format, err := w.enum(call.Argument(0), "KeyFormat", keyFormats, ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	var raw []byte
	var jwk map[string]any
	if format == "jwk" {
		if jwk, err = w.convert(dictionaries["JsonWebKey"], call.Argument(1), ctx(prefix, 1)); err != nil {
			return js.Value{}, err
		}
	} else if raw, err = w.bufferSource(call.Argument(1), ctx(prefix, 1)); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	extractable := call.Argument(3).ToBoolean()
	usages, err := w.keyUsageSeq(call.Argument(4), ctx(prefix, 4))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "importKey")
	if err != nil {
		return js.Value{}, err
	}
	return w.importDispatch(format, raw, jwk, alg, extractable, usages)
}

// importDispatch is importKey from its algorithm's switch on: the CryptoKey, its usages checked.
func (w *webCrypto) importDispatch(format string, raw []byte, jwk map[string]any, alg *algorithm, extractable bool, usages []string) (js.Value, error) {
	in := &keyInput{format: format, raw: raw, jwk: jwk}
	var res js.Value
	var err error
	switch alg.name {
	case "RSASSA-PKCS1-v1_5", "RSA-PSS", "RSA-OAEP":
		res, err = w.rsaImportKey(in, alg, extractable, usages)
	case "ECDSA", "ECDH":
		res, err = w.ecImportKey(in, alg, extractable, usages)
	case "Ed25519", "Ed448", "X25519", "X448":
		res, err = w.cfrgImportKey(in, alg, extractable, usages)
	case "HMAC":
		res, err = w.hmacImportKey(in, alg, extractable, usages)
	case "AES-CTR", "AES-CBC", "AES-GCM", "AES-KW":
		res, err = w.aesImportKey(in, alg, extractable, usages)
	case "HKDF", "PBKDF2":
		res, err = w.importGenericSecretKey(in, alg, extractable, usages)
	default:
		return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
	}
	if err != nil {
		return js.Value{}, err
	}
	k, err := w.keyOf(res)
	if err != nil {
		return js.Value{}, err
	}
	if (k.typ == "secret" || k.typ == "private") && len(k.usages) == 0 {
		return js.Value{}, w.domException("Usages cannot be empty when importing a "+k.typ+" key.", "SyntaxError", js.Value{})
	}
	return res, nil
}

func (w *webCrypto) wrapKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("wrapKey")
	if err := w.requiredArguments(len(call.Arguments), 4, prefix); err != nil {
		return js.Value{}, err
	}
	format, err := w.enum(call.Argument(0), "KeyFormat", keyFormats, ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	keyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	wrappingV, err := w.cryptoKeyArg(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(3), ctx(prefix, 3))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, "wrapKey")
	if err != nil {
		if alg, err = w.normalize(algV, "encrypt"); err != nil {
			return js.Value{}, err
		}
	}
	key, err := w.keyOf(keyV)
	if err != nil {
		return js.Value{}, err
	}
	if !key.extractable {
		return js.Value{}, w.domException("key is not extractable", "InvalidAccessException", js.Value{})
	}
	exported, err := w.export(format, key)
	if err != nil {
		return js.Value{}, err
	}
	if !w.isPromise(exported) {
		if exported, err = w.async(exported, nil); err != nil {
			return js.Value{}, err
		}
	}
	return w.then(exported, func(keyData js.Value) (js.Value, error) {
		var data []byte
		if format == "jwk" {
			s, err := w.jsonStringify.Call(js.Value{}, keyData)
			if err != nil {
				return js.Value{}, err
			}
			raw := s.String()
			if n := len([]rune(raw)); alg.name == "AES-KW" && n%8 != 0 {
				raw += strings.Repeat(" ", 8-n%8)
			}
			data = []byte(raw)
		} else {
			var err error
			if data, err = w.b.bytesOf(keyData); err != nil {
				return js.Value{}, err
			}
		}
		wrapping, err := w.keyOf(wrappingV)
		if err != nil {
			return js.Value{}, err
		}
		return w.cipherOrWrap(true, alg, wrapping, data, "wrapKey")
	})
}

func (w *webCrypto) unwrapKey(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("unwrapKey")
	if err := w.requiredArguments(len(call.Arguments), 7, prefix); err != nil {
		return js.Value{}, err
	}
	format, err := w.enum(call.Argument(0), "KeyFormat", keyFormats, ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	wrapped, err := w.bufferSource(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	unwrappingV, err := w.cryptoKeyArg(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	unwrapAlgV, err := w.algorithmIdentifier(call.Argument(3), ctx(prefix, 3))
	if err != nil {
		return js.Value{}, err
	}
	keyAlgV, err := w.algorithmIdentifier(call.Argument(4), ctx(prefix, 4))
	if err != nil {
		return js.Value{}, err
	}
	extractable := call.Argument(5).ToBoolean()
	usages, err := w.keyUsageSeq(call.Argument(6), ctx(prefix, 6))
	if err != nil {
		return js.Value{}, err
	}
	unwrapAlg, err := w.normalize(unwrapAlgV, "unwrapKey")
	if err != nil {
		if unwrapAlg, err = w.normalize(unwrapAlgV, "decrypt"); err != nil {
			return js.Value{}, err
		}
	}
	unwrapping, err := w.keyOf(unwrappingV)
	if err != nil {
		return js.Value{}, err
	}
	p, err := w.cipherOrWrap(false, unwrapAlg, unwrapping, wrapped, "unwrapKey")
	if err != nil {
		return js.Value{}, err
	}
	return w.then(p, func(out js.Value) (js.Value, error) {
		data, err := w.b.bytesOf(out)
		if err != nil {
			return js.Value{}, err
		}
		var raw []byte
		var jwk map[string]any
		if format == "jwk" {
			s, ok := (&textcodec.UTF8Decoder{Fatal: true}).Decode(data, true)
			var parsed js.Value
			if ok {
				parsed, err = w.jsonParse.Call(js.Value{}, w.val(s))
			}
			if !ok || err != nil {
				if err != nil {
					if _, thrown := thrownValue(err); !thrown {
						return js.Value{}, err
					}
				}
				return js.Value{}, w.domException("Invalid wrapped JWK key", "DataError", js.Value{})
			}
			if jwk, err = w.convert(dictionaries["JsonWebKey"], parsed, ctx(opPrefix("importKey"), 1)); err != nil {
				return js.Value{}, err
			}
		} else {
			raw = data
		}
		alg, err := w.normalize(keyAlgV, "importKey")
		if err != nil {
			return js.Value{}, err
		}
		return w.importDispatch(format, raw, jwk, alg, extractable, usages)
	})
}

func (w *webCrypto) signVerify(algV js.Value, key *cryptoKey, data, signature []byte, verify bool) (js.Value, error) {
	usage := "sign"
	if verify {
		usage = "verify"
	}
	alg, err := w.normalize(algV, usage)
	if err != nil {
		return js.Value{}, err
	}
	if !key.has(usage) || alg.name != key.alg.name {
		return js.Value{}, w.domException("Unable to use this key to "+usage, "InvalidAccessError", js.Value{})
	}
	switch alg.name {
	case "RSA-PSS", "RSASSA-PKCS1-v1_5":
		return w.rsaSignVerify(key, data, alg, signature, verify)
	case "ECDSA":
		return w.ecdsaSignVerify(key, data, alg, signature, verify)
	case "Ed25519", "Ed448":
		return w.eddsaSignVerify(key, data, alg, signature, verify)
	case "HMAC":
		return w.hmacSignVerify(key, data, signature, verify)
	}
	return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
}

func (w *webCrypto) sign(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("sign")
	if err := w.requiredArguments(len(call.Arguments), 3, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	keyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	data, err := w.bufferSource(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	key, err := w.keyOf(keyV)
	if err != nil {
		return js.Value{}, err
	}
	return w.signVerify(algV, key, data, nil, false)
}

func (w *webCrypto) verify(call js.FunctionCall) (js.Value, error) {
	prefix := opPrefix("verify")
	if err := w.requiredArguments(len(call.Arguments), 4, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	keyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	signature, err := w.bufferSource(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	data, err := w.bufferSource(call.Argument(3), ctx(prefix, 3))
	if err != nil {
		return js.Value{}, err
	}
	key, err := w.keyOf(keyV)
	if err != nil {
		return js.Value{}, err
	}
	return w.signVerify(algV, key, data, signature, true)
}

// cipherOrWrap is node's: the key must be of the algorithm and have the operation's usage.
func (w *webCrypto) cipherOrWrap(encrypt bool, alg *algorithm, key *cryptoKey, data []byte, op string) (js.Value, error) {
	if key.alg.name != alg.name || !key.has(op) {
		return js.Value{}, w.domException("The requested operation is not valid for the provided key", "InvalidAccessError", js.Value{})
	}
	if err := w.validateMaxBufferLength(data, "data"); err != nil {
		return js.Value{}, err
	}
	switch alg.name {
	case "RSA-OAEP":
		return w.rsaOaepCipher(encrypt, key, data, alg)
	case "AES-CTR", "AES-CBC", "AES-GCM":
		return w.aesCipher(encrypt, key, data, alg)
	case "AES-KW":
		if op == "wrapKey" || op == "unwrapKey" {
			return w.aesCipher(encrypt, key, data, alg)
		}
	}
	return js.Value{}, w.domException("Unrecognized algorithm name", "NotSupportedError", js.Value{})
}

func (w *webCrypto) cipherCall(call js.FunctionCall, method string, encrypt bool) (js.Value, error) {
	prefix := opPrefix(method)
	if err := w.requiredArguments(len(call.Arguments), 3, prefix); err != nil {
		return js.Value{}, err
	}
	algV, err := w.algorithmIdentifier(call.Argument(0), ctx(prefix, 0))
	if err != nil {
		return js.Value{}, err
	}
	keyV, err := w.cryptoKeyArg(call.Argument(1), ctx(prefix, 1))
	if err != nil {
		return js.Value{}, err
	}
	data, err := w.bufferSource(call.Argument(2), ctx(prefix, 2))
	if err != nil {
		return js.Value{}, err
	}
	alg, err := w.normalize(algV, method)
	if err != nil {
		return js.Value{}, err
	}
	key, err := w.keyOf(keyV)
	if err != nil {
		return js.Value{}, err
	}
	return w.cipherOrWrap(encrypt, alg, key, data, method)
}

func (w *webCrypto) encrypt(call js.FunctionCall) (js.Value, error) {
	return w.cipherCall(call, "encrypt", true)
}

func (w *webCrypto) decrypt(call js.FunctionCall) (js.Value, error) {
	return w.cipherCall(call, "decrypt", false)
}

// ── Crypto ──────────────────────────────────────────────────────────────────────────────────────

func (w *webCrypto) getRandomValues(call js.FunctionCall) (js.Value, error) {
	if !call.This.SameAs(w.crypto) {
		return js.Value{}, w.invalidThis("Crypto")
	}
	if err := w.requiredArguments(len(call.Arguments), 1, "Failed to execute 'getRandomValues' on 'Crypto'"); err != nil {
		return js.Value{}, err
	}
	data := call.Argument(0)
	tag := ""
	if w.isView(data) {
		t, err := w.typedArrayTag.Call(data)
		if err != nil {
			return js.Value{}, err
		}
		if t.IsString() {
			tag = t.String()
		}
	}
	if tag == "" || tag == "Float32Array" || tag == "Float64Array" {
		return js.Value{}, w.domException("The data argument must be an integer-type TypedArray", "TypeMismatchError", js.Value{})
	}
	n, err := data.Get("byteLength")
	if err != nil {
		return js.Value{}, err
	}
	if l, _ := n.ToNumber(); l > 65536 {
		return js.Value{}, w.domException("The requested length exceeds 65,536 bytes", "QuotaExceededError", js.Value{})
	}
	b, ok := w.r.Bytes(data)
	if !ok {
		return js.Value{}, w.r.ThrowTypeError("Expected a TypedArray")
	}
	if len(b) > 0 {
		w.b.syncJob()
		w.b.q.clear() // randomFillSync's job runs on this thread, under ClearErrorOnReturn
	}
	fill := make([]byte, len(b))
	if _, err := io.ReadFull(w.b.rnd, fill); err != nil {
		return js.Value{}, err
	}
	if b, ok = w.r.Bytes(data); ok {
		copy(b, fill)
	}
	return data, nil
}

func (w *webCrypto) randomUUID() (js.Value, error) {
	var b [16]byte
	if _, err := io.ReadFull(w.b.rnd, b[:]); err != nil {
		return js.Value{}, err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, x := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[x>>4], hex[x&0xf])
	}
	return w.val(string(out)), nil
}
