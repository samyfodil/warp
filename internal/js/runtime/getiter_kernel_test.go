//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetIteratorKernel: GetIterator over an array in machine code (handGetIter) gives what the
// bytecode tier gives, and node: a for-of off the indexed path, destructuring, an iterator kept and
// stepped by hand, a patched %ArrayIteratorPrototype%.next and Array.prototype[@@iterator], an
// array with an own @@iterator, a subclass, a sparse array and a non-array, which hand off; Map and
// Set iterators, their own iterators, and the same with an own property, an own @@iterator on
// %MapIteratorPrototype% and a patched %Iterator.prototype%[@@iterator], which hand off. The
// `want` is what node v26.0.0 prints; gets bounds the GETITERATORs a case hands off (-1: unbounded).
func TestGetIteratorKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		gets            int
	}{
		{"arrays", `var out = ""; function f(i) { const a = [i, "x", {k: i}], b = [1.5, 2.5]; let s = "";
				for (const v of a) { try { s += typeof v; } catch (e) {} } for (const v of b) { try { s += v; } catch (e) {} }
				const [p, q] = a; const [m, ...rest] = b; s += p + q + m + rest.length;
				const it = a[Symbol.iterator](); s += it.next().value + it.next().value; return s; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"numberstringobject1.52.5299x1.51299x", 4},
		{"handed off", `var out = ""; class Sub extends Array {} function f() { let s = ""; const own = [1, 2]; own[Symbol.iterator] = function* () { yield "own"; };
				for (const v of own) { try { s += v; } catch (e) {} } const sub = Sub.from([3]); for (const v of sub) { try { s += v; } catch (e) {} }
				const sparse = []; sparse[1e6] = 1; let n = 0; for (const v of sparse.slice(1e6 - 1)) { try { n++; } catch (e) {} } s += n;
				for (const v of "ab") { try { s += v; } catch (e) {} } const AIP = Object.getPrototypeOf([][Symbol.iterator]()); const saved = AIP.next;
				AIP.next = function () { return {done: true}; }; for (const v of [9]) { try { s += v; } catch (e) {} } AIP.next = saved;
				const savedIt = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function* () { yield "p"; };
				for (const v of [8]) { try { s += v; } catch (e) {} } Array.prototype[Symbol.iterator] = savedIt; for (const v of [7]) { try { s += v; } catch (e) {} }
				return s; } for (var i = 0; i < 3; i++) out = f();`,
			"own32abp7", -1},
		{"collection iterators", `var out = ""; function f(i) { let r = ""; const m = new Map([[1, "a"], [2, "b"]]); const s = new Set(["x", i]);
				for (const k of m.keys()) r += k; for (const [k, v] of m.entries()) r += k + v; for (const v of m.values()) r += v;
				for (const v of s.values()) r += v; for (const [a, b] of s.entries()) r += a + b;
				const it = m.keys(); it.next(); for (const k of it) r += "+" + k;
				const e = new Map().keys(); for (const k of e) r += "never";
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"121a2babx299xx598+2", 0},
		{"collection iterators handed off", `var out = ""; function f(i) { let r = ""; const m = new Map([[1, "a"]]); const s = new Set([7]);
				const own = m.keys(); own.x = 1; for (const k of own) r += k;
				if (i === 250) { const MIP = Object.getPrototypeOf(m.keys()); MIP[Symbol.iterator] = function () { return [9][Symbol.iterator](); }; }
				if (i === 260) { const IP = Object.getPrototypeOf(Object.getPrototypeOf(s.values())); IP[Symbol.iterator] = function () { return ["p"][Symbol.iterator](); }; }
				for (const k of m.keys()) r += k; for (const v of s.values()) r += v;
				return r; }
			var acc = ""; for (var i = 0; i < 300; i++) { out = f(i); if (i === 249 || i === 250 || i === 260) acc += out + ";"; } out = acc + out;`,
			"117;197;99p;99p", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetIterator {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.gets >= 0 && n > c.gets && boundsHold() {
				t.Fatalf("%d GETITERATORs handed off, want at most %d", n, c.gets)
			}
		})
	}
}
