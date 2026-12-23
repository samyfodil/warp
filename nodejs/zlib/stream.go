package zlib

import (
	"encoding/binary"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// compressionError is node's CompressionError: the message, its code, and the library's number.
type compressionError struct {
	message, code string
	err           int
}

// context is node's CompressionContext: one library's stream, stepped over an input and an output
// buffer at a time. work runs off the loop for an asynchronous write.
type context interface {
	setBuffers(in, out []byte)
	setFlush(flush int)
	work()
	// remaining is how much of the input and the output the last step left.
	remaining() (in, out int)
	errorInfo() *compressionError
	reset() *compressionError
	close()
}

// stream is node's CompressionStream: a handle over a context. Its object keeps the write state
// (availOut, availIn, the Uint32Array init gives) and the callback a finished asynchronous write
// calls, as node's internal fields do, and is weak but while a write is in flight.
type stream struct {
	r           *js.Runtime
	loop        *eventloop.EventLoop
	wrap        *eventloop.AsyncWrap
	handle      *eventloop.Handle
	ctx         context
	cls         *streamCls
	writeBody   js.Func // the write callback's Go body, when it is the module's processCallback
	initDone    bool
	writing     bool
	pendingDone bool
	closed      bool
}

// streamCls is what a handle class's streams share: its write, which the module's calls of a
// handle's write make directly while the handle still has it.
type streamCls struct {
	write js.Value
}

// streamClass is a handle class over contexts newCtx makes from the constructor's arguments; its
// init reads its own arguments (initArgs), then the write state and callback. Its functions are
// scoped: the state they keep is the object's private elements.
func streamClass(r *js.Runtime, name string, newCtx func(call js.FunctionCall) (context, error),
	initFn func(s *stream, call js.FunctionCall) (js.Value, error), params js.Func) (js.Value, error) {
	cls := &streamCls{}
	ctor, err := r.NewScopedAPIConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		ctx, err := newCtx(call)
		if err != nil {
			return js.Value{}, err
		}
		loop := eventloop.Get(r)
		if loop == nil {
			return js.Value{}, nerrors.Throw(r.NewError("Error", "zlib needs an event loop"))
		}
		s := &stream{r: r, loop: loop, ctx: ctx, cls: cls, handle: loop.NewHandle()}
		s.handle.Unref()
		if s.wrap, err = loop.NewAsyncWrap(call.This, eventloop.Provider("ZLIB")); err != nil {
			return js.Value{}, err
		}
		s.wrap.MakeWeak()
		return js.Value{}, r.SetHostData(call.This, s)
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
	asyncProto, err := streambase.AsyncWrapPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.SetPrototype(asyncProto); err != nil {
		return js.Value{}, err
	}
	method := func(f func(s *stream, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			d, _ := r.HostData(call.This)
			s, ok := d.(*stream)
			if !ok {
				return js.Value{}, nil
			}
			return f(s, call)
		}
	}
	for _, m := range []struct {
		name string
		f    js.Func
	}{
		{"write", method(func(s *stream, call js.FunctionCall) (js.Value, error) { return s.write(call, true) })},
		{"writeSync", method(func(s *stream, call js.FunctionCall) (js.Value, error) { return s.write(call, false) })},
		{"close", method(func(s *stream, call js.FunctionCall) (js.Value, error) {
			s.close()
			return js.Value{}, nil
		})},
		{"init", method(initFn)},
		{"params", params},
		{"reset", method(func(s *stream, call js.FunctionCall) (js.Value, error) {
			if e := s.ctx.reset(); e != nil {
				return js.Value{}, s.emitError(e)
			}
			return js.Value{}, nil
		})},
	} {
		if err := goutil.SetScopedFunc(r, proto, m.name, m.f); err != nil {
			return js.Value{}, err
		}
	}
	write, err := proto.Get("write")
	if err != nil {
		return js.Value{}, err
	}
	cls.write = write.Keep()
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	return ctor, nil
}

// AsyncWrap is what AsyncWrap.prototype's methods act on.
func (s *stream) AsyncWrap() *eventloop.AsyncWrap { return s.wrap }

var (
	writeResultKey = js.NewPrivate("zlib write result")
	writeCBKey     = js.NewPrivate("zlib write callback")
	outBufKey      = js.NewPrivate("zlib output buffer")
)

// initStream keeps the write state and callback init was given.
func (s *stream) initStream(writeResult, writeCB js.Value) error {
	if _, ok := s.r.Bytes(writeResult); !ok || !writeCB.IsFunction() {
		return nerrors.Throw(s.r.NewError("TypeError", "init: a Uint32Array and a function are required"))
	}
	obj := s.wrap.Object()
	if err := obj.SetPrivate(writeResultKey, writeResult); err != nil {
		return err
	}
	if err := obj.SetPrivate(writeCBKey, writeCB); err != nil {
		return err
	}
	s.writeBody = nil
	if m, ok := s.r.Data(zlibKey{}).(*zmod); ok && writeCB.StrictEquals(m.processCB) {
		s.writeBody = m.processCallback
	}
	s.initDone = true
	return nil
}

func (s *stream) close() {
	if s.writing {
		s.pendingDone = true
		return
	}
	s.pendingDone = false
	s.closed = true
	s.ctx.close()
}

// write is write(flush, in, inOff, inLen, out, outOff, outLen): one step of the context. The
// synchronous form steps in place; the asynchronous one steps copies off the loop, then fills out
// and calls the write callback.
func (s *stream) write(call js.FunctionCall, async bool) (js.Value, error) {
	r := s.r
	if !s.initDone || s.closed || s.writing {
		return js.Value{}, nerrors.Throw(r.NewError("Error", "zlib: write before init, after close, or during a write"))
	}
	flush, err := call.Argument(0).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	u32 := func(i int) (int, error) {
		n, err := call.Argument(i).ToInteger()
		return int(uint32(n)), err
	}
	var in []byte
	if !call.Argument(1).IsNull() {
		b, ok := r.Bytes(call.Argument(1))
		off, err1 := u32(2)
		n, err2 := u32(3)
		if !ok || err1 != nil || err2 != nil || off+n > len(b) {
			return js.Value{}, nerrors.Throw(r.NewError("RangeError", "zlib: input out of bounds"))
		}
		in = b[off : off+n]
	}
	outBuf := call.Argument(4)
	ob, ok := r.Bytes(outBuf)
	outOff, err1 := u32(5)
	outLen, err2 := u32(6)
	if !ok || err1 != nil || err2 != nil || outOff+outLen > len(ob) {
		return js.Value{}, nerrors.Throw(r.NewError("RangeError", "zlib: output out of bounds"))
	}
	s.writing = true
	if !async {
		s.ctx.setBuffers(in, ob[outOff:outOff+outLen])
		s.ctx.setFlush(int(flush))
		s.loop.PrintSyncTrace()
		s.ctx.work()
		ok, err := s.checkError()
		if err != nil {
			return js.Value{}, err
		}
		if ok {
			s.updateWriteResult()
			s.writing = false
		}
		return js.Value{}, nil
	}
	if err := call.This.SetPrivate(outBufKey, outBuf); err != nil { // the completion's, as node's JS keeps _outBuffer
		return js.Value{}, err
	}
	s.handle.Ref()
	s.wrap.ClearWeak()
	s.ctx.setFlush(int(flush))
	if len(in) <= inlineWork && outLen <= 4*inlineWork {
		// The step runs here, in place, and its callback comes from the loop as the pool's would.
		s.ctx.setBuffers(in, ob[outOff:outOff+outLen])
		s.ctx.work()
		s.handle.Post(func(r *js.Runtime) error { return s.completeWrite(r, nil) })
		return js.Value{}, nil
	}
	inCopy, out := ioBuf(len(in)), ioBuf(outLen)
	copy(inCopy, in)
	s.ctx.setBuffers(inCopy, out)
	s.loop.QueueWork(func() {
		s.ctx.work()
		s.handle.Post(func(r *js.Runtime) error {
			defer releaseIOBuf(inCopy)
			defer releaseIOBuf(out)
			return s.completeWrite(r, func(ob []byte) {
				if outOff+outLen <= len(ob) {
					_, left := s.ctx.remaining()
					copy(ob[outOff:], out[:outLen-left])
				}
			})
		})
	})
	return js.Value{}, nil
}

// inlineWork bounds an asynchronous write the loop steps itself: up to this much input, with up to
// four times as much room for output (an inflate's work grows with what it writes), the step costs
// less than its round trip through the thread pool, which a compressed response pays for each flush.
const inlineWork = 16 << 10

// completeWrite is an asynchronous write's completion, on the loop: fill, when the step wrote into
// buffers of its own, copies its output into the write's output buffer; then the write callback runs.
func (s *stream) completeWrite(r *js.Runtime, fill func(ob []byte)) error {
	// The callback may start the next write, which keeps the object strong in its turn.
	defer func() {
		if !s.writing {
			s.wrap.MakeWeak()
		}
	}()
	s.handle.Unref()
	s.writing = false
	return r.HandleScope(func() error {
		obj := s.wrap.Object()
		if fill != nil {
			outBuf, err := obj.GetPrivate(outBufKey)
			if err != nil {
				return err
			}
			if ob, ok := r.Bytes(outBuf); ok {
				fill(ob)
			}
		}
		if ok, err := s.checkError(); !ok || err != nil {
			return err
		}
		s.updateWriteResult()
		cb, err := obj.GetPrivate(writeCBKey)
		if err != nil {
			return err
		}
		_, err = s.loop.MakeCallbackDirect(s.wrap, obj, cb, s.writeBody)
		if s.pendingDone {
			s.close()
		}
		return err
	})
}

// updateWriteResult is [availOut, availIn] after the step.
func (s *stream) updateWriteResult() {
	wr, err := s.wrap.Object().GetPrivate(writeResultKey)
	if err != nil {
		return
	}
	b, ok := s.r.Bytes(wr)
	if !ok || len(b) < 8 {
		return
	}
	in, out := s.ctx.remaining()
	binary.LittleEndian.PutUint32(b[0:], uint32(out))
	binary.LittleEndian.PutUint32(b[4:], uint32(in))
}

// checkError hands JS the step's error, if any; false when there was one.
func (s *stream) checkError() (bool, error) {
	e := s.ctx.errorInfo()
	if e == nil {
		return true, nil
	}
	return false, s.emitError(e)
}

// emitError is onerror(message, errno, code).
func (s *stream) emitError(e *compressionError) error {
	r := s.r
	obj := s.wrap.Object()
	onerror, err := obj.Get("onerror")
	if err != nil {
		return err
	}
	s.writing = false
	if onerror.IsFunction() {
		var msg, errno, code js.Value
		if msg, err = r.ToValue(e.message); err != nil {
			return err
		}
		if errno, err = r.ToValue(e.err); err != nil {
			return err
		}
		if code, err = r.ToValue(e.code); err != nil {
			return err
		}
		_, err = s.loop.MakeCallback(s.wrap, obj, onerror, msg, errno, code)
	}
	if s.pendingDone {
		s.close()
	}
	return err
}
