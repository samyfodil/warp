//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestInKernel: a name in an object or function, own or inherited, data or accessor (no getter
// called), "length" in an array and a typed array, a deleted and a shadowed name, and the misses, give
// what the bytecode tier gives with no handoff; a proxy, a numeric or symbol or computed key, a
// primitive and a lazy function's tail hand off.
func TestInKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"names", `var calls = 0; class A { get g() { calls++; return 1; } m() {} } class B extends A { constructor() { super(); this.own = 1; } }
			var b = new B(), o = {x: 1, y: undefined}, f = function () {}; f.p = 1; delete o.x; var arr = [1, 2], ta = new Uint8Array(2);
			function h(k, x) { return k in x; } var ks = ["own", "g", "m", "constructor", "toString", "nope", "x", "y", "p", "length", "name"];
			var r = ""; for (var i = 0; i < 40; i++) for (var j = 0; j < ks.length; j++) r += +h(ks[j], b) + +h(ks[j], o) + +h(ks[j], f) + +h(ks[j], arr) + +h(ks[j], ta);
			r + ":" + calls`, 0},
		{"many entries", `var o = {}; for (var i = 0; i < 40; i++) o["k" + i] = i; var p = Object.create(o);
			function h(k, x) { return k in x; } var r = 0; for (var i = 0; i < 60; i++) r += h("k37", p) + h("k3", o) + h("q", p); r`, 0},
		{"handoffs", `var px = new Proxy({a: 1}, {}), s = Symbol("s"), o = {[s]: 1, 1: 2}; function h(k, x) { try { return k in x; } catch (e) { return e.name; } }
			var r = []; for (var i = 0; i < 10; i++) r.push(h("a", px), h(s, o), h("1", o), h(1, o), h("a", 5), h("prototype", function () {}), h("k" + i, o)); r.join()`, 70},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpIn {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d IN handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
