package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/js"
)

// TestMain runs main when the test binary is re-executed as the CLI (WARP_TEST_MAIN=1), so a test
// can run `warp` end to end without building it.
func TestMain(m *testing.M) {
	if os.Getenv("WARP_TEST_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

func warp(t *testing.T, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "WARP_TEST_MAIN=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatal(err)
	}
	if stderr.Len() > 0 {
		t.Logf("stderr:\n%s", stderr.String())
	}
	return string(out), cmd.ProcessState.ExitCode()
}

// TestNodeProgram runs testdata/nodeapp/app.js with -node on both tiers and compares its stdout and
// exit status with what node v23.11.1 printed (app.node.txt) and exited with (3).
func TestNodeProgram(t *testing.T) {
	want, err := os.ReadFile("testdata/nodeapp/app.node.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []string{"bytecode", "native", "jit"} {
		t.Run(tier, func(t *testing.T) {
			out, code := warp(t, "-node", "-tier", tier, "testdata/nodeapp/app.js", "one", "two")
			if out != string(want) {
				t.Errorf("stdout:\n--- got\n%s--- want (node)\n%s", out, want)
			}
			if code != 3 {
				t.Errorf("exit status %d, node's 3", code)
			}
		})
	}
}

// TestNodeESM runs testdata/nodeesm/main.js, an ES module entry point ("type": "module"), with -node
// on both tiers, against node v23.11.1's stdout (main.node.txt) and exit status (4).
func TestNodeESM(t *testing.T) {
	want, err := os.ReadFile("testdata/nodeesm/main.node.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []string{"bytecode", "native", "jit"} {
		t.Run(tier, func(t *testing.T) {
			out, code := warp(t, "-node", "-tier", tier, "testdata/nodeesm/main.js", "a", "b")
			if out != string(want) {
				t.Errorf("stdout:\n--- got\n%s--- want (node)\n%s", out, want)
			}
			if code != 4 {
				t.Errorf("exit status %d, node's 4", code)
			}
		})
	}
}

// TestNodeUncaught: an uncaught exception is reported on stderr and exits 1, as node does.
func TestNodeUncaught(t *testing.T) {
	dir := t.TempDir()
	f := dir + "/bad.js"
	if err := os.WriteFile(f, []byte(`console.log("before"); throw new TypeError("boom");`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := warp(t, "-node", f)
	if out != "before\n" || code != 1 {
		t.Errorf("got %q, exit %d; want %q, exit 1", out, code, "before\n")
	}
}

// TestPython runs a Python program on both tiers against CPython's output, compiles it to a .wpy and
// runs that, and pins the language checks: -o refuses an extension of the other language, and an
// artifact whose header disagrees with its extension is refused (docs/56).
func TestPython(t *testing.T) {
	b, err := os.ReadFile("testdata/py/control.want")
	if err != nil {
		t.Fatal(err)
	}
	want := pyLines(string(b))
	for _, tier := range []string{"bytecode", "native", "jit"} {
		if out, code := warp(t, "-tier", tier, "testdata/py/control.py"); out != want || code != 0 {
			t.Errorf("-tier %s: status %d, stdout:\n%s", tier, code, out)
		}
	}
	dir := t.TempDir()
	wpy := filepath.Join(dir, "control.wpy")
	if _, code := warp(t, "-o", wpy, "testdata/py/control.py"); code != 0 {
		t.Fatalf("-o %s: status %d", wpy, code)
	}
	if out, code := warp(t, "-tier", "native", wpy); out != want || code != 0 {
		t.Errorf("the .wpy: status %d, stdout:\n%s", code, out)
	}
	if _, code := warp(t, "-o", filepath.Join(dir, "control.wjs"), "testdata/py/control.py"); code != exitUsage {
		t.Errorf("-o a .wjs from Python: status %d, want %d", code, exitUsage)
	}
	blob, err := os.ReadFile(wpy)
	if err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(dir, "renamed.wjs")
	if err := os.WriteFile(renamed, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, code := warp(t, renamed); code != exitUsage {
		t.Errorf("a Python artifact named .wjs: status %d, want %d", code, exitUsage)
	}

	js, wjs := filepath.Join(dir, "a.js"), filepath.Join(dir, "a.wjs")
	if err := os.WriteFile(js, []byte("var x = 40; x + 2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, code := warp(t, "-o", wjs, js); code != 0 {
		t.Fatalf("-o %s: status %d", wjs, code)
	}
	if out, code := warp(t, "-print", wjs); out != "42\n" || code != 0 {
		t.Errorf("the .wjs: status %d, stdout %q", code, out)
	}

	bad := filepath.Join(dir, "bad.py")
	if err := os.WriteFile(bad, []byte("print(1 // 0)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, code := warp(t, bad); code != exitThrew {
		t.Errorf("an uncaught Python exception: status %d, want %d", code, exitThrew)
	}
}

// TestNodeRecursionDepth: a program running as node recurses as deep as node lets it. node v23.11.1
// on an M4 Mac stops this function a little past 9,000 levels (about 1 MiB of V8 stack); a warp native
// frame is several of a V8 frame, so node's budget alone (1 MiB) stopped it short.
//
// Ablate: give nodeEngine js.WithStackLimit(1 << 20) again and the program dies of a RangeError.
func TestNodeRecursionDepth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "deep.js")
	src := "function d(n){ if (n < 1) return 0; return d(n-1) + 1 }\nlet r; for (let i = 0; i < 5; i++) r = d(9000);\nconsole.log(r);\n"
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, code := warp(t, "node", file); code != 0 || got != "9000\n" {
		t.Fatalf("warp node deep.js: exit %d, printed %q", code, got)
	}
}

// TestJitStatsTier2: -jitstats with a second tier prints what the tier did after the handoff census,
// a hot function compiled and installed, in node mode and on a script (which has no console: -print
// shows its completion value); without a second tier, or without -jitstats, it prints no such line.
// The tier compiles on a goroutine of its own, so the script keeps calling f for a second: on a slow
// machine a shorter run ends before f's code is installed.
//
// Ablate: drop printTier2's call from runNode's deferred census; the node runs print no tier-2 line.
func TestJitStatsTier2(t *testing.T) {
	if !js.NativeSupported() {
		t.Skip("no machine code on this platform")
	}
	file := filepath.Join(t.TempDir(), "hot.js")
	src := "function f(o){ return o.a + o.b }\nlet s = 0; const o = { a: 1, b: 2 };\nfunction run(){ for (let i = 0; i < 300; i++) s += f(o) }\nfor (let j = 0; j < 300; j++) run();\n" +
		"let t = 0; for (const end = Date.now() + 1000; Date.now() < end;) for (let i = 0; i < 1000; i++) t += f(o);\nconsole.log(s);\ns;\n"
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`warp: tier 2: \d+ warm, \d+ hot, (\d+) installed`)
	for _, args := range [][]string{
		{"-node", "-tier", "aot", "-tier2", "b", "-jitstats", file},
		{"-tier", "aot", "-tier2", "b", "-jitstats", "-print", file},
		{"-node", "-tier", "aot", "-jitstats", file},
		{"-node", "-tier", "aot", "-tier2", "b", file},
	} {
		out, stderr, code := warpIn(t, ".", "", nil, args...)
		if code != 0 || strings.TrimSpace(out) != "270000" {
			t.Fatalf("%v: exit %d, printed %q, stderr %s", args, code, out, stderr)
		}
		m := line.FindStringSubmatch(stderr)
		want := slices.Contains(args, "-tier2") && slices.Contains(args, "-jitstats")
		if (m != nil) != want {
			t.Errorf("%v: tier-2 line %q, want one: %v", args, m, want)
		}
		if m != nil {
			if n, _ := strconv.Atoi(m[1]); n == 0 {
				t.Errorf("%v: no function installed: %s", args, m[0])
			}
		}
	}
}
