package runtime

import "testing"

// A let/const destructuring declaration at the top of eval code is eval-scoped like its identifier
// form: it neither leaks to the global scope nor collides with a later var. Each row is node 23.11's
// result.
func TestEvalLexicalPatterns(t *testing.T) {
	cases := []struct{ src, want string }{
		{`(0, eval)('const [a] = [1]; let { b } = { b: 2 }; const c = 3;'); [typeof a, typeof b, typeof c].join()`, "undefined,undefined,undefined"},
		{`(0, eval)('var x = 1; const [y] = [2];'); typeof x + ',' + typeof y`, "number,undefined"},
		{`eval('const [a] = [1]; let { b } = { b: 2 }; a + b')`, "3"},
		{`function f() { eval('const [c] = [1]'); return typeof c; } f()`, "undefined"},
		{`(0, eval)('"use strict"; const [g] = [1];'); typeof g`, "undefined"},
		{`try { (0, eval)('const [a] = {};') } catch (e) {} (0, eval)('var a = 5'); a`, "5"},
		{`(0, eval)('const { p, ...r } = { p: 1, q: 2 }; r.q + p')`, "3"},
	}
	for _, c := range cases {
		if got := runBuiltinsStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}
