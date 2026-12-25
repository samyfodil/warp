package net

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// node 23.11.1's lib/dns.js, lib/dns/promises.js and lib/internal/dns/utils.js,
// callback_resolver.js and promises.js in Go, over the cares_wrap binding (cares.go, resolver.go).
// Each function runs in the frame node's has, moved to each of its operations that can throw or run
// JavaScript, at the operation's line and column in node's file, so what they throw shows node's
// stack; they read, call and store what node's code does, in its order.

const (
	dnsScript         = "node:dns"
	dnsUtilsScript    = "node:internal/dns/utils"
	dnsCallbackScript = "node:internal/dns/callback_resolver"
	dnsPromisesScript = "node:internal/dns/promises"
	ianaDNSPort       = 53
)

func init() {
	builtin.RegisterInternal("internal/dns/utils", loadDNSUtils)
	builtin.RegisterInternal("internal/dns/callback_resolver", loadCallbackResolver)
	builtin.RegisterInternal("internal/dns/promises", loadDNSPromises)
	builtin.RegisterInternal("dns", loadDNS)
	builtin.RegisterInternal("dns/promises", loadPublicDNSPromises)
}

// dnsErrorCodes is utils' errorCodes, in its order.
var dnsErrorCodes = [...][2]string{
	{"NODATA", "ENODATA"}, {"FORMERR", "EFORMERR"}, {"SERVFAIL", "ESERVFAIL"}, {"NOTFOUND", "ENOTFOUND"},
	{"NOTIMP", "ENOTIMP"}, {"REFUSED", "EREFUSED"}, {"BADQUERY", "EBADQUERY"}, {"BADNAME", "EBADNAME"},
	{"BADFAMILY", "EBADFAMILY"}, {"BADRESP", "EBADRESP"}, {"CONNREFUSED", "ECONNREFUSED"},
	{"TIMEOUT", "ETIMEOUT"}, {"EOF", "EOF"}, {"FILE", "EFILE"}, {"NOMEM", "ENOMEM"},
	{"DESTRUCTION", "EDESTRUCTION"}, {"BADSTR", "EBADSTR"}, {"BADFLAGS", "EBADFLAGS"}, {"NONAME", "ENONAME"},
	{"BADHINTS", "EBADHINTS"}, {"NOTINITIALIZED", "ENOTINITIALIZED"}, {"LOADIPHLPAPI", "ELOADIPHLPAPI"},
	{"ADDRGETNETWORKPARAMS", "EADDRGETNETWORKPARAMS"}, {"CANCELLED", "ECANCELLED"},
}

// resolverKeys are the methods bindDefaultResolver binds to the default resolver, in its order.
var resolverKeys = [...]string{"getServers", "resolve", "resolve4", "resolve6", "resolveAny", "resolveCaa",
	"resolveCname", "resolveMx", "resolveNaptr", "resolveNs", "resolvePtr", "resolveSoa", "resolveSrv",
	"resolveTlsa", "resolveTxt", "reverse"}

// dnsQueries are createResolverClass' methods in its order: the method, its record type in the
// resolveMap ("" for none) and the channel's query it runs.
var dnsQueries = [...]struct{ key, rr, binding string }{
	{"resolveAny", "ANY", "queryAny"}, {"resolve4", "A", "queryA"}, {"resolve6", "AAAA", "queryAaaa"},
	{"resolveCaa", "CAA", "queryCaa"}, {"resolveCname", "CNAME", "queryCname"}, {"resolveMx", "MX", "queryMx"},
	{"resolveNs", "NS", "queryNs"}, {"resolveTlsa", "TLSA", "queryTlsa"}, {"resolveTxt", "TXT", "queryTxt"},
	{"resolveSrv", "SRV", "querySrv"}, {"resolvePtr", "PTR", "queryPtr"}, {"resolveNaptr", "NAPTR", "queryNaptr"},
	{"resolveSoa", "SOA", "querySoa"}, {"reverse", "", "getHostByAddr"},
}

type dnsKey struct{}

// dnsMod is what dns, dns/promises and internal/dns/* share in a Runtime: their modules' state.
type dnsMod struct {
	r              *js.Runtime
	l              *goutil.Lib
	fu, fc, fp, fd *goutil.Frames // internal/dns/utils', callback_resolver's, promises', dns's

	cares, queryWrap, addrWrap, nameWrap, getaddrinfo, getnameinfo       js.Value
	orderVerbatim, orderIPv4First, orderIPv6First                        js.Value
	dnsException, hasObserver, startPerf, stopPerf, process              js.Value
	symbolReplace, regExpExec, parseInt                                  js.Value
	splitRE                                                              js.Value // utils' addrSplitRE
	splitExposed                                                         bool     // JS may hold splitRE: its replace ran with exec or a flag getter replaced
	inet                                                                 *inetMod
	getOption, isBuildingSnapshot, addSerialize, addDeserialize          js.Value
	bind, arrayMap, arrayForEach, promise, promisifyArgs                 js.Value
	kSerialize, kDeserialize, kSnapshotStates, kInitialize, kSetServers  js.Value
	base, defaultResolver, order, validOrders, validFamilies, keys       js.Value
	getOrder, setOrder, formatServer, withFamily, deserialize, serialize js.Value
	warned                                                               bool // DEP0118's

	cb, pr                                                           *resolverClass // callback_resolver's and promises' Resolver
	exports, pExports, promises                                      js.Value       // dns's, internal/dns/promises', dns.js's promises
	kLookup, kLookupService                                          js.Value       // dns.js's
	pkLookup, pkLookupService                                        js.Value       // promises'
	onlookup, onlookupall, onservice                                 js.Value
	ponlookup, ponlookupall, ponservice, setServersFn, pSetServersFn js.Value

	addServerT, bindKeyT, cbTTLT, pTTLT, lookupExecT, serviceExecT, queryExecT *js.FunctionTemplate
}

// resolverClass is a Resolver createResolverClass made: the class, its queries in dnsQueries'
// order, its resolveMap, the onresolve its requests complete with and its resolve.
type resolverClass struct {
	ctor, onresolve, kResolve js.Value
	queries                   [len(dnsQueries)]js.Value
	byType                    map[string]js.Value
}

func dnsOf(r *js.Runtime) (*dnsMod, error) {
	if d, ok := r.Data(dnsKey{}).(*dnsMod); ok {
		return d, nil
	}
	d := &dnsMod{r: r, l: goutil.NewLib(r), fu: goutil.NewFrames(r, dnsUtilsScript),
		fc: goutil.NewFrames(r, dnsCallbackScript), fp: goutil.NewFrames(r, dnsPromisesScript),
		fd: goutil.NewFrames(r, dnsScript)}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&d.bind, "FunctionPrototypeBind"}, {&d.arrayMap, "ArrayPrototypeMap"},
		{&d.arrayForEach, "ArrayPrototypeForEach"}, {&d.promise, "Promise"},
		{&d.symbolReplace, "RegExpPrototypeSymbolReplace"}, {&d.regExpExec, "RegExpPrototypeExec"},
		{&d.parseInt, "NumberParseInt"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return nil, err
		}
	}
	if d.cares, err = builtin.Binding(r, "cares_wrap"); err != nil {
		return nil, err
	}
	d.cares = d.cares.Keep()
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&d.queryWrap, "QueryReqWrap"}, {&d.addrWrap, "GetAddrInfoReqWrap"}, {&d.nameWrap, "GetNameInfoReqWrap"},
		{&d.getaddrinfo, "getaddrinfo"}, {&d.getnameinfo, "getnameinfo"}, {&d.orderVerbatim, "DNS_ORDER_VERBATIM"},
		{&d.orderIPv4First, "DNS_ORDER_IPV4_FIRST"}, {&d.orderIPv6First, "DNS_ORDER_IPV6_FIRST"},
	} {
		v, err := d.l.Get(d.cares, e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return nil, err
		}
	}
	r.SetData(dnsKey{}, d)
	return d, nil
}

// decl makes the function declaration name, of length length, running fn: new may call it and it
// has a prototype, as a declaration's function does.
func (d *dnsMod) decl(name string, length int, fn js.Func) (js.Value, error) {
	return declare(d.r, name, length, fn)
}

// symbols sets each dst to a new Symbol(description).
func (d *dnsMod) symbols(syms ...any) error {
	for i := 0; i < len(syms); i += 2 {
		v, err := d.r.NewSymbol(syms[i+1].(string))
		if err := keepValue(syms[i].(*js.Value), v, err); err != nil {
			return err
		}
	}
	return nil
}

// codes appends utils' errorCodes, as dns and dns/promises export them, to kv.
func (d *dnsMod) codes(kv []any) []any {
	for _, c := range dnsErrorCodes {
		kv = append(kv, c[0], d.l.Key(c[1]))
	}
	return kv
}

// validateAt is internal/validators' v(...args) at line:col.
func validateAt(r *js.Runtime, x *goutil.Run, line, col int, v util.Validator, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return util.Validate(r, v, args...) })
}

// throw is `throw new codes[code](...args)` at line:col.
func (d *dnsMod) throw(x *goutil.Run, line, col int, code string, args ...any) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.ThrowNew(d.r, "", code, args...) })
}

// throwException is `throw new DNSException(...args)` at line:col.
func (d *dnsMod) throwException(x *goutil.Run, line, col int, args ...js.Value) {
	e := x.Construct(line, col, d.dnsException, args...)
	if x.Err == nil {
		x.Fail(d.r.Throw(e))
	}
}

// buildingSnapshot is isBuildingSnapshot() at line:col.
func (d *dnsMod) buildingSnapshot(x *goutil.Run, line, col int) bool {
	return x.Call(line, col, d.isBuildingSnapshot, js.Value{}, "isBuildingSnapshot").ToBoolean()
}

// observed is hasObserver('dns') at line:col.
func (d *dnsMod) observed(x *goutil.Run, line, col int) bool {
	return x.Call(line, col, d.hasObserver, js.Value{}, "hasObserver", x.Str("dns")).ToBoolean()
}

// present is `options?.key != null`, read at line:col.
func present(x *goutil.Run, line, col int, options js.Value, key string) bool {
	if options.IsUndefined() || options.IsNull() {
		return false
	}
	v := x.Get(line, col, options, key)
	return !v.IsUndefined() && !v.IsNull()
}

// isIPAt is internal/net's isIP(v) at line:col.
func (d *dnsMod) isIPAt(x *goutil.Run, line, col int, v js.Value) int {
	return d.inet.ipOf(x, line, col, v)
}

// orderOf is the binding's order constant for the result order dnsOrder.
func (d *dnsMod) orderOf(dnsOrder js.Value) js.Value {
	switch {
	case goutil.Is(dnsOrder, "ipv4first"):
		return d.orderIPv4First
	case goutil.Is(dnsOrder, "ipv6first"):
		return d.orderIPv6First
	}
	return d.orderVerbatim
}

// mapTTLs is `ArrayPrototypeMap(result, (address, index) => ({ address, ttl: ttls[index] }))` at
// line:col, the arrow t's.
func (d *dnsMod) mapTTLs(x *goutil.Run, line, col int, t **js.FunctionTemplate, entry js.Func, result, ttls js.Value) js.Value {
	return x.Prim(line, col, d.arrayMap, result, x.Closure(t, "", 2, entry, ttls, false))
}

// ttlEntry is the arrow of mapTTLs in the file of f, at line:56.
func (d *dnsMod) ttlEntry(f *goutil.Frames, line int) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		ttls, address, index := c.Data, c.Argument(0), c.Argument(1)
		return d.l.In(f, "", line, 56, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
			return x.Object("address", address, "ttl", x.GetK(line, 56, ttls, index))
		})
	}
}

// internal/dns/utils

func loadDNSUtils(r *js.Runtime, module js.Value) error {
	d, err := dnsOf(r)
	if err != nil {
		return err
	}
	if err := builtin.Take(r, d.l,
		builtin.Imp("internal/net", new(js.Value)),
		builtin.Imp("internal/options", &d.getOption, "getOptionValue"),
		builtin.Imp("internal/v8/startup_snapshot", &d.addSerialize, "namespace", "addSerializeCallback"),
		builtin.Imp("internal/v8/startup_snapshot", &d.addDeserialize, "namespace", "addDeserializeCallback"),
		builtin.Imp("internal/v8/startup_snapshot", &d.isBuildingSnapshot, "namespace", "isBuildingSnapshot"),
		builtin.Imp("process", &d.process),
	); err != nil {
		return err
	}
	if d.inet, err = inetOf(r); err != nil {
		return err
	}
	if d.splitRE, err = newRegExp(r, `(^.+?)(?::(\d+))?$`); err != nil {
		return err
	}
	if err := d.symbols(&d.kSerialize, "dns:resolver:serialize", &d.kDeserialize, "dns:resolver:deserialize",
		&d.kSnapshotStates, "dns:resolver:config", &d.kInitialize, "dns:resolver:initializeHandle",
		&d.kSetServers, "dns:resolver:setServers"); err != nil {
		return err
	}
	if d.base, err = goutil.Class(r, "ResolverBase", 0, r.NewScopedFunction, d.newResolverBase); err != nil {
		return err
	}
	d.base = d.base.Keep()
	proto, err := d.l.Get(d.base, "prototype")
	if err != nil {
		return err
	}
	method := goutil.NewMethod
	if err := goutil.DefineMethods(r, proto,
		method(d.kInitialize, "[dns:resolver:initializeHandle]", 2, d.initializeHandle),
		method("cancel", "cancel", 0, d.cancel),
		method("getServers", "getServers", 0, d.getServers),
		method("setServers", "setServers", 1, d.setServers),
		method(d.kSetServers, "[dns:resolver:setServers]", 2, d.setServersInternal),
		method("setLocalAddress", "setLocalAddress", 2, d.setLocalAddress),
		method(d.kSerialize, "[dns:resolver:serialize]", 0, d.serializeResolver),
		method(d.kDeserialize, "[dns:resolver:deserialize]", 0, d.deserializeResolver)); err != nil {
		return err
	}
	keys := make([]js.Value, len(resolverKeys))
	for i, k := range resolverKeys {
		keys[i] = d.l.Key(k)
	}
	arrays := []struct {
		dst   *js.Value
		items []js.Value
	}{
		{&d.keys, keys},
		{&d.validOrders, []js.Value{d.l.Key("verbatim"), d.l.Key("ipv4first"), d.l.Key("ipv6first")}},
		{&d.validFamilies, []js.Value{r.Number(0), r.Number(4), r.Number(6)}},
	}
	for _, a := range arrays {
		v, err := r.NewArray(a.items...)
		if err := keepValue(a.dst, v, err); err != nil {
			return err
		}
	}
	fns := []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.formatServer, "", 1, d.formatServerFn}, {&d.withFamily, "", 1, d.withFamilyFn},
		{&d.serialize, "", 0, d.serializeDefault},
	}
	for _, f := range fns {
		v, err := goutil.ScopedFunction(r, f.name, f.length, f.body)
		if err := keepValue(f.dst, v, err); err != nil {
			return err
		}
	}
	if d.deserialize, err = d.decl("deserializeResolver", 1, d.deserializeOne); err != nil {
		return err
	}
	decls := []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.getOrder, "getDefaultResultOrder", 0, func(js.FunctionCall) (js.Value, error) { return d.order, nil }},
		{&d.setOrder, "setDefaultResultOrder", 1, d.setDefaultResultOrder},
	}
	for _, f := range decls {
		if *f.dst, err = d.decl(f.name, f.length, f.body); err != nil {
			return err
		}
	}
	codes := make([]any, 0, 2*len(dnsErrorCodes))
	errorCodes, err := d.l.Scope(d.codes(codes)...)
	if err != nil {
		return err
	}
	var kv []any
	for _, f := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"bindDefaultResolver", 2, func(c js.FunctionCall) (js.Value, error) {
			return d.bindDefault(c.Argument(0), c.Argument(1))
		}},
		{"getDefaultResolver", 0, func(js.FunctionCall) (js.Value, error) { return d.defaultResolverOf() }},
		{"setDefaultResolver", 1, func(c js.FunctionCall) (js.Value, error) {
			d.defaultResolver = c.Argument(0).Keep()
			return js.Value{}, nil
		}},
		{"validateHints", 1, func(c js.FunctionCall) (js.Value, error) { return d.validateHints(c.Argument(0)) }},
		{"validateTimeout", 1, func(c js.FunctionCall) (js.Value, error) { return d.validateTimeout(c.Argument(0)) }},
		{"validateTries", 1, func(c js.FunctionCall) (js.Value, error) { return d.validateTries(c.Argument(0)) }},
		{"emitInvalidHostnameWarning", 1, func(c js.FunctionCall) (js.Value, error) {
			return d.emitInvalidHostnameWarning(c.Argument(0))
		}},
	} {
		fn, err := d.decl(f.name, f.length, f.body)
		if err != nil {
			return err
		}
		kv = append(kv, f.name, fn)
	}
	createClass, err := d.decl("createResolverClass", 1, d.createResolverClass)
	if err != nil {
		return err
	}
	initialize, err := d.decl("initializeDns", 0, d.initializeDns)
	if err != nil {
		return err
	}
	kv = append(kv, "getDefaultResultOrder", d.getOrder, "setDefaultResultOrder", d.setOrder,
		"errorCodes", errorCodes, "createResolverClass", createClass, "initializeDns", initialize,
		"validDnsOrders", d.validOrders, "validFamilies", d.validFamilies)
	exports, err := d.l.Scope(kv...)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// newResolverBase is ResolverBase's constructor(options = undefined).
func (d *dnsMod) newResolverBase(c js.FunctionCall) (js.Value, error) {
	this, options := c.This, c.Argument(0)
	x := &goutil.Run{L: d.l, F: d.fu, Name: "ResolverBase", Ctor: true}
	return js.Value{}, d.fu.Construct("ResolverBase", 68, 21, this, func() error {
		timeout := x.Do(68, 21, func() (js.Value, error) { return d.validateTimeout(options) })
		tries := x.Do(69, 19, func() (js.Value, error) { return d.validateTries(options) })
		if d.buildingSnapshot(x, 72, 9) {
			x.SetK(73, 29, this, d.kSnapshotStates, x.Object("timeout", timeout, "tries", tries))
		}
		x.CallK(75, 9, 28, this, d.kInitialize, "this[kInitializeHandle]", timeout, tries)
		return x.Err
	})
}

// newResolver is the constructor of a Resolver createResolverClass made, `class Resolver extends
// ResolverBase {}`'s: ResolverBase's.
func (d *dnsMod) newResolver(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := d.fu.Construct("Resolver", 297, 3, js.Value{}, func() error {
		var err error
		out, err = d.r.Construct(d.base, c.NewTarget, c.Arguments...)
		return err
	})
	return out, err
}

func (d *dnsMod) validateTimeout(options js.Value) (js.Value, error) {
	return d.validateCount("validateTimeout", 47, 28, options, "timeout", -1, -1)
}

func (d *dnsMod) validateTries(options js.Value) (js.Value, error) {
	return d.validateCount("validateTries", 53, 25, options, "tries", 4, 1)
}

// validateCount is validateTimeout's and validateTries' `const { key = def } = { ...options }`,
// at line:col, then validateInt32(value, `options.${key}`, min) on the next line.
func (d *dnsMod) validateCount(name string, line, col int, options js.Value, key string, def, min float64) (js.Value, error) {
	return d.l.In(d.fu, name, line, col, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		copy := x.Do(line, col, func() (js.Value, error) {
			o, err := d.r.NewObject()
			if err == nil && !options.IsUndefined() && !options.IsNull() {
				err = o.CopyDataProperties(options)
			}
			return o, err
		})
		v := x.Get(line, 11, copy, key)
		if x.Err != nil {
			return js.Value{}
		}
		if v.IsUndefined() {
			v = x.Number(def)
		}
		validateAt(d.r, x, line+1, 3, util.ValidateInt32, v, x.Text("options."+key), x.Number(min))
		return v
	})
}

// initializeHandle is ResolverBase's [kInitializeHandle](timeout, tries): the c-ares channel.
func (d *dnsMod) initializeHandle(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return d.l.In(d.fu, "[dns:resolver:initializeHandle]", 79, 13, this, js.Value{}, func(x *goutil.Run) js.Value {
		ctor := x.Get(79, 13, d.cares, "ChannelWrap")
		x.Set(80, 18, this, "_handle", x.Construct(80, 20, ctor, c.Argument(0), c.Argument(1)))
		return js.Value{}
	})
}

func (d *dnsMod) cancel(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.fu, "cancel", 84, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(84, 18, x.Get(84, 10, c.This, "_handle"), "cancel", "this._handle.cancel")
		return js.Value{}
	})
}

// getServers is ResolverBase's getServers(): the channel's servers, each "address", or
// "address:port" ("[address]:port" for IPv6) when its port is not 53.
func (d *dnsMod) getServers(c js.FunctionCall) (js.Value, error) {
	return d.l.In(d.fu, "getServers", 88, 35, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		servers := x.Invoke(88, 43, x.Get(88, 35, c.This, "_handle"), "getServers", "this._handle.getServers")
		if x.Err == nil && !servers.ToBoolean() {
			servers = x.Array()
		}
		return x.Prim(88, 12, d.arrayMap, servers, d.formatServer)
	})
}

// formatServerFn is getServers' arrow (val) => ..., val the channel's [address, port].
func (d *dnsMod) formatServerFn(c js.FunctionCall) (js.Value, error) {
	val := c.Argument(0)
	return d.l.In(d.fu, "", 89, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		zero, one := x.Number(0), x.Number(1)
		if !x.GetK(89, 15, val, one).ToBoolean() || x.GetK(89, 25, val, one).StrictEquals(x.Number(ianaDNSPort)) {
			return x.GetK(90, 19, val, zero)
		}
		var host js.Value
		if d.isIPAt(x, 92, 20, x.GetK(92, 28, val, zero)) == 6 {
			h := x.ToStr(92, 46, x.GetK(92, 48, val, zero))
			host = x.Add(92, 46, x.Add(92, 46, x.Str("["), h), x.Str("]"))
		} else {
			host = x.GetK(92, 60, val, zero)
		}
		h := x.ToStr(93, 15, host)
		port := x.ToStr(93, 23, x.GetK(93, 28, val, one))
		return x.Add(93, 14, x.Add(93, 14, h, x.Str(":")), port)
	})
}

// setServers is ResolverBase's setServers(servers): each of servers, "address", "address:port",
// "[address]" or "[address]:port", made [family, address, port] for the channel.
func (d *dnsMod) setServers(c js.FunctionCall) (js.Value, error) {
	this, servers := c.This, c.Argument(0)
	return d.l.In(d.fu, "setServers", 98, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		validateAt(d.r, x, 98, 5, util.ValidateArray, servers, x.Str("servers"))
		if x.Err != nil {
			return js.Value{}
		}
		newSet := x.Array()
		x.Prim(104, 5, d.arrayForEach, servers, x.Closure(&d.addServerT, "", 2, d.addServer, newSet, false))
		x.CallK(142, 9, 30, this, d.kSetServers, "this[kSetServersInternal]", newSet, servers)
		return js.Value{}
	})
}

// addServer is setServers' arrow (serv, index) => ..., which pushes serv's entry to the new set.
func (d *dnsMod) addServer(c js.FunctionCall) (js.Value, error) {
	newSet, serv, index := c.Data, c.Argument(0), c.Argument(1)
	return d.l.In(d.fu, "", 105, 7, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		name := x.ToStr(105, 37, index)
		if x.Err != nil {
			return js.Value{}
		}
		validateAt(d.r, x, 105, 7, util.ValidateString, serv, x.Text("servers["+name.String()+"]"))
		if v := d.isIPAt(x, 106, 23, serv); v != 0 || x.Err != nil {
			x.Push(109, 16, newSet, x.Array(x.Number(float64(v)), serv, x.Number(ianaDNSPort)))
			return js.Value{}
		}
		if inner, ok := bracketed(serv.String()); ok {
			host := x.Text(inner)
			if v := d.isIPAt(x, 115, 21, host); v != 0 || x.Err != nil {
				port := d.bracketPort(x, serv)
				x.Push(120, 18, newSet, x.Array(x.Number(float64(v)), host, port))
				return js.Value{}
			}
		}
		if host, port, parsed, ok := d.splitAddr(x, serv); ok {
			if v := d.isIPAt(x, 131, 21, host); v != 0 || x.Err != nil {
				if !parsed {
					port = x.Call(135, 41, d.parseInt, js.Value{}, "NumberParseInt", port)
				}
				x.Push(134, 18, newSet, x.Array(x.Number(float64(v)), host, port))
				return js.Value{}
			}
		}
		d.throw(x, 139, 13, "ERR_INVALID_IP_ADDRESS", serv)
		return js.Value{}
	})
}

// bracketPort is a bracketed address's `NumberParseInt(RegExpPrototypeSymbolReplace(addrSplitRE,
// serv, '$2')) || IANA_DNS_PORT`: its port's digits, read in Go while addrSplitRE is unmodified and
// no JS has held it.
func (d *dnsMod) bracketPort(x *goutil.Run, serv js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if !d.splitExposed && d.r.RegExpReplaceUnmodified(d.splitRE) {
		if _, digits, ok := addrSplit(serv.String()); ok && digits != "" {
			if n := parseDigits(digits); n != 0 {
				return x.Number(n)
			}
		}
		return x.Number(ianaDNSPort)
	}
	d.splitExposed = true
	s := x.Prim(119, 13, d.symbolReplace, d.splitRE, serv, x.Str("$2"))
	n := x.Call(118, 24, d.parseInt, js.Value{}, "NumberParseInt", s)
	if x.Err == nil && !n.ToBoolean() {
		return x.Number(ianaDNSPort)
	}
	return n
}

// splitAddr is `RegExpPrototypeExec(addrSplitRE, serv)` and, when it matches, its hostIP (match[1])
// and port (match[2] || IANA_DNS_PORT), the port already NumberParseInt's when parsed. The builtin
// exec of addrSplitRE runs no JS until JS has held it.
func (d *dnsMod) splitAddr(x *goutil.Run, serv js.Value) (host, port js.Value, parsed, ok bool) {
	if x.Err != nil {
		return
	}
	if !d.splitExposed {
		h, digits, ok := addrSplit(serv.String())
		if !ok {
			return js.Value{}, js.Value{}, false, false
		}
		p := float64(ianaDNSPort)
		if digits != "" {
			p = parseDigits(digits)
		}
		return x.Text(h), x.Number(p), true, true
	}
	match := x.Prim(125, 30, d.regExpExec, d.splitRE, serv)
	if x.Err != nil || !match.ToBoolean() {
		return js.Value{}, js.Value{}, false, false
	}
	host = x.GetK(128, 38, match, x.Number(1))
	if port = x.GetK(129, 36, match, x.Number(2)); x.Err == nil && !port.ToBoolean() {
		port = x.Number(ianaDNSPort)
	}
	return host, port, false, x.Err == nil
}

// setServersInternal is ResolverBase's [kSetServersInternal](newSet, servers): the channel's
// servers set, its old ones back when it refuses them.
func (d *dnsMod) setServersInternal(c js.FunctionCall) (js.Value, error) {
	this, newSet, servers := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fu, "[dns:resolver:setServers]", 146, 41, this, js.Value{}, func(x *goutil.Run) js.Value {
		orig := x.Invoke(146, 49, x.Get(146, 41, this, "_handle"), "getServers", "this._handle.getServers")
		if x.Err == nil && !orig.ToBoolean() {
			orig = x.Array()
		}
		orig = x.Prim(146, 18, d.arrayMap, orig, d.withFamily)
		errno := x.Invoke(150, 38, x.Get(150, 30, this, "_handle"), "setServers", "this._handle.setServers", newSet)
		if x.Err != nil {
			return js.Value{}
		}
		if !errno.StrictEquals(x.Number(0)) {
			x.Invoke(154, 20, x.Get(154, 12, this, "_handle"), "setServers", "this._handle.setServers", orig)
			strerror := x.Get(155, 15, d.cares, "strerror")
			msg := x.Call(156, 19, strerror, js.Value{}, "strerror", errno)
			if x.Err == nil {
				d.throw(x, 157, 13, "ERR_DNS_SET_SERVERS_FAILED", msg, servers)
			}
			return js.Value{}
		}
		if d.buildingSnapshot(x, 160, 9) {
			x.Set(161, 37, x.GetK(161, 11, this, d.kSnapshotStates), "servers", newSet)
		}
		return js.Value{}
	})
}

// withFamilyFn is [kSetServersInternal]'s arrow (val) => { val.unshift(isIP(val[0])); return val; }.
func (d *dnsMod) withFamilyFn(c js.FunctionCall) (js.Value, error) {
	val := c.Argument(0)
	return d.l.In(d.fu, "", 147, 11, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		unshift := x.Get(147, 11, val, "unshift")
		family := d.isIPAt(x, 147, 19, x.GetK(147, 27, val, x.Number(0)))
		x.CallFn(147, 11, unshift, val, "val.unshift", x.Number(float64(family)))
		return val
	})
}

func (d *dnsMod) setLocalAddress(c js.FunctionCall) (js.Value, error) {
	this, ipv4, ipv6 := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fu, "setLocalAddress", 167, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		validateAt(d.r, x, 167, 5, util.ValidateString, ipv4, x.Str("ipv4"))
		if !ipv6.IsUndefined() {
			validateAt(d.r, x, 170, 7, util.ValidateString, ipv6, x.Str("ipv6"))
		}
		x.Invoke(173, 18, x.Get(173, 10, this, "_handle"), "setLocalAddress", "this._handle.setLocalAddress", ipv4, ipv6)
		if d.buildingSnapshot(x, 175, 9) {
			x.Set(176, 42, x.GetK(176, 11, this, d.kSnapshotStates), "localAddress", x.Object("ipv4", ipv4, "ipv6", ipv6))
		}
		return js.Value{}
	})
}

// serializeResolver is ResolverBase's [kSerializeResolver](): its channel dropped from the snapshot
// and made again when the snapshot is deserialized.
func (d *dnsMod) serializeResolver(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return d.l.In(d.fu, "[dns:resolver:serialize]", 183, 18, this, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(183, 18, this, "_handle", x.Null())
		x.Call(184, 5, d.addDeserialize, js.Value{}, "addDeserializeCallback", d.deserialize, this)
		return js.Value{}
	})
}

// deserializeOne is [kSerializeResolver]'s function deserializeResolver(resolver).
func (d *dnsMod) deserializeOne(c js.FunctionCall) (js.Value, error) {
	resolver := c.Argument(0)
	return d.l.In(d.fu, "deserializeResolver", 185, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.CallK(185, 15, 37, resolver, d.kDeserialize, "resolver[kDeserializeResolver]")
		return js.Value{}
	})
}

// deserializeResolver is ResolverBase's [kDeserializeResolver](): the channel of the states the
// snapshot kept.
func (d *dnsMod) deserializeResolver(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return d.l.In(d.fu, "[dns:resolver:deserialize]", 190, 59, this, js.Value{}, func(x *goutil.Run) js.Value {
		states := x.GetK(190, 59, this, d.kSnapshotStates)
		timeout := x.Get(190, 13, states, "timeout")
		tries := x.Get(190, 22, states, "tries")
		local := x.Get(190, 29, states, "localAddress")
		servers := x.Get(190, 43, states, "servers")
		x.CallK(191, 9, 28, this, d.kInitialize, "this[kInitializeHandle]", timeout, tries)
		if x.Err == nil && local.ToBoolean() {
			ipv4 := x.Get(193, 15, local, "ipv4")
			ipv6 := x.Get(193, 21, local, "ipv6")
			x.Invoke(194, 20, x.Get(194, 12, this, "_handle"), "setLocalAddress", "this._handle.setLocalAddress", ipv4, ipv6)
		}
		if x.Err == nil && servers.ToBoolean() {
			x.CallK(197, 11, 32, this, d.kSetServers, "this[kSetServersInternal]", servers, servers)
		}
		return js.Value{}
	})
}

// initializeDns is utils' initializeDns(), which node's pre-execution runs: the default result
// order, --dns-result-order's when given.
func (d *dnsMod) initializeDns(js.FunctionCall) (js.Value, error) {
	return d.l.In(d.fu, "initializeDns", 208, 24, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		order := x.Call(208, 24, d.getOption, js.Value{}, "getOptionValue", x.Str("--dns-result-order"))
		if x.Err != nil {
			return js.Value{}
		}
		if !order.ToBoolean() {
			if d.order.IsUndefined() || d.order.IsNull() {
				d.order = x.Str("verbatim").Keep()
			}
		} else {
			validateAt(d.r, x, 213, 5, util.ValidateOneOf, order, x.Str("--dns-result-order"), d.validOrders)
			if x.Err != nil {
				return js.Value{}
			}
			d.order = order.Keep()
		}
		if d.buildingSnapshot(x, 217, 8) {
			x.Call(221, 3, d.addSerialize, js.Value{}, "addSerializeCallback", d.serialize)
		}
		return js.Value{}
	})
}

// serializeDefault is initializeDns' arrow () => { defaultResolver?.[kSerializeResolver](); }.
func (d *dnsMod) serializeDefault(js.FunctionCall) (js.Value, error) {
	return d.l.In(d.fu, "", 222, 20, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if r := d.defaultResolver; !r.IsUndefined() && !r.IsNull() {
			x.CallK(222, 20, 42, r, d.kSerialize, "defaultResolver?.[kSerializeResolver]")
		}
		return js.Value{}
	})
}

// defaultResolverOf is getDefaultResolver(): the default resolver, a ResolverBase made the first
// time any dns module asks.
func (d *dnsMod) defaultResolverOf() (js.Value, error) {
	if !d.defaultResolver.IsUndefined() {
		return d.defaultResolver, nil
	}
	return d.l.In(d.fu, "getDefaultResolver", 249, 23, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		v := x.Construct(249, 23, d.base)
		if x.Err == nil {
			d.defaultResolver = v.Keep()
		}
		return v
	})
}

// bindDefault is bindDefaultResolver(target, source): target's resolverKeys, source's methods bound
// to the default resolver.
func (d *dnsMod) bindDefault(target, source js.Value) (js.Value, error) {
	return d.l.In(d.fu, "bindDefaultResolver", 259, 27, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		resolver := x.Do(259, 27, d.defaultResolverOf)
		if x.Err != nil {
			return js.Value{}
		}
		scope := x.Object("target", target, "source", source, "defaultResolver", resolver)
		x.Prim(260, 3, d.arrayForEach, d.keys, x.Closure(&d.bindKeyT, "", 1, d.bindKey, scope, false))
		return js.Value{}
	})
}

// bindKey is bindDefaultResolver's arrow (key) => { target[key] = FunctionPrototypeBind(source[key],
// defaultResolver); }.
func (d *dnsMod) bindKey(c js.FunctionCall) (js.Value, error) {
	key, s := c.Argument(0), c.Data
	target, source, resolver := d.l.Var(s, "target"), d.l.Var(s, "source"), d.l.Var(s, "defaultResolver")
	return d.l.In(d.fu, "", 261, 47, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		bound := x.Prim(261, 19, d.bind, x.GetK(261, 47, source, key), resolver)
		x.SetK(261, 17, target, key, bound)
		return js.Value{}
	})
}

// validateHints throws when hints has a flag besides getaddrinfo's AI_ADDRCONFIG, AI_ALL and
// AI_V4MAPPED.
func (d *dnsMod) validateHints(hints js.Value) (js.Value, error) {
	return d.l.In(d.fu, "validateHints", 267, 14, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		var mask int32
		for _, f := range [...]struct {
			name string
			col  int
		}{{"AI_ADDRCONFIG", 11}, {"AI_ALL", 26}, {"AI_V4MAPPED", 34}} {
			mask |= toInt32(x.Num(267, 16, x.Get(266, f.col, d.cares, f.name)))
		}
		h := toInt32(x.Num(267, 14, hints))
		if x.Err == nil && h&^mask != 0 {
			d.throw(x, 268, 11, "ERR_INVALID_ARG_VALUE", "hints", hints)
		}
		return js.Value{}
	})
}

// emitInvalidHostnameWarning is DEP0118's warning, the first time a lookup's hostname is falsy.
func (d *dnsMod) emitInvalidHostnameWarning(hostname js.Value) (js.Value, error) {
	if d.warned {
		return js.Value{}, nil
	}
	return d.l.In(d.fu, "emitInvalidHostnameWarning", 275, 13, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		emit := x.Get(275, 13, d.process, "emitWarning")
		h := x.ToStr(276, 31, hostname)
		msg := x.Add(276, 7, x.Add(276, 7, x.Str(`The provided hostname "`), h),
			x.Str(`" is not a valid hostname, and is supported in the dns module solely for compatibility.`))
		x.CallFn(275, 13, emit, d.process, "process.emitWarning", msg, x.Str("DeprecationWarning"), x.Str("DEP0118"))
		if x.Err == nil {
			d.warned = true
		}
		return js.Value{}
	})
}

func (d *dnsMod) setDefaultResultOrder(c js.FunctionCall) (js.Value, error) {
	value := c.Argument(0)
	return d.l.In(d.fu, "setDefaultResultOrder", 286, 3, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		validateAt(d.r, x, 286, 3, util.ValidateOneOf, value, x.Str("dnsOrder"), d.validOrders)
		if x.Err == nil {
			d.order = value.Keep()
		}
		return js.Value{}
	})
}

// createResolverClass is utils' createResolverClass(resolver): a Resolver whose queries are
// resolver(bindingName)'s, and its resolveMap.
func (d *dnsMod) createResolverClass(c js.FunctionCall) (js.Value, error) {
	resolver := c.Argument(0)
	cls, err := d.newResolverClass(func(i int) (js.Value, error) {
		return d.r.Call(resolver, js.Value{}, d.l.Key(dnsQueries[i].binding))
	})
	if err != nil {
		return js.Value{}, err
	}
	resolveMap, err := d.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := d.r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	if err := resolveMap.SetPrototype(null); err != nil {
		return js.Value{}, err
	}
	for i, q := range dnsQueries {
		if q.rr == "" {
			continue
		}
		if err := d.l.Set(resolveMap, q.rr, cls.queries[i]); err != nil {
			return js.Value{}, err
		}
	}
	return d.l.Scope("resolveMap", resolveMap, "Resolver", cls.ctor)
}

// newResolverClass makes a Resolver, `class Resolver extends ResolverBase {}`, with query(i) its
// method for dnsQueries[i].
func (d *dnsMod) newResolverClass(query func(i int) (js.Value, error)) (*resolverClass, error) {
	ctor, err := goutil.Subclass(d.r, "Resolver", 0, d.base, d.r.NewScopedFunction, d.newResolver)
	if err != nil {
		return nil, err
	}
	cls := &resolverClass{ctor: ctor.Keep(), byType: make(map[string]js.Value, len(dnsQueries))}
	proto, err := d.l.Get(ctor, "prototype")
	if err != nil {
		return nil, err
	}
	for i, q := range dnsQueries {
		fn, err := query(i)
		if err != nil {
			return nil, err
		}
		cls.queries[i] = fn.Keep()
		if q.rr != "" {
			cls.byType[q.rr] = cls.queries[i]
		}
		if err := d.l.Set(proto, q.key, fn); err != nil {
			return nil, err
		}
	}
	return cls, nil
}

// internal/dns/callback_resolver

func loadCallbackResolver(r *js.Runtime, module js.Value) error {
	d, err := dnsOf(r)
	if err != nil {
		return err
	}
	if err := builtin.Take(r, d.l,
		builtin.Imp("internal/errors", &d.dnsException, "DNSException"),
		builtin.Imp("internal/dns/utils", new(js.Value)),
		builtin.Imp("internal/perf/observe", &d.hasObserver, "hasObserver"),
		builtin.Imp("internal/perf/observe", &d.startPerf, "startPerf"),
		builtin.Imp("internal/perf/observe", &d.stopPerf, "stopPerf"),
	); err != nil {
		return err
	}
	cls := &resolverClass{}
	if err := d.symbols(&cls.kResolve, "kPerfHooksDnsLookupResolveContext"); err != nil {
		return err
	}
	if cls.onresolve, err = d.decl("onresolve", 3, d.cbOnresolve); err != nil {
		return err
	}
	made, err := d.newResolverClass(func(i int) (js.Value, error) { return d.decl(dnsQueries[i].binding, 2, d.cbQuery(i)) })
	if err != nil {
		return err
	}
	made.onresolve, made.kResolve = cls.onresolve, cls.kResolve
	d.cb = made
	resolve, err := d.decl("resolve", 3, d.cbResolve)
	if err != nil {
		return err
	}
	if err := d.setProto(d.cb.ctor, "resolve", resolve); err != nil {
		return err
	}
	exports, err := d.l.Scope("Resolver", d.cb.ctor)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// setProto is `ctor.prototype[key] = v`.
func (d *dnsMod) setProto(ctor js.Value, key string, v js.Value) error {
	proto, err := d.l.Get(ctor, "prototype")
	if err != nil {
		return err
	}
	return d.l.Set(proto, key, v)
}

// cbQuery is the callback resolver's query(name, [options,] callback) for dnsQueries[i].
func (d *dnsMod) cbQuery(i int) js.Func {
	binding := dnsQueries[i].binding
	return func(c js.FunctionCall) (js.Value, error) {
		name, options, callback := c.Argument(0), js.Value{}, c.Argument(1)
		if len(c.Arguments) > 2 {
			options, callback = callback, c.Arguments[2]
		}
		this := c.This
		return d.l.In(d.fc, binding, 62, 5, this, d.cb.queries[i], func(x *goutil.Run) js.Value {
			validateAt(d.r, x, 62, 5, util.ValidateString, name, x.Str("name"))
			validateAt(d.r, x, 63, 5, util.ValidateFunction, callback, x.Str("callback"))
			req := x.Construct(65, 17, d.queryWrap)
			bindingName := x.Str(binding)
			x.Set(66, 21, req, "bindingName", bindingName)
			x.Set(67, 18, req, "callback", callback)
			x.Set(68, 18, req, "hostname", name)
			x.Set(69, 20, req, "oncomplete", d.cb.onresolve)
			ttl := false
			if !options.IsUndefined() && !options.IsNull() {
				ttl = x.Get(70, 25, options, "ttl").ToBoolean()
			}
			x.Set(70, 13, req, "ttl", x.Bool(ttl))
			err := x.CallK(71, 29, 42, x.Get(71, 22, this, "_handle"), bindingName, "this._handle[bindingName]", req, name)
			if x.Err != nil {
				return js.Value{}
			}
			if err.ToBoolean() {
				d.throwException(x, 72, 20, err, bindingName, name)
				return js.Value{}
			}
			if d.observed(x, 73, 9) {
				detail := x.Object("host", name, "ttl", x.Get(79, 20, req, "ttl"))
				x.Call(74, 7, d.startPerf, js.Value{}, "startPerf", req, d.cb.kResolve,
					x.Object("type", x.Str("dns"), "name", bindingName, "detail", detail))
			}
			return req
		})
	}
}

// cbOnresolve is the callback resolver's onresolve(err, result, ttls), with which its requests
// complete.
func (d *dnsMod) cbOnresolve(c js.FunctionCall) (js.Value, error) {
	this, err, result, ttls := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fc, "onresolve", 40, 20, this, d.cb.onresolve, func(x *goutil.Run) js.Value {
		if ttls.ToBoolean() && x.Get(40, 20, this, "ttl").ToBoolean() {
			result = d.mapTTLs(x, 41, 14, &d.cbTTLT, d.ttlEntry(d.fc, 42), result, ttls)
		}
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			callback := x.Get(45, 10, this, "callback")
			e := x.Construct(45, 19, d.dnsException, err, x.Get(45, 46, this, "bindingName"), x.Get(45, 64, this, "hostname"))
			x.CallFn(45, 10, callback, this, "this.callback", e)
			return js.Value{}
		}
		x.Invoke(47, 10, this, "callback", "this.callback", x.Null(), result)
		if x.Err == nil && x.GetK(48, 13, this, d.cb.kResolve).ToBoolean() && d.observed(x, 48, 52) {
			x.Call(49, 7, d.stopPerf, js.Value{}, "stopPerf", this, d.cb.kResolve, x.Object("detail", x.Object("result", result)))
		}
		return js.Value{}
	})
}

// cbResolve is the callback Resolver's resolve(hostname, [rrtype,] callback).
func (d *dnsMod) cbResolve(c js.FunctionCall) (js.Value, error) {
	hostname, rrtype, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fc, "resolve", 98, 26, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		var resolver js.Value
		switch {
		case rrtype.IsString():
			resolver = d.cb.byType[rrtype.String()]
		case rrtype.IsFunction():
			resolver, callback = d.cb.byType["A"], rrtype
		default:
			d.throw(x, 103, 11, "ERR_INVALID_ARG_TYPE", "rrtype", "string", rrtype)
			return js.Value{}
		}
		if resolver.IsFunction() {
			return x.Call(107, 12, resolver, c.This, "resolver", hostname, callback)
		}
		d.throw(x, 109, 9, "ERR_INVALID_ARG_VALUE", "rrtype", rrtype)
		return js.Value{}
	})
}

// internal/dns/promises

func loadDNSPromises(r *js.Runtime, module js.Value) error {
	d, err := dnsOf(r)
	if err != nil {
		return err
	}
	if err := builtin.Take(r, d.l,
		builtin.Imp("internal/dns/utils", new(js.Value)),
		builtin.Imp("internal/errors", &d.dnsException, "DNSException"),
		builtin.Imp("internal/net", new(js.Value)),
		builtin.Imp("internal/perf/observe", &d.hasObserver, "hasObserver"),
		builtin.Imp("internal/perf/observe", &d.startPerf, "startPerf"),
		builtin.Imp("internal/perf/observe", &d.stopPerf, "stopPerf"),
	); err != nil {
		return err
	}
	if d.inet, err = inetOf(r); err != nil {
		return err
	}
	cls := &resolverClass{}
	if err := d.symbols(&d.pkLookup, "kPerfHooksDnsLookupContext", &d.pkLookupService,
		"kPerfHooksDnsLookupServiceContext", &cls.kResolve, "kPerfHooksDnsLookupResolveContext"); err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.ponlookup, "onlookup", 2, d.pOnlookup}, {&d.ponlookupall, "onlookupall", 2, d.pOnlookupall},
		{&d.ponservice, "onlookupservice", 3, d.pOnlookupservice}, {&cls.onresolve, "onresolve", 3, d.pOnresolve},
		{&d.pSetServersFn, "defaultResolverSetServers", 1, d.pSetServers},
	} {
		if *f.dst, err = d.decl(f.name, f.length, f.body); err != nil {
			return err
		}
	}
	made, err := d.newResolverClass(func(i int) (js.Value, error) { return d.decl(dnsQueries[i].binding, 2, d.pQuery(i)) })
	if err != nil {
		return err
	}
	made.onresolve, made.kResolve = cls.onresolve, cls.kResolve
	d.pr = made
	resolve, err := d.decl("resolve", 2, d.pResolve)
	if err != nil {
		return err
	}
	if err := d.setProto(d.pr.ctor, "resolve", resolve); err != nil {
		return err
	}
	lookup, err := d.decl("lookup", 2, d.pLookup)
	if err != nil {
		return err
	}
	lookupService, err := d.decl("lookupService", 2, d.pLookupService)
	if err != nil {
		return err
	}
	kv := d.codes([]any{"lookup", lookup, "lookupService", lookupService, "Resolver", d.pr.ctor,
		"getDefaultResultOrder", d.getOrder, "setDefaultResultOrder", d.setOrder, "setServers", d.pSetServersFn})
	exports, err := d.l.Scope(kv...)
	if err != nil {
		return err
	}
	d.pExports = exports.Keep()
	proto, err := d.l.Get(d.pr.ctor, "prototype")
	if err != nil {
		return err
	}
	if _, err := d.bindDefault(exports, proto); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// pOnlookup is promises' onlookup(err, addresses), with which a lookup's request completes.
func (d *dnsMod) pOnlookup(c js.FunctionCall) (js.Value, error) {
	this, err, addresses := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fp, "onlookup", 88, 10, this, d.ponlookup, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			d.reject(x, 88, this, err, x.Str("getaddrinfo"), x.Get(88, 59, this, "hostname"))
			return js.Value{}
		}
		family := x.Get(92, 23, this, "family")
		if x.Err == nil && !family.ToBoolean() {
			family = x.Number(float64(d.isIPAt(x, 92, 33, x.GetK(92, 47, addresses, x.Number(0)))))
		}
		resolve := x.Get(93, 8, this, "resolve")
		x.CallFn(93, 8, resolve, this, "this.resolve", x.Object("address", x.GetK(93, 36, addresses, x.Number(0)), "family", family))
		d.stop(x, 94, 43, 95, this, d.pkLookup, "addresses", addresses)
		return js.Value{}
	})
}

// reject is `this.reject(new DNSException(err, syscall, hostname))` at line, hostname read before.
func (d *dnsMod) reject(x *goutil.Run, line int, this, err, syscall, hostname js.Value) {
	reject := x.Get(line, 10, this, "reject")
	e := x.Construct(line, 17, d.dnsException, err, syscall, hostname)
	x.CallFn(line, 10, reject, this, "this.reject", e)
}

// stop is `if (this[key] && hasObserver('dns')) stopPerf(this, key, { detail: { name: v } })`, the
// test at line:11 and line:obsCol, stopPerf at stopLine:5.
func (d *dnsMod) stop(x *goutil.Run, line, obsCol, stopLine int, this, key js.Value, name string, v js.Value) {
	if x.Err == nil && x.GetK(line, 11, this, key).ToBoolean() && d.observed(x, line, obsCol) {
		x.Call(stopLine, 5, d.stopPerf, js.Value{}, "stopPerf", this, key, x.Object("detail", x.Object(name, v)))
	}
}

// pOnlookupall is promises' onlookupall(err, addresses): each address made { address, family }.
func (d *dnsMod) pOnlookupall(c js.FunctionCall) (js.Value, error) {
	this, err, addresses := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fp, "onlookupall", 101, 10, this, d.ponlookupall, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			d.reject(x, 101, this, err, x.Str("getaddrinfo"), x.Get(101, 59, this, "hostname"))
			return js.Value{}
		}
		family := x.Get(105, 23, this, "family")
		n := x.Num(107, 31, x.Get(107, 33, addresses, "length"))
		for i := 0; x.Err == nil && float64(i) < n; i++ {
			index := x.Number(float64(i))
			address := x.GetK(108, 30, addresses, index)
			fam := family
			if !fam.ToBoolean() {
				fam = x.Number(float64(d.isIPAt(x, 112, 25, x.GetK(112, 39, addresses, index))))
			}
			x.SetK(110, 18, addresses, index, x.Object("address", address, "family", fam))
		}
		x.Invoke(116, 8, this, "resolve", "this.resolve", addresses)
		d.stop(x, 117, 43, 118, this, d.pkLookup, "addresses", addresses)
		return js.Value{}
	})
}

// createLookupPromise is a promise of the lookup of hostname, settled by its request's completion.
func (d *dnsMod) createLookupPromise(family, hostname, all js.Value, hints float64, dnsOrder js.Value) (js.Value, error) {
	return d.l.In(d.fp, "createLookupPromise", 136, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		scope := x.Object("family", family, "hostname", hostname, "all", all, "hints", x.Number(hints), "dnsOrder", dnsOrder)
		return x.Construct(136, 10, d.promise, x.Closure(&d.lookupExecT, "", 2, d.lookupExecutor, scope, false))
	})
}

// lookupExecutor is createLookupPromise's executor (resolve, reject) => ...
func (d *dnsMod) lookupExecutor(c js.FunctionCall) (js.Value, error) {
	resolve, reject, s := c.Argument(0), c.Argument(1), c.Data
	family, hostname, all := d.l.Var(s, "family"), d.l.Var(s, "hostname"), d.l.Var(s, "all")
	hints, dnsOrder := d.l.Var(s, "hints"), d.l.Var(s, "dnsOrder")
	return d.l.In(d.fp, "", 137, 9, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !hostname.ToBoolean() {
			x.Do(138, 7, func() (js.Value, error) { return d.emitInvalidHostnameWarning(hostname) })
			var v js.Value
			if all.ToBoolean() {
				v = x.Array()
			} else {
				f := 4.0
				if family.StrictEquals(x.Number(6)) {
					f = 6
				}
				v = x.Object("address", x.Null(), "family", x.Number(f))
			}
			x.Call(139, 7, resolve, js.Value{}, "resolve", v)
			return js.Value{}
		}
		if matched := d.isIPAt(x, 143, 27, hostname); matched != 0 {
			result := x.Object("address", hostname, "family", x.Number(float64(matched)))
			if all.ToBoolean() {
				result = x.Array(result)
			}
			x.Call(147, 7, resolve, js.Value{}, "resolve", result)
			return js.Value{}
		}
		req := x.Construct(151, 17, d.addrWrap)
		x.Set(153, 16, req, "family", family)
		x.Set(154, 18, req, "hostname", hostname)
		oncomplete := d.ponlookup
		if all.ToBoolean() {
			oncomplete = d.ponlookupall
		}
		x.Set(155, 20, req, "oncomplete", oncomplete)
		x.Set(156, 17, req, "resolve", resolve)
		x.Set(157, 16, req, "reject", reject)
		order := d.orderOf(dnsOrder)
		err := x.Call(167, 17, d.getaddrinfo, js.Value{}, "getaddrinfo", req, hostname, family, hints, order)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			x.Call(170, 7, reject, js.Value{}, "reject", x.Construct(170, 14, d.dnsException, err, x.Str("getaddrinfo"), hostname))
		} else if d.observed(x, 171, 16) {
			d.startLookup(x, 179, 7, req, d.pkLookup, hostname, family, hints, order, dnsOrder)
		}
		return js.Value{}
	})
}

// startLookup is a lookup's startPerf(req, key, { type: 'dns', name: 'lookup', detail }) at line:col.
func (d *dnsMod) startLookup(x *goutil.Run, line, col int, req, key, hostname, family, hints, order, dnsOrder js.Value) {
	detail := x.Object("hostname", hostname, "family", family, "hints", hints,
		"verbatim", x.Bool(order.StrictEquals(d.orderVerbatim)), "order", dnsOrder)
	x.Call(line, col, d.startPerf, js.Value{}, "startPerf", req, key,
		x.Object("type", x.Str("dns"), "name", x.Str("lookup"), "detail", detail))
}

// pLookup is dns/promises' lookup(hostname, options).
func (d *dnsMod) pLookup(c js.FunctionCall) (js.Value, error) {
	hostname, options := c.Argument(0), c.Argument(1)
	return d.l.In(d.fp, "lookup", 204, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		hints := 0.0
		family, all, dnsOrder := x.Number(0), x.Bool(false), d.order
		if hostname.ToBoolean() {
			validateAt(d.r, x, 204, 5, util.ValidateString, hostname, x.Str("hostname"))
		}
		switch {
		case options.IsNumber():
			validateAt(d.r, x, 208, 5, util.ValidateOneOf, options, x.Str("family"), d.validFamilies)
			family = options
		case !options.IsUndefined() && options.TypeOf() != "object":
			d.throw(x, 211, 11, "ERR_INVALID_ARG_TYPE", "options", []string{"integer", "object"}, options)
		default:
			if present(x, 213, 16, options, "hints") {
				validateAt(d.r, x, 214, 7, util.ValidateNumber, x.Get(214, 30, options, "hints"), x.Str("options.hints"))
				hints = float64(toUint32(x.Num(215, 29, x.Get(215, 23, options, "hints"))))
				x.Do(216, 7, func() (js.Value, error) { return d.validateHints(x.Number(hints)) })
			}
			if present(x, 218, 16, options, "family") {
				validateAt(d.r, x, 219, 7, util.ValidateOneOf, x.Get(219, 29, options, "family"), x.Str("options.family"), d.validFamilies)
				family = x.Get(220, 24, options, "family")
			}
			if present(x, 222, 16, options, "all") {
				validateAt(d.r, x, 223, 7, util.ValidateBoolean, x.Get(223, 31, options, "all"), x.Str("options.all"))
				all = x.Get(224, 21, options, "all")
			}
			if present(x, 226, 16, options, "verbatim") {
				validateAt(d.r, x, 227, 7, util.ValidateBoolean, x.Get(227, 31, options, "verbatim"), x.Str("options.verbatim"))
				dnsOrder = d.verbatimOrder(x.Get(228, 26, options, "verbatim"))
			}
			if present(x, 230, 16, options, "order") {
				validateAt(d.r, x, 231, 7, util.ValidateOneOf, x.Get(231, 29, options, "order"), x.Str("options.order"), d.validOrders)
				dnsOrder = x.Get(232, 26, options, "order")
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(236, 10, func() (js.Value, error) { return d.createLookupPromise(family, hostname, all, hints, dnsOrder) })
	})
}

// verbatimOrder is `verbatim ? 'verbatim' : 'ipv4first'`.
func (d *dnsMod) verbatimOrder(verbatim js.Value) js.Value {
	if verbatim.ToBoolean() {
		return d.l.Key("verbatim")
	}
	return d.l.Key("ipv4first")
}

// pOnlookupservice is promises' onlookupservice(err, hostname, service).
func (d *dnsMod) pOnlookupservice(c js.FunctionCall) (js.Value, error) {
	this, err, hostname, service := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fp, "onlookupservice", 242, 10, this, d.ponservice, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			d.reject(x, 242, this, err, x.Str("getnameinfo"), x.Get(242, 59, this, "host"))
			return js.Value{}
		}
		x.Invoke(246, 8, this, "resolve", "this.resolve", x.Object("hostname", hostname, "service", service))
		if x.Err == nil && x.GetK(247, 11, this, d.pkLookupService).ToBoolean() && d.observed(x, 247, 50) {
			x.Call(248, 5, d.stopPerf, js.Value{}, "stopPerf", this, d.pkLookupService,
				x.Object("detail", x.Object("hostname", hostname, "service", service)))
		}
		return js.Value{}
	})
}

// createLookupServicePromise is a promise of the lookup of hostname:port's name and service.
func (d *dnsMod) createLookupServicePromise(hostname, port js.Value) (js.Value, error) {
	return d.l.In(d.fp, "createLookupServicePromise", 253, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		scope := x.Object("hostname", hostname, "port", port)
		return x.Construct(253, 10, d.promise, x.Closure(&d.serviceExecT, "", 2, d.serviceExecutor, scope, false))
	})
}

// serviceExecutor is createLookupServicePromise's executor (resolve, reject) => ...
func (d *dnsMod) serviceExecutor(c js.FunctionCall) (js.Value, error) {
	resolve, reject, s := c.Argument(0), c.Argument(1), c.Data
	hostname, port := d.l.Var(s, "hostname"), d.l.Var(s, "port")
	return d.l.In(d.fp, "", 254, 17, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		req := x.Construct(254, 17, d.nameWrap)
		x.Set(256, 18, req, "hostname", hostname)
		x.Set(257, 14, req, "port", port)
		x.Set(258, 20, req, "oncomplete", d.ponservice)
		x.Set(259, 17, req, "resolve", resolve)
		x.Set(260, 16, req, "reject", reject)
		err := x.Call(262, 17, d.getnameinfo, js.Value{}, "getnameinfo", req, hostname, port)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			x.Call(265, 7, reject, js.Value{}, "reject", x.Construct(265, 14, d.dnsException, err, x.Str("getnameinfo"), hostname))
		} else if d.observed(x, 266, 14) {
			x.Call(267, 7, d.startPerf, js.Value{}, "startPerf", req, d.pkLookupService, x.Object("type", x.Str("dns"),
				"name", x.Str("lookupService"), "detail", x.Object("host", hostname, "port", port)))
		}
		return js.Value{}
	})
}

// pLookupService is dns/promises' lookupService(address, port).
func (d *dnsMod) pLookupService(c js.FunctionCall) (js.Value, error) {
	address, port := c.Argument(0), c.Argument(1)
	return d.l.In(d.fp, "lookupService", 281, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if len(c.Arguments) != 2 {
			d.throw(x, 281, 11, "ERR_MISSING_ARGS", "address", "port")
			return js.Value{}
		}
		if d.isIPAt(x, 283, 7, address) == 0 {
			if x.Err == nil {
				d.throw(x, 284, 11, "ERR_INVALID_ARG_VALUE", "address", address)
			}
			return js.Value{}
		}
		validateAt(d.r, x, 286, 3, util.ValidatePort, port)
		n := x.Do(288, 46, func() (js.Value, error) { f, err := port.ToNumber(); return d.r.Number(f), err })
		if x.Err != nil {
			return js.Value{}
		}
		return x.Do(288, 10, func() (js.Value, error) { return d.createLookupServicePromise(address, n) })
	})
}

// pOnresolve is promises' onresolve(err, result, ttls).
func (d *dnsMod) pOnresolve(c js.FunctionCall) (js.Value, error) {
	this, err, result, ttls := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fp, "onresolve", 294, 10, this, d.pr.onresolve, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			d.reject(x, 294, this, err, x.Get(294, 44, this, "bindingName"), x.Get(294, 62, this, "hostname"))
			return js.Value{}
		}
		if ttls.ToBoolean() && x.Get(298, 20, this, "ttl").ToBoolean() {
			result = d.mapTTLs(x, 299, 14, &d.pTTLT, d.ttlEntry(d.fp, 300), result, ttls)
		}
		x.Invoke(302, 8, this, "resolve", "this.resolve", result)
		d.stop(x, 303, 50, 304, this, d.pr.kResolve, "result", result)
		return js.Value{}
	})
}

// pQuery is the promise resolver's query(name, options) for dnsQueries[i].
func (d *dnsMod) pQuery(i int) js.Func {
	binding := dnsQueries[i].binding
	return func(c js.FunctionCall) (js.Value, error) {
		name, options, this := c.Argument(0), c.Argument(1), c.This
		return d.l.In(d.fp, binding, 338, 5, this, d.pr.queries[i], func(x *goutil.Run) js.Value {
			validateAt(d.r, x, 338, 5, util.ValidateString, name, x.Str("name"))
			ttl := false
			if x.Err == nil && !options.IsUndefined() && !options.IsNull() {
				ttl = x.Get(340, 27, options, "ttl").ToBoolean()
			}
			if x.Err != nil {
				return js.Value{}
			}
			return x.Do(341, 12, func() (js.Value, error) {
				return d.l.In(d.fp, "createResolverPromise", 309, 10, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
					scope := y.Object("resolver", this, "bindingName", y.Str(binding), "hostname", name, "ttl", y.Bool(ttl))
					return y.Construct(309, 10, d.promise, y.Closure(&d.queryExecT, "", 2, d.queryExecutor, scope, false))
				})
			})
		})
	}
}

// queryExecutor is createResolverPromise's executor (resolve, reject) => ...
func (d *dnsMod) queryExecutor(c js.FunctionCall) (js.Value, error) {
	resolve, reject, s := c.Argument(0), c.Argument(1), c.Data
	resolver, binding, hostname, ttl := d.l.Var(s, "resolver"), d.l.Var(s, "bindingName"), d.l.Var(s, "hostname"), d.l.Var(s, "ttl")
	return d.l.In(d.fp, "", 310, 17, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		req := x.Construct(310, 17, d.queryWrap)
		x.Set(312, 21, req, "bindingName", binding)
		x.Set(313, 18, req, "hostname", hostname)
		x.Set(314, 20, req, "oncomplete", d.pr.onresolve)
		x.Set(315, 17, req, "resolve", resolve)
		x.Set(316, 16, req, "reject", reject)
		x.Set(317, 13, req, "ttl", ttl)
		err := x.CallK(319, 33, 46, x.Get(319, 26, resolver, "_handle"), binding, "resolver._handle[bindingName]", req, hostname)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			x.Call(322, 7, reject, js.Value{}, "reject", x.Construct(322, 14, d.dnsException, err, binding, hostname))
		} else if d.observed(x, 323, 14) {
			x.Call(324, 7, d.startPerf, js.Value{}, "startPerf", req, d.pr.kResolve, x.Object("type", x.Str("dns"),
				"name", binding, "detail", x.Object("host", hostname, "ttl", ttl)))
		}
		return js.Value{}
	})
}

// pResolve is the promise Resolver's resolve(hostname, rrtype).
func (d *dnsMod) pResolve(c js.FunctionCall) (js.Value, error) {
	hostname, rrtype := c.Argument(0), c.Argument(1)
	return d.l.In(d.fp, "resolve", 352, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		resolver := d.pr.byType["A"]
		if !rrtype.IsUndefined() {
			validateAt(d.r, x, 352, 5, util.ValidateString, rrtype, x.Str("rrtype"))
			if x.Err != nil {
				return js.Value{}
			}
			if resolver = d.pr.byType[rrtype.String()]; !resolver.IsFunction() {
				d.throw(x, 357, 13, "ERR_INVALID_ARG_VALUE", "rrtype", rrtype)
				return js.Value{}
			}
		}
		return x.Call(362, 10, resolver, c.This, "resolver", hostname)
	})
}

// pSetServers is dns/promises' setServers(servers): a new default resolver with them.
func (d *dnsMod) pSetServers(c js.FunctionCall) (js.Value, error) {
	servers := c.Argument(0)
	return d.l.In(d.fp, "defaultResolverSetServers", 370, 20, c.This, d.pSetServersFn, func(x *goutil.Run) js.Value {
		resolver := x.Construct(370, 20, d.pr.ctor)
		x.Invoke(372, 12, resolver, "setServers", "resolver.setServers", servers)
		if x.Err != nil {
			return js.Value{}
		}
		d.defaultResolver = resolver.Keep()
		proto := x.Get(374, 48, d.pr.ctor, "prototype")
		x.Do(374, 3, func() (js.Value, error) { return d.bindDefault(d.pExports, proto) })
		return js.Value{}
	})
}

// dns

func loadDNS(r *js.Runtime, module js.Value) error {
	d, err := dnsOf(r)
	if err != nil {
		return err
	}
	if err := builtin.Take(r, d.l,
		builtin.Imp("internal/net", new(js.Value)),
		builtin.Imp("internal/util", &d.promisifyArgs, "customPromisifyArgs"),
		builtin.Imp("internal/errors", &d.dnsException, "DNSException"),
		builtin.Imp("internal/dns/utils", new(js.Value)),
		builtin.Imp("internal/dns/callback_resolver", new(js.Value)),
		builtin.Imp("internal/perf/observe", &d.hasObserver, "hasObserver"),
		builtin.Imp("internal/perf/observe", &d.startPerf, "startPerf"),
		builtin.Imp("internal/perf/observe", &d.stopPerf, "stopPerf"),
	); err != nil {
		return err
	}
	if d.inet, err = inetOf(r); err != nil {
		return err
	}
	if err := d.symbols(&d.kLookup, "kPerfHooksDnsLookupContext", &d.kLookupService, "kPerfHooksDnsLookupServiceContext"); err != nil {
		return err
	}
	var lookup, lookupService js.Value
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.onlookup, "onlookup", 2, d.onlookupFn}, {&d.onlookupall, "onlookupall", 2, d.onlookupallFn},
		{&lookup, "lookup", 3, d.lookup}, {&d.onservice, "onlookupservice", 3, d.onlookupserviceFn},
		{&lookupService, "lookupService", 3, d.lookupService},
		{&d.setServersFn, "defaultResolverSetServers", 1, d.setServersDefault},
	} {
		if *f.dst, err = d.decl(f.name, f.length, f.body); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		fn    js.Value
		names [2]string
	}{{lookup, [2]string{"address", "family"}}, {lookupService, [2]string{"hostname", "service"}}} {
		names, err := r.NewArray(d.l.Key(p.names[0]), d.l.Key(p.names[1]))
		if err != nil {
			return err
		}
		if err := p.fn.DefineDataProperty(d.promisifyArgs, names, false, false, false); err != nil {
			return err
		}
	}
	kv := []any{"lookup", lookup, "lookupService", lookupService, "Resolver", d.cb.ctor,
		"getDefaultResultOrder", d.getOrder, "setDefaultResultOrder", d.setOrder, "setServers", d.setServersFn}
	for _, k := range [...]string{"AI_ADDRCONFIG", "AI_ALL", "AI_V4MAPPED"} {
		v, err := d.l.Get(d.cares, k)
		if err != nil {
			return err
		}
		kv = append(kv, k[3:], v)
	}
	exports, err := d.l.Scope(d.codes(kv)...)
	if err != nil {
		return err
	}
	d.exports = exports.Keep()
	proto, err := d.l.Get(d.cb.ctor, "prototype")
	if err != nil {
		return err
	}
	if _, err := d.bindDefault(exports, proto); err != nil {
		return err
	}
	get, err := r.NewScopedMethod("get", 0, d.promisesGetter)
	if err != nil {
		return err
	}
	if err := exports.DefineAccessorProperty("promises", get, js.Value{}, true, true); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// promisesGetter is dns.promises' getter: internal/dns/promises, loaded the first time.
func (d *dnsMod) promisesGetter(c js.FunctionCall) (js.Value, error) {
	if d.promises.IsUndefined() {
		v, err := d.l.In(d.fd, "get", 370, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
			return x.Do(370, 20, func() (js.Value, error) { return builtin.Require(d.r, "internal/dns/promises") })
		})
		if err != nil {
			return js.Value{}, err
		}
		d.promises = v.Keep()
	}
	return d.promises, nil
}

// callback is `this.callback(new DNSException(err, syscall, this.hostname))` at line, the callback
// read at col.
func (d *dnsMod) callback(x *goutil.Run, line, col int, this, err js.Value, syscall string) js.Value {
	callback := x.Get(line, col, this, "callback")
	e := x.Construct(line, col+9, d.dnsException, err, x.Str(syscall), x.Get(line, 68, this, "hostname"))
	return x.CallFn(line, col, callback, this, "this.callback", e)
}

// onlookupFn is dns.js's onlookup(err, addresses), with which a lookup's request completes.
func (d *dnsMod) onlookupFn(c js.FunctionCall) (js.Value, error) {
	this, err, addresses := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fd, "onlookup", 111, 17, this, d.onlookup, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			return d.callback(x, 111, 17, this, err, "getaddrinfo")
		}
		callback := x.Get(113, 8, this, "callback")
		first := x.GetK(113, 32, addresses, x.Number(0))
		family := x.Get(113, 42, this, "family")
		if x.Err == nil && !family.ToBoolean() {
			family = x.Number(float64(d.isIPAt(x, 113, 52, x.GetK(113, 66, addresses, x.Number(0)))))
		}
		x.CallFn(113, 8, callback, this, "this.callback", x.Null(), first, family)
		if x.Err == nil && x.GetK(114, 11, this, d.kLookup).ToBoolean() && d.observed(x, 114, 43) {
			x.Call(115, 5, d.stopPerf, js.Value{}, "stopPerf", this, d.kLookup, x.Object("detail", x.Object("addresses", addresses)))
		}
		return js.Value{}
	})
}

// onlookupallFn is dns.js's onlookupall(err, addresses): each address made { address, family }.
func (d *dnsMod) onlookupallFn(c js.FunctionCall) (js.Value, error) {
	this, err, addresses := c.This, c.Argument(0), c.Argument(1)
	return d.l.In(d.fd, "onlookupall", 122, 17, this, d.onlookupall, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			return d.callback(x, 122, 17, this, err, "getaddrinfo")
		}
		family := x.Get(125, 23, this, "family")
		n := x.Num(126, 31, x.Get(126, 33, addresses, "length"))
		for i := 0; x.Err == nil && float64(i) < n; i++ {
			index := x.Number(float64(i))
			addr := x.GetK(127, 27, addresses, index)
			fam := family
			if !fam.ToBoolean() {
				fam = x.Number(float64(d.isIPAt(x, 130, 25, addr)))
			}
			x.SetK(128, 18, addresses, index, x.Object("address", addr, "family", fam))
		}
		x.Invoke(134, 8, this, "callback", "this.callback", x.Null(), addresses)
		if x.Err == nil && x.GetK(135, 11, this, d.kLookup).ToBoolean() && d.observed(x, 135, 43) {
			x.Call(136, 5, d.stopPerf, js.Value{}, "stopPerf", this, d.kLookup, x.Object("detail", x.Object("addresses", addresses)))
		}
		return js.Value{}
	})
}

// nextTick is process.nextTick(...args) at line:col, the function read before args were made.
func (d *dnsMod) nextTick(x *goutil.Run, line, col int, tick js.Value, args ...js.Value) {
	x.CallFn(line, col, tick, d.process, "process.nextTick", args...)
}

// lookup is dns.lookup(hostname, [options,] callback).
func (d *dnsMod) lookup(c js.FunctionCall) (js.Value, error) {
	hostname, options, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fd, "lookup", 151, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		hints := 0.0
		family, all, dnsOrder := x.Number(0), x.Bool(false), d.order
		if hostname.ToBoolean() {
			validateAt(d.r, x, 151, 5, util.ValidateString, hostname, x.Str("hostname"))
		}
		switch {
		case options.IsFunction():
			callback = options
		case options.IsNumber():
			validateAt(d.r, x, 158, 5, util.ValidateFunction, callback, x.Str("callback"))
			validateAt(d.r, x, 160, 5, util.ValidateOneOf, options, x.Str("family"), d.validFamilies)
			family = options
		case !options.IsUndefined() && options.TypeOf() != "object":
			cb := callback
			if len(c.Arguments) == 2 {
				cb = options
			}
			validateAt(d.r, x, 163, 5, util.ValidateFunction, cb, x.Str("callback"))
			d.throw(x, 164, 11, "ERR_INVALID_ARG_TYPE", "options", []string{"integer", "object"}, options)
		default:
			validateAt(d.r, x, 166, 5, util.ValidateFunction, callback, x.Str("callback"))
			if x.Err == nil && present(x, 168, 16, options, "hints") {
				validateAt(d.r, x, 169, 7, util.ValidateNumber, x.Get(169, 30, options, "hints"), x.Str("options.hints"))
				hints = float64(toUint32(x.Num(170, 29, x.Get(170, 23, options, "hints"))))
				x.Do(171, 7, func() (js.Value, error) { return d.validateHints(x.Number(hints)) })
			}
			if x.Err == nil && present(x, 173, 16, options, "family") {
				switch f := x.Get(174, 23, options, "family"); {
				case goutil.Is(f, "IPv4"):
					family = x.Number(4)
				case goutil.Is(f, "IPv6"):
					family = x.Number(6)
				case x.Err == nil:
					validateAt(d.r, x, 182, 11, util.ValidateOneOf, x.Get(182, 33, options, "family"), x.Str("options.family"), d.validFamilies)
					family = x.Get(183, 28, options, "family")
				}
			}
			if x.Err == nil && present(x, 187, 16, options, "all") {
				validateAt(d.r, x, 188, 7, util.ValidateBoolean, x.Get(188, 31, options, "all"), x.Str("options.all"))
				all = x.Get(189, 21, options, "all")
			}
			if x.Err == nil && present(x, 191, 16, options, "verbatim") {
				validateAt(d.r, x, 192, 7, util.ValidateBoolean, x.Get(192, 31, options, "verbatim"), x.Str("options.verbatim"))
				dnsOrder = d.verbatimOrder(x.Get(193, 26, options, "verbatim"))
			}
			if x.Err == nil && present(x, 195, 16, options, "order") {
				validateAt(d.r, x, 196, 7, util.ValidateOneOf, x.Get(196, 29, options, "order"), x.Str("options.order"), d.validOrders)
				dnsOrder = x.Get(197, 26, options, "order")
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if !hostname.ToBoolean() {
			x.Do(202, 5, func() (js.Value, error) { return d.emitInvalidHostnameWarning(hostname) })
			if all.ToBoolean() {
				tick := x.Get(204, 15, d.process, "nextTick")
				d.nextTick(x, 204, 15, tick, callback, x.Null(), x.Array())
			} else {
				tick := x.Get(206, 15, d.process, "nextTick")
				f := 4.0
				if family.StrictEquals(x.Number(6)) {
					f = 6
				}
				d.nextTick(x, 206, 15, tick, callback, x.Null(), x.Null(), x.Number(f))
			}
			return x.Object()
		}
		if matched := d.isIPAt(x, 211, 25, hostname); matched != 0 {
			if all.ToBoolean() {
				tick := x.Get(214, 15, d.process, "nextTick")
				d.nextTick(x, 214, 15, tick, callback, x.Null(), x.Array(x.Object("address", hostname, "family", x.Number(float64(matched)))))
			} else {
				tick := x.Get(217, 15, d.process, "nextTick")
				d.nextTick(x, 217, 15, tick, callback, x.Null(), hostname, x.Number(float64(matched)))
			}
			return x.Object()
		}
		req := x.Construct(222, 15, d.addrWrap)
		x.Set(223, 16, req, "callback", callback)
		x.Set(224, 14, req, "family", family)
		x.Set(225, 16, req, "hostname", hostname)
		oncomplete := d.onlookup
		if all.ToBoolean() {
			oncomplete = d.onlookupall
		}
		x.Set(226, 18, req, "oncomplete", oncomplete)
		order := d.orderOf(dnsOrder)
		h := x.Number(hints)
		err := x.Invoke(236, 21, d.cares, "getaddrinfo", "cares.getaddrinfo", req, hostname, family, h, order)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			tick := x.Get(240, 13, d.process, "nextTick")
			d.nextTick(x, 240, 13, tick, callback, x.Construct(240, 32, d.dnsException, err, x.Str("getaddrinfo"), hostname))
			return x.Object()
		}
		if d.observed(x, 243, 7) {
			d.startLookup(x, 252, 5, req, d.kLookup, hostname, family, h, order, dnsOrder)
		}
		return req
	})
}

// onlookupserviceFn is dns.js's onlookupservice(err, hostname, service).
func (d *dnsMod) onlookupserviceFn(c js.FunctionCall) (js.Value, error) {
	this, err, hostname, service := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fd, "onlookupservice", 263, 17, this, d.onservice, func(x *goutil.Run) js.Value {
		if err.ToBoolean() {
			return d.callback(x, 263, 17, this, err, "getnameinfo")
		}
		x.Invoke(265, 8, this, "callback", "this.callback", x.Null(), hostname, service)
		if x.Err == nil && x.GetK(266, 11, this, d.kLookupService).ToBoolean() && d.observed(x, 266, 50) {
			x.Call(267, 5, d.stopPerf, js.Value{}, "stopPerf", this, d.kLookupService,
				x.Object("detail", x.Object("hostname", hostname, "service", service)))
		}
		return js.Value{}
	})
}

// lookupService is dns.lookupService(address, port, callback).
func (d *dnsMod) lookupService(c js.FunctionCall) (js.Value, error) {
	address, port, callback := c.Argument(0), c.Argument(1), c.Argument(2)
	return d.l.In(d.fd, "lookupService", 274, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if len(c.Arguments) != 3 {
			d.throw(x, 274, 11, "ERR_MISSING_ARGS", "address", "port", "callback")
			return js.Value{}
		}
		if d.isIPAt(x, 276, 7, address) == 0 {
			if x.Err == nil {
				d.throw(x, 277, 11, "ERR_INVALID_ARG_VALUE", "address", address)
			}
			return js.Value{}
		}
		validateAt(d.r, x, 279, 3, util.ValidatePort, port)
		validateAt(d.r, x, 281, 3, util.ValidateFunction, callback, x.Str("callback"))
		n := x.Do(283, 10, func() (js.Value, error) { f, err := port.ToNumber(); return d.r.Number(f), err })
		if x.Err != nil {
			return js.Value{}
		}
		req := x.Construct(285, 15, d.nameWrap)
		x.Set(286, 16, req, "callback", callback)
		x.Set(287, 16, req, "hostname", address)
		x.Set(288, 12, req, "port", n)
		x.Set(289, 18, req, "oncomplete", d.onservice)
		err := x.Invoke(291, 21, d.cares, "getnameinfo", "cares.getnameinfo", req, address, n)
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			d.throwException(x, 292, 18, err, x.Str("getnameinfo"), address)
			return js.Value{}
		}
		if d.observed(x, 293, 7) {
			x.Call(294, 5, d.startPerf, js.Value{}, "startPerf", req, d.kLookupService, x.Object("type", x.Str("dns"),
				"name", x.Str("lookupService"), "detail", x.Object("host", address, "port", n)))
		}
		return req
	})
}

// setServersDefault is dns.setServers(servers), defaultResolverSetServers: a new default resolver
// with them, its methods bound in dns's exports, and in dns.promises' once that was read.
func (d *dnsMod) setServersDefault(c js.FunctionCall) (js.Value, error) {
	servers := c.Argument(0)
	return d.l.In(d.fd, "defaultResolverSetServers", 310, 20, c.This, d.setServersFn, func(x *goutil.Run) js.Value {
		resolver := x.Construct(310, 20, d.cb.ctor)
		x.Invoke(312, 12, resolver, "setServers", "resolver.setServers", servers)
		if x.Err != nil {
			return js.Value{}
		}
		d.defaultResolver = resolver.Keep()
		proto := x.Get(314, 48, d.cb.ctor, "prototype")
		x.Do(314, 3, func() (js.Value, error) { return d.bindDefault(d.exports, proto) })
		if x.Err == nil && !d.promises.IsUndefined() {
			pproto := x.Get(317, 53, x.Get(317, 44, d.promises, "Resolver"), "prototype")
			x.Do(317, 5, func() (js.Value, error) { return d.bindDefault(d.promises, pproto) })
		}
		return js.Value{}
	})
}

// dns/promises

func loadPublicDNSPromises(r *js.Runtime, module js.Value) error {
	v, err := builtin.Require(r, "internal/dns/promises")
	if err != nil {
		return err
	}
	return module.Set("exports", v)
}
