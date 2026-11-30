package runtime

import "testing"

// A string-literal property key is the string it spells, a lone surrogate included, and only the
// `__proto__: value` form of an object literal sets the prototype. Each row is node 23.11's result.
func TestLiteralPropertyKeys(t *testing.T) {
	cases := []struct{ src, want string }{
		{`Object.keys({ '\ud800': 1, '�': 2 }).map(k => k.charCodeAt(0).toString(16)).join()`, "d800,fffd"},
		{`Object.keys({ '\udc00\ud800': 1 })[0].length`, "2"},
		{`({ '😀': 1 })['😀']`, "1"},
		{`(class { '\udfff'() {} }).prototype['\udfff'].name.charCodeAt(0).toString(16)`, "dfff"},
		{`Object.keys(new (class { '\ud800' = 1 })())[0].charCodeAt(0).toString(16)`, "d800"},
		{`var { '\ud800': a = 7, '�': b = 8 } = { '�': 9 }; a + ',' + b`, "7,9"},
		{`var o = { __proto__() { return 1 } }; [Object.getPrototypeOf(o) === Object.prototype, o.__proto__()].join()`, "true,1"},
		{`var o = { *__proto__() {} }; Object.getPrototypeOf(o) === Object.prototype && Object.hasOwn(o, '__proto__')`, "true"},
		{`var o = { async __proto__() {} }; Object.getPrototypeOf(o) === Object.prototype && Object.hasOwn(o, '__proto__')`, "true"},
		{`var o = { '__proto__': [] }; Array.isArray(Object.getPrototypeOf(o)) && !Object.hasOwn(o, '__proto__')`, "true"},
		{`var o = { __proto__: null, __proto__() {} }; Object.getPrototypeOf(o) === null && typeof o.__proto__`, "function"},
		{`var a, b; ({ __proto__: a, __proto__: b } = { __proto__: { x: 1 } }); a === b`, "true"},
	}
	for _, c := range cases {
		if got := runBuiltinsStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}
