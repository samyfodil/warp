package runtime

import "testing"

// TestBindingElementArrayPatternWithBothInitializers: `BindingElement : BindingPattern Initializer_opt`
// lets a nested ArrayBindingPattern carry its own default, and its elements are BindingElements that may
// carry theirs. Nothing forbids both, so `const {a: [b = 1] = []} = {}` binds b = 1.
//
// The parser must accept both `=` in a BINDING position: the outer `= []` makes it first refine `[b = 1]`
// as an ASSIGNMENT pattern, so its elements are *ast.AssignExpression nodes, and re-refining as a binding
// pattern must map them through reinterpretAsBindingElement (as reinterpretArrayObjectPatternAsBinding does).
//
// The Rest slot keeps the plain target refinement: BindingRestElement takes no Initializer, so
// `{a: [...s = 1] = []}` must stay a SyntaxError (rest_with_initializer_rejected).
//
// Every row checked against node 23.11 and bun 1.3.13.
func TestBindingElementArrayPatternWithBothInitializers(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"var_decl", `var {a: [b = 2] = []} = {}; String(b)`, "2"},
		{"const_decl", `const {a: [b = 1] = []} = {}; "" + b`, "1"},
		{"let_decl", `let {a: [b = 1] = []} = {}; "" + b`, "1"},
		// The outer default only applies when the property is absent; otherwise the real value is iterated.
		{"outer_present", `var {a: [b = 2] = []} = {a: [9]}; String(b)`, "9"},
		{"outer_present_empty", `var {a: [b = 2] = []} = {a: []}; String(b)`, "2"},
		{"function_param",
			`function f({a: [b = 1] = []}) { return b } String(f({})) + "," + String(f({a: [7]}))`, "1,7"},
		{"arrow_param",
			`var g = ({x: [y = "d"] = []}) => y; String(g({})) + "," + String(g({x: ["v"]}))`, "d,v"},
		{"rest_element", `let {p: [q = 3, ...r] = []} = {}; q + ":" + r.length`, "3:0"},
		{"rest_element_filled", `let {p: [q = 3, ...r] = []} = {p: [1,2,3]}; q + ":" + r.join("|")`, "1:2|3"},
		{"catch_param", `var o; try { throw {} } catch ({message: [m = "M"] = []}) { o = m } o`, "M"},
		{"forof_head",
			`var o = []; for (const {k: [v = "z"] = []} of [{}, {k: ["w"]}]) { o.push(v) } o.join(",")`, "z,w"},
		{"computed_key", `var key = "c"; const {[key]: [cc = "C"] = []} = {}; cc`, "C"},
		{"deeper_nesting", `const {d: [[e2 = "E"] = []] = []} = {}; e2`, "E"},
		{"generator_body",
			`function* g() { const {a: [b = 1] = []} = {}; yield b } String(g().next().value)`, "1"},
		{"async_param", `async function h({z: [y = "Y"] = []} = {}) { return y } typeof h`, "function"},
		{"elision_hole", `var {a: [, b = 2] = []} = {}; String(b)`, "2"},
		// Named Evaluation still reaches the element's default through the refined node.
		{"default_is_fn_name", `var {a: [b = function(){}] = []} = {}; b.name`, "b"},
		// Order: read the source property, apply the PATTERN default, then iterate and apply the
		// ELEMENT default — the pattern default's expression must not run when the property is present.
		{"eval_order",
			`var log = []; function d(n, v) { log.push(n); return v }
			 var {a: [b = d("elem", 5)] = d("outer", [])} = {get a() { log.push("get"); return undefined }};
			 log.push("b=" + b); log.join(",")`,
			"get,outer,elem,b=5"},
		{"eval_order2",
			`var log = []; function d(n, v) { log.push(n); return v }
			 var {p: [q = d("e2", 1)] = d("o2", [])} = {p: [42]}; log.push("q=" + q); log.join(",")`,
			"q=42"},

		// ── NEGATIVE rows: what must NOT change ──────────────────────────────────────────
		// The near-miss shapes that must keep parsing.
		{"no_element_default", `var {a: [b] = []} = {a: [4]}; String(b)`, "4"},
		{"no_outer_default", `var {a: [b = 2]} = {a: []}; String(b)`, "2"},
		{"object_nested", `var {a: {b = 1} = {}} = {}; String(b)`, "1"},
		{"assignment_flavour", `var b; ({a: [b = 2] = []} = {}); String(b)`, "2"},
		{"array_in_array", `var [[c = 5] = []] = []; String(c)`, "5"},
		// A BindingRestElement takes no Initializer, and a binding pattern takes no member leaf.
		{"rest_with_initializer_rejected",
			`var r; try { r = String(eval("var {a: [...s = 1] = []} = {}; s")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"member_leaf_in_binding_rejected",
			`var r; try { r = String(eval("var o = {}; var {a: [o.c] = []} = {}; 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"rest_nested_pattern_ok", `var {a: [...[s, u]] = []} = {a: [1, 2]}; s + "," + u`, "1,2"},
		// A non-iterable default is a runtime TypeError, not a parse error.
		{"outer_default_not_iterable",
			`var r; try { r = String(eval("var {a: [b = 1] = 5} = {}; b")) } catch (e) { r = "E:" + e.name } r`,
			"E:TypeError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
