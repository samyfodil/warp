package runtime

import "testing"

// TestAnnexBEvalBlockFunction: a sloppy block-level function declared in direct eval code gets an Annex B
// B.3.2.3 var binding in the eval's VariableEnvironment (the calling function's var scope):
//
//	function t() { eval("{ function z(){ return 4; } }"); return typeof z; }
//	t()                 // "function"
//
// Three halves, all needed:
//  1. The store: B.3.2.3 step 7.c writes the closure to the running context's VariableEnvironment, not the lexical
//     chain (whose innermost record is the block env itself); OpSetEnvName's C operand selects bytecode.SetEnvVarEnv.
//  2. The name list: block functions are not VarDeclaredNames, so they travel in Artifact.EvalAnnexBNames and are
//     never conflict-checked (`let z; eval("{ function z(){} }")` is legal).
//  3. The veto: step 9.b.ii gates both the binding creation and the reached-position copy on "bindingExists is
//     false and fnDefinable is true"; the verdict is computed once in EvalDeclarationInstantiation
//     (annexBEvalVerdict) and carried to the copy on vm.annexBEval.
func TestAnnexBEvalBlockFunction(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"binding_visible_after_eval",
			`function t() { eval("{ function z(){ return 4; } }"); return typeof z + "|" + (typeof z === "function" ? z() : "-"); } t();`,
			"function|4"},
		{"binding_visible_inside_eval",
			`function t() { return eval("{ function z(){ return 3; } } typeof z"); } t();`,
			"function"},
		// Annex-B timing: the var exists from eval entry, holds undefined until the declaration is reached.
		{"assigned_at_declaration",
			`function t() { return eval("var r = typeof z; { function z(){ return 3; } } r + '|' + typeof z + '|' + z()"); } t();`,
			"undefined|function|3"},
		{"eval_called_from_a_block",
			`function t() { { eval("{ function z(){ return 7; } }"); } return typeof z + "|" + (typeof z === "function" ? z() : "-"); } t();`,
			"function|7"},
		// An existing caller binding is written, not shadowed (step 7.b creates only if absent, 7.c assigns).
		{"writes_existing_caller_var",
			`function t() { var q = 1; eval("{ function q(){ return 2; } }"); return typeof q + "|" + q(); } t();`,
			"function|2"},
		{"writes_formal_parameter",
			`function t(z) { eval("{ function z(){} }"); return typeof z; } t(10);`,
			"function"},
		{"second_eval_overwrites",
			`function t() { eval("{ function z(){ return 1; } }"); eval("{ function z(){ return 2; } }"); return typeof z + "|" + z(); } t();`,
			"function|2"},
		{"survives_a_later_throw",
			`function t() { var got = "no"; try { eval("{ function z(){} } zz;"); } catch (e) { got = e.constructor.name; } return got + "|" + typeof z; } t();`,
			"ReferenceError|function"},
		// An intervening `let` in the caller is not a conflict: it shadows the new var, so the visible `z` is still the number.
		{"caller_let_is_not_a_conflict",
			`function t() { let z = 9; eval("{ function z(){} }"); return typeof z + "|" + z; } t();`,
			"number|9"},

		// negative rows
		// Annex B is sloppy-only.
		{"strict_eval",
			`function t() { "use strict"; eval("{ function z(){ return 8; } }"); return typeof z; } t();`,
			"undefined"},
		{"global_scope",
			`eval("{ function gz(){ return 5; } }"); typeof gz + "|" + (typeof gz === "function" ? gz() : "-");`,
			"function|5"},
		{"indirect_eval",
			`var g = eval; g("{ function iz(){ return 6; } }"); typeof iz + "|" + (typeof iz === "function" ? iz() : "-");`,
			"function|6"},
		{"plain_eval_var",
			`function t() { eval("var z = 1;"); return typeof z + "|" + z; } t();`,
			"number|1"},
		{"eval_top_level_function",
			`function t() { eval("function z() { return 2; }"); return typeof z + "|" + z(); } t();`,
			"function|2"},
		{"var_conflict_still_throws",
			`function t() { let z = 1; try { eval("var z;"); return "no-throw"; } catch (e) { return e.constructor.name; } } t();`,
			"SyntaxError"},

		// B.3.2.3 step 9.b.ii.5-6, fnDefinable: a script-level lexical vetoes both the binding and the reached-position copy.
		// A `with` at script top level makes the eval direct with a Global Environment Record varEnv.
		{"global_let_not_clobbered",
			`let nZ = 5; with ({}) { try { eval("{ function nZ(){} }") } catch (e) {} } String(nZ);`, "5"},
		{"global_let_stays_a_number",
			`let nZ2 = 5; with ({}) { try { eval("{ function nZ2(){} }") } catch (e) {} } typeof nZ2;`, "number"},
		{"global_let_arithmetic",
			`let nP2 = 5; with ({}) { try { eval("{ function nP2(){} }") } catch (e) {} } String(nP2 + 1);`, "6"},
		// The clobber was on the lexical record, not the global object; this row pins both halves.
		{"global_let_not_on_global_object",
			`let nS = 5; with ({}) { try { eval("{ function nS(){} }") } catch (e) {} }` +
				` String(Object.getOwnPropertyNames(globalThis).indexOf("nS") >= 0) + "|" + String(nS);`,
			"false|5"},
		{"global_let_seen_by_a_closure",
			`let nR2 = 5; function rd() { return nR2 } with ({}) { try { eval("{ function nR2(){} }") } catch (e) {} } typeof rd();`,
			"number"},
		{"global_const_not_clobbered",
			`const nY = 5; with ({}) { try { eval("{ function nY(){} }") } catch (e) {} } String(nY);`, "5"},
		{"global_class_not_clobbered",
			`class nX { static tag() { return "cls" } }; with ({}) { try { eval("{ function nX(){} }") } catch (e) {} } typeof nX.tag;`,
			"function"},
		{"global_let_still_writable",
			`let nT2 = 5; with ({}) { try { eval("{ function nT2(){} }") } catch (e) {} } nT2 = 6; String(nT2);`, "6"},
		// Positive control: with nothing to veto the binding is created on the global object and the copy writes it.
		{"global_free_name_is_created",
			`with ({}) { try { eval("{ function nFree(){ return 9 } }") } catch (e) {} } typeof nFree + "|" + nFree();`,
			"function|9"},

		// B.3.2.3 step 9.b.ii.1-4, bindingExists: an intervening non-Object Environment Record that binds the name vetoes the treatment.
		{"exited_block_let_at_function_scope",
			`function t() { { let z = 5; try { eval("{ function z(){} }") } catch (e) {} } return typeof z; } t();`,
			"undefined"},
		{"exited_block_let_creates_no_global",
			`function t() { { let z = 5; try { eval("{ function z(){} }") } catch (e) {} } return typeof z + "|" + typeof globalThis.z; } t();`,
			"undefined|undefined"},
		// A same-named function-scope `var` must not be written either: the veto is total.
		{"exited_block_let_leaves_the_var_alone",
			`function t() { var z = 1; { let z = 2; try { eval("{ function z(){} }") } catch (e) {} } return String(z); } t();`,
			"1"},
		{"exited_block_let_at_global_scope",
			`with ({}) { { let nW = 1; try { eval("{ function nW(){} }") } catch (e) {} } } typeof nW;`, "undefined"},
		{"exited_block_const_at_global_scope",
			`with ({}) { { const nV = 1; try { eval("{ function nV(){} }") } catch (e) {} } } typeof nV;`, "undefined"},
		{"exited_block_class_at_global_scope",
			`with ({}) { { class nU {}; try { eval("{ function nU(){} }") } catch (e) {} } } typeof nU;`, "undefined"},
		{"exited_block_let_pollutes_no_globalthis",
			`with ({}) { { let nQ = 1; try { eval("{ function nQ(){} }") } catch (e) {} } }` +
				` String(Object.getOwnPropertyNames(globalThis).indexOf("nQ") >= 0);`,
			"false"},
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
