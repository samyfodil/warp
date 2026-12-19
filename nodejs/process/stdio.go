package process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// stdio is process.stdin, process.stdout and process.stderr, as node's
// lib/internal/bootstrap/switches/is_main_thread.js makes each at first use, by what its fd is: a
// tty.ReadStream or WriteStream on a terminal; for stdin an fs.ReadStream and for an output a
// SyncWriteStream on a file; a net.Socket over a Pipe on a pipe or socket; else an empty Readable or
// a Writable that drops what it is given. An output the embedder took (eventloop.Redirect) is a
// file. There is no IPC channel, so none is on an fd.
type stdio struct {
	p                     *proc
	stdin, stdout, stderr js.Value
	destroyFn             js.Value // dummyDestroy, the one function both outputs share
}

func (s *stdio) require(id string) (js.Value, error) { return builtin.Require(s.p.r, id) }

// construct is new (exports[name])(args...) of module id.
func (s *stdio) construct(id, name string, args ...any) (js.Value, error) {
	m, err := s.require(id)
	if err != nil {
		return js.Value{}, err
	}
	if name != "" {
		if m, err = m.Get(name); err != nil {
			return js.Value{}, err
		}
	}
	vals, err := s.values(args)
	if err != nil {
		return js.Value{}, err
	}
	return s.p.r.New(m, vals...)
}

// invoke is o[name](args...).
func (s *stdio) invoke(o js.Value, name string, args ...any) (js.Value, error) {
	fn, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	vals, err := s.values(args)
	if err != nil {
		return js.Value{}, err
	}
	return fn.Call(o, vals...)
}

func (s *stdio) values(args []any) ([]js.Value, error) {
	vals := make([]js.Value, len(args))
	for i, a := range args {
		v, err := s.p.r.ToValue(a)
		if err != nil {
			return nil, err
		}
		vals[i] = v
	}
	return vals, nil
}

// options is an object of the key / value pairs kv.
func (s *stdio) options(kv ...any) (js.Value, error) {
	o, err := s.p.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (s *stdio) createWritableStdioStream(fd int) (js.Value, error) {
	r := s.p.r
	kind := builtin.HandleType(r, fd)
	if eventloop.Redirect(r, fd) != nil {
		kind = "FILE"
	}
	var stream js.Value
	var err error
	switch kind {
	case "TTY":
		if stream, err = s.construct("tty", "WriteStream", fd); err == nil {
			err = stream.Set("_type", "tty")
		}
	case "FILE":
		var o js.Value
		if o, err = s.options("autoClose", false); err == nil {
			stream, err = s.construct("internal/fs/sync_write_stream", "", fd, o)
		}
		if err == nil {
			err = stream.Set("_type", "fs")
		}
	case "PIPE", "TCP":
		var o js.Value
		if o, err = s.options("fd", fd, "readable", false, "writable", true); err == nil {
			stream, err = s.construct("net", "Socket", o)
		}
		if err == nil {
			err = stream.Set("_type", "pipe")
		}
	default:
		var write, o js.Value
		write, err = r.NewFunction("write", func(c js.FunctionCall) (js.Value, error) {
			return r.Call(c.Argument(2), js.Value{})
		})
		if err == nil {
			o, err = s.options("write", write)
		}
		if err == nil {
			stream, err = s.construct("stream", "Writable", o)
		}
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := stream.Set("fd", fd); err != nil {
		return js.Value{}, err
	}
	return stream, stream.Set("_isStdio", true)
}

// dummyDestroy is an output's _destroy: the fd is never closed, and 'close' is still emitted, so
// that finished and pipeline work.
func (s *stdio) dummyDestroy(c js.FunctionCall) (js.Value, error) {
	r, this := s.p.r, c.This
	if _, err := r.Call(c.Argument(1), js.Value{}, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	if _, err := s.invoke(this, "_undestroy"); err != nil {
		return js.Value{}, err
	}
	ws, err := this.Get("_writableState")
	if err != nil {
		return js.Value{}, err
	}
	emitClose, err := ws.Get("emitClose")
	if err != nil || emitClose.ToBoolean() {
		return js.Value{}, err
	}
	emit, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return s.invoke(this, "emit", "close") })
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(s.p.o, "nextTick", emit)
	return js.Value{}, err
}

// output is getStdout or getStderr: the stream, made at first use into *v.
func (s *stdio) output(fd int, v *js.Value) (js.Value, error) {
	if v.IsObject() {
		return *v, nil
	}
	r := s.p.r
	stream, err := s.createWritableStdioStream(fd)
	if err != nil {
		return js.Value{}, err
	}
	destroy, err := stream.Get("destroy")
	if err != nil {
		return js.Value{}, err
	}
	if err := stream.Set("destroySoon", destroy); err != nil {
		return js.Value{}, err
	}
	if !s.destroyFn.IsObject() {
		dd, err := r.NewFunction("dummyDestroy", s.dummyDestroy)
		if err != nil {
			return js.Value{}, err
		}
		if err := r.MakeConstructor(dd, 2); err != nil {
			return js.Value{}, err
		}
		s.destroyFn = dd.Keep()
	}
	if err := stream.Set("_destroy", s.destroyFn); err != nil {
		return js.Value{}, err
	}
	stream = stream.Keep() // the SIGWINCH listener calls it later
	*v = stream
	isTTY, err := stream.Get("isTTY")
	if err != nil || !isTTY.ToBoolean() {
		return stream, err
	}
	refresh, err := r.NewFunction("refreshOnSigWinch", func(js.FunctionCall) (js.Value, error) {
		return s.invoke(stream, "_refreshSize")
	})
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(s.p.o, "on", "SIGWINCH", refresh)
	return stream, err
}

func (s *stdio) getStdin() (js.Value, error) {
	if s.stdin.IsObject() {
		return s.stdin, nil
	}
	r := s.p.r
	const fd = 0
	var stdin js.Value
	var err error
	switch builtin.HandleType(r, fd) {
	case "TTY":
		stdin, err = s.construct("tty", "ReadStream", fd)
	case "FILE":
		var o js.Value
		if o, err = s.options("fd", fd, "autoClose", false); err == nil {
			stdin, err = s.construct("fs", "ReadStream", nil, o)
		}
	case "PIPE", "TCP":
		var o js.Value
		if o, err = s.options("fd", fd, "readable", true, "writable", false, "manualStart", true); err == nil {
			stdin, err = s.construct("net", "Socket", o)
		}
		if err == nil {
			// Make sure the stdin can't be `.end()`-ed
			var ws js.Value
			if ws, err = stdin.Get("_writableState"); err == nil {
				err = ws.Set("ended", true)
			}
		}
	default:
		var read, o js.Value
		read, err = r.NewFunction("read", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
		if err == nil {
			o, err = s.options("read", read)
		}
		if err == nil {
			stdin, err = s.construct("stream", "Readable", o)
		}
		if err == nil {
			_, err = s.invoke(stdin, "push", nil)
		}
	}
	if err != nil {
		return js.Value{}, err
	}
	if err := stdin.Set("fd", fd); err != nil {
		return js.Value{}, err
	}
	stdin = stdin.Keep() // the pause listener reads it later
	s.stdin = stdin
	// stdin starts out paused, but node does not know it yet: put it in the not-reading state.
	if err := s.readStop(stdin, false); err != nil {
		return js.Value{}, err
	}
	// Once the stream stops reading on pause() (a tick later), the handle stops too, so that the
	// process can end.
	onpause, err := r.NewFunction("onpause", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, s.readStop(stdin, true)
	})
	if err != nil {
		return js.Value{}, err
	}
	onpause = onpause.Keep() // each pause event queues it
	onPauseEvent, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		return s.invoke(s.p.o, "nextTick", onpause)
	})
	if err != nil {
		return js.Value{}, err
	}
	if _, err := s.invoke(stdin, "on", "pause", onPauseEvent); err != nil {
		return js.Value{}, err
	}
	return stdin, nil
}

// readStop stops stdin's handle reading: at once (getStdin), or on pause only if it is reading and
// the stream does not flow (onpause).
func (s *stdio) readStop(stdin js.Value, onpause bool) error {
	h, err := stdin.Get("_handle")
	if err != nil || !h.IsObject() {
		return err
	}
	if !onpause {
		if rs, err := h.Get("readStop"); err != nil || !rs.IsFunction() {
			return err
		}
	} else {
		reading, err := h.Get("reading")
		if err != nil {
			return err
		}
		flowing, err := stdin.Get("readableFlowing")
		if err != nil || !reading.ToBoolean() || flowing.ToBoolean() {
			return err
		}
	}
	if !onpause {
		if err := h.Set("reading", false); err != nil {
			return err
		}
	}
	rs, err := stdin.Get("_readableState")
	if err != nil {
		return err
	}
	if err := rs.Set("reading", false); err != nil {
		return err
	}
	if onpause {
		if err := h.Set("reading", false); err != nil {
			return err
		}
	}
	_, err = s.invoke(h, "readStop")
	return err
}
