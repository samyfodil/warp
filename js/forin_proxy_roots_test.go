package js

import "testing"

// TestForInProxyLevelSurvivesCollection runs for-in over a proxy whose getPrototypeOf trap makes a new
// proxy, whose ownKeys trap (taking the keys) or getOwnPropertyDescriptor trap (visiting one) allocates
// enough to collect: that level, held by the walk alone, must live through it for the walk to go on
// to its prototype.
func TestForInProxyLevelSurvivesCollection(t *testing.T) {
	for _, tc := range []struct{ name, traps string }{
		{"keys", `{ ownKeys() { churn(); return []; }, getPrototypeOf: () => ({ z: 1 }) }`},
		{"visit", `{ getOwnPropertyDescriptor() { churn(); return undefined; }, getPrototypeOf: () => ({ z: 1 }) }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := New()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("forin.js", `
function churn() {
	for (let round = 0; round < 6; round++) {
		let a = [];
		for (let k = 0; k < 20000; k++) a.push({ x: 'junk' + k });
	}
}
const forIn = (o) => { const out = []; for (const k in o) out.push(k); return out.join(); };
forIn(new Proxy({}, { getPrototypeOf: () => new Proxy({}, `+tc.traps+`) }))`)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != "z" {
				t.Fatalf("got %q, want %q", got, "z")
			}
		})
	}
}
