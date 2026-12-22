package process

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/process/report (lib/internal/process/report.js): process.report over the report binding,
// and the signal handler --report-on-signal adds. Each function runs in node's frame.

func init() { builtin.RegisterInternal("internal/process/report", loadReportLib) }

type reportLib struct {
	p    *proc
	l    *goutil.Lib
	f    *goutil.Frames
	ps   *reportProcess
	opts *reportOptions

	jsonParse, errSynthetic, getValidatedPath js.Value
	writeReport, getReport, add, remove       js.Value
	handler                                   js.Value
}

func loadReportLib(r *js.Runtime, module js.Value) error {
	p, err := procOf(r)
	if err != nil {
		return err
	}
	m := &reportLib{p: p, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/process/report"),
		ps: reportProcessOf(r), opts: reportOptionsOf(r)}
	if err := builtin.Take(r, m.l, builtin.Prim(&m.jsonParse, "JSONParse"),
		builtin.Imp("internal/errors", &m.errSynthetic, "codes", "ERR_SYNTHETIC"),
		builtin.Imp("internal/fs/utils", &m.getValidatedPath, "getValidatedPath"),
		builtin.Imp("internal/validators", nil), builtin.Bind("report", nil)); err != nil {
		return err
	}
	report, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := m.l.Functions(
		goutil.Declare(&m.add, "addSignalHandler", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.in("addSignalHandler", 118, 3, c.This, m.add, func(x *goutil.Run) js.Value {
				m.addSignalHandler(x, c.Argument(0))
				return js.Value{}
			})
		}),
		goutil.Declare(&m.remove, "removeSignalHandler", 0, func(c js.FunctionCall) (js.Value, error) {
			return m.in("removeSignalHandler", 127, 3, c.This, m.remove, func(x *goutil.Run) js.Value {
				m.removeSignalHandler(x)
				return js.Value{}
			})
		}),
		goutil.Declare(&m.handler, "signalHandler", 1, func(c js.FunctionCall) (js.Value, error) {
			// nr.writeReport(sig, 'Signal', null, ''): the signal's name as the event, and '' the error.
			empty, err := r.ToValue("")
			if err != nil {
				return js.Value{}, err
			}
			p.triggerReport(reportRequest{message: c.Argument(0).String(), trigger: "Signal", err: empty, hasErr: true}, "")
			return js.Value{}, nil
		}),
	); err != nil {
		return err
	}
	m.writeReport, err = r.NewScopedMethod("writeReport", 2, m.writeReportJS)
	if err != nil {
		return err
	}
	m.getReport, err = r.NewScopedMethod("getReport", 1, m.getReportJS)
	if err != nil {
		return err
	}
	if err := report.DefineDataProperty("writeReport", m.writeReport, true, true, true); err != nil {
		return err
	}
	if err := report.DefineDataProperty("getReport", m.getReport, true, true, true); err != nil {
		return err
	}
	for _, a := range m.accessors() {
		get, err := r.NewScopedMethod("get "+a.name, 0, a.get)
		if err != nil {
			return err
		}
		set, err := r.NewScopedMethod("set "+a.name, 1, a.set)
		if err != nil {
			return err
		}
		if err := report.DefineAccessorProperty(a.name, get, set, true, true); err != nil {
			return err
		}
	}
	exports, err := m.l.Scope("addSignalHandler", m.add, "report", report)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func (m *reportLib) in(name string, line, col int, this, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return m.l.In(m.f, name, line, col, this, callee, body)
}

func (m *reportLib) validate(x *goutil.Run, line, col int, v util.Validator, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return util.Validate(m.p.r, v, args...) })
}

// writeReportJS is report.writeReport([file][, err]): the report of err, or of where it was called,
// written to file, else where the options say; it returns the file's name.
func (m *reportLib) writeReportJS(c js.FunctionCall) (js.Value, error) {
	file, err := c.Argument(0), c.Argument(1)
	return m.in("writeReport", 21, 9, c.This, m.writeReport, func(x *goutil.Run) js.Value {
		if file.IsObject() {
			err, file = file, js.Value{}
		} else if !file.IsUndefined() {
			m.validate(x, 25, 7, util.ValidateString, file, x.Str("file"))
			file = x.Call(26, 14, m.getValidatedPath, js.Value{}, "getValidatedPath", file)
		}
		if err.IsUndefined() {
			err = x.Construct(30, 13, m.errSynthetic)
		} else {
			m.validate(x, 32, 7, util.ValidateObject, err, x.Str("err"))
		}
		if x.Err != nil {
			return js.Value{}
		}
		var name string
		if file.IsString() {
			name = file.String()
		}
		return x.Text(m.p.triggerReport(reportRequest{message: "JavaScript API", trigger: "API", err: err, hasErr: true}, name))
	})
}

// getReportJS is report.getReport([err]): the report of err, or of where it was called, as an object.
func (m *reportLib) getReportJS(c js.FunctionCall) (js.Value, error) {
	err := c.Argument(0)
	return m.in("getReport", 38, 5, c.This, m.getReport, func(x *goutil.Run) js.Value {
		if err.IsUndefined() {
			err = x.Construct(39, 13, m.errSynthetic)
		} else {
			m.validate(x, 41, 7, util.ValidateObject, err, x.Str("err"))
		}
		if x.Err != nil {
			return js.Value{}
		}
		json := m.p.nodeReport(reportRequest{message: "JavaScript API", trigger: "GetReport", err: err, hasErr: err.IsObject()})
		return x.Prim(43, 12, m.jsonParse, x.Text(json))
	})
}

type reportAccessor struct {
	name     string
	get, set js.Func
}

// accessors are report's accessors, in its order: each getter reads the binding's option, each
// setter validates the value first.
func (m *reportLib) accessors() []reportAccessor {
	r := m.p.r
	shared := func(fn func()) {
		m.ps.mu.Lock()
		defer m.ps.mu.Unlock()
		fn()
	}
	str := func(name string, line int, s *string, isShared bool) reportAccessor {
		return reportAccessor{name, func(js.FunctionCall) (js.Value, error) {
			v := *s
			if isShared {
				shared(func() { v = *s })
			}
			return r.ToValue(v)
		}, func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0)
			return m.in("set "+name, line, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				m.validate(x, line, 5, util.ValidateString, v, x.Str(name))
				if x.Err == nil {
					shared(func() { *s = v.String() })
				}
				return js.Value{}
			})
		}}
	}
	boolean := func(name, param string, line int, b *bool, isShared bool, after func(x *goutil.Run)) reportAccessor {
		return reportAccessor{name, func(js.FunctionCall) (js.Value, error) {
			v := *b
			if isShared {
				shared(func() { v = *b })
			}
			return r.Bool(v), nil
		}, func(c js.FunctionCall) (js.Value, error) {
			v := c.Argument(0)
			return m.in("set "+name, line, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
				m.validate(x, line, 5, util.ValidateBoolean, v, x.Str(param))
				if x.Err != nil {
					return js.Value{}
				}
				if isShared {
					shared(func() { *b = v.ToBoolean() })
				} else {
					*b = v.ToBoolean()
				}
				if after != nil {
					after(x)
				}
				return js.Value{}
			})
		}}
	}
	signal := reportAccessor{"signal", func(js.FunctionCall) (js.Value, error) {
		return r.ToValue(m.opts.signal)
	}, func(c js.FunctionCall) (js.Value, error) {
		sig := c.Argument(0)
		return m.in("set signal", 77, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
			m.validate(x, 77, 5, util.ValidateSignalName, sig, x.Str("signal"))
			x.Call(78, 5, m.remove, js.Value{}, "removeSignalHandler")
			x.Call(79, 5, m.add, js.Value{}, "addSignalHandler", sig)
			if x.Err == nil {
				m.opts.signal = sig.String()
			}
			return js.Value{}
		})
	}}
	onSignal := boolean("reportOnSignal", "trigger", 94, &m.opts.onSignal, false, func(x *goutil.Run) {
		x.Call(97, 5, m.remove, js.Value{}, "removeSignalHandler")
		x.Call(98, 5, m.add, js.Value{}, "addSignalHandler")
	})
	return []reportAccessor{
		str("directory", 49, &m.ps.directory, true),
		str("filename", 56, &m.ps.filename, true),
		boolean("compact", "compact", 63, &m.ps.compact, true, nil),
		boolean("excludeNetwork", "excludeNetwork", 70, &m.opts.excludeNetwork, false, nil),
		signal,
		boolean("reportOnFatalError", "trigger", 86, &m.ps.onFatalError, true, nil),
		onSignal,
		boolean("reportOnUncaughtException", "trigger", 104, &m.opts.onUncaught, false, nil),
		boolean("excludeEnv", "excludeEnv", 112, &m.opts.excludeEnv, false, nil),
	}
}

// addSignalHandler is addSignalHandler(sig): with reportOnSignal, a report on sig, or on the
// option's signal for a sig that is not a string.
func (m *reportLib) addSignalHandler(x *goutil.Run, sig js.Value) {
	if !m.opts.onSignal {
		return
	}
	if !sig.IsString() {
		sig = x.Str(m.opts.signal)
	}
	x.Invoke(122, 13, m.p.o, "on", "process.on", sig, m.handler)
}

// removeSignalHandler takes the handler off the option's signal.
func (m *reportLib) removeSignalHandler(x *goutil.Run) {
	if sig := m.opts.signal; sig != "" {
		x.Invoke(130, 13, m.p.o, "removeListener", "process.removeListener", x.Str(sig), m.handler)
	}
}
