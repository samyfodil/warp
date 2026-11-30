//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetPropChainArm: a read whose name is found past the receiver's prototype, or nowhere on the
// chain, fills the name's chain arm in machine code, and later reads take it; a link that gains the
// name (by a store, a define or a new prototype), a holder entry deleted, moved or turned into an
// accessor, holders in extension cells and behind a hash index, function and primitive chains, and
// getters read what the bytecode tier reads.
func TestGetPropChainArm(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"depth 2 method", `class A { m() { return 2; } } class B extends A {} function f(o) { return o.m; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) r += f(b).call(b); r`, 0},
		{"depth 3 method", `class A { m() { return 2; } } class B extends A {} class C extends B {} function f(o) { return o.m; }
			var c = new C(), r = 0; for (var i = 0; i < 60; i++) r += f(c).call(c); r`, 0},
		{"absent", `function f(o) { return o.zz; } var o = {a: 1}, r = 0;
			for (var i = 0; i < 60; i++) r += f(o) === undefined ? 1 : 0; r`, 0},
		{"absent on an array", `function f(o) { return o.$$typeof; } var a = [1, 2], r = 0;
			for (var i = 0; i < 60; i++) r += f(a) === undefined ? 1 : 0; r`, 0},
		{"absent on a string", `function f(o) { return o.zz; } var r = 0;
			for (var i = 0; i < 60; i++) r += f("s" + i) === undefined ? 1 : 0; r`, 0},
		{"absent then on Object.prototype", `function f(o) { return o.zz; } var o = {a: 1}, r = 0;
			for (var i = 0; i < 60; i++) { if (i == 30) Object.prototype.zz = 5; r += f(o) === undefined ? 1 : f(o); }
			delete Object.prototype.zz; r`, 0},
		{"absent then on a middle link by a store", `class A {} class B extends A {} function f(o) { return o.zz; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) B.prototype.zz = 7; r += f(b) === undefined ? 1 : f(b); } r`, 0},
		{"shadowed on a middle link by a store", `class A { m() { return 2; } } class B extends A {} function f(o) { return o.m; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) B.prototype.m = function () { return 7; }; r += f(b).call(b); } r`, 0},
		{"shadowed on a middle link by a define", `class A { m() { return 2; } } class B extends A {} function f(o) { return o.m; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(B.prototype, "m", {value: function () { return 9; }}); r += f(b).call(b); } r`, 0},
		{"shadowed by a new prototype", `class A { m() { return 2; } } class B extends A {} var Q = {m() { return 5; }}; function f(o) { return o.m; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.setPrototypeOf(B.prototype, Q); r += f(b).call(b); } r`, 0},
		{"holder deleted", `class A {} A.prototype.v = 3; class B extends A {} function f(o) { return o.v; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete A.prototype.v; r += f(b) === undefined ? 100 : f(b); } r`, 0},
		{"holder entry moved", `class A {} A.prototype.w = 1; A.prototype.v = 3; class B extends A {} function f(o) { return o.v; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete A.prototype.w; r += f(b); } r`, 0},
		{"holder turned accessor", `class A {} A.prototype.v = 3; class B extends A {} function f(o) { return o.v; }
			var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(A.prototype, "v", {get() { return 7; }}); r += f(b); } r`, 0},
		{"getter at depth 2", `class A { get v() { return this.x; } } class B extends A { constructor() { super(); this.x = 3; } }
			function f(o) { return o.v; } var b = new B(), r = 0; for (var i = 0; i < 60; i++) r += f(b); r`, 0},
		{"holder in an extension cell", `class A {} for (var k = 0; k < 12; k++) A.prototype["p" + k] = k; class B extends A {}
			function f(o) { return o.p10; } var b = new B(), r = 0; for (var i = 0; i < 60; i++) r += f(b); r`, 0},
		{"holder behind a hash index", `class A {} for (var k = 0; k < 40; k++) A.prototype["p" + k] = k; class B extends A {}
			function f(o) { return o.p37; } var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete A.prototype.p3; r += f(b); } r`, 0},
		{"function chain", `class A { static s() { return 4; } } class B extends A {} class C extends B {} function f(o) { return o.s; }
			var r = 0; for (var i = 0; i < 60; i++) r += f(C)(); r`, 0},
		{"Object.prototype method on an instance", `class H { constructor() { this.a = 1; } } function f(o) { return o.hasOwnProperty; }
			var h = new H(), r = 0; for (var i = 0; i < 60; i++) r += f(h).call(h, "a") ? 1 : 0; r`, 0},
		{"Object.create links", `var p = {}, q = Object.create(p), o = Object.create(q); function f(o) { return o.x; }
			var r = 0; for (var i = 0; i < 60; i++) { if (i == 20) p.x = 2; if (i == 40) q.x = 3; r += f(o) === undefined ? 100 : f(o); } r`, 0},
		{"two starts", `class A { m() { return 2; } } class B extends A {} class C extends A {} function f(o) { return o.m; }
			var b = new B(), c = new C(), r = 0; for (var i = 0; i < 60; i++) { var o = i % 2 ? b : c; r += f(o).call(o); } r`, 0},
		{"receiver gains it", `class A { m() { return 2; } } class B extends A {} function f(o) { return o.m; }
			var r = 0; for (var i = 0; i < 60; i++) { var b = new B(); if (i >= 30) b.m = function () { return 5; }; r += f(b).call(b); } r`, 0},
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
