//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetPropProtoArms: a read the receiver misses and its plain prototype's direct block answers
// fills the name's proto arms in machine code, and later reads take them; a prototype entry replaced,
// deleted, turned into an accessor or shadowed, a receiver whose prototype changes, and sites seeing
// two and three prototypes in turn read what the bytecode tier reads. A function's prototype read
// first (P.prototype) hands off once, as its lazy tail is made on the bytecode tier.
func TestGetPropProtoArms(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"class method", `class A { m() { return 2; } } function f(o) { return o.m; }
			var a = new A(), r = 0; for (var i = 0; i < 60; i++) r += f(a).call(a); r`, 0},
		{"prototype data", `function P() {} P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) r += f(new P()); r`, 1},
		{"replaced", `function P() {} P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) P.prototype.v = 5; r += f(new P()); } r`, 1},
		{"deleted", `function P() {} P.prototype.w = 1; P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete P.prototype.v; r += f(new P()) === undefined ? 100 : f(new P()); } r`, 1},
		{"entry moved", `function P() {} P.prototype.w = 1; P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete P.prototype.w; r += f(new P()); } r`, 1},
		{"accessor", `function P() {} P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(P.prototype, "v", {get() { return 7; }}); r += f(new P()); } r`, 31},
		{"shadowed", `function P() {} P.prototype.v = 3; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { var o = new P(); if (i >= 30) o.v = 9; r += f(o); } r`, 1},
		{"prototype changed", `function P() {} P.prototype.v = 3; var Q = {v: 4}; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) { var o = new P(); if (i >= 30) Object.setPrototypeOf(o, Q); r += f(o); } r`, 1},
		{"two prototypes", `function P() {} P.prototype.v = 3; function Q() {} Q.prototype.v = 4; function f(o) { return o.v; }
			var r = 0; for (var i = 0; i < 60; i++) r += f(i % 2 ? new P() : new Q()); r`, 2},
		{"three prototypes", `function P() {} P.prototype.v = 3; function Q() {} Q.prototype.v = 4; function S() {} S.prototype.v = 5;
			function f(o) { return o.v; } var ks = [P, Q, S], r = 0; for (var i = 0; i < 90; i++) r += f(new ks[i % 3]()); r`, 3},
		{"primitive prototype chain", `function f(s) { return s.hasOwnProperty; } var r = 0;
			for (var i = 0; i < 60; i++) r += f("x" + i) === Object.prototype.hasOwnProperty ? 1 : 0; r`, 0},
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
