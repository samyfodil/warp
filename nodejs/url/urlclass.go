package url

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// The WHATWG URL class as node's lib/internal/url.js has it: the record in Go, the URLSearchParams
// it hands out in a private slot, kept in step both ways (an edit to either reaches the other, the
// URL lazily). Where node's class reaches a private member of an object that is no URL, the
// TypeError is V8's for that member.

var privSearchParams = js.NewPrivate("#searchParams")

type urlData struct {
	rec      record
	modified bool // the URLSearchParams changed since the href last caught up
}

// A URL's internal fields cache what its getters answer; machine code reads them (js.FastFieldRead).
// A change of the record drops the strings, a change of the query's parameters drops the search. The
// last field holds the module's brand, which no other object's fields hold, so that machine code
// answers for a URL alone.
const (
	fieldPathname = iota
	fieldSearch
	fieldHash
	fieldSearchParams
	fieldBrand
	fieldCount
)

// cache is x, kept in field i of the URL this when it has the fields, for the getter's next call.
func (m *mod) cache(this js.Value, i int, x js.Value) (js.Value, error) {
	if this.InternalFieldCount() != fieldCount {
		return x, nil
	}
	return x, this.Fields().Set(i, x)
}

// cached is the string of field i, after the first read of any of the three has cached them all:
// a URL read once is usually read again for its other parts, and one read costs one call.
func (m *mod) cached(this js.Value, d *urlData, i int) (js.Value, error) {
	if this.InternalFieldCount() != fieldCount {
		return js.Value{}, nil
	}
	if i == fieldSearch {
		if err := m.ensureSearchUpdated(this, d); err != nil {
			return js.Value{}, err
		}
	}
	f := this.Fields()
	if err := f.Set(fieldPathname, m.val(d.rec.pathname())); err != nil {
		return js.Value{}, err
	}
	if err := f.Set(fieldHash, m.val(d.rec.hash())); err != nil {
		return js.Value{}, err
	}
	if !d.modified {
		if err := f.Set(fieldSearch, m.val(d.rec.search())); err != nil {
			return js.Value{}, err
		}
	}
	return f.Get(i), nil
}

// dropCached forgets the strings cached from fields first to last.
func (m *mod) dropCached(this js.Value, first, last int) error {
	if this.InternalFieldCount() != fieldCount {
		return nil
	}
	f := this.Fields()
	for i := first; i <= last; i++ {
		if err := f.Set(i, js.Value{}); err != nil {
			return err
		}
	}
	return nil
}

type modKey struct{}

// mod is the internal/url module of one runtime.
type mod struct {
	r                           *js.Runtime
	urlCtor, urlProto           js.Value
	urlBrand                    js.Value
	paramsCtor, paramsProto     js.Value
	iterProto, iteratorProto    js.Value
	contextProto                js.Value
	inspectCustom, toStringTag  js.Value
	iteratorSym, contextSym     js.Value
	transferMode                js.Value
	inspect, removeColors       js.Value
	getConstructorOf            js.Value
	ownKeys                     js.Value
	getOwnPropertyDescriptor    js.Value
	objectAssign, decodeURIComp js.Value
	querystring, path           js.Value
	// parsed is the records the URL class parsed (parseCached), by input and base.
	parsed map[parseKey]record

	fileURLToPathFn js.Value
	sites           map[uint32]js.FrameSite // internal/url's, by line and column
}

// site is the frame of internal/url's function name at line:col.
func (m *mod) site(name string, line, col int) js.FrameSite {
	k := uint32(line)<<12 | uint32(col)
	s, ok := m.sites[k]
	if !ok {
		if m.sites == nil {
			m.sites = map[uint32]js.FrameSite{}
		}
		s = m.r.FrameSite(name, "node:internal/url", line, col)
		m.sites[k] = s
	}
	return s
}

// at moves the running frame, internal/url's function name's, to line:col.
func (m *mod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

func (m *mod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

// class makes a class constructor named name over construct: `new` only, its prototype
// non-writable. It and the members below are scoped: the URL's state is Go data on the object and
// its URLSearchParams a private slot, so nothing is kept past a call. The prototype's members are added after, then its toStringTag, as node's own keys
// list strings before symbols.
func (m *mod) class(name string, length int, construct js.Func) (js.Value, js.Value, error) {
	ctor, err := goutil.Class(m.r, name, length, m.r.NewScopedFunction, construct)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return m.classOf(ctor)
}

// rawClass is class with a raw constructor, for a class a server constructs per request.
func (m *mod) rawClass(name string, length int, construct js.RawFunc) (js.Value, js.Value, error) {
	ctor, err := goutil.RawClass(m.r, name, length, construct)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	return m.classOf(ctor)
}

// classOf is the constructor ctor and its prototype.
func (m *mod) classOf(ctor js.Value) (js.Value, js.Value, error) {
	proto, err := ctor.Get("prototype")
	return ctor, proto, err
}

// method defines a class method (no prototype, not a constructor), enumerable as node's
// kEnumerableProperty makes them.
func (m *mod) method(o js.Value, name string, length int, enumerable bool, fn js.Func) error {
	f, err := m.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(name, f, true, enumerable, true)
}

func (m *mod) symbolMethod(o, key js.Value, name string, length int, fn js.Func) error {
	f, err := m.r.NewScopedMethod(name, length, fn)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(key, f, true, false, true)
}

func (m *mod) getter(o js.Value, name string, enumerable bool, get js.Func) error {
	return m.accessor(o, name, enumerable, get, nil)
}

func (m *mod) accessor(o js.Value, name string, enumerable bool, get, set js.Func) error {
	return m.cachedAccessor(o, name, enumerable, -1, get, set)
}

// cachedAccessor is accessor whose getter caches its answer in the internal field i of the URL
// when i is not negative.
func (m *mod) cachedAccessor(o js.Value, name string, enumerable bool, i int, get, set js.Func) error {
	g, err := m.r.NewScopedMethod("get "+name, 0, get)
	if err != nil {
		return err
	}
	if i >= 0 {
		n := func(x int) js.Value { return m.r.Number(float64(x)) }
		data := js.FastPathData{Values: []js.Value{n(i), n(fieldCount), n(fieldBrand), m.urlBrand}}
		if err := m.r.SetFastPath(g, js.FastFieldRead, data); err != nil {
			return err
		}
	}
	var s js.Value
	if set != nil {
		if s, err = m.r.NewScopedMethod("set "+name, 1, set); err != nil {
			return err
		}
	}
	return o.DefineAccessorProperty(name, g, s, enumerable, true)
}

// markUncloneable is markTransferMode(obj, false, false): structuredClone refuses obj.
func (m *mod) markUncloneable(obj js.Value) error { return obj.SetKeyValue(m.transferMode, m.val(0)) }

// The TypeErrors V8 gives node's URL class for an object without its private members: the method
// reached first (#ensureSearchParamsUpdated, a private method) or the field.
func (m *mod) notURL() error { return m.r.ThrowTypeError("Receiver must be an instance of class URL") }

func (m *mod) noContext() error {
	return m.r.ThrowTypeError("Cannot read private member #context from an object whose class did not declare it")
}

func (m *mod) urlData(this js.Value, missing func() error) (*urlData, error) {
	if d, ok := webidl.Data[*urlData](m.r, this); ok {
		return d, nil
	}
	return nil, missing()
}

// searchFromParams is `?` and the URLSearchParams serialized, or "" when it has no entries, read
// through its size and toString as node reads them.
func (m *mod) searchFromParams(sp js.Value) (string, error) {
	if sp.IsUndefined() {
		return "", nil
	}
	size, err := sp.Get("size")
	if err != nil {
		return "", err
	}
	if !size.ToBoolean() {
		return "", nil
	}
	s, err := sp.ToString()
	return "?" + s, err
}

// updateContext is #updateContext: the URL takes rec; when the change may move the query
// (an href or search setter) a URLSearchParams it handed out takes the new query.
func (m *mod) updateContext(this js.Value, d *urlData, rec record, mayMoveSearch bool) error {
	sp, err := this.GetPrivate(privSearchParams)
	if err != nil {
		return err
	}
	var previous string
	if mayMoveSearch && !sp.IsUndefined() {
		if d.modified {
			if previous, err = m.searchFromParams(sp); err != nil {
				return err
			}
		} else {
			previous = d.rec.search()
		}
	}
	d.rec = rec
	if err := m.dropCached(this, fieldPathname, fieldHash); err != nil {
		return err
	}
	if sp.IsUndefined() {
		return nil
	}
	if mayMoveSearch {
		if current := rec.search(); previous != current {
			if err := m.setParams(sp, current); err != nil {
				return err
			}
			d.modified = false
		}
	}
	return m.ensureSearchUpdated(this, d)
}

// ensureSearchUpdated is #ensureSearchParamsUpdated: a URLSearchParams edited since the href last
// caught up writes its query into the URL.
func (m *mod) ensureSearchUpdated(this js.Value, d *urlData) error {
	if !d.modified {
		return nil
	}
	d.modified = false
	sp, err := this.GetPrivate(privSearchParams)
	if err != nil {
		return err
	}
	search, err := m.searchFromParams(sp)
	if err != nil {
		return err
	}
	rec, _ := updateRecord(d.rec.href, kSearch, search)
	return m.updateContext(this, d, rec, false)
}

// setParams is setURLSearchParams: the URLSearchParams takes the entries of query.
func (m *mod) setParams(sp js.Value, query string) error {
	pd, _ := webidl.Data[*paramsData](m.r, sp)
	pd.list = nil
	if query == "" {
		return nil
	}
	list, err := m.parseParams(query)
	pd.list = list
	return err
}

// searchParamsModified is setURLSearchParamsModified: the URL learns its URLSearchParams changed,
// and drops a query it has without telling the URLSearchParams.
func (m *mod) searchParamsModified(url js.Value) error {
	d, ok := webidl.Data[*urlData](m.r, url)
	if !ok {
		return nil
	}
	d.modified = true
	if err := m.dropCached(url, fieldSearch, fieldSearch); err != nil {
		return err
	}
	if !d.rec.hasSearch() {
		return nil
	}
	rec, _ := updateRecord(d.rec.href, kSearch, "")
	return m.updateContext(url, d, rec, false)
}

func (m *mod) installURL() error {
	r := m.r
	brand, err := r.NewObject()
	if err != nil {
		return err
	}
	m.urlBrand = brand.Keep()
	// The frames of node's constructor where it throws or converts its arguments.
	const script = "node:internal/url"
	missingSite, inputSite := r.ConstructFrameSite("URL", script, 807, 13), r.ConstructFrameSite("URL", script, 811, 5)
	baseSite, parseSite := r.ConstructFrameSite("URL", script, 814, 7), r.ConstructFrameSite("URL", script, 819, 25)
	// str is `${v}` in the frame at site, which only a value that is no string may need.
	str := func(this, v js.Value, site js.FrameSite) (s string, err error) {
		if v.IsString() {
			return v.String(), nil
		}
		return s, r.InFrame(site, this, func() (err error) {
			s, err = v.ToString()
			return err
		})
	}
	ctor, proto, err := m.rawClass("URL", 1, func(c js.RawCall) (js.Raw, error) {
		this := c.Lend(c.This())
		if err := this.SetInternalFieldCount(fieldCount); err != nil {
			return js.Raw{}, err
		}
		if err := this.Fields().Set(fieldBrand, m.urlBrand); err != nil {
			return js.Raw{}, err
		}
		if err := m.markUncloneable(this); err != nil {
			return js.Raw{}, err
		}
		if c.Len() == 0 {
			return js.Raw{}, r.InFrame(missingSite, this, func() error { return errors.MissingArgs(r, "url") })
		}
		input, err := str(this, c.Lend(c.Arg(0)), inputSite)
		if err != nil {
			return js.Raw{}, err
		}
		var base *string
		if b := c.Arg(1); !b.IsUndefined() {
			s, err := str(this, c.Lend(b), baseSite)
			if err != nil {
				return js.Raw{}, err
			}
			base = &s
		}
		rec, ok := m.parseCached(input, base)
		if !ok {
			return js.Raw{}, r.InFrame(parseSite, this, func() error { return throwInvalidURL(r, input, base) })
		}
		d := &urlData{}
		if err := c.SetHostData(c.This(), d); err != nil {
			return js.Raw{}, err
		}
		return js.Raw{}, m.updateContext(this, d, rec, false)
	})
	if err != nil {
		return err
	}
	m.urlCtor, m.urlProto = ctor, proto

	hrefOf := func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, m.notURL)
		if err != nil {
			return js.Value{}, err
		}
		if err := m.ensureSearchUpdated(call.This, d); err != nil {
			return js.Value{}, err
		}
		return m.val(d.rec.href), nil
	}
	if err := m.method(proto, "toString", 0, true, hrefOf); err != nil {
		return err
	}
	if err := m.accessor(proto, "href", true, hrefOf, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, m.noContext)
		if err != nil {
			return js.Value{}, err
		}
		value, err := call.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		rec, ok := updateRecord(d.rec.href, kHref, value)
		if !ok {
			return js.Value{}, invalidURL(r, value)
		}
		return js.Value{}, m.updateContext(call.This, d, rec, true)
	}); err != nil {
		return err
	}
	if err := m.getter(proto, "origin", true, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, m.noContext)
		if err != nil {
			return js.Value{}, err
		}
		return m.origin(call.This, d)
	}); err != nil {
		return err
	}
	// Each part: its getter slices the record, its setter updates the href through the URL setter.
	parts := []struct {
		name   string
		action int
		get    func(record) string
		field  int
	}{
		{"protocol", kProtocol, record.protocol, -1},
		{"username", kUsername, record.username, -1},
		{"password", kPassword, record.password, -1},
		{"host", kHost, record.host, -1},
		{"hostname", kHostname, record.hostname, -1},
		{"port", kPort, nil, -1},
		{"pathname", kPathname, record.pathname, fieldPathname},
		{"search", kSearch, nil, fieldSearch},
	}
	for _, p := range parts {
		p := p
		get := func(call js.FunctionCall) (js.Value, error) {
			d, err := m.urlData(call.This, m.noContext)
			if err != nil {
				return js.Value{}, err
			}
			if p.name == "port" {
				if d.rec.hasPort() {
					return m.val(itoa(d.rec.c.Port)), nil
				}
				return m.val(""), nil
			}
			if p.field == fieldPathname && call.This.InternalFieldCount() == fieldCount {
				return m.cached(call.This, d, p.field)
			}
			return m.val(p.get(d.rec)), nil
		}
		if p.name == "search" {
			get = func(call js.FunctionCall) (js.Value, error) {
				d, err := m.urlData(call.This, m.notURL)
				if err != nil {
					return js.Value{}, err
				}
				if call.This.InternalFieldCount() == fieldCount {
					return m.cached(call.This, d, fieldSearch)
				}
				if err := m.ensureSearchUpdated(call.This, d); err != nil {
					return js.Value{}, err
				}
				return m.val(d.rec.search()), nil
			}
		}
		set := func(call js.FunctionCall) (js.Value, error) {
			d, err := m.urlData(call.This, m.noContext)
			if err != nil {
				return js.Value{}, err
			}
			value, err := call.Argument(0).ToString()
			if err != nil {
				return js.Value{}, err
			}
			if p.action == kSearch {
				value = webidl.ToWellFormed(value)
			}
			if rec, ok := updateRecord(d.rec.href, p.action, value); ok {
				return js.Value{}, m.updateContext(call.This, d, rec, p.action == kSearch)
			}
			return js.Value{}, nil
		}
		if err := m.cachedAccessor(proto, p.name, true, p.field, get, set); err != nil {
			return err
		}
	}
	if err := m.cachedAccessor(proto, "searchParams", true, fieldSearchParams, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, func() error {
			return r.ThrowTypeError("Cannot read private member #searchParams from an object whose class did not declare it")
		})
		if err != nil {
			return js.Value{}, err
		}
		sp, err := call.This.GetPrivate(privSearchParams)
		if err != nil {
			return js.Value{}, err
		}
		if !sp.IsUndefined() {
			return m.cache(call.This, fieldSearchParams, sp)
		}
		// Made on demand: most URLs never hand one out.
		if sp, err = r.Construct(m.paramsCtor, m.paramsCtor, m.val(d.rec.search())); err != nil {
			return js.Value{}, err
		}
		if err := sp.SetPrivate(privContext, call.This); err != nil {
			return js.Value{}, err
		}
		if err := call.This.SetPrivate(privSearchParams, sp); err != nil {
			return js.Value{}, err
		}
		d.modified = false
		return m.cache(call.This, fieldSearchParams, sp)
	}, nil); err != nil {
		return err
	}
	if err := m.cachedAccessor(proto, "hash", true, fieldHash, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, m.noContext)
		if err != nil {
			return js.Value{}, err
		}
		if call.This.InternalFieldCount() == fieldCount {
			return m.cached(call.This, d, fieldHash)
		}
		return m.val(d.rec.hash()), nil
	}, func(call js.FunctionCall) (js.Value, error) {
		d, err := m.urlData(call.This, m.noContext)
		if err != nil {
			return js.Value{}, err
		}
		value, err := call.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		if rec, ok := updateRecord(d.rec.href, kHash, value); ok {
			return js.Value{}, m.updateContext(call.This, d, rec, false)
		}
		return js.Value{}, nil
	}); err != nil {
		return err
	}
	if err := m.method(proto, "toJSON", 0, true, hrefOf); err != nil {
		return err
	}
	if err := m.symbolMethod(proto, m.inspectCustom, "[nodejs.util.inspect.custom]", 2, m.inspectURL); err != nil {
		return err
	}
	if err := proto.DefineDataProperty(m.toStringTag, m.val("URL"), false, false, true); err != nil {
		return err
	}

	if err := m.method(ctor, "parse", 1, true, func(call js.FunctionCall) (js.Value, error) {
		if len(call.Arguments) == 0 {
			return js.Value{}, errors.MissingArgs(r, "url")
		}
		input, base, err := m.inputAndBase(call)
		if err != nil {
			return js.Value{}, err
		}
		rec, ok := m.parseCached(input, base)
		if !ok {
			return m.val(nil), nil
		}
		return m.newURL(rec)
	}); err != nil {
		return err
	}
	if err := m.method(ctor, "canParse", 1, true, func(call js.FunctionCall) (js.Value, error) {
		if len(call.Arguments) == 0 {
			return js.Value{}, errors.MissingArgs(r, "url")
		}
		input, base, err := m.inputAndBase(call)
		if err != nil {
			return js.Value{}, err
		}
		_, ok := m.parseCached(input, base)
		return m.val(ok), nil
	}); err != nil {
		return err
	}
	return m.installObjectURLMethods()
}

func (m *mod) inputAndBase(call js.FunctionCall) (string, *string, error) {
	input, err := call.Argument(0).ToString()
	if err != nil {
		return "", nil, err
	}
	if b := call.Argument(1); !b.IsUndefined() {
		s, err := b.ToString()
		if err != nil {
			return "", nil, err
		}
		return input, &s, nil
	}
	return input, nil, nil
}

// newURL is a URL of rec, made as node makes the ones URL.parse and pathToFileURL return.
func (m *mod) newURL(rec record) (js.Value, error) {
	u, err := m.r.NewHostObject(m.urlProto, &urlData{rec: rec})
	if err != nil {
		return js.Value{}, err
	}
	return u, m.markUncloneable(u)
}

// origin is URL.prototype.origin: a special scheme's own, "null" for file:, and for blob: that of
// the URL its path names when that is http(s).
func (m *mod) origin(this js.Value, d *urlData) (js.Value, error) {
	protocol := d.rec.protocol()
	if d.rec.scheme != 1 {
		if d.rec.scheme == 6 {
			return m.val("null"), nil
		}
		host, err := this.Get("host")
		if err != nil {
			return js.Value{}, err
		}
		h, err := host.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return m.val(protocol + "//" + h), nil
	}
	if protocol == "blob:" {
		path, err := this.Get("pathname")
		if err != nil {
			return js.Value{}, err
		}
		p, err := path.ToString()
		if err != nil {
			return js.Value{}, err
		}
		if rec, ok := parseRecord(p, nil); p != "" && ok && (rec.scheme == 0 || rec.scheme == 2) {
			return m.val(rec.protocol() + "//" + rec.host()), nil
		}
	}
	return m.val("null"), nil
}

// inspectURL is URL.prototype[inspect.custom](depth, opts).
func (m *mod) inspectURL(call js.FunctionCall) (js.Value, error) {
	r := m.r
	depth, opts := call.Argument(0), call.Argument(1)
	if depth.IsNumber() {
		if n, _ := depth.ToNumber(); n < 0 {
			return call.This, nil
		}
	}
	ctor, err := m.getConstructorOf.Call(js.Value{}, call.This)
	if err != nil {
		return js.Value{}, err
	}
	if !ctor.ToBoolean() {
		ctor = m.urlCtor
	}
	protoObj, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := protoObj.Set("constructor", ctor); err != nil {
		return js.Value{}, err
	}
	obj, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := obj.SetPrototype(protoObj); err != nil {
		return js.Value{}, err
	}
	for _, k := range []string{"href", "origin", "protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "searchParams", "hash"} {
		v, err := call.This.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		if err := obj.Set(k, v); err != nil {
			return js.Value{}, err
		}
	}
	showHidden, err := goutil.Get(r, opts, m.val("showHidden"))
	if err != nil {
		return js.Value{}, err
	}
	if showHidden.ToBoolean() {
		d, err := m.urlData(call.This, m.noContext)
		if err != nil {
			return js.Value{}, err
		}
		ctx, err := m.contextObject(d.rec)
		if err != nil {
			return js.Value{}, err
		}
		if err := obj.SetKey(m.contextSym, ctx); err != nil {
			return js.Value{}, err
		}
	}
	name, err := ctor.Get("name")
	if err != nil {
		return js.Value{}, err
	}
	n, err := name.ToString()
	if err != nil {
		return js.Value{}, err
	}
	s, err := m.inspectValue(obj, opts)
	if err != nil {
		return js.Value{}, err
	}
	return m.val(n + " " + s), nil
}

// contextObject is node's URLContext for rec, as inspect shows a URL's with showHidden.
func (m *mod) contextObject(rec record) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrototype(m.contextProto); err != nil {
		return js.Value{}, err
	}
	c := rec.c
	for _, f := range []struct {
		k string
		v any
	}{{"href", rec.href}, {"protocol_end", c.ProtocolEnd}, {"username_end", c.UsernameEnd}, {"host_start", c.HostStart},
		{"host_end", c.HostEnd}, {"pathname_start", c.PathnameStart}, {"search_start", c.SearchStart},
		{"hash_start", c.HashStart}, {"port", c.Port}, {"scheme_type", rec.scheme}} {
		if err := o.Set(f.k, f.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// installContext makes URLContext, whose prototype has the hasPort, hasSearch and hasHash getters
// over the instance's offsets.
func (m *mod) installContext() error {
	_, proto, err := m.class("URLContext", 0, func(call js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	for _, g := range []struct{ name, field string }{{"hasPort", "port"}, {"hasSearch", "search_start"}, {"hasHash", "hash_start"}} {
		field := g.field
		if err := m.getter(proto, g.name, false, func(call js.FunctionCall) (js.Value, error) {
			v, err := call.This.Get(field)
			if err != nil {
				return js.Value{}, err
			}
			n, err := v.ToNumber()
			return m.val(err == nil && n != 4294967295), err
		}); err != nil {
			return err
		}
	}
	m.contextProto = proto
	return nil
}

func itoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func modOf(r *js.Runtime) (*mod, error) {
	if m, ok := r.Data(modKey{}).(*mod); ok {
		return m, nil
	}
	m := &mod{r: r, parsed: map[parseKey]record{}}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&m.iteratorProto, "IteratorPrototype"}, {&m.ownKeys, "ReflectOwnKeys"}, {&m.getOwnPropertyDescriptor, "ReflectGetOwnPropertyDescriptor"},
		{&m.objectAssign, "ObjectAssign"}, {&m.decodeURIComp, "decodeURIComponent"}} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return nil, err
		}
	}
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&m.toStringTag, "toStringTag"}, {&m.iteratorSym, "iterator"}} {
		if *s.dst, err = r.Symbol(s.name); err != nil {
			return nil, err
		}
	}
	if m.contextSym, err = r.NewSymbol("context"); err != nil {
		return nil, err
	}
	if m.transferMode, err = builtin.PrivateSymbol(r, "transfer_mode_private_symbol"); err != nil {
		return nil, err
	}
	inspectMod, err := builtin.Require(r, "internal/util/inspect")
	if err != nil {
		return nil, err
	}
	if m.inspect, err = inspectMod.Get("inspect"); err != nil {
		return nil, err
	}
	if m.inspectCustom, err = m.inspect.Get("custom"); err != nil {
		return nil, err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return nil, err
	}
	if m.removeColors, err = util.Get("removeColors"); err != nil {
		return nil, err
	}
	if m.getConstructorOf, err = util.Get("getConstructorOf"); err != nil {
		return nil, err
	}
	if m.querystring, err = builtin.Require(r, "querystring"); err != nil {
		return nil, err
	}
	if m.path, err = builtin.Require(r, "path"); err != nil {
		return nil, err
	}
	if err := m.installIterator(); err != nil {
		return nil, err
	}
	if err := m.installParams(); err != nil {
		return nil, err
	}
	if err := m.installURL(); err != nil {
		return nil, err
	}
	if err := m.installContext(); err != nil {
		return nil, err
	}
	r.SetData(modKey{}, m)
	return m, nil
}
