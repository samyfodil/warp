package main

import (
	"errors"
	"os"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/process"
)

// nodeInvocation is how node starts a program: argv [execPath, main module, ...args], argv0 the
// command's own first word. A child process started on execPath, as fork starts one, runs as node
// through the node subcommand.
func nodeInvocation(abs, exe string, args []string) js.Option {
	return process.WithInvocation(process.Invocation{Argv0: os.Args[0], Argv: append([]string{os.Args[0], abs}, args...), ExecPath: exe,
		NodeArgs: []string{"node"}, CommandLine: os.Args})
}

// nodeEngine is the engine a program running as node gets, from a file or from an archive. Its call
// stack is the event loop's (eventloop.StackBytes): V8 gives node about 1 MiB, and a warp native
// frame is several of a V8 frame, so the depth node reaches takes a larger budget. The language is
// node's V8's (node.EngineOptions), as o's V8 flags change it when there is a command line.
func nodeEngine(memMiB int, host *hostos.Host, o *node.Options) []js.Option {
	opts := []js.Option{js.WithMemoryLimit(memMiB << 20), js.WithHost(host)}
	if o == nil {
		return append(opts, node.EngineOptions()...)
	}
	return append(opts, node.EngineOptionsFor(o)...)
}

// runNode runs node's command line args (after the program name) as node runs it: its options read
// as node reads them (NODE_OPTIONS, --env-file, the config file too), then the main module
// (CommonJS, or an ES module when it is .mjs or its package.json says "type": "module"), --eval's
// code or stdin's, on an event loop with the globals node has (process, Buffer, URL, console,
// timers, EventTarget / AbortController, crypto), until the loop runs out of work or the process
// ends it. The exit status is node's: 9 (or 12) for a command line it refuses, process.exitCode,
// process.exit()'s code, or 1 after an uncaught exception (the loop has already reported it).
func runNode(args []string, memMiB int, opts []js.Option) (int, error) {
	resumeGC := pauseGC()
	defer resumeGC()
	host := hostos.Real()
	cl := node.ParseCommandLine(args, host)
	if code, done := node.Early(cl, args, os.Args[0], host, os.Stdout, os.Stderr); done {
		return code, nil
	}
	if cl.Options.EngineFlag("perf-basic-prof") == true {
		perfNamed.Store(true)
	}
	for _, e := range cl.Env {
		if _, ok := os.LookupEnv(e.Key); !ok {
			os.Setenv(e.Key, e.Value)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	opts = append(opts, nodeEngine(memMiB, host, cl.Options)...)
	opts = append(opts, node.WithOptions(cl.Options), process.WithInvocation(process.Invocation{
		Argv0: os.Args[0], Argv: append([]string{os.Args[0]}, cl.Rest...), ExecPath: exe, NodeArgs: []string{"node"},
		ExecArgv: cl.Options.ExecArgv, CommandLine: os.Args}))
	loop, err := eventloop.NewEventLoop(eventloop.WithEngineOptions(opts...), eventloop.WithBootstrapped(resumeGC))
	var ee *eventloop.ExitError
	if errors.As(err, &ee) {
		if ee.Signal != 0 {
			hostos.DieBySignal(ee.Signal)
		}
		return ee.Code, nil
	}
	if err != nil {
		return exitUsage, err
	}
	raiseFileLimit()
	defer forwardNodeSignals(loop)()
	var rt *js.Runtime
	defer func() {
		if rt != nil {
			printCensus(rt.HandoffCensus())
			if s, ok := rt.Tier2Stats(); ok && rt.HandoffCensus() != nil {
				printTier2(s)
			}
		}
	}()
	runErr := loop.Run(func(vm *js.Runtime) {
		rt = vm
		if err := node.Enable(vm); err != nil {
			loop.HandleError(err)
			return
		}
		loop.StartExecution()
	})
	nodeOutOfMemory(rt, runErr)
	if runErr != nil && !errors.As(runErr, &ee) {
		return exitUsage, runErr // an engine fault, not a JS throw
	}
	nodeSignaled(loop)
	return loop.ExitCode(), nil
}

// nodeOutOfMemory ends the process as node's ends when err is the main thread's JS heap reaching its
// limit: OOMErrorHandler, then abort.
func nodeOutOfMemory(rt *js.Runtime, err error) {
	if rt != nil && errors.Is(err, js.ErrOutOfMemory) {
		process.OutOfMemory(rt)
		hostos.DieBySignal(int(syscall.SIGABRT))
	}
}

// nodeSignaled ends the process by the signal node's process ended by, its abort's SIGABRT.
func nodeSignaled(loop *eventloop.EventLoop) {
	if sig := loop.ExitSignal(); sig != 0 {
		hostos.DieBySignal(sig)
	}
}
