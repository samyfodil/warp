package streambase

import (
	"errors"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internalBinding('js_stream') (src/js_stream.cc): JSStream, a StreamBase whose reads and writes are
// JS's, through the object's onreadstart, onreadstop, onwrite and onshutdown, and readBuffer,
// emitEOF, finishWrite and finishShutdown back. node's JSStreamSocket wraps a JS duplex in one, so
// a TLS session can sit on it.

// Layer is what a stream layered on another (a TLS session) needs of the stream under it.
type Layer interface {
	Base
	WriteGo(data []byte, done func(status int) error) error
	ShutdownGo(done func(status int) error)
}

// JSStream is node's JSStream.
type JSStream struct {
	Common
}

func init() {
	builtin.RegisterBinding("js_stream", jsStreamBinding)
}

// call runs the object's callback name with args as JSStream's calls do, under a TryCatchScope: its
// result as an int32, UV_EPROTO when there is no callback or it throws. A throw is reported as
// uncaught once the callback's scope has closed; the error is then what unwinds when nothing
// handled it.
func (j *JSStream) call(name string, args ...js.Value) (int, error) {
	n, err := j.tryCall(name, args)
	var ex *js.Exception
	if err == nil || !errors.As(err, &ex) {
		return n, err
	}
	return uvErr("EPROTO"), j.Loop.TriggerUncaughtException(ex.Value(), false)
}

func (j *JSStream) tryCall(name string, args []js.Value) (int, error) {
	fn, err := j.Object().Get(name)
	if err != nil {
		return 0, err
	}
	if !fn.IsFunction() {
		return uvErr("EPROTO"), nil
	}
	v, err := j.Loop.MakeCallbackCaught(j.Wrap, j.Object(), fn, args...)
	if err != nil {
		return 0, err
	}
	n, err := v.ToInt32()
	return int(n), err
}

func (j *JSStream) FD() int { return -1 }

func (j *JSStream) ReadStart() int {
	n, err := j.call("onreadstart")
	if err != nil {
		j.Loop.HandleError(err)
		return uvErr("EPROTO")
	}
	return n
}

func (j *JSStream) ReadStop() int {
	n, err := j.call("onreadstop")
	if err != nil {
		j.Loop.HandleError(err)
		return uvErr("EPROTO")
	}
	return n
}

// Write hands JS the bytes (onwrite(req, [buffer])), which finishes the write with finishWrite.
func (j *JSStream) Write(req js.Value, data []byte) (int, error) {
	s, err := getState(j.R)
	if err != nil {
		return 0, err
	}
	s.setState(j.R, kBytesWritten, int32(len(data)))
	s.setState(j.R, kLastWriteWasAsync, 1)
	data = append([]byte(nil), data...) // the wrap's init hooks and the stream's JS run before it is read
	w, err := j.Loop.NewAsyncWrap(req, eventloop.Provider("WRITEWRAP"))
	if err != nil {
		return 0, err
	}
	return j.write(&request{obj: req.Keep(), wrap: w}, data)
}

func (j *JSStream) write(req *request, data []byte) (int, error) {
	if err := j.R.SetHostData(req.obj, req); err != nil {
		return 0, err
	}
	buf, err := writeBuffer(j.R, data)
	if err != nil {
		return 0, err
	}
	bufs, err := j.R.NewArray(buf)
	if err != nil {
		return 0, err
	}
	j.BytesWritten += int64(len(data))
	return j.call("onwrite", req.obj, bufs)
}

// Shutdown hands JS the shutdown (onshutdown(req)), which finishes it with finishShutdown.
func (j *JSStream) Shutdown(req js.Value) (int, error) {
	req = req.Keep()
	w, err := j.Loop.NewAsyncWrap(req, eventloop.Provider("SHUTDOWNWRAP"))
	if err != nil {
		return 0, err
	}
	if err := j.R.SetHostData(req, &request{obj: req, wrap: w}); err != nil {
		return 0, err
	}
	return j.call("onshutdown", req)
}

// newRequest is a request object of the stream_wrap binding's class name, for Go's done.
func (j *JSStream) newRequest(class string, done func(int) error) (*request, error) {
	b, err := builtin.Binding(j.R, "stream_wrap")
	if err != nil {
		return nil, err
	}
	ctor, err := b.Get(class)
	if err != nil {
		return nil, err
	}
	obj, err := j.R.New(ctor)
	if err != nil {
		return nil, err
	}
	return &request{obj: obj, done: done}, nil
}

// WriteGo writes data for a stream layered on this one.
func (j *JSStream) WriteGo(data []byte, done func(status int) error) error {
	req, err := j.newRequest("WriteWrap", done)
	if err != nil {
		return err
	}
	status, err := j.write(req, data)
	if err != nil {
		return err
	}
	if status != 0 {
		return done(status)
	}
	return nil
}

// ShutdownGo shuts the stream for a stream layered on this one.
func (j *JSStream) ShutdownGo(done func(status int) error) {
	req, err := j.newRequest("ShutdownWrap", done)
	if err == nil {
		err = j.R.SetHostData(req.obj, req)
	}
	if err != nil {
		j.Loop.HandleError(err)
		return
	}
	status, err := j.call("onshutdown", req.obj)
	if err != nil {
		j.Loop.HandleError(err)
		return
	}
	if status != 0 {
		if err := done(status); err != nil {
			j.Loop.HandleError(err)
		}
	}
}

func writeBuffer(r *js.Runtime, data []byte) (js.Value, error) {
	b, err := builtin.Require(r, "buffer")
	if err != nil {
		return js.Value{}, err
	}
	from, err := b.Get("Buffer")
	if err != nil {
		return js.Value{}, err
	}
	ab, err := r.NewArrayBuffer(data)
	if err != nil {
		return js.Value{}, err
	}
	f, err := from.Get("from")
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(f, from, ab)
}

func jsStreamBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	asyncProto, err := AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("JSStream", func(call js.FunctionCall) (js.Value, error) {
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "JSStream needs an event loop"))
		}
		j := &JSStream{Common: Common{Loop: loop, R: r}}
		w, err := loop.NewAsyncWrap(call.This, eventloop.Provider("JSSTREAM"))
		if err != nil {
			return js.Value{}, err
		}
		j.Wrap = w
		w.MakeWeak()
		return js.Value{}, r.SetHostData(call.This, j)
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
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	self := func(this js.Value) (*JSStream, error) {
		if d, ok := r.HostData(this); ok {
			if j, ok := d.(*JSStream); ok {
				return j, nil
			}
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	finish := func(call js.FunctionCall) (js.Value, error) {
		j, err := self(call.This)
		if err != nil {
			return js.Value{}, err
		}
		d, ok := r.HostData(call.Argument(0))
		req, _ := d.(*request)
		if !ok || req == nil {
			return js.Value{}, nerrors.Throw(r.NewError("TypeError", "not a stream request"))
		}
		status, err := call.Argument(1).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		if err := j.complete(req, int(status)); err != nil {
			return js.Value{}, err
		}
		if req.wrap != nil {
			return js.Value{}, j.Loop.EmitDestroy(req.wrap.ID)
		}
		return js.Value{}, nil
	}
	if err := methods(r, proto, []method{
		{"finishWrite", finish},
		{"finishShutdown", finish},
		{"readBuffer", func(call js.FunctionCall) (js.Value, error) {
			j, err := self(call.This)
			if err != nil {
				return js.Value{}, err
			}
			b, ok := r.Bytes(call.Argument(0))
			if !ok {
				return js.Value{}, nerrors.Throw(r.NewError("TypeError", "readBuffer: not a buffer"))
			}
			data := append([]byte(nil), b...)
			if len(data) == 0 {
				return js.Value{}, nil
			}
			j.BytesRead += int64(len(data))
			return js.Value{}, j.EmitRead(len(data), data)
		}},
		{"emitEOF", func(call js.FunctionCall) (js.Value, error) {
			j, err := self(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, j.EmitRead(uvErr("EOF"), nil)
		}},
	}); err != nil {
		return js.Value{}, err
	}
	if err := AddStreamBaseMethods(r, proto); err != nil {
		return js.Value{}, err
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("JSStream", ctor)
}
