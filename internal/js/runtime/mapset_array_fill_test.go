package runtime

import "testing"

// new Map(array) and new Set(array) read a genuine array with the intrinsic iteration directly, with
// no iterator object: the results, and every observable step (holes and accessors read through
// [[Get]], an entry getter growing or shrinking the source, a throw, a patched protocol, a subclass
// adder), match node.
func TestCollectionFillArray(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"map pairs", `[...new Map([[1, "a"], ["k", 2], [1, "b"]])].join(";")`, "1,b;k,2"},
		{"map short entry", `[...new Map([[1], [], [2, 3, 4]])].map(e => e[0] + ":" + e[1]).join(";")`, "1:undefined;undefined:undefined;2:3"},
		{"map minus zero", `(function () { const m = new Map([[-0, 1]]); return Object.is([...m.keys()][0], 0); })()`, "true"},
		{"map object entry", `[...new Map([{0: "x", 1: "y"}, new String("ab")])].join(";")`, "x,y;a,b"},
		{"map non-object entry", `(function () { try { new Map([[1, 2], 3]); } catch (e) { return e instanceof TypeError; } return "no throw"; })()`, "true"},
		{"map entry getter grows source", `(function () {
			const src = [];
			const e = [1, 1];
			Object.defineProperty(e, 1, { get() { if (src.length < 4) src.push([src.length + 1, 0]); return 9; } });
			src.push(e);
			return [...new Map(src)].join(";");
		})()`, "1,9;2,0"},
		{"map entry getter shrinks source", `(function () {
			const src = [[1, 1], [2, 2], [3, 3]];
			Object.defineProperty(src[0], 0, { get() { src.length = 1; return 7; } });
			return [...new Map(src)].join(";");
		})()`, "7,1"},
		{"map entry getter throws", `(function () {
			const e = [];
			Object.defineProperty(e, 0, { get() { throw new Error("boom"); } });
			try { new Map([e]); } catch (x) { return x.message; }
			return "no throw";
		})()`, "boom"},
		{"set holes", `(function () { const a = [1, , 3]; Array.prototype[1] = "p"; const s = [...new Set(a)].join(","); delete Array.prototype[1]; return s; })()`, "1,p,3"},
		{"set accessor element", `(function () { const a = [1, 2]; Object.defineProperty(a, 1, { get() { return "g"; } }); return [...new Set(a)].join(","); })()`, "1,g"},
		{"set dedupes", `new Set([1, 1, "1", NaN, NaN, 0, -0]).size`, "4"},
		{"set from sparse", `(function () { const a = []; a[5] = 1; return [...new Set(a)].join("|"); })()`, "|1"},
		{"patched next", `(function () {
			const ai = Object.getPrototypeOf([][Symbol.iterator]());
			const next = ai.next;
			let n = 0;
			ai.next = function () { n++; return next.call(this); };
			new Set([1, 2]);
			ai.next = next;
			return n;
		})()`, "3"},
		{"own iterator", `(function () { const a = [1, 2]; a[Symbol.iterator] = function* () { yield 5; }; return [...new Set(a)].join(","); })()`, "5"},
		{"subclass adder", `(function () {
			const seen = [];
			class S extends Set { add(v) { seen.push(v); return super.add(v); } }
			new S([1, 2]);
			class M extends Map { set(k, v) { seen.push(k + "=" + v); return super.set(k, v); } }
			new M([[3, 4]]);
			return seen.join(",");
		})()`, "1,2,3=4"},
		{"patched prototype adder", `(function () {
			const add = Set.prototype.add;
			let n = 0;
			Set.prototype.add = function (v) { n++; return add.call(this, v); };
			new Set([1, 2, 3]);
			Set.prototype.add = add;
			return n;
		})()`, "3"},
		{"array subclass", `(function () { class A extends Array {} const a = A.from([[1, 2]]); return new Map(a).get(1); })()`, "2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, c.src)
			if bc != c.want || nat != c.want {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, c.want)
			}
		})
	}
}
