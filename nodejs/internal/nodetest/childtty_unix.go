//go:build unix

package nodetest

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// CheckChildTTY is CheckChild on a terminal, as gen_tty.py ran the case under node: the child's
// stdin, stdout and stderr are one pseudo-terminal of 80 columns and 24 rows, its controlling
// terminal, carrying <case>.stdin typed before the child starts, with TERM=xterm-256color. What the
// terminal showed (the typed input's echo first, then everything the child wrote, newlines as
// "\r\n") after a line with the exit code is compared with the case's Recording(".tty.txt").
func CheckChildTTY(t *testing.T, file, child string) {
	t.Helper()
	base := strings.TrimSuffix(file, ".js")
	want, err := os.ReadFile(Recording(base, ".tty.txt"))
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(base + ".stdin")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	pty, ok := hostos.Real().Proc.(hostos.Pty)
	if !ok {
		t.Skip("the host makes no pseudo-terminals")
	}
	for i, tier := range Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			tmp := t.TempDir()
			m, s, err := pty.OpenPty()
			if err != nil {
				t.Fatal(err)
			}
			master, slave := os.NewFile(uintptr(m), "ptmx"), os.NewFile(uintptr(s), "pts")
			defer master.Close()
			if err := unix.IoctlSetWinsize(s, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
				t.Fatal(err)
			}
			if _, err := master.Write(input); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^"+child+"$", "-test.timeout=600s")
			cmd.Env = append(os.Environ(), "TERM=xterm-256color", childEnv+"="+strconv.Itoa(i)+"|"+tmp+"|"+file)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			err = cmd.Start()
			slave.Close()
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			copied := make(chan struct{})
			go func() {
				io.Copy(&out, master) // ends with EIO once the terminal has no process left
				close(copied)
			}()
			err = cmd.Wait()
			var ee *exec.ExitError
			if err != nil && !errors.As(err, &ee) {
				t.Fatal(err)
			}
			<-copied
			got := "exit " + strconv.Itoa(cmd.ProcessState.ExitCode()) + "\n" + out.String()
			if got != string(want) {
				Diff(t, got, string(want))
			}
		})
	}
}
