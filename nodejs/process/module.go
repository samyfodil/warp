// Package process is Node.js's "process" core module, the process object as node builds it
// (object.go): its members in node's order, process.env over the host's environment (env.go),
// emitWarning (warning.go), and the stdio and process_methods bindings node's lib reads (here).
package process

import (
	"encoding/binary"
	"io"
	"os"
	"runtime"
	"strconv"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	_ "github.com/samyfodil/warp/nodejs/fs" // stdin on a file is an fs.ReadStream
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streamwrap"
	"github.com/samyfodil/warp/nodejs/require"
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/util"
)

const ModuleName = "process"

var isWindows = runtime.GOOS == "windows"

// newRelease is process.release: node's release name and its source and headers tarballs, and on
// Windows its import library (node_metadata.cc), read-only.
func newRelease(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	dir := "https://nodejs.org/download/release/" + eventloop.NodeVersion + "/"
	base := dir + "node-" + eventloop.NodeVersion
	props := [][2]string{{"name", "node"}, {"sourceUrl", base + ".tar.gz"}, {"headersUrl", base + "-headers.tar.gz"}}
	if isWindows {
		a := arch()
		if a == "ia32" {
			a = "x86"
		}
		props = append(props, [2]string{"libUrl", dir + "win-" + a + "/node.lib"})
	}
	for _, kv := range props {
		v, err := r.ToValue(kv[1])
		if err != nil {
			return js.Value{}, err
		}
		if err := o.DefineDataProperty(kv[0], v, false, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// envValue is the host environment's value of key.
func envValue(env hostos.Env, key string) (string, bool) {
	return (&envInterceptor{env: env}).lookup(key)
}

func Enable(runtime *js.Runtime) error {
	p, err := require.Require(runtime, ModuleName)
	if err != nil {
		return err
	}
	g, err := runtime.GlobalObject()
	if err != nil {
		return err
	}
	return goutil.ExposeGetterAndSetter(runtime, g, "process", p)
}

// stdoutOf is where the process writes fd 1: the loop's stdout (eventloop.WithStdout), else
// os.Stdout.
func stdoutOf(r *js.Runtime) io.Writer {
	if loop := eventloop.Get(r); loop != nil {
		return loop.Stdout()
	}
	return os.Stdout
}

// stderrOf is where the process writes fd 2: the loop's stderr (eventloop.WithStderr), else
// os.Stderr.
func stderrOf(r *js.Runtime) io.Writer {
	if loop := eventloop.Get(r); loop != nil {
		return loop.Stderr()
	}
	return os.Stderr
}

// fdFile is the program's descriptor fd (nodejs/internal/host): the standard streams, or a file it
// opened through the host; EBADF for any other number.
func fdFile(r *js.Runtime, fd int) (hostos.File, error) {
	d, err := nodehost.Of(r).Get(fd)
	if err != nil {
		return nil, err
	}
	return d.File, nil
}

// stdioBinding is internalBinding('stdio'), what lib/internal/process/stdio.js and tty.js need:
// writeFd(fd, chunk) writes a Buffer or string synchronously, as node's stdio writes are on files
// and terminals (fd 1 the loop's stdout, fd 2 its stderr); openReader(fd) is a read handle
// over the fd, read by Go through the event loop (streamwrap.NewReadHandle).
func stdioBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	shut := map[int]bool{}
	for _, e := range []struct {
		name string
		f    js.Func
	}{
		// redirected(fd) is whether the embedder took fd 1 or 2 (eventloop.WithStdout, WithStderr):
		// what a stream there writes to is no descriptor of the process's.
		{"redirected", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			var w io.Writer
			switch fd {
			case 1:
				w = stdoutOf(r)
			case 2:
				w = stderrOf(r)
			default:
				return r.ToValue(false)
			}
			f, ok := w.(*os.File)
			return r.ToValue(!ok || f != os.Stdout && f != os.Stderr)
		}},
		{"writeFd", func(call js.FunctionCall) (js.Value, error) {
			fdn, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			fd, chunk := int(fdn), call.Argument(1)
			var data []byte
			if chunk.IsString() {
				data = []byte(chunk.String())
			} else if b, ok := r.Bytes(chunk); ok {
				data = append([]byte(nil), b...)
			}
			var w io.Writer
			switch fd {
			case 1:
				w = stdoutOf(r)
			case 2:
				w = stderrOf(r)
			default:
				f, err := fdFile(r, fd)
				if err != nil {
					return js.Value{}, err
				}
				w = f
			}
			_, err = w.Write(data)
			return js.Value{}, err
		}},
		// shutdown(fd, cb) completes a terminal stdio stream's end() as libuv's shutdown request does
		// on node's TTY handles: cb runs in the poll phase of a later turn of the loop. On Unix the handle
		// does not keep the process alive, so cb does not run at all if nothing else keeps the loop
		// running. On Windows the request keeps the loop alive, and a stream shut down already
		// finishes at once (UV_ENOTCONN).
		{"shutdown", func(call js.FunctionCall) (js.Value, error) {
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			loop := eventloop.Get(r)
			cb := call.Argument(1)
			if loop == nil || isWindows && shut[int(fd)] {
				return r.Call(cb, js.Value{})
			}
			h := loop.NewHandle()
			if isWindows {
				shut[int(fd)] = true
			} else {
				h.Close()
			}
			h.Post(func(r *js.Runtime) error {
				h.Close()
				return loop.CallbackScope(func() error { // ShutdownWrap's MakeCallback
					_, err := r.Call(cb, js.Value{})
					return err
				})
			})
			return js.Value{}, nil
		}},
		{"openReader", func(call js.FunctionCall) (js.Value, error) {
			if eventloop.Get(r) == nil {
				return js.Value{}, errors.Throw(errors.NewError(r, js.Value{}, "ERR_METHOD_NOT_IMPLEMENTED",
					"reading a stdio stream needs an event loop (nodejs/eventloop)"))
			}
			fd, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			f, err := fdFile(r, int(fd))
			if err != nil {
				return js.Value{}, err
			}
			return streamwrap.NewReadHandle(r, f, nil)
		}},
	} {
		if err := goutil.SetFunc(r, o, e.name, e.f); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
	builtin.RegisterBinding("stdio", stdioBinding)
	builtin.RegisterBinding("process_methods", methodsBinding)
}

// methodsBinding is internalBinding('process_methods') (src/node_process_methods.cc) for node's
// lib/internal/process/per_thread.js: hrtime and hrtimeBigInt fill hrtimeBuffer from the host's
// monotonic clock, as node's do; the rest are the host's process state.
func methodsBinding(r *js.Runtime) (js.Value, error) {
	st := nodehost.Of(r)
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	buf := make([]byte, 24)
	ab, err := r.NewExternalArrayBuffer(buf)
	if err != nil {
		return js.Value{}, err
	}
	u32, err := r.Get("Uint32Array")
	if err != nil {
		return js.Value{}, err
	}
	zero, err := r.ToValue(0)
	if err != nil {
		return js.Value{}, err
	}
	three, err := r.ToValue(3)
	if err != nil {
		return js.Value{}, err
	}
	hrtimeBuffer, err := r.New(u32, ab, zero, three)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("hrtimeBuffer", hrtimeBuffer); err != nil {
		return js.Value{}, err
	}
	rss := func() (float64, error) {
		rm, ok := r.Host().Proc.(hostos.ResidentMemory)
		if !ok {
			return 0, builtin.UVException(r, syscall.ENOSYS, "uv_resident_set_memory", "", "")
		}
		n, err := rm.ResidentMemory()
		if err != nil {
			return 0, builtin.UVException(r, err, "uv_resident_set_memory", "", "")
		}
		return float64(n), nil
	}
	for _, m := range []struct {
		name string
		f    js.Func
	}{
		{"hrtime", func(js.FunctionCall) (js.Value, error) {
			ns := uint64(nodehost.Hrtime())
			sec := ns / 1e9
			binary.LittleEndian.PutUint32(buf[0:], uint32(sec>>32))
			binary.LittleEndian.PutUint32(buf[4:], uint32(sec))
			binary.LittleEndian.PutUint32(buf[8:], uint32(ns%1e9))
			return js.Value{}, nil
		}},
		{"hrtimeBigInt", func(js.FunctionCall) (js.Value, error) {
			binary.LittleEndian.PutUint64(buf, uint64(nodehost.Hrtime()))
			return js.Value{}, nil
		}},
		{"memoryUsage", func(call js.FunctionCall) (js.Value, error) {
			n, err := rss()
			if err != nil {
				return js.Value{}, err
			}
			values := call.Argument(0)
			for i, x := range []any{n, r.HeapSize(), r.MemoryUsed(), 0, 0} {
				if err := values.Set(strconv.Itoa(i), x); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}},
		{"rss", func(js.FunctionCall) (js.Value, error) {
			n, err := rss()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}},
		{"uptime", func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(float64(nodehost.Hrtime()) / 1e9)
		}},
		{"cwd", func(js.FunctionCall) (js.Value, error) {
			wd, err := st.Cwd()
			if err != nil {
				return js.Value{}, builtin.UVException(r, err, "uv_cwd", "", "")
			}
			return r.ToValue(wd)
		}},
		{"_rawDebug", func(call js.FunctionCall) (js.Value, error) {
			io.WriteString(stderrOf(r), call.Argument(0).String()+"\n")
			return js.Value{}, nil
		}},
		// reallyExit is process.reallyExit, which the event loop makes its own.
		{"reallyExit", func(call js.FunctionCall) (js.Value, error) {
			proc, err := require.Require(r, ModuleName)
			if err != nil {
				return js.Value{}, err
			}
			exit, err := proc.Get("reallyExit")
			if err != nil {
				return js.Value{}, err
			}
			return r.Call(exit, proc, call.Argument(0))
		}},
	} {
		if err := goutil.SetFunc(r, o, m.name, m.f); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
