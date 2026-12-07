//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestApplyHostKernel: Function.prototype.apply and Reflect.apply of a builtin with a kernel of its
// own (handApplyList's host arm) give what the bytecode tier gives, and node: includes, Map.prototype.get,
// String.prototype.indexOf and Promise.prototype.then over an array list, an arguments object's list
// and none; the forwarding builtins and a constructor called without new take the bytecode tier. The
// `want` is what node v26.0.0 prints; calls bounds the calls a case hands off (-1: unbounded).
func TestApplyHostKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		calls           int
	}{
		{"kernels", `var out = ""; const m = new Map([["k", 7]]); const inc = Array.prototype.includes, get = Map.prototype.get, idx = String.prototype.indexOf;
			function fwd() { "use strict"; return Reflect.apply(inc, this, arguments); }
			function f(i) { const o = [4, i]; o.fwd = fwd; return "" + Reflect.apply(inc, ["a", "b" + i], ["b" + i]) + inc.apply([1, 2], [3]) + Reflect.apply(get, m, ["k"]) + idx.apply("hello", ["l"]) + o.fwd(i) + inc.apply([undefined]); }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"truefalse72truetrue", 4},
		{"promises and the rest", `var out = ""; var log = []; const then = Promise.prototype.then; function f() { const p = Promise.resolve(5); const q = Reflect.apply(then, p, [v => log.push(v)]);
				let e = ""; try { Reflect.apply(Map, null, []); } catch (err) { e = err.constructor.name; }
				return [q instanceof Promise, e, Reflect.apply(Function.prototype.call, Math.max, [null, 1, 9]), Math.max.apply(null, [3, 4])].join(); }
			for (var i = 0; i < 3; i++) out = f(); Promise.resolve().then(() => { out += "|" + log.join(); });`,
			"true,TypeError,9,4|5,5,5", -1},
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
