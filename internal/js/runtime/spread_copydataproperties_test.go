package runtime

import "testing"

// TestSpreadUsesCreateDataProperty: object spread and object rest are CopyDataProperties (7.3.25), whose
// step 5.c.iii is CreateDataPropertyOrThrow, a [[DefineOwnProperty]]. It must never consult the
// destination's prototype chain, or an inherited setter runs on a freshly created object:
//
//	function strip({a, ...rest}) { return rest }
//	strip(JSON.parse('{"a":1,"__proto__":{"bad":9}}')).bad   // must be undefined
//
// Object rest is the canonical way to strip fields off untrusted input, so [[Set]] would make it a
// prototype-pollution sink, let a non-writable inherited property swallow a copied value, and let a
// throwing inherited setter abort the copy. Object.assign is specified on [[Set]] and is deliberately left
// alone (assign_still_uses_set pins that).
//
// Ablate: put `vm.setProp` back in any branch; the matching rows fail.
// Every row checked against node and bun.
func TestSpreadUsesCreateDataProperty(t *testing.T) {
	const json = `JSON.parse('{"a":1,"__proto__":{"bad":9}}')`
	for _, c := range []struct{ name, src, want string }{
		{"rest_does_not_pollute",
			`function strip({a, ...rest}) { return rest } "" + strip(` + json + `).bad`, "undefined"},
		{"spread_does_not_pollute",
			`var o = {...` + json + `}; "" + o.bad`, "undefined"},
		{"prototype_unchanged",
			`var o = {...` + json + `}; "" + (Object.getPrototypeOf(o) === Object.prototype)`, "true"},
		{"proto_becomes_an_own_data_property",
			`var o = {...` + json + `}; "" + Object.getOwnPropertyNames(o).join(",")`, "a,__proto__"},
		// A non-writable inherited property must not block the copy.
		{"inherited_non_writable_ignored",
			`Object.defineProperty(Object.prototype, "zz", {value: 0, writable: false, configurable: true});
			 var {...r} = {zz: 1}; var out = [r.zz, Object.prototype.hasOwnProperty.call(r, "zz")].join(",");
			 delete Object.prototype.zz; out`, "1,true"},
		// A throwing inherited setter must never run.
		{"inherited_throwing_setter_not_run",
			`Object.defineProperty(Object.prototype, "ww", {set: function () { throw new RangeError("x") }, configurable: true});
			 var out; try { var {...r} = {ww: 1}; out = "ok:" + r.ww } catch (e) { out = "threw:" + e.name }
			 delete Object.prototype.ww; out`, "ok:1"},
		// The copy is a DATA property, fully writable/enumerable/configurable, even from a getter.
		{"getter_becomes_plain_data_property",
			`var src = {get g() { return 5 }}; var o = {...src};
			 var d = Object.getOwnPropertyDescriptor(o, "g"); [d.value, d.writable, d.enumerable, d.configurable].join(",")`,
			"5,true,true,true"},
		{"symbol_key_copied",
			`var s = Symbol("k"); var src = {}; src[s] = 3; var o = {...src}; "" + o[s]`, "3"},
		// A hole is not an own property, so CopyDataProperties skips it (a sparse array must cost its element
		// count, not its length: `a[100]=7` on a 3-element array must produce 3 properties).
		{"holes_are_not_copied", `var o = {...[1, , 3]}; Object.keys(o).join(",")`, "0,2"},
		{"sparse_tail_is_not_densified",
			`var a = [1, , 3]; a[100] = 7; var o = {...a}; [Object.keys(o).join(","), o[1]].join("|")`,
			"0,2,100|"}, // join() renders the absent o[1] as the empty string
		// A hole must stay skipped even when the prototype chain would supply that index.
		{"hole_not_filled_from_prototype",
			`var a = [1, , 3]; Object.prototype[1] = "inherited"; var o = {...a};
			 var out = Object.keys(o).join(","); delete Object.prototype[1]; out`, "0,2"},
		// The other source branches: array elements, string code units, and rest over an array.
		{"array_source", `var o = {...["a", "b"]}; JSON.stringify(o)`, `{"0":"a","1":"b"}`},
		{"string_source", `var o = {..."hi"}; JSON.stringify(o)`, `{"0":"h","1":"i"}`},
		{"rest_over_array", `var {0: z, ...r} = [7, 8, 9]; [z, JSON.stringify(r)].join("|")`, `7|{"1":8,"2":9}`},
		// Object.assign is specified on [[Set]]: it must still pollute here.
		{"assign_still_uses_set", `var o = Object.assign({}, ` + json + `); "" + o.bad`, "9"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
