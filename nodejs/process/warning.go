package process

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	npath "github.com/samyfodil/warp/nodejs/path"
	"github.com/samyfodil/warp/nodejs/require"
)

// warnings is node's lib/internal/process/warning.js over process: emitWarning builds the warning and
// emits 'warning' on process from a tick, and onWarning, the default 'warning' listener, prints
// "(node:<pid>) [code] Name: message" through console.error.
type warnings struct {
	r          *js.Runtime
	process    js.Value
	emit       js.Value // process.emitWarning as node's bootstrap set it
	sync       js.Value // emitWarningSync, made with the module
	listener   js.Value // onWarning, made once
	doEmit     js.Value // doEmitWarning, made once
	sites      *warningSites
	helperSeen bool
	disabled   map[string]bool
	file       string // --redirect-warnings', once fileRead
	fileRead   bool
	fd         js.Value // the file's descriptor, once fdOpen
	fdOpen     bool
}

type warningsKey struct{}

const warningScript = "node:internal/process/warning"

// warningSites are the calls of node's lib/internal/process/warning.js that a stack trace shows.
type warningSites struct {
	noDeprecation, ctor, code, detailType, detail, typ, validateType, validateCode, create, notError, name,
	noDeprecationAgain, throwDeprecation, throwTick, tick, capture, syncEmit, syncCreate, doEmit,
	onFile, onOut, outError, fileOpen, fileOut, fileOn, fileAppend, appendOut, closeSync js.FrameSite
}

func (w *warnings) site() *warningSites {
	if w.sites == nil {
		at := func(name string, line, col int) js.FrameSite { return w.r.FrameSite(name, warningScript, line, col) }
		w.sites = &warningSites{
			noDeprecation: at("emitWarning", 141, 15), ctor: at("emitWarning", 146, 17), code: at("emitWarning", 147, 17),
			detailType: at("emitWarning", 148, 21), detail: at("emitWarning", 149, 21), typ: at("emitWarning", 150, 17),
			validateType: at("emitWarning", 157, 5), validateCode: at("emitWarning", 162, 5),
			create: at("emitWarning", 165, 15), notError: at("emitWarning", 167, 11), name: at("emitWarning", 169, 15),
			noDeprecationAgain: at("emitWarning", 170, 17), throwDeprecation: at("emitWarning", 172, 17),
			throwTick: at("emitWarning", 175, 22), tick: at("emitWarning", 180, 11),
			capture:  at("createWarningObject", 199, 3),
			syncEmit: at("emitWarningSync", 184, 11), syncCreate: at("emitWarningSync", 184, 27),
			doEmit: at("doEmitWarning", 85, 11),
			onFile: at("onWarning", 130, 12), onOut: at("onWarning", 132, 3), outError: at("writeOut", 56, 3),
			fileOpen: at("writeToFile", 71, 15), fileOut: at("writeToFile", 73, 14), fileOn: at("writeToFile", 75, 13),
			fileAppend: at("writeToFile", 77, 6), appendOut: at("", 79, 7), closeSync: at("closeFdOnExit", 61, 8),
		}
	}
	return w.sites
}

func init() {
	builtin.RegisterInternal("internal/process/warning", loadWarningModule)
}

// loadWarningModule is internal/process/warning: emitWarning (process's), emitWarningSync, onWarning
// (the listener process has) and resetForSerialization.
func loadWarningModule(r *js.Runtime, module js.Value) error {
	if _, err := require.Require(r, "process"); err != nil {
		return err
	}
	w, ok := r.Data(warningsKey{}).(*warnings)
	if !ok {
		return r.ThrowTypeError("internal/process/warning: no process")
	}
	onWarning, err := w.onWarningFn()
	if err != nil {
		return err
	}
	sync, err := goutil.ScopedFunction(r, "emitWarningSync", 4, w.emitWarningSync)
	if err != nil {
		return err
	}
	w.sync = sync.Keep()
	reset, err := goutil.ScopedFunction(r, "resetForSerialization", 0, func(js.FunctionCall) (js.Value, error) {
		w.helperSeen = false
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"emitWarning", w.emit}, {"emitWarningSync", sync}, {"onWarning", onWarning}, {"resetForSerialization", reset}} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// emitWarningSync is emitWarningSync(warning, type, code, ctor): the warning emitted on process now,
// not from a tick.
func (w *warnings) emitWarningSync(call js.FunctionCall) (js.Value, error) {
	s := w.site()
	return js.Value{}, w.r.InFrameOf(s.syncEmit, call.This, w.sync, func() error {
		emit, err := w.prop("emit")
		if err != nil {
			return err
		}
		w.r.MoveFrame(s.syncCreate)
		e, err := w.createWarningObject(call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3), js.Value{})
		if err != nil {
			return err
		}
		w.r.MoveFrame(s.syncEmit)
		return w.emitEvent(emit, e)
	})
}

// emitEvent is emit.call(process, 'warning', warning).
func (w *warnings) emitEvent(emit, warning js.Value) error {
	event, err := w.r.ToValue("warning")
	if err != nil {
		return err
	}
	_, err = w.r.Call(emit, w.process, event, warning)
	return err
}

// doEmitWarningFn is function doEmitWarning(warning), the tick emitWarning queues.
func (w *warnings) doEmitWarningFn() (js.Value, error) {
	if w.doEmit.IsUndefined() {
		f, err := goutil.ScopedFunction(w.r, "doEmitWarning", 1, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, w.r.InFrameOf(w.site().doEmit, call.This, w.doEmit, func() error {
				emit, err := w.prop("emit")
				if err != nil {
					return err
				}
				return w.emitEvent(emit, call.Argument(0))
			})
		})
		if err != nil {
			return js.Value{}, err
		}
		w.doEmit = f.Keep()
	}
	return w.doEmit, nil
}

// onWarningFn is the function onWarning, function onWarning(warning) of node's module.
func (w *warnings) onWarningFn() (js.Value, error) {
	if w.listener.IsUndefined() {
		f, err := goutil.ScopedFunction(w.r, "onWarning", 1, w.onWarning)
		if err != nil {
			return js.Value{}, err
		}
		w.listener = f.Keep()
	}
	return w.listener, nil
}

func (w *warnings) prop(name string) (js.Value, error) { return w.process.Get(name) }

func (w *warnings) truthy(name string) (bool, error) {
	v, err := w.prop(name)
	return v.ToBoolean(), err
}

func (w *warnings) nextTick(fn js.Value, args ...js.Value) error {
	tick, err := w.prop("nextTick")
	if err != nil {
		return err
	}
	_, err = w.r.Call(tick, w.process, append([]js.Value{fn}, args...)...)
	return err
}

// emitWarning is process.emitWarning(warning[, type[, code]][, ctor]) and
// process.emitWarning(warning[, options]).
func (w *warnings) emitWarning(call js.FunctionCall) (js.Value, error) {
	s := w.site()
	return js.Value{}, w.r.InFrameOf(s.noDeprecation, call.This, w.emit, func() error {
		return w.emitWarningAt(s, call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3))
	})
}

// emitWarningAt is emitWarning's body, run in its frame, which it moves to each call it makes.
func (w *warnings) emitWarningAt(s *warningSites, warning, typ, code, ctor js.Value) error {
	r := w.r
	noDeprecation, err := w.truthy("noDeprecation")
	if err != nil || noDeprecation && typ.EqualsString("DeprecationWarning") {
		return err
	}
	var detail js.Value
	if typ.IsObject() && !typ.IsFunction() && !typ.IsArray() {
		opts := typ
		r.MoveFrame(s.ctor)
		if ctor, err = opts.Get("ctor"); err != nil {
			return err
		}
		r.MoveFrame(s.code)
		if code, err = opts.Get("code"); err != nil {
			return err
		}
		r.MoveFrame(s.detailType)
		d, err := opts.Get("detail")
		if err != nil {
			return err
		}
		if d.IsString() {
			r.MoveFrame(s.detail)
			if detail, err = opts.Get("detail"); err != nil {
				return err
			}
		}
		r.MoveFrame(s.typ)
		if typ, err = opts.Get("type"); err != nil {
			return err
		}
		if !typ.ToBoolean() {
			if typ, err = r.ToValue("Warning"); err != nil {
				return err
			}
		}
	} else if typ.IsFunction() {
		ctor, code = typ, js.Value{}
		if typ, err = r.ToValue("Warning"); err != nil {
			return err
		}
	}
	if !typ.IsUndefined() {
		r.MoveFrame(s.validateType)
		if err := errors.ValidateString(r, typ, "type"); err != nil {
			return err
		}
	}
	if code.IsFunction() {
		ctor, code = code, js.Value{}
	} else if !code.IsUndefined() {
		r.MoveFrame(s.validateCode)
		if err := errors.ValidateString(r, code, "code"); err != nil {
			return err
		}
	}
	if warning.IsString() {
		r.MoveFrame(s.create)
		if warning, err = w.createWarningObject(warning, typ, code, ctor, detail); err != nil {
			return err
		}
	} else if ok, err := w.isError(warning); err != nil {
		return err
	} else if !ok {
		r.MoveFrame(s.notError)
		return errors.ArgType(r, "warning", []string{"Error", "string"}, warning)
	}
	r.MoveFrame(s.name)
	name, err := warning.Get("name")
	if err != nil {
		return err
	}
	if name.EqualsString("DeprecationWarning") {
		r.MoveFrame(s.noDeprecationAgain)
		if noDeprecation, err = w.truthy("noDeprecation"); err != nil || noDeprecation {
			return err
		}
		r.MoveFrame(s.throwDeprecation)
		throwDeprecation, err := w.truthy("throwDeprecation")
		if err != nil {
			return err
		}
		if throwDeprecation {
			// Delay throwing the error to guarantee that all former warnings were properly logged.
			thrower, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, r.Throw(warning) })
			if err != nil {
				return err
			}
			r.MoveFrame(s.throwTick)
			return w.nextTick(thrower)
		}
	}
	doEmit, err := w.doEmitWarningFn()
	if err != nil {
		return err
	}
	r.MoveFrame(s.tick)
	return w.nextTick(doEmit, warning)
}

func (w *warnings) isError(v js.Value) (bool, error) {
	ctor, err := nodeutil.Error(w.r)
	if err != nil {
		return false, err
	}
	return w.r.InstanceOf(v, ctor)
}

// createWarningObject is a new Error(warning) whose stack starts at ctor (process.emitWarning when
// none), built without frames as node builds it.
func (w *warnings) createWarningObject(warning, typ, code, ctor, detail js.Value) (js.Value, error) {
	r := w.r
	errCtor, err := nodeutil.Error(r)
	if err != nil {
		return js.Value{}, err
	}
	writable, err := w.stackTraceLimitWritable(errCtor)
	if err != nil {
		return js.Value{}, err
	}
	var limit js.Value
	if writable {
		if limit, err = errCtor.Get("stackTraceLimit"); err != nil {
			return js.Value{}, err
		}
		if err := errCtor.Set("stackTraceLimit", 0); err != nil {
			return js.Value{}, err
		}
	}
	e, err := r.New(errCtor, warning)
	if err != nil {
		return js.Value{}, err
	}
	if writable {
		if err := errCtor.Set("stackTraceLimit", limit); err != nil {
			return js.Value{}, err
		}
	}
	name := "Warning"
	if typ.ToBoolean() {
		if name, err = typ.ToString(); err != nil {
			return js.Value{}, err
		}
	}
	if err := e.Set("name", name); err != nil {
		return js.Value{}, err
	}
	if !code.IsUndefined() {
		if err := e.Set("code", code); err != nil {
			return js.Value{}, err
		}
	}
	if !detail.IsUndefined() {
		if err := e.Set("detail", detail); err != nil {
			return js.Value{}, err
		}
	}
	primordials, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	capture, err := primordials.Get("ErrorCaptureStackTrace")
	if err != nil {
		return js.Value{}, err
	}
	return e, r.InFrame(w.site().capture, js.Value{}, func() error {
		if !ctor.ToBoolean() {
			if ctor, err = w.prop("emitWarning"); err != nil {
				return err
			}
		}
		_, err := r.Call(capture, js.Value{}, e, ctor)
		return err
	})
}

// stackTraceLimitWritable is lib/internal/errors.js's isErrorStackTraceLimitWritable.
func (w *warnings) stackTraceLimitWritable(errCtor js.Value) (bool, error) {
	object, err := w.r.Get("Object")
	if err != nil {
		return false, err
	}
	gopd, err := object.Get("getOwnPropertyDescriptor")
	if err != nil {
		return false, err
	}
	key, err := w.r.ToValue("stackTraceLimit")
	if err != nil {
		return false, err
	}
	desc, err := w.r.Call(gopd, object, errCtor, key)
	if err != nil {
		return false, err
	}
	if desc.IsUndefined() {
		isExtensible, err := object.Get("isExtensible")
		if err != nil {
			return false, err
		}
		ext, err := w.r.Call(isExtensible, object, errCtor)
		return ext.ToBoolean(), err
	}
	if ok, err := desc.Has("writable"); err != nil || ok {
		if err != nil {
			return false, err
		}
		v, err := desc.Get("writable")
		return v.ToBoolean(), err
	}
	set, err := desc.Get("set")
	return !set.IsUndefined(), err
}

// onWarning is the default 'warning' listener.
func (w *warnings) onWarning(call js.FunctionCall) (js.Value, error) {
	r := w.r
	warning := call.Argument(0)
	if w.disabled == nil {
		w.disabled = map[string]bool{}
		for _, s := range builtin.OptionList(r, "--disable-warning") {
			w.disabled[s] = true
		}
	}
	field := func(name string) (js.Value, error) {
		if warning.IsNullish() {
			return js.Value{}, nil
		}
		return goGet(r, warning, name)
	}
	code, err := field("code")
	if err != nil {
		return js.Value{}, err
	}
	name, err := field("name")
	if err != nil {
		return js.Value{}, err
	}
	for _, v := range []js.Value{code, name} {
		if v.ToBoolean() {
			s, err := v.ToString()
			if err != nil {
				return js.Value{}, err
			}
			if w.disabled[s] {
				return js.Value{}, nil
			}
		}
	}
	if ok, err := w.isError(warning); err != nil || !ok {
		return js.Value{}, err
	}
	isDeprecation := name.EqualsString("DeprecationWarning")
	if isDeprecation {
		if no, err := w.truthy("noDeprecation"); err != nil || no {
			return js.Value{}, err
		}
	}
	trace, err := w.truthy("traceProcessWarnings")
	if err != nil {
		return js.Value{}, err
	}
	if !trace && isDeprecation {
		if trace, err = w.truthy("traceDeprecation"); err != nil {
			return js.Value{}, err
		}
	}
	release, err := w.prop("release")
	if err != nil {
		return js.Value{}, err
	}
	releaseName, err := goGet(r, release, "name")
	if err != nil {
		return js.Value{}, err
	}
	pid, err := w.prop("pid")
	if err != nil {
		return js.Value{}, err
	}
	var msg strings.Builder
	for _, v := range []js.Value{releaseName, pid} {
		if _, err := v.ToString(); err != nil {
			return js.Value{}, err
		}
	}
	msg.WriteString("(" + releaseName.String() + ":" + pid.String() + ") ")
	if code.ToBoolean() {
		s, err := code.ToString()
		if err != nil {
			return js.Value{}, err
		}
		msg.WriteString("[" + s + "] ")
	}
	stack, err := warning.Get("stack")
	if err != nil {
		return js.Value{}, err
	}
	if trace && stack.ToBoolean() {
		s, err := stack.ToString()
		if err != nil {
			return js.Value{}, err
		}
		msg.WriteString(s)
	} else {
		s, err := w.warningString(warning)
		if err != nil {
			return js.Value{}, err
		}
		msg.WriteString(s)
	}
	detail, err := warning.Get("detail")
	if err != nil {
		return js.Value{}, err
	}
	if detail.IsString() {
		msg.WriteString("\n" + detail.String())
	}
	if !trace && !w.helperSeen {
		flag := "--trace-warnings"
		if isDeprecation {
			flag = "--trace-deprecation"
		}
		argv0 := "node"
		if a, err := w.prop("argv0"); err != nil {
			return js.Value{}, err
		} else if a.ToBoolean() {
			if argv0, err = a.ToString(); err != nil {
				return js.Value{}, err
			}
		}
		p, err := npath.Of(w.r)
		if err != nil {
			return js.Value{}, err
		}
		argv0 = p.BasenameExt(argv0, ".exe")
		msg.WriteString("\n(Use `" + argv0 + " " + flag + " ...` to show where the warning was created)")
		w.helperSeen = true
	}
	if !w.fileRead {
		w.file, w.fileRead = builtin.OptionString(r, "--redirect-warnings"), true
	}
	if w.file != "" {
		return js.Value{}, r.InFrameOf(w.site().onFile, call.This, w.listener, func() error { return w.writeToFile(msg.String()) })
	}
	return js.Value{}, r.InFrameOf(w.site().onOut, call.This, w.listener, func() error { return w.writeOut(msg.String()) })
}

// writeToFile is node's writeToFile, of --redirect-warnings' file: opened for appending at the
// first warning (one it cannot open is written out instead, and the next tries again) and closed at
// the process's exit, each message appended by fs.appendFile, and written out when that fails.
func (w *warnings) writeToFile(message string) error {
	r := w.r
	fs, err := require.Require(r, "fs")
	if err != nil {
		return err
	}
	if !w.fdOpen {
		file, err := r.ToValue(w.file)
		if err != nil {
			return err
		}
		flags, err := r.ToValue("a")
		if err != nil {
			return err
		}
		var fd js.Value
		err = r.InFrame(w.site().fileOpen, js.Value{}, func() (err error) {
			fd, err = w.call(fs, "openSync", file, flags)
			return err
		})
		if _, thrown := goutil.Thrown(err); thrown {
			return r.InFrame(w.site().fileOut, js.Value{}, func() error { return w.writeOut(message) })
		} else if err != nil {
			return err
		}
		w.fd, w.fdOpen = fd, true
		if err := r.InFrame(w.site().fileOn, js.Value{}, func() error { return w.closeAtExit(fd) }); err != nil {
			return err
		}
	}
	line, err := r.ToValue(message + "\n")
	if err != nil {
		return err
	}
	done, err := goutil.Function(r, "", 1, func(c js.FunctionCall) (js.Value, error) {
		if c.Argument(0).ToBoolean() {
			return js.Value{}, r.InFrame(w.site().appendOut, js.Value{}, func() error { return w.writeOut(message) })
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	return r.InFrame(w.site().fileAppend, js.Value{}, func() error {
		_, err := w.call(fs, "appendFile", w.fd, line, done)
		return err
	})
}

// closeAtExit has closeFdOnExit close fd at the process's exit, whatever closing it throws.
func (w *warnings) closeAtExit(fd js.Value) error {
	closeFile, err := goutil.Function(w.r, "closeFdOnExit", 0, func(js.FunctionCall) (js.Value, error) {
		fs, err := require.Require(w.r, "fs")
		if err == nil {
			err = w.r.InFrame(w.site().closeSync, js.Value{}, func() error {
				_, err := w.call(fs, "closeSync", fd)
				return err
			})
		}
		if _, thrown := goutil.Thrown(err); thrown {
			return js.Value{}, nil
		}
		return js.Value{}, err
	})
	if err != nil {
		return err
	}
	exit, err := w.r.ToValue("exit")
	if err != nil {
		return err
	}
	_, err = w.call(w.process, "on", exit, closeFile)
	return err
}

// call is o[name](...args).
func (w *warnings) call(o js.Value, name string, args ...js.Value) (js.Value, error) {
	fn, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return w.r.Call(fn, o, args...)
}

// warningString is `${warning.toString()}`, or Error.prototype.toString for a warning without one.
func (w *warnings) warningString(warning js.Value) (string, error) {
	toString, err := warning.Get("toString")
	if err != nil {
		return "", err
	}
	if !toString.IsFunction() {
		if toString, err = nodeutil.ErrorPrototypeToString(w.r); err != nil {
			return "", err
		}
	}
	s, err := w.r.Call(toString, warning)
	if err != nil {
		return "", err
	}
	return s.ToString()
}

// writeOut is console.error(message), the global console's.
func (w *warnings) writeOut(message string) error {
	console, err := require.Require(w.r, "console")
	if err != nil {
		return err
	}
	logError, err := console.Get("error")
	if err != nil {
		return err
	}
	m, err := w.r.ToValue(message)
	if err != nil {
		return err
	}
	return w.r.InFrame(w.site().outError, js.Value{}, func() error {
		_, err := w.r.Call(logError, console, m)
		return err
	})
}

// goGet is v[name] for any value, a primitive's through its wrapper's prototype.
func goGet(r *js.Runtime, v js.Value, name string) (js.Value, error) {
	return v.Get(name)
}
