//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestMapForOfKernel: the Map for-of fast path's guard, step and entry read in machine code
// (handMapFor) give what the bytecode tier gives, and node: entries of every kind, a delete, a set
// and a clear while the loop runs, an empty Map and a break. A Map with an own property (the bytecode
// tier looks for an own @@iterator), a subclass, a `return` defined on %MapIteratorPrototype% and a
// patched Map.prototype[@@iterator] take the protocol. The `want` is what node v26.0.0 prints; ops
// bounds the FOROFMAPGUARDs, MAPITERNEXTs and MAPENTRYKVs a case hands off (-1: unbounded).
func TestMapForOfKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		ops             int
	}{
		{"maps", `var out = ""; function f(i) { let r = ""; const o = {i};
				const m = new Map([[1, "a"], ["k", o], [o, 3.5]]); m.delete(1); m.set(2, "b");
				for (const [k, v] of m) r += typeof k + ":" + (typeof v === "object" ? v.i : v) + ",";
				for (const e of m) r += e.length;
				const n = new Map(); for (let k = 0; k < 20; k++) n.set(k, k * 2);
				let s = 0; for (const [k, v] of n) { s += v; if (k === 3) n.delete(5); if (k === 6) n.set(100, 1); } r += s;
				const g = new Map([[1, 1], [2, 2]]); let c = 0; for (const [k] of g) { c++; if (c < 4) g.set(k + 10, 0); } r += c;
				const h = new Map([[1, 1], [2, 2], [3, 3]]); let d = ""; for (const [k] of h) { d += k; if (k === 1) { h.clear(); h.set(9, 9); } } r += d;
				const e = new Map(); for (const x of e) r += "never"; let b = ""; const q = new Map([["x", 1], ["y", 2]]); for (const [k] of q) { b += k; break; } r += b;
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"string:299,object:3.5,number:b,222371519x", 0},
		{"protocol", `var out = "", log = ""; function f(i) { let r = "";
				class M extends Map {} const sub = new M([[1, 2]]); const m0 = new Map([[3, 4]]); m0.extra = 1; const m1 = new Map([[5, 6]]);
				for (const [k, v] of m0) r += k + v;
				if (i === 250) { const MIP = Object.getPrototypeOf(new Map().entries()); MIP.return = function () { log += "R"; return {}; }; }
				if (i === 260) { Map.prototype[Symbol.iterator] = function* () { yield ["p", "q"]; }; }
				for (const [k, v] of m1) { r += k + v; break; }
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);
			out += log.length;`,
			"pqpq10", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpForOfMapGuard || op == bytecode.OpMapIterNext || op == bytecode.OpMapEntryKV {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.ops >= 0 && n > c.ops {
				t.Fatalf("%d Map for-of ops handed off, want at most %d", n, c.ops)
			}
		})
	}
}
