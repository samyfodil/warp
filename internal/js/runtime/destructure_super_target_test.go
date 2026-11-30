package runtime

import "testing"

// setterBase is the shared preamble for TestSuperPropertyDestructuringTarget: a prototype carrying
// two setters that log, plus two data properties for the rows that READ through super.
const setterBase = `var log = [];
var base = { set p(v) { log.push("p=" + v) }, set q(v) { log.push("q=" + v) }, k: "kk", d: "DD" }; `

// TestSuperPropertyDestructuringTarget: DestructuringAssignmentTarget is a LeftHandSideExpression and
// SuperProperty is one (13.15.5.5, AssignmentElement : DestructuringAssignmentTarget Initializer_opt),
// so `[super.p] = [7]` evaluates the super reference and does a [[Set]] through the home object's
// prototype, which fires the INHERITED setter with `this` as the receiver. patternOf (parser.go) must
// accept *ast.SuperMemberExpr for a super leaf in destructuring and for-in/of target positions.
//
// ast.SuperMemberPat folds into the pre-evaluated assignTargetRef, so the super reference (GetThisBinding,
// super base, ToPropertyKey of a computed key) is captured BEFORE the iterator is stepped, as for an
// ordinary member target (key_before_iterator). The super scanners (super_scan.go) also walk the Target /
// for-in-of Pat: a SuperMemberPat leaf is a super reference, and the enclosing member needs a
// [[HomeObject]]. The rows that genuinely need the walk are the CLASS ones, class_method and class_static.
//
// Every row checked against node 23.11 and bun 1.3.13.
func TestSuperPropertyDestructuringTarget(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"array_target", setterBase + `var o = {__proto__: base, m() { [super.p] = [7] }}; o.m(); log.join(",")`, "p=7"},
		{"object_target", setterBase + `var o = {__proto__: base, m() { ({x: super.p} = {x: 2}) }}; o.m(); log.join(",")`, "p=2"},
		{"with_default", setterBase + `var o = {__proto__: base, m() { [super.p = 3] = [] }}; o.m(); log.join(",")`, "p=3"},
		{"forof_head", setterBase + `var o = {__proto__: base, m() { for (super.p of [4]) {} }}; o.m(); log.join(",")`, "p=4"},
		{"forin_head", setterBase + `var o = {__proto__: base, m() { for (super.p in {z: 1}) {} }}; o.m(); log.join(",")`, "p=z"},
		{"computed", setterBase + `var o = {__proto__: base, m() { var k = "q"; [super[k]] = [5] }}; o.m(); log.join(",")`, "q=5"},
		{"rest_target",
			`var log = []; var base = {set p(v) { log.push(JSON.stringify(v)) }};
			 var o = {__proto__: base, m() { [...super.p] = [6, 7] }}; o.m(); log.join(",")`, "[6,7]"},
		{"object_rest_target",
			`var log = []; var base = {set p(v) { log.push(JSON.stringify(v)) }};
			 var o = {__proto__: base, m() { ({...super.p} = {a: 1}) }}; o.m(); log.join(",")`, `{"a":1}`},
		{"class_method",
			`var log = []; class B { set r(v) { log.push("r=" + v) } }
			 class D extends B { m() { [super.r] = [6] } } new D().m(); log.join(",")`, "r=6"},
		{"class_static",
			`var log = []; class B { static set s(v) { log.push("s=" + v) } }
			 class D extends B { static m() { [super.s] = [8] } } D.m(); log.join(",")`, "s=8"},
		// super is lexical, so an arrow inside the method sees the method's [[HomeObject]].
		{"in_arrow",
			setterBase + `var o = {__proto__: base, m() { var f = () => { [super.p] = [11] }; f() }}; o.m(); log.join(",")`,
			"p=11"},
		{"nested_pattern",
			setterBase + `var o = {__proto__: base, m() { ({a: {b: super.p}} = {a: {b: 12}}) }}; o.m(); log.join(",")`,
			"p=12"},
		{"no_value_undefined",
			setterBase + `var o = {__proto__: base, m() { [super.p] = [] }}; o.m(); log.join(",")`, "p=undefined"},
		// AssignmentElement step 1 evaluates the target's Reference BEFORE the iterator is stepped, so a
		// side-effecting computed key runs first — and exactly once.
		{"key_before_iterator",
			`var log = []; var base = {set p(v) { log.push("set:" + v) }};
			 function key(k) { log.push("key:" + k); return k }
			 var it = {s: 0, [Symbol.iterator]() { var self = this;
			   return {next() { log.push("next"); self.s++; return {value: self.s, done: false} }} }};
			 var o = {__proto__: base, m() { [super[key("p")]] = it }}; o.m(); log.join(",")`,
			"key:p,next,set:1"},
		// With no inherited setter the [[Set]] lands as an own property of the RECEIVER (`this`), not
		// of the home object's prototype.
		{"own_property_when_no_setter",
			`var base = {}; var o = {__proto__: base, m() { [super.w] = [3]; return this.w + "," + (base.w === undefined) }}; o.m()`,
			"3,true"},
		// Second hole: a super reference reachable only through a pattern (a member leaf's key, or an
		// element default) — no SuperMemberPat involved.
		{"member_leaf_with_super_key",
			setterBase + `var t = {}; var o = {__proto__: base, m() { [t[super.k]] = [1]; return "t.kk=" + t.kk }}; o.m()`,
			"t.kk=1"},
		{"default_uses_super",
			setterBase + `var o = {__proto__: base, m() { var x; [x = super.d] = []; return "x=" + x }}; o.m()`, "x=DD"},
		{"generator_method",
			setterBase + `var o = {__proto__: base, *m() { [super.p] = [13]; yield 1 }}; o.m().next(); log.join(",")`,
			"p=13"},

		// ── NEGATIVE rows: what must NOT change ──────────────────────────────────────────
		// Plain super assignment; the setter swallows the value, so the read is undefined.
		{"plain_super_assign",
			`var log = []; var base = {set p(v) { log.push(v) }};
			 var o = {__proto__: base, m() { super.p = 1; return super.p }}; log.push(String(o.m())); log.join(",")`,
			"1,undefined"},
		// super is still illegal outside a method, and still illegal as a BINDING target. This row only
		// covers the eval PROGRAM top level (compiler.go's evalLexicalUse). Every other
		// outside-a-method context — a plain function declaration / expression, a function nested in a
		// method, a class field's plain-function initializer — is pinned by
		// TestSuperPropertyRequiresHomeObjectContext, which is what actually enforces the early error.
		{"super_outside_method_rejected",
			`var r; try { r = String(eval("[super.p] = [1]")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"super_in_binding_rejected",
			`var r; try { r = String(eval("var o = {m(){ var [super.p] = [1] }}; 1")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// The two leaf kinds that route through storeAssignTargetRef / PrivateFieldSet.
		{"plain_member_target", `var o = {}; [o.a] = [5]; String(o.a)`, "5"},
		{"private_member_target", `class C { #x; m(v) { [this.#x] = [v]; return this.#x } } String(new C().m(9))`, "9"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
