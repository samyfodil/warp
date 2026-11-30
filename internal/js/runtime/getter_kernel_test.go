//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetterCalls: a property read that finds a getter calls it in machine code, with the receiver as
// this, and gives what the bytecode tier gives, its throws and its stack traces included. A getter
// that takes an argument count, a sloppy getter of a primitive receiver, and a host getter hand off.
func TestGetterCalls(t *testing.T) {
	for _, c := range []struct {
		name, src string
		op        bytecode.Op
		handoffs  int
	}{
		{"export getter", `var exp = {}, val = 0; Object.defineProperty(exp, "x", {enumerable: true, get: function () { return val; }});
			function f(m) { return m.x; } var r = 0; for (var i = 0; i < 50; i++) { val = i; r += f(exp); } r`, bytecode.OpGetProp, 0},
		{"class getter", `class P { constructor(v) { this.v = v; } get twice() { return this.v * 2; } } class Q extends P {}
			function f(p) { return p.twice; } var r = 0; for (var i = 0; i < 50; i++) r += f(new P(i)) + f(new Q(1)); r`, bytecode.OpGetProp, 0},
		{"receiver is this", `var proto = {get me() { return this; }}; function f(o) { return o.me === o; } var r = 0;
			for (var i = 0; i < 50; i++) r += f(Object.create(proto)) ? 1 : 0; r`, bytecode.OpGetProp, 0},
		{"computed key", `var o = {get abc() { return this === o ? 7 : -1; }}; function f(x, o, k) { return o[k]; } var r = 0;
			for (var i = 0; i < 50; i++) r += f({}, o, "ab" + "c"); r`, bytecode.OpGetIndex, 0}, // an object below the receiver's slot
		{"nested getters", `var o = {n: 3, get a() { return this.b + 1; }, get b() { return this.n * 2; }}; function f(o) { return o.a; }
			var r = 0; for (var i = 0; i < 50; i++) { o.n = i; r += f(o); } r`, bytecode.OpGetProp, 0},
		{"throwing getter", `var n = 0; var o = {get x() { throw new Error("boom " + n++); }}; function f(o) { try { return o.x; } catch (e) { return e.message; } }
			var r = []; for (var i = 0; i < 20; i++) r.push(f(o)); r.join()`, bytecode.OpGetProp, 0},
		{"stack through a getter", `var o = {get x() { return new Error("e").stack.split("\n").slice(1, 4).join("|"); }};
			function f(o) { return o.x; } var r; for (var i = 0; i < 20; i++) r = f(o); r`, bytecode.OpGetProp, 20}, // stack's host getter
		{"getter with arguments", `var o = {get x() { return arguments.length; }}; function f(o) { return o.x; } var r = 0;
			for (var i = 0; i < 10; i++) r += f(o); r`, bytecode.OpGetProp, 10},
		{"strict getter of a string", `Object.defineProperty(String.prototype, "first", {configurable: true, get() { "use strict"; return this[0]; }});
			function f(s) { return s.first; } var r = ""; for (var i = 0; i < 20; i++) r += f("x" + i); r`, bytecode.OpGetProp, 0},
		{"sloppy getter of a string", `Object.defineProperty(String.prototype, "first", {configurable: true, get() { return typeof this; }});
			function f(s) { return s.first; } var r = ""; for (var i = 0; i < 10; i++) r += f("x" + i); r`, bytecode.OpGetProp, 10},
		{"host getter", `var m = new Map([[1, 2]]); function f(m) { return m.size; } var r = 0; for (var i = 0; i < 10; i++) r += f(m); r`, bytecode.OpGetProp, 10},
		{"deep getter recursion", `var d = 0; var o = {get x() { return d-- > 0 ? this.x + 1 : 0; }}; function f(o, n) { d = n; return o.x; }
			var r = 0; for (var i = 0; i < 5; i++) r += f(o, 300); r`, bytecode.OpGetProp, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == c.op {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d %s handoffs, want at most %d", n, c.op, c.handoffs)
			}
		})
	}
}
