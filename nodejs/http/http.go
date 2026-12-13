package http

import (
	"slices"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// httpMod is node's "http" (lib/http.js): createServer, request and get over the classes of the
// _http_* modules, and the module's accessors.
type httpMod struct {
	r                                             *js.Runtime
	server, client, agentExports, parsers, undici js.Value
	maxHeaderSize, validateInteger, maxName       js.Value
	fr                                            [2][nHSites]js.FrameSite // [1]: the function run by new
	setMax, setMaxStore, agentGet, agentSet       js.FrameSite
	globalAgent, parsersMax, endKey               js.PropKey
}

// The calls createServer, request and get make, at node's positions.
const (
	hsCreateServer = iota
	hsRequest
	hsGetRequest
	hsGetEnd
	nHSites
)

var httpSites = [nHSites]struct {
	name         string
	line, column int
}{
	hsCreateServer: {"createServer", 63, 10}, hsRequest: {"request", 102, 10}, hsGetRequest: {"get", 113, 15},
	hsGetEnd: {"get", 114, 7},
}

func init() {
	builtin.RegisterInternal("http", loadHTTP)
}

func loadHTTP(r *js.Runtime, module js.Value) error {
	m := &httpMod{r: r}
	for i, s := range httpSites {
		m.fr[0][i] = r.FrameSite(s.name, "node:http", s.line, s.column)
		m.fr[1][i] = r.FrameSite("new "+s.name, "node:http", s.line, s.column)
	}
	m.setMax = r.FrameSite("setMaxIdleHTTPParsers", "node:http", 142, 5)
	m.setMaxStore = r.FrameSite("setMaxIdleHTTPParsers", "node:http", 143, 17)
	m.agentGet = r.MethodFrameSite("get", "globalAgent", "node:http", 166, 22)
	m.agentSet = r.MethodFrameSite("set", "globalAgent", "node:http", 169, 27)
	var err error
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{{&m.globalAgent, "globalAgent"}, {&m.parsersMax, "max"}, {&m.endKey, "end"}} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	for _, s := range []struct {
		dst *js.Value
		v   string
	}{{&m.maxName, "max"}} {
		if *s.dst, err = r.ToValue(s.v); err != nil {
			return err
		}
		*s.dst = s.dst.Keep()
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"_http_agent", "_http_client", "_http_common", "_http_incoming",
		"_http_outgoing", "_http_server", "internal/validators"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return err
		}
	}
	m.agentExports = mods["_http_agent"].Keep()
	if m.validateInteger, err = mods["internal/validators"].Get("validateInteger"); err != nil {
		return err
	}
	m.validateInteger = m.validateInteger.Keep()
	get := func(id, name string) (js.Value, error) {
		v, err := mods[id].Get(name)
		return v.Keep(), err
	}
	if m.server, err = get("_http_server", "Server"); err != nil {
		return err
	}
	if m.client, err = get("_http_client", "ClientRequest"); err != nil {
		return err
	}
	if m.parsers, err = get("_http_common", "parsers"); err != nil {
		return err
	}
	methods, err := m.sortedMethods(mods["_http_common"])
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name, id, from string
	}{
		{"_connectionListener", "_http_server", "_connectionListener"}, {"METHODS", "", ""},
		{"STATUS_CODES", "_http_server", "STATUS_CODES"}, {"Agent", "_http_agent", "Agent"},
		{"ClientRequest", "_http_client", "ClientRequest"}, {"IncomingMessage", "_http_incoming", "IncomingMessage"},
		{"OutgoingMessage", "_http_outgoing", "OutgoingMessage"}, {"Server", "_http_server", "Server"},
		{"ServerResponse", "_http_server", "ServerResponse"},
	} {
		v := methods
		if e.id != "" {
			if v, err = mods[e.id].Get(e.from); err != nil {
				return err
			}
		}
		if err := exports.Set(e.name, v); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{{"createServer", 2, m.createServer}} {
		fn, err := m.function(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	for _, name := range []string{"validateHeaderName", "validateHeaderValue"} {
		v, err := mods["_http_outgoing"].Get(name)
		if err != nil {
			return err
		}
		if err := exports.Set(name, v); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
		method bool
	}{{"get", 3, m.get, false}, {"request", 3, m.request, false}, {"setMaxIdleHTTPParsers", 1, m.setMaxIdleHTTPParsers, true}} {
		var fn js.Value
		if f.method {
			fn, err = r.NewLentMethod(f.name, f.length, f.fn)
		} else {
			fn, err = m.function(f.name, f.length, f.fn)
		}
		if err != nil {
			return err
		}
		if err := exports.Set(f.name, fn); err != nil {
			return err
		}
	}
	if err := m.accessors(exports); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// sortedMethods is METHODS: methods.toSorted().
func (m *httpMod) sortedMethods(common js.Value) (js.Value, error) {
	list, err := common.Get("methods")
	if err != nil {
		return js.Value{}, err
	}
	n, err := list.Length()
	if err != nil {
		return js.Value{}, err
	}
	names := make([]string, n)
	for i := range names {
		v, err := list.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		names[i] = v.String()
	}
	slices.Sort(names)
	items := make([]js.Value, len(names))
	for i, s := range names {
		if items[i], err = m.r.ToValue(s); err != nil {
			return js.Value{}, err
		}
	}
	return m.r.NewArray(items...)
}

// accessors defines maxHeaderSize, globalAgent, WebSocket, CloseEvent and MessageEvent, which node
// defines with getters (globalAgent with a setter too).
func (m *httpMod) accessors(exports js.Value) error {
	r := m.r
	for _, a := range []struct {
		name string
		get  js.Func
		set  js.Func
	}{
		{"maxHeaderSize", m.maxHeaderSizeJS, nil},
		{"globalAgent", m.globalAgentJS, m.setGlobalAgent},
		{"WebSocket", m.undiciGetter("WebSocket"), nil},
		{"CloseEvent", m.undiciGetter("CloseEvent"), nil},
		{"MessageEvent", m.undiciGetter("MessageEvent"), nil},
	} {
		get, err := r.NewLentMethod("get", 0, a.get)
		if err != nil {
			return err
		}
		var set js.Value
		if a.set != nil {
			if set, err = r.NewLentMethod("set", 1, a.set); err != nil {
				return err
			}
		}
		if err := exports.DefineAccessorProperty(a.name, get, set, true, true); err != nil {
			return err
		}
	}
	return nil
}

func (m *httpMod) maxHeaderSizeJS(js.FunctionCall) (js.Value, error) {
	if m.maxHeaderSize.IsUndefined() {
		options, err := builtin.Require(m.r, "internal/options")
		if err != nil {
			return js.Value{}, err
		}
		name, err := m.r.ToValue("--max-http-header-size")
		if err != nil {
			return js.Value{}, err
		}
		v, err := invokeNamed(options, "getOptionValue", name)
		if err != nil {
			return js.Value{}, err
		}
		m.maxHeaderSize = v.Keep()
	}
	return m.maxHeaderSize, nil
}

func (m *httpMod) globalAgentJS(c js.FunctionCall) (v js.Value, err error) {
	err = m.r.InFrame(m.agentGet, c.This, func() (err error) {
		v, err = m.agentExports.GetProp(m.globalAgent)
		return err
	})
	return v, err
}

func (m *httpMod) setGlobalAgent(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.InFrame(m.agentSet, c.This, func() error {
		return m.agentExports.SetProp(m.globalAgent, c.Argument(0))
	})
}

// undiciGetter is the getter of one of the classes lib/http.js takes from undici, loaded once.
func (m *httpMod) undiciGetter(name string) js.Func {
	return func(js.FunctionCall) (js.Value, error) {
		if m.undici.Runtime() == nil {
			u, err := builtin.Require(m.r, "internal/deps/undici/undici")
			if err != nil {
				return js.Value{}, err
			}
			m.undici = u.Keep()
		}
		return m.undici.Get(name)
	}
}

// function makes one of http.js's own functions: a constructor, as a function declaration is, whose
// body knows whether new runs it.
func (m *httpMod) function(name string, length int, fn js.Func) (js.Value, error) {
	f, err := m.r.NewLentConstructor(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return f, f.DefineDataProperty("length", m.r.Number(float64(length)), false, false, true)
}

// site is the site s of the function c runs, under new or not.
func (m *httpMod) site(s int, c js.FunctionCall) js.FrameSite {
	if c.NewTarget.IsUndefined() {
		return m.fr[0][s]
	}
	return m.fr[1][s]
}

// createServer is createServer(opts, requestListener): new Server(opts, requestListener).
func (m *httpMod) createServer(c js.FunctionCall) (ret js.Value, err error) {
	err = m.r.InFrame(m.site(hsCreateServer, c), c.This, func() (err error) {
		ret, err = m.r.New(m.server, c.Argument(0), c.Argument(1))
		return err
	})
	return ret, err
}

// newRequest is new ClientRequest(url, options, cb) at node's request, site.
func (m *httpMod) newRequest(site js.FrameSite, this js.Value, c js.FunctionCall) (ret js.Value, err error) {
	err = m.r.InFrame(site, this, func() (err error) {
		ret, err = m.r.New(m.client, c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return ret, err
}

func (m *httpMod) request(c js.FunctionCall) (js.Value, error) {
	return m.newRequest(m.site(hsRequest, c), c.This, c)
}

// get is get(url, options, cb): a request, ended.
func (m *httpMod) get(c js.FunctionCall) (req js.Value, err error) {
	err = m.r.InFrame(m.site(hsGetRequest, c), c.This, func() (err error) {
		if req, err = m.newRequest(m.fr[0][hsRequest], js.Value{}, c); err != nil {
			return err
		}
		m.r.MoveFrame(m.site(hsGetEnd, c))
		end, err := req.GetProp(m.endKey)
		if err != nil {
			return err
		}
		_, err = callMethod(m.r, end, req, "req.end")
		return err
	})
	return req, err
}

// setMaxIdleHTTPParsers is setMaxIdleHTTPParsers(max): the parsers' pool's size.
func (m *httpMod) setMaxIdleHTTPParsers(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.InFrame(m.setMax, c.This, func() error {
		if _, err := m.validateInteger.Call(js.Value{}, c.Argument(0), m.maxName, m.r.Number(1)); err != nil {
			return err
		}
		m.r.MoveFrame(m.setMaxStore)
		return setProp(m.r, m.parsers, m.parsersMax, c.Argument(0))
	})
}
