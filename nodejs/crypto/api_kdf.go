package crypto

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/errors"
)

// ── pbkdf2, scrypt, hkdf ────────────────────────────────────────────────────────────────────────

func (a *api) pbkdf2Check(password, salt, iterations, keylen, digest js.Value) (js.Value, js.Value, error) {
	if err := errors.ValidateString(a.r, digest, "digest"); err != nil {
		return js.Value{}, js.Value{}, err
	}
	password, err := a.arrayBufferOrView(password, "password", js.Value{})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	salt, err = a.arrayBufferOrView(salt, "salt", js.Value{})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := errors.ValidateInt32(a.r, iterations, "iterations", 1, math.MaxInt32); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := errors.ValidateInt32(a.r, keylen, "keylen", 0, math.MaxInt32); err != nil {
		return js.Value{}, js.Value{}, err
	}
	return password, salt, nil
}

func (a *api) pbkdf2(c js.FunctionCall) (js.Value, error) {
	password, salt, iterations, keylen, digest, cb := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4), c.Argument(5)
	if digest.IsFunction() {
		cb, digest = digest, js.Value{}
	}
	password, salt, err := a.pbkdf2Check(password, salt, iterations, keylen, digest)
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	res, err := a.call("pbkdf2", password, salt, iterations, keylen, digest, cb)
	if err != nil {
		return js.Value{}, err
	}
	if res.IsNull() {
		return js.Value{}, a.invalidDigest(digest, "")
	}
	return js.Value{}, nil
}

func (a *api) pbkdf2Sync(c js.FunctionCall) (js.Value, error) {
	iterations, keylen, digest := c.Argument(2), c.Argument(3), c.Argument(4)
	password, salt, err := a.pbkdf2Check(c.Argument(0), c.Argument(1), iterations, keylen, digest)
	if err != nil {
		return js.Value{}, err
	}
	out, err := a.call("pbkdf2", password, salt, iterations, keylen, digest)
	if err != nil {
		return js.Value{}, err
	}
	if out.IsNull() {
		return js.Value{}, a.invalidDigest(digest, "")
	}
	return out, nil
}

type scryptParams struct {
	password, salt, keylen js.Value
	n, r, p, maxmem        js.Value
}

// scryptCheck is node's check of scrypt's arguments; options undefined means the defaults.
func (a *api) scryptCheck(password, salt, keylen, options js.Value) (scryptParams, error) {
	var sp scryptParams
	var err error
	if sp.password, err = a.arrayBufferOrView(password, "password", js.Value{}); err != nil {
		return sp, err
	}
	if sp.salt, err = a.arrayBufferOrView(salt, "salt", js.Value{}); err != nil {
		return sp, err
	}
	if err := errors.ValidateInt32(a.r, keylen, "keylen", 0, math.MaxInt32); err != nil {
		return sp, err
	}
	sp.keylen = keylen
	sp.n, sp.r, sp.p, sp.maxmem = a.val(16384), a.val(8), a.val(1), a.val(32<<20)
	if !options.ToBoolean() {
		return sp, nil
	}
	get := func(k string) (js.Value, error) { return options.Get(k) }
	pair := func(short, long string, dst *js.Value) error {
		v, err := get(short)
		if err != nil {
			return err
		}
		has := !v.IsUndefined()
		if has {
			*dst = v
			if err := errors.ValidateUint32(a.r, v, short, false); err != nil {
				return err
			}
		}
		l, err := get(long)
		if err != nil {
			return err
		}
		if !l.IsUndefined() {
			if has {
				return a.coded("TypeError", "ERR_INCOMPATIBLE_OPTION_PAIR", `Option "`+short+`" cannot be used in combination with option "`+long+`"`)
			}
			*dst = l
			if err := errors.ValidateUint32(a.r, l, long, false); err != nil {
				return err
			}
		}
		return nil
	}
	if err := pair("N", "cost", &sp.n); err != nil {
		return sp, err
	}
	if err := pair("r", "blockSize", &sp.r); err != nil {
		return sp, err
	}
	if err := pair("p", "parallelization", &sp.p); err != nil {
		return sp, err
	}
	mm, err := get("maxmem")
	if err != nil {
		return sp, err
	}
	if !mm.IsUndefined() {
		sp.maxmem = mm
		if err := errors.ValidateIntegerIn(a.r, mm, "maxmem", 0, 1<<53-1); err != nil {
			return sp, err
		}
	}
	zero := func(v *js.Value, def int) {
		if f, _ := v.ToNumber(); f == 0 {
			*v = a.val(def)
		}
	}
	zero(&sp.n, 16384)
	zero(&sp.r, 8)
	zero(&sp.p, 1)
	zero(&sp.maxmem, 32<<20)
	return sp, nil
}

// scryptResult is ScryptTraits::AdditionalConfig's check of the params: checkScryptParams leaves
// on the error queue what EVP_PBE_scrypt raised, and the error names ERR_peek_last_error, the
// newest one queued, leftovers of earlier operations included.
func (a *api) scryptResult(res js.Value) error {
	switch {
	case res.EqualsString("memory"):
		a.b.q.leave(scryptMemoryLimit)
	case !res.IsBool() || res.ToBoolean():
		return nil
	}
	if q := a.b.q.Errors(); len(q) > 0 {
		return a.scryptParams(q[len(q)-1].String())
	}
	return a.scryptParams("")
}

func (a *api) scrypt(c js.FunctionCall) (js.Value, error) {
	options, cb := c.Argument(3), c.Argument(4)
	if cb.IsUndefined() {
		cb, options = options, js.Value{}
	}
	sp, err := a.scryptCheck(c.Argument(0), c.Argument(1), c.Argument(2), options)
	if err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	res, err := a.call("scrypt", sp.password, sp.salt, sp.n, sp.r, sp.p, sp.maxmem, sp.keylen, cb)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, a.scryptResult(res)
}

func (a *api) scryptSync(c js.FunctionCall) (js.Value, error) {
	sp, err := a.scryptCheck(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	if err != nil {
		return js.Value{}, err
	}
	out, err := a.call("scrypt", sp.password, sp.salt, sp.n, sp.r, sp.p, sp.maxmem, sp.keylen)
	if err != nil {
		return js.Value{}, err
	}
	if err := a.scryptResult(out); err != nil {
		return js.Value{}, err
	}
	return out, nil
}

func (a *api) hkdfPrepareKey(key js.Value) (js.Value, error) {
	if ok, err := a.isKeyObject(key); err != nil || ok {
		return key, err
	}
	if ok, err := a.isAnyArrayBuffer(key); err != nil {
		return js.Value{}, err
	} else if ok {
		return a.createSecretKeyFrom(key, js.Value{})
	}
	key, err := a.toBuf(key, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if !key.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "ikm", []string{"string", "SecretKeyObject", "ArrayBuffer", "TypedArray", "DataView", "Buffer"}, key)
	}
	return a.createSecretKeyFrom(key, js.Value{})
}

func (a *api) validateByteSource(v js.Value, name string) (js.Value, error) {
	v, err := a.toBuf(v, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if ok, err := a.isBufferSource(v); err != nil || ok {
		return v, err
	}
	return js.Value{}, errors.ArgType(a.r, name, []string{"string", "ArrayBuffer", "TypedArray", "DataView", "Buffer"}, v)
}

func (a *api) hkdfCheck(c js.FunctionCall) (hash, key, salt, info, length js.Value, err error) {
	hash, length = c.Argument(0), c.Argument(4)
	if err = errors.ValidateString(a.r, hash, "digest"); err != nil {
		return
	}
	if key, err = a.hkdfPrepareKey(c.Argument(1)); err != nil {
		return
	}
	if salt, err = a.validateByteSource(c.Argument(2), "salt"); err != nil {
		return
	}
	if info, err = a.validateByteSource(c.Argument(3), "info"); err != nil {
		return
	}
	if err = errors.ValidateIntegerIn(a.r, length, "length", 0, 1<<53-1); err != nil {
		return
	}
	n, err2 := a.numberProp(info, "byteLength")
	if err2 != nil {
		err = err2
		return
	}
	if n > 1024 {
		err = errors.OutOfRange(a.r, "info", "must not contain more than 1024 bytes", a.val(n), false)
	}
	return
}

func (a *api) hkdfRun(hash, key, salt, info, length, cb js.Value) (js.Value, error) {
	typ, err := key.Get("type")
	if err != nil {
		return js.Value{}, err
	}
	if !typ.EqualsString("secret") {
		return js.Value{}, a.invalidKeyObjectType(typ, "secret")
	}
	h, err := key.GetKey(a.kHandle)
	if err != nil {
		return js.Value{}, err
	}
	secret, err := a.call("keySecretBytes", h)
	if err != nil {
		return js.Value{}, err
	}
	args := []js.Value{hash, secret, salt, info, length}
	if !cb.IsUndefined() {
		args = append(args, cb)
	}
	res, err := a.call("hkdf", args...)
	if err != nil {
		return js.Value{}, err
	}
	if res.IsNull() {
		return js.Value{}, a.invalidDigest(hash, "")
	}
	if res.IsBool() && !res.ToBoolean() {
		return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYLEN", "Invalid key length")
	}
	return res, nil
}

func (a *api) hkdf(c js.FunctionCall) (js.Value, error) {
	hash, key, salt, info, length, err := a.hkdfCheck(c)
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(5)
	if err := errors.ValidateFunction(a.r, cb, "callback"); err != nil {
		return js.Value{}, err
	}
	if d := lookupDigest(hash.String()); d == nil {
		return js.Value{}, a.invalidDigest(hash, "")
	}
	_, err = a.hkdfRun(hash, key, salt, info, length, cb)
	return js.Value{}, err
}

func (a *api) hkdfSync(c js.FunctionCall) (js.Value, error) {
	hash, key, salt, info, length, err := a.hkdfCheck(c)
	if err != nil {
		return js.Value{}, err
	}
	return a.hkdfRun(hash, key, salt, info, length, js.Value{})
}

// ── timingSafeEqual ─────────────────────────────────────────────────────────────────────────────

func (a *api) timingSafeEqual(c js.FunctionCall) (js.Value, error) {
	b1, b2 := c.Argument(0), c.Argument(1)
	for _, x := range []struct {
		v    js.Value
		name string
	}{{b1, "buf1"}, {b2, "buf2"}} {
		if ok, err := a.isBufferSource(x.v); err != nil {
			return js.Value{}, err
		} else if !ok {
			return js.Value{}, a.coded("TypeError", "ERR_INVALID_ARG_TYPE", `The "`+x.name+`" argument must be an instance of ArrayBuffer, Buffer, TypedArray, or DataView.`)
		}
	}
	l1, err := a.numberProp(b1, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	l2, err := a.numberProp(b2, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	if l1 != l2 {
		return js.Value{}, a.coded("RangeError", "ERR_CRYPTO_TIMING_SAFE_EQUAL_LENGTH", "Input buffers must have the same byte length")
	}
	v1, err := a.byteView(b1)
	if err != nil {
		return js.Value{}, err
	}
	v2, err := a.byteView(b2)
	if err != nil {
		return js.Value{}, err
	}
	return a.call("timingSafeEqual", v1, v2)
}

// ── Cipheriv, Decipheriv (lib/internal/crypto/cipher.js) ────────────────────────────────────────

// outputDecoder is a cipher's output in a string encoding across update() and final(): the bytes
// that do not yet make a whole character (utf8, utf16le) or a whole base64 group wait for the next
// call.
type outputDecoder struct {
	encoding string
	codec    buffer.StringCodec
	pending  []byte
}

func newOutputDecoder(encoding string) *outputDecoder {
	e := strings.ToLower(encoding)
	switch e {
	case "ucs2", "ucs-2", "utf-16le":
		e = "utf16le"
	case "utf-8":
		e = "utf8"
	case "binary":
		e = "latin1"
	}
	return &outputDecoder{encoding: e, codec: buffer.StringCodecByName(e)}
}

func utf8Incomplete(buf []byte) int {
	for i := 1; i <= min(3, len(buf)); i++ {
		b := buf[len(buf)-i]
		if b&0xC0 == 0x80 {
			continue
		}
		need := 1
		switch {
		case b >= 0xF0:
			need = 4
		case b >= 0xE0:
			need = 3
		case b >= 0xC0:
			need = 2
		}
		if need > i {
			return i
		}
		return 0
	}
	return 0
}

func (d *outputDecoder) write(buf []byte) string {
	all := buf
	if len(d.pending) > 0 {
		all = append(append([]byte(nil), d.pending...), buf...)
	}
	keep := 0
	switch d.encoding {
	case "utf8":
		keep = utf8Incomplete(all)
	case "utf16le":
		keep = len(all) % 2
	case "base64", "base64url":
		keep = len(all) % 3
	}
	d.pending = append([]byte(nil), all[len(all)-keep:]...)
	return d.codec.Encode(all[:len(all)-keep])
}

func (d *outputDecoder) end(buf []byte) string {
	out := ""
	if len(buf) > 0 {
		out = d.write(buf)
	}
	rest := d.pending
	d.pending = nil
	if len(rest) > 0 {
		out += d.codec.Encode(rest)
	}
	return out
}

// decoder is getDecoder(this._decoder, encoding): the instance's, made on first use.
func (a *api) decoder(this, encoding js.Value) (*outputDecoder, error) {
	ok, err := a.isEncoding(encoding)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.UnknownEncoding(a.r, encoding)
	}
	cur, err := this.Get("_decoder")
	if err != nil {
		return nil, err
	}
	if d, ok := a.r.HostData(cur); ok {
		if od, ok := d.(*outputDecoder); ok {
			return od, nil
		}
	}
	s, err := encoding.ToString()
	if err != nil {
		return nil, err
	}
	od := newOutputDecoder(s)
	h, err := a.b.newHandle(od)
	if err != nil {
		return nil, err
	}
	return od, this.Set("_decoder", h)
}

func (a *api) uintOption(options js.Value, key string) (js.Value, error) {
	if !options.ToBoolean() {
		return a.val(-1), nil
	}
	v, err := options.Get(key)
	if err != nil {
		return js.Value{}, err
	}
	if v.IsNullish() {
		return a.val(-1), nil
	}
	f, _ := v.ToNumber()
	if !v.IsNumber() || f != float64(uint32(f)) {
		return js.Value{}, errors.ArgValue(a.r, "options."+key, v, "is invalid")
	}
	return v, nil
}

func (a *api) initCipher(decipher bool) func(this js.Value, args []js.Value) error {
	return func(this js.Value, args []js.Value) error {
		cipher, key, iv, options := arg(args, 0), arg(args, 1), arg(args, 2), arg(args, 3)
		if err := errors.ValidateString(a.r, cipher, "cipher"); err != nil {
			return err
		}
		encoding, err := a.stringOption(options, "encoding")
		if err != nil {
			return err
		}
		if key, err = a.prepareSecretKey(key, encoding, false); err != nil {
			return err
		}
		if !iv.IsNull() {
			if iv, err = a.arrayBufferOrView(iv, "iv", js.Value{}); err != nil {
				return err
			}
		}
		tagLen, err := a.uintOption(options, "authTagLength")
		if err != nil {
			return err
		}
		kb, err := a.keyBytes(key)
		if err != nil {
			return err
		}
		handle, err := a.call("cipherNew", cipher, kb, iv, a.val(decipher), tagLen)
		if err != nil {
			return err
		}
		if handle.IsString() {
			switch handle.String() {
			case "unknown":
				return a.coded("Error", "ERR_CRYPTO_UNKNOWN_CIPHER", "Unknown cipher")
			case "keylen":
				return a.coded("RangeError", "ERR_CRYPTO_INVALID_KEYLEN", "Invalid key length")
			case "iv":
				return a.coded("TypeError", "ERR_CRYPTO_INVALID_IV", "Invalid initialization vector")
			case "authtag":
				return a.coded("TypeError", "ERR_CRYPTO_INVALID_AUTH_TAG", "Invalid authentication tag length: "+tagLen.String())
			}
		}
		if err := this.SetKey(a.kHandle, handle); err != nil {
			return err
		}
		if err := this.Set("_decoder", a.null()); err != nil {
			return err
		}
		return this.Set("_options", options)
	}
}

func (a *api) handle(this js.Value) (js.Value, error) { return this.GetKey(a.kHandle) }

func (a *api) cipherUpdate(c js.FunctionCall) (js.Value, error) {
	data, inEnc, outEnc := c.Argument(0), c.Argument(1), c.Argument(2)
	if data.IsString() {
		if err := a.validateEncoding(data, inEnc); err != nil {
			return js.Value{}, err
		}
	} else if !data.IsArrayBufferView() {
		return js.Value{}, errors.ArgType(a.r, "data", []string{"string", "Buffer", "TypedArray", "DataView"}, data)
	}
	ret, err := a.cipherUpdateHandle(c.This, data, inEnc)
	if err != nil {
		return js.Value{}, err
	}
	if outEnc.ToBoolean() && !(outEnc.EqualsString("buffer")) {
		d, err := a.decoder(c.This, outEnc)
		if err != nil {
			return js.Value{}, err
		}
		return a.val(d.write(buffer.Bytes(a.r, ret))), nil
	}
	return ret, nil
}

// cipherUpdateHandle is this[kHandle].update(data, inEnc): the bytes data in inEnc became.
func (a *api) cipherUpdateHandle(this, data, inEnc js.Value) (js.Value, error) {
	h, err := a.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	buf, err := a.toBuf(data, inEnc)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := a.call("cipherUpdate", h, buf)
	if err != nil {
		return js.Value{}, err
	}
	if ret.IsUndefined() {
		return js.Value{}, a.plainError("Trying to add data in unsupported state")
	}
	return ret, nil
}

// cipherFinalHandle is this[kHandle].final(): the last bytes, or the error it throws.
func (a *api) cipherFinalHandle(this js.Value) (js.Value, error) {
	h, err := a.handle(this)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := a.call("cipherFinal", h)
	if err != nil {
		return js.Value{}, err
	}
	if ret.IsString() {
		switch ret.String() {
		case "state":
			return js.Value{}, a.invalidState("")
		case "bad decrypt":
			return js.Value{}, a.throwOpenSSL("error:1C800064:Provider routines::bad decrypt")
		case "wrong final block length":
			return js.Value{}, a.throwOpenSSL("error:1C80006B:Provider routines::wrong final block length")
		case "auth":
			return js.Value{}, a.plainError("Unsupported state or unable to authenticate data")
		}
	}
	return ret, nil
}

// cipherTransform is Cipheriv's and Decipheriv's _transform: what the handle makes of the chunk is
// pushed.
func (a *api) cipherTransform(c js.FunctionCall) (js.Value, error) {
	ret, err := a.cipherUpdateHandle(c.This, c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	if err := push(c.This, ret); err != nil {
		return js.Value{}, err
	}
	_, err = c.Argument(2).Call(js.Value{})
	return js.Value{}, err
}

// cipherFlush is their _flush: the handle's last bytes are pushed, and what final or push throws
// goes to the callback.
func (a *api) cipherFlush(c js.FunctionCall) (js.Value, error) {
	callback := c.Argument(0)
	ret, err := a.cipherFinalHandle(c.This)
	if err == nil {
		err = push(c.This, ret)
	}
	if err != nil {
		ex, ok := err.(*js.Exception)
		if !ok {
			return js.Value{}, err
		}
		_, err = callback.Call(js.Value{}, ex.Value())
		return js.Value{}, err
	}
	_, err = callback.Call(js.Value{})
	return js.Value{}, err
}

func (a *api) cipherFinal(c js.FunctionCall) (js.Value, error) {
	ret, err := a.cipherFinalHandle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	if out := c.Argument(0); out.ToBoolean() && !(out.EqualsString("buffer")) {
		d, err := a.decoder(c.This, out)
		if err != nil {
			return js.Value{}, err
		}
		return a.val(d.end(buffer.Bytes(a.r, ret))), nil
	}
	return ret, nil
}

func (a *api) setAutoPadding(c js.FunctionCall) (js.Value, error) {
	h, err := a.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	ok, err := a.call("cipherSetAutoPadding", h, a.val(c.Argument(0).ToBoolean()))
	if err != nil {
		return js.Value{}, err
	}
	if !ok.ToBoolean() {
		return js.Value{}, a.invalidState("setAutoPadding")
	}
	return c.This, nil
}

func (a *api) setAAD(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(1)
	encoding, err := a.stringOption(options, "encoding")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := a.uintOption(options, "plaintextLength"); err != nil {
		return js.Value{}, err
	}
	aad, err := a.arrayBufferOrView(c.Argument(0), "aadbuf", encoding)
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	ok, err := a.call("cipherSetAAD", h, aad)
	if err != nil {
		return js.Value{}, err
	}
	if !ok.ToBoolean() {
		return js.Value{}, a.invalidState("setAAD")
	}
	return c.This, nil
}

func (a *api) getAuthTag(c js.FunctionCall) (js.Value, error) {
	h, err := a.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	ret, err := a.call("cipherGetAuthTag", h)
	if err != nil {
		return js.Value{}, err
	}
	if ret.IsUndefined() {
		return js.Value{}, a.invalidState("getAuthTag")
	}
	return ret, nil
}

func (a *api) setAuthTag(c js.FunctionCall) (js.Value, error) {
	tag, err := a.arrayBufferOrView(c.Argument(0), "buffer", c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	h, err := a.handle(c.This)
	if err != nil {
		return js.Value{}, err
	}
	ok, err := a.call("cipherSetAuthTag", h, tag)
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := ok.ToNumber(); ok.IsNumber() && n == -1 {
		bl, err := a.numberProp(tag, "byteLength")
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, a.coded("TypeError", "ERR_CRYPTO_INVALID_AUTH_TAG", "Invalid authentication tag length: "+a.val(bl).String())
	}
	if !ok.ToBoolean() {
		return js.Value{}, a.invalidState("setAuthTag")
	}
	return c.This, nil
}

func (a *api) getCipherInfo(c js.FunctionCall) (js.Value, error) {
	name, options := c.Argument(0), c.Argument(1)
	if !name.IsString() && !name.IsNumber() {
		return js.Value{}, errors.ArgType(a.r, "nameOrNid", []string{"string", "number"}, name)
	}
	var keyLength, ivLength js.Value
	if !options.IsUndefined() {
		if err := errors.ValidateObject(a.r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
		var err error
		if keyLength, err = options.Get("keyLength"); err != nil {
			return js.Value{}, err
		}
		if ivLength, err = options.Get("ivLength"); err != nil {
			return js.Value{}, err
		}
		if !keyLength.IsUndefined() {
			if err := errors.ValidateInt32(a.r, keyLength, "options.keyLength", math.MinInt32, math.MaxInt32); err != nil {
				return js.Value{}, err
			}
		}
		if !ivLength.IsUndefined() {
			if err := errors.ValidateInt32(a.r, ivLength, "options.ivLength", math.MinInt32, math.MaxInt32); err != nil {
				return js.Value{}, err
			}
		}
	}
	if !name.IsString() {
		return js.Value{}, nil
	}
	info, err := a.call("cipherInfo", name)
	if err != nil || info.IsUndefined() {
		return js.Value{}, err
	}
	if !keyLength.IsUndefined() {
		kl, err := info.Get("keyLength")
		if err != nil {
			return js.Value{}, err
		}
		if !keyLength.StrictEquals(kl) {
			return js.Value{}, nil
		}
	}
	if !ivLength.IsUndefined() {
		mode, err := info.Get("mode")
		if err != nil {
			return js.Value{}, err
		}
		aead := mode.EqualsString("gcm") || mode.EqualsString("stream")
		il, err := info.Get("ivLength")
		if err != nil {
			return js.Value{}, err
		}
		n, _ := ivLength.ToNumber()
		if aead && n < 1 || !aead && !ivLength.StrictEquals(il) {
			return js.Value{}, nil
		}
		if err := info.Set("ivLength", ivLength); err != nil {
			return js.Value{}, err
		}
	}
	return info, nil
}
