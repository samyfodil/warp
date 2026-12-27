package js

import (
	"errors"
	"testing"
)

// TestDirectCallPanicEndsCall has a lent host function call another from Go, which throws by
// panicking. Call returns the throw as its error, as the VM's call of the function would, and the
// direct call ends: left open, the outer call's hold on collection stays lifted after it returns, and
// a builtin's callback then collects what only the builtin's Go holds, here the array Array.from
// fills and the one map fills.
func TestDirectCallPanicEndsCall(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	thrower, err := r.NewLentFunction("thrower", func(c FunctionCall) (Value, error) {
		panic(r.ThrowTypeError("no"))
	})
	if err != nil {
		t.Fatal(err)
	}
	caught := 0
	outer, err := r.NewLentFunction("outer", func(c FunctionCall) (Value, error) {
		v, err := r.Call(thrower, Value{})
		var ex *Exception
		if errors.As(err, &ex) {
			caught++
		}
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("outer", outer); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunScript("direct.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
let thrown = 0;
for (let i = 0; i < 3; i++) {
	try { outer(); } catch (e) { if (e instanceof TypeError) thrown++; }
}
const made = (_, i) => { if (i % 16 === 0) churn(); return { i }; };
const from = Array.from({ length: 64 }, made);
const mapped = Array.from({ length: 64 }, (_, i) => i).map((i) => made(0, i));
const good = (a) => a.length === 64 && a.every((o, i) => o.i === i);
thrown === 3 && good(from) && good(mapped) ? 'ok' : 'bad ' + thrown;
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "ok" {
		t.Fatalf("got %q, want %q", got, "ok")
	}
	if caught != 3 {
		t.Fatalf("Call returned the throw as its error %d times, want 3", caught)
	}
	if r.depth != 0 || len(r.bodies) != 0 || len(r.args) != 0 {
		t.Fatalf("calls left open: depth %d, bodies %d, args %d", r.depth, len(r.bodies), len(r.args))
	}
}
