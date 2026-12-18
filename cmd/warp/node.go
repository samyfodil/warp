package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
	return process.WithInvocation(process.Invocation{Argv0: os.Args[0], Argv: append([]string{os.Args[0], abs}, args...), ExecPath: exe, NodeArgs: []string{"node"}})
}

// nodeEngine is the engine a program running as node gets, from a file or from an archive. Its call
// stack is the event loop's (eventloop.StackBytes): V8 gives node about 1 MiB, and a warp native
// frame is several of a V8 frame, so the depth node reaches takes a larger budget. The language is
// node's V8's (node.EngineOptions).
func nodeEngine(memMiB int, host *hostos.Host) []js.Option {
	opts := []js.Option{js.WithMemoryLimit(memMiB << 20), js.WithHost(host)}
	return append(opts, node.EngineOptions()...)
}

// runNode runs file as node runs a program: as the main module (CommonJS, or an ES module when it is
// .mjs or its package.json says "type": "module"), on an event loop with the globals node has
// (process, Buffer, URL, console, timers, EventTarget / AbortController, crypto), until the loop runs out of work or the
// process ends it. The exit status is node's: process.exitCode, process.exit()'s code, or 1 after an
// uncaught exception (the loop has already reported it to stderr).
func runNode(file string, args []string, memMiB int, opts []js.Option) (int, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return exitUsage, err
	}
	if _, err := os.Stat(abs); err != nil {
		return exitUsage, err
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	opts = append(opts, nodeEngine(memMiB, hostos.Real())...)
	opts = append(opts, nodeInvocation(abs, exe, args))
	loop, err := eventloop.NewEventLoop(eventloop.WithEngineOptions(opts...))
	if err != nil {
		return exitUsage, err
	}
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
		loop.RunMain(abs) // CommonJS, or an ES module (.mjs, or .js under "type": "module")
	})
	var ee *eventloop.ExitError
	if runErr != nil && !errors.As(runErr, &ee) {
		return exitUsage, fmt.Errorf("%s: %w", file, runErr) // an engine fault, not a JS throw
	}
	return loop.ExitCode(), nil
}
