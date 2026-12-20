package child_process

import (
	"math"
	"slices"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// lib/child_process.js: fork, exec, execFile, spawn and their sync forms, over internal/child_process.

const maxBuffer = 1024 * 1024

var (
	spawnOptsLit  = goutil.NewLiteral("cwd", "env", "gid", "shell", "signal", "uid", "windowsHide", "windowsVerbatimArguments")
	execScopeLit  = goutil.NewLiteral("child", "options", "callback", "args", "encoding", "stdout", "stderr", "stdoutLen", "stderrLen", "killed", "exited", "timeoutId", "ex", "cmd", "delayedKill")
	errPropsLit   = goutil.NewLiteral("code", "killed", "signal")
	causeLit      = goutil.NewLiteral("cause")
	resolvedLit   = goutil.NewLiteral("stdout", "stderr")
	origLit       = goutil.NewLiteral("orig")
	resolversLit  = goutil.NewLiteral("resolve", "reject")
	timerScopeLit = goutil.NewLiteral("child", "killSignal", "timeoutId")
	abortScopeLit = goutil.NewLiteral("child", "killSignal", "options")
	controlLit    = goutil.NewLiteral("control")
	zosEnv        = []string{"_BPXK_AUTOCVT", "_CEE_RUNOPTS", "_TAG_REDIR_ERR", "_TAG_REDIR_IN", "_TAG_REDIR_OUT", "STEPLIB", "LIBPATH", "_EDC_SIG_DFLT", "_EDC_SUSV3"}
)

func loadChildProcess(r *js.Runtime, module js.Value) error {
	m, err := cpOf(r)
	if err != nil {
		return err
	}
	if err := m.makePublic(); err != nil {
		return err
	}
	return module.Set("exports", m.cpExports)
}

func (m *cpMod) makePublic() error {
	if !m.cpExports.IsUndefined() {
		return nil
	}
	r := m.r
	m.fp = goutil.NewFrames(r, publicScript)
	var promisify js.Value
	if err := builtin.Take(m.r, m.l,
		builtin.Imp("internal/util", &m.getSystemErrorName, "getSystemErrorName"),
		builtin.Imp("internal/util", &m.kEmptyObject, "kEmptyObject"),
		builtin.Imp("internal/util", &promisify, "promisify"),
		builtin.Imp("internal/util/types", nil),
		builtin.Imp("internal/util/debuglog", nil),
		builtin.Imp("buffer", &m.bufferCtor, "Buffer"),
		builtin.Bind("pipe_wrap", nil),
		builtin.Imp("internal/errors", &m.abortError, "AbortError"),
		builtin.Imp("internal/errors", &m.genericNodeError, "genericNodeError"),
		builtin.Imp("timers", &m.clearTimeout, "clearTimeout"),
		builtin.Imp("timers", &m.setTimeout, "setTimeout"),
		builtin.Imp("internal/fs/utils", &m.getValidatedPath, "getValidatedPath"),
		builtin.Imp("internal/validators", nil),
		builtin.Imp("internal/child_process", &m.internalExports),
	); err != nil {
		return err
	}
	m.debug = builtin.Debuglog(r, "child_process")
	custom, err := m.l.Get(promisify, "custom")
	if err := keepValue(&m.promisifyCustom, custom, err); err != nil {
		return err
	}
	platform, err := m.l.Get(m.process(), "platform")
	if err != nil {
		return err
	}
	m.isZOS = goutil.Is(platform, "os390")
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.includes, "ArrayPrototypeIncludes"}, {&m.join, "ArrayPrototypeJoin"},
		{&m.lastIndexOf, "ArrayPrototypeLastIndexOf"}, {&m.pushApply, "ArrayPrototypePushApply"},
		{&m.sort, "ArrayPrototypeSort"}, {&m.splice, "ArrayPrototypeSplice"}, {&m.unshift, "ArrayPrototypeUnshift"},
		{&m.objectAssign, "ObjectAssign"}, {&m.hasOwn, "ObjectPrototypeHasOwnProperty"}, {&m.promiseWithResolvers, "PromiseWithResolvers"},
		{&m.regExpExec, "RegExpPrototypeExec"}, {&m.stringSlice, "StringPrototypeSlice"},
		{&m.toUpperCase, "StringPrototypeToUpperCase"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return err
		}
	}
	m.pubFn = map[string]js.Value{}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		body   js.Func
	}{
		{"_forkChild", 2, m.forkChildFn}, {"ChildProcess", 0, nil}, {"exec", 3, m.execFn}, {"execFile", 4, m.execFileFn},
		{"execFileSync", 3, m.execFileSyncFn}, {"execSync", 2, m.execSyncFn}, {"fork", 1, m.forkFn},
		{"spawn", 3, m.spawnFn2}, {"spawnSync", 3, m.spawnSyncFn2},
	} {
		if f.body == nil {
			if err := m.l.Define(exports, f.name, m.childProcess); err != nil {
				return err
			}
			continue
		}
		v, err := m.l.Function(f.name, f.length, f.body)
		if err != nil {
			return err
		}
		v = v.Keep()
		m.pubFn[f.name] = v
		if err := goutil.AddBody(r, v, f.body); err != nil {
			return err
		}
		if err := m.l.Define(exports, f.name, v); err != nil {
			return err
		}
	}
	for _, name := range []string{"exec", "execFile"} {
		scope, err := m.l.New(origLit, m.pubFn[name])
		if err != nil {
			return err
		}
		fn, err := m.l.Closure(&m.promisifiedT, "", 0, m.promisifiedFn, scope, false)
		if err != nil {
			return err
		}
		if err := m.pubFn[name].DefineDataProperty(m.promisifyCustom, fn, false, false, false); err != nil {
			return err
		}
	}
	m.cpExports = exports.Keep()
	return nil
}

// typeofObject is typeof v === 'object' for a v that is not null.
func typeofObject(v js.Value) bool { return v.IsObject() && !v.IsFunction() }

// sub runs body as the function name of node:child_process, called with no receiver at line:col of
// the running function; at is where body starts.
func (m *cpMod) sub(x *goutil.Run, line, col int, name string, atLine, atCol int, body func(y *goutil.Run) js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.run(m.fp, name, atLine, atCol, js.Value{}, js.Value{}, body)
	})
}

// nullObject is { __proto__: null }.
func (m *cpMod) nullObject(x *goutil.Run) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	o, err := m.r.NewObjectWithPrototype(x.Null())
	x.Fail(err)
	return o
}

// spreadInto is `...src` into the object literal o, src at line:col.
func (m *cpMod) spreadInto(x *goutil.Run, line, col int, o, src js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, o.CopyDataProperties(src) })
}

// spread is the items of `...v` in an array literal or a call, v at line:col.
func (m *cpMod) spread(x *goutil.Run, line, col int, v js.Value) []js.Value {
	if x.Err != nil {
		return nil
	}
	var items []js.Value
	site := m.fp.Site(x.Name, line, col)
	x.At(line, col)
	x.Fail(m.r.ForOfAt(v, js.ForOfSites{Iterator: site, Next: site}, func(item js.Value) error {
		items = append(items, item)
		return nil
	}))
	return items
}

// throwCode is `throw new codes[code](...args)`, the new at line:col.
func (m *cpMod) throwCode(x *goutil.Run, line, col int, code string, args ...js.Value) js.Value {
	e := m.newCode(x, line, col, code, args...)
	if x.Err == nil {
		x.Fail(m.r.Throw(e))
	}
	return js.Value{}
}

// strs is an array of the strings ss.
func strs(x *goutil.Run, ss ...string) js.Value {
	items := make([]js.Value, len(ss))
	for i, s := range ss {
		items[i] = x.Str(s)
	}
	return x.Array(items...)
}

// fork(modulePath, args = [], options).
func (m *cpMod) forkFn(c js.FunctionCall) (js.Value, error) {
	modulePath, args, options := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fp, "fork", 123, 16, c.This, m.pubFn["fork"], func(x *goutil.Run) js.Value {
		if args.IsUndefined() {
			args = x.Array()
		}
		modulePath = x.Call(123, 16, m.getValidatedPath, js.Value{}, "getValidatedPath", modulePath, x.Str("modulePath"))
		switch {
		case args.IsNullish():
			args = x.Array()
		case typeofObject(args) && !x.Prim(130, 43, m.isArray, args).ToBoolean():
			options, args = args, x.Array()
		default:
			m.validate(x, 134, 5, util.ValidateArray, args, x.Str("args"))
		}
		if !options.IsNullish() {
			m.validate(x, 138, 5, util.ValidateObject, options, x.Str("options"))
		}
		o := m.nullObject(x)
		m.spreadInto(x, 140, 35, o, options)
		x.Fail(m.l.Set(o, "shell", x.Bool(false)))
		options = o
		if !x.Get(141, 12, options, "execPath").ToBoolean() {
			x.Set(141, 12, options, "execPath", x.Get(141, 33, m.process(), "execPath"))
		}
		m.nullCheck(x, 142, 3, x.Get(142, 37, options, "execPath"), x.Str("options.execPath"))
		execArgv := x.Get(145, 22, options, "execArgv")
		if !execArgv.ToBoolean() {
			execArgv = x.Get(145, 42, m.process(), "execArgv")
		}
		m.nullChecks(x, 146, 3, execArgv, "options.execArgv")
		if x.Err == nil && execArgv.StrictEquals(x.Get(148, 28, m.process(), "execArgv")) && !x.Get(148, 48, m.process(), "_eval").IsNullish() {
			index := num(x.Prim(149, 19, m.lastIndexOf, execArgv, x.Get(149, 63, m.process(), "_eval")))
			if index > 0 {
				execArgv = x.Prim(152, 18, m.slice, execArgv)
				x.Prim(153, 7, m.splice, execArgv, x.Number(index-1), x.Number(2))
			}
		}
		items := m.spread(x, 157, 14, execArgv)
		items = append(items, modulePath)
		args = x.Array(append(items, m.spread(x, 157, 39, args)...)...)
		switch {
		case x.Get(159, 22, options, "stdio").IsString():
			x.Set(160, 13, options, "stdio", x.CallFn(160, 21, m.fn["stdioStringToArray"], js.Value{}, "stdioStringToArray", x.Get(160, 48, options, "stdio"), x.Str("ipc")))
		case !x.Prim(161, 15, m.isArray, x.Get(161, 36, options, "stdio")).ToBoolean():
			mode := "inherit"
			if x.Get(165, 15, options, "silent").ToBoolean() {
				mode = "pipe"
			}
			x.Set(164, 13, options, "stdio", x.CallFn(164, 21, m.fn["stdioStringToArray"], js.Value{}, "stdioStringToArray", x.Str(mode), x.Str("ipc")))
		case !x.Prim(167, 15, m.includes, x.Get(167, 46, options, "stdio"), x.Str("ipc")).ToBoolean():
			return m.throwCode(x, 168, 11, "ERR_CHILD_PROCESS_IPC_REQUIRED", x.Str("options.stdio"))
		}
		file := x.Get(171, 24, options, "execPath")
		return x.Do(171, 10, func() (js.Value, error) { return m.spawn(js.Value{}, file, args, options) })
	})
}

// _forkChild(fd, serializationMode): process.send and the channel of a child fork started.
func (m *cpMod) forkChildFn(c js.FunctionCall) (js.Value, error) {
	fd, mode := c.Argument(0), c.Argument(1)
	return m.run(m.fp, "_forkChild", 176, 13, c.This, m.pubFn["_forkChild"], func(x *goutil.Run) js.Value {
		p := x.Construct(176, 13, m.pipe, m.pipeIPC)
		x.Invoke(177, 5, p, "open", "p.open", fd)
		x.Invoke(178, 5, p, "unref", "p.unref")
		control := x.CallFn(179, 19, m.fn["setupChannel"], js.Value{}, "setupChannel", m.process(), p, mode)
		scope := x.New(controlLit, control)
		x.Invoke(180, 11, m.process(), "on", "process.on", x.Str("newListener"), x.Closure(&m.onNewListenerT, "onNewListener", 1, m.onNewListenerFn, scope, true))
		x.Invoke(183, 11, m.process(), "on", "process.on", x.Str("removeListener"), x.Closure(&m.onRemoveListenerT, "onRemoveListener", 1, m.onRemoveListenerFn, scope, true))
		return js.Value{}
	})
}

func (m *cpMod) onNewListenerFn(c js.FunctionCall) (js.Value, error) {
	return m.channelListener(c, "onNewListener", 181, "refCounted")
}

func (m *cpMod) onRemoveListenerFn(c js.FunctionCall) (js.Value, error) {
	return m.channelListener(c, "onRemoveListener", 184, "unrefCounted")
}

// channelListener is onNewListener or onRemoveListener: control[method]() for a 'message' or
// 'disconnect' listener.
func (m *cpMod) channelListener(c js.FunctionCall, name string, line int, method string) (js.Value, error) {
	scope, event := c.Data, c.Argument(0)
	return m.run(m.fp, name, line, 62, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if goutil.Is(event, "message") || goutil.Is(event, "disconnect") {
			x.Invoke(line, 62, m.l.Var(scope, "control"), method, "control."+method)
		}
		return js.Value{}
	})
}

// normalizeExecArgs(command, options, callback) at line:col: the file, options and callback exec
// runs execFile with.
func (m *cpMod) normalizeExecArgs(x *goutil.Run, line, col int, command, options, callback js.Value) (file, opts, cb js.Value) {
	m.sub(x, line, col, "normalizeExecArgs", 189, 3, func(y *goutil.Run) js.Value {
		m.validate(y, 189, 3, util.ValidateString, command, y.Str("command"))
		m.nullCheck(y, 190, 3, command, y.Str("command"))
		if options.IsFunction() {
			callback, options = options, js.Value{}
		}
		o := m.nullObject(y)
		m.spreadInto(y, 198, 35, o, options)
		shell := y.Bool(true)
		if y.Get(199, 34, o, "shell").IsString() {
			shell = y.Get(199, 63, o, "shell")
		}
		y.Set(199, 11, o, "shell", shell)
		file, opts, cb = command, o, callback
		return js.Value{}
	})
	return file, opts, cb
}

// exec(command, options, callback).
func (m *cpMod) execFn(c js.FunctionCall) (js.Value, error) {
	return m.run(m.fp, "exec", 232, 16, c.This, m.pubFn["exec"], func(x *goutil.Run) js.Value {
		file, options, callback := m.normalizeExecArgs(x, 232, 16, c.Argument(0), c.Argument(1), c.Argument(2))
		return x.Invoke(233, 25, m.cpExports, "execFile", "module.exports.execFile", file, options, callback)
	})
}

// promisifiedFn is the function customPromiseExecFunction(orig) makes, exec's and execFile's
// [util.promisify.custom]: orig's child on a promise of its stdout and stderr.
func (m *cpMod) promisifiedFn(c js.FunctionCall) (js.Value, error) {
	orig := m.l.Var(c.Data, "orig")
	return m.run(m.fp, "", 240, 42, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		resolvers := x.Prim(240, 42, m.promiseWithResolvers)
		promise, resolve, reject := x.Get(240, 11, resolvers, "promise"), x.Get(240, 20, resolvers, "resolve"), x.Get(240, 29, resolvers, "reject")
		items := m.spread(x, 242, 29, x.Array(c.Arguments...))
		cb := x.Closure(&m.promisifyCbT, "", 3, m.promisifyCbFn, x.New(resolversLit, resolve, reject), false)
		child := x.Call(242, 21, orig, js.Value{}, "orig", append(items, cb)...)
		x.Set(242, 13, promise, "child", child)
		return promise
	})
}

func (m *cpMod) promisifyCbFn(c js.FunctionCall) (js.Value, error) {
	scope, e, stdout, stderr := c.Data, c.Argument(0), c.Argument(1), c.Argument(2)
	return m.run(m.fp, "", 243, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if !e.IsNull() {
			x.Set(244, 13, e, "stdout", stdout)
			x.Set(245, 13, e, "stderr", stderr)
			x.Call(246, 9, m.l.Var(scope, "reject"), js.Value{}, "reject", e)
			return js.Value{}
		}
		x.Call(248, 9, m.l.Var(scope, "resolve"), js.Value{}, "resolve", x.New(resolvedLit, stdout, stderr))
		return js.Value{}
	})
}

// normalizeExecFileArgs(file, args, options, callback) at line:col.
func (m *cpMod) normalizeExecFileArgs(x *goutil.Run, line, col int, file, args, options, callback js.Value) (js.Value, js.Value, js.Value, js.Value) {
	m.sub(x, line, col, "normalizeExecFileArgs", 263, 7, func(y *goutil.Run) js.Value {
		switch {
		case y.Prim(263, 7, m.isArray, args).ToBoolean():
			args = y.Prim(264, 12, m.slice, args)
		case !args.IsNullish() && typeofObject(args):
			callback, options, args = options, args, y.Null()
		case args.IsFunction():
			callback, options, args = args, y.Null(), y.Null()
		}
		if args.IsNullish() {
			args = y.Array()
		}
		if options.IsFunction() {
			callback = options
		} else if !options.IsNullish() {
			m.validate(y, 280, 5, util.ValidateObject, options, y.Str("options"))
		}
		if options.IsNullish() {
			options = m.kEmptyObject
		}
		if !callback.IsNullish() {
			m.validate(y, 286, 5, util.ValidateFunction, callback, y.Str("callback"))
		}
		if !y.Get(290, 15, options, "argv0").IsNullish() {
			m.validate(y, 291, 5, util.ValidateString, y.Get(291, 28, options, "argv0"), y.Str("options.argv0"))
			m.nullCheck(y, 292, 5, y.Get(292, 39, options, "argv0"), y.Str("options.argv0"))
		}
		return js.Value{}
	})
	return file, args, options, callback
}

// execFile(file, args, options, callback).
func (m *cpMod) execFileFn(c js.FunctionCall) (js.Value, error) {
	return m.run(m.fp, "execFile", 324, 40, c.This, m.pubFn["execFile"], func(x *goutil.Run) js.Value {
		file, args, options, callback := m.normalizeExecFileArgs(x, 324, 40, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		o := m.nullObject(x)
		for _, d := range []struct {
			key string
			v   js.Value
		}{
			{"encoding", x.Str("utf8")}, {"timeout", x.Number(0)}, {"maxBuffer", x.Number(maxBuffer)},
			{"killSignal", x.Str("SIGTERM")}, {"cwd", x.Null()}, {"env", x.Null()}, {"shell", x.Bool(false)},
		} {
			x.Fail(m.l.Set(o, d.key, d.v))
		}
		m.spreadInto(x, 335, 8, o, options)
		options = o
		m.validateTimeout(x, 339, 3, x.Get(339, 27, options, "timeout"))
		m.validateMaxBuffer(x, 342, 3, x.Get(342, 29, options, "maxBuffer"))
		x.Set(344, 11, options, "killSignal", m.sanitizeKillSignal(x, 344, 24, x.Get(344, 51, options, "killSignal")))
		spawnOpts := x.New(spawnOptsLit, x.Get(347, 18, options, "cwd"), x.Get(348, 18, options, "env"),
			x.Get(349, 18, options, "gid"), x.Get(350, 20, options, "shell"), x.Get(351, 21, options, "signal"),
			x.Get(352, 18, options, "uid"), x.Bool(x.Get(353, 28, options, "windowsHide").ToBoolean()),
			x.Bool(x.Get(354, 41, options, "windowsVerbatimArguments").ToBoolean()))
		child := x.Do(346, 17, func() (js.Value, error) { return m.spawn(js.Value{}, file, args, spawnOpts) })
		encoding := x.Null()
		if !goutil.Is(x.Get(360, 15, options, "encoding"), "buffer") {
			isEncoding := x.Get(360, 47, m.bufferCtor, "isEncoding")
			if x.CallFn(360, 47, isEncoding, m.bufferCtor, "Buffer.isEncoding", x.Get(360, 66, options, "encoding")).ToBoolean() {
				encoding = x.Get(361, 24, options, "encoding")
			}
		}
		scope := x.New(execScopeLit, child, options, callback, args, encoding, x.Array(), x.Array(), x.Number(0), x.Number(0),
			x.Bool(false), x.Bool(false), js.Value{}, x.Null(), file, js.Value{})
		if x.Gt(452, 23, x.Get(452, 15, options, "timeout"), x.Number(0)) {
			kill := x.Closure(&m.delayedKillT, "delayedKill", 0, m.delayedKillFn, scope, true)
			x.Fail(m.l.Set(scope, "delayedKill", kill))
			x.Fail(m.l.Set(scope, "timeoutId", x.Call(453, 17, m.setTimeout, js.Value{}, "setTimeout", kill, x.Get(456, 16, options, "timeout"))))
		}
		for _, s := range []struct {
			name string
			line int
			fn   string
			t    **js.FunctionTemplate
			body js.Func
		}{{"stdout", 459, "onChildStdout", &m.onStdoutT, m.onChildStdoutFn}, {"stderr", 489, "onChildStderr", &m.onStderrT, m.onChildStderrFn}} {
			if !x.Get(s.line, 13, child, s.name).ToBoolean() {
				continue
			}
			if encoding.ToBoolean() {
				x.Invoke(s.line+2, 20, x.Get(s.line+2, 13, child, s.name), "setEncoding", "child."+s.name+".setEncoding", encoding)
			}
			listener := x.Closure(s.t, s.fn, 1, s.body, scope, true)
			x.Invoke(s.line+4, 18, x.Get(s.line+4, 11, child, s.name), "on", "child."+s.name+".on", x.Str("data"), listener)
		}
		x.Invoke(518, 9, child, "addListener", "child.addListener", x.Str("close"), x.Closure(&m.exithandlerT, "exithandler", 2, m.exithandlerFn, scope, true))
		x.Invoke(519, 9, child, "addListener", "child.addListener", x.Str("error"), x.Closure(&m.errorhandlerT, "errorhandler", 1, m.errorhandlerFn, scope, true))
		return child
	})
}

func (m *cpMod) exithandlerFn(c js.FunctionCall) (js.Value, error) {
	return m.exithandler(c.This, c.Data, c.Argument(0), c.Argument(1))
}

// exithandler(code, signal): execFile's callback with what the child wrote, or the error it failed
// with, once.
func (m *cpMod) exithandler(this, scope, code, signal js.Value) (js.Value, error) {
	return m.run(m.fp, "exithandler", 376, 9, this, js.Value{}, func(x *goutil.Run) js.Value {
		if m.l.Var(scope, "exited").ToBoolean() {
			return js.Value{}
		}
		x.Fail(m.l.Set(scope, "exited", x.Bool(true)))
		if timeoutID := m.l.Var(scope, "timeoutId"); timeoutID.ToBoolean() {
			x.Call(380, 7, m.clearTimeout, js.Value{}, "clearTimeout", timeoutID)
			x.Fail(m.l.Set(scope, "timeoutId", x.Null()))
		}
		callback := m.l.Var(scope, "callback")
		if !callback.ToBoolean() {
			return js.Value{}
		}
		encoding, child := m.l.Var(scope, "encoding"), m.l.Var(scope, "child")
		merge := func(line int, name string) js.Value {
			chunks := m.l.Var(scope, name)
			if encoding.ToBoolean() {
				return x.Prim(line+2, 16, m.join, chunks, x.Str(""))
			}
			if s := x.Get(line, 15, child, name); x.Err == nil && !s.IsNullish() && x.Get(line, 23, s, "readableEncoding").ToBoolean() {
				return x.Prim(line+2, 16, m.join, chunks, x.Str(""))
			}
			return x.Invoke(line+4, 23, m.bufferCtor, "concat", "Buffer.concat", chunks)
		}
		stdout := merge(391, "stdout")
		stderr := merge(399, "stderr")
		ex := m.l.Var(scope, "ex")
		if x.Err == nil && !ex.ToBoolean() && goutil.IsNumber(code, 0) && signal.IsNull() {
			x.Call(407, 7, callback, js.Value{}, "callback", x.Null(), stdout, stderr)
			return js.Value{}
		}
		cmd := m.l.Var(scope, "cmd")
		if args := m.l.Var(scope, "args"); !args.IsNullish() && x.Get(411, 15, args, "length").ToBoolean() {
			joined := x.Prim(412, 18, m.join, args, x.Str(" "))
			cmd = x.Add(412, 11, cmd, x.Text(" "+joined.String()))
			x.Fail(m.l.Set(scope, "cmd", cmd))
		}
		if !ex.ToBoolean() {
			msg := x.Text("Command failed: " + cmd.String() + "\n" + x.ToStr(414, 56, stderr).String())
			errCode := code
			if x.Lt(415, 18, code, x.Number(0)) {
				errCode = x.Call(415, 24, m.getSystemErrorName, js.Value{}, "getSystemErrorName", code)
			}
			killed := x.Get(416, 21, child, "killed")
			if !killed.ToBoolean() {
				killed = m.l.Var(scope, "killed")
			}
			ex = x.Call(414, 12, m.genericNodeError, js.Value{}, "genericNodeError", msg, x.New(errPropsLit, errCode, killed, signal))
			x.Fail(m.l.Set(scope, "ex", ex))
		}
		x.Set(420, 8, ex, "cmd", cmd)
		x.Call(421, 5, callback, js.Value{}, "callback", ex, stdout, stderr)
		return js.Value{}
	})
}

// callExithandler is exithandler() at line:col of the running function.
func (m *cpMod) callExithandler(x *goutil.Run, line, col int, scope js.Value) {
	x.Do(line, col, func() (js.Value, error) { return m.exithandler(js.Value{}, scope, js.Value{}, js.Value{}) })
}

// destroyStdio is execFile's `if (child.stdout) child.stdout.destroy();` and stderr's, from line on.
func (m *cpMod) destroyStdio(x *goutil.Run, line int, child js.Value) {
	for i, name := range []string{"stdout", "stderr"} {
		l := line + 3*i
		if x.Get(l, 15, child, name).ToBoolean() {
			x.Invoke(l+1, 20, x.Get(l+1, 13, child, name), "destroy", "child."+name+".destroy")
		}
	}
}

// errorhandlerFn is errorhandler(e): the child failed, so its streams go and the callback has e.
func (m *cpMod) errorhandlerFn(c js.FunctionCall) (js.Value, error) {
	scope, e := c.Data, c.Argument(0)
	return m.run(m.fp, "errorhandler", 425, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Fail(m.l.Set(scope, "ex", e))
		m.destroyStdio(x, 427, m.l.Var(scope, "child"))
		m.callExithandler(x, 433, 5, scope)
		return js.Value{}
	})
}

// execKill is execFile's kill() called at line:col.
func (m *cpMod) execKill(x *goutil.Run, line, col int, scope js.Value) {
	m.sub(x, line, col, "kill", 437, 15, func(y *goutil.Run) js.Value {
		child := m.l.Var(scope, "child")
		m.destroyStdio(y, 437, child)
		y.Fail(m.l.Set(scope, "killed", y.Bool(true)))
		if y.Err != nil {
			return js.Value{}
		}
		y.Invoke(445, 13, child, "kill", "child.kill", y.Get(445, 26, m.l.Var(scope, "options"), "killSignal"))
		if y.Err != nil {
			e, ok := goutil.Thrown(y.Err)
			if !ok {
				return js.Value{}
			}
			y.Err = nil
			y.Fail(m.l.Set(scope, "ex", e))
			m.callExithandler(y, 448, 7, scope)
		}
		return js.Value{}
	})
}

func (m *cpMod) delayedKillFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fp, "delayedKill", 454, 7, c.This, m.l.Var(scope, "delayedKill"), func(x *goutil.Run) js.Value {
		m.execKill(x, 454, 7, scope)
		x.Fail(m.l.Set(scope, "timeoutId", x.Null()))
		return js.Value{}
	})
}

// onChildStdoutFn is onChildStdout(chunk): chunk kept, up to maxBuffer bytes in all.
func (m *cpMod) onChildStdoutFn(c js.FunctionCall) (js.Value, error) {
	scope, chunk := c.Data, c.Argument(0)
	return m.run(m.fp, "onChildStdout", 465, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		options, chunks := m.l.Var(scope, "options"), m.l.Var(scope, "stdout")
		if goutil.IsNumber(x.Get(465, 19, options, "maxBuffer"), math.Inf(1)) {
			x.Push(466, 9, chunks, chunk)
			return js.Value{}
		}
		encoding := x.Get(469, 37, x.Get(469, 30, m.l.Var(scope, "child"), "stdout"), "readableEncoding")
		length := m.chunkLength(x, 471, chunk, encoding)
		total := x.Add(475, 17, m.l.Var(scope, "stdoutLen"), length)
		x.Fail(m.l.Set(scope, "stdoutLen", total))
		if !x.Gt(477, 21, total, x.Get(477, 31, options, "maxBuffer")) {
			x.Push(484, 9, chunks, chunk)
			return js.Value{}
		}
		truncated := x.Sub(478, 48, x.Get(478, 38, options, "maxBuffer"), x.Sub(478, 61, total, length))
		var part js.Value
		if encoding.ToBoolean() {
			part = x.Prim(479, 37, m.stringSlice, chunk, x.Number(0), truncated)
		} else {
			part = x.Do(479, 37, func() (js.Value, error) {
				return m.run(m.fp, "", 474, 31, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
					return y.Invoke(474, 31, chunk, "slice", "buf.slice", m.spread(y, 474, 40, y.Array(y.Number(0), truncated))...)
				})
			})
		}
		x.Push(479, 9, chunks, part)
		x.Fail(m.l.Set(scope, "ex", m.newCode(x, 481, 14, "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", x.Str("stdout"))))
		m.execKill(x, 482, 9, scope)
		return js.Value{}
	})
}

// onChildStderrFn is onChildStderr(chunk), onChildStdout's twin for stderr.
func (m *cpMod) onChildStderrFn(c js.FunctionCall) (js.Value, error) {
	scope, chunk := c.Data, c.Argument(0)
	return m.run(m.fp, "onChildStderr", 495, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		options, chunks := m.l.Var(scope, "options"), m.l.Var(scope, "stderr")
		if goutil.IsNumber(x.Get(495, 19, options, "maxBuffer"), math.Inf(1)) {
			x.Push(496, 9, chunks, chunk)
			return js.Value{}
		}
		encoding := x.Get(499, 37, x.Get(499, 30, m.l.Var(scope, "child"), "stderr"), "readableEncoding")
		length := m.chunkLength(x, 501, chunk, encoding)
		total := x.Add(503, 17, m.l.Var(scope, "stderrLen"), length)
		x.Fail(m.l.Set(scope, "stderrLen", total))
		if !x.Gt(505, 21, total, x.Get(505, 31, options, "maxBuffer")) {
			x.Push(513, 9, chunks, chunk)
			return js.Value{}
		}
		truncated := x.Sub(506, 48, x.Get(506, 38, options, "maxBuffer"), x.Sub(506, 61, total, length))
		x.Push(507, 9, chunks, x.Invoke(508, 34, chunk, "slice", "chunk.slice", x.Number(0), truncated))
		x.Fail(m.l.Set(scope, "ex", m.newCode(x, 510, 14, "ERR_CHILD_PROCESS_STDIO_MAXBUFFER", x.Str("stderr"))))
		m.execKill(x, 511, 9, scope)
		return js.Value{}
	})
}

// chunkLength is `encoding ? Buffer.byteLength(chunk, encoding) : chunk.length`, from line on.
func (m *cpMod) chunkLength(x *goutil.Run, line int, chunk, encoding js.Value) js.Value {
	if encoding.ToBoolean() {
		return x.Invoke(line, 16, m.bufferCtor, "byteLength", "Buffer.byteLength", chunk, encoding)
	}
	return x.Get(line+1, 15, chunk, "length")
}

// copyProcessEnvToEnv(env, name, optionEnv) at line:col: process.env[name] into env unless the
// options' env has its own.
func (m *cpMod) copyProcessEnvToEnv(x *goutil.Run, line, col int, env js.Value, name string, optionEnv js.Value) {
	m.sub(x, line, col, "copyProcessEnvToEnv", 531, 15, func(y *goutil.Run) js.Value {
		key := y.Str(name)
		if !y.GetK(531, 18, y.Get(531, 15, m.process(), "env"), key).ToBoolean() {
			return js.Value{}
		}
		if optionEnv.ToBoolean() && y.Prim(533, 9, m.hasOwn, optionEnv, key).ToBoolean() {
			return js.Value{}
		}
		y.SetK(534, 8, env, key, y.GetK(534, 28, y.Get(534, 25, m.process(), "env"), key))
		return js.Value{}
	})
}

// normalizeSpawnArguments(file, args, options) at line:col: the options ChildProcess.spawn takes.
func (m *cpMod) normalizeSpawnArguments(x *goutil.Run, line, col int, file, args, options js.Value) js.Value {
	return m.sub(x, line, col, "normalizeSpawnArguments", 539, 3, func(y *goutil.Run) js.Value {
		m.validate(y, 539, 3, util.ValidateString, file, y.Str("file"))
		m.nullCheck(y, 540, 3, file, y.Str("file"))
		if y.Err != nil {
			return js.Value{}
		}
		if file.EqualsString("") {
			return m.throwCode(y, 543, 11, "ERR_INVALID_ARG_VALUE", y.Str("file"), file, y.Str("cannot be empty"))
		}
		switch {
		case y.Prim(545, 7, m.isArray, args).ToBoolean():
			args = y.Prim(546, 12, m.slice, args)
		case args.IsNullish():
			args = y.Array()
		case !typeofObject(args):
			return m.throwCode(y, 550, 11, "ERR_INVALID_ARG_TYPE", y.Str("args"), y.Str("object"), args)
		default:
			options, args = args, y.Array()
		}
		m.nullChecks(y, 556, 3, args, "args")
		if options.IsUndefined() {
			options = m.kEmptyObject
		} else {
			m.validate(y, 561, 5, util.ValidateObject, options, y.Str("options"))
		}
		o := m.nullObject(y)
		m.spreadInto(y, 563, 35, o, options)
		options = o
		cwd := y.Get(564, 21, options, "cwd")
		if !cwd.IsNullish() {
			cwd = y.Call(568, 11, m.getValidatedPath, js.Value{}, "getValidatedPath", cwd, y.Str("options.cwd"))
		}
		if !y.Get(572, 15, options, "detached").IsNullish() {
			m.validate(y, 573, 5, util.ValidateBoolean, y.Get(573, 29, options, "detached"), y.Str("options.detached"))
		}
		for _, id := range []struct {
			name string
			line int
		}{{"uid", 577}, {"gid", 582}} {
			if !y.Get(id.line, 15, options, id.name).IsNullish() && !m.validate(y, id.line, 31, util.IsInt32, y.Get(id.line, 47, options, id.name)).ToBoolean() {
				return m.throwCode(y, id.line+1, 11, "ERR_INVALID_ARG_TYPE", y.Str("options."+id.name), y.Str("int32"), y.Get(id.line+1, 45, options, id.name))
			}
		}
		if !y.Get(587, 15, options, "shell").IsNullish() && !y.Get(588, 22, options, "shell").IsBool() && !y.Get(589, 22, options, "shell").IsString() {
			return m.throwCode(y, 590, 11, "ERR_INVALID_ARG_TYPE", y.Str("options.shell"), strs(y, "boolean", "string"), y.Get(591, 67, options, "shell"))
		}
		if !y.Get(595, 15, options, "argv0").IsNullish() {
			m.validate(y, 596, 5, util.ValidateString, y.Get(596, 28, options, "argv0"), y.Str("options.argv0"))
			m.nullCheck(y, 597, 5, y.Get(597, 39, options, "argv0"), y.Str("options.argv0"))
		}
		if !y.Get(601, 15, options, "windowsHide").IsNullish() {
			m.validate(y, 602, 5, util.ValidateBoolean, y.Get(602, 29, options, "windowsHide"), y.Str("options.windowsHide"))
		}
		verbatim := y.Get(606, 9, options, "windowsVerbatimArguments")
		if !verbatim.IsNullish() {
			m.validate(y, 608, 5, util.ValidateBoolean, verbatim, y.Str("options.windowsVerbatimArguments"))
		}
		if y.Get(612, 15, options, "shell").ToBoolean() {
			file, args, verbatim = m.shellCommand(y, options, file, args, verbatim)
		}
		if argv0 := y.Get(639, 22, options, "argv0"); argv0.IsString() {
			y.Prim(640, 5, m.unshift, args, y.Get(640, 41, options, "argv0"))
		} else {
			y.Prim(642, 5, m.unshift, args, file)
		}
		env := y.Get(645, 23, options, "env")
		if !env.ToBoolean() {
			env = y.Get(645, 38, m.process(), "env")
		}
		m.copyProcessEnvToEnv(y, 650, 3, env, "NODE_V8_COVERAGE", y.Get(650, 56, options, "env"))
		if m.isZOS {
			for i, name := range zosEnv {
				m.copyProcessEnvToEnv(y, 654+i, 5, env, name, y.Get(654+i, 42+len(name), options, "env"))
			}
		}
		envPairs := m.envPairs(y, env)
		out := m.nullObject(y)
		m.spreadInto(y, 700, 8, out, options)
		for _, p := range []struct {
			key string
			v   func() js.Value
		}{
			{"args", func() js.Value { return args }},
			{"cwd", func() js.Value { return cwd }},
			{"detached", func() js.Value { return y.Bool(y.Get(703, 25, options, "detached").ToBoolean()) }},
			{"envPairs", func() js.Value { return envPairs }},
			{"file", func() js.Value { return file }},
			{"windowsHide", func() js.Value { return y.Bool(y.Get(706, 28, options, "windowsHide").ToBoolean()) }},
			{"windowsVerbatimArguments", func() js.Value { return y.Bool(verbatim.ToBoolean()) }},
		} {
			v := p.v()
			if y.Err != nil {
				return js.Value{}
			}
			y.Fail(m.l.Set(out, p.key, v))
		}
		return out
	})
}

// shellCommand is normalizeSpawnArguments' options.shell branch: the shell, its switches and the
// command line made of file and args.
func (m *cpMod) shellCommand(y *goutil.Run, options, file, args, verbatim js.Value) (js.Value, js.Value, js.Value) {
	m.nullCheck(y, 613, 5, y.Get(613, 39, options, "shell"), y.Str("options.shell"))
	words := append([]js.Value{file}, m.spread(y, 614, 50, args)...)
	command := y.Prim(614, 21, m.join, y.Array(words...), y.Str(" "))
	if y.Err != nil {
		return file, args, verbatim
	}
	if goutil.Is(y.Get(616, 17, m.process(), "platform"), "win32") {
		if y.Get(617, 26, options, "shell").IsString() {
			file = y.Get(618, 24, options, "shell")
		} else if file = y.Get(620, 28, y.Get(620, 24, m.process(), "env"), "comspec"); !file.ToBoolean() {
			file = y.Str("cmd.exe")
		}
		re := y.Do(622, 31, func() (js.Value, error) { return m.r.RegExpLiteral(`^(?:.*\\)?cmd(?:\.exe)?$`, "i") })
		if !y.Prim(622, 11, m.regExpExec, re, file).IsNull() {
			return file, strs(y, "/d", "/s", "/c", `"`+command.String()+`"`), y.Bool(true)
		}
		return file, y.Array(y.Str("-c"), command), verbatim
	}
	switch {
	case y.Get(629, 26, options, "shell").IsString():
		file = y.Get(630, 24, options, "shell")
	case goutil.Is(y.Get(631, 24, m.process(), "platform"), "android"):
		file = y.Str("/system/bin/sh")
	default:
		file = y.Str("/bin/sh")
	}
	return file, y.Array(y.Str("-c"), command), verbatim
}

// envPairs is normalizeSpawnArguments' "key=value" of each key a for-in over env visits whose value
// is not undefined; on Windows the first of the keys that differ only in case, in sorted order.
func (m *cpMod) envPairs(y *goutil.Run, env js.Value) js.Value {
	keys := y.Array()
	if y.Err != nil {
		return js.Value{}
	}
	y.At(667, 21)
	y.Fail(m.r.ForIn(env, func(key js.Value) error {
		y.Push(668, 5, keys, key)
		y.At(667, 21)
		return y.Err
	}))
	if goutil.Is(y.Get(671, 15, m.process(), "platform"), "win32") {
		sorted := y.Prim(676, 7, m.sort, keys)
		keys = y.Array()
		seen := map[string]bool{}
		n := num(y.Get(675, 15, sorted, "length"))
		for i := 0; y.Err == nil && i < int(n); i++ {
			key := y.GetK(675, 15, sorted, index(y, i))
			upper := y.Prim(678, 30, m.toUpperCase, key).String()
			if y.Err != nil || seen[upper] {
				continue
			}
			seen[upper] = true
			y.Push(675, 15, keys, key)
		}
	}
	pairs := y.Array()
	if y.Err != nil {
		return js.Value{}
	}
	site := m.fp.Site(y.Name, 688, 21)
	y.At(688, 21)
	y.Fail(m.r.ForOfAt(keys, js.ForOfSites{Iterator: site, Next: site}, func(key js.Value) error {
		value := y.GetK(689, 22, env, key)
		if y.Err != nil || value.IsUndefined() {
			return y.Err
		}
		units, err := key.AppendUnits(m.units[:0])
		if err != nil {
			return err
		}
		units = append(units, '=')
		eq := len(units)
		if value.IsString() {
			if units, err = value.AppendUnits(units); err != nil {
				return err
			}
		}
		m.units = units[:0]
		if slices.Contains(units[:eq-1], 0) || slices.Contains(units[eq:], 0) {
			name := y.Text("options.env['" + key.String() + "']")
			m.nullCheck(y, 691, 7, key, name)
			m.nullCheck(y, 692, 7, value, name)
			return y.Err
		}
		if !value.IsString() {
			s := y.ToStr(693, 46, value)
			if y.Err != nil {
				return y.Err
			}
			if units, err = s.AppendUnits(units[:eq]); err != nil {
				return err
			}
			m.units = units[:0]
		}
		pair, err := m.r.StringFromUnits(units)
		if err != nil {
			return err
		}
		y.Push(693, 7, pairs, pair)
		return y.Err
	}))
	return pairs
}

// abortChildProcess(child, killSignal, reason) at line:col: the child killed, and an AbortError
// emitted if it was.
func (m *cpMod) abortChildProcess(x *goutil.Run, line, col int, child, killSignal, reason js.Value) {
	m.sub(x, line, col, "abortChildProcess", 712, 7, func(y *goutil.Run) js.Value {
		if !child.ToBoolean() {
			return js.Value{}
		}
		if y.Invoke(715, 15, child, "kill", "child.kill", killSignal).ToBoolean() {
			cause := y.New(causeLit, reason)
			y.Invoke(716, 13, child, "emit", "child.emit", y.Str("error"), y.Construct(716, 27, m.abortError, js.Value{}, cause))
		}
		if y.Err != nil {
			e, ok := goutil.Thrown(y.Err)
			if !ok {
				return js.Value{}
			}
			y.Err = nil
			y.Invoke(719, 11, child, "emit", "child.emit", y.Str("error"), e)
		}
		return js.Value{}
	})
}

func (m *cpMod) spawnFn2(c js.FunctionCall) (js.Value, error) {
	return m.spawn(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
}

// spawn(file, args, options) called on this.
func (m *cpMod) spawn(this, file, args, options js.Value) (js.Value, error) {
	return m.run(m.fp, "spawn", 746, 13, this, m.pubFn["spawn"], func(x *goutil.Run) js.Value {
		options := m.normalizeSpawnArguments(x, 746, 13, file, args, options)
		m.validateTimeout(x, 747, 3, x.Get(747, 27, options, "timeout"))
		m.validate(x, 748, 3, util.ValidateAbortSignal, x.Get(748, 31, options, "signal"), x.Str("options.signal"))
		killSignal := m.sanitizeKillSignal(x, 749, 22, x.Get(749, 49, options, "killSignal"))
		child := x.Construct(750, 17, m.childProcess)
		if x.Err == nil && m.debug.On() {
			x.Do(752, 3, func() (js.Value, error) { return js.Value{}, m.debug.Log(x.Str("spawn"), options) })
		}
		x.Invoke(753, 9, child, "spawn", "child.spawn", options)
		if x.Gt(755, 23, x.Get(755, 15, options, "timeout"), x.Number(0)) {
			scope := x.New(timerScopeLit, child, killSignal, js.Value{})
			onTimeout := x.Closure(&m.spawnTimeoutT, "", 0, m.spawnTimeoutFn, scope, false)
			x.Fail(m.l.Set(scope, "timeoutId", x.Call(756, 21, m.setTimeout, js.Value{}, "setTimeout", onTimeout, x.Get(765, 16, options, "timeout"))))
			x.Invoke(767, 11, child, "once", "child.once", x.Str("exit"), x.Closure(&m.spawnExitT, "", 0, m.spawnExitFn, scope, false))
		}
		if x.Get(775, 15, options, "signal").ToBoolean() {
			onAbort := x.Closure(&m.onAbortT, "onAbortListener", 0, m.onAbortFn, x.New(abortScopeLit, child, killSignal, options), true)
			signal := x.Get(776, 28, options, "signal")
			if x.Get(777, 16, signal, "aborted").ToBoolean() {
				x.Invoke(778, 15, m.process(), "nextTick", "process.nextTick", onAbort)
			} else {
				if m.addAbortListener.IsUndefined() {
					x.Do(780, 28, func() (js.Value, error) {
						mod, err := builtin.Require(m.r, "internal/events/abort_listener")
						if err != nil {
							return js.Value{}, err
						}
						v, err := m.l.Get(mod, "addAbortListener")
						return js.Value{}, keepValue(&m.addAbortListener, v, err)
					})
				}
				disposable := x.Call(781, 26, m.addAbortListener, js.Value{}, "addAbortListener", signal, onAbort)
				x.Invoke(782, 13, child, "once", "child.once", x.Str("exit"), x.GetK(782, 36, disposable, m.symbolDispose))
			}
		}
		return child
	})
}

// spawnTimeoutFn is spawn's timeout: the child killed with killSignal, an error it throws emitted.
func (m *cpMod) spawnTimeoutFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fp, "Timeout._onTimeout", 757, 11, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.l.Var(scope, "timeoutId").ToBoolean() {
			return js.Value{}
		}
		child := m.l.Var(scope, "child")
		x.Invoke(759, 17, child, "kill", "child.kill", m.l.Var(scope, "killSignal"))
		if x.Err != nil {
			e, ok := goutil.Thrown(x.Err)
			if !ok {
				return js.Value{}
			}
			x.Err = nil
			x.Invoke(761, 17, child, "emit", "child.emit", x.Str("error"), e)
		}
		x.Fail(m.l.Set(scope, "timeoutId", x.Null()))
		return js.Value{}
	})
}

// spawnExitFn is spawn's exit listener: the timeout cleared.
func (m *cpMod) spawnExitFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fp, "", 768, 11, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if timeoutID := m.l.Var(scope, "timeoutId"); timeoutID.ToBoolean() {
			x.Call(769, 9, m.clearTimeout, js.Value{}, "clearTimeout", timeoutID)
			x.Fail(m.l.Set(scope, "timeoutId", x.Null()))
		}
		return js.Value{}
	})
}

// onAbortFn is spawn's onAbortListener: abortChildProcess with the signal's reason.
func (m *cpMod) onAbortFn(c js.FunctionCall) (js.Value, error) {
	scope := c.Data
	return m.run(m.fp, "onAbortListener", 786, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		child, killSignal := m.l.Var(scope, "child"), m.l.Var(scope, "killSignal")
		reason := x.Get(786, 59, x.Get(786, 52, m.l.Var(scope, "options"), "signal"), "reason")
		m.abortChildProcess(x, 786, 7, child, killSignal, reason)
		return js.Value{}
	})
}

func (m *cpMod) spawnSyncFn2(c js.FunctionCall) (js.Value, error) {
	return m.spawnSync(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
}

// spawnSync(file, args, options) called on this.
func (m *cpMod) spawnSync(this, file, args, options js.Value) (js.Value, error) {
	return m.run(m.fp, "spawnSync", 827, 8, this, m.pubFn["spawnSync"], func(x *goutil.Run) js.Value {
		o := m.nullObject(x)
		x.Fail(m.l.Set(o, "maxBuffer", x.Number(maxBuffer)))
		m.spreadInto(x, 827, 8, o, m.normalizeSpawnArguments(x, 827, 8, file, args, options))
		options := o
		if x.Err == nil && m.debug.On() {
			x.Do(830, 3, func() (js.Value, error) { return js.Value{}, m.debug.Log(x.Str("spawnSync"), options) })
		}
		m.validateTimeout(x, 833, 3, x.Get(833, 27, options, "timeout"))
		m.validateMaxBuffer(x, 836, 3, x.Get(836, 29, options, "maxBuffer"))
		x.Set(839, 11, options, "killSignal", m.sanitizeKillSignal(x, 839, 24, x.Get(839, 51, options, "killSignal")))
		stdio := x.Get(841, 41, options, "stdio")
		if !stdio.ToBoolean() {
			stdio = x.Str("pipe")
		}
		valid := x.CallFn(841, 19, m.fn["getValidStdio"], js.Value{}, "getValidStdio", stdio, x.Bool(true))
		x.Set(841, 11, options, "stdio", x.Get(841, 64, valid, "stdio"))
		if x.Get(843, 15, options, "input").ToBoolean() {
			target := x.Get(844, 27, options, "stdio")
			stdin := x.New(emptyLit)
			m.spreadInto(x, 844, 43, stdin, x.GetK(844, 56, x.Get(844, 51, options, "stdio"), x.Number(0)))
			x.SetK(844, 32, target, x.Number(0), stdin)
			x.Set(845, 11, stdin, "input", x.Get(845, 27, options, "input"))
		}
		for i := 0; below(x, 849, 21, 37, i, x.Get(849, 31, options, "stdio")); i++ {
			input := js.Value{}
			if item := x.GetK(850, 32, x.Get(850, 27, options, "stdio"), index(x, i)); x.Err == nil && !item.IsNullish() {
				input = x.Get(850, 37, item, "input")
			}
			if x.Err != nil || input.IsNullish() {
				continue
			}
			target := x.Get(852, 28, options, "stdio")
			pipe := x.New(emptyLit)
			m.spreadInto(x, 852, 44, pipe, x.GetK(852, 57, x.Get(852, 52, options, "stdio"), index(x, i)))
			x.SetK(852, 33, target, index(x, i), pipe)
			switch {
			case input.IsArrayBufferView():
				x.Set(854, 14, pipe, "input", input)
			case input.IsString():
				x.Set(856, 14, pipe, "input", x.Invoke(856, 29, m.bufferCtor, "from", "Buffer.from", input, x.Get(856, 49, options, "encoding")))
			default:
				return m.throwCode(x, 858, 15, "ERR_INVALID_ARG_TYPE", x.Text("options.stdio["+strconv.Itoa(i)+"]"),
					strs(x, "Buffer", "TypedArray", "DataView", "string"), input)
			}
		}
		return x.Invoke(868, 24, m.internalExports, "spawnSync", "child_process.spawnSync", options)
	})
}

// checkExecSyncError(ret, args, cmd) at line:col: the error of a sync child that failed, or undefined.
func (m *cpMod) checkExecSyncError(x *goutil.Run, line, col int, ret, args, cmd js.Value) js.Value {
	return m.sub(x, line, col, "checkExecSyncError", 874, 11, func(y *goutil.Run) js.Value {
		if y.Get(874, 11, ret, "error").ToBoolean() {
			e := y.Get(875, 15, ret, "error")
			y.Prim(876, 5, m.objectAssign, e, ret)
			return e
		}
		if goutil.IsNumber(y.Get(877, 18, ret, "status"), 0) {
			return js.Value{}
		}
		what := cmd
		if !what.ToBoolean() {
			what = y.Prim(879, 19, m.join, args, y.Str(" "))
		}
		msg := y.Add(879, 9, y.Str("Command failed: "), what)
		if y.Get(880, 13, ret, "stderr").ToBoolean() && y.Gt(880, 41, y.Get(880, 34, y.Get(880, 27, ret, "stderr"), "length"), y.Number(0)) {
			s := y.ToStr(881, 30, y.Invoke(881, 30, y.Get(881, 23, ret, "stderr"), "toString", "ret.stderr.toString"))
			if y.Err == nil {
				msg = y.Add(881, 11, msg, y.Text("\n"+s.String()))
			}
		}
		return y.Call(882, 11, m.genericNodeError, js.Value{}, "genericNodeError", msg, ret)
	})
}

// inheritStderr is `process.stderr.write(ret.stderr)` when ret has a stderr, from line on.
func (m *cpMod) writeStderr(x *goutil.Run, line int, ret js.Value) {
	if x.Get(line, 28, ret, "stderr").ToBoolean() {
		x.Invoke(line+1, 20, x.Get(line+1, 13, m.process(), "stderr"), "write", "process.stderr.write", x.Get(line+1, 30, ret, "stderr"))
	}
}

// execFileSync(file, args, options).
func (m *cpMod) execFileSyncFn(c js.FunctionCall) (js.Value, error) {
	return m.run(m.fp, "execFileSync", 908, 30, c.This, m.pubFn["execFileSync"], func(x *goutil.Run) js.Value {
		file, args, options, _ := m.normalizeExecFileArgs(x, 908, 30, c.Argument(0), c.Argument(1), c.Argument(2), js.Value{})
		inheritStderr := !x.Get(910, 34, options, "stdio").ToBoolean()
		ret := x.Do(911, 15, func() (js.Value, error) { return m.spawnSync(js.Value{}, file, args, options) })
		if inheritStderr {
			m.writeStderr(x, 913, ret)
		}
		argv0 := x.Get(916, 28, options, "argv0")
		if !argv0.ToBoolean() {
			argv0 = file
		}
		errArgs := x.Array(argv0)
		x.Prim(917, 3, m.pushApply, errArgs, args)
		if err := m.checkExecSyncError(x, 918, 15, ret, errArgs, js.Value{}); x.Err == nil && err.ToBoolean() {
			x.Fail(m.r.Throw(err))
			return js.Value{}
		}
		return x.Get(923, 14, ret, "stdout")
	})
}

// execSync(command, options).
func (m *cpMod) execSyncFn(c js.FunctionCall) (js.Value, error) {
	command := c.Argument(0)
	return m.run(m.fp, "execSync", 946, 16, c.This, m.pubFn["execSync"], func(x *goutil.Run) js.Value {
		file, options, _ := m.normalizeExecArgs(x, 946, 16, command, c.Argument(1), x.Null())
		inheritStderr := !x.Get(947, 39, options, "stdio").ToBoolean()
		ret := x.Do(949, 15, func() (js.Value, error) { return m.spawnSync(js.Value{}, file, options, js.Value{}) })
		if inheritStderr {
			m.writeStderr(x, 951, ret)
		}
		if err := m.checkExecSyncError(x, 954, 15, ret, js.Value{}, command); x.Err == nil && err.ToBoolean() {
			x.Fail(m.r.Throw(err))
			return js.Value{}
		}
		return x.Get(959, 14, ret, "stdout")
	})
}

// nullCheck is validateArgumentNullCheck(arg, propName) at line:col: a string arg must hold no NUL.
// One that passes runs nothing a program sees, so only a failing one takes the frame.
func (m *cpMod) nullCheck(x *goutil.Run, line, col int, arg, propName js.Value) {
	if x.Err != nil || !m.hasNUL(arg) {
		return
	}
	m.sub(x, line, col, "validateArgumentNullCheck", 965, 11, func(y *goutil.Run) js.Value {
		return m.throwCode(y, 965, 11, "ERR_INVALID_ARG_VALUE", propName, arg, y.Str("must be a string without null bytes"))
	})
}

// hasNUL reports whether v is a string with a NUL in it.
func (m *cpMod) hasNUL(v js.Value) bool {
	if !v.IsString() {
		return false
	}
	units, err := v.AppendUnits(m.units[:0])
	m.units = units[:0]
	return err == nil && slices.Contains(units, 0)
}

// nullChecks is validateArgumentsNullCheck(args, propName) at line:col.
func (m *cpMod) nullChecks(x *goutil.Run, line, col int, args js.Value, propName string) {
	m.sub(x, line, col, "validateArgumentsNullCheck", 971, 21, func(y *goutil.Run) js.Value {
		for i := 0; below(y, 971, 21, 28, i, args); i++ {
			if arg := y.GetK(972, 35, args, index(y, i)); m.hasNUL(arg) {
				m.nullCheck(y, 972, 5, arg, y.Text(propName+"["+strconv.Itoa(i)+"]"))
			}
		}
		return js.Value{}
	})
}

// validateTimeout(timeout) at line:col: nullish, or an integer from 0.
func (m *cpMod) validateTimeout(x *goutil.Run, line, col int, timeout js.Value) {
	m.sub(x, line, col, "validateTimeout", 978, 28, func(y *goutil.Run) js.Value {
		if timeout.IsNullish() {
			return js.Value{}
		}
		if f, _ := timeout.ToNumber(); timeout.IsNumber() && !math.IsInf(f, 0) && f == math.Trunc(f) && f >= 0 {
			return js.Value{}
		}
		return m.throwCode(y, 979, 11, "ERR_OUT_OF_RANGE", y.Str("timeout"), y.Str("an unsigned integer"), timeout)
	})
}

// validateMaxBuffer(maxBuffer) at line:col: nullish, or a number from 0.
func (m *cpMod) validateMaxBuffer(x *goutil.Run, line, col int, max js.Value) {
	m.sub(x, line, col, "validateMaxBuffer", 985, 73, func(y *goutil.Run) js.Value {
		if max.IsNullish() {
			return js.Value{}
		}
		if f, _ := max.ToNumber(); max.IsNumber() && f >= 0 {
			return js.Value{}
		}
		return m.throwCode(y, 986, 11, "ERR_OUT_OF_RANGE", y.Str("options.maxBuffer"), y.Str("a positive number"), max)
	})
}

// sanitizeKillSignal(killSignal) at line:col: the signal's number, undefined for a nullish one.
func (m *cpMod) sanitizeKillSignal(x *goutil.Run, line, col int, killSignal js.Value) js.Value {
	return m.sub(x, line, col, "sanitizeKillSignal", 995, 12, func(y *goutil.Run) js.Value {
		switch {
		case killSignal.IsString() || killSignal.IsNumber():
			return y.Call(995, 12, m.convertToValidSignal, js.Value{}, "convertToValidSignal", killSignal)
		case !killSignal.IsNullish():
			return m.throwCode(y, 997, 11, "ERR_INVALID_ARG_TYPE", y.Str("options.killSignal"), strs(y, "string", "number"), killSignal)
		}
		return js.Value{}
	})
}
