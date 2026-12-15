package js

import "testing"

// ConstructorName names an object as V8's GetConstructorName does, running none of its getters. The
// expectations are node v23.11.1's, through its C++ messages that print "an instance of X".
func TestConstructorName(t *testing.T) {
	r := newRT(t)
	for _, c := range []struct{ src, want string }{
		{`({})`, "Object"},
		{`[]`, "Array"},
		{`Object.create(null)`, "Object"},
		{`new (class Foo {})()`, "Foo"},
		{`new Map()`, "Map"},
		{`({ [Symbol.toStringTag]: "Tagged" })`, "Tagged"},
		{`Object.create({ constructor: function Named() {} })`, "Named"},
		{`Object.create(Object.defineProperty({}, "constructor", { get() { throw new Error("ran"); } }))`, "Object"},
		{`new Proxy({}, {})`, "Object"},
	} {
		v, err := r.RunString(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := r.ConstructorName(v); got != c.want {
			t.Errorf("ConstructorName(%s) = %q, want %q", c.src, got, c.want)
		}
	}
}
