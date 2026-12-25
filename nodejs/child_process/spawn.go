package child_process

import (
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/process"
)

// spawnOptions is what uv_spawn takes, read from the options object lib/child_process.js
// normalizes (normalizeSpawnArguments): the file, argv (argv0 first), cwd, the environment as
// K=V pairs, the stdio entries getValidStdio made, and the platform flags.
type spawnOptions struct {
	file        string
	args        []string
	cwd         string
	env         []string
	stdio       []stdioEntry
	detached    bool
	uid, gid    int // -1: unset
	windowsHide bool
	verbatim    bool
}

type stdioEntry struct {
	kind     string   // pipe, overlapped, wrap, ignore, inherit, fd
	fd       int      // the descriptor of an fd or inherit entry, or of a wrap entry's handle
	handle   js.Value // the Pipe placeholder of an async pipe, or the handle a wrap entry passes
	ipc      bool     // the pipe is an IPC pipe
	wrapType string   // a wrap entry's handle class: pipe, tty, tcp or udp
	input    []byte   // spawnSync's input for this pipe
	hasIn    bool
}

// reader reads the options object. A read that fails leaves its error in err and a zero value, so
// readOptions can take everything it needs and report the first failure once.
type reader struct{ err error }

func (rd *reader) fail(err error) {
	if rd.err == nil {
		rd.err = err
	}
}

func (rd *reader) get(v js.Value, name string) js.Value {
	x, err := v.Get(name)
	rd.fail(err)
	return x
}

func (rd *reader) integer(v js.Value) int {
	n, err := v.ToInteger()
	rd.fail(err)
	return int(n)
}

func (rd *reader) number(v js.Value) float64 {
	f, err := v.ToNumber()
	rd.fail(err)
	return f
}

func (rd *reader) strings(v js.Value) []string {
	if !v.IsObject() {
		return nil
	}
	out := make([]string, rd.integer(rd.get(v, "length")))
	for i := range out {
		out[i] = rd.get(v, itoa(i)).String()
	}
	return out
}

func itoa(i int) string { return strconv.Itoa(i) }

func readOptions(rd *reader, r *js.Runtime, o js.Value) spawnOptions {
	h := nodehost.Of(r).Host
	so := spawnOptions{file: rd.get(o, "file").String(), uid: -1, gid: -1}
	so.args = rd.strings(rd.get(o, "args"))
	if exe, node := process.NodeCommand(r); len(node) > 0 && so.file == exe && len(so.args) > 0 {
		so.args = append(append([]string{so.args[0]}, node...), so.args[1:]...)
	}
	if cwd := rd.get(o, "cwd"); cwd.IsString() {
		so.cwd = cwd.String()
	}
	if env := rd.get(o, "envPairs"); env.IsObject() {
		so.env = rd.strings(env)
	} else {
		so.env = h.Env.Environ()
	}
	so.detached = rd.get(o, "detached").ToBoolean()
	if u := rd.get(o, "uid"); u.IsNumber() {
		so.uid = rd.integer(u)
	}
	if g := rd.get(o, "gid"); g.IsNumber() {
		so.gid = rd.integer(g)
	}
	so.windowsHide = rd.get(o, "windowsHide").ToBoolean()
	so.verbatim = rd.get(o, "windowsVerbatimArguments").ToBoolean()
	if st := rd.get(o, "stdio"); st.IsObject() {
		n := rd.integer(rd.get(st, "length"))
		for i := 0; i < n; i++ {
			e := rd.get(st, itoa(i))
			se := stdioEntry{kind: "ignore"}
			if e.IsObject() {
				se.kind = rd.get(e, "type").String()
				if fd := rd.get(e, "fd"); fd.IsNumber() {
					se.fd = rd.integer(fd)
				}
				se.handle = rd.get(e, "handle")
				switch se.kind {
				case "wrap":
					se.fd = -1
					if st, ok := streambase.Of(r, se.handle); ok {
						se.fd = st.Fd()
					}
					se.wrapType = rd.get(e, "wrapType").String()
				case "pipe", "overlapped":
					st, ok := streambase.Of(r, se.handle)
					se.ipc = ok && st.IsIPC()
				}
				if in := rd.get(e, "input"); !in.IsNullish() {
					se.hasIn = true
					se.input = append([]byte(nil), buffer.Bytes(r, in)...)
				}
			}
			so.stdio = append(so.stdio, se)
			if rd.err != nil {
				return so
			}
		}
	}
	return so
}

// envValue is the value of name in a K=V environment (the last one wins, as for getenv).
func envValue(env []string, name string) (string, bool) {
	val, ok := "", false
	for _, kv := range env {
		k, v, found := strings.Cut(kv, "=")
		if found && (k == name || (isWindows && strings.EqualFold(k, name))) {
			val, ok = v, true
		}
	}
	return val, ok
}

// pipeStream is the stream of stdio entry e's Pipe handle, false for an entry without one.
func pipeStream(r *js.Runtime, e stdioEntry) (*streambase.Stream, bool) {
	if !e.handle.IsObject() {
		return nil, false
	}
	return streambase.Of(r, e.handle)
}

// endedPipe is the parent's end of a pipe whose child never ran: a read ends at once and a write
// fails EPIPE.
type endedPipe struct{}

func (endedPipe) Read([]byte) (int, error)  { return 0, io.EOF }
func (endedPipe) Write([]byte) (int, error) { return 0, syscall.EPIPE }

// childPipe is one pipe to a child: the end the parent keeps, and whether the child reads it.
type childPipe struct {
	index      int
	parent     hostos.File // the parent's end, nil for a socket pair's
	fd         int         // the parent's end of a socket pair (stdioPair), when parent is nil
	childReads bool
}

func (p childPipe) close(h *hostos.Host) {
	if p.parent != nil {
		p.parent.Close()
	} else if sio, ok := h.Proc.(hostos.StreamIO); ok {
		sio.Close(p.fd)
	}
}

// child is a child process the host started.
type child struct {
	pid int
	h   *hostos.Host
	sp  hostos.Spawner
}

// wait waits for the child to end: its exit code, or the name of the signal that ended it.
func (c *child) wait() (int, string) {
	for {
		_, status, _, err := c.sp.Wait4(c.pid, 0)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return 0, ""
		}
		return ended(status)
	}
}

// ended is the exit code of a child that ended with wait status, or the name of the signal that
// ended it.
func ended(status int) (int, string) {
	code, sig, signaled := hostos.ExitStatus(status)
	if signaled {
		return 0, builtin.SignalName(sig)
	}
	return code, ""
}

// hostDesc is the host's own descriptor of a file it gave, which a child is handed.
func hostDesc(f hostos.File) (uintptr, error) {
	if d, ok := f.(hostos.Fder); ok {
		return d.Fd(), nil
	}
	return 0, syscall.ENOSYS
}

// start starts the child through the host (hostos.Spawner) with its stdio set up: a pipe per 'pipe'
// entry (the child's end passed to it, the parent's returned), the null device for 'ignore', and
// the program's descriptor for 'inherit' and a number. The child starts in the program's working
// directory unless cwd names another. With sockets, a pipe is a socket pair where the host has
// them, as libuv's are, whose parent's end the loop polls.
func start(st *nodehost.State, so spawnOptions, sockets bool) (*child, []childPipe, error) {
	h := st.Host
	sp, ok := h.Proc.(hostos.Spawner)
	if !ok {
		return nil, nil, syscall.ENOSYS
	}
	dir, err := st.Cwd()
	if so.cwd != "" {
		dir, err = st.Abs(so.cwd)
	}
	if err != nil {
		return nil, nil, err
	}
	path, err := lookPath(h, so.file, so.env, dir)
	if err != nil {
		return nil, nil, err
	}
	argv := so.args
	if len(argv) == 0 {
		argv = []string{so.file}
	}
	files := make([]uintptr, max(len(so.stdio), 3))
	var pipes []childPipe
	var childEnds []hostos.File
	var childFds []uintptr
	closeChildFds := func() {
		for _, fd := range childFds {
			closeChildEnd(h, fd)
		}
	}
	closeAll := func() {
		for _, f := range childEnds {
			f.Close()
		}
		closeChildFds()
		for _, p := range pipes {
			p.close(h)
		}
	}
	for i := range files {
		e := stdioEntry{kind: "ignore"}
		if i < len(so.stdio) {
			e = so.stdio[i]
		}
		var f hostos.File
		switch e.kind {
		case "pipe", "overlapped":
			if sockets {
				if parent, childFd, ok := stdioPair(h, e.kind == "overlapped" || e.ipc); ok {
					pipes = append(pipes, childPipe{index: i, fd: parent, childReads: i == 0})
					childFds = append(childFds, childFd)
					files[i] = childFd
					continue
				}
			}
			p, ok := h.Proc.(hostos.Piper)
			if !ok {
				closeAll()
				return nil, nil, syscall.ENOSYS
			}
			pr, pw, err := p.Pipe(syscall.O_CLOEXEC)
			if err != nil {
				closeAll()
				return nil, nil, err
			}
			if i == 0 {
				f = pr
				pipes = append(pipes, childPipe{index: i, parent: pw, childReads: true})
			} else {
				f = pw
				pipes = append(pipes, childPipe{index: i, parent: pr})
			}
			childEnds = append(childEnds, f)
		case "wrap":
			if !wrapPasses(e.wrapType) {
				closeAll()
				return nil, nil, syscall.ENOTSUP
			}
			if e.fd < 0 {
				closeAll()
				return nil, nil, syscall.EBADF
			}
			files[i] = uintptr(e.fd)
			if i <= 2 {
				inheritBlocking(h, files[i])
			}
			continue
		case "inherit", "fd":
			d, err := st.Get(e.fd)
			if err != nil {
				closeAll()
				return nil, nil, err
			}
			f = d.File
		default: // ignore: no descriptor above 2, and the null device for 0 to 2 as libuv opens it
			if i > 2 {
				files[i] = ^uintptr(0)
				continue
			}
			flags := os.O_RDWR
			switch {
			case i == 0:
				flags = os.O_RDONLY
			case isWindows:
				flags = os.O_WRONLY
			}
			if f, err = h.FS.OpenFile(os.DevNull, flags, 0); err != nil {
				closeAll()
				return nil, nil, err
			}
			childEnds = append(childEnds, f)
		}
		if files[i], err = hostDesc(f); err != nil {
			closeAll()
			return nil, nil, err
		}
		if i <= 2 && (e.kind == "inherit" || e.kind == "fd") {
			inheritBlocking(h, files[i])
		}
	}
	// libuv gives a hidden child no console window unless one of its stdio entries is the program's.
	noWindow := so.windowsHide && isWindows && !slices.ContainsFunc(so.stdio, func(e stdioEntry) bool { return e.kind == "inherit" || e.kind == "fd" })
	pid, err := sp.Spawn(path, argv, so.env, &hostos.SpawnAttr{Dir: dir, Files: files, Setsid: so.detached && !isWindows,
		Detached: so.detached && isWindows, HideWindow: so.windowsHide, NoWindow: noWindow, Verbatim: so.verbatim && isWindows,
		Uid: so.uid, Gid: so.gid, Umask: -1})
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	for _, f := range childEnds {
		f.Close()
	}
	closeChildFds()
	return &child{pid: pid, h: h, sp: sp}, pipes, nil
}

// uvErrno is the libuv number for a spawn or kill failure.
func uvErrno(err error) int {
	_, n, _ := builtin.UVError(err)
	return n
}

// processWrap is internalBinding('process_wrap'): Process, which spawns one child and reports its
// exit through onexit(exitCode, signalCode) on the event loop.
func processWrap(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	process, err := r.NewAPIConstructor("Process", func(call js.FunctionCall) (js.Value, error) {
		var w *eventloop.AsyncWrap
		if loop := eventloop.Get(r); loop != nil {
			var err error
			if w, err = loop.NewAsyncWrap(call.This, eventloop.Provider("PROCESSWRAP")); err != nil {
				return js.Value{}, err
			}
		}
		var cmd *child
		var handle *eventloop.Handle
		untrack := func() {}
		exited := false
		killedBy := 0 // the signal of the last kill that succeeded, which killSignals reports
		fns := []struct {
			name string
			f    js.Func
		}{
			{"spawn", func(call js.FunctionCall) (js.Value, error) {
				loop := eventloop.Get(r)
				if loop == nil || w == nil {
					return js.Value{}, errors.New("child_process.spawn needs an event loop (nodejs/eventloop)")
				}
				rd := &reader{}
				so := readOptions(rd, r, call.Argument(0))
				if rd.err != nil {
					return js.Value{}, rd.err
				}
				host := nodehost.Of(r)
				c, pipes, err := start(host, so, true)
				if err != nil {
					// libuv opens the stdio streams even when the exec failed (node expects them):
					// the parent's ends of pipes whose other end closed.
					for i, e := range so.stdio {
						if st, ok := pipeStream(r, e); ok {
							if i == 0 {
								st.OpenFile(-1, nil, endedPipe{}, nil)
							} else {
								st.OpenFile(-1, endedPipe{}, nil, nil)
							}
						}
					}
					return r.ToValue(uvErrno(err))
				}
				cmd = c
				if err := call.This.Set("pid", c.pid); err != nil {
					return js.Value{}, err
				}
				for _, p := range pipes {
					st, ok := pipeStream(r, so.stdio[p.index])
					if !ok {
						p.close(host.Host)
						continue
					}
					if p.parent == nil {
						st.Open(p.fd)
						st.SetIPCPeer(c.pid)
						continue
					}
					fd := -1
					if d, err := hostDesc(p.parent); err == nil {
						fd = int(d)
					}
					if p.childReads {
						st.OpenFile(fd, nil, p.parent, p.parent)
					} else {
						st.OpenFile(fd, p.parent, nil, p.parent)
					}
				}
				handle = loop.NewHandle()
				untrack = loop.TrackHandleWrap(w, processHandle{c.pid, &exited}, func() bool { return !exited && handle.HasRef() })
				exit := func(code int, sig string) func(*js.Runtime) error {
					return func(r *js.Runtime) error {
						exited = true
						handle.Close()
						obj := w.Object()
						if !obj.IsObject() {
							return nil
						}
						onexit, err := obj.Get("onexit")
						if err != nil {
							return err
						}
						if !onexit.IsFunction() {
							return nil
						}
						var signal any
						if sig != "" {
							signal = sig
						} else if killSignals && killedBy != 0 {
							signal = builtin.SignalName(killedBy)
						}
						sv, err := r.ToValue(signal)
						if err != nil {
							return err
						}
						cv, err := r.ToValue(code)
						if err != nil {
							return err
						}
						_, err = loop.MakeCallback(w, obj, onexit, cv, sv)
						return err
					}
				}
				// The exit is fed to the end of the poll phase that learns of it. The child's
				// descriptors were closed before it could be reaped, so their ends are ready in that
				// phase too, and run first, as node runs them before the exit its SIGCHLD pipe brings:
				// a pidfd, or the kqueue's EVFILT_PROC, is ready as the child ends. A post from a
				// goroutine that waits, where the host has neither, can come in ahead.
				done := func(code int, sig string) { handle.Feed(exit(code, sig)) }
				c.watchExit(loop, done, func() {
					go func() {
						code, sig := c.wait()
						handle.Post(func(*js.Runtime) error {
							done(code, sig)
							return nil
						})
					}()
				})
				return r.ToValue(0)
			}},
			{"kill", func(call js.FunctionCall) (js.Value, error) {
				if cmd == nil || exited {
					n, _ := builtin.UVErrno("ESRCH")
					return r.ToValue(n)
				}
				sig, err := call.Argument(0).ToInteger()
				if err != nil {
					return js.Value{}, err
				}
				if err := builtin.Kill(cmd.h.Proc, cmd.pid, int(sig)); err != nil {
					return r.ToValue(killErrno(err))
				}
				killedBy = int(sig)
				return r.ToValue(0)
			}},
			{"close", func(js.FunctionCall) (js.Value, error) {
				if handle != nil {
					handle.Close()
					untrack()
				}
				if w != nil {
					w.MakeWeak()
				}
				return js.Value{}, nil
			}},
			{"ref", func(js.FunctionCall) (js.Value, error) {
				if handle != nil && !exited {
					handle.Ref()
				}
				return js.Value{}, nil
			}},
			{"unref", func(js.FunctionCall) (js.Value, error) {
				if handle != nil {
					handle.Unref()
				}
				return js.Value{}, nil
			}},
			{"hasRef", func(js.FunctionCall) (js.Value, error) {
				return r.ToValue(handle != nil && handle.HasRef())
			}},
		}
		for _, e := range fns {
			if err := goutil.SetFunc(r, call.This, e.name, e.f); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("Process", process)
}

func killErrno(err error) int {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		_, n, _ := builtin.UVError(errno)
		return n
	}
	n, _ := builtin.UVErrno("ENOSYS")
	return n
}

type prop struct {
	key string
	v   any
}

func setProps(o js.Value, props ...prop) error {
	for _, p := range props {
		if err := o.Set(p.key, p.v); err != nil {
			return err
		}
	}
	return nil
}

// spawnSyncBinding is internalBinding('spawn_sync'): spawn(options) runs the child to its end and
// returns { pid, status, signal, output, error } as node's SyncProcessRunner does, with the input,
// timeout / killSignal and maxBuffer options.
func spawnSyncBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "spawn", func(call js.FunctionCall) (js.Value, error) {
		if loop := eventloop.Get(r); loop != nil {
			loop.PrintSyncTrace()
		}
		opts := call.Argument(0)
		rd := &reader{}
		so := readOptions(rd, r, opts)
		timeout := time.Duration(0)
		if t := rd.get(opts, "timeout"); t.IsNumber() {
			if ms := rd.number(t); ms > 0 {
				timeout = time.Duration(ms * float64(time.Millisecond))
			}
		}
		killSignal := 15
		if k := rd.get(opts, "killSignal"); k.IsNumber() {
			killSignal = rd.integer(k)
		}
		maxBuffer := -1.0
		if m := rd.get(opts, "maxBuffer"); m.IsNumber() {
			if n := rd.number(m); n >= 0 {
				maxBuffer = n
			}
		}
		if rd.err != nil {
			return js.Value{}, rd.err
		}
		res, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		cmd, pipes, err := start(nodehost.Of(r), so, false)
		if err != nil {
			return res, setProps(res, prop{"error", uvErrno(err)}, prop{"status", nil}, prop{"signal", nil},
				prop{"output", nil}, prop{"pid", 0})
		}
		outputs := make([][]byte, len(so.stdio))
		var mu sync.Mutex
		var wg sync.WaitGroup
		var total float64
		failure := ""
		kill := func(why string) {
			mu.Lock()
			if failure == "" {
				failure = why
			}
			mu.Unlock()
			builtin.Kill(cmd.h.Proc, cmd.pid, killSignal)
		}
		for _, p := range pipes {
			p := p
			wg.Add(1)
			if p.childReads {
				go func() {
					defer wg.Done()
					if in := so.stdio[p.index]; in.hasIn {
						p.parent.Write(in.input)
					}
					p.parent.Close()
				}()
				continue
			}
			outputs[p.index] = []byte{}
			go func() {
				defer wg.Done()
				buf := make([]byte, 64*1024)
				for {
					n, err := p.parent.Read(buf)
					if n > 0 {
						mu.Lock()
						outputs[p.index] = append(outputs[p.index], buf[:n]...)
						total += float64(n)
						over := maxBuffer >= 0 && float64(len(outputs[p.index])) > maxBuffer
						mu.Unlock()
						if over {
							kill("ENOBUFS")
						}
					}
					if err != nil {
						break
					}
				}
				p.parent.Close()
			}()
		}
		var timer *time.Timer
		if timeout > 0 {
			timer = time.AfterFunc(timeout, func() { kill("ETIMEDOUT") })
		}
		code, sig := cmd.wait()
		wg.Wait()
		if timer != nil {
			timer.Stop()
		}
		// node's BuildResultObject: error (when there is one), status, signal, output, pid.
		mu.Lock()
		why := failure
		mu.Unlock()
		if why != "" {
			n, _ := builtin.UVErrno(why)
			if err := res.Set("error", n); err != nil {
				return js.Value{}, err
			}
		}
		if sig != "" {
			err = setProps(res, prop{"status", nil}, prop{"signal", sig})
		} else {
			err = setProps(res, prop{"status", code}, prop{"signal", nil})
		}
		if err != nil {
			return js.Value{}, err
		}
		out := make([]js.Value, len(outputs))
		for i, b := range outputs {
			if b == nil {
				out[i], err = r.ToValue(nil)
			} else {
				out[i], err = buffer.WrapBytes(r, b)
			}
			if err != nil {
				return js.Value{}, err
			}
		}
		output, err := r.NewArray(out...)
		if err != nil {
			return js.Value{}, err
		}
		if err := res.Set("output", output); err != nil {
			return js.Value{}, err
		}
		return res, res.Set("pid", cmd.pid)
	})
	return o, err
}
