//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestBoundCallKernel: a bound function with no bound arguments calls its target in machine code with
// its bound this (a sloppy target's undefined or primitive this as the bytecode tier binds it), and
// Function.prototype.call bound to a function (uncurryThis) calls that function with the first
// argument for this; bound arguments, a bound bound function, uncurryThis of a builtin and a bound
// class constructor hand off and give what the bytecode tier gives.
func TestBoundCallKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"bound", `"use strict"; function f(a, b) { return this.k + a + (b === undefined ? 0 : b); } var o = {k: 10}, g = f.bind(o);
			function h(x) { return g(x) + g(x, 1); } var r = 0; for (var i = 0; i < 50; i++) r += h(i); r`, 1}, // the bind
		{"sloppy this", `function f() { return typeof this + (this === globalThis); } var g = f.bind(undefined), p = f.bind(5);
			function h() { return g() + p(); } var r = ""; for (var i = 0; i < 40; i++) r += h(); r.length + r.slice(0, 40)`, 42}, // the binds, slice, and p's sloppy call with a primitive this, which the bytecode tier boxes
		{"uncurryThis", `var call = Function.prototype.call, m = call.bind(function (a) { return this.v * a; }); function h(o, a) { return m(o, a); }
			var r = 0; for (var i = 0; i < 50; i++) r += h({v: i}, 2); r + ":" + m()`, 2}, // the bind, and m() with no argument
		{"handoffs", `var f = function (a, b) { return a + b; }, withArgs = f.bind(null, 1), twice = f.bind(null).bind(null), push = Function.prototype.call.bind(Array.prototype.push);
			class K {} var bk = K.bind(null); function h(i) { var a = []; push(a, i); var e = ""; try { bk(); } catch (x) { e = x.name; } return withArgs(i) + twice(i, 1) + a.length + e; }
			var r = ""; for (var i = 0; i < 10; i++) r += h(i); r`, 45}, // the binds and four per iteration
		{"set delete", `var s = new Set(); function f(s, k) { return s.delete(k); } var r = 0; for (var i = 0; i < 50; i++) { s.add(i % 7); s.add("k" + i); r += f(s, i % 5) + f(s, "k" + (i - 1)); } r + ":" + s.size + [...s].join()`, 15}, // the adds that grow the table, the spread's and join, none of the 100 deletes
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d call handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
