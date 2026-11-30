package runtime

// Tests for per-property attribute flags (the u32 at PropFlagsOff): defaults, delete honoring
// configurable, and the swap-with-last removal carrying the moved entry's flags.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestPropAttributeFlags(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	ov, err := vm.newObject()
	if err != nil {
		t.Fatal(err)
	}
	obj := ov.Ref()
	key, err := vm.internPropKey("x")
	if err != nil {
		t.Fatal(err)
	}

	// A non-configurable property cannot be deleted, and survives the attempt.
	if err := vm.defineOwnProp(obj, key, value.Number(5), value.PropWritable|value.PropEnumerable); err != nil {
		t.Fatal(err)
	}
	if vm.deleteProp(obj, key) {
		t.Error("deleteProp of a non-configurable property = true, want false")
	}
	if v, ok := vm.getProp(obj, key); !ok || v != value.Number(5) {
		t.Errorf("property after refused delete = %v (found=%v), want 5", v, ok)
	}

	// Redefined as configurable → now deletable.
	if err := vm.defineOwnProp(obj, key, value.Number(5), value.DefaultDataAttrs); err != nil {
		t.Fatal(err)
	}
	if !vm.deleteProp(obj, key) {
		t.Error("deleteProp of a configurable property = false, want true")
	}
	if _, ok := vm.getProp(obj, key); ok {
		t.Error("property still present after successful delete")
	}

	// An ordinary setProp creates a configurable property (DefaultDataAttrs), so it deletes.
	if err := vm.setProp(obj, key, value.Number(9)); err != nil {
		t.Fatal(err)
	}
	if !vm.deleteProp(obj, key) {
		t.Error("deleteProp of a setProp'd property = false, want true (should be configurable)")
	}
}

// TestDeleteSwapCarriesFlags pins the swap-with-last removal: the moved (formerly last) entry
// must keep its flags. Make the last property non-configurable, delete an earlier configurable
// one so the last is swapped down, and confirm it is still non-deletable.
func TestDeleteSwapCarriesFlags(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	ov, err := vm.newObject()
	if err != nil {
		t.Fatal(err)
	}
	obj := ov.Ref()
	ka, _ := vm.internPropKey("a")
	kb, _ := vm.internPropKey("b")
	kc, _ := vm.internPropKey("c")
	if err := vm.setProp(obj, ka, value.Number(1)); err != nil { // configurable
		t.Fatal(err)
	}
	if err := vm.setProp(obj, kb, value.Number(2)); err != nil { // configurable
		t.Fatal(err)
	}
	if err := vm.defineOwnProp(obj, kc, value.Number(3), value.PropWritable); err != nil { // non-configurable, last
		t.Fatal(err)
	}
	if !vm.deleteProp(obj, ka) { // removes a; the last entry (c) is swapped into a's slot
		t.Fatal("delete a (configurable) = false, want true")
	}
	if vm.deleteProp(obj, kc) {
		t.Error("delete c after swap = true — flags were lost on the swap-with-last")
	}
	if v, ok := vm.getProp(obj, kc); !ok || v != value.Number(3) {
		t.Errorf("c after swap = %v (found=%v), want 3", v, ok)
	}
}
