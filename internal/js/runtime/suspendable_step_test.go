//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runToOut runs program src, drains its jobs, and renders globalThis.out.
func runToOut(t *testing.T, src string, native bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		return "THROW: " + err.Error()
	}
	if err := v.RunJobs(); err != nil {
		return "JOBS: " + err.Error()
	}
	out, err := v.getMember(v.GlobalThis().Ref(), "out")
	if err != nil {
		t.Fatal(err)
	}
	return v.ToString(value.Value(out))
}

// TestSuspendableSteps: machine code's calls of generators, async functions and async generators, and
// their yields and awaits, which the bytecode tier steps without a dispatch, give what the bytecode
// tier gives: values, the order of the awaits' continuations, throws, and stack traces through them.
func TestSuspendableSteps(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"generators", `function* g(n) { for (let i = 0; i < n; i++) yield i * 2; return -1; }
			function f(n) { let s = 0; for (const x of g(n)) s += x; const it = g(2); return s + "," + it.next().value + it.next().value + it.next().value + it.next().done; }
			var out = ""; for (var i = 0; i < 20; i++) out = f(i);`},
		{"async order", `var log = []; async function a(x) { log.push(x); await null; log.push(-x); const y = await Promise.resolve(x * 10); log.push(y); return y; }
			var ps = []; for (var i = 1; i <= 5; i++) ps.push(a(i)); log.push("sync");
			var out; Promise.all(ps).then(v => { out = log.join() + "|" + v.join(); });`},
		{"async throws", `async function bad(x) { await null; if (x % 2) throw new Error("odd " + x); return x; }
			var seen = [], ps = []; for (var i = 0; i < 6; i++) ps.push(bad(i).then(v => seen.push("ok" + v), e => seen.push(e.message)));
			var out; Promise.all(ps).then(() => { out = seen.join(); });`},
		{"async generator", `async function* ag(n) { for (let i = 0; i < n; i++) { await null; yield i; } }
			var out = []; (async () => { for await (const x of ag(4)) out.push(x); out.push("end"); out = out.join(); })();`},
		{"stack through a generator", `function* gs() { yield new Error("e").stack.split("\n").slice(1, 4).join("|"); }
			function f() { return gs().next().value; } var out; for (var i = 0; i < 20; i++) out = f();`},
		{"stack in an async body", `async function as() { return new Error("e").stack.split("\n").slice(1, 3).join("|"); }
			function f() { return as(); } var out; for (var i = 0; i < 3; i++) f().then(s => { out = s; });`},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, got := runToOut(t, c.src, false), runToOut(t, c.src, true)
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
		})
	}
}
