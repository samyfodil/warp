package process

import (
	"io"
	"math"
	"math/big"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/dotenv"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/warning"
)

// methods are the methods node's bootstrap puts on process for every thread, in its order:
// lib/internal/bootstrap/node.js over the process_methods binding and per_thread.js's wrappers.
func (p *proc) methods(b *builder) {
	r := p.r
	b.method("dlopen", "dlopen", 0, p.dlopen)
	b.method("uptime", "uptime", 0, func(js.FunctionCall) (js.Value, error) {
		return r.ToValue(float64(nodehost.Hrtime()) / 1e9)
	})
	b.method("_getActiveRequests", "_getActiveRequests", 0, func(js.FunctionCall) (js.Value, error) {
		if p.loop == nil {
			return r.NewArray()
		}
		reqs, err := p.loop.ActiveRequests()
		if err != nil {
			return js.Value{}, err
		}
		return r.NewArray(reqs...)
	})
	b.method("_getActiveHandles", "_getActiveHandles", 0, func(js.FunctionCall) (js.Value, error) {
		if p.loop == nil {
			return r.NewArray()
		}
		handles, err := p.loop.ActiveHandles()
		if err != nil {
			return js.Value{}, err
		}
		return r.NewArray(handles...)
	})
	b.method("getActiveResourcesInfo", "getActiveResourcesInfo", 0, func(js.FunctionCall) (js.Value, error) {
		var names []string
		if p.loop != nil {
			var err error
			if names, err = p.loop.ActiveResourcesInfo(); err != nil {
				return js.Value{}, err
			}
		}
		return r.ToValue(append([]string{}, names...))
	})
	b.method("reallyExit", "reallyExit", 0, func(call js.FunctionCall) (js.Value, error) {
		code, err := call.Argument(0).ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, p.reallyExit(int(int32(code)))
	})
	b.method("_kill", "_kill", 0, p.rawKill)
	b.jsMethod("loadEnvFile", "loadEnvFile", 0, p.loadEnvFile)
	b.jsMethod("_rawDebug", "_rawDebug", 0, p.rawDebug)
	b.jsMethod("cpuUsage", "cpuUsage", 1, func(call js.FunctionCall) (js.Value, error) {
		return p.cpuUsage(call.Argument(0), "uv_getrusage", rusageSelf)
	})
	b.jsMethod("threadCpuUsage", "threadCpuUsage", 1, func(call js.FunctionCall) (js.Value, error) {
		return p.cpuUsage(call.Argument(0), "uv_getrusage_thread", rusageThread)
	})
	b.jsMethod("resourceUsage", "resourceUsage", 0, p.resourceUsage)
	memoryUsage := b.jsMethod("memoryUsage", "memoryUsage", 0, p.memoryUsage)
	if b.err == nil {
		b.err = memoryUsage.Set("rss", b.fn("rss", 0, func(js.FunctionCall) (js.Value, error) {
			n, err := p.rss()
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		}))
	}
	b.method("constrainedMemory", "constrainedMemory", 0, func(js.FunctionCall) (js.Value, error) {
		return r.ToValue(float64(p.constrainedMemory()))
	})
	b.method("availableMemory", "availableMemory", 0, func(js.FunctionCall) (js.Value, error) {
		return r.ToValue(float64(p.availableMemory()))
	})
	b.jsMethod("kill", "kill", 2, p.killMethod)
	b.jsMethod("exit", "exit", 1, p.exitMethod)
	b.jsMethod("execve", "execve", 3, p.execve)
	b.jsMethod("ref", "ref", 1, func(call js.FunctionCall) (js.Value, error) { return p.refable(call.Argument(0), "ref") })
	b.jsMethod("unref", "unref", 1, func(call js.FunctionCall) (js.Value, error) { return p.refable(call.Argument(0), "unref") })
	var finalization js.Value
	b.accessor("finalization", func(js.FunctionCall) (js.Value, error) {
		if finalization.IsUndefined() {
			f, err := newFinalization(r, p.o)
			if err != nil {
				return js.Value{}, err
			}
			finalization = f
		}
		return finalization, nil
	}, func(call js.FunctionCall) (js.Value, error) {
		finalization = call.Argument(0)
		return js.Value{}, nil
	}, true, true)
	hrtime := b.jsMethod("hrtime", "hrtime", 1, p.hrtime)
	if b.err == nil {
		b.err = hrtime.Set("bigint", b.jsFn("hrtimeBigInt", 0, func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(new(big.Int).SetUint64(uint64(nodehost.Hrtime())))
		}))
	}
	b.jsMethod("openStdin", "", 0, func(js.FunctionCall) (js.Value, error) {
		stdin, err := p.o.Get("stdin")
		if err != nil {
			return js.Value{}, err
		}
		resume, err := stdin.Get("resume")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := r.Call(resume, stdin); err != nil {
			return js.Value{}, err
		}
		return stdin, nil
	})
}

// dlopen is process.dlopen(module, filename[, flags]), which loads a native addon. Warp runs no
// native code: the arguments are checked as node checks them, then the load fails as a dlopen that
// cannot load the file does.
func (p *proc) dlopen(call js.FunctionCall) (js.Value, error) {
	r := p.r
	if len(call.Arguments) < 2 {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_MISSING_ARGS", "process.dlopen needs at least 2 arguments"))
	}
	if len(call.Arguments) > 2 {
		if _, err := call.Argument(2).ToInteger(); err != nil {
			return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "flag argument must be an integer."))
		}
	}
	module := call.Argument(0)
	if module.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot convert undefined or null to object")
	}
	exports, err := goGet(r, module, "exports")
	if err != nil {
		return js.Value{}, err
	}
	if exports.IsNullish() {
		return js.Value{}, r.ThrowTypeError("Cannot convert undefined or null to object")
	}
	filename, err := call.Argument(1).ToString()
	if err != nil {
		return js.Value{}, err
	}
	ex, err := errors.NewNativeError(r, "Error", "ERR_DLOPEN_FAILED", filename+": warp cannot load native addons")
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.Throw(ex)
}

// rawKill is process._kill(pid, sig): 0, or the negative libuv error number. Like node's, it signals
// through the system, this process included.
func (p *proc) rawKill(call js.FunctionCall) (js.Value, error) {
	r := p.r
	if len(call.Arguments) < 2 {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_MISSING_ARGS", "Bad argument."))
	}
	pid, err := call.Argument(0).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	sig, err := call.Argument(1).ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	if err := p.kill(int(toInt32(pid)), int(toInt32(sig))); err != nil {
		_, errno, _ := builtin.UVError(err)
		return r.ToValue(errno)
	}
	return r.ToValue(0)
}

func (p *proc) kill(pid, sig int) error { return builtin.Kill(p.h.Proc, pid, sig) }

// reallyExit ends the process with code. Without a loop it ends the script Run is running,
// uncatchably, as node ends.
func (p *proc) reallyExit(code int) error {
	if p.loop != nil {
		return p.loop.ReallyExit(code)
	}
	return &js.EngineError{Err: &eventloop.ExitError{Code: code}}
}

// killMethod is process.kill(pid[, signal]): signal (SIGTERM when falsy) by number or name.
func (p *proc) killMethod(call js.FunctionCall) (js.Value, error) {
	r := p.r
	pid, sig := call.Argument(0), call.Argument(1)
	if !isInt32Loose(pid) {
		return js.Value{}, errors.ArgType(r, "pid", []string{"number"}, pid)
	}
	kill, err := p.o.Get("_kill")
	if err != nil {
		return js.Value{}, err
	}
	var res js.Value
	if isInt32Strict(sig) {
		if res, err = r.Call(kill, p.o, pid, sig); err != nil {
			return js.Value{}, err
		}
	} else {
		name := "SIGTERM"
		if sig.ToBoolean() {
			s, err := sig.ToString()
			if err != nil {
				return js.Value{}, err
			}
			name = s
		}
		n, ok := builtin.SignalNumber(name)
		if !ok {
			return js.Value{}, errors.Coded(r, "TypeError", "ERR_UNKNOWN_SIGNAL", "Unknown signal: "+name)
		}
		num, err := r.ToValue(n)
		if err != nil {
			return js.Value{}, err
		}
		if res, err = r.Call(kill, p.o, pid, num); err != nil {
			return js.Value{}, err
		}
	}
	if res.ToBoolean() {
		errs, err := builtin.Require(r, "internal/errors")
		if err != nil {
			return js.Value{}, err
		}
		ctor, err := errs.Get("ErrnoException")
		if err != nil {
			return js.Value{}, err
		}
		syscallName, err := r.ToValue("kill")
		if err != nil {
			return js.Value{}, err
		}
		e, err := r.New(ctor, res, syscallName)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.Throw(e)
	}
	return r.ToValue(true)
}

// isInt32Loose is `v == (v | 0)`.
func isInt32Loose(v js.Value) bool {
	if v.IsNullish() || v.IsSymbol() || v.IsObject() || v.IsBigInt() {
		return false
	}
	n, err := v.ToNumber()
	return err == nil && n == float64(toInt32(n))
}

// isInt32Strict is `v === (v | 0)`.
func isInt32Strict(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	n, err := v.ToNumber()
	return err == nil && n == float64(toInt32(n))
}

// toInt32 is ToInt32.
func toInt32(n float64) int32 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return int32(uint32(int64(math.Trunc(math.Mod(n, 1<<32)))))
}

// exitMethod is process.exit([code]).
func (p *proc) exitMethod(call js.FunctionCall) (js.Value, error) {
	r := p.r
	o := p.o
	if len(call.Arguments) != 0 {
		if err := o.Set("exitCode", call.Argument(0)); err != nil {
			return js.Value{}, err
		}
	}
	code := func() (js.Value, error) {
		c, err := o.Get("exitCode")
		if err != nil || c.ToBoolean() {
			return c, err
		}
		return r.ToValue(0)
	}
	exiting, err := o.Get("_exiting")
	if err != nil {
		return js.Value{}, err
	}
	if !exiting.ToBoolean() {
		if err := o.Set("_exiting", true); err != nil {
			return js.Value{}, err
		}
		c, err := code()
		if err != nil {
			return js.Value{}, err
		}
		emit, err := o.Get("emit")
		if err != nil {
			return js.Value{}, err
		}
		event, err := r.ToValue("exit")
		if err != nil {
			return js.Value{}, err
		}
		if _, err := r.Call(emit, o, event, c); err != nil {
			return js.Value{}, err
		}
	}
	c, err := code()
	if err != nil {
		return js.Value{}, err
	}
	reallyExit, err := o.Get("reallyExit")
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(reallyExit, o, c)
}

// execve is process.execve(execPath[, args[, env]]): checked as node checks it; the host gives a
// program no way to replace its process image, so the call itself fails with ENOSYS.
func (p *proc) execve(call js.FunctionCall) (js.Value, error) {
	r := p.r
	if err := warning.Experimental(r, "process.execve"); err != nil {
		return js.Value{}, err
	}
	if runtime.GOOS == "windows" {
		return js.Value{}, errors.Coded(r, "TypeError", "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM",
			"The feature process.execve is unavailable on the current platform, which is being used to run Node.js")
	}
	execPath, args, env := call.Argument(0), call.Argument(1), call.Argument(2)
	if err := errors.ValidateString(r, execPath, "execPath"); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateArray(r, args, "args", 0); err != nil {
		return js.Value{}, err
	}
	items, err := r.Iterate(args)
	if err != nil {
		return js.Value{}, err
	}
	for i, a := range items {
		if !a.IsString() || strings.ContainsRune(a.String(), 0) {
			return js.Value{}, errors.ArgValue(r, "args["+strconv.Itoa(i)+"]", a, "must be a string without null bytes")
		}
	}
	if !env.IsUndefined() {
		if err := errors.ValidateObject(r, env, "env", 0); err != nil {
			return js.Value{}, err
		}
		keys, err := env.Keys()
		if err != nil {
			return js.Value{}, err
		}
		for _, k := range keys {
			v, err := env.Get(k)
			if err != nil {
				return js.Value{}, err
			}
			if !v.IsString() || strings.ContainsRune(k, 0) || strings.ContainsRune(v.String(), 0) {
				return js.Value{}, errors.ArgValue(r, "env", env, "must be an object with string keys and values without null bytes")
			}
		}
	}
	return js.Value{}, builtin.UVException(r, syscall.ENOSYS, "execve", "", "")
}

// refable is process.ref(obj) / process.unref(obj): obj's Symbol.for('nodejs.ref') (or
// 'nodejs.unref') method, else its ref (unref) method, when it has one.
func (p *proc) refable(v js.Value, which string) (js.Value, error) {
	r := p.r
	if !v.ToBoolean() {
		return js.Value{}, nil
	}
	symbolCtor, err := r.Get("Symbol")
	if err != nil {
		return js.Value{}, err
	}
	forFn, err := symbolCtor.Get("for")
	if err != nil {
		return js.Value{}, err
	}
	key, err := r.ToValue("nodejs." + which)
	if err != nil {
		return js.Value{}, err
	}
	sym, err := r.Call(forFn, symbolCtor, key)
	if err != nil {
		return js.Value{}, err
	}
	m, err := v.GetKey(sym)
	if err != nil {
		return js.Value{}, err
	}
	if !m.IsFunction() {
		if m, err = goGet(r, v, which); err != nil {
			return js.Value{}, err
		}
		if !m.IsFunction() {
			return js.Value{}, nil
		}
	}
	_, err = r.Call(m, v)
	return js.Value{}, err
}

// hrtime is process.hrtime([time]): [seconds, nanoseconds], since time when given.
func (p *proc) hrtime(call js.FunctionCall) (js.Value, error) {
	r := p.r
	ns := uint64(nodehost.Hrtime())
	sec, nsec := float64(ns/1e9), float64(ns%1e9)
	if t := call.Argument(0); !t.IsUndefined() {
		if err := errors.ValidateArray(r, t, "time", 0); err != nil {
			return js.Value{}, err
		}
		n, err := goGet(r, t, "length")
		if err != nil {
			return js.Value{}, err
		}
		if l, _ := n.ToNumber(); l != 2 {
			return js.Value{}, errors.OutOfRange(r, "time", "2", n, false)
		}
		prevSec, err := t.GetIndex(0)
		if err != nil {
			return js.Value{}, err
		}
		prevNsec, err := t.GetIndex(1)
		if err != nil {
			return js.Value{}, err
		}
		ps, err := prevSec.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		pn, err := prevNsec.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		sec -= ps
		nsec -= pn
		if nsec < 0 {
			sec--
			nsec += 1e9
		}
	}
	return r.NewArray(r.Number(sec), r.Number(nsec))
}

const (
	rusageSelf   = 0
	rusageThread = 1
)

func (p *proc) getrusage(syscallName string, who int) (hostos.Rusage, error) {
	l, ok := p.h.Proc.(hostos.ResourceUser)
	if !ok || who == rusageThread && runtime.GOOS != "linux" {
		return hostos.Rusage{}, builtin.UVException(p.r, syscall.ENOSYS, syscallName, "", "")
	}
	ru, err := l.Getrusage(who)
	if err != nil {
		return hostos.Rusage{}, builtin.UVException(p.r, err, syscallName, "", "")
	}
	if runtime.GOOS == "windows" {
		// libuv reads each time through FileTimeToSystemTime: whole milliseconds, within a day.
		ru.Utime = (ru.Utime % (24 * time.Hour)).Truncate(time.Millisecond)
		ru.Stime = (ru.Stime % (24 * time.Hour)).Truncate(time.Millisecond)
	}
	return ru, nil
}

// cpuUsage is process.cpuUsage([previousValue]) and threadCpuUsage: user and system CPU time in
// microseconds, since previousValue when given. The thread is the OS thread running the call.
func (p *proc) cpuUsage(prev js.Value, syscallName string, who int) (js.Value, error) {
	r := p.r
	var pu, ps float64
	if prev.ToBoolean() {
		check := func(field string, first bool) (float64, error) {
			v, err := goGet(r, prev, field)
			if err != nil {
				return 0, err
			}
			n, _ := v.ToNumber()
			if v.IsNumber() && n <= 9007199254740991 && n >= 0 {
				return n, nil
			}
			if first {
				if err := errors.ValidateObject(r, prev, "prevValue", 0); err != nil {
					return 0, err
				}
			}
			if err := errors.ValidateNumber(r, v, "prevValue."+field, nil, nil); err != nil {
				return 0, err
			}
			return 0, errors.ArgValueRange(r, "prevValue."+field, v, "")
		}
		var err error
		if pu, err = check("user", true); err != nil {
			return js.Value{}, err
		}
		if ps, err = check("system", false); err != nil {
			return js.Value{}, err
		}
	}
	ru, err := p.getrusage(syscallName, who)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("user", float64(ru.Utime.Microseconds())-pu); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("system", float64(ru.Stime.Microseconds())-ps)
}

// resourceUsage is process.resourceUsage(): the process's getrusage(2), maxRSS in kilobytes.
func (p *proc) resourceUsage(js.FunctionCall) (js.Value, error) {
	ru, err := p.getrusage("uv_getrusage", rusageSelf)
	if err != nil {
		return js.Value{}, err
	}
	maxRSS := ru.Maxrss
	if runtime.GOOS == "darwin" { // bytes there; libuv reports kilobytes
		maxRSS /= 1024
	}
	o, err := p.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v float64
	}{
		{"userCPUTime", float64(ru.Utime.Microseconds())}, {"systemCPUTime", float64(ru.Stime.Microseconds())},
		{"maxRSS", float64(maxRSS)}, {"sharedMemorySize", float64(ru.Ixrss)}, {"unsharedDataSize", float64(ru.Idrss)},
		{"unsharedStackSize", float64(ru.Isrss)}, {"minorPageFault", float64(ru.Minflt)}, {"majorPageFault", float64(ru.Majflt)},
		{"swappedOut", float64(ru.Nswap)}, {"fsRead", float64(ru.Inblock)}, {"fsWrite", float64(ru.Oublock)},
		{"ipcSent", float64(ru.Msgsnd)}, {"ipcReceived", float64(ru.Msgrcv)}, {"signalsCount", float64(ru.Nsignals)},
		{"voluntaryContextSwitches", float64(ru.Nvcsw)}, {"involuntaryContextSwitches", float64(ru.Nivcsw)},
	} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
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

// memoryUsage is process.memoryUsage(): the resident set from the host, the heap's extent and live
// bytes from the engine. ArrayBuffers live in the heap, so nothing is external to it.
func (p *proc) memoryUsage(js.FunctionCall) (js.Value, error) {
	r := p.r
	n, err := p.rss()
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"rss", n}, {"heapTotal", r.HeapSize()}, {"heapUsed", r.MemoryUsed()}, {"external", 0}, {"arrayBuffers", 0}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// loadEnvFile is process.loadEnvFile([path]): the variables of the .env file at path (.env when
// none) that the environment does not have yet, set in key order.
func (p *proc) loadEnvFile(call js.FunctionCall) (js.Value, error) {
	r := p.r
	path := ".env"
	if v := call.Argument(0); !v.IsNullish() {
		fsUtils, err := builtin.Require(r, "internal/fs/utils")
		if err != nil {
			return js.Value{}, err
		}
		validate, err := fsUtils.Get("getValidatedPath")
		if err != nil {
			return js.Value{}, err
		}
		vp, err := r.Call(validate, js.Value{}, v)
		if err != nil {
			return js.Value{}, err
		}
		if b, ok := r.Bytes(vp); ok {
			path = string(b)
		} else {
			path = vp.String()
		}
	}
	full, err := p.st.Abs(path)
	if err != nil {
		full = path
	}
	f, err := p.h.FS.Open(full)
	if err != nil {
		return js.Value{}, builtin.UVException(r, syscall.ENOENT, "open", p.st.ErrorPath(path), "")
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_INVALID_ARG_TYPE", "Contents of '"+path+"' should be a valid string."))
	}
	for _, e := range dotenv.Parse(string(data)) {
		if _, set := envValue(p.h.Env, e.Key); !set {
			if err := p.h.Env.Setenv(e.Key, e.Value); err != nil {
				return js.Value{}, err
			}
		}
	}
	return js.Value{}, nil
}

// constrainedMemory is libuv's uv_get_constrained_memory: the cgroup memory limit on Linux (the
// lower of the high and max limits, UINT64_MAX for none), 0 where it cannot be known.
func (p *proc) constrainedMemory() uint64 {
	if runtime.GOOS != "linux" {
		return 0
	}
	buf, ok := p.slurp("/proc/self/cgroup")
	if !ok {
		return 0
	}
	return p.cgroupConstrained(buf)
}

// availableMemory is uv_get_available_memory: what the cgroup limit leaves, or the system's free
// memory when there is no limit.
func (p *proc) availableMemory() uint64 {
	free := func() uint64 {
		if si, ok := p.h.Proc.(hostos.SysInfo); ok {
			return si.FreeMem()
		}
		return 0
	}
	if runtime.GOOS != "linux" {
		return free()
	}
	buf, ok := p.slurp("/proc/self/cgroup")
	if !ok {
		return 0
	}
	constrained := p.cgroupConstrained(buf)
	if constrained == 0 {
		return free()
	}
	if si, ok := p.h.Proc.(hostos.SysInfo); ok && constrained > si.TotalMem() {
		return free()
	}
	var current uint64
	if strings.HasPrefix(buf, "0::/") {
		current = p.readUint64("/sys/fs/cgroup/" + cgroup2Path(buf) + "/memory.current")
	} else {
		current = p.cgroup1Current(buf)
	}
	if constrained < current {
		return 0
	}
	return constrained - current
}

func (p *proc) slurp(name string) (string, bool) {
	f, err := p.h.FS.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1023))
	return string(b), err == nil
}

// readUint64 is libuv's uv__read_uint64: the number in the file, UINT64_MAX for "max", 0 when it
// cannot be read.
func (p *proc) readUint64(name string) uint64 {
	s, ok := p.slurp(name)
	if !ok {
		return 0
	}
	digits := 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	if digits > 0 {
		n, err := strconv.ParseUint(s[:digits], 10, 64)
		if err == nil {
			return n
		}
	}
	if s == "max\n" {
		return math.MaxUint64
	}
	return 0
}

func cgroup2Path(buf string) string {
	rest := buf[len("0::/"):]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// cgroup1Memory is the memory controller's mount path in a cgroup1 /proc/self/cgroup.
func cgroup1Memory(buf string) (string, bool) {
	for _, line := range strings.Split(buf, "\n") {
		if i := strings.Index(line, ":memory:/"); i >= 0 {
			return line[i+len(":memory:/"):], true
		}
	}
	return "", false
}

func (p *proc) cgroupConstrained(buf string) uint64 {
	var high, max uint64
	if strings.HasPrefix(buf, "0::/") {
		dir := "/sys/fs/cgroup/" + cgroup2Path(buf)
		max = p.readUint64(dir + "/memory.max")
		high = p.readUint64(dir + "/memory.high")
	} else {
		found := false
		if path, ok := cgroup1Memory(buf); ok {
			high = p.readUint64("/sys/fs/cgroup/memory/" + path + "/memory.soft_limit_in_bytes")
			max = p.readUint64("/sys/fs/cgroup/memory/" + path + "/memory.limit_in_bytes")
			found = high != 0 && max != 0
		}
		if !found {
			high = p.readUint64("/sys/fs/cgroup/memory/memory.soft_limit_in_bytes")
			max = p.readUint64("/sys/fs/cgroup/memory/memory.limit_in_bytes")
		}
		pageSize := uint64(4096)
		if l, ok := p.h.Proc.(hostos.Limiter); ok {
			pageSize = uint64(l.Getpagesize())
		}
		cgroup1Max := uint64(math.MaxInt64) &^ (pageSize - 1)
		if high == cgroup1Max {
			high = math.MaxUint64
		}
		if max == cgroup1Max {
			max = math.MaxUint64
		}
	}
	if high == 0 || max == 0 {
		return 0
	}
	return min(high, max)
}

func (p *proc) cgroup1Current(buf string) uint64 {
	if path, ok := cgroup1Memory(buf); ok {
		if n := p.readUint64("/sys/fs/cgroup/memory/" + path + "/memory.usage_in_bytes"); n != 0 {
			return n
		}
	}
	return p.readUint64("/sys/fs/cgroup/memory/memory.usage_in_bytes")
}
