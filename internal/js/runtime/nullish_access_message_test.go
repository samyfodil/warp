package runtime

import "testing"

// Reading, writing or deleting a property of null or undefined throws V8's TypeError. Each row is
// node 23.11's message.
func TestNullishAccessMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`var u; u.x`, "Cannot read properties of undefined (reading 'x')"},
		{`null.y`, "Cannot read properties of null (reading 'y')"},
		{`var u; u['k' + 1]`, "Cannot read properties of undefined (reading 'k1')"},
		{`var u; u[Symbol.iterator]`, "undefined is not iterable (cannot read property Symbol(Symbol.iterator))"},
		{`var u; u[Symbol('foo')]`, "Cannot read properties of undefined (reading 'Symbol(foo)')"},
		{`var u; u[Symbol()]`, "Cannot read properties of undefined (reading 'Symbol()')"},
		{`var u; u[-0]`, "Cannot read properties of undefined (reading '0')"},
		{`var u; u[1.5]`, "Cannot read properties of undefined (reading '1.5')"},
		{`var u; u[10n]`, "Cannot read properties of undefined (reading '10')"},
		{`var u; u[null]`, "Cannot read properties of undefined (reading 'null')"},
		{`var u; u[{ toString() { throw 1 } }]`, "Cannot read properties of undefined"},
		{`var o = {}; o.a.b.c`, "Cannot read properties of undefined (reading 'b')"},
		{`var u; u.m()`, "Cannot read properties of undefined (reading 'm')"},
		{`null.x++`, "Cannot read properties of null (reading 'x')"},
		{`var n = null; n.x += 1`, "Cannot read properties of null (reading 'x')"},
		{`var u; u.x ??= 1`, "Cannot read properties of undefined (reading 'x')"},
		{`var n = null; n.z = 1`, "Cannot set properties of null (setting 'z')"},
		{`var u; u['w'] = 1`, "Cannot set properties of undefined (setting 'w')"},
		{`var u; u[Symbol('w')] = 1`, "Cannot set properties of undefined (setting 'Symbol(w)')"},
		{`var u; u[0] = 1`, "Cannot set properties of undefined (setting '0')"},
		{`var u; u[{}] = 1`, "Cannot set properties of undefined"},
		{`var u; delete u.x`, "Cannot convert undefined or null to object"},
		{`var u; delete u[0]`, "Cannot convert undefined or null to object"},
		{`({ __proto__: null, m() { return super.x } }).m()`, "Cannot read properties of null (reading 'x')"},
		{`({ __proto__: null, m() { return super['y' + 1] } }).m()`, "Cannot read properties of null (reading 'y1')"},
		{`({ __proto__: null, m() { return super[Symbol.iterator] } }).m()`, "Cannot read properties of null (reading 'Symbol(Symbol.iterator)')"},
		{`({ __proto__: null, m() { return super[5] } }).m()`, "Cannot read properties of null (reading '5')"},
		{`({ __proto__: null, m() { super.x = 1 } }).m()`, "Cannot set properties of null (setting 'x')"},
		{`({ __proto__: null, m() { super[Symbol('z')] = 1 } }).m()`, "Cannot set properties of null (setting 'Symbol(z)')"},
		{`({ __proto__: null, m() { super.x += 1 } }).m()`, "Cannot read properties of null (reading 'x')"},
		{`({ __proto__: null, m() { return super.f() } }).m()`, "Cannot read properties of null (reading 'f')"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, `var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`, tr.opts...)
			if want := "TypeError: " + c.want; got != want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, want)
			}
		}
	}
}
