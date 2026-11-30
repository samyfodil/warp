//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestCollectionNew: new Map() and new Set() born in machine code behave as the bytecode tier's; an
// iterable, a call without new and every other constructor give the bytecode tier's answers. grow
// allocates enough to meet the allocation buffer's paced ceiling, whose birth hands off once,
// wherever the heap the builtins leave puts it.
func TestCollectionNew(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"map", `function f() { return new Map(); } var r = ""; for (var i = 0; i < 50; i++) { var m = f(); m.set("a", i).set(i, "b"); r = m.size + ":" + m.get("a") + ":" + [...m.keys()].join() + (Object.getPrototypeOf(m) === Map.prototype); } r`, 0},
		{"set", `function f() { return new Set(undefined); } var r = 0; for (var i = 0; i < 50; i++) { var s = f(); s.add(i); s.add(i); r += s.size + (s.has(i) ? 1 : 0); } r + String(new Set() instanceof Set)`, 0},
		{"grow", `function f() { return new Map(); } var m; for (var i = 0; i < 50; i++) { m = f(); for (var j = 0; j < 20; j++) m.set(j, j); } m.size + ":" + m.get(19)`, 1},
		{"iterable", `function f(x) { return new Map(x); } var r = 0; for (var i = 0; i < 10; i++) r += f([[1, 2]]).get(1); r`, 10},
		{"call", `function f() { try { return Map(); } catch (e) { return e.constructor.name; } } var r = ""; for (var i = 0; i < 5; i++) r += f(); r`, 5},
		{"other ctor", `function f() { return new Date(0); } var r = 0; for (var i = 0; i < 10; i++) r += f().getTime(); r`, 10},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpConstruct || op == bytecode.OpCall && c.name == "call" {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
