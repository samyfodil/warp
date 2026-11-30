package runtime

import "testing"

// TestDefinePropertyCoercesTheKeyBeforeTheDescriptor pins the step order of Object.defineProperty
// (20.1.2.4): step 1 rejects a non-object O, step 2 is `Let key be ? ToPropertyKey(P)`, and only then
// does step 3 run `? ToPropertyDescriptor(Attributes)` — whose own step 1 is the "Attributes is not an
// Object" TypeError.
//
// Swapping the order is observable twice: the wrong error escapes (`Object.defineProperty({}, k, 1)` where
// k.toString throws a RangeError must surface the RangeError), and the key coercion's side effects are
// skipped even though the call throws either way. The sibling Reflect.defineProperty (28.1.3, same steps)
// is the negative control. The descriptor's object check lives in toDescFields (ToPropertyDescriptor's own
// first step) so it can only run after ToPropertyKey.
//
// Every row checked against node 23.11 and bun 1.3.13; all three tiers run here.
func TestDefinePropertyCoercesTheKeyBeforeTheDescriptor(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── The order, in every shape that can observe it ──
		// A throwing key beats a non-object Attributes: ToPropertyKey runs first, so its RangeError is
		// what escapes, not the descriptor's TypeError.
		{"throwing_key_wins_over_bad_descriptor",
			`var log = "";
			 var k = {toString: function () { log += "k"; throw new RangeError("k") }};
			 var caught = "";
			 try { Object.defineProperty({}, k, 1) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught`, "k;RangeError"},
		// Same through @@toPrimitive, with the hint the spec asks for (ToPropertyKey passes "string").
		{"throwing_symbol_toPrimitive_key_wins",
			`var log = "";
			 var k = {};
			 k[Symbol.toPrimitive] = function (h) { log += "p:" + h; throw new RangeError("p") };
			 var caught = "";
			 try { Object.defineProperty({}, k, undefined) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught`, "p:string;RangeError"},
		// A NON-throwing key must still be coerced before the descriptor is rejected.
		{"key_is_coerced_even_when_the_descriptor_is_rejected",
			`var log = "";
			 var k = {toString: function () { log += "k"; return "x" }};
			 var caught = "";
			 try { Object.defineProperty({}, k, 1) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught`, "k;TypeError"},
		// null is not an object either: still a TypeError.
		{"null_attributes_still_throws_a_TypeError_after_the_key",
			`var log = "";
			 var k = {toString: function () { log += "k"; return "z" }};
			 var caught = "";
			 try { Object.defineProperty({}, k, null) } catch (e) { caught = e.constructor.name + ":" + (e instanceof TypeError) }
			 log + ";" + caught`, "k;TypeError:true"},
		// Step 1 still comes FIRST: a non-object O throws before the key is touched, so the log stays empty.
		{"non_object_target_throws_before_the_key",
			`var log = "";
			 var k = {toString: function () { log += "k"; return "x" }};
			 var caught = "";
			 try { Object.defineProperty(1, k, {}) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught`, ";TypeError"},

		// ── NEGATIVE: the control, and the paths the reorder must not disturb ──
		// Reflect.defineProperty must keep the order.
		{"reflect_defineProperty_keeps_the_same_order",
			`var log = "";
			 var k = {toString: function () { log += "k"; throw new RangeError("k") }};
			 var caught = "";
			 try { Reflect.defineProperty({}, k, 1) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught`, "k;RangeError"},
		// A coerced key on a VALID descriptor installs under the coerced name.
		{"coerced_key_installs_under_its_string_form",
			`var log = "";
			 var k = {toString: function () { log += "k"; return "x" }};
			 var o = {};
			 Object.defineProperty(o, k, {value: 3, enumerable: true});
			 log + ";" + o.x + ";" + Object.keys(o).join(",")`, "k;3;x"},
		// A symbol key rides through ToPropertyKey untouched and still keys by identity.
		{"symbol_key_is_unchanged",
			`var s = Symbol("s");
			 var o = {};
			 Object.defineProperty(o, s, {value: 7, enumerable: true, configurable: true, writable: true});
			 String(o[s]) + ";" + Object.getOwnPropertySymbols(o).length`, "7;1"},
		// The plain "bad descriptor" diagnosis is unchanged for an ordinary string key.
		{"plain_key_with_a_primitive_descriptor_still_throws",
			`var caught = "";
			 try { Object.defineProperty({}, "x", 5) } catch (e) { caught = e.constructor.name }
			 caught`, "TypeError"},
		// ToPropertyDescriptor itself still reads through HasProperty + [[Get]] in spec order, and still
		// sees an inherited/accessor field.
		{"descriptor_fields_are_still_read_in_spec_order",
			`var log = "";
			 var d = new Proxy({}, {
			   has: function (t, k) { log += "h:" + String(k) + ";"; return k === "value" },
			   get: function (t, k) { log += "g:" + String(k) + ";"; return 42 }});
			 var o = {};
			 Object.defineProperty(o, "x", d);
			 log + "|" + o.x`,
			"h:enumerable;h:configurable;h:value;g:value;h:writable;h:get;h:set;|42"},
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

// TestDefinePropertiesConvertsEveryDescriptorBeforeAnyDefine pins ObjectDefineProperties (20.1.2.3.1):
// the COLLECT loop of step 4 does BOTH `Let descObj be ? Get(props, nextKey)` (4.b.i) and
// `Let desc be ? ToPropertyDescriptor(descObj)` (4.b.ii) per key; the DefinePropertyOrThrow sweep of
// step 5 only starts once every descriptor is a converted record. That is what keeps O untouched when
// any descriptor in Properties is invalid.
//
// Converting inside the apply loop would install "a" of `Object.defineProperties({}, {a: {value: 1}, b: 2})`
// and THEN throw on b (a half-mutated target), and would split the interleaved pass so per-key getters
// log ga,gb,va,vb instead of ga,va,gb,vb. A throwing accessor ON the properties object lands in the Get
// phase and is the control. Object.create(proto, props) shares this path (20.1.2.2 step 3).
//
// Every row checked against node 23.11 and bun 1.3.13; all three tiers run here.
func TestDefinePropertiesConvertsEveryDescriptorBeforeAnyDefine(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── The phase boundary: an invalid LATER descriptor leaves the target untouched ──
		// A primitive where a descriptor belongs: ToPropertyDescriptor's own object check.
		{"non_object_descriptor_leaves_the_target_empty",
			`var t = {};
			 var caught = "";
			 try { Object.defineProperties(t, {a: {value: 1}, b: 2}) } catch (e) { caught = e.constructor.name }
			 caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "TypeError;"},
		// A non-callable "get": ToPropertyDescriptor's coherence check, same phase.
		{"non_callable_get_leaves_the_target_empty",
			`var t = {};
			 var caught = "";
			 try { Object.defineProperties(t, {a: {value: 1}, b: {get: 1}}) } catch (e) { caught = e.constructor.name }
			 caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "TypeError;"},
		// Accessor and data fields together: the other coherence check.
		{"accessor_plus_data_leaves_the_target_empty",
			`var t = {};
			 var caught = "";
			 try { Object.defineProperties(t, {a: {value: 1}, b: {get: function () {}, value: 2}}) } catch (e) { caught = e.constructor.name }
			 caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "TypeError;"},
		// A throwing FIELD getter inside the second descriptor — the conversion runs user code, and it
		// runs it before any define.
		{"throwing_descriptor_field_getter_leaves_the_target_empty",
			`var log = "";
			 var b = {};
			 Object.defineProperty(b, "value", {enumerable: true, get: function () { log += "bv"; throw new RangeError("bv") }});
			 var t = {};
			 var caught = "";
			 try { Object.defineProperties(t, {a: {value: 1}, b: b}) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "bv;RangeError;"},
		// ── The collect loop interleaves Get and convert, per key ──
		// The properties object's own accessors log the Get; the returned descriptors' "value" accessors
		// log the conversion. Batching the Gets separately reorders these into ga,gb,va,vb.
		{"get_and_convert_interleave_per_key",
			`var log = "";
			 var props = {};
			 Object.defineProperty(props, "a", {enumerable: true, get: function () { log += "ga;"; return {get value() { log += "va;"; return 1 }} }});
			 Object.defineProperty(props, "b", {enumerable: true, get: function () { log += "gb;"; return {get value() { log += "vb;"; return 2 }} }});
			 var t = {};
			 Object.defineProperties(t, props);
			 log + "|" + t.a + "," + t.b`, "ga;va;gb;vb;|1,2"},
		// Both Gets happen before the second descriptor is rejected, because the rejection is in the
		// conversion of b, which the collect loop reaches only after Getting b.
		{"both_gets_run_before_the_second_conversion_throws",
			`var log = "";
			 var props = {};
			 Object.defineProperty(props, "a", {enumerable: true, get: function () { log += "ga;"; return {value: 1} }});
			 Object.defineProperty(props, "b", {enumerable: true, get: function () { log += "gb;"; return 5 }});
			 var t = {};
			 var caught = "";
			 try { Object.defineProperties(t, props) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "ga;gb;;TypeError;"},
		// Object.create(proto, Properties) routes through the same algorithm and inherits the interleave.
		{"object_create_shares_the_collect_pass",
			`var log = "";
			 var props = {};
			 Object.defineProperty(props, "a", {enumerable: true, get: function () { log += "ga;"; return {get value() { log += "va;"; return 1 }} }});
			 Object.defineProperty(props, "b", {enumerable: true, get: function () { log += "gb;"; return {get value() { log += "vb;"; return 2 }} }});
			 var o = Object.create(null, props);
			 log + "|" + o.a + "," + o.b`, "ga;va;gb;vb;|1,2"},
		{"object_create_with_a_bad_descriptor_throws",
			`var caught = "";
			 var o = null;
			 try { o = Object.create(null, {a: {value: 1}, b: 2}) } catch (e) { caught = e.constructor.name }
			 caught + ";" + (o === null ? "null" : "obj")`, "TypeError;null"},

		// ── NEGATIVE: what the phase move must NOT change ──
		// A throwing accessor on the PROPERTIES object throws in the Get phase.
		{"throwing_properties_accessor_was_already_correct",
			`var t = {};
			 var log = "";
			 var props = {a: {value: 1}};
			 Object.defineProperty(props, "b", {enumerable: true, get: function () { log += "b"; throw new RangeError("b") }});
			 var caught = "";
			 try { Object.defineProperties(t, props) } catch (e) { caught = e.constructor.name }
			 log + ";" + caught + ";" + Object.getOwnPropertyNames(t).join(",")`, "b;RangeError;"},
		// Step 5 is still sequential and still throws on a REJECTED define — the earlier keys stay
		// installed, because their defines already happened. Half-mutation is forbidden in the collect
		// phase, not in the apply phase.
		{"a_rejected_define_in_the_apply_pass_keeps_the_earlier_keys",
			`var t = {};
			 Object.defineProperty(t, "a", {value: 1, configurable: false});
			 var caught = "";
			 try { Object.defineProperties(t, {b: {value: 2}, a: {value: 3}}) } catch (e) { caught = e.constructor.name }
			 caught + ";" + Object.getOwnPropertyNames(t).join(",") + ";" + t.b`, "TypeError;a,b;2"},
		// Non-enumerable own keys of Properties are skipped (step 4.b's guard).
		{"non_enumerable_properties_keys_are_skipped",
			`var t = {};
			 var props = {};
			 Object.defineProperty(props, "a", {value: {value: 1}, enumerable: false});
			 props.b = {value: 2};
			 Object.defineProperties(t, props);
			 Object.getOwnPropertyNames(t).join(",")`, "b"},
		// Symbol keys of Properties are handled alongside string keys.
		{"symbol_and_string_keys_both_define",
			`var s = Symbol("s");
			 var t = {};
			 var props = {};
			 props.a = {value: 1, enumerable: true};
			 props[s] = {value: 2, enumerable: true};
			 Object.defineProperties(t, props);
			 String(t.a) + ";" + String(t[s]) + ";" + Object.getOwnPropertySymbols(t).length`, "1;2;1"},
		// An Array target keeps its exotic [[DefineOwnProperty]]: index stores and the "length" rule
		// still go through defineOwnDesc.
		{"array_target_keeps_the_exotic_define",
			`var a = [1, 2, 3];
			 Object.defineProperties(a, {1: {value: 9}, length: {value: 2}, x: {value: 4, enumerable: true}});
			 a.join(",") + ";" + a.length + ";" + a.x`, "1,9;2;4"},
		{"plain_defineProperties_still_defines", `var o = {};
			 Object.defineProperties(o, {a: {value: 1, enumerable: true}, b: {value: 2}});
			 o.a + o.b + ";" + Object.keys(o).join(",")`, "3;a"},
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

// TestProxyDefinePropertyTrapSeesANormalizedDescriptor pins FromPropertyDescriptor (6.2.6.4), which is
// how a converted descriptor gets handed back to user code: Proxy [[DefineOwnProperty]] (10.5.6) step 8
// is `Let descObj be FromPropertyDescriptor(Desc)`, and the record it reads from holds ToBoolean'd
// attributes because ToPropertyDescriptor (6.2.6.5) stores `ToBoolean(enum)`, not `enum`.
//
// The trap's argument is built from the record by fromDescFields, so a trap sees
// `{enumerable: false, configurable: true}`, never the raw `{enumerable: 0, configurable: "yes"}`. Absent
// fields stay absent and value/get/set are copied through unchanged.
//
// Every row checked against node 23.11 and bun 1.3.13; all three tiers run here.
func TestProxyDefinePropertyTrapSeesANormalizedDescriptor(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"defineProperty_normalizes_the_attributes",
			`var log = "";
			 var p = new Proxy({}, {defineProperty: function (t, k, d) { log += k + "=" + JSON.stringify(d) + ";"; return Reflect.defineProperty(t, k, d) }});
			 Object.defineProperty(p, "a", {value: 1, enumerable: 0, configurable: "yes"});
			 log`, `a={"value":1,"enumerable":false,"configurable":true};`},
		{"defineProperties_normalizes_the_attributes",
			`var log = "";
			 var p = new Proxy({}, {defineProperty: function (t, k, d) { log += k + "=" + JSON.stringify(d) + ";"; return Reflect.defineProperty(t, k, d) }});
			 Object.defineProperties(p, {a: {value: 1, enumerable: 0, configurable: "yes"}});
			 log`, `a={"value":1,"enumerable":false,"configurable":true};`},
		// FromPropertyDescriptor's creation order is value, writable, get, set, enumerable, configurable —
		// and an ABSENT field stays absent rather than defaulting to false.
		{"reflect_defineProperty_keeps_the_field_order_and_omits_absent_fields",
			`var log = "";
			 var p = new Proxy({}, {defineProperty: function (t, k, d) { log += k + "=" + JSON.stringify(d) + ";"; return Reflect.defineProperty(t, k, d) }});
			 var r = Reflect.defineProperty(p, "a", {writable: 1, value: 2});
			 log + String(r)`, `a={"value":2,"writable":true};true`},
		// An accessor descriptor passes the function identity through untouched and grows no "value".
		{"accessor_descriptor_passes_through_by_identity",
			`var log = "";
			 var g = function () { return 5 };
			 var p = new Proxy({}, {defineProperty: function (t, k, d) { log += k + ":" + (d.get === g) + ":" + ("value" in d) + ";"; return Reflect.defineProperty(t, k, d) }});
			 Object.defineProperties(p, {a: {get: g, configurable: true}});
			 log + "|" + p.a`, "a:true:false;|5"},
		// NEGATIVE: a descriptor that was already normalized reaches the trap unchanged, one call per key,
		// in Properties order.
		{"already_normal_descriptors_are_unchanged",
			`var log = "";
			 var p = new Proxy({}, {defineProperty: function (t, k, d) { log += k + ":" + d.value + ":" + typeof d.enumerable + ";"; return Reflect.defineProperty(t, k, d) }});
			 Object.defineProperties(p, {a: {value: 1, enumerable: true}, b: {value: 2}});
			 log`, "a:1:boolean;b:2:undefined;"},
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
