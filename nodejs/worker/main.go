package worker

import (
	"errors"
	"fmt"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/process"
)

// workerMain is the state of lib/internal/main/worker_thread.js on the worker's Runtime.
type workerMain struct {
	t     *thread
	r     *js.Runtime
	f     *goutil.Frames
	proc  js.Value
	port  js.Value
	io    js.Value
	debug js.Value
	types map[string]string // internal/worker/io's messageTypes
	// wantsMore is kStdioWantsMoreDataCallback; onUncaught, process._fatalException before the
	// worker's replaced it (onGlobalUncaughtException); fatal, workerOnGlobalUncaughtException.
	wantsMore, onUncaught, fatal js.Value
}

// fatalName is the name of the function that replaces process._fatalException.
const fatalName = "workerOnGlobalUncaughtException"

// at moves the frame of the file's function fn ("" for the top level and the anonymous ones) to
// line:col.
func (w *workerMain) at(fn string, line, col int) { w.f.At(fn, line, col) }

// main is lib/internal/main/worker_thread.js: the worker takes the script to run (and its stdin)
// from its environment port, and an uncaught exception goes to its parent before it exits.
func (t *thread) main(r *js.Runtime) error {
	w := &workerMain{t: t, r: r, f: goutil.NewFrames(r, "node:internal/main/worker_thread"), port: t.envPort,
		types: map[string]string{}}
	var err error
	if w.proc, err = r.Get("process"); err != nil {
		return err
	}
	if w.io, err = builtin.Require(r, "internal/worker/io"); err != nil {
		return err
	}
	types, err := w.io.Get("messageTypes")
	if err != nil {
		return err
	}
	for _, k := range []string{"LOAD_SCRIPT", "UP_AND_RUNNING", "ERROR_MESSAGE", "COULD_NOT_SERIALIZE_ERROR",
		"STDIO_PAYLOAD", "STDIO_WANTS_MORE_DATA"} {
		v, err := types.Get(k)
		if err != nil {
			return err
		}
		w.types[k] = v.String()
	}
	if w.wantsMore, err = w.io.Get("kStdioWantsMoreDataCallback"); err != nil {
		return err
	}
	debuglog, err := w.require("internal/util/debuglog", "debuglog")
	if err != nil {
		return err
	}
	if w.debug, err = w.apply(debuglog, js.Value{}, "worker"); err != nil {
		return err
	}
	w.proc, w.io, w.wantsMore, w.debug = w.proc.Keep(), w.io.Keep(), w.wantsMore.Keep(), w.debug.Keep()
	return w.f.In("", 66, 1, w.top)
}

// top is the file's top level from prepareWorkerThreadExecution() on.
func (w *workerMain) top() error {
	r, t := w.r, w.t
	prepare, err := w.require("internal/process/pre_execution", "prepareWorkerThreadExecution")
	if err != nil {
		return err
	}
	if _, err := w.apply(prepare, js.Value{}); err != nil {
		return err
	}
	w.at("", 68, 1)
	if err := w.log("[%d] is setting up worker child environment", t.id); err != nil {
		return err
	}
	if fd, _ := t.host.LookupEnv("NODE_CHANNEL_FD"); fd != "" {
		for i, name := range []string{"channel", "connected"} {
			w.at("", 81+6*i, 28)
			get, err := process.Unavailable(r, "process."+name)
			if err != nil {
				return err
			}
			w.at("", 78+6*i, 3)
			if err := w.proc.DefineAccessorProperty(name, get, js.Value{}, false, false); err != nil {
				return err
			}
		}
		for i, name := range []string{"send", "disconnect"} {
			w.at("", 90+2*i, 36-13*i)
			f, err := process.Unavailable(r, "process."+name+"()")
			if err != nil {
				return err
			}
			if err := w.proc.Set(name, f); err != nil {
				return err
			}
		}
	}
	onMessage, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		message := call.Argument(0)
		return js.Value{}, w.f.Method("", 96, 15, call.This, js.Value{}, func() error { return w.onMessage(message) })
	})
	if err != nil {
		return err
	}
	w.at("", 95, 6)
	if _, err := w.call(w.port, "on", "message", onMessage); err != nil {
		return err
	}
	if w.onUncaught, err = w.proc.Get("_fatalException"); err != nil {
		return err
	}
	w.onUncaught = w.onUncaught.Keep()
	fatal, err := r.NewFunction(fatalName, func(call js.FunctionCall) (js.Value, error) {
		return w.uncaughtIn(call.This, call.Argument(0), call.Argument(1))
	})
	if err != nil {
		return err
	}
	w.fatal = fatal.Keep()
	w.at("", 283, 9)
	if err := w.proc.Set("_fatalException", fatal); err != nil {
		return err
	}
	perf, err := builtin.Binding(r, "performance")
	if err != nil {
		return err
	}
	w.at("", 285, 1)
	if _, err := w.call(perf, "markBootstrapComplete"); err != nil {
		return err
	}
	w.at("", 288, 1)
	if err := resetRegExpStatics(r); err != nil {
		return err
	}
	w.at("", 290, 6)
	_, err = w.call(w.port, "start")
	return err
}

// resetRegExpStatics execs /^/ on the empty string, which resets RegExp's legacy statics before user
// code runs.
func resetRegExpStatics(r *js.Runtime) error {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	exec, err := prim.Get("RegExpPrototypeExec")
	if err != nil {
		return err
	}
	ctor, err := prim.Get("RegExp")
	if err != nil {
		return err
	}
	pattern, err := r.ToValue("^")
	if err != nil {
		return err
	}
	re, err := r.New(ctor, pattern)
	if err != nil {
		return err
	}
	empty, err := r.ToValue("")
	if err != nil {
		return err
	}
	_, err = r.Call(exec, js.Value{}, re, empty)
	return err
}

// require is require(id)[name] of node's own modules.
func (w *workerMain) require(id, name string) (js.Value, error) {
	m, err := builtin.Require(w.r, id)
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}

// call is o[name](...args).
func (w *workerMain) call(o js.Value, name string, args ...any) (js.Value, error) {
	fn, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return w.apply(fn, o, args...)
}

// apply calls fn with this and args, each a js.Value or a Go value ToValue converts.
func (w *workerMain) apply(fn, this js.Value, args ...any) (js.Value, error) {
	vals := make([]js.Value, len(args))
	for i, a := range args {
		if v, ok := a.(js.Value); ok {
			vals[i] = v
			continue
		}
		v, err := w.r.ToValue(a)
		if err != nil {
			return js.Value{}, err
		}
		vals[i] = v
	}
	return w.r.Call(fn, this, vals...)
}

// log is debug(...) of debuglog('worker').
func (w *workerMain) log(format string, args ...any) error {
	_, err := w.apply(w.debug, js.Value{}, fmt.Sprintf(format, args...))
	return err
}

// postType posts {type, ...} to the parent; fields are [key, value] pairs after the type.
func (w *workerMain) postType(typ string, fields ...any) error {
	m, err := w.r.NewObject()
	if err != nil {
		return err
	}
	if err := m.Set("type", w.types[typ]); err != nil {
		return err
	}
	for i := 0; i+1 < len(fields); i += 2 {
		if err := m.Set(fields[i].(string), fields[i+1]); err != nil {
			return err
		}
	}
	_, err = w.call(w.port, "postMessage", m)
	return err
}

func (w *workerMain) is(v js.Value, typ string) bool {
	return v.EqualsString(w.types[typ])
}

// onMessage is the environment port's 'message' listener: the script to load, or the parent's
// side of the worker's stdio.
func (w *workerMain) onMessage(message js.Value) error {
	typ, err := message.Get("type")
	if err != nil {
		return err
	}
	switch {
	case w.is(typ, "LOAD_SCRIPT"):
		return w.loadScript(message)
	case w.is(typ, "STDIO_PAYLOAD"):
		name, err := w.stdioStream(message)
		if err != nil {
			return err
		}
		chunks, err := message.Get("chunks")
		if err != nil {
			return err
		}
		forEach, err := w.prim("ArrayPrototypeForEach")
		if err != nil {
			return err
		}
		push, err := w.r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
			c := call.Argument(0)
			return js.Value{}, w.f.In("", 218, 37, func() error {
				chunk, err := c.Get("chunk")
				if err != nil {
					return err
				}
				encoding, err := c.Get("encoding")
				if err != nil {
					return err
				}
				w.at("", 219, 14)
				stream, err := w.proc.Get(name)
				if err != nil {
					return err
				}
				w.at("", 219, 23)
				_, err = w.call(stream, "push", chunk, encoding)
				return err
			})
		})
		if err != nil {
			return err
		}
		w.at("", 218, 5)
		_, err = w.r.Call(forEach, js.Value{}, chunks, push)
		return err
	}
	assert, err := builtin.Require(w.r, "internal/assert")
	if err != nil {
		return err
	}
	ts, err := typ.ToString()
	if err != nil {
		return err
	}
	ok := w.is(typ, "STDIO_WANTS_MORE_DATA")
	w.at("", 222, 5)
	if _, err := w.apply(assert, js.Value{}, ok, "Unknown worker message type "+ts); err != nil {
		return err
	}
	name, err := w.stdioStream(message)
	if err != nil {
		return err
	}
	w.at("", 227, 12)
	stream, err := w.proc.Get(name)
	if err != nil {
		return err
	}
	w.at("", 227, 20)
	fn, err := stream.GetKey(w.wantsMore)
	if err != nil {
		return err
	}
	w.at("", 227, 49)
	_, err = w.r.Call(fn, stream)
	return err
}

// prim is primordials[name].
func (w *workerMain) prim(name string) (js.Value, error) {
	prim, err := builtin.Primordials(w.r)
	if err != nil {
		return js.Value{}, err
	}
	return prim.Get(name)
}

func (w *workerMain) stdioStream(message js.Value) (string, error) {
	s, err := message.Get("stream")
	if err != nil {
		return "", err
	}
	return s.ToString()
}

// loadScript is LOAD_SCRIPT: the worker's argv, worker_threads' parentPort and workerData, its
// environment data and main thread port, and process.cwd over the parent's working directory
// counter are set up, then its loaders, and the script runs: an internal module, code to evaluate
// (doEval 'classic', or an ES module's for 'module'), or the file as its main module.
func (w *workerMain) loadScript(message js.Value) error {
	r := w.r
	w.at("", 97, 10)
	if _, err := w.call(w.port, "unref"); err != nil {
		return err
	}
	fields := map[string]js.Value{}
	for _, k := range []string{"argv", "cwdCounter", "doEval", "environmentData", "filename", "hasStdin",
		"publicPort", "workerData", "mainThreadPort"} {
		v, err := message.Get(k)
		if err != nil {
			return err
		}
		fields[k] = v
	}
	doEval, filename := fields["doEval"], fields["filename"]
	internal := doEval.EqualsString("internal")
	if !internal {
		if a := fields["argv"]; !a.IsUndefined() {
			argv, err := w.proc.Get("argv")
			if err != nil {
				return err
			}
			pushApply, err := w.prim("ArrayPrototypePushApply")
			if err != nil {
				return err
			}
			w.at("", 112, 9)
			if _, err := r.Call(pushApply, js.Value{}, argv, a); err != nil {
				return err
			}
		}
		w.at("", 115, 28)
		public, err := builtin.Require(r, "worker_threads")
		if err != nil {
			return err
		}
		if err := public.Set("parentPort", fields["publicPort"]); err != nil {
			return err
		}
		if err := public.Set("workerData", fields["workerData"]); err != nil {
			return err
		}
	}
	w.at("", 120, 5)
	assign, err := w.require("internal/worker", "assignEnvironmentData")
	if err != nil {
		return err
	}
	w.at("", 120, 32)
	if _, err := r.Call(assign, js.Value{}, fields["environmentData"]); err != nil {
		return err
	}
	msg, err := messagingOf(r)
	if err != nil {
		return err
	}
	w.at("", 121, 5)
	if err := msg.setupPort(fields["mainThreadPort"]); err != nil {
		return err
	}
	w.at("", 130, 19)
	if err := w.patchCwd(fields["cwdCounter"]); err != nil {
		return err
	}
	loaderWorker := false
	if internal {
		w.at("", 143, 20)
		id, err := w.require("internal/modules/esm/utils", "loaderWorkerId")
		if err != nil {
			return err
		}
		loaderWorker = filename.IsString() && id.IsString() && filename.StrictEquals(id)
	}
	setupUserModules, err := w.require("internal/process/pre_execution", "setupUserModules")
	if err != nil {
		return err
	}
	w.at("", 145, 5)
	if _, err := r.Call(setupUserModules, js.Value{}, r.Bool(loaderWorker)); err != nil {
		return err
	}
	if !fields["hasStdin"].ToBoolean() {
		stdin, err := w.proc.Get("stdin")
		if err != nil {
			return err
		}
		null, err := r.ToValue(nil)
		if err != nil {
			return err
		}
		w.at("", 148, 21)
		if _, err := w.call(stdin, "push", null); err != nil {
			return err
		}
	}
	fname, err := filename.ToString()
	if err != nil {
		return err
	}
	evalName, err := doEval.ToString()
	if err != nil {
		return err
	}
	w.at("", 151, 34)
	cwd, err := w.call(w.proc, "cwd")
	if err != nil {
		return err
	}
	cwdText, err := cwd.ToString()
	if err != nil {
		return err
	}
	w.at("", 150, 5)
	if err := w.log("[%d] starts worker script %s (eval = %s) at cwd = %s", w.t.id, fname, evalName, cwdText); err != nil {
		return err
	}
	w.at("", 152, 10)
	if err := w.postType("UP_AND_RUNNING"); err != nil {
		return err
	}
	switch {
	case internal:
		w.at("", 156, 9)
		mw, err := builtin.Binding(r, "module_wrap")
		if err != nil {
			return err
		}
		safeWeakMap, err := w.prim("SafeWeakMap")
		if err != nil {
			return err
		}
		w.at("", 156, 54)
		m, err := r.New(safeWeakMap)
		if err != nil {
			return err
		}
		if err := mw.Set("callbackMap", m); err != nil {
			return err
		}
		w.at("", 157, 9)
		fn, err := builtin.Require(r, fname)
		if err != nil {
			return err
		}
		w.at("", 157, 26)
		_, err = r.Call(fn, js.Value{}, fields["workerData"], fields["publicPort"])
		return err
	case evalName == "classic" && builtin.OptionString(r, "--input-type") != "module":
		return w.evalClassic(filename)
	case evalName == "classic", evalName == "module":
		eval, err := w.require("internal/process/execution", "evalModuleEntryPoint")
		if err != nil {
			return err
		}
		w.at("", 200, 30)
		p, err := r.Call(eval, js.Value{}, filename)
		if err != nil {
			return err
		}
		onRejected, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
			e := call.Argument(0)
			return js.Value{}, w.f.In("", 201, 11, func() error {
				_, err := w.uncaughtIn(js.Value{}, e, r.Bool(true))
				return err
			})
		})
		if err != nil {
			return err
		}
		then, err := w.prim("PromisePrototypeThen")
		if err != nil {
			return err
		}
		w.at("", 200, 9)
		_, err = r.Call(then, js.Value{}, p, js.Value{}, onRejected)
		return err
	}
	if err := w.spliceArgv(210, filename); err != nil {
		return err
	}
	w.at("", 211, 27)
	cjs, err := builtin.Require(r, "internal/modules/cjs/loader")
	if err != nil {
		return err
	}
	w.at("", 212, 19)
	loader, err := cjs.Get("Module")
	if err != nil {
		return err
	}
	w.at("", 212, 26)
	_, err = w.call(loader, "runMain", filename)
	return err
}

// spliceArgv is ArrayPrototypeSplice(process.argv, 1, 0, name) on the given line: the argv a preload
// may have replaced, with the splice it cannot.
func (w *workerMain) spliceArgv(line int, name any) error {
	argv, err := w.proc.Get("argv")
	if err != nil {
		return err
	}
	splice, err := w.prim("ArrayPrototypeSplice")
	if err != nil {
		return err
	}
	w.at("", line, 9)
	_, err = w.apply(splice, js.Value{}, argv, 1, 0, name)
	return err
}

// evalClassic evaluates the worker's code as `node -e` would: as '[worker eval]', process._eval
// the code.
func (w *workerMain) evalClassic(code js.Value) error {
	r := w.r
	const name = "[worker eval]"
	w.at("", 165, 9)
	if err := w.proc.DefineDataProperty("_eval", code, false, true, true); err != nil {
		return err
	}
	if err := w.spliceArgv(171, name); err != nil {
		return err
	}
	ts := builtin.OptionBool(r, "--experimental-strip-types")
	inputType := builtin.OptionString(r, "--input-type")
	if inputType == "module-typescript" && ts {
		f, err := w.require("internal/process/execution", "parseAndEvalModuleTypeScript")
		if err != nil {
			return err
		}
		w.at("", 178, 11)
		_, err = r.Call(f, js.Value{}, code, r.Bool(false))
		return err
	}
	fn := "evalScript"
	switch {
	case inputType == "commonjs":
	case inputType == "commonjs-typescript" && ts:
		fn = "parseAndEvalCommonjsTypeScript"
	case ts:
		fn = "evalTypeScript"
	}
	f, err := w.require("internal/process/execution", fn)
	if err != nil {
		return err
	}
	w.at("", 194, 9)
	_, err = w.apply(f, js.Value{}, name, code)
	return err
}

// patchCwd makes process.cwd read the parent's working directory again only when the counter the
// parent's process.chdir increments moved.
func (w *workerMain) patchCwd(counter js.Value) error {
	r := w.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	sab, err := prim.Get("globalThis")
	if err == nil {
		sab, err = sab.Get("SharedArrayBuffer")
	}
	if err != nil || sab.IsUndefined() {
		return err
	}
	load, err := prim.Get("AtomicsLoad")
	if err != nil {
		return err
	}
	original, err := w.proc.Get("cwd")
	if err != nil {
		return err
	}
	counter, original, load = counter.Keep(), original.Keep(), load.Keep()
	var cached js.Value
	last := -1.0
	cwd, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
		err := w.f.Method("process.cwd", 131, 32, call.This, js.Value{}, func() error {
			v, err := r.Call(load, js.Value{}, counter, r.Number(0))
			if err != nil {
				return err
			}
			n, err := v.ToNumber()
			if err != nil || n == last {
				return err
			}
			last = n
			w.at("process.cwd", 135, 21)
			v, err = r.Call(original, js.Value{})
			if err != nil {
				return err
			}
			cached = v.Keep()
			return nil
		})
		return cached, err
	})
	if err != nil {
		return err
	}
	if err := w.proc.Set("cwd", cwd); err != nil {
		return err
	}
	return w.io.Set("sharedCwdCounter", counter)
}

// uncaughtIn runs uncaught in the frame of workerOnGlobalUncaughtException called on this: process,
// as process._fatalException, or none when a module's rejection calls it.
func (w *workerMain) uncaughtIn(this, errVal, fromPromise js.Value) (out js.Value, err error) {
	err = w.f.Method(fatalName, 232, 3, this, w.fatal, func() (err error) {
		out, err = w.uncaught(errVal, fromPromise)
		return err
	})
	return out, err
}

// uncaught is workerOnGlobalUncaughtException: an exception no 'uncaughtException' listener
// handled ends the worker with exit code 1 after its 'exit' event, its parent sent the error
// serialized (or word that it could not be).
func (w *workerMain) uncaught(errVal, fromPromise js.Value) (js.Value, error) {
	r := w.r
	if err := w.log("[%d] gets uncaught exception", w.t.id); err != nil {
		return js.Value{}, err
	}
	handled, handlerThrew := false, false
	w.at(fatalName, 236, 15)
	res, err := r.Call(w.onUncaught, js.Value{}, errVal, fromPromise)
	var ex *js.Exception
	switch {
	case errors.As(err, &ex):
		errVal, handlerThrew = ex.Value(), true
	case err != nil:
		return js.Value{}, err
	default:
		handled = res.ToBoolean()
	}
	w.at(fatalName, 241, 3)
	if err := w.log("[%d] uncaught exception handled = %t", w.t.id, handled); err != nil {
		return js.Value{}, err
	}
	if handled {
		return r.Bool(true), nil
	}
	w.at(fatalName, 247, 16)
	exiting, err := w.proc.Get("_exiting")
	if err != nil {
		return js.Value{}, err
	}
	if !exiting.ToBoolean() {
		err := func() error {
			w.at(fatalName, 249, 15)
			if err := w.proc.Set("_exiting", true); err != nil {
				return err
			}
			w.at(fatalName, 250, 15)
			if err := w.proc.Set("exitCode", 1); err != nil {
				return err
			}
			if handlerThrew {
				return nil
			}
			w.at(fatalName, 252, 17)
			emit, err := w.proc.Get("emit")
			if err != nil {
				return err
			}
			w.at(fatalName, 252, 38)
			code, err := w.proc.Get("exitCode")
			if err != nil {
				return err
			}
			w.at(fatalName, 252, 17)
			_, err = w.apply(emit, w.proc, "exit", code)
			return err
		}()
		if err != nil && !errors.As(err, &ex) {
			return js.Value{}, err
		}
	}
	var serialized js.Value
	w.at(fatalName, 261, 32)
	serialize, err := w.require("internal/error_serdes", "serializeError")
	if err == nil {
		w.at(fatalName, 262, 18)
		serialized, err = r.Call(serialize, js.Value{}, errVal)
	}
	if err != nil && !errors.As(err, &ex) {
		return js.Value{}, err
	}
	ok := err == nil && serialized.ToBoolean()
	w.at(fatalName, 266, 3)
	if err := w.log("[%d] uncaught exception serialized = %t", w.t.id, ok); err != nil {
		return js.Value{}, err
	}
	if ok {
		w.at(fatalName, 268, 10)
		err = w.postType("ERROR_MESSAGE", "error", serialized)
	} else {
		w.at(fatalName, 273, 10)
		err = w.postType("COULD_NOT_SERIALIZE_ERROR")
	}
	if err != nil {
		return js.Value{}, err
	}
	w.at(fatalName, 275, 33)
	clear, err := w.require("internal/async_hooks", "clearAsyncIdStack")
	if err != nil {
		return js.Value{}, err
	}
	w.at(fatalName, 276, 3)
	if _, err := r.Call(clear, js.Value{}); err != nil {
		return js.Value{}, err
	}
	w.at(fatalName, 278, 11)
	return w.call(w.proc, "exit")
}
