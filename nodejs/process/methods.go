package process

import (
	"io"
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// methods are the methods node's bootstrap puts on process for every thread, in its order
// (lib/internal/bootstrap/node.js): the process_methods binding's functions as they are, and
// internal/process/per_thread's wrappers over them.
func (p *proc) methods(b *builder) {
	r := p.r
	if b.err != nil {
		return
	}
	n, err := p.natives()
	if err != nil {
		b.err = err
		return
	}
	t, err := newPerThread(p, n)
	if err != nil {
		b.err = err
		return
	}
	p.pt = t
	for _, i := range []int{nDlopen, nUptime, nGetActiveRequests, nGetActiveHandles} {
		b.set(nativeNames[i], n.fn[i])
	}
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
	b.set("reallyExit", n.fn[nReallyExit])
	b.set("_kill", n.fn[nKill])
	w, err := t.wrap(js.Value{}, n.obj)
	if err != nil {
		b.err = err
		return
	}
	for _, i := range []int{wLoadEnvFile, wRawDebug, wCpuUsage, wThreadCpuUsage, wResourceUsage, wMemoryUsage} {
		b.set(wrappedNames[i], w[i])
	}
	b.set("constrainedMemory", n.fn[nConstrainedMemory])
	b.set("availableMemory", n.fn[nAvailableMemory])
	for _, i := range []int{wKill, wExit, wExecve} {
		b.set(wrappedNames[i], w[i])
	}
	b.set("ref", t.ref)
	b.set("unref", t.unref)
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
	b.set("hrtime", t.hrtime)
	if b.err == nil {
		b.err = t.hrtime.Set("bigint", t.hrtimeBigInt)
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

// toInt32 is ToInt32.
func toInt32(n float64) int32 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return int32(uint32(int64(math.Trunc(math.Mod(n, 1<<32)))))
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
