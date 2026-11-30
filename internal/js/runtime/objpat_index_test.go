//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestObjectPatternIndexKeys: an object pattern's canonical index keys (`{0: a, 1: b} = pair`) read as
// index reads and bind what GetV gives on both tiers, whatever the source: an array (its holes read
// through the prototype, an element's getter), a string, a plain object, a getter, a proxy (whose trap
// sees the key "0"), a typed array; with defaults, a rest, non-canonical keys and a nullish source.
// An array's pair binds in machine code with no property or index read handed off.
func TestObjectPatternIndexKeys(t *testing.T) {
	p := compileProgram(t, `var out = [], log = [];
		function f(s) { try { const {0: a, 1: b = "d", 2: c} = s; return [a, b, c].join("/"); } catch (e) { return e.constructor.name; } }
		function g(s) { const {1: x, "01": y, 1e1: z, ...rest} = s; return [x, y, z, Object.keys(rest).join("")].join("/"); }
		Array.prototype[2] = "P"; const ga = [1]; Object.defineProperty(ga, 1, {get() { return "G"; }});
		const px = new Proxy({}, {get(t, k) { log.push(typeof k + ":" + k); return k; }});
		for (const s of [[1, 2, 3], [1, , 3], [1], ga, "xyz", {0: "o", 1: "p"}, {get 0() { return "g0"; }}, px, new Uint8Array([7, 8, 9]), null, undefined])
			out.push(f(s));
		out.push(g([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10]), g({1: "a", "01": "b", 10: "c", q: 1}));
		delete Array.prototype[2]; out = out.join() + "|" + log.join();`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpGetProp || op == bytecode.OpGetIndex {
			n++
		}
	}
	got := runGetPropProgram(t, compileProgram(t, `var s = 0; function f(e) { const {0: k, 1: v} = e; return k * v; } for (let i = 0; i < 50; i++) s += f([i, 2]); s`), true)
	ZZBaselineStepHook = nil
	if got != "2450" || n != 0 {
		t.Fatalf("got %q with %d reads handed off", got, n)
	}
}
