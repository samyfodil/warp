package tls

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// tls: the module's constants and CA lists, convertALPNProtocols and checkServerIdentity, with
// _tls_common's and _tls_wrap's exports.

func loadTLS(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	l.tlsExports = exports.Keep()
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if _, err := l.invoke(util, "assertCrypto", "internalUtil.assertCrypto"); err != nil {
		return err
	}
	types, err := builtin.Require(r, "internal/util/types")
	if err != nil {
		return err
	}
	for _, x := range []struct {
		v    *js.Value
		from js.Value
		name string
	}{{&l.isArrayBufferView, types, "isArrayBufferView"}, {&l.isUint8Array, types, "isUint8Array"}} {
		v, err := x.from.Get(x.name)
		if err != nil {
			return err
		}
		*x.v = v.Keep()
	}
	if l.net, err = builtin.Require(r, "net"); err != nil {
		return err
	}
	l.net = l.net.Keep()
	options, err := builtin.Require(r, "internal/options")
	if err != nil {
		return err
	}
	if l.getOptionValue, err = options.Get("getOptionValue"); err != nil {
		return err
	}
	l.getOptionValue = l.getOptionValue.Keep()
	if l.cryptoBinding, err = builtin.Binding(r, "crypto"); err != nil {
		return err
	}
	l.cryptoBinding = l.cryptoBinding.Keep()
	cares, err := builtin.Binding(r, "cares_wrap")
	if err != nil {
		return err
	}
	if l.canonicalizeIP, err = cares.Get("canonicalizeIP"); err != nil {
		return err
	}
	l.canonicalizeIP = l.canonicalizeIP.Keep()
	common, err := builtin.Require(r, "_tls_common")
	if err != nil {
		return err
	}
	wrap, err := builtin.Require(r, "_tls_wrap")
	if err != nil {
		return err
	}
	pair, err := builtin.Require(r, "internal/tls/secure-pair")
	if err != nil {
		return err
	}
	if l.toLowerCase, err = l.fn("toLowerCase", 1, l.toLowerCaseCall); err != nil {
		return err
	}
	l.toLowerCase = l.toLowerCase.Keep()
	if l.altNamePattern, err = l.regExp(`^"(?:[^"\\\u0000-\u001f]|\\(?:["\\/bfnrt]|u[0-9a-fA-F]{4}))*"`, ""); err != nil {
		return err
	}
	l.altNamePattern = l.altNamePattern.Keep()

	set := func(name string, v js.Value) error { return exports.Set(name, v) }
	if err := set("CLIENT_RENEG_LIMIT", l.num(3)); err != nil {
		return err
	}
	if err := set("CLIENT_RENEG_WINDOW", l.num(600)); err != nil {
		return err
	}
	ciphers, err := l.optionValue("--tls-cipher-list")
	if err != nil {
		return err
	}
	if err := set("DEFAULT_CIPHERS", ciphers); err != nil {
		return err
	}
	if err := set("DEFAULT_ECDH_CURVE", l.key("auto")); err != nil {
		return err
	}
	min := "TLSv1.2"
	for _, o := range []struct{ flag, v string }{
		{"--tls-min-v1.0", "TLSv1"}, {"--tls-min-v1.1", "TLSv1.1"}, {"--tls-min-v1.2", "TLSv1.2"}, {"--tls-min-v1.3", "TLSv1.3"},
	} {
		on, err := l.optionValue(o.flag)
		if err != nil {
			return err
		}
		if on.ToBoolean() {
			min = o.v
			break
		}
	}
	if err := set("DEFAULT_MIN_VERSION", l.str(min)); err != nil {
		return err
	}
	max := "TLSv1.3"
	for _, o := range []struct{ flag, v string }{{"--tls-max-v1.3", "TLSv1.3"}, {"--tls-max-v1.2", "TLSv1.2"}} {
		on, err := l.optionValue(o.flag)
		if err != nil {
			return err
		}
		if on.ToBoolean() {
			max = o.v
			break
		}
	}
	if err := set("DEFAULT_MAX_VERSION", l.str(max)); err != nil {
		return err
	}

	ciphersFn, err := l.arrow("", 0, func(js.FunctionCall) (js.Value, error) {
		list, err := l.invoke(l.cryptoBinding, "getSSLCiphers", "getSSLCiphers")
		if err != nil {
			return js.Value{}, err
		}
		return l.invoke(util, "filterDuplicateStrings", "internalUtil.filterDuplicateStrings", list, r.Bool(true))
	})
	if err != nil {
		return err
	}
	getCiphers, err := l.invoke(util, "cachedResult", "internalUtil.cachedResult", ciphersFn)
	if err != nil {
		return err
	}
	if err := set("getCiphers", getCiphers); err != nil {
		return err
	}
	bundled, err := l.fn("cacheBundledRootCertificates", 0, func(js.FunctionCall) (js.Value, error) {
		return l.bundledCertificates()
	})
	if err != nil {
		return err
	}
	if err := exports.DefineAccessorProperty("rootCertificates", bundled, js.Value{}, true, false); err != nil {
		return err
	}

	var getCA, alpn, identity js.Value
	if getCA, err = l.fn("getCACertificates", 0, func(c js.FunctionCall) (out js.Value, err error) {
		return out, r.InFrameOf(l.tlsF.Site("getCACertificates", 158, 3), c.This, getCA, func() (err error) {
			out, err = l.caCertificates(c.Argument(0))
			return err
		})
	}); err != nil {
		return err
	}
	getCA = getCA.Keep()
	if err := set("getCACertificates", getCA); err != nil {
		return err
	}
	if alpn, err = l.fn("convertALPNProtocols", 2, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrameOf(l.tlsF.Site("convertALPNProtocols", 201, 7), c.This, alpn, func() error {
			return l.convertALPNProtocols(c.Argument(0), c.Argument(1))
		})
	}); err != nil {
		return err
	}
	alpn = alpn.Keep()
	if err := set("convertALPNProtocols", alpn); err != nil {
		return err
	}
	if identity, err = l.fn("checkServerIdentity", 2, func(c js.FunctionCall) (out js.Value, err error) {
		return out, r.InFrameOf(l.tlsF.Site("checkServerIdentity", 331, 24), c.This, identity, func() (err error) {
			out, err = l.checkServerIdentity(c.Argument(0), c.Argument(1))
			return err
		})
	}); err != nil {
		return err
	}
	identity = identity.Keep()
	if err := set("checkServerIdentity", identity); err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		from js.Value
		key  string
	}{
		{"createSecureContext", common, "createSecureContext"}, {"SecureContext", common, "SecureContext"},
		{"TLSSocket", wrap, "TLSSocket"}, {"Server", wrap, "Server"}, {"createServer", wrap, "createServer"},
		{"connect", wrap, "connect"},
	} {
		v, err := e.from.Get(e.key)
		if err != nil {
			return err
		}
		if err := set(e.name, v); err != nil {
			return err
		}
	}
	createPair, err := pair.Get("createSecurePair")
	if err != nil {
		return err
	}
	deprecated, err := l.invoke(util, "deprecate", "internalUtil.deprecate", createPair,
		l.key("tls.createSecurePair() is deprecated. Please use tls.TLSSocket instead."), l.key("DEP0064"))
	if err != nil {
		return err
	}
	return set("createSecurePair", deprecated)
}

// frozenList is `cache ||= ObjectFreeze(binding[getter]())`.
func (l *tlsLib) frozenList(cache *js.Value, have *bool, getter string) (js.Value, error) {
	if *have && cache.ToBoolean() {
		return *cache, nil
	}
	list, err := l.invoke(l.cryptoBinding, getter, getter)
	if err != nil {
		return js.Value{}, err
	}
	if list, err = l.r.Call(l.freeze, js.Value{}, list); err != nil {
		return js.Value{}, err
	}
	*cache, *have = list.Keep(), true
	return *cache, nil
}

func (l *tlsLib) bundledCertificates() (js.Value, error) {
	return l.frozenList(&l.bundledCAs, &l.haveBundledCAs, "getBundledRootCertificates")
}

func (l *tlsLib) extraCertificates() (js.Value, error) {
	return l.frozenList(&l.extraCAs, &l.haveExtraCAs, "getExtraCACertificates")
}

func (l *tlsLib) systemCertificates() (js.Value, error) {
	return l.frozenList(&l.systemCAs, &l.haveSystemCAs, "getSystemCACertificates")
}

// defaultCertificates is the bundled certificates (with the system's under --use-system-ca, none
// under --use-openssl-ca) and NODE_EXTRA_CA_CERTS's, frozen.
func (l *tlsLib) defaultCertificates() (js.Value, error) {
	if l.haveDefault {
		return l.defaultCAs, nil
	}
	list, err := l.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	l.defaultCAs, l.haveDefault = list.Keep(), true
	appendAll := func(from js.Value) error {
		n, err := from.Length()
		if err != nil {
			return err
		}
		for i := range n {
			v, err := from.GetIndex(i)
			if err != nil {
				return err
			}
			if err := list.Push(v); err != nil {
				return err
			}
		}
		return nil
	}
	openssl, err := l.optionValue("--use-openssl-ca")
	if err != nil {
		return js.Value{}, err
	}
	if !openssl.ToBoolean() {
		bundled, err := l.bundledCertificates()
		if err != nil {
			return js.Value{}, err
		}
		if err := appendAll(bundled); err != nil {
			return js.Value{}, err
		}
		system, err := l.optionValue("--use-system-ca")
		if err != nil {
			return js.Value{}, err
		}
		if system.ToBoolean() {
			certs, err := l.systemCertificates()
			if err != nil {
				return js.Value{}, err
			}
			if err := appendAll(certs); err != nil {
				return js.Value{}, err
			}
		}
	}
	env, err := l.process.Get("env")
	if err != nil {
		return js.Value{}, err
	}
	extra, err := env.Get("NODE_EXTRA_CA_CERTS")
	if err != nil {
		return js.Value{}, err
	}
	if extra.ToBoolean() {
		certs, err := l.extraCertificates()
		if err != nil {
			return js.Value{}, err
		}
		if err := appendAll(certs); err != nil {
			return js.Value{}, err
		}
	}
	_, err = l.r.Call(l.freeze, js.Value{}, list)
	return list, err
}

// caCertificates is getCACertificates(type = 'default').
func (l *tlsLib) caCertificates(typ js.Value) (js.Value, error) {
	if typ.IsUndefined() {
		typ = l.key("default")
	}
	if err := nerrors.ValidateString(l.r, typ, "type"); err != nil {
		return js.Value{}, err
	}
	switch typ.String() {
	case "default":
		return l.defaultCertificates()
	case "bundled":
		return l.bundledCertificates()
	case "system":
		return l.systemCertificates()
	case "extra":
		return l.extraCertificates()
	}
	l.tlsF.At("getCACertificates", 170, 13)
	return js.Value{}, nerrors.ArgValue(l.r, "type", typ, "")
}

// convertALPNProtocols is convertALPNProtocols(protocols, out): out.ALPNProtocols set to the wire
// form of the protocol names, or to a copy of the bytes given.
func (l *tlsLib) convertALPNProtocols(protocols, out js.Value) error {
	r, f := l.r, l.tlsF
	at := func(line, col int) { f.At("convertALPNProtocols", line, col) }
	is, err := r.Call(l.isArray, js.Value{}, protocols)
	if err != nil {
		return err
	}
	if is.ToBoolean() {
		at(202, 25)
		var buf js.Value
		if err := f.In("convertProtocols", 178, 16, func() (err error) {
			buf, err = l.convertProtocols(protocols)
			return err
		}); err != nil {
			return err
		}
		at(202, 23)
		return l.set(out, "ALPNProtocols", buf)
	}
	at(203, 14)
	u8, err := r.Call(l.isUint8Array, js.Value{}, protocols)
	if err != nil {
		return err
	}
	if u8.ToBoolean() {
		at(205, 32)
		buf, err := l.invoke(l.buffer, "from", "Buffer.from", protocols)
		if err != nil {
			return err
		}
		at(205, 23)
		return l.set(out, "ALPNProtocols", buf)
	}
	at(206, 14)
	view, err := r.Call(l.isArrayBufferView, js.Value{}, protocols)
	if err != nil || !view.ToBoolean() {
		return err
	}
	at(207, 32)
	from, err := l.get(l.buffer, "from")
	if err != nil {
		return err
	}
	at(207, 54)
	buffer, err := l.get(protocols, "buffer")
	if err != nil {
		return err
	}
	slice, err := l.get(buffer, "slice")
	if err != nil {
		return err
	}
	start, err := l.get(protocols, "byteOffset")
	if err != nil {
		return err
	}
	offset, err := l.get(protocols, "byteOffset")
	if err != nil {
		return err
	}
	length, err := l.get(protocols, "byteLength")
	if err != nil {
		return err
	}
	end, err := goutil.Add(r, offset, length)
	if err != nil {
		return err
	}
	copied, err := l.call(slice, buffer, "protocols.buffer.slice", start, end)
	if err != nil {
		return err
	}
	at(207, 32)
	buf, err := l.call(from, l.buffer, "Buffer.from", copied)
	if err != nil {
		return err
	}
	at(207, 23)
	return l.set(out, "ALPNProtocols", buf)
}

// protocolLength is convertProtocols' reduce callback (p, c, i): the byte length of protocol c,
// checked and stored in lens (the function's data), added with its length byte to p.
func (l *tlsLib) protocolLength(c js.FunctionCall) (out js.Value, err error) {
	r, f := l.r, l.tlsF
	p, name, i, lens := c.Argument(0), c.Argument(1), c.Argument(2), c.Data
	return out, f.In("", 180, 24, func() error {
		length, err := l.invoke(l.buffer, "byteLength", "Buffer.byteLength", name)
		if err != nil {
			return err
		}
		if over, err := less(l.num(255), length); err != nil {
			return err
		} else if over {
			f.At("", 182, 13)
			index, err := i.ToString()
			if err != nil {
				return err
			}
			msg := "The byte length of the protocol at index " + index + " exceeds the maximum length."
			return nerrors.OutOfRange(r, msg, "<= 255", length, true)
		}
		f.At("", 185, 13)
		if err := lens.SetKeyValue(i, length); err != nil {
			return err
		}
		if out, err = goutil.Add(r, p, l.num(1)); err != nil {
			return err
		}
		out, err = goutil.Add(r, out, length)
		return err
	})
}

// convertProtocols is the wire form of the protocol names: each one's byte length, then its UTF-8.
func (l *tlsLib) convertProtocols(protocols js.Value) (js.Value, error) {
	r, f := l.r, l.tlsF
	at := func(line, col int) { f.At("convertProtocols", line, col) }
	n, err := l.get(protocols, "length")
	if err != nil {
		return js.Value{}, err
	}
	lens, err := r.Construct(l.arrayCtor, l.arrayCtor, n)
	if err != nil {
		return js.Value{}, err
	}
	at(179, 16)
	alloc, err := l.get(l.buffer, "allocUnsafe")
	if err != nil {
		return js.Value{}, err
	}
	at(179, 45)
	reduce, err := l.get(protocols, "reduce")
	if err != nil {
		return js.Value{}, err
	}
	sum, err := l.closure(&l.sumT, "", 3, l.protocolLength, lens)
	if err != nil {
		return js.Value{}, err
	}
	total, err := l.call(reduce, protocols, "protocols.reduce", sum, l.num(0))
	if err != nil {
		return js.Value{}, err
	}
	at(179, 23)
	buff, err := l.call(alloc, l.buffer, "Buffer.allocUnsafe", total)
	if err != nil {
		return js.Value{}, err
	}
	at(190, 37)
	count, err := l.get(protocols, "length")
	if err != nil {
		return js.Value{}, err
	}
	offset := l.num(0)
	for i := 0; ; i++ {
		idx := l.num(float64(i))
		if lt, err := less(idx, count); err != nil {
			return js.Value{}, err
		} else if !lt {
			break
		}
		at(191, 24)
		length, err := lens.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		if err := buff.SetKeyValue(offset, length); err != nil {
			return js.Value{}, err
		}
		if offset, err = goutil.Add(r, offset, l.num(1)); err != nil {
			return js.Value{}, err
		}
		at(192, 10)
		write, err := l.get(buff, "write")
		if err != nil {
			return js.Value{}, err
		}
		name, err := protocols.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		if _, err := l.call(write, buff, "buff.write", name, offset); err != nil {
			return js.Value{}, err
		}
		at(193, 15)
		if length, err = lens.GetIndex(int64(i)); err != nil {
			return js.Value{}, err
		}
		if offset, err = goutil.Add(r, offset, length); err != nil {
			return js.Value{}, err
		}
	}
	return buff, nil
}

// unfqdn is host without its trailing dot.
func (l *tlsLib) unfqdn(host js.Value) (out js.Value, err error) {
	return out, l.tlsF.In("unfqdn", 215, 15, func() error {
		re, err := l.regExp(`[.]$`, "")
		if err != nil {
			return err
		}
		out, err = l.invoke(host, "replace", "host.replace", re, l.key(""))
		return err
	})
}

// toLowerCaseCall is toLowerCase(c), the replace callback that lowercases A-Z only (String's
// toLowerCase depends on the locale).
func (l *tlsLib) toLowerCaseCall(c js.FunctionCall) (out js.Value, err error) {
	return out, l.tlsF.In("toLowerCase", 221, 36, func() error {
		code, err := l.invoke(c.Argument(0), "charCodeAt", "c.charCodeAt", l.num(0))
		if err != nil {
			return err
		}
		sum, err := goutil.Add(l.r, l.num(32), code)
		if err != nil {
			return err
		}
		l.tlsF.At("toLowerCase", 221, 10)
		out, err = l.r.Call(l.fromCharCode, js.Value{}, sum)
		return err
	})
}

// splitHost is host's labels, lowercased, without a trailing dot.
func (l *tlsLib) splitHost(host js.Value) (out js.Value, err error) {
	f := l.tlsF
	return out, f.In("splitHost", 225, 10, func() error {
		bare, err := l.unfqdn(host)
		if err != nil {
			return err
		}
		f.At("splitHost", 225, 23)
		re, err := l.regExp(`[A-Z]`, "g")
		if err != nil {
			return err
		}
		lower, err := l.invoke(bare, "replace", "unfqdn(...).replace", re, l.toLowerCase)
		if err != nil {
			return err
		}
		f.At("splitHost", 225, 54)
		out, err = l.invoke(lower, "split", "unfqdn(...).replace(...).split", l.key("."))
		return err
	})
}

// isBad is check's `(s) => /[^\u0021-\u007F]/u.test(s)`.
func (l *tlsLib) isBad(c js.FunctionCall) (out js.Value, err error) {
	return out, l.tlsF.In("isBad", 246, 44, func() error {
		re, err := l.regExp(`[^\u0021-\u007F]`, "u")
		if err != nil {
			return err
		}
		out, err = l.invoke(re, "test", "/[^\\u0021-\\u007F]/u.test", c.Argument(0))
		return err
	})
}

// check is whether pattern, a name of the certificate, matches the host whose labels are
// hostParts, with a wildcard in its first label when wildcards is set.
func (l *tlsLib) check(hostParts, pattern js.Value, wildcards bool) (bool, error) {
	if !pattern.ToBoolean() {
		return false, nil
	}
	r, f := l.r, l.tlsF
	var ok bool
	err := f.In("check", 233, 24, func() error {
		at := func(line, col int) { f.At("check", line, col) }
		patternParts, err := l.splitHost(pattern)
		if err != nil {
			return err
		}
		at(235, 17)
		hostLen, err := l.get(hostParts, "length")
		if err != nil {
			return err
		}
		at(235, 44)
		patternLen, err := l.get(patternParts, "length")
		if err != nil {
			return err
		}
		if !hostLen.StrictEquals(patternLen) {
			return nil
		}
		at(239, 20)
		empty, err := l.invoke(patternParts, "includes", "patternParts.includes", l.key(""))
		if err != nil || empty.ToBoolean() {
			return err
		}
		isBad, err := l.closure(&l.isBadT, "isBad", 1, l.isBad, l.emptyObject)
		if err != nil {
			return err
		}
		at(247, 20)
		bad, err := l.invoke(patternParts, "some", "patternParts.some", isBad)
		if err != nil || bad.ToBoolean() {
			return err
		}
		at(251, 26)
		if hostLen, err = l.get(hostParts, "length"); err != nil {
			return err
		}
		i, err := goutil.Sub(r, hostLen, l.num(1))
		if err != nil {
			return err
		}
		for {
			if pos, err := less(l.num(0), i); err != nil {
				return err
			} else if !pos {
				break
			}
			at(252, 9)
			h, err := goutil.Get(r, hostParts, i)
			if err != nil {
				return err
			}
			p, err := goutil.Get(r, patternParts, i)
			if err != nil {
				return err
			}
			if !h.StrictEquals(p) {
				return nil
			}
			if i, err = goutil.Sub(r, i, l.num(1)); err != nil {
				return err
			}
		}
		at(256, 34)
		hostSub, err := goutil.Get(r, hostParts, l.num(0))
		if err != nil {
			return err
		}
		at(257, 40)
		patternSub, err := goutil.Get(r, patternParts, l.num(0))
		if err != nil {
			return err
		}
		at(258, 50)
		subParts, err := l.invoke(patternSub, "split", "patternSubdomain.split", l.key("*"), l.num(3))
		if err != nil {
			return err
		}
		at(263, 29)
		n, err := l.get(subParts, "length")
		if err != nil {
			return err
		}
		plain := n.StrictEquals(l.num(1))
		if !plain {
			at(264, 24)
			idn, err := l.invoke(patternSub, "includes", "patternSubdomain.includes", l.key("xn--"))
			if err != nil {
				return err
			}
			plain = idn.ToBoolean()
		}
		if plain {
			ok = hostSub.StrictEquals(patternSub)
			return nil
		}
		if !wildcards {
			return nil
		}
		at(271, 29)
		if n, err = l.get(subParts, "length"); err != nil {
			return err
		}
		if many, err := less(l.num(2), n); err != nil || many {
			return err
		}
		at(275, 20)
		if n, err = l.get(patternParts, "length"); err != nil {
			return err
		}
		if few, err := less(l.num(2), n); err != nil || !few {
			return err
		}
		at(278, 9)
		prefix, err := goutil.Get(r, subParts, l.num(0))
		if err != nil {
			return err
		}
		suffix, err := goutil.Get(r, subParts, l.num(1))
		if err != nil {
			return err
		}
		at(280, 14)
		pl, err := l.get(prefix, "length")
		if err != nil {
			return err
		}
		sl, err := l.get(suffix, "length")
		if err != nil {
			return err
		}
		both, err := goutil.Add(r, pl, sl)
		if err != nil {
			return err
		}
		hl, err := l.get(hostSub, "length")
		if err != nil {
			return err
		}
		if long, err := less(hl, both); err != nil || long {
			return err
		}
		at(283, 22)
		starts, err := l.invoke(hostSub, "startsWith", "hostSubdomain.startsWith", prefix)
		if err != nil || !starts.ToBoolean() {
			return err
		}
		at(286, 22)
		ends, err := l.invoke(hostSub, "endsWith", "hostSubdomain.endsWith", suffix)
		if err != nil || !ends.ToBoolean() {
			return err
		}
		ok = true
		return nil
	})
	return ok, err
}

// splitEscapedAltNames splits a subjectaltname string whose names may be JSON-quoted.
func (l *tlsLib) splitEscapedAltNames(altNames js.Value) (out js.Value, err error) {
	r, f := l.r, l.tlsF
	return out, f.In("splitEscapedAltNames", 303, 30, func() error {
		at := func(line, col int) { f.At("splitEscapedAltNames", line, col) }
		result, err := r.NewArray()
		if err != nil {
			return err
		}
		token, offset := l.key(""), l.num(0)
		minusOne := l.num(-1)
		for {
			at(303, 30)
			n, err := l.get(altNames, "length")
			if err != nil {
				return err
			}
			if offset.StrictEquals(n) {
				break
			}
			at(304, 30)
			nextSep, err := l.invoke(altNames, "indexOf", "altNames.indexOf", l.key(","), offset)
			if err != nil {
				return err
			}
			at(305, 32)
			nextQuote, err := l.invoke(altNames, "indexOf", "altNames.indexOf", l.key(`"`), offset)
			if err != nil {
				return err
			}
			quote := !nextQuote.StrictEquals(minusOne)
			if quote && !nextSep.StrictEquals(minusOne) {
				if quote, err = less(nextQuote, nextSep); err != nil {
					return err
				}
			}
			switch {
			case quote:
				at(308, 32)
				sub, err := l.invoke(altNames, "substring", "altNames.substring", offset, nextQuote)
				if err != nil {
					return err
				}
				if token, err = goutil.Add(r, token, sub); err != nil {
					return err
				}
				at(309, 53)
				rest, err := l.invoke(altNames, "substring", "altNames.substring", nextQuote)
				if err != nil {
					return err
				}
				at(309, 39)
				match, err := l.invoke(l.altNamePattern, "exec", "jsonStringPattern.exec", rest)
				if err != nil {
					return err
				}
				if !match.ToBoolean() {
					at(311, 15)
					return l.throwNew("ERR_TLS_CERT_ALTNAME_FORMAT")
				}
				at(313, 33)
				m, err := goutil.Get(r, match, l.num(0))
				if err != nil {
					return err
				}
				at(313, 23)
				parsed, err := r.Call(l.jsonParse, js.Value{}, m)
				if err != nil {
					return err
				}
				if token, err = goutil.Add(r, token, parsed); err != nil {
					return err
				}
				at(314, 37)
				if m, err = goutil.Get(r, match, l.num(0)); err != nil {
					return err
				}
				ml, err := l.get(m, "length")
				if err != nil {
					return err
				}
				if offset, err = goutil.Add(r, nextQuote, ml); err != nil {
					return err
				}
			case !nextSep.StrictEquals(minusOne):
				at(317, 32)
				sub, err := l.invoke(altNames, "substring", "altNames.substring", offset, nextSep)
				if err != nil {
					return err
				}
				if token, err = goutil.Add(r, token, sub); err != nil {
					return err
				}
				if err := result.Push(token); err != nil {
					return err
				}
				token = l.key("")
				if offset, err = goutil.Add(r, nextSep, l.num(2)); err != nil {
					return err
				}
			default:
				at(322, 32)
				sub, err := l.invoke(altNames, "substring", "altNames.substring", offset)
				if err != nil {
					return err
				}
				if token, err = goutil.Add(r, token, sub); err != nil {
					return err
				}
				at(323, 25)
				if offset, err = l.get(altNames, "length"); err != nil {
					return err
				}
			}
		}
		if err := result.Push(token); err != nil {
			return err
		}
		out = result
		return nil
	})
}

// checkServerIdentity is checkServerIdentity(hostname, cert): undefined when the certificate's
// names hold hostname, else the ERR_TLS_CERT_ALTNAME_INVALID error saying why.
func (l *tlsLib) checkServerIdentity(hostname, cert js.Value) (js.Value, error) {
	r, f := l.r, l.tlsF
	at := func(line, col int) { f.At("checkServerIdentity", line, col) }
	subject, err := l.get(cert, "subject")
	if err != nil {
		return js.Value{}, err
	}
	at(332, 25)
	altNames, err := l.get(cert, "subjectaltname")
	if err != nil {
		return js.Value{}, err
	}
	dnsNames, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	ips, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	at(336, 17)
	if hostname, err = goutil.Add(r, l.key(""), hostname); err != nil {
		return js.Value{}, err
	}
	if altNames.ToBoolean() {
		at(339, 36)
		quoted, err := l.invoke(altNames, "includes", "altNames.includes", l.key(`"`))
		if err != nil {
			return js.Value{}, err
		}
		var names js.Value
		if quoted.ToBoolean() {
			at(340, 7)
			names, err = l.splitEscapedAltNames(altNames)
		} else {
			at(341, 16)
			names, err = l.invoke(altNames, "split", "altNames.split", l.key(", "))
		}
		if err != nil {
			return js.Value{}, err
		}
		lists, err := r.NewArray(dnsNames, ips)
		if err != nil {
			return js.Value{}, err
		}
		each, err := l.closure(&l.eachNameT, "", 1, l.altName, lists)
		if err != nil {
			return js.Value{}, err
		}
		at(342, 19)
		if _, err := l.invoke(names, "forEach", "splitAltNames.forEach", each); err != nil {
			return js.Value{}, err
		}
	}

	valid, reason := false, l.key("Unknown reason")
	at(354, 14)
	if hostname, err = l.unfqdn(hostname); err != nil {
		return js.Value{}, err
	}
	host, err := hostname.ToString()
	if err != nil {
		return js.Value{}, err
	}
	at(356, 11)
	isIP, err := l.invoke(l.net, "isIP", "net.isIP", hostname)
	if err != nil {
		return js.Value{}, err
	}
	hasNames := func() (bool, error) {
		n, err := dnsNames.Length()
		if err != nil || n > 0 || subject.IsNullish() {
			return n > 0, err
		}
		at(360, 46)
		cn, err := subject.Get("CN")
		return cn.ToBoolean(), err
	}
	switch {
	case isIP.ToBoolean():
		at(357, 26)
		canonical, err := r.Call(l.canonicalizeIP, js.Value{}, hostname)
		if err != nil {
			return js.Value{}, err
		}
		at(357, 17)
		found, err := l.invoke(ips, "includes", "ips.includes", canonical)
		if err != nil {
			return js.Value{}, err
		}
		if valid = found.ToBoolean(); !valid {
			at(359, 68)
			list, err := l.invoke(ips, "join", "ips.join", l.key(", "))
			if err != nil {
				return js.Value{}, err
			}
			if reason, err = goutil.Add(r, l.str("IP: "+host+" is not in the cert's list: "), list); err != nil {
				return js.Value{}, err
			}
		}
	default:
		named, err := hasNames()
		if err != nil {
			return js.Value{}, err
		}
		if !named {
			reason = l.key("Cert does not contain a DNS name")
			break
		}
		at(361, 23)
		hostParts, err := l.splitHost(hostname)
		if err != nil {
			return js.Value{}, err
		}
		wildcard, err := l.closure(&l.wildcardT, "wildcard", 1, l.wildcardCall, hostParts)
		if err != nil {
			return js.Value{}, err
		}
		n, err := dnsNames.Length()
		if err != nil {
			return js.Value{}, err
		}
		if n > 0 {
			at(365, 24)
			some, err := l.invoke(dnsNames, "some", "dnsNames.some", wildcard)
			if err != nil {
				return js.Value{}, err
			}
			if valid = some.ToBoolean(); !valid {
				at(368, 11)
				names, err := altNames.ToString()
				if err != nil {
					return js.Value{}, err
				}
				reason = l.str("Host: " + host + ". is not in the cert's altnames: " + names)
			}
			break
		}
		at(371, 26)
		cn, err := l.get(subject, "CN")
		if err != nil {
			return js.Value{}, err
		}
		at(373, 11)
		is, err := r.Call(l.isArray, js.Value{}, cn)
		if err != nil {
			return js.Value{}, err
		}
		switch {
		case is.ToBoolean():
			at(374, 20)
			some, err := l.invoke(cn, "some", "cn.some", wildcard)
			if err != nil {
				return js.Value{}, err
			}
			valid = some.ToBoolean()
		case cn.ToBoolean():
			at(376, 17)
			if valid, err = l.wildcard(hostParts, cn); err != nil {
				return js.Value{}, err
			}
		}
		if !valid {
			at(379, 18)
			s, err := cn.ToString()
			if err != nil {
				return js.Value{}, err
			}
			reason = l.str("Host: " + host + ". is not cert's CN: " + s)
		}
	}
	if valid {
		return js.Value{}, nil
	}
	at(386, 12)
	return nerrors.New(r, "", "ERR_TLS_CERT_ALTNAME_INVALID", reason, hostname, cert)
}

// wildcard is checkServerIdentity's `(pattern) => check(hostParts, pattern, true)`.
func (l *tlsLib) wildcard(hostParts, pattern js.Value) (ok bool, err error) {
	return ok, l.tlsF.In("wildcard", 362, 35, func() (err error) {
		ok, err = l.check(hostParts, pattern, true)
		return err
	})
}

// wildcardCall is the function wildcard, its hostParts the function's data.
func (l *tlsLib) wildcardCall(c js.FunctionCall) (js.Value, error) {
	ok, err := l.wildcard(c.Data, c.Argument(0))
	return l.r.Bool(ok), err
}

// altName is checkServerIdentity's forEach callback: a DNS name of the certificate's
// subjectaltname added to dnsNames, an IP address canonicalized to ips, the arrays the function's
// data holds.
func (l *tlsLib) altName(c js.FunctionCall) (js.Value, error) {
	f, name := l.tlsF, c.Argument(0)
	dnsNames, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	ips, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, f.In("", 343, 16, func() error {
		dns, err := l.invoke(name, "startsWith", "name.startsWith", l.key("DNS:"))
		if err != nil {
			return err
		}
		if dns.ToBoolean() {
			f.At("", 344, 28)
			s, err := l.invoke(name, "slice", "name.slice", l.num(4))
			if err != nil {
				return err
			}
			f.At("", 344, 18)
			return dnsNames.Push(s)
		}
		f.At("", 345, 23)
		ip, err := l.invoke(name, "startsWith", "name.startsWith", l.key("IP Address:"))
		if err != nil || !ip.ToBoolean() {
			return err
		}
		f.At("", 346, 38)
		s, err := l.invoke(name, "slice", "name.slice", l.num(11))
		if err != nil {
			return err
		}
		f.At("", 346, 18)
		canonical, err := l.r.Call(l.canonicalizeIP, js.Value{}, s)
		if err != nil {
			return err
		}
		f.At("", 346, 13)
		return ips.Push(canonical)
	})
}
