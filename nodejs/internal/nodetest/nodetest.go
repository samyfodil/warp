// Package nodetest runs the node-comparison cases of the core-module tests. A case is a JS file
// that reports through print(...), or through console (recorded by gen.js --process, the one mode
// that captures node's own stdout and stderr); next to it, <case>.node.txt is what node v23.11.1 printed for
// the same file, recorded by `node nodejs/internal/nodetest/gen.js <case>.js` (print is
// console.log of the String()'d arguments, and the case runs from its own directory). Check runs
// the case on an event loop with require, process and print set up, on both tiers, and fails on
// any line that differs from node's. Where node prints what the OS decides (errno numbers, os.type,
// a directory's size), <case>.node.<GOOS>.txt and .err, recorded by the same gen.js on that OS,
// stand in for the linux recording; where it differs by architecture too (the open flags),
// <case>.node.<GOOS>_<GOARCH>.txt stands in for both. The windows recordings are made from a
// directory on drive D:, where GitHub's Windows runners check the repository out: path.win32
// resolves a path on a drive against the working directory only when that is the drive it is on.
//
// A case that ends the process (an uncaught exception, process.exit, an exit code) is recorded by
// `gen.js --process`, which also writes <case>.node.err: node's exit code and stderr. CheckProcess
// compares all three.
package nodetest

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/process"
)

// init wires the native tier's lowerer before any case runs. js.WithNative wires it process-wide
// on first use, and a unit compiled before that is not lowered for a later native Runtime, so a
// native run after a bytecode one would otherwise run the modules both loaded (node's lib, the
// cases' helpers) on the bytecode tier and pass for the wrong reason. Every case runs with strict
// locals, so a scoped host function's local kept past its call fails the case where it is used.
// ZZ_GEN=1 keeps generations in every Runtime's arena; ZZ_GEN=verify adds a minor collection every
// 64 KB allocated, checked within a budget (the runtime package's verifyDue).
func init() {
	switch os.Getenv("ZZ_GEN") {
	case "1":
		jsruntime.SetGenerationalForTest(true, false)
	case "verify":
		jsruntime.SetGenerationalForTest(true, true)
		mem.SetYoungBudgetForTest(64 << 10)
	}
	// ZZ_INC=1 marks full collections in steps (docs/83); ZZ_INC=verify marks in 4 KB steps every
	// 16 KB allocated and checks every final pause.
	switch os.Getenv("ZZ_INC") {
	case "1":
		jsruntime.SetIncrementalForTest(true, false)
	case "verify":
		jsruntime.SetIncrementalForTest(true, true)
		mem.SetMarkPacingForTest(16<<10, 4<<10)
	}
	// ZZ_GC=eager collects in one generation and one pause, the mode the default is not.
	js.ZZEagerCollection = os.Getenv("ZZ_GC") == "eager"
	// gen.js records node on UTC; a runner elsewhere (GitHub's Windows arm64 runners keep Pacific
	// time) would print its own local dates.
	os.Setenv("TZ", "UTC")
	os.Unsetenv("ZZ_GEN") // the scripts' process.env is compared with node's
	os.Unsetenv("ZZ_INC")
	os.Unsetenv("ZZ_GC")
	js.ZZStrictLocals = true
	r, err := js.New(js.WithHost(hostos.Real()))
	if err != nil {
		nativeErr = err
		return
	}
	r.Close()
}

// nativeErr is why init could not make that Runtime; every case fails with it.
var nativeErr error

// Tiers are the engine configurations every case runs under.
var Tiers = []struct {
	Name string
	Opts []js.Option
}{{"bytecode", []js.Option{js.WithInterpreterOnly()}}, {"native", nil}}

// Result is what a case did: what it printed, what the loop wrote to stderr, its exit code, and
// the error the loop's Run returned (an *eventloop.ExitError when the process ended it).
type Result struct {
	Out, Stderr string
	Code        int
	Err         error
}

// Exec runs file (a path relative to the test's package) from its own directory, as node runs a
// program: an exception its main module throws goes to the loop's uncaught-exception handling.
// setup, when not nil, runs first on the loop's Runtime.
func Exec(t *testing.T, file string, setup func(*js.Runtime) error, opts ...js.Option) Result {
	t.Helper()
	if nativeErr != nil {
		t.Fatal(nativeErr)
	}
	t.Chdir(filepath.Dir(file)) // node ran the case from its own directory
	var out, stderr strings.Builder
	// stdout, which console writes through process.stdout as node's does, is the buffer print shares.
	loop, err := eventloop.NewEventLoop(eventloop.EnableConsole(false), eventloop.WithEngineOptions(append(append([]js.Option{js.WithHost(hostos.Real()), js.WithStackLimit(1 << 20), process.WithInvocation(process.Invocation{Argv0: "node"})}, node.EngineOptions()...), opts...)...),
		eventloop.WithStdout(&out), eventloop.WithStderr(&stderr))
	if err != nil {
		t.Fatal(err)
	}
	// what the case left open is released as its process's exit releases it, before the test's
	// temporary directories are removed
	defer loop.Close()
	prepare := func(vm *js.Runtime) error {
		if err := node.Enable(vm); err != nil {
			return err
		}
		str, err := vm.Get("String")
		if err != nil {
			return err
		}
		print, err := vm.NewFunction("print", func(call js.FunctionCall) (js.Value, error) {
			for i, a := range call.Arguments {
				if i > 0 {
					out.WriteByte(' ')
				}
				s, err := vm.Call(str, js.Value{}, a)
				if err != nil {
					return js.Value{}, err
				}
				// as gen.js's writeFileSync of the lines writes them: a lone surrogate as U+FFFD
				b := []byte(s.String())
				wtf8.ReplaceSurrogates(b)
				out.Write(b)
			}
			out.WriteByte('\n')
			return js.Value{}, nil
		})
		if err != nil {
			return err
		}
		if err := vm.Set("print", print); err != nil {
			return err
		}
		if setup != nil {
			return setup(vm)
		}
		return nil
	}
	err = loop.Run(func(vm *js.Runtime) {
		if err := prepare(vm); err != nil {
			loop.HandleError(err)
			return
		}
		// The main script is named by its absolute path, as node names the main module, so the
		// modules it requires are too.
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		// The case is the main module, as `node case.js` runs it.
		loop.RunMain(filepath.Join(wd, filepath.Base(file)))
	})
	return Result{Out: out.String(), Stderr: stderr.String(), Code: loop.ExitCode(), Err: err}
}

// Run is Exec for a case that must run to its end: it fails the test on anything but a clean
// exit, and returns what the case printed.
func Run(t *testing.T, file string, setup func(*js.Runtime) error, opts ...js.Option) string {
	t.Helper()
	res := Exec(t, file, setup, opts...)
	if res.Err != nil || res.Code != 0 {
		t.Fatalf("%s: %v (exit %d)\n%s", file, res.Err, res.Code, res.Stderr)
	}
	return res.Out
}

// Recording is the file node's output for case base was recorded in (ext ".txt" or ".err"): this
// OS and architecture's own recording when there is one, else this OS's, else the linux one.
func Recording(base, ext string) string {
	if p := base + ".node." + runtime.GOOS + "_" + runtime.GOARCH + ext; fileExists(p) {
		return p
	}
	if p := base + ".node." + runtime.GOOS + ext; fileExists(p) {
		return p
	}
	return base + ".node" + ext
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Check runs file on every tier and compares its output with the .node.txt file beside it.
func Check(t *testing.T, file string, setup func(*js.Runtime) error) {
	t.Helper()
	want, err := os.ReadFile(Recording(caseBase(file), ".txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := Run(t, file, setup, tier.Opts...); got != string(want) {
				Diff(t, got, string(want))
			}
		})
	}
}

// CheckProcess runs file on every tier and compares what it printed, its exit code and its stderr
// with the .node.txt and .node.err files beside it. The stderr of both is compared as
// NormalizeStderr leaves it; with exactHeader, the source-line header of a fatal report (what
// precedes its first blank line) must match as well.
func CheckProcess(t *testing.T, file string, exactHeader bool) {
	t.Helper()
	base := caseBase(file)
	wantOut, err := os.ReadFile(Recording(base, ".txt"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := os.ReadFile(Recording(base, ".err"))
	if err != nil {
		t.Fatal(err)
	}
	first, wantErr, _ := strings.Cut(string(rec), "\n")
	wantCode, err := strconv.Atoi(strings.TrimPrefix(first, "exit "))
	if err != nil {
		t.Fatalf("%s.node.err: %q", base, first)
	}
	abs, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real // node names the main module by its real path
	}
	for _, tier := range Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			res := Exec(t, file, nil, tier.Opts...)
			var ee *eventloop.ExitError
			if res.Err != nil && !errors.As(res.Err, &ee) {
				t.Fatalf("Run: %v", res.Err)
			}
			if res.Out != string(wantOut) {
				Diff(t, res.Out, string(wantOut))
			}
			if res.Code != wantCode {
				t.Errorf("exit code %d, node's %d", res.Code, wantCode)
			}
			gotErr := strings.ReplaceAll(res.Stderr, fileURL(abs), "file://$DIR")
			gotErr = strings.ReplaceAll(gotErr, abs, "$DIR")
			gotErr = pidRe.ReplaceAllLiteralString(gotErr, "(node:$PID)")
			if exactHeader {
				if gh, wh := header(gotErr), header(wantErr); gh != wh {
					t.Errorf("header:\n got: %q\nwant: %q", gh, wh)
				}
			}
			if g, w := NormalizeStderr(gotErr), NormalizeStderr(wantErr); g != w {
				t.Errorf("stderr:\n--- got\n%s--- want\n%s", g, w)
			}
		})
	}
}

// fileURL is the file: URL of abs, an absolute path, as node's url.pathToFileURL writes it.
func fileURL(abs string) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a Windows drive
	}
	return "file://" + (&url.URL{Path: p}).EscapedPath()
}

// header is what precedes s's first blank line, the source-line header of a fatal report, with its
// line ends ("\r\n" where node writes the report on Windows) as they are.
func header(s string) string {
	for i := 0; ; {
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			return s
		}
		if next := s[i+j+1:]; strings.HasPrefix(next, "\n") || strings.HasPrefix(next, "\r\n") {
			return s[:i+j]
		}
		i += j + 1
	}
}

// caseBase is a case's path without its extension (.js, or .mjs for an ES module case).
func caseBase(file string) string { return strings.TrimSuffix(file, filepath.Ext(file)) }

var (
	pidRe            = regexp.MustCompile(`\(node:\d+\)`)
	internalHeaderRe = regexp.MustCompile(`^node:.*:\d+$`)
	caretRe          = regexp.MustCompile(`^\s*\^+$`)
)

// NormalizeStderr drops from a fatal report what depends on node's own JS rather than on the Node
// layer: the stack frames ("    at ..." lines, which name node's internal ones), and a source-line
// header above the error that points into node's internal scripts (a rejection whose error has no
// frames to point at points at node's code that reports it), with the blank line around it. A line
// keeps its "\r" (node's report on Windows ends its lines with "\r\n").
func NormalizeStderr(s string) string {
	lines := strings.Split(s, "\n")
	blank := func(l string) bool { return l == "" || l == "\r" }
	var out []string
	for i := 0; i < len(lines); i++ {
		if internalHeaderRe.MatchString(strings.TrimSuffix(lines[i], "\r")) && i+2 < len(lines) && caretRe.MatchString(strings.TrimSuffix(lines[i+2], "\r")) {
			i += 2
			if i+1 < len(lines) && blank(lines[i+1]) {
				i++
			}
			if n := len(out); n > 0 && blank(out[n-1]) {
				out = out[:n-1]
			}
			continue
		}
		if strings.HasPrefix(lines[i], "    at ") {
			continue
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

// Diff reports each line where got and want differ.
func Diff(t *testing.T, got, want string) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	bad := 0
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			if bad++; bad > 40 {
				t.Errorf("... more differences")
				return
			}
			t.Errorf("line %d:\n got: %q\nwant: %q", i+1, gl, wl)
		}
	}
}
