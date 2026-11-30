//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGlobalReadsInMachineCode: a global read run inline gives what the bytecode tier gives: a var, a
// lexical binding, one rebound or deleted and defined again (its cache entry stale), one read in its
// dead zone (a ReferenceError), and a hot read needs no handoff past its first, which caches it.
func TestGlobalReadsInMachineCode(t *testing.T) {
	p := compileProgram(t, `var out = []; var g = 1; let lx = 2; const k = "k";
		function read() { return g + lx + k; }
		function early() { try { return late; } catch (e) { return e.constructor.name; } }
		out.push(read(), early()); g = 10; lx = 20; out.push(read());
		globalThis.h = 5; function rh() { return typeof h === "undefined" ? "none" : h; }
		out.push(rh()); delete globalThis.h; out.push(rh()); globalThis.h = 7; out.push(rh());
		let late = 3; out.push(early());
		out.join("|")`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	p = compileProgram(t, `var g = 3; let l = 4; function run() { let s = 0; for (let i = 0; i < 200; i++) s += g * l + i; return s; } run()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetGlobal || op == bytecode.OpGetGlobalLex {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want || n > 4 {
		t.Fatalf("native %q, bytecode %q, %d reads handed off", got, want, n)
	}
}
