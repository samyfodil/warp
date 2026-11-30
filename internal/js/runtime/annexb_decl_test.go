package runtime

import "testing"

// Annex B's for (var x = init in o) (B.3.5) and repeated plain function declarations in a block or a
// switch (B.3.2), sloppy code only; each row is node 23.11's answer.
func TestAnnexBDeclarations(t *testing.T) {
	const pre = `function run(s) { try { return String((0, eval)(s)); } catch (e) { return e.constructor.name; } } `
	cases := []struct{ src, want string }{
		{`run('var log = []; for (var x = (log.push("init"), 1) in {a: 1, b: 2}) log.push(x); log + " " + x')`, "init,a,b b"},
		{`run('for (var y = 2 in {}) ; y')`, "2"},
		{`run('var o = (function () { for (var f = function () {} in {}) ; return f.name; })(); o')`, "f"},
		{`run('lbl: for (var z = 1 in {a: 1}) { continue lbl; } z')`, "a"},
		{`run('"use strict"; for (var z = 1 in {}) ;')`, "SyntaxError"},
		{`run('for (let w = 1 in {}) ;')`, "SyntaxError"},
		{`run('for (var [a] = [1] in {}) ;')`, "SyntaxError"},
		{`run('for (var q = 1 of []) ;')`, "SyntaxError"},
		{`run('{ function f() { return 1 } function f() { return 2 } } f()')`, "2"},
		{`run('var r = []; { r.push(typeof f2); function f2() { return 1 } r.push(f2()); function f2() { return 2 } r.push(f2()); } r.push(f2()); r + ""')`, "function,2,2,2"},
		{`run('switch (1) { case 1: function g() { return 1 } case 2: function g() { return 2 } } g()')`, "2"},
		{`run('"use strict"; { function h() {} function h() {} }')`, "SyntaxError"},
		{`run('"use strict"; switch (1) { case 1: function h() {} case 2: function h() {} }')`, "SyntaxError"},
		{`run('{ function k() {} async function k() {} }')`, "SyntaxError"},
		{`run('{ function* k() {} function* k() {} }')`, "SyntaxError"},
		{`run('{ function m() {} var m; }')`, "SyntaxError"},
		{`run('{ let n; function n() {} }')`, "SyntaxError"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, pre+c.src, tr.opts...)
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}
