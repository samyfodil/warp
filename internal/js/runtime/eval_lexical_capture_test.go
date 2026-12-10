package runtime

import "testing"

// Eval code at the global scope keeps its top-level let/const/class, and in strict code its var and
// function names, in the eval's own scope; a closure in the eval that captures one reads and writes the
// binding itself. Each row is node 23.11's result.
func TestEvalLexicalCapture(t *testing.T) {
	cases := []struct{ src, want string }{
		{`(0, eval)('const q = 1; [1].map(e => q + e)[0]')`, "2"},
		{`(0, eval)('let z = 1; (() => z)()')`, "1"},
		{`eval('const q = 3; (() => q)()')`, "3"},
		{`(0, eval)('"use strict"; var s = 6; (() => s)()')`, "6"},
		{`(0, eval)('"use strict"; function f() { return s; } var s = 7; f()')`, "7"},
		{`(0, eval)('class K { m() { return 9; } } (() => new K().m())()')`, "9"},
		{`(0, eval)('let a = 1; { let b = 2; (() => a + b)(); }')`, "3"},
		{`(0, eval)('const q = 1; function g() { return q; } g()')`, "1"},
		{`(0, eval)('try { (() => t)(); } catch (e) { e.name } let t = 1;')`, "ReferenceError"},
		{`(0, eval)('let c = 0; const inc = () => ++c; inc(); inc(); c')`, "2"},
		{`(0, eval)('let u = 1; (0, eval)("typeof u")')`, "undefined"},
		{`(0, eval)('const q = 1; (() => q)()') + (0, eval)('const q = 10; (() => q)()')`, "11"},
		{`(0, eval)('const fs = []; for (let i = 0; i < 2; i++) fs.push(() => i); const k = 5; fs.map(f => f() + k).join()')`, "5,6"},
	}
	for _, c := range cases {
		if got := runBuiltinsStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}
