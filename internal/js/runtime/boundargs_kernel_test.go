//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestBoundArgsKernel: a bound function with bound arguments called in machine code (handCall's
// bound arm) gives what the bytecode tier gives, and node: the bound this, sloppy and strict, the
// bound arguments before the call's, fewer and more than the target's parameters, a rest parameter;
// unboxed-double bound arguments, a target that uses arguments, a bound bound function, a construct
// and more arguments than the copy takes hand off. The `want` is what node v26.0.0 prints; calls
// bounds the calls a case hands off (-1: it calls what the kernel does not).
func TestBoundArgsKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		calls           int
	}{
		{"calls", `var out = ""; var o = {n: "o"}; function f(a, b, c) { return (this === globalThis ? "g" : this.n) + a + b + c; }
			function s(a, b) { "use strict"; return (this === null ? "null" : "?") + a + b; } function r(a, ...rest) { return a + ":" + rest.length + rest[0] + rest[rest.length - 1]; }
			const b1 = f.bind(o, 1), b2 = f.bind(null, "x", "y", "z"), b3 = s.bind(null, 7), b4 = r.bind(o, "h", "i");
			function run(i) { return b1(i, 2) + "|" + b1() + "|" + b1(i, 2, 3, 4) + "|" + b2() + "|" + b2(i) + "|" + b3(i) + "|" + b4() + "|" + b4(i, i); }
			for (var i = 0; i < 300; i++) out = run(i);`,
			"o12992|o1undefinedundefined|o12992|gxyz|gxyz|null7299|h:1ii|h:3i299", 8},
		{"handed off", `var out = ""; function f(a, b) { return "" + a + b + arguments.length; } function g(a, b) { "use strict"; return a + "," + b + "," + arguments.length; }
			const d = f.bind(null, 1.5), u = g.bind(null, "p"), bb = f.bind(null, "q").bind(null, "w"), many = f.bind(null, ...Array(70).fill(1));
			function C(a, b) { this.v = a + b; } const bc = C.bind(null, 3);
			function run() { return [d(2), u(3), bb(), many(9), new bc(4).v, new bc(4) instanceof C].join("|"); } for (var i = 0; i < 3; i++) out = run();`,
			"1.522|p,3,2|qw2|1171|7|true", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.calls >= 0 && n > c.calls && boundsHold() {
				t.Fatalf("%d calls handed off, want at most %d", n, c.calls)
			}
		})
	}
}
