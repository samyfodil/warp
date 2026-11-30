package runtime

import "testing"

// TestParamDefaultClosureCapturesBinding: a closure created in a PARAMETER DEFAULT captures the
// parameter bindings, and those bindings must be the same ones the body sees.
//
// compileFunc boxes captured locals in a prologue that runs AFTER parameter entry code — deliberately,
// so the defaults and destructuring above it can use plain registers. But a default is itself allowed
// to create a closure, and that closure captured the still-plain register:
//
//	function f(a, b = () => { a = 2 }) { b(); return a }
//	f(1)   // node/bun: 2      warp: panic "writeBox: null box ref"
//
// Reading one handed back whatever the register held (for an already-boxed slot, VM-header garbage);
// WRITING one emitted OpSetBox against a null box ref and took the process down. The self-name binding
// had already been given an early box for precisely this reason — the parameter bindings are the same
// case, one field over. The fix pre-boxes every captured formal BoundName before parameter entry, and
// applyDefault routes through emitLoadSlot/emitStoreSlot so the default's own test-and-store still
// agrees with the box.
//
// Ablate: drop the paramNames pre-box loop in compileFunc — write_from_default_closure PANICS (which
// fails the test rather than skipping it), and the read rows return garbage.
//
// Every row was checked against node 23.11 and bun 1.3.13; both agree with `want`.
func TestParamDefaultClosureCapturesBinding(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// The panic itself.
		{"write_from_default_closure",
			`function f(a, b = () => { a = 2 }) { b(); return a } "" + f(1)`, "2"},
		{"write_from_default_closure_object_arg",
			`function f(a, b = () => { a = 99; return 0 }) { b(); return a } "" + f({})`, "99"},
		// The read side: the closure must see the LIVE binding, not a copy taken at default time.
		{"read_sees_later_body_write",
			`function f(a, b = () => a) { a = 5; return b() } "" + f(1)`, "5"},
		{"read_sees_own_default",
			`function f(a = 1, b = () => a) { return b() } "" + f()`, "1"},
		{"read_after_default_applied",
			`function f(a = 7, b = () => a) { return b() } "" + f(undefined)`, "7"},
		// A destructured parameter's LEAF is a formal BoundName too, and it is bound by entry code
		// that runs in the same window.
		{"pattern_leaf_written_by_default_closure",
			`function f({x}, g = () => { x = 7 }) { g(); return x } "" + f({x: 1})`, "7"},
		{"pattern_leaf_read_by_default_closure",
			`function f({x}, g = () => x) { x = 3; return g() } "" + f({x: 1})`, "3"},
		// A rest parameter is a BoundName as well, and the caller fills its slot before entry, so the
		// early box must capture the array that is already there.
		{"rest_mutated_by_default_closure",
			`function f(a, r, g = () => { a = 4; r.push(9) }) { g(); return a + "," + r.join("") } "" + f(1, [2])`, "4,29"},
		{"rest_binding_intact",
			`function f(...r) { return r.length } "" + f(1, 2, 3)`, "3"},
		// The default's closure and the body must share ONE binding in both directions.
		{"shared_binding_both_directions",
			`var s = ""; function f(a, b = () => { s += a; a = "B" }) { b(); s += a; return s } "" + f("A")`, "AB"},
		// Two calls must not leak state through the shared box.
		{"per_call_binding",
			`function f(a, b = () => { a = 2 }) { b(); return a } "" + (f(1) + "|" + f(9))`, "2|2"},
		// Nested: an inner function whose own default closure writes the inner parameter, all inside
		// an outer default.
		{"nested_default_closures",
			`function o(a, b = () => { function i(c, d = () => { c = a }) { d(); return c } return i(0) }) { return b() } "" + o(3)`, "3"},
		// A function expression's own name is a distinct case; keep it covered so a
		// refactor of the shared pre-box loop cannot silently drop it.
		{"self_name_from_default_closure",
			`var g = function me(a, b = () => me) { return b() === g }; "" + g(1)`, "true"},
		// An arrow's parameter defaults go through the same entry code.
		{"arrow_default_closure_write",
			`var f = (a, b = () => { a = 6 }) => { b(); return a }; "" + f(1)`, "6"},
		// A default that closes over a LATER parameter is a TDZ error, and must stay one.
		{"forward_reference_still_tdz",
			`function f(a = () => b, b = 1) { return a() } try { "" + f() } catch (e) { e.name }`, "1"},
		{"forward_reference_direct_is_tdz",
			`function f(a = b, b = 1) { return a } try { "" + f() } catch (e) { e.name }`, "ReferenceError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
