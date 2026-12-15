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

// SetClassName names the objects of a prototype as V8 names a FunctionTemplate's instances, over
// the @@toStringTag of their chain: node's `async function* watch` names its generator objects
// "watch", in a builtin's frame on them ("watch.next (<anonymous>)") too.
//
// Ablate: drop the string case of constructorName's initialCtorKey record.
func TestSetClassName(t *testing.T) {
	r := newRT(t)
	tagged, err := r.RunString(`({ [Symbol.toStringTag]: "AsyncGenerator" })`)
	if err != nil {
		t.Fatal(err)
	}
	proto, err := r.NewObjectWithPrototype(tagged)
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.NewObjectWithPrototype(proto)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.ConstructorName(g); got != "AsyncGenerator" {
		t.Fatalf("ConstructorName before SetClassName = %q", got)
	}
	if err := r.SetClassName(proto, "watch"); err != nil {
		t.Fatal(err)
	}
	if got := r.ConstructorName(g); got != "watch" {
		t.Errorf("ConstructorName = %q, want watch", got)
	}
	var stack string
	if err := r.InFrame(r.FrameSite("next", "", 0, 0), g, func() error {
		e, err := r.NewError("Error", "x")
		if err != nil {
			return err
		}
		s, err := e.Get("stack")
		stack = s.String()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := "Error: x\n    at watch.next (<anonymous>)"; stack != want {
		t.Errorf("stack = %q, want %q", stack, want)
	}
	if err := r.SetClassName(r.Number(1), "x"); err == nil {
		t.Error("SetClassName of a primitive succeeded")
	}
}
