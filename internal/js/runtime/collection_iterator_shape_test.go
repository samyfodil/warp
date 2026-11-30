package runtime

import "testing"

// TestCollectionIteratorShape: %MapIteratorPrototype% and %SetIteratorPrototype% must be two distinct
// brands with exactly two own properties each (mapset.go).
//
//		Object.getPrototypeOf(new Map().entries()).next.call(new Set([1]).values())  // TypeError
//		Object.getPrototypeOf(new Map().entries()).hasOwnProperty(Symbol.iterator)   // false
//
//	 1. Brand split. 24.1.5.1 %MapIteratorPrototype%.next requires [[Map]], [[MapNextIndex]] and
//	    [[MapIterationKind]]; 24.2.6.1 requires the [[SetData]] triple. Each brand has its own slot
//	    names (mapIterSlots / setIterSlots) and entry point (mapIteratorNext / setIteratorNext), which
//	    is the RequireInternalSlot: a foreign receiver does not carry those slots.
//
//	 2. No own @@iterator. 24.1.5 / 24.2.6 give each prototype exactly `next` and @@toStringTag;
//	    @@iterator is inherited from %Iterator.prototype% (installIteratorHelpers reparents both), so a
//	    patched Iterator.prototype[Symbol.iterator] must fire for `for (v of map.entries())`.
//
// All three of node, bun and the expected values agree on every row.
func TestCollectionIteratorShape(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── 1. the brand check distinguishes a Map Iterator from a Set Iterator ───────────────
		// Order: map-next on a Map iterator, on a Set iterator, set-next on a Set iterator, on a Map
		// iterator, then four receivers that carry no collection-iterator slots at all.
		{"cross_brand_next",
			`var mp = Object.getPrototypeOf(new Map().entries()); var sp = Object.getPrototypeOf(new Set().values());` +
				` function t(f, recv) { try { return "ok:" + JSON.stringify(f.call(recv).value); } catch (e) { return "threw:" + e.constructor.name; } }` +
				` var out = [];` +
				` out.push(t(mp.next, new Map([[1, 2]]).entries()));` +
				` out.push(t(mp.next, new Set([1]).values()));` +
				` out.push(t(sp.next, new Set([7]).values()));` +
				` out.push(t(sp.next, new Map([[1, 2]]).entries()));` +
				` out.push(t(mp.next, {}));` +
				` out.push(t(sp.next, []));` +
				` out.push(t(mp.next, [][Symbol.iterator]()));` +
				` out.push(t(mp.next, Object.create(mp)));` +
				` out.push("" + (mp === sp)); out.join("|");`,
			"ok:[1,2]|threw:TypeError|ok:7|threw:TypeError|threw:TypeError|threw:TypeError|threw:TypeError|threw:TypeError|false"},

		// ── 2. the prototypes' own-key shape and the inherited @@iterator ─────────────────────
		{"own_keys_and_inherited_iterator",
			`var mi = Object.getPrototypeOf(new Map().entries()); var si = Object.getPrototypeOf(new Set().values());` +
				` Reflect.ownKeys(mi).map(String).join(",") + "|" + Reflect.ownKeys(si).map(String).join(",") +` +
				` "|" + (mi[Symbol.iterator] === Iterator.prototype[Symbol.iterator]) +` +
				` "|" + (si[Symbol.iterator] === Iterator.prototype[Symbol.iterator]) +` +
				` "|" + (Object.getPrototypeOf(mi) === Iterator.prototype) +` +
				` "|" + (Object.getPrototypeOf(si) === Iterator.prototype);`,
			"next,Symbol(Symbol.toStringTag)|next,Symbol(Symbol.toStringTag)|true|true|true|true"},
		// The reason it is not cosmetic: GetIterator must route through the INHERITED @@iterator, so a
		// patch on Iterator.prototype is seen. Two hits — the for-of and the Array.from.
		{"patched_iterator_prototype",
			`var log = ""; var orig = Iterator.prototype[Symbol.iterator];` +
				` Iterator.prototype[Symbol.iterator] = function () { log += "P"; return orig.call(this); };` +
				` var m = new Map([[1, "a"], [2, "b"]]); var s = new Set([1, 2]); var n = 0;` +
				` for (var e of m.entries()) { n += e[0]; if (n > 100) break; }` +
				` var arr = Array.from(s.values()); log + ":n=" + n + ",arr=" + arr.join(",");`,
			"PP:n=3,arr=1,2"},

		// ── negative rows: everything the two prototypes actually do must be unchanged ────────
		{"iteration_products",
			`var m = new Map([[1, "a"], [2, "b"]]); var s = new Set([1, 2, 3]); var out = [];` +
				` out.push(Array.from(m.keys()).join(","));` +
				` out.push(Array.from(m.values()).join(","));` +
				` out.push(Array.from(m.entries()).map(function (e) { return e[0] + ":" + e[1]; }).join(","));` +
				` out.push(Array.from(m).map(function (e) { return e[0] + ":" + e[1]; }).join(","));` +
				` out.push(Array.from(s.keys()).join(","));` +
				` out.push(Array.from(s.values()).join(","));` +
				` out.push(Array.from(s.entries()).map(function (e) { return e[0] + "/" + e[1]; }).join(","));` +
				` out.push(Array.from(s).join(","));` +
				` out.push(Object.prototype.toString.call(m.entries()));` +
				` out.push(Object.prototype.toString.call(s.values()));` +
				` out.push("" + (m.keys().next === m.values().next));` +
				` out.push("" + (Object.getPrototypeOf(m.keys()) === Object.getPrototypeOf(m.entries())));` +
				` out.join("|");`,
			"1,2|a,b|1:a,2:b|1:a,2:b|1,2,3|1,2,3|1/1,2/2,3/3|1,2,3|[object Map Iterator]|[object Set Iterator]|true|true"},
		// Live-collection semantics: an iterator sees entries added after it was made, skips ones
		// deleted before it reaches them, and once exhausted stays done even if the collection grows.
		// (`next.length`/`.name` pin that the per-brand functions are still stamped like built-ins.)
		{"live_mutation_and_exhaustion",
			`var out = []; var m = new Map([[1, "a"]]); var it = m.entries(); m.set(2, "b");` +
				` var acc = "", n = 0; for (var r = it.next(); !r.done && n < 10; r = it.next(), n++) { acc += r.value[0] + r.value[1] + ";"; }` +
				` out.push(acc);` +
				` var s = new Set([1, 2, 3]); var si = s.values(); si.next(); s.delete(2);` +
				` var acc2 = "", k = 0; for (var r2 = si.next(); !r2.done && k < 10; r2 = si.next(), k++) { acc2 += r2.value + ";"; }` +
				` out.push(acc2);` +
				` var s2 = new Set([1]); var si2 = s2.values(); si2.next(); si2.next(); s2.add(5);` +
				` out.push("" + si2.next().done);` +
				` out.push("" + (Object.getPrototypeOf(m.keys()).next.length) + "," + Object.getPrototypeOf(m.keys()).next.name);` +
				` out.join("|");`,
			"1a;2b;|3;|true|0,next"},
		// The iterator-helper methods reach the products through %Iterator.prototype% — the reparenting
		// the @@iterator deletion relies on is still in place.
		{"iterator_helpers_reach_products",
			`var s = new Set([1, 2, 3, 4]); var m = new Map([[1, "a"], [2, "b"]]); var out = [];` +
				` out.push(Array.from(s.values().map(function (x) { return x * 2; })).join(","));` +
				` out.push(Array.from(m.keys().filter(function (x) { return x > 1; })).join(","));` +
				` out.push("" + s.values().take(2).toArray().join(","));` +
				` out.push("" + (s.values() instanceof Iterator)); out.join("|");`,
			"2,4,6,8|2|1,2|true"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
