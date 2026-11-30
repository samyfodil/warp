package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// A `with` object Environment Record is the OUTER record of the body's declarative Environment Record,
// not the other way round:
//
//	with (obj) { let y = 7; y }
//	                  ↑ declarative env  ← ResolveBinding finds THIS first
//	ObjectEnvRec(obj) ← only consulted when the name is not bound in any nearer record
//
// So a let / const / class / catch-parameter / loop-head / block-function / using binding declared
// inside the body shadows the with object completely: the object's `has` trap and its @@unscopables
// getter do not run for that name, and reads, writes, updates, `delete` and `typeof` all target the
// inner binding (including its TDZ and const-ness).
//
// test262 has no coverage for this, so the table is a distilled differential against Node. Every
// expectation matches Node except `using declaration` (Node 23 has no `using`). Shapes where V8
// itself is wrong live in TestWithUpdateReferenceOnce and are written against the spec: V8 skips the
// GetBindingValue/SetMutableBinding HasProperty re-checks and re-resolves an update expression's
// reference, while test262 asserts the other way (statements/with/get-binding-value-*-with-proxy-env.js,
// expressions/postfix-increment/S11.3.1_A5_T1.js).
func TestWithInnerDeclarationShadowsObject(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// ── the declaration forms ──────────────────────────────────────────────────────────────
		{"let", `(function(){ with ({y:1}) { let y = 7; return y } })()`, value.Number(7)},
		{"let object pattern", `(function(){ with ({y:1}) { let {y} = {y:7}; return y } })()`, value.Number(7)},
		{"let array pattern", `(function(){ with ({y:1}) { let [y] = [7]; return y } })()`, value.Number(7)},
		{"const", `(function(){ with ({y:1}) { const y = 7; return y } })()`, value.Number(7)},
		{"class declaration", `(function(){ with ({C:1}) { class C {}; return typeof C === "function" ? 7 : 1 } })()`, value.Number(7)},
		{"catch parameter", `(function(){ with ({e:1}) { try { throw 7 } catch (e) { return e } } })()`, value.Number(7)},
		{"catch object pattern", `(function(){ with ({e:1}) { try { throw {e:7} } catch ({e}) { return e } } })()`, value.Number(7)},
		{"catch array pattern", `(function(){ with ({e:1}) { try { throw [7] } catch ([e]) { return e } } })()`, value.Number(7)},
		{"for-of let head", `(function(){ with ({p:1}) { for (let p of [7]) return p } })()`, value.Number(7)},
		{"for-of let pattern head", `(function(){ with ({p:1}) { for (let {p} of [{p:7}]) return p } })()`, value.Number(7)},
		{"for-of const head", `(function(){ with ({p:1}) { for (const p of [7]) return p } })()`, value.Number(7)},
		{"for-in let head", `(function(){ with ({k:1}) { for (let k in {ab:0}) return k.length * 7 / 2 } })()`, value.Number(7)},
		{"C-style for let head", `(function(){ var r; with ({i:1}) { for (let i = 7; i < 8; i++) r = i } return r })()`, value.Number(7)},
		{"block generator declaration", `(function(){ with ({g:1}) { function* g(){} return typeof g === "function" ? 7 : 1 } })()`, value.Number(7)},
		{"switch case let", `(function(){ var r; with ({y:1}) { switch (0) { case 0: let y = 7; r = y } } return r })()`, value.Number(7)},
		{"using declaration", `(function(){ var r; with ({u:1}) { { using u = { [Symbol.dispose](){} }; r = typeof u === "object" ? 7 : 1 } } return r })()`, value.Number(7)},
		{"script-level, not function-level", `var r; with ({y:1}) { let y = 7; r = y } r`, value.Number(7)},

		// ── the nesting positions ──────────────────────────────────────────────────────────────
		{"nested block", `(function(){ with ({y:1}) { { let y = 7; return y } } })()`, value.Number(7)},
		{"if block", `(function(){ var r; with ({y:1}) { if (true) { let y = 7; r = y } } return r })()`, value.Number(7)},
		{"while block", `(function(){ var r; with ({y:1}) { while (true) { let y = 7; r = y; break } } return r })()`, value.Number(7)},
		{"try block", `(function(){ var r; with ({y:1}) { try { let y = 7; r = y } finally {} } return r })()`, value.Number(7)},
		{"finally block", `(function(){ var r; with ({y:1}) { try {} finally { let y = 7; r = y } } return r })()`, value.Number(7)},
		{"labelled block", `(function(){ var r; with ({y:1}) { lbl: { let y = 7; r = y } } return r })()`, value.Number(7)},
		{"loop body, per iteration", `(function(){ var r = ""; with ({y:1}) { for (var i = 0; i < 2; i++) { let y = i; r += y } r += y } return r === "011" ? 7 : 1 })()`, value.Number(7)},
		{"inner with shadowed by a let inside it", `(function(){ with ({x:1}) { with ({x:2}) { let x = 7; return x } } })()`, value.Number(7)},
		// The cut is per-with-scope, not global: the let sits INSIDE the outer with's body but OUTSIDE
		// the inner one's, so the inner object still shadows it and the outer one no longer does.
		{"mid-level let: inner object still wins", `(function(){ var r; with ({x:1}) { let x = 7; with ({x:2}) { r = x } } return r })()`, value.Number(2)},
		{"mid-level let: outer object cut", `(function(){ var r; with ({x:1}) { let x = 7; with ({z:0}) { r = x } } return r })()`, value.Number(7)},
		{"let in a block between two withs", `(function(){ var r; with ({x:1}) { { let x = 7; with ({z:0}) { r = x } } } return r })()`, value.Number(7)},

		// ── every access form, not just the read ───────────────────────────────────────────────
		{"write hits the binding", `(function(){ with ({y:1}) { let y = 0; y = 7; return y } })()`, value.Number(7)},
		{"write leaves the object alone", `(function(){ var o = {y:1}; with (o) { let y = 0; y = 7 } return o.y * 7 })()`, value.Number(7)},
		{"compound assignment", `(function(){ var o = {y:1}; with (o) { let y = 3; y += 4; return y * o.y } })()`, value.Number(7)},
		{"update ++ hits the binding", `(function(){ with ({y:1}) { let y = 6; y++; return y } })()`, value.Number(7)},
		{"update ++ leaves the object alone", `(function(){ var o = {y:1}; with (o) { let y = 6; y++ } return o.y * 7 })()`, value.Number(7)},
		{"update on a catch parameter", `(function(){ var o = {e:1}; with (o) { try { throw 6 } catch (e) { e++; return e * o.e } } })()`, value.Number(7)},
		{"callee resolution", `(function(){ with ({m:function(){ return 1 }}) { let m = function(){ return 7 }; return m() } })()`, value.Number(7)},
		{"typeof", `(function(){ with ({y:"s"}) { let y = 7; return typeof y === "number" ? 7 : 1 } })()`, value.Number(7)},
		{"delete is false, object untouched", `(function(){ var o = {y:1}; with (o) { let y = 0; return (delete y) === false && o.y === 1 ? 7 : 1 } })()`, value.Number(7)},
		{"destructuring assignment", `(function(){ var o = {y:1}; with (o) { let y = 0; ({y} = {y:7}); return y * o.y } })()`, value.Number(7)},
		{"array destructuring assignment", `(function(){ var o = {y:1}; with (o) { let y = 0; [y] = [7]; return y * o.y } })()`, value.Number(7)},
		{"rest destructuring assignment", `(function(){ var o = {y:1}; with (o) { let y = 0; [...y] = [1,2,3,4,5,6,7]; return y.length * o.y } })()`, value.Number(7)},
		{"for-of assignment head", `(function(){ var o = {y:1}; with (o) { let y = 0; for (y of [7]) {} return y * o.y } })()`, value.Number(7)},

		// ── TDZ and const-ness come with the binding ───────────────────────────────────────────
		{"read before the let throws", `(function(){ var r; with ({y:1}) { try { y } catch (e) { r = e instanceof ReferenceError ? 7 : 1 } let y = 0 } return r })()`, value.Number(7)},
		{"read before the const throws", `(function(){ var r; with ({y:1}) { try { y } catch (e) { r = e instanceof ReferenceError ? 7 : 1 } const y = 0 } return r })()`, value.Number(7)},
		{"read before the class throws", `(function(){ var r; with ({C:1}) { try { C } catch (e) { r = e instanceof ReferenceError ? 7 : 1 } class C {} } return r })()`, value.Number(7)},
		{"update before the let throws", `(function(){ var r; with ({y:1}) { try { y++ } catch (e) { r = e instanceof ReferenceError ? 7 : 1 } let y = 0 } return r })()`, value.Number(7)},
		{"assignment to the const throws", `(function(){ with ({y:1}) { const y = 0; try { y = 9 } catch (e) { return e instanceof TypeError ? 7 : 1 } } })()`, value.Number(7)},
		{"update of the const throws", `(function(){ with ({y:1}) { const y = 0; try { y++ } catch (e) { return e instanceof TypeError ? 7 : 1 } } })()`, value.Number(7)},

		// ── the object is not merely outvoted, it is never CONSULTED ───────────────────────────
		{"no getter runs for a shadowed name", `(function(){ var n = 0; var o = { get y(){ n++; return 1 } };
			with (o) { let y = 0; y; y; y = 1; y++ } return n === 0 ? 7 : 1 })()`, value.Number(7)},
		{"no unscopables getter runs either", `(function(){ var n = 0; var o = { y: 1, get [Symbol.unscopables](){ n++; return null } };
			with (o) { let y = 0; y; y } return n === 0 ? 7 : 1 })()`, value.Number(7)},
		{"no proxy trap runs for a shadowed name", `(function(){ var log = [];
			var proxy = new Proxy({p:1}, { has: function(t,k){ log.push("has"); return Reflect.has(t,k) },
			                               get: function(t,k,r){ log.push("get"); return Reflect.get(t,k,r) },
			                               set: function(t,k,v,r){ log.push("set"); return Reflect.set(t,k,v,r) } });
			with (proxy) { let p = 0; p; p = 1; p++ }
			return log.length === 0 ? 7 : 1 })()`, value.Number(7)},

		// ── the negative controls: what must STILL resolve to the with object ──────────────────
		// `var` binds in the VARIABLE environment, which is outside the with — so the initializer is a
		// PutValue against the running environment and lands on the object, leaving the function's own
		// `y` untouched. This is the shape the cut must NOT swallow.
		{"var binds outside, so the object wins", `(function(){ var o = {y:0}; var r;
			with (o) { var y = 7; r = y } return r === 7 && o.y === 7 && y === undefined ? 7 : 1 })()`, value.Number(7)},
		{"a sibling block's let does not leak", `(function(){ var r; with ({y:7}) { { let y = 1 } r = y } return r })()`, value.Number(7)},
		{"a let OUTSIDE the with does not shadow", `(function(){ var r; { let y = 1; with ({y:7}) { r = y } } return r })()`, value.Number(7)},
		{"a write outside the with still hits the object", `(function(){ var o = {y:0}; { let y = 1; with (o) { y = 7 } } return o.y })()`, value.Number(7)},
		{"a function parameter does not shadow", `(function(y){ with ({y:7}) { return y } })(1)`, value.Number(7)},
		{"@@unscopables still blocks an unshadowed name", `(function(){ var y = 7; var r;
			with ({y:1, [Symbol.unscopables]:{y:true}}) { r = y } return r })()`, value.Number(7)},
		{"@@unscopables is irrelevant once shadowed", `(function(){ with ({y:1, [Symbol.unscopables]:{y:true}}) { let y = 7; return y } })()`, value.Number(7)},
		{"a method call still binds this to the object", `(function(){ var r; with ({n:7, m:function(){ return this.n }}) { let q = 0; r = m() } return r })()`, value.Number(7)},
		{"an ordinary with read is unchanged", `(function(){ var r; with ({y:7}) { r = y } return r })()`, value.Number(7)},
	}
	runTierCases(t, cases)
}

// An UpdateExpression inside `with` is `lhs = ToNumeric(GetValue(lhs)) ± 1` over ONE reference:
//
//	UpdateExpression : LeftHandSideExpression ++
//	  1. Let lhs be ? Evaluation of LeftHandSideExpression.   ← ResolveBinding: HasBinding + @@unscopables
//	  2. Let oldValue be ? ToNumeric(? GetValue(lhs)).        ← GetBindingValue: HasProperty, then Get
//	  4. Perform ? PutValue(lhs, newValue).                   ← SetMutableBinding: HasProperty, then Set
//
// Both HasProperty re-checks apply, as on the sibling `x op= 1` path (withAssign). V8 skips them and
// re-resolves the reference between read and write, so a differential against Node would score the
// wrong behavior as correct; test262 asserts the spec (expressions/postfix-increment/S11.3.1_A5_T1.js,
// which Node fails).
func TestWithUpdateReferenceOnce(t *testing.T) {
	// Only has/get/set are trapped, so Reflect.set's own [[GetOwnProperty]]/[[DefineOwnProperty]] on the
	// plain target object stay out of the log.
	const proxyEnv = `var log = [];
		var env = { p: 1 };
		var proxy = new Proxy(env, {
			has: function(t, k) { log.push("has"); return Reflect.has(t, k) },
			get: function(t, k, r) { log.push(typeof k === "symbol" ? "unsc" : "get"); return Reflect.get(t, k, r) },
			set: function(t, k, v, r) { log.push("set"); return Reflect.set(t, k, v, r) },
		});`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Both re-checks: has,unsc = HasBinding; has,get = GetBindingValue; has,set = SetMutableBinding.
		{"postfix ++ re-checks HasProperty on both sides", `(function(){ ` + proxyEnv + `
			with (proxy) { p++ }
			return log.join(",") === "has,unsc,has,get,has,set" ? 7 : 1 })()`, value.Number(7)},
		{"prefix ++ likewise", `(function(){ ` + proxyEnv + `
			with (proxy) { ++p }
			return log.join(",") === "has,unsc,has,get,has,set" ? 7 : 1 })()`, value.Number(7)},
		{"postfix -- likewise", `(function(){ ` + proxyEnv + `
			with (proxy) { p-- }
			return log.join(",") === "has,unsc,has,get,has,set" ? 7 : 1 })()`, value.Number(7)},
		// The reference is created ONCE: a name absent from the with object resolves past it to the
		// global on the FIRST HasBinding, and the write does not ask the object again.
		{"a name not on the object asks once", `(function(){ var log = [];
			var proxy = new Proxy({}, { has: function(t,k){ log.push("has"); return Reflect.has(t,k) } });
			var q = 1;
			with (proxy) { q++ }
			return log.join(",") === "has" && q === 2 ? 7 : 1 })()`, value.Number(7)},

		// test262 S11.3.1_A5_T1 / _T2: the getter deletes the binding between the read and the write.
		// PutValue still targets the object the reference resolved to (recreating the property), and the
		// surrounding function binding is untouched.
		{"a getter that deletes the binding: write recreates it", `(function(){
			var x = 0; var scope = { get x(){ delete this.x; return 2 } };
			with (scope) { x++ }
			return scope.x === 3 && x === 0 ? 7 : 1 })()`, value.Number(7)},
		{"same for prefix", `(function(){
			var x = 0; var scope = { get x(){ delete this.x; return 2 } };
			with (scope) { ++x }
			return scope.x === 3 && x === 0 ? 7 : 1 })()`, value.Number(7)},
		// When @@unscopables' getter is what deletes it, the read falls into GetBindingValue step 3
		// (HasProperty is now false, S is false → undefined, so oldValue is NaN) but the reference is
		// still the object's, so the write recreates the property as NaN. V8 instead re-resolves and
		// writes NaN to the outer binding, leaving scope.x absent.
		{"same when @@unscopables deletes it", `(function(){
			var x = 0; var scope = { x: 2, get [Symbol.unscopables](){ delete scope.x; return null } };
			with (scope) { x++ }
			return Number.isNaN(scope.x) && x === 0 ? 7 : 1 })()`, value.Number(7)},

		// The controls: ordinary update semantics through a with object are unchanged.
		{"postfix yields the old value", `(function(){ var o = {p:7}; var r; with (o) { r = p++ } return r })()`, value.Number(7)},
		{"prefix yields the new value", `(function(){ var o = {p:6}; var r; with (o) { r = ++p } return r })()`, value.Number(7)},
		{"the object is updated", `(function(){ var o = {p:6}; with (o) { p++ } return o.p })()`, value.Number(7)},
		{"BigInt is preserved", `(function(){ var o = {p:6n}; with (o) { p++ } return o.p === 7n ? 7 : 1 })()`, value.Number(7)},
		{"a name not on the object updates the outer binding", `(function(){ var p = 6; with ({}) { p++ } return p })()`, value.Number(7)},
		{"the innermost with object holding the name wins", `(function(){ var a = {p:0}, b = {p:6};
			with (a) { with (b) { p++ } } return b.p * (a.p === 0 ? 1 : 0) })()`, value.Number(7)},
		{"@@unscopables routes the update past the object", `(function(){ var p = 6;
			with ({p:100, [Symbol.unscopables]:{p:true}}) { p++ } return p })()`, value.Number(7)},
	}
	runTierCases(t, cases)
}

// `typeof name` inside a `with` must consult the with object: typeof differs from a plain read only
// in what an unresolvable name does (undefined instead of a ReferenceError); a name the with object
// has is resolvable, so GetBindingValue runs in full and its getter is observable.
//
// The for-in/for-of head is the same: a simple-identifier assignment or `var` head is a
// ResolveBinding + PutValue against the running environment.
func TestWithTypeofAndForHeadTargetTheObject(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"typeof sees the with object", `(function(){ with ({y:"s"}) { return typeof y === "string" ? 7 : 1 } })()`, value.Number(7)},
		{"typeof at script level", `var r; with ({y:"s"}) { r = typeof y === "string" ? 7 : 1 } r`, value.Number(7)},
		{"typeof folded against a literal", `(function(){ with ({y:"s"}) { return (typeof y === "string") ? 7 : 1 } })()`, value.Number(7)},
		{"typeof runs the getter exactly once", `(function(){ var n = 0; var r;
			with ({ get y(){ n++; return "s" } }) { r = typeof y }
			return r === "string" && n === 1 ? 7 : 1 })()`, value.Number(7)},
		{"typeof of an unbound name is still undefined", `(function(){ with ({}) { return typeof zzUndeclared === "undefined" ? 7 : 1 } })()`, value.Number(7)},
		{"@@unscopables still routes typeof past the object", `(function(){ var y = "s";
			with ({y:1, [Symbol.unscopables]:{y:true}}) { return typeof y === "string" ? 7 : 1 } })()`, value.Number(7)},

		{"for-of assignment head writes the object", `(function(){ var o = {y:0}; with (o) { for (y of [7]) {} } return o.y })()`, value.Number(7)},
		{"for-in assignment head writes the object", `(function(){ var o = {y:0}; with (o) { for (y in {ab:0}) {} } return o.y === "ab" ? 7 : 1 })()`, value.Number(7)},
		{"for-of var head writes the object", `(function(){ var o = {y:0}; with (o) { for (var y of [7]) {} } return o.y })()`, value.Number(7)},
		{"for-in var head writes the object", `(function(){ var o = {y:0}; with (o) { for (var y in {ab:0}) {} } return o.y === "ab" ? 7 : 1 })()`, value.Number(7)},
		{"for-of assignment head, name not on the object", `(function(){ var y = 0; with ({}) { for (y of [7]) {} } return y })()`, value.Number(7)},
	}
	runTierCases(t, cases)
}
