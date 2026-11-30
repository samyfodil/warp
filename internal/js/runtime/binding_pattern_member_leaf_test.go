package runtime

import "testing"

// TestArrayBindingPatternRejectsMemberLeaf: an ArrayBindingPattern element is a BindingElement (14.3.3), whose target is a BindingIdentifier or a nested BindingPattern; a LeftHandSideExpression target belongs only to a destructuring ASSIGNMENT. So `var [o.a] = [1]` is a SyntaxError while `[o.a] = [1]` is fine.
//
// reinterpretAsArrayBindingPattern must refine elements with reinterpretAsBindingElement (as reinterpretAsObjectBindingPattern does), not reinterpretAsAssignmentElement, in every binding position: var/let/const, parameters, catch parameters, for-of heads.
//
// Ablate: put reinterpretAsAssignmentElement back in that element loop; every row above the NEGATIVE block returns a value instead of E:SyntaxError. Every row checked against node 23.11 and bun 1.3.13.
func TestArrayBindingPatternRejectsMemberLeaf(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"var_array_member",
			`var o = {}; var r; try { r = String(eval("var [o.a] = [1]; o.a")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"let_array_member",
			`var o = {}; var r; try { r = String(eval("let [o.b] = [1]; o.b")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"array_member_default",
			`var o = {}; var r; try { r = String(eval("var [o.d = 2] = []; o.d")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"param_array_member",
			`var o = {}; var r; try { r = String(eval("function f([o.e]) {} 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"forof_array_member",
			`var o = {}; var r; try { r = String(eval("for (var [o.f] of [[1]]) {} o.f")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"array_rest_member",
			`var o = {}; var r; try { r = String(eval("var [...o.g] = [1]; o.g")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"catch_array_member",
			`var o = {}; var r; try { r = String(eval("try { throw [1] } catch ([o.h]) {} 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"private_array_member",
			`var r; try { r = String(eval("class C { #x; m() { var [this.#x] = [1] } } 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// The object side is the reference behaviour.
		{"object_array_member",
			`var o = {}; var r; try { r = String(eval("var {x: o.c} = {x: 1}; o.c")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},

		// ── NEGATIVE rows: every legal ArrayBindingPattern shape must still parse ─────────
		{"plain_names", `var [a, b = 2, ...c] = [1]; a + "," + b + "," + c.length`, "1,2,0"},
		{"nested_patterns", `var [[a], {b}] = [[1], {b: 2}]; a + "," + b`, "1,2"},
		{"elisions", `var [, a, , b] = [1, 2, 3, 4]; a + "," + b`, "2,4"},
		{"nested_default", `var [[a = 5] = []] = []; String(a)`, "5"},
		{"rest_nested", `var [...[a, b]] = [1, 2]; a + "," + b`, "1,2"},
		{"param_patterns", `function f([a, {b} = {b: 3}]) { return a + "," + b } f([1])`, "1,3"},
		// ... and the ASSIGNMENT flavour, where a member leaf is exactly what the grammar allows.
		{"assignment_member_still_ok",
			`var o = {}; [o.a] = [1]; ({x: o.b} = {x: 2}); [...o.c] = [3];
			 o.a + "," + o.b + "," + JSON.stringify(o.c)`, "1,2,[3]"},
		{"forof_assignment_member_ok", `var o = {}; for ([o.k] of [[7]]) {} String(o.k)`, "7"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
