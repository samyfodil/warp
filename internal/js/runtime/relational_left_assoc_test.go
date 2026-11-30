package runtime

import "testing"

// TestRelationalOperatorsAreLeftAssociative: every relational production in 13.10 is left-recursive,
// so `0 < x < 3` groups as `(0 < x) < 3`. The equality rows pin that ==/!=/===/!== stay left-folding.
// Rows are checked against node and bun.
func TestRelationalOperatorsAreLeftAssociative(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"lt_chain", `var x = 5; String(0 < x < 3)`, "true"},
		{"gt_chain", `String(3 > 2 > 1)`, "false"},
		{"le_chain", `String(3 <= 2 <= 0)`, "true"},
		{"ge_chain", `String(2 >= 1 >= 1)`, "true"},
		{"instanceof_chain", `String([] instanceof Array instanceof Boolean)`, "false"},
		// Right-associative grouping would make the right operand `false`, not callable.
		{"instanceof_chain_obj",
			`var r; try { r = String(({}) instanceof Object instanceof Object) } catch (e) { r = "E:" + e.name } r`,
			"false"},
		{"in_chain", `String("a" in {a:1} in {true:1})`, "true"},
		{"eval_order",
			`var log = []; function t(n, v) { log.push(n); return v }
			 var r = t("a", 0) < t("b", 5) < t("c", 3); log.push(String(r)); log.join(",")`,
			"a,b,c,true"},
		// `#x in o` is itself a RelationalExpression, so it can be the left operand of another `in`.
		{"private_in_chain",
			`class C { #x; static p(o) { return #x in o in {false:1} } } String(C.p({}))`, "true"},
		{"private_in_chain_parenthesised",
			`class C { #x; static p(o) { return (#x in o) in {false:1} } } String(C.p({}))`, "true"},
		// ... but only on the LEFT. The production is `PrivateIdentifier in ShiftExpression`, and a
		// ShiftExpression cannot be a PrivateIdentifier, so `#f in #f in this` stays a SyntaxError
		// (test262 language/expressions/in/private-field-in-nested.js is negative:parse on exactly this).
		{"private_in_nested_rejected",
			`var r; try { r = String(eval("class C { #f; constructor() { #f in #f in this } } 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"private_in_arrow_rhs_rejected",
			`var r; try { r = String(eval("class C { #f; constructor() { #f in () => {} } } 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// Shift binds tighter than relational on BOTH sides: `(1 << 2) < 8` then `< 2`, and `0 < (1 << 1)`.
		{"shift_binds_tighter", `String(1 << 2 < 8 < 2)`, "true"},
		{"relational_below_shift", `String(0 < 1 << 1)`, "true"},
		{"ternary_relational", `String(1 < 2 < 3 ? "y" : "n")`, "y"},
		{"relational_with_nan", `String(NaN < 1 < 1)`, "true"}, // (false) < 1 → 0 < 1
		// Each operand is coerced exactly once, in source order: two toString calls, not three.
		{"tostring_order",
			`var log = []; var o = {toString(){log.push("o"); return 1}}; var p = {toString(){log.push("p"); return 2}};
			 String(o < p < 1) + "|" + log.join(",")`,
			"false|o,p"},

		// ── NEGATIVE rows: what must NOT change ──────────────────────────────────────────
		// Equality was already left-folding; it must keep grouping the same way.
		{"equality_unchanged", `String(1 == 1 == true)`, "true"},
		{"equality_unchanged2", `String(2 == 1 == false)`, "true"},
		{"mixed_eq_rel", `String(1 < 2 == true)`, "true"},
		{"single_lt", `String(1 < 2)`, "true"},
		// Under [~In] (a C-style for head) the `in` production is unavailable at the TOP of the
		// Under [~In] (a C-style for head) `in` is unavailable at the top of the relational chain,
		// so `for (0 < 1 in {};;)` is a SyntaxError. Parenthesising restores [+In].
		{"noin_forhead",
			`var r; try { r = eval("for (0 < 1 in {}; false;) {} 'ran'") } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"noin_forhead_paren",
			`var r; try { r = eval("for ((0 < 1 in {}); false;) {} 'ran'") } catch (e) { r = "E:" + e.name } r`,
			"ran"},
		{"noin_plain_forhead",
			`var r; try { r = eval("for (1 in {}; false;) {} 'ran'") } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// A bracketed sub-expression re-enables `in` inside a for head.
		{"in_inside_brackets_forhead",
			`var out = []; for (var i = [1 in {}]; false;) {} out.push(String(i)); out.join(",")`, "false"},
		{"in_in_body",
			`var n = 0; for (var i = 0; i < 2; i++) { if ("a" in {a:1}) n++ } String(n)`, "2"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
