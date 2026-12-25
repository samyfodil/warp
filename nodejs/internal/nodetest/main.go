package nodetest

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/process"
)

// nodeArgs are the arguments a case's child process started on process.execPath (the test binary)
// gets before node's command line, as the warp CLI's node subcommand takes them: Main runs it as node.
var nodeArgs = []string{"node"}

// invocation is the process.argv0, execPath and NodeArgs a case runs with.
func invocation() js.Option {
	return process.WithInvocation(process.Invocation{Argv0: "node", NodeArgs: nodeArgs})
}

// Main is TestMain for a package whose cases start node children (fork, or a spawn of
// process.execPath): the test binary, started with node first, runs node's command line after it as
// the warp CLI's node subcommand runs one, and exits with its exit code; started any other way, it
// runs the tests.
func Main(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == nodeArgs[0] {
		os.Exit(runNode(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// runNode runs node's command line args as node runs a program, on the native tier, with the
// process's own stdio: the options read as node reads them, then the main module the first
// argument after them names, with the rest its arguments, else what node runs with none.
func runNode(args []string) int {
	host := hostos.Real()
	cl := node.ParseCommandLine(args, host)
	if code, done := node.Early(cl, args, os.Args[0], host, os.Stdout, os.Stderr); done {
		return code
	}
	for _, e := range cl.Env {
		if _, ok := os.LookupEnv(e.Key); !ok {
			os.Setenv(e.Key, e.Value)
		}
	}
	argv := []string{os.Args[0]}
	var abs string
	if len(cl.Rest) > 0 {
		var err error
		if abs, err = filepath.Abs(cl.Rest[0]); err != nil {
			os.Stderr.WriteString(err.Error() + "\n")
			return 9
		}
		argv = append(append(argv, abs), cl.Rest[1:]...)
	}
	if nativeErr != nil {
		os.Stderr.WriteString(nativeErr.Error() + "\n")
		return 70
	}
	inv := process.Invocation{Argv0: "node", Argv: argv, NodeArgs: nodeArgs, ExecArgv: cl.Options.ExecArgv}
	opts := append([]js.Option{js.WithHost(host), process.WithInvocation(inv), node.WithOptions(cl.Options)},
		node.EngineOptionsFor(cl.Options)...)
	loop, err := eventloop.NewEventLoop(eventloop.WithEngineOptions(append(opts, js.WithStackLimit(1<<20))...))
	var ee *eventloop.ExitError
	if errors.As(err, &ee) {
		if ee.Signal != 0 {
			hostos.DieBySignal(ee.Signal)
		}
		return ee.Code
	}
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		return 70
	}
	err = loop.Run(func(vm *js.Runtime) {
		if err := node.Enable(vm); err != nil {
			loop.HandleError(err)
			return
		}
		if abs == "" {
			loop.StartExecution()
			return
		}
		loop.RunMain(abs)
	})
	if err != nil && !errors.As(err, &ee) {
		os.Stderr.WriteString(err.Error() + "\n")
		return 70
	}
	if sig := loop.ExitSignal(); sig != 0 {
		hostos.DieBySignal(sig)
	}
	return loop.ExitCode()
}
