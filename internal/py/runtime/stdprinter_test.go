package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestStartUpVerbose: under -v the import system traces its start-up to sys.stderr while that is
// still the stderrprinter _PySys_Create sets, which writes descriptor 2 as UTF-8 with
// backslashreplace and answers as CPython 3.12's does; the program then sees the real streams.
//
// Ablate: drop preliminaryStderr from startUp, and the start-up fails in importlib's _install.
func TestStartUpVerbose(t *testing.T) {
	art, err := compiler.CompileWith("", "verbose.py", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out, errs progOut
	opts := Options{Out: &out, Err: &errs}
	opts.Config.Flags.NoSite = 1
	opts.Config.Flags.Verbose = 1
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatalf("start: %s\n%s", r.FormatException(err), errs.String())
	}
	defer r.Close(nil)
	if want := "import _frozen_importlib # frozen\nimport _imp # builtin\nimport '_thread' #"; !strings.HasPrefix(errs.String(), want) {
		t.Errorf("the import trace on stderr: %q, want it to start %q", errs.String(), want)
	}
	if err := r.Exec("streams", "import sys\nprint(type(sys.stderr).__name__, sys.stderr is sys.__stderr__)\n"); err != nil {
		t.Fatalf("%s", r.FormatException(err))
	}

	p, err := r.newStdPrinter(2)
	if err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetAttr(main, "p", p); err != nil {
		t.Fatal(err)
	}
	errs.Reset()
	if err := r.Exec("printer", `
print(type(p).__name__, type(p).__module__, repr(p).startswith("<stdprinter(fd=2) object at 0x"))
print(p.write("hé \udcff\n"), p.fileno(), p.flush(), p.close(), p.isatty(), p.closed, p.encoding, p.mode)
for args in [(), (1,), ("a", "b")]:
    try:
        p.write(*args)
    except TypeError as e:
        print(e)
try:
    type(p)()
except TypeError as e:
    print(e)
print(sorted(set(dir(p)) - set(dir(object))))
import sys
sys.stdout.flush()
`); err != nil {
		t.Fatalf("%s", r.FormatException(err))
	}
	want := `TextIOWrapper True
stderrprinter builtins True
11 2 None None False False None w
function takes exactly 1 argument (0 given)
argument 1 must be str, not int
function takes exactly 1 argument (2 given)
cannot create 'stderrprinter' instances
['close', 'closed', 'encoding', 'fileno', 'flush', 'isatty', 'mode', 'write']
`
	if out.String() != want {
		t.Errorf("got\n%swant\n%s", out.String(), want)
	}
	if got := errs.String(); got != `hé \udcff`+"\n" {
		t.Errorf("written %q", got)
	}
}
