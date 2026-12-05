package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	pyruntime "github.com/samyfodil/warp/internal/py/runtime"
)

// warpIn runs the CLI with stdin, extra environment and a working directory, and returns its
// stdout, stderr and exit status.
func warpIn(t *testing.T, dir, stdin string, env []string, args ...string) (string, string, int) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(append(os.Environ(), "WARP_TEST_MAIN=1"), env...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Run()
	return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
}

// pyLines is text as a Python program's standard streams write it: with \r\n line ends on Windows,
// as CPython's do there.
func pyLines(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// TestPyFlags runs a program under CPython's options, through `warp py` and through detection,
// against CPython 3.12's output.
func TestPyFlags(t *testing.T) {
	for i, args := range []string{"flags.py a", "-O flags.py", "-OO -B flags.py", "-I -S -X foo -X bar=1 -W ignore flags.py z", "-sq flags.py"} {
		want, err := os.ReadFile(filepath.Join("testdata", "pycli", "flags"+string(rune('1'+i))+".want"))
		if err != nil {
			t.Fatal(err)
		}
		for _, lead := range [][]string{{"py"}, nil} {
			out, stderr, code := warpIn(t, "testdata/pycli", "", nil, append(lead, strings.Fields(args)...)...)
			if out != pyLines(string(want)) || code != 0 {
				t.Errorf("%v %s: status %d, stderr %s\n--- got\n%s--- want\n%s", lead, args, code, stderr, out, want)
			}
		}
	}
}

// TestPyCommandAndModule checks -c, -m and standard input set sys.argv and sys.path[0] as CPython
// does.
func TestPyCommandAndModule(t *testing.T) {
	out, _, _ := warpIn(t, ".", "", nil, "-c", "import sys; print(sys.argv, repr(sys.path[0]))", "a", "b")
	if want := pyLines("['-c', 'a', 'b'] ''\n"); out != want {
		t.Errorf("-c: got %q, want %q", out, want)
	}
	out, stderr, code := warpIn(t, ".", "", []string{"PYTHONPATH=testdata/pycli"}, "py", "-m", "mainmod", "x", "y")
	if want := pyLines("__main__ ['x', 'y'] True\n"); out != want || code != 0 {
		t.Errorf("-m: status %d, stderr %s, got %q, want %q", code, stderr, out, want)
	}
	out, _, _ = warpIn(t, ".", "import sys; print(sys.argv, repr(sys.path[0]))\n", nil, "py", "-", "z")
	if want := pyLines("['-', 'z'] ''\n"); out != want {
		t.Errorf("stdin: got %q, want %q", out, want)
	}
	for opt, msg := range map[string]string{"-Z": "Unknown option: -Z", "-J": "-J is reserved for Jython"} {
		_, stderr, code = warpIn(t, ".", "", nil, "py", opt)
		if code != 2 || !strings.HasPrefix(stderr, pyLines(msg+"\nusage: ")) {
			t.Errorf("%s: status %d, stderr %q", opt, code, stderr)
		}
	}
	if out, stderr, code = warpIn(t, ".", "", nil, "py", "-t", "-c", "print(1)"); out != pyLines("1\n") || code != 0 {
		t.Errorf("-t, which CPython ignores: status %d, %q %s", code, out, stderr)
	}
	out, _, _ = warpIn(t, ".", "", nil, "py", "-V")
	if out != pyLines("Python 3.12.3\n") {
		t.Errorf("-V: %q", out)
	}
	out, _, _ = warpIn(t, ".", "", nil, "py", "-VV")
	if out != pyLines("Python "+pyruntime.Version()+"\n") {
		t.Errorf("-VV: %q", out)
	}
}

// TestPyREPL feeds the interactive interpreter what testdata/pycli/repl.in holds and compares its
// prompts, displayed values and tracebacks with CPython 3.12's under -i -q.
func TestPyREPL(t *testing.T) {
	in, err := os.ReadFile("testdata/pycli/repl.in")
	if err != nil {
		t.Fatal(err)
	}
	wantOut, _ := os.ReadFile("testdata/pycli/repl.stdout")
	wantErr, _ := os.ReadFile("testdata/pycli/repl.stderr")
	out, stderr, code := warpIn(t, ".", string(in), nil, "py", "-i", "-q")
	out = regexp.MustCompile(` at 0x[0-9a-fA-F]+`).ReplaceAllString(out, "")
	if out != pyLines(string(wantOut)) || stderr != pyLines(string(wantErr)) || code != 0 {
		t.Errorf("status %d\n--- stdout\n%s--- want\n%s--- stderr\n%s--- want\n%s", code, out, wantOut, stderr, wantErr)
	}
}

// TestPyHeader: the version and copyright lines a start prints, as CPython's pymain_header: for -i on
// piped standard input too, without the copyright line under -S, never under -q nor for code (-c)
// unless -v.
//
// Ablate: print the header only for a terminal's REPL, as warp did, and -i on a pipe prints none.
func TestPyHeader(t *testing.T) {
	head := "Python " + pyruntime.Version() + " on "
	for _, c := range []struct {
		args              []string
		header, copyright bool
	}{
		{[]string{"-i"}, true, true},
		{[]string{"-i", "-S"}, true, false},
		{[]string{"-i", "-q"}, false, false},
		{[]string{"-c", "pass"}, false, false},
		{[]string{"-v", "-c", "pass"}, true, true},
		{[]string{"-v", "-q", "-c", "pass"}, false, false},
	} {
		_, stderr, code := warpIn(t, ".", "", nil, append([]string{"py"}, c.args...)...)
		if code != 0 || strings.Contains(stderr, head) != c.header || strings.Contains(stderr, `Type "help"`) != c.copyright {
			t.Errorf("%v: status %d, stderr %q", c.args, code, stderr)
		}
	}
}

// TestLangDetection checks which language a command line without a subcommand runs.
func TestLangDetection(t *testing.T) {
	for _, c := range []struct {
		args []string
		want int
	}{
		{[]string{"prog.py"}, langPy},
		{[]string{"app.js"}, langJS},
		{[]string{"-c", "1"}, langPy},
		{[]string{"-I", "x"}, langPy},
		{[]string{"-X", "tier=native", "-c", "1"}, langPy},
		{[]string{"-m", "json.tool"}, langPy},
		{[]string{"-m", "app.mjs"}, langJS},
		{[]string{"-e", "1+1"}, langJS},
		{[]string{"-tier", "native", "prog.py"}, langJS}, // warp js, which runs the .py file as Python
		{[]string{"-tier", "native", "app.js"}, langJS},
		{[]string{"--version"}, langPy},
		{nil, langJS},
	} {
		if got := detectLang(c.args); got != c.want {
			t.Errorf("%v: language %d, want %d", c.args, got, c.want)
		}
	}
	for argv0, want := range map[string]int{"/usr/bin/python3": langPy, "python3.12": langPy, "python": langPy, "node": langNode} {
		if got, _ := chooseLang(argv0, nil); got != want {
			t.Errorf("run as %s: language %d, want %d", argv0, got, want)
		}
	}
	if got, rest := chooseLang("warp", []string{"js", "-e", "1"}); got != langJS || len(rest) != 2 {
		t.Errorf("warp js: %d %v", got, rest)
	}
}

// TestPyModulePaths runs testdata/pycli/pkgpaths/main.py from another directory: the modules beside
// it have absolute __file__ and __path__ under its directory, a namespace subpackage imports, and a
// module that does not compile raises its SyntaxError at the import (pkgpaths/main.want is CPython's
// output).
func TestPyModulePaths(t *testing.T) {
	want, err := os.ReadFile("testdata/pycli/pkgpaths/main.want")
	if err != nil {
		t.Fatal(err)
	}
	// Through its real path: under a symbolic link __file__ and sys.path[0] differ, in CPython too.
	// Abs first: the working directory itself may lie under a link.
	main, err := filepath.Abs("testdata/pycli/pkgpaths/main.py")
	if err != nil {
		t.Fatal(err)
	}
	if main, err = filepath.EvalSymlinks(main); err != nil {
		t.Fatal(err)
	}
	if out, code := warp(t, main); out != pyLines(string(want)) || code != 0 {
		t.Errorf("exit %d, printed %q, want %q", code, out, want)
	}
}

// TestPyNativeModes checks -X native, -X native=eager, -X native=0 and no option through -X jitstats:
// the interpreter links nothing, the hot mode (the default) only what got hot, the eager mode every
// function that ran.
func TestPyNativeModes(t *testing.T) {
	src := "def f(x):\n    return x + 1\n\ndef g():\n    return 2\n\nprint(sum(f(i) for i in range(200)) + g())\n"
	stats := regexp.MustCompile(`warp jit: compiled=(\d+) native=(\d+)`)
	linked := map[string]int{}
	for _, mode := range []string{"native=0", "native", "native=eager", "default"} {
		args := []string{"py", "-X", mode, "-X", "jitstats", "-c", src}
		if mode == "default" {
			args = slices.Delete(args, 1, 3)
		}
		out, stderr, code := warpIn(t, ".", "", nil, args...)
		m := stats.FindStringSubmatch(stderr)
		if out != pyLines("20102\n") || code != 0 || m == nil {
			t.Fatalf("-X %s: status %d, out %q, stderr %s", mode, code, out, stderr)
		}
		linked[mode], _ = strconv.Atoi(m[1])
		if (mode == "native=0") != (m[1] == "0" && m[2] == "0") {
			t.Errorf("-X %s: compiled=%s native=%s", mode, m[1], m[2])
		}
	}
	if linked["default"] != linked["native"] {
		t.Errorf("by default %d functions linked, with -X native %d", linked["default"], linked["native"])
	}
	if linked["native=eager"] <= linked["native"] {
		t.Errorf("eager linked %d functions, hot %d: eager should link more", linked["native=eager"], linked["native"])
	}
}

// TestPyShapesModes runs a program that adds, rebinds and deletes instance attributes with hidden
// classes on (the default) and off (-X shapes=0).
func TestPyShapesModes(t *testing.T) {
	src := "class C:\n    def __init__(self):\n        self.a = 1\n        self.b = 2\n\nc = C()\nc.c = 3\nc.a = 10\ndel c.b\nprint(sorted(c.__dict__.items()))\n"
	const want = "[('a', 10), ('c', 3)]\n"
	for _, args := range [][]string{{"py", "-c", src}, {"py", "-X", "shapes=0", "-c", src}, {"py", "-X", "shapes", "-c", src}} {
		if out, stderr, code := warpIn(t, ".", "", nil, args...); out != pyLines(want) || code != 0 {
			t.Errorf("%v: status %d, out %q, stderr %s", args, code, out, stderr)
		}
	}
}

// TestPyArenaDefault: a Python run's arena defaults to the most a 32-bit reference addresses, as
// CPython sets no limit, so a 300 MiB buffer fits; warp's own -mem, when given, and -X mem still
// bound it, and -X mem past that most is refused.
func TestPyArenaDefault(t *testing.T) {
	const prog = "b = bytearray(300 << 20)\nprint(len(b))\n"
	src := filepath.Join(t.TempDir(), "big.py")
	if err := os.WriteFile(src, []byte(prog), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"py", src}, {src}} {
		if out, stderr, code := warpIn(t, ".", "", nil, args...); out != pyLines("314572800\n") || code != 0 {
			t.Errorf("%v: status %d, stderr %s, out %q", args, code, stderr, out)
		}
	}
	for _, args := range [][]string{{"py", "-X", "mem=64", src}, {"-mem", "64", src}} {
		if _, stderr, code := warpIn(t, ".", "", nil, args...); code != 1 || !strings.Contains(stderr, "MemoryError") {
			t.Errorf("%v: status %d, stderr %s", args, code, stderr)
		}
	}
	if _, stderr, code := warpIn(t, ".", "", nil, "py", "-X", "mem=4096", src); code != 2 || !strings.Contains(stderr, "up to 4095") {
		t.Errorf("-X mem=4096: status %d, stderr %q", code, stderr)
	}
}

// TestPyCompileCache: warp py keeps the standard library's units in -X compile_cache's directory,
// by default in warp/units in the user's cache directory, none under -B;
// --check-hash-based-pycs is _imp.check_hash_based_pycs.
func TestPyCompileCache(t *testing.T) {
	units := func(pattern string) int {
		t.Helper()
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	dir := t.TempDir()
	if out, stderr, code := warpIn(t, ".", "", nil, "py", "-X", "compile_cache="+dir, "-c", "import colorsys; print(1)"); out != pyLines("1\n") || code != 0 {
		t.Fatalf("status %d: %s %s", code, out, stderr)
	}
	if units(filepath.Join(dir, "*", "*.unit")) == 0 {
		t.Error("-X compile_cache: no units in the directory")
	}
	off := t.TempDir()
	warpIn(t, ".", "", nil, "py", "-B", "-X", "compile_cache="+off, "-c", "import colorsys")
	if n := units(filepath.Join(off, "*", "*.unit")); n != 0 {
		t.Errorf("-B: %d units written", n)
	}
	home := t.TempDir()
	warpIn(t, ".", "", []string{"HOME=" + home, "XDG_CACHE_HOME=" + home, "LocalAppData=" + home}, "py", "-c", "import colorsys")
	if units(filepath.Join(home, "warp", "units", "*", "*.unit"))+units(filepath.Join(home, "Library", "Caches", "warp", "units", "*", "*.unit")) == 0 {
		t.Error("no units in the default directory")
	}
	if out, stderr, code := warpIn(t, ".", "", nil, "py", "--check-hash-based-pycs", "never", "-c", "import _imp; print(_imp.check_hash_based_pycs)"); out != pyLines("never\n") || code != 0 {
		t.Errorf("--check-hash-based-pycs never: status %d: %q %s", code, out, stderr)
	}
}

// TestPyPycachePrefix: sys.pycache_prefix from PYTHONPYCACHEPREFIX and -X pycache_prefix, the
// option winning, as test_cmd_line.test_set_pycache_prefix checks.
func TestPyPycachePrefix(t *testing.T) {
	for _, c := range []struct {
		env, x []string
		want   string
	}{
		{nil, nil, "None"},
		{[]string{"PYTHONPYCACHEPREFIX=foo"}, nil, "'foo'"},
		{nil, []string{"-X", "pycache_prefix=bar"}, "'bar'"},
		{[]string{"PYTHONPYCACHEPREFIX=foo"}, []string{"-X", "pycache_prefix=bar"}, "'bar'"},
		{[]string{"PYTHONPYCACHEPREFIX=foo"}, []string{"-X", "pycache_prefix="}, "None"},
		{[]string{"PYTHONPYCACHEPREFIX=foo"}, []string{"-X", "pycache_prefix"}, "None"},
	} {
		args := append(append([]string{"py"}, c.x...), "-c", "import sys; print(repr(sys.pycache_prefix))")
		out, stderr, code := warpIn(t, ".", "", append([]string{"PYTHONPYCACHEPREFIX="}, c.env...), args...)
		if out != pyLines(c.want+"\n") || code != 0 {
			t.Errorf("%v %v: status %d, %q %s, want %s", c.env, c.x, code, out, stderr, c.want)
		}
	}
}

// TestPyProgramCache: warp py file keeps the program, compiled with the modules beside it, in the
// unit store and runs it from there, writing nothing, while the script and every module the compile
// looked for are as they were; a changed module and a changed script are compiled again, a module
// that appears where none was found is run; -B writes nothing.
func TestPyProgramCache(t *testing.T) {
	dir := t.TempDir()
	cache := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main := "import mm\ntry:\n    import nn\n    n = nn.N\nexcept ImportError:\n    n = None\nprint(mm.M, n%s)\n"
	write("main.py", fmt.Sprintf(main, ""))
	write("mm.py", "M = 1\n")
	run := func(cache, want string, extra ...string) {
		t.Helper()
		args := append(append([]string{"py", "-X", "compile_cache=" + cache}, extra...), filepath.Join(dir, "main.py"))
		if out, stderr, code := warpIn(t, ".", "", nil, args...); out != pyLines(want+"\n") || code != 0 {
			t.Fatalf("%v: status %d, %q %s, want %q", extra, code, out, stderr, want)
		}
	}
	files := func(cache string) map[string]time.Time {
		t.Helper()
		m, err := filepath.Glob(filepath.Join(cache, "*", "*.unit"))
		if err != nil {
			t.Fatal(err)
		}
		at := map[string]time.Time{}
		for _, f := range m {
			if fi, err := os.Stat(f); err == nil {
				at[f] = fi.ModTime()
			}
		}
		return at
	}
	run(cache, "1 None")
	first := files(cache)
	if len(first) == 0 {
		t.Fatal("no units written")
	}
	run(cache, "1 None")
	if again := files(cache); !maps.Equal(first, again) {
		t.Errorf("the second run wrote units: %d then %d", len(first), len(again))
	}
	write("mm.py", "M = 2\n")
	run(cache, "2 None")
	write("nn.py", "N = 3\n")
	run(cache, "2 3")
	write("main.py", fmt.Sprintf(main, ", 'x'"))
	run(cache, "2 3 x")
	off := t.TempDir()
	run(off, "2 3 x", "-B")
	if n := len(files(off)); n != 0 {
		t.Errorf("-B: %d units written", n)
	}
}
