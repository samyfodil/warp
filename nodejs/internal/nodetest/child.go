package nodetest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/node"
)

// childEnv names the tier, TMP directory and case a CheckChild child runs.
const childEnv = "NODETEST_CHILD"

// CheckChild is CheckProcess for a case that uses the process's own stdio (process.stdin,
// process.stdout, fds 0-2): it runs in a child process, this test binary again running only the
// test named child (which calls RunChild), with stdout and stderr pipes and stdin a pipe carrying
// <case>.stdin (empty when there is none), as gen.js --process ran it under node. There print is
// console.log, as gen.js makes it, so the prints and the stream writes go through process.stdout
// as they did in node's run. It compares stdout, the exit code and stderr (as
// NormalizeStderr leaves it) with the case's Recording of each.
func CheckChild(t *testing.T, file, child string) {
	t.Helper()
	base := strings.TrimSuffix(file, ".js")
	want, err := os.ReadFile(Recording(base, ".txt"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := os.ReadFile(Recording(base, ".err"))
	if err != nil {
		t.Fatal(err)
	}
	first, wantErr, _ := strings.Cut(string(rec), "\n")
	input, err := os.ReadFile(base + ".stdin")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	for i, tier := range Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			tmp, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^"+child+"$", "-test.timeout=600s")
			cmd.Env = append(os.Environ(), childEnv+"="+strconv.Itoa(i)+"|"+tmp+"|"+file)
			var stdout, stderr bytes.Buffer
			cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &stdout, &stderr
			// process.stdin makes the pipe non-blocking, so a sync read of an empty stdin gets
			// EAGAIN, in node too, if it beats the close that exec does after the child starts.
			if len(input) == 0 {
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				w.Close()
				cmd.Stdin = r
			}
			err = cmd.Run()
			var ee *exec.ExitError
			if err != nil && !errors.As(err, &ee) {
				t.Fatal(err)
			}
			if got := "exit " + strconv.Itoa(cmd.ProcessState.ExitCode()); got != first {
				t.Errorf("%s, node's %s", got, first)
			}
			if stdout.String() != string(want) {
				Diff(t, stdout.String(), string(want))
			}
			gotErr := strings.ReplaceAll(stderr.String(), abs, "$DIR")
			gotErr = pidRe.ReplaceAllLiteralString(gotErr, "(node:$PID)")
			if g, w := NormalizeStderr(gotErr), NormalizeStderr(wantErr); g != w {
				t.Errorf("stderr:\n--- got\n%s--- want\n%s", g, w)
			}
		})
	}
}

// RunChild is the child side of CheckChild: in the child it runs the case (print console.log, TMP a
// fresh directory, the loop's stderr the real one) and exits with its exit code
// before the testing package prints anything; anywhere else it skips t.
func RunChild(t *testing.T) {
	spec, ok := os.LookupEnv(childEnv)
	if !ok {
		t.Skip("run by CheckChild")
	}
	parts := strings.SplitN(spec, "|", 3)
	i, _ := strconv.Atoi(parts[0])
	tmp, file := parts[1], parts[2]
	if nativeErr != nil {
		t.Fatal(nativeErr)
	}
	t.Chdir(filepath.Dir(file))
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithEngineOptions(append(append([]js.Option{js.WithHost(hostos.Real()), js.WithStackLimit(1 << 20), invocation()}, node.EngineOptions()...), Tiers[i].Opts...)...))
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(vm *js.Runtime) error {
		if err := node.Enable(vm); err != nil {
			return err
		}
		if err := vm.Set("TMP", tmp); err != nil {
			return err
		}
		_, err := vm.RunString(`globalThis.print = (...a) => console.log(a.map(String).join(' '));`)
		return err
	}
	err = loop.Run(func(vm *js.Runtime) {
		if err := prepare(vm); err != nil {
			loop.HandleError(err)
			return
		}
		wd, err := os.Getwd()
		if err != nil {
			loop.HandleError(err)
			return
		}
		loop.RunMain(filepath.Join(wd, filepath.Base(file)))
	})
	var ee *eventloop.ExitError
	if err != nil && !errors.As(err, &ee) {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(70)
	}
	if sig := loop.ExitSignal(); sig != 0 {
		hostos.DieBySignal(sig)
	}
	os.Exit(loop.ExitCode())
}
