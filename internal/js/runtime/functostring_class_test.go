package runtime

import "testing"

// TestClassCtorSourceText: ClassDefinitionEvaluation sets the class constructor's [[SourceText]] to the
// WHOLE class text, and Function.prototype.toString (20.2.3.5) step 1 returns it; `/^class/.test(String(A))`
// is the class-vs-function sniff real code relies on. The text is attributed to the constructor even
// when it is implicit.
//
// Ablate: drop `fc.c.nextSource = ce.Source` from compileClass.
func TestClassCtorSourceText(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"declaration_sniffs_as_a_class",
			`class A {} [/^class/.test(String(A)), String(A)].join(" | ")`, "true | class A {}"},
		{"anonymous_class_expression", `String(class { m(){} })`, "class { m(){} }"},
		{"explicit_constructor", `class C { constructor(a, b) { this.a = a; } } String(C)`,
			"class C { constructor(a, b) { this.a = a; } }"},
		// No explicit constructor on either side: the implicit base ctor and the synthesized derived
		// `constructor(...args){ super(...args) }` both report the class's text.
		{"derived_default_constructor", `class B {} class D extends B {} String(D)`,
			"class D extends B {}"},
		{"fields_included", `class B {} class D extends B { x = 1; } String(D)`,
			"class D extends B { x = 1; }"},
		{"static_block_included", `class S { static { this.z = 1; } } String(S) + "|" + S.z`,
			"class S { static { this.z = 1; } }|1"},
		// .prototype.constructor IS the class object, so it prints the same text.
		{"prototype_constructor", `class A { } String(A.prototype.constructor)`, "class A { }"},
		{"comments_and_spacing_verbatim",
			`class   /*hi*/ E  extends Object  { /* body */  m ( ) { return 1 } } String(E)`,
			"class   /*hi*/ E  extends Object  { /* body */  m ( ) { return 1 } }"},
		{"class_expression_in_a_function",
			`function mk() { return class Inner { p(){} }; } String(mk())`, "class Inner { p(){} }"},
		{"class_in_a_block", `var out; { class Blocked { q(){} } out = String(Blocked); } out`,
			"class Blocked { q(){} }"},
		{"round_trips_through_eval",
			`class Point { constructor(x) { this.x = x } getX() { return this.x } }
			 var Rebuilt = eval("(" + String(Point) + ")");
			 [String(new Rebuilt(7).getX()), String(Point).startsWith("class"), typeof Point].join("|")`,
			"7|true|function"},

		// A method/accessor keeps its own slice (from its key to its body's end), not the class's.
		{"methods_keep_their_own_source",
			`class M { get g(){ return 1 } static *sm(){} }
			 [String(Object.getOwnPropertyDescriptor(M.prototype, "g").get), String(M.sm)].join(" ## ")`,
			"get g(){ return 1 } ## *sm(){}"},
		{"private_method_keeps_its_own_source",
			`class P { #m(){ return 1 } run(){ return String(this.#m) } } [String(P), new P().run()].join(" ## ")`,
			"class P { #m(){ return 1 } run(){ return String(this.#m) } } ## #m(){ return 1 }"},
		// A function born inside a field initializer is its own function; it must not inherit the
		// class's text from the one-shot c.nextSource channel.
		{"field_initializer_functions_keep_their_own_source",
			`class F { s = function inner() { return 1 }; static t = () => 2; }
			 [String(new F().s), String(F.t)].join(" ## ")`,
			"function inner() { return 1 } ## () => 2"},
		{"named_class_expression", `var cls = class Named extends Object { }; String(cls)`,
			"class Named extends Object { }"},
		// A bound class has no [[SourceText]] of its own and stays on the NativeFunction fallback.
		// (Its exact spelling is implementation-defined, so only the marker is pinned.)
		{"bound_class_stays_native",
			`class A {} String(A.bind(null)).indexOf("[native code]") >= 0 ? "true" : "false"`, "true"},
		{"name_length_prototype_unchanged",
			`class A { constructor(q) {} } [A.name, A.length, typeof A.prototype].join("|")`,
			"A|1|object"},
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
