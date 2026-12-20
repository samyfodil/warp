package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var pidOf = regexp.MustCompile(`\(node:\d+\)`)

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
	}{
		{args: []string{"-e", "console.log(process.execArgv, process.argv.length)", "a", "b"},
			stdout: "[ '-e', 'console.log(process.execArgv, process.argv.length)' ] 3\n"},
		{args: []string{"-p", "1+1"}, stdout: "2\n"},
		{args: []string{"-pe", "[process.argv.length, typeof require]", "x"}, stdout: "[ 2, 'function' ]\n"},
		{args: []string{"--unknown-flag", "x.js"}, errs: "$0: bad option: --unknown-flag\n", code: 9},
		{args: []string{"-p", "process.noDeprecation"}, env: []string{"NODE_OPTIONS=--no-deprecation"}, stdout: "true\n"},
		{args: []string{"-", "q"}, stdin: "console.log(6*7, process.argv.length)\n", stdout: "42 3\n"},
		{args: nil, stdin: "console.log(7*7)\n", stdout: "49\n"},
		{args: []string{"--version"}, stdout: "v23.11.1\n"},
		{args: []string{"--env-file=missing.env", "-e", "1"}, errs: "$0: missing.env: not found\n", code: 9},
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
		{args: []string{"--unhandled-rejections=bogus", "-e", "1"}, errs: "$0: invalid value for --unhandled-rejections\n", code: 9},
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
		// --check compiles the program in its format and runs none of it; its SyntaxError rejects
		// checkSyntax's promise.
		{args: []string{"--check", "good.js", "a", "b"}},
		{args: []string{"--check", "tla.mjs"}},
		{args: []string{"-c", "pkg/m.js"}},
		{args: []string{"--check", "--input-type=module"}, stdin: `import x from "y"; await 1`},
		{args: []string{"--check", "bad.js"}, code: 1, errs: "$D/bad.js:2\nlet x = ;\n        ^\n\nSyntaxError: Unexpected token ';'\n" +
			"    at wrapSafe (node:internal/modules/cjs/loader:1666:18)\n    at checkSyntax (node:internal/main/check_syntax:76:3)\n\nNode.js v23.11.1\n"},
		{args: []string{"-c", "bad.mjs"}, code: 1, errs: "$D/bad.mjs:2\nexport let = 1;\n           ^\n\nSyntaxError: Unexpected token '='\n" +
			"    at checkSyntax (node:internal/main/check_syntax:72:5)\n\nNode.js v23.11.1\n"},
		{args: []string{"--check", "missing.js"}, code: 1, errs: "node:internal/modules/cjs/loader:1408\n  throw err;\n  ^\n\n" +
			"Error: Cannot find module '$D/missing.js'\n    at node:internal/modules/cjs/loader:1405:15\n" +
			"    at node:internal/main/check_syntax:33:20 {\n  code: 'MODULE_NOT_FOUND',\n  requireStack: []\n}\n\nNode.js v23.11.1\n"},
		{args: []string{"--check"}, stdin: "let x = ;", code: 1, errs: "[stdin]:1\nlet x = ;\n        ^\n\nSyntaxError: Unexpected token ';'\n" +
			"    at wrapSafe (node:internal/modules/cjs/loader:1666:18)\n    at checkSyntax (node:internal/main/check_syntax:76:3)\n" +
			"    at node:internal/main/check_syntax:45:5\n    at Socket.<anonymous> (node:internal/process/execution:200:5)\n" +
			"    at Socket.emit (node:events:519:35)\n    at endReadableNT (node:internal/streams/readable:1696:12)\n" +
			"    at process.processTicksAndRejections (node:internal/process/task_queues:90:21)\n\nNode.js v23.11.1\n"},
		{args: []string{"--check", "-e", "1"}, code: 9, errs: "$0: either --check or --eval can be used, not both\n"},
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
			stderr = pidOf.ReplaceAllString(stderr, "(node:$$PID)")
			if stdout != c.stdout || stderr != want || code != c.code {
				t.Errorf("stdout %q, stderr %q, exit %d; node's %q, %q, %d", stdout, stderr, code, c.stdout, want, c.code)
			}
		})
	}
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
	stdout, stderr, code := warpIn(t, t.TempDir(), "", nil, "node", "--help")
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
