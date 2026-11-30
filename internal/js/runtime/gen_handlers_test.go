//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGenHandlersMadeAhead: a generator's or async function's try pushes its handler in machine code
// from the first run, its stack made with the generator's first run, and throws and finally blocks run
// as the bytecode tier runs them.
func TestGenHandlersMadeAhead(t *testing.T) {
	for _, src := range []string{
		`function* g(x) { try { yield x; throw x; } catch (e) { yield -e; } finally { x++; } } var r = [];
			for (var i = 0; i < 60; i++) for (var v of g(i)) r.push(v); r.join()`,
		`var r = []; async function h(x) { try { if (x % 3 == 0) throw x; return await x; } catch (e) { return -e; } finally { r.push("f" + x); } }
			for (var i = 0; i < 60; i++) h(i).then(v => r.push(v)); r.join()`,
		`function* n(x) { try { try { yield x; } finally { yield x + 1; } } finally { x--; } } var r = 0;
			for (var i = 0; i < 60; i++) for (var v of n(i)) r += v; r`,
	} {
		p := compileProgram(t, src)
		want := runGetPropProgram(t, p, false)
		n := 0
		ZZBaselineStepHook = func(op bytecode.Op) {
			if op == bytecode.OpPushHandler {
				n++
			}
		}
		got := runGetPropProgram(t, p, true)
		ZZBaselineStepHook = nil
		if got != want {
			t.Fatalf("native %q, bytecode %q", got, want)
		}
		if n > 1 {
			t.Fatalf("%d PUSHHANDLER handoffs, want at most the VM stack's first", n)
		}
	}
}
