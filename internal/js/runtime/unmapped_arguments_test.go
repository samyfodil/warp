package runtime

import "testing"

// TestUnmappedArgumentsForNonSimpleParams: the arguments object is unmapped (carrying the
// %ThrowTypeError% poison on `callee`) exactly when `Strict || !SimpleParams`. MappedArgs is not the
// predicate: it also requires sloppy mode, a non-arrow non-method function, a parameter, and a
// reference to `arguments`. Ablate by passing callee.Strict alone at buildArgsObject's call sites.
func TestUnmappedArgumentsForNonSimpleParams(t *testing.T) {
	const poison = `var poison = Object.getOwnPropertyDescriptor(function(){ "use strict"; return arguments; }(), "callee").get; `
	const desc = `function d(f,a){ return Object.getOwnPropertyDescriptor(f(a), "callee"); } `
	for _, c := range []struct{ name, src, want string }{
		// Non-simple parameter lists: unmapped, poisoned callee, get === set === the realm's ThrowTypeError.
		{"default_param", poison + desc + `var x=d(function(a=0){ return arguments; }); "" + (x.get===poison) + (x.set===poison) + (x.value===undefined)`, "truetruetrue"},
		{"rest_param", poison + desc + `var x=d(function(...r){ return arguments; }); "" + (x.get===poison) + (x.set===poison)`, "truetrue"},
		{"destructuring_param", poison + desc + `var x=d(function({a}){ return arguments; }, {}); "" + (x.get===poison) + (x.set===poison)`, "truetrue"},
		{"simple_param", poison + desc + `var x=d(function(a){ return arguments; }); "" + (typeof x.value) + (x.get===undefined)`, "functiontrue"},
		{"no_params", poison + desc + `var x=d(function(){ return arguments; }); "" + (typeof x.value) + (x.get===undefined)`, "functiontrue"},
		{"mapping_still_aliases", `function f(a){ a = 99; return arguments[0]; } "" + f(1)`, "99"},
		{"non_simple_does_not_alias", `function f(a, b=2){ a = 99; return arguments[0]; } "" + f(1)`, "1"},
		{"strict_still_poisoned", poison + desc + `var x=d(function(a){ "use strict"; return arguments; }); "" + (x.get===poison)`, "true"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestUnmappedArgumentsAcrossTiers: the lowered call paths go through the argumentsFromSlice wrapper
// of buildArgsObject, so this runs the same assertions on a callee the native tier binds.
func TestUnmappedArgumentsAcrossTiers(t *testing.T) {
	const src = `
		var poison = Object.getOwnPropertyDescriptor(function(){ "use strict"; return arguments; }(), "callee").get;
		function nonSimple(a = 0) { return arguments; }
		function simple(a) { return arguments; }
		var out = "";
		for (var i = 0; i < 50; i++) {           // enough calls to make the callee a native candidate
			var d = Object.getOwnPropertyDescriptor(nonSimple(), "callee");
			var s = Object.getOwnPropertyDescriptor(simple(1), "callee");
			out = "" + (d.get === poison) + (d.set === poison) + (typeof s.value);
		}
		out`
	if got, want := evalStr(t, src), "truetruefunction"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
