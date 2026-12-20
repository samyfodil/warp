package crypto

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/crypto/x509 (lib/internal/crypto/x509.js): X509Certificate over the binding's
// certificates. A certificate keeps each value it was asked for in its [kInternalState] map.
func init() {
	builtin.RegisterInternal("internal/crypto/x509", func(r *js.Runtime, module js.Value) error {
		l, err := x509Of(r)
		if err != nil {
			return err
		}
		return module.Set("exports", l.exports)
	})
}

type x509LibKey struct{}

type x509Lib struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames // node:internal/crypto/x509

	kInternalState, kHandle, transferMode    js.Value
	safeMap, buffer, inspect, emptyObject    js.Value
	parseX509, isKeyObject, publicKeyObject  js.Value
	ctor, internalCtor, isX509Fn, exports    js.Value
	translate                                js.Value // lazyTranslatePeerCertificate, once read
	fns                                      map[string]*js.Value
}

// x509Of is the Runtime's internal/crypto/x509, which the crypto module makes as it loads.
func x509Of(r *js.Runtime) (*x509Lib, error) {
	if l, ok := r.Data(x509LibKey{}).(*x509Lib); ok {
		return l, nil
	}
	b, err := moduleBinding(r)
	if err != nil {
		return nil, err
	}
	if l, ok := r.Data(x509LibKey{}).(*x509Lib); ok {
		return l, nil
	}
	l, err := newX509Lib(r, b)
	if err != nil {
		return nil, err
	}
	r.SetData(x509LibKey{}, l)
	return l, nil
}

func newX509Lib(r *js.Runtime, b *binding) (*x509Lib, error) {
	u, err := utilOf(r)
	if err != nil {
		return nil, err
	}
	l := &x509Lib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/crypto/x509"),
		kHandle: u.kHandle, buffer: u.buffer, fns: map[string]*js.Value{}}
	if l.kInternalState, err = r.NewSymbol("kInternalState"); err != nil {
		return nil, err
	}
	l.kInternalState = l.kInternalState.Keep()
	if l.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	cb, err := builtinCrypto(r)
	if err != nil {
		return nil, err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return nil, err
	}
	insp, err := builtin.Require(r, "internal/util/inspect")
	if err != nil {
		return nil, err
	}
	syms, err := builtin.Binding(r, "symbols")
	if err != nil {
		return nil, err
	}
	var kInspect, kClone, kDeserialize js.Value
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&l.safeMap, prim, "SafeMap"}, {&l.parseX509, cb, "parseX509"}, {&l.emptyObject, util, "kEmptyObject"},
		{&kInspect, util, "customInspectSymbol"}, {&l.inspect, insp, "inspect"},
		{&kClone, syms, "messaging_clone_symbol"}, {&kDeserialize, syms, "messaging_deserialize_symbol"},
		{&l.isKeyObject, b.keys, "isKeyObject"}, {&l.publicKeyObject, b.keys, "PublicKeyObject"},
	} {
		v, err := p.from.Get(p.name)
		if err != nil {
			return nil, err
		}
		*p.dst = v.Keep()
	}
	if l.isX509Fn, err = l.l.Function("isX509Certificate", 1, func(c js.FunctionCall) (js.Value, error) {
		return l.isX509(c.This, c.Argument(0))
	}); err != nil {
		return nil, err
	}
	l.isX509Fn = l.isX509Fn.Keep()
	if err := l.defineClasses(kInspect, kClone, kDeserialize); err != nil {
		return nil, err
	}
	exports, err := r.NewObject()
	if err != nil {
		return nil, err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"X509Certificate", l.ctor}, {"InternalX509Certificate", l.internalCtor}, {"isX509Certificate", l.isX509Fn}} {
		if err := l.l.Define(exports, e.name, e.v); err != nil {
			return nil, err
		}
	}
	l.exports = exports.Keep()
	return l, nil
}

// method is the class body's method key, its function named name, kept as the callee of its frames.
func (l *x509Lib) method(key any, name string, length int, fn js.Func) goutil.Method {
	p := new(js.Value)
	l.fns[name] = p
	return goutil.NewMethod(key, name, length, fn).Into(p)
}

// callee is the class body's function named name.
func (l *x509Lib) callee(name string) js.Value {
	if p := l.fns[name]; p != nil {
		return *p
	}
	return js.Value{}
}

func (l *x509Lib) defineClasses(kInspect, kClone, kDeserialize js.Value) error {
	r := l.r
	ctor, err := goutil.Class(r, "X509Certificate", 1, r.NewScopedFunction, l.construct)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	// getter is `get name()` at line, its value read by read and kept at end.
	getter := func(name string, line, end int, read func(x *goutil.Run, this js.Value) js.Value) goutil.Method {
		fn := "get " + name
		return l.method(name, fn, 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			return l.cached(fn, name, line, end, this, func(x *goutil.Run) js.Value { return read(x, this) })
		})
	}
	// plain is a getter reading this[kHandle][name]().
	plain := func(name string, line int) goutil.Method {
		return getter(name, line, line+4, func(x *goutil.Run, this js.Value) js.Value {
			return l.onHandle(x, this, line+3, 19, 29, name)
		})
	}
	err = goutil.DefineMethods(r, proto,
		l.method(kInspect, "[nodejs.util.inspect.custom]", 2, l.inspectCustom),
		l.method(kClone, "[messaging_clone_symbol]", 0, l.clone),
		l.method(kDeserialize, "[messaging_deserialize_symbol]", 1, l.deserialize),
		plain("subject", 160), plain("subjectAltName", 169), plain("issuer", 178),
		getter("issuerCertificate", 187, 193, l.issuerCertificate),
		plain("infoAccess", 198), plain("validFrom", 207), plain("validTo", 216), plain("validFromDate", 225),
		plain("validToDate", 234), plain("fingerprint", 243), plain("fingerprint256", 252),
		plain("fingerprint512", 261), plain("keyUsage", 270), plain("serialNumber", 279), plain("raw", 288),
		getter("publicKey", 297, 301, func(x *goutil.Run, this js.Value) js.Value {
			return x.Construct(300, 15, l.publicKeyObject, l.onHandle(x, this, 300, 39, 49, "publicKey"))
		}),
		l.method("toString", "toString", 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			return l.cached("toString", "pem", 306, 310, this, func(x *goutil.Run) js.Value {
				return l.onHandle(x, this, 309, 19, 29, "pem")
			})
		}),
		l.method("toJSON", "toJSON", 0, func(c js.FunctionCall) (js.Value, error) {
			this := c.This
			return l.l.In(l.f, "toJSON", 317, 26, this, l.callee("toJSON"), func(x *goutil.Run) js.Value {
				return x.Invoke(317, 26, this, "toString", "this.toString")
			})
		}),
		getter("ca", 319, 323, func(x *goutil.Run, this js.Value) js.Value {
			return l.onHandle(x, this, 322, 19, 29, "checkCA")
		}),
		l.method("checkHost", "checkHost", 2, func(c js.FunctionCall) (js.Value, error) {
			return l.check(c, "checkHost", "name", 329, 330, 42)
		}),
		l.method("checkEmail", "checkEmail", 2, func(c js.FunctionCall) (js.Value, error) {
			return l.check(c, "checkEmail", "email", 334, 335, 44)
		}),
		l.method("checkIP", "checkIP", 2, func(c js.FunctionCall) (js.Value, error) {
			return l.check(c, "checkIP", "ip", 339, 345, 38)
		}),
		l.method("checkIssued", "checkIssued", 1, l.checkIssued),
		l.method("checkPrivateKey", "checkPrivateKey", 1, func(c js.FunctionCall) (js.Value, error) {
			return l.keyCheck(c, "checkPrivateKey", "private", 354, 46)
		}),
		l.method("verify", "verify", 1, func(c js.FunctionCall) (js.Value, error) {
			return l.keyCheck(c, "verify", "public", 362, 37)
		}),
		l.method("toLegacyObject", "toLegacyObject", 0, l.toLegacyObject),
	)
	if err != nil {
		return err
	}
	internal, err := goutil.Class(r, "InternalX509Certificate", 1, r.NewScopedFunction, l.constructInternal)
	if err != nil {
		return err
	}
	iproto, err := internal.Get("prototype")
	if err != nil {
		return err
	}
	if err := iproto.Set("constructor", ctor); err != nil {
		return err
	}
	if err := iproto.SetPrototype(proto); err != nil {
		return err
	}
	l.ctor, l.internalCtor = ctor.Keep(), internal.Keep()
	return nil
}

// initState is the class body's field [kInternalState] = new SafeMap(), at line.
func (l *x509Lib) initState(x *goutil.Run, line int, this js.Value) {
	state := x.Construct(line, 22, l.safeMap)
	x.Do(line, 3, func() (js.Value, error) {
		return js.Value{}, this.DefineDataProperty(l.kInternalState, state, true, true, true)
	})
}

// markCloneable is markTransferMode(this, true, false) at line.
func (l *x509Lib) markCloneable(x *goutil.Run, line int, this js.Value) {
	x.Do(line, 5, func() (js.Value, error) { return js.Value{}, this.SetKey(l.transferMode, l.r.Number(2)) })
}

// construct is new X509Certificate(buffer).
func (l *x509Lib) construct(c js.FunctionCall) (js.Value, error) {
	this := c.This
	x := &goutil.Run{L: l.l, F: l.f, Name: "X509Certificate", Ctor: true}
	err := l.f.Construct("X509Certificate", 107, 22, this, func() error {
		l.initState(x, 107, this)
		buffer := c.Argument(0)
		if buffer.IsString() {
			buffer = x.Invoke(111, 23, l.buffer, "from", "Buffer.from", buffer)
		}
		if x.Err == nil && !buffer.IsArrayBufferView() {
			x.Do(113, 13, func() (js.Value, error) {
				return js.Value{}, nerrors.ArgType(l.r, "buffer", []string{"string", "Buffer", "TypedArray", "DataView"}, buffer)
			})
		}
		l.markCloneable(x, 118, this)
		handle := x.Call(119, 21, l.parseX509, js.Value{}, "parseX509", buffer)
		x.SetK(119, 19, this, l.kHandle, handle)
		return x.Err
	})
	return this, err
}

// constructInternal is new InternalX509Certificate(handle).
func (l *x509Lib) constructInternal(c js.FunctionCall) (js.Value, error) {
	this := c.This
	x := &goutil.Run{L: l.l, F: l.f, Name: "InternalX509Certificate", Ctor: true}
	err := l.f.Construct("InternalX509Certificate", 98, 22, this, func() error {
		l.initState(x, 98, this)
		l.markCloneable(x, 101, this)
		x.SetK(102, 19, this, l.kHandle, c.Argument(0))
		return x.Err
	})
	return this, err
}

// isX509 is isX509Certificate(value), called on this.
func (l *x509Lib) isX509(this, value js.Value) (js.Value, error) {
	return l.l.In(l.f, "isX509Certificate", 65, 15, this, l.isX509Fn, func(x *goutil.Run) js.Value {
		return x.Bool(!x.GetK(65, 15, value, l.kInternalState).IsUndefined())
	})
}

// getFlags is getFlags(options): the X509_CHECK_FLAG_ bits options asks for.
func (l *x509Lib) getFlags(options js.Value) (js.Value, error) {
	r := l.r
	return l.l.In(l.f, "getFlags", 69, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if options.IsUndefined() {
			options = l.emptyObject
		}
		x.Do(69, 3, func() (js.Value, error) { return js.Value{}, nerrors.ValidateObject(r, options, "options", 0) })
		copied := x.Do(76, 7, func() (js.Value, error) {
			o, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			return o, o.CopyDataProperties(options)
		})
		var members [5]js.Value
		for i, m := range [...]struct {
			key string
			def js.Value
		}{
			{"subject", x.Str("default")}, {"wildcards", x.Bool(true)}, {"partialWildcards", x.Bool(true)},
			{"multiLabelWildcards", x.Bool(false)}, {"singleLabelSubdomains", x.Bool(false)},
		} {
			if members[i] = x.Get(71+i, 5, copied, m.key); members[i].IsUndefined() {
				members[i] = m.def
			}
		}
		subject := members[0]
		x.Do(78, 3, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(r, subject, "options.subject") })
		for i, name := range [...]string{"wildcards", "partialWildcards", "multiLabelWildcards", "singleLabelSubdomains"} {
			v := members[i+1]
			x.Do(79+i, 3, func() (js.Value, error) { return js.Value{}, nerrors.ValidateBoolean(r, v, "options."+name) })
		}
		if x.Err != nil {
			return js.Value{}
		}
		flags := 0
		switch subject.String() {
		case "default":
		case "always":
			flags |= checkAlwaysSubject
		case "never":
			flags |= checkNeverSubject
		default:
			x.Do(88, 13, func() (js.Value, error) { return js.Value{}, nerrors.ArgValue(r, "options.subject", subject, "") })
			return js.Value{}
		}
		for i, f := range [...]struct {
			bit int
			on  bool
		}{{checkNoWildcards, false}, {checkNoPartialWildcards, false}, {checkMultiLabel, true}, {checkSingleLabelSubdom, true}} {
			if members[i+1].ToBoolean() == f.on {
				flags |= f.bit
			}
		}
		return x.Number(float64(flags))
	})
}

// cached is the body of the method or getter fn at line: this[kInternalState].get(key), or, when
// that is undefined, read's value, kept by this[kInternalState].set(key, value) at end.
func (l *x509Lib) cached(fn, key string, line, end int, this js.Value, read func(x *goutil.Run) js.Value) (js.Value, error) {
	return l.l.In(l.f, fn, line+1, 38, this, l.callee(fn), func(x *goutil.Run) js.Value {
		state := x.GetK(line+1, 21, this, l.kInternalState)
		value := x.Invoke(line+1, 38, state, "get", "this[kInternalState].get", x.Str(key))
		if x.Err != nil || !value.IsUndefined() {
			return value
		}
		value = read(x)
		state = x.GetK(end, 11, this, l.kInternalState)
		x.Invoke(end, 28, state, "set", "this[kInternalState].set", x.Str(key), value)
		return value
	})
}

// onHandle is this[kHandle].method(...args): the handle read at line:get (the [), the method read
// and called at line:at.
func (l *x509Lib) onHandle(x *goutil.Run, this js.Value, line, get, at int, method string, args ...js.Value) js.Value {
	handle := x.GetK(line, get, this, l.kHandle)
	return x.Invoke(line, at, handle, method, "this[kHandle]."+method, args...)
}

// issuerCertificate is the issuerCertificate getter's value: an InternalX509Certificate of the
// handle's issuer, or undefined.
func (l *x509Lib) issuerCertificate(x *goutil.Run, this js.Value) js.Value {
	cert := l.onHandle(x, this, 190, 24, 34, "getIssuerCert")
	if x.Err != nil || !cert.ToBoolean() {
		return js.Value{}
	}
	return x.Construct(192, 17, l.internalCtor, l.onHandle(x, this, 192, 49, 59, "getIssuerCert"))
}

// check is the method fn(value, options): validateString(value, name) at validate, then
// this[kHandle][fn](value, getFlags(options)) at line, getFlags called at flagsCol.
func (l *x509Lib) check(c js.FunctionCall, fn, name string, validate, line, flagsCol int) (js.Value, error) {
	this, value, options := c.This, c.Argument(0), c.Argument(1)
	return l.l.In(l.f, fn, validate, 5, this, l.callee(fn), func(x *goutil.Run) js.Value {
		x.Do(validate, 5, func() (js.Value, error) { return js.Value{}, nerrors.ValidateString(l.r, value, name) })
		handle := x.GetK(line, 16, this, l.kHandle)
		f := x.Get(line, 26, handle, fn)
		flags := x.Do(line, flagsCol, func() (js.Value, error) { return l.getFlags(options) })
		return x.CallFn(line, 26, f, handle, "this[kHandle]."+fn, value, flags)
	})
}

// checkIssued is checkIssued(otherCert).
func (l *x509Lib) checkIssued(c js.FunctionCall) (js.Value, error) {
	this, other := c.This, c.Argument(0)
	return l.l.In(l.f, "checkIssued", 349, 10, this, l.callee("checkIssued"), func(x *goutil.Run) js.Value {
		is := x.Do(349, 10, func() (js.Value, error) { return l.isX509(js.Value{}, other) })
		if x.Err == nil && !is.ToBoolean() {
			x.Do(350, 13, func() (js.Value, error) {
				return js.Value{}, nerrors.ArgType(l.r, "otherCert", []string{"X509Certificate"}, other)
			})
		}
		handle := x.GetK(351, 16, this, l.kHandle)
		f := x.Get(351, 26, handle, "checkIssued")
		h := x.GetK(351, 47, other, l.kHandle)
		return x.CallFn(351, 26, f, handle, "this[kHandle].checkIssued", h)
	})
}

// keyCheck is the method fn(pkey) at line, for a KeyObject pkey of type typ:
// this[kHandle][fn](pkey[kHandle]), pkey[kHandle] read at pkeyCol.
func (l *x509Lib) keyCheck(c js.FunctionCall, fn, typ string, line, pkeyCol int) (js.Value, error) {
	this, pkey := c.This, c.Argument(0)
	return l.l.In(l.f, fn, line+1, 10, this, l.callee(fn), func(x *goutil.Run) js.Value {
		is := x.Call(line+1, 10, l.isKeyObject, js.Value{}, "isKeyObject", pkey)
		if x.Err == nil && !is.ToBoolean() {
			x.Do(line+2, 13, func() (js.Value, error) {
				return js.Value{}, nerrors.ArgType(l.r, "pkey", []string{"KeyObject"}, pkey)
			})
			return js.Value{}
		}
		if t := x.Get(line+3, 14, pkey, "type"); x.Err == nil && !goutil.Is(t, typ) {
			x.Do(line+4, 13, func() (js.Value, error) { return js.Value{}, nerrors.ArgValue(l.r, "pkey", pkey, "") })
			return js.Value{}
		}
		handle := x.GetK(line+5, 16, this, l.kHandle)
		f := x.Get(line+5, 26, handle, fn)
		h := x.GetK(line+5, pkeyCol, pkey, l.kHandle)
		return x.CallFn(line+5, 26, f, handle, "this[kHandle]."+fn, h)
	})
}

// toLegacyObject is toLegacyObject(): _tls_common's translatePeerCertificate of the handle's
// legacy object.
func (l *x509Lib) toLegacyObject(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return l.l.In(l.f, "toLegacyObject", 373, 5, this, l.callee("toLegacyObject"), func(x *goutil.Run) js.Value {
		if l.translate.IsNullish() {
			common := x.Do(374, 7, func() (js.Value, error) { return builtin.Require(l.r, "_tls_common") })
			if t := x.Get(374, 30, common, "translatePeerCertificate"); x.Err == nil {
				l.translate = t.Keep()
			}
		}
		legacy := l.onHandle(x, this, 375, 45, 55, "toLegacy")
		return x.Call(375, 12, l.translate, js.Value{}, "lazyTranslatePeerCertificate", legacy)
	})
}

// x509Inspected are the getters [inspect.custom] shows, in its literal's order (lines 132 on).
var (
	x509Inspected  = []string{"subject", "subjectAltName", "issuer", "infoAccess", "validFrom", "validTo", "validFromDate", "validToDate", "fingerprint", "fingerprint256", "fingerprint512", "keyUsage", "serialNumber"}
	x509InspectLit = goutil.NewLiteral(x509Inspected...)
	x509CloneLit   = goutil.NewLiteral("data", "deserializeInfo")
	x509DataLit    = goutil.NewLiteral("handle")
)

// inspectCustom is [inspect.custom](depth, options).
func (l *x509Lib) inspectCustom(c js.FunctionCall) (js.Value, error) {
	this, depth, options := c.This, c.Argument(0), c.Argument(1)
	const name = "[nodejs.util.inspect.custom]"
	return l.l.In(l.f, name, 123, 15, this, l.callee(name), func(x *goutil.Run) js.Value {
		if x.Lt(123, 15, depth, x.Number(0)) {
			return this
		}
		opts := x.Do(126, 18, func() (js.Value, error) {
			o, err := l.r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			return o, o.CopyDataProperties(options)
		})
		d := x.Get(128, 22, options, "depth")
		if x.Err != nil {
			return js.Value{}
		}
		if d.IsNullish() {
			d = x.Null()
		} else {
			d = x.Sub(128, 59, x.Get(128, 53, options, "depth"), x.Number(1))
		}
		x.Do(128, 7, func() (js.Value, error) { return js.Value{}, l.l.Define(opts, "depth", d) })
		values := make([]js.Value, len(x509Inspected))
		for i, k := range x509Inspected {
			values[i] = x.Get(132+i, 14+len(k), this, k)
		}
		s := x.Call(131, 31, l.inspect, js.Value{}, "inspect", x.New(x509InspectLit, values...), opts)
		return x.Add(131, 12, x.Str("X509Certificate "), s)
	})
}

// clone is [kClone](): the handle and where to find the class that takes it back.
func (l *x509Lib) clone(c js.FunctionCall) (js.Value, error) {
	this := c.This
	const name = "[messaging_clone_symbol]"
	return l.l.In(l.f, name, 149, 24, this, l.callee(name), func(x *goutil.Run) js.Value {
		handle := x.GetK(149, 24, this, l.kHandle)
		return x.New(x509CloneLit, x.New(x509DataLit, handle), x.Str("internal/crypto/x509:InternalX509Certificate"))
	})
}

// deserialize is [kDeserialize]({ handle }).
func (l *x509Lib) deserialize(c js.FunctionCall) (js.Value, error) {
	this, data := c.This, c.Argument(0)
	const name = "[messaging_deserialize_symbol]"
	return l.l.In(l.f, name, 156, 20, this, l.callee(name), func(x *goutil.Run) js.Value {
		handle := x.Do(156, 20, func() (js.Value, error) { return goutil.Destructure(l.r, data, "handle", "") })
		x.SetK(157, 19, this, l.kHandle, handle)
		return js.Value{}
	})
}
