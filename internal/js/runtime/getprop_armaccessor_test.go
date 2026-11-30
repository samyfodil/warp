//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetPropArmAccessor: a getter on the receiver's prototype fills the name's proto arms and later
// reads call it from the arm; a getter turned into data and back, deleted, an accessor with no getter
// and two classes' getters in turn read what the bytecode tier reads.
func TestGetPropArmAccessor(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"class getter", `class G { constructor() { this._v = 2; } get v() { return this._v; } } function f(o) { return o.v; }
			var g = new G(), r = 0; for (var i = 0; i < 60; i++) r += f(g); r`, 0},
		{"two classes", `class G { get v() { return 2; } } class H { get v() { return 3; } } function f(o) { return o.v; }
			var g = new G(), h = new H(), r = 0; for (var i = 0; i < 60; i++) r += f(i % 2 ? g : h); r`, 0},
		{"getter turned data", `class G { get v() { return 2; } } function f(o) { return o.v; }
			var g = new G(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(G.prototype, "v", {value: 5}); r += f(g); } r`, 1},
		{"getter deleted", `class G { get v() { return 2; } } function f(o) { return o.v; }
			var g = new G(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete G.prototype.v; var x = f(g); r += x === undefined ? 100 : x; } r`, 1},
		{"no getter", `class G { set v(x) {} } function f(o) { return o.v; }
			var g = new G(), r = 0; for (var i = 0; i < 60; i++) r += f(g) === undefined ? 1 : 0; r`, 60},
		{"getter on a primitive's prototype", `Object.defineProperty(String.prototype, "first", {get() { return this[0]; }, configurable: true});
			function f(s) { return s.first; } var r = ""; for (var i = 0; i < 60; i++) r += f("ab"); r`, 60},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
