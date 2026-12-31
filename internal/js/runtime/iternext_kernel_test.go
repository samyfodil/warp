//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestIterNextKernel: a sync for-of's step of a built-in iterator in machine code (handIterNext) gives
// what the bytecode tier gives, and node: Map entries, keys and values and Set values and entries steps
// past tombstones, through deletes, appends and a clear during the loop, two iterators of one Map, an
// exhausted iterator iterated again, a fresh pair of Array.prototype per entries step through many
// collections; an array iterator's values over packed, holey, double and object arrays, a loop that
// grows or shrinks its array, a typed array, keys and entries iterators; a patched next, another
// brand's next and a plain object as the iterator, whose JavaScript next is called (no arguments, the
// iterator its this, a bound one too, a primitive result the following test's TypeError, a throw
// propagating unclosed), a generator's handing off. The `want` is what node v26.0.0 prints. A step
// counted may also be the one whose pair's bump finds the allocation buffer's refill batch used up
// (labRefill's miss is Go's), wherever earlier allocations leave that edge.
func TestIterNextKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		steps           int
	}{
		{"map and set", `var out = ""; function f(n) { const m = new Map(), s = new Set(); for (let i = 0; i < n; i++) { m.set("k" + i, i); s.add(i * 2); }
			m.delete("k1"); s.delete(2); let r = "";
			for (const [k, v] of m) { try { r += k + "=" + v + ","; } catch (e) {} }
			for (const k of m.keys()) r += k; for (const v of m.values()) r += v; for (const x of s) r += "s" + x; for (const [a, b] of s.entries()) r += a + b;
			let p = []; for (const e of m) p.push(e); r += "|" + p.length + (p.length > 1 && p[0] !== p[1]) + (p.length > 0 && Object.getPrototypeOf(p[0]) === Array.prototype && Array.isArray(p[0]));
			return r; } for (let n = 0; n < 8; n++) out += f(n) + ";";`, "|0falsefalse;k0=0,k00s00|1falsetrue;k0=0,k00s00|1falsetrue;k0=0,k2=2,k0k202s0s408|2truetrue;k0=0,k2=2,k3=3,k0k2k3023s0s4s60812|3truetrue;k0=0,k2=2,k3=3,k4=4,k0k2k3k40234s0s4s6s8081216|4truetrue;k0=0,k2=2,k3=3,k4=4,k5=5,k0k2k3k4k502345s0s4s6s8s1008121620|5truetrue;k0=0,k2=2,k3=3,k4=4,k5=5,k6=6,k0k2k3k4k5k6023456s0s4s6s8s10s120812162024|6truetrue;", 2},
		{"mutation during the loop", `var out = ""; function f() { const m = new Map([[1, "a"], [2, "b"], [3, "c"]]); let r = "";
			for (const [k, v] of m) { r += k + v; if (k === 1) { m.delete(2); m.set(4, "d"); } }
			const s = new Set([1, 2, 3]); for (const x of s) { r += x; if (x === 2) s.clear(); }
			const t = new Set([1]); let n = 0; for (const x of t) { if (n++ < 5) t.add(x + 1); r += x; }
			return r; } for (let i = 0; i < 3; i++) out += f() + ";";`, "1a3c4d12123456;1a3c4d12123456;1a3c4d12123456;", 1},
		{"two iterators and an exhausted one", `var out = ""; function f() { const m = new Map([["a", 1], ["b", 2]]); let r = "";
			for (const [k] of m) for (const [k2, v2] of m) r += k + k2 + v2;
			const it = m.values(); for (const v of it) r += v; for (const v of it) r += "again" + v; r += it.next().done;
			const e = new Map(); for (const x of e) r += "never"; return r; } for (let i = 0; i < 3; i++) out += f() + ";";`, "aa1ab2ba1bb212true;aa1ab2ba1bb212true;aa1ab2ba1bb212true;", 1},
		{"arrays", `var out = ""; function f() { let r = ""; const packed = [1, 2, 3], holey = [1, , 3], dbl = [1.5, 2.5], objs = [{a: 1}, "s", null, undefined];
			for (const x of packed) { try { r += x; } catch (e) {} } for (const x of holey) { try { r += x; } catch (e) {} }
			for (const x of dbl) { try { r += x; } catch (e) {} } for (const x of objs) { try { r += typeof x; } catch (e) {} }
			const grow = [1]; for (const x of grow) { try { if (x < 4) grow.push(x + 1); r += x; } catch (e) {} }
			const shrink = [1, 2, 3, 4]; for (const x of shrink) { try { shrink.length = 2; r += x; } catch (e) {} }
			for (const x of new Uint8Array([7, 8])) { try { r += x; } catch (e) {} }
			for (const x of packed.keys()) { try { r += "k" + x; } catch (e) {} } for (const [i, x] of packed.entries()) { try { r += i + "" + x; } catch (e) {} }
			const it = packed.values(); for (const x of it) { try { r += x; } catch (e) {} } for (const x of it) r += "again";
			return r; } for (let i = 0; i < 3; i++) out += f() + ";";`, "1231undefined31.52.5objectstringobjectundefined12341278k0k1k2011223123;1231undefined31.52.5objectstringobjectundefined12341278k0k1k2011223123;1231undefined31.52.5objectstringobjectundefined12341278k0k1k2011223123;", 40},
		{"handed off", `var out = ""; function f() { let r = ""; const m = new Map([[1, 2]]);
			const it = m.entries(); it.next = function () { return {done: r.length > 6, value: [r.length, 0]}; }; for (const [k] of it) r += k;
			const si = new Set([5]).values(); si.next = m.entries().next; try { for (const x of si) r += x; } catch (e) { r += e.constructor.name; }
			const plain = {i: 0, next() { return {done: this.i > 2, value: this.i++}; }, [Symbol.iterator]() { return this; }}; for (const x of plain) r += x;
			const fake = Object.create(Object.getPrototypeOf(m.entries())); try { for (const x of {[Symbol.iterator]() { return fake; }}) r += x; } catch (e) { r += e.constructor.name; }
			return r; } for (let i = 0; i < 3; i++) out += f() + ";";`, "0123456TypeError012TypeError;0123456TypeError012TypeError;0123456TypeError012TypeError;", 45},
		{"javascript next", `var out = ""; function f() { let r = ""; const it = {i: 0, next() { return {done: this.i >= 3, value: this.i++}; }, [Symbol.iterator]() { return this; }};
			for (const v of it) r += v; const argc = {[Symbol.iterator]() { return {next(...a) { return {done: true, value: a.length}; }}; }}; for (const v of argc) r += "never";
			const g = (function* () { yield "g1"; yield "g2"; })(); for (const v of g) r += v;
			const bad = (x) => ({[Symbol.iterator]() { return {next() { return x; }}; }}); for (const x of [5, null, undefined, "s"]) { try { for (const v of bad(x)) r += v; } catch (e) { r += e.constructor.name; } }
			let closed = 0; const thrower = {[Symbol.iterator]() { return {next() { throw new Error("t"); }, return() { closed++; return {}; }}; }}; try { for (const v of thrower) r += v; } catch (e) { r += e.message + closed; }
			const bnext = {[Symbol.iterator]() { let n = 0; return {next: function () { return {done: n > 1, value: this.tag + n++}; }.bind({tag: "b"})}; }}; for (const v of bnext) r += v;
			return r; } for (let i = 0; i < 3; i++) out += f() + ";";`,
			"012g1g2TypeErrorTypeErrorTypeErrorTypeErrort0b0b1;012g1g2TypeErrorTypeErrorTypeErrorTypeErrort0b0b1;012g1g2TypeErrorTypeErrorTypeErrorTypeErrort0b0b1;", 9},
		{"many pairs", `var out = 0; function f() { const m = new Map(); for (let i = 0; i < 500; i++) m.set(i, {i}); let s = 0, l = [];
			for (const [k, v] of m) { s += k + v.i; if (k % 50 === 0) l.push([k, v]); } return s + l.length; }
			for (let i = 0; i < 40; i++) out += f();`, "9980400", 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpIterNext {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if n > c.steps && boundsHold() {
				t.Fatalf("%d steps handed off, want at most %d", n, c.steps)
			}
		})
	}
}
