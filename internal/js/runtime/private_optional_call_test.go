package runtime

import "testing"

// TestOptionalCallOfPrivateMember pins that `o?.#m()` short-circuits on a nullish base.
//
// ChainEvaluation for `OptionalChain : ?. Arguments` (and for the `?. PrivateIdentifier Arguments`
// spelling) evaluates the base first and, if it is undefined or null, returns undefined for the
// WHOLE chain — the call never happens and its arguments are never evaluated.
//
// The CallExpr compiler (internal/compiler/compiler.go) has one arm per callee shape. Both MemberExpr
// arms (`a?.b()`, `a?.[k]()`) compile the receiver and then call fc.optShortCircuit(this) when the
// step is Optional. The `*ast.PrivateMemberExpr` arm must do the same; without it the receiver is compiled and goes
// straight to OpMov + OpGetPrivate/OpGetPrivateMethod, so the brand check runs on null and throws
// "Cannot read properties of null (reading '#x')". Only the optional CALL of a
// private member is affected: the plain read `o?.#x` (the PrivateMemberExpr case in compileExpr)
// and the public `o?.m()` short-circuit.
//
// ABLATION: delete the `if pm.Optional { fc.optShortCircuit(this) }` two-liner from the
// PrivateMemberExpr arm of the CallExpr compiler and every "nullish" row below fails with that
// TypeError out of evalStr's run step.
//
// Every row was diffed against node 23.11 and bun 1.3.13, which agree with each other on all of them.
// ZZ_TIER=native / =emulator re-run the whole table on the lowered tiers (evalStr).
func TestOptionalCallOfPrivateMember(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// A nullish base short-circuits to undefined instead of brand-checking null.
		{"method, null base", `class A { #m(){ return 1 } run(o){ return o?.#m() } }
			"" + new A().run(null)`, "undefined"},
		{"method, undefined base", `class A { #m(){ return 1 } run(o){ return o?.#m() } }
			"" + new A().run(undefined)`, "undefined"},
		{"accessor returning a fn", `class A { get #p(){ return () => 3 } run(o){ return o?.#p() } }
			var a = new A(); "" + a.run(null) + "," + a.run(a)`, "undefined,3"},
		{"callable private FIELD", `class A { #f = () => 5; run(o){ return o?.#f() } }
			var a = new A(); "" + a.run(null) + "," + a.run(a)`, "undefined,5"},
		// A nullish link EARLIER in the chain short-circuits the private call too.
		// The base of the private call is an EARLIER link's undefined, not the chain's first operand —
		// `o?.a` is present but yields undefined, so the `?.#m()` step is the one that short-circuits.
		{"nullish inner link", `class A { #m(){ return 1 } run(o){ return o?.a?.#m() } }
			var a = new A(); "" + a.run({}) + "," + a.run(null)`, "undefined,undefined"},
		{"nullish result of a private call", `class A { #m(){ return null } run(){ return this.#m()?.#m() } }
			"" + new A().run()`, "undefined"},
		// The arguments must not be evaluated at all — short-circuiting the brand check but still
		// running the argument expressions would pass every value row above while staying observably
		// wrong. The short-circuit is emitted BEFORE the args compile, which is what this pins.
		{"args not evaluated", `var log = [];
			class A { #m(x){ log.push("m"); return x } run(o){ return o?.#m(log.push("arg")) } }
			var r = new A().run(null); "" + r + "|" + log.join(",")`, "undefined|"},

		// ── NEGATIVE rows: what must NOT change ─────────────────────────────────────────────────
		// A present base still calls the private method — the short-circuit is not a blanket skip.
		{"present base still calls", `class A { #m(){ return 1 } run(o){ return o?.#m() } }
			var a = new A(); "" + a.run(a)`, "1"},
		{"present base evaluates args", `var log = [];
			class A { #m(x){ log.push("m" + x); return x } run(o){ return o?.#m(7) } }
			var a = new A(); "" + a.run(a) + "|" + log.join(",")`, "7|m7"},
		// A NON-optional private call is untouched: a nullish or foreign receiver still throws the
		// brand TypeError. (`?.` is what short-circuits, not the private access.)
		{"non-optional foreign receiver throws", `class A { #m(){ return 1 } run(o){ return o.#m() } }
			try { new A().run({}); "no-throw" } catch (e) { "ERR:" + e.name }`, "ERR:TypeError"},
		{"non-optional null receiver throws", `class A { #m(){ return 1 } run(o){ return o.#m() } }
			try { new A().run(null); "no-throw" } catch (e) { "ERR:" + e.name }`, "ERR:TypeError"},
		// An optional read of a private member (never broken) still short-circuits.
		{"optional read still short-circuits", `class A { #x = 4; run(o){ return o?.#x } }
			var a = new A(); "" + a.run(null) + "," + a.run(a)`, "undefined,4"},
		// A present base whose private member is missing the BRAND still throws through `?.` — the
		// chain only short-circuits on nullish, never on "no such private element".
		{"optional call, foreign non-null base throws", `class A { #m(){ return 1 } run(o){ return o?.#m() } }
			try { new A().run({}); "no-throw" } catch (e) { "ERR:" + e.name }`, "ERR:TypeError"},
		// The public optional call is unchanged.
		{"public optional call", `class A { m(){ return 2 } run(o){ return o?.m() } }
			var a = new A(); "" + a.run(null) + "," + a.run(a)`, "undefined,2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evalStr(t, c.src); got != c.want {
				t.Fatalf("got %q, want %q\nsrc: %s", got, c.want, c.src)
			}
		})
	}
}
