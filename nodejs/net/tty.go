package net

import (
	"runtime"
	"syscall"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
)

// internalBinding('tty_wrap'): TTYWrap (src/tty_wrap.cc) over libuv's uv_tty_t, on a program
// descriptor that is a terminal or a pipe: a stream handle over the descriptor's host file, read and
// written by Go (streambase.OpenFile), as libuv reads a terminal it does not make non-blocking; its
// window size and raw mode; and isTTY(fd). A write to fd 1 or 2 goes where the embedder took it
// (eventloop.Redirect).
func ttyBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	streamProto, err := streambase.StreamPrototype(r)
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("TTY", func(call js.FunctionCall) (js.Value, error) {
		fdn, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		fd := int(fdn)
		d, err := nodehost.Of(r).Get(fd)
		if err == nil {
			switch builtin.HandleType(r, fd) {
			case "FILE", "UNKNOWN":
				err = ttyInitNotTerminal()
			}
		}
		if err != nil {
			return js.Value{}, collectUVExceptionInfo(r, call.Argument(1), err, "uv_tty_init")
		}
		if err := setDefaults(call.This); err != nil {
			return js.Value{}, err
		}
		st, err := streambase.NewFile(r, call.This, eventloop.Provider("TTYWRAP"))
		if err != nil {
			return js.Value{}, err
		}
		wr := eventloop.Redirect(r, fd)
		if wr == nil {
			wr = d.File
		}
		st.OpenFile(fd, d.File, wr, nil)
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
	fdOf := func(this js.Value) (int, error) {
		st, ok := streambase.Of(r, this)
		if !ok {
			return 0, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
		}
		return st.FD(), nil
	}
	for _, m := range []struct {
		name string
		f    js.Func
	}{
		// getWindowSize([cols, rows]) fills the array and returns 0, or returns the error.
		{"getWindowSize", func(call js.FunctionCall) (js.Value, error) {
			fd, err := fdOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			cols, rows, err := builtin.WindowSize(r, fd)
			if err != nil {
				return r.ToValue(streambase.UVCode(err))
			}
			size := call.Argument(0)
			if err := size.Set("0", cols); err != nil {
				return js.Value{}, err
			}
			if err := size.Set("1", rows); err != nil {
				return js.Value{}, err
			}
			return r.ToValue(0)
		}},
		{"setRawMode", func(call js.FunctionCall) (js.Value, error) {
			fd, err := fdOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			if err := builtin.SetRawMode(r, fd, call.Argument(0).ToBoolean()); err != nil {
				return r.ToValue(streambase.UVCode(err))
			}
			return r.ToValue(0)
		}},
	} {
		if err := goutil.SetFunc(r, proto, m.name, m.f); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "isTTY", func(call js.FunctionCall) (js.Value, error) {
		fd, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(builtin.IsTerminal(r, int(fd)))
	})
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("TTY", ctor)
}

// collectUVExceptionInfo is node's Environment::CollectUVExceptionInfo: ctx, when an object, gets
// the libuv error's errno, code, message and syscall.
func collectUVExceptionInfo(r *js.Runtime, ctx js.Value, err error, sys string) error {
	if !ctx.IsObject() {
		return nil
	}
	code, errno, msg := builtin.UVError(err)
	for _, kv := range []struct {
		k string
		v any
	}{{"errno", errno}, {"code", code}, {"message", msg}, {"syscall", sys}} {
		if err := ctx.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	return nil
}

// ttyInitNotTerminal is what uv_tty_init returns for a descriptor that is no terminal: EINVAL, or on
// Windows, where the handle's console mode cannot be read, EBADF.
func ttyInitNotTerminal() error {
	if runtime.GOOS == "windows" {
		return syscall.EBADF
	}
	return syscall.EINVAL
}
