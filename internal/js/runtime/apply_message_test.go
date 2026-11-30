package runtime

import "testing"

// ToObject on null or undefined, and Reflect.apply on a value that is no function, throw V8's
// TypeError. Each row is node 23.11's message.
func TestToObjectAndApplyMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`Object.keys(null)`, "TypeError: Cannot convert undefined or null to object"},
		{`Object.entries(undefined)`, "TypeError: Cannot convert undefined or null to object"},
		{`Object.prototype.hasOwnProperty.call(null, 1)`, "TypeError: Cannot convert undefined or null to object"},
		{`Object.assign(null)`, "TypeError: Cannot convert undefined or null to object"},
		{`Object.getOwnPropertyNames(null)`, "TypeError: Cannot convert undefined or null to object"},
		{`Reflect.apply(1)`, "TypeError: Function.prototype.apply was called on 1, which is a number and not a function"},
		{`Reflect.apply(null)`, "TypeError: Function.prototype.apply was called on null, which is null and not a function"},
		{`Reflect.apply(undefined)`, "TypeError: Function.prototype.apply was called on undefined, which is a undefined and not a function"},
		{`Reflect.apply({})`, "TypeError: Function.prototype.apply was called on #<Object>, which is an object and not a function"},
		{`Reflect.apply("s")`, "TypeError: Function.prototype.apply was called on s, which is a string and not a function"},
		{`Reflect.apply(Symbol("q"))`, "TypeError: Function.prototype.apply was called on Symbol(q), which is a symbol and not a function"},
		{`Reflect.apply(5n)`, "TypeError: Function.prototype.apply was called on 5, which is a bigint and not a function"},
		{`Reflect.apply([1, 2])`, "TypeError: Function.prototype.apply was called on [object Array], which is an object and not a function"},
		{`Reflect.apply(true)`, "TypeError: Function.prototype.apply was called on true, which is a boolean and not a function"},
		{`Reflect.apply(new Proxy({}, {}))`, "TypeError: Function.prototype.apply was called on #<Object>, which is an object and not a function"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, `var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`, tr.opts...)
			if got != c.want {
				t.Errorf("%s %s:\n got %q\nwant %q", tr.name, c.src, got, c.want)
			}
		}
	}
}
