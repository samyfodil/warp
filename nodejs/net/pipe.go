package net

import (
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// internalBinding('pipe_wrap'): PipeWrap (src/pipe_wrap.cc) over libuv's uv_pipe_t, on a
// Unix-domain stream socket of the host's, a Windows host's named pipe, or a descriptor it opens:
// bind to a name, listen and accept, connect, and the stream itself, as conn.go does for TCP
// (pipe_unix.go, pipe_windows.go).

// PipeWrap::SocketType and uv_poll's readable / writable bits.
const (
	pipeSocket = 0
	pipeServer = 1
	pipeIPC    = 2
	uvReadable = 1
	uvWritable = 2
)

func pipeBinding(r *js.Runtime) (js.Value, error) {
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
	ctor, err := r.NewAPIConstructor("Pipe", func(call js.FunctionCall) (js.Value, error) {
		typ, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		provider := "PIPEWRAP"
		if typ == pipeServer {
			provider = "PIPESERVERWRAP"
		}
		if err := setDefaults(call.This); err != nil {
			return js.Value{}, err
		}
		st, err := streambase.New(r, call.This, eventloop.Provider(provider))
		if err != nil {
			return js.Value{}, err
		}
		t := &conn{Stream: st, net: host.Net, kind: kindPipe}
		st.Ext = t
		if typ == pipeIPC {
			st.SetIPC(host.Net, func(got streambase.Received) (js.Value, error) { return acceptIPC(r, host.Net, got) })
		}
		st.Hooks = streambase.Hooks{
			WantRead:  func() bool { return t.listening },
			Readable:  t.accept,
			WantWrite: func() bool { return t.connecting != nil },
			Writable:  t.finishConnect,
			// uv__pipe_close: on Unix the path the pipe bound goes with it.
			Closed: func() {
				if pipeUnlinks && t.pipeName != "" && t.pipeName[0] != 0 {
					host.FS.Remove(t.pipeName) // libuv ignores the unlink's result too
				}
				if t.closeWith != nil {
					t.closeWith()
					t.closeWith = nil
				}
			},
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
		{"bind", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			name := call.Argument(0).String()
			if err := t.bindPipe(name); err != nil {
				return r.ToValue(streambase.UVCode(err))
			}
			t.pipeName = name
			return r.ToValue(0)
		})},
		{"listen", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			return t.listen(r, call)
		})},
		{"connect", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			return t.dial(r, call.Argument(0), afUnix, &hostos.SockaddrUnix{Name: call.Argument(1).String()}, "PIPECONNECTWRAP")
		})},
		{"open", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			if err := t.openFd(r, int(fd)); err != nil {
				return r.ToValue(streambase.UVCode(err))
			}
			return r.ToValue(0)
		})},
	}
	fns = append(fns, pipeOSMethods(method)...)
	// fchmod is uv_pipe_chmod: the pipe made readable and/or writable by everyone.
	fns = append(fns, namedFunc{"fchmod", method(func(t *conn, call js.FunctionCall) (js.Value, error) {
		mode, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		if t.pipeName == "" || mode&^(uvReadable|uvWritable) != 0 || mode == 0 {
			return r.ToValue(streambase.UVErr("EINVAL"))
		}
		return r.ToValue(errCode(t.chmodPipe(host, mode&uvReadable != 0, mode&uvWritable != 0)))
	})})
	for _, f := range fns {
		if err := goutil.SetFunc(r, proto, f.name, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("Pipe", ctor); err != nil {
		return js.Value{}, err
	}
	r.SetData(ctorKey{kindPipe}, ctor)
	connectCtor, err := r.NewAPIConstructor("PipeConnectWrap", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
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
	if err := o.Set("PipeConnectWrap", connectCtor); err != nil {
		return js.Value{}, err
	}
	consts, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []struct {
		k string
		v int
	}{{"SOCKET", pipeSocket}, {"SERVER", pipeServer}, {"IPC", pipeIPC}, {"UV_READABLE", uvReadable}, {"UV_WRITABLE", uvWritable}} {
		if err := consts.Set(c.k, c.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("constants", consts)
}

// closeFd closes a descriptor no handle took.
func closeFd(r *js.Runtime, fd int) {
	if fdio, ok := r.Host().Proc.(hostos.StreamIO); ok {
		fdio.Close(fd) // nothing owns it to report the close's failure to
	}
}
