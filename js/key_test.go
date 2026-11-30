package js

import "testing"

// Key is an interned property key: a string equal to the name in every way a script can see, which
// gets and sets use as they use the name, kept across a collection.
func TestKey(t *testing.T) {
	r := newRT(t)
	k, err := r.Key("some_key")
	if err != nil {
		t.Fatal(err)
	}
	k = k.Keep()
	o, err := r.RunString(`({ some_key: 1 })`)
	if err != nil {
		t.Fatal(err)
	}
	o = o.Keep()
	if n := o.tGetKey(t, k).tInt(t); n != 1 {
		t.Fatalf("GetKey = %d, want 1", n)
	}
	if err := o.SetKey(k, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`for (let i = 0; i < 300000; i++) ({ a: i, b: [i] });`); err != nil {
		t.Fatal(err)
	}
	if n := o.tGetKey(t, k).tInt(t); n != 2 {
		t.Fatalf("after SetKey and a collection: %d, want 2", n)
	}
	same, err := r.RunString(`(k) => typeof k === "string" && k === "some_key" && k.length === 8`)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := same.Call(Value{}, k); err != nil || !got.ToBoolean() {
		t.Fatalf("the key as a string: %v, %v", got, err)
	}
}
