package runtime

import "testing"

// TestForInSkipsInternalSlots: for-in must agree with Object.keys about which own string keys exist,
// even when a VM internal slot and an ordinary property share one interned name ref.
//
//	var r = new WeakRef({});
//	r["\u0000WeakRefTarget"] = "v";   // an ordinary own property (the slot is untouched)
//	for (var k in r) …                // must visit it — Object.keys(r) already did
//
// 14.7.5.9 EnumerateObjectProperties yields every own enumerable STRING-keyed property; an
// internal slot is not a property (9.1/10.1) and neither yields nor SHADOWS anything. warp
// stores its slots as PropPrivate entries under ordinary interned names, and an ordinary [[Set]]
// of a slot's name appends a SECOND, ordinary entry under the same ref. enumKeys dedups by name
// ref and considerRef marks a ref SHADOWED even when the entry is non-enumerable, so a slot
// (stamped first, never enumerable) would consume the ref and drop the ordinary property.
// enumKeys skips private entries before considerRef: the property is enumerated, and an
// inherited property of that name is not shadowed by a slot that owns no key.
//
// Every row was run against node 24.4 and bun 1.3.13 through the differential harness on all three
// tiers; all three engines agree on every value.
func TestForInSkipsInternalSlots(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the regression: for-in disagreed with every other own-key enumerator ──────────────
		{"weakref_forin_agrees_with_keys",
			`var K = "\u0000WeakRefTarget"; var r = new WeakRef({}); r[K] = "v"; var forin = 0; for (var k in r) forin++;` +
				` "forin=" + forin + ",keys=" + Object.keys(r).length + ",names=" + Object.getOwnPropertyNames(r).length` +
				` + ",assign=" + Object.keys(Object.assign({}, r)).length + ",spread=" + Object.keys({...r}).length` +
				` + ",json=" + JSON.stringify(r).length;`,
			"forin=1,keys=1,names=1,assign=1,spread=1,json=27"},
		// The live Map/Set iterator slot names: the slot is installed first, the property second, and
		// the property must survive.
		{"map_iterator_slot_then_property",
			`var it = new Map([[1, 1]]).entries(); it["\u0000MapIterator.map"] = "v"; it.z = 1;` +
				` var a = []; for (var k in it) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(it).length + ",v=" + it.next().value[0];`,
			"forin=SLOT-z,names=2,v=1"},
		{"set_iterator_slot_then_property",
			`var it = new Set([5]).values(); it["\u0000SetIterator.setData"] = "v"; it.z = 1;` +
				` var a = []; for (var k in it) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(it).length + ",v=" + it.next().value;`,
			"forin=SLOT-z,names=2,v=5"},
		{"string_iterator_two_slots",
			`var it = "ab"[Symbol.iterator](); it["\u0000StringIterator.string"] = "v";` +
				` it["\u0000StringIterator.index"] = "w"; it.z = 1;` +
				` var a = []; for (var k in it) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(it).length + ",next=" + it.next().value;`,
			"forin=SLOT-SLOT-z,names=3,next=a"},
		// Past propHashThreshold the walk goes through the hash-indexed chain: 40 ordinary properties
		// plus the one under the array iterator's slot name.
		{"array_iterator_hash_indexed",
			`var it = [1, 2, 3][Symbol.iterator](); it["\u0000ArrayIterator.array"] = "v";` +
				` for (var i = 0; i < 40; i++) { it["p" + i] = i; } var forin = 0; for (var k in it) forin++;` +
				` "forin=" + forin + ",names=" + Object.getOwnPropertyNames(it).length + ",first=" + it.next().value;`,
			"forin=41,names=41,first=1"},
		// A slot owns no key, so it cannot shadow an INHERITED property of that name either.
		{"slot_does_not_shadow_prototype",
			`var K = "\u0000WeakRefTarget"; var base = {}; base[K] = "inh"; Object.setPrototypeOf(WeakRef.prototype, base);` +
				` var r = new WeakRef({}); var a = []; for (var k in r) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",deref=" + (typeof r.deref()) + ",get=" + r[K];`,
			"forin=SLOT,deref=object,get=inh"},
		// A Proxy takes [[OwnPropertyKeys]] (which already filtered) and re-asks at the visit; the
		// target's slot must stay invisible through both.
		{"proxy_over_a_slot_owner",
			`var r = new WeakRef({}); r["\u0000WeakRefTarget"] = "v"; r.z = 1; var p = new Proxy(r, { });` +
				` var a = []; for (var k in p) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(p).length;`,
			"forin=SLOT-z,names=2"},
		// The lowered for-in on a hot monomorphic shape: 300 fresh receivers, 2 keys each.
		{"hot_forin_over_fresh_receivers",
			`function count(o) { var n = 0; for (var k in o) n++; return n; } var total = 0;` +
				` for (var i = 0; i < 300; i++) { var r = new WeakRef({}); r["\u0000WeakRefTarget"] = "v";` +
				` r["q" + (i % 3)] = 1; total += count(r); } "total=" + total;`,
			"total=600"},

		// ── negatives: the shadowing and the skipping the fix must NOT change ─────────────────
		// An ORDINARY non-enumerable own property still shadows an enumerable inherited one — the fix
		// keys on PropPrivate, never on "non-enumerable".
		{"ordinary_nonenumerable_still_shadows",
			`var K = "\u0000WeakRefTarget"; var base = {}; base[K] = "inh"; Object.setPrototypeOf(WeakRef.prototype, base);` +
				` var r = new WeakRef({});` +
				` Object.defineProperty(r, K, { value: 1, enumerable: false, configurable: true, writable: true });` +
				` var a = []; for (var k in r) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",deref=" + (typeof r.deref()) + ",get=" + r[K];`,
			"forin=,deref=object,get=1"},
		// A class `#x` field is a private element in the same storage and is never enumerated.
		{"private_field_is_never_enumerated",
			`class C { #x = 1; static r(o) { return #x in o; } } var c = new C(); c.z = 1;` +
				` var a = []; for (var k in c) a.push(k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(c).join("-") + ",has=" + C.r(c);`,
			"forin=z,names=z,has=true"},
		// Deleting a key mid-loop still skips it (forInAlive), and the slot's owner survives.
		{"delete_during_the_walk",
			`var r = new WeakRef({}); var K = "\u0000WeakRefTarget"; r[K] = "v"; r.z = 1; var a = [];` +
				` for (var k in r) { a.push(k.charCodeAt(0) === 0 ? "SLOT" : k); if (a.length === 1) delete r.z; }` +
				` "forin=" + a.join("-") + ",deref=" + (typeof r.deref()) + ",names=" + Object.getOwnPropertyNames(r).length;`,
			"forin=SLOT,deref=object,names=1"},
		// A FinalizationRegistry stamps two slots; neither is a key, and both ordinary properties show.
		{"finalization_registry_slots",
			`var f = new FinalizationRegistry(function () { }); f["\u0000FinRegCells"] = 1; f.z = 2;` +
				` var a = []; for (var k in f) a.push(k.charCodeAt(0) === 0 ? "SLOT" : k);` +
				` "forin=" + a.join("-") + ",names=" + Object.getOwnPropertyNames(f).length;`,
			"forin=SLOT-z,names=2"},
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
