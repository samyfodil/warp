package runtime

import "testing"

// TestDirectEvalSuperCallBindsCallerThis: `eval("super()")` in a derived constructor must bind the
// CALLER's `this`, not a copy that dies with the eval.
//
// A direct eval shares the caller's `this` binding: SuperCall step 8
// (`Perform ? thisER.BindThisValue(result)`) mutates the caller's function Environment Record.
// warp materialises the binding in the caller's FRAME (the `this` metadata slot, plus the
// derived-`this` box when the constructor exposes `this` to arrows) and gives the eval <main> a
// frame of its own, seeded with the caller's value.
//
// vm.evalThis (eval.go): runDirectEval publishes the frame that actually owns the shared
// binding for the duration of the eval's dispatch, and superCall retargets BindThisValue (the frame
// `this` slot AND the derived-`this` box) at that owner. The discriminator is FRAME IDENTITY (the
// running frame IS the eval <main>'s frame), which is why the with_ctor_unaffected row matters: a
// derived constructor lexically inside a `with` is EnvResolved too, so a flag-based discriminator
// would retarget ITS super() as well. thisOwnerFor passes ownership through an eval-in-eval.
//
// Every row was checked against node 23.11 and bun 1.3.13, which agree with the wants below.
func TestDirectEvalSuperCallBindsCallerThis(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the binding actually reaches the constructor ────────────────────────────────
		{"eval_super_basic",
			`class B {} class D extends B { constructor(){ eval("super()") } } String(new D() instanceof D)`,
			"true"},
		{"eval_super_then_this_write",
			`var out = ""; class B { constructor(){ out += "B;" } }
			 class D extends B { constructor(){ eval("super()"); out += "after;"; this.x = 1; out += "x=" + this.x + ";" } }
			 var d = new D(); out + "inst=" + (d instanceof D)`,
			"B;after;x=1;inst=true"},
		{"eval_super_with_args",
			`var out = ""; class B { constructor(a){ out += "B(" + a + ");" } }
			 class D extends B { constructor(){ eval("super(7)"); out += "t=" + (typeof this) + ";" } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"B(7);t=object;ok=true"},
		{"eval_super_spread",
			`var out = ""; class B { constructor(a,b){ out += "B(" + a + "," + b + ");" } }
			 class D extends B { constructor(){ eval("super(...[1,2])") } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"B(1,2);ok=true"},
		{"eval_super_writes_this_inside_eval",
			`class B {} class D extends B { constructor(){ eval("super(); this.x = 1") } }
			 var d = new D(); "x=" + d.x + ";ok=" + (d instanceof D)`,
			"x=1;ok=true"},
		{"eval_super_runs_field_init",
			`var out = ""; class B {} class D extends B { f = 5; constructor(){ eval("super()"); out += "f=" + this.f + ";" } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"f=5;ok=true"},
		{"eval_super_refreshes_this_box", // an arrow made BEFORE the eval reads `this` through the box
			`var out = ""; class B {} class D extends B { constructor(){ var g = () => this; eval("super()"); out += "arrow=" + (g() instanceof D) + ";" } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"arrow=true;ok=true"},
		{"eval_super_threads_new_target",
			`class B { constructor(){ this.nt = new.target.name } }
			 class D extends B { constructor(){ eval("super()") } } new D().nt`,
			"D"},
		{"eval_super_bound_after_abrupt_eval", // super() bound; the throw after it does not unbind
			`var out = ""; class B {}
			 class D extends B { constructor(){ try { eval("super(); throw new Error('x')") } catch (e) { out += "caught;" } out += "t=" + (typeof this) + ";" } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"caught;t=object;ok=true"},
		{"eval_in_eval_super", // ownership passes THROUGH the intermediate eval frame
			`var out = ""; class B {}
			 class D extends B { constructor(){ eval("eval('super()')"); out += "t=" + (typeof this) + ";" } }
			 var d = new D(); out + "ok=" + (d instanceof D)`,
			"t=object;ok=true"},

		// ── the eval's super() is a REAL BindThisValue, so a second one throws ───────────
		{"eval_super_double_throws",
			`var out = ""; class B {}
			 class D extends B { constructor(){ eval("super()"); try { super(); out += "no-throw;" } catch (e) { out += e.constructor.name + ";" } } }
			 try { new D(); out += "made;" } catch (e) { out += "err=" + e.constructor.name + ";" } out`,
			"ReferenceError;made;"},

		// ── NEGATIVE rows: nothing else about super() may move ──────────────────────────
		{"plain_super_unchanged",
			`class B { constructor(){ this.b = 1 } } class D extends B { constructor(){ super(); this.d = 2 } }
			 var d = new D(); "b=" + d.b + ";d=" + d.d`,
			"b=1;d=2"},
		{"plain_double_super_still_throws",
			`var out = ""; class B {}
			 class D extends B { constructor(){ super(); try { super(); out += "no-throw;" } catch (e) { out += e.constructor.name + ";" } } }
			 new D(); out`,
			"ReferenceError;"},
		{"missing_super_still_throws",
			`var out = ""; class B {} class D extends B { constructor(){} }
			 try { new D(); out += "made;" } catch (e) { out += e.constructor.name + ";" } out`,
			"ReferenceError;"},
		// THE DISCRIMINATOR ROW. A derived constructor lexically inside a `with` is EnvResolved — the same
		// role a direct-eval unit carries — so a retarget keyed on the FuncProto role (rather than on the
		// running frame being the eval <main>'s) would bind this constructor's `this` into whatever frame
		// vm.evalThis last named. It must keep binding its own.
		{"with_ctor_unaffected",
			`var out = ""; class B { constructor(){ this.b = 1 } }
			 with ({}) { class D extends B { constructor(){ super(); this.d = 2 } } var d = new D(); out += "b=" + d.b + ";d=" + d.d } out`,
			"b=1;d=2"},
		{"eval_super_prop_unchanged", // super.x in an eval was already right and must stay right
			`var out = ""; class B { m(){ return "Bm" } }
			 class D extends B { constructor(){ super(); out += eval("super.m()") } } new D(); out`,
			"Bm"},
		{"eval_in_eval_super_prop", // a NESTED eval inherits the caller's super context (no SyntaxError)
			`class B { m(){ return "Bm" } } class D extends B { m(){ return eval("eval('super.m()')") } } new D().m()`,
			"Bm"},
		{"eval_in_eval_new_target",
			`var out = ""; class B {} class D extends B { constructor(){ out += eval("eval('new.target.name')"); super() } } new D(); out`,
			"D"},
		{"eval_arrow_new_target", // an arrow in the eval source captures the CALLER's new.target
			`var out = ""; function F(){ out += "nt=" + eval("(() => (new.target ? new.target.name : 'undef'))()") + ";" }
			 new F(); F(); out`,
			"nt=F;nt=undef;"},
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

// TestDirectEvalSeesClassInnerName: a direct eval inside a class member resolves the class's own inner
// name binding, including from a STATIC initializer, where the outer binding is still in its TDZ.
//
// ClassDefinitionEvaluation initializes the inner name binding BEFORE any static element is
// evaluated. warp keeps it as a captured BOX (an upvalue for member closures), but a direct eval
// resolves free names through the runtime Environment Record chain, so compileClass also publishes
// the binding as a Declarative Environment Record, which needs the class-defining scope to own a
// lexEnv. computeEnvRoles' hostsClassEnv (enveval.go) marks a scope that evaluates a NAMED class
// whose member subtree owns a direct eval (for the program root: roles[nil] = EnvExpose ->
// topLevelEval); only such programs pay for it.
//
// Every row was checked against node 23.11 and bun 1.3.13, which agree with the wants below.
func TestDirectEvalSeesClassInnerName(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the static-initializer cases the outer binding's TDZ would break ──────────
		{"static_field_eval", `class A { static v = eval("typeof A") } String(A.v)`, "function"},
		{"static_block_eval", `var r = ""; class A { static { r = eval("typeof A") } } r`, "function"},
		{"static_field_eval_identity", `class A { static v = eval("A === A") ? "same" : "diff"; static w = typeof A } A.v + ";" + A.w`, "same;function"},
		// A named class EXPRESSION has no outer binding at all: "undefined" would be a wrong
		// VALUE rather than a throw.
		{"named_expr_static_field", `var C = class Q { static v = eval("typeof Q") }; String(C.v)`, "function"},
		{"named_expr_static_block", `var r = ""; var C = class Q { static { r = eval("typeof Q") } }; r`, "function"},
		{"named_expr_method", `var C = class Q { m(){ return eval("typeof Q") } }; new C().m()`, "function"},
		// The inner binding SHADOWS an outer one of the same name inside the body, and only there.
		{"inner_name_shadows_outer",
			`var A = 5; var C = class A { static v = eval("typeof A") }; C.v + ";" + (typeof A)`,
			"function;number"},

		// ── NEGATIVE rows: the surrounding bindings must not move ───────────────────────
		// The class's OUTER binding stays in its TDZ until the definition completes — publishing the
		// INNER one must not initialize it early.
		{"outer_binding_still_tdz",
			`var r = ""; try { r = String(A) } catch (e) { r = e.constructor.name }
			 class A { static v = eval("typeof A") } r + ";" + A.v`,
			"ReferenceError;function"},
		// The inner binding is IMMUTABLE (a const-like classBinding): an eval that assigns to it throws
		// in the class body's strict code.
		{"inner_name_is_immutable",
			`class A { static v = eval("try { A = 1; 'no-throw' } catch (e) { e.constructor.name }") } String(A.v)`,
			"TypeError"},
		// An ANONYMOUS class expression has no inner binding: `C` in the eval is the still-undefined
		// enclosing var, not the class.
		{"anonymous_expr_has_no_inner_name",
			`var C = class { static v = eval("typeof C") }; String(C.v)`,
			"undefined"},
		// Resolution WITHOUT an eval must stay byte-identical.
		{"static_field_no_eval", `class A { static v = typeof A } String(A.v)`, "function"},
		{"static_block_no_eval", `var r = ""; class A { static { r = typeof A } } r`, "function"},
		// An eval in an INSTANCE member runs after the definition completes and resolves through the
		// (by then initialized) outer binding; it must still work with the classEnv in between.
		{"instance_method_eval", `class A { m(){ return eval("typeof A") } } new A().m()`, "function"},
		{"instance_field_eval", `class A { f = eval("typeof A") } String(new A().f)`, "function"},
		// Inside a function the classEnv is already pushed (descHasOwner made the function EnvExpose);
		// that path must not change.
		{"in_function_static_field", `function f(){ class A { static v = eval("typeof A") } return A.v } String(f())`, "function"},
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
