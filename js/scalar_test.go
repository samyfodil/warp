package js

import "testing"

// Number and Bool make a Value with no allocation and no pin, and NewObjectWithPrototype an object
// with its prototype and no host data.
func TestScalarValues(t *testing.T) {
	r := newRT(t)
	if n := testing.AllocsPerRun(100, func() {
		r.Number(1.5)
		r.Bool(true)
	}); n != 0 {
		t.Fatalf("Number and Bool allocate %v times", n)
	}
	if f, err := r.Number(2.5).ToNumber(); err != nil || f != 2.5 {
		t.Fatalf("Number(2.5) = %v, %v", f, err)
	}
	if !r.Bool(true).ToBoolean() || r.Bool(false).ToBoolean() {
		t.Fatal("Bool does not hold its argument")
	}
	proto, err := r.NewObject()
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Set("answer", 42); err != nil {
		t.Fatal(err)
	}
	o, err := r.NewObjectWithPrototype(proto)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := o.Get("answer"); err != nil || v.String() != "42" {
		t.Fatalf("o.answer = %v, %v", v.String(), err)
	}
	if _, ok := r.HostData(o); ok {
		t.Fatal("NewObjectWithPrototype made host data")
	}
	if got, err := o.Prototype(); err != nil || !got.SameAs(proto) {
		t.Fatalf("prototype = %v, %v", got, err)
	}
}
