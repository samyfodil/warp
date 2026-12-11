package runtime

import "testing"

// `in` on a non-object throws V8's TypeError, naming the key and the base without running JS (an
// object key's toString is not called). Each row is node 26's message.
func TestInOperatorMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`'name' in 1`, "Cannot use 'name' in 1"},
		{`1.5 in null`, "Cannot use '1.5' in null"},
		{`'x' in undefined`, "Cannot use 'x' in undefined"},
		{`'x' in 10n`, "Cannot use 'x' in 10"},
		{`'x' in Symbol('s')`, "Cannot use 'x' in Symbol(s)"},
		{`Symbol.iterator in true`, "Cannot use 'Symbol(Symbol.iterator)' in true"},
		{`-0 in 'str'`, "Cannot use '0' in str"},
		{`[1, 2] in 'str'`, "Cannot use '[object Array]' in str"},
		{`({toString() { throw 1 }}) in 1`, "Cannot use '[object Object]' in 1"},
		{`new Map in 1`, "Cannot use '#<Map>' in 1"},
		{`(function f(){}) in 1`, "Cannot use 'function f(){}' in 1"},
		{`new Date(0) in 1`, "Cannot use '[object Date]' in 1"},
		{`/re/g in 1`, "Cannot use '[object RegExp]' in 1"},
		{`new Error('m') in 1`, "Cannot use 'Error: m' in 1"},
		{`({[Symbol.toStringTag]: 'Tag'}) in 1`, "Cannot use '#<Object>' in 1"},
		{`Object.create(null) in 1`, "Cannot use '[object Object]' in 1"},
		{`new (class Foo {}) in 1`, "Cannot use '#<Foo>' in 1"},
		{`new Proxy([], {}) in 1`, "Cannot use '[object Array]' in 1"},
		{`new Proxy(function(){}, {}) in 1`, "Cannot use 'function(){}' in 1"},
		{`new Proxy({}, {get() { throw 1 }}) in 1`, "Cannot use '#<Object>' in 1"},
		{`Object.create(Error.prototype) in 1`, "Cannot use 'Error' in 1"},
		{`(() => { const e = new Error('x'); e.name = 'N'; return e })() in 1`, "Cannot use 'N: x' in 1"},
		{`new Number(5) in 1`, "Cannot use '[object Number]' in 1"},
		{`Object.assign(Object.create(null), {[Symbol.toStringTag]: 'T'}) in 1`, "Cannot use '[object T]' in 1"},
		{`(() => { class A {} Object.defineProperty(A, 'name', {value: 'B'}); return new A })() in 1`, "Cannot use '#<A>' in 1"},
		{`(function(){}).bind(null) in 1`, "Cannot use 'function () { [native code] }' in 1"},
		{`Math in 1`, "Cannot use '#<Object>' in 1"},
		{`new (class extends Array {}) in 1`, "Cannot use '[object Array]' in 1"},
		{`'a\'b' in 1`, "Cannot use 'a'b' in 1"},
		{`1e21 in 1`, "Cannot use '1e+21' in 1"},
		{`(function long() { /* aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa */ }) in 1`, "Cannot use 'function long() { /* aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa...<omitted>... }' in 1"},
	}
	for _, c := range cases {
		got := runBuiltinsStr(t, `var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`)
		want := "TypeError: Cannot use 'in' operator to search for " + c.want[len("Cannot use "):]
		if got != want {
			t.Errorf("%s: got %q, want %q", c.src, got, want)
		}
	}
}
