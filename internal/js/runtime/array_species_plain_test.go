package runtime

import "testing"

// ArraySpeciesCreate answers a plain array without reading constructor or @@species when only data
// says so (plainArraySpecies); every way of changing the answer still takes the general path, and
// the results match node.
func TestArraySpeciesPlain(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"plain", `(function () {
			const a = [1, 2, 3, 4];
			const r = [a.splice(1, 2), a.slice(0), a.map(x => x * 2), a.filter(x => x > 1), a.concat([5]), [[1], [2]].flat()];
			return r.map(x => Array.isArray(x) + ":" + Object.getPrototypeOf(x).constructor.name + ":" + x.join(",")).join(";");
		})()`, "true:Array:2,3;true:Array:1,4;true:Array:2,8;true:Array:4;true:Array:1,4,5;true:Array:1,2"},
		{"subclass", `(function () {
			class A extends Array {}
			const a = A.from([1, 2, 3]);
			return [a.splice(0, 1), a.slice(0), a.map(x => x), a.filter(Boolean)].map(x => x instanceof A).join(",");
		})()`, "true,true,true,true"},
		{"own constructor", `(function () {
			function C(n) { this.n = n; }
			C[Symbol.species] = C;
			const a = [1, 2];
			a.constructor = C;
			const r = a.slice(0);
			return (r instanceof C) + ":" + r[0];
		})()`, "true:1"},
		{"prototype constructor", `(function () {
			const saved = Array.prototype.constructor;
			let seen = 0;
			function C(n) { seen++; return []; }
			C[Symbol.species] = C;
			Array.prototype.constructor = C;
			[1, 2].map(x => x);
			Array.prototype.constructor = saved;
			[1, 2].map(x => x);
			return seen;
		})()`, "1"},
		{"species getter", `(function () {
			const d = Object.getOwnPropertyDescriptor(Array, Symbol.species);
			let reads = 0;
			Object.defineProperty(Array, Symbol.species, { configurable: true, get() { reads++; return undefined; } });
			const r = [1, 2, 3].splice(0, 1);
			Object.defineProperty(Array, Symbol.species, d);
			[1, 2, 3].splice(0, 1);
			return reads + ":" + r.join(",");
		})()`, "1:1"},
		{"species null", `(function () {
			const d = Object.getOwnPropertyDescriptor(Array, Symbol.species);
			Object.defineProperty(Array, Symbol.species, { configurable: true, value: null });
			const r = [1, 2].filter(Boolean);
			Object.defineProperty(Array, Symbol.species, d);
			return Array.isArray(r) + ":" + r.length;
		})()`, "true:2"},
		{"species non-constructor", `(function () {
			const d = Object.getOwnPropertyDescriptor(Array, Symbol.species);
			Object.defineProperty(Array, Symbol.species, { configurable: true, value: 1 });
			let e = "none";
			try { [1].slice(0); } catch (x) { e = x.constructor.name; }
			Object.defineProperty(Array, Symbol.species, d);
			return e;
		})()`, "TypeError"},
		{"constructor accessor", `(function () {
			const d = Object.getOwnPropertyDescriptor(Array.prototype, "constructor");
			let reads = 0;
			Object.defineProperty(Array.prototype, "constructor", { configurable: true, get() { reads++; return Array; } });
			[1, 2].slice(0);
			Object.defineProperty(Array.prototype, "constructor", d);
			[1, 2].slice(0);
			return reads;
		})()`, "1"},
		{"null prototype array", `(function () {
			const a = [1, 2];
			Object.setPrototypeOf(a, null);
			return Array.prototype.slice.call(a, 0).join(",");
		})()`, "1,2"},
		{"hot splice", `(function () {
			let n = 0;
			const a = [];
			for (let i = 0; i < 2000; i++) { a.push(i, i + 1); n += a.splice(0, 1)[0]; }
			return n + ":" + a.length;
		})()`, "1000000:2000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
