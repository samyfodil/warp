package net

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// node 23.11.1's lib/dgram.js and lib/internal/dgram.js in Go, over the udp_wrap binding (udp.go).
// Each function runs in the frame node's has (goutil.Run), moved to each of its operations that can
// throw or run JavaScript, at the operation's line and column in node's file, so what they throw
// shows node's stack. They read and call what node's code does, in its order: the options, the
// handle's methods and the state object are read and called as node reads and calls them.

const (
	dgramScript         = "node:dgram"
	internalDgramScript = "node:internal/dgram"
)

func init() {
	builtin.RegisterInternal("internal/dgram", loadInternalDgram)
	builtin.RegisterInternal("dgram", loadDgram)
}

// node's bind and connect states and bufferSize's which.
const (
	bindUnbound = iota
	bindBinding
	bindBound
)

const (
	connectDisconnected = iota
	connectConnecting
	connectConnected
)

type dgramKey struct{}

// dgramMod is what dgram and internal/dgram share in a Runtime.
type dgramMod struct {
	r     *js.Runtime
	loop  *eventloop.EventLoop
	l     *goutil.Lib
	f, fi *goutil.Frames // node:dgram's, node:internal/dgram's

	// internal/dgram's
	kState, udp, uvEINVAL                     js.Value
	lookup4, lookup6, newHandle, createHandle js.Value
	dns                                       js.Value

	// dgram's
	socket, proto, createSocket                     js.Value
	sendWrap, errnoException, exceptionWithHostPort js.Value
	isIP, buffer                                    js.Value
	eventEmitter, addAbortListener                  js.Value
	asyncID, owner                                  js.Value
	guessHandleType, promisify, process, udpChannel js.Value
	cluster, blockList                              js.Value
	reuseAddr, ipv6Only, reusePort                  float64
	bind, isArray, arrayCtor, dispose               js.Value
	methods                                         map[string]js.Value
	onMessage, onError, afterSend, socketCloseNT    js.Value
	onListenSuccess, onListenError, clearQueue      js.Value
	connectFn, doConnect, doSend                    js.Value
	onAbortedT, removeListenersT, onListeningT      *js.FunctionTemplate
	bindLookupT, fdErrT, bindErrT, getServerT       *js.FunctionTemplate
	connectDNST, connectFailT, connectedT, sendDNST *js.FunctionTemplate
	sendFailT                                       *js.FunctionTemplate
}

func dgramOf(r *js.Runtime) (*dgramMod, error) {
	if d, ok := r.Data(dgramKey{}).(*dgramMod); ok {
		return d, nil
	}
	d := &dgramMod{r: r, loop: eventloop.Get(r), l: goutil.NewLib(r), f: goutil.NewFrames(r, dgramScript), fi: goutil.NewFrames(r, internalDgramScript)}
	d.l.Body = func(fn js.Value) js.Func {
		if b, ok := events.Method(r, fn); ok {
			return b
		}
		return nil
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&d.bind, "FunctionPrototypeBind"}, {&d.isArray, "ArrayIsArray"},
		{&d.arrayCtor, "Array"}, {&d.dispose, "SymbolDispose"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return nil, err
		}
	}
	r.SetData(dgramKey{}, d)
	return d, nil
}

func keepValue(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// take sets each dst to the export name of the module mod.
func (d *dgramMod) take(imports ...dgramImport) error { return takeImports(d.r, d.l, imports...) }

// takeImports sets each import's dst to its module's export, read along its path.
func takeImports(r *js.Runtime, l *goutil.Lib, imports ...dgramImport) error {
	for _, q := range imports {
		mod, err := builtin.Require(r, q.mod)
		if err != nil {
			return err
		}
		for _, k := range q.path {
			if mod, err = l.Get(mod, k); err != nil {
				return err
			}
		}
		*q.dst = mod.Keep()
	}
	return nil
}

type dgramImport struct {
	mod  string
	path []string
	dst  *js.Value
}

func imp(mod string, dst *js.Value, path ...string) dgramImport {
	return dgramImport{mod: mod, path: path, dst: dst}
}

func loadInternalDgram(r *js.Runtime, module js.Value) error {
	d, err := dgramOf(r)
	if err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/errors"); err != nil {
		return err
	}
	udp, err := builtin.Binding(r, "udp_wrap")
	if err != nil {
		return err
	}
	if d.udp, err = d.l.Get(udp, "UDP"); err != nil {
		return err
	}
	d.udp = d.udp.Keep()
	if err := d.take(imp("internal/util", &d.guessHandleType, "guessHandleType")); err != nil {
		return err
	}
	uv, err := builtin.Binding(r, "uv")
	if err != nil {
		return err
	}
	einval, err := d.l.Get(uv, "UV_EINVAL")
	if err := keepValue(&d.uvEINVAL, einval, err); err != nil {
		return err
	}
	kState, err := r.NewSymbol("state symbol")
	if err := keepValue(&d.kState, kState, err); err != nil {
		return err
	}
	for _, fn := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{
		{&d.lookup4, "lookup4", 3, d.lookup4Fn}, {&d.lookup6, "lookup6", 3, d.lookup6Fn},
		{&d.newHandle, "newHandle", 2, d.newHandleFn}, {&d.createHandle, "_createSocketHandle", 5, d.createHandleFn},
	} {
		v, err := d.l.Function(fn.name, fn.length, fn.body)
		if err := keepValue(fn.dst, v, err); err != nil {
			return err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"kStateSymbol", d.kState}, {"_createSocketHandle", d.createHandle}, {"newHandle", d.newHandle}} {
		if err := d.l.Define(exports, e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// run runs body as the function name of the file whose frames f are, called on this, at line:col;
// callee is the function, the zero Value for one no script sees.
func (d *dgramMod) run(f *goutil.Frames, name string, line, col int, this, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return d.l.In(f, name, line, col, this, callee, body)
}

// fn runs body as the function name of dgram.js, which a plain call made, at line:col.
func (d *dgramMod) fn(name string, line, col int, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return d.run(d.f, name, line, col, js.Value{}, js.Value{}, body)
}

// throw is `throw new codes[code](...args)` at line:col.
func (d *dgramMod) throw(x *goutil.Run, line, col int, code string, args ...any) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.ThrowNew(d.r, "", code, args...) })
}

// newCode is `new codes[code](...args)` at line:col.
func (d *dgramMod) newCode(x *goutil.Run, line, col int, code string, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return nerrors.New(d.r, "", code, args...) })
}

// throwNew is `throw new ctor(...args)` at line:col.
func (d *dgramMod) throwNew(x *goutil.Run, line, col int, ctor js.Value, args ...js.Value) {
	e := x.Construct(line, col, ctor, args...)
	if x.Err == nil {
		x.Err = nerrors.Throw(e, nil)
	}
}

// validate is internal/validators' v(...args) at line:col.
func (d *dgramMod) validate(x *goutil.Run, line, col int, v util.Validator, args ...js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return util.Validate(d.r, v, args...) })
}

// isArrayAt is ArrayIsArray(v): a proxy's answer comes from the primordial.
func (d *dgramMod) isArrayAt(x *goutil.Run, line, col int, v js.Value) bool {
	if x.Err != nil {
		return false
	}
	if is, ok := d.r.IsArray(v.Raw()); ok {
		return is
	}
	return x.Prim(line, col, d.isArray, v).ToBoolean()
}

// lookup4 is lookup4(lookup, address, callback), which newHandle binds to a udp4 handle.
func (d *dgramMod) lookup4Fn(c js.FunctionCall) (js.Value, error) {
	return d.lookupIn(c, "lookup4", 23, "127.0.0.1", 4)
}

// lookup6 is lookup6(lookup, address, callback), which newHandle binds to a udp6 handle.
func (d *dgramMod) lookup6Fn(c js.FunctionCall) (js.Value, error) {
	return d.lookupIn(c, "lookup6", 28, "::1", 6)
}

func (d *dgramMod) lookupIn(c js.FunctionCall, name string, line int, any string, family float64) (js.Value, error) {
	return d.run(d.fi, name, line, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		address := c.Argument(1)
		if !address.ToBoolean() {
			address = x.Str(any)
		}
		return x.Call(line, 10, c.Argument(0), js.Value{}, "lookup", address, x.Number(family), c.Argument(2))
	})
}

// newHandleFn is newHandle(type, lookup): a UDP handle of type, its lookup bound to lookup or dns's.
func (d *dgramMod) newHandleFn(c js.FunctionCall) (js.Value, error) {
	typ, lookup := c.Argument(0), c.Argument(1)
	return d.run(d.fi, "newHandle", 32, 14, c.This, d.newHandle, func(x *goutil.Run) js.Value {
		if lookup.IsUndefined() {
			if d.dns.IsUndefined() {
				dns := x.Do(34, 13, func() (js.Value, error) { return builtin.Require(d.r, "dns") })
				if x.Err != nil {
					return js.Value{}
				}
				d.dns = dns.Keep()
			}
			lookup = x.Get(37, 18, d.dns, "lookup")
		} else {
			d.validate(x, 39, 5, util.ValidateFunction, lookup, x.Str("lookup"))
		}
		switch {
		case goutil.Is(typ, "udp4"):
			handle := x.Construct(43, 20, d.udp)
			x.Set(45, 19, handle, "lookup", x.Prim(45, 21, d.bind, d.lookup4, handle, lookup))
			return handle
		case goutil.Is(typ, "udp6"):
			handle := x.Construct(50, 20, d.udp)
			x.Set(52, 19, handle, "lookup", x.Prim(52, 21, d.bind, d.lookup6, handle, lookup))
			x.Set(53, 17, handle, "bind", x.Get(53, 26, handle, "bind6"))
			x.Set(54, 20, handle, "connect", x.Get(54, 29, handle, "connect6"))
			x.Set(55, 17, handle, "send", x.Get(55, 26, handle, "send6"))
			return handle
		}
		d.throw(x, 59, 9, "ERR_SOCKET_BAD_TYPE")
		return js.Value{}
	})
}

// createHandleFn is _createSocketHandle(address, port, addressType, fd, flags): a handle opened on
// fd or bound to address and port, or the error number of either.
func (d *dgramMod) createHandleFn(c js.FunctionCall) (js.Value, error) {
	address, port, addressType, fd, flags := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return d.run(d.fi, "_createSocketHandle", 64, 18, c.This, d.createHandle, func(x *goutil.Run) js.Value {
		handle := x.Do(64, 18, func() (js.Value, error) {
			return d.newHandleFn(js.FunctionCall{Arguments: []js.Value{addressType}})
		})
		var err js.Value
		if d.validate(x, 67, 7, util.IsInt32, fd).ToBoolean() && x.Gt(67, 25, fd, x.Number(0)) {
			if !goutil.Is(x.Prim(68, 18, d.guessHandleType, fd), "UDP") {
				err = d.uvEINVAL
			} else {
				err = x.Invoke(72, 20, handle, "open", "handle.open", fd)
			}
		} else if port.ToBoolean() || address.ToBoolean() {
			p := port
			if !p.ToBoolean() {
				p = x.Number(0)
			}
			err = x.Invoke(75, 18, handle, "bind", "handle.bind", address, p, flags)
		}
		if err.ToBoolean() {
			x.Invoke(79, 12, handle, "close", "handle.close")
			return err
		}
		return handle
	})
}

// lazy is `v ??= load()` of the function name at line:col, made at line:col of its caller.
func (d *dgramMod) lazy(x *goutil.Run, line, col int, name string, fline, fcol int, v *js.Value, load func(x *goutil.Run) js.Value) js.Value {
	if x.Err != nil || !v.IsUndefined() {
		return *v
	}
	out := x.Do(line, col, func() (js.Value, error) {
		return d.fn(name, fline, fcol, load)
	})
	if x.Err == nil {
		*v = out.Keep()
	}
	return out
}

// lazyCluster is lazyLoadCluster(): require('cluster').
func (d *dgramMod) lazyCluster(x *goutil.Run, line, col int) js.Value {
	return d.lazy(x, line, col, "lazyLoadCluster", 102, 23, &d.cluster, func(x *goutil.Run) js.Value {
		return x.Do(102, 23, func() (js.Value, error) { return builtin.Require(d.r, "cluster") })
	})
}

// lazyBlockList is lazyLoadBlockList(): internal/blocklist's BlockList.
func (d *dgramMod) lazyBlockList(x *goutil.Run, line, col int) js.Value {
	return d.lazy(x, line, col, "lazyLoadBlockList", 106, 25, &d.blockList, func(x *goutil.Run) js.Value {
		m := x.Do(106, 25, func() (js.Value, error) { return builtin.Require(d.r, "internal/blocklist") })
		return x.Get(106, 55, m, "BlockList")
	})
}

func loadDgram(r *js.Runtime, module js.Value) error {
	d, err := dgramOf(r)
	if err != nil {
		return err
	}
	if err := d.take(
		imp("internal/errors", &d.errnoException, "ErrnoException"),
		imp("internal/errors", &d.exceptionWithHostPort, "ExceptionWithHostPort"),
	); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/dgram"); err != nil {
		return err
	}
	if err := d.take(
		imp("internal/net", &d.isIP, "isIP"),
		imp("buffer", &d.buffer, "Buffer"),
		imp("internal/util", &d.promisify, "promisify"),
		imp("events", &d.eventEmitter),
		imp("internal/events/abort_listener", &d.addAbortListener, "addAbortListener"),
		imp("internal/async_hooks", &d.asyncID, "symbols", "async_id_symbol"),
		imp("internal/async_hooks", &d.owner, "symbols", "owner_symbol"),
	); err != nil {
		return err
	}
	constants, err := builtin.Binding(r, "constants")
	if err != nil {
		return err
	}
	udp, err := builtin.Binding(r, "udp_wrap")
	if err != nil {
		return err
	}
	for _, c := range []struct {
		dst  *float64
		o    js.Value
		path []string
	}{
		{&d.reuseAddr, constants, []string{"os", "UV_UDP_REUSEADDR"}},
		{&d.ipv6Only, udp, []string{"constants", "UV_UDP_IPV6ONLY"}},
		{&d.reusePort, udp, []string{"constants", "UV_UDP_REUSEPORT"}},
	} {
		v := c.o
		for _, k := range c.path {
			if v, err = d.l.Get(v, k); err != nil {
				return err
			}
		}
		if *c.dst, err = v.ToNumber(); err != nil {
			return err
		}
	}
	sendWrap, err := d.l.Get(udp, "SendWrap")
	if err := keepValue(&d.sendWrap, sendWrap, err); err != nil {
		return err
	}
	dc, err := builtin.Require(r, "diagnostics_channel")
	if err != nil {
		return err
	}
	channel, err := d.l.Invoke(dc, "channel", "dc.channel", d.l.Key("udp.socket"))
	if err := keepValue(&d.udpChannel, channel, err); err != nil {
		return err
	}
	process, err := require.Require(r, "process")
	if err := keepValue(&d.process, process, err); err != nil {
		return err
	}
	if err := d.makeSocket(); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	deprecated, err := util.Deprecate(r, d.createHandle, d.l.Key("dgram._createSocketHandle() is deprecated"), d.l.Key("DEP0112"))
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"_createSocketHandle", deprecated}, {"createSocket", d.createSocket}, {"Socket", d.socket}} {
		if err := d.l.Define(exports, e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}
