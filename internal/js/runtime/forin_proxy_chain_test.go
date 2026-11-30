package runtime

import "testing"

// TestForInWalksThroughProxies: for-in is EnumerateObjectProperties (14.7.5.10), and a Proxy is an
// ordinary station on the [[Prototype]] chain it walks — its [[OwnPropertyKeys]] answers for its own
// level, its [[GetPrototypeOf]] continues the walk, and its [[GetOwnProperty]] is consulted AT VISIT
// TIME, once per key, as the generator reaches it.
//
// enumKeys walks the chain with the Proxy-aware internal methods: a Proxy used as a prototype
// contributes its keys (a proxy cell owns no entries of its own),
//
//	function C() {}; C.prototype = new Proxy({m: 1}, {});
//	var o = new C(); o.own = 2; for (var k in o) …   // must be "own,m"
//
// and a Proxy SOURCE yields inherited keys too. Laziness: enumKeys takes only
// [[OwnPropertyKeys]] at a proxy level and forInVisit asks [[GetOwnProperty]] at the visit,
// letting the FIRST level that owns the key decide (present-and-enumerable -> yield;
// present-and-not -> skip WITHOUT unmasking the prototype's same-named key; absent -> fall
// through to the next level). A key deleted during the loop is skipped and the traps fire in
// spec order.
//
// The REGRESSION rows guard three shapes where an over-broad fix would be worse than the
// original: ordinary array/String/typed-array levels use forInOwnLevel, not hasOwnProp, and the
// enumMaxProxyLinks bound counts only PROXY levels.
// a_String_object_does_look_an_out_of_range_index_up_on_the_prototype catches the typed-array
// rule being over-applied.
//
// Every row checked against node 23.11 and bun 1.3.13; all three tiers run here.
func TestForInWalksThroughProxies(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the chain walk ──
		{"proxy_as_prototype_contributes_its_keys",
			`function C() {} C.prototype = new Proxy({m: 1}, {}); var o = new C(); o.own = 2;
			 var out = []; for (var k in o) out.push(k); out.join(",")`, "own,m"},
		{"proxy_source_walks_the_targets_prototype",
			`var t = {a: 1}; Object.setPrototypeOf(t, {inh: 2});
			 var out = []; for (var k in new Proxy(t, {})) out.push(k); out.join(",")`, "a,inh"},
		{"getPrototypeOf_trap_supplies_the_next_level",
			`var p = new Proxy({a: 1}, {getPrototypeOf: function () { return {fromTrap: 1} }});
			 var out = []; for (var k in p) out.push(k); out.join(",")`, "a,fromTrap"},
		{"proxy_behind_a_proxy",
			`var deep = new Proxy({d: 1}, {}); var mid = Object.create(deep); mid.m = 2;
			 var out = []; for (var k in new Proxy(mid, {})) out.push(k); out.join(",")`, "m,d"},
		// A getPrototypeOf trap can close a cycle the raw slot never could. The spec's generator recurses
		// per level, and node and bun both answer with a stack-overflow RangeError; enumMaxProxyLinks is
		// what stops warp hanging there instead.
		{"cyclic_getPrototypeOf_is_a_RangeError_not_a_hang",
			`var p; var out = []; p = new Proxy({a: 1}, {getPrototypeOf: function () { return p }});
			 try { for (var k in p) { out.push(k); if (out.length > 20) break } } catch (e) { out.push(e.constructor.name) }
			 out.join(",")`, "RangeError"},
		// REGRESSION (R3). The bound must count PROXY levels only: 12000 Object.create levels with no
		// Proxy anywhere must enumerate fine (node and bun agree). A cycle can only be closed by a link
		// a trap forged.
		{"a_deep_proxy_free_chain_is_not_a_RangeError",
			`var o = {}; for (var i = 0; i < 12000; i++) o = Object.create(o); o.leaf = 1;
			 var out = []; try { for (var k in o) out.push(k) } catch (e) { out.push("E:" + e.constructor.name) }
			 out.join(",")`, "leaf"},
		{"a_deep_ordinary_chain_ABOVE_a_proxy_is_not_a_RangeError",
			`var o = new Proxy({pk: 1}, {}); for (var i = 0; i < 10500; i++) o = Object.create(o); o.leaf = 1;
			 var out = []; try { for (var k in o) out.push(k) } catch (e) { out.push("E:" + e.constructor.name) }
			 out.join(",")`, "leaf,pk"},

		// ── the visit is lazy ──
		{"key_deleted_before_it_is_reached_is_skipped",
			`var t = {a: 1, b: 2}; var out = [];
			 for (var k in new Proxy(t, {})) { out.push(k); delete t.b } out.join(",")`, "a"},
		{"descriptor_trap_runs_at_the_visit_not_up_front",
			`var log = []; var p = new Proxy({a: 1, b: 2}, {
			   getOwnPropertyDescriptor: function (t, k) { log.push("desc:" + String(k)); return Reflect.getOwnPropertyDescriptor(t, k) },
			   ownKeys: function (t) { log.push("ownKeys"); return Reflect.ownKeys(t) }});
			 for (var k in p) log.push("visit:" + k); log.join(",")`,
			"ownKeys,desc:a,visit:a,desc:b,visit:b"},
		{"revoked_mid_loop_throws_at_the_next_visit",
			`var r = Proxy.revocable({a: 1, b: 2}, {}); var out = [];
			 try { for (var k in r.proxy) { out.push(k); r.revoke() } } catch (e) { out.push(e.constructor.name) }
			 out.join(",")`, "a,TypeError"},
		// [[OwnPropertyKeys]] is still snapshotted, so a key added mid-loop is not guaranteed to appear —
		// and does not, in any of the three engines.
		{"key_added_mid_loop_is_not_visited",
			`var t = {a: 1}; var out = [];
			 for (var k in new Proxy(t, {})) { out.push(k); t.zz = 9 } out.join(",")`, "a"},

		// ── shadowing is decided by the first level that OWNS the key ──
		{"own_key_shadows_the_prototypes_same_name",
			`var t = {s: "own"}; Object.setPrototypeOf(t, {s: "proto", u: "protoOnly"});
			 var out = []; for (var k in new Proxy(t, {})) out.push(k + "=" + t[k]); out.join(",")`,
			"s=own,u=protoOnly"},
		{"non_enumerable_own_key_shadows_without_being_yielded",
			`var t = {}; Object.setPrototypeOf(t, {k: "fromProto"});
			 Object.defineProperty(t, "k", {value: "own", enumerable: false, configurable: true});
			 var out = []; for (var k in new Proxy(t, {})) out.push(k); out.join(",") || "(empty)"`, "(empty)"},
		// The mirror image: ownKeys reports a key the descriptor trap then denies. That level does NOT
		// own it, so the prototype's same-named key is still reached.
		{"ownKeys_without_a_descriptor_does_not_shadow",
			`var t = {}; Object.setPrototypeOf(t, {ghost: "fromProto"});
			 var p = new Proxy(t, {ownKeys: function () { return ["ghost"] },
			                       getOwnPropertyDescriptor: function () { return undefined }});
			 var out = []; for (var k in p) out.push(k); out.join(",") || "(empty)"`, "ghost"},
		{"non_enumerable_own_key_is_not_yielded",
			`var t = {}; Object.defineProperty(t, "hidden", {value: 1, enumerable: false, configurable: true});
			 t.shown = 2; var out = []; for (var k in new Proxy(t, {})) out.push(k); out.join(",")`, "shown"},
		// REGRESSION (R1). The visit decided an ORDINARY level with own PRESENCE alone, on the theory
		// that enumKeys had already read that level's flags at snapshot time. A key that entered the
		// snapshot from a PROXY level breaks the theory: no ordinary level ever saw it. An Array's and a
		// String object's `length` are implicit own properties that live in the elements header / the
		// [[StringData]], not in the entry chain, so enumKeys does not even mark them shadowed — a proxy
		// naming `length` in its ownKeys trap had it yielded, non-enumerable and all. node and bun agree
		// with master against that.
		{"an_arrays_non_enumerable_length_is_not_yielded_from_a_proxy",
			`var a = [7]; Object.setPrototypeOf(a, new Proxy({}, {
			   ownKeys: function () { return ["length"] }, getOwnPropertyDescriptor: function () { return undefined }}));
			 var out = []; for (var k in a) out.push(k); out.join(",")`, "0"},
		{"a_dense_arrays_length_from_a_real_ownKeys_list_is_not_yielded",
			`var a = [1, 2, 3]; Object.setPrototypeOf(a, new Proxy({}, {
			   ownKeys: function () { return ["length", "2"] }, getOwnPropertyDescriptor: function () { return undefined }}));
			 var out = []; for (var k in a) out.push(k); out.join(",")`, "0,1,2"},
		{"a_String_objects_non_enumerable_length_is_not_yielded_from_a_proxy",
			`var s = new String("a"); Object.setPrototypeOf(s, new Proxy({}, {
			   ownKeys: function () { return ["length"] }, getOwnPropertyDescriptor: function () { return undefined }}));
			 var out = []; for (var k in s) out.push(k); out.join(",")`, "0"},
		// The same shadowing, with the `length` contributed by an ORDINARY level below the proxy: the
		// array's own non-enumerable `length` still wins over the mid-level's enumerable one.
		{"an_arrays_length_shadows_an_ordinary_levels_enumerable_length",
			`var a = [1]; var mid = {length: 42}; Object.setPrototypeOf(mid, new Proxy({q: 1}, {}));
			 Object.setPrototypeOf(a, mid);
			 var out = []; for (var k in a) out.push(k); out.join(",")`, "0,q"},
		// REGRESSION (R2). Integer-indexed exotic [[HasProperty]] (10.4.5.2) answers a canonical numeric
		// index at the typed array and NEVER consults its prototype, so an out-of-range index is dead
		// there. The visit walked straight past it and yielded the proxy's copy.
		{"a_typed_array_stops_an_out_of_range_index_from_a_proxy",
			`var ta = new Uint8Array(2); Object.setPrototypeOf(ta, new Proxy({"5": 1}, {}));
			 var out = []; for (var k in ta) out.push(k); out.join(",")`, "0,1"},
		{"a_typed_array_stops_it_even_beside_an_in_range_sibling",
			`var ta = new Uint8Array(2); Object.setPrototypeOf(ta, new Proxy({"1": 9, "5": 1}, {}));
			 var out = []; for (var k in ta) out.push(k); out.join(",")`, "0,1"},
		// The contrast that keeps the rule from being over-applied: a String object is NOT an
		// integer-indexed exotic, so an out-of-range index there does reach the prototype and is yielded
		// (node and bun both say 0,1,5).
		{"a_String_object_does_look_an_out_of_range_index_up_on_the_prototype",
			`var s = new String("ab"); Object.setPrototypeOf(s, new Proxy({"5": 1}, {}));
			 var out = []; for (var k in s) out.push(k); out.join(",")`, "0,1,5"},
		{"symbol_keys_are_not_enumerated",
			`var s = Symbol("s"); var t = {a: 1}; t[s] = 2;
			 var out = []; for (var k in new Proxy(t, {})) out.push(typeof k + ":" + String(k)); out.join(",")`,
			"string:a"},

		// ── ordering ──
		// A proxy level is the trap's list VERBATIM: the index-first reordering is
		// OrdinaryOwnPropertyKeys, which [[OwnPropertyKeys]] on a proxy bypasses. Sorting the level would
		// turn "b,1" into "1,b".
		{"ownKeys_trap_order_is_preserved_verbatim",
			`var t = {b: 1}; t[1] = "one";
			 var p = new Proxy(t, {ownKeys: function () { return ["b", "1"] }});
			 var out = []; for (var k in p) out.push(k); out.join(",")`, "b,1"},
		{"a_forwarding_proxy_inherits_the_targets_ordinary_order",
			`var t = {b: 1, a: 2}; t[2] = "two"; t[1] = "one";
			 var out = []; for (var k in new Proxy(t, {})) out.push(k); out.join(",")`, "1,2,b,a"},

		// ── NEGATIVE: no proxy in sight, nothing may change ──
		{"plain_prototype_chain",
			`var o = Object.create({p1: 1}); o.a = 1; o.b = 2;
			 var out = []; for (var k in o) out.push(k); out.join(",")`, "a,b,p1"},
		{"plain_delete_during_the_loop",
			`var o = {a: 1, b: 2}; var out = []; for (var k in o) { out.push(k); delete o.b } out.join(",")`, "a"},
		{"array_indices_then_names", `var a = [10, 20, 30]; a.x = 1;
			 var out = []; for (var k in a) out.push(k); out.join(",")`, "0,1,2,x"},
		{"typed_array_indices", `var out = []; for (var k in new Int8Array(3)) out.push(k); out.join(",")`, "0,1,2"},
		{"string_code_unit_indices", `var out = []; for (var k in "ab") out.push(k); out.join(",")`, "0,1"},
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
