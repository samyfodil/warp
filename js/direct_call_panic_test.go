package js

import "testing"

// TestDirectCallPanicEndsCall has a lent host function call another from Go, which throws by
// panicking. The direct call must still end: left open, the outer call's hold on collection stays
// lifted after it returns, and a builtin's callback then collects what only the builtin's Go holds,
// here the array Array.from fills and the one map fills.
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
	outer, err := r.NewLentFunction("outer", func(c FunctionCall) (Value, error) {
		return r.Call(thrower, Value{})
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
}
