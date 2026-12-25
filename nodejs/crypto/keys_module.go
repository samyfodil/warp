package crypto

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/crypto/keys is the crypto module's: its KeyObject classes and their helpers, which
// node's lib shares with the crypto module.
func init() {
	builtin.RegisterInternal("internal/crypto/keys", func(r *js.Runtime, module js.Value) error {
		b, err := moduleBinding(r)
		if err != nil {
			return err
		}
		return module.Set("exports", b.keys)
	})
}

// objName is a parse*KeyEncoding's objName argument: "" for undefined.
func objName(v js.Value) (string, error) {
	if v.IsUndefined() {
		return "", nil
	}
	return v.ToString()
}

func (a *api) parseKeyEncodingAt(c js.FunctionCall, name string, line int, keyType, isPublic, obj js.Value) (js.Value, error) {
	var out js.Value
	err := a.kf.Method(name, line, 10, c.This, js.Value{}, func() error {
		o, err := objName(obj)
		if err != nil {
			return err
		}
		ke, err := a.parseKeyEncoding(c.Argument(0), keyType, isPublic, o)
		if err != nil {
			return err
		}
		out, err = ke.object(a)
		return err
	})
	return out, err
}

// parsePublicKeyEncodingCall is parsePublicKeyEncoding(enc, keyType, objName).
func (a *api) parsePublicKeyEncodingCall(c js.FunctionCall) (js.Value, error) {
	keyType, isPublic := c.Argument(1), js.Value{}
	if keyType.ToBoolean() {
		isPublic = a.val(true)
	}
	return a.parseKeyEncodingAt(c, "parsePublicKeyEncoding", 463, keyType, isPublic, c.Argument(2))
}

// parsePrivateKeyEncodingCall is parsePrivateKeyEncoding(enc, keyType, objName).
func (a *api) parsePrivateKeyEncodingCall(c js.FunctionCall) (js.Value, error) {
	return a.parseKeyEncodingAt(c, "parsePrivateKeyEncoding", 470, c.Argument(1), a.val(false), c.Argument(2))
}

// parseKeyEncodingCall is parseKeyEncoding(enc, keyType, isPublic, objName).
func (a *api) parseKeyEncodingCall(c js.FunctionCall) (js.Value, error) {
	o, err := objName(c.Argument(3))
	if err != nil {
		return js.Value{}, err
	}
	ke, err := a.parseKeyEncodingOn(c.This, c.Argument(0), c.Argument(1), c.Argument(2), o)
	if err != nil {
		return js.Value{}, err
	}
	return ke.object(a)
}

// prepareKeyCall is preparePrivateKey(key) or preparePublicOrPrivateKey(key): name, which calls
// prepareAsymmetricKey(key, ctx) at line.
func (a *api) prepareKeyCall(name string, line, ctx int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := a.kf.Method(name, line, 10, c.This, js.Value{}, func() error {
			p, err := a.prepareAsymmetric(c.Argument(0), ctx)
			if err != nil {
				return err
			}
			out, err = p.object(a)
			return err
		})
		return out, err
	}
}

// prepareSecretKeyCall is prepareSecretKey(key, encoding, bufferOnly = false): a KeyObject's or a
// CryptoKey's handle, or the key's bytes.
func (a *api) prepareSecretKeyCall(c js.FunctionCall) (js.Value, error) {
	out, err := a.prepareSecretKeyOn(c.This, c.Argument(0), c.Argument(1), c.Argument(2).ToBoolean())
	if err != nil {
		return js.Value{}, err
	}
	if ok, err := a.isKeyObject(out); err != nil || !ok {
		return out, err
	}
	return out.GetKey(a.kHandle)
}

// importGenericSecretKey is importGenericSecretKey(algorithm, format, keyData, extractable,
// keyUsages), which imports an HKDF or a PBKDF2 key.
func (a *api) importGenericSecretKey(c js.FunctionCall) (js.Value, error) {
	algorithm, format, keyData, keyUsages := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(4)
	var out js.Value
	err := a.kf.Method("importGenericSecretKey", 904, 21, c.This, js.Value{}, func() error {
		prim, err := builtin.Primordials(a.r)
		if err != nil {
			return err
		}
		safeSet, err := prim.Get("SafeSet")
		if err != nil {
			return err
		}
		usagesSet, err := a.r.New(safeSet, keyUsages)
		if err != nil {
			return err
		}
		a.kf.At("importGenericSecretKey", 905, 11)
		name, err := goutil.Destructure(a.r, algorithm, "name", "algorithm")
		if err != nil {
			return err
		}
		// fail is lazyDOMException(`${before}${name}${after}`, errName), thrown at line:col.
		fail := func(line, col int, before, after, errName string) error {
			a.kf.At("importGenericSecretKey", line, col)
			s, err := name.ToString()
			if err != nil {
				return err
			}
			return a.u.domException(before+s+after, errName, js.Value{})
		}
		if c.Argument(3).ToBoolean() {
			return fail(907, 11, "", " keys are not extractable", "SyntaxError")
		}
		other := false
		if err := a.r.ForOf(usagesSet, func(u js.Value) error {
			other = other || !(u.EqualsString("deriveKey") || u.EqualsString("deriveBits"))
			return nil
		}); err != nil {
			return err
		}
		if other {
			return fail(910, 11, "Unsupported key usage for a ", " key", "SyntaxError")
		}
		var keyObject js.Value
		switch {
		case format.EqualsString("KeyObject"):
			keyObject = keyData
		case format.EqualsString("raw"):
			a.kf.At("importGenericSecretKey", 922, 19)
			if keyObject, err = a.createSecretKeyFrom(keyData, js.Value{}); err != nil {
				return err
			}
		}
		if keyObject.ToBoolean() {
			a.kf.At("importGenericSecretKey", 928, 12)
			w, err := getWebCrypto(a.r)
			if err != nil {
				return err
			}
			alg, err := a.options("name", name)
			if err != nil {
				return err
			}
			out, err = a.r.New(w.internalKeyCtor, keyObject, alg, keyUsages, a.val(false))
			return err
		}
		f, err := format.ToString()
		if err != nil {
			return err
		}
		return fail(931, 9, "Unable to import ", " key with format "+f, "NotSupportedError")
	})
	return out, err
}
