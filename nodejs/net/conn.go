package net

import (
	"errors"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// internalBinding('tcp_wrap'): TCPWrap (src/tcp_wrap.cc, src/connection_wrap.cc) over libuv's
// uv_tcp_t, on a socket of the host's: the socket is made when the handle binds or connects, a
// bind's EADDRINUSE waits for listen, a listening handle accepts until the socket runs dry and
// gives each connection to onconnection as a new TCP handle, and a connect finishes when the
// socket turns writable.

// TCPWrap::SocketType and the uv_tcp flags.
const (
	tcpSocket     = 0
	tcpServer     = 1
	tcpIPv6Only   = 1
	tcpReusePort  = 2
	defaultFamily = afInet
)

type conn struct {
	*streambase.Stream
	net        hostos.Net
	kind       connKind
	listening  bool
	connecting *connectReq
	connection bool  // libuv's UV_HANDLE_CONNECTION: accepted, connected, or opened or received connected
	delayed    error // the error a bind kept for the next listen or name (libuv's delayed_error)
	noDelay    bool
	pipeName   string // the path a pipe bound
	// On Windows: a server accepting one connection at a time (UV_HANDLE_TCP_SINGLE_ACCEPT), and the
	// instances a pipe server keeps waiting (uv_pipe_pending_instances; 0: libuv's default).
	singleAccept     bool
	pendingInstances int
	// closeWith is what closing an opened pipe closes too: on Windows the descriptor above 2 it took
	// over, as libuv's pipe closes the C runtime descriptor uv_pipe_open was given.
	closeWith func()
}

type connectReq struct {
	obj       js.Value
	wrap      *eventloop.AsyncWrap
	err       int    // a connect error to deliver from the poll phase (ECONNREFUSED)
	connected bool   // connected when made (a Windows pipe), delivered from the poll phase too
	untrack   func() // out of the loop's pending requests
}

func connOf(r *js.Runtime, v js.Value) (*conn, error) {
	st, ok := streambase.Of(r, v)
	if !ok {
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	t, ok := st.Ext.(*conn)
	if !ok {
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	return t, nil
}

// A methodMaker makes a handle's method of f, which gets the handle's conn.
type methodMaker func(f func(t *conn, call js.FunctionCall) (js.Value, error)) js.Func

// connMethod makes TCP and Pipe methods: one called on anything but its handle returns EBADF, as
// ASSIGN_OR_RETURN_UNWRAP does.
func connMethod(r *js.Runtime) methodMaker {
	return func(f func(t *conn, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			t, err := connOf(r, call.This)
			if err != nil {
				return r.ToValue(streambase.UVErr("EBADF"))
			}
			return f(t, call)
		}
	}
}

// connKind tells a TCP handle from a pipe's; each has its constructor per Runtime (ctorKey), for
// the handles a listening one accepts.
type connKind int

const (
	kindTCP connKind = iota
	kindPipe
)

type ctorKey struct{ kind connKind }

func tcpBinding(r *js.Runtime) (js.Value, error) {
	host := r.Host()
	if host.Net == nil {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "the host has no network"))
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	streamProto, err := streambase.StreamPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	var ctor js.Value
	ctor, err = r.NewScopedAPIConstructor("TCP", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, nerrors.Throw(r.NewError("TypeError", "Class constructor TCP cannot be invoked without 'new'"))
		}
		typ, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		provider := "TCPWRAP"
		if typ == tcpServer {
			provider = "TCPSERVERWRAP"
		}
		if err := setDefaults(call.This); err != nil {
			return js.Value{}, err
		}
		st, err := streambase.New(r, call.This, eventloop.Provider(provider))
		if err != nil {
			return js.Value{}, err
		}
		t := &conn{Stream: st, net: host.Net, kind: kindTCP}
		st.Ext = t
		st.Hooks = streambase.Hooks{
			WantRead:  func() bool { return t.listening },
			Readable:  t.accept,
			WantWrite: func() bool { return t.connecting != nil },
			Writable:  t.finishConnect,
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(streamProto); err != nil {
		return js.Value{}, err
	}
	method := connMethod(r)
	fns := []namedFunc{
		{"open", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if err := setNonblock(r, int(fd)); err != nil {
				return r.ToValue(streambase.UVCode(err))
			}
			t.Open(int(fd))
			t.opened()
			return r.ToValue(0)
		})},
		{"bind", method(func(t *conn, call js.FunctionCall) (js.Value, error) { return t.bind(r, call, afInet) })},
		{"listen", method(func(t *conn, call js.FunctionCall) (js.Value, error) { return t.listen(r, call) })},
		{"connect", method(func(t *conn, call js.FunctionCall) (js.Value, error) { return t.connect(r, call, afInet) })},
		{"bind6", method(func(t *conn, call js.FunctionCall) (js.Value, error) { return t.bind(r, call, afInet6) })},
		{"connect6", method(func(t *conn, call js.FunctionCall) (js.Value, error) { return t.connect(r, call, afInet6) })},
		{"getsockname", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			return t.sockName(r, call.Argument(0), t.net.Getsockname)
		})},
		{"getpeername", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			return t.sockName(r, call.Argument(0), t.net.Getpeername)
		})},
		{"setNoDelay", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			t.noDelay = call.Argument(0).ToBoolean()
			if t.Fd() < 0 {
				return r.ToValue(0)
			}
			return r.ToValue(errCode(setNoDelay(t.net, t.Fd(), t.noDelay)))
		})},
		{"setKeepAlive", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			on, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			delay, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if t.Fd() < 0 {
				return r.ToValue(0)
			}
			return r.ToValue(errCode(setKeepAlive(t.net, t.Fd(), on != 0, int(delay))))
		})},
		{"reset", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			if t.Closing() {
				return r.ToValue(0)
			}
			if t.Fd() >= 0 {
				if err := setLingerZero(t.net, t.Fd()); err != nil {
					return r.ToValue(streambase.UVCode(err))
				}
			}
			return js.Value{}, t.Close(call.Argument(0))
		})},
	}
	for _, f := range append(fns, tcpOSMethods(r, method)...) { // scoped: a connect keeps its request with Keep
		if err := goutil.SetScopedFunc(r, proto, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("TCP", ctor); err != nil {
		return js.Value{}, err
	}
	r.SetData(ctorKey{kindTCP}, ctor)
	connectCtor, err := r.NewAPIConstructor("TCPConnectWrap", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return js.Value{}, err
	}
	cp, err := connectCtor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := cp.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("TCPConnectWrap", connectCtor); err != nil {
		return js.Value{}, err
	}
	consts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		k string
		v int
	}{{"SOCKET", tcpSocket}, {"SERVER", tcpServer}, {"UV_TCP_IPV6ONLY", tcpIPv6Only}, {"UV_TCP_REUSEPORT", tcpReusePort}} {
		if err := consts.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("constants", consts)
}

// setDefaults gives a new handle the properties node's TCP template does.
func setDefaults(obj js.Value) error {
	if err := obj.Set("reading", false); err != nil {
		return err
	}
	if err := obj.Set("onconnection", nil); err != nil {
		return err
	}
	return obj.Set("writeQueueSize", 0)
}

func errCode(err error) int {
	if err == nil {
		return 0
	}
	return streambase.UVCode(err)
}

// socket makes the handle's socket of family when it has none (libuv's maybe_new_socket).
func (t *conn) socket(family int) error {
	if t.Fd() >= 0 {
		return nil
	}
	fd, err := t.net.Socket(family, sockStream, 0)
	if err != nil {
		return err
	}
	t.Open(fd)
	if t.noDelay && t.kind == kindTCP {
		return setNoDelay(t.net, fd, true)
	}
	return nil
}

func (t *conn) bind(r *js.Runtime, call js.FunctionCall, family int) (js.Value, error) {
	port, err := call.Argument(1).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	var flags int64
	if len(call.Arguments) >= 3 && call.Argument(2).IsNumber() {
		if flags, err = call.Argument(2).ToInteger(); err != nil {
			return js.Value{}, err
		}
	}
	sa, perr := parseAddr(r, family, call.Argument(0).String(), int(port))
	if perr != nil {
		return r.ToValue(streambase.UVErr("EINVAL"))
	}
	if err := t.socket(family); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if err := setReuseAddr(t.net, t.Fd()); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if family == afInet6 {
		if err := setV6Only(t.net, t.Fd(), flags&tcpIPv6Only != 0); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if flags&tcpReusePort != 0 {
		if err := setReusePort(t.net, t.Fd()); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if err := t.net.Bind(t.Fd(), sa); err != nil {
		if streambase.UVCode(err) == streambase.UVErr("EADDRINUSE") {
			t.delayed = err
			return r.ToValue(0)
		}
		return r.ToValue(streambase.UVCode(err))
	}
	return r.ToValue(0)
}

func (t *conn) listen(r *js.Runtime, call js.FunctionCall) (js.Value, error) {
	backlog, err := call.Argument(0).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	if t.delayed != nil {
		return r.ToValue(streambase.UVCode(t.delayed))
	}
	if t.kind == kindPipe {
		if err := t.listenPipe(int(backlog)); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	} else {
		if err := t.socket(defaultFamily); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
		if err := t.net.Listen(t.Fd(), int(backlog)); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	t.listening = true
	t.Activate()
	if err := t.Arm(); err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	return r.ToValue(0)
}

// accept is uv__server_io and ConnectionWrap::OnConnection: every pending connection becomes a new
// TCP handle given to onconnection(0, handle); an error goes to onconnection(status).
func (t *conn) accept() error {
	r := t.R
	for t.listening && !t.Closing() {
		fd, err := t.acceptFd()
		if err != nil {
			if hostos.WouldBlock(err) || errors.Is(err, syscall.EINTR) ||
				streambase.UVCode(err) == streambase.UVErr("ECONNABORTED") {
				return nil
			}
			return t.onConnection(streambase.UVCode(err), js.Value{})
		}
		sv, err := r.ToValue(tcpSocket)
		if err != nil {
			return err
		}
		ctor, _ := r.Data(ctorKey{t.kind}).(js.Value)
		client, err := r.New(ctor, sv)
		if err != nil {
			t.fdClose(fd)
			return err
		}
		ct, err := connOf(r, client)
		if err != nil {
			t.fdClose(fd)
			return err
		}
		ct.Open(fd)
		ct.connection = true
		if err := t.onConnection(0, client); err != nil {
			return err
		}
	}
	return nil
}

func (t *conn) fdClose(fd int) {
	if fdio, ok := t.R.Host().Proc.(hostos.StreamIO); ok {
		fdio.Close(fd) // the handle that would have owned it failed to be made; nothing to report it to
	}
}

// onConnection calls the handle's onconnection; net's own (internal/net/server) is called in Go.
func (t *conn) onConnection(status int, client js.Value) error {
	srv, _ := t.R.Data(serverKey{}).(*serverMod)
	var cb js.Value
	var err error
	if srv != nil {
		cb, err = t.Object().GetProp(srv.k.onconnection)
	} else {
		cb, err = t.Object().Get("onconnection")
	}
	if err != nil {
		return err
	}
	if !cb.IsFunction() {
		return nil
	}
	sv := t.R.Number(float64(status))
	if srv != nil && cb.StrictEquals(srv.onconnection.V) {
		_, err = t.Loop.MakeCallbackDirect(t.Wrap, t.Object(), cb, srv.onconnection.Fn, sv, client)
		return err
	}
	_, err = t.Loop.MakeCallback(t.Wrap, t.Object(), cb, sv, client)
	return err
}

func (t *conn) connect(r *js.Runtime, call js.FunctionCall, family int) (js.Value, error) {
	port, err := call.Argument(2).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	sa, perr := parseAddr(r, family, call.Argument(1).String(), int(port))
	if perr != nil {
		return r.ToValue(streambase.UVErr("EINVAL"))
	}
	return t.dial(r, call.Argument(0), family, sa, "TCPCONNECTWRAP")
}

// dial starts a connect of the handle's socket (made of family) to sa, for request object req.
func (t *conn) dial(r *js.Runtime, req js.Value, family int, sa hostos.Sockaddr, provider string) (js.Value, error) {
	if t.connecting != nil {
		return r.ToValue(streambase.UVErr("EALREADY"))
	}
	var opened bool
	var openErr error
	if ua, ok := sa.(*hostos.SockaddrUnix); ok && t.kind == kindPipe {
		opened, openErr = t.connectPipe(ua.Name)
	}
	if !opened {
		if err := t.socket(family); err != nil {
			return r.ToValue(streambase.UVCode(err))
		}
	}
	var cr *connectReq
	if err := t.Loop.WithDefaultTrigger(t.Wrap.ID, func() error {
		w, err := t.Loop.NewAsyncWrap(req, eventloop.Provider(provider))
		if err == nil {
			cr = &connectReq{obj: req.Keep(), wrap: w, untrack: t.Loop.TrackRequestWrap(w)}
		}
		return err
	}); err != nil {
		return js.Value{}, err
	}
	t.connecting = cr
	if opened {
		if openErr != nil {
			cr.err = streambase.UVCode(openErr)
		} else {
			cr.connected = true
		}
		t.Activate()
		t.Handle.Post(func(*js.Runtime) error { return t.finishConnect() })
		return r.ToValue(0)
	}
	if t.kind == kindTCP {
		fastLoopbackFail(t.net, t.Fd(), sa)
	}
	if armBeforeConnect {
		if err := t.Arm(); err != nil {
			t.connecting = nil
			cr.untrack()
			return r.ToValue(streambase.UVCode(err))
		}
	}
	if err := t.net.Connect(t.Fd(), sa); err != nil && !hostos.InProgress(err) {
		t.connecting = nil
		if armBeforeConnect {
			// Drops the connect watch armed above; the connect error is what the caller gets.
			t.Arm()
		}
		// libuv delivers a refused TCP connect, and every pipe connect error, from the poll phase.
		if t.kind == kindTCP && streambase.UVCode(err) != streambase.UVErr("ECONNREFUSED") {
			cr.untrack()
			return r.ToValue(streambase.UVCode(err))
		}
		cr.err = streambase.UVCode(err)
		t.connecting = cr
	}
	t.Activate()
	if cr.err != 0 {
		t.Handle.Post(func(*js.Runtime) error { return t.finishConnect() })
		return r.ToValue(0)
	}
	if !armBeforeConnect {
		if err := t.Arm(); err != nil {
			t.connecting = nil
			cr.untrack()
			return r.ToValue(streambase.UVCode(err))
		}
	}
	return r.ToValue(0)
}

// finishConnect is uv__stream_connect and ConnectionWrap::AfterConnect: the socket's SO_ERROR is
// the status, and req.oncomplete(status, handle, req, readable, writable) runs.
func (t *conn) finishConnect() error {
	cr := t.connecting
	if cr == nil {
		return nil
	}
	t.connecting = nil
	status := cr.err
	if status == 0 && !cr.connected {
		if err := socketError(t.net, t.Fd()); err != nil {
			if errors.Is(err, syscall.EINPROGRESS) {
				t.connecting = cr
				return t.Arm()
			}
			status = streambase.UVCode(err)
		}
	}
	t.connection = status == 0
	defer cr.untrack()
	t.Settle()
	if err := t.Arm(); err != nil {
		return err
	}
	cb, err := cr.obj.Get("oncomplete")
	if err != nil {
		return err
	}
	if cb.IsFunction() {
		sv, ok := t.R.Number(float64(status)), t.R.Bool(status == 0)
		if fn := connectFn(t.R, cb); fn != nil {
			_, err = t.Loop.MakeCallbackDirect(cr.wrap, cr.obj, cb, fn, sv, t.Object(), cr.obj, ok, ok)
		} else {
			_, err = t.Loop.MakeCallback(cr.wrap, cr.obj, cb, sv, t.Object(), cr.obj, ok, ok)
		}
		if err != nil {
			return err
		}
	}
	return t.Loop.EmitDestroy(cr.wrap.ID)
}

// sockName is uv_tcp_getsockname or uv_tcp_getpeername, which report a bind's delayed error first:
// node's checkBindError takes it for the bind's (a Windows socket whose bind failed has no name).
func (t *conn) sockName(r *js.Runtime, out js.Value, get func(int) (hostos.Sockaddr, error)) (js.Value, error) {
	if t.delayed != nil {
		return r.ToValue(streambase.UVCode(t.delayed))
	}
	if t.Fd() < 0 {
		return r.ToValue(streambase.UVErr("EBADF"))
	}
	sa, err := get(t.Fd())
	if err != nil {
		return r.ToValue(streambase.UVCode(err))
	}
	if err := addressToJS(r, t.net, sa, out); err != nil {
		return js.Value{}, err
	}
	return r.ToValue(0)
}
