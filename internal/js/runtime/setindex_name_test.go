//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSetIndexNameKeys: `obj[name] = v` with a string key in machine code writes what the bytecode tier
// writes: an existing property overwritten, a new one appended (in key order), a key not interned, a
// leading digit, a canonical numeric string, "length" (a typed array's shadowed getter) and "return" (an
// iterator prototype's, which for-of closes through) left to the bytecode tier where they would append, a setter or a non-writable property on the chain, a frozen object, an array's named
// property and its length, a proxy's trap, a typed array's numeric key and a function's prototype. A
// copy loop over interned keys hands nothing off.
func TestSetIndexNameKeys(t *testing.T) {
	p := compileProgram(t, `var out = [], log = [];
		function set(o, k, v) { o[k] = v; return o; }
		function keys(o) { return Object.keys(o).map(k => k + "=" + String(o[k])).join(","); }
		for (let i = 0; i < 3; i++) {
			const o = {a: 1};
			set(o, "a", 2); set(o, "b", 3); set(o, "x" + i, i); set(o, "1x", 4); set(o, "01", 5); set(o, "-0", 6); set(o, "NaN", 7);
			set(o, "length", 8); set(o, "return", 9); set(o, "rabbit", 10); set(o, "", 11);
			const ro = Object.create(Object.defineProperty({}, "c", {value: 1, writable: false}));
			set(ro, "c", 2); const so = Object.create({set s(v) { log.push("s" + v); }}); set(so, "s", i);
			const fr = Object.freeze({f: 1}); set(fr, "f", 2); set(fr, "g", 3);
			const arr = [1, 2]; set(arr, "name", "n"); set(arr, "length", 1);
			const px = new Proxy({}, {set(t, k, v) { log.push(typeof k + k); t[k] = v; return true; }}); set(px, "p", 1);
			const ta = new Uint8Array(2); set(ta, "-0", 9); set(ta, "q", 1);
			function fn() {} set(fn, "prototype", {z: 1}); set(fn, "name2", 2);
			out.push(keys(o), String(ro.c), so.s, keys(fr), arr.length + arr.name, keys(px), ta.q + ":" + ta["-0"], fn.prototype.z + "" + fn.name2);
		}
		out = out.join("|") + "#" + log.join();`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
	// Each watched append in a fresh realm, so that no latch an earlier one set hides a missed one, on a
	// builtin prototype a first write has put in the remembered set (which a store into it needs).
	for _, src := range []string{
		`var log = []; function set(o, k, v) { o[k] = v; } const P = Object.getPrototypeOf([][Symbol.iterator]()); set(P, "zz", 1);
			set(P, "return", function () { log.push("closed"); return {}; }); for (const x of [1, 2]) break; log.join()`,
		`var log = []; function set(o, k, v) { o[k] = v; } const P = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())); set(P, "zz", 1);
			set(P, "return", function () { log.push("closed"); return {}; }); for (const x of [1, 2]) break; log.join()`,
		`function set(o, k, v) { o[k] = v; } const P = Uint8Array.prototype; set(P, "zz", 1); set(P, "length", 7); new Uint8Array(4).length`,
	} {
		p := compileProgram(t, src)
		if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
			t.Fatalf("native %q, bytecode %q: %s", got, want, src)
		}
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpSetIndex {
			n++
		}
	}
	got := runGetPropProgram(t, compileProgram(t, `var src = {a: 1, b: 2, c: 3, d: 4}, s = 0;
		function copy(src) { const dst = {}; for (const k of Object.keys(src)) dst[k] = src[k]; return dst; }
		for (let i = 0; i < 20; i++) { const d = copy(src); s += d.a + d.d; } s`), true)
	ZZBaselineStepHook = nil
	if got != "100" || n != 0 {
		t.Fatalf("got %q with %d writes handed off", got, n)
	}
}
