package runtime

import "testing"

// Object.assign from an ordinary source reads each key's own entry for its enumerability instead of
// a descriptor object, still live per key: key order, symbols, a getter deleting or hiding a later
// key, a getter adding one, target setters, non-enumerable keys, a lazy data property, and the
// exotic sources the general path keeps, match node.
func TestObjectAssignPlainSource(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"order and symbols", `(function () {
			const s = Symbol("s");
			const src = { b: 1, 2: "two", a: 2, [s]: 3, 1: "one" };
			const o = Object.assign({}, src);
			return Object.keys(o).join(",") + ";" + o[s];
		})()`, "1,2,b,a;3"},
		{"getter deletes later", `(function () {
			const src = { get a() { delete this.b; return 1; }, b: 2, c: 3 };
			return JSON.stringify(Object.assign({}, src));
		})()`, `{"a":1,"c":3}`},
		{"getter hides later", `(function () {
			const src = { get a() { Object.defineProperty(this, "b", { enumerable: false }); return 1; }, b: 2, c: 3 };
			return JSON.stringify(Object.assign({}, src));
		})()`, `{"a":1,"c":3}`},
		{"getter adds key", `(function () {
			const src = { get a() { this.z = 9; return 1; }, b: 2 };
			const o = Object.assign({}, src);
			return JSON.stringify(o) + ";" + ("z" in o);
		})()`, `{"a":1,"b":2};false`},
		{"target setter", `(function () {
			const seen = [];
			const t = { set a(v) { seen.push("a=" + v); }, set b(v) { seen.push("b=" + v); } };
			Object.assign(t, { a: 1, b: 2 }, { a: 3 });
			return seen.join(",");
		})()`, "a=1,b=2,a=3"},
		{"non-enumerable", `(function () {
			const src = Object.create({ inherited: 1 }, { hidden: { value: 1, enumerable: false }, shown: { value: 2, enumerable: true } });
			return JSON.stringify(Object.assign({}, src));
		})()`, `{"shown":2}`},
		{"setter mutates source", `(function () {
			const src = { a: 1, b: 2, c: 3 };
			const t = { set a(v) { delete src.c; src.d = 4; } };
			Object.assign(t, src);
			return Object.keys(t).join(",");
		})()`, "a,b"},
		{"exotic sources", `(function () {
			const o = Object.assign({}, "ab", [7, 8], new Proxy({ p: 1 }, {}), null, undefined, 5);
			return JSON.stringify(o);
		})()`, `{"0":7,"1":8,"p":1}`},
		{"function source", `(function () {
			function f() {} f.x = 1;
			return JSON.stringify(Object.assign({}, f));
		})()`, `{"x":1}`},
		{"hot", `(function () {
			let n = 0;
			for (let i = 0; i < 500; i++) n += Object.assign({ base: 1 }, { a: i, b: 1 }, { c: 2 }).a;
			return n;
		})()`, "124750"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
