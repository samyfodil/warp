// Package node is warp's node layer put together: it links every core module (node's own lib over
// bindings written in Go), and Enable gives a Runtime the globals node has. A program runs on an
// event loop with them, through node's loaders (eventloop.RunMain), as `warp node` runs it.
package node

import (
	"os"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/console"
	"github.com/samyfodil/warp/nodejs/crypto"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/url"
	"github.com/samyfodil/warp/nodejs/wasm"
	"github.com/samyfodil/warp/nodejs/web"
	"github.com/samyfodil/warp/nodejs/worker"

	// Core modules register themselves, and their bindings, in their init.
	_ "github.com/samyfodil/warp/nodejs/assert"
	_ "github.com/samyfodil/warp/nodejs/blob"
	_ "github.com/samyfodil/warp/nodejs/child_process"
	_ "github.com/samyfodil/warp/nodejs/domain"
	_ "github.com/samyfodil/warp/nodejs/encoding"
	_ "github.com/samyfodil/warp/nodejs/events"
	_ "github.com/samyfodil/warp/nodejs/eventtarget"
	_ "github.com/samyfodil/warp/nodejs/fetch"
	_ "github.com/samyfodil/warp/nodejs/fs"
	_ "github.com/samyfodil/warp/nodejs/http"
	_ "github.com/samyfodil/warp/nodejs/messaging"
	_ "github.com/samyfodil/warp/nodejs/modules"
	_ "github.com/samyfodil/warp/nodejs/net"
	_ "github.com/samyfodil/warp/nodejs/os"
	_ "github.com/samyfodil/warp/nodejs/path"
	_ "github.com/samyfodil/warp/nodejs/perf"
	_ "github.com/samyfodil/warp/nodejs/punycode"
	_ "github.com/samyfodil/warp/nodejs/querystring"
	_ "github.com/samyfodil/warp/nodejs/readline"
	_ "github.com/samyfodil/warp/nodejs/sea"
	_ "github.com/samyfodil/warp/nodejs/sourcemap"
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/string_decoder"
	_ "github.com/samyfodil/warp/nodejs/tls"
	_ "github.com/samyfodil/warp/nodejs/util"
	_ "github.com/samyfodil/warp/nodejs/v8"
	_ "github.com/samyfodil/warp/nodejs/vm"
	_ "github.com/samyfodil/warp/nodejs/webstreams"
	_ "github.com/samyfodil/warp/nodejs/zlib"
)

func init() {
	// A worker's Runtime gets node's globals as the main one does.
	worker.SetEnable(Enable)
}

// uncaughtFrames is the frame limit of the stack traces --trace-uncaught has messages keep, V8's
// default for SetCaptureStackTraceForUncaughtExceptions.
const uncaughtFrames = 10

// Enable gives r the globals node has: process, console, WebAssembly, Buffer, URL and URLSearchParams, the web platform's
// (EventTarget, AbortController, TextEncoder, performance, ...) and crypto (the Web Crypto API).
// As node's Environment::InitializeDiagnostics, with --trace-uncaught the messages of r's throws
// keep their stack traces, and with --trace-promises r's promises are traced (TracePromise).
func Enable(r *js.Runtime) error {
	// Environment::InitializeDiagnostics
	if builtin.OptionBool(r, "--trace-uncaught") {
		r.SetCaptureStackTraceForUncaughtExceptions(true, uncaughtFrames)
	}
	if loop := eventloop.Get(r); loop != nil && builtin.OptionBool(r, "--trace-promises") {
		r.SetPromiseHook(loop.TracePromise)
	}
	for _, enable := range []func(*js.Runtime) error{nodeutil.Capture, process.Enable, console.Enable, buffer.Enable, url.Enable, web.Enable, crypto.Enable, wasm.Enable} {
		if err := enable(r); err != nil {
			return err
		}
	}
	r.SetHeapSnapshotFile(func(name string) { heapSnapshotFile(r, name) })
	// V8's extensions come after the globals node's snapshot holds, these.
	if err := r.InstallExtensions(); err != nil {
		return err
	}
	// node has no global require: a CommonJS module gets its own, an ES module none.
	g, err := r.GlobalObject()
	if err != nil {
		return err
	}
	return g.Delete("require")
}

// heapSnapshotFile writes the heap snapshot the gc extension asks for to the file name, against
// the process's working directory, as V8's TakeSnapshotToFile opens it. A failure writes none, as
// the extension treats none as fatal.
func heapSnapshotFile(r *js.Runtime, name string) {
	st := nodehost.Of(r)
	abs, err := st.Abs(name)
	if err != nil {
		return
	}
	f, err := st.Host.FS.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return
	}
	r.WriteHeapSnapshot(f, true)
	f.Close()
}

// EngineFeaturesOff are the language features node v23.11.1's V8 (12.9) does not ship, which a
// Runtime that runs as node is made without, its own pow among them.
const EngineFeaturesOff = builtin.EngineFeaturesOff

// EngineOptions are the options js.New takes for a Runtime that runs as node: the language of
// node's V8 and the source of node's lib scripts, as EngineOptionsFor gives them with no flags.
func EngineOptions() []js.Option { return builtin.EngineOptions(nil) }

// Options are a Runtime's node options, what getOptionValue answers: the defaults, as a command
// line, NODE_OPTIONS or a Worker's execArgv set them.
type Options = builtin.Options

// CommandLine is what node makes of a process's command line before any JavaScript runs.
type CommandLine = builtin.CommandLine

// ParseCommandLine reads a process's command line as node does, args the arguments after the
// program name, with h's environment and files (NODE_OPTIONS, --env-file, the config file).
func ParseCommandLine(args []string, h *hostos.Host) *CommandLine {
	return builtin.ParseCommandLine(args, h)
}

// WithOptions is the engine option that makes o a Runtime's node options.
func WithOptions(o *Options) js.Option { return builtin.WithOptions(o) }

// EngineOptionsFor are EngineOptions as o's V8 flags change them: the features their flags turn
// on, --stack-trace-limit Error.stackTraceLimit, --expose-gc and --expose-gc-as the gc extension
// (builtin.EngineOptions), and, as a Worker's resource limits set them, --max-old-space-size (MiB)
// the arena's size and --stack-size (KiB) the call-stack budget, in the proportion to the event
// loop's (eventloop.StackBytes) that it is of V8's default.
func EngineOptionsFor(o *Options) []js.Option {
	opts := builtin.EngineOptions(o)
	if mib, ok := o.EngineFlag("max-old-space-size").(uint64); ok && mib > 0 {
		opts = append(opts, js.WithMemoryLimit(int(mib)<<20))
	}
	kb, ok := o.EngineFlag("stack-size").(int64)
	if def, _ := builtin.EngineFlagDefault("stack-size").(int64); ok && kb > 0 && def > 0 {
		opts = append(opts, js.WithStackLimit(int(float64(eventloop.StackBytes)*float64(kb)/float64(def))))
	}
	return opts
}
