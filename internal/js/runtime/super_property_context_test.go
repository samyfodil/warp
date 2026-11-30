package runtime

import "testing"

// TestSuperPropertyRequiresHomeObjectContext: `super.x` is a Syntax Error — reported at PARSE time —
// unless it sits somewhere that has a [[HomeObject]]. 15.2.1/15.3.1 state it as "It is a Syntax Error if
// FunctionBody (or FormalParameters) Contains SuperProperty" for a FunctionDeclaration / FunctionExpression,
// and 16.1.1/16.2.1.1 do the same for a Script's and a Module's top level. Contains treats a
// MethodDefinition, a class field initializer and a `static {}` block as their own super contexts (only
// their COMPUTED KEY belongs to the enclosing text), and an ArrowFunction as transparent.
//
// The check is the parser-level early error (internal/parser/supercheck.go). Without it a plain function
// EXPRESSION nested in a method would inherit the METHOD's [[HomeObject]] and fire the outer setter
// (fnexpr_in_method_no_leak returns `ok:base:2` instead of a SyntaxError).
// Every row checked against node.
func TestSuperPropertyRequiresHomeObjectContext(t *testing.T) {
	// evalNamed wraps src so a parse-time SyntaxError is observable as a value: the early error must
	// reject the whole nested program, not throw when the function is finally called.
	ev := func(src string) string {
		return `var r; try { r = String(eval(` + superSrcLit(src) + `)) } catch (e) { r = "E:" + e.name } r`
	}
	for _, c := range []struct{ name, src, want string }{
		// ── REGRESSION rows: super in a PATTERN outside a super context ──────────────────
		// node and bun report SyntaxError for every one.
		{"plainfn_array_pat", ev(`function f(){ [super.p] = [1] } "parsed"`), "E:SyntaxError"},
		{"plainfn_forof_pat", ev(`function f(){ for (super.p of [1]) {} } "parsed"`), "E:SyntaxError"},
		{"plainfn_object_pat", ev(`function f(){ ({a: super.p} = {a:1}) } "parsed"`), "E:SyntaxError"},
		{"plainfn_rest_pat", ev(`function f(){ [...super.p] = [1] } "parsed"`), "E:SyntaxError"},
		{"fndecl_in_method_pat",
			ev(`var o = { m(){ function inner(){ [super.p]=[1] } inner() } }; o.m(); "ran"`), "E:SyntaxError"},
		{"class_field_plainfn_pat",
			ev(`class C { f = function(){ [super.p] = [1] } } "parsed"`), "E:SyntaxError"},
		// THE MISCOMPILE. Without the early error this runs and returns "ok:base:2": the plain function
		// expression silently borrowed the enclosing method's [[HomeObject]] and fired base's setter.
		{"fnexpr_in_method_no_leak",
			ev(`var fired = "no";
			    var base = { set p(v){ fired = "base:" + v } };
			    var o = { __proto__: base, m(){ var g = function(){ [super.p] = [2] }; g() } };
			    o.m(); "ok:" + fired`), "E:SyntaxError"},

		// ── The same for an ordinary super reference ──────────
		{"plainfn_super_assign", ev(`function f(){ super.p = 1 } "parsed"`), "E:SyntaxError"},
		{"plainfn_super_read", ev(`function f(){ return super.p } "parsed"`), "E:SyntaxError"},
		{"plainfn_super_compound", ev(`function f(){ super.p += 1 } "parsed"`), "E:SyntaxError"},
		{"plainfn_super_update", ev(`function f(){ super.p++ } "parsed"`), "E:SyntaxError"},
		{"plainfn_param_default", ev(`function f(a = super.p){} "parsed"`), "E:SyntaxError"},
		{"fnexpr_in_class_method",
			ev(`class B { get p(){ return 1 } }
			    class C extends B { m(){ var g = function(){ return super.p }; return g() } } "parsed"`), "E:SyntaxError"},
		{"plainfn_in_getter", ev(`var o = { get g(){ return function(){ return super.p } } }; "parsed"`), "E:SyntaxError"},
		{"toplevel_super", ev(`super.p`), "E:SyntaxError"},
		{"toplevel_arrow_super", ev(`var g = () => super.p; "parsed"`), "E:SyntaxError"},
		{"generator_fn_super", ev(`function* g(){ super.p = 1 } "parsed"`), "E:SyntaxError"},
		{"async_fn_super", ev(`async function g(){ super.p = 1 } "parsed"`), "E:SyntaxError"},
		// ClassTail Contains propagates a class member's COMPUTED KEY to the enclosing text, so this is a
		// Syntax Error even though the class body itself is a super context. (node agrees; bun parses it
		// — the one row here where the two oracles split, and the spec is with node.)
		{"computed_class_key_in_plainfn", ev(`function f(){ class D { [super.k](){} } } "parsed"`), "E:SyntaxError"},
		{"computed_objlit_key_in_plainfn", ev(`function f(){ var t = { [super.k]: 1 } } "parsed"`), "E:SyntaxError"},
		{"class_heritage_in_plainfn", ev(`function f(){ class D extends super.P {} } "parsed"`), "E:SyntaxError"},

		// ── POSITIVE rows: everywhere super IS legal must keep working ───────────────────
		{"objlit_method", `var base = {p:3}; var o = {__proto__: base, m(){ return super.p }}; String(o.m())`, "3"},
		{"objlit_getter", `var base = {p:9}; var o = {__proto__: base, get g(){ return super.p }}; String(o.g)`, "9"},
		{"objlit_setter", `var base = {p:1}; var o = {__proto__: base, set s(v){ this.got = super.p + v }}; o.s = 1; String(o.got)`, "2"},
		{"objlit_generator_method", `var base = {p:"g"}; var o = {__proto__: base, *m(){ yield super.p }}; o.m().next().value`, "g"},
		{"objlit_computed_method", `var base = {p:"ck"}; var k = "m"; var o = {__proto__: base, [k](){ return super.p }}; o.m()`, "ck"},
		{"class_method", `class B { get p(){ return 1 } } class D extends B { m(){ return super.p } } String(new D().m())`, "1"},
		{"class_static_method", `class B { static s(){ return "s" } } class D extends B { static t(){ return super.s() } } D.t()`, "s"},
		{"class_private_method", `class B { p(){ return "pm" } } class D extends B { #m(){ return super.p() } go(){ return this.#m() } } new D().go()`, "pm"},
		{"class_field_init", `class B {} B.prototype.q = 7; class D extends B { f = super.q } String(new D().f)`, "7"},
		{"class_static_field", `class B {} B.z = 5; class D extends B { static r = super.z } String(D.r)`, "5"},
		{"class_static_block", `class B {} B.z = 4; class D extends B { static r; static { D.r = super.z } } String(D.r)`, "4"},
		{"derived_ctor", `class B { constructor(){} } B.prototype.p = "dc"; class D extends B { constructor(){ super(); this.y = super.p } } new D().y`, "dc"},
		// A derived constructor's parameter default IS a super context (it parses) — the ReferenceError
		// is the runtime this-TDZ, raised by MakeSuperPropertyReference's GetThisBinding before super().
		{"ctor_param_default_this_tdz",
			`class B {} B.prototype.d = 12; class D extends B { constructor(a = super.d){ super(); this.a = a } }
			 var r; try { r = String(new D().a) } catch (e) { r = "E:" + e.name } r`, "E:ReferenceError"},
		{"arrow_in_method", `var base = {p:"a"}; var o = {__proto__: base, m(){ return (() => super.p)() }}; o.m()`, "a"},
		{"arrow_in_arrow_in_method", `var base = {p:"aa"}; var o = {__proto__: base, m(){ return (()=>(()=>super.p)())() }}; o.m()`, "aa"},
		{"arrow_in_field_init", `class B {} B.prototype.p = "fi"; class D extends B { f = () => super.p } new D().f()`, "fi"},
		{"method_param_default", `var base = {d:11}; var o = {__proto__: base, m(a = super.d){ return a }}; String(o.m())`, "11"},
		{"method_pattern_param_default", `var base = {d:6}; var o = {__proto__: base, m({a = super.d} = {}){ return a }}; String(o.m())`, "6"},
		{"computed_class_key_in_method",
			`var base = {k:"zz"}; var o = {__proto__: base, m(){ class D { [super.k](){ return "hit" } } return new D().zz() }}; o.m()`, "hit"},
		{"class_heritage_in_method",
			`class P {} var base = {P: P}; var o = {__proto__: base, m(){ class D extends super.P {} return typeof D }}; o.m()`, "function"},
		{"nested_class_in_method",
			`class B { get p(){ return "nb" } } class C extends B { m(){ class D extends B { n(){ return super.p } } return new D().n() } } new C().m()`, "nb"},
		{"labeled_for_in_method", // `i++` has a nil member Target: the walk must not deref it
			`var base = {p:"lp"}; var o = {__proto__: base, m(){ L: for (var i = 0; i < 1; i++) { return super.p } }}; o.m()`, "lp"},

		// ── Direct eval: the CALLER's context governs the eval's TOP level ───────────────
		// … so a method's eval may say super.p (the compiler's evalLexicalUse decides that), but a
		// non-arrow function nested INSIDE the eval'd source can never carry super, whoever called it.
		{"eval_super_in_method", `var base = {p:"ev"}; var o = {__proto__: base, m(){ return eval("super.p") }}; o.m()`, "ev"},
		{"eval_arrow_in_method", `var base = {p:"ea"}; var o = {__proto__: base, m(){ return eval("(() => super.p)()") }}; o.m()`, "ea"},
		{"eval_plainfn_in_method",
			`var base = {p:1}; var o = {__proto__: base, m(){ try { eval("var f = function(){ super.p }"); return "parsed" } catch (e) { return "E:" + e.name } }}; o.m()`,
			"E:SyntaxError"},
		{"eval_super_in_plainfn",
			`function f(){ try { eval("super.p"); return "parsed" } catch (e) { return "E:" + e.name } } f()`,
			"E:SyntaxError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// superSrcLit renders a Go string as a JavaScript single-quoted-free double-quoted literal for embedding
// in an eval(): newlines become spaces (the sources here are statement-separated already) and the two
// characters that would end or escape the literal are escaped.
func superSrcLit(s string) string {
	out := make([]byte, 0, len(s)+2)
	out = append(out, '"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\':
			out = append(out, '\\', s[i])
		case '\n', '\t':
			out = append(out, ' ')
		default:
			out = append(out, s[i])
		}
	}
	return string(append(out, '"'))
}
