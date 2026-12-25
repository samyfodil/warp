package process

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/process/per_thread (lib/internal/process/per_thread.js): process.hrtime, ref and unref,
// and wrapProcessMethods, whose wrappers over the process_methods binding node's bootstrap makes
// process's _rawDebug, cpuUsage, threadCpuUsage, resourceUsage, memoryUsage, kill, exit, execve and
// loadEnvFile. Each runs in node's frame, at the line and column of every operation that can run
// code or throw. A wrapper whose binding function is the native one computes in Go what the native
// would have filled its array with.

func init() { builtin.RegisterInternal("internal/process/per_thread", loadPerThread) }

// perThread is the module's state in a Runtime, made with the process object.
type perThread struct {
	r *js.Runtime
	p *proc
	n *natives
	l *goutil.Lib
	f *goutil.Frames

	hrtime, hrtimeBigInt, ref, unref js.Value
	wrapFn, toggleFn, buildFlagsFn   js.Value

	// What the module takes as it loads, read on first use.
	taken                                        bool
	float64Array, objectEntries, symbolFor       js.Value
	setCtor, setValues, setEntries, reflectApply js.Value
	arrayForEach, arrayIncludes                  js.Value
	safeArrayIterator, kInternal                 js.Value
	errnoException, signals, getValidatedPath    js.Value
	execveChannel, traceHook                     js.Value
	refKeys, unrefKeys                           [2]js.Value

	wrapT                   [numWrapped]*js.FunctionTemplate
	flagsT                  [numFlagsMethods]*js.FunctionTemplate
	flagsCtorT, flagsArrowT *js.FunctionTemplate
	big                     big.Int
}

type perThreadKey struct{}

// The functions wrapProcessMethods makes, in the order of its returned object.
const (
	wRawDebug = iota
	wCpuUsage
	wThreadCpuUsage
	wResourceUsage
	wMemoryUsage
	wKill
	wExit
	wExecve
	wLoadEnvFile
	numWrapped
)

var wrappedNames = [numWrapped]string{"_rawDebug", "cpuUsage", "threadCpuUsage", "resourceUsage", "memoryUsage",
	"kill", "exit", "execve", "loadEnvFile"}

// newPerThread makes the module's state and the functions process takes from it.
func newPerThread(p *proc, n *natives) (*perThread, error) {
	r := p.r
	t := &perThread{r: r, p: p, n: n, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/process/per_thread")}
	if err := t.l.Functions(
		goutil.Declare(&t.hrtime, "hrtime", 1, t.hrtimeJS),
		goutil.Declare(&t.hrtimeBigInt, "hrtimeBigInt", 0, t.hrtimeBigIntJS),
		goutil.Declare(&t.ref, "ref", 1, func(c js.FunctionCall) (js.Value, error) { return t.refable(c, t.ref, &t.refKeys, "ref", 531, 532) }),
		goutil.Declare(&t.unref, "unref", 1, func(c js.FunctionCall) (js.Value, error) {
			return t.refable(c, t.unref, &t.unrefKeys, "unref", 536, 539)
		}),
		goutil.Declare(&t.wrapFn, "wrapProcessMethods", 1, func(c js.FunctionCall) (js.Value, error) {
			fns, err := t.wrap(c.This, c.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			kv := make([]any, 0, 2*numWrapped)
			for i, f := range fns {
				kv = append(kv, wrappedNames[i], f)
			}
			return t.l.Scope(kv...)
		}),
		goutil.Declare(&t.toggleFn, "toggleTraceCategoryState", 1, t.toggleJS),
		goutil.Declare(&t.buildFlagsFn, "buildAllowedFlags", 0, t.buildFlags),
	); err != nil {
		return nil, err
	}
	r.SetData(perThreadKey{}, t)
	return t, nil
}

// loadPerThread is the module's exports, in node's order.
func loadPerThread(r *js.Runtime, module js.Value) error {
	p, err := procOf(r)
	if err != nil {
		return err
	}
	t, ok := r.Data(perThreadKey{}).(*perThread)
	if !ok {
		return r.ThrowTypeError("internal/process/per_thread: the process object has no methods yet")
	}
	var plat [3]js.Value
	for i, k := range []string{"arch", "platform", "version"} {
		if plat[i], err = t.l.Get(p.o, k); err != nil {
			return err
		}
	}
	exports, err := t.l.Scope("toggleTraceCategoryState", t.toggleFn, "buildAllowedFlags", t.buildFlagsFn,
		"wrapProcessMethods", t.wrapFn, "hrtime", t.hrtime, "hrtimeBigInt", t.hrtimeBigInt, "arch", plat[0],
		"platform", plat[1], "version", plat[2], "ref", t.ref, "unref", t.unref)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// take reads the primordials the module takes as it loads.
func (t *perThread) take() error {
	if t.taken {
		return nil
	}
	if err := builtin.Take(t.r, t.l,
		builtin.Prim(&t.arrayForEach, "ArrayPrototypeForEach"), builtin.Prim(&t.arrayIncludes, "ArrayPrototypeIncludes"),
		builtin.Prim(&t.float64Array, "Float64Array"), builtin.Prim(&t.objectEntries, "ObjectEntries"),
		builtin.Prim(&t.reflectApply, "ReflectApply"), builtin.Prim(&t.safeArrayIterator, "SafeArrayIterator"),
		builtin.Prim(&t.setCtor, "Set"), builtin.Prim(&t.setEntries, "SetPrototypeEntries"),
		builtin.Prim(&t.setValues, "SetPrototypeValues"), builtin.Prim(&t.symbolFor, "SymbolFor"),
	); err != nil {
		return err
	}
	k, err := t.r.NewSymbol("internal properties")
	if err != nil {
		return err
	}
	t.kInternal = k.Keep()
	t.taken = true
	return nil
}

// takeKill reads what kill needs: internal/errors' ErrnoException and the constants binding's
// signals. Process's own kill is made while process is, before internal/errors can load.
func (t *perThread) takeKill() error {
	if t.signals.IsObject() {
		return nil
	}
	return builtin.Take(t.r, t.l, builtin.Imp("internal/errors", &t.errnoException, "ErrnoException"),
		builtin.Bind("constants", &t.signals, "os", "signals"))
}

// isNative reports whether o's own data property name is the binding's native i, which a call can
// then skip.
func (t *perThread) isNative(o js.Value, name string, i int) bool {
	if !o.IsObject() {
		return false
	}
	v, isData, found, err := o.OwnDataProperty(t.l.Key(name))
	return err == nil && found && isData && v.IsFunction() && v.StrictEquals(t.n.fn[i])
}

// hrPair is [seconds, nanoseconds] as hrtimeBuffer holds them.
func (t *perThread) hrPair() (sec, nsec float64) {
	v := &t.n.hrtime
	return float64(v.Uint32(0))*0x100000000 + float64(v.Uint32(1)), float64(v.Uint32(2))
}

// callBinding is binding.name() at line:col: the native's work in place when it is the native.
func (t *perThread) callBinding(x *goutil.Run, line, col int, name string, i int, fill func()) {
	fn := x.Get(line, col, t.n.obj, name)
	if x.Err != nil {
		return
	}
	if fn.StrictEquals(t.n.fn[i]) {
		fill()
		return
	}
	x.CallFn(line, col, fn, t.n.obj, "binding."+name)
}

func (t *perThread) hrtimeJS(c js.FunctionCall) (js.Value, error) {
	time := c.Argument(0)
	if time.IsUndefined() && t.isNative(t.n.obj, "hrtime", nHrtime) {
		t.n.fillHrtime()
		sec, nsec := t.hrPair()
		return t.r.NewArray(t.r.Number(sec), t.r.Number(nsec))
	}
	return t.l.In(t.f, "hrtime", 79, 11, c.This, t.hrtime, func(x *goutil.Run) js.Value {
		t.callBinding(x, 79, 11, "hrtime", nHrtime, t.n.fillHrtime)
		if x.Err != nil {
			return js.Value{}
		}
		if time.IsUndefined() {
			sec, nsec := t.hrPair()
			return x.Array(x.Number(sec), x.Number(nsec))
		}
		t.validate(x, 82, 5, util.ValidateArray, time, x.Str("time"))
		if n := x.Get(83, 14, time, "length"); x.Err == nil && !n.StrictEquals(x.Number(2)) {
			n = x.Get(84, 50, time, "length")
			t.throw(x, 84, 13, "", "ERR_OUT_OF_RANGE", x.Str("time"), x.Number(2), n)
		}
		v := &t.n.hrtime
		hi := float64(v.Uint32(0))*0x100000000 + float64(v.Uint32(1))
		sec := x.Sub(87, 59, x.Number(hi), x.GetK(87, 65, time, x.Number(0)))
		if x.Err != nil {
			return js.Value{}
		}
		nsec := x.Sub(88, 30, x.Number(float64(v.Uint32(2))), x.GetK(88, 36, time, x.Number(1)))
		if x.Err != nil {
			return js.Value{}
		}
		s, _ := sec.ToNumber()
		ns, _ := nsec.ToNumber()
		if ns < 0 {
			s, ns = s-1, ns+1e9
		}
		return x.Array(x.Number(s), x.Number(ns))
	})
}

func (t *perThread) hrtimeBigIntJS(c js.FunctionCall) (js.Value, error) {
	if !t.isNative(t.n.obj, "hrtimeBigInt", nHrtimeBigInt) {
		_, err := t.l.In(t.f, "hrtimeBigInt", 100, 11, c.This, t.hrtimeBigInt, func(x *goutil.Run) js.Value {
			t.callBinding(x, 100, 11, "hrtimeBigInt", nHrtimeBigInt, t.n.fillHrtimeBigInt)
			return js.Value{}
		})
		if err != nil {
			return js.Value{}, err
		}
	} else {
		t.n.fillHrtimeBigInt()
	}
	var u uint64
	if b := t.n.hrtime.Bytes(); len(b) >= 8 {
		u = binary.NativeEndian.Uint64(b)
	}
	t.big.SetUint64(u)
	return t.r.NewBigInt(&t.big)
}

// refable is ref or unref (which, its function fn), of the lines its two statements are on:
// maybeRefable's Symbol.for('nodejs.<which>'), Symbol.for('node:<which>') or <which> method, the
// first truthy, called on it when it is a function.
func (t *perThread) refable(c js.FunctionCall, fn js.Value, keys *[2]js.Value, which string, line, callLine int) (js.Value, error) {
	o := c.Argument(0)
	if o.IsNullish() {
		return js.Value{}, nil
	}
	if err := t.take(); err != nil {
		return js.Value{}, err
	}
	if keys[0].IsUndefined() {
		for i, prefix := range []string{"nodejs.", "node:"} {
			sym, err := t.r.Call(t.symbolFor, js.Value{}, t.l.Key(prefix+which))
			if err != nil {
				return js.Value{}, err
			}
			keys[i] = sym.Keep()
		}
	}
	// ref's three reads are on line 531; unref's on 536, 537 and 538.
	pos := [3][2]int{{line, 26}, {line, 69}, {line, 110}}
	if which == "unref" {
		pos = [3][2]int{{line, 26}, {line + 1, 26}, {line + 2, 26}}
	}
	return t.l.In(t.f, which, pos[0][0], pos[0][1], c.This, fn, func(x *goutil.Run) js.Value {
		m := x.GetK(pos[0][0], pos[0][1], o, keys[0])
		if x.Err == nil && !m.ToBoolean() {
			m = x.GetK(pos[1][0], pos[1][1], o, keys[1])
		}
		if x.Err == nil && !m.ToBoolean() {
			m = x.Get(pos[2][0], pos[2][1], o, which)
		}
		if x.Err == nil && m.IsFunction() {
			x.Call(callLine, 33, m, o, "fn")
		}
		return js.Value{}
	})
}

func (t *perThread) toggleJS(c js.FunctionCall) (js.Value, error) {
	enabled := c.Argument(0).ToBoolean()
	if !enabled && t.traceHook.IsUndefined() {
		return js.Value{}, nil
	}
	return t.l.In(t.f, "toggleTraceCategoryState", 520, 3, c.This, t.toggleFn, func(x *goutil.Run) js.Value {
		if !enabled {
			x.Invoke(524, 26, t.traceHook, "disable", "traceEventsAsyncHook.disable")
			return js.Value{}
		}
		if !t.traceHook.ToBoolean() {
			mod := x.Do(521, 30, func() (js.Value, error) { return builtin.Require(t.r, "internal/trace_events_async_hooks") })
			hook := x.Invoke(521, 75, mod, "createHook", "require(...).createHook")
			if x.Err != nil {
				return js.Value{}
			}
			t.traceHook = hook.Keep()
		}
		x.Invoke(522, 26, t.traceHook, "enable", "traceEventsAsyncHook.enable")
		return js.Value{}
	})
}

// validate is the validator v called with args at line:col.
func (t *perThread) validate(x *goutil.Run, line, col int, v util.Validator, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return util.Validate(t.r, v, args...) })
}

// throw is `throw new codes[code](...args)` at line:col, of the class kind when not empty.
func (t *perThread) throw(x *goutil.Run, line, col int, kind, code string, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.Throw(nerrors.New(t.r, kind, code, args...)) })
}

// The variables of a wrapProcessMethods call's scope: its binding, what it destructured from it, the
// arrays its natives fill, and the functions it made.
const (
	sBinding = "binding"
	sCPU     = "_cpuUsage"
	sThread  = "_threadCpuUsage"
	sMemory  = "_memoryUsage"
	sRSS     = "rss"
	sRes     = "_resourceUsage"
	sEnv     = "_loadEnvFile"
	sExecve  = "_execve"
	sCPUV    = "cpuValues"
	sThreadV = "threadCpuValues"
	sMemV    = "memValues"
	sResV    = "resourceValues"
)

// destructured are wrapProcessMethods' reads of binding: each name, the scope variable it goes to and
// where its target is.
var destructured = [...]struct {
	key, v    string
	line, col int
}{
	{"cpuUsage", sCPU, 109, 15}, {"threadCpuUsage", sThread, 110, 21}, {"memoryUsage", sMemory, 111, 18},
	{"rss", sRSS, 112, 5}, {"resourceUsage", sRes, 113, 20}, {"loadEnvFile", sEnv, 114, 18}, {"execve", sExecve, 115, 13},
}

// wrap is wrapProcessMethods(binding): the functions of its returned object.
func (t *perThread) wrap(this, binding js.Value) (fns [numWrapped]js.Value, err error) {
	if err := t.take(); err != nil {
		return fns, err
	}
	_, err = t.l.In(t.f, "wrapProcessMethods", 109, 15, this, t.wrapFn, func(x *goutil.Run) js.Value {
		if binding.IsNullish() {
			x.Do(109, 15, func() (js.Value, error) {
				return js.Value{}, t.r.ThrowTypeError("Cannot destructure property 'cpuUsage' of 'binding' as it is %s.", binding.String())
			})
			return js.Value{}
		}
		kv := make([]any, 0, 2*(1+len(destructured)+4+numWrapped))
		kv = append(kv, sBinding, binding)
		for _, d := range destructured {
			kv = append(kv, d.v, x.Get(d.line, d.col, binding, d.key))
		}
		for _, a := range [...]struct {
			v    string
			n    float64
			line int
		}{{sCPUV, 2, 123}, {sThreadV, 2, 163}, {sMemV, 5, 215}, {sResV, 16, 331}} {
			arr := x.Construct(a.line, 21, t.float64Array, x.Number(a.n))
			kv = append(kv, a.v, arr)
		}
		bodies := [numWrapped]struct {
			length int
			body   js.Func
		}{
			wRawDebug: {0, t.rawDebugJS}, wCpuUsage: {1, t.cpuUsageJS}, wThreadCpuUsage: {1, t.threadCpuUsageJS},
			wResourceUsage: {0, t.resourceUsageJS}, wMemoryUsage: {0, t.memoryUsageJS}, wKill: {2, t.killJS},
			wExit: {1, t.exitJS}, wExecve: {3, t.execveJS}, wLoadEnvFile: {0, t.loadEnvFileJS},
		}
		for i := range bodies {
			kv = append(kv, wrappedNames[i], js.Value{})
		}
		scope := x.Object(kv...)
		for i, b := range bodies {
			fns[i] = x.Closure(&t.wrapT[i], wrappedNames[i], b.length, b.body, scope, true)
			if x.Err == nil {
				x.Fail(t.l.Set(scope, wrappedNames[i], fns[i]))
			}
		}
		x.Set(227, 19, fns[wMemoryUsage], "rss", t.l.Var(scope, sRSS))
		return js.Value{}
	})
	return fns, err
}

func (t *perThread) rawDebugJS(c js.FunctionCall) (js.Value, error) {
	binding := t.l.Var(c.Data, sBinding)
	return t.l.In(t.f, "_rawDebug", 119, 13, c.This, t.l.Var(c.Data, "_rawDebug"), func(x *goutil.Run) js.Value {
		fn := x.Get(119, 13, binding, "_rawDebug")
		s := x.Do(119, 23, func() (js.Value, error) {
			s, err := util.Format(t.r, c.Arguments...)
			if err != nil {
				return js.Value{}, err
			}
			return t.r.ToValue(s)
		})
		x.CallFn(119, 13, fn, binding, "binding._rawDebug", s)
		return js.Value{}
	})
}

// A cpuSite is where cpuUsage or threadCpuUsage does each of its steps: threadCpuUsage's checks are 40
// lines below cpuUsage's, its call and result 44.
type cpuSite struct {
	name, fn, values string
	native           int
	checks, rest     int
	syscall          string
	who              int
}

var (
	cpuSelf   = cpuSite{"cpuUsage", sCPU, sCPUV, nCpuUsage, 0, 0, "uv_getrusage", rusageSelf}
	cpuThread = cpuSite{"threadCpuUsage", sThread, sThreadV, nThreadCpuUsage, 40, 44, "uv_getrusage_thread", rusageThread}
)

func (t *perThread) cpuUsageJS(c js.FunctionCall) (js.Value, error) { return t.cpu(c, &cpuSelf) }

func (t *perThread) threadCpuUsageJS(c js.FunctionCall) (js.Value, error) {
	return t.cpu(c, &cpuThread)
}

// validPrevious is previousValueIsValid(num).
func validPrevious(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	n, _ := v.ToNumber()
	return n <= maxSafeInteger && n >= 0
}

const maxSafeInteger = 1<<53 - 1

func (t *perThread) cpu(c js.FunctionCall, s *cpuSite) (js.Value, error) {
	prev := c.Argument(0)
	k := s.checks
	return t.l.In(t.f, s.name, 129+k, 9, c.This, t.l.Var(c.Data, s.name), func(x *goutil.Run) js.Value {
		if prev.ToBoolean() {
			for i, field := range [2]string{"user", "system"} {
				line := 130 + k + 8*i
				if v := x.Get(line, 43, prev, field); x.Err != nil || validPrevious(v) {
					continue
				}
				name := "prevValue." + field
				if i == 0 {
					t.validate(x, 131+k, 9, util.ValidateObject, prev, x.Str("prevValue"))
				}
				check := 133 + k + 6*i
				t.validate(x, check, 9, util.ValidateNumber, x.Get(check, 34, prev, field), x.Str(name))
				v := x.Get(check+2, 62, prev, field)
				t.throw(x, check+1, 15, "RangeError", "ERR_INVALID_ARG_VALUE", x.Str(name), v)
				return js.Value{}
			}
		}
		if s.who == rusageThread {
			plat := x.Get(185, 17, t.p.o, "platform")
			if x.Err == nil && plat.IsString() && plat.String() == "sunos" {
				t.throw(x, 186, 13, "", "ERR_OPERATION_FAILED", x.Str("threadCpuUsage is not available on SunOS"))
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		var user, system float64
		callLine := 146 + s.rest
		if fn := t.l.Var(c.Data, s.fn); fn.StrictEquals(t.n.fn[s.native]) {
			x.At(callLine, 5)
			ru, err := t.p.getrusage(s.syscall, s.who)
			if err != nil {
				x.Fail(err)
				return js.Value{}
			}
			user, system = float64(ru.Utime.Microseconds()), float64(ru.Stime.Microseconds())
		} else {
			values := t.l.Var(c.Data, s.values)
			x.Call(callLine, 5, fn, js.Value{}, s.fn, values)
			if x.Err != nil {
				return js.Value{}
			}
			f := t.floats(values, 2)
			user, system = f[0], f[1]
		}
		if !prev.ToBoolean() {
			return x.Object("user", x.Number(user), "system", x.Number(system))
		}
		diff := 151 + s.rest
		u := x.Sub(diff, 28, x.Number(user), x.Get(diff, 40, prev, "user"))
		if x.Err != nil {
			return js.Value{}
		}
		sy := x.Sub(diff+1, 30, x.Number(system), x.Get(diff+1, 42, prev, "system"))
		return x.Object("user", u, "system", sy)
	})
}

// floats are the first n elements of the Float64Array a wrapper made.
func (t *perThread) floats(a js.Value, n int) []float64 {
	out := make([]float64, n)
	if b, ok := t.r.Bytes(a); ok {
		for i := range min(n, len(b)/8) {
			out[i] = math.Float64frombits(binary.NativeEndian.Uint64(b[8*i:]))
		}
	}
	return out
}

var (
	memLiteral = goutil.NewLiteral("rss", "heapTotal", "heapUsed", "external", "arrayBuffers")
	resLiteral = goutil.NewLiteral("userCPUTime", "systemCPUTime", "maxRSS", "sharedMemorySize", "unsharedDataSize",
		"unsharedStackSize", "minorPageFault", "majorPageFault", "swappedOut", "fsRead", "fsWrite", "ipcSent", "ipcReceived",
		"signalsCount", "voluntaryContextSwitches", "involuntaryContextSwitches")
)

// filled is the values of the native i, scope variable fn, called at line:col with the scope's array
// values of n elements: computed in Go when it is the native, else what it wrote.
func (t *perThread) filled(x *goutil.Run, c js.FunctionCall, line, col int, fn, values string, i, n int, native func() ([]float64, error)) []js.Value {
	var f []float64
	if v := t.l.Var(c.Data, fn); v.StrictEquals(t.n.fn[i]) {
		x.At(line, col)
		var err error
		if f, err = native(); err != nil {
			x.Fail(err)
			return nil
		}
	} else {
		x.Call(line, col, v, js.Value{}, fn, t.l.Var(c.Data, values))
		if x.Err != nil {
			return nil
		}
		f = t.floats(t.l.Var(c.Data, values), n)
	}
	out := make([]js.Value, n)
	for k := range out {
		out[k] = x.Number(f[k])
	}
	return out
}

func (t *perThread) memoryUsageJS(c js.FunctionCall) (js.Value, error) {
	return t.l.In(t.f, "memoryUsage", 217, 5, c.This, t.l.Var(c.Data, "memoryUsage"), func(x *goutil.Run) js.Value {
		v := t.filled(x, c, 217, 5, sMemory, sMemV, nMemoryUsage, 5, func() ([]float64, error) {
			rss, err := t.p.rss()
			return []float64{rss, float64(t.r.HeapSize()), float64(t.r.MemoryUsed()), 0, 0}, err
		})
		if x.Err != nil {
			return js.Value{}
		}
		return x.New(memLiteral, v...)
	})
}

func (t *perThread) resourceUsageJS(c js.FunctionCall) (js.Value, error) {
	return t.l.In(t.f, "resourceUsage", 333, 5, c.This, t.l.Var(c.Data, "resourceUsage"), func(x *goutil.Run) js.Value {
		v := t.filled(x, c, 333, 5, sRes, sResV, nResourceUsage, 16, t.p.resourceValues)
		if x.Err != nil {
			return js.Value{}
		}
		return x.New(resLiteral, v...)
	})
}

func (t *perThread) exitJS(c js.FunctionCall) (js.Value, error) {
	o := t.p.o
	return t.l.In(t.f, "exit", 230, 9, c.This, t.l.Var(c.Data, "exit"), func(x *goutil.Run) js.Value {
		if len(c.Arguments) != 0 {
			x.Set(231, 24, o, "exitCode", c.Arguments[0])
		}
		orNoFailure := func(v js.Value) js.Value {
			if v.ToBoolean() {
				return v
			}
			return x.Number(0)
		}
		if exiting := x.Get(234, 18, o, "_exiting"); x.Err == nil && !exiting.ToBoolean() {
			x.Set(235, 24, o, "_exiting", x.Bool(true))
			emit := x.Get(236, 15, o, "emit")
			code := orNoFailure(x.Get(236, 36, o, "exitCode"))
			x.CallFn(236, 15, emit, o, "process.emit", x.Str("exit"), code)
		}
		reallyExit := x.Get(241, 13, o, "reallyExit")
		code := orNoFailure(x.Get(241, 32, o, "exitCode"))
		x.CallFn(241, 13, reallyExit, o, "process.reallyExit", code)
		return js.Value{}
	})
}

func (t *perThread) killJS(c js.FunctionCall) (js.Value, error) {
	o := t.p.o
	pid, sig := c.Argument(0), c.Argument(1)
	if err := t.takeKill(); err != nil {
		return js.Value{}, err
	}
	return t.l.In(t.f, "kill", 258, 21, c.This, t.l.Var(c.Data, "kill"), func(x *goutil.Run) js.Value {
		or := x.Do(258, 21, func() (js.Value, error) { return goutil.BitOr(t.r, pid, t.r.Number(0)) })
		if x.Err != nil {
			return js.Value{}
		}
		same := x.Do(258, 13, func() (js.Value, error) {
			eq, err := t.r.Equals(pid, or)
			return t.r.Bool(eq), err
		})
		if x.Err != nil {
			return js.Value{}
		}
		if !same.ToBoolean() {
			t.throw(x, 259, 13, "", "ERR_INVALID_ARG_TYPE", x.Str("pid"), x.Str("number"), pid)
			return js.Value{}
		}
		sigOr := x.Do(263, 22, func() (js.Value, error) { return goutil.BitOr(t.r, sig, t.r.Number(0)) })
		if x.Err != nil {
			return js.Value{}
		}
		var err js.Value
		if sig.StrictEquals(sigOr) {
			kill := x.Get(266, 21, o, "_kill")
			err = x.CallFn(266, 21, kill, o, "process._kill", pid, sig)
		} else {
			if !sig.ToBoolean() {
				sig = x.Str("SIGTERM")
			}
			if num := x.GetK(269, 20, t.signals, sig); x.Err == nil && num.ToBoolean() {
				kill := x.Get(270, 23, o, "_kill")
				num = x.GetK(270, 43, t.signals, sig)
				err = x.CallFn(270, 23, kill, o, "process._kill", pid, num)
			} else {
				t.throw(x, 272, 15, "", "ERR_UNKNOWN_SIGNAL", sig)
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if err.ToBoolean() {
			e := x.Construct(277, 13, t.errnoException, err, x.Str("kill"))
			if x.Err == nil {
				x.Fail(t.r.Throw(e))
			}
			return js.Value{}
		}
		return x.Bool(true)
	})
}

func (t *perThread) execveJS(c js.FunctionCall) (js.Value, error) {
	execPath, args, env := c.Argument(0), c.Argument(1), c.Argument(2)
	return t.l.In(t.f, "execve", 283, 3, c.This, t.l.Var(c.Data, "execve"), func(x *goutil.Run) js.Value {
		x.Do(283, 3, func() (js.Value, error) { return js.Value{}, warning.Experimental(t.r, "process.execve") })
		worker := x.Do(285, 30, func() (js.Value, error) { return builtin.Require(t.r, "internal/worker") })
		if main := x.Get(285, 13, worker, "isMainThread"); x.Err == nil && !main.ToBoolean() {
			t.throw(x, 288, 13, "", "ERR_WORKER_UNSUPPORTED_OPERATION", x.Str("Calling process.execve"))
		} else if plat := x.Get(289, 24, t.p.o, "platform"); x.Err == nil && plat.IsString() && plat.String() == "win32" {
			t.throw(x, 290, 13, "", "ERR_FEATURE_UNAVAILABLE_ON_PLATFORM", x.Str("process.execve"))
		}
		t.validate(x, 293, 5, util.ValidateString, execPath, x.Str("execPath"))
		t.validate(x, 294, 5, util.ValidateArray, args, x.Str("args"))
		for i := 0; x.Err == nil; i++ {
			n := x.Get(296, 30, args, "length")
			if x.Err != nil || !x.Lt(296, 23, x.Number(float64(i)), n) {
				break
			}
			arg := x.GetK(297, 23, args, x.Number(float64(i)))
			if x.Err == nil && (!arg.IsString() || strings.ContainsRune(arg.String(), 0)) {
				t.throw(x, 299, 15, "", "ERR_INVALID_ARG_VALUE", x.Str("args["+strconv.Itoa(i)+"]"), arg,
					x.Str("must be a string without null bytes"))
			}
		}
		var envItems []js.Value
		if !env.IsUndefined() {
			t.validate(x, 305, 7, util.ValidateObject, env, x.Str("env"))
			entries := x.Call(307, 42, t.objectEntries, js.Value{}, "ObjectEntries", env)
			if x.Err != nil {
				return js.Value{}
			}
			list, err := t.r.Iterate(entries)
			if err != nil {
				x.Fail(err)
				return js.Value{}
			}
			for _, e := range list {
				key, _ := e.GetIndex(0)
				value, _ := e.GetIndex(1)
				if !key.IsString() || !value.IsString() || strings.ContainsRune(key.String(), 0) || strings.ContainsRune(value.String(), 0) {
					t.throw(x, 314, 17, "", "ERR_INVALID_ARG_VALUE", x.Str("env"), env,
						x.Str("must be an object with string keys and values without null bytes"))
					return js.Value{}
				}
				envItems = append(envItems, x.Str(key.String()+"="+value.String()))
			}
		}
		envArray := x.Array(envItems...)
		if x.Err != nil {
			return js.Value{}
		}
		if t.execveChannel.IsUndefined() {
			ch := x.Do(58, 33, func() (js.Value, error) {
				dc, err := builtin.Require(t.r, "diagnostics_channel")
				if err != nil {
					return js.Value{}, err
				}
				return t.l.Invoke(dc, "channel", "dc.channel", t.l.Key("process.execve"))
			})
			if x.Err != nil {
				return js.Value{}
			}
			t.execveChannel = ch.Keep()
		}
		if has := x.Get(323, 33, t.execveChannel, "hasSubscribers"); x.Err == nil && has.ToBoolean() {
			msg := x.Object("execPath", execPath, "args", args, "env", envArray)
			x.Invoke(324, 31, t.execveChannel, "publish", "execveDiagnosticChannel.publish", msg)
		}
		x.Call(328, 5, t.l.Var(c.Data, sExecve), js.Value{}, sExecve, execPath, args, envArray)
		return js.Value{}
	})
}

func (t *perThread) loadEnvFileJS(c js.FunctionCall) (js.Value, error) {
	path := c.Argument(0)
	return t.l.In(t.f, "loadEnvFile", 359, 9, c.This, t.l.Var(c.Data, "loadEnvFile"), func(x *goutil.Run) js.Value {
		fn := t.l.Var(c.Data, sEnv)
		if path.IsNullish() {
			x.Call(364, 7, fn, js.Value{}, sEnv)
			return js.Value{}
		}
		if t.getValidatedPath.IsUndefined() {
			utils := x.Do(360, 28, func() (js.Value, error) { return builtin.Require(t.r, "internal/fs/utils") })
			get := x.Get(360, 56, utils, "getValidatedPath")
			if x.Err != nil {
				return js.Value{}
			}
			t.getValidatedPath = get.Keep()
		}
		path = x.Call(361, 14, t.getValidatedPath, js.Value{}, "getValidatedPath", path)
		x.Call(362, 7, fn, js.Value{}, sEnv, path)
		return js.Value{}
	})
}
