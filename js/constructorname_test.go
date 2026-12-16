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
		// A class's prototype is a prototype map to V8, named by its chain (node's frame of
		// P.prototype.m() is "Tag.m"), not by its parent's constructor.
		{`class E {}; class P extends E {}; Object.defineProperty(P.prototype, Symbol.toStringTag, { value: "Tag" }); P.prototype`, "Tag"},
		{`class E2 {}; class Q extends E2 {}; Q.prototype`, "E2"},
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

// Construct for a new.target other than the constructor makes an object named by its chain, as
// Reflect.construct does: V8's map of it is not new_target_is_base. node v23.11.1 names
// Reflect.construct(Base, [], N) "Object" when N.prototype has no constructor.
//
// Ablate: drop the constructedFor call in VM.Construct.
func TestConstructorNameOtherNewTarget(t *testing.T) {
	r := newRT(t)
	base, err := r.RunString(`(class Base {})`)
	if err != nil {
		t.Fatal(err)
	}
	nt, err := r.RunString(`(() => { class N {} delete N.prototype.constructor; return N; })()`)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ctor Value
		want string
	}{{nt, "N"}, {base, "Object"}} {
		v, err := r.Construct(c.ctor, nt)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.ConstructorName(v); got != c.want {
			t.Errorf("ConstructorName = %q, want %q", got, c.want)
		}
	}
}
