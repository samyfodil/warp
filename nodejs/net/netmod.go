package net

import (
	stderrors "errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// netMod is node's "net" module (lib/net.js, docs/84 step 6): createServer, connect and the
// module's exports over the Go Socket and Server.
type netMod struct {
	s   *socketMod
	srv *serverMod
	r   *js.Runtime

	clientChannel, blockList, socketAddress, emitWarning js.Value
	warned                                               bool
	simultaneousAccepts                                  js.Value
	k                                                    netKeys
}

type netKeys struct {
	setTimeout, hasSubscribers, publish, socket, env, manyAccepts, simAccepts, setSimAccepts js.PropKey
}

func init() {
	builtin.RegisterInternal("net", loadNet)
}

func loadNet(r *js.Runtime, module js.Value) error {
	if _, err := builtin.Require(r, "internal/net/server"); err != nil {
		return err
	}
	s, _ := r.Data(socketKey{}).(*socketMod)
	srv, _ := r.Data(serverKey{}).(*serverMod)
	if s == nil || srv == nil {
		return stderrors.New("net: internal/net/server did not load")
	}
	m := &netMod{s: s, srv: srv, r: r}
	dc, err := builtin.Require(r, "diagnostics_channel")
	if err != nil {
		return err
	}
	ch, err := invokeNamed(dc, "channel", s.str("net.client.socket"))
	if err != nil {
		return err
	}
	m.clientChannel = ch.Keep()
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.k.setTimeout, "setTimeout"}, {&m.k.hasSubscribers, "hasSubscribers"}, {&m.k.publish, "publish"},
		{&m.k.socket, "socket"}, {&m.k.env, "env"}, {&m.k.manyAccepts, "NODE_MANY_ACCEPTS"},
		{&m.k.simAccepts, "_simultaneousAccepts"}, {&m.k.setSimAccepts, "setSimultaneousAccepts"},
	} {
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	inet, err := builtin.Require(r, "internal/net")
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) (js.Value, error) {
		return goutil.LentFunction(r, name, length, f)
	}
	connect, err := fn("connect", 0, m.connectJS)
	if err != nil {
		return err
	}
	createServer, err := fn("createServer", 2, func(c js.FunctionCall) (js.Value, error) {
		return r.New(srv.ctor, c.Argument(0), c.Argument(1))
	})
	if err != nil {
		return err
	}
	simLength := 0
	if s.cn.isWindows {
		simLength = 1
	}
	setSim, err := fn("_setSimultaneousAccepts", simLength, m.setSimultaneousAcceptsJS)
	if err != nil {
		return err
	}
	set := func(name string, v js.Value) error { return exports.Set(name, v) }
	if err := set("_createServerHandle", srv.createServerHandle); err != nil {
		return err
	}
	if err := set("_normalizeArgs", s.cn.normalizeArgs); err != nil {
		return err
	}
	if err := set("_setSimultaneousAccepts", setSim); err != nil {
		return err
	}
	for _, g := range []struct {
		name, module, export string
		dst                  *js.Value
	}{
		{"BlockList", "internal/blocklist", "BlockList", &m.blockList},
		{"SocketAddress", "internal/socketaddress", "SocketAddress", &m.socketAddress},
	} {
		get, err := fn("get "+g.name, 0, func(js.FunctionCall) (js.Value, error) {
			if g.dst.IsUndefined() {
				mod, err := builtin.Require(r, g.module)
				if err != nil {
					return js.Value{}, err
				}
				v, err := mod.Get(g.export)
				if err != nil {
					return js.Value{}, err
				}
				*g.dst = v.Keep()
			}
			return *g.dst, nil
		})
		if err != nil {
			return err
		}
		if err := exports.DefineAccessorProperty(g.name, get, js.Value{}, true, true); err != nil {
			return err
		}
	}
	if err := set("connect", connect); err != nil {
		return err
	}
	if err := set("createConnection", connect); err != nil {
		return err
	}
	if err := set("createServer", createServer); err != nil {
		return err
	}
	for _, name := range []string{"isIP", "isIPv4", "isIPv6"} {
		v, err := inet.Get(name)
		if err != nil {
			return err
		}
		if err := set(name, v); err != nil {
			return err
		}
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"Server", srv.ctor}, {"Socket", s.ctor}, {"Stream", s.ctor},
		{"getDefaultAutoSelectFamily", s.cn.getDefaultFamily},
		{"setDefaultAutoSelectFamily", s.cn.setDefaultFamily},
		{"getDefaultAutoSelectFamilyAttemptTimeout", s.cn.getDefaultAttemptTimeout},
		{"setDefaultAutoSelectFamilyAttemptTimeout", s.cn.setDefaultAttemptTimeout},
	} {
		if err := set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// connectJS is net.connect(...args) and net.createConnection: a new Socket, connected.
func (m *netMod) connectJS(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, m.s
	options, cb, err := s.normalize(c.Arguments)
	if err != nil {
		return js.Value{}, err
	}
	normalized, err := r.NewArray(options, cb)
	if err != nil {
		return js.Value{}, err
	}
	if err := normalized.SetKeyValue(s.cn.normalizedArgs, r.Bool(true)); err != nil {
		return js.Value{}, err
	}
	if err := s.debug("createConnection", normalized); err != nil {
		return js.Value{}, err
	}
	socket, err := r.New(s.ctor, options)
	if err != nil {
		return js.Value{}, err
	}
	if on, err := m.clientChannel.GetProp(m.k.hasSubscribers); err != nil {
		return js.Value{}, err
	} else if on.ToBoolean() {
		msg, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := msg.SetProp(m.k.socket, socket); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(m.clientChannel, m.k.publish, msg); err != nil {
			return js.Value{}, err
		}
	}
	if t, err := options.GetProp(s.cn.k.timeout); err != nil {
		return js.Value{}, err
	} else if t.ToBoolean() {
		if t, err = options.GetProp(s.cn.k.timeout); err != nil {
			return js.Value{}, err
		}
		if _, err := invoke(socket, m.k.setTimeout, t); err != nil {
			return js.Value{}, err
		}
	}
	return invoke(socket, s.cn.k.connect, normalized)
}

// setSimultaneousAcceptsJS is net._setSimultaneousAccepts(handle), deprecated (DEP0121): on Windows
// the handle takes NODE_MANY_ACCEPTS's setting.
func (m *netMod) setSimultaneousAcceptsJS(c js.FunctionCall) (js.Value, error) {
	r, s := m.r, m.s
	if !m.warned {
		if _, err := invokeNamed(s.process, "emitWarning", s.str("net._setSimultaneousAccepts() is deprecated and will be removed."),
			s.str("DeprecationWarning"), s.str("DEP0121")); err != nil {
			return js.Value{}, err
		}
		m.warned = true
	}
	handle := c.Argument(0)
	if !s.cn.isWindows || handle.IsUndefined() {
		return js.Value{}, nil
	}
	if m.simultaneousAccepts.IsUndefined() {
		env, err := s.process.GetProp(m.k.env)
		if err != nil {
			return js.Value{}, err
		}
		v, err := env.GetProp(m.k.manyAccepts)
		if err != nil {
			return js.Value{}, err
		}
		if v.ToBoolean() {
			if v, err = env.GetProp(m.k.manyAccepts); err != nil {
				return js.Value{}, err
			}
			v = r.Bool(!v.StrictEquals(s.str("0")))
		}
		m.simultaneousAccepts = v.Keep()
	}
	cur, err := handle.GetProp(m.k.simAccepts)
	if err != nil {
		return js.Value{}, err
	}
	if !cur.StrictEquals(m.simultaneousAccepts) {
		if _, err := invoke(handle, m.k.setSimAccepts, r.Bool(m.simultaneousAccepts.ToBoolean())); err != nil {
			return js.Value{}, err
		}
		if err := handle.SetProp(m.k.simAccepts, m.simultaneousAccepts); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}
