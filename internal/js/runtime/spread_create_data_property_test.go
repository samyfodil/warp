package runtime

import "testing"

// TestSpreadAppendsWithCreateDataProperty: every ArrayAccumulation step defines its slot. SpreadElement
// stores each value with CreateDataPropertyOrThrow(array, ToString(nextIndex), nextValue) (13.2.4.1 step
// 2.e.iv), a plain ElementList entry does the same at step 5, BindingRestElement does it on its fresh array
// (14.3.3.1 step 3.f.ii), and CreateArrayFromList (Iterator.prototype.toArray, AggregateError's errors) is
// specified on CreateDataProperty as well. With [[Set]] (arrayAppend) the destination's prototype chain is
// walked: an inherited getter-only index property swallows the store in sloppy mode, `length` stops
// advancing and every later element piles onto the same failed index.
//
// The appends go through listAppendFast, which is listAppend (idxCreateDataThrow) with an O(1) shortcut for
// the destination shape where [[Set]] and [[DefineOwnProperty]] provably coincide (see its doc comment).
//
// The one ArrayAccumulation production that is not a define is the ELISION: its whole step is
// `Set(array, "length", ...)`, so it creates no property and must not run an inherited index setter.
//
// Ablate: put arrayAppend back in opAppendSpread, opAppendElem or iterToArray; the poisoned-prototype rows
// fail. Every row checked against node and bun, on all three tiers.
func TestSpreadAppendsWithCreateDataProperty(t *testing.T) {
	// A getter-only "1" on Array.prototype: with [[Set]] the store at index 1 silently fails.
	const poison = `Object.defineProperty(Array.prototype, "1", {get: function () { return 99 }, configurable: true});`
	const unpoison = `delete Array.prototype[1];`
	for _, c := range []struct{ name, src, want string }{
		{"array_literal_spread",
			poison + `var b = [...[1, 2, 3]]; ` + unpoison + ` b.length + ";" + b.join(",")`, "3;1,2,3"},
		{"argument_list_spread",
			poison + `function f() { return arguments.length } var r = f(...[1, 2, 3]); ` + unpoison + ` String(r)`, "3"},
		{"general_iterator_spread",
			poison + `var b = [...new Set([1, 2, 3])]; ` + unpoison + ` b.length + ";" + b.join(",")`, "3;1,2,3"},
		{"rest_element",
			poison + `var a, r; [a, ...r] = [1, 2, 3, 4]; ` + unpoison + ` r.length + ";" + r.join(",")`, "3;2,3,4"},
		{"aggregate_error_errors",
			poison + `var e = new AggregateError([1, 2, 3]); ` + unpoison + ` e.errors.length + ";" + e.errors.join(",")`, "3;1,2,3"},
		// The spread result is a plain own DATA property, not something the accessor produced.
		{"spread_slot_is_own_data",
			poison + `var b = [...[1, 2, 3]]; var d = Object.getOwnPropertyDescriptor(b, "1"); ` + unpoison +
				` [d.value, d.writable, d.enumerable, d.configurable].join(",")`, "2,true,true,true"},
		// A non-writable inherited index must not block the build either.
		{"inherited_non_writable_index",
			`Object.defineProperty(Array.prototype, "1", {value: 0, writable: false, configurable: true});
			 var b = [...[1, 2, 3]]; ` + unpoison + ` b.length + ";" + b.join(",")`, "3;1,2,3"},

		// An inherited index SETTER pins listAppendFast's protoChainIndexed guard: a [[Set]] would run it and
		// report success, so the getter-only fallback above would never fire. A define creates the own property
		// and leaves the setter untouched.
		{"inherited_setter_never_runs_on_spread",
			`var hits = 0;
			 Object.defineProperty(Array.prototype, "1", {set: function () { hits++ }, get: function () { return 99 }, configurable: true});
			 var b = [...[1, 2, 3]];
			 var out = b.length + ";" + hits + ";" + String(Object.prototype.hasOwnProperty.call(b, 1)) + ";" + b.join(","); ` +
				unpoison + ` out`, "3;0;true;1,2,3"},
		{"inherited_setter_never_runs_on_rest",
			`var hits = 0;
			 Object.defineProperty(Array.prototype, "1", {set: function () { hits++ }, get: function () { return 99 }, configurable: true});
			 var a, r; [a, ...r] = [1, 2, 3, 4];
			 var out = r.length + ";" + hits + ";" + String(Object.prototype.hasOwnProperty.call(r, 1)) + ";" + r.join(","); ` +
				unpoison + ` out`, "3;0;true;2,3,4"},
		{"inherited_setter_never_runs_on_element_after_spread",
			`var hits = 0;
			 Object.defineProperty(Array.prototype, "1", {set: function () { hits++ }, get: function () { return 99 }, configurable: true});
			 var b = [...[7], 8, 6];
			 var out = b.length + ";" + hits + ";" + String(Object.prototype.hasOwnProperty.call(b, 1)) + ";" + b.join(","); ` +
				unpoison + ` out`, "3;0;true;7,8,6"},

		{"element_after_spread",
			poison + `var b = [...[7], 8, 6]; ` + unpoison + ` b.length + ";" + b.join(",")`, "3;7,8,6"},
		{"element_after_spread_is_own_data",
			poison + `var b = [...[7], 8, 6]; var d = Object.getOwnPropertyDescriptor(b, "1"); ` + unpoison +
				` [d.value, d.writable, d.enumerable, d.configurable].join(",")`, "8,true,true,true"},
		{"call_argument_after_spread",
			poison + `function f() { return arguments.length + ":" + Array.prototype.join.call(arguments, ",") }
			 var r = f(...[7], 8, 6); ` + unpoison + ` r`, "3:7,8,6"},
		{"iterator_helper_to_array",
			poison + `var r = Iterator.from([1, 2, 3]).toArray(); ` + unpoison + ` r.length + ";" + r.join(",")`, "3;1,2,3"},

		{"elision_after_spread",
			`var b = [...[1], , 3];
			 b.length + ";" + String(1 in b) + ";" + String(b[1]) + ";" + String(Object.prototype.hasOwnProperty.call(b, 1))`,
			"3;false;undefined;false"},
		{"elision_leaves_an_inherited_index_showing",
			poison + `var b = [...[1], , 3];
			 var out = b.length + ";" + String(1 in b) + ";" + String(b[1]) + ";" + String(Object.prototype.hasOwnProperty.call(b, 1)); ` +
				unpoison + ` out`, "3;true;99;false"},
		{"elision_does_not_run_an_inherited_setter",
			`var hits = 0;
			 Object.defineProperty(Array.prototype, "1", {set: function () { hits++ }, get: function () { return 99 }, configurable: true});
			 var b = [...[1], , 3];
			 var out = b.length + ";" + hits + ";" + String(Object.prototype.hasOwnProperty.call(b, 1)); ` + unpoison + ` out`,
			"3;0;false"},
		{"trailing_elision_after_spread", `var b = [...[1], , ]; b.length + ";" + String(0 in b)`, "2;true"},

		// arr.push is specified on [[Set]] (step 4), so the inherited accessor must still be consulted there.
		{"push_still_uses_set",
			`Object.defineProperty(Array.prototype, "1", {set: function () { this._hit = 1 }, get: function () { return 99 }, configurable: true});
			 var a = [1]; a.push(2); var out = a[1] + ";" + a._hit; ` + unpoison + ` out`, "99;1"},
		{"unpoisoned_rest_unchanged", `var a, r; [a, ...r] = [1, 2, 3, 4]; a + "|" + r.join(",")`, "1|2,3,4"},
		{"rest_of_exhausted_iterator_is_empty", `var a, b, r; [a, b, ...r] = [1]; r.length + ";" + String(b)`, "0;undefined"},
		{"unpoisoned_element_after_spread", `var b = [...[7], 8, 6]; b.length + ";" + b.join(",")`, "3;7,8,6"},
	} {
		for _, tr := range tierTable() {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
