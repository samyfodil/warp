package process

import (
	"encoding/binary"
	"io"
	"math"
	"runtime"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/dotenv"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/require"
)

// The process_methods binding (src/node_process_methods.cc): the natives node's bootstrap puts on
// process as they are and those per_thread.js wraps, in node's order. A native that fills an array
// takes the Float64Array its wrapper made, as node's C++ does.
const (
	nHrtime = iota
	nHrtimeBigInt
	nDebugProcess
	nAbort
	nCauseSegfault
	nChdir
	nUmask
	nMemoryUsage
	nConstrainedMemory
	nAvailableMemory
	nRss
	nCpuUsage
	nThreadCpuUsage
	nResourceUsage
	nDebugEnd
	nGetActiveRequests
	nGetActiveHandles
	nGetActiveResourcesInfo
	nKill
	nRawDebug
	nCwd
	nDlopen
	nReallyExit
	nExecve
	nUptime
	nPatchProcessObject
	nLoadEnvFile
	nSetEmitWarningSync
	numNatives
)

var nativeNames = [numNatives]string{
	"hrtime", "hrtimeBigInt", "_debugProcess", "abort", "causeSegfault", "chdir", "umask", "memoryUsage",
	"constrainedMemory", "availableMemory", "rss", "cpuUsage", "threadCpuUsage", "resourceUsage", "_debugEnd",
	"_getActiveRequests", "_getActiveHandles", "getActiveResourcesInfo", "_kill", "_rawDebug", "cwd", "dlopen",
	"reallyExit", "execve", "uptime", "patchProcessObject", "loadEnvFile", "setEmitWarningSync",
}

// natives is the binding object and its functions, made once per Runtime.
type natives struct {
	obj js.Value
	fn  [numNatives]js.Value
	// hrtime is hrtimeBuffer, the Uint32Array of 3 over 12 bytes hrtime and hrtimeBigInt fill.
	hrtime js.View
}

type procKey struct{}

func init() {
	builtin.RegisterBinding("process_methods", func(r *js.Runtime) (js.Value, error) {
		p, err := procOf(r)
		if err != nil {
			return js.Value{}, err
		}
		n, err := p.natives()
		if err != nil {
			return js.Value{}, err
		}
		return n.obj, nil
	})
}

// procOf is r's process, made first when it has none.
func procOf(r *js.Runtime) (*proc, error) {
	if p, ok := r.Data(procKey{}).(*proc); ok {
		return p, nil
	}
	if _, err := require.Require(r, ModuleName); err != nil {
		return nil, err
	}
	if p, ok := r.Data(procKey{}).(*proc); ok {
		return p, nil
	}
	return nil, r.ThrowTypeError("the process object is not available")
}

// natives is the binding, made on first use.
func (p *proc) natives() (*natives, error) {
	if p.nat != nil {
		return p.nat, nil
	}
	r := p.r
	n := &natives{}
	bodies := [numNatives]js.Func{
		nHrtime: func(js.FunctionCall) (js.Value, error) {
			n.fillHrtime()
			return js.Value{}, nil
		},
		nHrtimeBigInt: func(js.FunctionCall) (js.Value, error) {
			n.fillHrtimeBigInt()
			return js.Value{}, nil
		},
		nDebugProcess: p.debugProcess,
		nAbort:        func(js.FunctionCall) (js.Value, error) { return js.Value{}, p.abort() },
		nCauseSegfault: func(js.FunctionCall) (js.Value, error) {
			// node writes through a null pointer; the process ends by SIGSEGV, or on Windows by the
			// access violation's status.
			if isWindows {
				return js.Value{}, p.reallyExit(-1073741819)
			}
			return js.Value{}, &js.EngineError{Err: &eventloop.ExitError{Code: 128 + int(syscall.SIGSEGV), Signal: int(syscall.SIGSEGV)}}
		},
		nChdir: func(call js.FunctionCall) (js.Value, error) {
			dir := call.Argument(0)
			if !dir.IsString() {
				return js.Value{}, r.ThrowTypeError("chdir: the directory must be a string")
			}
			return js.Value{}, p.chdir(dir.String())
		},
		nUmask: func(call js.FunctionCall) (js.Value, error) {
			mask := call.Argument(0)
			if mask.IsUndefined() {
				old := p.h.Proc.Umask(0)
				p.h.Proc.Umask(old)
				return r.ToValue(old)
			}
			m, err := mask.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(p.h.Proc.Umask(int(uint32(toInt32(m)))))
		},
		nMemoryUsage: func(call js.FunctionCall) (js.Value, error) {
			rss, err := p.rss()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, p.fill(call.Argument(0), "memoryUsage", rss, float64(r.HeapSize()), float64(r.MemoryUsed()), 0, 0)
		},
		nConstrainedMemory: func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(float64(p.constrainedMemory()))
		},
		nAvailableMemory: func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(float64(p.availableMemory()))
		},
		nRss: func(js.FunctionCall) (js.Value, error) {
			rss, err := p.rss()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(rss)
		},
		nCpuUsage: func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, p.fillCPU(call.Argument(0), "cpuUsage", "uv_getrusage", rusageSelf)
		},
		nThreadCpuUsage: func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, p.fillCPU(call.Argument(0), "threadCpuUsage", "uv_getrusage_thread", rusageThread)
		},
		nResourceUsage: func(call js.FunctionCall) (js.Value, error) {
			v, err := p.resourceValues()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, p.fill(call.Argument(0), "resourceUsage", v...)
		},
		// No inspector runs in this process, so there is none to stop.
		nDebugEnd: func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil },
		nGetActiveRequests: func(js.FunctionCall) (js.Value, error) {
			if p.loop == nil {
				return r.NewArray()
			}
			reqs, err := p.loop.ActiveRequests()
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(reqs...)
		},
		nGetActiveHandles: func(js.FunctionCall) (js.Value, error) {
			if p.loop == nil {
				return r.NewArray()
			}
			handles, err := p.loop.ActiveHandles()
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(handles...)
		},
		nGetActiveResourcesInfo: func(js.FunctionCall) (js.Value, error) {
			var names []string
			if p.loop != nil {
				names = p.loop.ActiveWrapsInfo()
			}
			return r.ToValue(append([]string{}, names...))
		},
		nKill:     p.rawKill,
		nRawDebug: p.rawDebug,
		nCwd: func(js.FunctionCall) (js.Value, error) {
			wd, err := p.st.Cwd()
			if err != nil {
				return js.Value{}, builtin.UVException(r, err, "uv_cwd", "", "")
			}
			return r.ToValue(wd)
		},
		nDlopen: p.dlopen,
		nReallyExit: func(call js.FunctionCall) (js.Value, error) {
			code, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, p.reallyExit(int(int32(code)))
		},
		// The host gives a program no way to replace its process image.
		nExecve: func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, builtin.UVException(r, syscall.ENOSYS, "execve", "", "")
		},
		nUptime: func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(float64(nodehost.Hrtime()) / 1e9)
		},
		nPatchProcessObject: func(call js.FunctionCall) (js.Value, error) {
			o := call.Argument(0)
			if !o.IsObject() {
				return js.Value{}, r.ThrowTypeError("patchProcessObject: the process must be an object")
			}
			b := &builder{r: r, o: o}
			p.patchNative(b)
			return js.Value{}, b.err
		},
		nLoadEnvFile: func(call js.FunctionCall) (js.Value, error) {
			path := ".env"
			if v := call.Argument(0); !v.IsUndefined() {
				if b, ok := r.Bytes(v); ok {
					path = string(b)
				} else {
					path = v.String()
				}
			}
			return js.Value{}, p.loadEnv(path)
		},
		nSetEmitWarningSync: func(call js.FunctionCall) (js.Value, error) {
			builtin.SetEmitWarningSync(r, call.Argument(0))
			return js.Value{}, nil
		},
	}
	o, err := r.NewObject()
	if err != nil {
		return nil, err
	}
	for i, body := range bodies {
		f, err := r.NewMethod(nativeNames[i], 0, body)
		if err != nil {
			return nil, err
		}
		n.fn[i] = f.Keep()
		if err := o.Set(nativeNames[i], f); err != nil {
			return nil, err
		}
	}
	ab, err := r.NewArrayBuffer(make([]byte, 12))
	if err != nil {
		return nil, err
	}
	u32, err := r.Get("Uint32Array")
	if err != nil {
		return nil, err
	}
	buf, err := r.New(u32, ab)
	if err != nil {
		return nil, err
	}
	view, ok := r.NewView(buf)
	if !ok {
		return nil, r.ThrowTypeError("hrtimeBuffer has no view")
	}
	n.hrtime = view
	if err := o.Set("hrtimeBuffer", buf); err != nil {
		return nil, err
	}
	n.obj = o.Keep()
	p.nat = n
	return n, nil
}

// fillHrtime is the native hrtime: the monotonic clock's seconds, high and low words, and
// nanoseconds, into hrtimeBuffer.
func (n *natives) fillHrtime() {
	ns := uint64(nodehost.Hrtime())
	sec := ns / 1e9
	n.hrtime.SetUint32(0, uint32(sec>>32))
	n.hrtime.SetUint32(1, uint32(sec))
	n.hrtime.SetUint32(2, uint32(ns%1e9))
}

// fillHrtimeBigInt is the native hrtimeBigInt: the clock in nanoseconds, as hrtimeBuffer's first 8
// bytes, which per_thread.js reads as a BigUint64Array.
func (n *natives) fillHrtimeBigInt() {
	if b := n.hrtime.Bytes(); len(b) >= 8 {
		binary.NativeEndian.PutUint64(b, uint64(nodehost.Hrtime()))
	}
}

// fill writes values into the Float64Array a, which must hold them.
func (p *proc) fill(a js.Value, native string, values ...float64) error {
	b, ok := p.r.Bytes(a)
	if !ok || p.r.TypedArrayName(a) != "Float64Array" || len(b) < 8*len(values) {
		return p.r.ThrowTypeError("%s: the argument must be a Float64Array of %d elements", native, len(values))
	}
	for i, v := range values {
		binary.NativeEndian.PutUint64(b[8*i:], math.Float64bits(v))
	}
	return nil
}

// fillCPU is the native cpuUsage or threadCpuUsage: user and system CPU time in microseconds into a.
// The thread is the OS thread running the call.
func (p *proc) fillCPU(a js.Value, native, syscallName string, who int) error {
	ru, err := p.getrusage(syscallName, who)
	if err != nil {
		return err
	}
	return p.fill(a, native, float64(ru.Utime.Microseconds()), float64(ru.Stime.Microseconds()))
}

// resourceValues are the native resourceUsage's 16 values, in resourceUsage()'s order.
func (p *proc) resourceValues() ([]float64, error) {
	ru, err := p.getrusage("uv_getrusage", rusageSelf)
	if err != nil {
		return nil, err
	}
	maxRSS := ru.Maxrss
	if runtime.GOOS == "darwin" { // bytes there; libuv reports kilobytes
		maxRSS /= 1024
	}
	return []float64{float64(ru.Utime.Microseconds()), float64(ru.Stime.Microseconds()), float64(maxRSS), float64(ru.Ixrss),
		float64(ru.Idrss), float64(ru.Isrss), float64(ru.Minflt), float64(ru.Majflt), float64(ru.Nswap),
		float64(ru.Inblock), float64(ru.Oublock), float64(ru.Msgsnd), float64(ru.Msgrcv), float64(ru.Nsignals),
		float64(ru.Nvcsw), float64(ru.Nivcsw)}, nil
}

const (
	rusageSelf   = 0
	rusageThread = 1
)

func (p *proc) getrusage(syscallName string, who int) (hostos.Rusage, error) {
	ru, err := p.rusage(who)
	if err != nil {
		return hostos.Rusage{}, builtin.UVException(p.r, err, syscallName, "", "")
	}
	return ru, nil
}

// rusage is uv_getrusage, or uv_getrusage_thread for rusageThread, which is Linux's.
func (p *proc) rusage(who int) (hostos.Rusage, error) {
	l, ok := p.h.Proc.(hostos.ResourceUser)
	if !ok || who == rusageThread && runtime.GOOS != "linux" {
		return hostos.Rusage{}, syscall.ENOSYS
	}
	ru, err := l.Getrusage(who)
	if err != nil {
		return hostos.Rusage{}, err
	}
	if runtime.GOOS == "windows" {
		// libuv reads each time through FileTimeToSystemTime: whole milliseconds, within a day.
		ru.Utime = (ru.Utime % (24 * time.Hour)).Truncate(time.Millisecond)
		ru.Stime = (ru.Stime % (24 * time.Hour)).Truncate(time.Millisecond)
	}
	return ru, nil
}

func (p *proc) rss() (float64, error) {
	rm, ok := p.h.Proc.(hostos.ResidentMemory)
	if !ok {
		return 0, builtin.UVException(p.r, syscall.ENOSYS, "uv_resident_set_memory", "", "")
	}
	n, err := rm.ResidentMemory()
	if err != nil {
		return 0, builtin.UVException(p.r, err, "uv_resident_set_memory", "", "")
	}
	return float64(n), nil
}

// loadEnv is the native loadEnvFile: the variables of the .env file at path that the environment
// does not have yet, set in key order.
func (p *proc) loadEnv(path string) error {
	r := p.r
	full, err := p.st.Abs(path)
	if err != nil {
		full = path
	}
	f, err := p.h.FS.Open(full)
	if err != nil {
		return builtin.UVException(r, syscall.ENOENT, "open", p.st.ErrorPath(path), "")
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "Contents of '"+path+"' should be a valid string."))
	}
	for _, e := range dotenv.Parse(string(data)) {
		if _, set := envValue(p.h.Env, e.Key); !set {
			if err := p.h.Env.Setenv(e.Key, e.Value); err != nil {
				return err
			}
		}
	}
	return nil
}
