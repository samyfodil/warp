//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestTypeofTemplate: typeof of a value of every kind, a callable and a plain proxy among them, is the
// bytecode tier's, and machine code answers it with no handoff.
func TestTypeofTemplate(t *testing.T) {
	p := compileProgram(t, `function f(x) { return typeof x; }
		var vs = [1, -0.5, 2 ** 40, "s", "", true, undefined, null, {}, [], function () {}, class {}, Symbol("y"), 10n,
			new Proxy(function () {}, {}), new Proxy({}, {}), new Date(0), /r/, new Map(), Math, globalThis];
		var r = []; for (var i = 0; i < 40; i++) for (var j = 0; j < vs.length; j++) r.push(f(vs[j])); r.join()`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpTypeof {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n != 0 {
		t.Fatalf("%d TYPEOF handoffs, want none", n)
	}
}
