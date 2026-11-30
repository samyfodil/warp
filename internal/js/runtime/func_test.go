package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// sumHost is a host builtin that records its `this` and returns the sum of its number args.
func sumHost(seenThis *value.Value) HostFunc {
	return func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		*seenThis = this
		s := 0.0
		for _, a := range args {
			s += a.Number()
		}
		return value.Number(s), nil
	}
}

// hostGlobal registers fn as a host function and binds it to a global name.
func hostGlobal(t *testing.T, v *VM, name string, fn HostFunc) {
	t.Helper()
	hf, err := v.DefineHostFunc(fn)
	if err != nil {
		t.Fatalf("DefineHostFunc(%q): %v", name, err)
	}
	if err := v.DefineGlobal(name, hf); err != nil {
		t.Fatalf("DefineGlobal(%q): %v", name, err)
	}
}

// A plain call f(args) passes the arguments and binds this = undefined.
func TestRunHostCallPlain(t *testing.T) {
	var seen value.Value
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "f(1, 2, 3)")
	hostGlobal(t, v, "f", sumHost(&seen))
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, "f(1,2,3)", got, 6)
	if seen != value.Undefined {
		t.Errorf("plain-call this = %v, want undefined", seen)
	}
}

// A member call o.m(args) binds this = the receiver object (evaluated once).
func TestRunHostCallMember(t *testing.T) {
	var seen value.Value
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "var o = {}; o.add = g; o.add(10, 20)")
	hostGlobal(t, v, "g", sumHost(&seen))
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, "o.add(10,20)", got, 30)
	if !seen.IsObject() {
		t.Errorf("member-call this = %v, want the receiver object", seen)
	}
}

// typeof a function is "function".
func TestRunTypeofFunction(t *testing.T) {
	var seen value.Value
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "typeof h")
	hostGlobal(t, v, "h", sumHost(&seen))
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !got.IsString() || m.ReadString(got.Ref()) != "function" {
		t.Errorf("typeof function = %v, want \"function\"", got)
	}
}

// Calling a non-function is a TypeError.
func TestRunCallNonFunction(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "var x = 5; x(1)")
	_, err := v.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("err = %v, want *ThrownError", err)
	}
	if msg := m.ReadString(te.Value.Ref()); !strings.HasPrefix(msg, "TypeError") {
		t.Errorf("thrown = %q, want a TypeError", msg)
	}
}

// A host function that throws unwinds to the runtime as a *ThrownError carrying its value.
func TestRunHostCallThrows(t *testing.T) {
	thrower := func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return value.Undefined, &ThrownError{Value: args[0]} // throw the first argument
	}
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "boom(42)")
	hostGlobal(t, v, "boom", thrower)
	_, err := v.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("err = %v, want *ThrownError", err)
	}
	if !te.Value.IsNumber() || te.Value.Number() != 42 {
		t.Errorf("thrown = %v, want 42", te.Value)
	}
}

// DefineHostObject binds a global object whose properties are host functions.
func TestDefineHostObjectMemberCall(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "lib.add(2, 3)")
	add := func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		return value.Number(args[0].Number() + args[1].Number()), nil
	}
	if err := v.DefineHostObject("lib", map[string]HostFunc{"add": add}); err != nil {
		t.Fatalf("DefineHostObject: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, "lib.add(2,3)", got, 5)
}

// AllocString/StringContent round-trip a Go string through vm memory; StringContent reports not-a-string for a non-string value.
func TestAllocStringRoundTrip(t *testing.T) {
	v := New(mem.New(1<<20, 1<<16))
	sv, err := v.AllocString("hello")
	if err != nil {
		t.Fatalf("AllocString: %v", err)
	}
	if s, ok := v.StringContent(sv); !ok || s != "hello" {
		t.Errorf("StringContent = %q, %v; want \"hello\", true", s, ok)
	}
	if _, ok := v.StringContent(value.Number(1)); ok {
		t.Errorf("StringContent(number) ok = true, want false")
	}
}
