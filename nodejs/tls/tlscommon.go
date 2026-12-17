package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// _tls_common: SecureContext, createSecureContext and translatePeerCertificate.

const sslOpCipherServerPreference = 4194304

func loadCommon(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	// tls's exports, which tls fills in after it requires this module.
	if _, err := l.tls(); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/tls/secure-context"); err != nil {
		return err
	}
	binding, err := builtin.Binding(r, "crypto")
	if err != nil {
		return err
	}
	native, err := binding.Get("SecureContext")
	if err != nil {
		return err
	}
	l.nativeSecureContext = native.Keep()
	ctor, err := r.NewScopedConstructor("SecureContext", l.secureContextCall)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", l.num(4), false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("prototype", proto, true, false, false); err != nil {
		return err
	}
	l.secureContext = ctor.Keep()
	var create, translate js.Value
	if create, err = l.fn("createSecureContext", 1, func(c js.FunctionCall) (out js.Value, err error) {
		return out, r.InFrameOf(l.commonF.Site("createSecureContext", 107, 7), c.This, create, func() error {
			out, err = l.createSecureContext(c.Argument(0))
			return err
		})
	}); err != nil {
		return err
	}
	create = create.Keep()
	if translate, err = l.fn("translatePeerCertificate", 1, func(c js.FunctionCall) (out js.Value, err error) {
		return out, r.InFrameOf(l.commonF.Site("translatePeerCertificate", 122, 3), c.This, translate, func() error {
			out, err = l.translatePeerCertificate(c.Argument(0))
			return err
		})
	}); err != nil {
		return err
	}
	translate = translate.Keep()
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"SecureContext", ctor}, {"createSecureContext", create}, {"translatePeerCertificate", translate}} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// toV is the protocol version constant of v, or of def when v is undefined or null.
func (l *tlsLib) toV(which string, v, def js.Value) (js.Value, error) {
	if v.IsNullish() {
		v = def
	}
	if v.IsString() {
		switch v.String() {
		case "TLSv1":
			return l.num(tls1Version), nil
		case "TLSv1.1":
			return l.num(tls11Version), nil
		case "TLSv1.2":
			return l.num(tls12Version), nil
		case "TLSv1.3":
			return l.num(tls13Version), nil
		}
	}
	return js.Value{}, l.commonF.In("toV", 65, 9, func() error {
		return l.throwNew("ERR_TLS_INVALID_PROTOCOL_VERSION", v, which)
	})
}

// secureContextCall is the function SecureContext(secureProtocol, secureOptions, minVersion,
// maxVersion), which makes its object even when called without new.
func (l *tlsLib) secureContextCall(c js.FunctionCall) (js.Value, error) {
	r, f := l.r, l.commonF
	args := []js.Value{c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)}
	is, err := r.InstanceOf(c.This, l.secureContext)
	if err != nil {
		return js.Value{}, err
	}
	if !is {
		var out js.Value
		return out, r.InFrameOf(f.Site("SecureContext", 74, 12), c.This, l.secureContext, func() (err error) {
			out, err = r.Construct(l.secureContext, l.secureContext, args...)
			return err
		})
	}
	construct := !c.NewTarget.IsUndefined()
	body := func() error { return l.initSecureContext(construct, c.This, args[0], args[1], args[2], args[3]) }
	if !construct {
		return js.Value{}, r.InFrameOf(f.Site("SecureContext", 78, 3), c.This, l.secureContext, body)
	}
	return js.Value{}, f.Construct("SecureContext", 78, 3, c.This, body)
}

// initSecureContext is SecureContext's body on this, a SecureContext.
func (l *tlsLib) initSecureContext(construct bool, this, secureProtocol, secureOptions, minVersion, maxVersion js.Value) error {
	r, f := l.r, l.commonF
	at := func(line, col int) {
		if construct {
			f.ConstructAt("SecureContext", line, col)
		} else {
			f.At("SecureContext", line, col)
		}
	}
	if secureProtocol.ToBoolean() {
		if !minVersion.IsNullish() {
			at(80, 13)
			return l.throwNew("ERR_TLS_PROTOCOL_VERSION_CONFLICT", minVersion, secureProtocol)
		}
		if !maxVersion.IsNullish() {
			at(82, 13)
			return l.throwNew("ERR_TLS_PROTOCOL_VERSION_CONFLICT", maxVersion, secureProtocol)
		}
	}
	at(85, 18)
	native, err := r.Construct(l.nativeSecureContext, l.nativeSecureContext)
	if err != nil {
		return err
	}
	if err := l.set(this, "context", native); err != nil {
		return err
	}
	at(86, 16)
	context, err := l.get(this, "context")
	if err != nil {
		return err
	}
	init, err := l.get(context, "init")
	if err != nil {
		return err
	}
	tls, err := l.tls()
	if err != nil {
		return err
	}
	at(87, 52)
	def, err := tls.Get("DEFAULT_MIN_VERSION")
	if err != nil {
		return err
	}
	at(87, 21)
	min, err := l.toV("minimum", minVersion, def)
	if err != nil {
		return err
	}
	at(88, 52)
	if def, err = tls.Get("DEFAULT_MAX_VERSION"); err != nil {
		return err
	}
	at(88, 21)
	max, err := l.toV("maximum", maxVersion, def)
	if err != nil {
		return err
	}
	at(86, 16)
	if _, err := l.call(init, context, "this.context.init", secureProtocol, min, max); err != nil {
		return err
	}
	if !secureOptions.ToBoolean() {
		return nil
	}
	at(91, 5)
	if err := nerrors.ValidateInteger(r, secureOptions, "secureOptions"); err != nil {
		return err
	}
	at(92, 18)
	if context, err = l.get(this, "context"); err != nil {
		return err
	}
	_, err = l.invoke(context, "setOptions", "this.context.setOptions", secureOptions)
	return err
}

// createSecureContext is createSecureContext(options).
func (l *tlsLib) createSecureContext(options js.Value) (js.Value, error) {
	r, f := l.r, l.commonF
	at := func(line, col int) { f.At("createSecureContext", line, col) }
	if !options.ToBoolean() {
		options = l.emptyObject
	}
	var fields [5]js.Value
	for i, k := range []string{"honorCipherOrder", "minVersion", "maxVersion", "secureProtocol", "secureOptions"} {
		v, err := options.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		fields[i] = v
	}
	honorCipherOrder, minVersion, maxVersion, secureProtocol, secureOptions := fields[0], fields[1], fields[2], fields[3], fields[4]
	if honorCipherOrder.ToBoolean() {
		at(108, 22)
		n, err := r.ToNumeric(secureOptions)
		if err != nil {
			return js.Value{}, err
		}
		if n.IsBigInt() {
			return js.Value{}, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		i, err := n.ToInt32()
		if err != nil {
			return js.Value{}, err
		}
		secureOptions = l.num(float64(i | sslOpCipherServerPreference))
	}
	at(110, 13)
	c, err := r.Construct(l.secureContext, l.secureContext, secureProtocol, secureOptions, minVersion, maxVersion)
	if err != nil {
		return js.Value{}, err
	}
	at(113, 27)
	context, err := l.get(c, "context")
	if err != nil {
		return js.Value{}, err
	}
	at(113, 3)
	return c, l.configureSecureContext(context, options, js.Value{})
}

// translatePeerCertificate turns a certificate object's issuerCertificate chain and its
// infoAccess text into the objects node gives a user.
func (l *tlsLib) translatePeerCertificate(c js.Value) (js.Value, error) {
	r, f := l.r, l.commonF
	at := func(line, col int) { f.At("translatePeerCertificate", line, col) }
	if !c.ToBoolean() {
		return l.null, nil
	}
	at(125, 9)
	issuer, err := l.get(c, "issuerCertificate")
	if err != nil {
		return js.Value{}, err
	}
	if !issuer.IsNullish() {
		at(125, 41)
		if issuer, err = l.get(c, "issuerCertificate"); err != nil {
			return js.Value{}, err
		}
		if !issuer.StrictEquals(c) {
			at(126, 54)
			if issuer, err = l.get(c, "issuerCertificate"); err != nil {
				return js.Value{}, err
			}
			at(126, 27)
			var t js.Value
			if err := f.In("translatePeerCertificate", 122, 3, func() (err error) {
				t, err = l.translatePeerCertificate(issuer)
				return err
			}); err != nil {
				return js.Value{}, err
			}
			at(126, 25)
			if err := l.set(c, "issuerCertificate", t); err != nil {
				return js.Value{}, err
			}
		}
	}
	at(128, 9)
	info, err := l.get(c, "infoAccess")
	if err != nil || info.IsNullish() {
		return c, err
	}
	at(129, 20)
	if info, err = l.get(c, "infoAccess"); err != nil {
		return js.Value{}, err
	}
	at(130, 18)
	access, err := r.NewObjectWithPrototype(l.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := l.set(c, "infoAccess", access); err != nil {
		return js.Value{}, err
	}
	at(133, 10)
	replace, err := l.get(info, "replace")
	if err != nil {
		return js.Value{}, err
	}
	re, err := l.regExp(`([^\n:]*):([^\n]*)(?:\n|$)`, "g")
	if err != nil {
		return js.Value{}, err
	}
	add, err := l.closure(&l.infoAccessT, "", 3, l.infoAccessCall, c)
	if err != nil {
		return js.Value{}, err
	}
	_, err = l.call(replace, info, "info.replace", re, add)
	return c, err
}

// addInfoAccess is the replace callback of translatePeerCertificate: key's value val, which
// JSON-quoted text is parsed from, added to c.infoAccess[key].
func (l *tlsLib) addInfoAccess(c, key, val js.Value) error {
	r, f := l.r, l.commonF
	at := func(line, col int) { f.At("", line, col) }
	code, err := l.invoke(val, "charCodeAt", "val.charCodeAt", l.num(0))
	if err != nil {
		return err
	}
	if code.StrictEquals(l.num(0x22)) {
		at(141, 28)
		if val, err = r.Call(l.jsonParse, js.Value{}, val); err != nil {
			return err
		}
	}
	at(143, 28)
	access, err := l.get(c, "infoAccess")
	if err != nil {
		return err
	}
	has, err := access.Has(key)
	if err != nil {
		return err
	}
	if has {
		at(144, 34)
		if access, err = l.get(c, "infoAccess"); err != nil {
			return err
		}
		list, err := goutil.Get(r, access, key)
		if err != nil {
			return err
		}
		at(144, 40)
		_, err = l.invoke(list, "push", "c.infoAccess[key].push", val)
		return err
	}
	at(146, 40)
	if access, err = l.get(c, "infoAccess"); err != nil {
		return err
	}
	list, err := r.NewArray(val)
	if err != nil {
		return err
	}
	return goutil.Set(r, access, key, list)
}

// infoAccessCall is translatePeerCertificate's replace callback (all, key, val), the certificate
// the function's data.
func (l *tlsLib) infoAccessCall(a js.FunctionCall) (js.Value, error) {
	return js.Value{}, l.commonF.In("", 135, 28, func() error {
		return l.addInfoAccess(a.Data, a.Argument(1), a.Argument(2))
	})
}
