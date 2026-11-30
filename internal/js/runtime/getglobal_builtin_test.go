//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetGlobalBuiltins: a builtin global and one defined as a plain data property are read from the
// global box cache after their first read, as a declared var is: each name the program reads hands
// off once (the builtins' four, Object and globalThis), not at every read; a reassignment through the
// global object, a deletion and a redefinition read what the bytecode tier reads.
func TestGetGlobalBuiltins(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"builtins", `function f() { return [Array, Map, Symbol, Reflect].length; } var r = 0; for (var i = 0; i < 50; i++) r += f(); r`, 5},
		{"host style", `Object.defineProperty(globalThis, "hv", {value: 3, writable: true, enumerable: false, configurable: true});
			function f() { return hv; } var r = 0; for (var i = 0; i < 50; i++) r += f(); r`, 4},
		{"reassigned", `globalThis.gv = 1; function f() { return gv; } var r = 0;
			for (var i = 0; i < 50; i++) { if (i == 25) globalThis.gv = 10; r += f(); } r`, 3},
		{"deleted", `globalThis.dv = 1; function f() { try { return dv; } catch (e) { return 100; } } var r = 0;
			for (var i = 0; i < 50; i++) { if (i == 25) delete globalThis.dv; r += f(); } r`, 31},
		{"redefined as accessor", `globalThis.av = 1; function f() { return av; } var r = 0;
			for (var i = 0; i < 50; i++) { if (i == 25) Object.defineProperty(globalThis, "av", {get() { return 7; }}); r += f(); } r`, 32},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetGlobal {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETGLOBAL handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
