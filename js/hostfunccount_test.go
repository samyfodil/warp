package js

import "testing"

// Each host function made adds an entry to the Runtime's table; a function bound from a shared one
// adds none.
func TestHostFunctionCount(t *testing.T) {
	r := newRT(t)
	shared, err := r.NewFunction("shared", func(FunctionCall) (Value, error) { return Value{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	n := r.HostFunctionCount()
	if _, err := r.NewFunction("another", func(FunctionCall) (Value, error) { return Value{}, nil }); err != nil {
		t.Fatal(err)
	}
	if got := r.HostFunctionCount(); got != n+1 {
		t.Fatalf("a host function made: count %d, want %d", got, n+1)
	}
	n = r.HostFunctionCount()
	for i := 0; i < 50; i++ {
		if _, err := r.Bind(shared, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.HostFunctionCount(); got != n {
		t.Fatalf("50 Binds: count %d, want %d", got, n)
	}
}
