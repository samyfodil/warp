package runtime

import "testing"

// TestSuspendableMappedArguments pins that a sloppy, simple-parameter GENERATOR / ASYNC / ASYNC
// GENERATOR gets a MAPPED arguments object (10.4.4): vm.suspendFrame boxes the params at construction,
// before the window is ever parked. Strict mode stays UNmapped.
func TestSuspendableMappedArguments(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"gen_param_to_args", `function* g(a) { a = 99; yield arguments[0]; } "" + g(1).next().value`, "99"},
		{"gen_args_to_param", `function* g(a) { arguments[0] = 99; yield a; } "" + g(1).next().value`, "99"},
		{"gen_strict_unmapped", `function* g(a) { "use strict"; a = 99; yield arguments[0]; }
			"" + g(1).next().value`, "1"},
		{"gen_two_params", `function* g(a, b) { b = 7; yield "" + arguments[0] + arguments[1]; }
			"" + g(1, 2).next().value`, "17"},
		// non-simple parameter list ⇒ unmapped by spec
		{"gen_default_unmapped", `function* g(a = 1) { a = 99; yield arguments[0]; } "" + g(5).next().value`, "5"},
		{"async_param_to_args", `var out = "?"; async function f(a) { a = 99; out = "" + arguments[0]; }
			f(1); out`, "99"},
		{"asyncgen_param_to_args", `var out = "?"; async function* g(a) { a = 99; out = "" + arguments[0]; yield 1; }
			g(1).next(); out`, "99"},
		// the non-suspendable baseline must be unchanged
		{"plain_param_to_args", `function f(a) { a = 99; return arguments[0]; } "" + f(1)`, "99"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evalStr(t, c.src); got != c.want {
				t.Errorf("%s = %q, want %q", c.name, got, c.want)
			}
		})
	}
}
