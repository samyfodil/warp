package runtime

import "testing"

// TestArrayJoinCycleStack: stringifying an array that contains itself must terminate.
//
//	var a = [1]; a[1] = a; String(a)   // "1,"
//
// The recursion is entirely in Go frames (hostArrayJoin -> toStringErr -> ordinaryToPrimitive -> vm.Call -> ...), none
// of which charges the mem call-stack budget, so without a join stack the Go runtime dies with `fatal error: stack
// overflow`. ECMA-262 does not specify the join stack, but every engine has one. `flat` has no cycle guard in any engine:
// node and bun answer with their stack-exhaustion RangeError, which warp produces because flattenInto's Go recursion
// charges the same budget (see TestStackOverflowIsACatchableRangeError).
//
// Ablate: remove joinEnter/joinLeave from hostArrayJoin, or the pushFrame charge in flattenInto; the test binary dies.
func TestArrayJoinCycleStack(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// The reported repro and its aliases: every route into join must be guarded, since the guard lives in join.
		{"String_of_a_self_referencing_array", `var a = [1]; a[1] = a; String(a)`, "1,"},
		{"toString", `var a = [1]; a[1] = a; a.toString()`, "1,"},
		{"implicit_ToPrimitive", `var a = [1]; a[1] = a; "" + a`, "1,"},
		{"join_with_a_separator", `var a = [1]; a[1] = a; a.join("-")`, "1-"},
		{"toLocaleString", `var a = [1]; a[1] = a; a.toLocaleString()`, "1,"},
		{"an_array_that_is_only_itself", `var a = []; a[0] = a; String(a)`, ""},
		{"a_two_array_cycle", `var a = [1], b = [2]; a[1] = b; b[1] = a; String(a)`, "1,2,"},
		{"mutual_through_a_wrapper", `var a = []; var b = [a]; a[0] = b; String(a)`, ""},
		// The guard is keyed on the receiver, so a generic call on a self-containing array-like is guarded too.
		{"array_like_receiver",
			`var o = {length: 2, 0: 1}; o[1] = o; o.join = Array.prototype.join;
			 o.toString = Array.prototype.toString; String(o)`, "1,"},
		{"Array_prototype_toString_call", `var a = [1]; a[1] = a; Array.prototype.toString.call(a)`, "1,"},
		{"cycle_nested_in_another_array", `var a = [1]; a[1] = a; var b = [2, a]; String(b)`, "2,1,"},
		// join and toLocaleString share one stack.
		{"toLocaleString_reentering_join",
			`var a = [1]; a[1] = {toLocaleString: function(){ return a.join("-"); }, toString: function(){ return "T"; }};
			 a.toLocaleString()`, "1,"},
		{"join_reentering_toLocaleString",
			`var a = [1]; a[1] = {toString: function(){ return a.toLocaleString(); }}; a.join("-")`, "1-"},
		// The entry is popped on the way out, including an abrupt exit: a throwing separator must not leave the receiver marked.
		{"an_abrupt_exit_pops_the_entry",
			`var a = [1]; a[1] = a; var r = "no";
			 try { a.join({toString: function(){ throw new TypeError("x"); }}); } catch (e) { r = e.constructor.name; }
			 r + "|" + String(a)`, "TypeError|1,"},
		{"the_same_array_joins_again_afterwards", `var a = [1]; a[1] = a; a.join() + "|" + a.join()`, "1,|1,"},
		{"breaking_the_cycle_restores_the_value",
			`var a = [1]; a[1] = a; var r1 = String(a); a[1] = 2; r1 + "|" + String(a)`, "1,|1,2"},
		// flat has no cycle stack in any engine: unbounded recursion, both oracles report a stack-exhaustion RangeError.
		{"flat_infinity_is_a_RangeError",
			`var a = [1]; a[1] = a; var r = "no";
			 try { a.flat(Infinity); } catch (e) { r = e.constructor.name; } r`, "RangeError"},

		// NEGATIVE rows: the guard is a stack, not a "seen" set, and must not reach past join.
		{"a_shared_but_acyclic_element_renders_twice", `var b = [1]; var a = [b, b]; String(a)`, "1,1"},
		{"a_shared_deep_element_renders_twice", `var b = [1, 2]; String([b, [b]])`, "1,2,1,2"},
		{"an_ordinary_nested_array_is_unaffected", `String([1, [2, [3]], 4])`, "1,2,3,4"},
		{"holes_and_nullish_still_render_empty", `String([1, , null, undefined, 2])`, "1,,,,2"},
		// JSON.stringify has its own cycle detection (a TypeError), separate from join's stack.
		{"JSON_stringify_still_throws_on_a_cycle",
			`var a = [1]; a[1] = a; var r = "no";
			 try { JSON.stringify(a); } catch (e) { r = e.constructor.name; } r`, "TypeError"},
		{"finite_flat_still_works", `[1, [2, [3, [4]]]].flat(Infinity).join("-")`, "1-2-3-4"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
