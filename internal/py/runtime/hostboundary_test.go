package runtime

import (
	"os"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// bareFS is a host file system with the core calls only: no links, no capabilities.
type bareFS struct{ hostos.Fs }

// bareProc is a host process with its identity only: no capability at all.
type bareProc struct{}

func (bareProc) Getpid() int               { return 4242 }
func (bareProc) Getppid() int              { return 1 }
func (bareProc) Getuid() int               { return 1000 }
func (bareProc) Geteuid() int              { return 1000 }
func (bareProc) Getgid() int               { return 1000 }
func (bareProc) Getegid() int              { return 1000 }
func (bareProc) Getwd() (string, error)    { return os.TempDir(), nil }
func (bareProc) Hostname() (string, error) { return "bare", nil }
func (bareProc) Umask(int) int             { return 0o22 }
func (bareProc) Uname() [5]string          { return [5]string{"Bare", "bare", "1", "1", "none"} }

// bareWinProc is bareProc with the host's string calls, which a Windows program needs to start:
// site.py's ntpath.normcase is LCMapStringEx.
type bareWinProc struct {
	bareProc
	hostos.WinStrings
}

// TestHostBoundary runs every operation that once reached the system around the host (docs/57)
// under a host that grants none of them: each must fail with ENOSYS, as a system without the call.
func TestHostBoundary(t *testing.T) {
	src := `import errno, os, select, sys, time
def t(name, f):
    try:
        f()
        print(name, "reached the system")
    except OSError as e:
        print(name, errno.errorcode.get(e.errno))
t("pipe", os.pipe)
t("select", lambda: select.select([0], [], [], 0))
t("process_time", time.process_time)
if hasattr(time, "CLOCK_BOOTTIME"):
    t("clock_gettime", lambda: time.clock_gettime(time.CLOCK_BOOTTIME))
for name in ["pipe2", "eventfd", "memfd_create", "pidfd_open"]:
    if hasattr(os, name):
        args = {"pipe2": (0,), "eventfd": (0,), "memfd_create": ("x",), "pidfd_open": (os.getpid(),)}[name]
        t(name, lambda: getattr(os, name)(*args))
if hasattr(select, "epoll"):
    t("epoll", select.epoll)
if hasattr(select, "kqueue"):
    t("kqueue", select.kqueue)
if hasattr(select, "poll"):
    def p():
        q = select.poll()
        q.register(0)
        q.poll(0)
    t("poll", p)
`
	art, err := compiler.CompileWith(src, "boundary.py", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	host := &hostos.Host{FS: bareFS{hostos.Real().FS}, Env: hostos.Real().Env, Proc: bareProc{}}
	if ws, ok := hostos.Real().Proc.(hostos.WinStrings); ok {
		host.Proc = bareWinProc{bareProc{}, ws}
	}
	r, err := New(art, Options{Out: &out, Host: host})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("run: %s\n%s", r.FormatException(err), out.String())
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	seen := map[string]bool{}
	for _, line := range got {
		name, verdict, _ := strings.Cut(line, " ")
		seen[name] = true
		if verdict != "ENOSYS" {
			t.Errorf("%s: %s, want ENOSYS", name, verdict)
		}
	}
	for _, name := range []string{"pipe", "select", "process_time"} {
		if !seen[name] {
			t.Errorf("%s did not run:\n%s", name, out.String())
		}
	}
}

// TestNoHostByDefault runs a program on a runtime given no host: it reaches nothing (docs/57).
func TestNoHostByDefault(t *testing.T) {
	src := `import errno, os
def t(name, f):
    try:
        print(name, f())
    except OSError as e:
        print(name, errno.errorcode.get(e.errno))
t("open", lambda: open("/etc/hostname"))
t("listdir", lambda: os.listdir("/"))
t("getcwd", os.getcwd)
t("putenv", lambda: os.putenv("A", "1"))
print("environ", len(os.environ), "pid", os.getpid())
if hasattr(os, "getuid"):
    print("uid", os.getuid(), "uname", tuple(os.uname()))
`
	art, err := compiler.CompileWith(src, "nohost.py", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	// site needs a working directory (venv's abspath of an empty sys.executable): python -S.
	opts := Options{Out: &out}
	opts.Config.Flags.NoSite = 1
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("run: %s\n%s", r.FormatException(err), out.String())
	}
	want := `open ENOSYS
listdir ENOSYS
getcwd ENOSYS
putenv ENOSYS
environ 0 pid -1
`
	// nt has neither getuid nor uname.
	if goruntime.GOOS != "windows" {
		want += "uid -1 uname ('', '', '', '', '')\n"
	}
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}
