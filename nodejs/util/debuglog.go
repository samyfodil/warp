package util

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/util/debuglog, node 23.11.1's lib/internal/util/debuglog.js in Go, NODE_DEBUG read as it
// loads. Each function runs in the frames node's shows, moved to the line and column of every call
// and conversion that can run JavaScript or throw; what node reads off process, a store or a label at
// each call is read at each call.

const debuglogScript = "node:internal/util/debuglog"

const (
	kNone      = 1 << 0
	kSkipLog   = 1 << 1
	kSkipTrace = 1 << 2
	kSkipAll   = kSkipLog | kSkipTrace

	kSecond = 1000
	kMinute = 60 * kSecond
	kHour   = 60 * kMinute

	// internal/constants' CHAR_LOWERCASE_B, _E and _N, the trace events' phases
	kTraceBegin   = 'b'
	kTraceEnd     = 'e'
	kTraceInstant = 'n'

	// debugEnv.replace's pattern, /[|\\{}()[\]^$+?.]/g
	debugEnvSpecials = `[|\\{}()[\]^$+?.]`

	httpWarning = "' can expose sensitive data (such as passwords, tokens and authentication headers) in the resulting log."
)

func init() { builtin.RegisterInternal("internal/util/debuglog", loadDebuglog) }

// The state a logger, its enabled getter and debug's first call share, debuglog's closure: its data.
const (
	lgSet     = iota // set, a string once init made it upper case
	lgCb             // cb
	lgEnabled        // enabled, undefined until init
	lgDebug          // debug: undefined for the first call's arrow, then debuglogImpl's function
	lgTested         // whether test is () => enabled
	lgSelf           // the logger
	lgLen
)

// The state of debugWithTimer's closure, its timers' data.
const (
	twSet      = iota // set, in upper case
	twCb              // cb
	twCategory        // traceCategory
	twBuffer          // traceCategoryBuffer, which init gets
	twFlags           // timerFlags
	twInternal        // internalStartTimer, internalEndTimer, internalLogTimer
	twLen      = twInternal + 3
)

type timerKind int

const (
	timerStart timerKind = iota
	timerEnd
	timerLog
)

// timerSpec is a timer of debugWithTimer: its arrow's name, the internal function it calls, their
// lengths, the lines the arrow's init and call are on, and the line of the internal function's call.
type timerSpec struct {
	arrow, internal          string
	length                   int
	initLine, callLine, line int
	impl                     string
}

var timerSpecs = [3]timerSpec{
	timerStart: {"startTimer", "internalStartTimer", 2, 480, 483, 402, "debuglog.time"},
	timerEnd:   {"endTimer", "internalEndTimer", 2, 490, 493, 422, "debuglog.timeEnd"},
	timerLog:   {"logTimer", "internalLogTimer", 3, 500, 503, 443, "debuglog.timeLog"},
}

type debuglogKey struct{}

// debuglogMod is internal/util/debuglog in a Runtime.
type debuglogMod struct {
	r     *js.Runtime
	u     *internalUtil
	sites map[siteKey]js.FrameSite

	impls  map[string]js.Value // debugImpls: a section's debug function, made by its first log
	testRe js.Value            // testEnabled's RegExp; undefined when testEnabled is () => false
	stores map[string]js.Value // tracesStores: a section's SafeMap of timers

	inspect, format, formatWithOptions js.Value
	trace, categoryBuffer              js.Value
	colors                             js.Value // utilColors, required on first use
	toUpper, toLower, toFixed, exec    js.Value
	regExp                             js.Value
	noop                               js.Value
	enabledSite                        js.FrameSite

	loggerT, getT, implT *js.FunctionTemplate
	timerT, internalT    [3]*js.FunctionTemplate

	formatTimeFn, timeFn, timeEndFn, timeLogFn, debugWithTimerFn, initializeFn js.Value
}

func debuglogOf(r *js.Runtime) (*debuglogMod, error) {
	if m, ok := r.Data(debuglogKey{}).(*debuglogMod); ok {
		return m, nil
	}
	u, err := of(r)
	if err != nil {
		return nil, err
	}
	m := &debuglogMod{
		r: r, u: u, sites: map[siteKey]js.FrameSite{}, impls: map[string]js.Value{},
		enabledSite: r.MethodFrameSite("get", "enabled", debuglogScript, 123, 14),
	}
	if err := m.init(); err != nil {
		return nil, err
	}
	r.SetData(debuglogKey{}, m)
	return m, nil
}

func (m *debuglogMod) init() error {
	r, u := m.r, m.u
	var err error
	keep := func(v js.Value, e error) js.Value {
		if err == nil {
			err = e
		}
		return v.Keep()
	}
	inspect := keep(builtin.Require(r, "internal/util/inspect"))
	if err != nil {
		return err
	}
	m.inspect = keep(inspect.Get("inspect"))
	m.format = keep(inspect.Get("format"))
	m.formatWithOptions = keep(inspect.Get("formatWithOptions"))
	trace := keep(builtin.Binding(r, "trace_events"))
	if err != nil {
		return err
	}
	m.categoryBuffer = keep(trace.Get("getCategoryEnabledBuffer"))
	m.trace = keep(trace.Get("trace"))
	m.toUpper = keep(u.primordial("StringPrototypeToUpperCase"))
	m.toLower = keep(u.primordial("StringPrototypeToLowerCase"))
	m.toFixed = keep(u.primordial("NumberPrototypeToFixed"))
	m.exec = keep(u.primordial("RegExpPrototypeExec"))
	m.regExp = keep(u.primordial("RegExp"))
	m.noop = keep(r.NewScopedMethod("noop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }))
	if err != nil {
		return err
	}
	fnT := func(dst **js.FunctionTemplate, name string, length int, fn js.Func) {
		if err == nil {
			*dst, err = r.NewFunctionTemplate(name, length, fn)
		}
	}
	ctorT := func(dst **js.FunctionTemplate, name string, length int, fn js.Func) {
		if err == nil {
			*dst, err = r.NewConstructorTemplate(name, length, fn)
		}
	}
	fnT(&m.loggerT, "logger", 0, m.logger)
	fnT(&m.getT, "get", 0, m.enabledGet)
	ctorT(&m.implT, "debug", 0, m.debugImpl)
	for k := range timerSpecs {
		sp := timerSpecs[k]
		fnT(&m.timerT[k], sp.arrow, sp.length, m.timerArrow(timerKind(k)))
		ctorT(&m.internalT[k], sp.internal, sp.length, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, m.internalTimer(timerKind(k), c.Data, c.This, c.Argument(0), c.Argument(1), c.Argument(2))
		})
	}
	return err
}

func (m *debuglogMod) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, debuglogScript, line, col)
		m.sites[k] = s
	}
	return s
}

func (m *debuglogMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

// loadDebuglog makes internal/util/debuglog's exports, in node's order, and reads NODE_DEBUG.
func loadDebuglog(r *js.Runtime, module js.Value) error {
	m, err := debuglogOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	put := func(name string, v js.Value) {
		if err == nil {
			err = exports.Set(name, v)
		}
	}
	fn := func(name string, length int, f js.Func) js.Value {
		if err != nil {
			return js.Value{}
		}
		var v js.Value
		v, err = goutil.ScopedFunction(r, name, length, f)
		put(name, v)
		return v.Keep()
	}
	put("kNone", r.Number(kNone))
	put("kSkipLog", r.Number(kSkipLog))
	put("kSkipTrace", r.Number(kSkipTrace))
	m.formatTimeFn = fn("formatTime", 1, func(c js.FunctionCall) (js.Value, error) {
		return m.formatTime(c.This, m.formatTimeFn, c.Argument(0))
	})
	m.timeFn = fn("time", 4, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.time(c.This, m.timeFn, m.jsStore(c.Argument(0)), c.Argument(1), c.Argument(2), c.Argument(3),
			c.Argument(4), c.Argument(5))
	})
	m.timeEndFn = fn("timeEnd", 5, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.timeEnd(c.This, m.timeEndFn, m.jsStore(c.Argument(0)), c.Argument(1), c.Argument(2), c.Argument(3),
			logImp{fn: c.Argument(4)}, c.Argument(5), c.Argument(6))
	})
	m.timeLogFn = fn("timeLog", 5, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.timeLog(c.This, m.timeLogFn, m.jsStore(c.Argument(0)), c.Argument(1), c.Argument(2), c.Argument(3),
			logImp{fn: c.Argument(4)}, c.Argument(5), c.Argument(6), c.Argument(7))
	})
	fn("debuglog", 2, func(c js.FunctionCall) (js.Value, error) { return m.debuglog(c.Argument(0), c.Argument(1)) })
	m.debugWithTimerFn = fn("debugWithTimer", 2, func(c js.FunctionCall) (js.Value, error) {
		return m.debugWithTimer(c.This, c.Argument(0), c.Argument(1))
	})
	m.initializeFn = fn("initializeDebugEnv", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.initializeDebugEnv(c.This, m.initializeFn, c.Argument(0))
	})
	if err != nil {
		return err
	}
	env, err := m.u.processGet("env")
	if err != nil {
		return err
	}
	debugEnv, err := env.Get("NODE_DEBUG")
	if err != nil {
		return err
	}
	if err := m.initializeDebugEnv(js.Value{}, js.Value{}, debugEnv); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// FormatTime is internal/util/debuglog's formatTime(ms): "1.500s", "1:02.000 (m:ss.mmm)".
func FormatTime(r *js.Runtime, ms float64) (string, error) {
	m, err := debuglogOf(r)
	if err != nil {
		return "", err
	}
	s, err := m.formatTime(js.Value{}, js.Value{}, r.Number(ms))
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// method is the call src(...args) of recv's method key, read at read and called at call (V8 puts a
// call after a reserved word, `x.delete(`, at its parenthesis): what it returns or throws, with V8's
// TypeErrors for a nullish recv and a method that is no function.
func (m *debuglogMod) method(read, call js.FrameSite, recv js.Value, key, src string, args ...js.Value) (js.Value, error) {
	m.r.MoveFrame(read)
	if recv.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", recv.String(), key)
	}
	f, err := recv.Get(key)
	if err != nil {
		return js.Value{}, err
	}
	m.r.MoveFrame(call)
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", src)
	}
	return m.r.Call(f, recv, args...)
}

// processCall is process[name](...args), at the running frame's position.
func (m *debuglogMod) processCall(name string, args ...js.Value) (js.Value, error) {
	p, err := m.u.processObject()
	if err != nil {
		return js.Value{}, err
	}
	f, err := p.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("process.%s is not a function", name)
	}
	return m.r.Call(f, p, args...)
}

// stderrWrite is process.stderr.write(format(...args)), stderr and write read at col and stderrCol,
// format called at formatAt and write at col.
func (m *debuglogMod) stderrWrite(name string, line, stderrCol, col int, formatAt js.FrameSite, args ...js.Value) error {
	m.at(name, line, stderrCol)
	stderr, err := m.u.processGet("stderr")
	if err != nil {
		return err
	}
	m.at(name, line, col)
	if stderr.IsNullish() {
		return m.r.ThrowTypeError("Cannot read properties of %s (reading 'write')", stderr.String())
	}
	write, err := stderr.Get("write")
	if err != nil {
		return err
	}
	m.r.MoveFrame(formatAt)
	s, err := m.u.call(m.format, args...)
	if err != nil {
		return err
	}
	m.at(name, line, col)
	if !write.IsFunction() {
		return m.r.ThrowTypeError("process.stderr.write is not a function")
	}
	_, err = m.r.Call(write, stderr, s)
	return err
}

// shouldColorize is lazyUtilColors().shouldColorize(process.stderr), the method read at read,
// process.stderr at stderrAt, the call at call.
func (m *debuglogMod) shouldColorize(read, stderrAt, call js.FrameSite) (js.Value, error) {
	if m.colors.IsUndefined() {
		c, err := builtin.Require(m.r, "internal/util/colors")
		if err != nil {
			return js.Value{}, err
		}
		m.colors = c.Keep()
	}
	m.r.MoveFrame(read)
	f, err := m.colors.Get("shouldColorize")
	if err != nil {
		return js.Value{}, err
	}
	m.r.MoveFrame(stderrAt)
	stderr, err := m.u.processGet("stderr")
	if err != nil {
		return js.Value{}, err
	}
	m.r.MoveFrame(call)
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("lazyUtilColors(...).shouldColorize is not a function")
	}
	return m.r.Call(f, m.colors, stderr)
}

// colorsOption is { colors }.
func (m *debuglogMod) colorsOption(colors js.Value) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("colors", colors)
}

// template is `${v}`.
func template(v js.Value) (string, error) {
	if v.IsString() {
		return v.String(), nil
	}
	return v.ToString()
}

func (m *debuglogMod) templateValue(v js.Value) (js.Value, error) {
	if v.IsString() {
		return v, nil
	}
	s, err := v.ToString()
	return m.u.str(s), err
}

// initializeDebugEnv makes NODE_DEBUG's value debugEnv the sections that log: a comma-separated list
// of names, * matching any run of characters, case aside.
func (m *debuglogMod) initializeDebugEnv(this, callee, debugEnv js.Value) error {
	m.impls = map[string]js.Value{}
	if !debugEnv.ToBoolean() {
		m.testRe = js.Value{}
		return nil
	}
	const name = "initializeDebugEnv"
	return m.u.in(m.site(name, 36, 25), this, callee, func() error {
		specials, err := m.r.New(m.regExp, m.u.str(debugEnvSpecials), m.u.str("g"))
		if err != nil {
			return err
		}
		v, err := m.method(m.site(name, 36, 25), m.site(name, 36, 25), debugEnv, "replace", "debugEnv.replace", specials, m.u.str(`\$&`))
		if err != nil {
			return err
		}
		v, err = m.method(m.site(name, 37, 7), m.site(name, 37, 8), v, "replaceAll", "debugEnv.replace(...).replaceAll",
			m.u.str("*"), m.u.str(".*"))
		if err != nil {
			return err
		}
		v, err = m.method(m.site(name, 38, 7), m.site(name, 38, 8), v, "replaceAll", "debugEnv.replace(...).replaceAll(...).replaceAll",
			m.u.str(","), m.u.str("$|^"))
		if err != nil {
			return err
		}
		m.at(name, 39, 27)
		s, err := template(v)
		if err != nil {
			return err
		}
		re, err := m.r.New(m.regExp, m.u.str("^"+s+"$"), m.u.str("i"))
		if err != nil {
			return err
		}
		m.testRe = re.Keep()
		return nil
	})
}

// testEnabled reports whether NODE_DEBUG names the section set, a string.
func (m *debuglogMod) testEnabled(set js.Value) (bool, error) {
	if m.testRe.IsUndefined() {
		return false, nil
	}
	res, err := m.u.call(m.exec, m.testRe, set)
	return !res.IsNull(), err
}

// emitWarningIfNeeded warns that NODE_DEBUG=http or http2 logs what a request carries.
func (m *debuglogMod) emitWarningIfNeeded(set string) error {
	if set != "HTTP" && set != "HTTP2" {
		return nil
	}
	return m.u.in(m.site("emitWarningIfNeeded", 50, 13), js.Value{}, js.Value{}, func() error {
		msg := "Setting the NODE_DEBUG environment variable to '" + strings.ToLower(set) + httpWarning
		_, err := m.processCall("emitWarning", m.u.str(msg))
		return err
	})
}

// debuglogImpl is the section set's debug function, made by the first call of a logger of it: one
// that writes "SET pid: message" to stderr when enabled, else noop.
func (m *debuglogMod) debuglogImpl(enabled bool, set js.Value) (js.Value, error) {
	key := set.String()
	if impl, ok := m.impls[key]; ok {
		return impl, nil
	}
	if !enabled {
		m.impls[key] = m.noop
		return m.noop, nil
	}
	return m.u.inV(m.site("debuglogImpl", 68, 27), js.Value{}, js.Value{}, func() (js.Value, error) {
		pid, err := m.u.processGet("pid")
		if err != nil {
			return js.Value{}, err
		}
		m.at("debuglogImpl", 69, 7)
		if err := m.emitWarningIfNeeded(key); err != nil {
			return js.Value{}, err
		}
		data, err := m.r.NewArray(set, pid, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		impl, err := m.implT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		if err := data.SetIndex(2, impl); err != nil {
			return js.Value{}, err
		}
		m.impls[key] = impl.Keep()
		return impl, nil
	})
}

// debugImpl is an enabled section's debug(...args): its data is [set, pid, itself].
func (m *debuglogMod) debugImpl(c js.FunctionCall) (js.Value, error) {
	const name = "debug"
	set, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	pid, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	self, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.u.in(m.site(name, 71, 41), c.This, self, func() error {
		colors, err := m.shouldColorize(m.site(name, 71, 40), m.site(name, 71, 64), m.site(name, 71, 41))
		if err != nil {
			return err
		}
		opts, err := m.colorsOption(colors)
		if err != nil {
			return err
		}
		m.at(name, 72, 21)
		msg, err := m.u.call(m.formatWithOptions, append([]js.Value{opts}, c.Arguments...)...)
		if err != nil {
			return err
		}
		if opts, err = m.colorsOption(colors); err != nil {
			return err
		}
		m.at(name, 73, 28)
		coloredPID, err := m.u.call(m.inspect, pid, opts)
		if err != nil {
			return err
		}
		return m.stderrWrite(name, 74, 17, 24, m.site(name, 74, 30), m.u.str("%s %s: %s\n"), set, coloredPID, msg)
	})
}

// debuglog is the logger of the section set: it logs once NODE_DEBUG names set, as its first call
// or its enabled decides, and calls cb with the debug function it settled on.
func (m *debuglogMod) debuglog(set, cb js.Value) (js.Value, error) {
	st, err := m.r.NewArray(set, cb, js.Value{}, js.Value{}, m.r.Bool(false), js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	logger, err := m.loggerT.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetIndex(lgSelf, logger); err != nil {
		return js.Value{}, err
	}
	get, err := m.getT.New(st)
	if err != nil {
		return js.Value{}, err
	}
	return logger, logger.DefineAccessorProperty("enabled", get, js.Value{}, true, true)
}

// loggerSite is where the logger or debug's first call calls debug with n arguments.
func (m *debuglogMod) loggerSite(name string, line, n int) js.FrameSite {
	switch n {
	case 1:
		return m.site(name, line, 22)
	case 2:
		return m.site(name, line+1, 22)
	}
	return m.site(name, line+2, 23)
}

// logger is debuglog's logger(...args).
func (m *debuglogMod) logger(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	enabled, err := st.GetIndex(lgEnabled)
	if err != nil {
		return js.Value{}, err
	}
	if enabled.IsBool() && !enabled.ToBoolean() {
		return js.Value{}, nil
	}
	self, err := st.GetIndex(lgSelf)
	if err != nil {
		return js.Value{}, err
	}
	return m.u.inV(m.loggerSite("logger", 115, len(c.Arguments)), c.This, self, func() (js.Value, error) {
		debug, err := st.GetIndex(lgDebug)
		if err != nil {
			return js.Value{}, err
		}
		if !debug.IsUndefined() {
			return m.r.Call(debug, js.Value{}, c.Arguments...)
		}
		return m.firstDebug(st, c.Arguments)
	})
}

// firstDebug is the logger's first debug(...args): it settles on the section's debug function, hands
// it to cb, and calls it.
func (m *debuglogMod) firstDebug(st js.Value, args []js.Value) (js.Value, error) {
	const name = "debug"
	return m.u.inV(m.site(name, 93, 5), js.Value{}, js.Value{}, func() (js.Value, error) {
		if err := m.loggerInit(st); err != nil {
			return js.Value{}, err
		}
		m.at(name, 96, 13)
		set, err := st.GetIndex(lgSet)
		if err != nil {
			return js.Value{}, err
		}
		enabled, err := st.GetIndex(lgEnabled)
		if err != nil {
			return js.Value{}, err
		}
		debug, err := m.debuglogImpl(enabled.ToBoolean(), set)
		if err != nil {
			return js.Value{}, err
		}
		if err := st.SetIndex(lgDebug, debug); err != nil {
			return js.Value{}, err
		}
		cb, err := st.GetIndex(lgCb)
		if err != nil {
			return js.Value{}, err
		}
		if cb.IsFunction() {
			m.at(name, 98, 7)
			if _, err := m.r.Call(cb, js.Value{}, debug); err != nil {
				return js.Value{}, err
			}
		}
		m.r.MoveFrame(m.loggerSite(name, 100, len(args)))
		return m.r.Call(debug, js.Value{}, args...)
	})
}

// loggerInit is debuglog's init: set in upper case, and whether NODE_DEBUG names it.
func (m *debuglogMod) loggerInit(st js.Value) error {
	return m.u.in(m.site("init", 89, 11), js.Value{}, js.Value{}, func() error {
		set, err := st.GetIndex(lgSet)
		if err != nil {
			return err
		}
		set, err = m.u.call(m.toUpper, set)
		if err != nil {
			return err
		}
		if err := st.SetIndex(lgSet, set); err != nil {
			return err
		}
		m.at("init", 90, 15)
		on, err := m.testEnabled(set)
		if err != nil {
			return err
		}
		return st.SetIndex(lgEnabled, m.r.Bool(on))
	})
}

// enabledGet is the logger's enabled getter, test().
func (m *debuglogMod) enabledGet(c js.FunctionCall) (js.Value, error) {
	st := c.Data
	return m.u.inV(m.enabledSite, c.This, js.Value{}, func() (js.Value, error) {
		tested, err := st.GetIndex(lgTested)
		if err != nil {
			return js.Value{}, err
		}
		if !tested.ToBoolean() {
			if err := m.u.in(m.site("test", 107, 5), js.Value{}, js.Value{}, func() error { return m.loggerInit(st) }); err != nil {
				return js.Value{}, err
			}
			if err := st.SetIndex(lgTested, m.r.Bool(true)); err != nil {
				return js.Value{}, err
			}
		}
		return st.GetIndex(lgEnabled)
	})
}

// formatTime is formatTime(ms) of a duration in milliseconds: "12ms", "1.500s", "1:02.000 (m:ss.mmm)",
// "1:00:00.000 (h:mm:ss.mmm)"; a value that is no number is converted where node's operators convert it.
func (m *debuglogMod) formatTime(this, callee, ms js.Value) (js.Value, error) {
	const name = "formatTime"
	return m.u.inV(m.site(name, 149, 10), this, callee, func() (js.Value, error) {
		var hours, minutes, seconds float64
		ge, err := m.atLeast(m.site(name, 149, 10), ms, kSecond)
		if err != nil {
			return js.Value{}, err
		}
		if ge {
			if ge, err = m.atLeast(m.site(name, 150, 12), ms, kMinute); err != nil {
				return js.Value{}, err
			}
			if ge {
				if ge, err = m.atLeast(m.site(name, 151, 14), ms, kHour); err != nil {
					return js.Value{}, err
				}
				if ge {
					f, err := m.number(m.site(name, 152, 30), ms)
					if err != nil {
						return js.Value{}, err
					}
					hours = math.Floor(f / kHour)
					if f, err = m.number(m.site(name, 153, 17), ms); err != nil {
						return js.Value{}, err
					}
					ms = m.r.Number(math.Mod(f, kHour))
				}
				f, err := m.number(m.site(name, 155, 30), ms)
				if err != nil {
					return js.Value{}, err
				}
				minutes = math.Floor(f / kMinute)
				if f, err = m.number(m.site(name, 156, 15), ms); err != nil {
					return js.Value{}, err
				}
				ms = m.r.Number(math.Mod(f, kMinute))
			}
			f, err := m.number(m.site(name, 158, 18), ms)
			if err != nil {
				return js.Value{}, err
			}
			seconds = f / kSecond
		}

		if hours != 0 || minutes != 0 {
			s, err := m.clock(hours, minutes, seconds)
			return m.u.str(s), err
		}
		if seconds != 0 {
			m.at(name, 172, 15)
			fixed, err := m.u.call(m.toFixed, m.r.Number(seconds), m.r.Number(3))
			if err != nil {
				return js.Value{}, err
			}
			return m.u.str(fixed.String() + "s"), nil
		}
		m.at(name, 175, 20)
		fixed, err := m.u.call(m.toFixed, ms, m.r.Number(3))
		if err != nil {
			return js.Value{}, err
		}
		n, err := fixed.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		return m.u.str(m.r.Number(n).String() + "ms"), nil
	})
}

// clock is formatTime's "h:mm:ss.mmm" or "m:ss.mmm", in formatTime's frame: the seconds' fixed
// digits split at the point into seconds and milliseconds, as a destructuring of the split's array
// reads them.
func (m *debuglogMod) clock(hours, minutes, seconds float64) (string, error) {
	const name = "formatTime"
	m.at(name, 163, 7)
	fixed, err := m.u.call(m.toFixed, m.r.Number(seconds), m.r.Number(3))
	if err != nil {
		return "", err
	}
	parts := strings.Split(fixed.String(), ".")
	secs := parts[0]
	var ms js.Value
	if len(parts) > 1 {
		ms = m.u.str(parts[1])
	} else {
		arr, err := m.r.NewArray(m.u.str(secs))
		if err != nil {
			return "", err
		}
		m.at(name, 162, 23)
		if ms, err = arr.GetIndex(1); err != nil {
			return "", err
		}
	}
	res := m.r.Number(minutes).String()
	unit := "m:ss.mmm"
	if hours != 0 {
		res = m.r.Number(hours).String() + ":" + pad(res)
		unit = "h:mm:ss.mmm"
	}
	m.at(name, 168, 38)
	msText, err := template(ms)
	if err != nil {
		return "", err
	}
	return res + ":" + pad(secs) + "." + msText + " (" + unit + ")", nil
}

// pad is StringPrototypePadStart(s, 2, '0') of s, a number's text.
func pad(s string) string {
	if len(s) < 2 {
		return strings.Repeat("0", 2-len(s)) + s
	}
	return s
}

// atLeast is v >= c, v converted at site.
func (m *debuglogMod) atLeast(site js.FrameSite, v js.Value, c float64) (bool, error) {
	if v.IsNumber() {
		f, err := v.ToNumber()
		return f >= c, err
	}
	m.r.MoveFrame(site)
	n, err := m.r.ToNumeric(v)
	if err != nil {
		return false, err
	}
	if n.IsBigInt() {
		lt, err := m.r.LessThan(n, m.r.Number(c))
		return !lt, err
	}
	f, err := n.ToNumber()
	return f >= c, err
}

// number is v converted by an arithmetic operator at site whose other operand is a Number.
func (m *debuglogMod) number(site js.FrameSite, v js.Value) (float64, error) {
	if v.IsNumber() {
		return v.ToNumber()
	}
	m.r.MoveFrame(site)
	n, err := m.r.ToNumeric(v)
	if err != nil {
		return 0, err
	}
	if n.IsBigInt() {
		return 0, m.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
	}
	return n.ToNumber()
}

// skips reports whether (flags & bit) !== 0, flags converted at site.
func (m *debuglogMod) skips(site js.FrameSite, flags js.Value, bit int32) (bool, error) {
	f, err := m.number(site, flags)
	return toInt32(f)&bit != 0, err
}

// safeTraceLabel escapes label's backslashes and quotes for a trace event.
func (m *debuglogMod) safeTraceLabel(label js.Value) (js.Value, error) {
	const name = "safeTraceLabel"
	return m.u.inV(m.site(name, 179, 16), js.Value{}, js.Value{}, func() (js.Value, error) {
		v, err := m.method(m.site(name, 179, 16), m.site(name, 179, 16), label, "replaceAll", "label.replaceAll",
			m.u.str(`\`), m.u.str(`\\`))
		if err != nil {
			return js.Value{}, err
		}
		return m.method(m.site(name, 179, 40), m.site(name, 179, 41), v, "replaceAll", "label.replaceAll(...).replaceAll",
			m.u.str(`"`), m.u.str(`\"`))
	})
}

// traceEvent is trace(phase, category, label, 0).
func (m *debuglogMod) traceEvent(phase int, category, label js.Value) error {
	_, err := m.u.call(m.trace, m.r.Number(float64(phase)), category, label, m.r.Number(0))
	return err
}

// timesStore is the timers a time call keeps: the SafeMap of a debugWithTimer section, or what a
// caller of time hands it, whose methods are called as node's code calls them.
type timesStore interface {
	has(label js.Value) (bool, error)
	get(label js.Value) (js.Value, error)
	// set is store.set(label, hr()), the method read and called at site, hr called after the read
	set(site js.FrameSite, label js.Value, hr func() (js.Value, error)) error
	// del is store.delete(label), the method read at read and called at call
	del(read, call js.FrameSite, label js.Value) error
}

type mapStore struct{ m js.Value }

func (s mapStore) has(label js.Value) (bool, error)     { return s.m.MapHas(label) }
func (s mapStore) get(label js.Value) (js.Value, error) { return s.m.MapGet(label) }
func (s mapStore) set(_ js.FrameSite, label js.Value, hr func() (js.Value, error)) error {
	v, err := hr()
	if err != nil {
		return err
	}
	return s.m.MapSet(label, v)
}
func (s mapStore) del(_, _ js.FrameSite, label js.Value) error {
	_, err := s.m.MapDelete(label)
	return err
}

type jsStore struct {
	d *debuglogMod
	v js.Value
}

func (m *debuglogMod) jsStore(v js.Value) timesStore { return jsStore{m, v} }

func (s jsStore) has(label js.Value) (bool, error) {
	v, err := s.d.call("timesStore.has", s.v, "has", label)
	return v.ToBoolean(), err
}

func (s jsStore) get(label js.Value) (js.Value, error) {
	return s.d.call("timesStore.get", s.v, "get", label)
}

func (s jsStore) set(site js.FrameSite, label js.Value, hr func() (js.Value, error)) error {
	r := s.d.r
	if s.v.IsNullish() {
		return r.ThrowTypeError("Cannot read properties of %s (reading 'set')", s.v.String())
	}
	f, err := s.v.Get("set")
	if err != nil {
		return err
	}
	v, err := hr()
	if err != nil {
		return err
	}
	r.MoveFrame(site)
	if !f.IsFunction() {
		return r.ThrowTypeError("timesStore.set is not a function")
	}
	_, err = r.Call(f, s.v, label, v)
	return err
}

func (s jsStore) del(read, call js.FrameSite, label js.Value) error {
	_, err := s.d.method(read, call, s.v, "delete", "timesStore.delete", label)
	return err
}

// call is recv's method key called as src, read and called at the running frame's position.
func (m *debuglogMod) call(src string, recv js.Value, key string, args ...js.Value) (js.Value, error) {
	if recv.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", recv.String(), key)
	}
	f, err := recv.Get(key)
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", src)
	}
	return m.r.Call(f, recv, args...)
}

// logImp is what timeLogImpl logs with: a caller's function fn, or debugWithTimer's logImpl of the
// section set when fn is undefined and set is not.
type logImp struct{ fn, set js.Value }

// labels is time's, timeEnd's and timeLog's `${logLabel}` and `${traceLabel}`, the trace label the
// log label when there is none, in name's frame at lines line and line+3.
func (m *debuglogMod) labels(name string, line int, logLabel, traceLabel js.Value) (label, trace js.Value, err error) {
	if logLabel.IsUndefined() {
		logLabel = m.u.str("default")
	}
	if label, err = m.templateValue(logLabel); err != nil {
		return
	}
	trace = label
	if !traceLabel.IsUndefined() {
		m.at(name, line+3, 5)
		trace, err = m.templateValue(traceLabel)
	}
	return
}

// time starts the timer logLabel in store, unless it runs, and its trace event unless flags skip it.
func (m *debuglogMod) time(this, callee js.Value, store timesStore, category, impl, flags, logLabel, traceLabel js.Value) error {
	const name = "time"
	return m.u.in(m.site(name, 225, 3), this, callee, func() error {
		label, trace, err := m.labels(name, 225, logLabel, traceLabel)
		if err != nil {
			return err
		}
		m.at(name, 233, 18)
		has, err := store.has(label)
		if err != nil {
			return err
		}
		if has {
			m.at(name, 234, 13)
			implText, err := template(impl)
			if err != nil {
				return err
			}
			_, err = m.processCall("emitWarning", m.u.str("Label '"+label.String()+"' already exists for "+implText))
			return err
		}
		skip, err := m.skips(m.site(name, 238, 19), flags, kSkipTrace)
		if err != nil {
			return err
		}
		if !skip {
			m.at(name, 239, 18)
			if trace, err = m.safeTraceLabel(trace); err != nil {
				return err
			}
			m.at(name, 240, 5)
			if err := m.traceEvent(kTraceBegin, category, trace); err != nil {
				return err
			}
		}
		m.at(name, 243, 14)
		return store.set(m.site(name, 243, 14), label, func() (js.Value, error) {
			m.at(name, 243, 36)
			return m.processCall("hrtime")
		})
	})
}

// timeEnd logs the timer logLabel's time unless flags skip it, ends its trace event unless flags skip
// that, and forgets it.
func (m *debuglogMod) timeEnd(this, callee js.Value, store timesStore, category, impl, flags js.Value, log logImp, logLabel, traceLabel js.Value) error {
	const name = "timeEnd"
	return m.u.in(m.site(name, 266, 3), this, callee, func() error {
		label, trace, err := m.labels(name, 266, logLabel, traceLabel)
		if err != nil {
			return err
		}
		skip, err := m.skips(m.site(name, 274, 19), flags, kSkipLog)
		if err != nil {
			return err
		}
		if !skip {
			m.at(name, 275, 5)
			if err := m.timeLogImpl(store, impl, log, label, js.Value{}); err != nil {
				return err
			}
		}
		if skip, err = m.skips(m.site(name, 278, 19), flags, kSkipTrace); err != nil {
			return err
		}
		if !skip {
			m.at(name, 279, 18)
			if trace, err = m.safeTraceLabel(trace); err != nil {
				return err
			}
			m.at(name, 280, 5)
			if err := m.traceEvent(kTraceEnd, category, trace); err != nil {
				return err
			}
		}
		return store.del(m.site(name, 283, 14), m.site(name, 283, 20), label)
	})
}

// timeLog logs the timer logLabel's time so far with args unless flags skip it, and an instant trace
// event unless flags skip that.
func (m *debuglogMod) timeLog(this, callee js.Value, store timesStore, category, impl, flags js.Value, log logImp, logLabel, traceLabel, args js.Value) error {
	const name = "timeLog"
	return m.u.in(m.site(name, 308, 3), this, callee, func() error {
		label, trace, err := m.labels(name, 308, logLabel, traceLabel)
		if err != nil {
			return err
		}
		skip, err := m.skips(m.site(name, 316, 19), flags, kSkipLog)
		if err != nil {
			return err
		}
		if !skip {
			m.at(name, 317, 5)
			if err := m.timeLogImpl(store, impl, log, label, args); err != nil {
				return err
			}
		}
		if skip, err = m.skips(m.site(name, 320, 19), flags, kSkipTrace); err != nil {
			return err
		}
		if skip {
			return nil
		}
		m.at(name, 321, 18)
		if trace, err = m.safeTraceLabel(trace); err != nil {
			return err
		}
		m.at(name, 322, 5)
		return m.traceEvent(kTraceInstant, category, trace)
	})
}

// timeLogImpl logs the time the timer label has run, with args when they are not undefined, or warns
// that there is no such timer.
func (m *debuglogMod) timeLogImpl(store timesStore, impl js.Value, log logImp, label, args js.Value) error {
	const name = "timeLogImpl"
	return m.u.in(m.site(name, 196, 27), js.Value{}, js.Value{}, func() error {
		t, err := store.get(label)
		if err != nil {
			return err
		}
		if t.IsUndefined() {
			m.at(name, 198, 13)
			implText, err := template(impl)
			if err != nil {
				return err
			}
			_, err = m.processCall("emitWarning", m.u.str("No such label '"+label.String()+"' for "+implText))
			return err
		}
		m.at(name, 202, 28)
		d, err := m.processCall("hrtime", t)
		if err != nil {
			return err
		}
		ms, err := m.duration(d)
		if err != nil {
			return err
		}
		m.at(name, 205, 21)
		formatted, err := m.formatTime(js.Value{}, js.Value{}, m.r.Number(ms))
		if err != nil {
			return err
		}
		if args.IsUndefined() {
			m.at(name, 208, 5)
			return m.logWith(log, label, formatted, js.Value{}, false)
		}
		m.at(name, 210, 5)
		return m.logWith(log, label, formatted, args, true)
	})
}

// duration is duration[0] * 1000 + duration[1] / 1e6.
func (m *debuglogMod) duration(d js.Value) (float64, error) {
	const name = "timeLogImpl"
	index := func(col int, i int64) (js.Value, error) {
		m.at(name, 203, col)
		if d.IsNullish() {
			return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%d')", d.String(), i)
		}
		return d.GetIndex(i)
	}
	s, err := index(22, 0)
	if err != nil {
		return 0, err
	}
	sf, err := m.number(m.site(name, 203, 26), s)
	if err != nil {
		return 0, err
	}
	ns, err := index(43, 1)
	if err != nil {
		return 0, err
	}
	nf, err := m.number(m.site(name, 203, 47), ns)
	return sf*1000 + nf/1e6, err
}

// logWith is logImp(label, formatted) or, with args, logImp(label, formatted, args).
func (m *debuglogMod) logWith(log logImp, label, formatted, args js.Value, withArgs bool) error {
	if log.fn.IsUndefined() && !log.set.IsUndefined() {
		return m.logImpl(log.set, label, formatted, args, withArgs)
	}
	if !log.fn.IsFunction() {
		return m.r.ThrowTypeError("logImp is not a function")
	}
	var err error
	if withArgs {
		_, err = m.r.Call(log.fn, js.Value{}, label, formatted, args)
	} else {
		_, err = m.r.Call(log.fn, js.Value{}, label, formatted)
	}
	return err
}

// logImpl is debugWithTimer's logImpl: "SET pid label: time" to stderr, args after it.
func (m *debuglogMod) logImpl(set, label, formatted, args js.Value, withArgs bool) error {
	const name = "logImpl"
	return m.u.in(m.site(name, 360, 25), js.Value{}, js.Value{}, func() error {
		pid, err := m.u.processGet("pid")
		if err != nil {
			return err
		}
		colors, err := m.shouldColorize(m.site(name, 361, 46), m.site(name, 361, 70), m.site(name, 361, 47))
		if err != nil {
			return err
		}
		opts, err := m.colorsOption(colors)
		if err != nil {
			return err
		}
		m.at(name, 362, 24)
		coloredPID, err := m.u.call(m.inspect, pid, opts)
		if err != nil {
			return err
		}
		vals := []js.Value{m.u.str("%s %s %s: %s\n"), set, coloredPID, label, formatted}
		if !withArgs {
			return m.stderrWrite(name, 365, 15, 22, m.site(name, 365, 28), vals...)
		}
		m.at(name, 374, 14)
		items, err := m.arrayItems(args)
		if err != nil {
			return err
		}
		return m.stderrWrite(name, 367, 15, 22, m.site(name, 368, 9), append(vals, items...)...)
	})
}

// arrayItems is what ...new SafeArrayIterator(v) spreads: v's elements by index up to its length,
// as Array.prototype.values iterates them.
func (m *debuglogMod) arrayItems(v js.Value) ([]js.Value, error) {
	if v.IsNullish() {
		return nil, m.r.ThrowTypeError("Array.prototype.values called on null or undefined")
	}
	n, err := v.Length()
	if err != nil {
		return nil, err
	}
	items := make([]js.Value, 0, n)
	for i := range n {
		x, err := v.GetIndex(i)
		if err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, nil
}

// debugWithTimer is the timers of the section set, which log when NODE_DEBUG names it and trace when
// its trace category is on: { startTimer, endTimer, logTimer }, each calling cb with the internal
// timer functions before it times.
func (m *debuglogMod) debugWithTimer(this, set, cb js.Value) (js.Value, error) {
	const name = "debugWithTimer"
	return m.u.inV(m.site(name, 350, 9), this, m.debugWithTimerFn, func() (js.Value, error) {
		set, err := m.u.call(m.toUpper, set)
		if err != nil {
			return js.Value{}, err
		}
		if m.stores == nil {
			m.stores = map[string]js.Value{}
		}
		m.at(name, 379, 38)
		lower, err := m.u.call(m.toLower, set)
		if err != nil {
			return js.Value{}, err
		}
		st, err := m.r.NewArrayLength(twLen)
		if err != nil {
			return js.Value{}, err
		}
		for i, v := range []js.Value{set, cb, m.u.str("node,node." + lower.String()), {}, m.r.Number(kNone)} {
			if err := st.SetIndex(int64(i), v); err != nil {
				return js.Value{}, err
			}
		}
		timers, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for k := range timerSpecs {
			f, err := m.internalT[k].New(st)
			if err != nil {
				return js.Value{}, err
			}
			if err := st.SetIndex(int64(twInternal+k), f); err != nil {
				return js.Value{}, err
			}
			if f, err = m.timerT[k].New(st); err != nil {
				return js.Value{}, err
			}
			if err := timers.Set(timerSpecs[k].arrow, f); err != nil {
				return js.Value{}, err
			}
		}
		return timers, nil
	})
}

func (m *debuglogMod) timerFlags(st js.Value) (int32, error) {
	f, err := st.GetIndex(twFlags)
	if err != nil {
		return 0, err
	}
	n, err := f.ToNumber()
	return int32(n), err
}

// timerArrow is debugWithTimer's startTimer, endTimer or logTimer.
func (m *debuglogMod) timerArrow(k timerKind) js.Func {
	sp := timerSpecs[k]
	return func(c js.FunctionCall) (js.Value, error) {
		st := c.Data
		return js.Value{}, m.u.in(m.site(sp.arrow, sp.initLine, 5), c.This, js.Value{}, func() error {
			if err := m.timerInit(st); err != nil {
				return err
			}
			flags, err := m.timerFlags(st)
			if err != nil || flags&kSkipAll == kSkipAll {
				return err
			}
			m.at(sp.arrow, sp.callLine, 7)
			return m.internalTimer(k, st, js.Value{}, c.Argument(0), c.Argument(1), c.Argument(2))
		})
	}
}

// timerInit is debugWithTimer's init: the section's store, its warning, its flags from NODE_DEBUG and
// the trace category, and cb's call with the internal timer functions.
func (m *debuglogMod) timerInit(st js.Value) error {
	const name = "init"
	return m.u.in(m.site(name, 459, 5), js.Value{}, js.Value{}, func() error {
		set, err := st.GetIndex(twSet)
		if err != nil {
			return err
		}
		key := set.String()
		if _, ok := m.stores[key]; !ok {
			store, err := m.r.NewMap()
			if err != nil {
				return err
			}
			m.stores[key] = store.Keep()
		}
		if err := m.emitWarningIfNeeded(key); err != nil {
			return err
		}
		m.at(name, 460, 31)
		enabled, err := m.testEnabled(set)
		if err != nil {
			return err
		}
		category, err := st.GetIndex(twCategory)
		if err != nil {
			return err
		}
		m.at(name, 461, 27)
		buf, err := m.u.call(m.categoryBuffer, category)
		if err != nil {
			return err
		}
		if err := st.SetIndex(twBuffer, buf); err != nil {
			return err
		}
		flags := int32(kNone)
		if !enabled {
			flags |= kSkipLog
		}
		off, err := m.traceOff(buf)
		if err != nil {
			return err
		}
		if off {
			flags |= kSkipTrace
		}
		if err := st.SetIndex(twFlags, m.r.Number(float64(flags))); err != nil {
			return err
		}
		cb, err := st.GetIndex(twCb)
		if err != nil {
			return err
		}
		fns := make([]js.Value, 3)
		for i := range fns {
			if fns[i], err = st.GetIndex(int64(twInternal + i)); err != nil {
				return err
			}
		}
		m.at(name, 473, 5)
		if !cb.IsFunction() {
			return m.r.ThrowTypeError("cb is not a function")
		}
		_, err = m.r.Call(cb, js.Value{}, fns...)
		return err
	})
}

// traceOff is traceCategoryBuffer[0] === 0.
func (m *debuglogMod) traceOff(buf js.Value) (bool, error) {
	b, err := buf.GetIndex(0)
	if err != nil {
		return false, err
	}
	return b.StrictEquals(m.r.Number(0)), nil
}

// internalTimer is internalStartTimer, internalEndTimer or internalLogTimer, called with this.
func (m *debuglogMod) internalTimer(k timerKind, st, this, logLabel, traceLabel, args js.Value) error {
	sp := timerSpecs[k]
	return m.u.in(m.site(sp.internal, sp.line, 5), this, js.Value{}, func() error {
		flags, err := m.timerFlags(st)
		if err != nil {
			return err
		}
		flags &^= kSkipTrace
		buf, err := st.GetIndex(twBuffer)
		if err != nil {
			return err
		}
		off, err := m.traceOff(buf)
		if err != nil {
			return err
		}
		if off {
			flags |= kSkipTrace
		}
		if err := st.SetIndex(twFlags, m.r.Number(float64(flags))); err != nil {
			return err
		}
		if flags&kSkipAll == kSkipAll {
			return nil
		}
		set, err := st.GetIndex(twSet)
		if err != nil {
			return err
		}
		category, err := st.GetIndex(twCategory)
		if err != nil {
			return err
		}
		store := mapStore{m.stores[set.String()]}
		impl, fl := m.u.str(sp.impl), m.r.Number(float64(flags))
		switch k {
		case timerStart:
			return m.time(js.Value{}, js.Value{}, store, category, impl, fl, logLabel, traceLabel)
		case timerEnd:
			return m.timeEnd(js.Value{}, js.Value{}, store, category, impl, fl, logImp{set: set}, logLabel, traceLabel)
		}
		return m.timeLog(js.Value{}, js.Value{}, store, category, impl, fl, logImp{set: set}, logLabel, traceLabel, args)
	})
}
