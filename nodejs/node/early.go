package node

import (
	"io"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/child_process"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Early is what node does with its command line cl before any JavaScript runs (node.cc's
// InitializeOncePerProcessInternal and Start): it prints the read's messages, then V8's help when
// the read ended node, or node's refusals of it (argv0 naming the program); then it runs --run's
// script (args being the command line after the program name, h the process's host), or prints
// --version, --completion-bash or --v8-options, or fails to turn FIPS mode on. done says node ends
// there, with code; otherwise V8 initializes, printing the warnings of its flags' implications.
func Early(cl *CommandLine, args []string, argv0 string, h *hostos.Host, stdout, stderr io.Writer) (code int, done bool) {
	for _, m := range cl.Messages {
		stderr.Write(builtin.CStdio(m + "\n"))
	}
	if cl.Exit {
		stdout.Write(builtin.CStdio(cl.Stdout))
		return cl.ExitCode, true
	}
	for _, e := range cl.Errors {
		stderr.Write(builtin.CStdio(argv0 + ": " + e + "\n"))
	}
	if cl.ExitCode != 0 {
		return cl.ExitCode, true
	}
	o := cl.Options
	if name, _ := o.Value("--run").(string); name != "" {
		return runTask(h, name, args, stderr), true
	}
	if on, _ := o.Value("--version").(bool); on {
		stdout.Write(builtin.CStdio(eventloop.NodeVersion + "\n"))
		return 0, true
	}
	if on, _ := o.Value("--completion-bash").(bool); on {
		s, err := builtin.BashCompletion()
		if err != nil {
			stderr.Write(builtin.CStdio(argv0 + ": " + err.Error() + "\n"))
			return builtin.ExitGenericUserError, true
		}
		stdout.Write(builtin.CStdio(s + "\n"))
		return 0, true
	}
	if on, _ := o.Value("--v8-options").(bool); on {
		stdout.Write(builtin.CStdio(o.EngineHelp()))
		return 0, true
	}
	enable, _ := o.Value("--enable-fips").(bool)
	force, _ := o.Value("--force-fips").(bool)
	if enable || force {
		// ProcessFipsOptions: node's OpenSSL has no FIPS provider to load, which testFipsEnabled
		// finds under ClearErrorOnReturn, so the queue printed is empty, and the exit code is
		// ERR_GET_REASON of no error.
		stderr.Write(builtin.CStdio(argv0 + ": OpenSSL error when trying to enable FIPS:\n\n"))
		return 0, true
	}
	// V8::Initialize, as the program is about to start.
	for _, m := range o.EngineInitMessages() {
		stderr.Write(builtin.CStdio(m + "\n"))
	}
	return 0, false
}

// runTask is task_runner::RunTask: the script name of the nearest package.json, run by the shell
// on the process's stdio. A spawn that fails leaves node's exit code 0.
func runTask(h *hostos.Host, name string, args []string, stderr io.Writer) int {
	t, msg := builtin.FindTask(h, name, args)
	if t == nil {
		stderr.Write(builtin.CStdio(msg))
		return builtin.ExitGenericUserError
	}
	code, _, err := child_process.RunInherited(h, t.File, t.Argv, t.Env, t.Dir, t.Verbatim)
	if err != nil {
		_, _, m := builtin.UVError(err)
		stderr.Write(builtin.CStdio("Error: " + m + "\n"))
		return 0
	}
	return builtin.RunTaskExit(code)
}
