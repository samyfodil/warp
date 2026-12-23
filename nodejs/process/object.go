package process

import (
	"io"
	"math"
	"runtime"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/amaro"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/modules"
	"github.com/samyfodil/warp/nodejs/require"
)

// The process object, built as node builds it, so its properties come in node's order: the C++
// process object (CreateProcessObject), what the builtin loader adds (realm.js), node's bootstrap
// (bootstrap/node.js, the main-thread and process-state switches), the env proxy and then
// PatchProcessObject and pre-execution. The loader's main module adds mainModule last.

// Invocation is how the program was started, as process.argv0, argv and execPath report it: an
// embedder sets it (WithInvocation) for the process object to be made with. An empty field takes the
// host's (hostos.Argver): its command line, its first word, its executable.
type Invocation struct {
	Argv0    string
	Argv     []string
	ExecPath string
	// NodeArgs are the arguments the executable at ExecPath takes, after its name, to run its command
	// line as node does (warp's node subcommand): a child process started on process.execPath, as
	// fork starts one, gets them before its own. None for an ExecPath that is node.
	NodeArgs []string
	// ExecArgv is process.execArgv: none for warp's own command line, which takes none of node's
	// flags; a worker's, the execArgv its options gave.
	ExecArgv []string
	// Worker is a worker thread's process: it is not the main thread and does not own the process
	// state (bootstrap/switches/is_not_main_thread.js and does_not_own_process_state.js).
	Worker bool
	// CommandLine is the process's own command line, which a diagnostic report shows (node's
	// cmdline). Without one, a report shows Argv0, NodeArgs, ExecArgv and the rest of Argv.
	CommandLine []string
}

type invocationKey struct{}

// WithInvocation is the engine option that gives a runtime's process object inv.
func WithInvocation(inv Invocation) js.Option { return js.WithData(invocationKey{}, inv) }

// NodeCommand is how a child process runs as node: process.execPath, and the arguments it takes before
// node's own command line (Invocation.NodeArgs).
func NodeCommand(r *js.Runtime) (execPath string, args []string) {
	inv := invocationOf(r, r.Host())
	return inv.ExecPath, inv.NodeArgs
}

// InvocationOf is how r's program was started (WithInvocation, the host's for an empty field).
func InvocationOf(r *js.Runtime) Invocation { return invocationOf(r, r.Host()) }

func invocationOf(r *js.Runtime, h *hostos.Host) Invocation {
	inv, _ := r.Data(invocationKey{}).(Invocation)
	args, exe := argv(h)
	if inv.Argv == nil {
		inv.Argv = args
	}
	if inv.ExecPath == "" {
		inv.ExecPath = exe
	}
	if inv.Argv0 == "" && len(args) > 0 {
		inv.Argv0 = args[0]
	}
	return inv
}

// builder defines process's properties in order; the first error stops it.
type builder struct {
	r   *js.Runtime
	o   js.Value
	err error
}

func (b *builder) value(v any) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	if jv, ok := v.(js.Value); ok {
		return jv
	}
	jv, err := b.r.ToValue(v)
	b.err = err
	return jv
}

// data defines name as a data property with the given attributes.
func (b *builder) data(name string, v any, writable, enumerable, configurable bool) {
	jv := b.value(v)
	if b.err == nil {
		b.err = b.o.DefineDataProperty(name, jv, writable, enumerable, configurable)
	}
}

// set is an assignment, process.name = v.
func (b *builder) set(name string, v any) {
	jv := b.value(v)
	if b.err == nil {
		b.err = b.o.Set(name, jv)
	}
}

// fn is a function named name of the given length, not a constructor.
func (b *builder) fn(name string, length int, f js.Func) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	v, err := b.r.NewMethod(name, length, f)
	b.err = err
	return v
}

// scopedFn is fn as a scoped method: the Values its call makes are its locals.
func (b *builder) scopedFn(name string, length int, f js.Func) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	v, err := b.r.NewScopedMethod(name, length, f)
	b.err = err
	return v
}

// jsFn is a function as node's lib writes one: named name, of the given length, with a prototype
// object and constructible.
func (b *builder) jsFn(name string, length int, f js.Func) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	v, err := b.r.NewConstructor(name, f)
	if err == nil {
		err = v.DefineDataProperty("length", b.value(length), false, false, true)
	}
	b.err = err
	return v
}

// jsMethod assigns process.name a jsFn named fnName.
func (b *builder) jsMethod(name, fnName string, length int, f js.Func) js.Value {
	v := b.jsFn(fnName, length, f)
	b.set(name, v)
	return v
}

// rawJSMethod is jsMethod for a raw function.
func (b *builder) rawJSMethod(name, fnName string, length int, f js.RawFunc) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	v, err := b.r.NewRawConstructor(fnName, f)
	if err == nil {
		err = v.DefineDataProperty("length", b.value(length), false, false, true)
	}
	b.err = err
	b.set(name, v)
	return v
}

// method assigns process.name a function named fnName.
func (b *builder) method(name, fnName string, length int, f js.Func) js.Value {
	v := b.fn(fnName, length, f)
	b.set(name, v)
	return v
}

// accessor defines name as an accessor whose functions are named get and set, as an object
// literal's are; a nil set leaves it without one.
func (b *builder) accessor(name string, get js.Func, set js.Func, enumerable, configurable bool) {
	b.define(name, b.fn("get", 0, get), set, b.fn, enumerable, configurable)
}

// scopedAccessor is accessor with scoped get and set: a Value either keeps past its call is kept
// with Keep.
func (b *builder) scopedAccessor(name string, get js.Func, set js.Func, enumerable, configurable bool) {
	b.define(name, b.scopedFn("get", 0, get), set, b.scopedFn, enumerable, configurable)
}

func (b *builder) define(name string, g js.Value, set js.Func, fn func(string, int, js.Func) js.Value, enumerable, configurable bool) {
	var s js.Value
	if set != nil {
		s = fn("set", 1, set)
	}
	if b.err == nil {
		b.err = b.o.DefineAccessorProperty(name, g, s, enumerable, configurable)
	}
}

// arch is node's process.arch for the Go target.
func arch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	}
	return runtime.GOARCH
}

// argv and execPath are the host process's command line and executable (hostos.Argver); empty where
// the host gives none.
func argv(h *hostos.Host) ([]string, string) {
	a, ok := h.Proc.(hostos.Argver)
	if !ok {
		return []string{}, ""
	}
	args := a.Args()
	exe, err := a.Executable()
	if err != nil && len(args) > 0 {
		exe = args[0]
	}
	return args, exe
}

// Require builds the process object over the module's exports.
func Require(r *js.Runtime, module js.Value) error {
	o, err := module.Get("exports")
	if err != nil {
		return err
	}
	p := &proc{r: r, o: o, st: nodehost.Of(r), loop: eventloop.Get(r), bootFrames: goutil.NewFrames(r, "node:internal/bootstrap/node")}
	p.h = p.st.Host
	p.inv = invocationOf(r, p.h)
	if p.loop == nil {
		p.exit = &localExit{}
	} else {
		p.exit = p.loop
	}
	r.SetData(procKey{}, p)
	return p.build()
}

// exitState is process._exiting and process.exitCode: the loop's, or the process's own without one.
type exitState interface {
	Exiting() bool
	SetExiting(bool) error
	ProcessExitCode() (int, bool)
	SetProcessExitCode(int, bool)
}

type localExit struct {
	exiting bool
	code    int
	has     bool
}

func (l *localExit) Exiting() bool                         { return l.exiting }
func (l *localExit) SetExiting(b bool) error               { l.exiting = b; return nil }
func (l *localExit) ProcessExitCode() (int, bool)          { return l.code, l.has }
func (l *localExit) SetProcessExitCode(code int, has bool) { l.code, l.has = code, has }

type proc struct {
	r    *js.Runtime
	o    js.Value
	st   *nodehost.State
	h    *hostos.Host
	loop *eventloop.EventLoop
	inv  Invocation
	exit exitState

	debugPort int
	stdio     stdio
	nat       *natives
	pt        *perThread
	ex        *execution
	// bootFrames are the frames of lib/internal/bootstrap/node.js's functions on process.
	bootFrames *goutil.Frames
}

func (p *proc) build() error {
	r, o := p.r, p.o
	b := &builder{r: r, o: o}
	if err := p.createProcessObject(b); err != nil {
		return err
	}
	if err := builtin.BootstrapRealm(r, o); err != nil {
		return err
	}
	if err := installEmitter(r, o); err != nil {
		return err
	}
	b.set("domain", nil)
	p.exitAccessors(b)
	b.set("_exiting", false)
	b.data("config", p.config(b), false, true, true)
	p.methods(b)
	p.credentials(b)
	p.allowedFlags(b)
	b.data("features", p.features(b), false, true, false)
	p.uncaught(b)
	w := &warnings{r: r, process: o}
	w.emit = b.jsMethod("emitWarning", "emitWarning", 4, w.emitWarning).Keep()
	r.SetData(warningsKey{}, w)
	p.ticks(b)
	p.sourceMaps(b)
	if b.err == nil {
		var getBuiltin js.Value
		getBuiltin, b.err = modules.GetBuiltinModule(r)
		b.set("getBuiltinModule", getBuiltin)
	}
	if p.inv.Worker {
		p.notMainThread(b)
		p.notOwnProcessState(b)
	} else {
		p.mainThread(b)
		p.ownProcessState(b)
	}
	if b.err != nil {
		return b.err
	}
	env, err := newEnv(r, p.h.Env)
	if err != nil {
		return err
	}
	b.set("env", env)
	p.patchProcessObject(b)
	if b.err != nil {
		return b.err
	}
	if p.loop != nil {
		return p.loop.AttachProcess(o)
	}
	return nil
}

// opensslVersion is the OpenSSL release node 23.11.1 builds with.
const opensslVersion = "3.0.16"

// componentVersions are process.versions, by name, in node's order: node; amaro, whose wasm strips
// TypeScript (internal/util's noTypeScript is its absence); and openssl for the crypto and TLS that
// stand in for node's OpenSSL build (config's hasOpenSSL, crypto.constants.OPENSSL_VERSION_NUMBER):
// node's lib and packages take versions.openssl for crypto support. Warp has no V8 or libuv whose
// versions it could report.
func componentVersions() [][2]string {
	return [][2]string{{"node", strings.TrimPrefix(eventloop.NodeVersion, "v")}, {"amaro", amaro.Version}, {"openssl", opensslVersion}}
}

// createProcessObject is node's CreateProcessObject: version, versions, arch, platform, release,
// _rawDebug.
func (p *proc) createProcessObject(b *builder) error {
	r := p.r
	ctor, err := r.NewConstructor("process", nil)
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := p.o.SetPrototype(proto); err != nil {
		return err
	}
	b.data("version", eventloop.NodeVersion, false, true, true)
	versions, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, kv := range componentVersions() {
		if err := versions.DefineDataProperty(kv[0], b.value(kv[1]), false, true, true); err != nil {
			return err
		}
	}
	b.data("versions", versions, false, true, true)
	b.data("arch", arch(), false, true, true)
	b.data("platform", goutil.Platform(), false, true, true)
	release, err := newRelease(r)
	if err != nil {
		return err
	}
	b.data("release", release, false, true, true)
	b.method("_rawDebug", "_rawDebug", 0, p.rawDebug)
	return b.err
}

// installEmitter makes process an EventEmitter as node's bootstrap does: its prototype, the process
// template's prototype object (ObjectGetPrototypeOf(process), which needs no Object.prototype's
// __proto__ --disable-proto takes away), inherits from EventEmitter.prototype, and EventEmitter
// initializes it.
func installEmitter(r *js.Runtime, o js.Value) error {
	proto, err := o.Prototype()
	if err != nil {
		return err
	}
	ee, err := require.Require(r, events.ModuleName)
	if err != nil {
		return err
	}
	eeProto, err := ee.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if _, err := r.Call(ee, o); err != nil {
		return err
	}
	tag, err := r.Symbol("toStringTag")
	if err != nil {
		return err
	}
	name, err := r.ToValue("process")
	if err != nil {
		return err
	}
	return o.DefineDataProperty(tag, name, true, false, false)
}

// exitAccessors are process._exiting and process.exitCode. With a loop, _exiting's getter and setter
// are the loop's JS functions, which a read runs with no host call, as node's do.
func (p *proc) exitAccessors(b *builder) {
	r := p.r
	if p.loop != nil {
		get, set, err := p.loop.ExitingAccessor()
		if err == nil {
			err = p.o.DefineAccessorProperty("_exiting", get, set, true, true)
		}
		if err != nil && b.err == nil {
			b.err = err
		}
	} else {
		b.scopedAccessor("_exiting", func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(p.exit.Exiting())
		}, func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, p.exit.SetExiting(call.Argument(0).ToBoolean())
		}, true, true)
	}
	get := b.scopedFn("get", 0, func(js.FunctionCall) (js.Value, error) {
		code, has := p.exit.ProcessExitCode()
		if !has {
			return js.Value{}, nil
		}
		return r.ToValue(code)
	})
	var set js.Value
	set = b.scopedFn("set", 1, func(call js.FunctionCall) (js.Value, error) {
		code := call.Argument(0)
		if code.IsNullish() {
			p.exit.SetProcessExitCode(0, false)
			return js.Value{}, nil
		}
		value := code
		if code.IsString() && !code.EqualsString("") {
			n, err := code.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if !math.IsNaN(n) { // a numeric string is its number
				if value, err = r.ToValue(n); err != nil {
					return js.Value{}, err
				}
			}
		}
		err := p.bootFrames.Method("set", 119, 9, call.This, set, func() error {
			return errors.ValidateInteger(r, value, "code")
		})
		if err != nil {
			return js.Value{}, err
		}
		n, err := value.ToInteger()
		if err != nil {
			return js.Value{}, err
		}
		p.exit.SetProcessExitCode(int(n), true)
		return js.Value{}, nil
	})
	if b.err == nil {
		set = set.Keep()
		b.err = b.o.DefineAccessorProperty("exitCode", get, set, true, false)
	}
}

// config is process.config: the builtins binding's config, node's serialized config.gypi, parsed and
// frozen throughout.
func (p *proc) config(b *builder) js.Value {
	if b.err != nil {
		return js.Value{}
	}
	src, err := builtin.Config()
	if err != nil {
		b.err = err
		return js.Value{}
	}
	jsonObj, err := p.r.Get("JSON")
	if err != nil {
		b.err = err
		return js.Value{}
	}
	parse, err := jsonObj.Get("parse")
	if err != nil {
		b.err = err
		return js.Value{}
	}
	object, err := p.r.Get("Object")
	if err != nil {
		b.err = err
		return js.Value{}
	}
	freeze, err := object.Get("freeze")
	if err != nil {
		b.err = err
		return js.Value{}
	}
	reviver := b.fn("", 2, func(call js.FunctionCall) (js.Value, error) {
		return p.r.Call(freeze, object, call.Argument(1))
	})
	v, err := p.r.Call(parse, jsonObj, b.value(src), reviver)
	if b.err == nil {
		b.err = err
	}
	return v
}

// features is process.features.
func (p *proc) features(b *builder) js.Value {
	r := p.r
	if b.err != nil {
		return js.Value{}
	}
	o, err := r.NewObject()
	if err != nil {
		b.err = err
		return js.Value{}
	}
	for _, kv := range []struct {
		k string
		v bool
	}{{"inspector", false}, {"debug", false}, {"uv", true}, {"ipv6", true},
		{"tls_alpn", true}, {"tls_sni", true}, {"tls_ocsp", true}, {"tls", true}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			b.err = err
			return js.Value{}
		}
	}
	getters := []struct {
		k string
		f js.Func
	}{
		// No code cache is built in: every builtin compiles from its source.
		{"cached_builtins", func(js.FunctionCall) (js.Value, error) { return r.ToValue(false) }},
		{"require_module", func(js.FunctionCall) (js.Value, error) {
			return builtin.OptionJS(r, "--experimental-require-module")
		}},
		{"typescript", func(js.FunctionCall) (js.Value, error) {
			switch {
			case builtin.OptionBool(r, "--experimental-transform-types"):
				return r.ToValue("transform")
			case builtin.OptionBool(r, "--experimental-strip-types"):
				return r.ToValue("strip")
			}
			return r.ToValue(false)
		}},
	}
	for _, g := range getters {
		f := b.fn("get "+g.k, 0, g.f)
		if b.err != nil {
			return js.Value{}
		}
		if err := o.DefineAccessorProperty(g.k, f, js.Value{}, true, true); err != nil {
			b.err = err
			return js.Value{}
		}
	}
	return o
}

// uncaught is internal/process/execution's handler as process._fatalException, and its capture
// callback's setter and test, as bootstrap/node puts them on process.
func (p *proc) uncaught(b *builder) {
	e, err := newExecution(p)
	if err != nil {
		if b.err == nil {
			b.err = err
		}
		return
	}
	p.ex = e
	b.set("_fatalException", e.fatal)
	b.set("setUncaughtExceptionCaptureCallback", e.fns[xSetCapture])
	b.set("hasUncaughtExceptionCaptureCallback", e.fns[xHasCapture])
}

// ticks is process.nextTick and process._tickCallback: the loop's tick queue, or without a loop a
// promise job per tick.
func (p *proc) ticks(b *builder) {
	r := p.r
	if p.loop != nil {
		nt, err := p.loop.NextTick()
		if err != nil && b.err == nil {
			b.err = err
		}
		b.set("nextTick", nt)
		b.rawJSMethod("_tickCallback", "runNextTicks", 0, func(js.RawCall) (js.Raw, error) {
			return js.Raw{}, p.loop.RunNextTicks()
		})
		if b.err == nil {
			b.err = p.loop.ListenForRejections(p.o)
		}
		return
	}
	b.jsMethod("nextTick", "nextTick", 1, func(call js.FunctionCall) (js.Value, error) {
		fn := call.Argument(0)
		if err := errors.ValidateFunction(r, fn, "callback"); err != nil {
			return js.Value{}, err
		}
		if p.exit.Exiting() {
			return js.Value{}, nil
		}
		args := append([]js.Value(nil), call.Arguments[1:]...)
		job, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return r.Call(fn, js.Value{}, args...) })
		if err != nil {
			return js.Value{}, err
		}
		promise, err := r.Get("Promise")
		if err != nil {
			return js.Value{}, err
		}
		resolve, err := promise.Get("resolve")
		if err != nil {
			return js.Value{}, err
		}
		pr, err := r.Call(resolve, promise)
		if err != nil {
			return js.Value{}, err
		}
		then, err := pr.Get("then")
		if err != nil {
			return js.Value{}, err
		}
		_, err = r.Call(then, pr, job)
		return js.Value{}, err
	})
	// Without a loop there is no queue to run: the ticks are promise jobs, run with the microtasks.
	b.jsMethod("_tickCallback", "runNextTicks", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
}

// sourceMaps is process.sourceMapsEnabled and process.setSourceMapsEnabled, over node's
// lib/internal/source_map/source_map_cache.js, which node's module loaders map stack frames with.
func (p *proc) sourceMaps(b *builder) {
	r := p.r
	cache := func() (js.Value, error) { return builtin.Require(r, "internal/source_map/source_map_cache") }
	b.accessor("sourceMapsEnabled", func(js.FunctionCall) (js.Value, error) {
		c, err := cache()
		if err != nil {
			return js.Value{}, err
		}
		support, err := p.call(c, "getSourceMapsSupport")
		if err != nil {
			return js.Value{}, err
		}
		return support.Get("enabled")
	}, nil, true, true)
	b.jsMethod("setSourceMapsEnabled", "setSourceMapsEnabled", 1, func(call js.FunctionCall) (js.Value, error) {
		c, err := cache()
		if err != nil {
			return js.Value{}, err
		}
		val := call.Argument(0)
		opts, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		null, err := r.ToValue(nil)
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.SetPrototype(null); err != nil {
			return js.Value{}, err
		}
		for _, k := range []string{"nodeModules", "generatedCode"} {
			if err := opts.Set(k, val); err != nil {
				return js.Value{}, err
			}
		}
		_, err = p.call(c, "setSourceMapsSupport", val, opts)
		return js.Value{}, err
	})
}

// mainThread is bootstrap/switches/is_main_thread.js: the debugger and profiler hooks and the stdio
// streams, made on first use.
func (p *proc) mainThread(b *builder) {
	if b.err != nil {
		return
	}
	n, err := p.natives()
	if err != nil {
		b.err = err
		return
	}
	b.set("_debugProcess", n.fn[nDebugProcess])
	b.set("_debugEnd", n.fn[nDebugEnd])
	b.method("_startProfilerIdleNotifier", "", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	b.method("_stopProfilerIdleNotifier", "", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	p.stdio.p = p
	for _, s := range []struct {
		name, getter string
		get          func() (js.Value, error)
	}{
		{"stdout", "getStdout", func() (js.Value, error) { return p.stdio.output(1, &p.stdio.stdout) }},
		{"stdin", "getStdin", p.stdio.getStdin},
		{"stderr", "getStderr", func() (js.Value, error) { return p.stdio.output(2, &p.stdio.stderr) }},
	} {
		get := b.scopedFn(s.getter, 0, func(js.FunctionCall) (js.Value, error) { return s.get() })
		if b.err == nil {
			b.err = p.o.DefineAccessorProperty(s.name, get, js.Value{}, true, true)
		}
	}
	reset := b.jsFn("", 0, func(js.FunctionCall) (js.Value, error) {
		p.stdio.stdin, p.stdio.stdout, p.stdio.stderr = js.Value{}, js.Value{}, js.Value{}
		return js.Value{}, nil
	})
	if b.err == nil {
		b.err = n.obj.Set("resetStdioForTesting", reset)
	}
	// Worker threads don't receive signals: only the main thread listens for them.
	p.signalListeners(b)
}

// debugProcess is the native _debugProcess(pid): node starts another process's inspector by sending
// it SIGUSR1.
func (p *proc) debugProcess(call js.FunctionCall) (js.Value, error) {
	r := p.r
	if len(call.Arguments) < 1 {
		return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_MISSING_ARGS", "Invalid number of arguments."))
	}
	pid, err := call.Argument(0).ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	usr1, _ := builtin.SignalNumber("SIGUSR1")
	if err := p.kill(int(pid), usr1); err != nil {
		return js.Value{}, p.cErrnoException(err, "kill")
	}
	return js.Value{}, nil
}

// patchProcessObject is node's PatchProcessObject and pre-execution's patchProcessObject: title,
// argv, execArgv, pid, ppid, execPath, debugPort, argv0, then the read-only option aliases
// (_preload_modules).
func (p *proc) patchProcessObject(b *builder) {
	p.patchNative(b)
	b.data("argv0", p.inv.Argv0, false, true, false)
	p.exit.SetProcessExitCode(0, false)
	if err := p.exit.SetExiting(false); err != nil && b.err == nil {
		b.err = err
	}
	p.optionAliases(b)
}

// patchNative is the native patchProcessObject(process): title, argv, execArgv, pid, ppid, execPath
// and debugPort on b's object.
func (p *proc) patchNative(b *builder) {
	r := p.r
	if b.err != nil {
		return
	}
	// The title is the process's (uv_get_process_title): --title's from the start, and only the
	// thread that owns the process state sets it; a worker's assignment makes its own property.
	title := func() (js.Value, error) { return r.ToValue(p.st.Title(p.inv.Argv0)) }
	var setTitle func(js.Value) error
	if !p.inv.Worker {
		if t := builtin.OptionString(r, "--title"); t != "" {
			p.st.SetTitle(t)
		}
		// A value whose string throws still sets the title, to "", as node's Utf8Value of it is.
		setTitle = func(v js.Value) error {
			s, err := v.ToString()
			p.st.SetTitle(s)
			return err
		}
	}
	b.err = b.o.SetNativeDataProperty("title", title, setTitle, true)
	argv := p.inv.Argv
	if len(argv) > 0 {
		argv = append([]string{p.inv.ExecPath}, argv[1:]...)
	}
	b.set("argv", argv)
	execArgv := p.inv.ExecArgv
	if execArgv == nil {
		execArgv = []string{}
	}
	b.set("execArgv", execArgv)
	b.data("pid", p.h.Proc.Getpid(), false, true, true)
	if b.err == nil {
		b.err = b.o.SetNativeDataProperty("ppid", func() (js.Value, error) { return r.ToValue(p.h.Proc.Getppid()) }, nil, true)
	}
	b.set("execPath", p.inv.ExecPath)
	p.debugPort = 9229
	if b.err == nil {
		b.err = b.o.SetNativeDataProperty("debugPort", func() (js.Value, error) { return r.ToValue(p.debugPort) }, func(v js.Value) error {
			n, err := v.ToNumber()
			if err != nil {
				n = 0
			}
			port := toInt32(n)
			if (port != 0 && port < 1024) || port > 65535 {
				ex, err := errors.NewNativeError(r, "RangeError", "ERR_OUT_OF_RANGE", "process.debugPort must be 0 or in range 1024 to 65535")
				if err != nil {
					return err
				}
				return r.Throw(ex)
			}
			p.debugPort = int(port)
			return nil
		}, true)
	}
}

// optionAliases are pre-execution's read-only aliases of the options set (addReadOnlyProcessAlias).
func (p *proc) optionAliases(b *builder) {
	for _, alias := range []struct {
		name, option string
		enumerable   bool
	}{
		{"_eval", "--eval", true}, {"_print_eval", "--print", true}, {"_syntax_check_only", "--check", true},
		{"_forceRepl", "--interactive", true}, {"_preload_modules", "--require", true},
		{"noDeprecation", "--no-deprecation", true}, {"noProcessWarnings", "--no-warnings", true},
		{"traceProcessWarnings", "--trace-warnings", true}, {"throwDeprecation", "--throw-deprecation", true},
		{"profProcess", "--prof-process", true}, {"traceDeprecation", "--trace-deprecation", true},
		{"_breakFirstLine", "--inspect-brk", false}, {"_breakNodeFirstLine", "--inspect-brk-node", false},
	} {
		v := builtin.OptionValue(p.r, alias.option)
		if !optionTruthy(v) {
			continue
		}
		b.data(alias.name, v, false, alias.enumerable, true)
	}
}

// optionTruthy is a getOptionValue result's truthiness in JS (an array, empty or not, is truthy).
func optionTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && x == x
	}
	return true
}

// rawDebug is the native _rawDebug(message): message and a newline on stderr, synchronously.
func (p *proc) rawDebug(call js.FunctionCall) (js.Value, error) {
	io.WriteString(stderrOf(p.r), call.Argument(0).String()+"\n")
	return js.Value{}, nil
}
