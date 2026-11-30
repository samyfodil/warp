package runtime

import "testing"

// TestTypedArrayIntegerIndexedOwnProperties pins the two halves of "a typed array's element indices
// are ordinary own properties": every enumeration must LIST them (JSON.stringify via jsonOwnKeys,
// spread via opSpread, Object.getOwnPropertyNames, Object.assign via readMember's integer-indexed
// [[Get]]), and every algorithm built on [[OwnPropertyKeys]] must reckon with them being CONFIGURABLE.
// A numeric key that is not a valid index must read undefined and never reach the prototype chain.
//
// Integrity: element indices are {writable, enumerable, configurable: true} (10.4.5.1) and the exotic
// [[DefineOwnProperty]] rejects [[Configurable]]: false (10.4.5.3 step 1.b.ii), so SetIntegrityLevel
// throws on index "0" at both levels and TestIntegrityLevel answers false (taIntegrityIndexCount).
//
// node/V8 deviates on the SEALED level only (Object.seal succeeds); JSC/bun and test262's
// seal-variable-length-typed-arrays.js match the spec. Those rows are marked (); every other row
// agrees with node and bun.
//
// Ablate: drop the typedArrayParts arm from readMember, opSpread, jsonOwnKeys, jsonOwnKeyRefs or
// hostGetOwnPropertyNames, or the taIntegrityIndexCount guard from seal/freeze/isSealed/isFrozen.
// Run under ZZ_TIER=native / ZZ_TIER=emulator for the other tiers.
func TestTypedArrayIntegerIndexedOwnProperties(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"json_stringify_lists_indices",
			`JSON.stringify(new Uint8Array([1,2]))`, `{"0":1,"1":2}`},
		{"json_stringify_nested_typed_array",
			`JSON.stringify({data: new Float64Array([1.5,2.5])})`, `{"data":{"0":1.5,"1":2.5}}`},
		{"spread_copies_indices",
			`JSON.stringify({...new Uint8Array([7,8])})`, `{"0":7,"1":8}`},
		{"object_rest_over_typed_array",
			`var {0: z, ...r} = new Uint8Array([1,2,3]); [z, JSON.stringify(r)].join("|")`,
			`1|{"1":2,"2":3}`},
		{"assign_copies_indices_AND_values",
			`JSON.stringify(Object.assign({}, new Uint8Array([4,5])))`, `{"0":4,"1":5}`},
		{"get_own_property_names_lists_indices",
			// No "length": it is an accessor on %TypedArray%.prototype, not an own property — unlike an
			// array's or a String exotic's "length", both of which the negative rows below still pin.
			`Object.getOwnPropertyNames(new Uint8Array(2)).join(",")`, "0,1"},
		{"spread_copies_string_exotic_units",
			`JSON.stringify({...Object("ab")})`, `{"0":"a","1":"b"}`},
		{"indices_precede_named_own_keys",
			`var t = new Uint8Array([1]); t.z = 9;
			 JSON.stringify(t) + "|" + Object.getOwnPropertyNames(t).join(",")`,
			`{"0":1,"z":9}|0,z`},

		{"reflect_get_by_string_key",
			`[Reflect.get(new Uint8Array([4,5]), "0"), Reflect.get(new Uint8Array([4,5]), "9")].join("|")`,
			"4|"}, // join renders the out-of-range undefined as the empty string
		{"read_inherited_from_a_typed_array",
			`String(Object.create(new Uint8Array([4,5]))[1])`, "5"},
		{"bigint_element_through_the_general_get",
			// The BigInt kinds are why the fork lives in readMember: decoding one allocates, and
			// exoticOwnValue has no error channel.
			`String(Reflect.get(new BigInt64Array([7n]), "0"))`, "7"},
		{"canonical_numeric_non_index_never_reaches_prototype",
			// [[Get]] step 1 returns undefined; it does not fall through to OrdinaryGet.
			`Object.prototype["1.5"] = "p"; Object.prototype[5] = "q";
			 var t = new Uint8Array(2);
			 var out = [String(t["1.5"]), String(Reflect.get(t, "1.5")), String(t[5]), String(Reflect.get(t, "5"))].join(",");
			 delete Object.prototype["1.5"]; delete Object.prototype[5]; out`,
			"undefined,undefined,undefined,undefined"},
		{"named_properties_still_resolve_through_the_prototype",
			// NEGATIVE: the fork must only capture canonical numeric index strings.
			`var t = new Uint8Array(1);
			 [String(t.byteLength), typeof t.subarray, String(Reflect.get(t, "byteLength"))].join(",")`,
			"1,function,1"},
		{"detached_view_has_no_indices",
			`var b = new ArrayBuffer(4); var t = new Uint8Array(b); b.transfer();
			 [JSON.stringify(t), Object.getOwnPropertyNames(t).join(","), String(Reflect.get(t, "0"))].join("|")`,
			"{}||undefined"},

		{"seal_and_freeze_throw_on_a_non_empty_view",
			// node says "TypeError,ok,ok,ok": V8 lets Object.seal through. bun and the spec say this.
			`var out = [];
			 var e = "ok"; try { Object.freeze(new Int8Array(1)); } catch (err) { e = err.constructor.name; } out.push(e);
			 e = "ok"; try { Object.freeze(new Int8Array(0)); } catch (err) { e = err.constructor.name; } out.push(e);
			 e = "ok"; try { Object.seal(new Int8Array(1)); } catch (err) { e = err.constructor.name; } out.push(e);
			 e = "ok"; try { Object.seal(new Int8Array(0)); } catch (err) { e = err.constructor.name; } out.push(e);
			 out.join(",")`,
			"TypeError,ok,TypeError,ok"},
		{"non_extensible_view_is_neither_sealed_nor_frozen",
			// node says "false,true,true,true" — the mirror of its Object.seal deviation.
			`var t = new Int8Array(2); Object.preventExtensions(t);
			 var u = new Int8Array(0); Object.preventExtensions(u);
			 [String(Object.isFrozen(t)), String(Object.isSealed(t)), String(Object.isFrozen(u)), String(Object.isSealed(u))].join(",")`,
			"false,false,true,true"},
		{"rejected_freeze_leaves_named_properties_untouched",
			// The abrupt completion happens at index "0", ordered before every string key, so "tag" must
			// never be locked. node reports "TypeError,false,false,false": it froze "tag" then threw.
			`var t = new Int8Array(1); t.tag = 5;
			 var e = "ok"; try { Object.freeze(t); } catch (err) { e = err.constructor.name; }
			 var d = Object.getOwnPropertyDescriptor(t, "tag");
			 [e, String(Object.isExtensible(t)), String(d.configurable), String(d.writable)].join(",")`,
			"TypeError,false,true,true"},
		{"zero_length_view_over_a_resizable_buffer_still_rejects",
			// Step 1, not the key walk: [[PreventExtensions]] returns false unless IsTypedArrayFixedLength,
			// so it throws with no index key to redefine. node says "ok"; bun and test262's
			// freeze/typedarray-backed-by-resizable-buffer.js say TypeError.
			`var b = new ArrayBuffer(8, {maxByteLength: 16}); var t = new Uint8Array(b, 0, 0);
			 var e = "ok"; try { Object.freeze(t); } catch (err) { e = err.constructor.name; } e`,
			"TypeError"},

		{"ordinary_objects_unchanged",
			`var o = {a: 1}; Object.freeze(o); var s = {b: 2}; Object.seal(s);
			 [String(Object.isFrozen(o)), String(Object.isSealed(s)), String(Object.isFrozen(s))].join(",")`,
			"true,true,false"},
		{"arrays_and_plain_objects_serialize_unchanged",
			`[JSON.stringify([1,2]), Object.getOwnPropertyNames([1,2]).join(","), JSON.stringify({b:1, 0:2})].join("|")`,
			`[1,2]|0,1,length|{"0":2,"b":1}`},
		{"string_exotic_still_reports_length",
			`JSON.stringify(Object.assign({}, Object("ab"))) + "|" + Object.getOwnPropertyNames(Object("ab")).join(",")`,
			`{"0":"a","1":"b"}|0,1,length`},
		{"enumerations_that_already_worked_are_unchanged",
			`var t = new Uint8Array([1,2,3]); var d = Object.getOwnPropertyDescriptor(t, "1");
			 [Object.keys(t).join(","), Reflect.ownKeys(t).join(","), d.value, d.configurable].join("|")`,
			"0,1,2|0,1,2|2|true"},
		{"a_dataview_is_not_an_integer_indexed_exotic",
			// A DataView's cell is TagDataView, not TagTypedArray: no arm may fire.
			`var e = "ok"; try { Object.freeze(new DataView(new ArrayBuffer(4))); } catch (err) { e = err.constructor.name; }
			 var f = "ok"; try { Object.seal(new DataView(new ArrayBuffer(4))); } catch (err) { f = err.constructor.name; }
			 e + "," + f`,
			"ok,ok"},
		{"assign_still_uses_set_and_empty_views_copy_nothing",
			// Object.assign is specified on [[Set]] (a destination trap fires per index); spread is
			// CreateDataProperty (spread_copydataproperties_test.go).
			`var log = [];
			 var p = new Proxy({}, {set: function (t, k, v) { log.push(k); t[k] = v; return true; }});
			 Object.assign(p, new Uint8Array([6,7]));
			 log.join(",") + "|" + JSON.stringify({...new Uint8Array(0)})`,
			"0,1|{}"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
