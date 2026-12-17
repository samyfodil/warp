package tls

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/tls/secure-context: configSecureContext, which applies createSecureContext's options to
// a native SecureContext.

func loadConfig(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/crypto/util")
	if err != nil {
		return err
	}
	if l.toBuf, err = util.Get("toBuf"); err != nil {
		return err
	}
	l.toBuf = l.toBuf.Keep()
	configure, err := l.fn("configSecureContext", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, l.configF.In("configSecureContext", 130, 3, func() error {
			return l.configure(c.Argument(0), c.Argument(1), c.Argument(2))
		})
	})
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("configSecureContext", configure); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// configureSecureContext is _tls_common's configSecureContext(context, options): the call, in its
// frame, of the function this module exports.
func (l *tlsLib) configureSecureContext(context, options, name js.Value) error {
	return l.configF.In("configSecureContext", 130, 3, func() error { return l.configure(context, options, name) })
}

// keyOrCertTypes are the types validateKeyOrCertOption names.
var keyOrCertTypes = []string{"string", "Buffer", "TypedArray", "DataView"}

// engineTypes are the types the engine options' errors name.
var engineTypes = []string{"string", "null", "undefined"}

// validateKeyOrCertOption throws unless value is a string or an ArrayBufferView.
func (l *tlsLib) validateKeyOrCertOption(name string, value js.Value) error {
	if value.IsString() || value.IsArrayBufferView() {
		return nil
	}
	return l.configF.In("validateKeyOrCertOption", 76, 11, func() error {
		return nerrors.ArgType(l.r, name, keyOrCertTypes, value)
	})
}

// eachCert is addCACerts (method addCACert, at line 61) or setCerts (setCert, at 68): each of
// certs, checked, given to context.
func (l *tlsLib) eachCert(fname string, line int, context, certs js.Value, name, method string) error {
	f := l.configF
	return f.In(fname, line, 3, func() error {
		data, err := l.r.NewArray(context, l.str(name))
		if err != nil {
			return err
		}
		t := &l.caCertT
		if line != 61 {
			t = &l.certT
		}
		cb, err := l.closure(t, "", 1, l.certCallback(line, method), data)
		if err != nil {
			return err
		}
		_, err = l.r.Call(l.forEach, js.Value{}, certs, cb)
		return err
	})
}

// setKey checks key and passphrase and gives them to context.
func (l *tlsLib) setKey(context, key, passphrase js.Value, name string) error {
	f := l.configF
	return f.In("setKey", 90, 3, func() error {
		if err := l.validateKeyOrCertOption(name+".key", key); err != nil {
			return err
		}
		if !passphrase.IsNullish() {
			f.At("setKey", 92, 5)
			if err := nerrors.ValidateString(l.r, passphrase, name+".passphrase"); err != nil {
				return err
			}
		}
		f.At("setKey", 93, 11)
		_, err := l.invoke(context, "setKey", "context.setKey", key, passphrase)
		return err
	})
}

// defaultCiphers is require('tls').DEFAULT_CIPHERS.
func (l *tlsLib) defaultCiphers() (js.Value, error) {
	tls, err := l.tls()
	if err != nil {
		return js.Value{}, err
	}
	return tls.Get("DEFAULT_CIPHERS")
}

// processCiphers splits ciphers (the default list when falsy) into the TLSv1.2 cipher list and the
// TLSv1.3 suites, whose names start with TLS_.
func (l *tlsLib) processCiphers(ciphers js.Value, name string) (list, suites string, err error) {
	f := l.configF
	err = f.In("processCiphers", 97, 13, func() error {
		if !ciphers.ToBoolean() {
			f.At("processCiphers", 97, 45)
			var err error
			if ciphers, err = l.defaultCiphers(); err != nil {
				return err
			}
			f.At("processCiphers", 97, 13)
		}
		parts, err := l.r.Call(l.split, js.Value{}, ciphers, l.key(":"))
		if err != nil {
			return err
		}
		n, err := parts.Length()
		if err != nil {
			return err
		}
		var ls, ss []string
		for i := range n {
			v, err := parts.GetIndex(i)
			if err != nil {
				return err
			}
			switch s := v.String(); {
			case s == "":
			case strings.HasPrefix(s, "TLS_"), strings.HasPrefix(s, "!TLS_"):
				ss = append(ss, s)
			default:
				ls = append(ls, s)
			}
		}
		list, suites = strings.Join(ls, ":"), strings.Join(ss, ":")
		if list == "" && suites == "" {
			f.At("processCiphers", 124, 11)
			return nerrors.ArgValue(l.r, name, parts, "")
		}
		return nil
	})
	return list, suites, err
}

// configure is configSecureContext(context, options = kEmptyObject, name = 'options').
func (l *tlsLib) configure(context, options, nameV js.Value) error {
	r, f := l.r, l.configF
	at := func(line, col int) { f.At("configSecureContext", line, col) }
	if options.IsUndefined() {
		options = l.emptyObject
	}
	name := "options"
	if !nameV.IsUndefined() {
		var err error
		if name, err = nameV.ToString(); err != nil {
			return err
		}
	}
	if err := nerrors.ValidateObject(r, options, name, 0); err != nil {
		return err
	}
	at(132, 9)
	var o struct {
		allowPartialTrustChain, ca, cert, ciphers, clientCertEngine, crl, dhparam, ecdhCurve js.Value
		key, passphrase, pfx, privateKeyIdentifier, privateKeyEngine, sessionIdContext       js.Value
		sessionTimeout, sigalgs, ticketKeys                                                  js.Value
	}
	for _, p := range []struct {
		key string
		v   *js.Value
		def func() (js.Value, error)
	}{
		{"allowPartialTrustChain", &o.allowPartialTrustChain, nil}, {"ca", &o.ca, nil}, {"cert", &o.cert, nil},
		{"ciphers", &o.ciphers, l.defaultCiphers}, {"clientCertEngine", &o.clientCertEngine, nil}, {"crl", &o.crl, nil},
		{"dhparam", &o.dhparam, nil}, {"ecdhCurve", &o.ecdhCurve, l.defaultEcdhCurve}, {"key", &o.key, nil},
		{"passphrase", &o.passphrase, nil}, {"pfx", &o.pfx, nil}, {"privateKeyIdentifier", &o.privateKeyIdentifier, nil},
		{"privateKeyEngine", &o.privateKeyEngine, nil}, {"sessionIdContext", &o.sessionIdContext, nil},
		{"sessionTimeout", &o.sessionTimeout, nil}, {"sigalgs", &o.sigalgs, nil}, {"ticketKeys", &o.ticketKeys, nil},
	} {
		v, err := options.Get(p.key)
		if err != nil {
			return err
		}
		if v.IsUndefined() && p.def != nil {
			if v, err = p.def(); err != nil {
				return err
			}
		}
		*p.v = v
	}

	if !o.ciphers.IsNullish() {
		at(156, 5)
		if err := nerrors.ValidateString(r, o.ciphers, name+".ciphers"); err != nil {
			return err
		}
	}
	at(165, 7)
	list, suites, err := l.processCiphers(o.ciphers, name+".ciphers")
	if err != nil {
		return err
	}
	if suites != "" {
		at(168, 13)
		if _, err := l.invoke(context, "setCipherSuites", "context.setCipherSuites", l.str(suites)); err != nil {
			return err
		}
	}
	at(169, 11)
	if _, err := l.invoke(context, "setCiphers", "context.setCiphers", l.str(list)); err != nil {
		return err
	}
	if list == "" {
		at(172, 15)
		min, err := l.invoke(context, "getMinProto", "context.getMinProto")
		if err != nil {
			return err
		}
		if lt, err := less(min, l.num(tls13Version)); err != nil || !lt {
			if err != nil {
				return err
			}
		} else {
			at(173, 15)
			max, err := l.invoke(context, "getMaxProto", "context.getMaxProto")
			if err != nil {
				return err
			}
			if gt, err := less(l.num(tls12Version), max); err != nil {
				return err
			} else if gt {
				at(174, 13)
				if _, err := l.invoke(context, "setMinProto", "context.setMinProto", l.num(tls13Version)); err != nil {
					return err
				}
			}
		}
	}

	if o.ca.ToBoolean() {
		at(181, 25)
		certs, err := l.arrayOf(o.ca)
		if err != nil {
			return err
		}
		at(181, 5)
		if err := l.eachCert("addCACerts", 61, context, certs, name+".ca", "addCACert"); err != nil {
			return err
		}
	} else {
		at(183, 13)
		if _, err := l.invoke(context, "addRootCerts", "context.addRootCerts"); err != nil {
			return err
		}
	}
	if o.allowPartialTrustChain.ToBoolean() {
		at(187, 13)
		if _, err := l.invoke(context, "setAllowPartialTrustChain", "context.setAllowPartialTrustChain"); err != nil {
			return err
		}
	}
	if o.cert.ToBoolean() {
		at(191, 23)
		certs, err := l.arrayOf(o.cert)
		if err != nil {
			return err
		}
		at(191, 5)
		if err := l.eachCert("setCerts", 68, context, certs, name+".cert", "setCert"); err != nil {
			return err
		}
	}

	if o.key.ToBoolean() {
		at(199, 9)
		is, err := r.Call(l.isArray, js.Value{}, o.key)
		if err != nil {
			return err
		}
		if !is.ToBoolean() {
			at(209, 7)
			if err := l.setKey(context, o.key, o.passphrase, name); err != nil {
				return err
			}
		}
		for i := 0; is.ToBoolean(); i++ {
			at(200, 31)
			n, err := l.get(o.key, "length")
			if err != nil {
				return err
			}
			if lt, err := less(l.num(float64(i)), n); err != nil || !lt {
				if err != nil {
					return err
				}
				break
			}
			at(201, 21)
			val, err := o.key.GetIndex(int64(i))
			if err != nil {
				return err
			}
			at(203, 16)
			pem, err := l.optional(val, "pem", val)
			if err != nil {
				return err
			}
			at(205, 16)
			pass, err := l.optional(val, "passphrase", o.passphrase)
			if err != nil {
				return err
			}
			at(206, 9)
			if err := l.setKey(context, pem, pass, name); err != nil {
				return err
			}
		}
	}

	if !o.sigalgs.IsNullish() {
		at(214, 5)
		if err := nerrors.ValidateString(r, o.sigalgs, name+".sigalgs"); err != nil {
			return err
		}
		if o.sigalgs.String() == "" {
			at(217, 13)
			return nerrors.ArgValue(r, name+".sigalgs", o.sigalgs, "")
		}
		at(219, 13)
		if _, err := l.invoke(context, "setSigalgs", "context.setSigalgs", o.sigalgs); err != nil {
			return err
		}
	}

	if id, engine := o.privateKeyIdentifier, o.privateKeyEngine; !id.IsNullish() {
		if engine.IsNullish() {
			at(225, 13)
			return nerrors.ArgValue(r, name+".privateKeyEngine", engine, "")
		}
		if o.key.ToBoolean() {
			at(230, 13)
			return nerrors.ArgValue(r, name+".privateKeyIdentifier", id, "")
		}
		switch {
		case id.IsString() && engine.IsString():
			at(236, 19)
			set, err := l.get(context, "setEngineKey")
			if err != nil {
				return err
			}
			if !set.ToBoolean() {
				at(239, 15)
				return l.throwNew("ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED")
			}
			at(237, 17)
			if _, err := l.invoke(context, "setEngineKey", "context.setEngineKey", id, engine); err != nil {
				return err
			}
		case !id.IsString():
			at(241, 13)
			return nerrors.ArgType(r, name+".privateKeyIdentifier", engineTypes, id)
		default:
			at(245, 13)
			return nerrors.ArgType(r, name+".privateKeyEngine", engineTypes, engine)
		}
	}

	at(251, 3)
	if err := nerrors.ValidateString(r, o.ecdhCurve, name+".ecdhCurve"); err != nil {
		return err
	}
	at(252, 11)
	if _, err := l.invoke(context, "setECDHCurve", "context.setECDHCurve", o.ecdhCurve); err != nil {
		return err
	}

	if dh := o.dhparam; !dh.IsNullish() {
		at(255, 5)
		if err := l.validateKeyOrCertOption(name+".dhparam", dh); err != nil {
			return err
		}
		arg := dh
		if dh.IsString() && dh.String() == "auto" {
			arg = r.Bool(true)
		}
		at(256, 29)
		warning, err := l.invoke(context, "setDHParam", "context.setDHParam", arg)
		if err != nil {
			return err
		}
		if warning.ToBoolean() {
			at(258, 15)
			if _, err := l.invoke(l.process, "emitWarning", "process.emitWarning", warning, l.key("SecurityWarning")); err != nil {
				return err
			}
		}
	}

	if crl := o.crl; !crl.IsNullish() {
		at(262, 9)
		is, err := r.Call(l.isArray, js.Value{}, crl)
		if err != nil {
			return err
		}
		if is.ToBoolean() {
			for i := int64(0); ; i++ {
				at(263, 22)
				n, err := crl.Length()
				if err != nil {
					return err
				}
				if i >= n {
					break
				}
				val, err := crl.GetIndex(i)
				if err != nil {
					return err
				}
				at(264, 9)
				if err := l.validateKeyOrCertOption(name+".crl", val); err != nil {
					return err
				}
				at(265, 17)
				if _, err := l.invoke(context, "addCRL", "context.addCRL", val); err != nil {
					return err
				}
			}
		} else {
			at(268, 7)
			if err := l.validateKeyOrCertOption(name+".crl", crl); err != nil {
				return err
			}
			at(269, 15)
			if _, err := l.invoke(context, "addCRL", "context.addCRL", crl); err != nil {
				return err
			}
		}
	}

	if id := o.sessionIdContext; !id.IsNullish() {
		at(274, 5)
		if err := nerrors.ValidateString(r, id, name+".sessionIdContext"); err != nil {
			return err
		}
		at(275, 13)
		if _, err := l.invoke(context, "setSessionIdContext", "context.setSessionIdContext", id); err != nil {
			return err
		}
	}

	if pfx := o.pfx; !pfx.IsNullish() {
		at(279, 9)
		is, err := r.Call(l.isArray, js.Value{}, pfx)
		if err != nil {
			return err
		}
		switch {
		case is.ToBoolean():
			data, err := r.NewArray(context, o.passphrase)
			if err != nil {
				return err
			}
			cb, err := l.closure(&l.pfxT, "", 1, l.pfxCallback, data)
			if err != nil {
				return err
			}
			at(280, 7)
			if _, err := r.Call(l.forEach, js.Value{}, pfx, cb); err != nil {
				return err
			}
		case o.passphrase.ToBoolean():
			if err := l.loadPKCS12(context, "configSecureContext", 290, 15, 26, 38, pfx, o.passphrase); err != nil {
				return err
			}
		default:
			if err := l.loadPKCS12(context, "configSecureContext", 292, 15, 26, 0, pfx, js.Value{}); err != nil {
				return err
			}
		}
	}

	if engine := o.clientCertEngine; engine.IsString() {
		at(297, 24)
		set, err := l.get(context, "setClientCertEngine")
		if err != nil {
			return err
		}
		if !set.IsFunction() {
			at(298, 13)
			return l.throwNew("ERR_CRYPTO_CUSTOM_ENGINE_NOT_SUPPORTED")
		}
		at(300, 15)
		if _, err := l.invoke(context, "setClientCertEngine", "context.setClientCertEngine", engine); err != nil {
			return err
		}
	} else if !engine.IsNullish() {
		at(302, 11)
		return nerrors.ArgType(r, name+".clientCertEngine", engineTypes, engine)
	}

	if keys := o.ticketKeys; !keys.IsNullish() {
		at(308, 5)
		if err := nerrors.ValidateBuffer(r, keys, name+".ticketKeys"); err != nil {
			return err
		}
		at(309, 20)
		n, err := l.get(keys, "byteLength")
		if err != nil {
			return err
		}
		if !n.StrictEquals(l.num(48)) {
			at(312, 20)
			if n, err = l.get(keys, "byteLength"); err != nil {
				return err
			}
			at(310, 13)
			return nerrors.ArgValue(r, name+".ticketKeys", n, "must be exactly 48 bytes")
		}
		at(315, 13)
		if _, err := l.invoke(context, "setTicketKeys", "context.setTicketKeys", keys); err != nil {
			return err
		}
	}

	if timeout := o.sessionTimeout; !timeout.IsNullish() {
		at(319, 5)
		if err := nerrors.ValidateInt32(r, timeout, name+".sessionTimeout", 0, math.MaxInt32); err != nil {
			return err
		}
		at(320, 13)
		if _, err := l.invoke(context, "setSessionTimeout", "context.setSessionTimeout", timeout); err != nil {
			return err
		}
	}
	return nil
}

// optional is `val?.key !== undefined ? val.key : def`.
func (l *tlsLib) optional(val js.Value, key string, def js.Value) (js.Value, error) {
	if val.IsNullish() {
		return def, nil
	}
	v, err := val.Get(key)
	if err != nil || v.IsUndefined() {
		return def, err
	}
	return val.Get(key)
}

// defaultEcdhCurve is `require('tls').DEFAULT_ECDH_CURVE || 'auto'`.
func (l *tlsLib) defaultEcdhCurve() (js.Value, error) {
	tls, err := l.tls()
	if err != nil {
		return js.Value{}, err
	}
	v, err := tls.Get("DEFAULT_ECDH_CURVE")
	if err != nil || v.ToBoolean() {
		return v, err
	}
	return l.key("auto"), nil
}

// loadPKCS12 is `context.loadPKCS12(toBuf(raw))`, or with toBuf(pass) when
// passCol is not 0, on line at the columns of the call and of the two toBuf calls, in the frame of fname
// ("" for the forEach callback).
func (l *tlsLib) loadPKCS12(context js.Value, fname string, line, col, rawCol, passCol int, raw, pass js.Value) error {
	f := l.configF
	f.At(fname, line, col)
	load, err := l.get(context, "loadPKCS12")
	if err != nil {
		return err
	}
	f.At(fname, line, rawCol)
	buf, err := l.r.Call(l.toBuf, js.Value{}, raw)
	if err != nil {
		return err
	}
	args := []js.Value{buf}
	if passCol != 0 {
		f.At(fname, line, passCol)
		p, err := l.r.Call(l.toBuf, js.Value{}, pass)
		if err != nil {
			return err
		}
		args = append(args, p)
	}
	f.At(fname, line, col)
	_, err = l.call(load, context, "context.loadPKCS12", args...)
	return err
}

// certCallback is the forEach callback of the function at line (addCACerts, setCerts) handing
// each certificate to context's method, after checking it as the option named; the function's data
// holds the context and that name.
func (l *tlsLib) certCallback(line int, method string) js.Func {
	f := l.configF
	return func(c js.FunctionCall) (js.Value, error) {
		cert := c.Argument(0)
		context, err := c.Data.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		name, err := c.Data.GetIndex(1)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, f.In("", line+1, 5, func() error {
			if err := l.validateKeyOrCertOption(name.String(), cert); err != nil {
				return err
			}
			f.At("", line+2, 13)
			_, err := l.invoke(context, method, "context."+method, cert)
			return err
		})
	}
}

// pfxCallback is the forEach callback loading each of options.pfx into the context, with its own
// passphrase or the options'; the function's data holds the context and that passphrase.
func (l *tlsLib) pfxCallback(c js.FunctionCall) (js.Value, error) {
	f, val := l.configF, c.Argument(0)
	context, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	passphrase, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, f.In("", 281, 25, func() error {
		raw, err := l.get(val, "buf")
		if err != nil {
			return err
		}
		if !raw.ToBoolean() {
			raw = val
		}
		f.At("", 282, 26)
		pass, err := l.get(val, "passphrase")
		if err != nil {
			return err
		}
		if !pass.ToBoolean() {
			pass = passphrase
		}
		if pass.IsNullish() {
			return l.loadPKCS12(context, "", 286, 19, 30, 0, raw, js.Value{})
		}
		return l.loadPKCS12(context, "", 284, 19, 30, 42, raw, pass)
	})
}
