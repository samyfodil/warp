package js

import "testing"

func TestInternalFields(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	o := must(t)(r.NewObject())
	if o.InternalFieldCount() != 0 {
		t.Fatal("a fresh object has internal fields")
	}
	if err := o.SetInternalField(0, must(t)(r.ToValue(1))); err == nil {
		t.Fatal("SetInternalField on an object with no fields succeeded")
	}
	if err := o.SetInternalFieldCount(3); err != nil {
		t.Fatal(err)
	}
	if err := o.SetInternalFieldCount(5); err != nil || o.InternalFieldCount() != 3 {
		t.Fatalf("a second count changed the fields: %d, %v", o.InternalFieldCount(), err)
	}
	if v := must(t)(o.GetInternalField(2)); !v.IsUndefined() {
		t.Fatalf("a fresh field is %v", v)
	}
	p := NewPrivate("k")
	if err := o.SetPrivate(p, must(t)(r.ToValue("private"))); err != nil {
		t.Fatal(err)
	}
	if err := o.SetInternalField(0, must(t)(r.ToValue(42))); err != nil {
		t.Fatal(err)
	}
	if f, ok := o.GetInternalFieldNumber(0); !ok || f != 42 {
		t.Fatalf("field 0 = %v, %v", f, ok)
	}
	if _, ok := o.GetInternalFieldNumber(1); ok {
		t.Fatal("an undefined field reads as a number")
	}
	if err := o.SetInternalFieldNumber(2, -0.5); err != nil {
		t.Fatal(err)
	}
	if f, ok := o.GetInternalFieldNumber(2); !ok || f != -0.5 {
		t.Fatalf("field 2 = %v, %v", f, ok)
	}
	if err := o.SetInternalFieldNumber(3, 1); err == nil {
		t.Fatal("SetInternalFieldNumber past the count succeeded")
	}
	if err := o.SetInternalField(3, must(t)(r.ToValue(1))); err == nil {
		t.Fatal("SetInternalField past the count succeeded")
	}
	if err := must(t)(r.ToValue(1)).SetInternalFieldCount(1); err == nil {
		t.Fatal("SetInternalFieldCount on a primitive succeeded")
	}
	if err := r.Set("o", o); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`o.x = 1; [Reflect.ownKeys(o).join(), JSON.stringify(o), Object.keys({ ...o }).join(), Object.getOwnPropertySymbols(o).length].join("|")`))
	if v.String() != "x|{\"x\":1}|x|0" {
		t.Fatalf("internal fields show: %s", v)
	}
	if got := must(t)(o.GetPrivate(p)).String(); got != "private" {
		t.Fatalf("a private value beside the fields = %q", got)
	}

	// The fields hold what they keep alive through collections: each round makes a fresh object
	// held only by field 1 and garbage past the memory limit, and the field still reads back.
	for i := 0; i < 4; i++ {
		kept := must(t)(r.RunString(`({ n: ` + string(rune('0'+i)) + ` })`))
		if err := o.SetInternalField(1, kept); err != nil {
			t.Fatal(err)
		}
		kept = Value{}
		if _, err := r.RunString(`{ let keep = []; for (let i = 0; i < 200000; i++) { keep.push({ i }); if (keep.length === 5000) keep = []; } }`); err != nil {
			t.Fatal(err)
		}
		n := must(t)(must(t)(o.GetInternalField(1)).Get("n"))
		if f, _ := n.ToNumber(); f != float64(i) {
			t.Fatalf("round %d: field 1 holds n = %v", i, n)
		}
	}

	// Objects with fields are collected like any other: many made and dropped stay under the limit.
	mk := must(t)(r.NewFunction("mk", func(c FunctionCall) (Value, error) {
		x := must(t)(r.NewObject())
		if err := x.SetInternalFieldCount(8); err != nil {
			return Value{}, err
		}
		return Value{}, x.SetInternalField(7, x)
	}))
	if err := r.Set("mk", mk); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`for (let i = 0; i < 50000; i++) mk()`); err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if f, ok := o.GetInternalFieldNumber(0); !ok || f != 42 {
			t.Fatal("field 0 changed")
		}
		if err := o.SetInternalField(0, r.Number(42)); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Fatalf("a field read and write allocate %v times", allocs)
	}
}
