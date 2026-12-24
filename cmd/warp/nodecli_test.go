package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var pidOf = regexp.MustCompile(`\(node:\d+\)`)

// shippedProbe prints which of the features node's V8 ships a process has.
const shippedProbe = `const ip = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
console.log([typeof Iterator, Object.hasOwn(ip, "map"), Object.hasOwn(ip, "constructor"), Object.hasOwn(ip, Symbol.toStringTag),
	typeof new Set().union, typeof Promise.try, typeof Intl.DurationFormat].join());
for (const s of ["(?i:a)", "(?<n>a)|(?<n>b)"]) try { new RegExp(s); console.log("ok", s) } catch (e) { console.log(String(e)) }
try { new Function('import("x", {})'); console.log("import ok") } catch (e) { console.log(String(e)) }`

// phaseProbe prints whether a process parses import.source() and import.defer().
const phaseProbe = `for (const s of ['import.source("x")', 'import.defer("x")']) try { new Function(s); console.log("ok") } catch (e) { console.log(String(e)) }`

// inDir is a path in a test's directory as a case writes it: $D, then the path with slashes.
var inDir = regexp.MustCompile(`\$D[/A-Za-z0-9._-]*`)

// TestNodeCommandLine runs `warp node` with node's command line: --eval and --print, stdin, NODE_OPTIONS,
// --env-file, --version, --unhandled-rejections' modes, V8's flags, --check, and the errors node
// exits 9 for, against what node v23.11.1 printed for each. node prints its errors after its own
// argv[0], here the test binary's path ($0), its warnings with its pid ($PID) and argv0's base name
// ($B), and the test's files in its directory ($D).
func TestNodeCommandLine(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{".env": "FOO=bar\n", "good.js": "let x = 1;\n", "bad.js": "let a = 1;\nlet x = ;\n",
		"bad.mjs": "import fs from \"fs\";\nexport let = 1;\n", "tla.mjs": "await 1;\nconsole.log(\"ran\");\n",
		"pkg/package.json": `{"type":"module"}`, "pkg/m.js": "export const a = 1;\nawait 0;\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"NODE_OPTIONS", "FOO"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	for _, c := range []struct {
		args         []string
		env          []string
		stdin        string
		stdout, errs string
		code         int
		c            bool
	}{
		{args: []string{"-e", "console.log(process.execArgv, process.argv.length)", "a", "b"},
			stdout: "[ '-e', 'console.log(process.execArgv, process.argv.length)' ] 3\n"},
		{args: []string{"-p", "1+1"}, stdout: "2\n"},
		{args: []string{"-pe", "[process.argv.length, typeof require]", "x"}, stdout: "[ 2, 'function' ]\n"},
		{args: []string{"--unknown-flag", "x.js"}, errs: "$0: bad option: --unknown-flag\n", code: 9, c: true},
		{args: []string{"-p", "process.noDeprecation"}, env: []string{"NODE_OPTIONS=--no-deprecation"}, stdout: "true\n"},
		{args: []string{"-", "q"}, stdin: "console.log(6*7, process.argv.length)\n", stdout: "42 3\n"},
		{args: nil, stdin: "console.log(7*7)\n", stdout: "49\n"},
		{args: []string{"--version"}, stdout: "v23.11.1\n", c: true},
		{args: []string{"--env-file=missing.env", "-e", "1"}, errs: "$0: missing.env: not found\n", code: 9, c: true},
		{args: []string{"--env-file=.env", "-p", "process.env.FOO"}, stdout: "bar\n"},
		{args: []string{"--input-type=module", "-e", "console.log(typeof require, import.meta.url.slice(0,5))"},
			stdout: "undefined file:\n"},
		{args: []string{"--unhandled-rejections=none", "-e", `Promise.reject(1); setTimeout(() => console.log("alive"))`},
			stdout: "alive\n"},
		{args: []string{"--unhandled-rejections=warn-with-error-code", "-e", `Promise.reject(1); setTimeout(() => console.log("alive"))`},
			stdout: "alive\n", code: 1, errs: "(node:$PID) UnhandledPromiseRejectionWarning: 1\n" +
				"(Use `$B --trace-warnings ...` to show where the warning was created)\n" +
				"(node:$PID) UnhandledPromiseRejectionWarning: Unhandled promise rejection. This error originated either by " +
				"throwing inside of an async function without a catch block, or by rejecting a promise which was not handled " +
				"with .catch(). To terminate the node process on unhandled promise rejection, use the CLI flag " +
				"`--unhandled-rejections=strict` (see https://nodejs.org/api/cli.html#cli_unhandled_rejections_mode). " +
				"(rejection id: 1)\n"},
		{args: []string{"--unhandled-rejections=bogus", "-e", "1"}, errs: "$0: invalid value for --unhandled-rejections\n", code: 9, c: true},
		// V8's flags: Error.stackTraceLimit in every realm and worker, and the features node's V8 has
		// behind a flag, staged ones under --harmony and --js-staging.
		{args: []string{"--stack-trace-limit=3", "-p", "Error.stackTraceLimit"}, stdout: "3\n"},
		{args: []string{"--stack-trace-limit=2", "-p", `require("vm").runInNewContext("Error.stackTraceLimit")`}, stdout: "2\n"},
		{args: []string{"-p", "[typeof ShadowRealm, typeof Float16Array, typeof Atomics.pause, typeof Temporal]"},
			stdout: "[ 'undefined', 'undefined', 'undefined', 'undefined' ]\n"},
		{args: []string{"--harmony-shadow-realm", "--js-float16array", "-p", "[typeof ShadowRealm, typeof Float16Array]"},
			stdout: "[ 'function', 'function' ]\n"},
		{args: []string{"--experimental-shadow-realm", "-p", "typeof ShadowRealm"}, stdout: "function\n"},
		{args: []string{"--harmony", "-p", `[typeof Atomics.pause, typeof ShadowRealm, typeof new Intl.Locale("en").getCalendars]`},
			stdout: "[ 'function', 'undefined', 'function' ]\n"},
		{args: []string{"--js-staging", "-p", "typeof Atomics.pause"}, stdout: "function\n"},
		{args: []string{"--stack-trace-limit=4", "-e", `new (require("worker_threads").Worker)("console.log(Error.stackTraceLimit, typeof ShadowRealm)", {eval: true})`,
			"--harmony-shadow-realm"}, stdout: "4 function\n"},
		// V8's gc extension, in every context and worker, under its own name with --expose-gc-as.
		{args: []string{"--expose-gc", "-p", `[typeof gc, require("vm").runInNewContext("typeof gc"), gc()].join()`}, stdout: "function,function,\n"},
		{args: []string{"--expose-gc", "-e", `new (require("worker_threads").Worker)("console.log(typeof gc)", {eval: true})`}, stdout: "function\n"},
		{args: []string{"--expose-gc", "-p", "Object.keys(globalThis).slice(0, 16).join()"},
			stdout: "global,clearImmediate,setImmediate,clearInterval,clearTimeout,setInterval,setTimeout,queueMicrotask," +
				"structuredClone,atob,btoa,performance,fetch,crypto,gc,navigator\n"},
		{args: []string{"--expose-gc-as=collect", "-p", "[typeof gc, typeof collect, collect.name].join()"}, stdout: "undefined,function,collect\n"},
		// V8 enforces implications at its start, over a flag given too.
		{args: []string{"--expose-gc-as=collect", "--no-expose-gc", "-p", "typeof collect"}, stdout: "function\n"},
		{args: []string{"--harmony", "--no-js-atomics-pause", "-p", "typeof Atomics.pause"}, stdout: "function\n"},
		// The features node's V8 ships, which their flags, --no-harmony-shipping and --no-js-shipping
		// turn off: their builtins, and their syntax in code and in the RegExp constructor.
		{args: []string{"--no-js-shipping", "-e", shippedProbe},
			stdout: "undefined,false,false,false,undefined,undefined,undefined\n" +
				"SyntaxError: Invalid regular expression: /(?i:a)/: Invalid group\n" +
				"SyntaxError: Invalid regular expression: /(?<n>a)|(?<n>b)/: Duplicate capture group name\n" +
				"SyntaxError: Unexpected token ','\n"},
		{args: []string{"--no-harmony-iterator-helpers", "--no-js-regexp-modifiers", "--no-harmony-import-attributes", "-e", shippedProbe},
			stdout: "undefined,false,false,false,function,function,function\n" +
				"SyntaxError: Invalid regular expression: /(?i:a)/: Invalid group\nok (?<n>a)|(?<n>b)\nSyntaxError: Unexpected token ','\n"},
		{args: []string{"-e", shippedProbe},
			stdout: "function,true,true,true,function,function,function\nok (?i:a)\nok (?<n>a)|(?<n>b)\nimport ok\n"},
		// Source phase imports are behind their flag; import defer is in no V8 node 23 has.
		{args: []string{"-e", phaseProbe}, stdout: "SyntaxError: Unexpected identifier 'source'\nSyntaxError: Unexpected identifier 'defer'\n"},
		{args: []string{"--js-source-phase-imports", "-e", phaseProbe}, stdout: "ok\nSyntaxError: Unexpected identifier 'defer'\n"},
		// --check compiles the program in its format and runs none of it; its SyntaxError rejects
		// checkSyntax's promise, reported as an uncaught exception, which node prints through the C library.
		{args: []string{"--check", "good.js", "a", "b"}},
		{args: []string{"--check", "tla.mjs"}},
		{args: []string{"-c", "pkg/m.js"}},
		{args: []string{"--check", "--input-type=module"}, stdin: `import x from "y"; await 1`},
		{args: []string{"--check", "bad.js"}, code: 1, c: true, errs: "$D/bad.js:2\nlet x = ;\n        ^\n\nSyntaxError: Unexpected token ';'\n" +
			"    at wrapSafe (node:internal/modules/cjs/loader:1666:18)\n    at checkSyntax (node:internal/main/check_syntax:76:3)\n\nNode.js v23.11.1\n"},
		{args: []string{"-c", "bad.mjs"}, code: 1, c: true, errs: "$D/bad.mjs:2\nexport let = 1;\n           ^\n\nSyntaxError: Unexpected token '='\n" +
			"    at checkSyntax (node:internal/main/check_syntax:72:5)\n\nNode.js v23.11.1\n"},
		{args: []string{"--check", "missing.js"}, code: 1, c: true, errs: "node:internal/modules/cjs/loader:1408\n  throw err;\n  ^\n\n" +
			"Error: Cannot find module '$D/missing.js'\n    at node:internal/modules/cjs/loader:1405:15\n" +
			"    at node:internal/main/check_syntax:33:20 {\n  code: 'MODULE_NOT_FOUND',\n  requireStack: []\n}\n\nNode.js v23.11.1\n"},
		{args: []string{"--check"}, stdin: "let x = ;", code: 1, c: true, errs: "[stdin]:1\nlet x = ;\n        ^\n\nSyntaxError: Unexpected token ';'\n" +
			"    at wrapSafe (node:internal/modules/cjs/loader:1666:18)\n    at checkSyntax (node:internal/main/check_syntax:76:3)\n" +
			"    at node:internal/main/check_syntax:45:5\n    at Socket.<anonymous> (node:internal/process/execution:200:5)\n" +
			"    at Socket.emit (node:events:519:35)\n    at endReadableNT (node:internal/streams/readable:1696:12)\n" +
			"    at process.processTicksAndRejections (node:internal/process/task_queues:90:21)\n\nNode.js v23.11.1\n"},
		{args: []string{"--check", "-e", "1"}, code: 9, c: true, errs: "$0: either --check or --eval can be used, not both\n"},
		// internalBinding('config'): what the build has, read-only, in node's order.
		{args: []string{"--expose-internals", "-p", `Object.entries(Object.getOwnPropertyDescriptors(require("internal/test/binding").internalBinding("config")))` +
			`.map(([k, d]) => [k, typeof d.value, d.writable, d.enumerable, d.configurable].join()).join(" ")`},
			stdout: "isDebugBuild,boolean,false,true,true hasOpenSSL,boolean,false,true,true fipsMode,boolean,false,true,true " +
				"hasIntl,boolean,false,true,true hasTracing,boolean,false,true,true hasNodeOptions,boolean,false,true,true " +
				"hasInspector,boolean,false,true,true noBrowserGlobals,boolean,false,true,true bits,number,false,true,true " +
				"getDefaultLocale,function,true,true,true\n",
			errs: "(node:$PID) internal/test/binding: These APIs are for internal testing only. Do not use them.\n" +
				"(Use `$B --trace-warnings ...` to show where the warning was created)\n"},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			stdout, stderr, code := warpIn(t, dir, c.stdin, c.env, append([]string{"node"}, c.args...)...)
			want := strings.NewReplacer("$0", self, "$B", strings.TrimSuffix(filepath.Base(self), ".exe"), "$D/", dir+string(filepath.Separator)).Replace(c.errs)
			wantOut := c.stdout
			if c.c {
				want, wantOut = cStdio(want), cStdio(wantOut)
			}
			stderr = pidOf.ReplaceAllString(stderr, "(node:$$PID)")
			if stdout != wantOut || stderr != want || code != c.code {
				t.Errorf("stdout %q, stderr %q, exit %d; node's %q, %q, %d", stdout, stderr, code, wantOut, want, c.code)
			}
		})
	}
}

// cStdio is text as node prints it before JavaScript runs, through the C library: with \r\n line
// ends on Windows.
func cStdio(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// TestNodeRun runs node's task runner (--run) against what node v23.11.1 did: the nearest
// package.json's script, with node_modules/.bin directories on PATH, run by /bin/sh (cmd.exe on
// Windows) in the package's directory with the arguments after -- escaped, and node's messages for a
// package.json it cannot use. node prints its paths with the test's directory ($D), and on Windows
// its messages, as cmd.exe's echo its lines, with \r\n.
func TestNodeRun(t *testing.T) {
	windows := runtime.GOOS == "windows"
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"p/sub/node_modules/.bin", "p/node_modules/.bin", "arr", "lazy", "open", "utf", "blank", "noscripts", "empty/inner", "esc", "e"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pkg := `{"scripts": {"hi": "echo hi $NODE_RUN_SCRIPT_NAME", "args": "printf [%s]", "fail": "exit 3",` +
		` "env": "echo $NODE_RUN_PACKAGE_JSON_PATH", "num": 5, "tool": "mytool", "path": "echo $PATH",` +
		` "pwd": "pwd", "hi": "echo second", "kill": "kill -TERM $$", "empty": ""}}`
	listing := "  hi: echo hi $NODE_RUN_SCRIPT_NAME\n  args: printf [%s]\n  fail: exit 3\n  env: echo $NODE_RUN_PACKAGE_JSON_PATH\n" +
		"  tool: mytool\n  path: echo $PATH\n  pwd: pwd\n  hi: echo second\n  kill: kill -TERM $$\n  empty: \n"
	tool, toolSrc := "mytool", "#!/bin/sh\necho tool ran\n"
	if windows {
		pkg = `{"scripts": {"hi": "echo hi %NODE_RUN_SCRIPT_NAME%", "args": "echo", "fail": "exit 3",` +
			` "env": "echo %NODE_RUN_PACKAGE_JSON_PATH%", "num": 5, "tool": "mytool", "path": "echo %PATH%",` +
			` "pwd": "cd", "hi": "echo second", "empty": ""}}`
		listing = "  hi: echo hi %NODE_RUN_SCRIPT_NAME%\n  args: echo\n  fail: exit 3\n  env: echo %NODE_RUN_PACKAGE_JSON_PATH%\n" +
			"  tool: mytool\n  path: echo %PATH%\n  pwd: cd\n  hi: echo second\n  empty: \n"
		tool, toolSrc = "mytool.cmd", "@echo tool ran\r\n"
	}
	for name, src := range map[string]string{
		"p/package.json":              pkg,
		"p/node_modules/.bin/" + tool: toolSrc,
		"arr/package.json":            "[1,2]\n",
		"lazy/package.json":           `{"scripts": {"a": "echo lazy"}` + "\n",
		"open/package.json":           `{"scripts": {"a": "b}}` + "\n",
		"utf/package.json":            "{\"scripts\": {\"a\": \"echo \xff\"}}\n",
		"blank/package.json":          "  \n\t",
		"noscripts/package.json":      `{"name": "x"}`,
		"empty/inner/package.json":    "",
		"esc/package.json":            `{"scripts": {"a\u0062": "echo esc", "c": "echo c"}}`,
		"e/package.json":              "null\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"args", "extra", "--", "a b", "", "plain", "$x", `q"q`, "[x]", "a~", "x'", "''", "'a'", `\`, `a\b`}
	for _, c := range []struct {
		os           string // "posix" or "windows" for a case of those systems only
		dir          string
		args         []string
		env          []string
		stdout, errs string
		code         int
	}{
		{dir: "p", args: []string{"hi"}, stdout: "hi hi\n"},
		{dir: "p", args: []string{"hi", "--version"}, stdout: "hi hi\n"},
		{os: "posix", dir: "p", args: args, stdout: `[a b][][plain][$x][q"q][[x]][a~][x\ '' 'a' '][a\b]`},
		{os: "windows", dir: "p", args: args, stdout: `"a b" "" plain "$x" "q""q" "[x]" "a~" "x'" "''" "'a'" "\" "a\b"` + "\n"},
		{dir: "p", args: []string{"fail"}, code: 1},
		{dir: "p", args: []string{"env"}, stdout: "$D/p/package.json\n"},
		{dir: "p", args: []string{"num"}, code: 1, errs: "Script \"num\" is unexpectedly not a string for $D/p/package.json\n\n"},
		{dir: "p", args: []string{"missing"}, code: 1, errs: "Missing script: \"missing\" for $D/p/package.json\n\nAvailable scripts are:\n" + listing},
		{dir: "p", args: []string{"tool"}, stdout: "tool ran\n"},
		{os: "posix", dir: "p", args: []string{"kill"}},
		{dir: "p", args: []string{"empty"}},
		{os: "posix", dir: "p/sub", args: []string{"path"}, env: []string{"PATH=/usr/bin:/bin"},
			stdout: "$D/p/sub/node_modules/.bin:$D/p/node_modules/.bin:/usr/bin:/bin\n"},
		{os: "windows", dir: "p/sub", args: []string{"path"}, env: []string{`PATH=C:\Windows\System32`},
			stdout: `$D/p/sub/node_modules/.bin;$D/p/node_modules/.bin;C:\Windows\System32` + "\n"},
		{dir: "p/sub", args: []string{"pwd"}, stdout: "$D/p\n"},
		{dir: "arr", args: []string{"a"}, code: 1, errs: "Root value unexpected not an object for $D/arr/package.json\n\n"},
		{dir: "e", args: []string{"a"}, code: 1, errs: "Root value unexpected not an object for $D/e/package.json\n\n"},
		{dir: "lazy", args: []string{"a"}, stdout: "lazy\n"},
		{dir: "open", args: []string{"a"}, code: 1, errs: "Can't parse $D/open/package.json\n"},
		{dir: "utf", args: []string{"a"}, code: 1, errs: "Can't parse $D/utf/package.json\n"},
		{dir: "blank", args: []string{"a"}, code: 1, errs: "Can't parse $D/blank/package.json\n"},
		{dir: "noscripts", args: []string{"a"}, code: 1, errs: "Can't find \"scripts\" field in $D/noscripts/package.json\n"},
		{dir: "empty/inner", args: []string{"a"}, code: 1, errs: "Can't find package.json for directory $D/empty/inner\n"},
		{dir: "esc", args: []string{"ab"}, code: 1, errs: "Missing script: \"ab\" for $D/esc/package.json\n\n" +
			"Available scripts are:\n  ab: echo esc\n  c: echo c\n"},
		{dir: "esc", args: []string{`a\u0062`}, stdout: "esc\n"},
	} {
		if c.os == "posix" && windows || c.os == "windows" && !windows {
			continue
		}
		t.Run(c.dir+" "+strings.Join(c.args, " "), func(t *testing.T) {
			stdout, stderr, code := warpIn(t, filepath.Join(dir, c.dir), "", append([]string{"NODE_OPTIONS="}, c.env...),
				append([]string{"node", "--run"}, c.args...)...)
			r := func(s string) string {
				return cStdio(inDir.ReplaceAllStringFunc(s, func(p string) string { return filepath.FromSlash(dir + p[2:]) }))
			}
			if want, wantErr := r(c.stdout), r(c.errs); stdout != want || stderr != wantErr || code != c.code {
				t.Errorf("stdout %q, stderr %q, exit %d; node's %q, %q, %d", stdout, stderr, code, want, wantErr, c.code)
			}
		})
	}
}

// nodeRecording is testdata's recording of what node v23.11.1 printed of name on this system
// (name's <system> replaced by GOOS or GOOS-GOARCH), gzipped or not; the test is skipped where there
// is none.
func nodeRecording(t *testing.T, name string) string {
	t.Helper()
	for _, sys := range []string{runtime.GOOS + "-" + runtime.GOARCH, runtime.GOOS} {
		p := filepath.Join("testdata", strings.Replace(name, "<system>", sys, 1))
		b, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			if b, err = os.ReadFile(p + ".gz"); err == nil {
				var zr *gzip.Reader
				if zr, err = gzip.NewReader(bytes.NewReader(b)); err == nil {
					b, err = io.ReadAll(zr)
				}
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Skipf("no recording of %s on %s/%s", name, runtime.GOOS, runtime.GOARCH)
	return ""
}

// sameLines fails t at the first line got and want differ in; the line at index cpu (none when it
// is negative) is V8's CPU features instead, the processor's, and must match features.
func sameLines(t *testing.T, got, want string, cpu int, features *regexp.Regexp) {
	t.Helper()
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(g), len(w)) {
		if i == cpu && i < len(g) && features.MatchString(g[i]) {
			continue
		}
		if i >= len(g) || i >= len(w) || g[i] != w[i] {
			t.Fatalf("line %d differs (%d lines, node's %d):\n%q\n%q", i+1, len(g), len(w), g[min(i, len(g)-1)], w[min(i, len(w)-1)])
		}
	}
}

// TestNodeV8Help runs V8's help, which node prints for --v8-options and V8 for -help (on its start's
// flags, before their implications) and for v8.setFlagsFromString("--help") (on the flags now, the
// CPU features those it started with), against node's on this system. The flags are of each type,
// a string to quote, a float to print as C++ does and a uint64 past 2^53 among them. On x64 V8's help
// starts with the CPU features it found, the processor's: --no-enable-sse3 turns off all those that
// need SSE3, and --mcpu=atom at the start makes ATOM.
func TestNodeV8Help(t *testing.T) {
	startFlags := []string{"--stack-trace-limit=3", "--no-enable-sse3", "--mcpu=atom", "--max-lazy", "--hash-seed=9007199254740993",
		"--min-maglev-inlining-frequency=1e7", `--maglev-filter=a"b\c`, "--efficiency-mode", "--no-log-colour"}
	cpu := -1
	if runtime.GOARCH == "amd64" {
		cpu = 0
	}
	features := `^SSE3=0 SSSE3=0 SSE4_1=0 SSE4_2=0 SAHF=[01] AVX=0 AVX2=0 AVX_VNNI=0 FMA3=0 F16C=0 BMI1=[01] BMI2=[01] LZCNT=[01] POPCNT=[01] ATOM=`
	want := nodeRecording(t, "node-v8-options.<system>.txt")
	for _, ask := range []string{"--v8-options", "-help"} {
		stdout, stderr, code := warpIn(t, t.TempDir(), "", []string{"NODE_OPTIONS="}, append(append([]string{"node"}, startFlags...), ask)...)
		if stderr != "" || code != 0 {
			t.Fatalf("%s: stderr %q, exit %d", ask, stderr, code)
		}
		sameLines(t, stdout, want, cpu, regexp.MustCompile(features+"1\r?$"))
	}

	want = nodeRecording(t, "node-v8-help-runtime.<system>.txt")
	stdout, stderr, code := warpIn(t, t.TempDir(), "", []string{"NODE_OPTIONS="}, "node", "--stack-trace-limit=3", "--no-enable-sse3", "--harmony", "-e",
		`console.log("before"); require("v8").setFlagsFromString("--mcpu=atom --max-opt=7 --no-lazy --help"); console.log("after")`)
	if stderr != "" || code != 0 {
		t.Fatalf("stderr %q, exit %d", stderr, code)
	}
	if cpu >= 0 {
		cpu++
	}
	sameLines(t, stdout, want, cpu, regexp.MustCompile(features+"[01]\r?$"))
}

// TestNodeCompletionBash runs --completion-bash against node's on this system: its options for the
// system, then their aliases, in node's order.
func TestNodeCompletionBash(t *testing.T) {
	want := nodeRecording(t, "node-completion-bash.<system>.txt")
	stdout, stderr, code := warpIn(t, t.TempDir(), "", []string{"NODE_OPTIONS="}, "node", "--completion-bash")
	if stderr != "" || code != 0 {
		t.Fatalf("stderr %q, exit %d", stderr, code)
	}
	sameLines(t, stdout, want, -1, nil)
}

// TestNodeHelp runs `warp node --help` against what node v23.11.1 printed, with no terminal, on
// the platforms there is a recording of (testdata/node-help.<GOOS>.txt): the options are node's
// for the platform.
func TestNodeHelp(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "node-help."+runtime.GOOS+".txt"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("no recording of node --help on %s", runtime.GOOS)
	}
	if err != nil {
		t.Fatal(err)
	}
	// warp's --experimental-async-context-frame is on unless turned off, as node 24's is: its help
	// marks it set.
	want = bytes.Replace(want, []byte("with AsyncContextFrame\n"), []byte("with AsyncContextFrame (currently set)\n"), 1)
	stdout, stderr, code := warpIn(t, t.TempDir(), "", []string{"NODE_OPTIONS="}, "node", "--help")
	if stderr != "" || code != 0 {
		t.Fatalf("stderr %q, exit %d", stderr, code)
	}
	got, exp := strings.Split(stdout, "\n"), strings.Split(string(want), "\n")
	for i := range max(len(got), len(exp)) {
		if i >= len(got) || i >= len(exp) || got[i] != exp[i] {
			t.Fatalf("line %d differs (%d lines, node's %d):\n%q\n%q", i+1, len(got), len(exp), got[min(i, len(got)-1)], exp[min(i, len(exp)-1)])
		}
	}
}
