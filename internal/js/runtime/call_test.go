package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestHostToJSCall checks the host-to-JS re-entrancy seam (vm.Call): a host builtin runs a JS
// function and uses its result, including nesting the call.
func TestHostToJSCall(t *testing.T) {
	src := `function inc(n) { return n + 1; } callTwice(inc, 5)`
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, src)
	callTwice := func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		once, err := vm.Call(args[0], value.Undefined, []value.Value{args[1]})
		if err != nil {
			return value.Undefined, err
		}
		return vm.Call(args[0], value.Undefined, []value.Value{once})
	}
	fv, err := v.DefineHostFunc(callTwice)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("callTwice", fv); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, src, got, 7) // inc(inc(5))
}

// TestHostToJSThrow checks that a throw the JS callback does not catch comes back to the host as a
// *ThrownError (the basis for assert.throws), and that an outer JS try does not see it once the
// host has handled it — i.e. the dispatch handler floor holds across the Go boundary.
func TestHostToJSThrow(t *testing.T) {
	src := `
		var outer = 0;
		function boom() { throw 42; }
		var thrown;
		try { thrown = catchIt(boom); } catch (e) { outer = 99; }
		thrown === 42 && outer === 0 ? 1 : 0`
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, src)
	catchIt := func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		_, err := vm.Call(args[0], value.Undefined, nil)
		var te *ThrownError
		if errors.As(err, &te) {
			return te.Value, nil // observed the JS throw in Go; do not re-propagate
		}
		return value.Undefined, err
	}
	fv, err := v.DefineHostFunc(catchIt)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("catchIt", fv); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, src, got, 1)
}
