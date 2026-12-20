package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var pidOf = regexp.MustCompile(`\(node:\d+\)`)

// TestNodeCommandLine runs `warp node` with node's command line: --eval and --print, stdin, NODE_OPTIONS,
// --env-file, --version, --unhandled-rejections' modes and the errors node exits 9 for, against what
// node v23.11.1 printed for each. node prints its errors after its own argv[0], here the test
// binary's path ($0), and its warnings with its pid ($PID) and argv0's base name ($B).
func TestNodeCommandLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("FOO=bar\n"), 0o644); err != nil {
		t.Fatal(err)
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
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			stdout, stderr, code := warpIn(t, dir, c.stdin, c.env, append([]string{"node"}, c.args...)...)
			want := strings.NewReplacer("$0", self, "$B", strings.TrimSuffix(filepath.Base(self), ".exe")).Replace(c.errs)
			stderr = pidOf.ReplaceAllString(stderr, "(node:$$PID)")
			if stdout != c.stdout || stderr != want || code != c.code {
				t.Errorf("stdout %q, stderr %q, exit %d; node's %q, %q, %d", stdout, stderr, code, c.stdout, want, c.code)
			}
		})
	}
}
