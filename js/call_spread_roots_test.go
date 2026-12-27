package js

import "testing"

// TestCallSpreadElementsSurviveCollection spreads an array into a call, f(...x), where a later index of
// x is a getter that empties the earlier one and allocates enough to collect: the values read before
// it, a plain element or an earlier getter's answer, live in the spread alone until the callee takes
// them and must live through it.
func TestCallSpreadElementsSurviveCollection(t *testing.T) {
	for _, tc := range []struct{ name, first string }{
		{"element", `const x = [{ v: 'kept' }, 0];`},
		{"getter", `const x = [0, 0]; Object.defineProperty(x, 0, { get() { return { v: 'kept' }; } });`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("spread.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
function mk() {
	`+tc.first+`
	Object.defineProperty(x, 1, { get() { x[0] = 0; churn(); return 0; } });
	return x;
}
((o) => o.v)(...mk())`)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != "kept" {
				t.Fatalf("got %q, want %q", got, "kept")
			}
		})
	}
}
