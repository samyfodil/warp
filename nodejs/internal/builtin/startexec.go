package builtin

import (
	"fmt"

	"github.com/samyfodil/warp/js"
)

// StartExecution runs the program as node's StartExecution (src/node.cc) picks its main from the
// options and process.argv: --eval's code without -i, the file process.argv[1] names, or the program
// stdin gives when it is no terminal.
func StartExecution(r *js.Runtime) error {
	var first string
	proc, err := r.Get("process")
	if err != nil {
		return err
	}
	argv, err := proc.Get("argv")
	if err != nil {
		return err
	}
	if v, err := argv.Get("1"); err != nil {
		return err
	} else if v.IsString() {
		first = v.String()
	}
	on := func(name string) bool { return OptionBool(r, name) }
	switch {
	case first == "inspect":
		return notPorted("inspect")
	case on("--help"):
		return notPorted("print_help")
	case on("--prof-process"):
		return notPorted("prof_process")
	case on("[has_eval_string]") && !on("--interactive"):
		return EvalString(r)
	case on("--check"):
		return notPorted("check_syntax")
	case on("--test"):
		return notPorted("test_runner")
	case on("--watch"):
		return notPorted("watch_mode")
	case first != "" && first != "-":
		return RunMainModule(r)
	case on("--interactive") || IsTerminal(r, 0):
		return notPorted("repl")
	}
	return EvalStdin(r)
}

// notPorted is the error of a main of node's that warp has yet to port.
func notPorted(main string) error {
	return fmt.Errorf("node's internal/main/%s is not ported to warp yet", main)
}
