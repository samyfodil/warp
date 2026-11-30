package runtime

// The direct-eval detector's walk must cover PATTERN DEFAULTS and `export` declarations.
//
// internal/compiler/enveval.go's evalWalker is the single AST walk behind three compile-time gates:
//
//	computeEnvRoles      which functions are EnvResolved / EnvExpose (so an eval there goes direct and
//	                     the frame carries an Environment Record chain)
//	lexEnvShape          whether a block / for-head / catch clause publishes its let/const/class to that
//	                     chain at all (OpPushBlockEnv)
//	compileProgram       whether a script <main> is topLevelEval, and whether a module <main> box-alls
//	                     its top-level locals (moduleTopEval): an unboxed register cannot be aliased
//	                     into an Environment Record
//
// A pattern default is ordinary code evaluated where it is written (`[q = eval("b")] = []` runs
// `eval("b")` in the block it sits in), so the walk must descend a for-in/for-of head's binding
// pattern, a *ast.DestructureAssign's TARGET, a declaration's Binding.Target, and *ast.ExportDecl.
//
// The two halves fail ASYMMETRICALLY if it does not. In a module <main> the EMISSION half
// (directEvalOK) is unconditional while the SCOPE half is walker-gated, so a module top-level eval in
// a pattern default resolves through a chain missing its block record and answers with an outer
// (even IMPORTED) binding instead of throwing. In an ordinary FUNCTION (the fn_* rows) the function
// is never EnvResolved, so the eval compiles as an indirect call and throws ReferenceError.
//
// Every row was checked against node 23.11 and bun 1.3.13 as an .mjs module in a fresh process,
// reading globalThis.__out after the import settles. Both agree with every `want` here EXCEPT
// spread_eval_is_direct (see its comment). export_const_sole_eval and export_default_sole_eval pin
// the export path without discriminating (EnvExpose publishes the binding either way).

import "testing"

func TestModuleEvalReachesPatternDefaultsAndExports(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── a module top-level eval inside a pattern default sees the block it is written in ──
		{"forof_head_pattern_default",
			`let r = ""; { let b = 7; for (const [z = eval("b")] of [[undefined]]) { r += z; } } globalThis.__out = r;`,
			"7"},
		{"forin_head_pattern_default",
			`let r = ""; { let b = 8; for (const { p = eval("b") } in { k: 1 }) { r += p; } } globalThis.__out = r;`,
			"8"},
		{"object_assign_pattern_default",
			`let r = ""; { let b = 9; let q; ({ p: q = eval("b") } = {}); r += q; } globalThis.__out = r;`,
			"9"},
		{"array_assign_pattern_default",
			`let r = ""; { let b = 6; let q; [q = eval("b")] = []; r += q; } globalThis.__out = r;`,
			"6"},
		{"var_decl_pattern_default",
			`let r = ""; { let b = 4; let [v = eval("b")] = []; r += v; } globalThis.__out = r;`,
			"4"},
		{"nested_pattern_default",
			`let r = ""; { let b = 11; let q; [[q = eval("b")]] = [[]]; r += q; } globalThis.__out = r;`,
			"11"},
		{"object_pattern_computed_key",
			`let r = ""; { let k = "kk"; let q; ({ [eval("k")]: q } = { kk: 12 }); r += q; } globalThis.__out = r;`,
			"12"},
		{"catch_pattern_default",
			`let r = ""; { let b = 13; try { throw []; } catch ([c = eval("b")]) { r += c; } } globalThis.__out = r;`,
			"13"},
		{"forof_var_pattern_default",
			`let r = ""; { let b = 14; for (var [vz = eval("b")] of [[undefined]]) { r += vz; } } globalThis.__out = r;`,
			"14"},
		{"labeled_block_pattern_default",
			`let r = ""; lbl: { let b = 1; for (const [z = eval("b")] of [[undefined]]) { r += z; } } globalThis.__out = r;`,
			"1"},
		// The eval WRITES the block binding it resolved, so the record really is the live one.
		{"pattern_default_writes_block",
			`let r = ""; { let b = 1; let q; [q = eval("b = 42")] = []; r += q + ":" + b; } globalThis.__out = r;`,
			"42:42"},

		// ── a SHADOWING outer binding makes the same defect return a plausible wrong VALUE ──
		{"pattern_default_shadows_module_let",
			`let b = 1; let r = ""; { let b = 7; for (const [z = eval("b")] of [[undefined]]) { r += z; } } globalThis.__out = r;`,
			"7"},
		{"pattern_default_shadows_module_var",
			`var b = 1; let r = ""; { let b = 7; let q; ({ p: q = eval("b") } = {}); r += q; } globalThis.__out = r;`,
			"7"},
		{"pattern_default_shadows_for_head",
			`let i = 99; let r = ""; for (let i = 0; i < 2; i++) { let q; [q = eval("i")] = []; r += q; } globalThis.__out = r;`,
			"01"},
		{"pattern_default_shadows_catch_param",
			`let e = 1; let r = ""; try { throw 5; } catch (e) { let q; [q = eval("e")] = []; r += q; } globalThis.__out = r;`,
			"5"},
		// The worst shape in the family: the eval answered with the IMPORTED binding.
		{"pattern_default_shadows_import",
			`import { a } from "dep.js"; let r = ""; { let a = 100; let q; [q = eval("a")] = []; r += q; } globalThis.__out = r;`,
			"100"},
		// The block already had a nested arrow, so it got a record, but only the names the arrow
		// captured were boxed. Reaching `f` too takes the moduleTopEval box-all.
		{"pattern_default_needs_box_all",
			`let r = ""; { let b = 3; const f = () => b; let q; [q = eval("b + f()")] = []; r += q; } globalThis.__out = r;`,
			"6"},

		// ── the same shapes in an ordinary FUNCTION, which must be EnvResolved ──
		{"fn_array_assign_default",
			`function f(){ let a = 5; { let a = 100; let q; [q = eval("a")] = []; return q; } } globalThis.__out = String(f());`,
			"100"},
		{"fn_forof_pattern_default",
			`function f(){ let b = 1; let r = ""; { let b = 7; for (const [z = eval("b")] of [[undefined]]) { r += z; } } return r; }` +
				` globalThis.__out = f();`,
			"7"},
		{"fn_for_head_assign_default",
			`function f(){ let i = 99; let r = ""; for (let i = 0; i < 2; i++) { let q; [q = eval("i")] = []; r += q; } return r; }` +
				` globalThis.__out = f();`,
			"01"},
		{"fn_object_pattern_default",
			`function f(){ let b = 1; { let b = 9; let q; ({ p: q = eval("b") } = {}); return q; } } globalThis.__out = String(f());`,
			"9"},
		{"fn_no_outer_binding",
			`function f(){ let r = ""; { let bq = 7; for (const [z = eval("bq")] of [[undefined]]) { r += z; } } return r; }` +
				` globalThis.__out = f();`,
			"7"},
		{"arrow_pattern_default",
			`const g = () => { let b = 21; let q; [q = eval("b")] = []; return q; }; globalThis.__out = String(g());`,
			"21"},

		// ── `export` is a wrapper, not a boundary ────────────────────────────────────────────────
		// The *ast.FuncDecl of `export function f(){…}` must be reported as a child function.
		{"export_function_owns_eval",
			`export function ef(){ let a = 1; { let a = 2; return eval("a"); } } globalThis.__out = String(ef());`,
			"2"},
		// A named class needs its defining scope to publish the inner-name binding; the module <main>
		// only learns it must when it sees the eval, which sits behind `export`.
		{"export_class_static_init_eval",
			`export class EC { static v = eval("typeof EC"); } globalThis.__out = String(EC.v);`,
			"function"},
		{"export_const_sole_eval", `let mx = 1; export const ee = eval("mx"); globalThis.__out = String(ee);`, "1"},
		{"export_default_sole_eval", `let my = 2; export default eval("my"); globalThis.__out = String(my);`, "2"},

		// ── R2: `eval(...spread)` at module top level is a DIRECT eval ───────────────────────────
		// 13.3.6.1 step 3 keys on the CALLEE and its step 3.a.i is ArgumentListEvaluation, which covers a
		// SpreadElement, so a spread argument does not demote the call. test262's
		// language/expressions/call/eval-spread.js pins exactly that (it asserts the eval writes the
		// enclosing FUNCTION's `x`, and that the iterator is drained). bun/JSC agrees; node/V8 answers
		// ReferenceError here, a known V8 deviation. warp already chose this reading inside a function
		// (OpDirectEvalSpread), and a module <main> goes the same way; this row pins that choice.
		{"spread_eval_is_direct",
			`const c = 3; let r = ""; try { r += eval(...["c"]); } catch (e) { r += e.constructor.name; } globalThis.__out = r;`,
			"3"},

		// ── NEGATIVE / control rows: shapes the widened walk must NOT move ───────────────────────
		// The same pattern with no eval at all: nothing about the block's compilation may change.
		{"pattern_default_no_eval_control",
			`let r = ""; { let b = 7; let q; [q = b] = []; r += q; } globalThis.__out = r;`,
			"7"},
		// `(0, eval)` and `eval?.()` are indirect by 13.3.6.1 step 3, in a pattern default as anywhere
		// else: the block's `b` stays invisible to them.
		{"indirect_eval_in_pattern_default",
			`let r = ""; { let b = 7; let q; [q = (0, eval)("typeof b")] = []; r += q; } globalThis.__out = r;`,
			"undefined"},
		{"optional_eval_in_pattern_default",
			`let r = ""; { let b = 7; let q; [q = eval?.("typeof b")] = []; r += q; } globalThis.__out = r;`,
			"undefined"},
		// A direct eval still cannot see a binding that is not on the chain at all.
		{"pattern_default_undeclared_stays_reference_error",
			`let r = ""; { let b = 7; let q; try { [q = eval("nope_zz")] = []; r += q; } catch (e) { r += e.constructor.name; } }` +
				` globalThis.__out = r;`,
			"ReferenceError"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := moduleEvalOut(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
