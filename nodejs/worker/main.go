package worker

import (
	"errors"
	"fmt"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/process"
)

// workerMain is the state of lib/internal/main/worker_thread.js on the worker's Runtime.
type workerMain struct {
	t     *thread
	r     *js.Runtime
	proc  js.Value
	port  js.Value
	io    js.Value
	debug js.Value
	types map[string]string // internal/worker/io's messageTypes
	// wantsMore is kStdioWantsMoreDataCallback; onUncaught, process._fatalException before the
	// worker's replaced it (onGlobalUncaughtException).
	wantsMore, onUncaught js.Value
}

// main is lib/internal/main/worker_thread.js: the worker takes the script to run (and its stdin)
// from its environment port, and an uncaught exception goes to its parent before it exits.
func (t *thread) main(r *js.Runtime) error {
	w := &workerMain{t: t, r: r, port: t.envPort, types: map[string]string{}}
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
	// prepareWorkerThreadExecution's part of prepareExecution that warp's bootstrap leaves to it.
	initializeDns, err := w.require("internal/dns/utils", "initializeDns")
	if err != nil {
		return err
	}
	if _, err := w.apply(initializeDns, js.Value{}); err != nil {
		return err
	}
	if err := w.log("[%d] is setting up worker child environment", t.id); err != nil {
		return err
	}
	if fd, _ := t.host.LookupEnv("NODE_CHANNEL_FD"); fd != "" {
		for _, name := range []string{"channel", "connected"} {
			get, err := process.Unavailable(r, "process."+name)
			if err != nil {
				return err
			}
			if err := w.proc.DefineAccessorProperty(name, get, js.Value{}, false, false); err != nil {
				return err
			}
		}
		for _, name := range []string{"send", "disconnect"} {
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
		return js.Value{}, w.onMessage(call.Argument(0))
	})
	if err != nil {
		return err
	}
	if _, err := w.call(w.port, "on", "message", onMessage); err != nil {
		return err
	}
	if w.onUncaught, err = w.proc.Get("_fatalException"); err != nil {
		return err
	}
	w.onUncaught = w.onUncaught.Keep()
	fatal, err := r.NewFunction("workerOnGlobalUncaughtException", func(call js.FunctionCall) (js.Value, error) {
		return w.uncaught(call.Argument(0), call.Argument(1))
	})
	if err != nil {
		return err
	}
	if err := w.proc.Set("_fatalException", fatal); err != nil {
		return err
	}
	perf, err := builtin.Binding(r, "performance")
	if err != nil {
		return err
	}
	if _, err := w.call(perf, "markBootstrapComplete"); err != nil {
		return err
	}
	if err := resetRegExpStatics(r); err != nil {
		return err
	}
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
	return v.IsString() && v.String() == w.types[typ]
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
		stream, err := w.proc.Get(name)
		if err != nil {
			return err
		}
		chunks, err := message.Get("chunks")
		if err != nil {
			return err
		}
		n, err := chunks.Length()
		if err != nil {
			return err
		}
		for i := range n {
			c, err := chunks.GetIndex(i)
			if err != nil {
				return err
			}
			chunk, err := c.Get("chunk")
			if err != nil {
				return err
			}
			encoding, err := c.Get("encoding")
			if err != nil {
				return err
			}
			if _, err := w.call(stream, "push", chunk, encoding); err != nil {
				return err
			}
		}
		return nil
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
	if _, err := w.apply(assert, js.Value{}, ok, "Unknown worker message type "+ts); err != nil {
		return err
	}
	name, err := w.stdioStream(message)
	if err != nil {
		return err
	}
	stream, err := w.proc.Get(name)
	if err != nil {
		return err
	}
	fn, err := stream.GetKey(w.wantsMore)
	if err != nil {
		return err
	}
	_, err = w.r.Call(fn, stream)
	return err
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
	internal := doEval.IsString() && doEval.String() == "internal"
	argv, err := w.proc.Get("argv")
	if err != nil {
		return err
	}
	if !internal {
		if a := fields["argv"]; !a.IsUndefined() {
			n, err := a.Length()
			if err != nil {
				return err
			}
			for i := range n {
				v, err := a.GetIndex(i)
				if err != nil {
					return err
				}
				if _, err := w.call(argv, "push", v); err != nil {
					return err
				}
			}
		}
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
	assign, err := w.require("internal/worker", "assignEnvironmentData")
	if err != nil {
		return err
	}
	if _, err := r.Call(assign, js.Value{}, fields["environmentData"]); err != nil {
		return err
	}
	msg, err := messagingOf(r)
	if err != nil {
		return err
	}
	if err := msg.setupPort(fields["mainThreadPort"]); err != nil {
		return err
	}
	if err := w.patchCwd(fields["cwdCounter"]); err != nil {
		return err
	}
	loaderWorker := false
	if internal {
		id, err := w.require("internal/modules/esm/utils", "loaderWorkerId")
		if err != nil {
			return err
		}
		loaderWorker = filename.IsString() && id.IsString() && filename.String() == id.String()
	}
	setupUserModules, err := w.require("internal/process/pre_execution", "setupUserModules")
	if err != nil {
		return err
	}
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
		if _, err := w.call(stdin, "push", null); err != nil {
			return err
		}
	}
	cwd, err := w.call(w.proc, "cwd")
	if err != nil {
		return err
	}
	evalName, err := doEval.ToString()
	if err != nil {
		return err
	}
	fname, err := filename.ToString()
	if err != nil {
		return err
	}
	if err := w.log("[%d] starts worker script %s (eval = %s) at cwd = %s", w.t.id, fname, evalName, cwd.String()); err != nil {
		return err
	}
	if err := w.postType("UP_AND_RUNNING"); err != nil {
		return err
	}
	switch {
	case internal:
		mw, err := builtin.Binding(r, "module_wrap")
		if err != nil {
			return err
		}
		prim, err := builtin.Primordials(r)
		if err != nil {
			return err
		}
		safeWeakMap, err := prim.Get("SafeWeakMap")
		if err != nil {
			return err
		}
		m, err := r.New(safeWeakMap)
		if err != nil {
			return err
		}
		if err := mw.Set("callbackMap", m); err != nil {
			return err
		}
		fn, err := builtin.Require(r, fname)
		if err != nil {
			return err
		}
		_, err = r.Call(fn, js.Value{}, fields["workerData"], fields["publicPort"])
		return err
	case evalName == "classic" && builtin.OptionValue("--input-type") != "module":
		return w.evalClassic(argv, filename)
	case evalName == "classic", evalName == "module":
		eval, err := w.require("internal/process/execution", "evalModuleEntryPoint")
		if err != nil {
			return err
		}
		p, err := r.Call(eval, js.Value{}, filename)
		if err != nil {
			return err
		}
		onRejected, err := r.NewFunction("", func(call js.FunctionCall) (js.Value, error) {
			return w.uncaught(call.Argument(0), r.Bool(true))
		})
		if err != nil {
			return err
		}
		prim, err := builtin.Primordials(r)
		if err != nil {
			return err
		}
		then, err := prim.Get("PromisePrototypeThen")
		if err != nil {
			return err
		}
		_, err = r.Call(then, js.Value{}, p, js.Value{}, onRejected)
		return err
	}
	if _, err := w.call(argv, "splice", 1, 0, filename); err != nil {
		return err
	}
	loader, err := w.require("internal/modules/cjs/loader", "Module")
	if err != nil {
		return err
	}
	_, err = w.call(loader, "runMain", filename)
	return err
}

// evalClassic evaluates the worker's code as `node -e` would: as '[worker eval]', process._eval
// the code.
func (w *workerMain) evalClassic(argv, code js.Value) error {
	r := w.r
	const name = "[worker eval]"
	if err := w.proc.DefineDataProperty("_eval", code, false, true, true); err != nil {
		return err
	}
	if _, err := w.call(argv, "splice", 1, 0, name); err != nil {
		return err
	}
	ts := builtin.OptionValue("--experimental-strip-types") == true
	inputType := builtin.OptionValue("--input-type")
	if inputType == "module-typescript" && ts {
		f, err := w.require("internal/process/execution", "parseAndEvalModuleTypeScript")
		if err != nil {
			return err
		}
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
	cwd, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) {
		v, err := r.Call(load, js.Value{}, counter, r.Number(0))
		if err != nil {
			return js.Value{}, err
		}
		n, err := v.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if n == last {
			return cached, nil
		}
		last = n
		if cached, err = r.Call(original, js.Value{}); err != nil {
			return js.Value{}, err
		}
		cached = cached.Keep()
		return cached, nil
	})
	if err != nil {
		return err
	}
	if err := w.proc.Set("cwd", cwd); err != nil {
		return err
	}
	return w.io.Set("sharedCwdCounter", counter)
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
	if err := w.log("[%d] uncaught exception handled = %t", w.t.id, handled); err != nil {
		return js.Value{}, err
	}
	if handled {
		return r.Bool(true), nil
	}
	exiting, err := w.proc.Get("_exiting")
	if err != nil {
		return js.Value{}, err
	}
	if !exiting.ToBoolean() {
		err := func() error {
			if err := w.proc.Set("_exiting", true); err != nil {
				return err
			}
			if err := w.proc.Set("exitCode", 1); err != nil {
				return err
			}
			if handlerThrew {
				return nil
			}
			code, err := w.proc.Get("exitCode")
			if err != nil {
				return err
			}
			_, err = w.call(w.proc, "emit", "exit", code)
			return err
		}()
		if err != nil && !errors.As(err, &ex) {
			return js.Value{}, err
		}
	}
	var serialized js.Value
	serialize, err := w.require("internal/error_serdes", "serializeError")
	if err == nil {
		serialized, err = r.Call(serialize, js.Value{}, errVal)
	}
	if err != nil && !errors.As(err, &ex) {
		return js.Value{}, err
	}
	ok := err == nil && serialized.ToBoolean()
	if err := w.log("[%d] uncaught exception serialized = %t", w.t.id, ok); err != nil {
		return js.Value{}, err
	}
	if ok {
		err = w.postType("ERROR_MESSAGE", "error", serialized)
	} else {
		err = w.postType("COULD_NOT_SERIALIZE_ERROR")
	}
	if err != nil {
		return js.Value{}, err
	}
	clear, err := w.require("internal/async_hooks", "clearAsyncIdStack")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := r.Call(clear, js.Value{}); err != nil {
		return js.Value{}, err
	}
	return w.call(w.proc, "exit")
}
