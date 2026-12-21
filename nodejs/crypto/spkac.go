package crypto

import (
	"math"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/ossl"
)

// SPKACs (Netscape SPKI): lib/internal/crypto/certificate.js's Certificate over the binding's
// certVerifySpkac, certExportPublicKey and certExportChallenge, which run ncrypto's VerifySpkac,
// ExportPublicKey and ExportChallenge and leave what OpenSSL raises on the thread's queue.

// newCertificate is Certificate: a function that makes an instance of itself when called without
// one, with the three functions as its own properties and its prototype's.
func (a *api) newCertificate() (js.Value, error) {
	var ctor js.Value
	c, err := goutil.ScopedFunction(a.r, "Certificate", 0, func(call js.FunctionCall) (js.Value, error) {
		is, err := a.r.InstanceOf(call.This, ctor)
		if err != nil || is {
			return js.Value{}, err
		}
		return a.r.New(ctor)
	})
	if err != nil {
		return js.Value{}, err
	}
	ctor = c.Keep()
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	fns := []struct {
		name string
		fn   func([]byte) (js.Value, error)
	}{{"verifySpkac", a.verifySpkac}, {"exportPublicKey", a.exportSPKACKey}, {"exportChallenge", a.exportChallenge}}
	for _, f := range fns {
		fn := f.fn
		m, err := goutil.ScopedFunction(a.r, f.name, 2, func(call js.FunctionCall) (js.Value, error) {
			v, err := a.arrayBufferOrView(call.Argument(0), "spkac", call.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			in, err := a.b.bytesOf(v)
			switch {
			case err != nil:
				return js.Value{}, err
			case len(in) == 0:
				return a.val(""), nil
			case len(in) > math.MaxInt32:
				return js.Value{}, a.coded("RangeError", "ERR_OUT_OF_RANGE", "spkac is too large")
			}
			return fn(in)
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := proto.Set(f.name, m); err != nil {
			return js.Value{}, err
		}
	}
	for _, f := range []string{"exportChallenge", "exportPublicKey", "verifySpkac"} {
		m, err := proto.Get(f)
		if err != nil {
			return js.Value{}, err
		}
		if err := ctor.Set(f, m); err != nil {
			return js.Value{}, err
		}
	}
	return ctor, nil
}

// decodeSPKAC is NETSCAPE_SPKI_b64_decode of in, its failure left on the queue.
func (a *api) decodeSPKAC(in []byte) *ossl.SPKI {
	s, err := ossl.DecodeSPKI(in)
	if e, ok := err.(*ossl.Error); ok {
		a.b.q.leave(e.Errors()...)
	}
	return s
}

// spkacKey is NETSCAPE_SPKI_get_pubkey of s, which raises EVP_R_DECODE_ERROR for a key the decoders
// did not read.
func (a *api) spkacKey(s *ossl.SPKI) *keyData {
	k, err := pubkeyGet(s.PublicKey)
	if err != nil {
		a.b.q.leave(ossl.Raised{Lib: ossl.LibEVP, Reason: "decode error"})
		return nil
	}
	return k
}

// verifySpkac is ncrypto's VerifySpkac: NETSCAPE_SPKI_verify by the SPKAC's own key.
func (a *api) verifySpkac(in []byte) (js.Value, error) {
	s := a.decodeSPKAC(in)
	if s == nil {
		return a.r.Bool(false), nil
	}
	k := a.spkacKey(s)
	if k == nil {
		return a.r.Bool(false), nil
	}
	errs := itemVerify(s.Alg, s.Signature, s.Signed, k, a.b.q.Legacy)
	a.b.q.leave(errs...)
	return a.r.Bool(errs == nil), nil
}

// exportSPKACKey is ncrypto's ExportPublicKey: PEM_write_bio_PUBKEY of the SPKAC's key, "" when it
// has none.
func (a *api) exportSPKACKey(in []byte) (js.Value, error) {
	s := a.decodeSPKAC(in)
	if s == nil {
		return a.val(""), nil
	}
	k := a.spkacKey(s)
	if k == nil {
		return a.val(""), nil
	}
	pem, err := exportKey(k, "pem", "spki")
	if err != nil {
		return a.val(""), nil
	}
	return a.b.buf(pem)
}

// exportChallenge is ncrypto's ExportChallenge: ASN1_STRING_to_UTF8 of the IA5String, each of whose
// bytes is a character.
func (a *api) exportChallenge(in []byte) (js.Value, error) {
	s := a.decodeSPKAC(in)
	if s == nil {
		return a.val(""), nil
	}
	out := make([]byte, 0, len(s.Challenge))
	for _, c := range s.Challenge {
		out = utf8.AppendRune(out, rune(c))
	}
	return a.b.buf(out)
}
