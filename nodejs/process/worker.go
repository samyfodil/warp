package process

import (
	"runtime"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// notMainThread is bootstrap/switches/is_not_main_thread.js: a worker has no debugger hooks and
// listens for no signals, and its stdio streams are internal/worker/io's, over its port to the
// parent, made at first use and flushed as the worker exits.
func (p *proc) notMainThread(b *builder) {
	r := p.r
	var stdio js.Value
	lazyWorkerStdio := func() (js.Value, error) {
		if stdio.IsObject() {
			return stdio, nil
		}
		io, err := builtin.Require(r, "internal/worker/io")
		if err != nil {
			return js.Value{}, err
		}
		create, err := io.Get("createWorkerStdio")
		if err != nil {
			return js.Value{}, err
		}
		s, err := r.Call(create, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		wantsMore, err := io.Get("kStdioWantsMoreDataCallback")
		if err != nil {
			return js.Value{}, err
		}
		stdio, wantsMore = s.Keep(), wantsMore.Keep()
		flushSync, err := r.NewFunction("flushSync", func(js.FunctionCall) (js.Value, error) {
			for _, name := range []string{"stdout", "stderr"} {
				stream, err := stdio.Get(name)
				if err != nil {
					return js.Value{}, err
				}
				fn, err := stream.GetKey(wantsMore)
				if err != nil {
					return js.Value{}, err
				}
				if _, err := r.Call(fn, stream); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		})
		if err != nil {
			return js.Value{}, err
		}
		exit, err := r.ToValue("exit")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := p.call(p.o, "on", exit, flushSync); err != nil {
			return js.Value{}, err
		}
		return stdio, nil
	}
	for _, s := range []struct{ name, getter string }{{"stdout", "getStdout"}, {"stdin", "getStdin"}, {"stderr", "getStderr"}} {
		get := b.scopedFn(s.getter, 0, func(js.FunctionCall) (js.Value, error) {
			o, err := lazyWorkerStdio()
			if err != nil {
				return js.Value{}, err
			}
			return o.Get(s.name)
		})
		if b.err == nil {
			b.err = p.o.DefineAccessorProperty(s.name, get, js.Value{}, true, true)
		}
	}
}

// notOwnProcessState is bootstrap/switches/does_not_own_process_state.js: a worker's process.abort,
// chdir and credential setters throw (internal/process/worker_thread_only's unavailable), its umask
// only reads the mask, and its cwd is the binding's.
func (p *proc) notOwnProcessState(b *builder) {
	r := p.r
	unavailable := func(name string) {
		if b.err != nil {
			return
		}
		var f js.Value
		f, b.err = Unavailable(r, "process."+name+"()")
		b.set(name, f)
	}
	unavailable("abort")
	unavailable("chdir")
	b.jsMethod("umask", "wrappedUmask", 1, func(call js.FunctionCall) (js.Value, error) {
		if !call.Argument(0).IsUndefined() {
			return js.Value{}, errors.ThrowNew(r, "", "ERR_WORKER_UNSUPPORTED_OPERATION", "Setting process.umask()")
		}
		old := p.h.Proc.Umask(0)
		p.h.Proc.Umask(old)
		return r.ToValue(old)
	})
	b.method("cwd", "cwd", 0, func(js.FunctionCall) (js.Value, error) {
		wd, err := p.st.Cwd()
		if err != nil {
			return js.Value{}, builtin.UVException(r, err, "uv_cwd", "", "")
		}
		return r.ToValue(wd)
	})
	if runtime.GOOS == "windows" {
		return
	}
	for _, name := range []string{"initgroups", "setgroups", "setegid", "seteuid", "setgid", "setuid"} {
		unavailable(name)
	}
}

// Unavailable is internal/process/worker_thread_only's unavailable(name): a function, marked
// disabled, that throws ERR_WORKER_UNSUPPORTED_OPERATION for name.
func Unavailable(r *js.Runtime, name string) (js.Value, error) {
	f, err := r.NewConstructor("unavailableInWorker", func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, errors.ThrowNew(r, "", "ERR_WORKER_UNSUPPORTED_OPERATION", name)
	})
	if err == nil {
		err = f.DefineDataProperty("length", r.Number(0), false, false, true)
	}
	if err == nil {
		err = f.Set("disabled", true)
	}
	return f, err
}
