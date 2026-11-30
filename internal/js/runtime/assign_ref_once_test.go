package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// PutValue writes through the reference created before the right-hand side ran (AssignmentExpression steps 1 and 8).
// In an EnvResolved function (one containing a direct eval) a free-name write went through OpSetEnvName, which re-walks
// the Environment Record chain at store time, so in `x *= (eval("var x = 2"), 4)` the eval's fresh `var x` captured
// the write. OpGetEnvRef captures the resolution as a chain depth up front and OpSetEnvRef writes that record only.
// Env-mode functions never lower, but the cases run on all three tiers anyway.
func TestAssignUsesTheReferenceCreatedFirst(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// test262 S11.13.2_A6.*_T1: the compound assignment's write belongs to the outer x; the eval's nearer `var x` is only visible to the later read.
		{"compound *= writes the outer binding", `(function(){
			var x = 3;
			var innerX = (function(){ x *= (eval("var x = 2;"), 4); return x })();
			return innerX * 100 + x })()`, value.Number(212)}, // innerX 2, x 12

		// The same for every compound operator the A6 family covers; a few representatives suffice.
		{"compound ^= writes the outer binding", `(function(){
			var x = 1;
			var innerX = (function(){ x ^= (eval("var x = 2;"), 4); return x })();
			return innerX * 100 + x })()`, value.Number(205)}, // innerX 2, x 5
		{"compound += writes the outer binding", `(function(){
			var x = 1;
			var innerX = (function(){ x += (eval("var x = 2;"), 4); return x })();
			return innerX * 100 + x })()`, value.Number(205)}, // innerX 2, x 5
		{"compound >>= writes the outer binding", `(function(){
			var x = 16;
			var innerX = (function(){ x >>= (eval("var x = 2;"), 2); return x })();
			return innerX * 100 + x })()`, value.Number(204)}, // innerX 2, x 4

		// Also the simple assignment (S11.13.1_A6_T1/T2): its reference is created before the RHS too.
		{"simple = writes the outer binding", `(function(){
			var x = 0;
			var innerX = (function(){ x = (eval("var x = 2;"), 1); return x })();
			return innerX * 100 + x })()`, value.Number(201)}, // innerX 2, x 1
		{"simple = with an uninitialized eval var", `(function(){
			var x = 0;
			var innerX = (function(){ x = (eval("var x;"), 1); return x })();
			return (innerX === undefined ? 9 : 0) * 100 + x })()`, value.Number(901)},

		// A `with` object env inherited from an enclosing function is the same reference: the read's getter deletes the property and
		// the write recreates it on that object, not the global.
		{"a with-object base survives a delete in the getter", `(function(){
			var o = { get x(){ delete o.x; return 1 } };
			var r; (function(){ with (o) { r = (function(){ eval(""); return x++ })() } })();
			return r * 100 + (o.x === 2 ? 20 : 0) + (typeof x === "undefined" ? 3 : 0) })()`,
			value.Number(123)}, // r 1, o.x recreated as 2, no global x

		// Controls: an eval `var` that ran before the assignment is a legitimately nearer binding.
		{"an earlier eval var does capture the write", `(function(){
			var x = 1;
			var innerX = (function(){ eval("var x = 2;"); x = 5; return x })();
			return innerX * 100 + x })()`, value.Number(501)}, // innerX 5, x 1
		{"an earlier eval var captures a compound write", `(function(){
			var x = 1;
			var innerX = (function(){ eval("var x = 2;"); x += 5; return x })();
			return innerX * 100 + x })()`, value.Number(701)}, // innerX 7, x 1
		{"no eval var still reaches the upvalue", `(function(){
			var x = 1;
			var innerX = (function(){ eval(""); x += 5; return x })();
			return innerX * 100 + x })()`, value.Number(606)}, // innerX 6, x 6
		{"the global fallback still works", `(function(){
			g = 1; (function(){ eval(""); g += 4 })(); return g })()`, value.Number(5)},
		{"const in an env-mode function still throws", `(function(){
			const c = 1;
			try { (function(){ eval(""); c = 2 })() } catch (e) { return e instanceof TypeError ? 1 : 0 }
			return -1 })()`, value.Number(1)},
		// The expression's value is the assigned value, not the captured reference (a call argument is placed as the bottom temp,
		// where the reference temp sits).
		{"the assignment yields the value as an argument", `(function(){
			var x = 1;
			return (function(){ eval(""); return Math.max(x = 7, 0) })() })()`, value.Number(7)},
		{"a compound assignment yields the value as an argument", `(function(){
			var x = 1;
			return (function(){ eval(""); return Math.max(x += 7, 0) })() })()`, value.Number(8)},
		{"postfix ++ yields the old value as an argument", `(function(){
			var x = 1;
			return (function(){ eval(""); return Math.max(x++, 0) * 10 + x })() })()`, value.Number(12)},
		{"prefix ++ yields the new value as an argument", `(function(){
			var x = 1;
			return (function(){ eval(""); return Math.max(++x, 0) * 10 + x })() })()`, value.Number(22)},
	}
	runTierCases(t, cases)
}
