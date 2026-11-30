package value

import "testing"

// An object value round-trips its ref, is identified by IsObject, and is distinct from a
// string with the same ref bits (the kind tag differs).
func TestNewObjectRoundTrip(t *testing.T) {
	v := NewObject(0x1234)
	if !v.IsObject() {
		t.Fatalf("IsObject() = false for %v", v)
	}
	if v.Ref() != 0x1234 {
		t.Fatalf("Ref() = %#x, want 0x1234", v.Ref())
	}
	if v.IsString() || v.IsNumber() {
		t.Fatalf("object misidentified as string/number")
	}
	if NewObject(0x1234) == NewString(0x1234) {
		t.Fatalf("object and string with same ref compare equal")
	}
}

// Two object values are === iff they hold the same ref (identity); distinct refs differ.
func TestObjectIdentity(t *testing.T) {
	a, b := NewObject(100), NewObject(100)
	if a != b {
		t.Fatalf("same-ref objects compare unequal")
	}
	if NewObject(100) == NewObject(200) {
		t.Fatalf("different-ref objects compare equal")
	}
}

// Every object is truthy; objects render distinctly from null.
func TestObjectCoercion(t *testing.T) {
	if !ToBoolean(NewObject(8)) {
		t.Fatalf("ToBoolean(object) = false, want true")
	}
	if got := NewObject(8).String(); got != "object@8" {
		t.Fatalf("String() = %q, want object@8", got)
	}
	if NewObject(8).String() == Null.String() {
		t.Fatalf("object renders the same as null")
	}
}
