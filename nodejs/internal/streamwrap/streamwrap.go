// Package streamwrap has the stream handles: the Go side of node's stream_wrap (LibuvStreamWrap),
// over an io.Reader or an io.Writer, for the streams that are pipes to the outside (process.stdin,
// a child's stdio). The JS side is nodejs/internal/builtin's lib/internal/stream_handle.js,
// PipeStream.
//
// A read handle reads on its own goroutine while JS wants data (readStart .. readStop) and delivers
// each chunk with handle.onread(null, buffer), and the end with onread(null, null) or
// onread(errorCode). While reading, the handle keeps the loop alive, unless JS unref()'d it, as a
// libuv stream being read does.
//
// A write handle writes on its own goroutine, in order; writeBuffer(chunk, cb) calls cb(errorCode
// or null) once the chunk is written, and a pending write keeps the loop alive. shutdown(cb) closes
// the writer once the writes before it are done.
package streamwrap

import (
	"errors"
	"io"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// errCode is the libuv code for a read or write error.
func errCode(err error) string {
	code, _, _ := builtin.UVError(err)
	return code
}

type readHandle struct {
	loop   *eventloop.Handle
	rd     io.Reader
	closer io.Closer // nil for a reader the handle does not own (os.Stdin)
	obj    js.Global // strong until close, as a handle wrap keeps its object

	mu      sync.Mutex
	cond    *sync.Cond
	want    bool // JS called readStart and not readStop since
	started bool // the reader goroutine is running
	closed  bool
	done    bool // the reader hit EOF or an error

	userRef bool // not unref()'d by JS
}

func (h *readHandle) sync() {
	if h.want && h.userRef && !h.done && !h.closed {
		h.loop.Ref()
	} else {
		h.loop.Unref()
	}
}

func (h *readHandle) run() {
	buf := make([]byte, 64*1024)
	for {
		h.mu.Lock()
		for !h.want && !h.closed {
			h.cond.Wait()
		}
		closed := h.closed
		h.mu.Unlock()
		if closed {
			return
		}
		n, rerr := h.rd.Read(buf)
		var chunk []byte
		if n > 0 {
			chunk = append([]byte(nil), buf[:n]...)
		}
		h.loop.Post(func(r *js.Runtime) error {
			h.mu.Lock()
			closed := h.closed
			h.mu.Unlock()
			if closed {
				return nil
			}
			obj, ok := h.obj.Value()
			if !ok {
				return nil
			}
			onread, err := obj.Get("onread")
			if err != nil {
				return err
			}
			if !onread.IsFunction() {
				return nil
			}
			null, err := r.ToValue(nil)
			if err != nil {
				return err
			}
			loop := eventloop.Get(r)
			if chunk != nil {
				data, err := buffer.WrapBytes(r, chunk)
				if err != nil {
					return err
				}
				err = loop.CallbackScope(func() error { // CallJSOnreadMethod's MakeCallback
					_, err := r.Call(onread, obj, null, data)
					return err
				})
				if err != nil {
					return err
				}
			}
			if rerr != nil {
				h.done = true
				h.sync()
				arg := null
				if !errors.Is(rerr, io.EOF) {
					if arg, err = r.ToValue(errCode(rerr)); err != nil {
						return err
					}
				}
				return loop.CallbackScope(func() error {
					_, err := r.Call(onread, obj, arg, null)
					return err
				})
			}
			return nil
		})
		if rerr != nil {
			return
		}
	}
}

// NewReadHandle returns the JS read handle over rd; closer, when not nil, is closed with it.
func NewReadHandle(r *js.Runtime, rd io.Reader, closer io.Closer) (js.Value, error) {
	loop := eventloop.Get(r)
	h := &readHandle{loop: loop.NewHandle(), rd: rd, closer: closer, userRef: true}
	h.loop.Unref() // not reading yet
	h.cond = sync.NewCond(&h.mu)
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if h.obj, err = r.NewGlobal(o); err != nil {
		return js.Value{}, err
	}
	fns := []struct {
		name string
		f    js.Func
	}{
		{"readStart", func(js.FunctionCall) (js.Value, error) {
			h.mu.Lock()
			h.want = true
			if !h.started && !h.closed {
				h.started = true
				go h.run()
			}
			h.cond.Signal()
			h.mu.Unlock()
			h.sync()
			return r.ToValue(0)
		}},
		{"readStop", func(js.FunctionCall) (js.Value, error) {
			h.mu.Lock()
			h.want = false
			h.mu.Unlock()
			h.sync()
			return r.ToValue(0)
		}},
		{"close", func(js.FunctionCall) (js.Value, error) {
			h.mu.Lock()
			already := h.closed
			h.closed = true
			h.cond.Signal()
			h.mu.Unlock()
			h.loop.Close()
			h.obj.SetWeak()
			if !already && h.closer != nil {
				h.closer.Close()
			}
			return js.Value{}, nil
		}},
	}
	for _, e := range fns {
		if err := goutil.SetFunc(r, o, e.name, e.f); err != nil {
			return js.Value{}, err
		}
	}
	err = addRefMethods(r, o, func(ref bool) { h.userRef = ref; h.sync() }, func() bool { return h.loop.HasRef() })
	return o, err
}

func addRefMethods(r *js.Runtime, o js.Value, set func(bool), has func() bool) error {
	fns := []struct {
		name string
		f    js.Func
	}{
		{"ref", func(js.FunctionCall) (js.Value, error) {
			set(true)
			return js.Value{}, nil
		}},
		{"unref", func(js.FunctionCall) (js.Value, error) {
			set(false)
			return js.Value{}, nil
		}},
		{"hasRef", func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(has())
		}},
	}
	for _, e := range fns {
		if err := goutil.SetFunc(r, o, e.name, e.f); err != nil {
			return err
		}
	}
	return nil
}

type writeJob struct {
	data     []byte
	shutdown bool
	cb       js.Value
}

type writeHandle struct {
	loop    *eventloop.Handle
	wr      io.Writer
	jobs    chan writeJob
	pending int
	userRef bool
	closed  bool
}

func (h *writeHandle) sync() {
	if h.pending > 0 && h.userRef {
		h.loop.Ref()
	} else {
		h.loop.Unref()
	}
}

func (h *writeHandle) run() {
	for j := range h.jobs {
		var err error
		if j.shutdown {
			if c, ok := h.wr.(io.Closer); ok {
				err = c.Close()
			}
		} else {
			_, err = h.wr.Write(j.data)
		}
		cb := j.cb
		h.loop.Post(func(r *js.Runtime) error {
			h.pending--
			h.sync()
			if !cb.IsFunction() {
				return nil
			}
			var arg js.Value
			var verr error
			if err != nil {
				arg, verr = r.ToValue(errCode(err))
			} else {
				arg, verr = r.ToValue(nil)
			}
			if verr != nil {
				return verr
			}
			return eventloop.Get(r).CallbackScope(func() error { // WriteWrap's MakeCallback
				_, cerr := r.Call(cb, js.Value{}, arg)
				return cerr
			})
		})
		if j.shutdown {
			return
		}
	}
}

// NewWriteHandle returns the JS write handle over wr, which shutdown closes when it is an
// io.Closer.
func NewWriteHandle(r *js.Runtime, wr io.Writer) (js.Value, error) {
	loop := eventloop.Get(r)
	h := &writeHandle{loop: loop.NewHandle(), wr: wr, jobs: make(chan writeJob, 1024), userRef: true}
	h.loop.Unref()
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	go h.run()
	queue := func(j writeJob) {
		if h.closed {
			return
		}
		h.pending++
		h.sync()
		h.jobs <- j
		if j.shutdown {
			h.closed = true
			close(h.jobs)
		}
	}
	fns := []struct {
		name string
		f    js.Func
	}{
		{"writeBuffer", func(call js.FunctionCall) (js.Value, error) {
			b, _ := r.Bytes(call.Argument(0))
			queue(writeJob{data: append([]byte(nil), b...), cb: call.Argument(1)})
			return r.ToValue(0)
		}},
		{"shutdown", func(call js.FunctionCall) (js.Value, error) {
			if h.closed {
				return r.ToValue(0)
			}
			queue(writeJob{shutdown: true, cb: call.Argument(0)})
			return r.ToValue(0)
		}},
		{"close", func(js.FunctionCall) (js.Value, error) {
			if !h.closed {
				queue(writeJob{shutdown: true})
			}
			return js.Value{}, nil
		}},
	}
	for _, e := range fns {
		if err := goutil.SetFunc(r, o, e.name, e.f); err != nil {
			return js.Value{}, err
		}
	}
	err = addRefMethods(r, o, func(ref bool) { h.userRef = ref; h.sync() }, func() bool { return h.loop.HasRef() })
	return o, err
}
